package main

import (
	"context"
	"encoding/json"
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

// El mismo modelo, a secas y con lo aprendido puesto, con llama.cpp de verdad: quien contesta y quien arbitra pasan de una a otra. Lo que se ha hecho con una le sale bien al árbitro con esa misma, y no
// con la otra: así se sabe que lo aprendido se está usando. El modelo enano y lo que ha aprendido los deja hechos pruebas/aprendido_motor.py --enano CARPETA.
//
//	RED_MOTOR=…/llama-b13368 RED_ENANO=/carpeta go test ./cmd/red -run TestRealLoAprendido -v
func TestRealLoAprendido(t *testing.T) {
	enano := os.Getenv("RED_ENANO")
	if enano == "" || os.Getenv("RED_MOTOR") == "" {
		t.Skip("sin RED_MOTOR y RED_ENANO")
	}
	dir := t.TempDir()
	os.MkdirAll(descarga.CarpetaModelos(dir), 0o755)
	b, err := os.ReadFile("../../spec/manifiestos/" + manifiestoGrande)
	if err != nil {
		t.Fatal(err)
	}
	var solo tipos.Manifiesto
	if err := json.Unmarshal(b, &solo); err != nil {
		t.Fatal(err)
	}
	pon := func(n string) (int64, string, []string) {
		x, err := os.ReadFile(filepath.Join(enano, n))
		if err == nil {
			err = os.WriteFile(filepath.Join(descarga.CarpetaModelos(dir), n), x, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		return int64(len(x)), sobre.ID(x), []string{"https://ejemplo.invalid/" + n}
	}
	solo.Modelo.Archivo, solo.Modelo.Memoria, solo.Modelo.Especialistas = "enano.gguf", 0, 0
	solo.Modelo.Bytes, solo.Modelo.Sha256, solo.Modelo.Fuentes = pon("enano.gguf")
	mas := solo
	mas.Parche = &tipos.Parche{Tipo: "lora", Archivo: "aprendido.gguf", Escala: "1.0", Etiqueta: "experimental"}
	mas.Parche.Bytes, mas.Parche.Sha256, mas.Parche.Fuentes = pon("aprendido.gguf")
	mans := []tipos.Manifiesto{solo, mas}
	var crudos [][]byte
	for _, m := range mans {
		b, _ := json.Marshal(m)
		crudos = append(crudos, b)
	}
	x := nuevaIADeTodos(perfil.Red{Perfil: perfil.Perfiles["definitivo"]}, dir, "", func(string) [][]byte { return crudos }, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	defer x.Cerrar()
	ctx, fin := context.WithTimeout(t.Context(), 10*time.Minute)
	defer fin()
	que := []string{"a secas", "con lo aprendido"}
	var p [2]motor.Peticion
	var r [2]motor.Respuesta
	for i := range 2 { // contesta a personas con una y después con la otra
		m := x.personas(sobre.ID(crudos[i]))
		e, err := motor.Entrada(ctx, m, mans[i], []motor.Mensaje{{Rol: "usuario", Texto: "Cuenta hasta diez."}})
		if err != nil {
			t.Fatal(err)
		}
		p[i] = motor.Peticion{Entrada: e, MaxFichas: 80, Muestreo: motor.Muestreo{TMil: mans[i].Muestreo.TMil, MinPMil: mans[i].Muestreo.MinPMil, K: mans[i].Muestreo.K, Semilla: 7}}
		if r[i], err = m.Generar(ctx, p[i], nil); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 2 {
		for j := range 2 {
			v, err := x.tareas(sobre.ID(crudos[i])).Revisar(ctx, p[j], motor.Respuesta{Fichas: r[j].Fichas, Fin: r[j].Fin})
			if err != nil {
				t.Fatal(err)
			}
			v.Dicha = r[j].W
			dice := motor.Veredicto(v, mans[i].Muestreo.TMil, mans[i].Umbrales)
			t.Logf("lo hecho %s, repasado %s: %s (%d fichas)", que[j], que[i], dice, v.N)
			if (dice == "bien") != (i == j) {
				t.Errorf("lo hecho %s, repasado %s, sale %s", que[j], que[i], dice)
			}
		}
	}
}
