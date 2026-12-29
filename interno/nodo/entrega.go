package nodo

import (
	"context"
	"errors"
	"net/http"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// entregar lleva un objeto a los puestos a través de una puerta y lo repite por otras hasta reunir 6
// acuses o hasta que se acabe el plazo. Los acuses se comprueban aquí: ninguna puerta puede inventarlos.
func (n *Nodo) entregar(ctx context.Context, s tipos.Sobre, limite time.Time) (*enlace.Acuses, error) {
	b, err := sobre.B64.DecodeString(s.C)
	if err != nil {
		return nil, err
	}
	ac := n.acusesDe(s, sobre.ID(b))
	// Se acepta un último intento que empiece justo antes del límite: decide el reloj del puesto.
	ctx, fin := n.hasta(ctx, limite.Add(2*time.Second))
	defer fin()
	pausa := 300 * time.Millisecond
	var ultimo error = errors.New("ninguna puerta contesta")
	for vuelta := 0; ; vuelta++ {
		for _, u := range n.puertas.todas() {
			if !n.ahora().Before(limite) && vuelta > 0 {
				return ac, ultimo
			}
			c, fin := context.WithTimeout(ctx, 20*time.Second)
			var r enlace.RespuestaObjeto
			_, err := enlace.Pedir(c, n.http, http.MethodPost, u+"/v1/objetos", enlace.ConSobre{Sobre: s}, &r, 1<<20)
			fin()
			if ctx.Err() != nil {
				return ac, errors.Join(ctx.Err(), ultimo)
			}
			var f *enlace.Fallo
			switch {
			case err == nil:
				n.puertas.bien(u)
				if ac.Suma(r.Acuses) >= tipos.Quorum {
					return ac, nil
				}
				ultimo = faltanAcuses(ac.Numero(), r.Rechazos)
			case errors.As(err, &f):
				ultimo = err
				if f.Estado == http.StatusTooManyRequests {
					n.dormir(ctx, min(max(f.Espera, time.Second), 10*time.Second))
				}
			default:
				ultimo = err
				n.puertas.mal(u)
			}
		}
		if !n.dormir(ctx, pausa) {
			return ac, errors.Join(ctx.Err(), ultimo)
		}
		pausa = min(pausa*2, 15*time.Second)
		if !n.ahora().Before(limite) {
			return ac, ultimo
		}
	}
}

// faltanAcuses explica con palabras del propio puesto por qué no se llega a seis.
func faltanAcuses(hay int, rs []enlace.Rechazo) error {
	cuenta := map[string]int{}
	mejor := enlace.Rechazo{}
	for _, r := range rs {
		cuenta[r.Codigo]++
		if cuenta[r.Codigo] > cuenta[mejor.Codigo] {
			mejor = r
		}
	}
	return &sinAcuses{hay: hay, por: mejor}
}

type sinAcuses struct {
	hay int
	por enlace.Rechazo
}

func (s *sinAcuses) Error() string {
	t := "solo hay " + itoa(s.hay) + " acuses de los 6 que hacen falta"
	if s.por.Codigo != "" {
		t += " (" + s.por.Codigo + ": " + s.por.Detalle + ")"
	}
	return t
}

// guardarFinal reparte un objeto con sus seis acuses. Devuelve cuántos puestos lo tienen.
func (n *Nodo) guardarFinal(ctx context.Context, f enlace.FinalCompleto) (int, error) {
	mejor := 0
	var ultimo error = errors.New("ninguna puerta contesta")
	for _, u := range n.puertas.todas() {
		c, fin := context.WithTimeout(ctx, 20*time.Second)
		var r struct {
			N int `json:"guardado_en"`
		}
		_, err := enlace.Pedir(c, n.http, http.MethodPost, u+f.Ruta(), f, &r, enlace.MaxCuerpo)
		fin()
		if ctx.Err() != nil {
			return mejor, ctx.Err()
		}
		var fa *enlace.Fallo
		if err != nil {
			ultimo = err
			if !errors.As(err, &fa) {
				n.puertas.mal(u)
			}
			continue
		}
		n.puertas.bien(u)
		if r.N > tipos.NumPuestos {
			r.N = tipos.NumPuestos
		}
		if mejor = max(mejor, r.N); mejor >= tipos.Quorum {
			return mejor, nil
		}
		ultimo = errors.New("solo lo han guardado " + itoa(mejor) + " puestos")
	}
	return mejor, ultimo
}

// mandar entrega una prueba: primero los acuses y después el objeto final. Lo que no se pueda terminar
// ahora queda en el disco y en la lista de pendientes. Devuelve si el objeto llegó a ser final.
func (n *Nodo) mandar(ctx context.Context, p *prueba) bool {
	n.enVuelo.Add(1)
	defer n.enVuelo.Add(-1)
	guardar := func() {
		if err := n.disco.guardarPrueba(p); err != nil {
			n.anotarError("no puedo guardar una prueba en el disco", err)
		}
	}
	if !p.esFinal() {
		ac, err := n.entregar(ctx, p.Sobre, time.UnixMilli(p.Limite))
		if ac != nil {
			p.Final = ac.Final()
		}
		if !p.esFinal() {
			if ctx.Err() == nil { // se acabó el plazo; si no, es que el programa se cierra
				p.Abandonada = "sin 6 acuses a tiempo"
				if err != nil {
					p.Abandonada += ": " + err.Error()
				}
				n.anotarError("no he podido entregar "+nombreDe(p.Sobre.T), err)
			}
			guardar()
			return false
		}
		guardar()
	}
	g, err := n.guardarFinal(ctx, enlace.FinalCompleto{Final: p.Final})
	var fa *enlace.Fallo
	if g < tipos.Quorum && errors.As(err, &fa) && fa.Codigo == "sin_objeto" { // han cambiado de manos y ninguno lo vio
		g, err = n.guardarFinal(ctx, enlace.FinalCompleto{Final: p.Final, Sobre: &p.Sobre})
	}
	p.Guardado = max(p.Guardado, g)
	guardar()
	if !p.terminada() {
		n.reg.Info("un objeto final aún no está en 6 puestos; se reintentará", "tipo", p.Sobre.T, "guardado_en", p.Guardado, "error", err)
		n.mu.Lock()
		n.cola = append(n.cola, p)
		n.mu.Unlock()
	}
	return true
}

// repasarPendientes vuelve a intentar lo que quedó a medias: tras un corte, un reinicio o una avería.
func (n *Nodo) repasarPendientes(ctx context.Context) {
	cola := n.disco.leerPendientes()
	n.mu.Lock()
	n.cola = append(n.cola, cola...)
	n.mu.Unlock()
	espera := time.Second
	for n.dormir(ctx, espera) {
		n.mu.Lock()
		cola, n.cola = n.cola, nil
		n.mu.Unlock()
		for i, p := range cola {
			if ctx.Err() != nil {
				n.mu.Lock()
				n.cola = append(n.cola, cola[i:]...)
				n.mu.Unlock()
				return
			}
			ahora := n.ahora().UnixMilli()
			switch {
			case p.esFinal() && p.Cierre > 0 && ahora > p.Cierre:
				p.Abandonada = "los puestos ya no aceptan objetos de esa época"
			case !p.esFinal() && ahora > p.Limite:
				p.Abandonada = "sin 6 acuses a tiempo"
			default:
				n.mandar(ctx, p) // si sigue a medias, vuelve sola a la lista
				continue
			}
			n.anotarError("un trabajo hecho no se pudo entregar", errors.New(p.Abandonada))
			if err := n.disco.guardarPrueba(p); err != nil {
				n.anotarError("no puedo guardar una prueba en el disco", err)
			}
		}
		n.mu.Lock()
		quedan := len(n.cola)
		n.mu.Unlock()
		if espera = min(espera*2, 5*time.Minute); quedan == 0 {
			espera = 30 * time.Second
		}
	}
}

func (n *Nodo) pendientes() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.cola) + int(n.enVuelo.Load())
}

func nombreDe(t string) string {
	switch t {
	case tipos.TRecibo:
		return "las tareas de un turno"
	case tipos.TDictamen:
		return "un repaso"
	case tipos.TNodo:
		return "el alta"
	}
	return "un objeto"
}
