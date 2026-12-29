package app

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

// El icono es la celda de la web con la luz encendida. Los tamaños grandes salen de un solo original en tres
// dimensiones (celda.png); los pequeños y los de junto al reloj se dibujan aquí a medida, con los bordes en puntos
// enteros, para que se vean nítidos. herramientas/paquete saca de aquí los ficheros de todos los sistemas y de la web.

// celda3D no acaba dentro del programa: solo la usan las funciones de herramientas/paquete.
//
//go:embed celda.png
var celda3D []byte

const mayorPlano = 48 // hasta este tamaño, formas planas

type tinta [3]float64

var (
	marcoClaro = tinta{0xBF, 0x78, 0xF8}
	morado     = tinta{0x9D, 0x40, 0xE3}
	marcoHondo = tinta{0x7A, 0x2B, 0xC4}
	noche      = tinta{0x23, 0x0A, 0x48}
	luz        = tinta{0xEF, 0xE2, 0xFF}
)

// con mezcla otro color: k va de 0 (nada) a 1 (solo el otro).
func (t tinta) con(o tinta, k float64) tinta {
	for i := range t {
		t[i] += (o[i] - t[i]) * k
	}
	return t
}

// degradado va de a a c pasando por b.
func degradado(k float64, a, b, c tinta) tinta {
	if k = min(1, max(0, k)); k < .5 {
		return a.con(b, 2*k)
	}
	return b.con(c, 2*k-1)
}

// cubre dice qué parte de un punto queda dentro de una forma cuyo borde está a esa distancia.
func cubre(d float64) float64 { return min(1, max(0, .5-d)) }

const cos30 = 0.8660254037844386

// hexagono da la distancia de un punto al borde de un hexágono con un vértice arriba y centro en 0,0; dentro es
// negativa. medio es la mitad de su ancho y q el radio de las esquinas.
func hexagono(x, y, medio, q float64) float64 {
	medio -= q
	u, v := math.Abs(y), math.Abs(x) // basta un trozo: los demás son su reflejo
	if k := v/2 - u*cos30; k < 0 {
		u, v = u+2*cos30*k, v-k
	}
	lado := medio / (2 * cos30)
	return math.Copysign(math.Hypot(u-min(lado, max(-lado, u)), v-medio), v-medio) - q
}

// pintar llama a f con el centro de cada punto, medido desde el centro de la imagen.
func pintar(ancho, alto int, f func(x, y float64) (tinta, float64)) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, ancho, alto))
	for py := range alto {
		for px := range ancho {
			if c, a := f(float64(px)+.5-float64(ancho)/2, float64(py)+.5-float64(alto)/2); a > 0 {
				im.SetNRGBA(px, py, color.NRGBA{uint8(c[0] + .5), uint8(c[1] + .5), uint8(c[2] + .5), uint8(a*255 + .5)})
			}
		}
	}
	return im
}

// medidas reparte el ancho en puntos enteros: la mitad de la celda, el grosor del marco y la mitad del núcleo. Desde
// 32 puntos son pares, porque Windows enseña junto al reloj el dibujo del doble de tamaño reducido a la mitad.
func medidas(lado int) (medio, marco, nucleo float64) {
	p := 1.
	if lado >= 32 {
		p = 2
	}
	medio = p * math.Round(float64(lado)*cos30/2/p)
	marco = p * math.Round(medio*.27/p)
	return medio, marco, medio - 2*marco
}

func celdaPlana(lado int) *image.NRGBA {
	medio, marco, nucleo := medidas(lado)
	return pintar(lado, lado, func(x, y float64) (tinta, float64) {
		c := degradado(.5+.9*(x+y)/float64(lado), marcoClaro, morado, marcoHondo)
		c = c.con(noche, cubre(hexagono(x, y, medio-marco, medio/8)))
		c = c.con(luz, cubre(hexagono(x, y, nucleo, nucleo/4)))
		if lado >= 40 {
			c = c.con(noche, cubre(hexagono(x, y, math.Round(nucleo*.4), 1)))
		}
		return c, cubre(hexagono(x, y, medio, medio/4))
	})
}

// celda da la celda encendida, sin fondo, en el tamaño pedido.
func celda(lado int) *image.NRGBA {
	if lado <= mayorPlano {
		return celdaPlana(lado)
	}
	im, err := png.Decode(bytes.NewReader(celda3D))
	if err != nil {
		panic(err) // va dentro: solo puede fallar al construir
	}
	return reducir(im.(*image.NRGBA), lado)
}

// reducir hace una imagen cuadrada más pequeña: cada punto es la media de los que tapa.
func reducir(de *image.NRGBA, lado int) *image.NRGBA {
	k := float64(de.Rect.Dx()) / float64(lado)
	if k < 1 {
		panic("el original de la celda es más pequeño que lo pedido")
	}
	im := image.NewNRGBA(image.Rect(0, 0, lado, lado))
	for i := range lado * lado {
		x, y := float64(i%lado)*k, float64(i/lado)*k
		var s [4]float64
		for v := math.Floor(y); v < y+k; v++ {
			for u := math.Floor(x); u < x+k; u++ {
				p := de.NRGBAAt(int(u), int(v))
				a := float64(p.A) * (min(u+1, x+k) - max(u, x)) * (min(v+1, y+k) - max(v, y))
				s[0], s[1], s[2], s[3] = s[0]+a*float64(p.R), s[1]+a*float64(p.G), s[2]+a*float64(p.B), s[3]+a
			}
		}
		if s[3] > 0 {
			im.SetNRGBA(i%lado, i/lado, color.NRGBA{uint8(s[0]/s[3] + .5), uint8(s[1]/s[3] + .5), uint8(s[2]/s[3] + .5), uint8(s[3]/k/k + .5)})
		}
	}
	return im
}

// ficha pone la celda sobre un fondo de noche, para los sitios que no admiten formas sueltas. alta es la altura de la
// celda. Con margen es la ficha de macOS: esquinas redondas, sombra y aire alrededor; sin él, el fondo llena la imagen.
func ficha(ancho, alto, alta int, margen float64) *image.NRGBA {
	h, a, b := float64(alta), float64(ancho)/2-margen, float64(alto)/2-margen
	medio := h / 2 * cos30
	im := pintar(ancho, alto, func(x, y float64) (tinta, float64) {
		c := degradado(.5+(.35*x/a+.65*y/b)/2, tinta{0x4A, 0x23, 0x78}, tinta{0x28, 0x10, 0x4A}, tinta{0x16, 0x0B, 0x2E})
		for i, k := range []float64{1.45, 1.95, 2.5} { // el eco de la celda, como en la cabecera de la web
			d := math.Abs(hexagono(x, y, medio*k, 0)) - h/400
			c = c.con(tinta{0xE3, 0xC8, 0xFF}, cubre(d)*[]float64{.14, .09, .06}[i])
		}
		c = c.con(tinta{0xA9, 0x4C, 0xF0}, .3*math.Exp(-max(0, hexagono(x, y, medio, h/8))/h*5))
		c = c.con(tinta{0x07, 0x02, 0x13}, .5*math.Exp(-math.Pow(max(0, hexagono(x, y-h*.05, medio, h/8))/h*12, 2)))
		if margen == 0 {
			return c, 1
		}
		borde := cuadro(x, y, a)
		c = c.con(luz, .22*cubre(math.Abs(borde+a/300)-a/300)*(.6-.4*y/a)) // un filo de luz, más arriba que abajo
		sombra := .25 * math.Exp(-math.Pow(max(0, cuadro(x, y-a*.03, a))/a*28, 2))
		k := cubre(borde)
		return tinta{}.con(c, k/(k+(1-k)*sombra)), k + (1-k)*sombra
	})
	return conCelda(im, alta)
}

// conCelda dibuja la celda en el centro de una imagen, con esa altura o un punto menos: así cae en puntos enteros.
func conCelda(im *image.NRGBA, alta int) *image.NRGBA {
	t := im.Rect.Size()
	alta -= (t.X - alta) & 1
	donde := image.Pt((t.X-alta)/2, (t.Y-alta)/2)
	draw.Draw(im, image.Rectangle{donde, donde.Add(image.Pt(alta, alta))}, celda(alta), image.Point{}, draw.Over)
	return im
}

// cuadro es como hexagono, para la forma de los iconos de macOS: un cuadrado de medio lado a cuyas esquinas empiezan a
// curvarse antes que las de un círculo.
func cuadro(x, y, a float64) float64 {
	const n = 3.25
	r := .688 * a
	x, y = math.Abs(x)-a+r, math.Abs(y)-a+r
	if x <= 0 || y <= 0 {
		return max(x, y) - r
	}
	return math.Pow(math.Pow(x, n)+math.Pow(y, n), 1/n) - r
}

// marca es lo que enseña el icono junto al reloj. Cada una tiene su forma, para distinguirlas sin mirar el color.
type marca int

const (
	marcaParado     marca = iota // la celda vacía
	marcaTrabajando              // la celda con su luz
	marcaProblema                // la celda llena, con una admiración
)

func marcaDe(e Estado) marca {
	switch e.Fase {
	case "trabajando":
		return marcaTrabajando
	case "error":
		return marcaProblema
	}
	return marcaParado
}

// Tonos medios: se ven igual de bien en una barra clara que en una oscura.
var tintasMarca = [...]tinta{marcaParado: {0x72, 0x7E, 0x98}, marcaTrabajando: {0xA9, 0x4C, 0xF0}, marcaProblema: {0xE0, 0x48, 0x3E}}

// dibujarMarca usa un solo color y deja ver la barra por los huecos. En negro sirve de plantilla para la barra de macOS.
func dibujarMarca(lado int, m marca, c tinta) *image.NRGBA {
	medio, marco, nucleo := medidas(lado)
	u := float64(lado) / 16
	barra := func(x, y, arriba, abajo float64) float64 {
		arriba, abajo = math.Round(arriba*u), math.Round(abajo*u)
		return cubre(max(math.Abs(x)-max(1, math.Round(u)), arriba-y, y-abajo))
	}
	return pintar(lado, lado, func(x, y float64) (tinta, float64) {
		a := cubre(hexagono(x, y, medio, medio/4))
		if m == marcaProblema {
			return c, max(0, a-barra(x, y, -4, 1)-barra(x, y, 2, 4))
		}
		a -= cubre(hexagono(x, y, medio-marco, medio/8))
		if m == marcaTrabajando {
			a += cubre(hexagono(x, y, nucleo, nucleo/4))
		}
		return c, a
	})
}

// aPNG quita antes el último bit de cada color: no se ve, y sin él ocupa una quinta parte menos.
func aPNG(im *image.NRGBA) []byte {
	for i := range im.Pix {
		if i%4 != 3 {
			im.Pix[i] &^= 1
		}
	}
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&b, im); err != nil {
		panic(err) // escribir en memoria no puede fallar
	}
	return b.Bytes()
}

// dibujarIcono da la celda encendida o, sin actividad, vacía.
func dibujarIcono(lado int, activo bool) *image.NRGBA {
	if !activo {
		return dibujarMarca(lado, marcaParado, tintasMarca[marcaParado])
	}
	return celda(lado)
}

// IconoPNG devuelve el icono sin fondo.
func IconoPNG(lado int, activo bool) []byte { return aPNG(dibujarIcono(lado, activo)) }

// IconoConAire devuelve el icono sin fondo y con sitio libre alrededor.
func IconoConAire(lado, celda int) []byte {
	return aPNG(conCelda(image.NewNRGBA(image.Rect(0, 0, lado, lado)), celda))
}

// IconoFicha devuelve la celda, de esa altura, sobre un fondo de noche que llena la imagen.
func IconoFicha(ancho, alto, celda int) []byte { return aPNG(ficha(ancho, alto, celda, 0)) }

// IconoICO devuelve un fichero .ico con varios tamaños.
func IconoICO(activo bool, lados ...int) []byte {
	var ims []*image.NRGBA
	for _, l := range lados {
		ims = append(ims, dibujarIcono(l, activo))
	}
	return ico(ims)
}

// ico junta imágenes en un .ico. Hasta 64 puntos, en el formato antiguo sin comprimir, que es el que entienden todas
// las partes de Windows.
func ico(ims []*image.NRGBA) []byte {
	le := binary.LittleEndian
	s := le.AppendUint16([]byte{0, 0, 1, 0}, uint16(len(ims)))
	pos := 6 + 16*len(ims)
	var datos []byte
	for _, im := range ims {
		l := im.Rect.Dx()
		var b []byte
		if l > 64 {
			b = aPNG(im)
		} else {
			b = le.AppendUint32(nil, 40)
			b = le.AppendUint32(b, uint32(l))
			b = le.AppendUint32(b, uint32(l*2))
			b = le.AppendUint16(b, 1)
			b = le.AppendUint16(b, 32)
			b = append(b, make([]byte, 24)...)
			for y := l - 1; y >= 0; y-- {
				for x := range l {
					c := im.NRGBAAt(x, y)
					b = append(b, c.B, c.G, c.R, c.A)
				}
			}
			b = append(b, make([]byte, (l+31)/32*4*l)...) // máscara vacía: manda la transparencia
		}
		s = append(s, byte(l), byte(l), 0, 0, 1, 0, 32, 0) // 256 se escribe 0
		s = le.AppendUint32(s, uint32(len(b)))
		s = le.AppendUint32(s, uint32(pos+len(datos)))
		datos = append(datos, b...)
	}
	return append(s, datos...)
}

// IconoICNS devuelve el icono de macOS: varios PNG con su etiqueta de tamaño. La ficha ocupa 824 de cada 1024 puntos.
func IconoICNS() []byte {
	be := binary.BigEndian
	var c []byte
	for _, x := range []struct {
		tipo string
		lado int
	}{{"ic11", 32}, {"ic12", 64}, {"ic07", 128}, {"ic08", 256}, {"ic09", 512}, {"ic10", 1024}} {
		b := aPNG(ficha(x.lado, x.lado, x.lado*58/100, math.Round(float64(x.lado)*100/1024)))
		c = append(c, x.tipo...)
		c = be.AppendUint32(c, uint32(len(b)+8))
		c = append(c, b...)
	}
	return append(be.AppendUint32([]byte("icns"), uint32(len(c)+8)), c...)
}
