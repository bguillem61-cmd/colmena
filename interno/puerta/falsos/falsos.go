//go:build pruebas

package falsos

import (
	"compress/gzip"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cifrado"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Reloj que puede ir más deprisa que el de verdad: así un turno de 6 s dura décimas.
type Reloj struct {
	real, falso time.Time
	Veces       float64
}

func NuevoReloj(veces float64) *Reloj {
	n := time.Now()
	return &Reloj{real: n, falso: n, Veces: veces}
}

func (r *Reloj) Ahora() time.Time {
	return r.falso.Add(time.Duration(float64(time.Since(r.real)) * r.Veces))
}

func (r *Reloj) Espera(d time.Duration) <-chan time.Time {
	return time.After(time.Duration(float64(d) / r.Veces))
}

// Red completa de mentira: claves, puestos, ficheros y un equipo que contesta.
type Red struct {
	Red         perfil.Red
	Reglas      *libro.Reglas
	Ejercicios  []tipos.Ejercicio
	Campana     tipos.Campana
	Manifiesto  tipos.Manifiesto
	Ficheros    [][]byte
	Azar        *enlace.Falso
	Fuente      azar.Fuente // la que usan los puestos; normalmente, la misma
	Reloj       *Reloj
	Puestos     [tipos.NumPuestos]*Puesto
	Contestador *ecdsa.PrivateKey
	X           *ecdh.PrivateKey

	cargado   recargado
	puestosMu sync.Mutex // para CambiarPuesto con la red en marcha
}

func Clave() *ecdsa.PrivateKey {
	k, err := crypto.GenerateKey()
	if err != nil {
		panic(err)
	}
	return k
}

func Dir(k *ecdsa.PrivateKey) string { return sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)) }

func js(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// NuevaRed prepara una red local con el modelo de mentira.
func NuevaRed(veces float64, rondasTurno uint64, intentos, maxFichas int) *Red {
	return NuevaRedCon(nil, nil, veces, rondasTurno, intentos, maxFichas)
}

// NuevaRedCon permite usar un modelo de verdad (los bytes de su manifiesto) y el azar de verdad.
func NuevaRedCon(manifiesto []byte, fuente azar.Fuente, veces float64, rondasTurno uint64, intentos, maxFichas int) *Red {
	r := &Red{Reloj: NuevoReloj(veces), Contestador: Clave()}
	r.X, _ = cifrado.NuevaClave()
	man := tipos.Manifiesto{V: 1, Motor: "falso", Fin: []int32{1}, Prohibidas: []int32{0},
		Muestreo: tipos.Muestreo{TMil: 1000, MinPMil: 100, K: 64},
		Umbrales: tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}}
	man.Modelo.Nombre, man.Modelo.Origen, man.Modelo.Sha256 = "Modelo de mentira", "pruebas", strings.Repeat("0", 64)
	man.Plantilla = tipos.Plantilla{Inicio: []int32{2}, AbreTurno: []int32{105}, CierraTurno: []int32{106}, Sistema: "system\n", Usuario: "user\n", Asistente: "model\n", Entre: "\n"}
	bm := js(man)
	if manifiesto != nil {
		if man = (tipos.Manifiesto{}); json.Unmarshal(manifiesto, &man) != nil {
			panic("manifiesto ilegible")
		}
		bm = manifiesto
	}
	var banco strings.Builder
	for i := range 50 {
		banco.Write(js(tipos.Ejercicio{ID: fmt.Sprintf("ej-%03d", i), Familia: "prueba", Idioma: "es", Enunciado: fmt.Sprintf("Suma %d más %d y explica cómo lo haces.", i, i*3), Corrector: "ninguno", Procedencia: map[string]any{"origen": "pruebas"}}))
		banco.WriteString("\n")
	}
	bb := []byte(banco.String())
	c := tipos.Campana{V: 1, Nombre: "prueba", Tipo: "intentos", Banco: sobre.ID(bb), N: 50, Intentos: intentos, MaxFichas: maxFichas, Manifiesto: sobre.ID(bm)}
	bc := js(c)
	p := perfil.Perfiles["local"]
	p.RondasTurno = rondasTurno
	red := perfil.Red{V: 1, Perfil: p, CadenaID: 42161, Manifiesto: sobre.ID(bm), Campana: sobre.ID(bc), Azar: "falso:prueba"}
	red.Contratos.Liquidador, red.Contratos.Fondo = Dir(Clave()), Dir(Clave())
	red.Contratos.Genesis = r.Reloj.Ahora().Unix() - 60
	red.Contestadores = []perfil.Contestador{{Nodo: Dir(r.Contestador), ClaveX: sobre.B64.EncodeToString(r.X.PublicKey().Bytes()), Responsable: "Pruebas, S.L.", Contacto: "pruebas@example.org", Pais: "ES"}}
	r.Azar = &enlace.Falso{Semilla: "prueba", Ahora: r.Reloj.Ahora, Espera: r.Reloj.Espera}
	if r.Fuente = fuente; fuente == nil {
		r.Fuente = r.Azar
	}
	for i := range r.Puestos {
		r.Puestos[i] = r.Titular(i)
		red.Puestos = append(red.Puestos, perfil.Puesto{Dir: Dir(r.Puestos[i].k), URL: fmt.Sprintf("http://puesto%d.invalid/a%d", i+1, i+1)})
	}
	r.Red, r.Campana, r.Manifiesto, r.Ficheros = red, c, man, [][]byte{bm, bc, bb}
	var err error
	if r.Reglas, r.Ejercicios, err = libro.Cargar(red, bc, bm, bb); err != nil {
		panic(err)
	}
	return r
}

// Titular nuevo de una silla, con su clave y sin nada guardado. No lo sienta: eso lo dice la cadena.
func (r *Red) Titular(i int) *Puesto {
	return &Puesto{r: r, n: i, k: Clave(), clave: map[string]string{}, obj: map[string]tipos.Sobre{}, acu: map[string]tipos.Sobre{}, fin: map[string]tipos.Final{}, leido: map[string]*libro.Objeto{}}
}

// CambiarPuesto pone a otro titular en la lista con la red en marcha.
func (r *Red) CambiarPuesto(i int, p *Puesto) {
	r.puestosMu.Lock()
	defer r.puestosMu.Unlock()
	r.Puestos[i] = p
}

func (r *Red) lista() [tipos.NumPuestos]*Puesto {
	r.puestosMu.Lock()
	defer r.puestosMu.Unlock()
	return r.Puestos
}

// Clave con la que firma un puesto de mentira.
func (p *Puesto) Clave() *ecdsa.PrivateKey { return p.k }

// Propios da los puestos para una puerta que los lleva en su mismo proceso.
func (r *Red) Propios() map[int]http.Handler {
	m := map[int]http.Handler{}
	for i, p := range r.Puestos {
		m[i] = p.Rutas()
	}
	return m
}

// ClavesDePuestos firman los acuses. Con ellas una prueba puede hacer de puesto que miente.
func (r *Red) ClavesDePuestos() (l []*ecdsa.PrivateKey) {
	for _, p := range r.Puestos {
		l = append(l, p.k)
	}
	return l
}

// Finales de un tipo que tiene al menos un puesto, sin repetir.
func (r *Red) Finales(t string) map[string]tipos.Sobre {
	m := map[string]tipos.Sobre{}
	for _, p := range r.Puestos {
		p.mu.Lock()
		for id, f := range p.fin {
			if s, ok := p.obj[id]; ok && f.T == t {
				m[id] = s
			}
		}
		p.mu.Unlock()
	}
	return m
}

// Puesto de mentira que cumple las reglas de los acuses. Usa las mismas funciones que los de verdad.
type Puesto struct {
	r *Red
	n int
	k *ecdsa.PrivateKey

	Apagado  atomic.Bool
	Miente   atomic.Bool // da acuses de otro objeto
	Retraso  atomic.Int64
	Pedidos  atomic.Int64
	Rechazos atomic.Int64

	DiceCredito atomic.Pointer[string] // contesta siempre este crédito, sea quien sea

	mu    sync.Mutex
	clave map[string]string // clave única → id
	obj   map[string]tipos.Sobre
	leido map[string]*libro.Objeto
	acu   map[string]tipos.Sobre
	fin   map[string]tipos.Final
}

func (p *Puesto) mal(w http.ResponseWriter, estado int, codigo, detalle string) {
	p.Rechazos.Add(1)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(estado)
	json.NewEncoder(w).Encode(map[string]string{"error": codigo, "detalle": detalle})
}

func (p *Puesto) Rutas() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /v1/objetos", p.objetos)
	m.HandleFunc("POST /v1/finales", p.finales)
	m.HandleFunc("GET /v1/repasos/{turno}/{nodo}", p.repasos)
	m.HandleFunc("GET /v1/altas", p.listaAltas)
	m.HandleFunc("GET /v1/cuentas/{dir}", p.cuentas)
	m.HandleFunc("GET /v1/creditos/{dir}", p.creditos)
	m.HandleFunc("GET /v1/vales/{cuenta}/{pregunta}", p.vales)
	m.HandleFunc("GET /v1/salud", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.Pedidos.Add(1)
		if d := p.Retraso.Load(); d > 0 {
			select {
			case <-time.After(time.Duration(d)):
			case <-r.Context().Done():
				return
			}
		}
		if p.Apagado.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Header.Get("Content-Encoding") == "gzip" { // los cuerpos grandes viajan comprimidos
			z, err := gzip.NewReader(r.Body)
			if err != nil {
				p.mal(w, 400, "json", "ilegible")
				return
			}
			r.Body = z
		}
		m.ServeHTTP(w, r)
	})
}

func (p *Puesto) objetos(w http.ResponseWriter, r *http.Request) {
	var c enlace.ConSobre
	if json.NewDecoder(r.Body).Decode(&c) != nil {
		p.mal(w, 400, "json", "ilegible")
		return
	}
	o, err := p.r.Reglas.Leer(c.Sobre)
	if err != nil {
		p.mal(w, 400, "mensaje", err.Error())
		return
	}
	ahora := p.r.Reloj.Ahora()
	p.mu.Lock()
	defer p.mu.Unlock()
	id, ya := p.clave[o.Clave]
	if ya && id != o.ID {
		p.mal(w, 409, "otro", "ya hay otro objeto distinto con la misma clave")
		return
	}
	if !ya {
		if limite, hay := p.r.Reglas.Plazo(o); hay && ahora.UnixMilli() > limite {
			p.mal(w, 409, "tarde", "ha llegado fuera de plazo")
			return
		}
		if o.Tipo == tipos.TRecibo && ahora.Unix() < p.r.Reglas.InicioTurno(o.Turno) {
			p.mal(w, 409, "pronto", "ese turno no ha empezado")
			return
		}
		if p.valeSinCredito(o) {
			p.mal(w, 402, "sin_saldo", "esa cuenta no tiene recargado bastante")
			return
		}
		x := tipos.Acuse{V: 1, Red: p.r.Red.Contratos.Liquidador, T: o.Tipo, ID: o.ID, Ms: ahora.UnixMilli()}
		if p.Miente.Load() {
			x.ID = strings.Repeat("ab", 32)
		}
		s, _ := sobre.Cerrar(p.k, tipos.TAcuse, x)
		p.clave[o.Clave], p.obj[o.ID], p.leido[o.ID], p.acu[o.ID] = o.ID, c.Sobre, o, s
	}
	json.NewEncoder(w).Encode(map[string]any{"acuse": p.acu[o.ID]})
}

func (p *Puesto) finales(w http.ResponseWriter, r *http.Request) {
	var f enlace.FinalCompleto
	if json.NewDecoder(r.Body).Decode(&f) != nil {
		p.mal(w, 400, "json", "ilegible")
		return
	}
	n, visto := 0, map[int]bool{}
	for _, s := range f.Acuses {
		if a, err := p.r.Reglas.LeerAcuse(s); err == nil && a.ID == f.ID && a.Tipo == f.T && !visto[a.Puesto] {
			visto[a.Puesto] = true
			n++
		}
	}
	if n < tipos.Quorum {
		p.mal(w, 422, "acuses", "faltan acuses")
		return
	}
	s := f.Sobre
	for _, q := range p.r.lista() { // si no lo vio nacer ni viene con la entrega, lo copia de otro
		q.mu.Lock()
		if x, ya := q.obj[f.ID]; ya && s == nil && !q.Apagado.Load() {
			s = &x
		}
		q.mu.Unlock()
	}
	if s == nil {
		p.mal(w, 409, "sin_objeto", "no tengo ese objeto y nadie me lo da")
		return
	}
	o, err := p.r.Reglas.Leer(*s)
	if err != nil || o.ID != f.ID {
		p.mal(w, 422, "sobre", "el objeto no es ese")
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fin[f.ID], p.obj[f.ID], p.leido[f.ID] = f.Final, *s, o
	w.Write([]byte("{}"))
}

// altas finales que conoce este puesto. Con el candado tomado.
func (p *Puesto) altas() *libro.Altas {
	a := libro.NuevasAltas()
	for id := range p.fin {
		if o := p.leido[id]; o != nil && o.Tipo == tipos.TNodo {
			a.Poner(o)
		}
	}
	return a
}

func (p *Puesto) listaAltas(w http.ResponseWriter, r *http.Request) {
	t, _ := strconv.ParseUint(r.URL.Query().Get("turno"), 10, 64)
	p.mu.Lock()
	a := p.altas()
	p.mu.Unlock()
	l := []map[string]any{}
	for _, k := range a.Activos(t) {
		o := a.En(k, t)
		l = append(l, map[string]any{"nodo": sobre.Dir(k), "cuenta": sobre.Dir(o.Alta.Cuenta), "huecos": o.Alta.Huecos})
	}
	json.NewEncoder(w).Encode(map[string]any{"turno": t, "altas": l})
}

func (p *Puesto) repasos(w http.ResponseWriter, r *http.Request) {
	t, _ := strconv.ParseUint(r.PathValue("turno"), 10, 64)
	nodo := common.HexToAddress(r.PathValue("nodo"))
	ctx, fin := context.WithTimeout(r.Context(), 1500*time.Millisecond)
	defer fin()
	if p.r.Reloj.Ahora().Unix() < azar.Instante(p.r.Reglas.RondaRepaso(t)) {
		p.mal(w, 409, "pronto", "todavía no se ha hecho el sorteo")
		return
	}
	az, err := p.r.Fuente.Pedir(ctx, p.r.Reglas.RondaRepaso(t))
	if err != nil {
		p.mal(w, 409, "pronto", "todavía no se ha hecho el sorteo")
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	altas := p.altas()
	act, todas := altas.PorCuenta(t+1), &libro.Referencia{Puntos: map[common.Address]int64{}}
	for c := range act { // aquí no hay épocas pagadas: como si todos hubieran trabajado lo mismo
		todas.Puntos[c] = 1
	}
	h := todas.Historia()
	l := []enlace.Repaso{}
	for id, o := range p.leido {
		if o.Tipo != tipos.TRecibo || o.Turno != t || p.r.Reglas.Defecto(o) != "" {
			continue
		}
		alta := altas.En(o.Quien, t)
		if alta == nil {
			continue
		}
		x, hay := p.r.Reglas.Toca(az.Azar, o, alta.Alta.Cuenta)
		if hay && slices.Contains(p.r.Reglas.Repasan(az.Azar, o, alta.Alta.Cuenta, h, act), nodo) {
			l = append(l, enlace.Repaso{Recibo: p.obj[id], J: x.J, A: x.A, Acuses: []tipos.Sobre{p.acu[id]}})
		}
	}
	sort.Slice(l, func(i, j int) bool { return l[i].Recibo.C < l[j].Recibo.C })
	suya := altas.En(nodo, t+1)
	json.NewEncoder(w).Encode(enlace.RespuestaRepasos{Repasos: l, SinAlta: suya == nil || suya.Alta.Huecos == 0})
}

// Ejercicio que le toca a un ordenador en un hueco, si en ese turno hay un solo trabajo.
func (r *Red) Ejercicio(turno uint64, az [32]byte, nodo common.Address, j int) (int, string) {
	return r.Reglas.Vigencia(turno).Trabajos[0].Ejercicio(r.Reglas.Liquidador, turno, az, nodo, j)
}
