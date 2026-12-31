package carreras

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"colmena/interno/aprendido"
	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/examenes"
	"colmena/interno/notas"
	"colmena/interno/sobre"
	"colmena/interno/vigencias"
)

// ErrNota: la cuenta de una nota no sale.
var ErrNota = errors.New("la nota no vale")

const (
	maxPaquete = 256 << 20 // lo que ocupa el examen comprimido
	maxAbierto = 2 << 30   // y ya abierto
)

// deUnExamen son los ficheros que lleva su paquete (mejora/premios/nota.py). Nada más se abre.
var deUnExamen = []string{"examen-grande.jsonl", "examen-grande.meta.json", "tareas.json", "respuestas/base/respuestas.jsonl", "respuestas/ensenado/respuestas.jsonl"}

// Repetidor vuelve a hacer la cuenta de una nota, desde las preguntas y las respuestas publicadas.
type Repetidor struct {
	Preparar func(context.Context) (Entorno, error)
	Azar     azar.Fuente
	Traer    func(ctx context.Context, sha, donde string) ([]byte, error)
	Paso     func(ctx context.Context, carrera, apunte string) (Visto, error) // lo que dice la cadena de ese paso
	// Usaba son los sha256 de lo aprendido que llevaba el modelo de todos en una semana, y de lo que ya se ha aprobado que lleve después: con eso se compara. «» es
	// el modelo tal como lo dejó quien lo hizo.
	Usaba  func(ctx context.Context, semana uint32) ([]string, error)
	Ensayo bool // solo en pruebas: vale un examen que no es de los de verdad
	// Corregir pone nota a los exámenes de una nota de la propia red. nil = cada vez.
	Corregir func(ctx context.Context, azar [32]byte, l [][]byte) ([]examenes.Corregido, error)
	// Aspirante da el fichero de una por su nombre (interno/aspirantes). nil = se le pide a Traer.
	Aspirante func(ctx context.Context, id string) (aspirantes.Aspirante, error)
}

func (r Repetidor) aspirante(ctx context.Context, id string) (a aspirantes.Aspirante, err error) {
	if r.Aspirante != nil {
		return r.Aspirante(ctx, id)
	}
	if a, dentro := aspirantes.Dentro().De(id); dentro {
		return a, nil
	}
	b, err := r.Traer(ctx, id, "")
	if err == nil && sobre.ID(b) != id {
		err = errors.New("lo que hay ahí es otra cosa: su sha256 es otro")
	}
	if err != nil {
		return a, err
	}
	return aspirantes.Leer(b)
}

// Repetir dice si la nota sale: lo que se examinó es justo lo que había en ese paso de la carrera, y lo de antes, lo que usaba la red; las preguntas son las de esa
// ronda de azar público, que es posterior; y con las respuestas publicadas la mejora es la que dice. Lo que no puede saber nadie sin una tarjeta grande es si las respuestas son de verdad de ese modelo: cualquiera que la tenga puede repetirlas.
func (r Repetidor) Repetir(ctx context.Context, n notas.Nota) error {
	p, err := r.Paso(ctx, n.Carrera, n.Apunte)
	if err != nil {
		return fmt.Errorf("no consigo ver hasta dónde llegó esa carrera: %w", err)
	}
	usaba, err := r.Usaba(ctx, n.Semana)
	if err != nil {
		return fmt.Errorf("no consigo saber qué usaba la red esa semana: %w", err)
	}
	if n.Aspirante != "" {
		if a, err := r.aspirante(ctx, n.Aspirante); err != nil {
			return fmt.Errorf("no consigo el fichero de la aspirante: %w", err)
		} else if a.ParteDe != n.Antes {
			return fmt.Errorf("%w: lo de antes no es aquello de lo que partió la aspirante", ErrNota)
		}
	} else if !slices.Contains(usaba, n.Antes) {
		return fmt.Errorf("%w: lo de antes no es lo que usaba la red esa semana", ErrNota)
	}
	a, err := r.Traer(ctx, n.Despues, vigencias.Junto(n.Donde, n.Despues))
	if err == nil && sobre.ID(a) != n.Despues {
		err = errors.New("lo que hay ahí es otra cosa: su sha256 es otro")
	}
	if err != nil {
		return fmt.Errorf("no consigo lo que se ha examinado: %w", err)
	}
	if h, err := aprendido.Huella(a); err != nil {
		return fmt.Errorf("%w: %w", ErrNota, err)
	} else if h != p.Huella {
		return fmt.Errorf("%w: lo que se ha examinado no es lo que había aprendido esa carrera en ese paso", ErrNota)
	}
	if sale := azar.Instante(n.Ronda); sale*1000 <= p.Ms {
		return fmt.Errorf("%w: las preguntas salieron el %s, antes de acabar lo que se examina", ErrNota, time.Unix(sale, 0).UTC().Format("02-01-2006 15:04:05"))
	}
	v, err := r.Azar.Pedir(ctx, n.Ronda)
	if err != nil {
		return fmt.Errorf("no consigo el azar público de la ronda %d: %w", n.Ronda, err)
	}
	b, err := r.Traer(ctx, n.Examen, n.Donde)
	if err == nil && sobre.ID(b) != n.Examen {
		err = errors.New("lo que hay ahí es otra cosa: su sha256 es otro")
	}
	if err != nil {
		return fmt.Errorf("no consigo el examen de %s: %w", n.Donde, err)
	}
	if examenes.EsPaquete(b) {
		return r.deVarios(ctx, n, p.Huella, usaba, v.Azar, b)
	}
	if n.Aspirante != "" {
		return fmt.Errorf("%w: la de una aspirante sale siempre de los exámenes de los que enseñan", ErrNota)
	}
	d, err := os.MkdirTemp("", "nota-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(d)
	if err := abrirExamen(b, d); err != nil {
		return fmt.Errorf("%w: %w", ErrNota, err)
	}
	e, err := r.Preparar(ctx)
	if err != nil {
		return err
	}
	orden := []string{"-m", "premios.nota", "comprobar", d, "--ronda", strconv.FormatUint(n.Ronda, 10), "--azar", hex.EncodeToString(v.Azar[:])}
	if r.Ensayo {
		orden = append(orden, "--ensayo")
	}
	var dice struct {
		Mejora *int64 `json:"mejora"`
	}
	if err := e.correr(ctx, cortos, &dice, "NO SALE: ", ErrNota, orden...); err != nil {
		return err
	}
	if dice.Mejora == nil {
		return errors.New("el programa que repite la cuenta no dice cuánto mejora")
	}
	if *dice.Mejora != n.Mejora {
		return fmt.Errorf("%w: dice que mejora %d milésimas, y al repetir la cuenta salen %d", ErrNota, n.Mejora, *dice.Mejora)
	}
	return nil
}

// deVarios repite la cuenta de una nota que ha puesto la propia red, con los exámenes de varios ordenadores (interno/examenes): cada uno firmado, todos de lo mismo, y la mejora, la del medio.
func (r Repetidor) deVarios(ctx context.Context, n notas.Nota, huella string, usaba []string, azar [32]byte, b []byte) error {
	p, err := examenes.LeerPaquete(b)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNota, err)
	}
	if e := p.Encargo; e.Red != n.Red || e.Semana != n.Semana || e.Carrera != n.Carrera || e.Apunte != n.Apunte || e.Huella != huella || e.Antes != n.Antes || e.Despues != n.Despues || e.Ronda != n.Ronda || e.Aspirante != n.Aspirante || e.Respaldo != n.Respaldo {
		return fmt.Errorf("%w: los exámenes no son de lo que dice la nota", ErrNota)
	} else if e.Aspirante != "" && !slices.Contains(usaba, e.Usa) {
		return fmt.Errorf("%w: a la aspirante no se la compara con lo que usaba la red esa semana", ErrNota)
	}
	corregir := r.Corregir
	if corregir == nil {
		corregir = func(ctx context.Context, azar [32]byte, l [][]byte) ([]examenes.Corregido, error) {
			e, err := r.Preparar(ctx)
			if err != nil {
				return nil, err
			}
			return Corregir(ctx, e, azar, l, r.Ensayo, func(ctx context.Context, id string) ([]byte, error) {
				a, err := r.aspirante(ctx, id)
				return a.Fichero(), err
			})
		}
	}
	var l [][]byte
	for _, f := range p.Firmas {
		l = append(l, p.Examenes[f.Cuenta])
	}
	cs, err := corregir(ctx, azar, l)
	if err != nil {
		return err
	}
	for i, c := range cs {
		if c.NoVale != "" {
			return fmt.Errorf("%w: el examen de %s %s", ErrNota, p.Firmas[i].Cuenta, c.NoVale)
		}
	}
	m, hay := examenes.Sale(cs)
	switch {
	case !hay || m.Mejora != n.Mejora:
		return fmt.Errorf("%w: dice que mejora %d milésimas, y de esos exámenes salen %d", ErrNota, n.Mejora, m.Mejora)
	case m.Supera != n.Supera:
		return fmt.Errorf("%w: dice que supera a la IA de la red en %d milésimas, y de esos exámenes salen %d", ErrNota, n.Supera, m.Supera)
	case m.Empeora != n.Empeora:
		return fmt.Errorf("%w: no dice bien si empeora en lo que nadie practica", ErrNota)
	}
	return nil
}

// maxCorregir es de sobra: tres exámenes de 1.500 preguntas son unos segundos. Detrás esperan las demás notas.
const maxCorregir = 15 * time.Minute

// Corregir pone nota a unos exámenes de lo mismo con el corrector de la red, desde los textos. Las preguntas se fabrican otra vez con el azar público. aspirante da el fichero de una por su nombre: lo que
// practican la que se examina y la IA de la red dice qué se pregunta. nil si no las hay.
func Corregir(ctx context.Context, e Entorno, azar [32]byte, l [][]byte, ensayo bool, aspirante func(ctx context.Context, id string) ([]byte, error)) ([]examenes.Corregido, error) {
	ctx, fin := context.WithTimeout(ctx, maxCorregir)
	defer fin()
	d, err := os.MkdirTemp("", "examenes-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(d)
	orden := []string{"-m", "premios.nota", "corregir", "--azar", hex.EncodeToString(azar[:])}
	if ensayo {
		orden = append(orden, "--ensayo")
	}
	if len(l) > 0 && aspirante != nil {
		de, _ := examenes.LeerCabeza(l[0])
		for _, x := range [][2]string{{"--ia", de.Ia}, {"--aspirante", de.Aspirante}} {
			if x[1] == "" {
				continue
			}
			b, err := aspirante(ctx, x[1])
			if err != nil {
				return nil, fmt.Errorf("no consigo el fichero de la aspirante %.12s…: %w", x[1], err)
			}
			f := filepath.Join(d, x[0][2:]+".json")
			if err := os.WriteFile(f, b, 0o600); err != nil {
				return nil, err
			}
			orden = append(orden, x[0], f)
		}
	}
	for i, b := range l {
		f := filepath.Join(d, strconv.Itoa(i)+".jsonl")
		if err := os.WriteFile(f, b, 0o600); err != nil {
			return nil, err
		}
		orden = append(orden, f)
	}
	var dice struct {
		Examenes []examenes.Corregido `json:"examenes"`
	}
	if err := e.correr(ctx, cortos, &dice, "NO SALE: ", ErrNota, orden...); err != nil {
		return nil, err
	}
	if len(dice.Examenes) != len(l) {
		return nil, errors.New("el programa que corrige los exámenes no dice lo que sale de todos")
	}
	return dice.Examenes, nil
}

// Memoria recuerda qué notas salen y cuáles no: los puestos de un servidor repiten la cuenta una vez entre todos. Lo que no se ha podido mirar no se recuerda.
type Memoria struct {
	mu sync.Mutex
	m  map[notas.Nota]error
}

func (m *Memoria) Repetir(ctx context.Context, r Repetidor, n notas.Nota) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err, hay := m.m[n]; hay {
		return err
	}
	err := r.Repetir(ctx, n)
	if err == nil || errors.Is(err, ErrNota) {
		if m.m == nil || len(m.m) > 100 {
			m.m = map[notas.Nota]error{}
		}
		m.m[n] = err
	}
	return err
}

// abrirExamen deja en una carpeta los ficheros de un paquete. Con topes: comprimido puede venir cualquier cosa.
func abrirExamen(b []byte, d string) error {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return errors.New("el examen no viene bien comprimido")
	}
	t, quedan, vistos := tar.NewReader(z), int64(maxAbierto), []string{}
	for {
		h, err := t.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errors.New("el examen no viene bien comprimido")
		}
		if h.Typeflag != tar.TypeReg || !slices.Contains(deUnExamen, h.Name) || slices.Contains(vistos, h.Name) {
			return fmt.Errorf("el examen trae algo que no toca: %q", h.Name)
		}
		if quedan -= h.Size; quedan < 0 {
			return errors.New("el examen ocupa demasiado")
		}
		vistos = append(vistos, h.Name)
		ruta := filepath.Join(d, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
			return err
		}
		f, err := os.Create(ruta)
		if err != nil {
			return err
		}
		if _, err = io.Copy(f, t); err != nil {
			f.Close()
			return errors.New("el examen no viene entero")
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	if len(vistos) != len(deUnExamen) {
		return errors.New("al examen le faltan ficheros")
	}
	return nil
}

// Visto es lo que se sabe de un paso de una carrera, para examinar lo que había aprendido entonces.
type Visto struct {
	Ms      int64  // cuándo se cerró
	Huella  string // de lo aprendido hasta ahí
	ParteDe string // sha256 de lo aprendido del que partió la carrera; vacío si empezó de cero
}

// PasoDe mira un apunte de una carrera en lo que se guarda aquí.
func (g *Guarda) PasoDe(id, apunte string) (Visto, bool) {
	if u, ok := g.La(id); ok {
		if r, ok := u.Registros.Hasta(apunte); ok {
			e := r.Cadena[len(r.Cadena)-1]
			return Visto{e.Ms, e.Huella, u.Conf.ParteDe}, true
		}
	}
	return Visto{}, false
}

// PasoComprobado es lo mismo, y dice además si los registros de la semana de ese paso ya se han comprobado aquí enteros: las reglas de la carrera y todas sus notas.
func (g *Guarda) PasoComprobado(id, apunte string) (v Visto, comprobado, ok bool) {
	if v, ok = g.PasoDe(id, apunte); !ok {
		return v, false, false
	}
	k := g.carrera(id)
	if k == nil {
		return v, false, false
	}
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	for _, s := range k.hechas {
		if s.Desde <= v.Ms && v.Ms < s.Hasta {
			if r, esta := k.reg.Hasta(s.Ultimo); esta && r.Cadena[len(r.Cadena)-1].Ms >= v.Ms {
				return v, true, true
			}
		}
	}
	return v, false, true
}

// PasoEn lo mira en la puerta de alguien que guarde esa carrera: baja la cadena hasta ese apunte, comprobando que cada uno siga al anterior.
func PasoEn(ctx context.Context, h *http.Client, base, id, apunte string) (Visto, error) {
	x, err := En(ctx, h, base+"/v1/carrera/"+id, id, apunte)
	return x.Visto, err
}
