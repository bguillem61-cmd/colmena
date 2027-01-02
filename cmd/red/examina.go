package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/aprendido"
	"colmena/interno/aspirantes"
	"colmena/interno/descarga"
	"colmena/interno/ensenar"
	"colmena/interno/examenes"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// examinador es lo que necesita quien enseña para examinar a la IA cuando le toca: pregunta a los nueve puestos, baja lo que hay que examinar, lo firma con la cartera y se lo entrega a todos.
type examinador struct {
	red   perfil.Red
	datos string
	firma ensenar.Firmante
	h     *http.Client
	sil   *vivas.Seguidor
	traer *vigencias.Bajadas

	mu        sync.Mutex
	copia     time.Time                   // cuándo se preguntó por última vez dónde está cada puesto
	hace      map[uint32]examenes.Encargo // lo que se está examinando, por semana
	deOtras   map[string]examenes.Encargo // y de las aspirantes, por semana y nombre
	empezo    time.Time                   // cuándo se empezó el último
	tarda     time.Duration               // y lo que tardó el último de la IA de la red; 0 = no se sabe
	tardaOtra time.Duration               // y el de una aspirante, que es más largo
	modelos   map[string]*bajandoModelo   // los modelos que se están bajando para examinar, por su sha256
	atras     map[examenes.Encargo]int    // los de aspirantes que no se han podido empezar o han fallado, y en qué orden: van detrás de los demás
	relegados int                         // cuántas veces se ha puesto alguno detrás
	dejados   map[examenes.Encargo]bool   // y los que ya no se intentan más
	llevaba   struct {                    // por dónde iba hace un rato lo que se está bajando, para decir a qué paso va
		sha    string
		hechos int64
		cuando time.Time
	}
	listas [tipos.NumPuestos]examenes.Lista // lo último que dijo cada puesto
}

// nuevoExaminador, o nil si en esta red no se ponen notas.
func nuevoExaminador(ctx context.Context, red *perfil.Red, datos string, f ensenar.Firmante) ensenar.Examinador {
	if red == nil || red.Perfil.Ensenar.Parte == 0 || red.Contratos.Registro == "" {
		return nil
	}
	x := &examinador{red: *red, datos: datos, firma: f, h: enlace.NuevoHTTP(red.Perfil.Nombre == "local"), hace: map[uint32]examenes.Encargo{}}
	puertas, err := puertasDe(ctx, *red, datos, nil, x.h)
	if err != nil {
		return nil
	}
	if x.sil, err = vivas.Nuevo(vivas.Config{Red: *red, Cadena: vivas.AbrirPerezosa(*red), HTTP: x.h, Puertas: puertas}); err != nil {
		return nil // enseñar no depende de esto
	}
	x.traer = &vigencias.Bajadas{HTTP: x.h, Puertas: func() []string { return slices.Concat(x.bases(), puertas()) }, Dir: filepath.Join(datos, "bajadas"), Vive: ctx}
	return x
}

func (x *examinador) Cada() time.Duration {
	return min(max(time.Duration(x.red.Perfil.Dia)*time.Second/4, 2*time.Second), 5*time.Minute)
}

func (x *examinador) puesto(i int) string { return x.sil.URL(i) }

func base(u string, i int) string { return strings.TrimSuffix(u, fmt.Sprintf("/a%d", i+1)) }

// bases son las puertas de los servidores de los nueve puestos.
func (x *examinador) bases() (l []string) {
	for i := range tipos.NumPuestos {
		if u := x.puesto(i); u != "" && !slices.Contains(l, base(u, i)) {
			l = append(l, base(u, i))
		}
	}
	return l
}

// preguntar a cada servidor qué se examina. Los puestos de uno mismo dicen lo mismo.
func (x *examinador) preguntar(ctx context.Context) {
	if time.Since(x.copia) > min(10*time.Minute, 10*x.Cada()) {
		x.copia = time.Now()
		x.sil.Reciente(ctx, 10*time.Minute)
		x.sil.Copiar(ctx)
	}
	var g sync.WaitGroup
	por := map[string]*examenes.Lista{}
	for i := range tipos.NumPuestos {
		u := x.puesto(i)
		if u == "" || por[base(u, i)] != nil {
			continue
		}
		l := &examenes.Lista{}
		por[base(u, i)] = l
		g.Go(func() {
			c, fin := context.WithTimeout(ctx, 20*time.Second)
			defer fin()
			*l, _ = examenes.Ver(c, x.h, u)
		})
	}
	g.Wait()
	for i := range tipos.NumPuestos {
		x.listas[i] = examenes.Lista{}
		if l := por[base(x.puesto(i), i)]; l != nil && x.puesto(i) != "" {
			x.listas[i] = *l
		}
	}
}

// mayoria de los nueve puestos: menos no pueden hacer trabajar a nadie para nada.
const mayoria = tipos.NumPuestos/2 + 1

func (x *examinador) Toca(ctx context.Context) (*ensenar.Examen, error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.preguntar(ctx)
	yo, ahora := strings.ToLower(x.firma.Cuenta()), time.Now().Unix()
	toca, falta := map[examenes.Encargo]int{}, map[examenes.Encargo]int{}
	azar := map[examenes.Encargo]string{}
	for _, l := range x.listas {
		for _, e := range l.Examenes {
			if e.ConNota || slices.Contains(e.Sobran, yo) || !e.Encargo.Toca(examenes.PlazosDe(x.red, e.Encargo.Semana), e.Conocidas, slices.Index(e.Orden, yo), ahora) || !strings.EqualFold(e.Encargo.Red, x.red.Contratos.Liquidador) {
				continue
			}
			toca[e.Encargo]++
			azar[e.Encargo] = e.Azar
			if !slices.ContainsFunc(e.Tengo, func(f examenes.Firmado) bool { return f.Cuenta == yo }) {
				falta[e.Encargo]++
			}
		}
	}
	// Primero el que vence antes, y el de la IA de la red antes que los de las aspirantes. Los que no se han podido empezar, por turno detrás: a una aspirante la presenta cualquiera, y una con un modelo que no se
	// acaba de bajar nunca dejaría sin examen a las que vienen después.
	for _, e := range slices.SortedFunc(maps.Keys(toca), func(a, b examenes.Encargo) int {
		return cmp.Or(cmp.Compare(x.atras[a], x.atras[b]), cmp.Compare(a.Semana, b.Semana), cmp.Compare(a.Aspirante, b.Aspirante))
	}) {
		if toca[e] < mayoria || falta[e] == 0 || x.dejados[e] {
			continue
		}
		if _, _, err := x.hecho(e); err != nil && !x.daTiempoA(e, ahora) {
			continue // empezarlo solo quitaría tiempo a los que vienen detrás
		}
		if b, f, err := x.hecho(e); err == nil { // ya está contestado: a los que les falte, se les da
			x.dar(ctx, e, f, b)
			continue
		}
		if e.Aspirante == "" {
			x.hace[e.Semana] = e
		} else {
			if x.deOtras == nil {
				x.deOtras = map[string]examenes.Encargo{}
			}
			x.deOtras[deOtra(e.Semana, e.Aspirante)] = e
		}
		return &ensenar.Examen{Semana: e.Semana, Aspirante: e.Aspirante, Preguntas: e.Total(), Cabeza: examenes.Cabeza{Encargo: e, Cuenta: yo}.Linea(), Azar: azar[e]}, nil
	}
	return nil, nil
}

func deOtra(semana uint32, aspirante string) string { return fmt.Sprint(semana, " ", aspirante) }

// Relegar pone un examen de una aspirante detrás de los demás, porque ha fallado; si ya no se va a intentar más, no se vuelve a dar. El de la IA de la red va siempre primero.
func (x *examinador) Relegar(q *ensenar.Examen, paraSiempre bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if e, ok := x.elDe(q); ok && q.Aspirante != "" {
		x.relegar(e)
		if paraSiempre {
			if x.dejados == nil {
				x.dejados = map[examenes.Encargo]bool{}
			}
			x.dejados[e] = true
		}
	}
}

func (x *examinador) relegar(e examenes.Encargo) {
	if x.atras == nil {
		x.atras = map[examenes.Encargo]int{}
	}
	x.relegados++ // un número, y no la hora: en Windows el reloj va a saltos, y dos seguidos salían iguales
	x.atras[e] = x.relegados
}

// elDe da el encargo de un examen que ya se ha dicho que toca.
func (x *examinador) elDe(q *ensenar.Examen) (e examenes.Encargo, ok bool) {
	if q.Aspirante != "" {
		e, ok = x.deOtras[deOtra(q.Semana, q.Aspirante)]
	} else {
		e, ok = x.hace[q.Semana]
	}
	return e, ok
}

func (x *examinador) daTiempoA(e examenes.Encargo, ahora int64) bool {
	if e.Aspirante != "" {
		return x.enTiempo(e.Semana, ahora, x.tardaOtra)
	}
	return x.daTiempo(e.Semana, ahora)
}

// daTiempo dice si un examen que se empiece ahora se puede acabar y firmar antes de que venza. Lo que tarda es lo que tardó aquí el último; si no se sabe, lo que dura una tanda, que es lo que se le da a cada uno, y tres horas como mucho.
func (x *examinador) daTiempo(semana uint32, ahora int64) bool {
	return x.enTiempo(semana, ahora, x.tarda)
}

func (x *examinador) enTiempo(semana uint32, ahora int64, tardo time.Duration) bool {
	p := examenes.PlazosDe(x.red, semana)
	tarda := int64(tardo.Seconds())
	if tarda == 0 {
		tarda = min(p.Tanda, 3*3600)
	}
	return ahora+tarda+x.red.Perfil.Dia <= p.Tope
}

func (x *examinador) carpeta(e examenes.Encargo) string {
	return filepath.Join(ensenar.Carpeta(x.datos), "examenes", fmt.Sprintf("%d-%.16s-%.10s", e.Semana, sobre.ID(e.Fichero()), strings.TrimPrefix(strings.ToLower(x.firma.Cuenta()), "0x")))
}

// hecho da el examen que ya se contestó en este ordenador, con su firma.
func (x *examinador) hecho(e examenes.Encargo) (b []byte, f examenes.Firmado, err error) {
	if b, err = os.ReadFile(x.carpeta(e) + ".jsonl.gz"); err != nil {
		return nil, f, err
	}
	c, err := os.ReadFile(x.carpeta(e) + ".json")
	if err == nil {
		err = json.Unmarshal(c, &f)
	}
	return b, f, err
}

// dar un examen a los servidores a los que les falta. Basta con que lo coja uno: los puestos se los copian.
func (x *examinador) dar(ctx context.Context, e examenes.Encargo, f examenes.Firmado, b []byte) (n int, err error) {
	var fallos []error
	vistas := map[string]bool{}
	for i := range tipos.NumPuestos {
		u := x.puesto(i)
		if u == "" || vistas[base(u, i)] || slices.ContainsFunc(x.listas[i].Examenes, func(l examenes.EnLista) bool {
			return l.Encargo == e && slices.ContainsFunc(l.Tengo, func(y examenes.Firmado) bool { return y.Cuenta == f.Cuenta })
		}) {
			continue
		}
		vistas[base(u, i)] = true
		c, fin := context.WithTimeout(ctx, 15*time.Minute)
		err := examenes.Entregar(c, x.h, u, e.Semana, f, b, e.Aspirante)
		fin()
		var no *examenes.Rechazo
		if err == nil || errors.As(err, &no) && no.Codigo == "repetido" {
			n++
			continue
		}
		fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
	}
	return n, errors.Join(fallos...)
}

// Listo va bajando lo que hay que examinar, sin que nadie lo espere, y dice si ya está todo aquí.
func (x *examinador) Listo(ctx context.Context, q *ensenar.Examen) (ya bool, va string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	e, ok := x.elDe(q)
	if !ok {
		return true, "" // lo dirá Preparar
	}
	defer func() {
		if !ya && e.Aspirante != "" {
			x.relegar(e)
		}
	}()
	for _, y := range x.hacenFalta(e) {
		if y[1] == "" {
			continue
		}
		c, fin := context.WithTimeout(ctx, 2*time.Second)
		_, err := x.traer.Fichero(c, y[1], x.sitios(c, e, y[1])) // si se acaba el rato, se sigue bajando
		fin()
		if err == nil {
			continue
		}
		hechos, total := x.traer.Va(y[1])
		if total == 0 {
			if errors.Is(err, vigencias.ErrBajando) {
				return false, y[0] + ": pregunto quién lo tiene"
			}
			return false, y[0] + ": " + err.Error()
		}
		va := fmt.Sprintf("%s: van %s de %s", y[0], descarga.Tamano(hechos), descarga.Tamano(total))
		if s := time.Since(x.llevaba.cuando).Seconds(); x.llevaba.sha == y[1] && hechos > x.llevaba.hechos && s > 0 {
			va += fmt.Sprintf(", a %s por segundo", descarga.Tamano(int64(float64(hechos-x.llevaba.hechos)/s)))
		}
		if x.llevaba.sha != y[1] || time.Since(x.llevaba.cuando) > 30*time.Second {
			x.llevaba.sha, x.llevaba.hechos, x.llevaba.cuando = y[1], hechos, time.Now()
		}
		return false, va
	}
	return x.losModelos(ctx, e, q)
}

// hacenFalta son los ficheros de un examen: qué es, para la persona, y su sha256.
func (x *examinador) hacenFalta(e examenes.Encargo) [][2]string {
	deSerie := x.red.Manifiesto
	if e.Ia != "" { // el suyo lleva dentro la ficha de su modelo
		deSerie = ""
	}
	l := [][2]string{{"la ficha del modelo", deSerie}, {"lo que dice la IA de la red de sí misma", loSuyo(e.Ia)}, {"lo que usa ahora la red", e.Antes}, {"lo que ha aprendido la carrera", e.Despues}}
	if e.Aspirante != "" {
		l[2] = [2]string{"lo que usa ahora la red", e.Usa}
		l = append(l, [2]string{"el fichero de la aspirante", loSuyo(e.Aspirante)}, [2]string{"lo que ha aprendido la IA de la red", e.DeLaRed})
		if e.PartidaEs == "" {
			l = append(l, [2]string{"de lo que partió la aspirante", e.Antes})
		}
	}
	return l
}

// sitios son las direcciones de las que se baja un fichero de un examen: las puertas y, para lo que ya sabía la aspirante al empezar, también las que dice ella. Eso lo publica quien la presenta donde quiere, y puede que no
// haya llegado nunca a ninguna puerta de esta red. Como con los demás, lo que llegue tiene que dar ese sha256, y no puede pasar del tope.
func (x *examinador) sitios(ctx context.Context, e examenes.Encargo, sha string) []string {
	l := vigencias.EnPuertas(x.traer.Puertas(), sha)
	if e.Aspirante != "" && sha == e.Antes {
		if a, err := x.aspirante(ctx, e.Aspirante); err == nil && a.ParteDe == sha {
			l = append(l, a.Fuentes...)
		}
	}
	return l
}

// loSuyo es el nombre de una aspirante, si hay que bajar su fichero: las que trae el programa, no.
func loSuyo(id string) string {
	if _, dentro := aspirantes.Dentro().De(id); dentro {
		return ""
	}
	return id
}

func (x *examinador) aspirante(ctx context.Context, id string) (aspirantes.Aspirante, error) {
	if a, dentro := aspirantes.Dentro().De(id); dentro {
		return a, nil
	}
	b, err := x.traer.DeCualquiera(ctx, id, "")
	if err != nil {
		return aspirantes.Aspirante{}, err
	}
	return aspirantes.Leer(b)
}

// losModelos dice qué modelos hacen falta y va bajando el de la aspirante, que puede ser otro. Son muchos GB: mientras, se sigue enseñando.
func (x *examinador) losModelos(ctx context.Context, e examenes.Encargo, q *ensenar.Examen) (bool, string) {
	for _, y := range []struct {
		id string
		m  **tipos.Manifiesto
	}{{e.Ia, &q.Modelo}, {e.Aspirante, &q.Suyo}} {
		if y.id == "" {
			continue
		}
		a, err := x.aspirante(ctx, y.id)
		if err != nil {
			return false, "el fichero de una aspirante: " + err.Error()
		}
		m, err := a.Modelo()
		if err != nil {
			return false, err.Error()
		}
		*y.m, q.Tarjeta = &m, max(q.Tarjeta, a.Pide.Tarjeta)
	}
	if q.Suyo == nil || x.red.Perfil.Nombre == "local" { // en las pruebas de una máquina no hay modelos que bajar
		return true, ""
	}
	deLaRed := q.Modelo
	if deLaRed == nil {
		b, err := x.traer.DeCualquiera(ctx, x.red.Manifiesto, "") // ya está aquí
		if err == nil {
			err = json.Unmarshal(b, &deLaRed)
		}
		if err != nil {
			return false, "la ficha del modelo: " + err.Error()
		}
	}
	if strings.EqualFold(q.Suyo.Modelo.Sha256, deLaRed.Modelo.Sha256) {
		q.Suyo = nil
		return true, ""
	}
	if q.Hay > 0 && q.Hay < q.Tarjeta-1 { // aquí no se puede examinar: que no se baje para nada
		return true, ""
	}
	return x.bajarModelo(q.Suyo, q.Tarjeta)
}

// bajandoModelo es uno que se está bajando.
type bajandoModelo struct {
	mu            sync.Mutex
	nombre        string // cómo se llama aquí
	hechos, total int64
	acabado       bool
	err           error
}

// bajarModelo trae el modelo de una aspirante y le pone el nombre que tiene en este ordenador. Lo elige quien la presenta, que puede ser cualquiera, y a quien examina no se le pregunta: no puede ocupar más que la
// tarjeta que ella dice que pide.
func (x *examinador) bajarModelo(m *tipos.Manifiesto, tarjeta int) (bool, string) {
	if m.Modelo.Bytes > int64(tarjeta)<<30 {
		return false, fmt.Sprintf("el modelo de la aspirante ocupa %s, y dice que le basta una tarjeta de %d GB: no lo bajo", descarga.Tamano(m.Modelo.Bytes), tarjeta)
	}
	sha := strings.ToLower(m.Modelo.Sha256)
	v := x.modelos[sha]
	if v == nil {
		if x.modelos == nil {
			x.modelos = map[string]*bajandoModelo{}
		}
		v = &bajandoModelo{total: m.Modelo.Bytes}
		x.modelos[sha] = v
		y, quitados := *m, x.sobranModelos(sha)
		go func() {
			nombre, err := x.traerAjeno(cmp.Or(x.traer.Vive, context.Background()), y, quitados, func(hechos, total int64) {
				v.mu.Lock()
				defer v.mu.Unlock()
				v.hechos, v.total = hechos, total
			})
			v.mu.Lock()
			defer v.mu.Unlock()
			v.nombre, v.acabado, v.err = nombre, true, err
		}()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	switch {
	case v.acabado && v.err == nil:
		m.Modelo.Archivo = v.nombre
		return true, ""
	case v.acabado:
		delete(x.modelos, sha) // otra vez, y sigue por donde iba
		return false, "el modelo de la aspirante: " + v.err.Error()
	}
	return false, fmt.Sprintf("el modelo de la aspirante: van %s de %s", descarga.Tamano(v.hechos), descarga.Tamano(v.total))
}

// Los modelos que solo están aquí para examinar a alguna aspirante se llaman por su contenido. El nombre que les pone quien las presenta puede ser el del modelo de la red, o el de la IA a la que se enseña aquí, y
// lo taparía. Se guardan como mucho los de tres, que son las que se examinan cada semana.
const (
	paraExaminar   = "examinar-"
	maxParaExamen  = 3
	letrasDeAjenos = 16
	libreParaTi    = 5 << 30 // lo que queda siempre libre en el disco de quien examina
)

func nombreAjeno(sha string) string { return paraExaminar + strings.ToLower(sha)[:letrasDeAjenos] }

// sobranModelos son los ficheros de esos modelos que hay que borrar para que quepa uno más, enteros o a medias: los más viejos.
func (x *examinador) sobranModelos(nuevo string) (l []string) {
	dir := descarga.CarpetaModelos(x.datos)
	hay, _ := os.ReadDir(dir)
	cuando, son := map[string]time.Time{}, map[string][]string{}
	for _, f := range hay {
		n := f.Name()
		if len(n) < len(paraExaminar)+letrasDeAjenos || !strings.HasPrefix(n, paraExaminar) {
			continue
		}
		i, err := f.Info()
		if k := n[:len(paraExaminar)+letrasDeAjenos]; err == nil && k != nombreAjeno(nuevo) {
			son[k] = append(son[k], filepath.Join(dir, n))
			if i.ModTime().After(cuando[k]) {
				cuando[k] = i.ModTime()
			}
		}
	}
	ks := slices.SortedFunc(maps.Keys(son), func(a, b string) int { return cmp.Or(cuando[a].Compare(cuando[b]), cmp.Compare(a, b)) })
	for _, k := range ks[:max(len(ks)-maxParaExamen+1, 0)] {
		l = append(l, son[k]...)
		maps.DeleteFunc(x.modelos, func(sha string, _ *bajandoModelo) bool { return nombreAjeno(sha) == k })
	}
	return l
}

// traerAjeno deja aquí el modelo de una aspirante, y dice cómo se llama. Si ya está con su nombre, porque también se le enseña, vale ese. Se baja sin visitar direcciones internas: las fuentes las pone cualquiera.
func (x *examinador) traerAjeno(ctx context.Context, m tipos.Manifiesto, sobran []string, avance func(hechos, total int64)) (string, error) {
	dir, y := descarga.CarpetaModelos(x.datos), m.Modelo
	if descarga.NombreValido(y.Archivo) && descarga.Comprobar(ctx, filepath.Join(dir, y.Archivo), y.Sha256, y.Bytes) == nil {
		return y.Archivo, nil
	}
	for _, f := range sobran {
		_ = os.Remove(f)
	}
	y.Archivo = nombreAjeno(y.Sha256) + ".gguf"
	if m.Modelo = y; descarga.Comprobar(ctx, filepath.Join(dir, y.Archivo), y.Sha256, y.Bytes) != nil {
		falta := y.Bytes - descarga.AMedias(x.datos, m)
		if libre := descarga.EspacioLibre(dir); libre > 0 && int64(libre) < falta+libreParaTi {
			return "", fmt.Errorf("faltan por bajar %s y solo quedan %s libres: no lleno el disco para un examen", descarga.Tamano(falta), descarga.Tamano(int64(libre)))
		}
	}
	_, err := descarga.FicheroDe(ctx, x.h, dir, y.Archivo, y.Sha256, y.Bytes, y.Fuentes, avance)
	return y.Archivo, err
}

func (x *examinador) Preparar(ctx context.Context, q *ensenar.Examen, m tipos.Manifiesto, carpeta string) error {
	x.mu.Lock()
	e, ok := x.elDe(q)
	x.empezo = time.Now()
	x.mu.Unlock()
	if !ok {
		return errors.New("no sé qué hay que examinar")
	}
	escribe := func(ruta *string, nombre string, b []byte) error {
		*ruta = filepath.Join(carpeta, nombre)
		return os.WriteFile(*ruta, b, 0o600)
	}
	var b []byte
	var err error
	if e.Ia == "" {
		b, err = x.traer.DeCualquiera(ctx, x.red.Manifiesto, "")
	} else if a, err2 := x.aspirante(ctx, e.Ia); err2 != nil {
		err = err2
	} else {
		b, err = []byte(a.Manifiesto), escribe(&q.Ia, "ia.json", a.Fichero())
	}
	if err != nil {
		return err
	}
	var r tipos.Manifiesto
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	if x.red.Perfil.Nombre != "local" && e.Ia == "" && !strings.EqualFold(r.Modelo.Sha256, m.Modelo.Sha256) {
		return errors.New("la red usa otro modelo que el de este programa: hay que actualizarlo")
	}
	modelo, err := aprendido.DeOrigen(r.Modelo.Origen)
	if err != nil {
		return err
	}
	if err := escribe(&q.Ficha, "ficha.json", b); err != nil {
		return err
	}
	type uno struct {
		sha, nombre string
		ruta        *string
		modelo      aprendido.Modelo
	}
	l := []uno{{e.Antes, "antes.gguf", &q.Antes, modelo}, {e.Despues, "despues.gguf", &q.Despues, modelo}}
	if e.Aspirante != "" {
		a, err := x.aspirante(ctx, e.Aspirante)
		if err != nil {
			return err
		}
		if err := escribe(&q.Ella, "aspirante.json", a.Fichero()); err != nil {
			return err
		}
		man, err := a.Modelo()
		if err != nil {
			return err
		}
		suyo, err := aprendido.DeOrigen(man.Modelo.Origen)
		if err != nil {
			return err
		}
		l = []uno{{e.Usa, "antes.gguf", &q.Antes, modelo}, {e.DeLaRed, "carrera.gguf", &q.Carrera, modelo}, {e.Despues, "despues.gguf", &q.Despues, suyo}}
		if e.PartidaEs == "" {
			l = append(l, uno{e.Antes, "partida.gguf", &q.Partida, suyo})
		}
	}
	for _, y := range l {
		if y.sha == "" {
			continue
		}
		b, err := x.traer.DeCualquiera(ctx, y.sha, "")
		if err != nil {
			return fmt.Errorf("lo aprendido %.12s…: %w", y.sha, err)
		}
		if b, err = aprendido.EnMotor(b, y.modelo); err != nil {
			return err
		}
		*y.ruta = filepath.Join(carpeta, y.nombre)
		if err := os.WriteFile(*y.ruta, b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (x *examinador) Entregar(ctx context.Context, q *ensenar.Examen, ruta string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	e, ok := x.elDe(q)
	if !ok {
		return errors.New("no sé qué se ha examinado")
	}
	b, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	f := examenes.Firmado{Cuenta: strings.ToLower(x.firma.Cuenta()), Sha256: sobre.ID(b)}
	if f.Firma, err = x.firma.FirmarTexto(examenes.TextoAFirmar(e, f.Sha256)); err != nil {
		return err
	}
	if err := examenes.Revisar(e, f, b); err != nil {
		return err
	}
	if tardo := max(time.Since(x.empezo), time.Second); e.Aspirante != "" {
		x.tardaOtra = tardo
	} else {
		x.tarda = tardo
	}
	z := examenes.Comprimir(b)
	// Se queda aquí hasta que lo tengan todos: si ahora no contestan, se les da después.
	if err := os.MkdirAll(filepath.Dir(x.carpeta(e)), 0o700); err != nil {
		return err
	}
	x.limpiar(e.Semana)
	c, _ := json.Marshal(f)
	if err := errors.Join(os.WriteFile(x.carpeta(e)+".jsonl.gz", z, 0o600), os.WriteFile(x.carpeta(e)+".json", c, 0o600)); err != nil {
		return err
	}
	x.preguntar(ctx)
	if n, err := x.dar(ctx, e, f, z); n == 0 && err != nil {
		return fmt.Errorf("ningún puesto lo ha cogido todavía; lo vuelvo a intentar: %w", err)
	}
	return nil
}

// limpiar los de semanas pasadas.
func (x *examinador) limpiar(semana uint32) {
	l, _ := filepath.Glob(filepath.Join(ensenar.Carpeta(x.datos), "examenes", "*"))
	for _, f := range l {
		var n uint32
		if _, err := fmt.Sscanf(filepath.Base(f), "%d-", &n); err == nil && n+4 < semana {
			os.Remove(f)
		}
	}
}

// examenDeEnsayo hace como que a este ordenador le toca examinar, una vez, en cuanto ha entregado algo en la carrera. Sirve para ver con una tarjeta de verdad que para, contesta y vuelve a enseñar. Lo que
// contesta se queda en este ordenador: no lo ve ningún puesto.
type examenDeEnsayo struct {
	preguntas int
	datos     string
	cuenta    string
	estado    func() ensenar.Estado
	toca      bool
	hecho     bool
}

func (x *examenDeEnsayo) Cada() time.Duration { return 5 * time.Second }

func (x *examenDeEnsayo) Toca(context.Context) (*ensenar.Examen, error) {
	if c := x.estado().Carrera; c != nil && c.Aportes > 0 {
		x.toca = true
	}
	if !x.toca || x.hecho {
		return nil, nil
	}
	e := examenes.Encargo{V: 1, Red: "0x" + strings.Repeat("0", 40), Carrera: sobre.ID([]byte("ensayo")), Apunte: sobre.ID([]byte("ensayo")), Huella: sobre.ID([]byte("ensayo")), Despues: sobre.ID([]byte("ensayo")), Ronda: 1, Preguntas: x.preguntas}
	return &ensenar.Examen{Preguntas: x.preguntas, Cabeza: examenes.Cabeza{Encargo: e, Cuenta: strings.ToLower(x.cuenta)}.Linea(), Azar: sobre.ID([]byte("ensayo"))}, nil
}

func (x *examenDeEnsayo) Listo(context.Context, *ensenar.Examen) (bool, string) { return true, "" }

// Preparar baja lo último que ha aprendido la red, que es lo que se compara con el modelo tal como es.
func (x *examenDeEnsayo) Preparar(ctx context.Context, q *ensenar.Examen, _ tipos.Manifiesto, carpeta string) error {
	b, err := manifiestosDentro.ReadFile("manifiestos/" + manifiestoAprendido)
	if err != nil {
		return err
	}
	var m tipos.Manifiesto
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	q.Ficha = filepath.Join(carpeta, "ficha.json")
	if err := os.WriteFile(q.Ficha, b, 0o600); err != nil {
		return err
	}
	q.Despues, err = descarga.PorSha(ctx, http.DefaultClient, carpeta, "despues.gguf", m.Parche.Sha256, m.Parche.Bytes, m.Parche.Fuentes, nil)
	return err
}

func (x *examenDeEnsayo) Entregar(_ context.Context, q *ensenar.Examen, ruta string) error {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	x.hecho = true
	sal := filepath.Join(x.datos, "examen-de-ensayo.jsonl")
	fmt.Printf("ENSAYO: %d preguntas contestadas dos veces, en %s. Para ponerle nota, desde mejora/: python -m premios.nota corregir --ensayo --azar %s FICHERO\n", q.Preguntas, sal, q.Azar)
	return os.WriteFile(sal, b, 0o600)
}
