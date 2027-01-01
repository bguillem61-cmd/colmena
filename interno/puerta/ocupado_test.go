//go:build pruebas

package puerta

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
)

// Que un puesto no pueda con una petición no quiere decir que esté caído. Cualquiera puede pedir por una puerta algo que los puestos contestan con «ocupado» o «sin_cadena»: si con tres de esas los diera por caídos,
// una petición cada pocos segundos dejaría sin entregar el trabajo de todos los que entran por ella.
func TestLoQuePideUnoNoDejaSinPuestosALosDemas(t *testing.T) {
	for _, codigo := range []string{"ocupado", "sin_azar", "sin_cadena", "fallo"} {
		t.Run(codigo, func(t *testing.T) {
			red := falsos.NuevaRed(1, 200, 2, 20)
			x := montar(t, red, func(c *Config) {
				for i, h := range c.Puestos {
					c.Puestos[i] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if strings.HasPrefix(r.URL.Path, "/v1/arbitrajes/") {
							w.Header().Set("Content-Type", "application/json")
							w.WriteHeader(http.StatusServiceUnavailable)
							fmt.Fprintf(w, `{"error":%q,"detalle":"Ahora no."}`, codigo)
							return
						}
						h.ServeHTTP(w, r)
					})
				}
			})
			for range 4 {
				if err := x.pedir("GET", "/v1/arbitrajes/0/"+falsos.Dir(falsos.Clave()), nil, nil); err == nil {
					t.Fatal("no contestaba ninguno")
				}
			}
			var r enlace.RespuestaObjeto
			if err := x.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: x.alta(1, x.p.turno()+2)}, &r); err != nil || len(r.Acuses) < 6 {
				t.Fatalf("%v, %d acuses, %+v", err, len(r.Acuses), r.Rechazos)
			}
		})
	}
	// El que dice que ya no lleva ese puesto, o que se está apagando, sí está caído para todos.
	red := falsos.NuevaRed(1, 200, 2, 20)
	x := montar(t, red, func(c *Config) {
		c.Puestos[0] = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":"no_aqui","detalle":"Este servidor no lleva ese puesto ahora."}`)
		})
	})
	for range 4 {
		x.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: x.alta(1, x.p.turno()+2)}, nil)
	}
	if x.p.sillas[0].disponible(x.p.ahora()) {
		t.Error("a un puesto que no está se le sigue preguntando")
	}
}
