package cadena

import (
	"bytes"
	"encoding/json"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

// Los valores de spec/vectores/informe.json salen de los contratos: aquí deben dar lo mismo.
func TestVectores(t *testing.T) {
	b, err := os.ReadFile("../../spec/vectores/informe.json")
	if os.IsNotExist(err) {
		t.Skip("todavía no está spec/vectores/informe.json")
	}
	debe(t, err)
	type firmado struct {
		Resumen common.Hash   `json:"resumen"`
		Firma   hexutil.Bytes `json:"firma"`
	}
	type veto struct {
		ID common.Hash `json:"id"`
		firmado
	}
	var v struct {
		CadenaID     int64          `json:"cadena_id"`
		Liquidador   common.Address `json:"liquidador"`
		Moneda       common.Address `json:"moneda"`
		NombreMoneda string         `json:"nombre_moneda"`
		SepLiq       common.Hash    `json:"separador_liquidador"`
		SepMon       common.Hash    `json:"separador_moneda"`
		Clave        common.Hash    `json:"clave"`
		Firmante     common.Address `json:"firmante"`
		Informes     []struct {
			Epoca   uint32      `json:"epoca"`
			U       string      `json:"u"`
			Uso     string      `json:"uso"`
			Raiz    common.Hash `json:"raiz"`
			Datos   common.Hash `json:"datos"`
			Firme   bool        `json:"firme"`
			Intento uint32      `json:"intento"`
			firmado
		} `json:"informes"`
		Vetos       []veto `json:"vetos"`
		VetosAccion []veto `json:"vetos_accion"`
		Acciones    []struct {
			Destino common.Address `json:"destino"`
			Valor   string         `json:"valor"`
			Datos   hexutil.Bytes  `json:"datos"`
			Sal     common.Hash    `json:"sal"`
			Firme   bool           `json:"firme"`
			Caduca  int64          `json:"caduca,string"`
			ID      common.Hash    `json:"id"`
			firmado
		} `json:"acciones"`
		Relevos []struct {
			Nuevos [9]common.Address `json:"nuevos"`
			Caduca int64             `json:"caduca,string"`
			Numero uint32            `json:"numero"`
			firmado
		} `json:"relevos"`
		Envios []struct {
			De     common.Address `json:"from"`
			A      common.Address `json:"to"`
			Valor  string         `json:"value"`
			Desde  int64          `json:"validAfter,string"`
			Hasta  int64          `json:"validBefore,string"`
			Numero common.Hash    `json:"nonce"`
			firmado
		} `json:"envios"`
	}
	debe(t, json.Unmarshal(b, &v))
	if len(v.Informes) == 0 || len(v.Vetos) == 0 || len(v.Envios) == 0 || len(v.Acciones) == 0 || len(v.Relevos) == 0 {
		t.Fatal("faltan casos en el fichero")
	}
	k, err := crypto.ToECDSA(v.Clave[:])
	debe(t, err)
	num := func(s string) *big.Int {
		n, ok := new(big.Int).SetString(s, 10)
		if !ok {
			t.Fatalf("número %q", s)
		}
		return n
	}
	ver := func(que string, r [32]byte, x firmado) {
		t.Helper()
		if r != x.Resumen {
			t.Errorf("%s: %x, debía ser %x", que, r, x.Resumen)
		}
		f, err := FirmarResumen(k, r)
		debe(t, err)
		if !bytes.Equal(f, x.Firma) {
			t.Errorf("%s: firma %x, debía ser %x", que, f, x.Firma)
		}
		if q, err := QuienFirmo(r, x.Firma); err != nil || q != v.Firmante {
			t.Errorf("%s: firmante %s %v", que, q.Hex(), err)
		}
	}
	if !bytes.Equal(dominio(cLiquidador, big.NewInt(v.CadenaID), v.Liquidador), v.SepLiq[:]) || !bytes.Equal(dominio(v.NombreMoneda, big.NewInt(v.CadenaID), v.Moneda), v.SepMon[:]) {
		t.Error("separadores distintos")
	}
	for _, x := range v.Informes {
		r, err := ResumenDeInforme(v.CadenaID, v.Liquidador, Informe{x.Epoca, num(x.U), num(x.Uso), x.Raiz, x.Datos, x.Firme}, x.Intento)
		debe(t, err)
		ver("informe", r, x.firmado)
	}
	for _, x := range append(v.Vetos, v.VetosAccion...) {
		ver("veto", ResumenDeVeto(v.CadenaID, v.Liquidador, x.ID), x.firmado)
	}
	for _, x := range v.Acciones {
		a := Accion{x.Destino, num(x.Valor), x.Datos, x.Sal, x.Firme, x.Caduca}
		r, err := ResumenDeAccion(v.CadenaID, v.Liquidador, a)
		debe(t, err)
		ver("acción", r, x.firmado)
		if id, err := IDDeAccion(a); err != nil || id != x.ID {
			t.Errorf("identificador %x, debía ser %x (%v)", id, x.ID, err)
		}
	}
	for _, x := range v.Relevos {
		r, err := ResumenDeRelevo(v.CadenaID, v.Liquidador, Relevo{x.Nuevos, x.Caduca, x.Numero})
		debe(t, err)
		ver("relevo", r, x.firmado)
	}
	for _, x := range v.Envios {
		r, err := ResumenDeAutorizacion(v.CadenaID, v.Moneda, v.NombreMoneda, Autorizacion{x.De, x.A, num(x.Valor), x.Desde, x.Hasta, x.Numero})
		debe(t, err)
		ver("envío", r, x.firmado)
	}
}

// Todo error propio de los contratos tiene una frase que se entiende. Si cambian de nombre, esto avisa.
func TestTodoErrorTieneFrase(t *testing.T) {
	d, err := descripciones()
	debe(t, err)
	hay := map[string]bool{}
	for _, n := range todos {
		for _, e := range d[n].Errors {
			hay[e.Name] = true
			ajeno := false // los de la biblioteca que no puede provocar una persona con este programa
			for _, p := range []string{"AccessControl", "Timelock", "SafeCast", "ERC20Invalid", "StringTooLong", "InvalidShortString", "FailedCall", "Checkpoint", "ECDSA", "InsufficientBalance"} {
				ajeno = ajeno || strings.HasPrefix(e.Name, p)
			}
			if _, si := frases[e.Name]; !si && !ajeno {
				t.Errorf("%s.%s no tiene frase", n, e.Name)
			}
		}
	}
	for n := range frases {
		if !hay[n] {
			t.Errorf("la frase de %s sobra: ningún contrato tiene ya ese error", n)
		}
	}
}
