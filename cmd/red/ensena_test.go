package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
	"colmena/interno/motor"
)

// Con una tarjeta de 16 GB no se puede enseñar a la IA grande y sí a la pequeña. «Este ordenador no puede enseñar» echaba a quien sí podía.
func TestConUnaTarjetaDe16DiceACualSi(t *testing.T) {
	equipo := func(gb int64) ensenar.Equipo {
		return ensenar.Equipo{SO: "linux", Arq: "amd64", Memoria: 32e9, Disco: 200e9, Controlador: 580, Tarjeta: motor.Grafica{Texto: "RTX", Total: gb << 30}}
	}
	var pequena aspirantes.Aspirante
	for _, a := range aspirantes.Dentro() {
		if a.Pide.Tarjeta == 16 {
			pequena = a
		}
	}
	if x := otraQueSi(equipo(16), ""); !strings.Contains(x, "A «"+pequena.Nombre+"»") || !strings.Contains(x, miOrden()+" ensena --a "+pequena.ID()[:8]) || !strings.Contains(x, "solo se cobra las semanas en que la supera") {
		t.Errorf("con 16 GB: %q", x)
	}
	justo := equipo(16)
	justo.Disco = 26e9 // con esto le sobra: la pequeña ocupa 2,7 GB
	if x := otraQueSi(justo, ""); x == "" {
		t.Error("con 26 GB libres en el disco también puede")
	}
	if x := otraQueSi(equipo(12), ""); x != "" {
		t.Errorf("con 12 GB no puede a ninguna: %q", x)
	}
	if x := laQuePideMenos(""); !strings.Contains(x, pequena.Nombre) || !strings.Contains(x, "una tarjeta de 16 GB y 16 GB de memoria") {
		t.Errorf("quien no tiene tarjeta tiene que saber que basta una de 16: %q", x)
	}
	if x := laQuePideMenos(pequena.ID()); x != "" {
		t.Errorf("si se pedía esa, no hay otra con menos: %q", x)
	}
	if x := otraQueSi(equipo(16), pequena.ID()); x != "" {
		t.Errorf("la que no puede no es otra: %q", x)
	}
}

// Lo que se baja depende de la IA: con la pequeña no son 27 GB.
func TestElAvisoDiceLoQueSeBajaDeVerdad(t *testing.T) {
	for bytes, dice := range map[int64]string{22_360_456_160: "baja unos 27 GB y ocupa unos 32 GB", 2_740_937_888: "baja unos 7 GB y ocupa unos 12 GB"} {
		if x := avisoDe(bytes); !strings.Contains(x, dice) {
			t.Errorf("%q: %s", dice, x)
		}
	}
}

// Quien prepara una IA de otra clase lo tiene que saber lo primero, antes de bajar 120 MB y de escribir nada.
func TestPrepararDiceLoPrimeroSiNoSabeEnsenarle(t *testing.T) {
	d := t.TempDir()
	ficha := func(origen string) string {
		f := filepath.Join(d, "modelo.json")
		if err := os.WriteFile(f, []byte(`{"v":1,"modelo":{"nombre":"Otra","origen":"`+origen+`"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	datos := filepath.Join(d, "datos")
	n, _, mal := ordenar(t, "aspirante", "preparar", "--manifiesto", ficha("https://huggingface.co/google/gemma-4-12b"), "--config", "no-hay", "--tareas", "no-hay", "--datos", datos)
	if n != salidaFallo || !strings.Contains(mal, "solo sabe enseñar a Qwen3.5-4B y a Qwen3.6-35B-A3B") || !strings.Contains(mal, "gemma-4-12b") {
		t.Errorf("%d %s", n, mal)
	}
	if _, err := os.Stat(datos); err == nil {
		t.Error("ya había empezado a prepararlo")
	}
	for _, o := range []string{"https://huggingface.co/Qwen/Qwen3.5-4B", "https://huggingface.co/Qwen/Qwen3.6-35B-A3B/"} {
		if err := sabeEnsenarle(ficha(o)); err != nil {
			t.Error(err)
		}
	}
	if err := sabeEnsenarle(ficha("")); err == nil || !strings.Contains(err.Error(), "no es la ficha de un modelo") {
		t.Error(err)
	}
}

// Mientras trabaja, la terminal solo escribe cuando cambian las cuentas. Parado porque la mesa no le da trabajo, las cuentas no cambian, y no decía nada.
func TestLaTerminalDiceSiNoLeDanTrabajo(t *testing.T) {
	var sale strings.Builder
	m, c := nuevoMarcador(&sale), &ensenar.Carrera{ID: "ab", Paso: 10, Aportes: 15, Dentro: 15}
	for _, e := range []ensenar.Estado{{Fase: ensenar.Aprendiendo, Carrera: c}, {Fase: ensenar.Esperando, Detalle: "a que se cierre el paso 10", Carrera: c}, {Fase: ensenar.Esperando, Detalle: "mesa", Carrera: c},
		{Fase: ensenar.Esperando, Detalle: "mesa", Carrera: c}, {Fase: ensenar.Escribiendo, Carrera: c}} {
		m.pon(e)
	}
	if l := strings.Split(strings.TrimSpace(sale.String()), "\n"); len(l) != 3 || !strings.Contains(l[1], "Esta mesa no me da trabajo") {
		t.Errorf("escribe %d líneas:\n%s", len(l), sale.String())
	}
}
