package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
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
		"la abrió uno de los nueve", "la abrió quien ya no ocupaba ningún puesto, o todavía no", "la abrió quien llegó después que otro al mismo puesto",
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
			if y := c.Ensenanza; x.Carrera != "" && x.Puesto > 0 {
				hay("la abrió uno de los nueve")
				if slices.ContainsFunc(c.Sillas[9:], func(z cambio) bool { return z.Quien == y.Abrio.Quien && z.Silla == x.Puesto-1 }) {
					hay("la abrió quien llegó después que otro al mismo puesto")
				}
			} else if x.Carrera != "" && slices.ContainsFunc(c.Sillas, func(z cambio) bool { return z.Quien == y.Abrio.Quien }) {
				hay("la abrió quien ya no ocupaba ningún puesto, o todavía no")
			}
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

// Algunas redes nacen con la historia de quienes ya trabajaban antes: en ellas cobra quien repasa, desde la primera semana, y sin que haya nada pagado.
func TestNacenConHistoria(t *testing.T) {
	nacen, cobran := 0, 0
	for i := range 120 {
		c, k, _ := uno(1000 + i)
		r, err := libro.LeerResumen(k.Resumen)
		if err != nil || r.Inicial != c.Historia.Inicial || r.Inicial != strings.Contains(strings.SplitN(c.Resumen, "\n", 2)[0], " ref=h") {
			t.Fatalf("%v %+v", err, r)
		}
		if r.Inicial {
			nacen++
			cobran += min(1, r.Repasos)
		}
	}
	if nacen < 10 || cobran < 3 {
		t.Fatalf("de 120 redes, %d nacen con historia, y en %d cobra algún repaso", nacen, cobran)
	}
}

// Con aspirantes, en épocas de todo tipo: los pagos suman justo lo que se crea, no se pasa de lo que hay para enseñar, y las líneas de lo demás son, una a una, las de las mismas épocas sin ellas.
func TestLasAspirantesNoCambianLoDeLosDemas(t *testing.T) {
	defer func() { comoSinAspirantes = false }()
	lineas := func(s, letras string) (r string) {
		for _, l := range strings.Split(s, "\n") {
			if len(l) > 2 && l[1] == ' ' && strings.Contains(letras, l[:1]) {
				r += l + "\n"
			}
		}
		return r
	}
	cobran, solas, juntas := 0, 0, 0
	for i := range 300 {
		comoSinAspirantes = true
		_, sin, _ := uno(9000 + i)
		comoSinAspirantes = false
		c, k, _ := uno(9000 + i)
		// Si sin ella no había bastantes cuentas para pagar, la semana se cerraba en blanco, sin apuntar lo gastado (c). Con ella se cierra de verdad, y se apunta.
		letras := "rdcne"
		if sin.Motivo != "" {
			letras = "rdne"
		}
		if lineas(c.Resumen, letras) != lineas(string(sin.Resumen), letras) {
			t.Fatalf("%s: cambian las líneas de los demás", c.Semilla)
		}
		x := k.Aspirante
		if x == nil {
			if c.Resumen != string(sin.Resumen) {
				t.Fatalf("%s: no cobra ninguna y las cuentas cambian", c.Semilla)
			}
			continue
		}
		cobran++
		s, err := libro.LeerResumen([]byte(c.Resumen))
		if err != nil || s.Aspirante == nil || s.Aspirante.U.Cmp(x.U) != 0 || "0x"+hex.EncodeToString(k.Raiz[:]) != c.Raiz || s.Raiz() != k.Raiz {
			t.Fatalf("%s: no se lee lo que se ha escrito: %v", c.Semilla, err)
		}
		suma, antes := new(big.Int), map[common.Address]*big.Int{}
		for _, p := range sin.Pagos {
			antes[p.Cuenta] = p.Nuevas
		}
		for _, p := range k.Pagos {
			suma.Add(suma, p.Nuevas)
			if a := antes[p.Cuenta]; sin.Motivo == "" && a != nil && p.Nuevas.Cmp(a) < 0 {
				t.Errorf("%s: %s cobra menos", c.Semilla, p.Cuenta)
			}
		}
		if suma.Cmp(new(big.Int).Mul(k.Unidades, big.NewInt(17))) != 0 {
			t.Errorf("%s: los pagos no suman", c.Semilla)
		}
		tope := new(big.Int).Mul(k.Presupuesto, big.NewInt(c.Red.Perfil.Ensenar.Parte))
		if new(big.Int).Mul(new(big.Int).Add(k.Ensenado.U, x.U), big.NewInt(1000)).Cmp(tope) > 0 {
			t.Errorf("%s: entre las dos se crea más de lo que hay para enseñar", c.Semilla)
		}
		if sin.Motivo != "" {
			solas++
		}
		if k.Ensenado.U.Sign() > 0 {
			juntas++
		}
	}
	if cobran < 40 || solas < 3 || juntas < 20 {
		t.Errorf("la prueba apenas mira nada: cobran %d, %d sin nadie más y %d junto a la de la red", cobran, solas, juntas)
	}
	t.Logf("cobran %d, %d sin nadie más y %d junto a la de la red", cobran, solas, juntas)
}

// Ninguna cantidad de las semanas seguidas se sale de 64 bits. En la que abre un puesto se multiplica lo suyo hasta por un millón, y una de cada catorce redes tenía cantidades negativas: el segundo programa se caía, y parecía que los dos no
// coincidían. Y pasan por lo que hace falta comparar: historias de una semana a diez, que son las de los nueve y la de las que no abrió ninguno.
func TestLasSemanasSeguidasCabenEn64Bits(t *testing.T) {
	cuantas := map[int]int{}
	for i := range 60 {
		for _, x := range seguidas(1+i, 160) {
			for _, u := range append([]aspirante{{Unidades: x.Ensenanza.Unidades}}, x.Ensenanza.Aspirantes...) {
				for d, n := range u.Unidades {
					if n < 1 || n > 1<<50 {
						t.Fatalf("red %d, semana %d: %s hace %d", 1+i, x.Epoca, d, n)
					}
				}
			}
			if x.Historia != nil {
				cuantas[x.Historia[1].(int)]++
			}
		}
	}
	for n := 1; n <= libro.SemanasDeHistoria; n++ {
		if cuantas[n] < 20 {
			t.Errorf("solo %d historias de %d semanas: %v", cuantas[n], n, cuantas)
		}
	}
}
