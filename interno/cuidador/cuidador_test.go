package cuidador

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/simulacro"
)

type banco struct {
	t       *testing.T
	srv     *httptest.Server
	fich    map[string][]byte
	q       *Cuidador
	k       map[string]ed25519.PrivateKey
	sano    bool
	ordenes []string
	// alMandar decide cómo acaba cada orden a systemd; nil = siempre bien.
	alMandar func(que string) error
}

func nuevoBanco(t *testing.T) *banco {
	b := &banco{t: t, fich: map[string][]byte{}, k: map[string]ed25519.PrivateKey{}, sano: true}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/salud" {
			if !b.sano {
				w.WriteHeader(500)
			}
			return
		}
		x, ok := b.fich[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Write(x)
	}))
	t.Cleanup(b.srv.Close)
	ll := Llaves{Publicas: map[string]string{}, SoloHasta: time.Now().Add(time.Hour).Unix()}
	for _, n := range []string{"K1", "K2", "K3"} {
		p, k, _ := ed25519.GenerateKey(rand.Reader)
		b.k[n], ll.Publicas[n] = k, hex.EncodeToString(p)
	}
	d := t.TempDir()
	b.q = Nuevo(Config{ID: "p1", Dir: filepath.Join(d, "opt"), Datos: filepath.Join(d, "datos"), Ordenes: []string{b.srv.URL + "/orden"}, Llaves: ll, Servicio: "red", Salud: b.srv.URL + "/salud"})
	os.MkdirAll(b.q.C.Dir, 0o755)
	os.MkdirAll(b.q.C.Datos, 0o755)
	b.preparar(b.q)
	return b
}

// preparar conecta un cuidador a este banco: sin systemd y con esperas cortas.
func (b *banco) preparar(q *Cuidador) *Cuidador {
	q.EsperaSalud = 4 * time.Second
	q.Ejecutar = func(_ context.Context, n string, a ...string) error {
		b.ordenes = append(b.ordenes, strings.Join(a, " "))
		if b.alMandar != nil {
			return b.alMandar(a[0])
		}
		return nil
	}
	return q
}

// otro es el mismo servidor después de reiniciarse: solo queda lo que había en el disco.
func (b *banco) otro() *Cuidador { return b.preparar(Nuevo(b.q.C)) }

func (b *banco) dato(n string) string {
	x, err := os.ReadFile(filepath.Join(b.q.C.Datos, n))
	if err != nil {
		return "(no está)"
	}
	return string(x)
}

func (b *banco) todo() string {
	return b.actual() + "|" + b.dato("red.json") + "|" + strings.TrimSpace(b.dato("args")) + "|" + b.dato("campana.json") + "|" + b.dato("banco.jsonl")
}

func (b *banco) pon(n string, c string) Fichero {
	b.fich[n] = []byte(c)
	h := sha256.Sum256([]byte(c))
	return Fichero{URL: b.srv.URL + "/" + n, Sha256: hex.EncodeToString(h[:]), Bytes: int64(len(c))}
}

func (b *banco) publica(o Orden, llaves ...string) {
	o.V = 1
	if o.Caduca == 0 {
		o.Caduca = time.Now().Add(time.Hour).Unix()
	}
	c, _ := json.Marshal(o)
	var of OrdenFirmada
	for _, n := range llaves {
		of = Firmar(n, b.k[n], of, c)
	}
	b.fich["orden"], _ = json.Marshal(of)
}

func (b *banco) actual() string {
	x, _ := os.ReadFile(filepath.Join(b.q.C.Dir, "actual", "red"))
	return string(x)
}

func TestAplicaYVuelveAtras(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	ctx := context.Background()
	b.publica(Orden{Num: 1, Programa: b.pon("r1", "uno"), Red: b.pon("j1", `{"a":1}`), Args: map[string][]string{"p1": {"--puerta"}}}, "K1")
	if m, err := b.q.Mirar(ctx); err != nil || b.actual() != "uno" {
		t.Fatal(m, err, b.actual())
	}
	if m, _ := b.q.Mirar(ctx); m != "al día" {
		t.Fatal(m)
	}
	b.sano = false
	b.publica(Orden{Num: 2, Programa: b.pon("r2", "dos"), Red: b.pon("j2", `{"a":2}`)}, "K1")
	if _, err := b.q.Mirar(ctx); err == nil || b.actual() != "uno" {
		t.Fatal("debía volver a la versión anterior", err)
	}
	if j, _ := os.ReadFile(filepath.Join(b.q.C.Datos, "red.json")); string(j) != `{"a":1}` {
		t.Fatal("red.json debía volver", string(j))
	}
	b.sano = true
	if m, _ := b.q.Mirar(ctx); !strings.Contains(m, "ya falló") {
		t.Fatal("no debe insistir con una versión rota", m)
	}
	b.publica(Orden{Num: 3, Programa: b.pon("r3", "tres")}, "K1")
	if _, err := b.q.Mirar(ctx); err != nil || b.actual() != "tres" {
		t.Fatal(err)
	}
}

func TestRechazos(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	ctx := context.Background()
	falla := func(caso string) {
		t.Helper()
		if _, err := b.q.Mirar(ctx); err == nil {
			t.Fatal("aceptado:", caso)
		}
	}
	p := b.pon("r1", "uno")
	b.publica(Orden{Num: 1, Programa: p})
	falla("sin firma")
	b.publica(Orden{Num: 1, Programa: p, Caduca: time.Now().Add(-time.Minute).Unix()}, "K1")
	falla("caducada")
	malo := p
	malo.Sha256 = strings.Repeat("0", 64)
	b.publica(Orden{Num: 1, Programa: malo}, "K1")
	falla("resumen que no coincide")
	b.publica(Orden{Num: 5, Programa: p}, "K1")
	if _, err := b.q.Mirar(ctx); err != nil {
		t.Fatal(err)
	}
	b.publica(Orden{Num: 4, Programa: p}, "K1")
	falla("versión que baja")
	b.q.C.Llaves.SoloHasta = 0
	b.publica(Orden{Num: 6, Programa: p}, "K2")
	falla("una sola firma cuando ya hacen falta dos")
	b.publica(Orden{Num: 6, Programa: p}, "K2", "K2")
	falla("la misma firma dos veces")
	b.publica(Orden{Num: 6, Programa: p, Extras: map[string]Fichero{"../x": p}}, "K2", "K3")
	falla("nombre de fichero que se escapa")
	b.publica(Orden{Num: 7, Programa: p}, "K2", "K3")
	if _, err := b.q.Mirar(ctx); err != nil {
		t.Fatal(err)
	}
	_, k, _ := ed25519.GenerateKey(rand.Reader)
	b.k["K1"] = k
	b.publica(Orden{Num: 8, Programa: p}, "K1")
	falla("clave desconocida")
}

// El cuidador solo corre en los servidores del proyecto, que son Linux. En Windows no hay enlaces iguales.
func soloLinux(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("los servidores son Linux")
	}
}

// ordenRed es una orden completa: programa, red.json, opciones, campaña y banco.
func (b *banco) ordenRed(n int64, x string, mas ...string) Orden {
	o := Orden{Num: n, Programa: b.pon("prog"+x, "prog"+x), Red: b.pon("red"+x, "red"+x), Args: map[string][]string{"p1": {"args" + x}}, Extras: map[string]Fichero{"campana.json": b.pon("camp"+x, "camp"+x)}}
	for _, e := range mas {
		o.Extras[e] = b.pon(e+x, e+x)
	}
	return o
}

// Una versión que no arranca devuelve todo a su sitio: también la campaña, y quita los ficheros que antes no estaban.
// Con la campaña nueva y el red.json viejo, el servidor anterior tampoco arrancaba.
func TestVueltaAtrasDevuelveTodo(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.publica(b.ordenRed(1, "A"), "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil {
		t.Fatal(err)
	}
	antes := b.todo()
	b.sano = false
	b.publica(b.ordenRed(2, "B", "banco.jsonl"), "K1")
	if _, err := b.q.Mirar(t.Context()); err == nil {
		t.Fatal("debía fallar")
	}
	if x := b.todo(); x != antes || !strings.Contains(x, "campA|(no está)") {
		t.Fatalf("no ha vuelto todo:\nantes   %s\ndespués %s", antes, x)
	}
	if x := b.dato(FicheroOrden); x != `{"mala":2,"num":1}` {
		t.Fatal("desde fuera debe verse que la orden 2 falló:", x)
	}
	b.sano = true
	if m, _ := b.otro().Mirar(t.Context()); !strings.Contains(m, "ya falló") || b.todo() != antes {
		t.Fatal("tras reiniciarse debía seguir en la versión buena:", m, b.todo())
	}
}

// Un corte a mitad de las descargas no cambia nada: ni un fichero, ni un reinicio.
func TestCorteAlBajarNoTocaNada(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.publica(b.ordenRed(1, "A", "banco.jsonl"), "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil {
		t.Fatal(err)
	}
	antes, n := b.todo(), len(b.ordenes)
	for _, falta := range []string{"progB", "redB", "campB", "banco.jsonlB"} {
		b.publica(b.ordenRed(2, "B", "banco.jsonl"), "K1")
		bueno := b.fich[falta]
		delete(b.fich, falta)
		if _, err := b.q.Mirar(t.Context()); err == nil {
			t.Fatal("debía avisar de que falta", falta)
		}
		if b.todo() != antes || len(b.ordenes) != n {
			t.Fatalf("sin %s ha cambiado algo: %s", falta, b.todo())
		}
		b.fich[falta] = bueno
	}
	if _, err := b.q.Mirar(t.Context()); err != nil || !strings.HasPrefix(b.todo(), "progB|redB|argsB") {
		t.Fatal("con todo ya bajado debía aplicarse:", err, b.todo())
	}
}

// Apagar la máquina durante la comprobación no dice nada de la versión: al volver se deshace y se repite.
func TestApagadoAMitadNoDescartaUnaVersionBuena(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.publica(b.ordenRed(1, "A"), "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil {
		t.Fatal(err)
	}
	antes := b.todo()
	b.publica(b.ordenRed(2, "B", "banco.jsonl"), "K1")

	// Apagado con orden: systemd avisa al cuidador mientras espera a que el servicio conteste.
	b.sano = false
	ctx, apagar := context.WithCancel(t.Context())
	b.alMandar = func(string) error { apagar(); return nil }
	if _, err := b.q.Mirar(ctx); err == nil || b.q.leerEstado().Mala != 0 {
		t.Fatal("un apagado no debe descartar la orden:", err, b.q.leerEstado())
	}
	// systemd no deja reiniciar nada mientras se apaga: tampoco es culpa de la versión.
	b.alMandar = func(string) error { return errors.New("destructive transaction") }
	if _, err := b.otro().Mirar(t.Context()); err == nil || b.q.leerEstado().Mala != 0 {
		t.Fatal("un fallo de systemd no debe descartar la orden:", err, b.q.leerEstado())
	}
	// Corte de luz: el cuidador muere sin poder hacer nada.
	b.alMandar = nil
	if _, err := b.q.deshacer(t.Context()); err != nil || b.todo() != antes {
		t.Fatal("debía quedar como antes:", err, b.todo())
	}
	b.alMandar = func(string) error { panic("se va la luz") }
	func() {
		defer func() { recover() }()
		b.otro().Mirar(t.Context())
	}()
	if b.todo() == antes {
		t.Fatal("la prueba no ha llegado a cambiar nada")
	}
	// Al volver, sin red todavía, lo primero es dejarlo como estaba.
	b.alMandar = nil
	orden := b.fich["orden"]
	delete(b.fich, "orden")
	q := b.otro()
	if _, err := q.Mirar(t.Context()); err == nil || b.todo() != antes {
		t.Fatal("sin red debía deshacer lo que quedó a medias:", err, b.todo())
	}
	// Y cuando vuelve la red, la versión buena entra.
	b.fich["orden"], b.sano = orden, true
	if _, err := q.Mirar(t.Context()); err != nil || !strings.HasPrefix(b.todo(), "progB|redB|argsB|campB|banco.jsonlB") {
		t.Fatal("la versión buena debía acabar puesta:", err, b.todo())
	}
	if m, err := b.otro().Mirar(t.Context()); err != nil || m != "al día" {
		t.Fatal(m, err)
	}
}

// Si no se puede volver atrás (aquí, porque falta la copia), no se insiste con la misma orden, pero una posterior
// entra: sin eso el servidor se quedaría sin arreglo.
func TestSiNoPuedeVolverUnaOrdenNuevaLoArregla(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.publica(b.ordenRed(1, "A"), "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.publica(b.ordenRed(2, "B"), "K1")
	b.alMandar = func(string) error { panic("se va la luz") }
	func() {
		defer func() { recover() }()
		b.q.Mirar(t.Context())
	}()
	b.alMandar = nil
	if err := os.RemoveAll(filepath.Join(b.q.C.Dir, "vuelta")); err != nil {
		t.Fatal(err)
	}
	q := b.otro()
	if _, err := q.Mirar(t.Context()); err == nil || !strings.Contains(err.Error(), "antes de la orden 2") {
		t.Fatal("debía decir que no puede volver:", err)
	}
	b.publica(b.ordenRed(3, "C"), "K1")
	if _, err := q.Mirar(t.Context()); err != nil || !strings.HasPrefix(b.todo(), "progC|redC|argsC|campC") {
		t.Fatal("la orden 3 debía arreglarlo:", err, b.todo())
	}
	if m, err := q.Mirar(t.Context()); err != nil || m != "al día" {
		t.Fatal(m, err)
	}
}

// Lo que se guarda para volver atrás son ficheros de verdad: un enlace puesto por el servicio no lleva a otro sitio.
func TestLaCopiaNoSigueEnlaces(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.publica(b.ordenRed(1, "A"), "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil {
		t.Fatal(err)
	}
	ajeno := filepath.Join(t.TempDir(), "ajeno")
	if err := errors.Join(os.WriteFile(ajeno, []byte("SECRETO"), 0o600), os.Remove(filepath.Join(b.q.C.Datos, "red.json")), os.Symlink(ajeno, filepath.Join(b.q.C.Datos, "red.json"))); err != nil {
		t.Fatal(err)
	}
	b.sano = false
	b.publica(b.ordenRed(2, "B"), "K1")
	b.q.Mirar(t.Context())
	if x := b.dato("red.json"); strings.Contains(x, "SECRETO") {
		t.Fatal("el contenido de un fichero ajeno ha acabado en la carpeta del servicio")
	}
	if x, _ := os.ReadFile(ajeno); string(x) != "SECRETO" {
		t.Fatal("el fichero ajeno ha cambiado")
	}
}

// Una orden que aquí no cambia nada (por ejemplo, solo una avería para otro servidor) no reinicia.
func TestOrdenIgualNoReinicia(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.publica(b.ordenRed(1, "A"), "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil {
		t.Fatal(err)
	}
	n := len(b.ordenes)
	b.publica(b.ordenRed(2, "A"), "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil || len(b.ordenes) != n || b.q.leerEstado().Num != 2 {
		t.Fatal("debía apuntar la orden sin reiniciar:", err, b.ordenes)
	}
}

// Lo que pueden firmar los puestos llega con la orden y se queda en el disco sin reiniciar nada. Solo lo que diga la última que sea para
// este servidor.
func TestLasDecisionesNoReinician(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	ctx, p := context.Background(), b.pon("r1", "uno")
	va := func(n int64, decisiones, queda string, solo ...string) {
		t.Helper()
		b.publica(Orden{Num: n, Programa: p, Solo: solo, Decisiones: json.RawMessage(decisiones)}, "K1")
		if _, err := b.q.Mirar(ctx); err != nil {
			t.Fatal(err)
		}
		if x := b.dato(FicheroDecisiones); x != queda || len(b.ordenes) != 1 {
			t.Fatalf("orden %d: queda %s y se esperaba %s. Reinicios: %d", n, x, queda, len(b.ordenes))
		}
	}
	va(1, "", "(no está)")
	va(2, `{"permitidas":[{"v":1}]}`, `{"permitidas":[{"v":1}]}`)
	va(3, `{"vetar":["0x1"]}`, `{"permitidas":[{"v":1}]}`, "p2") // es para otro
	va(3, `{"vetar":["0x1"]}`, `{"vetar":["0x1"]}`, "p1")
	ok := os.Remove(filepath.Join(b.q.C.Datos, FicheroDecisiones))
	if ok != nil {
		t.Fatal(ok)
	}
	va(3, `{"vetar":["0x1"]}`, `{"vetar":["0x1"]}`, "p1") // si se borra, vuelve con la misma orden
	va(4, "", "(no está)")
	b.publica(Orden{Num: 5, Programa: p, Decisiones: json.RawMessage(`{"vetar":["0x2"]}`)})
	if _, err := b.q.Mirar(ctx); err == nil || b.dato(FicheroDecisiones) != "(no está)" {
		t.Fatal("una orden sin firmar ha dejado decisiones", err)
	}
}

// El plazo de una avería está en el disco: si el cuidador se para a mitad, al volver la termina.
func TestLaAveriaTerminaTrasUnReinicio(t *testing.T) {
	soloLinux(t)
	for _, tipo := range []string{simulacro.SinCadena, "parar"} {
		b := nuevoBanco(t)
		b.publica(Orden{Num: 1, Programa: b.pon("r1", "uno")}, "K1")
		if _, err := b.q.Mirar(t.Context()); err != nil {
			t.Fatal(err)
		}
		// Un cuidador que empezó la avería y murió: solo queda lo que dejó escrito.
		fin := time.Now().Unix() + 600
		ruta := b.q.rutaSimulacro()
		if tipo == "parar" {
			ruta = b.q.rutaParado()
		}
		if err := os.WriteFile(ruta, []byte(simulacro.Texto(tipo, fin)), 0o644); err != nil {
			t.Fatal(err)
		}
		b.ordenes = nil
		q := b.otro()
		if q.Mirar(t.Context()); len(b.ordenes) != 0 {
			t.Fatalf("%s: antes de su hora no se toca nada: %v", tipo, b.ordenes)
		}
		q.Hora = func() time.Time { return time.Unix(fin+60, 0) }
		q.Mirar(t.Context())
		if _, err := os.Stat(ruta); err == nil {
			t.Fatalf("%s: pasada su hora, el fichero debía desaparecer", tipo)
		}
		if tipo == "parar" && !slices.Equal(b.ordenes, []string{"start red"}) {
			t.Fatalf("el servicio debía volver a arrancar: %v", b.ordenes)
		}
	}
}

// Una avería de principio a fin con el cuidador vivo. Mientras dura no se cambia de versión: parecería que la nueva
// no arranca y se descartaría siendo buena.
func TestAveriaEmpiezaYTermina(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.publica(Orden{Num: 1, Programa: b.pon("r1", "uno")}, "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var l []string
	hechas := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(l, " ") }
	b.q.Ejecutar = func(_ context.Context, _ string, a ...string) error {
		mu.Lock()
		defer mu.Unlock()
		l = append(l, a[0])
		return nil
	}
	esperar := func(que string) {
		t.Helper()
		for range 120 {
			if hechas() == que {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("debía llegar a «%s» y va por «%s»", que, hechas())
	}
	averia := map[string]Simulacro{"p1": {Tipo: "parar", Desde: time.Now().Unix(), Segundos: 4}}
	b.publica(Orden{Num: 2, Programa: b.pon("r1", "uno"), Simulacro: averia}, "K1")
	if _, err := b.q.Mirar(t.Context()); err != nil {
		t.Fatal(err)
	}
	esperar("stop")
	b.publica(Orden{Num: 3, Programa: b.pon("r3", "tres")}, "K1")
	if _, err := b.q.Mirar(t.Context()); err == nil || b.actual() != "uno" || b.q.leerEstado().Mala != 0 {
		t.Fatal("durante la avería la orden nueva debía esperar, sin darse por mala:", err)
	}
	esperar("stop start")
	if _, err := b.q.Mirar(t.Context()); err != nil || b.actual() != "tres" || b.q.parado() {
		t.Fatal("al terminar la avería debía entrar la versión nueva:", err)
	}
}

// Pasados los primeros días hacen falta dos firmas de tres, y sirven dos cualesquiera: si se pierde K1, las otras
// dos mandan. Una sola, ninguna de las tres.
func TestSinK1BastanK2YK3(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.q.C.Llaves.SoloHasta = time.Now().Add(-time.Hour).Unix()
	delete(b.k, "K1") // perdida o destruida
	b.publica(Orden{Num: 1, Programa: b.pon("r1", "uno")}, "K2", "K3")
	if _, err := b.q.Mirar(t.Context()); err != nil || b.actual() != "uno" {
		t.Fatal("K2 y K3 debían bastar sin K1:", err)
	}
	for _, sola := range []string{"K2", "K3"} {
		b.publica(Orden{Num: 2, Programa: b.pon("r2", "dos")}, sola)
		if _, err := b.q.Mirar(t.Context()); err == nil {
			t.Fatal("una sola firma no basta pasados los primeros días:", sola)
		}
	}
}

// GitHub da con el nombre de la rama la orden de antes hasta cinco minutos: se pide con el número del último commit. Si eso falla, sirve la de siempre.
func TestLaOrdenNoEsperaALaCopiaDeGitHub(t *testing.T) {
	soloLinux(t)
	b := nuevoBanco(t)
	b.q.GitHub, b.q.Raw = b.srv.URL+"/github/", b.srv.URL+"/raw/"
	b.q.C.Ordenes = []string{b.srv.URL + "/raw/cuenta/repo/ordenes/orden.json"}
	const commit, otro = "71059a99bd02086b7b02a93f91aedda6dbd98863", "0123456789012345678901234567890123456789"
	orden := func(n int64, donde string) {
		b.publica(b.ordenRed(n, "x"), "K1")
		b.fich["raw/cuenta/repo/"+donde+"/orden.json"] = b.fich["orden"]
	}
	orden(1, "ordenes")
	orden(2, commit)
	orden(9, otro)
	b.fich["github/cuenta/repo/info/refs"] = []byte("001e# service=git-upload-pack\n0000015a" + otro + " HEAD\x00multi_ack symref=HEAD:refs/heads/main\n003d" + otro + " refs/heads/main\n0047" + otro +
		" refs/heads/ordenes-prueba\n0040" + commit + " refs/heads/ordenes\n0000")
	if m, err := b.q.Mirar(t.Context()); err != nil || b.q.leerEstado().Num != 2 {
		t.Fatal("se ha quedado con la copia vieja:", m, err, b.q.leerEstado().Num)
	}
	orden(3, "ordenes")
	for _, x := range []string{"", "no se entiende", "0040" + strings.Repeat("z", 40) + " refs/heads/ordenes\n"} {
		b.fich["github/cuenta/repo/info/refs"] = []byte(x)
		if x == "" {
			delete(b.fich, "github/cuenta/repo/info/refs")
		}
		if m, err := b.q.Mirar(t.Context()); err != nil || b.q.leerEstado().Num != 3 {
			t.Fatal("sin saber el commit no lee la de siempre:", x, m, err)
		}
	}
	// Por ahí se elige de dónde se lee, no a quién se obedece: ni una orden vieja ni una sin firmar pasan, y se sigue con la de siempre.
	b.fich["github/cuenta/repo/info/refs"] = []byte("0040" + commit + " refs/heads/ordenes\n")
	b.publica(b.ordenRed(4, "x"))
	for que, mala := range map[string][]byte{"vieja": b.fich["raw/cuenta/repo/"+commit+"/orden.json"], "sin firmar": b.fich["orden"]} {
		b.fich["raw/cuenta/repo/"+commit+"/orden.json"] = mala
		if m, err := b.q.Mirar(t.Context()); err != nil || m != "al día" || b.q.leerEstado().Num != 3 {
			t.Fatal("ha hecho caso a una orden", que, m, err, b.q.leerEstado().Num)
		}
	}
}
