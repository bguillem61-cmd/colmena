package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/descarga"
	"colmena/interno/ensenar"
	"colmena/interno/examenes"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// escuela son tres servidores de verdad, con los nueve puestos, en una semana que se está examinando ahora mismo.
type escuela struct {
	red     perfil.Red
	e       examenes.Encargo
	g       [3]*examenes.Guarda
	apagado [3]atomic.Bool
	unid    map[common.Address]int64
}

func nuevaEscuela(t *testing.T) *escuela {
	b := nuevoTribunal(t, 600)
	x := &escuela{red: b.red, unid: map[common.Address]int64{}}
	x.red.Contratos.Genesis = time.Now().Unix() - 5*x.red.Perfil.Epoca() - 2*x.red.Perfil.Dia // la semana 4 acabó hace dos DIA
	for i := range 3 {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if x.apagado[i].Load() {
				http.Error(w, "apagado", http.StatusServiceUnavailable)
				return
			}
			if k := strings.Index(r.URL.Path, "/v1/"); k >= 0 {
				r.URL.Path = r.URL.Path[k:]
			}
			conExamenes(http.NotFoundHandler(), x.g[i]).ServeHTTP(w, r)
		}))
		t.Cleanup(s.Close)
		for j := i; j < len(x.red.Puestos); j += 3 {
			x.red.Puestos[j].URL = s.URL + b.red.Puestos[j].URL[strings.LastIndex(b.red.Puestos[j].URL, "/"):]
		}
	}
	x.e = b.e
	x.e.Ronda = examenes.PlazosDe(x.red, 4).Ronda()
	for _, n := range []string{"ana", "luis", "eva"} {
		x.unid[common.HexToAddress(cuentaDe(n))] = 100
	}
	for i := range 3 {
		x.g[i] = examenes.NuevaGuarda(t.TempDir(), x.red, slog.New(slog.DiscardHandler))
	}
	return x
}

func (x *escuela) dicen(t *testing.T, i int, e examenes.Encargo) {
	t.Helper()
	if err := x.g[i].Poner(e, sha256.Sum256([]byte("azar")), x.unid); err != nil {
		t.Fatal(err)
	}
}

func (x *escuela) alumno(t *testing.T, n string) *examinador {
	t.Helper()
	sil, err := vivas.Fijas(x.red)
	if err != nil {
		t.Fatal(err)
	}
	return &examinador{red: x.red, datos: t.TempDir(), firma: firmanteClave{llaveDe(n)}, h: http.DefaultClient, sil: sil, hace: map[uint32]examenes.Encargo{}}
}

func (x *escuela) tienen() (n [3]int) {
	for i, g := range x.g {
		s, _ := g.De(4)
		n[i] = len(s.Tengo)
	}
	return n
}

// Se examina lo que dicen cinco de los nueve puestos, y nada más: con menos no se deja de enseñar.
func TestExaminaSoloLoQueDicenCinco(t *testing.T) {
	x, ctx := nuevaEscuela(t), context.Background()
	ana := x.alumno(t, "ana")
	nada := func(que string) {
		t.Helper()
		if q, err := ana.Toca(ctx); q != nil || err != nil {
			t.Errorf("%s: %+v %v", que, q, err)
		}
	}
	nada("nadie dice nada")
	x.dicen(t, 0, x.e)
	nada("solo lo dicen tres puestos")
	otra := x.e
	otra.Despues = strings.Repeat("9", 64)
	x.dicen(t, 1, otra)
	nada("tres dicen una cosa y tres, otra")
	x.dicen(t, 2, x.e)
	q, err := ana.Toca(ctx)
	if err != nil || q == nil || q.Semana != 4 || q.Preguntas != x.e.Preguntas || string(q.Cabeza) != string(examenes.Cabeza{Encargo: x.e, Cuenta: cuentaDe("ana")}.Linea()) {
		t.Fatalf("lo dicen seis: %+v %v", q, err)
	}
	if q, _ := x.alumno(t, "quien no ha enseñado").Toca(ctx); q != nil {
		t.Error("le toca a quien no ha salido en el sorteo")
	}
	x.apagado[0].Store(true)
	nada("de los seis solo contestan tres")
	x.apagado[0].Store(false)
	// Si le tocan dos semanas, primero la más vieja, que vence antes.
	vieja := x.e
	vieja.Semana, vieja.Ronda = 3, examenes.PlazosDe(x.red, 3).Ronda()
	x.dicen(t, 0, vieja)
	x.dicen(t, 2, vieja)
	for range 20 {
		if q, err := ana.Toca(ctx); err != nil || q == nil || q.Semana != 3 {
			t.Fatalf("con dos semanas a la vez: %+v %v", q, err)
		}
	}
	// Salvo que ya no le dé tiempo a acabarla: entonces, la siguiente. Y si no le da tiempo a ninguna, sigue enseñando.
	ana.tarda = 3 * time.Hour
	if q, err := ana.Toca(ctx); err != nil || q == nil || q.Semana != 4 {
		t.Errorf("sin tiempo para la vieja: %+v %v", q, err)
	}
	ana.tarda = 10 * time.Hour
	nada("sin tiempo para ninguna")
}

// Cuatro semanas atrasadas con un DIA de 48 segundos y sin saber cuánto se tarda, como en la prueba de verdad del 31 de diciembre: las que ya no se pueden acabar no le quitan el sitio a la última.
func TestNoEmpiezaUnExamenQueVaAVencer(t *testing.T) {
	x := &examinador{red: nuevoTribunal(t, 48).red}
	ahora := x.red.Contratos.Genesis + 6*x.red.Perfil.Epoca() + 90 // hace minuto y medio que acabó la semana 5
	for semana, da := range map[uint32]bool{2: false, 3: false, 4: true, 5: true} {
		if x.daTiempo(semana, ahora) != da {
			t.Errorf("la semana %d: dice que da tiempo %v", semana, !da)
		}
	}
	x.tarda = 5*time.Minute + 25*time.Second // lo que tardó una RTX 3090. Después de la 4, la 5
	if !x.daTiempo(4, ahora) || !x.daTiempo(5, ahora+330) {
		t.Error("no le da tiempo a hacer las dos seguidas")
	}
}

// Lo que contesta se lo da a todos los servidores, una sola vez. Al que estaba apagado, cuando vuelve, sin contestarlo de nuevo. También si entre medias se ha cerrado el programa.
func TestEntregaElExamenATodosUnaVez(t *testing.T) {
	x, ctx := nuevaEscuela(t), context.Background()
	for i := range 3 {
		x.dicen(t, i, x.e)
	}
	ana := x.alumno(t, "ana")
	q, err := ana.Toca(ctx)
	if err != nil || q == nil {
		t.Fatal(q, err)
	}
	f := filepath.Join(t.TempDir(), "examen.jsonl")
	if err := os.WriteFile(f, append(q.Cabeza, "\n"+contestado(x.e, "lo que contesta")...), 0o600); err != nil {
		t.Fatal(err)
	}
	x.apagado[1].Store(true)
	if err := ana.Entregar(ctx, q, f); err != nil {
		t.Fatal(err)
	}
	if n := x.tienen(); n != [3]int{1, 0, 1} {
		t.Error("lo tienen ", n)
	}
	if q, err := ana.Toca(ctx); q != nil || err != nil {
		t.Error("le vuelve a tocar: ", q, err)
	}
	x.apagado[1].Store(false)
	otraVez := x.alumno(t, "ana")
	otraVez.datos = ana.datos
	if q, err := otraVez.Toca(ctx); q != nil || err != nil {
		t.Error("lo quiere contestar otra vez: ", q, err)
	}
	if n := x.tienen(); n != [3]int{1, 1, 1} {
		t.Error("al que volvió no se lo ha dado: ", n)
	}
	s, _ := x.g[1].De(4)
	if err := s.Tengo[0].Firmado.Es(x.e); err != nil || s.Tengo[0].Sha256 != sobre.ID(append(q.Cabeza, "\n"+contestado(x.e, "lo que contesta")...)) {
		t.Error(err, s.Tengo[0])
	}
	// Otro distinto de la misma persona no entra en ningún sitio.
	if err := os.WriteFile(f, append(q.Cabeza, "\nmejor esto\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, fi, err := ana.hecho(x.e); err != nil || len(b) == 0 || fi.Cuenta != cuentaDe("ana") {
		t.Error("no guarda lo que entregó: ", err)
	}
	ana.Entregar(ctx, q, f)
	for i, g := range x.g {
		if s, _ := g.De(4); len(s.Tengo) != 1 || s.Tengo[0].Sha256 != sobre.ID(append(q.Cabeza, "\n"+contestado(x.e, "lo que contesta")...)) {
			t.Errorf("el servidor %d ha cambiado de examen", i)
		}
	}
}

// Lo que hay que examinar se baja sin que nadie lo espere: mientras, dice por dónde va. Una vez aquí, ya no hace falta ninguna puerta.
func TestBajaLoQueHayQueExaminarSinEsperar(t *testing.T) {
	x := nuevaEscuela(t)
	ficha, sabe := []byte(`{"v":1}`), bytes.Repeat([]byte("aprendido "), 300_000) // 3 MB
	da := map[string][]byte{sobre.ID(ficha): ficha, sobre.ID(sabe): sabe}
	sigue := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, hay := da[strings.TrimPrefix(r.URL.Path, "/v1/ficheros/")]
		if !hay {
			http.NotFound(w, r)
			return
		}
		if len(b) > 1<<20 && r.Header.Get("Range") != "bytes=0-0" { // manda un trozo y se queda pensando
			w.Header().Set("Content-Length", fmt.Sprint(len(b)))
			w.Write(b[:1_000_000])
			w.(http.Flusher).Flush()
			<-sigue
			w.Write(b[1_000_000:])
			return
		}
		http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(b))
	}))
	defer s.Close()
	ana := x.alumno(t, "ana")
	ana.red.Manifiesto = sobre.ID(ficha)
	ana.traer = &vigencias.Bajadas{HTTP: enlace.NuevoHTTP(true), Puertas: func() []string { return []string{s.URL} }, Dir: t.TempDir(), Vive: t.Context()}
	e := x.e
	e.Despues = sobre.ID(sabe)
	ana.hace[4] = e
	q := &ensenar.Examen{Semana: 4}
	ini := time.Now()
	ya, va := ana.Listo(t.Context(), q)
	if ya || !strings.Contains(va, "lo que ha aprendido la carrera: van ") || !strings.Contains(va, " de 3") || time.Since(ini) > 10*time.Second {
		t.Errorf("a mitad dice %v «%s», en %s", ya, va, time.Since(ini))
	}
	close(sigue)
	for ini = time.Now(); !ya && time.Since(ini) < 10*time.Second; {
		ya, va = ana.Listo(t.Context(), q)
	}
	if !ya {
		t.Fatal("no acaba: ", va)
	}
	s.Close()
	if b, err := ana.traer.DeCualquiera(t.Context(), e.Despues, ""); err != nil || !bytes.Equal(b, sabe) {
		t.Error("con la puerta apagada no lo tiene: ", err)
	}
	ana.hace[4] = x.e // algo que no tiene nadie
	if ya, va = ana.Listo(t.Context(), q); ya || !strings.Contains(va, "lo que ha aprendido la carrera: ") {
		t.Errorf("sin nadie que lo tenga dice %v «%s»", ya, va)
	}
}

// A una aspirante la presenta cualquiera. Una con un modelo que no se acaba de bajar, o que falla siempre, no deja sin examen a las que vienen detrás: con un fichero que cambie una letra, quien quiera puede ir la primera
// de la lista. El de la IA de la red va siempre delante.
func TestUnaAspiranteNoLeQuitaElTurnoAOtra(t *testing.T) {
	x, ctx := nuevaEscuela(t), context.Background()
	primera, segunda := x.e, x.e
	primera.Aspirante, segunda.Aspirante = strings.Repeat("0", 64), strings.Repeat("f", 64)
	dicen := func(e examenes.Encargo) {
		for _, g := range x.g {
			ok(t, g.Para(e.Aspirante).Poner(e, sha256.Sum256([]byte("azar")), x.unid))
		}
	}
	dicen(primera)
	dicen(segunda)
	ana := x.alumno(t, "ana")
	ana.traer = &vigencias.Bajadas{HTTP: http.DefaultClient, Puertas: func() []string { return nil }, Dir: t.TempDir(), Vive: t.Context()} // lo de examinar no lo tiene nadie
	toca := func() *ensenar.Examen {
		t.Helper()
		q, err := ana.Toca(ctx)
		if err != nil || q == nil {
			t.Fatal("no le toca ninguno", err)
		}
		return q
	}
	for vez, quiero := range []string{primera.Aspirante, segunda.Aspirante, primera.Aspirante, segunda.Aspirante} { // si ninguna se puede empezar, por turno
		q := toca()
		if q.Aspirante != quiero {
			t.Fatalf("a la vez %d le toca la %.4s y es la %.4s", vez, q.Aspirante, quiero)
		}
		if ya, _ := ana.Listo(ctx, q); ya {
			t.Fatal("dice que está lo que no tiene nadie")
		}
	}
	ana.Relegar(toca(), true) // ha fallado tres veces
	for range 3 {
		q := toca()
		if q.Aspirante != segunda.Aspirante {
			t.Fatal("vuelve a dar una que ya no se intenta más")
		}
		ana.Listo(ctx, q) // y tampoco se puede empezar
	}
	dicen(x.e)
	for range 3 {
		q := toca()
		if q.Aspirante != "" {
			t.Fatal("el de la IA de la red va detrás del de una aspirante")
		}
		ana.Listo(ctx, q)
		ana.Relegar(q, true)
	}
}

// El modelo de una aspirante lo elige quien la presenta, y lo bajan los que la examinan sin que nadie se lo pregunte. No tapa a otro que se llame igual, no llena el disco ni se baja si aquí no cabe.
func TestElModeloDeUnaAspiranteNoEstropeaNada(t *testing.T) {
	suyo, veces := bytes.Repeat([]byte("modelo "), 1000), atomic.Int32{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		veces.Add(1)
		http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(suyo))
	}))
	defer s.Close()
	x := &examinador{datos: t.TempDir(), h: enlace.NuevoHTTP(true), traer: &vigencias.Bajadas{Vive: t.Context()}}
	dir := descarga.CarpetaModelos(x.datos)
	ok(t, os.MkdirAll(dir, 0o755))
	pon := func(nombre string, b []byte, hace time.Duration) string {
		f := filepath.Join(dir, nombre)
		ok(t, os.WriteFile(f, b, 0o644))
		ok(t, os.Chtimes(f, time.Now().Add(-hace), time.Now().Add(-hace)))
		return f
	}
	esta := func(f string) bool { _, err := os.Stat(f); return err == nil }
	var m tipos.Manifiesto
	m.Modelo.Archivo, m.Modelo.Sha256, m.Modelo.Bytes, m.Modelo.Fuentes = "el-de-la-red.gguf", sobre.ID(suyo), int64(len(suyo)), []string{s.URL + "/x"}
	trae := func(m tipos.Manifiesto, tarjeta int) (string, string) {
		t.Helper()
		for fin := time.Now().Add(20 * time.Second); time.Now().Before(fin); time.Sleep(10 * time.Millisecond) {
			y := m
			ya, va := x.bajarModelo(&y, tarjeta)
			if ya {
				return y.Modelo.Archivo, ""
			}
			if !strings.Contains(va, "van ") {
				return "", va
			}
		}
		t.Fatal("no acaba")
		return "", ""
	}
	red := pon("el-de-la-red.gguf", []byte("el de la red"), time.Hour)
	viejos := []string{pon("examinar-"+strings.Repeat("a", 16)+".gguf", []byte("a"), 4*time.Hour), pon("examinar-"+strings.Repeat("b", 16)+".gguf.bbbbbbbbbbbb.parcial", []byte("b"), 3*time.Hour), pon("examinar-"+strings.Repeat("c", 16)+".gguf", []byte("c"), 2*time.Hour)}
	nombre, falla := trae(m, 24)
	if falla != "" || nombre != "examinar-"+sobre.ID(suyo)[:16]+".gguf" {
		t.Fatalf("se llama %q (%s)", nombre, falla)
	}
	if b, _ := os.ReadFile(red); string(b) != "el de la red" {
		t.Error("ha tapado el modelo de la red")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, nombre)); !bytes.Equal(b, suyo) {
		t.Error("no es el suyo")
	}
	if esta(viejos[0]) || !esta(viejos[1]) || !esta(viejos[2]) {
		t.Error("caben tres, contando el nuevo: se va el más viejo y solo ese")
	}
	// Si ya está con su nombre, porque aquí también se le enseña, vale ese, y no se baja nada.
	pon("la-suya.gguf", suyo, 0)
	n := veces.Load()
	x.modelos, m.Modelo.Archivo = nil, "la-suya.gguf"
	if nombre, falla := trae(m, 24); nombre != "la-suya.gguf" || falla != "" || veces.Load() != n {
		t.Errorf("lo vuelve a bajar: %q (%s)", nombre, falla)
	}
	// Uno que no cabe en la tarjeta que dice que pide no se baja, ni uno que no cabe en el disco.
	x.modelos, m.Modelo.Archivo, m.Modelo.Sha256, m.Modelo.Bytes = nil, "otro.gguf", strings.Repeat("e", 64), 25<<30
	if _, falla := trae(m, 24); !strings.Contains(falla, "no lo bajo") || veces.Load() != n {
		t.Errorf("baja uno mayor que la tarjeta: %q", falla)
	}
	m.Modelo.Bytes = 1 << 60
	if _, falla := trae(m, 1<<31); !strings.Contains(falla, "no lleno el disco") || veces.Load() != n {
		t.Errorf("llena el disco: %q", falla)
	}
}

// Lo que pasa cuando la red usa la pequeña y se examina a la grande, que es otro modelo: las dos vienen en el programa. Si la grande no cabe en la tarjeta de aquí, no se baja, y se dice qué tarjeta pide.
func TestQueModelosHacenFaltaParaExaminarALaGrande(t *testing.T) {
	de := func(nombre string) (a aspirantes.Aspirante, m tipos.Manifiesto) {
		for _, a := range aspirantes.Dentro() {
			if m, err := a.Modelo(); err == nil && strings.HasPrefix(m.Modelo.Archivo, nombre) {
				return a, m
			}
		}
		t.Fatal("no está ", nombre)
		return
	}
	pequena, mp := de("qwen3.5-4b")
	grande, mg := de("qwen3.6-35b")
	x := &examinador{datos: t.TempDir(), h: http.DefaultClient, traer: &vigencias.Bajadas{Vive: t.Context()}}
	x.red.Perfil.Nombre = "publica"
	e := examenes.Encargo{Semana: 3, Ia: pequena.ID(), Aspirante: grande.ID()}
	q := &ensenar.Examen{Semana: 3, Aspirante: grande.ID(), Hay: 15}
	if ya, va := x.losModelos(t.Context(), e, q); !ya || len(x.modelos) > 0 || q.Tarjeta != grande.Pide.Tarjeta || q.Tarjeta <= q.Hay+1 {
		t.Errorf("con una tarjeta de 16 GB: %v %q, pide %d y baja %d", ya, va, q.Tarjeta, len(x.modelos))
	}
	q.Hay = 23 // así dice las suyas una de 24 GB
	x.modelos = map[string]*bajandoModelo{mg.Modelo.Sha256: {total: mg.Modelo.Bytes, hechos: 5e9}}
	if ya, va := x.losModelos(t.Context(), e, q); ya || va != "el modelo de la aspirante: van 5,0 GB de 22,4 GB" {
		t.Errorf("a medias: %v %q", ya, va)
	}
	x.modelos[mg.Modelo.Sha256] = &bajandoModelo{acabado: true, nombre: "el-de-aqui.gguf"}
	ya, va := x.losModelos(t.Context(), e, q)
	if !ya || q.Modelo == nil || q.Modelo.Modelo.Archivo != mp.Modelo.Archivo || q.Suyo == nil || q.Suyo.Modelo.Archivo != "el-de-aqui.gguf" || q.Suyo.Modelo.Sha256 != mg.Modelo.Sha256 {
		t.Errorf("ya está: %v %q %+v %+v", ya, va, q.Modelo, q.Suyo)
	}
	// Al revés, si la red ya usa ese modelo, no hace falta ninguno más.
	if ya, _ := x.losModelos(t.Context(), examenes.Encargo{Semana: 3, Ia: grande.ID(), Aspirante: grande.ID()}, q); !ya || q.Suyo != nil {
		t.Error("baja otra vez el de la red")
	}
}
