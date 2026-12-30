package motor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"colmena/interno/tipos"
)

// Estas pruebas usan el motor oficial y un modelo de verdad. Solo corren si se dice dónde están:
//
//	MOTOR_CARPETA=…/llama-b13368 MOTOR_MODELOS=…/modelos MOTOR_MANIFIESTO=prueba-qwen3-0.6b \
//	  flock /tmp/modelo.lock go test ./interno/motor -run Real -v
//
// En un ordenador limpio, MOTOR_BAJAR=1 baja lo que falte a MOTOR_DATOS. Así se mide el ruido de otros
// sistemas: MOTOR_BAJAR=1 MOTOR_MANIFIESTO=gemma-4-e2b go test ./interno/motor -run RealAutoprueba -v
func leerManifiesto(t testing.TB, nombre string) tipos.Manifiesto {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "spec", "manifiestos", nombre+".json"))
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	var m tipos.Manifiesto
	if err := d.Decode(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

// bajado prepara motor y modelo como lo haría el programa en un ordenador nuevo.
func bajado(t testing.TB, man tipos.Manifiesto) CfgLlama {
	t.Helper()
	d := os.Getenv("MOTOR_DATOS")
	if d == "" {
		d = filepath.Join(os.TempDir(), "motor-pruebas")
	}
	que := ""
	cfg, err := Preparar(context.Background(), d, man, func(q string, h, to int64) {
		if q != que {
			que = q
			t.Logf("%s: %d de %d bytes", q, h, to)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func real(t testing.TB) (CfgLlama, string) {
	t.Helper()
	n := os.Getenv("MOTOR_MANIFIESTO")
	if n == "" {
		n = "prueba-qwen3-0.6b"
	}
	man := leerManifiesto(t, n)
	if os.Getenv("MOTOR_BAJAR") == "1" {
		c := bajado(t, man)
		c.Dispositivo = os.Getenv("MOTOR_DISPOSITIVO")
		return c, n
	}
	c, mod := os.Getenv("MOTOR_CARPETA"), os.Getenv("MOTOR_MODELOS")
	if c == "" || mod == "" {
		t.Skip("sin motor real: faltan MOTOR_CARPETA y MOTOR_MODELOS")
	}
	r := CfgLlama{Manifiesto: man, Carpeta: c, Modelo: filepath.Join(mod, man.Modelo.Archivo), Dispositivo: os.Getenv("MOTOR_DISPOSITIVO")}
	if man.Parche != nil {
		r.Parche = filepath.Join(mod, man.Parche.Archivo)
	}
	return r, n
}

func abrirReal(t testing.TB) (*Llama, CfgLlama) {
	t.Helper()
	cfg, _ := real(t)
	ini := time.Now()
	m, err := AbrirLlamaCtx(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Cerrar() })
	t.Logf("motor listo en %.1f s, %+v, letra %d, vocabulario %d", time.Since(ini).Seconds(), m.Info(), m.letra, m.proc.vocabulario)
	return m, cfg
}

func muestreo(man tipos.Manifiesto, sem int64, marca bool) Muestreo {
	return Muestreo{TMil: man.Muestreo.TMil, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: sem, Marca: marca}
}

func TestRealGenerarYRevisar(t *testing.T) {
	m, cfg := abrirReal(t)
	ctx := context.Background()
	e, err := Entrada(ctx, m, cfg.Manifiesto, []Mensaje{{"usuario", "Explica en dos frases qué es la fotosíntesis y termina con un emoji."}})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("entrada", e)
	p := Peticion{Entrada: e, MaxFichas: 80, Muestreo: muestreo(cfg.Manifiesto, 7, false)}
	var b strings.Builder
	n := 0
	ini := time.Now()
	r, err := m.Generar(ctx, p, func(f int32, s string) {
		if !utf8.ValidString(s) {
			t.Errorf("trozo con media letra: %q", s)
		}
		b.WriteString(s)
		n++
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d fichas, %.1f por segundo, fin %s\n%s", n, float64(n)/time.Since(ini).Seconds(), r.Fin, b.String())
	if n != len(r.Fichas) || n == 0 {
		t.Fatal("no se avisó de cada ficha", n, len(r.Fichas))
	}
	s, err := m.Texto(ctx, r.Fichas)
	if err != nil || strings.TrimRight(s, "\uFFFD") != b.String() {
		t.Fatalf("Texto distinto de lo emitido: %v\n%q\n%q", err, s, b.String())
	}
	v, err := m.Revisar(ctx, p, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("honrado: %+v → %s", v, Veredicto(v, p.Muestreo.TMil, cfg.Manifiesto.Umbrales))
	if v.SumaM != 0 || v.Marca != "" || Veredicto(v, p.Muestreo.TMil, cfg.Manifiesto.Umbrales) != "bien" {
		t.Fatal("el mismo motor debe repetir su propia respuesta exactamente")
	}
	mala := p
	mala.Muestreo.Semilla++
	if v, err = m.Revisar(ctx, mala, r); err != nil {
		t.Fatal(err)
	}
	t.Logf("otra semilla: %+v → %s", v, Veredicto(v, p.Muestreo.TMil, cfg.Manifiesto.Umbrales))
	if v.SumaW >= cfg.Manifiesto.Umbrales.MinW && Veredicto(v, p.Muestreo.TMil, cfg.Manifiesto.Umbrales) != "mal" {
		t.Fatal("una respuesta con otra semilla debe salir mal")
	}
	fmt.Fprintln(os.Stderr, "REAL OK")
}

// Con el motor de verdad, un repaso cortado a la mitad sigue después de apagar y encender el motor y dice lo mismo que hecho
// de una vez. Los números no son idénticos: leer de golpe lo anterior redondea distinto que leerlo ficha a ficha, y desde el
// corte cambian tan poco como entre dos ordenadores honrados. De paso mide lo que tarda. MOTOR_LARGO: fichas de la
// respuesta; 80 si no se dice.
func TestRealRepasoCortado(t *testing.T) {
	m, cfg := abrirReal(t)
	ctx := context.Background()
	largo, _ := strconv.Atoi(os.Getenv("MOTOR_LARGO"))
	if largo == 0 {
		largo = 80
	}
	carga := func() string { b, _ := os.ReadFile("/proc/loadavg"); return strings.TrimSpace(string(b)) }
	e, err := Entrada(ctx, m, cfg.Manifiesto, []Mensaje{{"usuario", "Cuenta un cuento largo, de varios párrafos, sobre una persona que cuida un faro."}})
	if err != nil {
		t.Fatal(err)
	}
	p := Peticion{Entrada: e, MaxFichas: largo, Muestreo: muestreo(cfg.Manifiesto, 7, false)}
	ini := time.Now()
	r, err := m.Generar(ctx, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("escribir %d fichas: %.0f s (%.2f por s); carga %s", len(r.Fichas), time.Since(ini).Seconds(), float64(len(r.Fichas))/time.Since(ini).Seconds(), carga())
	ini = time.Now()
	entero, err := m.Revisar(ctx, p, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("repasar %d fichas y %d de enunciado: %.0f s (%.2f por s); carga %s", len(r.Fichas), len(e), time.Since(ini).Seconds(), float64(len(r.Fichas))/time.Since(ini).Seconds(), carga())
	c, cortar := context.WithCancel(ctx)
	r.Avance = &Avance{}
	r.Avance.Guardar = func() {
		if r.Avance.Hechas >= len(r.Fichas)/2 {
			cortar()
		}
	}
	if v, err := m.Revisar(c, p, r); err == nil {
		t.Fatalf("no se ha cortado: %+v", v)
	}
	hechas := r.Avance.Hechas
	b, err := json.Marshal(r.Avance)
	if err != nil {
		t.Fatal(err)
	}
	m.Cerrar()
	if m, err = AbrirLlamaCtx(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	defer m.Cerrar()
	r.Avance = &Avance{}
	if err := json.Unmarshal(b, r.Avance); err != nil {
		t.Fatal(err)
	}
	ini = time.Now()
	v, err := m.Revisar(ctx, p, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cortado en la %d y seguido con el motor recién abierto: %.0f s; %d bytes guardados; carga %s", hechas, time.Since(ini).Seconds(), len(b), carga())
	t.Logf("de una vez: m %d, w %d, e %d, d %d; cortado: m %d, w %d, e %d, d %d", entero.SumaM, entero.SumaW, entero.SumaE, entero.MaxD, v.SumaM, v.SumaW, v.SumaE, v.MaxD)
	a, _ := base64.RawURLEncoding.DecodeString(entero.Lp)
	z, _ := base64.RawURLEncoding.DecodeString(v.Lp)
	if !bytes.Equal(a[:hechas], z[:hechas]) {
		t.Fatal("ha cambiado lo que ya estaba hecho")
	}
	suma := 0
	for i := range a {
		suma += max(int(a[i])-int(z[i]), int(z[i])-int(a[i]))
	}
	t.Logf("diferencia de probabilidades: %d; se admite hasta %d", suma, 15*len(a)+255)
	u := cfg.Manifiesto.Umbrales
	if x, y := Veredicto(entero, p.Muestreo.TMil, u), Veredicto(v, p.Muestreo.TMil, u); x != "bien" || y != "bien" || suma > 15*len(a)+255 {
		t.Fatalf("de una vez %s, cortado %s", x, y)
	}
}
