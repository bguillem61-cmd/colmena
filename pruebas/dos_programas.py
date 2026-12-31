#!/usr/bin/env python3
"""Dos programas distintos a la vez: los servidores se actualizan de uno en uno, con la red en marcha y alguien atacando.

Tres servidores con tres puestos cada uno, siete voluntarios honrados y una persona sola que se inventa ordenadores y, nada más empezar cada turno, gasta con ellos el sitio de la gente nueva
(pruebas/inundar). Los tres empiezan con el programa viejo. Primero se cambia «b», después «c», y «a» sigue con el viejo semanas enteras: seis puestos con uno y tres con otro. Al final se cambia «a».
Cada servidor sigue con los datos que tenía. Tiene que pagarse todo, con las mismas cuentas en los nueve puestos, y rehechas desde cero con dos programas distintos.

SIMULACIÓN en una sola máquina: cadena local (anvil), azar de prueba, IA de mentira y un DIA de seis segundos. Los servidores creen que tienen muy poca memoria, para que los topes se noten con pocos ordenadores.
Hace falta ser administrador: se monta una red aparte, con direcciones inventadas que no salen de aquí, y un /proc/meminfo de mentira que solo ve esta prueba.

  dos_programas.py --viejo PROGRAMA --nuevo PROGRAMA --inundar PROGRAMA [--dir CARPETA] [--conservar] [--larga]
"""
import argparse, fcntl, json, os, pathlib, signal, socket, struct, subprocess, sys, time

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(RAIZ / "pruebas"))
sys.dont_write_bytecode = True
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402

DIA, MEMORIA, PUERTO = 6, 24_000, 8700  # segundos; KB que dicen tener los servidores: caben mil trabajos a la semana; y el puerto de los tres
SITIOS = {"a": "198.18.1.1", "b": "198.18.2.1", "c": "198.18.3.1"}
ATAQUE = ["203.0.113.9", "198.51.100.9", "192.0.2.9", "100.64.7.9"]  # cuatro redes


def aparte(d):
    os.unshare(os.CLONE_NEWNET | os.CLONE_NEWNS)
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    fcntl.ioctl(s, 0x8914, struct.pack("16sH22x", b"lo", 0x49))  # encender lo
    for i, ip in enumerate([*SITIOS.values(), *ATAQUE], 1):
        fcntl.ioctl(s, 0x8916, struct.pack("16sHH4s16x", f"lo:{i}".encode(), socket.AF_INET, 0, socket.inet_aton(ip)))
    subprocess.run(["mount", "--make-rprivate", "/"], check=True)
    f = d / "meminfo"
    f.write_text("".join(f"MemTotal: {MEMORIA} kB\n" if x.startswith("MemTotal") else x for x in open("/proc/meminfo").readlines(True)))
    subprocess.run(["mount", "--bind", f, "/proc/meminfo"], check=True)
    for x in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"):
        os.environ.pop(x, None)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--viejo", required=True)
    ap.add_argument("--nuevo", required=True)
    ap.add_argument("--inundar", required=True)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    ap.add_argument("--larga", action="store_true", help="sigue hasta que se paga la primera semana trabajada con un solo programa: tres minutos más")
    a = ap.parse_args()
    t0 = time.time()
    d = pathlib.Path(a.dir or f"/tmp/dos-programas-{int(t0)}")
    d.mkdir(parents=True)
    aparte(d)
    r.RPC = f"http://127.0.0.1:{PUERTO + 44}"
    r.lanza("anvil", [r.ANVIL, "--port", PUERTO + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    serv, programa, en = {}, dict.fromkeys(SITIOS, a.viejo), {}
    for s, p in {"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items():
        x = r.corre([a.viejo, "claves", "--id", s, "--datos", d / "empresa" / s, "--puestos", p])
        serv[s] = {"url": f"http://{SITIOS[s]}:{PUERTO}", "publicas": json.loads(x.stdout), "pais": "ES"}
        r.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    R, fred = se.red_de_empresa(d, a.viejo, serv, DIA)

    def encender(s):
        en[s] = r.lanza("servidor-" + s, [programa[s], "servidor", "--red", fred, "--datos", d / "empresa" / s, "--escucha", f"{SITIOS[s]}:{PUERTO}", "--ficheros", d / "ficheros"], d)
        r.espera(f"servidor {s}", lambda: r.get(serv[s]["url"] + "/v1/salud") == b"ok", 90)

    def actualizar(s):
        en[s].adrede = True
        r.para(en[s])
        programa[s] = a.nuevo
        encender(s)
        se.hora(f"servidor {s} actualizado, con los datos que tenía", t0)
    for s in SITIOS:
        encender(s)
    r.lanza("arbitro", [a.viejo, "arbitro", "--red", fred, "--datos", d / "empresa/arbitro", "--estado", "20s"], d)
    k = c2.Cadena(R)
    cuentas = se.voluntarios(d, a.viejo, fred)
    v = se.Vista(k, R, cuentas)
    se.hora("los tres servidores con el programa viejo, y siete voluntarios", t0)
    ficha = lambda s: json.loads(r.get(f"{serv[s]['url']}/v1/estado")).get("version", "?")
    r.espera("los voluntarios se apuntan", lambda: v.epoca(time.time()) >= 0, 60)
    time.sleep(4 * DIA)
    ataque = r.lanza("inundar", [a.inundar, "--red", fred, "--ficheros", d / "ficheros", "--ordenadores", 250, "--desde", ",".join(ATAQUE), "--segundos", 1200], d)
    se.hora("empieza el ataque", t0)
    time.sleep(7 * DIA)
    actualizar("b")
    time.sleep(DIA)
    actualizar("c")
    mezcla = v.epoca(time.time()) + 1  # la primera semana entera con seis puestos nuevos y tres viejos
    se.hora(f"desde la semana {mezcla}, seis puestos con el programa nuevo y tres con el viejo", t0)
    otro, l = se.Rehace(a.nuevo, fred), [p["url"] for p in R["puestos"]]

    def mirar(e):
        hay = []
        for u in l:
            hay.append(r.get(f"{u}/v1/epocas/{e}/resumen"))
        iguales = len(set(hay)) == 1
        cobran = sum(k.leer("caja", "cobrada(uint32,address)", e, x) for x in cuentas)
        puntos = [x.decode() for x in hay[0].split(b"\n")[:1]]
        otro.una(e, R["puertas"], l)
        return iguales, cobran, otro.bien(e), puntos

    def esperar(e):
        r.espera(f"se paga la semana {e}", lambda: e in v.pagadas(), 60 * DIA, 1)
        r.espera(f"los nueve puestos enseñan las cuentas de la {e}", lambda: all(r.get(f"{u}/v1/epocas/{e}/resumen") for u in l), 90, 1)
        r.espera("cobran", lambda: sum(k.leer("caja", "cobrada(uint32,address)", e, x) for x in cuentas) >= 6, 60)
    for e in (mezcla, mezcla + 1):
        esperar(e)
        iguales, cobran, bien, linea = mirar(e)
        r.paso(f"semana {e}, con dos programas y el ataque en marcha: se paga, los nueve puestos tienen las mismas cuentas y salen igual desde cero con dos programas",
               iguales and bien and cobran >= 6, "todo", (iguales, cobran, bien, otro.lo_que_falla([e])))
        se.hora(f"semana {e}: cobran {cobran} de 7 voluntarios. {linea}", t0)
    actualizar("a")
    fin = v.epoca(time.time()) + 1 if a.larga else mezcla + 3
    for e in range(mezcla + 2, fin + 1):  # las que se trabajaron con dos programas y se cierran con uno
        esperar(e)
        iguales, cobran, bien, _ = mirar(e)
        r.paso(f"semana {e}: se paga igual", iguales and bien and cobran >= 6, "todo", (iguales, cobran, bien, otro.lo_que_falla([e])))
    antes = [e for e in v.pagadas() if e < mezcla]
    r.paso("las semanas de antes de actualizar también están pagadas", antes == list(range(mezcla)), list(range(mezcla)), antes)
    lineas = [json.loads(x) for x in (d / "inundar.log").read_text().splitlines() if x.startswith("{")]
    entran = lambda desde, hasta: [x["con_seis"] for x in lineas if desde <= (x["turno"] - lineas[0]["turno"]) < hasta]
    r.paso("el ataque ha estado en marcha todo el rato", ataque.poll() is None and len(lineas) > 20 and max(x["apuntados"] for x in lineas) >= 100, "más de 20 turnos con 100 ordenadores o más",
           (ataque.poll(), len(lineas), lineas[-1:]))
    print("  inventados que entran en cada turno:", [x["con_seis"] for x in lineas], flush=True)
    r.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "IA de mentira", "un DIA de seis segundos", "muy poca memoria, de mentira", "las redes de quien ataca son direcciones de esta máquina"])


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
