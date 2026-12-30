#!/usr/bin/env python3
"""¿Se puede salvar la red si se pierden dos de los tres servidores antes del primer pago? Con procesos de verdad.

 1. Nacen tres máquinas con los guiones de despliegue. Cada una cierra la copia de sus llaves y se juntan en un fichero.
 2. Se crean los contratos y cuatro voluntarios trabajan. Antes del primer pago se borran dos máquinas con todo lo suyo.
 3. Con tres llaves la red no puede pagar. Se hacen dos máquinas nuevas, se recuperan las llaves con el fichero y las 12
    palabras, y viajan cerradas en una orden firmada.
 4. La red paga: hacen falta seis firmas y solo tres puestos no se perdieron.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, la IA es de mentira y las
«máquinas» son carpetas con los mismos guiones de arranque, sin systemd ni certificados. Los guiones, el cuidador, el servidor y
las órdenes de la dueña son los de verdad.

  copia_llaves.py [--pierden bc] [--red PROGRAMA] [--puertos 8701] [--conservar] [--dir CARPETA]
"""
import argparse, contextlib, functools, hashlib, http.server, io, json, os, pathlib, re, shutil, signal, subprocess, sys, threading, time, urllib.request
from unittest import mock

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "despliegue")]
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402

PALABRAS = {}


class Aqui:
    """Una empresa de servidores de mentira: cada máquina es una carpeta que arranca con el mismo lanzar.sh y el mismo cuidador."""

    def __init__(s, d, red, puerto): s.d, s.red, s.puerto, s.vivas, s.hechas = d, red, puerto, {}, 0

    def ip(s, n): return f"127.0.1.{n}"
    def precios(s): return {x["plan"]: 0 for x in json.loads((s.d / "conf.json").read_text())["servidores"].values()}  # no cuestan nada

    def crear(s, c, texto, et):
        n = s.hechas = s.hechas + 1
        m, dir = s.d / f"maquina-{n}", f"{s.ip(n)}:{s.puerto}"
        for x in ("etc", "opt/versiones/v1", "datos", "bin"):
            (m / x).mkdir(parents=True, mode=0o700)
        v = {k: re.search(rf"\b{k}='([^']*)'", texto)[1] for k in ("ID", "PUESTOS", "CODIGO", "COPIA")}
        for f, x in {"id": v["ID"], "puestos": v["PUESTOS"], "codigo": v["CODIGO"], "codigo-copia": v["COPIA"], "nombres": "ninguno"}.items():
            (m / "etc" / f).write_text(x)
        (m / "opt/versiones/v1/red").symlink_to(s.red)
        (m / "opt/actual").symlink_to(m / "opt/versiones/v1")
        lanzar = re.search(r"(?s)> /opt/red/lanzar\.sh <<'J'\n(.*?)\nJ\n", texto)[1]
        for a, b in {"/var/lib/red": m / "datos", "/etc/red": m / "etc", "/opt/red": m / "opt", "red servidor ": f"red servidor --escucha {dir} ", "red espera ": f"red espera --local {dir} "}.items():
            lanzar = lanzar.replace(a, str(b))
        (m / "lanzar.sh").write_text(lanzar)
        # En lugar de systemd: un bucle que lo vuelve a arrancar, y un «systemctl» que lo para.
        (m / "bucle.sh").write_text(f"while true; do bash {m}/lanzar.sh & echo $! > {m}/pid; wait $!; sleep 0.2; done\n")
        (m / "bin/systemctl").write_text(f"#!/bin/bash\n[ \"$1\" = restart ] && kill $(cat {m}/pid)\nsleep 0.5\n")
        (m / "bin/systemctl").chmod(0o755)
        cui = json.loads(re.search(r"(?s)> /etc/red/cuidador\.json <<'J'\n(.*?)\nJ\n", texto)[1])
        cui |= {"dir": str(m / "opt"), "datos": str(m / "datos"), "salud": f"http://{dir}/v1/salud", "cada": 1}
        (m / "etc/cuidador.json").write_text(json.dumps(cui))
        s.encender(n)
        return n

    def encender(s, n):
        m = s.d / f"maquina-{n}"
        env = {"PATH": f"{m}/bin:{os.environ['PATH']}", "RED_FALSO_MS": "15"}
        s.vivas[n] = [r.lanza(f"maquina-{n}", ["bash", m / "bucle.sh"], s.d, **env),
                      r.lanza(f"cuidador-{n}", [s.red, "cuidador", "--config", m / "etc/cuidador.json"], s.d, **env)]

    def apagar(s, n):
        for p in s.vivas.pop(n):
            p.adrede = True
            r.para(p, signal.SIGKILL)

    def ver(s, n): return s.ip(n), "running"

    def borrar(s, n):
        s.apagar(n)
        shutil.rmtree(s.d / f"maquina-{n}/datos")
        shutil.rmtree(s.d / f"maquina-{n}/etc")


def duena(red, d, *orden, palabras="buenas"):
    """Lo que escribe la dueña en su ordenador. Las palabras van por la entrada, nunca en la orden."""
    x = subprocess.run([str(y) for y in (red, *orden)], input=PALABRAS[palabras] + "\n", text=True, capture_output=True, timeout=120)
    return x.returncode, x.stdout + x.stderr


def montar(d, red, puertos):
    """Los guiones de despliegue, listos para trabajar dentro de esta máquina. Devuelve ensayo, nube y la empresa de mentira."""
    # Los sitios que en la red de verdad están fuera: la rama pública de órdenes y las carpetas de quien despliega y de la dueña.
    web = d / "web"
    web.mkdir()
    s = http.server.ThreadingHTTPServer(("127.0.0.1", puertos + 45), functools.partial(type("Mudo", (http.server.SimpleHTTPRequestHandler,), {"log_message": lambda *_: None}), directory=web))
    threading.Thread(target=s.serve_forever, daemon=True).start()
    publico = f"http://127.0.0.1:{puertos + 45}/"
    r.corre([red, "cartera", "crear", "--datos", d / "duena", "--sin-contrasena"])
    PALABRAS["buenas"] = " ".join(x.split()[1] for x in r.corre([red, "cartera", "exportar", "--si", "--datos", d / "duena"]).stdout.splitlines())
    PALABRAS["otras"] = "test test test test test test test test test test test junk"
    c = json.loads((RAIZ / "despliegue/servidores.json").read_text())
    c["llaves"] = {"publicas": {}, "solo_hasta": 0}  # las de verdad no están aquí: esta prueba crea las suyas
    c["codigo_copia"] = r.corre([red, "cartera", "codigo-copia", "--datos", d / "duena"]).stdout.strip().lower()
    c["programa"], c["ordenes"], c["responsable"] = {"url": publico + "programa-red", "sha256": hashlib.sha256(red.read_bytes()).hexdigest()}, [publico + "orden.json"], "Prueba local"
    shutil.copy(red, web / "programa-red")
    shutil.rmtree(d / "duena")  # solo queda el papel
    (d / "conf.json").write_text(json.dumps(c))
    os.environ |= {"RED_SECRETOS": str(d / "secretos"), "RED_ESTADO": str(d / "secretos/servidores.json"), "RED_CONF": str(d / "conf.json"), "RED": str(red)}
    import ensayo, nube
    empresa = Aqui(d, red, puertos)
    nube.EMPRESAS = dict.fromkeys(nube.EMPRESAS, empresa)
    nube.nombres = lambda ip: [f"{ip}:{puertos}"]
    ensayo.crudo = lambda ruta: publico + ruta

    def publicar(ficheros, _):
        for n, b in sorted(ficheros.items(), key=lambda x: x[0] == "orden.json"):  # la orden, lo último
            (web / n).parent.mkdir(parents=True, exist_ok=True)
            (web / (n + ".nuevo")).write_bytes(b)
            (web / (n + ".nuevo")).replace(web / n)
    ensayo.publicar = publicar
    # Aquí no hay certificados, y nube.py va dentro de este proceso para que use la empresa de mentira.
    abrir, lanzar = urllib.request.urlopen, subprocess.run

    def sin_tls(u, *x, **k):
        if isinstance(u, str):
            u = urllib.request.Request(u)
        u.full_url = u.full_url.replace("https://127.", "http://127.")
        return abrir(u, *x, **k)
    urllib.request.urlopen = sin_tls

    def correr(o, **k):
        if [str(x) for x in o[1:2]] != [str(RAIZ / "despliegue/nube.py")]:
            return lanzar(o, **k)
        nube.CONF = ensayo.conf()  # como cuando se lanza de nuevo
        sal, cod, mal = io.StringIO(), 0, ""
        with mock.patch.object(sys, "argv", [str(x) for x in o[1:]]), contextlib.redirect_stdout(sal):
            try:
                nube.main()
            except SystemExit as e:
                cod, mal = 1, str(e)
        return subprocess.CompletedProcess(o, cod, sal.getvalue(), mal)
    subprocess.run = correr
    return ensayo, nube, empresa


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--pierden", default="bc", choices=["bc", "ab", "ac"], help="los dos servidores que se pierden; «a» es el que contesta y arbitra")
    ap.add_argument("--puertos", type=int, default=8701)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    t0 = time.time()
    d = pathlib.Path(a.dir or f"/tmp/copia-llaves-{int(t0)}")
    d.mkdir(parents=True)
    r.BASE, r.RPC = a.puertos, f"http://127.0.0.1:{a.puertos + 44}"
    red = pathlib.Path(a.red or d / "red").resolve()
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    hora = lambda que: print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)

    ensayo, nube, _ = montar(d, red, a.puertos)

    # --- 1. Nacen, y se guarda la copia ---
    ensayo.claves()
    ensayo.encender()
    ensayo.copia_llaves()
    copia, = ensayo.D.glob("copia-llaves-*.json")
    nacieron = {i: x["publicas"]["puestos"] for i, x in ensayo.altas().items()}
    n, s = duena(red, d, "silla", "copia", "probar", copia)
    r.paso("las 12 palabras abren las nueve llaves", n == 0 and s.count("  bien\n") == 9, "nueve veces bien", s)
    n, s = duena(red, d, "silla", "copia", "probar", copia, palabras="otras")
    r.paso("otras palabras no las abren", n == 1 and "son de otra cartera" in s, "se niega", s)
    hora("tres máquinas nacidas con los guiones; copia de las nueve llaves guardada y probada")

    # --- 2. La red ---
    r.lanza("anvil", [r.ANVIL, "--port", a.puertos + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)

    def dinero():
        for x in ensayo.altas().values():
            r.rpc("anvil_setBalance", x["publicas"]["servicio"], hex(10**18))

    def altas(): return {i: {"url": x["url"].replace("https", "http"), "publicas": x["publicas"], "pais": "ES"} for i, x in ensayo.altas().items()}

    dinero()
    R, fred = se.red_de_empresa(d, red, altas())
    f = d / "ficheros"
    c = json.loads((d / "conf.json").read_text()) | {"manifiesto": str(f / "manifiesto.json"), "campanas": {"local": str(f / "campana.json")}, "bancos": {"local": str(f / "banco.jsonl")}}
    (d / "conf.json").write_text(json.dumps(c))
    shutil.copy(fred, ensayo.D / "red-local.json")
    ensayo.guardar("vigente.json", {"perfil": "local"})
    ensayo.orden([], [], "")
    k = c2.Cadena(R)
    cuentas = []
    for i in range(4):
        dn = d / f"voluntario{i + 1}"
        r.corre([red, "cartera", "crear", "--datos", dn, "--sin-contrasena"])
        cuentas.append(json.loads(r.corre([red, "cartera", "ver", "--datos", dn, "--json"]).stdout)["cuenta"].lower())
        r.lanza(f"voluntario{i + 1}", [red, "nodo", "--red", fred, "--datos", dn, "--huecos", 1, "--estado", "0"], d)
    pagadas = lambda: [e for e in range(k.leer("moneda", "proximaEpoca()")) if k.leer("caja", "epocas(uint32)", e)]
    trabajan = lambda: sum((json.loads(r.get(altas()["a"]["url"] + "/v1/estado")).get("ordenadores") or {}).values()) >= 4
    r.espera("los voluntarios trabajan", trabajan, 120)
    hora("la red funciona con los nueve puestos y cuatro voluntarios")

    # --- 3. Se pierden dos servidores ---
    antes = pagadas()
    titulares = se.titulares(k)
    queda, = set("abc") - set(a.pierden)
    for i in a.pierden:
        ensayo.corre(sys.executable, ensayo.AQUI / "nube.py", "borrar", i)
    r.paso("todavía no se había pagado nada", antes == [], [], antes)
    hora(f"borradas las máquinas {a.pierden[0]} y {a.pierden[1]} con todo lo que tenían: quedan tres llaves de nueve")
    ensayo.encender(True)
    hay = ensayo.altas()
    r.paso("las máquinas nuevas nacen sin llaves de puestos", all(hay[i]["publicas"]["puestos"] == {} for i in a.pierden), "ninguna", hay)
    puestos_de = {"a": "1,4,7", "b": "2,5,8", "c": "3,6,9"}

    def recuperar(i, *mas, puestos=None, palabras="buenas"):
        return duena(red, d, "silla", "recuperar", "--red", fred, "--copia", copia, "--puestos", puestos or puestos_de[i],
                     "--para", ensayo.codigo_maquina(hay[i]), "--salida", ensayo.D / f"llaves-{i}.json", *mas, palabras=palabras)
    uno = a.pierden[0]
    n, s = recuperar(uno, puestos=puestos_de[queda])
    r.paso("no saca las llaves de un servidor que sigue contestando", n == 1 and f"el puesto {puestos_de[queda][0]} contesta en" in s, "se niega", s)
    n, s = recuperar(uno, palabras="otras")
    r.paso("sin las palabras de la dueña no sale nada", n == 1 and not (ensayo.D / f"llaves-{uno}.json").exists(), "se niega", s)
    for i in a.pierden:
        n, s = recuperar(i)
        r.paso(f"la dueña recupera las llaves de {i}, cerradas para la máquina nueva", n == 0 and "cerradas" in s, "un fichero", s)
    dinero()
    # Lo mismo que «ensayo.py contratos PERFIL» cuando ya existen: la red se vuelve a escribir con las direcciones nuevas.
    (d / "altas.json").write_text(json.dumps(altas()))
    r.corre([sys.executable, "-B", RAIZ / "despliegue/componer.py", "--contratos", d / "contratos.json", "--servidores", d / "altas.json", "--manifiesto", f / "manifiesto.json",
             "--campana", f / "campana.json", "--rpc", r.RPC, "--azar", R["azar"], "--contestan", "a", "--arbitros", "a", "--salida", ensayo.D / "red-local.json"])
    ensayo.orden([], [], "")
    hora("las llaves han viajado cerradas en una orden firmada")
    dicen = {i: json.loads(ensayo.corre(sys.executable, ensayo.AQUI / "nube.py", "alta", i))["publicas"]["puestos"] for i in "abc"}
    r.paso("cada máquina nueva dice tener las direcciones de la perdida", dicen == nacieron, nacieron, dicen)
    for i in a.pierden:
        p = d / f"maquina-{nube.leer()[i]['id']}/datos/claves.json"
        r.paso(f"las llaves de {i} solo las lee su servicio", p.stat().st_mode & 0o777 == 0o600, "600", oct(p.stat().st_mode))

    # --- 4. La red paga ---
    r.espera("el primer pago", lambda: len(pagadas()) >= 1, 600, 1)
    r.paso("la red paga: hacen falta seis firmas y solo quedaron tres llaves sin perder", len(pagadas()) >= 1, "una época o más", pagadas())
    r.paso("los nueve puestos son los del primer día", se.titulares(k) == titulares, titulares, se.titulares(k))
    r.espera("los voluntarios cobran", lambda: sum(k.leer("caja", "semanas(address)", x) > 0 for x in cuentas) >= 3, 120, 1)
    hora(f"pagado: {pagadas()}")

    # Nada de lo publicado ni de los registros lleva una llave de puesto ni una palabra.
    secretas = [x for m in d.glob("maquina-*/datos/claves.json") for x in json.loads(m.read_text())["puestos"].values()] + [PALABRAS["buenas"]]
    fuera = [p for p in [*(d / "web").rglob("*"), *d.glob("*.log"), *ensayo.S.rglob("*")] if p.is_file() and p != d / "web/programa-red"]
    vistas = [p.name for p in fuera if any(x.encode() in p.read_bytes() for x in secretas)]
    r.paso("ninguna llave ni las palabras en lo publicado, en los registros ni en la carpeta de quien despliega", len(secretas) == 10 and not vistas, "ninguna", (len(secretas), vistas))
    r.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "IA de mentira", "máquinas sin systemd ni certificados"])


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
