package app

import (
	"encoding/json"
	"runtime"
)

// Formas de JSON de web/API_LOCAL.md, apartado 3. Lo que no se sabe va como null, nunca inventado.

type Progreso struct {
	Hechos  int64  `json:"hechos"`
	Total   int64  `json:"total"`
	QuedanS *int64 `json:"quedan_s"`
}

type EstadoModelo struct {
	Nombre   string        `json:"nombre"`
	Origen   string        `json:"origen"`
	Licencia string        `json:"licencia"`
	Parche   *EstadoParche `json:"parche"`
	Bytes    int64         `json:"bytes"`
	Listo    bool          `json:"listo"`
	EnDisco  int64         `json:"en_disco"`
}

type EstadoParche struct {
	Nombre   string `json:"nombre"`
	Etiqueta string `json:"etiqueta"`
}

type EstadoEquipo struct {
	Clase        *string `json:"clase"`
	Motor        *string `json:"motor"`
	FichasSMil   *int64  `json:"fichas_s_mil"`
	MemoriaBytes *int64  `json:"memoria_bytes"`
	Huecos       int     `json:"huecos"`
	HuecosMax    int     `json:"huecos_max"`
}

type EstadoHoy struct {
	Tareas   int64 `json:"tareas"`
	Repasos  int64 `json:"repasos"`
	Fichas   int64 `json:"fichas"`
	Segundos int64 `json:"segundos"`
}

type EstadoMonedas struct {
	Simbolo       string  `json:"simbolo"`
	Pendientes    *string `json:"pendientes"`
	Recibidas     *string `json:"recibidas"`
	ProximoPagoMs *int64  `json:"proximo_pago_ms"`
}

type EstadoRed struct {
	Perfil    string  `json:"perfil"`
	Aviso     string  `json:"aviso"`
	Conectado bool    `json:"conectado"`
	NoCabe    string  `json:"no_cabe,omitempty"` // por qué la IA de la red no puede abrirse en este ordenador; vacío si cabe
	Puerta    *string `json:"puerta"`
	Turno     *uint64 `json:"turno"`
}

type EstadoVersion struct {
	Version  string   `json:"version"`
	Bytes    int64    `json:"bytes"`
	Notas    string   `json:"notas"`
	Estado   string   `json:"estado"` // disponible, bajando, lista, error
	Detalle  string   `json:"detalle,omitempty"`
	Aprueban []string `json:"aprueban"`          // quién responde de ella: puestos, claves o los dos
	DeCasa   *int     `json:"de_casa,omitempty"` // de los nueve puestos, cuántos eran todavía los que puso quien hizo el programa
	Sha256   string   `json:"sha256,omitempty"`  // del paquete para este ordenador
}

type Aviso struct {
	Codigo string `json:"codigo"`
	Texto  string `json:"texto"`
}

type Estado struct {
	V             int            `json:"v"`
	Version       string         `json:"version"`
	Sistema       string         `json:"sistema"`
	Funciones     []string       `json:"funciones"`
	Encendido     bool           `json:"encendido"`
	Fase          string         `json:"fase"`
	Motivo        *string        `json:"motivo"`
	Detalle       *string        `json:"detalle"`
	DesdeMs       int64          `json:"desde_ms"`
	SigueEnS      *int           `json:"sigue_en_s"`
	Despierto     bool           `json:"despierto"`
	Progreso      *Progreso      `json:"progreso"`
	Modelo        *EstadoModelo  `json:"modelo"`
	Equipo        EstadoEquipo   `json:"equipo"`
	Hoy           EstadoHoy      `json:"hoy"`
	Siempre       EstadoHoy      `json:"siempre"` // lo mismo, desde el primer día en este ordenador
	Monedas       *EstadoMonedas `json:"monedas"`
	Red           *EstadoRed     `json:"red"`
	Actualizacion *EstadoVersion `json:"actualizacion"`
	OtraVersion   *EstadoVersion `json:"otra_version"` // si las claves y los puestos responden de dos distintas
	Ensenar       *EstadoEnsenar `json:"ensenar"`      // nil = este programa no enseña, o aún no se ha mirado si el ordenador puede
	Avisos        []Aviso        `json:"avisos"`
}

// Pago de una época (web/API_LOCAL.md, apartado 6).
type Pago struct {
	Epoca    uint32 `json:"epoca"`
	Cantidad string `json:"cantidad"`
	Ensenar  string `json:"ensenar,omitempty"` // de esa cantidad, lo que es por enseñar al modelo
	Estado   string `json:"estado"`            // pendiente, listo, cobrado
	Ms       *int64 `json:"ms"`
}

type EstadoCartera struct {
	Cuenta            string  `json:"cuenta"`
	Nodo              string  `json:"nodo"`
	Simbolo           string  `json:"simbolo"`
	Saldo             *string `json:"saldo"`
	Credito           *string `json:"credito"` // recargado y sin gastar
	Pendientes        *string `json:"pendientes"`
	ProximoPagoMs     *int64  `json:"proximo_pago_ms"`
	Pagos             []Pago  `json:"pagos"`
	PalabrasApuntadas bool    `json:"palabras_apuntadas"`
	CodigoCopia       string  `json:"codigo_copia"`
}

func nombreSistema() string {
	if runtime.GOOS == "darwin" {
		return "mac"
	}
	return runtime.GOOS
}

func punt[T any](v T) *T { return &v }

func jsonDe(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // solo tipos propios: sería un fallo de programación
	}
	return b
}
