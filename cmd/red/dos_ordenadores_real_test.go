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

// hecho es una respuesta con todo lo que hace falta para repetirla en otro ordenador.
type hecho struct {
	Ficha     string // sha256 de la ficha de la IA que la escribió
	Peticion  motor.Peticion
	Respuesta motor.Respuesta
	Texto     string
}

// ¿Sacan dos ordenadores distintos las mismas cuentas? Uno contesta una pregunta con la primera ficha, con semilla y ajustes fijos, y lo deja en un fichero. El otro la repasa con cada ficha, con los umbrales de cada una,
// que es lo mismo que hace quien repasa a los voluntarios: tiene que salir «bien» con la IA que la escribió y «mal» con las demás. Solo se ejecuta si se le dice dónde está todo:
//
//	go test -c -tags pruebas -o dos-ordenadores ./cmd/red
//	RED_MOTOR=…/llama-b13368 RED_MODELOS=/carpeta/de/gguf RED_FICHAS=nueva.json,antes.json RED_HACE=hecho.json ./dos-ordenadores -test.v -test.run TestRealDosOrdenadores
//	y en el otro, con RED_REPASA=hecho.json en vez de RED_HACE
func TestRealDosOrdenadores(t *testing.T) {
	fichas, carpeta, hace, repasa := strings.Split(os.Getenv("RED_FICHAS"), ","), os.Getenv("RED_MODELOS"), os.Getenv("RED_HACE"), os.Getenv("RED_REPASA")
	if fichas[0] == "" || carpeta == "" || os.Getenv("RED_MOTOR") == "" || (hace == "") == (repasa == "") {
		t.Skip("sin RED_MOTOR, RED_MODELOS, RED_FICHAS y una de RED_HACE o RED_REPASA")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(descarga.CarpetaModelos(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	var crudos [][]byte
	var mans []tipos.Manifiesto
	for _, f := range fichas {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := app.LeerManifiesto(b)
		if err != nil {
			t.Fatal(err)
		}
		archivos := []string{m.Modelo.Archivo}
		if m.Parche != nil {
			archivos = append(archivos, m.Parche.Archivo)
		}
		for _, a := range archivos {
			if err := os.Symlink(filepath.Join(carpeta, a), filepath.Join(descarga.CarpetaModelos(dir), a)); err != nil && !os.IsExist(err) {
				t.Fatal(err)
			}
		}
		crudos, mans = append(crudos, b), append(mans, m)
	}
	x := nuevaIADeTodos(perfil.Red{Perfil: perfil.Perfiles["definitivo"]}, dir, "", func(string) [][]byte { return crudos }, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	defer x.Cerrar()
	ctx, fin := context.WithTimeout(t.Context(), time.Hour)
	defer fin()
	if hace != "" {
		m, man := x.tareas(sobre.ID(crudos[0])), mans[0]
		if err := x.abrirYa(ctx, m); err != nil {
			t.Fatal(err)
		}
		e, err := motor.Entrada(ctx, m, man, []motor.Mensaje{{Rol: "usuario", Texto: "Explica con detalle por qué flota un barco."}})
		if err != nil {
			t.Fatal(err)
		}
		h := hecho{Ficha: sobre.ID(crudos[0]), Peticion: motor.Peticion{Entrada: e, MaxFichas: 200, Muestreo: motor.Muestreo{TMil: man.Muestreo.TMil, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: 7}}}
		if h.Respuesta, err = m.Generar(ctx, h.Peticion, nil); err != nil {
			t.Fatal(err)
		}
		if h.Texto, err = m.Texto(ctx, h.Respuesta.Fichas); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(h)
		if err := os.WriteFile(hace, b, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("escrito con %s (ficha %.12s…), %d fichas: %.200s", man.Modelo.Nombre, h.Ficha, len(h.Respuesta.Fichas), h.Texto)
		return
	}
	b, err := os.ReadFile(repasa)
	if err != nil {
		t.Fatal(err)
	}
	var h hecho
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatal(err)
	}
	for i, man := range mans {
		m := x.tareas(sobre.ID(crudos[i]))
		if err := x.abrirYa(ctx, m); err != nil {
			t.Fatal(err)
		}
		v, err := m.Revisar(ctx, h.Peticion, motor.Respuesta{Fichas: h.Respuesta.Fichas, Fin: h.Respuesta.Fin})
		if err != nil {
			t.Fatal(err)
		}
		v.Dicha = h.Respuesta.W
		dice, suya := motor.Veredicto(v, man.Muestreo.TMil, man.Umbrales), sobre.ID(crudos[i]) == h.Ficha
		t.Logf("repasado con %s (ficha %.12s…): %s. %d fichas, evidencia %d, márgenes %d, mayor hueco %d", man.Modelo.Nombre, sobre.ID(crudos[i]), strings.ToUpper(dice), v.N, v.SumaW, v.SumaM, v.MaxD)
		if (dice == "bien") != suya {
			t.Errorf("con la IA que la escribió tiene que salir bien, y con otra, no: con %s sale %s", man.Modelo.Nombre, dice)
		}
	}
}
