//go:build pruebas

// inundar es una persona sola que se inventa ordenadores y, nada más empezar cada turno, entrega con todos un recibo vacío, sin usar la IA: así gasta el sitio que hay para la gente nueva antes de que
// lleguen los demás. Sale por varias redes de internet, que tienen que estar puestas en esta máquina. Solo vale contra una red de prueba con el azar falso.
//
//	inundar --red red.json --ficheros CARPETA --ordenadores 250 --desde 203.0.113.9,198.51.100.9 --segundos 300
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/tipos"
)

func bien(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func main() {
	ruta, ficheros := flag.String("red", "", ""), flag.String("ficheros", "", "")
	cuantos, desde, segundos := flag.Int("ordenadores", 250, ""), flag.String("desde", "", ""), flag.Int("segundos", 300, "")
	flag.Parse()
	red, err := perfil.Leer(*ruta)
	bien(err)
	semilla, falso := strings.CutPrefix(red.Azar, "falso:")
	if !falso || red.Perfil.Nombre != "local" {
		bien(fmt.Errorf("solo contra una red de prueba de una máquina"))
	}
	leer := func(n string) []byte { b, err := os.ReadFile(filepath.Join(*ficheros, n)); bien(err); return b }
	r := &redfalsa.Red{Semilla: semilla, Red: red}
	c := leer("campana.json")
	bien(json.Unmarshal(c, &r.Campana))
	r.Reglas, r.Ejercicios, err = libro.Cargar(red, c, leer("manifiesto.json"), leer("banco.jsonl"))
	bien(err)

	var salen []*http.Client // uno por red
	for _, ip := range strings.Split(*desde, ",") {
		d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}, Timeout: 3 * time.Second}
		salen = append(salen, &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{DialContext: d.DialContext, MaxIdleConnsPerHost: 64}})
	}
	entrega := func(i int, s tipos.Sobre) (acuses int) {
		b, _ := json.Marshal(map[string]any{"sobre": s})
		x, err := salen[i%len(salen)].Post(red.Puertas[(i/len(salen))%len(red.Puertas)]+"/v1/objetos", "application/json", bytes.NewReader(b))
		if err != nil {
			return 0
		}
		defer x.Body.Close()
		var y struct{ Acuses []json.RawMessage }
		json.NewDecoder(x.Body).Decode(&y)
		return len(y.Acuses)
	}
	ctx, fin := context.WithTimeout(context.Background(), time.Duration(*segundos)*time.Second)
	defer fin()
	todos := func(n int, f func(i int)) {
		var g sync.WaitGroup
		cola := make(chan int)
		for range 24 {
			g.Go(func() {
				for i := range cola {
					f(i)
				}
			})
		}
		for i := range n {
			cola <- i
		}
		close(cola)
		g.Wait()
	}
	nodos, dentro := make([]*redfalsa.Nodo, *cuantos), make([]atomic.Bool, *cuantos)
	for i := range nodos {
		nodos[i] = r.Nodo(fmt.Sprint("inventado", i))
	}
	for ctx.Err() == nil {
		turno := r.Reglas.TurnoEn(time.Now().Unix()) + 1
		time.Sleep(time.Until(time.Unix(r.Reglas.InicioTurno(turno), 50e6)))
		var enteros, algunos, altas atomic.Int64
		todos(len(nodos), func(i int) {
			if !dentro[i].Load() {
				return
			}
			s := redfalsa.Cerrar(nodos[i].K, tipos.TRecibo, nodos[i].Trabajo(turno, 1, func(tipos.Ejercicio, int, int) tipos.Intento { return tipos.Intento{X: "eog"} }))
			if n := entrega(i, s); n >= tipos.Quorum {
				enteros.Add(1)
			} else if n > 0 {
				algunos.Add(1)
			}
		})
		tarda := time.Since(time.Unix(r.Reglas.InicioTurno(turno), 0))
		todos(len(nodos), func(i int) {
			if !dentro[i].Load() && entrega(i, nodos[i].Alta(turno+2, 1)) >= tipos.Quorum {
				dentro[i].Store(true)
				altas.Add(1)
			}
		})
		n := 0
		for i := range dentro {
			if dentro[i].Load() {
				n++
			}
		}
		json.NewEncoder(os.Stdout).Encode(map[string]any{"turno": turno, "apuntados": n, "con_seis": enteros.Load(), "con_menos": algunos.Load(), "tarda_ms": tarda.Milliseconds()})
	}
}
