#!/usr/bin/env python3
"""Gastar monedas de punta a punta en una sola máquina: ganar, recargar sin comisión, preguntar pagando, vale y cuentas.

Se hace tres veces: con una moneda de ENSAYO y con una que nace cerrada (lo gastado se destruye entero), y con una moneda abierta
(30 % destruido y 70 % para la cuenta del equipo que contestó). Es una SIMULACIÓN: la cadena es una copia local (anvil), el azar es de
prueba y la IA es de mentira. Los contratos, los puestos, las puertas, las firmas y las cuentas son los de verdad.

  gastar.py [--moneda ensayo|cerrada|normal|todas] [--conservar] [--puertos 9101] [--red PROGRAMA]
"""
import argparse, hashlib, json, os, pathlib, secrets, shutil, subprocess, sys, threading, time, urllib.error, urllib.request

sys.dont_write_bytecode = True
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import contable2 as c2  # noqa: E402
import recorrido as rc  # noqa: E402

RAIZ, corre, espera, get, paso, lanza = rc.RAIZ, rc.corre, rc.espera, rc.get, rc.paso, rc.lanza
MONEDA, FICHA = 10**18, 10**18 // 2000


def pedir(metodo, u, cuerpo=None, plazo=120, clave=None):
    """(estado, JSON) sin excepciones por los códigos de error."""
    c = {"Content-Type": "application/json", **({"Authorization": "Bearer " + clave} if clave else {})}
    r = urllib.request.Request(u, data=json.dumps(cuerpo).encode() if cuerpo is not None else None, method=metodo, headers=c)
    try:
        with urllib.request.urlopen(r, timeout=plazo) as x:
            return x.status, json.loads(x.read() or b"{}")
    except urllib.error.HTTPError as e:
        b = e.read()
        try:
            return e.code, json.loads(b)
        except ValueError:
            return e.code, {"error": "http", "detalle": b[:200].decode(errors="replace")}


class Puente:
    """Una empresa que pregunta por su puente. Con pagar=True gasta las monedas de la cartera de esa carpeta."""

    def __init__(s, red, d, nombre, datos, puerto, pagar=False):
        s.puerto, s.nombre, s.log = puerto, nombre, d / f"{nombre}.log"
        lanza(nombre, [red, "puente", "--red", d / "red-cliente.json", "--datos", datos, "--puerto", puerto, *(["--pagar"] if pagar else [])], d)
        s.clave = espera(nombre, lambda: next((x.split("=")[1].strip() for x in s.log.read_text().splitlines() if "api_key" in x), None), 60)
        s.modelo = s.pide("GET", "/v1/models")[1]["data"][0]["id"]

    def pide(s, m, ruta, cuerpo=None):
        return pedir(m, f"http://127.0.0.1:{s.puerto}{ruta}", cuerpo, clave=s.clave)

    def pregunta(s, texto, largo, x=None):
        """Devuelve cuándo llegó el primer trozo, cuántos hubo y lo que cuenta el puente de la respuesta. Se puede mirar x mientras tanto."""
        q = {"model": s.modelo, "stream": True, "stream_options": {"include_usage": True}, "max_tokens": largo, "messages": [{"role": "user", "content": texto}]}
        r = urllib.request.Request(f"http://127.0.0.1:{s.puerto}/v1/chat/completions", data=json.dumps(q).encode(),
                                   headers={"Authorization": "Bearer " + s.clave, "Content-Type": "application/json"})
        x = {} if x is None else x
        x.update({"pedida": time.time(), "empieza": None, "trozos": 0, "extra": {}, "uso": {}})
        with urllib.request.urlopen(r, timeout=180) as f:
            for l in f:
                l = l.decode().strip()
                if not l.startswith("data: ") or l == "data: [DONE]":
                    continue
                j = json.loads(l[6:])
                if j.get("error"):
                    raise RuntimeError(j["error"])
                x["extra"], x["uso"] = j.get("red") or x["extra"], j.get("usage") or x["uso"]
                if (j.get("choices") or [{}])[0].get("delta", {}).get("content"):
                    x["empieza"] = x["empieza"] or time.time()
                    x["trozos"] += 1
        x["acaba"] = time.time()
        return x


def montar(a, d, m):
    """Cadena local, contratos, tres servidores con los nueve puestos y cuatro voluntarios."""
    red = pathlib.Path(a.red or d.parent / "red")
    if not red.exists():
        corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    lanza("anvil", [rc.ANVIL, "--port", rc.BASE + 444, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    espera("cadena local", lambda: rc.rpc("eth_chainId") == "0xa4b1", 30)
    serv = {}
    for i, (s, p) in enumerate({"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items()):
        r = corre([red, "claves", "--id", s, "--datos", d / s, "--puestos", p])
        serv[s] = {"url": f"http://127.0.0.1:{rc.BASE + i}", "publicas": json.loads(r.stdout), "pais": "ES"}
        rc.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    (d / "altas.json").write_text(json.dumps(serv))
    sillas = [None] * 9
    for s in serv.values():
        for n, x in s["publicas"]["puestos"].items():
            sillas[int(n)] = x
    empresa = "0x" + secrets.token_hex(20)
    (d / "clave-despliegue").write_text(rc.CLAVE_ANVIL)
    corre([red, "desplegar", "--perfil", "local", "--rpc", rc.RPC, "--clave-fichero", d / "clave-despliegue", "--asientos", ",".join(sillas),
           "--empresa", empresa, "--salida", d / "contratos.json", "--si", *{"ensayo": ["--dura-dias", "2"], "cerrada": ["--cerrada-dias", "365"], "normal": []}[m]], 180)
    ficheros = d / "ficheros"
    ficheros.mkdir()
    banco = "".join(json.dumps({"id": f"prueba-{i:04d}", "familia": "prueba", "idioma": "es", "enunciado": f"{i} + {i + 3}", "corrector": "numero",
                                "parametros": {"valor": 2 * i + 3}, "procedencia": {"fuente": "solo para probar la red"}, "nunca_entrenar": True}) + "\n"
                    for i in range(200)).encode()
    man = json.dumps(rc.manifiesto_falso()).encode()
    h = lambda b: hashlib.sha256(b).hexdigest()
    camp = {"v": 1, "nombre": "prueba local", "tipo": "intentos", "banco": h(banco), "n": 200, "intentos": 2, "max_fichas": 96, "manifiesto": h(man), "desde": 0}
    for n, b in (("banco.jsonl", banco), ("manifiesto.json", man), ("campana.json", json.dumps(camp).encode())):
        (ficheros / n).write_bytes(b)
    corre([sys.executable, "-B", RAIZ / "despliegue/componer.py", "--contratos", d / "contratos.json", "--servidores", d / "altas.json",
           "--manifiesto", ficheros / "manifiesto.json", "--campana", ficheros / "campana.json", "--rpc", rc.RPC, "--azar", "falso:gastar", "--empresa", empresa,
           "--responsable", "Prueba local", "--contacto", "prueba@localhost", "--contestan", "a", "--arbitros", "a", "--salida", d / "red.json"])
    R = json.loads((d / "red.json").read_text())
    # Quien pregunta parte de una sola puerta. Ella le nombra las demás, y cada pregunta entra por una cualquiera: hay una cola en cada puerta.
    (d / "red-cliente.json").write_text(json.dumps({**R, "puertas": [serv["b"]["url"]]}))
    for s, v in serv.items():
        rc.servidor(red, d, s, v, True)
    for s, v in serv.items():
        espera(f"servidor {s}", lambda: get(v["url"] + "/v1/salud") == b"ok", 90)
    cuentas = []
    for i in range(4):
        dn = d / f"nodo{i}"
        corre([red, "cartera", "crear", "--datos", dn, "--sin-contrasena"])
        cuentas.append(json.loads(corre([red, "cartera", "ver", "--datos", dn, "--json", "--red", d / "red.json"]).stdout)["cuenta"].lower())
        lanza(f"nodo{i}", [red, "nodo", "--red", d / "red.json", "--datos", dn, "--huecos", 2], d)
    return red, serv, R, cuentas


def camino(hojas, h):
    """(raíz, prueba) de una hoja, con el mismo árbol que mira el contrato."""
    l = sorted(hojas)
    t = [b""] * (len(l) - 1) + l[::-1]
    for i in range(len(l) - 2, -1, -1):
        t[i] = c2.keccak(b"".join(sorted((t[2 * i + 1], t[2 * i + 2]))))
    i, p = t.index(h, len(l) - 1), []
    while i:
        p.append(t[i + 1 if i % 2 else i - 1])
        i = (i - 1) // 2
    return "0x" + t[0].hex(), p


def cobrar_sello(que, R, k, texto, e):
    """El sello es una hoja del árbol. ¿Qué pasa si alguien lo presenta en el contrato para cobrarlo?"""
    sello = "0x" + hashlib.sha256(b"rv1/sello" + hashlib.sha256(texto.encode()).digest()).digest()[12:].hex()
    pagos = [x.split() for x in texto.splitlines() if x[0] == "p"]
    hoja = c2.hoja(e, sello, 0, 0)
    raiz, prueba = camino([c2.hoja(e, x[1], int(x[3]), int(x[4])) for x in pagos] + [hoja], hoja)
    publicada = lambda: k.crudo("caja", "epocas(uint32)", e)
    paso(f"[{que}] la raíz de la cadena sale del texto entero", publicada()[:66] == raiz, raiz, publicada()[:66])
    resto = lambda: int(publicada()[66:130], 16)
    espera("cobran todas las cuentas", lambda: resto() == 0, 120, 1)
    pal = lambda n: n.to_bytes(32, "big")

    def orden(nuevas):
        d = c2.keccak(b"cobrar((uint32,address,uint256,uint256,bytes32[])[])")[:4] + pal(32) + pal(1) + pal(32)
        d += pal(e) + c2.dir_(sello).rjust(32, b"\0") + pal(nuevas) + pal(0) + pal(160) + pal(len(prueba)) + b"".join(prueba)
        return {"from": rc.rpc("eth_accounts")[0], "to": R["contratos"]["caja"], "data": "0x" + d.hex()}
    ver = lambda: {**{x: k.leer("caja", f"{x}(address)", sello) for x in ("semanas", "ganado")}, "merito": k.leer("liquidador", "meritoDe(address)", sello),
                   "monedas": k.leer("moneda", "balanceOf(address)", sello),
                   "por pagar": k.leer("caja", "comprometido()"), "creadas": k.leer("moneda", "acunado()")}
    try:
        rc.rpc("eth_call", orden(1), "latest")
        mal = "aceptado"
    except Exception as x:
        mal = str(x)
    paso(f"[{que}] el sello no cobra ni una moneda", mal != "aceptado", "rechazado", mal[:200])
    antes = ver()
    tx = rc.rpc("eth_sendTransaction", orden(0))
    r = espera("la transacción del sello", lambda: rc.rpc("eth_getTransactionReceipt", tx), 30)
    despues, marcada = ver(), k.leer("caja", "cobrada(uint32,address)", e, sello)
    paso(f"[{que}] presentar el sello no da monedas, ni mérito, ni toca lo de nadie", r["status"] == "0x1" and marcada == 1 and despues == antes
         and not any(despues[x] for x in ("semanas", "merito", "ganado", "monedas")), antes, (r["status"], marcada, despues))
    print(f"  presentarlo gasta {int(r['gasUsed'], 16)} de gas de quien lo presenta, apunta el sello como cobrado y deja {len(r['logs'])} avisos con cantidad 0", flush=True)


def una(a, d, m):
    t0 = time.time()
    ensayo, abierta, que = m == "ensayo", m == "normal", {"ensayo": "moneda de ENSAYO", "cerrada": "moneda cerrada", "normal": "moneda abierta"}[m]
    print(f"\n== {que}. SIMULACIÓN en una sola máquina: cadena local, azar de prueba e IA de mentira ==", flush=True)
    d.mkdir(parents=True)
    red, serv, R, cuentas = montar(a, d, m)
    k = c2.Cadena(R)
    fin, ya = k.leer("moneda", "FIN()"), k.leer("moneda", "abiertaEn(uint256)", int(time.time()))
    paso(f"[{que}] la moneda es la que toca", ((fin != 0), ya) == (ensayo, abierta) and R["contratos"]["fin"] == fin, (ensayo, abierta), (fin, ya))
    contesta = serv["a"]["publicas"]["nodo"].lower()
    puerta, puestos = serv["b"]["url"], [p["url"] for p in R["puestos"]]
    yo, mia = cuentas[0], d / "nodo0"
    saldo = lambda c: k.leer("moneda", "balanceOf(address)", c)
    cargado = lambda: k.leer("moneda", "cargado(address)", yo)
    credito = lambda u=puerta: (lambda v: int(v) if v is not None else None)(pedir("GET", f"{u}/v1/cuentas/{yo}")[1].get("credito"))
    print(f"  todo encendido a los {time.time() - t0:.0f} s; espero a que alguien gane monedas", flush=True)
    espera("la primera cuenta cobra", lambda: saldo(yo) >= 20 * MONEDA, 600, 1)
    print(f"  la cuenta que va a gastar tiene {saldo(yo) / MONEDA:.0f} monedas a los {time.time() - t0:.0f} s", flush=True)

    # 1. Recargar sin tener ETH: la persona firma y una puerta lo entrega.
    eth = int(rc.rpc("eth_getBalance", yo, "latest"), 16)
    antes = saldo(yo)
    e = json.loads(corre([red, "cartera", "recargar", "5", "--si", "--solo-firmar", "--datos", mia, "--red", d / "red.json"]).stdout)
    orden = {x: e[x] for x in ("de", "valor", "desde", "hasta", "numero", "firma")}
    n, r = pedir("POST", puerta + "/v1/recargas", orden)
    paso(f"[{que}] recarga por una puerta sin tener ETH", n == 200 and eth == 0 and r.get("tx", "").startswith("0x") and cargado() == 5 * MONEDA and antes - saldo(yo) >= 0,
         "200, transacción y 5 monedas recargadas", (n, r, eth, cargado()))
    n2, r2 = pedir("POST", puerta + "/v1/recargas", orden)
    n3, r3 = pedir("POST", serv["c"]["url"] + "/v1/recargas", orden)
    paso(f"[{que}] repetir la recarga no hace daño, tampoco por otra puerta", n2 == n3 == 200 and r2 == r and cargado() == 5 * MONEDA, "sigue en 5 monedas", (n2, r2, n3, r3, cargado()))
    mala = {**orden, "valor": str(6 * MONEDA)}
    n4, r4 = pedir("POST", puerta + "/v1/recargas", mala)
    paso(f"[{que}] una recarga con la cantidad cambiada se rechaza", (n4, r4.get("error")) == (401, "firma"), "401 firma", (n4, r4))
    v = espera("se ve el crédito", lambda: credito() if credito() == 5 * MONEDA else None, 30)
    paso(f"[{que}] el crédito se ve en la cuenta", v == 5 * MONEDA and credito(serv["c"]["url"]) == v, 5 * MONEDA, v)

    # 2. La pregunta pagada pasa antes que las que ya esperaban.
    gratis = [Puente(red, d, f"puente-gratis{i}", d / f"empresa{i}", rc.BASE + 500 + i) for i in range(2)]
    paga = Puente(red, d, "puente-paga", mia, rc.BASE + 510, pagar=True)
    paso(f"[{que}] el puente dice quién paga y cuánto crédito hay", "Crédito: 5" in paga.log.read_text(), "Crédito: 5", paga.log.read_text()[-400:])
    espera("primera respuesta", lambda: gratis[0].pregunta("1 2 3", 8)["trozos"] > 0, 90, 2)
    largo = 100

    def adelanta():
        """Una respuesta larga tiene ocupado al equipo unos seis segundos. Detrás se ponen tres sin pagar, cada una por la puerta que le toque, y la última, la pagada."""
        res, hilos = {}, []

        def lanzar(nombre, p, n):
            res[nombre] = {}
            hilos.append(threading.Thread(target=p.pregunta, args=("1 2 3 4 5 6 7 8 9 10", n, res[nombre])))
            hilos[-1].start()
        lanzar("larga", gratis[0], 400)
        espera("empieza la larga", lambda: res["larga"].get("empieza"), 60, 0.05)
        for i in range(3):
            lanzar(f"gratis{i}", gratis[i % 2], largo)
            time.sleep(0.15)
        time.sleep(0.5)
        lanzar("paga", paga, largo)
        for h in hilos:
            h.join(180)
        orden_real = sorted(res, key=lambda x: res[x].get("empieza") or 1e18)
        margen = res["larga"].get("acaba", 0) - res["paga"]["pedida"]
        # Si no adelantara, tras la larga empezaría una de las otras.
        return res, margen > 0 and orden_real[:2] == ["larga", "paga"] and all(x.get("trozos") for x in res.values()), (orden_real, f"{margen:.1f} s")
    res, bien, visto = adelanta()
    paso(f"[{que}] la pregunta pagada adelanta a las que esperaban", bien, "la primera tras la larga, preguntada mientras seguía la larga", visto)
    print(f"  la pagada llegó la última; el equipo siguió ocupado {visto[1]} después de preguntar", flush=True)
    fichas = res["paga"]["uso"].get("completion_tokens") or 0
    paso(f"[{que}] se pagan las fichas que tuvo la respuesta, ni una más", 0 < res["paga"]["extra"].get("fichas_pagadas", 0) == fichas <= largo, fichas, res["paga"]["extra"])

    # 3. El vale llega a los puestos y el crédito baja.
    def vales():
        l = []
        for u in puestos:
            ids = []
            for ep in range(max(0, ahora_epoca(R) - 1), ahora_epoca(R) + 1):
                ids += json.loads(get(f"{u}/v1/finales?epoca={ep}&tipo=vale"))["ids"]
            l.append(tuple(sorted(ids)))
        return l
    lv = espera("el vale es final en seis puestos", lambda: (lambda l: l if sum(len(x) == 1 for x in l) >= 6 else None)(vales()), 40)
    vid = max(set(lv), key=lv.count)[0]
    cuerpo = json.loads(c2.b64(json.loads(get(f"{puestos[1]}/v1/objetos/{vid}"))["c"]))
    acuses = len(json.loads(get(f"{puestos[1]}/v1/finales/{vid}"))["acuses"])
    epoca = c2.Cuentas(R, {}, {}, [], None, []).epoca(cuerpo["turno"])
    paso(f"[{que}] el vale es final con seis acuses o más y dice su turno", acuses >= 6 and cuerpo["fichas"] == fichas and cuerpo["cuenta"] == yo and cuerpo["nodo"] == contesta,
         "vale de la cuenta, el equipo y las fichas de verdad", (acuses, cuerpo))
    gasto = fichas * FICHA
    v = espera("baja el crédito", lambda: credito() if credito() == 5 * MONEDA - gasto else None, 40)
    paso(f"[{que}] el crédito baja en cuanto el vale es final", v == 5 * MONEDA - gasto, 5 * MONEDA - gasto, v)

    # 4. Recargas diminutas justo cuando se cierran las cuentas: cada puesto lee la cadena en otro momento.
    print(f"  vale de {fichas} fichas en la época {epoca}; espero a que se cierre", flush=True)
    dia, gen = R["perfil"]["dia"], R["contratos"]["genesis"]
    madura = gen + (epoca + 1) * 7 * dia + 30 * dia
    parar, hechas = threading.Event(), []

    def goteo():
        while time.time() < madura - 1 and not parar.is_set():
            time.sleep(0.2)
        for u in (serv["a"]["url"], serv["c"]["url"], puerta, serv["a"]["url"], serv["c"]["url"]):
            if parar.is_set():
                return
            x = json.loads(corre([red, "cartera", "recargar", "1", "--si", "--solo-firmar", "--datos", mia, "--red", d / "red.json"]).stdout)
            hechas.append(pedir("POST", u + "/v1/recargas", {y: x[y] for y in orden}))
    g = threading.Thread(target=goteo)
    g.start()
    base = puestos[1]
    espera(f"se paga la época {epoca}", lambda: k.leer("caja", "epocas(uint32)", epoca) != 0, 420, 1)
    parar.set()
    g.join(60)
    buenas = sum(n == 200 for n, _ in hechas)
    print(f"  época {epoca} pagada a los {time.time() - t0:.0f} s, con {buenas} recargas de una moneda durante el cierre", flush=True)
    paso(f"[{que}] unas recargas en pleno cierre no bloquean las cuentas", buenas >= 2 and cargado() == (5 + buenas) * MONEDA, "al menos 2 recargas y la época pagada", (hechas, cargado()))

    # 5. Lo gastado: 30 % destruido y 70 % para quien contestó si la moneda está abierta; si no, destruido entero.
    texto = espera("el resumen", lambda: get(f"{base}/v1/epocas/{epoca}/resumen").decode(), 60)
    lineas = [x.split() for x in texto.splitlines()]
    linea_c = [x for x in lineas if x[0] == "c"]
    paso(f"[{que}] el resumen dice lo recargado y lo gastado por la cuenta", len(linea_c) == 1 and linea_c[0][1] == yo and int(linea_c[0][3]) == gasto and int(linea_c[0][2]) >= 5 * MONEDA
         and f" uso={gasto} " in texto.split("\n")[0], f"c {yo} … {gasto}", linea_c)
    creadas, quedan = k.leer("moneda", "acunado()"), k.leer("moneda", "totalSupply()")
    quema = gasto * 30 // 100 if abierta else gasto
    paso(f"[{que}] se destruye {'el 30 %' if abierta else 'todo lo gastado'}", creadas - quedan == quema, quema, creadas - quedan)
    if not abierta:
        paso(f"[{que}] nadie recibe lo gastado", saldo(contesta) == 0 and all(x[4] == "0" for x in lineas if x[0] == "p"), 0, saldo(contesta))
    else:
        v = espera("cobra quien contestó", lambda: saldo(contesta) or None, 90)
        paso(f"[{que}] el 70 % llega a la cuenta del equipo que contestó", v == gasto - quema, gasto - quema, v)

    # 6. Dos programas distintos rehacen las cuentas y dan lo mismo.
    r = corre([red, "comprobar", "--red", d / "red.json", "--epoca", epoca], 300, mal=True)
    paso(f"[{que}] red comprobar da lo mismo que la cadena", r.returncode == 0 and "Gastado en preguntas" in r.stdout, 0, r.stdout[-500:] + r.stderr[-500:])
    for u in (puestos[1], puestos[5]):
        r = corre([sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", d / "red.json", "--puesto", u, "--epoca", epoca], 600, mal=True)
        paso(f"[{que}] el segundo calculador da lo mismo ({u[-2:]})", r.returncode == 0 and "gastado en preguntas" in r.stdout, 0, r.stdout[-500:] + r.stderr[-500:])
    cobrar_sello(que, R, k, texto, epoca)
    v = espera("crédito tras el cierre", lambda: credito() if credito() == cargado() - gasto else None, 60)
    paso(f"[{que}] tras cerrar, el crédito es lo recargado menos lo gastado", v == cargado() - gasto, cargado() - gasto, v)
    if ensayo:  # con las cuentas ya hechas, otras cinco: cada pregunta entra por una puerta cualquiera, y una sola vez podría salir bien por suerte
        veces = [adelanta()[1:] for _ in range(5)]
        paso(f"[{que}] y otras cinco veces", all(x for x, _ in veces), "las cinco", veces)
    print(f"  terminado a los {time.time() - t0:.0f} s", flush=True)


def ahora_epoca(R):
    return int((time.time() - R["contratos"]["genesis"]) // (7 * R["perfil"]["dia"]))


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--moneda", default="todas", choices=["ensayo", "cerrada", "normal", "todas"])
    ap.add_argument("--conservar", action="store_true")
    ap.add_argument("--dir", default="")
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=9101, help="primer puerto")
    a = ap.parse_args()
    t0 = time.time()
    os.environ["RED_FALSO_LARGAS"] = "1"  # que la respuesta que ocupa al equipo no acabe por sorteo antes de tiempo
    d = pathlib.Path(a.dir or f"/tmp/gastar-{int(t0)}")
    d.mkdir(parents=True, exist_ok=True)
    for i, m in enumerate(["ensayo", "cerrada", "normal"] if a.moneda == "todas" else [a.moneda]):
        rc.BASE = a.puertos + i * 20
        rc.RPC = f"http://127.0.0.1:{rc.BASE + 444}"
        una(a, d / m, m)
        for p in reversed(rc.vivos):
            rc.para(p)
        rc.vivos.clear()
    rc.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "IA de mentira"])


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(rc.vivos):
            rc.para(p, rc.signal.SIGKILL)
