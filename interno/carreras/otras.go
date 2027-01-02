package carreras

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"colmena/interno/premios"

	"github.com/ethereum/go-ethereum/common"
)

// Las otras cadenas de una misma carrera.
//
// Quien la abre puede escribir dos distintas, firmadas las dos, y enseñar una a unos puestos y otra a los demás. Cada cual sigue una, y cuando desde que se separan lleva más de maxAtras apuntes no la deja por otra (rama): si lo que se
// paga dependiera de cuál tiene cada uno, no se juntarían nunca seis firmas. Por eso, pasado el plazo de una semana que no se paga, las cuentas se hacen con la de quien propone (asiento/propone.go). Esa se guarda aquí, al lado: la que se
// sigue no cambia, y así nadie puede llevar a los puestos de una a otra sin parar. También se queda al lado la que se deja porque se ha pagado la otra, si alguien la siguió: quien enseñó la semana de después partió de ahí.
//
// Cada una tiene su carpeta, con sus ficheros: dos cadenas pueden llamar igual a dos cosas distintas. En cuanto está comprobada, lo que escribieron los equipos se borra. En la memoria, el trozo que tienen en común está una sola vez.

const (
	alLado = ".rama-" // en el nombre de su carpeta, detrás del identificador de la carrera
	// maxOtras son las que se guardan de una carrera. Pasado eso, o si entre todas ocupan más que el tope de una cadena sin contar lo que tienen en común, se va la más vieja que no siga nadie.
	maxOtras = 24
	// maxSeguidas son las que se buscan, y se guardan, porque una carrera de una misma cuenta diga que partió de ellas. A quien abre una por semana le sobra con una; quien tiene un puesto podría abrir doce, y cada una diría que partió de un sitio distinto.
	maxSeguidas = 3
)

// cual dice por dónde tiene que pasar la cadena que se busca: por un apunte, o por un paso que dejó esa huella.
type cual struct{ apunte, huella string }

// en da el sitio del primer apunte por el que se pregunta; -1 si esa cadena no pasa por ahí.
func (c cual) en(r *premios.Registros) int { return slices.IndexFunc(r.Cadena, c.es) }

func (c cual) es(e *premios.Apunte) bool {
	return c.apunte != "" && e.ID == c.apunte || c.huella != "" && e.Paso && e.Huella == c.huella
}

// consulta es lo que se añade a lo que se le pide a otro puesto. Uno de antes no lo entiende y da la suya: por eso se mira siempre lo que llega.
func (c cual) consulta() string {
	switch {
	case c.apunte != "":
		return "&apunte=" + url.QueryEscape(c.apunte)
	case c.huella != "":
		return "&huella=" + url.QueryEscape(c.huella)
	}
	return ""
}

// cadenas son las que se conocen de una carrera: primero, la que se sigue.
func (k *carrera) cadenas() []*carrera {
	k.ojo.RLock()
	defer k.ojo.RUnlock()
	return append([]*carrera{k}, k.otras...)
}

// con da la que pasa por ahí; nil si ninguna. De una huella, la que pasó antes: la otra la pudo copiar después, que es pública.
func (k *carrera) con(c cual) (x *carrera) {
	var ms int64
	for _, y := range k.cadenas() {
		r := y.registros()
		if i := c.en(r); i >= 0 && (x == nil || r.Cadena[i].Ms < ms) {
			x, ms = y, r.Cadena[i].Ms
		}
	}
	return x
}

// Con da los registros de una carrera que pasan por ese apunte, hasta él: de la cadena que se sigue o de una de al lado.
func (g *Guarda) Con(id, apunte string) (*premios.Registros, bool) {
	if k := g.carrera(id); k != nil {
		if x := k.con(cual{apunte: apunte}); x != nil {
			return x.registros().Hasta(apunte)
		}
	}
	return nil, false
}

// ConHuella da la cadena de una carrera que tiene un paso con esa huella.
func (g *Guarda) ConHuella(id, huella string) (*premios.Registros, bool) {
	if k := g.carrera(id); k != nil && huella != "" {
		if x := k.con(cual{huella: huella}); x != nil {
			return x.registros(), true
		}
	}
	return nil, false
}

// dePuestoA es con qué se le pide una carrera a otro puesto.
func (g *Guarda) dePuestoA(base, id string, c cual) fuente {
	h := g.c.HTTP
	if h == nil {
		h = g.mesa
	}
	return fuente{g: g, http: h, base: base + "/v1/carrera/" + id, puesto: base, cual: c, va: &bajado{red: base, fija: true}}
}

// TraerAlLado trae de otro puesto la cadena de una carrera que pasa por un apunte, hasta él, si aquí no se conoce. La que se sigue no cambia.
func (g *Guarda) TraerAlLado(ctx context.Context, base, id, apunte string) error {
	if _, ya := g.Con(id, apunte); ya {
		return nil
	}
	_, err := g.alLado(ctx, g.dePuestoA(base, id, cual{apunte: apunte}), id)
	return err
}

// TraerAnterior trae de otro puesto la cadena de una carrera que tiene un paso con esa huella, hasta él: otra carrera dice que partió de ahí.
func (g *Guarda) TraerAnterior(ctx context.Context, base, id, huella string) error {
	_, err := g.alLado(ctx, g.dePuestoA(base, id, cual{huella: huella}), id)
	return err
}

// TraerAnteriores busca en otros puestos de dónde partió cada carrera que sigue a otra, si de la otra aquí se sigue una cadena que no pasa por ahí. Cuando de una hay dos, quien abrió la siguiente pudo partir de cualquiera, y se pague la que se pague,
// a quien enseñó después se le paga igual. solo: de esa carrera, y de las que sigue; vacío, de todas las que tienen su sitio. Todo junto no dura más que una visita: quien llama está dando la vuelta en la que se paga. Al que se come su parte sin contestar no se le
// pregunta más esta vez, que si no no se llegaría a los demás.
func (g *Guarda) TraerAnteriores(ctx context.Context, bases []string, solo string) {
	ctx, fin := context.WithTimeout(ctx, g.l.Vuelta)
	defer fin()
	callan := map[string]bool{}
	busca := func(r *premios.Registros) {
		for _, b := range bases {
			if r.Conf.SigueA == "" || r.Conf.Huella == "" || g.sabeDeDonde(r) || ctx.Err() != nil {
				return
			}
			if callan[b] {
				continue
			}
			c, fin := context.WithTimeout(ctx, g.l.Vuelta/5)
			g.TraerAnterior(c, b, r.Conf.SigueA, r.Conf.Huella)
			callan[b] = c.Err() != nil
			fin()
		}
	}
	if solo != "" {
		for range 8 { // las seguidas que se miran (asiento/encadenar.go, maxEslabones)
			u, hay := g.La(solo)
			if !hay {
				return
			}
			busca(u.Registros)
			solo = u.Conf.SigueA
		}
		return
	}
	for _, r := range g.queSiguen(g.reservada) {
		busca(r)
	}
}

// sabeDeDonde dice si aquí está el paso del que dice que partió una carrera.
func (g *Guarda) sabeDeDonde(r *premios.Registros) bool {
	k := g.carrera(r.Conf.SigueA)
	if k == nil {
		return true // no es que haya dos: aquí falta entera, y se baja como las demás
	}
	c := cual{huella: r.Conf.Huella}
	x := k.con(c)
	if x == nil {
		return false
	}
	s := x.registros()
	i := c.en(s)
	return i >= 0 && s.Cadena[i].Ms <= r.Cadena[0].Ms
}

// queSiguen son las carreras, de las que se diga, que partieron de un paso de otra que no es de la cadena que aquí se sigue: por cada una se guarda otra al lado. De cada cuenta que abre, maxSeguidas: primero, las de antes.
func (g *Guarda) queSiguen(cuales func(*premios.Registros) bool) (l []*premios.Registros) {
	for _, u := range g.Todas() {
		r := u.Registros
		if k := g.carrera(r.Conf.SigueA); k != nil && r.Conf.Huella != "" && len(r.Cadena) > 0 && cuales(r) && k.con(cual{huella: r.Conf.Huella}) != k {
			l = append(l, r)
		}
	}
	slices.SortFunc(l, func(a, b *premios.Registros) int {
		return cmp.Or(cmp.Compare(a.Cadena[0].Ms, b.Cadena[0].Ms), cmp.Compare(a.Conf.ID, b.Conf.ID))
	})
	van := map[common.Address]int{}
	return slices.DeleteFunc(l, func(r *premios.Registros) bool {
		q, _, _ := r.Abrio()
		van[q]++
		return van[q] > maxSeguidas
	})
}

// LaDe da la cadena de una carrera que sigue otro puesto, si se separa de la de aquí. nil: es la misma, o una de las dos va por detrás de la otra.
func (g *Guarda) LaDe(ctx context.Context, base, id string) (*premios.Registros, error) {
	return g.alLado(ctx, g.dePuestoA(base, id, cual{}), id)
}

// alLado baja la cadena que se busca y la guarda al lado. Sin decir cuál, la que siga quien la da, y solo si se separa de la de aquí: si no, da nil.
func (g *Guarda) alLado(ctx context.Context, f fuente, id string) (*premios.Registros, error) {
	k := g.carrera(id)
	if k == nil {
		return nil, fmt.Errorf("%w: no conozco esa carrera", premios.ErrFaltan)
	}
	ctx, fin := context.WithTimeout(ctx, g.l.Vuelta)
	defer fin()
	if err := g.aguanta(f.va); err != nil {
		return nil, err
	}
	defer func() { g.cargar(f.base, f.va, true) }()
	_, f.ajena = g.deAspirante(k.registros())
	ids, err := f.ids(ctx, id, 0)
	if err != nil {
		return nil, err
	}
	mia := k.registros()
	n := 0
	for n < min(len(ids), len(mia.Cadena)) && ids[n] == mia.Cadena[n].ID {
		n++
	}
	if f.cual == (cual{}) && (n == len(ids) || n == len(mia.Cadena)) {
		return nil, nil
	}
	if f.cual.apunte != "" {
		i := slices.Index(ids, f.cual.apunte)
		if i < 0 {
			return nil, errors.New("ese puesto no tiene esa cadena")
		}
		ids = ids[:i+1]
	}
	if len(ids) == 0 {
		return nil, errors.New("ese puesto no da ninguna cadena")
	}
	if f.cual.huella == "" {
		if r, ya := g.Con(id, ids[len(ids)-1]); ya {
			return r, nil
		}
	}
	d, err := os.MkdirTemp(k.dir, "corte-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(d)
	esa := f.cual
	if esa == (cual{}) {
		esa.apunte = ids[len(ids)-1]
	}
	n = min(n, len(ids))
	if r := (&premios.Registros{Conf: mia.Conf, Carpeta: mia.Carpeta, Cadena: mia.Cadena[:n]}); esa.en(r) >= 0 { // hasta ahí es la de aquí
		return r, nil
	}
	esta := false
	b, err := g.bajar(ctx, f, k, nil, mia, n, filepath.Join(d, "otra.jsonl"), func(e *premios.Apunte) bool {
		esta = esta || esa.es(e)
		return esta
	})
	if b.larga {
		err = errors.Join(errLarga, err)
	} else if err == nil && !esta {
		err = errors.New("ese puesto dice que tiene una cadena y no la da entera")
	}
	if err != nil {
		return nil, err
	}
	if r, ya := g.Con(id, b.ultimo); ya { // es la de aquí, o una que ya estaba al lado
		return r, nil
	}
	r, err := b.leer(mia, "")
	if err != nil {
		return nil, err
	}
	x, err := g.apartar(k, r, b.antes, func(a string) error { return os.Rename(b.fichero, a) })
	if err != nil {
		return nil, err
	}
	g.log.Info("guardo otra cadena de una carrera al lado de la que sigo", "carrera", id, "se_separan_en", n, "tiene", len(r.Cadena), "de", f.puesto)
	return x.registros(), nil
}

// apartar guarda una cadena al lado de la que se sigue. comun es lo que ocupan los apuntes que tienen las dos, y pon deja en un fichero la cadena entera.
func (g *Guarda) apartar(k *carrera, r *premios.Registros, comun int64, pon func(fichero string) error) (*carrera, error) {
	k.apartan.Lock()
	defer k.apartan.Unlock()
	for _, y := range k.cadenas()[1:] {
		if y.registros().Ultimo() == r.Ultimo() {
			return y, nil
		}
	}
	x := &carrera{conf: k.conf, dir: k.dir + alLado + r.Ultimo()[:16], visto: g.c.Ahora()}
	r.Carpeta, x.reg, x.hitos = x.dir, r, []hito{{len(r.Cadena), g.c.Ahora().UnixMilli()}}
	if err := errors.Join(os.RemoveAll(x.dir), os.MkdirAll(filepath.Join(x.dir, premios.DRespuestas), 0o755)); err != nil {
		return nil, err
	}
	for _, f := range []string{premios.FManifiesto, premios.FBanco, "ejercicios.json"} { // salen de sus ajustes, que son los mismos. Lo último lo deja el programa que la comprueba
		if _, err := os.Stat(filepath.Join(k.dir, f)); err == nil {
			enlazar(filepath.Join(k.dir, f), filepath.Join(x.dir, f))
		}
	}
	err := errors.Join(pon(filepath.Join(x.dir, premios.FApuntes)), x.guardarHitos(), enlazar(filepath.Join(k.dir, premios.FAjustes), filepath.Join(x.dir, premios.FAjustes)))
	if err != nil {
		os.RemoveAll(x.dir)
		return nil, err
	}
	x.propio = x.ocupaCadena() - comun
	k.ojo.Lock()
	sobran := k.otras
	k.otras = append(slices.Clone(k.otras), x)
	k.ojo.Unlock()
	for _, y := range sobran { // las más viejas van primero
		ocupan, tope := int64(0), g.topeSuelta(r)
		for _, z := range k.cadenas()[1:] {
			ocupan += z.propio
		}
		if len(k.cadenas())-1 <= maxOtras && ocupan <= tope {
			break
		}
		if r := y.registros().Cadena; y.usan.Load() == 0 && !g.laSiguen(k, y) && !g.sujeta(r[len(r)-1:]) {
			k.quitar(y)
		}
	}
	return x, nil
}

func (k *carrera) ocupaCadena() int64 {
	if i, err := os.Stat(filepath.Join(k.dir, premios.FApuntes)); err == nil {
		return i.Size()
	}
	return 0
}

// dejarAlLado guarda la cadena que se sigue, con todo lo suyo, antes de cambiarla por otra con la que tiene en común los apuntes que ocupan eso. Con k.mu tomado.
func (g *Guarda) dejarAlLado(k *carrera, comun int64) error {
	mia := k.registros()
	r := *mia
	r.Cadena = slices.Clip(r.Cadena)
	x, err := g.apartar(k, &r, comun, func(a string) error { return k.cortarDe(a, mia, len(mia.Cadena)) })
	if err != nil {
		return err
	}
	x.hitos = slices.Clone(k.hitos)
	if err := x.guardarHitos(); err != nil {
		return err
	}
	for _, e := range r.Escritos(0, math.MaxInt64) {
		if de := filepath.Join(k.dir, premios.DRespuestas, e.Fichero+premios.Comprimido); hayFichero(de) {
			enlazar(de, filepath.Join(x.dir, premios.DRespuestas, e.Fichero+premios.Comprimido))
		}
	}
	return nil
}

// Sujeta dice que alguien de aquí haría las cuentas de una semana con la cadena que pasa por ese apunte: aunque aparezca otra mejor, esa no se tira hasta que se paguen.
func (g *Guarda) Sujeta(apunte string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.sujetas == nil || len(g.sujetas) > 500 {
		g.sujetas = map[string]bool{}
	}
	g.sujetas[apunte] = true
}

func (g *Guarda) sujeta(l []*premios.Apunte) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.ContainsFunc(l, func(e *premios.Apunte) bool { return g.sujetas[e.ID] })
}

// quitar una de al lado.
func (k *carrera) quitar(x *carrera) {
	k.ojo.Lock()
	k.otras = slices.DeleteFunc(slices.Clone(k.otras), func(y *carrera) bool { return y == x })
	k.ojo.Unlock()
	os.RemoveAll(x.dir)
}

// laSiguen dice si una carrera que abrió un puesto partió de un paso que de las dos solo tiene la de al lado.
func (g *Guarda) laSiguen(k, x *carrera) bool {
	if g.c.Reservada == nil {
		return false
	}
	return slices.ContainsFunc(g.queSiguen(g.c.Reservada), func(r *premios.Registros) bool {
		return r.Conf.SigueA == k.conf.ID && k.con(cual{huella: r.Conf.Huella}) == x
	})
}

// leerOtras recupera al arrancar las que había al lado de una carrera. Lo que es igual que en la que se sigue no se lee otra vez: son los mismos apuntes, que si no con una de cien equipos cada una serían más de cien megas de memoria.
func (k *carrera) leerOtras(ahora int64) {
	l, _ := filepath.Glob(k.dir + alLado + "*")
	for _, d := range l {
		x := &carrera{conf: k.conf, dir: d, visto: k.visto}
		r, comun, err := k.comoAqui(d)
		if err != nil || len(r.Cadena) == 0 {
			os.RemoveAll(d)
			continue
		}
		x.reg, x.propio = r, x.ocupaCadena()-comun
		x.leerHitos(ahora)
		cortes, _ := filepath.Glob(filepath.Join(d, "corte-*"))
		for _, c := range cortes {
			os.RemoveAll(c)
		}
		k.otras = append(k.otras, x)
	}
}

// comoAqui lee una cadena de al lado, y dice cuánto ocupa lo que tiene igual que la que se sigue.
func (k *carrera) comoAqui(d string) (r *premios.Registros, comun int64, err error) {
	b, err := os.ReadFile(filepath.Join(d, premios.FAjustes))
	if err != nil {
		return nil, 0, err
	}
	r = &premios.Registros{Carpeta: d}
	if r.Conf, err = premios.LeerConf(b); err != nil || r.Conf.ID != k.conf.ID {
		return nil, 0, cmp.Or(err, errors.New("es de otra carrera"))
	}
	una, err := os.Open(filepath.Join(k.dir, premios.FApuntes))
	if err != nil {
		return nil, 0, err
	}
	defer una.Close()
	otra, err := os.Open(filepath.Join(d, premios.FApuntes))
	if err != nil {
		return nil, 0, err
	}
	defer otra.Close()
	x, y := bufio.NewReader(una), bufio.NewReader(otra)
	n := 0
	for n < len(k.reg.Cadena) {
		a, err := x.ReadBytes('\n')
		if err != nil {
			break
		}
		b, err := y.ReadBytes('\n')
		if err != nil || !bytes.Equal(a, b) {
			break
		}
		n++
		comun += int64(len(a))
	}
	r.Cadena = slices.Clip(k.reg.Cadena[:n])
	if _, err := otra.Seek(comun, io.SeekStart); err != nil {
		return nil, 0, err
	}
	return r, comun, leerSinLineas(r, otra)
}

// limpiarOtras quita las que ya no hacen falta: las de una semana cerrada que no sigue nadie, y las que son el principio de la que se sigue.
func (g *Guarda) limpiarOtras(k *carrera) {
	l, _ := g.necesidades()
	r := k.registros()
	for _, x := range k.cadenas()[1:] {
		if x.usan.Load() > 0 {
			continue
		}
		s := x.registros()
		_, dentro := r.Hasta(s.Ultimo())
		cerrada := len(l) > 0 && !slices.ContainsFunc(l, func(n Necesidad) bool { return n.Pagada == nil || !n.Pagada(ultimoMs(s)) })
		if dentro && !cerrada { // la que se sigue pasa por ahí, y puede haber llegado después y sin sus ficheros: quien fuera a pagar con esta los tiene que poder dar
			for _, e := range k.faltan(s.Escritos(0, math.MaxInt64)) {
				if de := filepath.Join(x.dir, premios.DRespuestas, e.Fichero+premios.Comprimido); hayFichero(de) {
					enlazar(de, filepath.Join(k.dir, premios.DRespuestas, e.Fichero+premios.Comprimido))
				}
			}
		}
		if dentro || cerrada && !g.laSiguen(k, x) {
			k.quitar(x)
		}
	}
}

// Completar pide a otro puesto lo que falte para comprobar una cadena hasta un apunte, entre dos momentos. Lo que ya está con la que se sigue, si es lo mismo, no se vuelve a pedir.
func (g *Guarda) Completar(ctx context.Context, base, id, apunte string, desde, hasta int64) error {
	k := g.carrera(id)
	if k == nil {
		return fmt.Errorf("%w: no conozco esa carrera", premios.ErrFaltan)
	}
	x := k.con(cual{apunte: apunte})
	if x == nil {
		return fmt.Errorf("%w: %w", premios.ErrFaltan, premios.ErrOtraCadena)
	}
	ctx, fin := context.WithTimeout(ctx, g.l.Vuelta)
	defer fin()
	x.mu.Lock()
	defer x.mu.Unlock()
	r, _ := x.registros().Hasta(apunte)
	if r == nil {
		return fmt.Errorf("%w: %w", premios.ErrFaltan, premios.ErrOtraCadena)
	}
	faltan := func() bool { return !x.completa() || len(x.faltan(r.Escritos(desde, hasta))) > 0 }
	if x != k && faltan() {
		suyos := map[string]string{}
		for _, e := range k.registros().Escritos(desde, hasta) {
			suyos[e.Fichero] = e.Sha256
		}
		for _, e := range x.faltan(r.Escritos(desde, hasta)) {
			if suyos[e.Fichero] == e.Sha256 {
				if de := filepath.Join(k.dir, premios.DRespuestas, e.Fichero+premios.Comprimido); hayFichero(de) {
					enlazar(de, filepath.Join(x.dir, premios.DRespuestas, e.Fichero+premios.Comprimido))
				}
			}
		}
	}
	if !faltan() {
		return nil
	}
	f := g.dePuestoA(base, id, cual{apunte: apunte})
	if err := g.aguanta(f.va); err != nil {
		return err
	}
	defer func() { g.cargar(f.base, f.va, true) }()
	_, f.ajena = g.deAspirante(x.registros())
	err := errors.Join(g.completar(ctx, f, x), g.escritos(ctx, f, x))
	if faltan() {
		return cmp.Or(err, fmt.Errorf("%w: ese puesto no lo tiene todo", premios.ErrFaltan))
	}
	return nil
}

func hayFichero(ruta string) bool { _, err := os.Stat(ruta); return err == nil }

// soltarEscritos borra lo que escribieron los equipos de una de al lado que ya está comprobada: para firmar no hace falta volver a mirarlo, y quien la propone lo tiene.
func (k *carrera) soltarEscritos() {
	os.RemoveAll(filepath.Join(k.dir, premios.DRespuestas))
	os.MkdirAll(filepath.Join(k.dir, premios.DRespuestas), 0o755)
}

// esAlLado dice si esa carpeta es la de una que se guarda al lado.
func (k *carrera) esAlLado() bool { return strings.Contains(filepath.Base(k.dir), alLado) }
