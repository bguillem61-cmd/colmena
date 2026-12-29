package cadena

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"colmena/interno/perfil"
)

const dirContratos = "../../contratos"

// El código fuente que se publicaría, compilado aparte, da los mismos bytes que lleva el programa.
func TestFuente(t *testing.T) {
	if _, err := os.Stat(dirContratos + "/node_modules/@openzeppelin/contracts"); err != nil {
		t.Skip("faltan las bibliotecas de los contratos (npm ci en contratos/)")
	}
	solc := os.Getenv("SOLC")
	if solc == "" {
		solc = "/root/herr/solc/solc-0.8.39"
	}
	if _, err := os.Stat(solc); err != nil {
		t.Skip("no hay compilador: pon su ruta en la variable SOLC")
	}
	for _, n := range []string{cLiquidador, cRegistro} { // el Liquidador lleva dentro a los demás
		e, err := EntradaEstandar(dirContratos, n)
		debe(t, err)
		c := exec.Command(solc, "--standard-json")
		c.Stdin = bytes.NewReader(e)
		b, err := c.Output()
		debe(t, err)
		var s struct {
			Errors []struct {
				Severity, Message string
			}
			Contracts map[string]map[string]struct {
				Evm struct{ Bytecode struct{ Object string } }
			}
		}
		debe(t, json.Unmarshal(b, &s))
		for _, x := range s.Errors {
			if x.Severity == "error" {
				t.Fatal(x.Message)
			}
		}
		quiero, err := ficheros.ReadFile("abi/" + n + ".bin")
		debe(t, err)
		if s.Contracts["src/"+n+".sol"][n].Evm.Bytecode.Object != strings.TrimSpace(string(quiero)) {
			t.Fatalf("%s: el código fuente no da los mismos bytes que lleva el programa: ¿se han cambiado las opciones del compilador o falta copiar los abi?", n)
		}
	}
}

// Lo que lleva dentro el programa es exactamente lo último que han dejado los contratos: así «red
// desplegar» nunca puede crear una versión vieja. Si falla: go generate ./interno/cadena
func TestCopiaAlDia(t *testing.T) {
	for _, n := range todos {
		for _, ext := range []string{".json", ".bin"} {
			a, err := os.ReadFile(dirContratos + "/abi/" + n + ext)
			debe(t, err)
			b, err := ficheros.ReadFile("abi/" + n + ext)
			debe(t, err)
			if !bytes.Equal(a, b) {
				t.Errorf("abi/%s%s no está al día: haz «go generate ./interno/cadena»", n, ext)
			}
		}
	}
}

// Contra un servidor de mentira que contesta como dice la documentación de Sourcify.
func TestPublicarFuente(t *testing.T) {
	if _, err := os.Stat(dirContratos + "/node_modules/@openzeppelin/contracts"); err != nil {
		t.Skip("faltan las bibliotecas de los contratos")
	}
	vistas := map[string]string{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			if strings.HasSuffix(r.URL.Path, "/mal") {
				w.Write([]byte(`{"isJobCompleted":true,"error":{"customCode":"no_match","message":"no coincide"},"contract":{"match":null}}`))
				return
			}
			w.Write([]byte(`{"isJobCompleted":true,"contract":{"match":"exact_match"}}`))
			return
		}
		var c struct {
			StdJsonInput struct {
				Language string
				Sources  map[string]struct{ Content string }
			}
			CompilerVersion, ContractIdentifier, CreationTransactionHash string
		}
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			t.Error(err)
		}
		if c.StdJsonInput.Language != "Solidity" || len(c.StdJsonInput.Sources) < 2 || c.CompilerVersion != versionSolc || !strings.HasPrefix(c.CreationTransactionHash, "0x") {
			t.Errorf("petición incompleta: %+v", c.ContractIdentifier)
		}
		vistas[r.URL.Path] = c.ContractIdentifier
		switch c.ContractIdentifier {
		case "src/Caja.sol:Caja":
			w.WriteHeader(http.StatusConflict)
			w.Write([]byte(`{"customCode":"already_verified","message":"ya"}`))
		case "src/Boveda.sol:Boveda":
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"verificationId":"mal"}`))
		default:
			w.WriteHeader(http.StatusAccepted)
			w.Write([]byte(`{"verificationId":"bien"}`))
		}
	}))
	defer s.Close()
	d := func(c string) string { return "0x" + strings.Repeat("0", 39) + c }
	r, err := PublicarFuente(context.Background(), s.URL, dirContratos, 42161, perfil.Contratos{Liquidador: d("1"), Moneda: d("2"), Caja: d("3"), Boveda: d("4"), Fondo: d("5"), Registro: d("6")}, "0xAA", "0xBB")
	if err == nil || !strings.Contains(err.Error(), "no_match") {
		t.Fatalf("un fallo no se puede callar: %v", err)
	}
	if len(r) != 6 || !r[0].Bien || r[2].Detalle != "ya estaba" || r[3].Bien || len(vistas) != 6 || vistas["/v2/verify/42161/"+d("1")] != "src/Liquidador.sol:Liquidador" {
		t.Fatalf("%+v %v", r, vistas)
	}
}
