package asiento

import (
	"bytes"
	"context"
	"encoding/hex"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro/redfalsa"
)

func (b *banco) comprobador(puestos ...string) *Comprobador {
	if len(puestos) == 0 {
		for i := range b.srv {
			puestos = append(puestos, b.srv[i].URL)
		}
	}
	return &Comprobador{Reglas: b.r.Reglas, Cadena: b.mem, Azar: b.azar, Puestos: puestos, HTTP: http.DefaultClient, Aviso: func(s string) { b.t.Log(s) }}
}

func TestComprobarDesdeFuera(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(4)
	ctx := context.Background()
	b.epoca(0, nodos)
	b.pasos(2, 2*time.Second)
	r, err := b.comprobador().Epoca(ctx, 0)
	if err != nil || r.Coincide || r.Estado != CompAbierta || r.Cuentas.Puntos == 0 {
		t.Fatalf("%v %+v", err, r)
	}
	e := b.proxima()
	b.epoca(e, nodos)
	b.madurar(0)
	for range 60 {
		b.pasos(1, time.Second)
		if p, _ := b.mem.Pendiente(ctx); p.Hay {
			break
		}
	}
	if r, err = b.comprobador().Epoca(ctx, 0); err != nil || !r.Coincide || r.Estado != CompPendiente {
		t.Fatalf("%v %+v", err, r)
	}
	b.hastaPagada(0, 60)
	b.madurar(e)
	b.hastaPagada(e, 120)
	for _, x := range []uint32{0, e} { // también una época ya pagada hace tiempo: el presupuesto era otro
		if r, err = b.comprobador().Epoca(ctx, x); err != nil || !r.Coincide || r.Estado != CompPagada || len(r.Avisos) != 0 {
			t.Fatalf("época %d: %v %+v", x, err, r)
		}
		_, texto := b.get(3, "/v1/epocas/"+itoa(x)+"/resumen")
		if !bytes.Equal(texto, r.Cuentas.Resumen) {
			t.Fatal("el texto rehecho debe ser igual letra por letra al de los puestos")
		}
	}
	// Una época en la que nadie trabajó: se cerró igual, sin pagar a nadie.
	if r, err = b.comprobador().Epoca(ctx, 1); err != nil || !r.Coincide || r.Estado != CompPagada || !strings.Contains(r.Detalle, "no cobró nadie y así debía ser") {
		t.Fatalf("%v %+v", err, r)
	}
	// Un puesto que esconde la mitad: solo con él no coincide; con los demás se nota lo que falta.
	h := *b.mano[0].Load()
	tramposo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasSuffix(q.URL.Path, "/paquete") {
			q.Header.Del("Accept-Encoding")
			x := &recogida{cab: http.Header{}}
			h.ServeHTTP(x, q)
			l := bytes.SplitAfter(x.b.Bytes(), []byte("\n"))
			w.Write(bytes.Join(l[:len(l)/2], nil))
			return
		}
		if strings.HasSuffix(q.URL.Path, "/propuesta") {
			w.WriteHeader(404)
			return
		}
		h.ServeHTTP(w, q)
	}))
	defer tramposo.Close()
	solo := b.comprobador(tramposo.URL)
	if r, err = solo.Epoca(ctx, 0); err != nil || r.Coincide {
		t.Fatalf("%v %+v", err, r)
	}
	if r, err = b.comprobador(tramposo.URL, b.srv[5].URL).Epoca(ctx, 0); err != nil || !r.Coincide || len(r.Avisos) == 0 {
		t.Fatalf("%v %+v", err, r)
	}
	// Un puesto que cambia las fichas de un recibo: la firma ya no vale y se dice.
	falsea := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasSuffix(q.URL.Path, "/paquete") {
			q.Header.Del("Accept-Encoding")
			x := &recogida{cab: http.Header{}}
			h.ServeHTTP(x, q)
			w.Write(bytes.Replace(x.b.Bytes(), []byte(`"t":"recibo","c":"eyJ2Ijox`), []byte(`"t":"recibo","c":"eyJ2IjoY`), 2))
			return
		}
		h.ServeHTTP(w, q)
	}))
	defer falsea.Close()
	if r, err = b.comprobador(falsea.URL, b.srv[5].URL).Epoca(ctx, 0); err != nil || !r.Coincide || len(r.Avisos) == 0 {
		t.Fatalf("%v %+v", err, r)
	}
	if _, err = b.comprobador("http://127.0.0.1:1").Epoca(ctx, 0); err == nil {
		t.Fatal("sin puestos no se puede decir que coincide")
	}
}

func itoa(n uint32) string { return big.NewInt(int64(n)).String() }

// Seis claves robadas publican y finalizan unas cuentas falsas sin que ningún puesto honrado esté
// encendido. Cualquiera lo descubre después.
func TestComprobarDescubreUnPagoFalso(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.pasos(3, 2*time.Second)
	b.madurar(0)
	ctx := context.Background()
	a := b.as[0]
	k, err := a.calcularMias(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Se quedan con los trabajos de los demás: mismas cantidades, otra cuenta.
	falso := informeDe(k.Cuentas, false)
	falso.Raiz = [32]byte{9}
	h, _ := b.mem.ResumenInforme(ctx, falso)
	var f [9][]byte
	for i := range 6 {
		f[i], _ = cadena.FirmarResumen(b.r.Puestos[i], h)
	}
	if _, err := b.mem.Publicar(ctx, falso, f); err != nil {
		t.Fatal(err)
	}
	b.reloj.mas(time.Duration(4*b.r.Red.Perfil.Dia) * time.Second)
	if _, err := b.mem.Finalizar(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := b.comprobador().Epoca(ctx, 0)
	if err != nil || r.Coincide || r.Estado != CompPagada || !strings.Contains(r.Detalle, "NO sale") {
		t.Fatalf("%v %+v", err, r)
	}
	if hex.EncodeToString(r.EnCadena[:1]) != "09" {
		t.Fatal("raíz")
	}
	// Tener otra lista de árbitros no lo disculpa.
	c := b.comprobador()
	c.Reglas = b.conArbitros()
	if r, err = c.Epoca(ctx, 0); err != nil || r.Coincide || len(r.OtraLista) != 0 || !strings.Contains(r.Detalle, "NO sale") {
		t.Fatalf("%v %+v", err, r)
	}
}

var _ = redfalsa.Dir
