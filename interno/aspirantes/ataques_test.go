package aspirantes

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"colmena/interno/sobre"
)

// Ataque: con dos servidores que se dicen puertas y cuentas nuevas, que son gratis, presentar sin parar las que hagan falta para que no quede en la lista ninguna de las de verdad que todavía no tiene quien le
// enseñe. Quien más ha traído es quien pierde el sitio.
func TestDosPuertasNoVacianLaLista(t *testing.T) {
	ahora := time.UnixMilli(1_800_000_000_000)
	g := &Guarda{Red: deRed("0x" + strings.Repeat("ab", 20)), Ahora: func() time.Time { return ahora }}
	g.Abrir()
	pon := func(i int, origen string) error {
		k := clave()
		p, err := Presentar(g.Red, otra(t, i), ahora, func(s string) (string, error) { return sobre.FirmarTexto(k, s) })
		if err == nil {
			_, err = g.Poner(p, origen)
		}
		return err
	}
	for i := range 5 { // las de verdad: cada una, de una persona
		if err := pon(i, fmt.Sprint("red ", i)); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 * maxGuardadas {
		ahora = ahora.Add(time.Second)
		pon(100+i, dePuerta+fmt.Sprint("de quien ataca ", i%2))
	}
	ahora = ahora.Add(time.Minute)
	if err := pon(5, "red 5"); err != nil { // y otra de verdad entra, aunque esté llena
		t.Error("no cabe una más:", err)
	}
	for i := range 6 {
		if _, hay := g.De(otra(t, i).ID()); !hay {
			t.Errorf("la %d ya no está", i)
		}
	}
	if n := len(g.Todas()); n != maxGuardadas {
		t.Errorf("hay %d", n)
	}
}

// Una a la que se enseña desde hace más de 28 días tiene que llegar a las puertas nuevas: sin su fichero, los puestos de esos servidores no podrían comprobar nada de lo suyo. Una que ya no usa nadie, no.
func TestLasQueSeUsanLleganALasPuertasNuevas(t *testing.T) {
	ahora := time.UnixMilli(1_800_000_000_000)
	red := deRed("0x" + strings.Repeat("ab", 20))
	usada, parada := otra(t, 1), otra(t, 2)
	vieja := &Guarda{Red: red, Ahora: func() time.Time { return ahora }, EnUso: func() []string { return []string{usada.ID()} }}
	vieja.Abrir()
	for i, a := range []Aspirante{usada, parada} {
		k := clave()
		p, err := Presentar(red, a, ahora, func(s string) (string, error) { return sobre.FirmarTexto(k, s) })
		if err != nil {
			t.Fatal(err)
		}
		if _, err := vieja.Poner(p, fmt.Sprint("red ", i)); err != nil {
			t.Fatal(err)
		}
	}
	for range 40 {
		ahora = ahora.Add(dia)
		vieja.mu.Lock()
		vieja.limpiar(ahora)
		vieja.mu.Unlock()
	}
	l := vieja.Ver().Aspirantes
	if len(l) != 1 || l[0].ID != usada.ID() {
		t.Fatalf("la puerta de siempre tiene %d", len(l))
	}
	nueva := &Guarda{Red: red, Ahora: func() time.Time { return ahora }}
	nueva.Abrir()
	if err := nueva.copia(l[0], usada.Fichero(), dePuerta+"la de siempre"); err != nil {
		t.Fatal("no la admite:", err)
	}
	// Y no se queda para siempre: si aquí nadie la usa, se olvida a los 28 días.
	for range olvido {
		ahora = ahora.Add(dia)
	}
	nueva.mu.Lock()
	nueva.limpiar(ahora)
	nueva.mu.Unlock()
	if len(nueva.Todas()) != 0 {
		t.Error("no la olvida nunca")
	}
	// Dicen que se usó hace 28 días o más, o en el futuro.
	x := l[0]
	for _, ms := range []int64{0, ahora.Add(-olvido * dia).UnixMilli(), ahora.Add(time.Hour).UnixMilli()} {
		if x.Usada = ms; nueva.copia(x, usada.Fichero(), dePuerta+"otra") == nil {
			t.Errorf("la admite con %d", ms)
		}
	}
}
