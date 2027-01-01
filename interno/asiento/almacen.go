package asiento

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	bolt "go.etcd.io/bbolt"
)

// Cajones de la base de datos. Todas las claves numéricas van en orden de red para poder recorrerlas.
var (
	bMeta       = []byte("meta")
	bSobres     = []byte("sobres")     // id → tipo, firma y cuerpo exacto comprimido
	bFichas     = []byte("fichas")     // id → registro
	bClaves     = []byte("claves")     // clave única → id al que di acuse
	bMios       = []byte("mios")       // época|orden → id: a qué he dado acuse, por orden
	bFinales    = []byte("finales")    // época|orden → id: finales, por orden en que los supe
	bTurnos     = []byte("turnos")     // turno|tipo|id → nada si lleva mi acuse, 1 si es copiado
	bAltas      = []byte("altas")      // id de cada alta final
	bAzar       = []byte("azar")       // ronda → valor|firma
	bEpocas     = []byte("epocas")     // época → estadoEpoca
	bTextos     = []byte("textos")     // época|datos → resumen comprimido
	bPropuestas = []byte("propuestas") // época|datos → propuesta firmada
	bUsos       = []byte("usos")       // cuenta|época → lo gastado en preguntas en una época pagada
	bPagos      = []byte("pagos")      // cuenta|época → lo que le tocó en una época pagada
	bCargados   = []byte("cargados")   // cuenta + ms → lo que se vio recargado a esa hora
	bVales      = []byte("vales")      // cuenta|id → época|fichas: vales que conozco
	bArbitro    = []byte("arbitro")    // id de recibo → tareaArbitro
	bCuarentena = []byte("cuarentena") // id → caídas
	bDeNodo     = []byte("denodo")     // época|nodo|id de un arbitraje final sobre un trabajo suyo → cuándo (ms)
	bGastos     = []byte("gastos")     // época|cuenta → mensajes|bytes que se han guardado aquí en el sitio propio de esa cuenta
)

var cajones = [][]byte{bMeta, bSobres, bFichas, bClaves, bMios, bFinales, bTurnos, bAltas, bAzar, bEpocas, bTextos, bPropuestas, bUsos, bPagos, bCargados, bVales, bArbitro, bCuarentena, bDeNodo, bGastos}

var letraTipo = map[string]byte{tipos.TNodo: 1, tipos.TRecibo: 2, tipos.TDictamen: 3, tipos.TArbitraje: 4, tipos.TVale: 5}
var tipoLetra = [...]string{"", tipos.TNodo, tipos.TRecibo, tipos.TDictamen, tipos.TArbitraje, tipos.TVale}

// acuseG es un acuse en su mínima expresión: el resto del texto firmado se deduce del objeto.
type acuseG struct {
	P  int    `json:"p"`
	Ms int64  `json:"ms"`
	F  []byte `json:"f"`
	Q  []byte `json:"q,omitempty"` // quién lo firmó, si no es el titular que red.json da a ese puesto
}

// registro es lo que un puesto sabe de un objeto.
type registro struct {
	O      *libro.Objeto `json:"o"`
	Acuses []acuseG      `json:"a,omitempty"` // como mucho uno por puesto, en orden de puesto
	Final  bool          `json:"final,omitempty"`
	Ms     int64         `json:"ms,omitempty"`    // hora a la que se hizo final
	Epoca  uint32        `json:"e"`               // época en la que cuenta
	Orden  uint64        `json:"n,omitempty"`     // lugar en la lista de finales
	Visto  int64         `json:"visto,omitempty"` // ms en que este puesto supo que era final
}

func (g *registro) de(p int) *acuseG {
	for i := range g.Acuses {
		if g.Acuses[i].P == p {
			return &g.Acuses[i]
		}
	}
	return nil
}

type almacen struct {
	db   *bolt.DB
	red  string
	r    *libro.Reglas
	ruta string
}

var (
	errRepetido = errors.New("ya hay otro objeto distinto con la misma clave")
	errNoEsta   = errors.New("no está guardado")
	errNoCuenta = errors.New("este puesto ha cambiado de manos o la hora no es posible: ese acuse no contaría")
)

// sinEsperarDisco solo lo cambian las pruebas automáticas, para no esperar al disco en cada escritura.
var sinEsperarDisco bool

func abrirAlmacen(dir string, r *libro.Reglas, yo common.Address) (*almacen, error) {
	red := r.TextoRed()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("no puedo crear la carpeta del puesto: %w", err)
	}
	ruta := filepath.Join(dir, "puesto.db")
	db, err := bolt.Open(ruta, 0o600, &bolt.Options{Timeout: 5 * time.Second, FreelistType: bolt.FreelistMapType, NoFreelistSync: true})
	if errors.Is(err, bolt.ErrTimeout) {
		return nil, fmt.Errorf("otro programa está usando los datos de este puesto (%s)", ruta)
	}
	if err != nil {
		return nil, fmt.Errorf("no puedo abrir los datos del puesto: %w", err)
	}
	db.MaxBatchDelay = 4 * time.Millisecond
	db.NoSync = sinEsperarDisco
	m := &almacen{db: db, red: red, r: r, ruta: ruta}
	// Unos datos de otra red o de otra silla no sirven: mezclarlos rompería la regla de un acuse por clave.
	dueno := []byte("v1|" + red + "|" + sobre.Dir(yo))
	err = db.Update(func(tx *bolt.Tx) error {
		for _, c := range cajones {
			if _, err := tx.CreateBucketIfNotExists(c); err != nil {
				return err
			}
		}
		b := tx.Bucket(bMeta)
		if v := b.Get([]byte("dueno")); v == nil {
			return b.Put([]byte("dueno"), dueno)
		} else if !bytes.Equal(v, dueno) {
			return errors.New("la carpeta de datos es de otra red o de otro puesto")
		}
		return nil
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return m, nil
}

func (m *almacen) cerrar() error { return m.db.Close() }

// RedDe dice de qué red son los datos de un puesto guardados en una carpeta. Vacío si no hay ninguno.
func RedDe(dir string) (red string, err error) {
	ruta := filepath.Join(dir, "puesto.db")
	if _, err := os.Stat(ruta); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	db, err := bolt.Open(ruta, 0o600, &bolt.Options{ReadOnly: true, Timeout: 2 * time.Second})
	if err != nil {
		return "", fmt.Errorf("no puedo mirar de qué red son los datos de %s: %w", dir, err)
	}
	defer db.Close()
	err = db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket(bMeta); b != nil {
			if p := strings.Split(string(b.Get([]byte("dueno"))), "|"); len(p) == 3 {
				red = p[1]
			}
		}
		return nil
	})
	return red, err
}

// --- Utilidades de claves ---

func n32(n uint32) []byte { return binary.BigEndian.AppendUint32(nil, n) }
func n64(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }

func idBytes(id string) []byte {
	b, err := hex.DecodeString(id)
	if err != nil || len(b) != 32 {
		return []byte("?") // nunca coincide con un id de verdad
	}
	return b
}

func junta(p ...[]byte) []byte { return bytes.Join(p, nil) }

func leerJSON(tx *bolt.Tx, cajon, clave []byte, v any) (bool, error) {
	b := tx.Bucket(cajon).Get(clave)
	if b == nil {
		return false, nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, fmt.Errorf("dato dañado en %s: %w", cajon, err)
	}
	return true, nil
}

// leerFicha lee un registro. A los recibos que guardó un programa de antes de las vigencias les falta con qué se hicieron: entonces solo
// se admitía lo de red.json.
func (m *almacen) leerFicha(tx *bolt.Tx, clave []byte, g *registro) (bool, error) {
	hay, err := leerJSON(tx, bFichas, clave, g)
	if g.O != nil && g.O.Recibo != nil && g.O.Recibo.Malo == "" && g.O.Recibo.Campana == "" {
		g.O.Recibo.Campana, g.O.Recibo.Manifiesto = m.r.Red.Campana, m.r.Red.Manifiesto
	}
	return hay, err
}

func ponerJSON(tx *bolt.Tx, cajon, clave []byte, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return tx.Bucket(cajon).Put(clave, b)
}

// --- Compresión. El cuerpo firmado se recupera byte a byte. ---

var compresores = sync.Pool{New: func() any { w, _ := flate.NewWriter(io.Discard, 4); return w }}

func comprimir(prefijo, b []byte) []byte {
	var o bytes.Buffer
	o.Grow(len(prefijo) + len(b)/2 + 64)
	o.Write(prefijo)
	w := compresores.Get().(*flate.Writer)
	defer compresores.Put(w)
	w.Reset(&o)
	w.Write(b)
	w.Close()
	return o.Bytes()
}

func descomprimir(b []byte) ([]byte, error) {
	return io.ReadAll(flate.NewReader(bytes.NewReader(b)))
}

func empaquetar(s tipos.Sobre) ([]byte, error) {
	l := letraTipo[s.T]
	c, err := sobre.B64.DecodeString(s.C)
	if err != nil || l == 0 || len(s.F) != 132 {
		return nil, errors.New("sobre que no se puede guardar")
	}
	f, err := hex.DecodeString(s.F[2:])
	if err != nil {
		return nil, err
	}
	return comprimir(append([]byte{l}, f...), c), nil
}

func desempaquetar(b []byte) (tipos.Sobre, error) {
	if len(b) < 66 || b[0] == 0 || int(b[0]) >= len(tipoLetra) {
		return tipos.Sobre{}, errors.New("sobre dañado en el disco")
	}
	c, err := descomprimir(b[66:])
	if err != nil {
		return tipos.Sobre{}, fmt.Errorf("sobre dañado en el disco: %w", err)
	}
	return tipos.Sobre{T: tipoLetra[b[0]], C: sobre.B64.EncodeToString(c), F: "0x" + hex.EncodeToString(b[1:66])}, nil
}

// acuse vuelve a escribir el sobre exacto de un acuse a partir de lo guardado.
func (m *almacen) acuse(o *libro.Objeto, g acuseG) tipos.Sobre {
	b, _ := json.Marshal(tipos.Acuse{V: 1, Red: m.red, T: o.Tipo, ID: o.ID, Ms: g.Ms})
	return tipos.Sobre{T: tipos.TAcuse, C: sobre.B64.EncodeToString(b), F: "0x" + hex.EncodeToString(g.F)}
}

func (m *almacen) guardable(a libro.Acuse) (acuseG, error) {
	f, err := hex.DecodeString(strings.TrimPrefix(a.S.F, "0x"))
	if err != nil || len(f) != 65 {
		return acuseG{}, errors.New("acuse con firma ilegible")
	}
	g := acuseG{P: a.Puesto, Ms: a.Ms, F: f}
	if a.Quien != m.r.Primero(a.Puesto) {
		g.Q = a.Quien.Bytes()
	}
	return g, nil
}

// quien firmó un acuse guardado.
func (m *almacen) quien(g acuseG) common.Address {
	if len(g.Q) == common.AddressLength {
		return common.BytesToAddress(g.Q)
	}
	return m.r.Primero(g.P)
}

// --- Objetos ---

func (m *almacen) registro(id string) (*registro, error) {
	var g registro
	var hay bool
	err := m.db.View(func(tx *bolt.Tx) (err error) {
		hay, err = m.leerFicha(tx, idBytes(id), &g)
		return err
	})
	if err != nil {
		return nil, err
	}
	if !hay {
		return nil, errNoEsta
	}
	return &g, nil
}

func (m *almacen) sobre(id string) (tipos.Sobre, error) {
	var b []byte
	m.db.View(func(tx *bolt.Tx) error {
		b = bytes.Clone(tx.Bucket(bSobres).Get(idBytes(id)))
		return nil
	})
	if b == nil {
		return tipos.Sobre{}, errNoEsta
	}
	return desempaquetar(b)
}

// final arma el documento público de un objeto con todos los acuses conocidos.
func (m *almacen) final(g *registro) tipos.Final {
	f := tipos.Final{ID: g.O.ID, T: g.O.Tipo}
	for _, x := range g.Acuses {
		f.Acuses = append(f.Acuses, m.acuse(g.O, x))
	}
	return f
}

// poner junta acuses en un registro con las mismas reglas que Reglas.Juntar: los que no cuentan ni entran ni
// siguen dentro. Dice si ha cambiado algo.
func (m *almacen) poner(g *registro, nuevos []acuseG) bool {
	cambia := m.sanear(g)
	for _, n := range nuevos {
		if !m.cuenta(g.O, n) {
			continue
		}
		v := g.de(n.P)
		switch {
		case v == nil:
			g.Acuses = append(g.Acuses, n)
			cambia = true
		case n.Ms < v.Ms || n.Ms == v.Ms && bytes.Compare(n.F, v.F) < 0:
			*v = n
			cambia = true
		}
	}
	sort.Slice(g.Acuses, func(i, j int) bool { return g.Acuses[i].P < g.Acuses[j].P })
	return cambia
}

func (m *almacen) acuses(g *registro) *libro.Acuses {
	var l libro.Acuses
	for _, x := range g.Acuses {
		l[x.P] = m.leido(g.O, x)
	}
	return &l
}

func (m *almacen) leido(o *libro.Objeto, x acuseG) *libro.Acuse {
	return &libro.Acuse{Puesto: x.P, Quien: m.quien(x), Tipo: o.Tipo, ID: o.ID, Ms: x.Ms}
}

// cuenta dice si un acuse vale para un objeto: a una hora posible y de quien ocupaba entonces ese puesto.
func (m *almacen) cuenta(o *libro.Objeto, x acuseG) bool { return m.r.Cuenta(o, m.leido(o, x)) }

// sanear quita los acuses que no cuentan. Pasa cuando se sabe, un poco después, que un puesto ha cambiado de
// manos: lo que firmó desde entonces su dueño anterior no vale.
func (m *almacen) sanear(g *registro) bool {
	n := len(g.Acuses)
	g.Acuses = slices.DeleteFunc(g.Acuses, func(x acuseG) bool { return !m.cuenta(g.O, x) })
	return len(g.Acuses) < n
}

// asentar actualiza si es final y en qué lista está. Devuelve true la primera vez que es final.
func (m *almacen) asentar(tx *bolt.Tx, g *registro, ahora int64) (bool, error) {
	ms, final := m.r.MsFinal(g.O, m.acuses(g))
	if !final {
		if !g.Final {
			return false, nil
		}
		// Los acuses solo se añaden o se adelantan: deja de ser final únicamente si sanear ha quitado alguno.
		if err := tx.Bucket(bFinales).Delete(junta(n32(g.Epoca), n64(g.Orden))); err != nil {
			return false, err
		}
		if g.O.Tipo == tipos.TNodo {
			if err := tx.Bucket(bAltas).Delete(idBytes(g.O.ID)); err != nil {
				return false, err
			}
		}
		g.Final, g.Ms, g.Orden, g.Visto = false, 0, 0, 0
		return false, nil
	}
	e, _ := m.r.EpocaDe(g.O) // un alta anterior al comienzo se apunta en la época 0
	primera := !g.Final
	b := tx.Bucket(bFinales)
	if !primera && e != g.Epoca {
		if err := b.Delete(junta(n32(g.Epoca), n64(g.Orden))); err != nil {
			return false, err
		}
	}
	if primera || e != g.Epoca {
		n, err := b.NextSequence()
		if err != nil {
			return false, err
		}
		g.Orden, g.Epoca = n, e
		if err := b.Put(junta(n32(e), n64(n)), idBytes(g.O.ID)); err != nil {
			return false, err
		}
	}
	if primera && g.O.Tipo == tipos.TArbitraje {
		var rec registro
		if hay, err := m.leerFicha(tx, idBytes(g.O.Dictamen.Recibo), &rec); err != nil {
			return false, err
		} else if hay {
			if err := tx.Bucket(bDeNodo).Put(junta(n32(e), rec.O.Quien[:], idBytes(g.O.ID)), n64(uint64(ahora))); err != nil {
				return false, err
			}
		}
	}
	if primera {
		g.Visto = ahora
		if g.O.Tipo == tipos.TNodo {
			if err := tx.Bucket(bAltas).Put(idBytes(g.O.ID), []byte{}); err != nil {
				return false, err
			}
		}
	}
	g.Final, g.Ms = true, ms
	return primera, nil
}

// guardarMio guarda un objeto junto con mi acuse, de una sola vez y en el disco antes de contestar. Si
// ya le había dado acuse devuelve el de entonces. a es la cuenta en cuyo sitio se guarda; vacía, en el de la gente nueva.
func (m *almacen) guardarMio(o *libro.Objeto, s tipos.Sobre, nuevo acuseG, epoca uint32, ahora int64, a common.Address) (acuseG, bool, error) {
	paquete, err := empaquetar(s)
	if err != nil {
		return acuseG{}, false, err
	}
	id := idBytes(o.ID)
	var vale acuseG
	var primera bool
	err = m.db.Batch(func(tx *bolt.Tx) error {
		vale, primera = acuseG{}, false
		cl := tx.Bucket(bClaves)
		if v := cl.Get([]byte(o.Clave)); v != nil && !bytes.Equal(v, id) {
			return errRepetido
		}
		g := registro{O: o, Epoca: epoca}
		hay, err := m.leerFicha(tx, id, &g)
		if err != nil {
			return err
		}
		m.sanear(&g)
		if v := g.de(nuevo.P); v != nil {
			vale = *v
			return nil
		}
		if !m.poner(&g, []acuseG{nuevo}) {
			return errNoCuenta
		}
		if primera, err = m.asentar(tx, &g, ahora); err != nil {
			return err
		}
		if !hay {
			if err := tx.Bucket(bSobres).Put(id, paquete); err != nil {
				return err
			}
		}
		if err := cl.Put([]byte(o.Clave), id); err != nil {
			return err
		}
		b := tx.Bucket(bMios)
		n, err := b.NextSequence()
		if err != nil {
			return err
		}
		if err := b.Put(junta(n32(epoca), n64(n)), id); err != nil {
			return err
		}
		if err := tx.Bucket(bTurnos).Put(junta(n64(o.Turno), []byte{letraTipo[o.Tipo]}, id), []byte{}); err != nil {
			return err
		}
		if o.Tipo == tipos.TVale {
			if err := tx.Bucket(bVales).Put(junta(o.Quien[:], id), junta(n32(epoca), n64(uint64(o.Vale.Fichas)))); err != nil {
				return err
			}
		}
		if a != (common.Address{}) {
			k := junta(n32(epoca), a[:])
			n, by := leerGasto(tx.Bucket(bGastos).Get(k))
			if err := tx.Bucket(bGastos).Put(k, junta(n64(uint64(n+1)), n64(uint64(by+ocupa(s))))); err != nil {
				return err
			}
		}
		vale = nuevo
		return ponerJSON(tx, bFichas, id, &g)
	})
	return vale, primera, err
}

// ocupa son los bytes que gasta en el disco un mensaje, contando lo que se guarda además del cuerpo.
func ocupa(s tipos.Sobre) int64 { return int64(len(s.C)/4*3) + porGuardado }

func leerGasto(v []byte) (n, bytes int64) {
	if len(v) != 16 {
		return 0, 0
	}
	return int64(binary.BigEndian.Uint64(v)), int64(binary.BigEndian.Uint64(v[8:]))
}

// gastadoPorTodos son los mensajes de una época que se guardaron aquí en el sitio propio de alguna cuenta.
func (m *almacen) gastadoPorTodos(e uint32) (todos int64) {
	m.db.View(func(tx *bolt.Tx) error {
		c, p := tx.Bucket(bGastos).Cursor(), n32(e)
		for k, v := c.Seek(p); bytes.HasPrefix(k, p); k, v = c.Next() {
			n, _ := leerGasto(v)
			todos += n
		}
		return nil
	})
	return todos
}

// gastado es lo que lleva guardado aquí una cuenta en su propio sitio, de una época.
func (m *almacen) gastado(e uint32, cuenta common.Address) (n, bytes int64) {
	m.db.View(func(tx *bolt.Tx) error {
		n, bytes = leerGasto(tx.Bucket(bGastos).Get(junta(n32(e), cuenta[:])))
		return nil
	})
	return n, bytes
}

// juntar añade acuses de otros puestos. o y s solo hacen falta si el objeto no estaba. Devuelve el
// registro resultante y si acaba de hacerse final.
func (m *almacen) juntar(id string, o *libro.Objeto, s tipos.Sobre, nuevos []acuseG, ahora int64) (*registro, bool, error) {
	var paquete []byte
	if o != nil {
		var err error
		if paquete, err = empaquetar(s); err != nil {
			return nil, false, err
		}
	}
	k := idBytes(id)
	var g registro
	var primera bool
	err := m.db.Batch(func(tx *bolt.Tx) error {
		g, primera = registro{}, false
		hay, err := m.leerFicha(tx, k, &g)
		if err != nil {
			return err
		}
		if !hay {
			if o == nil {
				return errNoEsta
			}
			g.O = o
			if err := tx.Bucket(bSobres).Put(k, paquete); err != nil {
				return err
			}
			if err := tx.Bucket(bTurnos).Put(junta(n64(o.Turno), []byte{letraTipo[o.Tipo]}, k), []byte{1}); err != nil {
				return err
			}
			// Si para mí esa clave estaba libre, ya no daré acuse a otro objeto distinto.
			if cl := tx.Bucket(bClaves); cl.Get([]byte(o.Clave)) == nil {
				if err := cl.Put([]byte(o.Clave), k); err != nil {
					return err
				}
			}
			if o.Tipo == tipos.TVale { // aceptado por otros: también gasta el crédito de quien lo firmó
				e, _ := m.r.EpocaDe(o)
				if err := tx.Bucket(bVales).Put(junta(o.Quien[:], k), junta(n32(e), n64(uint64(o.Vale.Fichas)))); err != nil {
					return err
				}
			}
		}
		if !m.poner(&g, nuevos) && hay {
			return nil
		}
		if primera, err = m.asentar(tx, &g, ahora); err != nil {
			return err
		}
		return ponerJSON(tx, bFichas, k, &g)
	})
	if err != nil {
		return nil, false, err
	}
	return &g, primera, nil
}

// arbitrajesDe da los arbitrajes finales de una época sobre los trabajos de un ordenador, desde una hora (ms).
func (m *almacen) arbitrajesDe(e uint32, nodo common.Address, desde int64, max int) (ids []string) {
	m.db.View(func(tx *bolt.Tx) error {
		c, p := tx.Bucket(bDeNodo).Cursor(), junta(n32(e), nodo[:])
		for k, v := c.Seek(p); bytes.HasPrefix(k, p) && len(ids) < max; k, v = c.Next() {
			if int64(binary.BigEndian.Uint64(v)) >= desde {
				ids = append(ids, hex.EncodeToString(k[len(p):]))
			}
		}
		return nil
	})
	return ids
}

func (m *almacen) ocupada(clave, id string) bool {
	var otra bool
	m.db.View(func(tx *bolt.Tx) error {
		v := tx.Bucket(bClaves).Get([]byte(clave))
		otra = v != nil && !bytes.Equal(v, idBytes(id))
		return nil
	})
	return otra
}

// lista recorre un cajón época|orden desde un lugar.
func (m *almacen) lista(cajon []byte, e uint32, desde uint64, max int) (ids []string, sigue uint64) {
	sigue = desde
	m.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(cajon).Cursor()
		p := n32(e)
		for k, v := c.Seek(junta(p, n64(desde+1))); k != nil && bytes.HasPrefix(k, p) && len(ids) < max; k, v = c.Next() {
			ids = append(ids, hex.EncodeToString(v))
			sigue = binary.BigEndian.Uint64(k[4:])
		}
		return nil
	})
	return ids, sigue
}

// registros lee varios de una vez. Los que faltan no salen.
func (m *almacen) registros(ids []string) (map[string]*registro, error) {
	r := make(map[string]*registro, len(ids))
	for len(ids) > 0 {
		n := min(len(ids), 2000) // lecturas cortas: no impiden reutilizar el disco
		err := m.db.View(func(tx *bolt.Tx) error {
			for _, id := range ids[:n] {
				var g registro
				hay, err := m.leerFicha(tx, idBytes(id), &g)
				if err != nil {
					return err
				}
				if hay {
					r[id] = &g
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		ids = ids[n:]
	}
	return r, nil
}

// delTurno devuelve los ids de un tipo en un turno: solo los que llevan mi acuse o también los copiados.
func (m *almacen) delTurno(t uint64, tipo string, copiados bool) (ids []string) {
	m.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bTurnos).Cursor()
		p := junta(n64(t), []byte{letraTipo[tipo]})
		for k, v := c.Seek(p); k != nil && bytes.HasPrefix(k, p); k, v = c.Next() {
			if copiados || len(v) == 0 {
				ids = append(ids, hex.EncodeToString(k[len(p):]))
			}
		}
		return nil
	})
	return ids
}

// leerAltas carga las altas finales, sin las que ya no valían al empezar el turno desde. No más de las que caben (0 = todas), y dice cuántas se quedan fuera. En el disco están todas, también las de hace años: las viejas se
// quitan sobre la marcha, o una red con unos años no cabría aunque le sobrara sitio.
func (m *almacen) leerAltas(caben int, desde uint64) (a *libro.Altas, fuera int, err error) {
	a = libro.NuevasAltas()
	lleno := false
	err = m.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bAltas).ForEach(func(k, _ []byte) error {
			if caben > 0 && a.Cuantas() >= caben {
				if !lleno {
					lleno = a.Olvidar(desde) <= caben/20 // casi todas valen todavía: no se gana nada volviendo a mirar
				}
				if a.Cuantas() >= caben {
					fuera++
					return nil
				}
			}
			var g registro
			hay, err := m.leerFicha(tx, k, &g)
			if err != nil {
				return err
			}
			if hay {
				a.Poner(g.O)
			}
			return nil
		})
	})
	a.Olvidar(desde)
	return a, fuera, err
}

// --- Azar ---

func (m *almacen) azar(ronda uint64) ([32]byte, bool) {
	var v [32]byte
	var hay bool
	m.db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket(bAzar).Get(n64(ronda)); len(b) >= 32 {
			copy(v[:], b)
			hay = true
		}
		return nil
	})
	return v, hay
}

func (m *almacen) ponerAzar(ronda uint64, v [32]byte, firma []byte) error {
	return m.db.Batch(func(tx *bolt.Tx) error { return tx.Bucket(bAzar).Put(n64(ronda), junta(v[:], firma)) })
}

// --- Épocas ---

// Estados de una época.
const (
	eSinInforme = "sin_informe"
	ePublicada  = "publicada"
	ePagada     = "pagada"
	eSaltada    = "saltada"
)

// estadoEpoca es lo que este puesto recuerda de una época cerrada, también cuando ya ha borrado sus mensajes.
type estadoEpoca struct {
	Estado  string `json:"estado,omitempty"`
	Puntos  int64  `json:"puntos"`          // U: lo necesita la época siguiente
	Datos   string `json:"datos,omitempty"` // resumen publicado
	U       string `json:"u,omitempty"`
	Cuentas int    `json:"cuentas,omitempty"`
	Tareas  int    `json:"tareas,omitempty"`
	Motivo  string `json:"motivo,omitempty"`
	Ms      int64  `json:"ms,omitempty"`      // cuándo cambió de estado
	Pagos   int    `json:"pagos,omitempty"`   // cuentas de elegirCobros que ya han cobrado, contando desde la primera
	Cobrada bool   `json:"cobrada,omitempty"` // todas han cobrado
	Borrada bool   `json:"borrada,omitempty"` // sus mensajes ya no están aquí
	// Entregada: los puestos ya han hecho su parte, aunque quede quien tiene que cobrar por su cuenta
	Entregada bool `json:"entregada,omitempty"`
	Minimo    bool `json:"minimo,omitempty"` // se cerró sin pagar a nadie
	// SinPuntos: no cobró nadie, o solo quien enseña al modelo. De ella no sale quién repasa.
	SinPuntos bool `json:"sin_puntos,omitempty"`
	// Ensenar es la parte de la semana que se paga por enseñar al modelo
	Ensenar *EnsenarVista `json:"ensenar,omitempty"`
	// Comprobado: de cada 100 puntos que se podían cobrar, cuántos son de trabajos que alguien repitió
	Comprobado *int `json:"comprobado,omitempty"`
	Intentos   int  `json:"intentos,omitempty"` // intentos en los que este puesto ha querido cerrarla y no se ha cerrado
	Manos      int  `json:"manos,omitempty"`    // cambios de titular que había al contarlos: si hay más, se cuentan otra vez desde cero
	// Vetos que se le conocen, y cuándo se supo del último
	Vetos  uint32 `json:"vetos,omitempty"`
	VetoMs int64  `json:"veto_ms,omitempty"`
	// SinEsperar: sigue sin cerrar, pero saber quién repasa ya no depende de ella: no paga a nadie, o se ha insistido 60 DIA
	SinEsperar bool `json:"sin_esperar,omitempty"`
}

func (s estadoEpoca) entregada() bool { return s.Entregada || s.Cobrada }

func (m *almacen) epoca(e uint32) (s estadoEpoca, hay bool, err error) {
	err = m.db.View(func(tx *bolt.Tx) (err error) {
		hay, err = leerJSON(tx, bEpocas, n32(e), &s)
		return err
	})
	return s, hay, err
}

func (m *almacen) cambiarEpoca(e uint32, f func(*estadoEpoca)) error {
	return m.db.Update(func(tx *bolt.Tx) error {
		var s estadoEpoca
		if _, err := leerJSON(tx, bEpocas, n32(e), &s); err != nil {
			return err
		}
		f(&s)
		return ponerJSON(tx, bEpocas, n32(e), &s)
	})
}

func (m *almacen) ponerTexto(e uint32, datos [32]byte, texto []byte) error {
	b := comprimir(nil, texto)
	return m.db.Update(func(tx *bolt.Tx) error {
		k := junta(n32(e), datos[:])
		if libro.EsCola(texto) && tx.Bucket(bTextos).Get(k) != nil {
			return nil // ya están, y quizá enteras
		}
		return tx.Bucket(bTextos).Put(k, b)
	})
}

// tieneTexto dice si están, sin abrirlas.
func (m *almacen) tieneTexto(e uint32, datos []byte) (hay bool) {
	m.db.View(func(tx *bolt.Tx) error { hay = tx.Bucket(bTextos).Get(junta(n32(e), datos)) != nil; return nil })
	return hay
}

func (m *almacen) texto(e uint32, datos []byte) ([]byte, bool) {
	var b []byte
	m.db.View(func(tx *bolt.Tx) error {
		b = bytes.Clone(tx.Bucket(bTextos).Get(junta(n32(e), datos)))
		return nil
	})
	if b == nil {
		return nil, false
	}
	t, err := descomprimir(b)
	return t, err == nil
}

func (m *almacen) ponerPropuesta(e uint32, datos [32]byte, s tipos.Sobre) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	b = comprimir(nil, b)
	return m.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bPropuestas).Put(junta(n32(e), datos[:]), b) })
}

func (m *almacen) propuesta(e uint32, datos []byte) (s tipos.Sobre, hay bool) {
	m.db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket(bPropuestas).Get(junta(n32(e), datos)); b != nil {
			if t, err := descomprimir(b); err == nil {
				hay = json.Unmarshal(t, &s) == nil
			}
		}
		return nil
	})
	return s, hay
}

// --- Lo gastado en preguntas ---

func (m *almacen) ponerUsos(e uint32, l []libro.Usado) error {
	return m.db.Update(func(tx *bolt.Tx) error {
		for _, u := range l {
			if err := tx.Bucket(bUsos).Put(junta(u.Cuenta[:], n32(e)), u.Uso.Bytes()); err != nil {
				return err
			}
		}
		return nil
	})
}

// usadoAntes suma lo que gastó una cuenta en épocas pagadas anteriores a e.
func (m *almacen) usadoAntes(c common.Address, e uint32) *big.Int {
	s := new(big.Int)
	m.db.View(func(tx *bolt.Tx) error {
		k := tx.Bucket(bUsos).Cursor()
		for q, v := k.Seek(c[:]); q != nil && bytes.HasPrefix(q, c[:]); q, v = k.Next() {
			if binary.BigEndian.Uint32(q[20:]) < e {
				s.Add(s, new(big.Int).SetBytes(v))
			}
		}
		return nil
	})
	return s
}

// valesPendientes suma los vales de una cuenta que conozco, míos o copiados, y que aún no se han cobrado.
func (m *almacen) valesPendientes(c common.Address) *big.Int {
	var fichas int64
	m.db.View(func(tx *bolt.Tx) error {
		k := tx.Bucket(bVales).Cursor()
		for q, v := k.Seek(c[:]); q != nil && bytes.HasPrefix(q, c[:]); q, v = k.Next() {
			var s estadoEpoca
			if _, err := leerJSON(tx, bEpocas, v[:4], &s); err != nil {
				return err
			}
			if s.Estado == "" || s.Estado == ePublicada {
				fichas += int64(binary.BigEndian.Uint64(v[4:]))
			}
		}
		return nil
	})
	return new(big.Int).Mul(big.NewInt(fichas), libro.WeiPorFicha)
}

// datosDe lista los resúmenes guardados de una época.
func (m *almacen) datosDe(e uint32) (l [][]byte) {
	m.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bTextos).Cursor()
		p := n32(e)
		for k, _ := c.Seek(p); k != nil && bytes.HasPrefix(k, p); k, _ = c.Next() {
			l = append(l, bytes.Clone(k[4:]))
		}
		return nil
	})
	return l
}

func (m *almacen) contador(que string) (n uint64, err error) {
	err = m.db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket(bMeta).Get([]byte(que)); len(b) == 8 {
			n = binary.BigEndian.Uint64(b)
		}
		return nil
	})
	return n, err
}

func (m *almacen) ponerContador(que string, n uint64) error {
	return m.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bMeta).Put([]byte(que), n64(n)) })
}

// verCargado recuerda cuándo se vio cada cantidad nueva recargada por una cuenta. En la cadena solo crece.
func (m *almacen) verCargado(c common.Address, ms int64, n *big.Int) error {
	return m.db.Batch(func(tx *bolt.Tx) error {
		if cargadoEn(tx, c, math.MaxInt64).Cmp(n) >= 0 {
			return nil
		}
		return tx.Bucket(bCargados).Put(junta(c[:], n64(uint64(ms))), n.Bytes())
	})
}

// cargadoVisto es lo más que se sabía recargado antes de esa hora. Lo visto después no desmiente a nadie.
func (m *almacen) cargadoVisto(c common.Address, antes int64) *big.Int {
	n := new(big.Int)
	m.db.View(func(tx *bolt.Tx) error { n = cargadoEn(tx, c, antes); return nil })
	return n
}

func cargadoEn(tx *bolt.Tx, c common.Address, antes int64) *big.Int {
	n := new(big.Int)
	k := tx.Bucket(bCargados).Cursor()
	for q, v := k.Seek(c[:]); bytes.HasPrefix(q, c[:]); q, v = k.Next() {
		if len(q) != len(c)+8 || int64(binary.BigEndian.Uint64(q[len(c):])) >= antes {
			continue
		}
		if x := new(big.Int).SetBytes(v); x.Cmp(n) > 0 {
			n = x
		}
	}
	return n
}
