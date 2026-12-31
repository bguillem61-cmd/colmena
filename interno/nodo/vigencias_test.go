//go:build pruebas

package nodo

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/motor"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// registroFalso es el contrato Registro y los ficheros que dan las puertas.
type registroFalso struct {
	mu    sync.Mutex
	ahora func() time.Time
	m     map[[32]byte]cadena.Aprobacion
	f     map[string][]byte
}

func (r *registroFalso) Ahora(context.Context) (int64, error) { return r.ahora().Unix(), nil }
func (r *registroFalso) Aprobado(_ context.Context, que [32]byte) (cadena.Aprobacion, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.m[que], nil
}
func (r *registroFalso) traer(_ context.Context, sha, _ string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b := r.f[sha]; b != nil {
		return b, nil
	}
	return nil, errors.New("no está")
}

// cambiar aprueba otro modelo de mentira, con otros ejercicios, desde un turno. Lo saben los puestos y el Registro.
func (c *campo) cambiar(r *registroFalso, desde uint64, sha, aprendido string) libro.Vigencia {
	c.t.Helper()
	man := c.red.Manifiesto
	man.Modelo.Nombre, man.Modelo.Sha256, man.Parche = "Otro", sha, &tipos.Parche{Sha256: aprendido}
	var banco strings.Builder
	for i := range 30 {
		b, _ := json.Marshal(tipos.Ejercicio{ID: fmt.Sprintf("otro-%03d", i), Enunciado: fmt.Sprintf("Cuenta hasta %d.", i)})
		fmt.Fprintf(&banco, "%s\n", b)
	}
	bm, _ := json.Marshal(man)
	bb := []byte(banco.String())
	camp := c.red.Campana
	camp.Banco, camp.N, camp.Manifiesto, camp.Intentos = sobre.ID(bb), 30, sobre.ID(bm), 2
	bc, _ := json.Marshal(camp)
	v := vigencias.Vigencia{V: 1, Red: strings.ToLower(c.red.Red.Contratos.Liquidador), N: 1, Desde: desde,
		Trabajos: []vigencias.Trabajo{{Tipo: vigencias.Intentos, Campana: sobre.ID(bc), Manifiesto: sobre.ID(bm), FactorMil: 1000}}}
	w, err := libro.CargarTrabajo(sobre.ID(bc), sobre.ID(bm), 1000, bc, bm, bb)
	if err != nil {
		c.t.Fatal(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range [][]byte{bm, bb, bc, v.Fichero()} {
		r.f[sobre.ID(b)] = b
	}
	h, _ := hex.DecodeString(sobre.ID(v.Fichero()))
	r.m[vigencias.Clave(1)] = cadena.Aprobacion{SHA256: [32]byte(h), Cuando: r.ahora().Unix()}
	l := libro.Vigencia{Desde: desde, Trabajos: []*libro.Trabajo{w}}
	c.red.Reglas.PonerVigencias([]libro.Vigencia{l})
	return l
}

// Con el programa abierto, la red pasa a otro modelo. Nadie pierde un turno: el último con el de antes se entrega y se repasa, y en el
// primero con el nuevo ya se trabaja. Quien no puede con el nuevo lo dice, se da de baja y no hace nada más.
func TestCambiaDeModelo(t *testing.T) {
	const veces = 1.0 // un cuarto de turno, lo que hay para los repasos del cambio, son tres segundos de verdad: con menos, un ordenador lento no llega
	c := nuevoCampo(t, veces, 4, 1, 60, 2)
	c.red.Red.Contratos.Registro = "0x" + strings.Repeat("ee", 20)
	r := &registroFalso{ahora: c.red.Reloj.Ahora, m: map[[32]byte]cadena.Aprobacion{}, f: map[string][]byte{}}
	const sha, aprendido = "00f1000000000000000000000000000000000000000000000000000000000000", "0a20000000000000000000000000000000000000000000000000000000000000" // y lleva algo que ha aprendido la red
	ctx, fin := context.WithCancel(t.Context())
	defer fin()
	seg := vigencias.NuevoSeguidor(c.red.Red, r, r.traer, "", c.reg)
	go seg.Correr(ctx)

	type parte struct {
		dir    string
		cambio time.Time // cuándo dejó el modelo de antes
		n      *Nodo
	}
	partes := make([]parte, 4) // el último no puede con el nuevo
	var g sync.WaitGroup
	for i := range partes {
		cf := c.config(falsos.Clave(), falsos.Clave(), t.TempDir(), 2, 0)
		cf.Vigencias = seg
		g.Go(func() {
			for vuelta := 0; ; vuelta++ {
				n, err := Nuevo(cf)
				if err != nil {
					t.Error(err)
					return
				}
				partes[i].dir, partes[i].n = n.Dir(), n
				if err = n.Correr(ctx); !errors.Is(err, ErrOtroModelo) {
					if err != nil || vuelta != 1 {
						t.Errorf("%d: vuelta %d: %v", i, vuelta, err)
					}
					return
				}
				partes[i].cambio = c.red.Reloj.Ahora()
				if cf.Motor, _ = motor.FalsoDe(sha, aprendido); i == 3 {
					cf.Motor, cf.SinIA = nil, "La red usa ahora otra IA y no cabe aquí."
				}
			}
		})
	}
	ahora := func() uint64 { return partes[0].n.turno() }
	time.Sleep(time.Duration(30 / veces * float64(time.Second)))
	nueva := c.cambiar(r, ahora()+4, sha, aprendido)
	d, g0 := nueva.Desde, c.red.Reglas
	for ahora() < d+4 {
		time.Sleep(50 * time.Millisecond)
	}
	if e := partes[3].n.Estado(); e.Motivo != MSinTrabajo || !strings.Contains(e.Detalle, "no cabe aquí") {
		t.Errorf("%+v", e)
	}
	fin()
	g.Wait()

	hizo := map[string]map[uint64]string{} // ordenador → turno → campaña
	for _, s := range c.red.Finales(tipos.TRecibo) {
		var x tipos.Recibo
		c.leerCuerpo(s, &x)
		if o, err := g0.Leer(s); err != nil || g0.Defecto(o) != "" {
			t.Fatal("ha entregado un recibo que no vale", err)
		}
		if hizo[x.Nodo] == nil {
			hizo[x.Nodo] = map[uint64]string{}
		}
		hizo[x.Nodo][x.Turno] = x.Campana
	}
	vieja, otra := g0.Vigencias()[0].Trabajos[0].SHACampana, nueva.Trabajos[0].SHACampana
	hasta := time.Unix(azar.Instante(g0.RondaRepaso(d-1)), 0)
	for i, p := range partes {
		for _, x := range []uint64{d - 2, d - 1} {
			if hizo[p.dir][x] != vieja {
				t.Errorf("%d: en el turno %d antes del cambio no ha entregado", i, d-x)
			}
		}
		for _, x := range []uint64{d, d + 1, d + 2} {
			if quiero := map[bool]string{true: "", false: otra}[i == 3]; hizo[p.dir][x] != quiero {
				t.Errorf("%d: en el turno %d después del cambio ha entregado «%.8s»", i, x-d, hizo[p.dir][x])
			}
		}
		if p.cambio.Before(hasta) || p.cambio.After(time.Unix(g0.InicioTurno(d+1), 0)) {
			t.Errorf("%d: cambia a las %s; el sorteo de lo último era a las %s", i, p.cambio, hasta)
		}
	}
	repasados := map[uint64]int{}
	for _, x := range c.dictamenes() {
		if x.Veredicto != "bien" {
			t.Errorf("turno %d: %s", int64(x.Turno-d), x.Veredicto)
		}
		repasados[x.Turno]++
	}
	// Lo normal son 12 con el de antes (cuatro recibos, los otros tres ordenadores) y 6 con el nuevo (tres recibos, los otros dos). Con un solo
	// procesador para todo, alguno no llega a repasar el último turno.
	if repasados[d-1] < 8 || repasados[d] < 4 {
		t.Errorf("se repasa lo del último turno con el modelo de antes, y lo del primero (%d) con el nuevo: %v", d, repasados)
	}
	bajas := map[string]uint64{}
	for _, s := range c.red.Finales(tipos.TNodo) {
		var a tipos.Nodo
		if c.leerCuerpo(s, &a); a.Huecos == 0 {
			b, _ := sobre.Abrir(s, tipos.TNodo)
			bajas[sobre.Dir(b.Quien)] = a.Desde
		}
	}
	for i, p := range partes {
		if b, hay := bajas[p.dir]; hay != true || (i == 3) != (b <= d+2) {
			t.Errorf("%d: baja en el turno %d", i, int64(b-d))
		}
	}
}
