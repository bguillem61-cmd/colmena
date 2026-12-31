package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/cuadernos"
	"colmena/interno/descarga"
	"colmena/interno/premios"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
)

// El cuaderno de la red: las soluciones buenas de cada carrera, para que las estudie cualquier IA (interno/cuadernos). Cada servidor hace el de las que comprueba, con los mismos registros con los que paga y por
// detrás de todo lo demás: si no se puede hacer, los pagos siguen igual.

func init() {
	ordenes["cuaderno"] = orden{"baja las soluciones que han dado por buenas las IA de la red, y las corrige otra vez", correrCuaderno}
}

func (s *servidor) carpetaCuadernos() string { return filepath.Join(s.carpetaRed(), "cuadernos") }

// porHacer son las carpetas con los registros de las carreras de las que falta hacer el cuaderno. Están enlazados: borrarlos de su sitio no los quita de aquí, y mientras no ocupan nada más.
func (s *servidor) porHacer() string { return filepath.Join(s.carpetaRed(), "cuadernos-por-hacer") }

// paraCuaderno se queda con los registros de una semana recién comprobada.
func (s *servidor) paraCuaderno(carpeta string, conf premios.Conf, desde int64) {
	r := s.gestor.libroDeReglas()
	if r == nil {
		return
	}
	e, si := r.EpocaEn(desde / 1000)
	if !si {
		return
	}
	// Con la hora: si la semana se comprueba otra vez porque la carrera ha cambiado, el cuaderno se hace otra vez y se queda el último, sin tocar el que se esté haciendo.
	d := filepath.Join(s.porHacer(), fmt.Sprintf("%06d-%s-%d", e, conf.ID, time.Now().UnixMilli()))
	l, _ := filepath.Glob(filepath.Join(s.porHacer(), "*-*"))
	for len(l) >= maxPorHacer { // no da abasto: se dejan los más viejos, que mientras estén aquí ocupan disco aunque ya se hayan pagado
		_ = os.RemoveAll(l[0])
		l = l[1:]
	}
	if err := os.MkdirAll(s.porHacer(), 0o755); err == nil {
		_ = os.Rename(carpeta, d)
	}
}

const (
	maxPorHacer        = 4
	intentosDeCuaderno = 3 // antes de dejar uno
)

func (s *servidor) hacerCuadernos(ctx context.Context) {
	fallos := map[string]int{}
	for dormir(ctx, max(min(time.Duration(s.o.red.Perfil.Dia)*time.Second/96, time.Minute), time.Second)) {
		l, _ := filepath.Glob(filepath.Join(s.porHacer(), "*-*"))
		for _, d := range l {
			c, err := s.hacerCuaderno(ctx, d)
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, carreras.ErrDespues) {
				break
			}
			if err != nil {
				if fallos[d]++; fallos[d] < intentosDeCuaderno {
					continue
				}
				s.reg.Warn("no he podido hacer el cuaderno de una carrera. No cambia los pagos", "carpeta", filepath.Base(d), "error", err)
			} else if c.Soluciones > 0 { // si nadie acertó nada, no hay cuaderno
				s.reg.Info("cuaderno de una carrera hecho", "semana", c.Semana, "carrera", c.Carrera, "soluciones", c.Soluciones, "ejercicios", c.Ejercicios, "sha256", c.Sha256)
			}
			delete(fallos, d)
			_ = os.RemoveAll(d)
		}
	}
}

func (s *servidor) hacerCuaderno(ctx context.Context, d string) (c cuadernos.Cuaderno, err error) {
	b, err := os.ReadFile(filepath.Join(d, premios.FAjustes))
	if err != nil {
		return c, err
	}
	conf, err := premios.LeerConf(b)
	if err != nil {
		return c, err
	}
	if _, err := fmt.Sscanf(filepath.Base(d), "%d-", &c.Semana); err != nil {
		return c, err
	}
	var m tipos.Manifiesto
	if b, err = os.ReadFile(filepath.Join(d, premios.FManifiesto)); err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		return c, err
	}
	e, err := s.entornoPython(ctx)
	if err != nil {
		return c, err
	}
	salida := filepath.Join(d, "cuaderno.jsonl")
	h, err := e.Cuaderno(ctx, d, conf.Aspirante, salida, cuadernos.MaxFichero)
	if err != nil {
		return c, err
	}
	c = cuadernos.Cuaderno{Semana: c.Semana, Carrera: conf.ID, Aspirante: conf.Aspirante, Modelo: m.Modelo.Nombre, Sha256: h.Sha256, Soluciones: h.Soluciones, Ejercicios: h.Ejercicios}
	if h.Soluciones == 0 {
		return c, nil // no se acertó nada: no hay nada que guardar
	}
	if b, err = os.ReadFile(salida); err != nil {
		return c, err
	}
	return c, s.puerta.Cuadernos().Poner(c, b, true)
}

func correrCuaderno(ctx context.Context, args []string) error {
	op := opciones("cuaderno")
	rutaRed, datos := op.String("red", "", "fichero red.json distinto del que trae el programa"), op.String("datos", "", "carpeta de datos: ahí se baja, la primera vez, el Python que corrige (120 MB)")
	salida := op.String("salida", "cuadernos", "carpeta en la que se dejan")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	red, _, err := abrirRedCruda(*rutaRed)
	if err != nil {
		return err
	}
	if red == nil {
		return errSinRed
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	h := enlace.NuevoHTTP(red.Perfil.Nombre == "local")
	puertas := conMasPuertas(ctx, *red, guiaDe(*red, dir, slog.New(slog.DiscardHandler))).Puertas
	l := cuadernos.De(ctx, h, puertas)
	if len(l) == 0 {
		fmt.Println("Todavía no hay ninguno: sale uno por cada carrera, cuando los puestos comprueban su semana.")
		return nil
	}
	var e carreras.Entorno
	if e.Python, e.Codigo, err = pythonLigero(ctx, dir); err != nil {
		return err
	}
	if *salida, err = filepath.Abs(*salida); err != nil { // Python arranca en otra carpeta
		return err
	}
	if err := os.MkdirAll(*salida, 0o755); err != nil {
		return err
	}
	fmt.Printf("Cuadernos que hay: %d. De cada solución fabrico otra vez su ejercicio y la vuelvo a corregir: lo que diga una puerta no basta.\n", len(l))
	buenos, mal := 0, 0
	for _, c := range l {
		quien := fmt.Sprintf("Semana %d, carrera %.12s, de %s", c.Semana, c.Carrera, limpio(c.Modelo))
		f := filepath.Join(*salida, fmt.Sprintf("semana-%04d-%s.jsonl", c.Semana, c.Sha256[:12]))
		b, err := cuadernos.Bajar(ctx, h, c.En, c.Sha256)
		if err != nil {
			mal++
			fmt.Printf("%s: no lo consigo entero. %s\n", quien, mayusculaInicial(err.Error()))
			continue
		}
		tmp := f + ".sin-revisar"
		if err := os.WriteFile(tmp, b, 0o644); err != nil {
			return err
		}
		r, err := e.RevisarCuaderno(ctx, tmp, f)
		os.Remove(tmp)
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			mal++
			fmt.Printf("%s: OJO, tarda demasiado en corregirse y no lo guardo\n", quien)
			continue
		}
		if err != nil {
			return fmt.Errorf("no puedo corregir los cuadernos: %w", err)
		}
		buenos += r.Bien
		if r.Mal > 0 {
			mal++
			fmt.Printf("%s: OJO, soluciones que no pasan y que no guardo: %d. Por ejemplo, %s\n", quien, r.Mal, limpio(strings.Join(r.PorQue, "; ")))
		}
		if r.Bien > 0 {
			fmt.Printf("%s: %d soluciones buenas de %d ejercicios, %s, en %s\n", quien, r.Bien, r.Ejercicios, descarga.Tamano(int64(len(b))), f)
		}
	}
	if buenos == 0 {
		return fmt.Errorf("de %d cuadernos no se ha podido guardar ninguna solución", len(l))
	}
	if mal > 0 {
		fmt.Printf("%d de los %d cuadernos no estaban bien, o no enteros.\n", mal, len(l))
	}
	return nil
}
