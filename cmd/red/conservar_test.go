package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/puerta/enlace"
)

type cadenaPagada [32]byte

func (cadenaPagada) ProximaEpoca(context.Context) (uint32, error)     { return 1, nil }
func (c cadenaPagada) Raiz(context.Context, uint32) ([32]byte, error) { return c, nil }

// Una puerta sin puestos, o quien solo enseña, guarda las cuentas pagadas mientras alguien las da. Si después se pierden, se las devuelve a los puestos nuevos.
func TestCualquieraConservaLasCuentas(t *testing.T) {
	r := redfalsa.Nueva(redfalsa.Opciones{Semilla: "conservar"})
	k, err := r.Reglas.Cerrar(libro.Entrada{Azar: r.Azar, Presupuesto: big.NewInt(1000)})
	if err != nil {
		t.Fatal(err)
	}
	var m sync.Mutex
	cola, devuelta, pedidas := string(libro.Cola(k.Resumen)), "", 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		m.Lock()
		defer m.Unlock()
		switch {
		case q.URL.Path == "/v1/colas":
			n := 9
			if cola == "" && devuelta == "" {
				n = 0
			}
			json.NewEncoder(w).Encode(enlace.ColasDeTodos{Puestos: 9, Epocas: map[uint32]int{0: n}})
		case q.Method == http.MethodPost:
			var x enlace.ConCola
			b := json.NewDecoder(q.Body).Decode(&x)
			if devuelta = x.Cola; b != nil {
				devuelta = fmt.Sprint(b)
			}
			w.Write([]byte("{}"))
		case cola == "":
			http.Error(w, "{}", http.StatusNotFound)
		default:
			pedidas++
			json.NewEncoder(w).Encode(enlace.ConCola{Cola: cola})
		}
	}))
	defer s.Close()
	red := r.Red
	red.Perfil.Dia, red.Contratos.Liquidador = 1, r.Reglas.TextoRed()
	ctx, parar := context.WithCancel(t.Context())
	defer parar()
	dadas := make(chan int, 9)
	go conservar(ctx, t.TempDir(), red, cadenaPagada(k.Raiz), enlace.NuevoHTTP(true), func() []string { return []string{s.URL} }, func(n int) { dadas <- n })
	for i := 0; ; i++ {
		m.Lock()
		if pedidas > 0 {
			cola = "" // desaparecen los nueve puestos con lo suyo
		}
		listo := cola == ""
		m.Unlock()
		if listo {
			break
		}
		if i > 200 {
			t.Fatal("no las ha pedido")
		}
		time.Sleep(50 * time.Millisecond)
	}
	select {
	case n := <-dadas:
		m.Lock()
		defer m.Unlock()
		if n != 1 || devuelta != string(libro.Cola(k.Resumen)) {
			t.Fatalf("%d %.200q", n, devuelta)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no se las ha devuelto a los puestos nuevos")
	}
}
