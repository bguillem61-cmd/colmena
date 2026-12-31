package descarga

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Plazos para saber quién tiene un fichero. Variables para probarlo sin esperar.
var (
	plazoSaber = 10 * time.Second // lo que se espera a cada uno
	otrosMas   = 2 * time.Second  // y, desde que contesta el primero, a los demás
)

const (
	preguntasALaVez = 16
	maxFuentes      = 200
	maxTamanos      = 4
)

// PorSha deja en dir, con ese nombre, un fichero del que solo se sabe su sha256, y devuelve su ruta. Cuánto ocupa lo dicen las fuentes, y cualquiera puede mentir: se empieza
// por lo que dice la primera que lo tiene y, si con eso no sale, por lo que dicen otras. max es lo más que puede ocupar. Lo demás es como en FicheroDe: a quien se para
// se le deja, lo bajado se guarda y la vez siguiente se sigue por ahí, con cualquiera que lo tenga.
func PorSha(ctx context.Context, h *http.Client, dir, nombre, sha string, max int64, fuentes []string, avance func(hechos, total int64)) (string, error) {
	if sha = strings.ToLower(sha); !NombreValido(nombre) || !reSha.MatchString(sha) {
		return "", fmt.Errorf("no se puede bajar %q sin saber su sha256", nombre)
	}
	if h == nil {
		h = nuevoHTTP()
	}
	ruta, err := filepath.Abs(filepath.Join(dir, nombre))
	if err != nil {
		return "", err
	}
	if Comprobar(ctx, ruta, sha, 0) == nil {
		return ruta, nil
	}
	grupos, err := quienTiene(ctx, h, fuentes, max)
	if err != nil {
		return "", fmt.Errorf("nadie da el fichero %.12s…: %w", sha, err)
	}
	var fallos []error
	for _, g := range grupos[:min(len(grupos), maxTamanos)] {
		// Lo que se lleva bajado se guarda aparte para cada tamaño: así quien miente no estropea lo que ha dado otro.
		suyo := fmt.Sprintf("%s.%d", nombre, g.bytes)
		x, err := FicheroDe(ctx, h, dir, suyo, sha, g.bytes, g.fuentes, avance)
		if err == nil {
			err = mover(x, ruta)
		}
		if err == nil {
			restos, _ := filepath.Glob(ruta + ".*.parcial")
			for _, r := range restos {
				_ = os.Remove(r)
			}
			return ruta, nil
		}
		if a := parcialDe(filepath.Join(dir, suyo), sha); vacio(a) { // lo que daban no era: no hay nada que seguir
			_ = os.Remove(a)
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		fallos = append(fallos, err)
	}
	return "", errors.Join(fallos...)
}

func vacio(ruta string) bool {
	i, err := os.Stat(ruta)
	return err == nil && i.Size() == 0
}

// Esta dice si alguna de esas fuentes ofrece un fichero que ocupa eso, sin bajarlo: que otro lo pueda conseguir es distinto de tenerlo aquí.
func Esta(ctx context.Context, h *http.Client, bytes int64, fuentes []string) error {
	l, err := quienTiene(ctx, h, fuentes, bytes)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(l, func(x queTienen) bool { return x.bytes == bytes }) {
		return errors.New("lo que hay ahí ocupa otra cosa")
	}
	return nil
}

type queTienen struct {
	bytes   int64
	fuentes []string // por el orden en que se dieron
	primera int
}

// quienTiene pregunta a la vez a varias fuentes cuánto ocupa el fichero, sin bajarlo, y las junta por lo que dicen, por orden de la primera de cada grupo.
func quienTiene(ctx context.Context, h *http.Client, fuentes []string, max int64) ([]queTienen, error) {
	fuentes = fuentes[:min(len(fuentes), maxFuentes)]
	if len(fuentes) == 0 {
		return nil, errors.New("no hay ninguna dirección de donde bajarlo")
	}
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	type dice struct {
		i     int
		bytes int64
		err   error
	}
	llega, turno := make(chan dice, len(fuentes)), make(chan struct{}, preguntasALaVez)
	var g sync.WaitGroup
	for i, u := range fuentes {
		g.Go(func() {
			select {
			case turno <- struct{}{}:
				defer func() { <-turno }()
			case <-ctx.Done():
				llega <- dice{i, 0, ctx.Err()}
				return
			}
			n, err := cuantoOcupa(ctx, h, u, max)
			llega <- dice{i, n, err}
		})
	}
	dicen, por := map[int64][]int{}, errors.New("no contesta nadie")
	var basta <-chan time.Time
	var antes error
	for faltan := len(fuentes); faltan > 0; {
		select {
		case x := <-llega:
			faltan--
			if x.err != nil {
				if antes = ctx.Err(); antes == nil {
					por = fmt.Errorf("%s: %w", servidor(fuentes[x.i]), x.err)
				}
				continue
			}
			if dicen[x.bytes] = append(dicen[x.bytes], x.i); basta == nil {
				basta = time.After(otrosMas)
			}
		case <-basta:
			faltan = 0
		}
	}
	if len(dicen) == 0 {
		return nil, cmp.Or(antes, por)
	}
	var l []queTienen
	for n, is := range dicen {
		slices.Sort(is)
		x := queTienen{bytes: n, primera: is[0]}
		for _, i := range is {
			x.fuentes = append(x.fuentes, fuentes[i])
		}
		l = append(l, x)
	}
	slices.SortFunc(l, func(a, b queTienen) int { return cmp.Compare(a.primera, b.primera) })
	return l, nil
}

func cuantoOcupa(ctx context.Context, h *http.Client, u string, max int64) (int64, error) {
	if err := direccionValida(u, sinCertificado(h)); err != nil {
		return 0, err
	}
	ctx, fin := context.WithTimeout(ctx, plazoSaber)
	defer fin()
	contesta := false
	r, err := (&cliente{http: h, contesta: &contesta}).hacer(ctx, u, "bytes=0-0")
	if err != nil {
		return 0, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK && r.StatusCode != http.StatusPartialContent {
		return 0, estado(r)
	}
	switch n := total(r); {
	case n <= 0:
		return 0, errors.New("no dice cuánto ocupa")
	case n > max:
		return 0, fmt.Errorf("dice que ocupa %s, y como mucho puede ocupar %s", Tamano(n), Tamano(max))
	default:
		return n, nil
	}
}
