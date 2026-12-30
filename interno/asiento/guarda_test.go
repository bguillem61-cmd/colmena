package asiento

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/guarda"
	"colmena/interno/libro"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
)

// Una persona guarda las cuentas en su ordenador, por una puerta normal. Los nueve puestos las pierden y ella se las
// devuelve: con eso basta para que se vuelva a saber quién repasa.
func TestUnaPersonaGuardaLasCuentas(t *testing.T) {
	b := nuevoBanco(t)
	_, e := b.conHistoria(4)
	p, err := puerta.Nuevo(puerta.Config{Red: b.r.Red, Clave: b.r.Arbitro, Registro: b.reg, Ahora: b.reloj.ahora})
	if err != nil {
		t.Fatal(err)
	}
	buena := httptest.NewServer(p.Rutas())
	defer buena.Close()
	// Otra puerta enseña unas cuentas con los puntos cambiados y dice que a nadie le falta nada.
	mala := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/cola") {
			http.NotFound(w, r)
			return
		}
		x := httptest.NewRecorder()
		q := r.Clone(r.Context())
		q.Header.Del("Accept-Encoding")
		p.Rutas().ServeHTTP(x, q)
		var c enlace.ConCola
		json.Unmarshal(x.Body.Bytes(), &c)
		json.NewEncoder(w).Encode(enlace.ConCola{Cola: string(porDiez([]byte(c.Cola)))})
	}))
	defer mala.Close()
	puertas := []string{mala.URL}
	g := &guarda.Guarda{Dir: t.TempDir(), Red: b.r.Reglas.TextoRed(), Cadena: b.mem, HTTP: enlace.NuevoHTTP(true), Puertas: func() []string { return puertas }}
	ctx := context.Background()
	if v, err := g.Dar(ctx); err != nil || v.Guardadas != 0 || v.Faltan == 0 {
		t.Fatalf("con una puerta que miente no se guarda nada: %+v %v", v, err)
	}
	puertas = append(puertas, buena.URL)
	v, err := g.Dar(ctx)
	if err != nil || v.Guardadas == 0 || v.Nuevas != v.Guardadas || v.Faltan != 0 || v.Devueltas != 0 {
		t.Fatalf("%+v %v", v, err)
	}
	todas := v.Guardadas
	if v, err = g.Dar(ctx); err != nil || v.Nuevas != 0 || v.Guardadas != todas {
		t.Fatalf("la segunda vuelta no baja nada: %+v %v", v, err)
	}
	// Si se han estropeado en el disco, al arrancar el programa se vuelven a pedir.
	r := filepath.Join(g.Dir, "0.gz")
	bien, err := os.ReadFile(r)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(r, bien[:len(bien)/2], 0o600)
	g = &guarda.Guarda{Dir: g.Dir, Red: g.Red, Cadena: g.Cadena, HTTP: g.HTTP, Puertas: g.Puertas}
	if v, err := g.Dar(ctx); err != nil || v.Nuevas != 1 || v.Guardadas != todas {
		t.Fatalf("%+v %v", v, err)
	}
	b.vaciar(0, todos()...)
	b.reloj.mas(5 * time.Second)
	if _, err := b.as[4].historia(ctx, e); err == nil {
		t.Fatal("la prueba no sirve: los puestos conservan las cuentas")
	}
	if v, err := g.Dar(ctx); err != nil || v.Devueltas != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	for i, a := range b.as {
		if h, err := a.historia(ctx, e); err != nil || h.Perdida || len(h.Puntos) != 4 {
			t.Fatalf("el puesto %d sigue sin saber quién repasa: %+v %v", i+1, h, err)
		}
	}
}

// Con la cola de unas cuentas se sigue pagando, pero no se pueden repetir. Cuando los autores vuelven a entregar los trabajos,
// el puesto rehace el texto entero, y una cola ya no lo pisa.
func TestDeLaColaAlTextoEntero(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos := b.nodos(3)
	suyo := map[string]enlace.FinalCompleto{}
	b.epoca(0, nodos)
	b.guardar(0, suyo)
	b.madurar(0)
	b.hastaPagada(0, 60)
	_, entero := b.get(5, "/v1/epocas/0/resumen")
	var cola enlace.ConCola
	if _, c := b.get(5, "/v1/epocas/0/cola"); json.Unmarshal(c, &cola) != nil || len(cola.Cola) >= len(entero) {
		t.Fatalf("%d bytes de cola y %d de texto", len(cola.Cola), len(entero))
	}
	b.relevo(b.reloj.ahora().Unix() + 70*b.r.Red.Perfil.Dia)
	for i := range 7 {
		if c, z := b.post(i, "/v1/epocas/0/cola", cola, nil); c != 200 {
			t.Fatalf("%d %+v", c, z)
		}
	}
	b.pasos(3, 2*time.Second)
	r, _ := libro.LeerResumen(entero)
	texto := func(i int) string { x, _ := b.as[i].alm.texto(0, r.Datos[:]); return string(x) }
	for i := range 7 {
		if s, _, err := b.as[i].alm.epoca(0); err != nil || s.Estado != ePagada || s.Datos == "" || s.Puntos != r.Puntos || texto(i) != cola.Cola {
			t.Fatalf("puesto %d: %v %+v %q", i+1, err, s, texto(i))
		}
	}
	n := 0
	for _, enCola := range []bool{true, false} { // los que nombra la cola, antes: aunque estén todos, faltan los demás
		for id, f := range suyo {
			if strings.Contains(cola.Cola, id) != enCola {
				continue
			}
			for _, i := range []int{0, n % 7} {
				if c, x := b.post(i, "/v1/finales?con=objeto", f, nil); c != 200 {
					t.Fatalf("les falta y no lo quieren: %d %s", c, x.Error)
				}
			}
			n++
		}
		b.reloj.mas(b.as[0].t.Copiar + time.Second)
	}
	b.pasos(12, 2*time.Second)
	for i := range 7 {
		if texto(i) != string(entero) {
			t.Fatalf("el puesto %d no lo ha rehecho: %+v", i+1, b.as[i].Estado().Problemas)
		}
	}
	if err := b.as[0].alm.ponerTexto(0, r.Datos, []byte(cola.Cola)); err != nil || texto(0) != string(entero) {
		t.Fatal("la cola ha pisado el texto entero", err)
	}
}
