package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// La ayuda va en tres grupos. Una orden nueva tiene que ir en el suyo: si se olvida, sale al final, entre las que no son para la gente.
func TestLaAyudaVaPorGrupos(t *testing.T) {
	de := map[string]int{}
	for _, g := range grupos {
		for _, k := range g.ordenes {
			if _, hay := ordenes[k]; !hay {
				t.Errorf("la ayuda nombra «%s», que no existe", k)
			}
			de[k]++
		}
	}
	nuestras := []string{"claves", "cuidador", "desplegar", "diagnostico", "espera", "firmar-orden", "limites", "repartir-comision", "simular"} // «limites» es de otra prueba
	for k := range ordenes {
		if n := de[k]; n > 1 || n == 0 && !slices.Contains(nuestras, k) || n == 1 && slices.Contains(nuestras, k) {
			t.Errorf("«%s» está en %d grupos", k, n)
		}
	}
	n, sal, _ := ordenar(t, "ayuda")
	a, b, c := strings.Index(sal, "Para usar la IA"), strings.Index(sal, "Para llevar un servidor"), strings.Index(sal, "Para quien hace el programa")
	if n != salidaBien || a < 0 || !(a < strings.Index(sal, "\n  ensena ") && strings.Index(sal, "\n  ensena ") < b && b < strings.Index(sal, "\n  servicio ") && strings.Index(sal, "\n  servicio ") < c && c < strings.Index(sal, "\n  desplegar ")) {
		t.Errorf("%d %s", n, sal)
	}
}

func TestUnaOrdenSeEntiendeAunqueNoSeEscribaIgual(t *testing.T) {
	for s, es := range map[string]string{"enseña": "ensena", "ENSEÑA": "ensena", "Árbitro": "arbitro", "servidor": "servidor"} {
		if n, hay := comoOrden(s); !hay || n != es {
			t.Errorf("%s: %q %v", s, n, hay)
		}
	}
	for s, parecida := range map[string]string{"servidr": "servidor", "ensenar": "ensena", "carteras": "cartera", "bailar": "", "x": ""} {
		if n, hay := comoOrden(s); hay || n != parecida {
			t.Errorf("%s: %q %v", s, n, hay)
		}
	}
	if n, _, mal := ordenar(t, "servidr"); n != salidaUso || !strings.Contains(mal, "no conozco la orden «servidr»") || !strings.Contains(mal, miOrden()+" servidor»?") {
		t.Errorf("%d %s", n, mal)
	}
	if n, sal, _ := ordenar(t, "enseña", "--help"); n != salidaBien || !strings.Contains(sal, miOrden()+" ensena [opciones]") {
		t.Errorf("%d %s", n, sal)
	}
}

// Quien copia una orden de la pantalla tiene que poder pegarla: con el paquete .deb no hay ninguna «red», y en una carpeta es ./red.
func TestUnaOrdenEscritaEnUnaFraseLlevaElNombreDeAqui(t *testing.T) {
	antes := os.Args[0]
	defer func() { os.Args[0] = antes }()
	os.Args[0] = "./red"
	deAqui := func(s string) string { return strings.ReplaceAll(s, "./red", miOrden()) } // en Windows, .\red.exe
	for s, es := range map[string]string{
		"Para lo primero, «red nodo». Para lo segundo, «red mesa».": "Para lo primero, «./red nodo». Para lo segundo, «./red mesa».",
		"Para presentarla: red aspirante presentar asp.json":        "Para presentarla: ./red aspirante presentar asp.json",
		"Uso: red silla ORDEN [opciones]\n     red silla ver\n":     "Uso: ./red silla ORDEN [opciones]\n     ./red silla ver\n",
		"red responsables ver, red responsables elegir 2":           "red responsables ver, ./red responsables elegir 2",
		"  sudo red servicio poner mesa":                            "  sudo ./red servicio poner mesa",
		"si la moneda ya está abierta (red moneda ver)":             "si la moneda ya está abierta (./red moneda ver)",
		// esto no son órdenes
		"Quien está en la red contesta a las personas de la red": "Quien está en la red contesta a las personas de la red",
		"esta red: red cerrada":                                  "esta red: red cerrada",
		"con --red red.json":                                     "con --red red.json",
	} {
		if x := conMiOrden(s); x != deAqui(es) {
			t.Errorf("%q", x)
		}
	}
	if _, sal, _ := ordenar(t, "silla", "--help"); !strings.Contains(sal, deAqui("Uso: ./red silla ORDEN")) {
		t.Error(sal)
	}
	if _, _, mal := ordenar(t, "aspirante", "presentar"); !strings.Contains(mal, deAqui(": ./red aspirante presentar asp.json")) {
		t.Error(mal)
	}
	if _, sal, _ := ordenar(t, "nodo", "--help"); !strings.HasPrefix(sal, deAqui("Uso: ./red nodo [opciones]")) {
		t.Error(sal[:min(len(sal), 90)])
	}
}
