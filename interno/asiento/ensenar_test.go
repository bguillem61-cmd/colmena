package asiento

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// aula es un banco de pruebas en una red que paga por enseñar. Cada puesto guarda los registros por su cuenta y pregunta a las mesas que se le digan.
type aula struct {
	*banco
	limites carreras.Limites
	mesas   [9][]string
	g       [9]*carreras.Guarda
	malas   map[string]bool                 // aportes con una nota falsa, para quien comprueba
	no      error                           // lo que dice quien comprueba de todas las carreras
	guardas func(i int, c *carreras.Config) // para cambiar con qué los guarda cada puesto
	mira    bool                            // si entre dos cadenas de una aspirante los puestos miran cuál se examinó, como en un servidor de verdad
	avisa   func(id string)                 // a quien se le dice cada carrera que se comprueba; puede faltar
}

func nuevaAula(t *testing.T, cambiar func(*perfil.Perfil), ops ...opcion) *aula {
	t.Helper()
	return (&aula{}).empieza(t, cambiar, ops...)
}

func (x *aula) empieza(t *testing.T, cambiar func(*perfil.Perfil), ops ...opcion) *aula {
	t.Helper()
	x.malas, x.limites = map[string]bool{}, carreras.LimitesNormales
	x.limites.Libre = 0 // que la prueba no dependa de lo lleno que esté este disco
	p := perfilPrueba()
	p.MinNodosPago, p.Ensenar = 2, perfil.Ensenar{Parte: 700, Meta: 1000}
	if cambiar != nil {
		cambiar(p)
	}
	x.banco = nuevoBanco(t, append([]opcion{func(o *redfalsa.Opciones, b *banco) {
		o.Perfil = p
		b.conf = func(i int, c *Config) {
			cf := carreras.Config{Dir: filepath.Join(b.dir, fmt.Sprintf("carreras%d", i)), Local: true, Interesa: Interesa(c.Reglas), Reservada: Reservada(c.Reglas), Cobra: Cobra(c.Reglas), Cada: time.Nanosecond, Ahora: c.Ahora, Limites: &x.limites,
				Mesas: func(context.Context) []string { return x.mesas[i] }, Comprobar: x.comprobar, Registro: b.reg,
				Puestos: func() (l []string) {
					for j := range b.srv {
						if j != i {
							l = append(l, b.srv[j].URL)
						}
					}
					return l
				}}
			if x.guardas != nil {
				x.guardas(i, &cf)
			}
			g, err := carreras.Nueva(cf)
			if err != nil {
				b.t.Fatal(err)
			}
			x.g[i], c.Carreras = g, g
		}
	}}, ops...)...)
	return x
}

func (x *aula) comprobar(_ context.Context, carpeta string, desde, hasta int64) (r carreras.Comprobada, err error) {
	if x.no != nil {
		return r, x.no
	}
	y, err := premios.Abrir(carpeta, "")
	if err != nil {
		return r, fmt.Errorf("%w: %w", carreras.ErrNoCuadra, err)
	}
	if x.avisa != nil {
		x.avisa(y.Conf.ID)
	}
	r = carreras.Comprobada{Carrera: y.Conf.ID, Ultimo: y.Ultimo()}
	r.Pocos, r.Pronto = falsa.Tomada(y)
	for _, z := range y.Escritos(desde, hasta) {
		if x.malas[z.Aporte] {
			r.Malas = append(r.Malas, carreras.Mala{Nombre: z.Aporte})
		}
	}
	return r, nil
}

func (x *aula) alumno(n string) *ecdsa.PrivateKey { return redfalsa.Clave("aula/" + n) }

func (x *aula) dir(n string) common.Address { return redfalsa.Dir(x.alumno(n)) }

// ms de un momento de una época: 0 es su comienzo y 1, el final.
func (x *aula) ms(e uint32, f float64) int64 {
	ini, fin := x.r.Reglas.InicioEpoca(e)*1000, x.r.Reglas.FinEpoca(e)*1000
	return ini + int64(f*float64(fin-ini))
}

// carrera con dos pasos en una época: «a» y «b» enseñan y se repasan. La abre quien se diga.
func (x *aula) carrera(nombre string, abre *ecdsa.PrivateKey, e uint32, fichas int) (*falsa.Carrera, string) {
	a, b := x.alumno("a"), x.alumno("b")
	c := falsa.Nueva(x.t.TempDir(), nombre, abre, "")
	c.Paso(x.ms(e, 0.2), false, []falsa.Aporte{{Quien: a, Fichas: 2 * fichas, Por: b}, {Quien: b, Fichas: fichas, Por: a}})
	c.Paso(x.ms(e, 0.7), false, []falsa.Aporte{{Quien: a, Fichas: fichas, Por: b}})
	s := httptest.NewServer(c)
	x.t.Cleanup(s.Close)
	return c, s.URL
}

func (x *aula) todas(us ...string) {
	for i := range x.mesas {
		x.mesas[i] = us
	}
}

// Una semana con trabajo de siempre y una carrera: los nueve llegan a lo mismo, aunque solo dos puestos conozcan una mesa, y cada cual cobra la suma de sus dos partes.
func TestUnaSemanaPagaTambienPorEnsenar(t *testing.T) {
	x := nuevaAula(t, nil)
	c, u := x.carrera("una", x.r.Puestos[2], 0, 100)
	x.mesas[4], x.mesas[7] = []string{u}, []string{u}
	nodos := x.nodos(3)
	x.epoca(0, nodos)
	x.alCorte(0)
	x.madurar(0)
	x.hastaPagada(0, 60)
	r := x.iguales(0)
	y := r.Ensenado
	if y == nil || y.Carrera != c.ID || y.Ultimo != c.Ultimo() || y.Nota != "" || y.Mejora != 0 || y.T != 400 || len(y.Cuentas) != 2 {
		t.Fatalf("%+v", y)
	}
	pres := new(big.Int).Div(new(big.Int).Mul(cadenaPresupuesto(x.banco, 0), big.NewInt(700)), big.NewInt(1000))
	if v := libro.PorEnsenar(pres, 400, 1000, 0); y.U.Cmp(v) != 0 || y.U.Sign() == 0 {
		t.Errorf("por enseñar se crean %s y tocan %s", y.U, v)
	}
	ctx, suma := context.Background(), new(big.Int)
	for i, p := range x.as { // si la carrera tiene dos ramas, la que pasa por ahí es la buena
		if p != nil && (p.UltimoPagado(ctx, c.ID) != c.Ultimo() || p.UltimoPagado(ctx, strings.Repeat("a", 64)) != "") {
			t.Errorf("el puesto %d no sabe con qué apunte se pagó", i)
		}
	}
	for _, p := range r.Pagos {
		v, err := x.mem.Saldo(ctx, p.Cuenta)
		if err != nil || v.Cmp(p.Nuevas) != 0 {
			t.Errorf("%s tiene %s y le tocan %s (%v)", p.Cuenta, v, p.Nuevas, err)
		}
		suma.Add(suma, p.Nuevas)
	}
	if suma.Cmp(new(big.Int).Mul(r.Unidades, big.NewInt(17))) != 0 {
		t.Error("los pagos no suman lo que se crea")
	}
	if a, _ := x.mem.Saldo(ctx, x.dir("a")); a.Sign() == 0 || r.Puntos == 0 {
		t.Error("quien enseña no ha cobrado, o los demás no")
	}
	// De lo enseñado no salen puntos: no da el poder de repasar.
	if h := r.Referencia(); h.Puntos[x.dir("a")] != 0 || len(h.Puntos) != 3 {
		t.Errorf("puntos: %v", h.Puntos)
	}
	// Lo que se enseña a la gente: cuánto de la semana, y de lo de cada cual, es por enseñar.
	es, err := x.as[6].Epocas(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range es.([]EpocaVista) {
		if v.Epoca == 0 && (v.Ensenar == nil || *v.Ensenar != (EnsenarVista{U: y.U.String(), Cuentas: 2, Fichas: 400})) {
			t.Errorf("la página Estado diría %+v", v.Ensenar)
		}
	}
	porEnsenar := new(big.Int)
	for _, n := range []string{"a", "b"} {
		v, err := x.as[6].Cuenta(ctx, x.dir(n))
		if err != nil || len(v.Pagos) != 1 || v.Pagos[0].Ensenar == "" || v.Pagos[0].Ensenar != v.Pagos[0].Nuevas {
			t.Fatalf("%s ve %+v %v", n, v.Pagos, err)
		}
		z, _ := new(big.Int).SetString(v.Pagos[0].Ensenar, 10)
		porEnsenar.Add(porEnsenar, z)
	}
	if porEnsenar.Cmp(new(big.Int).Mul(y.U, big.NewInt(17))) != 0 {
		t.Errorf("lo de cada cual por enseñar suma %s", porEnsenar)
	}
	if v, err := x.as[6].Cuenta(ctx, crypto.PubkeyToAddress(nodos[0].Cuenta.PublicKey)); err != nil || len(v.Pagos) != 1 || v.Pagos[0].Ensenar != "" {
		t.Errorf("quien no enseña ve %+v %v", v.Pagos, err)
	}
	x.desdeFuera(c.ID)
}

// sinSillas es una cadena que no dice quién ocupa cada puesto mientras calla.
type sinSillas struct {
	cadena.Cadena
	calla atomic.Bool
}

func (c *sinSillas) Cambios(ctx context.Context) ([]cadena.CambioSilla, error) {
	if c.calla.Load() {
		return nil, errors.New("la cadena no contesta")
	}
	return c.Cadena.Cambios(ctx)
}

// Las cuentas dicen qué puesto abrió la carrera que se paga: el que ocupaba entonces quien cerró su primer paso. No el que ocupe cuando se cierran, ni el de quien se sentó después en el mismo. Una que no abrió ninguno de los nueve, y se paga
// por su nota, y una semana sin carrera, no dicen ninguno. Los puestos escriben todos lo mismo, también uno que al encenderse no consiguió leer quién los ocupa, y desde fuera sale igual.
func TestLasCuentasDicenQuePuestoAbrioLaCarrera(t *testing.T) {
	sorda := &sinSillas{}
	x := nuevaAula(t, nil, func(o *redfalsa.Opciones, b *banco) {
		carreras := b.conf
		b.conf = func(i int, c *Config) { // cada puesto, sus reglas: lo que sabe uno no lo sabe otro
			if c.Reglas = b.reglasNuevas(); i == 8 {
				sorda.Cadena, c.Cadena = c.Cadena, sorda
			}
			carreras(i, c)
		}
	})
	ctx, p := t.Context(), &publicos{m: map[string][]byte{}}
	x.conNotas(p)
	sentar := func(i int, quien *ecdsa.PrivateKey) { // y su programa no se vuelve a encender
		t.Helper()
		if err := x.mem.Sentar(ctx, i, redfalsa.Dir(quien)); err != nil {
			t.Fatal(err)
		}
		x.apagado[i].Store(true)
	}
	tercero, nueva := x.r.Puestos[2], x.alumno("la que llega al puesto 3")
	x.reloj.en(x.ms(0, 0.5)/1000, 0)
	sentar(2, nueva) // la suya sigue, con otro paso después
	x.reloj.en(x.ms(1, 0.9)/1000, 0)
	sentar(5, tercero) // vuelve, y a otro puesto
	_, u0 := x.carrera("la del tercero", tercero, 0, 100)
	_, u1 := x.carrera("la de quien llega después", nueva, 1, 100)
	_, u2 := x.carrera("la del tercero, que ya ocupa el 6", tercero, 2, 100)
	deNadie, u3 := x.carrera("una que no abre ningún puesto", x.alumno("cualquiera"), 3, 100)
	x.todas(u0, u1, u2, u3)
	x.reloj.en(x.r.Reglas.FinEpoca(3)+1, 0)
	x.pasos(2, time.Second)
	x.aprobarNota(p, 3, deNadie, 5000, 0, 0)
	x.madurar(4)
	// El 9 se vuelve a encender, y la cadena no le dice quién los ocupa: solo sabe de los nueve primeros. Hasta que lo sepa no dice cuál se paga.
	x.cerrar(8)
	sorda.calla.Store(true)
	x.abrir(8)
	x.as[8].c.Red.Contratos.Registro, x.as[8].c.Traer = x.as[0].c.Red.Contratos.Registro, p.traer
	x.as[8].c.Carreras.Paso(ctx)
	if l, err := x.as[8].elegir(ctx, 2); err == nil || !strings.Contains(err.Error(), "quién ocupaba cada puesto") {
		t.Errorf("sin saber quién los ocupaba, dice que la abrió el %d (%v)", l.de, err)
	}
	if e, err := x.as[8].ParaExaminar(ctx, 2, x.r.Reglas.FinEpoca(2)+x.r.Red.Perfil.Dia); e != nil || !errors.Is(err, ErrTodavia) || !strings.Contains(err.Error(), "quién ocupaba cada puesto") {
		t.Errorf("y examina %+v (%v)", e, err)
	}
	sorda.calla.Store(false)
	if l, err := x.as[8].elegir(ctx, 2); err != nil || l.de != 6 {
		t.Errorf("en cuanto se lo dice la cadena, le sale que la abrió el %d (%v), y fue el 6", l.de, err)
	}
	var quedan []string
	for i := range x.srv {
		if !x.apagado[i].Load() {
			quedan = append(quedan, x.srv[i].URL)
		}
	}
	for e, puesto := range []string{"3", "3", "6", "-", "-"} {
		x.hastaPagada(uint32(e), 60)
		x.iguales(uint32(e))
		_, b := x.get(0, fmt.Sprintf("/v1/epocas/%d/resumen", e))
		i := strings.Index(string(b), "\nn ") + 1
		if n := strings.Fields(strings.SplitN(string(b[i:]), "\n", 2)[0]); i == 0 || len(n) != 8 || n[7] != puesto || (n[1] == "-") != (e == 4) {
			t.Errorf("la semana %d la abrió el puesto %s, y las cuentas dicen %v", e, puesto, n)
		}
		x.igualDesdeFuera(p, uint32(e), quedan...)
	}
}

// Un servidor con el disco casi lleno no guarda carreras, y sus puestos no firman lo que se paga por enseñar. Eso se dice; y cuando vuelve a haber sitio, se quita.
func TestSinDiscoParaCarrerasSeAvisa(t *testing.T) {
	x := nuevaAula(t, nil)
	dice := func() bool {
		x.as[3].pasoEnsenar(context.Background())
		j, _ := json.Marshal(x.as[3].Estado().Problemas)
		return strings.Contains(string(j), "no puede guardar lo que hace falta para pagar por enseñar") && strings.Contains(string(j), "GB libres y hacen falta")
	}
	if dice() {
		t.Fatal("se queja con sitio de sobra")
	}
	x.cerrar(3)
	x.limites.Libre = 1 << 60
	x.abrir(3)
	if !dice() {
		t.Fatalf("no dice que le falta disco: %+v", x.as[3].Estado().Problemas)
	}
	x.cerrar(3)
	x.limites.Libre = 0
	x.abrir(3)
	if dice() {
		t.Fatal("sigue diciéndolo con sitio")
	}
}

// fuera es quien rehace las cuentas sin ser de la red. no: por qué no puede volver a poner las notas; nil si puede.
func (x *aula) fuera(no error, puestos ...string) *Comprobador {
	c := x.comprobador(puestos...)
	c.Traer = func(context.Context, string, string) ([]byte, error) { return nil, errors.New("no está") }
	c.Carreras = func(d string) (*carreras.Guarda, error) {
		return carreras.Nueva(carreras.Config{Dir: d, Local: true, Ahora: x.reloj.ahora, Interesa: Interesa(c.Reglas), Cobra: Cobra(c.Reglas), Comprobar: func(ctx context.Context, d string, desde, hasta int64) (carreras.Comprobada, error) {
			if no != nil {
				return carreras.Comprobada{}, no
			}
			return x.comprobar(ctx, d, desde, hasta)
		}})
	}
	return c
}

// Cualquiera rehace también lo que se pagó por enseñar, con los registros que enseñan los puestos. Y si no puede, lo dice: nunca da por bueno lo que no ha mirado.
func (x *aula) desdeFuera(carrera string) {
	t, ctx := x.t, context.Background()
	mira := func(c *Comprobador) *Comprobacion {
		t.Helper()
		r, err := c.Epoca(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	_, texto := x.get(3, "/v1/epocas/0/resumen")
	r := mira(x.fuera(nil))
	if !r.Coincide || r.SinMirar != "" || len(r.Avisos) != 0 || string(texto) != string(r.Cuentas.Resumen) || r.Cuentas.Ensenado.Carrera != carrera {
		t.Fatalf("no sale lo mismo desde fuera: %+v", r)
	}
	for que, c := range map[string]*Comprobador{"sin Python": x.fuera(errors.New("aquí no hay Python")), "sin saber de carreras": x.comprobador()} {
		if r := mira(c); r.Coincide || r.SinMirar == "" || !strings.Contains(r.Detalle, "por enseñar no se ha podido comprobar aquí") {
			t.Errorf("%s: %+v", que, r)
		}
	}
	// Un puesto que ha perdido los registros: con los demás basta. Si nadie los enseña, no se puede decir que coincida.
	mudo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasPrefix(q.URL.Path, "/v1/carrera") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		(*x.mano[1].Load()).ServeHTTP(w, q)
	}))
	defer mudo.Close()
	if r := mira(x.fuera(nil, mudo.URL, x.srv[4].URL)); !r.Coincide {
		t.Errorf("%+v", r)
	}
	if r := mira(x.fuera(nil, mudo.URL)); r.Coincide || !strings.Contains(r.SinMirar, "ningún puesto enseña la carrera") {
		t.Errorf("%+v", r)
	}
	// Los puestos dieron por bueno un aporte con una nota falsa: se nota.
	l, _ := x.g[4].La(carrera)
	n := l.Registros.Escritos(0, 1<<60)[0].Aporte
	x.malas[n] = true
	if r := mira(x.fuera(nil)); r.Coincide || r.SinMirar != "" || !strings.Contains(r.Detalle, "NO sale") {
		t.Errorf("no ve una nota falsa que se pagó: %+v", r)
	}
	delete(x.malas, n)
	// O pagaron una carrera que no cumple las reglas.
	if r := mira(x.fuera(fmt.Errorf("%w: un relevo sin votos", carreras.ErrNoCuadra))); r.Coincide || len(r.Avisos) == 0 {
		t.Errorf("no ve una carrera que no cuadra: %+v", r)
	}
}

// Si a quien comprueba no le cabe la carrera en su disco, se dice eso, y no que ningún puesto la enseña: las cuentas están bien y los puestos también.
func TestSiNoCabeAQuienCompruebaSeDice(t *testing.T) {
	x := nuevaAula(t, nil)
	_, u := x.carrera("una", x.r.Puestos[2], 0, 100)
	x.mesas[4], x.mesas[7] = []string{u}, []string{u}
	nodos := x.nodos(3)
	x.epoca(0, nodos)
	x.alCorte(0)
	x.madurar(0)
	x.hastaPagada(0, 60)
	c := x.fuera(nil)
	c.Carreras = func(d string) (*carreras.Guarda, error) {
		l := carreras.LimitesNormales
		l.Libre = 1 << 62 // ningún disco tiene tanto
		return carreras.Nueva(carreras.Config{Dir: d, Local: true, Ahora: x.reloj.ahora, Limites: &l, Interesa: Interesa(c.Reglas), Cobra: Cobra(c.Reglas), Comprobar: x.comprobar})
	}
	r, err := c.Epoca(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.Coincide || r.Cuentas.Raiz != r.EnCadena || !strings.Contains(r.SinMirar, "en este ordenador queda poco disco") {
		t.Errorf("dice: %+v", r)
	}
}

// alCorte da unas vueltas en cuanto se cierra la entrega de una semana: los puestos tienen después 20 DIA para ponerse de acuerdo.
func (x *aula) alCorte(e uint32) {
	x.reloj.en(max(x.r.Reglas.CierreEntrega(e)+1, x.reloj.ahora().Unix()), 0)
	x.pasos(3, 2*time.Second)
}

func cadenaPresupuesto(b *banco, e uint32) *big.Int {
	m, err := b.mem.Presupuesto(context.Background(), e)
	if err != nil {
		b.t.Fatal(err)
	}
	if p, _ := b.mem.ProximaEpoca(context.Background()); p > e { // ya pagada: lo que había antes
		m = new(big.Int).Div(new(big.Int).Mul(new(big.Int).Exp(big.NewInt(10), big.NewInt(27), nil), big.NewInt(int64(52+9*min(e, 52)))), big.NewInt(3_120_000))
	}
	return m
}

// Lo que se comprueba de una propuesta: que sea esa la carrera, que no le falte el final y que nadie se la calle.
func TestQueCarreraSePaga(t *testing.T) {
	x := nuevaAula(t, nil)
	ctx := context.Background()
	va := x.porSitio(0)
	c, u := x.carrera("una", x.r.Puestos[va[3]], 0, 100)
	detras, u2 := x.carrera("la de uno que va detrás, con más trabajo", x.r.Puestos[va[4]], 0, 10_000)
	deNadie, u3 := x.carrera("de nadie", x.alumno("listo"), 0, 100_000)
	x.todas(u, u2, u3)
	x.epoca(0, x.nodos(3))
	corto := c.Ultimo()
	c.Paso(x.ms(0, 0.9), false, []falsa.Aporte{{Quien: x.alumno("b"), Fichas: 50, Por: x.alumno("a")}})
	x.madurar(0)
	for i := range x.as {
		x.as[i].Paso(ctx)
	}
	x.reloj.mas(2 * x.as[0].t.Gracia)
	firma := func(i int, y *tipos.Ensenado) (int, string) {
		k, err := x.as[4].calcularMias(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if k.ensenado == nil || k.ensenado.Carrera != c.ID || k.ensenado.Ultimo != c.Ultimo() {
			t.Fatalf("un puesto elige %+v", k.ensenado)
		}
		intento := x.as[0].intento(0, x.reloj.ahora().Unix())
		s := x.propuestaFalsa(proponente(0, intento), 0, intento, func(p *tipos.Propuesta) { p.Ensenado = y })
		n, e := x.post(i, "/v1/propuestas", cuerpoSobre{s}, nil)
		return n, e.Error
	}
	buena := &tipos.Ensenado{Carrera: c.ID, Ultimo: c.Ultimo()}
	for _, y := range []struct {
		que  string
		e    *tipos.Ensenado
		n    int
		dice string
	}{
		{"la buena", buena, 200, ""},
		{"ninguna", nil, 409, codRegistros},
		{"sin el último paso", &tipos.Ensenado{Carrera: c.ID, Ultimo: corto}, 409, codRegistros},
		{"otra que va detrás", &tipos.Ensenado{Carrera: detras.ID, Ultimo: detras.Ultimo()}, 409, codRegistros},
		{"una que no abrió ningún puesto", &tipos.Ensenado{Carrera: deNadie.ID, Ultimo: deNadie.Ultimo()}, 409, "ensenado"},
		{"una que no enseña nadie", &tipos.Ensenado{Carrera: strings.Repeat("a", 64), Ultimo: c.Ultimo()}, 503, "registros"},
		{"con una nota que no existe", &tipos.Ensenado{Carrera: c.ID, Ultimo: c.Ultimo(), Nota: strings.Repeat("a", 64)}, 409, "nota"},
		{"mal escrita", &tipos.Ensenado{Carrera: "../..", Ultimo: c.Ultimo()}, 400, "ensenado"},
	} {
		if n, dice := firma(7, y.e); n != y.n || dice != y.dice {
			t.Errorf("%s: contesta %d %s, y se esperaba %d %s", y.que, n, dice, y.n, y.dice)
		}
	}
}

// A quien propone le falta el final de la carrera, o la carrera entera: los demás se lo dicen, se lo pide a ellos y la semana se cierra bien.
func TestQuienProponeSePoneAlDia(t *testing.T) {
	x := nuevaAula(t, nil)
	c, u := x.carrera("una", x.r.Puestos[0], 0, 100)
	x.todas(u)
	x.epoca(0, x.nodos(3))
	// El que propone acaba de volver: no ha preguntado a nadie, y la mesa ya no está cuando le toca.
	x.quieto[0].Store(true)
	x.alCorte(0)
	x.todas()
	x.madurar(0)
	ctx := context.Background()
	if _, err := x.as[0].calcularMias(ctx, 0); err == nil || !strings.Contains(err.Error(), "acabo de arrancar") {
		t.Fatal("dice que no hubo carrera sin haber preguntado:", err)
	}
	x.as[0].lista.Store(true)
	x.reloj.mas(time.Duration(esperaRegistros(x.r.Red.Perfil.Dia)) * time.Second) // ni aunque se canse de esperar
	intento := x.as[0].intento(0, x.reloj.ahora().Unix())
	for proponente(0, intento) != 0 {
		x.reloj.mas(x.as[0].t.Intento)
		intento = x.as[0].intento(0, x.reloj.ahora().Unix())
	}
	if _, ok := x.g[0].La(c.ID); ok {
		t.Fatal("ya la tenía")
	}
	if err := x.as[0].proponer(ctx, 0, intento); err != nil {
		t.Fatal(err)
	}
	if _, ok := x.g[0].La(c.ID); !ok {
		t.Fatal("no se la ha pedido a los demás")
	}
	x.quieto[0].Store(false)
	x.hastaPagada(0, 60)
	if y := x.iguales(0).Ensenado; y == nil || y.Carrera != c.ID {
		t.Fatalf("%+v", y)
	}
}

// Si faltan registros se espera un poco y después se cierra igual, con esa parte a cero. Quien pone una nota falsa no cobra nada.
func TestSiFaltanRegistrosSeCierraIgual(t *testing.T) {
	x := nuevaAula(t, nil)
	c, u := x.carrera("una", x.r.Puestos[0], 0, 100)
	l, _ := filepath.Glob(filepath.Join(c.Dir, premios.DRespuestas, "*"))
	os.Remove(l[0])
	x.todas(u)
	x.epoca(0, x.nodos(3))
	x.madurar(0)
	x.pasos(3, 2*time.Second)
	if _, err := x.as[3].calcularMias(context.Background(), 0); !errors.Is(err, premios.ErrFaltan) {
		t.Fatal("no espera a los registros que faltan:", err)
	}
	x.hastaPagada(0, 200)
	if r := x.iguales(0); r.Ensenado == nil || r.Ensenado.Carrera != "" || r.Ensenado.U.Sign() != 0 || r.Minimo() {
		t.Fatalf("%+v", r.Ensenado)
	}
	if n := x.reloj.ahora().Unix(); n < x.r.Reglas.Madura(0)+esperaRegistros(x.r.Red.Perfil.Dia) {
		t.Error("se ha cerrado sin esperar")
	}
}

// Después de un apagón los puestos son de otra gente. Les esperan semanas que maduraron hace mucho, y de lo que se enseñó en ellas no saben nada. No las cierran a toda prisa sin pagarlo: buscan los registros un
// tiempo, y al que los tiene no le hace falta llegar el primero. Si vuelven a arrancar, el plazo no empieza otra vez.
func TestLosPuestosNuevosBuscanLosRegistros(t *testing.T) {
	for _, aparece := range []bool{true, false} {
		x := nuevaAula(t, nil)
		c, u := x.carrera("una", x.r.Puestos[0], 0, 100)
		x.mesas[7] = []string{u}
		x.quieto[7].Store(true)
		x.epoca(0, x.nodos(3))
		x.madurar(0)
		x.g[7].Paso(t.Context())
		x.mesas[7] = nil
		x.apagado[7].Store(true) // el único que los tiene tarda en aparecer
		x.reloj.mas(time.Duration(20*x.r.Red.Perfil.Dia) * time.Second)
		abre := x.reloj.ahora().Unix()
		for i := range x.as {
			if i != 7 {
				x.cerrar(i)
				if err := errors.Join(os.RemoveAll(filepath.Join(x.banco.dir, fmt.Sprintf("puesto%d", i+1))), os.RemoveAll(filepath.Join(x.banco.dir, fmt.Sprintf("carreras%d", i)))); err != nil {
					t.Fatal(err)
				}
				x.abrir(i)
			}
		}
		x.pasos(4, time.Second)
		if p, err := x.mem.ProximaEpoca(t.Context()); p != 0 || err != nil {
			t.Fatal("han cerrado la semana sin buscar lo que se enseñó")
		}
		x.cerrar(3)
		x.abrir(3)
		if x.as[3].abierto != abre {
			t.Errorf("al volver a arrancar, el plazo empieza otra vez: %d y era %d", x.as[3].abierto, abre)
		}
		if aparece {
			x.apagado[7].Store(false)
			x.quieto[7].Store(false)
		}
		x.hastaPagada(0, 200)
		n := x.reloj.ahora().Unix() - abre
		_, b := x.get(0, "/v1/epocas/0/resumen")
		if si := strings.Contains(string(b), "\nn "+c.ID); si != aparece || !aparece && n < esperaRegistros(x.r.Red.Perfil.Dia) {
			t.Errorf("aparece %v: se paga por enseñar %v, a los %d s", aparece, si, n)
		}
	}
}

// Si la nota de una semana está aprobada y nadie da ya su fichero, se espera un poco y después se cierra sin ella: un fichero perdido no puede dejar a todos sin cobrar para siempre.
func TestSiSePierdeLaNotaSeCierraIgual(t *testing.T) {
	x := nuevaAula(t, nil)
	ctx := t.Context()
	c, u := x.carrera("una", x.r.Puestos[0], 0, 100)
	x.todas(u)
	for _, a := range x.as {
		a.c.Red.Contratos.Registro = "0x" + strings.Repeat("5", 40)
		a.c.Traer = func(context.Context, string, string) ([]byte, error) {
			return nil, errors.New("esta puerta no tiene ese fichero")
		}
	}
	x.epoca(0, x.nodos(3))
	if err := x.mem.Aprobar(ctx, notas.Clave(0), [32]byte{9}, "https://ya.no.esta/nota.json"); err != nil {
		t.Fatal(err)
	}
	x.madurar(0)
	x.pasos(3, 2*time.Second)
	if _, err := x.as[3].calcularMias(ctx, 0); !errors.Is(err, notas.ErrSinFichero) {
		t.Fatal("no espera a la nota que falta:", err)
	}
	x.hastaPagada(0, 200)
	if r := x.iguales(0); r.Ensenado == nil || r.Ensenado.Carrera != c.ID || r.Ensenado.Nota != "" {
		t.Fatalf("%+v", r.Ensenado)
	}
	if n := x.reloj.ahora().Unix(); n < x.r.Reglas.Madura(0)+esperaRegistros(x.r.Red.Perfil.Dia) {
		t.Error("se ha cerrado sin esperar")
	}
	// Ya cerrada, se sabe que esa carrera valía aunque nadie dé su nota: de lo que enseñó se puede seguir.
	if err := x.as[3].CarreraVale(ctx, c.ID, c.Ultimo()); err != nil {
		t.Error("una nota perdida impide seguir desde una carrera que se pagó:", err)
	}
}

// Mientras la IA de todos no cambia, la nota de cada semana vuelve a medir lo aprendido en las anteriores. Eso ya se pagó: los nueve pagan solo lo nuevo, y desde fuera sale lo mismo.
func TestUnaMejoraSePagaUnaSolaVez(t *testing.T) {
	x := nuevaAula(t, nil)
	ctx, ficheros := t.Context(), map[string][]byte{}
	traer := func(_ context.Context, sha, _ string) ([]byte, error) {
		if b := ficheros[sha]; b != nil {
			return b, nil
		}
		return nil, errors.New("esta puerta no tiene ese fichero")
	}
	registro := "0x" + strings.Repeat("5", 40)
	for _, a := range x.as {
		a.c.Red.Contratos.Registro, a.c.Traer = registro, traer
	}
	dicen, pagan := []int64{6000, 8500, 8400}, []int64{6000, 2500, 0}
	var us []string
	nodos := x.nodos(3)
	for i, m := range dicen {
		e := uint32(i)
		c, u := x.carrera(fmt.Sprint("la ", e), x.r.Puestos[i], e, 100)
		us = append(us, u)
		x.todas(us...)
		x.epoca(e, nodos)
		sha := func(que string) string { return sobre.ID([]byte(fmt.Sprint(que, e))) }
		b := notas.Nota{V: 1, Red: strings.ToLower(x.r.Red.Contratos.Liquidador), Semana: e, Carrera: c.ID, Apunte: c.Ultimo(), Despues: sha("lo aprendido"), Ronda: 1, Examen: sha("el examen"), Donde: "https://ejemplo.invalid/x", Mejora: m}.Fichero()
		ficheros[sobre.ID(b)] = b
		crudo, _ := hex.DecodeString(sobre.ID(b))
		if err := x.mem.Aprobar(ctx, notas.Clave(e), [32]byte(crudo), ""); err != nil {
			t.Fatal(err)
		}
	}
	for i := range dicen {
		e := uint32(i)
		x.madurar(e)
		x.hastaPagada(e, 60)
		y := x.iguales(e).Ensenado
		if y == nil || y.Nota == "" || y.Mejora != pagan[i] || y.T != 400 {
			t.Fatalf("semana %d: la nota dice %d y se paga %+v", e, dicen[i], y)
		}
		c := x.fuera(nil)
		c.Reglas.Red.Contratos.Registro, c.Traer = registro, traer
		if r, err := c.Epoca(ctx, e); err != nil || !r.Coincide || r.SinMirar != "" || len(r.Avisos) != 0 {
			t.Errorf("desde fuera, la semana %d no sale igual: %+v %v", e, r, err)
		}
	}
}

// Una semana en la que solo se enseña también paga, y no deja sin nadie que repase a las que vienen después. Las cuentas de la empresa y quien puso notas falsas, nada.
func TestSoloEnsenar(t *testing.T) {
	x := nuevaAula(t, func(p *perfil.Perfil) { p.Ensenar.Meta = 100 })
	c := falsa.Nueva(t.TempDir(), "una", x.r.Puestos[5], "")
	a, b, d := x.alumno("a"), x.alumno("b"), x.alumno("d")
	_, n := c.Paso(x.ms(0, 0.5), true, []falsa.Aporte{{Quien: a, Fichas: 100, Por: b}, {Quien: b, Fichas: 60, Por: a}, {Quien: d, Fichas: 500, Por: a}, {Quien: x.r.Empresa, Fichas: 900, Por: b}})
	x.malas[n[2]] = true
	s := httptest.NewServer(c)
	defer s.Close()
	x.todas(s.URL)
	x.madurar(0)
	x.hastaPagada(0, 60)
	r := x.iguales(0)
	if y := r.Ensenado; y == nil || y.T != 160 || len(y.Cuentas) != 2 || r.Minimo() || !r.SinPuntos() || len(r.Pagos) != 2 {
		t.Fatalf("%+v, %d pagos", y, len(r.Pagos))
	}
	e, _, err := x.as[2].alm.epoca(0)
	if err != nil || e.Minimo || !e.SinPuntos || e.daHistoria() {
		t.Errorf("%+v %v", e, err)
	}
}

// Unos registros que no cumplen las reglas de la carrera no se pagan, y no hace falta esperar a nada.
func TestUnaCarreraQueNoCuadraNoSePaga(t *testing.T) {
	x := nuevaAula(t, nil)
	_, u := x.carrera("una", x.r.Puestos[0], 0, 100)
	x.no = fmt.Errorf("%w: un relevo sin votos", carreras.ErrNoCuadra)
	x.todas(u)
	x.epoca(0, x.nodos(3))
	x.madurar(0)
	x.hastaPagada(0, 60)
	if y := x.iguales(0).Ensenado; y == nil || y.Carrera != "" {
		t.Fatalf("%+v", y)
	}
	for _, no := range []error{x.no, nil} { // si a quien mira desde fuera le cuadra, las cuentas son esas y se avisa de lo que dejaron sin pagar
		x.no = no
		r, err := x.fuera(nil).Epoca(context.Background(), 0)
		if avisa := err == nil && strings.Contains(strings.Join(r.Avisos, " "), "los puestos enseñan hoy los registros"); err != nil || !r.Coincide || avisa != (no == nil) {
			t.Errorf("con %v: %v %+v", no, err, r)
		}
	}
	if n := x.reloj.ahora().Unix(); n > x.r.Reglas.Madura(0)+15*x.r.Red.Perfil.Dia {
		t.Error("ha esperado sin motivo")
	}
}
