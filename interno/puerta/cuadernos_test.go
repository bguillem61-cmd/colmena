//go:build pruebas

package puerta

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"colmena/interno/cuadernos"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
)

func de(semana uint32, carrera, texto string) (cuadernos.Cuaderno, []byte) {
	return cuadernos.Cuaderno{Semana: semana, Carrera: strings.Repeat(carrera, 64), Modelo: "de prueba", Sha256: sobre.ID([]byte(texto)), Soluciones: 1, Ejercicios: 1}, []byte(texto)
}

// Tres puertas tienen el cuaderno de una carrera, y una lo da cambiado. Quien lo baja, sea una persona u otra puerta, se queda con el de verdad: su nombre es el sha256 de lo que dice.
func TestUnCuadernoCambiadoNoCuela(t *testing.T) {
	red := falsos.NuevaRed(1, 200, 2, 20)
	ctx, h := context.Background(), enlace.NuevoHTTP(true)
	c, b := de(3, "a", `{"id":"x","respuesta":"buena"}`+"\n")
	var puertas []string
	var carpetas []string
	for range 2 {
		d := t.TempDir()
		x := montar(t, red, func(k *Config) { k.Cuadernos, k.Semana = d, func() uint32 { return 4 } })
		if err := x.p.Cuadernos().Poner(c, b, true); err != nil {
			t.Fatal(err)
		}
		puertas, carpetas = append(puertas, x.s.URL), append(carpetas, d)
	}
	if err := os.WriteFile(filepath.Join(carpetas[0], c.Sha256+".jsonl.gz"), enlace.Comprimir([]byte(`{"id":"x","respuesta":"mala!"}`+"\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := cuadernos.Bajar(ctx, h, puertas[:1], c.Sha256); err == nil || !strings.Contains(err.Error(), "ha cambiado") {
		t.Errorf("cuela el cambiado: %v", err)
	}
	if x, err := cuadernos.Bajar(ctx, h, puertas, c.Sha256); err != nil || string(x) != string(b) {
		t.Errorf("no llega el de verdad: %q %v", x, err)
	}
	if l := cuadernos.De(ctx, h, puertas); len(l) != 1 || len(l[0].En) != 2 || l[0].Semana != 3 || l[0].Bytes != int64(len(b)) {
		t.Errorf("%+v", l)
	}
	// Una puerta que se inventa la lista: nada de lo que diga puede tirar el programa, ni hacer que se bajen cientos.
	falsa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l := cuadernos.Respuesta{Cuadernos: []cuadernos.Cuaderno{{Sha256: "x"}, {Sha256: "../../../etc", Carrera: strings.Repeat("a", 64), Bytes: 1, Soluciones: 1}}}
		for i := range 900 {
			y, _ := de(4, "e", fmt.Sprint(i))
			y.Bytes = cuadernos.MaxFichero
			l.Cuadernos = append(l.Cuadernos, y)
		}
		_ = json.NewEncoder(w).Encode(l)
	}))
	defer falsa.Close()
	if l := cuadernos.De(ctx, h, append(puertas, falsa.URL)); len(l) > 20 || !slices.ContainsFunc(l, func(v cuadernos.Visto) bool { return v.Sha256 == c.Sha256 }) {
		t.Errorf("se fía de una lista inventada: %d", len(l))
	}
	d := t.TempDir()
	otra := &cuadernos.Guarda{Dir: d, HTTP: h, Puertas: func() []string { return puertas }, Hoy: func() uint32 { return 4 }, Registro: slog.New(slog.DiscardHandler)}
	if err := otra.Abrir(); err != nil {
		t.Fatal(err)
	}
	if n := otra.Copiar(ctx); n != 1 {
		t.Errorf("copia %d", n)
	}
	if x, hay := otra.Fichero(c.Sha256); !hay || string(x) != string(b) {
		t.Errorf("no copia el de verdad: %q", x)
	}
	// Al volver a encenderse siguen ahí. De una carrera que se ha comprobado aquí no se admite el de otro, y de una semana que no ha llegado, ninguno.
	otra = &cuadernos.Guarda{Dir: d, HTTP: h, Hoy: func() uint32 { return 4 }, Registro: slog.New(slog.DiscardHandler)}
	if err := otra.Abrir(); err != nil || len(otra.Todos()) != 1 {
		t.Fatal(otra.Todos(), err)
	}
	mio, suyo := "lo que sale aquí\n", "lo que dice otro\n"
	c1, b1 := de(4, "b", mio)
	c2, b2 := de(4, "b", suyo)
	if err := otra.Poner(c2, b2, false); err != nil || len(otra.Todos()) != 2 {
		t.Error(err, otra.Todos())
	}
	if err := otra.Poner(c1, b1, true); err != nil {
		t.Error(err)
	}
	_ = otra.Poner(c2, b2, false)
	if l := otra.Todos(); len(l) != 2 || l[0].Sha256 != c1.Sha256 {
		t.Errorf("no se queda con el suyo: %+v", l)
	}
	if c3, b3 := de(5, "c", "del futuro\n"); otra.Poner(c3, b3, false) == nil {
		t.Error("admite uno de una semana que no ha llegado")
	}
	if c4, _ := de(4, "d", "otra cosa\n"); otra.Poner(c4, []byte("y esto no es\n"), false) == nil {
		t.Error("admite uno que no es el que dice")
	}
}
