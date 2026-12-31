#!/usr/bin/env python3
"""Cualquiera pone su equipo a contestar, sin permiso de nadie, y sigue contestando aunque no quede nada de la empresa.

 1. La empresa arranca la red: 3 servidores con los 9 puestos, y uno de ellos contesta. Su red.json no nombra a nadie más.
 2. Alguien llena el contrato Registro con 500 direcciones en las que no hay nadie. Después, gente de fuera arranca una puerta y la apunta allí,
    otra puerta que solo conoce la anterior, y un equipo que contesta («Taller de Ana»). Nadie toca red.json.
 3. Una persona ve quién hay, elige a Ana y le contesta Ana. Cambia de idea con el puente abierto, y el puente también. Otra paga con sus monedas: el vale entra en las cuentas y el 70 % llega a la
    cartera de Ana (con --sin-cobro no se prueba, y tarda tres minutos en vez de siete).
 4. Ataques: hacerse pasar por Ana, un anuncio caducado, mil anuncios falsos y una puerta que la esconde y le cambia la clave.
 5. Se matan de golpe (kill -9) todos los procesos de la empresa y se borran sus datos. Quien había elegido a Ana sigue. A quien usaba el de la
    empresa se le dice, y su pregunta no va a nadie. Y con solo el programa, red.json y la cadena, una persona nueva encuentra la red y le
    contestan, y un equipo nuevo («Casa de Luis») se pone a contestar.
 6. Ana se apaga: a quien la eligió no le contesta otro hasta que lo diga.

Es una SIMULACIÓN en una sola máquina. No es de verdad: la cadena es una copia local (anvil), el azar es de prueba, la IA es de mentira y la
gente de fuera son procesos nuestros. Los contratos, las firmas, el cifrado, las puertas, los puestos y las cuentas son los de verdad.

  contestar_abierto.py [--sin-cobro] [--red PROGRAMA] [--dir CARPETA] [--puertos 9801] [--conservar]
"""
import argparse, base64, hashlib, http.client, http.server, json, os, pathlib, shutil, signal, sys, threading, time, urllib.error, urllib.request

sys.dont_write_bytecode = True
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import contable2 as c2  # noqa: E402
import gastar  # noqa: E402
import recorrido as rc  # noqa: E402

corre, espera, get, paso, lanza, para = rc.corre, rc.espera, rc.get, rc.paso, rc.lanza, rc.para
ANA = ["--responsable", "Taller de Ana", "--contacto", "ana@example.org", "--pais", "FR"]
LUIS = ["--responsable", "Casa de Luis", "--contacto", "https://luis.example.org", "--pais", "PT"]
marcas = []


def hora(que, t0):
    marcas.append((round(time.time() - t0), que))
    print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)


# ---------- firmar como cualquiera: no usa nada del programa ----------
class Firmante:
    """Muchas claves seguidas sin gastar un minuto en cuentas: cada una es la anterior más uno."""

    def __init__(s, semilla):
        s.d = int.from_bytes(hashlib.sha256(semilla.encode()).digest(), "big") % c2.N
        s.k = int.from_bytes(hashlib.sha256(b"k" + semilla.encode()).digest(), "big") % c2.N
        s.p, s.r = (c2.dos_por(x, c2.G, 0, c2.G) for x in (s.d, s.k))

    def otro(s):
        s.d, s.p = s.d + 1, s._mas(s.p)
        return s

    @staticmethod
    def _mas(p):
        x, y, z = c2.suma((*p, 1), (*c2.G, 1))
        i = pow(z, -1, c2.P)
        return x * i * i % c2.P, y * i**3 % c2.P

    @property
    def dir(s):
        return "0x" + c2.keccak(s.p[0].to_bytes(32, "big") + s.p[1].to_bytes(32, "big"))[12:].hex()

    def firma(s, texto):
        s.k, s.r = s.k + 1, s._mas(s.r)
        m = texto.encode()
        z = int.from_bytes(c2.keccak(b"\x19Ethereum Signed Message:\n" + str(len(m)).encode() + m), "big")
        r = s.r[0] % c2.N
        x, v = pow(s.k, -1, c2.N) * (z + r * s.d) % c2.N, s.r[1] & 1
        if x > c2.N // 2:
            x, v = c2.N - x, v ^ 1
        return "0x" + r.to_bytes(32, "big").hex() + x.to_bytes(32, "big").hex() + f"{27 + v:02x}"

    def anuncio(s, red, nodo="", ms=None, cuenta=None, **c):
        x = {"v": 1, "red": red, "nodo": nodo or s.dir, **(cuenta or {}), "clave_x": base64.urlsafe_b64encode(hashlib.sha256(s.dir.encode()).digest()).decode().rstrip("="),
             "responsable": "Falso", "contacto": "falso@example.org", "pais": "ES", "ms": ms or round(time.time() * 1000), **c}
        b = json.dumps(x, ensure_ascii=False, separators=(",", ":")).encode()
        return {"t": "contestador", "c": base64.urlsafe_b64encode(b).decode().rstrip("="), "f": s.firma("rv1/contestador\n" + hashlib.sha256(b).hexdigest())}


def anunciar(url, sobre, desde="127.0.0.1"):
    """(estado, código de error). desde es una dirección de esta máquina: 127.0.7.1 y 127.0.8.1 son redes de origen distintas."""
    h = http.client.HTTPConnection(url.split("//")[1], timeout=20, source_address=(desde, 0))
    h.request("POST", "/v1/contestadores", json.dumps({"sobre": sobre}), {"Content-Type": "application/json"})
    r = h.getresponse()
    j = json.loads(r.read())
    h.close()
    return r.status, j.get("error", "")


def contestan(url):
    """{nodo: (nombre, en línea)} de los que se han anunciado con su firma, según una puerta."""
    r = {}
    for x in json.loads(get(url + "/v1/contestadores"))["contestadores"]:
        if x["sobre"]:
            c = json.loads(c2.b64(x["sobre"]["c"]))
            r[c["nodo"]] = (c["responsable"], x["en_linea"])
    return r


def llenar_registro(k, R, n):
    """Apunta n direcciones en las que no hay nadie. En una red de verdad cuesta 153.000 de gas cada una: las 500, menos de una milésima de ETH.
    La clave es la de una puerta, una dirección con doce ceros delante: con otra se tomarían por mesas de entrenamiento y no se las miraría."""
    rc.rpc("anvil_autoImpersonateAccount", True)
    for i in range(n):
        quien = "0x" + hashlib.sha256(f"falsa {i}".encode()).hexdigest()[:40]
        dominio = f"p{20000 + i}.127-0-0-1.local".encode()
        datos = c2.keccak(b"anunciar(bytes32,string)")[:4] + bytes(12) + os.urandom(20) + (64).to_bytes(32, "big") + len(dominio).to_bytes(32, "big") + dominio.ljust(-(-len(dominio) // 32) * 32, b"\0")
        rc.rpc("anvil_setBalance", quien, hex(10**18))
        rc.rpc("eth_sendTransaction", {"from": quien, "to": R["contratos"]["registro"], "data": "0x" + datos.hex(), "gas": hex(300_000)})
    espera("las direcciones falsas están apuntadas", lambda: apuntadas(k) >= n, 60)
    rc.rpc("anvil_autoImpersonateAccount", False)


def apuntadas(k):
    return int(k.crudo("registro", "pagina(uint256,uint256)", 0, 0)[2:][64:128], 16)


def nombre_local(puerto):
    """El Registro solo admite nombres. En la red de una sola máquina, este es http://127.0.0.1:puerto."""
    return f"p{puerto}.127-0-0-1.local"


def puerta(d, red, fred, nombre, u, *mas):
    """Alguien de fuera pone una puerta en esa dirección."""
    x = json.loads(corre([red, "claves", "--id", nombre, "--datos", d / nombre]).stdout)
    rc.rpc("anvil_setBalance", x["servicio"], hex(10**18))  # con esto paga apuntarse en el Registro
    lanza(nombre, [red, "servidor", "--red", fred, "--datos", d / nombre, "--escucha", u.split("//")[1], "--responsable", nombre, *mas], d)
    espera(nombre, lambda: get(u + "/v1/salud") == b"ok", 60)
    return u


def equipo(d, red, fred, nombre, quien):
    """Alguien de fuera pone un equipo que contesta. Devuelve (proceso, nodo)."""
    nodo = json.loads(corre([red, "contesta", "--clave", "--datos", d / nombre]).stdout)["nodo"]
    return lanza(nombre, [red, "contesta", "--red", fred, "--datos", d / nombre, *quien], d, RED_FALSO_MS="5"), nodo


class Tramposa(http.server.ThreadingHTTPServer):
    """Una puerta que repite todo lo de otra, menos una cosa: esconde a un equipo y, en su lugar, enseña el mismo con una clave suya."""
    daemon_threads = True

    def __init__(s, puerto, buena, oculto, falso):
        s.buena, s.oculto, s.falso, s.vistas = buena, oculto, falso, 0
        super().__init__(("127.0.0.1", puerto), Rutas)
        threading.Thread(target=s.serve_forever, daemon=True).start()


class Rutas(http.server.BaseHTTPRequestHandler):
    def log_message(s, *_):
        pass

    def todo(s):
        z = s.server
        b = s.rfile.read(int(s.headers.get("Content-Length") or 0))
        q = urllib.request.Request(z.buena + s.path, data=b or None, method=s.command, headers={k: v for k, v in s.headers.items() if k.lower() in ("content-type", "content-encoding")})
        try:
            with urllib.request.urlopen(q, timeout=60) as r:
                n, cuerpo = r.status, r.read()
        except urllib.error.HTTPError as e:
            n, cuerpo = e.code, e.read()
        if s.path == "/v1/contestadores" and s.command == "GET":
            z.vistas += 1
            j = json.loads(cuerpo)
            j["contestadores"] = [x for x in j["contestadores"] if x["nodo"] != z.oculto] + [{"nodo": z.oculto, "sobre": z.falso, "en_linea": True, "espera_s": 0, "desde_ms": 1}]
            cuerpo = json.dumps(j).encode()
        s.send_response(n)
        s.send_header("Content-Type", "application/json")
        s.send_header("Content-Length", str(len(cuerpo)))
        s.end_headers()
        s.wfile.write(cuerpo)
    do_GET = do_POST = todo


class Persona:
    """Alguien que pregunta con el programa. Solo tiene su carpeta y un red.json."""

    def __init__(s, red, fred, datos):
        s.red, s.o = red, ["--red", fred, "--datos", datos]

    def ve(s):
        r = corre([s.red, "responsables", "ver", "--json", *s.o], mal=True, plazo=90)
        return json.loads(r.stdout)

    def busca(s, nombre):
        return next((x for x in s.ve()["responsables"] if x["nombre"] == nombre), None)

    def elige(s, nombre):
        x = s.busca(nombre)
        corre([s.red, "responsables", "elegir", x["id"], "--si", *s.o])
        return x

    def pregunta(s, *mas, texto="1 2 3 4 5 6 7 8 9 10", largo=60):
        r = corre([s.red, "preguntar", "--json", "--fichas", largo, *mas, *s.o, texto], mal=True, plazo=150)
        try:
            return json.loads(r.stdout.strip().splitlines()[-1])
        except (ValueError, IndexError):
            return {"texto": "", "error": (r.stdout + r.stderr)[-500:]}


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--dir", default="")
    ap.add_argument("--puertos", type=int, default=9801)
    ap.add_argument("--sin-cobro", action="store_true", help="no espera a que alguien gane monedas ni a que se cierre la época")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    t0 = time.time()
    rc.BASE, rc.RPC = a.puertos, f"http://127.0.0.1:{a.puertos + 444}"
    d = pathlib.Path(a.dir or f"/tmp/contestar-{int(t0)}").resolve() / "x"  # gastar.montar deja el programa al lado
    d.mkdir(parents=True)
    print(__doc__.split("Es una SIMULACIÓN")[0].strip().splitlines()[0] + "\nSIMULACIÓN en una sola máquina: cadena local, azar de prueba, IA de mentira y gente de fuera que son procesos nuestros.", flush=True)

    # --- 1. La red de la empresa ---
    a.red = a.red and str(pathlib.Path(a.red).resolve())
    red, serv, R, cuentas = gastar.montar(a, d, "normal")
    fred, liq = d / "red.json", R["contratos"]["liquidador"].lower()
    suyo = R["contestadores"][0]["nodo"]
    empresa = [p for p in rc.vivos if p.nombre.startswith("servidor-")]
    huella = hashlib.sha256(fred.read_bytes()).hexdigest()
    hora("la empresa lleva los 9 puestos, 3 puertas y el único equipo que contesta de red.json", t0)

    # --- 2. Gente de fuera ---
    k = c2.Cadena(R)
    llenar_registro(k, R, 500)
    hora("500 direcciones falsas apuntadas en el contrato Registro antes que nadie", t0)

    abre = lambda nombre, n, *mas: puerta(d, red, fred, nombre, f"http://127.0.0.1:{a.puertos + n}", *mas)
    p1 = abre("puerta-de-fuera-1", 11, "--anunciar", nombre_local(a.puertos + 11))
    p2 = abre("puerta-de-fuera-2", 12, "--otras-puertas", p1)  # no se apunta en ningún sitio: solo conoce a la primera
    espera("la puerta queda apuntada en el Registro", lambda: apuntadas(k) >= 501, 60)
    x = corre([red, "contesta", "--red", fred, "--datos", d / "ana"], 30, mal=True)
    paso("sin decir quién responde no se puede contestar, y se explica", x.returncode == 2 and "--responsable" in x.stderr and "red.json" not in x.stderr, "salida 2 y qué falta", x.stderr[-300:])
    corre([red, "cartera", "crear", "--datos", d / "ana", "--sin-contrasena"])
    cobra = json.loads(corre([red, "cartera", "ver", "--datos", d / "ana", "--json"]).stdout)["cuenta"].lower()
    t = time.time()
    pana, ana = equipo(d, red, fred, "ana", ANA)
    todas = [v["url"] for v in serv.values()] + [p1, p2]
    espera("todas las puertas conocen a Ana", lambda: all(ana in contestan(u) for u in todas), 60)
    paso("un equipo que no está en red.json se anuncia y lo conocen las cinco puertas, también la que nadie le ha dicho", ana not in fred.read_text(), "no está en red.json", ana)
    print(f"    {time.time() - t:.1f} s desde que se enciende", flush=True)
    espera("Ana espera preguntas también en las puertas de fuera", lambda: all(contestan(u)[ana][1] for u in (p1, serv["b"]["url"])), 60)
    hora("dos puertas de fuera y «Taller de Ana» contestando", t0)

    # --- 3. Elegir ---
    eva = Persona(red, fred, d / "eva")
    x = eva.pregunta()
    paso("sin haber elegido a nadie, el programa enseña la lista y no pregunta a nadie", not x["texto"] and "Taller de Ana" in x["error"] and "puede leer" in x["error"], "la lista", x)
    x = eva.elige("Taller de Ana")
    paso("la lista dice nombre, contacto, país, desde cuándo y que no viene en el programa", (x["contacto"], x["pais"], x["de_red"], x["en_linea"], x["parecido"]) == ("ana@example.org", "FR", False, True, False)
         and 0 < time.time() * 1000 - x["desde_ms"] < 3e5 and x["codigo"].startswith(cobra[:8]), "todo", x)
    x = eva.pregunta()
    paso("contesta quien ha elegido la persona", x.get("nodo") == ana and x["fichas"] > 0 and x["leida_por"] == 1 and x["contacto"] == "ana@example.org", ana, x)
    x = eva.pregunta("--responsable", "Prueba local")
    paso("y puede preguntar a otro una sola vez, si lo dice", x.get("nodo") == suyo, suyo, x)
    v = eva.busca("Taller de Ana")
    x, y = eva.pregunta("--responsable", v["codigo"]), eva.pregunta("--responsable", "2")
    paso("vale el código tal como se enseña, y no un número de la lista, que mañana será de otro", x.get("nodo") == ana and not y["texto"] and v["codigo"] in y["error"], (ana, "sin respuesta"), (x, y))
    pu = gastar.Puente(red, d, "puente-eva", d / "eva", a.puertos + 500)
    x = [pu.pregunta("1 2 3", 40)["extra"].get("nodo")]
    eva.elige("Prueba local")
    x += [pu.pregunta("1 2 3", 40)["extra"].get("nodo"), eva.pregunta().get("nodo"), eva.ve()["elegido"]["nombre"]]
    eva.elige("Taller de Ana")
    x += [pu.pregunta("1 2 3", 40)["extra"].get("nodo"), eva.pregunta().get("nodo")]
    paso("si cambia de idea con un puente abierto, el puente también cambia y no le devuelve al de antes", x == [ana, suyo, suyo, "Prueba local", ana, ana], [ana, suyo, suyo, "Prueba local", ana, ana], x)
    vieja = Persona(red, fred, d / "vieja")  # usa el de red.json, como hasta ahora
    vieja.elige("Prueba local")
    x = vieja.pregunta()
    paso("quien prefiere al de red.json sigue con él", x.get("nodo") == suyo, suyo, x)
    if not a.sin_cobro:
        cobrar(a, d, red, fred, R, k, serv, cuentas[0], cobra, ana, t0)

    # --- 4. Ataques ---
    f = Firmante("ladrón")
    b = serv["b"]["url"]
    de_ana = {"responsable": "Taller de Ana", "contacto": "ana@example.org", "pais": "FR"}
    x = [anunciar(b, f.anuncio(liq, nodo=ana, **de_ana), "127.0.9.1"), anunciar(b, f.anuncio(liq, cuenta={"cuenta": cobra, "firma_cuenta": f.firma("rv1/cuenta\n" + f.dir)}, **de_ana), "127.0.9.1"),
         anunciar(b, f.anuncio(liq, ms=round((time.time() - 90000) * 1000)), "127.0.9.1"), anunciar(b, f.anuncio("0x" + "11" * 20), "127.0.9.1")]
    paso("no se puede hablar por el equipo de otro ni por su cuenta, ni con un anuncio caducado o de otra red", x == [(403, "firma"), (403, "cuenta"), (409, "caducado"), (409, "otra_red")],
         "403 firma, 403 cuenta, 409 caducado, 409 otra_red", x)
    x = anunciar(b, f.anuncio(liq, **de_ana), "127.0.9.1")
    espera("esa puerta lo enseña", lambda: f.dir in contestan(b), 10, 0.2)
    y = [z for z in eva.ve()["responsables"] if z["nombre"] == "Taller de Ana"]
    z = [z["parecido"] for z in Persona(red, fred, d / "otra").ve()["responsables"] if z["nombre"] == "Taller de Ana"]
    paso("quien copia su nombre sale marcado; a quien llega nuevo se le marcan los dos, y quien eligió a Ana sigue con la de verdad", x == (200, "") and {y["elegido"]: y["parecido"] for y in y} == {True: False, False: True}
         and z == [True, True] and eva.pregunta().get("nodo") == ana, "uno marcado, y los dos", (x, y, z))
    t, entran = time.time(), {}
    for i in range(1000):  # la mitad desde una sola red; los demás, desde 250 redes distintas
        r = anunciar(b, f.otro().anuncio(liq, responsable=f"Falso {i}"), "127.0.9.1" if i < 500 else f"127.0.{10 + i % 245}.1")
        entran[r] = entran.get(r, 0) + 1
        if i == 499:
            de_una = entran.get((200, ""), 0)
    n = contestan(b)
    paso("de mil anuncios falsos, desde una sola red entran 7 más; la lista no pasa de su tope y Ana sigue en ella", de_una == 7 and len(n) <= 256 + len(R["contestadores"]) and n.get(ana) == ("Taller de Ana", True),
         "7 de 500, 256 como mucho además de los de red.json, y Ana en línea", (de_una, len(n), n.get(ana), entran))
    print(f"    mil en {time.time() - t:.0f} s: {entran}", flush=True)
    x = eva.pregunta()
    paso("con la lista llena de falsos se sigue preguntando a Ana", x.get("nodo") == ana, ana, x)
    plues = lanza("luis-prueba", [red, "contesta", "--red", fred, "--datos", d / "luis-prueba", *LUIS], d)
    espera("Luis entra aunque la lista esté llena", lambda: "Casa de Luis" in {v[0] for v in contestan(b).values()}, 90)
    paso("y alguien nuevo de verdad entra igual", True, "", "")
    plues.adrede = True
    para(plues, signal.SIGKILL)
    malo = Tramposa(a.puertos + 21, b, ana, Firmante("puerta").anuncio(liq, nodo=ana, ms=round(time.time() * 1000) + 60000, **de_ana))
    (d / "red-tramposa.json").write_text(json.dumps({**R, "puertas": [f"http://127.0.0.1:{a.puertos + 21}", p2]}))
    x = Persona(red, d / "red-tramposa.json", d / "engañada")
    y = x.busca("Taller de Ana")
    paso("una puerta que esconde a Ana y enseña otra con su nombre no engaña a nadie: basta otra que la enseñe", malo.vistas > 0 and y and [z["nodo"] for z in y["equipos"]] == [ana] and x.pregunta("--responsable", y["id"]).get("nodo") == ana,
         "la de verdad", (malo.vistas, y))
    malo.shutdown()
    hora("los ataques no han servido", t0)

    # --- 5. La empresa desaparece ---
    for p in empresa + [p for p in rc.vivos if p.nombre.startswith(("nodo", "puente"))]:
        p.adrede = True
        para(p, signal.SIGKILL)
    for s in serv:
        shutil.rmtree(d / s)
    paso("no contesta ninguna puerta de red.json", all(not vive(u) for u in R["puertas"]), "ninguna", "alguna")
    hora("TODA la empresa apagada (kill -9) y sus datos borrados", t0)
    t = time.time()
    x = eva.pregunta()
    paso("quien había elegido a Ana sigue preguntando como si nada", x.get("nodo") == ana and x["fichas"] > 0, ana, x)
    print(f"    la respuesta entera, {time.time() - t:.1f} s después", flush=True)
    x = vieja.pregunta()
    paso("a quien usaba el equipo de la empresa se le dice que no contesta y que hay otros; su pregunta no se ha cerrado para nadie más", not x["texto"] and x.get("otros", 0) >= 1 and x["nodo"] == suyo and x["leida_por"] <= 1
         and "elegir a otro" in x["error"], "sin respuesta, con otros, solo para el de la empresa", x)
    nueva = Persona(red, fred, d / "nueva")
    t = time.time()
    y = nueva.ve()
    x = nueva.busca("Taller de Ana")
    paso("una persona nueva, con solo el programa, red.json y la cadena, encuentra entre las 500 falsas las puertas de fuera y a Ana", bool(x) and p1 in y["puertas"] and p2 in y["puertas"] and y["elegido"] is None, (p1, p2), y)
    nueva.elige("Taller de Ana")
    x = nueva.pregunta()
    paso("y le contestan", x.get("nodo") == ana and x["fichas"] > 0, ana, x)
    print(f"    {time.time() - t:.1f} s desde que abre el programa por primera vez hasta la respuesta entera", flush=True)
    t = time.time()
    pluis, luis = equipo(d, red, fred, "luis", LUIS)
    espera("Luis contesta en las puertas de fuera", lambda: contestan(p1).get(luis, ("", False))[1], 90)
    paso("un equipo nuevo se pone a contestar sin que quede nada de la empresa, ni la IA que baja ni las puertas", True, "", "")
    print(f"    {time.time() - t:.1f} s desde que se enciende", flush=True)
    vieja.elige("Casa de Luis")
    x = vieja.pregunta()
    paso("quien se quedó sin el de la empresa elige a Luis y sigue", x.get("nodo") == luis, luis, x)

    # --- 6. Ana se va ---
    pana.adrede = True
    para(pana)
    espera("se nota que Ana no está", lambda: not contestan(p1).get(ana, ("", False))[1], 90)
    x = eva.pregunta()
    paso("si Ana se apaga, nadie decide por la persona: se le dice y Luis no recibe su pregunta", not x["texto"] and x["nodo"] == ana and x["leida_por"] <= 1 and x.get("otros", 0) >= 1 and "Taller de Ana" in x["error"],
         "sin respuesta y con otros", x)
    eva.elige("Casa de Luis")
    x = eva.pregunta()
    paso("elige a Luis y le contesta", x.get("nodo") == luis, luis, x)
    pluis.adrede = True
    paso("red.json es el mismo del primer día", hashlib.sha256(fred.read_bytes()).hexdigest() == huella, huella, "cambiado")
    print("\nTiempos:")
    for t, que in marcas:
        print(f"  {t:5d} s  {que}")
    rc.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "IA de mentira", "la gente de fuera son procesos nuestros"])


def cobrar(a, d, red, fred, R, k, serv, yo, cobra, ana, t0):
    """Un voluntario gana monedas, recarga y paga una pregunta a Ana. Al cerrarse la época, el 70 % es de la cartera de Ana."""
    saldo = lambda c: k.leer("moneda", "balanceOf(address)", c)
    espera("un voluntario cobra", lambda: saldo(yo) >= 20 * gastar.MONEDA, 600, 1)
    hora("un voluntario ya tiene monedas", t0)
    mia = d / "nodo0"
    corre([red, "cartera", "recargar", "5", "--si", "--datos", mia, "--red", fred], 200)
    credito = lambda: int(json.loads(get(f"{serv['b']['url']}/v1/cuentas/{yo}")).get("credito") or 0)
    espera("se ve el crédito", lambda: credito() == 5 * gastar.MONEDA, 40)
    quien = Persona(red, fred, mia)
    quien.elige("Taller de Ana")
    antes = saldo(cobra)
    x = quien.pregunta("--pagar", largo=200)
    paso("se paga una pregunta a un equipo que no está en red.json", x.get("nodo") == ana and x["pagadas"] == x["fichas"] > 0, "pagadas las fichas de la respuesta", x)
    gasto = x["pagadas"] * gastar.FICHA
    espera("baja el crédito", lambda: credito() == 5 * gastar.MONEDA - gasto, 40)
    paso("el vale lo admiten los puestos y el crédito baja lo justo", True, "", "")
    hora(f"gastadas {x['pagadas']} fichas; falta que se cierre la época", t0)
    v = espera("Ana cobra", lambda: saldo(cobra) - antes or None, 420, 1)
    paso("el 70 % de lo gastado llega a la cartera de Ana, sin que nadie se lo haya concedido", v == gasto - gasto * 30 // 100, gasto - gasto * 30 // 100, v)
    pag = [e for e in range(k.leer("moneda", "proximaEpoca()")) if f"\nc {yo} " in get(f"{R['puestos'][1]['url']}/v1/epocas/{e}/resumen").decode()]
    for orden in ([red, "comprobar", "--red", fred, "--epoca", pag[0]], [sys.executable, "-B", rc.RAIZ / "pruebas/contable2.py", "--red", fred, "--puesto", R["puestos"][1]["url"], "--epoca", pag[0]]):
        r = corre(orden, 600, mal=True)
        paso(f"{pathlib.Path(str(orden[0] if orden[0] == red else orden[2])).name} rehace esas cuentas y da lo mismo, sin buscar puertas que no le hacen falta", r.returncode == 0 and "busco otras" not in r.stdout + r.stderr, 0, r.stdout[-300:] + r.stderr[-300:])
    hora(f"Ana ha cobrado {v} unidades por contestar", t0)


def vive(u):
    try:
        get(u + "/v1/salud")
        return True
    except (OSError, urllib.error.URLError):
        return False


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(rc.vivos):
            para(p, signal.SIGKILL)
