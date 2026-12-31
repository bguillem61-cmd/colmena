package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/asiento"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/claves"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/merkle"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// redDePrueba es una red con sus ficheros en una carpeta y su cadena en memoria, a la hora de verdad.
type redDePrueba struct {
	t        *testing.T
	red      perfil.Red
	mem      *cadena.Memoria
	ficheros string
	puestos  [9]*ecdsa.PrivateKey
	adelanto atomic.Int64 // segundos que va la cadena por delante del reloj de verdad
}

func nuevaRedDePrueba(t *testing.T, semilla string, puesto0 *claves.Claves, cambia ...func(*perfil.Perfil)) *redDePrueba {
	t.Helper()
	p := perfil.Perfiles["local"]
	for _, f := range cambia {
		f(&p)
	}
	n := uint64(p.RondasTurno)
	g := azar.Instante(azar.Ronda(time.Now().Unix()) / n * n)
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: semilla, Perfil: &p, Genesis: g, URL: func(int) string { return "http://127.0.0.1:9/a0" }})
	x := &redDePrueba{t: t, red: r.Red, ficheros: t.TempDir(), puestos: r.Puestos}
	x.red.Azar = "" // nadie llega a pedirlo
	if puesto0 != nil {
		d, _ := puesto0.DireccionPuesto(0)
		x.red.Puestos[0].Dir = sobre.Dir(d)
	}
	for nombre, b := range map[string][]byte{"manifiesto.json": r.FManifiesto, "campana.json": r.FCampana, "banco.jsonl": r.FBanco} {
		if err := os.WriteFile(filepath.Join(x.ficheros, nombre), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := cadena.ConfigMemoria{CadenaID: x.red.CadenaID, Nombre: "ENSAYO SIN VALOR", Simbolo: "ENSAYO", Empresa: redfalsa.Dir(r.Empresa), Genesis: g, Dia: x.red.Perfil.Dia,
		Contratos: x.red.Contratos, Reloj: func() int64 { return time.Now().Unix() + x.adelanto.Load() }}
	for i, p := range x.red.Puestos {
		c.Asientos[i] = common.HexToAddress(p.Dir)
	}
	var err error
	if x.mem, err = cadena.NuevaMemoria(c); err != nil {
		t.Fatal(err)
	}
	return x
}

// servidor de verdad, sin puertos propios: lo sirve httptest. diario son sus avisos.
func (x *redDePrueba) servidor(datos string, otras []string, carteras ...string) (s *servidor, url string) {
	x.t.Helper()
	o := opcionesServidor{red: x.red, datos: datos, escucha: "127.0.0.1:0", ficheros: []string{x.ficheros}, sinRecargas: true}
	if err := o.leerSillas(carteras, otras); err != nil {
		x.t.Fatal(err)
	}
	s, err := nuevoServidor(context.Background(), o)
	if err != nil {
		x.t.Fatal(err)
	}
	s.cadena.c = x.mem
	h := httptest.NewServer(s.mux)
	x.t.Cleanup(func() { h.Close(); s.cerrar() })
	s.gestor.ponerBases([]string{h.URL})
	x.poner(s)
	return s, h.URL
}

// poner da una vuelta: lee la cadena, copia anuncios, abre o cierra puestos y anuncia los suyos.
func (x *redDePrueba) poner(s *servidor) {
	x.t.Helper()
	ctx := context.Background()
	if err := s.sil.Refrescar(ctx); err != nil {
		x.t.Fatal(err)
	}
	s.sil.Copiar(ctx)
	if err := s.gestor.revisar(ctx); err != nil {
		x.t.Fatal(err)
	}
	s.gestor.anunciar(ctx, false)
}

func (s *servidor) lleva(i int) bool {
	s.gestor.mu.RLock()
	defer s.gestor.mu.RUnlock()
	return s.gestor.abiertas[i] != nil
}

func dijo(s *servidor, que string) bool {
	return strings.Contains(strings.Join(s.diario.lineas(), "\n"), que)
}

func carteraDePrueba(t *testing.T) (string, common.Address) {
	t.Helper()
	d := t.TempDir()
	w, err := cartera.Crear(filepath.Join(d, cartera.Fichero), "")
	if err != nil {
		t.Fatal(err)
	}
	return d, w.Cuenta()
}

// Un servidor lleva el puesto que ocupa una de sus carteras mientras lo ocupe, sin reiniciarse.
func TestPuestoSeAbreYSeCierraSolo(t *testing.T) {
	x := nuevaRedDePrueba(t, "abre", nil)
	dir, cuenta := carteraDePrueba(t)
	s, url := x.servidor(t.TempDir(), nil, dir)
	pedir := func() (int, string) {
		r, err := http.Get(url + "/a6/v1/salud")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	if c, b := pedir(); s.lleva(5) || c != 503 || !strings.Contains(b, "no_aqui") {
		t.Fatalf("aún no ocupa nada: %d %s", c, b)
	}
	ctx := context.Background()
	if err := x.mem.Sentar(ctx, 5, cuenta); err != nil {
		t.Fatal(err)
	}
	if s.gestor.faltanPorAbrir() {
		t.Error("todavía no sabe que es suyo")
	}
	ok(t, s.sil.Refrescar(ctx))
	if !s.gestor.faltanPorAbrir() { // mientras tanto no se le aplica el tope de disco de una puerta (registros.go)
		t.Error("sabe que es suyo y que aún no lo ha abierto")
	}
	x.poner(s)
	if c, _ := pedir(); !s.lleva(5) || c != 200 || s.gestor.faltanPorAbrir() {
		t.Fatal("la cadena dice que es suyo y no lo ha abierto")
	}
	// Los datos van en la carpeta de esta red y de este titular.
	l := strings.ToLower(x.red.Contratos.Liquidador)
	d := filepath.Join(s.o.datos, l[2:12], fmt.Sprintf("silla6-%s", sobre.Dir(cuenta)[2:12]))
	if r, err := asiento.RedDe(filepath.Join(d, "nada")); err != nil || r != "" {
		t.Fatal("una carpeta sin datos no es de ninguna red", r, err)
	}
	if _, err := os.Stat(filepath.Join(d, "puesto.db")); err != nil {
		t.Fatal(err)
	}
	// Cualquiera ve dónde está, firmado por él.
	v := s.sil.Lista().Sillas[5]
	if v.Sobre == nil || v.URL != url+"/a6" || v.Quien != sobre.Dir(cuenta) {
		t.Fatalf("%+v", v)
	}
	r, err := http.Get(url + "/v1/sillas")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var y struct{ Sillas []struct{ Quien, URL string } }
	if json.NewDecoder(r.Body).Decode(&y) != nil || len(y.Sillas) != 9 || y.Sillas[5].Quien != sobre.Dir(cuenta) {
		t.Fatalf("%+v", y)
	}
	if err := x.mem.Sentar(ctx, 5, common.Address{9}); err != nil {
		t.Fatal(err)
	}
	x.poner(s)
	if c, _ := pedir(); s.lleva(5) || c != 503 || !dijo(s, "otra cuenta ocupa ahora este puesto") || s.gestor.faltanPorAbrir() {
		t.Fatal("ya no es suyo y sigue abierto, o no lo ha dicho")
	}
}

// cobra hace que una cuenta haya cobrado una semana: sin eso no se puede pedir ningún puesto.
func (x *redDePrueba) cobra(cuenta common.Address) {
	x.t.Helper()
	ctx, dia := context.Background(), x.red.Perfil.Dia
	no := func(err error) {
		if err != nil {
			x.t.Helper()
			x.t.Fatal(err)
		}
	}
	x.adelanto.Add(37*dia + 1)
	p := merkle.Pago{Cuenta: cuenta, Nuevas: big.NewInt(17), Uso: new(big.Int)}
	a, err := merkle.Nuevo([]merkle.Pago{p})
	no(err)
	inf := cadena.Informe{U: big.NewInt(1), Uso: new(big.Int), Raiz: a.Raiz()}
	res, err := x.mem.ResumenInforme(ctx, inf)
	no(err)
	var f [9][]byte
	for i := range 6 {
		f[i], err = cadena.FirmarResumen(x.puestos[i], res)
		no(err)
	}
	_, err = x.mem.Publicar(ctx, inf, f)
	no(err)
	x.adelanto.Add(3*dia + 1)
	_, err = x.mem.Finalizar(ctx)
	no(err)
	h, err := a.Prueba(cuenta)
	no(err)
	_, err = x.mem.Cobrar(ctx, []cadena.Cobro{{Pago: p, Prueba: h}})
	no(err)
}

// La cartera de quien ha trabajado está en la carpeta «carteras» del servidor. En cuanto se cumplen los 7 DIA de su petición, se
// sienta: con días de verdad se mira cada varios minutos, y ese rato de más lo aprovecharía quien tiene la silla para vetar.
func TestOcupaEnCuantoSeCumpleElPlazo(t *testing.T) {
	x := nuevaRedDePrueba(t, "ocupa", nil, func(p *perfil.Perfil) { p.Dia, p.RondasTurno = 86400, 200 })
	dia, datos := x.red.Perfil.Dia, t.TempDir()
	ctx, fin := context.WithTimeout(context.Background(), 30*time.Second)
	defer fin()
	dir := filepath.Join(datos, "carteras", "ana")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	w, err := cartera.Crear(filepath.Join(dir, cartera.Fichero), "")
	if err != nil {
		t.Fatal(err)
	}
	x.cobra(w.Cuenta())
	x.adelanto.Add(61 * dia) // nadie ha dado señales
	if _, err := x.mem.Como(w.Cuenta()).Aspirar(ctx, 7); err != nil {
		t.Fatal(err)
	}
	s, _ := x.servidor(datos, nil)
	s.o.pedirSillas = true
	x.adelanto.Add(7*dia - 4)
	fuera := make(chan error, 1)
	go func() { fuera <- s.gestor.correr(ctx) }()
	for ini := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		l, err := x.mem.Asientos(ctx)
		if err != nil || time.Since(ini) > 15*time.Second {
			t.Fatal("no se ha sentado al cumplirse el plazo", err)
		}
		if l[7].Quien == w.Cuenta() {
			break
		}
	}
	fin()
	<-fuera
}

// Dos servidores con la misma cartera: darían acuses distintos por el mismo puesto. Se queda el que lo ha
// anunciado el último; el otro lo cierra y lo dice.
func TestDosServidoresConLaMismaClave(t *testing.T) {
	x := nuevaRedDePrueba(t, "dos", nil)
	dir, cuenta := carteraDePrueba(t)
	if err := x.mem.Sentar(context.Background(), 2, cuenta); err != nil {
		t.Fatal(err)
	}
	a, urlA := x.servidor(t.TempDir(), nil, dir)
	if !a.lleva(2) || a.sil.URL(2) != urlA+"/a3" {
		t.Fatal("el primero debía llevarlo")
	}
	time.Sleep(5 * time.Millisecond)
	b, urlB := x.servidor(t.TempDir(), []string{urlA}, dir)
	if !b.lleva(2) || b.sil.URL(2) != urlB+"/a3" {
		t.Fatal("el segundo, que se ha puesto a propósito, debía llevarlo ahora")
	}
	if a.sil.URL(2) != urlB+"/a3" {
		t.Fatal("el segundo no se lo ha dicho al primero")
	}
	for range 3 {
		x.poner(a)
		x.poner(b)
	}
	if a.lleva(2) || !b.lleva(2) || !dijo(a, "otro servidor lleva este puesto con la misma clave") {
		t.Fatalf("debe quedar solo el último: a=%v b=%v", a.lleva(2), b.lleva(2))
	}
	if a.sil.URL(2) != urlB+"/a3" || b.sil.URL(2) != urlB+"/a3" {
		t.Fatal("la dirección buena es la del último")
	}
}

// Un servidor con las mismas claves pasa de una red a otra. Cada una tiene sus datos y ninguna estorba.
func TestDatosDeCadaRed(t *testing.T) {
	datos := t.TempDir()
	k, err := claves.AbrirOCrear(datos, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	antes, _ := os.ReadFile(filepath.Join(datos, "claves.json"))
	una, otra := nuevaRedDePrueba(t, "una", k), nuevaRedDePrueba(t, "otra", k)
	carpeta := func(x *redDePrueba) string {
		return filepath.Join(datos, strings.ToLower(x.red.Contratos.Liquidador)[2:12], "puesto1")
	}
	red := func(d string) string {
		r, err := asiento.RedDe(d)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// Datos de un programa anterior, que no separaba las redes: son de la primera.
	s, _ := una.servidor(datos, nil)
	s.cerrar()
	if err := os.Rename(carpeta(una), filepath.Join(datos, "puesto1")); err != nil {
		t.Fatal(err)
	}
	// Se pasa a la segunda: esos datos no son suyos, así que ni los usa ni los toca.
	s, _ = otra.servidor(datos, nil)
	if !s.lleva(0) {
		t.Fatal("no ha abierto su puesto en la red nueva")
	}
	s.cerrar()
	if red(carpeta(otra)) != otra.red.Contratos.Liquidador || red(filepath.Join(datos, "puesto1")) != una.red.Contratos.Liquidador {
		t.Fatal("ha mezclado los datos de dos redes")
	}
	// Se vuelve a la primera: encuentra los suyos y los pone en su sitio.
	s, _ = una.servidor(datos, nil)
	if !s.lleva(0) || !dijo(s, "llevados a la carpeta de su red") {
		t.Fatal("no ha recuperado los datos de antes")
	}
	s.cerrar()
	if red(carpeta(una)) != una.red.Contratos.Liquidador || red(filepath.Join(datos, "puesto1")) != "" || red(carpeta(otra)) != otra.red.Contratos.Liquidador {
		t.Fatal("los datos no están donde deben")
	}
	if b, _ := os.ReadFile(filepath.Join(datos, "claves.json")); string(b) != string(antes) {
		t.Fatal("las claves no se tocan")
	}
}

// Una puerta apuntada a mano solo puede ser una dirección de internet de verdad.
func TestPuertaAManoInterna(t *testing.T) {
	x := nuevaRedDePrueba(t, "mano", nil)
	x.red.Perfil.Nombre = "ensayo-publico"
	for _, u := range []string{"http://127.0.0.1:80", "https://10.0.0.1", "https://localhost", "https://[::1]:8443", "ftp://ejemplo.org"} {
		o := opcionesServidor{red: x.red}
		if err := o.leerSillas(nil, []string{u}); err == nil {
			t.Errorf("--otras-puertas %s no debía valer", u)
		}
		o.url = u
		if err := o.leerSillas(nil, nil); err == nil {
			t.Errorf("--url %s no debía valer", u)
		}
	}
	if _, err := enlace.LimpiarPuerta("https://red.ejemplo.org/", false); err != nil {
		t.Fatal(err)
	}
}
