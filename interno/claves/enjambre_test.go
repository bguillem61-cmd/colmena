package claves

import (
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

// El enjambre (mejora/enjambre/cuentas.py) firma con las mismas claves y el mismo formato, escrito aparte en Python. Este fichero lo comparten las
// dos pruebas: aquí se comprueba que Go abre y repite, letra por letra, lo que hay en él; en Python, lo mismo.
// Para hacerlo otra vez, con claves nuevas de AbrirOCrear: HAZ_FIRMAS=1 go test ./interno/claves -run Enjambre
const firmas = "../../mejora/enjambre/pruebas/firmas.json"

type vector struct {
	Clave  string      `json:"clave"` // solo para pruebas: no guardan nada
	Cuenta string      `json:"cuenta"`
	Sobre  tipos.Sobre `json:"sobre"`
}

func TestEnjambreFirmaIgual(t *testing.T) {
	var vs []vector
	if os.Getenv("HAZ_FIRMAS") != "" {
		for i, cuerpo := range []string{`{"v":1}`, `{"carrera":"0123456789ab","mandato":2,"mesa":"ñ — «prueba»","ms":1798650000000}`, `{"v":1,"js":[0,1,2,3],"lr":2.5e-05}`} {
			c, err := AbrirOCrear(t.TempDir(), []int{i})
			if err != nil {
				t.Fatal(err)
			}
			for tipo, k := range map[string]*ecdsa.PrivateKey{"enjambre/paso": c.Nodo, "enjambre/voto": c.Puestos[i]} {
				s, err := sobre.CerrarBytes(k, tipo, []byte(cuerpo))
				if err != nil {
					t.Fatal(err)
				}
				vs = append(vs, vector{hex.EncodeToString(crypto.FromECDSA(k)), dir(k), s})
			}
		}
		b, _ := json.MarshalIndent(vs, "", " ")
		if err := os.WriteFile(firmas, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(firmas)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &vs); err != nil || len(vs) < 6 {
		t.Fatalf("%d firmas, %v", len(vs), err)
	}
	for i, v := range vs {
		k, err := crypto.HexToECDSA(v.Clave)
		if err != nil {
			t.Fatal(err)
		}
		a, err := sobre.Abrir(v.Sobre, v.Sobre.T)
		if err != nil || sobre.Dir(a.Quien) != v.Cuenta || dir(k) != v.Cuenta {
			t.Fatalf("la %d no la firma su cuenta: %v", i, err)
		}
		if s, err := sobre.CerrarBytes(k, v.Sobre.T, a.Cuerpo); err != nil || s != v.Sobre {
			t.Fatalf("la %d no sale igual: %v", i, err)
		}
	}
}
