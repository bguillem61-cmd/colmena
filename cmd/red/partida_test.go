package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
	"colmena/interno/examenes"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// da esos ficheros: una puerta por /v1/ficheros/ y cualquier otro sitio por donde se diga.
func da(l map[string][]byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, hay := l[strings.TrimPrefix(r.URL.Path, "/v1/ficheros/")]
		if !hay {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(b))
	})
}

// laQueParte es una aspirante que parte de algo ya aprendido, publicado en un sitio cualquiera de internet.
func laQueParte(t *testing.T) (a aspirantes.Aspirante, partida []byte, publicada *httptest.Server) {
	partida = bytes.Repeat([]byte("lo que ya sabía "), 100_000) // 1,7 MB: de los que se bajan al disco
	publicada = httptest.NewTLSServer(da(map[string][]byte{"/partida": partida, "/otra": []byte("no es esto")}))
	t.Cleanup(publicada.Close)
	a = falsa.IA("con algo ya aprendido")
	a.ParteDe, a.Fuentes = sobre.ID(partida), []string{publicada.URL + "/no-esta", publicada.URL + "/otra", publicada.URL + "/partida"}
	if _, err := aspirantes.Leer(a.Fichero()); err != nil {
		t.Fatal(err)
	}
	return a, partida, publicada
}

// Visto el 1 de enero de 2027 en una red de prueba: quien examina solo preguntaba a las puertas, y en una red nueva lo que ya sabía una aspirante no lo tiene ninguna. A una así no se la podía examinar nunca: ni nota, ni pago, ni
// relevo. Este ordenador nunca le ha enseñado.
func TestQuienExaminaBuscaDondeDiceLaAspirante(t *testing.T) {
	a, partida, publicada := laQueParte(t)
	ficha, sabe := []byte(`{"v":1}`), []byte("lo que ha aprendido en su carrera")
	puerta := httptest.NewServer(da(map[string][]byte{sobre.ID(ficha): ficha, sobre.ID(sabe): sabe, a.ID(): a.Fichero()}))
	defer puerta.Close()
	x := nuevaEscuela(t)
	ana := x.alumno(t, "ana")
	ana.red.Manifiesto, ana.red.Perfil.Nombre = sobre.ID(ficha), "local"
	ana.traer = &vigencias.Bajadas{HTTP: publicada.Client(), Puertas: func() []string { return []string{puerta.URL} }, Dir: t.TempDir(), Vive: t.Context()}
	e := x.e
	e.Aspirante, e.Antes, e.Despues, e.Usa, e.DeLaRed, e.PartidaEs = a.ID(), a.ParteDe, sobre.ID(sabe), "", "", ""
	q := &ensenar.Examen{Semana: 4, Aspirante: a.ID()}
	listo := func(e examenes.Encargo) (ya bool, va string) {
		ana.deOtras = map[string]examenes.Encargo{deOtra(4, a.ID()): e}
		for ini := time.Now(); !ya && time.Since(ini) < 5*time.Second; time.Sleep(20 * time.Millisecond) {
			if ya, va = ana.Listo(t.Context(), q); strings.Contains(va, "nadie da") {
				break
			}
		}
		return ya, va
	}
	if ya, va := listo(e); !ya {
		t.Fatalf("no consigue lo que hay que examinar: %s", va)
	}
	puerta.Close()
	publicada.Close()
	if b, err := ana.traer.DeCualquiera(t.Context(), a.ParteDe, ""); err != nil || !bytes.Equal(b, partida) {
		t.Error("lo que ha bajado no es lo que sabía: ", err)
	}
	// Lo demás del examen, solo de las puertas: donde dice la aspirante no se busca nada que no sea eso.
	e.Despues = sobre.ID([]byte("otra cosa"))
	for _, sha := range []string{e.Despues, e.Aspirante} {
		if l := ana.sitios(t.Context(), e, sha); len(l) != 1 || !strings.HasPrefix(l[0], puerta.URL) {
			t.Errorf("para %.8s busca en %v", sha, l)
		}
	}
}

// Y el servidor de un puesto sabe qué tiene que traer: lo de las que se examinan y parten de algo que no tiene nadie más.
func TestQuePartidasTraeUnPuesto(t *testing.T) {
	a, _, _ := laQueParte(t)
	for _, x := range []struct {
		que, antes, partidaEs string
		trae                  bool
	}{
		{"parte de lo que dice su fichero", a.ParteDe, "", true},
		{"es lo mismo que usa la red: ya lo da la puerta", a.ParteDe, "red", false},
		{"el examen dice otra cosa", sobre.ID([]byte("otra")), "", false},
	} {
		b := nuevoTribunal(t, 600)
		s := b.g[0].s
		s.traer = func(_ context.Context, sha, _ string) ([]byte, error) {
			if sha == a.ID() {
				return a.Fichero(), nil
			}
			return nil, errors.New("no está")
		}
		if l := s.partidas(); len(l) != 0 {
			t.Errorf("sin ninguna aspirante trae %v", l)
		}
		e := b.e
		e.Carrera, e.Despues, e.Aspirante, e.Antes, e.PartidaEs = strings.Repeat("8", 64), strings.Repeat("3", 64), a.ID(), x.antes, x.partidaEs
		if err := s.examenes.Para(a.ID()).Poner(e, sha256.Sum256([]byte("azar")), nil, map[common.Address]int64{common.HexToAddress(cuentaDe("equipo0")): 1}); err != nil {
			t.Fatal(err)
		}
		if l := s.partidas(); (len(l) == 1 && slices.Equal(l[a.ParteDe], a.Fuentes)) != x.trae || !x.trae && len(l) != 0 {
			t.Errorf("%s: trae %v", x.que, l)
		}
	}
}
