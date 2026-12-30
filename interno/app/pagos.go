package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"colmena/interno/tipos"
)

// Gastar monedas. Con «Usar mis monedas…» encendido, las preguntas de esta persona a la red pasan antes en
// la cola. La página nunca ve la clave: pide aquí cada firma, y aquí solo se firma lo justo. Con el
// ajuste apagado no se firma nada nuevo; hay un máximo de preguntas pagadas al día; y un vale solo se
// firma para una pregunta que este mismo programa aceptó pagar, una vez y por lo que puede ocupar.

const maxPagadasDia = 20

// Pagos es lo que sabe hacer la cartera con la red (interno/cliente y interno/cartera).
type Pagos interface {
	// Paga firma que una pregunta se paga y dice en qué turno se ha hecho.
	Paga(ctx context.Context, id, nodo string) (cuenta, firma string, turno uint64, err error)
	// Vale firma el de una respuesta, lo devuelve y lo lleva a los puestos por su cuenta.
	Vale(id, nodo string, turno uint64, fichas int) (json.RawMessage, error)
	// Recargar pasa monedas enteras al uso de la IA, sin que la persona pague comisión.
	Recargar(ctx context.Context, monedas int) (tx string, err error)
	// AMedias dice si queda una recarga firmada que no se sabe cómo ha acabado y la red todavía podría hacer.
	AMedias() bool
}

// ErrRecarga es un «no» con su razón, lista para enseñar.
type ErrRecarga struct{ Codigo, Detalle string }

func (e *ErrRecarga) Error() string { return e.Detalle }

// pagadasDia cuenta cuántas preguntas se han aceptado pagar hoy (hora universal). Se guarda en el disco.
type pagadasDia struct {
	Dia string `json:"dia"`
	N   int    `json:"n"`
}

// firmada es una pregunta que este programa aceptó pagar.
type firmada struct {
	nodo   string
	turno  uint64
	cuando time.Time
	fichas int
	vale   json.RawMessage
}

var (
	reIDPregunta = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reDireccion  = regexp.MustCompile(`^0x[0-9a-f]{40}$`)
	reMonedas    = regexp.MustCompile(`^[1-9][0-9]{0,3}$`)
)

func (a *App) puedePagar() bool {
	return a.cfg.Red != nil && a.cfg.Pagos != nil && a.miCartera() != nil && (a.cfg.Guia != nil || len(a.cfg.Red.Contestadores) > 0)
}

func (s *servidor) hayPagos(w http.ResponseWriter) bool {
	if s.a.puedePagar() {
		return true
	}
	fallo(w, http.StatusNotImplemented, "no_disponible", "Este programa no puede gastar monedas en esta red.")
	return false
}

func (s *servidor) encendido(w http.ResponseWriter) bool {
	s.a.mu.Lock()
	si := s.a.g.Ajustes.UsarMonedas
	s.a.mu.Unlock()
	if !si {
		fallo(w, http.StatusConflict, "apagado", "Has elegido no usar tus monedas. Enciéndelo antes si quieres gastarlas.")
	}
	return si
}

// contesta dice si un equipo es de los que contestan preguntas en esta red: está en red.json o se ha anunciado con su firma.
func (a *App) contesta(ctx context.Context, nodo string) bool {
	for _, c := range a.cfg.Red.Contestadores {
		if strings.EqualFold(c.Nodo, nodo) {
			return true
		}
	}
	g := a.cfg.Guia
	if g == nil {
		return false
	}
	if !g.Contesta(nodo) { // puede que se haya anunciado hace un momento
		c, fin := context.WithTimeout(ctx, 8*time.Second)
		defer fin()
		_ = g.AlDia(c)
	}
	return g.Contesta(nodo)
}

// responsables dice quién contesta a personas en la red y a quién ha elegido esta.
func (s *servidor) responsables(w http.ResponseWriter, r *http.Request) {
	g := s.a.cfg.Guia
	if g == nil {
		fallo(w, http.StatusNotFound, "sin_red", "Este programa todavía no trae ninguna red.")
		return
	}
	c, fin := context.WithTimeout(r.Context(), 12*time.Second)
	defer fin()
	_ = g.AlDia(c) // si no contesta ninguna puerta, vale lo último que se supo
	responder(w, 200, g.Vista())
}

// elegir guarda a quién acepta la persona que lea sus preguntas. Es siempre un clic suyo.
func (s *servidor) elegir(w http.ResponseWriter, r *http.Request) {
	g := s.a.cfg.Guia
	if g == nil {
		fallo(w, http.StatusNotFound, "sin_red", "Este programa todavía no trae ninguna red.")
		return
	}
	var c struct {
		ID string `json:"id"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	if c.ID != "" {
		if _, hay := g.Buscar(c.ID); !hay {
			fallo(w, http.StatusConflict, "no_esta", "Ese responsable ya no contesta en esta red.")
			return
		}
	}
	if _, err := g.Elegir(c.ID); err != nil {
		hecho(w, err)
		return
	}
	responder(w, 200, g.Vista())
}

// recargar pasa monedas al uso de la IA. Siempre es un clic de la persona.
func (s *servidor) recargar(w http.ResponseWriter, r *http.Request) {
	if !s.hayPagos(w) || !s.encendido(w) {
		return
	}
	var c struct {
		Monedas string `json:"monedas"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	n := 0
	if reMonedas.MatchString(c.Monedas) {
		for _, x := range c.Monedas {
			n = 10*n + int(x-'0')
		}
	}
	if n < 1 || n > 1000 {
		fallo(w, http.StatusBadRequest, "cantidad", "Se puede recargar entre 1 y 1.000 monedas enteras.")
		return
	}
	s.a.gasto.RLock()
	defer s.a.gasto.RUnlock()
	// Una recarga ya firmada se termina aunque se cierre la página.
	ctx, fin := context.WithTimeout(context.WithoutCancel(r.Context()), 4*time.Minute)
	defer fin()
	tx, err := s.a.cfg.Pagos.Recargar(ctx, n)
	s.a.recontar()
	var no *ErrRecarga
	switch {
	case errors.As(err, &no):
		fallo(w, http.StatusConflict, no.Codigo, mayuscula(no.Detalle))
	case err != nil:
		s.a.cfg.Registro.Printf("no se ha podido recargar: %v", err)
		fallo(w, http.StatusBadGateway, "red", "Ahora no se ha podido recargar. Mira tu crédito antes de repetirlo.")
	default:
		responder(w, 200, map[string]string{"tx": tx})
	}
}

// paga firma que una pregunta concreta se paga.
func (s *servidor) paga(w http.ResponseWriter, r *http.Request) {
	if !s.hayPagos(w) || !s.encendido(w) {
		return
	}
	var c struct {
		ID   string `json:"id"`
		Nodo string `json:"nodo"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	a := s.a
	if c.Nodo = strings.ToLower(c.Nodo); !reIDPregunta.MatchString(c.ID) || !reDireccion.MatchString(c.Nodo) || !a.contesta(r.Context(), c.Nodo) {
		fallo(w, http.StatusBadRequest, "pregunta", "Esa pregunta no es para ningún ordenador de esta red.")
		return
	}
	a.gasto.RLock()
	defer a.gasto.RUnlock()
	ahora := a.cfg.Ahora()
	hoy := ahora.UTC().Format(time.DateOnly)
	a.mu.Lock()
	for id, f := range a.firmadas { // un vale ya no entra pasadas unas horas
		if ahora.Sub(f.cuando) > 24*time.Hour {
			delete(a.firmadas, id)
		}
	}
	if f := a.firmadas[c.ID]; f != nil {
		a.mu.Unlock()
		fallo(w, http.StatusConflict, "repetida", "Ya se había firmado el pago de esa pregunta.")
		return
	}
	if a.g.Pagadas.Dia != hoy {
		a.g.Pagadas = pagadasDia{Dia: hoy}
	}
	if a.g.Pagadas.N >= maxPagadasDia {
		a.mu.Unlock()
		fallo(w, http.StatusTooManyRequests, "limite_diario", "Hoy ya has usado tus monedas en 20 preguntas. Esta va sin pagar.")
		return
	}
	a.g.Pagadas.N++
	err := a.g.escribir(a.cfg.Dir) // antes de firmar: apagar y encender no da más
	f := &firmada{nodo: c.Nodo, cuando: ahora}
	if err == nil {
		if a.firmadas == nil {
			a.firmadas = map[string]*firmada{}
		}
		a.firmadas[c.ID] = f
	}
	a.mu.Unlock()
	if err != nil {
		hecho(w, err)
		return
	}
	cuenta, firma, turno, err := a.cfg.Pagos.Paga(r.Context(), c.ID, c.Nodo)
	a.mu.Lock()
	if f.turno = turno; err != nil {
		delete(a.firmadas, c.ID)
	}
	a.mu.Unlock()
	if err != nil {
		fallo(w, http.StatusInternalServerError, "firma", "No se ha podido firmar el pago de esa pregunta.")
		return
	}
	responder(w, 200, map[string]string{"cuenta": cuenta, "firma": firma})
}

// vale firma lo que costó una respuesta. Vale también si el ajuste se apagó mientras se escribía: la
// pregunta ya pasó antes que otras y se debe.
func (s *servidor) vale(w http.ResponseWriter, r *http.Request) {
	if !s.hayPagos(w) {
		return
	}
	var c struct {
		ID     string `json:"id"`
		Nodo   string `json:"nodo"`
		Fichas int    `json:"fichas"`
	}
	if !leerCuerpo(w, r, &c) {
		return
	}
	if c.Fichas < 1 || c.Fichas > tipos.MaxFichas {
		fallo(w, http.StatusBadRequest, "fichas", "Una respuesta tiene entre 1 y 1.024 fichas.")
		return
	}
	a := s.a
	a.gasto.RLock()
	defer a.gasto.RUnlock()
	a.mu.Lock()
	f := a.firmadas[c.ID]
	switch {
	case f == nil || f.turno == 0 || f.nodo != strings.ToLower(c.Nodo):
		a.mu.Unlock()
		fallo(w, http.StatusConflict, "no_pagada", "Este programa no aceptó pagar esa pregunta.")
		return
	case f.vale != nil && f.fichas != c.Fichas:
		a.mu.Unlock()
		fallo(w, http.StatusConflict, "repetido", "El vale de esa pregunta ya está firmado con otra cantidad.")
		return
	}
	v := f.vale
	if v == nil {
		var err error
		if v, err = a.cfg.Pagos.Vale(c.ID, f.nodo, f.turno, c.Fichas); err != nil {
			a.mu.Unlock()
			fallo(w, http.StatusInternalServerError, "firma", "No se ha podido firmar el vale de esa respuesta.")
			return
		}
		f.vale, f.fichas = v, c.Fichas
	}
	a.mu.Unlock()
	a.recontar()
	responder(w, 200, map[string]json.RawMessage{"sobre": v})
}

// recontar pide leer ya las monedas y el crédito, sin esperar al minuto.
func (a *App) recontar() {
	select {
	case a.cuentaYa <- struct{}{}:
	default:
	}
}
