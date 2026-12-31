package asiento

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Siete semanas seguidas con los plazos de la moneda de verdad: un DIA son 86.400 segundos y un turno, diez minutos. Cada noche se reinician los tres servidores, uno detrás de otro, como al ponerles los parches:
// nada que tenga que durar días puede estar solo en la memoria. Cada semana hay trabajo, una carrera que sigue a la anterior y una nota aprobada, y cada una se tiene que pagar a los 41 días de empezar. La cadena, las
// carreras y las respuestas son de mentira; los puestos, las cuentas, los plazos y el disco, los de verdad.
func TestSieteSemanasConLosPlazosDeVerdad(t *testing.T) {
	if os.Getenv("LARGAS") == "" {
		t.Skip("tarda unos minutos: LARGAS=1")
	}
	real := perfil.Perfiles["definitivo"]
	x := nuevaAula(t, func(p *perfil.Perfil) {
		p.Dia, p.RondasTurno, p.MinNodosPago = real.Dia, real.RondasTurno, real.MinNodosPago
	})
	ctx, ficheros := t.Context(), map[string][]byte{}
	registro := "0x" + strings.Repeat("5", 40)
	pone := func(a *Asiento) {
		a.c.Red.Contratos.Registro = registro
		a.c.Memoria = 1 << 30 // un servidor de los pequeños: a una red de este tamaño no la frenan sus topes
		a.c.Traer = func(_ context.Context, sha, _ string) ([]byte, error) {
			if b := ficheros[sha]; b != nil {
				return b, nil
			}
			return nil, errors.New("no está")
		}
	}
	for _, a := range x.as {
		pone(a)
	}
	const semanas = 7
	const hora = 3600
	reglas, dia := x.r.Reglas, x.r.Red.Perfil.Dia
	nodos := x.nodos(3)
	a, b, c := x.alumno("a"), x.alumno("b"), x.alumno("c")
	var us []string
	var ca *falsa.Carrera
	dicen, pagan := []int64{6000, 8000, 7000, 12_000, 13_000, 12_500, 20_000}, []int64{6000, 2000, 0, 4000, 1000, 0, 7000}
	pagada, fin := map[uint32]int64{}, reglas.InicioEpoca(0)+(semanas*7+41)*dia
	proximaHora := reglas.InicioEpoca(0)
	horas := func(hasta int64) {
		for ; proximaHora <= hasta; proximaHora += hora {
			if x.reloj.ahora().Unix() < proximaHora {
				x.reloj.en(proximaHora, 0)
			}
			x.pasos(1, 0)
			if p, err := x.mem.ProximaEpoca(ctx); err != nil {
				t.Fatal(err)
			} else {
				for e := range p {
					if pagada[e] == 0 {
						pagada[e] = x.reloj.ahora().Unix()
						t.Logf("semana %d: pagada el día %.2f desde que empezó", e, float64(pagada[e]-reglas.InicioEpoca(e))/float64(dia))
					}
				}
			}
		}
	}
	for d := int64(0); reglas.InicioEpoca(0)+d*dia < fin; d++ {
		hoy, e, dentro := reglas.InicioEpoca(0)+d*dia, uint32(d/7), d%7
		if e < semanas {
			if dentro == 0 { // otro puesto abre la carrera de esta semana, desde donde acabó la anterior
				if ca == nil {
					ca = falsa.Nueva(t.TempDir(), "semana 0", x.r.Puestos[0], "")
				} else {
					ca = ca.Tras(t.TempDir(), fmt.Sprint("semana ", e), x.r.Puestos[int(e)%9], 7)
				}
				s := httptest.NewServer(ca)
				t.Cleanup(s.Close)
				if us = append(us, s.URL); len(us) > 5 { // las mesas guardan las cinco últimas
					us = us[1:]
				}
				x.todas(us...)
			}
			horas(hoy + 11*hora)
			x.entregar(nodos[0].Alta(reglas.TurnoEn(hoy+12*hora), 1+int(d%5))) // uno se apaga y se enciende cada día
			ca.Paso(1000*(hoy+11*hora+60), dentro == 6, []falsa.Aporte{{Quien: a, Fichas: 60, Por: b}, {Quien: b, Fichas: 50, Por: c}, {Quien: c, Fichas: 50, Por: a}})
			x.turno(reglas.TurnoEn(hoy+12*hora), nodos, 1)
		}
		if w := (d - 21) / 7; d >= 21 && (d-21)%7 == 0 && w < semanas { // su nota, aprobada a los 14 días de acabar la semana
			sha := func(que string) string { return sobre.ID([]byte(fmt.Sprint(que, w))) }
			q := x.carreraDe(t, uint32(w))
			f := notas.Nota{V: 1, Red: strings.ToLower(x.r.Red.Contratos.Liquidador), Semana: uint32(w), Carrera: q[0], Apunte: q[1], Despues: sha("lo aprendido"), Ronda: 1, Examen: sha("el examen"), Donde: "https://ejemplo.invalid/x", Mejora: dicen[w]}.Fichero()
			ficheros[sobre.ID(f)] = f
			crudo, _ := hex.DecodeString(sobre.ID(f))
			if err := x.mem.Aprobar(ctx, notas.Clave(uint32(w)), [32]byte(crudo), ""); err != nil {
				t.Fatal(err)
			}
		}
		horas(hoy + 22*hora)
		for s := range 3 { // los parches: cada servidor, a su hora
			for i := s; i < tipos.NumPuestos; i += 3 {
				x.cerrar(i)
			}
			for i := s; i < tipos.NumPuestos; i += 3 {
				x.abrir(i)
				pone(x.as[i])
			}
			x.reloj.mas(10 * time.Minute)
			x.pasos(1, 0)
		}
		horas(hoy + 23*hora)
	}
	for w := range uint32(semanas) {
		if pagada[w] == 0 {
			t.Fatalf("la semana %d no se ha pagado nunca", w)
		}
		if n := float64(pagada[w]-reglas.InicioEpoca(w)) / float64(dia); n < 37 || n > 42 {
			t.Errorf("la semana %d se paga el día %.2f", w, n)
		}
		r := x.iguales(w)
		if y := r.Ensenado; y == nil || y.Nota == "" || y.Mejora != pagan[w] || y.T == 0 || len(y.Cuentas) != 3 || r.Recibos != 21 || len(r.Pagos) != 6 {
			t.Errorf("semana %d: recibos %d, pagos %d, enseñado %+v", w, r.Recibos, len(r.Pagos), y)
		}
	}
	for i, p := range x.as { // de las semanas ya borradas no queda en la memoria más que el alta que valía al final
		desde, l := p.altasDesde(), p.altas.De(nodos[0].Dir())
		if e, _ := reglas.EpocaDeTurno(desde); e == 0 || len(l) < 2 || l[0].Turno > desde || l[1].Turno <= desde {
			t.Errorf("puesto %d: lo más viejo que guarda es de la semana %d, y del que se enciende cada día tiene %d altas en la memoria", i+1, e, len(l))
		}
		if y := string(js(p.Estado().Problemas)); strings.Contains(y, "más memoria") {
			t.Errorf("puesto %d: %s", i+1, y)
		}
	}
}

// carreraDe es la carrera de una semana y su último apunte, según lo que guarda un puesto.
func (x *aula) carreraDe(t *testing.T, e uint32) [2]string {
	t.Helper()
	desde, hasta, _ := tramoDe(x.r.Reglas, e)
	for _, u := range x.g[4].Todas() {
		if u.Registros.Tiene(desde, hasta) {
			return [2]string{u.Conf.ID, u.Registros.Ultimo()}
		}
	}
	t.Fatalf("nadie guarda la carrera de la semana %d", e)
	return [2]string{}
}
