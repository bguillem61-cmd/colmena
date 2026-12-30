package libro_test

import (
	"crypto/sha256"
	"math/big"
	"strings"
	"testing"

	"colmena/interno/libro"
	"colmena/interno/merkle"

	"github.com/ethereum/go-ethereum/common"
)

// deTodo cierra una época que tenga líneas de todas las clases: r, d, c y p.
func deTodo(t *testing.T) *libro.Cuentas {
	t.Helper()
	r := nueva(t)
	for semilla := int64(1); semilla < 300; semilla++ {
		en := azaroso(t, r, semilla).entrada()
		en.Abierta, en.Credito = true, func(common.Address) *big.Int { return new(big.Int).Mul(big.NewInt(3000), libro.WeiPorFicha) }
		k, err := r.Reglas.Cerrar(en)
		if err != nil {
			t.Fatal(err)
		}
		todas := k.Motivo == ""
		for _, l := range []string{"\nr ", "\nd ", "\nc ", "\np "} {
			todas = todas && strings.Contains(string(k.Resumen), l)
		}
		if todas {
			comprobar(t, r, k)
			return k
		}
	}
	t.Fatal("ninguna época tiene de todo")
	return nil
}

// La raíz de la cadena fija el texto entero: cambiar una sola cifra o letra de cualquier línea da otra raíz,
// también en lo que no cambia ningún pago (puntos de un recibo, lo recargado, la meta).
func TestLaRaizAtaTodoElTexto(t *testing.T) {
	k := deTodo(t)
	lineas := strings.Split(strings.TrimSuffix(string(k.Resumen), "\n"), "\n")
	porRaiz := map[string]int{} // clase de línea → cambios bien escritos que solo descubre la raíz
	for i, l := range lineas {
		campos := strings.Split(l, " ")
		for j := range campos {
			x := []byte(campos[j])
			switch u := &x[len(x)-1]; {
			case *u >= '0' && *u < '9':
				*u++
			case *u == '9':
				*u = '8'
			case *u >= 'a' && *u < 'f':
				*u++
			case *u == 'f':
				*u = 'e'
			default:
				continue
			}
			otros := append([]string{}, campos...)
			otros[j] = string(x)
			malas := append([]string{}, lineas...)
			malas[i] = strings.Join(otros, " ")
			r, err := libro.LeerResumen([]byte(strings.Join(malas, "\n") + "\n"))
			if err != nil {
				continue // ni siquiera está bien escrito
			}
			if r.Raiz() == k.Raiz {
				t.Fatalf("pasa por auténtico:\n- %s\n+ %s", l, malas[i])
			}
			porRaiz[campos[0]]++
		}
	}
	for _, c := range []string{"rv1/resumen", "r", "d", "c", "p"} {
		if porRaiz[c] == 0 {
			t.Errorf("en las líneas «%s» no se ha probado ningún cambio que dependa de la raíz", c)
		}
	}
	t.Logf("%d líneas; cambios que descubre la raíz: %v", len(lineas), porRaiz)
}

// El sello es una hoja como otra cualquiera, pero vale cero, nadie la ofrece para cobrar y no sirve para nada más.
func TestElSelloNoPagaANadie(t *testing.T) {
	k := deTodo(t)
	h := sha256.Sum256(append([]byte("rv1/sello"), k.Datos[:]...)) // escrito aparte, como dice el protocolo
	d := common.BytesToAddress(h[12:])
	for _, p := range k.Pagos {
		if p.Cuenta == d {
			t.Fatal("el sello sale como un pago")
		}
	}
	r, err := libro.LeerResumen(k.Resumen)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, hay := r.Prueba(d); hay {
		t.Fatal("el resumen ofrece la prueba del sello")
	}
	prueba, err := r.Arbol.Prueba(d)
	if err != nil {
		t.Fatal("el sello no está en el árbol: ", err)
	}
	cero, uno := new(big.Int), big.NewInt(1)
	for _, x := range []struct {
		p    merkle.Pago
		vale bool
	}{
		{merkle.Pago{Epoca: k.Epoca, Cuenta: d, Nuevas: cero, Uso: cero}, true},
		{merkle.Pago{Epoca: k.Epoca, Cuenta: d, Nuevas: uno, Uso: cero}, false},
		{merkle.Pago{Epoca: k.Epoca, Cuenta: d, Nuevas: cero, Uso: uno}, false},
		{merkle.Pago{Epoca: k.Epoca + 1, Cuenta: d, Nuevas: cero, Uso: cero}, false},
		{merkle.Pago{Epoca: k.Epoca, Cuenta: k.Pagos[0].Cuenta, Nuevas: cero, Uso: cero}, false},
	} {
		if merkle.Comprobar(k.Raiz, x.p, prueba) != x.vale {
			t.Fatalf("%+v: se esperaba %v", x.p, x.vale)
		}
	}
	for _, p := range k.Pagos { // las pruebas de las personas siguen valiendo
		x, prueba, hay := r.Prueba(p.Cuenta)
		if !hay || !merkle.Comprobar(k.Raiz, x, prueba) {
			t.Fatalf("la prueba de %s ya no vale", p.Cuenta)
		}
	}
}
