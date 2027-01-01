#!/usr/bin/env python3
"""¿Se puede abrir el ensayo público siguiendo despliegue/ENSAYO-PUBLICO.md? Los pasos 1 a 8, uno detrás de otro.

 1. El servidor de la guía nace con los nueve puestos, se reinicia, y la copia de sus llaves se abre con las 12 palabras.
 2. Se reparte el dinero, se crean los contratos y el servidor entra en la red con una orden firmada.
 3. Se escriben las reglas del sorteo, y la página y el programa se pueden publicar con esa red dentro.
 4. Una persona de fuera enciende su servidor y se presenta al sorteo. Antes de cerrar la lista no se le puede dar ningún puesto; después, sí.
 5. Otros tres puestos pasan a gente de fuera; el tercero, cuando ya se ha pagado el último día que cuenta. Para el quinto ya no bastan las firmas de los nuestros: firma también quien ya tiene uno.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil) y se le adelanta el reloj un día por cada puesto que se da, para no esperar a su aviso. Empieza cinco días atrasada: así nunca va por delante de los servidores, que no creerían un puesto que empieza mañana. Las cinco personas de fuera comparten servidor. El servidor es una carpeta con los mismos guiones de arranque, sin systemd; un
intermediario hace de internet y pone los certificados. La empresa y los datos legales son inventados, y no se abre ninguna IA. De verdad: los ajustes del ensayo público, con días de 3 horas y 26 minutos, los contratos, los
guiones, el programa, la página y el azar de drand.

  ensayo_publico.py [--puertos 8901] [--conservar] [--dir CARPETA]
"""
import argparse, contextlib, io, json, os, pathlib, re, shutil, signal, sys, time, urllib.request

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "despliegue")]
import copia_llaves as cl  # noqa: E402
import dia_de_la_apertura as apertura  # noqa: E402
import recorrido as r  # noqa: E402

DIA = 12342
NUESTRO, SUYO = "m.apertura.example.org", "persona.apertura.example.org"


class Madrid(cl.Aqui):
    """El servidor de la guía. Se entra en él por https con su nombre, como en el de verdad."""

    def ip(s, n): return "127.0.0.1"
    def ver(s, n): return s.ip(n), "running" if n in s.vivas else "stopped"

    def encender(s, n):
        f = s.d / f"maquina-{n}/lanzar.sh"
        if "--url" not in (t := f.read_text()):
            f.write_text(t.replace("red servidor ", f"red servidor --url https://{NUESTRO} "))
        super().encender(n)


def dice(f, *o):
    """Lo que escribe un paso de ensayo.py, y si ha salido bien."""
    sal = io.StringIO()
    with contextlib.redirect_stdout(sal):
        try:
            f(*o)
        except SystemExit as e:
            return False, sal.getvalue() + str(e)
    return True, sal.getvalue()


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--puertos", type=int, default=8901)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    t0, P = time.time(), a.puertos
    d = pathlib.Path(a.dir or f"/tmp/ensayo-publico-{int(t0)}").resolve()
    d.mkdir(parents=True)
    hora = lambda que: print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)

    # Paso 1 de la guía: los datos legales, rellenos, y la página hecha con ellos. En una copia del código.
    A, red = d / "codigo", d / "red"
    r.corre(["git", "clone", "-q", "--shared", RAIZ, A])
    (A / "web/node_modules").symlink_to(RAIZ / "web/node_modules") if (RAIZ / "web/node_modules").exists() else r.corre(["npm", "ci", "--prefix", A / "web"], 600)
    f = A / "web/src/textos/legal.ts"
    f.write_text(re.sub(r"\[[A-ZÁÉÍÓÚÑ][A-ZÁÉÍÓÚÑ ,-]*\]", "Dato de Ejemplo", f.read_text()))
    r.corre(["node", A / "web/construir.mjs"], 300)
    r.corre(["go", "build", "-C", A, "-o", red, "./cmd/red"], 900)
    net = apertura.Internet(d, P + 46)
    os.environ |= {k: net.amb[k] for k in ("HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "SSL_CERT_FILE")}
    urllib.request.install_opener(net.abre)
    ensayo, nube, _ = cl.montar(d, red, P)
    empresa = Madrid(d, red, P)
    nube.EMPRESAS = dict.fromkeys(nube.EMPRESAS, empresa)
    nube.nombres = lambda ip: [NUESTRO]
    net.donde |= {NUESTRO: P, SUYO: P + 1}
    suya = json.loads((d / "conf.json").read_text())
    (d / "conf.json").write_text(json.dumps(json.loads((RAIZ / "despliegue/servidor-ensayo.json").read_text()) | {k: suya[k] for k in ("llaves", "codigo_copia", "programa", "ordenes")}
                                            | {"responsable": "Empresa de Ejemplo", "contacto": "hola@ejemplo.org"}))
    ensayo.RPC = [f"http://127.0.0.{n}:{P + 44}" for n in (1, 2, 3)]
    ensayo.direcciones = lambda i: ["https://" + NUESTRO] * 2  # la de números no tiene certificado aquí
    ensayo.LLENO = 100  # el disco y la memoria son los de este ordenador: que estén llenos no es cosa del ensayo
    base = ensayo.base_orden

    def sin_ia():
        o, fich = base()
        o["args"] = {i: [x for x in l if x not in ("--arbitro", "--contesta")] for i, l in o["args"].items()}
        return o, fich
    ensayo.base_orden = sin_ia
    (ensayo.S / "desplegador").parent.mkdir(parents=True, exist_ok=True)
    (ensayo.S / "desplegador").write_text(r.CLAVE_ANVIL)
    (ensayo.S / "desplegador").chmod(0o600)
    r.lanza("anvil", [r.ANVIL, "--host", "0.0.0.0", "--port", P + 44, "--chain-id", "42161", "--timestamp", int(time.time()) - 5 * 7 * DIA - 600, "--block-time", "1", "--silent", "--gas-price", "10000000", "--base-fee", "10000000"], d)
    r.RPC = ensayo.RPC[0]
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    hora("construido con los datos legales puestos")

    # --- Pasos 2 y 3: las claves y el servidor ---
    bien, s = dice(ensayo.contratos, "ensayo-publico", True)
    r.paso("sin servidor no se crea nada", not bien and "tienen que contestar" in s, "se niega", s)
    ensayo.claves()
    ensayo.encender()
    bien, s = dice(ensayo.contratos, "ensayo-publico", True)
    r.paso("sin haberlo reiniciado, tampoco", not bien and "faltan por reiniciar" in s, "se niega", s)
    ensayo.reiniciar()
    bien, s = dice(ensayo.contratos, "ensayo-publico", True)
    r.paso("sin la copia de las llaves, tampoco", not bien and "no hay copia de las llaves" in s, "se niega", s)
    ensayo.copia_llaves()
    copia, = ensayo.D.glob("copia-llaves-*.json")
    n, s = cl.duena(red, d, "silla", "copia", "probar", copia)
    r.paso("las 12 palabras de la dueña abren las nueve llaves", n == 0 and s.count("  bien\n") == 9, "nueve veces bien", s)
    hora("un servidor con los nueve puestos, reiniciado y con su copia")

    # --- Paso 4: el dinero, la red y la orden ---
    bien, s = dice(ensayo.comisiones, "ensayo-publico", 10, True)
    manda = re.search(r"se le mandan ([0-9,]+) ETH", s)
    r.paso("las comisiones de todo el ensayo caben en los 0,01 ETH de la guía", bien and manda and 0.001 < float(manda[1].replace(",", ".")) < 0.009, "menos de 0,009", s)
    bien, s = dice(ensayo.contratos, "ensayo-publico", False)
    gas = re.search(r"Coste previsto: .*\((\d+) de gas", s)  # en Arbitrum, a unos 0,02 gwei, son 0,0002 ETH. Aquí la comisión la inventa anvil
    r.paso("dice lo que costaría crearla y no crea nada", bien and gas and int(gas[1]) < 15e6 and not (ensayo.D / "red-ensayo-publico.json").exists(), "menos de 15 millones de gas", s[-550:])
    bien, s = dice(ensayo.contratos, "ensayo-publico", True)
    fred = ensayo.D / "red-ensayo-publico.json"
    R = json.loads(fred.read_text()) if fred.exists() else {}
    if not r.paso("se crea la red", bien and R, "red-ensayo-publico.json", s):
        return r.fin(d, True, t0, ["cadena local"])
    p, en = R["perfil"], R["contratos"]["genesis"] - time.time()
    puestos = ensayo.altas()["m"]["publicas"]["puestos"]
    r.paso("cada día de verdad es una semana, paga por enseñar y empieza dos días después", (p["nombre"], p["dia"], p["ensenar"]["parte"], p["min_nodos_pago"]) == ("ensayo-publico", DIA, 700, 3) and abs(en - 14 * DIA) < 900, "12342, 700, 3 y dos días", (p, en))
    r.paso("los nueve puestos son nuestros, y la red lo dice", [x["dir"] for x in R["puestos"]] == [puestos[str(n)] for n in range(9)] and set(puestos.values()) <= set(R["cuentas_empresa"]), "los nueve", R["cuentas_empresa"])
    bien, s = dice(ensayo.orden, [], [], "")
    r.paso("el servidor entra en la red con una orden firmada", bien and "todos van bien con la orden" in s, "va bien", s)
    bien, s = dice(ensayo.mirar)
    r.paso("«mirar» dice que todo va bien", bien and "todo bien" in s, "todo bien", s[-550:])
    e = json.loads(net.pide(f"https://{NUESTRO}/v1/estado"))
    r.paso("desde fuera se ven los nueve puestos, ninguno de otra persona", all(x["en_linea"] and x["empresa"] for x in e["puestos"]) and len(e["puestos"]) == 9 and e["control"]["puestos_ajenos"] == 0, "nueve", e["control"])
    hora("la red está creada y el servidor dentro")

    # --- Paso 5: las reglas ---
    bien, s = dice(ensayo.reglas, 14, 7, "https://ejemplo.org/apuntados")
    regla = ensayo.D / "regla.json"
    x = json.loads(regla.read_text()) if regla.exists() else {}
    g = R["contratos"]["genesis"]
    r.paso("las reglas salen de la red creada, sin escribir ningún número a mano", bien and x.get("desde") == g and x.get("ensayo") == R["contratos"]["liquidador"].lower() and set(puestos.values()) <= set(x.get("excluidas", [])), "las suyas", s)
    r.paso("el azar sale veinte días después de empezar, y dice todas las fechas", x and round((x["corte"] + x["espera"] - g) / 86400, 1) == 20 and all(ensayo.fecha(t) in s for t in (g, x["corte"], x["corte"] + x["espera"])), "día 20", s)

    # --- Paso 6: la página y el programa con esta red dentro ---
    shutil.copy(fred, A / "cmd/red/red.json")
    v = A / "herramientas/versiones.json"
    v.write_text(json.dumps(json.loads(v.read_text()) | {"contacto": "seguridad@ejemplo.org"}, indent=2, ensure_ascii=False) + "\n")
    y = r.corre(["node", A / "web/construir.mjs", "--publicar"], 300, mal=True)
    r.corre(["git", "-C", A, "add", "-A", "web", "cmd/red/red.json", "herramientas/versiones.json"])
    z = r.corre(["bash", A / "herramientas/construir.sh", "--version", "0.1.0", "--comprobar"], 300, mal=True)
    r.paso("la página y el programa se pueden publicar con esta red", y.returncode == 0 and z.returncode == 0 and "se puede hacer" in z.stdout and "no se puede" not in z.stdout, "se puede hacer", y.stdout + y.stderr + z.stdout + z.stderr)
    hora("las reglas escritas, y el programa y la página listos para publicar")

    # --- Pasos 7 y 8: una persona de fuera ---
    suyos = d / "persona"
    carteras = [suyos / f"cartera-{n}" for n in range(5)]
    for x in carteras:
        r.corre([red, "cartera", "crear", "--datos", x, "--sin-contrasena"])
    de = lambda x: json.loads(r.corre([red, "cartera", "ver", "--datos", x, "--json"]).stdout)["cuenta"].lower()
    cart, cuenta = carteras[0], de(carteras[0])
    r.lanza("persona", [red, "servidor", "--red", fred, "--datos", suyos / "servidor", "--cartera", ",".join(map(str, carteras)), "--pedir-sillas", "--escucha", f"127.0.0.1:{P + 1}", "--url", "https://" + SUYO, "--responsable", "Una persona", "--pais", "PT"], d)
    r.espera("el servidor de la persona contesta", lambda: net.pide(f"https://{SUYO}/v1/salud") == b"ok", 90)
    y = r.corre([red, "silla", "presentarse", "--regla", regla, "--url", "https://" + SUYO, "--datos", cart], mal=True)
    w = json.loads(net.pide(f"https://{SUYO}/v1/nacer"))
    r.paso("se presenta al sorteo sin apagar ni reiniciar su servidor, y se ve desde fuera", y.returncode == 0 and w["candidatura"], "su candidatura", y.stdout + y.stderr)
    y = r.corre([red, "silla", "sorteo", "--regla", regla, "--ensayo", fred, "--candidaturas", "https://" + SUYO, "--salida", d / "sorteo"], mal=True)
    r.paso("antes de que se cierre la lista no se puede sortear", y.returncode != 0 and "todavía no" in y.stderr, "todavía no", y.stdout + y.stderr)
    bien, s = dice(ensayo.ceder, "9", cuenta, [], "")
    r.paso("antes de cerrar la lista del sorteo no se da ningún puesto, y dice por qué", not bien and "se cierra el" in s and "los nueve puestos son nuestros" in s, "se niega", s)
    w = json.loads(regla.read_text())  # para no esperar dos semanas: como si la lista se acabara de cerrar
    regla.write_text(json.dumps(w | {"corte": int(time.time()) - 1, "desde": int(time.time()) - 1 - w["corte"] + w["desde"]}))
    bien, s = dice(ensayo.ceder, "9", cuenta, [], "")
    r.paso("sin que la persona lo acepte no se le da ningún puesto", not bien and "todavía no lo ha aceptado" in s, "se niega", s)
    r.rpc("anvil_setBalance", cuenta, hex(10**15))
    r.corre([red, "silla", "aceptar", "--red", fred, "--datos", cart, "--si"])
    bien, s = dice(ensayo.ceder, "9", cuenta, [], "")
    if not r.paso("con su permiso, los nueve puestos lo firman y se anuncia", bien and "Anunciada" in s, "anunciada", s):
        return r.fin(d, True, t0, ["cadena local"])
    hora("un puesto cedido: se anuncia y hay que esperar un día")
    titular = lambda n=9: json.loads(r.corre([red, "silla", "ver", "--json", "--red", fred, "--datos", suyos / "mira"]).stdout)["sillas"][n - 1]["titular"]
    antes = titular()
    r.rpc("evm_increaseTime", 7 * DIA - 600)
    r.rpc("evm_mine")
    time.sleep(20)
    r.paso("diez minutos antes de que acabe el aviso sigue siendo nuestro", titular() == antes == puestos["8"], puestos["8"], titular())
    r.rpc("evm_increaseTime", 700)
    r.rpc("evm_mine")
    r.espera("al acabar el aviso el cambio lo hace solo nuestro servidor", lambda: titular() == cuenta, 180, 2)
    r.espera("y su servidor lo abre sin que nadie lo toque", lambda: net.pide(f"https://{SUYO}/a9/v1/salud") == b"ok", 180, 2)
    r.espera("nuestra puerta dice que ya hay un puesto de otra persona", lambda: json.loads(net.pide(f"https://{NUESTRO}/v1/estado"))["control"]["puestos_ajenos"] == 1, 120, 2)
    r.paso("el noveno puesto es de la persona de fuera, lo lleva ella, y los demás siguen siendo nuestros", ensayo.conf()["servidores"]["m"]["puestos"] == list(range(8)) and ensayo.suyos("m", "ensayo-publico") == list(range(8)), "ocho nuestros", ensayo.suyos("m", "ensayo-publico"))
    hora("el puesto 9 lo lleva la persona de fuera")

    # --- Los siguientes, y el quinto ---
    def acepta(x):
        r.rpc("anvil_setBalance", de(x), hex(10**15))
        r.corre([red, "silla", "aceptar", "--red", fred, "--datos", x, "--si"])
    todos = lambda: r.espera("las dos puertas ven los nueve puestos en marcha", lambda: all(y["en_linea"] for d in (NUESTRO, SUYO) for y in json.loads(net.pide(f"https://{d}/v1/estado"))["puestos"]), 120, 2)
    bajar = ensayo.bajar
    def ya_pagado(u, *o):  # y como si se hubiera pagado el último día que cuenta
        b = bajar(u, *o)
        return json.dumps(json.loads(b) | {"epocas": [{"epoca": 14, "estado": "abierta"}, {"epoca": 13, "estado": "pagada"}]}).encode() if u.endswith("/v1/estado") else b
    for n, x in zip((8, 7, 6), carteras[1:4]):
        todos()  # «ceder» no da otro hasta que contesten los que ya se han dado
        acepta(x)
        if n == 7:
            bien, s = dice(ensayo.ceder, "7", de(x), [], "")
            r.paso("el tercero espera a que se pague el último día que cuenta para el sorteo", not bien and "ya se han dado dos puestos" in s, "se niega", s)
            ensayo.bajar = ya_pagado
        bien, s = dice(ensayo.ceder, str(n), de(x), [], "")
        if not r.paso(f"se anuncia el puesto {n}", bien and "Anunciada" in s, "anunciada", s[-550:]):
            return r.fin(d, True, t0, ["cadena local"])
        r.rpc("evm_increaseTime", 7 * DIA + 60)
        r.rpc("evm_mine")
        r.espera(f"y el {n} lo lleva otra persona", lambda: titular(n) == de(x) and net.pide(f"https://{SUYO}/a{n}/v1/salud") == b"ok", 240, 2)
        hora(f"el puesto {n} ya no es nuestro")
    todos()
    acepta(carteras[4])
    bien, s = dice(ensayo.ceder, "5", de(carteras[4]), [], "")
    r.paso("para el quinto no bastan los cinco que quedan: dice quién tiene que firmar y cómo", not bien and "Solo quedan 5 puestos nuestros" in s and "sudo ./red silla accion firmar puesto-5.json" in s, "lo explica", s[-550:])
    y = r.corre([red, "silla", "accion", "firmar", ensayo.D / "puesto-5.json", "--red", fred, "--datos", cart, "--si"], mal=True)
    r.paso("quien ya tiene un puesto lo firma en su servidor", y.returncode == 0 and "Firmada" in y.stdout, "firmada", y.stdout + y.stderr)
    bien, s = dice(ensayo.ceder, "5", de(carteras[4]), [], "")
    r.paso("y al repetir la orden, se anuncia con seis firmas", bien and "Anunciada" in s, "anunciada", s[-550:])
    r.rpc("evm_increaseTime", 7 * DIA + 60)
    r.rpc("evm_mine")
    r.espera("el quinto también pasa a una persona de fuera", lambda: titular(5) == de(carteras[4]), 240, 2)
    hora("cinco de los nueve puestos son de gente de fuera")
    r.fin(d, a.conservar, t0, ["cadena local con el reloj a saltos de un día", "la lista ya cerrada y su último día pagado, para no esperar dos semanas", "un servidor sin systemd ni certificados propios", "sin abrir ninguna IA", "empresa y datos legales inventados"])


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
