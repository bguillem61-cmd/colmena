//go:build pruebas

package nodo

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

// movible es el reloj de un ordenador al que alguien le cambia la hora mientras el programa funciona.
type movible struct {
	Reloj
	d atomic.Int64
}

func (r *movible) Ahora() time.Time { return r.Reloj.Ahora().Add(time.Duration(r.d.Load())) }

// lejanas pone delante de cada puerta el retraso normal de internet: lo que se lee del disco llega antes.
func (c *campo) lejanas(d time.Duration) []string {
	var l []string
	for _, p := range c.puertas {
		h := p.s.Config.Handler
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(d)
			h.ServeHTTP(w, r)
		}))
		c.t.Cleanup(s.Close)
		l = append(l, s.URL)
	}
	return l
}

func (c *campo) turnoReal() uint64 { return c.red.Reglas.TurnoEn(c.red.Reloj.Ahora().Unix()) }

func leeAlta(t *testing.T, dir string) altaGuardada {
	t.Helper()
	var a altaGuardada
	if err := leerJSON(dir+"/nodo/alta.json", &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// Con el reloj mal al arrancar no se firma nada para un turno lejano: se espera a que las puertas digan la hora.
// Pasa desde el segundo arranque, cuando todo lo demás ya está en el disco.
func TestRelojMalAlVolverAEmpezar(t *testing.T) {
	c := nuevoCampo(t, 3, 2, 1, 20, 3) // turnos de 6 s, tres veces más deprisa
	k, cuenta, dir := falsos.Clave(), falsos.Clave(), t.TempDir()
	urls := c.lejanas(100 * time.Millisecond)
	for vez, mal := range []time.Duration{0, 3 * time.Hour, -3 * time.Hour, 0} {
		cf := c.config(k, cuenta, dir, 1+vez, 0) // cada vez con otro número de tareas: hace falta otra alta
		cf.Red.Puertas = urls
		cf.Reloj = desviado{c.red.Reloj, mal}
		antes := len(c.recibosDe(sobre.Dir(crypto.PubkeyToAddress(k.PublicKey))))
		v := c.poner(cf)
		hastaQue(t, "recibos con el reloj a "+mal.String(), 25*time.Second, func() bool { return len(c.recibosDe(v.n.Dir())) >= antes+2 })
		if err := v.parar(); err != nil {
			t.Fatal(err)
		}
		a, ahora := leeAlta(t, dir), c.turnoReal()
		for _, x := range a.todas() {
			if x.Cuerpo.Desde > ahora+3 {
				t.Fatalf("con el reloj a %v ha firmado un alta para dentro de %d turnos", mal, x.Cuerpo.Desde-ahora)
			}
		}
	}
	c.recibos()
}

// Si alguien pone el reloj en hora con el programa abierto, se sigue trabajando sin esperar al siguiente saludo.
func TestCorrigenElRelojEnMarcha(t *testing.T) {
	c := nuevoCampo(t, 3, 2, 1, 20, 3)
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	r := &movible{Reloj: c.red.Reloj}
	cf.Reloj = r
	r.d.Store(int64(2 * time.Hour))
	v := c.poner(cf)
	hastaQue(t, "dos recibos", 25*time.Second, func() bool { return len(c.recibosDe(v.n.Dir())) >= 2 })
	for _, d := range []time.Duration{0, -5 * time.Hour, 0} {
		r.d.Store(int64(d))
		antes := len(c.recibosDe(v.n.Dir()))
		hastaQue(t, "recibos después de mover el reloj a "+d.String(), 20*time.Second, func() bool { return len(c.recibosDe(v.n.Dir())) >= antes+3 })
	}
	c.recibos()
}

// Una versión anterior pudo dejar guardada un alta para dentro de muchos turnos. Ni se espera a ese turno ni
// hay que borrar ficheros; y cuando llega, sigue contando lo que se quiere ahora.
func TestAltaLejana(t *testing.T) {
	c := nuevoCampo(t, 3, 2, 1, 20, 2)
	k, cuenta, dir := falsos.Clave(), falsos.Clave(), t.TempDir()
	cf := c.config(k, cuenta, dir, 2, 0)
	lejos := c.turnoReal() + 14
	m := cf
	m.Huecos = 1 // antes hacía una tarea por turno
	n, err := Nuevo(m)
	if err != nil {
		t.Fatal(err)
	}
	cuerpo := n.deseada(1)
	cuerpo.Desde = lejos
	s, err := sobre.Cerrar(k, tipos.TNodo, cuerpo)
	if err != nil {
		t.Fatal(err)
	}
	var r enlace.RespuestaObjeto
	if _, err := enlace.Pedir(context.Background(), http.DefaultClient, "POST", c.puertas[0].s.URL+"/v1/objetos", enlace.ConSobre{Sobre: s}, &r, 1<<20); err != nil || len(r.Acuses) < tipos.Quorum {
		t.Fatal(err, len(r.Acuses))
	}
	f := tipos.Final{ID: r.ID, T: tipos.TNodo, Acuses: r.Acuses}
	if _, err := enlace.Pedir(context.Background(), http.DefaultClient, "POST", c.puertas[0].s.URL+"/v1/finales", f, nil, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := n.disco.escribirJSON(n.disco.ruta("alta.json"), map[string]any{"sobre": s, "cuerpo": cuerpo, "final": f, "ultimo": lejos, "guardado_en": 9}); err != nil {
		t.Fatal(err)
	}
	v := c.poner(cf)
	hastaQue(t, "un recibo antes de ese turno", 12*time.Second, func() bool { return len(c.recibosDe(v.n.Dir())) >= 1 })
	if c.turnoReal() >= lejos {
		t.Fatal("ha esperado al turno lejano")
	}
	hastaQue(t, "pasa el turno lejano", 60*time.Second, func() bool { return c.turnoReal() >= lejos+4 })
	if err := v.parar(); err != nil {
		t.Fatal(err)
	}
	antes, despues := 0, 0
	for turno, x := range c.recibos()[v.n.Dir()] {
		// El recibo se ajusta al alta que los puestos cuentan en ese turno.
		if a := c.altasEn(turno)[v.n.Dir()]; len(x.Tareas) > a.Huecos {
			t.Errorf("turno %d (el lejano es el %d): %d tareas con un alta de %d", turno, lejos, len(x.Tareas), a.Huecos)
		}
		if len(x.Tareas) == 2 && turno < lejos {
			antes++
		}
		if len(x.Tareas) == 2 && turno > lejos {
			despues++
		}
	}
	if antes < 3 || despues < 1 {
		t.Errorf("turnos con las dos tareas: %d antes del lejano y %d después", antes, despues)
	}
}

// Cerrar el programa antes de que conteste ninguna puerta no firma una baja con una hora que puede ser mala.
func TestSinHoraNoSeFirma(t *testing.T) {
	c := nuevoCampo(t, 3, 2, 1, 20, 1)
	k, cuenta, dir := falsos.Clave(), falsos.Clave(), t.TempDir()
	cf := c.config(k, cuenta, dir, 1, 0)
	v := c.poner(cf)
	hastaQue(t, "un recibo", 25*time.Second, func() bool { return len(c.recibosDe(v.n.Dir())) >= 1 })
	v.n.mu.Lock()
	v.n.ctxEnvios, v.n.alta = cancelado(), nil // sin despedida, como si se fuera la luz
	v.n.mu.Unlock()
	v.parar()
	antes, err := os.ReadFile(dir + "/nodo/alta.json")
	if err != nil {
		t.Fatal(err)
	}
	// Recuerda las puertas que ya le contestaron, y por ellas llegaría: aquí no tiene que contestar ninguna.
	if err := os.Remove(dir + "/puertas-vistas.json"); err != nil {
		t.Fatal(err)
	}
	cf.Red.Puertas = []string{"http://127.0.0.1:1"}
	cf.Reloj = desviado{c.red.Reloj, 40 * time.Hour}
	v = c.poner(cf)
	hastaQue(t, "dice que no hay red", 10*time.Second, func() bool { return strings.Contains(v.n.Estado().Detalle, "No llego a la red") })
	ini := time.Now()
	if err := v.parar(); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(ini); d > 3*time.Second {
		t.Error("tarda en cerrarse:", d)
	}
	if ahora, _ := os.ReadFile(dir + "/nodo/alta.json"); string(ahora) != string(antes) {
		t.Error("ha firmado algo sin saber la hora")
	}
}

// Con la fecha muy mal, los certificados de las puertas parecen caducados y ninguna contesta. Hay que decirlo:
// «no llego a la red» no ayuda a nadie a arreglarlo.
func TestFechaMuyMal(t *testing.T) {
	c := nuevoCampo(t, 1, 200, 1, 20, 1)
	s := httptest.NewUnstartedServer(c.puertas[0].s.Config.Handler)
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	cf.Red.Puertas = []string{s.URL}
	raiz := x509.NewCertPool()
	raiz.AddCert(s.Certificate())
	var bien atomic.Bool
	cf.HTTP = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: raiz, Time: func() time.Time {
		if bien.Load() {
			return time.Now()
		}
		return time.Date(1965, 1, 1, 0, 0, 0, 0, time.UTC)
	}}}}
	v := c.poner(cf)
	hastaQue(t, "el aviso", 15*time.Second, func() bool { return strings.Contains(v.n.Estado().Aviso, "la fecha o la hora") })
	bien.Store(true)
	hastaQue(t, "entra sola al arreglarla y se da de alta", 15*time.Second, func() bool {
		e := v.n.Estado()
		v.n.mu.Lock()
		defer v.n.mu.Unlock()
		return e.Conectado && e.Aviso == "" && v.n.alta.final() && v.n.alta.Guardado >= tipos.Quorum
	})
	for d, s := range map[time.Duration]string{47 * time.Second: "47 segundos", 8 * time.Minute: "8 minutos", 3 * time.Hour: "3 horas", 400 * 24 * time.Hour: "400 días"} {
		if cuanto(d) != s {
			t.Error(cuanto(d), "y no", s)
		}
	}
}

// El azar de verdad espera con la hora de la red.
func TestElAzarUsaLaHoraDeLaRed(t *testing.T) {
	c := nuevoCampo(t, 1, 200, 1, 20, 1)
	cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 1, 0)
	cf.Azar, cf.Red.Azar = nil, "drand"
	n, err := Nuevo(cf)
	if err != nil {
		t.Fatal(err)
	}
	n.puertas.mediana = 10 * time.Minute
	d, es := n.azar.(*azar.Drand)
	if !es || d.Ahora == nil || d.Ahora().Sub(c.red.Reloj.Ahora()).Round(time.Minute) != 10*time.Minute {
		t.Fatal("el azar mira el reloj del ordenador")
	}
}
