package motor

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	"colmena/interno/tipos"
)

type mentira struct{ v int }

func (m mentira) Siguientes(_ context.Context, f []int32) ([]Paso, error) {
	u := int(f[len(f)-1])
	o := make([]Paso, m.v)
	for i := range o {
		o[i] = Paso{int32(i), float64(float32(float64((i*7919+u*104729)%10007) / 1000))}
	}
	return o, nil
}

func cerca(t *testing.T, a, b float64) {
	t.Helper()
	if math.Abs(a-b) > 1e-6 {
		t.Fatalf("%v en vez de %v", a, b)
	}
}

func TestValoresDeReferencia(t *testing.T) {
	if fmt.Sprintf("%08x", philox([4]uint32{}, [2]uint32{})) != "[6627e8d5 e169c58d bc57ac4c 9b00dbd8]" {
		t.Fatal("philox")
	}
	c := contexto4{10, 20, 30, 40}
	cerca(t, gClave(claveA, c, 262143), -0.465785544)
	cerca(t, gClave(claveB, c, 262143), 1.395693985)
	cerca(t, gSemilla(0, 0, 0), 0.352944997)
	cerca(t, gSemilla(1, 1, 0), 1.741158333)
	cerca(t, gSemilla(0x0123456789ABCDEF, 511, 262143), 0.339772992)
	cerca(t, gSemilla(-1, 7, 106), 0.328473498)
}

func genera(t *testing.T, v int, entrada []int32, m Muestreo, n int) []int32 {
	t.Helper()
	b := NuevaBase(mentira{v}, nil, nil)
	r, err := b.Generar(context.Background(), Peticion{entrada, n, m}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r.Fichas
}

// revisa una respuesta que nadie declara: solo importa lo que se mide.
func revisa(t *testing.T, b Base, p Peticion, f []int32, fin string) tipos.Revision {
	t.Helper()
	v, err := b.Revisar(context.Background(), p, Respuesta{Fichas: f, Fin: fin, W: tipos.SinDicha})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRespuestasDeReferencia(t *testing.T) {
	e := []int32{2, 105, 2364, 107, 106, 107, 105, 4368, 107}
	m := Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 10, Marca: true}
	f := genera(t, 1000, e, m, 24)
	if s := strings.Trim(fmt.Sprint(f), "[]"); s != "76 323 668 278 170 461 837 799 834 663 171 631 277 436 465 544 289 65 102 295 505 643 903 697" {
		t.Fatal(s)
	}
	b := NuevaBase(mentira{1000}, nil, nil)
	if r, _ := b.Generar(context.Background(), Peticion{e, 24, m}, nil); r.W != 3000 { // 24 posiciones, todas al tope
		t.Fatalf("quien escribe declara %d", r.W)
	}
	v := revisa(t, b, Peticion{e, 24, m}, f, "largo")
	if v.SumaM != 0 || v.SumaW != 23612 || v.SumaE != 3000 {
		t.Fatalf("%+v", v)
	}
	f2 := append([]int32{}, f...)
	f2[10] = 172
	v = revisa(t, b, Peticion{e, 24, m}, f2, "largo")
	if v.SumaM != 5000 || v.SumaW != 23612 || v.MaxD != 12200 {
		t.Fatalf("%+v", v)
	}
	m2 := Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 123456789}
	if s := strings.Trim(fmt.Sprint(genera(t, 1000, e, m2, 24)), "[]"); s != "119 117 84 480 79 670 110 557 246 434 446 99 154 291 755 314 533 782 499 596 774 208 421 53" {
		t.Fatal(s)
	}
}

func TestTrampasSencillas(t *testing.T) {
	e := []int32{2, 5, 9}
	m := Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 77}
	b := NuevaBase(mentira{1000}, nil, nil)
	u := tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	f := genera(t, 1000, e, m, 60)
	ver := func(m Muestreo, f []int32) string {
		return Veredicto(revisa(t, b, Peticion{e, 60, m}, f, "largo"), m.TMil, u)
	}
	if ver(m, f) != "bien" {
		t.Fatal("un trabajo honrado debe pasar")
	}
	otra := m
	otra.Semilla = 78
	if ver(otra, f) != "mal" {
		t.Fatal("respuesta copiada de otra semilla")
	}
	inv := make([]int32, 60)
	for i := range inv {
		inv[i] = int32(i * 13 % 1000)
	}
	if ver(m, inv) != "mal" {
		t.Fatal("respuesta inventada")
	}
}

// variado termina de vez en cuando y a veces no tiene dudas, como un modelo de verdad.
type variado struct{}

func (variado) Siguientes(_ context.Context, f []int32) ([]Paso, error) {
	u := int(f[len(f)-1])*31 + len(f)*7
	if u%5 == 0 {
		return []Paso{{int32(u%900 + 2), -0.001}, {int32(u%900 + 3), -7}}, nil // aquí no cabe duda
	}
	o := []Paso{{1, float64(u%13)/2 - 1}, {0, 9}} // el final y una prohibida
	for i := range 70 {
		o = append(o, Paso{int32((i*17+u*7)%900 + 2), float64((i*7919+u*104729)%10007) / 2500})
	}
	return o, nil
}

// Quien escribe y quien repasa suman la misma evidencia: con marca o sin ella, con azar o sin él, con
// cualquier final y también si el modelo contesta vacío.
func TestEvidenciaIgualAlRepasar(t *testing.T) {
	b := NuevaBase(variado{}, []int32{1}, []int32{0})
	u := tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	visto := map[string]int{}
	for _, tMil := range []int{1000, 700, 0} {
		for sem := range int64(400) {
			p := Peticion{Entrada: []int32{2, 5, int32(sem%300) + 9}, MaxFichas: 40, Muestreo: Muestreo{TMil: tMil, MinPMil: 100, K: 64, Semilla: sem, Marca: sem%4 == 0}}
			r, err := b.Generar(context.Background(), p, nil)
			if err != nil {
				t.Fatal(err)
			}
			v, err := b.Revisar(context.Background(), p, r)
			if err != nil {
				t.Fatal(err)
			}
			if v.SumaE != r.W || v.Dicha != r.W || v.SumaM != 0 || v.N != len(r.Fichas) || Veredicto(v, tMil, u) != "bien" {
				t.Fatalf("T %d, semilla %d: declara %d y al repasar %+v", tMil, sem, r.W, v)
			}
			if r.W < 0 || r.W > tipos.MaxEvidencia(len(r.Fichas)) || r.W > v.SumaW+1 {
				t.Fatalf("evidencia imposible: %d con %d fichas", r.W, len(r.Fichas))
			}
			visto[r.Fin]++
			if len(r.Fichas) == 0 {
				visto["vacía"]++
				if v.Lp != "" || r.Fin != "eog" || r.Fichas == nil {
					t.Fatalf("respuesta vacía: %+v %+v", r, v)
				}
			}
		}
	}
	if visto["eog"] < 50 || visto["largo"] < 50 || visto["vacía"] < 5 {
		t.Fatal("la prueba no pasa por todos los finales:", visto)
	}
}

// opcionesFijas da siempre las mismas.
type opcionesFijas []Paso

func (o opcionesFijas) Siguientes(context.Context, []int32) ([]Paso, error) { return o, nil }

// Quien escribe tiene una opción justo fuera de su lista; quien repasa, algo por dentro. Es un ordenador honrado,
// y con el ruido a favor de esa opción parecía un salto imposible.
func TestUnaOpcionEnElBordeNoEsUnSalto(t *testing.T) {
	borde := -math.Log(10)
	escribe := NuevaBase(opcionesFijas{{1, 0}, {2, borde - 0.01}}, []int32{9}, nil)
	repasa := NuevaBase(opcionesFijas{{1, 0}, {2, borde + 0.6}}, []int32{9}, nil)
	p := Peticion{Entrada: []int32{5, 6}, MaxFichas: 4, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64}}
	desviadas := 0
	for sem := range int64(3000) { // con tantas semillas salen ruidos muy altos
		p.Muestreo.Semilla = sem
		r, err := escribe.Generar(context.Background(), p, nil)
		if err != nil {
			t.Fatal(err)
		}
		if v := revisa(t, repasa, p, r.Fichas, r.Fin); v.MaxD != 0 || v.Marca != "" {
			t.Fatalf("semilla %d: %+v", sem, v)
		} else if v.SumaM > 0 {
			desviadas++
		}
	}
	if desviadas == 0 {
		t.Error("la desviación media sí debe notarlo")
	}
	// Quien elige de verdad la que no toca no se libra.
	otra := NuevaBase(opcionesFijas{{1, 0}, {2, -9}}, []int32{9}, nil)
	if v := revisa(t, otra, p, []int32{2, 2, 2}, "largo"); v.SumaM != 3000 || v.MaxD <= 3000 || v.Marca != "salto" {
		t.Fatalf("%+v", v)
	}
}

// Decir que el modelo contestó vacío, o que terminó, cuando no tocaba se descubre también sin evidencia.
func TestFinalFalso(t *testing.T) {
	b := NuevaBase(variado{}, []int32{1}, []int32{0})
	u := tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	p := Peticion{Entrada: []int32{2, 5, 9}, MaxFichas: 40, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 3}}
	mal := 0
	for x := range int32(200) {
		p.Entrada[2] = 9 + x
		if v := revisa(t, b, p, nil, "eog"); Veredicto(v, 1000, u) == "mal" {
			mal++
		} else if v.N != 0 || v.SumaW > 1000 {
			t.Fatalf("%+v", v)
		}
	}
	if mal < 40 {
		t.Fatal("solo se descubren", mal, "de 200")
	}
}

// La tabla de spec/MOTOR.md, sección 6: cada línea, a los dos lados de cada límite y con las dos temperaturas.
func TestVeredicto(t *testing.T) {
	u := tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	const no = tipos.SinDicha
	for _, c := range []struct {
		que           string
		tMil          int
		m, w, d, dich int64
		marca, quiero string
	}{
		{"nada", 1000, 0, 0, 0, no, "", "bien"},
		{"nada, sin azar", 0, 0, 0, 0, no, "", "bien"},
		// mal: una ficha que nadie que elija entre las suyas puede escribir
		{"salto justo", 1000, 0, 50000, 8000, no, "salto", "duda"},
		{"salto imposible", 1000, 0, 50000, 8001, no, "salto", "mal"},
		{"salto imposible sin evidencia", 1000, 0, 0, 8001, no, "", "mal"},
		{"salto justo, sin azar", 0, 0, 50000, 32003, no, "salto", "duda"},
		{"salto imposible, sin azar", 0, 0, 50000, 32004, no, "salto", "mal"},
		{"T 0,7 justo", 700, 0, 50000, 11429, no, "", "duda"},
		{"T 0,7 imposible", 700, 0, 50000, 11430, no, "", "mal"},
		// desviación media, con evidencia bastante
		{"R bien justo", 1000, 809, 10000, 0, no, "", "bien"},
		{"R duda", 1000, 810, 10000, 0, no, "", "duda"},
		{"R mal justo", 1000, 2009, 10000, 0, no, "", "duda"},
		{"R mal", 1000, 2010, 10000, 0, no, "", "mal"},
		{"R bien justo, sin azar", 0, 12959, 10000, 0, no, "", "bien"},
		{"R duda, sin azar", 0, 12960, 10000, 0, no, "", "duda"},
		{"R mal justo, sin azar", 0, 32159, 10000, 0, no, "", "duda"},
		{"R mal, sin azar", 0, 32160, 10000, 0, no, "", "mal"},
		// desviación total, con poca evidencia
		{"total bien justo", 1000, 1299, 9999, 0, no, "", "bien"},
		{"total duda", 1000, 1300, 9999, 0, no, "", "duda"},
		{"total mal justo", 1000, 3999, 9999, 0, no, "", "duda"},
		{"total mal", 1000, 4000, 9999, 0, no, "", "mal"},
		{"sin evidencia, bien justo", 1000, 500, 0, 0, no, "", "bien"},
		{"sin evidencia, duda", 1000, 501, 0, 0, no, "", "duda"},
		{"sin evidencia, mal justo", 1000, 2000, 0, 0, no, "", "duda"},
		{"sin evidencia, mal", 1000, 2001, 0, 0, no, "", "mal"},
		{"sin evidencia ni azar, bien justo", 0, 8015, 0, 0, no, "", "bien"},
		{"sin evidencia ni azar, duda", 0, 8016, 0, 0, no, "", "duda"},
		{"sin evidencia ni azar, mal justo", 0, 32015, 0, 0, no, "", "duda"},
		{"sin evidencia ni azar, mal", 0, 32016, 0, 0, no, "", "mal"},
		{"total bien justo, sin azar", 0, 20799, 9999, 0, no, "", "bien"},
		{"total duda, sin azar", 0, 20800, 9999, 0, no, "", "duda"},
		{"total mal justo, sin azar", 0, 63999, 9999, 0, no, "", "duda"},
		{"total mal, sin azar", 0, 64000, 9999, 0, no, "", "mal"},
		// justo en min_w se mira la media: 2.009 milésimas ya no son 4.000
		{"cambia de regla en min_w", 1000, 3000, 10000, 0, no, "", "mal"},
		{"cambia de regla antes de min_w", 1000, 3000, 9999, 0, no, "", "duda"},
		// una ficha suelta que se aleja, o algo que no cuadra
		{"salto_d justo", 1000, 0, 50000, 3000, no, "", "bien"},
		{"salto_d", 1000, 0, 50000, 3001, no, "", "duda"},
		{"salto_d justo, sin azar", 0, 0, 0, 3000, no, "", "bien"},
		{"salto_d, sin azar", 0, 0, 0, 3001, no, "", "duda"},
		{"marca fin", 1000, 0, 50000, 0, no, "fin", "duda"},
		{"marca prohibida", 0, 0, 0, 0, no, "prohibida", "duda"},
		// evidencia declarada de más: es lo que se cobra
		{"declara lo que mide", 1000, 0, 1000, 0, 1000, "", "bien"},
		{"declara menos", 1000, 0, 1000, 0, 0, "", "bien"},
		{"declara más, justo", 1000, 0, 1000, 0, 1350, "", "bien"},
		{"declara más, duda", 1000, 0, 1000, 0, 1351, "", "duda"},
		{"declara de más, justo", 1000, 0, 1000, 0, 1750, "", "duda"},
		{"declara de más", 1000, 0, 1000, 0, 1751, "", "mal"},
		{"declara sin nada, justo", 0, 0, 0, 0, 300, "", "bien"},
		{"declara sin nada, duda", 0, 0, 0, 0, 301, "", "duda"},
		{"declara sin nada, duda justa", 0, 0, 0, 0, 500, "", "duda"},
		{"declara sin nada", 0, 0, 0, 0, 501, "", "mal"},
		{"cada división corta", 1000, 0, 10007, 0, 10807, "", "bien"}, // 10.507,35 → 10.507
		{"cada división corta, duda", 1000, 0, 10007, 0, 10808, "", "duda"},
		{"cada división corta, mal", 1000, 0, 10007, 0, 13009, "", "mal"}, // 12.508,75 → 12.508
		// vale la primera línea
		{"mal gana a duda", 1000, 0, 50000, 8001, no, "fin", "mal"},
	} {
		if v := Veredicto(tipos.Revision{SumaM: c.m, SumaW: c.w, SumaE: c.w, MaxD: c.d, Marca: c.marca, Dicha: c.dich}, c.tMil, u); v != c.quiero {
			t.Errorf("%s: sale «%s» y debía salir «%s»", c.que, v, c.quiero)
		}
	}
}

// Lo declarado se compara con la evidencia por tramos, no con la entera; todo lo demás sigue saliendo de la entera.
func TestVeredictoMiraLosTramos(t *testing.T) {
	u := tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	for dicha, quiero := range map[int64]string{1350: "bien", 1351: "duda", 1750: "duda", 1751: "mal"} {
		if v := Veredicto(tipos.Revision{SumaW: 50000, SumaE: 1000, Dicha: dicha}, 1000, u); v != quiero {
			t.Errorf("declara %d y por tramos hay 1000: sale «%s» y debía salir «%s»", dicha, v, quiero)
		}
	}
	// R = 4000/50000: con la de los tramos sería cuatro veces mayor, y saldría «mal».
	if v := Veredicto(tipos.Revision{SumaM: 4000, SumaW: 50000, SumaE: 12000, Dicha: 12000}, 1000, u); v != "bien" {
		t.Error("la desviación media se mide con la evidencia entera: sale", v)
	}
}

// porPosicion da en cada posición la evidencia que se le pide: 0,9 de sobra o ninguna.
type porPosicion struct {
	ini   int
	dudas func(pos int) bool
}

func (m porPosicion) Siguientes(_ context.Context, f []int32) ([]Paso, error) {
	o := []Paso{{int32(100 + len(f)%800), 0}}
	if m.dudas(len(f) - m.ini) {
		for i := range int32(9) { // diez opciones iguales: 1 − 10·0,1² = 0,9
			o = append(o, Paso{1000 + i, 0})
		}
	}
	return o, nil
}

// Una respuesta con mucha evidencia al principio se podía alargar con texto que se adivina y cobraba el doble.
func TestAlargarNoSuma(t *testing.T) {
	const largo = 160
	for _, c := range []struct {
		que   string
		dudas func(int) bool
		w     int64 // la que cuenta
	}{
		{"todo con dudas", func(int) bool { return true }, 125 * largo},
		{"nada con dudas", func(int) bool { return false }, 0},
		{"solo el primer tramo", func(p int) bool { return p < 32 }, 4000},
		{"los dos primeros", func(p int) bool { return p < 64 }, 8000},
		{"una ficha de más pasa de tramo", func(p int) bool { return p < 33 }, 4900},
		{"dos por tramo", func(p int) bool { return p%16 == 0 }, 5 * 1800},
	} {
		b := NuevaBase(porPosicion{3, c.dudas}, []int32{1}, nil)
		p := Peticion{Entrada: []int32{2, 5, 9}, MaxFichas: largo, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 5}}
		r, err := b.Generar(context.Background(), p, nil)
		if err != nil || len(r.Fichas) != largo {
			t.Fatal(c.que, err, len(r.Fichas))
		}
		v, err := b.Revisar(context.Background(), p, r)
		if err != nil || r.W != c.w || v.SumaE != c.w || v.SumaW < c.w {
			t.Errorf("%s: declara %d, se mide %d de %d, y debían contar %d (%v)", c.que, r.W, v.SumaE, v.SumaW, c.w, err)
		}
	}
}

// Un bloque de 5, 7 o 23 fichas también se repite sin fin: antes solo se miraban los que dividen a 96.
func TestBucleDeCualquierBloque(t *testing.T) {
	for b := 1; b <= 25; b++ {
		f := []int32{-1}
		for i := range 200 {
			f = append(f, int32(i%b))
		}
		hasta := 1
		for hasta < len(f) && !enBucle(f[:hasta]) {
			hasta++
		}
		if quiero := 1 + (95+b)/b*b; b <= 24 && hasta != quiero {
			t.Errorf("bloque de %d: se ve a las %d fichas y debía verse a las %d", b, hasta, quiero)
		} else if b > 24 && hasta < len(f) {
			t.Errorf("un bloque de %d no cuenta como bucle", b)
		}
	}
}

// Lo que motivó el cambio: una lista previsible e inventada no demuestra nada y antes pasaba por buena.
func TestInventarLoPrevisible(t *testing.T) {
	b := NuevaBase(certero{}, []int32{1}, []int32{0})
	u := tipos.Umbrales{RBien: 80, RMal: 200, MinW: 10000, SaltoD: 3000}
	p := Peticion{Entrada: []int32{2, 5, 9}, MaxFichas: 1024, Muestreo: Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: 77}}
	f := make([]int32, 1024)
	for i := range f {
		f[i] = int32(1000 + i)
	}
	v := revisa(t, b, p, f, "largo")
	if v.SumaW >= u.MinW || Veredicto(v, 1000, u) != "mal" {
		t.Fatalf("%s: %+v", Veredicto(v, 1000, u), v)
	}
	if n := tipos.PuntosIntento(len(f), v.SumaW); n != 0 {
		t.Fatal("contar no debe dar puntos:", n)
	}
}

// certero imita a un modelo que cuenta: tras dos números seguidos está casi seguro del siguiente.
type certero struct{}

func (certero) Siguientes(_ context.Context, f []int32) ([]Paso, error) {
	n, sig := len(f), int32(7)
	if f[n-1] == f[n-2]+1 && f[n-1] >= 1000 {
		sig = f[n-1] + 1
	} else if f[n-1] == 7 {
		sig = 1
	}
	o := []Paso{{sig, -0.02}}
	for i := range int32(40) {
		if x := 500 + i; x != sig {
			o = append(o, Paso{x, -8})
		}
	}
	return o, nil
}
