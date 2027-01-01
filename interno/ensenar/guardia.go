package ensenar

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// Entre una carrera y la siguiente, la mesa de una aspirante tarda minutos en abrir la nueva, y puede que no lo consiga. Mientras tanto sigue dando las que llevó: de ahí bajan otros sus registros y lo que se
// aprendió, y puede que no lo tenga nadie más. Sin eso, a esa IA no se la examina. Da lo mismo que daría después la mesa nueva (enjambre/relevo.py, `_de_otra`), y solo lee.

var reDeGuardia = regexp.MustCompile(`^(copias/paso-\d{5,9}/anadido/adapter_model\.safetensors|respuestas/\d{6,9}-0x[0-9a-f]{40}-\d{1,20}\.json)$`)

const (
	apuntesPorVez = 200
	bytesPorVez   = 24 << 20
	deGuardia     = 32 // peticiones; las demás, que esperen
)

// guardia da las carreras guardadas en esos datos hasta que se llama a lo que devuelve, que deja el puerto libre. Si no puede escuchar, no pasa nada: es lo que había antes.
func (c ConfigMesa) guardia() func() {
	if c.Puerto == 0 || len(Carreras(c.Datos)) == 0 {
		return func() {}
	}
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", c.Puerto))
	if err != nil {
		c.Registro.Printf("mientras abro la carrera nueva no puedo enseñar la de antes: %v", err)
		return func() {}
	}
	sitio := make(chan struct{}, deGuardia)
	s := &http.Server{ReadHeaderTimeout: 10 * time.Second, WriteTimeout: 10 * time.Minute, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case sitio <- struct{}{}:
			defer func() { <-sitio }()
			daLaDeAntes(w, r, Carreras(c.Datos))
		default:
			w.Header().Set("Retry-After", "5")
			http.Error(w, `{"error":"ahora no: hay muchos a la vez"}`, http.StatusTooManyRequests)
		}
	})}
	go func() { _ = s.Serve(l) }()
	return func() { _ = s.Close() }
}

// daLaDeAntes contesta por la carrera que se nombra con «c» o, si no se dice, por la última.
func daLaDeAntes(w http.ResponseWriter, r *http.Request, carpetas []string) {
	no := func(estado int, porque string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(estado)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": porque})
	}
	q, d := r.URL.Query(), ""
	for _, x := range carpetas {
		if m, err := leerCarpeta(x); err == nil && (q.Get("c") == "" || q.Get("c") == m.Carrera) {
			d = x
			break
		}
	}
	if d == "" || r.Method != http.MethodGet {
		no(http.StatusNotFound, "esa carrera no la tengo")
		return
	}
	switch ruta := r.URL.Path; {
	case ruta == "/config":
		http.ServeFile(w, r, filepath.Join(d, "mesa.json"))
	case ruta == "/manifiesto.json" || ruta == "/banco.jsonl":
		http.ServeFile(w, r, filepath.Join(d, ruta[1:]))
	case ruta == "/fichero" && reDeGuardia.MatchString(q.Get("ruta")):
		http.ServeFile(w, r, filepath.Join(d, filepath.FromSlash(q.Get("ruta"))))
	case ruta == "/apuntes" && !q.Has("solo"):
		l, err := apuntesDe(filepath.Join(d, "apuntes.jsonl"), max(0, entero(q.Get("desde"))))
		if err != nil {
			no(http.StatusNotFound, "no los tengo")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"apuntes": l})
	default:
		no(http.StatusServiceUnavailable, "esta carrera ya ha acabado, y estoy abriendo la siguiente")
	}
}

func entero(s string) int { n, _ := strconv.Atoi(s); return n }

func apuntesDe(ruta string, desde int) ([]json.RawMessage, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, l, van := bufio.NewReaderSize(f, 1<<20), []json.RawMessage{}, 0
	for i := 0; len(l) < apuntesPorVez; i++ {
		b, err := r.ReadBytes('\n')
		if err != nil { // la última puede estar a medio escribir
			break
		}
		if i < desde {
			continue
		}
		if van += len(b); len(l) > 0 && van > bytesPorVez || !json.Valid(b) {
			break
		}
		l = append(l, b[:len(b)-1])
	}
	return l, nil
}

// errNoAcaba: los ejercicios que tocaban no se acaban de fabricar.
var errNoAcaba = errors.New("los ejercicios no se acaban de fabricar")

// abrir abre una carrera nueva en esa carpeta. Si los ejercicios que le tocan no se acaban de fabricar, prueba con los de la ronda siguiente: son otros.
func (c ConfigMesa) abrir(ctx context.Context, python, codigo, carpeta string) error {
	defer c.guardia()()
	err := c.abrirUna(ctx, python, codigo, carpeta)
	for range 2 {
		if !errors.Is(err, errNoAcaba) || ctx.Err() != nil {
			break
		}
		c.Registro.Printf("al abrir una carrera: %v", err)
		c.Dice(err.Error())
		if !dormir(ctx, esperaOtraRonda) {
			break
		}
		err = c.abrirUna(ctx, python, codigo, carpeta)
	}
	return err
}

// esperaOtraRonda: el azar público sale cada tres segundos. Variable para poder probarlo.
var esperaOtraRonda = 5 * time.Second
