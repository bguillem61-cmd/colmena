package asiento

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

func init() { sinEsperarDisco = true }

// reloj de mentira compartido por los nueve puestos y la cadena.
type reloj struct {
	mu sync.Mutex
	t  time.Time
}

func (r *reloj) ahora() time.Time      { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *reloj) poner(t time.Time)     { r.mu.Lock(); r.t = t; r.mu.Unlock() }
func (r *reloj) mas(d time.Duration)   { r.mu.Lock(); r.t = r.t.Add(d); r.mu.Unlock() }
func (r *reloj) en(unix int64, ms int) { r.poner(time.Unix(unix, int64(ms)*1e6)) }

type fuente struct {
	r     *redfalsa.Red
	reloj *reloj
	caida atomic.Bool
	veces atomic.Int64
}

func (f *fuente) Pedir(_ context.Context, ronda uint64) (azar.Valor, error) {
	f.veces.Add(1)
	if f.caida.Load() {
		return azar.Valor{}, errors.New("sin azar (simulado)")
	}
	if azar.Instante(ronda) > f.reloj.ahora().Unix() {
		return azar.Valor{}, errors.New("esa ronda aún no ha salido")
	}
	v, _ := f.r.Azar(ronda)
	return azar.Valor{Ronda: ronda, Firma: make([]byte, 48), Azar: v}, nil
}

type nada struct{}

func (nada) Write(b []byte) (int, error) { return len(b), nil }

// banco de pruebas: nueve puestos en un proceso, hablando por HTTP de verdad.
type banco struct {
	t       testing.TB
	r       *redfalsa.Red
	reloj   *reloj
	mem     *cadena.Memoria
	azar    *fuente
	as      [9]*Asiento
	srv     [9]*httptest.Server
	mano    [9]atomic.Pointer[http.Handler]
	apagado [9]atomic.Bool
	mudo    [9]atomic.Bool  // entra la conexión y no contesta nadie, como en una máquina que ya no existe
	esperan [9]atomic.Int64 // cuántas veces se le ha preguntado así
	quieto  [9]atomic.Bool  // contesta, pero no hace nada por su cuenta
	alPaso  func()          // lo que hace alguien de fuera cada vez que un puesto da un paso
	desfase [9]time.Duration
	dir     string
	cerrada int64 // DIA hasta que la moneda se abre sola; 0 = nace abierta
	conf    func(i int, c *Config)
	poco    atomic.Bool // queda poco disco
	reg     *slog.Logger
	diario  *bytes.Buffer
}

func perfilPrueba() *perfil.Perfil {
	p := perfil.Perfiles["local"]
	p.Dia, p.RondasTurno, p.MetaFichas, p.MinNodosPago = 12, 4, 1000, 3
	return &p
}

func perfilNormal() perfil.Perfil { return perfil.Perfiles["ensayo-publico"] }

type seguroBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *seguroBuf) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(b)
}
func (s *seguroBuf) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

type opcion func(*redfalsa.Opciones, *banco)

func nuevoBanco(t testing.TB, ops ...opcion) *banco {
	t.Helper()
	b := &banco{t: t, reloj: &reloj{}, dir: t.TempDir()}
	var w io.Writer = nada{}
	if os.Getenv("VER") != "" {
		w = os.Stderr
	}
	b.reg = slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.String("t", b.reloj.ahora().UTC().Format("15:04:05.0"))
		}
		return a
	}}))
	for i := range b.srv {
		b.srv[i] = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := b.mano[i].Load()
			if b.mudo[i].Load() && r.URL.Path != "/v1/sillas" { // eso lo pregunta el paquete sillas, con sus propios plazos
				b.esperan[i].Add(1)
				<-r.Context().Done()
				return
			}
			if b.apagado[i].Load() || h == nil {
				panic(http.ErrAbortHandler) // como un servidor sin luz: corta sin contestar
			}
			(*h).ServeHTTP(w, r)
		}))
		b.srv[i].Config.ErrorLog = slog.NewLogLogger(slog.NewTextHandler(nada{}, nil), slog.LevelError)
	}
	op := redfalsa.Opciones{Semilla: "asiento", Perfil: perfilPrueba(), Fin: 1 << 40, URL: func(i int) string { return b.srv[i].URL }}
	for _, o := range ops {
		o(&op, b)
	}
	b.r = redfalsa.Nueva(op)
	b.azar = &fuente{r: b.r, reloj: b.reloj}
	b.reloj.en(b.r.Reglas.InicioEpoca(0)-60, 0)
	c := cadena.ConfigMemoria{CadenaID: b.r.Red.CadenaID, Nombre: "ENSAYO SIN VALOR", Simbolo: "ENSAYO", Empresa: common.HexToAddress("0xe0"), Genesis: b.r.Red.Contratos.Genesis,
		Dia: b.r.Red.Perfil.Dia, Fin: b.r.Red.Contratos.Fin, Contratos: b.r.Red.Contratos, Reloj: func() int64 { return b.reloj.ahora().Unix() }}
	if b.cerrada > 0 {
		c.AperturaMaxima = c.Genesis + b.cerrada*c.Dia
	}
	for i, k := range b.r.Puestos {
		c.Asientos[i] = redfalsa.Dir(k)
	}
	var err error
	if b.mem, err = cadena.NuevaMemoria(c); err != nil {
		t.Fatal(err)
	}
	for i := range b.as {
		b.abrir(i)
	}
	t.Cleanup(func() {
		for i := range b.as {
			b.srv[i].Close()
			if b.as[i] != nil {
				b.as[i].Cerrar()
			}
		}
	})
	return b
}

func (b *banco) abrir(i int) {
	b.t.Helper()
	ti := TiemposNormales(b.r.Red.Perfil)
	ti.Paso = 50 * time.Millisecond
	l := LimitesNormales(b.r.Red.Perfil)
	l.MinLibre = 0
	c := Config{PocoDisco: b.poco.Load, Clave: b.r.Puestos[i], Reglas: b.r.Reglas, Datos: filepath.Join(b.dir, fmt.Sprintf("puesto%d", i+1)), Azar: b.azar, Cadena: b.mem.Como(redfalsa.Dir(b.r.Puestos[i])),
		Tiempos: &ti, Limites: &l, Registro: b.reg, Ahora: func() time.Time { return b.reloj.ahora().Add(b.desfase[i]) }}
	if b.conf != nil {
		b.conf(i, &c)
	}
	a, err := Nuevo(c)
	if err != nil {
		b.t.Fatal(err)
	}
	b.as[i] = a
	h := a.Rutas()
	b.mano[i].Store(&h)
}

func (b *banco) cerrar(i int) {
	b.mano[i].Store(nil)
	if err := b.as[i].Cerrar(); err != nil {
		b.t.Fatal(err)
	}
}

// post envía como lo haría una puerta.
func (b *banco) post(i int, ruta string, v, destino any) (int, cuerpoError) {
	b.t.Helper()
	j, _ := json.Marshal(v)
	r, err := http.Post(b.srv[i].URL+ruta, "application/json", bytes.NewReader(j))
	if err != nil {
		return 0, cuerpoError{Error: "no_contesta"}
	}
	defer r.Body.Close()
	d, _ := io.ReadAll(r.Body)
	var e cuerpoError
	if r.StatusCode != 200 {
		json.Unmarshal(d, &e)
	} else if destino != nil {
		if err := json.Unmarshal(d, destino); err != nil {
			b.t.Fatalf("%s: %v", d, err)
		}
	}
	return r.StatusCode, e
}

func (b *banco) get(i int, ruta string) (int, []byte) {
	b.t.Helper()
	r, err := http.Get(b.srv[i].URL + ruta)
	if err != nil {
		return 0, nil
	}
	defer r.Body.Close()
	d, _ := io.ReadAll(r.Body)
	return r.StatusCode, d
}

func js(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func todos() []int { return []int{0, 1, 2, 3, 4, 5, 6, 7, 8} }

// acuses reparte un objeto a unos puestos y junta sus acuses.
func (b *banco) acuses(s tipos.Sobre, puestos ...int) tipos.Final {
	b.t.Helper()
	c, _ := sobre.B64.DecodeString(s.C)
	f := tipos.Final{ID: sobre.ID(c), T: s.T}
	x := make([]cuerpoAcuse, len(puestos))
	enParalelo(context.Background(), 9, len(puestos), func(k int) error {
		b.post(puestos[k], "/v1/objetos", cuerpoSobre{s}, &x[k])
		return nil
	})
	for _, y := range x {
		if y.Acuse.C != "" {
			f.Acuses = append(f.Acuses, y.Acuse)
		}
	}
	return f
}

// entregar hace lo de un ordenador honrado: reparte a los nueve y luego entrega la prueba de final.
func (b *banco) entregar(s tipos.Sobre) tipos.Final {
	b.t.Helper()
	f := b.acuses(s, todos()...)
	if len(f.Acuses) >= tipos.Quorum {
		enParalelo(context.Background(), 9, 9, func(i int) error { b.post(i, "/v1/finales", f, nil); return nil })
	}
	return f
}

func (b *banco) nodos(n int) []*redfalsa.Nodo {
	b.t.Helper()
	desde, _ := b.r.Reglas.Turnos(0)
	var l []*redfalsa.Nodo
	for i := range n {
		x := b.r.Nodo(fmt.Sprintf("n%d", i))
		if f := b.entregar(x.Alta(desde, 4)); len(f.Acuses) < tipos.Quorum {
			b.t.Fatalf("el alta solo tiene %d acuses", len(f.Acuses))
		}
		l = append(l, x)
	}
	return l
}

func (b *banco) pasos(n int, cada time.Duration) {
	for range n {
		for i, a := range b.as {
			if a != nil && !b.apagado[i].Load() && !b.quieto[i].Load() && b.mano[i].Load() != nil {
				a.Paso(context.Background())
				if b.alPaso != nil {
					b.alPaso()
				}
			}
		}
		b.reloj.mas(cada)
	}
}

// turno simula un turno entero de trabajo: cada nodo entrega su recibo, el árbitro los confirma y repasa quien ya
// tiene historia.
func (b *banco) turno(t uint64, nodos []*redfalsa.Nodo, huecos int) []string {
	b.t.Helper()
	g := b.r.Reglas
	b.reloj.en(g.InicioTurno(t+1)-1, 0)
	var ids []string
	var l []tipos.Sobre
	for _, n := range nodos {
		s := n.Recibo(t, huecos)
		ids, l = append(ids, b.entregar(s).ID), append(l, s)
	}
	b.sorteado(t)
	b.confirmar(l...)
	b.repasar(t, nodos, deAcuerdo)
	return ids
}

// sorteado pone el reloj justo después del sorteo del repaso de un turno.
func (b *banco) sorteado(t uint64) { b.reloj.en(azar.Instante(b.r.Reglas.RondaRepaso(t))+1, 0) }

// confirmar entrega lo que firma un árbitro al que le salen bien esos trabajos. Sin nada confirmado nadie cobra.
func (b *banco) confirmar(l ...tipos.Sobre) {
	b.t.Helper()
	for _, s := range l {
		if o := b.r.Leer(s); b.posibles(o) > 0 {
			if f := b.entregar(b.r.Arbitrar(o, libro.Bien)); len(f.Acuses) < tipos.Quorum {
				b.t.Fatalf("un arbitraje solo tiene %d acuses", len(f.Acuses))
			}
		}
	}
}

// posibles son los puntos que puede cobrar un recibo.
func (b *banco) posibles(o *libro.Objeto) int64 { _, n := b.r.Reglas.Puntos(o); return n }

// deAcuerdo es lo que dice de un trabajo bueno quien lo repasa.
func deAcuerdo(o *libro.Objeto, j, a int) (string, tipos.Revision) {
	return libro.Bien, redfalsa.Medida(int(o.Recibo.Tareas[j].N[a]), o.Recibo.Tareas[j].W[a], libro.Bien)
}

// repasar pregunta a un puesto qué toca y entrega los repasos.
func (b *banco) repasar(t uint64, nodos []*redfalsa.Nodo, f func(o *libro.Objeto, j, a int) (string, tipos.Revision)) int {
	b.t.Helper()
	n := 0
	for _, x := range nodos {
		vistos := map[string]bool{}
		for i := range b.as {
			c, d := b.get(i, fmt.Sprintf("/v1/repasos/%d/%s", t, sobre.Dir(x.Dir())))
			if c != 200 {
				continue
			}
			var r struct{ Repasos []Repaso }
			if err := json.Unmarshal(d, &r); err != nil {
				b.t.Fatal(err)
			}
			for _, y := range r.Repasos {
				o := b.r.Leer(y.Recibo)
				if vistos[o.ID] {
					continue
				}
				vistos[o.ID] = true
				v, m := f(o, y.J, y.A)
				b.entregar(b.r.Repasar(x.K, tipos.TDictamen, o, y.J, y.A, v, m))
				n++
			}
		}
	}
	return n
}

func (b *banco) epoca(e uint32, nodos []*redfalsa.Nodo) {
	b.t.Helper()
	desde, hasta := b.r.Reglas.Turnos(e)
	for t := desde; t < hasta; t++ {
		b.turno(t, nodos, 1)
	}
}

// madurar adelanta el reloj hasta que se puede cerrar una época. Nunca lo atrasa.
func (b *banco) madurar(e uint32) {
	b.reloj.en(max(b.r.Reglas.Madura(e)+1, b.reloj.ahora().Unix()), 0)
}

func (b *banco) creadas() *big.Int {
	m, err := b.mem.Moneda(context.Background())
	if err != nil {
		b.t.Fatal(err)
	}
	return m.Creadas
}

// hastaPagada da vueltas hasta que la época esté pagada y cobrada.
func (b *banco) hastaPagada(e uint32, max int) {
	b.t.Helper()
	ctx := context.Background()
	for range max {
		b.pasos(1, 2*time.Second)
		if p, _ := b.mem.ProximaEpoca(ctx); p > e {
			b.pasos(6, 4*time.Second)
			return
		}
	}
	for i, a := range b.as {
		if !b.apagado[i].Load() {
			j, _ := json.Marshal(a.Estado().Problemas)
			b.t.Logf("puesto %d: %s", i+1, j)
		}
	}
	b.t.Fatalf("la época %d no se ha pagado", e)
}

// alDia cierra las semanas que falten antes de una época. Con pasos largos, porque en ellas no trabajó nadie.
func (b *banco) alDia(e uint32) {
	b.t.Helper()
	for range 600 {
		if p, _ := b.mem.ProximaEpoca(context.Background()); p >= e {
			return
		}
		b.pasos(1, 6*time.Second)
	}
	b.t.Fatalf("no se cierran las semanas anteriores a la %d", e)
}

// iguales comprueba que todos los puestos encendidos tienen el mismo resumen y que es el de la cadena.
func (b *banco) iguales(e uint32) *libro.Resumen {
	b.t.Helper()
	var primero []byte
	for i := range b.as {
		if b.apagado[i].Load() {
			continue
		}
		n, d := b.get(i, fmt.Sprintf("/v1/epocas/%d/resumen", e))
		if n != 200 {
			b.t.Fatalf("el puesto %d no enseña el resumen: %d %s", i+1, n, d)
		}
		if primero == nil {
			primero = d
		} else if !bytes.Equal(primero, d) {
			b.t.Fatalf("los puestos no tienen las mismas cuentas:\n%s\n---\n%s", primero, d)
		}
	}
	r, err := libro.LeerResumen(primero)
	if err != nil {
		b.t.Fatal(err)
	}
	raiz, _ := b.mem.Raiz(context.Background(), e)
	if r.Raiz() != raiz {
		b.t.Fatal("el resumen no es el que está pagado en la cadena")
	}
	return r
}

func (b *banco) cobrado(r *libro.Resumen) {
	b.t.Helper()
	for _, p := range r.Pagos {
		s, _ := b.mem.Saldo(context.Background(), p.Cuenta)
		if s.Cmp(p.Nuevas) < 0 || p.Nuevas.Sign() == 0 {
			b.t.Fatalf("la cuenta %s tiene %s y debía recibir %s", p.Cuenta, s, p.Nuevas)
		}
	}
}

func TestEpocaNormal(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(4)
	b.epoca(0, nodos)
	b.madurar(0)
	b.hastaPagada(0, 40)
	r := b.iguales(0)
	if r.Recibos != 28 || len(r.Pagos) != 4 || r.Repasos != 0 || r.Ref != -1 { // aún no hay historia: comprueba el árbitro
		t.Fatalf("recibos %d, repasos %d, pagos %d, historia %d", r.Recibos, r.Repasos, len(r.Pagos), r.Ref)
	}
	b.cobrado(r)
	// 85/10/5 exacto.
	m, _ := b.mem.Moneda(context.Background())
	if new(big.Int).Mul(r.Unidades, big.NewInt(20)).Cmp(m.Creadas) != 0 || new(big.Int).Mul(r.Unidades, big.NewInt(2)).Cmp(m.Empresa) != 0 {
		t.Fatalf("creadas %s, u %s, empresa %s", m.Creadas, r.Unidades, m.Empresa)
	}
	// La cuenta de cada persona dice lo mismo en todos los puestos, letra por letra.
	var uno []byte
	for i := range b.as {
		n, d := b.get(i, "/v1/cuentas/"+sobre.Dir(nodos[0].DirCuenta()))
		if n != 200 {
			t.Fatalf("%d %s", n, d)
		}
		if uno == nil {
			uno = d
		} else if !bytes.Equal(uno, d) {
			t.Fatalf("%s\n%s", uno, d)
		}
	}
	var v CuentaVista
	json.Unmarshal(uno, &v)
	if len(v.Pagos) != 1 || !v.Pagos[0].Cobrada || v.Listo != "0" || v.Cobrado == "0" || len(v.Pagos[0].Prueba) != 2 {
		t.Fatalf("%s", uno)
	}
	// Repetir vueltas no crea nada más.
	antes := b.creadas()
	b.pasos(10, 2*time.Second)
	if b.creadas().Cmp(antes) != 0 {
		t.Fatal("se han creado monedas de más")
	}
}
