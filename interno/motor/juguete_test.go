package motor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"colmena/interno/tipos"
)

// Pruebas con el motor oficial de verdad y un modelo de juguete de 1 MB: tardan un segundo y sirven
// en cualquier sistema. Con MOTOR_BAJAR=1 bajan solas el motor y el modelo.
func juguete(t testing.TB) CfgLlama {
	t.Helper()
	man := leerManifiesto(t, "prueba-juguete")
	if os.Getenv("MOTOR_BAJAR") == "1" {
		cfg := bajado(t, man)
		cfg.Hilos = 1
		return cfg
	}
	c, mod := os.Getenv("MOTOR_CARPETA"), os.Getenv("MOTOR_JUGUETE")
	if c == "" || mod == "" {
		t.Skip("sin motor oficial: pon MOTOR_BAJAR=1, o MOTOR_CARPETA y MOTOR_JUGUETE")
	}
	return CfgLlama{Manifiesto: man, Carpeta: c, Modelo: mod, Hilos: 1}
}

func abrirJuguete(t testing.TB, cfg CfgLlama) *Llama {
	t.Helper()
	m, err := AbrirLlamaCtx(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Cerrar() })
	return m
}

func pideJuguete(t testing.TB, m *Llama, n int, sem int64) (Peticion, Respuesta) {
	t.Helper()
	e, err := Entrada(context.Background(), m, m.cfg.Manifiesto, []Mensaje{{"usuario", "Once upon a time, there was a little girl"}})
	if err != nil {
		t.Fatal(err)
	}
	p := Peticion{Entrada: e, MaxFichas: n, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: sem}}
	r, err := m.Generar(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p, r
}

func TestJugueteCompleto(t *testing.T) {
	m := abrirJuguete(t, juguete(t))
	if i := m.Info(); i.MaxCtx != 2048 || m.proc.vocabulario != 512 {
		t.Fatalf("%+v %d", i, m.proc.vocabulario)
	}
	p, r := pideJuguete(t, m, 120, 4)
	s, _ := m.Texto(context.Background(), r.Fichas)
	t.Logf("%s (%s)", s, r.Fin)
	v, err := m.Revisar(context.Background(), p, r)
	if err != nil || v.SumaM != 0 || v.Marca != "" || v.SumaW != r.W || v.Dicha != r.W {
		t.Fatal(v, r.W, err)
	}
	p.Muestreo.Semilla++
	v, err = m.Revisar(context.Background(), p, r)
	if err != nil || Veredicto(v, 1000, m.cfg.Manifiesto.Umbrales) != "mal" {
		t.Fatal(v, err)
	}
	if v, err = m.Revisar(context.Background(), p, Respuesta{Fichas: append([]int32{512}, r.Fichas...), Fin: "eog"}); err != nil || v.Marca != "prohibida" {
		t.Fatal("ficha que no existe", v, err)
	}
}

func TestJugueteMuerteDeGolpe(t *testing.T) {
	m := abrirJuguete(t, juguete(t))
	p, bueno := pideJuguete(t, m, 100, 8)
	n := 0
	r, err := m.Generar(context.Background(), p, func(int32, string) {
		if n++; n == 20 || n == 60 {
			m.mu.Lock()
			_ = m.proc.cmd.Process.Kill()
			m.mu.Unlock()
		}
	})
	if err != nil || m.Reinicios() != 2 {
		t.Fatal(err, m.Reinicios())
	}
	if !slices.Equal(r.Fichas, bueno.Fichas) {
		t.Fatal("la respuesta cambia si el motor se cae a mitad")
	}
}

var reLeidas = regexp.MustCompile(`prompt eval time =.* / +(\d+) tokens`)

// Con el motor de verdad: cuánto vuelve a leer según quién pregunte. Es lo que se nota desde fuera.
func TestJugueteRecuerdo(t *testing.T) {
	antes := guardaCharla
	defer func() { guardaCharla = antes }()
	guardaCharla = time.Hour
	m := abrirJuguete(t, juguete(t))
	ctx := context.Background()
	leidas := func() int {
		l := reLeidas.FindAllStringSubmatch(m.proc.registro.todo(), -1)
		if len(l) == 0 {
			t.Fatal("el motor ya no dice cuántas fichas lee:", m.proc.registro.todo())
		}
		n, _ := strconv.Atoi(l[len(l)-1][1])
		return n
	}
	pregunta := func(n int, ms ...Mensaje) (int, int, string) {
		e, err := Entrada(ctx, m, m.cfg.Manifiesto, ms)
		if err != nil {
			t.Fatal(err)
		}
		r, err := m.Generar(ctx, Peticion{Entrada: e, MaxFichas: n, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 3, Marca: true}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := m.Texto(ctx, r.Fichas)
		time.Sleep(50 * time.Millisecond) // lo que tarda en leerse su registro
		return len(e), leidas(), s
	}
	q := Mensaje{"usuario", "Once upon a time, there was a little girl who was very ill and she told her mom"}
	_, _, dijo := pregunta(20, q)
	if todo, lee, _ := pregunta(1, Mensaje{"usuario", q.Texto + " about the pain"}); lee != todo {
		t.Errorf("otra persona que empieza igual: lee %d de %d fichas y se nota", lee, todo)
	}
	_, _, dijo = pregunta(20, q)
	if todo, lee, _ := pregunta(1, q, Mensaje{"asistente", dijo}, Mensaje{"usuario", "And then?"}); lee > todo/2 {
		t.Errorf("la misma persona sigue y lee %d de %d fichas", lee, todo)
	}
	_, _, dijo = pregunta(20, q)
	m.olvidar(m.vez)
	if todo, lee, _ := pregunta(1, q, Mensaje{"asistente", dijo}, Mensaje{"usuario", "And then?"}); lee != todo {
		t.Errorf("después de olvidar lee %d de %d fichas: todavía recordaba", lee, todo)
	}
}

// Cierre por fin de la entrada estándar: es lo que protege en macOS cuando muere el padre.
func TestJugueteFinDeEntrada(t *testing.T) {
	m := abrirJuguete(t, juguete(t))
	ini := time.Now()
	_ = m.proc.entrada.Close()
	if !m.proc.esperarFin(5 * time.Second) {
		t.Fatal("el motor no se entera de que su padre ha desaparecido")
	}
	t.Logf("terminó en %v", time.Since(ini))
	if _, err := m.Fichas(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
}

func TestJugueteOrdenDeTerminar(t *testing.T) {
	m := abrirJuguete(t, juguete(t))
	p := m.proc
	ini := time.Now()
	m.Cerrar()
	if d := time.Since(ini); p.vivo() || d > 2*time.Second {
		t.Fatal("cierre lento", d)
	}
	if p.errFin != nil {
		t.Fatal("el motor debía terminar en orden:", p.errFin)
	}
}

// gguf escribe un fichero mínimo con números de 32 bits.
func gguf(meta [][2]any, tensores map[string][]int, val func(string, int) float32) []byte {
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	cad := func(s string) { w(uint64(len(s))); b.WriteString(s) }
	var ns []string
	for n := range tensores {
		ns = append(ns, n)
	}
	slices.Sort(ns)
	b.WriteString("GGUF")
	w(uint32(3))
	w(uint64(len(ns)))
	w(uint64(len(meta)))
	for _, m := range meta {
		cad(m[0].(string))
		switch v := m[1].(type) {
		case string:
			w(uint32(8))
			cad(v)
		case float32:
			w(uint32(6))
			w(v)
		case uint32:
			w(uint32(4))
			w(v)
		}
	}
	tam := func(d []int) int {
		n := 1
		for _, x := range d {
			n *= x
		}
		return n
	}
	pos := 0
	for _, n := range ns {
		cad(n)
		w(uint32(len(tensores[n])))
		for _, d := range tensores[n] {
			w(uint64(d))
		}
		w(uint32(0))
		w(uint64(pos))
		pos += (tam(tensores[n])*4 + 31) / 32 * 32
	}
	for b.Len()%32 != 0 {
		b.WriteByte(0)
	}
	for _, n := range ns {
		for i := range tam(tensores[n]) {
			w(val(n, i))
		}
		for b.Len()%32 != 0 {
			b.WriteByte(0)
		}
	}
	return b.Bytes()
}

// Las dos clases de mejora, con el motor de verdad y un nombre de fichero difícil.
func TestJugueteParches(t *testing.T) {
	base := juguete(t)
	m := abrirJuguete(t, base)
	p, sin := pideJuguete(t, m, 60, 21)
	m.Cerrar()
	onda := func(n string, i int) float32 { return float32(math.Sin(float64(i*7 + len(n)))) }
	casos := map[string][]byte{
		"vector": gguf([][2]any{{"general.architecture", "controlvector"}, {"controlvector.model_hint", "llama"}, {"controlvector.layer_count", uint32(4)}},
			map[string][]int{"direction.1": {64}, "direction.2": {64}, "direction.3": {64}, "direction.4": {64}}, onda),
		"lora": gguf([][2]any{{"general.type", "adapter"}, {"general.architecture", "llama"}, {"adapter.type", "lora"}, {"adapter.lora.alpha", float32(4)}},
			map[string][]int{"blk.1.attn_q.weight.lora_a": {64, 4}, "blk.1.attn_q.weight.lora_b": {4, 64}, "blk.2.ffn_down.weight.lora_a": {172, 4}, "blk.2.ffn_down.weight.lora_b": {4, 64}}, onda),
	}
	for tipo, b := range casos {
		d := filepath.Join(t.TempDir(), "mis mejoras, ñ")
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		r := filepath.Join(d, "mejora, uno.gguf")
		if err := os.WriteFile(r, b, 0o644); err != nil {
			t.Fatal(err)
		}
		h := sha256.Sum256(b)
		distintas := map[string]bool{}
		for _, escala := range []string{"0", "0.3", "1"} {
			cfg := base
			cfg.Manifiesto.Parche = &tipos.Parche{Tipo: tipo, Archivo: "mejora.gguf", Bytes: int64(len(b)), Sha256: hex.EncodeToString(h[:]), Escala: escala}
			cfg.Parche = r
			x := abrirJuguete(t, cfg)
			v, err := x.Revisar(context.Background(), p, sin)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s ×%s: %+v", tipo, escala, v)
			distintas[v.Lp] = true
			if igual := v.SumaM == 0; igual != (escala == "0") {
				t.Errorf("%s ×%s: la mejora no hace lo que debe: %+v", tipo, escala, v)
			}
			x.Cerrar()
		}
		if len(distintas) != 3 {
			t.Errorf("%s: la escala no se aplica", tipo)
		}
	}
	// Un fichero que no es una mejora se explica bien.
	cfg := base
	h := sha256.Sum256([]byte("nada"))
	cfg.Parche = filepath.Join(t.TempDir(), "x.gguf")
	_ = os.WriteFile(cfg.Parche, []byte("nada"), 0o644)
	cfg.Manifiesto.Parche = &tipos.Parche{Tipo: "lora", Archivo: "x.gguf", Bytes: 4, Sha256: hex.EncodeToString(h[:]), Escala: "1"}
	if x, err := AbrirLlama(cfg); err == nil {
		x.Cerrar()
		t.Error("admitió una mejora rota")
	} else {
		t.Log(err)
		if !strings.Contains(err.Error(), "mejora") {
			t.Error("el error no dice que es la mejora:", err)
		}
	}
}

func TestJugueteGraficas(t *testing.T) {
	cfg := juguete(t)
	c, err := BuscarCarpeta(cfg.Carpeta, cfg.Datos)
	if err != nil {
		t.Fatal(err)
	}
	l, err := Graficas(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("tarjetas: %+v", l)
	if len(l) == 0 {
		cfg.Dispositivo = "grafica"
		if x, err := AbrirLlama(cfg); err == nil || !strings.Contains(err.Error(), "tarjeta gráfica") {
			if err == nil {
				x.Cerrar()
			}
			t.Fatal(err)
		}
	}
}

// Todo el camino que recorre un ordenador nuevo: bajar, comprobar, abrir y hacer la autoprueba.
func TestJugueteAbrirProbado(t *testing.T) {
	cfg := juguete(t)
	m, r, err := AbrirProbado(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Cerrar()
	t.Logf("%+v", r)
	if !r.Bien || r.R > RAutoprueba {
		t.Fatal("la autoprueba debía pasar")
	}
	// Con otro modelo que se hace pasar por el bueno, no.
	j, err := buscarJuego(cfg.Manifiesto)
	if err != nil {
		t.Fatal(err)
	}
	onda := gguf([][2]any{{"general.architecture", "controlvector"}, {"controlvector.model_hint", "llama"}, {"controlvector.layer_count", uint32(4)}},
		map[string][]int{"direction.1": {64}, "direction.2": {64}, "direction.3": {64}, "direction.4": {64}}, func(_ string, i int) float32 { return float32(math.Cos(float64(i))) / 5 })
	h := sha256.Sum256(onda)
	cfg.Parche = filepath.Join(t.TempDir(), "x.gguf")
	if err := os.WriteFile(cfg.Parche, onda, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.Manifiesto.Parche = &tipos.Parche{Tipo: "vector", Archivo: "x.gguf", Bytes: int64(len(onda)), Sha256: hex.EncodeToString(h[:]), Escala: "1"}
	if _, _, err := AbrirProbado(context.Background(), cfg); !errors.Is(err, ErrSinReferencias) {
		t.Fatal("una mejora sin referencias no se puede dar por buena:", err)
	}
	x := abrirJuguete(t, cfg)
	if r, err := j.probar(context.Background(), x); err != nil || r.Bien {
		t.Fatal("un modelo cambiado no puede pasar la autoprueba", r, err)
	}
}

// Crea las respuestas de referencia del modelo de juguete (MOTOR_ESCRIBIR=1).
func TestJugueteEscribirReferencias(t *testing.T) {
	if os.Getenv("MOTOR_ESCRIBIR") != "1" {
		t.Skip("solo con MOTOR_ESCRIBIR=1")
	}
	m := abrirJuguete(t, juguete(t))
	n := juego{Motor: VersionMotor, Modelo: m.cfg.Manifiesto.Modelo.Sha256}
	for i := int64(1); i <= 3; i++ {
		p, r := pideJuguete(t, m, 60, 100*i)
		n.Casos = append(n.Casos, referencia{Entrada: p.Entrada, TMil: 1000, MinPMil: 100, K: 64, Semilla: strconv.FormatInt(p.Muestreo.Semilla, 10), Max: 60, Fichas: r.Fichas, Fin: r.Fin})
	}
	guardarJuego(t, n)
}
