package main

// Lo que ha aprendido la red, en un servidor: su puerta lo guarda y lo da, y sus puestos hacen que pase a ser el modelo de todos sin que lo pida nadie. Las órdenes para
// personas están en mejora.go.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/ensenar"
	"colmena/interno/libro"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// abrirAprendido prepara quien guarda lo que ha aprendido la red (interno/mejoras).
func (s *servidor) abrirAprendido() {
	if s.o.red.Contratos.Registro == "" {
		return
	}
	s.aprendido = mejoras.NuevaCustodia(mejoras.ConfigCustodia{Red: s.o.red, Dir: filepath.Join(s.carpetaRed(), "aprendido"), Cadena: s.cadena, Puerta: s.puerta, Puertas: s.sil.Puertas,
		HTTP: enlace.NuevoHTTP(s.o.red.Perfil.Nombre == "local"), Traer: s.traer, Lista: s.vig.Lista, Permitidas: s.vigenciasPermitidas, Nota: s.notaSinUsar, Mesas: s.mesas,
		Finales: func(ctx context.Context) map[string]string {
			m := map[string]string{}
			for _, f := range ensenar.Finales(ctx, s.carpetaRed()) {
				m[f.Sha256] = f.Ruta
			}
			return m
		}, Registro: s.reg})
}

func (s *servidor) guardarAprendido(ctx context.Context) error {
	if s.aprendido == nil {
		return nil
	}
	return s.aprendido.Correr(ctx)
}

// vigenciasPermitidas son las que quiere aprobar el dueño de este servidor.
func (s *servidor) vigenciasPermitidas() (l []mejoras.Donde) {
	d, _ := leerDecisiones(s.o.datos) // si no se entiende, ya lo dice quien firma
	for _, b := range d.Permitidas {
		if a, err := acciones.Leer(b); err == nil && a.Vigencia != nil && strings.EqualFold(a.Red, s.o.red.Contratos.Liquidador) {
			l = append(l, mejoras.Donde{Sha256: a.Vigencia.Sha256, Direccion: a.Vigencia.Direccion})
		}
	}
	return l
}

// notaSinUsar es la última nota aprobada que dice que mejora lo que usa ahora la red, si todavía no se ha aprobado sumárselo. nil si no hay.
func (s *servidor) notaSinUsar(ctx context.Context) (*notas.Aprobada, error) {
	if s.o.red.Perfil.Ensenar.Parte == 0 {
		return nil, nil
	}
	m, _, err := mejoras.Ficha(ctx, s.traer, s.vig.Lista().Ultima())
	if err != nil {
		return nil, err
	}
	n, err := acciones.NotaDe(ctx, acciones.Config{Red: s.o.red, Cadena: s.cadena, Traer: s.traer, DeLaSemana: s.notaDe}, func(n notas.Nota) bool { return n.Mejora > 0 && n.Antes == m.Parche.Sigue() })
	if errors.Is(err, acciones.ErrSinNota) {
		return nil, nil
	}
	return n, err
}

// notasVistas de cada semana. Lo que ya no puede cambiar no se vuelve a preguntar a la cadena, y lo demás, solo de vez en cuando.
type notasVistas struct {
	mu sync.Mutex
	m  map[uint32]notaVista
}

type notaVista struct {
	n     *notas.Aprobada
	firme bool
	hasta time.Time
}

func (s *servidor) notaDe(ctx context.Context, e uint32) (*notas.Aprobada, error) {
	v, p := &s.vistas, s.o.red.Perfil
	v.mu.Lock()
	x, hay := v.m[e]
	v.mu.Unlock()
	if hay && (x.firme || time.Now().Before(x.hasta)) {
		return x.n, nil
	}
	n, firme, err := notas.DeLaSemana(ctx, s.o.red, s.cadena, s.traer, e, s.o.red.Contratos.Genesis+(int64(e)+1)*p.Epoca()+libro.DiasMadurez*p.Dia)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[uint32]notaVista{}
	}
	v.m[e] = notaVista{n, firme, time.Now().Add(min(max(time.Duration(p.Dia)*time.Second/96, time.Second), 15*time.Minute))}
	return n, nil
}

// pasoComprobado dice lo que había aprendido una carrera en un paso, según los registros que tiene y ha comprobado este servidor.
func (s *servidor) pasoComprobado(ctx context.Context, carrera, apunte string) (carreras.Visto, error) {
	g := s.gestor.carreras
	if g == nil {
		return carreras.Visto{}, errors.New("aquí no se guardan")
	}
	v, comprobado, ok := g.PasoComprobado(carrera, apunte)
	switch {
	case !ok:
		return v, errors.New("no los tengo")
	case !comprobado:
		return v, errors.New("los tengo, y aún no los he comprobado")
	}
	if p := s.gestor.uno(); p != nil {
		return v, p.CarreraVale(ctx, carrera, apunte)
	}
	return v, nil
}

// paraSeguir da la carrera de la que puede partir la siguiente, con la huella y el número de su último paso. Si ok es falso, se parte de lo que usa la red.
func (s *servidor) paraSeguir(ctx context.Context) (carrera, huella string, paso int, ok bool) {
	if p := s.gestor.uno(); p != nil {
		return p.ParaSeguir(ctx)
	}
	return "", "", 0, false
}

// --- Las mejoras que cumplen todo ---

// Los puestos de este servidor pueden firmar sin que nadie las permita una a una las mejoras que lo cumplen todo (acciones.RevisarMejora, con Solo). Y si nadie ha
// redactado la que toca, la redactan: así lo que aprende la red llega a la IA que contesta aunque no quede nadie que dé órdenes. Es un ajuste del servidor
// (--mejoras-solas), y en la moneda definitiva viene apagado.

const (
	// diasMejora son los DIA que hay para reunir las firmas de una mejora que nadie ha pedido. Si no se consigue, empieza otra ronda y le toca antes a otro puesto.
	diasMejora = 4
	// maxCandidatas que se miran de cada puesto: lo que enseña lo escribe él.
	maxCandidatas = 2
)

// solas junta las mejoras que enseñan firmadas los demás puestos y, si no hay ninguna y toca, la que redacta este servidor.
func (g *gestorSillas) solas(ctx context.Context, vistos [tipos.NumPuestos]acciones.Visto) (l []acciones.Accion, err error) {
	if !g.s.o.mejorasSolas || g.s.aprendido == nil || g.s.o.red.Perfil.Ensenar.Parte == 0 {
		return nil, nil
	}
	n, err := g.s.notaSinUsar(ctx)
	if err != nil || n == nil {
		return nil, err
	}
	numero, ahora := g.s.vig.Lista().Siguiente(), int64(0)
	if ahora, err = g.s.cadena.Ahora(ctx); err != nil {
		return nil, err
	}
	for _, v := range vistos {
		suyas := 0
		for _, a := range v.Acciones {
			if x := a.Accion; x != nil && a.Firma != "" && x.Vigencia != nil && x.Vigencia.Numero == numero && x.Caduca.Unix() > ahora && suyas < maxCandidatas {
				suyas++
				if !slices.ContainsFunc(l, func(y acciones.Accion) bool { return string(y.Fichero()) == string(x.Fichero()) }) {
					l = append(l, *x)
				}
			}
		}
	}
	if len(l) == 0 {
		a, err := g.redactarSola(ctx, n, numero, ahora)
		if err != nil || a == nil {
			return nil, err
		}
		l = append(l, *a)
	}
	return l, nil
}

// redactarSola escribe la mejora de una nota si le toca a este servidor. Los nueve puestos van por orden, y en cada ronda empieza otro: así no salen nueve a la vez, y uno
// que falte solo hace esperar un rato.
func (g *gestorSillas) redactarSola(ctx context.Context, n *notas.Aprobada, numero int, ahora int64) (*acciones.Accion, error) {
	s, dia := g.s, g.s.o.red.Perfil.Dia
	base := ""
	g.mu.RLock()
	if len(g.bases) > 0 {
		base = strings.TrimRight(g.bases[0], "/")
	}
	mios := []int{}
	for i, a := range g.abiertas {
		if a != nil {
			mios = append(mios, i)
		}
	}
	g.mu.RUnlock()
	if len(mios) == 0 || base == "" {
		return nil, nil
	}
	x, err := s.cadena.Aprobado(ctx, notas.Clave(n.Semana))
	if err != nil || x.Cuando == 0 {
		return nil, err
	}
	ronda := (ahora - x.Cuando) / (diasMejora * dia)
	empieza, turno := x.Cuando+ronda*diasMejora*dia, max(dia/4, 3)
	orden := tipos.NumPuestos
	for _, i := range mios {
		orden = min(orden, (i+int(ronda))%tipos.NumPuestos)
	}
	caduca := empieza + diasMejora*dia
	if ahora < empieza+int64(orden)*turno || ahora > caduca-dia/2 {
		return nil, nil
	}
	clave := fmt.Sprint(n.Sha256, numero, ronda)
	if g.redactada.clave == clave {
		return g.redactada.a, nil
	}
	sabe, err := s.aprendido.Leer(n.Despues)
	if err != nil {
		return nil, nil // en cuanto lo tenga la puerta
	}
	l, donde := s.vig.Lista(), base+"/v1/ficheros"
	m, err := mejoras.De(ctx, s.traer, l.Ultima(), sabe, donde)
	if err != nil {
		return nil, fmt.Errorf("no puedo preparar la mejora de la semana %d: %w", n.Semana, err)
	}
	v := vigencias.Vigencia{V: 1, Red: strings.ToLower(s.o.red.Contratos.Liquidador), N: numero, Desde: l.PrimerTurno(caduca), Trabajos: m.Trabajos}
	sha := sobre.ID(v.Fichero())
	m.Ficheros[sha] = v.Fichero()
	p := m.Modelo.Parche
	for k, b := range m.Ficheros { // los dos grandes los da ya la custodia
		if k != p.Aprendido && k != p.Sha256 {
			if err := g.guardarFichero(k, b); err != nil {
				return nil, err
			}
		}
	}
	a := &acciones.Accion{V: 1, Red: v.Red, Vigencia: &acciones.Vigencia{Numero: numero, Sha256: sha, Direccion: donde + "/" + sha},
		Motivo: fmt.Sprintf("Lo que aprendió la red hasta la semana %d, según su nota", n.Semana), Caduca: time.Unix(caduca, 0).UTC()}
	g.redactada.clave, g.redactada.a = clave, a
	s.reg.Info("lo que ha aprendido la red puede pasar a ser el modelo de todos: propongo el cambio a los demás puestos", "semana", n.Semana, "vigencia", numero, "mejora_milesimas", n.Mejora, "aprendido", n.Despues)
	return a, nil
}

// guardarFichero lo deja en el disco y hace que lo dé la puerta.
func (g *gestorSillas) guardarFichero(sha string, b []byte) error {
	dir := filepath.Join(g.s.carpetaRed(), "ficheros")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := escribirBytes(filepath.Join(dir, sha), b); err != nil {
		return err
	}
	g.s.puerta.Ofrecer(b)
	return nil
}

// anunciarMejora envía una que ya ha firmado un puesto de aquí, cuando la enseñan firmada bastantes. Cada servidor espera su turno, para no pagar todos la comisión.
func (g *gestorSillas) anunciarMejora(ctx context.Context, a acciones.Accion, vistos [tipos.NumPuestos]acciones.Visto, abiertas [tipos.NumPuestos]*sillaAbierta) error {
	c, id, err := a.ParaElContrato(g.s.o.red)
	if err != nil {
		return err
	}
	var aqui []acciones.Apunte
	primero, firmada := tipos.NumPuestos, false
	for i, x := range abiertas {
		if x != nil && x.mesa != nil {
			primero = min(primero, i)
			for _, y := range x.mesa.Apuntes() {
				aqui = append(aqui, y)
				firmada = firmada || y.ID == acciones.Texto(id) && y.Firma != ""
			}
		}
	}
	if !firmada {
		return nil
	}
	titulares, err := g.s.cadena.Asientos(ctx)
	if err != nil {
		return err
	}
	resumen, err := cadena.ResumenDeAccion(g.s.o.red.CadenaID, common.HexToAddress(g.s.o.red.Contratos.Liquidador), c)
	if err != nil {
		return err
	}
	f := acciones.Buscar(vistos, aqui, titulares, id, resumen, false)
	if f.Cuantas() < tipos.Quorum {
		return nil
	}
	if g.reunidas == nil {
		g.reunidas = map[[32]byte]time.Time{}
	}
	desde, ya := g.reunidas[id]
	if !ya {
		desde = time.Now()
		g.reunidas[id] = desde
	}
	if time.Since(desde) < time.Duration(primero)*max(time.Duration(g.s.o.red.Perfil.Dia)*time.Second/96, time.Second) {
		return nil
	}
	if g.s.cadena.SePuedeAnunciar(ctx, c) != nil {
		return nil // ya la ha anunciado otro, o ya no se puede
	}
	tx, err := g.s.cadena.Programar(ctx, c, f.De)
	if err != nil {
		return fmt.Errorf("no puedo anunciar una mejora que ya está firmada: %w", err)
	}
	if tx != "" {
		g.s.reg.Info("mejora anunciada", "que", acciones.Describir(g.s.o.red, c), "firman", fmt.Sprint(f.Puestos()), "tx", tx)
	}
	return nil
}
