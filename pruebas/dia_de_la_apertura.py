#!/usr/bin/env python3
"""Ensayo del día en que nace la red de verdad, con los ajustes DEFINITIVOS y sin que mande quien la hizo: los pasos de despliegue/PASOS.md.

 1. Se publican las reglas del sorteo. Doce personas de fuera se presentan, cada una con su cartera y su servidor https.
 2. Se cierra la lista, sale el azar público de drand y se sortean los nueve puestos. Uno de los elegidos no aparece: entra el primer suplente.
 3. Los contratos de la moneda definitiva. El programa no crea nada mientras falte el nombre, los datos legales, una cuenta de empresa con varias firmas, unos ejercicios que los puestos admitan o el dinero de la
    comisión. Con todo, la red nace con esos nueve y sin nadie más.
 4. Cada uno de los nueve abre su puesto en su servidor, y dan señal los nueve.
 5. Con ese red.json dentro se construyen el paquete de la versión 0.1.0 y la página. No llevan ninguna clave de quien los hizo.
 6. Ese mismo paquete lleva los nueve servidores, que dan a cualquiera todo lo que hace falta.
 7. El paquete, en el ordenador de una persona: arranca con la red puesta y ve los nueve puestos.
 8. Llegada la hora, uno de los nueve abre solo la primera carrera para enseñar a la IA.

Las demás pruebas usan ajustes de ensayo, y lo que solo falla con los definitivos no se vería hasta tener creada una moneda que nadie puede corregir.

Es una SIMULACIÓN en una sola máquina. La cadena es anvil con el número de Arbitrum One. Las personas de fuera son procesos de aquí; un intermediario hace de internet y da a cada una su nombre y su certificado.
El trabajo de antes del sorteo está escrito a mano, y quien se presenta lleva el reloj seis días atrasado, los que pasan entre el cierre y el azar. La cuenta de la empresa y los datos legales
son inventados. No se enciende ninguna máquina, no se publica nada y no se enseña a ningún modelo. De verdad: el programa, los contratos y sus ajustes, el azar de drand, el red.json, el paquete y la página.

  dia_de_la_apertura.py [--dir CARPETA] [--puertos 18500] [--conservar] [--sin-carrera]    unos 15 minutos: la red empieza 10 minutos después de crearla (--sin-carrera no espera)
"""
import argparse, json, os, pathlib, re, shutil, signal, socket, ssl, subprocess, sys, threading, time, urllib.parse, urllib.request

RAIZ = pathlib.Path(__file__).resolve().parent.parent
ANVIL = os.environ.get("ANVIL", shutil.which("anvil") or "/root/herr/foundry/anvil")
GENTE, FALTA, DIA = 12, 3, 86400  # cuántos se presentan, y a qué lugar del sorteo no aparece nadie después
ENSAYO_DIA, ESPERA = 12342, 6 * DIA  # el reloj del ensayo público, en el que cada día de verdad es una semana de la red, y lo que pasa del cierre al azar (despliegue/ensayo.py, reglas)
t0, bien, mal, procesos = time.time(), 0, [], {}


def paso(que, ok, detalle=""):
    global bien
    bien += bool(ok)
    if not ok:
        mal.append(que)
    print(f"  {'BIEN' if ok else 'MAL '}  {que}" + (f"\n        {str(detalle)[-1500:]}" if not ok and detalle else ""), flush=True)
    return ok


def di(x): print(f"{time.time() - t0:6.0f} s  {x}", flush=True)


def corre(*o, entra=None, vale=(0,), plazo=900, **k):
    r = subprocess.run([str(x) for x in o], text=True, capture_output=True, input=entra, timeout=plazo, **k)
    if vale and r.returncode not in vale:
        raise SystemExit(f"falla ({r.returncode}) {' '.join(map(str, o))[:300]}\n{r.stdout[-1500:]}\n{r.stderr[-2500:]}")
    return r.stdout + r.stderr


def lanza(nombre, dir, *o, **k):
    procesos[nombre] = subprocess.Popen([str(x) for x in o], stdout=open(dir / f"{nombre}.log", "ab"), stderr=subprocess.STDOUT, start_new_session=True, **k)


def para(*nombres):
    for n in nombres or list(procesos):
        p = procesos.pop(n, None)
        if p and p.poll() is None:
            os.killpg(p.pid, signal.SIGTERM)
            try:
                p.wait(20)
            except subprocess.TimeoutExpired:
                os.killpg(p.pid, signal.SIGKILL)


def espera(que, plazo=60, cada=.5):
    fin = time.time() + plazo
    while time.time() < fin:
        try:
            if x := que():
                return x
        except (OSError, ValueError, KeyError):
            pass
        time.sleep(cada)
    return None


class Internet:
    """Hace de internet: por https, cada nombre inventado lleva al programa de este ordenador que hace de su servidor. Lo demás va a donde vaya, por el intermediario de este ordenador si lo hay."""

    def __init__(s, d, puerto):
        s.donde, s.url = {}, f"http://127.0.0.1:{puerto}"
        s.fuera = urllib.parse.urlsplit(os.environ.get("HTTPS_PROXY") or os.environ.get("https_proxy") or "")
        ca, cl, pet, cert = (d / x for x in ("ca.pem", "clave.pem", "peticion.pem", "certificado.pem"))
        corre("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", d / "ca.key", "-out", ca, "-days", 3, "-subj", "/CN=Autoridad de mentira", "-addext", "keyUsage=critical,keyCertSign,cRLSign")
        corre("openssl", "req", "-newkey", "rsa:2048", "-nodes", "-keyout", cl, "-out", pet, "-subj", "/CN=apertura.example.org")
        (d / "nombres.txt").write_text("subjectAltName=DNS:*.apertura.example.org\nauthorityKeyIdentifier=keyid\nkeyUsage=digitalSignature,keyEncipherment\nextendedKeyUsage=serverAuth\n")
        corre("openssl", "x509", "-req", "-in", pet, "-CA", ca, "-CAkey", d / "ca.key", "-CAcreateserial", "-out", cert, "-days", 3, "-extfile", d / "nombres.txt")
        todas = pathlib.Path(os.environ.get("SSL_CERT_FILE") or ssl.get_default_verify_paths().cafile or "/etc/ssl/certs/ca-certificates.crt")
        (d / "autoridades.pem").write_bytes(todas.read_bytes() + b"\n" + ca.read_bytes())
        nadie = ",".join(filter(None, [os.environ.get("NO_PROXY"), "localhost,127.0.0.1,127.0.0.2,127.0.0.3"]))
        s.amb = os.environ | {"HTTPS_PROXY": s.url, "https_proxy": s.url, "NO_PROXY": nadie, "no_proxy": nadie, "SSL_CERT_FILE": str(d / "autoridades.pem")}
        s.tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        s.tls.load_cert_chain(cert, cl)
        s.abre = urllib.request.build_opener(urllib.request.ProxyHandler({"https": s.url}), urllib.request.HTTPSHandler(context=ssl.create_default_context(cafile=str(d / "autoridades.pem"))))
        s.oye = socket.create_server(("127.0.0.1", puerto), backlog=256)
        threading.Thread(target=s.atiende, daemon=True).start()

    def atiende(s):
        while True:
            c, _ = s.oye.accept()
            threading.Thread(target=s.lleva, args=(c,), daemon=True).start()

    def lleva(s, c):
        a = None
        try:
            c.settimeout(20)
            que, host = s.cabeza(c).split(b" ")[:2]
            nombre, _, puerto = host.decode().rpartition(":")
            if que != b"CONNECT":
                return
            if nombre in s.donde:
                a = socket.create_connection(("127.0.0.1", s.donde[nombre]), 5)
                c.sendall(b"HTTP/1.1 200 OK\r\n\r\n")
                c = s.tls.wrap_socket(c, server_side=True)
            elif s.fuera.hostname:
                a = socket.create_connection((s.fuera.hostname, s.fuera.port or 80), 20)
                a.sendall(b"CONNECT %b HTTP/1.1\r\nHost: %b\r\n\r\n" % (host, host))
                r = s.cabeza(a)
                c.sendall(r)
                if b" 200" not in r.split(b"\r\n")[0]:
                    return
            else:
                a = socket.create_connection((nombre, int(puerto)), 20)
                c.sendall(b"HTTP/1.1 200 OK\r\n\r\n")
            for x in (c, a):
                x.settimeout(None)
            t = threading.Thread(target=s.pasa, args=(a, c), daemon=True)
            t.start()
            s.pasa(c, a)
            t.join()
        except (OSError, ValueError):
            pass  # apagado, o ha colgado: como en internet
        finally:
            for x in (c, a):
                x and x.close()

    def cabeza(s, x):
        b = b""
        while b"\r\n\r\n" not in b:
            if not (y := x.recv(1)) or len(b) > 8000:
                raise OSError("cuelga")
            b += y
        return b

    def pasa(s, de, a):
        try:
            while b := de.recv(65536):
                a.sendall(b)
        except OSError:
            pass
        finally:
            for x in (de, a):
                try:
                    x.shutdown(socket.SHUT_RDWR)
                except OSError:
                    pass

    def pide(s, u, plazo=15):
        with s.abre.open(u, timeout=plazo) as r:
            return r.read()


class Persona:
    """Alguien de fuera: su cartera y su servidor. Nadie más tiene su llave."""

    def __init__(s, D, red, i, P):
        s.i, s.nombre, s.d, s.puerto = i, f"p{i}", D / f"persona-{i}", P + 10 + i
        s.host, s.cartera = f"{s.nombre}.apertura.example.org", s.d / "cartera"
        s.url = "https://" + s.host
        corre(red, "cartera", "crear", "--datos", s.cartera, "--sin-contrasena")
        s.cuenta = json.loads(corre(red, "cartera", "ver", "--datos", s.cartera, "--json"))["cuenta"].lower()


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--dir", default="")
    ap.add_argument("--puertos", type=int, default=18500)
    ap.add_argument("--conservar", action="store_true")
    ap.add_argument("--sin-carrera", action="store_true", help="no espera a que empiece la red ni a que se abra sola la primera carrera")
    a = ap.parse_args()
    D = pathlib.Path(a.dir or f"/tmp/apertura-{int(t0)}").resolve()
    D.mkdir(parents=True)
    print("SIMULACIÓN en una sola máquina: la cadena, las personas, sus nombres de internet, los datos legales y el trabajo de antes son de mentira.", flush=True)
    A, P = D / "codigo", a.puertos  # el código, en una copia: aquí se cambian red.json y los textos legales
    corre("git", "clone", "-q", "--shared", RAIZ, A)
    if (RAIZ / "web/node_modules").exists():
        (A / "web/node_modules").symlink_to(RAIZ / "web/node_modules")
    else:
        corre("npm", "ci", cwd=A / "web")
    RED, ATRASADO, RPC = D / "red", D / "red-pruebas", [f"http://127.0.0.{n}:{P}" for n in (1, 2, 3)]
    corre("go", "build", "-o", RED, "./cmd/red", cwd=A)
    corre("go", "build", "-tags", "pruebas", "-o", ATRASADO, "./cmd/red", cwd=A)
    net = Internet(D, P + 1)
    red_ = lambda *o, vale=(0,), prog=RED, **k: corre(prog, *o, vale=vale, env=net.amb | k)

    di("1. Las reglas del sorteo, y quien se presenta")
    gente = [Persona(D, RED, i, P) for i in range(1, GENTE + 1)]
    de = {p.cuenta: p for p in gente}
    empresa = "0x" + os.urandom(20).hex()  # en la de verdad, una cartera de varias firmas
    corte = int(t0) - ESPERA - 600
    regla = {"v": 1, "perfil": "definitivo", "desde": corte - 14 * 7 * ENSAYO_DIA, "corte": corte, "dia": ENSAYO_DIA, "semanas": 7, "abren": [], "excluidas": [empresa], "azar": "drand", "lista": "https://ejemplo.org/apuntados",
             "ensayo": "0x" + os.urandom(20).hex(), "espera": ESPERA}
    (D / "regla.json").write_text(json.dumps(regla, indent=1))
    (D / "regla-mala.json").write_text(json.dumps(regla | {"espera": 30 * ENSAYO_DIA}, indent=1))
    dice = red_("silla", "presentarse", "--regla", D / "regla-mala.json", "--url", gente[0].url, "--datos", gente[0].cartera, vale=())
    paso("con unas reglas en las que el azar saliera antes de pagarse la última semana y de ver la lista un día, el programa se niega", "pon más «espera»" in dice, dice)
    dice = red_("silla", "presentarse", "--regla", D / "regla.json", "--url", gente[0].url, "--datos", gente[0].cartera, vale=())
    paso("cerradas las candidaturas, ya no se admite a nadie", "llegas tarde" in dice, dice)
    for p in gente:
        net.donde[p.host] = p.puerto
        lanza(f"espera-{p.i}", D, ATRASADO, "silla", "presentarse", "--regla", D / "regla.json", "--url", p.url, "--datos", p.cartera, "--servir", "--escucha", f"127.0.0.1:{p.puerto}",
              env=net.amb | {"RED_ATRASO": f"{ESPERA + 1200}s"})
    ven = lambda: all(json.loads(net.pide(p.url + "/v1/nacer"))["candidatura"] for p in gente)
    if not paso("doce personas de fuera enseñan su candidatura firmada, cada una en su servidor https", espera(ven, 60), "\n".join((D / f"espera-{p.i}.log").read_text()[-300:] for p in gente)):
        return fin(D, a)

    di("2. El sorteo, con el azar público de drand")
    sorteo = D / "sorteo"
    (D / "unidades.json").write_text(json.dumps({"v": 1, "semanas": [{p.cuenta: 10**6 * (p.i + w) for p in gente} for w in range(14)], "repasos": {p.cuenta: p.i for p in gente}}))
    dice = red_("silla", "sorteo", "--regla", D / "regla.json", "--unidades", D / "unidades.json", "--candidaturas", ",".join(p.url for p in gente), "--salida", sorteo)
    n = json.loads((sorteo / "nacimiento.json").read_text())
    paso("entran los doce, y sale quién ocupa los nueve puestos y los suplentes", {c["cuenta"] for c in n["datos"]["candidatos"]} == set(de) and sorted(n["orden"]) == sorted(de) and n["firma"], dice)
    dice = corre(sys.executable, "-B", A / "pruebas/sorteo2.py", sorteo, vale=())
    paso("otro programa, escrito aparte, saca los mismos nueve", dice == (sorteo / "asientos.txt").read_text(), dice)
    ausente = de[n["orden"][FALTA]]
    for p in gente:
        if p is not ausente:
            red_("silla", "aceptar", "--nacimiento", sorteo / "nacimiento.json", "--datos", p.cartera, "--si")
    para(f"espera-{ausente.i}")
    nueve = [de[c] for c in n["orden"] if de[c] is not ausente][:9]

    di("3. Los contratos de la moneda definitiva")
    lanza("anvil", D, ANVIL, "--host", "0.0.0.0", "--port", P, "--chain-id", 42161, "--silent", "--gas-price", 10_000_000, "--base-fee", 10_000_000)

    def rpc(m, *p):
        return json.load(urllib.request.build_opener(urllib.request.ProxyHandler({})).open(
            urllib.request.Request(RPC[0], json.dumps({"jsonrpc": "2.0", "id": 1, "method": m, "params": p}).encode(), {"content-type": "application/json"}), timeout=20))["result"]
    espera(lambda: rpc("eth_chainId"), 30) or sys.exit("la cadena no arranca")
    (D / "paga").write_text(os.urandom(32).hex() + "\n")
    (D / "paga").chmod(0o600)
    frase = re.search(r'fraseDefinitivo = "([^"]+)"', (A / "cmd/red/desplegar.go").read_text())[1]
    c = json.loads((A / "despliegue/servidores.json").read_text())
    man, camp, banco = (A / x for x in (c["manifiesto"], c["campanas"]["definitivo"], c["bancos"]["definitivo"]))
    fred = D / "red.json"
    nombre = ("--nombre", "Ensayo de apertura", "--simbolo", "ENSAYO")

    def nacer(*mas):
        return red_("desplegar", "--perfil", "definitivo", "--confirmo-definitivo", frase, "--rpc", ",".join(RPC), "--clave-fichero", D / "paga", "--empresa", empresa, "--aceptan", sorteo,
                    "--trabajo", f"{man},{camp},{banco}", "--salida", fred, "--si", *mas, vale=())
    nada = lambda: not fred.exists() and int(rpc("eth_blockNumber"), 16) == 0
    dice = nacer()
    paso("sin nombre ni símbolo no se crea nada", "faltan --nombre y --simbolo" in dice and nada(), dice)
    dice = nacer(*nombre)
    paso("sin los datos legales de quien responde, tampoco", "no dice quién responde" in dice and "[EMPRESA]" in dice and nada(), dice)
    f = A / "web/src/textos/legal.ts"
    f.write_text(re.sub(r"\[[A-ZÁÉÍÓÚÑ][A-ZÁÉÍÓÚÑ ,-]*\]", "Dato de Ejemplo", f.read_text()))
    corre("node", "construir.mjs", cwd=A / "web")
    corre("go", "build", "-o", RED, "./cmd/red", cwd=A)
    dice = nacer(*nombre)
    paso("con una cuenta de empresa que es una llave normal, tampoco", ("firmas" in dice or "contrato" in dice) and nada(), dice)
    rpc("anvil_setCode", empresa, "0x60016000526001601ff3")  # algo con código, como una cartera de varias firmas
    buena = camp.read_text()
    camp.write_text(buena.replace('"max_fichas": 1024', '"max_fichas": 2048'))
    dice = nacer(*nombre)
    paso("con unos ejercicios que los puestos no admiten, tampoco", camp.read_text() != buena and "no se abriría ninguno de los nueve puestos" in dice and nada(), dice)
    camp.write_text(buena)
    dice = nacer(*nombre)
    paga = re.search(r"la cartera (0x[0-9a-fA-F]{40}) no tiene bastante ETH", dice)
    if not paso("sin saldo para la comisión, dice cuánto falta y no crea nada", paga and nada(), dice):
        return fin(D, a)
    rpc("anvil_setBalance", paga[1], hex(10**18))
    dice = nacer(*nombre, "--solo-estimar", "--empieza-en", 3)
    paso("dice cuánto costaría y que los nueve tendrían tres días para dar señal", "Coste previsto" in dice and time.strftime("%d-%m-%Y", time.gmtime(time.time() + 3 * DIA)) in dice and nada(), dice)
    dice = nacer(*nombre)
    red = json.loads(fred.read_text()) if fred.exists() else {}
    if not paso("con todo, se crea la moneda definitiva", (red.get("contratos") or {}).get("registro"), dice):
        return fin(D, a)
    p = red["perfil"]
    paso("un día dura un día, nace cerrada un año y siete de cada diez monedas son para enseñar", (p["nombre"], p["dia"], p["cerrada_dia"], p["ensenar"]["parte"]) == ("definitivo", DIA, 365, 700), p)
    paso("la llevan los nueve del sorteo que han aceptado, con el suplente en el sitio de quien falta", [x["dir"] for x in red["puestos"]] == [x.cuenta for x in nueve] and red["puertas"] == [x.url for x in nueve], red["puestos"])
    paso("nadie más tiene ningún papel: ni árbitros, ni quien conteste, ni ninguna cuenta de la empresa en un puesto", red["arbitros"] == red["contestadores"] == [] and red["cuentas_empresa"] == [empresa], red)
    historia = json.loads((sorteo / "ficheros/historia.json").read_text())["puntos"]
    paso("los doce empiezan repasando el trabajo de los demás, según lo que hicieron", historia == {x["cuenta"]: x["unidades"] for x in n["datos"]["candidatos"]} and red["historia"], historia)

    di("4. Los nueve abren su puesto y dan señal")
    para(*[x for x in procesos if x.startswith("espera-")])
    dice = red_("desplegar", "--comprobar-presencia", fred, vale=())
    paso("antes de que la den, el programa dice que no se use esa red", "faltan 9 de los nueve" in dice, dice)

    def servidor(x, prog, *mas):
        # Solo dos llevan mesa y bajan el Python del programa, como en la de verdad. Los demás usan el de aquí: nueve copias en un mismo disco serían 4 GB.
        otro = {} if x in nueve[:2] else {"RED_PYTHON": sys.executable, "RED_MEJORA": str(A / "mejora")}
        lanza(f"servidor-{x.i}", D, prog, "servidor", "--datos", x.d / "servidor", "--cartera", x.cartera, "--ficheros", sorteo / "ficheros", "--escucha", f"127.0.0.1:{x.puerto}", "--ip", "no", "--url", x.url,
              "--responsable", f"Persona {x.i}", "--pais", "ES", *(["--puerto-mesa", P + 30 + x.i, "--url-mesa", f"http://{x.host}:{P + 30 + x.i}"] if x in nueve[:2] else ["--sin-carreras"]), *mas, env=net.amb | otro)
    registros = lambda: "\n".join(f"{x.nombre}: " + (D / f"servidor-{x.i}.log").read_text()[-500:] for x in nueve)
    for x in nueve:
        rpc("anvil_setBalance", x.cuenta, hex(10**17))  # cada uno paga lo suyo
        servidor(x, RED, "--red", fred)
    dice = espera(lambda: (lambda t: t if "Los nueve han dado señal" in t else None)(red_("desplegar", "--comprobar-presencia", fred, vale=())), 240, 3)
    if not paso("los nueve la dan antes de que empiece la red", dice and time.time() < red["contratos"]["genesis"], registros()):
        return fin(D, a)

    di("5. El paquete de la 0.1.0 y la página, con la red dentro")
    shutil.copy(fred, A / "cmd/red/red.json")
    publica = lambda: corre("node", "construir.mjs", "--publicar", cwd=A / "web", vale=())  # npm run publicar
    v = A / "herramientas/versiones.json"
    paso("no hay ninguna clave que pueda publicar versiones", [json.loads(v.read_text())[k] for k in ("claves", "fuentes")] == [[], []], v.read_text())
    comprueba = lambda: corre("bash", "herramientas/construir.sh", "--version", "0.1.0", "--comprobar", cwd=A, vale=(0, 1))
    dice = comprueba()
    paso("sin un correo al que escribir, o con una página que no lleve dentro esta red, no hay versión pública", "no se puede hacer" in dice and "contacto" in dice and "no lleva dentro esta red" in dice, dice)
    v.write_text(json.dumps(json.loads(v.read_text()) | {"contacto": "seguridad@ejemplo.org"}, indent=2, ensure_ascii=False) + "\n")
    corre("git", "checkout", "-q", "HEAD", "--", "web/src/textos/legal.ts", cwd=A)
    dice = comprueba() + publica()
    paso("sin los datos legales, ni versión ni página", "no se puede hacer" in dice and "[EMPRESA]" in dice and "No se puede publicar" in dice, dice)
    f.write_text(re.sub(r"\[[A-ZÁÉÍÓÚÑ][A-ZÁÉÍÓÚÑ ,-]*\]", "Dato de Ejemplo", f.read_text()))
    dice = publica()
    corre("git", "add", "-A", "web", "cmd/red/red.json", "herramientas/versiones.json", cwd=A)
    dice += comprueba()
    paso("con todo, sí", "se puede hacer" in dice and "no se puede" not in dice, dice)
    corre("bash", "herramientas/construir.sh", "--version", "0.1.0", "--salida", D / "dist", "linux-amd64", cwd=A, plazo=1800)
    corre("dpkg-deb", "-x", next((D / "dist").glob("*.deb")), D / "instalado")
    prog = next(x for x in (D / "instalado").rglob("red") if x.is_file())
    paso("se construye y dice que es la 0.1.0", " 0.1.0 " in corre(prog, "version"), corre(prog, "version"))
    dice = red_("versiones", "--datos", D / "otro", prog=prog, vale=())
    paso("y que otra versión solo la pueden aprobar los nueve puestos", "solo ellos pueden aprobar una" in dice, dice)

    di("6. Los nueve servidores, con ese paquete")
    para(*[f"servidor-{x.i}" for x in nueve])
    for x in nueve:
        servidor(x, prog)
    estado = lambda x: json.loads(net.pide(x.url + "/v1/estado"))
    vivos = lambda: all(all(y["en_linea"] for y in estado(x)["puestos"]) for x in nueve)
    if not paso("vuelven los nueve puestos, y desde cada servidor se ven todos", espera(vivos, 240, 2), registros()):
        return fin(D, a)
    e = estado(nueve[4])
    paso("la página Estado dice que ninguno es de la empresa", e["control"]["puestos_ajenos"] == 9 and not any(x["empresa"] for x in e["puestos"]) and e["puerta"]["responsable"] == f"Persona {nueve[4].i}", e["control"])

    def falta():
        r = []
        for x in nueve:
            for que, sha in (("ficha", red["manifiesto"]), ("ejercicios", red["campana"]), ("historia", red["historia"]), ("vocabulario", p["ensenar"]["vocabulario"])):
                try:
                    net.pide(f"{x.url}/v1/ficheros/{sha}", 60)
                except OSError as y:
                    r.append(f"{x.nombre}: {que}: {y}")
        return r
    paso("cada uno da la ficha del modelo, los ejercicios, el vocabulario y la historia con la que nace la red", espera(lambda: not falta(), 120, 3), falta())
    pagina = net.pide(nueve[0].url + "/").decode()
    paso("y la página, con esta red dentro y sin ningún hueco por rellenar", red["contratos"]["liquidador"].lower() in pagina.lower() and
         not re.search(rb"\[(?:EMPRESA|NIF|CORREO|DIRECCI)", b"".join(net.pide(nueve[0].url + "/" + x) for x in re.findall(r"assets/app-[0-9a-f]+\.js", pagina))), pagina[:600])

    di("7. En el ordenador de una persona")
    # El programa abre la página en el navegador con una dirección que solo da él. Aquí, en vez de un navegador, hay un guion que la apunta.
    (D / "bin").mkdir()
    (D / "bin/xdg-open").write_text(f'#!/bin/sh\necho "$1" > "{D}/abre.txt"\n')
    (D / "bin/xdg-open").chmod(0o755)
    lanza("app", D, prog, "app", "--datos", D / "persona", "--puerto", P + 40, env=net.amb | {"PATH": f"{D}/bin:{os.environ['PATH']}", "DISPLAY": os.environ.get("DISPLAY", ":0")})
    navegador = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor())
    pagina = espera(lambda: navegador.open((D / "abre.txt").read_text().strip(), timeout=10).read(), 180)
    paso("el programa arranca y abre su página", pagina and b"<html" in pagina.lower(), (D / "app.log").read_text()[-900:])
    dice = red_("silla", "ver", "--datos", D / "persona", prog=prog, vale=())
    paso("lleva la red dentro y ve los nueve puestos en la cadena", sum(x.cuenta in dice.lower() for x in nueve) == 9, dice)

    if not a.sin_carrera:
        queda = red["contratos"]["genesis"] - time.time()
        di(f"8. La red empieza dentro de {max(0, queda):.0f} s")
        abre = lambda: any(re.search(r"Mesa abierta en el puerto \d+: carrera [0-9a-f]+", (D / f"servidor-{x.i}.log").read_text()) for x in nueve)
        paso("llegada la hora, uno de los nueve abre solo la primera carrera para enseñar a la IA", espera(abre, max(0, queda) + 420, 2), registros())
    errores = [f"{x.nombre}: {l[:300]}" for x in nueve for l in (D / f"servidor-{x.i}.log").read_text().splitlines() if "level=ERROR" in l or l.startswith("panic")]
    paso("ningún servidor ha dado un error grave", not errores, "\n".join(errores[:6]))
    return fin(D, a)


def fin(D, a):
    print(f"\n{bien} de {bien + len(mal)} pruebas bien en {time.time() - t0:.0f} s. " + (f"Registros en {D}" if a.conservar or mal else ""))
    if not a.conservar and not mal:
        para()
        shutil.rmtree(D, ignore_errors=True)
    return 1 if mal else 0


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))  # así también cierra lo suyo si la cortan
    try:
        sys.exit(main())
    finally:
        para()
