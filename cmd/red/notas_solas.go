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
	"colmena/interno/notas"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// deNotas es lo que recuerda un servidor entre una vuelta y la siguiente.
type deNotas struct {
	sin     map[uint32]bool             // semanas en las que no hay nada que examinar
	sabidos map[string]string           // de la huella de lo aprendido, su sha256
	listas  map[string]examenes.Lista   // lo que enseña cada uno de los otros servidores
	escrita map[string]*acciones.Accion // la que propone este, por semana y ronda
	desde   map[string]time.Time        // desde cuándo se puede proponer
	repaso  map[uint32]time.Time        // cuándo se volvió a mirar una semana en la que otro puesto dice otra cosa
	mirados map[string]bool             // los paquetes en los que ya se ha mirado si los exámenes se parecen. Solo de quien firma
	dos     sync.Map                    // semanas en las que hay dos carreras y no se sabe cuál examinar: por qué
	otras   map[uint32]*deAspirantes    // lo mismo de las aspirantes, por semana (notas_aspirantes.go)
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
	red := g.s.o.red
	var fallos []error
	alguna := false // semana que se puede estar examinando
	for e := (ahora-red.Contratos.Genesis)/red.Perfil.Epoca() - 1; e >= 0; e-- {
		p := examenes.PlazosDe(red, uint32(e))
		if ahora >= p.Tope {
			break
		}
		if ahora < p.Abre {
			g.adelantarSabe(ctx, uint32(e), ahora)
			continue
		}
		alguna = true
		if _, ya := g.s.examenes.De(uint32(e)); !ya && !g.deNotas.sin[uint32(e)] || g.discrepa(uint32(e)) {
			err := g.abrirExamen(ctx, uint32(e), p)
			var dos *asiento.DosCarreras
			if errors.As(err, &dos) { // no falta nada: lo tiene que decidir una persona
				g.deNotas.dos.Store(uint32(e), dos.Error())
				continue
			}
			if err == nil {
				g.deNotas.dos.Delete(uint32(e))
			}
			fallos = append(fallos, err)
		}
		fallos = append(fallos, g.vueltaAspirantes(ctx, uint32(e), p))
	}
	g.avisarDeDos(ahora)
	if alguna {
		g.copiarExamenes(ctx, ahora)
	}
	for _, x := range g.s.examenes.Guardas() {
		fallos = append(fallos, x.Corregir(ctx, g.s.corregir))
	}
	return errors.Join(fallos...)
}

// avisarDeDos pone en la página Estado, y en el registro, las semanas en las que la nota no puede salir sola porque hay dos carreras, y quita las que ya no se pueden examinar.
func (g *gestorSillas) avisarDeDos(ahora int64) {
	var l []string
	g.deNotas.dos.Range(func(e, porque any) bool {
		if ahora >= examenes.PlazosDe(g.s.o.red, e.(uint32)).Tope {
			g.deNotas.dos.Delete(e)
		} else {
			l = append(l, fmt.Sprintf("la nota de la semana %d no sale sola: %s. La tiene que decidir una persona, con las firmas de seis puestos", e, porque))
		}
		return true
	})
	slices.Sort(l)
	if p := g.uno(); p != nil {
		p.Avisar("dos_carreras", strings.Join(l, "; "))
	}
}

// discrepa dice si hay que volver a mirar qué se examina de una semana, porque otro puesto dice otra cosa: puede que aquí faltara una carrera cuando se fijó. Al otro no se le hace caso, sino a lo que
// salga aquí. Sin esto, un servidor con tres puestos que se equivocara una vez pararía la nota buena.
func (g *gestorSillas) discrepa(e uint32) bool {
	mia, ya := g.s.examenes.De(e)
	cada := min(max(time.Duration(g.s.o.red.Perfil.Dia)*time.Second/8, 5*time.Second), time.Hour)
	if time.Since(g.deNotas.repaso[e]) < cada {
		return false
	}
	for _, l := range g.deNotas.listas {
		for _, x := range l.Examenes {
			if x.Encargo.Semana == e && !(ya && x.Encargo == mia.Encargo) {
				g.deNotas.repaso[e] = time.Now()
				return true
			}
		}
	}
	return false
}

// abrirExamen fija qué se examina de una semana. A todos los puestos les sale lo mismo.
func (g *gestorSillas) abrirExamen(ctx context.Context, e uint32, p examenes.Plazos) error {
	s, red := g.s, g.s.o.red
	if x, err := s.cadena.Aprobado(ctx, notas.Clave(e)); err != nil || x.Cuando != 0 {
		g.deNotas.sin[e] = err == nil // ya tiene nota
		return err
	}
	x, err := g.uno().ParaExaminar(ctx, e, p.Abre)
	if err != nil {
		return fmt.Errorf("semana %d: %w", e, err)
	}
	if x == nil { // aquí no consta ninguna: hasta que se cierra la entrega puede aparecer, y si no se mira más, este puesto pararía la nota de los que sí la conocen
		g.deNotas.sin[e] = time.Now().Unix() >= g.libroDeReglas().CierreEntrega(e)
		return nil
	}
	if err := s.vig.Refrescar(ctx); err != nil { // lo que se usaba a esa hora solo se sabe leyéndolo después
		return err
	}
	ia, antes, err := g.loQueUsaba(ctx, e, p.Abre)
	if err != nil {
		return err
	}
	if antes != "" {
		if h, err := s.huellaDe(ctx, antes); err != nil {
			return err
		} else if h == x.Huella {
			g.deNotas.sin[e] = true // no se ha aprendido nada nuevo
			return nil
		}
	}
	despues, err := g.loAprendido(ctx, x.Carrera, x.Apunte, x.Huella)
	if err != nil {
		return fmt.Errorf("no consigo lo que se aprendió en la semana %d: %w", e, err)
	}
	v, err := s.azar.Pedir(ctx, p.Ronda())
	if err != nil {
		return err
	}
	enc := examenes.Encargo{V: 1, Red: strings.ToLower(red.Contratos.Liquidador), Semana: e, Carrera: x.Carrera, Apunte: x.Apunte, Huella: x.Huella, Antes: antes, Despues: despues, Ronda: p.Ronda(), Preguntas: red.Perfil.Cuantas(), Fuera: red.Perfil.CuantasFuera(), Ia: ia, Tareas: g.practicaba(x.Carrera)}
	q, ya := s.examenes.De(e)
	if ya && q.Encargo == enc {
		return nil
	}
	if err := s.examenes.Poner(enc, v.Azar, x.Unidades); err != nil {
		return err
	}
	if ya {
		s.reg.Warn("lo que se examina de una semana era otra cosa: aquí faltaba algo cuando se miró", "semana", e, "carrera_de_antes", q.Encargo.Carrera)
	}
	q, _ = s.examenes.De(e)
	s.reg.Info("ya se sabe qué se examina de una semana, y a quién le toca", "semana", e, "carrera", x.Carrera, "ronda", enc.Ronda, "preguntas", enc.Preguntas, "fuera", enc.Fuera, "toca", strings.Join(q.Orden[:min(len(q.Orden), examenes.PorTanda)], " "))
	return nil
}

// adelantarSabe va cogiendo lo aprendido en cuanto acaba la semana: una mesa no guarda para siempre lo de cada paso.
func (g *gestorSillas) adelantarSabe(ctx context.Context, e uint32, ahora int64) {
	r, p := g.libroDeReglas(), g.uno()
	if r == nil || p == nil {
		return
	}
	for _, u := range g.registros().DeLaSemana(r.InicioEpoca(e)*1000, r.FinEpoca(e)*1000) {
		if x := p.UltimoPaso(u.Registros, e, ahora); x != nil && g.deNotas.sabidos[x.Huella] == "" && p.CarreraVale(ctx, u.Conf.ID, x.ID) == nil {
			ia, err := r.Aspirante(e)
			g.loAprendido(ctx, u.Conf.ID, x.ID, x.Huella, err != nil || u.Conf.Aspirante != ia) // si no, a la próxima
		}
	}
}

// loAprendido consigue lo que había aprendido una carrera en un paso, lo deja en la puerta y dice su sha256. De este disco, si la mesa está aquí; de las demás mesas; o de otro puesto que ya lo tenga.
func (g *gestorSillas) loAprendido(ctx context.Context, carrera, apunte, huella string, deAspirante ...bool) (string, error) {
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
	for _, l := range g.deNotas.listas {
		for _, x := range l.Examenes {
			if x.Encargo.Huella == huella {
				if b, err := s.bajadas.DeCualquiera(ctx, x.Encargo.Despues, ""); err == nil {
					if sha, err := vale(b); err == nil {
						return sha, nil
					}
				}
			}
		}
	}
	if slices.Contains(deAspirante, true) {
		c, fin := context.WithTimeout(ctx, ratoDeAspirante)
		defer fin()
		ctx = c
	}
	b, err := s.deAlgunaMesa(ctx, carrera, apunte, huella)
	if err != nil {
		return "", fmt.Errorf("no lo da nadie: %w", err)
	}
	return vale(b)
}

// ratoDeAspirante es lo que se busca de cada vez lo aprendido por una aspirante: si no lo da nadie, lo de la IA de la red no espera detrás. Variable para probarlo.
var ratoDeAspirante = 10 * time.Minute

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
	for _, u := range s.mesas(ctx) {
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

// copiarExamenes pide a los demás puestos los que aquí falten. Quien contesta se los da a todos, pero alguno puede haber estado apagado.
func (g *gestorSillas) copiarExamenes(ctx context.Context, ahora int64) {
	h := enlace.NuevoHTTP(g.s.o.red.Perfil.Nombre == "local")
	for _, u := range g.otrosServidores() {
		c, fin := context.WithTimeout(ctx, 15*time.Second)
		l, err := examenes.Ver(c, h, u)
		fin()
		if err != nil {
			continue
		}
		g.deNotas.listas[u] = l
		for _, x := range l.Examenes {
			los, hay := g.s.examenes.La(x.Encargo.Aspirante)
			if !hay {
				continue
			}
			mia, ok := los.De(x.Encargo.Semana)
			if !ok || mia.Encargo != x.Encargo || !x.Abierto {
				continue
			}
			for _, f := range x.Tengo[:min(len(x.Tengo), 60)] {
				if _, err := los.LeToca(x.Encargo.Semana, f.Cuenta, ahora, examenes.PorTanda); err != nil || f.Es(x.Encargo) != nil {
					continue
				}
				c, fin := context.WithTimeout(ctx, 5*time.Minute)
				b, err := examenes.Bajar(c, h, u, x.Encargo.Semana, f.Cuenta, x.Encargo.Aspirante)
				fin()
				if err == nil {
					err = los.Recibir(x.Encargo.Semana, f, b, ahora)
				}
				if err != nil {
					g.s.reg.Info("no consigo copiar un examen de otro puesto", "de", u, "cuenta", f.Cuenta, "error", err)
				}
			}
		}
	}
}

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
	e, err := s.entornoPython(ctx)
	if err != nil {
		return nil, err
	}
	cs, err := carreras.Corregir(ctx, e, az, faltan, s.o.red.Perfil.Nombre == "local", func(ctx context.Context, id string) ([]byte, error) {
		a, err := s.aspirante(ctx, id)
		return a.Fichero(), err
	})
	if err != nil {
		return nil, err
	}
	for i, c := range cs {
		r[cuales[i]] = c
	}
	return r, nil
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

// desdeCuando se puede proponer y firmar una nota con tantos exámenes, si el último de ellos salió en ese lugar del sorteo, contando desde 0, y en el sorteo hay tantas cuentas. Con los primeros, enseguida.
func desdeCuando(p examenes.Plazos, dia int64, sorteo, entran, ultimo int) int64 {
	switch primeros := min(examenes.PorTanda, sorteo); {
	case ultimo < primeros && entran == primeros:
		return p.Abre
	case entran == examenes.PorTanda:
		return p.Abre + p.Tanda + esperaPlazo(dia)
	}
	return p.Cierra + esperaPlazo(dia)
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

func (g *gestorSillas) notaDeSemana(ctx context.Context, s examenes.Semana, ahora int64, vistos [tipos.NumPuestos]acciones.Visto, abiertas [tipos.NumPuestos]*sillaAbierta) (l []acciones.Accion, err error) {
	red, semana, aspirante := g.s.o.red, s.Encargo.Semana, s.Encargo.Aspirante
	p := examenes.PlazosDe(red, semana)
	if ahora < p.Abre || ahora >= p.Tope {
		return nil, nil
	}
	if x, err := g.s.cadena.Aprobado(ctx, notas.ClaveDe(aspirante, semana)); err != nil || x.Cuando != 0 {
		return nil, err
	}
	for _, a := range abiertas {
		if a != nil && a.mesa != nil {
			hay, err := a.mesa.HayAnunciada(ctx, func(c cadena.Accion) bool {
				n, es := acciones.NotaDeAccion(red, c, ahora)
				return es && n.Semana == semana && n.Aspirante() == aspirante
			})
			if hay || err != nil {
				return nil, err
			}
			break // la cadena es la misma para todos
		}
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
	entran := s.Cierre(p, ahora)
	if entran == nil || ahora < desdeCuando(p, red.Perfil.Dia, len(s.Orden), len(entran), s.Lugar(entran[len(entran)-1].Cuenta)) {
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
	if d.escrita[clave] == nil {
		a, err := g.escribirNota(s, entran, base, r.caduca)
		if err != nil {
			return l, err
		}
		d.escrita[clave] = a
	}
	return append(l, *d.escrita[clave]), nil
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
	if porque, hay := g.deNotas.dos.Load(n.Semana); hay && n.Aspirante == "" {
		if ya { // la han firmado seis a mano, que es lo que toca: aquí no hay con qué decir que esté mal
			return nil
		}
		return fmt.Errorf("%v: la nota de esa semana la decide una persona", porque)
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
	z := examenes.PlazosDe(red, n.Semana)
	dentro, ultimo := map[string]bool{}, 0
	for _, f := range p.Firmas {
		i := s.Lugar(f.Cuenta)
		if i < 0 || i >= e.Llamados(z, ahora)+examenes.PorTanda {
			return fmt.Errorf("a la cuenta %s no le tocaba examinar", f.Cuenta)
		}
		dentro[f.Cuenta], ultimo = true, max(ultimo, i)
		los.Recibir(n.Semana, f, examenes.Comprimir(p.Examenes[f.Cuenta]), ahora) // si aquí faltaba, ya no
	}
	// ¿Falta alguno que aquí ya estaba? Lo que ha llegado hace un momento no se le puede exigir a nadie. A la que ya está anunciada, solo lo que se conocía un DIA antes de anunciarla: para entonces lo
	// tienen todos, porque los puestos se los copian. Lo que se copia al acabarse un plazo sí se exige: para eso se espera.
	desde := desdeCuando(z, red.Perfil.Dia, len(s.Orden), len(p.Firmas), ultimo)
	hace := min(max(red.Perfil.Dia/24, 5), 600)
	if desde > z.Abre {
		hace = min(hace, max(esperaPlazo(red.Perfil.Dia)/2, 1))
	}
	conocido := time.Now().Add(-time.Duration(hace) * time.Second)
	if ya {
		conocido = time.Unix(ahora-red.Perfil.Dia, 0)
	}
	for _, r := range s.Mejores() {
		if !dentro[r.Cuenta] && time.UnixMilli(r.Visto).Before(conocido) && (len(p.Firmas) < examenes.PorTanda || s.Lugar(r.Cuenta) < ultimo) {
			return fmt.Errorf("a la nota le falta el examen de %s, que este puesto conocía y va antes", r.Cuenta)
		}
	}
	// ¿Se ha esperado a quien había que esperar?
	const relojes = 5
	if ahora+min(relojes, esperaPlazo(red.Perfil.Dia)/2) < desde {
		return errors.New("todavía hay que esperar a alguno de los que tocan")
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
