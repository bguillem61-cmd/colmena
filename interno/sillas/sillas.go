// Paquete sillas: quién ocupa cada uno de los nueve puestos y en qué dirección está.
//
//   - Quién lo dice solo el contrato (Liquidador.cambios). red.json es la primera pista: vale mientras no se
//     haya podido leer la cadena ni una vez.
//   - Dónde lo dice el propio titular en un anuncio firmado. Puertas y puestos se copian los anuncios unos a
//     otros, pero nadie puede inventar uno: cada programa comprueba la firma y mira en su propia lectura de
//     la cadena si quien firma ocupa esa silla. Una puerta que esconde uno no gana nada: lo dan las demás.
package sillas

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Lector es lo que hace falta leer de la cadena.
type Lector interface {
	Ahora(ctx context.Context) (int64, error)
	Cambios(ctx context.Context) ([]cadena.CambioSilla, error)
}

// Config de un seguidor. Solo Red es obligatoria.
type Config struct {
	Red          perfil.Red
	Cadena       Lector          // nil = sin cadena: sigue con lo último que supo o con red.json
	Ruta         string          // fichero donde guarda lo último que sabe; vacío = solo en memoria
	Mudas        string          // y otro para las puertas del Registro que no contestan; vacío = solo en memoria
	Bastan       int             // servidores distintos que se buscan en el Registro; 0 = 12
	HTTP         *http.Client    // para copiar anuncios; nil = uno que nunca visita direcciones internas
	Puertas      func() []string // otras puertas a las que preguntar, además de las de red.json
	SoloHistoria bool            // no copia direcciones: a un voluntario le basta con saber quién ocupa cada silla
	Plazos       bool            // lee también cuándo caduca cada silla y su última señal de vida, para enseñarlo
	Cada         time.Duration   // entre lecturas; 0 = un minuto, o 2 s en la red de pruebas local
	Registro     *slog.Logger
	Ahora        func() time.Time // solo para pruebas
}

// Errores que otros programas distinguen por su código.
type Error struct {
	Codigo, Texto string
	Estado        int // código HTTP con el que se contesta
}

func (e *Error) Error() string { return e.Texto }

func no(estado int, codigo, formato string, a ...any) error {
	return &Error{Codigo: codigo, Texto: fmt.Sprintf(formato, a...), Estado: estado}
}

// ErrSinCadena: este programa no tiene cómo leer la cadena.
var ErrSinCadena = errors.New("sin conexión con la cadena")

// Vista es una línea de GET /v1/sillas.
type Vista struct {
	Silla int          `json:"silla"` // 0..8
	Quien string       `json:"quien"`
	Desde int64        `json:"desde"` // segundos unix; 0 = no se sabe, solo se conoce red.json
	URL   string       `json:"url"`
	Sobre *tipos.Sobre `json:"sobre"` // null si nunca se ha anunciado: entonces la dirección es la de red.json
}

type Respuesta struct {
	Sillas []Vista `json:"sillas"`
}

type cuerpoSobre struct {
	Sobre tipos.Sobre `json:"sobre"`
}

// anuncio ya comprobado.
type anuncio struct {
	quien common.Address
	url   string
	ms    int64
	s     tipos.Sobre
}

// Seguidor mantiene al día quién ocupa cada silla y dónde está. Es seguro usarlo desde varios hilos.
type Seguidor struct {
	c        Config
	red      string // contrato Liquidador, en minúsculas
	local    bool
	cada     time.Duration
	reg      *slog.Logger
	http     *http.Client
	despiert chan struct{}

	lee sync.Mutex // una sola lectura de la cadena a la vez

	busca sync.Mutex       // una sola búsqueda de puertas a la vez
	mudas map[string]int64 // las que no contestaron, si no se guardan en el disco

	mu       sync.RWMutex
	h        *libro.Sillas
	sitios   [tipos.NumPuestos]*anuncio
	avisar   []func(*libro.Sillas)
	leida    time.Time // última lectura buena
	fallo    error
	guardada time.Time
	plazos   *[tipos.NumPuestos]cadena.Asiento
	plazosEn time.Time
	contesto map[string]time.Time // cuándo contestó bien por última vez cada puerta
}

type conAsientos interface {
	Asientos(ctx context.Context) ([9]cadena.Asiento, error)
}

// Plazos dice cuándo caduca cada silla y cuándo dio su titular la última señal de vida, si se ha podido leer.
func (s *Seguidor) Plazos() ([tipos.NumPuestos]cadena.Asiento, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.plazos == nil {
		return [tipos.NumPuestos]cadena.Asiento{}, false
	}
	return *s.plazos, true
}

// leerPlazos cuesta nueve consultas: se hace de vez en cuando y al cambiar una silla de manos.
func (s *Seguidor) leerPlazos(ctx context.Context) error {
	x, ok := s.c.Cadena.(conAsientos)
	s.mu.RLock()
	toca := s.plazos == nil || s.ahora().Sub(s.plazosEn) > 10*s.cada
	for i := 0; !toca && i < tipos.NumPuestos; i++ {
		toca = s.plazos[i].Quien != s.h.Titular(i).Quien
	}
	s.mu.RUnlock()
	if !ok || !s.c.Plazos || !toca {
		return nil
	}
	l, err := x.Asientos(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.plazos, s.plazosEn = &l, s.ahora()
	s.mu.Unlock()
	return nil
}

// Nuevo prepara un seguidor con lo último que se guardó o, si no hay nada, con red.json. No sale a la red.
func Nuevo(c Config) (*Seguidor, error) {
	h, err := libro.SillasDeRed(c.Red)
	if err != nil {
		return nil, err
	}
	s := &Seguidor{c: c, red: strings.ToLower(c.Red.Contratos.Liquidador), local: c.Red.Perfil.Nombre == "local", cada: c.Cada, reg: c.Registro, http: c.HTTP, h: h,
		despiert: make(chan struct{}, 1), contesto: map[string]time.Time{}}
	if !enlace.EsDir(s.red) {
		return nil, errors.New("red.json no dice cuál es el contrato Liquidador")
	}
	if s.cada == 0 {
		if s.cada = time.Minute; s.local {
			s.cada = 2 * time.Second
		}
	}
	if s.reg == nil {
		s.reg = slog.New(slog.DiscardHandler)
	}
	if s.http == nil {
		s.http = enlace.NuevoHTTP(s.local)
	}
	if s.c.Ahora == nil {
		s.c.Ahora = time.Now
	}
	if err := s.recuperar(); err != nil {
		s.reg.Warn("no puedo leer lo que sabía de los puestos; empiezo con red.json", "error", err)
	}
	return s, nil
}

// Fijas son los nueve puestos de red.json, sin cadena ni disco. Para pruebas y para lo que solo necesita una pista.
func Fijas(red perfil.Red) (*Seguidor, error) { return Nuevo(Config{Red: red}) }

// --- Consultas ---

// Historia es lo último que se sabe de quién ha ocupado cada silla.
func (s *Seguidor) Historia() *libro.Sillas { s.mu.RLock(); defer s.mu.RUnlock(); return s.h }

// De dice qué silla ocupaba una cuenta en un instante. Si no le consta ninguna, mira pronto la cadena:
// puede que acabe de sentarse.
func (s *Seguidor) De(quien common.Address, unix int64) (int, bool) {
	i, ok := s.Historia().De(quien, unix)
	if !ok {
		s.Mirar()
	}
	return i, ok
}

// Mirar pide leer la cadena cuanto antes, sin esperar a que toque. Repetirlo no hace daño.
func (s *Seguidor) Mirar() {
	select {
	case s.despiert <- struct{}{}:
	default:
	}
}

// URL de quien ocupa ahora una silla: la que él ha anunciado o, si es el de red.json, la de red.json. Vacía
// si no se sabe.
func (s *Seguidor) URL(i int) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.url(i)
}

func (s *Seguidor) url(i int) string {
	q := s.h.Titular(i).Quien
	if a := s.sitios[i]; a != nil && a.quien == q {
		return a.url
	}
	if common.HexToAddress(s.c.Red.Puestos[i].Dir) == q {
		return strings.TrimRight(s.c.Red.Puestos[i].URL, "/")
	}
	return ""
}

// Lista es la respuesta de GET /v1/sillas.
func (s *Seguidor) Lista() Respuesta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r := Respuesta{Sillas: make([]Vista, tipos.NumPuestos)}
	for i := range r.Sillas {
		p := s.h.Titular(i)
		r.Sillas[i] = Vista{Silla: i, Quien: sobre.Dir(p.Quien), Desde: p.Desde, URL: s.url(i)}
		if a := s.sitios[i]; a != nil && a.quien == p.Quien {
			c := a.s
			r.Sillas[i].Sobre = &c
		}
	}
	return r
}

// AlCambiar llama a f ahora y cada vez que se lee la cadena, con la historia que vale desde entonces.
func (s *Seguidor) AlCambiar(f func(*libro.Sillas)) {
	s.mu.Lock()
	s.avisar = append(s.avisar, f)
	h := s.h
	s.mu.Unlock()
	f(h)
}

// Aviso explica, si hace falta, que lo que se sabe puede ser viejo. Vacío = al día.
func (s *Seguidor) Aviso() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	switch {
	case s.fallo == nil && s.c.Cadena != nil && !s.leida.IsZero():
		return ""
	case s.h.Al() == 0:
		return "No puedo leer la cadena: uso los nueve puestos de red.json, que pueden haber cambiado."
	}
	return "No puedo leer la cadena: uso la lista de puestos del " + time.Unix(s.h.Al(), 0).UTC().Format("02-01-2006 15:04") + " (hora UTC)."
}

// --- La cadena ---

func (s *Seguidor) ahora() time.Time { return s.c.Ahora() }

// Refrescar lee la historia en la cadena.
func (s *Seguidor) Refrescar(ctx context.Context) error {
	if s.c.Cadena == nil {
		return ErrSinCadena
	}
	s.lee.Lock()
	defer s.lee.Unlock()
	err := s.leer(ctx)
	s.mu.Lock()
	s.fallo = err
	if err == nil {
		s.leida = s.ahora()
	}
	s.mu.Unlock()
	return err
}

func (s *Seguidor) leer(ctx context.Context) error {
	// Primero la hora y después la lista: así es seguro que hasta esa hora no falta nada.
	al, err := s.c.Cadena.Ahora(ctx)
	if err != nil {
		return err
	}
	l, err := s.c.Cadena.Cambios(ctx)
	if err != nil {
		return err
	}
	c := make([]libro.CambioSilla, len(l))
	for i, x := range l {
		c[i] = libro.CambioSilla(x)
	}
	nueva, err := libro.NuevasSillas(c, al)
	if err != nil {
		return err
	}
	s.mu.Lock()
	vieja := s.h
	switch {
	case vieja.Al() > 0 && vieja.Numero() > nueva.Numero() && vieja.Empieza(nueva):
		s.mu.Unlock()
		return nil // ese punto de acceso va atrasado: ya sabíamos más que él
	case vieja.Al() > 0 && !nueva.Empieza(vieja):
		s.reg.Warn("la historia de los puestos ha cambiado hacia atrás; uso la que dice ahora la cadena")
	case nueva.Al() < vieja.Al():
		nueva, _ = libro.NuevasSillas(c, vieja.Al())
	}
	cambia := vieja.Al() == 0 || nueva.Numero() != vieja.Numero()
	s.h = nueva
	for i, a := range s.sitios {
		if a != nil && nueva.Titular(i).Quien != a.quien {
			s.sitios[i] = nil // el anuncio era de otro dueño
		}
	}
	avisar := slices.Clone(s.avisar)
	guardar := cambia || s.ahora().Sub(s.guardada) > time.Hour
	s.mu.Unlock()
	if cambia && vieja.Al() > 0 {
		for _, x := range nueva.Cambios()[min(vieja.Numero(), nueva.Numero()):] {
			s.reg.Info("un puesto ha cambiado de manos", "puesto", x.Silla+1, "titular", sobre.Dir(x.Quien), "desde", x.Desde)
		}
	}
	for _, f := range avisar {
		f(nueva)
	}
	if guardar {
		s.guardar()
	}
	return nil
}

// AlMenos consigue una historia que llegue al menos hasta ese instante: hace falta para que las cuentas
// de una época salgan iguales en todos los programas.
func (s *Seguidor) AlMenos(ctx context.Context, unix int64) error {
	if s.Historia().Al() >= unix {
		return nil
	}
	if err := s.Refrescar(ctx); err != nil {
		return fmt.Errorf("no puedo saber quién ocupaba cada puesto: %w", err)
	}
	if al := s.Historia().Al(); al < unix {
		return fmt.Errorf("la cadena todavía no ha llegado a la hora necesaria para saber quién ocupaba cada puesto (faltan %d s)", unix-al)
	}
	return nil
}

// Correr lee la cadena y copia anuncios hasta que se cancele ctx.
func (s *Seguidor) Correr(ctx context.Context) error {
	pausa := s.cada / 6 // si alguien pide mirar antes, como mucho una vez cada tanto
	for ctx.Err() == nil {
		s.Vuelta(ctx)
		t := time.NewTimer(s.cada)
		select {
		case <-ctx.Done():
		case <-t.C:
		case <-s.despiert:
			dormir(ctx, pausa)
		}
		t.Stop()
	}
	return nil
}

func dormir(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// Vuelta hace una sola pasada: la cadena y después los anuncios.
func (s *Seguidor) Vuelta(ctx context.Context) {
	if s.c.Cadena != nil {
		c, fin := context.WithTimeout(ctx, 20*time.Second)
		antes := s.Aviso()
		err := s.Refrescar(c)
		if err == nil {
			if err := s.leerPlazos(c); err != nil && ctx.Err() == nil {
				s.reg.Debug("no puedo leer los plazos de los puestos", "error", err)
			}
		}
		fin()
		if a := s.Aviso(); err != nil && ctx.Err() == nil && a != antes {
			s.reg.Warn(a, "error", err)
		}
	}
	if !s.c.SoloHistoria {
		s.Copiar(ctx)
	}
}

// --- Anuncios ---

const (
	maxURL     = 200
	adelantoMs = 2 * 60 * 1000 // lo que puede ir adelantado el reloj de quien anuncia
)

// direccion comprueba que una URL se puede visitar. La red de pruebas local admite esta misma máquina.
func (s *Seguidor) direccion(t string) (string, error) {
	u, err := url.Parse(t)
	if err != nil || t == "" || len(t) > maxURL || t != strings.TrimRight(t, "/") || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.ForceQuery {
		return "", no(http.StatusUnprocessableEntity, "url", "Esa dirección no está bien escrita.")
	}
	if s.local {
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
			return "", no(http.StatusUnprocessableEntity, "url", "Esa dirección no se puede visitar.")
		}
		return t, nil
	}
	if err := enlace.ComprobarURL(u); err != nil {
		return "", no(http.StatusUnprocessableEntity, "url", "Esa dirección no se puede visitar: %v.", err)
	}
	return t, nil
}

// revisar comprueba un anuncio sin mirar quién ocupa la silla.
func (s *Seguidor) revisar(x tipos.Sobre) (int, *anuncio, error) {
	if len(x.C) > 2048 {
		return 0, nil, no(http.StatusRequestEntityTooLarge, "tamano", "Ese anuncio es demasiado grande.")
	}
	var t tipos.Silla
	a, err := sobre.AbrirEn(x, tipos.TSilla, &t)
	if err != nil {
		return 0, nil, no(http.StatusBadRequest, "mensaje", "El anuncio no se entiende o no está bien firmado.")
	}
	b, err := json.Marshal(t)
	switch {
	case err != nil || string(b) != string(a.Cuerpo) || t.V != 1:
		return 0, nil, no(http.StatusBadRequest, "forma", "El anuncio no está escrito en la forma acordada.")
	case t.Red != s.red:
		return 0, nil, no(http.StatusConflict, "otra_red", "Ese anuncio es de otra red.")
	case t.Silla < 0 || t.Silla >= tipos.NumPuestos:
		return 0, nil, no(http.StatusBadRequest, "silla", "Ese puesto no existe: van del 0 al 8.")
	case t.Ms > s.ahora().UnixMilli()+adelantoMs:
		return 0, nil, no(http.StatusConflict, "hora", "Ese anuncio lleva una hora que todavía no ha llegado.")
	}
	u, err := s.direccion(t.URL)
	if err != nil {
		return 0, nil, err
	}
	return t.Silla, &anuncio{quien: a.Quien, url: u, ms: t.Ms, s: x}, nil
}

// Poner acepta un anuncio si lo firma quien ocupa ahora esa silla y es más nuevo que el que había. Dice si
// ha cambiado algo.
func (s *Seguidor) Poner(ctx context.Context, x tipos.Sobre) (bool, error) {
	i, a, err := s.revisar(x)
	if err != nil {
		return false, err
	}
	cambia, err := s.poner(i, a)
	var e *Error
	if errors.As(err, &e) && e.Codigo == "titular" && s.c.Cadena != nil && s.puedeMirar() {
		// Puede que acabe de sentarse y aquí aún no se sepa.
		if s.Refrescar(ctx) == nil {
			cambia, err = s.poner(i, a)
		}
	}
	if cambia {
		s.guardar()
	}
	return cambia, err
}

// puedeMirar evita que con anuncios inventados se obligue a leer la cadena sin parar.
func (s *Seguidor) puedeMirar() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ahora().Sub(s.leida) > s.cada/6
}

func (s *Seguidor) poner(i int, a *anuncio) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.h.Titular(i)
	if p.Quien != a.quien {
		return false, no(http.StatusForbidden, "titular", "Quien firma ese anuncio no ocupa el puesto %d.", i+1)
	}
	if !p.Primero && a.ms/1000 < p.Desde {
		// De otra vez que ocupó esa misma silla.
		return false, no(http.StatusConflict, "viejo", "Ese anuncio es de antes de ocupar ese puesto.")
	}
	if v := s.sitios[i]; v != nil && v.quien == a.quien && v.ms >= a.ms {
		if v.s == a.s {
			return false, nil
		}
		return false, no(http.StatusConflict, "viejo", "Ya hay un anuncio más nuevo de ese puesto.")
	}
	s.sitios[i] = a
	return true, nil
}

// Puertas conocidas: las de red.json y las demás que se le hayan dado, sin repetir.
func (s *Seguidor) Puertas() []string {
	l := s.c.Red.Puertas
	if s.c.Puertas != nil {
		l = slices.Concat(l, s.c.Puertas())
	}
	return unicas(l)
}

// Contestan son las puertas que han contestado bien en los últimos minutos. Con ellas, la página que enseña una puerta sabe a cuáles merece
// la pena preguntar: las de red.json pueden no existir ya.
func (s *Seguidor) Contestan() []string {
	l := s.Puertas()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.DeleteFunc(l, func(u string) bool { return s.ahora().Sub(s.contesto[u]) > 10*s.cada })
}

// Fuentes: a quién se preguntan y se entregan los anuncios. Las puertas y los demás puestos.
func (s *Seguidor) Fuentes() []string {
	l := s.Puertas()
	for i := range tipos.NumPuestos {
		l = append(l, s.URL(i))
	}
	return unicas(l)
}

func unicas(l []string) []string {
	var r []string
	for _, u := range l {
		if u = strings.TrimRight(strings.TrimSpace(u), "/"); u != "" && !slices.Contains(r, u) {
			r = append(r, u)
		}
	}
	return r
}

// aTodas hace algo con cada fuente a la vez y dice cuántas han ido bien.
func (s *Seguidor) aTodas(ctx context.Context, f func(ctx context.Context, base string) error) int {
	var g sync.WaitGroup
	var mu sync.Mutex
	n := 0
	sitio := make(chan struct{}, 8)
	for _, u := range s.Fuentes() {
		g.Go(func() {
			select {
			case sitio <- struct{}{}:
				defer func() { <-sitio }()
			case <-ctx.Done():
				return
			}
			c, fin := context.WithTimeout(ctx, 8*time.Second)
			defer fin()
			if err := f(c, u); err != nil {
				s.reg.Debug("anuncios de los puestos", "con", u, "error", err)
				return
			}
			mu.Lock()
			n++
			mu.Unlock()
			s.mu.Lock()
			s.contesto[u] = s.ahora()
			s.mu.Unlock()
		})
	}
	g.Wait()
	s.mu.Lock()
	maps.DeleteFunc(s.contesto, func(_ string, t time.Time) bool { return s.ahora().Sub(t) > 10*s.cada })
	s.mu.Unlock()
	return n
}

// Copiar pide sus anuncios a las puertas y a los demás puestos. Cada uno se comprueba como si llegara de fuera.
func (s *Seguidor) Copiar(ctx context.Context) int {
	return s.aTodas(ctx, func(ctx context.Context, base string) error {
		var r Respuesta
		if _, err := enlace.Pedir(ctx, s.http, http.MethodGet, base+"/v1/sillas", nil, &r, enlace.MaxCuerpo); err != nil {
			return err
		}
		for k, v := range r.Sillas {
			if k >= tipos.NumPuestos {
				break
			}
			if v.Sobre == nil || s.tiene(*v.Sobre) {
				continue
			}
			var e *Error
			if _, err := s.Poner(ctx, *v.Sobre); errors.As(err, &e) && e.Codigo != "viejo" && e.Codigo != "titular" {
				return err // enseña anuncios que no valen
			}
		}
		return nil
	})
}

func (s *Seguidor) tiene(x tipos.Sobre) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, a := range s.sitios {
		if a != nil && a.s == x {
			return true
		}
	}
	return false
}

// Anunciado dice qué dirección ha anunciado el titular de una silla y cuándo (ms). Vacía si nunca lo ha hecho.
func (s *Seguidor) Anunciado(i int) (string, int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.sitios[i]; a != nil && a.quien == s.h.Titular(i).Quien {
		return a.url, a.ms
	}
	return "", 0
}

// Anunciar firma y reparte dónde está una silla. Devuelve la hora del anuncio (ms) y a cuántos ha llegado.
func (s *Seguidor) Anunciar(ctx context.Context, clave *ecdsa.PrivateKey, i int, dir string) (ms int64, llega int, err error) {
	dir = strings.TrimRight(dir, "/")
	p := s.Historia().Titular(i)
	if q := crypto.PubkeyToAddress(clave.PublicKey); p.Quien != q {
		return 0, 0, fmt.Errorf("esta clave no ocupa el puesto %d", i+1)
	}
	if _, err := s.direccion(dir); err != nil {
		return 0, 0, err
	}
	u, ms := s.Anunciado(i)
	if u != dir {
		ms = max(s.ahora().UnixMilli(), ms+1)
		if !p.Primero {
			ms = max(ms, p.Desde*1000)
		}
		x, err := sobre.Cerrar(clave, tipos.TSilla, tipos.Silla{V: 1, Red: s.red, Silla: i, URL: dir, Ms: ms})
		if err != nil {
			return 0, 0, err
		}
		if _, err := s.Poner(ctx, x); err != nil {
			return 0, 0, err
		}
	}
	return ms, s.Entregar(ctx, i), nil
}

// Entregar da a todas las puertas y puestos conocidos el anuncio de una silla. Repetirlo no hace daño.
func (s *Seguidor) Entregar(ctx context.Context, i int) int {
	s.mu.RLock()
	a := s.sitios[i]
	s.mu.RUnlock()
	if a == nil {
		return 0
	}
	return s.aTodas(ctx, func(ctx context.Context, base string) error {
		_, err := enlace.Pedir(ctx, s.http, http.MethodPost, base+"/v1/sillas", cuerpoSobre{a.s}, nil, enlace.MaxCuerpo)
		return err
	})
}

// --- Disco ---

type guardado struct {
	V        int                 `json:"v"`
	Red      string              `json:"red"`
	Al       int64               `json:"al"`
	Cambios  []libro.CambioSilla `json:"cambios"`
	Anuncios []tipos.Sobre       `json:"anuncios,omitempty"`
}

func (s *Seguidor) guardar() {
	if s.c.Ruta == "" {
		return
	}
	s.mu.Lock()
	g := guardado{V: 1, Red: s.red, Al: s.h.Al(), Cambios: s.h.Cambios()}
	for _, a := range s.sitios {
		if a != nil {
			g.Anuncios = append(g.Anuncios, a.s)
		}
	}
	s.guardada = s.ahora()
	s.mu.Unlock()
	if g.Al == 0 && len(g.Anuncios) == 0 {
		return // no se sabe nada que no esté en red.json
	}
	b, err := json.Marshal(g)
	if err == nil {
		err = escribir(s.c.Ruta, b)
	}
	if err != nil {
		s.reg.Warn("no puedo guardar la lista de los puestos", "error", err)
	}
}

func escribir(ruta string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(ruta), ".sillas-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(b)
	if err = errors.Join(err, t.Sync(), t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), ruta)
}

func (s *Seguidor) recuperar() error {
	if s.c.Ruta == "" {
		return nil
	}
	b, err := os.ReadFile(s.c.Ruta)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var g guardado
	if err := json.Unmarshal(b, &g); err != nil {
		return err
	}
	if g.Red != s.red {
		return nil // de otra red: no sirve
	}
	if g.Al > 0 {
		h, err := libro.NuevasSillas(g.Cambios, g.Al)
		if err != nil {
			return err
		}
		s.h = h
	}
	for _, x := range g.Anuncios { // se comprueban otra vez: el fichero puede estar tocado
		if i, a, err := s.revisar(x); err == nil {
			s.poner(i, a)
		}
	}
	return nil
}
