package cifrado

import (
	"bytes"
	"testing"
)

func TestIdaYVuelta(t *testing.T) {
	k, _ := NuevaClave()
	enc, ct, exp, err := Cerrar(k.PublicKey().Bytes(), "id1", []byte("¿Qué hora es en Vic?"))
	if err != nil {
		t.Fatal(err)
	}
	txt, exp2, err := Abrir(k, "id1", enc, ct)
	if err != nil || string(txt) != "¿Qué hora es en Vic?" {
		t.Fatal(err, string(txt))
	}
	if _, _, err := Abrir(k, "id2", enc, ct); err == nil {
		t.Fatal("otra pregunta no debe abrirla")
	}
	o, _ := NuevaClave()
	if _, _, err := Abrir(o, "id1", enc, ct); err == nil {
		t.Fatal("otro equipo no debe abrirla")
	}
	sal, _ := NuevaSal()
	a, _ := NuevoFlujo(exp2, "id1", sal)
	b, _ := NuevoFlujo(exp, "id1", sal)
	var todo []byte
	var cs [][]byte
	for i, s := range []string{"Son ", "las ", "cinco."} {
		c, _ := a.Cerrar([]byte(s), i == 2)
		cs = append(cs, c)
	}
	if _, err := b.Abrir(cs[1], false); err == nil {
		t.Fatal("fuera de orden")
	}
	for i, c := range cs {
		p, err := b.Abrir(c, i == 2)
		if err != nil {
			t.Fatal(err)
		}
		todo = append(todo, p...)
	}
	if !bytes.Equal(todo, []byte("Son las cinco.")) {
		t.Fatal(string(todo))
	}
	if _, err := a.Cerrar([]byte("más"), false); err == nil {
		t.Fatal("no se puede seguir tras terminar")
	}
}
