#!/usr/bin/env python3
"""Ensayo del día en que se abre la red, con los ajustes DEFINITIVOS: los pasos de despliegue/PASOS.md, seguidos y con los mismos guiones.

 1. Las claves de los servidores y de las versiones, y el código de copia de la dueña, con sus 12 palabras.
 2. Tres servidores recién nacidos enseñan sus nueve puestos. Se hace la copia cerrada de sus llaves, y las 12 palabras la abren; otras, no.
 3. Los contratos de la moneda definitiva: antes de crear nada, los guiones dicen lo que falta y se niegan; con todo hecho, se crean.
 4. La red va dentro del programa y de la página, con los datos legales puestos, y se construye el paquete de la versión 0.1.0.
 5. Ese mismo paquete lleva los tres servidores: los nueve puestos se abren, sus puertas dan todo lo que hace falta y, llegada la hora, abren solos la primera carrera.
 6. El paquete, en el ordenador de una persona: arranca con la red puesta.

Las demás pruebas usan ajustes de ensayo, y lo que solo falla con los definitivos no se veía hasta tener creada una moneda que nadie puede corregir.

Es una SIMULACIÓN en una sola máquina. La cadena es anvil con el número de Arbitrum One; los servidores son procesos de aquí, sin sus nombres de internet, así que no se hablan entre ellos; la cuenta de
la empresa, los datos legales y las 12 palabras son inventados; no se enciende ninguna máquina, no se publica nada y no se enseña a ningún modelo. De verdad: los guiones, los contratos, sus ajustes, las
claves, la copia, el red.json, el paquete y la página.

  dia_de_la_apertura.py [--dir CARPETA] [--puertos 18500] [--conservar] [--sin-carrera]    unos 12 minutos: la red empieza 10 minutos después de crearla (--sin-carrera no espera)
"""
import argparse, json, os, pathlib, re, shutil, signal, subprocess, sys, time, urllib.request

RAIZ = pathlib.Path(__file__).resolve().parent.parent
ANVIL = os.environ.get("ANVIL", shutil.which("anvil") or "/root/herr/foundry/anvil")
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
    if r.returncode not in vale:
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


def pide(u, plazo=10):
    with urllib.request.urlopen(u, timeout=plazo) as r:
        return r.read()


def niega(f, *a):
    """Lo que dice un guion al negarse; vacío si no se niega."""
    import contextlib, io
    s = io.StringIO()
    try:
        with contextlib.redirect_stdout(s):
            f(*a)
    except SystemExit as x:
        return s.getvalue() + str(x.code)
    return ""


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--dir", default="")
    ap.add_argument("--puertos", type=int, default=18500)
    ap.add_argument("--conservar", action="store_true")
    ap.add_argument("--sin-carrera", action="store_true", help="no espera a que empiece la red ni a que se abra sola la primera carrera")
    a = ap.parse_args()
    D = pathlib.Path(a.dir or f"/tmp/apertura-{int(t0)}").resolve()
    D.mkdir(parents=True)
    A, S, P = D / "codigo", D / "secretos", a.puertos  # el código, en una copia: aquí se cambian red.json, los textos legales y servidores.json
    corre("git", "clone", "-q", "--shared", RAIZ, A)
    for m in ("web",):
        if (RAIZ / m / "node_modules").exists():
            (A / m / "node_modules").symlink_to(RAIZ / m / "node_modules")
        else:
            corre("npm", "ci", cwd=A / m)
    corre("npm", "ci", "--ignore-scripts", cwd=A / "contratos")
    RED, CONF, RPC = D / "red", A / "despliegue/servidores.json", [f"http://127.0.0.{n}:{P}" for n in (1, 2, 3)]
    LOCAL, PUERTA = {x: P + 10 + i for i, x in enumerate("abc")}, {x: P + 20 + i for i, x in enumerate("abc")}
    os.environ |= {"RED_SECRETOS": str(S), "RED": str(RED), "RED_CONF": str(CONF), "RED_ESTADO": str(S / "servidores.json"), "PYTHONDONTWRITEBYTECODE": "1"}
    sys.dont_write_bytecode = True
    corre("go", "build", "-o", RED, "./cmd/red", cwd=A)
    c = json.loads(CONF.read_text())
    c["llaves"], c["codigo_copia"] = {"publicas": {}, "solo_hasta": 0}, ""
    CONF.write_text(json.dumps(c, indent=1, ensure_ascii=False) + "\n")
    sys.path.insert(0, str(A / "despliegue"))
    import ensayo, nube
    de_verdad = ensayo.corre
    # Nada de esto sale de aquí: ni se publica el código de unos contratos de mentira ni se pregunta a otra cadena.
    ensayo.RPC, publica = RPC, []
    ensayo.corre = lambda *o, **k: publica.append(o) or "" if "--publicar-fuente" in map(str, o) else de_verdad(*o, **k)

    def traer(i, camino, que):
        with urllib.request.urlopen(f"http://127.0.0.1:{LOCAL[i]}{camino}", timeout=5) as r:
            b = r.read()
            return f"{i}.ejemplo.org", b, json.loads(b), r.headers
    nube.traer = traer

    di("1. Las claves y la copia")
    dice = niega(ensayo.encender)
    corre(sys.executable, "despliegue/ensayo.py", "claves", cwd=A)
    paso("las tres claves de las órdenes, con su parte privada aquí", ensayo.sin_privada() == (["K1", "K2", "K3"], []), ensayo.sin_privada())
    k2 = ensayo.fichero_clave("K2")
    k2.rename(k2.with_suffix(".fuera"))
    dice = niega(ensayo.encender)
    paso("sin la parte privada de una, no nace ningún servidor", "K2" in dice and "no enciendo nada" in dice, dice)
    k2.with_suffix(".fuera").rename(k2)
    (S / "version").mkdir(mode=0o700)
    pub = [re.search(r"\b[0-9a-f]{64}\b", corre("go", "run", "./herramientas/firmar", "crear", S / f"version/{v}.hex", cwd=A))[0] for v in ("v1", "v2", "v3")]
    f = A / "herramientas/versiones.json"
    f.write_text(json.dumps(json.loads(f.read_text()) | {"claves": pub, "contacto": "seguridad@ejemplo.org"}, indent=2, ensure_ascii=False) + "\n")
    copia = D / "copia"  # el ordenador de la dueña
    corre(RED, "cartera", "crear", "--datos", copia, "--sin-contrasena")
    palabras = re.findall(r"^\s*\d+\.\s+([a-z]+)\s*$", corre(RED, "cartera", "exportar", "--datos", copia, "--si"), re.M)
    codigo = re.search(r"(?:[0-9A-Z]{4}-){13}[0-9A-Z]{4}", corre(RED, "cartera", "codigo-copia", "--datos", copia))[0]
    paso("la dueña tiene 12 palabras y un código de copia", len(palabras) == 12 and codigo)

    di("2. Tres servidores recién nacidos")
    c = json.loads(CONF.read_text())
    c |= {"codigo_copia": codigo, "responsable": "Empresa de Ejemplo, S. L.", "contacto": "hola@ejemplo.org"}
    CONF.write_text(json.dumps(c, indent=1, ensure_ascii=False) + "\n")
    nube.CONF.update(c)  # lo leyó al empezar
    maquinas = {}
    for i, s in c["servidores"].items():
        d = D / f"serv-{i}"
        d.mkdir()
        (d / "codigo").write_text(f"codigo de un solo uso de {i} " + os.urandom(8).hex())
        maquinas[i] = {"id": f"ensayo-{i}", "codigo": (d / "codigo").read_text()}
        lanza(f"espera-{i}", D, RED, "espera", "--id", i, "--codigo", d / "codigo", "--codigo-copia", codigo, "--puestos", ",".join(map(str, s["puestos"])), "--datos", d / "datos", "--nombres", "ninguno",
              "--local", f"127.0.0.1:{LOCAL[i]}")
    (S / "servidores.json").write_text(json.dumps(maquinas))
    altas = {}
    for n, i in enumerate(c["servidores"], 1):
        _, p = espera(lambda: nube.alta(i)) or sys.exit(f"{i} no contesta: " + (D / f"espera-{i}.log").read_text()[-900:])
        altas[i] = {"id": f"ensayo-{i}", "url": f"https://{i}.ejemplo.org", "ip": f"192.0.2.{n}", "pais": c["servidores"][i]["pais"], "publicas": p}
    ensayo.guardar("altas.json", altas)
    ensayo.guardar("reiniciados.json", {i: f"ensayo-{i}" for i in altas})
    paso("enseñan nueve puestos distintos, sellados con su código", len({d for x in altas.values() for d in x["publicas"]["puestos"].values()}) == 9)
    x = {"lee_esto": ensayo.LEE_ESTO, "v": 1, "creada": time.strftime("%d-%m-%Y"), "codigo": nube.codigo_copia(), "paquetes": [nube.copia(i) for i in c["servidores"]]}
    cop = ensayo.D / "copia-llaves-ensayo.json"
    cop.write_text(json.dumps(x, indent=1, ensure_ascii=False))
    paso("la copia de sus llaves tiene los nueve y es para el código de la dueña", not ensayo.no_cuadra(x, ensayo.altas()), ensayo.no_cuadra(x, ensayo.altas()))
    dice = corre(RED, "silla", "copia", "probar", cop, entra=" ".join(palabras) + "\n", vale=(0, 1, 2))
    paso("sus 12 palabras abren las nueve llaves", "abren las llaves de los nueve puestos" in dice, dice)
    dice = corre(RED, "silla", "copia", "probar", cop, entra=" ".join(palabras[1:] + palabras[:1]) + "\n", vale=(0, 1, 2))
    paso("en otro orden, no", "abren las llaves de los nueve puestos" not in dice, dice)

    di("3. Los contratos de la moneda definitiva")
    lanza("anvil", D, ANVIL, "--host", "0.0.0.0", "--port", P, "--chain-id", 42161, "--silent", "--gas-price", 10_000_000, "--base-fee", 10_000_000)

    def rpc(m, *p):
        return json.load(urllib.request.urlopen(urllib.request.Request(RPC[0], json.dumps({"jsonrpc": "2.0", "id": 1, "method": m, "params": p}).encode(), {"content-type": "application/json"}), timeout=20))["result"]
    espera(lambda: rpc("eth_chainId"), 30) or sys.exit("la cadena no arranca")
    (S / "desplegador").write_text(os.urandom(32).hex() + "\n")
    (S / "desplegador").chmod(0o600)
    frase = re.search(r'fraseDefinitivo = "([^"]+)"', (A / "cmd/red/desplegar.go").read_text())[1]
    ensayo.textos_sin_rellenar = lambda: []  # se miran más abajo, en el paquete
    suya = ensayo.huella(cop)
    dice = niega(ensayo.contratos, "definitivo", True, suya, frase)
    paso("sin nombre ni símbolo, los guiones dicen lo que falta y no crean nada", "el nombre y el símbolo" in dice and "no se ha creado nada" in dice and int(rpc("eth_blockNumber"), 16) == 0, dice)
    c = json.loads(CONF.read_text()) | {"moneda": {"nombre": "Ensayo de apertura", "simbolo": "ENSAYO"}}
    CONF.write_text(json.dumps(c, indent=1, ensure_ascii=False) + "\n")
    dice = niega(ensayo.contratos, "definitivo", True, "0" * 16, frase)
    paso("sin la huella que ve la dueña, tampoco", "haya probado la copia" in dice and "no se ha creado nada" in dice, dice)
    dice = niega(ensayo.contratos, "definitivo", True, suya, frase)
    paso("con una cuenta de empresa que es una llave normal, el programa se niega", "firmas" in dice or "contrato" in dice, dice)
    rpc("anvil_setCode", c["cuenta_empresa"], "0x60016000526001601ff3")  # algo con código, como una cartera de varias firmas
    man, camp, banco = (A / x for x in (c["manifiesto"], c["campanas"]["definitivo"], c["bancos"]["definitivo"]))
    buena = camp.read_text()
    camp.write_text(buena.replace('"max_fichas": 1024', '"max_fichas": 2048'))
    dice = niega(ensayo.contratos, "definitivo", True, suya, frase)
    paso("con unos ejercicios que los puestos no admiten, tampoco se crea", camp.read_text() != buena and "no se abriría ninguno de los nueve puestos" in dice and int(rpc("eth_blockNumber"), 16) == 0, dice)
    camp.write_text(buena)
    dice = niega(ensayo.contratos, "definitivo", True, suya, frase)
    paga = re.search(r"la cartera (0x[0-9a-fA-F]{40}) no tiene bastante ETH", dice)
    if paso("sin saldo para la comisión, dice cuánto falta y no crea nada", paga, dice):
        rpc("anvil_setBalance", paga[1], hex(10**18))
    dice = niega(ensayo.contratos, "definitivo", True, suya, frase)
    red = ensayo.leer("red-definitivo.json")
    if not paso("con todo hecho, se crea la moneda definitiva", red and red["contratos"].get("registro"), dice):
        return fin(D, a)
    p = red["perfil"]
    paso("un día dura un día, nace cerrada un año y siete de cada diez monedas son para enseñar", (p["nombre"], p["dia"], p["cerrada_dia"], p["ensenar"]["parte"]) == ("definitivo", 86400, 365, 700), p)
    paso("y se publicaría el código de los contratos", len(publica) == 1 and (A / "contratos/node_modules/@openzeppelin").is_dir(), publica)
    import contextlib, io
    dice = io.StringIO()
    with contextlib.redirect_stdout(dice):
        ensayo.comisiones("definitivo", 10, False)
        ensayo.comisiones("definitivo", 10, True)
    tienen = {i: int(rpc("eth_getBalance", x["publicas"]["servicio"], "latest"), 16) for i, x in altas.items()}
    paso("la comisión de un año se reparte entre los tres servidores", all(tienen.values()), dice.getvalue())
    for x in altas.values():  # la cadena de mentira cobra mucho más que la de verdad: que no se queden sin saldo
        rpc("anvil_setBalance", x["publicas"]["servicio"], hex(10**17))

    di("4. El paquete de la 0.1.0, con la red dentro")
    shutil.copy(ensayo.D / "red-definitivo.json", A / "cmd/red/red.json")
    dice = corre("bash", "herramientas/construir.sh", "--version", "0.1.0", "--comprobar", cwd=A, vale=(0, 1))
    paso("sin los datos legales no hay versión pública", "no se puede hacer" in dice, dice)
    f = A / "web/src/textos/legal.ts"
    f.write_text(re.sub(r"\[[A-ZÁÉÍÓÚÑ][A-ZÁÉÍÓÚÑ ,-]*\]", "Dato de Ejemplo", f.read_text()))
    corre("node", "construir.mjs", cwd=A / "web")
    corre("git", "add", "-A", "web", "cmd/red/red.json", "despliegue", "herramientas/versiones.json", cwd=A)
    dice = corre("bash", "herramientas/construir.sh", "--version", "0.1.0", "--comprobar", cwd=A, vale=(0, 1))
    paso("con ellos y la página hecha de nuevo, sí", "se puede hacer" in dice and "no se puede" not in dice, dice)
    corre("bash", "herramientas/construir.sh", "--version", "0.1.0", "--salida", D / "dist", "linux-amd64", cwd=A, plazo=1800)
    corre("dpkg-deb", "-x", next((D / "dist").glob("*.deb")), D / "instalado")
    prog = next(x for x in (D / "instalado").rglob("red") if x.is_file())
    paso("se construye y dice que es la 0.1.0", " 0.1.0 " in corre(prog, "version"), corre(prog, "version"))

    aviso = D / "aviso"
    aviso.mkdir()
    shutil.copytree(D / "dist", D / "publicado")
    corre("go", "run", "./herramientas/paquete", "publicar", "-url", "https://ejemplo.org/v0.1.0", D / "publicado", cwd=A)
    ficha = aviso / "version.json"
    shutil.copy(D / "publicado/version.json", ficha)
    corre("go", "run", "./herramientas/firmar", "poner", S / "version/v1.hex", "V1", ficha, aviso / "una.json", cwd=A)
    dice = corre("go", "run", "./herramientas/firmar", "comprobar", ",".join(pub), aviso / "una.json", cwd=A, vale=(0, 1))
    paso("el aviso de versión nueva no vale con una sola firma", "hacen falta" in dice or "exit status" in dice, dice)
    corre("go", "run", "./herramientas/firmar", "poner", S / "version/v2.hex", "V2", aviso / "una.json", aviso / "dos.json", cwd=A)
    dice = corre("go", "run", "./herramientas/firmar", "comprobar", ",".join(pub), aviso / "dos.json", cwd=A, vale=(0, 1))
    paso("y con dos de las tres, sí", "exit status" not in dice, dice)

    di("5. Los tres servidores, con ese paquete")
    para(*[f"espera-{i}" for i in altas])
    orden, fich = ensayo.base_orden()  # lo mismo que recibirían de verdad: red.json, los ficheros y sus opciones
    for i in altas:
        d = D / f"serv-{i}/datos"
        for n, x in orden["extras"].items():
            (d / n).write_bytes(fich[x["url"].split("/", 6)[6]])
        lanza(f"servidor-{i}", D, prog, "servidor", "--red", ensayo.D / "red-definitivo.json", "--datos", d, "--id", i, "--codigo", D / f"serv-{i}/codigo", "--codigo-copia", codigo,
              *[x for x in orden["args"][i] if x not in ("--arbitro", "--contesta")], "--escucha", f"127.0.0.1:{PUERTA[i]}", "--local", f"127.0.0.1:{LOCAL[i]}", "--ip", "no", "--puerto-mesa", P + 30 + "abc".index(i),
              "--url-mesa", f"http://{altas[i]['ip']}:{P + 30 + 'abc'.index(i)}")  # un servidor de verdad la sabe por su dirección pública; este ordenador puede no tenerla
    paso("van con las mismas opciones que les darán las órdenes, menos la IA, que aquí no cabe", all("--pedir-sillas" in orden["args"][i] for i in altas), orden["args"])
    abiertos = lambda: sum((D / f"servidor-{i}.log").read_text().count('msg="puesto en marcha"') for i in altas) == 9
    if not paso("los nueve puestos se abren", espera(abiertos, 180), "\n".join((D / f"servidor-{i}.log").read_text()[-500:] for i in altas)):
        return fin(D, a)
    faltan = lambda: [f"{i}: {n}" for i in altas for n, s in (("ficha", red["manifiesto"]), ("campaña", red["campana"]), ("vocabulario", p["ensenar"]["vocabulario"])) if not ensayo.tiene(f"http://127.0.0.1:{PUERTA[i]}", s)]
    paso("las tres puertas dan la ficha del modelo, los ejercicios y el vocabulario", espera(lambda: not faltan(), 120), faltan())
    e = json.loads(pide(f"http://127.0.0.1:{PUERTA['a']}/v1/estado"))
    paso("la página dice quién responde y que hay nueve puestos", e["puerta"]["responsable"] == "Empresa de Ejemplo, S. L." and len(e["puestos"]) == 9, str(e)[:600])
    paso("y no le queda ningún hueco por rellenar", not re.search(rb"\[(?:EMPRESA|NIF|CORREO|DIRECCI)", b"".join(x.read_bytes() for x in (A / "web/dist/assets").glob("app-*.js"))))

    di("6. En el ordenador de una persona")
    # El programa abre la página en el navegador con una dirección que solo da él. Aquí, en vez de un navegador, hay un guion que la apunta.
    (D / "bin").mkdir()
    (D / "bin/xdg-open").write_text(f'#!/bin/sh\necho "$1" > "{D}/abre.txt"\n')
    (D / "bin/xdg-open").chmod(0o755)
    lanza("app", D, prog, "app", "--datos", D / "persona", "--puerto", P + 40, env=os.environ | {"PATH": f"{D}/bin:{os.environ['PATH']}", "DISPLAY": os.environ.get("DISPLAY", ":0")})
    navegador = urllib.request.build_opener(urllib.request.HTTPCookieProcessor())
    pagina = espera(lambda: navegador.open((D / "abre.txt").read_text().strip(), timeout=10).read(), 180)
    paso("el programa arranca y abre su página", pagina and b"<html" in pagina.lower(), (D / "app.log").read_text()[-900:])
    suya = corre(prog, "silla", "ver", "--datos", D / "persona", vale=(0, 1, 2))
    paso("lleva la red dentro y ve los nueve puestos en la cadena", sum(d.lower() in suya.lower() for x in altas.values() for d in x["publicas"]["puestos"].values()) == 9, suya)

    if not a.sin_carrera:
        falta = red["contratos"]["genesis"] - time.time()
        di(f"7. La red empieza dentro de {max(0, falta):.0f} s")
        abre = lambda: any(re.search(r"Mesa abierta en el puerto \d+: carrera [0-9a-f]+", (D / f"servidor-{i}.log").read_text()) for i in altas)
        paso("llegada la hora, un puesto abre solo la primera carrera para enseñar a la IA", espera(abre, max(0, falta) + 420, 2), "\n".join((D / f"servidor-{i}.log").read_text()[-700:] for i in altas))
        paso("sigue desde lo que ya había aprendido la red", any("Busco lo que ya ha aprendido la red" in (D / f"servidor-{i}.log").read_text() for i in altas))
    errores = [l[:300] for i in altas for l in (D / f"servidor-{i}.log").read_text().splitlines() if "level=ERROR" in l or l.startswith("panic")]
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
