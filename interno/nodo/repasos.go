package nodo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// repaso asignado por el sorteo: repetir la cuenta de un intento ajeno.
type repaso struct {
	turno   uint64
	id      string // recibo
	autor   common.Address
	j, a    int // tal como van en el dictamen
	w       *libro.Trabajo
	ej      tipos.Ejercicio
	intento tipos.Intento
	limite  time.Time // para tenerlo hecho
	entrega time.Time // hasta cuándo dan acuse los puestos
	votos   int
	probado bool // varios puestos demuestran que el recibo existe
}

// antes dice si este repaso va delante de otro: primero los de recibos que existen seguro, después el que
// antes caduca y después el que más puestos piden.
func (r *repaso) antes(o *repaso) bool {
	if r.probado != o.probado {
		return r.probado
	}
	return r.limite.Before(o.limite) || r.limite.Equal(o.limite) && r.votos > o.votos
}

// parteRepasos: como mucho una cuarta parte del tiempo de cada turno es para repasar. Por mucho que alguien
// mande, el resto queda para las tareas propias.
const parteRepasos = 4

// gastoRepasos es lo que se lleva repasado en un turno.
type gastoRepasos struct {
	turno  uint64
	tiempo time.Duration
}

// quedaRepaso da el tiempo que aún se puede repasar en este turno. Con mu tomado.
func (n *Nodo) quedaRepaso() time.Duration {
	t := n.turno()
	if t != n.repasado.turno {
		n.repasado = gastoRepasos{turno: t}
	}
	if n.ocioso() {
		return n.inicioTurno(t + 1).Sub(n.ahora())
	}
	return n.duracionTurno()/parteRepasos - n.repasado.tiempo
}

// ocioso dice si ya ha entregado lo suyo de este turno y no ha repasado nada en él. Entonces, lo que falte de turno es para un repaso. Un ordenador lento tarda más de un cuarto de turno en repasar un intento largo: sin
// esto no repasaría nunca, y si todos fueran así no cobraría nadie, porque de quien nadie comprueba nada no se paga nada. Pasó el 31-12-2026 con diez servidores pequeños: seis semanas sin un repaso. Con mu tomado.
func (n *Nodo) ocioso() bool {
	t := n.turno()
	return n.repasado == gastoRepasos{turno: t} && n.tanda != nil && n.tanda.turno == t && n.tanda.cerrada
}

// acusesRepaso: acuses de puestos distintos que demuestran que un recibo existe y llegó a tiempo. Sin ellos,
// una puerta tramposa podría inventar recibos para hacer perder el tiempo.
const acusesRepaso = 3

// ofrecido es un repaso tal como lo da una puerta. Las que aún no saben mandar los acuses no traen el campo.
type ofrecido struct {
	enlace.Repaso
	Acuses []tipos.Sobre `json:"acuses"`
}

// buscarRepasos vigila cada turno terminado y pide lo que le toque a este ordenador.
func (n *Nodo) buscarRepasos(ctx context.Context) {
	for ctx.Err() == nil {
		t := n.turno() // al empezar el turno t se sortea el repaso de t-1
		n.mu.Lock()
		vale := n.alta.vale(t)
		for id, v := range n.vistos {
			if v+4 < t {
				delete(n.vistos, id)
			}
		}
		n.mu.Unlock()
		if vale && t > 0 && n.trabajoDe(t-1) != nil {
			n.envios.Add(1)
			go func() { defer n.envios.Done(); n.repasosDe(ctx, t-1) }()
		}
		n.dormirHasta(ctx, n.inicioTurno(t+1).Add(30*time.Millisecond))
	}
}

func (n *Nodo) repasosDe(ctx context.Context, t uint64) {
	entrega := time.Unix(n.reglas.LimiteDictamen(t), 0)
	// En los turnos más cortos solo hay tres segundos entre el sorteo y el cierre.
	ventana := entrega.Sub(time.Unix(azar.Instante(n.reglas.RondaRepaso(t)), 0))
	limite := entrega.Add(-min(max(ventana/4, 700*time.Millisecond), 15*time.Second))
	azT, err := n.pedirAzar(ctx, n.reglas.RondaTareas(t), limite)
	if err != nil {
		return
	}
	azR, err := n.pedirAzar(ctx, n.reglas.RondaRepaso(t), limite)
	if err != nil {
		if ctx.Err() == nil {
			n.anotarError("no se puede saber qué repasos tocan", err)
		}
		return
	}
	// La velocidad al repasar solo se corrige repasando: si se midió en un mal rato, se va olvidando sola.
	n.mu.Lock()
	n.medida.Repaso = n.medida.Repaso * 19 / 20
	n.mu.Unlock()
	// Los recibos van llegando a los puestos: se pregunta varias veces, cada vez más espaciado.
	espera, sinAlta := 200*time.Millisecond, 0
	for vuelta := 0; n.ahora().Before(limite); vuelta++ {
		l := n.puertas.lista()
		if len(l) > 0 {
			u := l[vuelta%len(l)]
			c, fin := context.WithTimeout(ctx, 20*time.Second)
			var r struct {
				Repasos []ofrecido `json:"repasos"`
				SinAlta bool       `json:"sin_alta"`
			}
			_, err := enlace.Pedir(c, n.http, http.MethodGet, fmt.Sprintf("%s/v1/repasos/%d/%s", u, t, n.yo), nil, &r, 48<<20)
			fin()
			var f *enlace.Fallo
			switch {
			case err == nil:
				n.puertas.bien(u)
				if r.SinAlta {
					if sinAlta++; sinAlta == 2 { // dos veces, y si hay más puertas, dos distintas
						n.otraVezDeAlta(t + 1)
					}
				}
				for _, x := range r.Repasos {
					if p, err := n.prepararRepaso(t, azT, azR, x); err != nil {
						n.reg.Info("dejo un repaso que no cuadra", "motivo", err)
					} else if p != nil {
						p.limite, p.entrega = limite, entrega
						n.mu.Lock()
						n.repasos = append(n.repasos, p)
						n.mu.Unlock()
						n.despertar()
					}
				}
			case ctx.Err() != nil:
				return
			case !errors.As(err, &f):
				n.puertas.mal(u)
			}
		}
		if !n.dormir(ctx, espera) {
			return
		}
		espera = min(espera*3, 2*time.Minute)
	}
}

// prepararRepaso comprueba por su cuenta qué toca repasar de un recibo. Ni la puerta ni un puesto
// pueden colar un trabajo cambiado: la tarea y el intento salen del azar público.
func (n *Nodo) prepararRepaso(t uint64, azT, azR [32]byte, x ofrecido) (*repaso, error) {
	var r tipos.Recibo
	a, err := sobre.AbrirEn(x.Recibo, tipos.TRecibo, &r)
	if err != nil {
		return nil, err
	}
	probado := func() bool { return n.acusesDe(x.Recibo, a.ID).Suma(x.Acuses) >= acusesRepaso }
	n.mu.Lock()
	_, visto := n.vistos[a.ID]
	var espera *repaso // el mismo, sin acuses y todavía sin hacer
	for _, y := range n.repasos {
		if y.id == a.ID && !y.probado {
			espera = y
		}
	}
	n.mu.Unlock()
	if visto {
		if espera != nil && probado() {
			n.mu.Lock()
			espera.probado = true
			n.mu.Unlock()
		}
		return nil, nil
	}
	w := n.reglas.Trabajo(t, r.Campana)
	switch {
	case a.Quien == n.dir:
		return nil, errors.New("nadie se repasa a sí mismo")
	case r.Nodo != sobre.Dir(a.Quien):
		return nil, errors.New("el recibo dice ser de otro ordenador")
	case r.Red != n.red || r.Turno != t || w == nil || r.Manifiesto != w.SHAManifiesto || !n.esLaMia(w.Manifiesto):
		return nil, errors.New("el recibo es de otra red, de otro turno o de otro modelo")
	case len(r.Tareas) == 0 || len(r.Tareas) > tipos.MaxHuecos:
		return nil, errors.New("recibo sin tareas")
	}
	camp := w.Campana
	var puntos []int64
	var suma int64
	for i, ta := range r.Tareas {
		if _, e := w.Ejercicio(n.reglas.Liquidador, t, azT, common.Address(a.Quien), i); ta.J != i || ta.E != e {
			return nil, errors.New("las tareas no son las que tocaban, en orden y sin saltos")
		}
		if len(ta.R) != camp.Intentos {
			return nil, errors.New("faltan intentos")
		}
		for _, y := range ta.R {
			if !entregable(motor.Respuesta{Fichas: y.F, Fin: y.X, W: y.W}, camp.MaxFichas) {
				return nil, errors.New("lleva un intento imposible")
			}
			p := w.Puntos(len(y.F), y.W)
			puntos, suma = append(puntos, p), suma+p
		}
	}
	if suma == 0 {
		return nil, errors.New("un recibo sin puntos no se repasa")
	}
	q := sorteo.Que(azR, a.ID, puntos)
	j, b := q/camp.Intentos, q%camp.Intentos
	if x.J != j || x.A != b {
		return nil, errors.New("piden repasar algo que el sorteo no ha elegido")
	}
	si := x.Acuses != nil && probado()
	if x.Acuses != nil && !si {
		return nil, errors.New("no se demuestra que ese recibo exista: faltan acuses de tres puestos")
	}
	k, _ := w.Ejercicio(n.reglas.Liquidador, t, azT, common.Address(a.Quien), j)
	n.mu.Lock()
	n.vistos[a.ID] = t
	n.mu.Unlock()
	return &repaso{turno: t, id: a.ID, autor: a.Quien, j: j, a: b, w: w, ej: w.Ejercicios()[k], intento: r.Tareas[j].R[b], votos: x.Puestos, probado: si}, nil
}

// siguienteRepaso da el que va antes de los que caben en lo que queda para repasar. La primera tarea propia
// no espera a un repaso si después ya no fuera a caber.
func (n *Nodo) siguienteRepaso() *repaso {
	n.mu.Lock()
	defer n.mu.Unlock()
	ahora, queda := n.ahora(), n.quedaRepaso()
	tarda := func(r *repaso) time.Duration { return n.medida.repaso(len(r.intento.F)) }
	if n.ocioso() {
		tarda = func(r *repaso) time.Duration { return n.medida.repasoJusto(len(r.intento.F)) }
	}
	n.repasos = slices.DeleteFunc(n.repasos, func(r *repaso) bool { return ahora.Add(n.medida.repasoJusto(len(r.intento.F))).After(r.limite) })
	m := -1
	for i, r := range n.repasos {
		if tarda(r) <= queda && (m < 0 || r.antes(n.repasos[m])) {
			m = i
		}
	}
	if m < 0 {
		return nil
	}
	r := n.repasos[m]
	if x := n.tanda; x != nil && !x.cerrada && len(x.hechas) == 0 && len(x.huecos) > 0 && x.limite.Sub(ahora) < tarda(r)+n.faltaPara(x) {
		return nil
	}
	n.repasos = slices.Delete(n.repasos, m, m+1)
	return r
}

func (n *Nodo) hacerRepaso(ctx context.Context, r *repaso) error {
	n.mu.Lock()
	limite := n.ahora().Add(n.quedaRepaso()) // si va más lento de lo previsto, tampoco se pasa de su parte
	n.mu.Unlock()
	if r.limite.Before(limite) {
		limite = r.limite
	}
	c, fin := n.hasta(ctx, limite)
	defer fin()
	n.poner(MRevisando, "Reviso el trabajo de otro ordenador.", limite)
	var v tipos.Revision
	ini := n.rel.Ahora()
	err := n.taller.trabajo(c, true, func(c context.Context) error {
		e, err := motor.Entrada(c, n.c.Motor, r.w.Manifiesto, MensajesDe(r.ej))
		if err != nil {
			return err
		}
		az, err := n.pedirAzar(c, n.reglas.RondaTareas(r.turno), r.limite)
		if err != nil {
			return err
		}
		p, err := PeticionDe(e, r.w.Manifiesto, r.w.Campana, r.ej.ID, r.w.SHAManifiesto, r.turno, az, r.autor, r.j, r.a)
		if err != nil {
			return err
		}
		v, err = n.c.Motor.Revisar(c, p, motor.Respuesta{Fichas: r.intento.F, Fin: r.intento.X, W: r.intento.W})
		return err
	})
	total := n.rel.Ahora().Sub(ini)
	porFicha := total / time.Duration(len(r.intento.F)+1)
	n.mu.Lock()
	n.quedaRepaso() // si ha cambiado el turno, empieza otra cuenta
	n.repasado.tiempo += total
	n.mu.Unlock()
	n.contar(func(d *CuentaDelDia) { d.Segundos += int64(total.Seconds() + 0.5) })
	if errors.Is(err, errCedido) { // se repetirá si aún cabe
		n.mu.Lock()
		n.repasos = append(n.repasos, r)
		n.mu.Unlock()
		return err
	}
	if err != nil {
		if c.Err() != nil && ctx.Err() == nil {
			n.mu.Lock()
			n.medida.Repaso = max(n.medida.Repaso, porFicha) // al menos eso: el próximo así de largo no se empieza
			n.mu.Unlock()
			return context.DeadlineExceeded
		}
		return err
	}
	n.mu.Lock()
	n.medida.Repaso = mezclar(n.medida.Repaso, porFicha)
	d := tipos.Dictamen{V: 1, Red: n.red, Nodo: n.yo, Turno: r.turno, Recibo: r.id, J: r.j, A: r.a, Revision: v, Veredicto: motor.Veredicto(v, r.w.TMil(), r.w.Manifiesto.Umbrales)}
	n.mu.Unlock()
	s, err := sobre.Cerrar(n.c.Clave, tipos.TDictamen, d)
	if err != nil {
		return err
	}
	p := n.nuevaPrueba(s, r.turno, r.entrega)
	if err := n.disco.guardarPrueba(p); err != nil {
		n.anotarError("no puedo guardar un repaso en el disco", err)
	}
	if d.Veredicto != "bien" {
		n.reg.Info("un repaso no cuadra", "recibo", r.id[:12], "veredicto", d.Veredicto, "suma_m", v.SumaM, "suma_w", v.SumaW)
	}
	fichas := int64(len(r.intento.F))
	n.enviar(ctx, p, func(h *CuentaDelDia) { h.Repasos++; h.Fichas += fichas })
	return nil
}
