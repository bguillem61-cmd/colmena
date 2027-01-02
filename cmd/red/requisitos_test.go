package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
	"colmena/interno/motor"
	"colmena/interno/tipos"
)

// Lo que hace falta salía distinto en la página, en el README y en los papeles de los instaladores. Ahora sale de un fichero, y aquí se mira que diga lo que pide el programa y que los papeles digan lo mismo.
func TestLosRequisitosSonLosDelPrograma(t *testing.T) {
	type pide struct{ Memoria, Tarjeta, O_tarjeta, Disco float64 }
	var q struct {
		Sistemas struct{ Mac, Linux string }
		Ias      []struct {
			Manifiesto, Nombre string
			Baja               float64
			Usar, Ensenar      pide
		}
		Ensenar struct{ Controlador int }
	}
	lee := func(ruta string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", ruta))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if err := json.Unmarshal([]byte(lee("spec/requisitos.json")), &q); err != nil || len(q.Ias) != 2 {
		t.Fatal(err, len(q.Ias))
	}
	de := func(gb float64) uint64 { return uint64(gb * 0.97e9) } // un ordenador ve siempre algo menos de lo que pone en la caja
	for _, x := range q.Ias {
		var man tipos.Manifiesto
		if err := json.Unmarshal([]byte(lee("spec/manifiestos/"+x.Manifiesto)), &man); err != nil {
			t.Fatal(err)
		}
		if math.Round(float64(man.Modelo.Bytes)/1e8)/10 != x.Baja || math.Ceil(float64(man.Modelo.Bytes+1<<30)/1e9) != x.Usar.Disco {
			t.Errorf("%s: baja %v y deja %v, y su fichero son %d bytes", x.Nombre, x.Baja, x.Usar.Disco, man.Modelo.Bytes)
		}
		// Examinarla y contestar: con esa memoria puede, y con la mitad, no. O con una tarjeta, aunque tenga poca memoria.
		con := func(memoria float64, tarjeta int64) error {
			e := motor.Equipo{SO: "linux", Arq: "amd64", RAM: de(memoria)}
			if tarjeta > 0 {
				e.Graficas = []motor.Grafica{{ID: "Vulkan0", Clase: "vulkan-nvidia", Total: tarjeta<<30 - 8<<20, Libre: tarjeta<<30 - 300<<20}}
			}
			return e.Apto(man)
		}
		if con(x.Usar.Memoria, 0) != nil || con(x.Usar.Memoria/2, 0) == nil {
			t.Errorf("%s: no es verdad que pida %v GB de memoria: %v, %v", x.Nombre, x.Usar.Memoria, con(x.Usar.Memoria, 0), con(x.Usar.Memoria/2, 0))
		}
		if x.Usar.O_tarjeta > 0 && con(8, int64(x.Usar.O_tarjeta)) != nil {
			t.Errorf("%s: con una tarjeta de %v GB tampoco puede: %v", x.Nombre, x.Usar.O_tarjeta, con(8, int64(x.Usar.O_tarjeta)))
		}
		// Enseñarle: con lo que dice, sí; con algo menos de cualquiera de las cosas, no.
		suya := aspirantes.Pide{Modelo: man.Modelo.Bytes}
		for _, a := range aspirantes.Dentro() {
			if a.Nombre == x.Nombre {
				suya = a.Pide
			}
		}
		ensena := func(tarjeta, memoria, disco float64, controlador int) bool {
			return ensenar.Equipo{SO: "linux", Arq: "amd64", Memoria: de(memoria), Disco: uint64(disco * 1e9), Controlador: controlador,
				Tarjeta: motor.Grafica{Texto: "RTX", Total: int64(tarjeta)<<30 - 8<<20}}.Puede(suya).Puede
		}
		n, c := x.Ensenar, q.Ensenar.Controlador
		if !ensena(n.Tarjeta, n.Memoria, n.Disco+.5, c) || ensena(n.Tarjeta-4, n.Memoria, n.Disco+1, c) || ensena(n.Tarjeta, n.Memoria*3/4, n.Disco+1, c) || ensena(n.Tarjeta, n.Memoria, n.Disco-1, c) || ensena(n.Tarjeta, n.Memoria, n.Disco+1, c-1) {
			t.Errorf("%s: para enseñarle no hace falta eso: %+v", x.Nombre, n)
		}
	}
	// Y los papeles dicen lo mismo.
	p, g := q.Ias[0], q.Ias[1]
	examinar := fmt.Sprintf("%.0f GB de memoria o una tarjeta gráfica de %.0f", g.Usar.Memoria, g.Usar.O_tarjeta)
	tarjetas := fmt.Sprintf("de %.0f GB para la grande y de %.0f para la pequeña", g.Ensenar.Tarjeta, p.Ensenar.Tarjeta)
	discos := fmt.Sprintf("%.0f GB libres para la grande y %.0f para la pequeña", g.Ensenar.Disco, p.Ensenar.Disco)
	fila := func(x pide) string {
		return fmt.Sprintf("| %.0f GB | %.0f GB | %.0f GB |", x.Tarjeta, x.Memoria, x.Disco)
	}
	mac, linux := "macOS 13.3", "2022 o posterior"
	for papel, dice := range map[string][]string{
		"README.md":                      {examinar, tarjetas, discos, mac, linux},
		"docs/ensenar.md":                {fila(g.Ensenar), fila(p.Ensenar)},
		"instaladores/PUBLICACION.md":    {examinar, tarjetas, discos, mac, linux},
		"instaladores/linux/LEEME.txt":   {examinar, tarjetas, discos, linux},
		"instaladores/windows/LEEME.txt": {examinar},
		"instaladores/macos/LEEME.txt":   {examinar, mac},
	} {
		texto := strings.Join(strings.Fields(lee(papel)), " ")
		for _, x := range dice {
			if !strings.Contains(texto, x) {
				t.Errorf("%s no dice «%s»", papel, x)
			}
		}
	}
	if !strings.Contains(lee("instaladores/macos/Info.plist"), "<string>13.3</string>") || !strings.Contains(q.Sistemas.Mac, mac) || !strings.Contains(q.Sistemas.Linux, linux) {
		t.Error("el Mac o el Linux que piden no son esos")
	}
}
