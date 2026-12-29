package cadena

// Publicar el código fuente para que cualquiera compruebe que los contratos hacen lo que dicen. Se
// manda a Sourcify, un archivo público y abierto. Solo se hace si alguien lo pide expresamente.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// Sourcify es el archivo público de códigos de contratos.
const Sourcify = "https://sourcify.dev/server"

// versionSolc debe ser la misma con la que se compilan los contratos.
const versionSolc = "0.8.39+commit.ce47f2c8"

// Opciones exactas del compilador. Si cambian en contratos/foundry.toml, hay que cambiarlas aquí: la
// prueba TestFuente compara el resultado con los .bin que lleva el programa.
const opcionesSolc = `{
 "remappings": ["@openzeppelin/contracts/=node_modules/@openzeppelin/contracts/", "forge-std/=lib/forge-std/src/"],
 "optimizer": {"enabled": true, "runs": 200},
 "metadata": {"bytecodeHash": "ipfs"},
 "evmVersion": "cancun",
 "viaIR": false,
 "libraries": {},
 "outputSelection": {"*": {"*": ["abi", "evm.bytecode.object", "evm.deployedBytecode.object", "metadata"]}}
}`

var importa = regexp.MustCompile(`(?m)^\s*(?:import|\}\s*from)\b[^;"']*["']([^"']+)["']`)

// EntradaEstandar junta un contrato y todo lo que usa en el formato estándar del compilador. dir es la
// carpeta contratos del proyecto, con las bibliotecas ya bajadas (npm ci).
func EntradaEstandar(dir, contrato string) (json.RawMessage, error) {
	type fuente struct {
		Content string `json:"content"`
	}
	fuentes := map[string]fuente{}
	raiz, err := os.OpenRoot(dir) // ningún «import» puede sacar un fichero de fuera de esa carpeta
	if err != nil {
		return nil, fmt.Errorf("no encuentro la carpeta de los contratos: %w", err)
	}
	defer raiz.Close()
	cola := []string{"src/" + contrato + ".sol"}
	for len(cola) > 0 {
		f := cola[0]
		cola = cola[1:]
		if _, ya := fuentes[f]; ya {
			continue
		}
		a, err := raiz.Open(filepath.FromSlash(f))
		if err != nil {
			return nil, fmt.Errorf("falta un fichero de los contratos (¿has hecho «npm ci»?): %w", err)
		}
		b, err := io.ReadAll(io.LimitReader(a, 1<<20))
		a.Close()
		if err != nil {
			return nil, err
		}
		fuentes[f] = fuente{string(b)}
		for _, m := range importa.FindAllStringSubmatch(string(b), -1) {
			switch x := m[1]; {
			case strings.HasPrefix(x, "."):
				cola = append(cola, path.Join(path.Dir(f), x))
			case strings.HasPrefix(x, "@openzeppelin/"):
				cola = append(cola, "node_modules/"+x)
			default:
				return nil, fmt.Errorf("no sé de dónde sale %q en %s", x, f)
			}
		}
	}
	return json.Marshal(map[string]any{"language": "Solidity", "sources": fuentes, "settings": json.RawMessage(opcionesSolc)})
}

// ResultadoFuente es lo que contesta Sourcify sobre un contrato.
type ResultadoFuente struct {
	Contrato  string
	Direccion common.Address
	Bien      bool
	Detalle   string // "exact_match", "ya estaba" o el motivo del fallo
}

// PublicarFuente manda a Sourcify el código de los seis contratos y espera la respuesta. servidor es
// normalmente Sourcify. txLiquidador y txRegistro son las transacciones que los crearon ("" si no se
// saben). Hay que llamarla solo si la persona lo ha pedido: lo publicado no se puede retirar.
func PublicarFuente(ctx context.Context, servidor, dir string, cadenaID int64, k perfil.Contratos, txLiquidador, txRegistro string) ([]ResultadoFuente, error) {
	h := clienteHTTP(60 * time.Second)
	h.Timeout = 90 * time.Second
	var r []ResultadoFuente
	var fallos []error
	for _, x := range []struct{ nombre, dir, tx string }{
		{cLiquidador, k.Liquidador, txLiquidador}, {cMoneda, k.Moneda, txLiquidador}, {cCaja, k.Caja, txLiquidador},
		{cBoveda, k.Boveda, txLiquidador}, {cFondo, k.Fondo, txLiquidador}, {cRegistro, k.Registro, txRegistro},
	} {
		a, err := leerDireccion(x.nombre, x.dir)
		if err != nil {
			return r, err
		}
		entrada, err := EntradaEstandar(dir, x.nombre)
		if err != nil {
			return r, err
		}
		y := ResultadoFuente{Contrato: x.nombre, Direccion: a}
		y.Bien, y.Detalle, err = verificar(ctx, h, servidor, cadenaID, a, x.nombre, entrada, x.tx)
		if err != nil {
			y.Detalle = err.Error()
			fallos = append(fallos, fmt.Errorf("%s: %w", x.nombre, err))
		} else if !y.Bien {
			fallos = append(fallos, fmt.Errorf("%s: %s", x.nombre, y.Detalle))
		}
		r = append(r, y)
		if ctx.Err() != nil {
			break
		}
	}
	return r, errors.Join(fallos...)
}

func verificar(ctx context.Context, h *http.Client, servidor string, cadenaID int64, a common.Address, contrato string, entrada json.RawMessage, tx string) (bool, string, error) {
	cuerpo := map[string]any{"stdJsonInput": entrada, "compilerVersion": versionSolc, "contractIdentifier": "src/" + contrato + ".sol:" + contrato}
	if tx != "" {
		cuerpo["creationTransactionHash"] = strings.ToLower(tx)
	}
	b, err := json.Marshal(cuerpo)
	if err != nil {
		return false, "", err
	}
	var r struct {
		ID      string `json:"verificationId"`
		Codigo  string `json:"customCode"`
		Mensaje string `json:"message"`
	}
	n, err := pedirJSON(ctx, h, http.MethodPost, fmt.Sprintf("%s/v2/verify/%d/%s", servidor, cadenaID, sobre.Dir(a)), b, &r)
	if err != nil {
		return false, "", err
	}
	switch {
	case n == http.StatusConflict:
		return true, "ya estaba", nil
	case n != http.StatusAccepted || r.ID == "":
		return false, "", fmt.Errorf("Sourcify no lo acepta (%d): %s %s", n, r.Codigo, corto(r.Mensaje))
	}
	for i := range 40 {
		if err := dormir(ctx, min(time.Second<<min(i, 2), 4*time.Second)); err != nil {
			return false, "", err
		}
		var e struct {
			Hecho    bool `json:"isJobCompleted"`
			Contrato struct {
				Match *string `json:"match"`
			} `json:"contract"`
			Error *struct {
				Codigo  string `json:"customCode"`
				Mensaje string `json:"message"`
			} `json:"error"`
		}
		n, err := pedirJSON(ctx, h, http.MethodGet, servidor+"/v2/verify/"+url.PathEscape(r.ID), nil, &e)
		if err != nil {
			return false, "", err
		}
		if n != http.StatusOK || !e.Hecho {
			continue
		}
		if e.Error != nil {
			return false, e.Error.Codigo + ": " + corto(e.Error.Mensaje), nil
		}
		if e.Contrato.Match == nil {
			return false, "el código no coincide", nil
		}
		return true, *e.Contrato.Match, nil
	}
	return false, "", errors.New("Sourcify tarda demasiado; mira más tarde en su web si ha terminado")
}

func pedirJSON(ctx context.Context, h *http.Client, metodo, u string, cuerpo []byte, sal any) (int, error) {
	q, err := http.NewRequestWithContext(ctx, metodo, u, bytes.NewReader(cuerpo))
	if err != nil {
		return 0, err
	}
	if cuerpo != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	r, err := h.Do(q)
	if err != nil {
		return 0, fmt.Errorf("no hay conexión con Sourcify: %w", sinDireccion(err))
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return r.StatusCode, err
	}
	if err := json.Unmarshal(b, sal); err != nil && r.StatusCode < 300 {
		return r.StatusCode, fmt.Errorf("respuesta que no entiendo de Sourcify: %w", err)
	}
	return r.StatusCode, nil
}
