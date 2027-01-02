#!/usr/bin/env python3
"""¿Lo que aprende la red llega a la IA que contesta, sin nadie en medio? De principio a fin, con procesos de verdad.

 1. Tres servidores con los nueve puestos. Uno es «nuestro», y los otros dos, de otra gente: uno de estos contesta a personas. Tres voluntarios trabajan.
 2. Una carrera abierta, con la mesa de uno de nuestros puestos y otra de alguien de fuera. Enseñan tres equipos.
 3. Se examina lo aprendido en dos semanas: en la primera mejora y en la segunda no. Los puestos repiten las dos cuentas y aprueban las dos notas.
 4. Se apaga de golpe todo lo nuestro, y el sitio donde se había publicado todo, y se borra. Quedan los otros dos servidores, con seis puestos.
    Las notas y sus exámenes los siguen dando las otras puertas, y también una que llega nueva.
 5. Cualquiera redacta la mejora con el identificador de la carrera. Los seis puestos la comprueban y la firman. Tres trampas no cuelan: un fichero con un byte cambiado, lo que
    aprendió la carrera después y no ha examinado nadie, y lo de la nota que dice que no mejora.
 6. Pasa su aviso y los voluntarios, el árbitro y quien contesta bajan lo nuevo y pasan solos a trabajar y a contestar con ello. Una vecina que contesta no puede guardar el fichero: sigue contestando con
    la IA de antes, y dice que es esa, hasta que puede.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, un DIA dura 3 segundos, las respuestas de los exámenes son inventadas, el modelo al que se enseña
es minúsculo y con pesos al azar, y la IA que contesta es de mentira, aunque contesta distinto según lo que se le suma y no abre si le falta el fichero. La carrera, lo que aprende, los ficheros, las
notas, los contratos y los programas son los de verdad.

  /root/herr/venv-entrenar/bin/python pruebas/mejora_semanal.py [--red PROGRAMA] [--puertos 9601] [--dir CARPETA] [--conservar]
"""
import argparse, json, os, pathlib, shutil, signal, socket, subprocess, sys, time
from concurrent.futures import ThreadPoolExecutor

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "mejora")]
import semana_ensenada as sem  # noqa: E402  (con otro Python se queja él, y dice cuál hace falta)
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import ensayo_relevo as er  # noqa: E402
from premios import semana as ps  # noqa: E402

h, hora = sem.h, sem.hora
MINUTOS, VOLUNTARIOS, EQUIPOS = 2.0, 3, ("ana", "luis", "eva")


def hacia_fuera() -> str:
    """Una dirección de este ordenador que no sea 127.0.0.1. Con ella las puertas son como las de una red de prueba de verdad, sin https y sin ser de casa: lo aprendido se tiene que poder bajar igual."""
    try:
        with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as x:
            x.connect(("203.0.113.1", 9))  # no manda nada: solo se mira por dónde saldría
            return x.getsockname()[0]
    except OSError:
        return "127.0.0.1"


class Red:
    """La red de la prueba y lo que se le pregunta."""

    def __init__(s, a):
        s.a, s.d = a, pathlib.Path(a.dir or f"/tmp/mejora-semanal-{int(sem.t0)}").resolve()
        s.d.mkdir(parents=True)
        r.BASE, r.RPC = a.puertos, f"http://127.0.0.1:{a.puertos + 44}"
        s.red = pathlib.Path(a.red or s.d / "red").resolve()
        if not a.red:
            r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", s.red, "./cmd/red"], 900)
        s.yo, s.publico, s.sitio = [], s.d / "publico", f"http://127.0.0.1:{a.puertos + 46}"
        s.permitidas = []

    def montar(s):
        d, red, a = s.d, s.red, s.a
        r.lanza("anvil", [r.ANVIL, "--port", a.puertos + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
        r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
        s.serv, sitio = {}, hacia_fuera()
        for i, (n, p) in enumerate({"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items()):
            x = r.corre([red, "claves", "--id", n, "--datos", d / n, "--puestos", p])
            s.serv[n] = {"url": f"http://{sitio}:{a.puertos + i}", "publicas": json.loads(x.stdout), "pais": "ES"}
            r.rpc("anvil_setBalance", s.serv[n]["publicas"]["servicio"], hex(10**18))
        (d / "carrera").mkdir()
        s.x = sem.Carrera(d / "carrera")
        sem.CARRERA.append(s.x)
        er.modelo(s.x.d)
        vocabulario = (s.x.d / "base/tokenizer.json").read_bytes()
        sem.crear(s.x.d, s.x.d / "patron", "0x" + "0" * 40, minutos=9.0)
        receta = ps.ajustes((s.x.d / "patron/mesa.json").read_bytes())["receta"]
        falso = r.manifiesto_falso()  # la ficha del modelo, con licencia y diciendo cuál es: de eso depende cómo se llaman sus piezas en el motor
        falso["modelo"] |= {"origen": "solo-pruebas", "licencia": "Apache-2.0"}
        r.manifiesto_falso = lambda: falso | {"prohibidas": [0, 2, 105]}
        s.R, s.fred = se.red_de_empresa(d, red, s.serv, getattr(s.a, "dia", 3))
        (d / "ficheros/vocabulario.json").write_bytes(vocabulario)
        s.x.puertos = {"oficial": a.puertos + 21, "de-fuera": a.puertos + 22}
        s.R["perfil"]["ensenar"] = {"parte": 700, "meta": sem.META, "receta": receta, "vocabulario": h(vocabulario)}
        s.R["mesas"] = [s.x.url("oficial"), s.x.url("de-fuera")]
        s.R["arbitros"] = [s.serv["b"]["publicas"]["arbitro"]]  # arbitra y contesta un servidor que no es nuestro
        s.R["contestadores"][0] |= {"nodo": s.serv["b"]["publicas"]["nodo"].lower(), "clave_x": s.serv["b"]["publicas"]["clave_x"]}
        s.fred.write_text(json.dumps(s.R, indent=1))
        s.k, s.dia, s.gen = c2.Cadena(s.R), s.R["perfil"]["dia"], s.R["contratos"]["genesis"]
        s.yo = ["--red", s.fred, "--datos", d / "persona"]
        s.publico.mkdir()
        s.web = r.lanza("publico", [sys.executable, "-m", "http.server", a.puertos + 46, "--bind", "127.0.0.1", "--directory", s.publico], d)
        os.environ |= {"RED_PYTHON": sem.PUESTOS, "RED_MEJORA": str(RAIZ / "mejora"), "RED_CORRECTOR": "diminuto:corregir_a_suertes", "RED_PYTHONPATH": str(RAIZ / "mejora/entrenar/pruebas")}
        s.ps = {n: s.servidor(n, "no") for n in s.serv}
        s.vivos()
        for i in range(VOLUNTARIOS):
            r.corre([red, "cartera", "crear", "--datos", d / f"voluntario{i}", "--sin-contrasena"])
            r.lanza(f"voluntario{i}", [red, "nodo", "--red", s.fred, "--datos", d / f"voluntario{i}", "--huecos", 1, "--estado", "2s"], d)
        r.lanza("puente", [red, "puente", "--red", s.fred, "--datos", d / "cliente", "--puerto", r.BASE + 500], d)
        # Contesta también una vecina, y donde irían los modelos en su ordenador hay otra cosa: no se va a poder guardar nada ahí.
        r.corre([red, "contesta", "--clave", "--datos", d / "vecina"])
        (d / "vecina/modelos").write_text("ocupado")
        r.lanza("vecina", [red, "contesta", "--red", s.fred, "--datos", d / "vecina", "--responsable", "Vecina", "--contacto", "vecina@example.org", "--pais", "ES"], d)
        s.clave = r.espera("puente", lambda: next((x.split("=")[1].strip() for x in (d / "puente.log").read_text().splitlines() if "api_key" in x), None), 60)

    def servidor(s, n, solas):
        """`solas`: el ajuste de quien lleva ese servidor, si o no: que sus puestos firmen sin preguntarle las mejoras que lo cumplen todo."""
        return r.lanza("servidor-" + n, [s.red, "servidor", "--red", s.fred, "--datos", s.d / n, "--escucha", s.serv[n]["url"].split("//")[1], "--ficheros", s.d / "ficheros", "--sin-carreras", "--mejoras-solas", solas,
                                         *(["--arbitro", "--contesta"] if n == "b" else [])], s.d)

    def vivos(s):
        for n in s.serv:
            r.espera(f"servidor {n}", lambda: s.ps[n] is None or r.get(s.serv[n]["url"] + "/v1/salud") == b"ok", 90)

    def ajustar(s, n, solas):
        """Vuelve a arrancar un servidor con otro ajuste."""
        s.ps[n].adrede = True
        r.para(s.ps[n])
        s.ps[n] = s.servidor(n, solas)

    epoca = lambda s, t: int(t - s.gen) // (7 * s.dia)
    lee = lambda s, x: (s.d / f"{x}.log").read_text()

    def pregunta(s):
        """Lo que contesta la IA de la red a una persona, y con qué modelo."""
        f = json.loads(r.pedir_puente("GET", "/v1/models", s.clave).read())["data"][0]
        x = json.loads(r.pedir_puente("POST", "/v1/chat/completions", s.clave, {"model": f["id"], "max_tokens": 20, "messages": [{"role": "user", "content": "uno dos tres"}]}).read())
        return f["red"]["manifiesto"], x["choices"][0]["message"]["content"]

    def a_la_vecina(s):
        """El sha256 del manifiesto con el que contesta la vecina, según ella; vacío si no contesta."""
        o = ["--red", s.fred, "--datos", s.d / "cliente"]
        l = json.loads(r.corre([s.red, "responsables", "ver", "--json", *o], mal=True).stdout or "{}").get("responsables") or []
        x = [y["id"] for y in l if y["nombre"] == "Vecina"]
        y = r.corre([s.red, "preguntar", *o, "--responsable", x[0], "--json", "--fichas", 20, "uno dos tres"], mal=True) if x else None
        z = json.loads(y.stdout) if y and y.stdout else {}
        s.dijo = f"nada. Responsables que se ven: {[y['nombre'] for y in l]}; {z}; {y.stderr[-300:] if y else ''}"  # por qué no, si no contesta
        return z.get("modelo", "") if z.get("texto") else ""

    def accion(s, *o, mal=False):
        x = r.corre([s.red, "silla", "accion", *o], mal=mal)
        return x if mal else x.stdout

    def permitir(s, *acciones, en="abc"):
        """Lo que hace quien lleva cada servidor: permitir esas decisiones a sus puestos. Ellos las miran igual antes de firmar."""
        s.permitidas += [json.loads(pathlib.Path(x).read_text()) for x in acciones]
        for n in en:
            (s.d / n / "decisiones.json").write_text(json.dumps({"permitidas": s.permitidas}, ensure_ascii=False))

    def ver(s, accion):
        l = json.loads(s.accion("ver", accion, *s.yo, "--json"))["acciones"]
        return l[0] if l else {"estado": "", "firman": []}

    def por_que(s, puesto):
        """Lo que enseña un puesto de cada decisión que no firma."""
        l = json.loads(r.get(s.R["puestos"][puesto]["url"] + "/v1/acciones"))["acciones"]
        return {x["accion"]["motivo"]: x["por_que"] for x in l if x.get("por_que")}

    def aprobar(s, accion, que, n):
        """Espera n firmas, la anuncia y espera a que esté hecha. Los que quedan en marcha la hacen solos."""
        try:
            r.espera(f"{n} puestos firman: {que}", lambda: len(s.ver(accion).get("firman") or ()) >= n, 90)
        except SystemExit:
            print({i: s.por_que(i) for i in range(9)}, flush=True)
            raise
        s.accion("enviar", accion, *s.yo, "--paga", s.d / "clave-despliegue", "--si")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=9601)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    if subprocess.run([sem.PUESTOS, "-c", "import reasoning_gym"], capture_output=True).returncode:
        raise SystemExit(f"{sem.PUESTOS} no tiene Reasoning Gym, y sin él no se puede repetir la cuenta de una nota")
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    s = Red(a)
    s.montar()
    d, x, k = s.d, s.x, s.k
    antes = r.espera("contesta la IA de ahora", s.pregunta, 60)
    r.espera("contesta la vecina", lambda: s.a_la_vecina() == antes[0], 60)
    hora("tres servidores con los nueve puestos, tres voluntarios y alguien que pregunta")

    # --- La carrera ---
    (x.d / "oficial.clave").write_text(json.loads((d / "a/claves.json").read_text())["puestos"]["0"] + "\n")
    (x.d / "oficial.clave").chmod(0o600)
    conf = sem.crear(x.d, x.d / "oficial", cu.Cuenta.de_fichero(x.d / "oficial.clave").dir, minutos=MINUTOS)
    x.mesa("oficial", "oficial")
    x.hasta("la mesa abre", lambda: x.mira("oficial", "/cabeza"), 30)
    x.mesa("de-fuera", "de-fuera", ["oficial"])
    for i, n in enumerate(EQUIPOS):
        x.equipo(n, "oficial", 10 + i)
    hora(f"empieza la carrera {conf['id'][:12]}…, en la semana {s.epoca(time.time())}")

    # --- Dos exámenes: la primera semana entera mejora y la segunda no ---
    f = x.d / "oficial/apuntes.jsonl"
    ls = lambda: [ps.eslabon(l) for l in f.read_bytes().split(b"\n")[:-1]] if f.exists() else []
    primera = s.epoca(r.espera("se cierra el primer paso", ls, 120)[0]["ms"] / 1000) + 1
    notas = []
    for i, mal in enumerate((False, True)):
        notas.append(n := examinar(s, conf, ls, primera + i, mal))
        s.aprobar(n["accion"], f"la nota de la semana {n['semana']}", 6)
        hora(f"anunciada la nota de la semana {n['semana']}: con seguridad, mejora al menos {n['mejora'] / 1000:.2f} puntos")

    # --- Lo nuestro desaparece, a mitad de la carrera ---
    s.ps["a"].adrede = s.web.adrede = True
    r.para(s.ps["a"], signal.SIGKILL)
    r.para(s.web, signal.SIGKILL)
    x.ps["oficial"].kill()
    x.ps["oficial"].wait()
    pasos = sum(e["paso"] for e in ls())
    for q in (d / "a", x.d / "oficial", s.publico):
        shutil.rmtree(q)
    s.ps["a"] = None
    hora(f"en el paso {pasos}, apagado y borrado todo lo nuestro: el servidor con tres puestos, la mesa y el sitio donde se publicaron las notas y lo aprendido")
    r.espera("aprobadas las dos notas", lambda: all(k.aprobado(f"rv1/nota/{n['semana']}") for n in notas), 90)
    hora("aprobadas las dos notas: el aviso acaba igual, y las hacen los puestos que quedan")
    # Sin el fichero de una nota no se sabe cuánto se crea esa semana, y sin su examen nadie puede repetir la cuenta. Solo estaban en el sitio que se ha apagado.
    estan = lambda url: all(h(r.get(f"{url}/v1/ficheros/{q}")) == q for n in notas for q in (n["sha"], n["examen"]))
    r.espera("las otras dos puertas dan las notas y sus exámenes", lambda: all(estan(s.serv[n]["url"]) for n in "bc"), 30)
    r.paso("las notas y sus exámenes los siguen dando las puertas que quedan", True, "", "")
    url = s.serv["b"]["url"].rsplit(":", 1)[0] + f":{s.a.puertos + 3}"
    r.corre([s.red, "claves", "--id", "nueva", "--datos", d / "nueva"])
    nueva = r.lanza("servidor-nueva", [s.red, "servidor", "--red", s.fred, "--datos", d / "nueva", "--escucha", url.split("//")[1], "--ficheros", d / "ficheros", "--sin-carreras"], d)
    r.espera("una puerta que llega ahora consigue de las otras las notas y sus exámenes", lambda: estan(url), 60)
    r.paso("una puerta nueva, sin puestos, los consigue de las otras y los da también", True, "", "")
    nueva.adrede = True
    r.para(nueva)
    trampas(s, conf, notas)
    mejorar(s, conf, notas[0], antes)
    r.fin(d, a.conservar, sem.t0, ["cadena local", "azar de prueba", "respuestas de los exámenes, inventadas", "modelo que se enseña, minúsculo y al azar", "IA que contesta, de mentira", "un DIA de 3 segundos"])


def examinar(s, conf, ls, semana, mal):
    """Lo que hace quien examina: coge lo aprendido al acabar una semana, lo examina con preguntas nuevas, lo publica y pide a los puestos que aprueben su nota."""
    d, x, fin = s.d, s.x, s.gen + (semana + 1) * 7 * s.dia
    es = r.espera(f"acaba la semana {semana}", lambda: time.time() > fin and (y := ls()) and y[-1]["ms"] >= 1000 * fin and y, 21 * s.dia + 60)
    suyos = [e for e in es if e["ms"] < 1000 * fin]
    sabe = d / f"aprendido-{semana}.safetensors"
    shutil.copy(x.d / f"oficial/copias/paso-{sum(e['paso'] for e in suyos):05d}/anadido/adapter_model.safetensors", sabe)
    ronda = int((fin - c2.GEN_DRAND) // c2.PERIODO) + 2  # la primera que sale con la semana ya acabada
    r.espera("sale el azar de las preguntas", lambda: time.time() > c2.GEN_DRAND + (ronda - 1) * c2.PERIODO, 30)
    azar = sem.hashlib.sha256(f"rv1/azar-falso\n{s.R['azar'][6:]}\n{ronda}".encode()).hexdigest()
    r.corre([sem.PUESTOS, "-B", RAIZ / "pruebas/examen_de_mentira.py", d / f"examen-{semana}", ronda, azar, 120, *(["peor"] if mal else [])], 120)
    sitio, nota = f"{s.sitio}/nota-{semana}", s.publico / f"nota-{semana}/nota.json"
    y = subprocess.run([sem.PUESTOS, "-B", "-m", "premios.nota", "preparar", d / f"examen-{semana}", nota.parent, "--red", s.fred, "--semana", str(semana), "--carrera", conf["id"],
                        "--apunte", suyos[-1]["id"], "--despues", sabe, "--donde", sitio, "--ensayo"], cwd=RAIZ / "mejora", capture_output=True, text=True)
    if y.returncode:
        raise SystemExit("no se puede preparar la nota: " + y.stderr)
    accion = d / f"accion-nota-{semana}.json"
    t = s.accion("redactar", "nota", *s.yo, "--nota", nota, "--direccion", f"{sitio}/nota.json", "--motivo", f"El examen de la semana {semana}", "--dias", 12, "--salida", accion)
    if "OJO" in t:
        raise SystemExit("los puestos no firmarían la nota: " + t)
    s.permitir(accion)
    return json.loads(nota.read_bytes()) | {"accion": accion, "sabe": sabe.read_bytes(), "sha": h(nota.read_bytes())}


def redactar(s, donde, *mas, mal=False):
    """Redacta la mejora de una carrera y deja sus ficheros en las puertas de los dos servidores que quedan: en la carpeta de la que dan lo que quiere aprobar su dueño."""
    t = s.accion("redactar", "mejora", *s.yo, "--direccion", f"{s.serv['c']['url']}/v1/ficheros", "--dias", 14, "--salida", s.d / donde, *mas, mal=mal)
    if not mal:
        publicar(s, s.d / donde)
    return t


def publicar(s, carpeta):
    for n in "bc":
        f = next((s.d / n).glob("*/puestos*"), None) or next(x for x in (s.d / n).iterdir() if x.is_dir() and len(x.name) == 10)
        q = (f if len(f.name) == 10 else f.parent) / "ficheros"
        q.mkdir(exist_ok=True)
        for x in (carpeta / "publicar").iterdir():
            shutil.copy(x, q / x.name)


def trampas(s, conf, notas):
    """Lo que no cuela aunque quien lleva los servidores se lo permita a sus puestos sin mirarlo: cada puesto lo comprueba por su cuenta."""
    d, x = s.d, s.x
    buena, mala = notas
    # Dos de las trampas son con otra cosa aprendida: lo que aprendió la carrera después, que no ha examinado nadie, y lo de la nota que dice que no mejora.
    f = r.espera("la otra mesa sigue", lambda: sorted((x.d / "de-fuera/copias").glob("paso-*/anadido/adapter_model.safetensors"))[-1], 30)
    casos = {"Lo de después, sin nota": f.read_bytes(), "Lo de la nota que dice que no mejora": mala["sabe"]}
    with ThreadPoolExecutor(2) as dos:
        motores = list(dos.map(lambda k: del_conversor(s, f"conversor-{k}", list(casos.values())[k]), range(2)))
    t = redactar(s, "m-buena", "--carrera", conf["id"], "--motivo", "La buena, solo para copiarla")
    r.paso("cualquiera redacta la mejora con el identificador de la carrera, sin nada nuestro en marcha", "OJO" not in t and buena["despues"] in t, "sin avisos", t[-900:])
    q = d / "m-buena/publicar"
    v = json.loads((q / json.loads((d / "m-buena/accion.json").read_text())["vigencia"]["sha256"]).read_bytes())
    man = json.loads((q / v["trabajos"][0]["manifiesto"]).read_bytes())
    bueno, sabe = ((q / man["parche"][k]).read_bytes() for k in ("sha256", "aprendido"))
    # Las otras dos: lo examinado, pero con el fichero que abre el motor tocado. Quien lo hace cambia también su sha256 en la ficha, para que todo cuadre.
    n = len(bueno) - 64
    while bueno[n:n + 2] == bueno[n + 2:n + 4]:
        n -= 2
    falsas = {"Con dos números cambiados de sitio": bueno[:n] + bueno[n + 2:n + 4] + bueno[n:n + 2] + bueno[n + 4:], "Con un byte cambiado": bueno[:n] + bytes([bueno[n] ^ 1]) + bueno[n + 1:]}
    for n, (motivo, b) in enumerate(falsas.items()):
        trampa(s, f"t-motor-{n}", motivo, v, man, {"sha256": h(b)}, [b, sabe])
    for n, (motivo, otro) in enumerate(casos.items()):
        trampa(s, f"t-nota-{n}", motivo, v, man, {"sha256": h(motores[n]), "bytes": len(motores[n]), "aprendido": h(otro)}, [motores[n], otro])
    s.permitir(*[d / f"{n}/accion.json" for n in ("t-motor-0", "t-motor-1", "t-nota-0", "t-nota-1")], en="bc")
    esperan = {"Con dos números cambiados de sitio": "no lleva justo lo que se aprendió", "Con un byte cambiado": "no lleva justo lo que se aprendió", "Lo de después, sin nota": "eso no lo ha examinado nadie",
               "Lo de la nota que dice que no mejora": "el modelo no mejora"}
    quedan = [i for i in range(9) if i % 3]
    try:
        r.espera("los seis puestos dicen por qué no", lambda: all(all(q in s.por_que(i).get(m, "") for m, q in esperan.items()) for i in quedan), 60)
    except SystemExit:
        pass
    for m, q in esperan.items():
        dicen = [s.por_que(i).get(m, "la firma, o no dice nada") for i in quedan]
        r.paso(f"no cuela: {m[0].lower() + m[1:]}", all(q in y for y in dicen), q, dicen)
    r.paso("y nadie ha firmado ninguna", not any(s.ver(d / f"{n}/accion.json").get("firman") for n in ("t-motor-0", "t-motor-1", "t-nota-0", "t-nota-1")), "nadie", "alguien")
    s.permitidas = [q for q in s.permitidas if "nota" in q]
    s.permitir(en="bc")
    hora("cuatro trampas permitidas por quien lleva los servidores, y ningún puesto las firma")


# Lo aprendido, pasado al motor con el conversor de llama.cpp: el de aquí sale de otro programa.
CONVERSOR = """
import json, os, pathlib, sys, tempfile
from entrenar import convertir as c
sabe, base, sale = map(pathlib.Path, sys.argv[1:])
with tempfile.TemporaryDirectory() as t:
    t = pathlib.Path(t)
    (t / "adapter_model.safetensors").write_bytes(sabe.read_bytes())
    b = sabe.read_bytes()
    n = int.from_bytes(b[:8], "little")
    formas = {k: x["shape"] for k, x in json.loads(b[8:8 + n]).items() if k != "__metadata__"}
    r = next(x[0] for k, x in formas.items() if ".lora_A." in k)
    (t / "adapter_config.json").write_text(json.dumps({"base_model_name_or_path": "x", "bias": "none", "lora_alpha": 2 * r, "lora_dropout": 0.0, "peft_type": "LORA", "r": r,
        "target_modules": sorted({k.split(".")[-3] for k in formas}), "task_type": "CAUSAL_LM", "use_dora": False, "use_rslora": False}))
    c.convertir(t, base, os.environ.get("LLAMA_SRC", "/root/herr/llama-src"), sale)
"""


def del_conversor(s, donde, sabe):
    """El fichero del motor de algo aprendido, según el conversor de llama.cpp."""
    q = s.d / donde
    q.mkdir()
    (q / "sabe").write_bytes(sabe)
    y = subprocess.run([sys.executable, "-B", "-c", CONVERSOR, str(q / "sabe"), str(s.x.d / "base"), str(q / "motor")], cwd=RAIZ / "mejora", capture_output=True, text=True)
    if y.returncode:
        raise SystemExit("el conversor de llama.cpp falla: " + y.stderr[-1500:])
    return (q / "motor").read_bytes()


def trampa(s, donde, motivo, v, man, parche, grandes):
    """Una mejora con todo en regla menos lo que se le cambia: su ficha, su campaña, su vigencia y su acción."""
    d, q = s.d, s.d / donde / "publicar"
    q.mkdir(parents=True)
    escribir = lambda b: (q / h(b)).write_bytes(b) and h(b)
    for b in grandes:
        escribir(b)
    man = json.loads(json.dumps(man))
    man["parche"] |= parche
    man["parche"]["fuentes"] = [f"{s.serv['c']['url']}/v1/ficheros/{man['parche']['sha256']}"]
    m = escribir(json.dumps(man).encode())
    camp = json.loads((d / "m-buena/publicar" / v["trabajos"][0]["campana"]).read_bytes()) | {"manifiesto": m}
    c = escribir(json.dumps(camp).encode())
    vig = escribir(json.dumps(v | {"trabajos": [v["trabajos"][0] | {"campana": c, "manifiesto": m}]}, separators=(",", ":")).encode())
    a = json.loads((d / "m-buena/accion.json").read_text())
    a["vigencia"] |= {"sha256": vig, "direccion": f"{s.serv['c']['url']}/v1/ficheros/{vig}"}
    (d / donde / "accion.json").write_text(json.dumps(a | {"motivo": motivo}, ensure_ascii=False))
    publicar(s, d / donde)


def mejorar(s, conf, buena, antes):
    """Los dos servidores que quedan tienen puesto que firmen solos las que lo cumplen todo. Nadie da ninguna orden más."""
    d, k = s.d, s.k
    solas = [x for x in json.loads(s.accion("ver", *s.yo, "--json"))["acciones"] if x["que"].startswith("Aprueba la vigencia") and (x["estado"] != "por_firmar" or x.get("firman"))]
    r.paso("con el ajuste apagado, nadie firma ni propone ninguna por su cuenta", not solas, "ninguna", solas)
    for n in "bc":
        s.ajustar(n, "si")
    s.vivos()
    t = time.time()
    hora("los dos servidores que quedan, con el ajuste «mejoras-solas» puesto")
    v = lambda: [x for x in json.loads(s.accion("ver", *s.yo, "--json"))["acciones"] if "vigencia 1" in x["que"]]
    una = r.espera("seis puestos la firman y uno la anuncia", lambda: next((x for x in v() if x["estado"] in ("espera", "lista", "hecha")), None), 90)
    hora(f"mejora anunciada a los {time.time() - t:.0f} s, sin que la pida nadie: {una['motivo']}")
    r.espera("aprobada la mejora", lambda: k.aprobado("rv1/vigencia/1"), 60)
    ahora = r.espera("contesta la IA mejorada", lambda: (y := s.pregunta())[0] != antes[0] and y, 120)
    hora("quien contesta a personas ya lo hace con la mejorada")
    r.espera("la vecina se entera de que la red usa ya otra", lambda: "mientras, contesto con la de antes" in s.lee("vecina"), 60)
    dice = s.a_la_vecina()
    r.paso("a quien no ha podido bajarla no se le corta: contesta con la de antes, y dice que es esa", dice == antes[0], antes[0], dice or s.dijo)
    (d / "vecina/modelos").unlink()
    r.espera("la vecina pasa a la nueva en cuanto puede", lambda: s.a_la_vecina() == ahora[0], 90)
    hora("la vecina ya contesta también con la mejorada")
    man = json.loads(r.get(f"{s.serv['b']['url']}/v1/ficheros/{ahora[0]}"))
    p = man["parche"]
    r.paso("lo que se le ha sumado al modelo es lo que examinó la nota buena", p["aprendido"] == buena["despues"], buena["despues"], p)
    otro = h(del_conversor(s, "conversor-bueno", buena["sabe"]))
    r.paso("y el fichero del motor es, byte a byte, el que saca el conversor de llama.cpp", otro == p["sha256"], p["sha256"], otro)
    dan = {n: [h(r.get(f"{s.serv[n]['url']}/v1/ficheros/{q}")) == q for q in (p["sha256"], p["aprendido"])] for n in "bc"}
    r.paso("las dos puertas dan el fichero del motor y lo aprendido, para quien conteste y para la carrera siguiente", all(map(all, dan.values())), "los dos", dan)
    r.espera("los voluntarios pasan solos a la mejorada", lambda: all("la red usa ya otra IA" in s.lee(f"voluntario{i}") for i in range(VOLUNTARIOS)), 60)
    tienen = [h(f.read_bytes()) for i in range(VOLUNTARIOS) for f in (d / f"voluntario{i}/modelos").glob("*.gguf")]
    r.paso("cada voluntario se ha bajado el fichero, con el sitio donde se publicó apagado", tienen == [p["sha256"]] * VOLUNTARIOS, "los tres", tienen)
    hechos = lambda i: next((int(m) for m in sem.re.findall(r"pendiente de comprobar: ([0-9]+) tareas", s.lee(f"voluntario{i}"))[::-1]), 0)
    van = [hechos(i) for i in range(VOLUNTARIOS)]
    r.espera("y siguen trabajando", lambda: all(hechos(i) > van[i] for i in range(VOLUNTARIOS)), 60)
    r.paso("los voluntarios entregan trabajos hechos con la mejorada", True, "", "")
    hora("los voluntarios trabajan con ella")


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))  # si la paran, que no deje nada en marcha
    try:
        main()
    finally:
        for x in sem.CARRERA:
            for p in x.ps.values():
                p.kill()
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
