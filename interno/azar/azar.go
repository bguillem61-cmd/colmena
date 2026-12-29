// Paquete azar: azar público de drand (red quicknet, una ronda cada 3 s).
//
// Cada ronda se pide por número, nunca "la última", y su firma se comprueba siempre.
// Si drand no responde, no hay azar: nunca se sustituye por otro más débil.
package azar

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	bls "github.com/consensys/gnark-crypto/ecc/bls12-381"
)

const (
	Genesis    = 1692803367
	Periodo    = 3
	CadenaHash = "52db9ba70e0cc0f6eaf7803dd07447a1f5477735fd3f661792ba94600c84e971"
	clavePub   = "83cf0f2896adee7eb8b5f01fcad3912212c437e0073e911fb90022d3e760183c8c4b450b6a0a6c3ac6a5776a2d1064510d1fec758c921cc22b0e17e63aaf4bcb5ed66304de9cf809bd274ca73bab4af5a6e9c76a4bc09e76eae8991ef5ece45a"
	dst        = "BLS_SIG_BLS12381G1_XMD:SHA-256_SSWU_RO_NUL_"
)

// Fuentes por orden. Todas dan el mismo valor o su firma no es válida.
var Fuentes = []string{
	"https://api.drand.sh/" + CadenaHash + "/public/%d",
	"https://drand.cloudflare.com/" + CadenaHash + "/public/%d",
	"https://api3.drand.sh/" + CadenaHash + "/public/%d",
}

// Ronda en un instante (segundos unix). La ronda 1 sale en Genesis.
func Ronda(unix int64) uint64 {
	if unix < Genesis {
		return 0
	}
	return uint64((unix-Genesis)/Periodo) + 1
}

// Instante unix en que se publica una ronda.
func Instante(ronda uint64) int64 { return Genesis + int64(ronda-1)*Periodo }

// Comprobar valida la firma BLS y devuelve el azar = sha256(firma).
func Comprobar(ronda uint64, firma []byte) ([32]byte, error) {
	var cero [32]byte
	if len(firma) != 48 {
		return cero, errors.New("firma de drand con longitud incorrecta")
	}
	var sig bls.G1Affine
	if _, err := sig.SetBytes(firma); err != nil {
		return cero, fmt.Errorf("firma de drand no válida: %w", err)
	}
	pk, err := publica()
	if err != nil {
		return cero, err
	}
	var r [8]byte
	binary.BigEndian.PutUint64(r[:], ronda)
	m := sha256.Sum256(r[:])
	h, err := bls.HashToG1(m[:], []byte(dst))
	if err != nil {
		return cero, err
	}
	var neg bls.G1Affine
	neg.Neg(&sig)
	_, _, _, g2 := bls.Generators()
	ok, err := bls.PairingCheck([]bls.G1Affine{neg, h}, []bls.G2Affine{g2, pk})
	if err != nil || !ok {
		return cero, errors.New("la firma de drand no corresponde a esa ronda")
	}
	return sha256.Sum256(firma), nil
}

var (
	unaVez sync.Once
	pkG2   bls.G2Affine
	errPk  error
)

func publica() (bls.G2Affine, error) {
	unaVez.Do(func() {
		b, err := hex.DecodeString(clavePub)
		if err != nil {
			errPk = err
			return
		}
		_, errPk = pkG2.SetBytes(b)
	})
	return pkG2, errPk
}

// Valor es una ronda comprobada.
type Valor struct {
	Ronda uint64
	Firma []byte
	Azar  [32]byte
}

// Fuente da azar por número de ronda. Hay una real y otra de pruebas.
type Fuente interface {
	Pedir(ctx context.Context, ronda uint64) (Valor, error)
}

// Drand es la fuente real, con memoria de rondas ya comprobadas.
type Drand struct {
	HTTP    *http.Client
	URLs    []string
	Ahora   func() time.Time // hora de la red; nil = la de este ordenador, que puede ir mal
	mu      sync.Mutex
	memoria map[uint64]Valor
}

func Nuevo() *Drand {
	t := http.DefaultTransport.(*http.Transport).Clone()
	return &Drand{HTTP: &http.Client{Timeout: 6 * time.Second, Transport: t}, URLs: Fuentes, memoria: map[uint64]Valor{}}
}

// Pedir espera a que la ronda exista y la pide a varias fuentes hasta que una sea válida.
func (d *Drand) Pedir(ctx context.Context, ronda uint64) (Valor, error) {
	if ronda == 0 {
		return Valor{}, errors.New("ronda 0")
	}
	d.mu.Lock()
	if v, ok := d.memoria[ronda]; ok {
		d.mu.Unlock()
		return v, nil
	}
	d.mu.Unlock()
	if err := d.esperar(ctx, time.Unix(Instante(ronda), 0)); err != nil {
		return Valor{}, err
	}
	var ultimo error
	for vuelta := 0; vuelta < 4; vuelta++ {
		for _, u := range d.URLs {
			v, err := d.uno(ctx, u, ronda)
			if err == nil {
				d.mu.Lock()
				if len(d.memoria) > 5000 {
					d.memoria = map[uint64]Valor{}
				}
				d.memoria[ronda] = v
				d.mu.Unlock()
				return v, nil
			}
			ultimo = err
			if ctx.Err() != nil {
				return Valor{}, ctx.Err()
			}
		}
		select {
		case <-ctx.Done():
			return Valor{}, ctx.Err()
		case <-time.After(700 * time.Millisecond):
		}
	}
	return Valor{}, fmt.Errorf("sin azar público para la ronda %d: %w", ronda, ultimo)
}

// esperar hasta un instante, y un poco más para que las fuentes lo tengan. Mira la hora cada segundo: si la
// corrigen mientras tanto, no se queda esperando a un instante que ya ha pasado.
func (d *Drand) esperar(ctx context.Context, t time.Time) error {
	ahora := d.Ahora
	if ahora == nil {
		ahora = time.Now
	}
	const margen = 300 * time.Millisecond
	falta := t.Sub(ahora())
	if falta <= 0 {
		return ctx.Err()
	}
	for falta += margen; falta > 0; falta = t.Add(margen).Sub(ahora()) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(falta, time.Second)):
		}
	}
	return nil
}

func (d *Drand) uno(ctx context.Context, plantilla string, ronda uint64) (Valor, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf(plantilla, ronda), nil)
	if err != nil {
		return Valor{}, err
	}
	resp, err := d.HTTP.Do(req)
	if err != nil {
		return Valor{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Valor{}, fmt.Errorf("drand respondió %d", resp.StatusCode)
	}
	var j struct {
		Round     uint64 `json:"round"`
		Signature string `json:"signature"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&j); err != nil {
		return Valor{}, err
	}
	if j.Round != ronda {
		return Valor{}, fmt.Errorf("drand devolvió la ronda %d en vez de la %d", j.Round, ronda)
	}
	f, err := hex.DecodeString(j.Signature)
	if err != nil {
		return Valor{}, err
	}
	a, err := Comprobar(ronda, f)
	if err != nil {
		return Valor{}, err
	}
	return Valor{Ronda: ronda, Firma: f, Azar: a}, nil
}
