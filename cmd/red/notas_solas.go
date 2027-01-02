package main

// La nota de cada semana, sin que la ponga nadie. Los puestos dicen qué se examina, que lo fija la regla; guardan lo que contestan los ordenadores a los que les toca por sorteo; lo corrigen; y
// redactan, firman y anuncian la nota que sale. Cada uno lo comprueba todo por su cuenta: con seis que hagan lo que deben, no cuela ninguna otra. Es un ajuste del servidor (--notas-solas).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/aprendido"
	"colmena/interno/asiento"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/ensenar"
	"colmena/interno/examenes"
	"colmena/interno/libro"
	"colmena/interno/notas"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// deNotas es lo que recuerda un servidor entre una vuelta y la siguiente.
type deNotas struct {
	sin     map[uint32]bool             // semanas en las que no hay nada que examinar
	sabidos map[string]string           // de la huella de lo aprendido, su sha256
	listas  map[string]examenes.Lista   // lo último que ha enseñado cada uno de los otros servidores
	ahora   map[string]examenes.Lista   // y lo que enseñan los que han contestado en esta vuelta, por su dirección
	escrita map[string]*acciones.Accion // la que propone este, por semana y ronda
	desde   map[string]time.Time        // desde cuándo se puede proponer
	repaso  map[uint32]time.Time        // cuándo se volvió a mirar una semana, antes de fijar qué se examina
	arranco int64                       // desde cuándo mira este servidor: de lo que se fijó antes no sabe nada
	vistas  map[uint32]bool             // semanas de las que, al fijarlas, ya se ha mirado qué aspirantes tenían aquí todos sus ficheros
	mirados map[string]bool             // los paquetes en los que ya se ha mirado si los exámenes se parecen. Solo de quien firma
	deQue   map[string]string           // de la que propone este, con qué exámenes se escribió

	distintos map[string]int           // los exámenes que se han mirado de cuentas que han dado más de uno, y cuántos de cada una y cada servidor
	varias    sync.Map                 // de cada semana, las carreras de la IA de la red que compiten (lasDeUnaSemana). Las mira otro hilo
	otras     map[uint32]*deAspirantes // lo mismo de las aspirantes, por semana (notas_aspirantes.go)
}

func (s *servidor) abrirExamenes() {
	if s.aprendido != nil && s.o.notasSolas && s.o.red.Perfil.Ensenar.Parte > 0 {
		s.examenes = examenes.NuevaGuarda(filepath.Join(s.carpetaRed(), "examenes"), s.o.red, s.reg.With("pieza", "examenes"))
	}
}

// examinar mientras viva el servidor.
func (g *gestorSillas) examinar(ctx context.Context) error {
	if g.s.examenes == nil {
		return nil
	}
	dia := time.Duration(g.s.o.red.Perfil.Dia) * time.Second
	ultimo := ""
	for {
		dice := ""
		if err := g.vueltaExamenes(ctx, time.Now().Unix()); err != nil && ctx.Err() == nil {
			dice = err.Error()
		}
		if dice != ultimo && dice != "" {
			g.s.reg.Info("al examen de una semana todavía le falta algo; lo vuelvo a intentar", "falta", dice)
		}
		ultimo = dice
		if !dormir(ctx, min(max(dia/16, 2*time.Second), time.Minute)) {
			return nil
		}
	}
}

func (g *gestorSillas) vueltaExamenes(ctx context.Context, ahora int64) error {
	if g.uno() == nil || g.libroDeReglas() == nil || g.registros() == nil {
		return nil // sin puestos no hay con qué comprobar qué se enseñó
	}
	if g.deNotas.sin == nil {
		g.deNotas.sin, g.deNotas.sabidos, g.deNotas.listas, g.deNotas.repaso = map[uint32]bool{}, map[string]string{}, map[string]examenes.Lista{}, map[uint32]time.Time{}
	}
	if g.deNotas.vistas == nil {
		g.deNotas.vistas = map[uint32]bool{}
	}
	if g.deNotas.arranco == 0 {
		g.deNotas.arranco = ahora
	}
	red, empieza := g.s.o.red, time.Now()
	var fallos []error
	var fijadas []uint32 // semanas en las que ya no cambia lo que dice cada puesto, y se pueden estar examinando
	copia := true
	for n := (ahora-red.Contratos.Genesis)/red.Perfil.Epoca() - 1; n >= 0; n-- {
		e := uint32(n)
		p := examenes.PlazosDe(red, e)
		if ahora >= p.Tope {
			break
		}
		copia = copia && !p.Fijando(ahora, int64(g.ratoDeCopia()/time.Second))
		if ahora < p.Abre {
			g.adelantarSabe(ctx, e, ahora)
			continue
		}
		if ahora < p.Cuenta { // se va bajando y comprobando todo, para que al fijarlo ya esté
			if time.Since(g.deNotas.repaso[e]) < g.cadaRepaso() {
				continue
			}
			_, err := g.loQueToca(ctx, e, p, 0)
			if fallos = append(fallos, err); err == nil {
				g.deNotas.repaso[e] = time.Now()
				g.mirarSiHayVarias(ctx, e, p)
			}
			if _, _, err := g.uno().AspirantesYPendientes(ctx, e, p.Abre); err != nil {
				fallos = append(fallos, fmt.Errorf("las aspirantes de la semana %d: %w", e, err))
			}
			continue
		}
		fijadas = append(fijadas, e)
		if !g.deNotas.vistas[e] { // lo primero: comprobar la de la IA de la red puede tardar horas, y para entonces ya se sabría a quién le toca examinar cada una
			g.deNotas.vistas[e] = true
			_, _, _ = g.uno().AspirantesYPendientes(ctx, e, p.Abre, p.Cuenta)
		}
		a := g.s.examenes.Acuerdo(e)
		if _, ya := a.Tengo(""); !ya && !g.deNotas.sin[e] {
			err := g.fijarExamen(ctx, e, p, a)
			if fallos = append(fallos, err); errors.Is(err, asiento.ErrTodavia) {
				continue // primero se comprueba la que vale: las demás, cuando ya se sabe cuál es
			}
		}
		g.mirarSiHayVarias(ctx, e, p)
		fallos = append(fallos, g.fijarAspirantes(ctx, e, p, a))
	}
	g.avisarDeVarias(ahora)
	if len(fijadas) > 0 {
		g.leerListas(ctx)
		for _, e := range fijadas {
			fallos = append(fallos, g.acordar(ctx, e, ahora+int64(time.Since(empieza)/time.Second)))
		}
		if copia { // cuando se está fijando lo de otra semana, no: puede tardar, y hay cinco minutos para que los demás lean lo de este servidor
			g.copiarExamenes(ctx, ahora)
		}
	}
	for _, x := range g.s.examenes.Guardas() {
		fallos = append(fallos, x.Corregir(ctx, g.s.corregir))
	}
	return errors.Join(fallos...)
}

// lasDeUnaSemana son las carreras de la IA de la red con trabajo en una semana, si hay más de una: la primera, la que vale.
type lasDeUnaSemana struct {
	l       []asiento.Compite
	mirado  time.Time // cero: todavía no se sabe
	mirando bool
}

// cadaRepaso es cada cuánto se vuelve a mirar lo que puede haber cambiado de una semana.
func (g *gestorSillas) cadaRepaso() time.Duration {
	return min(max(time.Duration(g.s.o.red.Perfil.Dia)*time.Second/8, 5*time.Second), time.Hour)
}

// mirarSiHayVarias averigua si en una semana hay más de una carrera con trabajo, hasta que tiene nota. En otro hilo: comprobar las que no valen puede tardar horas, y ni el examen ni la nota esperan a eso.
func (g *gestorSillas) mirarSiHayVarias(ctx context.Context, e uint32, p examenes.Plazos) {
	x, _ := g.deNotas.varias.Load(e)
	v, _ := x.(lasDeUnaSemana)
	if v.mirando || time.Since(v.mirado) < g.cadaRepaso() {
		return
	}
	v.mirando = true
	g.deNotas.varias.Store(e, v)
	puesto := g.uno()
	go func() {
		v.mirando = false
		if x, err := g.s.cadena.Aprobado(ctx, notas.Clave(e)); err == nil && x.Cuando != 0 {
			v.l, v.mirado = nil, time.Now() // ya no hay nada que corregir
		} else if l, err2 := puesto.LasQueCompiten(ctx, e, p.Abre); err == nil && err2 == nil {
			v.l, v.mirado = l, time.Now()
		}
		g.deNotas.varias.Store(e, v)
	}()
}

// avisarDeVarias pone en la página Estado, y en el registro, las semanas en las que hay más de una carrera con trabajo: qué puesto abrió cada una y cuál vale. No para la nota, que sale sola. Es para que las personas que llevan los puestos sepan que
// una se la puede haber inventado quien la abrió, y que si es la que vale todavía la pueden corregir.
func (g *gestorSillas) avisarDeVarias(ahora int64) {
	var l []string
	g.deNotas.varias.Range(func(e, x any) bool {
		v := x.(lasDeUnaSemana)
		if ahora >= examenes.PlazosDe(g.s.o.red, e.(uint32)).Tope {
			g.deNotas.varias.Delete(e)
		} else if len(v.l) > 1 {
			acordada := ""
			if g.s.examenes != nil {
				q, _ := g.s.examenes.De(e.(uint32))
				acordada = q.Encargo.Carrera
			}
			l = append(l, hayVarias(e.(uint32), v.l, acordada))
		}
		return true
	})
	slices.Sort(l)
	if p := g.uno(); p != nil {
		p.Avisar("varias_carreras", strings.Join(l, "; "))
	}
}

// hayVarias lo dice. La página saca de aquí la semana y los puestos (web/src/paginas/estado.ts). acordada es la que se examina, si ya se sabe: va delante aunque otra vaya antes por su orden, que es que se enseñó cuando ya estaba fijado.
func hayVarias(e uint32, l []asiento.Compite, acordada string) string {
	porque := "que va antes esa semana"
	if i := slices.IndexFunc(l, func(c asiento.Compite) bool { return c.Carrera == acordada }); i > 0 {
		porque, l = "que es la que conocían los puestos cuando se fijó qué se examina", slices.Concat(l[i:i+1], l[:i], l[i+1:])
	}
	var cs []string
	for _, c := range l {
		cs = append(cs, fmt.Sprintf("la %.12s…, que abrió el puesto %d", c.Carrera, c.Puesto))
	}
	n := len(cs) - 1
	return fmt.Sprintf("en la semana %d hay %d carreras con trabajo: %s y %s. Vale la primera, la del puesto %d, %s. Si no es la buena, tres puestos pueden vetar su nota y seis firmar la de otra", e, n+1, strings.Join(cs[:n], ", "), cs[n], l[0].Puesto, porque)
}

// compite dice si una carrera es de las que tienen trabajo esa semana. sabe es falso si todavía no se ha podido mirar.
func (g *gestorSillas) compite(e uint32, carrera string) (si, sabe bool) {
	x, _ := g.deNotas.varias.Load(e)
	v, _ := x.(lasDeUnaSemana)
	return slices.ContainsFunc(v.l, func(c asiento.Compite) bool { return c.Carrera == carrera }), !v.mirado.IsZero()
}

// tocaExaminar es todo lo que dice qué se examina de una semana y a quién se sortea. Falta el azar, que sale después.
type tocaExaminar struct {
	encargo  examenes.Encargo
	conocida []libro.DePuesto
	unidades map[common.Address]int64
}

// loQueToca dice qué se examina de una semana, con lo que se conocía aquí a una hora (0: con todo lo que se conoce ahora). nil si no hay nada.
func (g *gestorSillas) loQueToca(ctx context.Context, e uint32, p examenes.Plazos, sabido int64) (*tocaExaminar, error) {
	if x, err := g.s.cadena.Aprobado(ctx, notas.Clave(e)); err != nil || x.Cuando != 0 {
		g.deNotas.sin[e] = err == nil // ya tiene nota
		return nil, err
	}
	x, err := g.uno().ParaExaminar(ctx, e, p.Abre, sabido)
	if err != nil {
		return nil, fmt.Errorf("semana %d: %w", e, err)
	}
	if x == nil { // aquí no constaba ninguna. Antes de fijarlo todavía puede aparecer; después, solo por lo que digan los demás
		g.deNotas.sin[e] = sabido > 0
		return nil, nil
	}
	t, err := g.encargoDe(ctx, e, p, x)
	if err == nil && t == nil {
		g.deNotas.sin[e] = sabido > 0 // no se ha aprendido nada nuevo
	}
	return t, err
}

// encargoDe escribe el encargo de la carrera de la IA de la red. nil si no ha aprendido nada nuevo.
func (g *gestorSillas) encargoDe(ctx context.Context, e uint32, p examenes.Plazos, x *asiento.Examinable) (*tocaExaminar, error) {
	s, red := g.s, g.s.o.red
	if err := s.vig.Refrescar(ctx); err != nil { // lo que se usaba a esa hora solo se sabe leyéndolo después
		return nil, err
	}
	ia, antes, err := g.loQueUsaba(ctx, e, p.Abre)
	if err != nil {
		return nil, err
	}
	if antes != "" {
		if h, err := s.huellaDe(ctx, antes); err != nil || h == x.Huella {
			return nil, err
		}
	}
	despues, err := g.loAprendido(ctx, x.Carrera, x.Apunte, x.Huella)
	if err != nil {
		return nil, fmt.Errorf("no consigo lo que se aprendió en la semana %d: %w", e, err)
	}
	conocida, err := g.uno().Conocen(ctx, e)
	if err != nil {
		return nil, fmt.Errorf("semana %d: %w", e, err)
	}
	enc := examenes.Encargo{V: 1, Red: strings.ToLower(red.Contratos.Liquidador), Semana: e, Carrera: x.Carrera, Apunte: x.Apunte, Huella: x.Huella, Antes: antes, Despues: despues, Ronda: p.Ronda(), Preguntas: red.Perfil.Cuantas(), Fuera: red.Perfil.CuantasFuera(), Ia: ia, Tareas: g.practicaba(x.Carrera)}
	return &tocaExaminar{enc, conocida, x.Unidades}, nil
}

// fijarExamen dice qué se examinaría aquí de una semana, con lo que se conocía en Cuenta, y a quién le toca, con el azar que sale después. Casi siempre les sale lo mismo a los nueve; si no, acaban en lo mismo por vueltas (examenes.Acuerdo). Lo que enseñe desde entonces quien
// lleva la carrera no cambia nada: cuando lo cambiaba, el puesto que iba el primero enseñaba un paso más el último día, los exámenes que había se olvidaban y se ponía la nota él.
func (g *gestorSillas) fijarExamen(ctx context.Context, e uint32, p examenes.Plazos, a *examenes.Acuerdo) error {
	x, err := g.loQueToca(ctx, e, p, p.Cuenta)
	if err != nil || x == nil {
		return err
	}
	v, err := g.s.azar.Pedir(ctx, p.Ronda())
	if err != nil {
		return err
	}
	a.Digo(examenes.Sortea(x.encargo, v.Azar, x.conocida, x.unidades))
	g.s.reg.Info("ya se ha fijado qué se examinaría de una semana", "semana", e, "carrera", x.encargo.Carrera, "apunte", x.encargo.Apunte)
	return nil
}

// acordar da un paso con los demás puestos en lo que se examina de una semana, y abre lo que ya esté acordado.
func (g *gestorSillas) acordar(ctx context.Context, e uint32, ahora int64) error {
	s, p := g.s, examenes.PlazosDe(g.s.o.red, e)
	var mio [tipos.NumPuestos]bool
	var dicen [tipos.NumPuestos]*examenes.Fija
	for i := range tipos.NumPuestos {
		mio[i] = g.esMio(i)
		if l, hay := g.deNotas.ahora[g.baseDe(i)]; hay && !mio[i] {
			dicen[i] = l.Fija(e)
		}
	}
	a := s.examenes.Acuerdo(e)
	acordado, err := a.Paso(p, ahora, mio, dicen, func(ronda uint64) ([32]byte, error) {
		v, err := s.azar.Pedir(ctx, ronda)
		return v.Azar, err
	}, func(f examenes.Fijado, entonces, antes bool) bool {
		err := g.tambienVale(ctx, e, p, a, f, entonces, antes)
		if err != nil {
			s.reg.Info("otro puesto dice que se examine otra cosa, y aquí no se puede comprobar", "semana", e, "aspirante", f.Encargo.Aspirante, "carrera", f.Encargo.Carrera, "error", err)
		}
		return err == nil
	})
	fallos := []error{err}
	for _, f := range acordado {
		fallos = append(fallos, g.abrirExamen(f))
	}
	return errors.Join(fallos...)
}

// tambienVale comprueba lo que se examinaría en otro puesto y aquí no salió: que se pudiera pagar, y que de ahí salgan el mismo encargo y el mismo sorteo. entonces: y además, que aquí ya se conociera en Cuenta. antes: y que no sea una carrera que va detrás de la de aquí.
func (g *gestorSillas) tambienVale(ctx context.Context, e uint32, p examenes.Plazos, a *examenes.Acuerdo, f examenes.Fijado, entonces, antes bool) (err error) {
	c, sabido := f.Encargo, int64(0)
	if entonces {
		sabido = p.Cuenta
	}
	mia, hay := a.Tengo(c.Aspirante)
	va := func() error {
		if !antes || !hay || mia.Encargo.Carrera == c.Carrera {
			return nil
		}
		si, err := g.uno().VaAntes(ctx, e, c.Aspirante, asiento.Examinable{Carrera: c.Carrera, Apunte: c.Apunte}, asiento.Examinable{Carrera: mia.Encargo.Carrera, Apunte: mia.Encargo.Apunte})
		if err == nil && !si {
			err = fmt.Errorf("aquí se examinaría la carrera %.12s…, que va antes", mia.Encargo.Carrera)
		}
		return err
	}
	if c.Aspirante == "" { // comprobarla puede tardar horas: eso, después
		if err := va(); err != nil {
			return err
		}
	}
	var t *tocaExaminar
	if c.Aspirante == "" {
		x, err2 := g.uno().Examinar(ctx, e, p.Abre, c.Carrera, c.Apunte, sabido)
		if err = err2; err == nil {
			t, err = g.encargoDe(ctx, e, p, x)
		}
	} else if red, hay := a.Tengo(""); !hay {
		err = errors.New("no se sabe qué se examina de la IA de la red")
	} else {
		x, err2 := g.uno().ExaminarAspirante(ctx, e, p.Abre, c.Aspirante, c.Carrera, c.Apunte, sabido)
		if err = err2; err == nil {
			t, err = g.encargoDeAspirante(ctx, e, p, red.Encargo, *x)
		}
	}
	if err != nil {
		return err
	}
	v, err := g.s.azar.Pedir(ctx, p.Ronda())
	if err != nil {
		return err
	}
	if t == nil || examenes.Sortea(t.encargo, v.Azar, t.conocida, t.unidades).Huella() != f.Huella() {
		return errors.New("con esa carrera aquí sale otro encargo, u otro sorteo")
	}
	return va() // ya comprobada, puede verse que no duró lo que parecía
}

// abrirExamen que ya se ha acordado: desde ahora se llama a quien le toca.
func (g *gestorSillas) abrirExamen(f examenes.Fijado) error {
	s, e := g.s, f.Encargo
	los := s.examenes.Para(e.Aspirante)
	era, ya := los.De(e.Semana)
	if ya && era.Fijado().Huella() == f.Huella() {
		return nil
	}
	if err := los.Abrir(f); err != nil {
		return err
	}
	if ya {
		s.reg.Warn("lo que se examina de una semana, o a quién le toca, era otra cosa: los puestos han quedado en esta", "semana", e.Semana, "aspirante", e.Aspirante, "carrera_de_antes", era.Encargo.Carrera, "tocaba", primeras(era, examenes.PorTanda))
	}
	q, _ := los.De(e.Semana)
	s.reg.Info("ya se sabe qué se examina de una semana, y a quién le toca", "semana", e.Semana, "aspirante", e.Aspirante, "carrera", e.Carrera, "ronda", e.Ronda, "preguntas", e.Total(), "suyas", e.Suyas, "fuera", e.Fuera, "partida_es", e.PartidaEs, "respaldo", e.Respaldo, "toca", primeras(q, 2*examenes.PorTanda), "por_tandas", q.Conocidas, "en_total", len(q.Orden))
	return nil
}

// primeras cuentas de un sorteo, para el registro.
func primeras(s examenes.Semana, cuantas int) string {
	return strings.Join(s.Orden[:min(len(s.Orden), cuantas)], " ")
}

// adelantarSabe va cogiendo lo aprendido en cuanto acaba la semana: una mesa no guarda para siempre lo de cada paso.
func (g *gestorSillas) adelantarSabe(ctx context.Context, e uint32, ahora int64) {
	r, p := g.libroDeReglas(), g.uno()
	if r == nil || p == nil {
		return
	}
	for _, u := range g.registros().DeLaSemana(r.InicioEpoca(e)*1000, r.FinEpoca(e)*1000) {
		if x := p.UltimoPaso(u.Registros, e, ahora); x != nil && g.deNotas.sabidos[x.Huella] == "" && p.CarreraVale(ctx, u.Conf.ID, x.ID) == nil {
			g.loAprendido(ctx, u.Conf.ID, x.ID, x.Huella) // si no, a la próxima
		}
	}
}

// loAprendido consigue lo que había aprendido una carrera en un paso, lo deja en la puerta y dice su sha256. De este disco, si la mesa está aquí; de las demás mesas; o de otro puesto que ya lo tenga.
func (g *gestorSillas) loAprendido(ctx context.Context, carrera, apunte, huella string) (string, error) {
	s := g.s
	if sha := g.deNotas.sabidos[huella]; sha != "" {
		if _, err := s.aprendido.Leer(sha); err == nil {
			return sha, nil
		}
	}
	vale := func(b []byte) (string, error) {
		if h, err := aprendido.Huella(b); err != nil || h != huella {
			return "", errors.Join(errors.New("no es lo que había aprendido esa carrera"), err)
		}
		if g.registros() != nil { // los mismos números se pueden dar con otra cabecera, y entonces cada puesto examinaría otro fichero
			h, err := g.registros().HastaDe(carrera, apunte)
			if err == nil {
				b, err = h.Limpio(b)
			}
			if err != nil {
				return "", err
			}
		}
		g.deNotas.sabidos[huella] = sobre.ID(b)
		return sobre.ID(b), s.aprendido.Conservar(b)
	}
	for _, d := range ensenar.Carreras(s.carpetaRed()) {
		if h, b, err := carreras.DeCarpeta(d, apunte); err == nil && h.Conf.ID == carrera {
			return vale(b)
		}
	}
	c, fin := context.WithTimeout(ctx, ratoDeMesas)
	b, err := s.deAlgunaMesa(c, carrera, apunte, huella)
	fin()
	if err == nil {
		var sha string
		if sha, err = vale(b); err == nil {
			return sha, nil
		}
	}
	for _, l := range g.deNotas.listas { // después, los que lo han dicho los otros servidores. De cada uno, el primero: con una lista de miles que no existen, uno tenía a los demás días enteros buscándolos
		es := l.Encargos()
		i := slices.IndexFunc(es, func(x examenes.Encargo) bool { return x.Huella == huella })
		if i < 0 {
			continue
		}
		if b, err := s.bajadas.DeCualquiera(ctx, es[i].Despues, ""); err == nil {
			if sha, err := vale(b); err == nil {
				return sha, nil
			}
		}
	}
	return "", fmt.Errorf("no lo da nadie: %w", err)
}

// ratoDeMesas es lo que se busca de cada vez en las mesas lo aprendido en una carrera: si no lo da ninguna, lo demás no espera detrás. Variable para probarlo.
var ratoDeMesas = 10 * time.Minute

// Las mesas a las que se pregunta a la vez, y las que mandan a la vez lo aprendido, que son muchos MB y se quedan en la memoria hasta que llegan enteros.
const mesasALaVez, mandanALaVez = 4, 2

// deAlgunaMesa pide a las mesas anunciadas lo que había aprendido una carrera, y da lo primero que lo sea. A varias a la vez: las anuncia cualquiera, y con unas decenas que goteen no se llegaría a la buena.
func (s *servidor) deAlgunaMesa(ctx context.Context, carrera, apunte, huella string) (sale []byte, err error) {
	c := carreras.ClienteDeMesas(s.o.red.Perfil.Nombre == "local")
	defer c.CloseIdleConnections()
	ctx, basta := context.WithCancel(ctx)
	defer basta()
	pide := func(u string, manda chan struct{}) ([]byte, error) {
		h, err := carreras.En(ctx, c, u, carrera, apunte)
		if err != nil {
			return nil, err
		}
		select {
		case manda <- struct{}{}:
			defer func() { <-manda }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		b, err := h.DeMesa(ctx, c, u)
		if err != nil {
			return nil, err
		}
		if x, err := aprendido.Huella(b); err != nil || x != huella {
			return nil, errors.Join(errors.New("no es lo que había aprendido esa carrera"), err)
		}
		return b, nil
	}
	var mu sync.Mutex
	var w sync.WaitGroup
	var fallos []error
	turno, manda := make(chan struct{}, mesasALaVez), make(chan struct{}, mandanALaVez)
	for _, u := range s.mesas(ctx) { // las anunciadas salen cada vez por un orden: si no da tiempo a preguntar a todas, a la próxima les toca a otras
		w.Go(func() {
			turno <- struct{}{}
			defer func() { <-turno }()
			if ctx.Err() != nil {
				return
			}
			b, err := pide(strings.TrimRight(u, "/"), manda)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
			} else if sale == nil {
				sale = b
				basta()
			}
		})
	}
	w.Wait()
	if sale == nil {
		return nil, cmp.Or(errors.Join(fallos...), errors.New("no hay ninguna mesa anunciada"))
	}
	return sale, nil
}

// otrosServidores son las direcciones de los puestos que no lleva este, una por servidor.
func (g *gestorSillas) otrosServidores() (l []string) {
	vistas := map[string]bool{}
	for i := range tipos.NumPuestos {
		u := g.s.sil.URL(i)
		base := strings.TrimSuffix(u, fmt.Sprintf("/a%d", i+1))
		if u == "" || g.esMio(i) || vistas[base] {
			continue
		}
		vistas[base] = true
		l = append(l, u)
	}
	return l
}

// leerListas pregunta a los demás servidores, a todos a la vez, qué examinan y qué dicen que hay que examinar. Lo que han contestado esta vez queda en ahora, por la dirección de cada uno: el que no contesta no dice nada.
func (g *gestorSillas) leerListas(ctx context.Context) {
	h := enlace.NuevoHTTP(g.s.o.red.Perfil.Nombre == "local")
	espera := min(max(time.Duration(g.s.o.red.Perfil.Dia)*time.Second/12, 3*time.Second), 15*time.Second) // en media vuelta hay que poder leerlos varias veces
	g.deNotas.ahora = map[string]examenes.Lista{}
	var mu sync.Mutex
	var w sync.WaitGroup
	for _, u := range g.otrosServidores() {
		w.Go(func() {
			c, fin := context.WithTimeout(ctx, espera)
			defer fin()
			if l, err := examenes.Ver(c, h, u); err == nil {
				mu.Lock()
				defer mu.Unlock()
				g.deNotas.listas[u], g.deNotas.ahora[u[:strings.LastIndex(u, "/")]] = l, l
			}
		})
	}
	w.Wait()
}

// maxCopia es lo más que se le da a cada servidor en cada vuelta, entre todos los exámenes que se le piden: con una línea lenta, uno grande tarda unos minutos. Variable para probarlo.
var maxCopia = 5 * time.Minute

func (g *gestorSillas) ratoDeCopia() time.Duration {
	return min(max(time.Duration(g.s.o.red.Perfil.Dia)*time.Second/8, 5*time.Second), maxCopia)
}

// copiarExamenes pide a los demás puestos los que aquí falten. Quien contesta se los da a todos, pero alguno puede haber estado apagado. A cada servidor, uno de cada cuenta en cada vuelta y un rato entre todos: uno malo que repitiera mil veces el mismo renglón, y lo mandara a gotas,
// dejaba a los demás días sin corregir nada ni acordar nada.
func (g *gestorSillas) copiarExamenes(ctx context.Context, ahora int64) {
	h := enlace.NuevoHTTP(g.s.o.red.Perfil.Nombre == "local")
	for _, u := range g.otrosServidores() {
		baja, fin := context.WithTimeout(ctx, g.ratoDeCopia())
		pedido := map[string]bool{}
		for _, x := range g.deNotas.ahora[u[:strings.LastIndex(u, "/")]].Examenes {
			los, hay := g.s.examenes.La(x.Encargo.Aspirante)
			if !hay {
				continue
			}
			mia, ok := los.De(x.Encargo.Semana)
			if !ok || mia.Encargo != x.Encargo || !x.Abierto {
				continue
			}
			for _, f := range x.Tengo {
				este := fmt.Sprint(x.Encargo.Semana, " ", x.Encargo.Aspirante, " ", f.Cuenta)
				if pedido[este] || baja.Err() != nil {
					continue
				}
				if los.Otro(x.Encargo.Semana, f) {
					pedido[este] = true
					if err := g.elQueCuenta(ctx, baja, h, u, los, mia, f); err != nil {
						g.s.reg.Info("no consigo mirar el otro examen de una cuenta que ha dado dos", "de", u, "cuenta", f.Cuenta, "error", err)
					}
					continue
				}
				if _, err := los.LeToca(x.Encargo.Semana, f.Cuenta, ahora); err != nil || f.Es(x.Encargo) != nil {
					continue
				}
				pedido[este] = true
				b, err := examenes.Bajar(baja, h, u, x.Encargo.Semana, f.Cuenta, x.Encargo.Aspirante)
				if err == nil {
					err = los.Recibir(x.Encargo.Semana, f, b, ahora)
				}
				if err != nil {
					g.s.reg.Info("no consigo copiar un examen de otro puesto", "de", u, "cuenta", f.Cuenta, "error", err)
				}
			}
		}
		fin()
	}
}

// maxDistintos son los exámenes distintos de una misma cuenta y semana que se le miran a cada servidor: con una cuenta suya, un puesto malo podría enseñar los que quisiera, y corregir cada uno cuesta. Va por servidor para que no les gaste el sitio a los de los demás.
const maxDistintos = 3

// elQueCuenta mira el examen de una cuenta que tiene otro puesto y es distinto del que hay aquí, y si es el que cuenta se queda con él (examenes.CuentaAntes). baja: lo que queda para pedirle cosas a ese puesto.
func (g *gestorSillas) elQueCuenta(ctx, baja context.Context, h *http.Client, u string, los *examenes.Guarda, mia examenes.Semana, f examenes.Firmado) error {
	e, d := mia.Encargo, &g.deNotas
	if d.distintos == nil || len(d.distintos) > 10_000 {
		d.distintos = map[string]int{}
	}
	este, suyos := fmt.Sprint(e.Semana, " ", e.Aspirante, " ", f.Sha256), fmt.Sprint(e.Semana, " ", e.Aspirante, " ", f.Cuenta, " ", u)
	if d.distintos[este] > 0 || d.distintos[suyos] >= maxDistintos || f.Es(e) != nil {
		return nil
	}
	d.distintos[suyos]++
	z, err := examenes.Bajar(baja, h, u, e.Semana, f.Cuenta, e.Aspirante)
	if err != nil {
		return err
	}
	b, err := examenes.Abrir(z)
	if err == nil {
		err = examenes.Revisar(e, f, b)
	}
	if err != nil {
		return err
	}
	cs, err := g.s.corregir(ctx, mia.AzarDe(), [][]byte{b})
	if err != nil {
		return err
	}
	d.distintos[este]++
	_, err = los.Cambiar(e.Semana, f, b, cs[0])
	return err
}

type corrector func(ctx context.Context, az [32]byte, l [][]byte) ([]examenes.Corregido, error)

// corregir unos exámenes con el corrector de la red. Cada uno, una sola vez en este servidor.
func (s *servidor) corregir(ctx context.Context, az [32]byte, l [][]byte) ([]examenes.Corregido, error) {
	r, faltan, cuales := make([]examenes.Corregido, len(l)), [][]byte{}, []int{}
	for i, b := range l {
		c, ya := examenes.Corregido{}, false
		if s.examenes != nil {
			c, ya = s.examenes.Corregida(az, sobre.ID(b))
		}
		if r[i] = c; !ya {
			faltan, cuales = append(faltan, b), append(cuales, i)
		}
	}
	if len(faltan) == 0 {
		return r, nil
	}
	corrige := s.corrige
	if corrige == nil {
		corrige = s.corregirConPython
	}
	cs, err := corrige(ctx, az, faltan)
	if err != nil {
		return nil, err
	}
	for i, c := range cs {
		r[cuales[i]] = c
	}
	return r, nil
}

func (s *servidor) corregirConPython(ctx context.Context, az [32]byte, l [][]byte) ([]examenes.Corregido, error) {
	e, err := s.entornoPython(ctx)
	if err != nil {
		return nil, err
	}
	return carreras.Corregir(ctx, e, az, l, s.o.red.Perfil.Nombre == "local", func(ctx context.Context, id string) ([]byte, error) {
		a, err := s.aspirante(ctx, id)
		return a.Fichero(), err
	})
}

// --- La nota ---

// rondaNota es una ocasión de reunir seis firmas de la misma. Si no se consigue, caduca y en la siguiente empieza otro puesto.
type rondaNota struct {
	n, caduca int64
	turno     time.Duration
}

func rondaDeNota(p examenes.Plazos, ahora, dia int64) rondaNota {
	largo := max(4*dia, 30)
	n := (ahora - p.Abre) / largo
	return rondaNota{n, min(p.Abre+(n+1)*largo, p.Tope), min(max(time.Duration(dia)*time.Second/4, 5*time.Second), time.Hour)}
}

// esperaPlazo es lo que se espera, en segundos, cuando una nota se cierra porque se ha acabado un plazo y no porque estén los primeros del sorteo. Hasta ese momento los puestos no se podían copiar los exámenes: si al
// que falta se le cortó la entrega, puede estar en uno solo.
func esperaPlazo(dia int64) int64 { return min(600, dia/2) }

// entran son los exámenes de la nota que se puede proponer, o firmar, a una hora; nil si hay que esperar. Los primeros del sorteo no esperan nada: entran a cualquiera.
func entran(s examenes.Semana, p examenes.Plazos, dia, ahora int64) []*examenes.Recibido {
	return s.Cierre(p, ahora-esperaPlazo(dia))
}

// lugar de un puesto en esa ronda: a quien le toca proponer antes, contando desde 0.
func (r rondaNota) lugar(semana uint32, i int) int {
	return int(((int64(i)-r.n-int64(semana))%tipos.NumPuestos + tipos.NumPuestos) % tipos.NumPuestos)
}

// laAccion es la que aprueba una nota que nadie ha pedido. Solo hay una forma de escribirla: quien la propone no elige ni el motivo ni la fecha.
func laAccion(n notas.Nota, base string, caduca int64) *acciones.Accion {
	sha := sobre.ID(n.Fichero())
	motivo := fmt.Sprintf("Cuánto mejoró la IA en la semana %d, según los exámenes de los ordenadores que enseñan", n.Semana)
	if n.Aspirante != "" {
		motivo = fmt.Sprintf("Cuánto mejoró la aspirante %.12s… en la semana %d, y cuánto supera a la IA de la red, según los exámenes de los ordenadores que enseñan", n.Aspirante, n.Semana)
	}
	switch {
	case n.Empeora && n.Aspirante != "":
		motivo += ". Nada, porque contesta peor en lo que practica la IA de la red, o en lo que nadie practica"
	case n.Empeora:
		motivo += ". Nada, porque en lo que nadie practica contesta peor"
	}
	return &acciones.Accion{V: 1, Red: n.Red, Nota: &acciones.Nota{Semana: n.Semana, Sha256: sha, Direccion: notas.Direccion(base+"/v1/ficheros", sha, n.Aspirante)}, Motivo: motivo, Caduca: time.Unix(caduca, 0).UTC()}
}

// baseDe un puesto: la dirección de su servidor.
func (g *gestorSillas) baseDe(i int) string {
	base, si := strings.CutSuffix(g.s.sil.URL(i), fmt.Sprintf("/a%d", i+1))
	if !si {
		return ""
	}
	return base
}

// notasSolas son las notas que los puestos de este servidor pueden firmar sin que nadie se las permita, por el orden en que tienen que intentarlo: las que ya enseña firmadas otro puesto, y la de
// este servidor si le ha llegado el turno y no hay otra.
func (g *gestorSillas) notasSolas(ctx context.Context, vistos [tipos.NumPuestos]acciones.Visto, abiertas [tipos.NumPuestos]*sillaAbierta) (l []acciones.Accion, err error) {
	if g.s.examenes == nil {
		return nil, nil
	}
	ahora, err := g.s.cadena.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	var fallos []error
	for _, los := range g.s.examenes.Guardas() {
		for _, s := range los.Todas() {
			x, err := g.notaDeSemana(ctx, s, ahora, vistos, abiertas)
			l, fallos = append(l, x...), append(fallos, err)
		}
	}
	return l, errors.Join(fallos...)
}

// propone dice si a un servidor le toca ya proponer la suya: hace tanto que tiene los exámenes. Si hay otra a la vista espera algo más, por si se puede firmar esa; pero solo eso, porque un puesto malo podría
// enseñar una distinta cada vez.
func (r rondaNota) propone(lugar int, hayOtra bool, hace time.Duration) bool {
	if hayOtra {
		lugar += 3
	}
	return hace >= time.Duration(lugar)*r.turno
}

// deOtros son las que ya enseñan firmadas los puestos para esta ronda, primero la del que va antes. De cada puesto, una: en una ronda no firma más, y repetir la cuenta de cada una cuesta. aspirante: de cuál,
// si no es de la IA de la red.
func (g *gestorSillas) deOtros(vistos [tipos.NumPuestos]acciones.Visto, semana uint32, r rondaNota, aspirante ...string) (l []acciones.Accion) {
	de := strings.Join(aspirante, "")
	lugar := map[string]int{}
	for _, v := range vistos {
		for _, x := range v.Acciones {
			if x.Firma == "" || x.Accion == nil || x.Accion.Nota == nil || x.Accion.Nota.Semana != semana || x.Accion.Nota.Aspirante() != de || x.Accion.Caduca.Unix() != r.caduca {
				continue
			}
			es := string(x.Accion.Fichero())
			for i := range tipos.NumPuestos {
				if b := g.baseDe(i); b != "" && strings.HasPrefix(x.Accion.Nota.Direccion, b+"/") {
					if _, ya := lugar[es]; !ya {
						lugar[es] = r.lugar(semana, i)
						l = append(l, *x.Accion)
					}
					break
				}
			}
			break
		}
	}
	slices.SortStableFunc(l, func(a, b acciones.Accion) int { return lugar[string(a.Fichero())] - lugar[string(b.Fichero())] })
	return l
}

// tieneNota dice si en la cadena ya hay una nota de esa semana, aprobada o anunciada y que nadie ha parado.
func (g *gestorSillas) tieneNota(ctx context.Context, semana uint32, aspirante string, ahora int64, abiertas [tipos.NumPuestos]*sillaAbierta) (bool, error) {
	if x, err := g.s.cadena.Aprobado(ctx, notas.ClaveDe(aspirante, semana)); err != nil || x.Cuando != 0 {
		return err == nil, err
	}
	for _, a := range abiertas {
		if a != nil && a.mesa != nil { // con preguntar por una basta: la cadena es la misma para todas
			return a.mesa.HayAnunciada(ctx, func(c cadena.Accion) bool {
				n, es := acciones.NotaDeAccion(g.s.o.red, c, ahora)
				return es && n.Semana == semana && n.Aspirante() == aspirante
			})
		}
	}
	return false, nil
}

func (g *gestorSillas) notaDeSemana(ctx context.Context, s examenes.Semana, ahora int64, vistos [tipos.NumPuestos]acciones.Visto, abiertas [tipos.NumPuestos]*sillaAbierta) (l []acciones.Accion, err error) {
	red, semana, aspirante := g.s.o.red, s.Encargo.Semana, s.Encargo.Aspirante
	p := examenes.PlazosDe(red, semana)
	if ahora < p.Abre || ahora >= p.Tope {
		return nil, nil
	}
	ya, err := g.tieneNota(ctx, semana, aspirante, ahora, abiertas)
	if err != nil {
		return nil, err
	}
	g.s.examenes.Para(aspirante).ConNota(semana, ya)
	if ya {
		return nil, nil
	}
	r := rondaDeNota(p, ahora, red.Perfil.Dia)
	if ahora >= r.caduca-min(red.Perfil.Dia/2, 60) {
		return nil, nil // ya no da tiempo: en la siguiente
	}
	d, clave := &g.deNotas, fmt.Sprint(aspirante, " ", semana, " ", r.n)
	if d.escrita == nil {
		d.escrita, d.desde = map[string]*acciones.Accion{}, map[string]time.Time{}
	}
	l = g.deOtros(vistos, semana, r, aspirante)
	// La de este servidor.
	los := entran(s, p, red.Perfil.Dia, ahora)
	if los == nil {
		return l, nil
	}
	if _, ya := d.desde[clave]; !ya {
		d.desde[clave] = time.Now()
	}
	base, lugar := "", tipos.NumPuestos
	for i := range tipos.NumPuestos {
		if q := r.lugar(semana, i); g.esMio(i) && q < lugar && g.baseDe(i) != "" {
			base, lugar = g.baseDe(i), q
		}
	}
	if base == "" || !r.propone(lugar, len(l) > 0, time.Since(d.desde[clave])) {
		return l, nil
	}
	a, err := d.laEscrita(clave, s, los, func() (*acciones.Accion, error) { return g.escribirNota(s, los, base, r.caduca) })
	if err != nil {
		return l, err
	}
	return append(l, *a), nil
}

// laEscrita es la nota que propone este servidor en una ronda. Se escribe una vez, y otra si cambia lo que se examina o qué exámenes entran: antes seguía proponiendo la vieja hasta la ronda siguiente, cuatro DIA después.
func (d *deNotas) laEscrita(clave string, s examenes.Semana, entran []*examenes.Recibido, escribe func() (*acciones.Accion, error)) (*acciones.Accion, error) {
	que := s.Fijado().Huella()
	for _, r := range entran {
		que += " " + r.Sha256
	}
	if d.escrita[clave] != nil && d.deQue[clave] == que {
		return d.escrita[clave], nil
	}
	a, err := escribe()
	if err != nil {
		return nil, err
	}
	if d.deQue == nil {
		d.deQue = map[string]string{}
	}
	d.escrita[clave], d.deQue[clave] = a, que
	return a, nil
}

// escribirNota junta los exámenes en un paquete, escribe la nota que sale de ellos y deja las dos cosas en la puerta.
func (g *gestorSillas) escribirNota(s examenes.Semana, entran []*examenes.Recibido, base string, caduca int64) (*acciones.Accion, error) {
	e := s.Encargo
	p := examenes.Paquete{Encargo: e, Examenes: map[string][]byte{}}
	var salen []examenes.Corregido
	for _, r := range entran {
		b, err := g.s.examenes.Para(e.Aspirante).Leer(e.Semana, r.Cuenta)
		if err != nil {
			return nil, err
		}
		p.Firmas, p.Examenes[r.Cuenta], salen = append(p.Firmas, r.Firmado), b, append(salen, *r.Nota)
	}
	b, err := p.Fichero()
	if err != nil {
		return nil, err
	}
	m, hay := examenes.Sale(salen)
	if !hay {
		return nil, errors.New("con esos exámenes no hay nota")
	}
	n := notas.Nota{V: 1, Red: e.Red, Semana: e.Semana, Carrera: e.Carrera, Apunte: e.Apunte, Antes: e.Antes, Despues: e.Despues, Ronda: e.Ronda, Examen: sobre.ID(b), Donde: base + "/v1/ficheros/" + sobre.ID(b), Mejora: m.Mejora, Aspirante: e.Aspirante, Supera: m.Supera, Respaldo: e.Respaldo, Empeora: m.Empeora}
	if err := g.s.aprendido.ConservarNota(n.Fichero(), b); err != nil {
		return nil, err
	}
	g.s.reg.Info("propongo la nota de una semana", "semana", e.Semana, "aspirante", e.Aspirante, "examenes", len(salen), "mejora_milesimas", m.Mejora, "supera_milesimas", m.Supera, "empeora_en_lo_demas", m.Empeora)
	return laAccion(n, base, caduca), nil
}

// siNoSeParecen apunta, una vez por paquete, si dos exámenes de una nota contestan cosas distintas. Con tarjetas de distinto modelo pasa casi siempre: por eso no es un aviso, dice cuándo conviene mirarlo, y no señala a nadie, que si dos se
// ponen de acuerdo el que sale distinto es el honrado. No cambia lo que se firma: quien lo lea tiene los días de aviso para mirarlo, y los puestos, para pararla.
func (g *gestorSillas) siNoSeParecen(sha string, p examenes.Paquete) {
	if g.deNotas.mirados == nil || len(g.deNotas.mirados) > 100 {
		g.deNotas.mirados = map[string]bool{}
	}
	if g.deNotas.mirados[sha] {
		return
	}
	g.deNotas.mirados[sha] = true
	for _, x := range p.Parecidos() {
		if x.Iguales < examenes.PocoParecidos {
			g.s.reg.Info("dos exámenes de una nota no se parecen. Con tarjetas de distinto modelo es lo normal, y no quiere decir que nadie haga trampas. Con dos del mismo modelo salen iguales: entonces conviene que quien tenga una los repita, y se ve cuál no sale",
				"semana", p.Encargo.Semana, "cuentas", x.A+" "+x.B, "preguntas_iguales_de_cada_100", x.Iguales, "paquete", sha)
		}
	}
}

// esLaNotaQueToca es lo que mira un puesto antes de firmar una nota que nadie ha permitido, además de repetir su cuenta. ya: otros la firmaron y la anunciaron a esa hora, y se mira si hay algo que vetar:
// seis puestos que se pongan de acuerdo no pueden callarse un examen que otros tres conocen.
func (g *gestorSillas) esLaNotaQueToca(ctx context.Context, n notas.Nota, a acciones.Accion, ahora int64, ya bool) error {
	if g.s.examenes == nil {
		return errors.New("este servidor no sigue los exámenes de cada semana")
	}
	los, ok := g.s.examenes.La(n.Aspirante)
	var s examenes.Semana
	if ok {
		s, ok = los.De(n.Semana)
	}
	if !ok {
		return acciones.AunNo(fmt.Errorf("este puesto todavía no sabe qué se examina de la semana %d", n.Semana))
	}
	e, red := s.Encargo, g.s.o.red
	if ya && n.Aspirante == "" && n.Carrera != e.Carrera { // solos, los puestos no firman otra: a esta le han dado permiso seis personas. Si es una de las que compiten, han corregido cuál vale, y aquí no hay con qué decir que esté mal
		if si, sabe := g.compite(n.Semana, n.Carrera); si {
			return nil
		} else if !sabe {
			return acciones.AunNo(fmt.Errorf("este puesto todavía no sabe qué carreras compiten en la semana %d", n.Semana))
		}
	}
	if n.Carrera != e.Carrera || n.Apunte != e.Apunte || n.Antes != e.Antes || n.Despues != e.Despues || n.Ronda != e.Ronda || n.Respaldo != e.Respaldo {
		return errors.New("no se ha examinado lo que toca esa semana, o no con las preguntas que tocan")
	}
	b, err := g.s.aprendido.Leer(n.Examen) // al repetir la cuenta se ha quedado aquí
	if err != nil {
		b, err = g.s.bajadas.DeCualquiera(ctx, n.Examen, n.Donde)
	}
	if err != nil {
		return acciones.AunNo(err)
	}
	p, err := examenes.LeerPaquete(b)
	if err != nil {
		return err
	}
	if p.Encargo != e {
		return errors.New("los exámenes no son de lo que toca esa semana")
	}
	g.siNoSeParecen(n.Examen, p)
	// Con los exámenes que trae y los que aquí ya se conocían, ¿es esta la nota que sale? Lo que ha llegado hace un momento no se le puede exigir a nadie. A la que ya está anunciada, solo lo que se conocía un DIA antes de anunciarla: para entonces
	// lo tienen todos, porque los puestos se los copian. Lo que se copia al acabarse un plazo sí se exige: para eso se espera.
	z, dia := examenes.PlazosDe(red, n.Semana), red.Perfil.Dia
	rato := max(esperaPlazo(dia)/2, 1)
	conocido := time.Now().Add(-time.Duration(min(max(dia/24, 5), rato)) * time.Second)
	if ya {
		conocido = time.Unix(ahora-dia, 0)
	}
	trae, sabidos := map[string]bool{}, s
	sabidos.Tengo = nil
	for _, f := range p.Firmas {
		if !s.Admite(z, s.Lugar(f.Cuenta), ahora) {
			return fmt.Errorf("a la cuenta %s no le tocaba examinar", f.Cuenta)
		}
		trae[f.Cuenta], sabidos.Tengo = true, append(sabidos.Tengo, &examenes.Recibido{Firmado: f, Nota: &examenes.Corregido{}}) // valen todos: se ha visto al repetir la cuenta
		los.Recibir(n.Semana, f, examenes.Comprimir(p.Examenes[f.Cuenta]), ahora)                                                // si aquí faltaba, ya no
	}
	sin := map[string]bool{} // los que están aquí y todavía no se han corregido: se hace como que valen, y si entrarían en la nota se espera a saberlo
	for _, r := range s.Tengo {
		if !trae[r.Cuenta] && time.UnixMilli(r.Visto).Before(conocido) {
			x := *r
			if x.Nota == nil {
				sin[x.Cuenta], x.Nota = true, &examenes.Corregido{}
			}
			sabidos.Tengo = append(sabidos.Tengo, &x)
		}
		i := slices.IndexFunc(p.Firmas, func(f examenes.Firmado) bool { return f.Cuenta == r.Cuenta && f.Sha256 != r.Sha256 })
		if i < 0 || r.Nota == nil {
			continue
		}
		// Esa cuenta ha dado dos distintos. Vale la nota que lleve el que cuenta; la que lleve el otro, solo si este acaba de llegar aquí.
		cs, err := g.s.corregir(ctx, s.AzarDe(), [][]byte{p.Examenes[r.Cuenta]})
		if err != nil {
			return acciones.AunNo(err)
		}
		if examenes.CuentaAntes(r.Firmado, p.Firmas[i], *r.Nota, cs[0]) && time.UnixMilli(r.Visto).Before(conocido) {
			return fmt.Errorf("de la cuenta %s hay otro examen, que este puesto conocía y es el que cuenta", r.Cuenta)
		}
		los.Cambiar(n.Semana, p.Firmas[i], p.Examenes[r.Cuenta], cs[0])
	}
	const relojes = 5
	tocan := entran(sabidos, z, dia, ahora+min(relojes, rato))
	for _, r := range tocan {
		if sin[r.Cuenta] {
			return acciones.AunNo(fmt.Errorf("el examen de %s, que va antes, está aquí sin corregir", r.Cuenta))
		}
		if !trae[r.Cuenta] {
			return fmt.Errorf("a la nota le falta el examen de %s, que este puesto conocía y va antes", r.Cuenta)
		}
	}
	switch {
	case tocan == nil:
		return errors.New("todavía hay que esperar a alguno de los que tocan")
	case len(tocan) < len(p.Firmas):
		return errors.New("en la nota sobra algún examen: con los de la gente conocida basta")
	}
	if ya {
		return nil
	}
	for i := range tipos.NumPuestos {
		if b := g.baseDe(i); b != "" && n.Donde == b+"/v1/ficheros/"+n.Examen {
			if x := laAccion(n, b, rondaDeNota(z, ahora, red.Perfil.Dia).caduca); string(x.Fichero()) == string(a.Fichero()) {
				return nil
			}
		}
	}
	return errors.New("no está escrita como la escribiría un puesto en esta ronda")
}

// conExamenes añade a las rutas de un puesto las del examen de cada semana.
func conExamenes(h http.Handler, g *examenes.Guarda) http.Handler {
	if g == nil {
		return h
	}
	m := http.NewServeMux()
	g.Rutas(m, func() int64 { return time.Now().Unix() })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/examenes" || strings.HasPrefix(r.URL.Path, "/v1/examenes/") {
			m.ServeHTTP(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}
