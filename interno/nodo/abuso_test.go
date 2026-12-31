//go:build pruebas

package nodo

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/contestadores"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Lo que ve una puerta de una respuesta es el largo de cada trozo cifrado. Antes daba el de cada palabra: 10 de
// 10 en esta misma frase.
func TestElTamanoNoDiceLasPalabras(t *testing.T) {
	k, _ := cifrado.NuevaClave()
	id := strings.Repeat("ab", 32)
	_, _, exp, err := cifrado.Cerrar(k.PublicKey().Bytes(), id, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	sal, _ := cifrado.NuevaSal()
	f, _ := cifrado.NuevoFlujo(exp, id, sal)
	x := &respuesta{id: id, sal: sal, flujo: f, cambio: make(chan struct{})}
	dicho := []string{"Para", " la", " hepatitis", " B", " el", " tratamiento", " habitual", " es", " tenofovir", ".", strings.Repeat(" y sigue", 20)}
	for i, p := range dicho {
		b, _ := json.Marshal(enlace.TrozoClaro{T: p, Fichas: i + 1})
		x.poner(b, false, false)
	}
	leer, _ := cifrado.NuevoFlujo(exp, id, sal)
	for i, tr := range x.trozos {
		ct, _ := sobre.B64.DecodeString(tr.Ct)
		n := len(ct) - 16 // etiqueta del cifrado
		if n%enlace.RellenoTrozo != 0 || i < 10 && n != enlace.RellenoTrozo {
			t.Errorf("trozo %d: %d bytes", i, n)
		}
		claro, err := leer.Abrir(ct, false)
		var y enlace.TrozoClaro
		if err != nil || json.Unmarshal(claro, &y) != nil || y.T != dicho[i] || y.Fichas != i+1 {
			t.Fatalf("trozo %d: %q %v", i, claro, err)
		}
	}
}

// sondeadas pone en marcha puertas de mentira y apunta a quién iban los «dame una pregunta» que recibe cada una.
type sondeadas struct {
	t      *testing.T
	red    *falsos.Red
	mu     sync.Mutex
	para   map[string][]string
	nombra []string // otras puertas que nombran todas
}

// puerta nueva. Si hola no es nil, saluda ella; si no, como una puerta normal.
func (z *sondeadas) puerta(hola http.HandlerFunc) string {
	s := httptest.NewUnstartedServer(nil)
	nombre, clave := s.Listener.Addr().String(), falsos.Clave()
	if hola == nil {
		hola = func(w http.ResponseWriter, r *http.Request) {
			h, _ := enlace.FirmarHola(clave, z.red.Red.Contratos.Liquidador, r.Host, r.URL.Query().Get("reto"), "prueba", z.red.Reloj.Ahora())
			json.NewEncoder(w).Encode(enlace.ConSobre{Sobre: h})
		}
	}
	m := http.NewServeMux()
	m.HandleFunc("/v1/hola", hola)
	m.HandleFunc("/v1/sondeo", func(w http.ResponseWriter, r *http.Request) {
		var s enlace.ConSobre
		var c enlace.CuerpoSondeo
		json.NewDecoder(r.Body).Decode(&s)
		sobre.AbrirEn(s.Sobre, tipos.TSondeo, &c)
		z.mu.Lock()
		z.para[nombre] = append(z.para[nombre], c.Puerta)
		z.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("/v1/contestadores", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(contestadores.Respuesta{Puertas: z.nombra})
	})
	for _, f := range z.red.Ficheros {
		m.HandleFunc("/v1/ficheros/"+sobre.ID(f), func(w http.ResponseWriter, _ *http.Request) { w.Write(f) })
	}
	s.Config.Handler = m
	s.Start()
	z.t.Cleanup(s.Close)
	return nombre
}

// contestar pone en marcha unos segundos un equipo que contesta. ajena es una puerta apuntada a mano.
func (z *sondeadas) contestar(ajena string) *Nodo {
	c := &campo{t: z.t, red: z.red, reg: slog.New(slog.DiscardHandler)}
	cf := c.config(z.red.Contestador, falsos.Clave(), z.t.TempDir(), 1, 0)
	cf.SoloContesta, cf.ClaveX, cf.Cuenta, cf.FirmaCuenta = true, z.red.X, "", ""
	if ajena != "" {
		if _, err := enlace.CambiarPuertas(cf.Datos, "http://"+ajena, false); err != nil {
			z.t.Fatal(err)
		}
	}
	n, err := Nuevo(cf)
	if err != nil {
		z.t.Fatal(err)
	}
	ctx, fin := context.WithTimeout(context.Background(), 4*time.Second)
	defer fin()
	n.Correr(ctx)
	return n
}

// El equipo que contesta dice a cada puerta que el mensaje es para ella. Cualquiera puede anunciar cientos de puertas: las de red.json y las
// que apunta la persona conservan su sitio, y las demás se reparten unos pocos.
func TestLasPuertasDeOtrosNoQuitanSitio(t *testing.T) {
	z := &sondeadas{t: t, red: falsos.NuevaRed(1, 200, 1, 20), para: map[string][]string{}}
	a, b, mano := z.puerta(nil), z.puerta(nil), z.puerta(nil)
	z.red.Red.Puertas = []string{"http://" + a, "http://" + b}
	for range 40 {
		z.nombra = append(z.nombra, "http://"+z.puerta(nil))
	}
	n := z.contestar(mano)
	z.mu.Lock()
	defer z.mu.Unlock()
	for x, l := range z.para {
		for _, p := range l {
			if p != x {
				t.Errorf("a %s le llega un mensaje para %q", x, p)
			}
		}
	}
	for _, x := range []string{a, b, mano} {
		if len(z.para[x]) == 0 {
			t.Errorf("a %s no se le ha preguntado", x)
		}
		if !n.puertas.fija("http://" + x) {
			t.Errorf("%s tenía que conservar su sitio", x)
		}
	}
	if otras := len(z.para) - 3; otras != puertasMaximas-3 {
		t.Errorf("se ha preguntado a %d puertas de otros y tenían que ser %d", otras, puertasMaximas-3)
	}
	// Con todas las fijas en marcha quedan cuatro sitios para los demás, y los conserva la que trae preguntas.
	ahora := time.Now()
	n.puertas.mu.Lock()
	defer n.puertas.mu.Unlock()
	buena := (*vistaPuerta)(nil)
	for _, x := range n.puertas.v {
		if x.activa && !x.fija {
			buena = x
		}
	}
	buena.sirvio = ahora
	for range 5 {
		n.puertas.v = append(n.puertas.v, &vistaPuerta{fija: true, activa: true})
	}
	if f, o := n.puertas.sitios(ahora); f != 0 || o != 0 || !buena.activa {
		t.Errorf("sitios libres: %d y %d; la que trae preguntas sigue: %v", f, o, buena.activa)
	}
}

// Una puerta tramposa repite el saludo de otra, y contesta antes que ella. Antes, el equipo creía que eran la misma
// y dejaba de preguntar a la buena: quien entraba por ella se quedaba sin nadie que contestara.
func TestSaludoCopiadoNoTapaALaBuena(t *testing.T) {
	z := &sondeadas{t: t, red: falsos.NuevaRed(1, 200, 1, 20), para: map[string][]string{}}
	clave := falsos.Clave()
	buena := z.puerta(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Cerca") == "" { // está lejos del equipo y cerca de la tramposa
			time.Sleep(500 * time.Millisecond)
		}
		h, _ := enlace.FirmarHola(clave, z.red.Red.Contratos.Liquidador, r.Host, r.URL.Query().Get("reto"), "prueba", z.red.Reloj.Ahora())
		json.NewEncoder(w).Encode(enlace.ConSobre{Sobre: h})
	})
	tramposa := z.puerta(func(w http.ResponseWriter, r *http.Request) {
		q, _ := http.NewRequest("GET", "http://"+buena+"/v1/hola?"+r.URL.RawQuery, nil)
		q.Header.Set("X-Cerca", "1")
		resp, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		io.Copy(w, resp.Body)
	})
	z.red.Red.Puertas = []string{"http://" + tramposa, "http://" + buena}
	z.contestar("")
	z.mu.Lock()
	defer z.mu.Unlock()
	if len(z.para[buena]) == 0 {
		t.Error("a la puerta buena no se le pregunta")
	}
	if len(z.para[tramposa]) == 0 {
		t.Error("la tramposa no ha llegado a contestar: la prueba no dice nada")
	}
}
