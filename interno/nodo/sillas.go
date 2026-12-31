package nodo

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/contestadores"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// epocasGuardadas: de cuántas épocas con trabajo conserva este ordenador sus pruebas. Se cuentan solo aquellas en
// las que hizo algo: si los puestos desaparecen no hay trabajo nuevo, y lo que quedó sin pagar, seis o siete épocas,
// sigue aquí los 80 DIA que tardan en cambiar de manos y volver a admitirlo.
const epocasGuardadas = 10

// abrirSillas prepara quién ocupa cada puesto. Sin cadena sirven los de red.json o lo último que se supo.
func (n *Nodo) abrirSillas() (err error) {
	if n.sil = n.c.Sillas; n.sil != nil {
		return nil
	}
	n.silMio = true
	n.sil, err = sillas.Nuevo(sillas.Config{Red: n.c.Red, Cadena: sillas.AbrirPerezosa(n.c.Red), Ruta: n.disco.ruta("sillas.json"), Mudas: n.disco.ruta("puertas-mudas.json"),
		HTTP: n.http, SoloHistoria: true, Registro: n.reg, Ahora: n.rel.Ahora})
	return err
}

// acusesDe prepara la comprobación de los acuses de un objeto propio: de quien ocupaba cada puesto a esa
// hora, y a una hora posible para ese objeto.
func (n *Nodo) acusesDe(s tipos.Sobre, id string) *enlace.Acuses {
	ac := &enlace.Acuses{Red: n.red, T: s.T, ID: id, Puestos: n.sil}
	if n.reglas != nil {
		if o, err := n.reglas.Leer(s); err == nil {
			ac.Desde = n.reglas.Comienzo(o)
			if m, hay := n.reglas.Plazo(o); hay {
				ac.Hasta = m
			}
		}
	}
	return ac
}

// --- Volver a entregar ---

// reentrega es el fichero de un objeto final que quizá no tengan los puestos de ahora.
type reentrega struct {
	ruta  string
	epoca uint32
	alta  bool
}

func (r reentrega) leer() (enlace.FinalCompleto, error) {
	if r.alta {
		return leerAlta(r.ruta)
	}
	p, err := leerPrueba(r.ruta)
	if err != nil {
		return enlace.FinalCompleto{}, err
	}
	return enlace.FinalCompleto{Final: p.Final, Sobre: &p.Sobre}, nil
}

// reentregas es lo que ya se sabe de lo vuelto a entregar.
type reentregas struct {
	mu        sync.Mutex
	hechas    map[string]bool
	veces     map[string]int
	sobran    map[uint32]bool // épocas ya pagadas cuyas cuentas tienen los puestos: no necesitan nada
	conObjeto map[uint32]bool // épocas de las que les falta algo: se manda ya el objeto entero
}

// reentregar: si la red cambia de manos, los puestos nuevos no vieron lo que se hizo antes y puede que nadie
// más se lo enseñe. Quien lo hizo guarda la prueba: la vuelve a entregar, con el objeto entero, mientras
// dure el plazo. Con las pruebas de todos se pagan las épocas que quedaron pendientes.
func (n *Nodo) reentregar(ctx context.Context) {
	cada := 30 * time.Second
	if n.c.Red.Perfil.Nombre == "local" {
		cada = 2 * time.Second
	}
	r := &reentregas{hechas: map[string]bool{}, veces: map[string]int{}, sobran: map[uint32]bool{}, conObjeto: map[uint32]bool{}}
	esperado := false
	for vuelta := 1; n.dormir(ctx, cada); vuelta++ {
		if vuelta%1000 == 0 {
			n.podarPruebas()
		}
		l, fin, err := n.porReentregar(r)
		if err != nil {
			n.anotarError("no puedo leer las pruebas de lo que hice", err)
		}
		if len(l) == 0 {
			continue
		}
		// Miles de ordenadores a la vez tumbarían a los puestos nuevos: cada uno empieza en un momento distinto y
		// reparte lo suyo en la primera cuarta parte del plazo.
		queda := max(fin.Sub(n.ahora()), 0)
		if !esperado {
			esperado = true
			if !n.dormir(ctx, rand.N(min(queda/20, 10*time.Minute)+1)) {
				return
			}
		}
		const aLaVez = 4
		pausa := min(queda/4/time.Duration(len(l)), 5*time.Second) * aLaVez
		n.reg.Info("los puestos han cambiado de manos: vuelvo a entregar lo que hice", "objetos", len(l))
		var g sync.WaitGroup
		var bien atomic.Int64
		cola := make(chan reentrega)
		for range aLaVez {
			g.Go(func() {
				for x := range cola {
					if n.reentregarUno(ctx, r, x) {
						bien.Add(1)
					}
					n.dormir(ctx, pausa)
				}
			})
		}
		for _, x := range l {
			select {
			case cola <- x:
			case <-ctx.Done():
			}
		}
		close(cola)
		g.Wait()
		n.reg.Info("entregado otra vez", "guardados", bien.Load(), "de", len(l))
	}
}

// reentregarUno dice si los puestos ya lo tienen. Primero van solo los acuses: si no les falta el objeto, basta.
func (n *Nodo) reentregarUno(ctx context.Context, r *reentregas, x reentrega) bool {
	r.mu.Lock()
	entero := r.conObjeto[x.epoca]
	sobra := r.sobran[x.epoca] && !x.alta
	r.mu.Unlock()
	if sobra {
		return false
	}
	f, err := x.leer()
	if err != nil {
		n.anotarError("no puedo leer una prueba de lo que hice", err)
		r.mu.Lock()
		r.hechas[x.ruta] = true
		r.mu.Unlock()
		return false
	}
	guardados := 0
	if len(f.Acuses) >= tipos.Quorum {
		if !entero {
			guardados, err = n.guardarFinal(ctx, enlace.FinalCompleto{Final: f.Final})
		}
		var fa *enlace.Fallo
		if tarde := errors.As(err, &fa) && fa.Codigo == "tarde"; guardados < tipos.Quorum && !tarde {
			guardados, err = n.guardarFinal(ctx, f)
			r.mu.Lock()
			r.conObjeto[x.epoca] = true
			r.mu.Unlock()
		}
		if fa = nil; errors.As(err, &fa) && fa.Codigo == "tarde" && !x.alta {
			r.mu.Lock()
			r.sobran[x.epoca] = true
			r.mu.Unlock()
			return false
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.veces[x.ruta]++
	// Con seis basta. Si no se llega, con uno también: se copian entre ellos.
	if len(f.Acuses) < tipos.Quorum || guardados >= tipos.Quorum || guardados > 0 && r.veces[x.ruta] >= 3 {
		r.hechas[x.ruta] = true
	}
	return guardados > 0
}

// porReentregar busca los objetos finales de las épocas cuya entrega se ha vuelto a abrir, sin leerlos: pueden
// ser miles. fin es cuándo se cierra la primera de esas entregas.
func (n *Nodo) porReentregar(r *reentregas) (l []reentrega, fin time.Time, err error) {
	ahora := n.ahora().Unix()
	abierta := func(e uint32) bool {
		_, si := n.reglas.Reabierta(e)
		return si && ahora <= n.reglas.EntregaHasta(e)
	}
	es, err := n.disco.epocas()
	fallos := []error{err}
	es = slices.DeleteFunc(es, func(e uint32) bool { return !abierta(e) })
	actual, hay := n.epocaDe(n.turno())
	if len(es) == 0 && (!hay || !abierta(actual)) {
		return nil, fin, err
	}
	fin = time.Unix(n.reglas.EntregaHasta(actual), 0)
	r.mu.Lock()
	defer r.mu.Unlock()
	poner := func(rs []string, e uint32, alta bool) {
		for _, x := range rs {
			if !r.hechas[x] && (alta || !r.sobran[e]) {
				l = append(l, reentrega{x, e, alta})
			}
		}
	}
	// Las altas, siempre y antes que nada: valen en épocas muy posteriores a la suya.
	as, err := n.disco.rutasAltas()
	fallos = append(fallos, err)
	poner(as, actual, true)
	for _, e := range es { // de la más vieja a la más nueva: así se cierran las cuentas
		ps, err := n.disco.rutasPruebas(e)
		fallos = append(fallos, err)
		poner(ps, e, false)
		if t := time.Unix(n.reglas.EntregaHasta(e), 0); t.Before(fin) {
			fin = t
		}
	}
	return l, fin, errors.Join(fallos...)
}

// podarPruebas borra las de épocas viejas, salvo que se puedan estar entregando otra vez.
func (n *Nodo) podarPruebas() {
	es, err := n.disco.epocas()
	if err != nil {
		n.anotarError("no puedo mirar las pruebas guardadas", err)
		return
	}
	ahora := n.ahora().Unix()
	for _, e := range es[:max(0, len(es)-epocasGuardadas)] {
		if n.reglas != nil {
			if _, si := n.reglas.Reabierta(e); si && ahora <= n.reglas.EntregaHasta(e) {
				continue
			}
		}
		if err := n.disco.borrarEpoca(e); err != nil {
			n.anotarError("no puedo borrar unas pruebas viejas", err)
		}
	}
}

// --- Disco ---

// guardarAlta conserva cada alta con sus acuses, también cuando después hay otra: las cuentas de los turnos
// en los que valía la necesitan.
func (d *disco) guardarAlta(s tipos.Sobre, f tipos.Final) error {
	if len(f.Acuses) < tipos.Quorum {
		return nil
	}
	var c tipos.Nodo
	a, err := sobre.AbrirEn(s, tipos.TNodo, &c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(d.ruta("altas"), 0o700); err != nil {
		return err
	}
	return d.escribirJSON(d.ruta("altas", fmt.Sprintf("%012d-%s.json", c.Desde, a.ID[:16])), enlace.FinalCompleto{Final: f, Sobre: &s})
}

const maxAltasGuardadas = 400

// rutasAltas de la más antigua a la más nueva. Las que pasan del máximo se borran.
func (d *disco) rutasAltas() ([]string, error) {
	rs, err := filepath.Glob(d.ruta("altas", "*.json"))
	if err != nil {
		return nil, err
	}
	slices.Sort(rs)
	var fallos []error
	for len(rs) > maxAltasGuardadas {
		fallos = append(fallos, os.Remove(rs[0]))
		rs = rs[1:]
	}
	return rs, errors.Join(fallos...)
}

func leerAlta(ruta string) (f enlace.FinalCompleto, err error) {
	if err = leerJSON(ruta, &f); err == nil && f.Sobre == nil {
		err = errors.New("no trae el objeto")
	}
	if err != nil {
		return f, fmt.Errorf("alta dañada %s: %w", filepath.Base(ruta), err)
	}
	return f, nil
}

// epocas de las que hay pruebas guardadas, en orden.
func (d *disco) epocas() ([]uint32, error) {
	es, err := os.ReadDir(d.ruta("pruebas"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil // todavía no ha terminado ninguna
	}
	if err != nil {
		return nil, err
	}
	var l []uint32
	for _, e := range es {
		if n, err := strconv.ParseUint(e.Name(), 10, 32); err == nil {
			l = append(l, uint32(n))
		}
	}
	slices.Sort(l)
	return l, nil
}

// --- Otras puertas ---

const maxVistas = 1000 // puertas que se recuerdan

// buscarMas añade las puertas apuntadas a mano, las que se anuncian en el contrato Registro y, si este equipo contesta a personas, las que
// conocen las propias puertas. Se prueban como las demás: que alguien las nombre no las hace de fiar. Buscar en el Registro puede tardar, así que
// se hace por detrás.
func (p *puertas) buscarMas(ctx context.Context) {
	mano, err := enlace.LeerPuertas(p.n.c.Datos)
	if err != nil {
		p.n.anotarError("no puedo leer las puertas apuntadas a mano", err)
	}
	p.añadir(mano, true)
	cada := time.Hour
	if p.n.c.Red.Perfil.Nombre == "local" {
		cada = 15 * time.Second
	}
	ahora := p.n.rel.Ahora()
	l := p.lista()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(l) == 0 && p.probadas { // sin ninguna que contesta no se espera una hora
		cada = min(cada, 20*time.Second)
	}
	// Quien contesta empieza con las que ya sabe: hay personas esperando y la cadena puede tardar.
	toca := !p.buscando && ahora.Sub(p.anunciadas) > cada && !(p.n.c.Contesta && p.anunciadas.IsZero() && len(l) == 0 && len(p.v) > 0 && !p.probadas)
	p.probadas = true
	if !toca {
		return
	}
	p.anunciadas, p.buscando = ahora, true
	go func() {
		var otras []string
		if p.n.c.Contesta && len(l) > 0 {
			c, fin := context.WithTimeout(ctx, 15*time.Second)
			var r contestadores.Respuesta
			if _, err := enlace.Pedir(c, p.n.http, http.MethodGet, l[rand.IntN(len(l))]+"/v1/contestadores", nil, &r, contestadores.MaxRespuesta); err == nil {
				otras = enlace.Variadas(r.Puertas, nil)
			}
			fin()
			p.añadir(otras[:min(len(otras), 100)], false)
		}
		c, fin := context.WithTimeout(ctx, time.Minute)
		defer fin()
		otras, err := p.n.sil.PuertasAnunciadas(c)
		if err != nil && ctx.Err() == nil {
			p.n.reg.Debug("no puedo leer las puertas anunciadas", "error", err)
		}
		p.añadir(otras, false)
		p.mu.Lock()
		p.buscando = false
		p.mu.Unlock()
		select {
		case p.avisar <- struct{}{}:
		default:
		}
	}()
}

// añadir apunta puertas para probarlas. Si ya se recuerdan muchas, cada una ocupa el sitio de otra que no contesta.
func (p *puertas) añadir(us []string, fija bool) {
	local := p.n.c.Red.Perfil.Nombre == "local"
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, u := range us {
		u, err := enlace.LimpiarPuerta(u, local)
		if err != nil {
			continue
		}
		if x := p.de(u); x != nil {
			x.fija = x.fija || fija
			continue
		}
		if len(p.v) >= maxVistas && !fija {
			peor := -1
			for i, x := range p.v {
				if !x.fija && !x.activa && x.fallos > 0 && (peor < 0 || x.fallos > p.v[peor].fallos) {
					peor = i
				}
			}
			if peor < 0 {
				continue
			}
			p.v = slices.Delete(p.v, peor, peor+1)
		}
		p.v = append(p.v, &vistaPuerta{url: u, fija: fija})
		p.n.reg.Info("conozco otra puerta de entrada", "puerta", u)
	}
}
