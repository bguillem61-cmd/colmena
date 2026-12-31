package asiento

import (
	"fmt"
	"math/big"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Cuánto aguanta el reparto por redes, según las que junte quien ataca. Es una medida, no una promesa: se escribe y no se exige nada, salvo lo que se dice de una persona sola.
func TestMedidaDelRepartoPorRedes(t *testing.T) {
	for _, disco := range []int64{19, 70} { // GB libres: los servidores de 25 y los de 80
		for _, x := range []struct{ marcas, casas int }{{0, 100}, {4, 100}, {8, 100}, {16, 100}, {32, 100}, {80, 100}} {
			b := deVerdad(t)
			a := b.as[0]
			a.disco.libre.Store(disco << 30)
			if disco > 19 {
				a.c.Memoria = 3900 << 20
			}
			desde, _ := b.r.Reglas.Turnos(0)
			for i := range 4000 { // vacíos, repartidos entre sus marcas
				if x.marcas > 0 {
					a.sitioNuevos(desde, desde, marca("mala", i%x.marcas), 408+porGuardado)
				}
			}
			normales, tarjetas := 0, 0
			for i := range x.casas {
				if a.sitioNuevos(desde, desde, marca("buena", i), 187<<10+porGuardado) == nil {
					tarjetas++
				}
			}
			a.cuotas = cuotas{}
			for i := range 4000 {
				if x.marcas > 0 {
					a.sitioNuevos(desde, desde, marca("mala", i%x.marcas), 408+porGuardado)
				}
			}
			for i := range x.casas * 10 {
				if a.sitioNuevos(desde, desde, marca(fmt.Sprint("buena", i/256), i%256), 26<<10+porGuardado) == nil {
					normales++
				}
			}
			t.Logf("%d GB libres, %d marcas atacando: en un turno caben %d ordenadores normales, o %d con tarjeta gráfica", disco, x.marcas, normales, tarjetas)
		}
	}
}

// Si a unos puestos les entra un trabajo y a otros no, las cuentas salen iguales: con seis acuses es de todos, y los que lo rechazaron lo copian; con menos no es de nadie. Es lo que pasa mientras se actualizan de uno en uno.
func TestUnosLoRechazanYLasCuentasSalenIguales(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(4)
	desde, hasta := b.r.Reglas.Turnos(0)
	for _, i := range []int{6, 7, 8} { // estos tres no cogen trabajo de nadie nuevo
		b.as[i].l.SinHistoria = 1
	}
	finales, nada := 0, 0
	for x := desde; x < hasta; x++ {
		b.reloj.en(b.r.Reglas.InicioTurno(x+1)-1, 0)
		var l []tipos.Sobre
		for _, n := range nodos[:3] {
			l = append(l, n.Recibo(x, 1))
			if f := b.entregar(l[len(l)-1]); len(f.Acuses) == tipos.Quorum {
				finales++
			}
		}
		// El cuarto solo consigue entrar en tres.
		if f := b.acuses(nodos[3].Recibo(x, 1), 0, 1, 2); len(f.Acuses) == 3 {
			nada++
		}
		b.sorteado(x)
		b.confirmar(l...)
	}
	if finales != 3*int(hasta-desde) || nada != int(hasta-desde) {
		t.Fatalf("de %d trabajos, %d llevan seis acuses; de los otros, %d llevan tres", 3*(hasta-desde), finales, nada)
	}
	b.madurar(0)
	b.hastaPagada(0, 200)
	r := b.iguales(0) // los nueve, también los que lo rechazaron todo
	b.cobrado(r)
	if r.Recibos != 3*int(hasta-desde) || len(r.Pagos) != 3 {
		t.Errorf("salen %d trabajos y %d pagos", r.Recibos, len(r.Pagos))
	}
}

// En las últimas horas de cada semana, tampoco: el tope de todos repartía lo que faltaba entre los turnos de un día, aunque quedaran menos, y bajaba de lo que coge una persona sola.
func TestAlFinalDeLaSemanaTampocoDejaFueraALosDemas(t *testing.T) {
	b := deVerdad(t)
	a := b.as[0]
	_, hasta := b.r.Reglas.Turnos(0)
	llenarFinales(t, a, 0, 33_000)
	fuera, vienen := 0, 0
	for turno := hasta - 150; turno < hasta; turno++ {
		entran := 0
		for i := range 200 {
			if a.sitioNuevos(turno, turno, marca("mala", i%marcasDeUna), 408+porGuardado) == nil {
				entran++
			}
		}
		for i := range 10 {
			if vienen++; a.sitioNuevos(turno, turno, marca("buena", i), 26<<10+porGuardado) == nil {
				entran += 2 // él y su arbitraje
			} else {
				fuera++
			}
		}
		llenarFinales(t, a, 0, entran)
	}
	if fuera > vienen/10 { // entre los dos gastan más de lo que quedaba: en los últimos turnos ya no hay
		t.Errorf("en el último día de la semana se quedan fuera %d trabajos de verdad de %d", fuera, vienen)
	}
	if n, _ := a.faltanTrabajos(0, hasta); n < 0 {
		t.Error("se ha pasado de lo que cabe")
	}
}

// Al reiniciar un puesto se olvida lo gastado por cada red en ese turno y en ese DIA, pero no lo que ya hay guardado: lo de la semana sale del disco.
func TestAlReiniciarNoSeVuelveAGastarLaSemana(t *testing.T) {
	b := deVerdad(t)
	desde, _ := b.r.Reglas.Turnos(0)
	llenarFinales(t, b.as[0], 0, 20_000)
	antes := b.as[0].topeTrabajos(0, desde)
	b.cerrar(0)
	b.abrir(0)
	a := b.as[0]
	a.vecMu.Lock()
	a.vecinos[3], a.vecinos[6] = nil, nil
	a.vecMu.Unlock()
	if n := a.topeTrabajos(0, desde); n != antes || n > 200 {
		t.Errorf("antes de reiniciar cabían %d por turno, y después %d", antes, n)
	}
}

// Las altas, con varias redes: cuántos días tarda en llenarse el sitio de todos, y si mientras tanto una casa puede apuntar los suyos.
func TestMedidaDeLasAltasPorRedes(t *testing.T) {
	for _, marcas := range []int{8, 16, 32, 80} {
		b := deVerdad(t)
		a := b.as[0]
		pone, dias, fuera := 0, 0, 0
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
		for dia := range uint64(40) {
			for i := range 20_000 {
				alta(dia, marca("mala", i%marcas))
			}
			for i := range 40 {
				if !alta(dia, marca("buena", i%10)) {
					fuera++
				}
			}
			if a.topeAltas(false) >= int64(a.l.AltasTurno) {
				dias++
			}
		}
		t.Logf("%d marcas: en 40 días ponen %d altas; %d días sin frenar a nadie; de 1.600 altas de diez casas se rechazan %d", marcas, pone, dias, fuera)
	}
}
