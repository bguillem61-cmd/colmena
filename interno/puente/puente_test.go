package puente

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/motor"
)

const claveDePrueba = "red-prueba"

// imitado contesta trozos fijos, con pausas, y recuerda lo que se le pidió.
type imitado struct {
	trozos  []string
	pausa   time.Duration
	err     error // al final
	antes   error // antes de escribir nada
	res     Resultado
	mu      sync.Mutex
	pedidas []Peticion
	dentro  atomic.Int32
	maximo  atomic.Int32
	cortado atomic.Int32
}

func (f *imitado) Ruta() string { return "local" }
func (f *imitado) Modelo(context.Context) (Modelo, error) {
	return Modelo{ID: "modelo-1", Nombre: "Modelo 1", Origen: "sitio", Manifiesto: strings.Repeat("ab", 32), Motor: "m1"}, nil
}
func (f *imitado) Responder(ctx context.Context, p Peticion, cada func(string)) (Resultado, error) {
	f.mu.Lock()
	f.pedidas = append(f.pedidas, p)
	f.mu.Unlock()
	if n := f.dentro.Add(1); n > f.maximo.Load() {
		f.maximo.Store(n)
	}
	defer f.dentro.Add(-1)
	if f.antes != nil {
		return Resultado{}, f.antes
	}
	for _, t := range f.trozos {
		select {
		case <-time.After(f.pausa):
		case <-ctx.Done():
			f.cortado.Add(1)
			return Resultado{Fin: "cancelado", FichasEntrada: 3, Fichas: 1}, ctx.Err()
		}
		cada(t)
	}
	r := f.res
	if r.Fin == "" {
		r = Resultado{Fin: "eog", FichasEntrada: 7, Fichas: len(f.trozos)}
	}
	return r, f.err
}

func poner(t *testing.T, f *imitado, cambiar func(*Config)) *httptest.Server {
	t.Helper()
	c := Config{Clave: claveDePrueba, Quien: f, ALaVez: 1, Cola: 2, Latido: 20 * time.Millisecond}
	if cambiar != nil {
		cambiar(&c)
	}
	p, err := Nuevo(c)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(p.Rutas())
	t.Cleanup(s.Close)
	return s
}

func mandarA(t *testing.T, s *httptest.Server, cuerpo string) (int, string, http.Header) {
	t.Helper()
	r, err := http.NewRequest("POST", s.URL+"/v1/chat/completions", strings.NewReader(cuerpo))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+claveDePrueba)
	resp, err := s.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

const base = `"model":"modelo-1","messages":[{"role":"user","content":"hola"}]`

func TestRespuestaEntera(t *testing.T) {
	f := &imitado{trozos: []string{"Hola", ", ", "mundo"}}
	s := poner(t, f, nil)
	n, b, h := mandarA(t, s, `{`+base+`,"max_tokens":5000,"temperature":0.7,"user":"x","n":1,"top_p":1,"response_format":{"type":"text"},"tools":null,"stream":false}`)
	var v struct {
		ID, Object, Model string
		Choices           []struct {
			Message       struct{ Role, Content string }
			Finish_reason string
		}
		Usage map[string]int
		Red   map[string]any
	}
	if err := json.Unmarshal([]byte(b), &v); err != nil || n != 200 {
		t.Fatal(n, b, err)
	}
	if v.Object != "chat.completion" || v.Model != "modelo-1" || !strings.HasPrefix(v.ID, "chatcmpl-") || v.Choices[0].Message.Content != "Hola, mundo" ||
		v.Choices[0].Message.Role != "assistant" || v.Choices[0].Finish_reason != "stop" || v.Usage["total_tokens"] != 10 || v.Red["salio_de_este_ordenador"] != false || h.Get("X-Red-Ruta") != "local" {
		t.Fatalf("%s", b)
	}
	if p := f.pedidas[0]; p.MaxFichas != MaxFichas || p.TMil != 700 || p.Mensajes[0] != (motor.Mensaje{Rol: "usuario", Texto: "hola"}) {
		t.Fatalf("%+v", p)
	}
}

// leerDirecto separa los eventos SSE como lo hacen las librerías.
func leerDirecto(t *testing.T, b string) (trozos []map[string]any, fin bool) {
	t.Helper()
	for _, l := range strings.Split(b, "\n") {
		d, ok := strings.CutPrefix(l, "data: ")
		if !ok {
			if l != "" && !strings.HasPrefix(l, ":") {
				t.Fatalf("línea rara: %q", l)
			}
			continue
		}
		if d == "[DONE]" {
			fin = true
			continue
		}
		if fin {
			t.Fatal("datos después de [DONE]")
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(d), &v); err != nil {
			t.Fatal(err)
		}
		trozos = append(trozos, v)
	}
	return trozos, fin
}

func TestEnDirecto(t *testing.T) {
	s := poner(t, &imitado{trozos: []string{"Ho", "la"}, pausa: 50 * time.Millisecond}, nil)
	n, b, h := mandarA(t, s, `{`+base+`,"stream":true,"stream_options":{"include_usage":true}}`)
	if n != 200 || !strings.HasPrefix(h.Get("Content-Type"), "text/event-stream") {
		t.Fatal(n, h)
	}
	l, fin := leerDirecto(t, b)
	if !fin || len(l) != 5 {
		t.Fatalf("%d trozos, fin %v\n%s", len(l), fin, b)
	}
	if !strings.Contains(b, ": sigo") {
		t.Error("sin latidos en una respuesta lenta")
	}
	id, texto := l[0]["id"], ""
	for i, x := range l {
		u, hay := x["usage"]
		if !hay || (i < 4) != (u == nil) || x["id"] != id || x["object"] != "chat.completion.chunk" {
			t.Fatalf("trozo %d: %v", i, x)
		}
		for _, c := range x["choices"].([]any) {
			d := c.(map[string]any)["delta"].(map[string]any)
			if s, ok := d["content"].(string); ok {
				texto += s
			}
		}
	}
	if texto != "Hola" || l[0]["choices"].([]any)[0].(map[string]any)["delta"].(map[string]any)["role"] != "assistant" ||
		l[3]["choices"].([]any)[0].(map[string]any)["finish_reason"] != "stop" || len(l[4]["choices"].([]any)) != 0 || l[4]["usage"].(map[string]any)["total_tokens"] != 9.0 {
		t.Fatalf("%s", b)
	}
	_, b, _ = mandarA(t, s, `{`+base+`,"stream":true}`)
	if strings.Contains(b, "usage") {
		t.Fatal("manda usage sin pedirlo")
	}
}

// Todo lo que no se sabe hacer se rechaza y se nombra. Nada se ignora en silencio.
func TestRechazaLoQueNoSabe(t *testing.T) {
	f := &imitado{trozos: []string{"x"}}
	s := poner(t, f, nil)
	casos := map[string]string{ // opción → parámetro que debe nombrar
		`"tools":[{"type":"function","function":{"name":"f"}}]`: "tools",
		`"tool_choice":"auto"`:                                                "tool_choice",
		`"functions":[{"name":"f"}]`:                                          "functions",
		`"parallel_tool_calls":true`:                                          "parallel_tool_calls",
		`"response_format":{"type":"json_object"}`:                            "response_format",
		`"response_format":{"type":"json_schema","json_schema":{"name":"x"}}`: "response_format",
		`"n":2`:                                    "n",
		`"n":0`:                                    "n",
		`"logprobs":true`:                          "logprobs",
		`"top_logprobs":3`:                         "top_logprobs",
		`"presence_penalty":0.1`:                   "presence_penalty",
		`"frequency_penalty":-1`:                   "frequency_penalty",
		`"logit_bias":{"1":2}`:                     "logit_bias",
		`"top_p":0.9`:                              "top_p",
		`"seed":1`:                                 "seed",
		`"reasoning_effort":"high"`:                "reasoning_effort",
		`"modalities":["audio"]`:                   "modalities",
		`"audio":{"voice":"x"}`:                    "audio",
		`"store":true`:                             "store",
		`"metadata":{"a":"b"}`:                     "metadata",
		`"web_search_options":{}`:                  "web_search_options",
		`"prediction":{"type":"x"}`:                "prediction",
		`"inventado":1`:                            "inventado",
		`"min_p":0.1`:                              "min_p",
		`"temperature":0`:                          "temperature",
		`"temperature":2`:                          "temperature",
		`"temperature":"x"`:                        "temperature",
		`"max_tokens":0`:                           "max_tokens",
		`"max_tokens":-5`:                          "max_tokens",
		`"max_tokens":1.5`:                         "max_tokens",
		`"max_completion_tokens":0`:                "max_completion_tokens",
		`"max_tokens":5,"max_completion_tokens":6`: "max_tokens",
		`"stop":""`:                                "stop",
		`"stop":["a",""]`:                          "stop",
		`"stop":["1","2","3","4","5"]`:             "stop",
		`"stop":3`:                                 "stop",
		`"stream":"si"`:                            "stream",
		`"stream_options":{"include_usage":true}`:  "stream_options",
		`"stream":true,"stream_options":{"include_obfuscation":true}`: "stream_options.include_obfuscation",
	}
	for op, param := range casos {
		n, b, _ := mandarA(t, s, `{`+base+`,`+op+`}`)
		var e struct {
			Error struct{ Message, Type, Param, Code string }
		}
		if json.Unmarshal([]byte(b), &e) != nil || n != 400 || e.Error.Param != param || e.Error.Type != "invalid_request_error" || e.Error.Code == "" || e.Error.Message == "" {
			t.Errorf("%s: %d %s", op, n, b)
		}
	}
	mensajes := map[string]string{
		`[]`:                               "messages",
		`"x"`:                              "messages",
		`[{}]`:                             "messages[0].role",
		`[{"role":"user"}]`:                "messages[0].content",
		`[{"role":"user","content":""}]`:   "messages[0].content",
		`[{"role":"user","content":null}]`: "messages[0].content",
		`[{"role":"user","content":7}]`:    "messages[0].content",
		`[{"role":"user","content":"a","name":"b"}]`: "messages[0].name",
		`[{"role":"tool","content":"a"}]`:            "messages[0].role",
		`[{"role":"raro","content":"a"}]`:            "messages[0].role",
		`[{"role":"user","content":"a"},{"role":"system","content":"b"},{"role":"user","content":"c"}]`:                      "messages[1].role",
		`[{"role":"user","content":"a"},{"role":"assistant","content":"b"}]`:                                                 "messages",
		`[{"role":"user","content":"a"},{"role":"assistant","content":"b","tool_calls":[{}]},{"role":"user","content":"c"}]`: "messages[1].tool_calls",
		`[{"role":"user","content":[{"type":"image_url","image_url":{"url":"x"}}]}]`:                                         "messages[0].content[0].type",
		`[{"role":"user","content":[{"type":"text","text":"a"},{"type":"input_audio","input_audio":{}}]}]`:                   "messages[0].content[1].type",
		`[{"role":"user","content":[{"type":"text"}]}]`:                                                                      "messages[0].content[0].text",
	}
	for m, param := range mensajes {
		n, b, _ := mandarA(t, s, `{"model":"modelo-1","messages":`+m+`}`)
		var e struct{ Error struct{ Param string } }
		if json.Unmarshal([]byte(b), &e) != nil || n != 400 || e.Error.Param != param {
			t.Errorf("%s: %d %s", m, n, b)
		}
	}
	for c, espera := range map[string]int{`{`: 400, `[]`: 400, `null`: 400, `{"messages":[{"role":"user","content":"a"}]}`: 400, `{"model":"modelo-1"}`: 400,
		`{"model":"otro","messages":[{"role":"user","content":"a"}]}`: 404, `{` + base + `,"x":"` + strings.Repeat("a", maxCuerpo) + `"}`: 413} {
		if n, b, _ := mandarA(t, s, c); n != espera {
			t.Errorf("%.40s: %d %.200s", c, n, b)
		}
	}
	if len(f.pedidas) > 0 {
		t.Fatalf("una petición rechazada ha llegado a la IA: %+v", f.pedidas)
	}
}

func TestMensajesAdmitidos(t *testing.T) {
	f := &imitado{trozos: []string{"x"}}
	s := poner(t, f, nil)
	n, b, _ := mandarA(t, s, `{"model":"modelo-1","messages":[{"role":"developer","content":"Uno"},{"role":"system","content":[{"type":"text","text":"Dos"}]},
		{"role":"user","content":"a"},{"role":"assistant","content":"b","refusal":null,"annotations":[],"tool_calls":[]},{"role":"user","content":[{"type":"text","text":"c"},{"type":"text","text":"d"}]}]}`)
	quiero := []motor.Mensaje{{Rol: "sistema", Texto: "Uno\n\nDos"}, {Rol: "usuario", Texto: "a"}, {Rol: "asistente", Texto: "b"}, {Rol: "usuario", Texto: "cd"}}
	if n != 200 || len(f.pedidas) != 1 || len(f.pedidas[0].Mensajes) != 4 {
		t.Fatal(n, b)
	}
	for i, m := range f.pedidas[0].Mensajes {
		if m != quiero[i] {
			t.Errorf("%d: %+v", i, m)
		}
	}
}

func TestClaveYRutas(t *testing.T) {
	s := poner(t, &imitado{}, nil)
	for _, c := range []struct {
		metodo, ruta, clave string
		n                   int
	}{{"GET", "/v1/models", claveDePrueba, 200}, {"GET", "/v1/models/modelo-1", claveDePrueba, 200}, {"GET", "/v1/models/otro", claveDePrueba, 404},
		{"GET", "/v1/models", "", 401}, {"GET", "/v1/models", "mala", 401}, {"GET", "/v1/models", claveDePrueba + "x", 401},
		{"POST", "/v1/embeddings", claveDePrueba, 404}, {"GET", "/v1/chat/completions", claveDePrueba, 404}, {"GET", "/", "", 404}, {"POST", "/v1/chat/completions", "", 401}} {
		r, _ := http.NewRequest(c.metodo, s.URL+c.ruta, strings.NewReader("{}"))
		if c.clave != "" {
			r.Header.Set("Authorization", "Bearer "+c.clave)
		}
		resp, err := s.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != c.n || c.n != 200 && !strings.Contains(string(b), `"error":{`) {
			t.Errorf("%+v: %d %s", c, resp.StatusCode, b)
		}
		if resp.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Error("una página web cualquiera no debe poder usar el puente")
		}
	}
}

// Los textos de «stop» se encuentran aunque lleguen partidos, y no se enseña ni un trozo de ellos.
func TestStop(t *testing.T) {
	for _, c := range []struct {
		trozos []string
		stop   string
		quiero string
		fin    string
	}{
		{[]string{"uno FIN dos"}, `"FIN"`, "uno ", "stop"},
		{[]string{"uno F", "I", "N dos"}, `["FIN"]`, "uno ", "stop"},
		{[]string{"uno F", "I", "G dos"}, `["FIN"]`, "uno FIG dos", "stop"},
		{[]string{"aab", "aab", "aac"}, `["aaba","aac"]`, "", "stop"},
		{[]string{"x\n", "\ny"}, `["\n\n"]`, "x", "stop"},
		{[]string{"termina en F"}, `["FIN"]`, "termina en F", "stop"},
		{[]string{"ñ", "á", "FIN"}, `["áFIN"]`, "ñ", "stop"},
	} {
		for _, directo := range []bool{false, true} {
			f := &imitado{trozos: append(c.trozos, "sobra"), pausa: time.Millisecond}
			if !strings.Contains(strings.Join(c.trozos, ""), "FIN") && c.fin == "stop" && !strings.Contains(c.stop, `\n`) && !strings.Contains(c.stop, "aac") {
				f.trozos = c.trozos
			}
			s := poner(t, f, nil)
			op := ""
			if directo {
				op = `,"stream":true`
			}
			n, b, _ := mandarA(t, s, `{`+base+`,"stop":`+c.stop+op+`}`)
			var texto, fin string
			if directo {
				l, hay := leerDirecto(t, b)
				if !hay {
					t.Errorf("%q: sin [DONE]", c.trozos)
				}
				for _, x := range l {
					for _, y := range x["choices"].([]any) {
						z := y.(map[string]any)
						if s, ok := z["delta"].(map[string]any)["content"].(string); ok {
							texto += s
						}
						if s, ok := z["finish_reason"].(string); ok {
							fin = s
						}
					}
				}
			} else {
				var v struct {
					Choices []struct {
						Message       struct{ Content string }
						Finish_reason string
					}
				}
				if json.Unmarshal([]byte(b), &v) != nil || n != 200 {
					t.Fatal(n, b)
				}
				texto, fin = v.Choices[0].Message.Content, v.Choices[0].Finish_reason
			}
			if texto != c.quiero || fin != c.fin {
				t.Errorf("%q stop %s directo %v: %q %s, se esperaba %q", c.trozos, c.stop, directo, texto, fin, c.quiero)
			}
		}
	}
}

func TestFalloYEspera(t *testing.T) {
	for _, c := range []struct {
		err    error
		n      int
		espera string
		codigo string
	}{
		{&ErrOcupado{Segundos: 12, Texto: "nadie libre"}, 503, "12", "overloaded"},
		{&ErrLimite{Segundos: 30, Texto: "límite"}, 429, "30", "rate_limit_exceeded"},
		{&ErrOcupado{Texto: "nadie libre"}, 503, "1", "overloaded"},
		{motor.ErrLarga, 400, "", "context_length_exceeded"},
		{errors.New("se ha roto"), 500, "", "internal_error"},
	} {
		for _, op := range []string{"", `,"stream":true`} { // si aún no se ha escrito nada, el error es un error HTTP normal
			n, b, h := mandarA(t, poner(t, &imitado{antes: c.err}, nil), `{`+base+op+`}`)
			if n != c.n || h.Get("Retry-After") != c.espera || !strings.Contains(b, `"code":"`+c.codigo+`"`) {
				t.Errorf("%v: %d %q %s", c.err, n, h.Get("Retry-After"), b)
			}
		}
	}
	// A mitad de una respuesta en directo: dato de error y sin [DONE], para que nadie la crea completa.
	n, b, _ := mandarA(t, poner(t, &imitado{trozos: []string{"a"}, err: errors.New("se ha roto")}, nil), `{`+base+`,"stream":true}`)
	if n != 200 || !strings.Contains(b, `"error":{`) || strings.Contains(b, "[DONE]") {
		t.Errorf("%d %s", n, b)
	}
	if n, b, _ := mandarA(t, poner(t, &imitado{trozos: []string{"a"}, err: errors.New("se ha roto")}, nil), `{`+base+`}`); n != 500 || strings.Contains(b, `"a"`) {
		t.Errorf("respuesta a medias dada por buena: %d %s", n, b)
	}
}

func TestSinNumerosInventados(t *testing.T) {
	_, b, _ := mandarA(t, poner(t, &imitado{trozos: []string{"a"}, res: Resultado{Fin: "largo", FichasEntrada: -1, Fichas: 4, Nodo: "0x1", Responsable: "R"}}, nil), `{`+base+`}`)
	if !strings.Contains(b, `"prompt_tokens":null`) || !strings.Contains(b, `"completion_tokens":4`) || !strings.Contains(b, `"finish_reason":"length"`) || !strings.Contains(b, `"responsable":"R"`) {
		t.Fatal(b)
	}
}

// Una a la vez, dos esperando y las demás, 429 con cuándo volver.
func TestCola(t *testing.T) {
	f := &imitado{trozos: []string{"a", "b"}, pausa: 60 * time.Millisecond}
	s := poner(t, f, nil)
	var buenas, llenas atomic.Int32
	var g sync.WaitGroup
	for range 8 {
		g.Go(func() {
			n, _, h := mandarA(t, s, `{`+base+`}`)
			switch {
			case n == 200:
				buenas.Add(1)
			case n == 429 && h.Get("Retry-After") != "":
				llenas.Add(1)
			default:
				t.Errorf("estado %d", n)
			}
		})
		time.Sleep(3 * time.Millisecond)
	}
	g.Wait()
	if buenas.Load() != 3 || llenas.Load() != 5 || f.maximo.Load() != 1 {
		t.Fatalf("buenas %d, llenas %d, a la vez %d", buenas.Load(), llenas.Load(), f.maximo.Load())
	}
	if n, _, _ := mandarA(t, s, `{`+base+`}`); n != 200 {
		t.Fatal("la cola no se ha vaciado")
	}
}

// Si el cliente se va, la IA deja de escribir y el sitio queda libre.
func TestClienteSeVa(t *testing.T) {
	f := &imitado{trozos: strings.Split(strings.Repeat("a", 1000), ""), pausa: 5 * time.Millisecond}
	s := poner(t, f, nil)
	ctx, cortar := context.WithCancel(context.Background())
	r, _ := http.NewRequestWithContext(ctx, "POST", s.URL+"/v1/chat/completions", strings.NewReader(`{`+base+`,"stream":true}`))
	r.Header.Set("Authorization", "Bearer "+claveDePrueba)
	resp, err := s.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	cortar()
	resp.Body.Close()
	for limite := time.Now().Add(3 * time.Second); f.dentro.Load() > 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(limite) {
			t.Fatal("sigue escribiendo para nadie")
		}
	}
	if f.cortado.Load() != 1 {
		t.Fatal("no se ha cortado")
	}
}

func FuzzPeticion(f *testing.F) {
	for _, s := range []string{`{` + base + `}`, `{"messages":[{"role":"user","content":[{"type":"text","text":"a"}]}],"stop":["a"]}`, `{"stream_options":{"a":null}}`, `[]`, `{"messages":[null]}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := leerPeticion(b)
		if err != nil {
			var x *fallo
			if !errors.As(err, &x) || x.estado != 400 {
				t.Fatalf("error raro: %v", err)
			}
			return
		}
		if p.modelo == "" || len(p.Mensajes) == 0 || p.MaxFichas < 1 || p.MaxFichas > MaxFichas || p.TMil != 0 && (p.TMil < TMinima || p.TMil > TMaxima) {
			t.Fatalf("petición mala aceptada: %+v", p)
		}
	})
}
