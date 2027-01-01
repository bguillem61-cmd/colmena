package vigencias

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/sobre"
)

// Bajadas trae ficheros públicos por su sha256. Los pequeños, a la memoria y de varias puertas a la vez. Con los grandes no hay plazo: se corta a quien se para, lo bajado se
// queda en el disco y, si no se acaba, la vez siguiente se sigue por ahí con cualquiera que lo tenga. Todos los que piden lo mismo en este programa esperan a la misma
// bajada, que no se corta porque a uno se le acabe el tiempo.
type Bajadas struct {
	HTTP    *http.Client
	Puertas func() []string
	Dir     string          // carpeta propia, solo para esto; vacía, una de paso que se borra
	Vive    context.Context // lo que dura el programa; nil, lo que dure cada petición
	Espera  time.Duration   // cuánto espera, como mucho, quien pide algo grande: después se le dice por dónde va. 0, lo que dure su ctx

	mu  sync.Mutex
	van map[string]*bajando
}

type bajando struct {
	hecho         chan struct{}
	ruta          string
	err           error
	van, total    atomic.Int64
	deEstosSitios []string
}

const (
	pequeno   = 1 << 20
	plazoPoco = 30 * time.Second // para uno pequeño
	guarda    = 512 << 20        // lo que ocupan como mucho los grandes ya bajados
	guardaDe  = 10 * 24 * time.Hour
	topeLargo = 6 * time.Hour // una bajada que no acaba ni en esto se empieza a mirar otra vez, desde donde iba
)

// ErrBajando: es un fichero grande y todavía no ha llegado entero. Sigue bajándose.
var ErrBajando = errors.New("todavía lo estoy bajando")

type errGrande struct{ bytes int64 }

func (e errGrande) Error() string { return "ese fichero es grande" }

// EnPuertas son las direcciones de un fichero en unas puertas.
func EnPuertas(puertas []string, sha string) (l []string) {
	for _, p := range puertas {
		l = append(l, strings.TrimRight(p, "/")+"/v1/ficheros/"+sha)
	}
	return l
}

// Traer es la forma normal: de las puertas o, si se dice donde, solo de esa dirección. Si ya se tiene no se baja otra vez, pero se mira que siga ahí: quien lo pide antes de
// firmar algo quiere saber que lo puede conseguir cualquiera.
func (b *Bajadas) Traer(ctx context.Context, sha, donde string) ([]byte, error) {
	l := []string{donde}
	if donde == "" {
		l = b.enPuertas(sha)
	}
	if x := b.guardado(sha); x != nil {
		if err := descarga.Esta(ctx, b.HTTP, int64(len(x)), l); err != nil {
			return nil, fmt.Errorf("ese fichero ya no se puede bajar: %w", err)
		}
		return x, nil
	}
	return b.traer(ctx, sha, l)
}

// DeCualquiera lo pide donde se dice y también a todas las puertas: quien lo publicó puede estar lejos, o ya no estar.
func (b *Bajadas) DeCualquiera(ctx context.Context, sha, donde string) ([]byte, error) {
	l := b.enPuertas(sha)
	if donde != "" && !slices.Contains(l, donde) {
		l = append([]string{donde}, l...)
	}
	if x := b.guardado(sha); x != nil {
		return x, nil
	}
	return b.traer(ctx, sha, l)
}

func (b *Bajadas) enPuertas(sha string) []string {
	if b.Puertas == nil {
		return nil
	}
	return EnPuertas(b.Puertas(), sha)
}

func (b *Bajadas) traer(ctx context.Context, sha string, sitios []string) ([]byte, error) {
	sha = strings.ToLower(sha)
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	type dado struct {
		b   []byte
		err error
	}
	poco, mucho, grande := make(chan dado, 1), make(chan dado, 1), make(chan struct{}, 1)
	go func() {
		x, err := deVarios(ctx, b.HTTP, sitios, sha, pequeno, plazoPoco, 4, func() {
			select {
			case grande <- struct{}{}:
			default:
			}
		})
		poco <- dado{x, err}
	}()
	empezado, van := false, 1
	var fallos []error
	for van > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case x := <-poco:
			if van--; x.err == nil {
				return x.b, nil
			}
			var g errGrande
			if !errors.As(x.err, &g) {
				fallos = append(fallos, x.err)
			}
		case <-grande: // alguno dice que ocupa más de lo que se trae así. Puede mentir: se sigue también por lo pequeño
			if empezado {
				continue
			}
			empezado, van = true, van+1
			go func() {
				ruta, err := b.Fichero(ctx, sha, sitios)
				var x []byte
				if err == nil {
					x, err = os.ReadFile(ruta)
				}
				if err == nil && sobre.ID(x) != sha {
					x, err = nil, errOtro
				}
				if b.Dir == "" && ruta != "" {
					os.RemoveAll(filepath.Dir(ruta)) // antes de darlo: una orden suelta acaba en cuanto lo tiene
				}
				mucho <- dado{x, err}
			}()
		case x := <-mucho:
			if van--; x.err == nil {
				return x.b, nil
			}
			if errors.Is(x.err, ErrBajando) {
				return nil, x.err
			}
			fallos = append(fallos, x.err)
		}
	}
	return nil, errors.Join(fallos...)
}

func (b *Bajadas) guardado(sha string) []byte {
	if b.Dir == "" {
		return nil
	}
	ruta := filepath.Join(b.Dir, strings.ToLower(sha))
	x, err := os.ReadFile(ruta)
	if err != nil || sobre.ID(x) != sha {
		return nil
	}
	_ = os.Chtimes(ruta, time.Now(), time.Now())
	return x
}

// Fichero deja uno grande en el disco y dice dónde. Si ya lo está bajando otro, se espera a esa bajada.
func (b *Bajadas) Fichero(ctx context.Context, sha string, sitios []string) (string, error) {
	sha = strings.ToLower(sha)
	if b.Espera > 0 {
		var fin context.CancelFunc
		ctx, fin = context.WithTimeout(ctx, b.Espera)
		defer fin()
	}
	for {
		b.mu.Lock()
		v, ya := b.van[sha]
		if ya = ya && b.Dir != ""; !ya { // sin carpeta, cada uno baja el suyo: lo borra en cuanto lo lee
			v = &bajando{hecho: make(chan struct{}), deEstosSitios: sitios}
			if b.van == nil {
				b.van = map[string]*bajando{}
			}
			b.van[sha] = v
			vive := b.Vive
			if vive == nil {
				vive = ctx
			}
			go b.bajar(vive, sha, sitios, v)
		}
		b.mu.Unlock()
		select {
		case <-v.hecho:
		case <-ctx.Done():
			return "", fmt.Errorf("%w: van %s de %s", ErrBajando, descarga.Tamano(v.van.Load()), descarga.Tamano(v.total.Load()))
		}
		if v.err == nil || !ya || slices.Equal(v.deEstosSitios, sitios) {
			return v.ruta, v.err
		}
		// Lo buscaba otro en otros sitios y no lo ha encontrado: ahora, en estos.
	}
}

// Va dice por dónde va lo que se está bajando. Si no se está bajando, ceros.
func (b *Bajadas) Va(sha string) (hechos, total int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if v := b.van[strings.ToLower(sha)]; v != nil {
		return v.van.Load(), v.total.Load()
	}
	return 0, 0
}

func (b *Bajadas) bajar(ctx context.Context, sha string, sitios []string, v *bajando) {
	defer func() {
		b.mu.Lock()
		delete(b.van, sha)
		b.mu.Unlock()
		close(v.hecho)
	}()
	quien := ctx // el de quien lo pidió: el de abajo se acaba al volver de aquí, y todavía no lo ha leído nadie
	ctx, fin := context.WithTimeout(ctx, topeLargo)
	defer fin()
	dir := b.Dir
	if dir == "" {
		if dir, v.err = os.MkdirTemp("", "bajada-"); v.err != nil {
			return
		}
		context.AfterFunc(quien, func() { os.RemoveAll(dir) }) // si lo deja sin leerlo
	}
	v.ruta, v.err = descarga.PorSha(ctx, b.HTTP, dir, sha, sha, maxFichero, sitios, func(hechos, total int64) {
		v.van.Store(hechos)
		v.total.Store(total)
	})
	if b.Dir != "" {
		b.limpiar(sha)
	}
}

// limpiar borra lo que hace mucho que no pide nadie, y lo más viejo si entre todos ocupan demasiado. menos no se toca.
func (b *Bajadas) limpiar(menos string) {
	l, _ := os.ReadDir(b.Dir)
	var is []fs.FileInfo
	ocupan := int64(0)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range l {
		sha, _, _ := strings.Cut(x.Name(), ".")
		if _, van := b.van[sha]; van || sha == menos {
			continue
		}
		if i, err := x.Info(); err == nil && !i.IsDir() {
			is, ocupan = append(is, i), ocupan+i.Size()
		}
	}
	slices.SortFunc(is, func(a, b fs.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, i := range is {
		if ocupan > guarda || time.Since(i.ModTime()) > guardaDe {
			ocupan -= i.Size()
			_ = os.Remove(filepath.Join(b.Dir, i.Name()))
		}
	}
}
