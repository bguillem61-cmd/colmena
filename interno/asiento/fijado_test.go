package asiento

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"colmena/interno/aspirantes"
	"colmena/interno/examenes"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
)

// Qué se examina se fija en Cuenta, con lo que se conocía entonces. Trampa: quien lleva la carrera la sigue enseñando después, con pasos que dicen ser de dentro de la semana, o enseña una entera que no había visto nadie y que va antes. Los nueve
// cambiaban de encargo cada vez, hasta el último día: los exámenes que había se olvidaban, y lo que se examinaba se había hecho sabiendo ya las preguntas. Se mira a las tres horas de fijarlo, a los nueve DIA y cuando ya no queda tiempo.
func TestDesdeQueSeFijaNoCambiaLoQueSeExamina(t *testing.T) {
	for _, otra := range []bool{false, true} {
		x := nuevaAula(t, nil)
		x.naceCon(map[string]int64{"a": 1000, "b": 1000, "c": 1000})
		p, suyas := x.porSitio(0), []string{"suya 1", "suya 2", "suya 3"}
		z, dia := examenes.PlazosDe(x.r.Red, 0), x.r.Red.Perfil.Dia
		buena := x.anda(x.abreEn("la buena", p[1], 0), true, 100, []string{"a", "b", "c"}, .05, .4, .98)
		vale, l := buena, []*falsa.Carrera{buena}
		mala := x.abreEn("la que va antes", p[0], .001)
		if !otra { // la conocen todos, y le irá poniendo pasos
			vale, l = x.anda(mala, false, 100, suyas, .05, .5), append(l, mala)
		}
		x.ensenan(l)
		miran := func(ahora int64, sabido ...int64) (n int) {
			x.reloj.en(ahora, 0)
			for range 2 {
				n = 0
				for _, a := range x.as {
					a.pasoEnsenar(t.Context())
					if e, err := a.ParaExaminar(t.Context(), 0, z.Abre, sabido...); err == nil && e != nil && e.Carrera == vale.ID && e.Apunte == vale.Ultimo() {
						n++
					} else if err != nil {
						t.Log(err)
					}
				}
			}
			return n
		}
		if n := miran(z.Cuenta - 1); n != 9 {
			t.Fatalf("antes de fijarlo lo dicen %d de los nueve", n)
		}
		era := vale.Ultimo()
		for i, ahora := range []int64{z.Cuenta + dia/8, z.Cuenta + 9*dia, z.Cierra + dia/10} {
			if otra && i == 0 {
				x.anda(mala, true, 100, suyas, .02, .5, .99)
				x.ensenan([]*falsa.Carrera{buena, mala})
			} else if !otra {
				mala.Paso(x.ms(0, .6+.05*float64(i)), false, x.hacen(100, suyas...))
			}
			x.reloj.en(ahora, 0)
			for j, a := range x.as {
				for range 2 {
					a.pasoEnsenar(t.Context())
				}
				if e, err := a.ParaExaminar(t.Context(), 0, z.Abre, z.Cuenta); err != nil || e == nil || e.Carrera != vale.ID || e.Apunte != era {
					t.Errorf("otra carrera %v: a los %d DIA de fijarlo, el puesto %d ya dice otra cosa: %+v %v", otra, (ahora-z.Cuenta)/dia, j+1, e, err)
				}
				if e, err := a.ParaExaminar(t.Context(), 0, z.Abre); err != nil || e == nil || e.Carrera == vale.ID && e.Apunte == era {
					t.Errorf("la prueba no prueba nada: sin fijarlo, el puesto %d no cambia: %+v %v", j+1, e, err)
				}
			}
		}
	}
}

// Lo mismo con una aspirante, que la presenta y la lleva cualquiera, sin puesto: si en Cuenta no la había enseñado, esa semana no se examina, diga lo que diga la fecha de sus pasos. Antes salía el azar de las preguntas, y ocho DIA después la
// examinaban los nueve.
func TestLaAspiranteQueSeEnsenaTardeNoSeExamina(t *testing.T) {
	ctx, ia, tarde := context.Background(), falsa.IA("la de siempre"), falsa.IA("la que llega tarde")
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, []aspirantes.Aspirante{ia, tarde}...))
	_, u := x.carrera("de la red", x.r.Puestos[0], 0, 100)
	_, suya := x.ponen(ia, "la de siempre", 0, map[string]int{"p": 100, "q": 100})
	x.todas(u, suya)
	z, dia := examenes.PlazosDe(x.r.Red, 0), x.r.Red.Perfil.Dia
	miran := func(ahora int64, sabido ...int64) map[string]int {
		x.reloj.en(ahora, 0)
		n := map[string]int{}
		for _, a := range x.as {
			for range 4 { // comprobar sus registros va aparte: se encarga al preguntar
				a.pasoEnsenar(ctx)
				a.ParaExaminarAspirantes(ctx, 0, z.Abre, sabido...)
				a.pasoAspirantes(ctx)
			}
			l, err := a.ParaExaminarAspirantes(ctx, 0, z.Abre, sabido...)
			if err != nil {
				t.Error(err)
			}
			for _, y := range l {
				n[y.Aspirante]++
			}
		}
		return n
	}
	if n := miran(z.Cuenta - dia/8); n[ia.ID()] != 9 || len(n) != 1 {
		t.Fatalf("antes de fijarlo dicen %v", n)
	}
	x.reloj.en(z.Cuenta+1, 0)
	_, nueva := x.ponen(tarde, "la que llega tarde", 0, map[string]int{"r": 900, "s": 900})
	x.todas(u, suya, nueva)
	for _, d := range []int64{1, 8} {
		if n := miran(z.Cuenta+d*dia, z.Cuenta); n[ia.ID()] != 9 || len(n) != 1 {
			t.Errorf("a los %d DIA de fijarlo dicen %v", d, n)
		}
	}
	if n := miran(z.Cuenta + 9*dia); n[tarde.ID()] != 9 {
		t.Errorf("la prueba no prueba nada: sin fijarlo dicen %v", n)
	}
}

// Cuando los puestos no coinciden, uno puede tener que comprobar lo que ha salido en otro. Con la misma carrera y el mismo paso sale lo mismo. Hasta un paso de antes también vale: el otro puede no conocer más. De otra semana, no; ni una que no abrió ningún puesto, ni una que
// aquí no está.
func TestSeCompruebaLoQueHaSalidoEnOtroPuesto(t *testing.T) {
	ctx, ia := t.Context(), falsa.IA("la de siempre")
	var x *aula
	x = nuevaAula(t, func(y *perfil.Perfil) { y.Ensenar.Receta = recetaDeSiempre(t) }, conAspirantes(&x, []aspirantes.Aspirante{ia}...))
	c, u := x.carrera("de la red", x.r.Puestos[0], 0, 100)
	deNadie, v := x.carrera("la que no abrió ningún puesto", x.alumno("nadie"), 0, 100)
	k, suya := x.ponen(ia, "la de siempre", 0, map[string]int{"p": 100, "q": 100})
	x.todas(u, v, suya)
	z := examenes.PlazosDe(x.r.Red, 0)
	x.reloj.en(z.Cuenta+1, 0)
	a := x.as[4]
	for range 4 {
		a.pasoEnsenar(ctx)
		a.ParaExaminarAspirantes(ctx, 0, z.Abre)
		a.pasoAspirantes(ctx)
	}
	quiero, err := a.ParaExaminar(ctx, 0, z.Abre)
	l, err2 := a.ParaExaminarAspirantes(ctx, 0, z.Abre)
	// Otro puesto que todavía no ha comprobado los registros de la aspirante no dice que no la haya: dice que le falta.
	lento := x.as[6]
	lento.pasoEnsenar(ctx)
	if n, pendientes, err := lento.AspirantesYPendientes(ctx, 0, z.Abre); err != nil || len(n) != 0 || !slices.Equal(pendientes, []string{ia.ID()}) {
		t.Errorf("sin haberla comprobado dice %v, y pendientes %v: %v", n, pendientes, err)
	}
	lento.pasoAspirantes(ctx)
	if n, pendientes, err := lento.AspirantesYPendientes(ctx, 0, z.Abre); err != nil || len(n) != 1 || len(pendientes) != 0 {
		t.Errorf("y después %v, y pendientes %v: %v", n, pendientes, err)
	}
	if err != nil || err2 != nil || quiero == nil || len(l) != 1 || quiero.Carrera != c.ID {
		t.Fatal(quiero, l, err, err2)
	}
	if e, err := a.Examinar(ctx, 0, z.Abre, quiero.Carrera, quiero.Apunte); err != nil || !reflect.DeepEqual(e, quiero) {
		t.Errorf("la que salió: %+v %v, y era %+v", e, err, quiero)
	}
	if e, err := a.ExaminarAspirante(ctx, 0, z.Abre, l[0].Aspirante, l[0].Carrera, l[0].Apunte); err != nil || !reflect.DeepEqual(*e, l[0]) {
		t.Errorf("la de la aspirante: %+v %v, y era %+v", e, err, l[0])
	}
	primero := func(c *falsa.Carrera) string {
		r, _ := a.c.Carreras.La(c.ID)
		for _, y := range r.Registros.Cadena {
			if y.Paso {
				return y.ID
			}
		}
		return ""
	}
	if e, err := a.Examinar(ctx, 0, z.Abre, c.ID, primero(c)); err != nil || e.Apunte == quiero.Apunte || e.Huella == quiero.Huella {
		t.Errorf("hasta un paso de antes: %+v %v", e, err)
	}
	for que, f := range map[string]func() error{
		"de otra semana":                   func() error { _, err := a.Examinar(ctx, 1, z.Abre, c.ID, c.Ultimo()); return err },
		"que no abrió ningún puesto":       func() error { _, err := a.Examinar(ctx, 0, z.Abre, deNadie.ID, deNadie.Ultimo()); return err },
		"que aquí no está":                 func() error { _, err := a.Examinar(ctx, 0, z.Abre, ia.ID(), c.Ultimo()); return err },
		"de una aspirante, como de la red": func() error { _, err := a.Examinar(ctx, 0, z.Abre, k.ID, k.Ultimo()); return err },
		"de la red, como de una aspirante": func() error {
			_, err := a.ExaminarAspirante(ctx, 0, z.Abre, ia.ID(), c.ID, c.Ultimo())
			return err
		},
	} {
		if f() == nil {
			t.Error("da por buena una ", que)
		}
	}
}
