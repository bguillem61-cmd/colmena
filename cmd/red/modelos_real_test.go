package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/app"
	"colmena/interno/descarga"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Un servidor con dos modelos de verdad: arbitra con uno y contesta a personas con el otro. Solo se ejecuta si se le dice dónde están:
//
//	RED_MOTOR=…/llama-b13368 RED_DOS_MODELOS=qwen3.5-4b,gemma-4-e2b RED_MODELOS=/carpeta/de/gguf go test ./cmd/red -run TestRealDosModelos -v
func TestRealDosModelos(t *testing.T) {
	nombres, carpeta := strings.Split(os.Getenv("RED_DOS_MODELOS"), ","), os.Getenv("RED_MODELOS")
	if len(nombres) != 2 || carpeta == "" || os.Getenv("RED_MOTOR") == "" {
		t.Skip("sin RED_MOTOR, RED_DOS_MODELOS y RED_MODELOS")
	}
	dir := t.TempDir()
	os.MkdirAll(descarga.CarpetaModelos(dir), 0o755)
	var crudos [][]byte
	var mans []tipos.Manifiesto
	for _, n := range nombres {
		b, err := os.ReadFile(filepath.Join("../../spec/manifiestos", n+".json"))
		if err != nil {
			t.Fatal(err)
		}
		m, err := app.LeerManifiesto(b)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(carpeta, m.Modelo.Archivo), filepath.Join(descarga.CarpetaModelos(dir), m.Modelo.Archivo)); err != nil {
			t.Fatal(err)
		}
		crudos, mans = append(crudos, b), append(mans, m)
	}
	x := nuevaIADeTodos(perfil.Red{Perfil: perfil.Perfiles["definitivo"]}, dir, "", func(string) [][]byte { return crudos }, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	defer x.Cerrar()
	ctx, fin := context.WithTimeout(t.Context(), 20*time.Minute)
	defer fin()
	marca := func(que string, ini time.Time) { t.Logf("%-48s %5.1f s", que, time.Since(ini).Seconds()) }
	pide := func(m motor.Motor, man tipos.Manifiesto, pregunta string, n int) (motor.Peticion, motor.Respuesta) {
		t.Helper()
		e, err := motor.Entrada(ctx, m, man, []motor.Mensaje{{Rol: "usuario", Texto: pregunta}})
		if err != nil {
			t.Fatal(err)
		}
		p := motor.Peticion{Entrada: e, MaxFichas: n, Muestreo: motor.Muestreo{TMil: man.Muestreo.TMil, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: 7}}
		r, err := m.Generar(ctx, p, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p, r
	}
	arbitra, contesta := x.tareas(sobre.ID(crudos[0])), x.personas(sobre.ID(crudos[1]))
	ini := time.Now()
	if err := x.abrirYa(ctx, arbitra); err != nil {
		t.Fatal(err)
	}
	marca("abrir por primera vez "+nombres[0], ini)
	if _, err := x.traer(ctx, sobre.ID(crudos[1])); err != nil { // en un servidor, la segunda ya se ha bajado antes de que haga falta
		t.Fatal(err)
	}
	p, r := pide(arbitra, mans[0], "Explica con detalle por qué flota un barco.", 200)

	// Una persona pregunta mientras se repite un trabajo con el otro modelo: se corta, se cambia y se le contesta.
	hecho := make(chan tipos.Revision, 1)
	go func() {
		v, err := arbitra.Revisar(ctx, p, motor.Respuesta{Fichas: r.Fichas, Fin: r.Fin, Avance: &motor.Avance{}})
		if err != nil {
			t.Error(err)
		}
		hecho <- v
	}()
	time.Sleep(3 * time.Second)
	ini = time.Now()
	_, s := pide(contesta, mans[1], "¿Cuál es la capital de Francia? Contesta en una frase corta.", 30)
	marca("la primera respuesta, con el cambio a "+nombres[1], ini)
	texto, err := contesta.Texto(ctx, s.Fichas)
	if err != nil || !strings.Contains(texto, "París") {
		t.Fatalf("%q %v", texto, err)
	}
	ini = time.Now()
	pide(contesta, mans[1], "¿Y la de Italia? Contesta en una frase corta.", 30)
	marca("la segunda, sin cambiar", ini)
	select {
	case <-hecho:
		t.Fatal("el repaso ha acabado antes de la pregunta: no se ha probado a cortarlo")
	default:
	}
	x.mu.Lock()
	x.hablo = time.Now().Add(-time.Hour) // para no esperar los dos minutos
	x.mu.Unlock()
	ini = time.Now()
	v := <-hecho
	marca("vuelta al de antes y fin del repaso cortado", ini)
	v.Dicha = r.W
	if q := motor.Veredicto(v, mans[0].Muestreo.TMil, mans[0].Umbrales); q != "bien" || v.N != len(r.Fichas) {
		t.Fatalf("lo hecho con el modelo de antes debe salir bien después de los cambios: %s %+v", q, v)
	}
	if l, _ := filepath.Glob(filepath.Join(dir, "autoprueba-*.json")); len(l) != 2 {
		t.Logf("autopruebas guardadas: %d", len(l))
	}
}
