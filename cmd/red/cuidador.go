package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"colmena/interno/claves"
	"colmena/interno/cuidador"
)

func init() {
	ordenes["cuidador"] = orden{"mantiene al día un servidor del proyecto con órdenes firmadas", correrCuidador}
	ordenes["espera"] = orden{"servidor recién encendido: enseña sus direcciones públicas", correrEspera}
	ordenes["claves"] = orden{"crea las claves de un servidor en su carpeta y enseña solo las públicas", correrClaves}
	ordenes["firmar-orden"] = orden{"firma una orden para los servidores (uso interno)", correrFirmarOrden}
}

func correrCuidador(ctx context.Context, args []string) error {
	fs := opciones("cuidador")
	conf := fs.String("config", "/etc/red/cuidador.json", "fichero de configuración")
	unaVez := fs.Bool("una-vez", false, "mira una sola vez y termina")
	if err := leer(fs, args); err != nil {
		return err
	}
	b, err := os.ReadFile(*conf)
	if err != nil {
		return err
	}
	var c cuidador.Config
	if err := json.Unmarshal(b, &c); err != nil {
		return fmt.Errorf("%s: %w", *conf, err)
	}
	q := cuidador.Nuevo(c)
	if *unaVez {
		m, err := q.Mirar(ctx)
		if err == nil {
			fmt.Println(m)
		}
		return err
	}
	return q.Correr(ctx)
}

func correrEspera(ctx context.Context, args []string) error {
	fs := opciones("espera")
	var m maquina
	m.opciones(fs)
	datos := fs.String("datos", "/var/lib/red", "carpeta de datos")
	puestos := fs.String("puestos", "", "números de silla de esta máquina, separados por comas")
	nombres := fs.String("nombres", "", "nombres para el certificado; vacío = el de su dirección; ninguno = solo contesta en --local")
	local := fs.String("local", "127.0.0.1:8088", "dirección local de salud")
	if err := leer(fs, args); err != nil {
		return err
	}
	if m.id == "" || m.ficheroCodigo == "" {
		return malUso("faltan --id y --codigo")
	}
	ns, err := sillas(*puestos)
	if err != nil {
		return err
	}
	k, copia, err := m.abrir(*datos, ns, func(s string, err error) { log.Print(s, ": ", err) })
	if err != nil {
		return err
	}
	h := cuidador.RutasEspera(m.id, m.codigo, *datos, k, copia)
	sl := &http.Server{Addr: *local, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go sl.ListenAndServe()
	defer sl.Close()
	if *nombres == "ninguno" {
		log.Printf("servidor %s en espera, solo en %s", m.id, *local)
		<-ctx.Done()
		return nil
	}
	var nom []string
	if *nombres != "" {
		nom = strings.Split(*nombres, ",")
	} else {
		ip, err := cuidador.IPPublica()
		if err != nil {
			return err
		}
		nom = cuidador.NombresIP(ip)
	}
	l, err := cuidador.Certificados(ctx, *datos+"/certificados", nom)
	if err != nil {
		return err
	}
	log.Printf("servidor %s en espera: %s", m.id, strings.Join(nom, ", "))
	s := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: time.Minute}
	go func() { <-ctx.Done(); s.Close() }()
	if err := s.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// sillas lee "0,3,6".
func sillas(s string) ([]int, error) {
	var ns []int
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x == "" {
			continue
		}
		n, err := strconv.Atoi(x)
		if err != nil || n < 0 || n > 8 {
			return nil, malUso("silla no válida: %s", x)
		}
		ns = append(ns, n)
	}
	return ns, nil
}

func correrClaves(_ context.Context, args []string) error {
	fs := opciones("claves")
	id := fs.String("id", "local", "nombre del servidor")
	datos := fs.String("datos", "", "carpeta de datos")
	puestos := fs.String("puestos", "", "números de silla de esta máquina, separados por comas")
	if err := leer(fs, args); err != nil {
		return err
	}
	if *datos == "" {
		return malUso("falta --datos")
	}
	ns, err := sillas(*puestos)
	if err != nil {
		return err
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	k, err := claves.AbrirOCrear(dir, ns)
	if err != nil {
		return err
	}
	b, _ := json.MarshalIndent(k.Publicas(*id), "", " ")
	fmt.Println(string(b))
	return nil
}

// correrFirmarOrden crea claves de publicación, firma órdenes y dice si los servidores las aceptarían. La clave
// privada nunca se escribe por pantalla.
func correrFirmarOrden(_ context.Context, args []string) error {
	fs := opciones("firmar-orden")
	comprobar := fs.String("comprobar", "", "orden firmada: no firma nada, solo dice si la aceptarían los servidores con las claves de --config")
	conf := fs.String("config", "", "con --comprobar: fichero con las claves públicas (cuidador.json o servidores.json)")
	crear := fs.String("crear", "", "crea una clave nueva en este fichero y enseña solo la parte pública")
	clave := fs.String("clave", "", "fichero con la clave privada")
	nombre := fs.String("nombre", "K1", "nombre de la clave")
	entrada := fs.String("orden", "", "orden sin firmar (JSON) o ya firmada por otra clave")
	salida := fs.String("salida", "", "fichero de salida")
	if err := leer(fs, args); err != nil {
		return err
	}
	if *comprobar != "" {
		return comprobarOrden(*comprobar, *conf)
	}
	if *crear != "" {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		h, err := os.OpenFile(*crear, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		if _, err := h.WriteString(hex.EncodeToString(priv.Seed())); err != nil {
			return err
		}
		if err := h.Close(); err != nil {
			return err
		}
		fmt.Println(hex.EncodeToString(pub))
		return nil
	}
	if *clave == "" || *entrada == "" || *salida == "" {
		return malUso("faltan --clave, --orden y --salida")
	}
	sb, err := os.ReadFile(*clave)
	if err != nil {
		return err
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(sb)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("la clave privada no es válida")
	}
	b, err := os.ReadFile(*entrada)
	if err != nil {
		return err
	}
	var of cuidador.OrdenFirmada
	cuerpo := b
	if json.Unmarshal(b, &of) == nil && of.Cuerpo != "" {
		if cuerpo, err = decodificar(of.Cuerpo); err != nil {
			return err
		}
	} else {
		var o cuidador.Orden
		if err := json.Unmarshal(b, &o); err != nil || o.V != 1 || o.Num <= 0 || o.Caduca <= time.Now().Unix() {
			return errors.New("la orden está incompleta o caducada")
		}
	}
	of = cuidador.Firmar(*nombre, ed25519.NewKeyFromSeed(seed), of, cuerpo)
	r, _ := json.MarshalIndent(of, "", " ")
	return os.WriteFile(*salida, append(r, '\n'), 0o644)
}

// comprobarOrden hace lo mismo que un servidor antes de obedecer, y además lo que hará cuando pasen los primeros
// días y ya hagan falta dos firmas.
func comprobarOrden(ruta, conf string) error {
	if conf == "" {
		return malUso("falta --config, con las claves públicas")
	}
	var c cuidador.Config
	b, err := os.ReadFile(conf)
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", conf, err)
	}
	if b, err = os.ReadFile(ruta); err != nil {
		return err
	}
	o, err := cuidador.Comprobar(b, c.Llaves, 0, time.Now())
	if err != nil {
		return fmt.Errorf("los servidores no la aceptarían: %w", err)
	}
	c.Llaves.SoloHasta = 0
	if _, err := cuidador.Comprobar(b, c.Llaves, 0, time.Now()); err != nil {
		fmt.Printf("Orden %d: vale hoy, pero no cuando hagan falta dos firmas (%v).\n", o.Num, err)
		return nil
	}
	fmt.Printf("Orden %d: bien firmada, también para cuando hacen falta dos firmas.\n", o.Num)
	return nil
}
