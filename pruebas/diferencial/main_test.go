package main

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Comparar dos calculadores solo dice algo si las épocas inventadas pasan de verdad por cada regla.
func TestPasaPorTodasLasReglas(t *testing.T) {
	n := 160
	if testing.Short() {
		n = 60
	}
	falta := map[string]bool{}
	for _, m := range []string{ // de por qué no cobra un recibo, y de lo que se ve en los resúmenes
		"ya contaba otro", "el árbitro repitió", "de la empresa", "fáciles de adivinar", "no le salió lo mismo", "otro trabajo de este ordenador", "repasó mal un trabajo de otra persona",
		"nadie llegó a comprobar ningún", "nueve veces", "lista de ejercicios", "otro modelo", "seguidas", "respuestas por tarea", "ejercicio que tocaba",
		"más trabajo del que cabe", "vacía", "de baja", "más tareas de las que", "por largo",
		"un recibo que cobra", "un repaso que cobra", "un repaso de un árbitro", "sin ningún árbitro", "seis puestos lo avalan", "seis puestos lo anulan", "arbitrado tras un cambio de manos",
		"cuentas perdidas", "con historia", "sin historia", "historia de nadie", "historia de una cuenta", "historia de dos",
		"abierta con gasto", "cerrada con gasto", "nadie trabaja", "menos del mínimo", "menos del mínimo con vales", "nada que repartir", "nada por crear",
		"cobran por enseñar y por lo demás", "solo se cobra por enseñar", "enseñar no llega", "sin carrera que pagar", "cobra por las dos cosas",
		"cobra lo hecho con dos modelos", "cobran dos trabajos a la vez", "un punto que vale otra cosa",
	} {
		falta[m] = true
	}
	hay := func(s string) {
		for m := range falta {
			if strings.Contains(s, m) {
				delete(falta, m)
			}
		}
	}
	for i := range n {
		c, k, finales := uno(1000 + i)
		dicen := map[string]map[int]bool{} // recibo y veredicto → puestos
		epoca := c.Red.Contratos.Genesis + int64(c.Epoca+1)*c.Red.Perfil.Epoca()
		for _, x := range finales {
			if d := x.O.Dictamen; d != nil && d.Puesto > 0 {
				if dicen[d.Recibo+d.Veredicto] == nil {
					dicen[d.Recibo+d.Veredicto] = map[int]bool{}
				}
				if dicen[d.Recibo+d.Veredicto][d.Puesto] = true; x.Ms > (epoca+libro.DiasEntrega*c.Red.Perfil.Dia)*1000 {
					hay("arbitrado tras un cambio de manos")
				}
			}
		}
		if c.Historia.Perdida {
			hay("cuentas perdidas")
		}
		campana := map[string]string{}
		for _, x := range finales {
			if x.O.Recibo != nil {
				campana[x.O.ID] = x.O.Recibo.Campana
			}
		}
		cobran := map[uint64]map[string]bool{} // primer turno de cada vigencia → las campañas que cobran algo
		for _, f := range k.Filas {
			if f.Tipo != tipos.TRecibo || f.Puntos == 0 {
				continue
			}
			var desde uint64
			for _, v := range c.Siguen {
				if v.Desde <= f.Turno {
					desde = v.Desde
				}
				for _, w := range v.Trabajos {
					if desde == v.Desde && w.SHACampana == campana[f.ID] && w.Factor != 1000 {
						hay("un punto que vale otra cosa")
					}
				}
			}
			if cobran[desde] == nil {
				cobran[desde] = map[string]bool{}
			}
			if cobran[desde][campana[f.ID]] = true; len(cobran[desde]) > 1 {
				hay("cobran dos trabajos a la vez")
			}
		}
		if len(cobran) > 1 {
			hay("cobra lo hecho con dos modelos")
		}
		for _, f := range k.Filas {
			if f.Tipo == tipos.TRecibo && f.Puntos > 0 && len(dicen[f.ID+libro.Bien]) >= tipos.Quorum {
				hay("seis puestos lo avalan")
			}
			if strings.Contains(f.PorQueCero, "el árbitro repitió") && len(dicen[f.ID+libro.Mal]) >= tipos.Quorum {
				hay("seis puestos lo anulan")
			}
			switch {
			case f.PorQueCero != "":
				hay(f.PorQueCero)
			case f.Tipo == tipos.TDictamen:
				hay("un repaso que cobra")
			default:
				hay("un recibo que cobra")
			}
		}
		if c.Historia.Ref == nil {
			hay("sin historia")
		} else {
			hay([]string{"historia de nadie", "historia de una cuenta", "historia de dos", "con historia"}[min(len(c.Historia.Puntos), 3)])
		}
		for _, o := range c.Objetos {
			var d tipos.Dictamen
			if _, err := sobre.AbrirEn(o.S, tipos.TDictamen, &d); o.T == tipos.TDictamen && err == nil && slices.Contains(c.Red.Arbitros, d.Nodo) {
				hay("un repaso de un árbitro")
			}
		}
		switch r := strings.Contains(c.Resumen, "\nr "); {
		case k.Presupuesto.Sign() == 0:
			hay("nada por crear")
		case !r:
			hay("nadie trabaja")
		case c.Motivo != "":
			hay(c.Motivo)
			if k.Nodos < c.Red.Perfil.MinNodosPago {
				hay("menos del mínimo")
				if len(c.Cargado) > 0 {
					hay("menos del mínimo con vales")
				}
			}
		case k.Uso.Sign() > 0:
			hay(map[bool]string{true: "abierta con gasto", false: "cerrada con gasto"}[c.Abierta])
		}
		if x := k.Ensenado; x != nil {
			enseñan, ambas := map[string]bool{}, false
			for _, y := range x.Cuentas {
				enseñan[sobre.Dir(y.Cuenta)] = true
			}
			deLoDemas := slices.ContainsFunc(k.Pagos, func(p libro.Pago) bool {
				ambas = ambas || p.Puntos > 0 && enseñan[sobre.Dir(p.Cuenta)]
				return p.Puntos > 0
			})
			switch paga := x.U.Sign() > 0; {
			case x.Carrera == "":
				hay("sin carrera que pagar")
			case !paga:
				hay("enseñar no llega")
			case deLoDemas:
				hay("cobran por enseñar y por lo demás")
			default:
				hay("solo se cobra por enseñar")
			}
			if x.U.Sign() > 0 && ambas {
				hay("cobra por las dos cosas")
			}
		}
		if c.Motivo == "" && !slices.ContainsFunc(c.Objetos, func(o objeto) bool { return o.T == tipos.TArbitraje }) {
			hay("sin ningún árbitro")
		}
		if r, err := libro.LeerResumen([]byte(c.Resumen)); err != nil || (r.Ref < 0) != (c.Historia.Ref == nil) {
			t.Fatalf("caso %d: %v", 1000+i, err)
		}
	}
	if len(falta) > 0 && !testing.Short() {
		t.Fatalf("en %d épocas no aparece nunca: %v", n, falta)
	}
	t.Logf("sin aparecer: %v", falta)
}

// Sin parte de enseñar, las cuentas son las de siempre, byte a byte. La huella está calculada con el programa de antes de que la hubiera
// (133cbab): si esta prueba falla, los puestos sin poner al día y los nuevos dejarían de llegar a la misma raíz.
func TestSinParteDeEnsenarNoCambiaNiUnByte(t *testing.T) {
	comoAntes = true
	defer func() { comoAntes = false }()
	h := sha256.New()
	for i := range 40 {
		c, _, _ := uno(5000 + i)
		fmt.Fprintf(h, "%s %s\n%s", c.Semilla, c.Raiz, c.Resumen)
	}
	if x := fmt.Sprintf("%x", h.Sum(nil)); x != "a468e798fced78281e5842fd50e3bd81179af1255a6ad079e5360ab11efc9ae5" {
		t.Fatalf("las cuentas sin parte de enseñar han cambiado: %s", x)
	}
}
