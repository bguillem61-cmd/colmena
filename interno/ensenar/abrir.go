package ensenar

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/aprendido"
	"colmena/interno/aspirantes"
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
	Sigue   *Paso                                                        // si se puede, mejor desde donde se quedó esta otra carrera: así lo aprendido se acumula
	Azar    func(context.Context) (ronda uint64, azar []byte, err error) // la última ronda pública
	Relevo  string                                                       // de dónde sale el azar de los sorteos de la carrera; vacío = drand
	Semana  Semana                                                       // las semanas en las que paga la red; si no se sabe, dura siete días
	Red     string                                                       // su contrato liquidador: va escrito en la carrera, para que nadie de otra red entre en ella sin saberlo. Vacío = no se escribe
	Exige   bool                                                         // si la red no la pagaría, no se abre
	Fuentes []string                                                     // direcciones donde quizá esté eso de lo que hay que partir
	Puertas func() []string                                              // dan ficheros de la red por su sha256
	HTTP    *http.Client                                                 // para las puertas

	Ejercicios int    // cuántos se fabrican; 0 = los de serie
	Registros  string // donde guardan los puestos de aquí los registros de las carreras; vacío si no hay
	// Aspirante es a cuál se enseña, si no es la IA de siempre: el modelo, los ajustes y lo que se practica salen de su fichero, y su nombre va escrito en la carrera.
	Aspirante *aspirantes.Aspirante
	Equipos   int // con cuántos empieza; 0 = lo que diga la serie
}

// RecetaDeSerie es la de las carreras que abre este programa si nadie dice otra cosa: la que tiene que llevar red.json.
func RecetaDeSerie() (string, error) {
	var x struct {
		Receta string `json:"receta"`
	}
	b, err := mejora.Codigo.ReadFile("datos/grande/receta.json")
	if err == nil {
		err = json.Unmarshal(b, &x)
	}
	if err == nil && !reCarrera.MatchString(x.Receta) {
		err = errors.New("el programa no trae la receta de las carreras")
	}
	return x.Receta, err
}

// Paso de una carrera: por dónde se quedó. La huella es la que consta en su cadena.
type Paso struct {
	Carrera, Huella string
	Paso            int
}

// Semana es el reloj de los pagos: cada semana se paga una sola carrera, y por eso cada carrera acaba con su semana.
type Semana struct{ Genesis, Dura int64 } // segundos

// Reloj es como se lo dice a los programas de Python: cuándo empezó la red, lo que dura una semana y lo que dura un DIA.
func (s Semana) Reloj() string { return fmt.Sprintf("%d:%d:%d", s.Genesis, s.Dura, s.Dura/7) }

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

// Empieza dice a qué hora empieza la semana de una carrera que se abra en ese momento.
func (s Semana) Empieza(unix int64) int64 { return s.Genesis + s.De(unix)*s.Dura }

// Toca dice a qué hora empieza la semana a la que hay que enseñar en ese momento: en cuanto acaba su carrera, que es un poco antes que ella, ya es la siguiente.
func (s Semana) Toca(unix int64) int64 {
	if s.Dura <= 0 {
		return s.Genesis
	}
	return s.Genesis + max(0, unix+int64(s.margen()/time.Second)-s.Genesis)/s.Dura*s.Dura
}

// Acaba dice cuándo tiene que acabar una carrera que se abra ahora: un poco antes que su semana, para que dé tiempo a cerrarla y a abrir la siguiente.
func (s Semana) Acaba(ahora int64) int64 {
	if s.Dura <= 0 {
		return ahora + 7*24*3600
	}
	return s.fin(ahora) - int64(s.margen()/time.Second)
}

// margen es lo que hay entre que acaba una carrera y que acaba su semana.
func (s Semana) margen() time.Duration { return time.Duration(min(s.Dura/50, 3600)) * time.Second }

// paso es lo que dura uno: el normal, o menos si la semana es corta. Con el modelo grande, en menos de un minuto no da tiempo a nada.
func (s Semana) paso(normal float64) float64 {
	if s.Dura <= 0 {
		return normal
	}
	return min(normal, max(60, float64(s.Dura)/600))
}

func numero(x float64) string { return strconv.FormatFloat(x, 'f', 2, 64) }

// fin de la semana de una carrera abierta en ese momento.
func (s Semana) fin(unix int64) int64 { return s.Genesis + (s.De(unix)+1)*s.Dura }

// Vive dice si a una carrera le queda semana. Después, aunque siga abierta, ya no cuenta: de cada semana se paga una sola.
func (s Semana) Vive(desde, ahora int64) bool { return s.Dura <= 0 || ahora < s.fin(desde) }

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

// suSerie deja en la carpeta la configuración y la lista de lo que practica una aspirante, como las lee Python, y dice con qué ajustes se abren sus carreras.
func suSerie(a aspirantes.Aspirante, carpeta string) (s serie, err error) {
	n := json.NewDecoder(strings.NewReader(a.Serie))
	n.UseNumber() // un 4.0 se queda como está: escrito 4 sería otra receta
	if err := n.Decode(&s); err != nil {
		return s, fmt.Errorf("no se entienden los ajustes de la aspirante: %w", err)
	}
	type niveles struct {
		Niveles []int `json:"niveles"`
	}
	l := map[string]niveles{}
	for t, n := range a.Practica() {
		l[t] = niveles{n}
	}
	b, err := json.Marshal(map[string]any{"tareas": l})
	s.Config, s.Tareas = filepath.Join(carpeta, "config.json"), filepath.Join(carpeta, "tareas.json")
	return s, errors.Join(err, os.WriteFile(s.Config, []byte(a.Config), 0o600), os.WriteFile(s.Tareas, b, 0o600))
}

// Aprendido dice dónde puede estar un fichero con lo aprendido: los que dejan en este disco las carreras que se han abierto aquí, y de dónde lo bajaría el programa.
func Aprendido(datos, sha string) (ficheros, sitios []string) {
	if len(sha) != 64 {
		return nil, nil
	}
	if s, err := leerSerie(); err == nil {
		sitios = s.Aprendido[sha].Fuentes
	}
	return []string{filepath.Join(CarpetaMesas(datos), "aprendido-"+sha[:16]+".safetensors")}, sitios
}

// errSinLista: aquí no se puede calcular qué toca practicar en la carrera que sigue a otra, y una que practique otra cosa no la paga nadie.
var errSinLista = errors.New("no sé qué toca practicar después de la carrera anterior")

// queToca escribe la lista de lo que se practica en la carrera que sigue a otra: sale de lo que se acertó en aquella (mejora/enjambre/niveles.py), con los registros que haya aquí.
func (c ConfigMesa) queToca(ctx context.Context, p *Paso, azar, python, codigo, taller string) (string, error) {
	lista, asp, sitios := filepath.Join(taller, "lista.json"), "", []string{}
	if a := c.Serie.Aspirante; a != nil {
		asp = filepath.Join(taller, "asp.json")
		if err := os.WriteFile(asp, a.Fichero(), 0o600); err != nil {
			return "", err
		}
	}
	if c.Serie.Registros != "" {
		sitios = append(sitios, filepath.Join(c.Serie.Registros, p.Carrera))
	}
	for _, d := range Carreras(c.Datos) {
		if x, err := leerCarpeta(d); err == nil && x.Carrera == p.Carrera {
			sitios = append(sitios, d)
		}
	}
	causa := "aquí no están sus registros"
	for _, d := range sitios {
		w := c.Serie.Semana
		dice, err := correrUna(ctx, python, codigo, []string{"-s", "-m", "enjambre.niveles", "siguiente", d, "--huella", p.Huella, "--reloj", w.Reloj(), "--azar", azar, "--de", asp, "--salida", lista}, c.entorno())
		if err == nil {
			c.Dice(frase(dice))
			return lista, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		causa = ultima(dice)
	}
	return "", fmt.Errorf("%w: %s", errSinLista, causa)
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

// abrirUna crea la carrera de esta mesa, si no está ya creada en su carpeta. La cuenta que la abre es la que firma su primer paso.
func (c ConfigMesa) abrirUna(ctx context.Context, python, codigo, carpeta string) error {
	if _, err := os.Stat(filepath.Join(carpeta, "mesa.json")); err == nil {
		return nil
	}
	fijo := func(texto string, err error) error { return &Averia{Texto: texto, Causa: err, Fija: true} }
	// Se hace todo en una carpeta aparte y al final se le pone su nombre: si se corta, no queda una carrera a medias.
	taller := filepath.Join(CarpetaMesas(c.Datos), "abriendo")
	if err := errors.Join(os.RemoveAll(taller), os.MkdirAll(taller, 0o700)); err != nil {
		return err
	}
	defer os.RemoveAll(taller)
	s, err := leerSerie()
	if err == nil && c.Serie != nil && c.Serie.Aspirante != nil {
		conocidos := s.Aprendido
		s, err = suSerie(*c.Serie.Aspirante, taller)
		s.Aprendido = conocidos
	}
	if err != nil {
		return err
	}
	dichas, relevo, args := c.dichas(), map[string]any{}, []string{}
	if c.Serie != nil {
		relevo = s.Relevo
		if x := c.Serie.Semana; x.Dura > 0 { // su reloj no corre hasta que llega el primer equipo: así acaba con la semana, llegue cuando llegue
			relevo["hasta"] = 1000 * x.Acaba(time.Now().Unix())
		}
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
		n := json.NewDecoder(strings.NewReader(x))
		n.UseNumber() // un 4.0 se queda como está: escrito 4 sería otra receta
		if err := n.Decode(&suyo); err != nil {
			return fijo("Lo que va detrás de --relevo tiene que ser un JSON.", err)
		}
		maps.Copy(relevo, suyo)
	}
	relevo["primera"] = strings.ToLower(c.Firmante.Cuenta())
	rel, err := json.Marshal(relevo)
	if err != nil {
		return err
	}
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
	switch {
	case len(c.Crear) > 0 && !c.Serie.Exige: // la persona lo ha pedido a sabiendas: es suya y la puede abrir
		c.Dice(fmt.Sprintf("Ojo: con esos ajustes, la red no paga por enseñar en esta carrera. Los tuyos son los %.12s…, y los que paga, los %.12s….", receta, c.Serie.Receta))
		return os.Rename(nueva, carpeta)
	case len(c.Crear) > 0:
		return fijo("Con esos ajustes la red no paga esta carrera, y no la abro. Si la quieres igual, añade --sin-premio.", nil)
	}
	return fijo(fmt.Sprintf("No abro la carrera: los ajustes que trae este programa ya no son los que paga la red. Actualiza el programa. Detalle: %.12s… en vez de %.12s….", receta, c.Serie.Receta), nil)
}

// PrepararAspirante escribe el fichero de una aspirante nueva (mejora/aspirantes.py), con la receta que sale de abrir una carrera suya.
func PrepararAspirante(ctx context.Context, python, codigo string, opciones []string) error {
	dice, err := correrUna(ctx, python, codigo, append([]string{"-s", "-m", "aspirantes", "preparar"}, opciones...), entornoLimpio([]string{"PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "PYTHONUTF8=1"}))
	if err != nil {
		return fmt.Errorf("no se ha podido preparar: %s", ultima(dice))
	}
	return nil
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
	// En una red de prueba, con semanas cortas, también tienen que caber pasos de sobra.
	var normal float64
	if json.Unmarshal(s.Ajustes["segundos"], &normal) == nil && normal > 0 {
		if paso := c.Serie.Semana.paso(normal); paso < normal {
			args = append(args, "--segundos", numero(paso), "--plazo", numero(2.5*paso))
		}
	}
	ahora, enCodigo := time.Now(), func(f string) string {
		if filepath.IsAbs(f) { // es de una aspirante
			return f
		}
		return filepath.Join(codigo, filepath.FromSlash(f))
	}
	minutos := float64(c.Serie.Semana.Acaba(ahora.Unix())-ahora.Unix()) / 60
	args = append(args, "--minutos", numero(minutos), "--config", enCodigo(s.Config))
	if c.Serie.Aspirante != nil {
		args = append(args, "--aspirante", c.Serie.Aspirante.ID())
	}
	if c.Serie.Red != "" && falta("--extras") { // en los extras: no cuentan para la receta, y los puestos que no los miran la admiten igual
		args = append(args, "--extras", fmt.Sprintf(`{"red":%q}`, strings.ToLower(c.Serie.Red)))
	}
	if c.Serie.Equipos > 0 {
		args = append(args, "--equipos-al-empezar", strconv.Itoa(c.Serie.Equipos))
	}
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
	lista := ""
	if falta("--anadido") && falta("--manifiesto") { // si la persona dice otro modelo, lo que ha aprendido este no le sirve
		if f, p := c.loDe(ctx, c.Serie.Sigue); f != "" {
			c.Dice(fmt.Sprintf("Sigue a la carrera %.12s, desde su paso %d.", p.Carrera, p.Paso))
			args = append(args, "--anadido", f, "--sigue-a", p.Carrera, "--huella", p.Huella)
			if falta("--banco") && c.Serie.Semana.Dura > 0 {
				if lista, err = c.queToca(ctx, p, azar, python, codigo, taller); err != nil {
					return nil, nil, err
				}
				args = append(args, "--tareas", lista)
			}
		} else if c.Serie.Parte != "" {
			if f, err = c.aprendido(ctx, s, c.Serie.Parte); err != nil {
				return nil, nil, err
			}
			args = append(args, "--anadido", f)
		}
	}
	if falta("--banco") {
		if c.Serie.Ejercicios > 0 {
			s.Ejercicios = c.Serie.Ejercicios
		}
		c.Dice(fmt.Sprintf("Fabrico %d ejercicios nuevos. Tarda alrededor de un minuto.", s.Ejercicios))
		f := filepath.Join(taller, "banco.jsonl")
		o := []string{"-s", "-m", "banco.gimnasio", "fabricar", "practica", "--semilla", azar, "--n", strconv.Itoa(s.Ejercicios), "--tareas", enCodigo(s.Tareas), "--procesos", "1", "--salida", f, "--tope", topeDeProcesador}
		if lista != "" {
			o = []string{"-s", "-m", "enjambre.niveles", "fabricar", "--lista", lista, "--azar", azar, "--n", strconv.Itoa(s.Ejercicios), "--salida", f, "--tope", topeDeProcesador}
		}
		con, fin := context.WithTimeout(ctx, topeDeFabricar)
		dice, err := correrUna(con, python, codigo, o, c.entorno())
		fin()
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			var x *exec.ExitError
			if con.Err() != nil || errors.As(err, &x) && x.ExitCode() == noAcaba { // los de la próxima vez salen de otro azar
				return nil, nil, &Averia{Texto: "No abro la carrera todavía. Pruebo con otros ejercicios: " + ultima(dice), Causa: errNoAcaba}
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

// Hay ejercicios que, con algunas semillas, no se acaban de fabricar nunca. Se le da este tiempo de procesador, y algo más de reloj por si ni siquiera puede decirlo: con una ronda de más de quince minutos, la
// carrera ya no valdría. Variables para poder probarlo.
var topeDeProcesador, topeDeFabricar = "600", 13 * time.Minute

// noAcaba es con lo que sale entonces quien los fabrica (mejora/banco/gimnasio.py).
const noAcaba = 3

func existeFichero(f string) bool { _, err := os.Stat(f); return err == nil }

// copiaDe es donde una carrera guarda lo aprendido en un paso, dentro de su carpeta. Con ese nombre lo da también su mesa.
func copiaDe(paso int) string {
	return fmt.Sprintf("copias/paso-%05d/anadido/adapter_model.safetensors", paso)
}

// loDe consigue lo que había aprendido otra carrera en un paso: de aquí o de una mesa que todavía la enseñe. Si no lo tiene nadie, vale la copia más nueva que haya aquí, con su huella: se puede seguir desde cualquier paso de la otra. Vacío si
// no se encuentra nada.
func (c ConfigMesa) loDe(ctx context.Context, p *Paso) (string, *Paso) {
	if p == nil {
		return "", nil
	}
	f := filepath.Join(CarpetaMesas(c.Datos), "sigue.safetensors")
	if p.Huella != "" && huellaDe(f) == p.Huella { // se bajó hace un momento, para saber si se podía
		return f, p
	}
	cerca, de := "", (*Paso)(nil)
	for _, d := range Carreras(c.Datos) {
		if x, err := leerCarpeta(d); err != nil || x.Carrera != p.Carrera {
			continue
		}
		if f := filepath.Join(d, filepath.FromSlash(copiaDe(p.Paso))); huellaDe(f) == p.Huella {
			return f, p
		}
		l := copiasDe(d)
		for i := len(l) - 1; i >= 0 && cerca == ""; i-- {
			f := filepath.Join(l[i], "anadido", "adapter_model.safetensors")
			if n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(l[i]), "paso-")); err == nil && n > 0 && n <= p.Paso {
				if h := huellaDe(f); h != "" {
					cerca, de = f, &Paso{Carrera: p.Carrera, Huella: h, Paso: n}
				}
			}
		}
	}
	if c.Buscador != nil {
		hay, _ := c.Buscador.preguntar(ctx, 0, c.Buscador.Conocidas(ctx))
		for _, m := range hay {
			if m.Carrera == p.Carrera && c.deLaMesa(ctx, m, p, f) {
				return f, p
			}
		}
	}
	return cerca, de
}

// deLaMesa deja en f lo que había aprendido una carrera en un paso, si lo da una mesa que la lleva. Copia solo hay de un paso de cada tantos y del último; de los de las últimas horas, la mesa da los números sueltos (enjambre/mesa.py, /anadido). Hace
// falta cuando la que se sigue no ha acabado: la deja a medias un puesto que va antes y vuelve tarde.
func (c ConfigMesa) deLaMesa(ctx context.Context, m Mesa, p *Paso, f string) bool {
	h := c.Buscador.cliente()
	if bajarFichero(ctx, h, m.URL+"/fichero?ruta="+url.QueryEscape(copiaDe(p.Paso)), f) == nil && huellaDe(f) == p.Huella {
		return true
	}
	if bajarFichero(ctx, h, fmt.Sprintf("%s/anadido?paso=%d&c=%s", m.URL, p.Paso, p.Carrera), f) != nil {
		return false
	}
	b, err := os.ReadFile(f)
	if err != nil || len(b) < 4 || int64(binary.LittleEndian.Uint32(b)) > int64(len(b)-4) {
		return false
	}
	x, err := c.Buscador.traer(ctx, m.URL+"/config", 8<<20)
	if err != nil {
		return false
	}
	var suya struct {
		Formas map[string][2]int `json:"formas"`
	}
	if conf, err := premios.LeerConf(x); err != nil || conf.ID != p.Carrera || json.Unmarshal(x, &suya) != nil {
		return false
	}
	b, err = aprendido.DePlano(suya.Formas, b[4+binary.LittleEndian.Uint32(b):])
	return err == nil && os.WriteFile(f, b, 0o600) == nil && huellaDe(f) == p.Huella
}

// huellaDe un fichero con algo aprendido: la que consta en la cadena de su carrera. Vacía si no lo es.
func huellaDe(ruta string) string {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return ""
	}
	h, _ := aprendido.Huella(b)
	return h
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
	for _, u := range c.Serie.Fuentes {
		if c.Serie.HTTP != nil && baja(c.Serie.HTTP, u) {
			return guardado, nil
		}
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
			ruta := "/fichero?ruta=" + url.QueryEscape(copiaDe(m.Paso))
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
	tmp := ruta + ".bajando"
	defer os.Remove(tmp)
	if err := bajarFichero(ctx, h, u, tmp); err != nil {
		return err
	}
	if descarga.Comprobar(ctx, tmp, sha, 0) != nil {
		return errors.New("lo que da no es ese fichero")
	}
	return os.Rename(tmp, ruta)
}

// bajarFichero deja en ruta lo que hay en u, sea lo que sea.
func bajarFichero(ctx context.Context, h *http.Client, u, ruta string) error {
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
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(q.Body, maxAprendido+1))
	if err = errors.Join(err, f.Close()); err == nil && n > maxAprendido {
		err = errors.New("contesta demasiado largo")
	}
	return err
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
