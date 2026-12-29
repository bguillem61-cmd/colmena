package puente

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// escritor manda la respuesta entera o en directo, según lo pedido.
type escritor struct {
	w      http.ResponseWriter
	c      *http.ResponseController
	q      *peticion
	m      Modelo
	ruta   string
	id     string
	creado int64

	mu      sync.Mutex
	abierto bool
	junto   strings.Builder
}

func (e *escritor) abrir() {
	if e.abierto {
		return
	}
	e.abierto = true
	e.w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	e.w.Header().Set("X-Accel-Buffering", "no")
	e.w.WriteHeader(200)
}

func (e *escritor) dato(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // solo tipos propios
	}
	fmt.Fprintf(e.w, "data: %s\n\n", b)
}

func (e *escritor) latir() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.abierto {
		return // hasta que haya algo que decir se puede contestar un error normal
	}
	fmt.Fprint(e.w, ": sigo\n\n")
	_ = e.c.Flush()
}

func (e *escritor) base(objeto string) map[string]any {
	return map[string]any{"id": e.id, "object": objeto, "created": e.creado, "model": e.m.ID, "system_fingerprint": e.huella()}
}

func (e *escritor) huella() string {
	h := e.m.Manifiesto
	if len(h) > 12 {
		h = h[:12]
	}
	return strings.Trim("rv1-"+e.m.Motor+"-"+h, "-")
}

func (e *escritor) trozo(delta map[string]any, fin any) {
	v := e.base("chat.completion.chunk")
	v["choices"] = []any{map[string]any{"index": 0, "delta": delta, "logprobs": nil, "finish_reason": fin}}
	if e.q.uso {
		v["usage"] = nil
	}
	e.dato(v)
}

func (e *escritor) texto(t string) {
	if t == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.q.directo {
		e.junto.WriteString(t)
		return
	}
	if !e.abierto {
		e.abrir()
		e.trozo(map[string]any{"role": "assistant", "content": "", "refusal": nil}, nil)
	}
	e.trozo(map[string]any{"content": t}, nil)
	_ = e.c.Flush()
}

func motivoFin(f string) string {
	if f == "eog" {
		return "stop"
	}
	return "length" // largo o bucle: se ha cortado
}

// uso: solo números medidos. Si no se sabe alguno, va null; nunca un 0 inventado.
func uso(r Resultado) map[string]any {
	n := func(x int) any {
		if x < 0 {
			return nil
		}
		return x
	}
	u := map[string]any{"prompt_tokens": n(r.FichasEntrada), "completion_tokens": n(r.Fichas), "total_tokens": nil}
	if r.FichasEntrada >= 0 && r.Fichas >= 0 {
		u["total_tokens"] = r.FichasEntrada + r.Fichas
	}
	return u
}

// extra dice de dónde sale la respuesta: modelo, origen, si ha salido de este ordenador y quién contestó.
func (e *escritor) extra(r Resultado) map[string]any {
	x := map[string]any{"ruta": e.ruta, "salio_de_este_ordenador": e.ruta != "local", "modelo": e.m.Nombre,
		"origen": e.m.Origen, "manifiesto": e.m.Manifiesto, "fin": r.Fin, "hecho_por": "ia"}
	if r.Nodo != "" {
		x["nodo"], x["responsable"] = r.Nodo, r.Responsable
	}
	if r.Paga {
		x["fichas_pagadas"] = r.Pagadas
		if r.SinPagar != "" {
			x["sin_pagar"] = r.SinPagar
		}
	}
	return x
}

func (e *escritor) final(r Resultado) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.q.directo {
		v := e.base("chat.completion")
		v["choices"] = []any{map[string]any{"index": 0, "logprobs": nil, "finish_reason": motivoFin(r.Fin),
			"message": map[string]any{"role": "assistant", "content": e.junto.String(), "refusal": nil}}}
		v["usage"], v["red"] = uso(r), e.extra(r)
		mandar(e.w, 200, v)
		return
	}
	if !e.abierto {
		e.abrir()
		e.trozo(map[string]any{"role": "assistant", "content": "", "refusal": nil}, nil)
	}
	e.trozo(map[string]any{}, motivoFin(r.Fin))
	if e.q.uso {
		v := e.base("chat.completion.chunk")
		v["choices"], v["usage"], v["red"] = []any{}, uso(r), e.extra(r)
		e.dato(v)
	}
	fmt.Fprint(e.w, "data: [DONE]\n\n")
	_ = e.c.Flush()
}

func (e *escritor) error(f *fallo) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.abierto {
		mandarError(e.w, f)
		return
	}
	// Ya se ha contestado 200: las librerías oficiales convierten este dato en un error.
	e.dato(f.cuerpo())
	_ = e.c.Flush()
}

// corte busca los textos de «stop» aunque lleguen partidos en trozos.
type corte struct {
	stop    []string
	cola    string // final del texto que podría ser el principio de un stop
	cortado bool
}

func nuevoCorte(s []string) *corte { return &corte{stop: s} }

// pasar devuelve el texto que ya es seguro enseñar.
func (c *corte) pasar(t string) string {
	if c.cortado {
		return ""
	}
	if len(c.stop) == 0 {
		return t
	}
	t = c.cola + t
	c.cola = ""
	primero := -1
	for _, s := range c.stop {
		if i := strings.Index(t, s); i >= 0 && (primero < 0 || i < primero) {
			primero = i
		}
	}
	if primero >= 0 {
		c.cortado = true
		return t[:primero]
	}
	// Guarda el final más largo que sea principio de algún stop.
	guardar := 0
	for _, s := range c.stop {
		for n := min(len(s)-1, len(t)); n > guardar; n-- {
			if strings.HasSuffix(t, s[:n]) {
				guardar = n
				break
			}
		}
	}
	c.cola = t[len(t)-guardar:]
	return t[:len(t)-guardar]
}

func (c *corte) resto() string {
	if c.cortado {
		return ""
	}
	r := c.cola
	c.cola = ""
	return r
}
