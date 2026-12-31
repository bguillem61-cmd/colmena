package contestadores

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Datos comprueba lo que se enseña a las personas: quién responde, cómo se le escribe y en qué país está. Sin letras que no se ven: con
// ellas, un nombre parecería otro.
func Datos(responsable, contacto, pais string) error {
	for _, x := range []struct {
		que, v string
		max    int
	}{{"quién responde de él", responsable, maxNombre}, {"su contacto", contacto, maxContacto}} {
		n := utf8.RuneCountInString(x.v)
		switch {
		case strings.TrimSpace(x.v) == "":
			return fmt.Errorf("falta decir %s", x.que)
		case n < 2 || n > x.max || !limpio(x.v):
			return fmt.Errorf("al decir %s hay letras que no valen, sobran espacios o es demasiado largo (%d letras como mucho)", x.que, x.max)
		}
	}
	if len(pais) != 2 || pais[0] < 'A' || pais[0] > 'Z' || pais[1] < 'A' || pais[1] > 'Z' {
		return fmt.Errorf("el país se dice con dos letras mayúsculas, como ES")
	}
	return nil
}

func limpio(s string) bool {
	if !utf8.ValidString(s) || s != strings.Join(strings.Fields(s), " ") || !norm.NFC.IsNormalString(s) {
		return false
	}
	alfabetos := map[*unicode.RangeTable]bool{}
	for _, c := range s {
		if !unicode.IsPrint(c) || noSeVe(c) {
			return false
		}
		for _, a := range []*unicode.RangeTable{unicode.Latin, unicode.Cyrillic, unicode.Greek} { // tienen letras iguales a la vista
			if unicode.Is(a, c) {
				alfabetos[a] = true
			}
		}
	}
	return len(alfabetos) < 2
}

// noSeVe dice si una letra ocupa sitio en el texto pero no en la pantalla, o es un hueco que no es un espacio.
func noSeVe(c rune) bool {
	return unicode.In(c, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector, unicode.Cf) || c == '\u2800'
}

//go:embed confundibles.txt
var tablaConfundibles string

// parece dice, de una letra que imita a otras más corrientes, a cuáles.
var parece = func() map[rune]string {
	m := map[rune]string{}
	for _, l := range strings.Split(tablaConfundibles, "\n") {
		if l == "" || l[0] == '#' {
			continue
		}
		x := strings.Fields(l)
		for _, h := range x[1:] {
			n, err := strconv.ParseUint(h, 16, 32)
			if err != nil {
				panic("confundibles.txt está estropeado: " + h)
			}
			m[rune(n)] = x[0]
		}
	}
	return m
}()

// Huellas de un nombre: lo que se lee en él, sin mayúsculas, acentos, espacios ni signos y con cada letra cambiada por la corriente a la que se
// parece. Dos nombres que comparten alguna se confunden al leerlos: Palsea, PaIsea y Pаlsеa, o Marco y rnarco. Son dos porque una mayúscula puede
// parecerse a una letra y su minúscula a otra.
func Huellas(nombre string) [2]string {
	return [2]string{huella(strings.ToLower(nombre)), huella(nombre)}
}

func huella(s string) string {
	var b strings.Builder
	for _, c := range norm.NFKD.String(s) {
		if p, si := parece[c]; si {
			b.WriteString(p)
		} else if unicode.IsLetter(c) || unicode.IsDigit(c) {
			b.WriteRune(unicode.ToLower(c))
		}
	}
	return juntas.Replace(b.String())
}

// Lo que además se confunde en muchas letras de imprenta.
var juntas = strings.NewReplacer("i", "l", "w", "vv", "m", "rn", "0", "o", "1", "l")
