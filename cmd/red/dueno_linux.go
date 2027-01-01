package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// marca la deja este programa en la carpeta de datos que crea, o encuentra vacía, una orden con sudo. Dice que lo que haya dentro del administrador lo ha puesto él, y que un servicio se lo puede quedar: la cartera se crea
// antes de poner el servicio.
const marca = ".de-colmena"

// estrenar pone la marca en una carpeta vacía del administrador.
func estrenar(dir string) {
	if i, err := os.Stat(dir); os.Geteuid() != 0 || err != nil || duenoDe(i).Uid != 0 {
		return
	}
	if l, err := os.ReadDir(dir); err != nil || slices.ContainsFunc(l, func(x fs.DirEntry) bool { return !delDisco(x) }) {
		return
	}
	if f, err := os.OpenFile(filepath.Join(dir, marca), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString("Esta carpeta la creó Colmena y es solo para lo suyo: no guardes aquí otras cosas.\n")
		_ = f.Close()
	}
}

// devolverAlDueno deja a nombre del dueño de una carpeta lo que esta orden, con sudo, ha escrito en ella. En un servidor todo es del usuario que lo lleva, y una cartera creada con sudo no la podría abrir. Lo que ya estaba
// no se toca: puede ser de cualquiera.
func devolverAlDueno(dir string, desde time.Time) {
	if dir == "" || os.Geteuid() != 0 {
		return
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer r.Close()
	if i, err := r.Stat("."); err == nil && duenoDe(i).Uid != 0 {
		_ = dar(r, int(duenoDe(i).Uid), int(duenoDe(i).Gid), desde)
	}
}

// libre dice por qué un servicio no se puede quedar con una carpeta. Puede si no existe, si está vacía o si dentro solo hay lo que ha puesto este programa. uid es el usuario de los servicios, y desde, cuándo empezó esta orden.
func libre(datos string, uid int, desde time.Time) error {
	r, err := os.OpenRoot(datos)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		if existeAlgo(datos) && !esCarpeta(datos) {
			return fmt.Errorf("%s no es una carpeta", datos)
		}
		return err
	}
	defer r.Close()
	return sinNadaDeOtros(r, uid, desde)
}

// delDisco dice si es la carpeta que trae un disco recién formateado. No es de nadie, y se queda como está.
func delDisco(x fs.DirEntry) bool { return x.Name() == "lost+found" && x.IsDir() }

func sinNadaDeOtros(r *os.Root, uid int, desde time.Time) error {
	ella, err := r.Stat(".")
	if err != nil {
		return err
	}
	_, sinMarca := r.Lstat(marca)
	suya := int(duenoDe(ella).Uid) == uid
	estrenada := duenoDe(ella).Uid == 0 && sinMarca == nil
	return fs.WalkDir(r.FS(), ".", func(ruta string, x fs.DirEntry, err error) error {
		if ruta == "." {
			return err
		}
		var i fs.FileInfo
		if err == nil {
			i, err = x.Info()
		}
		if errors.Is(err, os.ErrNotExist) { // la puede estar usando un servicio, que borra cosas
			return nil
		} else if err != nil {
			return err
		}
		switch de := duenoDe(i); {
		case delDisco(x) && de.Uid == 0:
			return fs.SkipDir
		case int(de.Uid) == uid && (estrenada || suya), de.Uid == 0 && (estrenada || recien(de, desde)):
			return nil
		}
		que, _, _ := strings.Cut(ruta, "/")
		if !estrenada && sinMarca == nil { // la creó este programa: la han traído de otro ordenador, donde «red» tenía otro número, o una orden con sudo se cortó de golpe
			return fmt.Errorf("%s ya tiene cosas de otro usuario («%s») y no la toco. Si son tuyas, sácalas de ahí. Si todo lo de dentro es de este programa, escribe antes: %s", r.Name(), que, paraCopiar([]string{"sudo", "chown", "-R", "root:root", r.Name()}))
		}
		otra := r.Name() + "-2"
		if ella.Mode().Perm()&1 != 0 { // el servicio puede pasar por ella
			otra = filepath.Join(r.Name(), "red")
		}
		return fmt.Errorf("%s ya tiene cosas de otros («%s») y no la toco. Di con --datos una carpeta vacía, por ejemplo %s", r.Name(), que, otra)
	})
}

// quedarse pone a nombre del usuario de los servicios su carpeta y lo que hay en ella, después de volver a mirar que no haya nada de otros.
func quedarse(datos string, uid, gid int, desde time.Time) error {
	if err := os.Mkdir(datos, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	estrenar(datos)
	r, err := os.OpenRoot(datos)
	if err != nil {
		return err
	}
	defer r.Close()
	if err := sinNadaDeOtros(r, uid, desde); err != nil {
		return err
	}
	if err := dar(r, uid, gid, time.Time{}); err != nil {
		return err
	}
	return r.Chown(".", uid, gid) // la última: si se corta antes, la próxima vez se sabe que es suya
}

// dar pone a nombre de alguien lo que haya del administrador en una carpeta, escrito desde esa hora. No sale de ella ni sigue enlaces, y mira cada cosa ya abierta: la puede estar manejando alguien sin permisos. Tampoco toca
// un fichero que tenga otro nombre en otro sitio.
func dar(r *os.Root, uid, gid int, desde time.Time) error {
	vale := func(i fs.FileInfo, err error) bool {
		return err == nil && duenoDe(i).Uid == 0 && recien(duenoDe(i), desde) && (i.IsDir() || i.Mode().IsRegular() && duenoDe(i).Nlink == 1)
	}
	return fs.WalkDir(r.FS(), ".", func(ruta string, x fs.DirEntry, err error) error {
		if ruta == "." {
			return err
		}
		if err != nil || !vale(x.Info()) {
			return nil
		}
		if delDisco(x) {
			return fs.SkipDir
		}
		f, err := r.OpenFile(ruta, os.O_RDONLY|syscall.O_NONBLOCK, 0)
		if err != nil {
			return nil
		}
		defer f.Close()
		if !vale(f.Stat()) {
			return nil
		}
		return f.Chown(uid, gid)
	})
}

// abrirAjeno abre, como administrador, algo que puede haber puesto ahí cualquiera, y lo mira ya abierto: entre mirarlo y abrirlo lo podrían cambiar. Si se llega por un enlace, lo que señala tiene que ser de quien puso el enlace,
// o poder leerlo cualquiera. Si no, poner un enlace serviría para leer lo que no es suyo. Da también la ruta de verdad.
func abrirAjeno(ruta string) (f *os.File, deVerdad string, err error) {
	f, err = os.OpenFile(ruta, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", fmt.Errorf("no puedo copiar %s: no está, o es un enlace a algo que no existe", ruta)
	} else if err != nil {
		return nil, "", err
	}
	if deVerdad, err = os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd())); err == nil {
		err = seLoPuedenDar(ruta, deVerdad, f)
	}
	if err != nil {
		f.Close()
		return nil, "", err
	}
	return f, deVerdad, nil
}

func seLoPuedenDar(ruta, deVerdad string, f *os.File) error {
	enlaces, lleva, err := enlacesHasta(ruta)
	if err != nil {
		return err
	}
	if lleva != deVerdad {
		return fmt.Errorf("%s ha cambiado mientras la miraba. Repite la orden", ruta)
	}
	i, err := f.Stat()
	if err != nil {
		return err
	}
	for _, e := range enlaces {
		if e.de != 0 && e.de != duenoDe(i).Uid && !loLeeCualquiera(i, deVerdad) {
			return fmt.Errorf("no copio %s: es un enlace a %s, que es de otra persona y no lo puede leer cualquiera. Si tiene que ir, pon ahí una copia en lugar del enlace", e.ruta, deVerdad)
		}
	}
	return nil
}

type salto struct {
	ruta string
	de   uint32
}

// enlacesHasta recorre una ruta paso a paso: da todos los enlaces que hay que seguir, y adónde se llega.
func enlacesHasta(ruta string) (l []salto, lleva string, err error) {
	lleva = "/"
	for quedan := strings.Split(ruta, "/"); len(quedan) > 0; {
		x := quedan[0]
		if quedan = quedan[1:]; x == "" {
			continue
		}
		p := filepath.Join(lleva, x)
		i, err := os.Lstat(p)
		if err != nil {
			return nil, "", err
		}
		if i.Mode()&fs.ModeSymlink == 0 {
			lleva = p
			continue
		}
		a, err := os.Readlink(p)
		if err != nil {
			return nil, "", err
		}
		if l = append(l, salto{p, duenoDe(i).Uid}); len(l) > 40 {
			return nil, "", fmt.Errorf("%s da vueltas de enlace en enlace", ruta)
		}
		if filepath.IsAbs(a) {
			lleva = "/"
		}
		quedan = append(strings.Split(a, "/"), quedan...)
	}
	return l, lleva, nil
}

// loLeeCualquiera mira también las carpetas de encima: en /root hay ficheros abiertos a todos, y no los lee nadie más.
func loLeeCualquiera(i fs.FileInfo, ruta string) bool {
	pasa := func(i fs.FileInfo) bool { return i.Mode().Perm()&0o001 != 0 }
	if i.Mode().Perm()&0o004 == 0 || i.IsDir() && !pasa(i) {
		return false
	}
	for d := filepath.Dir(ruta); ; d = filepath.Dir(d) {
		if x, err := os.Stat(d); err != nil || !pasa(x) {
			return false
		}
		if d == "/" {
			return true
		}
	}
}

func duenoDe(i fs.FileInfo) *syscall.Stat_t { return i.Sys().(*syscall.Stat_t) }

// recien dice si algo se ha escrito desde esa hora. La de los ficheros va unos milisegundos por detrás.
func recien(s *syscall.Stat_t, desde time.Time) bool {
	return !time.Unix(s.Ctim.Unix()).Before(desde.Add(-50 * time.Millisecond))
}
