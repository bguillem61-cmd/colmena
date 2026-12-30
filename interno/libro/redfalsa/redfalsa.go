// Paquete redfalsa: una red completa de mentira (claves, puestos, campaña y banco) para las pruebas
// de las cuentas y de los puestos. Ningún programa publicado lo usa.
package redfalsa

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Clave crea siempre la misma clave para el mismo nombre. Solo para pruebas.
func Clave(nombre string) *ecdsa.PrivateKey {
	h := sha256.Sum256([]byte("clave de prueba " + nombre))
	k, err := crypto.ToECDSA(h[:])
	if err != nil {
		panic(err)
	}
	return k
}

func Dir(k *ecdsa.PrivateKey) common.Address { return crypto.PubkeyToAddress(k.PublicKey) }

type Opciones struct {
	Semilla   string
	Perfil    *perfil.Perfil // por defecto el local
	Genesis   int64          // por defecto, el comienzo de un turno cualquiera
	Intentos  int
	MaxFichas int
	TMil      int   // temperatura de las tareas en milésimas; 1000 si es 0
	Examen    bool  // sin azar: siempre la opción más probable
	MinW      int64 // evidencia a partir de la cual se mira la proporción, en milésimas; 10000 si es 0
	Arbitros  int   // 1 si es 0
	Fin       int64 // 0 = moneda normal
	URL       func(i int) string
}

type Red struct {
	Semilla     string
	Red         perfil.Red
	Campana     tipos.Campana
	Manifiesto  tipos.Manifiesto
	Ejercicios  []tipos.Ejercicio
	FCampana    []byte
	FManifiesto []byte
	FBanco      []byte
	Reglas      *libro.Reglas
	Puestos     [tipos.NumPuestos]*ecdsa.PrivateKey
	Arbitro     *ecdsa.PrivateKey // el primero de Arbitros
	Arbitros    []*ecdsa.PrivateKey
	Empresa     *ecdsa.PrivateKey // cuenta de cobro de la empresa
}

func js(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func Nueva(o Opciones) *Red {
	r := &Red{Semilla: o.Semilla, Empresa: Clave(o.Semilla + "/empresa")}
	for i := range max(o.Arbitros, 1) {
		r.Arbitros = append(r.Arbitros, Clave(fmt.Sprintf("%s/arbitro%d", o.Semilla, i)))
	}
	r.Arbitro = r.Arbitros[0]
	if o.Intentos == 0 {
		o.Intentos = 2
	}
	if o.MaxFichas == 0 {
		o.MaxFichas = 120 // con menos de 48 fichas no se cobra nada
	}
	if o.TMil == 0 {
		o.TMil = 1000
	}
	if o.MinW == 0 {
		o.MinW = 10000
	}
	tipo := "intentos"
	if o.Examen {
		tipo = "examen"
	}
	p := perfil.Perfiles["local"]
	if o.Perfil != nil {
		p = *o.Perfil
	}
	if o.Genesis == 0 {
		o.Genesis = azar.Instante(50_000_000 / p.RondasTurno * p.RondasTurno)
	}
	man := tipos.Manifiesto{V: 1, Motor: "falso", Fin: []int32{1}, Prohibidas: []int32{0},
		Muestreo: tipos.Muestreo{TMil: o.TMil, MinPMil: 100, K: 64},
		Umbrales: tipos.Umbrales{RBien: 80, RMal: 200, MinW: o.MinW, SaltoD: 3000}}
	man.Modelo.Nombre, man.Modelo.Origen = "Modelo de mentira", "pruebas"
	man.Plantilla = tipos.Plantilla{Inicio: []int32{2}, AbreTurno: []int32{105}, CierraTurno: []int32{106}, Sistema: "system\n", Usuario: "user\n", Asistente: "model\n", Entre: "\n"}
	c := tipos.Campana{V: 1, Nombre: "prueba", Tipo: tipo, N: 40, Intentos: o.Intentos, MaxFichas: o.MaxFichas}
	x := HacerTrabajo("ej", 1000, c, man)
	r.FManifiesto, r.FCampana, r.FBanco, c = x.FManifiesto, x.FCampana, x.FBanco, x.Campana
	red := perfil.Red{V: 1, Perfil: p, CadenaID: 31337, Manifiesto: sobre.ID(r.FManifiesto), Campana: sobre.ID(r.FCampana), Azar: "falso:" + o.Semilla}
	red.Contratos.Liquidador = sobre.Dir(Dir(Clave(o.Semilla + "/liquidador")))
	red.Contratos.Fondo = sobre.Dir(Dir(Clave(o.Semilla + "/fondo")))
	red.Contratos.Genesis, red.Contratos.Fin = o.Genesis, o.Fin
	red.CuentasEmpresa = []string{sobre.Dir(Dir(r.Empresa))}
	for _, k := range r.Arbitros {
		red.Arbitros = append(red.Arbitros, sobre.Dir(Dir(k)))
	}
	for i := range r.Puestos {
		r.Puestos[i] = Clave(fmt.Sprintf("%s/puesto%d", o.Semilla, i))
		u := fmt.Sprintf("http://puesto%d.invalid/a%d", i+1, i+1)
		if o.URL != nil {
			u = o.URL(i)
		}
		red.Puestos = append(red.Puestos, perfil.Puesto{Dir: sobre.Dir(Dir(r.Puestos[i])), URL: u})
	}
	r.Red, r.Campana, r.Manifiesto = red, c, man
	var err error
	if r.Reglas, r.Ejercicios, err = libro.Cargar(red, r.FCampana, r.FManifiesto, r.FBanco); err != nil {
		panic(err)
	}
	return r
}

// Trabajo de mentira, con sus ficheros.
type Trabajo struct {
	*libro.Trabajo
	FCampana, FManifiesto, FBanco []byte
}

// HacerTrabajo inventa un banco de c.N ejercicios, que empiezan por ese nombre, y junta con él la campaña y el manifiesto.
func HacerTrabajo(nombre string, factor int64, c tipos.Campana, man tipos.Manifiesto) Trabajo {
	x := Trabajo{FManifiesto: js(man)}
	for i := range c.N {
		x.FBanco = append(append(x.FBanco, js(tipos.Ejercicio{ID: fmt.Sprintf("%s-%03d", nombre, i), Familia: "prueba", Idioma: "es",
			Enunciado: fmt.Sprintf("Suma %d más %d y explica cómo lo haces.", i, i*3), Corrector: "ninguno", Procedencia: map[string]any{"origen": "pruebas"}})...), '\n')
	}
	c.Banco, c.Manifiesto = sobre.ID(x.FBanco), sobre.ID(x.FManifiesto)
	x.FCampana = js(c)
	var err error
	if x.Trabajo, err = libro.CargarTrabajo(sobre.ID(x.FCampana), sobre.ID(x.FManifiesto), factor, x.FCampana, x.FManifiesto, x.FBanco); err != nil {
		panic(err)
	}
	return x
}

// Otro es como el de red.json pero con otro modelo, otros ejercicios y otra escala.
func (r *Red) Otro(nombre string, factor int64) Trabajo {
	c, m := r.Campana, r.Manifiesto
	c.Nombre, c.N, m.Modelo.Nombre, m.Modelo.Sha256 = nombre, 30, "Modelo "+nombre, sobre.ID([]byte("modelo "+nombre))
	return HacerTrabajo(nombre, factor, c, m)
}

// Azar falso: siempre el mismo para la misma ronda, igual que enlace.Falso.
func (r *Red) Azar(ronda uint64) ([32]byte, bool) {
	return sha256.Sum256([]byte("rv1/azar-falso\n" + r.Semilla + "\n" + strconv.FormatUint(ronda, 10))), true
}

// Nodo es un ordenador de mentira con su cuenta de cobro.
type Nodo struct {
	R      *Red
	Nombre string
	K      *ecdsa.PrivateKey
	Cuenta *ecdsa.PrivateKey
	Cual   int // qué trabajo hace, si en un turno hay varios
}

func (r *Red) Nodo(nombre string) *Nodo {
	return &Nodo{R: r, Nombre: nombre, K: Clave(r.Semilla + "/nodo/" + nombre), Cuenta: Clave(r.Semilla + "/cuenta/" + nombre)}
}

func (n *Nodo) Dir() common.Address       { return Dir(n.K) }
func (n *Nodo) DirCuenta() common.Address { return Dir(n.Cuenta) }

func Cerrar(k *ecdsa.PrivateKey, t string, v any) tipos.Sobre {
	s, err := sobre.Cerrar(k, t, v)
	if err != nil {
		panic(err)
	}
	return s
}

func (n *Nodo) Alta(desde uint64, huecos int) tipos.Sobre {
	f, err := sobre.FirmarTexto(n.Cuenta, sobre.TextoCuenta(n.Dir()))
	if err != nil {
		panic(err)
	}
	return Cerrar(n.K, tipos.TNodo, tipos.Nodo{V: 1, Red: n.R.Red.Contratos.Liquidador, Cuenta: sobre.Dir(n.DirCuenta()), FirmaCuenta: f,
		ClaveX: base64.RawURLEncoding.EncodeToString(make([]byte, 32)), Huecos: huecos, Motor: "falso", Clase: "falso", SO: "linux", Desde: desde})
}

// Largo de un intento inventado: siempre el mismo para los mismos datos. Uno de cada 16 es demasiado corto para cobrar,
// pero nunca el primero: todo recibo tiene algo que cobrar.
func (r *Red) Largo(nodo common.Address, turno uint64, j, a int) int {
	h := sha256.Sum256(binary.BigEndian.AppendUint64(append(nodo[:], byte(j), byte(a)), turno))
	x, m := int(binary.BigEndian.Uint32(h[:4])), r.Campana.MaxFichas
	if h[4]%16 == 0 && j+a > 0 {
		return 1 + x%min(47, m)
	}
	return m/2 + 1 + x%(m-m/2)
}

// Hace dice qué trabajo hace este ordenador en un turno.
func (n *Nodo) Hace(turno uint64) *libro.Trabajo {
	l := n.R.Reglas.Vigencia(turno).Trabajos
	return l[min(n.Cual, len(l)-1)]
}

// Trabajo hace un recibo con fichas inventadas pero bien formado. responder, si no es nil, da la respuesta de cada intento.
func (n *Nodo) Trabajo(turno uint64, huecos int, responder func(ej tipos.Ejercicio, j, a int) tipos.Intento) tipos.Recibo {
	r, w := n.R, n.Hace(turno)
	az, _ := r.Azar(r.Reglas.RondaTareas(turno))
	c := tipos.Recibo{V: 1, Red: r.Red.Contratos.Liquidador, Nodo: sobre.Dir(n.Dir()), Turno: turno, Manifiesto: w.SHAManifiesto, Campana: w.SHACampana, Motor: "falso", Clase: "falso"}
	for j := range huecos {
		i, e := w.Ejercicio(r.Reglas.Liquidador, turno, az, n.Dir(), j)
		t := tipos.Tarea{J: j, E: e}
		for a := range w.Campana.Intentos {
			if responder != nil {
				t.R = append(t.R, responder(w.Ejercicios()[i], j, a))
				continue
			}
			f := make([]int32, min(r.Largo(n.Dir(), turno, j, a), w.Campana.MaxFichas))
			for k := range f {
				f[k] = int32(2 + (k*7+j*13+a*31+int(turno%97))%900)
			}
			x := "eog"
			if len(f) == w.Campana.MaxFichas {
				x = "largo"
			}
			t.R = append(t.R, tipos.Intento{F: f, X: x, W: Evidencia(len(f))})
		}
		c.Tareas = append(c.Tareas, t)
	}
	return c
}

func (n *Nodo) Recibo(turno uint64, huecos int) tipos.Sobre {
	return Cerrar(n.K, tipos.TRecibo, n.Trabajo(turno, huecos, nil))
}

// Evidencia que declara un intento inventado de n fichas: la mayor posible.
func Evidencia(n int) int64 { return tipos.MaxEvidencia(n) }

// FichasPara son las que hacen falta para cobrar p puntos con la mayor evidencia posible.
func FichasPara(p int) int { return p + 47 }

// Medida inventa los números de un repaso de n fichas que declaraban w de evidencia. De ellos sale justo ese veredicto.
// La evidencia entera es el doble que la contada por tramos: así se nota quien compare con la que no es.
func Medida(n int, w int64, veredicto string) tipos.Revision {
	lp := make([]byte, n)
	for i := range lp {
		lp[i] = byte(150 + i%50)
	}
	v := tipos.Revision{N: n, SumaM: 10, SumaW: 2 * w, SumaE: w, MaxD: 50, Lp: base64.RawURLEncoding.EncodeToString(lp)}
	switch veredicto {
	case libro.Mal:
		v.SumaM, v.MaxD = 9000, 30000
	case libro.Duda:
		v.Marca = "fin"
	}
	return v
}

// Repaso firma lo que diría de un intento quien obtiene ese veredicto con números que lo sostienen.
func (r *Red) Repaso(k *ecdsa.PrivateKey, tipo string, o *libro.Objeto, tarea, a int, veredicto string) tipos.Sobre {
	t := o.Recibo.Tareas[tarea]
	return r.Repasar(k, tipo, o, tarea, a, veredicto, Medida(int(t.N[a]), t.W[a], veredicto))
}

// Sorteado es el intento de un recibo que toca repasar.
func (r *Red) Sorteado(o *libro.Objeto) libro.Tocado {
	az, _ := r.Azar(r.Reglas.RondaRepaso(o.Turno))
	x, hay := r.Reglas.Toca(az, o, common.Address{})
	if !hay {
		panic("ese recibo no puede cobrar nada: no se repasa")
	}
	return x
}

// Arbitrar firma lo que dice el árbitro del intento sorteado de un recibo.
func (r *Red) Arbitrar(o *libro.Objeto, veredicto string) tipos.Sobre {
	x := r.Sorteado(o)
	return r.Repaso(r.Arbitro, tipos.TArbitraje, o, x.J, x.A, veredicto)
}

// Repasar firma un dictamen (o arbitraje, si firma el árbitro) sobre un intento de un recibo.
func (r *Red) Repasar(k *ecdsa.PrivateKey, tipo string, o *libro.Objeto, tarea, a int, veredicto string, v tipos.Revision) tipos.Sobre {
	return Cerrar(k, tipo, tipos.Dictamen{V: 1, Red: r.Red.Contratos.Liquidador, Nodo: sobre.Dir(Dir(k)), Turno: o.Turno, Recibo: o.ID,
		J: tarea, A: a, Revision: v, Veredicto: veredicto})
}

// ArbitrarDe firma el arbitraje de quien ocupa un puesto, de 1 a 9.
func (r *Red) ArbitrarDe(k *ecdsa.PrivateKey, puesto int, o *libro.Objeto, tarea, a int, veredicto string, v tipos.Revision) tipos.Sobre {
	return Cerrar(k, tipos.TArbitraje, tipos.Dictamen{V: 1, Red: r.Red.Contratos.Liquidador, Nodo: sobre.Dir(Dir(k)), Turno: o.Turno, Recibo: o.ID,
		J: tarea, A: a, Revision: v, Veredicto: veredicto, Puesto: puesto})
}

func (r *Red) Leer(s tipos.Sobre) *libro.Objeto {
	o, err := r.Reglas.Leer(s)
	if err != nil {
		panic(err)
	}
	return o
}

func (r *Red) Acuse(puesto int, t, id string, ms int64) tipos.Sobre {
	return Cerrar(r.Puestos[puesto], tipos.TAcuse, tipos.Acuse{V: 1, Red: r.Red.Contratos.Liquidador, T: t, ID: id, Ms: ms})
}

// Final junta acuses de los puestos indicados (o de los seis primeros) a esa hora.
func (r *Red) Final(s tipos.Sobre, ms int64, puestos ...int) tipos.Final {
	if len(puestos) == 0 {
		puestos = []int{0, 1, 2, 3, 4, 5}
	}
	b, err := sobre.B64.DecodeString(s.C)
	if err != nil {
		panic(err)
	}
	f := tipos.Final{ID: sobre.ID(b), T: s.T}
	for _, p := range puestos {
		f.Acuses = append(f.Acuses, r.Acuse(p, s.T, f.ID, ms))
	}
	return f
}

// Ejercicio que le toca a un ordenador en un hueco, si en ese turno hay un solo trabajo.
func (r *Red) Ejercicio(turno uint64, az [32]byte, nodo common.Address, j int) (int, string) {
	return r.Reglas.Vigencia(turno).Trabajos[0].Ejercicio(r.Reglas.Liquidador, turno, az, nodo, j)
}
