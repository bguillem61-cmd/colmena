package premios

// Pagar en una cadena de mentira que está en este ordenador (anvil), con los contratos definitivos y el mismo código con el que paga la red.
// Lo que comprueba lo pagado y lo que intenta engañar al contrato está aparte, en mejora/premios/cadena.py.

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	firmasPublicar = 6
	diasEpoca      = 7
	diasMadurez    = 30
	diasVeto       = 3
)

// ensayo es lo que se guarda en la carpeta de la cadena. Las llaves se crean en el momento y no valen en ningún otro sitio.
type ensayo struct {
	Red      perfil.Red `json:"red"`
	Empresa  string     `json:"empresa"`
	Puestos  [9]string  `json:"llaves_puestos"` // vacías las de los puestos de otra gente
	Servicio string     `json:"llave_servicio"`
}

// Desplegado es lo que dice Desplegar.
type Desplegado struct {
	Contratos  perfil.Contratos `json:"contratos"`
	Empresa    string           `json:"empresa"`
	Liquidador string           `json:"tx_liquidador"` // la transacción que lo creó: lleva dentro el código compilado
	Comprobado []string         `json:"comprobado"`
}

// pedir habla con anvil. Se niega a salir de este ordenador, y a hablar con algo que no sea una cadena de mentira.
func pedir(ctx context.Context, rpc, metodo string, args ...any) (json.RawMessage, error) {
	u, err := url.Parse(rpc)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" {
		return nil, fmt.Errorf("esto solo paga en una cadena de mentira de este ordenador (http://127.0.0.1:…), no en %q", rpc)
	}
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": metodo, "params": append([]any{}, args...)})
	if err != nil {
		return nil, err
	}
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, rpc, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	q.Header.Set("Content-Type", "application/json")
	r, err := (&http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 20 * time.Second}).Do(q)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var x struct {
		Result json.RawMessage           `json:"result"`
		Error  *struct{ Message string } `json:"error"`
	}
	if b, err = io.ReadAll(io.LimitReader(r.Body, 8<<20)); err == nil {
		err = json.Unmarshal(b, &x)
	}
	if err == nil && x.Error != nil {
		err = fmt.Errorf("%s: %s", metodo, x.Error.Message)
	}
	return x.Result, err
}

func esDeMentira(ctx context.Context, rpc string) error {
	v, err := pedir(ctx, rpc, "web3_clientVersion")
	if err == nil && !strings.Contains(string(v), "anvil/") {
		err = fmt.Errorf("la cadena de %s no es de mentira: %s", rpc, v)
	}
	return err
}

func (e *ensayo) rpc() string { return e.Red.RPC[0] }

// ir lleva la cadena a una hora. En la red de una sola máquina un DIA son segundos y su reloj es el de verdad: ahí se espera.
func (e *ensayo) ir(ctx context.Context, t int64) error {
	if e.Red.Perfil.Nombre == "local" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(time.Unix(t+1, 0))):
			return nil
		}
	}
	if _, err := pedir(ctx, e.rpc(), "evm_setNextBlockTimestamp", t); err != nil {
		return err
	}
	_, err := pedir(ctx, e.rpc(), "evm_mine")
	return err
}

// abrir conecta de nuevo: el cliente se queda un segundo con la última hora que vio, y aquí la hora da saltos.
func (e *ensayo) abrir(ctx context.Context) (*cadena.Cliente, error) {
	k, err := crypto.HexToECDSA(e.Servicio)
	if err != nil {
		return nil, err
	}
	c, err := cadena.Abrir(ctx, e.Red, k)
	if err != nil {
		return nil, err
	}
	return c.(*cadena.Cliente), nil
}

func (e *ensayo) firmar(resumen [32]byte) (f [9][]byte, err error) {
	faltan := firmasPublicar
	for i, llave := range e.Puestos {
		if llave == "" || faltan == 0 {
			continue
		}
		k, err := crypto.HexToECDSA(llave)
		if err != nil {
			return f, err
		}
		if f[i], err = cadena.FirmarResumen(k, resumen); err != nil {
			return f, err
		}
		faltan--
	}
	return f, nil
}

func (e *ensayo) guardar(carpeta string) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return errors.Join(os.MkdirAll(carpeta, 0o700), os.WriteFile(ficheroDe(carpeta), b, 0o600))
}

// llaveNueva con 100 ETH de mentira, para las comisiones.
func llaveNueva(ctx context.Context, rpc string) (*ecdsa.PrivateKey, string, common.Address, error) {
	k, err := crypto.GenerateKey()
	if err != nil {
		return nil, "", common.Address{}, err
	}
	a := crypto.PubkeyToAddress(k.PublicKey)
	_, err = pedir(ctx, rpc, "anvil_setBalance", a, "0x56bc75e2d63100000")
	return k, hex.EncodeToString(crypto.FromECDSA(k)), a, err
}

func ficheroDe(carpeta string) string { return filepath.Join(carpeta, "ensayo.json") }

func leerEnsayo(ctx context.Context, carpeta string) (*ensayo, error) {
	b, err := os.ReadFile(ficheroDe(carpeta))
	if err != nil {
		return nil, err
	}
	e := new(ensayo)
	if err := json.Unmarshal(b, e); err != nil {
		return nil, err
	}
	return e, esDeMentira(ctx, e.rpc())
}

// Desplegar crea los contratos definitivos con el perfil definitivo: semanas de 7 días, 3 de veto y la moneda cerrada un año.
func Desplegar(ctx context.Context, rpc, carpeta string) (*Desplegado, error) {
	if err := esDeMentira(ctx, rpc); err != nil {
		return nil, err
	}
	nueva := func() (*ecdsa.PrivateKey, string, common.Address, error) { return llaveNueva(ctx, rpc) }
	p := perfil.Perfiles["definitivo"]
	cfg := cadena.ConfigDespliegue{Perfil: p, RPC: []string{rpc}, CadenaID: cadena.CadenaArbitrum, Nombre: "SIMULACION SIN VALOR", Simbolo: "SIMULA"}
	e := &ensayo{Red: perfil.Red{V: 1, Perfil: p, CadenaID: cadena.CadenaArbitrum, RPC: cfg.RPC}}
	var err error
	if cfg.Clave, _, _, err = nueva(); err != nil { // paga el despliegue y se tira
		return nil, err
	}
	if _, _, cfg.Empresa, err = nueva(); err != nil {
		return nil, err
	}
	if _, e.Servicio, _, err = nueva(); err != nil {
		return nil, err
	}
	for i := range cfg.Asientos {
		if _, e.Puestos[i], cfg.Asientos[i], err = nueva(); err != nil {
			return nil, err
		}
		e.Red.Puestos = append(e.Red.Puestos, perfil.Puesto{Dir: sobre.Dir(cfg.Asientos[i])})
	}
	// En el perfil definitivo la empresa tiene que ser un contrato. Aquí basta con que lo parezca: solo recibe.
	if _, err = pedir(ctx, rpc, "anvil_setCode", cfg.Empresa, "0x6000"); err != nil {
		return nil, err
	}
	e.Empresa = sobre.Dir(cfg.Empresa)
	contratos, inf, err := cadena.Desplegar(ctx, cfg)
	if err != nil {
		return nil, err
	}
	e.Red.Contratos = contratos
	if err := e.guardar(carpeta); err != nil {
		return nil, err
	}
	return &Desplegado{Contratos: contratos, Empresa: e.Empresa, Liquidador: inf.Transacciones[0].Tx, Comprobado: inf.Comprobado}, nil
}

// Unido es lo que dice Unirse: qué puestos ocupan esas carteras, contando desde 1.
type Unido struct {
	Puestos []int `json:"puestos"`
}

// Unirse prepara la carpeta para pagar en una cadena de mentira que ya está en marcha, sin ninguna llave de quien la empezó: firman los puestos que
// ocupan ahora mismo esas carteras, según el contrato, y las comisiones las paga una cuenta nueva.
func Unirse(ctx context.Context, red perfil.Red, carpeta string, carteras []string) (*Unido, error) {
	if len(red.RPC) == 0 {
		return nil, errors.New("red.json no dice cómo se llega a la cadena")
	}
	err := esDeMentira(ctx, red.RPC[0])
	if err != nil {
		return nil, err
	}
	e := &ensayo{Red: red}
	if _, e.Servicio, _, err = llaveNueva(ctx, red.RPC[0]); err != nil {
		return nil, err
	}
	c, err := e.abrir(ctx)
	if err != nil {
		return nil, err
	}
	l, err := c.Asientos(ctx)
	if err != nil {
		return nil, err
	}
	u := new(Unido)
	for _, dir := range carteras {
		k, err := cartera.Abrir(filepath.Join(dir, cartera.Fichero), "")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", dir, err)
		}
		if i := slices.IndexFunc(l[:], func(a cadena.Asiento) bool { return a.Quien == k.Cuenta() }); i >= 0 {
			e.Puestos[i] = hex.EncodeToString(crypto.FromECDSA(k.ClaveCuenta()))
			u.Puestos = append(u.Puestos, i+1)
		}
	}
	if len(u.Puestos) < firmasPublicar {
		return nil, fmt.Errorf("esas carteras ocupan %d puestos y para pagar hacen falta %d", len(u.Puestos), firmasPublicar)
	}
	slices.Sort(u.Puestos)
	return u, errors.Join(e.acabarPendiente(ctx, c), e.guardar(carpeta))
}

// acabarPendiente espera el plazo de veto de unas cuentas ya publicadas y crea sus monedas. Lo puede hacer cualquiera, y hasta entonces el contrato no
// admite otras ni se sabe cuánto se puede crear en la semana siguiente.
func (e *ensayo) acabarPendiente(ctx context.Context, c *cadena.Cliente) error {
	p, err := c.Pendiente(ctx)
	if err != nil || !p.Hay {
		return err
	}
	if err := e.ir(ctx, p.FinVentana+1); err != nil {
		return err
	}
	if c, err = e.abrir(ctx); err == nil {
		_, err = c.Finalizar(ctx)
	}
	return err
}

// Publicado es lo que dice Publicar: cuánto le toca a cada una y la prueba con la que puede cobrarlo cualquiera.
type Publicado struct {
	Epoca  uint32  `json:"epoca"`
	Raiz   string  `json:"raiz"`
	Cobros []Cobro `json:"cobros"`
}

type Cobro struct {
	Cuenta string   `json:"cuenta"`
	Wei    string   `json:"wei"`
	Prueba []string `json:"prueba"`
}

// cobros lee unas cuentas con el lector de la red y saca de ellas lo que hay que pagar.
func (e *ensayo) cobros(texto []byte) (r *libro.Resumen, l []cadena.Cobro, err error) {
	if r, err = libro.LeerResumen(texto); err != nil {
		return nil, nil, err
	}
	if r.Red != e.Red.Contratos.Liquidador || len(r.Pagos) == 0 {
		return nil, nil, errors.New("esas cuentas son de otra cadena o no pagan nada")
	}
	for _, q := range r.Pagos {
		pago, prueba, hay := r.Prueba(q.Cuenta)
		if !hay {
			return nil, nil, fmt.Errorf("no hay prueba para %s", q.Cuenta)
		}
		l = append(l, cadena.Cobro{Pago: pago, Prueba: prueba})
	}
	return r, l, nil
}

// Publicar hace con unas cuentas lo que hacen los nueve puestos: espera a que la semana madure, las publica con seis firmas, espera los
// tres días de veto y crea las monedas. Se quedan en la Caja hasta que se cobran.
func Publicar(ctx context.Context, carpeta string, texto []byte) (*Publicado, error) {
	e, err := leerEnsayo(ctx, carpeta)
	if err != nil {
		return nil, err
	}
	r, l, err := e.cobros(texto)
	if err != nil {
		return nil, err
	}
	c, err := e.abrir(ctx)
	if err != nil {
		return nil, err
	}
	dia := e.Red.Perfil.Dia
	ahora, err := c.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	if madura := e.Red.Contratos.Genesis + (diasEpoca*(int64(r.Epoca)+1)+diasMadurez)*dia; ahora < madura {
		if err := e.ir(ctx, madura); err != nil {
			return nil, err
		}
		ahora = madura
		if c, err = e.abrir(ctx); err != nil {
			return nil, err
		}
	}
	inf := cadena.Informe{Epoca: r.Epoca, U: r.Unidades, Uso: r.Uso, Raiz: r.Raiz(), Datos: r.Datos}
	x, err := c.ResumenInforme(ctx, inf)
	if err != nil {
		return nil, err
	}
	f, err := e.firmar(x)
	if err != nil {
		return nil, err
	}
	if _, err := c.Publicar(ctx, inf, f); err != nil {
		return nil, fmt.Errorf("publicar: %w", err)
	}
	if err := e.ir(ctx, ahora+diasVeto*dia+min(60, dia)); err != nil {
		return nil, err
	}
	if c, err = e.abrir(ctx); err != nil {
		return nil, err
	}
	if _, err := c.Finalizar(ctx); err != nil {
		return nil, fmt.Errorf("finalizar: %w", err)
	}
	p := &Publicado{Epoca: r.Epoca, Raiz: fmt.Sprintf("0x%x", r.Raiz())}
	for _, q := range l {
		x := Cobro{Cuenta: dir(q.Pago.Cuenta), Wei: q.Pago.Nuevas.String(), Prueba: []string{}}
		for _, h := range q.Prueba {
			x.Prueba = append(x.Prueba, fmt.Sprintf("0x%x", h))
		}
		p.Cobros = append(p.Cobros, x)
	}
	return p, nil
}

// Cobrar paga a cada cuenta lo suyo, como hace la red: lo puede enviar cualquiera y siempre cobra la cuenta que está en las cuentas.
func Cobrar(ctx context.Context, carpeta string, texto []byte) (string, error) {
	e, err := leerEnsayo(ctx, carpeta)
	if err != nil {
		return "", err
	}
	_, l, err := e.cobros(texto)
	if err != nil {
		return "", err
	}
	c, err := e.abrir(ctx)
	if err != nil {
		return "", err
	}
	return c.Cobrar(ctx, l)
}

// Cambiado es lo que dice Cambiar.
type Cambiado struct {
	Nombre string `json:"nombre"`
	SHA256 string `json:"sha256"`
	Cuando int64  `json:"cuando"`
}

// Cambiar hace lo que hacen los puestos para que la red use otro modelo: lo anuncian con seis firmas, pasan los siete días de aviso y el
// contrato Registro lo aprueba con el nombre que sigue la red (rv1/vigencia/N). Las monedas no intervienen.
func Cambiar(ctx context.Context, carpeta, nombre string, fichero []byte) (*Cambiado, error) {
	e, err := leerEnsayo(ctx, carpeta)
	if err != nil {
		return nil, err
	}
	c, err := e.abrir(ctx)
	if err != nil {
		return nil, err
	}
	ahora, err := c.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	que, sha, dia := crypto.Keccak256Hash([]byte(nombre)), sha256.Sum256(fichero), e.Red.Perfil.Dia
	a := cadena.Accion{Destino: common.HexToAddress(e.Red.Contratos.Registro), Datos: cadena.DatosDeAprobar(que, sha, "https://ejemplo.invalid/"+nombre),
		Valor: new(big.Int), Sal: crypto.Keccak256Hash([]byte("sal " + nombre)), Caduca: ahora + 2*dia}
	x, err := c.ResumenAccion(ctx, a)
	if err != nil {
		return nil, err
	}
	f, err := e.firmar(x)
	if err != nil {
		return nil, err
	}
	if _, err := c.Programar(ctx, a, f); err != nil {
		return nil, fmt.Errorf("anunciar: %w", err)
	}
	if err := e.ir(ctx, ahora+cadena.DiasAviso*dia+60); err != nil {
		return nil, err
	}
	if c, err = e.abrir(ctx); err != nil {
		return nil, err
	}
	if _, err := c.HacerAccion(ctx, a); err != nil {
		return nil, fmt.Errorf("aprobar: %w", err)
	}
	p, err := c.Aprobado(ctx, que)
	if err != nil {
		return nil, err
	}
	if p.SHA256 != sha || p.Cuando == 0 {
		return nil, errors.New("el Registro no ha apuntado el modelo nuevo")
	}
	return &Cambiado{Nombre: nombre, SHA256: hex.EncodeToString(sha[:]), Cuando: p.Cuando}, nil
}
