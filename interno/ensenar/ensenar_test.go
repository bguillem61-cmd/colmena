package ensenar

import (
	"bufio"
	"cmp"
	"colmena/interno/aspirantes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/descarga"
	"colmena/interno/motor"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

type deMentira struct{ falla bool }

func (deMentira) Cuenta() string { return "0xABCDEF0000000000000000000000000000000001" }
func (d deMentira) FirmarTexto(t string) (string, error) {
	if d.falla {
		return "", errors.New("no hay clave en 0x1234")
	}
	return "firma de " + t, nil
}

// --- Qué puede un ordenador ---

func TestPuede(t *testing.T) {
	const gib = 1 << 30
	bueno := Equipo{SO: "linux", Arq: "amd64", Memoria: 33e9, Disco: 200e9, Tarjeta: motor.Grafica{Texto: "NVIDIA GeForce RTX 4090", Total: 24564 << 20}, Controlador: 580}
	con := func(f func(e *Equipo)) Equipo { e := bueno; f(&e); return e }
	for _, c := range []struct {
		nombre string
		e      Equipo
		puede  bool
		dice   string
	}{
		{"una 4090 con 32 GB", bueno, true, "RTX 4090"},
		{"una 3090 con 31 GiB de verdad", con(func(e *Equipo) {
			e.Tarjeta = motor.Grafica{Texto: "RTX 3090", Total: 24576 << 20}
			e.Memoria = 31 * gib
		}), true, "RTX 3090"},
		{"una 3060 de 12 GB con 64 GB", con(func(e *Equipo) {
			e.Tarjeta = motor.Grafica{Texto: "RTX 3060", Total: 12288 << 20}
			e.Memoria = 62 * gib
		}), false, "Tu tarjeta (RTX 3060) tiene 12 GB y para enseñar hace falta una de 24."},
		{"una de 16 GB", con(func(e *Equipo) { e.Tarjeta.Total = 16376 << 20 }), false, "tiene 16 GB"},
		{"una de 8 GB", con(func(e *Equipo) { e.Tarjeta.Total = 8192 << 20 }), false, "tiene 8 GB"},
		{"sin tarjeta", con(func(e *Equipo) { e.Tarjeta = motor.Grafica{} }), false, "No encuentro ninguna tarjeta"},
		{"16 GB de memoria", con(func(e *Equipo) { e.Memoria = 16e9 }), false, "16 GB de memoria"},
		{"controlador viejo", con(func(e *Equipo) { e.Controlador = 550 }), false, "es el 550 y hace falta el 580"},
		{"controlador que no se sabe", con(func(e *Equipo) { e.Controlador = 0 }), true, ""},
		{"disco lleno", con(func(e *Equipo) { e.Disco = 20e9 }), false, "Hacen falta 45 GB libres"},
		{"disco justo con todo ya bajado", con(func(e *Equipo) { e.Disco, e.Bajado = 20e9, 31e9 }), true, ""},
		{"disco vacío del todo con todo ya bajado", con(func(e *Equipo) { e.Disco, e.Bajado = 1e9, 60e9 }), false, "quedan 1 GB"},
		{"Windows", con(func(e *Equipo) { e.SO = "windows" }), false, "solo para ordenadores con Linux"},
		{"Mac", con(func(e *Equipo) { e.SO, e.Arq = "darwin", "arm64" }), false, "solo para ordenadores con Linux"},
		{"Linux con ARM", con(func(e *Equipo) { e.Arq = "arm64" }), false, "Intel o AMD"},
	} {
		r := c.e.Puede(aspirantes.Pide{})
		if r.Puede != c.puede || !strings.Contains(r.Motivo, c.dice) {
			t.Errorf("%s: %+v", c.nombre, r)
		}
		if r.Motivo == "" || (r.Otra == "") != r.Puede {
			t.Errorf("%s: tiene que decir por qué y qué otra cosa puede hacer: %+v", c.nombre, r)
		}
	}
	// Otra IA pide otra cosa: lo que diga quien la presentó. Con la pequeña que trae el programa basta una tarjeta de 16 GB.
	tarjeta := func(gb, memoria, disco uint64) Respuesta {
		return con(func(e *Equipo) { e.Tarjeta.Total, e.Memoria, e.Disco = int64(gb*gib)-8<<20, memoria*1e9, disco*1e9 }).Puede(aspirantes.Pide{Tarjeta: 16, Memoria: 15})
	}
	if r := tarjeta(16, 16, 40); !r.Puede || r.ConMemoria {
		t.Errorf("con 16 GB tiene que poder: %+v", r)
	}
	for _, c := range []struct {
		r    Respuesta
		dice string
	}{{tarjeta(12, 32, 60), "tiene 12 GB y para enseñar hace falta una de 16"}, {tarjeta(16, 12, 60), "12 GB de memoria"}, {tarjeta(16, 32, 10), "Hacen falta 37 GB libres"}} {
		if c.r.Puede || !strings.Contains(c.r.Motivo, c.dice) {
			t.Errorf("tenía que decir %q: %+v", c.dice, c.r)
		}
	}
	// Cuando se sabe lo que ocupa esa IA, el sitio sale de ahí: la pequeña ocupa 2,7 GB, y no los 16 que le cabrían a su tarjeta.
	pequena := aspirantes.Pide{Tarjeta: 16, Memoria: 15, Modelo: 2_740_937_888}
	for libre, puede := range map[uint64]bool{26e9: true, 20e9: false} {
		r := con(func(e *Equipo) { e.Tarjeta.Total, e.Disco = 16*gib, libre }).Puede(pequena)
		if r.Puede != puede || !puede && !strings.Contains(r.Motivo, "Hacen falta 25 GB libres") {
			t.Errorf("con %d GB libres: %+v", libre/1e9, r)
		}
	}
	var ficha struct{ Modelo struct{ Bytes int64 } }
	if b, err := os.ReadFile("../../spec/manifiestos/qwen3.6-35b-a3b.json"); err != nil || json.Unmarshal(b, &ficha) != nil || ficha.Modelo.Bytes != bytesGrande {
		t.Errorf("la IA grande ocupa %d: %v", ficha.Modelo.Bytes, err)
	}
	// El camino de las de 12 GB, que está apagado.
	conChicas = true
	defer func() { conChicas = false }()
	chica := func(memoria uint64) Respuesta {
		return con(func(e *Equipo) { e.Tarjeta.Total, e.Memoria = 12*gib, memoria }).Puede(aspirantes.Pide{})
	}
	if r := chica(64e9); !r.Puede || !r.ConMemoria || bueno.Puede(aspirantes.Pide{Tarjeta: 24, Memoria: 31}).ConMemoria {
		t.Errorf("con_memoria solo con las tarjetas en las que no cabe entero: %+v", r)
	}
	if r := chica(33e9); r.Puede || !strings.Contains(r.Motivo, "60 GB de memoria") {
		t.Errorf("con 12 GB de tarjeta hace falta más memoria: %+v", r)
	}
}

func TestSitioEnLaTarjeta(t *testing.T) {
	grande, chica := Equipo{Tarjeta: motor.Grafica{Total: 24564 << 20}}, Equipo{Tarjeta: motor.Grafica{Total: 12288 << 20}}
	for _, c := range []struct {
		e     Equipo
		libre int64
		cabe  bool
	}{{grande, 24e9, true}, {grande, 12e9, false}, {chica, 11.8e9, true}, {chica, 6e9, false}, {grande, 0, true}} {
		err := sitioEnLaTarjeta(c.e, c.libre, aspirantes.Pide{})
		var a *Averia
		if (err == nil) != c.cabe || err != nil && (!errors.As(err, &a) || a.Fija) {
			t.Errorf("%d libres de %d: %v", c.libre, c.e.Tarjeta.Total, err)
		}
	}
	x := &Ensenador{cfg: Config{Datos: t.TempDir()}, equipo: grande}
	x.equipo.Cual = 1
	if s := strings.Join(x.entorno(Preparado{}), " "); !strings.Contains(s, "CUDA_VISIBLE_DEVICES=1") || !strings.Contains(s, "CUDA_DEVICE_ORDER=PCI_BUS_ID") {
		t.Error("con dos tarjetas no elige la segunda")
	}
}

// El modelo se abre desde una carpeta en la que está solo, sin ocupar el doble.
func TestModeloAparte(t *testing.T) {
	d := t.TempDir()
	m := filepath.Join(d, "modelos", modeloGrande)
	_ = os.MkdirAll(filepath.Dir(m), 0o700)
	_ = os.WriteFile(m, make([]byte, 1<<20), 0o600)
	_ = os.WriteFile(filepath.Join(d, "modelos", "otro.gguf"), []byte("x"), 0o600)
	p := aparte(d, m)
	l, _ := os.ReadDir(filepath.Dir(p))
	if p == m || len(l) != 1 || filepath.Base(p) != modeloGrande || aparte(d, m) != p {
		t.Fatal(p, len(l))
	}
	if n := SeBorra(d, false); n != 0 { // el modelo se queda: el botón no puede prometer ese sitio
		t.Errorf("dice que se liberan %d bytes", n)
	}
	if n := Ocupa(d); n != 1<<20 {
		t.Errorf("dice que ocupa %d", n)
	}
	if _, err := Borrar(d, true); err != nil || existeFichero(m) || existeFichero(p) || !existeFichero(filepath.Join(d, "modelos", "otro.gguf")) {
		t.Error("no borra lo que tiene que borrar", err)
	}
}

// --- La firma ---

func pedirFirmas(t *testing.T, f Firmante, lineas string) []string {
	t.Helper()
	a, b := net.Pipe()
	fin := make(chan error, 1)
	go func() { fin <- atenderFirmas(a, f); a.Close() }()
	go func() { _, _ = b.Write([]byte(lineas)) }()
	var r []string
	_ = b.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	s := bufio.NewScanner(b)
	for s.Scan() {
		r = append(r, s.Text())
	}
	b.Close()
	<-fin
	return r
}

func TestSoloSeFirmaLoDeEnsenar(t *testing.T) {
	pide := func(id int, texto string) string {
		b, _ := json.Marshal(map[string]any{"id": id, "texto": texto})
		return string(b) + "\n"
	}
	r := pedirFirmas(t, deMentira{}, pide(1, "rv1/enjambre/aporte\nabc")+pide(2, "rv1/cuenta\n0x1234")+pide(3, "")+pide(4, "rv1/enjambre")+pide(5, " rv1/enjambre/x")+
		pide(6, "rv1/enjambre/"+strings.Repeat("a", maxTexto))+pide(7, "rv1/enjambre/"+strings.Repeat("ñ", 100)))
	if len(r) != 8 || r[0] != `{"cuenta":"0xabcdef0000000000000000000000000000000001"}` {
		t.Fatalf("%q", r)
	}
	for i, l := range r[1:] {
		var x struct {
			ID    int
			Firma *string
			No    *string
		}
		if err := json.Unmarshal([]byte(l), &x); err != nil || x.ID != i+1 {
			t.Fatalf("%s: %v", l, err)
		}
		if si := i == 0 || i == 6; (x.Firma != nil) != si || (x.No != nil) == si {
			t.Errorf("la petición %d: %s", i+1, l)
		}
	}
	// Un fallo de la cartera no cuenta por ahí ni rutas ni claves.
	if r := pedirFirmas(t, deMentira{falla: true}, pide(1, "rv1/enjambre/x")); len(r) != 2 || strings.Contains(r[1], "1234") || !strings.Contains(r[1], `"no"`) {
		t.Errorf("%q", r)
	}
	// Lo que no se entiende cierra el canal: no se sigue adivinando.
	for _, mal := range []string{"hola\n", `{"id":1}` + "\n", `{"texto":"rv1/enjambre/x"}` + "\n", strings.Repeat("x", maxLinea+10) + "\n"} {
		if r := pedirFirmas(t, deMentira{}, mal+pide(9, "rv1/enjambre/x")); len(r) != 1 {
			t.Errorf("tras %.20q ha seguido firmando: %q", mal, r)
		}
	}
}

// Ningún otro mensaje que se firme en la red puede empezar como los de enseñar: si no, se podría pedir por ahí la firma de otra cosa.
func TestNadaMasEmpiezaIgual(t *testing.T) {
	if !strings.HasPrefix(prefijoFirma, tipos.VersionProtocolo) {
		t.Fatal("los de enseñar tienen que ser del protocolo")
	}
	re := regexp.MustCompile(`"(enjambre[^"]*)"`)
	err := filepath.WalkDir("..", func(f string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(f, ".go") || strings.HasSuffix(f, "_test.go") || strings.Contains(f, "ensenar") || strings.Contains(f, "premios") { // premios los lee, y los firma solo para sus pruebas
			return err
		}
		b, err := os.ReadFile(f)
		for _, x := range re.FindAllStringSubmatch(string(b), -1) {
			if strings.HasPrefix(x[1], "enjambre/") && !strings.Contains(f, "claves") && !strings.Contains(f, "premios") { // premios lee lo que firmaron otros; su paquete falsa es solo para pruebas
				t.Errorf("%s firma algo que empieza por %q", f, x[1])
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// --- Lo que cuenta el proceso ---

func TestSucesos(t *testing.T) {
	var l []suceso
	malo := strings.Repeat("y", 70<<10)
	texto := `{"t":"fase","fase":"escribiendo","detalle":"paso 3"}` + "\nbasura\n" + `{"fase":"sin tipo"}` + "\n" + malo + "\n" +
		`{"t":"error","texto":"una\nfrase\u001b[31m con\u202e trampas","grave":true}` + "\n" + `{"t":"cuenta","carrera":"` + strings.Repeat("a", 64) + `","paso":12,"aportes":3,"dentro":2,"repasos":1,"fichas":12345,"huella":"ff"}` + "\n"
	if err := leerSucesos(strings.NewReader(texto), func(s suceso) { l = append(l, s) }); err != nil {
		t.Fatal(err)
	}
	if len(l) != 3 || l[0].Fase != "escribiendo" || l[1].Texto != "una frase[31m con trampas" || !l[1].Grave || l[2].Paso != 12 || l[2].Fichas != 12345 || l[2].Dentro != 2 {
		t.Fatalf("%+v", l)
	}
	if x := frase(strings.Repeat("a", 1000)); len([]rune(x)) != 300 {
		t.Errorf("%d letras", len([]rune(x)))
	}
}

func TestFraseDeCadaFase(t *testing.T) {
	fases := []string{Parado, Mirando, Bajando, Comprobando, Preparando, Buscando, AlDia, Escribiendo, Aprendiendo, Repasando, Entregando, Esperando, Parando, Pausado, ConFallo}
	seis := int64(6 * 60)
	for _, f := range fases {
		for _, e := range []Estado{{Fase: f, Error: "Falla."}, {Fase: f, Error: "Falla.", Carrera: &Carrera{Paso: 3, Aportes: 2, Dentro: 1, Repasos: 1}}, {Fase: f, Error: "Falla.", Detalle: "algo."},
			{Fase: f, Error: "Falla.", Progreso: &Progreso{Hechos: 1e9, Total: 27e9, QuedanS: &seis}}} {
			if s := Frase(e); s == "" || strings.Contains(s, "..") || !strings.HasSuffix(s, ".") {
				t.Errorf("%s: %q", f, s)
			}
		}
	}
	if s := Frase(Estado{Fase: Bajando, Progreso: &Progreso{Hechos: 1.2e9, Total: 27.3e9, QuedanS: &seis}}); s != "Bajo lo que hace falta. 1,2 GB de 27,3 GB, faltan unos 6 minutos." {
		t.Error(s)
	}
	if s := Frase(Estado{Fase: Esperando, Detalle: "turno", Carrera: &Carrera{Paso: 3}}); !strings.HasPrefix(s, "Espero mi turno: ") {
		t.Errorf("a quien está en la cola se le dice %q", s)
	}
	if s := Frase(Estado{Fase: Escribiendo, Carrera: &Carrera{Paso: 3, Aportes: 1, Dentro: 1, Repasos: 2}}); s != "La IA hace ejercicios. Paso 3: 1 aporte entregado, 1 ya dentro, y 2 repasos." {
		t.Error(s)
	}
}

// --- El entorno del proceso no lleva secretos ---

func TestEntornoSinSecretos(t *testing.T) {
	for _, v := range []string{"RED_CONTRASENA", "RED_SECRETOS", "AWS_SECRET_ACCESS_KEY", "GITHUB_TOKEN", "LD_PRELOAD", "PYTHONPATH", "PYTHONSTARTUP", "PYTORCH_CUDA_ALLOC_CONF"} {
		t.Setenv(v, "secreto")
	}
	t.Setenv("CUDA_VISIBLE_DEVICES", "1") // lo que haya elegido la persona manda
	x := &Ensenador{cfg: Config{Datos: t.TempDir()}}
	e := x.entorno(Preparado{Motor: "/m"})
	s := strings.Join(e, "\n")
	if strings.Contains(s, "secreto") {
		t.Errorf("pasa un secreto:\n%s", s)
	}
	for _, v := range []string{"CUDA_VISIBLE_DEVICES=1", "HF_HUB_OFFLINE=1", "UNSLOTH_AUTO_INSTALL=0", "LLAMA_DIR=/m", "HF_HOME=" + x.cfg.Datos, "UNSLOTH_COMPILE_LOCATION=" + x.cfg.Datos, "TRITON_CACHE_DIR=" + x.cfg.Datos,
		"TORCHINDUCTOR_CACHE_DIR=" + x.cfg.Datos, "OMP_NUM_THREADS="} {
		if !strings.Contains(s, v) {
			t.Errorf("falta %s", v)
		}
	}
	// En la ficha del taller, lo que depende del ordenador va explicado con palabras: nada de eso puede llegar al proceso.
	for n, v := range ficha().Entorno {
		if strings.Trim(v, "0123456789") != "" && v != "false" && v != "true" && strings.Contains("\n"+s+"\n", "\n"+n+"="+v+"\n") {
			t.Errorf("%s lleva una explicación en vez de un valor: %q", n, v)
		}
	}
}

// --- Encontrar una carrera ---

type mesaDePega struct {
	nombre, manifiesto, formato, primera, parteDe string
	aspirante, red                                string
	abierta, fin                                  bool
	paso, equipos                                 int
	desde, hasta                                  int64
	perdida                                       bool
	man                                           []byte
	firma, abrio                                  *ecdsa.PrivateKey // de quién es la mesa, y quién firmó el primer paso; nil = no contesta a eso
	otraURL                                       string            // la dirección que dice que es suya, si no es esta
}

// conf son los ajustes de la carrera, con el identificador que sale de ellos.
func (m mesaDePega) conf() []byte {
	c := map[string]any{"nombre": m.nombre, "manifiesto": m.manifiesto, "banco": strings.Repeat("b", 64), "ajustes": map[string]any{"formato": m.formato, "respuestas": 8, "max_fichas": 64}}
	if m.parteDe != "" {
		c["parte_de"] = m.parteDe
	}
	if m.aspirante != "" {
		c["aspirante"] = m.aspirante
	}
	if m.red != "" {
		c["extras"] = map[string]any{"red": m.red}
	}
	if m.abierta {
		r := map[string]any{"calla": 30, "primera": m.primera, "desde": m.desde}
		if m.hasta > 0 {
			r["hasta"] = m.hasta
		}
		c["relevo"] = r
	}
	b, _ := json.Marshal(c)
	c["id"] = sobre.ID(b)
	b, _ = json.Marshal(c)
	return b
}

var conocido = strings.Repeat("c", 64)

// claveDe da siempre la misma clave para un nombre, y cuentaDe, su cuenta.
func claveDe(nombre string) *ecdsa.PrivateKey {
	k, err := crypto.ToECDSA(crypto.Keccak256([]byte("enseñar/" + nombre)))
	if err != nil {
		panic(err)
	}
	return k
}

func cuentaDe(nombre string) string {
	return strings.ToLower(sobre.Dir(crypto.PubkeyToAddress(claveDe(nombre).PublicKey)))
}

func firmado(k *ecdsa.PrivateKey, tipo string, x any) tipos.Sobre {
	b, _ := json.Marshal(x)
	s, err := sobre.CerrarBytes(k, tipo, b)
	if err != nil {
		panic(err)
	}
	return s
}

func (m mesaDePega) id() string {
	var x Mesa
	_ = x.leer(m.conf())
	return x.Carrera
}

// abiertaPor hace que la abra de verdad esa cuenta: suya es la mesa, y suya la firma del primer paso.
func (m mesaDePega) abiertaPor(nombre string) mesaDePega {
	m.primera, m.firma, m.abrio = cuentaDe(nombre), claveDe(nombre), claveDe(nombre)
	return m
}

func (m mesaDePega) abrir(t *testing.T) string {
	var yo string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cabeza":
			if m.firma == nil {
				http.NotFound(w, r)
				return
			}
			suya := cmp.Or(m.otraURL, yo)
			c := map[string]any{"carrera": m.id(), "reto": r.URL.Query().Get("reto"), "apuntes": m.paso, "paso": m.paso, "fin": m.fin,
				"anuncio": firmado(m.firma, "enjambre/mesa", map[string]any{"carrera": m.id(), "url": suya})}
			_ = json.NewEncoder(w).Encode(map[string]any{"firmada": firmado(m.firma, "enjambre/cabeza", c)})
		case "/apuntes":
			l := []tipos.Sobre{}
			if m.paso > 0 && m.abrio != nil {
				l = append(l, firmado(m.abrio, "enjambre/paso", map[string]any{"anterior": m.id(), "ms": m.desde + 500, "aportes": []any{}, "espera": []any{}, "repasos": []any{}, "fuera": []any{}, "azar": []any{}, "ronda": 1, "huella": conocido, "fin": false}))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"apuntes": l})
		case "/config":
			_, _ = w.Write(m.conf())
		case "/estado":
			q := map[string]any{}
			for i := range m.equipos {
				q[fmt.Sprint(i)] = 1
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"paso": m.paso, "fin": m.fin, "perdida": m.perdida, "equipos": q})
		case "/manifiesto.json":
			_, _ = w.Write(m.man)
		}
	}))
	yo = s.URL
	t.Cleanup(s.Close)
	return s.URL
}

func TestBuscarCarrera(t *testing.T) {
	bueno := tipos.Manifiesto{}
	bueno.Modelo.Sha256, bueno.Modelo.Archivo, bueno.Modelo.Fuentes = strings.Repeat("7", 64), modeloGrande, []string{"https://bueno"}
	conoce := func(sha string) (tipos.Manifiesto, bool) { return bueno, sha == conocido }
	normal := mesaDePega{nombre: "a", manifiesto: conocido, formato: "q4", abierta: true, paso: 5, equipos: 3}
	con := func(f func(*mesaDePega)) mesaDePega { m := normal; f(&m); return m }
	buscar := func(ms ...mesaDePega) (string, tipos.Manifiesto, error) {
		b := &Buscador{Conocido: conoce, Modelos: []tipos.Manifiesto{bueno}}
		for _, m := range ms {
			b.Fijas = append(b.Fijas, m.abrir(t))
		}
		l, man, err := b.Buscar(context.Background())
		if err != nil {
			return "", man, err
		}
		return l[0].Nombre, man, nil
	}
	if c, man, err := buscar(normal); c != "a" || man.Modelo.Archivo != modeloGrande || err != nil {
		t.Fatal(c, err)
	}
	if _, _, err := buscar(con(func(m *mesaDePega) { m.fin = true })); !errors.Is(err, ErrNinguna) {
		t.Errorf("una acabada: %v", err)
	}
	if _, _, err := buscar(con(func(m *mesaDePega) { m.abierta = false })); err == nil {
		t.Error("una de invitación no sirve")
	}
	var a *Averia
	if _, _, err := buscar(con(func(m *mesaDePega) { m.formato = "fp8" })); !errors.As(err, &a) || !strings.Contains(a.Texto, "máquinas grandes") {
		t.Errorf("una de 96 GB: %v", err)
	}
	if _, _, err := buscar(con(func(m *mesaDePega) { m.manifiesto = strings.Repeat("e", 64) })); !errors.As(err, &a) || !strings.Contains(a.Texto, "Actualiza") {
		t.Errorf("una de otro modelo: %v", err)
	}
	// La que tiene más equipos, aunque vaya por un paso anterior.
	if c, _, err := buscar(normal, con(func(m *mesaDePega) { m.nombre, m.equipos, m.paso = "b", 9, 2 })); c != "b" || err != nil {
		t.Error(c, err)
	}
	// Otra ficha del mismo modelo vale, pero lo que se baja sale siempre de la que trae el programa: una mesa no puede cambiar las direcciones.
	suya := bueno
	suya.Modelo.Fuentes = []string{"https://malo"}
	b, _ := json.Marshal(suya)
	if c, man, err := buscar(con(func(m *mesaDePega) { m.manifiesto, m.man = sobre.ID(b), b })); c != "a" || err != nil || man.Modelo.Fuentes[0] != "https://bueno" {
		t.Errorf("%v %v %v", c, man.Modelo.Fuentes, err)
	}
	if _, _, err := buscar(con(func(m *mesaDePega) { m.manifiesto, m.man = strings.Repeat("0", 64), b })); err == nil {
		t.Error("una ficha que no es la que dice")
	}
}

// La misma aspirante puede estar en dos redes a la vez, y la mesa de una, que se conoce de antes, llevar ahora la carrera de la otra. Quien enseña pasa de largo: ahí no cobraría. Las que no dicen de qué red son valen como siempre.
func TestNoSeEntraEnLaDeOtraRed(t *testing.T) {
	bueno := tipos.Manifiesto{}
	bueno.Modelo.Sha256, bueno.Modelo.Archivo = strings.Repeat("7", 64), modeloGrande
	mia, suya := "0x"+strings.Repeat("aB", 20), "0x"+strings.Repeat("c1", 20)
	mesa := func(nombre, red string, equipos int) mesaDePega {
		return mesaDePega{nombre: nombre, red: red, manifiesto: conocido, formato: "q4", abierta: true, paso: 5, equipos: equipos}
	}
	buscar := func(red string, fija bool, ms ...mesaDePega) (string, error) {
		b := &Buscador{Local: true, Red: red, Conocido: func(sha string) (tipos.Manifiesto, bool) { return bueno, sha == conocido }, Modelos: []tipos.Manifiesto{bueno}}
		for _, m := range ms {
			if u := m.abrir(t); fija {
				b.Fijas = append(b.Fijas, u)
			} else {
				b.DeRed = append(b.DeRed, u)
			}
		}
		l, _, err := b.Buscar(t.Context())
		if err != nil {
			return "", err
		}
		return l[0].Nombre, nil
	}
	if c, err := buscar(mia, false, mesa("la de la otra", suya, 9), mesa("la mía", strings.ToLower(mia), 1)); c != "la mía" || err != nil {
		t.Errorf("entra en «%s»: %v", c, err)
	}
	if c, err := buscar(mia, false, mesa("una de antes", "", 1)); c != "una de antes" || err != nil {
		t.Errorf("una que no dice de qué red es: «%s», %v", c, err)
	}
	if c, err := buscar(mia, false, mesa("la de la otra", suya, 9)); err == nil {
		t.Errorf("sin ninguna de la suya entra en «%s»", c)
	}
	var a *Averia
	if _, err := buscar(mia, true, mesa("la de la otra", suya, 9)); !errors.As(err, &a) || !strings.Contains(a.Texto, "de otra red") {
		t.Errorf("si la mesa la ha dicho la persona, hay que decirle por qué no: %v", err)
	}
	if c, err := buscar("", false, mesa("la de la otra", suya, 9)); c == "" || err != nil {
		t.Errorf("sin saber su red no se puede mirar: %v", err)
	}
}

func TestDondeSeBusca(t *testing.T) {
	buena := mesaDePega{nombre: "a", manifiesto: conocido, formato: "q4", abierta: true}
	conoce := func(string) (tipos.Manifiesto, bool) { return tipos.Manifiesto{}, true }
	u := buena.abrir(t)
	var pedidas []string
	var mu sync.Mutex
	puerta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		pedidas = append(pedidas, r.URL.Path)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"mesas": []string{u}})
	}))
	defer puerta.Close()
	registro := 0
	b := &Buscador{Conocido: conoce, Local: true, DeRed: []string{"http://127.0.0.1:1"}, Puertas: func() []string { return []string{puerta.URL} },
		Registro: func(context.Context) ([]cadena.AnuncioPuerta, error) { registro++; return nil, nil }}
	if l, _, err := b.Buscar(context.Background()); err != nil || l[0].URL != u {
		t.Fatal(l, err)
	}
	if registro != 0 || len(pedidas) != 1 || pedidas[0] != "/v1/mesas" {
		t.Errorf("con una puerta que la dice no hace falta leer la cadena: %d %v", registro, pedidas)
	}
	// Sin puertas, por el contrato. Fuera de las pruebas no se visita nada de dentro de casa, lo diga quien lo diga.
	p := strings.TrimPrefix(u, "http://127.0.0.1:")
	anuncio := cadena.AnuncioPuerta{Dominio: "p" + p + ".127-0-0-1.sslip.io"}
	anuncio.Clave[0] = 1
	b = &Buscador{Conocido: conoce, Local: true, Registro: func(context.Context) ([]cadena.AnuncioPuerta, error) { return []cadena.AnuncioPuerta{anuncio}, nil }}
	if l, _, err := b.Buscar(context.Background()); err != nil || l[0].URL != u {
		t.Fatal(l, err)
	}
	b = &Buscador{Conocido: conoce, Registro: b.Registro}
	if l, _, err := b.Buscar(context.Background()); err == nil || len(l) > 0 || !strings.Contains(err.Error(), "dirección interna: no se visita") {
		t.Fatal("ha visitado una dirección interna", l, err)
	}
}

func TestDireccionAnunciada(t *testing.T) {
	mesa, puerta := [32]byte{1}, [32]byte{31: 7}
	for _, c := range []struct {
		clave [32]byte
		dice  string
		va    string
	}{
		{mesa, "p8080.1-2-3-4.sslip.io", "http://1.2.3.4:8080"},
		{mesa, "mesa.ejemplo.org", "https://mesa.ejemplo.org"},
		{puerta, "p8080.1-2-3-4.sslip.io", ""},
		{[32]byte{}, "mesa.ejemplo.org", ""},
	} {
		if v := DireccionAnunciada(cadena.AnuncioPuerta{Clave: c.clave, Dominio: c.dice}); v != c.va {
			t.Errorf("%s: %q", c.dice, v)
		}
	}
}

// --- El código que viaja dentro ---

func TestCodigoEnSuSitio(t *testing.T) {
	d := t.TempDir()
	c, err := ponerCodigo(d)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c, HuellaCodigo()[:16]) || !existeFichero(filepath.Join(c, "enjambre", "equipo.py")) || !existeFichero(filepath.Join(c, "..", "pruebas", "contable2.py")) {
		t.Fatal(c)
	}
	// Si alguien lo toca, añade algo o quita algo, se vuelve a poner entero.
	for _, f := range []func(){
		func() { _ = os.WriteFile(filepath.Join(c, "enjambre", "equipo.py"), []byte("malo"), 0o600) },
		func() { _ = os.WriteFile(filepath.Join(c, "json.py"), []byte("malo"), 0o600) },
		func() { _ = os.Remove(filepath.Join(c, "comun", "red.py")) },
	} {
		f()
		if igualQueDentro(filepath.Dir(c)) {
			t.Fatal("no nota que ha cambiado")
		}
		if c2, err := ponerCodigo(d); err != nil || c2 != c || !igualQueDentro(filepath.Dir(c)) || existeFichero(filepath.Join(c, "json.py")) {
			t.Fatal("no lo ha arreglado", err)
		}
	}
}

var (
	reImport = regexp.MustCompile(`(?m)^[ \t]*import[ \t]+([^\n#]+)`)
	reFrom   = regexp.MustCompile(`(?m)^[ \t]*from[ \t]+(\.*)([\w.]*)[ \t]+import[ \t]+(\([^)]*\)|[^\n#]+)`)
)

// Todo lo nuestro que se puede llegar a abrir desde lo que lanza el programa va dentro. Se siguen los «import», también los de dentro de las
// funciones: si alguien añade un módulo, esto lo dice antes que el ordenador de nadie.
func TestNoFaltaNingunModulo(t *testing.T) {
	const raiz = "../../mejora"
	modulo := func(n string) string {
		for _, f := range []string{strings.ReplaceAll(n, ".", "/") + ".py", strings.ReplaceAll(n, ".", "/") + "/__init__.py"} {
			if existeFichero(filepath.Join(raiz, f)) {
				return f
			}
		}
		return ""
	}
	nombre := regexp.MustCompile(`^[\w.]+`)
	vistos, por := map[string]bool{}, []string{"enjambre.equipo", "enjambre.equipo_cuenta", "enjambre.mesa", "enjambre.relevo", "enjambre.cadena", "enjambre.encontrar", "enjambre.aprender_pc",
		"abierto.decidir_grande", "banco.gimnasio", "premios.__main__", "premios.reparto"}
	for ; len(por) > 0; por = por[1:] {
		f := modulo(por[0])
		if f == "" || vistos[f] {
			continue
		}
		vistos[f] = true
		b, err := os.ReadFile(filepath.Join(raiz, f))
		if err != nil {
			t.Fatal(err)
		}
		for i := strings.IndexByte(por[0], '.'); i > 0; {
			por = append(por, por[0][:i])
			j := strings.IndexByte(por[0][i+1:], '.')
			if i += j + 1; j < 0 {
				break
			}
		}
		for _, x := range reImport.FindAllStringSubmatch(string(b), -1) {
			for _, y := range strings.Split(x[1], ",") {
				por = append(por, nombre.FindString(strings.TrimSpace(y)))
			}
		}
		for _, x := range reFrom.FindAllStringSubmatch(string(b), -1) {
			de := x[2]
			if n := len(x[1]); n > 0 {
				d := path.Dir(f)
				for range n - 1 {
					d = path.Dir(d)
				}
				de = strings.Trim(strings.ReplaceAll(d, "/", ".")+"."+de, ".")
			}
			por = append(por, de)
			for _, y := range strings.Split(strings.Trim(x[3], "()"), ",") {
				por = append(por, de+"."+nombre.FindString(strings.TrimSpace(y)))
			}
		}
	}
	if len(vistos) < 60 {
		t.Fatalf("solo encuentro %d módulos: la prueba no está mirando bien", len(vistos))
	}
	dentro := codigoDentro()
	for f := range vistos {
		if dentro["mejora/"+f] == nil {
			t.Errorf("falta %s en mejora/embed.go", f)
		}
	}
}

func TestNoVaNadaQueSobre(t *testing.T) {
	total := 0
	for n, b := range codigoDentro() {
		total += len(b)
		if n == "mejora/banco/instantaneas/frases.jsonl" { // de ahí salen las preguntas en español que lleva el examen de cada semana
			continue
		}
		if strings.Contains(n, "/pruebas/") || strings.HasSuffix(n, ".jsonl") || len(b) > 200<<10 {
			t.Errorf("%s (%d KB) no hace falta para enseñar", n, len(b)>>10)
		}
	}
	if total > 3<<20 {
		t.Errorf("son %d KB", total>>10)
	}
}

// --- La lista de paquetes ---

func TestPaquetesDeLasDosListas(t *testing.T) {
	por := map[string]paqueteDe{}
	for _, p := range todosLosPaquetes() {
		if p.Bytes <= 0 || len(p.Sha256) != 64 || !strings.HasPrefix(p.URL, "https://files.pythonhosted.org/") || !strings.HasSuffix(p.URL, "/"+p.Nombre) || por[p.Proyecto].Nombre != "" || !p.Pleno {
			t.Errorf("%+v", p)
		}
		por[p.Proyecto] = p
	}
	mira := func(n, v string, shas string) {
		if p := por[n]; p.Version != v || !strings.Contains(shas, p.Sha256) {
			t.Errorf("%s==%s está en la lista del taller y aquí es %s==%s: hay que pasar herramientas/paquetes_python.py", n, v, p.Proyecto, p.Version)
		}
	}
	var q struct {
		Paquetes [][]string `json:"paquetes"`
	}
	b, err := os.ReadFile("../../mejora/abierto/requisitos-qwen4.json")
	if err != nil || json.Unmarshal(b, &q) != nil || len(q.Paquetes) < 90 {
		t.Fatal(err, len(q.Paquetes))
	}
	for _, p := range q.Paquetes {
		mira(p[0], p[1], p[2])
	}
	if b, err = os.ReadFile("../../mejora/enjambre/requisitos-pc.txt"); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, x := range regexp.MustCompile(`(?m)^([a-z0-9-]+)==(\S+)(.*(?:\\\n.*)*)`).FindAllStringSubmatch(string(b), -1) {
		mira(x[1], x[2], x[3])
		n++
	}
	if n < 10 {
		t.Errorf("solo leo %d de requisitos-pc.txt", n)
	}
	for _, x := range ficha().Paquetes.Listas {
		if b, err := os.ReadFile(filepath.Join("../../mejora", x.Fichero)); err != nil || sobre.ID(b) != x.Sha256 {
			t.Errorf("%s no es el que dice entorno_pc.json: %v", x.Fichero, err)
		}
	}
	if len(ficha().Motor.Juegos) < 2 || ficha().Motor.Juegos[0][0].Fuentes[0] == "" || ficha().Hace.Controlador != 580 {
		t.Errorf("la ficha no se lee bien: %+v", ficha())
	}
}

// --- El proceso ---

// guion escribe un programa de Python que hace de equipo. Sin Python en el ordenador, la prueba se salta.
func guion(t *testing.T, codigo string) (python, carpeta string) {
	if runtime.GOOS != "linux" {
		t.Skip("fuera de Linux no se lanza el proceso que enseña: lo que se dice entonces lo mira proceso_otros_test.go")
	}
	python = "/usr/bin/python3"
	if !existeFichero(python) {
		if python = "/usr/local/bin/python3"; !existeFichero(python) {
			t.Skip("no hay Python en este ordenador")
		}
	}
	d := t.TempDir()
	if err := os.MkdirAll(filepath.Join(d, "enjambre"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(d, "enjambre", "__init__.py"), nil, 0o644)
	pre := `import json, os, signal, socket, subprocess, sys, time
firma, estado = socket.socket(fileno=3), socket.socket(fileno=4)
lee = firma.makefile("r")
def di(**k): estado.sendall((json.dumps(k) + "\n").encode())
def pide(t, i=1):
    firma.sendall((json.dumps({"id": i, "texto": t}) + "\n").encode())
    return json.loads(lee.readline())
CARRERA = "` + strings.Repeat("a", 64) + `"
`
	if err := os.WriteFile(filepath.Join(d, "enjambre", "equipo.py"), []byte(pre+codigo), 0o644); err != nil {
		t.Fatal(err)
	}
	return python, d
}

func ensenador(t *testing.T, codigo string) (*Ensenador, string) {
	t.Helper()
	python, d := guion(t, codigo)
	u := mesaDePega{nombre: "a", manifiesto: conocido, formato: "q4", abierta: true}.abrir(t)
	datos := t.TempDir()
	x, err := Nuevo(Config{Datos: datos, Firmante: deMentira{}, Una: true, Prueba: &Prueba{Python: python, Codigo: d},
		Buscador: &Buscador{Fijas: []string{u}, Local: true, Conocido: func(string) (tipos.Manifiesto, bool) { return tipos.Manifiesto{}, true }}})
	if err != nil {
		t.Fatal(err)
	}
	return x, datos
}

// Si el programa se cerró de golpe mientras comprobaba un paso discutido, la copia de la carrera se quedaba en el disco, y no la borraba nadie. Lo demás de esa carpeta se aprovecha.
func TestAlVolverNoQuedanCopiasDeUnaCarrera(t *testing.T) {
	x, datos := ensenador(t, `di(t="fase", fase="escribiendo", detalle="paso 1")`)
	trabajo := filepath.Join(datos, "ensenar", "trabajo")
	for _, f := range []string{"perito-1234-abc/apuntes.jsonl", "perito-vieja/aportes/a.sobre", "base/base.json"} {
		if err := errors.Join(os.MkdirAll(filepath.Dir(filepath.Join(trabajo, f)), 0o700), os.WriteFile(filepath.Join(trabajo, f), nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if err := x.Correr(t.Context()); err != nil {
		t.Fatal(err)
	}
	if l, _ := filepath.Glob(filepath.Join(trabajo, "perito-*")); len(l) > 0 {
		t.Errorf("siguen ahí: %v", l)
	}
	if !existeFichero(filepath.Join(trabajo, "base", "base.json")) {
		t.Error("ha borrado también lo que se aprovecha")
	}
}

func TestUnaCarreraEntera(t *testing.T) {
	x, datos := ensenador(t, `
assert json.loads(lee.readline()) == {"cuenta": "0xabcdef0000000000000000000000000000000001"}
assert pide("rv1/enjambre/x")["firma"] == "firma de rv1/enjambre/x" and "no" in pide("otra cosa")
assert "RED_CONTRASENA" not in os.environ
print("argumentos", sys.argv[1:])
di(t="fase", fase="escribiendo", detalle="paso 1")
di(t="cuenta", carrera=CARRERA, paso=1, aportes=2, dentro=1, repasos=3, fichas=100, huella="ff")
di(t="fase", fase="cualquiera", detalle="")
`)
	t.Setenv("RED_CONTRASENA", "secreta")
	var fases []string
	x.Oir(func(e Estado) {
		if len(fases) == 0 || fases[len(fases)-1] != e.Fase {
			fases = append(fases, e.Fase)
		}
	})
	if err := x.Correr(context.Background()); err != nil {
		t.Fatal(err)
	}
	e := x.Estado()
	if e.Fase != Parado || e.Error != "" || e.Total != (Suma{Carreras: 1, Dentro: 1, Repasos: 3, Fichas: 100}) {
		t.Fatalf("%+v", e)
	}
	if s := strings.Join(fases, " "); s != "mirando buscando preparando escribiendo buscando parado" {
		t.Error(s)
	}
	reg, _ := os.ReadFile(filepath.Join(datos, "ensenar", "registro.txt"))
	if !strings.Contains(string(reg), "--firma-por") || strings.Contains(string(reg), "firma de") {
		t.Errorf("%s", reg)
	}
	// Lo hecho se recuerda al volver a abrir, sin sumarlo dos veces.
	y, err := Nuevo(x.cfg)
	if err != nil || y.Estado().Total.Repasos != 3 {
		t.Errorf("%+v %v", y.Estado(), err)
	}
}

// hijos dice cuántos procesos vivos hay con esa marca en su orden.
func hijos(marca string) (n int) {
	l, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, f := range l {
		if b, err := os.ReadFile(f); err == nil && strings.Contains(string(b), marca) {
			n++
		}
	}
	return n
}

func TestPararNoDejaNadaVivo(t *testing.T) {
	antes := plazoParar
	plazoParar = 700 * time.Millisecond
	defer func() { plazoParar = antes }()
	for _, c := range []struct {
		nombre, codigo string
		rapido         bool
	}{
		{"hace caso", `signal.signal(signal.SIGTERM, lambda *_: (di(t="fase", fase="entregando", detalle=""), sys.exit(0)))`, true},
		{"no hace caso", `signal.signal(signal.SIGTERM, signal.SIG_IGN)`, false},
	} {
		marca := fmt.Sprintf("marca-%d-%d", os.Getpid(), time.Now().UnixNano())
		// Un hijo en su mismo grupo y otro que pone el suyo, como hace el motor.
		x, _ := ensenador(t, c.codigo+`
for aparte in (False, True):
    subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)", "`+marca+`"], start_new_session=aparte)
di(t="fase", fase="escribiendo", detalle="")
time.sleep(60)
`)
		ctx, parar := context.WithCancel(context.Background())
		fin := make(chan error, 1)
		go func() { fin <- x.Correr(ctx) }()
		for i := 0; x.Estado().Fase != Escribiendo || hijos(marca) < 2; i++ {
			if i > 200 {
				t.Fatalf("%s: no arranca: %+v", c.nombre, x.Estado())
			}
			time.Sleep(25 * time.Millisecond)
		}
		ini := time.Now()
		parar()
		if err := <-fin; !errors.Is(err, context.Canceled) {
			t.Errorf("%s: %v", c.nombre, err)
		}
		if d := time.Since(ini); c.rapido != (d < plazoParar) || d > 5*time.Second {
			t.Errorf("%s: ha tardado %s", c.nombre, d)
		}
		time.Sleep(50 * time.Millisecond)
		if n := hijos(marca); n != 0 {
			t.Errorf("%s: quedan %d procesos", c.nombre, n)
		}
	}
}

func TestCodigosDeSalida(t *testing.T) {
	antes := esperas
	esperas = []time.Duration{10 * time.Millisecond}
	defer func() { esperas = antes }()
	for _, c := range []struct {
		codigo string
		dice   string
	}{
		{`di(t="error", texto="no cabe en la tarjeta", grave=True); sys.exit(4)`, "no cabe en la tarjeta " + otraCosa},
		{`di(t="fuera", motivo="un repaso no cuadra"); sys.exit(5)`, "ha dejado fuera a este ordenador: un repaso no cuadra"},
	} {
		x, _ := ensenador(t, c.codigo)
		var a *Averia
		if err := x.Correr(context.Background()); !errors.As(err, &a) || !a.Fija || !strings.Contains(a.Texto, c.dice) || x.Estado().Fase != ConFallo || x.Estado().Error != a.Texto {
			t.Errorf("%s: %v %+v", c.codigo, err, x.Estado())
		}
	}
	// Con los demás se insiste.
	f := filepath.Join(t.TempDir(), "veces")
	x, _ := ensenador(t, `
n = int(open("`+f+`").read()) if os.path.exists("`+f+`") else 0
open("`+f+`", "w").write(str(n + 1))
sys.exit([3, 1, 0][n])
`)
	if err := x.Correr(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "3" {
		t.Errorf("lo ha lanzado %s veces", b)
	}
}

// Una tarjeta que ya ha enseñado puede enseñar: si le falta memoria porque la usa otro programa, se vuelve a intentar. Si no hay manera, se dice y se para.
func TestSiFallaUnaTarjetaQueYaHaEnsenadoSeInsiste(t *testing.T) {
	antes := esperas
	esperas = []time.Duration{10 * time.Millisecond}
	defer func() { esperas = antes }()
	corre := func(cuando string) (error, string, *Ensenador) {
		f := filepath.Join(t.TempDir(), "veces")
		x, _ := ensenador(t, `
n = int(open("`+f+`").read()) if os.path.exists("`+f+`") else 0
open("`+f+`", "w").write(str(n + 1))
if `+cuando+`: di(t="cuenta", carrera=CARRERA, paso=1, aportes=1, dentro=0, repasos=0, fichas=100, huella="ff")
if n == 3: sys.exit(0)
di(t="error", texto="este ordenador no puede: CUDA out of memory", grave=True)
sys.exit(4)
`)
		err := x.Correr(context.Background())
		b, _ := os.ReadFile(f)
		return err, string(b), x
	}
	if err, veces, _ := corre("n == 0"); err != nil || veces != "4" {
		t.Errorf("ha enseñado una vez y después falla dos: %v, %s veces", err, veces)
	}
	var a *Averia
	if err, veces, _ := corre("False"); !errors.As(err, &a) || !a.Fija || veces != "1" {
		t.Errorf("no ha enseñado nunca: %v, %s veces", err, veces)
	}
	x, _ := ensenador(t, `
di(t="error", texto="CUDA out of memory", grave=True)
sys.exit(4)
`)
	x.hechas = map[string]Suma{strings.Repeat("b", 64): {Carreras: 1, Dentro: 2}} // de otro día
	x.e.Total = x.suma()
	if err := x.Correr(context.Background()); !errors.As(err, &a) || !a.Fija || x.noPudo != maxNoPudo {
		t.Errorf("falla siempre: %v, %d veces", err, x.noPudo)
	}
}

// Al parar, un fallo de quien enseña no se queda puesto: al volver a empezar se empieza limpio.
func TestUnFalloAlPararNoCuenta(t *testing.T) {
	x, _ := ensenador(t, `
def fuera(*_):
    di(t="error", texto="este ordenador no puede: CUDA out of memory", grave=True)
    sys.exit(4)
signal.signal(signal.SIGTERM, fuera)
di(t="fase", fase="escribiendo", detalle="")
time.sleep(60)
`)
	hasta := func(f string) {
		t.Helper()
		for i := 0; x.Estado().Fase != f; i++ {
			if i > 200 {
				t.Fatalf("no llega a %s: %+v", f, x.Estado())
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	ctx, parar := context.WithCancel(context.Background())
	fin := make(chan error, 1)
	go func() { fin <- x.Correr(ctx) }()
	hasta(Escribiendo)
	x.Pausar()
	hasta(Pausado)
	if e := x.Estado(); e.Error != "" {
		t.Error("en pausa dice: ", e.Error)
	}
	x.Seguir()
	hasta(Escribiendo)
	parar()
	if err := <-fin; !errors.Is(err, context.Canceled) || x.Estado().Fase != Parado || x.Estado().Error != "" {
		t.Errorf("al parar: %v %+v", err, x.Estado())
	}
}

func TestPausar(t *testing.T) {
	x, _ := ensenador(t, `
signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
di(t="fase", fase="escribiendo", detalle="")
time.sleep(60)
`)
	ctx, parar := context.WithCancel(context.Background())
	fin := make(chan error, 1)
	go func() { fin <- x.Correr(ctx) }()
	hasta := func(f string) {
		t.Helper()
		for i := 0; x.Estado().Fase != f; i++ {
			if i > 200 {
				t.Fatalf("no llega a %s: %+v", f, x.Estado())
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	hasta(Escribiendo)
	x.Pausar()
	hasta(Pausado)
	x.Pausar() // otra vez no cambia nada
	x.Seguir()
	hasta(Escribiendo)
	// Solo uno por carpeta de datos.
	y, _ := Nuevo(x.cfg)
	if err := y.Correr(context.Background()); !errors.Is(err, ErrYaEnsena) {
		t.Errorf("dos a la vez: %v", err)
	}
	if _, err := Borrar(x.cfg.Datos, false); err == nil {
		t.Error("deja borrar mientras se enseña")
	}
	parar()
	<-fin
	if _, err := Borrar(x.cfg.Datos, false); err != nil || existeFichero(Carpeta(x.cfg.Datos)) {
		t.Errorf("no lo borra: %v", err)
	}
}

func TestFirmaDeVerdad(t *testing.T) {
	k, _ := crypto.GenerateKey()
	s, err := sobre.FirmarTexto(k, "rv1/enjambre/aporte\nabc")
	if err != nil {
		t.Fatal(err)
	}
	if q, err := sobre.QuienFirmoTexto("rv1/enjambre/aporte\nabc", s); err != nil || q != crypto.PubkeyToAddress(k.PublicKey) {
		t.Fatal(q, err)
	}
}

// Quien abre una carrera da las rutas desde donde está; el programa que la abre trabaja en otra carpeta.
func TestRutasEnteras(t *testing.T) {
	d := t.TempDir()
	t.Chdir(d)
	d, _ = filepath.EvalSymlinks(d)
	aqui, _ := os.Getwd()
	entera, _ := filepath.Abs("/b/x.jsonl") // en Windows lleva delante la letra del disco
	r := rutasEnteras([]string{"-m", "enjambre.mesa", "crear", "--config", "c.json", "--banco", "a.jsonl", "/b/x.jsonl", "--minutos", "30", "--anadido=x/y.safetensors", "--nombre", "c.json"})
	q := []string{"-m", "enjambre.mesa", "crear", "--config", filepath.Join(aqui, "c.json"), "--banco", filepath.Join(aqui, "a.jsonl"), entera, "--minutos", "30", "--anadido=" + filepath.Join(aqui, "x/y.safetensors"), "--nombre", "c.json"}
	if !slices.Equal(r, q) {
		t.Fatalf("%q", r)
	}
	if x := ultima("Traceback…\n  File \"x.py\"\n    ^^^^\nFileNotFoundError: no está c.json\n"); x != "FileNotFoundError: no está c.json" {
		t.Fatal(x)
	}
}

// Desde la segunda vez el modelo ya está en el disco, y lo que tarda es repasarlo entero. Decir que se baja, con 22 GB, asusta a cualquiera.
func TestNoDiceQueBajaLoQueYaEsta(t *testing.T) {
	var man tipos.Manifiesto
	man.Modelo.Archivo, man.Modelo.Bytes, man.Modelo.Sha256 = "m.gguf", 1000, strings.Repeat("a", 64)
	for _, c := range []struct {
		hay   int
		fases string
	}{{0, Bajando}, {500, Bajando}, {1000, Comprobando}} {
		d := t.TempDir()
		if err := errors.Join(os.MkdirAll(descarga.CarpetaModelos(d), 0o755), os.WriteFile(filepath.Join(descarga.CarpetaModelos(d), "m.gguf"), make([]byte, c.hay), 0o644)); err != nil {
			t.Fatal(err)
		}
		x := &Ensenador{cambio: make(chan struct{})}
		ctx, fin := context.WithCancel(t.Context())
		fin()
		nuevoPreparador(d, x.avance, x.fase).todo(ctx, man)
		if e := x.Estado(); e.Fase != c.fases {
			t.Errorf("con %d de 1000 dice «%s»", c.hay, Frase(e))
		}
	}
	x := &Ensenador{cambio: make(chan struct{})}
	x.avance(5, 10)
	if e := x.Estado(); e.Fase != Bajando || e.Progreso == nil {
		t.Errorf("%+v", e)
	}
	x.avance(10, 10)
	if e := x.Estado(); e.Fase != Comprobando {
		t.Errorf("ya está todo, y dice «%s»", Frase(e))
	}
}

// Al cambiar de semana las mesas callan un momento, y la carrera nueva sale enseguida: quien enseña no puede quedarse mucho rato sin mirar.
func TestTrasUnFalloMiraCadaMinutoPorLoMenos(t *testing.T) {
	if m := max(slices.Max(esperas), cadaBusqueda); m > time.Minute {
		t.Errorf("espera %s", m)
	}
}
