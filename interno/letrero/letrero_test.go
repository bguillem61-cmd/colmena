package letrero

import (
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Los colores se escriben dos veces, aquí y en la web, porque esta hoja no depende de que la web esté. Son los mismos.
func TestMismosColoresQueLaWeb(t *testing.T) {
	b, err := os.ReadFile("../../web/src/estilo.css")
	if err != nil {
		t.Fatal(err)
	}
	colores := func(css, desde string) map[string]string {
		t.Helper()
		_, css, hay := strings.Cut(css, desde)
		if !hay {
			t.Fatalf("no encuentro %q", desde)
		}
		css, _, _ = strings.Cut(css, "}")
		m := map[string]string{}
		for _, x := range regexp.MustCompile(`(--[\w-]+): ([^;]+);`).FindAllStringSubmatch(css, -1) {
			m[x[1]] = x[2]
		}
		return m
	}
	for _, c := range [][2]string{{":root {", ":root {"}, {`:root[data-tema="oscuro"] {`, "(prefers-color-scheme: dark) {\n  :root {"}} {
		web, aqui := colores(string(b), c[0]), colores(string(estilo), c[1])
		if len(aqui) < 11 {
			t.Fatalf("faltan colores: %v", aqui)
		}
		for k, v := range aqui {
			if web[k] != v {
				t.Errorf("%s: aquí %s y en la web %s", k, v, web[k])
			}
		}
	}
}

func TestLetrero(t *testing.T) {
	w := httptest.NewRecorder()
	Letrero{Titulo: "Uno <b>", Frase: "Dos & tres.", Notas: []string{"Cuatro."}, Portada: true}.Escribir(w, 404)
	s := w.Body.String()
	for _, x := range []string{"<title>Uno &lt;b&gt;</title>", "<h1>Uno &lt;b&gt;</h1>", "<p>Dos &amp; tres.</p>", "<li>Cuatro.</li>", `<a href="/">`} {
		if !strings.Contains(s, x) {
			t.Errorf("falta %s en %s", x, s)
		}
	}
	// La política de seguridad no deja estilos ni guiones escritos en la página, ni nada de fuera.
	if m := regexp.MustCompile(`(?i)<style|<script|\s(style|on\w+)=|https?:|//`).FindString(s); m != "" || w.Code != 404 {
		t.Errorf("%d %q", w.Code, m)
	}
	if m := regexp.MustCompile(`https?:|url\("[^/]|@import`).FindString(string(estilo)); m != "" {
		t.Errorf("la hoja pide algo de fuera: %q", m)
	}
	w = httptest.NewRecorder()
	if !Estilo(w, httptest.NewRequest("GET", "/letrero.css", nil)) || w.Header().Get("Content-Type") != "text/css; charset=utf-8" || w.Body.Len() == 0 {
		t.Error("la hoja de estilo no sale")
	}
	if Estilo(httptest.NewRecorder(), httptest.NewRequest("GET", "/letras/letrero.css", nil)) {
		t.Error("solo es una dirección")
	}
}
