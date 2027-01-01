package nodo

import (
	"context"
	"errors"
	"slices"
	"time"

	"colmena/interno/motor"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"
)

// altaGuardada es la última alta (o baja) firmada, con sus acuses.
type altaGuardada struct {
	Sobre    tipos.Sobre `json:"sobre"`
	Cuerpo   tipos.Nodo  `json:"cuerpo"`
	Final    tipos.Final `json:"final"`
	Guardado int         `json:"guardado_en"` // puestos que tienen el objeto final
	// Otras que todavía cuentan: la que vale hasta que empiece esta y las firmadas para un turno que no ha
	// llegado, aunque esté muy lejos porque el reloj iba mal.
	Otras []otraAlta `json:"otras,omitempty"`
}

type otraAlta struct {
	Cuerpo tipos.Nodo `json:"cuerpo"`
	Firme  bool       `json:"firme"` // tiene seis acuses
}

func (a *altaGuardada) final() bool { return a != nil && len(a.Final.Acuses) >= tipos.Quorum }

func (a *altaGuardada) todas() []otraAlta {
	if a == nil {
		return nil
	}
	return append([]otraAlta{{a.Cuerpo, a.final()}}, a.Otras...)
}

// vale dice si hay un alta con huecos en ese turno.
func (a *altaGuardada) vale(t uint64) bool {
	c := a.en(t)
	return c != nil && c.Huecos > 0
}

// en da el alta que cuenta en un turno: la última de las firmes que ya ha empezado.
func (a *altaGuardada) en(t uint64) *tipos.Nodo {
	var m *tipos.Nodo
	for _, x := range a.todas() {
		if x.Firme && x.Cuerpo.Desde <= t && (m == nil || x.Cuerpo.Desde > m.Desde) {
			m = &x.Cuerpo
		}
	}
	return m
}

// usado dice si ya se ha firmado un alta que empieza en ese turno: cada uno admite un solo objeto.
func (a *altaGuardada) usado(t uint64) bool {
	return slices.ContainsFunc(a.todas(), func(x otraAlta) bool { return x.Cuerpo.Desde == t })
}

// quedan son las que hay que seguir recordando al firmar otra durante un turno.
func (a *altaGuardada) quedan(turno uint64) []otraAlta {
	ahora := a.en(turno)
	return slices.DeleteFunc(a.todas(), func(x otraAlta) bool {
		return x.Cuerpo.Desde <= turno && (ahora == nil || x.Cuerpo.Desde != ahora.Desde)
	})
}

func (n *Nodo) turno() uint64 {
	r := rondaDe(n.ahora())
	return sorteo.TurnoDe(r, n.rondas())
}

func (n *Nodo) inicioTurno(t uint64) time.Time {
	return time.Unix(sorteo.InicioTurno(t, n.rondas()), 0)
}

func (n *Nodo) epocaDe(t uint64) (uint32, bool) {
	return sorteo.EpocaDe(t, n.rondas(), n.c.Red.Contratos.Genesis, n.c.Red.Perfil.Dia)
}

func (n *Nodo) deseada(huecos int) tipos.Nodo {
	var i motor.Info
	if n.c.Motor != nil {
		i = n.c.Motor.Info()
	} else if n.alta != nil { // sin IA solo se da de baja: sigue siendo el mismo ordenador
		i.Motor, i.Clase = n.alta.Cuerpo.Motor, n.alta.Cuerpo.Clase
	}
	return tipos.Nodo{V: 1, Red: n.red, Cuenta: n.c.Cuenta, FirmaCuenta: n.c.FirmaCuenta, ClaveX: n.ClaveX(), Huecos: huecos,
		Motor: i.Motor, Clase: i.Clase, SO: sistema(), Identificado: n.c.Contesta}
}

func (n *Nodo) leerAlta() {
	var a altaGuardada
	if err := leerJSON(n.disco.ruta("alta.json"), &a); err != nil || a.Cuerpo.Red != n.red {
		return
	}
	// Se comprueba lo guardado: el fichero puede ser de otra clave o estar tocado.
	b, err := sobre.Abrir(a.Sobre, tipos.TNodo)
	if err != nil || b.Quien != n.dir {
		return
	}
	n.mu.Lock()
	n.alta = &a
	n.mu.Unlock()
}

// darseDeAlta consigue un alta (o una baja, con 0 huecos) con 6 acuses. Si no llega a tiempo a un
// turno, lo intenta para el siguiente.
func (n *Nodo) darseDeAlta(ctx context.Context, huecos int, hasta time.Time) error {
	quiero := n.deseada(huecos)
	for {
		n.mu.Lock()
		a := n.alta
		n.mu.Unlock()
		if a == nil && huecos == 0 && !n.c.SoloContesta {
			return nil // nunca hubo alta: no hay nada que dar de baja
		}
		// El puesto la acepta hasta un segundo antes de que empiece el turno.
		actual := n.turno()
		t := actual + 1
		if n.inicioTurno(t).Sub(n.ahora()) < n.margenAlta() {
			t++
		}
		// El primer turno en el que ya cuenta lo que se quiere, o el primero para el que no se ha firmado
		// nada. Un alta firmada para muy lejos ni estorba ni se espera a que llegue.
		nueva := a
		for ; ; t++ {
			if c := a.en(t); c != nil && (mismaAlta(*c, quiero) || huecos == 0 && c.Huecos == 0 && !n.c.SoloContesta) {
				return n.confirmarAlta(ctx, a, hasta)
			}
			if a != nil && a.Cuerpo.Desde == t && !a.final() && mismaAlta(a.Cuerpo, quiero) {
				break // quedó a medias (por ejemplo, tras un reinicio): se envía la misma
			}
			if !a.usado(t) {
				c := quiero
				c.Desde = t
				s, err := sobre.Cerrar(n.c.Clave, tipos.TNodo, c)
				if err != nil {
					return err
				}
				nueva = &altaGuardada{Sobre: s, Cuerpo: c, Otras: a.quedan(actual)}
				break
			}
		}
		// Se guarda antes de enviar: tras un corte no se firma otra distinta con el mismo «desde».
		if err := n.disco.escribirJSON(n.disco.ruta("alta.json"), nueva); err != nil {
			return errors.Join(errDisco, err)
		}
		n.mu.Lock()
		n.alta = nueva
		n.mu.Unlock()
		limite := n.inicioTurno(t).Add(-time.Second)
		if !hasta.IsZero() && hasta.Before(limite) {
			limite = hasta
		}
		ac, err := n.entregar(ctx, nueva.Sobre, limite)
		if ac != nil && ac.Numero() >= tipos.Quorum {
			listo := *nueva
			listo.Final = ac.Final()
			if e := errors.Join(n.disco.escribirJSON(n.disco.ruta("alta.json"), &listo), n.disco.guardarAlta(listo.Sobre, listo.Final)); e != nil {
				return errors.Join(errDisco, e)
			}
			n.mu.Lock()
			n.alta = &listo
			n.mu.Unlock()
			n.reg.Info("alta aceptada por los puestos", "desde", t, "huecos", huecos)
			return n.confirmarAlta(ctx, &listo, hasta)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n.anotarError("los puestos no han aceptado el alta todavía", err)
		if !hasta.IsZero() && !n.ahora().Before(hasta) {
			return err
		}
		if !n.dormir(ctx, 500*time.Millisecond) {
			return ctx.Err()
		}
	}
}

// otraVezDeAlta olvida el alta si seis puestos dicen que no la hay en ese turno y aquí se creía que sí. Pasa al cambiar de ordenador con la misma cartera, si el viejo se apaga después de encender el nuevo: se
// despide, y para la red eran uno solo. Sin esto, el nuevo trabajaría para nada hasta que alguien se diera cuenta. mantenerAlta firma otra enseguida.
func (n *Nodo) otraVezDeAlta(t uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if c := n.alta.en(t); c == nil || c.Huecos == 0 || n.alta.Guardado < tipos.Quorum {
		return // aquí ya se sabe, o todavía se está entregando
	}
	n.alta = nil
	n.reg.Warn("los puestos no tienen de alta a este ordenador: lo habrá dado de baja otro con la misma cartera al apagarse. Me doy de alta otra vez", "turno", t)
}

// mismaAlta compara dos altas sin mirar desde cuándo valen.
func mismaAlta(a, b tipos.Nodo) bool { a.Desde, b.Desde = 0, 0; return a == b }

// confirmarAlta lleva el objeto final a los puestos: sin él no la cuentan. Insiste hasta que lo tengan seis.
func (n *Nodo) confirmarAlta(ctx context.Context, a *altaGuardada, hasta time.Time) error {
	for pausa := 300 * time.Millisecond; a.final() && a.Guardado < tipos.Quorum; pausa = min(2*pausa, 15*time.Second) {
		g, err := n.guardarFinal(ctx, enlace.FinalCompleto{Final: a.Final})
		if g >= tipos.Quorum {
			b := *a
			b.Guardado = g
			n.mu.Lock()
			if n.alta == a {
				n.alta = &b
			}
			n.mu.Unlock()
			if err := n.disco.escribirJSON(n.disco.ruta("alta.json"), &b); err != nil {
				return errors.Join(errDisco, err)
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n.anotarError("el alta aún no está guardada en 6 puestos", err)
		if !hasta.IsZero() && !n.ahora().Before(hasta) {
			return err
		}
		if !n.dormir(ctx, pausa) {
			return ctx.Err()
		}
	}
	return nil
}

// margenAlta: tiempo mínimo para que un alta llegue a seis puestos antes de su turno.
func (n *Nodo) margenAlta() time.Duration {
	d := time.Duration(n.rondas()) * 3 * time.Second / 10
	return min(max(d, 2*time.Second), 10*time.Second)
}

// mantenerAlta tiene el alta al día. Tras una pausa larga se da de baja, para que el sorteo no cuente
// con un ordenador que no está; al volver, se da de alta otra vez.
func (n *Nodo) mantenerAlta(ctx context.Context) {
	if !n.esperarHora(ctx) {
		return
	}
	larga := max(2*n.duracionTurno(), 10*time.Second)
	for ctx.Err() == nil {
		huecos := n.c.Huecos
		n.mu.Lock()
		if !n.pausaIni.IsZero() && n.ahora().Sub(n.pausaIni) > larga {
			huecos = 0
		}
		n.mu.Unlock()
		if err := n.darseDeAlta(ctx, huecos, time.Time{}); err != nil && ctx.Err() == nil {
			n.anotarError("no consigo darme de alta", err)
			if errors.Is(err, errDisco) {
				n.romper(err)
				return
			}
		}
		if !n.dormir(ctx, time.Second) {
			return
		}
	}
}

func (n *Nodo) duracionTurno() time.Duration { return time.Duration(n.rondas()) * 3 * time.Second }
