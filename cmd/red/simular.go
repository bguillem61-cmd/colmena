package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"runtime"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

func init() {
	ordenes["simular"] = orden{"SIMULACIÓN: mide si las cuentas aguantan muchos ordenadores inventados", correrSimular}
}

const avisoSimulacion = `SIMULACIÓN. Ordenadores, cuentas y trabajos son inventados: nadie ha trabajado, no hay red y no se crea
ninguna moneda. Solo mide si los sorteos y las cuentas de verdad aguantan tantos ordenadores en esta máquina.
`

// azarInventado sale de la semilla de la simulación, nunca del sorteo público.
func azarInventado(ronda uint64) ([32]byte, bool) {
	return sha256.Sum256(binary.BigEndian.AppendUint64([]byte("SIMULACION"), ronda)), true
}

func dirInventada(que string, i int) common.Address {
	h := sha256.Sum256(fmt.Appendf(nil, "SIMULACION/%s/%d", que, i))
	return common.Address(h[:20])
}

func idInventado(que string, a, b uint64) string {
	h := sha256.Sum256(fmt.Appendf(nil, "SIMULACION/%s/%d/%d", que, a, b))
	return hex.EncodeToString(h[:])
}

func correrSimular(ctx context.Context, args []string) error {
	op := opciones("simular")
	nodos := op.Int("nodos", 1000, "ordenadores inventados que ayudan")
	cuentas := op.Int("cuentas", 0, "cuentas donde cobran; 0 = una por ordenador")
	turnos := op.Int("turnos", 2, "turnos de trabajo dentro de una época")
	huecos := op.Int("huecos", 2, "tareas por ordenador y turno")
	intentos := op.Int("intentos", 4, "intentos por tarea")
	if err := leer(op, args); err != nil {
		return err
	}
	if *cuentas == 0 {
		*cuentas = *nodos
	}
	switch {
	case op.NArg() > 0:
		return malUso("sobra «%s»", op.Arg(0))
	case *nodos < 2 || *nodos > 1_000_000:
		return malUso("--nodos debe estar entre 2 y 1000000")
	case *cuentas < 1 || *cuentas > *nodos:
		return malUso("--cuentas debe estar entre 1 y el número de ordenadores")
	case *turnos < 1 || *turnos > 1000 || *huecos < 1 || *huecos > tipos.MaxHuecos || *intentos < 1 || *intentos > 64:
		return malUso("--turnos (1 a 1000), --huecos (1 a %d) o --intentos (1 a 64) fuera de límites", tipos.MaxHuecos)
	}
	fmt.Print(avisoSimulacion)
	s, err := prepararSimulacion(*nodos, *cuentas, *turnos, *huecos, *intentos)
	if err != nil {
		return err
	}
	fmt.Printf("\nInventado: %d ordenadores, %d cuentas, %d turnos, %d tareas por turno, %d intentos por tarea.\n", *nodos, *cuentas, *turnos, *huecos, *intentos)
	return s.correr(ctx)
}

type simulacion struct {
	reglas                                    *libro.Reglas
	nodos                                     []common.Address
	cuentas, turnos, huecos, intentos, fichas int
	primero                                   uint64
	historia                                  *libro.Referencia // todas las cuentas ya tenían trabajo pagado
}

// epocaSimulada es la primera en la que ya repasan los voluntarios.
const epocaSimulada = libro.EpocasHistoria

func prepararSimulacion(nodos, cuentas, turnos, huecos, intentos int) (*simulacion, error) {
	p := perfil.Perfiles["definitivo"]
	t0 := azar.Ronda(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Unix())/p.RondasTurno + 1 // empieza la red
	s := &simulacion{cuentas: cuentas, turnos: turnos, huecos: huecos, intentos: intentos, fichas: 300, historia: &libro.Referencia{Puntos: map[common.Address]int64{}}}
	for i := range cuentas {
		s.historia.Puntos[dirInventada("cuenta", i)] = int64(1000 + i*37%9000)
	}
	red := perfil.Red{V: 1, Perfil: p, Azar: "drand", Manifiesto: idInventado("manifiesto", 0, 0),
		Contratos: perfil.Contratos{Liquidador: dirInventada("contrato", 0).Hex(), Fondo: dirInventada("contrato", 1).Hex(), Genesis: sorteo.InicioTurno(t0, p.RondasTurno)}}
	for i := range tipos.NumPuestos {
		red.Puestos = append(red.Puestos, perfil.Puesto{Dir: dirInventada("puesto", i).Hex()})
	}
	banco := make([]string, 5000)
	for i := range banco {
		banco[i] = fmt.Sprintf("simulacion-%d", i)
	}
	var man tipos.Manifiesto
	man.Muestreo.TMil = 1000
	man.Umbrales = tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 1000}
	var err error
	s.reglas, err = libro.NuevasReglas(red, tipos.Campana{V: 1, Tipo: "intentos", N: len(banco), Intentos: intentos, MaxFichas: tipos.MaxFichas, Manifiesto: red.Manifiesto}, man, banco)
	if err != nil {
		return nil, err
	}
	s.primero, _ = s.reglas.Turnos(epocaSimulada)
	for i := range nodos {
		s.nodos = append(s.nodos, dirInventada("nodo", i))
	}
	return s, nil
}

func (s *simulacion) correr(ctx context.Context) error {
	finales, mide, err := s.trabajo(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("  Sorteo de tareas de un turno:   %s\n", mide.tareas)
	porRepaso := mide.repasos / time.Duration(mide.muestra)
	turno := porRepaso * time.Duration(len(s.nodos))
	dura := time.Duration(s.reglas.Red.Perfil.RondasTurno*azar.Periodo) * time.Second
	fmt.Printf("  Sorteo de quién repasa:         %s por recibo; %s por turno (un turno dura %s)\n", porRepaso, turno.Round(time.Millisecond), dura)
	if turno > dura/2 {
		fmt.Printf("  LÍMITE: con tantos ordenadores este sorteo ocupa más de medio turno. Habría que repartirlos en grupos.\n")
	}

	var antes, despues runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&antes)
	ini := time.Now()
	en := libro.Entrada{Epoca: epocaSimulada, Finales: finales, Azar: azarInventado, Referencia: s.historia, Presupuesto: cadena.PresupuestoDe(new(big.Int), epocaSimulada)}
	c, err := s.reglas.Cerrar(en)
	if err != nil {
		return fmt.Errorf("las cuentas han fallado: %w", err)
	}
	tarda := time.Since(ini)
	runtime.ReadMemStats(&despues)
	fmt.Printf("  Cuentas de la época:            %s para %d objetos; memoria pedida %d MB\n", tarda.Round(time.Millisecond), len(finales), (despues.TotalAlloc-antes.TotalAlloc)>>20)
	cobran, repasos := 0, 0
	for _, f := range c.Filas {
		if f.Tipo == tipos.TDictamen {
			repasos++
		} else if f.Puntos > 0 {
			cobran++
		}
	}
	fmt.Printf("  Texto del resumen:              %.1f MB, %d cuentas con pago por %d trabajos y %d repasos\n", float64(len(c.Resumen))/1e6, len(c.Pagos), cobran, repasos)
	if c.Motivo != "" {
		return fmt.Errorf("en la simulación no cobra nadie: %s", c.Motivo)
	}
	// Las mismas cuentas en otro orden deben dar los mismos bytes.
	for i, j := 0, len(finales)-1; i < j; i, j = i+1, j-1 {
		finales[i], finales[j] = finales[j], finales[i]
	}
	d, err := s.reglas.Cerrar(en)
	if err != nil {
		return err
	}
	if d.Datos != c.Datos || d.Raiz != c.Raiz {
		return errors.New("FALLO: las mismas cuentas en otro orden no dan lo mismo")
	}
	suma := new(big.Int)
	for _, p := range c.Pagos {
		suma.Add(suma, p.Nuevas)
	}
	if t := new(big.Int).Mul(c.Unidades, big.NewInt(17)); suma.Cmp(t) != 0 {
		return fmt.Errorf("FALLO: se reparten %s y debían ser %s", suma, t)
	}
	fmt.Println("  Repetidas en otro orden:        idénticas, y el reparto suma exacto")
	fmt.Printf("  Tamaño de un recibo:            %d bytes sin comprimir\n", s.tamanoRecibo())
	fmt.Println("\nSIMULACIÓN terminada. Nada de esto ha ocurrido de verdad.")
	return nil
}

type medidas struct {
	tareas, repasos time.Duration
	muestra         int
}

// trabajo inventa altas, recibos y repasos bien formados. Los sorteos son los de verdad.
func (s *simulacion) trabajo(ctx context.Context) ([]libro.Cerrado, medidas, error) {
	var m medidas
	r := s.reglas
	var f []libro.Cerrado
	altas := libro.NuevasAltas()
	for i, n := range s.nodos {
		o := &libro.Objeto{ID: idInventado("alta", uint64(i), 0), Tipo: tipos.TNodo, Quien: n, Turno: s.primero,
			Alta: &libro.Alta{Cuenta: dirInventada("cuenta", i%s.cuentas), Huecos: s.huecos}}
		altas.Poner(o)
		f = append(f, libro.Cerrado{O: o, Ms: (r.InicioTurno(s.primero) - 60) * 1000})
	}
	activos := altas.PorCuenta(s.primero)
	for t := s.primero; t < s.primero+uint64(s.turnos); t++ {
		if err := ctx.Err(); err != nil {
			return nil, m, err
		}
		az, _ := azarInventado(r.RondaTareas(t))
		ini := time.Now()
		recibos := make([]*libro.Objeto, len(s.nodos))
		for i, n := range s.nodos {
			o := &libro.Objeto{ID: idInventado("recibo", t, uint64(i)), Tipo: tipos.TRecibo, Quien: n, Turno: t, Recibo: &libro.Recibo{Campana: r.Red.Campana, Manifiesto: r.Red.Manifiesto}}
			for j := range s.huecos {
				_, e := r.Vigencia(t).Trabajos[0].Ejercicio(r.Liquidador, t, az, n, j)
				x := libro.Tarea{E: e}
				for a := range s.intentos {
					n := s.fichas/2 + (i*31+j*17+a*7)%s.fichas
					x.N, x.W = append(x.N, int32(n)), append(x.W, tipos.MaxEvidencia(n))
				}
				o.Recibo.Tareas = append(o.Recibo.Tareas, x)
			}
			recibos[i] = o
			f = append(f, libro.Cerrado{O: o, Ms: r.LimiteRecibo(t) * 1000})
		}
		m.tareas = time.Since(ini)
		// Con muchos ordenadores solo se repasa una parte: el coste de cada recibo es el mismo.
		az2, _ := azarInventado(r.RondaRepaso(t))
		cuantos := min(len(recibos), 20000)
		ini = time.Now()
		h := s.historia.Historia()
		for i, o := range recibos[:cuantos] {
			cuenta := dirInventada("cuenta", i%s.cuentas)
			x, hay := r.Toca(az2, o, cuenta)
			if !hay {
				continue
			}
			q := o.Recibo.Tareas[x.J]
			for k, quien := range r.Repasan(az2, o, cuenta, h, activos) {
				f = append(f, libro.Cerrado{Ms: r.LimiteDictamen(t) * 1000, O: &libro.Objeto{ID: idInventado(fmt.Sprintf("dictamen%d", k), t, uint64(i)), Tipo: tipos.TDictamen, Quien: quien, Turno: t,
					Dictamen: &libro.Dictamen{Recibo: o.ID, J: x.J, A: x.A, Veredicto: libro.Bien, N: int(q.N[x.A]), SumaW: 3 * q.W[x.A], SumaE: q.W[x.A], SumaM: 100}}})
			}
		}
		m.repasos, m.muestra = time.Since(ini), cuantos
	}
	return f, m, nil
}

func (s *simulacion) tamanoRecibo() int {
	r := tipos.Recibo{V: 1, Red: dirInventada("contrato", 0).Hex(), Turno: s.primero, Manifiesto: idInventado("manifiesto", 0, 0), Campana: idInventado("campana", 0, 0), Motor: "b13368", Clase: "cpu-x64"}
	for j := range s.huecos {
		t := tipos.Tarea{J: j, E: "simulacion-1234"}
		for range s.intentos {
			x := tipos.Intento{X: "eog", W: tipos.MaxEvidencia(s.fichas)}
			for i := range s.fichas {
				x.F = append(x.F, int32(i*811%262144))
			}
			t.R = append(t.R, x)
		}
		r.Tareas = append(r.Tareas, t)
	}
	b, err := json.Marshal(r)
	if err != nil {
		return 0
	}
	return len(b)
}
