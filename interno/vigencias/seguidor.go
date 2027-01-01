package vigencias

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"
)

// Seguidor tiene al día las vigencias de unas reglas: las lee del Registro, trae sus ficheros y se las da ya comprobadas.
type Seguidor struct {
	red   perfil.Red
	reg   Registro
	traer Traer
	dir   string
	log   *slog.Logger
	cada  time.Duration

	lee sync.Mutex // una sola lectura a la vez

	mu       sync.Mutex
	lista    Lista
	hechas   []libro.Vigencia     // de la 1 en adelante, solo las que valen
	nacio    aspirantes.Aspirante // la IA con la que nació la red, si tiene nombre y ya se ha conseguido su fichero
	reglas   []*libro.Reglas
	avisar   []func()
	adelanta time.Duration // lo que va la hora de la red por delante de la de este ordenador
}

// NuevoSeguidor no lee la cadena todavía: empieza con lo último que dejó en dir o, si no hay nada, con la vigencia de red.json. Con
// reg = nil, o en una red sin contrato Registro, no hay otra. Con dir vacío no guarda nada.
func NuevoSeguidor(red perfil.Red, reg Registro, traer Traer, dir string, log *slog.Logger) *Seguidor {
	if red.Contratos.Registro == "" {
		reg = nil
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	dia := time.Duration(red.Perfil.Dia) * time.Second
	s := &Seguidor{red: red, reg: reg, traer: traer, dir: dir, log: log, cada: min(max(dia/6, time.Second), 30*time.Minute), lista: Lista{red: red, valen: []Vigencia{deRed(red)}}}
	if dir == "" || reg == nil {
		return s
	}
	s.traer = func(ctx context.Context, sha, donde string) ([]byte, error) {
		ruta := filepath.Join(dir, sha)
		if b, err := os.ReadFile(ruta); err == nil && sobre.ID(b) == sha {
			return b, nil
		}
		b, err := Pedir(ctx, traer, sha, donde)
		if err == nil {
			err = guardar(ruta, b)
		}
		return b, err
	}
	var g guardado
	if b, err := os.ReadFile(filepath.Join(dir, "aprobadas.json")); err == nil && json.Unmarshal(b, &g) == nil {
		// Sin salir a la red: lo que no esté en el disco se verá al leer la cadena.
		c, fin := context.WithCancel(context.Background())
		fin()
		if err := s.poner(c, g); err != nil {
			log.Warn("no puedo usar lo que sabía de los modelos de la red", "error", err)
		}
	}
	return s
}

// guardado es lo que había en el Registro la última vez que se leyó: leerlo de aquí da la misma lista.
type guardado struct {
	Leida     int64               `json:"leida"`
	Aprobadas []cadena.Aprobacion `json:"aprobadas"`
}

func (g guardado) Ahora(context.Context) (int64, error) { return g.Leida, nil }
func (g guardado) Aprobado(_ context.Context, que [32]byte) (cadena.Aprobacion, error) {
	for i, a := range g.Aprobadas {
		if Clave(i+1) == que {
			return a, nil
		}
	}
	return cadena.Aprobacion{}, nil
}

func guardar(ruta string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(ruta+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(ruta+".tmp", ruta)
}

// Lista es lo último que se ha leído.
func (s *Seguidor) Lista() Lista { s.mu.Lock(); defer s.mu.Unlock(); return s.lista }

// PonerHora apunta lo que le falta al reloj de este ordenador para llevar la hora de la red, que un nodo sabe por las puertas. Sin
// esto, con el reloj mal, uno creería que ya ha empezado una vigencia y el otro que no.
func (s *Seguidor) PonerHora(falta time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.adelanta = falta
}

// Hora da lo último que apuntó PonerHora.
func (s *Seguidor) Hora() time.Duration { s.mu.Lock(); defer s.mu.Unlock(); return s.adelanta }

// Turno de este momento.
func (s *Seguidor) Turno() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sorteo.TurnoDe(azar.Ronda(time.Now().Add(s.adelanta).Unix()), s.red.Perfil.RondasTurno)
}

// DeAhora es la vigencia de este momento.
func (s *Seguidor) DeAhora() Vigencia { v, _ := s.Lista().LaDe(s.Turno()); return v }

// deSemana es la que valía en el primer turno de una semana, sin sus trabajos si es la de red.json.
func (s *Seguidor) deSemana(e uint32) (v libro.Vigencia) {
	s.mu.Lock()
	defer s.mu.Unlock()
	turno := s.lista.TurnoDesde(s.red.Contratos.Genesis + int64(e)*s.red.Perfil.Epoca())
	for _, x := range s.hechas {
		if x.Desde <= turno {
			v = x
		}
	}
	return v
}

// Ensenar y Aspirante son como los de libro.Reglas, para quien no tiene unas: con qué ajustes se enseña una semana, y a qué IA.
func (s *Seguidor) Ensenar(e uint32) (perfil.Ensenar, error) {
	_, x, err := s.deSemana(e).Ensena(s.red)
	return x, err
}
func (s *Seguidor) Aspirante(e uint32) (string, error) {
	ia, _, err := s.deSemana(e).Ensena(s.red)
	return ia, err
}

// Seguir da a unas reglas las vigencias que se saben y las que se vayan sabiendo.
func (s *Seguidor) Seguir(r *libro.Reglas) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reglas = append(s.reglas, r)
	r.PonerVigencias(s.hechas)
	if s.nacio.Receta != "" {
		r.PonerIA(s.nacio)
	}
}

// ponerIA consigue el fichero de la IA con la que nació la red. La trae casi siempre el programa; si no, lo dan las puertas. Si ahora no se puede, se vuelve a intentar.
func (s *Seguidor) ponerIA(ctx context.Context) {
	s.mu.Lock()
	falta := s.red.Aspirante != "" && s.nacio.Receta == ""
	s.mu.Unlock()
	if !falta {
		return
	}
	a, err := LaAspirante(ctx, s.traer, s.red.Aspirante)
	if err != nil {
		s.log.Warn("sin el fichero de la IA con la que nació la red no se sabe qué carreras son de ella; lo vuelvo a intentar", "error", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nacio = a
	for _, r := range s.reglas {
		r.PonerIA(a)
	}
}

// AlCambiar llama a f cada vez que se sepa de una vigencia nueva.
func (s *Seguidor) AlCambiar(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.avisar = append(s.avisar, f)
}

// NoSe dice por qué este programa no sabe hacer el trabajo de un turno; vacío si sabe.
func (s *Seguidor) NoSe(turno uint64) (porque string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range s.hechas {
		if v.Desde <= turno {
			porque = v.NoSe
		}
	}
	return porque
}

// Segura dice si ya se sabe seguro con qué se trabaja en un turno.
func (s *Seguidor) Segura(turno uint64) bool {
	if s == nil || s.reg == nil {
		return true
	}
	_, segura := s.Lista().LaDe(turno)
	return segura
}

// AlMenos no vuelve hasta saber seguro con qué se trabaja en un turno, o falla si no se puede.
func (s *Seguidor) AlMenos(ctx context.Context, turno uint64) error {
	if s.Segura(turno) {
		return nil
	}
	if err := s.Refrescar(ctx); err != nil {
		return fmt.Errorf("no sé con qué modelo tocaba trabajar: %w", err)
	}
	if !s.Segura(turno) {
		return fmt.Errorf("todavía se puede aprobar otro modelo para el turno %d", turno)
	}
	return nil
}

// Refrescar lee el Registro y prepara lo que haya de nuevo. Si algo falla sigue valiendo lo de antes.
func (s *Seguidor) Refrescar(ctx context.Context) error {
	s.ponerIA(ctx)
	if s.reg == nil {
		return nil
	}
	return s.poner(ctx, s.reg)
}

func (s *Seguidor) poner(ctx context.Context, reg Registro) error {
	s.lee.Lock()
	defer s.lee.Unlock()
	antes := s.Lista()
	l, err := cargar(ctx, s.red, reg, s.traer, &antes)
	if err != nil {
		return err
	}
	s.mu.Lock()
	hechas := s.hechas
	s.mu.Unlock()
	nuevas := l.valen[1+len(hechas):]
	for _, v := range nuevas {
		x, err := preparar(ctx, v, s.traer)
		if err != nil {
			return fmt.Errorf("vigencia %d: %w", v.N, err)
		}
		hechas = append(hechas[:len(hechas):len(hechas)], x)
		if x.NoSe != "" {
			s.log.Error("hay aprobado un trabajo que este programa no conoce: hay que actualizarlo antes de que empiece", "vigencia", v.N, "turno", v.Desde, "motivo", x.NoSe)
			continue
		}
		s.log.Info("cambia el trabajo de la red", "vigencia", v.N, "desde", time.Unix(l.Inicio(v.Desde), 0).UTC().Format("02-01-2006 15:04 UTC"), "modelo", x.Trabajos[0].Manifiesto.Modelo.Nombre)
	}
	if len(l.aprobadas) > len(antes.aprobadas) && s.dir != "" {
		b, err := json.Marshal(guardado{l.leida, l.aprobadas})
		if err == nil {
			err = guardar(filepath.Join(s.dir, "aprobadas.json"), b)
		}
		if err != nil {
			s.log.Warn("no puedo guardar con qué modelos trabaja la red", "error", err)
		}
	}
	s.mu.Lock()
	s.lista, s.hechas = l, hechas
	if len(nuevas) > 0 {
		for _, r := range s.reglas {
			r.PonerVigencias(hechas)
		}
	}
	avisar := s.avisar
	s.mu.Unlock()
	if len(nuevas) > 0 {
		for _, f := range avisar {
			f()
		}
	}
	return nil
}

// Correr la tiene al día hasta que se cancele ctx. Una vigencia se aprueba al menos 1 DIA antes de empezar: da tiempo de sobra.
func (s *Seguidor) Correr(ctx context.Context) error {
	if s.reg == nil {
		<-ctx.Done()
		return nil
	}
	fallo := ""
	for ctx.Err() == nil {
		c, fin := context.WithTimeout(ctx, 3*time.Minute)
		err := s.Refrescar(c)
		fin()
		if err != nil && ctx.Err() == nil && err.Error() != fallo {
			fallo = err.Error()
			s.log.Warn("no puedo mirar si ha cambiado el modelo; sigo con el que sé", "error", err)
		} else if err == nil {
			fallo = ""
		}
		select {
		case <-ctx.Done():
		case <-time.After(s.cada):
		}
	}
	return nil
}

// preparar trae los ficheros de una vigencia y deja listas sus reglas. Que falte uno es un error y se vuelve a intentar. Que no se
// entienda no lo es: a todos los programas de esta versión les pasa lo mismo, y no la juzgan.
func preparar(ctx context.Context, v Vigencia, traer Traer) (libro.Vigencia, error) {
	r := libro.Vigencia{Desde: v.Desde}
	conocidos := v
	conocidos.Trabajos = nil
	for _, t := range v.Trabajos {
		if t.Tipo == Intentos {
			conocidos.Trabajos = append(conocidos.Trabajos, t)
		} else {
			r.NoSe = "«" + t.Tipo + "»"
		}
	}
	f, err := conocidos.Ficheros(ctx, traer)
	if errors.Is(err, errCampana) { // no va a entenderse más tarde: si esperara a eso, la red no volvería a pagar nunca
		r.NoSe = err.Error()
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if r.Aspirante = v.Aspirante(); r.Aspirante != "" && r.NoSe == "" {
		if r.Suyo, err = aspirantes.Leer(f[r.Aspirante]); err != nil { // lo mismo: de esas semanas no se hacen cuentas
			r.NoSe = err.Error()
		}
	}
	for _, t := range conocidos.Trabajos {
		var c tipos.Campana
		if err := json.Unmarshal(f[t.Campana], &c); err != nil {
			return r, err
		}
		x, err := libro.CargarTrabajo(t.Campana, t.Manifiesto, t.FactorMil, f[t.Campana], f[t.Manifiesto], f[strings.ToLower(c.Banco)])
		if err != nil {
			r.NoSe = err.Error()
			continue
		}
		r.Trabajos = append(r.Trabajos, x)
	}
	return r, nil
}
