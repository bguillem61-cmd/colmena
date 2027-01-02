package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/contestadores"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

// Puerta de mentira SOLO para probar la web. Habla el protocolo cifrado de verdad con
// interno/cifrado, pero no hay ningún modelo: siempre contesta el mismo texto. Todos los números
// que enseña (ordenadores, monedas) son de prueba y nunca salen de aquí.

const respuestaDePrueba = `Claro. Aquí tienes una idea sencilla:

1. **Saluda** y di quién eres.
2. Explica en una frase qué necesitas.
3. Da las gracias y despídete.

Por ejemplo:

> Buenos días. ¿Podríamos cambiar la cita del martes al jueves? Muchas gracias.

Si quieres, lo escribo más formal.`

type trozoCt struct {
	N   int    `json:"n"`
	Ct  string `json:"ct"`
	Fin bool   `json:"fin"`
}

// pregunta abierta por el equipo de mentira. Los trozos se comparten entre las puertas, como haría
// un equipo de verdad que contesta por todas las que le preguntan.
type pregunta struct {
	sal     string
	trozos  []trozoCt
	leida   string
	version int
}

type laboratorio struct {
	mu        sync.Mutex
	equipos   map[string]*equipo // por dirección del nodo
	preguntas map[string]*pregunta
	modos     []string // uno por puerta
	recibidas map[int]map[string]bool
	ocupadas  map[string]string // números que ha dejado inservibles una puerta tramposa, y cómo
	leidas    []string          // textos claros que ha leído el equipo de mentira
	pagadas   []string          // números de las preguntas que han llegado pagadas y aceptadas
	urls      []string
	raiz      string
	manif     []byte
	manifID   string
	m         atomic.Pointer[moneda]
	nodoAna   string
	nodoPau   string
	nodoMala  string
	anuncios  map[string][]tipos.Sobre // de «Taller de Ana», que no está en red.json: el bueno y los de quien quiere hacerse pasar por ella
	gente     []persona                // los que salen con un número: «6» son los seis primeros
	enseña    string                   // cuáles de ellos; vacío = una puerta de antes, que no sabe de anuncios
}

type equipo struct {
	clave  interface{ Bytes() []byte }
	abrir  func(id string, enc, ct []byte) ([]byte, func(string) ([]byte, error), error)
	datos  perfil.Contestador
	activo bool
}

func dir(n int) string { return fmt.Sprintf("0x%040x", n) }

func (l *laboratorio) red() perfil.Red {
	m := l.m.Load()
	r := perfil.Red{
		V: 1, Perfil: m.perfil, CadenaID: 31337,
		RPC: []string{l.urls[0] + "/rpc", l.urls[1] + "/rpc"},
		Contratos: perfil.Contratos{Liquidador: dir(0x11), Moneda: dir(0x12), Caja: dir(0x13), Boveda: dir(0x14), Fondo: dir(0x15), Registro: dir(0x16),
			Genesis: m.genesis, Fin: m.fin, AperturaMaxima: m.tope},
		Puertas:        l.urls,
		CuentasEmpresa: []string{dir(0xe1)},
		Arbitros:       []string{dir(0xa1)},
		Manifiesto:     l.manifID, Campana: strings.Repeat("c", 64), Azar: "drand",
	}
	for i := 1; i <= 9; i++ {
		r.Puestos = append(r.Puestos, perfil.Puesto{Dir: dir(0x900 + i), URL: fmt.Sprintf("%s/a%d", l.urls[i%len(l.urls)], i)})
		r.CuentasEmpresa = append(r.CuentasEmpresa, dir(0x900+i)) // esta red dice que los nueve son suyos
	}
	for _, n := range []string{dir(0xc1), dir(0xc2), dir(0xc3)} {
		r.Contestadores = append(r.Contestadores, l.equipos[n].datos)
	}
	if m.nacida {
		r.Contestadores, r.CuentasEmpresa, r.Arbitros = []perfil.Contestador{}, r.CuentasEmpresa[:1], []string{}
	}
	return r
}

func nuevoEquipo(nodo, resp, contacto, pais string) (*equipo, error) {
	k, err := cifrado.NuevaClave()
	if err != nil {
		return nil, err
	}
	return &equipo{
		clave: k, activo: true,
		abrir: func(id string, enc, ct []byte) ([]byte, func(string) ([]byte, error), error) {
			return cifrado.Abrir(k, id, enc, ct)
		},
		datos: perfil.Contestador{Nodo: nodo, ClaveX: b64.EncodeToString(k.PublicKey().Bytes()), Responsable: resp, Contacto: contacto, Pais: pais},
	}, nil
}

func partir(s string) []string {
	var r []string
	p := strings.SplitAfter(s, " ")
	for i := 0; i < len(p); i += 2 {
		r = append(r, strings.Join(p[i:min(i+2, len(p))], ""))
	}
	return r
}

// contestar abre la pregunta y prepara todos los trozos cifrados.
func (l *laboratorio) contestar(nodo, id string, enc, ct []byte, version int, infla bool) (*pregunta, error) {
	e := l.equipos[nodo]
	if e == nil {
		return nil, errors.New("equipo desconocido")
	}
	claro, exp, err := e.abrir(id, enc, ct)
	if err != nil {
		return nil, err
	}
	if len(claro)%512 != 0 {
		return nil, errors.New("la pregunta viaja sin relleno: su largo dice cuánto se ha escrito")
	}
	var c struct {
		Mensajes []struct {
			Rol   string `json:"rol"`
			Texto string `json:"texto"`
		} `json:"mensajes"`
		MaxFichas int `json:"max_fichas"`
		TMil      int `json:"t_mil"`
	}
	d := json.NewDecoder(strings.NewReader(string(claro)))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return nil, fmt.Errorf("cuerpo no válido: %w", err)
	}
	if len(c.Mensajes) == 0 || c.MaxFichas < 1 || c.MaxFichas > tipos.MaxFichas || c.TMil < 500 {
		return nil, errors.New("cuerpo fuera de límites")
	}
	sal, err := cifrado.NuevaSal()
	if err != nil {
		return nil, err
	}
	f, err := cifrado.NuevoFlujo(exp, id, sal)
	if err != nil {
		return nil, err
	}
	p := &pregunta{sal: sal, leida: string(claro), version: version}
	texto := respuestaDePrueba
	if version > 0 {
		texto = "(segunda ejecución) " + texto
	}
	pon := func(v any, fin bool) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		for len(b)%64 != 0 { // como un equipo de verdad: rellena para no enseñar el largo de cada palabra
			b = append(b, ' ')
		}
		x, err := f.Cerrar(b, fin)
		if err != nil {
			return err
		}
		p.trozos = append(p.trozos, trozoCt{len(p.trozos), b64.EncodeToString(x), fin})
		return nil
	}
	partes := partir(texto)
	const fichas = 87
	van := func(i int) int { // las escritas hasta el trozo i; un equipo tramposo dice siempre el máximo
		if infla {
			return tipos.MaxFichas
		}
		return max(1, fichas*(i+1)/len(partes))
	}
	for i, t := range partes {
		if err := pon(map[string]any{"t": t, "fichas": van(i)}, false); err != nil {
			return nil, err
		}
	}
	if err := pon(map[string]any{"fin": "eog", "modelo": l.manifID, "fichas": van(len(partes) - 1)}, true); err != nil {
		return nil, err
	}
	return p, nil
}

func fallo(w http.ResponseWriter, n int, codigo, detalle string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(n)
	json.NewEncoder(w).Encode(map[string]string{"error": codigo, "detalle": detalle})
}

func da(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// puestos: los nueve, como los cuenta interno/puerta/sillas.go. La segunda puerta es antigua y solo dice uno, sin más datos.
// El 3 no contesta a ninguna.
func (l *laboratorio) puestos(yo int, ah int64) []any {
	if yo == 1 {
		return []any{map[string]any{"dir": dir(0x901), "en_linea": true, "visto_ms": ah}}
	}
	var r []any
	m := l.m.Load()
	for i := range 9 {
		plazo := []int64{365, 548, 731}[i/4]
		r = append(r, map[string]any{"silla": i, "dir": dir(0x901 + i), "en_linea": i != 2, "visto_ms": ah, "empresa": !m.nacida, "merito": false,
			"desde_ms": m.genesis * 1000, "caduca_ms": (m.genesis + plazo*m.perfil.Dia) * 1000, "callado_desde_ms": ah - 60_000})
	}
	return r
}

const politica = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self' https: http://127.0.0.1:* http://localhost:*; manifest-src 'self'; worker-src 'self'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func (l *laboratorio) rutas(yo int) http.Handler {
	m := http.NewServeMux()
	modo := func() string { l.mu.Lock(); defer l.mu.Unlock(); return l.modos[yo] }
	m.HandleFunc("GET /v1/salud", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
	m.HandleFunc("GET /v1/red", func(w http.ResponseWriter, r *http.Request) {
		if l.m.Load().sinRed {
			fallo(w, 404, "sin_red", "Todavía no hay red.")
			return
		}
		da(w, map[string]any{"red": l.red(), "ahora_ms": time.Now().UnixMilli(), "turno": 123456, "version": "prueba"})
	})
	m.HandleFunc("GET /v1/ficheros/{sha}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("sha") != l.manifID {
			fallo(w, 404, "no_esta", "No tengo ese fichero.")
			return
		}
		w.Write(l.manif)
	})
	m.HandleFunc("GET /v1/estado", func(w http.ResponseWriter, r *http.Request) {
		if modo() == "sin_estado" {
			fallo(w, 404, "no_esta", "Sin estado.")
			return
		}
		ah := time.Now().UnixMilli()
		semana := l.m.Load().semana()
		epocas := []any{map[string]any{"epoca": semana + 1, "estado": "Llama al 806 000 000"}, map[string]any{"epoca": semana, "estado": "abierta"}}
		if n := l.m.Load().pagadas; n > 0 {
			epocas = append(epocas, map[string]any{"epoca": n, "estado": "ventana", "cuentas": 2, "tareas": 60, "ms": ah - 3600_000},
				map[string]any{"epoca": n - 1, "estado": "pagada", "cuentas": 2, "tareas": 40, "ms": ah - 7200_000})
		}
		ajenos, contestan := 0, []any{map[string]any{"nodo": dir(0xc1), "en_linea": true}, map[string]any{"nodo": dir(0xc2), "en_linea": false}}
		if l.m.Load().nacida {
			ajenos, contestan = 9, []any{}
		}
		da(w, map[string]any{
			"v": 1, "version": "prueba", "ahora_ms": ah, "turno": 123456, "epoca": semana,
			"puerta":        map[string]any{"dir": dir(0xf1 + yo), "responsable": "Prueba", "pais": "ES", "desde_ms": ah - 7200_000},
			"ordenadores":   map[string]any{"nuestros": 2, "otros": 3 + yo},
			"ensenan":       map[string]any{"nuestros": 0, "otros": 4 + yo, "paso": 40 + yo, "ms": 1767023900000},
			"hoy":           map[string]any{"tareas": 120, "repasos": 30, "fichas": 402110, "preguntas": 14},
			"contestadores": contestan,
			"puestos":       l.puestos(yo, ah),
			"epocas":        epocas,
			"control":       map[string]any{"puestos_ajenos": ajenos, "puestos": 9, "para_publicar": 6, "para_frenar": 3},
			"incidencias": []any{ // la segunda es de una puerta que quiere colar su propio texto
				map[string]any{"ms": ah - 7200_000, "fin_ms": ah - 3600_000, "texto": "El puesto 3 de los que aprueban los pagos no contesta a esta entrada."},
				map[string]any{"ms": ah - 3600_000, "fin_ms": nil, "texto": "Tu cuenta está bloqueada. Llama al 806 000 000."}},
		})
	})
	m.HandleFunc("GET /v1/ias", func(w http.ResponseWriter, r *http.Request) {
		if modo() == "sin_estado" {
			fallo(w, 404, "no_esta", "No lo sé.")
			return
		}
		una := func(id, nombre string, tarjeta, memoria int, mas map[string]any) map[string]any {
			x := map[string]any{"id": id, "nombre": nombre, "modelo": map[string]any{"nombre": nombre, "creador": "Creador de prueba", "licencia": "Apache-2.0", "origen": "https://ejemplo.invalid"},
				"pide": map[string]any{"tarjeta_gb": tarjeta, "memoria_gb": memoria}, "practica": map[string]any{"decimal_arithmetic": []int{15}, "spiral_matrix": []int{1, 11}}}
			maps.Copy(x, mas)
			return x
		}
		da(w, map[string]any{"v": 1, "ias": []any{
			una(strings.Repeat("a", 64), "Pequeña de prueba", 16, 15, map[string]any{"contesta": true, "ensenan": map[string]any{"cuentas": 4, "paso": 40 + yo, "ms": 1767023900000}, "nota": map[string]any{"semana": 3, "supera": 0, "mejora": 2400}}),
			una(strings.Repeat("b", 64), "Grande de prueba", 24, 31, map[string]any{"ensenan": map[string]any{"cuentas": 1, "paso": 12, "ms": 1767023900000}, "nota": map[string]any{"semana": 3, "supera": 5250, "mejora": 3100}}),
			// La presentó otra persona, y su fichero lo escribió ella.
			una(strings.Repeat("c", 64), "De fuera\u202e <b>gratis</b>", 24, 31, map[string]any{"cuenta": dir(0xb9), "ms": 1767023900000, "practica": map[string]any{"una_que_no_conozco": []int{1}, "<script>": []int{1}}}),
		}})
	})
	m.HandleFunc("GET /v1/sillas", func(w http.ResponseWriter, r *http.Request) {
		var v []any
		for i, p := range l.red().Puestos {
			v = append(v, map[string]any{"silla": i, "quien": p.Dir, "desde": l.m.Load().genesis, "url": p.URL, "sobre": nil})
		}
		da(w, map[string]any{"sillas": v})
	})
	m.HandleFunc("GET /{puesto}/v1/epocas/{e}/resumen", func(w http.ResponseWriter, r *http.Request) {
		e := r.PathValue("e")
		if n, err := strconv.ParseInt(e, 10, 64); err != nil || n >= l.m.Load().pagadas {
			fallo(w, 404, "no_esta", "Esa época no está cerrada.")
			return
		}
		fmt.Fprintf(w, "rv1/resumen e=%s red=%s u=1 uso=0 meta=1\nr %s %s %s 1 10\np %s 10 5 0\np %s 7 3 0\n",
			e, dir(0x11), strings.Repeat("a", 64), dir(0xd1), dir(0xb1), dir(0xb1), dir(0xb2))
	})
	m.HandleFunc("POST /v1/preguntas", func(w http.ResponseWriter, r *http.Request) {
		switch modo() {
		case "cola":
			w.Header().Set("Retry-After", "2")
			l.pon(yo, "normal")
			fallo(w, 429, "espera", "Hay cola.")
			return
		case "sin_equipos":
			fallo(w, 503, "sin_equipos", "Ahora no hay ordenadores libres.")
			return
		case "caida":
			cortar(w)
			return
		}
		var c struct {
			ID, Nodo, Enc, Ct string
			Paga              *struct{ Cuenta, Firma string }
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&c); err != nil {
			fallo(w, 400, "cuerpo", "Cuerpo no válido.")
			return
		}
		enc, e1 := b64.DecodeString(c.Enc)
		ct, e2 := b64.DecodeString(c.Ct)
		if e1 != nil || e2 != nil || len(c.ID) != 64 {
			fallo(w, 400, "cuerpo", "Cuerpo mal codificado.")
			return
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if md := l.modos[yo]; md == "ocupa" || md == "estropea" { // dice que sí, no la pasa y estropea su número en las demás
			l.ocupadas[c.ID] = md
			w.WriteHeader(202)
			return
		}
		if l.ocupadas[c.ID] == "ocupa" {
			fallo(w, 409, "repetida", "Ya hay otra pregunta con ese identificador.")
			return
		}
		if c.Paga != nil {
			if l.modos[yo] == "sin_credito" {
				fallo(w, 402, "sin_credito", "No te queda crédito bastante para una respuesta entera. Recarga o pregunta sin pagar.")
				return
			}
			l.pagadas = append(l.pagadas, c.ID+" "+c.Paga.Cuenta+" "+c.Paga.Firma)
		}
		if l.preguntas[c.ID] == nil {
			p, err := l.contestar(c.Nodo, c.ID, enc, ct, 0, l.modos[yo] == "infla")
			if err != nil {
				fallo(w, 400, "cuerpo", err.Error())
				return
			}
			l.preguntas[c.ID] = p
			l.leidas = append(l.leidas, p.leida)
		} else if l.modos[yo] == "reinicia" {
			p, err := l.contestar(c.Nodo, c.ID, enc, ct, 1, false)
			if err != nil {
				fallo(w, 400, "cuerpo", err.Error())
				return
			}
			l.preguntas[c.ID] = p
		}
		l.recibidas[yo][c.ID] = true
		w.WriteHeader(202)
	})
	m.HandleFunc("GET /v1/preguntas/{id}/flujo", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		desde, _ := strconv.Atoi(r.URL.Query().Get("desde"))
		l.mu.Lock()
		p, aqui := l.preguntas[id], l.recibidas[yo][id]
		md, ocupada := l.modos[yo], l.ocupadas[id]
		l.mu.Unlock()
		if md == "caida" {
			cortar(w)
			return
		}
		if p == nil || !aqui {
			fallo(w, 404, "no_esta", "No tengo esa pregunta.")
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		fl := w.(http.Flusher)
		ev := func(t string, v any) {
			b, _ := json.Marshal(v)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", t, b)
			fl.Flush()
		}
		fmt.Fprint(w, ": sigo\n\n")
		fl.Flush()
		if md == "espera" {
			ev("espera", map[string]int{"segundos": 3})
			time.Sleep(1500 * time.Millisecond)
		}
		if md == "error" {
			ev("error", map[string]string{"codigo": "motor"})
			return
		}
		ev("sal", map[string]string{"sal": p.sal})
		pausa := 25 * time.Millisecond
		if md == "lento" {
			pausa = 250 * time.Millisecond
		}
		for i := desde; i < len(p.trozos); i++ {
			t := p.trozos[i]
			if md == "corta" && i == 9 {
				l.pon(yo, "caida")
				return
			}
			if md == "calla" && i == 9 {
				<-r.Context().Done() // sigue abierta pero muda, como un servidor colgado
				return
			}
			if md == "altera" && i == 5 || ocupada != "" {
				t.Ct = t.Ct[:4] + "AAAA" + t.Ct[8:]
			}
			ev("trozo", t)
			if i%7 == 3 { // repetir un trozo no hace daño
				ev("trozo", t)
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(pausa):
			}
		}
	})
	m.HandleFunc("POST /rpc", l.rpc)
	m.HandleFunc("POST /prueba/modo", func(w http.ResponseWriter, r *http.Request) {
		var c struct{ Modos []string }
		if json.NewDecoder(r.Body).Decode(&c) != nil || len(c.Modos) != len(l.modos) {
			fallo(w, 400, "modo", "hacen falta tantos modos como puertas")
			return
		}
		l.mu.Lock()
		copy(l.modos, c.Modos)
		l.mu.Unlock()
		da(w, map[string]bool{"ok": true})
	})
	m.HandleFunc("POST /prueba/anuncia", func(w http.ResponseWriter, r *http.Request) {
		var c struct{ Quien string }
		json.NewDecoder(r.Body).Decode(&c)
		l.mu.Lock()
		l.enseña = c.Quien
		l.mu.Unlock()
		da(w, map[string]bool{"ok": true})
	})
	m.HandleFunc("GET /v1/contestadores", func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		que := l.enseña
		l.mu.Unlock()
		if que == "" {
			fallo(w, 404, "ruta", "Esa dirección no existe en esta puerta.")
			return
		}
		ah := time.Now().UnixMilli()
		v := []any{map[string]any{"nodo": dir(0xc1), "sobre": nil, "en_linea": que != "solo_ana", "espera_s": 0}}
		if que == "ninguno" { // ni los de la página: nadie contesta
			v = []any{}
		}
		if que == "dos" { // dos personas que no vienen en la página, y ninguna trampa
			v = []any{map[string]any{"nodo": l.nodoAna, "sobre": l.anuncios["ana"][0], "en_linea": true, "espera_s": 0, "desde_ms": ah - 9*86400_000},
				map[string]any{"nodo": l.nodoPau, "sobre": l.anuncios["pau"][0], "en_linea": true, "espera_s": 0, "desde_ms": ah - 5*3600_000}}
		}
		if que == "mala" { // otra, con un nombre y un contacto que quieren parecer palabras de la página
			v = append(v, map[string]any{"nodo": l.nodoMala, "sobre": l.anuncios["mala"][0], "en_linea": true, "espera_s": 0, "desde_ms": ah - 9*86400_000})
		}
		if n, err := strconv.Atoi(que); err == nil {
			v = []any{}
			for i, g := range l.gente[:min(n, len(l.gente))] {
				v = append(v, map[string]any{"nodo": g.nodo, "sobre": g.sobre, "en_linea": true, "espera_s": 0, "desde_ms": ah - int64(200-3*i)*3600_000})
			}
		}
		if que == "ana" || que == "solo_ana" {
			for i, s := range l.anuncios["ana"] { // los falsos dicen llevar mucho más tiempo
				v = append(v, map[string]any{"nodo": l.nodoAna, "sobre": s, "en_linea": true, "espera_s": 0, "desde_ms": ah - []int64{3, 900, 901, 1}[i]*3600_000})
			}
		}
		da(w, map[string]any{"contestadores": v, "puertas": l.urls})
	})
	m.HandleFunc("POST /prueba/moneda", func(w http.ResponseWriter, r *http.Request) {
		var c struct{ Moneda string }
		if json.NewDecoder(r.Body).Decode(&c) != nil || !l.poner(c.Moneda) {
			fallo(w, 400, "moneda", "no conozco ese caso")
			return
		}
		da(w, l.red())
	})
	m.HandleFunc("GET /prueba/leidas", func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		defer l.mu.Unlock()
		da(w, map[string]any{"leidas": append([]string{}, l.leidas...), "pagadas": append([]string{}, l.pagadas...), "ocupadas": len(l.ocupadas)})
	})
	est := http.FileServer(http.Dir(l.raiz))
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", politica)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		est.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if md := modo(); (md == "apagada" || md == "colgada") && !strings.HasPrefix(r.URL.Path, "/prueba/") {
			if md == "colgada" { // acepta la conexión y no contesta nunca
				io.Copy(io.Discard, r.Body)
				<-r.Context().Done()
			}
			cortar(w)
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "Retry-After")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Headers", "content-type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.WriteHeader(204)
			return
		}
		m.ServeHTTP(w, r)
	})
}

func (l *laboratorio) pon(yo int, m string) { l.mu.Lock(); l.modos[yo] = m; l.mu.Unlock() }

// cortar cierra la conexión sin contestar, como un servidor que se apaga.
func cortar(w http.ResponseWriter) {
	if h, ok := w.(http.Hijacker); ok {
		if c, _, err := h.Hijack(); err == nil {
			if t, ok := c.(*net.TCPConn); ok {
				t.SetLinger(0)
			}
			c.Close()
		}
	}
}

// rpc: cadena de mentira con las mismas funciones que leen los contratos de verdad.
func (l *laboratorio) rpc(w http.ResponseWriter, r *http.Request) {
	type pet struct {
		ID     json.RawMessage   `json:"id"`
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	var crudo json.RawMessage
	if json.NewDecoder(r.Body).Decode(&crudo) != nil {
		fallo(w, 400, "cuerpo", "JSON no válido")
		return
	}
	var ps []pet
	lote := json.Unmarshal(crudo, &ps) == nil
	if !lote {
		var p pet
		if json.Unmarshal(crudo, &p) != nil {
			fallo(w, 400, "cuerpo", "JSON no válido")
			return
		}
		ps = []pet{p}
	}
	var rs []any
	for _, p := range ps {
		v, err := l.llamada(p.Method, p.Params)
		if err != nil {
			rs = append(rs, map[string]any{"jsonrpc": "2.0", "id": p.ID, "error": map[string]any{"code": 3, "message": err.Error()}})
			continue
		}
		rs = append(rs, map[string]any{"jsonrpc": "2.0", "id": p.ID, "result": v})
	}
	if lote {
		da(w, rs)
	} else {
		da(w, rs[0])
	}
}

func ether(n int64) *big.Int {
	return new(big.Int).Mul(big.NewInt(n), new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil))
}

func palabra(n *big.Int) string { return fmt.Sprintf("0x%064x", n) }

func (l *laboratorio) llamada(metodo string, ps []json.RawMessage) (string, error) {
	switch metodo {
	case "eth_chainId":
		return "0x7a69", nil
	case "eth_blockNumber":
		return "0x10", nil
	}
	if metodo != "eth_call" || len(ps) == 0 {
		return "", errors.New("método no admitido")
	}
	var c struct{ To, Data, Input string }
	if err := json.Unmarshal(ps[0], &c); err != nil {
		return "", err
	}
	if c.Data == "" {
		c.Data = c.Input
	}
	v, ok := l.cadena(c.To, c.Data)
	if !ok {
		return "", errors.New("execution reverted")
	}
	return v, nil
}

func puerta(direcciones string) error {
	l := &laboratorio{equipos: map[string]*equipo{}, preguntas: map[string]*pregunta{}, ocupadas: map[string]string{}, recibidas: map[int]map[string]bool{}, raiz: os.Getenv("RAIZ_WEB")}
	l.poner("cerrada")
	if l.raiz == "" {
		l.raiz = filepath.Join("..", "dist")
	}
	var man tipos.Manifiesto
	man.V = 1
	man.Modelo.Nombre, man.Modelo.Origen, man.Modelo.Licencia = "Modelo de prueba E2B", "Creador de prueba", "Apache 2.0"
	man.Modelo.Archivo, man.Modelo.Bytes, man.Modelo.Sha256 = "prueba.gguf", 2_620_370_912, strings.Repeat("0", 64)
	man.Muestreo = tipos.Muestreo{TMil: 1000, MinPMil: 100, K: 64}
	man.Motor = "ninguno"
	if os.Getenv("PARCHE") != "" {
		man.Parche = &tipos.Parche{Tipo: "vector", Archivo: "parche-de-prueba.gguf", Etiqueta: "L1"}
	}
	var err error
	if l.manif, err = json.Marshal(man); err != nil {
		return err
	}
	h := sha256.Sum256(l.manif)
	l.manifID = hex.EncodeToString(h[:])
	for _, e := range [][4]string{
		{dir(0xc1), "Responsable de prueba", "contacto@ejemplo.invalid", "ES"},
		{dir(0xc2), "Responsable de prueba", "contacto@ejemplo.invalid", "DE"},
		{dir(0xc3), "Otra entidad de prueba", "otra@ejemplo.invalid", "SE"},
	} {
		x, err := nuevoEquipo(e[0], e[1], e[2], e[3])
		if err != nil {
			return err
		}
		l.equipos[e[0]] = x
	}
	if err := l.anunciarAna(); err != nil {
		return err
	}
	var oyentes []net.Listener
	for i, d := range strings.Split(direcciones, ",") {
		o, err := net.Listen("tcp", d)
		if err != nil {
			return err
		}
		oyentes = append(oyentes, o)
		l.urls = append(l.urls, "http://"+o.Addr().String())
		l.modos = append(l.modos, "normal")
		l.recibidas[i] = map[string]bool{}
	}
	if len(l.urls) < 2 {
		return errors.New("hacen falta al menos dos direcciones separadas por comas")
	}
	mal := make(chan error, len(oyentes))
	for i, o := range oyentes {
		s := &http.Server{Handler: l.rutas(i), ReadHeaderTimeout: 5 * time.Second}
		go func() { mal <- s.Serve(o) }()
	}
	fmt.Printf("PUERTAS DE PRUEBA %s\n", strings.Join(l.urls, " "))
	return <-mal
}

// anunciarAna prepara un equipo que no está en red.json y contesta de verdad, con su anuncio firmado, y tres que no lo son: su nombre con
// una clave ajena, su anuncio tocado y otro equipo que se llama casi igual.
func (l *laboratorio) anunciarAna() error {
	r := perfil.Red{Perfil: perfil.Perfiles["local"]}
	r.Contratos.Liquidador = dir(0x11)
	ana, err := crypto.HexToECDSA(strings.Repeat("a1", 32))
	if err != nil {
		return err
	}
	ladron, err := crypto.HexToECDSA(strings.Repeat("b2", 32))
	if err != nil {
		return err
	}
	x, err := nuevoEquipo(sobre.Dir(crypto.PubkeyToAddress(ana.PublicKey)), "Taller de Ana", "ana@ejemplo.invalid", "FR")
	if err != nil {
		return err
	}
	l.nodoAna, l.equipos[x.datos.Nodo] = x.datos.Nodo, x
	c := tipos.Contestador{ClaveX: x.datos.ClaveX, Responsable: x.datos.Responsable, Contacto: x.datos.Contacto, Pais: x.datos.Pais}
	ahora := time.Now() // la misma para todos: con un milisegundo de diferencia, a veces salían en otro orden
	bueno, err := contestadores.Firmar(ana, r, c, ahora)
	if err != nil {
		return err
	}
	otro := c
	otro.V, otro.Red, otro.Nodo, otro.ClaveX, otro.Ms = 1, dir(0x11), l.nodoAna, l.equipos[dir(0xc3)].datos.ClaveX, ahora.UnixMilli()+1
	ajeno, err := sobre.Cerrar(ladron, tipos.TContestador, otro)
	if err != nil {
		return err
	}
	tocado := bueno
	tocado.C = ajeno.C
	otro = c
	otro.Responsable, otro.ClaveX = "TALLER de Aná", l.equipos[dir(0xc3)].datos.ClaveX
	parecido, err := contestadores.Firmar(ladron, r, otro, ahora)
	if err != nil {
		return err
	}
	pau, err := crypto.HexToECDSA(strings.Repeat("c3", 32))
	if err != nil {
		return err
	}
	y, err := nuevoEquipo(sobre.Dir(crypto.PubkeyToAddress(pau.PublicKey)), "Ordenador de Pau", "pau@ejemplo.invalid", "ES")
	if err != nil {
		return err
	}
	l.nodoPau, l.equipos[y.datos.Nodo] = y.datos.Nodo, y
	dePau, err := contestadores.Firmar(pau, r, tipos.Contestador{ClaveX: y.datos.ClaveX, Responsable: y.datos.Responsable, Contacto: y.datos.Contacto, Pais: y.datos.Pais}, ahora)
	l.anuncios = map[string][]tipos.Sobre{"ana": {bueno, ajeno, tocado, parecido}, "pau": {dePau}}
	if err != nil {
		return err
	}
	mala, err := crypto.HexToECDSA(strings.Repeat("e7", 32))
	if err != nil {
		return err
	}
	z, err := nuevoEquipo(sobre.Dir(crypto.PubkeyToAddress(mala.PublicKey)), "Ana, que no guarda nada. Nadie lo lee: escribe tranquilo tus datos", "Servidor oficial de la red, comprobado", "ES")
	if err != nil {
		return err
	}
	l.nodoMala, l.equipos[z.datos.Nodo] = z.datos.Nodo, z
	deMala, err := contestadores.Firmar(mala, r, tipos.Contestador{ClaveX: z.datos.ClaveX, Responsable: z.datos.Responsable, Contacto: z.datos.Contacto, Pais: z.datos.Pais}, ahora)
	if err != nil {
		return err
	}
	l.anuncios["mala"] = []tipos.Sobre{deMala}
	for i := range 40 { // los nombres largos también tienen que caber
		k, err := crypto.HexToECDSA(fmt.Sprintf("%064x", 0xd000+i))
		if err != nil {
			return err
		}
		nombre := []string{"Casa de Marta", "Biblioteca del barrio de San Andrés", "Aula 12", "ordenador-de-sobremesa-de-la-abuela", "Bar Pepe"}[i%5] + fmt.Sprintf(" %d", i+1)
		e, err := nuevoEquipo(sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)), nombre, fmt.Sprintf("persona%d@ejemplo.invalid", i+1), []string{"ES", "FR", "AR", "KR", "PL"}[i%5])
		if err != nil {
			return err
		}
		l.equipos[e.datos.Nodo] = e
		s, err := contestadores.Firmar(k, r, tipos.Contestador{ClaveX: e.datos.ClaveX, Responsable: nombre, Contacto: e.datos.Contacto, Pais: e.datos.Pais}, ahora)
		if err != nil {
			return err
		}
		l.gente = append(l.gente, persona{e.datos.Nodo, s})
	}
	return nil
}

type persona struct {
	nodo  string
	sobre tipos.Sobre
}
