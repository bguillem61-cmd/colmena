package main

import (
	"bytes"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"colmena/interno/libro/redfalsa"
	"colmena/interno/premios"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// Carreras inventadas, con todo tipo de casos raros: el programa escribe sus registros en una carpeta, cuenta lo que enseñó cada cuenta y lo dice.
// pruebas/diferencial.py lo vuelve a contar, desde los ficheros, con el segundo calculador.

type casoCarrera struct {
	Carpeta  string           `json:"carpeta"`
	Receta   string           `json:"receta"`
	Ultimo   string           `json:"ultimo"`
	Desde    int64            `json:"desde"`
	Hasta    int64            `json:"hasta"`
	Malas    []string         `json:"malas"`     // aportes con una nota falsa
	NoCobran []string         `json:"no_cobran"` // las de la empresa
	Unidades map[string]int64 `json:"unidades"`
	Abrio    string           `json:"abrio"`
	Escritos []string         `json:"escritos"`  // ficheros que hacen falta
	SinTocar []string         `json:"sin_tocar"` // aportes que cuentan sin que los repase nadie
	Error    string           `json:"error"`
	Pasa     []string         `json:"pasa"` // por qué reglas ha pasado
}

// linea escribe como el programa de la carrera: sin espacios y con los nombres por orden.
func linea(x any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(x); err != nil {
		panic(err)
	}
	return bytes.ReplaceAll(bytes.TrimSuffix(b.Bytes(), []byte("\n")), []byte(`\u2028`), []byte("\u2028")) // Go lo escribe siempre así, y Python no
}

type mapa = map[string]any

func carrera(num int, raiz string) casoCarrera {
	z := rand.New(rand.NewPCG(uint64(num), 21))
	uno := func(n int) bool { return z.IntN(n) == 0 }
	semilla := fmt.Sprintf("carrera-%d", num)
	clave := func(q string, i int) *ecdsa.PrivateKey { return redfalsa.Clave(fmt.Sprintf("%s/%s/%d", semilla, q, i)) }
	c := casoCarrera{Carpeta: filepath.Join(raiz, semilla), Malas: []string{}, NoCobran: []string{}, Unidades: map[string]int64{}, Escritos: []string{}, SinTocar: []string{}, Pasa: []string{}}
	pasa := map[string]bool{}
	respuestas, tope := 2+z.IntN(3), 3+z.IntN(12)
	const cero = int64(1_798_000_000_000)

	conf := mapa{"nombre": []string{"semana «uno»", "a\tb\"\\/<&>", "carrera", "日本 😀\u2028"}[z.IntN(4)], "azar": strings.Repeat("ab", 32), "banco": sobre.ID([]byte("banco")), "manifiesto": sobre.ID([]byte("man")), "ejercicios": 100,
		"origen": "pruebas", "carreras": []string{}, "extras": mapa{}, "formas": mapa{"b": []int{2, 3}, "a": []int{1}},
		"ajustes": mapa{"respuestas": respuestas, "max_fichas": tope, "lr": json.RawMessage("1e-05"), "kl": json.RawMessage("0.04"), "minutos": json.RawMessage(fmt.Sprintf("%d.0", 1+z.IntN(90))), "huecos": 1024},
		"relevo":  mapa{"primera": sobre.Dir(redfalsa.Dir(clave("mesa", 0))), "desde": cero, "azar": "falso:x:1"}}
	aj := conf["ajustes"].(mapa)
	aj["repasar"], aj["atraso"] = json.RawMessage([]string{"0.1", "0.3", "0.55", "1", "0", "0.0", "0.15"}[z.IntN(7)]), z.IntN(4)
	if uno(3) {
		aj["repasar_cada"] = []int{0, 1, 2, 3, 7, 10}[z.IntN(6)]
	}
	if !uno(3) {
		conf["relevo"].(mapa)["repaso_plazo"] = z.IntN(5)
	}
	if uno(80) {
		aj["repasar"] = []any{"0.1", nil, true, -1}[z.IntN(4)]
		pasa["no se entiende cuánto se repasa"] = true
	}
	tasada := !uno(3) // dice cuánto puede quedar sin repasar; las de antes de esa regla, no
	if tasada {
		conf["relevo"].(mapa)["sin_repasar"] = []int{1, 1, 1, 2, 30}[z.IntN(5)]
	}
	if uno(80) {
		conf["relevo"].(mapa)["sin_repasar"] = []any{0, -1, 1000, "1", nil, true, json.RawMessage("1.0"), json.RawMessage("1e0")}[z.IntN(8)]
		pasa["no se entiende cuánto puede quedar sin repasar"] = true
	}
	if uno(3) {
		conf["parte_de"] = sobre.ID([]byte("aprendido"))
	}
	id := sobre.ID(linea(conf))
	conf["id"] = id
	ajustes := linea(conf)
	if uno(60) {
		conf["nombre"] = "otro" // el identificador ya no sale de los ajustes
		ajustes = linea(conf)
		pasa["ajustes cambiados"] = true
	}
	d := filepath.Join(c.Carpeta, premios.DRespuestas)
	if err := os.MkdirAll(d, 0o755); err != nil {
		panic(err)
	}
	escribir := func(f string, b []byte) {
		if err := os.WriteFile(f, b, 0o644); err != nil {
			panic(err)
		}
	}
	escribir(filepath.Join(c.Carpeta, premios.FAjustes), ajustes)

	equipos := make([]string, 3+z.IntN(5))
	for i := range equipos {
		equipos[i] = sobre.Dir(redfalsa.Dir(clave("equipo", i)))
		if i > 0 && uno(8) {
			c.NoCobran = append(c.NoCobran, equipos[i])
		}
	}
	c.Desde = cero + int64(z.IntN(30_000))*int64(z.IntN(2))
	c.Hasta = c.Desde + 20_000 + int64(z.IntN(90_000))
	var cadena bytes.Buffer
	antes, ms, mesa, numero, ficha := id, cero, clave("mesa", 0), 0, 1000
	var ids, nombres []string
	type hecho struct {
		x      mapa
		cuenta string
	}
	var esperan, viejos []hecho
	malos := uno(3) // en unas carreras hay ficheros mal escritos, y en otras no
	aporte := func(paso int) hecho {
		q := equipos[z.IntN(len(equipos))]
		numero++
		n := fmt.Sprintf("%06d-%s-%013d%05d.sobre", paso, q, ms+int64(z.IntN(900)), z.IntN(100000))
		var huecos, grupos []any
		ensenan := 0
		for range 1 + z.IntN(3) {
			suman, bien := 0, 0
			huecos = append(huecos, mapa{"i": z.IntN(50), "j": z.IntN(12)}) // con pocos números, los huecos se repiten a menudo
			var ys, ns []any
			for range respuestas {
				f := make([]int, z.IntN(tope+1))
				for i := range f {
					ficha++
					f[i] = ficha
				}
				if uno(6) {
					f = []int{7, 7, 7}[:1+z.IntN(3)] // la misma que otras
				}
				x, n := []string{"eog", "eog", "eog", "largo", "bucle"}[z.IntN(5)], z.IntN(2)
				ys = append(ys, mapa{"f": f, "x": x})
				ns = append(ns, n)
				if suman += len(f); n == 1 && x == "eog" && len(f) > 0 {
					bien++
				}
			}
			if 0 < bien && bien < respuestas {
				ensenan += suman
			}
			grupos = append(grupos, mapa{"e": "ej", "r": ys, "n": ns})
		}
		o := mapa{"equipo": q, "paso": paso, "huecos": huecos, "respuestas": grupos, "escritas": 5, "ms": ms}
		if malos && uno(4) {
			g := grupos[0].(mapa)
			y := g["r"].([]any)[0].(mapa)
			switch z.IntN(12) {
			case 0:
				o["equipo"] = equipos[0] + "x"
			case 1:
				o["huecos"] = huecos[1:]
			case 2:
				g["r"] = g["r"].([]any)[1:]
			case 3:
				g["n"] = append(g["n"].([]any), 1)
			case 4:
				g["n"].([]any)[0] = 2
			case 5:
				g["n"].([]any)[0] = json.RawMessage("1.0")
			case 6:
				y["x"] = "otro"
			case 7:
				y["f"] = make([]int, tope+1)
			case 8:
				y["f"] = []any{1, -1}
			case 9:
				y["f"] = []any{int64(1) << 31}
			case 10:
				o["paso"] = json.RawMessage("3.0")
			case 11:
				y["f"] = json.RawMessage("[1,null]")
			}
			pasa["un fichero mal escrito"] = true
		}
		b := append(linea(o), '\n')
		if len(viejos) > 0 && uno(16) { // el mismo fichero que otro de los suyos
			for _, v := range viejos {
				if v.cuenta == q {
					b, _ = os.ReadFile(filepath.Join(d, strings.TrimSuffix(v.x["nombre"].(string), ".sobre")+".json"))
					pasa["el mismo fichero dos veces"] = true
					break
				}
			}
		}
		escribir(filepath.Join(d, strings.TrimSuffix(n, ".sobre")+".json"), b)
		nombres = append(nombres, n)
		h := hecho{mapa{"id": sobre.ID(fmt.Appendf(nil, "%s/%d", semilla, numero)), "cuenta": q, "nombre": n, "f": "0x", "paso": max(0, paso-z.IntN(4)), "js": []int{1}, "mv": 0, "posiciones": 5, "utiles": min(1, z.IntN(9)), "ms": ms, "resp": sobre.ID(b)}, q}
		if tasada {
			h.x["fichas"] = ensenan
		}
		switch z.IntN(40) {
		case 0, 1:
			h.x["fichas"] = z.IntN(40)
			pasa["la mesa apunta otras fichas"] = true
		case 2:
			delete(h.x, "fichas")
			pasa["la mesa no dice cuántas fichas"] = tasada
		}
		if uno(3000) {
			h.x["fichas"] = []any{-1, "3", nil, int64(1) << 31, json.RawMessage("2.0")}[z.IntN(5)]
			pasa["unas fichas que no se entienden"] = true
		}
		viejos = append(viejos, h)
		return h
	}
	entra := func(h hecho) mapa {
		x := mapa{"peso": json.RawMessage("1.0"), "factor": json.RawMessage("1.0")}
		for k, v := range h.x {
			x[k] = v
		}
		switch z.IntN(12) {
		case 0:
			x["peso"], x["factor"] = 0, 0
			pasa["un aporte sin peso"] = true
		case 1:
			x["factor"] = json.RawMessage("0.35")
		case 2:
			x["factor"] = json.RawMessage("0.0")
		}
		return x
	}
	apuntar := func(tipo string, cuerpo mapa) {
		b := linea(cuerpo)
		k := mesa
		s, err := sobre.CerrarBytes(k, tipo, b)
		if err != nil {
			panic(err)
		}
		if uno(400) {
			s.F = s.F[:10] + "00" + s.F[12:]
			pasa["una firma rota"] = true
		}
		cadena.Write(append(linea(s), '\n'))
		antes = sobre.ID(b)
		ids = append(ids, antes)
	}
	var fuera []string
	var rondas []int // las que todavía no tienen su azar en la cadena
	pasos := 2 + z.IntN(14)
	if uno(4) {
		pasos += 20 // para que a alguno le toque por llevar nueve seguidos
	}
	for paso := range pasos {
		ms += int64(z.IntN(12_000))
		if uno(6) { // justo en el borde de la semana
			if x := []int64{c.Desde - 1, c.Desde, c.Hasta - 1, c.Hasta}[z.IntN(4)]; x >= ms {
				ms = x
				pasa["un paso en el borde de la semana"] = true
			}
		}
		if paso > 0 && uno(8) {
			mesa = clave("mesa", 1+z.IntN(3))
			apuntar("enjambre/relevo", mapa{"v": 1, "carrera": id, "mandato": paso, "paso": paso, "anterior": antes, "votos": []any{}, "motivo": "calla", "ms": ms})
		}
		aportes, espera, repasos, echan := []any{}, []any{}, []any{}, []any{}
		for _, h := range esperan {
			if uno(2) {
				aportes = append(aportes, entra(h))
				pasa["uno que esperaba y entra"] = true
			}
		}
		esperan = nil
		for range 1 + z.IntN(4) {
			if h := aporte(paso); uno(5) {
				esperan = append(esperan, h)
				espera = append(espera, h.x)
			} else {
				aportes = append(aportes, entra(h))
			}
		}
		for range min(z.IntN(7), 2*len(viejos)) {
			h := viejos[max(0, len(viejos)-1-z.IntN(8))]
			por := equipos[z.IntN(len(equipos))]
			if uno(10) {
				por = "0x" + strings.ToUpper(por[2:]) // la misma cuenta, escrita de otra manera
			}
			repasos = append(repasos, mapa{"de": h.x["id"], "id": sobre.ID([]byte(fmt.Sprint(num, paso, len(repasos)))), "por": por, "f": "0x", "bien": !uno(12), "coseno": json.RawMessage("0.99"),
				"razon": nil, "cambiadas": 0, "notas_iguales": json.RawMessage([]string{"1.0", "1.0", "1", "0.98", "1.0"}[z.IntN(5)])})
		}
		if uno(24) {
			q := equipos[z.IntN(len(equipos))]
			fuera, echan = append(fuera, q), append(echan, q)
		}
		azar := []any{}
		for len(rondas) > 0 && !uno(4) { // casi siempre ha salido ya el de los pasos de antes
			azar = append(azar, []any{rondas[0], sobre.ID(fmt.Appendf(nil, "%s azar %d", semilla, rondas[0]))})
			rondas = rondas[1:]
		}
		if uno(60) {
			azar = append(azar, []any{7, sobre.ID([]byte("el que no toca"))})
		}
		rondas = append(rondas, 1000+paso-z.IntN(2)*z.IntN(2)) // dos pasos seguidos pueden ir con la misma
		rondas = slices.Compact(rondas)
		apuntar("enjambre/paso", mapa{"v": 1, "carrera": id, "mandato": 0, "paso": paso, "anterior": antes, "ms": ms, "segundos": 2, "usados": 5, "azar": azar, "ronda": rondas[len(rondas)-1], "repasos": repasos, "fuera": echan,
			"aportes": aportes, "espera": espera, "base": 0, "repartidos": 3, "lr": 0, "k": 1, "norma": 1, "cambio": id, "huella": id, "fin": paso == pasos-1 && uno(2)})
		if uno(120) {
			antes = id // el siguiente no enlaza
			pasa["una cadena rota"] = paso < pasos-1
		}
	}
	escribir(filepath.Join(c.Carpeta, premios.FApuntes), cadena.Bytes())
	for _, n := range nombres {
		if uno(40) {
			c.Malas = append(c.Malas, n)
		}
	}
	c.Ultimo = ids[len(ids)-1]
	if uno(3) {
		c.Ultimo = ids[z.IntN(len(ids))]
	}
	if uno(50) {
		c.Ultimo = sobre.ID([]byte("no está"))
	}
	if len(nombres) > 0 && uno(25) { // falta un fichero, o es otro
		f := filepath.Join(d, strings.TrimSuffix(nombres[z.IntN(len(nombres))], ".sobre")+".json")
		if uno(2) {
			os.Remove(f)
		} else {
			escribir(f, []byte("{}"))
		}
		pasa["un fichero que falta o es otro"] = true
	}

	dice := func(err error) casoCarrera {
		if err != nil {
			c.Error = err.Error()
			pasa["se niega: "+strings.SplitN(c.Error, ":", 2)[0]] = true
		}
		for x, si := range pasa {
			if si {
				c.Pasa = append(c.Pasa, x)
			}
		}
		slices.Sort(c.Pasa)
		return c
	}
	r, err := premios.Abrir(c.Carpeta, c.Ultimo)
	if err != nil {
		return dice(err)
	}
	if todo, err := premios.Abrir(c.Carpeta, ""); err == nil { // se corte al leer o después, sale lo mismo
		if x, ok := todo.Hasta(c.Ultimo); !ok || len(x.Cadena) != len(r.Cadena) || x.Ultimo() != r.Ultimo() {
			panic("cortar después no da lo mismo")
		}
	}
	c.Receta = r.Conf.Receta
	if q, _, ok := r.Abrio(); ok {
		c.Abrio = sobre.Dir(q)
	}
	for _, x := range r.Escritos(c.Desde, c.Hasta) {
		c.Escritos = append(c.Escritos, x.Fichero)
	}
	slices.Sort(c.Escritos)
	c.SinTocar = append(c.SinTocar, slices.Sorted(maps.Keys(r.SinTocar()))...)
	pasa["a alguno no le toca repaso"] = len(c.SinTocar) > 0
	u, err := r.Unidades(c.Desde, c.Hasta, func(n string) bool { return slices.Contains(c.Malas, n) }, func(a common.Address) bool { return !slices.Contains(c.NoCobran, sobre.Dir(a)) })
	for a, n := range u {
		c.Unidades[sobre.Dir(a)] = n
	}
	if len(u) > 0 {
		pasa["alguien cobra"] = true
	}
	for _, q := range fuera {
		if _, si := c.Unidades[q]; si && c.Ultimo == ids[len(ids)-1] {
			panic("un expulsado cobra")
		}
		pasa["un expulsado"] = true
	}
	if len(c.Malas) > 0 {
		pasa["una nota falsa"] = true
	}
	return dice(err)
}
