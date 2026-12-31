package premios_test

import (
	"crypto/ecdsa"
	"encoding/json"
	"strings"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
)

// Los ajustes de una carrera de verdad que se cuentan en su receta, y alguno que no, tal como los escribe el programa que la abre.
const (
	ajustesDeVerdad = `{"bits_bajada":8,"bits_subida":8,"cambiadas_max":0.08,"coseno_min":0.7,"deshacer":"si","ejercicios_base":16,"filtrar":"no","formato":"q4","imitar":"no","k_max":16.0,"kl":0.04,"kl_cada":4,"lr":0.0001,"max_fichas":2048,"notas_min":1.0,"objetivo":"escrita","objetivos":"todo","r":16,"recorte":1.0,"repasar":0.1,"repasar_cada":2,"repetir":"si","respuestas":8,"se_sale":3.0,"segundos":900,"tope_ficha":3.0}`
	relevoDeVerdad  = `{"azar":"drand","calla":30.0,"copia":10.0,"de_prueba":32,"desde":1,"espera_larga":300.0,"esperando":3,"final":3,"local":"no","margen":15.0,"nuevas":8,"por_red":2,"primera":"0x0000000000000000000000000000000000000001","repaso_plazo":8,"sin_repasar":1,"turno":10.0,"turno_repaso":2,"ventana":30}`
)

// Ataque: la receta la escribe quien presenta la aspirante. Si trajera la de unas carreras en las que no se repasa nada, o en las que se da por bueno cualquier trabajo, se cobraría por inventárselo; y si
// ganara el relevo, también en las de la IA de la red.
func TestQuienPresentaUnaNoEligeLasReglas(t *testing.T) {
	a := aspirantes.Dentro()[0]
	// una carrera que dice ser suya, con esos ajustes, y la aspirante cambiada para que su receta sea justo la de esa carrera
	con := func(cambia ...string) (premios.Conf, aspirantes.Aspirante) {
		aj, re := ajustesDeVerdad, relevoDeVerdad
		if len(cambia) > 0 {
			if !strings.Contains(aj+re, cambia[0]) {
				t.Fatal("la prueba no cambia nada:", cambia[0])
			}
			aj, re = strings.Replace(aj, cambia[0], cambia[1], 1), strings.Replace(re, cambia[0], cambia[1], 1)
		}
		conf := map[string]any{"ajustes": json.RawMessage(aj), "relevo": json.RawMessage(re), "manifiesto": sobre.ID([]byte(a.Manifiesto)), "banco": strings.Repeat("b", 64), "azar": "ab", "origen": "x", "formas": map[string]any{}}
		leer := func() premios.Conf {
			delete(conf, "id")
			conf["id"] = sobre.ID(falsa.Linea(conf))
			c, err := premios.LeerConf(falsa.Linea(conf))
			if err != nil {
				t.Fatal(cambia, err)
			}
			return c
		}
		ella := a
		ella.Receta = leer().Receta
		conf["aspirante"] = ella.ID()
		return leer(), ella
	}
	c, ella := con()
	if !c.EsDe(ella) {
		t.Fatal("una como las que abre el programa no vale: sus reglas son", c.Reglas)
	}
	otra, otroModelo := ella, c
	otra.Receta = strings.Repeat("c", 64)
	otroModelo.Manifiesto = strings.Repeat("c", 64)
	if c.EsDe(a) || c.EsDe(otra) || otroModelo.EsDe(ella) {
		t.Error("vale la de otra, o con otro modelo")
	}
	for _, x := range [][2]string{{`"r":16`, `"r":32`}, {`"max_fichas":2048`, `"max_fichas":1024`}, {`"lr":0.0001`, `"lr":0.0002`}, {`"segundos":900`, `"segundos":600`}} {
		if c, ella := con(x[0], x[1]); !c.EsDe(ella) {
			t.Errorf("no deja elegir %s", x[1])
		}
	}
	for _, x := range [][2]string{{`"coseno_min":0.7`, `"coseno_min":0.0`}, {`"repasar_cada":2`, `"repasar_cada":1000000000`}, {`"sin_repasar":1`, `"sin_repasar":999`}, {`"notas_min":1.0`, `"notas_min":0.0`},
		{`"cambiadas_max":0.08`, `"cambiadas_max":1.0`}, {`"margen":15.0`, `"margen":0.0`}, {`"local":"no"`, `"local":"si"`}, {`"azar":"drand"`, `"azar":"falso:x:1"`}, {`"respuestas":8`, `"respuestas":64`}, {`"repaso_plazo":8`, `"repaso_plazo":800`}} {
		if c, ella := con(x[0], x[1]); c.EsDe(ella) {
			t.Errorf("vale con %s", x[1])
		}
	}
}

// Ataque: quien abre una carrera escribe en ella que ha enseñado alguien con historia, para que pese como si fuera verdad. Su firma no se la puede inventar, ni copiar de otra carrera.
func TestQuienFirmoDeVerdad(t *testing.T) {
	ia := falsa.IA("una")
	abre, ana, luis := redfalsa.Clave("abre"), redfalsa.Clave("ana"), redfalsa.Clave("luis")
	otra := falsa.De(ia, t.TempDir(), "la de verdad", abre, "")
	firma := func(k *ecdsa.PrivateKey, para string) func(string) string {
		return func(id string) string {
			f, err := sobre.FirmarTexto(k, "rv1/enjambre/aporte\n"+id+"\n"+para)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
	}
	for que, x := range map[string]struct {
		firma func(string) string
		vale  bool
	}{"la suya": {nil, true}, "de quien abre": {firma(abre, "x"), false}, "la que hizo para otra carrera": {firma(ana, otra.ID), false}, "ninguna": {func(string) string { return "" }, false}} {
		c := falsa.De(ia, t.TempDir(), "la que mira la prueba", abre, "")
		c.Paso(1000, false, []falsa.Aporte{{Quien: ana, Fichas: 100, Por: luis, Firma: x.firma}})
		c.Paso(2000, false, []falsa.Aporte{{Quien: ana, Fichas: 100, Por: luis, Firma: x.firma}, {Quien: luis, Fichas: 50, Por: ana}})
		r, err := premios.Abrir(c.Dir, "")
		if err != nil {
			t.Fatal(err)
		}
		if d := r.Dichas(); d[redfalsa.Dir(ana)] == 0 || d[redfalsa.Dir(luis)] == 0 {
			t.Error("no se sabe lo que dice la mesa:", d)
		}
		if r.Firmo(redfalsa.Dir(ana)) != x.vale || !r.Firmo(redfalsa.Dir(luis)) || r.Firmo(redfalsa.Dir(abre)) {
			t.Errorf("con la firma de %s: %v", que, r.Firmo(redfalsa.Dir(ana)))
		}
	}
}
