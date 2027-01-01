//go:build pruebas

package contestadores

import (
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Quien contesta no elige por dónde se le pregunta: ni nombrando puertas que nadie más conoce, ni diciendo que espera en todas menos en la suya. Las que dice que lleva él no se usan mientras haya otras.
func TestQuienContestaNoEligeLaEntrada(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20).Red
	red.Contestadores, red.Puertas = nil, []string{"http://127.0.0.1:1", "http://127.0.0.1:2", "http://127.0.0.1:3", "http://127.0.0.1:4"}
	k := falsos.Clave()
	kx, _ := cifrado.NuevaClave()
	oye := func(puertas, suyas []string) *Guia {
		s, err := Firmar(k, red, tipos.Contestador{ClaveX: sobre.B64.EncodeToString(kx.PublicKey().Bytes()), Responsable: "Ana", Contacto: "ana@example.org", Pais: "ES", Puertas: puertas, Suyas: suyas}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		g := NuevaGuia(ConfigGuia{Red: red})
		g.apuntar("http://127.0.0.1:1", Respuesta{Contestadores: []Vista{{Nodo: falsos.Dir(k), Sobre: &s, EnLinea: true}}}, "127.0.0.1:1", nil)
		return g
	}
	// La 4 es suya y no lo dice; las 91 y 92 solo las nombra él.
	g := oye([]string{"http://127.0.0.1:1", "http://127.0.0.1:2", "http://127.0.0.1:3", "http://127.0.0.1:91", "http://127.0.0.1:92"}, nil)
	primeras := map[string]int{}
	for range 400 {
		a, s := g.ParaEntrar(falsos.Dir(k))
		if slices.Sort(s); len(a) != 4 || !slices.Equal(s, []string{"http://127.0.0.1:91", "http://127.0.0.1:92"}) { // por ellas, solo si no queda otra y con permiso
			t.Fatalf("ajenas %v, suyas %v", a, s)
		}
		primeras[a[0]]++
	}
	for u, n := range primeras {
		if strings.HasSuffix(u, "91") || strings.HasSuffix(u, "92") || n < 60 || n > 140 { // una de cada cuatro son 100; el margen, más de cuatro desviaciones
			t.Errorf("%s sale la primera %d veces de 400", u, n)
		}
	}
	// Si dice que lleva dos, quedan aparte. Y por la que ha llegado una respuesta se sigue entrando.
	g = oye(red.Puertas, red.Puertas[:2])
	g.Sirvieron([]string{"http://127.0.0.1:3"})
	for range 50 {
		a, s := g.ParaEntrar(falsos.Dir(k))
		if slices.Sort(s); !slices.Equal(a, []string{"http://127.0.0.1:3", "http://127.0.0.1:4"}) || !slices.Equal(s, red.Puertas[:2]) {
			t.Fatalf("ajenas %v, suyas %v", a, s)
		}
	}
}
