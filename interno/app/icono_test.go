package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"math"
	"testing"
)

// brillo de un color, como lo mide la accesibilidad web.
func brillo(c tinta) float64 {
	s := 0.
	for i, p := range []float64{.2126, .7152, .0722} {
		x := c[i] / 255
		if x <= .04045 {
			s += p * x / 12.92
		} else {
			s += p * math.Pow((x+.055)/1.055, 2.4)
		}
	}
	return s
}

func contraste(a, b tinta) float64 {
	x, y := brillo(a), brillo(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// Junto al reloj, los tres dibujos se distinguen sin color y se ven en una barra clara y en una oscura.
func TestMarcas(t *testing.T) {
	for m, c := range tintasMarca {
		for _, barra := range []tinta{{0xFF, 0xFF, 0xFF}, {0xE6, 0xE9, 0xEF}, {0x20, 0x20, 0x20}, {}} {
			if k := contraste(c, barra); k < 3 {
				t.Errorf("marca %d sobre %v: contraste %.1f", m, barra, k)
			}
		}
	}
	for _, l := range []int{16, 20, 24, 32, 40, 48, 64} {
		var d [3]*image.NRGBA
		for m := range d {
			d[m] = dibujarMarca(l, marca(m), tinta{})
			for x := range l { // los lados caen en puntos enteros: nada de bordes borrosos
				if a := d[m].NRGBAAt(x, l/2).A; a != 0 && a != 255 {
					t.Errorf("marca %d a %d: punto %d a medias (%d)", m, l, x, a)
				}
			}
		}
		for i := range d {
			o, n := d[(i+1)%3], 0
			for p := 3; p < len(o.Pix); p += 4 {
				if a, b := int(d[i].Pix[p]), int(o.Pix[p]); a-b > 128 || b-a > 128 {
					n++
				}
			}
			if n*100 < 8*l*l {
				t.Errorf("a %d puntos, las marcas %d y %d se parecen demasiado: %d puntos distintos", l, i, (i+1)%3, n)
			}
		}
	}
	for f, q := range map[string]marca{"trabajando": marcaTrabajando, "error": marcaProblema, "parado": marcaParado, "preparando": marcaParado, "espera": marcaParado, "pausa": marcaParado} {
		if marcaDe(Estado{Fase: f}) != q {
			t.Error(f)
		}
	}
}

func TestIconosGrandes(t *testing.T) {
	abrir := func(b []byte) image.Image {
		t.Helper()
		im, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return im
	}
	// Android recorta el icono por un círculo de cuatro quintos: la celda cabe dentro. Fuera solo hay fondo de noche.
	im := abrir(IconoFicha(512, 512, 300))
	for i := range 512 * 512 {
		r, g, b, a := im.At(i%512, i/512).RGBA()
		if a != 0xFFFF {
			t.Fatal("el fondo no llena la imagen")
		}
		if math.Hypot(float64(i%512)-255.5, float64(i/512)-255.5) > 512*.4 && brillo(tinta{float64(r >> 8), float64(g >> 8), float64(b >> 8)}) > .11 { // más claro que las líneas del fondo
			t.Fatalf("la celda se sale en %d,%d", i%512, i/512)
		}
	}
	// El .icns lleva una imagen de cada tamaño, del suyo y con las esquinas transparentes.
	lados := map[string]int{"ic11": 32, "ic12": 64, "ic07": 128, "ic08": 256, "ic09": 512, "ic10": 1024}
	for c := IconoICNS()[8:]; len(c) > 0; {
		n := binary.BigEndian.Uint32(c[4:])
		im := abrir(c[8:n])
		_, _, _, esquina := im.At(0, 0).RGBA()
		_, _, _, medio := im.At(im.Bounds().Dx()/2, im.Bounds().Dx()/2).RGBA()
		if l := lados[string(c[:4])]; l == 0 || im.Bounds().Dx() != l || im.Bounds().Dy() != l || esquina != 0 || medio != 0xFFFF {
			t.Errorf("%s: %v", c[:4], im.Bounds())
		}
		delete(lados, string(c[:4]))
		c = c[n:]
	}
	if len(lados) > 0 {
		t.Error("faltan en el .icns:", lados)
	}
}
