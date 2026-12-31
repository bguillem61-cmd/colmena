package asiento

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"runtime"
	"sync"
	"testing"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	bolt "go.etcd.io/bbolt"
)

// ocupado son los bytes de páginas que usan de verdad los datos de un puesto, sin las libres del fichero.
func ocupado(t testing.TB, a *Asiento) (n int64) {
	t.Helper()
	a.alm.db.View(func(tx *bolt.Tx) error {
		for _, c := range cajones {
			s := tx.Bucket(c).Stats()
			n += int64(s.LeafAlloc + s.BranchAlloc)
		}
		return nil
	})
	return n
}

func azarID() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func lpAlAzar(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return sobre.B64.EncodeToString(b)
}

// Quien no ha cobrado nunca no repasa. Con un alta para más tarde se saltaba la regla, y con unos cientos llenaba en unas horas el disco de un servidor con repasos inventados. Los de quien este puesto no
// conoce comparten el sitio de los nuevos.
func TestLosRepasosDeDesconocidosNoLlenanElDisco(t *testing.T) {
	b := nuevoBanco(t)
	desde, _ := b.r.Reglas.Turnos(0)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+1, 0)
	tarde := b.r.Nodo("tarde")
	if f := b.entregar(tarde.Alta(desde+b.r.Reglas.AntelacionAlta()-5, 1)); len(f.Acuses) < tipos.Quorum {
		t.Fatalf("alta: %d acuses", len(f.Acuses))
	}
	T := desde + 1
	b.reloj.en(azar.Instante(b.r.Reglas.RondaRepaso(T))+1, 0)
	repaso := func(x *redfalsa.Nodo) tipos.Sobre {
		return redfalsa.Cerrar(x.K, tipos.TDictamen, tipos.Dictamen{V: 1, Red: b.r.Red.Contratos.Liquidador, Nodo: sobre.Dir(x.Dir()), Turno: T, Recibo: azarID(), Veredicto: libro.Bien,
			Revision: tipos.Revision{N: tipos.MaxFichas, SumaM: 1, SumaW: 1, SumaE: 1, MaxD: 1, Lp: lpAlAzar(tipos.MaxFichas)}})
	}
	const caben = 20
	a, nadie := b.as[0], b.r.Nodo("nadie")
	a.l.SinHistoria = caben * int64(len(repaso(nadie).C)/4*3+porGuardado)
	manda := func(x *redfalsa.Nodo, codigo int, error string) (n int) {
		t.Helper()
		for range 2 * caben {
			if c, e := b.post(0, "/v1/objetos", cuerpoSobre{repaso(x)}, nil); c == http.StatusOK {
				n++
			} else if c != codigo || e.Error != error {
				t.Fatal(c, e)
			}
		}
		return n
	}
	if n := manda(tarde, http.StatusForbidden, "sin_historia"); n > 0 {
		t.Errorf("con un alta que aún no ha empezado entran %d repasos de quien no ha cobrado nunca", n)
	}
	antes := ocupado(t, a)
	if n := manda(nadie, http.StatusTooManyRequests, "lleno"); n != caben {
		t.Errorf("de quien no se conoce entran %d", n)
	}
	if d := ocupado(t, a) - antes; d > a.l.SinHistoria*5/4+holgura() { // el fichero crece de 4 KB en 4 KB, según caigan los identificadores: con tan pocos puede pasarse algo
		t.Errorf("ocupan %d bytes, y el tope es %d", d, a.l.SinHistoria)
	}
	a.cuotas.mu.Lock()
	clear(a.cuotas.n)
	a.cuotas.mu.Unlock()
	a.l.MinLibre, a.l.MinNuevos = 1, 1<<62 // y con poco disco, ninguno
	a.disco.cuando.Store(0)
	if n := manda(nadie, http.StatusTooManyRequests, "lleno"); n > 0 {
		t.Errorf("con poco disco sigue guardando %d", n)
	}
}

// holgura: en Mac el fichero crece de 16 KB en 16 KB, y con tan pocos mensajes se nota. En los demás es 0.
func holgura() int64 { return 8 * int64(max(0, os.Getpagesize()-4096)) }

// Lo que cuenta el tope de los nuevos es lo que ocupa de verdad un recibo, también el más pequeño: antes ocupaba nueve veces más.
func TestUnReciboPequenoCuentaLoQueOcupa(t *testing.T) {
	b := nuevoBanco(t)
	desde, _ := b.r.Reglas.Turnos(0)
	const cuantos = 40
	var l []*redfalsa.Nodo
	for i := range cuantos {
		n := b.r.Nodo(fmt.Sprintf("m%d", i))
		b.entregar(n.Alta(desde, 1))
		l = append(l, n)
	}
	T := desde + 1
	b.reloj.en(b.r.Reglas.InicioTurno(T+1)-1, 0)
	a := b.as[0]
	antes, cuenta := ocupado(t, a), 0
	for _, x := range l {
		s := redfalsa.Cerrar(x.K, tipos.TRecibo, x.Trabajo(T, 1, func(tipos.Ejercicio, int, int) tipos.Intento { return tipos.Intento{X: "eog"} }))
		if f := b.entregar(s); len(f.Acuses) != tipos.NumPuestos {
			t.Fatal("no entra")
		}
		cuenta += len(s.C)/4*3 + porGuardado
	}
	a.cuotas.mu.Lock()
	contado := a.cuotas.n["sin historia"]
	a.cuotas.mu.Unlock()
	if d := ocupado(t, a) - antes; d > int64(cuenta)+holgura() || contado != int64(cuenta) {
		t.Errorf("%d recibos ocupan %d bytes; se han contado %d y son %d", cuantos, d, contado, cuenta)
	}
}

// llenarFinales apunta en una época n finales inventados, como los que dejan en una semana cien ordenadores.
func llenarFinales(t testing.TB, a *Asiento, e uint32, n int) {
	t.Helper()
	if err := a.alm.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bFinales)
		for range n {
			k, _ := b.NextSequence()
			if err := b.Put(junta(n32(e), n64(k)), idBytes(azarID())); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func memoriaViva() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// noLee es quien pide algo y no lee la respuesta: escribirle no acaba hasta que se le suelta. Con conexiones de verdad depende de cuánto guarde por su cuenta cada sistema, y en Windows cabe entera.
type noLee struct {
	cab    http.Header
	estado chan int      // lo que se le contesta, en cuanto se sabe
	suelta chan struct{} // nil: sí lee
	b      bytes.Buffer
	una    sync.Once
}

func (x *noLee) Header() http.Header { return x.cab }
func (x *noLee) WriteHeader(n int)   { x.una.Do(func() { x.estado <- n }) }
func (x *noLee) Write(b []byte) (int, error) {
	x.WriteHeader(http.StatusOK)
	if x.suelta != nil {
		<-x.suelta
	}
	return x.b.Write(b)
}

// Cada respuesta que no se lee se tiene entera en la memoria. Con la lista de una semana de cien ordenadores, unas ciento cincuenta peticiones de una sola persona dejaban sin sitio a un servidor de 1 GB.
func TestLoQueNoSeLeeNoLlenaLaMemoria(t *testing.T) {
	b := bancoPublico(t, 0)
	a := b.as[0]
	desde, _ := b.r.Reglas.Turnos(0)
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1), 0)
	llenarFinales(t, a, 0, 100_000)
	h, suelta := a.Rutas(), make(chan struct{})
	var g sync.WaitGroup
	defer g.Wait()
	defer close(suelta)
	pide := func(origen string, suelta chan struct{}) (*noLee, int) {
		r := httptest.NewRequest("GET", "/v1/finales?epoca=0", nil)
		r.RemoteAddr = origen + ":4000"
		x := &noLee{cab: http.Header{}, estado: make(chan int, 1), suelta: suelta}
		g.Go(func() { h.ServeHTTP(x, r) })
		return x, <-x.estado
	}
	antes, dadas := memoriaViva(), 0
	for range 40 {
		switch _, n := pide("203.0.113.7", suelta); n {
		case http.StatusOK:
			dadas++
		case http.StatusServiceUnavailable:
		default:
			t.Fatal(n)
		}
	}
	if d := memoriaViva() - antes; dadas == 0 || dadas > 2 || d > 30<<20 {
		t.Errorf("con 40 peticiones que nadie lee se preparan %d a la vez y quedan ocupados %d MB", dadas, d>>20)
	}
	x := &noLee{cab: http.Header{}, estado: make(chan int, 1)} // y los servidores de la red no esperan detrás
	r := httptest.NewRequest("GET", "/v1/finales?epoca=0", nil)
	r.RemoteAddr = puertaDeRed + ":4000"
	h.ServeHTTP(x, r)
	var l listaIDs
	if n := <-x.estado; n != http.StatusOK || json.Unmarshal(x.b.Bytes(), &l) != nil || len(l.IDs) != 100_000 {
		t.Errorf("a una puerta de red.json le contesta %d, con %d finales", n, len(l.IDs))
	}
}

// --- El reparto del sitio de los nuevos ---

// deVerdad es un puesto con los ajustes definitivos en un servidor como los de hoy: 955 MB de memoria, 19 GB libres y tres puestos.
func deVerdad(t *testing.T) *banco {
	b := nuevoBanco(t, func(o *redfalsa.Opciones, b *banco) {
		p := perfil.Perfiles["definitivo"]
		p.Ensenar = perfil.Ensenar{}
		o.Perfil, o.Fin, o.Intentos, o.MaxFichas = &p, 0, 2, 400
		b.conf = func(_ int, c *Config) {
			l := LimitesNormales(p)
			c.Limites, c.Memoria = &l, 955<<20
			c.Reglas.Red.Puertas = []string{"https://" + puertaDeRed}
		}
	})
	for i, a := range b.as {
		a.disco.cuando.Store(1 << 62) // que no lo mida
		a.disco.libre.Store(19 << 30)
		a.vecMu.Lock()
		a.vecinos[(i+3)%9], a.vecinos[(i+6)%9] = nil, nil
		a.vecMu.Unlock()
	}
	return b
}

func marca(que string, i int) string {
	return enlace.Marca([]byte(que), netip.MustParsePrefix(fmt.Sprintf("203.0.%d.0/24", i)))
}

// apuntados son ordenadores que ese puesto ya conoce.
func (b *banco) apuntados(a *Asiento, que string, n int, desde uint64) (l []*redfalsa.Nodo) {
	for i := range n {
		x := b.r.Nodo(fmt.Sprint(que, i))
		a.altasMu.Lock()
		a.altas.Poner(b.r.Leer(x.Alta(desde, 4)))
		a.altasMu.Unlock()
		l = append(l, x)
	}
	return l
}

func vacio(x *redfalsa.Nodo, turno uint64) tipos.Sobre {
	return redfalsa.Cerrar(x.K, tipos.TRecibo, x.Trabajo(turno, 1, func(tipos.Ejercicio, int, int) tipos.Intento { return tipos.Intento{X: "eog"} }))
}

const marcasDeUna = 8 // las que junta una persona: tres puertas y los puestos mismos, por IPv4 y por IPv6

// Con 280 ordenadores inventados y cinco peticiones por segundo, una sola persona dejaba fuera a todos los nuevos: entregaba nada más empezar el turno, sin usar la IA.
func TestUnaPersonaNoDejaFueraALosDemas(t *testing.T) {
	b := deVerdad(t)
	a := b.as[0]
	desde, _ := b.r.Reglas.Turnos(0)
	malos, buenos := b.apuntados(a, "malo", 350, desde), b.apuntados(a, "bueno", 30, desde)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+2, 0)
	entrega := func(s tipos.Sobre, m string) bool {
		c, e := b.post(0, "/v1/objetos?de="+m, cuerpoSobre{s}, nil)
		if c != http.StatusOK && (c != http.StatusTooManyRequests || e.Error != "lleno") {
			t.Fatal(c, e)
		}
		return c == http.StatusOK
	}
	entran := 0
	for i, x := range malos {
		if entrega(vacio(x, desde), marca("mala", i%marcasDeUna)) {
			entran++
		}
	}
	if c := a.trabajosDeAhora(desde); int64(entran) > c.libre+marcasDeUna*c.porRed || 2*int64(entran) > c.max {
		t.Errorf("una sola persona mete %d trabajos en un turno, y caben %d", entran, c.max)
	}
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1)-30, 0)
	for i, x := range buenos {
		if !entrega(x.Recibo(desde, 4), marca("buena", i)) {
			t.Fatalf("después de %d inventados no entra el trabajo de verdad número %d, que llega de su propia casa", entran, i+1)
		}
	}
}

// semana hace como que pasan los turnos de una semana. malos: cuántos turnos dura el ataque. casas: de cuántas redes llegan los de verdad, y cuantos de cada una. Devuelve los que no han entrado, y lo que queda por gastar.
func (b *banco) semana(a *Asiento, ataque, casas, cuantos int) (fuera int, queda int64) {
	desde, hasta := b.r.Reglas.Turnos(0)
	for turno := desde; turno < hasta; turno++ {
		entran := 0
		if int(turno-desde) < ataque {
			for i := range 400 {
				if a.sitioNuevos(turno, turno, marca("mala", i%marcasDeUna), 408) == nil {
					entran++
				}
			}
			entran += entran / 2 // quien elige a qué seis puestos le da cada trabajo gasta el sitio de los nueve
		}
		for i := range casas * cuantos {
			if a.sitioNuevos(turno, turno, marca("buena", i%casas), 26<<10) == nil {
				entran += 2 // él y su arbitraje
			} else {
				fuera++
			}
		}
		llenarFinales(b.t, a, 0, entran)
	}
	queda, _ = a.faltanTrabajos(0, hasta-1)
	return fuera, queda
}

func TestTresDiasDeAtaqueNoGastanLaSemana(t *testing.T) {
	b := deVerdad(t)
	if fuera, queda := b.semana(b.as[0], 3*144, 10, 1); fuera > 0 || queda == 0 {
		t.Errorf("con tres días de ataque se quedan fuera %d trabajos de diez casas, y quedan por gastar %d", fuera, queda)
	}
}

func TestUnBarrioEnteroCabeSiHaySitio(t *testing.T) {
	b := deVerdad(t)
	if fuera, _ := b.semana(b.as[0], 0, 3, 6); fuera > 0 { // entran por las tres puertas, y cada una les pone su marca
		t.Errorf("sin nadie más, a 18 ordenadores que salen por la misma dirección se les rechazan %d trabajos en una semana", fuera)
	}
}

// Una puerta de fuera puede decir lo que quiera de quien trae: cuenta todo como suyo. Ni gasta el sitio de los que entran por otras ni se lleva más por inventarse redes.
func TestUnaPuertaQueMienteSoloGastaSuParte(t *testing.T) {
	b := deVerdad(t)
	a := b.as[0]
	desde, _ := b.r.Reglas.Turnos(0)
	malos, buenos := b.apuntados(a, "malo", 120, desde), b.apuntados(a, "bueno", 12, desde)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+2, 0)
	s := b.servir(0)
	c := a.trabajosDeAhora(desde)
	entran := 0
	for i, x := range malos {
		m := marca("inventada", i)
		if i%2 == 0 {
			m = marca("buena", i%12) // o las de otros, para gastarles lo suyo
		}
		if n, _, _ := enviar(t, s, "192.0.2.77", "/v1/objetos?de="+m, cuerpoSobre{vacio(x, desde)}); n == http.StatusOK {
			entran++
		}
	}
	if int64(entran) != c.libre+c.porRed {
		t.Errorf("una puerta que miente mete %d, y le tocan %d", entran, c.libre+c.porRed)
	}
	for i, x := range buenos {
		if n, d, _ := enviar(t, s, puertaDeRed, "/v1/objetos?de="+marca("buena", i), cuerpoSobre{vacio(x, desde)}); n != http.StatusOK {
			t.Fatalf("la casa %d, que entra por una puerta de red.json, se queda fuera: %d %s", i+1, n, d)
		}
	}
}

// Las altas se guardan siempre. A quinientas por turno, una sola persona llenaba en diez horas su parte de la memoria, y a partir de ahí no entraba casi nadie nuevo en semanas.
func TestUnaPersonaNoGastaLasAltasDeTodos(t *testing.T) {
	b := deVerdad(t)
	a := b.as[0]
	pone := 0
	alta := func(dia uint64, de string) bool {
		x := a.altasDeHoy()
		if a.porDia.mira(dia, de, x) >= 0 {
			return false
		}
		a.porDia.reparte(dia, de, x)
		pone++
		a.altas.Poner(&libro.Objeto{ID: fmt.Sprintf("%064x", pone), Tipo: tipos.TNodo, Quien: common.BigToAddress(big.NewInt(int64(pone))), Turno: 1, Alta: &libro.Alta{}})
		return true
	}
	for dia := range uint64(30) {
		for i := range 3000 {
			alta(dia, marca("mala", i%marcasDeUna))
		}
		for i := range 40 { // y diez casas con cuatro ordenadores
			if !alta(dia, marca("buena", i%10)) {
				t.Fatalf("el día %d no caben cuatro altas de una casa", dia+1)
			}
		}
		if a.topeAltas(false) < int64(a.l.AltasTurno) {
			t.Fatalf("en %d días, una sola persona ha llenado el sitio de las altas de todos: hay %d", dia+1, pone)
		}
	}
	if !alta(31, "") {
		t.Error("lo que no se sabe de dónde viene no se mira por redes")
	}
	// Y con altas de verdad, de las que llegan por una puerta.
	desde, _ := b.r.Reglas.Turnos(0)
	hoy, c, manda := uint64(b.reloj.ahora().Unix()/b.r.Red.Perfil.Dia), a.altasDeHoy(), 0
	entra := func(de string) bool {
		manda++
		n, e := b.post(0, "/v1/objetos?de="+de, cuerpoSobre{b.r.Nodo(fmt.Sprint("nuevo", manda)).Alta(desde+1, 1)}, nil)
		if n != http.StatusOK && (n != http.StatusTooManyRequests || e.Error != "lleno") {
			t.Fatal(n, e)
		}
		return n == http.StatusOK
	}
	for range c.libre + c.porRed - 1 { // hoy ya ha apuntado casi todas las suyas
		a.porDia.reparte(hoy, marca("mala", 0), c)
	}
	if !entra(marca("mala", 0)) || entra(marca("mala", 0)) || !entra(marca("buena", 0)) {
		t.Error("el alta que llega no gasta, o no mira, lo que le toca a su red en el día")
	}
}

// Cada puesto reparte por su cuenta, y a uno le puede entrar un trabajo y a otro no. Vale el que tiene seis acuses, y las cuentas les salen iguales a los nueve.
func TestConRepartosDistintosSalenLasMismasCuentas(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(8)
	desde, hasta := b.r.Reglas.Turnos(0)
	for i, a := range b.as {
		a.l.SinHistoria = int64(3+i%5) * 10_000 // caben unos pocos, y en cada uno distintos
	}
	finales, medias := 0, 0
	for turno := desde; turno < hasta; turno++ {
		b.reloj.en(b.r.Reglas.InicioTurno(turno+1)-1, 0)
		var l []tipos.Sobre
		for k, x := range nodos {
			s := x.Recibo(turno, 2)
			var f tipos.Final
			for i := range 9 { // cada puesto los recibe en otro orden y de otra red
				var y cuerpoAcuse
				j := (k*5 + i*4 + int(turno)) % 9
				if c, _ := b.post(j, "/v1/objetos?de="+marca("casa", (k+i)%4), cuerpoSobre{s}, &y); c == http.StatusOK {
					o := b.r.Leer(s)
					f.ID, f.T, f.Acuses = o.ID, o.Tipo, append(f.Acuses, y.Acuse)
				}
			}
			if len(f.Acuses) >= tipos.Quorum {
				enParalelo(t.Context(), 9, 9, func(i int) error { b.post(i, "/v1/finales", f, nil); return nil })
				finales, l = finales+1, append(l, s)
			} else if len(f.Acuses) > 0 {
				medias++
			}
		}
		b.sorteado(turno)
		b.confirmar(l...)
	}
	b.madurar(0)
	b.hastaPagada(0, 60)
	if r := b.iguales(0); r.Recibos != finales || finales == 0 || medias == 0 {
		t.Errorf("con %d finales y %d que se quedaron a medias, las cuentas tienen %d", finales, medias, r.Recibos)
	}
}
