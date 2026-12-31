package mejoras

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/aprendido/mentira"
	"colmena/interno/cadena"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

func ok(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// sitio da ficheros por su sha256, como una puerta o como la carpeta donde se publicó algo.
type sitio struct {
	*httptest.Server
	mu   sync.Mutex
	da   map[string][]byte
	dado []string
}

func nuevoSitio(t *testing.T) *sitio {
	s := &sitio{da: map[string][]byte{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		sha := path.Base(r.URL.Path)
		b, hay := s.da[sha]
		if !hay {
			http.NotFound(w, r)
			return
		}
		s.dado = append(s.dado, sha)
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(b)))
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *sitio) poner(b []byte) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.da[sobre.ID(b)] = b
	return sobre.ID(b)
}

func (s *sitio) quitar(sha string) { s.mu.Lock(); defer s.mu.Unlock(); delete(s.da, sha) }

// taller es una puerta con su custodia, en una red en la que se pueden aprobar cosas.
type taller struct {
	t       *testing.T
	red     perfil.Red
	mem     *cadena.Memoria
	otra    *sitio // otra puerta de la red
	origen  *sitio // donde se publicó
	chicos  map[string][]byte
	ofrece  map[string]string // sha256 → ruta
	q       *Custodia
	anuncia []cadena.Anuncio
	hora    int64
	nota    *notas.Aprobada
	notas   []Donde
	quiere  []Donde
	examina []string
}

func (x *taller) OfrecerDeDisco(sha, ruta, _ string) { x.ofrece[sha] = ruta }
func (x *taller) DejarDeOfrecer(sha string)          { delete(x.ofrece, sha) }
func (x *taller) Ahora(context.Context) (int64, error) {
	return x.hora, nil
}
func (x *taller) Acciones(_ context.Context, desde int) ([]cadena.Anuncio, error) {
	return x.anuncia[min(desde, len(x.anuncia)):], nil
}
func (x *taller) Aprobado(ctx context.Context, que [32]byte) (cadena.Aprobacion, error) {
	return x.mem.Aprobado(ctx, que)
}
func (x *taller) traer(_ context.Context, sha, _ string) ([]byte, error) {
	if b, hay := x.chicos[sha]; hay {
		return b, nil
	}
	return nil, errors.New("no está")
}

func (x *taller) chico(v any) string {
	b, es := v.([]byte)
	if !es {
		b, _ = json.Marshal(v)
	}
	x.chicos[sobre.ID(b)] = b
	return sobre.ID(b)
}

func dir(n string) string { return "0x" + strings.Repeat(n, 20) }

func nuevoTaller(t *testing.T) *taller {
	x := &taller{t: t, chicos: map[string][]byte{}, ofrece: map[string]string{}, otra: nuevoSitio(t), origen: nuevoSitio(t)}
	x.red = perfil.Red{V: 1, Perfil: perfil.Perfiles["local"], CadenaID: 42161, Contratos: perfil.Contratos{Liquidador: dir("a1"), Moneda: dir("a2"), Caja: dir("a3"), Boveda: dir("a4"), Fondo: dir("a5"), Registro: dir("a6"), Genesis: time.Now().Unix() - 1000}}
	x.red.Perfil.Dia = 600 // que no caduque nada mientras se prueba
	m := tipos.Manifiesto{V: 1}
	m.Modelo.Origen, m.Modelo.Archivo, m.Modelo.Sha256 = mentira.Origen, "m.gguf", strings.Repeat("0", 64)
	x.red.Manifiesto = x.chico(m)
	x.red.Campana = x.chico(map[string]any{"v": 1, "nombre": "la de siempre", "manifiesto": x.red.Manifiesto})
	for i := range 9 {
		x.red.Puestos = append(x.red.Puestos, perfil.Puesto{Dir: dir("b" + string(rune('0'+i)))})
	}
	var err error
	x.mem, err = cadena.MemoriaDe(x.red, common.HexToAddress(dir("ee")))
	ok(t, err)
	x.hora = time.Now().Unix()
	x.abrir(t.TempDir())
	return x
}

func (x *taller) abrir(d string) {
	x.ofrece = map[string]string{}
	x.q = NuevaCustodia(ConfigCustodia{Red: x.red, Dir: d, Cadena: x, Puerta: x, HTTP: http.DefaultClient, Puertas: func() []string { return []string{x.otra.URL} }, Traer: x.traer,
		Lista: func() vigencias.Lista {
			l, err := vigencias.Cargar(x.t.Context(), x.red, x, x.traer)
			ok(x.t, err)
			return l
		}, Permitidas: func() []Donde { return x.quiere }, Nota: func(context.Context) (*notas.Aprobada, error) { return x.nota, nil },
		Notas: func(context.Context) ([]Donde, error) { return x.notas, nil }, Examinan: func() []string { return x.examina }})
}

// mejora de lo que haya, con todo publicado en x.origen. Los ficheros grandes solo están allí.
func (x *taller) mejora(sabe []byte, n int, desde uint64) (Hecha, Donde) {
	h, err := De(x.t.Context(), x.traer, x.q.c.Lista().Ultima(), sabe, x.origen.URL)
	ok(x.t, err)
	for sha, b := range h.Ficheros {
		if sha == h.Modelo.Parche.Sha256 || sha == h.Modelo.Parche.Aprendido {
			x.origen.poner(b)
		} else {
			x.chico(b)
		}
	}
	v := vigencias.Vigencia{V: 1, Red: x.red.Contratos.Liquidador, N: n, Desde: desde, Trabajos: h.Trabajos}
	return h, Donde{x.chico(v.Fichero()), x.origen.URL + "/" + sobre.ID(v.Fichero())}
}

func (x *taller) da(que string, shas ...string) {
	x.t.Helper()
	for _, sha := range shas {
		b, err := os.ReadFile(x.ofrece[sha])
		if err != nil || sobre.ID(b) != sha {
			x.t.Errorf("%s: la puerta no da %.12s… (%v)", que, sha, err)
		}
	}
}

func (x *taller) aprobar(d Donde, n int) {
	b, _ := hex.DecodeString(d.Sha256)
	ok(x.t, x.mem.Aprobar(x.t.Context(), vigencias.Clave(n), [32]byte(b), d.Direccion))
}

// La puerta guarda lo que quiere aprobar su dueño, lo anunciado y lo que vale, lo hace ella misma si puede, y lo sigue dando cuando desaparece quien lo publicó.
func TestUnaPuertaGuardaLoAprendido(t *testing.T) {
	x := nuevoTaller(t)
	ctx := t.Context()
	ok(t, x.q.Vuelta(ctx))
	if len(x.ofrece) != 0 {
		t.Fatal("ofrece algo sin que nadie haya aprendido nada")
	}
	sabe, _ := mentira.Uno(1)
	h, donde := x.mejora(sabe, 1, 1)
	p := h.Modelo.Parche
	antes, _, err := Ficha(ctx, x.traer, x.q.c.Lista().Ultima())
	ok(t, err)
	if _, err := x.q.Comprobar(ctx, h.Modelo, antes); err == nil || !strings.Contains(err.Error(), "todavía está consiguiendo") {
		t.Fatal("dice que ya tiene lo que no tiene: ", err)
	}
	x.quiere = []Donde{donde}
	ok(t, x.q.Vuelta(ctx))
	x.da("lo que quiere aprobar su dueño", p.Aprendido, p.Sha256)
	if l := slices.Compact(slices.Clone(x.origen.dado)); len(l) != 1 || l[0] != p.Aprendido { // primero se pregunta cuánto ocupa
		t.Error("se ha bajado el fichero del motor, que sale de lo aprendido: ", x.origen.dado)
	}
	huella, err := x.q.Comprobar(ctx, h.Modelo, antes)
	if err != nil || huella == "" {
		t.Fatal(err)
	}
	// Se apaga quien lo publicó, y esta se vuelve a arrancar: sigue dando lo mismo sin preguntar a nadie.
	x.origen.Close()
	x.abrir(x.q.c.Dir)
	x.q.recordar()
	x.da("al volver a arrancar", p.Aprendido, p.Sha256)
	// Otra puerta nueva lo consigue de una que lo tenga.
	x.otra.poner(sabe)
	x.abrir(t.TempDir())
	ok(t, x.q.Vuelta(ctx))
	x.da("en una puerta nueva", p.Aprendido, p.Sha256)
	// Y si solo aparece el fichero del motor, al menos ese, que es lo que necesita quien contesta.
	x.otra.quitar(p.Aprendido)
	x.otra.poner(h.Ficheros[p.Sha256])
	x.abrir(t.TempDir())
	if err := x.q.Vuelta(ctx); err == nil || !strings.Contains(err.Error(), "nadie da lo aprendido") {
		t.Error("no dice que falta lo aprendido: ", err)
	}
	x.da("solo el del motor", p.Sha256)
	if x.ofrece[p.Aprendido] != "" {
		t.Error("ofrece lo que no tiene")
	}
	// Una carrera que se abrió en este mismo disco lo dejó aquí: vale, si es justo ese contenido.
	f := filepath.Join(t.TempDir(), "dejado")
	x.q.c.Sabe = func(string) ([]string, []string) { return []string{f}, nil }
	ok(t, os.WriteFile(f, []byte("otra cosa"), 0o600))
	if x.q.Vuelta(ctx) == nil || x.ofrece[p.Aprendido] != "" {
		t.Error("da por bueno otro contenido")
	}
	ok(t, os.WriteFile(f, sabe, 0o600))
	ok(t, x.q.Vuelta(ctx))
	x.da("el que dejó una carrera", p.Aprendido, p.Sha256)
}

// Un fichero del motor que no es el que sale de lo aprendido no pasa, lo tenga o no la puerta. Y lo que da alguien solo vale si es justo ese contenido.
func TestLaPuertaCompruebaLoQueGuarda(t *testing.T) {
	x := nuevoTaller(t)
	ctx := t.Context()
	sabe, _ := mentira.Uno(1)
	h, donde := x.mejora(sabe, 1, 1)
	antes, _, err := Ficha(ctx, x.traer, x.q.c.Lista().Ultima())
	ok(t, err)
	x.quiere = []Donde{donde}
	mal := h.Modelo
	otro := *h.Modelo.Parche
	b := []byte(string(h.Ficheros[otro.Sha256]))
	b[len(b)-90] ^= 1
	otro.Sha256, otro.Fuentes = x.origen.poner(b), []string{x.origen.URL + "/" + sobre.ID(b)}
	mal.Parche = &otro
	ok(t, x.q.Vuelta(ctx))
	if _, err := x.q.Comprobar(ctx, mal, antes); err == nil || !strings.Contains(err.Error(), "no lleva justo lo que se aprendió") {
		t.Error("da por bueno un fichero con un byte cambiado: ", err)
	}
	// Quien dice que da lo aprendido y da otra cosa.
	y := nuevoTaller(t)
	h, donde = y.mejora(sabe, 1, 1)
	y.quiere = []Donde{donde}
	y.origen.mu.Lock()
	y.origen.da[h.Modelo.Parche.Aprendido] = append([]byte{0}, sabe...)
	y.origen.da[h.Modelo.Parche.Sha256] = b
	y.origen.mu.Unlock()
	if err := y.q.Vuelta(ctx); err == nil || len(y.ofrece) != 0 {
		t.Error("ofrece algo que no es lo que dice: ", err, y.ofrece)
	}
	if l, _ := filepath.Glob(filepath.Join(y.q.c.Dir, "*.safetensors*")); len(l) != 0 {
		t.Error("deja restos: ", l)
	}
}

// Lo que ya no hace falta se quita, pero no enseguida; lo anunciado y lo que tiene nota se guarda aunque nadie de aquí lo pida.
func TestLaPuertaSabeQueHaceFalta(t *testing.T) {
	x := nuevoTaller(t)
	ctx := t.Context()
	s1, _ := mentira.Uno(1)
	s2, _ := mentira.Uno(2)
	s3, _ := mentira.Uno(3)
	// Una nota buena que todavía no ha usado nadie: lo que examinó está junto al examen.
	x.origen.poner(s1)
	x.nota = &notas.Aprobada{Nota: notas.Nota{Despues: sobre.ID(s1), Donde: x.origen.URL + "/examen.tar.gz", Mejora: 9}}
	ok(t, x.q.Vuelta(ctx))
	x.da("lo de la nota", sobre.ID(s1))
	// Anunciada en la cadena.
	h, donde := x.mejora(s2, 1, x.q.c.Lista().TurnoDesde(x.hora+5*x.red.Perfil.Dia))
	b, _ := hex.DecodeString(donde.Sha256)
	x.anuncia = []cadena.Anuncio{{Accion: cadena.Accion{Destino: common.HexToAddress(x.red.Contratos.Registro), Datos: cadena.DatosDeAprobar(vigencias.Clave(1), [32]byte(b), donde.Direccion)}, Cuando: x.hora + 5*x.red.Perfil.Dia}}
	ok(t, x.q.Vuelta(ctx))
	x.q.espera[donde.Sha256] = time.Time{} // las puertas no van todas a la vez
	ok(t, x.q.Vuelta(ctx))
	x.da("lo anunciado", h.Modelo.Parche.Aprendido, h.Modelo.Parche.Sha256)
	// Se aprueba y se usa. Lo examinado por la nota deja de hacer falta: se quita, pero pasado un tiempo.
	x.anuncia, x.nota = nil, nil
	x.aprobar(donde, 1)
	ok(t, x.q.Vuelta(ctx))
	x.da("lo que vale, y de momento lo demás", h.Modelo.Parche.Aprendido, h.Modelo.Parche.Sha256, sobre.ID(s1))
	hace := time.Now().Add(-41 * x.q.dia())
	for _, r := range x.ofrece {
		ok(t, os.Chtimes(r, hace, hace))
	}
	ok(t, x.q.Vuelta(ctx))
	x.da("lo que vale", h.Modelo.Parche.Aprendido, h.Modelo.Parche.Sha256)
	if x.ofrece[sobre.ID(s1)] != "" {
		t.Error("sigue ofreciendo lo que ya no hace falta")
	}
	if l, _ := os.ReadDir(x.q.c.Dir); len(l) != 2 {
		t.Error("quedan ficheros de más: ", l)
	}
	// Lo que ha examinado una nota que le sale a este servidor se guarda desde ese momento.
	ok(t, x.q.Conservar(s3))
	ok(t, x.q.Vuelta(ctx))
	x.da("lo que examina una nota sin aprobar", sobre.ID(s3))
	if b, err := x.q.Leer(sobre.ID(s3)); err != nil || sobre.ID(b) != sobre.ID(s3) {
		t.Error(err)
	}
}

// La nota de una semana y su examen los guarda y los da cualquier puerta desde que se anuncia, y siguen ahí cuando desaparece quien los publicó. Que no se consiga una no para lo demás.
func TestUnaPuertaGuardaLasNotas(t *testing.T) {
	x := nuevoTaller(t)
	ctx := t.Context()
	x.red.Contratos.Genesis = x.hora - 3*x.red.Perfil.Epoca() - 5
	x.abrir(x.q.c.Dir)
	nota := func(semana uint32, despues string) (Donde, string) {
		examen := x.origen.poner([]byte("el examen de la semana " + string(rune('0'+semana))))
		n := notas.Nota{V: 1, Red: x.red.Contratos.Liquidador, Semana: semana, Carrera: strings.Repeat("c", 64), Apunte: strings.Repeat("d", 64), Despues: despues, Ronda: 7, Examen: examen, Donde: x.origen.URL + "/" + examen, Mejora: 5}
		return Donde{x.chico(n.Fichero()), x.origen.URL + "/nota.json"}, examen
	}
	sabe, _ := mentira.Uno(1)
	h, mejora := x.mejora(sabe, 1, x.q.c.Lista().TurnoDesde(x.hora+5*x.red.Perfil.Dia))
	dos, examen2 := nota(2, strings.Repeat("e", 64))
	uno, examen1 := nota(1, h.Modelo.Parche.Aprendido)
	b, _ := hex.DecodeString(dos.Sha256)
	x.anuncia = []cadena.Anuncio{{Accion: cadena.Accion{Destino: common.HexToAddress(x.red.Contratos.Registro), Datos: cadena.DatosDeAprobar(notas.Clave(2), [32]byte(b), dos.Direccion)}, Cuando: x.hora + 5*x.red.Perfil.Dia}}
	perdida := Donde{strings.Repeat("9", 64), "http://127.0.0.1:1/nota.json"}
	x.notas, x.quiere = []Donde{perdida, uno}, []Donde{mejora}
	ok(t, x.q.Vuelta(ctx))
	x.da("la anunciada y la aprobada, con su examen, y lo aprendido aunque falte otra nota", dos.Sha256, examen2, uno.Sha256, examen1, h.Modelo.Parche.Aprendido, h.Modelo.Parche.Sha256)
	if x.ofrece[perdida.Sha256] != "" {
		t.Error("ofrece una nota que no tiene")
	}
	// La que acaba de firmar un puesto de este servidor se guarda en ese momento, sin esperar a que se anuncie.
	otra, examen := []byte(`{"v":1}`), []byte("otro examen")
	ok(t, x.q.ConservarNota(otra, examen))
	x.da("la que se firma", sobre.ID(otra), sobre.ID(examen))
	if b, err := x.q.Leer(sobre.ID(examen)); err != nil || string(b) != string(examen) {
		t.Error(string(b), err)
	}
	// Desaparece quien las publicó, y esta puerta se vuelve a arrancar.
	x.origen.Close()
	delete(x.chicos, uno.Sha256)
	delete(x.chicos, dos.Sha256)
	x.abrir(x.q.c.Dir)
	x.q.recordar()
	ok(t, x.q.Vuelta(ctx))
	x.da("sin quien las publicó", dos.Sha256, examen2, uno.Sha256, examen1)
	// Pasa el tiempo y ya no se miran esas semanas: queda la de la mejora que se usa.
	x.anuncia, x.notas, x.quiere = nil, nil, nil
	x.aprobar(mejora, 1)
	hace := time.Now().Add(-41 * x.q.dia())
	for _, r := range x.ofrece {
		ok(t, os.Chtimes(r, hace, hace))
	}
	ok(t, x.q.Vuelta(ctx))
	x.da("la de la mejora que se usa", uno.Sha256, examen1, h.Modelo.Parche.Aprendido)
	if x.ofrece[dos.Sha256] != "" || x.ofrece[examen2] != "" {
		t.Error("sigue guardando la que ya no hace falta")
	}
}

// De los mismos datos salen siempre los mismos ficheros, y solo cambia lo aprendido.
func TestLaMismaMejoraSaleIgualEnTodasPartes(t *testing.T) {
	x := nuevoTaller(t)
	ctx, u := t.Context(), x.q.c.Lista().Ultima()
	sabe, _ := mentira.Uno(1)
	h, _ := x.mejora(sabe, 1, 1)
	for range 3 {
		otra, err := De(ctx, x.traer, u, sabe, x.origen.URL)
		ok(t, err)
		if len(otra.Ficheros) != 4 || len(h.Ficheros) != 4 {
			t.Fatal("faltan ficheros: ", len(h.Ficheros), len(otra.Ficheros))
		}
		for sha := range h.Ficheros {
			if otra.Ficheros[sha] == nil {
				t.Error("no sale igual")
			}
		}
	}
	v := vigencias.Vigencia{Trabajos: h.Trabajos}
	ok(t, SoloEso(ctx, x.traer, u, v))
	if h.Modelo.Parche.Archivo != "red-1.gguf" || otroNombre(h.Modelo) != "red-2.gguf" || otroNombre(tipos.Manifiesto{Parche: &tipos.Parche{Archivo: "red-grande-9.gguf"}}) != "red-grande-10.gguf" ||
		otroNombre(tipos.Manifiesto{Parche: &tipos.Parche{Archivo: "sinnumero.gguf"}}) != "sinnumero-2.gguf" {
		t.Error("el nombre del fichero no es el que toca")
	}
	if _, err := De(ctx, x.traer, v, sabe, x.origen.URL); err == nil || !strings.Contains(err.Error(), "ya usa la red") {
		t.Error("prepara como mejora lo mismo que ya hay: ", err)
	}
}

// Cuando no cabe todo se va lo más viejo, menos lo que se está examinando. Todas las puertas guardan lo mismo: si borrasen por el nombre, lo de esta semana lo borrarían todas a la vez, y nadie podría examinarlo.
func TestSiNoCabeSeVaLoMasViejo(t *testing.T) {
	x := nuevoTaller(t)
	sabe, _ := mentira.Uno(1)
	ok(t, x.q.Conservar(sabe))
	var viejos []string
	for i := range 8 { // de otras semanas: por su nombre van detrás. Son huecos, no ocupan de verdad
		r := x.q.ruta(strings.Repeat("f", 63)+strconv.Itoa(i), extSabe)
		ok(t, os.WriteFile(r, nil, 0o600))
		ok(t, os.Truncate(r, maxDisco/7))
		hace := time.Now().Add(-time.Duration(8-i) * x.q.dia())
		ok(t, os.Chtimes(r, hace, hace))
		viejos = append(viejos, r)
	}
	x.examina = []string{strings.Repeat("f", 63) + "0"} // la más vieja de todas
	ok(t, x.q.Vuelta(t.Context()))
	x.da("lo de esta semana", sobre.ID(sabe))
	quedan := ""
	for i, r := range viejos {
		if _, err := os.Stat(r); err == nil {
			quedan += strconv.Itoa(i)
		}
	}
	if quedan != "034567" {
		t.Errorf("de los ocho de antes, del más viejo al más nuevo, quedan %s", quedan)
	}
}
