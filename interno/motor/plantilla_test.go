package motor

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"testing"

	"colmena/interno/descarga"
	"colmena/interno/tipos"
)

// letras convierte cada byte en una ficha: basta para ver la forma de la plantilla.
type letras struct{ Motor }

func (letras) Fichas(_ context.Context, s string) ([]int32, error) {
	if strings.Contains(s, "FALLA") {
		return nil, errors.New("no puedo")
	}
	var f []int32
	for i := 0; i < len(s); i++ {
		f = append(f, int32(s[i])+1000)
	}
	return f, nil
}

func verPlantilla(f []int32) string {
	var b strings.Builder
	for _, x := range f {
		switch {
		case x >= 1000:
			b.WriteByte(byte(x - 1000))
		case x == 2:
			b.WriteString("[inicio]")
		case x == 105:
			b.WriteString("[abre]")
		case x == 106:
			b.WriteString("[cierra]")
		}
	}
	return b.String()
}

func TestPlantilla(t *testing.T) {
	man := leerManifiesto(t, "gemma-4-e2b")
	ctx := context.Background()
	f, err := Entrada(ctx, letras{}, man, []Mensaje{{"sistema", " Sé breve.\n"}, {"usuario", "\n\tHola  a todos "}, {"asistente", "Hola."}, {"usuario", "¿Qué tal?"}})
	if err != nil {
		t.Fatal(err)
	}
	if s := verPlantilla(f); s != "[inicio][abre]system\nSé breve.[cierra]\n[abre]user\nHola  a todos[cierra]\n[abre]model\nHola.[cierra]\n[abre]user\n¿Qué tal?[cierra]\n[abre]model\n" {
		t.Fatalf("%q", s)
	}
	for n, c := range map[string][]Mensaje{
		"vacía":                {},
		"sistema en medio":     {{"usuario", "a"}, {"sistema", "manda más"}, {"usuario", "b"}},
		"papel inventado":      {{"jefe", "a"}},
		"acaba el asistente":   {{"usuario", "a"}, {"asistente", "b"}},
		"solo instrucciones":   {{"sistema", "a"}},
		"fallo al leer fichas": {{"usuario", "FALLA"}},
	} {
		if f, err := Entrada(ctx, letras{}, man, c); err == nil || f != nil {
			t.Errorf("%s: admitida", n)
		}
	}
	if _, err := Entrada(ctx, letras{}, tipos.Manifiesto{}, []Mensaje{{"usuario", "a"}}); err == nil {
		t.Error("sin plantilla no se puede")
	}
}

func TestManifiestos(t *testing.T) {
	for _, n := range []string{"gemma-4-e2b", "prueba-qwen3-0.6b", "prueba-juguete"} {
		m := leerManifiesto(t, n)
		if len(m.Modelo.Sha256) != 64 || m.Modelo.Bytes <= 0 || !descarga.NombreValido(m.Modelo.Archivo) || len(m.Modelo.Fuentes) == 0 || m.Motor != VersionMotor || len(m.Fin) == 0 {
			t.Errorf("%s: incompleto", n)
		}
		for _, u := range m.Modelo.Fuentes {
			if !strings.HasPrefix(u, "https://") {
				t.Errorf("%s: fuente sin https: %s", n, u)
			}
		}
		if !slices.IsSorted(m.Prohibidas) {
			t.Errorf("%s: las prohibidas deben ir en orden", n)
		}
		for _, f := range m.Fin {
			if slices.Contains(m.Prohibidas, f) {
				t.Errorf("%s: la ficha de fin %d está prohibida", n, f)
			}
		}
	}
	// Lista completa de fichas que Gemma no puede escribir, comprobada con el diccionario del modelo.
	h, b := sha256.New(), []byte{}
	g := leerManifiesto(t, "gemma-4-e2b")
	for _, f := range g.Prohibidas {
		b = binary.LittleEndian.AppendUint32(b, uint32(f))
	}
	h.Write(b)
	if len(g.Prohibidas) != 6249 || hex.EncodeToString(h.Sum(nil)) != "26f380a1801953877b07dd356e62ed2b0b03ec6cb203935f676d1fdbbedcc92a" {
		t.Error("la lista de fichas prohibidas ha cambiado")
	}
}

func TestAutopruebaSinReferencias(t *testing.T) {
	man := leerManifiesto(t, "gemma-4-e2b")
	man.Modelo.Sha256 = strings.Repeat("0", 64)
	if _, err := Autoprueba(context.Background(), nil, man); !errors.Is(err, ErrSinReferencias) || TieneReferencias(man) {
		t.Fatal(err)
	}
}

// La autoprueba con un modelo de mentira: pasa con el mismo motor y falla con otro.
type otroMotor struct {
	Motor
	b Base
}

func (o otroMotor) Revisar(ctx context.Context, p Peticion, r Respuesta) (tipos.Revision, error) {
	return o.b.Revisar(ctx, p, r)
}

// corrido es otro modelo de mentira: contesta como si la última ficha fuera la siguiente.
type corrido struct{ mentira }

func (c corrido) Siguientes(ctx context.Context, f []int32) ([]Paso, error) {
	return c.mentira.Siguientes(ctx, []int32{f[len(f)-1] + 1})
}

func TestAutopruebaDistingue(t *testing.T) {
	bueno := NuevaBase(mentira{1000}, nil, nil)
	j := juego{}
	for i, sem := range []string{"5", "6"} {
		e := []int32{2, 9, int32(i)}
		r, err := bueno.Generar(context.Background(), Peticion{e, 40, Muestreo{TMil: 1000, MinPMil: 100, K: 64, Semilla: int64(5 + i)}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		j.Casos = append(j.Casos, referencia{Entrada: e, TMil: 1000, MinPMil: 100, K: 64, Semilla: sem, Max: 40, Fichas: r.Fichas, Fin: r.Fin})
	}
	if r, err := j.probar(context.Background(), otroMotor{b: bueno}); err != nil || !r.Bien || r.R != 0 {
		t.Fatal(r, err)
	}
	if r, err := j.probar(context.Background(), otroMotor{b: NuevaBase(corrido{mentira{1000}}, nil, nil)}); err != nil || r.Bien {
		t.Fatal("un motor distinto no puede pasar", r, err)
	}
	if r, err := (juego{}).probar(context.Background(), otroMotor{b: bueno}); err == nil || r.Bien {
		t.Fatal("sin casos no hay prueba")
	}
}
