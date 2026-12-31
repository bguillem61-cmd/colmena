package asiento

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"testing"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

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
	if d := ocupado(t, a) - antes; d > a.l.SinHistoria*5/4 { // el fichero crece de 4 KB en 4 KB, según caigan los identificadores: con tan pocos puede pasarse algo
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
	if d := ocupado(t, a) - antes; d > int64(cuenta) || contado != int64(cuenta) {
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

// Cada respuesta que no se lee se tiene entera en la memoria. Con la lista de una semana de cien ordenadores, unas ciento cincuenta peticiones de una sola persona dejaban sin sitio a un servidor de 1 GB.
func TestLoQueNoSeLeeNoLlenaLaMemoria(t *testing.T) {
	b := bancoPublico(t, 0)
	a := b.as[0]
	desde, _ := b.r.Reglas.Turnos(0)
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1), 0)
	llenarFinales(t, a, 0, 100_000)
	s := b.servir(0)
	c := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	pide := func(origen, ruta string) *http.Response {
		r, _ := http.NewRequest("GET", s.URL+ruta, nil)
		r.Header.Set("X-Prueba-Origen", origen)
		x, err := c.Do(r) // solo llegan las cabeceras: el cuerpo lo lee quien quiera
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { x.Body.Close() })
		return x
	}
	antes, dadas := memoriaViva(), 0
	for range 40 {
		switch x := pide("203.0.113.7", "/v1/finales?epoca=0"); x.StatusCode {
		case http.StatusOK:
			dadas++
		case http.StatusServiceUnavailable:
		default:
			t.Fatal(x.Status)
		}
	}
	if d := memoriaViva() - antes; dadas > 2 || d > 30<<20 {
		t.Errorf("con 40 peticiones que nadie lee se dan %d y quedan ocupados %d MB", dadas, d>>20)
	}
	var l listaIDs // y los servidores de la red no esperan detrás
	if x := pide(puertaDeRed, "/v1/finales?epoca=0"); x.StatusCode != http.StatusOK || json.NewDecoder(x.Body).Decode(&l) != nil || len(l.IDs) != 100_000 {
		t.Errorf("a una puerta de red.json le da %s y %d finales", x.Status, len(l.IDs))
	}
}
