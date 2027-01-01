// Paquete tipos: cuerpos de los mensajes del protocolo rv1 y constantes comunes.
//
// Reglas que nadie puede saltarse:
//   - Un objeto firmado nunca se vuelve a escribir: se guardan y reenvían sus bytes exactos.
//   - Nada de números con decimales en lo que dos ordenadores deban calcular igual.
//   - El tiempo sale de las rondas de drand y de los puestos, nunca del reloj del voluntario.
package tipos

import "strings"

// VersionProtocolo es el prefijo neutro de todas las firmas y resúmenes.
const VersionProtocolo = "rv1/"

// Tipos de objeto (campo "t" del sobre).
const (
	TNodo      = "nodo"      // alta o cambio de un ordenador que ayuda
	TRecibo    = "recibo"    // trabajo hecho en un turno
	TDictamen  = "dictamen"  // repaso de un trabajo ajeno, hecho por un voluntario
	TArbitraje = "arbitraje" // repaso repetido por un árbitro o por quien ocupa un puesto
	TVale      = "vale"      // uso de la IA pagado con monedas, firmado por quien pregunta
	TAcuse     = "acuse"     // un puesto declara que guarda un objeto y cuándo llegó
	THola      = "hola"      // una puerta demuestra quién es
	TPropuesta = "propuesta" // cuentas de una época
	TFirma     = "firma"     // firma de un puesto sobre una propuesta
	TSondeo    = "sondeo"    // un nodo pide trabajo de conversación
	TEstado    = "estado"
	TSilla     = "silla" // el titular de un puesto dice en qué dirección está

	TContestador = "contestador" // un equipo dice que contesta a personas y quién responde de él
)

// NumPuestos y mayorías. Deben coincidir con el contrato Liquidador.
const (
	NumPuestos   = 9
	Quorum       = 6
	Veto         = 3
	SuperQuorum  = 8
	MaxHuecos    = 64
	MaxFichas    = 1024
	MaxRecibo    = 2 << 20 // bytes del cuerpo sin comprimir
	RondasEspera = 2       // rondas de drand entre el cierre de un turno y el sorteo del repaso
)

// Nodo se firma con la clave del ordenador. FirmaCuenta la hace la cuenta de cobro sobre
// "rv1/cuenta\n" + dirección del nodo en minúsculas: demuestra que es una cartera normal.
type Nodo struct {
	V            int    `json:"v"`
	Red          string `json:"red"`
	Cuenta       string `json:"cuenta"`
	FirmaCuenta  string `json:"firma_cuenta"`
	ClaveX       string `json:"clave_x"` // X25519 pública, base64url sin relleno
	Huecos       int    `json:"huecos"`
	Motor        string `json:"motor"`
	Clase        string `json:"clase"` // cpu-x64, cpu-arm64, metal, vulkan-*
	SO           string `json:"so"`
	Desde        uint64 `json:"desde"` // primer turno en el que vale
	Identificado bool   `json:"identificado"`
}

// Intento es una respuesta: números de ficha (token), motivo del final y evidencia declarada.
type Intento struct {
	F []int32 `json:"f"`
	X string  `json:"x"` // eog, largo, bucle
	W int64   `json:"w"` // evidencia por tramos, en milésimas: lo que puede demostrar y, por tanto, cobrar
}

// La evidencia de una respuesta (1−Σp² en cada posición) se cuenta por tramos, y cada tramo tiene un tope: alargarla
// con texto que se adivina no suma nada. El final «eog» es una posición más.
const (
	PosicionesTramo   = 32
	TopePorPosicion   = 125  // milésimas
	EvidenciaSinPagar = 6000 // milésimas de cada intento: lo corto se puede tener calculado de antemano
)

// MaxEvidencia es la mayor evidencia que puede declarar una respuesta de n fichas, en milésimas.
func MaxEvidencia(n int) int64 { return TopePorPosicion * int64(n+1) }

// PuntosIntento son los puntos que puede cobrar un intento de n fichas con evidencia declarada w.
func PuntosIntento(n int, w int64) int64 {
	if w <= EvidenciaSinPagar || n <= 0 {
		return 0
	}
	return min(int64(n), (w-EvidenciaSinPagar)*8/1000)
}

// Tarea resuelta: hueco j, identificador del ejercicio y todos los intentos, acertados o no.
type Tarea struct {
	J int       `json:"j"`
	E string    `json:"e"`
	R []Intento `json:"r"`
}

// Recibo y Dictamen llevan dentro la dirección de quien los firma. Sin ella, dos personas que llegan
// al mismo resultado tendrían el mismo identificador, y cualquiera podría firmar una copia ajena.
type Recibo struct {
	V          int     `json:"v"`
	Red        string  `json:"red"`
	Nodo       string  `json:"nodo"`
	Turno      uint64  `json:"turno"`
	Manifiesto string  `json:"manifiesto"`
	Campana    string  `json:"campana"`
	Motor      string  `json:"motor"`
	Clase      string  `json:"clase"`
	Tareas     []Tarea `json:"tareas"`
}

// Revision es lo que devuelve repasar una respuesta. Todo en milésimas y enteros.
type Revision struct {
	N     int    `json:"n"`
	SumaM int64  `json:"suma_m"` // suma de márgenes, milésimas
	SumaW int64  `json:"suma_w"` // evidencia entera, milésimas
	SumaE int64  `json:"suma_e"` // evidencia por tramos, milésimas: con esta se compara la declarada
	MaxD  int64  `json:"max_d"`  // mayor hueco sin recortar, milésimas
	Lp    string `json:"lp"`     // base64url: un byte por ficha, round(255*probabilidad)
	Marca string `json:"marca"`  // "", "fin", "salto", "prohibida"

	// Dicha es la evidencia que declaró quien hizo el intento (Intento.W). No viaja: quien la necesita la
	// lee del recibo. SinDicha en una conversación, donde nadie declara nada.
	Dicha int64 `json:"-"`
}

// SinDicha: no hay evidencia declarada con la que comparar.
const SinDicha = -1

type Dictamen struct {
	V         int      `json:"v"`
	Red       string   `json:"red"`
	Nodo      string   `json:"nodo"`
	Turno     uint64   `json:"turno"`
	Recibo    string   `json:"recibo"`
	J         int      `json:"j"`
	A         int      `json:"a"`
	Revision  Revision `json:"revision"`
	Veredicto string   `json:"veredicto"` // bien, duda, mal, sin_datos
	// Puesto, solo en un arbitraje: el que ocupa quien firma, de 1 a 9. Sin él, firma un árbitro de red.json.
	Puesto int `json:"puesto,omitempty"`
}

// Vale: la cuenta que paga reconoce las fichas de una respuesta. Turno es aquel en el que se hizo la
// pregunta: decide en qué época cuenta, igual para todos.
type Vale struct {
	V        int    `json:"v"`
	Red      string `json:"red"`
	Turno    uint64 `json:"turno"`
	Cuenta   string `json:"cuenta"`
	Nodo     string `json:"nodo"`
	Pregunta string `json:"pregunta"`
	Fichas   int64  `json:"fichas"`
}

type Acuse struct {
	V   int    `json:"v"`
	Red string `json:"red"`
	T   string `json:"t"`
	ID  string `json:"id"`
	Ms  int64  `json:"ms"`
}

type Hola struct {
	V       int    `json:"v"`
	Red     string `json:"red"`
	Reto    string `json:"reto"`
	Ms      int64  `json:"ms"`
	Version string `json:"version"`
	Puerta  string `json:"puerta,omitempty"` // el nombre con el que se ha llegado a ella, si se le pide
}

// Silla la firma quien ocupa ese puesto según el contrato. Vale mientras lo ocupe y no haya otra más nueva.
type Silla struct {
	V     int    `json:"v"`
	Red   string `json:"red"`
	Silla int    `json:"silla"` // 0..8
	URL   string `json:"url"`   // base, p. ej. https://servidor.ejemplo/a5
	Ms    int64  `json:"ms"`
}

// Contestador lo firma la clave de un equipo que contesta a personas. Cualquiera puede firmar el suyo: no hace falta estar en red.json.
// El nombre lo elige él y no demuestra nada; Cuenta, donde cobra, solo vale con FirmaCuenta, la misma que lleva un Nodo: así nadie
// presume del trabajo de otro.
type Contestador struct {
	V           int      `json:"v"`
	Red         string   `json:"red"`
	Nodo        string   `json:"nodo"`
	Cuenta      string   `json:"cuenta,omitempty"`
	FirmaCuenta string   `json:"firma_cuenta,omitempty"`
	ClaveX      string   `json:"clave_x"` // X25519 pública, base64url sin relleno: con ella se cierran las preguntas para él
	Responsable string   `json:"responsable"`
	Contacto    string   `json:"contacto"`
	Pais        string   `json:"pais"`              // dos letras
	Puertas     []string `json:"puertas,omitempty"` // en cuáles espera preguntas ahora
	Suyas       []string `json:"suyas,omitempty"`   // de todas las de la red, las que lleva él: quien le pregunta no entra por ellas, para que no sepa quién es
	Ms          int64    `json:"ms"`
}

// Final: un objeto con acuses de al menos Quorum puestos distintos.
type Final struct {
	ID     string  `json:"id"`
	T      string  `json:"t"`
	Acuses []Sobre `json:"acuses"`
}

// Propuesta de cuentas de una época. Datos es el sha256 del resumen canónico.
type Propuesta struct {
	V        int       `json:"v"`
	Red      string    `json:"red"`
	Epoca    uint32    `json:"epoca"`
	Intento  uint32    `json:"intento"`
	Finales  []string  `json:"finales"`            // ids en orden ascendente
	Cargados []Cargado `json:"cargados,omitempty"` // una por cuenta con vales en la época, en orden de dirección
	Ensenado *Ensenado `json:"ensenado,omitempty"` // qué carrera se paga; sin él, esa semana no cobra nadie por enseñar
	U        string    `json:"u"`
	Uso      string    `json:"uso"`
	Raiz     string    `json:"raiz"`
	Datos    string    `json:"datos"`
}

// Ensenado es lo que fija una propuesta de la parte de enseñar. Con la carrera, su último apunte y la nota queda dicho todo lo demás: cada apunte
// lleva el sha256 del anterior y el de lo que escribió cada equipo. Así todos hacen las cuentas con lo mismo, lo bajaran de donde lo bajaran.
type Ensenado struct {
	Carrera string `json:"carrera"`        // sha256 de sus ajustes
	Ultimo  string `json:"ultimo"`         // sha256 del último apunte que entra
	Nota    string `json:"nota,omitempty"` // sha256 de la nota aprobada de esa semana
	// Aspirante es la que cobra esa semana; sin él, ninguna. Si solo cobra ella, la carrera y el último apunte de arriba van vacíos.
	Aspirante *EnsenadoAspirante `json:"aspirante,omitempty"`
}

// EnsenadoAspirante es lo mismo de una aspirante, con su nombre. La nota nunca falta: sin ella no cobra.
type EnsenadoAspirante struct {
	ID      string `json:"id"`
	Carrera string `json:"carrera"`
	Ultimo  string `json:"ultimo"`
	Nota    string `json:"nota"`
}

// Cargado es lo que una cuenta había recargado cuando lo leyó quien propone. Va escrito en la propuesta
// porque cambia: así todos hacen las cuentas con el mismo número.
type Cargado struct {
	Cuenta  string `json:"cuenta"`
	Cargado string `json:"cargado"` // unidades mínimas, en decimal
}

// Sobre es el envoltorio firmado de todo mensaje. C son los bytes exactos del cuerpo.
type Sobre struct {
	T string `json:"t"`
	C string `json:"c"` // base64url sin relleno
	F string `json:"f"` // 65 bytes en hexadecimal con 0x
}

// Ejercicio de un banco público. Vale para cualquier modelo: es texto con procedencia.
type Ejercicio struct {
	ID            string         `json:"id"`
	Familia       string         `json:"familia"`
	Idioma        string         `json:"idioma"`
	Sistema       string         `json:"sistema,omitempty"`
	Enunciado     string         `json:"enunciado"`
	Corrector     string         `json:"corrector"`
	Parametros    map[string]any `json:"parametros,omitempty"`
	Procedencia   map[string]any `json:"procedencia"`
	NuncaEntrenar bool           `json:"nunca_entrenar,omitempty"`
}

type Campana struct {
	V          int    `json:"v"`
	Nombre     string `json:"nombre"`
	Tipo       string `json:"tipo"` // intentos o examen
	Banco      string `json:"banco"`
	N          int    `json:"n"`
	Intentos   int    `json:"intentos"`
	MaxFichas  int    `json:"max_fichas"`
	Manifiesto string `json:"manifiesto"`
	Desde      uint64 `json:"desde"`
}

// Manifiesto del modelo: se puede cambiar sin tocar la red ni la moneda.
type Manifiesto struct {
	V      int `json:"v"`
	Modelo struct {
		Nombre   string `json:"nombre"`
		Creador  string `json:"creador,omitempty"` // quién lo hizo, para decirlo siempre a las personas
		Origen   string `json:"origen"`
		Licencia string `json:"licencia"`
		Archivo  string `json:"archivo"`
		Bytes    int64  `json:"bytes"`
		Memoria  int64  `json:"memoria,omitempty"` // lo más que ocupa en marcha, medido; 0 = se calcula con el tamaño
		// Especialistas: cuántos de esos bytes son de los especialistas, en un modelo que los tiene. En una tarjeta pequeña se quedan en la memoria del ordenador.
		Especialistas int64    `json:"especialistas,omitempty"`
		Sha256        string   `json:"sha256"`
		Fuentes       []string `json:"fuentes"`
	} `json:"modelo"`
	Plantilla  Plantilla `json:"plantilla"`
	Prohibidas []int32   `json:"prohibidas,omitempty"`
	Fin        []int32   `json:"fin"`
	Parche     *Parche   `json:"parche,omitempty"`
	Muestreo   Muestreo  `json:"muestreo"`
	Motor      string    `json:"motor"`
	Umbrales   Umbrales  `json:"umbrales"`
}

// Plantilla: fragmentos fijos de fichas alrededor del texto. El texto de personas o ejercicios
// se pasa siempre a fichas SIN interpretar fichas especiales.
type Plantilla struct {
	Inicio      []int32 `json:"inicio"`
	AbreTurno   []int32 `json:"abre_turno"`
	CierraTurno []int32 `json:"cierra_turno"`
	Sistema     string  `json:"sistema"` // texto del rol, p. ej. "system\n"
	Usuario     string  `json:"usuario"`
	Asistente   string  `json:"asistente"`
	Entre       string  `json:"entre"` // texto tras cerrar, p. ej. "\n"
}

type Parche struct {
	Tipo     string   `json:"tipo"` // lora o vector
	Archivo  string   `json:"archivo"`
	Bytes    int64    `json:"bytes"`
	Sha256   string   `json:"sha256"`
	Escala   string   `json:"escala"`
	Fuentes  []string `json:"fuentes"`
	Etiqueta string   `json:"etiqueta"` // L1, L2, L3 según quién lo ha reproducido
	// Aprendido es el sha256 de lo mismo tal como salió de entrenar (safetensors), que es de donde sigue una carrera; Sha256 es el del fichero que abre el motor.
	Aprendido string `json:"aprendido,omitempty"`
}

// Huella es el sha256 del fichero que abre el motor, o vacío si el modelo no lleva nada aprendido.
func (p *Parche) Huella() string {
	if p == nil {
		return ""
	}
	return strings.ToLower(p.Sha256)
}

// Sigue es de dónde parte una carrera que siga enseñando desde aquí.
func (p *Parche) Sigue() string {
	switch {
	case p == nil:
		return ""
	case p.Aprendido != "":
		return strings.ToLower(p.Aprendido)
	}
	return strings.ToLower(p.Sha256)
}

type Muestreo struct {
	TMil    int `json:"t_mil"`     // temperatura en milésimas
	MinPMil int `json:"min_p_mil"` // min_p en milésimas
	K       int `json:"k"`
}

// Umbrales en milésimas. Provisionales hasta medir el ruido entre ordenadores honrados.
type Umbrales struct {
	RBien    int64 `json:"r_bien"`
	RMal     int64 `json:"r_mal"`
	MinW     int64 `json:"min_w"`
	SaltoD   int64 `json:"salto_d"`
	Castigos bool  `json:"castigos"`
}
