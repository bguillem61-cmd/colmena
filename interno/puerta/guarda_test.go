//go:build pruebas

package puerta

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/tipos"
)

// Los puestos de estas pruebas no tienen las rutas de guardar las cuentas, como un programa anterior. Preguntárselas muchas
// veces no los da por caídos: los trabajos siguen entrando.
func TestPuestosSinRutasNuevas(t *testing.T) {
	x := montar(t, falsos.NuevaRed(1, 2, 1, 20), nil)
	for range 5 {
		if err := x.pedir("GET", "/v1/colas", nil, nil); codigo(err) != "puestos" {
			t.Fatal(err)
		}
		if err := x.pedir("GET", "/v1/arbitrajes/0/"+falsos.Dir(falsos.Clave()), nil, nil); codigo(err) != "puestos" {
			t.Fatal(err)
		}
		if err := x.pedir("GET", "/v1/epocas/0/cola", nil, nil); codigo(err) != "sin_cuentas" {
			t.Fatal(err)
		}
	}
	var r enlace.RespuestaObjeto
	if err := x.pedir("POST", "/v1/objetos", enlace.ConSobre{Sobre: x.alta(1, x.p.turno()+3)}, &r); err != nil || len(r.Acuses) < tipos.Quorum {
		t.Fatalf("%v: %d acuses", err, len(r.Acuses))
	}
}

// Una puerta no molesta a los puestos con lo que no parecen unas cuentas, ni con las que ya tienen seis.
func TestCuentasQueNoHacenFalta(t *testing.T) {
	red := falsos.NuevaRed(1, 2, 1, 20)
	var tienen, llegan atomic.Int32
	x := montar(t, red, func(c *Config) {
		for i := range tipos.NumPuestos {
			c.Puestos[i] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/v1/colas" && int32(i) < tienen.Load():
					w.Write([]byte(`{"epocas":[0]}`))
				case r.URL.Path == "/v1/colas":
					w.Write([]byte(`{"epocas":[]}`))
				case r.Method == http.MethodPost && r.URL.Path == "/v1/epocas/0/cola":
					llegan.Add(1)
					w.Write([]byte(`{"nuevo":true}`))
				default: // lo que pide la puerta por su cuenta
					w.Write([]byte(`{}`))
				}
			})
		}
	})
	fondo := "0x" + strings.Repeat("ab", 20)
	cuentas := "rv1/resumen e=0 red=" + strings.ToLower(red.Red.Contratos.Liquidador) + " u=1 uso=0 meta=1 ref=-\np " + fondo + " 0 17 0\n"
	dar := func(e, t string) (n int, err error) {
		var r struct {
			N int `json:"guardado_en"`
		}
		llegan.Store(0)
		err = x.pedir("POST", "/v1/epocas/"+e+"/cola", enlace.ConCola{Cola: t}, &r)
		x.p.colas.hasta = x.p.ahora()
		return r.N, err
	}
	for que, c := range map[string][2]string{"basura": {"0", "hola\n"}, "de otra época": {"1", cuentas}, "de otra red": {"0", strings.Replace(cuentas, "red=0x", "red=0xff", 1)[:len(cuentas)]}} {
		if _, err := dar(c[0], c[1]); codigo(err) != "cuentas" || llegan.Load() != 0 {
			t.Errorf("%s: %v, y llega a %d puestos", que, err, llegan.Load())
		}
	}
	if n, err := dar("0", cuentas); err != nil || n != 9 || llegan.Load() != 9 {
		t.Fatalf("no la tiene nadie: %d %v, llega a %d", n, err, llegan.Load())
	}
	tienen.Store(5)
	if n, err := dar("0", cuentas); err != nil || n != 9 || llegan.Load() != 9 {
		t.Fatalf("la tienen cinco: %d %v, llega a %d", n, err, llegan.Load())
	}
	tienen.Store(6)
	if n, err := dar("0", cuentas); err != nil || n != 6 || llegan.Load() != 0 {
		t.Fatalf("la tienen seis: %d %v, llega a %d", n, err, llegan.Load())
	}
}

// Lo que dicen los árbitros de un ordenador puede ocupar varios megas y lo pide cualquiera. Se preparan pocas a la vez: a las demás se
// les dice que vuelvan, y al terminar una entra otra.
func TestPocasRespuestasGrandesALaVez(t *testing.T) {
	var dentro, tope atomic.Int32
	seguir := make(chan struct{})
	x := montar(t, falsos.NuevaRed(1, 2, 1, 20), func(c *Config) {
		for i := range tipos.NumPuestos {
			c.Puestos[i] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/v1/arbitrajes/") {
					if n := dentro.Add(1); n > tope.Load() {
						tope.Store(n)
					}
					<-seguir
					dentro.Add(-1)
					w.Write([]byte(`{"piezas":[]}`))
					return
				}
				w.Write([]byte(`{}`))
			})
		}
	})
	ruta := "/v1/arbitrajes/0/" + falsos.Dir(falsos.Clave())
	var bien, llenas atomic.Int32
	var g sync.WaitGroup
	for range 12 {
		g.Go(func() {
			var r enlace.Piezas
			switch err := x.pedir("GET", ruta, nil, &r); codigo(err) {
			case "":
				bien.Add(1)
			case "llena":
				if llenas.Add(1) == 10 { // las otras dos están dentro, esperando a los puestos
					close(seguir)
				}
			default:
				t.Error(err)
			}
		})
	}
	g.Wait()
	if bien.Load() != 2 || llenas.Load() != 10 || tope.Load() > 2 {
		t.Fatalf("bien %d, llenas %d, a la vez %d", bien.Load(), llenas.Load(), tope.Load())
	}
	if err := x.pedir("GET", ruta, nil, &enlace.Piezas{}); err != nil {
		t.Fatal("al terminar tiene que volver a haber sitio:", err)
	}
}
