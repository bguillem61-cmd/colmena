package cadena

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"testing"

	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

var seis = []int{0, 1, 2, 3, 4, 5}

func TestDespliegue(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	for _, s := range m.informe.Comprobado {
		t.Log("comprobado:", s)
	}
	t.Logf("coste %s en %d transacciones: %+v", Ether(m.informe.Coste), len(m.informe.Transacciones), m.informe.Transacciones)
	if len(m.informe.Comprobado) != 8 || !m.informe.SoloUno || len(m.informe.Transacciones) != 2 {
		t.Fatalf("informe incompleto: %+v", m.informe)
	}
	if m.informe.Coste.Cmp(m.informe.Estimado.Maximo) > 0 || m.informe.Coste.Sign() <= 0 {
		t.Fatalf("ha costado %s y el máximo previsto era %s", m.informe.Coste, m.informe.Estimado.Maximo)
	}
	t.Logf("previsto %s, máximo %s", Ether(m.informe.Estimado.Previsto), Ether(m.informe.Estimado.Maximo))
	k := m.red.Contratos
	for _, d := range []string{k.Liquidador, k.Moneda, k.Caja, k.Boveda, k.Fondo, k.Registro} {
		if d != strings.ToLower(d) || !common.IsHexAddress(d) {
			t.Fatalf("dirección mal escrita: %q", d)
		}
	}
	if !m.c.SoloUno() {
		t.Fatal("con un solo punto de acceso hay que decirlo")
	}
	// red.json que no coincide con los contratos: no se abre.
	for nombre, cambia := range map[string]func(*mundo){
		"genesis": func(m *mundo) { m.red.Contratos.Genesis++ },
		"fin":     func(m *mundo) { m.red.Contratos.Fin = 5 },
		"candado": func(m *mundo) { m.red.Contratos.AperturaMaxima = m.red.Contratos.Genesis + 10 },
		"dia":     func(m *mundo) { m.red.Perfil.Dia = 4 },
		"moneda":  func(m *mundo) { m.red.Contratos.Moneda = k.Caja },
		"código":  func(m *mundo) { m.red.Contratos.Liquidador = "0x00000000000000000000000000000000000000aa" },
		"cadena":  func(m *mundo) { m.red.CadenaID = 1 },
	} {
		otro := *m
		cambia(&otro)
		if c, err := Abrir(context.Background(), otro.red, nil); err == nil || c != nil {
			t.Errorf("%s: se ha abierto un red.json falso", nombre)
		} else {
			t.Logf("%s: %v", nombre, err)
		}
	}
}

// En la moneda definitiva la empresa tiene que ser un contrato de verdad. Se mira antes de calcular y de gastar nada.
func TestLaEmpresaDelDefinitivoEsUnContrato(t *testing.T) {
	url := anvil(t)
	ctx := context.Background()
	cfg := ConfigDespliegue{Perfil: perfil.Perfiles["definitivo"], RPC: []string{url}, CadenaID: CadenaArbitrum, Clave: pagador(t, url),
		Nombre: "PRUEBA", Simbolo: "PRUEBA"}
	_, cfg.Empresa = clave(t)
	for i := range cfg.Asientos {
		_, cfg.Asientos[i] = clave(t)
	}
	poner := func(codigo string) {
		t.Helper()
		_, err := pedir(url, "anvil_setCode", cfg.Empresa, codigo)
		debe(t, err)
	}
	prestado := "0xef0100" + strings.Repeat("11", 20)
	for _, codigo := range []string{"0x", prestado} {
		poner(codigo)
		if _, err := EstimarDespliegue(ctx, cfg); !errors.Is(err, ErrEmpresaSinContrato) {
			t.Fatalf("con el código %s calcula: %v", codigo, err)
		}
		if k, inf, err := Desplegar(ctx, cfg); !errors.Is(err, ErrEmpresaSinContrato) || len(inf.Transacciones) != 0 || k.Liquidador != "" {
			t.Fatalf("con el código %s despliega: %v %+v", codigo, err, inf)
		}
	}
	// Un ensayo sí admite una cuenta normal.
	ensayo := cfg
	ensayo.Perfil = perfil.Perfiles["ensayo-cerrado"]
	if _, err := EstimarDespliegue(ctx, ensayo); err != nil {
		t.Fatal(err)
	}
	poner("0x6000")
	k, _, err := Desplegar(ctx, cfg)
	debe(t, err)
	if k.AperturaMaxima != k.Genesis+365*86400 {
		t.Fatalf("%+v", k)
	}
}

func numeroAlAzar() (n [32]byte) {
	rand.Read(n[:])
	return n
}

// autorizar firma un envío como lo haría la cartera de una persona.
func (m *mundo) autorizar(k *ecdsa.PrivateKey, a common.Address, v *big.Int, dura int64) (Autorizacion, []byte) {
	m.t.Helper()
	h := m.hora()
	au := Autorizacion{De: crypto.PubkeyToAddress(k.PublicKey), A: a, Valor: v, Desde: h - 60, Hasta: h + dura, Numero: numeroAlAzar()}
	r, err := ResumenDeAutorizacion(42161, m.c.Direccion(cMoneda), m.c.nombre, au)
	debe(m.t, err)
	f, err := FirmarResumen(k, r)
	debe(m.t, err)
	return au, f
}

func entregar(c Cadena, a Autorizacion, f []byte) (string, error) {
	return c.TransferirConFirma(context.Background(), a.De, a.A, a.Valor, a.Desde, a.Hasta, a.Numero, f)
}

func igual(t testing.TB, que string, tiene, debia *big.Int) {
	t.Helper()
	if tiene.Cmp(debia) != 0 {
		t.Fatalf("%s: %s, debía ser %s", que, tiene, debia)
	}
}

func esperaError(t testing.TB, err, debia error) {
	t.Helper()
	if !errors.Is(err, debia) {
		t.Fatalf("error %v, se esperaba %v", err, debia)
	}
}

func esperaRechazo(t testing.TB, err error, nombre string) {
	t.Helper()
	if r, si := EsRechazo(err); !si || r.Nombre != nombre {
		t.Fatalf("error %v, se esperaba el rechazo %s", err, nombre)
	}
}

func bien(t testing.TB, tx string, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if tx == "" {
		t.Fatal("no se ha enviado ninguna transacción")
	}
}

// publicarYFinalizar hace una época completa y devuelve sus cobros.
func (m *mundo) publicarYFinalizar(e uint32, u, uso *big.Int, cuentas ...common.Address) []Cobro {
	m.t.Helper()
	ctx := context.Background()
	if madura := m.red.Contratos.Genesis + (int64(e)+1)*7*m.red.Perfil.Dia + 30*m.red.Perfil.Dia; m.hora() < madura {
		m.ir(madura)
	}
	a, cobros := pagos(m.t, e, u, uso, cuentas...)
	i := Informe{Epoca: e, U: u, Uso: uso, Raiz: a.Raiz(), Datos: [32]byte{9}}
	r, err := m.c.ResumenInforme(ctx, i)
	debe(m.t, err)
	tx, err := m.c.Publicar(ctx, i, firmas(m.t, m.sillas, r, seis...))
	bien(m.t, tx, err)
	m.pasar(3 * m.red.Perfil.Dia)
	tx, err = m.c.Finalizar(ctx)
	bien(m.t, tx, err)
	return cobros
}

func TestCiclo(t *testing.T) {
	for _, nombre := range []string{"normal", "ensayo", "cerrada"} {
		p := perfilPrueba
		switch nombre {
		case "ensayo":
			p.DuracionDias = 180
		case "cerrada":
			p.CerradaDia = 365
		}
		t.Run(nombre, func(t *testing.T) { ciclo(t, nuevoMundo(t, p), nombre == "ensayo", nombre != "normal") })
	}
}

func ciclo(t *testing.T, m *mundo, ensayo, cerrada bool) {
	ctx := context.Background()
	c, dia := m.c, m.red.Perfil.Dia
	otro := m.abrir(pagador(t, m.url)) // un segundo servidor, con su propia cartera
	k1, p1 := clave(t)
	_, p2 := clave(t)
	_, p3 := clave(t)

	pres, err := c.Presupuesto(ctx, 0)
	debe(t, err)
	igual(t, "presupuesto", pres, PresupuestoDe(cero, 0))
	u := new(big.Int).Quo(pres, big.NewInt(2))
	arbol, cobros := pagos(t, 0, u, cero, p1, p2, p3)
	inf := Informe{Epoca: 0, U: u, Uso: cero, Raiz: arbol.Raiz(), Datos: [32]byte{1, 2, 3}}
	r, err := c.ResumenInforme(ctx, inf)
	debe(t, err)

	// Nada pendiente todavía.
	pen, err := c.Pendiente(ctx)
	debe(t, err)
	if pen.Hay {
		t.Fatal("no debía haber nada pendiente")
	}
	_, err = c.ResumenVeto(ctx)
	esperaError(t, err, ErrNadaPendiente)
	_, err = c.Finalizar(ctx)
	esperaError(t, err, ErrNadaPendiente)

	// Demasiado pronto, con pocas firmas y con una firma cambiada de sitio.
	_, err = c.Publicar(ctx, inf, firmas(t, m.sillas, r, seis...))
	esperaRechazo(t, err, "EpocaSinMadurar")
	m.ir(m.red.Contratos.Genesis + 37*dia)
	_, err = c.Publicar(ctx, inf, firmas(t, m.sillas, r, 0, 1, 2, 3, 4))
	esperaRechazo(t, err, "FaltanFirmas")
	mala := firmas(t, m.sillas, r, seis...)
	mala[0], mala[1] = mala[1], mala[0]
	_, err = c.Publicar(ctx, inf, mala)
	esperaRechazo(t, err, "FirmaInvalida")
	t.Log("ejemplo de mensaje:", err)

	// Publicar, y que otro publique lo mismo a la vez no es un fallo.
	f := firmas(t, m.sillas, r, seis...)
	tx, err := c.Publicar(ctx, inf, f)
	bien(t, tx, err)
	if tx, err := otro.Publicar(ctx, inf, f); tx != "" || err != nil {
		t.Fatalf("publicar lo ya publicado: %q %v", tx, err)
	}
	if pen, err = c.Pendiente(ctx); err != nil || !pen.Hay || !mismoInforme(pen.Informe, inf) || pen.ID != r || pen.FinVentana < m.hora()+3*dia-1 {
		t.Fatalf("pendiente: %+v %v", pen, err)
	}

	// Veto con tres firmas: las firmas viejas ya no sirven y hacen falta ocho y «firme».
	v, err := c.ResumenVeto(ctx)
	debe(t, err)
	_, err = c.Vetar(ctx, firmas(t, m.sillas, v, 6, 7))
	esperaRechazo(t, err, "FaltanFirmas")
	tx, err = c.Vetar(ctx, firmas(t, m.sillas, v, 6, 7, 8))
	bien(t, tx, err)
	if n, err := c.Vetos(ctx, 0); err != nil || n != 1 {
		t.Fatalf("vetos: %d %v", n, err)
	}
	_, err = c.Publicar(ctx, inf, f)
	esperaRechazo(t, err, "FirmaInvalida")
	inf.Firme = true
	r2, err := c.ResumenInforme(ctx, inf)
	debe(t, err)
	if r2 == r {
		t.Fatal("tras un veto el texto que se firma debe cambiar")
	}
	_, err = c.Publicar(ctx, inf, firmas(t, m.sillas, r2, 0, 1, 2, 3, 4, 5, 6))
	esperaRechazo(t, err, "FaltanFirmas")
	tx, err = c.Publicar(ctx, inf, firmas(t, m.sillas, r2, 0, 1, 2, 3, 4, 5, 6, 7))
	bien(t, tx, err)
	v, err = c.ResumenVeto(ctx)
	debe(t, err)
	_, err = c.Vetar(ctx, firmas(t, m.sillas, v, 6, 7, 8))
	esperaRechazo(t, err, "NoSePuedeVetar")

	// Finalizar: antes de tiempo no; después sí; y si otro llega antes, tampoco es un fallo.
	_, err = c.Finalizar(ctx)
	esperaError(t, err, ErrVentanaAbierta)
	_, err = otro.Pendiente(ctx)
	debe(t, err)
	m.pasar(3 * dia)
	tx, err = c.Finalizar(ctx)
	bien(t, tx, err)
	if tx, err := otro.Finalizar(ctx); tx != "" || err != nil {
		t.Fatalf("finalizar lo ya finalizado: %q %v", tx, err)
	}
	if hay, e, err := c.UltimaFinalizada(ctx); err != nil || !hay || e != 0 {
		t.Fatal("no consta como finalizada", hay, e, err)
	}
	if n, err := c.ProximaEpoca(ctx); err != nil || n != 1 {
		t.Fatal("próxima época", n, err)
	}
	if x, err := c.Presupuesto(ctx, 0); err != nil || x.Cmp(pres) != 0 {
		t.Fatalf("el presupuesto de una época ya pagada debe ser el de entonces: %s, era %s (%v)", x, pres, err)
	}
	if x, err := c.Raiz(ctx, 0); err != nil || x != arbol.Raiz() {
		t.Fatal("raíz", err)
	}
	if tx, err := c.Publicar(ctx, inf, f); tx != "" || err != nil {
		t.Fatalf("publicar algo ya finalizado: %q %v", tx, err)
	}

	// Reparto 17/2/1 y cobro.
	mon, err := c.Moneda(ctx)
	debe(t, err)
	igual(t, "creadas", mon.Creadas, new(big.Int).Mul(u, big.NewInt(20)))
	igual(t, "caja", mon.Caja, new(big.Int).Mul(u, big.NewInt(17)))
	igual(t, "empresa", mon.Empresa, new(big.Int).Mul(u, big.NewInt(2)))
	igual(t, "fondo", mon.Fondo, u)
	falso := append([]Cobro(nil), cobros...)
	falso[1].Pago.Nuevas = new(big.Int).Add(falso[1].Pago.Nuevas, big.NewInt(1))
	// Una cuenta con datos falsos no estropea a las demás: se paga al resto y se dice cuál ha sido.
	var malos *ErrCobros
	tx, err = c.Cobrar(ctx, falso[:2])
	if tx == "" || !errors.As(err, &malos) || len(malos.Malos) != 1 || malos.Malos[0].Cobro.Pago.Cuenta != p2 || !errors.Is(err, ErrPruebaMala) {
		t.Fatalf("cobro con uno falso: %q %v", tx, err)
	}
	t.Log("cobro falso:", err)
	if si, err := c.Cobrada(ctx, 0, p1); err != nil || !si {
		t.Fatal("p1 no consta como cobrada", err)
	}
	if si, err := c.Cobrada(ctx, 0, p2); err != nil || si {
		t.Fatal("p2 consta como cobrada con datos falsos", err)
	}
	tx, err = c.Cobrar(ctx, cobros[:2])
	bien(t, tx, err)
	tx, err = otro.Cobrar(ctx, cobros) // las dos primeras ya están pagadas: solo paga la tercera
	bien(t, tx, err)
	if tx, err := c.Cobrar(ctx, cobros); tx != "" || err != nil {
		t.Fatalf("cobrar lo ya cobrado: %q %v", tx, err)
	}
	for _, x := range cobros {
		s, err := c.Saldo(ctx, x.Pago.Cuenta)
		debe(t, err)
		igual(t, "saldo", s, x.Pago.Nuevas)
	}

	// Recargar es enviar a la Caja con una firma; paga la comisión otro.
	recarga := new(big.Int).Quo(cobros[0].Pago.Nuevas, big.NewInt(4))
	au, fa := m.autorizar(k1, c.Direccion(cCaja), recarga, 900)
	tx, err = entregar(c, au, fa)
	bien(t, tx, err)
	_, err = entregar(otro, au, fa)
	esperaError(t, err, ErrAutorizacionUsada)
	cargado, err := c.Cargado(ctx, p1)
	debe(t, err)
	igual(t, "cargado", cargado, recarga)
	disp, err := c.Disponible(ctx)
	debe(t, err)
	igual(t, "disponible", disp, recarga)
	au, fa = m.autorizar(k1, c.Direccion(cCaja), recarga, 30)
	m.pasar(40)
	_, err = entregar(c, au, fa)
	esperaRechazo(t, err, "AutorizacionFueraDeHora")
	au, fa = m.autorizar(k1, c.Direccion(cCaja), recarga, 900)
	au.Valor = new(big.Int).Add(au.Valor, big.NewInt(1))
	_, err = entregar(c, au, fa)
	esperaRechazo(t, err, "FirmaInvalida")
	au, fa = m.autorizar(k1, c.Direccion(cCaja), tope, 900)
	_, err = entregar(c, au, fa)
	esperaError(t, err, ErrSinSaldo)
	t.Log("sin saldo:", err)

	// Enviar a otra persona: permitido en una moneda abierta, imposible cerrada y en un ensayo.
	au, fa = m.autorizar(k1, p2, big.NewInt(1000), 900)
	tx, err = entregar(c, au, fa)
	if cerrada {
		esperaError(t, err, ErrCerrada)
		t.Log("envío con la moneda cerrada:", err)
	} else {
		bien(t, tx, err)
	}

	// Segunda época, con uso: cerrada se destruye entero; abierta, el 30 %.
	e2 := uint32((m.hora() - m.red.Contratos.Genesis) / (7 * dia))
	uso := new(big.Int).Quo(recarga, big.NewInt(2))
	quema, err := c.QuemaDe(ctx, e2, uso)
	debe(t, err)
	reparto := new(big.Int).Sub(uso, quema)
	if cerrada != (reparto.Sign() == 0) {
		t.Fatalf("de %s de uso se reparten %s", uso, reparto)
	}
	pres, err = c.Presupuesto(ctx, e2)
	debe(t, err)
	antes, err := c.Moneda(ctx)
	debe(t, err)
	inf2 := func() []Cobro {
		// el árbol reparte solo la parte del uso que no se destruye
		a, cob := pagos(t, e2, pres, reparto, p1, p2)
		m.ir(m.red.Contratos.Genesis + (int64(e2)+1)*7*dia + 30*dia)
		i := Informe{Epoca: e2, U: pres, Uso: uso, Raiz: a.Raiz(), Datos: [32]byte{4}}
		r, err := c.ResumenInforme(ctx, i)
		debe(t, err)
		demas := i
		demas.Uso = new(big.Int).Add(disp, big.NewInt(1))
		rd, err := c.ResumenInforme(ctx, demas)
		debe(t, err)
		_, err = c.Publicar(ctx, demas, firmas(t, m.sillas, rd, seis...))
		esperaRechazo(t, err, "UsoExcesivo")
		tx, err := c.Publicar(ctx, i, firmas(t, m.sillas, r, seis...))
		bien(t, tx, err)
		m.pasar(3 * dia)
		tx, err = c.Finalizar(ctx)
		bien(t, tx, err)
		return cob
	}()
	tx, err = c.Cobrar(ctx, inf2)
	bien(t, tx, err)
	mon, err = c.Moneda(ctx)
	debe(t, err)
	igual(t, "destruidas", new(big.Int).Sub(mon.Creadas, mon.EnCirculacion), quema)
	igual(t, "creadas", mon.Creadas, new(big.Int).Add(antes.Creadas, new(big.Int).Mul(pres, big.NewInt(20))))
	for e, debia := range map[uint32]*big.Int{0: PresupuestoDe(cero, 0), e2: pres, e2 - 1: cero, e2 + 1: PresupuestoDe(mon.Creadas, e2+1)} {
		if x, err := c.Presupuesto(ctx, e); err != nil || x.Cmp(debia) != 0 {
			t.Fatalf("presupuesto de la época %d: %s, debía ser %s (%v)", e, x, debia, err)
		}
	}
	if d, err := c.Disponible(ctx); err != nil || d.Cmp(new(big.Int).Sub(disp, uso)) != 0 {
		t.Fatal("disponible tras el uso", d, err)
	}

	// Todo lo que queda en la Caja está explicado: lo comprometido más lo disponible.
	sillas, err := c.Asientos(ctx)
	debe(t, err)
	for i, s := range sillas {
		if s.Quien != crypto.PubkeyToAddress(m.sillas[i].PublicKey) || s.Merito {
			t.Fatalf("puesto %d: %+v", i, s)
		}
	}

	if !ensayo {
		return
	}
	// Llega la fecha final: nada se crea ni se mueve.
	uf := new(big.Int).Quo(pres, big.NewInt(2))
	ef := e2 + 1
	a, _ := pagos(t, ef, uf, cero, p1)
	m.ir(m.red.Contratos.Genesis + (int64(ef)+1)*7*dia + 30*dia)
	i := Informe{Epoca: ef, U: uf, Uso: cero, Raiz: a.Raiz(), Datos: [32]byte{5}}
	r, err = c.ResumenInforme(ctx, i)
	debe(t, err)
	tx, err = c.Publicar(ctx, i, firmas(t, m.sillas, r, seis...))
	bien(t, tx, err)
	m.ir(m.red.Contratos.Fin)
	_, err = c.Finalizar(ctx)
	esperaError(t, err, ErrEnsayoTerminado)
	au, fa = m.autorizar(k1, c.Direccion(cCaja), big.NewInt(1), 900)
	_, err = entregar(c, au, fa)
	esperaError(t, err, ErrEnsayoTerminado)
	t.Log("fin del ensayo:", err)
}

func TestSillas(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	ctx, dia := context.Background(), m.red.Perfil.Dia
	k, quien := clave(t)
	dinero(t, m.url, quien)
	pres := PresupuestoDe(cero, 0)
	cobros := m.publicarYFinalizar(0, pres, cero, quien)
	tx, err := m.c.Cobrar(ctx, cobros)
	bien(t, tx, err)
	yo := m.abrir(k)

	_, err = yo.Aspirar(ctx, 8)
	esperaRechazo(t, err, "SillaOcupada")
	// El puesto 9 (índice 8) no firmó: a los 60 DIA está callado. Si da señales, sigue siendo suyo.
	dueno := m.abrir(m.sillas[8])
	dinero(t, m.url, dueno.em.quien)
	m.pasar(61 * dia)
	tx, err = dueno.Presente(ctx)
	bien(t, tx, err)
	_, err = yo.Aspirar(ctx, 8)
	esperaRechazo(t, err, "SillaOcupada")
	tx, err = yo.Presente(ctx) // sin silla no renueva nada, solo dice que acepta que la nombren
	bien(t, tx, err)

	m.pasar(61 * dia)
	tx, err = yo.Aspirar(ctx, 8)
	bien(t, tx, err)
	_, err = m.c.Ocupar(ctx, 8)
	esperaRechazo(t, err, "DemasiadoPronto")
	m.pasar(7 * dia)
	tx, err = m.c.Ocupar(ctx, 8)
	bien(t, tx, err)
	l, err := m.c.Asientos(ctx)
	debe(t, err)
	if l[8].Quien != quien || !l[8].Merito || l[8].Hasta < m.hora()+365*dia-5 {
		t.Fatalf("no se ha sentado: %+v", l[8])
	}
	// Quien se ha sentado ya firma como los demás.
	sillas := m.sillas
	sillas[8] = k
	e := uint32((m.hora() - m.red.Contratos.Genesis) / (7 * dia))
	m.ir(m.red.Contratos.Genesis + (int64(e)+1)*7*dia + 30*dia)
	a, _ := pagos(t, e, pres, cero, quien)
	pre, err := m.c.Presupuesto(ctx, e)
	debe(t, err)
	i := Informe{Epoca: e, U: pre, Uso: cero, Raiz: a.Raiz()}
	r, err := m.c.ResumenInforme(ctx, i)
	debe(t, err)
	_, err = m.c.Publicar(ctx, i, firmas(t, m.sillas, r, 3, 4, 5, 6, 7, 8))
	esperaRechazo(t, err, "FirmaInvalida")
	tx, err = m.c.Publicar(ctx, i, firmas(t, sillas, r, 3, 4, 5, 6, 7, 8))
	bien(t, tx, err)
}

func TestSoloLectura(t *testing.T) {
	m := nuevoMundo(t, perfilPrueba)
	c, err := Abrir(context.Background(), m.red, nil)
	debe(t, err)
	_, err = c.Finalizar(context.Background())
	esperaError(t, err, ErrNadaPendiente)
	_, err = c.Presente(context.Background())
	esperaError(t, err, ErrSoloLectura)
	// Sin dinero para la comisión: un mensaje que se entiende.
	k, _ := clave(t)
	m.c.em = nuevoEmisor(m.c.g, k)
	_, err = m.c.mandar(context.Background(), cBoveda, "anotar")
	var sin *ErrSinComision
	if !errors.As(err, &sin) {
		t.Fatal(err)
	}
	t.Log(err)
}
