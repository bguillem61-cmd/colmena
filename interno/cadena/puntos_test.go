package cadena

// Puntos de acceso que mienten, se caen o van atrasados.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

// espejo pasa las preguntas a anvil y puede cambiar las respuestas.
type espejo struct {
	srv     *httptest.Server
	cambiar func(metodo string, r json.RawMessage) json.RawMessage
	caido   atomic.Bool
	lento   atomic.Int64 // milisegundos
	veces   atomic.Int64
}

func nuevoEspejo(t testing.TB, destino string, cambiar func(string, json.RawMessage) json.RawMessage) *espejo {
	e := &espejo{cambiar: cambiar}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.veces.Add(1)
		if e.caido.Load() {
			http.Error(w, "fuera de servicio", http.StatusServiceUnavailable)
			return
		}
		time.Sleep(time.Duration(e.lento.Load()) * time.Millisecond)
		b, _ := io.ReadAll(r.Body)
		resp, err := http.Post(destino, "application/json", bytes.NewReader(b))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		sal, _ := io.ReadAll(resp.Body)
		var q struct {
			Method string `json:"method"`
		}
		json.Unmarshal(b, &q)
		var x map[string]json.RawMessage
		if e.cambiar != nil && json.Unmarshal(sal, &x) == nil {
			if n := e.cambiar(q.Method, x["result"]); n != nil {
				x["result"] = n
				delete(x, "error")
				sal, _ = json.Marshal(x)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(sal)
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *espejo) url() string { return e.srv.URL }

// mentir da respuestas falsas pero bien escritas para todo lo que usa este paquete.
func mentir(metodo string, r json.RawMessage) json.RawMessage {
	switch metodo {
	case "eth_call":
		var h hexutil.Bytes
		if json.Unmarshal(r, &h) != nil || len(h) == 0 {
			return json.RawMessage(`"0x` + strings.Repeat("0", 63) + `1"`)
		}
		h[len(h)-1] ^= 1
		b, _ := json.Marshal(h)
		return b
	case "eth_getBlockByNumber":
		var x map[string]any
		json.Unmarshal(r, &x)
		x["timestamp"], x["number"] = "0x7fffffff", "0x7fffffff"
		x["baseFeePerGas"] = "0x2386f26fc10000"
		b, _ := json.Marshal(x)
		return b
	case "eth_getTransactionCount":
		return json.RawMessage(`"0x99"`)
	case "eth_estimateGas":
		return json.RawMessage(`"0x1"`)
	case "eth_getBalance":
		return json.RawMessage(`"0x0"`)
	case "eth_getCode":
		return json.RawMessage(`"0x"`)
	case "eth_maxPriorityFeePerGas":
		return json.RawMessage(`"0x8ac7230489e80000"`)
	case "eth_getTransactionReceipt":
		var x map[string]any
		if json.Unmarshal(r, &x) != nil || x == nil {
			return nil
		}
		x["status"], x["contractAddress"] = "0x0", "0x00000000000000000000000000000000000000ff"
		b, _ := json.Marshal(x)
		return b
	}
	return nil
}

// todasLasLecturas llama a todas las funciones de Lector.
func todasLasLecturas(t testing.TB, c Cadena, cuenta common.Address) map[string]any {
	t.Helper()
	ctx, r := context.Background(), map[string]any{}
	guarda := func(n string, v any, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		r[n] = fmt.Sprintf("%+v", v)
	}
	v1, err := c.Ahora(ctx)
	guarda("Ahora", v1, err)
	v2, err := c.Genesis(ctx)
	guarda("Genesis", v2, err)
	v3, err := c.Dia(ctx)
	guarda("Dia", v3, err)
	v4, err := c.Presupuesto(ctx, 3)
	guarda("Presupuesto", v4, err)
	v5, err := c.ProximaEpoca(ctx)
	guarda("ProximaEpoca", v5, err)
	v6, err := c.Pendiente(ctx)
	guarda("Pendiente", v6, err)
	hay, e, err := c.UltimaFinalizada(ctx)
	guarda("UltimaFinalizada", []any{hay, e}, err)
	v7, err := c.Raiz(ctx, 0)
	guarda("Raiz", v7, err)
	v8, err := c.Vetos(ctx, 0)
	guarda("Vetos", v8, err)
	v9, err := c.Disponible(ctx)
	guarda("Disponible", v9, err)
	v10, err := c.QuemaDe(ctx, 0, big.NewInt(1000))
	guarda("QuemaDe", v10, err)
	v17, err := c.AbiertaEn(ctx, v1)
	guarda("AbiertaEn", v17, err)
	v18, err := c.Aprobado(ctx, [32]byte{1})
	guarda("Aprobado", v18, err)
	v19, err := c.Acciones(ctx, 0)
	guarda("Acciones", v19, err)
	v11, err := c.Cargado(ctx, cuenta)
	guarda("Cargado", v11, err)
	v12, err := c.Asientos(ctx)
	guarda("Asientos", v12, err)
	v13, err := c.ResumenInforme(ctx, Informe{Epoca: 1, U: big.NewInt(1), Uso: big.NewInt(2)})
	guarda("ResumenInforme", v13, err)
	v14, err := c.Cobrada(ctx, 0, cuenta)
	guarda("Cobrada", v14, err)
	v15, err := c.Saldo(ctx, cuenta)
	guarda("Saldo", v15, err)
	v16, err := c.Moneda(ctx)
	guarda("Moneda", v16, err)
	return r
}

func TestUnMentirosoNoGana(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	_, cuenta := clave(t)
	u := PresupuestoDe(cero, 0)
	cobros := m.publicarYFinalizar(0, u, cero, cuenta)
	verdad := todasLasLecturas(t, m.c, cuenta)

	for puesto := range 3 { // el mentiroso puede ser el primero, el segundo o el tercero
		malo := nuevoEspejo(t, m.url, mentir)
		l := []string{nuevoEspejo(t, m.url, nil).url(), nuevoEspejo(t, m.url, nil).url()}
		l = append(l[:puesto], append([]string{malo.url()}, l[puesto:]...)...)
		otro := *m
		otro.red.RPC = l
		c := otro.abrir(m.servicio)
		if c.SoloUno() {
			t.Fatal("hay tres puntos")
		}
		for range 3 {
			if r := todasLasLecturas(t, c, cuenta); !reflect.DeepEqual(r, verdad) {
				t.Fatalf("puesto %d: el mentiroso ha cambiado algo:\n%v\n%v", puesto, r, verdad)
			}
		}
		pillado := false
		for _, p := range c.Puntos() {
			if "http://"+p.Nombre == malo.url() {
				pillado = p.Apartado
			} else if p.Apartado {
				t.Fatalf("se ha apartado a uno honrado: %+v", p)
			}
		}
		if !pillado {
			t.Fatalf("no se ha descubierto al mentiroso: %+v", c.Puntos())
		}
		if malo.veces.Load() == 0 {
			t.Fatal("el mentiroso no ha participado")
		}
		// También para escribir: ni el recibo falso, ni el gas, ni el número de orden cuelan.
		tx, err := c.Cobrar(context.Background(), cobros)
		if puesto == 0 {
			bien(t, tx, err)
			r, err := m.c.g.recibo(context.Background(), common.HexToHash(tx))
			if err != nil || !r.Bien {
				t.Fatal("la transacción no está dentro", err)
			}
			verdad = todasLasLecturas(t, m.c, cuenta)
		} else if tx != "" || err != nil {
			t.Fatal("ya estaba cobrado", tx, err)
		}
	}
}

func TestDosMentirososDistintos(t *testing.T) {
	// Sin mayoría no se acepta nada: mejor un error que un dato falso.
	m := nuevoMundo(t, perfilPrueba)
	otroMentir := func(metodo string, r json.RawMessage) json.RawMessage {
		if metodo == "eth_call" {
			return json.RawMessage(`"0x` + strings.Repeat("0", 62) + `77"`)
		}
		return nil
	}
	m.red.RPC = []string{m.url, nuevoEspejo(t, m.url, func(me string, r json.RawMessage) json.RawMessage {
		if me == "eth_call" {
			return mentir(me, r)
		}
		return nil
	}).url(), nuevoEspejo(t, m.url, otroMentir).url()}
	_, err := Abrir(context.Background(), m.red, nil)
	esperaError(t, err, ErrSinMayoria)
	t.Log(err)
}

func TestCabezaAtrasadaOAdelantada(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	verdad := m.hora()
	for nombre, valor := range map[string]string{"atrasado": "0x1", "adelantado": "0x7fffffff"} {
		malo := nuevoEspejo(t, m.url, func(metodo string, r json.RawMessage) json.RawMessage {
			if metodo != "eth_getBlockByNumber" {
				return nil
			}
			var x map[string]any
			json.Unmarshal(r, &x)
			x["timestamp"], x["number"] = valor, valor
			b, _ := json.Marshal(x)
			return b
		})
		malo.lento.Store(0)
		m.red.RPC = []string{malo.url(), m.url, nuevoEspejo(t, m.url, nil).url()}
		c := m.abrir(nil)
		if h, err := c.Ahora(context.Background()); err != nil || h != verdad {
			t.Fatalf("%s: hora %d, debía ser %d (%v)", nombre, h, verdad, err)
		}
		// Con uno de los honrados caído ya no se puede saber quién dice la verdad.
		caido := nuevoEspejo(t, m.url, nil)
		caido.caido.Store(true)
		m.red.RPC = []string{malo.url(), m.url, caido.url()}
		ctx, fin := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := Abrir(ctx, m.red, nil)
		fin()
		if err == nil {
			t.Fatalf("%s: se ha creído a uno solo", nombre)
		}
		t.Logf("%s con otro caído: %v", nombre, err)
	}
}

func TestUnoCaido(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	a, b, c := nuevoEspejo(t, m.url, nil), nuevoEspejo(t, m.url, nil), nuevoEspejo(t, m.url, nil)
	m.red.RPC = []string{a.url(), b.url(), c.url()}
	x := m.abrir(m.servicio)
	a.caido.Store(true)
	t0 := time.Now()
	for range 5 {
		if _, err := x.Presupuesto(context.Background(), 1); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(t0); d > 4*time.Second {
		t.Fatalf("con uno caído tarda demasiado: %s", d)
	}
	tx, err := x.mandar(context.Background(), cBoveda, "anotar")
	bien(t, tx, err)
	// Uno colgado: se nota una vez como mucho y después ya no retrasa nada.
	a.caido.Store(false)
	b.lento.Store(5000)
	for range 3 { // da tiempo a que se vuelva a preguntar a todos
		_, err = x.Presupuesto(context.Background(), 1)
		debe(t, err)
	}
	t0 = time.Now()
	for range 10 {
		_, err = x.Presupuesto(context.Background(), 1)
		debe(t, err)
	}
	if d := time.Since(t0); d > 2500*time.Millisecond {
		t.Fatalf("uno colgado retrasa a todos: diez consultas en %s (%+v)", d, x.Puntos())
	}
}

func TestTodosCaidos(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	var l []*espejo
	m.red.RPC = nil
	for range 3 {
		e := nuevoEspejo(t, m.url, nil)
		l = append(l, e)
		m.red.RPC = append(m.red.RPC, e.url())
	}
	c := m.abrir(m.servicio)
	for _, e := range l {
		e.caido.Store(true)
	}
	t0 := time.Now()
	_, err := c.Pendiente(context.Background())
	esperaError(t, err, ErrNadieResponde)
	t.Logf("en %s: %v", time.Since(t0).Round(time.Millisecond), err)
	if time.Since(t0) > 10*time.Second {
		t.Fatal("tarda demasiado en decirlo")
	}
	if _, err := c.Finalizar(context.Background()); !errors.Is(err, ErrNadieResponde) {
		t.Fatal(err)
	}
	if _, err := Abrir(context.Background(), m.red, nil); !errors.Is(err, ErrNadieResponde) {
		t.Fatal(err)
	}
	// Cuando vuelven, todo sigue sin reiniciar nada.
	for _, e := range l {
		e.caido.Store(false)
	}
	_, err = c.Pendiente(context.Background())
	debe(t, err)
}

func TestMismoServidorCuentaUnaVez(t *testing.T) {
	g, err := nuevoGrupo([]string{"https://uno.ejemplo/rpc", "https://UNO.ejemplo/otra", "https://dos.ejemplo"}, 42161)
	debe(t, err)
	if len(g.puntos) != 2 || g.q != 2 {
		t.Fatalf("puntos %d, mayoría %d", len(g.puntos), g.q)
	}
	for _, mala := range [][]string{nil, {"ws://uno.ejemplo"}, {"hola"}, {"https://"}} {
		if _, err := nuevoGrupo(mala, 42161); err == nil {
			t.Errorf("%q se ha aceptado", mala)
		}
	}
	// La clave privada de una dirección nunca sale en un error.
	g, err = nuevoGrupo([]string{"http://127.0.0.1:1/clave-secreta-123"}, 42161)
	debe(t, err)
	_, err = g.numeroQ(context.Background(), "eth_blockNumber")
	if err == nil || strings.Contains(err.Error(), "secreta") {
		t.Fatalf("el error enseña la dirección completa: %v", err)
	}
	t.Log(err)
}
