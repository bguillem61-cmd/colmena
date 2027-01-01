package ensenar

import (
	"cmp"
	"context"
	"crypto/sha256"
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

	"colmena/interno/azar"
	"colmena/interno/descarga"
	"colmena/interno/tipos"
)

// Las carreras que salen solas. Los servidores que llevan alguno de los nueve puestos procuran que siempre haya una en marcha, sin que nadie dé una
// orden: si no conocen ninguna, la abre el puesto al que le toque, y los demás la siguen para que haya copias. El turno sale del azar público, así
// que todos saben a quién le toca sin hablar entre ellos, y no salen nueve a la vez. Cada carrera acaba con su semana, porque cada semana se paga una.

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
	// Puedo se llama cada vez que cambia si este servidor puede llevar una mesa. Puede faltar.
	Puedo  func(bool)
	Azar   azar.Fuente
	Semana Semana
	Turno  time.Duration // lo que tiene cada puesto para abrirla
}

// leToca dice cuál de los nueve puestos tiene que abrir una carrera en ese momento, si no hay ninguna. Cada nueve turnos se sortea otro orden, con la
// ronda pública que sale entonces.
func (c ConfigSolas) leToca(ctx context.Context, ahora time.Time) (int, error) {
	t := max(1, int64(c.Turno/time.Second))
	vuelta := t * tipos.NumPuestos
	v, err := c.Azar.Pedir(ctx, azar.Ronda(ahora.Unix()/vuelta*vuelta))
	if err != nil {
		return 0, err
	}
	orden := c.losQuePueden(ctx, ordenDeTurnos(v.Azar))
	return orden[ahora.Unix()%vuelta/t%int64(len(orden))], nil
}

// losQuePueden quita del orden a los puestos cuyo servidor dice que no lleva mesa. Si dos servidores no lo ven igual pueden salir dos carreras a la vez: después se
// juntan todos en una (Buscador.Mejor).
func (c ConfigSolas) losQuePueden(ctx context.Context, orden []int) []int {
	if c.NoLleva == nil {
		return orden
	}
	mios, no := c.Puestos(), make([]bool, tipos.NumPuestos)
	ctx, fin := context.WithTimeout(ctx, 6*time.Second)
	defer fin()
	var w sync.WaitGroup
	for _, i := range orden {
		if _, ok := mios[i]; !ok {
			w.Go(func() { no[i] = c.NoLleva(ctx, i) })
		}
	}
	w.Wait()
	if l := slices.DeleteFunc(slices.Clone(orden), func(i int) bool { return no[i] }); len(l) > 0 {
		return l
	}
	return orden
}

func ordenDeTurnos(azar [32]byte) []int {
	l, suerte := make([]int, tipos.NumPuestos), make([][32]byte, tipos.NumPuestos)
	for i := range l {
		l[i], suerte[i] = i, sha256.Sum256(fmt.Appendf(nil, "rv1/carreras/turno\n%x\n%d", azar, i))
	}
	slices.SortFunc(l, func(a, b int) int { return slices.Compare(suerte[a][:], suerte[b][:]) })
	return l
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
	s := &solas{ConfigSolas: c, malas: map[string]int{}, perdidas: map[string]bool{}, poco: max(time.Second, min(cadaBusqueda, c.Turno/4))}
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
	nadie          time.Time // desde cuándo no se conoce ninguna carrera
	ultima         string    // la última que se ha visto acabar aquí, y cuándo
	acabo          time.Time
	malas          map[string]int  // veces seguidas que no se ha podido seguir con lo que hay en una carpeta
	perdidas       map[string]bool // las que se dejaron porque no las puede llevar nadie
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
	if mal == nil && s.sirve(x, propia) {
		aqui = append(aqui, x)
	}
	l, _, err := m.Buscador.buscar(ctx, aqui...)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	// La mía, si el servidor se ha apagado a mitad, y mientras no haya otra mejor: de cada semana se paga una sola.
	if len(aqui) > 0 && err == nil && l[0].Carrera == x.Carrera {
		for _, k := range suyos {
			if strings.EqualFold(k.Cuenta(), x.Primera) {
				m.Firmante, s.nadie = k, time.Time{}
				m.Dice(fmt.Sprintf("Sigo con la carrera que abrí: %.12s, paso %d.", x.Carrera, x.Paso))
				empezo := time.Now()
				return s.poco, s.apuntar(propia, empezo, m.llevar(ctx, s.python, s.codigo, propia, []string{"servir"}, s.bastaDe(ctx)))
			}
		}
	}
	m.Firmante = suyos[slices.Min(slices.Collect(maps.Keys(suyos)))]
	if err == nil { // la de otro
		s.nadie = time.Time{}
		m.recoger(l[0].Carrera)
		return s.poco, m.seguir(ctx, s.python, s.codigo, l, s.bastaDe(ctx))
	}
	if !errors.Is(err, ErrNinguna) {
		m.Registro.Printf("al buscar una carrera: %v", err)
	}
	// Una de la que solo quede la copia de aquí: sus equipos volverán en cuanto la vean anunciada.
	for _, d := range Carreras(m.Datos) {
		if x, err := leerCarpeta(d); err == nil && d != propia && s.sirve(x, d) {
			s.nadie = time.Time{}
			empezo := time.Now()
			return s.poco, s.apuntar(d, empezo, m.seguir(ctx, s.python, s.codigo, []Mesa{x}, s.bastaDe(ctx)))
		}
	}
	// Ninguna. Antes de abrir otra se espera un turno entero, por si es que ahora no llego a la que hay.
	ahora := time.Now()
	if s.nadie.IsZero() {
		s.nadie = ahora
	}
	if ahora.Sub(s.nadie) < s.Turno {
		return s.poco, nil
	}
	n, err := s.leToca(ctx, ahora)
	if err != nil {
		return s.poco, fmt.Errorf("no consigo el azar público que dice a quién le toca abrir la carrera: %w", err)
	}
	k, mio := suyos[n]
	if !mio {
		m.Dice("No hay ninguna carrera en marcha. Espero a que le toque abrirla a un puesto de este servidor.")
		return s.poco, nil
	}
	if m.Serie, err = s.Serie(ctx); err != nil {
		return s.poco, err
	}
	if s.Sigue != nil {
		if c, h, n, ok := s.Sigue(ctx); ok {
			m.Serie.Sigue = &Paso{Carrera: c, Huella: h, Paso: n}
		}
	}
	// Lo que se ha aprendido en la que acaba de terminar no se tira: si aquí falta algo para seguir desde ella, se deja pasar el turno, que otro puesto lo tendrá.
	if f, _ := m.loDe(ctx, m.Serie.Sigue); s.ultima != "" && time.Since(s.acabo) < tipos.NumPuestos*s.Turno && (f == "" || m.Serie.Sigue.Carrera != s.ultima) {
		m.Dice("Le toca abrir la siguiente carrera a un puesto de este servidor, pero todavía no puede seguir desde donde acabó la anterior: espero.")
		return s.poco, nil
	}
	m.Firmante, m.Serie.Exige = k, true
	m.Dice(fmt.Sprintf("No hay ninguna carrera en marcha y le toca abrirla al puesto %d.", n+1))
	m.archivar()
	delete(s.malas, propia)
	err = m.abrir(ctx, s.python, s.codigo, propia)
	if errors.Is(err, errSinLista) && s.ultima != "" && time.Since(s.acabo) < tipos.NumPuestos*s.Turno { // lo mismo: otro puesto lo sabrá
		m.Dice(mayuscula(err.Error()) + ". Espero a que la abra otro puesto.")
		return s.poco, nil
	}
	if err != nil && ctx.Err() == nil && m.Serie.Sigue != nil { // mejor desde lo que usa la red que ninguna
		m.Registro.Printf("no se puede seguir desde la carrera anterior: %v", err)
		m.Serie.Sigue = nil
		err = m.abrir(ctx, s.python, s.codigo, propia)
	}
	if err != nil {
		return s.Turno, err
	}
	m.recoger(carpetaPropia)
	s.nadie = time.Time{}
	return s.poco, m.llevar(ctx, s.python, s.codigo, propia, []string{"servir"}, s.bastaDe(ctx))
}

// discoQueHaceFalta es el que tiene que quedar libre: menos si ya hay aquí una carrera empezada. Si no, un servidor que se reinicia a mitad de semana con el disco algo justo la dejaría parada hasta la semana
// siguiente, cuando sin reiniciarse la habría acabado.
func (s *solas) discoQueHaceFalta(propia string) int64 {
	if x, err := leerCarpeta(propia); err == nil && x.Paso > 0 && s.sirve(x, propia) {
		return discoParaSeguir
	}
	return discoParaEmpezar
}

// sirve dice si se puede seguir con lo que hay guardado de una carrera.
func (s *solas) sirve(x Mesa, carpeta string) bool {
	return !x.Fin && s.vive(x) && s.malas[carpeta] < 3 && !s.perdidas[x.Carrera] && s.Mesa.Buscador.Paga(x) == ""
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

// bastaDe dice cuándo hay que dejar una carrera: cuando acaba, cuando acaba su semana o si hay otra mejor (Buscador.Mejor). Esto último pasa si dos puestos
// abren una cada uno porque todavía no se veían: así acaban todos en la misma, sin hablar entre ellos.
func (s *solas) bastaDe(ctx context.Context) func(Mesa, time.Duration) string {
	mirado, copiada := time.Now(), s.Copiar == nil
	return func(m Mesa, acabada time.Duration) string {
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
			if mirado = time.Now(); s.Mesa.Buscador.Mejor(ctx, m) != nil {
				return "Hay otra carrera en la que conviene estar: paso a ella."
			}
		}
		return ""
	}
}

// recoger deja sitio antes de empezar otra carrera: de las que acabaron solo queda lo que hace falta para comprobarlas y para seguir desde ellas.
// menos es la que se va a seguir, o la carpeta de la propia, que no se toca.
func (c ConfigMesa) recoger(menos string) {
	if menos != carpetaPropia {
		c.archivar()
	}
	type una struct {
		carpeta string
		desde   int64
	}
	var l []una
	for _, d := range Carreras(c.Datos) {
		x, err := leerCarpeta(d)
		if err != nil || x.Carrera == menos || filepath.Base(d) == menos {
			continue
		}
		if !x.Fin { // se dejó a medias, y ya nadie la sigue
			_ = os.RemoveAll(d)
			continue
		}
		l = append(l, una{d, x.Desde})
		aligerar(d)
	}
	slices.SortFunc(l, func(a, b una) int { return cmp.Compare(b.desde, a.desde) })
	for i, x := range l {
		if i >= carrerasQueQuedan {
			_ = os.RemoveAll(x.carpeta)
		}
	}
}

// aligerar quita de una carrera acabada lo que ocupa. Quedan sus registros, con los que se comprueba, y en lo que acabó, desde donde se sigue.
func aligerar(carpeta string) {
	sobran, _ := filepath.Glob(filepath.Join(carpeta, "estado-*.npy"))
	if copias := copiasDe(carpeta); len(copias) > 0 {
		sobran = append(sobran, copias[:len(copias)-1]...)
	}
	for _, x := range []string{"aportes", ".viejos", ".marcas"} {
		sobran = append(sobran, filepath.Join(carpeta, x))
	}
	for _, x := range sobran {
		_ = os.RemoveAll(x)
	}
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
