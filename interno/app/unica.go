package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"colmena/interno/cerrojo"
)

// Un solo programa abierto por carpeta de datos. El segundo pide al primero que enseñe su página.

const (
	ficheroCerrojo   = "app.cerrojo"
	ficheroInstancia = "app.instancia"
)

type instancia struct {
	Puerto int    `json:"puerto"`
	Llave  string `json:"llave"` // para que solo esta persona pueda darle órdenes
	PID    int    `json:"pid"`
}

// ErrYaAbierto: había otro programa abierto y ya ha enseñado su página.
var ErrYaAbierto = errors.New("el programa ya estaba abierto")

func llaveNueva() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("este ordenador no da números al azar: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}

func (i instancia) escribir(dir string) error {
	b, err := json.Marshal(i)
	if err != nil {
		return err
	}
	return escribirEntero(filepath.Join(dir, ficheroInstancia), b, 0o600)
}

func leerInstancia(dir string) (instancia, error) {
	var i instancia
	b, err := os.ReadFile(filepath.Join(dir, ficheroInstancia))
	if err != nil {
		return i, err
	}
	return i, json.Unmarshal(b, &i)
}

// pedir da una orden al programa que ya está abierto. La respuesta trae la dirección para entrar.
func (i instancia) pedir(ctx context.Context, orden string) (string, error) {
	ctx, fin := context.WithTimeout(ctx, 5*time.Second)
	defer fin()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost,
		fmt.Sprintf("http://127.0.0.1:%d/control/%s", i.Puerto, orden), bytes.NewReader(nil))
	if err != nil {
		return "", err
	}
	r.Header.Set("X-Llave", i.Llave)
	// Directo a este ordenador: aquí no pinta nada un proxy.
	c := http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := c.Do(r)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("el programa abierto contesta %s", resp.Status)
	}
	var v struct {
		URL string `json:"url"`
	}
	return v.URL, json.Unmarshal(b, &v)
}

// avisarAlAbierto pide al programa abierto que enseñe su página. Da tiempo a que termine de arrancar.
func avisarAlAbierto(ctx context.Context, dir string) (string, error) {
	var ultimo error
	for range 10 {
		i, err := leerInstancia(dir)
		if err == nil {
			var url string
			if url, err = i.pedir(ctx, "abrir"); err == nil {
				return url, nil
			}
		}
		ultimo = err
		select {
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "", fmt.Errorf("el programa ya está abierto pero no contesta: ciérralo desde su icono junto al reloj, si lo tiene, o reinicia el ordenador (%w)", ultimo)
}

// CerrarAbierto pide al programa abierto en esa carpeta que termine y espera a que lo haga. Lo usan el
// instalador y el desinstalador. No es un fallo que no haya ninguno abierto.
func CerrarAbierto(ctx context.Context, dir string) (habia bool, err error) {
	ruta := filepath.Join(dir, ficheroCerrojo)
	if _, err := os.Stat(ruta); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	pedido := false
	for ctx.Err() == nil {
		soltar, ocupado, err := cerrojo.Tomar(ruta)
		if err == nil {
			soltar()
			return pedido, nil
		}
		if !ocupado {
			return pedido, err
		}
		if i, err := leerInstancia(dir); err == nil && !pedido {
			_, err = i.pedir(ctx, "salir")
			pedido = err == nil
		}
		select {
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	return pedido, errors.New("el programa abierto no termina")
}
