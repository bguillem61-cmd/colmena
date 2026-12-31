package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"colmena/interno/contestadores"
)

// Quien enseña o lleva una mesa aprende qué otras puertas hay mientras las de siempre contestan. Si después se apagan todas a la vez, sabe por dónde seguir, aunque las otras no estén en la cadena.
func TestSeAprendenPuertasMientrasTodoVaBien(t *testing.T) {
	puerta := func(otras ...string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/contestadores" {
				http.NotFound(w, r)
				return
			}
			json.NewEncoder(w).Encode(contestadores.Respuesta{Contestadores: []contestadores.Vista{}, Puertas: append([]string{}, otras...)})
		}))
		t.Cleanup(s.Close)
		return s
	}
	deFuera := puerta()
	nuestra := puerta(deFuera.URL)
	red := nuevoTribunal(t, 600).red
	red.Perfil.Nombre, red.Puertas = "local", []string{nuestra.URL}
	dir := t.TempDir()
	g := guiaDe(red, dir, slog.New(slog.DiscardHandler))
	if slices.Contains(algunas(g), deFuera.URL) {
		t.Fatal("la conocía ya")
	}
	ctx, fin := context.WithCancel(t.Context())
	acaba := make(chan struct{})
	go func() { aprenderPuertas(ctx, g); close(acaba) }()
	for i := 0; !slices.Contains(algunas(g), deFuera.URL); i++ {
		if i > 300 {
			t.Fatal("no aprende la puerta de fuera: ", algunas(g))
		}
		time.Sleep(10 * time.Millisecond)
	}
	fin()
	select {
	case <-acaba:
	case <-time.After(5 * time.Second):
		t.Fatal("no se para")
	}
	nuestra.Close()
	b, _, err := buscadorDe(&red, nil, nil, g)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(b.Puertas(), deFuera.URL) {
		t.Error("sin la nuestra no pregunta a la de fuera: ", b.Puertas())
	}
}

// Una puerta que en el Registro no ve a nadie más que a sí misma vuelve a mirar enseguida, y no una hora después.
func TestUnaPuertaSolaVuelveAMirarPronto(t *testing.T) {
	const yo = "a.ejemplo.org"
	for _, x := range []struct {
		l    []string
		yo   string
		toca time.Duration
	}{{nil, yo, 2 * time.Minute}, {nil, "", 2 * time.Minute}, {[]string{"https://" + yo}, yo, 2 * time.Minute}, {[]string{"https://" + yo, "https://b.ejemplo.org"}, yo, time.Hour}, {[]string{"https://b.ejemplo.org"}, "", time.Hour}} {
		if n := cadaRegistro(x.l, x.yo, false); n != x.toca {
			t.Errorf("con %v, siendo %q, mira cada %v y tocaba %v", x.l, x.yo, n, x.toca)
		}
	}
}
