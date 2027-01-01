package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"colmena/interno/motor"
	"colmena/interno/versiones"
)

// nodoQueCuenta dice, al cerrarse, para qué se cerró.
type nodoQueCuenta struct {
	nodoDePrueba
	causa chan error
}

func (n *nodoQueCuenta) Correr(ctx context.Context) error {
	<-ctx.Done()
	n.causa <- context.Cause(ctx)
	return ctx.Err()
}

// Al instalar la versión nueva, quien trabaja sabe que el programa se cierra para volver a abrirse, y no se da de baja (interno/nodo). Cuando lo cierra la persona, es un cierre como otro.
func TestQuienTrabajaSabeQueElProgramaSeActualiza(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("un paquete")) }))
	defer s.Close()
	instalarla = func(context.Context, string, string, []string) error { return nil }
	defer func() { instalarla = instalar }()
	h := sha256.Sum256([]byte("un paquete"))
	nueva := &oferta{hallada: hallada{Ficha: versiones.Ficha{Version: "0.2.0", Caduca: time.Now().Add(time.Hour).Unix()}},
		fich: versiones.Fichero{Nombre: "red.tar.gz", Bytes: 10, Sha256: hex.EncodeToString(h[:]), Fuentes: []string{s.URL}}}
	for _, actualiza := range []bool{true, false} {
		n := &nodoQueCuenta{causa: make(chan error, 1)}
		m := montar(t, t.TempDir(), func(c *Config, m *montaje) {
			m.ia.listo = true
			c.NuevoNodo = func(context.Context, motor.Motor, int) (Nodo, error) { return n, nil }
		})
		m.manda("/local/empezar", `{"acepta":"1"}`)
		m.hasta("trabaja", func(e Estado) bool { m.a.mu.Lock(); defer m.a.mu.Unlock(); return m.a.nodo != nil })
		if actualiza {
			m.a.mu.Lock()
			m.a.avisos.local = true
			m.a.mu.Unlock()
			if err := m.a.instalarVersion(nueva); err != nil {
				t.Fatal(err)
			}
		} else {
			m.manda("/local/salir", "{}")
		}
		select {
		case err := <-n.causa:
			if errors.Is(err, versiones.ErrSeActualiza) != actualiza || !errors.Is(err, context.Canceled) {
				t.Errorf("se actualiza: %v; al trabajo le dice: %v", actualiza, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no se cierra")
		}
		m.cerrar()
	}
}
