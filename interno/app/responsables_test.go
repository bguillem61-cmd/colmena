package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/contestadores"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

// La página ve quién contesta, también quien no está en red.json, y la persona elige con un clic. Solo se firma un pago para un equipo que
// se ha anunciado de verdad.
func TestElegirQuienContesta(t *testing.T) {
	k, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	x, _ := cifrado.NuevaClave()
	ana := strings.ToLower(crypto.PubkeyToAddress(k.PublicKey).Hex())
	g := &pagosDePrueba{}
	var puerta *httptest.Server
	poner := func(c *Config, _ *montaje) {
		c.Red.Perfil.Nombre = "local" // la puerta de esta prueba vive en este ordenador
		c.Red.Contratos.Liquidador = "0x00000000000000000000000000000000000000aa"
		if puerta == nil {
			s, err := contestadores.Firmar(k, *c.Red, tipos.Contestador{ClaveX: sobre.B64.EncodeToString(x.PublicKey().Bytes()), Responsable: "Taller de Ana", Contacto: "ana@example.org", Pais: "FR"}, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			puerta = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(contestadores.Respuesta{Contestadores: []contestadores.Vista{{Nodo: ana, Sobre: &s, EnLinea: true, Desde: time.Now().UnixMilli()}}})
			}))
		}
		red := *c.Red
		red.Puertas = []string{puerta.URL}
		c.Guia = contestadores.NuevaGuia(contestadores.ConfigGuia{Red: red, Datos: c.Dir})
		c.Pagos = g
	}
	dir := t.TempDir()
	m := montar(t, dir, poner)
	defer puerta.Close()
	if !slices.Contains(m.estado().Funciones, "responsables") {
		t.Fatal("no lo anuncia")
	}
	ver := func() (v contestadores.VistaGuia) {
		t.Helper()
		if err := m.pag.json(context.Background(), http.MethodGet, "/local/responsables", "", &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := ver()
	if v.Elegido != nil || len(v.Responsables) != 1 || v.Responsables[0].Nombre != "Taller de Ana" || !v.Responsables[0].EnLinea || v.Responsables[0].Son[0].Nodo != ana || !slices.Equal(v.Responsables[0].Son[0].Puertas, []string{puerta.URL}) {
		t.Fatalf("%+v", v)
	}
	if s := m.orden("/local/responsable", `{"id":"0x00"}`, nil); !strings.Contains(s, "409") {
		t.Fatal(s)
	}
	if s := m.orden("/local/responsable", `{"id":"`+v.Responsables[0].ID+`"}`, nil); s != "" {
		t.Fatal(s)
	}
	m.manda("/local/ajustes", `{"usar_monedas":true}`)
	paga := func(n int, nodo string) string {
		return m.orden("/local/cartera/paga", fmt.Sprintf(`{"id":"%064x","nodo":"%s"}`, n, nodo), nil)
	}
	if s := paga(1, ana); s != "" {
		t.Fatal(s)
	}
	if s := paga(2, "0x00000000000000000000000000000000000000e2"); !strings.Contains(s, "400") {
		t.Fatal(s)
	}
	// Al volver a abrir el programa sigue elegida, y se puede olvidar.
	m.cerrar()
	m = montar(t, dir, poner)
	if v := ver(); v.Elegido == nil || v.Elegido.Nombre != "Taller de Ana" || !v.Responsables[0].Elegido {
		t.Fatalf("%+v", v)
	}
	if s := m.orden("/local/responsable", `{"id":""}`, nil); s != "" || ver().Elegido != nil {
		t.Fatal(s)
	}
}
