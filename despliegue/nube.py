#!/usr/bin/env python3
"""Crea, apaga, enciende y borra los servidores del proyecto en empresas distintas.

La clave de cada empresa se lee de RED_SECRETOS/clave-vultr, clave-linode o clave-digitalocean. Si no está, la pone el
entorno en cada petición. El estado (con los códigos de un solo uso) se guarda ahí también, fuera del repositorio.

  nube.py precio                     lo que cuestan todos al mes, leído ahora de cada empresa; si pasa de «tope_mes», no se crean
  nube.py texto   ID                 enseña el primer arranque de un servidor, sin crearlo
  nube.py crear   ID [--sin-llaves]  con --sin-llaves nace sin las de sus puestos: se le mandan las recuperadas de la copia
  nube.py ip      ID DIRECCIÓN       apunta la dirección de un servidor comprado a mano (OVH)
  nube.py estado  [ID]
  nube.py alta    ID                 lee y comprueba las direcciones públicas del servidor
  nube.py copia   ID                 lee la copia cerrada de las llaves de sus puestos
  nube.py apagar | encender | borrar ID
  nube.py reiniciar ID               lo apaga del todo, lo enciende y mira desde fuera que vuelve a contestar
  nube.py agrandar ID PLAN           lo pasa a un plan con más disco, sin perder nada: está parado uno o dos minutos. No se puede volver atrás
"""
import base64, gzip, hashlib, hmac, ipaddress, json, os, pathlib, re, secrets, ssl, sys, time, urllib.error, urllib.request

AQUI = pathlib.Path(__file__).resolve().parent
SECRETOS = pathlib.Path(os.environ.get("RED_SECRETOS", "/root/herr/secretos"))
ESTADO = pathlib.Path(os.environ.get("RED_ESTADO") or SECRETOS / "servidores.json")  # donde lo busca ensayo.py
RUTA_CONF = pathlib.Path(os.environ.get("RED_CONF", AQUI / "servidores.json"))
if RUTA_CONF.resolve() == ESTADO.resolve():
    sys.exit(f"RED_CONF es {ESTADO}, donde apunto las máquinas creadas y sus códigos: pon la configuración en otro fichero")
CONF = json.loads(RUTA_CONF.read_text())


def leer():
    return json.loads(ESTADO.read_text()) if ESTADO.exists() else {}


def guardar(e):
    ESTADO.parent.mkdir(parents=True, exist_ok=True)
    t = ESTADO.with_suffix(".tmp")
    t.touch(mode=0o600)
    t.write_text(json.dumps(e, indent=1))
    t.replace(ESTADO)


def pedir(metodo, url, cuerpo=None, plazo=60):
    d = None if cuerpo is None else json.dumps(cuerpo).encode()
    r = urllib.request.Request(url, data=d, method=metodo, headers={"Content-Type": "application/json", "User-Agent": "despliegue/1"})
    if (m := re.match(r"https://api\.(vultr|linode|digitalocean)\.com/", url)) and (f := SECRETOS / f"clave-{m[1]}").exists():
        r.add_unredirected_header("Authorization", "Bearer " + f.read_text().strip())
    try:
        with urllib.request.urlopen(r, timeout=plazo) as x:
            b = x.read()
            return json.loads(b) if b else {}
    except urllib.error.HTTPError as e:
        sys.exit(f"{metodo} {url}: {e.code} {e.read()[:600].decode(errors='replace')}")


class Vultr:
    base = "https://api.vultr.com/v2/instances"

    def crear(s, c, texto, et):
        r = pedir("POST", s.base, {"region": c["region"], "plan": c["plan"], "os_id": c["imagen"], "label": et, "hostname": et,
                                   "tags": ["red"], "backups": "disabled", "enable_ipv6": False, "activation_email": False,
                                   "user_data": base64.b64encode(texto.encode()).decode()})
        return r["instance"]["id"]

    def ver(s, i):
        x = pedir("GET", f"{s.base}/{i}")["instance"]
        return (x["main_ip"] if x["main_ip"] != "0.0.0.0" else ""), x["power_status"]

    def precios(s): return {x["id"]: x["monthly_cost"] for x in pedir("GET", "https://api.vultr.com/v2/plans?per_page=500")["plans"]}
    def agrandar(s, i, plan): pedir("PATCH", f"{s.base}/{i}", {"plan": plan})
    def apagar(s, i): pedir("POST", f"{s.base}/halt", {"instance_ids": [i]})
    def encender(s, i): pedir("POST", f"{s.base}/{i}/start")
    def borrar(s, i): pedir("DELETE", f"{s.base}/{i}")


class Linode:
    base = "https://api.linode.com/v4/linode/instances"

    def crear(s, c, texto, et):
        # La contraseña es obligatoria en su API. Se tira: la entrada remota queda cerrada en el primer arranque.
        # La tarjeta de red, la de siempre: las cuentas abiertas desde el 9-4-2026 dan otra si no se dice, y con esa hay que describirla o no crean nada.
        # Y sin su cortafuegos (-1): si la cuenta tiene uno puesto para todo lo nuevo, cerraría el 80 y el 443. El nuestro va en el primer arranque.
        return pedir("POST", s.base, {"region": c["region"], "type": c["plan"], "image": c["imagen"], "label": et, "tags": ["red"],
                                      "interface_generation": "legacy_config", "firewall_id": -1, "root_pass": secrets.token_urlsafe(40), "booted": True,
                                      "metadata": {"user_data": base64.b64encode(texto.encode()).decode()}})["id"]

    def ver(s, i):
        x = pedir("GET", f"{s.base}/{i}")
        return (x["ipv4"] or [""])[0], x["status"]

    def precios(s): return {x["id"]: x["price"]["monthly"] for x in pedir("GET", "https://api.linode.com/v4/linode/types?page_size=200")["data"]}
    def agrandar(s, i, plan): pedir("POST", f"{s.base}/{i}/resize", {"type": plan, "migration_type": "warm", "allow_auto_disk_resize": True})
    def apagar(s, i): pedir("POST", f"{s.base}/{i}/shutdown", {})
    def encender(s, i): pedir("POST", f"{s.base}/{i}/boot", {})
    def borrar(s, i): pedir("DELETE", f"{s.base}/{i}")


class DigitalOcean:
    base = "https://api.digitalocean.com/v2/droplets"

    def crear(s, c, texto, et):
        return pedir("POST", s.base, {"name": et, "region": c["region"], "size": c["plan"], "image": c["imagen"], "tags": ["red"],
                                      "ipv6": False, "monitoring": False, "with_droplet_agent": False, "user_data": texto})["droplet"]["id"]

    def ver(s, i):
        x = pedir("GET", f"{s.base}/{i}")["droplet"]
        return next((n["ip_address"] for n in x["networks"]["v4"] if n["type"] == "public"), ""), x["status"]

    def precios(s): return {x["slug"]: x["price_monthly"] for x in pedir("GET", "https://api.digitalocean.com/v2/sizes?per_page=200")["sizes"]}
    def accion(s, i, que):
        # Hasta que acaba lo anterior («locked») contesta que no a lo siguiente, y puede decir que está apagada antes de haber acabado de apagarla.
        esperar(f"DigitalOcean no acaba lo anterior con {i}", 300, lambda: not pedir("GET", f"{s.base}/{i}")["droplet"].get("locked"))
        pedir("POST", f"{s.base}/{i}/actions", {"type": que})

    def apagar(s, i): s.accion(i, "power_off")
    def encender(s, i): s.accion(i, "power_on")
    def borrar(s, i): pedir("DELETE", f"{s.base}/{i}")


class Ovh:
    """Sus servidores se compran en su página: no hay orden que los cree con un primer arranque. La dueña lo compra, pega una línea al estrenarlo y,
    para reiniciarlo, pulsa el botón de su página. Aquí se mira desde fuera si está encendido."""
    EURO = 1.2  # en dólares, por lo alto

    def precios(self):
        """Los VPS y los dedicados baratos (Kimsufi y So you Start). En estos, la memoria elegida va detrás de un «+»: tiene su precio aparte."""
        r, mes = {}, lambda p: next((round(x["price"] / 1e8 * self.EURO, 2) for x in p["pricings"] if x["mode"] == "default" and x["commitment"] == 0 and x.get("interval", 1) == 1 and "renew" in x["capacities"]), None)
        for cual in ("vps", "eco"):
            c = pedir("GET", f"https://api.ovh.com/1.0/order/catalog/public/{cual}?ovhSubsidiary=ES"); aparte = {a["planCode"]: mes(a) for a in c.get("addons", [])}
            for p in c["plans"]:
                if (m := mes(p)) is None: continue
                r[p["planCode"]] = m
                for a in (a for q in p.get("addonFamilies") or [] if q["name"] == "memory" for a in q["addons"]):
                    if aparte.get(a) is not None: r[f"{p['planCode']}+{a}"] = round(m + aparte[a], 2)
        return r

    def crear(self, c, texto, nombre):
        t = base64.b64encode(gzip.compress(texto.encode(), 9, mtime=0)).decode()
        print(f"\nCuando esté comprado, con Ubuntu 24.04, hay que entrar en él y pegar esta línea entera:\n\necho {t} | base64 -d | gunzip | sudo bash && echo HECHO || echo NO HA SALIDO BIEN: copia y manda lo que diga sudo tail -5 /var/log/red-alta.log\n\n"
              f"Lleva un código de un solo uso: no se publica. Después: nube.py ip {nombre.removeprefix('red-')} DIRECCIÓN\n")
        return nombre

    def ver(self, id):
        s = next(x for x in leer().values() if x["id"] == id)
        return s.get("ip", ""), "running" if s.get("ip") and any(contesta("https://" + n) for n in nombres(s["ip"])) else "off"

    def apagar(self, id): print(f"Pulsa ahora «Reiniciar» en la página de OVH, en el servidor {id.removeprefix('red-')}. Espero a que se apague.", flush=True)
    def encender(self, id): pass  # con «Reiniciar» se enciende solo
    def borrar(self, id): print(f"Cancela también el servidor {id.removeprefix('red-')} en la página de OVH, o seguirá cobrándose.")


EMPRESAS = {"vultr": Vultr(), "linode": Linode(), "digitalocean": DigitalOcean(), "ovh": Ovh()}
ENCENDIDO, APAGADO = ("running", "active"), ("stopped", "offline", "off")  # así lo dice cada empresa


# De menos a más memoria y disco. Los precios de cada uno, en REDES-DE-PRUEBA.md, «Cuando un servidor se queda corto».
ESCALONES = {"vultr": ("vc2-1c-1gb", "vc2-1c-2gb", "vc2-2c-4gb", "vc2-4c-8gb", "vc2-6c-16gb"), "linode": ("g6-nanode-1", "g6-standard-1", "g6-standard-2", "g6-standard-4", "g6-standard-6"),
             "digitalocean": ("s-1vcpu-1gb", "s-1vcpu-2gb", "s-2vcpu-4gb", "s-4vcpu-8gb")}


def siguiente(i):
    """El plan que le toca a un servidor que se queda corto. Vacío si no se puede agrandar con una orden."""
    c = CONF["servidores"][i]
    e = ESCALONES.get(c["empresa"], ())
    return e[e.index(c["plan"]) + 1] if c["plan"] in e[:-1] and hasattr(EMPRESAS[c["empresa"]], "agrandar") else ""


def llaves():
    """Las claves que obedecerá una máquina no se pueden cambiar después: si faltan, no se crea."""
    ll = CONF["llaves"]
    buenas = {v.lower() for v in ll["publicas"].values() if re.fullmatch(r"[0-9a-fA-F]{64}", v)}
    if len(buenas) < 3 or len(buenas) != len(ll["publicas"]):
        sys.exit("servidores.json necesita tres claves públicas distintas para dar órdenes (K1, K2 y K3): con menos, si una se pierde "
                 "nadie podría volver a arreglar los servidores. Créalas con: ensayo.py claves")
    if ll["solo_hasta"] > time.time() + 3 * 86400 + 600:
        sys.exit("«solo_hasta» deja pasar órdenes con una sola firma más de tres días")
    return ll


LETRAS, BASE32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ", "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"


def codigo_de(clave):
    """Una clave pública escrita para copiarla a mano, igual que el programa (interno/copia)."""
    s = base64.b32encode(clave + hashlib.sha256(b"rv1/copia|" + clave).digest()[:3]).decode().translate(str.maketrans(BASE32, LETRAS))
    return "-".join(s[i:i + 4] for i in range(0, 56, 4))


def codigo_copia():
    """Para quién cerrará cada máquina la copia de las llaves de sus puestos. Tampoco se puede cambiar después: sin él, no se crea."""
    s = re.sub(r"[\s-]", "", CONF.get("codigo_copia", "")).upper().translate(str.maketrans("OIL", "011"))
    clave = base64.b32decode(s.translate(str.maketrans(LETRAS, BASE32)))[:32] if re.fullmatch(f"[{LETRAS}]{{56}}", s) else b""
    if codigo_de(clave).replace("-", "") != s:
        sys.exit("«codigo_copia» falta en servidores.json o está mal copiado. Lo da la dueña con: red cartera codigo-copia. Sin él, si se pierde "
                 "esa máquina se pierden sus llaves, y no se puede añadir después")
    return codigo_de(clave)


def nombres(ip):
    """Nombres con los que se llega a una dirección, de más a menos preferido. Los dos servicios son gratuitos y ajenos."""
    return [ip.replace(".", "-") + x for x in (".sslip.io", ".nip.io")]


def texto(i, codigo, sin_llaves=False):
    c = CONF["servidores"][i]
    for k in ("url", "sha256"):
        if not CONF["programa"].get(k):
            sys.exit("falta «programa» en servidores.json: primero hay que publicar una versión")
    cui = {"id": i, "dir": "/opt/red", "datos": "/var/lib/red", "ordenes": CONF["ordenes"], "llaves": llaves(),
           "servicio": "red.service", "salud": "http://127.0.0.1:8088/v1/salud", "cada": 60}
    t = re.sub(r"(?m)^ *# .*\n", "", (AQUI / "nube.sh.tmpl").read_text())  # las explicaciones son para quien lee la plantilla: el de OVH tiene que caber en una línea
    for k, v in {"ID": i, "PUESTOS": "" if sin_llaves else ",".join(map(str, c["puestos"])), "COPIA": codigo_copia(), "URL": CONF["programa"]["url"], "SHA": CONF["programa"]["sha256"],
                 "CODIGO": codigo, "CUIDADOR": json.dumps(cui, indent=1)}.items():
        t = t.replace("{{" + k + "}}", v)
    if "{{" in t:
        sys.exit("quedan huecos sin rellenar en la plantilla")
    return t


def sello(codigo, b): return hmac.new(codigo.encode(), b, hashlib.sha256).hexdigest()


def traer(i, ruta, que):
    fallo = None
    for nombre in nombres(leer()[i]["ip"]):  # si un servicio de nombres no va, sirve el otro
        try:
            with urllib.request.urlopen(f"https://{nombre}{ruta}", timeout=20) as r:
                b = r.read()
                return nombre, b, json.loads(b), r.headers
        except (OSError, ValueError) as e:
            fallo = e
    sys.exit(f"{i} todavía no enseña {que}: {fallo}")


def copia(i):
    """Solo la da a quien creó la máquina, y sellada: si alguien la cambia por el camino, se nota."""
    c, ms = leer()[i]["codigo"], int(time.time() * 1000)
    _, b, j, cab = traer(i, f"/copia-llaves.json?ms={ms}&sello=" + sello(c, b"pide la copia|%d" % ms), "la copia de sus llaves")
    if not hmac.compare_digest(sello(c, b"da la copia|" + b), cab.get("X-Sello", "")):
        sys.exit(f"el sello de la copia de las llaves de {i} no cuadra: no se usa")
    return j


def alta(i):
    s = leer()[i]
    nombre, _, a, _ = traer(i, "/v1/alta", "sus direcciones")
    # Mismo texto que firma el servidor: json compacto de {p, ms} con los campos en su orden.
    b = json.dumps({"p": a["publicas"], "ms": a["ms"]}, separators=(",", ":"), ensure_ascii=False).encode()
    if not hmac.compare_digest(sello(s["codigo"], b), a["sello"]):
        sys.exit("el sello del alta no cuadra: no se usa")
    if abs(time.time() * 1000 - a["ms"]) > 120000:
        sys.exit("el alta tiene una hora rara: no se usa")
    return nombre, a["publicas"]


def esperar(que, plazo, f):
    fin = time.time() + plazo
    while time.time() < fin:
        if f():
            return
        time.sleep(5)
    sys.exit("se acabó la espera: " + que)


def contesta(u):
    try:
        with urllib.request.urlopen(u + "/v1/salud", timeout=10) as r:
            return r.read(10) == b"ok"
    except OSError:
        return False


def con_direccion(e, i):
    """Un servidor recién pedido todavía no tenía dirección: se le pregunta a su empresa."""
    if not e[i].get("ip"):
        e[i]["ip"] = EMPRESAS[e[i]["empresa"]].ver(e[i]["id"])[0]
        if not e[i]["ip"]:
            sys.exit(f"{i} todavía no tiene dirección: espera un minuto y repite")
        guardar(e)
    return e[i]


def reiniciar(i, s):
    """Apaga del todo y enciende, que es lo que haría un corte de verdad: el cortafuegos y los servicios se cargan de cero."""
    emp = EMPRESAS[s["empresa"]]
    if emp.ver(s["id"])[1] in ENCENDIDO:  # si la vez anterior se quedó a medias, ya está apagado
        emp.apagar(s["id"])
    # Mientras se está apagando ninguna empresa deja encenderlo: hay que esperar a que lo esté del todo.
    esperar(f"{i} no se apaga", 1800 if isinstance(emp, Ovh) else 300, lambda: emp.ver(s["id"])[1] in APAGADO)  # en OVH, alguien tiene que ir a pulsar el botón
    emp.encender(s["id"])
    esperar(f"{i} no contesta desde fuera tras reiniciarse", 600, lambda: any(contesta("https://" + n) for n in nombres(s["ip"])))


def agrandar(i, s, plan):
    """Un disco mayor cuando se queda corto, con la red en marcha. Al volver a encenderse, el sistema ocupa el sitio nuevo él solo."""
    emp = EMPRESAS[s["empresa"]]
    if not hasattr(emp, "agrandar"):
        sys.exit(f"en {s['empresa']} no se hace con una orden: o en su página, o se pasan sus puestos a otro servidor (REDES-DE-PRUEBA.md, «De tres servidores a cinco»)")
    CONF["servidores"][i]["plan"] = plan
    precio()  # con el plan nuevo: si no existe o pasa del tope, no se toca nada
    emp.agrandar(s["id"], plan)
    t, dentro = time.time(), lambda: any(contesta("https://" + n) for n in nombres(s["ip"]))
    print("pedido: seguirá contestando hasta que la empresa lo pare para cambiarlo", flush=True)
    esperar(f"{i} no se para: mira en la página de la empresa si está cambiándolo", 3600, lambda: not dentro())
    parado = time.time()
    esperar(f"{i} no contesta desde fuera después de agrandarlo", 1800, dentro)
    c = json.loads(RUTA_CONF.read_text())
    c["servidores"][i]["plan"] = plan
    RUTA_CONF.write_text(json.dumps(c, indent=1, ensure_ascii=False) + "\n")
    print(f"{i} es ahora {plan}: ha tardado {time.time() - t:.0f} s y ha estado {time.time() - parado:.0f} s sin contestar. Apuntado en {RUTA_CONF.name}. Mira que ya usa el disco nuevo: ensayo.py mirar")


def precio():
    """Lo que cuestan al mes todos los servidores, leído ahora de cada empresa. Sin impuestos. Si pasa del tope que aceptó la dueña,
    no se crea ni se agranda ninguno."""
    total, tablas = 0, {}
    for i, c in CONF["servidores"].items():
        tablas[c["empresa"]] = tablas.get(c["empresa"]) or EMPRESAS[c["empresa"]].precios()
        if c["plan"] not in tablas[c["empresa"]]:
            sys.exit(f"{c['empresa']} ya no ofrece {c['plan']}: elige otro para {i} en servidores.json")
        total += tablas[c["empresa"]][c["plan"]]
        print(f"{i}: {c['empresa']} {c['plan']}, {tablas[c['empresa']][c['plan']]:.2f} $ al mes")
    print(f"total: {total:.2f} $ al mes, sin impuestos. Tope: {CONF['tope_mes']} $")
    if total > CONF["tope_mes"]:
        sys.exit(f"pasa del tope que aceptó la dueña, y por eso no se crea ni se cambia nada. Si está de acuerdo con pagar {total:.2f} $ al mes, pon «tope_mes»: {int(total) + 1} en servidores.json y repite la orden")


def main():
    if len(sys.argv) < 2 or sys.argv[1] not in ("precio", "texto", "crear", "ip", "estado", "alta", "copia", "apagar", "encender", "reiniciar", "agrandar", "borrar"):
        sys.exit(__doc__)
    orden, ids = sys.argv[1], [x for x in sys.argv[2:] if x != "--sin-llaves"]
    e = leer()
    if orden == "precio":
        return precio()
    if orden == "estado":
        for i in ids or [i for i in e if i in CONF["servidores"]]:  # las borradas ya no existen en su empresa
            ip, st = EMPRESAS[e[i]["empresa"]].ver(e[i]["id"])
            if ip and e[i].get("ip") != ip:
                e[i]["ip"] = ip
                guardar(e)
            print(i, e[i]["empresa"], ip or "sin dirección todavía", st)
        return
    if orden == "ip":
        if len(ids) != 2 or ids[0] not in e or not ipaddress.IPv4Address(ids[1]).is_global:
            sys.exit("uso: nube.py ip ID DIRECCIÓN, con un servidor ya creado y su dirección pública")
        e[ids[0]]["ip"] = ids[1]
        guardar(e)
        return print(ids[0], "está en", ids[1])
    if orden == "agrandar":
        if len(ids) != 2 or ids[0] not in e or ids[0] not in CONF["servidores"]:
            sys.exit("uso: nube.py agrandar ID PLAN, con un servidor ya creado y un plan de su empresa (REDES-DE-PRUEBA.md, «Cuando un servidor se queda corto»)")
        return agrandar(ids[0], con_direccion(e, ids[0]), ids[1])
    if len(ids) != 1 or ids[0] not in CONF["servidores"]:
        sys.exit("di qué servidor: " + ", ".join(CONF["servidores"]))
    i = ids[0]
    if i in e and not e[i].get("ip") and orden in ("alta", "copia", "reiniciar"):
        con_direccion(e, i)
    if orden == "texto":
        print(texto(i, "CODIGO-DE-PRUEBA"))
        return
    c = CONF["servidores"][i]
    emp = EMPRESAS[c["empresa"]]
    if orden == "crear":
        if i in e:
            sys.exit(f"{i} ya existe")
        precio()
        codigo = secrets.token_urlsafe(32)
        e[i] = {"empresa": c["empresa"], "codigo": codigo, "ip": "", "id": emp.crear(c, texto(i, codigo, "--sin-llaves" in sys.argv), "red-" + i), "creado": int(time.time())}
        guardar(e)
        print("creado", i, e[i]["id"])
    elif orden == "alta":
        n, p = alta(i)
        print(json.dumps({"nombre": n, "ip": e[i]["ip"], "publicas": p}, indent=1))
    elif orden == "copia":
        print(json.dumps(copia(i)))
    elif orden == "reiniciar":
        reiniciar(i, e[i])
        print(i, "se ha apagado, se ha encendido y contesta desde fuera")
    else:
        getattr(emp, orden)(e[i]["id"])
        if orden == "borrar":
            e["borrado-%s-%d" % (i, time.time())] = e.pop(i)
            guardar(e)
        print(orden, i, "pedido")


if __name__ == "__main__":
    main()
