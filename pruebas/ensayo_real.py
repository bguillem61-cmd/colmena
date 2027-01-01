#!/usr/bin/env python3
"""Prueba cerrada de la moneda en la cadena de verdad, con carteras solo nuestras y muy poco dinero.

Crea en Arbitrum One la moneda «PRUEBA CERRADA SIN VALOR», que nace cerrada como la definitiva y lleva los mismos contratos, y le
hace todo lo que le pasará a la de verdad: trabajar, cobrar, gastar, abrirla y enviarla. Cada paso se comprueba leyendo la cadena.

  ensayo_real.py --simulacion [--dir D]                       lo mismo, entero, contra una cadena de este ordenador. No cuesta nada
  ensayo_real.py --de-verdad --paga FICHERO --dir D [--si]    sin --si dice cuánto costaría y no gasta nada
  ensayo_real.py --de-verdad --paga FICHERO --dir D --si      si se corta, la misma orden sigue por donde iba
  … --servidores RED.json --empresa CLAVE --modelos CARPETA   con una prueba cerrada ya creada en tres servidores alquilados y la IA de verdad

De verdad: la cadena, los contratos, las transacciones, el azar público (drand), las firmas y las cuentas. Sin --servidores no lo es lo
demás: la IA es de mentira, y los tres servidores y los voluntarios son procesos de este ordenador. El resultado lo dice.
Deja RESULTADO.json y RESULTADO.md en la carpeta; ahí están todas las transacciones.
"""
import argparse, hashlib, json, pathlib, re, secrets, shutil, signal, subprocess, sys, threading, time

sys.dont_write_bytecode = True
RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "despliegue")]
import contable2 as c2  # noqa: E402
import gastar  # noqa: E402
import recorrido as r  # noqa: E402

RPC = ["https://arb1.arbitrum.io/rpc", "https://arbitrum-one-rpc.publicnode.com", "https://arbitrum.drpc.org"]
EXPLORADOR = "https://arbiscan.io"
MONEDA, FICHA = 10**18, 10**18 // 2000
GAS_CONTRATOS = 10_400_000  # medido: 8,86 M los cinco de la moneda, 1,07 M el Registro y un poco más por los datos
PUESTOS = {"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}
VOLUNTARIOS = 4  # más uno que inventa todo lo que entrega


class Libreta:
    """Lo hecho hasta ahora, en el disco. Con esto se retoma una prueba cortada sin crear ni pagar nada dos veces."""

    def __init__(s, d, simulacion):
        s.f = d / "estado.json"
        s.v = json.loads(s.f.read_text()) if s.f.exists() else {"simulacion": simulacion, "empezo": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "pasos": [], "datos": {}}
        if s.v["simulacion"] != simulacion:
            sys.exit("esa carpeta es de " + ("una simulación" if s.v["simulacion"] else "una prueba de verdad") + ": usa otra")
        r.resultados[:] = s.v["pasos"]

    def guardar(s):
        s.v["pasos"] = r.resultados
        t = s.f.with_suffix(".nuevo")
        t.write_text(json.dumps(s.v, indent=1, ensure_ascii=False))
        t.replace(s.f)

    def hecho(s, nombre): return any(x["prueba"] == nombre and x["bien"] for x in r.resultados)

    def paso(s, nombre, bien, esperado, obtenido):
        r.resultados[:] = [x for x in r.resultados if x["prueba"] != nombre]
        r.paso(nombre, bien, esperado, obtenido)
        s.guardar()
        return bien

    def dato(s, k, f):
        """Se calcula una vez y se guarda antes de usarlo."""
        if k not in s.v["datos"]:
            s.v["datos"][k] = f()
            s.guardar()
        return s.v["datos"][k]


def accesos(anvil, puertos):
    """Tres puertas a la cadena de este ordenador, con las manías que tienen las de verdad: ninguna cobra propina, la segunda solo busca avisos de 100
    en 100 bloques y la tercera no admite más de 100 peticiones juntas y a veces dice que está ocupada."""
    from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
    import urllib.request

    def hacer(cual):
        class P(BaseHTTPRequestHandler):
            veces = 0

            def log_message(s, *a): pass

            def do_POST(s):
                pide = json.loads(s.rfile.read(int(s.headers["Content-Length"])))
                P.veces += 1
                l = pide if isinstance(pide, list) else [pide]
                if cual == 2 and (P.veces % 29 == 0 or len(l) > 100):
                    return s.da(429, {"jsonrpc": "2.0", "id": None, "error": {"code": 15, "message": "Too many request, try again later"}})
                r = [s.una(x) for x in l]
                s.da(200, r if isinstance(pide, list) else r[0])

            def una(s, x):
                if x["method"] == "eth_maxPriorityFeePerGas":
                    return {"jsonrpc": "2.0", "id": x["id"], "result": "0x0"}
                if cual == 1 and x["method"] == "eth_getLogs":
                    f, ult = x["params"][0], int(r.rpc("eth_blockNumber", url=anvil), 16)
                    n = lambda k, d: d if f.get(k) in (None, "latest", "safe", "finalized") else 0 if f[k] == "earliest" else int(f[k], 16)
                    if "blockHash" not in f and n("toBlock", ult) - n("fromBlock", ult) > 100:
                        return {"jsonrpc": "2.0", "id": x["id"], "error": {"code": -32701, "message": "exceed maximum block range: 100"}}
                q = urllib.request.Request(anvil, json.dumps(x).encode(), {"Content-Type": "application/json"})
                return json.loads(urllib.request.urlopen(q, timeout=30).read())

            def da(s, estado, v):
                b = json.dumps(v).encode()
                s.send_response(estado)
                s.send_header("Content-Type", "application/json")
                s.send_header("Content-Length", str(len(b)))
                s.end_headers()
                s.wfile.write(b)
        return P
    class Callado(ThreadingHTTPServer):
        def handle_error(s, *a): pass  # quien pregunta se ha cansado de esperar

    for i, p in enumerate(puertos):
        threading.Thread(target=Callado(("127.0.0.1", p), hacer(i)).serve_forever, daemon=True).start()
    return [f"http://127.0.0.1:{p}" for p in puertos]


def eth(wei): return f"{wei / 1e18:.6f}".replace(".", ",") + " ETH"
def saldo_eth(x): return int(r.rpc("eth_getBalance", x, "latest"), 16)


class Gasto:
    """Vigila lo que sale de la cartera que paga. Si llega al tope se para todo."""

    def __init__(s, l, cuenta, tope): s.l, s.cuenta, s.tope, s.ini = l, cuenta, tope, l.dato("saldo_inicial", lambda: saldo_eth(cuenta))
    def van(s): return s.ini - saldo_eth(s.cuenta)

    def mira(s, falta=0):
        if s.van() + falta > s.tope:
            sys.exit(f"ME PARO: van {eth(s.van())} y lo siguiente podría costar {eth(falta)}. El tope es {eth(s.tope)}")


def cuenta_de(clave):
    """La dirección de una clave, sin enseñarla."""
    x = subprocess.run([str(pathlib.Path(r.ANVIL).with_name("cast")), "wallet", "address", "--private-key", "0x" + clave.read_text().strip().removeprefix("0x")], capture_output=True, text=True)
    if x.returncode:
        sys.exit(f"{clave} no es una clave")
    return x.stdout.strip()


def crear_contratos(red, d, l, g, a, sillas, empresa, rpcs):
    """Una sola vez. Si se cortó a mitad, sigue desde el primer contrato que llegó a existir."""
    f, log = d / "contratos.json", d / "desplegar.log"
    if f.exists():
        return
    precio = int(r.rpc("eth_gasPrice"), 16)
    g.mira(GAS_CONTRATOS * precio * 2)
    ya = re.findall(r"(?i)liquidador:?\s+(0x[0-9a-f]{40})", log.read_text()) if log.exists() else []
    orden = [red, "desplegar", "--perfil", "ensayo-cerrado", *[x for u in rpcs for x in ("--rpc", u)], "--clave-fichero", a.paga, "--asientos", ",".join(sillas), "--empresa", empresa,
             "--salida", f, "--si", *(["--liquidador", ya[-1]] if ya else [])]
    p = r.lanza("desplegar", orden, d)
    p.adrede = True
    if p.wait(600):
        sys.exit(f"no se han creado los contratos; mira {log}\n" + log.read_text()[-1500:])
    r.vivos.remove(p)


def avisos(R, k, desde):
    """Todas las transacciones que han tocado los seis contratos, según los avisos de la propia cadena."""
    nombres = {}
    for f in sorted((RAIZ / "contratos/abi").glob("*.json")):
        for x in json.loads(f.read_text()):
            if x["type"] == "event":
                tipo = lambda e: "(" + ",".join(map(tipo, e["components"])) + ")" + e["type"][5:] if e["type"].startswith("tuple") else e["type"]
                nombres["0x" + c2.keccak((x["name"] + "(" + ",".join(map(tipo, x["inputs"])) + ")").encode()).hex()] = x["name"]
    dirs = {v.lower(): n for n, v in R["contratos"].items() if isinstance(v, str) and v.startswith("0x")}
    txs = {}
    for x in r.rpc("eth_getLogs", {"fromBlock": hex(desde), "toBlock": "latest", "address": list(dirs)}):
        t = txs.setdefault(x["transactionHash"], {"tx": x["transactionHash"], "bloque": int(x["blockNumber"], 16), "avisos": []})
        n = f"{dirs[x['address'].lower()]}.{nombres.get(x['topics'][0], '?') if x['topics'] else '?'}"
        if n not in t["avisos"]:
            t["avisos"].append(n)
    for t in txs.values():
        t["gas"] = int(r.rpc("eth_getTransactionReceipt", t["tx"])["gasUsed"], 16)
    return sorted(txs.values(), key=lambda t: t["bloque"])


class Prueba:
    """Lo que hace falta para el camino de la moneda, vivan los servidores en este ordenador o en los suyos."""

    def __init__(s, a, d, l, red):
        s.a, s.d, s.l, s.red, s.fred, s.R, s.puertas, s.dirs, s.tramposa = a, d, l, red, d / "red.json", None, [], [], None

    def carteras(s, n):
        """Nacen aquí y no salen: la de cada voluntario y la que recibirá el primer envío."""
        s.nodos = [s.d / f"nodo{i}" for i in range(n)]

        def cuenta(dn):
            if not (dn / "cartera.json").exists():
                x = r.corre([s.red, "cartera", "crear", "--datos", dn, "--sin-contrasena"])
                (dn / "cuenta").write_text(re.search(r"donde se cobra: +(0x[0-9a-fA-F]{40})", x.stdout)[1].lower())
            return (dn / "cuenta").read_text()
        s.cuentas, s.destino = [cuenta(x) for x in s.nodos], cuenta(s.d / "amiga")

    def ordena(s, *o, plazo=300, mal=False):
        """Una orden de «red» que paga la cartera de las comisiones."""
        return r.corre([s.red, *o], plazo, mal=mal)


def en_este_ordenador(x, g, rpcs):
    """Llaves, contratos, tres servidores, árbitro y voluntarios con la IA de mentira: todo, menos la cadena, está aquí."""
    a, d, l, red = x.a, x.d, x.l, x.red
    serv = {}
    for i, (s, p) in enumerate(PUESTOS.items()):
        y = r.corre([red, "claves", "--id", s, "--datos", d / s, "--puestos", p])
        serv[s] = {"url": f"http://127.0.0.1:{r.BASE + i}", "publicas": json.loads(y.stdout), "pais": "ES"}
    (d / "altas.json").write_text(json.dumps(serv))
    sillas = [None] * 9
    for s in serv.values():
        for n, y in s["publicas"]["puestos"].items():
            sillas[int(n)] = y
    x.clave_empresa = d / "empresa.hex"
    if not x.clave_empresa.exists():
        x.clave_empresa.touch(mode=0o600)
        x.clave_empresa.write_text(secrets.token_hex(32))
    x.empresa = cuenta_de(x.clave_empresa)
    x.carteras(VOLUNTARIOS + 1)
    x.tramposa = x.cuentas[-1]

    l.dato("bloque_inicial", lambda: int(r.rpc("eth_blockNumber"), 16))
    crear_contratos(red, d, l, g, a, sillas, x.empresa, rpcs)
    ficheros = d / "ficheros"
    ficheros.mkdir(exist_ok=True)
    banco = "".join(json.dumps({"id": f"prueba-{i:04d}", "familia": "prueba", "idioma": "es", "enunciado": f"{i} + {i + 3}", "corrector": "numero", "parametros": {"valor": 2 * i + 3},
                                "procedencia": {"fuente": "solo para probar la red; no se usa para entrenar"}, "nunca_entrenar": True}, ensure_ascii=False) + "\n" for i in range(200)).encode()
    man = json.dumps(r.manifiesto_falso()).encode()
    h = lambda b: hashlib.sha256(b).hexdigest()
    camp = {"v": 1, "nombre": "prueba cerrada", "tipo": "intentos", "banco": h(banco), "n": 200, "intentos": 2, "max_fichas": 96, "manifiesto": h(man), "desde": 0}
    for n, b in (("banco.jsonl", banco), ("manifiesto.json", man), ("campana.json", json.dumps(camp).encode())):
        (ficheros / n).write_bytes(b)
    r.corre([sys.executable, "-B", RAIZ / "despliegue/componer.py", "--contratos", d / "contratos.json", "--servidores", d / "altas.json", "--manifiesto", ficheros / "manifiesto.json",
             "--campana", ficheros / "campana.json", *[y for u in rpcs for y in ("--rpc", u)], "--azar", "drand", "--empresa", x.empresa, "--responsable", "Prueba cerrada", "--contacto", "prueba@localhost",
             "--contestan", "a", "--arbitros", "a", "--admitidas", ",".join([*x.cuentas, x.destino]), "--salida", x.fred])
    x.R = json.loads(x.fred.read_text())
    x.R["perfil"]["nombre"] = "local"  # los servidores viven en este ordenador: hay que dejar pasar direcciones de dentro. El reloj no cambia
    x.fred.write_text(json.dumps(x.R, indent=1))
    x.puertas, x.dirs = [s["url"] for s in serv.values()], [s["publicas"]["servicio"] for s in serv.values()]

    # Comisiones: cada servidor paga las suyas, y la empresa necesita un poco para abrir la moneda.
    if not l.hecho("cada servidor tiene para sus comisiones"):
        g.mira()
        que = ["repartir-comision", *[y for u in rpcs for y in ("--rpc", u)], "--clave-fichero", a.paga]
        reparto = [*que, "--a", ",".join(x.dirs), "--red", x.fred, "--cuentas", str(2 * VOLUNTARIOS)]  # con lo justo, desde la segunda semana alguien se queda sin que se le entregue lo suyo
        print("  " + x.ordena(*reparto).stdout.strip().replace("\n", "\n  "), flush=True)
        x.ordena(*reparto, "--si")
        x.ordena(*que, "--a", x.empresa, "--hasta", "0,00003", "--si")
        l.paso("cada servidor tiene para sus comisiones", all(saldo_eth(y) for y in x.dirs) and saldo_eth(x.empresa) > 0, "más de 0", [eth(saldo_eth(y)) for y in (*x.dirs, x.empresa)])
    g.mira()

    if a.de_verdad and not l.hecho("cualquiera puede leer el código de los contratos en un archivo público"):
        y = x.ordena("desplegar", "--publicar-fuente", RAIZ / "contratos", "--contratos", d / "contratos.json", plazo=600, mal=True)
        l.paso("cualquiera puede leer el código de los contratos en un archivo público", y.returncode == 0, 0, (y.stdout + y.stderr)[-600:])

    ps = {}

    def encender(s):
        ps[s] = r.servidor(red, d, s, serv[s], True)

    def apagar(s):
        ps[s].adrede = True
        r.para(ps[s], signal.SIGKILL)
    for s in serv:
        encender(s)
    x.encender, x.apagar, x.sobras = (lambda: encender("c")), (lambda: apagar("c")), [d / s / "claves.json" for s in serv]
    x.voluntario = lambda i, dn: r.lanza(f"nodo{i}", [red, "nodo", "--red", x.fred, "--datos", dn, "--huecos", 2], d, **({"RED_FALSO_INVENTA": "1"} if i == VOLUNTARIOS else {}))


def en_los_suyos(x):
    """La red ya está creada y sus tres servidores, encendidos, cada uno en su sitio. Aquí se ponen los voluntarios, con la IA de verdad."""
    a, d = x.a, x.d
    x.carteras(a.voluntarios)
    faltan = lambda R: {y.lower() for y in [*x.cuentas, x.destino]} - {y.lower() for y in R.get("cuentas_admitidas") or []}
    if not a.servidores.exists():
        sys.exit("Pon estas cuentas en «cuentas_admitidas» de despliegue/servidores.json y crea la prueba cerrada (REDES-DE-PRUEBA.md, paso 6):\n" + json.dumps([*x.cuentas, x.destino]))
    x.R = json.loads(a.servidores.read_text())
    if f := faltan(x.R):
        sys.exit("esa red no admite estas cuentas: " + ", ".join(sorted(f)))
    if x.R["perfil"]["nombre"] != "ensayo-cerrado":
        sys.exit("esa red no es una prueba cerrada")
    x.fred.write_bytes(a.servidores.read_bytes())
    x.clave_empresa, x.empresa = a.empresa, cuenta_de(a.empresa)
    x.puertas = ["/".join(p["url"].split("/")[:3]) for p in x.R["puestos"][:3]]  # en la lista de puertas cada servidor sale dos veces
    # Arbitrum hace unos cuatro bloques por segundo: se mira desde algo antes de crear los contratos.
    x.l.dato("bloque_inicial", lambda: int(r.rpc("eth_blockNumber"), 16) - int((time.time() - x.R["contratos"]["genesis"] + 1800) * 5))
    for dn in x.nodos:
        r.prestar(a.modelos, dn)
    nube = [sys.executable, "-B", RAIZ / "despliegue/nube.py"]
    x.encender, x.apagar = (lambda: r.corre([*nube, "encender", "c"], 600)), (lambda: r.corre([*nube, "apagar", "c"], 600))
    x.voluntario = lambda i, dn: r.lanza(f"nodo{i}", [x.red, "nodo", "--red", x.fred, "--datos", dn, "--huecos", 1], d)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--simulacion", action="store_true")
    ap.add_argument("--de-verdad", action="store_true")
    ap.add_argument("--paga", type=pathlib.Path, help="fichero con la clave de la cartera que paga las comisiones")
    ap.add_argument("--dir", type=pathlib.Path)
    ap.add_argument("--si", action="store_true")
    ap.add_argument("--tope", type=float, default=0.003, help="ETH que se pueden gastar en total, contando lo que se reparte")
    ap.add_argument("--red", default="", help="programa ya construido: con -tags pruebas, o el que se publica si va con --servidores")
    ap.add_argument("--puertos", type=int, default=9501)
    ap.add_argument("--servidores", type=pathlib.Path, help="red.json de una prueba cerrada ya creada en servidores de verdad (ensayo.py contratos ensayo-cerrado)")
    ap.add_argument("--empresa", type=pathlib.Path, help="con --servidores: fichero con la clave de la cuenta de la empresa en esa prueba")
    ap.add_argument("--voluntarios", type=int, default=3, help="con --servidores: cuántos se ponen aquí")
    ap.add_argument("--averias", action="store_true", help="con los servidores aquí: accesos a la cadena que mienten o no contestan y azar falsificado, viejo o caído, uno detrás de otro")
    ap.add_argument("--rescate", action="store_true", help="al final, con todo apagado, espera al DIA 548 y cambia los nueve puestos con las firmas de la mayoría")
    ap.add_argument("--modelos", type=pathlib.Path, help="con --servidores: carpeta con la IA ya bajada")
    a = ap.parse_args()
    if a.simulacion == a.de_verdad:
        ap.error("elige --simulacion o --de-verdad")
    if a.de_verdad and not (a.paga and a.dir):
        ap.error("de verdad hacen falta --paga y --dir: sin guardar lo que se hace, se perdería el dinero al cortarse")
    if a.servidores and (a.simulacion or not a.empresa):
        ap.error("--servidores va con --de-verdad y con --empresa")
    t0 = time.time()
    d = (a.dir or pathlib.Path(f"/tmp/ensayo-real-{int(t0)}")).resolve()
    d.mkdir(parents=True, exist_ok=True, mode=0o700)
    r.BASE = a.puertos
    l = Libreta(d, a.simulacion)
    red = pathlib.Path(a.red).resolve() if a.red else d / "red"
    if not red.exists():
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", *([] if a.servidores else ["-tags", "pruebas"]), "-o", red, "./cmd/red"], 900)
    r.RPC = anvil = f"http://127.0.0.1:{r.BASE + 444}"
    rpcs = accesos(anvil, [r.BASE + n for n in (445, 446, 447)]) if a.simulacion else RPC
    if a.simulacion:
        print("SIMULACIÓN: la cadena es de este ordenador. Nada de esto queda en ningún sitio público.", flush=True)
        r.lanza("anvil", [r.ANVIL, "--port", r.BASE + 444, "--chain-id", "42161", "--block-time", "1", "--silent", "--base-fee", "20000000", "--disable-min-priority-fee", "--state", d / "anvil.json"], d)
        a.paga = d / "paga"
        a.paga.write_text(r.CLAVE_ANVIL)
        r.espera("la cadena de este ordenador", lambda: r.rpc("eth_chainId", url=anvil) == "0xa4b1", 30)
    r.RPC = rpcs[0]
    r.espera("la cadena", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    paga = cuenta_de(a.paga)
    g = Gasto(l, paga, int(a.tope * 1e18))
    precio = int(r.rpc("eth_gasPrice"), 16)
    crear = "" if a.servidores else f" Crear los contratos costará unos {eth(GAS_CONTRATOS * precio)}; el resto son comisiones de los pagos."
    print(f"Paga {paga}, que tiene {eth(saldo_eth(paga))}. Gas ahora: {precio / 1e9:.3f} gwei.{crear} Tope: {eth(g.tope)}. Van gastados {eth(g.van())}.", flush=True)
    if a.de_verdad and not a.si:
        return print("No se ha gastado nada. Para hacerlo de verdad, la misma orden con --si")
    if a.de_verdad and saldo_eth(paga) < g.tope - g.van():
        sys.exit("no hay bastante dinero en esa cartera para llegar al tope: no empiezo algo que se puede quedar a medias")
    x = Prueba(a, d, l, red)
    en_los_suyos(x) if a.servidores else en_este_ordenador(x, g, rpcs)
    camino(x, g, t0)


def devolver(x, paga):
    """Con todo apagado, lo que quedaba en las carteras de los servidores vuelve a la que pagó."""
    for p in list(reversed(r.vivos)):
        if p.nombre != "anvil":
            p.adrede = True
            r.para(p, signal.SIGKILL)
    cast = str(pathlib.Path(r.ANVIL).with_name("cast"))
    for f in x.sobras:
        k = json.loads(f.read_text())["servicio"]
        yo = subprocess.run([cast, "wallet", "address", "--private-key", "0x" + k], capture_output=True, text=True, check=True).stdout.strip()
        queda = saldo_eth(yo) - 150_000 * int(r.rpc("eth_gasPrice"), 16) * 2  # lo justo para la comisión de este envío
        if queda > 0:
            y = subprocess.run([cast, "send", paga, "--value", str(queda), "--private-key", "0x" + k, "--rpc-url", r.RPC, "--json"], capture_output=True, text=True, timeout=120)
            print(f"  devueltos {eth(queda)}" if y.returncode == 0 else "  no se ha podido devolver lo que sobraba: " + y.stderr.replace(k, "…")[-200:], flush=True)


def mayoria(k, cuentas, piden):
    """Lo ganado por las que suman en un relevo (han cobrado las semanas que se piden), y si entre varias pasan de la mitad."""
    suman = {}
    for y in cuentas:
        if k.leer("caja", "semanas(address)", y) >= piden and (v := k.leer("caja", "ganado(address)", y)):
            suman[y] = v
    return suman, len(suman) > 1 and sum(suman.values()) * 40 > k.leer("moneda", "acunado()") * 17


# Averías a propósito (interno/simulacro): a qué servidores, cuál y cuántos DIA. Con una sola máquina mal se tiene que seguir pagando mientras dura.
AVERIAS = [("b", "cadena-mentirosa", 14, "un acceso a la cadena miente a un servidor"), ("c", "sin-cadena", 14, "un servidor se queda sin acceso a la cadena"),
           ("b", "azar-falso", 14, "un servidor recibe un azar falsificado"), ("c", "azar-viejo", 14, "un servidor recibe un azar repetido"),
           ("abc", "cadena-mentirosa", 14, "el mismo acceso a la cadena miente a los tres servidores"), ("abc", "sin-azar", 5, "los tres servidores se quedan sin azar un rato")]


def averias(x, l, dia, epocas_pagadas, contesta):
    for donde, tipo, dura, texto in AVERIAS:
        que = f"{texto}, y se sigue pagando"
        if l.hecho(que):
            continue
        ultima, fin = max(epocas_pagadas()), int(time.time()) + dura * dia
        for s in donde:
            (x.d / s / "simulacro").write_text(f"{tipo} {fin}\n")
        print(f"  avería: {texto}, hasta las {time.strftime('%H:%M:%S', time.gmtime(fin))} UTC", flush=True)
        r.espera("dos pagos más", lambda: max(epocas_pagadas()) >= ultima + 2, 900 + 28 * dia, 2)
        cuando = time.time() - fin
        r.espera("acaba la avería y contestan los tres", lambda: time.time() > fin and all(contesta(u) for u in x.puertas), max(0, fin - time.time()) + 120, 2)
        for s in donde:
            (x.d / s / "simulacro").unlink(missing_ok=True)
        l.paso(que, max(epocas_pagadas()) >= ultima + 2, f"épocas {ultima + 1} y {ultima + 2}", {"pagadas": epocas_pagadas()[-3:], "segundos tras acabar la avería": round(cuando)})


def rescate(x, l, k, honradas, cuando):
    """Desde el DIA 548, quienes han hecho más de la mitad del trabajo cambian los nueve puestos de una vez. Cada uno firma en su ordenador, sin pagar."""
    que = "la mayoría del trabajo cambia los nueve puestos de una vez"
    if l.hecho(que):
        return
    comun = ("--red", x.fred)
    nuevos = l.dato("nuevos", lambda: ["0x" + secrets.token_hex(20) for _ in range(9)])  # sin llave: aquí se mira que cambian, no que sigan pagando
    quienes = lambda: [("0x" + k.crudo("liquidador", "asiento(uint256)", i)[2 + 24:2 + 64]).lower() for i in range(9)]
    hora = lambda: int(r.rpc("eth_getBlockByNumber", "latest", False)["timestamp"], 16)
    if quienes() == nuevos:  # se cortó justo después
        return l.paso(que, k.leer("liquidador", "relevos()") == 1, 1, k.leer("liquidador", "relevos()"))
    if x.a.simulacion and hora() <= cuando:
        r.rpc("evm_increaseTime", cuando + 1 - hora())
        r.rpc("evm_mine")
    if hora() <= cuando:
        print(f"  espero al DIA 548: {time.strftime('%H:%M:%S', time.gmtime(cuando))} UTC", flush=True)
        r.espera("llega el DIA 548", lambda: hora() > cuando, cuando - time.time() + 120, 5)
    y = x.ordena("silla", "rescate", "redactar", *[z for i, q in enumerate(nuevos) for z in ("--puesto", f"{i + 1}={q}")], "--dias", "60", *comun)
    texto = re.search(r"rescate1\.\S+", y.stdout + y.stderr)[0]
    ganado, _ = mayoria(k, honradas, k.leer("liquidador", "semanasPedidas()"))
    firma = {y: x.ordena("silla", "rescate", "firmar", texto, "--si", "--datos", dn, *comun).stdout.strip().splitlines()[-1] for dn, y in zip(x.nodos, x.cuentas) if y in ganado}
    pocas, todas = x.d / "firmas-pocas.txt", x.d / "firmas.txt"
    pocas.write_text(firma[min(firma, key=ganado.get)] + "\n")
    todas.write_text("\n".join(firma.values()) + "\n")
    antes = quienes()
    y = x.ordena("silla", "rescate", "enviar", texto, pocas, "--paga", x.a.paga, "--si", *comun, mal=True)
    l.paso("con las firmas de menos de la mitad del trabajo, la orden de rescate se niega y no gasta nada", y.returncode != 0 and quienes() == antes and k.leer("liquidador", "relevos()") == 0, "se niega", (y.stdout + y.stderr)[-300:])
    y = x.ordena("silla", "rescate", "enviar", texto, todas, "--paga", x.a.paga, "--si", *comun, mal=True)
    l.paso(que, quienes() == nuevos and k.leer("liquidador", "relevos()") == 1, nuevos, {"quedan": quienes(), "dice": (y.stdout + y.stderr)[-300:]})


def camino(x, g, t0):
    """Todo lo que le pasa a una moneda desde que nace cerrada hasta que alguien la envía, comprobado en la cadena."""
    a, d, l, red, R, fred = x.a, x.d, x.l, x.red, x.R, x.fred
    (d / "red-cliente.json").write_text(json.dumps({**R, "puertas": [x.puertas[1]]}))
    k = c2.Cadena(R)
    c = R["contratos"]
    honradas = [y for y in x.cuentas if y != x.tramposa]
    saldo = lambda y: k.leer("moneda", "balanceOf(address)", y)
    dia, gen = R["perfil"]["dia"], c["genesis"]
    faltan = lambda seg: max(0, seg - time.time())
    epocas_pagadas = lambda: r.pagadas(k)
    contesta = lambda u: r.get(u + "/v1/salud") == b"ok"
    print(f"  contratos: moneda {c['moneda']}, liquidador {c['liquidador']}. Empieza {time.strftime('%H:%M:%S', time.gmtime(gen))} UTC; una semana dura {7 * dia} segundos", flush=True)
    l.paso("los contratos existen, están enlazados y la moneda nace cerrada", k.leer("liquidador", "MONEDA()") == int(c["moneda"], 16) and k.leer("moneda", "apertura()") <= gen + 365 * dia
           and (l.hecho("abierta, una persona envía monedas a otra") or not k.leer("moneda", "abiertaEn(uint256)", int(time.time()))), "cerrada", (hex(k.leer("liquidador", "MONEDA()")), k.leer("moneda", "apertura()")))
    for u in x.puertas:
        r.espera(u, lambda: contesta(u), 90, 1)
    for i, dn in enumerate(x.nodos):
        x.voluntario(i, dn)
    print(f"  todo encendido a los {time.time() - t0:.0f} s", flush=True)

    def rehacer(e):
        """Cualquiera rehace las cuentas desde cero, con dos programas distintos. Hay 30 DIA desde que se cierra cada semana: luego se borran los trabajos."""
        y = x.ordena("comprobar", "--red", fred, "--epoca", e, mal=True)
        l.paso(f"red comprobar rehace la semana {e} y da lo mismo que la cadena", y.returncode == 0, 0, (y.stdout + y.stderr)[-300:])
        y = r.corre([sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", fred, "--puesto", R["puestos"][1]["url"], "--epoca", e], 600, mal=True)
        l.paso(f"el segundo programa rehace la semana {e} y da lo mismo", y.returncode == 0, 0, (y.stdout + y.stderr)[-300:])

    # Primer pago: 7 DIA de trabajo, 30 de espera y 3 para frenarlo.
    r.espera("el primer pago", epocas_pagadas, faltan(gen + 40 * dia) + 20 * dia + 900, 2)
    g.mira()
    e0 = epocas_pagadas()[0]
    l.paso("de cada 100 monedas creadas, 85 para quien trabaja, 10 para la empresa y 5 para el fondo", *r.reparto(k, R))
    l.paso("ninguna moneda llegó antes de 40 DIA", time.time() >= gen + (7 * e0 + 40) * dia, gen + (7 * e0 + 40) * dia, int(time.time()))
    r.espera("cobran los voluntarios", lambda: sum(saldo(y) > 0 for y in honradas) >= min(3, len(honradas)), 180 + 14 * dia, 2)
    l.paso("quien ayuda cobra sin hacer nada ni tener ETH", sum(saldo(y) > 0 for y in honradas) >= min(3, len(honradas)) and not any(saldo_eth(y) for y in honradas), "todas cobran, sin ETH",
           {"monedas": [round(saldo(y) / 1e18, 2) for y in honradas]})
    l.paso("lo de la empresa está bloqueado un año", k.leer("boveda", "liberable()") == 0 and saldo(x.empresa) == 0, 0, (k.leer("boveda", "liberable()"), saldo(x.empresa)))
    if not l.hecho(f"el segundo programa rehace la semana {e0} y da lo mismo"):
        rehacer(e0)

    # Cerrada: no se puede enviar. Gastar en la IA, sí, y lo gastado se destruye.
    r.espera("alguien tiene 20 monedas", lambda: max(saldo(y) for y in honradas) >= 20 * MONEDA, 1200 + 21 * dia, 2)
    rico = l.dato("rico", lambda: max(range(len(honradas)), key=lambda i: saldo(x.cuentas[i])))
    yo, mia = x.cuentas[rico], x.nodos[rico]
    enviar = lambda n: x.ordena("cartera", "enviar", x.destino, str(n), "--si", "--datos", mia, "--red", fred, "--paga", a.paga, plazo=180, mal=True)
    if not l.hecho("con la moneda cerrada no se puede enviar"):
        y = enviar(1)
        l.paso("con la moneda cerrada no se puede enviar", y.returncode != 0 and saldo(x.destino) == 0, "se niega", (y.stdout + y.stderr)[-300:])
    credito = lambda: (lambda v: int(v) if v is not None else None)(gastar.pedir("GET", f"{x.puertas[1]}/v1/cuentas/{yo}")[1].get("credito"))
    if not l.hecho("una pregunta pagada gasta justo lo que ocupa la respuesta"):
        if k.leer("moneda", "cargado(address)", yo) == 0:
            e = json.loads(x.ordena("cartera", "recargar", "5", "--si", "--solo-firmar", "--datos", mia, "--red", fred).stdout)
            n, q = gastar.pedir("POST", x.puertas[1] + "/v1/recargas", {y: e[y] for y in ("de", "valor", "desde", "hasta", "numero", "firma")})
            l.paso("recargar 5 monedas para usar la IA, sin tener ETH", n == 200 and k.leer("moneda", "cargado(address)", yo) == 5 * MONEDA, "200 y 5 monedas", (n, q))
        r.espera("se ve el crédito", lambda: credito() == 5 * MONEDA, 120, 1)
        p = gastar.Puente(red, d, "puente-paga", mia, r.BASE + 510, pagar=True)
        y = p.pregunta("Cuenta del uno al diez, con letras.", 100)
        fichas = y["uso"].get("completion_tokens") or 0
        l.dato("gasto", lambda: {"fichas": fichas, "epoca": gastar.ahora_epoca(R)})
        l.paso("una pregunta pagada gasta justo lo que ocupa la respuesta", 0 < fichas == y["extra"].get("fichas_pagadas"), fichas, y["extra"])
    gasto = l.v["datos"]["gasto"]

    # La empresa adelanta la apertura, con 7 DIA de aviso y una sola vez.
    if not l.hecho("la empresa adelanta la apertura con 7 DIA de aviso"):
        antes = k.leer("moneda", "apertura()")
        if antes == gen + 365 * dia:
            y = x.ordena("moneda", "abrir", "--clave-fichero", x.clave_empresa, "--red", fred, "--confirmo", "abrir la moneda para siempre", plazo=180, mal=True)
            print("  " + (y.stdout + y.stderr).strip().replace("\n", "\n  ")[-600:], flush=True)
        ap_ = k.leer("moneda", "apertura()")
        l.paso("la empresa adelanta la apertura con 7 DIA de aviso", ap_ < gen + 365 * dia and ap_ - time.time() <= 7 * dia, "antes que el DIA 365", (antes, ap_))
    apertura = k.leer("moneda", "apertura()")
    if not l.hecho("un momento antes de la fecha sigue sin poderse enviar") and faltan(apertura) > 12:
        time.sleep(faltan(apertura - 10))
        y = enviar(1)
        l.paso("un momento antes de la fecha sigue sin poderse enviar", y.returncode != 0 and saldo(x.destino) == 0, "se niega", (y.stdout + y.stderr)[-300:])
    if not l.hecho("abierta, una persona envía monedas a otra"):
        r.espera("se abre", lambda: k.leer("moneda", "abiertaEn(uint256)", int(r.rpc("eth_getBlockByNumber", "latest", False)["timestamp"], 16)), faltan(apertura) + 60, 1)
        g.mira()
        y = enviar(2)
        if y.returncode == 0:
            r.espera("llega el envío", lambda: saldo(x.destino) == 2 * MONEDA, 60, 1)
        l.paso("abierta, una persona envía monedas a otra", saldo(x.destino) == 2 * MONEDA, "2 monedas", (saldo(x.destino) / 1e18, (y.stdout + y.stderr)[-300:]))

    # Un servidor entero fuera, con sus tres puestos: se sigue pagando.
    if not l.hecho("con un servidor entero apagado se sigue pagando"):
        ultima = max(epocas_pagadas())
        x.apagar()
        print("  apago un servidor, con sus tres puestos", flush=True)
        r.espera("otro pago sin él", lambda: max(epocas_pagadas()) >= ultima + 2, 900 + 28 * dia, 2)
        l.paso("con un servidor entero apagado se sigue pagando", max(epocas_pagadas()) >= ultima + 2, f"épocas {ultima + 1} y {ultima + 2}", epocas_pagadas())
        x.encender()
        r.espera("vuelve el servidor", lambda: contesta(x.puertas[2]), 600, 2)
        l.paso("el servidor vuelve solo al encenderlo", contesta(x.puertas[2]), "contesta", x.puertas[2])
    g.mira()

    # Lo gastado con la moneda cerrada se destruye, y quien inventa no cobra. Va antes de las averías, que duran más que los 30 DIA que se guardan los trabajos.
    e = gasto["epoca"]
    r.espera(f"se paga la época {e}, la de la pregunta", lambda: e in epocas_pagadas(), faltan(gen + (7 * (e + 1) + 33) * dia) + 900, 2)
    quemadas = k.leer("moneda", "acunado()") - k.leer("moneda", "totalSupply()")
    cerrada = apertura > gen + 7 * dia * (e + 1)
    debe = gasto["fichas"] * FICHA if cerrada else gasto["fichas"] * FICHA * 30 // 100
    l.paso("lo gastado se destruye: entero si esa semana acabó con la moneda cerrada, el 30 % si acabó abierta", quemadas == debe, debe / 1e18, {"destruidas": quemadas / 1e18, "acabó cerrada": cerrada})
    # Si sumaran más, a los últimos que fueran a cobrar la cadena se lo negaría para siempre.
    t = [y.split() for y in r.get(f"{R['puestos'][1]['url']}/v1/epocas/{e}/resumen").decode().splitlines()]
    u, uso = (int(next(y[len(n):] for y in t[0] if y.startswith(n))) for n in ("u=", "uso="))
    bote, pagos = 17 * u + uso - k.leer("caja", "quemaDe(uint32,uint256)", e, uso), sum(int(y[3]) + int(y[4]) for y in t if y[0] == "p")
    l.paso("los pagos de esa semana suman justo lo que apartó la Caja", pagos == bote, bote, pagos)
    if x.tramposa:
        l.paso("quien inventa sus respuestas no cobra nada", saldo(x.tramposa) == 0 and k.leer("caja", "ganado(address)", x.tramposa) == 0, 0, saldo(x.tramposa))

    if not l.hecho(f"el segundo programa rehace la semana {e} y da lo mismo"):
        rehacer(e)
    if a.averias:
        averias(x, l, dia, epocas_pagadas, contesta)
        rehacer(epocas_pagadas()[-1])
    g.mira()
    if a.rescate and not l.hecho("entre las cuentas honradas suman más de la mitad del trabajo"):
        # Mejor saberlo ahora, con todo encendido y pagando, que tras esperar al DIA 548. Entonces la red llevará parada más de 240 DIA y a
        # cada cuenta le bastará con haber cobrado una semana.
        r.espera("las cuentas honradas suman más de la mitad", lambda: mayoria(k, honradas, 1)[1], 200 * dia, 5)
        suman, bien = mayoria(k, honradas, 1)
        l.paso("entre las cuentas honradas suman más de la mitad del trabajo", bien, "más de la mitad", f"suman {len(suman)} de {len(honradas)}")
    pagadas = epocas_pagadas()
    if getattr(x, "sobras", None):
        devolver(x, g.cuenta)
    if a.rescate:
        rescate(x, l, k, honradas, gen + 548 * dia)
        g.mira()
    acabar(d, l, a, g, R, k, l.v["datos"]["bloque_inicial"], x.empresa, pagadas)


def acabar(d, l, a, g, R, k, bloque0, empresa, pagadas):
    c, txs = R["contratos"], avisos(R, k, bloque0)
    bien = bool(r.resultados) and all(x["bien"] for x in r.resultados)
    res = {"simulacion": a.simulacion, "bien": bien, "empezo": l.v["empezo"], "acabo": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), "cadena": R["cadena_id"],
           "contratos": {x.stem: hashlib.sha256(x.read_bytes()).hexdigest() for x in sorted((RAIZ / "contratos/abi").glob("*.bin"))},
           "direcciones": {n: v for n, v in c.items() if isinstance(v, str)}, "empresa": empresa, "semanas_pagadas": pagadas,
           "monedas": {"creadas": k.leer("moneda", "acunado()") / 1e18, "existen": k.leer("moneda", "totalSupply()") / 1e18},
           "gas_total": sum(x["gas"] for x in txs), "gasto_eth": g.van() / 1e18,
           "pruebas": r.resultados, "transacciones": txs,
           "no_es_de_verdad": ["los voluntarios son procesos de un mismo ordenador, nuestro"] if a.servidores else
           ["la IA es de mentira", "los servidores y los voluntarios son procesos de un mismo ordenador", *(["la cadena es de este ordenador"] if a.simulacion else [])]}
    if a.rescate:
        res["no_es_de_verdad"].append("quienes ocupan los puestos tras el rescate son direcciones inventadas: se ve que cambian, no que sigan pagando")
    (d / "RESULTADO.json").write_text(json.dumps(res, indent=1, ensure_ascii=False) + "\n")
    enlace = (lambda x, _: f"`{x}`") if a.simulacion else (lambda x, t: f"[`{x[:10]}…`]({EXPLORADOR}/{t}/{x})")
    t = [f"# Prueba cerrada {'(SIMULACIÓN en un ordenador)' if a.simulacion else 'en Arbitrum One'}", "",
         f"De {res['empezo']} a {res['acabo']}. {sum(x['bien'] for x in r.resultados)} de {len(r.resultados)} pruebas bien. " + (f"Ha usado {res['gas_total']:,} de gas; a 0,02 gwei serían {eth(res['gas_total'] * 2e7)}." if a.simulacion
         else f"Ha costado {eth(g.van())}."), "",
         f"La moneda se llama «PRUEBA CERRADA SIN VALOR» y no sirve para nada. Lleva los mismos contratos que la definitiva, con un reloj en el que un día dura {R['perfil']['dia']} segundos.", "",
         "**No es de verdad:** " + "; ".join(res["no_es_de_verdad"]) + ".", "", "## Qué se ha comprobado", ""]
    t += [f"- {'Bien' if x['bien'] else '**MAL**'}: {x['prueba']}." for x in r.resultados]
    t += ["", "## Contratos", ""] + [f"- {n}: {enlace(v, 'address')}" for n, v in res["direcciones"].items() if v.startswith("0x")]
    t += ["", f"## Transacciones ({len(txs)})", ""] + [f"- {enlace(x['tx'], 'tx')}: {', '.join(x['avisos'])}" for x in txs]
    (d / "RESULTADO.md").write_text("\n".join(t) + "\n")
    print(f"\n{'TODO BIEN' if bien else 'HAY FALLOS'}: {sum(x['bien'] for x in r.resultados)} de {len(r.resultados)}. {len(txs)} transacciones con aviso y {res['gas_total']:,} de gas. Ha salido de la cartera: {eth(g.van())}. Resultado en {d}/RESULTADO.md", flush=True)
    sys.exit(0 if bien else 1)


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGTERM if p.nombre == "anvil" else signal.SIGKILL)
