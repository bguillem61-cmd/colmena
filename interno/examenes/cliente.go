package examenes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Lo que se le pide a un puesto, por su dirección.

func pedir(ctx context.Context, h *http.Client, metodo, u string, cuerpo []byte, max int64) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, metodo, u, bytes.NewReader(cuerpo))
	if err != nil {
		return nil, err
	}
	if cuerpo != nil {
		r.Header.Set("Content-Type", "application/gzip")
	}
	x, err := h.Do(r)
	if err != nil {
		return nil, err
	}
	defer x.Body.Close()
	b, err := io.ReadAll(io.LimitReader(x.Body, max+1))
	if err == nil && int64(len(b)) > max {
		err = errors.New("contesta demasiado largo")
	}
	if err == nil && x.StatusCode != http.StatusOK {
		var q struct {
			Error   string `json:"error"`
			Detalle string `json:"detalle"`
		}
		if json.Unmarshal(b, &q) != nil || q.Error == "" {
			q.Error, q.Detalle = "http", fmt.Sprintf("contesta %d", x.StatusCode)
		}
		err = &Rechazo{x.StatusCode, q.Error, q.Detalle}
	}
	return b, err
}

// Ver dice qué se examina, según un puesto.
func Ver(ctx context.Context, h *http.Client, base string) (l Lista, err error) {
	b, err := pedir(ctx, h, http.MethodGet, strings.TrimRight(base, "/")+"/v1/examenes", nil, 1<<20)
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	return l, err
}

// Bajar el examen de una cuenta, comprimido. aspirante: el de una, si no es el de la IA de la red.
func Bajar(ctx context.Context, h *http.Client, base string, semana uint32, cuenta string, aspirante ...string) ([]byte, error) {
	u := fmt.Sprintf("%s/v1/examenes/%d/%s", strings.TrimRight(base, "/"), semana, cuenta)
	if a := strings.Join(aspirante, ""); a != "" {
		u += "?aspirante=" + url.QueryEscape(a)
	}
	return pedir(ctx, h, http.MethodGet, u, nil, MaxComprimido)
}

// Entregar uno a un puesto. b va comprimido.
func Entregar(ctx context.Context, h *http.Client, base string, semana uint32, f Firmado, b []byte, aspirante ...string) error {
	q := url.Values{"cuenta": {f.Cuenta}, "sha256": {f.Sha256}, "firma": {f.Firma}}
	if a := strings.Join(aspirante, ""); a != "" {
		q.Set("aspirante", a)
	}
	_, err := pedir(ctx, h, http.MethodPost, fmt.Sprintf("%s/v1/examenes/%d?%s", strings.TrimRight(base, "/"), semana, q.Encode()), b, 1<<16)
	return err
}
