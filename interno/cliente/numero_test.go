//go:build pruebas

package cliente

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/contestadores"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Una puerta de fuera recibe la pregunta, no la pasa y ocupa su número en las demás para que nadie la conteste. Lo hace de cuatro maneras, y se
// contesta igual: con un trozo inventado de un equipo suyo, con otra pregunta a ese equipo, con basura para el equipo bueno y con otra pregunta de
// verdad para el equipo bueno.
func TestNadieSeQuedaConUnaPregunta(t *testing.T) {
	c := montar(t, 4, time.Millisecond)
	c.listo()
	ctx, fin := context.WithCancel(context.Background())
	defer fin()
	h := enlace.NuevoHTTP(true)
	k := falsos.Clave()
	kx, _ := cifrado.NuevaClave()
	s, err := contestadores.Firmar(k, c.red.Red, tipos.Contestador{ClaveX: sobre.B64.EncodeToString(kx.PublicKey().Bytes()), Responsable: "Un amigo", Contacto: "amigo@example.org", Pais: "FR"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	manda := func(o, ruta string, cuerpo any) error {
		_, err := enlace.Pedir(ctx, h, "POST", o+ruta, cuerpo, nil, 1<<20)
		return err
	}
	for _, x := range c.ss {
		if err := manda(x.URL, "/v1/contestadores", enlace.ConSobre{Sobre: s}); err != nil {
			t.Fatal(err)
		}
		go func() { // el amigo espera preguntas, para que le admitan las suyas
			for ctx.Err() == nil {
				z, _ := sobre.Cerrar(k, tipos.TSondeo, enlace.CuerpoSondeo{V: 1, Red: c.red.Red.Contratos.Liquidador, Puerta: enlace.NombreDe(x.URL), Ms: time.Now().UnixMilli(), Libres: 1})
				manda(x.URL, "/v1/sondeo", enlace.ConSobre{Sobre: z})
			}
		}()
	}
	ocupa := map[string]func(o string, q enlace.Pregunta){
		"solo se calla": func(string, enlace.Pregunta) {},
		"un trozo de un equipo suyo": func(o string, q enlace.Pregunta) {
			x, _ := sobre.Cerrar(k, enlace.TTrozos, enlace.CuerpoTrozos{V: 1, Red: c.red.Red.Contratos.Liquidador, ID: q.ID, Sal: strings.Repeat("ab", 16), Trozos: []enlace.TrozoCifrado{{Ct: strings.Repeat("A", 128)}}})
			manda(o, "/v1/preguntas/"+q.ID+"/trozos", enlace.ConSobre{Sobre: x})
		},
		"una pregunta a un equipo suyo": func(o string, q enlace.Pregunta) { q.Nodo = falsos.Dir(k); manda(o, "/v1/preguntas", q) },
		"basura para el equipo bueno": func(o string, q enlace.Pregunta) {
			q.Ct = sobre.B64.EncodeToString(make([]byte, 528))
			manda(o, "/v1/preguntas", q)
		},
		"otra pregunta para el equipo bueno": func(o string, q enlace.Pregunta) {
			j, _ := json.Marshal(enlace.Conversacion{Mensajes: []enlace.MensajeClaro{{Rol: "usuario", Texto: "otra cosa"}}, MaxFichas: 20})
			enc, ct, _, err := cifrado.Cerrar(c.red.X.PublicKey().Bytes(), q.ID, enlace.Rellenar(j, enlace.RellenoPregunta))
			if err != nil {
				t.Error(err)
			}
			q.Enc, q.Ct = sobre.B64.EncodeToString(enc), sobre.B64.EncodeToString(ct)
			manda(o, "/v1/preguntas", q)
		},
	}
	var como atomic.Value
	var primeras atomic.Int64
	buena := c.ss[3].Config.Handler
	c.ss[3].Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/preguntas":
			b, _ := io.ReadAll(r.Body)
			if r.Header.Get("Content-Encoding") == "gzip" {
				b, _ = enlace.Descomprimir(bytes.NewReader(b), 1<<20)
			}
			var q enlace.Pregunta
			json.Unmarshal(b, &q)
			primeras.Add(1)
			for _, o := range c.ss[:3] {
				ocupa[como.Load().(string)](o.URL, q)
			}
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"id":"` + q.ID + `"}`))
		case strings.HasSuffix(r.URL.Path, "/flujo"):
			w.WriteHeader(http.StatusBadGateway)
		default:
			buena.ServeHTTP(w, r)
		}
	})
	for nombre := range ocupa {
		como.Store(nombre)
		primeras.Store(0)
		ini := time.Now()
		for n := 0; primeras.Load() < 4; n++ { // hasta que cuatro hayan pasado antes por ella
			if n == 60 {
				t.Fatal("ninguna pasa por la de fuera")
			}
			s, r, err := c.preguntar(c.cliente(), Opciones{MaxFichas: 20})
			var f *Fallo
			if errors.As(err, &f); err != nil || s != c.esperado(r.ID, 20) || r.Equipos != 1 {
				t.Fatalf("%s: %q %+v %v", nombre, s, r, err)
			}
		}
		t.Logf("%s: todas contestadas (%.1f s)", nombre, time.Since(ini).Seconds())
	}
	// El mismo programa, después de la primera que le estropea, ya no empieza por ella.
	como.Store("basura para el equipo bueno")
	primeras.Store(0)
	x := c.cliente()
	for range 20 {
		if _, _, err := c.preguntar(x, Opciones{MaxFichas: 20}); err != nil {
			t.Fatal(err)
		}
	}
	if n := primeras.Load(); n != 1 {
		t.Fatalf("de 20 preguntas, %d han pasado antes por la que las estropea", n)
	}
}
