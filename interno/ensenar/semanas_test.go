package ensenar

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/aspirantes"
)

// programaDePega hace de los programas de Python con los que se abre y se lleva una carrera: avanza un paso cada poco, y acaba un segundo antes que su semana.
const programaDePega = `#!/usr/bin/env python3
import hashlib, json, os, struct, sys, threading, time, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
a = sys.argv[sys.argv.index("-m") + 1:]
op = {k: a[i + 1] for i, k in enumerate(a[:-1]) if k.startswith("--")}
def sabe(d, n):
    c = os.path.join(d, "copias", f"paso-{n:05d}", "anadido")
    os.makedirs(c, exist_ok=True)
    cab = b'{"a.lora_A.weight":{"dtype":"F32","shape":[2,2],"data_offsets":[0,16]}}'
    cab += b" " * (-len(cab) % 8)
    open(os.path.join(c, "adapter_model.safetensors"), "wb").write(struct.pack("<Q", len(cab)) + cab + struct.pack("<4f", n, n, n, n))
if a[0] in ("enjambre.niveles", "banco.gimnasio"):
    if "--tope" in op and os.path.exists("cuelga"):  # las dos primeras veces no se acaban de fabricar
        n = os.path.getsize("cuelga")
        open("cuelga", "a").write("x")
        time.sleep(1.5)
        if n < 2:
            sys.exit(print("los ejercicios no se acaban de fabricar: iba por string_manipulation, nivel 10, el 1327", file=sys.stderr) or 3)
    open(op["--salida"], "w").write("{}")
elif a[1] == "crear":
    c = {"nombre": op["--nombre"], "aspirante": op["--aspirante"], "manifiesto": "1" * 64, "banco": "2" * 64, "ajustes": {"formato": "q4", "respuestas": 8, "max_fichas": 8}, "relevo": json.loads(op["--relevo"])}
    c["relevo"]["desde"] = int(time.time() * 1000)
    if "--sigue-a" in op:
        c |= {"sigue_a": op["--sigue-a"], "huella": op["--huella"], "parte_de": "3" * 64}
    c["id"] = hashlib.sha256(json.dumps(c, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode()).hexdigest()
    os.makedirs(op["--carpeta"])
    json.dump(c, open(os.path.join(op["--carpeta"], "mesa.json"), "w"))
else:
    d = op["--carpeta"]
    f = os.path.join(d, "mesa.json")
    if not os.path.exists(f):
        for u in op["--de"].split(","):
            try:
                b = urllib.request.urlopen(u + "/config", timeout=2).read()
                if json.loads(b)["id"] == op["--carrera"]:
                    os.makedirs(d, exist_ok=True)
                    open(f, "wb").write(b)
                    break
            except OSError:
                pass
    c, e = json.load(open(f)), {"paso": 0, "fin": False}
    if os.path.exists(os.path.join(d, "estado.json")):
        e = json.load(open(os.path.join(d, "estado.json")))
    def avanza():
        while not e["fin"]:
            time.sleep(0.2)
            e["fin"] = time.time() * 1000 > c["relevo"]["hasta"] - 1000
            sabe(d, e["paso"] + 1)
            e.update(paso=e["paso"] + 1, huella=hashlib.sha256(b"%d" % e["paso"]).hexdigest())
            json.dump(e, open(os.path.join(d, "estado.tmp"), "w"))
            os.replace(os.path.join(d, "estado.tmp"), os.path.join(d, "estado.json"))
    class W(BaseHTTPRequestHandler):
        def log_message(self, *_): pass
        def do_GET(self):
            r = {"/config": c, "/estado": e | {"equipos": {}}}.get(self.path.split("?")[0])
            b = json.dumps(r).encode()
            self.send_response(200 if r else 404); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
    ThreadingHTTPServer.allow_reuse_address = True
    s = ThreadingHTTPServer(("127.0.0.1", int(op["--puerto"])), W)
    threading.Thread(target=avanza, daemon=True).start()
    s.serve_forever()
`

type cuentaDePega string

func (c cuentaDePega) Cuenta() string                     { return string(c) }
func (c cuentaDePega) FirmarTexto(string) (string, error) { return "0x", nil }

// Quien abre la carrera de una aspirante espera a que empiece la red y abre la de cada semana, que sigue a la anterior. Quien la copia no abre ninguna mientras aquel esté; cuando se va, la siguiente la abre él. Y
// si el primero vuelve, sigue la que hay en vez de abrir otra.
func TestLaDeUnaAspiranteSeAbreCadaSemana(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fuera de Linux no se lanza ninguna mesa")
	}
	busqueda, latido := cadaBusqueda, latidoMesa
	cadaBusqueda, latidoMesa = 300*time.Millisecond, 200*time.Millisecond
	defer func() { cadaBusqueda, latidoMesa = busqueda, latido }()
	d := t.TempDir()
	python := filepath.Join(d, "python")
	if err := os.WriteFile(python, []byte(programaDePega), 0o700); err != nil {
		t.Fatal(err)
	}
	const dura = 12
	a, genesis := aspirantes.Dentro()[1], time.Now().Unix()+3
	semana := Semana{Genesis: genesis, Dura: dura}
	puertos, urls := [2]int{}, []string{}
	for i := range puertos {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		puertos[i] = l.Addr().(*net.TCPAddr).Port
		urls = append(urls, fmt.Sprintf("http://127.0.0.1:%d", puertos[i]))
		l.Close()
	}
	var ojo sync.Mutex
	var dicho [2][]string
	pone := func(i int, soloSigue bool) (quita func()) {
		c := ConfigMesa{Datos: filepath.Join(d, fmt.Sprint(i)), Firmante: cuentaDePega(fmt.Sprintf("0x%040d", i+1)), URL: urls[i], Puerto: puertos[i], CadaSemana: true, SoloSigue: soloSigue, Prueba: &Prueba{Python: python, Codigo: d, Disco: 1},
			Buscador: &Buscador{Local: true, Todas: true, Fijas: urls, Cual: func() Ensenada { return Ensenada{Aspirante: a.ID()} }, Paga: func(Mesa) string { return "" },
				Vive: func(m Mesa) bool { return semana.Vive(m.Desde/1000, time.Now().Unix()) }},
			Serie: &DeSerie{Aspirante: &a, Semana: semana, Fichas: [][]byte{[]byte(a.Manifiesto)}, Azar: func(context.Context) (uint64, []byte, error) { return 77, make([]byte, 32), nil }},
			Dice:  func(s string) { ojo.Lock(); defer ojo.Unlock(); dicho[i] = append(dicho[i], s) }}
		ctx, cancela := context.WithCancel(t.Context())
		fin := make(chan struct{})
		go func() { defer close(fin); _ = LlevarMesa(ctx, c) }()
		return func() { cancela(); <-fin }
	}
	// la que llevan los dos en la mitad de una semana
	llevan := func(semana int64, quienes ...int) (r []Mesa) {
		t.Helper()
		time.Sleep(time.Until(time.Unix(genesis+semana*dura+dura/2+2, 0)))
		for _, i := range quienes {
			m, err := estaMesa(t.Context(), urls[i])
			if err != nil {
				ojo.Lock()
				defer ojo.Unlock()
				t.Fatalf("semana %d: la mesa %d no contesta: %v\n%s", semana, i, err, strings.Join(dicho[i], "\n"))
			}
			r = append(r, m)
		}
		return r
	}
	quita0, quita1 := pone(0, false), pone(1, true)
	defer func() { quita1() }()
	cero := llevan(0, 0, 1)
	if cero[0].Carrera != cero[1].Carrera || cero[0].Primera != cuentaDePega("0x"+strings.Repeat("0", 39)+"1").Cuenta() || cero[0].SigueA != "" || cero[0].Desde < 1000*genesis {
		t.Fatalf("semana 0: %+v", cero)
	}
	una := llevan(1, 0, 1)
	if una[0].Carrera != una[1].Carrera || una[0].Primera != cero[0].Primera || una[0].SigueA != cero[0].Carrera {
		t.Fatalf("la semana 1 no la abre el mismo, o no sigue a la anterior: %+v", una)
	}
	quita0()
	dos := llevan(2, 1)
	if dos[0].Primera != cuentaDePega("0x"+strings.Repeat("0", 39)+"2").Cuenta() || dos[0].SigueA != una[0].Carrera {
		t.Fatalf("quien la abría se ha ido, y la semana 2 no la abre quien la copiaba, o no sigue a la anterior: %+v", dos)
	}
	quita0 = pone(0, false)
	defer func() { quita0() }()
	for plazo := time.Now().Add(3 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if m, err := estaMesa(t.Context(), urls[0]); err == nil && m.Carrera == dos[0].Carrera {
			break
		} else if err == nil || time.Now().After(plazo) {
			t.Fatalf("al volver no sigue la que hay: %+v %v", m, err)
		}
	}
	ojo.Lock()
	defer ojo.Unlock()
	if x := strings.Join(dicho[0], "\n"); !strings.Contains(x, "Espero hasta entonces") {
		t.Errorf("no ha esperado a que empezara la red:\n%s", x)
	}
	var m struct{ Aspirante string }
	if b, err := os.ReadFile(filepath.Join(CarpetaMesas(filepath.Join(d, "1")), carpetaPropia, "mesa.json")); err != nil || json.Unmarshal(b, &m) != nil || m.Aspirante != a.ID() {
		t.Error(m, err)
	}
}

// Pasó en una red de verdad: los ejercicios de una semana no se acababan nunca de fabricar, y la mesa no abría la carrera nueva ni daba la anterior. Ahora prueba con otros, dice cuál era el que no acababa, y
// mientras sigue dando lo que se aprendió en la de antes.
func TestSiNoSeAcabanDeFabricarPruebaConOtrosYDaLaDeAntes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fuera de Linux no se lanza ninguna mesa")
	}
	busqueda, latido, ronda := cadaBusqueda, latidoMesa, esperaOtraRonda
	cadaBusqueda, latidoMesa, esperaOtraRonda = 300*time.Millisecond, 200*time.Millisecond, 100*time.Millisecond
	defer func() { cadaBusqueda, latidoMesa, esperaOtraRonda = busqueda, latido, ronda }()
	d := t.TempDir()
	python := filepath.Join(d, "python")
	if err := os.WriteFile(python, []byte(programaDePega), 0o700); err != nil {
		t.Fatal(err)
	}
	const dura = 14
	a, genesis := aspirantes.Dentro()[1], time.Now().Unix()+1
	semana := Semana{Genesis: genesis, Dura: dura}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	puerto := l.Addr().(*net.TCPAddr).Port
	l.Close()
	u := fmt.Sprintf("http://127.0.0.1:%d", puerto)
	var ojo sync.Mutex
	var dicho strings.Builder
	c := ConfigMesa{Datos: filepath.Join(d, "datos"), Firmante: cuentaDePega("0x" + strings.Repeat("1", 40)), URL: u, Puerto: puerto, CadaSemana: true, Prueba: &Prueba{Python: python, Codigo: d, Disco: 1},
		Buscador: &Buscador{Local: true, Todas: true, Fijas: []string{u}, Cual: func() Ensenada { return Ensenada{Aspirante: a.ID()} }, Paga: func(Mesa) string { return "" },
			Vive: func(m Mesa) bool { return semana.Vive(m.Desde/1000, time.Now().Unix()) }},
		Serie: &DeSerie{Aspirante: &a, Semana: semana, Fichas: [][]byte{[]byte(a.Manifiesto)}, Azar: func(context.Context) (uint64, []byte, error) { return 77, make([]byte, 32), nil }},
		Dice:  func(s string) { ojo.Lock(); defer ojo.Unlock(); fmt.Fprintln(&dicho, s) }}
	ctx, cancela := context.WithCancel(t.Context())
	fin := make(chan struct{})
	go func() { defer close(fin); _ = LlevarMesa(ctx, c) }()
	defer func() { cancela(); <-fin }()
	pide := func(ruta string) (int, string) {
		r, err := http.Get(u + ruta)
		if err != nil {
			return 0, ""
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, string(b)
	}
	time.Sleep(time.Until(time.Unix(genesis+dura/2, 0)))
	cero, err := estaMesa(t.Context(), u)
	if err != nil {
		t.Fatal(err, dicho.String())
	}
	if err := os.WriteFile(filepath.Join(d, "cuelga"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	veces := func() int64 {
		i, err := os.Stat(filepath.Join(d, "cuelga"))
		if err != nil {
			return 0
		}
		return i.Size()
	}
	for plazo := time.Now().Add(2 * dura * time.Second); veces() < 1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(plazo) {
			t.Fatal("no llega a fabricar los de la semana siguiente", dicho.String())
		}
	}
	// Se están fabricando los que no acaban.
	p := cero.Paso
	if cod, b := pide("/fichero?ruta=" + copiaDe(p) + "&c=" + cero.Carrera); cod != 200 || len(b) < 16 {
		t.Errorf("mientras abre la nueva no da lo que se aprendió en la de antes: %d %q", cod, b)
	}
	if cod, b := pide("/config"); cod != 200 || !strings.Contains(b, cero.Carrera) {
		t.Errorf("ni dice cuál era: %d %.200s", cod, b)
	}
	for _, mala := range []string{"/fichero?ruta=../../secreto", "/fichero?ruta=estado.json", "/fichero?ruta=" + copiaDe(p) + "&c=" + strings.Repeat("0", 64), "/estado", "/huecos"} {
		if cod, b := pide(mala); cod == 200 {
			t.Errorf("da %s: %q", mala, b)
		}
	}
	for plazo := time.Now().Add(dura * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if m, err := estaMesa(t.Context(), u); err == nil && m.Carrera != cero.Carrera {
			if m.SigueA != cero.Carrera {
				t.Errorf("la nueva no sigue a la de antes: %+v", m)
			}
			break
		} else if time.Now().After(plazo) {
			t.Fatal("no abre la nueva con otros ejercicios", dicho.String())
		}
	}
	ojo.Lock()
	defer ojo.Unlock()
	if x := dicho.String(); veces() != 3 || !strings.Contains(x, "iba por string_manipulation, nivel 10, el 1327") {
		t.Errorf("fabrica %d veces, y dice:\n%s", veces(), x)
	}
}

// De las carreras que hay guardadas se parte de la última en la que se aprendió algo. Una que se quedó sin nadie en los primeros pasos no sirve para eso, pero sí dice que esta mesa copiaba a esa IA.
func TestDeCualSeSigue(t *testing.T) {
	a := aspirantes.Dentro()[1]
	c := ConfigMesa{Datos: t.TempDir(), Buscador: &Buscador{Paga: func(m Mesa) string {
		if m.Aspirante != a.ID() {
			return "es de otra IA"
		}
		return ""
	}}, Serie: &DeSerie{Aspirante: &a, Semana: Semana{Genesis: 1, Dura: 7}}}
	if m, p := c.laDeAntes(); m.Carrera != "" || p != nil {
		t.Fatal("sin ninguna guardada", m, p)
	}
	de := func(nombre, asp string, desde int64, paso int) mesaDePega {
		return mesaDePega{nombre: nombre, aspirante: asp, manifiesto: conocido, formato: "q4", abierta: true, desde: desde, paso: paso}
	}
	buena, sinNada, perdida, otra := de("buena", a.ID(), 1000, 30), de("sin nada", a.ID(), 2000, 0), de("perdida", a.ID(), 3000, 2), de("de otra", "", 9000, 90)
	guardarCarrera(t, c.Datos, "1", buena, 0, 15, 30)
	guardarCarrera(t, c.Datos, "2", sinNada, 0)
	guardarCarrera(t, c.Datos, "3", perdida, 0, 1)
	guardarCarrera(t, c.Datos, "4", otra, 90)
	c.Buscador.Descartar(perdida.id())
	m, p := c.laDeAntes()
	if m.Carrera != perdida.id() || p == nil || p.Carrera != buena.id() || p.Paso != 30 {
		t.Errorf("la última es %s, y se sigue de %+v", m.Nombre, p)
	}
	// Al empezar otra se hace sitio, y las de otra IA no se tocan.
	c.hacerSitio("")
	for f, queda := range map[string]bool{"1/copias/paso-00015": false, "1/copias/paso-00030": true, "1/apuntes.jsonl": true, "1/aportes": false, "4/aportes": true} {
		if existeFichero(filepath.Join(CarpetaMesas(c.Datos), f)) != queda {
			t.Errorf("%s: queda %v", f, !queda)
		}
	}
}
