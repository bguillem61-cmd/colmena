package asiento

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/motor"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	bolt "go.etcd.io/bbolt"
)

// publicos son los ficheros que dan las puertas. Cada puesto los pide por su cuenta.
type publicos struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (p *publicos) poner(b ...[]byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, x := range b {
		p.m[sobre.ID(x)] = x
	}
}

func (p *publicos) traer(_ context.Context, sha, _ string) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if b := p.m[sha]; b != nil {
		return b, nil
	}
	return nil, errors.New("no está")
}

func (b *banco) seguidor(p *publicos, reg vigencias.Registro) *vigencias.Seguidor {
	red := b.r.Red
	red.Contratos.Registro = sobre.Dir(redfalsa.Dir(b.r.Empresa)) // la cadena de mentira tiene Registro aunque esta red no diga dónde
	return vigencias.NuevoSeguidor(red, reg, p.traer, "", b.reg)
}

// conVigencias da a cada puesto sus propias reglas y su propia lectura del Registro. Los de ciegos no consiguen los ficheros.
func conVigencias(p *publicos, ciegos ...int) opcion {
	return func(_ *redfalsa.Opciones, b *banco) {
		antes := b.conf
		b.conf = func(i int, c *Config) {
			if antes != nil {
				antes(i, c)
			}
			q := p
			if slices.Contains(ciegos, i) {
				q = &publicos{m: map[string][]byte{}}
			}
			c.Reglas, c.Vigencias = b.reglasNuevas(), b.seguidor(q, b.mem)
			c.Vigencias.Seguir(c.Reglas)
		}
	}
}

// aprobar apunta en el Registro una vigencia que empieza en un turno, y la da a quien inventa el trabajo.
func (b *banco) aprobar(p *publicos, desde uint64, trabajos ...redfalsa.Trabajo) {
	b.t.Helper()
	v := vigencias.Vigencia{V: 1, Red: b.r.Red.Contratos.Liquidador, N: 1, Desde: desde}
	w := libro.Vigencia{Desde: desde}
	for _, x := range trabajos {
		p.poner(x.FCampana, x.FManifiesto, x.FBanco)
		v.Trabajos = append(v.Trabajos, vigencias.Trabajo{Tipo: vigencias.Intentos, Campana: x.SHACampana, Manifiesto: x.SHAManifiesto, FactorMil: x.Factor})
		w.Trabajos = append(w.Trabajos, x.Trabajo)
	}
	p.poner(v.Fichero())
	sha, _ := hex.DecodeString(sobre.ID(v.Fichero()))
	if err := b.mem.Aprobar(b.t.Context(), vigencias.Clave(1), [32]byte(sha), ""); err != nil {
		b.t.Fatal(err)
	}
	b.r.Reglas.PonerVigencias([]libro.Vigencia{w})
	b.mirarRegistro()
}

// mirarRegistro es lo que hace cada servidor de vez en cuando: a quien no consigue los ficheros no le sirve.
func (b *banco) mirarRegistro() {
	for _, a := range b.as {
		_ = a.c.Vigencias.Refrescar(b.t.Context())
	}
}

// La red cambia de modelo a mitad de una época. Lo hecho con cada uno se arbitra con el suyo, sin ir cambiando a cada rato, y todo se
// paga junto. Quien sigue con el de antes no entrega nada, quien dice usar el nuevo y no lo usa no cobra, y el puesto que no consigue
// saber qué ha cambiado no firma.
func TestCambioDeModeloEnMediaEpoca(t *testing.T) {
	p := &publicos{m: map[string][]byte{}}
	var mu sync.Mutex
	var usados []string
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(i int, c *Config) {
			if i == 0 {
				c.ClaveArbitro = b.r.Arbitro
				c.Motor = func(w *libro.Trabajo) motor.Motor {
					mu.Lock()
					defer mu.Unlock()
					usados = append(usados, w.SHAManifiesto)
					if w.SHAManifiesto == b.r.Red.Manifiesto {
						return nuevoModelo(0)
					}
					return nuevoModelo(1)
				}
			}
		}
	}, conVigencias(p, 8))
	nodos, e := b.conHistoria(5) // 0-2 cambian a tiempo, 3 se queda con el de antes, 4 dice usar el nuevo y usa el de antes
	g := b.r.Reglas
	desde, hasta := g.Turnos(e)
	cambia, otro := desde+3, b.r.Otro("otro", 500)
	b.reloj.en(g.InicioTurno(desde)+1, 0)
	viejas := b.r.Reglas.Vigencias()[0].Trabajos[0]
	b.aprobar(p, cambia, otro)
	de := map[string]int{}
	for x := desde; x < hasta; x++ {
		b.reloj.en(g.InicioTurno(x+1)-1, 0)
		b.mirarRegistro()
		for i, n := range nodos {
			m := nuevoModelo(0)
			if x >= cambia && i < 3 {
				m = nuevoModelo(1)
			}
			s := b.deVerdad(n, m, x, 1)
			if i == 3 && x >= cambia { // no se ha enterado
				g.PonerVigencias(nil)
				s = b.deVerdad(n, m, x, 1)
				g.PonerVigencias([]libro.Vigencia{{Desde: cambia, Trabajos: []*libro.Trabajo{otro.Trabajo}}})
				if c, r := b.post(0, "/v1/objetos", cuerpoSobre{s}, nil); c != http.StatusUnprocessableEntity || !strings.Contains(r.Detalle, "otra lista de ejercicios") {
					t.Fatalf("turno %d: %d %+v", x, c, r)
				}
				continue
			}
			f := b.entregar(s)
			if len(f.Acuses) < tipos.Quorum {
				t.Fatalf("turno %d, %s: %d acuses", x, n.Nombre, len(f.Acuses))
			}
			de[f.ID] = i
		}
	}
	mu.Lock()
	usados = nil
	mu.Unlock()
	b.reloj.en(g.LimiteDictamen(hasta-1)+15, 0) // el árbitro ha estado apagado: se lo encuentra todo junto
	b.pasos(3, 3)
	b.arbitrar()
	b.pasos(3, 3)
	b.arbitrar()
	mu.Lock()
	n := len(usados)
	if veces := len(slices.Compact(usados)); n < 35 || veces < 2 || veces > 4 { // dos pasadas, y en cada una los dos modelos
		t.Errorf("cambia de modelo %d veces para %d repeticiones", veces, n)
	}
	mu.Unlock()
	b.madurar(e)
	b.hastaPagada(e, 200)
	b.apagado[8].Store(true) // el que no sabe qué ha cambiado no puede tener las mismas cuentas
	b.iguales(e)
	cobran := map[string]int{}
	for k, l := range b.filas(e) {
		c := strings.Split(l, " ")
		if k[0] != 'r' {
			continue
		}
		i := de[c[1]]
		var x uint64
		fmt.Sscan(c[4], &x)
		o := b.r.Leer(func() tipos.Sobre { s, _ := b.as[0].alm.sobre(c[1]); return s }())
		if bien := c[5] == fmt.Sprint(b.posibles(o)) && c[5] != "0"; bien != (i != 4 || x < cambia) {
			t.Errorf("turno %d, %s: %s", x-desde, nodos[i].Nombre, l)
		}
		if x >= cambia {
			cobran["con el nuevo"]++
		} else {
			cobran["con el de antes"]++
		}
	}
	if cobran["con el nuevo"] != 16 || cobran["con el de antes"] != 15 {
		t.Fatalf("%v", cobran)
	}
	// Un punto del trabajo nuevo vale la mitad que uno del de antes.
	p100 := tipos.PuntosIntento(100, 1<<20)
	if viejas.Puntos(100, 1<<20) != p100 || otro.Puntos(100, 1<<20) != p100/2 {
		t.Fatal("el factor")
	}
	// El que no consigue los ficheros lo dice y no firma. Y si vuelve a tenerlos, hace las mismas cuentas que los demás.
	if _, err := b.as[8].calcular(t.Context(), e, nil, nil, nil); err == nil || !strings.Contains(err.Error(), "no sé con qué modelo tocaba trabajar") {
		t.Fatal(err)
	}
	// Desde fuera, igual.
	c := b.comprobador()
	c.Reglas, c.Vigencias = b.reglasNuevas(), b.seguidor(p, b.mem)
	c.Vigencias.Seguir(c.Reglas)
	if r, err := c.Epoca(t.Context(), e); err != nil || !r.Coincide {
		t.Fatal(err, r)
	}
	c.Reglas, c.Vigencias = b.reglasNuevas(), b.seguidor(&publicos{m: map[string][]byte{}}, b.mem)
	c.Vigencias.Seguir(c.Reglas)
	if r, err := c.Epoca(t.Context(), e); err == nil {
		t.Fatal("sin saber con qué se trabajó no puede decir ni que coincide ni que no", r)
	}
}

// Un puesto que todavía no sabe seguro con qué modelo se trabaja no rechaza un recibo para siempre: pide que se lo manden luego.
func TestReciboDeUnaVigenciaQueNoSeSabe(t *testing.T) {
	p := &publicos{m: map[string][]byte{}}
	b := nuevoBanco(t, conVigencias(p, 8))
	n := b.nodos(3)[0]
	desde, _ := b.r.Reglas.Turnos(0)
	b.aprobar(p, desde+3, b.r.Otro("otro", 1000))
	b.reloj.en(b.r.Reglas.InicioTurno(desde+4)-1, 0)
	s := n.Recibo(desde+3, 1)
	if c, r := b.post(0, "/v1/objetos", cuerpoSobre{s}, nil); c != http.StatusOK {
		t.Fatal(c, r)
	}
	if c, r := b.post(8, "/v1/objetos", cuerpoSobre{s}, nil); c != http.StatusServiceUnavailable || r.Error != "sin_cadena" {
		t.Fatal(c, r)
	}
}

// Quien se actualiza ya tenía recibos guardados por un programa que no apuntaba con qué se hicieron. Siguen valiendo: aquí son cuatro
// puestos, así que con otras cuentas no se podría pagar.
func TestRecibosDeUnProgramaAnterior(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	desde, _ := b.r.Reglas.Turnos(0)
	ids := b.turno(desde, nodos, 1)
	for i := range 4 {
		if err := b.as[i].alm.db.Update(func(tx *bolt.Tx) error {
			for _, id := range ids {
				var m map[string]any
				if _, err := leerJSON(tx, bFichas, idBytes(id), &m); err != nil {
					return err
				}
				r := m["o"].(map[string]any)["recibo"].(map[string]any)
				if r["campana"] == nil || r["manifiesto"] == nil {
					return fmt.Errorf("se esperaba con qué se hizo: %v", r)
				}
				delete(r, "campana")
				delete(r, "manifiesto")
				if err := ponerJSON(tx, bFichas, idBytes(id), m); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	b.madurar(0)
	b.hastaPagada(0, 80)
	r := b.iguales(0)
	if len(r.Pagos) != 3 {
		t.Fatalf("%d pagos", len(r.Pagos))
	}
}
