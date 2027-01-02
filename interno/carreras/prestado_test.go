package carreras

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
)

// tiene los pasos de una carrera de los que hay aquí lo que escribieron los equipos, por orden.
func (g *Guarda) tiene(id string) (pasos []int) {
	k := g.carrera(id)
	if k == nil {
		return nil
	}
	for i := range k.registros().Cadena {
		r := k.registros()
		l := (&premios.Registros{Conf: r.Conf, Cadena: r.Cadena[i : i+1]}).Escritos(0, 1<<60)
		if len(l) > 0 && len(k.faltan(l)) == 0 {
			pasos = append(pasos, i)
		}
	}
	return pasos
}

// Una puerta sin puestos guarda los registros por si a quien haga las cuentas le faltan. Presta el disco que dice, y ni un byte más: si no cabe todo, las cadenas enteras y lo más viejo, que es lo primero que se
// paga. Cuando se paga, lo de esa semana deja el sitio a lo siguiente. Y con lo que guarda, otro que llega cuando ya no queda nadie más puede hacer las cuentas.
func TestUnaPuertaPrestaSuDisco(t *testing.T) {
	ctx, a, b := t.Context(), quien("a"), quien("b")
	vieja, nueva := falsa.Nueva(t.TempDir(), "la vieja", quien("mesa"), ""), falsa.Nueva(t.TempDir(), "la nueva", quien("mesa"), "")
	for i := range 6 {
		vieja.Paso(int64(1000+100*i), false, []falsa.Aporte{{Quien: a, Fichas: 3000, Por: b}})
		nueva.Paso(int64(2000+100*i), false, []falsa.Aporte{{Quien: b, Fichas: 3000, Por: a}})
	}
	m1, m2 := httptest.NewServer(vieja), httptest.NewServer(nueva)
	var pagado atomic.Int64
	presta := Necesidad{Prestado: true, Viva: func(int64) bool { return true }, Pagada: func(ms int64) bool { return ms < pagado.Load() }}
	entera := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(m2.URL, m1.URL) })
	defer entera.Necesita(presta)()
	entera.Paso(ctx)
	if n := len(entera.tiene(vieja.ID)) + len(entera.tiene(nueva.ID)); n != 12 {
		t.Fatalf("con sitio de sobra guarda %d pasos de 12", n)
	}
	// La mitad de los ejercicios no cabe.
	var escritos int64
	for _, c := range []*falsa.Carrera{vieja, nueva} {
		fs, _ := filepath.Glob(filepath.Join(entera.c.Dir, c.ID, premios.DRespuestas, "*"))
		for _, f := range fs {
			i, _ := os.Stat(f)
			escritos += i.Size()
		}
	}
	var dice bytes.Buffer
	g := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Prestado, x.Registro = mesas(m2.URL, m1.URL), entera.ocupa-escritos/2, slog.New(slog.NewTextHandler(&dice, nil))
	})
	defer g.Necesita(presta)()
	for range 4 {
		g.Paso(ctx)
		if g.ocupa > g.l.Prestado {
			t.Fatalf("presta %d y ocupa %d", g.l.Prestado, g.ocupa)
		}
	}
	for _, c := range []*falsa.Carrera{vieja, nueva} {
		if u, ok := g.La(c.ID); !ok || u.Registros.Ultimo() != c.Ultimo() {
			t.Error("las cadenas van antes que nada")
		}
	}
	if s := dice.String(); strings.Count(s, "guardo lo más viejo") != 1 || strings.Contains(s, "SIN SITIO") {
		t.Errorf("lo dice una vez, y no como si fuera una avería: %s", s)
	}
	// Si lo nuevo llega antes, lo viejo le quita el sitio. Tampoco cabe todo, y también se dice.
	dice.Reset()
	hay := []string{m2.URL}
	otra := guarda(t, &comprobadorFalso{}, func(x *Config) {
		x.Mesas, x.Prestado, x.Registro = func(context.Context) []string { return hay }, entera.ocupa-escritos/2, slog.New(slog.NewTextHandler(&dice, nil))
	})
	defer otra.Necesita(presta)()
	otra.Paso(ctx)
	hay = append(hay, m1.URL)
	for range 3 {
		otra.Paso(ctx)
	}
	if s := dice.String(); strings.Count(s, "guardo lo más viejo") != 1 {
		t.Errorf("le ha quitado el sitio a lo nuevo y no lo dice una vez: %s", s)
	}
	v, n := g.tiene(vieja.ID), g.tiene(nueva.ID)
	if len(v) < 4 || !slices.Equal(v, []int{0, 1, 2, 3, 4, 5}[:len(v)]) || len(n) > 0 && len(v) < 6 || len(v)+len(n) > 6 {
		t.Errorf("de la vieja guarda los pasos %v, y de la nueva, %v: lo más viejo va primero", v, n)
	}
	// Se paga lo viejo: deja su sitio.
	pagado.Store(1600)
	for range 3 {
		g.Paso(ctx)
	}
	if v, n = g.tiene(vieja.ID), g.tiene(nueva.ID); len(v) != 0 || len(n) < 5 || n[0] != 0 {
		t.Errorf("pagada la vieja, guarda de ella %v y de la nueva %v", v, n)
	}
	// Ya no queda ninguna mesa ni ningún puesto: quien ocupa ahora uno lo encuentra en las puertas, y puede hacer las cuentas.
	m1.Close()
	m2.Close()
	m := http.NewServeMux()
	entera.Rutas(m)
	puerta := httptest.NewServer(m)
	defer puerta.Close()
	llega := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Puestos = func() []string { return []string{"http://127.0.0.1:1", puerta.URL} } })
	defer llega.Necesita(Necesidad{Viva: func(int64) bool { return true }})()
	llega.Paso(ctx)
	if s, err := llega.Semana(ctx, vieja.ID, vieja.Ultimo(), 0, 1<<60); err != nil || s.T == 0 {
		t.Errorf("el que llega no puede hacer las cuentas: %+v %v", s, err)
	}
}

// Sin decir cuánto, una parte de lo que haya libre.
func TestSePrestaUnaParteDeLoLibre(t *testing.T) {
	libre, err := descarga.Libre(t.TempDir())
	if err != nil {
		t.Skip(err)
	}
	for n, parte := range map[int64]int64{-2: int64(libre) / 2, -4: int64(libre) / 4} {
		g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Prestado, x.Limites.Total = n, 0 })
		if d := g.l.Prestado - parte; d < -(2<<30) || d > 2<<30 { // el disco lo usan otros a la vez
			t.Errorf("%d: presta %d y tocaban %d", n, g.l.Prestado, parte)
		}
	}
}

// En un servidor que además firma cuentas el préstamo no pinta nada: guarda todo lo que necesita.
func TestQuienFirmaNoGuardaDePrestado(t *testing.T) {
	c := deTresPasos(t, "una")
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas, x.Prestado = mesas(mesa.URL), 10 })
	defer g.Necesita(Necesidad{Prestado: true, Viva: func(int64) bool { return true }})()
	g.Paso(t.Context())
	if _, ok := g.La(c.ID); ok {
		t.Fatal("con diez bytes no cabe nada")
	}
	deja := g.Necesita(Necesidad{Viva: func(int64) bool { return true }})
	g.Paso(t.Context())
	if p := g.tiene(c.ID); len(p) != 3 {
		t.Errorf("le hacen falta los tres pasos y tiene %v", p)
	}
	deja()
	if err := g.hacerHueco(1, 0); err == nil {
		t.Error(fmt.Sprint("al dejar el puesto vuelve a contar lo que presta; ocupa ", g.ocupa))
	}
}

// Los ejercicios de una carrera son unos megas. Si se corta la bajada se sigue por donde iba, también con otro; quien se queda callado no la para; y lo que no es no se guarda.
func TestUnFicheroGrandeSigueDondeIba(t *testing.T) {
	antes := parado
	parado = 300 * time.Millisecond
	defer func() { parado = antes }()
	bueno := bytes.Repeat([]byte("una línea de ejercicios\n"), 1<<16) // 1,6 MB
	sha := sobre.ID(bueno)
	var dados atomic.Int64
	modo := "corta"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		x := *r
		switch {
		case modo == "miente":
			w.Write(bytes.Repeat([]byte("x"), len(bueno)))
			return
		case modo != "bien": // medio mega, y se acabó
			w.Header().Set("Content-Length", fmt.Sprint(len(bueno)))
			w.Write(bueno[:512<<10])
			w.(http.Flusher).Flush()
			if modo == "calla" {
				<-r.Context().Done()
			}
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(contador{w, &dados}, &x, "", time.Time{}, bytes.NewReader(bueno))
	}))
	defer s.Close()
	g := guarda(t, &comprobadorFalso{}, nil)
	d := t.TempDir()
	destino := filepath.Join(d, "banco.jsonl")
	baja := func() error {
		return fuente{g: g, http: http.DefaultClient, base: s.URL}.traer(t.Context(), "/banco.jsonl", destino, sha, 4<<20)
	}
	for _, m := range []string{"miente", "calla", "corta"} {
		modo = m
		t0 := time.Now()
		if err := baja(); err == nil || time.Since(t0) > 5*time.Second {
			t.Errorf("%s: %v, a los %v", m, err, time.Since(t0))
		}
	}
	modo = "bien"
	if err := baja(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(destino); !bytes.Equal(b, bueno) {
		t.Error("no es lo que era")
	}
	if n := dados.Load(); n > int64(len(bueno))-(500<<10) {
		t.Errorf("ya tenía medio mega y ha vuelto a bajar %d de %d bytes", n, len(bueno))
	}
	if l, _ := filepath.Glob(filepath.Join(d, "*")); len(l) != 1 {
		t.Errorf("sobra algo: %v", l)
	}
}

// Quien gotea no se queda con el turno de los demás. Lo que haya dado sirve para la próxima vez.
func TestQuienGoteaNoSeQuedaConElTurno(t *testing.T) {
	bueno := bytes.Repeat([]byte("una línea de ejercicios\n"), 1<<12)
	var pide atomic.Int64
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pide.Add(1) > 1 {
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(bueno))
			return
		}
		for _, x := range bueno {
			if _, err := w.Write([]byte{x}); err != nil || r.Context().Err() != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(5 * time.Millisecond)
		}
	}))
	defer s.Close()
	g := guarda(t, &comprobadorFalso{}, func(c *Config) { c.Limites.Peticion = 300 * time.Millisecond })
	d := t.TempDir()
	baja := func() error {
		return fuente{g: g, http: http.DefaultClient, base: s.URL}.traer(t.Context(), "/banco.jsonl", filepath.Join(d, "banco.jsonl"), sobre.ID(bueno), 4<<20)
	}
	t0 := time.Now()
	if err := baja(); err == nil || time.Since(t0) > 3*time.Second {
		t.Fatalf("%v, a los %v", err, time.Since(t0))
	}
	if l, _ := filepath.Glob(filepath.Join(d, ".mitad-*")); len(l) != 1 {
		t.Errorf("lo que ha dado no se queda: %v", l)
	}
	if err := baja(); err != nil {
		t.Error(err)
	}
}

// Quien da un trozo malo de un fichero grande y se calla no estropea lo que dan los demás, ni les echa la culpa.
func TestUnTrozoMaloNoEstropeaLoDeOtro(t *testing.T) {
	bueno := bytes.Repeat([]byte("una línea de ejercicios\n"), 1<<14)
	malo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(bueno)))
		w.Write([]byte("esto no es"))
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}))
	defer malo.Close()
	otro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(bueno))
	}))
	defer otro.Close()
	g := guarda(t, &comprobadorFalso{}, nil)
	d := t.TempDir()
	destino := filepath.Join(d, "banco.jsonl")
	for i := range 6 { // seis sitios malos, uno detrás de otro: no se queda un trozo de cada uno
		if err := (fuente{g: g, http: http.DefaultClient, base: fmt.Sprint(malo.URL, "/", i)}).traer(t.Context(), "/banco.jsonl", destino, sobre.ID(bueno), 4<<20); err == nil {
			t.Fatal("eso no vale")
		}
	}
	if l, _ := filepath.Glob(filepath.Join(d, ".mitad-*")); len(l) > maxMitades+1 {
		t.Errorf("guarda %d trozos", len(l))
	}
	va := &bajado{}
	if err := (fuente{g: g, http: http.DefaultClient, base: otro.URL, va: va}).traer(t.Context(), "/banco.jsonl", destino, sobre.ID(bueno), 4<<20); err != nil || va.enVano != 0 {
		t.Errorf("el bueno: %v; se le apuntan %d bytes en balde", err, va.enVano)
	}
	if l, _ := filepath.Glob(filepath.Join(d, ".*")); len(l) > 0 {
		t.Errorf("quedan trozos: %v", l)
	}
}

type contador struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c contador) Write(b []byte) (int, error) {
	c.n.Add(int64(len(b)))
	return c.ResponseWriter.Write(b)
}

// Las cadenas van también en la memoria. En un ordenador pequeño que solo las presta, si no caben se van las carreras más viejas ya pagadas, y no vuelven; y si solo queda lo que está por pagar, lo que no
// se guarda es lo nuevo.
func TestLasCadenasCabenEnLaMemoria(t *testing.T) {
	a, b := quien("a"), quien("b")
	var cs []*falsa.Carrera
	for i := range 3 { // una por semana: la semana i va de 1000·i a 1000·i+999
		c := falsa.Nueva(t.TempDir(), fmt.Sprint("semana ", i), quien("mesa"), "")
		for p := range 10 {
			c.Paso(int64(1000*i+p+1), false, []falsa.Aporte{{Quien: a, Fichas: 4, Por: b}, {Quien: b, Fichas: 4, Por: a}})
		}
		cs = append(cs, c)
	}
	una, err := os.Stat(filepath.Join(cs[0].Dir, premios.FApuntes))
	if err != nil {
		t.Fatal(err)
	}
	var us []string
	for _, c := range cs {
		s := httptest.NewServer(c)
		defer s.Close()
		us = append(us, s.URL)
	}
	proxima := int64(1)
	g := guarda(t, &comprobadorFalso{}, func(c *Config) {
		c.Memoria = 8 * (2*una.Size() + una.Size()/2) // caben dos y media
		c.Limites.Prestado = 1 << 30
		c.Mesas = func(context.Context) []string { return us[:2] }
	})
	n := Necesidad{Prestado: true, Viva: func(int64) bool { return true }, Pagada: func(ms int64) bool { return ms/1000 < proxima }}
	quitar := g.Necesita(n)
	estan := func() (l [3]int) {
		for i, c := range cs {
			if u, ok := g.La(c.ID); ok {
				l[i] = len(u.Registros.Cadena)
			}
		}
		return l
	}
	g.Paso(t.Context())
	if l := estan(); l != [3]int{10, 10, 0} {
		t.Fatalf("caben las dos: %v", l)
	}
	g.c.Mesas = func(context.Context) []string { return us }
	for range 3 { // la primera ya está pagada: deja su sitio a la tercera, y no vuelve
		g.Paso(t.Context())
		if l := estan(); l != [3]int{0, 10, 10} {
			t.Fatalf("la más vieja ya está pagada: %v", l)
		}
	}
	quitar()

	// Y sin ninguna pagada se queda lo más viejo.
	proxima = 0
	g = guarda(t, &comprobadorFalso{}, func(c *Config) {
		c.Memoria = 8 * (2*una.Size() + una.Size()/2)
		c.Limites.Prestado = 1 << 30
		c.Mesas = func(context.Context) []string { return us[:2] }
	})
	defer g.Necesita(n)()
	g.Paso(t.Context())
	g.c.Mesas = func(context.Context) []string { return us }
	g.Paso(t.Context())
	if l := estan(); l[0] != 10 || l[1] != 10 || l[2] > 1 {
		t.Errorf("todo está por pagar: %v", l)
	}
	// A quien firma cuentas no se le quita nada.
	defer g.Necesita(Necesidad{Viva: func(int64) bool { return true }})()
	g.Paso(t.Context())
	if l := estan(); l != [3]int{10, 10, 10} {
		t.Errorf("quien firma las necesita todas: %v", l)
	}
}

// Una carrera la puede abrir cualquiera, y su cadena puede ser tan larga como quiera: con eso no se le puede quitar el sitio a la que se paga.
func TestUnaCadenaDeCualquieraNoTapaLaBuena(t *testing.T) {
	a, b := quien("a"), quien("b")
	llena := func(nombre string, abre string, pasos int) *falsa.Carrera {
		c := falsa.Nueva(t.TempDir(), nombre, quien(abre), "")
		for p := range pasos {
			c.Paso(int64(p+1), false, []falsa.Aporte{{Quien: a, Fichas: 4, Por: b}, {Quien: b, Fichas: 4, Por: a}})
		}
		return c
	}
	buena, mala := llena("la buena", "mesa", 40), llena("la de cualquiera", "nadie", 40)
	i, err := os.Stat(filepath.Join(buena.Dir, premios.FApuntes))
	if err != nil {
		t.Fatal(err)
	}
	m1, m2 := httptest.NewServer(mala), httptest.NewServer(buena)
	defer m1.Close()
	defer m2.Close()
	us := []string{m1.URL}
	g := guarda(t, &comprobadorFalso{}, func(c *Config) {
		c.Memoria, c.Limites.Prestado = 8*(i.Size()+i.Size()/8), 1<<30 // cabe una y un poco más
		c.Mesas = func(context.Context) []string { return us }
		c.Reservada = func(r *premios.Registros) bool { return r.Conf.Nombre == "la buena" }
	})
	defer g.Necesita(Necesidad{Prestado: true, Viva: func(int64) bool { return true }, Pagada: func(int64) bool { return false }})()
	g.Paso(t.Context())
	if u, ok := g.La(mala.ID); ok && len(u.Registros.Cadena) > 10 {
		t.Errorf("de la de cualquiera guarda %d apuntes: más de la cuarta parte", len(u.Registros.Cadena))
	}
	us = append(us, m2.URL)
	for range 2 {
		g.Paso(t.Context())
	}
	if u, ok := g.La(buena.ID); !ok || len(u.Registros.Cadena) != 40 {
		t.Error("la buena no cabe")
	}
}

// En cada vuelta se pregunta a muchos y casi nunca hay nada nuevo: con la lista basta. Pero si desaparece un fichero del disco, se echa en falta y se vuelve a bajar.
func TestLoQueYaEstaNoSePideOtraVez(t *testing.T) {
	a, b := quien("a"), quien("b")
	c := falsa.Nueva(t.TempDir(), "una", quien("mesa"), "")
	for p := range 5 {
		c.Paso(int64(p+1), false, []falsa.Aporte{{Quien: a, Fichas: 4, Por: b}, {Quien: b, Fichas: 4, Por: a}})
	}
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	uno := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(mesa.URL) })
	uno.Paso(t.Context())
	var piden []string
	otro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		piden = append(piden, r.URL.Path)
		m := http.NewServeMux()
		uno.Rutas(m)
		m.ServeHTTP(w, r)
	}))
	defer otro.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Puestos = func() []string { return []string{otro.URL} } })
	g.Paso(t.Context())
	if len(piden) < 10 {
		t.Fatalf("la primera vez se baja todo: %v", piden)
	}
	piden = nil
	g.Paso(t.Context())
	if len(piden) != 1 {
		t.Errorf("no hay nada nuevo y pide %v", piden)
	}
	c.Paso(6, false, []falsa.Aporte{{Quien: a, Fichas: 4, Por: b}})
	uno.Paso(t.Context())
	piden = nil
	g.Paso(t.Context())
	u, _ := g.La(c.ID)
	if n := len(u.Registros.Cadena); n != 6 || len(piden) > 5 {
		t.Errorf("hay un apunte nuevo: tiene %d y pide %v", n, piden)
	}
	f := u.Registros.Escritos(1, 2)[0].Fichero
	if err := os.Remove(filepath.Join(g.carrera(c.ID).dir, premios.DRespuestas, f+premios.Comprimido)); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Semana(t.Context(), c.ID, u.Registros.Ultimo(), 0, 100); err == nil {
		t.Fatal("falta un fichero")
	}
	g.Paso(t.Context())
	if _, err := g.Semana(t.Context(), c.ID, u.Registros.Ultimo(), 0, 100); err != nil {
		t.Error("no lo ha vuelto a bajar:", err)
	}
}

// A quien se le pide puede que le falte lo de una semana entera: la que se pagó, o la primera, si empezó tarde. Eso no puede impedir que dé lo que sí tiene, que quizá no lo tenga nadie más.
func TestLoQueLeFaltaAOtroNoTapaLoQueTiene(t *testing.T) {
	a, b := quien("a"), quien("b")
	c := falsa.Nueva(t.TempDir(), "una", quien("mesa"), "")
	for p := range 60 {
		c.Paso(int64(p+1), false, []falsa.Aporte{{Quien: a, Fichas: 4, Por: b}, {Quien: b, Fichas: 4, Por: a}})
	}
	for _, x := range []struct {
		que            string
		faltan, pagada func(paso int) bool
		quiere, piden  int // cuántos pasos llegan, y a cuántas cosas que no tiene se le pregunta como mucho
	}{
		{"ya ha quitado lo pagado", func(p int) bool { return p < 20 }, func(p int) bool { return p < 20 }, 40, 25},
		{"empezó tarde", func(p int) bool { return p < 33 }, func(int) bool { return false }, 27, 25},
		{"le falta un trozo", func(p int) bool { return p >= 11 && p < 40 }, func(int) bool { return false }, 31, 25},
		{"no le cabía lo último", func(p int) bool { return p >= 47 }, func(int) bool { return false }, 47, 25},
		{"no tiene ninguno", func(int) bool { return true }, func(int) bool { return false }, 0, 25},
	} {
		no := 0
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if f, es := strings.CutPrefix(r.URL.Query().Get("ruta"), premios.DRespuestas+"/"); es {
				if p, _ := strconv.Atoi(f[:6]); x.faltan(p) {
					no++
					http.NotFound(w, r)
					return
				}
			}
			c.ServeHTTP(w, r)
		}))
		g := guarda(t, &comprobadorFalso{}, func(y *Config) { y.Mesas = mesas(s.URL) })
		quitar := g.Necesita(Necesidad{Viva: func(int64) bool { return true }, Pagada: func(ms int64) bool { return x.pagada(int(ms - 1)) }})
		g.Paso(t.Context())
		if n := len(g.tiene(c.ID)); n != x.quiere {
			t.Errorf("%s: llegan %d pasos y tienen que llegar %d", x.que, n, x.quiere)
		}
		if no > x.piden {
			t.Errorf("%s: se le ha preguntado %d veces por lo que no tiene", x.que, no)
		}
		quitar()
		s.Close()
	}
}

// «Faltan registros» es lo que se ve. Por qué no llegan hay que decirlo: puede ser cosa de este ordenador, y si no nadie lo encontraría.
func TestSeDicePorQueFaltanRegistros(t *testing.T) {
	c := deTresPasos(t, "una")
	mesa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/banco.jsonl") {
			http.Error(w, "", http.StatusTeapot)
			return
		}
		c.ServeHTTP(w, r)
	}))
	defer mesa.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(mesa.URL) })
	g.Paso(t.Context())
	if _, err := g.Semana(t.Context(), c.ID, c.Ultimo(), 0, 1<<60); !errors.Is(err, premios.ErrFaltan) || !strings.Contains(err.Error(), "contesta 418") {
		t.Errorf("no dice la causa: %v", err)
	}
}
