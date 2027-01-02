package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"colmena/interno/app"
	"colmena/interno/asiento"
	"colmena/interno/carreras"
	"colmena/interno/ensenar"
	"colmena/interno/libro"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// abrirCarreras prepara quien guarda los registros de las carreras en las que se enseña al modelo: uno para este servidor, con puestos o sin ellos (registros.go). nil si en esta red no se paga por
// enseñar.
func (s *servidor) abrirCarreras(r *libro.Reglas) (*carreras.Guarda, error) {
	if r.Red.Perfil.Ensenar.Parte == 0 {
		return nil, nil
	}
	local := r.Red.Perfil.Nombre == "local"
	dia := time.Duration(r.Red.Perfil.Dia) * time.Second
	ensenaban := func(e uint32) *libro.Ensenaban {
		if p := s.gestor.uno(); p != nil {
			return p.Ensenaban(e)
		}
		if s.gestor.faltanPorAbrir() { // lo sabrá en cuanto se abra
			return asiento.NoSeSabe
		}
		return &libro.Ensenaban{} // sin puestos no se comprueban las cuentas pagadas: aquí no es conocido nadie
	}
	return carreras.Nueva(carreras.Config{Dir: s.carpetaCarreras(), Local: local, SinMesa: s.sinMesa.Load, Interesa: asiento.Interesa(r, asiento.Conocidas(r, s.puerta.Aspirantes())), Reservada: asiento.Reservada(r),
		Aspirante: asiento.PesoDe(r, ensenaban), Dia: dia, Cobra: asiento.Cobra(r), HTTP: enlace.NuevoHTTP(local),
		Mesas: s.mesas, Puestos: func() (l []string) {
			for i := range tipos.NumPuestos {
				if !s.gestor.lleva(i) { // los de este servidor ya la comparten
					l = append(l, s.sil.URL(i))
				}
			}
			return l
		}, Puertas: func() []string {
			var l []string
			for i := range tipos.NumPuestos {
				l = append(l, s.sil.URL(i))
			}
			return s.puertasConRegistros(l)
		}, Llevarse: s.paraCuaderno, Cada: s.cadaRegistros(), Prestado: s.o.prestaDisco(), Memoria: app.MemoriaTotal(), Comprobar: carreras.ConPython(s.entornoPython), Mejor: carreras.MejorConPython(s.entornoPython), Cumple: carreras.CumpleConPython(s.entornoPython), Registro: s.reg,
		Pagado: func(ctx context.Context, id string) string {
			if p := s.gestor.uno(); p != nil {
				return p.UltimoPagado(ctx, id)
			}
			return ""
		}, Examinado: func(ctx context.Context, id string) string {
			if p := s.gestor.uno(); p != nil {
				return p.Examinado(ctx, id)
			}
			return ""
		}})
}

// carpetaCarreras es donde se guardan sus registros, cada una en la suya.
func (s *servidor) carpetaCarreras() string { return filepath.Join(s.carpetaRed(), "carreras") }

// mesas son los sitios en los que se busca una carrera: las que dice la red, las que diga quien lleva este servidor y las que se han apuntado solas en
// su puerta. Nadie tiene que admitir a nadie.
func (s *servidor) mesas(context.Context) []string {
	l := slices.Concat(s.o.red.Mesas, s.o.mesas)
	if s.puerta != nil {
		l = append(l, s.puerta.Mesas()...)
	}
	return l
}

func (s *servidor) entornoPython(ctx context.Context) (carreras.Entorno, error) {
	e, err := entornoPython(ctx, s.o.red, s.carpetaRed(), s.traer)
	e.Azares = s.azares // uno para todos los puestos de este servidor
	return e, err
}

// ficheroAzares guarda las rondas de azar público que ya se han pedido para comprobar carreras.
const ficheroAzares = "azar-de-carreras.json"

// pythonLigero: el programa trae el código y baja, una vez, un Python con lo justo para lo que no pide tarjeta.
func pythonLigero(ctx context.Context, datos string) (python, codigo string, err error) {
	if p, m := os.Getenv("RED_PYTHON"), os.Getenv("RED_MEJORA"); p != "" && m != "" {
		return p, m, nil
	}
	return ensenar.Ligero(ctx, datos)
}

// entornoPython da con qué se comprueban los registros de una carrera y la nota de una semana. En carpeta se queda lo que haya que bajar.
func entornoPython(ctx context.Context, red perfil.Red, carpeta string, traer vigencias.Traer) (e carreras.Entorno, err error) {
	if e.Python, e.Codigo, err = pythonLigero(ctx, carpeta); err != nil {
		return e, fmt.Errorf("no consigo lo que hace falta para comprobar las carreras: %w", err)
	}
	if red.Perfil.Nombre == "local" { // solo en las pruebas de una máquina: el modelo diminuto tiene su corrector y su vocabulario
		e.Corrector, e.Vocabulario = os.Getenv("RED_CORRECTOR"), os.Getenv("RED_VOCABULARIO")
		e.Rutas = filepath.SplitList(os.Getenv("RED_PYTHONPATH"))
	}
	fuente, err := enlace.AbrirAzar(red)
	if err != nil {
		return e, err
	}
	e.Azares = &carreras.Azares{Fuente: fuente, Fichero: filepath.Join(carpeta, ficheroAzares)}
	if sha := red.Perfil.Ensenar.Vocabulario; sha != "" {
		e.Vocabulario, err = vocabulario(ctx, sha, carpeta, traer)
	}
	propio := e.Vocabulario
	e.VocabularioDe = func(ctx context.Context, ia string) (string, error) {
		if ia == red.Aspirante {
			return propio, nil
		}
		a, err := vigencias.LaAspirante(ctx, traer, ia)
		if err != nil {
			return "", err
		}
		if b, err := os.ReadFile(propio); err == nil && sobre.ID(b) == a.Vocabulario {
			return propio, nil
		}
		return vocabulario(ctx, a.Vocabulario, carpeta, traer)
	}
	e.Reloj = ensenar.Semana{Genesis: red.Contratos.Genesis, Dura: red.Perfil.Epoca()}.Reloj()
	// Los ejercicios los fabrica otra vez cada puesto. En las pruebas de una máquina, las carreras de la IA sin nombre llevan los que ponga la prueba.
	e.EjerciciosDe = func(ctx context.Context, ia string) (string, bool, error) {
		if ia == "" {
			return "", red.Perfil.Nombre != "local", nil
		}
		ruta := filepath.Join(carpeta, "aspirante-"+ia[:12]+".json")
		if b, err := os.ReadFile(ruta); err == nil && sobre.ID(b) == ia {
			return ruta, true, nil
		}
		a, err := vigencias.LaAspirante(ctx, traer, ia)
		if err != nil {
			return "", false, err
		}
		return ruta, true, os.WriteFile(ruta, a.Fichero(), 0o644)
	}
	return e, err
}

// vocabulario es el fichero con el que se vuelven a leer las respuestas. El de siempre va en el programa; otro se baja una vez, de cualquier puerta, y tiene que ser justo ese.
func vocabulario(ctx context.Context, sha, carpeta string, traer vigencias.Traer) (string, error) {
	ruta := filepath.Join(carpeta, "vocabulario-"+sha[:12]+".json")
	if b, err := os.ReadFile(ruta); err == nil && sobre.ID(b) == sha {
		return ruta, nil
	}
	b, err := vocabularioPropio(sha)
	if err != nil {
		b, err = traer(ctx, sha, "")
	}
	if err == nil && sobre.ID(b) != sha {
		err = errors.New("no es ese fichero")
	}
	if err != nil {
		return "", fmt.Errorf("no consigo el vocabulario del modelo: %w", err)
	}
	return ruta, os.WriteFile(ruta, b, 0o644)
}

// repetirNota es lo que mira un puesto de este servidor antes de firmar la nota de una semana.
func (s *servidor) repetirNota(ctx context.Context, n notas.Nota) error {
	var sabe, examen []byte // lo que se examina, y con qué
	traer := func(ctx context.Context, sha, donde string) (b []byte, err error) {
		if s.aprendido != nil { // puede que su puerta ya lo tenga
			b, err = s.aprendido.Leer(sha)
		}
		if b == nil {
			b, err = s.bajadas.DeCualquiera(ctx, sha, donde)
		}
		if err == nil && sha == n.Despues {
			sabe = b
		} else if err == nil && sha == n.Examen {
			examen = b
		}
		return b, err
	}
	usaba := func(ctx context.Context, semana uint32) ([]string, error) {
		return mejoras.Usaba(ctx, s.o.red, s.vig.Lista(), s.traer, semana)
	}
	err := s.notas.Repetir(ctx, carreras.Repetidor{Preparar: s.entornoPython, Azar: s.azar, Traer: traer, Ensayo: s.o.red.Perfil.Nombre == "local", Corregir: s.corregir, Usaba: usaba, Paso: func(ctx context.Context, id, apunte string) (carreras.Visto, error) {
		if g := s.gestor.registros(); g != nil {
			if v, ok := g.PasoDe(id, apunte); ok {
				return v, nil
			}
		}
		var l []string
		for i := range tipos.NumPuestos {
			l = append(l, s.sil.URL(i))
		}
		return pasoEn(ctx, enlace.NuevoHTTP(s.o.red.Perfil.Nombre == "local"), l, id, apunte)
	}}, n)
	if err == nil && s.gestor != nil { // si después desaparece el sitio donde se publicó, la red la sigue necesitando: para cerrar esa semana y para usar lo aprendido
		e := s.gestor.guardarFichero(sobre.ID(n.Fichero()), n.Fichero())
		if sabe != nil && s.aprendido != nil {
			e = errors.Join(e, s.aprendido.Conservar(sabe), s.aprendido.ConservarNota(n.Fichero(), examen))
		}
		if e != nil {
			s.reg.Warn("no puedo guardar una nota y lo que examina", "error", e)
		}
	}
	return err
}

// repetirNota es lo mismo para una persona que la redacta o que la firma con su cartera.
func (d *decisor) repetirNota(ctx context.Context, n notas.Nota) error {
	az, err := enlace.AbrirAzar(d.red)
	if err != nil {
		return err
	}
	return carreras.Repetidor{Azar: az, Traer: d.traer(), Ensayo: d.red.Perfil.Nombre == "local",
		Usaba: func(ctx context.Context, semana uint32) ([]string, error) {
			l, err := vigencias.Cargar(ctx, d.red, d.c, d.traer())
			if err != nil {
				return nil, err
			}
			return mejoras.Usaba(ctx, d.red, l, d.traer(), semana)
		},
		Preparar: func(ctx context.Context) (carreras.Entorno, error) {
			return entornoPython(ctx, d.red, d.datos, d.traer())
		},
		Paso: func(ctx context.Context, id, apunte string) (carreras.Visto, error) {
			if err := d.sil.Refrescar(ctx); err != nil {
				return carreras.Visto{}, err
			}
			d.sil.Copiar(ctx)
			var l []string
			for i := range tipos.NumPuestos {
				l = append(l, d.sil.URL(i))
			}
			return pasoEn(ctx, d.h, l, id, apunte)
		}}.Repetir(ctx, n)
}

// pasoEn pregunta a los puestos por un paso de una carrera.
func pasoEn(ctx context.Context, h *http.Client, puestos []string, id, apunte string) (v carreras.Visto, err error) {
	err = errors.New("no conozco la dirección de ningún puesto")
	for _, u := range puestos {
		if u == "" {
			continue
		}
		if v, err = carreras.PasoEn(ctx, h, u, id, apunte); err == nil {
			return v, nil
		}
	}
	return v, err
}
