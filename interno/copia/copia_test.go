package copia

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"colmena/interno/cartera"
	"colmena/interno/cifrado"
	"colmena/interno/claves"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

const (
	palabras = "legal winner thank year wave sausage worth useful legal winner thank yellow" // públicas, de los ejemplos de BIP-39
	codigo   = "BBFK-HH91-MB78-3VTF-2XZW-VV22-3A2Z-ENJS-E3C8-5YYY-19V2-4XGZ-D051-CY89"
	// Cerrado para ese código con otro programa (HPKE escrito aparte, en Python).
	deOtroPrograma = `{"v":1,"servidor":"a","codigo":"BBFK-HH91-MB78-3VTF-2XZW-VV22-3A2Z-ENJS-E3C8-5YYY-19V2-4XGZ-D051-CY89","puestos":{"0":"0x19e7e376e7c213b7e7e7e46cc70a5dd086daff2a","3":"0x1563915e194d8cfba1943570603f7606a3115508","6":"0x5cbdd86a2fa8dc4bddd8a8f69dba48572eec07fb"},"enc":"_y7kVgHsG2cxDHeQQEWFrmlzMe7hwfjPJBlzHB__Pms","ct":"5HijUzo1ruwvNjQY06IgC6uUHBvehCrT3SAKw9kC5EngXDfziqPoAQWcRAMBTQ3E4sKeHTfSxFKKS8nnjAJCEkXF5wEGzWSLSK5OXei2oNjtbops1DprX35THSqWzQ8mzuXqan39mjoTncvSCMMCAvHtv4rB3ZsOQfirKTpLI7WOdmyx9TFevFKMB_ftANvKgBv2XfY97LPKorfXMf9xPX_ki451Mr4IaHsqcVJTwdLrUSvHtCf9sn_62wWMJMam-cArtL5MkqyhRDatNlxZ80itRpFQWQUtKn-lyQz6IsTkSp4wS80"}`
)

func debe(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func clave(t testing.TB, p string) *ecdh.PrivateKey {
	t.Helper()
	c, err := cartera.DePalabras(p)
	debe(t, err)
	k, err := c.ClaveCopia()
	debe(t, err)
	return k
}

func nuevas(t testing.TB, ns ...int) map[int]*ecdsa.PrivateKey {
	t.Helper()
	r := map[int]*ecdsa.PrivateKey{}
	for _, n := range ns {
		k, err := crypto.GenerateKey()
		debe(t, err)
		r[n] = k
	}
	return r
}

// Lo que se guardó hace años se tiene que poder abrir: ni las palabras, ni el código, ni la forma de cerrar pueden cambiar.
func TestAbreLoQueCerroOtroPrograma(t *testing.T) {
	k := clave(t, palabras)
	if c := Codigo(k.PublicKey()); c != codigo {
		t.Fatal("el código de esas palabras ha cambiado:", c)
	}
	var p Paquete
	debe(t, json.Unmarshal([]byte(deOtroPrograma), &p))
	l, err := p.Abrir(k)
	debe(t, err)
	for n, c := range map[int]string{0: "11", 3: "22", 6: "33"} {
		if b, _ := crypto.HexToECDSA(strings.Repeat(c, 32)); !b.Equal(l[n]) {
			t.Errorf("la llave del puesto %d no es la que se guardó", n+1)
		}
	}
}

func TestCodigoCopiadoAMano(t *testing.T) {
	bueno := clave(t, palabras).PublicKey()
	for _, s := range []string{codigo, strings.ToLower(codigo), strings.ReplaceAll(codigo, "-", ""), " " + strings.ReplaceAll(codigo, "-", " \n"),
		strings.ReplaceAll(codigo, "-", "–"), strings.NewReplacer("0", "O", "1", "l").Replace(codigo), strings.ReplaceAll(codigo, "1", "I")} {
		if p, err := LeerCodigo(s); err != nil || !p.Equal(bueno) {
			t.Errorf("%q: %v", s, err)
		}
	}
	mal := func(que, s string) {
		t.Helper()
		if _, err := LeerCodigo(s); err == nil {
			t.Errorf("%s: %q parece bueno", que, s)
		}
	}
	junto := strings.ReplaceAll(codigo, "-", "")
	for i := range junto {
		for _, c := range letras {
			if byte(c) != junto[i] {
				mal("una letra cambiada", junto[:i]+string(c)+junto[i+1:])
			}
		}
		mal("falta una letra", junto[:i]+junto[i+1:])
		mal("una letra que no se usa", junto[:i]+"U"+junto[i+1:])
		if i > 0 && junto[i] != junto[i-1] {
			mal("dos letras cambiadas de sitio", junto[:i-1]+junto[i:i+1]+junto[i-1:i]+junto[i+1:])
		}
	}
	mal("vacío", "")
	mal("dos grupos cambiados de sitio", codigo[5:10]+codigo[:5]+codigo[10:])
}

func TestSoloAbreParaQuienEsYSiNadaHaCambiado(t *testing.T) {
	k := clave(t, palabras)
	llaves := nuevas(t, 1, 4, 7)
	p, err := Cerrar(strings.ToLower(codigo), "b", llaves)
	debe(t, err)
	l, err := p.Abrir(k)
	debe(t, err)
	for n, x := range llaves {
		if !x.Equal(l[n]) || p.Puestos[n] != direccion(x) {
			t.Fatal("no salen las mismas llaves")
		}
	}
	b, _ := json.Marshal(p)
	for _, x := range llaves {
		if strings.Contains(string(b), x.D.Text(16)) {
			t.Fatal("se ve una llave sin abrirlo")
		}
	}
	if _, err := p.Abrir(clave(t, "test test test test test test test test test test test junk")); !errors.Is(err, ErrOtroCodigo) {
		t.Error("otras palabras:", err)
	}
	otro, err := Cerrar(codigo, "b", nuevas(t, 1, 4, 7))
	debe(t, err)
	copiar := func() Paquete {
		var q Paquete
		debe(t, json.Unmarshal(b, &q))
		return q
	}
	for que, cambiar := range map[string]func(*Paquete){
		"otro servidor":            func(q *Paquete) { q.Servidor = "a" },
		"otra dirección":           func(q *Paquete) { q.Puestos[4] = otro.Puestos[4] },
		"dos puestos cambiados":    func(q *Paquete) { q.Puestos[1], q.Puestos[4] = q.Puestos[4], q.Puestos[1] },
		"otro número de puesto":    func(q *Paquete) { q.Puestos[8] = q.Puestos[7]; delete(q.Puestos, 7) },
		"un puesto menos":          func(q *Paquete) { delete(q.Puestos, 7) },
		"lo cerrado, de otro":      func(q *Paquete) { q.Enc, q.Ct = otro.Enc, otro.Ct },
		"una letra de lo cerrado":  func(q *Paquete) { q.Ct = q.Ct[1:2] + q.Ct[:1] + "A" + q.Ct[2:] },
		"lo cerrado, cortado":      func(q *Paquete) { q.Ct = q.Ct[:len(q.Ct)-4] },
		"vacío":                    func(q *Paquete) { q.Ct = "" },
		"un puesto imposible":      func(q *Paquete) { q.Puestos[9] = "0x00000000000000000000000000000000000000aa" },
		"una dirección imposible":  func(q *Paquete) { q.Puestos[1] = "0x12" },
		"de una versión que no es": func(q *Paquete) { q.V = 2 },
		"para otro código":         func(q *Paquete) { x, _ := cifrado.NuevaClave(); q.Codigo = Codigo(x.PublicKey()) },
	} {
		q := copiar()
		cambiar(&q)
		if _, err := q.Abrir(k); err == nil {
			t.Errorf("%s: se ha abierto como si nada", que)
		}
	}
	// Un servidor que mintiera: cierra bien una llave que no es la de la dirección que enseña.
	mentira := Paquete{V: 1, Servidor: "b", Codigo: codigo, Puestos: map[int]string{1: otro.Puestos[1]}}
	dentro, _ := json.Marshal(map[int]string{1: strings.Repeat("11", 32)})
	enc, ct, _, err := cifrado.Cerrar(k.PublicKey().Bytes(), mentira.id(), dentro)
	debe(t, err)
	mentira.Enc, mentira.Ct = sobre.B64.EncodeToString(enc), sobre.B64.EncodeToString(ct)
	if _, err := mentira.Abrir(k); err == nil || !strings.Contains(err.Error(), "no es la de su dirección") {
		t.Error("una llave que no es la de su dirección:", err)
	}
}

func guardar(t testing.TB, f any) string {
	t.Helper()
	ruta := filepath.Join(t.TempDir(), "copia.json")
	b, err := json.Marshal(f)
	debe(t, err)
	debe(t, os.WriteFile(ruta, b, 0o600))
	return ruta
}

func TestFicheroEntero(t *testing.T) {
	k, f := clave(t, palabras), Fichero{V: 1, Codigo: codigo}
	for i, s := range []string{"a", "b", "c"} {
		p, err := Cerrar(codigo, s, nuevas(t, i, i+3, i+6))
		debe(t, err)
		f.Paquetes = append(f.Paquetes, p)
	}
	x, err := Leer(guardar(t, f))
	debe(t, err)
	if len(x.Puestos()) != 9 || len(x.Huella) != 16 {
		t.Fatal(x.Puestos(), x.Huella)
	}
	l, err := x.Abrir(k, map[int]string{1: x.Puestos()[1][0], 5: x.Puestos()[5][0]})
	if err != nil || len(l) != 2 || direccion(l[1]) != x.Puestos()[1][0] || direccion(l[5]) != x.Puestos()[5][0] {
		t.Fatal("se piden dos y salen esas dos:", len(l), err)
	}
	ajeno, _ := cifrado.NuevaClave()
	otro, err := Cerrar(Codigo(ajeno.PublicKey()), "c", nuevas(t, 2, 5, 8))
	debe(t, err)
	for que, y := range map[string]any{
		"otro código":      Fichero{V: 1, Codigo: codigo, Paquetes: []Paquete{f.Paquetes[0], f.Paquetes[1], otro}},
		"paquete repetido": Fichero{V: 1, Codigo: codigo, Paquetes: []Paquete{f.Paquetes[0], f.Paquetes[0]}},
		"vacío":            Fichero{V: 1, Codigo: codigo},
		"otra versión":     Fichero{V: 2, Codigo: codigo, Paquetes: f.Paquetes},
		"otra cosa":        "hola",
	} {
		if _, err := Leer(guardar(t, y)); err == nil {
			t.Errorf("%s: parece una copia buena", que)
		}
	}
	// Un servidor nuevo trae otra llave para un puesto que ya tiene: están las dos y sale la que se pide.
	relevo := nuevas(t, 6, 7)
	d, err := Cerrar(codigo, "d", relevo)
	debe(t, err)
	x, err = Leer(guardar(t, Fichero{V: 1, Codigo: codigo, Paquetes: append(slices.Clone(f.Paquetes), d)}))
	debe(t, err)
	if len(x.Puestos()) != 9 || len(x.Puestos()[6]) != 2 || len(x.Puestos()[5]) != 1 {
		t.Fatal(x.Puestos())
	}
	for _, quien := range x.Puestos()[6] {
		if l, err := x.Abrir(k, map[int]string{6: quien}); err != nil || len(l) != 1 || direccion(l[6]) != quien {
			t.Fatal(l, err)
		}
	}
	if x.Puestos()[6][1] != direccion(relevo[6]) {
		t.Fatal(x.Puestos()[6])
	}

	f.Paquetes = f.Paquetes[:2]
	if x, err = Leer(guardar(t, f)); err != nil {
		t.Fatal(err)
	}
	for _, q := range []map[int]string{{2: direccion(relevo[6])}, {1: x.Puestos()[4][0]}} {
		if _, err := x.Abrir(k, q); err == nil {
			t.Error("esa llave no está en la copia, o es de otro puesto")
		}
	}
}

// Un servidor nuevo guarda las llaves que le mandan cerradas para él y deja en paz las de otros.
func TestRecibir(t *testing.T) {
	d := t.TempDir()
	c, err := claves.AbrirOCrear(d, nil)
	debe(t, err)
	mandar := func(nombre, para string, l map[int]*ecdsa.PrivateKey) {
		p, err := Cerrar(para, "", l)
		debe(t, err)
		b, _ := json.Marshal(p)
		debe(t, os.WriteFile(filepath.Join(d, nombre), b, 0o644))
	}
	mias, ajenas := nuevas(t, 1, 4, 7), nuevas(t, 2, 5, 8)
	mandar("llaves-b.json", Codigo(c.X.PublicKey()), mias)
	mandar("llaves-c.json", codigo, ajenas)
	for range 2 { // en cada arranque
		c, err = Recibir(d, c)
		debe(t, err)
		if n := c.NumerosDePuesto(); len(n) != 3 || !c.Puestos[1].Equal(mias[1]) || !c.Puestos[4].Equal(mias[4]) || !c.Puestos[7].Equal(mias[7]) {
			t.Fatal(n)
		}
	}
	// Una que choca con la que ya hay no la pisa, y el servidor sigue con las suyas.
	mandar("llaves-z.json", Codigo(c.X.PublicKey()), nuevas(t, 1))
	if c, err = Recibir(d, c); err == nil || !c.Puestos[1].Equal(mias[1]) || len(c.Puestos) != 3 {
		t.Fatal("ha pisado una llave:", err)
	}
	debe(t, os.WriteFile(filepath.Join(d, "llaves-z.json"), []byte("{"), 0o644))
	if c, err = Recibir(d, c); err == nil || len(c.Puestos) != 3 {
		t.Fatal("un fichero estropeado se dice y no para nada:", err)
	}
}
