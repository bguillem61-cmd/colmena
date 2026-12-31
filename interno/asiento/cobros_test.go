package asiento

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// En una prueba cerrada los puestos solo dan acuse a las altas de las cuentas de la lista y a las del proyecto. Sin
// acuses no hay alta, y sin alta nada de lo que haga ese ordenador cuenta.
func TestPruebaCerradaSoloAdmiteSuLista(t *testing.T) {
	var nuestra, ajena, empresa *redfalsa.Nodo
	b := nuevoBanco(t)
	nuestra, ajena, empresa = b.r.Nodo("nuestra"), b.r.Nodo("ajena"), b.r.Nodo("empresa")
	for _, a := range b.as { // como si red.json trajera la lista
		a.c.Red.CuentasAdmitidas = []string{sobre.Dir(nuestra.DirCuenta())}
		a.c.Red.CuentasEmpresa = append(slices.Clone(a.c.Red.CuentasEmpresa), sobre.Dir(empresa.DirCuenta()))
	}
	desde, _ := b.r.Reglas.Turnos(0)
	for quien, n := range map[*redfalsa.Nodo]int{nuestra: 9, empresa: 9, ajena: 0} {
		if f := b.acuses(quien.Alta(desde, 4), todos()...); len(f.Acuses) != n {
			t.Errorf("%s: %d acuses, y debían ser %d", sobre.Dir(quien.DirCuenta()), len(f.Acuses), n)
		}
	}
	n, e := b.post(0, "/v1/objetos", cuerpoSobre{ajena.Alta(desde, 4)}, nil)
	if n != http.StatusForbidden || e.Error != "cerrada" || !strings.Contains(e.Detalle, "prueba cerrada") {
		t.Fatalf("%d %+v", n, e)
	}
}

// bolsa añade a la cadena de mentira una cartera que paga comisiones y apunta lo que se gasta en cobros.
type bolsa struct {
	cadena.Cadena
	leidas *atomic.Int64 // veces que se pregunta si alguien ha cobrado
	mu     *sync.Mutex
	saldo  *big.Int
	por    *big.Int // lo que cuesta cada cuenta
	lotes  *[]int
}

func (b bolsa) Fondos(context.Context) (cadena.Fondos, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return cadena.Fondos{Cuenta: common.Address{7}, Saldo: new(big.Int).Set(b.saldo), Precio: big.NewInt(20_000_000)}, nil
}

func (b bolsa) Cobrada(ctx context.Context, e uint32, c common.Address) (bool, error) {
	b.leidas.Add(1)
	return b.Cadena.Cobrada(ctx, e, c)
}

func (b bolsa) Cobrar(ctx context.Context, l []cadena.Cobro) (string, error) {
	b.mu.Lock()
	b.saldo.Sub(b.saldo, new(big.Int).Mul(b.por, big.NewInt(int64(len(l)))))
	*b.lotes = append(*b.lotes, len(l))
	b.mu.Unlock()
	return b.Cadena.Cobrar(ctx, l)
}

// conBolsa da la misma cartera a los nueve puestos.
func conBolsa(b *banco, saldo *big.Int) (lotes *[]int) {
	mu, l := &sync.Mutex{}, &[]int{}
	x := new(big.Int).Set(saldo)
	b.conf = func(_ int, c *Config) {
		c.Cadena = bolsa{c.Cadena, new(atomic.Int64), mu, x, cadena.Prever(c.Red.Perfil, 0, 0, 1, nil).Cobro, l}
	}
	return l
}

// trabajo de un ordenador que solo gana un punto por intento: lo mínimo para cobrar algo.
func polvo(n *redfalsa.Nodo, turno uint64) tipos.Sobre {
	return redfalsa.Cerrar(n.K, tipos.TRecibo, n.Trabajo(turno, 1, func(tipos.Ejercicio, int, int) tipos.Intento {
		f := make([]int32, redfalsa.FichasPara(1))
		return tipos.Intento{F: f, X: "eog", W: redfalsa.Evidencia(len(f))}
	}))
}

// Quien crea muchas cuentas con casi nada de trabajo no gasta la comisión de todos: a esas no se les entrega. Su parte
// sigue siendo suya, la página se la enseña con su prueba y la puede cobrar cuando quiera.
func TestElPolvoNoGastaComision(t *testing.T) {
	var lotes *[]int
	b := nuevoBanco(t, func(o *redfalsa.Opciones, b *banco) {
		o.Fin, o.Perfil.MetaFichas = 0, 200_000 // mínimo: 20 fichas
		lotes = conBolsa(b, big.NewInt(1e18))
	})
	nodos := b.nodos(3)
	desde, hasta := b.r.Reglas.Turnos(0)
	motas := []*redfalsa.Nodo{b.r.Nodo("mota0"), b.r.Nodo("mota1")}
	for _, m := range motas {
		b.entregar(m.Alta(desde+1, 1))
	}
	for x := desde; x < hasta; x++ {
		var l []tipos.Sobre
		if x == desde+1 {
			b.reloj.en(b.r.Reglas.InicioTurno(x+1)-1, 0)
			for _, m := range motas {
				l = append(l, polvo(m, x))
				b.entregar(l[len(l)-1])
			}
		}
		b.turno(x, nodos, 1)
		b.confirmar(l...)
	}
	b.madurar(0)
	b.hastaPagada(0, 60)
	r := b.iguales(0)
	if len(r.Pagos) != 5 {
		t.Fatalf("pagos %d", len(r.Pagos))
	}
	if !slices.Equal(*lotes, []int{3}) {
		t.Fatalf("solo se debía pagar la comisión de las tres cuentas que han trabajado: %v", *lotes)
	}
	ctx := context.Background()
	for i := range b.as {
		_, d := b.get(i, "/v1/cuentas/"+sobre.Dir(motas[0].DirCuenta()))
		var v CuentaVista
		json.Unmarshal(d, &v)
		if len(v.Pagos) != 1 || v.Pagos[0].Cobrada || v.Listo == "0" || len(v.Pagos[0].Prueba) == 0 {
			t.Fatalf("puesto %d: lo que no se entrega debe verse como pendiente: %s", i+1, d)
		}
		_, d = b.get(i, "/v1/cuentas/"+sobre.Dir(nodos[0].DirCuenta()))
		if json.Unmarshal(d, &v); !v.Pagos[0].Cobrada {
			t.Fatalf("puesto %d: %s", i+1, d)
		}
	}
	// Esa página la puede pedir cualquiera sin parar, y lo pequeño se queda pendiente: no se pregunta a la cadena cada vez.
	leidas := b.as[0].c.Cadena.(bolsa).leidas
	antes := leidas.Load()
	var v CuentaVista
	for range 50 {
		var err error
		if v, err = b.as[0].Cuenta(ctx, motas[0].DirCuenta()); err != nil || len(v.Pagos) != 1 || v.Pagos[0].Cobrada || len(v.Pagos[0].Prueba) == 0 {
			t.Fatal(v, err)
		}
	}
	if n := leidas.Load() - antes; n > 1 {
		t.Fatalf("50 visitas seguidas a la misma cuenta son %d lecturas de la cadena", n)
	}
	// Con lo que enseña, esa persona cobra por su cuenta.
	c, err := v.Cobros(motas[0].DirCuenta())
	if err != nil || len(c) != 1 {
		t.Fatal(c, err)
	}
	if _, err := b.mem.Cobrar(ctx, c); err != nil {
		t.Fatal(err)
	}
	b.pasos(1, 2*time.Minute) // lo que se acaba de mirar vale un rato
	if v, err = b.as[1].Cuenta(ctx, motas[0].DirCuenta()); err != nil || !v.Pagos[0].Cobrada || v.Listo != "0" {
		t.Fatal(v, err)
	}
}

// El dinero reservado para publicar no se toca: sin nada que sobre, las cuentas se publican y se pagan igual, y las
// entregas esperan. El estado del puesto lo dice. Cuando llega dinero, se entrega lo atrasado.
func TestSinDineroSePublicaIgualYSeAvisa(t *testing.T) {
	var lotes *[]int
	var b *banco
	pf := *perfilPrueba()
	reserva := cadena.Prever(pf, 0, 0, 1, nil).Reserva
	b = nuevoBanco(t, func(o *redfalsa.Opciones, b *banco) {
		o.Fin = 0
		lotes = conBolsa(b, new(big.Int).Sub(reserva, big.NewInt(1)))
	})
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.madurar(0)
	b.hastaPagada(0, 60)
	if len(*lotes) != 0 {
		t.Fatalf("se ha gastado en cobros lo reservado para publicar: %v", *lotes)
	}
	e := b.as[0].Estado()
	if e.Comision == nil || e.Comision.Alcanza || e.Comision.Cobros != 0 {
		t.Fatalf("el estado debe decir que no alcanza: %+v", e.Comision)
	}
	if !slices.ContainsFunc(e.Problemas, func(p Problema) bool {
		return p.Asunto == "dinero" && strings.Contains(p.Texto, "no le llega para publicar")
	}) {
		t.Fatalf("falta el aviso: %+v", e.Problemas)
	}
	x := b.as[0].c.Cadena.(bolsa)
	x.mu.Lock()
	x.saldo.SetInt64(1e18)
	x.mu.Unlock()
	b.pasos(8, 4*time.Second)
	b.cobrado(b.iguales(0))
	if e := b.as[0].Estado(); !e.Comision.Alcanza || slices.ContainsFunc(e.Problemas, func(p Problema) bool { return p.Asunto == "dinero" }) {
		t.Fatalf("con dinero ya no debe avisar: %+v", e)
	}
}

func TestElegirCobros(t *testing.T) {
	pago := func(n byte, puntos, fichas int64) libro.Pago {
		return libro.Pago{Cuenta: common.Address{n}, Puntos: puntos, Nuevas: new(big.Int), Uso: new(big.Int).Mul(big.NewInt(fichas), libro.WeiPorFicha)}
	}
	l := elegirCobros([]libro.Pago{pago(1, 199, 0), pago(2, 200, 0), pago(3, 5000, 0), pago(4, 0, 900), pago(5, 150, 50), pago(6, 1, 0)}, 200)
	var orden []byte
	for _, p := range l {
		orden = append(orden, p.Cuenta[0])
	}
	if !slices.Equal(orden, []byte{3, 4, 2, 5}) { // de más a menos; con lo mismo, por dirección
		t.Fatal(orden)
	}
	for n, m := range map[string]int64{"local": 0, "ensayo-cerrado": 0, "ensayo-publico": 200, "definitivo": 200} {
		if x := minPuntosCobro(perfil.Perfiles[n]); x != m {
			t.Errorf("%s: mínimo %d", n, x)
		}
	}
}

// Que los demás puestos no contesten a la primera no es un problema: puede que acaben de encenderse, ellos o este. Si siguen así, se dice, y se deja de decir en cuanto vuelven.
func TestSeAvisaSiLosPuestosSiguenSinContestar(t *testing.T) {
	b := nuevoBanco(t)
	b.pasos(2, 4*time.Second)
	avisa := func() bool {
		b.reloj.mas(10 * time.Minute)
		b.as[0].copiar(t.Context())
		return slices.ContainsFunc(b.as[0].Estado().Problemas, func(p Problema) bool { return p.Asunto == "puestos" })
	}
	apaga := func(si bool) {
		for i := 5; i < 9; i++ {
			b.apagado[i].Store(si)
		}
	}
	if avisa() {
		t.Fatal("contestan todos")
	}
	apaga(true)
	if avisa() {
		t.Error("a la primera aún no es un problema")
	}
	if !avisa() {
		t.Error("siguen sin contestar, y no lo dice")
	}
	apaga(false)
	if avisa() {
		t.Error("ya han vuelto")
	}
}
