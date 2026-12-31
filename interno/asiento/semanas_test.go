package asiento

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// --- El candado: lo gastado mientras la moneda está cerrada ---

// Lo que cuenta es cómo estaba la moneda al terminar la época, aunque sus cuentas se hagan con la moneda ya abierta. Lo gastado en
// una cerrada se destruye entero y nadie lo cobra; si no, las hojas sumarían más que el bote y los últimos no cobrarían nunca.
func TestCandado(t *testing.T) {
	b := nuevoBanco(t, func(o *redfalsa.Opciones, b *banco) { o.Fin, b.cerrada = 0, 365 })
	ctx, g := context.Background(), b.r.Reglas
	nodos := b.conMonedas(3)
	paga, contesta := nodos[0], nodos[1]
	b.cargarA(paga, 3000)
	uno := b.proxima()
	gastar := func(e uint32, fichas int64) {
		desde, _ := g.Turnos(e)
		b.reloj.en(g.InicioTurno(desde)+3, 0)
		if f := b.entregar(b.valeDe(paga, contesta, desde, int(e), fichas)); len(f.Acuses) != 9 {
			t.Fatalf("época %d: %d acuses", e, len(f.Acuses))
		}
		b.epoca(e, nodos)
	}
	// La empresa la abre cuando la segunda época acaba de empezar: la segunda termina unos segundos antes de que se abra, y la
	// tercera, ya abierta.
	gastar(uno, 700)
	b.reloj.en(g.InicioEpoca(uno+1)+1, 0)
	if _, err := b.mem.Como(common.HexToAddress("0xe0")).AdelantarApertura(ctx); err != nil {
		t.Fatal(err)
	}
	gastar(uno+1, 800)
	gastar(uno+2, 900)
	b.madurar(uno + 2)
	b.hastaPagada(uno+2, 400)
	quemado := new(big.Int)
	for e, x := range map[uint32]struct{ gastado, paraQuien int64 }{uno: {700, 0}, uno + 1: {800, 0}, uno + 2: {900, 630}} {
		r := b.iguales(e)
		if r.Uso.Cmp(fichas(x.gastado)) != 0 || len(r.Pagos) != 3 {
			t.Fatalf("época %d: uso %s, %d pagos", e, r.Uso, len(r.Pagos))
		}
		quema, err := b.mem.QuemaDe(ctx, e, r.Uso)
		if err != nil || quema.Cmp(fichas(x.gastado-x.paraQuien)) != 0 {
			t.Fatalf("época %d: la Caja destruye %s (%v)", e, quema, err)
		}
		quemado.Add(quemado, quema)
		for _, p := range r.Pagos {
			quiero := new(big.Int)
			if p.Cuenta == contesta.DirCuenta() {
				quiero = fichas(x.paraQuien)
			}
			if si, err := b.mem.Cobrada(ctx, e, p.Cuenta); p.Uso.Cmp(quiero) != 0 || err != nil || !si {
				t.Fatalf("época %d: a %s le tocan %s por contestar y debían ser %s; cobrada %v", e, p.Cuenta, p.Uso, quiero, si)
			}
		}
		if v, err := b.comprobador().Epoca(ctx, e); err != nil || !v.Coincide {
			t.Fatalf("%v %+v", err, v)
		}
	}
	// Han cobrado todos: en la Caja queda justo lo recargado sin gastar, y no hay nada comprometido.
	m, _ := b.mem.Moneda(ctx)
	libre, _ := b.mem.Disponible(ctx)
	if m.Caja.Cmp(fichas(600)) != 0 || libre.Cmp(m.Caja) != 0 || new(big.Int).Sub(m.Creadas, m.EnCirculacion).Cmp(quemado) != 0 {
		t.Fatalf("en la Caja hay %s y libres %s; destruido %s, debía ser %s", m.Caja, libre, new(big.Int).Sub(m.Creadas, m.EnCirculacion), quemado)
	}
}

// otraCaja destruye de lo gastado en la época 0 una unidad más de lo que dicen las reglas.
type otraCaja struct{ cadena.Cadena }

func (c otraCaja) QuemaDe(ctx context.Context, e uint32, uso *big.Int) (*big.Int, error) {
	n, err := c.Cadena.QuemaDe(ctx, e, uso)
	if e == 0 && err == nil {
		n = new(big.Int).Add(n, big.NewInt(1))
	}
	return n, err
}

// Si los pagos no suman justo lo que apartaría la Caja, un puesto no firma nada, ni lo suyo ni lo de otro.
func TestNoFirmaLoQueNoSumaElBote(t *testing.T) {
	b := nuevoBanco(t)
	b.epoca(0, b.nodos(3))
	b.madurar(0)
	s := b.propuestaFalsa(0, 0, 0, func(*tipos.Propuesta) {})
	b.as[1].c.Cadena = otraCaja{b.as[1].c.Cadena}
	if _, err := b.as[1].calcularMias(context.Background(), 0); err == nil || !strings.Contains(err.Error(), "no suman lo que apartaría la Caja") {
		t.Fatal(err)
	}
	if c, x := b.post(1, "/v1/propuestas", cuerpoSobre{s}, nil); c != 503 || !strings.Contains(x.Detalle, "no suman") {
		t.Fatal(c, x)
	}
	if c, x := b.post(2, "/v1/propuestas", cuerpoSobre{s}, nil); c != 200 {
		t.Fatal("la propuesta era buena:", c, x)
	}
}

// --- El latido: toda semana madura se cierra ---

// Semanas enteras sin nadie. Cada una se cierra al madurar, en orden, con 20 unidades: así nunca hay un parón de 240 DIA ni semanas
// atrasadas que otro pueda crear después de golpe. Cuando vuelve la gente se paga como siempre.
func TestLatido(t *testing.T) {
	b := nuevoBanco(t)
	ctx := context.Background()
	const vacias = 5
	b.reloj.en(b.r.Reglas.InicioEpoca(0), 0)
	b.pasos(1, time.Second)
	for e := range uint32(vacias) {
		b.reloj.en(b.r.Reglas.Madura(e)-3, 0)
		b.pasos(1, 0)
		if p, _ := b.mem.Pendiente(ctx); p.Hay {
			t.Fatalf("la época %d se ha publicado antes de tiempo", p.Informe.Epoca)
		}
		b.madurar(e)
		b.hastaPagada(e, 60)
		if n, _ := b.mem.ProximaEpoca(ctx); n != e+1 {
			t.Fatalf("tras la %d va la %d", e, n)
		}
		if r := b.iguales(e); !r.Minimo() || r.Unidades.Int64() != 1 || len(r.Pagos) != 1 || sobre.Dir(r.Pagos[0].Cuenta) != b.r.Red.Contratos.Fondo {
			t.Fatalf("%+v", r)
		}
		if b.creadas().Int64() != 20*int64(e+1) {
			t.Fatalf("creadas %s", b.creadas())
		}
	}
	_, d := b.get(3, "/v1/epocas")
	var v struct{ Epocas []EpocaVista }
	if err := json.Unmarshal(d, &v); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(v.Epocas, func(x EpocaVista) bool { return x.Epoca == 2 })
	if x := v.Epocas[i]; x.Estado != "sin_informe" || x.U != "" || x.Cuentas != 0 || x.Motivo == "" {
		t.Fatalf("a la gente se le dice que no cobró nadie: %+v", x)
	}
	e := b.proxima()
	for i := range 3 {
		b.conAlta("vuelve"+itoa(uint32(i)), e)
	}
	nodos := []*redfalsa.Nodo{b.r.Nodo("vuelve0"), b.r.Nodo("vuelve1"), b.r.Nodo("vuelve2")}
	b.epoca(e, nodos)
	b.madurar(e)
	b.hastaPagada(e, 400)
	if r := b.iguales(e); r.Minimo() || len(r.Pagos) != 3 || r.Recibos != 21 {
		t.Fatalf("%+v", r)
	}
}

// Seis puestos han perdido los trabajos de una semana. Los tres que los tienen están apagados, o contestan pero no llegan a enseñar
// lo que anuncian. Los seis bastan para firmar, pero cerrarla sin pagar sería para siempre: esperan 7 DIA. Si los otros vuelven
// antes, se paga; si vuelven después, todavía lo frenan.
func TestNoSeCierraSinPagosSiFaltanDatos(t *testing.T) {
	for nombre, x := range map[string]struct{ tarde, mudos bool }{"vuelven a tiempo": {}, "vuelven con el informe ya publicado": {tarde: true}, "anuncian lo que no enseñan": {mudos: true}} {
		t.Run(nombre, func(t *testing.T) {
			b := nuevoBanco(t)
			ctx, dia := context.Background(), time.Duration(b.r.Red.Perfil.Dia)*time.Second
			nodos := b.nodos(3)
			desde, _ := b.r.Reglas.Turnos(0)
			for t := range uint64(3) { // poco trabajo: con mucho sin copiar ya se notaba
				b.turno(desde+t, nodos, 1)
			}
			b.pasos(2, time.Second)
			for i := range 6 {
				if n, err := b.as[i].alm.podarParte(0, 1<<20); err != nil || n == 0 {
					t.Fatal(n, err)
				}
			}
			encender := func(si bool) {
				for _, i := range []int{6, 7, 8} {
					if h := b.as[i].Rutas(); x.mudos && !si {
						mudo := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
							if strings.HasPrefix(r.URL.Path, "/v1/finales/") || strings.HasPrefix(r.URL.Path, "/v1/objetos/") {
								w.WriteHeader(http.StatusServiceUnavailable)
								return
							}
							h.ServeHTTP(w, r)
						}))
						b.mano[i].Store(&mudo)
					} else {
						b.mano[i].Store(&h)
						b.apagado[i].Store(!si)
					}
				}
			}
			encender(false)
			b.madurar(0)
			b.pasos(int(6*dia/(2*time.Second)), 2*time.Second)
			p, _ := b.mem.Pendiente(ctx)
			if v, _ := b.mem.Vetos(ctx, 0); p.Hay || v > 0 || b.creadas().Sign() != 0 {
				t.Fatalf("no ha esperado a los que faltan: publicado %v, %d vetos", p.Hay, v)
			}
			if l := js(b.as[0].Estado().Problemas); !strings.Contains(string(l), "puede que falten datos") {
				t.Fatalf("debe decir a qué espera: %s", l)
			}
			if x.tarde {
				for i := 0; ; i++ {
					if p, _ := b.mem.Pendiente(ctx); p.Hay {
						if p.Informe.U.Int64() != 1 {
							t.Fatal(p.Informe)
						}
						break
					}
					if i > 60 {
						t.Fatal("pasados 7 DIA bastan seis para cerrarla")
					}
					b.pasos(1, 2*time.Second)
				}
			}
			encender(true)
			b.hastaPagada(0, 100)
			if r := b.iguales(0); r.Minimo() || r.Recibos != 9 || len(r.Pagos) != 3 {
				t.Fatalf("%+v", r)
			}
			if v, _ := b.mem.Vetos(ctx, 0); (v > 0) != x.tarde {
				t.Fatalf("%d vetos", v)
			}
		})
	}
}

// A un puesto que ha perdido sus datos le piden que firme que no cobra nadie. Con lo que él tiene es verdad, pero antes de firmarlo
// mira lo que guardan los demás, y se niega.
func TestNoFirmaUnCierreSinPagosSinMirar(t *testing.T) {
	b := nuevoBanco(t)
	ctx := context.Background()
	b.epoca(0, b.nodos(3))
	b.madurar(0)
	a := b.as[4]
	if _, err := a.alm.podarParte(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	k, err := a.calcularMias(ctx, 0)
	if err != nil || k.Motivo == "" {
		t.Fatal(err, k)
	}
	s := redfalsa.Cerrar(b.r.Puestos[0], tipos.TPropuesta, tipos.Propuesta{V: 1, Red: b.r.Red.Contratos.Liquidador, Finales: k.ids, U: k.Unidades.String(), Uso: "0",
		Raiz: hex.EncodeToString(k.Raiz[:]), Datos: hex.EncodeToString(k.Datos[:])})
	if c, x := b.post(4, "/v1/propuestas", cuerpoSobre{s}, nil); c != 409 || x.Error != "faltan_finales" || len(x.IDs) == 0 || !strings.Contains(x.Detalle, "cobran 3 cuentas") {
		t.Fatal(c, x)
	}
	if ids, _ := a.alm.lista(bFinales, 0, 0, 1000); len(ids) < 21 {
		t.Fatal("y de paso ha recuperado los datos")
	}
}

// --- En orden, y sin saltarse nada antes de tiempo ---

// Los nueve puestos apagados 100 DIA. Al volver no dan nada por perdido: pagan todo lo atrasado, de la semana más antigua a la más nueva.
func TestTrasUnApagonLargo(t *testing.T) {
	b := nuevoBanco(t)
	ctx := context.Background()
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.epoca(2, nodos)
	b.reloj.en(b.r.Reglas.CuentasDesde(2)+100*b.r.Red.Perfil.Dia, 0)
	for e := range uint32(3) {
		b.hastaPagada(e, 60)
		if n, _ := b.mem.ProximaEpoca(ctx); n != e+1 {
			t.Fatalf("tras la %d va la %d", e, n)
		}
	}
	for e, recibos := range []int{21, 0, 21} {
		if r := b.iguales(uint32(e)); r.Recibos != recibos || r.Minimo() != (recibos == 0) {
			t.Fatalf("época %d: %+v", e, r)
		}
	}
}

// Los trabajos firmados se guardan 30 DIA desde que se cierra la semana, o uno si queda poco disco. Su resumen, siempre: también el de las semanas sin nadie.
func TestLosResumenesNoSeBorran(t *testing.T) {
	t.Run("con sitio", func(t *testing.T) { losResumenesNoSeBorran(t, false, 30, 32) })
	t.Run("con poco disco", func(t *testing.T) { losResumenesNoSeBorran(t, true, 1, 5) })
}

func losResumenesNoSeBorran(t *testing.T, poco bool, desde, hasta float64) {
	b := nuevoBanco(t)
	b.poco.Store(poco)
	dia := b.r.Red.Perfil.Dia
	b.epoca(0, b.nodos(3))
	b.madurar(1)
	b.alDia(2)
	cerrada, _, _ := b.as[0].alm.epoca(0)
	if quedan, _ := b.as[0].alm.lista(bFinales, 0, 0, 1000); len(quedan) < 21 && !poco {
		t.Fatal("la época 0 aún se puede rehacer entera")
	}
	for i := 0; ; i++ {
		b.pasos(1, time.Duration(dia/2)*time.Second)
		s, _, _ := b.as[0].alm.epoca(0)
		pasados := float64(b.reloj.ahora().UnixMilli()-cerrada.Ms) / 1000 / float64(dia)
		if s.Borrada && pasados < desde || !s.Borrada && pasados > hasta || s.Borrada && s.Estado != ePagada {
			t.Fatalf("borrada %v a los %.1f DIA", s.Borrada, pasados)
		}
		if s.Borrada {
			break
		}
	}
	b.pasos(20, time.Duration(dia/2)*time.Second)
	for i, a := range b.as {
		for e := range uint32(2) {
			if s, _, _ := a.alm.epoca(e); !s.Borrada {
				t.Fatalf("puesto %d, época %d: %+v", i+1, e, s)
			}
			if c, _ := b.get(i, "/v1/epocas/"+itoa(e)+"/resumen"); c != 200 {
				t.Fatalf("puesto %d: ha borrado el resumen de la época %d", i+1, e)
			}
		}
	}
}

// leerCuerpo da el cuerpo de una petición y lo deja como si no se hubiera leído.
func leerCuerpo(t testing.TB, r *http.Request) []byte {
	if r.Header.Get("Content-Encoding") == "gzip" {
		r.Header.Del("Content-Encoding")
		r.Body, _ = gzip.NewReader(r.Body)
	}
	c, err := io.ReadAll(r.Body)
	if err != nil {
		t.Error(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(c))
	return c
}

// Una época en la que nunca se juntan seis firmas no para la red para siempre: tras insistir 60 DIA se da por perdida y se sigue con
// la siguiente. Nadie veta ese salto, y cualquiera puede ver después que ahí había trabajo.
func TestUnaEpocaImposibleNoParaLaRed(t *testing.T) {
	b := nuevoBanco(t)
	ctx, dia := context.Background(), b.r.Red.Perfil.Dia
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.epoca(1, nodos)
	b.pasos(2, time.Second)
	for i, a := range b.as {
		h := a.Rutas()
		k := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/propuestas" {
				var x cuerpoSobre
				var p tipos.Propuesta
				if json.Unmarshal(leerCuerpo(t, r), &x) != nil {
					t.Error("la prueba no sabe leer la propuesta")
				} else if sobre.AbrirEn(x.Sobre, tipos.TPropuesta, &p); p.Epoca == 0 {
					w.WriteHeader(http.StatusConflict) // en esta, nadie está de acuerdo con nadie
					return
				}
			}
			h.ServeHTTP(w, r)
		}))
		b.mano[i].Store(&k)
	}
	b.madurar(0)
	cada := b.as[0].t.Intento
	b.pasos(int(50*time.Duration(dia)*time.Second/cada), cada)
	if p, _ := b.mem.Pendiente(ctx); p.Hay {
		t.Fatalf("se ha saltado la época 0 antes de insistir 60 DIA: publicada la %d", p.Informe.Epoca)
	}
	b.pasos(int(8*time.Duration(dia)*time.Second/cada), cada)
	b.hastaPagada(1, 200)
	if r := b.iguales(1); r.Recibos != 21 || r.Divisor != max(r.Puntos, b.r.Red.Perfil.MetaFichas) {
		t.Fatalf("%+v", r)
	}
	if v, _ := b.mem.Vetos(ctx, 1); v != 0 {
		t.Fatal("se ha vetado un salto que tocaba")
	}
	for i := range b.as {
		if s, _, _ := b.as[i].alm.epoca(0); s.Estado != eSaltada {
			t.Fatalf("puesto %d: %+v", i+1, s)
		}
	}
	if v, err := b.comprobador().Epoca(ctx, 0); err != nil || v.Coincide || v.Estado != CompSinInforme || !strings.Contains(v.Detalle, "3 cuentas tenían trabajo comprobado") {
		t.Fatalf("%v %+v", err, v)
	}
}

// Lo mismo si lo que falla son sus cuentas: ni salen, ni nadie llega a proponerlas. También eso son intentos. Y a quien vuelve de
// un apagón cuando los demás ya siguen adelante le parecerá que se la saltan, porque a él sí le salen: no lo frena.
func TestUnaEpocaSinCuentasNoParaLaRed(t *testing.T) {
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			if c.Tiempos.Saltar = 10; i < 6 {
				c.Cadena = otraCaja{c.Cadena}
			}
		}
	})
	ctx := context.Background()
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.epoca(1, nodos)
	b.pasos(2, time.Second)
	for i := 6; i < 9; i++ {
		b.apagado[i].Store(true)
	}
	b.madurar(1)
	for n := 0; ; n++ {
		if p, _ := b.mem.Pendiente(ctx); p.Hay {
			break
		} else if n > 200 {
			t.Fatal("la época 0 para la red para siempre")
		}
		b.pasos(1, 2*time.Second)
	}
	for i := 6; i < 9; i++ {
		b.apagado[i].Store(false)
	}
	b.hastaPagada(1, 60)
	if v, _ := b.mem.Vetos(ctx, 1); v != 0 {
		t.Fatal("se ha vetado un salto que tocaba")
	}
	if r := b.iguales(1); r.Recibos != 21 {
		t.Fatalf("%+v", r)
	}
	for i := range b.as {
		if s, _, _ := b.as[i].alm.epoca(0); s.Estado != eSaltada {
			t.Fatalf("puesto %d: %+v", i+1, s)
		}
	}
}

// --- Un bloqueo no se tapa con semanas vacías ---

// bloquean pone los últimos puestos en manos de quien no deja pagar ninguna semana con trabajo, pero firma encantado las vacías. Los
// mudos no contestan a nada más. Con tres, lo que se publica se veta; con cuatro ni llega a publicarse. Devuelve cómo dejar de hacerlo.
func (b *banco) bloquean(cuantos int, mudos bool) (parar func()) {
	b.t.Helper()
	ctx := context.Background()
	var sueltan atomic.Bool
	for i := 9 - cuantos; i < 9; i++ {
		h := b.as[i].Rutas()
		m := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if sueltan.Load() || !mudos && r.URL.Path != "/v1/propuestas" {
				h.ServeHTTP(w, r)
				return
			}
			if r.URL.Path != "/v1/propuestas" {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			var x cuerpoSobre
			var p tipos.Propuesta
			if json.Unmarshal(leerCuerpo(b.t, r), &x) != nil {
				b.t.Error("la prueba no sabe leer la propuesta")
			}
			sobre.AbrirEn(x.Sobre, tipos.TPropuesta, &p)
			if p.U != "1" {
				w.WriteHeader(http.StatusConflict)
				return
			}
			inf := cadena.Informe{Epoca: p.Epoca, U: big.NewInt(1), Uso: new(big.Int)}
			hex.Decode(inf.Raiz[:], []byte(p.Raiz))
			hex.Decode(inf.Datos[:], []byte(p.Datos))
			res, _ := b.mem.ResumenInforme(ctx, inf)
			f, _ := cadena.FirmarResumen(b.r.Puestos[i], res)
			w.Write(js(cuerpoFirma{hex.EncodeToString(f)}))
		}))
		b.mano[i].Store(&m)
		b.quieto[i].Store(true)
	}
	b.alPaso = func() {
		p, _ := b.mem.Pendiente(ctx)
		if !p.Hay || sueltan.Load() || cuantos < tipos.Veto || p.Informe.U.Int64() == 1 {
			return
		}
		r, _ := b.mem.ResumenVeto(ctx)
		var f [9][]byte
		for i := 6; i < 9; i++ {
			f[i], _ = cadena.FirmarResumen(b.r.Puestos[i], r)
		}
		if _, err := b.mem.Vetar(ctx, f); err != nil {
			b.t.Fatal(err)
		}
	}
	return func() { sueltan.Store(true) }
}

// Tres puestos vetan toda semana con trabajo y dejan pasar las vacías, para que cuenten como pagadas y nadie pueda echarlos nunca. O
// son cuatro y no las firman. Los demás no cierran ninguna vacía mientras quede una con trabajo sin pagar, y lo dicen. Cuando los
// que bloquean se van se paga todo, desde la más antigua, aunque ya se insistiera en otra posterior.
func TestUnBloqueoNoSeTapaConSemanasVacias(t *testing.T) {
	const vetan, noFirman = "la han vetado", "no se juntan seis firmas"
	for nombre, x := range map[string]struct {
		malos int
		mudos bool
		dias  int64
		dice  string
	}{
		"vetan": {3, false, 60, vetan}, "vetan y no contestan": {3, true, 60, vetan}, "no firman": {4, true, 60, noFirman},
		"se van cuando se insiste en otra": {3, false, 17, vetan},
	} {
		t.Run(nombre, func(t *testing.T) {
			b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) { b.conf = func(_ int, c *Config) { c.Tiempos.Saltar = 10 } })
			ctx, dia := context.Background(), b.r.Red.Perfil.Dia
			nodos := b.nodos(3)
			b.epoca(0, nodos)
			b.epoca(2, nodos)
			b.pasos(2, time.Second)
			dejar := b.bloquean(x.malos, x.mudos)
			b.madurar(0)
			b.pasos(int(x.dias), time.Duration(dia)*time.Second)
			if n, _ := b.mem.ProximaEpoca(ctx); n != 0 {
				t.Fatalf("se ha cerrado una semana vacía tras una con trabajo sin pagar: la siguiente ya es la %d", n)
			}
			for i := range 9 - x.malos {
				l := string(js(b.as[i].Estado().Problemas))
				if !strings.Contains(l, "la época 0 tiene trabajo y no se consigue pagar: "+x.dice) || !strings.Contains(l, "--cerrar-vacias") {
					t.Fatalf("puesto %d: no lo dice: %s", i+1, l)
				}
				if x.dias > 20 && strings.Contains(l, errSinHistoria.Error()) {
					t.Fatalf("puesto %d: quien repasa no puede esperar a que esto se arregle: %s", i+1, l)
				}
			}
			// Tampoco la firman si la propone otro. Las cuentas son buenas: de verdad está vacía.
			k := b.as[0].intento(1, b.reloj.ahora().Unix())
			if c, z := b.post(0, "/v1/propuestas", cuerpoSobre{b.propuestaFalsa(proponente(1, k), 1, k, func(*tipos.Propuesta) {})}, nil); c != 409 || z.Error != "atasco" && x.dias > 20 {
				t.Fatalf("se firma una semana vacía: %d %+v", c, z)
			}
			v, _ := b.mem.Vetos(ctx, 0)
			t.Logf("%d vetos en %d DIA", v, x.dias)
			if x.dice == vetan && x.dias == 60 && (v < 3 || v > 9) {
				t.Fatal("hay que seguir insistiendo, pero sin gastar la comisión en lo que se sabe que vetarán")
			}
			// Un puesto cambia de manos. Da igual en qué época estuvieran insistiendo.
			dejar()
			if err := b.mem.Sentar(ctx, 8, redfalsa.Dir(redfalsa.Clave("otra persona"))); err != nil {
				t.Fatal(err)
			}
			for i := 9 - x.malos; i < 8; i++ {
				b.quieto[i].Store(false)
			}
			b.apagado[8].Store(true)
			for e, recibos := range []int{21, 0, 21} {
				b.hastaPagada(uint32(e), 200)
				if r := b.iguales(uint32(e)); r.Recibos != recibos || r.Minimo() != (recibos == 0) {
					t.Fatalf("época %d: %+v", e, r)
				}
			}
		})
	}
}

// Si no es un bloqueo a propósito, una persona puede decidir que se siga: la semana con trabajo se pierde y las vacías se cierran.
func TestCerrarVaciasLoDecideUnaPersona(t *testing.T) {
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(_ int, c *Config) { c.Tiempos.Saltar, c.CerrarVacias = 10, true }
	})
	b.epoca(0, b.nodos(3))
	b.pasos(2, time.Second)
	b.bloquean(3, false)
	b.madurar(2)
	b.hastaPagada(2, 300)
	if b.creadas().Int64() != 40 {
		t.Fatalf("creadas %s: se cierran la 1 y la 2, y la 0 ya no se paga", b.creadas())
	}
}

// Con quien bloquea callado, de cada semana nueva se tarda en saber que está vacía. Eso no impide firmar una anterior que tiene
// trabajo, aunque no sea la primera sin pagar.
func TestUnaDudaPosteriorNoImpideFirmar(t *testing.T) {
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(_ int, c *Config) { c.Cadena, c.Tiempos.Saltar = otraCaja{c.Cadena}, 10 }
	})
	nodos := b.nodos(3)
	b.epoca(0, nodos) // sus cuentas no salen
	b.epoca(1, nodos)
	b.pasos(2, time.Second)
	b.bloquean(3, true)
	b.madurar(1)
	b.pasos(60, time.Duration(b.r.Red.Perfil.Dia)*time.Second)
	v, _ := b.mem.Vetos(context.Background(), 1)
	t.Logf("%d vetos", v)
	if v < 3 {
		t.Fatal("se ha dejado de insistir")
	}
}

// Una semana cuyas cuentas no salen no es un bloqueo: se da por perdida, y las vacías se siguen cerrando sin preguntar a nadie.
func TestUnaSemanaImposibleNoEsUnBloqueo(t *testing.T) {
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(_ int, c *Config) { c.Cadena, c.Tiempos.Saltar = otraCaja{c.Cadena}, 10 }
	})
	b.epoca(0, b.nodos(3))
	b.madurar(1)
	b.hastaPagada(1, 200)
	if b.creadas().Int64() != 20 || !b.iguales(1).Minimo() {
		t.Fatal(b.creadas())
	}
}

// --- Vetos ---

// falso publica con seis claves robadas unas cuentas que no salen de ningún trabajo, y deja a los puestos sabiendo que lo son.
func (b *banco) falso() foto {
	b.t.Helper()
	ctx := context.Background()
	b.epoca(0, b.nodos(3))
	b.pasos(2, time.Second)
	b.madurar(0)
	i := cadena.Informe{U: big.NewInt(1e18), Uso: new(big.Int), Raiz: [32]byte{1}, Datos: [32]byte{2}}
	r, _ := b.mem.ResumenInforme(ctx, i)
	var f [9][]byte
	for k := range 6 {
		f[k], _ = cadena.FirmarResumen(b.r.Puestos[k], r)
	}
	if _, err := b.mem.Publicar(ctx, i, f); err != nil {
		b.t.Fatal(err)
	}
	x, err := b.as[0].mirarCadena(ctx)
	if err != nil || !x.pend.Hay {
		b.t.Fatal(err)
	}
	return x
}

// Seis puestos aceptan la petición de veto y no contestan nunca. Con los tres que sí contestan basta: el veto sale enseguida.
func TestElVetoNoEsperaAQuienNoContesta(t *testing.T) {
	b := nuevoBanco(t)
	f := b.falso()
	for i := 3; i < 9; i++ {
		h := b.as[i].Rutas()
		k := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/vetos" {
				io.Copy(io.Discard, r.Body)
				<-r.Context().Done()
				return
			}
			h.ServeHTTP(w, r)
		}))
		b.mano[i].Store(&k)
	}
	ini := time.Now()
	if err := b.as[0].vigilar(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	if v, _ := b.mem.Vetos(context.Background(), 0); v != 1 || time.Since(ini) > b.as[0].t.Firmar/2 {
		t.Fatalf("%d vetos en %s", v, time.Since(ini))
	}
	for _, o := range b.as[0].Estado().Otros {
		if o.Fallo != "" {
			t.Fatalf("no contestar a tiempo a algo que ya sobraba no es un fallo: %+v", o)
		}
	}
}

// relevo cambia al titular de una de las sillas que firman un veto justo antes de que el veto llegue al contrato.
type relevo struct {
	cadena.Cadena
	b      *banco
	envios *int
}

func (r relevo) Vetar(ctx context.Context, f [9][]byte) (string, error) {
	if *r.envios++; *r.envios <= 2 {
		i := slices.IndexFunc(f[1:], func(x []byte) bool { return len(x) > 0 }) + 1
		if err := r.b.mem.Sentar(ctx, i, redfalsa.Dir(redfalsa.Clave("relevo"+itoa(uint32(*r.envios))))); err != nil {
			return "", err
		}
	}
	return r.Cadena.Vetar(ctx, f)
}

// Quien publica cuentas falsas ocupa a la vez una silla para tumbar el veto: una firma de quien ya no la tiene lo anula entero. Se
// reúnen otras en el momento, sin esperar a la siguiente vuelta.
func TestElVetoSeRepiteSiCambiaUnTitular(t *testing.T) {
	envios := 0
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			if i == 0 {
				c.Cadena = relevo{c.Cadena, b, &envios}
			}
		}
	})
	f := b.falso()
	if err := b.as[0].vigilar(context.Background(), f); err != nil {
		t.Fatal(err)
	}
	if v, _ := b.mem.Vetos(context.Background(), 0); v != 1 || envios != 3 {
		t.Fatalf("%d vetos en %d envíos", v, envios)
	}
}
