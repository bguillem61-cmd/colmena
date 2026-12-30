// Paquete motor: genera respuestas con ruido público y permite que cualquiera repita la cuenta.
package motor

import (
	"context"

	"colmena/interno/tipos"
)

// Paso es una opción del modelo para la siguiente ficha. L es el logit salvo una constante común.
type Paso struct {
	ID int32
	L  float64
}

// Muestreo de una respuesta. TMil = 0 significa elegir siempre la opción más probable.
type Muestreo struct {
	TMil    int
	MinPMil int
	K       int
	Semilla int64
	Marca   bool // marca pública de texto hecho por IA; solo en conversaciones
}

type Peticion struct {
	Entrada   []int32 // fichas de la entrada completa, con plantilla
	MaxFichas int
	Muestreo  Muestreo
}

type Respuesta struct {
	Fichas []int32
	Fin    string // eog, largo, bucle, cancelado
	// W es la evidencia en milésimas (tipos.Intento.W). Generar da la suya; al repasar es la que declaró
	// quien la hizo, o tipos.SinDicha si nadie declaró nada.
	W int64
	// Avance, solo al repasar: por dónde va. Si el repaso se corta, con el mismo se sigue desde ahí. Puede ser nil.
	Avance *Avance
}

type Info struct {
	Motor  string // p. ej. b13368
	Clase  string // cpu-x64, cpu-arm64, metal, vulkan-*
	Modelo string // sha256 del fichero
	Parche string // sha256 del parche o vacío
	Falso  bool
	MaxCtx int
}

// Motor es lo único que el resto del programa sabe del modelo.
type Motor interface {
	Info() Info
	// Fichas convierte texto normal en fichas SIN interpretar fichas especiales.
	Fichas(ctx context.Context, texto string) ([]int32, error)
	Texto(ctx context.Context, fichas []int32) (string, error)
	// Generar llama a cada con cada ficha y el texto nuevo completo en UTF-8 (puede ser "").
	Generar(ctx context.Context, p Peticion, cada func(ficha int32, texto string)) (Respuesta, error)
	// Revisar repite la cuenta sobre una respuesta ajena. La evidencia que declara r pasa a Revision.Dicha. Si r trae
	// un avance, sigue desde ahí y lo va poniendo al día.
	Revisar(ctx context.Context, p Peticion, r Respuesta) (tipos.Revision, error)
	Cerrar() error
}

// Opciones da las mejores opciones tras una entrada. Es lo que implementa cada motor real.
type Opciones interface {
	Siguientes(ctx context.Context, fichas []int32) ([]Paso, error)
}

// Mensaje de una conversación.
type Mensaje struct {
	Rol   string `json:"rol"` // sistema, usuario, asistente
	Texto string `json:"texto"`
}
