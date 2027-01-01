// Paquete libro: las cuentas de la red.
//
// Son funciones puras y solo con números enteros: sin disco, sin reloj, sin red y sin recorrer mapas
// en un orden casual. Con los mismos objetos firmados, dos ordenadores cualesquiera obtienen los
// mismos bytes. Lo usan los nueve puestos, el vigilante y la orden «red comprobar».
package libro

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync/atomic"

	"colmena/interno/azar"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// Plazos fijos del protocolo, en segundos o en DIA (spec/PROTOCOLO.md, secciones 3, 4 y 5).
const (
	MargenAlta      = 1  // s: el alta debe llegar antes de que empiece su primer turno
	MargenEntrega   = 3  // s de cortesía tras el cierre de un turno
	TurnosVale      = 2  // turnos que pueden pasar desde la pregunta hasta que llega su vale
	DiasEpoca       = 7  // DIA por época
	DiasEntrega     = 10 // DIA tras la época para entregar objetos ya finales
	DiasMadurez     = 30 // DIA tras la época para cerrar las cuentas
	DiasVentana     = 3  // DIA para vetar un informe publicado
	maxTurno        = 1 << 40
	MaxCuerpoNormal = 64 << 10 // bytes del cuerpo de todo lo que no es un recibo
)

// WeiPorFicha: una moneda (1e18) paga 2.000 fichas.
var WeiPorFicha = big.NewInt(1e18 / 2000)

// Reglas reúne todo lo que hace falta para juzgar un objeto. Se prepara una vez; después solo se pone al
// día la historia de los puestos.
type Reglas struct {
	Red        perfil.Red
	Liquidador common.Address
	fondo      common.Address // contrato que recibe el informe mínimo de una época en la que no cobra nadie

	redTexto  string                           // dirección del Liquidador en minúsculas: campo "red" de todos los mensajes
	vigencias atomic.Pointer[[]Vigencia]       // con qué modelo y qué ejercicios se trabaja desde cada turno
	primeros  [tipos.NumPuestos]common.Address // titulares de red.json
	sillas    atomic.Pointer[Sillas]           // quién ha ocupado cada puesto y cuándo
	inicial   *Referencia                      // la historia con la que nace la red; nil = ninguna
	empresa   map[common.Address]bool
	arbitros  map[common.Address]bool
}

func direccion(s, que string) (common.Address, error) {
	if !common.IsHexAddress(s) || !strings.HasPrefix(s, "0x") {
		return common.Address{}, fmt.Errorf("%s: %q no es una dirección", que, s)
	}
	return common.HexToAddress(s), nil
}

// NuevasReglas comprueba que la red, la campaña, el manifiesto y el banco encajan entre sí. Quien llama
// ya ha comprobado los sha256 de los ficheros (o usa Cargar, que lo hace).
func NuevasReglas(red perfil.Red, c tipos.Campana, man tipos.Manifiesto, banco []string) (*Reglas, error) {
	t, err := nuevoTrabajo(red.Campana, red.Manifiesto, 1000, c, man, banco)
	if err != nil {
		return nil, err
	}
	return reglasCon(red, t)
}

func reglasCon(red perfil.Red, t *Trabajo) (*Reglas, error) {
	r := &Reglas{Red: red, empresa: map[common.Address]bool{}, arbitros: map[common.Address]bool{}}
	r.vigencias.Store(&[]Vigencia{{Trabajos: []*Trabajo{t}}})
	var err error
	if r.Liquidador, err = direccion(red.Contratos.Liquidador, "contrato Liquidador"); err != nil {
		return nil, err
	}
	r.redTexto = sobre.Dir(r.Liquidador)
	if r.fondo, err = direccion(red.Contratos.Fondo, "contrato Fondo"); err != nil {
		return nil, err
	}
	if red.Perfil.Dia <= 0 || red.Perfil.RondasTurno == 0 {
		return nil, errors.New("el perfil de la red está incompleto")
	}
	h, err := SillasDeRed(red)
	if err != nil {
		return nil, err
	}
	for i := range r.primeros {
		r.primeros[i] = h.Titular(i).Quien
	}
	r.sillas.Store(h)
	for _, s := range red.CuentasEmpresa {
		d, err := direccion(s, "cuenta de la empresa")
		if err != nil {
			return nil, err
		}
		r.empresa[d] = true
	}
	for _, s := range red.Arbitros {
		d, err := direccion(s, "árbitro")
		if err != nil {
			return nil, err
		}
		r.arbitros[d] = true
	}
	return r, nil
}

// Cargar lee la campaña, el manifiesto y el banco comprobando el sha256 de cada fichero.
func Cargar(red perfil.Red, campana, manifiesto, banco []byte) (*Reglas, []tipos.Ejercicio, error) {
	t, err := CargarTrabajo(red.Campana, red.Manifiesto, 1000, campana, manifiesto, banco)
	if err != nil {
		return nil, nil, err
	}
	r, err := reglasCon(red, t)
	return r, t.textos, err
}

// LeerBanco interpreta un fichero JSONL de ejercicios. Las líneas vacías no cuentan.
func LeerBanco(b []byte) ([]tipos.Ejercicio, error) {
	var r []tipos.Ejercicio
	s := bufio.NewScanner(bytes.NewReader(b))
	s.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for n := 1; s.Scan(); n++ {
		l := bytes.TrimSpace(s.Bytes())
		if len(l) == 0 {
			continue
		}
		var e tipos.Ejercicio
		if err := json.Unmarshal(l, &e); err != nil {
			return nil, fmt.Errorf("banco de ejercicios, línea %d: %w", n, err)
		}
		r = append(r, e)
	}
	return r, s.Err()
}

// --- Relojes. Todo en segundos unix salvo lo que acabe en Ms. ---

func (r *Reglas) n() uint64                   { return r.Red.Perfil.RondasTurno }
func (r *Reglas) TurnoEn(unix int64) uint64   { return sorteo.TurnoDe(azar.Ronda(unix), r.n()) }
func (r *Reglas) InicioTurno(t uint64) int64  { return sorteo.InicioTurno(t, r.n()) }
func (r *Reglas) RondaTareas(t uint64) uint64 { return sorteo.RondaDeTurno(t, r.n()) }
func (r *Reglas) RondaRepaso(t uint64) uint64 {
	return sorteo.RondaDeTurno(t+1, r.n()) + tipos.RondasEspera
}
func (r *Reglas) InicioEpoca(e uint32) int64 {
	return r.Red.Contratos.Genesis + int64(e)*r.Red.Perfil.Epoca()
}
func (r *Reglas) FinEpoca(e uint32) int64         { return r.InicioEpoca(e) + r.Red.Perfil.Epoca() }
func (r *Reglas) Madura(e uint32) int64           { return r.FinEpoca(e) + DiasMadurez*r.Red.Perfil.Dia }
func (r *Reglas) CierreEntrega(e uint32) int64    { return r.FinEpoca(e) + DiasEntrega*r.Red.Perfil.Dia }
func (r *Reglas) LimiteRecibo(t uint64) int64     { return r.InicioTurno(t+1) + MargenEntrega }
func (r *Reglas) LimiteDictamen(t uint64) int64   { return r.InicioTurno(t+2) + MargenEntrega }
func (r *Reglas) LimiteVale(t uint64) int64       { return r.InicioTurno(t+1+TurnosVale) + MargenEntrega }
func (r *Reglas) TextoRed() string                { return r.redTexto }
func (r *Reglas) EsEmpresa(c common.Address) bool { return r.empresa[c] }
func (r *Reglas) EsArbitro(a common.Address) bool { return r.arbitros[a] }

// conArbitros da las mismas reglas con otra lista de árbitros.
func (r *Reglas) conArbitros(l map[common.Address]bool) *Reglas {
	x := &Reglas{Red: r.Red, Liquidador: r.Liquidador, fondo: r.fondo, redTexto: r.redTexto, primeros: r.primeros, empresa: r.empresa, arbitros: l}
	x.vigencias.Store(r.vigencias.Load())
	x.sillas.Store(r.sillas.Load())
	return x
}

// MinCuentas son las cuentas con trabajo comprobado que hacen falta para que una época pague.
func (r *Reglas) MinCuentas() int { return max(r.Red.Perfil.MinNodosPago, 1) }

// Sillas es la historia de los puestos con la que se juzgan ahora los acuses.
func (r *Reglas) Sillas() *Sillas { return r.sillas.Load() }

// PonerSillas cambia la historia por otra leída después. Para hacer las cuentas de una época debe ser al
// menos tan nueva como el final de su espera (Madura): así todos los programas juzgan igual los acuses.
func (r *Reglas) PonerSillas(h *Sillas) {
	if h != nil {
		r.sillas.Store(h)
	}
}

// Primero es el titular que red.json da a un puesto.
func (r *Reglas) Primero(i int) common.Address { return r.primeros[i] }

// Puesto que ocupa ahora una cuenta.
func (r *Reglas) Puesto(a common.Address) (int, bool) { return r.Sillas().Silla(a) }

// EpocaDeTurno: a qué época pertenece un turno; false si es anterior al comienzo de la red.
func (r *Reglas) EpocaDeTurno(t uint64) (uint32, bool) {
	if t > maxTurno {
		return 0, false
	}
	return sorteo.EpocaDe(t, r.n(), r.Red.Contratos.Genesis, r.Red.Perfil.Dia)
}

// EpocaEn: qué época corre en un instante; false antes del comienzo.
func (r *Reglas) EpocaEn(unix int64) (uint32, bool) {
	t := unix - r.Red.Contratos.Genesis
	if t < 0 {
		return 0, false
	}
	return uint32(t / r.Red.Perfil.Epoca()), true
}

// Turnos devuelve el primer turno de una época y el primero de la siguiente.
func (r *Reglas) Turnos(e uint32) (desde, hasta uint64) {
	primero := func(unix int64) uint64 {
		t := r.TurnoEn(unix)
		for r.InicioTurno(t) < unix {
			t++
		}
		return t
	}
	return primero(r.InicioEpoca(e)), primero(r.FinEpoca(e))
}

func ordenarDirs(d []common.Address) {
	sort.Slice(d, func(i, j int) bool { return bytes.Compare(d[i][:], d[j][:]) < 0 })
}
