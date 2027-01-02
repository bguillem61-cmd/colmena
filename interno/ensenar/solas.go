package ensenar

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/aprendido"
	"colmena/interno/descarga"
	"colmena/interno/premios"
	"colmena/interno/tipos"
)

// Las carreras que salen solas. Los servidores que llevan alguno de los nueve puestos procuran que siempre haya una en marcha, sin que nadie dé una
// orden: la abre el puesto que va antes esa semana, y los demás la siguen para que haya copias. El orden sale del azar público (Orden), así que todos saben a quién le toca sin hablar entre ellos, y no salen nueve a la vez. Y como es el
// mismo con el que se paga, quien va antes abre la suya aunque otro se haya adelantado: si no, uno que abriera siempre el primero se quedaría con todas las semanas. Cada carrera acaba con su semana, porque cada semana se paga una.

// ConfigSolas de un servidor con puestos.
type ConfigSolas struct {
	Mesa    ConfigMesa                              // sin Firmante, Crear ni Serie; su Buscador, con Paga
	Serie   func(context.Context) (*DeSerie, error) // lo que se sabe de la red en este momento
	Puestos func() map[int]Firmante                 // los que lleva ahora este servidor, por su número desde 0
	// Sigue da la última carrera de la que puede partir la siguiente, con la huella y el número de su último paso: así lo que se aprende una semana no se pierde
	// aunque la IA de todos tarde en cambiar. ok es falso si no hay ninguna. Puede faltar.
	Sigue func(context.Context) (carrera, huella string, paso int, ok bool)
	// Copiar pasa a los puestos de aquí el final de la carrera que lleva esta mesa. nil cuando ya lo tienen. Puede faltar.
	Copiar func(ctx context.Context, carrera string) error
	// NoLleva dice si el servidor de otro puesto ha contestado que no puede llevar una mesa: sus turnos son de los demás. nil = no se sabe.
	NoLleva func(ctx context.Context, puesto int) bool
	// Avanzan son las carreras que han cerrado algún paso hace poco según los registros que enseñan los demás: otros las ven, aunque desde aquí no se llegue a su mesa. Antes de mitad de semana hacen esperar un DIA como mucho (noSeLlega); después, siempre. ok es falso mientras no se les haya
	// podido preguntar. Puede faltar.
	Avanzan func(ctx context.Context) (l []Mesa, ok bool)
	// Puedo se llama cada vez que cambia si este servidor puede llevar una mesa. Puede faltar.
	Puedo  func(bool)
	Semana Semana
	Turno  time.Duration // lo que se le da a cada puesto para abrirla antes de que le toque al siguiente
}

// toca dice con cuál de los puestos de aquí, suyos, hay que abrir ahora una carrera, o -1 si no hay que abrirla. hay es la que más conviene de las que están en marcha, si hay alguna. Desde que acaba la de la semana anterior le toca a cada puesto según
// su sitio en el orden de esta, un Turno después que al que va delante, sin contar a los que dicen que no llevan mesa. Y no se le pasa: si vuelve tarde la abre igual, aunque esté en marcha la de uno que va detrás. Desde mitad de semana ya no:
// lo que se lleva enseñado en la que hay cuenta más, y solo se abre otra si no se ve ninguna.
func (s *solas) toca(ctx context.Context, ahora time.Time, suyos map[int]Firmante, hay ...Mesa) (int, error) {
	w, o, t := s.Semana, s.Mesa.Buscador.Orden, ahora.Unix()
	e := w.De(t)
	empieza := time.Unix(w.abre(e), 0)
	if ahora.Before(empieza) {
		return -1, nil
	}
	sitio, err := o.De(ctx, e)
	if err != nil {
		return -1, fmt.Errorf("no consigo el azar público que dice a quién le toca abrir la carrera: %w", err)
	}
	mio := -1
	for i := range suyos {
		if mio < 0 || sitio[i] < sitio[mio] {
			mio = i
		}
	}
	if mio < 0 {
		return -1, nil
	}
	// Los registros los tienen los nueve. Al empezar la semana no hay nada que mirar en ellos; después, antes de abrir, tiene que haber contestado alguien.
	primera, sabe := ahora.Before(empieza.Add(tipos.NumPuestos*s.Turno)), true
	if s.Avanzan != nil {
		var l []Mesa
		if l, sabe = s.Avanzan(ctx); !sabe && !primera {
			return -1, nil
		}
		hay = slices.Concat(hay, slices.DeleteFunc(l, func(m Mesa) bool { return s.perdidas[m.Carrera] || t < w.mitad(e) && s.noSeLlega(m, hay, ahora) })) // pasada la mitad ya no: si abriera otra que va antes, se perdería lo que todos llevan enseñado
	}
	suya := vez{semana: e, sitio: sitio[mio], desde: ahora.UnixMilli()}
	for _, m := range hay {
		x, err := o.vez(ctx, m)
		if err != nil {
			return -1, err
		}
		if x.semana == e && (t >= w.mitad(e) || x.antes(suya)) {
			s.nadie = time.Time{}
			return -1, nil
		}
	}
	if s.nadie.IsZero() {
		s.nadie = ahora
	}
	if !primera { // pasada la primera vuelta se espera antes un turno entero, por si es que ahora no llego a la que hay
		empieza = s.nadie.Add(s.Turno)
	} else if s.empezo.After(empieza) { // acaba de encenderse: puede que los que van antes también
		empieza = s.empezo
	}
	var antes []int
	for i, n := range sitio {
		if n < sitio[mio] {
			antes = append(antes, i)
		}
	}
	le := func() bool { return !ahora.Before(empieza.Add(time.Duration(len(antes)) * s.Turno)) }
	if ahora.Before(empieza) || !le() && s.NoLleva == nil {
		return -1, nil
	}
	if !le() {
		if antes = s.losQuePueden(ctx, antes); !le() {
			return -1, nil
		}
	}
	return mio, nil
}

// noSeLlega dice si una carrera que avanza según los registros ya no hace esperar: desde hace un DIA se sabe de ella solo por ellos, y en todo ese rato este servidor no ha visto su mesa ni una vez. A su gente le pasará lo mismo, y si nadie abriera otra
// se quedaría sin enseñar toda la semana. hay son las que sí se ven.
func (s *solas) noSeLlega(m Mesa, hay []Mesa, ahora time.Time) bool {
	if slices.ContainsFunc(hay, func(x Mesa) bool { return x.Carrera == m.Carrera }) {
		delete(s.oidas, m.Carrera)
		return false
	}
	desde, ya := s.oidas[m.Carrera]
	if !ya {
		if s.oidas == nil {
			s.oidas = map[string]time.Time{}
		}
		s.oidas[m.Carrera] = ahora
		return false
	}
	return ahora.Sub(desde) >= time.Duration(s.Semana.Dura/7)*time.Second
}

// losQuePueden quita a los puestos cuyo servidor dice que no lleva mesa. Si dos servidores no lo ven igual pueden salir dos carreras a la vez: después se juntan todos en una (Buscador.Mejor).
func (c ConfigSolas) losQuePueden(ctx context.Context, puestos []int) []int {
	no := make([]bool, tipos.NumPuestos)
	ctx, fin := context.WithTimeout(ctx, 6*time.Second)
	defer fin()
	var w sync.WaitGroup
	for _, i := range puestos {
		w.Go(func() { no[i] = c.NoLleva(ctx, i) })
	}
	w.Wait()
	return slices.DeleteFunc(puestos, func(i int) bool { return no[i] })
}

// LlevarSolas no vuelve hasta que se cancela ctx. Lo que falle se dice y se vuelve a intentar: nunca para el servidor.
func LlevarSolas(ctx context.Context, c ConfigSolas) error {
	if c.Mesa.Registro == nil {
		c.Mesa.Registro = log.New(io.Discard, "", 0)
	}
	dice, antes := c.Mesa.Dice, ""
	c.Mesa.Dice = func(s string) { // se repasa cada poco: cada cosa se dice una vez
		if s != antes && dice != nil {
			antes = s
			dice(s)
		}
	}
	if c.Mesa.Cada == 0 {
		c.Mesa.Cada = 10 * time.Minute
	}
	if c.Puedo == nil {
		c.Puedo = func(bool) {}
	}
	if por := c.Mesa.memoria(); por != "" { // no va a cambiar mientras esté encendido
		c.Puedo(false)
		c.Mesa.Dice(por + ". Lo demás sigue igual, y las carreras las llevan otros.")
		<-ctx.Done()
		return ctx.Err()
	}
	soltar, err := c.Mesa.tomar()
	if err != nil {
		return err
	}
	defer soltar()
	c.Mesa.Buscador.SoloPaga, c.Mesa.Buscador.Todas = true, true
	c.Mesa.Buscador.Vive = func(m Mesa) bool { return c.Semana.Vive(m.Desde/1000, time.Now().Unix()) }
	s := &solas{ConfigSolas: c, empezo: time.Now(), malas: map[string]int{}, perdidas: map[string]bool{}, poco: max(time.Second, min(cadaBusqueda, c.Turno/4))}
	for ctx.Err() == nil {
		espera, err := s.vuelta(ctx)
		if err != nil && ctx.Err() == nil {
			c.Mesa.Registro.Printf("fallo de la mesa: %v", err)
			c.Mesa.Dice(strings.TrimRight(mayuscula(err.Error()), ".") + ". Lo vuelvo a intentar.")
		}
		select {
		case <-ctx.Done():
		case <-time.After(espera):
		}
	}
	return ctx.Err()
}

type solas struct {
	ConfigSolas
	poco           time.Duration // cada cuánto se mira
	python, codigo string
	empezo         time.Time // desde cuándo mira este servidor
	nadie          time.Time // desde cuándo no se ve ninguna carrera que vaya antes que la que se abriría aquí
	encima         time.Time // hasta cuándo no se intenta otra vez abrir la de aquí mientras haya otra en marcha, porque no se ha podido
	ultima         string    // la última que se ha visto acabar aquí, y cuándo
	acabo          time.Time
	malas          map[string]int       // veces seguidas que no se ha podido seguir con lo que hay en una carpeta
	perdidas       map[string]bool      // las que se dejaron porque no las puede llevar nadie
	oidas          map[string]time.Time // desde cuándo se sabe de una solo por los registros, sin haber llegado a su mesa
}

// vuelta mira qué hay que hacer ahora y lo hace: seguir con la mía, seguir la de otro, abrir una si me toca o esperar.
func (s *solas) vuelta(ctx context.Context) (espera time.Duration, err error) {
	m, suyos := s.Mesa, s.Puestos()
	if len(suyos) == 0 {
		s.nadie = time.Time{}
		return s.poco, nil
	}
	propia := filepath.Join(CarpetaMesas(m.Datos), carpetaPropia)
	por := m.disco(s.discoQueHaceFalta(propia))
	if l := Carreras(m.Datos); por != "" && len(l) > 1 { // lo que ocupa la que se dejó por otra. La última que se ha llevado aquí no se toca: habría que copiarla entera otra vez
		if x, err := leerCarpeta(l[0]); err == nil {
			s.recoger(x.Carrera, true)
			por = m.disco(s.discoQueHaceFalta(propia))
		}
	}
	ocupado := m.puertoLibre()
	if s.Puedo(por == "" && ocupado == nil); por != "" {
		return s.Turno, errors.New(por)
	}
	if ocupado != nil {
		return s.poco, ocupado
	}
	if s.python == "" {
		if s.python, s.codigo, err = m.preparar(ctx); err != nil {
			return s.Turno, err
		}
	}
	var aqui []Mesa
	x, mal := leerCarpeta(propia)
	if mal == nil && s.sirve(x, propia) && s.laMia(ctx, x, propia) {
		aqui = append(aqui, x)
	}
	l, _, err := m.Buscador.buscar(ctx, aqui...)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	// La mía, si el servidor se ha apagado a mitad, y mientras no haya otra mejor: de cada semana se paga una sola.
	if len(aqui) > 0 && err == nil && l[0].Carrera == x.Carrera {
		if k, mia := deQuienEs(x, suyos); mia {
			m.Firmante, s.nadie = k, time.Time{}
			m.Dice(fmt.Sprintf("Sigo con la carrera que abrí: %.12s, paso %d.", x.Carrera, x.Paso))
			empezo := time.Now()
			return s.poco, s.apuntar(propia, empezo, m.llevar(ctx, s.python, s.codigo, propia, []string{"servir"}, s.bastaDe(ctx)))
		}
	}
	if err != nil && !errors.Is(err, ErrNinguna) {
		m.Registro.Printf("al buscar una carrera: %v", err)
	}
	if err != nil { // una de la que solo quede la copia de aquí: sus equipos volverán en cuanto la vean anunciada
		var copias []Mesa
		for _, d := range Carreras(m.Datos) {
			if x, err := leerCarpeta(d); err == nil && d != propia && s.sirve(x, d) && entera(d) {
				copias = append(copias, x)
			}
		}
		if l, _, err := m.Buscador.elegir(ctx, copias); err == nil {
			m.Firmante, _ = deQuienEs(l[0], suyos)
			empezo, d := time.Now(), l[0].carpeta
			return s.poco, s.apuntar(d, empezo, m.seguir(ctx, s.python, s.codigo, l[:1], s.bastaDe(ctx)))
		}
	}
	ahora, n := time.Now(), -1
	var fallo error
	if err != nil {
		n, fallo = s.toca(ctx, ahora, suyos)
	} else if !ahora.Before(s.encima) {
		n, fallo = s.toca(ctx, ahora, suyos, l[0])
	}
	if n >= 0 {
		abierta, espera, mal := s.abrirCon(ctx, n, suyos[n], err == nil)
		if abierta || err != nil {
			return espera, mal
		}
		if mal != nil {
			m.Registro.Printf("no se ha podido abrir la carrera del puesto %d: %v", n+1, mal)
		}
		s.encima = time.Now().Add(tipos.NumPuestos * s.Turno)
	}
	if err == nil { // la de otro
		m.Firmante, _ = deQuienEs(l[0], suyos)
		s.recoger(l[0].Carrera, false)
		return s.poco, m.seguir(ctx, s.python, s.codigo, l, s.bastaDe(ctx))
	}
	if fallo == nil {
		m.Dice("No hay ninguna carrera en marcha. Espero a que le toque abrirla a un puesto de este servidor.")
	}
	return s.poco, fallo
}

// deQuienEs da con qué puesto de aquí se lleva una carrera: el que la abrió, si es de aquí, que es el que manda en ella; si no, el primero.
func deQuienEs(m Mesa, suyos map[int]Firmante) (k Firmante, suya bool) {
	for _, i := range slices.Sorted(maps.Keys(suyos)) {
		if k == nil || strings.EqualFold(suyos[i].Cuenta(), m.Primera) {
			k, suya = suyos[i], strings.EqualFold(suyos[i].Cuenta(), m.Primera)
		}
	}
	return k, suya
}

// abrirCon abre la carrera de esta semana con un puesto de aquí, y la lleva. Si no se ha podido abrir, abierta es falso. otra dice si mientras tanto hay alguna en marcha.
func (s *solas) abrirCon(ctx context.Context, n int, k Firmante, otra bool) (abierta bool, espera time.Duration, err error) {
	m, propia := s.Mesa, filepath.Join(CarpetaMesas(s.Mesa.Datos), carpetaPropia)
	if m.Serie, err = s.Serie(ctx); err != nil {
		return false, s.poco, err
	}
	if s.Sigue != nil {
		if c, h, n, ok := s.Sigue(ctx); ok {
			m.Serie.Sigue = &Paso{Carrera: c, Huella: h, Paso: n}
		}
	}
	// Lo que se ha aprendido en la que acaba de terminar no se tira: si aquí falta algo para seguir desde ella, se deja pasar el turno, que otro puesto lo tendrá.
	if f, _ := m.loDe(ctx, m.Serie.Sigue); s.ultima != "" && time.Since(s.acabo) < tipos.NumPuestos*s.Turno && (f == "" || m.Serie.Sigue.Carrera != s.ultima) {
		m.Dice("Le toca abrir la siguiente carrera a un puesto de este servidor, pero todavía no puede seguir desde donde acabó la anterior: espero.")
		return false, s.poco, nil
	}
	m.Firmante, m.Serie.Exige = k, true
	if otra {
		m.Dice(fmt.Sprintf("Esta semana el puesto %d va antes que el que ha abierto la carrera que hay: abro la suya.", n+1))
	} else {
		m.Dice(fmt.Sprintf("No hay ninguna carrera en marcha y le toca abrirla al puesto %d.", n+1))
	}
	m.archivar()
	delete(s.malas, propia)
	err = m.abrir(ctx, s.python, s.codigo, propia)
	if errors.Is(err, errSinLista) && s.ultima != "" && time.Since(s.acabo) < tipos.NumPuestos*s.Turno { // lo mismo: otro puesto lo sabrá
		m.Dice(mayuscula(err.Error()) + ". Espero a que la abra otro puesto.")
		return false, s.poco, nil
	}
	if err != nil && ctx.Err() == nil && m.Serie.Sigue != nil { // mejor desde lo que usa la red que ninguna
		m.Registro.Printf("no se puede seguir desde la carrera anterior: %v", err)
		m.Serie.Sigue = nil
		err = m.abrir(ctx, s.python, s.codigo, propia)
	}
	if err != nil {
		return false, s.Turno, err
	}
	if x, err := leerCarpeta(propia); err == nil {
		s.recoger(x.Carrera, false)
	}
	s.nadie = time.Time{}
	return true, s.poco, m.llevar(ctx, s.python, s.codigo, propia, []string{"servir"}, s.bastaDe(ctx))
}

// discoQueHaceFalta es el que tiene que quedar libre: menos si ya hay aquí una carrera empezada. Si no, un servidor que se reinicia a mitad de semana con el disco algo justo la dejaría parada hasta la semana
// siguiente, cuando sin reiniciarse la habría acabado.
func (s *solas) discoQueHaceFalta(propia string) int64 {
	for _, d := range append(Carreras(s.Mesa.Datos), propia) {
		if x, err := leerCarpeta(d); err == nil && x.Paso > 0 && s.sirve(x, d) && (d == propia || entera(d)) {
			return discoParaSeguir
		}
	}
	return discoParaEmpezar
}

// sirve dice si se puede seguir con lo que hay guardado de una carrera.
func (s *solas) sirve(x Mesa, carpeta string) bool {
	return !x.Fin && s.vive(x) && s.malas[carpeta] < 3 && !s.perdidas[x.Carrera] && s.Mesa.Buscador.Paga(x) == ""
}

// laMia dice si hay que seguir con la carrera que se abrió aquí y se quedó a medias. Pasada la mitad de la semana, y si lleva un rato parada, solo si no hay otra en marcha: sería como abrirla ahora. Y peor, porque lo que dura se cuenta desde que
// se abrió: con un paso más se pagaría ella, y a los de la otra se les quitaría lo de toda la semana.
func (s *solas) laMia(ctx context.Context, x Mesa, carpeta string) bool {
	ahora, ultimo := time.Now(), time.UnixMilli(x.Desde)
	if i, err := os.Stat(filepath.Join(carpeta, premios.FApuntes)); err == nil {
		ultimo = i.ModTime()
	}
	if ahora.Unix() < s.Semana.mitad(s.Semana.De(x.Desde/1000)) || ahora.Sub(ultimo) < s.Semana.Rato() {
		return true
	}
	l, _, err := s.Mesa.Buscador.buscar(ctx)
	return err != nil || l[0].Carrera == x.Carrera
}

func (s *solas) vive(x Mesa) bool { return s.Semana.Vive(x.Desde/1000, time.Now().Unix()) }

// buenRato es lo que tiene que ir bien una mesa para que sus fallos de antes no cuenten. Una carrera dura una semana: tres fallos sueltos en días distintos no quieren decir que no se pueda seguir con ella.
const buenRato = 10 * time.Minute

func (s *solas) apuntar(carpeta string, empezo time.Time, err error) error {
	if time.Since(empezo) >= buenRato {
		delete(s.malas, carpeta)
	}
	if s.malas[carpeta]++; err == nil {
		delete(s.malas, carpeta)
	}
	return err
}

// bastaDe dice cuándo hay que dejar una carrera: cuando acaba, cuando acaba su semana, si hay otra mejor (Buscador.Mejor) o si a un puesto de aquí le toca abrir la suya, que va antes. Lo de que haya otra mejor pasa si dos puestos
// abren una cada uno porque todavía no se veían: así acaban todos en la misma, sin hablar entre ellos.
func (s *solas) bastaDe(ctx context.Context) func(Mesa, time.Duration) string {
	mirado, copiada := time.Now(), s.Copiar == nil
	empezo, asentada := mirado, false
	return func(m Mesa, acabada time.Duration) string {
		if !asentada && time.Since(empezo) >= time.Duration(s.Semana.Dura/7)*time.Second { // ya no hace falta la que se dejó por esta
			asentada = true
			s.recoger(m.Carrera, true)
		}
		switch {
		case acabada >= 0:
			s.ultima, s.acabo = m.Carrera, time.Now().Add(-acabada)
			if !copiada {
				err := s.Copiar(ctx, m.Carrera)
				if copiada = err == nil; !copiada {
					s.Mesa.Registro.Printf("los puestos de aquí todavía no tienen el final de la carrera: %v", err)
				}
			}
			// Se espera a que lo tengan los puestos, que con eso pagan, y a que a las demás mesas y a los equipos les dé tiempo a copiar el final.
			if (copiada || acabada > 20*time.Minute) && (acabada >= max(2*s.poco, min(time.Minute, s.Semana.margen())) || !s.vive(m)) {
				return "Dejo la carrera que ha acabado y busco la siguiente."
			}
		case m.Perdida:
			s.perdidas[m.Carrera] = true
			return "La mesa que llevaba esta carrera se ha ido en los primeros pasos y nadie puede seguirla: la dejo, y se abrirá otra."
		case !s.vive(m):
			return "Se ha acabado la semana de esta carrera: la dejo y paso a la siguiente."
		case acabada < 0 && time.Since(mirado) >= s.poco:
			mirado = time.Now()
			l, _, err := s.Mesa.Buscador.buscar(ctx, m)
			if err != nil {
				break
			}
			if l[0].Carrera != m.Carrera {
				return "Hay otra carrera en la que conviene estar: paso a ella."
			}
			suyos := s.Puestos()
			if _, suya := deQuienEs(m, suyos); suya || mirado.Before(s.encima) { // ya es de un puesto de aquí, o no se ha podido abrir otra
				break
			}
			if n, err := s.toca(ctx, mirado, suyos, l[0]); err == nil && n >= 0 { // con lo que contestan las demás: mientras no haya ningún paso, la copia de aquí no sabe quién la abrió
				return fmt.Sprintf("Esta semana el puesto %d va antes que el que abrió esta carrera: la dejo para abrir la suya.", n+1)
			}
		}
		return ""
	}
}

// recoger deja sitio antes de empezar otra carrera: de las que acabaron solo queda lo que hace falta para comprobarlas y para seguir desde ellas.
// menos es la que se lleva o se va a llevar, que no se toca. De las que se dejaron a medias hace poco queda también lo último que aprendieron: si la que vale esa semana es una de ellas, sin eso no se puede examinar. Y la
// última que se dejó se guarda entera hasta que la nueva lleva un DIA (asentada): si la nueva se pierde en las primeras horas, se vuelve a la otra (vuelta).
func (s *solas) recoger(menos string, asentada bool) {
	c := s.Mesa
	if x, err := leerCarpeta(filepath.Join(CarpetaMesas(c.Datos), carpetaPropia)); err == nil && x.Carrera != menos {
		c.archivar()
	}
	type una struct {
		carpeta string
		n       int64
	}
	var l, medias []una
	guarda := !asentada
	for _, d := range Carreras(c.Datos) { // la más reciente, la primera
		x, err := leerCarpeta(d)
		switch {
		case err != nil:
		case x.Carrera == menos:
			if !x.Fin && x.Paso > 0 && !entera(d) { // se vuelve a ella: se copia otra vez de las demás
				_ = os.RemoveAll(d)
			}
		case x.Fin:
			aligerar(d)
			l = append(l, una{d, x.Desde})
		case x.Paso == 0 || s.Semana.De(x.Desde/1000) < s.Semana.De(time.Now().Unix())-1: // no sirve para nada, o su semana ya está examinada
			_ = os.RemoveAll(d)
		case guarda && s.vive(x) && entera(d):
			guarda = false
		default:
			aligerar(d)
			medias = append(medias, una{d, int64(x.Paso)})
		}
	}
	quedan := func(l []una, cuantas int) {
		slices.SortFunc(l, func(a, b una) int { return cmp.Compare(b.n, a.n) })
		for _, x := range l[min(len(l), cuantas):] {
			_ = os.RemoveAll(x.carpeta)
		}
	}
	quedan(l, carrerasQueQuedan)
	quedan(medias, mediasQueQuedan)
}

// entera dice si en una carpeta está todo lo que hace falta para seguir con una carrera: lo primero que quita aligerar es lo que mandaron los equipos.
func entera(carpeta string) bool { return existeFichero(filepath.Join(carpeta, "aportes")) }

// aligerar quita de una carrera que ya no se lleva aquí lo que ocupa. Quedan sus registros, con los que se comprueba, y lo último que aprendió, desde donde se sigue.
func aligerar(carpeta string) {
	suelto := copiarLoUltimo(carpeta)
	sobran, _ := filepath.Glob(filepath.Join(carpeta, "estado-*.npy"))
	sobran = slices.DeleteFunc(sobran, func(f string) bool { return filepath.Base(f) == suelto })
	if copias := copiasDe(carpeta); len(copias) > 0 {
		sobran = append(sobran, copias[:len(copias)-1]...)
	}
	for _, x := range []string{"aportes", ".viejos", ".marcas", ".vueltas"} {
		sobran = append(sobran, filepath.Join(carpeta, x))
	}
	for _, x := range sobran {
		_ = os.RemoveAll(x)
	}
}

// copiarLoUltimo deja, de una carrera que no ha acabado, la copia de lo que llevaba aprendido en su último paso. Su mesa solo hace una cada tantos pasos y al acabar, y de la que se examina hace falta la del último: así la tiene donde la buscan los
// puestos, y donde la dan las mesas. Si no se puede, devuelve el fichero de su estado en el que está, que no hay que borrar.
func copiarLoUltimo(carpeta string) (suelto string) {
	var e struct {
		Paso            int
		Fin             bool
		Archivo, Huella string
	}
	b, err := os.ReadFile(filepath.Join(carpeta, "estado.json"))
	if err != nil || json.Unmarshal(b, &e) != nil || e.Fin || e.Paso == 0 {
		return ""
	}
	copia := filepath.Join(carpeta, filepath.FromSlash(copiaDe(e.Paso)))
	if huellaDe(copia) == e.Huella {
		return ""
	}
	var conf struct {
		Formas map[string][2]int `json:"formas"`
	}
	suelto, ocupa := e.Archivo+"-pub.npy", 0
	if b, err = os.ReadFile(filepath.Join(carpeta, "mesa.json")); err == nil {
		err = json.Unmarshal(b, &conf)
	}
	for _, f := range conf.Formas {
		ocupa += 4 * f[0] * f[1]
	}
	if err == nil {
		b, err = os.ReadFile(filepath.Join(carpeta, filepath.Base(suelto))) // una cabecera corta y, detrás, los números
	}
	if err != nil || ocupa <= 0 || len(b) < ocupa {
		return suelto
	}
	if b, err = aprendido.DePlano(conf.Formas, b[len(b)-ocupa:]); err == nil {
		err = errors.Join(os.MkdirAll(filepath.Dir(copia), 0o700), os.WriteFile(copia+".nuevo", b, 0o600))
	}
	if err != nil || huellaDe(copia+".nuevo") != e.Huella || os.Rename(copia+".nuevo", copia) != nil {
		_ = os.RemoveAll(filepath.Dir(filepath.Dir(copia)))
		return suelto
	}
	return ""
}

// aligerarLasDemas es lo que hace al empezar una carrera quien lleva una mesa por su cuenta: las que dejó a medias no se tocan, que son suyas.
func (c ConfigMesa) aligerarLasDemas(menos string) {
	for _, d := range Carreras(c.Datos) {
		if x, err := leerCarpeta(d); err == nil && x.Fin && x.Carrera != menos {
			aligerar(d)
		}
	}
}

// archivar la carrera que abrió este ordenador, para poder abrir otra.
func (c ConfigMesa) archivar() {
	propia := filepath.Join(CarpetaMesas(c.Datos), carpetaPropia)
	if x, err := leerCarpeta(propia); err == nil {
		_ = os.Rename(propia, filepath.Join(CarpetaMesas(c.Datos), x.Carrera[:16]))
	}
}

// carrerasQueQuedan de las acabadas: cinco semanas, más de lo que tarda la red en pagar una y en examinar lo que se aprendió.
const carrerasQueQuedan = 5

// mediasQueQuedan de las que se dejaron a medias esta semana o la anterior: las que más pasos llevaban. Lo normal es que no haya ninguna, y con tope, quien abra muchas no llena el disco.
const mediasQueQuedan = 3

// copiasDe una carrera: lo que había aprendido en algunos de sus pasos, por orden.
func copiasDe(carpeta string) []string {
	l, _ := filepath.Glob(filepath.Join(carpeta, "copias", "paso-*"))
	slices.SortFunc(l, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) })
	return l
}

// UltimaAcabada da de dónde puede partir la carrera siguiente con lo que guarda este ordenador: de donde acabó la última de las que se pagan. Quien la llevó
// ya rehízo y comprobó cada paso. nil si no hay ninguna.
func UltimaAcabada(datos string, paga func(Mesa) string) (p *Paso) {
	var desde int64
	for _, d := range Carreras(datos) {
		x, err := leerCarpeta(d)
		if err != nil || !x.Fin || x.Paso == 0 || x.Desde <= desde || paga(x) != "" || !existeFichero(filepath.Join(d, filepath.FromSlash(copiaDe(x.Paso)))) {
			continue
		}
		var e struct {
			Huella string `json:"huella"`
		}
		if b, err := os.ReadFile(filepath.Join(d, "estado.json")); err == nil && json.Unmarshal(b, &e) == nil && reCarrera.MatchString(e.Huella) {
			desde, p = x.Desde, &Paso{Carrera: x.Carrera, Huella: e.Huella, Paso: x.Paso}
		}
	}
	return p
}

// Final es en lo que acabó una carrera: lo aprendido, tal como lo pide la siguiente.
type Final struct {
	Carrera string
	Paso    int
	Sha256  string
	Ruta    string // de un adapter_model.safetensors
}

// Finales de las carreras acabadas que se guardan en este ordenador, la más nueva la primera.
func Finales(ctx context.Context, datos string) (r []Final) {
	for _, d := range Carreras(datos) {
		x, err := leerCarpeta(d)
		if err != nil || !x.Fin {
			continue
		}
		f := Final{Carrera: x.Carrera, Paso: x.Paso, Ruta: filepath.Join(d, filepath.FromSlash(copiaDe(x.Paso)))}
		if f.Sha256, err = descarga.Sha256(ctx, f.Ruta); err == nil {
			r = append(r, f)
		}
	}
	return r
}
