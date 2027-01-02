package carreras

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/premios"
)

// maxAtras es cuántos apuntes de la de aquí puede dejar atrás otra rama. Las de verdad se separan cuando la red se parte un rato; una que se separa mucho antes la ha
// escrito alguien después, a solas, y no sustituye nunca a la que ya se tenía. Solo cuentan los apuntes que se conocieron a su hora: a un puesto que acaba de empezar, o que vuelve, no lo ata la primera cadena que le enseñen. Eso lo sabe
// este programa y no el de la carrera (premios.ramas): se mira aquí, y a él se le dice que no lo mire (--sin-tope).
// Quien abre una carrera puede usarlo para partir a los puestos en dos: lo que se paga, pasado el plazo, no depende de la que siga cada uno (otras.go).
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

// rota dice si el programa de la carrera ya ha mirado la de aquí más allá de n apuntes y no cumple las reglas. Entonces no ata a nadie, lleve los que lleve: al copiarla solo se miran las firmas y los enlaces, y cualquiera que ponga una mesa puede añadir
// pasos suyos a una carrera en marcha. Con k.mu tomado.
func (k *carrera) rota(n int) bool {
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	for c := range k.malas {
		if ultimo, _, _ := strings.Cut(c, "-"); slices.ContainsFunc(k.reg.Cadena[min(n, len(k.reg.Cadena)):], func(e *premios.Apunte) bool { return e.ID == ultimo }) {
			return true
		}
	}
	return false
}

// errOtraRama: quien la enseña sigue otra rama de la misma carrera, y la buena es la de aquí.
var errOtraRama = errors.New("esa cadena se separa de la de aquí, que es la buena")

// Mejor dice si de dos ramas de una carrera la buena es la otra. Son tres ficheros: los ajustes y las dos cadenas enteras.
type Mejor func(ctx context.Context, ajustes, una, otra string) (bool, error)

// MejorConPython lo decide con el programa de la carrera (mejora/premios/ramas.py): con las mismas dos ramas sale lo mismo en todos los puestos.
func MejorConPython(preparar func(context.Context) (Entorno, error)) Mejor {
	return func(ctx context.Context, ajustes, una, otra string) (bool, error) {
		dice, err := ramas(ctx, preparar, ajustes, una, otra)
		if err != nil {
			return false, err
		}
		return dice.Mejor == "otra", nil
	}
}

// deRamas es lo que contesta premios.ramas de dos cadenas: cuál es la buena, y si cada una cumple las reglas.
type deRamas struct {
	Mejor string `json:"mejor"`
	Valen []bool `json:"valen"`
}

func ramas(ctx context.Context, preparar func(context.Context) (Entorno, error), ajustes, una, otra string) (dice deRamas, err error) {
	e, err := preparar(ctx)
	if err != nil {
		return dice, err
	}
	fila := cortos
	if ctx.Value(sinPrisas{}) != nil {
		fila = sinPrisa
	}
	if err := e.correrConAzar(ctx, fila, &dice, "NO CUADRA: ", ErrNoCuadra, "-m", "premios.ramas", ajustes, una, otra, "--sin-tope"); err != nil {
		return dice, err
	}
	if dice.Mejor != "una" && dice.Mejor != "otra" || len(dice.Valen) != 2 {
		return dice, errors.New("no entiendo cuál de las dos ramas es la buena")
	}
	return dice, nil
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

// ids son los identificadores de la cadena de otro desde un apunte.
func (f fuente) ids(ctx context.Context, id string, desde int) ([]string, error) {
	b, err := f.pedir(ctx, "/apuntes?desde="+strconv.Itoa(desde)+"&solo=ids&c="+id+f.cual.consulta(), maxRespuesta)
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

// manda mira si de dos cadenas que se separan en n la buena ya está dicha: se pagó con ella, o es la que se examinó según la nota aprobada de su semana. ids son los apuntes de la otra. Da por cuál pasa, y de quién es.
func (g *Guarda) manda(ctx context.Context, mia *premios.Registros, ids []string, n int) (apunte string, esSuya, esMia bool) {
	for _, f := range []func(context.Context, string) string{g.fijada, g.c.Pagado, g.c.Examinado} {
		if f == nil {
			continue
		}
		if x := f(ctx, mia.Conf.ID); x != "" && slices.Contains(ids[n:], x) {
			return x, true, false
		} else if x != "" && slices.ContainsFunc(mia.Cadena[n:], func(e *premios.Apunte) bool { return e.ID == x }) {
			return x, false, true
		}
	}
	return "", false, false
}

// Fija dice que de una carrera interesa la cadena que pasa por ese apunte: lo sabe quien comprueba unas cuentas ya publicadas.
func (g *Guarda) Fija(id, apunte string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fijan == nil {
		g.fijan = map[string]string{}
	}
	g.fijan[id] = apunte
}

func (g *Guarda) fijada(_ context.Context, id string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.fijan[id]
}

// rama: la cadena de otro no sigue a la de aquí. Puede ir por detrás, y no hay nada que hacer, o haberse separado antes: entonces se baja la suya desde ahí
// y se queda la buena. Con k.mu tomado; mientras el programa de la carrera dice cuál es, se suelta: puede tardar, y los demás siguen.
func (g *Guarda) rama(ctx context.Context, f fuente, k *carrera) error {
	ids, err := f.ids(ctx, k.conf.ID, 0)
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
	// Si con una de las dos ya se ha pagado, o es la que dice la nota aprobada, esa es la buena, pese lo que pese la otra. Puede no ser la de aquí: si este puesto estaba apagado, la eligieron los demás sin él.
	manda, esSuya, esMia := "", false, false
	if n < len(mia.Cadena) {
		manda, esSuya, esMia = g.manda(ctx, mia, ids, n)
	}
	sigue, rota := n < len(mia.Cadena) && g.seguida(mia, n), k.rota(n)
	if !esSuya && (esMia || sigue && !rota) {
		return errOtraRama
	}
	clave := func(ultimo string) string { return "rama " + ultimo + " " + mia.Ultimo() }
	if !esSuya && (g.c.Mejor == nil || g.peor(k, clave(ids[len(ids)-1])) || k.vistos(n, g.c.Dia/8) > maxAtras && !rota) {
		return errOtraRama
	}
	d, err := os.MkdirTemp(k.dir, "corte-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(d)
	pasa := false // por el apunte que manda
	x, err := g.bajar(ctx, f, k, &k.mu, mia, n, filepath.Join(d, "otra.jsonl"), func(e *premios.Apunte) bool {
		pasa = pasa || e.ID == manda
		return e.ID == ids[len(ids)-1]
	})
	switch {
	case err != nil:
		return err
	case esSuya && !pasa:
		return errors.New("dice que tiene la rama que se ha pagado, y no la da")
	case x.n <= n:
		return errOtraRama // hasta donde se guarda, son la misma
	case !esSuya:
		// Lo que se recuerda es lo que ha dado, y no lo que decía que tenía: si no, con los identificadores de la buena y otra cosa detrás haría que no se mirara más.
		mejor, err := g.pregunta(ctx, k, &k.mu, clave(x.ultimo), func(d string) error {
			return errors.Join(k.cortarDe(filepath.Join(d, "una.jsonl"), mia, len(mia.Cadena)), enlazar(x.fichero, filepath.Join(d, "otra.jsonl")))
		}, func(ctx context.Context, d string) (bool, error) {
			return g.c.Mejor(ctx, filepath.Join(k.dir, premios.FAjustes), filepath.Join(d, "una.jsonl"), filepath.Join(d, "otra.jsonl"))
		})
		if err == nil && !mejor {
			if f.va != nil { // cualquiera puede firmar ramas sin fin, y decidir cuál es la buena cuesta: a la cuarta mala, por hoy no se le mira más
				f.va.enVano += g.l.EnBalde/4 + 1
			}
			err = errOtraRama
		}
		if err != nil {
			return err
		}
	}
	if k.registros() != mia { // la ha cambiado otro mientras se miraba: en la próxima
		return errMirando
	}
	otra, err := x.leer(mia, mia.Carpeta)
	if err != nil {
		return err
	}
	g.log.Warn("dejo una rama de una carrera por otra mejor", "carrera", k.conf.ID, "se_separan_en", n, "tenia", len(mia.Cadena), "ahora", len(otra.Cadena), "es_la_pagada_o_la_examinada", esSuya, "de", f.base)
	// Quien la siguió partió de ahí, y eso lo tiene que poder mirar cualquiera. Y con la que ya se iban a hacer unas cuentas, o se está comprobando, se hacen: si no, bastaría con ir enseñando otra mejor para que no se acabara nunca.
	if sigue || k.usan.Load() > 0 || g.sujeta(mia.Cadena[n:]) {
		if err := g.dejarAlLado(k, x.antes); err != nil {
			return err
		}
	}
	// Las dos pueden llamar igual a dos ficheros distintos. El de la que se deja no vale para esta, y si se quedara parecería que no le falta ninguno.
	tenia := map[string]string{}
	for _, x := range mia.Escritos(0, math.MaxInt64) {
		tenia[x.Fichero] = x.Sha256
	}
	for _, x := range otra.Escritos(0, math.MaxInt64) {
		if s, hay := tenia[x.Fichero]; hay && s != x.Sha256 {
			os.Remove(filepath.Join(k.dir, premios.DRespuestas, x.Fichero+premios.Comprimido))
		}
	}
	k.ojo.Lock()
	defer k.ojo.Unlock()
	if err := os.Rename(x.fichero, filepath.Join(k.dir, premios.FApuntes)); err != nil {
		return err
	}
	k.reg = otra
	k.hitos = append(slices.DeleteFunc(slices.Clone(k.hitos), func(h hito) bool { return h.n > n }), hito{len(otra.Cadena), g.c.Ahora().UnixMilli()})
	if x.larga {
		k.cortada = otra.Ultimo()
	}
	return k.guardarHitos()
}

// peor dice si esa rama ya se ha mirado, y la buena es la de aquí.
func (g *Guarda) peor(k *carrera, clave string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	mejor, ya := k.dichas[clave]
	return ya && !mejor
}
