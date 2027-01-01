package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	enGuia    = regexp.MustCompile(`^(?:\$ )?(?:[A-Z_]+=\S+ )*(?:sudo )?(?:nohup )?(?:\./)?(?:red|colmena|/Applications/Colmena\.app/Contents/MacOS/red) (.+)$`)
	enPython  = regexp.MustCompile(`^(?:[A-Z_]+=\S+ )*(?:sudo )?(?:[A-Z_]+=\S+ )*python3 (?:-B )?(\S+\.py)(.*)$`)
	palabra   = regexp.MustCompile(`^[a-zñ-]+$`)
	opcionAhi = regexp.MustCompile(`(?m)^  -([a-z0-9-]+)`)
	entreTics = regexp.MustCompile("`([^`]+)`")
)

// deLaGuia saca las órdenes de una guía: las de los bloques de código y las que van entre comillas invertidas. Cada una, con su línea.
func deLaGuia(texto string) (l []struct {
	linea int
	orden string
}) {
	pon := func(n int, s string) {
		s, _, _ = strings.Cut(s, " #")
		for _, x := range strings.Split(s, " | ") {
			l = append(l, struct {
				linea int
				orden string
			}{n, strings.TrimSpace(x)})
		}
	}
	dentro, sigue, hueco := false, "", true
	for i, x := range strings.Split(texto, "\n") {
		t := strings.TrimSpace(x)
		suelta := hueco && strings.HasPrefix(x, "  ") // con sangría y detrás de un hueco, o de otra orden: lo demás es texto que sigue
		hueco = t == "" || suelta && (enGuia.MatchString(t) || enPython.MatchString(t))
		if strings.HasPrefix(t, "```") {
			dentro = !dentro
			continue
		}
		if dentro || suelta {
			if s, mas := strings.CutSuffix(sigue+t, `\`); mas { // sigue en la línea de abajo
				sigue = s
				continue
			}
			pon(i+1, sigue+t)
			sigue = ""
		}
		if !dentro {
			for _, m := range entreTics.FindAllStringSubmatch(x, -1) {
				pon(i+1, m[1])
			}
		}
	}
	return l
}

// queFalla dice qué tiene de malo una orden del programa, o nada.
func queFalla(t *testing.T, args []string) string {
	var subs, piden []string
	for _, a := range args {
		if a == "--" { // lo que va detrás es para otro programa
			break
		}
		if n, _, _ := opcionDe(a); n != "" {
			piden = append(piden, n)
		} else if len(piden) == 0 && palabra.MatchString(a) {
			subs = append(subs, a)
		}
	}
	if len(subs) == 0 {
		return ""
	}
	if subs[0] == "servicio" && len(subs) > 2 && subs[1] == "poner" {
		if _, _, err := servicioDe(subs[2:]); err != nil {
			return err.Error()
		}
		subs = subs[2:]
	}
	nombre, es := comoOrden(subs[0])
	if !es && subs[0] != "ayuda" {
		return "no existe la orden «" + subs[0] + "»"
	}
	if len(piden) == 0 && len(subs) == 1 || subs[0] == "ayuda" {
		return ""
	}
	for subs[0] = nombre; ; subs = subs[:len(subs)-1] { // la última palabra puede ser un nombre y no una parte de la orden
		n, sal, _ := ordenar(t, append(slices.Clone(subs), "--help")...)
		if n != salidaBien && len(subs) > 1 {
			continue
		}
		hay := []string{"help"}
		for _, m := range opcionAhi.FindAllStringSubmatch(sal, -1) {
			hay = append(hay, m[1])
		}
		for _, x := range piden {
			if !slices.Contains(hay, x) {
				return fmt.Sprintf("«%s» no tiene la opción --%s", strings.Join(subs, " "), x)
			}
		}
		return ""
	}
}

// Las órdenes de las guías se copian y se pegan. Cada una tiene que existir, con todas sus opciones: si el programa cambia, aquí sale qué línea de qué guía se ha quedado atrás.
func TestLasOrdenesDeLasGuiasExisten(t *testing.T) {
	raiz := filepath.Join("..", "..")
	var guias []string
	for _, x := range []string{"README.md", "docs/*.md", "despliegue/*.md", "instaladores/*.md", "instaladores/*/LEEME.txt"} {
		l, _ := filepath.Glob(filepath.Join(raiz, x))
		guias = append(guias, l...)
	}
	total := 0
	for _, g := range guias {
		b, err := os.ReadFile(g)
		if err != nil {
			t.Fatal(err)
		}
		donde, _ := filepath.Rel(raiz, g)
		for _, x := range deLaGuia(string(b)) {
			mal := ""
			if m := enGuia.FindStringSubmatch(x.orden); m != nil {
				total++
				mal = queFalla(t, strings.Fields(m[1]))
			} else if m := enPython.FindStringSubmatch(x.orden); m != nil {
				total++
				guion, err := os.ReadFile(filepath.Join(raiz, m[1]))
				if err != nil {
					guion, err = os.ReadFile(filepath.Join(raiz, "mejora", m[1]))
				}
				if err != nil {
					mal = "no existe " + m[1]
				}
				for i, a := range strings.Fields(m[2]) {
					n, _, _ := opcionDe(a)
					paso := i == 0 && palabra.MatchString(a) && strings.HasPrefix(m[1], "despliegue/") // «ensayo.py encender»
					if mal == "" && (n != "" && !strings.Contains(string(guion), `"--`+n+`"`) || paso && !strings.Contains(string(guion), `"`+a+`"`)) {
						mal = fmt.Sprintf("%s no conoce «%s»", m[1], a)
					}
				}
			}
			if mal != "" {
				t.Errorf("%s:%d: %s\n    %s", donde, x.linea, mal, x.orden)
			}
		}
	}
	if total < 100 {
		t.Errorf("solo he encontrado %d órdenes en %d guías: ¿han cambiado de forma?", total, len(guias))
	}
}

// Quien tiene la tarjeta, instala el programa y sigue la guía, hoy no encuentra ninguna red. Mientras no la haya, cada guía para participar lo dice lo primero.
func TestMientrasNoHayRedLasGuiasLoDicen(t *testing.T) {
	if _, err := interpretarIncluida(redIncluida); err != errSinRed {
		t.Skip("este programa ya trae una red: quita de las guías «La red todavía no está abierta»")
	}
	for _, x := range []string{"ensenar", "montar-una-puerta", "poner-una-mesa", "contestar", "ser-arbitro", "otra-ia", "nacer-sin-dueno"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "docs", x+".md"))
		if err != nil || !strings.Contains(string(b[:min(len(b), 900)]), "La red todavía no está abierta") {
			t.Errorf("docs/%s.md no lo dice al principio: %v", x, err)
		}
	}
}
