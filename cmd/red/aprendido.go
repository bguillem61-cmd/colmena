package main

// Lo que ha aprendido la red, en un servidor: su puerta lo guarda y lo da, y sus puestos hacen que pase a ser el modelo de todos sin que lo pida nadie. Las órdenes para
// personas están en mejora.go.

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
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
		HTTP: enlace.NuevoHTTP(s.o.red.Perfil.Nombre == "local"), Traer: s.traer, Bajar: s.bajadas.Fichero, Lista: s.vig.Lista, Permitidas: s.vigenciasPermitidas, Nota: s.notaSinUsar, Notas: s.notasAprobadas, Examinan: s.loQueSeExamina, Partidas: s.partidas, Mesas: s.mesas,
		Finales: func(ctx context.Context) map[string]string {
			m := map[string]string{}
			for _, f := range ensenar.Finales(ctx, s.carpetaRed()) {
				m[f.Sha256] = f.Ruta
			}
			return m
		}, Sabe: func(sha string) ([]string, []string) { return ensenar.Aprendido(s.carpetaRed(), sha) }, Registro: s.reg})
}

// loQueSeExamina son los ficheros que nombran los exámenes abiertos aquí: los tiene que poder bajar quien contesta, y hacen falta después para la mejora o el relevo que salga de ellos.
func (s *servidor) loQueSeExamina() (l []string) {
	if s.examenes == nil {
		return nil
	}
	for _, e := range s.examenes.Encargos() {
		l = append(l, e.Despues, e.Antes, e.Usa, e.DeLaRed)
	}
	return l
}

// partidas es lo que ya sabían al empezar las aspirantes que se examinan aquí, y dónde dicen que está.
func (s *servidor) partidas() map[string][]string {
	l := map[string][]string{}
	if s.examenes == nil {
		return l
	}
	c, fin := context.WithTimeout(context.Background(), 20*time.Second)
	defer fin()
	for _, e := range s.examenes.Encargos() {
		if e.Aspirante != "" && e.Antes != "" && e.PartidaEs == "" {
			if a, err := s.aspirante(c, e.Aspirante); err == nil && a.ParteDe == e.Antes {
				l[e.Antes] = a.Fuentes
			}
		}
	}
	return l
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

// notaSinUsar es la nota que dice qué tiene que pasar a usar la red y todavía no usa: la de la aspirante que la ha superado (acciones.ElRelevo) o, si no hay ninguna, la última que dice que mejora ella lo
// suficiente. nil si no hay.
func (s *servidor) notaSinUsar(ctx context.Context) (*notas.Aprobada, error) {
	n, _, err := s.notaDecidida(ctx)
	return n, err
}

// notaDecidida dice además desde cuándo se sabe que es esa.
func (s *servidor) notaDecidida(ctx context.Context) (n *notas.Aprobada, desde int64, err error) {
	if s.o.red.Perfil.Ensenar.Parte == 0 {
		return nil, 0, nil
	}
	con := acciones.Config{Red: s.o.red, Cadena: s.cadena, Traer: s.traer}
	s.conLoAprendido(&con)
	paradas, err := s.vetadas(ctx)
	if err != nil {
		return nil, 0, err
	}
	con.Paradas = slices.Collect(maps.Values(paradas))
	r, noSeSabe := acciones.ElRelevo(ctx, con, s.vig.Lista())
	if r != nil {
		n = &r.Nota
	} else {
		m, _, err := mejoras.Ficha(ctx, s.traer, s.vig.Lista().Ultima())
		if err != nil {
			return nil, 0, err
		}
		var noSe error
		n, err = acciones.NotaDe(ctx, con, func(n notas.Nota) bool {
			if noSe != nil || n.Mejora < acciones.MinimoMejora(s.o.red.Perfil) || n.Antes != m.Parche.Sigue() {
				return false
			}
			err := s.basta(ctx, n.Semana)
			if err != nil && !errors.Is(err, acciones.ErrPocaGente) {
				noSe = err
			}
			return err == nil
		})
		if noSe != nil {
			return nil, 0, noSe
		}
		if errors.Is(err, acciones.ErrSinNota) {
			return nil, 0, nil
		}
		if err != nil {
			return nil, 0, err
		}
	}
	otras := map[string]bool{}
	if s.examenes != nil {
		for _, g := range s.examenes.Guardas()[1:] {
			if q, hay := g.De(n.Semana); hay {
				otras[q.Encargo.Aspirante] = true
			}
		}
	}
	l, err := s.notasDeAspirantes(ctx, n.Semana)
	if err != nil {
		noSeSabe = err
	}
	for _, x := range l {
		otras[x.Aspirante] = true
	}
	if desde, err = desdeCuandoSeSabe(n, otras, noSeSabe == nil, s.o.red.Perfil.Dia, func(clave [32]byte) (int64, error) {
		x, err := s.cadena.Aprobado(ctx, clave)
		return x.Cuando, err
	}); err != nil {
		return nil, 0, err
	}
	if ahora, err := s.cadena.Ahora(ctx); err != nil || ahora < desde {
		return nil, 0, err
	}
	return n, desde, nil
}

// desdeCuandoSeSabe dice cuándo se puede decidir ya con una nota: cuando tienen la suya las aspirantes que se examinaron esa semana, porque puede ganar otra. Se espera 2 DIA, y no más: por una aspirante no se
// para a la red. cuando es la hora a la que se aprobó cada una; 0 = todavía no.
func desdeCuandoSeSabe(n *notas.Aprobada, otras map[string]bool, seSabe bool, dia int64, cuando func(clave [32]byte) (int64, error)) (int64, error) {
	desde, err := cuando(notas.ClaveDe(n.Aspirante, n.Semana))
	if err != nil {
		return 0, err
	}
	tope := desde + 2*dia
	for a := range otras {
		x, err := cuando(notas.ClaveDe(a, n.Semana))
		if err != nil {
			return 0, err
		}
		if x == 0 {
			x = tope
		}
		desde = max(desde, min(x, tope))
	}
	if !seSabe {
		desde = tope
	}
	return desde, nil
}

// basta dice por qué la nota que sacó esa semana la IA de la red no basta para que cambie sola lo que usa, o nil. Sin ningún puesto aquí no se sabe, y tampoco se firma nada.
func (s *servidor) basta(ctx context.Context, e uint32) error {
	if s.gestor == nil {
		return nil
	}
	p := s.gestor.uno()
	if p == nil {
		return nil
	}
	h, err := p.HistoriaDeEnsenar(ctx, e)
	if err != nil || h == nil {
		return err
	}
	nota, err := s.notaDe(ctx, e)
	if err != nil {
		return err
	}
	// Cuál valía lo dice lo que acordaron examinar los nueve: una que se enseñe después, aunque vaya antes, no cambia nada. Si aquí ya no está, la que saldría ahora.
	var x *asiento.Examinable
	acordado := ""
	if s.examenes != nil {
		q, _ := s.examenes.De(e)
		acordado = q.Encargo.Carrera
	}
	if hora := examenes.PlazosDe(s.o.red, e).Abre; nota != nil && nota.Carrera == acordado {
		x, err = p.Examinar(ctx, e, hora, nota.Carrera, nota.Apunte)
	} else {
		x, err = p.ParaExaminar(ctx, e, hora)
	}
	if err != nil {
		return err
	}
	if nota != nil && (x == nil || nota.Carrera != cmp.Or(acordado, x.Carrera)) {
		return fmt.Errorf("la nota de la semana %d es de otra carrera que la que valía por su orden: la decidieron personas, y que la red pase a usar lo que se aprendió en ella lo tienen que decidir también", e)
	}
	if x == nil || examenes.Poca(x.Unidades, h.De) {
		return acciones.ErrPocaGente
	}
	return nil
}

// conLoAprendido añade a lo que necesita quien decide lo que ya sabe este servidor de lo aprendido.
func (s *servidor) conLoAprendido(c *acciones.Config) {
	if s.aprendido == nil {
		return
	}
	c.Mejora, c.Paso, c.DeLaSemana, c.DeAspirantes, c.Suma, c.HuellaDe = s.aprendido.Comprobar, s.pasoComprobado, s.notaDe, s.notasDeAspirantes, s.queSuma, s.huellaDe
	c.Basta = s.basta
	c.Atras = func(_ context.Context, carrera, apunte string, f func(string) bool) error {
		if s.gestor != nil {
			if p := s.gestor.uno(); p != nil {
				return p.Atras(carrera, apunte, "", f)
			}
		}
		return errors.New("no hay ningún puesto abierto")
	}
}

// notasDeAspirantes son las aprobadas de una semana, por orden de su nombre. Se vuelve a preguntar de vez en cuando.
func (s *servidor) notasDeAspirantes(ctx context.Context, e uint32) ([]notas.Aprobada, error) {
	v := &s.vistas
	v.mu.Lock()
	x, hay := v.otras[e]
	v.mu.Unlock()
	if hay && time.Now().Before(x.hasta) {
		return x.l, nil
	}
	todas, ahora, err := s.anunciadas(ctx)
	if err != nil {
		return nil, err
	}
	l, err := acciones.NotasDeAspirantes(ctx, acciones.Config{Red: s.o.red, Cadena: s.cadena, Traer: s.traer}, todas, ahora, e)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.otras == nil {
		v.otras = map[uint32]notasDeOtras{}
	}
	v.otras[e] = notasDeOtras{l, time.Now().Add(s.cadaNota())}
	return l, nil
}

type notasDeOtras struct {
	l     []notas.Aprobada
	hasta time.Time
}

// delFondo son las primeras acciones de la cadena, hasta la que sigue en pie: ya no cambian, y leerlas cuesta una consulta por cada una.
type delFondo struct {
	mu         sync.Mutex
	terminadas []cadena.Anuncio
}

// anunciadas son todas las acciones del Fondo, y la hora de la cadena.
func (s *servidor) anunciadas(ctx context.Context) (l []cadena.Anuncio, ahora int64, err error) {
	if ahora, err = s.cadena.Ahora(ctx); err != nil {
		return nil, 0, err
	}
	f := &s.fondo
	f.mu.Lock()
	defer f.mu.Unlock()
	n := len(f.terminadas)
	nuevas, err := s.cadena.Acciones(ctx, n)
	if err != nil {
		return nil, 0, err
	}
	l = append(slices.Clip(f.terminadas), nuevas...)
	for n < len(l) && !l[n].EnPie(ahora, s.o.red.Perfil.Dia) {
		n++
	}
	f.terminadas = l[:n]
	return l, ahora, nil
}

// notasRegistradas recuerda lo que ya no puede cambiar de las notas que hay en el Registro.
type notasRegistradas struct {
	mu sync.Mutex
	m  map[int64]mejoras.Donde
}

// notasAprobadas son las notas de las semanas que todavía se miran, de la más nueva a la más vieja, con dónde se publicaron. No hace falta haber conseguido su fichero.
func (s *servidor) notasAprobadas(ctx context.Context) (l []mejoras.Donde, err error) {
	c, p, v := s.o.red.Contratos, s.o.red.Perfil, &s.enRegistro
	if p.Ensenar.Parte == 0 {
		return nil, nil
	}
	ahora, err := s.cadena.Ahora(ctx) // antes que lo demás: hasta entonces no falta nada
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[int64]mejoras.Donde{}
	}
	hoy := max(ahora-c.Genesis, 0) / p.Epoca()
	for e := hoy; e >= 0 && e > hoy-mejoras.SemanasDeNota; e-- {
		d, sabida := v.m[e]
		if !sabida {
			a, err := s.cadena.Aprobado(ctx, notas.Clave(uint32(e)))
			if err != nil {
				return l, err
			}
			madura := c.Genesis + (e+1)*p.Epoca() + libro.DiasMadurez*p.Dia
			if a.Cuando != 0 && a.Cuando < madura {
				d = mejoras.Donde{Sha256: hex.EncodeToString(a.SHA256[:]), Direccion: a.URI}
			}
			if a.Cuando != 0 || ahora >= madura {
				v.m[e] = d
			}
		}
		if d.Sha256 != "" {
			l = append(l, d)
		}
	}
	todas, _, err := s.anunciadas(ctx) // y las de las aspirantes, que las dice la propia cadena
	for _, a := range todas {
		if d, _, es := mejoras.NotaDeAccion(s.o.red, a.Accion, ahora); es && notas.AspiranteDe(d.Direccion) != "" && a.Estado(ahora, p.Dia) == cadena.AccionHecha {
			l = append(l, d)
		}
	}
	return l, err
}

// notasVistas de cada semana. Lo que ya no puede cambiar no se vuelve a preguntar a la cadena, y lo demás, solo de vez en cuando.
type notasVistas struct {
	mu    sync.Mutex
	m     map[uint32]notaVista
	otras map[uint32]notasDeOtras // las de las aspirantes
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
	v.m[e] = notaVista{n, firme, time.Now().Add(s.cadaNota())}
	return n, nil
}

func (s *servidor) cadaNota() time.Duration {
	return min(max(time.Duration(s.o.red.Perfil.Dia)*time.Second/96, time.Second), 15*time.Minute)
}

// pasoComprobado dice lo que había aprendido una carrera en un paso, según los registros que tiene y ha comprobado este servidor.
func (s *servidor) pasoComprobado(ctx context.Context, carrera, apunte string) (carreras.Visto, error) {
	g := s.gestor.registros()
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

// paraSeguir da la carrera de la que puede partir la siguiente, con la huella y el número de su último paso: la que la mesa de este servidor llevó hasta el final, si es de la última semana, o la que vale (asiento.ParaSeguir). Si ok es falso, se parte de
// lo que usa la red: porque no hay ninguna, o porque lleva dentro algo que tres puestos no quisieron sumarle al modelo, o no se sabe.
func (s *servidor) paraSeguir(ctx context.Context) (carrera, huella string, paso int, ok bool) {
	p := s.gestor.uno()
	if p == nil {
		return "", "", 0, false
	}
	semana := ensenar.Semana{Genesis: s.o.red.Contratos.Genesis, Dura: s.o.red.Perfil.Epoca()}
	var suya []string
	if x := ensenar.UltimaAcabada(s.carpetaRed(), s.sePaga(semana)); x != nil {
		suya = append(suya, x.Carrera)
	}
	if carrera, huella, paso, ok = p.ParaSeguir(ctx, uint32(semana.De(time.Now().Unix())), suya...); !ok {
		return "", "", 0, false
	}
	paradas, oficial, err := s.paradas(ctx)
	if err == nil && len(paradas) > 0 {
		err = p.Atras(carrera, "", huella, func(h string) bool { ok = ok && !paradas[h]; return ok && h != oficial })
	}
	if err != nil || !ok {
		s.reg.Info("la carrera siguiente parte de lo que usa la red, y no de donde acabó la última: lleva dentro algo que vetaron tres puestos, o no lo sé", "ultima", carrera, "error", err)
		return "", "", 0, false
	}
	return carrera, huella, paso, true
}

// vetadas son las vigencias que vetaron tres puestos. Si ahora no contesta la cadena, las que se sabían: por un fallo de un momento no se tira lo que aprendió una semana.
func (s *servidor) vetadas(ctx context.Context) (l map[string]acciones.Vigencia, err error) {
	todas, ahora, err := s.anunciadas(ctx)
	contesta := err == nil
	l = map[string]acciones.Vigencia{}
	for _, a := range todas {
		if n, d, es := mejoras.DeAccion(s.o.red, a.Accion); es && a.Estado(ahora, s.o.red.Perfil.Dia) == cadena.AccionVetada {
			l[d.Sha256] = acciones.Vigencia{Numero: n, Sha256: d.Sha256, Direccion: d.Direccion}
		}
	}
	return l, s.recordar(func(m *memoria) bool {
		if !contesta {
			l = maps.Clone(m.Vetadas)
			return false
		}
		cambia := !maps.Equal(l, m.Vetadas)
		m.Vetadas = maps.Clone(l)
		return cambia
	})
}

// paradas son las huellas de lo que tres puestos no quisieron sumarle al modelo, menos la de lo que usa ahora la red, que va aparte: eso ya lo aprobaron.
func (s *servidor) paradas(ctx context.Context) (paradas map[string]bool, oficial string, err error) {
	if s.o.red.Contratos.Registro == "" {
		return nil, "", nil
	}
	vetadas, err := s.vetadas(ctx)
	if err != nil {
		return nil, "", err
	}
	paradas = map[string]bool{}
	for _, v := range vetadas {
		sabe, h, err := s.queSuma(ctx, v)
		if err != nil {
			return nil, "", err
		}
		if sabe != "" {
			paradas[h] = true
		}
	}
	if len(paradas) == 0 {
		return nil, "", nil
	}
	m, _, err := mejoras.Ficha(ctx, s.traer, s.vig.Lista().Ultima())
	if sabe := m.Parche.Sigue(); err == nil && sabe != "" {
		oficial, err = s.huellaDe(ctx, sabe)
		delete(paradas, oficial)
	}
	return paradas, oficial, err
}

// memoria es lo que recuerda este servidor de lo aprendido aunque después desaparezcan los ficheros: qué le sumaba al modelo cada vigencia anunciada, y la huella de los números de cada fichero.
type memoria struct {
	mu      sync.Mutex
	leida   bool
	otra    map[string]time.Time         // cuándo volver a buscar lo que no se encontró
	Sumas   map[string]string            `json:"sumas"`   // sha256 de la vigencia: el de lo aprendido; vacío, nada
	Huellas map[string]string            `json:"huellas"` // sha256 de lo aprendido: su huella
	Vetadas map[string]acciones.Vigencia `json:"vetadas"` // las vigencias que vetaron tres puestos, por su sha256
}

func (s *servidor) recordar(f func(m *memoria) bool) error {
	m, ruta := &s.memoria, filepath.Join(s.carpetaRed(), "mejoras.json")
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.leida {
		b, err := os.ReadFile(ruta)
		if err == nil {
			err = json.Unmarshal(b, m)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no entiendo lo que recordaba de las mejoras (%s): %w", ruta, err)
		}
		if m.leida, m.otra = true, map[string]time.Time{}; m.Sumas == nil {
			m.Sumas = map[string]string{}
		}
		if m.Huellas == nil {
			m.Huellas = map[string]string{}
		}
	}
	if !f(m) {
		return nil
	}
	b, err := json.Marshal(m)
	if err == nil {
		err = escribirBytes(ruta, b)
	}
	return err
}

// queSuma dice qué le sumaba al modelo una vigencia: el sha256 de lo aprendido y su huella. Lo que no encuentra no lo busca en cada vuelta.
func (s *servidor) queSuma(ctx context.Context, v acciones.Vigencia) (sabe, huella string, err error) {
	ya, descansa := false, false
	if err = s.recordar(func(m *memoria) bool {
		sabe, ya = m.Sumas[v.Sha256]
		descansa = time.Now().Before(m.otra[v.Sha256])
		return false
	}); err != nil {
		return "", "", err
	}
	if !ya {
		if descansa {
			return "", "", errors.New("hace poco no la encontré en ningún sitio")
		}
		if sabe, err = acciones.QueSuma(ctx, s.traer, v); err != nil {
			s.recordar(func(m *memoria) bool { m.otra[v.Sha256] = time.Now().Add(s.rato()); return false })
			return "", "", err
		}
		if err = s.recordar(func(m *memoria) bool { m.Sumas[v.Sha256] = sabe; return true }); err != nil {
			return "", "", err
		}
	}
	if sabe != "" {
		huella, err = s.huellaDe(ctx, sabe)
	}
	return sabe, huella, err
}

// huellaDe algo aprendido: de memoria, de lo que guarda esta puerta o de las demás.
func (s *servidor) huellaDe(ctx context.Context, sabe string) (huella string, err error) {
	descansa := false
	if err = s.recordar(func(m *memoria) bool {
		huella = m.Huellas[sabe]
		descansa = time.Now().Before(m.otra[sabe])
		return false
	}); err != nil || huella != "" {
		return huella, err
	}
	var b []byte
	if s.aprendido != nil {
		b, err = s.aprendido.Leer(sabe)
	}
	if b == nil && !descansa {
		if b, err = vigencias.Pedir(ctx, s.traer, sabe, ""); err != nil {
			s.recordar(func(m *memoria) bool { m.otra[sabe] = time.Now().Add(s.rato()); return false })
		}
	}
	if b == nil {
		return "", fmt.Errorf("no consigo lo aprendido %.12s…: %w", sabe, cmp.Or(err, errors.New("hace poco no lo encontré")))
	}
	if huella, err = aprendido.Huella(b); err != nil {
		return "", err
	}
	return huella, s.recordar(func(m *memoria) bool { m.Huellas[sabe] = huella; return true })
}

func (s *servidor) rato() time.Duration {
	return min(max(time.Duration(s.o.red.Perfil.Dia)*time.Second/24, time.Second), time.Hour)
}

// --- Las mejoras que cumplen todo ---

// Los puestos de este servidor pueden firmar sin que nadie las permita una a una las mejoras que lo cumplen todo (acciones.RevisarMejora, con Solo). Y si nadie ha
// redactado la que toca, la redactan: así lo que aprende la red llega a la IA que contesta aunque no quede nadie que dé órdenes. Es un ajuste del servidor
// (--mejoras-solas), y viene encendido.

// diasMejora son los DIA que hay para reunir las firmas de una mejora que nadie ha pedido. Si no se consigue, empieza otra ronda y le toca antes a otro puesto.
const diasMejora = 4

// ronda es una ocasión de reunir las firmas. Los nueve puestos van por turnos, y en cada ronda empieza uno distinto: así no salen nueve mejoras a la vez, y uno que falte solo
// hace esperar un rato.
type ronda struct {
	n                      int64 // cuál es, desde que se aprobó la nota
	empieza, turno, caduca int64
}

func rondaDe(aprobada, ahora, dia int64) ronda {
	n := (ahora - aprobada) / (diasMejora * dia)
	empieza := aprobada + n*diasMejora*dia
	return ronda{n, empieza, max(dia/4, 3), empieza + diasMejora*dia}
}

// desde da la misma ronda si no se ha podido proponer nada hasta esa hora: a nadie le ha llegado el turno mientras tanto. Si no, al acabar la espera les llegaría a todos a la vez, y con tres propuestas distintas
// ninguna junta seis firmas.
func (r ronda) desde(hora int64) ronda {
	r.empieza = max(r.empieza, hora)
	return r
}

// lesToca son los puestos, contados desde 0, a los que ya les ha llegado el turno, por orden.
func (r ronda) lesToca(ahora int64) (l []int) {
	for i := int64(0); i < tipos.NumPuestos && ahora >= r.empieza+i*r.turno; i++ {
		l = append(l, int(((i-r.n)%tipos.NumPuestos+tipos.NumPuestos)%tipos.NumPuestos))
	}
	return l
}

// solas son las mejoras que los puestos de este servidor pueden firmar sin que nadie se las permita, por el orden en que tienen que intentarlo. Solo la que escribiría este mismo
// programa, letra por letra, en el servidor de un puesto al que ya le ha llegado el turno. Así quien la propone no elige ni el motivo, ni la fecha, ni qué más lleva; y un puesto
// malo no puede enseñar una distinta a cada uno para que nunca se junten seis firmas de la misma.
func (g *gestorSillas) solas(ctx context.Context, vistos [tipos.NumPuestos]acciones.Visto) ([]acciones.Accion, error) {
	if !g.s.o.mejorasSolas || g.s.aprendido == nil || g.s.o.red.Perfil.Ensenar.Parte == 0 {
		return nil, nil
	}
	n, desde, err := g.s.notaDecidida(ctx)
	if err != nil || n == nil {
		return nil, err
	}
	ahora, err := g.s.cadena.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	x, err := g.s.cadena.Aprobado(ctx, notas.ClaveDe(n.Aspirante, n.Semana))
	if err != nil || x.Cuando == 0 {
		return nil, err
	}
	dia, numero := g.s.o.red.Perfil.Dia, g.s.vig.Lista().Siguiente()
	r := rondaDe(x.Cuando, ahora, dia).desde(desde)
	if ahora > r.caduca-dia/2 {
		return nil, nil // ya no da tiempo: en la siguiente
	}
	if q, clave := &g.mejora, fmt.Sprint(n.Sha256, " ", numero, " ", r.n); q.clave != clave {
		q.clave, q.escritas, q.vistas = clave, map[string]*acciones.Accion{}, map[string]time.Time{}
	}
	return g.elegir(vistos, r.lesToca(ahora), time.Duration(r.turno)*time.Second, func(i int) (*acciones.Accion, error) {
		base, si := strings.CutSuffix(g.s.sil.URL(i), fmt.Sprintf("/a%d", i+1))
		if !si || !g.esMio(i) && !ensenan(vistos, numero, base) {
			return nil, nil
		}
		return g.laDe(ctx, n, numero, r, base)
	})
}

func (g *gestorSillas) esMio(i int) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.abiertas[i] != nil
}

// ensenan dice si algún puesto enseña firmada una vigencia con ese número publicada en esa puerta.
func ensenan(vistos [tipos.NumPuestos]acciones.Visto, numero int, base string) bool {
	return slices.ContainsFunc(vistos[:], func(v acciones.Visto) bool {
		return slices.ContainsFunc(v.Acciones, func(a acciones.Apunte) bool {
			return a.Firma != "" && a.Accion != nil && a.Accion.Vigencia != nil && a.Accion.Vigencia.Numero == numero && strings.HasPrefix(a.Accion.Vigencia.Direccion, base+"/")
		})
	})
}

// elegir pone primero las que ya enseña firmadas algún puesto. La de este servidor, si le ha llegado el turno, solo si no hay otra, o si las que hay llevan ya un turno entero a la
// vista: si aquí se pudiera firmar alguna, ya estaría firmada.
func (g *gestorSillas) elegir(vistos [tipos.NumPuestos]acciones.Visto, turnos []int, turno time.Duration, la func(i int) (*acciones.Accion, error)) (l []acciones.Accion, err error) {
	var mia *acciones.Accion
	esperar := false
	for _, i := range turnos {
		a, err := la(i)
		if err != nil {
			return nil, err
		}
		if a == nil {
			continue
		}
		es := string(a.Fichero())
		if slices.ContainsFunc(vistos[:], func(v acciones.Visto) bool {
			return slices.ContainsFunc(v.Acciones, func(x acciones.Apunte) bool {
				return x.Firma != "" && x.Accion != nil && string(x.Accion.Fichero()) == es
			})
		}) {
			if _, ya := g.mejora.vistas[es]; !ya {
				g.mejora.vistas[es] = time.Now()
			}
			esperar = esperar || time.Since(g.mejora.vistas[es]) < turno
			l = append(l, *a)
		} else if mia == nil && g.esMio(i) {
			mia = a
		}
	}
	if mia != nil && !esperar {
		l = append(l, *mia)
	}
	return l, nil
}

// laDe es la mejora de una nota que propone en esa ronda el servidor que está en esa dirección. Con lo mismo, sale igual en todos. nil si aquí no se tiene todavía lo aprendido.
func (g *gestorSillas) laDe(ctx context.Context, n *notas.Aprobada, numero int, r ronda, base string) (*acciones.Accion, error) {
	if a := g.mejora.escritas[base]; a != nil {
		return a, nil
	}
	s := g.s
	sabe, err := s.aprendido.Leer(n.Despues)
	if err != nil {
		return nil, nil // en cuanto lo tenga la puerta
	}
	l, donde := s.vig.Lista(), base+"/v1/ficheros"
	var m mejoras.Hecha
	desde, motivo := l.PrimerTurno(r.caduca), fmt.Sprintf("Lo que aprendió la red hasta la semana %d, según su nota", n.Semana)
	if n.Aspirante == "" {
		m, err = mejoras.De(ctx, s.traer, l.Ultima(), sabe, donde)
	} else if a, e := s.aspirante(ctx, n.Aspirante); e != nil {
		err = e
	} else {
		m, err = mejoras.DeOtra(ctx, s.traer, l.Ultima(), a, sabe, donde)
		desde, motivo = l.PrimeroDeSemana(desde), fmt.Sprintf("La aspirante %.12s… superó a la IA de la red en la semana %d, según su nota, y pasa a ser la de todos", n.Aspirante, n.Semana)
	}
	if err != nil {
		return nil, fmt.Errorf("no puedo preparar la mejora de la semana %d: %w", n.Semana, err)
	}
	v := vigencias.Vigencia{V: 1, Red: strings.ToLower(s.o.red.Contratos.Liquidador), N: numero, Desde: desde, Trabajos: m.Trabajos}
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
		Motivo: motivo, Caduca: time.Unix(r.caduca, 0).UTC()}
	g.mejora.escritas[base] = a
	if n.Aspirante != "" {
		s.reg.Info("una aspirante ha superado a la IA de la red y puede pasar a ser la de todos", "aspirante", n.Aspirante, "semana", n.Semana, "vigencia", numero, "supera_milesimas", n.Supera, "desde_el_turno", desde, "lo_propone", base)
	} else {
		s.reg.Info("lo que ha aprendido la red puede pasar a ser el modelo de todos", "semana", n.Semana, "vigencia", numero, "mejora_milesimas", n.Mejora, "aprendido", n.Despues, "lo_propone", base)
	}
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
		return fmt.Errorf("no puedo anunciar una decisión que ya está firmada: %w", err)
	}
	if tx != "" {
		g.s.reg.Info("anunciada una decisión que han tomado solos los puestos", "que", acciones.Describir(g.s.o.red, c), "firman", fmt.Sprint(f.Puestos()), "tx", tx)
	}
	return nil
}
