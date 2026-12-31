package ensenar

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	Azar    azar.Fuente
	Semana  Semana
	Turno   time.Duration // lo que tiene cada puesto para abrirla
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
	return ordenDeTurnos(v.Azar)[ahora.Unix()%vuelta/t], nil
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
	if por := c.Mesa.memoria(); por != "" { // no va a cambiar mientras esté encendido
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
	s := &solas{ConfigSolas: c, malas: map[string]int{}, poco: max(time.Second, min(cadaBusqueda, c.Turno/4))}
	for ctx.Err() == nil {
		espera, err := s.vuelta(ctx)
		if err != nil && ctx.Err() == nil {
			c.Mesa.Registro.Printf("fallo de la mesa: %v", err)
			c.Mesa.Dice(mayuscula(err.Error()) + ". Lo vuelvo a intentar.")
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
	nadie          time.Time      // desde cuándo no se conoce ninguna carrera
	malas          map[string]int // veces seguidas que no se ha podido seguir con lo que hay en una carpeta
}

// vuelta mira qué hay que hacer ahora y lo hace: seguir con la mía, seguir la de otro, abrir una si me toca o esperar.
func (s *solas) vuelta(ctx context.Context) (espera time.Duration, err error) {
	m, suyos := s.Mesa, s.Puestos()
	if len(suyos) == 0 {
		s.nadie = time.Time{}
		return s.poco, nil
	}
	if por := m.disco(discoParaEmpezar); por != "" {
		return s.Turno, errors.New(por)
	}
	if s.python == "" {
		if s.python, s.codigo, err = m.preparar(ctx); err != nil {
			return s.Turno, err
		}
	}
	propia := filepath.Join(CarpetaMesas(m.Datos), carpetaPropia)
	// La mía, si el servidor se ha apagado a mitad.
	if x, err := leerCarpeta(propia); err == nil && s.sirve(x, propia) {
		for _, k := range suyos {
			if strings.EqualFold(k.Cuenta(), x.Primera) {
				m.Firmante, s.nadie = k, time.Time{}
				m.Dice(fmt.Sprintf("Sigo con la carrera que abrí: %.12s, paso %d.", x.Carrera, x.Paso))
				return s.poco, s.apuntar(propia, m.llevar(ctx, s.python, s.codigo, propia, []string{"servir"}, s.basta))
			}
		}
	}
	m.Firmante = suyos[slices.Min(slices.Collect(maps.Keys(suyos)))]
	// La de otro.
	l, _, err := m.Buscador.Buscar(ctx)
	if err == nil && !s.deAhora(l[0]) {
		err = ErrNinguna
	}
	if err == nil {
		s.nadie = time.Time{}
		m.recoger(l[0].Carrera)
		return s.poco, m.seguir(ctx, s.python, s.codigo, l, s.basta)
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if !errors.Is(err, ErrNinguna) {
		m.Registro.Printf("al buscar una carrera: %v", err)
	}
	// Una de la que solo quede la copia de aquí: sus equipos volverán en cuanto la vean anunciada.
	for _, d := range Carreras(m.Datos) {
		if x, err := leerCarpeta(d); err == nil && d != propia && s.sirve(x, d) {
			s.nadie = time.Time{}
			return s.poco, s.apuntar(d, m.seguir(ctx, s.python, s.codigo, []Mesa{x}, s.basta))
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
	m.Firmante, m.Serie.Exige = k, true
	m.Dice(fmt.Sprintf("No hay ninguna carrera en marcha y le toca abrirla al puesto %d.", n+1))
	m.recoger("")
	delete(s.malas, propia)
	if err := m.abrir(ctx, s.python, s.codigo, propia); err != nil {
		return s.Turno, err
	}
	s.nadie = time.Time{}
	return s.poco, m.llevar(ctx, s.python, s.codigo, propia, []string{"servir"}, s.basta)
}

// sirve dice si se puede seguir con lo que hay guardado de una carrera.
func (s *solas) sirve(x Mesa, carpeta string) bool {
	return !x.Fin && s.deAhora(x) && s.malas[carpeta] < 3 && s.Mesa.Buscador.Paga(x) == ""
}

func (s *solas) apuntar(carpeta string, err error) error {
	if s.malas[carpeta]++; err == nil {
		delete(s.malas, carpeta)
	}
	return err
}

// deAhora dice si una carrera es de esta semana. Una de otra, aunque siga abierta, ya no cuenta: de cada semana se paga una sola.
func (s *solas) deAhora(m Mesa) bool {
	return s.Semana.De(m.Desde/1000) >= s.Semana.De(time.Now().Unix())
}

func (s *solas) basta(m Mesa, acabada time.Duration) string {
	switch {
	case acabada >= 2*s.poco: // a las demás mesas y a los equipos les ha dado tiempo a copiar el final
		return "Dejo la carrera que ha acabado y busco la siguiente."
	case !s.deAhora(m):
		return "Ha empezado otra semana de la red: dejo esta carrera y paso a la siguiente."
	}
	return ""
}

// recoger deja sitio antes de empezar otra carrera: de las que acabaron solo queda lo que hace falta para comprobarlas y para seguir desde ellas.
// menos es la que se va a seguir, que no se toca.
func (c ConfigMesa) recoger(menos string) {
	propia := filepath.Join(CarpetaMesas(c.Datos), carpetaPropia)
	if x, err := leerCarpeta(propia); err == nil {
		_ = os.Rename(propia, filepath.Join(CarpetaMesas(c.Datos), x.Carrera[:16]))
	}
	type una struct {
		carpeta string
		desde   int64
	}
	var l []una
	for _, d := range Carreras(c.Datos) {
		x, err := leerCarpeta(d)
		if err != nil || x.Carrera == menos {
			continue
		}
		if !x.Fin { // se dejó a medias, y ya nadie la sigue
			_ = os.RemoveAll(d)
			continue
		}
		l = append(l, una{d, x.Desde})
		_ = os.RemoveAll(filepath.Join(d, "aportes")) // lo que ocupa
		sobran, _ := filepath.Glob(filepath.Join(d, "estado-*.npy"))
		if copias := copiasDe(d); len(copias) > 0 {
			sobran = append(sobran, copias[:len(copias)-1]...) // la última es en lo que acabó
		}
		for _, x := range sobran {
			_ = os.RemoveAll(x)
		}
	}
	slices.SortFunc(l, func(a, b una) int { return cmp.Compare(b.desde, a.desde) })
	for i, x := range l {
		if i >= carrerasQueQuedan {
			_ = os.RemoveAll(x.carpeta)
		}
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
		f := Final{Carrera: x.Carrera, Paso: x.Paso, Ruta: filepath.Join(d, "copias", fmt.Sprintf("paso-%05d", x.Paso), "anadido", "adapter_model.safetensors")}
		if f.Sha256, err = descarga.Sha256(ctx, f.Ruta); err == nil {
			r = append(r, f)
		}
	}
	return r
}
