#!/usr/bin/env python3
"""Los servidores, en máquinas virtuales como las que alquilan Akamai, DigitalOcean y Vultr: nacen con el primer arranque de verdad, contestan, se apagan y vuelven solos.

Se siguen los pasos de despliegue/REDES-DE-PRUEBA.md con despliegue/ensayo.py y despliegue/nube.py TAL COMO SON: no se cambia ni una línea ni una dirección. Lo que cambia es adónde llevan los
nombres: en esta máquina y en las virtuales, api.linode.com, api.digitalocean.com, api.vultr.com, github.com, raw.githubusercontent.com, los tres accesos a Arbitrum y el servidor de
certificados de Let's Encrypt son sitios de aquí, con un certificado de una autoridad inventada que solo conocen estas máquinas.

Cada máquina virtual es la imagen oficial de Ubuntu 24.04 para nubes, con 1 procesador, 1 GB de memoria y 25 GB de disco. Recibe el primer arranque igual que en su empresa: cloud-init lee en la
«placa» qué empresa es y se lo pide a su servicio de datos, en 169.254.169.254. Cada una está en su propia red, con una dirección que parece pública y que no sale de aquí.

A la imagen se le añaden dos cosas: la autoridad inventada y un «mirador» que deja mirar por dentro sin abrir ninguna entrada.

ES UNA PRUEBA EN MÁQUINAS VIRTUALES. No prueba que Akamai, DigitalOcean o Vultr hagan lo mismo: sus imágenes no son esta, sus redes y sus cortafuegos tampoco, y lo que contesta aquí su API está
hecho leyendo su documentación. La cadena es de mentira (anvil). Los certificados los da pebble, el servidor de pruebas de Let's Encrypt, que no tiene sus límites por semana.

SOLO para una máquina que se pueda tirar, y con permiso de administrador: cambia sus redes, sus nombres y su almacén de certificados. En GitHub se destruye al acabar.
  sudo DESECHABLE=si RED=/ruta/a/red PEBBLE=/ruta/a/pebble pruebas/servidores_virtuales.py --dir CARPETA [--solo b]
"""
import argparse, base64, hashlib, http.client, ipaddress, json, os, pathlib, re, secrets, shutil, signal, socket, ssl, subprocess, sys, tarfile, threading, time, urllib.error, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

RAIZ = pathlib.Path(__file__).resolve().parent.parent
ANVIL = os.environ.get("ANVIL", shutil.which("anvil") or "/root/herr/foundry/anvil")
IMAGEN = "https://cloud-images.ubuntu.com/releases/noble/release/ubuntu-24.04-server-cloudimg-amd64.img"
SITIO, DATOS = "11.99.9.1", "169.254.169.254"  # donde contestan los sitios de mentira, y el servicio de datos de cada empresa
RPC = ("arb1.arbitrum.io", "arbitrum-one-rpc.publicnode.com", "arbitrum.drpc.org")
ACME = "acme-v02.api.letsencrypt.org"
NOMBRES = ("api.linode.com", "api.digitalocean.com", "api.vultr.com", "github.com", "raw.githubusercontent.com", ACME, *RPC)
MARCA = "# servidores_virtuales.py"
t0, bien, mal = time.time(), 0, []


def di(x): print(f"{time.time() - t0:6.0f} s  {x}", flush=True)


def paso(que, ok, detalle=""):
    global bien
    bien += bool(ok)
    if not ok:
        mal.append(que)
    print(f"  {'BIEN' if ok else 'MAL '}  {que}" + (f"\n        {str(detalle)[-6500:]}" if not ok and detalle else ""), flush=True)
    return bool(ok)


def corre(*o, vale=(0,), plazo=900, entra=None, **k):
    r = subprocess.run([str(x) for x in o], text=True, capture_output=True, timeout=plazo, input=entra, **k)
    if r.returncode not in vale:
        raise SystemExit(f"falla ({r.returncode}) {' '.join(map(str, o))[:300]}\n{r.stdout[-1500:]}\n{r.stderr[-2500:]}")
    return r.stdout + r.stderr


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


# --- Las máquinas virtuales ---

class Maquina:
    """Una máquina alquilada: su disco, su red y su placa. La red de cada una es suya, como si estuvieran en empresas distintas."""
    cuantas = 0

    def __init__(s, sitio, empresa, id, nombre, primer_arranque):
        Maquina.cuantas += 1
        n = Maquina.cuantas
        s.sitio, s.empresa, s.id, s.nombre, s.primer_arranque, s.p, s.dns = sitio, empresa, id, nombre, primer_arranque, None, None
        red = {"linode": 20, "digitalocean": 30, "vultr": 10, "ovh": 40}[empresa]
        s.ip, s.puerta, s.tap = f"11.{red}.{n}.10", f"11.{red}.{n}.1", f"vm{n}"
        s.mac = ("f2:3c:95:%02x:%02x:%02x" if empresa == "linode" else "0a:58:%02x:%02x:%02x:01" if empresa == "digitalocean" else "fa:16:3e:%02x:%02x:%02x" if empresa == "ovh" else "56:00:04:%02x:%02x:%02x") % tuple(secrets.token_bytes(3))
        s.d = sitio.d / f"{nombre}-{id}"
        s.d.mkdir()
        s.megas = 1024
        s.registro, s.disco, s.apagada, s.estado = sitio.d / f"consola-{nombre}-{id}.log", s.d / "disco.qcow2", threading.Event(), "nueva"
        s.apagada.set()
        base = sitio.d / ("vultr.raw" if empresa == "vultr" else "base.raw")
        corre("qemu-img", "create", "-q", "-f", "qcow2", "-b", base, "-F", "raw", s.disco, "25G")
        for o in (["tuntap", "add", s.tap, "mode", "tap"], ["addr", "add", s.puerta + "/24", "dev", s.tap], ["link", "set", s.tap, "up"], *([["route", "replace", "169.254.0.0/16", "dev", s.tap]] if empresa == "digitalocean" else [])):
            corre("ip", *o)
        if nombre in sitio.atascadas:
            s.atascar("-I")
        s.dns = subprocess.Popen(["dnsmasq", "--keep-in-foreground", "--conf-file=/dev/null", f"--interface={s.tap}", "--except-interface=lo", "--bind-interfaces", "--no-ping", "--log-dhcp", "--log-facility=-", "--pid-file=",
                                  f"--dhcp-leasefile={s.d}/dhcp", "--dhcp-authoritative", f"--dhcp-range={s.ip},static,255.255.255.0,12h", f"--dhcp-host={s.mac},id:*,{s.ip}"], stdout=open(sitio.d / f"red-{nombre}-{id}.log", "ab"), stderr=subprocess.STDOUT)

    def atascar(s, que):
        """El almacén de paquetes de Ubuntu, el único al que se va por http, pasa a ser un sitio que acepta la visita y no acaba nunca de contestar (-I), o deja de serlo (-D)."""
        corre("iptables", "-t", "nat", que, "PREROUTING", "-i", s.tap, "-p", "tcp", "--dport", "80", "!", "-d", DATOS, "-j", "DNAT", "--to-destination", f"{SITIO}:80")

    def encender(s):
        placa = {"linode": ("Akamai", "Compute Instance"), "digitalocean": ("DigitalOcean", "Droplet"), "vultr": ("Vultr", "VC2"), "ovh": ("OVHcloud", "KS-5")}[s.empresa]
        for x in ("mirador", "qmp"):
            (s.d / x).unlink(missing_ok=True)
        s.apagada.clear()
        s.encendida = time.time()
        s.p = subprocess.Popen(["qemu-system-x86_64", "-name", s.nombre, "-machine", "q35,accel=" + ("kvm" if os.path.exists("/dev/kvm") else "tcg"), *(["-cpu", "host"] if os.path.exists("/dev/kvm") else []), "-smp", "1", "-m", str(s.megas),
                                "-nodefaults", "-display", "none", "-chardev", f"file,id=s,path={s.registro},append=on", "-serial", "chardev:s", "-drive", f"file={s.disco},if=virtio,format=qcow2,discard=unmap", "-netdev", f"tap,id=r,ifname={s.tap},script=no,downscript=no",
                                "-device", f"virtio-net-pci,netdev=r,mac={s.mac}", "-smbios", f"type=1,manufacturer={placa[0]},product={placa[1]},serial=" + (f"ds=nocloud;s=http://{DATOS}/ovh/" if s.empresa == "ovh" else s.id), "-device", "virtio-rng-pci", "-device", "virtio-serial-pci",
                                "-chardev", f"socket,id=m,path={s.d}/mirador,server=on,wait=off", "-device", "virtserialport,chardev=m,name=mirador", "-qmp", f"unix:{s.d}/qmp,server=on,wait=off"],
                               stdin=subprocess.DEVNULL, stdout=open(s.sitio.d / "qemu.log", "ab"), stderr=subprocess.STDOUT)
        threading.Thread(target=lambda p: (p.wait(), s.apagada.set()), args=(s.p,), daemon=True).start()

    def qmp(s, orden):
        c = socket.socket(socket.AF_UNIX)
        c.settimeout(10)
        c.connect(str(s.d / "qmp"))
        f = c.makefile("rwb")
        f.readline()
        for x in ("qmp_capabilities", orden):
            f.write(json.dumps({"execute": x}).encode() + b"\n")
            f.flush()
            f.readline()
        c.close()

    def apagar(s, por_las_buenas):
        """Por las buenas, como quien pulsa el botón. Si no, o si no se apaga en dos minutos, como quien tira del cable."""
        if s.apagada.is_set():
            return
        if por_las_buenas:
            s.qmp("system_powerdown")
            if s.apagada.wait(120):
                return
            di(f"{s.nombre} no se apaga por las buenas: se corta")
        s.p.kill()
        s.apagada.wait(20)

    def crecer(s, gigas, megas):
        """Otro plan, con más disco y más memoria: se para, crece el disco por fuera y se vuelve a encender. Lo de dentro lo tiene que hacer el propio Ubuntu."""
        s.apagar(True)
        corre("qemu-img", "resize", "-q", s.disco, f"{gigas}G")
        s.megas = megas
        s.encender()

    def borrar(s):
        s.apagar(False)
        s.dns.terminate()
        s.dns.wait()
        corre("ip", "link", "del", s.tap, vale=(0, 1))
        shutil.rmtree(s.d, ignore_errors=True)

    def mira(s, orden, plazo=60):
        """Ejecuta algo dentro. En una máquina de verdad esto no se puede hacer: no hay entrada."""
        for n in range(8):  # el mirador tarda un segundo en volver a escuchar después de cada pregunta
            r = s.una_mirada(orden, plazo)
            if not r.startswith("(el mirador no contesta"):  # si no dice nada, es que la orden no escribe nada: repetirla no es lo mismo que hacerla una vez
                break
            time.sleep(1.5)
        return r

    def una_mirada(s, orden, plazo):
        c = socket.socket(socket.AF_UNIX)
        c.settimeout(plazo)
        try:
            c.connect(str(s.d / "mirador"))
            c.sendall(base64.b64encode(orden.encode()) + b"\n")
            b = b""
            while not b.endswith(b"\n"):
                x = c.recv(1 << 16)
                if not x:
                    return "(el mirador no contesta: ha cerrado)"
                b += x
            return base64.b64decode(b).decode(errors="replace")
        except OSError as e:
            return f"(el mirador no contesta: {e})"
        finally:
            c.close()


MIRADOR = """#!/bin/bash
# Solo en la prueba: en una máquina de verdad no existe. Deja mirar por dentro sin abrir ninguna entrada.
while :; do
  if exec 3<>/dev/virtio-ports/mirador; then
    while IFS= read -r l <&3; do printf '%s\\n' "$(base64 -d <<<"$l" | timeout 100 bash 2>&1 | base64 -w0)" >&3; done
    exec 3>&-
  fi
  sleep 1
done
"""
SERVICIO_MIRADOR = "[Unit]\nDescription=Mirador de la prueba\n[Service]\nExecStart=/usr/local/sbin/mirador\nOOMScoreAdjust=-1000\nRestart=always\nRestartSec=2\n[Install]\nWantedBy=multi-user.target\n"


def preparar_imagen(d, autoridades):
    """La imagen oficial, comprobada, con la autoridad inventada y el mirador. La de Vultr trae además su cortafuegos puesto, con solo la entrada remota abierta."""
    f, u = d / "ubuntu.img", IMAGEN.rsplit("/", 1)
    corre("curl", "-fsSL", "--retry", "5", "-o", f, IMAGEN)
    sumas = corre("curl", "-fsSL", "--retry", "5", u[0] + "/SHA256SUMS")
    suma = re.search(rf"^([0-9a-f]{{64}}) \*?{re.escape(u[1])}$", sumas, re.M)[1]
    h = hashlib.sha256()
    with open(f, "rb") as x:
        while b := x.read(1 << 22):
            h.update(b)
    if h.hexdigest() != suma:
        sys.exit("la imagen de Ubuntu bajada no es la que dice su lista")
    corre("qemu-img", "convert", "-O", "raw", f, d / "base.raw")
    f.unlink()

    def dentro(disco, f):
        l, m = corre("losetup", "-Pf", "--show", disco).strip(), d / "montada"
        m.mkdir(exist_ok=True)
        try:
            espera(lambda: os.path.exists(l + "p1"), 10)
            corre("mount", l + "p1", m)
            f(m)
        finally:
            corre("umount", m, vale=(0, 32))
            corre("losetup", "-d", l)

    def comun(m):
        for n, pem in enumerate(autoridades):
            (m / f"usr/local/share/ca-certificates/prueba-{n}.crt").write_text(pem)
            with open(m / "etc/ssl/certs/ca-certificates.crt", "a") as x:
                x.write(pem)
        (m / "usr/local/sbin/mirador").write_text(MIRADOR)
        (m / "usr/local/sbin/mirador").chmod(0o755)
        (m / "etc/systemd/system/mirador.service").write_text(SERVICIO_MIRADOR)
        (m / "etc/systemd/system/multi-user.target.wants/mirador.service").symlink_to("/etc/systemd/system/mirador.service")

    def vultr(m):
        c = m / "etc/ufw/ufw.conf"
        c.write_text(c.read_text().replace("ENABLED=no", "ENABLED=yes"))
        r = m / "etc/ufw/user.rules"
        r.write_text(r.read_text().replace("### RULES ###\n", "### RULES ###\n\n### tuple ### allow tcp 22 0.0.0.0/0 any 0.0.0.0/0 in\n-A ufw-user-input -p tcp --dport 22 -j ACCEPT\n", 1))
    dentro(d / "base.raw", comun)
    corre("cp", "--sparse=always", d / "base.raw", d / "vultr.raw")
    dentro(d / "vultr.raw", vultr)
    return suma


# --- Las empresas, tal como las cuenta su documentación ---

class Mal(Exception):
    def __init__(s, codigo, cuerpo): s.codigo, s.cuerpo = codigo, cuerpo


class Empresa:
    """Lo común: guardar las máquinas y hacer las cosas por detrás, que es como las hacen: contestan enseguida y tardan en cumplirlo."""

    def __init__(s, sitio): s.sitio, s.maquinas, s.n = sitio, {}, secrets.randbelow(9 * 10**7) + 10**7

    def nueva(s, nombre, texto, id=None):
        s.n += 1
        id = id or str(s.n)
        m = s.maquinas[id] = Maquina(s.sitio, s.nombre, id, nombre, texto)
        s.sitio.nacidas.append(m)
        return m

    def de(s, id):
        if id not in s.maquinas:
            raise s.no_esta()
        return s.maquinas[id]

    def detras(s, f): threading.Thread(target=f, daemon=True).start()


class Linode(Empresa):
    """techdocs.akamai.com/linode-api: post-linode-instance, get-linode-instance, post-shutdown-linode-instance, post-boot-linode-instance, delete-linode-instance."""
    nombre, tope = "linode", 65535

    def falla(s, codigo, por, campo=None): return Mal(codigo, {"errors": [{"reason": por} | ({"field": campo} if campo else {})]})
    def no_esta(s): return s.falla(404, "Not found")

    def ficha(s, m):
        return {"id": int(m.id), "label": m.nombre, "group": "", "status": m.estado, "created": "2026-12-31T00:00:00", "updated": "2026-12-31T00:00:00", "type": "g6-nanode-1", "ipv4": [m.ip], "ipv6": "2001:db8::1/128", "image": "linode/ubuntu24.04",
                "region": "se-sto", "specs": {"disk": 25600, "memory": 1024, "vcpus": 1, "gpus": 0, "transfer": 1000}, "hypervisor": "kvm", "watchdog_enabled": True, "tags": ["red"], "has_user_data": True}

    def atiende(s, metodo, camino, c):
        if (metodo, camino) == ("GET", "/v4/linode/types"):
            return 200, {"data": [{"id": "g6-nanode-1", "label": "Nanode 1GB", "price": {"hourly": .0075, "monthly": 5.0}, "region_prices": [], "memory": 1024, "disk": 25600, "vcpus": 1},
                                 {"id": "g6-standard-1", "label": "Linode 2GB", "price": {"hourly": .018, "monthly": 12.0}, "region_prices": [], "memory": 2048, "disk": 51200, "vcpus": 1}], "page": 1, "pages": 1, "results": 2}
        if (metodo, camino) == ("POST", "/v4/linode/instances"):
            for k in ("region", "type"):
                if not c.get(k):
                    raise s.falla(400, f"{k} is required", k)
            if c["type"] != "g6-nanode-1" or c.get("image") != "linode/ubuntu24.04":
                raise s.falla(400, "no es la máquina de la prueba", "type")
            if not re.fullmatch(r"(?!.*(--|__|\.\.))[A-Za-z0-9][A-Za-z0-9._-]{1,62}[A-Za-z0-9]", c.get("label", "")):
                raise s.falla(400, "Label is not valid", "label")
            if not 11 <= len(c.get("root_pass", "")) <= 128 or re.search(r"[\\\"']", c["root_pass"]):
                raise s.falla(400, "Password does not meet strength requirement", "root_pass")
            if c.get("interface_generation", "linode") == "linode" and c.get("booted", True) and not c.get("interfaces"):  # así nacen las cuentas desde el 9-4-2026: «linode_default_but_legacy_config_allowed»
                raise s.falla(400, "At least one interface is required when the Linode uses Linode interfaces and booted is true", "interfaces")
            u = c.get("metadata", {}).get("user_data", "")
            if len(u) > s.tope:
                raise s.falla(400, "user_data must be less than 65535 bytes when encoded", "metadata.user_data")
            m = s.nueva(c["label"], base64.b64decode(u, validate=True))
            m.estado = "provisioning"

            def nace():
                time.sleep(2)
                if c.get("booted", True):
                    s.enciende(m)
                else:
                    m.estado = "offline"
            s.detras(nace)
            return 200, s.ficha(m)
        if not (x := re.fullmatch(r"/v4/linode/instances/(\d+)(?:/(shutdown|boot|resize))?", camino)):
            raise s.no_esta()
        m = s.de(x[1])
        if metodo == "GET" and not x[2]:
            return 200, s.ficha(m)
        if metodo == "DELETE" and not x[2]:
            del s.maquinas[x[1]]
            m.borrar()
            return 200, {}
        if m.estado not in ("running", "offline"):
            raise s.falla(400, "Linode busy.")
        if x[2] == "resize":  # post-resize-linode-instance: con «warm» sigue encendida mientras la copian, y al acabar la reinician
            if c.get("type") != "g6-standard-1" or c.get("migration_type") not in ("warm", "cold"):
                raise s.falla(400, "A valid plan type by that ID was not found", "type")
            m.estado = "resizing"

            def crece():
                time.sleep(15)
                m.crecer(50 if c.get("allow_auto_disk_resize", True) else 25, 2048)
                m.estado = "running"
            s.detras(crece)
            return 200, {}
        if x[2] == "shutdown":
            m.estado = "shutting_down"

            def apaga():
                m.apagar(True)
                m.estado = "offline"
            s.detras(apaga)
        else:
            m.estado = "booting"
            s.detras(lambda: s.enciende(m))
        return 200, {}

    def enciende(s, m):
        m.estado = "booting"
        m.encender()
        time.sleep(4)
        m.estado = "running"  # lo dice en cuanto arranca la máquina, no cuando contesta


class DigitalOcean(Empresa):
    """docs.digitalocean.com/reference/api: droplets_create, droplets_get, droplets_destroy, dropletActions_post (power_off, power_on)."""
    nombre, tope = "digitalocean", 65536

    def falla(s, codigo, por): return Mal(codigo, {"id": {404: "not_found", 422: "unprocessable_entity"}[codigo], "message": por, "request_id": "0"})
    def no_esta(s): return s.falla(404, "The resource you were accessing could not be found.")

    def ficha(s, m):
        v4 = [{"ip_address": "10.110.0.9", "netmask": "255.255.240.0", "gateway": "10.110.0.1", "type": "private"}, {"ip_address": m.ip, "netmask": "255.255.255.0", "gateway": m.puerta, "type": "public"}]
        return {"droplet": {"id": int(m.id), "name": m.nombre, "memory": 1024, "vcpus": 1, "disk": 25, "locked": m.ocupada, "status": m.estado, "created_at": "2026-12-31T00:00:00Z", "features": [], "networks": {"v4": v4 if m.estado != "new" else [], "v6": []},
                            "size_slug": "s-1vcpu-1gb", "tags": ["red"]}}

    def atiende(s, metodo, camino, c):
        if (metodo, camino) == ("GET", "/v2/sizes"):
            return 200, {"sizes": [{"slug": "s-1vcpu-1gb", "memory": 1024, "vcpus": 1, "disk": 25, "transfer": 1.0, "price_monthly": 6.0, "price_hourly": .00893, "regions": ["ams3"], "available": True}], "links": {}, "meta": {"total": 1}}
        if (metodo, camino) == ("POST", "/v2/droplets"):
            for k in ("name", "size", "image"):
                if not c.get(k):
                    raise s.falla(422, f"{k} is missing")
            if c["size"] != "s-1vcpu-1gb" or c["image"] != "ubuntu-24-04-x64":
                raise s.falla(422, "no es la máquina de la prueba")
            if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.-]*", c["name"]):
                raise s.falla(422, "Only valid hostname characters are allowed. (a-z, A-Z, 0-9, . and -)")
            if len(c.get("user_data", "").encode()) > s.tope:
                raise s.falla(422, "User data is too long (maximum is 65536 bytes)")
            m = s.nueva(c["name"], c.get("user_data", "").encode())
            m.estado, m.ocupada = "new", True
            r = s.ficha(m)

            def nace():
                time.sleep(3)
                m.encender()
                m.estado, m.ocupada = "active", False
            s.detras(nace)
            return 202, r | {"links": {"actions": [{"id": 7, "rel": "create", "href": "https://api.digitalocean.com/v2/actions/7"}]}}
        if not (x := re.fullmatch(r"/v2/droplets/(\d+)(/actions)?", camino)):
            raise s.no_esta()
        m = s.de(x[1])
        if metodo == "GET" and not x[2]:
            return 200, s.ficha(m)
        if metodo == "DELETE" and not x[2]:
            del s.maquinas[x[1]]
            m.borrar()
            return 204, None
        if m.ocupada:
            raise s.falla(422, "Droplet already has a pending event.")
        m.ocupada, que = True, c["type"]

        def hace():
            if que == "power_off":
                m.apagar(False)
                m.estado = "off"
            else:
                m.encender()
                m.estado = "active"
            time.sleep(3)  # el aviso de que ha terminado llega después que el estado
            m.ocupada = False
        s.detras(hace)
        return 201, {"action": {"id": 8, "status": "in-progress", "type": que, "started_at": "2026-12-31T00:00:00Z", "completed_at": None, "resource_id": int(m.id), "resource_type": "droplet", "region_slug": "ams3"}}


class Vultr(Empresa):
    """docs.vultr.com, API v2: create-instance, get-instance, halt-instances, start-instance, delete-instance."""
    nombre, tope = "vultr", 65535

    def falla(s, codigo, por): return Mal(codigo, {"error": por, "status": codigo})
    def no_esta(s): return s.falla(404, "Invalid instance.")

    def ficha(s, m):
        ya = m.estado != "pending"
        return {"instance": {"id": m.id, "os": "Ubuntu 24.04 LTS x64", "ram": 1024, "disk": 25, "main_ip": m.ip if ya else "0.0.0.0", "vcpu_count": 1, "region": "ams", "plan": "vc2-1c-1gb", "status": "active" if ya else "pending",
                             "power_status": "running" if m.estado == "running" else "stopped", "server_status": "ok" if ya else "none", "label": m.nombre, "hostname": m.nombre, "os_id": 2284, "tags": ["red"], "features": []}}

    def atiende(s, metodo, camino, c):
        if (metodo, camino) == ("GET", "/v2/plans"):
            return 200, {"plans": [{"id": "vc2-1c-1gb", "vcpu_count": 1, "ram": 1024, "disk": 25, "bandwidth": 1024, "monthly_cost": 5, "type": "vc2", "locations": ["ams"]},
                                   {"id": "vc2-1c-2gb", "vcpu_count": 1, "ram": 2048, "disk": 55, "bandwidth": 2048, "monthly_cost": 10, "type": "vc2", "locations": ["ams"]}], "meta": {"total": 2, "links": {"next": "", "prev": ""}}}
        if (metodo, camino) == ("POST", "/v2/instances"):
            if (c.get("region"), c.get("plan"), c.get("os_id")) != ("ams", "vc2-1c-1gb", 2284):
                raise s.falla(400, "no es la máquina de la prueba")
            u = base64.b64decode(c.get("user_data", ""), validate=True)
            i = secrets.token_hex(16)
            m = s.nueva(c.get("label", ""), u, "-".join((i[:8], i[8:12], i[12:16], i[16:20], i[20:])))
            m.estado = "pending"

            def nace():
                time.sleep(3)
                m.encender()
                m.estado = "running"
            s.detras(nace)
            return 202, s.ficha(m)
        if (metodo, camino) == ("POST", "/v2/instances/halt"):
            for i in c["instance_ids"]:
                m = s.de(i)

                def apaga(m=m):
                    m.apagar(False)
                    m.estado = "stopped"
                s.detras(apaga)
            return 204, None
        if not (x := re.fullmatch(r"/v2/instances/([0-9a-f-]{36})(/start)?", camino)):
            raise s.no_esta()
        m = s.de(x[1])
        if metodo == "GET" and not x[2]:
            return 200, s.ficha(m)
        if metodo == "DELETE" and not x[2]:
            del s.maquinas[x[1]]
            m.borrar()
            return 204, None
        if metodo == "PATCH" and not x[2]:  # update-instance: cambiar de plan. Visto de verdad el 31-12-2026: tarda unos segundos en pararla y vuelve sola
            if c.get("plan") != "vc2-1c-2gb":
                raise s.falla(400, "Invalid plan.")
            s.detras(lambda: (time.sleep(5), m.crecer(55, 2048)))
            return 202, s.ficha(m)
        if m.apagada.is_set():
            m.encender()
        m.estado = "running"
        return 204, None


# --- Los sitios de internet que aquí son de mentira ---

class Sitio:
    def __init__(s, d, bare, publicadas, anvil, pebble):
        s.d, s.bare, s.publicadas, s.anvil, s.pebble, s.nacidas, s.fichas = d, bare, publicadas, anvil, pebble, [], {}
        s.empresas = {"api.linode.com": Linode(s), "api.digitalocean.com": DigitalOcean(s), "api.vultr.com": Vultr(s)}
        s.registro, s.atascadas = open(d / "sitios.log", "a", buffering=1), set()
        threading.Thread(target=s.atasco, daemon=True).start()

    def atasco(s):
        """El almacén de paquetes atascado: dice que manda cien megas y va dando un byte de vez en cuando. Visto de verdad el 31-12-2026: una máquina llevaba siete minutos así sin acabar de nacer."""
        def gotea(c):
            try:
                c.recv(1 << 16)
                c.sendall(b"HTTP/1.1 200 OK\r\nContent-Length: 100000000\r\n\r\n")
                while True:
                    c.sendall(b"x")
                    time.sleep(5)
            except OSError:
                c.close()
        l = socket.create_server((SITIO, 80), backlog=64)
        while True:
            threading.Thread(target=gotea, args=(l.accept()[0],), daemon=True).start()

    def quien(s, ip):
        """De qué máquina viene una petición al servicio de datos: por el cable por el que llega."""
        x = re.search(r" dev (vm\d+)", corre("ip", "neigh", "show", ip))
        return next((m for m in s.nacidas if x and m.tap == x[1]), None)


def manejador(sitio, seguro):
    class M(BaseHTTPRequestHandler):
        protocol_version, timeout = "HTTP/1.1", 120

        def log_message(s, *a): pass

        def da(s, codigo, b=b"", tipo="application/json", mas=()):
            if not isinstance(b, bytes):
                b = json.dumps(b).encode()
            s.send_response(codigo)
            for k, v in mas:
                s.send_header(k, v)
            if tipo:
                s.send_header("Content-Type", tipo)
            if codigo != 204:
                s.send_header("Content-Length", str(len(b)))
            s.end_headers()
            if s.command != "HEAD" and codigo != 204:
                s.wfile.write(b)

        def atiende(s):
            cuerpo = s.rfile.read(int(s.headers.get("Content-Length") or 0))
            host, camino = (s.headers.get("Host") or "").split(":")[0].lower(), s.path.split("?")[0]
            if host not in RPC:
                sitio.registro.write(f"{time.time() - t0:7.1f} {s.client_address[0]} {s.command} {host}{camino} {len(cuerpo)}\n")
            try:
                if not seguro:
                    return s.datos(camino)
                if host in sitio.empresas:
                    codigo, r = sitio.empresas[host].atiende(s.command, camino, json.loads(cuerpo or b"{}"))
                    return s.da(codigo, b"" if r is None else r)
                if host in RPC:
                    return s.pasa(http.client.HTTPConnection("127.0.0.1", sitio.anvil, timeout=60), "/", cuerpo)
                if host == ACME:
                    return s.pasa(http.client.HTTPSConnection("127.0.0.1", sitio.pebble, timeout=60, context=ssl._create_unverified_context()), {"/directory": "/dir"}.get(camino, s.path), cuerpo)
                if host == "raw.githubusercontent.com":
                    _, _, _, rama, ruta = camino.split("/", 4)
                    x = subprocess.run(["git", "-C", str(sitio.bare), "show", f"{rama}:{ruta}"], capture_output=True)
                    return s.da(200, x.stdout, "text/plain; charset=utf-8") if x.returncode == 0 else s.da(404, b"404: Not Found", "text/plain")
                if host == "github.com" and (x := re.fullmatch(r"/[^/]+/[^/]+/releases/download/([^/]+/[^/]+)", camino)) and (sitio.publicadas / x[1]).is_file():
                    return s.da(200, (sitio.publicadas / x[1]).read_bytes(), "application/octet-stream")
                return s.da(404, b"{}")
            except Mal as e:
                sitio.registro.write(f"        se niega: {e.codigo} {json.dumps(e.cuerpo)}\n")
                return s.da(e.codigo, e.cuerpo)

        def pasa(s, c, ruta, cuerpo):
            c.request(s.command, ruta, cuerpo, {k: v for k, v in s.headers.items() if k.lower() in ("host", "content-type", "user-agent", "accept")})
            r = c.getresponse()
            b = r.read()
            s.da(r.status, b, None, [(k, v) for k, v in r.getheaders() if k.lower() not in ("content-length", "transfer-encoding", "connection", "date", "server")])
            c.close()

        def datos(s, camino):
            """El servicio de datos de cada empresa, como lo lee cloud-init (cloudinit/sources/DataSourceAkamai.py, DataSourceDigitalOcean.py y DataSourceVultr.py)."""
            m = sitio.quien(s.client_address[0])
            if m is None:
                return s.da(404, b"{}")
            if m.empresa == "linode":
                if (s.command, camino) == ("PUT", "/v1/token"):
                    sitio.fichas[m.id] = secrets.token_hex(32)
                    return s.da(200, sitio.fichas[m.id].encode(), "text/plain")
                if s.headers.get("Metadata-Token") != sitio.fichas.get(m.id):
                    return s.da(401, {"errors": [{"reason": "Invalid Token"}]})
                if camino == "/v1/instance":
                    return s.da(200, {"id": int(m.id), "label": m.nombre, "region": "se-sto", "type": "g6-nanode-1", "specs": {"vcpus": 1, "disk": 25600, "memory": 1024, "transfer": 1000, "gpus": 0}, "tags": ["red"], "image": {"id": "linode/ubuntu24.04", "label": "Ubuntu 24.04 LTS"}})
                if camino == "/v1/user-data":
                    return s.da(200, base64.b64encode(m.primer_arranque), "text/plain")
            if m.empresa == "digitalocean" and camino == "/metadata/v1.json":
                return s.da(200, {"droplet_id": int(m.id), "hostname": m.nombre, "user_data": m.primer_arranque.decode(), "vendor_data": "#cloud-config\n{}\n", "public_keys": [], "region": "ams3", "features": {"dhcp_enabled": False},
                                  "interfaces": {"public": [{"ipv4": {"ip_address": m.ip, "netmask": "255.255.255.0", "gateway": m.puerta}, "anchor_ipv4": {"ip_address": "10.18.0.9", "netmask": "255.255.0.0", "gateway": "10.18.0.1"}, "mac": m.mac, "type": "public"}]},
                                  "dns": {"nameservers": [m.puerta]}})
            if m.empresa == "ovh" and camino.startswith("/ovh/"):  # un Ubuntu recién comprado, sin nada nuestro: solo deja entrar a su dueña
                quien = "#cloud-config\nssh_authorized_keys: [" + json.dumps((sitio.d / "duena.pub").read_text().strip()) + "]\n"
                return s.da(200, {"meta-data": f"instance-id: {m.id}\nlocal-hostname: ns31\n", "user-data": quien}.get(camino.split("/")[-1], "").encode(), "text/plain")
            if m.empresa == "vultr" and camino == "/v1.json":
                return s.da(200, {"instance-v2-id": m.id, "instanceid": m.id, "hostname": m.nombre, "region": {"regioncode": "AMS", "countrycode": "NL"}, "public-keys": [], "user-data": m.primer_arranque.decode(), "vendor-data": "#cloud-config\n{}\n",
                                  "cloud_interfaces": {"version": 1, "config": [{"type": "nameserver", "address": [m.puerta]}, {"type": "physical", "mac_address": m.mac, "accept-ra": 1, "subnets": [{"type": "dhcp", "control": "auto"}]}]}})
            return s.da(404, b"{}")

        do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = do_HEAD = atiende
    return M


class Servidor(ThreadingHTTPServer):
    daemon_threads, request_queue_size, contexto = True, 256, None

    def finish_request(s, c, de):
        if s.contexto:  # el saludo cifrado, en el hilo de cada visita: si no, una lenta pararía a las demás
            c.settimeout(20)
            c = s.contexto.wrap_socket(c, server_side=True)
        s.RequestHandlerClass(c, de, s)

    def handle_error(s, *a): pass  # quien preguntaba se ha ido


def autoridad(d):
    """Una autoridad inventada y el certificado de todos los sitios de mentira."""
    k = ("-newkey", "rsa:2048", "-nodes", "-days", "3")
    corre("openssl", "req", "-x509", *k, "-keyout", d / "ca.key", "-out", d / "ca.crt", "-subj", "/CN=Autoridad de la prueba", "-addext", "keyUsage=critical,keyCertSign,cRLSign")
    corre("openssl", "req", "-x509", *k, "-keyout", d / "sitio.key", "-out", d / "sitio.crt", "-subj", "/CN=Sitios de la prueba", "-CA", d / "ca.crt", "-CAkey", d / "ca.key", "-addext", "basicConstraints=critical,CA:FALSE",
          "-addext", "extendedKeyUsage=serverAuth", "-addext", "subjectAltName=" + ",".join("DNS:" + x for x in NOMBRES))


def puertos_abiertos(ip, puertos=range(1, 65536), juntos=1500, plazo=1.5):
    """Los puertos que contestan desde fuera, de uno en uno: todos los que hay."""
    import asyncio

    async def uno(p, s):
        async with s:
            try:
                _, w = await asyncio.wait_for(asyncio.open_connection(ip, p), plazo)
                w.close()
                return p, "abierto"
            except ConnectionRefusedError:
                return p, "cerrado"  # contesta que no: el cortafuegos la deja pasar
            except (OSError, asyncio.TimeoutError):
                return p, ""

    async def todos():
        s = asyncio.Semaphore(juntos)
        return [x for x in await asyncio.gather(*(uno(p, s) for p in puertos)) if x[1]]
    import resource
    resource.setrlimit(resource.RLIMIT_NOFILE, (65536, max(65536, resource.getrlimit(resource.RLIMIT_NOFILE)[1])))
    return asyncio.run(todos())


class Vigia:
    """Pregunta cada segundo a cada máquina, desde fuera y por su nombre, si contesta. Apunta cuándo empieza y cuándo deja de hacerlo."""

    def __init__(s, sitio):
        s.sitio, s.cambios = sitio, {}
        threading.Thread(target=s.corre, daemon=True).start()

    def corre(s):
        vistas = {}
        while True:
            for m in list(s.sitio.nacidas):
                if m.id not in vistas:
                    vistas[m.id] = 1
                    s.cambios[m.id] = []
                    threading.Thread(target=s.una, args=(m,), daemon=True).start()
            time.sleep(.5)

    def una(s, m):
        va, u = False, f"https://{m.ip.replace('.', '-')}.sslip.io/v1/salud"
        while True:
            try:
                with urllib.request.urlopen(u, timeout=3) as r:
                    ok = r.read(10) == b"ok"
            except (OSError, http.client.HTTPException):
                ok = False
            if ok != va:
                va = ok
                s.cambios[m.id].append((time.time(), ok))
            time.sleep(1)

    def tras(s, m, t):
        """Segundos desde t hasta que contesta."""
        return next((round(x - t, 1) for x, ok in s.cambios.get(m.id, []) if ok and x > t), None)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--dir", required=True, type=pathlib.Path)
    ap.add_argument("--solo", default="", help="solo este servidor (a, b o c), hasta que se reinicia y vuelve")
    ap.add_argument("--sin-c", type=int, default=0, help="ya en la red, borra el servidor c y mira durante estos minutos que los otros dos no se caen ni una vez")
    ap.add_argument("--lleno", action="store_true", help="ya en la red, llena desde dentro el disco de c y la memoria de b: qué les pasa, qué dice «mirar», si los demás siguen y si vuelven solos")
    ap.add_argument("--a", default="ovh", choices=["ovh", "digitalocean", "vultr"], help="en qué empresa está el servidor a; en OVH, como el de verdad, se compra a mano y se le pega una línea")
    ap.add_argument("--quita", default="", help="quita del primer arranque las líneas que tengan esto: para ver que la prueba falla sin ellas")
    a = ap.parse_args()
    if os.environ.get("DESECHABLE") != "si" or os.geteuid():
        sys.exit("Esto cambia la máquina entera. Solo en una desechable, como administrador y con DESECHABLE=si.")
    p = Prueba(a)
    try:
        return p.todo()
    finally:
        p.cerrar()


class Prueba:
    def __init__(s, a):
        s.a, s.d = a, a.dir.resolve()
        s.d.mkdir(parents=True, exist_ok=True)
        s.red, s.S, s.A = pathlib.Path(os.environ["RED"]).resolve(), s.d / "secretos", s.d / "codigo"
        s.procesos, s.al_leer = [], None

    def lanza(s, nombre, *o, **k):
        s.procesos.append(subprocess.Popen([str(x) for x in o], stdout=open(s.d / f"{nombre}.log", "ab"), stderr=subprocess.STDOUT, **k))

    def ensayo(s, *o, plazo=2400, vale=(0,)):
        """Las órdenes de REDES-DE-PRUEBA.md, tal como están escritas allí."""
        t, sale = time.time(), []
        p = subprocess.Popen([sys.executable, "despliegue/ensayo.py", *map(str, o)], cwd=s.A, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=os.environ | {"RED_SECRETOS": str(s.S), "RED": str(s.red)})
        corta = threading.Timer(plazo, p.kill)
        corta.start()
        for l in p.stdout:  # según se va escribiendo, como lo lee una persona
            sale.append(l)
            if s.al_leer and s.al_leer[0] in l:
                threading.Thread(target=s.al_leer[1], daemon=True).start()
        r = subprocess.CompletedProcess(o, p.wait(), "".join(sale), "")
        corta.cancel()
        with open(s.d / "ordenes.txt", "a") as f:
            f.write(f"\n$ python3 despliegue/ensayo.py {' '.join(map(str, o))}    ({time.time() - t:.0f} s, sale {r.returncode})\n{r.stdout}{r.stderr}")
        di(f"ensayo.py {' '.join(map(str, o))}: {time.time() - t:.0f} s, sale {r.returncode}")
        return r.returncode in vale, r.stdout + r.stderr

    def preparar(s):
        d = s.d
        autoridad(d)
        # La red: un cable para cada máquina, y salida a internet con la dirección de esta. Nada sale con las direcciones inventadas.
        fuera = re.search(r"default via \S+ dev (\S+)", corre("ip", "route"))[1]
        for o in (["ip", "link", "add", "sitios", "type", "dummy"], ["ip", "addr", "add", SITIO + "/32", "dev", "sitios"], ["ip", "addr", "add", DATOS + "/32", "dev", "sitios"], ["ip", "link", "set", "sitios", "up"],
                  ["sysctl", "-qw", "net.ipv4.ip_forward=1"], ["iptables", "-I", "FORWARD", "1", "-i", "vm+", "-j", "ACCEPT"], ["iptables", "-I", "FORWARD", "1", "-o", "vm+", "-j", "ACCEPT"],
                  ["iptables", "-t", "nat", "-A", "POSTROUTING", "-s", "11.0.0.0/8", "-o", fuera, "-j", "MASQUERADE"]):
            corre(*o)
        with open("/etc/hosts", "a") as f:
            f.write("".join(f"{SITIO} {x} {MARCA}\n" for x in NOMBRES))
        # Los certificados de los servidores: pebble, que los da comprobando el nombre por el puerto 80, como Let's Encrypt.
        (d / "pebble.json").write_text(json.dumps({"pebble": {"listenAddress": "127.0.0.1:14000", "managementListenAddress": "127.0.0.1:15000", "certificate": str(d / "sitio.crt"), "privateKey": str(d / "sitio.key"), "httpPort": 80, "tlsPort": 443,
                                                              "ocspResponderURL": "", "externalAccountBindingRequired": False, "retryAfter": {"authz": 3, "order": 5}, "profiles": {"default": {"description": "90 días", "validityPeriod": 7776000}, "shortlived": {"description": "6 días", "validityPeriod": 518400}}}}))
        s.lanza("pebble", os.environ["PEBBLE"], "-config", d / "pebble.json", env=os.environ | {"PEBBLE_VA_NOSLEEP": "1", "PEBBLE_WFE_NONCEREJECT": "0"})
        s.lanza("anvil", ANVIL, "--port", 8545, "--chain-id", 42161, "--block-time", 1, "--silent", "--base-fee", 20_000_000, "--disable-min-priority-fee")
        nadie = ssl._create_unverified_context()
        raiz = espera(lambda: urllib.request.urlopen("https://127.0.0.1:15000/roots/0", timeout=3, context=nadie).read().decode(), 30) or sys.exit("pebble no arranca: " + (d / "pebble.log").read_text()[-900:])
        autoridades = [(d / "ca.crt").read_text(), raiz]
        for n, x in enumerate(autoridades):
            pathlib.Path(f"/usr/local/share/ca-certificates/prueba-virtuales-{n}.crt").write_text(x)
        corre("update-ca-certificates")
        # El código, en una copia cuyo «origin» es un repositorio de aquí: ensayo.py publica en él sus órdenes, y de él las leen los servidores.
        corre("git", "config", "--global", "--add", "safe.directory", "*")
        bare = d / "github.com/ejemplo/red.git"
        corre("git", "init", "-q", "--bare", bare)
        corre("git", "clone", "-q", RAIZ, s.A)
        corre("git", "-C", s.A, "remote", "set-url", "origin", bare)
        if s.a.quita:
            f = s.A / "despliegue/nube.sh.tmpl"
            quedan = [l for l in f.read_text().splitlines(True) if s.a.quita not in l]
            di(f"OJO: quito del primer arranque {len(f.read_text().splitlines()) - len(quedan)} líneas con «{s.a.quita}»")
            f.write_text("".join(quedan))
        # La versión candidata, publicada en una página de GitHub de mentira.
        v = d / "publicadas/v0.1.0-rc1"
        v.mkdir(parents=True)
        with tarfile.open(v / "red-0.1.0-rc1-linux-x64.tar.gz", "w:gz", compresslevel=1) as t:
            t.add(s.red, "red-0.1.0-rc1-linux-x64/red")
        (v / "SHA256SUMS").write_text(f"{hashlib.sha256((v / 'red-0.1.0-rc1-linux-x64.tar.gz').read_bytes()).hexdigest()}  red-0.1.0-rc1-linux-x64.tar.gz\n")
        s.sitio = Sitio(d, bare, d / "publicadas", 8545, 14000)
        x = Servidor((SITIO, 443), manejador(s.sitio, True))
        x.contexto = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        x.contexto.load_cert_chain(d / "sitio.crt", d / "sitio.key")
        for y in (x, Servidor((DATOS, 80), manejador(s.sitio, False))):
            threading.Thread(target=y.serve_forever, daemon=True).start()
        di("los sitios de mentira contestan; preparo la imagen de Ubuntu")
        suma = preparar_imagen(d, autoridades)
        di(f"imagen oficial de Ubuntu 24.04, sha256 {suma}")
        s.vigia = Vigia(s.sitio)

    def conf(s, **cambios):
        f = s.A / "despliegue/servidores.json"
        c = json.loads(f.read_text()) | cambios
        f.write_text(json.dumps(c, indent=1, ensure_ascii=False) + "\n")
        return c

    def viva(s, i):
        e = json.loads((s.S / "servidores.json").read_text())
        return next(m for m in reversed(s.sitio.nacidas) if m.id == str(e[i]["id"]))

    def todo(s):
        s.preparar()
        c = s.conf()
        # «a» es una máquina con 64 GB que se compra a mano en OVH. Aquí es una pequeña más y no lleva la IA: no cabe.
        c["servidores"]["a"] |= {"contesta": False, "arbitro": False} | {"ovh": {}, "digitalocean": {"empresa": "digitalocean", "region": "ams3", "plan": "s-1vcpu-1gb", "imagen": "ubuntu-24-04-x64"},
                                                                         "vultr": {"empresa": "vultr", "region": "ams", "plan": "vc2-1c-1gb", "imagen": 2284}}[s.a.a]
        if s.a.solo:
            c["servidores"] = {s.a.solo: c["servidores"][s.a.solo]}
        corre(s.red, "cartera", "crear", "--datos", s.d / "copia", "--sin-contrasena")
        codigo = re.search(r"(?:[0-9A-Z]{4}-){13}[0-9A-Z]{4}", corre(s.red, "cartera", "codigo-copia", "--datos", s.d / "copia"))[0]
        c = s.conf(servidores=c["servidores"], codigo_copia=codigo, llaves={"publicas": {}, "solo_hasta": 0}, programa={"url": "", "sha256": ""}, ordenes=[])
        for o in (["claves"], ["version", "v0.1.0-rc1"]):
            if not paso(f"ensayo.py {' '.join(o)}", *s.ensayo(*o)):
                return s.fin()
        s.cortada, s.atascada = ("c", "b") if not s.a.solo else (s.a.solo, "")
        s.sitio.atascadas = {"red-" + s.atascada}
        corta = s.corte("red-" + s.cortada)
        if "a" in c["servidores"] and s.a.a == "ovh" and not s.comprar_a_mano("a"):
            return s.fin()
        ok, dice = s.ensayo("encender", plazo=600)
        if not paso("ensayo.py encender", ok, dice):
            return s.fin()
        corta.join(120)
        s.cuenta_nacer()
        if s.atascada:
            m = s.viva(s.atascada)
            paso(f"{s.atascada}: nace igual con el almacén de paquetes de Ubuntu atascado", s.vigia.tras(m, m.encendida) < 90 and "red-paquetes" in m.mira("systemctl list-units --state=activating --no-legend"), m.mira("systemctl status red-paquetes --no-pager; tail -5 /var/log/red-alta.log"))
            m.atascar("-D")
        t = time.time()
        if "a" in c["servidores"] and s.a.a == "ovh":  # la dueña está atenta a lo que escribe el guion, y pulsa el botón de la página de OVH cuando se lo pide
            m = s.viva("a")
            s.al_leer = ("Pulsa ahora «Reiniciar»", lambda: (time.sleep(3), m.apagar(True), m.encender()))
        ok, dice = s.ensayo("reiniciar")
        if not paso("ensayo.py reiniciar: se apagan del todo, se encienden y vuelven solos", ok, dice):
            return s.fin()
        for i in c["servidores"]:
            m = s.viva(i)
            print(f"        {i} ({m.empresa}): contesta a los {s.vigia.tras(m, m.encendida)} s de volver a encenderse", flush=True)
        if s.a.lleno:  # lo demás ya lo miran las otras pasadas
            s.lleno_y_agrandado(s.a.solo) if s.a.solo else s.en_la_red(c)
            return s.fin()
        s.por_dentro(list(c["servidores"]))
        s.cortafuegos(list(c["servidores"]))
        # Si no hay forma de bajar los paquetes, se insiste solo hasta que se pueda. Aquí, cada 5 segundos en vez de cada 5 minutos.
        m = s.viva(next(iter(c["servidores"])))
        m.mira("mkdir -p /run/systemd/system/red-paquetes.service.d; printf '[Service]\\nRestartSec=5\\n' > /run/systemd/system/red-paquetes.service.d/x.conf; cp -p /opt/red/paquetes.sh /root/bueno.sh; printf '#!/bin/bash\\nexit 1\\n' > /opt/red/paquetes.sh; systemctl daemon-reload; systemctl start --no-block red-paquetes")
        time.sleep(8)
        antes = m.mira("systemctl show red-paquetes -p ActiveState -p NRestarts --value | tr '\\n' ' '; cp -p /root/bueno.sh /opt/red/paquetes.sh")
        paso(f"{m.nombre}: si no puede bajar los paquetes, insiste solo hasta que puede", "activating" in antes and espera(lambda: set(m.mira("systemctl show red-paquetes -p Result -p ActiveState --value | tr '\\n' ' '").split()) == {"success", "inactive"}, 60, 3), antes + m.mira("systemctl status red-paquetes --no-pager; tail -4 /opt/red/paquetes.sh"))
        # Y si la lista de Ubuntu llegó dañada, se tira y se baja otra vez. Pedirla de nuevo no basta: cree que ya la tiene. Pasó de verdad, en GitHub, el 1-1-2027.
        m.mira("dpkg -r --force-depends libgomp1; F=$(ls /var/lib/apt/lists/*updates_universe_binary-amd64_Packages | head -1); L=$(grep -n -m1 '^Depends: .*(>=' $F | cut -d: -f1); sed -i \"${L}s/(>=.*/(>= /\" $F; rm -f /var/cache/apt/*.bin")
        rota = m.mira("apt-cache policy >/dev/null 2>&1 && echo entera || echo rota; systemctl start --no-block red-paquetes").strip()
        paso(f"{m.nombre}: con la lista de paquetes dañada, la tira, la baja otra vez y los pone", rota == "rota" and espera(lambda: m.mira("dpkg -s libgomp1 | grep -c 'ok installed'").strip() == "1", 300, 5), rota + "\n" + m.mira("journalctl -u red-paquetes --no-pager | tail -12"))
        if not s.a.solo:
            s.en_la_red(c)
        return s.fin()

    def nube(s, *o):
        r = subprocess.run([sys.executable, "despliegue/nube.py", *o], cwd=s.A, text=True, capture_output=True, env=os.environ | {"RED_SECRETOS": str(s.S), "RED": str(s.red)})
        return r.returncode == 0, r.stdout + r.stderr

    def comprar_a_mano(s, i):
        """REDES-DE-PRUEBA.md, «Con un servidor de OVH»: quien despliega saca una línea; la dueña compra la máquina, entra en ella, pega la línea y espera a leer HECHO; y se apunta la dirección."""
        ok, dice = s.nube("crear", i)
        linea = next((l for l in dice.splitlines() if l.startswith("echo ")), "")
        if not paso(f"nube.py crear {i}: da la línea que hay que pegar, de {len(linea)} letras", ok and linea, dice):
            return False
        corre("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", s.d / "duena")
        m = Maquina(s.sitio, "ovh", "red-" + i, "red-" + i, linea.encode())
        s.sitio.nacidas.append(m)
        m.estado = "running"
        m.encender()
        ssh = ["ssh", "-tt", "-i", str(s.d / "duena"), "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "LogLevel=ERROR", "-o", "ConnectTimeout=5", "ubuntu@" + m.ip]
        if not paso(f"{i}: la dueña entra en su máquina recién comprada", espera(lambda: subprocess.run([*ssh, "true"], capture_output=True, stdin=subprocess.DEVNULL).returncode == 0, 180, 3)):
            return False
        t, dentro = time.time(), subprocess.Popen(ssh, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        visto = bytearray()
        threading.Thread(target=lambda: [visto.extend(b) for b in iter(lambda: dentro.stdout.read1(4096), b"")], daemon=True).start()
        espera(lambda: b"$ " in visto, 30)
        desde = len(visto)
        dentro.stdin.write(linea.encode() + b"\n")
        dentro.stdin.flush()
        sale = lambda: re.search(rb"\n(HECHO|NO HA SALIDO BIEN)", bytes(visto[desde:]))
        espera(sale, 300)
        ok = paso(f"{i}: pega la línea y lee HECHO", sale() and sale()[1] == b"HECHO", visto[-1500:].decode(errors="replace"))
        di(f"{i}: desde que la pega hasta que lee HECHO pasan {time.time() - t:.0f} s")
        dentro.kill()
        paso(f"{i}: después ya no se puede entrar", subprocess.run([*ssh, "true"], capture_output=True, stdin=subprocess.DEVNULL).returncode != 0)
        return ok and paso(f"nube.py ip {i} DIRECCIÓN", *s.nube("ip", i, m.ip))

    def corte(s, nombre):
        """En cuanto una máquina contesta por primera vez se le corta la luz. Al volver tiene que ser la misma: lo que no estuviera ya en el disco se habrá perdido."""
        def hace():
            m = espera(lambda: next((m for m in s.sitio.nacidas if m.nombre == nombre), None), 60)
            if not m or not espera(lambda: s.vigia.cambios.get(m.id), 400, .2):
                return paso(f"{nombre}: contesta para poder cortarle la luz", False)
            t = time.time()
            m.apagar(False)
            time.sleep(1)
            m.encender()
            vuelve = espera(lambda: s.vigia.tras(m, m.encendida), 120)
            vacios = m.mira("find /etc/red /opt/red /etc/nftables.conf /etc/systemd/system/red.service /etc/systemd/system/red-cuidador.service /etc/sysctl.d/90-red.conf /etc/fstab -type f -size 0; nft list ruleset | grep -c 'policy drop'; systemctl is-enabled red.service red-cuidador.service nftables.service") if vuelve else ""
            paso(f"{nombre}: con un corte de luz {t - s.vigia.cambios[m.id][0][0]:.1f} s después de contestar por primera vez, vuelve entera y con su cortafuegos", vuelve and vacios.split() == ["1", "enabled", "enabled", "enabled"], f"vuelve: {vuelve}\n{vacios}")
        h = threading.Thread(target=hace, daemon=True)
        h.start()
        return h

    def en_la_red(s, c):
        """Los pasos 5 y 6 de REDES-DE-PRUEBA.md: la copia de las llaves, el dinero de las comisiones, los contratos y la orden firmada."""
        rpc = lambda m, *p: json.load(urllib.request.urlopen(urllib.request.Request("http://127.0.0.1:8545", json.dumps({"jsonrpc": "2.0", "id": 1, "method": m, "params": p}).encode(), {"Content-Type": "application/json"}), timeout=20))["result"]
        ok, dice = s.ensayo("copia-llaves")
        paso("ensayo.py copia-llaves: los nueve puestos, cerrados para la dueña", ok, dice)
        palabras = re.findall(r"^\s*\d+\.\s+([a-z]+)\s*$", corre(s.red, "cartera", "exportar", "--datos", s.d / "copia", "--si"), re.M)
        cop = next((s.S / "despliegue").glob("copia-llaves-*.json"), "no-hay")
        dice = corre(s.red, "silla", "copia", "probar", cop, entra=" ".join(palabras) + "\n", vale=(0, 1, 2))
        paso("sus 12 palabras abren las nueve llaves", "abren las llaves de los nueve puestos" in dice, dice)
        # El dinero es de mentira: la cartera que paga se rellena en la cadena de aquí.
        amiga = re.search(r"donde se cobra: +(0x[0-9a-fA-F]{40})", corre(s.red, "cartera", "crear", "--datos", s.d / "amiga", "--sin-contrasena"))[1]
        s.conf(cuentas_admitidas=[amiga])
        clave = secrets.token_hex(32)
        (s.S / "desplegador").write_text(clave + "\n")
        (s.S / "desplegador").chmod(0o600)
        rpc("anvil_setBalance", corre(pathlib.Path(ANVIL).with_name("cast"), "wallet", "address", "--private-key", "0x" + clave).strip(), hex(10**18))
        for o in (["comisiones", "ensayo-cerrado", "--si"], ["contratos", "ensayo-cerrado", "--si"], ["orden"]):
            ok, dice = s.ensayo(*o)
            if not paso(f"ensayo.py {' '.join(o)}", ok, dice):
                return
        for x in json.loads((s.S / "despliegue/altas.json").read_text()).values():  # la cadena de mentira cobra más que la de verdad: que no se queden sin saldo
            rpc("anvil_setBalance", x["publicas"]["servicio"], hex(10**17))
        s.mira_el_conjunto("los tres están en la red y los nueve puestos contestan")
        if s.a.lleno:
            return s.lo_peor()
        s.parches("a")
        if s.a.sin_c:
            r = subprocess.run([sys.executable, "despliegue/nube.py", "borrar", "c"], cwd=s.A, text=True, capture_output=True, env=os.environ | {"RED_SECRETOS": str(s.S), "RED": str(s.red)})
            di(f"c, borrado: {r.stdout.strip()}{r.stderr.strip()}")
            fin = time.time() + 60 * s.a.sin_c
            while time.time() < fin:
                time.sleep(60)
                for i in "ab":
                    dice = s.viva(i).mira("systemctl show red.service -p NRestarts -p MemoryCurrent -p MemoryPeak --value | tr '\\n' ' '; free -m | awk '/Mem/{print \"libre\", $7}'").strip()
                    di(f"{i}: {dice}")
            for i in "ab":
                dice = s.viva(i).mira("systemctl show red.service -p NRestarts --value; journalctl -u red --no-pager -o short | grep -B40 -A3 -E 'Main process exited|Failed with|panic|Stopping|Consumed' | tail -150")
                (s.d / f"caidas-{i}.txt").write_text(dice)
                paso(f"{i}: con un servidor perdido, no se cae ni una vez en {s.a.sin_c} minutos", dice.startswith("0\n"), dice[-6000:])
            return
        time.sleep(180)  # que trabajen un rato: dos o tres días de los de esta prueba
        for i in c["servidores"]:
            m = s.viva(i)
            dice = m.mira("""echo "disco $(df -m --output=used,avail / | tail -1)"; free -m | sed -n 2,3p; for u in red.service red-cuidador.service; do echo "$u $(systemctl show $u -p NRestarts -p MemoryCurrent -p MemoryPeak --value | tr '\\n' ' ')"; done
ps -C red -o rss=,etimes=,args= | cut -c1-90; du -sm /var/lib/red /opt/red /var/log /var/cache/apt /var/lib/apt /snap /usr 2>/dev/null | tr '\\n' ' '; echo; echo "sin memoria: $(journalctl -k --no-pager | grep -ciE 'out of memory|oom-kill')"; journalctl -u red --no-pager -o cat | grep -E 'level=(ERROR|WARN)|panic' | cut -c1-260 | sort | uniq -c | sort -rn | head -12""")
            (s.d / f"en-la-red-{i}.txt").write_text(dice)
            print(f"        {i}, en la red:\n          " + dice.replace("\n", "\n          "), flush=True)
            paso(f"{i}: en la red, nada se cierra por falta de memoria", "sin memoria: 0" in dice, dice)
        t = time.time()
        r = subprocess.run([sys.executable, "despliegue/nube.py", "reiniciar", "b"], cwd=s.A, text=True, capture_output=True, env=os.environ | {"RED_SECRETOS": str(s.S), "RED": str(s.red)})
        paso("uno de los tres se reinicia ya en la red y vuelve", r.returncode == 0, r.stdout + r.stderr)
        print(f"        b: {time.time() - t:.0f} s entre pedirlo y que vuelva a contestar", flush=True)
        s.mira_el_conjunto("y sigue con sus puestos")

    LLENA = "dd if=/dev/zero of=/lleno.2 bs=1M status=none; dd if=/dev/zero of=/lleno.3 bs=4k status=none; sync; df -k / | tail -1"
    CRECER = "df -m / | tail -1; cloud-init status --long; grep -iE 'growpart|resizefs|No space' /var/log/cloud-init.log | tail -25; journalctl -b --no-pager -u red-crece -u cloud-init -u cloud-init-local | tail -30; lsblk"

    @staticmethod
    def traga(deja, protegido):
        """Un programa que se queda la memoria y no la suelta mientras se cumpla «deja». Protegido, el sistema no lo puede cerrar para hacer sitio."""
        return f"""systemctl stop traga; systemctl reset-failed traga; cat > /root/traga.py <<'P'
import ctypes, time
ctypes.CDLL("libc.so.6").mlockall(3)
x, dice = [], lambda q: next(int(l.split()[1]) >> 10 for l in open("/proc/meminfo") if l.startswith(q))
while True:
    if {deja}: x.append(bytearray(b"\x5a") * (4 << 20))
    else: time.sleep(.2)
P
systemd-run --unit=traga -p OOMScoreAdjust={-1000 if protegido else 0} -p LimitMEMLOCK=infinity python3 /root/traga.py; sleep 15; free -m | sed -n 2,3p"""

    def colgado(s, m):
        """Lo peor que hay: un programa que el sistema no puede cerrar se queda casi toda la memoria. El sistema se cuelga entero y, visto el 31-12-2026, sin «kernel.panic» no volvía nunca."""
        megas = int(m.mira("awk '/MemTotal/{print int($2/1024)}' /proc/meminfo"))
        t = time.time()
        m.una_mirada(s.traga(f"4 * len(x) < {megas - 150}", True), 30)  # una sola vez: después de reiniciarse ya no está
        vuelve = espera(lambda: [ok for x, ok in s.vigia.cambios[m.id] if x > t][-2:] == [False, True], 420)
        fin = m.registro.read_text(errors="replace")
        paso(f"{m.nombre}: colgado del todo por falta de memoria, se reinicia solo y vuelve", vuelve and "Kernel panic" in fin, f"vuelve: {vuelve}, pánico: {'Kernel panic' in fin}\n{fin[-1500:]}")
        di(f"{m.nombre}, colgado: " + ", ".join(f"a los {x - t:.0f} s " + ("contesta" if ok else "deja de contestar") for x, ok in s.vigia.cambios[m.id] if x > t))

    def lleno_y_agrandado(s, i):
        """Con el disco lleno del todo, también lo que Ubuntu aparta para el administrador: ¿arranca? Y el único remedio que tiene la dueña, que es agrandarlo, ¿funciona así?"""
        m = s.viva(i)
        print("        " + m.mira("n=$(( $(df -k --output=avail / | tail -1) - 1500000 )); fallocate -l ${n}K /lleno; " + s.LLENA, 100), flush=True)
        m.apagar(False)
        m.encender()
        vuelve = espera(lambda: s.vigia.tras(m, m.encendida), 150)
        paso(f"{i}: con el disco lleno del todo, después de un corte de luz arranca igual", vuelve, m.mira("systemctl status red --no-pager; journalctl -b -u red --no-pager | tail -20"))
        di(f"{i}, lleno del todo: contesta a los {vuelve} s de encenderse")
        ok, dice = s.nube("agrandar", i, {"c": "vc2-1c-2gb", "b": "g6-standard-1"}[i])
        print("          " + dice.strip().replace("\n", "\n          "), flush=True)
        tam = m.mira("df -m --output=size,avail / | tail -1").split()
        paso(f"nube.py agrandar {i}, con el disco lleno del todo: vuelve y tiene el sitio nuevo", ok and int(tam[0]) > 45000 and int(tam[1]) > 20000, f"{dice}\n{tam}\n" + m.mira(s.CRECER))
        print("          " + m.mira(s.CRECER).replace("\n", "\n          "), flush=True)
        m.mira("rm -f /lleno*")
        s.colgado(m)

    def lo_peor(s):
        """A c se le llena el disco entero y a b la memoria, por algo de fuera del programa. En una máquina de verdad no se puede entrar a borrar nada: lo que queda es lo que hagan ellos solos y «nube.py agrandar»."""
        a, b, c = (s.viva(i) for i in "abc")
        sale = lambda m, t: [f"a los {x - t:.0f} s " + ("contesta" if ok else "deja de contestar") for x, ok in s.vigia.cambios[m.id] if x > t] or ["ni un cambio"]
        va = lambda m: s.vigia.cambios[m.id][-1][1]
        como = lambda m: m.mira("echo \"red: $(systemctl show red -p ActiveState -p NRestarts --value | tr '\\n' ' ') cuidador: $(systemctl show red-cuidador -p ActiveState -p NRestarts --value | tr '\\n' ' ')\"; df -m / | tail -1; free -m | sed -n 2,3p; "
                                "journalctl -u red -u red-cuidador --no-pager -o short --since '-5 min' | grep -E 'level=(ERROR|WARN)|panic|fatal|Main process|Failed|space|memory' | cut -c1-300 | tail -14; journalctl -k --no-pager | grep -iE 'killed process|panic' | cut -c1-200 | tail -5")

        def avisos(que):
            _, dice = s.ensayo("mirar", vale=(0, 1))
            print(f"        «mirar», {que}:\n          " + (dice.partition("AVISOS:")[2].strip() or "todo bien").replace("\n", "\n          "), flush=True)
            return dice

        def cuenta(que, m, t):
            di(f"{que}. " + "; ".join(f"{x.nombre}: {', '.join(sale(x, t))}" for x in (a, b, c)))
            print("          " + como(m).replace("\n", "\n          "), flush=True)

        def siguen(que, t, *ms): paso(f"{que}: los otros dos no fallan ni un segundo", not any(ok is False for m in ms for x, ok in s.vigia.cambios[m.id] if x > t), [(m.nombre, sale(m, t)) for m in ms])
        llena = lambda hasta: f"n=$(( $(df -k --output=size / | tail -1) * {hasta} / 100 - $(df -k --output=used / | tail -1) )); [ $n -gt 0 ] && fallocate -l ${{n}}K /lleno; df -m / | tail -1"
        # 1. El disco: primero, a tres cuartos.
        print("        c: " + c.mira(llena(80)), flush=True)
        dice = avisos("con el disco de c al 80 %")
        paso("con el disco al 80 %, «mirar» da la orden exacta para agrandarlo", "c: SE QUEDA SIN DISCO: usa el 8" in dice and "python3 despliegue/nube.py agrandar c vc2-1c-2gb" in dice, dice)
        # 2. Lleno del todo, también lo que Ubuntu aparta para el administrador.
        t = time.time()
        print("        c: " + c.mira(s.LLENA, 100), flush=True)
        time.sleep(200)
        cuenta("c, con el disco lleno del todo", c, t)
        siguen("c con el disco lleno", t, a, b)
        avisos("con el disco de c lleno")
        # 3. Se hace sitio: ¿vuelve sin que nadie toque el programa?
        t = time.time()
        c.mira("rm -f /lleno /lleno.2 /lleno.3; sync")
        paso("c: al hacer sitio, sigue o vuelve solo", espera(lambda: va(c), 120), como(c))
        time.sleep(30)
        cuenta("c, al hacer sitio", c, t)
        s.mira_el_conjunto("al hacer sitio en el disco de c, otra vez los tres con sus nueve puestos")
        # 4. Lleno otra vez, y se reinicia así: como si se pusieran los parches o se fuera la luz.
        c.mira(llena(80))
        c.mira(s.LLENA, 100)
        t = time.time()
        c.apagar(False)
        c.encender()
        vuelve = espera(lambda: s.vigia.tras(c, c.encendida), 150)
        cuenta(f"c, reiniciada con el disco lleno: {'contesta a los ' + str(vuelve) + ' s' if vuelve else 'NO vuelve en 150 s'}", c, t)
        avisos("con c reiniciada y el disco lleno")
        # 5. El remedio, el único que tiene la dueña: agrandarlo.
        ok, dice = s.nube("agrandar", "c", "vc2-1c-2gb")
        print("          " + dice.strip().replace("\n", "\n          "), flush=True)
        tam = c.mira("df -m --output=size,avail / | tail -1").split()
        paso("nube.py agrandar c, con el disco lleno del todo: vuelve y tiene el sitio nuevo", ok and int(tam[0]) > 48000 and int(tam[1]) > 25000, f"{dice}\n{tam}\n" + c.mira(s.CRECER))
        s.mira_el_conjunto("con c ya agrandada, los tres con sus nueve puestos")
        # 6. La memoria de b: primero, un programa cualquiera que se la va quedando y no la suelta.
        print("        b: " + b.mira(s.traga("dice('MemAvailable') > 190", False)), flush=True)
        dice = avisos("con la memoria de b al 80 %")
        paso("con la memoria al 80 %, «mirar» da la orden exacta para agrandarlo", "b: SE QUEDA SIN MEMORIA: usa el" in dice and "python3 despliegue/nube.py agrandar b g6-standard-1" in dice, dice)
        # 7. Sin nada libre: el sistema tiene que cerrar algo.
        que, t = "un programa cualquiera se queda la memoria de b y no para de pedir más", time.time()
        b.mira(s.traga("True", False), 100)
        time.sleep(60)
        cuenta(f"b: {que}", b, t)
        siguen(que, t, a, c)
        paso("el sistema cierra ese programa, y no los servicios de la red", "traga" in b.mira("systemctl --failed --no-legend") and "red: 0 active" in como(b), como(b))
        s.mira_el_conjunto(que + ", y no pasa nada")
        t = time.time()
        s.colgado(b)
        siguen("b colgado del todo", t, a, c)
        s.mira_el_conjunto("después de colgarse b, otra vez los tres con sus nueve puestos")
        ok, dice = s.nube("agrandar", "b", "g6-standard-1")
        print("          " + dice.strip().replace("\n", "\n          "), flush=True)
        tam = b.mira("df -m --output=size / | tail -1; free -m | awk '/Mem/{print $2}'").split()
        paso("nube.py agrandar b: en Akamai también vuelve, con su disco y su memoria nuevos", ok and int(tam[0]) > 45000 and int(tam[1]) > 1800, f"{dice}\n{tam}")
        s.mira_el_conjunto("con b ya agrandada, los tres con sus nueve puestos")

    def parches(s, i):
        """Los parches de seguridad que Ubuntu pone solo cada día: al acabar, needrestart vuelve a arrancar los servicios que usan lo que ha cambiado."""
        m, desde = s.viva(i), "systemctl show red.service red-cuidador.service -p ActiveEnterTimestamp --value | tr '\\n' ' '"
        antes = m.mira(desde)
        m.mira("systemctl start --no-block apt-daily-upgrade.service")
        t = time.time()
        time.sleep(20)
        espera(lambda: "inactive" in m.mira("systemctl is-active apt-daily-upgrade.service"), 1200, 10)
        dice = m.mira("grep -E '^(Commandline|Upgrade|Install)' /var/log/apt/history.log | tail -4 | cut -c1-700; tail -25 /var/log/unattended-upgrades/unattended-upgrades-dpkg.log; tail -5 /var/log/unattended-upgrades/unattended-upgrades.log; journalctl -u red.service --no-pager | grep -E 'Stopping|Stopped|Started' | tail -6; ls /var/run/reboot-required* 2>/dev/null; systemctl list-timers apt-daily.timer apt-daily-upgrade.timer --no-pager")
        (s.d / f"parches-{i}.txt").write_text(dice)
        di(f"{i}: los parches de Ubuntu han tardado {time.time() - t:.0f} s. En marcha antes desde {antes.strip()} y después desde {m.mira(desde).strip()}")
        print("          " + dice.replace("\n", "\n          "), flush=True)
        paso(f"{i}: después de los parches de Ubuntu sigue contestando", espera(lambda: m.mira("curl -fsS -m 5 http://127.0.0.1:8088/v1/salud") == "ok", 60), dice[-1500:])

    def mira_el_conjunto(s, que):
        def bien_todo():
            s.dice = s.ensayo("mirar")
            return s.dice[0]
        paso(f"ensayo.py mirar: {que}", espera(bien_todo, 420, 15), s.dice[1])

    def cuenta_nacer(s):
        e = json.loads((s.S / "servidores.json").read_text())
        for i, x in e.items():
            m = s.viva(i)
            print(f"        {i} ({m.empresa}, {m.ip}): el primer arranque ocupa {len(m.primer_arranque)} bytes; contesta a los {s.vigia.tras(m, x['creado'])} s de pedirla y a los {s.vigia.tras(m, m.encendida)} de encenderse", flush=True)

    def por_dentro(s, ids):
        for i in ids:
            m = s.viva(i)
            dice = m.mira("""echo "puestas: $(systemctl is-enabled red.service red-cuidador.service red-paquetes.service nftables.service | tr '\\n' ' ')"; tail -2 /var/log/red-alta.log; echo "--- cloud-init: $(cloud-init status --long | tr '\\n' ' ')"; free -m; swapon --show; df -m / | tail -1; systemctl show red.service red-cuidador.service -p Id -p ActiveState -p NRestarts -p MemoryCurrent -p MemoryPeak
echo "--- fallan:"; systemctl --failed --no-legend; echo "--- sin memoria:"; journalctl -k --no-pager | grep -iE 'out of memory|oom-kill|killed process' ; echo "--- escuchan:"; ss -ltnpH | awk '{print $4, $6}'; echo "--- entrada remota:"; systemctl is-active ssh.socket ssh.service; systemctl is-enabled ssh.socket ssh.service; echo "--- cortafuegos:"; nft list ruleset | head -60""")
            (s.d / f"por-dentro-{i}.txt").write_text(dice)
            print("        " + dice.replace("\n", "\n        "), flush=True)
            paso(f"{i}: el primer arranque dejó todo puesto, también después de reiniciarla", "puestas: enabled enabled enabled enabled" in dice, dice[:300])
            paso(f"{i}: tiene los paquetes que le hacen falta", espera(lambda: m.mira("dpkg -s nftables ca-certificates libgomp1 unattended-upgrades | grep -c 'ok installed'").strip() == "4", 400, 5), m.mira("journalctl -u red-paquetes --no-pager | tail -30; ps -C apt-get,dpkg -o args="))
            paso(f"{i}: nada se ha cerrado por falta de memoria", "--- sin memoria:\n--- escuchan" in dice)
            paso(f"{i}: la entrada remota está cerrada, y no solo tapada por el cortafuegos", re.search(r"--- entrada remota:\n(inactive\n){2}(masked\n){2}", dice) and ":22 " not in dice.partition("--- escuchan:")[2].partition("--- entrada")[0], dice[-900:])

    def cortafuegos(s, ids):
        for i in ids:
            m, t = s.viva(i), time.time()
            hay = puertos_abiertos(m.ip)
            print(f"        {i}: de los 65.535 puertos contestan {hay} ({time.time() - t:.0f} s en mirarlos)", flush=True)
            paso(f"{i}: tras reiniciarse se entra por 80, 443 y 8080, y por ninguno más", {p for p, _ in hay} == {80, 443, 8080}, hay)

    def fin(s):
        for m in getattr(s, "sitio", None) and s.sitio.nacidas or []:
            if mal and m.registro.exists():
                print(f"--- lo último en la consola de {m.nombre}:\n" + m.registro.read_text(errors="replace")[-3500:], flush=True)
            if mal and not m.apagada.is_set():
                (s.d / f"dentro-{m.nombre}-{m.id}.log").write_text(m.mira("cat /var/log/red-alta.log; journalctl --no-pager -u red -u red-cuidador; cloud-init status --long; tail -60 /var/log/cloud-init-output.log; journalctl --no-pager -p warning | tail -80; df -m /; free -m", 100))
        print(f"\n{bien} de {bien + len(mal)} pruebas bien en {time.time() - t0:.0f} s. Es una prueba en máquinas virtuales: no prueba que Akamai, DigitalOcean o Vultr hagan lo mismo.")
        return 1 if mal else 0

    def cerrar(s):
        for m in getattr(s, "sitio", None) and s.sitio.nacidas or []:
            if m.p and m.p.poll() is None:
                m.p.kill()
                m.apagada.wait(20)
            m.dns.terminate()
            corre("ip", "link", "del", m.tap, vale=(0, 1))
        for p in s.procesos:
            p.terminate()
        f = pathlib.Path("/etc/hosts")
        f.write_text("".join(l for l in f.read_text().splitlines(True) if MARCA not in l))


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))  # así también cierra lo suyo si la cortan
    sys.exit(main())
