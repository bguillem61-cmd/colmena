#!/usr/bin/env python3
"""Pone en marcha una red de verdad, paso a paso. Cada paso se puede repetir sin daño y dice qué ha hecho.
El orden y cómo saber que cada uno ha salido bien están en PASOS.md.

  ensayo.py claves                      crea las tres claves con las que se dan órdenes a los servidores
  ensayo.py version ETIQUETA            apunta la versión publicada y su resumen
  ensayo.py encender [--recuperar]      crea los servidores que falten y espera a que contesten. Con --recuperar nacen sin las
                                        llaves de sus puestos, para mandarles las de uno perdido
  ensayo.py reiniciar                   apaga y enciende cada servidor y mira desde fuera que vuelve a contestar
  ensayo.py copia-llaves                junta en un fichero la copia cerrada de las llaves de los nueve puestos
  ensayo.py comisiones PERFIL [--cuentas N] [--si]    reparte el dinero de las comisiones para todo el ensayo
  ensayo.py contratos PERFIL [--si]     crea los contratos y junta la red
  ensayo.py orden [--simulacro S=TIPO:SEGUNDOS] [--firman K2,K3] [--primero S]
                                        firma la orden, la da a un servidor y, si contesta bien, a los demás
  ensayo.py mirar                       salud, orden, puestos, pagos y si llega el dinero de las comisiones

Lo privado (claves de las órdenes, cartera que paga, códigos) vive fuera del repositorio, en RED_SECRETOS.
El perfil «definitivo» no se puede usar aquí: necesita el permiso expreso de la dueña del proyecto.
"""
import argparse, base64, hashlib, json, os, pathlib, re, socket, subprocess, sys, time, urllib.request
import nube

AQUI = pathlib.Path(__file__).resolve().parent
RAIZ = AQUI.parent
S = pathlib.Path(os.environ.get("RED_SECRETOS", "/root/herr/secretos"))
D = S / "despliegue"
RED = os.environ.get("RED", "red")
RPC = ["https://arb1.arbitrum.io/rpc", "https://arbitrum-one-rpc.publicnode.com", "https://arbitrum.drpc.org"]
CONF = pathlib.Path(os.environ.get("RED_CONF", AQUI / "servidores.json"))
RAMA = "ordenes"  # rama pública donde los servidores leen la orden y los ficheros de la red
CLAVES = ("K1", "K2", "K3")
AVERIAS = ("parar", "sin-azar", "azar-falso", "azar-viejo", "sin-cadena", "cadena-mentirosa")
# Con esto se reconocen, dentro del programa, los huecos sin rellenar de los textos legales (web/src/textos/legal.ts).
HUECOS = ("EMPRESA", "COMPANY", "NIF", "TAX", "DIRECCIÓN", "ADDRESS", "CORREO", "MAIL", "TELÉFONO", "PHONE", "REGISTR", "PROVEEDORES",
          "PROVIDERS", "PENDI", "ABOGADO", "LAWYER", "SI LO HAY", "IF ANY")


def conf(): return json.loads(CONF.read_text())
def guardar_conf(c): CONF.write_text(json.dumps(c, indent=1, ensure_ascii=False) + "\n")
def sha(b): return hashlib.sha256(b).hexdigest()


def corre(*o, **k):
    r = subprocess.run([str(x) for x in o], text=True, capture_output=True, **k)
    if r.returncode:
        sys.exit(f"falla {' '.join(map(str, o[:3]))}:\n{r.stdout[-800:]}{r.stderr[-1500:]}")
    return r.stdout


def bajar(u, plazo=30):
    with urllib.request.urlopen(urllib.request.Request(u, headers={"User-Agent": "despliegue/1", "Cache-Control": "no-cache"}), timeout=plazo) as r:
        return r.read()


def repo():
    u = corre("git", "-C", RAIZ, "remote", "get-url", "origin").strip().removesuffix(".git")
    return "/".join(u.split("/")[-2:])


def leer(n, si_no=None):
    f = D / n
    return json.loads(f.read_text()) if f.exists() else si_no


def guardar(n, v):
    D.mkdir(parents=True, exist_ok=True)
    (D / n).write_text(json.dumps(v, indent=1, ensure_ascii=False))


# --- Las claves de las órdenes ---

def fichero_clave(n): return S / f"{n.lower()}.hex"


def claves():
    """Crea K1, K2 y K3. Una máquina nace con las tres partes públicas y ya no se pueden cambiar: por eso, desde el principio."""
    c = conf()
    S.mkdir(parents=True, exist_ok=True, mode=0o700)
    ll = c["llaves"]
    for n in CLAVES:
        if n in ll["publicas"]:
            continue
        pub = S / f"{n.lower()}.pub"
        if not fichero_clave(n).exists():
            pub.write_text(corre(RED, "firmar-orden", "--crear", fichero_clave(n)).strip())
        if not pub.exists():
            sys.exit(f"está {fichero_clave(n)} pero no su parte pública ({pub.name}). Si ninguna máquina nació con esa clave, apártala y repite: se hará otra")
        ll["publicas"][n] = pub.read_text().strip()
    # Los tres primeros días basta una firma. Después, siempre dos de las tres.
    ll["solo_hasta"] = ll["solo_hasta"] or int(time.time()) + 3 * 86400
    guardar_conf(c)
    print("claves públicas en servidores.json:", ", ".join(f"{n} {ll['publicas'][n][:12]}…" for n in CLAVES))
    print("las privadas están en", S, "- antes de tres días, guarda K2 y K3 en dos sitios distintos (PASOS.md)")


def firmar(o, quienes):
    """Firma con las claves que haya en esta máquina, o solo con las que se pidan, y comprueba lo mismo que mirarán los servidores."""
    ll = conf()["llaves"]
    tengo = [n for n in ll["publicas"] if fichero_clave(n).exists()]
    usar = quienes or tengo
    if set(usar) - set(tengo):
        sys.exit("aquí no está la clave " + ", ".join(sorted(set(usar) - set(tengo))))
    hacen = 1 if time.time() < ll["solo_hasta"] - 1800 else 2
    if len(usar) < hacen:
        sys.exit(f"hacen falta {hacen} firmas y aquí hay {len(usar)}: trae otra de las claves a {S} y repite")
    guardar("orden.json", o)
    f, entrada = D / "firmada.json", D / "orden.json"
    f.unlink(missing_ok=True)
    for n in usar:
        corre(RED, "firmar-orden", "--clave", fichero_clave(n), "--nombre", n, "--orden", entrada, "--salida", f)
        entrada = f
    print(corre(RED, "firmar-orden", "--comprobar", f, "--config", CONF).strip(), "Firman", ", ".join(usar))
    return f.read_bytes()


def version(etiqueta):
    claves()
    base = f"https://github.com/{repo()}/releases/download/{etiqueta}"
    try:
        lista = bajar(base + "/SHA256SUMS").decode()
    except OSError as e:
        sys.exit(f"no puedo bajar {base}/SHA256SUMS: {e}.\n¿Ha terminado GitHub de construirla? ¿Es público el repositorio? Los servidores leen de ahí sin contraseña")
    sumas = dict(reversed(l.split()) for l in lista.splitlines() if l.strip())
    nombre = next(n for n in sumas if n.startswith("red-") and n.endswith("-linux-x64.tar.gz"))
    b = bajar(f"{base}/{nombre}", 300)
    if sha(b) != sumas[nombre]:
        sys.exit("lo descargado no coincide con SHA256SUMS")
    import io, tarfile
    with tarfile.open(fileobj=io.BytesIO(b)) as t:
        m = next(x for x in t.getmembers() if x.name.endswith("/red") and x.isfile())
        prog = t.extractfile(m).read()
    # El programa suelto se publica en la rama de órdenes: así el servidor no tiene que abrir ningún paquete.
    publicar({"programa/" + sha(prog)[:16]: prog}, f"Programa de los servidores {etiqueta}")
    c = conf()
    c["programa"] = {"url": crudo("programa/" + sha(prog)[:16]), "sha256": sha(prog)}
    c["ordenes"] = [crudo("orden.json")]
    guardar_conf(c)
    print("versión", etiqueta, sha(prog))


def crudo(ruta): return f"https://raw.githubusercontent.com/{repo()}/{RAMA}/{ruta}"


def publicar(ficheros, mensaje):
    """Guarda ficheros en la rama de órdenes y la sube."""
    w = D / "rama"
    if not w.exists():
        D.mkdir(parents=True, exist_ok=True)
        if subprocess.run(["git", "-C", str(RAIZ), "fetch", "-q", "origin", f"{RAMA}:{RAMA}"], capture_output=True).returncode:
            corre("git", "-C", RAIZ, "worktree", "add", "--orphan", "-b", RAMA, w)
        else:
            corre("git", "-C", RAIZ, "worktree", "add", w, RAMA)
    for n, b in ficheros.items():
        (w / n).parent.mkdir(parents=True, exist_ok=True)
        (w / n).write_bytes(b if isinstance(b, bytes) else b.encode())
    corre("git", "-C", w, "add", "-A")
    if corre("git", "-C", w, "status", "--porcelain").strip():
        corre("git", "-C", w, "-c", "user.name=Claude", "-c", "user.email=noreply@anthropic.com", "commit", "-q", "-m", mensaje + " [skip ci]")
        corre("git", "-C", w, "push", "-q", "-u", "origin", RAMA)


# --- Los servidores ---

def maquinas():
    f = S / "servidores.json"
    return json.loads(f.read_text()) if f.exists() else {}


def altas():
    """Lo que ha enseñado cada servidor. Lo de una máquina que se ha rehecho no vale: sus claves murieron con la anterior. A la que
    nació sin llaves se le cuentan ya las recuperadas que esperan para ella."""
    m = maquinas()
    hay = {i: a for i, a in leer("altas.json", {}).items() if a.get("id") == m.get(i, {}).get("id")}
    for i, a in hay.items():
        if not a["publicas"]["puestos"] and (b := recuperadas(i, a)):
            a["publicas"]["puestos"] = json.loads(b)["puestos"]
    return hay


def codigo_maquina(a):
    """El código con el que se cierran cosas que solo puede abrir esa máquina."""
    return nube.codigo_de(base64.urlsafe_b64decode(a["publicas"]["clave_x"] + "="))


def recuperadas(i, a):
    """Las llaves que la dueña ha recuperado para una máquina. Se publican, y lo publicado lo lee cualquiera: solo valen cerradas para ella."""
    f = D / f"llaves-{i}.json"
    if not f.exists():
        return b""
    b = f.read_bytes()
    try:
        p = json.loads(b)
    except ValueError:
        p = {}
    if set(p) != {"v", "servidor", "codigo", "puestos", "enc", "ct"} or p["codigo"] != codigo_maquina(a):
        sys.exit(f"{f} no son llaves cerradas para la máquina {i} de ahora: quítalo de ahí o que la dueña las recupere otra vez para {codigo_maquina(a)}")
    if any(a["publicas"]["puestos"].get(n, d) != d for n, d in p["puestos"].items()):
        sys.exit(f"{i} nació con otras llaves y no las cambiará: nube.py borrar {i} y después ensayo.py encender --recuperar")
    return b


def encender(recuperar=False):
    for i in conf()["servidores"]:
        if i not in maquinas():
            print(corre(sys.executable, AQUI / "nube.py", "crear", i, *(["--sin-llaves"] if recuperar else [])).strip())
    hay, fin = altas(), time.time() + 900
    while len(hay) < len(conf()["servidores"]) and time.time() < fin:
        corre(sys.executable, AQUI / "nube.py", "estado")
        for i in conf()["servidores"]:
            if i in hay:
                continue
            r = subprocess.run([sys.executable, str(AQUI / "nube.py"), "alta", i], capture_output=True, text=True)
            if r.returncode == 0:
                a = json.loads(r.stdout)
                hay[i] = {"id": maquinas()[i]["id"], "url": "https://" + a["nombre"], "ip": a["ip"], "publicas": a["publicas"], "pais": conf()["servidores"][i].get("pais", "")}
                guardar("altas.json", hay)
                print("contesta", i, hay[i]["url"])
        time.sleep(10)
    if len(hay) < len(conf()["servidores"]):
        sys.exit("no contestan todos: " + ", ".join(set(conf()["servidores"]) - set(hay)))
    for i, a in hay.items():
        if not a["publicas"]["puestos"]:
            print(f"{i} no tiene llaves de puestos. Código para mandarle las recuperadas (PASOS.md, «Si se pierde un servidor»): {codigo_maquina(a)}")


def reiniciar():
    """De uno en uno. Un cortafuegos o un servicio mal puestos solo se descubren al arrancar de cero."""
    hechos = leer("reiniciados.json", {})
    for i in conf()["servidores"]:
        m = maquinas()[i]
        if hechos.get(i) == m["id"]:
            print(i, "ya se había probado")
            continue
        print(corre(sys.executable, AQUI / "nube.py", "reiniciar", i).strip())
        hechos[i] = m["id"]
        guardar("reiniciados.json", hechos)


# --- La copia de las llaves de los puestos ---

LEE_ESTO = [
    "Esta es la copia de las nueve llaves que aprueban los pagos de la red. Hace falta si se pierde un servidor.",
    "Está cerrada. Solo la abren las 12 palabras de la cartera que tiene el código de más abajo.",
    "Guárdala en dos sitios distintos, por ejemplo dos memorias USB en dos casas, y las 12 palabras en papel en otro sitio. No cambies nada de este fichero.",
    "No la publiques: a quien tuviera las palabras solo le faltaría este fichero.",
    "Para ver qué puestos guarda: red silla copia ver FICHERO",
    "Para comprobar que tus palabras la abren, sin que se vea ni se guarde nada: red silla copia probar FICHERO",
    "Si se pierde un servidor, los pasos están en despliegue/PASOS.md, en «Si se pierde un servidor».",
    "Las palabras se escriben solo en tu ordenador y solo cuando las pide el programa. Nadie del proyecto te las pedirá nunca, tampoco para recuperar un servidor.",
]


def previstos(hay): return sorted((int(n), d) for a in hay.values() for n, d in a["publicas"]["puestos"].items())


def no_cuadra(f, hay):
    """Por qué una copia no sirve para las llaves que tienen ahora los servidores. Vacío = sirve."""
    van, son = sorted((int(n), d) for p in f["paquetes"] for n, d in p["puestos"].items()), previstos(hay)
    if {f["codigo"], *(p["codigo"] for p in f["paquetes"])} != {nube.codigo_copia()}:
        return "está cerrada para otro código, no para el «codigo_copia» de servidores.json"
    if len({p["ct"] for p in f["paquetes"]}) != len(f["paquetes"]) or len({d for _, d in van}) != 9:
        return "no tiene los nueve puestos, cada uno una vez"
    return "" if van == son else "no es la de los puestos que tienen ahora los servidores"


def copia_buena(hay):
    for f in sorted(D.glob("copia-llaves-*.json"), reverse=True):
        try:
            if not no_cuadra(json.loads(f.read_text()), hay):
                return f
        except (ValueError, KeyError, TypeError):
            pass  # estropeada: como si no estuviera


def copia_llaves():
    c, hay = conf(), altas()
    if set(hay) != set(c["servidores"]):
        sys.exit("primero tienen que contestar todos los servidores: ensayo.py encender")
    f = copia_buena(hay)
    if not f:
        x = {"lee_esto": LEE_ESTO, "v": 1, "creada": time.strftime("%d-%m-%Y"), "codigo": nube.codigo_copia(),
             "paquetes": [json.loads(corre(sys.executable, AQUI / "nube.py", "copia", i)) for i in c["servidores"]]}
        if por := no_cuadra(x, hay):
            sys.exit(f"esa copia no vale y no la guardo: {por}")
        f = D / time.strftime("copia-llaves-%Y-%m-%d-%H%M%S.json")
        f.touch(mode=0o600)
        f.write_text(json.dumps(x, indent=1, ensure_ascii=False) + "\n")
    print(corre(RED, "silla", "copia", "ver", f))
    print("La copia está en", f, "\nDásela a la dueña: que la pruebe con sus palabras en su ordenador y la guarde en dos sitios (PASOS.md, paso 5)")


# --- El dinero y los contratos ---

def comisiones(perfil, cuentas, si):
    """Rellena la cartera de cada servidor con lo que falta para llegar al final."""
    if set(altas()) != set(conf()["servidores"]):
        sys.exit("primero tienen que contestar todos los servidores: ensayo.py encender")
    dirs = ",".join(a["publicas"]["servicio"] for a in altas().values())
    f = D / f"red-{perfil}.json"
    print(corre(RED, "repartir-comision", "--rpc", ",".join(RPC), "--cadena", "42161", "--clave-fichero", S / "desplegador", "--a", dirs,
                *(["--red", f] if f.exists() else ["--perfil", perfil]), "--cuentas", str(cuentas), *(["--si"] if si else [])))


def nombres(ip): return [ip.replace(".", "-") + x for x in (".sslip.io", ".nip.io")]


def adonde_apunta(nombre):
    try:
        return socket.gethostbyname(nombre)
    except OSError:
        return ""  # todavía no existe


def textos_sin_rellenar():
    """La página que enseñan los servidores va dentro de su programa, con los textos legales que hubiera al construirlo."""
    p = conf()["programa"]
    f = D / "rama/programa" / p["sha256"][:16]
    b = f.read_bytes() if f.exists() else bajar(p["url"], 300)
    return sorted({x for x in map(bytes.decode, re.findall(rb"\[(?:[A-Z ,-]|\xc3[\x80-\xbf])+]", b)) if any(h in x for h in HUECOS)})


def contratos(perfil, si):
    if perfil not in ("ensayo-cerrado", "ensayo-publico"):
        sys.exit("aquí solo se crean ensayos")
    hay, c = altas(), conf()
    if set(hay) != set(c["servidores"]):
        sys.exit("primero tienen que contestar todos los servidores: ensayo.py encender")
    # Antes de gastar nada, lo que haría inservible la red que se va a crear.
    if perfil == "ensayo-publico":
        if not c["responsable"].strip() or not c["contacto"].strip() or "[" in c["responsable"] + c["contacto"]:
            sys.exit("faltan «responsable» y «contacto» en servidores.json: una red pública no se abre sin decir quién responde")
        if h := textos_sin_rellenar():
            sys.exit("la página que enseñan los servidores va dentro de su programa y a sus textos legales les falta: " + ", ".join(h)
                     + ".\nRellena web/src/textos/legal.ts y publica otra candidata (paso 3 de PASOS.md)")
        sin = [i for i in c["servidores"] if leer("reiniciados.json", {}).get(i) != maquinas()[i]["id"]]
        if sin:
            sys.exit("faltan por reiniciar y mirar desde fuera: " + ", ".join(sin) + " (ensayo.py reiniciar)")
    elif not c["cuentas_admitidas"]:
        sys.exit("falta «cuentas_admitidas» en servidores.json: en la prueba cerrada solo entran nuestras carteras")
    man, camp, banco = (RAIZ / x for x in (c["manifiesto"], c["campanas"][perfil], c["bancos"][perfil]))
    for x in (man, camp, banco):
        if not x.exists():
            sys.exit(f"falta el fichero {x}: sin él los puestos no se abren")
    k = json.loads(camp.read_text())
    if (k["manifiesto"], k["banco"]) != (sha(man.read_bytes()), sha(banco.read_bytes())):
        sys.exit(f"{camp.name} no es de ese modelo o de ese banco de ejercicios: los puestos no se abrirían")
    for i, a in hay.items():
        if c["dominio"] and adonde_apunta(f"{i}.{c['dominio']}") != a["ip"]:
            sys.exit(f"{i}.{c['dominio']} todavía no apunta a {a['ip']}: cámbialo donde se compró el dominio")
    sillas = [None] * 9
    for a in hay.values():
        for n, d in a["publicas"]["puestos"].items():
            sillas[int(n)] = d
    f = D / f"contratos-{perfil}.json"
    if not f.exists():
        # Hasta el primer pago nadie puede relevar a un puesto: sin copia, perder dos servidores dejaría la red sin pagos para siempre.
        copia = copia_buena(hay)
        if not copia:
            sys.exit("no hay copia de las llaves de esos nueve puestos: ensayo.py copia-llaves, y que la dueña la pruebe antes de seguir (PASOS.md, paso 5)")
        print(corre(RED, "silla", "copia", "ver", copia))
        print(corre(RED, "desplegar", "--perfil", perfil, "--rpc", ",".join(RPC), "--clave-fichero", S / "desplegador", "--asientos", ",".join(sillas), "--copia", copia,
                    "--empresa", c["cuenta_empresa"], "--salida", f, "--si" if si else "--solo-estimar"))
    if not f.exists():
        return
    guardar("altas.json", hay)  # con los puestos que tendrá una máquina recuperada
    lista = lambda k: ",".join(i for i, s in c["servidores"].items() if s.get(k))
    corre(sys.executable, "-B", AQUI / "componer.py", "--contratos", f, "--servidores", D / "altas.json", "--manifiesto", man, "--campana", camp,
          "--empresa", c["cuenta_empresa"], "--responsable", c["responsable"], "--contacto", c["contacto"], "--contestan", lista("contesta"), "--arbitros", lista("arbitro"),
          "--dominio", c["dominio"], "--admitidas", ",".join(c["cuentas_admitidas"]) if perfil == "ensayo-cerrado" else "",
          *[x for r in RPC for x in ("--rpc", r)], "--salida", D / f"red-{perfil}.json")
    guardar("vigente.json", {"perfil": perfil})
    print("red lista:", D / f"red-{perfil}.json")


# --- Las órdenes ---

def base_orden():
    """Todo lo que lleva la orden menos su número, para quién es y las averías."""
    c, v, hay = conf(), leer("vigente.json", {}), altas()
    o = {"v": 1, "programa": c["programa"], "red": {"url": "", "sha256": ""}, "extras": {}, "args": {}}
    fich = {}
    if v:
        red = (D / f"red-{v['perfil']}.json").read_bytes()
        fich[f"red/{sha(red)[:16]}.json"] = red
        o["red"] = {"url": crudo(f"red/{sha(red)[:16]}.json"), "sha256": sha(red)}
        camp = (RAIZ / c["campanas"][v["perfil"]]).read_bytes()
        for n, b in {"manifiesto.json": (RAIZ / c["manifiesto"]).read_bytes(), "campana.json": camp, "banco.jsonl": (RAIZ / c["bancos"][v["perfil"]]).read_bytes()}.items():
            fich[f"ficheros/{sha(b)[:16]}-{n}"] = b
            o["extras"][n] = {"url": crudo(f"ficheros/{sha(b)[:16]}-{n}"), "sha256": sha(b)}
        for i, s in c["servidores"].items():
            o["args"][i] = [*(["--arbitro"] if s.get("arbitro") else []), *(["--contesta"] if s.get("contesta") else []), "--responsable", c["responsable"], "--pais", s.get("pais", ""),
                            *(["--nombres", ",".join([f"{i}.{c['dominio']}", *nombres(hay[i]["ip"])])] if c["dominio"] else [])]
    for i, a in hay.items():
        if b := recuperadas(i, a):
            n = f"{sha(b)[:16]}-llaves-{i}.json"
            fich["ficheros/" + n] = b
            o["extras"][f"llaves-{i}.json"] = {"url": crudo("ficheros/" + n), "sha256": sha(b)}
    return o, fich


def dar(o, fich, solo, simulacro, firman):
    num = leer("orden.json", {}).get("num", 0) + 1
    o = {**o, "num": num, "caduca": int(time.time()) + 90 * 86400, "solo": solo, "simulacro": simulacro}
    f = firmar(o, firman)
    publicar({**fich, "orden.json": f}, f"Orden {num}")
    print("orden", num, "publicada", "solo para " + ", ".join(solo) if solo else "para todos")
    return num


def direcciones(i):
    a, d = altas()[i], conf()["dominio"]
    return [f"https://{i}.{d}" if d else a["url"], "https://" + a["ip"]]


def ha_obedecido(i, num, plazo=900):
    """Espera a que un servidor diga que ha aplicado una orden. Devuelve el motivo si no."""
    fin, ult = time.time() + plazo, "no contesta"
    while time.time() < fin:
        try:
            e = json.loads(bajar(f"{direcciones(i)[0]}/orden.json?t={int(time.time())}", 15))
            if e.get("num", 0) >= num:
                return ""
            if e.get("mala") == num:
                return "la versión nueva no arranca ahí; el servidor ha vuelto solo a la anterior"
            ult = f"sigue en la orden {e.get('num')}"
        except (OSError, ValueError) as x:
            ult = str(x)[:120]
        time.sleep(10)
    return ult


def no_contesta(u):
    try:
        return "" if bajar(u + "/v1/salud", 15) == b"ok" else u + " contesta otra cosa"
    except OSError as e:
        return f"{u} no contesta: {str(e)[:100]}"


def fallos_fuera(i, perfil):
    """Lo que no está bien en un servidor visto desde fuera. Vacío = todo bien."""
    u = direcciones(i)[0]
    malos = [x for x in [no_contesta(u)] if x]
    if perfil and not malos:
        red = json.loads((D / f"red-{perfil}.json").read_text())
        try:
            suya = json.loads(bajar(u + "/v1/red", 15))["red"]["contratos"]["liquidador"]
        except (OSError, ValueError, KeyError) as e:
            return [f"{u} no enseña en qué red está: {str(e)[:100]}"]
        if suya.lower() != red["contratos"]["liquidador"].lower():
            malos.append(f"{i} está en otra red")
        for n in conf()["servidores"][i]["puestos"]:
            try:
                bajar(f"{u}/a{n + 1}/v1/salud", 15)
            except OSError as e:
                malos.append(f"el puesto {n + 1} no contesta: {str(e)[:100]}")
    return malos


def esperar_bien(i, num, perfil):
    por = ha_obedecido(i, num)
    if por:
        return por
    fin = time.time() + 300
    while (malos := fallos_fuera(i, perfil)) and time.time() < fin:
        time.sleep(10)
    return "; ".join(malos)


def orden(simulacros, firman, primero):
    """Primero a un solo servidor. Solo si ese contesta bien desde fuera, a los demás."""
    c, perfil = conf(), leer("vigente.json", {}).get("perfil")
    if set(altas()) != set(c["servidores"]):
        sys.exit("todavía no contestan todos los servidores: ensayo.py encender")
    averias = {}
    for x in simulacros:
        # Un servidor no hace caso a una avería mal pedida, y parecería que la ha aguantado.
        m = re.fullmatch(r"(\w+)=([a-z-]+):(\d+)", x)
        if not m or m[1] not in c["servidores"] or m[2] not in AVERIAS or not 0 < int(m[3]) <= 3600:
            sys.exit(f"no entiendo la avería «{x}»: es SERVIDOR=TIPO:SEGUNDOS, de hasta 3600 segundos. Tipos: " + ", ".join(AVERIAS))
        averias[m[1]] = (m[2], int(m[3]))
    # Se empieza por uno que no conteste a personas: si algo va mal, nadie se queda a medias.
    primero = primero or next((i for i, s in c["servidores"].items() if not s.get("contesta")), next(iter(c["servidores"])))
    o, fich = base_orden()
    num = dar(o, fich, [primero], {}, firman)
    if por := esperar_bien(primero, num, perfil):
        sys.exit(f"la orden {num} no ha ido bien en {primero}: {por}.\nNo se ha dado a los demás, que siguen como estaban.")
    print(primero, "va bien con la orden", num)
    num = dar(o, fich, [], {i: {"tipo": t, "desde": int(time.time()) + 180, "segundos": seg} for i, (t, seg) in averias.items()}, firman)
    mal = {i: por for i in c["servidores"] if (por := esperar_bien(i, num, perfil))}
    if mal:
        sys.exit("\n".join(f"{i}: {x}" for i, x in mal.items()))
    print("todos van bien con la orden", num)
    print("Falta mirar el conjunto: ensayo.py mirar")


def mirar():
    avisos, perfil = [], leer("vigente.json", {}).get("perfil")
    hay, o = altas(), leer("orden.json", {})
    avisos += [f"{i}: la máquina se ha hecho de nuevo o no existe: ensayo.py encender" for i in conf()["servidores"] if i not in hay]
    for i in hay:
        u = direcciones(i)[0]
        avisos += [f"{i}: {x}" for x in fallos_fuera(i, perfil)]
        # La dirección numérica es la de repuesto si falla el servicio de nombres. Su certificado se pide al entrar en una red.
        if perfil and (x := no_contesta(direcciones(i)[1])):
            avisos.append(f"{i}: sin repuesto si fallan los nombres: {x}")
        try:
            q, e = json.loads(bajar(u + "/orden.json", 15)), json.loads(bajar(u + "/v1/estado", 15))
        except (OSError, ValueError) as x:
            print(i, u, "no enseña su estado:", str(x)[:120])
            continue
        print(i, u, "orden", q.get("num"), "versión", e.get("version"), "turno", e.get("turno"), "ordenadores", e.get("ordenadores"),
              "épocas", [(x["epoca"], x["estado"]) for x in (e.get("epocas") or [])[:4]])
        if q.get("num", 0) < o.get("num", 0):
            avisos.append(f"{i}: va por la orden {q.get('num')} y la última es la {o['num']}" + (", que ahí no arranca" if q.get("mala") == o["num"] else ""))
        for n in conf()["servidores"][i]["puestos"]:
            try:
                avisos += [f"puesto {n + 1}: {p['texto']}" for p in json.loads(bajar(f"{u}/a{n + 1}/v1/estado", 15)).get("problemas", [])]
            except (OSError, ValueError):
                pass  # ya está dicho arriba que no contesta
    if perfil and hay:
        # Lo mismo que calculan los puestos, para cada cartera y hasta el final del ensayo. En la prueba cerrada solo cobramos nosotros.
        r = subprocess.run([RED, "repartir-comision", "--mirar", "--rpc", ",".join(RPC), "--red", str(D / f"red-{perfil}.json"),
                            "--cuentas", "2" if perfil == "ensayo-cerrado" else "10",
                            "--a", ",".join(a["publicas"]["servicio"] for a in hay.values())], capture_output=True, text=True)
        print("comisiones,", r.stdout.strip())
        if r.returncode:
            avisos.append(r.stderr.strip() + (". Para rellenarlas: ensayo.py comisiones " + perfil if "no les llega" in r.stderr else ""))
    if o and o["caduca"] - time.time() < 20 * 86400:
        avisos.append("la orden vigente caduca pronto y un servidor nuevo no la obedecería: da otra con ensayo.py orden")
    if avisos:
        sys.exit("AVISOS:\n  " + "\n  ".join(dict.fromkeys(avisos)))
    print("todo bien")


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("paso", choices=["claves", "version", "encender", "reiniciar", "copia-llaves", "comisiones", "contratos", "orden", "mirar"])
    p.add_argument("que", nargs="?")
    p.add_argument("--si", action="store_true")
    p.add_argument("--recuperar", action="store_true", help="con encender: las máquinas nuevas nacen sin las llaves de sus puestos")
    p.add_argument("--cuentas", type=int, default=10, help="personas a las que se cuenta con entregar sus pagos en cada época")
    p.add_argument("--simulacro", action="append", default=[])
    p.add_argument("--firman", default="", help="claves que firman, separadas por comas; sin esto, todas las que haya aquí")
    p.add_argument("--primero", default="", help="servidor que recibe la orden antes que los demás")
    a = p.parse_args()
    if a.paso in ("version", "comisiones", "contratos") and not a.que:
        p.error(f"{a.paso}: falta decir cuál")
    {"claves": claves, "version": lambda: version(a.que), "encender": lambda: encender(a.recuperar), "reiniciar": reiniciar, "copia-llaves": copia_llaves,
     "comisiones": lambda: comisiones(a.que, a.cuentas, a.si), "contratos": lambda: contratos(a.que, a.si),
     "orden": lambda: orden(a.simulacro, [x for x in a.firman.split(",") if x], a.primero), "mirar": mirar}[a.paso]()


if __name__ == "__main__":
    main()
