package motor

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type vectores struct {
	Philox []struct {
		Contador [4]uint32
		Clave    [2]uint32
		Salida   [4]string
	}
	GClave []struct {
		Clave    string
		Contexto [4]int32
		Ficha    int32
		Valor    float64
	} `json:"g_clave"`
	GSemilla []struct {
		Semilla string
		Pos     int
		Ficha   int32
		Valor   float64
	} `json:"g_semilla"`
	Respuestas []struct {
		V       int
		Entrada []int32
		TMil    int `json:"t_mil"`
		MinPMil int `json:"min_p_mil"`
		K       int
		Semilla string
		Marca   bool
		Fichas  []int32
		Fuentes string
	}
	Detector []struct {
		Fichas  []int32
		Cuentan int
		Suma    float64
		Azar    float64
	}
	ColaGamma []struct{ A, X, Q float64 } `json:"cola_gamma"`
	Plantilla []struct {
		Mensajes []Mensaje
		Fichas   []int32
	} `json:"plantilla_gemma"`
}

func leeVectores(t testing.TB) vectores {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "spec", "vectores", "motor.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v vectores
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Los valores salen de otro programa, escrito aparte a partir de la especificación.
func TestVectoresDeOtroPrograma(t *testing.T) {
	v := leeVectores(t)
	if len(v.Philox) == 0 || len(v.GClave) == 0 || len(v.GSemilla) == 0 || len(v.Respuestas) < 5 || len(v.Detector) < 5 || len(v.ColaGamma) == 0 {
		t.Fatal("faltan valores")
	}
	for _, x := range v.Philox {
		s := philox(x.Contador, x.Clave)
		for i := range s {
			if fmt.Sprintf("%08x", s[i]) != x.Salida[i] {
				t.Error("philox", x)
			}
		}
	}
	for _, x := range v.GClave {
		k := claveA
		if x.Clave == "B" {
			k = claveB
		}
		cerca(t, gClave(k, x.Contexto, x.Ficha), x.Valor)
	}
	for _, x := range v.GSemilla {
		s, err := strconv.ParseInt(x.Semilla, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		cerca(t, gSemilla(s, x.Pos, x.Ficha), x.Valor)
	}
	for i, x := range v.Respuestas {
		s, _ := strconv.ParseInt(x.Semilla, 10, 64)
		m := Muestreo{TMil: x.TMil, MinPMil: x.MinPMil, K: x.K, Semilla: s, Marca: x.Marca}
		b := NuevaBase(mentira{x.V}, nil, nil)
		r, err := b.Generar(context.Background(), Peticion{x.Entrada, len(x.Fichas), m}, nil)
		if err != nil || !slices.Equal(r.Fichas, x.Fichas) {
			t.Errorf("respuesta %d distinta: %v %v\n%v\n%v", i, err, r.Fin, r.Fichas, x.Fichas)
		}
		z, fu := nuevoRuido(m, x.Entrada), ""
		for _, f := range x.Fichas {
			_, l := z.fuente()
			fu += string(l)
			z.pon(f)
		}
		if fu != x.Fuentes {
			t.Errorf("respuesta %d: fuentes %s en vez de %s", i, fu, x.Fuentes)
		}
	}
	if s := strings.Trim(strings.ReplaceAll(fmt.Sprint(v.Respuestas[2].Fichas), " ", ""), "[]"); s != "101010101010101010101010101010110101102010101010101010101011" {
		t.Error("no coincide con el tercer valor publicado en spec/MOTOR.md:", s)
	}
	for i, x := range v.Detector {
		n, s := puntosMarca(x.Fichas)
		if n != x.Cuentan || math.Abs(s-x.Suma) > 1e-6 {
			t.Errorf("detector %d: %d %v en vez de %d %v", i, n, s, x.Cuentan, x.Suma)
		}
		d := DetectarFichas(x.Fichas)
		if x.Azar == 0 && d.Azar > 1e-25 || x.Azar > 0 && math.Abs(d.Azar/x.Azar-1) > 1e-6 {
			t.Errorf("detector %d: azar %v en vez de %v", i, d.Azar, x.Azar)
		}
	}
	for _, x := range v.ColaGamma {
		if q := colaGamma(x.A, x.X); math.Abs(q/x.Q-1) > 1e-7 {
			t.Errorf("Q(%v, %v) = %v en vez de %v", x.A, x.X, q, x.Q)
		}
	}
}

func TestDetector(t *testing.T) {
	e := []int32{2, 105, 2364, 107, 106, 107, 105, 4368, 107}
	b := NuevaBase(mentira{1000}, nil, nil)
	r, err := b.Generar(context.Background(), Peticion{e, 260, Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 4, Marca: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d := DetectarFichas(r.Fichas); !d.Lleva || d.Respuesta != LlevaMarca {
		t.Fatalf("%+v", d)
	}
	if d := DetectarFichas(r.Fichas[:150]); d.Lleva || d.Respuesta != NoLoSabemos {
		t.Fatalf("con tan poco texto no se puede decir que sí: %+v", d)
	}
	r, _ = b.Generar(context.Background(), Peticion{e, 260, Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 4}}, nil)
	if d := DetectarFichas(r.Fichas); d.Lleva {
		t.Fatalf("un trabajo sin marca no la lleva: %+v", d)
	}
	for _, f := range [][]int32{nil, {1}, {1, 2, 3, 4}, slices.Repeat([]int32{5}, 1000)} {
		if d := DetectarFichas(f); d.Lleva || d.Respuesta != NoLoSabemos || d.Azar < 0 || d.Azar > 1 {
			t.Fatalf("%v: %+v", len(f), d)
		}
	}
	// Falsas alarmas con fichas al azar: como mucho las que dice la cuenta (0,1 %).
	rnd, malas := rand.New(rand.NewPCG(9, 9)), 0
	const veces = 20000
	f := make([]int32, 230)
	for range veces {
		for i := range f {
			f[i] = rnd.Int32N(262144)
		}
		if DetectarFichas(f).Lleva {
			malas++
		}
	}
	t.Logf("falsas alarmas al azar: %d de %d", malas, veces)
	if malas > 45 {
		t.Fatal("demasiadas falsas alarmas")
	}
}

func TestGraficasYHuecos(t *testing.T) {
	l := leerGraficas(`load_backend: loaded Vulkan backend
Available devices:
  Vulkan0: NVIDIA GeForce RTX 4060 Laptop GPU (8188 MiB, 7800 MiB free)
  Vulkan1: AMD Radeon Graphics (RADV PHOENIX) (512 MiB, 400 MiB free)
  Vulkan2: Intel(R) Iris(R) Xe Graphics (TGL GT2) (15000 MiB, 14000 MiB free)
  Vulkan3: llvmpipe (LLVM 15.0.7, 256 bits) (15000 MiB, 14000 MiB free)
  Vulkan4: Tarjeta Rara 9000 (4096 MiB, 4000 MiB free)
  MTL0: Apple M2 (10922 MiB, 10922 MiB free)
  BLAS: Accelerate (0 MiB, 0 MiB free)
`)
	var c []string
	for _, g := range l {
		c = append(c, g.ID+"="+g.Clase)
	}
	if s := strings.Join(c, " "); s != "Vulkan0=vulkan-nvidia Vulkan1=vulkan-amd Vulkan2=vulkan-intel Vulkan4=vulkan-otra MTL0=metal" {
		t.Fatal(s)
	}
	if len(leerGraficas("Available devices:\n  (none)\n")) != 0 {
		t.Fatal("sin tarjetas")
	}
	carga := Carga{SegundosTurno: 600, Intentos: 4, MaxFichas: 256, FichasEntrada: 150}
	casos := []struct {
		v Velocidad
		n int
	}{
		{Velocidad{}, 0}, {Velocidad{Escribe: 10, Lee: 90}, 3}, {Velocidad{Escribe: 2, Lee: 10}, 0},
		{Velocidad{Escribe: 80, Lee: 800}, 34}, {Velocidad{Escribe: 5000, Lee: 50000}, 64}, {Velocidad{Escribe: math.Inf(1), Lee: math.Inf(1)}, 64},
	}
	for _, x := range casos {
		if n := x.v.HuecosRecomendados(carga); n != x.n {
			t.Errorf("%+v: %d huecos en vez de %d", x.v, n, x.n)
		}
	}
	if n := (Velocidad{Escribe: 10, Lee: 10}).HuecosRecomendados(Carga{}); n != 0 {
		t.Error("carga vacía:", n)
	}
	e := EsteEquipo()
	t.Logf("%+v", e)
	if e.Nucleos < 1 || e.Hilos < e.Nucleos || e.Clase == "" {
		t.Error("equipo mal detectado")
	}
	man := leerManifiesto(t, "gemma-4-e2b")
	ok := Equipo{SO: "windows", Arq: "amd64", RAM: 8 << 30, Libre: 5 << 30}
	if err := ok.Apto(man); err != nil {
		t.Error("un equipo de 8 GB debe servir:", err)
	}
	for _, x := range []Equipo{{SO: "windows", Arq: "amd64", RAM: 4 << 30}, {SO: "linux", Arq: "amd64", RAM: 16 << 30, Libre: 1 << 30}, {SO: "darwin", Arq: "amd64", RAM: 16 << 30}} {
		if err := x.Apto(man); err == nil {
			t.Errorf("%+v no debería servir", x)
		} else {
			t.Log(err)
		}
	}
}
