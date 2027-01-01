package asiento

import (
	"strings"
	"testing"
	"time"
)

// Quien gana un puesto cuando quedan menos de cinco de los otros todavía no puede firmar nada, y puede pasar meses así: es lo que hay si la red se apaga y la levantan otras personas, una a una. Tiene que seguir dando
// señales de vida. Si no, a los 60 DIA se lo puede quitar cualquiera que haya cobrado una sola semana, con su servidor encendido.
func TestQuienEsperaALosDemasNoPierdeElPuesto(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos := b.nodos(3)
	desde, _ := b.r.Reglas.Turnos(0)
	b.turno(desde, nodos, 1)
	b.ocupar(2, "nueva")
	b.anunciar(2)
	for _, i := range []int{4, 5, 6, 7, 8} {
		b.apagado[i].Store(true)
	}
	dia := b.r.Red.Perfil.Dia
	for range 70 {
		b.reloj.mas(time.Duration(dia) * time.Second)
		b.pasos(1, 0)
	}
	if b.as[2].lista.Load() || !strings.Contains(string(js(b.as[2].Estado().Problemas)), "aún no puedo firmar") {
		t.Fatal("con tres de los otros no podía estar listo: la prueba no prueba nada")
	}
	l, err := b.mem.Asientos(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if n := (b.reloj.ahora().Unix() - l[2].Vivo) / dia; n > 60 {
		t.Fatalf("lleva %d DIA sin dar señales, con su programa encendido: cualquiera puede pedir su puesto", n)
	}
}
