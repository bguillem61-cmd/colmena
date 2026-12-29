package puente

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"colmena/interno/motor"
)

type peticion struct {
	Peticion
	modelo  string
	directo bool // stream
	uso     bool // stream_options.include_usage
	stop    []string
}

func malo(param, codigo, formato string, a ...any) *fallo {
	return &fallo{estado: 400, param: param, codigo: codigo, texto: fmt.Sprintf(formato, a...)}
}

func noHay(param string) *fallo {
	return malo(param, "unsupported_parameter", "«%s» no está disponible todavía en este puente. Quítalo de la petición.", param)
}

func esNulo(v json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(v), []byte("null")) }

// inofensivos: valores que piden justo lo que ya se hace. Cualquier otro valor es un 400.
var inofensivos = map[string][]string{
	"n":                   {"1"},
	"top_p":               {"1", "1.0"},
	"presence_penalty":    {"0", "0.0"},
	"frequency_penalty":   {"0", "0.0"},
	"logprobs":            {"false"},
	"top_logprobs":        {"0"},
	"logit_bias":          {"{}"},
	"tools":               {"[]"},
	"tool_choice":         {`"none"`},
	"functions":           {"[]"},
	"function_call":       {`"none"`},
	"parallel_tool_calls": {"false"},
	"response_format":     {`{"type":"text"}`},
	"modalities":          {`["text"]`},
	"audio":               {},
	"prediction":          {},
	"seed":                {}, // la semilla la decide el azar público, no quien pregunta
	"reasoning_effort":    {`"none"`},
	"verbosity":           {`"medium"`},
	"web_search_options":  {},
	"store":               {"false"},
	"metadata":            {"{}"},
	"service_tier":        {`"auto"`, `"default"`},
}

// sinEfecto: identificadores para el control del proveedor. No cambian la respuesta, aquí no se usan
// y no se mandan a ningún sitio.
var sinEfecto = []string{"user", "safety_identifier", "prompt_cache_key"}

func leerPeticion(b []byte) (*peticion, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil || m == nil {
		return nil, malo("", "invalid_json", "El cuerpo no es un objeto JSON válido.")
	}
	claves := make([]string, 0, len(m))
	for k := range m {
		claves = append(claves, k)
	}
	sort.Strings(claves) // el mismo error siempre para la misma petición
	q := &peticion{}
	q.MaxFichas = MaxFichas
	limite := map[string]int{}
	var opcionesDirecto json.RawMessage
	for _, k := range claves {
		v := m[k]
		if esNulo(v) {
			continue
		}
		switch k {
		case "model":
			if json.Unmarshal(v, &q.modelo) != nil {
				return nil, malo(k, "invalid_type", "«model» debe ser un texto.")
			}
		case "messages":
			ms, err := leerMensajes(v)
			if err != nil {
				return nil, err
			}
			q.Mensajes = ms
		case "stream":
			if json.Unmarshal(v, &q.directo) != nil {
				return nil, malo(k, "invalid_type", "«stream» debe ser true o false.")
			}
		case "stream_options":
			opcionesDirecto = v
		case "max_tokens", "max_completion_tokens":
			var n float64
			if json.Unmarshal(v, &n) != nil || n != math.Trunc(n) || n < 1 {
				return nil, malo(k, "invalid_value", "«%s» debe ser un número entero mayor que 0.", k)
			}
			limite[k] = int(min(n, MaxFichas)) // es un máximo: escribir menos lo cumple
		case "temperature":
			var t float64
			if json.Unmarshal(v, &t) != nil {
				return nil, malo(k, "invalid_type", "«temperature» debe ser un número.")
			}
			q.TMil = int(math.Round(t * 1000))
			if q.TMil < TMinima || q.TMil > TMaxima {
				return nil, malo(k, "unsupported_value", "«temperature» debe estar entre 0.5 y 1.2. Con menos no se notaría la marca pública que identifica los textos hechos por IA.")
			}
		case "stop":
			s, err := leerStop(v)
			if err != nil {
				return nil, err
			}
			q.stop = s
		default:
			if slices.Contains(sinEfecto, k) {
				continue
			}
			buenos, conocido := inofensivos[k]
			if !conocido {
				return nil, malo(k, "unknown_parameter", "No conozco la opción «%s».", k)
			}
			var c bytes.Buffer
			if json.Compact(&c, v) != nil || !slices.Contains(buenos, c.String()) {
				return nil, noHay(k)
			}
		}
	}
	if q.modelo == "" {
		return nil, malo("model", "missing_required_parameter", "Falta «model». Mira el nombre en /v1/models.")
	}
	if q.Mensajes == nil {
		return nil, malo("messages", "missing_required_parameter", "Falta «messages».")
	}
	a, hayA := limite["max_tokens"]
	c, hayC := limite["max_completion_tokens"]
	switch {
	case hayA && hayC && a != c:
		return nil, malo("max_tokens", "invalid_value", "«max_tokens» y «max_completion_tokens» dicen cosas distintas. Usa solo una.")
	case hayA:
		q.MaxFichas = a
	case hayC:
		q.MaxFichas = c
	}
	if opcionesDirecto != nil {
		if !q.directo {
			return nil, malo("stream_options", "invalid_value", "«stream_options» solo vale con «stream»: true.")
		}
		var o map[string]json.RawMessage
		if json.Unmarshal(opcionesDirecto, &o) != nil {
			return nil, malo("stream_options", "invalid_type", "«stream_options» debe ser un objeto.")
		}
		for k, v := range o {
			var si bool
			if esNulo(v) {
				continue
			}
			if json.Unmarshal(v, &si) != nil {
				return nil, malo("stream_options."+k, "invalid_type", "«stream_options.%s» debe ser true o false.", k)
			}
			switch {
			case k == "include_usage":
				q.uso = si
			case si:
				return nil, noHay("stream_options." + k)
			}
		}
	}
	return q, nil
}

func leerStop(v json.RawMessage) ([]string, error) {
	var uno string
	if json.Unmarshal(v, &uno) == nil {
		if uno == "" {
			return nil, malo("stop", "invalid_value", "«stop» no puede estar vacío.")
		}
		return []string{uno}, nil
	}
	var varios []string
	if json.Unmarshal(v, &varios) != nil {
		return nil, malo("stop", "invalid_type", "«stop» debe ser un texto o una lista de textos.")
	}
	if len(varios) > maxStops || slices.Contains(varios, "") {
		return nil, malo("stop", "invalid_value", "«stop» admite hasta %d textos no vacíos.", maxStops)
	}
	return varios, nil
}

// leerMensajes pasa la conversación al formato propio. Solo texto.
func leerMensajes(v json.RawMessage) ([]motor.Mensaje, error) {
	var l []map[string]json.RawMessage
	if json.Unmarshal(v, &l) != nil || len(l) == 0 {
		return nil, malo("messages", "invalid_type", "«messages» debe ser una lista con al menos un mensaje.")
	}
	var r []motor.Mensaje
	for i, x := range l {
		donde := fmt.Sprintf("messages[%d]", i)
		var rol string
		if json.Unmarshal(x["role"], &rol) != nil {
			return nil, malo(donde+".role", "invalid_type", "Falta el papel («role») del mensaje %d.", i)
		}
		claves := make([]string, 0, len(x))
		for k := range x {
			claves = append(claves, k)
		}
		sort.Strings(claves)
		for _, k := range claves {
			if k == "role" || k == "content" || esNulo(x[k]) || k == "annotations" && string(x[k]) == "[]" || k == "tool_calls" && string(x[k]) == "[]" {
				continue
			}
			return nil, noHay(donde + "." + k)
		}
		if _, hay := x["content"]; !hay || esNulo(x["content"]) {
			return nil, malo(donde+".content", "invalid_type", "El mensaje %d no tiene texto.", i)
		}
		t, err := leerTexto(x["content"], donde+".content")
		if err != nil {
			return nil, err
		}
		switch rol {
		case "system", "developer":
			// Varias instrucciones seguidas al principio se unen; en medio no hay forma honrada de cumplirlas.
			if len(r) == 1 && r[0].Rol == "sistema" {
				r[0].Texto += "\n\n" + t
				continue
			}
			if len(r) > 0 {
				return nil, malo(donde+".role", "unsupported_value", "Las instrucciones «%s» solo pueden ir al principio de la conversación.", rol)
			}
			r = append(r, motor.Mensaje{Rol: "sistema", Texto: t})
		case "user":
			if strings.TrimSpace(t) == "" {
				return nil, malo(donde+".content", "invalid_value", "El mensaje %d está vacío.", i)
			}
			r = append(r, motor.Mensaje{Rol: "usuario", Texto: t})
		case "assistant":
			r = append(r, motor.Mensaje{Rol: "asistente", Texto: t})
		case "tool", "function":
			return nil, noHay(donde + ".role")
		default:
			return nil, malo(donde+".role", "invalid_value", "No conozco el papel «%s».", rol)
		}
	}
	if r[len(r)-1].Rol != "usuario" {
		return nil, malo("messages", "invalid_value", "El último mensaje debe ser de quien pregunta («user»).")
	}
	return r, nil
}

func leerTexto(v json.RawMessage, donde string) (string, error) {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s, nil
	}
	var partes []map[string]json.RawMessage
	if json.Unmarshal(v, &partes) != nil {
		return "", malo(donde, "invalid_type", "El contenido debe ser un texto o una lista de partes.")
	}
	var b strings.Builder
	for i, p := range partes {
		var tipo string
		_ = json.Unmarshal(p["type"], &tipo)
		aqui := fmt.Sprintf("%s[%d]", donde, i)
		if tipo != "text" {
			if tipo == "" {
				return "", malo(aqui+".type", "invalid_type", "Falta el tipo de una parte del mensaje.")
			}
			return "", malo(aqui+".type", "unsupported_value", "«%s» no está disponible: este puente solo admite texto, sin imágenes, sonido ni ficheros.", tipo)
		}
		if json.Unmarshal(p["text"], &s) != nil {
			return "", malo(aqui+".text", "invalid_type", "Una parte de texto no trae texto.")
		}
		b.WriteString(s)
	}
	return b.String(), nil
}
