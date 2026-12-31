package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/asiento"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/cartera"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["silla"] = orden{"los nueve puestos que aprueban los pagos: verlos, pedir uno libre u ocuparlo", correrSilla}
	ordenes["puertas"] = orden{"puertas de entrada apuntadas a mano, por si desaparecen las de siempre", correrPuertas}
}

// --- En el servidor: qué puestos lleva ---

// llaveSilla es una cuenta de este servidor que puede ocupar un puesto.
type llaveSilla struct {
	clave   *ecdsa.PrivateKey
	numero  int    // puesto para el que nació la clave; -1 = una cartera, vale para cualquiera
	cartera string // carpeta de la cartera, para explicarlo
}

type sillaAbierta struct {
	quien   common.Address
	p       piezaPuesto
	mesa    *acciones.Mesa // sus decisiones; nil si no se puede leer lo que ya había firmado
	rutas   http.Handler
	parar   context.CancelFunc
	hecho   chan struct{} // cerrado cuando ha dejado de correr
	anuncio int64         // hora (ms) del último anuncio hecho desde aquí o, al abrir, del que ya había
}

// parado dice si ha dejado de correr sin que nadie se lo pidiera.
func (a *sillaAbierta) parado() bool {
	select {
	case <-a.hecho:
		return true
	default:
		return false
	}
}

// gestorSillas abre en este servidor los puestos cuyo titular según la cadena es una de sus claves, y cierra
// los que dejan de serlo. También anuncia en qué dirección están y, si se le pide, pide puestos libres.
type gestorSillas struct {
	s       *servidor
	llaves  map[common.Address]llaveSilla
	arbitro int // número del puesto que repite trabajos; -1 = ninguno

	mu       sync.RWMutex
	abiertas [tipos.NumPuestos]*sillaAbierta
	vistas   [tipos.NumPuestos]common.Address // de quién se sabe ya que ha dado su primera señal (estrenar)
	cedidas  map[common.Address]bool          // las lleva ahora otro servidor con la misma clave
	bases    []string                         // cómo se llega a este servidor desde fuera

	prepara   sync.Mutex // las reglas y los registros se abren una sola vez
	reglas    *libro.Reglas
	carreras  *carreras.Guarda // los registros de lo que se enseña: los comparten los puestos de este servidor, y los guarda cualquier puerta (registros.go)
	dan       http.Handler     // quien los enseña
	ofrecidos map[string]bool  // vigencias cuyos ficheros ya da esta puerta
	deCarpeta map[string]bool  // y los que se han encontrado en su carpeta «ficheros»
	mejora    struct {         // la que se puede sumar al modelo en esta ronda, sin que la pida nadie
		clave    string                      // de qué nota y qué ronda es lo de abajo
		escritas map[string]*acciones.Accion // la que propone cada servidor, por su dirección
		vistas   map[string]time.Time        // cuándo se vio aquí por primera vez cada una ya firmada por alguien
	}
	deNotas  deNotas                // y para la nota de cada semana
	reunidas map[[32]byte]time.Time // cuándo se vieron firmas bastantes para una mejora
	avisado  map[string]string
	pedirEn  time.Time // cuándo toca volver a mirar si hay puestos libres, o si ya se puede ocupar el pedido
	llenarEn time.Time // y si la cartera que paga las comisiones necesita más
	vueltas  int
}

func nuevoGestor(s *servidor) (*gestorSillas, error) {
	g := &gestorSillas{s: s, llaves: map[common.Address]llaveSilla{}, arbitro: -1, cedidas: map[common.Address]bool{}, avisado: map[string]string{}}
	s.cadena.alQuedarseSin = g.alQuedarseSin
	for _, n := range s.claves.NumerosDePuesto() {
		d, _ := s.claves.DireccionPuesto(n)
		g.llaves[d] = llaveSilla{clave: s.claves.Puestos[n], numero: n}
	}
	for _, dir := range s.o.carteras {
		k, err := cartera.Abrir(filepath.Join(dir, cartera.Fichero), os.Getenv("RED_CONTRASENA"))
		if err != nil {
			return nil, fmt.Errorf("no puedo abrir la cartera de %s: %w", dir, err)
		}
		g.llaves[k.Cuenta()] = llaveSilla{clave: k.ClaveCuenta(), numero: -1, cartera: dir}
	}
	if s.o.pedirSillas && len(s.o.carteras) == 0 {
		s.reg.Warn("no puedo pedir ningún puesto libre: hace falta la cartera de alguien que haya cobrado trabajando, con --cartera o dentro de la carpeta «carteras» de los datos. Lo demás de este servidor funciona igual")
	}
	return g, nil
}

// decir escribe un aviso solo cuando cambia: esto se repasa muchas veces.
func (g *gestorSillas) decir(clave, texto string, a ...any) {
	if g.avisado[clave] == texto {
		return
	}
	g.avisado[clave] = texto
	if texto != "" {
		g.s.reg.Warn(texto, a...)
	}
}

// ServeHTTP de /a1 … /a9: el puesto que lleve ahora ese número en este servidor.
func (g *gestorSillas) rutas(i int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.RLock()
		a := g.abiertas[i]
		g.mu.RUnlock()
		if a != nil {
			a.rutas.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, `{"error":"no_aqui","detalle":"Este servidor no lleva ese puesto ahora."}`)
	})
}

// lleva dice si este servidor lleva ahora un puesto.
func (g *gestorSillas) lleva(i int) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.abiertas[i] != nil
}

// uno da un puesto abierto en este servidor, para leer cuentas y épocas sin salir a la red.
func (g *gestorSillas) uno() piezaPuesto {
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, a := range g.abiertas {
		if a != nil {
			return a.p
		}
	}
	return nil
}

// claves de los puestos que lleva ahora este servidor: con una sola cuenta arbitran todos.
func (g *gestorSillas) claves() (l []*ecdsa.PrivateKey) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, a := range g.abiertas {
		if a != nil {
			l = append(l, g.llaves[a.quien].clave)
		}
	}
	return l
}

func (g *gestorSillas) cuantas() (n int) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, a := range g.abiertas {
		if a != nil {
			n++
		}
	}
	return n
}

// revisar compara lo que dice la cadena con lo que hay abierto. ctx es la vida del servidor.
func (g *gestorSillas) revisar(ctx context.Context) error {
	h := g.s.sil.Historia()
	var fallos []error
	for i := range tipos.NumPuestos {
		quien := h.Titular(i).Quien
		g.mu.RLock()
		a := g.abiertas[i]
		g.mu.RUnlock()
		if a != nil && a.quien != quien {
			g.s.reg.Warn("otra cuenta ocupa ahora este puesto: lo cierro", "puesto", i+1, "titular", sobre.Dir(quien))
			g.cerrarUna(i)
			a = nil
		}
		if a != nil && a.parado() {
			g.cerrarUna(i) // y se vuelve a abrir enseguida
			a = nil
		}
		if a != nil {
			if u, ms := g.s.sil.Anunciado(i); u != "" && ms > a.anuncio && !g.esMia(i, u) && g.conBase() {
				g.s.reg.Error("otro servidor lleva este puesto con la misma clave: lo cierro aquí. Dos a la vez darían acuses distintos", "puesto", i+1, "esta_en", u)
				g.cedidas[quien] = true
				g.cerrarUna(i)
			}
			continue
		}
		k, mia := g.llaves[quien]
		if !mia || g.cedidas[quien] {
			continue
		}
		if err := g.abrir(ctx, i, quien, k); err != nil {
			fallos = append(fallos, fmt.Errorf("puesto %d: %w", i+1, err))
		}
	}
	return errors.Join(fallos...)
}

// preparar reúne las reglas de la red a partir de los ficheros fijados por su resumen.
func (g *gestorSillas) preparar() error {
	g.prepara.Lock()
	defer g.prepara.Unlock()
	if g.libroDeReglas() != nil {
		return nil
	}
	s := g.s
	campana, hay := s.puerta.Fichero(s.o.red.Campana)
	if !hay {
		return errors.New("para llevar puestos hace falta el fichero de la campaña (--ficheros)")
	}
	man, hay := s.puerta.Fichero(s.o.red.Manifiesto)
	if !hay {
		return errors.New("para llevar puestos hace falta el manifiesto del modelo (--ficheros)")
	}
	c, err := leerCampanaDe(campana)
	if err != nil {
		return err
	}
	banco, hay := s.puerta.Fichero(c.Banco)
	if !hay {
		return errors.New("para llevar puestos hace falta el banco de ejercicios (--ficheros)")
	}
	reglas, _, err := libro.Cargar(s.o.red, campana, man, banco)
	if err != nil {
		return err
	}
	if h := strings.ToLower(s.o.red.Historia); h != "" {
		if b, hay := s.puerta.Fichero(h); !hay {
			return errors.New("para llevar puestos hacen falta las cuentas y los puntos con los que nació la red (--ficheros)")
		} else if err := reglas.Empezar(b); err != nil {
			return err
		}
	}
	s.sil.AlCambiar(reglas.PonerSillas)
	s.vig.Seguir(reglas)
	c2, err := s.abrirCarreras(reglas)
	if err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.reglas, g.carreras = reglas, c2; c2 != nil {
		m := http.NewServeMux()
		c2.Rutas(m)
		g.dan = m
	}
	return nil
}

// rutasRegistros los enseña a cualquiera. nil si aquí no se guardan.
func (g *gestorSillas) rutasRegistros() http.Handler {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.dan
}

// registros de las carreras que se guardan en este servidor. nil si no se guardan, o si todavía no se han abierto.
func (g *gestorSillas) registros() *carreras.Guarda {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.carreras
}

// faltanPorAbrir dice si alguna de las llaves de este servidor ocupa un puesto que aquí todavía no está abierto.
func (g *gestorSillas) faltanPorAbrir() bool {
	h := g.s.sil.Historia()
	g.mu.RLock()
	defer g.mu.RUnlock()
	for d := range g.llaves {
		if i, si := h.Silla(d); si && g.abiertas[i] == nil {
			return true
		}
	}
	return false
}

// libroDeReglas son las de la red, o nil si a este servidor todavía le falta algún fichero para prepararlas.
func (g *gestorSillas) libroDeReglas() *libro.Reglas {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.reglas
}

func (g *gestorSillas) abrir(ctx context.Context, i int, quien common.Address, k llaveSilla) error {
	if err := g.preparar(); err != nil {
		return err
	}
	s := g.s
	// Los datos de un puesto son de quien lo ocupa: nunca se mezclan los de dos titulares.
	nombre := fmt.Sprintf("silla%d-%s", i+1, sobre.Dir(quien)[2:12])
	if k.numero == i {
		nombre = fmt.Sprintf("puesto%d", i+1)
	}
	datos, err := s.carpetaPuesto(nombre)
	if err != nil {
		return err
	}
	cf := confPuesto{numero: i, clave: k.clave, red: s.o.red, datos: datos, reglas: g.libroDeReglas(), vigencias: s.vig,
		azar: s.azar, cadena: s.cadena, sillas: s.sil, vecinos: map[int]http.Handler{}, vacias: s.o.cerrarVacias, carreras: g.registros(), aspirantes: s.puerta.Aspirantes(), traer: s.traer, registro: s.reg}
	// La señal de vida de una silla la firma la propia silla.
	cf.presente = func(ctx context.Context) (string, error) {
		return s.conCuenta(ctx, k.clave, func(c cadena.Cadena) (string, error) { return c.Presente(ctx) })
	}
	if s.o.arbitro && s.ia != nil && g.arbitro < 0 {
		g.arbitro = i
	}
	if g.arbitro == i {
		cf.motor, cf.puestos = func(w *libro.Trabajo) motor.Motor { return s.ia.tareas(w.SHAManifiesto) }, g.claves
		if contieneDir(s.o.red.Arbitros, s.claves.Arbitro) {
			cf.arbitro = s.claves.Arbitro
		} else {
			g.decir("arbitro", "la clave de árbitro de este servidor no está en red.json: solo repetirá trabajos, en nombre de sus puestos, si callan los árbitros que sí están")
		}
	}
	g.mu.RLock()
	for m, a := range g.abiertas {
		if a != nil {
			cf.vecinos[m] = a.rutas
		}
	}
	g.mu.RUnlock()
	p, err := abrirPuesto(cf)
	if err != nil {
		if g.arbitro == i {
			g.arbitro = -1
		}
		return err
	}
	vida, parar := context.WithCancel(ctx)
	mesa := g.nuevaMesa(i, k, datos)
	a := &sillaAbierta{quien: quien, p: p, mesa: mesa, rutas: conExamenes(conMesa(p.Rutas(), mesa), s.examenes), parar: parar, hecho: make(chan struct{})}
	_, a.anuncio = s.sil.Anunciado(i)
	g.mu.Lock()
	for _, otra := range g.abiertas {
		if otra != nil {
			otra.p.Vecino(i, a.rutas)
		}
	}
	g.abiertas[i] = a
	g.mu.Unlock()
	s.puerta.PonerPuesto(i, a.rutas)
	go func() {
		defer close(a.hecho)
		select {
		case <-s.enMarcha: // antes de abrir los puertos no se habla con nadie
		case <-vida.Done():
			return
		}
		if err := p.Correr(vida); err != nil && vida.Err() == nil && !errors.Is(err, asiento.ErrSillaPerdida) {
			s.reg.Error("se ha parado un puesto; lo vuelvo a abrir", "puesto", i+1, "error", err)
		}
		if vida.Err() == nil { // lo cierra (y, si toca, lo reabre) la siguiente revisión
			s.sil.Mirar()
		}
	}()
	que := "clave propia"
	if k.numero < 0 {
		que = "cartera " + k.cartera
	}
	s.reg.Info("puesto abierto", "puesto", i+1, "titular", sobre.Dir(quien), "con", que, "arbitro", g.arbitro == i)
	return nil
}

// carpetaRed es donde guarda este servidor lo que solo vale para una red: se llama como los diez primeros
// dígitos de su contrato. Así el mismo servidor puede pasar de un ensayo a otro con las mismas claves.
func (s *servidor) carpetaRed() string {
	d := strings.ToLower(strings.TrimPrefix(s.o.red.Contratos.Liquidador, "0x"))
	return filepath.Join(s.o.datos, d[:min(10, len(d))])
}

// carpetaPuesto es la de los datos de un puesto en esta red. Los primeros programas no los separaban por red:
// si los que hay fuera son de esta, se traen dentro.
func (s *servidor) carpetaPuesto(nombre string) (string, error) {
	nueva, vieja := filepath.Join(s.carpetaRed(), nombre), filepath.Join(s.o.datos, nombre)
	if _, err := os.Stat(nueva); !errors.Is(err, fs.ErrNotExist) {
		return nueva, err
	}
	red, err := asiento.RedDe(vieja)
	if err != nil || !strings.EqualFold(red, s.o.red.Contratos.Liquidador) {
		return nueva, err
	}
	if err := os.MkdirAll(s.carpetaRed(), 0o700); err != nil {
		return "", err
	}
	if err := os.Rename(vieja, nueva); err != nil {
		return "", fmt.Errorf("no puedo mover los datos de un puesto a la carpeta de su red: %w", err)
	}
	s.reg.Info("datos de un puesto llevados a la carpeta de su red", "de", vieja, "a", nueva)
	return nueva, nil
}

func (g *gestorSillas) cerrarUna(i int) {
	g.mu.Lock()
	a := g.abiertas[i]
	g.abiertas[i] = nil
	for _, otra := range g.abiertas {
		if otra != nil {
			otra.p.Vecino(i, nil)
		}
	}
	g.mu.Unlock()
	if a == nil {
		return
	}
	g.s.puerta.PonerPuesto(i, nil)
	a.parar()
	select {
	case <-a.hecho:
	case <-time.After(20 * time.Second):
		g.s.reg.Warn("un puesto ha tardado demasiado en parar", "puesto", i+1)
	}
	if err := a.p.Cerrar(); err != nil {
		g.s.reg.Error("un puesto no se ha cerrado bien", "puesto", i+1, "error", err)
	}
	if g.arbitro == i {
		g.arbitro = -1
	}
}

func (g *gestorSillas) cerrar() {
	for i := range tipos.NumPuestos {
		g.cerrarUna(i)
	}
}

// --- Dónde está cada puesto ---

func (g *gestorSillas) ponerBases(l []string) {
	g.mu.Lock()
	g.bases = nil
	for _, u := range l {
		if u = strings.TrimRight(u, "/"); u != "" && !slices.Contains(g.bases, u) {
			g.bases = append(g.bases, u)
		}
	}
	g.mu.Unlock()
}

func (g *gestorSillas) conBase() bool { g.mu.RLock(); defer g.mu.RUnlock(); return len(g.bases) > 0 }

func (g *gestorSillas) esMia(i int, u string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return slices.ContainsFunc(g.bases, func(b string) bool { return strings.EqualFold(u, fmt.Sprintf("%s/a%d", b, i+1)) })
}

// anunciar reparte la dirección de los puestos de este servidor que los demás no conocen bien.
func (g *gestorSillas) anunciar(ctx context.Context, repetir bool) {
	for i := range tipos.NumPuestos {
		g.mu.RLock()
		a, bases := g.abiertas[i], g.bases
		g.mu.RUnlock()
		if a == nil {
			continue
		}
		u := g.s.sil.URL(i)
		if len(bases) == 0 {
			if u == "" {
				g.decir(fmt.Sprintf("base%d", i), "no sé con qué dirección se llega a este servidor y nadie podrá hablar con este puesto: indícala con --url", "puesto", i+1)
			}
			continue
		}
		dicha, _ := g.s.sil.Anunciado(i)
		if g.esMia(i, u) && (dicha == "" || !repetir) {
			continue // red.json ya dice bien dónde está, o ya se anunció
		}
		mia := fmt.Sprintf("%s/a%d", bases[0], i+1)
		if g.esMia(i, u) {
			mia = u
		}
		ms, n, err := g.s.sil.Anunciar(ctx, g.llaves[a.quien].clave, i, mia)
		if err != nil {
			g.decir(fmt.Sprintf("anuncio%d", i), "no puedo anunciar dónde está un puesto: "+err.Error(), "puesto", i+1)
			continue
		}
		a.anuncio = ms
		if !repetir {
			g.s.reg.Info("puesto anunciado", "puesto", i+1, "direccion", mia, "avisados", n)
		}
	}
}

// correr mantiene todo lo anterior al día.
func (g *gestorSillas) correr(ctx context.Context) error {
	cada := time.Minute
	if g.s.o.red.Perfil.Nombre == "local" {
		cada = 2 * time.Second
	}
	cambio := make(chan struct{}, 1)
	ult := 0
	g.s.sil.AlCambiar(func(h *libro.Sillas) {
		if h.Numero() != ult {
			ult = h.Numero()
			select {
			case cambio <- struct{}{}:
			default:
			}
		}
	})
	for ctx.Err() == nil {
		if err := g.revisar(ctx); err != nil {
			g.decir("abrir", "no puedo abrir un puesto de este servidor: "+err.Error())
		} else {
			g.decir("abrir", "")
		}
		g.vueltas++
		g.anunciar(ctx, g.vueltas%10 == 0)
		if err := g.estrenar(ctx); err != nil && ctx.Err() == nil {
			g.decir("estrenar", "no puedo dar la primera señal de un puesto de este servidor: "+err.Error())
		} else {
			g.decir("estrenar", "")
		}
		if err := g.llenar(ctx); err != nil && ctx.Err() == nil {
			g.decir("llenar", "la cartera que paga las comisiones de este servidor se queda sin ETH: "+err.Error())
		} else {
			g.decir("llenar", "")
		}
		if g.s.o.pedirSillas {
			if err := g.pedir(ctx); err != nil && ctx.Err() == nil {
				g.decir("pedir", "no puedo pedir un puesto libre: "+err.Error())
			} else {
				g.decir("pedir", "")
			}
		}
		espera := cada
		if g.s.o.pedirSillas {
			espera = min(espera, max(time.Until(g.pedirEn), 0))
		}
		t := time.NewTimer(espera)
		select {
		case <-ctx.Done():
		case <-t.C:
		case <-cambio:
		}
		t.Stop()
	}
	return nil
}

// estrenar da la primera señal de los puestos con los que nació la red y que lleva aquí la cartera de una persona. Antes de usar una red nueva se mira que la hayan dado los nueve («red desplegar
// --comprobar-presencia»): si faltaran cuatro antes del primer pago, su moneda se quedaría parada para siempre. A los puestos que nacen con las llaves de un servidor nadie los ha sorteado: no hace falta.
func (g *gestorSillas) estrenar(ctx context.Context) error {
	var mias []int
	g.mu.RLock()
	for i, a := range g.abiertas {
		if a != nil && g.llaves[a.quien].numero < 0 && g.vistas[i] != a.quien {
			mias = append(mias, i)
		}
	}
	g.mu.RUnlock()
	if len(mias) == 0 {
		return nil
	}
	ctx, fin := context.WithTimeout(ctx, 3*time.Minute)
	defer fin()
	faltan, err := sinSenal(ctx, g.s.cadena)
	if err != nil {
		return err
	}
	h := g.s.sil.Historia()
	for _, i := range mias {
		quien := h.Titular(i).Quien
		if slices.Contains(faltan, i) {
			tx, err := g.s.conCuenta(ctx, g.llaves[quien].clave, func(c cadena.Cadena) (string, error) { return c.Presente(ctx) })
			if err != nil {
				return fmt.Errorf("puesto %d: %w", i+1, err)
			}
			g.s.reg.Info("primera señal de un puesto", "puesto", i+1, "titular", sobre.Dir(quien), "tx", tx)
		}
		g.vistas[i] = quien
	}
	return nil
}

// dePersona es la cuenta de alguien que lleva aquí un puesto con su propia cartera, y cuántos puestos hay abiertos. Vacía si todos van con las llaves del servidor: esos los llena quien lo lleva (repartir-comision).
func (g *gestorSillas) dePersona() (c common.Address, puestos int) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	for _, a := range g.abiertas {
		if a != nil {
			if puestos++; g.llaves[a.quien].numero < 0 {
				c = a.quien
			}
		}
	}
	return c, puestos
}

// llenar mira de vez en cuando que la cartera que paga las comisiones de este servidor tenga para publicar lo de un año.
func (g *gestorSillas) llenar(ctx context.Context) error {
	c, puestos := g.dePersona()
	if c == (common.Address{}) || time.Now().Before(g.llenarEn) {
		return nil
	}
	ctx, fin := context.WithTimeout(ctx, 3*time.Minute)
	defer fin()
	f, err := g.s.cadena.Fondos(ctx)
	if err != nil {
		return err
	}
	red := g.s.o.red
	if err := g.pasar(ctx, f.Cuenta, f.Saldo, cadena.Prever(red.Perfil, red.Contratos.Fin, time.Now().Unix(), puestos, f.Precio).Reserva); err != nil {
		return err
	}
	cada := 10 * time.Minute
	if red.Perfil.Nombre == "local" {
		cada = 4 * time.Second
	}
	g.llenarEn = time.Now().Add(cada)
	return nil
}

// alQuedarseSin llena esa cartera cuando un envío no se puede pagar: si es para parar un pago falso, no hay otro momento.
func (g *gestorSillas) alQuedarseSin(ctx context.Context, x *cadena.ErrSinComision) error {
	return g.pasar(ctx, x.Cuenta, x.Tiene, new(big.Int).Mul(x.Falta, big.NewInt(3)))
}

// pasar manda, de la cartera de quien lleva aquí un puesto a la que paga las comisiones, lo que le falte para llegar a «hasta». Una persona pone su ETH en una sola, la de sus 12 palabras; la otra nace al encender el servidor.
// Sin esto, los nueve de una red nueva darían su primera señal, pero no podrían publicar ningún pago ni, lo que es peor, parar uno falso.
func (g *gestorSillas) pasar(ctx context.Context, cuenta common.Address, saldo, hasta *big.Int) error {
	parte := func(n *big.Int, a, b int64) *big.Int {
		return new(big.Int).Div(new(big.Int).Mul(n, big.NewInt(a)), big.NewInt(b))
	}
	if hasta.Cmp(maxRelleno) > 0 {
		hasta = maxRelleno
	}
	mia, _ := g.dePersona()
	if saldo.Cmp(parte(hasta, 4, 5)) >= 0 || mia == (common.Address{}) {
		return nil
	}
	c, err := cadena.Abrir(ctx, g.s.o.red, g.llaves[mia].clave)
	if err != nil {
		return err
	}
	x, ok := c.(*cadena.Cliente)
	if !ok {
		return errors.New("conexión a la cadena desconocida")
	}
	tiene, err := x.SaldoComision(ctx, mia)
	if err != nil {
		return err
	}
	da := new(big.Int).Add(saldo, parte(tiene, 1, 2)) // la otra mitad se le deja: sus señales las paga ella
	if da.Cmp(hasta) > 0 {
		da = hasta
	}
	if new(big.Int).Sub(da, saldo).Cmp(parte(hasta, 1, 10)) < 0 {
		return fmt.Errorf("pon unos %s en la cartera de tu puesto, %s, que tiene %s. De ahí la llena este servidor", cadena.Ether(parte(hasta, 3, 1)), sobre.Dir(mia), cadena.Ether(tiene))
	}
	tx, err := x.RellenarComision(ctx, cuenta, da)
	if err == nil {
		g.s.reg.Info("la cartera de tu puesto llena la que paga las comisiones de este servidor", "de", sobre.Dir(mia), "a", sobre.Dir(cuenta), "hasta", cadena.Ether(da), "tx", tx)
	}
	return err
}

// --- Pedir puestos libres ---

// pedir hace, para cada cartera de este servidor que no tenga puesto, lo que toque: pedir uno libre u
// ocupar el que pidió hace 7 DIA. Una cuenta, un puesto: lo exige el contrato.
func (g *gestorSillas) pedir(ctx context.Context) error {
	if time.Now().Before(g.pedirEn) {
		return nil
	}
	dia := g.s.o.red.Perfil.Dia
	g.pedirEn = time.Now().Add(min(max(time.Duration(dia)*time.Second/200, 2*time.Second), 10*time.Minute))
	h := g.s.sil.Historia()
	var cuentas []common.Address
	for d, k := range g.llaves {
		if _, sentada := h.Silla(d); k.numero < 0 && !sentada {
			cuentas = append(cuentas, d)
		}
	}
	if len(cuentas) == 0 {
		return nil
	}
	slices.SortFunc(cuentas, func(a, b common.Address) int { return a.Cmp(b) })
	ctx, fin := context.WithTimeout(ctx, 3*time.Minute)
	defer fin()
	c := g.s.cadena
	ahora, err := c.Ahora(ctx)
	if err != nil {
		return err
	}
	l, err := c.Asientos(ctx)
	if err != nil {
		return err
	}
	var libres []int
	for i, a := range l {
		if ahora > a.Vivo+diasCallada*dia || ahora > a.Hasta {
			libres = append(libres, i)
		}
	}
	if len(libres) == 0 {
		return nil
	}
	cand, err := c.Candidatos(ctx)
	if err != nil {
		return err
	}
	var fallos []error
	for _, d := range cuentas {
		if err := g.pedirPara(ctx, d, libres, &cand, ahora, dia); err != nil {
			fallos = append(fallos, fmt.Errorf("%s: %w", sobre.Dir(d), err))
		}
	}
	return errors.Join(fallos...)
}

// Plazos del contrato Liquidador, en DIA.
const (
	diasCallada = 60 // sin señales de vida, un puesto se puede pedir
	diasEspera  = 7  // desde que se pide hasta que se ocupa
)

func (g *gestorSillas) pedirPara(ctx context.Context, d common.Address, libres []int, cand *[9]cadena.Candidato, ahora, dia int64) error {
	c := g.s.cadena
	for i, x := range cand {
		if x.Quien != d {
			continue
		}
		if falta := x.Desde + diasEspera*dia - ahora; falta > 0 { // ya está pedido: se ocupa en el segundo en que se cumple el plazo
			if t := time.Now().Add(time.Duration(falta) * time.Second); t.Before(g.pedirEn) {
				g.pedirEn = t
			}
			return nil
		}
		tx, err := c.Ocupar(ctx, i)
		if err != nil {
			return fmt.Errorf("puesto %d: %w", i+1, err)
		}
		g.s.reg.Info("puesto ocupado", "puesto", i+1, "titular", sobre.Dir(d), "tx", tx)
		g.s.sil.Mirar()
		return nil
	}
	// Primero los que no ha pedido nadie. Cada cuenta empieza a mirar por un sitio distinto para no chocar.
	orden := slices.Clone(libres)
	k := int(binary.BigEndian.Uint32(d[16:]) % uint32(len(orden)))
	orden = append(orden[k:], orden[:k]...)
	slices.SortStableFunc(orden, func(a, b int) int {
		x, y := cand[a].Quien != (common.Address{}), cand[b].Quien != (common.Address{})
		switch {
		case x == y:
			return 0
		case x:
			return 1
		}
		return -1
	})
	var ultimo error
	for _, i := range orden {
		if err := c.PuedeAspirar(ctx, d, i); err != nil {
			if _, no := cadena.EsRechazo(err); !no {
				return err
			}
			ultimo = err
			continue
		}
		tx, err := g.s.conCuenta(ctx, g.llaves[d].clave, func(c cadena.Cadena) (string, error) { return c.Aspirar(ctx, i) })
		if err != nil {
			if _, no := cadena.EsRechazo(err); no { // alguien se ha adelantado: se prueba otro
				ultimo = err
				continue
			}
			return err
		}
		cand[i] = cadena.Candidato{Quien: d, Desde: ahora}
		g.s.reg.Info("puesto pedido: se podrá ocupar dentro de 7 días del contrato", "puesto", i+1, "cuenta", sobre.Dir(d), "tx", tx)
		return nil
	}
	return ultimo
}

// conCuenta envía una orden que debe firmar una cuenta concreta. Si no tiene con qué pagar la comisión, la
// cartera de servicio le manda lo justo y se repite.
func (s *servidor) conCuenta(ctx context.Context, k *ecdsa.PrivateKey, f func(cadena.Cadena) (string, error)) (string, error) {
	c, err := cadena.Abrir(ctx, s.o.red, k)
	if err != nil {
		return "", err
	}
	tx, err := f(c)
	var sin *cadena.ErrSinComision
	if !errors.As(err, &sin) {
		return tx, err
	}
	paga, e := s.cadena.abrir(ctx)
	if e != nil {
		return "", errors.Join(err, e)
	}
	r, ok := paga.(interface {
		RellenarComision(context.Context, common.Address, *big.Int) (string, error)
	})
	if !ok {
		return "", err
	}
	hasta := new(big.Int).Mul(sin.Falta, big.NewInt(3))
	if hasta.Cmp(maxRelleno) > 0 {
		return "", err
	}
	if _, e := r.RellenarComision(ctx, sin.Cuenta, hasta); e != nil {
		return "", fmt.Errorf("%w; la cartera de servicio tampoco puede pagarla: %w", err, e)
	}
	return f(c)
}

// maxRelleno es lo más que manda la cartera de servicio a una cuenta para una sola orden: 0,002 ETH.
var maxRelleno = big.NewInt(2_000_000_000_000_000)

// --- Órdenes para personas ---

const ayudaSilla = `Uso: red silla ORDEN [opciones]

Nueve puestos aprueban los pagos de cada semana: hacen falta 6 para pagar y 3 para frenar. Un puesto se puede
pedir si su titular lleva 60 días sin dar señales o si se le ha acabado el plazo. Para pedirlo hay que haber
cobrado por trabajo hecho. Si lo piden varias cuentas, es para la que más ha trabajado: primero cuentan las semanas
cobradas, hasta 3 de cada 5 pagadas, y después lo ganado. Pedir y ocupar no cuesta monedas, solo la comisión de la
cadena. Los días son los de la red: en un ensayo duran menos.

  ver                    los nueve puestos: titular, plazo, si está callado y quién lo ha pedido
  pedir --numero N       pide un puesto libre para tu cuenta (N de 1 a 9)
  ocupar --numero N      sienta a quien lo pidió hace entre 7 y 14 días; lo puede enviar cualquiera. Después hay que
                         volver a pedirlo
  aceptar                dice que tu cuenta acepta que la nombren para un puesto en los próximos 60 días. Con --nacimiento,
                         que acepta el que le ha tocado en el sorteo de una red que todavía no existe
  presentarse            antes de que nazca una red: se presenta al sorteo de sus nueve primeros puestos
  sorteo                 los sortea entre quienes ya han enseñado a la IA. A cualquiera que lo repita le sale lo mismo
  copia ver|probar       mira o prueba la copia cerrada de las llaves de los puestos (de quien lleva los servidores)
  recuperar              saca de esa copia las llaves de un servidor perdido, para otro nuevo
  accion …               lo demás que deciden los nueve: el modelo, quién ocupa un puesto y en qué se gasta el fondo común
  rescate …              desde el día 548: cambiar los nueve si firma la gente que suma más de la mitad del trabajo

Quien ocupa un puesto debe llevarlo: red servidor --cartera CARPETA. Con --pedir-sillas lo hace todo solo.
Cada una tiene su ayuda: red silla ver --help
`

func correrSilla(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "ayuda" {
		fmt.Print(ayudaSilla)
		if len(args) == 0 {
			return malUso("falta decir qué quieres hacer")
		}
		return nil
	}
	f, ok := map[string]func(context.Context, []string) error{"ver": sillaVer, "pedir": sillaPedir, "ocupar": sillaOcupar, "aceptar": sillaAceptar, "presentarse": sillaPresentarse, "sorteo": sillaSorteo,
		"copia": sillaCopia, "recuperar": sillaRecuperar, "accion": sillaAccion, "acción": sillaAccion, "rescate": sillaRescate}[args[0]]
	if !ok {
		return malUso("no conozco «silla %s»: puede ser ver, pedir, ocupar, aceptar, presentarse, sorteo, copia, recuperar, accion o rescate", args[0])
	}
	return f(ctx, args[1:])
}

// lineaSilla es una fila de «red silla ver».
type lineaSilla struct {
	Numero    int    `json:"numero"` // 1..9
	Titular   string `json:"titular"`
	Desde     int64  `json:"desde"`
	Caduca    int64  `json:"caduca"`
	Senal     int64  `json:"ultima_senal"`
	Empresa   bool   `json:"empresa"` // es una de las cuentas de la empresa que declara red.json
	Callada   bool   `json:"callada"`
	Caducada  bool   `json:"caducada"`
	Candidato string `json:"candidato,omitempty"`
	PedidaEn  int64  `json:"pedida,omitempty"`
	OcuparEn  int64  `json:"se_puede_ocupar,omitempty"`
	Puedes    *bool  `json:"puedes_pedirla,omitempty"`
	PorQueNo  string `json:"por_que_no,omitempty"`
}

type vistaSillas struct {
	Ahora   int64        `json:"ahora"`
	Dia     int64        `json:"dia"`
	Sillas  []lineaSilla `json:"sillas"`
	Ajenas  int          `json:"ajenas"`
	Cuenta  string       `json:"cuenta,omitempty"`
	Semanas *uint32      `json:"semanas,omitempty"`
}

func leerSillas(ctx context.Context, red perfil.Red, c cadena.Lector, cuenta *common.Address) (vistaSillas, error) {
	v := vistaSillas{Dia: red.Perfil.Dia}
	var err error
	if v.Ahora, err = c.Ahora(ctx); err != nil {
		return v, err
	}
	cam, err := c.Cambios(ctx)
	if err != nil {
		return v, err
	}
	l, err := c.Asientos(ctx)
	if err != nil {
		return v, err
	}
	cand, err := c.Candidatos(ctx)
	if err != nil {
		return v, err
	}
	empresa := map[string]bool{} // solo lo que declara red.json: los nueve primeros pueden haber salido de un sorteo
	for _, x := range red.CuentasEmpresa {
		empresa[strings.ToLower(x)] = true
	}
	desde := map[int]int64{}
	for _, x := range cam {
		desde[x.Silla] = x.Desde
	}
	if cuenta != nil {
		n, err := c.Semanas(ctx, *cuenta)
		if err != nil {
			return v, err
		}
		v.Cuenta, v.Semanas = sobre.Dir(*cuenta), &n
	}
	for i, a := range l {
		x := lineaSilla{Numero: i + 1, Titular: sobre.Dir(a.Quien), Desde: desde[i], Caduca: a.Hasta, Senal: a.Vivo, Empresa: empresa[sobre.Dir(a.Quien)],
			Callada: v.Ahora > a.Vivo+diasCallada*v.Dia, Caducada: v.Ahora > a.Hasta}
		if !x.Empresa {
			v.Ajenas++
		}
		if q := cand[i]; q.Quien != (common.Address{}) {
			x.Candidato, x.PedidaEn, x.OcuparEn = sobre.Dir(q.Quien), q.Desde, q.Desde+diasEspera*v.Dia
		}
		if cuenta != nil && (x.Callada || x.Caducada) {
			err := c.PuedeAspirar(ctx, *cuenta, i)
			if _, no := cadena.EsRechazo(err); err != nil && !no {
				return v, err
			}
			puede := err == nil
			if x.Puedes = &puede; !puede {
				x.PorQueNo = err.Error()
			}
		}
		v.Sillas = append(v.Sillas, x)
	}
	return v, nil
}

func fechaBreve(t int64) string { return time.Unix(t, 0).UTC().Format("02-01-2006 15:04") }

// enDias cuenta en días de la red, que en un ensayo son más cortos.
func enDias(s, dia int64) string {
	n := s / dia
	if n == 1 {
		return "1 día"
	}
	return fmt.Sprintf("%d días", n)
}

func sillaVer(ctx context.Context, args []string) error {
	op := opciones("silla ver")
	rutaRed := op.String("red", "", "otra red.json")
	datos := op.String("datos", "", "carpeta de datos, para mirar qué puede pedir tu cuenta")
	enJSON := op.Bool("json", false, "escribe el resultado para que lo lea otro programa")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	var cuenta *common.Address
	if f, err := cartera.Ver(filepath.Join(dir, cartera.Fichero)); err == nil {
		cuenta = &f.Cuenta
	} else if !errors.Is(err, cartera.ErrNoHay) {
		return err
	}
	c, err := cadena.Abrir(ctx, red, nil)
	if err != nil {
		return fmt.Errorf("no puedo leer los contratos: %w", err)
	}
	v, err := leerSillas(ctx, red, c, cuenta)
	if err != nil {
		return fmt.Errorf("no puedo leer los puestos: %w", err)
	}
	if *enJSON {
		b, err := json.MarshalIndent(v, "", " ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	contarSillas(v, red)
	return nil
}

func contarSillas(v vistaSillas, red perfil.Red) {
	fmt.Printf("%s\nLos nueve puestos que aprueban los pagos, a las %s (hora UTC):\n\n", red.Perfil.Aviso, fechaBreve(v.Ahora))
	var libres, mias, listas []string
	for _, x := range v.Sillas {
		estado := "activo"
		switch {
		case x.Callada:
			estado = "CALLADO: " + enDias(v.Ahora-x.Senal, v.Dia) + " sin dar señales"
		case x.Caducada:
			estado = "se le acabó el plazo"
		}
		de := "de fuera"
		if x.Empresa {
			de = "de la empresa"
		}
		fmt.Printf("  %d. %s  %s\n     desde %s, plazo hasta %s, %s\n", x.Numero, x.Titular, de, fechaBreve(x.Desde), fechaBreve(x.Caduca), estado)
		if x.Candidato != "" {
			cuando := "ya se puede ocupar"
			if falta := x.OcuparEn - v.Ahora; falta > 0 {
				cuando = "se podrá ocupar a partir del " + fechaBreve(x.OcuparEn)
			} else {
				listas = append(listas, fmt.Sprint(x.Numero))
			}
			fmt.Printf("     lo ha pedido %s: %s\n", x.Candidato, cuando)
		}
		if x.Callada || x.Caducada {
			libres = append(libres, fmt.Sprint(x.Numero))
		}
		if x.Puedes != nil && *x.Puedes {
			mias = append(mias, fmt.Sprint(x.Numero))
		}
	}
	fmt.Printf("\nPuestos que no son de la empresa: %d de 9. Con 4 la empresa no puede pagar sola; con 7 no puede ni frenar.\n", v.Ajenas)
	fmt.Println("Una misma persona puede tener varias cuentas: el contrato no puede saberlo y aquí tampoco se sabe.")
	if len(libres) == 0 {
		fmt.Println("Ahora no se puede pedir ninguno: todos dan señales y están en plazo.")
	} else {
		fmt.Printf("Se pueden pedir: %s.\n", strings.Join(libres, ", "))
	}
	if len(listas) > 0 {
		fmt.Printf("Ya pedidos y listos para ocupar: %s (red silla ocupar --numero %s).\n", strings.Join(listas, ", "), listas[0])
	}
	if v.Semanas == nil {
		fmt.Println("En esta carpeta no hay cartera: no sé cuáles puedes pedir tú.")
		return
	}
	fmt.Printf("Tu cuenta %s ha cobrado %d semanas de trabajo.\n", v.Cuenta, *v.Semanas)
	if i := slices.IndexFunc(v.Sillas, func(x lineaSilla) bool { return x.Titular == v.Cuenta }); i >= 0 {
		fmt.Printf("Ya ocupas el puesto %d. Llévalo con: red servidor --cartera CARPETA\n", i+1)
		return
	}
	if len(mias) > 0 {
		fmt.Printf("Tú puedes pedir: %s. Por ejemplo: red silla pedir --numero %s\n", strings.Join(mias, ", "), mias[0])
	} else if len(libres) > 0 {
		for _, x := range v.Sillas {
			if x.PorQueNo != "" {
				fmt.Printf("Tú no puedes pedir el %d: %s.\n", x.Numero, x.PorQueNo)
			}
		}
	}
}

// conCartera abre la red, la cartera de esta persona y una conexión que paga con ella.
func conCartera(ctx context.Context, rutaRed, datos string) (perfil.Red, *cadena.Cliente, common.Address, error) {
	var nadie common.Address
	red, err := abrirRed(rutaRed)
	if err != nil {
		return red, nil, nadie, err
	}
	vacio := ""
	o := opCartera{datos: &datos, red: &rutaRed, paga: &vacio}
	w, err := o.abrir()
	if err != nil {
		return red, nil, nadie, err
	}
	red, c, err := o.conectarPara(ctx, w.ClaveCuenta())
	return red, c, w.Cuenta(), err
}

// conCoste envía una orden y dice cuánto ha costado de verdad la comisión.
func conCoste(ctx context.Context, c *cadena.Cliente, cuenta common.Address, que string, si bool, f func() (string, error)) error {
	antes, err := c.SaldoComision(ctx, cuenta)
	if err != nil {
		return err
	}
	fmt.Printf("%s\nLa comisión de la cadena, muy pequeña, la paga tu cuenta %s, que tiene %s.\n", que, sobre.Dir(cuenta), cadena.Ether(antes))
	if !si {
		if err := preguntarSi("¿Seguir?"); err != nil {
			return err
		}
	}
	tx, err := f()
	var sin *cadena.ErrSinComision
	if errors.As(err, &sin) {
		return fmt.Errorf("%w\nEnvía un poco de ETH de Arbitrum a esa cuenta, o usa «red servidor --cartera … --pedir-sillas»: allí la paga la cartera del servidor", err)
	}
	if err != nil {
		return err
	}
	coste := ""
	if despues, err := c.SaldoComision(ctx, cuenta); err == nil && despues.Cmp(antes) < 0 {
		coste = " Ha costado " + cadena.Ether(new(big.Int).Sub(antes, despues)) + "."
	}
	fmt.Printf("Hecho.%s Transacción: %s\n", coste, tx)
	return nil
}

func numeroSilla(n int) (int, error) {
	if n < 1 || n > tipos.NumPuestos {
		return 0, malUso("falta --numero, de 1 a 9: mira «red silla ver»")
	}
	return n - 1, nil
}

func sillaPedir(ctx context.Context, args []string) error {
	op := opciones("silla pedir")
	rutaRed, datos := op.String("red", "", "otra red.json"), op.String("datos", "", "carpeta de datos con tu cartera")
	numero := op.Int("numero", 0, "puesto que quieres pedir, de 1 a 9")
	si := op.Bool("si", false, "no preguntar antes de enviar")
	if err := leer(op, args); err != nil {
		return err
	}
	i, err := numeroSilla(*numero)
	if err != nil {
		return err
	}
	red, c, cuenta, err := conCartera(ctx, *rutaRed, *datos)
	if err != nil {
		return err
	}
	if err := c.PuedeAspirar(ctx, cuenta, i); err != nil {
		return fmt.Errorf("el contrato no te deja pedir el puesto %d: %w. No se ha enviado nada", *numero, err)
	}
	que := fmt.Sprintf("Vas a pedir el puesto %d para tu cuenta. Si nadie que haya trabajado más lo pide y su titular no vuelve, se podrá ocupar dentro de 7 días de la red (%s), y durante otros 7.",
		*numero, time.Duration(diasEspera*red.Perfil.Dia)*time.Second)
	if err := conCoste(ctx, c, cuenta, que, *si, func() (string, error) { return c.Aspirar(ctx, i) }); err != nil {
		return err
	}
	fmt.Printf("Cuando pase el plazo: red silla ocupar --numero %d\n", *numero)
	return nil
}

func sillaOcupar(ctx context.Context, args []string) error {
	op := opciones("silla ocupar")
	rutaRed, datos := op.String("red", "", "otra red.json"), op.String("datos", "", "carpeta de datos con la cartera que paga la comisión")
	numero := op.Int("numero", 0, "puesto, de 1 a 9")
	si := op.Bool("si", false, "no preguntar antes de enviar")
	if err := leer(op, args); err != nil {
		return err
	}
	i, err := numeroSilla(*numero)
	if err != nil {
		return err
	}
	red, c, cuenta, err := conCartera(ctx, *rutaRed, *datos)
	if err != nil {
		return err
	}
	cand, err := c.Candidatos(ctx)
	if err != nil {
		return err
	}
	ahora, err := c.Ahora(ctx)
	if err != nil {
		return err
	}
	q := cand[i]
	if q.Quien == (common.Address{}) {
		return fmt.Errorf("nadie ha pedido el puesto %d, o su titular ha vuelto. No se ha enviado nada", *numero)
	}
	if falta := q.Desde + diasEspera*red.Perfil.Dia - ahora; falta > 0 {
		return fmt.Errorf("todavía no: faltan %s para poder ocupar el puesto %d. No se ha enviado nada", time.Duration(falta)*time.Second, *numero)
	}
	que := fmt.Sprintf("Vas a sentar en el puesto %d a quien lo pidió: %s.", *numero, sobre.Dir(q.Quien))
	if q.Quien == cuenta {
		que += " Eres tú."
	}
	if err := conCoste(ctx, c, cuenta, que, *si, func() (string, error) { return c.Ocupar(ctx, i) }); err != nil {
		return err
	}
	if q.Quien == cuenta {
		fmt.Println("El puesto es tuyo. Para llevarlo: red servidor --cartera CARPETA. Si nadie lo lleva 60 días, otro podrá pedirlo.")
	}
	return nil
}

func sillaAceptar(ctx context.Context, args []string) error {
	op := opciones("silla aceptar")
	rutaRed, datos := op.String("red", "", "otra red.json"), op.String("datos", "", "carpeta de datos con tu cartera")
	nacimiento := op.String("nacimiento", "", "nacimiento.json, el resultado de «red silla sorteo»: acepta con tu firma el puesto que te haya tocado. No envía nada a la cadena")
	si := op.Bool("si", false, "no preguntar antes de enviar")
	if err := leer(op, args); err != nil {
		return err
	}
	if *nacimiento != "" {
		return aceptarNacimiento(*nacimiento, *datos, *si)
	}
	_, c, cuenta, err := conCartera(ctx, *rutaRed, *datos)
	if err != nil {
		return err
	}
	l, err := c.Asientos(ctx)
	if err != nil {
		return err
	}
	que := "Vas a decir que tu cuenta acepta que la nombren una vez para un puesto durante los próximos 60 días de la red."
	if i := slices.IndexFunc(l[:], func(a cadena.Asiento) bool { return a.Quien == cuenta }); i >= 0 {
		que = fmt.Sprintf("Tu cuenta ya ocupa el puesto %d: esto solo da señal de vida.", i+1)
	}
	return conCoste(ctx, c, cuenta, que, *si, func() (string, error) { return c.Presente(ctx) })
}

// --- Puertas a mano ---

func correrPuertas(ctx context.Context, args []string) error {
	que := "ver"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		que, args = args[0], args[1:]
	}
	op := opciones("puertas " + que)
	rutaRed, datos := op.String("red", "", "otra red.json"), op.String("datos", "", "carpeta de datos")
	s, err := leerMezcladas(op, args)
	if err != nil {
		return err
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	local := red.Perfil.Nombre == "local"
	switch que {
	case "ver":
		if len(s) > 0 {
			return malUso("sobra «%s»", s[0])
		}
		l, err := enlace.LeerPuertas(dir)
		if err != nil {
			return err
		}
		h := enlace.NuevoHTTP(local)
		mirar := func(u, de string) {
			c, fin := context.WithTimeout(ctx, 8*time.Second)
			defer fin()
			t := "contesta"
			if _, err := enlace.Hola(c, h, u, strings.ToLower(red.Contratos.Liquidador), time.Now); err != nil {
				t = "NO contesta: " + err.Error()
			}
			fmt.Printf("  %s (%s): %s\n", u, de, t)
		}
		for _, u := range red.Puertas {
			mirar(u, "red.json")
		}
		for _, u := range l {
			mirar(u, "a mano")
		}
		return nil
	case "añadir", "anadir", "quitar":
		if len(s) != 1 {
			return malUso("hace falta la dirección: red puertas %s https://puerta.ejemplo", que)
		}
		u, err := enlace.LimpiarPuerta(s[0], local)
		if err != nil {
			return malUso("%v", err)
		}
		l, err := enlace.CambiarPuertas(dir, u, que == "quitar")
		if err != nil {
			return err
		}
		fmt.Printf("Puertas a mano: %d. El programa las usa en unos segundos, sin reiniciarlo. Ninguna puerta puede leer tus preguntas ni cambiar tus pagos.\n", len(l))
		return nil
	}
	return malUso("no conozco «puertas %s»: puede ser ver, añadir o quitar", que)
}

// --- Piezas del servidor ---

// leerSillas comprueba las opciones que tienen que ver con llevar puestos ajenos a claves.json.
func (o *opcionesServidor) leerSillas(carteras, otras []string) error {
	local := o.red.Perfil.Nombre == "local"
	// Las que estén en la carpeta «carteras» de los datos no hay que nombrarlas: así añadir una no cambia ninguna orden.
	propias, _ := filepath.Glob(filepath.Join(o.datos, "carteras", "*", cartera.Fichero))
	for _, f := range propias {
		carteras = append(carteras, filepath.Dir(f))
	}
	for _, d := range carteras {
		d, err := filepath.Abs(d)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(d, cartera.Fichero)); err != nil {
			return malUso("en %s no hay ninguna cartera", d)
		}
		o.carteras = append(o.carteras, d)
		// Quien ha trabajado ya tiene en su disco los ficheros de la red: así no dependen de ningún servidor.
		if f := filepath.Join(d, "nodo", "ficheros"); esCarpeta(f) {
			o.ficheros = append(o.ficheros, f)
		}
	}
	for _, u := range otras {
		u, err := enlace.LimpiarPuerta(u, local)
		if err != nil {
			return malUso("--otras-puertas: %v", err)
		}
		o.otras = append(o.otras, u)
	}
	if o.url != "" {
		u, err := enlace.LimpiarPuerta(o.url, local)
		if err != nil {
			return malUso("--url: %v", err)
		}
		o.url = u
	}
	return nil
}

func esCarpeta(r string) bool { i, err := os.Stat(r); return err == nil && i.IsDir() }

// seguirSillas prepara quién ocupa cada puesto: lo que se sabía, y lo que diga ahora la cadena si contesta.
func (s *servidor) seguirSillas(ctx context.Context) (err error) {
	s.sil, err = vivas.Nuevo(vivas.Config{Red: s.o.red, Cadena: s.cadena, Ruta: filepath.Join(s.carpetaRed(), "sillas.json"), Mudas: ficheroMudas(s.carpetaRed()), Bastan: 40, Puertas: s.otrasPuertas, Plazos: true, Registro: s.reg})
	if err != nil {
		return err
	}
	c, fin := context.WithTimeout(ctx, 15*time.Second)
	defer fin()
	if err := s.sil.Refrescar(c); err != nil {
		s.reg.Warn("arranco sin poder leer la cadena. "+s.sil.Aviso(), "error", err)
	}
	return nil
}

// cadaRegistro es cada cuánto se leen las puertas del Registro: una hora o, si la última vez no había nadie más, dos minutos. Al desaparecer las de red.json, dos personas de fuera ocuparon los
// puestos y no se vieron en una hora: cada una había mirado antes de que se apuntara la otra (visto en máquinas de verdad el 31-12-2026).
func cadaRegistro(l []string, yo string, local bool) time.Duration {
	switch {
	case local:
		return 30 * time.Second
	case !slices.ContainsFunc(l, func(u string) bool { return yo == "" || u != "https://"+yo }):
		return 2 * time.Minute
	}
	return time.Hour
}

// otrasPuertas: las de la línea de órdenes, las apuntadas a mano, las que ya han contestado otras veces, las que se han presentado a la de aquí y las del contrato Registro.
func (s *servidor) otrasPuertas() []string {
	local := s.o.red.Perfil.Nombre == "local"
	l, err := enlace.LeerPuertas(s.o.datos)
	if err != nil {
		s.reg.Warn("no puedo leer las puertas apuntadas a mano", "error", err)
	}
	l = slices.Concat(s.o.otras, l, enlace.PuertasVistas(s.o.datos, local))
	s.registradas.mu.Lock()
	defer s.registradas.mu.Unlock()
	r := &s.registradas
	if r.puerta != nil { // y las que se han presentado a esta: si un día se apagan las de red.json, sus puestos ya se conocen
		l = append(l, r.puerta.OtrasPuertas()...)
	}
	cada := cadaRegistro(r.l, s.o.anunciarse, local)
	if s.sil != nil && !r.leyendo && !r.cerrada && time.Since(r.cuando) > cada { // sin esperar: la lista nueva vale para la próxima vez
		if r.leyendo = true; r.vive == nil {
			r.vive, r.parar = context.WithCancel(context.Background())
		}
		r.g.Go(func() {
			c, fin := context.WithTimeout(r.vive, 2*time.Minute)
			defer fin()
			n, err := s.sil.PuertasAnunciadas(c)
			r.mu.Lock()
			defer r.mu.Unlock()
			r.leyendo, r.cuando = false, time.Now()
			if err != nil {
				s.reg.Debug("no puedo leer las puertas del Registro", "error", err)
				return
			}
			r.l = n
		})
		r.g.Go(func() { // y se recuerdan las que contestan ahora: si un día no se encuentran otras, quedan esas
			if err := enlace.ApuntarVistas(s.o.datos, time.Now().Unix(), s.sil.Contestan()...); err != nil {
				s.reg.Debug("no puedo recordar las puertas que contestan", "error", err)
			}
		})
	}
	return append(l, r.l...)
}

type puertasRegistradas struct {
	mu      sync.Mutex
	puerta  *puerta.Puerta // la de este servidor, cuando ya está
	l       []string
	cuando  time.Time
	leyendo bool

	vive    context.Context // lo que dura el servidor
	parar   context.CancelFunc
	cerrada bool
	g       sync.WaitGroup
}

func (r *puertasRegistradas) conPuerta(p *puerta.Puerta) { r.mu.Lock(); r.puerta = p; r.mu.Unlock() }

// cerrar deja de buscar y espera a que se suelten los ficheros: en Windows no se puede borrar una carpeta con alguno abierto.
func (r *puertasRegistradas) cerrar() {
	r.mu.Lock()
	if r.cerrada = true; r.parar != nil {
		r.parar()
	}
	r.mu.Unlock()
	r.g.Wait()
}

// bases son las direcciones con las que se llega a este servidor desde fuera. Ninguna si no se sabe.
func (s *servidor) bases(dir string) []string {
	switch {
	case s.o.url != "":
		return []string{s.o.url}
	case s.o.escucha != "" && s.o.red.Perfil.Nombre != "local":
		return nil // detrás de otro servidor: solo su dueño sabe el nombre
	}
	return strings.Split(dir, ", ")
}

// tocaApuntarse dice si hay que apuntar esta puerta otra vez. l es lo que se ha podido leer de la lista, y aMedias, si ha faltado algo. Cada anuncio inventado cuesta céntimos: con muchos puede que no se lea entera nunca, y
// si hiciera falta, a los 90 DIA habrían desaparecido de ella todas las puertas de verdad. ultima es cuándo se apuntó desde que está encendida; 0 = ninguna vez.
func tocaApuntarse(l []cadena.AnuncioPuerta, aMedias bool, yo cadena.AnuncioPuerta, ahora, dia, ultima int64) bool {
	if i := slices.IndexFunc(l, func(a cadena.AnuncioPuerta) bool { return a.Quien == yo.Quien }); i >= 0 {
		return l[i].Dominio != yo.Dominio || l[i].Clave != yo.Clave || l[i].Caduca <= ahora+30*dia
	}
	return !aMedias || ultima == 0 || ahora > ultima+45*dia
}

// mantenerAnuncio tiene al día el nombre de esta puerta en el contrato Registro: caduca a los 90 DIA.
func (s *servidor) mantenerAnuncio(ctx context.Context) error {
	dia := s.o.red.Perfil.Dia
	var clave [32]byte
	copy(clave[12:], crypto.PubkeyToAddress(s.claves.Puerta.PublicKey).Bytes())
	yo, ultima := crypto.PubkeyToAddress(s.claves.Servicio.PublicKey), int64(0)
	uno := func() error {
		c, fin := context.WithTimeout(ctx, 3*time.Minute)
		defer fin()
		x, err := s.cadena.abrir(c)
		if err != nil {
			return err
		}
		k, ok := x.(*cadena.Cliente)
		if !ok {
			return errors.New("esta cadena no tiene Registro")
		}
		ahora, err := k.Ahora(c)
		if err != nil {
			return err
		}
		lee, basta := context.WithTimeout(c, 100*time.Second) // que quede tiempo para apuntarse
		l, mal := k.Puertas(lee, 100000)
		basta()
		if !tocaApuntarse(l, mal != nil, cadena.AnuncioPuerta{Quien: yo, Clave: clave, Dominio: s.o.anunciarse}, ahora, dia, ultima) {
			return nil
		}
		tx, err := k.AnunciarPuerta(c, clave, s.o.anunciarse)
		if err == nil {
			ultima = ahora
			s.reg.Info("puerta apuntada en el contrato Registro", "nombre", s.o.anunciarse, "tx", tx)
		}
		return err
	}
	for ctx.Err() == nil {
		espera := min(max(time.Duration(dia)*time.Second, 30*time.Second), 24*time.Hour)
		if err := uno(); err != nil && ctx.Err() == nil {
			s.reg.Warn("no puedo apuntar esta puerta en la lista pública de la red; lo vuelvo a intentar", "error", err)
			espera = min(espera, 10*time.Minute)
		}
		select {
		case <-ctx.Done():
		case <-time.After(espera):
		}
	}
	return nil
}

// Puertas del contrato Registro, si la cadena es la de verdad.
func (p *cadenaPerezosa) Puertas(ctx context.Context, max int) ([]cadena.AnuncioPuerta, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return nil, err
	}
	if x, ok := c.(*cadena.Cliente); ok {
		return x.Puertas(ctx, max)
	}
	return nil, nil
}
