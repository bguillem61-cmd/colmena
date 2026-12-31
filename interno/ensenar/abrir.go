package ensenar

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/premios"
	"colmena/mejora"
)

// Abrir una carrera sin que nadie tenga que decir nada: de qué modelo es, desde dónde sigue, con qué ejercicios y con qué ajustes sale de la red y de
// lo que trae el programa. Los ejercicios son nuevos cada vez: los fabrica, con el azar público de ese momento, el mismo código que hace los exámenes,
// que aparta los suyos. Así nadie los conocía antes.

// DeSerie es lo que hay que saber de la red para abrir una carrera de las que paga.
type DeSerie struct {
	Fichas  [][]byte                                                     // las del modelo con las que se podría abrir, por orden. Vale la primera con la que salga la receta
	Receta  string                                                       // la que paga la red (perfil.ensenar.receta); vacía = vale cualquiera
	Parte   string                                                       // sha256 de lo ya aprendido que usa la red: de ahí tiene que partir. Vacío = del modelo tal como es
	Azar    func(context.Context) (ronda uint64, azar []byte, err error) // la última ronda pública
	Relevo  string                                                       // de dónde sale el azar de los sorteos de la carrera; vacío = drand
	Semana  Semana                                                       // las semanas en las que paga la red; si no se sabe, dura siete días
	Exige   bool                                                         // si la red no la pagaría, no se abre
	Puertas func() []string                                              // dan ficheros de la red por su sha256
	HTTP    *http.Client                                                 // para las puertas
}

// Semana es el reloj de los pagos: cada semana se paga una sola carrera, y por eso cada carrera acaba con su semana.
type Semana struct{ Genesis, Dura int64 } // segundos

// cortesia: lo que se abre en el último rato de una semana, tres horas como mucho, ya es de la siguiente. Lo que se enseñe hasta que acabe esta no se
// cobra, porque la anterior hizo más: por eso es corto.
func (s Semana) cortesia() int64 { return min(s.Dura/20, 3*3600) }

// De dice de qué semana es una carrera abierta en ese momento, en segundos.
func (s Semana) De(unix int64) int64 {
	if s.Dura <= 0 {
		return 0
	}
	return max(0, unix+s.cortesia()-s.Genesis) / s.Dura
}

// Acaba dice cuándo tiene que acabar una carrera que se abra ahora: un poco antes que su semana, para que dé tiempo a cerrarla y a abrir la siguiente.
func (s Semana) Acaba(ahora int64) int64 {
	if s.Dura <= 0 {
		return ahora + 7*24*3600
	}
	return s.Genesis + (s.De(ahora)+1)*s.Dura - min(s.Dura/50, 3600)
}

// serie es lo que dice datos/grande/de_serie.json.
type serie struct {
	Config, Tareas string
	Ejercicios     int
	Ajustes        map[string]json.RawMessage
	Relevo         map[string]any
	Aprendido      map[string]struct {
		Bytes   int64
		Fuentes []string
	}
}

func leerSerie() (s serie, err error) {
	b, err := mejora.Codigo.ReadFile("datos/grande/de_serie.json")
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	return s, err
}

const (
	carpetaPropia = "propia"
	maxAprendido  = 1 << 30
)

// dichas son las opciones que da la persona detrás de «--»: esas mandan.
func (c ConfigMesa) dichas() map[string]string {
	r, ultima := map[string]string{}, ""
	for _, a := range c.Crear {
		if strings.HasPrefix(a, "--") {
			n, v, _ := strings.Cut(a, "=")
			ultima, r[n] = n, v
		} else if ultima != "" && r[ultima] == "" {
			r[ultima] = a
		}
	}
	return r
}

// abrir crea la carrera de esta mesa, si no está ya creada en su carpeta. La cuenta que la abre es la que firma su primer paso.
func (c ConfigMesa) abrir(ctx context.Context, python, codigo, carpeta string) error {
	if _, err := os.Stat(filepath.Join(carpeta, "mesa.json")); err == nil {
		return nil
	}
	fijo := func(texto string, err error) error { return &Averia{Texto: texto, Causa: err, Fija: true} }
	s, err := leerSerie()
	if err != nil {
		return err
	}
	dichas, relevo, args := c.dichas(), map[string]any{}, []string{}
	if c.Serie != nil {
		relevo = s.Relevo
		if c.Serie.Relevo != "" {
			relevo["azar"] = c.Serie.Relevo
		}
	}
	// Lo que diga la persona va detrás de lo de serie: si algo sale dos veces, vale lo último.
	suyas := []string{}
	for i := 0; i < len(c.Crear); i++ {
		x, junto := strings.CutPrefix(c.Crear[i], "--relevo=")
		if c.Crear[i] == "--relevo" && i+1 < len(c.Crear) {
			i++
			x, junto = c.Crear[i], true
		}
		if !junto {
			suyas = append(suyas, c.Crear[i])
			continue
		}
		var suyo map[string]any
		if err := json.Unmarshal([]byte(x), &suyo); err != nil {
			return fijo("Lo que va detrás de --relevo tiene que ser un JSON.", err)
		}
		maps.Copy(relevo, suyo)
	}
	relevo["primera"] = strings.ToLower(c.Firmante.Cuenta())
	rel, err := json.Marshal(relevo)
	if err != nil {
		return err
	}
	// Se hace todo en una carpeta aparte y al final se le pone su nombre: si se corta, no queda una carrera a medias.
	taller := filepath.Join(CarpetaMesas(c.Datos), "abriendo")
	if err := os.RemoveAll(taller); err != nil {
		return err
	}
	if err := os.MkdirAll(taller, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(taller)
	fichas := []string{""}
	if c.Serie != nil {
		if args, fichas, err = c.deSerie(ctx, s, dichas, python, codigo, taller); err != nil {
			return err
		}
	}
	c.Dice("Abro la carrera.")
	nueva, receta := filepath.Join(taller, "carrera"), ""
	for _, ficha := range fichas {
		_ = os.RemoveAll(nueva)
		o := append([]string{"-s", "-m", "enjambre.mesa", "crear", "--carpeta", nueva}, args...)
		if ficha != "" {
			o = append(o, "--manifiesto", ficha)
		}
		o = append(o, rutasEnteras(suyas)...)
		// Con «primera» dicho, --cuenta solo dice que la carrera es abierta: no se abre ningún fichero de clave.
		dice, err := correrUna(ctx, python, codigo, append(o, "--cuenta", "la-que-firma", "--relevo", string(rel)), c.entorno())
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fijo("No se ha podido abrir la carrera: "+ultima(dice), err)
		}
		if receta, err = recetaDe(nueva); err != nil {
			return fijo("No se ha podido abrir la carrera: "+err.Error(), err)
		}
		if c.Serie == nil || c.Serie.Receta == "" || c.Serie.Receta == receta {
			c.Dice(frase(dice))
			return os.Rename(nueva, carpeta)
		}
	}
	if len(c.Crear) > 0 && !c.Serie.Exige { // la persona ha cambiado algo a sabiendas: es suya y la puede abrir, pero tiene que saberlo
		c.Dice(fmt.Sprintf("Ojo: con esos ajustes, la red no paga por enseñar en esta carrera. Su receta es %.12s… y la de la red, %.12s….", receta, c.Serie.Receta))
		return os.Rename(nueva, carpeta)
	}
	return fijo(fmt.Sprintf("No abro la carrera: con lo que trae este programa sale la receta %.12s…, y la red solo paga la %.12s…. Actualiza el programa.", receta, c.Serie.Receta), nil)
}

func recetaDe(carpeta string) (string, error) {
	b, err := os.ReadFile(filepath.Join(carpeta, "mesa.json"))
	if err != nil {
		return "", err
	}
	x, err := premios.LeerConf(b)
	return x.Receta, err
}

// deSerie prepara todo lo que la persona no haya dicho. Devuelve las opciones y las fichas del modelo con las que hay que probar.
func (c ConfigMesa) deSerie(ctx context.Context, s serie, dichas map[string]string, python, codigo, taller string) (args, fichas []string, err error) {
	falta := func(o string) bool { _, ya := dichas[o]; return !ya }
	for _, k := range slices.Sorted(maps.Keys(s.Ajustes)) {
		args = append(args, "--"+strings.ReplaceAll(k, "_", "-"), strings.Trim(string(s.Ajustes[k]), `"`))
	}
	ahora := time.Now()
	minutos := float64(c.Serie.Semana.Acaba(ahora.Unix())-ahora.Unix()) / 60
	args = append(args, "--minutos", strconv.FormatFloat(minutos, 'f', 2, 64), "--config", filepath.Join(codigo, filepath.FromSlash(s.Config)))
	azar := dichas["--azar"]
	if falta("--azar") {
		ronda, b, err := c.Serie.Azar(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("no consigo el azar público con el que se fabrican los ejercicios: %w", err)
		}
		azar = hex.EncodeToString(b)
		args = append(args, "--azar", azar)
		if falta("--nombre") {
			args = append(args, "--nombre", fmt.Sprintf("ronda %d", ronda))
		}
	}
	if falta("--anadido") && c.Serie.Parte != "" {
		f, err := c.aprendido(ctx, s, c.Serie.Parte)
		if err != nil {
			return nil, nil, err
		}
		args = append(args, "--anadido", f)
	}
	if falta("--banco") {
		c.Dice(fmt.Sprintf("Fabrico %d ejercicios nuevos. Tarda alrededor de un minuto.", s.Ejercicios))
		f := filepath.Join(taller, "banco.jsonl")
		dice, err := correrUna(ctx, python, codigo, []string{"-s", "-m", "banco.gimnasio", "fabricar", "practica", "--semilla", azar, "--n", strconv.Itoa(s.Ejercicios),
			"--tareas", filepath.Join(codigo, filepath.FromSlash(s.Tareas)), "--procesos", "1", "--salida", f}, c.entorno())
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			return nil, nil, &Averia{Texto: "No se han podido fabricar los ejercicios: " + ultima(dice), Causa: err, Fija: true}
		}
		args = append(args, "--banco", f)
	}
	fichas = []string{""}
	if falta("--manifiesto") {
		fichas = nil
		for i, b := range c.Serie.Fichas {
			f := filepath.Join(taller, fmt.Sprintf("ficha-%d.json", i))
			if err := os.WriteFile(f, b, 0o600); err != nil {
				return nil, nil, err
			}
			fichas = append(fichas, f)
		}
		if len(fichas) == 0 {
			return nil, nil, &Averia{Texto: "No sé qué modelo se enseña en esta red.", Fija: true}
		}
	}
	return args, fichas, nil
}

// aprendido consigue el fichero del que tiene que partir la carrera. Da igual quién lo dé: solo vale el que tenga ese sha256.
func (c ConfigMesa) aprendido(ctx context.Context, s serie, sha string) (string, error) {
	mesas := CarpetaMesas(c.Datos)
	guardado := filepath.Join(mesas, "aprendido-"+sha[:16]+".safetensors")
	l := []string{guardado}
	for _, que := range []string{"*/parte.safetensors", "*/copias/*/anadido/adapter_model.safetensors"} { // de una carrera que se guardó aquí
		x, _ := filepath.Glob(filepath.Join(mesas, filepath.FromSlash(que)))
		slices.Reverse(x)
		l = append(l, x...)
	}
	for _, f := range l {
		if descarga.Comprobar(ctx, f, sha, 0) == nil {
			return f, nil
		}
	}
	c.Dice("Busco lo que ya ha aprendido la red, para seguir desde ahí.")
	var fallos []error
	if x, ok := s.Aprendido[sha]; ok {
		f, err := descarga.Fichero(ctx, mesas, filepath.Base(guardado), sha, x.Bytes, x.Fuentes, nil)
		if err == nil {
			return f, nil
		}
		fallos = append(fallos, err)
	}
	baja := func(h *http.Client, u string) bool {
		err := bajarPorHuella(ctx, h, u, sha, guardado)
		if err != nil {
			fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
		}
		return err == nil
	}
	if c.Serie.Puertas != nil && c.Serie.HTTP != nil {
		for _, p := range c.Serie.Puertas() {
			if baja(c.Serie.HTTP, strings.TrimRight(p, "/")+"/v1/ficheros/"+sha) {
				return guardado, nil
			}
		}
	}
	if b := c.Buscador; b != nil { // una mesa tiene de dónde partió su carrera y en qué acabó
		for _, u := range b.Conocidas(ctx) {
			m, err := b.mirar(ctx, strings.TrimRight(u, "/"))
			if err != nil {
				continue
			}
			ruta := "/fichero?ruta=" + url.QueryEscape(fmt.Sprintf("copias/paso-%05d/anadido/adapter_model.safetensors", m.Paso))
			if m.ParteDe == sha {
				ruta = "/parte.safetensors?c=" + m.Carrera
			} else if !m.Fin {
				continue
			}
			if baja(b.cliente(), m.URL+ruta) {
				return guardado, nil
			}
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return "", fmt.Errorf("no consigo lo que ya ha aprendido la red, que es de donde tiene que seguir la carrera (sha256 %.12s…): %w", sha, errors.Join(fallos...))
}

// bajarPorHuella deja en ruta lo que hay en u, si es justo ese contenido.
func bajarPorHuella(ctx context.Context, h *http.Client, u, sha, ruta string) error {
	ctx, fin := context.WithTimeout(ctx, 10*time.Minute)
	defer fin()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	q, err := (&http.Client{Transport: h.Transport, CheckRedirect: h.CheckRedirect}).Do(r) // el plazo es el de arriba: pesa decenas de MB
	if err != nil {
		return err
	}
	defer q.Body.Close()
	if q.StatusCode != http.StatusOK {
		return fmt.Errorf("contesta %d", q.StatusCode)
	}
	f, err := os.CreateTemp(filepath.Dir(ruta), ".bajando-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(q.Body, maxAprendido+1))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if n > maxAprendido {
		return errors.New("contesta demasiado largo")
	}
	if err := descarga.Comprobar(ctx, f.Name(), sha, 0); err != nil {
		return errors.New("lo que da no es ese fichero")
	}
	return os.Rename(f.Name(), ruta)
}

// conFichero son las opciones de «mesa crear» que llevan rutas.
var conFichero = map[string]bool{"--config": true, "--manifiesto": true, "--banco": true, "--lista": true, "--anadido": true}

// rutasEnteras escribe enteras las rutas que se den a medias: el programa que abre la carrera trabaja en otra carpeta que quien da la orden.
func rutasEnteras(args []string) []string {
	r, ruta := make([]string, len(args)), false
	for i, a := range args {
		if r[i] = a; strings.HasPrefix(a, "--") {
			nombre, valor, junto := strings.Cut(a, "=")
			if ruta = conFichero[nombre]; ruta && junto {
				if e, err := filepath.Abs(valor); err == nil {
					r[i] = nombre + "=" + e
				}
			}
		} else if ruta && a != "" {
			if e, err := filepath.Abs(a); err == nil {
				r[i] = e
			}
		}
	}
	return r
}
