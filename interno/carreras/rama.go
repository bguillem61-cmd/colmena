package carreras

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"colmena/interno/premios"
)

// maxAtras es cuántos apuntes de la de aquí puede dejar atrás otra rama. Las de verdad se separan cuando la red se parte un rato; una que se separa mucho antes la ha
// escrito alguien después, a solas, y no sustituye nunca a la que ya se tenía. El mismo tope lo aplica el programa de la carrera (premios.ramas); aquí ahorra
// bajarla y mirarla. Solo cuentan los apuntes que se conocieron a su hora: a un puesto que acaba de empezar no lo ata la primera cadena que le enseñen.
const maxAtras = 30

// vistos cuenta los apuntes de la de aquí, desde uno, que se conocieron a su hora. Con k.mu tomado.
func (k *carrera) vistos(desde int, holgura time.Duration) (n int) {
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	j := 0
	for i := desde; i < len(k.reg.Cadena); i++ {
		for j < len(k.hitos) && k.hitos[j].n <= i {
			j++
		}
		if j < len(k.hitos) && k.hitos[j].ms-k.reg.Cadena[i].Ms <= holgura.Milliseconds() {
			n++
		}
	}
	return n
}

// errOtraRama: quien la enseña sigue otra rama de la misma carrera, y la buena es la de aquí.
var errOtraRama = errors.New("esa cadena se separa de la de aquí, que es la buena")

// Mejor dice si de dos ramas de una carrera la buena es la otra. Son tres ficheros: los ajustes y las dos cadenas enteras.
type Mejor func(ctx context.Context, ajustes, una, otra string) (bool, error)

// MejorConPython lo decide con el programa de la carrera (mejora/premios/ramas.py): con las mismas dos ramas sale lo mismo en todos los puestos.
func MejorConPython(preparar func(context.Context) (Entorno, error)) Mejor {
	return func(ctx context.Context, ajustes, una, otra string) (bool, error) {
		e, err := preparar(ctx)
		if err != nil {
			return false, err
		}
		var dice struct {
			Mejor string `json:"mejor"`
		}
		if err := e.correrConAzar(ctx, cortos, &dice, "NO CUADRA: ", ErrNoCuadra, "-m", "premios.ramas", ajustes, una, otra); err != nil {
			return false, err
		}
		if dice.Mejor != "una" && dice.Mejor != "otra" {
			return false, errors.New("no entiendo cuál de las dos ramas es la buena")
		}
		return dice.Mejor == "otra", nil
	}
}

// seguida dice si otra carrera partió de uno de los pasos de esta que hay aquí desde un apunte: ya no se cambian por otra rama. Que alguien diga que la sigue no basta: tiene
// que haberla abierto un puesto. Si no, cualquiera ataría a los puestos a la rama mala.
func (g *Guarda) seguida(mia *premios.Registros, n int) bool {
	if g.c.Reservada == nil {
		return false
	}
	for _, u := range g.Todas() {
		if x := u.Registros; x.Conf.SigueA == mia.Conf.ID && len(x.Cadena) > 0 && g.c.Reservada(x) {
			desde := slices.IndexFunc(mia.Cadena, func(e *premios.Apunte) bool { return e.Paso && e.Huella == x.Conf.Huella }) // si hay varios cuenta el primero, como al pagar
			if desde >= n {
				return true
			}
		}
	}
	return false
}

func (f fuente) ids(ctx context.Context, id string) ([]string, error) {
	b, err := f.pedir(ctx, "/apuntes?desde=0&solo=ids&c="+id, maxRespuesta)
	if err != nil {
		return nil, err
	}
	var x struct {
		IDs []string `json:"ids"`
	}
	if bytes.Count(b, []byte{','}) > len(b)/60+10 || json.Unmarshal(b, &x) != nil { // cada identificador son 67 letras: con más comas no es una lista de ellos, y leerla ocuparía muchas veces más
		return nil, errNoSeEntiende
	}
	return x.IDs, nil
}

// rama: la cadena de otro no sigue a la de aquí. Puede ir por detrás, y no hay nada que hacer, o haberse separado antes: entonces se baja la suya desde ahí
// y se queda la buena. Con k.mu tomado.
func (g *Guarda) rama(ctx context.Context, f fuente, k *carrera) error {
	ids, err := f.ids(ctx, k.conf.ID)
	if err != nil {
		return err
	}
	mia := k.registros()
	n := 0
	for n < min(len(ids), len(mia.Cadena)) && ids[n] == mia.Cadena[n].ID {
		n++
	}
	if n == len(ids) {
		return nil // es la misma, y va por detrás
	}
	// Si con una de las dos ya se ha pagado, esa es la buena, pese lo que pese la otra. Puede no ser la de aquí: si este puesto estaba apagado, la eligieron los demás sin él.
	pagada := ""
	if g.c.Pagado != nil && n < len(mia.Cadena) {
		pagada = g.c.Pagado(ctx, mia.Conf.ID)
	}
	esSuya := pagada != "" && slices.Contains(ids[n:], pagada)
	if !esSuya && n < len(mia.Cadena) && (pagada != "" && slices.ContainsFunc(mia.Cadena[n:], func(e *premios.Apunte) bool { return e.ID == pagada }) || g.seguida(mia, n)) {
		return errOtraRama
	}
	cabeza := ids[len(ids)-1] + mia.Ultimo()
	if !esSuya && (g.c.Mejor == nil || k.juzgadas[cabeza] || k.vistos(n, g.c.Dia/8) > maxAtras) {
		return errOtraRama
	}
	otra := &premios.Registros{Conf: mia.Conf, Carpeta: mia.Carpeta, Cadena: slices.Clip(mia.Cadena[:n])}
	var ls [][]byte
	for ocupan := int64(0); len(otra.Cadena) < len(ids); {
		l, err := f.apuntes(ctx, k.conf.ID, len(otra.Cadena))
		if err != nil {
			return err
		}
		if len(l) == 0 {
			break
		}
		for _, e := range l {
			if err := otra.Seguir(e); err != nil {
				return fmt.Errorf("la otra rama no encaja: %w", err)
			}
			ls, ocupan = append(ls, e.Linea), ocupan+int64(len(e.Linea))
			e.Linea = nil
		}
		if err := g.cabe(ocupan, false); err != nil {
			return err
		}
	}
	if _, esta := otra.Hasta(pagada); esSuya && !esta {
		return errors.New("dice que tiene la rama que se ha pagado, y no la da")
	}
	d, err := os.MkdirTemp(k.dir, "corte-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(d)
	una, nueva := filepath.Join(d, "una.jsonl"), filepath.Join(d, "otra.jsonl")
	if err := errors.Join(k.cortar(una, len(mia.Cadena)), k.cortar(nueva, n)); err != nil {
		return err
	}
	if tope := g.topeSuelta(mia); tope < math.MaxInt64 { // lo mismo que en crecer: a todos los puestos les tiene que quedar la misma
		i, err := os.Stat(nueva)
		if err != nil {
			return err
		}
		caben, van := n, i.Size()
		for _, x := range ls {
			if van += int64(len(x)) + 1; van > tope {
				break
			}
			caben++
		}
		if caben < len(otra.Cadena) {
			otra.Cadena = otra.Cadena[:caben]
			if otra.Cadena = otra.Cadena[:k.conCopia(otra)]; len(otra.Cadena) <= n {
				return errOtraRama // hasta donde se guarda, son la misma
			}
			ls = ls[:len(otra.Cadena)-n]
		}
	}
	if err := anadirEn(nueva, n, ls); err != nil {
		return err
	}
	mejor := esSuya
	if !esSuya {
		if mejor, err = g.c.Mejor(ctx, filepath.Join(k.dir, premios.FAjustes), una, nueva); err != nil {
			return err
		}
	}
	if k.juzgadas == nil || len(k.juzgadas) > 200 {
		k.juzgadas = map[string]bool{}
	}
	if !mejor {
		k.juzgadas[cabeza] = true
		if f.va != nil { // cualquiera puede firmar ramas sin fin, y decidir cuál es la buena cuesta: a la cuarta mala, por hoy no se le mira más
			f.va.enVano += g.l.EnBalde/4 + 1
		}
		return errOtraRama
	}
	g.log.Warn("dejo una rama de una carrera por otra mejor", "carrera", k.conf.ID, "se_separan_en", n, "tenia", len(mia.Cadena), "ahora", len(otra.Cadena), "ya_se_ha_pagado", esSuya, "de", f.base)
	k.ojo.Lock()
	defer k.ojo.Unlock()
	if err := os.Rename(nueva, filepath.Join(k.dir, premios.FApuntes)); err != nil {
		return err
	}
	k.reg = otra
	k.hitos = append(slices.DeleteFunc(k.hitos, func(h hito) bool { return h.n > n }), hito{len(otra.Cadena), g.c.Ahora().UnixMilli()})
	return nil
}
