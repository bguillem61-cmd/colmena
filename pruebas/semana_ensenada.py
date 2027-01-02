#!/usr/bin/env python3
"""Una semana en la que se trabaja y se enseña al modelo, de principio a fin: ¿cobra cada cual lo suyo en los contratos definitivos? Con procesos de verdad.

 1. Tres servidores con los nueve puestos, y cuatro voluntarios que hacen el trabajo de siempre.
 2. Una carrera abierta: la abre la mesa de uno de los puestos y la sigue otra, de alguien de fuera. Enseñan tres equipos honrados; uno de ellos es también voluntario, con la misma cuenta. Otro
    hace trampas (escribe un ejercicio y lo entrega como si fueran todos) y otro pone alguna nota falsa.
 3. Los puestos bajan los registros de las dos mesas, los comprueban, vuelven a poner todas las notas y cierran cada semana. Seis la firman y se publica en los contratos, sin tocar.
 4. De una de las semanas se hace un examen nuevo. Los puestos repiten la cuenta de la nota y la aprueban en el Registro, y esa semana se crea según lo que ha mejorado. En la que se abrió la carrera, sin nota, la
    cuarta parte. En las otras en las que siguió dando pasos, nada: cada carrera es de una sola semana, y las de la red de verdad acaban con la suya. Esta dura más para que dé tiempo a todo.
 5. La carrera acaba, se apagan las dos mesas y se borran sus carpetas: los registros los enseñan los puestos.
 Se comprueba con otro programa, escrito aparte, que rehace las cuentas de cada semana desde los registros que enseña un puesto; que quien hace trampas y quien pone notas falsas no cobran nada (el
 segundo, en las semanas en que las pone); y que una semana sin carrera se cierra igual, con esa parte a cero.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, la IA de los voluntarios es de mentira, el modelo al que se enseña es minúsculo y con pesos al azar,
las respuestas del examen también son inventadas, un DIA dura 3 segundos (o los que se digan) y un paso de la carrera, 2. Los contratos y los programas son los de verdad.

  /root/herr/venv-entrenar/bin/python pruebas/semana_ensenada.py [--oficial] [--dia 3] [--red PROGRAMA] [--puertos 9701] [--dir CARPETA] [--conservar]

La nota tiene un plazo: desde que acaba la semana hasta que se cierra hay 30 DIA, y en ellos se hace el examen, lo repiten los nueve puestos, firman y pasan los 7 de aviso. En un ordenador lento o
muy ocupado, 90 segundos no bastan y no se firma: con --dia 6 hay el doble, y la prueba dura el doble.
"""
import argparse, datetime, hashlib, hmac, importlib.util, json, os, pathlib, re, shutil, signal, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor

RAIZ = pathlib.Path(__file__).resolve().parent.parent
ENTRENAR = os.environ.get("ENTRENAR", "/root/herr/venv-entrenar/bin/python")  # el Python que trae lo que pide mejora/: numpy, torch, transformers y peft
if importlib.util.find_spec("torch") is None:
    if __name__ != "__main__" or not os.path.exists(ENTRENAR) or os.path.samefile(ENTRENAR, sys.executable):
        sys.exit("la parte de enseñar pide el Python de mejora/ (numpy, torch, transformers, peft): di cuál es con la variable ENTRENAR")
    os.execv(ENTRENAR, [ENTRENAR, "-B", *sys.argv])
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "mejora")]
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402
from enjambre import cadena as cad  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import ensayo_relevo as er  # noqa: E402
from enjambre import mesa as ms  # noqa: E402
from premios import semana as ps  # noqa: E402

# El Python de los puestos, para comprobar registros y notas. Para las notas tiene que traer Reasoning Gym.
PUESTOS = os.environ.get("RED_PYTHON") or next(p for p in ("/root/herr/venv-grande/bin/python", sys.executable) if os.path.exists(p))
VOLUNTARIOS, MINUTOS = 4, 1.2
HONRADOS, MALOS = ("ana", "luis", "eva"), ("tramposo", "falsario")
META = 6000  # fichas a la semana: con un modelo minúsculo, para que se vea dinero y no se llegue siempre al tope
h = lambda b: hashlib.sha256(b).hexdigest()
t0, CARRERA = time.time(), []


def hora(que):
    print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)


class Carrera(er.Ensayo):
    ANTES = ("nice", "-n", "5")
    dice = staticmethod(hora)

    def __init__(self, d):
        super().__init__(d)
        self.amb["PYTHONPATH"] += os.pathsep + str(RAIZ / "pruebas")  # el corrector de quien pone notas falsas

    def equipo(self, nombre, mesa, red, *mas, corrector="diminuto:corregir_a_suertes"):
        self.lanza(nombre, "enjambre.equipo", "--mesa", self.url(mesa), "--cuenta", self.d / f"{nombre}.clave", "--base", self.d / "base", "--trabajo", self.d / f"equipo-{nombre}", "--filas", 16,
                   "--lote", 8, "--maximo", 24, "--tipo", "f32", "--cpu", "--corrector", corrector, *mas, red=red)


def crear(d, donde, primera, **mas):
    """Una carrera con los ajustes de la prueba. `anadido`: lo ya aprendido, para seguir desde ahí."""
    return ms.crear(donde, json.loads((d / "base/config.json").read_text()), d / "man.json", [d / "banco.jsonl"], d / "lista.jsonl", h(b"semana"), "la de esta semana",
                    relevo=cad.AJUSTES | er.RELEVO | {"primera": primera, "desde": int(time.time() * 1000)}, **er.AJUSTES | {"minutos": MINUTOS, "equipos_al_empezar": 3, "repasar_cada": 2, "copia_cada": 1} | mas)  # con semanas de diez pasos, uno de cada dos: así a cada cual le repasan algo en todas


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=9701)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    ap.add_argument("--oficial", action="store_true", help="además, lo aprendido pasa a ser el modelo de todos y se enseña otra vez desde ahí. Tarda unos tres minutos más")
    ap.add_argument("--dia", type=int, default=3, help="segundos que dura un DIA de los contratos: 3 (normal), 6, 9… hasta 60. Con más, un ordenador lento llega a los plazos")
    a = ap.parse_args()
    global META, MINUTOS
    META, MINUTOS = META * a.dia // 3, MINUTOS * a.dia / 3  # las mismas semanas de carrera, y las mismas fichas por DIA
    d = pathlib.Path(a.dir or f"/tmp/semana-ensenada-{int(t0)}").resolve()
    d.mkdir(parents=True)
    r.BASE, r.RPC = a.puertos, f"http://127.0.0.1:{a.puertos + 44}"
    red = pathlib.Path(a.red or d / "red").resolve()
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)

    # --- La red, con su parte de enseñar ---
    r.lanza("anvil", [r.ANVIL, "--port", a.puertos + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    serv = {}
    for i, (s, p) in enumerate({"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items()):
        x = r.corre([red, "claves", "--id", s, "--datos", d / s, "--puestos", p])
        serv[s] = {"url": f"http://127.0.0.1:{a.puertos + i}", "publicas": json.loads(x.stdout), "pais": "ES"}
        r.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    (d / "carrera").mkdir()
    x = CARRERA.append(Carrera(d / "carrera")) or CARRERA[0]
    er.modelo(x.d)
    vocabulario = (x.d / "base/tokenizer.json").read_bytes()
    receta = crear(x.d, x.d / "patron", "0x" + "0" * 40, minutos=9.0)  # cualquiera que siga la receta vale, dure lo que dure y la abra quien la abra
    receta = ps.ajustes((x.d / "patron/mesa.json").read_bytes())["receta"]
    falso = r.manifiesto_falso()
    falso["modelo"] |= {"licencia": "MIT", "origen": "solo-pruebas", "sha256": h(b"el de siempre"), "archivo": "falso.gguf"}  # como uno de verdad: si no, los puestos no dejarían cambiarle nada
    r.manifiesto_falso = lambda: falso | {"prohibidas": [0, 2, 105]}
    R, fred = se.red_de_empresa(d, red, serv, a.dia)
    (d / "ficheros/vocabulario.json").write_bytes(vocabulario)
    x.puertos = {"oficial": a.puertos + 21, "de-fuera": a.puertos + 22}
    R["perfil"]["ensenar"] = {"parte": 700, "meta": META, "receta": receta, "vocabulario": h(vocabulario)}
    R["mesas"] = [x.url("oficial"), x.url("de-fuera")]
    R["arbitros"] = [serv["a"]["publicas"]["arbitro"]]  # arbitra uno de los tres servidores
    fred.write_text(json.dumps(R, indent=1))
    k, dia, gen = c2.Cadena(R), R["perfil"]["dia"], R["contratos"]["genesis"]
    os.environ |= {"RED_PYTHON": PUESTOS, "RED_MEJORA": str(RAIZ / "mejora"), "RED_CORRECTOR": "diminuto:corregir_a_suertes", "RED_PYTHONPATH": str(RAIZ / "mejora/entrenar/pruebas")}
    for s, v in serv.items():
        r.lanza("servidor-" + s, [red, "servidor", "--red", fred, "--datos", d / s, "--escucha", v["url"].split("//")[1], "--ficheros", d / "ficheros", "--sin-carreras", "--mejoras-solas", "no", *(["--arbitro"] if s == "a" else [])], d)
    for s, v in serv.items():
        r.espera(f"servidor {s}", lambda: r.get(v["url"] + "/v1/salud") == b"ok", 90)
    cuentas = []
    for i in range(VOLUNTARIOS):
        r.corre([red, "cartera", "crear", "--datos", d / f"voluntario{i}", "--sin-contrasena"])
        cuentas.append(json.loads(r.corre([red, "cartera", "ver", "--datos", d / f"voluntario{i}", "--json"]).stdout)["cuenta"].lower())
        r.lanza(f"voluntario{i}", [red, "nodo", "--red", fred, "--datos", d / f"voluntario{i}", "--huecos", 1, "--estado", "2s"], d)
    epoca = lambda t: int(t - gen) // (7 * dia)
    hora("tres servidores con los nueve puestos y cuatro voluntarios")

    # --- La carrera: la abre un puesto con su clave ---
    puesto = json.loads((d / "a/claves.json").read_text())["puestos"]["0"]
    (x.d / "oficial.clave").write_text(puesto + "\n")
    (x.d / "oficial.clave").chmod(0o600)
    (x.d / "ana.clave").write_text(clave_de(red, d / "voluntario0") + "\n")  # ana es también la primera voluntaria: con la misma cartera
    (x.d / "ana.clave").chmod(0o600)
    r.paso("la clave de la cartera es la de la cuenta", cu.Cuenta.de_fichero(x.d / "ana.clave").dir == cuentas[0], cuentas[0], cu.Cuenta.de_fichero(x.d / "ana.clave").dir)
    quien = {cu.Cuenta.de_fichero(x.d / f"{n}.clave").dir: n for n in (*HONRADOS, *MALOS, "de-fuera")}
    dir_de = {n: q for q, n in quien.items()}
    r.espera("empieza una semana", lambda: time.time() > gen and (time.time() - gen) % (7 * dia) < dia / 2, 7 * dia + 60, 0.2)  # sin nota solo se paga en la suya: que le quede entera
    empieza = time.time()
    conf = crear(x.d, x.d / "oficial", cu.Cuenta.de_fichero(x.d / "oficial.clave").dir)
    x.mesa("oficial", "oficial")
    x.hasta("la mesa abre", lambda: x.mira("oficial", "/cabeza"), 30)
    x.mesa("de-fuera", "de-fuera", ["oficial"])
    for i, n in enumerate(HONRADOS):
        x.equipo(n, "oficial", 10 + i)
    x.equipo("tramposo", "oficial", 20, "--mentir")
    x.equipo("falsario", "oficial", 21, corrector="correctores_falsos:de_vez_en_cuando")
    hora(f"empieza la carrera {conf['id'][:12]}…, en la época {epoca(empieza)}: tres equipos honrados, un tramposo y uno que pone notas falsas")
    nota = poner_nota(d, red, fred, R, k, x, conf, serv, a.puertos) if not subprocess.run([PUESTOS, "-c", "import reasoning_gym"], capture_output=True).returncode else None
    if not nota:
        print(f"  SIN PROBAR: la nota de una semana. {PUESTOS} no tiene Reasoning Gym", flush=True)
    vigilados = {n: p for n, p in x.ps.items() if n not in MALOS}  # a los otros los echan, y su programa termina

    def acabada():
        for n, p in vigilados.items():
            if p.poll() not in (None, 0):
                raise SystemExit(f"{n} se ha parado solo (código {p.returncode}):\n" + (x.d / f"{n}.txt").read_text(errors="replace")[-1500:])
        return x.mira("oficial").get("fin") and x.mira("de-fuera").get("fin")
    r.espera("la carrera acaba", acabada, 60 * MINUTOS + 240)
    acaba = time.time()
    registros = d / "registros"  # una copia, solo para mirar después qué dice la cadena: las cuentas no la usan
    shutil.copytree(x.d / "oficial", registros, ignore=shutil.ignore_patterns("aportes", "*.npy", "copias", "*.parte"))
    _, es = ps.cadena(registros, ps.eslabon((registros / "apuntes.jsonl").read_bytes().strip().split(b"\n")[-1])["id"])
    con = sorted({epoca(e["ms"] / 1000) for e in es if e["paso"]})
    suya = ps.semana_de(R, conf["relevo"]["desde"])
    pagan = sorted({suya} | ({nota["semana"]} if nota else set()))  # con nota manda la nota, sea de la semana que sea la carrera
    hora(f"la carrera acaba: {len(es)} apuntes, en las épocas {con}; es de la {suya}; la cadena echa a {sorted(quien[q] for e in es for q in e['fuera'])}")
    # Los puestos la han ido copiando. Se apagan las mesas y se borran sus carpetas: lo que falte lo tienen que tener ellos.
    url = [p["url"] for p in R["puestos"]]
    tienen = lambda u: any(c["id"] == conf["id"] and c["fin"] for c in json.loads(r.get(u + "/v1/carreras"))["carreras"])
    r.espera("los nueve puestos tienen la carrera entera", lambda: all(map(tienen, url)), 60)
    time.sleep(4)  # y lo que escribieron los equipos en el último paso
    for p in x.ps.values():
        p.kill()
        p.wait()
    for n in x.puertos:
        shutil.rmtree(x.d / n)
    hora("apagadas las dos mesas y borradas sus carpetas: los registros los tienen los puestos")

    # --- Se cierran las semanas ---
    ult = con[-1] + 1  # la siguiente a la última, ya sin carrera
    rehechas = {}

    def rehacer(e):
        """Con el otro programa, desde lo que enseña un puesto cada vez distinto."""
        y = r.corre([sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", fred, "--puesto", url[e % 9], "--epoca", e], mal=True, plazo=600)
        return "bien" if not y.returncode else (y.stdout[-600:] + y.stderr[-900:])

    def comprobar(e):
        """Con la orden que tiene cualquiera: baja lo firmado y los registros de los puestos, y lo compara con la cadena."""
        y = r.corre([red, "comprobar", "--red", fred, "--epoca", e, "--json"], mal=True, plazo=600)
        v = json.loads(y.stdout.strip().splitlines()[-1]) if not y.returncode else {}
        return v if v.get("coincide") and not v["sin_mirar"] else {"mal": y.stdout[-600:] + y.stderr[-600:]}
    comprobadas = {}
    for e in range(ult + 1):
        r.espera(f"se cierra la época {e}", lambda: k.leer("moneda", "proximaEpoca()") > e, 45 * dia + 7 * dia + 240, 0.5)
        rehechas[e], comprobadas[e] = rehacer(e), comprobar(e)
        t = r.get(f"{url[0]}/v1/epocas/{e}/resumen").decode()
        n = next(y for y in t.splitlines() if y.startswith("n ")).split()
        (d / f"resumen-{e}.txt").write_text(t)
        hora(f"época {e} pagada: por enseñar, {n[5]} fichas y {n[6]} de las {t.split(' u=')[1].split()[0]} unidades" + ("" if n[1] != "-" else " (sin carrera)") + ("" if rehechas[e] == "bien" else ". EL OTRO PROGRAMA NO COINCIDE"))

    # --- Lo que tiene que haber pasado ---
    print("\nLo que ha quedado:", flush=True)
    textos = {e: (d / f"resumen-{e}.txt").read_text() for e in range(ult + 1)}
    n = {e: next(y for y in t.splitlines() if y.startswith("n ")).split() for e, t in textos.items()}
    ensenan = {e: c2.columna(t, "e", 2) for e, t in textos.items()}
    r.paso("otro programa, escrito aparte, rehace las cuentas de todas las semanas desde los registros y le sale lo mismo que en la cadena", all(v == "bien" for v in rehechas.values()), "bien", {e: v for e, v in rehechas.items() if v != "bien"})
    r.paso("y a cualquiera, con la orden «red comprobar», también: lo mismo por enseñar y lo mismo por lo demás", all("mal" not in v for v in comprobadas.values()) and
           all([v["ensenado"][x] or "-" for x in ("carrera", "ultimo", "nota")] + [str(v["ensenado"][x]) for x in ("mejora", "fichas", "u")] + [str(v["ensenado"]["puesto"] or "-")] == n[e][1:] for e, v in comprobadas.items()), "lo de la cadena", comprobadas)
    r.paso("se paga por enseñar la semana en la que se abrió la carrera y la que tiene nota, y ninguna otra de las que siguió: la abrió el puesto 1", [e for e in n if n[e][1] != "-"] == pagan and {(n[e][1], n[e][7]) for e in pagan} == {(conf["id"], "1")} and
           any(int(n[e][6]) for e in pagan) and set(con) > set(pagan), pagan, {e: x[1:] for e, x in n.items()})
    # Con menos cuentas de las que pide la red (dos, en esta), esa semana no cobra nadie por enseñar.
    toca = lambda e, m: presupuesto(k, e) * 700 // 1000 * min(int(n[e][5]), META) * (10_000 + 3 * m) // (40_000 * META) if len(ensenan[e]) >= R["perfil"]["min_nodos_pago"] else 0
    r.paso("sin nota la mejora es cero: se crea la cuarta parte de lo que tocaría", all(n[e][3:5] == ["-", "0"] and int(n[e][6]) == toca(e, 0) for e in pagan if not nota or e != nota["semana"]), "la regla", n)
    if nota:
        e = nota["semana"]
        r.espera("aprobada", lambda: k.aprobado(f"rv1/nota/{e}"), 5)
        r.paso(f"en la semana {e}, que tiene nota, se crea según lo que ha mejorado: {nota['mejora'] / 1000:.2f} puntos", n[e][3:5] == [nota["sha256"], str(nota["mejora"])] and
               int(n[e][6]) == toca(e, nota["mejora"]) > 2 * toca(e, 0) > 0, "la regla", (n[e], nota))
    cobran = {quien.get(q, q) for v in ensenan.values() for q in v}
    r.paso("cobran los tres equipos honrados", set(HONRADOS) <= cobran, HONRADOS, cobran)
    r.paso("quien hace trampas no cobra nada", "tramposo" not in cobran and not k.leer("caja", "ganado(address)", dir_de["tramposo"]), "nada", cobran)
    falsas = {e: {quien[m["cuenta"]] for m in malas_de(d, conf["id"], 1000 * (gen + e * 7 * dia))} for e in pagan}
    echado = any(dir_de["falsario"] in e["fuera"] for e in es)
    r.paso("los puestos ven alguna nota falsa suya en una semana que se paga: si no, lo que sigue no probaría nada", any("falsario" in f for f in falsas.values()), "falsario, en alguna", (falsas, echado))
    r.paso("quien pone una nota falsa no cobra nada esa semana, aunque no le pillen al repasarle", not any(dir_de["falsario"] in ensenan[e] for e, f in falsas.items() if "falsario" in f), "nada en esas semanas", (falsas, ensenan))
    hora(f"a quien le han visto los puestos alguna nota falsa, por semanas: { {e: sorted(f) for e, f in falsas.items() if f} }" + ("; a quien las ponía le echó además un repaso" if echado else ""))
    r.paso("una semana sin carrera se cierra igual, con esa parte a cero", n[ult][1:] == ["-", "-", "-", "0", "0", "0", "-"] and "\np " in textos[ult], "a cero", n[ult])
    # Lo que tiene cada cuenta en su cartera, contra lo que dicen las cuentas.
    todos = {**{c: f"voluntario{i}" for i, c in enumerate(cuentas)}, **{q: m for q, m in quien.items() if m != "de-fuera"}}
    debe = {q: sum(c2.columna(t, "p", 3).get(q, 0) for t in textos.values()) for q in todos}
    r.espera("cobrado todo lo de esas semanas", lambda: all(k.leer("caja", "cobrada(uint32,address)", e, q) for e, t in textos.items() for q in c2.columna(t, "p", 3) if q in todos), 120)
    tiene = {q: k.leer("moneda", "balanceOf(address)", q) for q in todos}
    pagadas = [e for e in range(k.leer("moneda", "proximaEpoca()")) if k.raiz(e)]
    mas = {q: sum(c2.columna(r.get(f"{url[0]}/v1/epocas/{e}/resumen").decode(), "p", 3).get(q, 0) for e in pagadas if e > ult and k.leer("caja", "cobrada(uint32,address)", e, q)) for q in todos}
    r.paso("cada cuenta tiene en su cartera justo la suma de sus dos partes", all(tiene[q] == debe[q] + mas[q] for q in todos), "lo que dicen las cuentas", {todos[q]: (tiene[q], debe[q] + mas[q]) for q in todos if tiene[q] != debe[q] + mas[q]})
    for q, m in sorted(todos.items(), key=lambda z: -debe[z[0]]):
        por = sum(ensenan[e].get(q, 0) for e in ensenan)
        print(f"        {m:12s} {debe[q] / 1e18:12.2f} monedas de mentira; {por} fichas enseñando")
    sorteo_de_otra(d, red, fred, R, textos, ensenan, n, nota)
    if a.oficial and nota:
        oficial(d, red, fred, R, k, x, serv, a.puertos, quien)
    r.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "IA de los voluntarios, de mentira", "modelo que se enseña, minúsculo y al azar", f"un DIA de {a.dia} segundos"])


def sorteo_de_otra(d, red, fred, R, textos, ensenan, n, nota):
    """Con esta como red de prueba, el sorteo de los nueve puestos de otra: lo que enseñó y repasó cada cuenta sale de estas semanas ya pagadas, sin volver a comprobar ninguna carrera. Enseñar, solo lo de las que tuvieron nota."""
    dia, gen, s = R["perfil"]["dia"], R["contratos"]["genesis"], d / "sorteo"
    regla = {"v": 1, "perfil": "local", "desde": gen, "corte": gen + 7 * dia * len(textos), "dia": dia, "semanas": 1, "abren": [], "excluidas": [], "azar": "falso:otra", "ensayo": R["contratos"]["liquidador"].lower(), "espera": 34 * dia}
    for nombre, v in (("regla", regla), ("regla-mala", regla | {"desde": gen + dia})):
        (d / f"{nombre}.json").write_text(json.dumps(v))
    (d / "nadie").mkdir()
    time.sleep(2 * dia)  # a que salga el azar
    orden = lambda cual, *mas: r.corre([red, "silla", "sorteo", "--regla", d / f"{cual}.json", "--candidaturas", d / "nadie", "--salida", s, *mas], mal=True)
    x = orden("regla-mala", "--ensayo", fred)
    r.paso("si las semanas de las reglas no son las de la red de prueba, el sorteo no se hace, y dice cuáles son", x.returncode == 1 and str(gen) in x.stderr and not (s / "unidades.json").exists(), "que se niegue", x.stderr)
    x = orden("regla", "--carreras", d)
    r.paso("con esas reglas hace falta decir cuál es la red de prueba", x.returncode == 2 and "--ensayo" in x.stderr, "que lo pida", x.stderr)
    x = orden("regla", "--ensayo", fred)
    repasos = {}
    for l in (l.split() for t in textos.values() for l in t.splitlines()):
        if l[0] == "d" and l[5] != "0":
            repasos[l[3]] = repasos.get(l[3], 0) + 1
    quiero = {"v": 1, "semanas": [ensenan[e] if n[e][6] != "0" and n[e][3] != "-" else {} for e in sorted(textos)], "repasos": repasos}
    sale = json.loads((s / "unidades.json").read_text()) if (s / "unidades.json").exists() else {}
    r.paso("para el sorteo de otra red, lo que enseñó y repasó cada cuenta se lee de estas semanas pagadas", sale == quiero and any(quiero["semanas"]) == bool(nota), quiero, f"{sale} {x.stdout[-300:]}{x.stderr[-500:]}")
    otro = lambda: r.corre([sys.executable, "-B", RAIZ / "pruebas/sorteo2.py", s, "--ensayo", fred], mal=True)
    y = otro()
    r.paso("y el otro programa saca lo mismo, de los textos que se quedan con el sorteo y de la cadena", y.returncode == 0, "lo mismo", y.stdout + y.stderr)
    f = s / "semanas" / f"{next(e for e in sorted(textos) if ensenan[e])}.txt"
    f.write_text(f.read_text().replace("\ne 0x", "\ne 0y", 1))
    y = otro()
    r.paso("si alguien toca uno de esos textos, se nota", y.returncode and "no son las que se pagaron" in y.stderr, "que no cuadre", y.stdout + y.stderr)


def poner_nota(d, red, fred, R, k, x, conf, serv, puertos):
    """Lo que hace quien examina: prepara el examen de lo aprendido en la primera semana entera de la carrera, lo publica y pide a los puestos que aprueben su nota. Los dueños de los tres servidores
    lo permiten."""
    dia, gen, f = R["perfil"]["dia"], R["contratos"]["genesis"], x.d / "oficial/apuntes.jsonl"
    ls = lambda: [ps.eslabon(l) for l in f.read_bytes().split(b"\n")[:-1]] if f.exists() else []
    semana = int(r.espera("se cierra el primer paso", ls, 120)[0]["ms"] / 1000 - gen) // (7 * dia) + 1
    fin = gen + (semana + 1) * 7 * dia
    es = r.espera(f"acaba la semana {semana}", lambda: time.time() > fin and (y := ls()) and y[-1]["ms"] >= 1000 * fin and y, 14 * dia + 60)
    suyos = [e for e in es if e["ms"] < 1000 * fin]
    apunte, sabe = suyos[-1], x.d / f"oficial/copias/paso-{sum(e['paso'] for e in suyos):05d}/anadido/adapter_model.safetensors"  # lo que había aprendido al acabar ese paso
    shutil.copy(sabe, d / "aprendido.safetensors")
    ronda = int((fin - c2.GEN_DRAND) // c2.PERIODO) + 2  # la primera que sale con la semana ya acabada: las preguntas tienen que ser de después de lo aprendido
    r.espera("sale el azar de las preguntas", lambda: time.time() > c2.GEN_DRAND + (ronda - 1) * c2.PERIODO, 30)
    azar = hashlib.sha256(f"rv1/azar-falso\n{R['azar'][6:]}\n{ronda}".encode()).hexdigest()  # el de esta red de prueba
    r.corre([PUESTOS, "-B", RAIZ / "pruebas/examen_de_mentira.py", d / "examen", ronda, azar, 120], 120)
    publico, url = d / "publico", f"http://127.0.0.1:{puertos + 46}"
    y = subprocess.run([PUESTOS, "-B", "-m", "premios.nota", "preparar", d / "examen", publico / "nota", "--red", fred, "--semana", str(semana), "--carrera", conf["id"], "--apunte", apunte["id"],
                        "--despues", d / "aprendido.safetensors", "--donde", url + "/nota", "--ensayo"], cwd=RAIZ / "mejora", capture_output=True, text=True)
    if y.returncode:
        raise SystemExit("no se puede preparar la nota: " + y.stderr)
    b = (publico / "nota/nota.json").read_bytes()
    nota = json.loads(b) | {"sha256": h(b)}
    # Y una hinchada: el mismo examen, con una milésima más de la que sale.
    (publico / "nota/falsa.json").write_bytes(json.dumps(json.loads(b) | {"mejora": nota["mejora"] + 1}, separators=(",", ":"), ensure_ascii=False).encode())
    r.lanza("publico", [sys.executable, "-m", "http.server", puertos + 46, "--bind", "127.0.0.1", "--directory", publico], d)
    r.espera("publicada", lambda: r.get(url + "/nota/nota.json"), 20)
    yo, tarda = ["--red", fred, "--datos", d / "persona"], lambda: f"{(time.time() - fin) / dia:.0f} DIA después de acabar la semana"
    redacta = lambda q, por: (r.corre([red, "silla", "accion", "redactar", "nota", *yo, "--nota", publico / f"nota/{q}.json", "--direccion", f"{url}/nota/{q}.json", "--motivo", por, "--dias", 14,
                                       "--salida", d / f"accion-{q}.json"]).stdout)
    with ThreadPoolExecutor(2) as dos:
        buena, mala = dos.map(redacta, ("nota", "falsa"), ("El examen de la semana", "Una nota hinchada"))
    ojo = lambda t: next((l for l in t.splitlines() if "OJO" in l), "ningún aviso")
    r.paso("quien redacta la nota ve que los puestos la firmarían", "OJO" not in buena and f"Aprueba la nota de la semana {semana}" in buena, "sin avisos", f"{ojo(buena)}, {tarda()}")
    r.paso("una nota con una milésima más de la que sale no la firmaría nadie", "al repetir la cuenta salen" in ojo(mala), "un aviso", f"{ojo(mala)}, {tarda()}")
    for s in serv:
        (d / s / "decisiones.json").write_text(json.dumps({"permitidas": [json.loads((d / f"accion-{q}.json").read_text()) for q in ("nota", "falsa")]}))
    firman = lambda q: sum(len(z.get("firman") or ()) for z in json.loads(r.corre([red, "silla", "accion", "ver", d / f"accion-{q}.json", *yo, "--json"]).stdout)["acciones"])
    firmada("seis puestos repiten la cuenta y firman la nota", d / "accion-nota.json", lambda: firman("nota"), R)
    r.corre([red, "silla", "accion", "enviar", d / "accion-nota.json", *yo, "--paga", d / "clave-despliegue", "--si"])
    r.paso("y la hinchada, ninguno", firman("falsa") == 0, 0, firman("falsa"))
    hora(f"los puestos han repetido la cuenta de la nota de la semana {semana} y está anunciada, {tarda()}: mejora {nota['mejora'] / 1000:.2f} puntos")
    return nota


def firmada(que, accion, firman, R):
    """Espera a que seis puestos firmen una decisión antes de que caduque: después ya no la firma ninguno, y no dicen nada. Si no llegan, dice por qué no firma cada uno."""
    desde, caduca = time.time(), datetime.datetime.fromisoformat(json.loads(accion.read_text())["caduca"].replace("Z", "+00:00")).timestamp()
    while firman() < 6:
        if time.time() > caduca:
            for p in R["puestos"]:
                print(f"    {p['url']}: {[(a.get('por_que') or 'firma') for a in json.loads(r.get(p['url'] + '/v1/acciones'))['acciones']]}", flush=True)
            raise SystemExit(f"no llega a tiempo: {que}. Tenían {caduca - desde:.0f} s; en un ordenador lento, prueba con --dia 6 o más")
        time.sleep(0.5)
    hora(f"{que}: han tardado {time.time() - desde:.0f} s y tenían {caduca - desde:.0f}")


def oficial(d, red, fred, R, k, x, serv, puertos, quien):
    """Lo aprendido, ya con su nota aprobada, pasa a ser el modelo de todos con la acción de siempre. La carrera siguiente parte de ahí, y se paga."""
    dia, gen, url = R["perfil"]["dia"], R["contratos"]["genesis"], f"http://127.0.0.1:{puertos + 46}"
    yo, epoca = ["--red", fred, "--datos", d / "persona"], lambda t: int(t - gen) // (7 * dia)
    sabe = (d / "aprendido.safetensors").read_bytes()
    nota = json.loads((d / "publico/nota/nota.json").read_text())
    r.corre([red, "silla", "accion", "redactar", "mejora", *yo, "--carrera", nota["carrera"], "--direccion", url + "/vigencias/1", "--motivo", "Lo que ha aprendido la red", "--dias", 14, "--salida", d / "vigencia-1"])
    accion = d / "vigencia-1/accion.json"
    shutil.copytree(d / "vigencia-1/publicar", d / "publico/vigencias/1")
    vig = json.loads(accion.read_text())["vigencia"]
    r.espera("publicada", lambda: r.get(vig["direccion"]), 20)
    for s in serv:
        f = d / s / "decisiones.json"
        f.write_text(json.dumps({"permitidas": json.loads(f.read_text())["permitidas"] + [json.loads(accion.read_text())]}))
    firman = lambda: sum(len(z.get("firman") or ()) for z in json.loads(r.corre([red, "silla", "accion", "ver", accion, *yo, "--json"]).stdout)["acciones"])
    firmada("seis puestos firman el cambio", accion, firman, R)
    r.corre([red, "silla", "accion", "enviar", accion, *yo, "--paga", d / "clave-despliegue", "--si"])
    v = json.loads((d / "vigencia-1/publicar" / vig["sha256"]).read_text())
    man = json.loads((d / "vigencia-1/publicar" / v["trabajos"][0]["manifiesto"]).read_text())
    hora(f"anunciado el cambio: desde el turno {v['desde']}, el modelo de todos lleva lo aprendido ({man['parche']['archivo']})")
    r.espera("aprobado", lambda: k.aprobado("rv1/vigencia/1"), 20 * dia)
    r.espera("la red usa ya el modelo nuevo", lambda: json.loads(r.get(serv["a"]["url"] + "/v1/red"))["modelo"] == v["trabajos"][0]["manifiesto"], 40 * dia)
    cambio = epoca(time.time())
    hora(f"la red usa el modelo nuevo desde la época {cambio}")

    # --- Otra carrera, desde lo aprendido ---
    x.ps.clear()
    x.puertos = {"segunda": puertos + 21}
    r.espera("empieza una semana", lambda: (time.time() - gen) % (7 * dia) < dia / 2, 7 * dia + 30, 0.2)  # solo se paga en la suya: que le quede entera
    conf = crear(x.d, x.d / "segunda", cu.Cuenta.de_fichero(x.d / "oficial.clave").dir, minutos=0.8 * dia / 3, anadido=str(d / "aprendido.safetensors"))
    x.mesa("segunda", "oficial")
    x.hasta("la mesa abre", lambda: x.mira("segunda", "/cabeza"), 30)
    for i, n in enumerate(HONRADOS):
        shutil.rmtree(x.d / f"equipo-{n}", ignore_errors=True)
        x.equipo(n, "segunda", 10 + i)
    hora(f"empieza otra carrera, {conf['id'][:12]}…, desde lo aprendido en la primera")
    x.hasta("la segunda carrera acaba", lambda: x.mira("segunda").get("fin"), 240)
    es = [ps.eslabon(l) for l in (x.d / "segunda/apuntes.jsonl").read_bytes().strip().split(b"\n")]
    con, url0 = sorted({epoca(e["ms"] / 1000) for e in es if e["paso"]}), R["puestos"][0]["url"]
    suya = ps.semana_de(R, conf["relevo"]["desde"])
    hora(f"acaba, con {len(es)} apuntes en las épocas {con}; es de la {suya}")
    textos = {}
    for e in con:
        r.espera(f"se cierra la época {e}", lambda: k.leer("moneda", "proximaEpoca()") > e, 45 * dia + 7 * dia + 240, 0.5)
        textos[e] = r.get(f"{url0}/v1/epocas/{e}/resumen").decode()
        y = r.corre([sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", fred, "--puesto", R["puestos"][e % 9]["url"], "--epoca", e], mal=True, plazo=600)
        z = r.corre([red, "comprobar", "--red", fred, "--epoca", e], mal=True, plazo=600)
        r.paso(f"la época {e}, ya con el modelo nuevo, la rehacen el otro programa y «red comprobar»", not y.returncode and not z.returncode, "lo de la cadena", (y.stdout + y.stderr)[-500:] + (z.stdout + z.stderr)[-500:])
    n = {e: next(y for y in t.splitlines() if y.startswith("n ")).split() for e, t in textos.items()}
    r.paso("la carrera que sigue desde lo aprendido se paga en su semana", all((v[1] == conf["id"]) == (e == suya) for e, v in n.items()) and int(n[suya][6]) and conf["parte_de"] == man["parche"]["aprendido"] == h(sabe), conf["id"], n)
    r.paso("y los voluntarios siguen trabajando después del cambio", any("\nr " in t for e, t in textos.items() if e > cambio), "trabajos", {e: t.count("\nr ") for e, t in textos.items()})
    cobran = {quien.get(q, q) for t in textos.values() for q in c2.columna(t, "e", 2)}
    r.paso("cobran quienes han enseñado en ella", cobran and cobran <= set(HONRADOS), HONRADOS, cobran)


def clave_de(red, datos):
    """La clave de cobro de la cartera de un voluntario (m/44'/60'/0'/0/0), sacada de sus 12 palabras: así la misma persona trabaja y enseña con la misma cuenta."""
    palabras = re.findall(r"^\s*\d+\.?\s+([a-z]+)\s*$", r.corre([red, "cartera", "exportar", "--si", "--datos", datos]).stdout, re.M)
    x = hmac.digest(b"Bitcoin seed", hashlib.pbkdf2_hmac("sha512", " ".join(palabras).encode(), b"mnemonic", 2048), "sha512")
    k, c = int.from_bytes(x[:32], "big"), x[32:]
    for i in (44 + 2**31, 60 + 2**31, 2**31, 0, 0):
        px, py = cu._plano(cu._por_g(k))
        x = hmac.digest(c, (b"\0" + k.to_bytes(32, "big") if i >= 2**31 else bytes([2 + py % 2]) + px.to_bytes(32, "big")) + i.to_bytes(4, "big"), "sha512")
        k, c = (int.from_bytes(x[:32], "big") + k) % cu.N, x[32:]
    return f"{k:064x}"


def presupuesto(k, e):
    """Lo que el contrato dejaba crear esa semana."""
    return (10**27 - k.leer("moneda", "acunadoAntes(uint32)", e)) * (52 + 9 * min(e, 52)) // 3_120_000


def malas_de(d, carrera, desde):
    """Las notas falsas que encontró el primer servidor en los registros de una semana."""
    return [m for f in (d / "a").glob(f"*/carreras/{carrera}/semana-*-{desde}.json") for m in json.loads(f.read_text()).get("malas") or ()]


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))  # si la paran, que no deje nada en marcha
    try:
        main()
    finally:
        for x in CARRERA:
            for p in x.ps.values():
                p.kill()
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
