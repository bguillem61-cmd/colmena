package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/tipos"
)

// De lo que enseñan los demás puestos solo se firma sin permiso la que escribiría este mismo programa, y la propia no se propone mientras haya otra que se pueda firmar.
func TestSoloSeFirmaSinPermisoLaQueEscribiriaElPrograma(t *testing.T) {
	const base = "http://127.0.0.1:1"
	de := func(i int) *acciones.Accion {
		sha := strings.Repeat(string(rune('0'+i)), 64)
		return &acciones.Accion{V: 1, Red: "0x" + strings.Repeat("a", 40), Vigencia: &acciones.Vigencia{Numero: 2, Sha256: sha, Direccion: base + "/v1/ficheros/" + sha}, Motivo: "el de siempre", Caduca: time.Unix(2_000_000_000, 0).UTC()}
	}
	g := &gestorSillas{}
	g.abiertas[4] = &sillaAbierta{}
	g.mejora.vistas = map[string]time.Time{}
	la := func(i int) (*acciones.Accion, error) { return de(i), nil }
	ver := func(l ...acciones.Apunte) (v [tipos.NumPuestos]acciones.Visto) { v[7].Acciones = l; return v }
	elige := func(que string, vistos [tipos.NumPuestos]acciones.Visto, turnos []int, quiero ...int) {
		t.Helper()
		l, err := g.elegir(vistos, turnos, time.Hour, la)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.EqualFunc(l, quiero, func(a acciones.Accion, i int) bool { return string(a.Fichero()) == string(de(i).Fichero()) }) {
			t.Errorf("%s: elige %d", que, len(l))
		}
	}
	firmada := func(a *acciones.Accion) acciones.Apunte { return acciones.Apunte{Accion: a, Firma: "0x01"} }
	elige("no le ha llegado el turno a nadie de aquí", ver(), []int{2, 3})
	elige("nadie propone nada y le toca", ver(), []int{2, 3, 4}, 4)
	elige("la de otro, que va antes", ver(firmada(de(3))), []int{2, 3, 4}, 3)
	elige("dos, por su orden", ver(firmada(de(3)), firmada(de(2))), []int{2, 3, 4}, 2, 3)
	elige("la de uno al que no le ha llegado el turno", ver(firmada(de(5))), []int{2, 3, 4}, 4)
	elige("una que no ha firmado nadie", ver(acciones.Apunte{Accion: de(3), PorQue: "no quiero"}), []int{2, 3, 4}, 4)
	for que, cambia := range map[string]func(*acciones.Accion){
		"con otro motivo":         func(a *acciones.Accion) { a.Motivo = "entra en mi página" },
		"con otra fecha":          func(a *acciones.Accion) { a.Caduca = a.Caduca.Add(time.Hour) },
		"tras un veto":            func(a *acciones.Accion) { a.TrasVeto = true },
		"con otra vigencia":       func(a *acciones.Accion) { a.Vigencia.Sha256 = strings.Repeat("f", 64) },
		"publicada en otro sitio": func(a *acciones.Accion) { a.Vigencia.Direccion = "https://otro.example/x" },
	} {
		mala := de(3)
		cambia(mala)
		elige(que, ver(firmada(mala)), []int{2, 3, 4}, 4)
	}
	// La de otro lleva un turno entero a la vista y aquí no se ha podido firmar: entonces, además, la propia.
	g.mejora.vistas[string(de(3).Fichero())] = time.Now().Add(-2 * time.Hour)
	elige("la de otro no se puede firmar", ver(firmada(de(3))), []int{2, 3, 4}, 3, 4)
	if _, err := g.elegir(ver(), []int{1}, time.Hour, func(int) (*acciones.Accion, error) { return nil, errors.New("sin red") }); err == nil {
		t.Error("se calla que no ha podido")
	}
}

func TestLosTurnosDeUnaMejora(t *testing.T) {
	const dia, aprobada = 86400, 1_800_000_000
	primeros := map[int]bool{}
	for n := range int64(9) {
		r := rondaDe(aprobada, aprobada+n*diasMejora*dia+5, dia)
		if r.n != n || r.empieza != aprobada+n*diasMejora*dia || r.caduca-r.empieza != diasMejora*dia || len(r.lesToca(r.empieza-1)) != 0 {
			t.Fatalf("la ronda %d es %+v", n, r)
		}
		uno, todos := r.lesToca(r.empieza), r.lesToca(r.empieza+8*r.turno)
		if primeros[uno[0]] = true; len(uno) != 1 || len(todos) != 9 || todos[0] != uno[0] || r.empieza+8*r.turno > r.caduca-dia {
			t.Errorf("en la ronda %d les toca a %v y después a %v", n, uno, todos)
		}
		if slices.Sort(todos); !slices.Equal(todos, []int{0, 1, 2, 3, 4, 5, 6, 7, 8}) {
			t.Errorf("no les toca a todos: %v", todos)
		}
	}
	if len(primeros) != 9 {
		t.Errorf("solo empiezan %d de los nueve", len(primeros))
	}
}
