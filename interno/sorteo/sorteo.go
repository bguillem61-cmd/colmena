// Paquete sorteo: quién hace qué, decidido por el azar público. Solo números enteros.
package sorteo

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"slices"

	"colmena/interno/azar"

	"github.com/ethereum/go-ethereum/common"
)

func u16(n int) []byte    { return binary.BigEndian.AppendUint16(nil, uint16(n)) }
func u64(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }

func resumen(partes ...[]byte) [32]byte {
	h := sha256.New()
	for _, p := range partes {
		h.Write(p)
	}
	var r [32]byte
	h.Sum(r[:0])
	return r
}

// --- Turnos: cada RondasTurno rondas de drand empieza un turno para todos a la vez. ---

func TurnoDe(ronda, rondasTurno uint64) uint64      { return ronda / rondasTurno }
func RondaDeTurno(turno, rondasTurno uint64) uint64 { return turno * rondasTurno }
func InicioTurno(turno, rondasTurno uint64) int64   { return azar.Instante(turno * rondasTurno) }

// EpocaDe devuelve la época (7 DIA) a la que pertenece un turno, o false si es anterior al inicio.
func EpocaDe(turno, rondasTurno uint64, genesis, dia int64) (uint32, bool) {
	t := InicioTurno(turno, rondasTurno) - genesis
	if t < 0 {
		return 0, false
	}
	return uint32(t / (7 * dia)), true
}

// --- Reparto de tareas ---

// SemillaTarea decide el ejercicio del hueco j de un nodo en un turno. Nadie puede elegirlo.
func SemillaTarea(red common.Address, turno uint64, az [32]byte, nodo common.Address, j int) [32]byte {
	return resumen([]byte("rv1/tarea"), red[:], u64(turno), az[:], nodo[:], u16(j))
}

// Indice del ejercicio dentro del banco.
func Indice(sem [32]byte, n int) int {
	return int(binary.BigEndian.Uint64(sem[:8]) % uint64(n))
}

// SemillaIntento fija el ruido del intento a del hueco j de un nodo en un turno.
//   - Lleva el nodo y el hueco: dos ordenadores con el mismo ejercicio hacen trabajos distintos. Nadie
//     cobra dos veces una sola cuenta ni puede copiar la de otro, y más ordenadores dan más intentos.
//   - Lleva el azar público del turno (az, el de la ronda T·N): sin él se podrían conocer hoy las
//     respuestas de dentro de un año y preparar un banco de ejercicios con trampa.
//
// Todo es público: cualquiera puede repetir un intento, también uno que no se entregó.
func SemillaIntento(ejercicio, manifiesto string, turno uint64, az [32]byte, nodo common.Address, j, a int) (int64, error) {
	m, err := hex.DecodeString(manifiesto)
	if err != nil || len(m) != 32 {
		return 0, errors.New("manifiesto no válido")
	}
	e := sha256.Sum256([]byte(ejercicio))
	r := resumen([]byte("rv1/intento"), e[:], m, u64(turno), az[:], nodo[:], u16(j), u16(a))
	return int64(binary.LittleEndian.Uint64(r[:8])), nil
}

// --- Repaso por historia (sección 4 del protocolo) ---

// MaxRevisores: cuántos ordenadores pueden repasar un recibo. Cobran todos los que acierten.
const MaxRevisores = 3

// PesoBase de un intento en el sorteo de lo que se repasa, además de sus puntos: también se miran los
// que no cobran, para que nadie los rellene con cualquier cosa.
const PesoBase = 8

// Que elige qué intento de un recibo se repasa. puntos son los de cada intento, por orden de tarea y de
// intento. Devuelve su posición en esa lista, o -1 si está vacía.
func Que(az [32]byte, recibo string, puntos []int64) int {
	var suma uint64
	for _, p := range puntos {
		suma += PesoBase + uint64(p)
	}
	if suma == 0 {
		return -1
	}
	r := resumen([]byte("rv1/que"), az[:], []byte(recibo))
	x := binary.BigEndian.Uint64(r[:8]) % suma
	for i, p := range puntos {
		w := PesoBase + uint64(p)
		if x < w {
			return i
		}
		x -= w
	}
	return -1 // imposible: x < suma
}

// Historia es el trabajo ya pagado de cada cuenta en la época de referencia. Cuanto más se ha hecho, más
// repasos tocan: repartirse en mil identidades no da ni uno más.
type Historia struct {
	cuentas []common.Address
	hasta   []uint64 // puntos acumulados hasta esa cuenta, incluida
}

// NuevaHistoria ordena las cuentas por dirección. Las que no tienen puntos no entran.
func NuevaHistoria(puntos map[common.Address]int64) *Historia {
	h := &Historia{}
	for c, p := range puntos {
		if p > 0 {
			h.cuentas = append(h.cuentas, c)
		}
	}
	slices.SortFunc(h.cuentas, func(a, b common.Address) int { return bytes.Compare(a[:], b[:]) })
	var s uint64
	for _, c := range h.cuentas {
		s += uint64(puntos[c])
		h.hasta = append(h.hasta, s)
	}
	return h
}

// Vacia: todavía no hay épocas pagadas a las que mirar. Repasa solo el árbitro.
func (h *Historia) Vacia() bool { return h == nil || len(h.cuentas) == 0 }

// Tiene dice si esa cuenta tiene trabajo pagado en la época de referencia.
func (h *Historia) Tiene(c common.Address) bool {
	if h.Vacia() {
		return false
	}
	_, hay := slices.BinarySearchFunc(h.cuentas, c, func(a, b common.Address) int { return bytes.Compare(a[:], b[:]) })
	return hay
}

// maxSorteos: cuántas veces se prueba hasta reunir a los tres.
const maxSorteos = 256

// Elegidos son los nodos que pueden repasar un recibo, hasta MaxRevisores, cada uno de una cuenta distinta
// y ninguno de la cuenta del recibo. nodosDe da los nodos de una cuenta con alta activa en el turno siguiente,
// en orden de dirección. El azar es de una ronda posterior al cierre del turno.
func Elegidos(az [32]byte, recibo string, cuenta common.Address, h *Historia, nodosDe func(common.Address) []common.Address) []common.Address {
	if h.Vacia() {
		return nil
	}
	total := h.hasta[len(h.hasta)-1]
	var r, usadas []common.Address // usadas: las que ya no pueden dar a nadie más
	for i := 0; i < maxSorteos && len(r) < MaxRevisores && len(usadas) < len(h.cuentas); i++ {
		s := resumen([]byte("rv1/repaso"), az[:], []byte(recibo), u16(i))
		x := binary.BigEndian.Uint64(s[:8]) % total
		k, _ := slices.BinarySearch(h.hasta, x+1) // la primera con acumulado > x
		c := h.cuentas[k]
		if slices.Contains(usadas, c) {
			continue
		}
		usadas = append(usadas, c)
		if c == cuenta {
			continue
		}
		if n := nodosDe(c); len(n) > 0 {
			r = append(r, n[binary.BigEndian.Uint64(s[8:16])%uint64(len(n))])
		}
	}
	return r
}

// OrdenArbitro da el sitio de un recibo en la cola del árbitro: de menor a mayor. Sale del azar público y
// pesa según los puntos, así que cualquiera puede ver si el árbitro evita alguno.
func OrdenArbitro(az [32]byte, recibo string, puntos int64) float64 {
	r := resumen([]byte("rv1/arbitro"), az[:], []byte(recibo))
	return float64(binary.BigEndian.Uint64(r[:8])) / float64(max(puntos, 1))
}

// Reparto dice a cuál de los n árbitros de red.json le toca mirar un recibo.
func Reparto(recibo string, n int) int {
	r := resumen([]byte("rv1/reparto"), []byte(recibo))
	return int(binary.BigEndian.Uint64(r[:8]) % uint64(n))
}

// --- Conversación ---

// SemillaChat mezcla azar público, pregunta y nodo, para que quien responde no pueda elegirla.
func SemillaChat(az [32]byte, pregunta string, nodo common.Address) int64 {
	r := resumen([]byte("rv1/chat"), az[:], []byte(pregunta), nodo[:])
	return int64(binary.LittleEndian.Uint64(r[:8]))
}
