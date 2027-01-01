package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/app"
	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/cliente"
	"colmena/interno/contestadores"
	"colmena/interno/copia"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// carteraApp enseña de la cartera solo lo que la página puede saber.
type carteraApp struct{ *cartera.Cartera }

func (c carteraApp) Cuenta() string { return sobre.Dir(c.Cartera.Cuenta()) }
func (c carteraApp) Nodo() string   { return sobre.Dir(c.Cartera.Nodo()) }
func (c carteraApp) Palabras() ([]string, error) {
	p, err := c.Cartera.Palabras()
	return strings.Fields(p), err
}
func (c carteraApp) CodigoCopia() string {
	s, _ := codigoDe(c.Cartera) // solo falla si falta la cartera
	return s
}

// nodoApp traduce el estado del trabajador a lo que entiende la página.
type nodoApp struct{ *nodo.Nodo }

func (n nodoApp) Correr(ctx context.Context) error {
	err := n.Nodo.Correr(ctx)
	if errors.Is(err, nodo.ErrOtroModelo) {
		return app.ErrOtroModelo
	}
	return err
}

func cuentaApp(c nodo.CuentaDelDia) app.EstadoHoy {
	return app.EstadoHoy{Tareas: c.Tareas, Repasos: c.Repasos, Fichas: c.Fichas, Segundos: c.Segundos}
}

func (n nodoApp) Estado() app.EstadoNodo {
	e := n.Nodo.Estado()
	r := app.EstadoNodo{Motivo: e.Motivo, Detalle: e.Detalle, SigueEn: e.SigueEn, Conectado: e.Conectado, Puerta: e.Puerta, Aviso: e.Aviso,
		Hoy: cuentaApp(e.Hoy), Siempre: cuentaApp(e.Siempre)}
	if e.Turno > 0 {
		r.Turno = &e.Turno
	}
	switch e.Motivo {
	case nodo.MPreparando, nodo.MPausa: // espera sitio en el turno siguiente, o acaba de salir de una pausa
		r.Motivo = nodo.MTurno
	}
	return r
}

// carteraDeTerminal es abrirCartera para una orden escrita en una terminal. Si la acaba de crear dice que se apunten las 12 palabras, con la orden exacta para verlas: sin ellas, lo ganado se pierde con el ordenador.
func carteraDeTerminal(datos string) (*cartera.Cartera, error) {
	_, antes := os.Lstat(filepath.Join(datos, cartera.Fichero))
	k, err := abrirCartera(datos)
	if err == nil && antes != nil {
		fmt.Printf("Acabo de crear tu cartera, que es donde se cobra. APUNTA EN PAPEL SUS 12 PALABRAS: si este ordenador se rompe o se borra, sin ellas se pierde lo que ganes.\nPara verlas, en otra terminal: %s\n\n", ordenPara(datos, "cartera", "exportar"))
	}
	return k, err
}

// abrirCartera la abre o, la primera vez, la crea. Si no se puede, el error dice por qué: la página lo enseña tal cual, al
// lado del botón de recuperarla.
func abrirCartera(datos string) (*cartera.Cartera, error) {
	ruta, pw := filepath.Join(datos, cartera.Fichero), os.Getenv("RED_CONTRASENA")
	k, err := cartera.Abrir(ruta, pw)
	switch {
	case errors.Is(err, cartera.ErrNoHay):
		return cartera.Crear(ruta, pw)
	case errors.Is(err, cartera.ErrFaltaContrasena):
		return nil, fmt.Errorf("%w, y aquí todavía no se puede. No has perdido nada: la cartera sigue en %s. Para usarla aquí, recupérala con sus 12 palabras", err, ruta)
	}
	return k, err
}

// recuperarCartera dice qué cartera sale de esas palabras y, si confirma, la pone en el sitio de la que hay, que se aparta.
func recuperarCartera(datos string, palabras []string, confirma bool) (r app.Recuperacion, k *cartera.Cartera, err error) {
	ruta, frase := filepath.Join(datos, cartera.Fichero), strings.Join(palabras, " ")
	if f, err := cartera.Ver(ruta); err == nil {
		r.Anterior = new(sobre.Dir(f.Cuenta))
	} else if !errors.Is(err, cartera.ErrNoHay) {
		r.Anterior = new("") // está, pero no se puede leer
	}
	r.Malas = cartera.NoExisten(palabras)
	if k, err = cartera.DePalabras(frase); errors.Is(err, cartera.ErrPalabras) {
		return r, nil, nil
	}
	if err == nil && confirma {
		// Con la misma contraseña con la que se abrirá la próxima vez: casi siempre, ninguna.
		if k, r.Apartada, err = cartera.Recuperar(ruta, frase, os.Getenv("RED_CONTRASENA")); r.Apartada != "" {
			r.Apartada = filepath.Base(r.Apartada)
		}
	}
	if err != nil {
		return r, nil, err
	}
	r.Cartera = carteraApp{k}
	return r, k, nil
}

// probarCopia mira una copia de las llaves de los puestos. Con palabras, dice si la abren. No guarda ni enseña ninguna llave.
func probarCopia(b []byte, palabras []string) (r app.CopiaLlaves, err error) {
	f, err := copia.Interpretar(b)
	if err != nil {
		return r, err
	}
	r = app.CopiaLlaves{Creada: f.Creada, Huella: f.Huella, Codigo: f.Codigo, Puestos: len(f.Puestos())}
	if len(palabras) == 0 {
		return r, nil
	}
	r.Malas = cartera.NoExisten(palabras)
	w, err := cartera.DePalabras(strings.Join(palabras, " "))
	if errors.Is(err, cartera.ErrPalabras) {
		r.Ninguna = len(r.Malas) == 0
		return r, nil
	}
	if err != nil {
		return r, err
	}
	k, err := w.ClaveCopia()
	if err != nil {
		return r, err
	}
	if r.Otra = copia.Codigo(k.PublicKey()) != f.Codigo; r.Otra {
		return r, nil
	}
	if err := f.Probar(k); err != nil {
		return r, fmt.Errorf("las palabras son las de esta copia, pero está estropeada: %w", err)
	}
	r.Abre = true
	return r, nil
}

// seguirEnApp hace que el programa de escritorio use la IA que toca en cada momento. A la red solo se le pregunta mientras se ayuda:
// quien usa la IA en privado no llama a nadie, y sigue con la que tenga.
func seguirEnApp(c *app.Config, nuevo func(nodo.Config) (app.Nodo, error)) {
	red, dir := *c.Red, c.Dir
	reg := slog.New(slog.NewTextHandler(c.Registro.Writer(), nil))
	s := nuevoSeguidorDe(red, dir, reg)
	if v := s.DeAhora(); v.N > 0 && !c.IA.Listo() {
		c.IA.Cambiar(v.Trabajos[0].Manifiesto) // la de antes ya se borró
		if i, es := c.IA.(*app.IALocal); es && noCabe(i) != nil {
			i.Cambiar("")
		}
	}
	sinIA := ""
	var conocida atomic.Pointer[perfil.Red] // red.json con las puertas que contestan ahora, aunque ninguna sea de las suyas
	conocida.Store(&red)
	c.Vigente = func(ctx context.Context) (string, *app.Averia, error) {
		red := conMasPuertas(ctx, red, c.Guia)
		conocida.Store(&red)
		if i, es := c.IA.(*app.IALocal); es {
			i.PonerPuertas(red.Puertas)
		}
		mirarModelos(ctx, s, reg)
		v := s.DeAhora()
		var err error
		if sinIA, err = noPuede(ctx, s, v, red, dir); err != nil {
			return "", nil, &app.Averia{Motivo: "descarga", Detalle: "No llego a la red para saber qué IA usa ahora. Lo vuelvo a intentar solo.", Causa: err}
		}
		if i, es := c.IA.(*app.IALocal); es && v.N == 0 && sinIA == "" && i.Sha != strings.ToLower(red.Manifiesto) {
			if err := noCabe(&app.IALocal{Datos: dir, Dentro: i.Dentro, Sha: red.Manifiesto}); err != nil {
				sinIA = fmt.Sprintf("La IA de la red no cabe aquí: %s. Puedes usarla igual, porque la mueven otros ordenadores.", err)
			}
		}
		if sinIA != "" {
			motivo := "memoria"
			if s.NoSe(v.Desde) != "" {
				motivo = "version"
			}
			return "", &app.Averia{Motivo: motivo, Detalle: sinIA}, nil
		}
		return v.Trabajos[0].Manifiesto, nil, nil
	}
	var cabe struct {
		sync.Mutex
		sha, no string
	}
	c.DeLaRed = func() (string, string) {
		sha := strings.ToLower(s.DeAhora().Trabajos[0].Manifiesto)
		cabe.Lock()
		defer cabe.Unlock()
		if i, es := c.IA.(*app.IALocal); es && cabe.sha != sha { // solo se mide al cambiar
			cabe.sha, cabe.no = sha, ""
			if err := noCabe(&app.IALocal{Datos: dir, Dentro: i.Dentro, Sha: sha}); err != nil {
				cabe.no = err.Error()
			}
		}
		return sha, cabe.no
	}
	c.Ficha = func(sha string) []byte {
		if i, es := c.IA.(*app.IALocal); es {
			for _, b := range i.Dentro {
				if strings.EqualFold(sobre.ID(b), sha) {
					return b
				}
			}
		}
		return nil
	}
	c.Seguir = func(ctx context.Context) {
		go s.Correr(ctx)
		adelantar(ctx, s, *conocida.Load(), dir, 0, nil, reg)
	}
	c.Huecos = func(ctx context.Context, velocidadMil int64) (int, error) {
		r := redCon(*conocida.Load(), s.DeAhora())
		camp, err := leerCampana(ctx, dir, &r)
		if err != nil {
			return 0, err
		}
		return nodo.HuecosRecomendados(velocidadMil, camp, red.Perfil.RondasTurno), nil
	}
	c.NuevoNodo = func(_ context.Context, m motor.Motor, huecos int) (app.Nodo, error) {
		return nuevo(nodo.Config{Red: *conocida.Load(), Datos: dir, Motor: m, SinIA: sinIA, Huecos: huecos, Vigencias: s, Registro: reg})
	}
}

func leerCampana(ctx context.Context, datos string, red *perfil.Red) (tipos.Campana, error) {
	var c tipos.Campana
	b, err := app.FicheroPorResumen(ctx, datos, red.Puertas, red.Campana)
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

// conectar une las piezas que dependen de la red. Lo que falte no se anuncia en la página.
func conectar(c *app.Config) {
	c.Detectar = buscarMarca
	var cual atomic.Pointer[cartera.Cartera] // la de ahora: se puede cambiar por otra con el programa abierto
	c.Cartera = func() (app.Cartera, error) {
		k, err := abrirCartera(c.Dir)
		if err != nil {
			return nil, err
		}
		cual.Store(k)
		return carteraApp{k}, nil
	}
	c.ProbarCopia = probarCopia
	c.Recuperar = func(palabras []string, confirma bool) (app.Recuperacion, error) {
		r, k, err := recuperarCartera(c.Dir, palabras, confirma)
		if confirma && k != nil {
			cual.Store(k)
		}
		return r, err
	}
	red := c.Red
	if red == nil {
		return
	}
	c.Guia = guiaDe(*red, c.Dir, slog.New(slog.NewTextHandler(c.Registro.Writer(), nil)))
	if _, s := red.Perfil.Moneda(); s != "" {
		c.Simbolo = s
	}
	c.Ensenar = ensenanzaDe(c, cual.Load)
	seguirVersiones(c)
	seguirEnApp(c, func(cf nodo.Config) (app.Nodo, error) {
		k := cual.Load()
		if k == nil {
			return nil, errors.New("la cartera no está abierta")
		}
		var err error
		cf.Clave, cf.Cuenta = k.ClaveNodo(), sobre.Dir(k.Cuenta())
		if cf.FirmaCuenta, err = cartera.FirmarCuenta(k.ClaveCuenta(), k.Nodo()); err != nil {
			return nil, err
		}
		if cf.ClaveX, err = k.ClaveX(); err != nil {
			return nil, err
		}
		n, err := nodo.Nuevo(cf)
		if err != nil {
			return nil, err
		}
		return nodoApp{n}, nil
	})
	c.Comprobar = func(ctx context.Context, epoca *uint32) (app.ResultadoCuentas, error) {
		return comprobarCuentas(ctx, *red, epoca)
	}
	puertas := func() []string { return algunas(c.Guia) }
	dinero := &lectorDinero{red: red, puertas: puertas}
	c.Pagos = &pagosApp{red: red, dinero: dinero, cartera: cual.Load, puertas: puertas}
	c.Dinero = func(ctx context.Context) (app.Dinero, error) {
		k := cual.Load()
		if k == nil {
			return app.Dinero{}, errors.New("la cartera no está abierta")
		}
		return dinero.leer(ctx, k)
	}
}

// algunas de las puertas que se conocen, antes las que contestan. Con todas, un ordenador sin conexión tardaría minutos en rendirse.
func algunas(g *contestadores.Guia) []string {
	l := g.Puertas()
	return l[:min(len(l), 12)]
}

// lasDe da las puertas que se conocen ahora o, si no se sabe más, las de red.json.
func lasDe(f func() []string, red *perfil.Red) []string {
	if f == nil {
		return red.Puertas
	}
	return f()
}

// lectorDinero junta el saldo de la cadena con lo que las puertas dicen que está pendiente. La
// conexión con la cadena se abre una vez y se reutiliza.
type lectorDinero struct {
	red     *perfil.Red
	puertas func() []string
	mu      sync.Mutex
	c       cadena.Cadena
}

func (l *lectorDinero) leer(ctx context.Context, k *cartera.Cartera) (app.Dinero, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var d app.Dinero
	var fallos []error
	if err := l.saldo(ctx, k, &d); err != nil {
		fallos = append(fallos, err)
	}
	if err := l.pendiente(ctx, k, &d); err != nil {
		fallos = append(fallos, err)
	}
	if len(fallos) == 2 {
		return d, errors.Join(fallos...) // no se sabe nada: «sin datos»
	}
	return d, nil
}

// cadena abre la conexión la primera vez. Con mu tomado.
func (l *lectorDinero) cadena(ctx context.Context) (cadena.Cadena, error) {
	if l.c == nil {
		c, err := cadena.Abrir(ctx, *l.red, nil)
		if err != nil {
			return nil, fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		l.c = c
	}
	return l.c, nil
}

func (l *lectorDinero) saldo(ctx context.Context, k *cartera.Cartera, d *app.Dinero) error {
	c, err := l.cadena(ctx)
	if err != nil {
		return err
	}
	v, err := c.Saldo(ctx, k.Cuenta())
	if err != nil {
		return err
	}
	s := v.String()
	d.Saldo = &s
	return nil
}

func (l *lectorDinero) pendiente(ctx context.Context, k *cartera.Cartera, d *app.Dinero) error {
	var v struct { // la misma forma que interno/asiento.CuentaVista
		Estimado string  `json:"estimado"`
		Listo    string  `json:"listo"`
		Credito  *string `json:"credito"`
		Pagos    []struct {
			Epoca   uint32 `json:"epoca"`
			Nuevas  string `json:"nuevas"`
			Ensenar string `json:"ensenar"`
			Uso     string `json:"uso"`
			Cobrada bool   `json:"cobrada"`
		} `json:"pagos"`
	}
	b, err := app.TraerDePuertas(ctx, lasDe(l.puertas, l.red), "/v1/cuentas/"+sobre.Dir(k.Cuenta()))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	p, err := sumar(v.Estimado, v.Listo)
	if err != nil {
		return err
	}
	d.Pendientes, d.Pagos = &p, []app.Pago{}
	if v.Credito != nil {
		if n, ok := new(big.Int).SetString(*v.Credito, 10); ok && n.Sign() >= 0 {
			d.Credito = v.Credito
		}
	}
	for _, x := range v.Pagos {
		n, err := sumar(x.Nuevas, x.Uso)
		if err != nil {
			return err
		}
		e := "listo"
		if x.Cobrada {
			e = "cobrado"
		}
		d.Pagos = append(d.Pagos, app.Pago{Epoca: x.Epoca, Cantidad: n, Ensenar: x.Ensenar, Estado: e})
	}
	return nil
}

func sumar(a, b string) (string, error) {
	x, ok1 := new(big.Int).SetString(a, 10)
	y, ok2 := new(big.Int).SetString(b, 10)
	if !ok1 || !ok2 || x.Sign() < 0 || y.Sign() < 0 {
		return "", errors.New("la puerta ha dado una cantidad que no es un número")
	}
	return x.Add(x, y).String(), nil
}

// pagosApp firma con la cartera de esta persona lo que hace falta para gastar monedas en la red.
type pagosApp struct {
	red     *perfil.Red
	puertas func() []string
	dinero  *lectorDinero
	cartera func() *cartera.Cartera

	mu      sync.Mutex
	de      *cartera.Cartera // de quién son las dos cosas que siguen
	p       *cliente.Pagador
	dudosas map[string]cartera.Envio // recargas firmadas que no se sabe si se han hecho, por su cantidad
}

// abierta da la cartera de ahora. Si la persona la ha cambiado, olvida lo de la otra: su pagador firmaría con la clave de
// antes, y repetir una recarga suya gastaría las monedas de antes. Con mu tomado.
func (g *pagosApp) abierta() (*cartera.Cartera, error) {
	k := g.cartera()
	if k == nil {
		return nil, errors.New("la cartera no está abierta")
	}
	if g.de != k {
		g.de, g.p, g.dudosas = k, nil, nil
	}
	return k, nil
}

func (g *pagosApp) pagador() (*cliente.Pagador, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	k, err := g.abierta()
	if err != nil || g.p != nil {
		return g.p, err
	}
	if g.p, err = cliente.NuevoPagador(*g.red, k.ClaveCuenta()); err == nil && g.puertas != nil {
		g.p.ConPuertas(g.puertas)
	}
	return g.p, err
}

// AMedias dice si queda una recarga firmada, sin aclarar, que la red todavía podría hacer.
func (g *pagosApp) AMedias() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, e := range g.dudosas {
		if e.Hasta > time.Now().Unix() {
			return true
		}
	}
	return false
}

func (g *pagosApp) Paga(ctx context.Context, id, nodo string) (string, string, uint64, error) {
	p, err := g.pagador()
	if err != nil {
		return "", "", 0, err
	}
	f, t, err := p.Firmar(ctx, id, nodo)
	return f.Cuenta, f.Firma, t, err
}

func (g *pagosApp) Vale(id, nodo string, turno uint64, fichas int) (json.RawMessage, error) {
	p, err := g.pagador()
	if err != nil {
		return nil, err
	}
	s, err := p.Vale(id, nodo, turno, fichas)
	if err != nil {
		return nil, err
	}
	p.EntregarDetras(s) // aunque se cierre la página
	return json.Marshal(s)
}

// Recargar firma un envío a la Caja y lo entrega una puerta, que paga la comisión.
func (g *pagosApp) Recargar(ctx context.Context, monedas int) (string, error) {
	g.mu.Lock()
	k, err := g.abierta()
	g.mu.Unlock()
	if err != nil {
		return "", err
	}
	e, err := g.firmarRecarga(ctx, k, new(big.Int).Mul(big.NewInt(int64(monedas)), big.NewInt(1e18)))
	if err != nil {
		return "", err
	}
	g.dinero.mu.Lock()
	c, err := g.dinero.cadena(ctx)
	g.dinero.mu.Unlock()
	if err != nil {
		return "", err
	}
	tx, err := cliente.EntregarRecarga(ctx, enlace.NuevoHTTP(g.red.Perfil.Nombre == "local"), lasDe(g.puertas, g.red), e, recargaHecha(c, e))
	var f *enlace.Fallo
	if errors.As(err, &f) {
		return "", &app.ErrRecarga{Codigo: f.Codigo, Detalle: f.Error()}
	}
	if err != nil {
		return "", err
	}
	g.mu.Lock()
	if g.dudosas[e.Valor.String()].Numero == e.Numero {
		delete(g.dudosas, e.Valor.String())
	}
	g.mu.Unlock()
	return tx, nil
}

// firmarRecarga firma una recarga o, si hay otra de la misma cantidad sin aclarar que aún vale, da esa. La red hace una
// sola vez cada orden firmada: repetir la misma no gasta más monedas, y firmar otra podría gastar el doble. Que una
// puerta diga que no, no aclara nada: otra ha podido hacerla.
func (g *pagosApp) firmarRecarga(ctx context.Context, k *cartera.Cartera, v *big.Int) (cartera.Envio, error) {
	ctx, fin := context.WithTimeout(ctx, 40*time.Second)
	defer fin()
	g.dinero.mu.Lock()
	defer g.dinero.mu.Unlock()
	c, err := g.dinero.cadena(ctx)
	if err != nil {
		return cartera.Envio{}, err
	}
	m, err1 := c.Moneda(ctx)
	saldo, err2 := c.Saldo(ctx, k.Cuenta())
	ahora, err3 := c.Ahora(ctx)
	if err := errors.Join(err1, err2, err3); err != nil {
		return cartera.Envio{}, err
	}
	g.mu.Lock()
	d, hay := g.dudosas[v.String()]
	g.mu.Unlock()
	if hay && d.Hasta > ahora {
		return d, nil
	}
	switch {
	case m.Fin != 0 && ahora >= m.Fin:
		return cartera.Envio{}, &app.ErrRecarga{Codigo: "terminado", Detalle: "Este ensayo ya ha terminado: sus monedas no se mueven."}
	case saldo.Cmp(v) < 0:
		return cartera.Envio{}, &app.ErrRecarga{Codigo: "sin_saldo", Detalle: "No tienes tantas monedas. Tienes " + cadena.Unidades(saldo, 2) + "."}
	}
	x, ok := c.(interface{ Direccion(string) common.Address })
	if !ok {
		return cartera.Envio{}, errors.New("conexión a la cadena desconocida")
	}
	e, err := cartera.Autorizar(k.ClaveCuenta(), cartera.Moneda{CadenaID: g.red.CadenaID, Liquidador: x.Direccion("Liquidador"), Contrato: x.Direccion("Moneda"), Nombre: m.Nombre},
		x.Direccion("Caja"), v, ahora, cartera.MaxValidez)
	if err != nil {
		return e, err
	}
	// Se apunta antes de entregarla: entregar puede tardar minutos, y pulsar otra vez mientras tanto es repetir.
	g.mu.Lock()
	if g.dudosas == nil {
		g.dudosas = map[string]cartera.Envio{}
	}
	g.dudosas[v.String()] = e
	g.mu.Unlock()
	return e, nil
}

// buscarMarca usa el detector público del motor y lo cuenta como espera la página.
func buscarMarca(ctx context.Context, m motor.Motor, texto string) (app.ResultadoMarca, error) {
	d, err := motor.Detectar(ctx, m, texto)
	if err != nil {
		return app.ResultadoMarca{}, err
	}
	r := app.ResultadoMarca{Fichas: d.Fichas, PMilMillonesima: int64(math.Ceil(d.Azar * 1e9)), Resultado: "no_sabemos"}
	if d.Respuesta == motor.LlevaMarca {
		r.Resultado = "lleva_marca"
	}
	return r, nil
}
