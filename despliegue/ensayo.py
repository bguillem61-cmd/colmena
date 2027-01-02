#!/usr/bin/env python3
"""Pone en marcha una red de verdad, paso a paso. Cada paso se puede repetir sin daño y dice qué ha hecho.
El orden y cómo saber que cada uno ha salido bien están en REDES-DE-PRUEBA.md.

  ensayo.py claves                      crea las tres claves con las que se dan órdenes a los servidores
  ensayo.py version ETIQUETA            apunta la versión publicada y su resumen
  ensayo.py encender [--recuperar]      crea los servidores que falten y espera a que contesten. Con --recuperar nacen sin las
                                        llaves de sus puestos, para mandarles las de uno perdido
  ensayo.py reiniciar                   apaga y enciende cada servidor y mira desde fuera que vuelve a contestar
  ensayo.py copia-llaves                junta en un fichero la copia cerrada de las llaves de los nueve puestos
  ensayo.py comisiones PERFIL [--cuentas N] [--si]    reparte el dinero de las comisiones: para todo el ensayo, o para un año
  ensayo.py contratos PERFIL [--si]     crea los contratos y junta la red
  ensayo.py contratos definitivo [--huella H --frase "…" --si]    la moneda de verdad: sin --si dice lo que falta y lo que costaría
  ensayo.py orden [--simulacro S=TIPO:SEGUNDOS] [--firman K2,K3] [--primero S] [--permitir ACCION.json [--aunque-no-cumpla]] [--vetar 0x…]
                                        firma la orden y la da de uno en uno: al siguiente, si el anterior contesta bien. Con --permitir sus puestos
                                        pueden firmar esa decisión, y con --vetar la paran (red silla accion)
  ensayo.py reglas [--dias 14] [--semanas 7] [--lista https://…]    escribe regla.json: con ella salen del ensayo público los nueve puestos de la red de verdad (ENSAYO-PUBLICO.md)
  ensayo.py ceder N 0x…                 el puesto N, de 1 a 9, pasa a una persona de fuera que ya lo ha aceptado (red silla aceptar). La red deja uno cada siete días suyos: en el ensayo público, uno al día, y ninguno antes de cerrar la lista del sorteo
  ensayo.py mirar                       salud, orden, puestos, pagos y si llega el dinero de las comisiones

Lo privado (claves de las órdenes, cartera que paga, códigos) vive fuera del repositorio, en RED_SECRETOS.
El perfil «definitivo» solo se crea con el permiso expreso de quien lanza la red: nadie podrá cambiarlo después.
"""
import argparse, base64, datetime, hashlib, json, os, pathlib, re, socket, subprocess, sys, time, urllib.request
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
    aqui, fuera = sin_privada()
    if aqui:
        print("aquí están las privadas de", ", ".join(aqui), "en", S, "- antes de tres días, guarda K2 y K3 en dos sitios distintos (REDES-DE-PRUEBA.md)")
    if fuera:
        print("AVISO: aquí NO está la parte privada de", ", ".join(fuera) + ". Si no la tiene nadie, ningún servidor nuevo podrá recibir órdenes: hay que apartar esas claves de servidores.json y hacer otras")


def sin_privada():
    """Qué claves de las órdenes tienen aquí su parte privada, y cuáles no."""
    l = list(conf()["llaves"]["publicas"])
    return [n for n in l if fichero_clave(n).exists()], [n for n in l if not fichero_clave(n).exists()]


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
    """Las llaves recuperadas de la copia para una máquina. Se publican, y lo publicado lo lee cualquiera: solo valen cerradas para ella."""
    f = D / f"llaves-{i}.json"
    if not f.exists():
        return b""
    b = f.read_bytes()
    try:
        p = json.loads(b)
    except ValueError:
        p = {}
    if set(p) != {"v", "servidor", "codigo", "puestos", "enc", "ct"} or p["codigo"] != codigo_maquina(a):
        sys.exit(f"{f} no son llaves cerradas para la máquina {i} de ahora: quítalo de ahí o que se recuperen otra vez para {codigo_maquina(a)}")
    if any(a["publicas"]["puestos"].get(n, d) != d for n, d in p["puestos"].items()):
        sys.exit(f"{i} nació con otras llaves y no las cambiará: nube.py borrar {i} y después ensayo.py encender --recuperar")
    return b


def encender(recuperar=False):
    faltan = sin_privada()[1]
    if faltan and not recuperar and set(conf()["servidores"]) - set(maquinas()):
        sys.exit(f"no enciendo nada: aquí ({S}) no está la parte privada de {', '.join(faltan)}. Un servidor nace obedeciendo a esas tres claves y ya no se le pueden cambiar. Tráelas, o haz otras con «ensayo.py claves»")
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
        # Lo que diga se tiene que ver mientras espera: con OVH pide que alguien pulse «Reiniciar» en su página.
        if subprocess.run([sys.executable, str(AQUI / "nube.py"), "reiniciar", i]).returncode:
            sys.exit(f"{i} no ha vuelto bien. Se puede repetir: sigue por donde iba")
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
    "Si se pierde un servidor, los pasos están en despliegue/REDES-DE-PRUEBA.md, en «Si se pierde un servidor».",
    "Las palabras se escriben solo en tu ordenador y solo cuando las pide el programa. Nadie del proyecto te las pedirá nunca, tampoco para recuperar un servidor.",
]


def previstos(hay):
    """La llave de cada puesto según el reparto de servidores.json. Un servidor puede tener alguna más: la de un puesto que ha pasado a otro."""
    return {(n, hay[i]["publicas"]["puestos"].get(str(n))) for i, s in conf()["servidores"].items() if i in hay for n in s["puestos"]}


def no_cuadra(f, hay):
    """Por qué una copia no sirve para las llaves que tienen ahora los servidores. Vacío = sirve."""
    van = [(int(n), d) for p in f["paquetes"] for n, d in p["puestos"].items()]
    if {f["codigo"], *(p["codigo"] for p in f["paquetes"])} != {nube.codigo_copia()}:
        return "está cerrada para otro código, no para el «codigo_copia» de servidores.json"
    if len({p["ct"] for p in f["paquetes"]}) != len(f["paquetes"]) or len({d for _, d in van}) != len(van) or len({n for n, _ in van}) != 9:
        return "no tiene los nueve puestos, cada llave una vez"
    return "" if previstos(hay) <= set(van) else "no es la de los puestos que tienen ahora los servidores"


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
    print("La copia está en", f, "\nFalta probarla con las 12 palabras (REDES-DE-PRUEBA.md, paso 5)")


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


def huella(copia): return re.search(r"Huella: ([0-9a-f]{16})", corre(RED, "silla", "copia", "ver", copia))[1]


def falta_para_la_definitiva(c, hay, suya):
    """Lo que tiene que estar antes de crear una moneda que nadie podrá corregir. Que la cuenta de la empresa sea una cartera de
    varias firmas lo mira en la cadena «red desplegar»."""
    f, copia = [], copia_buena(hay)
    if not all(c["moneda"][x].strip() for x in ("nombre", "simbolo")):
        f.append("el nombre y el símbolo, en «moneda» de servidores.json")
    if copia and suya != huella(copia):
        f.append("que se haya probado la copia de las llaves con sus 12 palabras: --huella, con las dieciséis letras y números que salen al probarla")
    # La prueba cerrada tiene que haberse hecho en la cadena de verdad y con estos mismos contratos.
    p = RAIZ / "pruebas/resultados/ensayo-real.json"
    r = json.loads(p.read_text()) if p.exists() else {}
    if r.get("simulacion") is not False or r.get("bien") is not True:
        f.append(f"la prueba cerrada en la cadena de verdad, entera y bien ({p.relative_to(RAIZ)})")
    elif r.get("contratos") != {x.stem: sha(x.read_bytes()) for x in sorted((RAIZ / "contratos/abi").glob("*.bin"))}:
        f.append("repetir la prueba cerrada: se hizo con otros contratos")
    if not (RAIZ / "contratos/node_modules/@openzeppelin").is_dir():
        f.append("las piezas con las que se publica el código de los contratos: (cd contratos && npm ci)")
    return f


def contratos(perfil, si, suya="", frase=""):
    if perfil not in ("ensayo-cerrado", "ensayo-publico", "definitivo"):
        sys.exit(f"no conozco el perfil «{perfil}»: ensayo-cerrado, ensayo-publico o definitivo")
    hay, c = altas(), conf()
    if set(hay) != set(c["servidores"]):
        sys.exit("primero tienen que contestar todos los servidores: ensayo.py encender")
    if sorted(n for s in c["servidores"].values() for n in s["puestos"]) != list(range(9)):
        sys.exit("en servidores.json cada uno de los nueve puestos, del 0 al 8, tiene que estar en un solo servidor")
    # Antes de gastar nada, lo que haría inservible la red que se va a crear.
    if perfil != "ensayo-cerrado":
        if not c["responsable"].strip() or not c["contacto"].strip() or "[" in c["responsable"] + c["contacto"]:
            sys.exit("faltan «responsable» y «contacto» en servidores.json: una red pública no se abre sin decir quién responde")
        if h := textos_sin_rellenar():
            sys.exit("la página que enseñan los servidores va dentro de su programa y a sus textos legales les falta: " + ", ".join(h)
                     + ".\nRellena web/src/textos/legal.ts y publica otra candidata (paso 3 de REDES-DE-PRUEBA.md)")
        sin = [i for i in c["servidores"] if leer("reiniciados.json", {}).get(i) != maquinas()[i]["id"]]
        if sin:
            sys.exit("faltan por reiniciar y mirar desde fuera: " + ", ".join(sin) + " (ensayo.py reiniciar)")
        if perfil == "definitivo" and (f := falta_para_la_definitiva(c, hay, suya)):
            print("Antes de crear la moneda definitiva falta:\n  - " + "\n  - ".join(f))
            if si:
                sys.exit("no se ha creado nada")
    elif not c["cuentas_admitidas"]:
        sys.exit("falta «cuentas_admitidas» en servidores.json: en la prueba cerrada solo entran nuestras carteras")
    if perfil not in c["campanas"]:
        sys.exit(f"{CONF.name} no es la configuración de «{perfil}»: " + ("RED_CONF=despliegue/servidor-ensayo.json" if perfil == "ensayo-publico" else "RED_CONF=despliegue/servidores.json, o sin RED_CONF"))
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
    for i, a in hay.items():
        for n in c["servidores"][i]["puestos"]:
            sillas[n] = a["publicas"]["puestos"].get(str(n))
    f = D / f"contratos-{perfil}.json"
    if not f.exists():
        # Hasta el primer pago nadie puede relevar a un puesto: sin copia, perder dos servidores dejaría la red sin pagos para siempre.
        copia = copia_buena(hay)
        if not copia:
            sys.exit("no hay copia de las llaves de esos nueve puestos: ensayo.py copia-llaves, y probarla antes de seguir (REDES-DE-PRUEBA.md, paso 5)")
        print(corre(RED, "silla", "copia", "ver", copia))
        if perfil == "definitivo":
            de_verdad = ["--nombre", c["moneda"]["nombre"], "--simbolo", c["moneda"]["simbolo"], "--confirmo-definitivo", frase]
        print(corre(RED, "desplegar", "--perfil", perfil, "--rpc", ",".join(RPC), "--clave-fichero", S / "desplegador", "--asientos", ",".join(sillas), "--copia", copia, *(["--ia", c["ia"], "--trabajo", f"{camp},{banco}"] if c.get("ia") else ["--trabajo", f"{man},{camp},{banco}"]),
                    *(["--empieza-en", c["empieza_en"]] if c.get("empieza_en") else []),
                    "--empresa", c["cuenta_empresa"], *(de_verdad if perfil == "definitivo" else ["--dia", str(c["dia_prueba_cerrada"])] if perfil == "ensayo-cerrado" else []), "--salida", f, "--si" if si else "--solo-estimar"))
    if not f.exists():
        return
    guardar("altas.json", hay)  # con los puestos que tendrá una máquina recuperada
    lista = lambda k: ",".join(i for i, s in c["servidores"].items() if s.get(k))
    corre(sys.executable, "-B", AQUI / "componer.py", "--contratos", f, "--servidores", D / "altas.json", "--manifiesto", man, "--campana", camp,
          "--empresa", c["cuenta_empresa"], "--responsable", c["responsable"], "--contacto", c["contacto"], "--contestan", lista("contesta"), "--reserva-contestan", json.dumps(c.get("contestadores_de_reserva", [])), "--arbitros", ",".join(filter(None, [lista("arbitro"), *c.get("arbitros_de_fuera", [])])),
          "--dominio", c["dominio"], *(["--admitidas", ",".join(c["cuentas_admitidas"]), "--meta-ensenar", c.get("meta_ensenar_prueba_cerrada", 0)] if perfil == "ensayo-cerrado" else []),
          *[x for r in RPC for x in ("--rpc", r)], "--salida", D / f"red-{perfil}.json")
    if not any(suyos(i, perfil) for i in hay):
        sys.exit("ninguno de los nueve puestos de esa red lo ocupa una llave de estos servidores: o son los de otra red, o se han hecho de nuevo y les faltan las suyas")
    guardar("vigente.json", {"perfil": perfil})
    print("red lista:", D / f"red-{perfil}.json")
    if perfil == "definitivo":
        print(corre(RED, "desplegar", "--publicar-fuente", RAIZ / "contratos", "--contratos", f))


ESPERA = 6 * 86400  # del cierre al azar: la última semana tarda 34 «días» de la red en pagarse, casi cinco de verdad, y la lista tiene que estar a la vista uno


def fecha(t): return time.strftime("%d-%m-%Y %H:%M", time.gmtime(t)) + " UTC"


def reglas(dias, semanas, lista):
    """Las reglas del sorteo, sacadas de la red que ya se ha creado: así no se escribe a mano ningún número. Se publican antes de que empiece, y después ya no se tocan."""
    f, sale = D / "red-ensayo-publico.json", D / "regla.json"
    if not f.exists():
        sys.exit("primero hay que crear la red: ensayo.py contratos ensayo-publico --si")
    red = json.loads(f.read_text())
    desde, semana = red["contratos"]["genesis"], 7 * red["perfil"]["dia"]
    if not semanas <= dias or not 3 <= semanas:
        sys.exit("de los días que dura, hay que enseñar en tres o más, y no en más de los que hay")
    if not lista.startswith("https://"):
        sys.exit("falta --lista: la página pública donde se apunta cada uno con la dirección de su servidor. Como la ve cualquiera, no se puede dejar a nadie fuera sin que se note")
    if sale.exists() and time.time() > desde:
        sys.exit(f"la red ya ha empezado y sus reglas están en {sale}: cambiarlas ahora sería hacer trampa")
    r = {"v": 1, "perfil": "definitivo", "desde": desde, "corte": desde + dias * semana, "dia": red["perfil"]["dia"], "semanas": semanas, "abren": [], "excluidas": sorted(red["cuentas_empresa"]), "azar": "drand",
         "lista": lista, "ensayo": red["contratos"]["liquidador"].lower(), "espera": ESPERA}
    guardar("regla.json", r)
    # Que las entienda el programa que va a usar la gente: antes del cierre tiene que decir que todavía no, y nada más.
    x = subprocess.run([RED, "silla", "sorteo", "--regla", str(sale), "--ensayo", str(f), "--candidaturas", str(sale), "--salida", str(D / "nada")], capture_output=True, text=True)
    if "todavía no: la lista se cierra" not in x.stderr:
        sale.unlink()
        sys.exit("el programa no admite esas reglas: " + x.stderr.strip())
    print(f"""reglas escritas en {sale}
  se puede enseñar desde el {fecha(desde)}; cada día empieza una semana de la red
  para entrar: enseñar en {semanas} días distintos de los {dias}, un servidor encendido y un ordenador voluntario que repase bien algún trabajo
  para que repase, tiene que llevar una semana encendido: el último día para encenderlo es el {fecha(desde + (dias - 8) * semana)[:10]}
  se cierra el {fecha(r['corte'])}
  la última semana se paga, y se puede fijar la lista, el {fecha(r['corte'] + 34 * r['dia'])}
  el azar sale el {fecha(r['corte'] + ESPERA)}
  hasta que se cierra, los nueve puestos son de quien lanza la red. Después pasan dos a gente de fuera, y cuando se paga la última semana, otro cada día""")


# --- Las órdenes ---

def decidir(permitir, vetar, sin_cumplir=False):
    """Apunta lo que se permite firmar, o manda parar, a los puestos de sus servidores. Va en todas las órdenes desde entonces, hasta
    que ya no puede quedar nada por hacer. Devuelve los ficheros que hay que publicar con la orden."""
    d, fich = leer("decisiones.json", {"permitidas": [], "vetar": []}), {}
    red = D / f"red-{leer('vigente.json', {}).get('perfil')}.json"
    if (permitir or vetar) and not red.exists():
        sys.exit("todavía no hay red: sus puestos no pueden decidir nada")
    for f in map(pathlib.Path, permitir):
        print(corre(RED, "silla", "accion", "ver", f, "--red", red, "--datos", D))  # quien da la orden ve lo que permite
        a = json.loads(f.read_text())
        if a not in d["permitidas"]:
            d["permitidas"].append(a)
        if sin_cumplir and a.get("vigencia"):  # una mejora del modelo sin nota, o que no es lo que aprendió una carrera: se sabe y se quiere igual
            d["aunque_no_cumpla"] = sorted({*d.get("aunque_no_cumpla", []), a["vigencia"]["sha256"]})
        donde = a.get("vigencia", {}).get("direccion", "")
        if donde.startswith(crudo("vigencias/")):  # se publica aquí mismo, al lado de las órdenes
            carpeta = donde.removeprefix(crudo("")).rsplit("/", 1)[0]
            if not re.fullmatch(r"vigencias/[0-9]+", carpeta):  # de ahí sale el nombre con el que se escribe en este ordenador y en la rama
                sys.exit(f"esa vigencia no se publica en una carpeta «vigencias/NÚMERO», sino en «{carpeta}»: no la permito")
            fich |= {f"{carpeta}/{x.name}": x.read_bytes() for x in (f.parent / "publicar").iterdir()}
    d["vetar"] += [x for x in vetar if x not in d["vetar"]]
    if d["permitidas"]:  # como mucho, 14 días para firmarla, 7 de aviso y 28 para hacerla; esto cuenta desde que caducan las firmas
        r = json.loads(red.read_text())  # lo de una red anterior no cuenta en esta
        dia, liq = r["perfil"]["dia"], r["contratos"]["liquidador"].lower()
        d["permitidas"] = [a for a in d["permitidas"] if a["red"] == liq and datetime.datetime.fromisoformat(a["caduca"]).timestamp() + 40 * dia > time.time()]
    if quedan := sorted({*d.pop("aunque_no_cumpla", [])} & {a["vigencia"]["sha256"] for a in d["permitidas"] if a.get("vigencia")}):
        d["aunque_no_cumpla"] = quedan
    guardar("decisiones.json", d)
    return fich


def clave_de_mirar():
    """Con ella se pide a cada servidor cuánto disco y memoria le quedan y su registro («red diagnostico»). No deja entrar en él ni cambiar nada. Nace aquí la primera vez."""
    d, f = S / "mirar", S / "mirar.hex"
    cuenta = json.loads(corre(RED, "claves", "--id", "mirar", "--datos", d))["servicio"]
    if not f.exists():
        f.touch(mode=0o600)
        f.write_text(json.loads((d / "claves.json").read_text())["servicio"])
    return cuenta, f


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
            o["args"][i] = [*(["--arbitro"] if s.get("arbitro") else []), *(["--contesta"] if s.get("contesta") else []), "--vetar-lo-que-no-conozca", "--responsable", c["responsable"], "--pais", s.get("pais", ""),
                            *(["--nombres", ",".join([f"{i}.{c['dominio']}", *nombres(hay[i]["ip"])])] if c["dominio"] else [])]
            # Cada servidor pide solo los puestos que queden libres, con las carteras que haya en la carpeta «carteras» de sus datos.
            o["args"][i] += ["--pedir-sillas", *(["--cerrar-vacias"] if c.get("cerrar_vacias") else [])]  # lo segundo, solo si mirar avisa de un atasco y se decide
            o["args"][i] += ["--administradores", clave_de_mirar()[0]]
    for i, a in hay.items():
        if b := recuperadas(i, a):
            n = f"{sha(b)[:16]}-llaves-{i}.json"
            fich["ficheros/" + n] = b
            o["extras"][f"llaves-{i}.json"] = {"url": crudo("ficheros/" + n), "sha256": sha(b)}
    if any((d := leer("decisiones.json", {})).values()):
        o["decisiones"] = d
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


def suyos(i, perfil):
    """Los puestos que ocupa ahora un servidor. Lo dice la cadena: uno nuevo tiene ya sus llaves, y sus puestos no son suyos hasta que se
    aprueba el relevo. Si no se puede leer, los de servidores.json."""
    llaves = altas()[i]["publicas"]["puestos"]
    r = subprocess.run([RED, "silla", "ver", "--json", "--red", str(D / f"red-{perfil}.json"), "--datos", str(D)], capture_output=True, text=True)
    if r.returncode:
        return conf()["servidores"][i]["puestos"]
    return [n for n, x in enumerate(json.loads(r.stdout)["sillas"]) if llaves.get(str(n)) == x["titular"]]


def tiene(u, s):
    """Si esa puerta da ese fichero, sin bajarlo."""
    try:
        with urllib.request.urlopen(urllib.request.Request(f"{u}/v1/ficheros/{s}", method="HEAD", headers={"User-Agent": "despliegue/1"}), timeout=15):
            return True
    except OSError:
        return False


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
        # Sin el último nadie puede comprobar lo que se enseña, y no se cobra: no se notaría hasta el primer pago.
        malos += [f"{i} no tiene {que}" for que, s in (("la ficha del modelo", red.get("manifiesto")), ("la campaña", red.get("campana")), ("el vocabulario del modelo", red.get("perfil", {}).get("ensenar", {}).get("vocabulario")))
                  if s and not tiene(u, s)]
        for n in suyos(i, perfil):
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


def orden(simulacros, firman, primero, permitir=(), vetar=(), sin_cumplir=False):
    """De uno en uno: al siguiente solo cuando el anterior la ha aplicado y contesta bien desde fuera. Con dos parados a la vez no quedarían los seis puestos que hacen falta para firmar."""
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
    if primero and primero not in c["servidores"]:
        sys.exit(f"no hay ningún servidor «{primero}»")
    # El que contesta a personas, el último: si algo va mal, nadie se queda a medias.
    cola = sorted(c["servidores"], key=lambda i: (i != primero, bool(c["servidores"][i].get("contesta"))))
    mas = decidir(permitir, vetar, sin_cumplir)
    o, fich = base_orden()
    for n, i in enumerate(cola, 1):
        t, todos = time.time(), n == len(cola)
        num = dar(o, fich | mas, [] if todos else cola[:n], {x: {"tipo": q, "desde": int(t) + 180, "segundos": seg} for x, (q, seg) in averias.items()} if todos else {}, firman)
        if por := esperar_bien(i, num, perfil):
            sys.exit(f"la orden {num} no ha ido bien en {i}: {por}." + (f"\nYa la llevan bien: {', '.join(cola[:n - 1])}." if n > 1 else "") + ("" if todos else "\nNo se ha dado a los demás, que siguen como estaban."))
        print(f"{i} va bien con la orden {num}: {time.time() - t:.0f} s", flush=True)
    mal = {i: por for i in cola[:-1] if (por := esperar_bien(i, num, perfil))}  # que todos sepan ya cuál es la última
    if mal:
        sys.exit("\n".join(f"{i}: {x}" for i, x in mal.items()))
    print("todos van bien con la orden", num)
    print("Falta mirar el conjunto: ensayo.py mirar")


def ceder(numero, cuenta, firman, primero):
    """Pasa uno de los nueve puestos a una persona de fuera: escribe la decisión, la permiten nuestros puestos con una orden, y se anuncia. Al acabar el aviso, el cambio lo hacen ellos solos.
    Firman seis: cuando ya no quedan seis nuestros, hacen falta también personas que ya tengan puesto, y entonces se repite esta misma orden después de que firmen."""
    perfil, c = leer("vigente.json", {}).get("perfil"), conf()
    if not perfil:
        sys.exit("todavía no hay red: no hay ningún puesto que dar")
    if not re.fullmatch("[1-9]", numero) or not re.fullmatch("0x[0-9a-fA-F]{40}", cuenta or ""):
        sys.exit("di qué puesto, de 1 a 9, y a qué cuenta: ensayo.py ceder 9 0x…")
    e = json.loads(bajar(direcciones(next(iter(altas())))[0] + "/v1/estado", 15))
    if perfil == "ensayo-publico" and (x := antes_de_tiempo(int(numero) - 1, e, c)):
        sys.exit(x)
    # Con cuatro callados no se paga. Uno que no contesta se le da a otra persona antes de dar el siguiente.
    if mudos := [str(x["silla"] + 1) for x in e["puestos"] if not x["en_linea"] and x["silla"] + 1 != int(numero)]:
        sys.exit(f"no contestan los puestos {', '.join(mudos)}. Primero hay que arreglarlos, o dárselos a otra persona: ensayo.py ceder {mudos[0]} 0x…")
    yo, f = ["--red", D / f"red-{perfil}.json", "--datos", D], D / f"puesto-{numero}.json"
    a = json.loads(f.read_text()) if f.exists() else {}
    repetida = a.get("puesto", {}).get("entra", "").lower() == cuenta.lower() and datetime.datetime.fromisoformat(a["caduca"]).timestamp() > time.time()
    if not repetida:  # si lo es, esperaba firmas: otra nueva no valdría con las que ya tiene
        escribir_cesion(f, yo, numero, cuenta, firman, primero)
    ahora, nuestros = time.time(), sum(len(suyos(i, perfil)) for i in c["servidores"])
    fin, de_fuera = ahora + 300, ahora + (90 if repetida else 0)  # el servidor de una persona tarda hasta un minuto en enseñar lo que ella acaba de firmar
    while (r := subprocess.run([str(x) for x in (RED, "silla", "accion", "enviar", f, *yo, "--paga", S / "desplegador", "--si")], text=True, capture_output=True)).returncode and time.time() < fin:
        if (m := re.search(r"firman (\d+) puestos", r.stderr)) and int(m[1]) >= nuestros and time.time() > de_fuera:
            break  # los nuestros ya han firmado: los demás no lo harán solos
        time.sleep(10)  # los puestos firman en la vuelta siguiente a recibir la orden
    if r.returncode:
        sys.exit(f"todavía no se puede anunciar: {r.stderr.strip()}" + (f"""
Solo quedan {nuestros} puestos nuestros: tienen que firmar también {6 - nuestros} o más de las personas que ya tienen uno. Mándales {f}
Cada una, en su servidor: sudo ./red silla accion firmar {f.name} --datos /var/lib/red
Cuando lo hayan hecho, repite esta misma orden. Hay hasta el {json.loads(f.read_text())['caduca'][:16].replace('T', ' ')} UTC""" if nuestros < 6 else "\nSe puede repetir esta misma orden"))
    print(r.stdout.strip())
    # Repetir la orden cuenta cómo va la que ya estaba anunciada: puede que la hayan vetado, o que nadie la hiciera a tiempo.
    n, hecha, vale = int(numero) - 1, "Ya está hecha" in r.stdout, re.search("Anunciada|Ya la puede hacer|Ya está hecha", r.stdout)
    for i, s in c["servidores"].items():  # lo que deja de ser nuestro, mirar no lo busca aquí, y la copia de las llaves no lo necesita
        s["puestos"] = sorted(set(s["puestos"]) - {n} | ({n} & set(suyos(i, perfil)) if not vale else set()))
    guardar_conf(c)
    if not vale:
        f.unlink()
        sys.exit(f"El puesto {numero} no cambia de manos. Para volver a intentarlo, repite la orden: escribe otra decisión")
    print(f"El puesto {numero} ya es de {cuenta}" if hecha else f"El puesto {numero} será de {cuenta} cuando acabe ese aviso. Hasta que conteste allí, no se cede otro")


def antes_de_tiempo(n, e, c):
    """Por qué no se puede dar todavía ese puesto, o nada. Del ensayo público sale quién aprobará los pagos de la red de verdad, y con un puesto se puede torcer esa lista."""
    r = leer("regla.json", {})
    if not r:
        return "primero hay que escribir las reglas del sorteo, que dicen cuándo se cierra la lista: ensayo.py reglas"
    if time.time() < r["corte"]:
        return f"""todavía no: la lista de quién ha trabajado se cierra el {fecha(r['corte'])}, y hasta entonces los nueve puestos son nuestros.
A quien tiene uno le toca algún día abrir la carrera. Ese día puede llenarla de cuentas suyas, ponerse él la nota y acabar con varios puestos de la red de verdad"""
    ultima, l = (r["corte"] - r["desde"]) // (7 * r["dia"]) - 1, e.get("epocas") or []
    falta = not any(x["epoca"] > ultima for x in l) or any(x["epoca"] <= ultima and x["estado"] in ("abierta", "espera", "ventana") for x in l)
    dados = {x["silla"] for x in e["puestos"] if not x["empresa"]} | set(range(9)) - {x for s in c["servidores"].values() for x in s["puestos"]}  # también los anunciados, que cambian mañana
    if n not in dados and len(dados) >= 2 and falta:
        return f"""todavía no: ya se han dado dos puestos, y falta por pagar el último día que cuenta para el sorteo (hacia el {fecha(r['corte'] + 34 * r['dia'])}).
Con tres puestos se puede parar un pago, y sin ese no se puede fijar la lista"""
    return ""


def escribir_cesion(f, yo, numero, cuenta, firman, primero):
    """Solo queda escrita con su nombre cuando los puestos ya tienen la orden de firmarla: así, repetir «ceder» no da por hecho lo que se quedó a medias."""
    nueva = D / f"nueva-{f.name}"
    nueva.unlink(missing_ok=True)
    dice = corre(RED, "silla", "accion", "redactar", "puesto", *yo, "--numero", numero, "--entra", cuenta, "--motivo", "Un puesto de quien abrió la red pasa a una persona de fuera", "--dias", 14, "--salida", nueva)
    if "todavía no lo ha aceptado" in dice:
        sys.exit(f"{cuenta} todavía no lo ha aceptado. En su servidor, con 0,001 ETH de Arbitrum en esa cuenta: sudo ./red silla aceptar --datos /var/lib/red")
    orden([], firman, primero, [nueva])
    nueva.replace(f)


LLENO = 70  # por ciento. Con menos de 4 GB libres un puesto ya no admite a gente nueva, y con menos de 1, a nadie


def lo_que_queda(i, perfil):
    """Avisa de que a un servidor se le acaba el disco o la memoria, y de qué orden lo arregla, mientras todavía funciona. Si ya no contesta, dice qué hacer por lo último que contó."""
    plan = nube.siguiente(i) if i in conf()["servidores"] else ""
    agranda = f"tarda un minuto y no se pierde nada: python3 despliegue/nube.py agrandar {i} {plan}" if plan else \
        "en su empresa no se agranda con una orden: hay que pasar sus puestos a un servidor mayor (REDES-DE-PRUEBA.md, «De tres servidores a cinco»)"
    r = subprocess.run([RED, "diagnostico", "--red", str(D / f"red-{perfil}.json"), "--puerta", direcciones(i)[0], "--clave-fichero", str(clave_de_mirar()[1])], capture_output=True, text=True)
    try:
        m = json.JSONDecoder().raw_decode(r.stdout)[0]["maquina"]
        usa = {q: round(100 - 100 * m[q + "_libre"] / m[q]) for q in ("disco", "memoria")}
    except (ValueError, KeyError, TypeError, ZeroDivisionError):
        if no_contesta(direcciones(i)[0]):
            v = leer("mirado.json", {}).get(i)
            antes = f"La última vez que contestó, el {time.strftime('%d-%m a las %H:%M', time.localtime(v['s']))}, usaba el {v['disco']} % de su disco y el {v['memoria']} % de su memoria" if v else "No se sabe cuánto disco y memoria le quedaban"
            if v and max(v["disco"], v["memoria"]) >= LLENO:
                return [f"{i}: NO CONTESTA. {antes}: se habrá quedado sin sitio. Agrándalo ya, {agranda}"]
            return [f"{i}: NO CONTESTA. {antes}. Prueba a reiniciarlo: python3 despliegue/nube.py reiniciar {i}. Si no vuelve, " + (f"agrándalo, por si se ha llenado; {agranda}. Y si tampoco, " if plan else "") + "recupéralo (REDES-DE-PRUEBA.md, «Si se pierde un servidor»)"]
        return [f"{i}: no dice cuánto disco y memoria le quedan. Si contesta, le falta la clave con la que se le pregunta, o lleva un programa anterior al 31-12-2026: da otra orden, ensayo.py orden"]
    guardar("mirado.json", leer("mirado.json", {}) | {i: usa | {"s": int(time.time())}})
    print(f"{i} usa el {usa['disco']} % de su disco ({m['disco'] / 1024:.0f} GB) y el {usa['memoria']} % de su memoria ({m['memoria'] / 1024:.1f} GB)")
    if not (mal := [q for q in usa if usa[q] >= LLENO]):
        return []
    return [f"{i}: SE QUEDA SIN {' NI '.join(q.upper() for q in mal)}: " + " y ".join(f"usa el {usa[q]} % de su {q} y le quedan {m[q + '_libre'] / 1024:.1f} GB" for q in mal) + f". Si se acaba, ese servidor deja de funcionar. Agrándalo hoy, {agranda}"]


def sin_ensenar(perfil, hay):
    """Si quien venga a enseñar a la IA no tendría nada que hacer en esa red, por qué. Vacío = hay una carrera, o todavía no toca."""
    red = json.loads((D / f"red-{perfil}.json").read_text())
    if not red.get("perfil", {}).get("ensenar", {}).get("parte"):
        return "en esta red NO SE PAGA POR ENSEÑAR a la IA y ningún puesto abrirá una carrera. En una prueba cerrada: «meta_ensenar_prueba_cerrada» en servidores.json, y otra vez contratos y orden"
    if time.time() < red["contratos"]["genesis"] + 600:
        return ""  # la primera se abre sola unos minutos después de empezar la red
    for i in hay:
        try:
            if json.loads(bajar(direcciones(i)[0] + "/v1/mesas", 15)).get("mesas"):
                return ""
        except (OSError, ValueError):
            pass  # si no contesta, ya se dice en su sitio
    return "ninguna puerta conoce una carrera en marcha. Entre una y otra pasan unos minutos; si sigue así, ningún servidor puede llevarla: hacen falta 4 GB de memoria y 20 GB libres"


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
        lleva = suyos(i, perfil) if perfil else []
        if perfil and i in conf()["servidores"]:
            avisos += [f"el puesto {n + 1} todavía no es de {i}: la cadena dice que lo ocupa otra llave. O falta aprobar el relevo, o a {i} le faltan las suyas"
                       for n in conf()["servidores"][i]["puestos"] if n not in lleva]
        for n in lleva:
            try:
                avisos += [f"puesto {n + 1}: {p['texto']}" for p in json.loads(bajar(f"{u}/a{n + 1}/v1/estado", 15)).get("problemas", [])]
            except (OSError, ValueError):
                pass  # ya está dicho arriba que no contesta
    if perfil and hay and (x := sin_ensenar(perfil, hay)):
        avisos.append(x)
    if perfil:  # lo primero que se lee: es lo que tiene remedio con una orden, y lo demás suele venir de ahí
        avisos = [x for i in hay for x in lo_que_queda(i, perfil)] + avisos
    if perfil and hay:
        # Lo mismo que calculan los puestos, para cada cartera y hasta el final del ensayo, o para un año. En la prueba cerrada solo cobramos nosotros.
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
    p.add_argument("paso", choices=["claves", "version", "encender", "reiniciar", "copia-llaves", "comisiones", "contratos", "reglas", "orden", "ceder", "mirar"])
    p.add_argument("que", nargs="?")
    p.add_argument("quien", nargs="?", help="con ceder: la cuenta de la persona que se queda el puesto")
    p.add_argument("--si", action="store_true")
    p.add_argument("--recuperar", action="store_true", help="con encender: las máquinas nuevas nacen sin las llaves de sus puestos")
    p.add_argument("--cuentas", type=int, default=10, help="personas a las que se cuenta con entregar sus pagos en cada época")
    p.add_argument("--simulacro", action="append", default=[])
    p.add_argument("--firman", default="", help="claves que firman, separadas por comas; sin esto, todas las que haya aquí")
    p.add_argument("--primero", default="", help="servidor que recibe la orden antes que los demás")
    p.add_argument("--permitir", action="append", default=[], help="con orden: fichero de una decisión que pueden firmar los puestos de los servidores")
    p.add_argument("--aunque-no-cumpla", action="store_true", help="con --permitir y una mejora del modelo: que la firmen aunque no tenga nota, o no sea lo que aprendió una carrera")
    p.add_argument("--vetar", action="append", default=[], help="con orden: identificador de una decisión anunciada que deben parar")
    p.add_argument("--dias", type=int, default=14, help="con reglas: cuántos días de verdad se puede enseñar. Cada uno es una semana de la red")
    p.add_argument("--semanas", type=int, default=7, help="con reglas: en cuántos distintos hay que haber enseñado para entrar en el sorteo")
    p.add_argument("--lista", default="", help="con reglas: la página pública donde se apunta la gente")
    p.add_argument("--huella", default="", help="con «contratos definitivo»: la que sale al probar la copia de las llaves")
    p.add_argument("--frase", default="", help="con «contratos definitivo»: la que pide «red desplegar», exacta")
    a = p.parse_args()
    if a.paso in ("version", "comisiones", "contratos", "ceder") and not a.que:
        p.error(f"{a.paso}: falta decir cuál")
    {"claves": claves, "version": lambda: version(a.que), "encender": lambda: encender(a.recuperar), "reiniciar": reiniciar, "copia-llaves": copia_llaves,
     "comisiones": lambda: comisiones(a.que, a.cuentas, a.si), "contratos": lambda: contratos(a.que, a.si, a.huella, a.frase), "reglas": lambda: reglas(a.dias, a.semanas, a.lista),
     "orden": lambda: orden(a.simulacro, [x for x in a.firman.split(",") if x], a.primero, a.permitir, a.vetar, a.aunque_no_cumpla), "ceder": lambda: ceder(a.que, a.quien, [x for x in a.firman.split(",") if x], a.primero), "mirar": mirar}[a.paso]()


if __name__ == "__main__":
    main()
