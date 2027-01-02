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
	Cierra bool   `json:"cierra,omitempty"` // se está cerrando: quien lo abra ahora tiene que esperar a que acabe
}

// Variables para poder probarlo.
var (
	// esperaCierre es lo más que se espera a que acabe de cerrarse el programa de antes. Si enseñaba, tiene minuto y medio para entregar lo hecho (interno/ensenar), y después cierra lo demás.
	esperaCierre = 4 * time.Minute
	// esperaRespuesta es lo que se insiste a uno abierto que no contesta: puede estar arrancando.
	esperaRespuesta = 5 * time.Second
)

const (
	seCierra   = "El programa de antes se está cerrando. Si enseñaba, entrega lo hecho: puede tardar minuto y medio. Este se abre solo en cuanto acabe."
	noSeCierra = "el programa de antes no acaba de cerrarse: reinicia el ordenador y ábrelo otra vez"
)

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

// pedirPagina pide al programa abierto que enseñe la suya. cierra: se está cerrando, y no la da.
func pedirPagina(ctx context.Context, dir string) (url string, cierra bool, err error) {
	i, err := leerInstancia(dir)
	if err != nil || i.Cierra {
		return "", i.Cierra, err
	}
	url, err = i.pedir(ctx, "abrir")
	return url, false, err
}

// avisarAlAbierto pide al programa abierto que enseñe su página. Da tiempo a que termine de arrancar.
func avisarAlAbierto(ctx context.Context, dir string) (string, error) {
	for empezo := time.Now(); ; {
		url, cierra, err := pedirPagina(ctx, dir)
		switch {
		case cierra:
			return "", errors.New(noSeCierra)
		case err == nil:
			return url, nil
		case time.Since(empezo) > esperaRespuesta:
			return "", noContesta(err)
		}
		select {
		case <-time.After(500 * time.Millisecond):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

func noContesta(err error) error {
	return fmt.Errorf("el programa ya está abierto pero no contesta: ciérralo desde su icono junto al reloj, si lo tiene, o reinicia el ordenador (%w)", err)
}

// unico impide dos programas con la misma carpeta de datos. Si el de antes se está cerrando se espera a que acabe: si no, se irían los dos y no quedaría ninguno abierto.
func (a *App) unico(ctx context.Context) (func(), error) {
	ruta, empezo, calla, dicho := filepath.Join(a.cfg.Dir, ficheroCerrojo), time.Now(), time.Time{}, false
	for {
		soltar, ocupado, err := cerrojo.Tomar(ruta)
		if err == nil {
			return soltar, nil
		}
		if !ocupado {
			return nil, fmt.Errorf("no puedo usar la carpeta de datos %s: %w", a.cfg.Dir, err)
		}
		lleva, url := time.Since(empezo), ""
		cierra := a.cfg.Esperar && lleva < esperaCierre // al actualizar ya se sabe que se cierra, y las versiones de antes no lo dicen
		if !cierra {
			url, cierra, err = pedirPagina(ctx, a.cfg.Dir)
		}
		switch {
		case cierra && lleva >= esperaCierre:
			return nil, errors.New(noSeCierra)
		case cierra:
			if !dicho && lleva > 3*time.Second { // casi siempre tarda menos
				dicho = true
				a.decirQueEspera()
			}
		case err == nil:
			if !a.cfg.Oculto && !a.cfg.Mudo {
				if err := abrirNavegador(url); err != nil {
					a.cfg.Registro.Printf("Abre esta dirección en tu navegador: %s", url)
				}
			}
			return nil, ErrYaAbierto
		case calla.IsZero():
			calla = time.Now()
		case time.Since(calla) > esperaRespuesta:
			return nil, noContesta(err)
		}
		select {
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// decirQueEspera: mientras espera no tiene página, y quien acaba de pulsar el icono creería que no se abre.
func (a *App) decirQueEspera() {
	a.cfg.Registro.Print(seCierra)
	if !a.cfg.Oculto && !a.cfg.Mudo {
		go func() { _ = AvisarSistema("Espera un momento", seCierra) }()
	}
}

// CerrarAbierto pide al programa abierto en esa carpeta que termine y espera a que lo haga: unos segundos o, si dice que se está cerrando, lo que tarde en entregar lo que enseñaba. Lo usan el
// instalador y el desinstalador. No es un fallo que no haya ninguno abierto.
func CerrarAbierto(ctx context.Context, dir string, dice func(string)) (habia bool, err error) {
	ruta := filepath.Join(dir, ficheroCerrojo)
	if _, err := os.Stat(ruta); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	pedido, dicho := false, false
	for empezo := time.Now(); ctx.Err() == nil; {
		soltar, ocupado, err := cerrojo.Tomar(ruta)
		if err == nil {
			soltar()
			return pedido, nil
		}
		if !ocupado {
			return pedido, err
		}
		i, err := leerInstancia(dir)
		if err == nil && !pedido {
			_, err = i.pedir(ctx, "salir")
			pedido = err == nil
		}
		switch lleva := time.Since(empezo); {
		case lleva >= esperaCierre || lleva >= 4*esperaRespuesta && !i.Cierra:
			return pedido, errors.New("el programa abierto no termina")
		case i.Cierra && !dicho && lleva > 3*time.Second:
			dicho = true
			dice("Se está cerrando. Si enseñaba, entrega lo hecho: puede tardar minuto y medio.")
		}
		select {
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
		}
	}
	return pedido, ctx.Err()
}
