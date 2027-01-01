// Paquete guarda: conserva en un ordenador cualquiera las cuentas de todas las épocas pagadas, y las que ya están publicadas. De ellas sale quién
// repasa y lo que ha gastado cada cuenta: si los nueve puestos las pierden, basta con que una persona las tenga para que la red siga.
// De cada época se guarda solo el final del resumen (libro.Cola), que se comprueba contra la raíz de la cadena.
package guarda

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
)

// Cadena es lo que hace falta leer de los contratos.
type Cadena interface {
	ProximaEpoca(ctx context.Context) (uint32, error)
	Raiz(ctx context.Context, e uint32) ([32]byte, error)
}

// ConPendiente es una que dice además qué cuentas están publicadas y esperan a que pase el plazo para vetarlas. Con una que no lo diga, solo se guardan las pagadas.
type ConPendiente interface {
	Cadena
	Pendiente(ctx context.Context) (cadena.Pendiente, error)
}

type Guarda struct {
	Dir     string // un fichero por época; vacío = pasó sin informe
	Red     string // el contrato Liquidador, como lo escribe el resumen
	Cadena  Cadena
	HTTP    *http.Client
	Puertas func() []string

	raices map[uint32][32]byte
	dadas  map[uint32]time.Time // cuándo se entregó cada una, para no repetirlo en cada vuelta
	sanas  bool                 // ya se ha mirado si alguna se había estropeado en el disco
}

// Vuelta es lo que ha pasado en una vuelta.
type Vuelta struct {
	Guardadas int   // épocas pagadas cuyas cuentas están aquí
	Bytes     int64 // lo que ocupan en el disco
	Nuevas    int   // guardadas en esta vuelta
	Devueltas int   // entregadas a los puestos, que no las tenían
	Faltan    int   // no las enseña ninguna puerta, o las que enseñan no son las de la cadena
}

// Carpeta donde se guardan las de una red, dentro de la carpeta de datos de este ordenador.
func Carpeta(datos, liquidador string) string {
	d := strings.ToLower(strings.TrimPrefix(liquidador, "0x"))
	return filepath.Join(datos, "cuentas", d[:min(10, len(d))])
}

// Cada es el tiempo que se deja entre una vuelta y la siguiente.
func Cada(dia int64) time.Duration {
	return min(max(time.Duration(dia)*time.Second, 2*time.Second), 6*time.Hour)
}

// alEncender es lo más que se espera, de media, para la primera vuelta.
const alEncender = 10 * time.Minute

// Espera es lo que se deja pasar antes de la vuelta que toca, contando desde 0. Cada ordenador, a su hora: miles a la vez tumbarían a las puertas. La primera, al poco de encenderse: la gente apaga el suyo cada
// noche, y si hubiera que esperar las seis horas de siempre, con un DIA de verdad casi nadie llegaría a guardar nada.
func Espera(dia int64, vuelta int) time.Duration {
	cada := Cada(dia)
	if vuelta == 0 {
		cada = min(cada, alEncender)
	}
	return cada/2 + rand.N(cada)
}

func (g *Guarda) ruta(e uint32) string {
	return filepath.Join(g.Dir, strconv.FormatUint(uint64(e), 10)+".gz")
}

// Leer da las cuentas guardadas de una época; nil si aquí no están.
func (g *Guarda) Leer(e uint32) ([]byte, error) { return leer(g.ruta(e), e) }

// Sabida dice si aquí se sabe qué pasó con una época: si se pagó, están sus cuentas; y si pasó sin informe, también consta.
func (g *Guarda) Sabida(e uint32) bool {
	_, err := os.Stat(g.ruta(e))
	return err == nil
}

func leer(ruta string, e uint32) ([]byte, error) {
	b, err := os.ReadFile(ruta)
	if errors.Is(err, os.ErrNotExist) || err == nil && len(b) == 0 {
		return nil, nil
	}
	if err == nil {
		b, err = enlace.Descomprimir(bytes.NewReader(b), enlace.MaxCola)
	}
	if err != nil {
		return nil, fmt.Errorf("no puedo leer las cuentas guardadas de la época %d: %w", e, err)
	}
	return b, nil
}

func (g *Guarda) raiz(ctx context.Context, e uint32) ([32]byte, error) {
	if r, hay := g.raices[e]; hay {
		return r, nil
	}
	r, err := g.Cadena.Raiz(ctx, e)
	if err == nil {
		if g.raices == nil {
			g.raices = map[uint32][32]byte{}
		}
		g.raices[e] = r
	}
	return r, err
}

func (g *Guarda) vale(t []byte, e uint32, raiz [32]byte) bool {
	r, err := libro.LeerResumen(t)
	return err == nil && r.Epoca == e && r.Red == g.Red && r.Raiz() == raiz
}

// Dar una vuelta: guarda las cuentas que falten aquí y devuelve las que falten en los puestos.
func (g *Guarda) Dar(ctx context.Context) (v Vuelta, err error) {
	if err := os.MkdirAll(g.Dir, 0o700); err != nil {
		return v, err
	}
	c, fin := context.WithTimeout(ctx, 20*time.Second)
	proxima, err := g.Cadena.ProximaEpoca(c)
	fin()
	if err != nil {
		return v, fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	var fallos []error
	for e := range proxima {
		if ctx.Err() != nil {
			return v, ctx.Err()
		}
		if !g.sanas {
			if _, err := g.Leer(e); err != nil {
				os.Remove(g.ruta(e)) // se vuelve a pedir ahora que quizá la tenga alguien
			}
		}
		i, err := os.Stat(g.ruta(e))
		if err != nil {
			if err := g.traer(ctx, e, &v); err != nil {
				fallos = append(fallos, err)
				continue
			}
			i, err = os.Stat(g.ruta(e))
		}
		if err == nil && i.Size() > 0 {
			v.Guardadas++
			v.Bytes += i.Size()
		}
	}
	g.sanas = true
	return v, errors.Join(append(fallos, g.publicada(ctx, proxima), g.devolver(ctx, proxima, &v))...)
}

// publicada guarda las cuentas que esperan los tres DIA en los que se pueden vetar. Si los nueve puestos se perdieran entonces, después las puede finalizar cualquiera, y sin tenerlas nadie podría comprobarlas ni
// cobrar lo suyo. Van aparte: hasta que se pagan pueden cambiar.
func (g *Guarda) publicada(ctx context.Context, proxima uint32) error {
	k, si := g.Cadena.(ConPendiente)
	if !si {
		return nil
	}
	c, fin := context.WithTimeout(ctx, 20*time.Second)
	p, err := k.Pendiente(c)
	fin()
	if err != nil {
		return fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	viejas, _ := filepath.Glob(filepath.Join(g.Dir, "*"+aparte))
	for _, x := range viejas { // solo cuando ya está con las pagadas: puede que la acaben de pagar, y que no la tenga nadie más
		if _, err := os.Stat(strings.TrimSuffix(x, aparte)); err == nil {
			os.Remove(x)
		}
	}
	e, f := p.Informe.Epoca, g.ruta(p.Informe.Epoca)+aparte
	if !p.Hay || e < proxima {
		return nil
	}
	if t, err := leer(f, e); err == nil && g.vale(t, e, p.Informe.Raiz) {
		return nil
	}
	if t := g.pedir(ctx, e, p.Informe.Raiz); t != nil { // si no la enseña nadie, en la vuelta siguiente
		return poner(f, t)
	}
	return nil
}

// aparte va detrás del nombre de las que todavía no se han pagado.
const aparte = ".publicada"

func poner(ruta string, t []byte) error {
	if err := os.WriteFile(ruta+".nuevo", enlace.Comprimir(t), 0o600); err != nil {
		return err
	}
	return os.Rename(ruta+".nuevo", ruta)
}

// pedir unas cuentas a las puertas. Da igual quién las enseñe: o dan esa raíz o no son esas. nil si no las tiene ninguna.
func (g *Guarda) pedir(ctx context.Context, e uint32, raiz [32]byte) []byte {
	for _, u := range g.Puertas() {
		var x enlace.ConCola
		c, fin := context.WithTimeout(ctx, time.Minute)
		_, err := enlace.Pedir(c, g.HTTP, http.MethodGet, fmt.Sprintf("%s/v1/epocas/%d/cola", strings.TrimRight(u, "/"), e), nil, &x, enlace.MaxCola)
		fin()
		if err == nil && g.vale([]byte(x.Cola), e, raiz) {
			return []byte(x.Cola)
		}
	}
	return nil
}

// traer consigue las de una época pagada: las que ya estaban aquí desde que se publicaron, si son esas, o las que enseñe una puerta.
func (g *Guarda) traer(ctx context.Context, e uint32, v *Vuelta) error {
	c, fin := context.WithTimeout(ctx, 20*time.Second)
	raiz, err := g.raiz(c, e)
	fin()
	if err != nil {
		return fmt.Errorf("no puedo leer la cadena: %w", err)
	}
	if raiz == ([32]byte{}) { // pasó sin informe
		return os.WriteFile(g.ruta(e), nil, 0o600)
	}
	t, err := leer(g.ruta(e)+aparte, e)
	if err != nil || !g.vale(t, e, raiz) {
		t = g.pedir(ctx, e, raiz)
	}
	if t == nil {
		v.Faltan++
		return nil
	}
	v.Nuevas++
	return poner(g.ruta(e), t)
}

// devolver entrega a los puestos las cuentas que tengan menos de seis.
func (g *Guarda) devolver(ctx context.Context, proxima uint32, v *Vuelta) error {
	if g.dadas == nil {
		g.dadas = map[uint32]time.Time{}
	}
	var fallos []error
	for _, u := range g.Puertas() {
		u = strings.TrimRight(u, "/")
		var x enlace.ColasDeTodos
		c, fin := context.WithTimeout(ctx, 30*time.Second)
		_, err := enlace.Pedir(c, g.HTTP, http.MethodGet, u+"/v1/colas", nil, &x, enlace.MaxSobre)
		fin()
		if err != nil {
			continue
		}
		for e := range proxima {
			if x.Epocas[e] >= min(tipos.Quorum, x.Puestos) || time.Since(g.dadas[e]) < 10*time.Second {
				continue
			}
			t, err := g.Leer(e)
			if err != nil {
				fallos = append(fallos, err)
				continue
			}
			if t == nil {
				continue
			}
			c, fin := context.WithTimeout(ctx, time.Minute)
			_, err = enlace.Pedir(c, g.HTTP, http.MethodPost, fmt.Sprintf("%s/v1/epocas/%d/cola", u, e), enlace.ConCola{Cola: string(t)}, nil, enlace.MaxCuerpo)
			fin()
			if err != nil {
				fallos = append(fallos, fmt.Errorf("no puedo devolver a los puestos las cuentas de la época %d: %w", e, err))
				continue
			}
			g.dadas[e] = time.Now()
			v.Devueltas++
		}
		break // con una puerta basta: habla con los nueve
	}
	return errors.Join(fallos...)
}
