package cartera

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cifrado"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func debe(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Palabras públicas de ejemplo, conocidas por todo el mundo: las direcciones deben ser las mismas
// que da cualquier otra cartera.
func TestDerivacionConocida(t *testing.T) {
	for _, x := range []struct{ palabras, cuenta, nodo string }{
		{"test test test test test test test test test test test junk", "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266", "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"},
		{"abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about", "0x9858EfFD232B4033E47d90003D41EC34EcaEda94", "0x6Fac4D18c912343BF86fa7049364Dd4E424Ab9C0"},
	} {
		ruta := filepath.Join(t.TempDir(), "sub", Fichero)
		c, _, err := Recuperar(ruta, "  "+strings.ToUpper(x.palabras)+"\n", "")
		debe(t, err)
		if c.Cuenta() != common.HexToAddress(x.cuenta) || c.Nodo() != common.HexToAddress(x.nodo) {
			t.Fatalf("cuenta %s, nodo %s", c.Cuenta().Hex(), c.Nodo().Hex())
		}
		if p, err := c.Palabras(); err != nil || p != x.palabras {
			t.Fatalf("palabras %q %v", p, err)
		}
		k, err := c.ClaveX()
		debe(t, err)
		k2, err := ClaveXDe(c.ClaveNodo())
		debe(t, err)
		if !k.Equal(k2) {
			t.Fatal("la clave X25519 debe ser siempre la misma")
		}
	}
	// Valor fijado, calculado también con otra implementación (HKDF y X25519 en Python): si cambia, los equipos identificados dejarían de poder abrir preguntas.
	n, err := crypto.HexToECDSA(strings.Repeat("11", 32))
	debe(t, err)
	k, err := ClaveXDe(n)
	debe(t, err)
	if h := hex.EncodeToString(k.PublicKey().Bytes()); h != "96f2c9432abb8f3746099868a5bdff934f69eedc772f0e400981c6df32b92803" {
		t.Fatalf("ha cambiado la derivación de la clave X25519: %s", h)
	}
}

// La clave de copia, calculada también con otra implementación (BIP-39, HKDF y X25519 en Python). Si cambiara, las copias ya
// guardadas no las abriría nadie.
func TestClaveCopiaConocida(t *testing.T) {
	c, err := DePalabras("LEGAL winner  thank year wave sausage worth useful legal winner thank yellow\n")
	debe(t, err)
	k, err := c.ClaveCopia()
	debe(t, err)
	if x := hex.EncodeToString(k.Bytes()); x != "9af577cdf105372a23b720b7c11c7dc158e0b43e959d22e778db220e1d3386f3" {
		t.Error("privada:", x)
	}
	if x := hex.EncodeToString(k.PublicKey().Bytes()); x != "5adf38c521a2ce81ef4f177fcdec421a85f7565970d882fbde0a7622761f680a" {
		t.Error("pública:", x)
	}
	// Ni la clave del ordenador ni la de la cuenta llevan hasta ella.
	x, err := c.ClaveX()
	debe(t, err)
	y, err := ClaveXDe(c.ClaveCuenta())
	debe(t, err)
	if k.Equal(x) || k.Equal(y) {
		t.Error("la clave de copia no puede ser otra de las que ya hay")
	}
	if _, err := DePalabras("legal winner thank year wave sausage worth useful legal winner thank thank"); err != ErrPalabras {
		t.Error(err)
	}
}

func TestCrearYAbrir(t *testing.T) {
	for _, pw := range []string{"", "contraseña larga ñ"} {
		dir := t.TempDir()
		ruta := filepath.Join(dir, Fichero)
		if _, err := Abrir(ruta, pw); !errors.Is(err, ErrNoHay) {
			t.Fatal(err)
		}
		c, err := Crear(ruta, pw)
		debe(t, err)
		b, err := os.ReadFile(ruta)
		debe(t, err)
		s, err := os.Stat(ruta)
		debe(t, err)
		if runtime.GOOS != "windows" && s.Mode().Perm() != 0o600 {
			t.Fatalf("permisos %o", s.Mode().Perm())
		}
		p, err := c.Palabras()
		debe(t, err)
		if len(strings.Fields(p)) != 12 || strings.Contains(string(b), strings.Fields(p)[0]+" ") {
			t.Fatal("palabras a la vista o en número distinto de 12")
		}
		if pw != "" && (bytes.Contains(b, []byte(hex.EncodeToString(c.entropia))) || !bytes.Contains(b, []byte("scrypt"))) {
			t.Fatal("con contraseña el fichero no debe dejar ver nada")
		}
		f, err := Ver(ruta)
		debe(t, err)
		if f.Cuenta != c.Cuenta() || f.Nodo != c.Nodo() || f.ConContrasena != (pw != "") || c.Cuenta() == c.Nodo() {
			t.Fatalf("%+v", f)
		}
		d, err := Abrir(ruta, pw)
		debe(t, err)
		if !d.ClaveCuenta().Equal(c.ClaveCuenta()) || !d.ClaveNodo().Equal(c.ClaveNodo()) {
			t.Fatal("se ha abierto otra cartera")
		}
		if pw != "" {
			if _, err := Abrir(ruta, "otra contraseña"); !errors.Is(err, ErrContrasena) {
				t.Fatal(err)
			}
			if _, err := Abrir(ruta, ""); !errors.Is(err, ErrFaltaContrasena) {
				t.Fatal(err)
			}
		}
		// Nunca se escribe encima.
		if _, err := Crear(ruta, pw); !errors.Is(err, ErrYaExiste) {
			t.Fatal(err)
		}
		if err := escribirNuevo(ruta, []byte("x")); !errors.Is(err, ErrYaExiste) {
			t.Fatal(err)
		}
		b2, err := os.ReadFile(ruta)
		debe(t, err)
		if !bytes.Equal(b, b2) {
			t.Fatal("el fichero ha cambiado")
		}
		// Permisos abiertos por error: se cierran al leer.
		if runtime.GOOS != "windows" {
			debe(t, os.Chmod(ruta, 0o644))
			_, err = Abrir(ruta, pw)
			debe(t, err)
			if s, _ := os.Stat(ruta); s.Mode().Perm() != 0o600 {
				t.Fatalf("permisos %o", s.Mode().Perm())
			}
		}
		// Cambiar y quitar la contraseña no cambia la cartera.
		debe(t, d.CambiarContrasena("nueva contraseña"))
		e, err := Abrir(ruta, "nueva contraseña")
		debe(t, err)
		if e.Cuenta() != c.Cuenta() {
			t.Fatal("otra cuenta")
		}
		l, err := os.ReadDir(dir)
		debe(t, err)
		if len(l) != 1 {
			t.Fatalf("quedan ficheros de sobra: %v", l)
		}
	}
	if _, err := Crear(filepath.Join(t.TempDir(), Fichero), "corta"); err == nil {
		t.Fatal("contraseña demasiado corta")
	}
}

func TestDosALaVez(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), Fichero)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var bien []*Cartera
	for range 12 {
		wg.Go(func() {
			c, err := Crear(ruta, "")
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				bien = append(bien, c)
			} else if !errors.Is(err, ErrYaExiste) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	f, err := Ver(ruta)
	debe(t, err)
	if len(bien) != 1 || bien[0].Cuenta() != f.Cuenta {
		t.Fatalf("%d carteras creadas en el mismo sitio", len(bien))
	}
}

func TestFicheroManipulado(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), Fichero)
	c, err := Crear(ruta, "una contraseña")
	debe(t, err)
	b, err := os.ReadFile(ruta)
	debe(t, err)
	otra := "0x00000000000000000000000000000000000000aa"
	for nombre, x := range map[string][2]string{
		"cuenta": {sobre.Dir(c.Cuenta()), otra}, "nodo": {sobre.Dir(c.Nodo()), otra}, "n": {`"n": 131072`, `"n": 1073741824`},
		"json": {"{", "["}, "versión": {`"v": 1`, `"v": 2`}, "kdf": {"scrypt", "nada"},
	} {
		debe(t, os.WriteFile(ruta, bytes.Replace(b, []byte(x[0]), []byte(x[1]), 1), 0o600))
		t0 := time.Now()
		if _, err := Abrir(ruta, "una contraseña"); err == nil {
			t.Errorf("%s: se abre un fichero cambiado", nombre)
		} else if time.Since(t0) > 20*time.Second {
			t.Errorf("%s: tarda demasiado", nombre)
		}
	}
	for _, p := range []string{"", "hola", strings.Repeat("abandon ", 12), strings.Repeat("abandon ", 23) + "art"} {
		if _, _, err := Recuperar(filepath.Join(t.TempDir(), Fichero), p, ""); !errors.Is(err, ErrPalabras) {
			t.Errorf("%q: %v", p, err)
		}
	}
}

func TestAlta(t *testing.T) {
	c, err := Crear(filepath.Join(t.TempDir(), Fichero), "")
	debe(t, err)
	s, err := c.Alta(tipos.Nodo{Red: "0xABCDEF0000000000000000000000000000000001", Huecos: 2, Motor: "m", Clase: "cpu-x64", SO: "linux", Desde: 7})
	debe(t, err)
	n, a, err := RevisarAlta(s)
	debe(t, err)
	if a.Quien != c.Nodo() || n.Cuenta != sobre.Dir(c.Cuenta()) || n.V != 1 || n.Red != "0xabcdef0000000000000000000000000000000001" || n.Desde != 7 {
		t.Fatalf("%+v", n)
	}
	// Una pregunta cerrada para la clave publicada la abre este ordenador.
	pub, err := sobre.B64.DecodeString(n.ClaveX)
	debe(t, err)
	enc, ct, _, err := cifrado.Cerrar(pub, "id", []byte("hola"))
	debe(t, err)
	x, err := c.ClaveX()
	debe(t, err)
	if txt, _, err := cifrado.Abrir(x, "id", enc, ct); err != nil || string(txt) != "hola" {
		t.Fatal(err)
	}
	// Otro nodo no puede usar la firma de esta cuenta.
	d, err := Crear(filepath.Join(t.TempDir(), Fichero), "")
	debe(t, err)
	robado, err := sobre.Cerrar(d.ClaveNodo(), tipos.TNodo, n)
	debe(t, err)
	if _, _, err := RevisarAlta(robado); err == nil {
		t.Fatal("se ha aceptado una firma copiada de otro nodo")
	}
}

func TestEnvio(t *testing.T) {
	k, err := crypto.GenerateKey()
	debe(t, err)
	m := Moneda{CadenaID: 42161, Liquidador: common.Address{1}, Contrato: common.Address{2}, Nombre: "ENSAYO SIN VALOR"}
	e, err := Autorizar(k, m, common.Address{3}, big.NewInt(5), 1_900_000_000, MaxValidez)
	debe(t, err)
	debe(t, e.Revisar(m))
	if e.Hasta-e.Desde != 900 || e.Desde > 1_900_000_000-30 { // vale también donde la cadena se ve con medio minuto de retraso
		t.Fatalf("plazo %d-%d", e.Desde, e.Hasta)
	}
	b, err := json.Marshal(e)
	debe(t, err)
	var f Envio
	debe(t, json.Unmarshal(b, &f))
	debe(t, f.Revisar(m))
	b2, err := json.Marshal(f)
	debe(t, err)
	if !bytes.Equal(b, b2) {
		t.Fatalf("%s\n%s", b, b2)
	}
	for nombre, cambia := range map[string]func(*Envio){
		"destino":  func(e *Envio) { e.A = common.Address{9} },
		"cantidad": func(e *Envio) { e.Valor = big.NewInt(6) },
		"plazo":    func(e *Envio) { e.Hasta++ },
		"número":   func(e *Envio) { e.Numero[0]++ },
		"red":      func(e *Envio) { e.Red = common.Address{7} },
	} {
		x := e
		cambia(&x)
		if x.Revisar(m) == nil {
			t.Errorf("se puede cambiar: %s", nombre)
		}
	}
	for nombre, f := range map[string]func() error{
		"mucho plazo": func() error {
			_, err := Autorizar(k, m, common.Address{3}, big.NewInt(5), 1, MaxValidez+time.Second)
			return err
		},
		"cero":        func() error { _, err := Autorizar(k, m, common.Address{3}, new(big.Int), 1, time.Minute); return err },
		"sin destino": func() error { _, err := Autorizar(k, m, common.Address{}, big.NewInt(5), 1, time.Minute); return err },
		"a uno mismo": func() error {
			_, err := Autorizar(k, m, crypto.PubkeyToAddress(k.PublicKey), big.NewInt(5), 1, time.Minute)
			return err
		},
		"sin contrato": func() error {
			_, err := Autorizar(k, Moneda{}, common.Address{3}, big.NewInt(5), 1, time.Minute)
			return err
		},
		"json estropeo": func() error { return json.Unmarshal([]byte(`{"v":1,"valor":"-5"}`), new(Envio)) },
	} {
		if f() == nil {
			t.Errorf("se ha aceptado: %s", nombre)
		}
	}
	// De punta a punta con la cadena de memoria: recargar es enviar a la Caja.
	var _ cadena.Escritor = (*cadena.Memoria)(nil)
}

// Volver a la cartera de las 12 palabras en un ordenador donde el programa ya había creado otra, o donde el
// fichero está estropeado. Lo que había se queda siempre al lado.
func TestRecuperarDondeYaHayOtra(t *testing.T) {
	const palabras = "test test test test test test test test test test test junk"
	cuenta := common.HexToAddress("0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266")
	dir := t.TempDir()
	ruta := filepath.Join(dir, Fichero)
	if c, ap, err := Recuperar(ruta, palabras, ""); err != nil || ap != "" || c.Cuenta() != cuenta {
		t.Fatal(ap, err)
	}
	debe(t, os.Remove(ruta))
	otra, err := Crear(ruta, "")
	debe(t, err)
	// Unas palabras mal escritas o una contraseña que no vale no tocan nada.
	for _, x := range [][2]string{{"hola", ""}, {palabras, "corta"}} {
		if _, ap, err := Recuperar(ruta, x[0], x[1]); err == nil || ap != "" {
			t.Fatal(ap, err)
		}
		c, err := Abrir(ruta, "")
		debe(t, err)
		if c.Cuenta() != otra.Cuenta() {
			t.Fatal("ha cambiado la cartera")
		}
	}
	c, ap, err := Recuperar(ruta, palabras, "")
	debe(t, err)
	d, err := Abrir(ap, "")
	debe(t, err)
	if c.Cuenta() != cuenta || d.Cuenta() != otra.Cuenta() {
		t.Fatalf("aquí %s, apartada %s", c.Cuenta(), d.Cuenta())
	}
	debe(t, os.WriteFile(ruta, []byte("{"), 0o600)) // estropeada
	c, ap2, err := Recuperar(ruta, palabras, "")
	debe(t, err)
	if b, err := os.ReadFile(ap2); err != nil || string(b) != "{" || ap2 == ap || c.Cuenta() != cuenta {
		t.Fatalf("%q %v %s", b, err, ap2)
	}
}

// Antes de recuperar se dice qué palabra no existe y qué dirección sale, sin escribir nada.
func TestMirarLasPalabras(t *testing.T) {
	bien := strings.Fields("test test test test test test test test test test test junk")
	for _, x := range []struct {
		cambia func([]string)
		malas  []int
	}{
		{func([]string) {}, nil},
		{func(l []string) { l[0], l[11] = " Test ", "JUNK" }, nil},
		{func(l []string) { l[2], l[6] = "testt", "prueba" }, []int{3, 7}},
		{func(l []string) { l[4], l[5] = "", "dos palabras" }, []int{6}}, // vacía es que falta, no que esté mal
	} {
		l := slices.Clone(bien)
		x.cambia(l)
		if m := NoExisten(l); !slices.Equal(m, x.malas) {
			t.Errorf("%q: %v, se esperaba %v", l, m, x.malas)
		}
	}
	c, err := DePalabras(strings.Join(bien, " "))
	debe(t, err)
	if c.Cuenta() != common.HexToAddress("0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266") {
		t.Fatal(c.Cuenta())
	}
	// Existen todas, pero una está cambiada de sitio.
	bien[0], bien[11] = bien[11], bien[0]
	if _, err := DePalabras(strings.Join(bien, " ")); !errors.Is(err, ErrPalabras) {
		t.Fatal(err)
	}
}
