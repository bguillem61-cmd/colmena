package cadena

// Acciones del Fondo: cómo va cada una, qué pide y cómo se anuncia, se veta y se hace. La lista la da Lector.Acciones.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

// Plazos del Fondo, en DIA: lo que se avisa antes de hacer una acción y lo que se puede tardar después en hacerla.
const (
	DiasAviso   = 7
	DiasHacerla = 28
)

// Cómo va una acción anunciada.
const (
	AccionEspera = "espera" // en sus 7 DIA de aviso
	AccionLista  = "lista"  // la puede hacer cualquiera
	AccionHecha  = "hecha"
	AccionVetada = "vetada"
	AccionPasada = "pasada" // nadie la hizo a tiempo y ya no vale
)

// Hasta es el último segundo en que se puede hacer.
func (a Anuncio) Hasta(dia int64) int64 { return a.Cuando + DiasHacerla*dia }

// Estado dice cómo va a una hora de la cadena.
func (a Anuncio) Estado(ahora, dia int64) string {
	switch {
	case a.Cuando == 0:
		return AccionVetada
	case a.Cuando == 1:
		return AccionHecha
	case ahora < a.Cuando:
		return AccionEspera
	case ahora <= a.Hasta(dia):
		return AccionLista
	}
	return AccionPasada
}

// EnPie dice si todavía se puede hacer y, si no es firme, vetar. Lo que deja de estar en pie ya no cambia nunca.
func (a Anuncio) EnPie(ahora, dia int64) bool {
	e := a.Estado(ahora, dia)
	return e == AccionEspera || e == AccionLista
}

// --- Lo que piden: ver interno/acciones ---

func datosDe(contrato, metodo string, args ...any) []byte {
	b, err := empaquetar(contrato, metodo, args...)
	if err != nil {
		panic(err) // el programa se ha hecho sin la descripción de su propio contrato
	}
	return b
}

// DatosDeAprobar aprueba en el Registro el fichero de una cosa.
func DatosDeAprobar(que, sha256 [32]byte, uri string) []byte {
	return datosDe(cRegistro, "aprobar", que, sha256, uri)
}

// DatosDeNombrar cambia en el Liquidador al titular de una silla (0 a 8).
func DatosDeNombrar(silla int, actual, nuevo common.Address) []byte {
	return datosDe(cLiquidador, "nombrar", big.NewInt(int64(silla)), actual, nuevo)
}

// DatosDePagar envía monedas del Fondo.
func DatosDePagar(a common.Address, v *big.Int) []byte { return datosDe(cMoneda, "transfer", a, v) }

// LeerDatos entiende los datos de una llamada a uno de los contratos. Falso si no son exactamente los de una de sus funciones.
func LeerDatos(contrato string, datos []byte) (metodo string, args []any, ok bool) {
	d, err := descripcion(contrato)
	if err != nil || len(datos) < 4 {
		return "", nil, false
	}
	m, err := d.MethodById(datos[:4])
	if err != nil {
		return "", nil, false
	}
	if args, err = m.Inputs.Unpack(datos[4:]); err != nil {
		return "", nil, false
	}
	if b, err := m.Inputs.Pack(args...); err != nil || !bytes.Equal(b, datos[4:]) {
		return "", nil, false // lleva algo más de lo que parece
	}
	return m.Name, args, true
}

// --- Preguntar al contrato antes de firmar ---

// accionABI es la forma exacta que espera el contrato Liquidador.
type accionABI struct {
	Destino common.Address
	Valor   *big.Int
	Datos   []byte
	Sal     [32]byte
	Firme   bool
	Caduca  *big.Int
}

func (a Accion) abi() accionABI {
	return accionABI{a.Destino, copia(a.Valor), append([]byte{}, a.Datos...), a.Sal, a.Firme, big.NewInt(a.Caduca)}
}

// ResumenAccion es lo que firma cada puesto para anunciar a, si el contrato calcula lo mismo que este ordenador.
func (c *Cliente) ResumenAccion(ctx context.Context, a Accion) ([32]byte, error) {
	mio, err := ResumenDeAccion(c.id, c.dirs[cLiquidador], a)
	if err != nil {
		return [32]byte{}, err
	}
	suyo, err := leerYa[[32]byte](ctx, c, cLiquidador, "resumenAccion", a.abi())
	if err != nil {
		return [32]byte{}, err
	}
	if mio != suyo {
		return [32]byte{}, ErrResumen
	}
	return mio, nil
}

// SePuedeAnunciar pregunta al contrato si a esa acción solo le faltan las firmas: que no ha caducado, que no se ha anunciado ya
// y que, si confirma algo vetado, el veto existe. nil = sí.
func (c *Cliente) SePuedeAnunciar(ctx context.Context, a Accion) error {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return err
	}
	_, err = c.verTodo(ctx, b, cLiquidador, "programar", a.abi(), nueve([9][]byte{}))
	if r, si := EsRechazo(err); si && r.Nombre == "FaltanFirmas" {
		return nil
	}
	if err == nil {
		err = errors.New("respuesta que no entiendo de Liquidador.programar") // sin firmas nunca puede ir bien
	}
	return err
}

// ProbarAccion pregunta qué pasaría si el Fondo la hiciera ahora mismo, sin hacerla. nil = iría bien.
func (c *Cliente) ProbarAccion(ctx context.Context, a Accion) error {
	b, err := c.g.ultimo(ctx)
	if err != nil {
		return err
	}
	_, err = c.g.ver(ctx, b.numero, c.dirs[cFondo], a.Destino, a.Datos)
	return err
}

// --- Enviar. Lo puede hacer cualquiera que pague la comisión; si otro se ha adelantado, "" y ningún error. ---

// Programar anuncia una acción con las firmas de los puestos (hueco vacío si falta alguna).
func (c *Cliente) Programar(ctx context.Context, a Accion, firmas [9][]byte) (string, error) {
	id, err := IDDeAccion(a)
	if err != nil {
		return "", err
	}
	tx, err := c.mandar(ctx, cLiquidador, "programar", a.abi(), nueve(firmas))
	return c.oYaVa(ctx, id, tx, err, Anuncio.EnPie)
}

// VetarAccion anula una acción anunciada con las firmas de tres puestos.
func (c *Cliente) VetarAccion(ctx context.Context, id [32]byte, firmas [9][]byte) (string, error) {
	tx, err := c.mandar(ctx, cLiquidador, "vetarAccion", id, nueve(firmas))
	return c.oYaVa(ctx, id, tx, err, func(a Anuncio, _, _ int64) bool { return a.Cuando == 0 })
}

// HacerAccion hace una acción cuyo aviso ya ha terminado.
func (c *Cliente) HacerAccion(ctx context.Context, a Accion) (string, error) {
	id, err := IDDeAccion(a)
	if err != nil {
		return "", err
	}
	tx, err := c.mandar(ctx, cFondo, "execute", a.Destino, copia(a.Valor), append([]byte{}, a.Datos...), [32]byte{}, a.Sal)
	return c.oYaVa(ctx, id, tx, err, func(a Anuncio, _, _ int64) bool { return a.Cuando == 1 })
}

// oYaVa mira, si el contrato rechaza una orden, si es porque otro la hizo un momento antes: entonces la acción ya va como se quería.
func (c *Cliente) oYaVa(ctx context.Context, id [32]byte, tx string, err error, asi func(a Anuncio, ahora, dia int64) bool) (string, error) {
	if _, si := EsRechazo(err); !si {
		return tx, err
	}
	l, e := c.Acciones(ctx, 0)
	ahora, e2 := c.Ahora(ctx)
	if e = errors.Join(e, e2); e != nil {
		return tx, fmt.Errorf("%w; además no puedo comprobar si ya lo había hecho otro: %w", err, e)
	}
	for _, a := range l {
		if a.ID == id && asi(a, ahora, c.dia) {
			return "", nil
		}
	}
	return tx, err
}
