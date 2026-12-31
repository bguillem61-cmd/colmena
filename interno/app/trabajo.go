package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/motor"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// trabajar intenta ayudar hasta que la persona pare. Los fallos se enseñan y se reintenta.
func (a *App) trabajar(ctx context.Context) {
	if a.cfg.Seguir != nil {
		go a.cfg.Seguir(ctx)
	}
	espera := 10 * time.Second
	for {
		empezo := time.Now()
		err := a.unaVuelta(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, ErrOtroModelo) {
			if d := 5*time.Second - time.Since(empezo); d > 0 { // si la que se acaba de abrir tampoco es la que toca, no se insiste sin parar
				select {
				case <-time.After(d):
				case <-ctx.Done():
				}
			}
			continue
		}
		a.ponerAveria(err)
		if time.Since(empezo) > 5*time.Minute {
			espera = 10 * time.Second
		}
		select {
		case <-time.After(espera):
		case <-ctx.Done():
			return
		}
		espera = min(espera*2, 5*time.Minute)
	}
}

func (a *App) ponerAveria(err error) {
	if err == nil {
		return
	}
	var v *Averia
	if !errors.As(err, &v) {
		v = &Averia{Motivo: "motor", Detalle: "Algo ha fallado. Lo vuelvo a intentar solo.", Causa: err}
	}
	a.cfg.Registro.Printf("fallo (%s): %v", v.Motivo, err)
	a.mu.Lock()
	a.averia = v
	a.mu.Unlock()
}

// ponerAlDia cambia de IA si la red usa ya otra. Las charlas a medias terminan con la de antes. Si este ordenador no puede con la
// nueva, se queda la que hay, para usarla en privado, y no se trabaja.
func (a *App) ponerAlDia(ctx context.Context) (no *Averia, err error) {
	sha := a.cfg.Oficial
	if a.cfg.Vigente != nil {
		if sha, no, err = a.cfg.Vigente(ctx); no != nil || err != nil {
			return no, err
		}
	}
	if sha == "" {
		return nil, nil
	}
	a.mu.Lock()
	a.oficial = sha
	a.mu.Unlock()
	if err := a.traerAntes(ctx, sha); err != nil {
		return nil, err
	}
	return nil, a.cambiarIA(ctx, func() string { return sha })
}

// traerAntes baja la IA que pasa a usar la red sin quitar la que hay: hasta que la nueva no está entera aquí, la de antes sigue sirviendo para las preguntas de la persona.
func (a *App) traerAntes(ctx context.Context, sha string) error {
	x, sabe := a.cfg.IA.(interface{ Otra(string) Preparacion })
	a.mu.Lock()
	quedarse := !a.listo || a.manifB == nil || sobre.ID(a.manifB) == sha // no hay otra que conservar, o es la misma
	a.mu.Unlock()
	if !sabe || quedarse {
		return nil
	}
	otra := x.Otra(sha)
	if otra == nil || otra.Listo() {
		return nil
	}
	err := a.bajarDe(ctx, otra)
	var v *Averia
	if ctx.Err() == nil && errors.As(err, &v) && v.Motivo == "descarga" {
		return &Averia{Motivo: "descarga", Detalle: "La red usa ya otra IA y todavía no la puedo bajar. Lo vuelvo a intentar solo. Mientras, para tus preguntas sigue aquí la de antes.", Causa: err}
	}
	return err
}

// ponerLaElegida abre, mientras no se ayuda, la IA que la persona quiere para sus preguntas: la de siempre o la mejorada.
func (a *App) ponerLaElegida(ctx context.Context) {
	if a.cfg.Mejora == "" {
		return
	}
	_ = a.cambiarIA(ctx, func() string {
		switch {
		case a.g.Encendido:
			return "" // la elige la red
		case a.g.Ajustes.Mejora:
			return a.cfg.Mejora
		}
		return a.oficial
	})
}

// verFaltan apunta cuánto queda por bajar, para decirlo antes de que la persona acepte, y lo que ya hay. Se llama con mu tomado.
func (a *App) verFaltan() {
	if x, sabe := a.cfg.IA.(interface{ Faltan() int64 }); sabe {
		a.faltan = x.Faltan()
	}
	if x, sabe := a.cfg.IA.(interface{ EnDisco() int64 }); sabe {
		a.enDisco = x.EnDisco()
	}
}

// cambiarIA pasa a la IA de otro manifiesto cuando nadie usa la que hay. cual se pregunta en cada intento, con mu tomado: vacío = dejarlo.
func (a *App) cambiarIA(ctx context.Context, cual func() string) error {
	for ctx.Err() == nil {
		select {
		case <-a.abrirIA:
		case <-ctx.Done():
			return ctx.Err()
		}
		a.mu.Lock()
		sha := cual()
		igual, usos, r := sha == "" || a.manifB != nil && sobre.ID(a.manifB) == sha, a.usosIA, a.reparto
		if !igual && usos == 0 {
			a.reparto = nil
		}
		a.mu.Unlock()
		if !igual && usos == 0 {
			if r != nil {
				_ = r.Cerrar()
			}
			a.cfg.IA.Cambiar(sha)
			a.leerManifiesto(ctx)
			a.mu.Lock()
			a.infoIA, a.listo = nil, a.cfg.IA.Listo()
			a.verFaltan()
			a.mu.Unlock()
		}
		a.abrirIA <- struct{}{}
		if igual || usos == 0 {
			break
		}
		_ = esperarUnPoco(ctx)
	}
	return ctx.Err()
}

// soloEntregar mantiene un nodo sin IA: no trabaja, pero entrega lo que quedara por entregar de antes.
func (a *App) soloEntregar(ctx context.Context, no *Averia) error {
	a.ponerAveria(no)
	n, err := a.cfg.NuevoNodo(ctx, nil, 1)
	if err != nil {
		return err
	}
	return cmp.Or(n.Correr(ctx), ctx.Err())
}

func (a *App) unaVuelta(ctx context.Context) error {
	if no, err := a.ponerAlDia(ctx); err != nil {
		return err
	} else if no != nil {
		return a.soloEntregar(ctx, no)
	}
	if err := a.bajar(ctx); err != nil {
		return err
	}
	a.mirar(ctx)
	r, soltar, err := a.usarIA(ctx)
	if err != nil {
		return err
	}
	defer soltar()
	if err := a.probar(ctx, r); err != nil {
		return err
	}
	a.mu.Lock()
	huecos := a.g.Ajustes.Huecos
	a.averia = nil
	a.mu.Unlock()
	n, err := a.cfg.NuevoNodo(ctx, r.Tareas(), huecos)
	if err != nil {
		return err
	}
	a.mu.Lock()
	a.nodo = n
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.nodo = nil
		a.mu.Unlock()
	}()
	a.mirar(ctx)
	if err := n.Correr(ctx); err != nil && ctx.Err() == nil {
		return err
	}
	return ctx.Err()
}

// textoPrueba es público y corto.
const textoPrueba = "Explica en pocas frases por qué el cielo se ve azul durante el día y rojizo al atardecer."

const (
	limitePrueba    = 2 * time.Minute
	duraVelocidad   = 25 * time.Second
	fichasRepaso    = 40
	minFichasPorMil = 500 // con menos de media ficha por segundo no se llega a ningún turno
)

// probar es la prueba de bienvenida: hasta dos minutos, aunque la persona esté usando el ordenador.
// Mide la velocidad y comprueba que este equipo, repitiendo una cuenta, obtiene lo mismo.
func (a *App) probar(ctx context.Context, r *Reparto) error {
	a.mu.Lock()
	info := r.m.Info()
	p, man := a.g.Prueba, a.manif
	a.mu.Unlock()
	if p != nil && p.Modelo == info.Modelo && p.Motor == info.Motor && p.Clase == info.Clase {
		return nil
	}
	if man == nil {
		return errors.New("falta el manifiesto del modelo")
	}
	a.mu.Lock()
	a.probando = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.probando = false
		a.mu.Unlock()
	}()
	m, soltar, err := r.Persona(ctx) // con prioridad: es la persona quien espera
	if err != nil {
		return err
	}
	defer soltar()
	c, fin := context.WithTimeout(ctx, limitePrueba)
	defer fin()
	malo := func(frase string, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &Averia{Motivo: "motor", Detalle: frase, Causa: err}
	}
	const lento = "Este ordenador va demasiado lento para esta IA."
	medir := a.cfg.Medir
	if medir == nil {
		medir = motor.MedirVelocidad
	}
	v, err := medir(c, m, *man, a.cfg.duraVelocidad())
	if err != nil {
		if c.Err() != nil { // no le ha dado tiempo: eso sí es ir lento
			return malo(lento, err)
		}
		return malo("La IA no responde bien en este ordenador.", err)
	}
	vel := int64(v.Escribe * 1000)
	if vel < minFichasPorMil {
		return malo(lento, fmt.Errorf("%d milésimas de ficha por segundo", vel))
	}
	if err := repetir(c, m, *man, malo); err != nil {
		return err
	}
	huecos := 1
	if a.cfg.Huecos != nil {
		n, err := a.cfg.Huecos(ctx, vel)
		if err != nil {
			return &Averia{Motivo: "descarga", Detalle: "No llego a la red para saber qué trabajo hay. Lo vuelvo a intentar solo.", Causa: err}
		}
		if n < 1 {
			return malo("Este ordenador va demasiado justo: no terminaría los trabajos a tiempo. Puedes usar la IA en privado.",
				fmt.Errorf("%d milésimas de ficha por segundo", vel))
		}
		huecos = n
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.g.Prueba = &prueba{Modelo: info.Modelo, Motor: info.Motor, Clase: info.Clase, FichasSMil: vel}
	nuevo := huecos != a.g.Ajustes.HuecosMax
	a.g.Ajustes.HuecosMax = huecos
	if nuevo {
		a.g.Ajustes.Huecos = max(1, huecos/2) // de fábrica, la mitad de lo que puede
	}
	return a.g.escribir(a.cfg.Dir)
}

// repetir comprueba que este equipo hace bien las cuentas: contra respuestas ya conocidas del modelo o,
// si no las hay, contra sí mismo. Si no, estropearía sus trabajos y los demás los darían por malos.
func repetir(ctx context.Context, m motor.Motor, man tipos.Manifiesto, malo func(string, error) error) error {
	const distintas = "Este ordenador no saca las mismas cuentas que los demás. Para no estropear nada, no trabajo con él."
	if motor.TieneReferencias(man) {
		r, err := motor.Autoprueba(ctx, m, man)
		if err != nil {
			return malo("La IA ha fallado en la prueba de cuentas.", err)
		}
		if !r.Bien {
			return malo(distintas, fmt.Errorf("autoprueba: desviación %d milésimas", r.R))
		}
		return nil
	}
	entrada, err := motor.Entrada(ctx, m, man, []motor.Mensaje{{Rol: "usuario", Texto: textoPrueba}})
	if err != nil {
		return malo("La IA no responde bien en este ordenador.", err)
	}
	pet := motor.Peticion{Entrada: entrada, MaxFichas: fichasRepaso,
		Muestreo: motor.Muestreo{TMil: man.Muestreo.TMil, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: 1}}
	resp, err := m.Generar(ctx, pet, nil)
	if err != nil {
		return malo("La IA no responde bien en este ordenador.", err)
	}
	rev, err := m.Revisar(ctx, pet, resp)
	if err != nil {
		return malo("La IA no responde bien en este ordenador.", err)
	}
	if rev.Marca != "" || motor.Veredicto(rev, pet.Muestreo.TMil, sinMinimo(man.Umbrales)) == "mal" {
		return malo(distintas, fmt.Errorf("autoprueba: %+v", rev))
	}
	return nil
}

// sinMinimo juzga aunque la respuesta sea corta: es una autoprueba, no una acusación a nadie.
func sinMinimo(u tipos.Umbrales) tipos.Umbrales {
	u.MinW = 0
	return u
}

func (c Config) duraVelocidad() time.Duration {
	if c.DuraPrueba > 0 {
		return c.DuraPrueba
	}
	return duraVelocidad
}

// --- Bajar la IA ---

// bajar espera a que la IA esté en el disco. Todos los que la necesitan comparten la misma bajada.
func (a *App) bajar(ctx context.Context) error {
	a.mu.Lock()
	listo := a.listo
	a.mu.Unlock()
	if listo {
		return nil
	}
	return a.bajarDe(ctx, a.cfg.IA)
}

func (a *App) bajarDe(ctx context.Context, ia Preparacion) error {
	a.mu.Lock()
	p := a.prep
	if p == nil {
		c, cortar := context.WithCancel(a.ctx)
		p = &preparando{ia: ia, motivo: "bajando", hecho: make(chan struct{}), cortar: cortar}
		a.prep, a.averia = p, nil
		go a.hacerBajada(c, p)
	}
	p.interes++
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if p.interes--; p.interes == 0 {
			p.cortar()
		}
		a.mu.Unlock()
	}()
	select {
	case <-p.hecho:
		if p.err == nil && p.ia != ia { // se estaba bajando otra
			return a.bajarDe(ctx, ia)
		}
		return p.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *App) hacerBajada(ctx context.Context, p *preparando) {
	err := a.faltaSitio(ctx, p.ia)
	if err == nil {
		err = p.ia.Bajar(ctx, func(motivo string, hechos, total int64) { a.avance(p, motivo, hechos, total) })
	}
	if err != nil && ctx.Err() == nil {
		var v *Averia
		if !errors.As(err, &v) {
			err = &Averia{Motivo: "descarga", Detalle: "No puedo bajar la IA. Lo vuelvo a intentar solo; mira si hay conexión a internet.", Causa: err}
		}
	}
	a.mu.Lock()
	p.err, a.prep = err, nil
	if err == nil && p.ia == a.cfg.IA {
		a.listo = true
	}
	a.mu.Unlock()
	p.cortar()
	close(p.hecho)
}

// margenDisco que debe quedar libre después de bajar la IA.
const margenDisco = 1 << 30

func (a *App) faltaSitio(ctx context.Context, ia Preparacion) error {
	man, _, err := ia.Manifiesto(ctx)
	if err != nil {
		return err
	}
	eq := motor.EsteEquipo()
	eq.Libre = 0 // la memoria libre de ahora importa al abrir la IA, no al bajarla
	if err := eq.Apto(man); err != nil && !a.cfg.SinLimites {
		return &Averia{Motivo: "memoria", Detalle: mayuscula(err.Error()), Causa: err}
	}
	libre, err := SitioLibre(a.cfg.Dir)
	if err != nil {
		return nil // no se sabe: si falta sitio, lo dirá la propia bajada
	}
	// Lo que ya se bajó antes de un corte no hace falta otra vez: con 4 GB justos, la bajada no podría seguir nunca.
	if hace := man.Modelo.Bytes - descarga.AMedias(a.cfg.Dir, man) + margenDisco; libre < hace {
		return &Averia{Motivo: "disco", Detalle: fmt.Sprintf("Hacen falta %s libres y quedan %s.", gb(hace), gb(libre))}
	}
	return nil
}

// gb escribe un tamaño como lo lee una persona en España: «2,6 GB».
func gb(n int64) string {
	d := (n + 50_000_000) / 100_000_000
	return fmt.Sprintf("%d,%d GB", d/10, d%10)
}

// avance apunta el progreso y calcula lo que falta con los últimos 20 segundos.
func (a *App) avance(p *preparando, motivo string, hechos, total int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ahora := a.cfg.Ahora()
	if motivo != p.motivo || len(p.muestra) > 0 && hechos < p.muestra[len(p.muestra)-1].n {
		p.muestra = nil
	}
	p.motivo = motivo
	if n := len(p.muestra); n == 0 || ahora.Sub(p.muestra[n-1].t) >= time.Second {
		p.muestra = append(p.muestra, muestraBajada{ahora, hechos})
	}
	for len(p.muestra) > 2 && ahora.Sub(p.muestra[0].t) > 20*time.Second {
		p.muestra = p.muestra[1:]
	}
	p.p = Progreso{Hechos: hechos, Total: total}
	if v := p.muestra[0]; ahora.Sub(v.t) >= 3*time.Second && hechos > v.n {
		s := int64(float64(total-hechos) / (float64(hechos-v.n) / ahora.Sub(v.t).Seconds()))
		p.p.QuedanS = &s
	}
}

// --- Encender y apagar la IA ---

// usarIA da el motor en marcha, arrancándolo si hace falta. soltar avisa de que ya no se usa.
func (a *App) usarIA(ctx context.Context) (*Reparto, func(), error) {
	if a.tarjetaEns.Load() {
		return nil, nil, errTarjeta()
	}
	select {
	case <-a.abrirIA:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	defer func() { a.abrirIA <- struct{}{} }()
	if a.tarjetaEns.Load() { // mientras esperaba, la tarjeta ha pasado a quien enseña
		return nil, nil, errTarjeta()
	}
	a.mu.Lock()
	r := a.reparto
	if r == nil {
		a.arrancaIA = true
		a.mu.Unlock()
		// Abrir comprueba el fichero entero: si está estropeado, lo quita, y Listo dirá que hay que bajarlo.
		m, err := a.cfg.IA.Abrir(ctx)
		a.mu.Lock()
		a.arrancaIA = false
		if err != nil {
			a.listo = a.cfg.IA.Listo()
			a.mu.Unlock()
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			var v *Averia
			if errors.As(err, &v) {
				return nil, nil, v
			}
			return nil, nil, &Averia{Motivo: "motor", Detalle: "La IA no arranca en este ordenador: " + err.Error(), Causa: err}
		}
		r = NuevoReparto(m)
		a.reparto = r
		i := m.Info()
		a.infoIA = &i
	}
	a.usosIA++
	d := a.decision
	a.mu.Unlock()
	r.Pausar(!d.Trabajar, d.Despacio)
	return r, func() {
		a.mu.Lock()
		a.usosIA--
		a.usoIA = a.cfg.Ahora()
		a.mu.Unlock()
	}, nil
}

func errTarjeta() error {
	return &Averia{Motivo: "ensenando", Detalle: "Este ordenador está enseñando y su tarjeta no se comparte. Pausa «Enseñar» para usar aquí la IA, o pregunta a la red."}
}

// soltarIA apaga el motor si nadie lo usa desde hace rato.
func (a *App) soltarIA() {
	select {
	case <-a.abrirIA:
	default:
		return // alguien lo está abriendo
	}
	defer func() { a.abrirIA <- struct{}{} }()
	a.mu.Lock()
	r := a.reparto
	if r == nil || a.usosIA > 0 || a.cfg.Ahora().Sub(a.usoIA) < descansoIA {
		a.mu.Unlock()
		return
	}
	a.reparto = nil
	a.mu.Unlock()
	_ = r.Cerrar()
}

func (a *App) cerrarIA() {
	<-a.abrirIA
	defer func() { a.abrirIA <- struct{}{} }()
	a.mu.Lock()
	r := a.reparto
	a.reparto = nil
	a.mu.Unlock()
	if r != nil {
		_ = r.Cerrar()
	}
}

// --- Vigilancia: pausas, sueño del ordenador y memoria ---

func (a *App) vigilar(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		a.mirar(ctx)
		a.soltarIA()
		a.sigoAqui()
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
	}
}

// esperaCharla: tras preguntar a la IA, la persona suele leer y volver a preguntar.
const esperaCharla = 30 * time.Second

// mirar lee las señales del ordenador, decide y aplica la decisión.
func (a *App) mirar(ctx context.Context) {
	a.mu.Lock()
	encendido := a.parar != nil
	a.mu.Unlock()
	var s Senales
	if encendido {
		s = a.cfg.Senales(ctx)
	}
	a.mu.Lock()
	r, n := a.reparto, a.nodo
	d := Decidir(s, a.g.Ajustes, a.ya)
	if encendido && d.Libre {
		a.ya = false
	}
	if d.Trabajar && encendido && a.cfg.Ahora().Sub(a.finCharla) < esperaCharla {
		falta := int((esperaCharla - a.cfg.Ahora().Sub(a.finCharla)) / time.Second)
		d = Decision{Motivo: PausaPorChat, SigueEn: &falta}
	}
	if r != nil && r.Personas() > 0 && !a.probando {
		d = Decision{Motivo: PausaPorChat}
	}
	if a.vieja {
		d = Decision{Motivo: "version"} // la red ya no admite esta versión: seguir sería gastar luz para nada
	}
	if !encendido {
		d = Decision{}
	}
	a.senales, a.decision = s, d
	quiereDespierto := encendido && !a.vieja && a.g.Ajustes.Despierto && a.averia == nil && s.Energia != ConBateria && !s.MuyCalor ||
		a.ens != nil && !a.g.EnsenarPausado && a.g.Ajustes.Despierto
	a.mu.Unlock()

	if r != nil {
		r.Pausar(!d.Trabajar, d.Despacio)
	}
	if n != nil {
		if d.Trabajar {
			n.Seguir()
		} else {
			n.Pausar(d.Motivo)
		}
	}
	if quiereDespierto {
		a.despertar()
	} else {
		a.dormir()
	}
}

// despertar pide al sistema que no se duerma mientras se ayuda y está enchufado.
func (a *App) despertar() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.despierto != nil || a.cfg.Mudo {
		return
	}
	soltar, err := mantenerDespierto("Ayudo a la red de IA abierta")
	if err != nil {
		a.despierto = func() {} // no se repite cada dos segundos
		a.cfg.Registro.Printf("aviso: no puedo evitar que el ordenador se duerma: %v", err)
		a.noDespierto()
		return
	}
	a.despierto = soltar
}

// noDespierto recuerda que este sistema no deja mantenerlo despierto. Con mu tomado.
func (a *App) noDespierto() {
	for _, x := range a.g.Ajustes.NoDisponibles {
		if x == "despierto" {
			return
		}
	}
	a.g.Ajustes.NoDisponibles = append(a.g.Ajustes.NoDisponibles, "despierto")
}

func (a *App) dormir() {
	a.mu.Lock()
	soltar := a.despierto
	a.despierto = nil
	a.mu.Unlock()
	if soltar != nil {
		soltar()
	}
}

// sigoAqui avisa una sola vez de que el programa sigue vivo cuando la página deja de mirarse.
func (a *App) sigoAqui() {
	a.mu.Lock()
	toca := !a.avisoFin && !a.cfg.Mudo && a.parar != nil && !a.vista.IsZero() && a.cfg.Ahora().Sub(a.vista) > 30*time.Second
	if toca {
		a.avisoFin = true
	}
	sin := a.sinIcono
	a.mu.Unlock()
	if !toca {
		return
	}
	t := "Estoy junto al reloj."
	if sin {
		t = "Para verme, abre otra vez el programa."
	}
	// Con la página recién cerrada casi nunca se está trabajando: la persona aún usa el ordenador. Se dice lo que pasa.
	t += " " + Frase(a.Estado())
	if err := AvisarSistema("Sigo abierto", t); err != nil {
		a.cfg.Registro.Printf("Sigo abierto. %s", t)
	}
}

// --- Lecturas en segundo plano ---

func (a *App) leerManifiesto(ctx context.Context) {
	for espera := 5 * time.Second; ; espera = min(espera*2, 5*time.Minute) {
		man, b, err := a.cfg.IA.Manifiesto(ctx)
		if err == nil {
			a.mu.Lock()
			a.manif, a.manifB = &man, b
			a.mu.Unlock()
			return
		}
		a.cfg.Registro.Printf("aviso: aún no sé qué modelo usa la red: %v", err)
		select {
		case <-time.After(espera):
		case <-ctx.Done():
			return
		}
	}
}

// contar lee de vez en cuando las monedas. Si no puede, la página escribe «sin datos». Preguntar por una cartera
// enseña su dirección y la de internet a los servidores: quien solo usa la IA en privado, sin haber aceptado el
// aviso ni gastar monedas, no tiene nada que contar y no se pregunta.
func (a *App) contar(ctx context.Context) {
	if a.cfg.Dinero == nil {
		return
	}
	espera := time.Minute
	for {
		a.mu.Lock()
		de := a.cartera
		toca := de != nil && (a.g.Ajustes.AvisoAceptado != nil || a.g.Ajustes.UsarMonedas)
		a.mu.Unlock()
		var hay *Dinero
		if toca {
			c, fin := context.WithTimeout(ctx, 30*time.Second)
			if d, err := a.cfg.Dinero(c); err == nil {
				hay = &d
			}
			fin()
		}
		a.mu.Lock()
		if a.cartera == de { // si la ha cambiado mientras tanto, esto es de la otra
			a.dinero = hay
		}
		a.mu.Unlock()
		select {
		case <-time.After(espera):
			espera = time.Minute
		case <-a.cuentaYa:
			espera = 5 * time.Second // quien acaba de recargar o de gastar quiere verlo: ahora y otra vez enseguida
		case <-ctx.Done():
			return
		}
	}
}
