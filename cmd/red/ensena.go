package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/app"
	"colmena/interno/asiento"
	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/contestadores"
	"colmena/interno/descarga"
	"colmena/interno/ensenar"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

func init() {
	ordenes["ensena"] = orden{"enseña a la IA de la red con la tarjeta gráfica de este ordenador", correrEnsena}
}

// manifiestoGrande es la ficha del modelo que se enseña, de las que viajan dentro del programa.
const manifiestoGrande = "qwen3.6-35b-a3b.json"

// manifiestoAprendido es la del mismo modelo con lo último que ha aprendido.
const manifiestoAprendido = "qwen3.6-35b-a3b-red-1.json"

const avisoEnsena = `Vas a enseñar a la IA con este ordenador:
  - Tu tarjeta gráfica trabaja sin parar: gasta luz, hace ruido y da calor. Mientras tanto no sirve para jugar ni para usar aquí la IA.
  - La primera vez baja unos %d GB y ocupa unos %d GB del disco. Se borra con «red ensena --borrar». La IA se queda, porque también sirve para contestar.
  - Lo que haga tu ordenador es público y se queda publicado para siempre, con la dirección de tu cartera. Las mesas ven tu dirección de internet.
  - Puedes trabajar bien toda la semana y no cobrar. Solo cuenta si otros ordenadores repasan una parte y la dan por buena. Y solo se paga si esa semana enseñan tres carteras o más.
  - El programa que aprende (Unsloth) y las piezas de NVIDIA se bajan de sus sitios oficiales y tienen sus propias licencias.
  - Alguna semana te puede tocar, por sorteo, ponerle nota a la IA de la red o a otra que quiera su sitio: tu tarjeta contesta unas preguntas y después sigue enseñando.
    Para eso baja y abre el modelo que haya elegido quien la presenta, que puede ser cualquiera. Con --sin-examen no lo hace.
  - Tienes que ser mayor de edad. Puedes parar cuando quieras.`

// avisoDe dice lo que va a pasar al enseñar a una IA que ocupa eso. Lo demás, el motor, Python y el programa que aprende, son 4,6 GB que se bajan y 9,6 en el disco, sea cual sea (medido con la grande).
func avisoDe(modelo int64) string {
	gb := func(mas float64) int { return int(float64(modelo)/1e9 + mas + .5) }
	return conMiOrden(fmt.Sprintf(avisoEnsena, gb(4.6), gb(9.6)))
}

// otraQueSi busca, entre las IA que trae el programa, una a la que ese ordenador sí puede enseñar cuando a la que se pedía, no. Vacío = ninguna.
func otraQueSi(e ensenar.Equipo, no string) string {
	for _, a := range aspirantes.Dentro() {
		if a.ID() != no && e.Puede(a.Pide).Puede {
			return conMiOrden(fmt.Sprintf("A «%s», que pide menos, sí puede: «red ensena --a %.8s». Mientras no sea la IA de la red, por ella solo se cobra las semanas en que la supera, y solo quien ya había cobrado antes.", a.Nombre, a.ID()))
		}
	}
	return ""
}

// laQuePideMenos dice qué haría falta para la IA más pequeña de las que trae el programa, si no es la que se pedía: quien va a comprar una tarjeta tiene que saber que no hace falta la de 24 GB.
func laQuePideMenos(no string) string {
	l := slices.Clone(aspirantes.Dentro())
	slices.SortFunc(l, func(a, b aspirantes.Aspirante) int { return a.Pide.Tarjeta - b.Pide.Tarjeta })
	a := l[0]
	if a.ID() == no {
		return ""
	}
	return fmt.Sprintf("A «%s», que es más pequeña, se le enseña con menos: una tarjeta de %d GB y %d GB de memoria.", a.Nombre, a.Pide.Tarjeta, a.Pide.Memoria+a.Pide.Memoria%2)
}

// firmanteCartera firma los textos de enseñar con la cuenta de cobro. La clave no sale de aquí.
type firmanteCartera struct{ k *cartera.Cartera }

func (f firmanteCartera) Cuenta() string { return sobre.Dir(f.k.Cuenta()) }
func (f firmanteCartera) FirmarTexto(t string) (string, error) {
	return sobre.FirmarTexto(f.k.ClaveCuenta(), t)
}

// fichasDentro son los modelos que trae el programa, por el sha256 de su ficha.
func fichasDentro() (por map[string]tipos.Manifiesto, grande tipos.Manifiesto, err error) {
	l, err := leerManifiestos()
	if err != nil {
		return nil, grande, err
	}
	por = map[string]tipos.Manifiesto{}
	for _, b := range l {
		m, err := app.LeerManifiesto(b)
		if err != nil {
			return nil, grande, err
		}
		por[sobre.ID(b)] = m
	}
	b, err := manifiestosDentro.ReadFile("manifiestos/" + manifiestoGrande)
	if err != nil {
		return nil, grande, err
	}
	grande, err = app.LeerManifiesto(b)
	return por, grande, err
}

// buscadorDe dice dónde buscar una carrera: donde diga la persona, en red.json, en las puertas o en el contrato Registro. red puede faltar. ia es a cuál se enseña; nil = a la de siempre.
func buscadorDe(red *perfil.Red, cruda json.RawMessage, fijas []string, g *contestadores.Guia, ia *iaDe) (*ensenar.Buscador, tipos.Manifiesto, error) {
	fichas, grande, err := fichasDentro()
	if err != nil {
		return nil, grande, err
	}
	if ia == nil {
		ia = &iaDe{red: red}
	}
	ia.grande = grande
	b := &ensenar.Buscador{Fijas: fijas, Cual: ia.ensenada, Conocido: func(sha string) (tipos.Manifiesto, bool) {
		if a, hay := ia.ella(); hay && sobre.ID([]byte(a.Manifiesto)) == sha {
			m, err := a.Modelo()
			return m, err == nil
		}
		m, ok := fichas[sha]
		return m, ok
	}}
	for _, m := range fichas {
		b.Modelos = append(b.Modelos, m)
	}
	if red == nil {
		return b, grande, nil
	}
	var r struct {
		Mesas []string `json:"mesas"`
	}
	_ = json.Unmarshal(cruda, &r)
	b.DeRed, b.Local, b.Red = r.Mesas, red.Perfil.Nombre == "local", red.Contratos.Liquidador
	b.Puertas = func() []string {
		if g != nil {
			return algunas(g)
		}
		return red.Puertas
	}
	if g != nil {
		b.Otras = func(ctx context.Context) []string {
			if g.Mirar(ctx) != nil {
				return nil
			}
			return algunas(g)
		}
	}
	if red.Perfil.Ensenar.Parte > 0 {
		p := nuevosPuestos(*red)
		b.Paga, b.EsPuesto = seCobraria(ia, p), p.es
		var mu sync.Mutex
		var quien string
		var leido time.Time
		b.Presento = func(ctx context.Context) (string, bool) {
			if !ia.aspira() {
				return "", false
			}
			mu.Lock()
			defer mu.Unlock()
			if time.Since(leido) > 10*time.Minute || quien == "" {
				if q := quienPresento(ctx, *red, enlace.NuevoHTTP(red.Perfil.Nombre == "local"), b.Puertas(), ia.nombre()); q != "" {
					quien, leido = q, time.Now()
				}
			}
			return quien, true
		}
		if s := (ensenar.Semana{Genesis: red.Contratos.Genesis, Dura: red.Perfil.Epoca()}); s.Genesis > 0 {
			b.Vive = func(m ensenar.Mesa) bool { return s.Vive(m.Desde/1000, time.Now().Unix()) }
			if az, err := enlace.AbrirAzar(*red); err == nil {
				if _, publico := az.(*azar.Drand); publico {
					az = enlace.ConPuertas{Azar: az, HTTP: enlace.NuevoHTTP(b.Local), Puertas: b.Puertas}
				}
				b.Orden = &ensenar.Orden{Semana: s, Azar: az, Puesto: p.cual, Aspira: ia.aspira}
			}
		}
	}
	if c, ok := vivas.AbrirPerezosa(*red).(interface {
		Puertas(context.Context, int) ([]cadena.AnuncioPuerta, error)
	}); ok {
		b.Registro = func(ctx context.Context) ([]cadena.AnuncioPuerta, error) { return c.Puertas(ctx, 3000) }
	}
	return b, grande, nil
}

// puestosDeLaRed sabe qué cuenta ocupaba cada uno de los nueve puestos, según red.json y la cadena.
type puestosDeLaRed struct {
	mu    sync.Mutex
	lee   vivas.Lector
	leido time.Time
	s     *libro.Sillas // nil = no se sabe
}

func nuevosPuestos(red perfil.Red) *puestosDeLaRed {
	s, _ := libro.SillasDeRed(red)
	return &puestosDeLaRed{lee: vivas.AbrirPerezosa(red), s: s}
}

// es dice si una cuenta ocupa ahora alguno.
func (p *puestosDeLaRed) es(cuenta string) bool {
	_, ok := p.cual(cuenta, time.Now().UnixMilli())
	return ok
}

// cual de los nueve, desde 0, ocupaba una cuenta en un momento, en milésimas. Quien lo tuvo y ya no lo tiene no cuenta: si contara, las semanas en las que ese puesto va el primero se llevaría a la gente a una que no se paga.
func (p *puestosDeLaRed) cual(cuenta string, ms int64) (i int, ok bool) {
	if !common.IsHexAddress(cuenta) {
		return 0, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	d := common.HexToAddress(cuenta)
	if p.s != nil {
		i, ok = p.s.De(d, ms/1000)
	}
	if ok || p.lee == nil || time.Since(p.leido) < 10*time.Minute {
		return i, ok
	}
	p.leido = time.Now() // pueden haber cambiado de manos
	ctx, fin := context.WithTimeout(context.Background(), 10*time.Second)
	defer fin()
	l, err := p.lee.Cambios(ctx)
	if err != nil {
		return i, ok
	}
	x := make([]libro.CambioSilla, len(l))
	for n, c := range l {
		x[n] = libro.CambioSilla(c)
	}
	if s, err := libro.NuevasSillas(x, p.leido.Unix()); err == nil {
		p.s = s
		i, ok = s.De(d, ms/1000)
	}
	return i, ok
}

// seCobraria dice por qué en una carrera quizá no se cobre, con lo que puede mirar quien solo va a enseñar: sus ajustes y quién la abrió. Los puestos miran
// más (solas.go, sePaga). Vacío si no se ve ningún motivo.
func seCobraria(ia *iaDe, puestos *puestosDeLaRed) func(ensenar.Mesa) string {
	return func(m ensenar.Mesa) string {
		switch x := ia.receta(); {
		case m.Aspirante != ia.nombre(): // con el mismo modelo y otros ejercicios, la receta es la misma
			return "enseña a otra IA"
		case x != "" && m.Receta != x:
			return "no tiene los ajustes que paga la red"
		case ia.fija != nil && m.Reglas != "" && !(premios.Conf{Aspirante: m.Aspirante, Receta: m.Receta, Reglas: m.Reglas, Manifiesto: m.Manifiesto}).EsDe(*ia.fija): // la receta la escribió quien la presentó
			return "no cumple las reglas de lo que se paga, que son las mismas para todas"
		case ia.aspira() && m.SigueA == "" && m.ParteDe != ia.fija.ParteDe:
			return "no parte de donde dice esa IA"
		case ia.aspira(): // la abre cualquiera
			return ""
		}
		if _, ok := puestos.cual(m.Abre, max(m.Abrio, m.Desde)); !ok { // lo que digan sus ajustes no prueba nada: hace falta una firma
			return "no la ha abierto ninguno de los nueve puestos"
		}
		return ""
	}
}

// haCobradoPorEnsenar pregunta a las puertas si a esa cartera se le ha pagado alguna vez por enseñar. sabe es falso si ninguna lo dice.
func haCobradoPorEnsenar(ctx context.Context, h *http.Client, puertas []string, cuenta string) (si, sabe bool) {
	for _, u := range puertas {
		c, fin := context.WithTimeout(ctx, 5*time.Second)
		var v asiento.CuentaVista
		_, err := enlace.Pedir(c, h, http.MethodGet, strings.TrimRight(u, "/")+"/v1/cuentas/"+cuenta, nil, &v, 4<<20)
		if fin(); err == nil {
			return slices.ContainsFunc(v.Pagos, func(p asiento.PagoCuenta) bool { return p.Ensenar != "" && p.Ensenar != "0" }), true
		}
	}
	return false, false
}

// ensenanzaDe es lo que necesita la página para el botón de enseñar. cual da la cartera de ahora: se puede cambiar con el programa abierto.
func ensenanzaDe(c *app.Config, cual func() *cartera.Cartera) *app.Ensenanza {
	var puertas sync.Once
	deLaRed := sync.OnceValue(func() *iaDe { // puede cambiar con el programa abierto
		x := &iaDe{red: c.Red}
		if c.Red != nil {
			x.traer = vigencias.DePuertas(enlace.NuevoHTTP(c.Red.Perfil.Nombre == "local"), func() []string {
				if c.Guia != nil {
					return algunas(c.Guia)
				}
				return c.Red.Puertas
			})
			reg := slog.New(slog.DiscardHandler)
			if c.Registro != nil {
				reg = slog.New(slog.NewTextHandler(c.Registro.Writer(), nil))
			}
			x.vig = nuevoSeguidorCon(*c.Red, c.Dir, reg, x.traer)
			go x.vig.Correr(context.Background())
		}
		return x
	})
	var elegida atomic.Pointer[aspirantes.Aspirante] // nil: la de la red
	ia := func() *iaDe {
		if a := elegida.Load(); a != nil {
			return &iaDe{red: c.Red, fija: a, vig: deLaRed().vig}
		}
		return deLaRed()
	}
	sabe := func() []string {
		if c.Guia != nil {
			return algunas(c.Guia)
		}
		if c.Red != nil {
			return c.Red.Puertas
		}
		return nil
	}
	h := enlace.NuevoHTTP(c.Red != nil && c.Red.Perfil.Nombre == "local")
	bajadas := map[string]aspirantes.Aspirante{} // para no pedir cada vez los mismos ficheros. Solo lo usa Cuales, que se llama desde un solo sitio
	sobraGrande := func() bool {                 // al borrar lo de enseñar, la IA grande se queda si es también con la que contesta este ordenador
		_, grande, e1 := fichasDentro()
		m, _, e2 := c.IA.Manifiesto(context.Background())
		return e1 == nil && e2 == nil && m.Modelo.Sha256 != grande.Modelo.Sha256
	}
	return &app.Ensenanza{
		Cuales: func() (l []app.Ensenable) {
			equipo := ensenar.EsteEquipo(c.Dir)
			dentro := map[string]bool{}
			for _, a := range aspirantes.Dentro() {
				dentro[a.ID()] = true
			}
			pon := func(id, nombre string, ajena bool, x ensenar.Ensenada) {
				l = append(l, app.Ensenable{Ajena: ajena, ID: id, Nombre: limpio(nombre), Bytes: x.Modelo.Modelo.Bytes, Pide: x.Pide, Respuesta: equipo.Puede(x.Pide)})
			}
			suya, vistas := deLaRed().ensenada(), map[string]bool{}
			vistas[suya.Aspirante] = true
			if a, hay := deLaRed().ella(); hay {
				pon("", a.Nombre, !dentro[a.ID()], suya)
			} else {
				_, grande, _ := fichasDentro()
				suya.Modelo = grande
				pon("", grande.Modelo.Nombre, false, suya)
			}
			otra := func(a aspirantes.Aspirante) {
				if m, err := a.Modelo(); err == nil && !vistas[a.ID()] {
					vistas[a.ID()] = true
					pon(a.ID(), a.Nombre, !dentro[a.ID()], ensenar.Ensenada{Modelo: m, Pide: a.Pide})
				}
			}
			for _, a := range aspirantes.Dentro() {
				otra(a)
			}
			ctx, fin := context.WithTimeout(context.Background(), time.Minute)
			defer fin()
			for _, x := range aspirantesDe(ctx, h, sabe()) {
				if vistas[x.ID] || len(l) >= masEnsenables {
					continue
				}
				a, ya := bajadas[x.ID]
				if !ya {
					b, err := aspirantes.Bajar(ctx, h, x.puerta, x.ID)
					if err != nil {
						continue
					}
					if a, err = aspirantes.Leer(b); err != nil {
						continue
					}
					bajadas[x.ID] = a
				}
				otra(a)
			}
			return l
		},
		Elige: func(id string) error {
			if id == "" {
				elegida.Store(nil)
				return nil
			}
			guardada := filepath.Join(c.Dir, "ensenar-a.json") // para seguir con ella aunque al abrir el programa no conteste ninguna puerta
			a, err := buscarAspirante(context.Background(), h, nil, guardada)
			if err != nil || a.ID() != id {
				ctx, fin := context.WithTimeout(context.Background(), time.Minute)
				defer fin()
				if a, err = buscarAspirante(ctx, h, sabe(), id); err != nil {
					return err
				}
				if err := os.WriteFile(guardada, a.Fichero(), 0o600); err != nil {
					return err
				}
			}
			elegida.Store(&a)
			return nil
		},
		Presenta: func(ctx context.Context, fichero []byte) (id, nombre string, err error) {
			k := cual()
			if k == nil || c.Red == nil {
				return "", "", errSinRed
			}
			a, err := aspirantes.Leer(fichero)
			if err != nil {
				return "", "", err
			}
			if _, dentro := aspirantes.Dentro().De(a.ID()); !dentro { // las que viajan con el programa ya las conocen todos
				_, err = presentar(ctx, h, *c.Red, sabe(), firmanteCartera{k}, a)
			}
			return a.ID(), limpio(a.Nombre), err
		},
		Puede:  func() ensenar.Respuesta { return ensenar.Puede(c.Dir, ia().ensenada().Pide) },
		Bajado: func() int64 { return ensenar.SeBorra(c.Dir, sobraGrande()) },
		Nuevo: func(antes func(context.Context) error) (app.Ensenante, error) {
			k := cual()
			if k == nil {
				return nil, errors.New("la cartera no está abierta")
			}
			b, grande, err := buscadorDe(c.Red, c.RedCruda, nil, c.Guia, ia())
			if err != nil {
				return nil, err
			}
			if c.Red != nil {
				b.Conocidos = conocidosDe(c.Dir, *c.Red, sabe)
			}
			if c.Guia != nil {
				puertas.Do(func() { go aprenderPuertas(context.Background(), c.Guia) })
			}
			e, err := ensenar.Nuevo(ensenar.Config{Datos: c.Dir, Firmante: firmanteCartera{k}, Buscador: b, Modelo: grande, Registro: c.Registro, Antes: antes,
				Examen: nuevoExaminador(context.Background(), c.Red, c.Dir, firmanteCartera{k})})
			if err != nil {
				return nil, err
			}
			return queConserva{e, c.Dir, c.Red, func(n int) {
				if c.Registro != nil {
					c.Registro.Printf("los puestos no tenían las cuentas de %d semanas pagadas: se las he dado", n)
				}
			}}, nil
		},
		Borrar: func() (int64, error) {
			return ensenar.Borrar(c.Dir, sobraGrande())
		},
	}
}

// masEnsenables son las que salen para elegir en la página, como mucho.
const masEnsenables = 40

func separadas(s string) (l []string) {
	for _, x := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		l = append(l, x)
	}
	return l
}

// abrirRedOpcional da la red o nil si este programa no trae ninguna.
func abrirRedOpcional(ruta string) (*perfil.Red, json.RawMessage, error) { return abrirRedCruda(ruta) }

// conQueOrden va detrás de lo que se puede hacer sin una tarjeta de las grandes.
const conQueOrden = "Para examinarla, «red nodo»; para contestar, «red contesta»; para la mesa, «red mesa»."

func correrEnsena(ctx context.Context, args []string) error {
	op := opciones("ensena")
	datos := op.String("datos", "", "carpeta de datos; en ella está tu cartera, y ahí se guarda lo que se baja")
	op.StringVar(datos, "carpeta", "", "lo mismo que --datos")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	mesa := op.String("mesa", "", "dirección de una mesa, o varias separadas por comas: http://IP:PUERTO. Sin esto, las busca solo")
	si := op.Bool("si", false, "acepta el aviso sin preguntar")
	puede := op.Bool("puede", false, "solo dice si este ordenador puede enseñar")
	probar := op.Bool("probar", false, "baja 120 MB y mira que lo que sirve para llevar una mesa y repasar registros arranca en este ordenador. No hace falta tarjeta")
	borrar := op.Bool("borrar", false, "borra lo que se ha bajado para enseñar. Tu cartera no se toca")
	conModelo := op.Bool("con-modelo", false, "con --borrar: quita también el modelo grande, que sirve además para contestar")
	cual := op.String("a", "", "a qué IA enseñas: el nombre de una aspirante, o sus ocho primeras letras (red aspirante ver). Sin esto, a la de la red")
	una := op.Bool("una", false, "termina cuando acabe la carrera, en vez de esperar a la siguiente")
	descanso := op.Int("descanso", 0, "segundos de descanso entre lote y lote, para que haga menos ruido y calor")
	sinExamen := op.Bool("sin-examen", false, "no examina a la IA aunque le toque por sorteo. Entonces le toca a otro")
	ensayar := op.Int("ensayar-examen", 0, "solo para probar: en cuanto entrega algo, hace como que le ha tocado ponerle nota a la IA con tantas preguntas (120, por ejemplo) y después sigue enseñando. Lo que contesta no se manda a nadie")
	prueba := op.String("prueba", "", "solo para pruebas sin tarjeta: fichero JSON con el Python y las opciones del equipo")
	if err := leer(op, args); err != nil {
		return err
	}
	switch {
	case op.NArg() > 0:
		return malUso("sobra «%s»", op.Arg(0))
	case *descanso < 0 || *descanso > 3600:
		return malUso("el descanso va de 0 a 3600 segundos")
	case *conModelo && !*borrar:
		return malUso("«--con-modelo» va con «--borrar»")
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	if *puede {
		ia := &iaDe{}
		if ia.red, _, err = abrirRedOpcional(*rutaRed); err != nil {
			return err
		}
		if *cual != "" {
			if ia.fija, err = laQueDice(ctx, ia.red, guiaSiHay(ia.red, dir), *cual); err != nil {
				return err
			}
		}
		r := ensenar.Puede(dir, ia.ensenada().Pide)
		fmt.Println(r.Motivo)
		if r.Puede {
			return nil
		}
		if x := otraQueSi(ensenar.EsteEquipo(dir), ia.ensenada().Aspirante); x != "" {
			fmt.Println(x)
			return nil
		}
		if x := laQuePideMenos(ia.ensenada().Aspirante); x != "" {
			fmt.Println(x)
		}
		fmt.Println(r.Otra + " " + conMiOrden(conQueOrden))
		return errors.New("este ordenador no puede enseñar")
	}
	if *probar {
		var ultimo time.Time
		ficha, err := manifiestosDentro.ReadFile("manifiestos/" + manifiestoGrande)
		if err != nil {
			return err
		}
		if err := ensenar.Probar(ctx, dir, ficha, func(h, t int64) {
			if time.Since(ultimo) > 5*time.Second || h == t {
				ultimo = time.Now()
				fmt.Printf("Bajo el Python del programa: %s de %s.\n", descarga.Tamano(h), descarga.Tamano(t))
			}
		}); err != nil {
			return err
		}
		fmt.Println("PRUEBA BIEN: lo que sirve para llevar una mesa y repasar registros arranca en este ordenador.")
		return nil
	}
	if *borrar {
		n, err := ensenar.Borrar(dir, *conModelo)
		if err != nil {
			return err
		}
		if n == 0 {
			fmt.Println("No había nada bajado para enseñar.")
		} else {
			fmt.Printf("Borrado lo de enseñar: %s libres más. Tu cartera sigue en %s.\n", descarga.Tamano(n), dir)
		}
		if queda := ensenar.Ocupa(dir); queda > 0 {
			decir("La IA grande se queda, porque también sirve para contestar: ocupa %s. Para quitarla: red ensena --borrar --con-modelo\n", descarga.Tamano(queda))
		}
		return nil
	}
	red, cruda, err := abrirRedOpcional(*rutaRed)
	if err != nil {
		return err
	}
	fijas := separadas(*mesa)
	if red == nil && len(fijas) == 0 {
		return fmt.Errorf("%w, o di en qué mesa con --mesa http://IP:PUERTO", errSinRed)
	}
	guia := guiaSiHay(red, dir)
	ia := &iaDe{red: red}
	if *cual != "" {
		if ia.fija, err = laQueDice(ctx, red, guia, *cual); err != nil {
			return err
		}
	}
	cfg := ensenar.Config{Datos: dir, Una: *una, Descanso: *descanso}
	if *prueba != "" {
		if cfg.Prueba, err = leerPrueba(*prueba, true); err != nil {
			return err
		}
	} else if r := ensenar.Puede(dir, ia.ensenada().Pide); !r.Puede {
		if x := otraQueSi(ensenar.EsteEquipo(dir), ia.ensenada().Aspirante); x != "" {
			return errors.New(r.Motivo + " " + x)
		}
		return errors.New(strings.Join(strings.Fields(r.Motivo+" "+laQuePideMenos(ia.ensenada().Aspirante)+" "+r.Otra+" "+conQueOrden), " "))
	} else {
		fmt.Println(r.Motivo)
	}
	if ia.aspira() {
		fmt.Printf("Vas a enseñar a «%s» (%.12s), que todavía no es la IA que contesta en la red. Solo se cobra las semanas en que supera a la que contesta, y solo quien ya había cobrado antes por enseñar: como mucho, por lo que solía enseñar, que es la media de la última semana que abrió cada puesto, contadas desde siete antes.\n", limpio(ia.fija.Nombre), ia.fija.ID())
	}
	if !*si {
		fmt.Println(avisoDe(ia.ensenada().Modelo.Modelo.Bytes))
		if !preguntaSi("¿Empezamos? Escribe «si» y pulsa Intro: ") {
			return errors.New("no se ha empezado. Para aceptar el aviso sin que pregunte: --si")
		}
	}
	k, err := carteraDeTerminal(dir)
	if err != nil {
		return err
	}
	registro, cerrar := abrirSoloRegistro(dir)
	defer cerrar()
	cfg.Firmante, cfg.Registro = firmanteCartera{k}, registro
	if red != nil {
		reg := slog.New(slog.NewTextHandler(registro.Writer(), nil))
		guia = guiaDe(*red, dir, reg)
		go aprenderPuertas(ctx, guia)
		ia.traer = vigencias.DePuertas(enlace.NuevoHTTP(red.Perfil.Nombre == "local"), func() []string { return algunas(guia) })
		ia.vig = nuevoSeguidorCon(*red, dir, reg, ia.traer) // la de la red puede cambiar de una semana a otra
		mirarModelos(ctx, ia.vig, reg)
		go ia.vig.Correr(ctx)
	}
	if red != nil && ia.aspira() {
		if si, sabe := haCobradoPorEnsenar(ctx, enlace.NuevoHTTP(red.Perfil.Nombre == "local"), algunas(guia), sobre.Dir(k.Cuenta())); sabe && !si {
			fmt.Println(conMiOrden("OJO: con esta cartera no se ha cobrado nunca por enseñar a la IA de la red. Por esta no cobrarás nada hasta que ocupe su sitio. Para poder cobrar antes, enseña primero a la de la red: red ensena, sin --a."))
		}
	}
	if cfg.Buscador, cfg.Modelo, err = buscadorDe(red, cruda, fijas, guia, ia); err != nil {
		return err
	}
	if red != nil {
		cfg.Buscador.Conocidos = conocidosDe(dir, *red, func() []string { return algunas(guia) })
	}
	if cfg.Prueba != nil {
		cfg.Buscador.Local = true
		cfg.Buscador.Conocido = func(string) (tipos.Manifiesto, bool) { return ia.ensenada().Modelo, true }
	}
	if !*sinExamen {
		cfg.Examen = nuevoExaminador(ctx, red, dir, cfg.Firmante)
	}
	var e *ensenar.Ensenador
	if *ensayar > 0 {
		cfg.Examen = &examenDeEnsayo{preguntas: *ensayar, datos: dir, cuenta: cfg.Firmante.Cuenta(), estado: func() ensenar.Estado { return e.Estado() }}
	}
	if e, err = ensenar.Nuevo(cfg); err != nil {
		return err
	}
	fmt.Printf("Enseño con la cuenta %s, que se guarda en %s.\n", cfg.Firmante.Cuenta(), dir)
	fmt.Println("Para parar, Ctrl+C: entrega lo que tenga hecho y sale. Puede tardar un minuto y medio.")
	pantalla := nuevoMarcador(os.Stdout)
	e.Oir(pantalla.pon)
	err = queConserva{e, dir, red, func(n int) {
		registro.Printf("los puestos no tenían las cuentas de %d semanas pagadas: se las he dado", n)
	}}.Correr(ctx)
	if t := e.Estado().Total; t.Carreras > 0 {
		fmt.Printf("Llevas %d aportes dentro y %d repasos, contando todas las carreras (%d). Es lo que consta en sus registros públicos.\n", t.Dentro, t.Repasos, t.Carreras)
	}
	var a *ensenar.Averia
	if errors.As(err, &a) {
		return errors.New(a.Texto)
	}
	return err
}

func guiaSiHay(red *perfil.Red, dir string) *contestadores.Guia {
	if red == nil {
		return nil
	}
	return guiaDe(*red, dir, slog.New(slog.DiscardHandler))
}

// laQueDice es la aspirante que ha elegido la persona.
func laQueDice(ctx context.Context, red *perfil.Red, g *contestadores.Guia, cual string) (*aspirantes.Aspirante, error) {
	var puertas []string
	if red != nil {
		puertas = conMasPuertas(ctx, *red, g).Puertas
	}
	a, err := buscarAspirante(ctx, enlace.NuevoHTTP(red != nil && red.Perfil.Nombre == "local"), puertas, cual)
	return &a, err
}

func leerPrueba(ruta string, conPython bool) (*ensenar.Prueba, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	var p ensenar.Prueba
	if err := json.Unmarshal(b, &p); err != nil || conPython && p.Python == "" {
		return nil, malUso("%s no dice qué Python usar en la prueba", ruta)
	}
	fmt.Println("PRUEBA SIN TARJETA: el modelo es de mentira.")
	return &p, nil
}

func preguntaSi(t string) bool {
	fmt.Print(t)
	l, err := bufio.NewReader(io.LimitReader(os.Stdin, 100)).ReadString('\n')
	if err != nil && l == "" {
		fmt.Println()
		return false
	}
	l = strings.ToLower(strings.TrimSpace(l))
	return l == "si" || l == "sí" || l == "s"
}

// abrirSoloRegistro apunta en registro.txt sin repetirlo en la terminal, donde ya se cuenta de otra forma.
func abrirSoloRegistro(dir string) (*log.Logger, func()) {
	f, err := os.OpenFile(dir+"/registro.txt", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return log.New(io.Discard, "", 0), func() {}
	}
	return log.New(f, "enseñar: ", log.LstdFlags), func() { f.Close() }
}

// marcador escribe en la terminal cómo va: una línea cuando cambia lo que hace. Escribir, aprender y entregar se repiten sin parar: de eso, solo
// una línea cuando cambia lo que lleva hecho, y otra cada cinco minutos para que se vea que sigue. En las bajadas, una cada quince segundos.
type marcador struct {
	mu     sync.Mutex
	w      io.Writer
	ultima string
	cuando time.Time
	avisa  string // de qué carrera se ha dicho ya que quizá no se cobre
}

func nuevoMarcador(w io.Writer) *marcador { return &marcador{w: w} }

func (m *marcador) pon(e ensenar.Estado) {
	t := ensenar.Frase(e)
	clave, cada := t, time.Duration(0)
	if e.Trabaja() {
		c := e.Carrera
		clave, cada = fmt.Sprint("trabajando ", c.ID, c.Aportes, c.Dentro, c.Repasos), 5*time.Minute
	}
	if e.Progreso != nil {
		clave, cada = e.Fase, 15*time.Second // los números cambian sin parar
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := e.Carrera; c != nil && c.NoPaga != "" && c.ID != m.avisa {
		m.avisa = c.ID
		fmt.Fprintf(m.w, "%s  Ojo: en esta carrera puede que no se cobre, porque %s. Es la única que encuentro.\n", time.Now().Format("15:04:05"), c.NoPaga)
	}
	if t == "" || clave == m.ultima && (cada == 0 || time.Since(m.cuando) < cada) {
		return
	}
	m.ultima, m.cuando = clave, time.Now()
	fmt.Fprintf(m.w, "%s  %s\n", m.cuando.Format("15:04:05"), t)
}
