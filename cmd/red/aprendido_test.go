package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/aprendido"
	"colmena/interno/aprendido/mentira"
	"colmena/interno/cadena"
	"colmena/interno/notas"
	"colmena/interno/sobre"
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

// Antes de decidir se espera a la nota de las aspirantes de esa semana, y 2 DIA como mucho. Cuando se sabe, el turno le llega a un puesto, y no a todos los que les habría llegado mientras tanto.
func TestDesdeCuandoSeSabeQuienGana(t *testing.T) {
	const dia, aprobada = 86400, int64(1_800_000_000)
	n := &notas.Aprobada{Nota: notas.Nota{Semana: 4}}
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for _, x := range []struct {
		que    string
		otras  map[string]int64 // cuándo se aprobó la de cada una; 0 = todavía no
		seSabe bool
		desde  int64
	}{
		{"no hay ninguna", nil, true, aprobada},
		{"ya la tenía", map[string]int64{a: aprobada - 50}, true, aprobada},
		{"llega después", map[string]int64{a: aprobada - 50, b: aprobada + dia}, true, aprobada + dia},
		{"falta una", map[string]int64{a: aprobada + dia, b: 0}, true, aprobada + 2*dia},
		{"llegó cuando ya no se la esperaba", map[string]int64{b: aprobada + 3*dia}, true, aprobada + 2*dia},
		{"no se consigue un fichero", nil, false, aprobada + 2*dia},
	} {
		cuando, otras := map[[32]byte]int64{notas.Clave(4): aprobada}, map[string]bool{}
		for k, c := range x.otras {
			cuando[notas.ClaveDe(k, 4)], otras[k] = c, true
		}
		desde, err := desdeCuandoSeSabe(n, otras, x.seSabe, dia, func(k [32]byte) (int64, error) { return cuando[k], nil })
		if err != nil || desde != x.desde {
			t.Errorf("%s: %d DIA después, y tenían que ser %d; %v", x.que, (desde-aprobada)/dia, (x.desde-aprobada)/dia, err)
		}
		r := rondaDe(aprobada, desde+5, dia)
		caduca := r.caduca
		if r = r.desde(desde); len(r.lesToca(desde+5)) != 1 || len(r.lesToca(desde+5+8*r.turno)) != 9 || r.caduca != caduca {
			t.Errorf("%s: les toca a %v", x.que, r.lesToca(desde+5))
		}
	}
	if _, err := desdeCuandoSeSabe(n, map[string]bool{a: true}, true, dia, func([32]byte) (int64, error) { return 0, errors.New("sin red") }); err == nil {
		t.Error("se calla que no contesta la cadena")
	}
}

// Lo que le sumaba al modelo una vigencia se recuerda aunque desaparezcan sus ficheros y se apague el servidor. Y lo que no se encuentra no se busca en cada vuelta.
func TestSeRecuerdaLoQueSumabaUnaVigencia(t *testing.T) {
	sabe, _ := mentira.Uno(1)
	huella, err := aprendido.Huella(sabe)
	if err != nil {
		t.Fatal(err)
	}
	hay, veces := map[string][]byte{sobre.ID(sabe): sabe}, 0
	nuevo := func(dir string) *servidor {
		s := &servidor{}
		s.o.datos, s.o.red.Perfil.Dia = dir, 86400
		s.o.red.Contratos.Liquidador = "0x" + strings.Repeat("a", 40)
		s.traer = func(_ context.Context, sha, _ string) ([]byte, error) {
			veces++
			if b := hay[sha]; b != nil {
				return b, nil
			}
			return nil, errors.New("no está")
		}
		return s
	}
	dir := t.TempDir()
	s := nuevo(dir)
	if err := os.MkdirAll(s.carpetaRed(), 0o700); err != nil {
		t.Fatal(err)
	}
	if h, err := s.huellaDe(t.Context(), sobre.ID(sabe)); err != nil || h != huella {
		t.Fatal(h, err)
	}
	clear(hay)
	for _, s := range []*servidor{s, nuevo(dir)} {
		if h, err := s.huellaDe(t.Context(), sobre.ID(sabe)); err != nil || h != huella {
			t.Error("se le ha olvidado: ", h, err)
		}
	}
	antes := veces
	for range 5 {
		if _, _, err := s.queSuma(t.Context(), acciones.Vigencia{Numero: 1, Sha256: strings.Repeat("b", 64)}); err == nil {
			t.Fatal("dice que sabe lo que no sabe")
		}
	}
	if veces-antes > 2 {
		t.Errorf("la ha buscado %d veces en cinco vueltas", veces-antes)
	}
}

type cadenaDeVetos struct {
	*cadena.Memoria
	l     []cadena.Anuncio
	falla error
}

func (c *cadenaDeVetos) Ahora(context.Context) (int64, error) { return 1_800_000_000, c.falla }
func (c *cadenaDeVetos) Acciones(context.Context, int) ([]cadena.Anuncio, error) {
	return c.l, c.falla
}

// Los vetos se recuerdan: si la cadena no contesta cuando toca abrir otra carrera, ni se olvida lo vetado ni se tira lo aprendido porque no se pueda preguntar.
func TestLosVetosSeRecuerdanAunqueNoContesteLaCadena(t *testing.T) {
	s := &servidor{}
	s.o.datos, s.o.red.Perfil.Dia = t.TempDir(), 86400
	s.o.red.Contratos.Liquidador, s.o.red.Contratos.Registro, s.o.red.Contratos.Fondo = "0x"+strings.Repeat("a", 40), "0x"+strings.Repeat("b", 40), "0x"+strings.Repeat("c", 40)
	if err := os.MkdirAll(s.carpetaRed(), 0o700); err != nil {
		t.Fatal(err)
	}
	k := &cadenaDeVetos{}
	s.cadena = &cadenaPerezosa{red: s.o.red, c: k, reg: slog.New(slog.DiscardHandler)}
	if l, err := s.vetadas(t.Context()); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	for i, cuando := range []int64{0, 1, 1_800_100_000} { // vetada, hecha y en su aviso
		sha := strings.Repeat(string(rune('1'+i)), 64)
		a := acciones.Accion{V: 1, Red: s.o.red.Contratos.Liquidador, Vigencia: &acciones.Vigencia{Numero: i + 1, Sha256: sha, Direccion: "https://ejemplo.org/" + sha}, Motivo: "x", Caduca: time.Unix(1_800_000_000, 0).UTC()}
		c, id, err := a.ParaElContrato(s.o.red)
		if err != nil {
			t.Fatal(err)
		}
		k.l = append(k.l, cadena.Anuncio{Accion: c, ID: id, Cuando: cuando})
	}
	mira := func(que string) {
		t.Helper()
		if l, err := s.vetadas(t.Context()); err != nil || len(l) != 1 || l[strings.Repeat("1", 64)].Numero != 1 {
			t.Errorf("%s: %v %v", que, l, err)
		}
	}
	mira("contesta")
	k.falla = errors.New("caída")
	mira("no contesta")
	s.memoria = memoria{}
	mira("no contesta, y se ha apagado y encendido")
}
