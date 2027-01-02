// Paquete falsa: carreras de mentira, con sus registros bien hechos y firmados, y una mesa que los enseña. Solo para las pruebas.
package falsa

import (
	"bytes"
	"cmp"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"colmena/interno/aspirantes"
	"colmena/interno/premios"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

type mapa = map[string]any

// Carrera que va creciendo en una carpeta, como la de una mesa.
type Carrera struct {
	ID   string
	Dir  string
	Conf []byte

	mu     sync.Mutex
	donde  string
	conf   mapa // sus ajustes, si todavía no dicen cuándo se abrió: lo dirán con su primer paso
	manda  *ecdsa.PrivateKey
	suya   mapa   // lo que llevan sus ajustes por enseñar a una IA de las que tienen nombre
	abrio  string // el apunte con el que se abrió el paso de ahora
	ids    []string
	paso   int
	numero int
	ficha  int
	lineas [][]byte
	tasada bool
	rama   string // de una que se separó de otra: lo que aprende desde entonces es distinto
	comun  int    // y los pasos que tienen en común
}

// Aporte es lo que entrega un equipo en un paso: un ejercicio con dos respuestas, una bien y otra mal, de Fichas entre las dos.
type Aporte struct {
	Quien  *ecdsa.PrivateKey
	Fichas int
	Por    *ecdsa.PrivateKey      // quién lo repasa en el mismo apunte, y le cuadra; nil = nadie
	Dice   int                    // las fichas que apunta la mesa, si no son esas; solo en una carrera Tasada
	Firma  func(id string) string // la firma que lleva, si no es la suya para esta carrera
}

func debe[T any](x T, err error) T {
	if err != nil {
		panic(err)
	}
	return x
}

// Linea escribe como el programa de la carrera.
func Linea(x any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(x); err != nil {
		panic(err)
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

func dir(k *ecdsa.PrivateKey) string { return sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)) }

// Nueva crea una carrera que abre la mesa de esa clave. parteDe es el sha256 de lo ya aprendido; vacío, desde cero.
func Nueva(donde, nombre string, abre *ecdsa.PrivateKey, parteDe string) *Carrera {
	mas := mapa{}
	if parteDe != "" {
		mas["parte_de"] = parteDe
	}
	return nueva(donde, nombre, abre, mas, nil)
}

// Tras crea una que sigue a otra desde lo que esta tenía al acabar tantos pasos.
func (c *Carrera) Tras(donde, nombre string, abre *ecdsa.PrivateKey, pasos int) *Carrera {
	return c.tras(donde, nombre, abre, pasos, c.suya)
}

// TrasOtra es como Tras, pero dice que enseña a esa otra IA; nil, a la de siempre. No puede ser.
func (c *Carrera) TrasOtra(ia *aspirantes.Aspirante, donde, nombre string, abre *ecdsa.PrivateKey, pasos int) *Carrera {
	if ia == nil {
		return c.tras(donde, nombre, abre, pasos, nil)
	}
	return c.tras(donde, nombre, abre, pasos, deIA(*ia))
}

func (c *Carrera) tras(donde, nombre string, abre *ecdsa.PrivateKey, pasos int, suya mapa) *Carrera {
	return nueva(donde, nombre, abre, mapa{"parte_de": sobre.ID([]byte("lo de " + c.ID)), "sigue_a": c.ID, "huella": c.huella(pasos)}, suya)
}

// IA es una aspirante de mentira que vale, con un modelo inventado y la receta que sale de sus carreras.
func IA(nombre string) aspirantes.Aspirante {
	a, m := aspirantes.Dentro()[0], mapa{}
	debe(0, json.Unmarshal([]byte(a.Manifiesto), &m))
	modelo := m["modelo"].(mapa)
	modelo["nombre"], modelo["sha256"], modelo["origen"], modelo["bytes"] = nombre, sobre.ID([]byte("los pesos de "+nombre)), "solo-pruebas", 1<<20
	a.Nombre, a.Manifiesto = nombre, string(Linea(m))
	conf, _, _ := ajustes("", debe(crypto.GenerateKey()), nil, deIA(a))
	a.Receta = debe(premios.LeerConf(Linea(conf))).Receta
	return a
}

func deIA(a aspirantes.Aspirante) mapa {
	return mapa{"aspirante": a.ID(), "manifiesto": a.Manifiesto, "final": 3}
}

// SinAtar es como De, desde cero, pero en ella nadie firma lo suyo solo para esa carrera: como en las de antes de esa regla.
func SinAtar(ia aspirantes.Aspirante, donde, nombre string, abre *ecdsa.PrivateKey) *Carrera {
	suya := deIA(ia)
	delete(suya, "final")
	return nueva(donde, nombre, abre, mapa{}, suya)
}

// De crea una carrera que enseña a esa IA. parteDe, como en Nueva.
func De(ia aspirantes.Aspirante, donde, nombre string, abre *ecdsa.PrivateKey, parteDe string) *Carrera {
	mas := mapa{}
	if parteDe != "" {
		mas["parte_de"] = parteDe
	}
	return nueva(donde, nombre, abre, mas, deIA(ia))
}

// Abierta crea una que dice cuándo se abrió, en milésimas. Las demás dicen que se abrieron a la hora de su primer paso: como eso va en sus ajustes, hasta entonces su identificador es otro.
func Abierta(donde, nombre string, abre *ecdsa.PrivateKey, desde int64) *Carrera {
	return nueva(donde, nombre, abre, mapa{}, nil).seAbrio(desde)
}

// TrasAbierta es Tras, diciendo cuándo se abrió.
func (c *Carrera) TrasAbierta(donde, nombre string, abre *ecdsa.PrivateKey, pasos int, desde int64) *Carrera {
	return c.Tras(donde, nombre, abre, pasos).seAbrio(desde)
}

func (c *Carrera) seAbrio(desde int64) *Carrera {
	if c.conf == nil {
		return c
	}
	conf := c.conf
	delete(conf, "id")
	conf["relevo"].(mapa)["desde"] = desde
	conf["id"] = sobre.ID(Linea(conf))
	de := c.Dir
	c.ID, c.Conf, c.conf = conf["id"].(string), Linea(conf), nil
	c.Dir = filepath.Join(c.donde, c.ID)
	if de != c.Dir {
		debe(0, os.Rename(de, c.Dir))
	}
	debe(0, os.WriteFile(filepath.Join(c.Dir, premios.FAjustes), c.Conf, 0o644))
	return c
}

func (c *Carrera) huella(pasos int) string {
	if c.rama != "" && pasos > c.comun {
		return sobre.ID(fmt.Appendf(nil, "%s hasta %d, rama %s", c.ID, pasos, c.rama))
	}
	return sobre.ID(fmt.Appendf(nil, "%s hasta %d", c.ID, pasos))
}

// Tasada crea una de las que dicen en cada apunte cuántas fichas enseña cada aporte.
func Tasada(donde, nombre string, abre *ecdsa.PrivateKey) *Carrera {
	c := nueva(donde, nombre, abre, mapa{"relevo": mapa{"primera": dir(abre), "desde": 1, "sin_repasar": 1}}, nil)
	c.tasada = true
	return c
}

// ajustes de una carrera, con su manifiesto y sus ejercicios. suya es lo que llevan por enseñar a una IA de las que tienen nombre; nil, a la de siempre.
func ajustes(nombre string, abre *ecdsa.PrivateKey, mas, suya mapa) (conf mapa, man, banco []byte) {
	man, banco = []byte(`{"modelo":{}}`), []byte(`{"id":"ej-1"}`+"\n")
	conf = mapa{"nombre": nombre, "azar": strings.Repeat("ab", 32), "banco": sobre.ID(banco), "ejercicios": 1, "origen": "pruebas", "carreras": []string{}, "extras": mapa{}, "formas": mapa{"a": []int{1}},
		"ajustes": mapa{"respuestas": 2, "max_fichas": 1 << 20, "minutos": 5, "repasar_cada": 1 << 40, "atraso": 3}, "relevo": mapa{"primera": dir(abre), "desde": 1}}
	maps.Copy(conf, mas)
	if suya != nil {
		conf["aspirante"], man = suya["aspirante"], []byte(suya["manifiesto"].(string))
		if n, hay := suya["final"]; hay { // cada equipo firma para esta carrera, como en las de verdad
			conf["relevo"].(mapa)["final"] = n
		}
	}
	conf["manifiesto"] = sobre.ID(man)
	conf["id"] = sobre.ID(Linea(conf))
	return conf, man, banco
}

func nueva(donde, nombre string, abre *ecdsa.PrivateKey, mas, suya mapa) *Carrera {
	conf, man, banco := ajustes(nombre, abre, mas, suya)
	id := conf["id"].(string)
	c := &Carrera{ID: id, Dir: filepath.Join(donde, id), Conf: Linea(conf), donde: donde, conf: conf, manda: abre, suya: suya}
	if err := os.MkdirAll(filepath.Join(c.Dir, premios.DRespuestas), 0o755); err != nil {
		panic(err)
	}
	for n, b := range map[string][]byte{premios.FAjustes: c.Conf, premios.FManifiesto: man, premios.FBanco: banco} {
		if err := os.WriteFile(filepath.Join(c.Dir, n), b, 0o644); err != nil {
			panic(err)
		}
	}
	return c
}

// Rama es una copia que a partir de aquí sigue por su cuenta: como si la red se partiera en dos.
func (c *Carrera) Rama(donde string) *Carrera {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := &Carrera{ID: c.ID, Dir: filepath.Join(donde, c.ID), Conf: c.Conf, manda: c.manda, suya: c.suya, abrio: c.abrio, ids: slices.Clone(c.ids), paso: c.paso, numero: c.numero + 1000, ficha: c.ficha + 1_000_000, lineas: slices.Clone(c.lineas),
		rama: fmt.Sprint(c.rama, " ", donde), comun: c.paso}
	if err := os.CopyFS(r.Dir, os.DirFS(c.Dir)); err != nil {
		panic(err)
	}
	return r
}

// RamaDe es una en la que lo de después lo firma otro, sin que nadie le haya dado el mando. No cumple las reglas.
func (c *Carrera) RamaDe(donde string, firma *ecdsa.PrivateKey) *Carrera {
	r := c.Rama(donde)
	r.manda = firma
	return r
}

// Ultimo apunte de la cadena, o el identificador de la carrera si no hay ninguno.
func (c *Carrera) Ultimo() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ultimo()
}

func (c *Carrera) ultimo() string {
	if n := len(c.ids); n > 0 {
		return c.ids[n-1]
	}
	return c.ID
}

func (c *Carrera) apuntar(tipo string, k *ecdsa.PrivateKey, cuerpo mapa) string {
	b := Linea(cuerpo)
	l := append(Linea(debe(sobre.CerrarBytes(k, tipo, b))), '\n')
	f := debe(os.OpenFile(filepath.Join(c.Dir, premios.FApuntes), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644))
	defer f.Close()
	debe(f.Write(l))
	c.lineas, c.ids = append(c.lineas, bytes.TrimSpace(l)), append(c.ids, sobre.ID(b))
	return sobre.ID(b)
}

// Relevo da el mando a otra mesa, a la que votó la gente.
func (c *Carrera) Relevo(ms int64, a *ecdsa.PrivateKey) { c.relevo(ms, a, "") }

// RelevoDePocos se lo da con los votos de casi nadie; RelevoPronto, con los de la gente, pero en los primeros pasos. Aquí los votos no se escriben: lo dice el motivo, y de ahí lo lee Tomada.
func (c *Carrera) RelevoDePocos(ms int64, a *ecdsa.PrivateKey) { c.relevo(ms, a, "pocos") }
func (c *Carrera) RelevoPronto(ms int64, a *ecdsa.PrivateKey)  { c.relevo(ms, a, "pronto") }

// Tomada es lo que diría el programa de la carrera de esos registros (carreras.Tomada): cuándo fue el primero de cada uno, en milésimas, o 0.
func Tomada(r *premios.Registros) (pocos, pronto int64) {
	for _, e := range slices.Backward(r.Cadena) {
		if e.Paso {
			continue
		}
		var s tipos.Sobre
		debe(0, json.Unmarshal(e.Linea, &s))
		var x struct{ Motivo string }
		debe(0, json.Unmarshal(debe(sobre.Abrir(s, s.T)).Cuerpo, &x))
		switch x.Motivo {
		case "pocos":
			pocos = e.Ms
		case "pronto":
			pronto = e.Ms
		}
	}
	return pocos, pronto
}

func (c *Carrera) relevo(ms int64, a *ecdsa.PrivateKey, motivo string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seAbrio(ms)
	c.manda = a
	c.apuntar("enjambre/relevo", a, mapa{"v": 1, "carrera": c.ID, "mandato": 1, "paso": c.paso, "anterior": c.ultimo(), "votos": []any{}, "motivo": motivo, "ms": ms})
}

// Paso cierra uno a esa hora, en milésimas, con esos aportes. echa: a quién deja fuera. Devuelve el apunte y los nombres de los aportes.
func (c *Carrera) Paso(ms int64, fin bool, aportes []Aporte, echa ...*ecdsa.PrivateKey) (string, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seAbrio(ms)
	xs, rs, fs, nombres := []any{}, []any{}, []any{}, []string{}
	for _, a := range aportes {
		c.numero++
		q := dir(a.Quien)
		f := func(n int) []int {
			l := make([]int, n)
			for i := range l {
				c.ficha++
				l[i] = c.ficha
			}
			return l
		}
		b := append(Linea(mapa{"equipo": q, "paso": c.paso, "huecos": []any{mapa{"i": c.numero, "j": c.numero}},
			"respuestas": []any{mapa{"e": "ej-1", "n": []int{1, 0}, "r": []any{mapa{"f": f(a.Fichas - a.Fichas/2), "x": "eog"}, mapa{"f": f(a.Fichas / 2), "x": "eog"}}}}}), '\n')
		id, n := sobre.ID(fmt.Appendf(nil, "%s/%d", c.ID, c.numero)), fmt.Sprintf("%06d-%s-%013d%05d", c.paso, q, ms, c.numero)
		if err := os.WriteFile(filepath.Join(c.Dir, premios.DRespuestas, n+".json"), b, 0o644); err != nil {
			panic(err)
		}
		x := mapa{"id": id, "cuenta": q, "nombre": n + ".sobre", "f": "0x", "paso": c.paso, "js": []int{c.numero}, "mv": 0, "posiciones": 1, "utiles": 1, "ms": ms, "resp": sobre.ID(b), "peso": 1, "factor": 1}
		if c.tasada {
			x["fichas"] = cmp.Or(a.Dice, a.Fichas)
		}
		if c.suya != nil {
			if x["f"] = debe(sobre.FirmarTexto(a.Quien, "rv1/enjambre/aporte\n"+id+"\n"+cmp.Or(c.abrio, c.ID))); a.Firma != nil {
				x["f"] = a.Firma(id)
			}
		}
		xs = append(xs, x)
		if a.Por != nil {
			rs = append(rs, mapa{"de": id, "id": sobre.ID([]byte("repaso de " + id)), "por": dir(a.Por), "f": "0x", "bien": true, "coseno": 1, "razon": 1, "cambiadas": 0, "notas_iguales": 1})
		}
		nombres = append(nombres, n+".sobre")
	}
	for _, k := range echa {
		fs = append(fs, dir(k))
	}
	azar := []any{} // el de lo que entró en el paso anterior
	if c.paso > 0 {
		azar = append(azar, []any{c.paso - 1, sobre.ID(fmt.Appendf(nil, "azar %d", c.paso))})
	}
	c.paso++
	c.abrio = c.apuntar("enjambre/paso", c.manda, mapa{"v": 1, "carrera": c.ID, "mandato": 0, "paso": c.paso - 1, "anterior": c.ultimo(), "ms": ms, "repasos": rs, "fuera": fs, "aportes": xs, "espera": []any{}, "fin": fin,
		"ronda": c.paso - 1, "azar": azar,
		"huella": c.huella(c.paso)})
	return c.abrio, nombres
}

// ServeHTTP contesta como una mesa a quien solo lee.
func (c *Carrera) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch r.URL.Path {
	case "/config":
		w.Write(c.Conf)
	case "/manifiesto.json", "/banco.jsonl":
		http.ServeFile(w, r, filepath.Join(c.Dir, r.URL.Path))
	case "/fichero":
		http.ServeFile(w, r, filepath.Join(c.Dir, filepath.Clean("/"+r.URL.Query().Get("ruta"))))
	case "/apuntes":
		desde, _ := strconv.Atoi(r.URL.Query().Get("desde"))
		if r.URL.Query().Get("solo") == "ids" {
			w.Write(Linea(mapa{"ids": append([]string{}, c.ids[min(desde, len(c.ids)):]...)}))
			return
		}
		l := []json.RawMessage{}
		for _, x := range c.lineas[min(desde, len(c.lineas)):] {
			l = append(l, x)
		}
		w.Write(Linea(mapa{"apuntes": l[:min(len(l), 200)]}))
	default:
		http.NotFound(w, r)
	}
}

// Escritos son los nombres de los ficheros con lo que escribieron los equipos.
func (c *Carrera) Escritos() (l []string) {
	es, _ := os.ReadDir(filepath.Join(c.Dir, premios.DRespuestas))
	for _, e := range es {
		l = append(l, e.Name())
	}
	return l
}
