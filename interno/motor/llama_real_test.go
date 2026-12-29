package motor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
		return bajado(t, man), n
	}
	c, mod := os.Getenv("MOTOR_CARPETA"), os.Getenv("MOTOR_MODELOS")
	if c == "" || mod == "" {
		t.Skip("sin motor real: faltan MOTOR_CARPETA y MOTOR_MODELOS")
	}
	return CfgLlama{Manifiesto: man, Carpeta: c, Modelo: filepath.Join(mod, man.Modelo.Archivo)}, n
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
