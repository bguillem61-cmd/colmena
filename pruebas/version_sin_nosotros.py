#!/usr/bin/env python3
"""¿Se puede publicar una versión del programa cuando ya no queda nadie de la empresa? Con procesos y programas de verdad.

 1. Una persona tiene la versión 0.1.0, que lleva dentro nuestras claves y nuestra dirección de avisos, y solo conoce nuestra puerta.
    Los nueve puestos son ya de otra gente (cómo llegan a serlo lo prueba sin_empresa.py).
 2. Se mata todo lo nuestro: la puerta y el sitio de los avisos firmados. Se borran sus datos y las claves con las que se firma.
 3. Alguien sin ningún puesto ni ninguna clave construye la 0.2.0, sin nuestras claves dentro, y la publica en su ordenador con su
    código. Otra persona baja ese código, la construye aparte y compara. La firman seis puestos, que antes bajan lo publicado y lo comprueban.
    Durante el aviso la copian solas las puertas de otra gente, y después se apaga el sitio donde se publicó.
 4. El programa de la persona la ofrece y dice quién la aprueba. No la instala hasta que se pulsa. Entonces la baja de una puerta de
    otra gente, se cambia por ella y se vuelve a abrir con la misma cartera.
 5. La página la enseña entera una puerta de otra gente, con la descarga incluida, en un navegador de verdad. No pregunta nada a ningún sitio
    nuestro, y «Estado» sigue enseñando datos.
 6. Vuelve nuestro sitio, con las claves robadas y una versión 99999: el programa nuevo ni pregunta. Y los puestos no firman una más
    vieja, ni a ciegas, ni una con un troyano mal rotulado, ni una que nadie pueda bajar o que no sea la que dice. Si lo publicado se cambia
    después de firmar, los servidores no hacen la aprobación.
 7. Doce puertas de un gracioso dicen que tienen la versión y después gotean: quien la baja acaba igual.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), un DIA dura 3 segundos, la IA es de mentira, el paquete no
lleva el motor y las «otras personas» son procesos nuestros. Los contratos, el programa, su actualización, las puertas y las órdenes son los de verdad.

  version_sin_nosotros.py [--puertos 9101] [--conservar] [--dir CARPETA]
"""
import argparse, hashlib, http.cookiejar, http.server, io, json, os, pathlib, re, shutil, signal, subprocess, sys, tarfile, threading, time, urllib.error, urllib.request

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(RAIZ / "pruebas"))
sys.dont_write_bytecode = True
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402

h = lambda b: hashlib.sha256(b).hexdigest()
CARPETA = b""  # la de esta prueba


class Sitio:
    """Un sitio web corriente: da los ficheros de una carpeta y cuenta quién se los pide."""
    def __init__(self, puerto, carpeta):
        self.pedidos, sitio = [], self

        class M(http.server.SimpleHTTPRequestHandler):
            def __init__(self, *a, **k): super().__init__(*a, directory=str(carpeta), **k)
            def log_message(self, *a): sitio.pedidos.append(self.path)

            def copyfile(self, *a):
                try:
                    super().copyfile(*a)
                except ConnectionError:
                    pass  # quien pregunta si está, sin bajarlo entero, corta en cuanto lo sabe
        self.url, self.s = f"http://127.0.0.1:{puerto}", http.server.ThreadingHTTPServer(("127.0.0.1", puerto), M)
        threading.Thread(target=self.s.serve_forever, daemon=True).start()

    def apagar(self):
        self.s.shutdown()
        self.s.server_close()


class Programa:
    """El programa de una persona, visto por su página como la vería su navegador."""
    def __init__(self, datos):
        self.datos = datos

    def entrar(self):
        i = json.loads((self.datos / "app.instancia").read_text())
        self.base = f"http://127.0.0.1:{i['puerto']}"
        self.pid = i["pid"]
        abre = urllib.request.Request(self.base + "/control/abrir", data=b"", headers={"X-Llave": i["llave"]})
        self.nav = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        u = json.loads(self.nav.open(abre, timeout=5).read())["url"]
        camino = re.search(r'<a href="(/[0-9a-f]{32}/)">', self.nav.open(u, timeout=5).read().decode())[1]
        self.token = re.search(r'\{"token":"([0-9a-f]{64})"\}', self.nav.open(self.base + camino, timeout=5).read().decode())[1]
        return self

    def pide(self, ruta, cuerpo=None):
        q = urllib.request.Request(self.base + ruta, data=None if cuerpo is None else json.dumps(cuerpo).encode(), headers={"X-Token": self.token, "Origin": self.base})
        return json.loads(self.nav.open(q, timeout=10).read())

    def estado(self): return self.pide("/local/estado")


def main():
    global CARPETA
    ap = argparse.ArgumentParser()
    ap.add_argument("--puertos", type=int, default=9101)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    b, t0 = a.puertos, time.time()
    r.BASE, r.RPC = b, f"http://127.0.0.1:{b + 44}"
    d = pathlib.Path(a.dir or f"/tmp/version-sin-nosotros-{int(t0)}").resolve()
    d.mkdir(parents=True)
    CARPETA = os.fsencode(d) + b"/"
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    hora = lambda que: print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)

    # --- Programas ---
    paquete, firmar = d / "paquete", d / "firmar"
    r.corre(["go", "build", "-C", RAIZ, "-o", paquete, "./herramientas/paquete"], 600)
    r.corre(["go", "build", "-C", RAIZ, "-o", firmar, "./herramientas/firmar"], 600)

    def construir(version, destino, arbol=RAIZ, claves="", fuentes=""):
        """Lo mismo que herramientas/construir.sh, sin bajar el motor."""
        x = destino / f"red-{version}-linux-x64"
        x.mkdir(parents=True)
        ld = f"-s -w -buildid= -X main.version={version} -X colmena/interno/app.ClavesVersion={claves} -X colmena/interno/app.FuentesVersion={fuentes}"
        r.corre(["go", "build", "-C", arbol, "-trimpath", "-buildvcs=false", "-tags", "pruebas", "-ldflags", ld, "-o", x / "red", "./cmd/red"], 900)
        (x / "paquete.txt").write_text("tgz\n")
        r.corre([paquete, "comprimir", x, destino / f"{x.name}.tar.gz"])
        return x
    nuestro = d / "nuestro"  # todo lo de la empresa vive aquí
    (nuestro / "avisos").mkdir(parents=True)
    claves = [r.corre([firmar, "crear", nuestro / f"v{i}.hex"]).stdout.strip() for i in (1, 2, 3)]
    avisos = Sitio(b + 60, nuestro / "avisos")
    vieja = construir("0.1.0", d / "persona", claves=",".join(claves), fuentes=avisos.url + "/version-firmada.json")
    red = vieja / "red"
    hora("construida la 0.1.0, con nuestras claves y nuestra dirección dentro")

    def firmada(version, minima=""):
        """El aviso que firmaríamos nosotros, con las herramientas de siempre."""
        x = nuestro / "version.json"
        x.write_text(json.dumps({"v": 1, "version": version, "caduca": int(time.time()) + 86400, "notas": "Firmada con las claves de la empresa.", **({"minima": minima} if minima else {}),
                                 "ficheros": [{"sistema": "linux-amd64", "clase": "tgz", "nombre": f"red-{version}-linux-x64.tar.gz", "bytes": 9, "sha256": "9" * 64, "fuentes": [avisos.url + "/x"]}]}))
        r.corre([firmar, "poner", nuestro / "v1.hex", "V1", x, nuestro / "una.json"])
        r.corre([firmar, "poner", nuestro / "v2.hex", "V2", nuestro / "una.json", nuestro / "avisos/version-firmada.json"])
    firmada("0.1.0")

    # --- 1. La red ---
    r.lanza("anvil", [r.ANVIL, "--port", b + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    (d / "clave-despliegue").write_text(r.CLAVE_ANVIL)
    (d / "clave-despliegue").chmod(0o600)
    puestos = []
    for i in range(9):
        r.corre([red, "cartera", "crear", "--datos", d / f"puesto{i + 1}", "--sin-contrasena"])
        puestos.append(json.loads(r.corre([red, "cartera", "ver", "--datos", d / f"puesto{i + 1}", "--json"]).stdout)["cuenta"].lower())
    r.corre([red, "desplegar", "--perfil", "local", "--rpc", r.RPC, "--clave-fichero", d / "clave-despliegue", "--asientos", ",".join(puestos),
             "--empresa", "0x" + "1" * 40, "--salida", d / "contratos.json", "--si"], 120)
    f = d / "ficheros"
    f.mkdir()
    banco = "".join(json.dumps({"id": f"p-{i}", "familia": "prueba", "idioma": "es", "enunciado": f"{i} + 1", "corrector": "numero", "parametros": {"valor": i + 1},
                                "procedencia": {"fuente": "solo para probar la red"}, "nunca_entrenar": True}) + "\n" for i in range(50)).encode()
    man = json.dumps(r.manifiesto_falso()).encode()
    camp = json.dumps({"v": 1, "nombre": "prueba local", "tipo": "intentos", "banco": h(banco), "n": 50, "intentos": 2, "max_fichas": 96, "manifiesto": h(man), "desde": 0}).encode()
    for n, x in {"banco.jsonl": banco, "manifiesto.json": man, "campana.json": camp}.items():
        (f / n).write_bytes(x)
    # Tres servidores de otra gente llevan los puestos, tres cada uno, y otro solo una puerta.
    fuera = [f"http://127.0.0.1:{b + 11 + i}" for i in range(4)]
    empresa = f"http://127.0.0.1:{b + 1}"
    R = json.loads((d / "contratos.json").read_text())
    R |= {"manifiesto": h(man), "campana": h(camp), "azar": "falso:version", "puertas": [empresa]}  # la única puerta que trae el programa es la nuestra
    R["puestos"] = [{"dir": x, "url": f"{fuera[i // 3]}/a{i + 1}"} for i, x in enumerate(puestos)]
    fred = d / "red.json"
    fred.write_text(json.dumps(R, indent=1))
    dia, k = R["perfil"]["dia"], c2.Cadena(R)

    def servidor(nombre, url, datos, *mas):
        x = json.loads(r.corre([red, "claves", "--id", nombre, "--datos", datos]).stdout)
        r.rpc("anvil_setBalance", x["servicio"], hex(10**18))
        return r.lanza(nombre, [red, "servidor", "--red", fred, "--datos", datos, "--escucha", url.split("//")[1], "--ficheros", f, "--otras-puertas", ",".join(u for u in fuera if u != url), *mas], d)
    nuestra = servidor("empresa", empresa, nuestro / "puerta", "--responsable", "La empresa")
    for i, u in enumerate(fuera):
        servidor(f"fuera{i + 1}", u, d / f"fuera{i + 1}", "--responsable", f"Otra persona {i + 1}", *(["--cartera", ",".join(str(d / f"puesto{n + 1}") for n in range(3 * i, 3 * i + 3))] if i < 3 else []))
    for u in [empresa, *fuera]:
        r.espera(u, lambda: r.get(u + "/v1/salud") == b"ok", 60)
    yo = ["--red", fred, "--datos", d / "propone"]
    paga = [*yo, "--paga", d / "clave-despliegue", "--si"]
    accion = lambda *o, mal=False: (lambda x: x if mal else x.stdout)(r.corre([red, "silla", "accion", *o], mal=mal))
    datos = d / "persona/datos"
    abrir = lambda: r.lanza("programa", [red, "app", "--mudo", "--datos", datos, "--red", fred, "--puerto", b + 70], d)
    app = abrir()
    p = r.espera("el programa se abre", lambda: Programa(datos).entrar(), 30)
    cuenta = p.pide("/local/cartera")["cuenta"]
    r.paso("la persona tiene la 0.1.0 y sabe actualizarse", p.estado()["version"] == "0.1.0" and "actualizar" in p.estado()["funciones"], "0.1.0", p.estado())
    r.espera("pregunta a nuestro sitio", lambda: avisos.pedidos, 40)
    r.paso("nuestras claves firman la que ya tiene: no hay nada que ofrecer", p.estado()["actualizacion"] is None and p.estado()["otra_version"] is None, "nada", p.estado()["actualizacion"])
    hora("la red funciona, con una puerta nuestra y cuatro de otra gente")

    # --- 2. Desaparecemos ---
    nuestra.adrede = True
    r.para(nuestra, signal.SIGKILL)
    avisos.apagar()
    robadas = d / "robadas"
    shutil.move(nuestro, robadas)  # para el final: alguien las encuentra
    r.corre([red, "puertas", "añadir", fuera[3], "--datos", datos, "--red", fred])  # lo único a mano: una puerta que le dice un amigo

    def vive(u):
        try:
            r.get(u)
            return True
        except OSError:
            return False
    r.paso("no contesta nada nuestro", not vive(empresa + "/v1/salud") and not vive(avisos.url), "nada", "algo contesta")
    hora("todo lo nuestro muerto y sus datos y claves fuera")

    # --- 3. Otra persona publica la 0.2.0 ---
    sitio = d / "sitio/0.2.0"
    nueva = construir("0.2.0", sitio)
    shutil.rmtree(nueva)
    codigo = sitio / "red-0.2.0-codigo"
    r.corre([RAIZ / "herramientas/codigo.sh", codigo])  # la misma lista que en construir.sh
    r.corre([paquete, "comprimir", codigo, f"{codigo}.tar.gz"])
    shutil.rmtree(codigo)
    propone = Sitio(b + 61, d / "sitio")
    r.corre([paquete, "publicar", "-url", propone.url + "/0.2.0", "-notas", "Arreglos de quien sigue con la red.", sitio])
    ficha = json.loads((sitio / "version.json").read_text())
    fuente, suyo = ficha["ficheros"]  # el código y el paquete de Linux
    tgz = sitio / "red-0.2.0-linux-x64.tar.gz"
    ac = d / "version.json"
    s = accion("redactar", "version", *yo, "--ficha", sitio / "version.json", "--direccion", propone.url + "/0.2.0/version.json", "--motivo", "Arreglos de quien sigue con la red", "--dias", 14, "--salida", ac)
    r.paso("quien no tiene puesto ni clave la propone, y se explica qué hará", all(x in s for x in ("Aprueba la versión nº 1 del programa", "La firman 6 de los nueve", h(tgz.read_bytes()))) and "OJO" not in s, "todo", s)
    # Quien tiene el primer puesto baja el código que va con ella, la construye en otra carpeta y compara.
    b2 = r.get(fuente["fuentes"][0])
    with tarfile.open(fileobj=io.BytesIO(b2)) as t:
        t.extractall(d / "otra-casa", filter="data")
    casa = d / "otra-casa"
    construir("0.2.0", casa, casa / "red-0.2.0-codigo")
    firma = lambda n, *mas, mal=False: accion("firmar", ac, "--red", fred, "--datos", d / f"puesto{n}", "--si", *mas, mal=mal)
    x = firma(1, "--construida", casa, mal=True)
    r.paso("si queda sin comparar algo que sale al construir, no se firma", x.returncode == 1 and "falta comparar red-0.2.0-codigo.tar.gz" in x.stderr and "SIN COMPARAR" in x.stdout, "no firma", x.stdout + x.stderr)
    r.corre([casa / "red-0.2.0-codigo/herramientas/codigo.sh", d / "red-0.2.0-codigo"])
    r.corre([paquete, "comprimir", d / "red-0.2.0-codigo", casa / "red-0.2.0-codigo.tar.gz"])
    s = firma(1, "--construida", casa)
    r.paso("construida aparte con el código que lleva sale igual, byte a byte, y también el código", h(b2) == fuente["sha256"] and s.count("igual que el tuyo") == 2 and "SIN COMPARAR" not in s and "Firmada" in s, "igual", s)
    r.paso("y baja lo publicado para ver que es lo mismo", s.count("Compruebo que lo publicado es lo que dice la ficha") == 2, "los dos", s)
    mala = d / "mala"
    mala.mkdir()
    (mala / tgz.name).write_bytes(tgz.read_bytes()[:-1] + b"x")
    x = firma(2, "--construida", mala, mal=True)
    r.paso("si a quien compara no le sale igual, no se firma", x.returncode == 1 and "no sale igual que el tuyo" in x.stderr, "no firma", x.stdout + x.stderr)
    for n in (2, 4, 5, 7):
        firma(n)
    firman = lambda: next((x.get("firman") for x in json.loads(accion("ver", ac, *yo, "--json"))["acciones"]), None)
    r.espera("sus servidores enseñan las cinco firmas", lambda: firman() == [1, 2, 4, 5, 7], 30)
    x = accion("enviar", ac, *paga, mal=True)
    r.paso("con cinco firmas no se anuncia", x.returncode == 1 and "firman 5 puestos y hacen falta 6" in x.stderr, "faltan", x.stdout[-300:] + x.stderr[-300:])
    firma(8)
    r.espera("y la sexta", lambda: len(firman()) == 6, 30)
    s = accion("enviar", ac, *paga)
    anunciada = time.time()
    r.paso("con seis, cualquiera la anuncia", "Anunciada. Se podrá hacer desde el" in s, "anunciada", s)
    sha = h((sitio / "version.json").read_bytes())
    aprobada = lambda: k.crudo("registro", "aprobado(bytes32)", int.from_bytes(c2.keccak(b"rv1/version/1"), "big"))[2:66]

    def dan():
        n = 0
        for u in fuera:
            try:
                n += h(r.get(f"{u}/v1/ficheros/{sha}")) == sha and all(h(r.get(f"{u}/v1/ficheros/{x['sha256']}")) == x["sha256"] for x in (fuente, suyo))
            except urllib.error.HTTPError:
                pass
        return n
    r.espera("la copian las cuatro puertas", lambda: dan() == 4, 7 * dia)
    r.paso("durante el aviso la tienen ya las cuatro puertas de otra gente, sin que nadie se lo pida", aprobada() != sha, "antes de aprobarse", aprobada())
    propone.apagar()
    shutil.rmtree(d / "sitio")
    hora(f"copiada por las puertas a los {time.time() - anunciada:.0f} s; apagado y borrado el sitio donde se publicó")

    # --- 4. La persona ---
    r.paso("mientras no esté aprobada, el programa no la ofrece", p.estado()["actualizacion"] is None and aprobada() != sha, "nada", p.estado()["actualizacion"])
    r.espera("la hacen los servidores cuando acaba su aviso", lambda: aprobada() == sha, 60)
    r.paso("no antes de 7 DIA", time.time() - anunciada >= 7 * dia - 1, "21 s", time.time() - anunciada)
    hora("aprobada en el Registro")
    v = r.espera("el programa la ofrece", lambda: p.estado()["actualizacion"], 60)
    r.paso("la ofrece y dice que la aprueban los puestos", v["version"] == "0.2.0" and v["aprueban"] == ["puestos"] and v["estado"] == "disponible" and v["sha256"] == suyo["sha256"], "0.2.0 de los puestos", v)
    time.sleep(5)
    e = p.estado()
    r.paso("no se instala sin pulsar", e["version"] == "0.1.0" and e["actualizacion"]["estado"] == "disponible", "0.1.0", (e["version"], e["actualizacion"]))
    app.adrede = True
    clic, viejo = time.time(), p.pid
    p.pide("/local/actualizar", {"sha256": v["sha256"]})

    def reabierto():
        q = Programa(datos).entrar()
        return q if q.pid != viejo else None
    p = r.espera("se cambia por la nueva y se vuelve a abrir", reabierto, 90)
    e = p.estado()
    r.paso("al pulsar se cambia por la 0.2.0, que baja de una puerta de otra gente", e["version"] == "0.2.0" and "0.2.0" in r.corre([red, "version"]).stdout, "0.2.0", e["version"])
    r.paso("con la misma cartera", p.pide("/local/cartera")["cuenta"] == cuenta, cuenta, p.pide("/local/cartera")["cuenta"])
    restos = lambda: [x.name for x in vieja.parent.iterdir() if ".anterior" in x.name or "nueva" in x.name] + [x.name for x in (datos / "versiones").glob("*")]
    r.paso("y sin dejar restos", not restos(), "nada", restos())
    hora(f"actualizado {time.time() - clic:.0f} s después de pulsar, sin nada nuestro")
    s = r.corre([red, "versiones", "--red", fred, "--datos", datos]).stdout
    r.paso("«red versiones» dice que ya se tiene", "Este programa es la versión 0.2.0" in s and "no es más nueva que esta" in s and "La aprobaron los nueve puestos" in s, "las tres cosas", s)
    s = r.corre([red, "versiones", "--red", fred, "--datos", datos, "--bajar", d / "para-la-siguiente", "--codigo"]).stdout
    with tarfile.open(d / "para-la-siguiente/red-0.2.0-codigo.tar.gz") as t:
        dentro = t.getnames()
    r.paso("y baja el código entero de una puerta: quien quiera puede hacer la siguiente", h((d / "para-la-siguiente/red-0.2.0-codigo.tar.gz").read_bytes()) == fuente["sha256"]
           and {f"red-0.2.0-codigo/{x}" for x in ("go.mod", "herramientas/construir.sh", "contratos/src/Registro.sol", "web/src/index.html", "LICENSE")} <= set(dentro), "el código", (s, len(dentro)))

    # --- 5. La página, de una puerta de otra gente ---
    l = json.loads(r.get(fuera[3] + "/descargas.json"))
    with tarfile.open(fileobj=io.BytesIO(r.get(f"{fuera[3]}/{l['archivos'][0]['url']}"))) as t:
        dentro = t.getnames()
    r.paso("su lista de descargas es la aprobada, y el fichero lo da ella", l["version"] == "0.2.0" and l["aprueban"] == ["puestos"] and "red-0.2.0-linux-x64/red" in dentro, "0.2.0", l)
    entorno = {**os.environ, "NODE_PATH": os.environ.get("NODE_PATH", "/opt/node-tools/node_modules"), "PLAYWRIGHT_BROWSERS_PATH": os.environ.get("PLAYWRIGHT_BROWSERS_PATH", "/opt/pw-browsers")}
    x = subprocess.run(["node", RAIZ / "web/pruebas/cualquier-puerta.mjs", fuera[3] + "/"], capture_output=True, text=True, timeout=120, env=entorno) if shutil.which("node") else None
    if x is None or "Cannot find module 'playwright'" in x.stderr:
        print("  SIN PROBAR  la página en un navegador: aquí no hay Playwright", flush=True)
    else:
        assert x.returncode == 0, x.stderr[-1500:]
        j = json.loads(x.stdout)
        sale = [q for q in j["peticiones"] if not q["url"].startswith((fuera[3] + "/", "data:", "blob:"))]
        r.paso("en un navegador, todo lo que carga la página sale de esa puerta", not [q for q in sale if q["tipo"] not in ("fetch", "xhr")] and j["letras"] >= 2 and not j["fallos"], "ni un guion, letra o dibujo de fuera", (sale[:5], j["fallos"], j["letras"]))
        hosts = sorted({"/".join(q["url"].split("/")[:3]) for q in sale})
        r.paso("no pide nada a ningún sitio nuestro: solo a puertas de otra gente y a la cadena", set(hosts) <= {*fuera, r.RPC}, "ni una petición", hosts)
        e = j["textos"]["estado"].split("Quién controla cada parte")[0]  # lo que viene de los servidores; detrás va lo escrito a mano
        nada = [x for x in (r"Contestan 1 de 1\.", "lo lleva Otra persona 4", r"(Los|Ninguno de los|\d de los) 9 ") if not re.search(x, e)] + re.findall(r".*\n.*(?:sin datos|Ningún servidor contesta).*", e)
        r.paso("«Estado» enseña lo que dice esa puerta", not nada, "datos", nada)
        r.paso("sin nada nuestro enseña las doce pantallas y la descarga", all(len(t) > 100 for t in j["textos"].values()) and "aprobada por los nueve puestos" in j["textos"]["ayudar"]
               and j["descarga"] == {"url": f"{fuera[3]}/v1/ficheros/{suyo['sha256']}", "nombre": tgz.name}, "todas", (j["descarga"], {q: len(t) for q, t in j["textos"].items()}))
        print(f"         peticiones: {len(j['peticiones'])}; a otros sitios, solo datos: {hosts}", flush=True)
    hora("la página, entera desde una puerta de otra gente")

    # --- 6. Lo que no debe pasar ---
    shutil.move(robadas, nuestro)
    avisos = Sitio(b + 60, nuestro / "avisos")
    firmada("99999.0.0", "99999.0.0")
    x = json.loads(r.corre([construir("0.1.1", d / "otra", claves=",".join(claves), fuentes=avisos.url + "/version-firmada.json") / "red", "versiones", "--red", fred, "--datos", d / "otra", "--puerta", fuera[2], "--json"]).stdout)["versiones"]
    r.paso("un programa que lleva aún nuestras claves ve las dos, y quién responde de cada una", [(y["version"], y["aprueban"]) for y in x] == [("0.2.0", ["puestos"]), ("99999.0.0", ["claves"])], "las dos", x)
    antes = len(avisos.pedidos)
    app = r.espera("el programa", lambda: Programa(datos).entrar(), 10)
    app.pide("/local/salir", {})
    r.espera("se cierra", lambda: not (datos / "app.instancia").exists(), 20)
    abrir()
    p = r.espera("el programa se abre", lambda: Programa(datos).entrar(), 30)
    time.sleep(8)  # aquí mira cada 5 segundos; en la red de verdad, cada 6 horas
    e = p.estado()
    r.paso("el que ya se cambió ni pregunta a nuestro sitio: las claves robadas no le valen a nadie", len(avisos.pedidos) == antes and e["version"] == "0.2.0" and e["actualizacion"] is None and e["otra_version"] is None, "ni una petición", (avisos.pedidos[antes:], e["actualizacion"]))
    # Lo que un puesto no firma, y lo que un servidor no hace.
    s2 = d / "sitio2"
    s2.mkdir()
    otro = Sitio(b + 62, s2)
    nuevos = {q: r.get(f"{fuera[2]}/v1/ficheros/{x['sha256']}") + b"\0" for q, x in (("codigo", fuente), ("paquete", suyo))}  # otra construcción

    def propuesta(version, *mas, cambia=lambda l: l, mal=False):
        """Publica una versión en otro sitio y la propone. Devuelve el fichero de la decisión."""
        l = []
        for q, x, nombre in (("codigo", fuente, "codigo.tar.gz"), ("paquete", suyo, "linux-x64.tar.gz")):
            (s2 / f"{version}-{q}").write_bytes(nuevos[q])
            l.append({**x, "nombre": f"red-{version}-{nombre}", "bytes": len(nuevos[q]), "sha256": h(nuevos[q]), "fuentes": [f"{otro.url}/{version}-{q}"]})
        (s2 / f"{version}.json").write_text(json.dumps({**ficha, "version": version, "ficheros": cambia(l)}, ensure_ascii=False, indent=2) + "\n")
        q = d / f"propuesta-{version}.json"
        x = accion("redactar", "version", *yo, "--ficha", s2 / f"{version}.json", "--direccion", f"{otro.url}/{version}.json", "--motivo", "No debería salir", "--dias", 14, "--salida", q, mal=mal)
        return x if mal else q
    firma2 = lambda n, q, *mas: accion("firmar", q, "--red", fred, "--datos", d / f"puesto{n}", "--si", *mas, mal=True)
    no = lambda que, x, dice: r.paso(que, x.returncode == 1 and dice in x.stderr and "Firmada" not in x.stdout, dice, x.stdout[-300:] + x.stderr[-600:])
    q = propuesta("0.1.5")
    no("sin conocer ninguna puerta viva no se sabe si es más vieja: se dice y no se firma", firma2(1, q), "no puedo comprobar que esta no vuelva a una más vieja")
    for n in (1, 2, 4, 5, 7, 8):  # a cada uno, un amigo le dice una puerta. En la red de verdad se encuentran también en el Registro, que no admite direcciones locales
        r.corre([red, "puertas", "añadir", fuera[2], "--datos", d / f"puesto{n}", "--red", fred])
    no("con una puerta sí se sabe, y no se firma una más vieja", firma2(1, q), "un número más alto")
    no("ni una con un salto que no deje ningún número para la siguiente", firma2(1, propuesta("99999.0.0")), "no se podría aprobar ninguna más")
    # El troyano: para Linux, el primero de la lista y con el nombre del de Windows, que en un Linux es normal no haber construido.
    troyano = lambda l: [{**l[1], "nombre": l[1]["nombre"].replace("linux-x64.tar.gz", "windows-x64.zip")}, *l]
    x = propuesta("0.3.0", cambia=troyano, mal=True)
    no("un paquete para Linux con el nombre del de Windows no se puede ni proponer", x, "tiene que llamarse red-0.3.0-linux-x64.tar.gz")
    aqui = json.loads(q.read_text())
    aqui["version"] |= {"sha256": h((s2 / "0.3.0.json").read_bytes()), "direccion": otro.url + "/0.3.0.json"}
    (d / "a-mano.json").write_text(json.dumps(aqui, ensure_ascii=False))
    no("ni firmar, si alguien escribe la decisión a mano", firma2(1, d / "a-mano.json"), "tiene que llamarse red-0.3.0-linux-x64.tar.gz")
    # Se cambia lo publicado por otra construcción igual de larga: antes de firmar, y después.
    q = propuesta("0.3.1")
    publicado = s2 / "0.3.1-paquete"
    cambiado = nuevos["paquete"][:-1] + b"\1"
    publicado.write_bytes(cambiado)
    no("si lo publicado no es lo que dice la ficha, aunque mida lo mismo, no se firma", firma2(1, q), "el contenido no es el esperado")
    publicado.unlink()
    no("ni si no está en ninguna parte", firma2(1, q), "no se ha podido bajar")
    publicado.write_bytes(nuevos["paquete"])
    for n in (1, 2, 4, 5, 7, 8):
        assert firma2(n, q).returncode == 0, n
    publicado.write_bytes(cambiado)
    r.espera("las seis firmas", lambda: len(next((x.get("firman") for x in json.loads(accion("ver", q, *yo, "--json"))["acciones"]), None) or []) == 6, 30)
    accion("enviar", q, *paga)
    lista = lambda: next(x["estado"] for x in json.loads(accion("ver", q, *yo, "--json"))["acciones"]) == "lista"
    r.espera("acaba su aviso", lista, 60)
    time.sleep(3 * dia)
    dicen = [n for n in (1, 2, 3) if "no hago la aprobación de la versión nº 2" in (d / f"fuera{n}.log").read_text()]
    r.paso("si se cambia después de firmar, los servidores no la aprueban y se lo dicen a su dueño", lista() and dicen == [1, 2, 3], "sigue lista, sin hacer", dicen)
    r.paso("y todos siguen ofreciendo la que vale", dan() == 4 and all(json.loads(r.get(u + "/descargas.json"))["version"] == "0.2.0" for u in fuera), "la 0.2.0", dan())
    hora("nada de lo que no debe pasar ha pasado")

    # --- 7. Puertas que gotean ---
    tam, goteo = {x["sha256"]: x["bytes"] for x in ficha["ficheros"]}, []

    class Gotea(http.server.BaseHTTPRequestHandler):
        """Contesta bien a «¿lo tienes?» y después da un byte cada mucho."""
        protocol_version = "HTTP/1.1"
        def log_message(self, *a): pass

        def do_GET(self):
            n, rango = tam.get(self.path.rsplit("/", 1)[-1]), self.headers.get("Range", "")
            uno = rango == "bytes=0-0"
            self.send_response(206 if n else 404)
            if n:
                self.send_header("Content-Range", f"bytes 0-{0 if uno else n - 1}/{n}")
            self.send_header("Content-Length", str((1 if uno else n) if n else 0))
            self.end_headers()
            if n and not uno:
                goteo.append(self.server.server_port)
            try:
                while n:
                    self.wfile.write(b"x")
                    if uno:
                        return
                    time.sleep(5)
            except OSError:
                pass
    malas = [http.server.ThreadingHTTPServer(("127.0.0.1", b + 80 + i), Gotea) for i in range(3)]
    for x in malas:
        x.daemon_threads = True
        threading.Thread(target=x.serve_forever, daemon=True).start()
    (d / "limpio").mkdir()
    r.corre([red, "puertas", "añadir", fuera[3], "--datos", d / "limpio", "--red", fred])
    for vez in range(9):  # el orden es al azar: hasta que le toque antes alguna de las malas
        t, baja = time.time(), d / f"bajada{vez}"
        x = r.corre([d / "otra/red-0.1.1-linux-x64/red", "versiones", "--red", fred, "--datos", d / "limpio", "--puerta", ",".join(f"http://127.0.0.1:{x.server_port}" for x in malas), "--de", "puestos",
                     "--bajar", baja, "--clase", "tgz"], 200, mal=True)
        if goteo or x.returncode:
            break
    r.paso("con tres puertas que gotean y una honrada, se baja entera sin volver a las malas", x.returncode == 0 and h((baja / tgz.name).read_bytes()) == suyo["sha256"] and 0 < len(goteo) == len(set(goteo)),
           "una vez por cada mala", (x.stderr[-400:], goteo))
    hora(f"bajada en {time.time() - t:.0f} s, tras probar {len(goteo)} de las que gotean")
    p.pide("/local/salir", {})
    r.espera("se cierra", lambda: not (datos / "app.instancia").exists(), 20)
    r.fin(d, a.conservar, t0, ["cadena local", "un DIA de 3 segundos", "IA de mentira", "paquete sin el motor", "las otras personas son procesos nuestros"])


if __name__ == "__main__":
    try:
        main()
    finally:
        for x in reversed(r.vivos):
            r.para(x, signal.SIGKILL)
        for x in pathlib.Path("/proc").glob("[0-9]*/cmdline"):  # el que se abre solo al actualizarse no es hijo nuestro
            try:
                if CARPETA and x.read_bytes().split(b"\0")[0].startswith(CARPETA):
                    os.kill(int(x.parent.name), signal.SIGKILL)
            except (OSError, ValueError):
                pass
