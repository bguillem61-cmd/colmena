package motor

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"colmena/interno/tipos"
)

// El propio programa de pruebas hace de motor cuando se le llama "llama-server": así se prueban
// caídas, bloqueos y respuestas absurdas sin gastar un modelo de verdad.
func TestMain(m *testing.M) {
	if strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe") == "llama-server" {
		motorDeMentira()
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "padre-de-prueba" {
		padreDePrueba(os.Args[2])
		return
	}
	os.Exit(m.Run())
}

type modoMentira struct {
	Version   string `json:"version"`
	Fallo     string `json:"fallo"`   // texto que escribe antes de morir al arrancar
	Muere     int    `json:"muere"`   // se cae al pedirle la opción número N
	Cuelga    int    `json:"cuelga"`  // deja de contestar en la opción número N (solo la primera vez)
	Rechaza   int    `json:"rechaza"` // código de error en todas
	Basura    bool   `json:"basura"`
	Nulos     bool   `json:"nulos"` // no son números, como una tarjeta gráfica que falla
	Vacio     bool   `json:"vacio"`
	NoTermina bool   `json:"no_termina"` // ignora la orden de terminar
}

func motorDeMentira() {
	var modo modoMentira
	b, _ := os.ReadFile("modo.json")
	_ = json.Unmarshal(b, &modo)
	f, _ := os.OpenFile("arranques.txt", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, os.Getpid())
	f.Close()
	arr, _ := os.ReadFile("arranques.txt")
	vez := strings.Count(string(arr), "\n")
	_ = os.WriteFile("entorno.txt", []byte(strings.Join(os.Environ(), "\n")), 0o644)
	_ = os.WriteFile("argumentos.txt", []byte(strings.Join(os.Args, "\n")), 0o644)
	if modo.Fallo != "" {
		fmt.Fprintln(os.Stderr, modo.Fallo)
		os.Exit(1)
	}
	if modo.Version == "" {
		modo.Version = "b13368-mentira"
	}
	clave := os.Getenv("LLAMA_API_KEY")
	var pasos, ahora atomic.Int32
	mux := http.NewServeMux()
	da := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("/props", func(w http.ResponseWriter, _ *http.Request) {
		da(w, map[string]any{"build_info": modo.Version, "default_generation_settings": map[string]int{"n_ctx": 4096}})
	})
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		da(w, map[string]any{"data": []any{map[string]any{"meta": map[string]int{"n_vocab": 1000}}}})
	})
	// Diccionario: cada byte es la ficha 100+byte. Las fichas 400+… son la palabra "x".
	mux.HandleFunc("/tokenize", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Content string }
		_ = json.NewDecoder(r.Body).Decode(&q)
		t := []int{}
		for i := 0; i < len(q.Content); i++ {
			t = append(t, 100+int(q.Content[i]))
		}
		da(w, map[string]any{"tokens": t})
	})
	mux.HandleFunc("/detokenize", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Tokens []int }
		_ = json.NewDecoder(r.Body).Decode(&q)
		var b []byte
		for _, t := range q.Tokens {
			b = append(b, piezaMentira(t)...)
		}
		da(w, map[string]any{"content": strings.ToValidUTF8(string(b), "\uFFFD")})
	})
	mux.HandleFunc("/completion", func(w http.ResponseWriter, r *http.Request) {
		if ahora.Add(1) > 1 {
			_ = os.WriteFile("dos_a_la_vez.txt", nil, 0o644)
		}
		defer ahora.Add(-1)
		n := int(pasos.Add(1))
		if n == modo.Muere {
			os.Exit(3)
		}
		if n == modo.Cuelga && vez == 1 {
			time.Sleep(time.Hour)
		}
		if modo.Rechaza != 0 {
			w.WriteHeader(modo.Rechaza)
			da(w, map[string]any{"error": map[string]any{"message": "no me gusta"}})
			return
		}
		if modo.Basura {
			fmt.Fprint(w, "<html>no soy JSON")
			return
		}
		if modo.Vacio {
			da(w, map[string]any{})
			return
		}
		var q struct {
			Prompt []int `json:"prompt"`
			N      int   `json:"n_probs"`
			Cache  bool  `json:"cache_prompt"`
		}
		_ = json.NewDecoder(r.Body).Decode(&q)
		if f, err := os.OpenFile("pasos.txt", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, len(q.Prompt), q.Cache)
			f.Close()
		}
		time.Sleep(2 * time.Millisecond)
		u := q.Prompt[len(q.Prompt)-1]
		var top []map[string]any
		for i := 0; i < q.N; i++ {
			id := 100 + (i*17+u*7)%800
			var by []int
			for _, x := range piezaMentira(id) {
				by = append(by, int(x))
			}
			var lp any = -float64((id*7919+u*104729)%10007) / 2500
			if modo.Nulos {
				lp = nil
			}
			top = append(top, map[string]any{"id": id, "logprob": lp, "bytes": by})
		}
		da(w, map[string]any{"completion_probabilities": []any{map[string]any{"top_logprobs": top}}})
	})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go func() {
		_ = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+clave || len(clave) < 32 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			mux.ServeHTTP(w, r)
		}))
	}()
	fmt.Fprintf(os.Stderr, "0.00.1 I srv  server_on_li: listening on http://%s\n", l.Addr())
	// Como el de verdad: termina con la orden o cuando se cierra su entrada.
	e := bufio.NewScanner(os.Stdin)
	for e.Scan() && !strings.Contains(e.Text(), "cmd_router_to_child:exit") {
	}
	if modo.NoTermina {
		time.Sleep(time.Hour)
	}
}

func piezaMentira(t int) []byte {
	if t >= 100 && t < 356 {
		return []byte{byte(t - 100)}
	}
	return []byte("x ")
}

// montar prepara una carpeta con el motor de mentira y un "modelo" cualquiera.
func montar(t testing.TB, modo modoMentira) CfgLlama {
	t.Helper()
	d := filepath.Join(t.TempDir(), "carpeta con espacios y ñ")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	yo, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Link(yo, filepath.Join(d, ejecutable())); err != nil {
		b, err := os.ReadFile(yo)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, ejecutable()), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.Marshal(modo)
	if err := os.WriteFile(filepath.Join(d, "modo.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	mo := filepath.Join(d, "modelo.gguf")
	if err := os.WriteFile(mo, []byte("modelo de mentira"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte("modelo de mentira"))
	var man tipos.Manifiesto
	man.Modelo.Archivo, man.Modelo.Sha256, man.Modelo.Bytes = "modelo.gguf", hex.EncodeToString(h[:]), 17
	man.Plantilla = tipos.Plantilla{Inicio: []int32{2}, AbreTurno: []int32{5}, CierraTurno: []int32{6}, Sistema: "system\n", Usuario: "user\n", Asistente: "model\n", Entre: "\n"}
	man.Fin, man.Prohibidas = []int32{1}, []int32{0, 3}
	man.Muestreo = tipos.Muestreo{TMil: 1000, MinPMil: 100, K: 64}
	man.Umbrales = tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	return CfgLlama{Manifiesto: man, Carpeta: d, Modelo: mo, Hilos: 1}
}

func abrirMentira(t testing.TB, modo modoMentira) *Llama {
	t.Helper()
	m, err := AbrirLlamaCtx(context.Background(), montar(t, modo))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Cerrar() })
	return m
}

func peticion(n int, sem int64) Peticion {
	return Peticion{Entrada: []int32{2, 105, 200, 201}, MaxFichas: n, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: sem}}
}

func TestMotorEscribeYRepasa(t *testing.T) {
	m := abrirMentira(t, modoMentira{})
	var b strings.Builder
	r, err := m.Generar(context.Background(), peticion(60, 9), func(_ int32, s string) {
		if !utf8.ValidString(s) {
			t.Errorf("media letra %q", s)
		}
		b.WriteString(s)
	})
	if err != nil || len(r.Fichas) != 60 || r.Fin != "largo" {
		t.Fatal(r, err)
	}
	v, err := m.Revisar(context.Background(), peticion(60, 9), r)
	if err != nil || v.SumaM != 0 || Veredicto(v, 1000, m.cfg.Manifiesto.Umbrales) != "bien" {
		t.Fatal(v, err)
	}
	v, err = m.Revisar(context.Background(), peticion(60, 10), r)
	if err != nil || Veredicto(v, 1000, m.cfg.Manifiesto.Umbrales) != "mal" {
		t.Fatal(v, err)
	}
	if i := m.Info(); i.Motor != VersionMotor || i.Falso || i.MaxCtx != 4096 || i.Clase != claseProcesador() {
		t.Fatalf("%+v", i)
	}
}

func TestMotorSeCaeYSigueIgual(t *testing.T) {
	bueno := abrirMentira(t, modoMentira{})
	esperado, err := bueno.Generar(context.Background(), peticion(25, 5), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := abrirMentira(t, modoMentira{Muere: 11})
	r, err := m.Generar(context.Background(), peticion(25, 5), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Fichas, esperado.Fichas) {
		t.Fatal("tras una caída la respuesta debe ser la misma")
	}
	if m.Reinicios() != 2 {
		t.Fatal("reinicios:", m.Reinicios())
	}
}

func TestDemasiadasCaidas(t *testing.T) {
	m := abrirMentira(t, modoMentira{Muere: 2})
	ini := time.Now()
	_, err := m.Generar(context.Background(), peticion(25, 5), nil)
	if err == nil || !strings.Contains(err.Error(), "se ha cerrado solo 3 veces") {
		t.Fatal(err)
	}
	if time.Since(ini) > 20*time.Second {
		t.Fatal("tardó demasiado en rendirse")
	}
	// Mientras dure el plazo, no se vuelve a intentar.
	n := arranques(t, m)
	if _, err = m.Generar(context.Background(), peticion(3, 5), nil); err == nil || arranques(t, m) != n {
		t.Fatal("debía negarse sin arrancar otra vez", err)
	}
	// Pasado el plazo, se le da otra oportunidad.
	m.mu.Lock()
	for i := range m.caidas {
		m.caidas[i] = m.caidas[i].Add(-plazoCaidas)
	}
	m.mu.Unlock()
	if _, err = m.Generar(context.Background(), peticion(1, 5), nil); err != nil {
		t.Fatal(err)
	}
}

func arranques(t testing.TB, m *Llama) int {
	b, err := os.ReadFile(filepath.Join(m.carpeta, "arranques.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

func TestMotorColgado(t *testing.T) {
	antes := plazoPaso
	plazoPaso = func(int) time.Duration { return 700 * time.Millisecond }
	defer func() { plazoPaso = antes }()
	m := abrirMentira(t, modoMentira{Cuelga: 4})
	r, err := m.Generar(context.Background(), peticion(12, 5), nil)
	if err != nil || len(r.Fichas) != 12 || m.Reinicios() != 1 {
		t.Fatal(r, err, m.Reinicios())
	}
}

func TestCancelar(t *testing.T) {
	m := abrirMentira(t, modoMentira{})
	ctx, parar := context.WithCancel(context.Background())
	n := 0
	var pedida time.Time
	r, err := m.Generar(ctx, peticion(1000, 5), func(int32, string) {
		if n++; n == 10 {
			pedida = time.Now()
			parar()
		}
	})
	if !errors.Is(err, context.Canceled) || r.Fin != "cancelado" || len(r.Fichas) != 10 {
		t.Fatal(len(r.Fichas), r.Fin, err)
	}
	if time.Since(pedida) > time.Second {
		t.Fatal("tarda en parar", time.Since(pedida))
	}
	if _, err := m.Generar(context.Background(), peticion(5, 5), nil); err != nil || m.Reinicios() != 0 {
		t.Fatal("cancelar no debe estropear el motor", err, m.Reinicios())
	}
	if _, err := m.Generar(ctx, peticion(5, 5), nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestUnTrabajoALaVez(t *testing.T) {
	m := abrirMentira(t, modoMentira{})
	esperado := map[int64][]int32{}
	for s := int64(0); s < 6; s++ {
		r, err := m.Generar(context.Background(), peticion(30, s), nil)
		if err != nil {
			t.Fatal(err)
		}
		esperado[s] = r.Fichas
	}
	var g sync.WaitGroup
	for s := int64(0); s < 6; s++ {
		g.Go(func() {
			r, err := m.Generar(context.Background(), peticion(30, s), nil)
			if err != nil || !slices.Equal(r.Fichas, esperado[s]) {
				t.Error("respuesta mezclada", s, err)
			}
		})
		g.Go(func() { // convertir texto no espera turno
			if f, err := m.Fichas(context.Background(), "hola"); err != nil || len(f) != 4 {
				t.Error(f, err)
			}
		})
	}
	g.Wait()
	if existe(filepath.Join(m.carpeta, "dos_a_la_vez.txt")) {
		t.Fatal("hubo dos trabajos a la vez en el motor")
	}
	// Quien espera turno también puede irse.
	ctx, parar := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer parar()
	m.turno <- struct{}{}
	defer func() { <-m.turno }()
	if _, err := m.Generar(ctx, peticion(3, 1), nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestFallosAlArrancar(t *testing.T) {
	casos := map[string]modoMentira{
		"libssl.so.3":            {Fallo: "./llama-server: error while loading shared libraries: libssl.so.3: cannot open shared object file: No such file or directory"},
		"Ubuntu 22.04":           {Fallo: "./llama-server: /lib/x86_64-linux-gnu/libc.so.6: version `GLIBC_2.34' not found (required by ./llama-server)"},
		"no hay memoria":         {Fallo: "0.01 E ggml_aligned_malloc: insufficient memory\nfailed to allocate CPU buffer of size 123"},
		"fichero del modelo":     {Fallo: "0.01 E llama_model_load: error loading model: tensor 'x' data is not within the file bounds"},
		"hace falta la b13368":   {Version: "b9999-otro"},
		"cerrado al arrancar (e": {Fallo: "algo raro"},
	}
	for busca, modo := range casos {
		cfg := montar(t, modo)
		m, err := AbrirLlama(cfg)
		if err == nil {
			m.Cerrar()
			t.Errorf("%q: debía fallar", busca)
			continue
		}
		if m != nil && !esNulo(m) {
			t.Errorf("%q: devolvió un motor a la vez que un error", busca)
		}
		if !strings.Contains(err.Error(), busca) {
			t.Errorf("%q no está en: %v", busca, err)
		}
		t.Log(err)
	}
}

// El antivirus se lleva el motor mientras funciona, o el sistema no deja abrirlo.
func TestMotorDesaparece(t *testing.T) {
	m := abrirMentira(t, modoMentira{})
	if err := os.Remove(filepath.Join(m.carpeta, ejecutable())); err != nil {
		t.Skip("este sistema no deja borrar un programa en marcha")
	}
	if _, err := m.Generar(context.Background(), peticion(3, 1), nil); err != nil {
		t.Fatal("mientras siga en marcha, funciona:", err)
	}
	m.proc.tirar(errors.New("prueba"))
	if _, err := m.Generar(context.Background(), peticion(3, 1), nil); err == nil || !strings.Contains(err.Error(), "antivirus") {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" {
		cfg := montar(t, modoMentira{})
		if err := os.WriteFile(filepath.Join(cfg.Carpeta, "x"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(cfg.Carpeta, ejecutable()))
		if err := os.WriteFile(filepath.Join(cfg.Carpeta, ejecutable()), []byte("no soy un programa"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := AbrirLlama(cfg); err == nil || !strings.Contains(err.Error(), "no deja abrir") {
			t.Fatal(err)
		}
	}
}

func esNulo(m Motor) bool { l, ok := m.(*Llama); return ok && l == nil }

func TestRespuestasAbsurdas(t *testing.T) {
	casos := map[string]modoMentira{"no me gusta": {Rechaza: 400}, "Última vez: el motor de IA ha rechazado la petición (500)": {Rechaza: 500},
		"no se entiende": {Basura: true}, "no ha dado las opciones": {Vacio: true}, "números imposibles": {Nulos: true}}
	for busca, modo := range casos {
		m := abrirMentira(t, modo)
		r, err := m.Generar(context.Background(), peticion(3, 5), nil)
		if err == nil || !strings.Contains(err.Error(), busca) || len(r.Fichas) != 0 {
			t.Errorf("%+v: %v %v", modo, r, err)
		}
		t.Log(err)
	}
}

func TestFicherosQueNoSon(t *testing.T) {
	cfg := montar(t, modoMentira{})
	if err := os.WriteFile(cfg.Modelo, []byte("modelo cambiado!!"), 0o644); err != nil { // mismo tamaño
		t.Fatal(err)
	}
	if _, err := AbrirLlama(cfg); err == nil || !strings.Contains(err.Error(), "no es el acordado") {
		t.Fatal(err)
	}
	cfg = montar(t, modoMentira{})
	cfg.Modelo += "x"
	if _, err := AbrirLlama(cfg); err == nil || !strings.Contains(err.Error(), "no está el fichero") {
		t.Fatal(err)
	}
	cfg = montar(t, modoMentira{})
	cfg.Carpeta = t.TempDir()
	if _, err := AbrirLlama(cfg); err == nil || !strings.Contains(err.Error(), "antivirus") {
		t.Fatal(err)
	}
	cfg = montar(t, modoMentira{})
	cfg.Modelo, cfg.Datos, cfg.Manifiesto.Modelo.Archivo = "", t.TempDir(), "../../etc/passwd"
	if _, err := AbrirLlama(cfg); err == nil || !strings.Contains(err.Error(), "no permitido") {
		t.Fatal(err)
	}
	cfg = montar(t, modoMentira{})
	cfg.Manifiesto.Motor = "b99999"
	if _, err := AbrirLlama(cfg); err == nil || !strings.Contains(err.Error(), "actualizar") {
		t.Fatal(err)
	}
}

func TestParche(t *testing.T) {
	cfg := montar(t, modoMentira{})
	p := filepath.Join(cfg.Carpeta, "mejora, \"rara\".gguf")
	if runtime.GOOS == "windows" {
		p = filepath.Join(cfg.Carpeta, "mejora, rara.gguf")
	}
	if err := os.WriteFile(p, []byte("mejora"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte("mejora"))
	cfg.Manifiesto.Parche = &tipos.Parche{Tipo: "lora", Archivo: "mejora.gguf", Bytes: 6, Sha256: hex.EncodeToString(h[:]), Escala: "0.5"}
	cfg.Parche = p
	m, err := AbrirLlamaCtx(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Cerrar()
	b, _ := os.ReadFile(filepath.Join(cfg.Carpeta, "argumentos.txt"))
	a := strings.Split(string(b), "\n")
	i := slices.Index(a, "--lora-scaled")
	if i < 0 || !strings.HasSuffix(a[i+1], `:0.5"`) || !strings.HasPrefix(a[i+1], `"`) {
		t.Fatal(a)
	}
	if m.Info().Parche != hex.EncodeToString(h[:]) {
		t.Fatal("Info no dice qué mejora se usa")
	}
	for _, mal := range []func(*tipos.Parche){
		func(p *tipos.Parche) { p.Sha256 = strings.Repeat("0", 64) },
		func(p *tipos.Parche) { p.Tipo = "otro" },
		func(p *tipos.Parche) { p.Escala = "1,/etc/passwd:2" },
		func(p *tipos.Parche) { p.Escala = "NaN" },
	} {
		c := cfg
		q := *cfg.Manifiesto.Parche
		mal(&q)
		c.Manifiesto.Parche = &q
		if x, err := AbrirLlama(c); err == nil {
			x.Cerrar()
			t.Errorf("mejora no válida admitida: %+v", q)
		}
	}
}

func TestRutaParaLista(t *testing.T) {
	if r, err := rutaParaLista("/a/b", "/a/c/x.gguf"); err != nil || r != "/a/c/x.gguf" {
		t.Fatal(r, err)
	}
	if runtime.GOOS != "windows" {
		if _, err := rutaParaLista("/a/b", "/a/c/x:1.gguf"); err == nil {
			t.Fatal("una ruta con dos puntos confundiría al motor")
		}
	}
}

func TestEntornoLimpioYClaveOculta(t *testing.T) {
	for _, v := range []string{"LLAMA_ARG_CTX_SIZE", "GGML_BACKEND_PATH", "LD_PRELOAD_FALSO", "HTTPS_PROXY_FALSO", "LLAMA_ARG_API_KEY_FILE"} {
		t.Setenv(v, "malo")
	}
	m := abrirMentira(t, modoMentira{})
	b, err := os.ReadFile(filepath.Join(m.carpeta, "entorno.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "malo") {
		t.Fatal("se cuela el entorno del usuario:\n", string(b))
	}
	a, _ := os.ReadFile(filepath.Join(m.carpeta, "argumentos.txt"))
	if strings.Contains(string(a), m.proc.clave) || len(m.proc.clave) != 64 {
		t.Fatal("la clave no puede ir en los argumentos: cualquiera los ve")
	}
	r, err := http.Get(m.proc.base + "/props")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusUnauthorized {
		t.Fatal("sin clave no se debe entrar")
	}
}

func pidVivo(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	i := strings.LastIndex(string(b), ")")
	return i > 0 && !strings.HasPrefix(string(b)[i+1:], " Z")
}

func TestCerrar(t *testing.T) {
	for _, modo := range []modoMentira{{}, {NoTermina: true}} {
		m := abrirMentira(t, modo)
		p := m.proc
		ini := time.Now()
		if err := m.Cerrar(); err != nil {
			t.Fatal(err)
		}
		if p.vivo() || time.Since(ini) > 6*time.Second {
			t.Fatal("el motor sigue en marcha tras cerrar", modo, time.Since(ini))
		}
		if _, err := m.Generar(context.Background(), peticion(3, 5), nil); !errors.Is(err, ErrCerrado) {
			t.Fatal(err)
		}
		if err := m.Cerrar(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCerrarMientrasEscribe(t *testing.T) {
	m := abrirMentira(t, modoMentira{})
	n := 0
	fin := make(chan error, 1)
	seis := make(chan struct{})
	go func() {
		_, err := m.Generar(context.Background(), peticion(2000, 5), func(int32, string) {
			if n++; n == 6 {
				close(seis)
			}
		})
		fin <- err
	}()
	<-seis
	m.Cerrar()
	select {
	case err := <-fin:
		if !errors.Is(err, ErrCerrado) {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Generar no se entera de que el motor se ha cerrado")
	}
}

func padreDePrueba(carpeta string) {
	b, _ := os.ReadFile(filepath.Join(carpeta, "cfg.json"))
	var cfg CfgLlama
	var c struct {
		Man             tipos.Manifiesto
		Carpeta, Modelo string
	}
	if err := json.Unmarshal(b, &c); err != nil {
		panic(err)
	}
	cfg.Manifiesto, cfg.Carpeta, cfg.Modelo, cfg.Hilos = c.Man, c.Carpeta, c.Modelo, 1
	if _, err := AbrirLlama(cfg); err != nil {
		fmt.Println("ERROR", err)
		os.Exit(1)
	}
	fmt.Println("LISTO")
	time.Sleep(time.Hour)
}

// Si nuestro programa muere de golpe, el motor no puede quedarse gastando luz.
func TestSiMuereElPadreMuereElMotor(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("mira /proc")
	}
	cfg := montar(t, modoMentira{})
	b, _ := json.Marshal(map[string]any{"Man": cfg.Manifiesto, "Carpeta": cfg.Carpeta, "Modelo": cfg.Modelo})
	if err := os.WriteFile(filepath.Join(cfg.Carpeta, "cfg.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	yo, _ := os.Executable()
	c := exec.Command(yo, "padre-de-prueba", cfg.Carpeta)
	s, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	x := make([]byte, 200)
	n, _ := s.Read(x)
	if !strings.HasPrefix(string(x[:n]), "LISTO") {
		t.Fatal(string(x[:n]))
	}
	a, _ := os.ReadFile(filepath.Join(cfg.Carpeta, "arranques.txt"))
	pid, err := strconv.Atoi(strings.TrimSpace(string(a)))
	if err != nil || !pidVivo(pid) {
		t.Fatal("el motor no está en marcha", pid, err)
	}
	_ = c.Process.Kill()
	_ = c.Wait()
	for i := 0; pidVivo(pid); i++ {
		if i > 50 {
			t.Fatal("el motor sobrevive a su padre")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// pasos dice lo que se ha pedido al motor de mentira: «fichas de entrada, aprovecha lo que recuerda».
func pasos(t testing.TB, m *Llama) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.carpeta, "pasos.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// charla contesta una conversación y dice si el motor aprovechó lo que recordaba y qué contestó.
func charla(t testing.TB, m *Llama, ms ...Mensaje) (bool, string) {
	t.Helper()
	ctx := context.Background()
	e, err := Entrada(ctx, m, m.cfg.Manifiesto, ms)
	if err != nil {
		t.Fatal(err)
	}
	antes := 0
	if existe(filepath.Join(m.carpeta, "pasos.txt")) {
		antes = len(pasos(t, m))
	}
	r, err := m.Generar(ctx, Peticion{Entrada: e, MaxFichas: 12, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: int64(len(e)), Marca: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := m.Texto(ctx, r.Fichas)
	if err != nil {
		t.Fatal(err)
	}
	switch p := pasos(t, m)[antes]; p {
	case fmt.Sprint(len(e), " true"):
		return true, s
	case fmt.Sprint(len(e), " false"):
	default:
		t.Fatalf("la primera petición es %q y la entrada tiene %d fichas", p, len(e))
	}
	return false, s
}

// Lo que tarda la primera palabra no puede decir a nadie cómo empezaba la conversación de otra persona. Solo
// se aprovecha lo leído si vuelve la conversación entera: es quien la tuvo, que sigue.
func TestRecuerdoSoloDeLaMismaPersona(t *testing.T) {
	m := abrirMentira(t, modoMentira{})
	ana := Mensaje{"usuario", "Me llamo Ana y estoy enferma. ¿Qué hago?"}
	otra := Mensaje{"usuario", "Me llamo Ana y estoy enferma. ¿Qué hago? Dímelo."}
	reusa, dijo := charla(t, m, ana)
	if reusa {
		t.Fatal("no había nada que recordar")
	}
	if si, _ := charla(t, m, otra); si {
		t.Fatal("otra persona que empieza igual nota que ya se había preguntado")
	}
	charla(t, m, ana)
	if si, _ := charla(t, m, ana); si {
		t.Fatal("quien adivina la pregunta entera nota que ya se había hecho")
	}
	if si, _ := charla(t, m, ana, Mensaje{"asistente", dijo + "."}, Mensaje{"usuario", "¿Y luego?"}); !si {
		t.Fatal("la misma persona sigue y el motor lee otra vez toda la conversación")
	}
	_, dijo = charla(t, m, ana)
	if si, _ := charla(t, m, ana, Mensaje{"asistente", "Invento lo que " + dijo}, Mensaje{"usuario", "¿Y luego?"}); si {
		t.Fatal("con otra respuesta no es la misma conversación")
	}
	// Un trabajo de por medio borra el recuerdo.
	_, dijo = charla(t, m, ana)
	if _, err := m.Generar(context.Background(), peticion(3, 1), nil); err != nil || len(m.charla) != 0 {
		t.Fatal(err, m.charla)
	}
	if si, _ := charla(t, m, ana, Mensaje{"asistente", dijo}, Mensaje{"usuario", "¿Y luego?"}); si {
		t.Fatal("la conversación ya no estaba en la memoria del motor")
	}
}

// Una conversación contestada se borra al poco rato, también de la memoria del motor, aunque nadie más pregunte.
func TestOlvidaLaConversacion(t *testing.T) {
	antes := guardaCharla
	defer func() { guardaCharla = antes }()
	recuerda := func(m *Llama) int {
		m.turno <- struct{}{}
		defer func() { <-m.turno }()
		return len(m.charla)
	}
	for _, sin := range []bool{false, true} { // sin: nada más contestar
		guardaCharla = 300 * time.Millisecond
		if sin {
			guardaCharla = time.Hour
		}
		cfg := montar(t, modoMentira{})
		cfg.SinRecuerdo = sin
		m, err := AbrirLlamaCtx(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { m.Cerrar() })
		q := Mensaje{"usuario", "Una cosa muy mía"}
		_, dijo := charla(t, m, q)
		if !sin && recuerda(m) == 0 {
			t.Fatal("se borra antes de tiempo")
		}
		for i := 0; ; i++ {
			if p := pasos(t, m); p[len(p)-1] == "1 false" && recuerda(m) == 0 {
				break
			}
			if i > 100 {
				t.Fatalf("sin=%v: la conversación sigue en la memoria: %d fichas, últimos pasos %v", sin, recuerda(m), pasos(t, m)[10:])
			}
			time.Sleep(20 * time.Millisecond)
		}
		if si, _ := charla(t, m, q, Mensaje{"asistente", dijo}, Mensaje{"usuario", "¿Y luego?"}); si {
			t.Fatal("aprovecha una conversación que ya había borrado")
		}
	}
}

func TestCompletos(t *testing.T) {
	casos := map[string]int{"": 0, "hola": 4, "ñ": 2, "a\xc3": 1, "\xc3": 0, "🌞": 4, "x\xf0\x9f\x8c": 1, "x\xf0\x9f": 1, "x\xf0": 1,
		"\x9e": 1, "a\xff": 2, "\xe2\x82": 0, "€\xe2\x82": 3, "\x80\x80\x80\x80\x80": 5, "\xc0\x80": 2}
	for s, n := range casos {
		if completos([]byte(s)) != n {
			t.Errorf("%q: %d en vez de %d", s, completos([]byte(s)), n)
		}
	}
}

func TestImposibles(t *testing.T) {
	fin := map[int32]bool{1: true}
	uno := func(n int, v int32) []int32 { return slices.Repeat([]int32{v}, n) }
	var rec []int32
	for i := int32(0); i < 50; i++ {
		rec = append(rec, 10+i)
	}
	casos := []struct {
		n    string
		max  int
		r    Respuesta
		mala bool
	}{
		{"normal", 50, Respuesta{Fichas: rec, Fin: "largo"}, false},
		{"eog", 60, Respuesta{Fichas: rec, Fin: "eog"}, false},
		{"vacía con eog", 60, Respuesta{Fichas: nil, Fin: "eog"}, false},
		{"largo sin llegar", 60, Respuesta{Fichas: rec, Fin: "largo"}, true},
		{"más de lo pedido", 40, Respuesta{Fichas: rec, Fin: "eog"}, true},
		{"justo lo pedido y dice eog", 50, Respuesta{Fichas: rec, Fin: "eog"}, true},
		{"sigue tras el fin", 60, Respuesta{Fichas: append([]int32{5, 1}, rec...), Fin: "eog"}, true},
		{"ficha negativa", 60, Respuesta{Fichas: append([]int32{-1}, rec...), Fin: "eog"}, true},
		{"ficha inexistente", 60, Respuesta{Fichas: append([]int32{100000}, rec...), Fin: "eog"}, true},
		{"bucle de verdad", 200, Respuesta{Fichas: uno(96, 7), Fin: "bucle"}, false},
		{"bucle falso", 200, Respuesta{Fichas: rec, Fin: "bucle"}, true},
		{"sigue en bucle para cobrar más", 200, Respuesta{Fichas: uno(200, 7), Fin: "largo"}, true},
		{"sigue en bucle y dice bucle", 200, Respuesta{Fichas: uno(150, 7), Fin: "bucle"}, true},
		{"final inventado", 60, Respuesta{Fichas: rec, Fin: "porque sí"}, true},
	}
	for _, c := range casos {
		m := imposible(Peticion{MaxFichas: c.max}, c.r, fin, 1000)
		if (m != "") != c.mala {
			t.Errorf("%s: %q", c.n, m)
		}
	}
	u := tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	for _, t1 := range []int{0, 300, 1000, 1200} {
		if v := Veredicto(revisionImposible(Respuesta{Fichas: rec[:5]}, "fin"), t1, u); v != "mal" {
			t.Error("con temperatura", t1, "sale", v)
		}
	}
	if b, err := base64.RawURLEncoding.DecodeString(revisionImposible(Respuesta{Fichas: rec[:5]}, "fin").Lp); err != nil || len(b) != 5 {
		t.Error("todo repaso lleva un número por ficha", b, err)
	}
}

func TestDemasiadoLargo(t *testing.T) {
	m := abrirMentira(t, modoMentira{})
	p := peticion(1, 1)
	p.Entrada = make([]int32, 4096)
	if _, err := m.Generar(context.Background(), p, nil); !errors.Is(err, ErrLarga) {
		t.Fatal(err)
	}
	p.Entrada, p.MaxFichas = p.Entrada[:4000], 97
	if _, err := m.Revisar(context.Background(), p, Respuesta{Fin: "eog"}); !errors.Is(err, ErrLarga) {
		t.Fatal(err)
	}
	p.Entrada = nil
	if _, err := m.Generar(context.Background(), p, nil); err == nil {
		t.Fatal("entrada vacía")
	}
	p = peticion(0, 1)
	if _, err := m.Generar(context.Background(), p, nil); err == nil {
		t.Fatal("cero fichas")
	}
}
