"""Las carreras salen solas: dos servidores con los nueve puestos, dos personas que enseñan, y ninguna orden de nadie.

    /root/herr/venv-entrenar/bin/python pruebas/carreras_solas.py [--programa RED] [--dir CARPETA] [--dia 12]        unos cuatro minutos
    … pruebas/carreras_solas.py --se-adelanta   dos minutos: un puesto que esa semana va el último abre la suya antes que nadie. La abre el que va antes, y todos pasan a ella
    … pruebas/carreras_solas.py --grande        minuto y medio: solo que sale la carrera del modelo grande, con lo que la red ha aprendido de verdad, el azar de drand y la receta que se paga

 1. Se encienden los dos servidores. El puesto al que le toca por sorteo abre una carrera, desde lo que la red ya ha aprendido, y el otro servidor la sigue y la copia.
 2. Dos personas ponen «red ensena», sin decir en qué mesa: la encuentran preguntando a las puertas.
 3. La carrera acaba con su semana. Sale otra sola, que sigue desde donde acabó la primera, y los dos equipos pasan a ella.
 4. A mitad de esa, SIGKILL al servidor que la abrió. La mesa del otro toma el mando, los equipos siguen y la carrera acaba.
 5. El servidor que queda abre la siguiente cuando le toca.

SIMULACIÓN en una sola máquina. De mentira: la cadena, que es una copia local (anvil); el azar; el modelo, minúsculo y con pesos al azar; los pasos, de dos segundos; y las semanas, que duran
minuto y medio. El programa, los contratos y el código de Python que lleva dentro son los de verdad.
"""

from __future__ import annotations

import argparse
import functools
import hashlib
import http.server
import json
import os
import re
import signal
import subprocess
import sys
import threading
import time
import urllib.request
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[1]
MEJORA = RAIZ / "mejora"
sys.path[:0] = [str(RAIZ / "pruebas"), str(MEJORA), str(MEJORA / "entrenar" / "pruebas")]
sys.dont_write_bytecode = True

import recorrido as r  # noqa: E402
from ensenar import Prueba, mira, vivos  # noqa: E402
from enjambre import cadena as ca  # noqa: E402
from enjambre import ensayo_relevo as er  # noqa: E402
from enjambre import mesa as ms  # noqa: E402
from enjambre import paquetes as pq  # noqa: E402
from premios import semana as ps  # noqa: E402

h = lambda b: hashlib.sha256(b).hexdigest()
PUESTOS = {"a": "0,2,4,6,8", "b": "1,3,5,7"}


class Callado(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *_):
        pass


def red_nueva(d: Path, red: Path, serv: dict, man: dict, dia: int, ensenar: dict, perfil="ensayo-cerrado") -> Path:
    """Contratos definitivos con la moneda de ensayo y semanas cortas, y su red.json."""
    f, empresa = d / "ficheros", "0x" + os.urandom(20).hex()
    f.mkdir()
    (d / "paga").write_text(r.CLAVE_ANVIL)
    (d / "paga").chmod(0o600)
    (d / "altas.json").write_text(json.dumps(serv))
    sillas = [None] * 9
    for s in serv.values():
        for n, x in s["publicas"]["puestos"].items():
            sillas[int(n)] = x
    r.corre([red, "desplegar", "--perfil", perfil, "--dia", dia, "--rpc", r.RPC, "--clave-fichero", d / "paga", "--asientos", ",".join(sillas), "--empresa", empresa, "--salida", d / "contratos.json", "--si"], 120)
    banco = "".join(json.dumps({"id": f"prueba-{i:04d}", "familia": "prueba", "idioma": "es", "enunciado": f"{i} + {i + 3}", "corrector": "numero", "parametros": {"valor": 2 * i + 3},
                                "procedencia": {"fuente": "solo para probar la red"}, "nunca_entrenar": True}, ensure_ascii=False) + "\n" for i in range(40)).encode()
    m = json.dumps(man, ensure_ascii=False).encode()
    c = json.dumps({"v": 1, "nombre": "prueba local", "tipo": "intentos", "banco": h(banco), "n": 40, "intentos": 2, "max_fichas": 96, "manifiesto": h(m), "desde": 0}).encode()
    for n, b in (("banco.jsonl", banco), ("manifiesto.json", m), ("campana.json", c), ("vocabulario.json", (d / "base/tokenizer.json").read_bytes())):
        (f / n).write_bytes(b)
    sal = d / "red.json"
    r.corre([sys.executable, "-B", RAIZ / "despliegue/componer.py", "--contratos", d / "contratos.json", "--servidores", d / "altas.json", "--manifiesto", f / "manifiesto.json", "--campana", f / "campana.json",
             "--rpc", r.RPC, "--azar", "drand", "--empresa", empresa, "--responsable", "Prueba local", "--contacto", "prueba@localhost", "--contestan", "a", "--arbitros", serv["a"]["publicas"]["arbitro"], "--salida", sal])
    R = json.loads(sal.read_text())
    R["perfil"] |= {"nombre": "local", "ensenar": ensenar | {"vocabulario": h((f / "vocabulario.json").read_bytes())}}
    R["azar"] = "falso:solas"
    sal.write_text(json.dumps(R, indent=1, ensure_ascii=False))
    return sal


def acaba_bien(x: Prueba) -> int:
    print("\n" + ("TODO BIEN" if not x.mal else f"HAY {x.mal} COSAS MAL") + f" en {time.monotonic() - x.t0:.0f} s. Registros en {x.d}", flush=True)
    return int(x.mal > 0)


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--programa", type=Path, help="el programa ya hecho con -tags pruebas; si no se dice, se compila")
    p.add_argument("--dir", type=Path)
    p.add_argument("--dia", type=int, default=12, help="segundos de un DIA de los contratos; una semana son siete")
    p.add_argument("--grande", action="store_true", help="con la ficha del modelo grande y sin equipos: que se abra y se siga lo que se abrirá en la red de verdad. Baja 77 MB, y 120 más la primera vez")
    p.add_argument("--perdida", action="store_true", help="dos minutos: el servidor que abre la carrera se va para siempre en el primer paso, cuando nadie puede relevarlo, y sale otra")
    p.add_argument("--se-adelanta", action="store_true", help="dos minutos: un puesto abre a mano antes de que le toque, y no se queda con la semana")
    a = p.parse_args()
    d = (a.dir or Path(f"/tmp/carreras-solas-{int(time.time())}")).resolve()
    d.mkdir(parents=True)
    red = a.programa and a.programa.resolve()
    if not red:
        red = d / "red"
        subprocess.run(["go", "build", "-tags", "pruebas", "-o", red, "./cmd/red"], cwd=RAIZ, check=True)
    x = Prueba(d, red)
    try:
        return grande(x) if a.grande else probar(x, 42 if a.perdida else a.dia, a.perdida, a.se_adelanta)
    finally:
        for q in [*x.ps.values(), *r.vivos]:
            if q.poll() is None:
                q.terminate()
        for q in [*x.ps.values(), *r.vivos]:
            try:
                q.wait(30)
            except subprocess.TimeoutExpired:
                q.kill()


def grande(x: Prueba) -> int:
    """La carrera de la red de verdad: el Python que baja el programa, la ficha del modelo grande, lo aprendido, 24.000 ejercicios nuevos con drand y la receta de receta.json."""
    d, red, ps_ = x.d, x.red, er.puertos_libres()
    P = {n: next(ps_) for n in ("cadena", "a", "b", "mesa-a", "mesa-b")}
    r.RPC = f"http://127.0.0.1:{P['cadena']}"
    er.modelo(d)  # solo por el vocabulario, que aquí no se usa
    man = json.loads((RAIZ / "spec/manifiestos/qwen3.6-35b-a3b-red-1.json").read_text())
    receta = json.loads((MEJORA / "datos/grande/receta.json").read_text())["receta"]
    r.lanza("anvil", [r.ANVIL, "--port", P["cadena"], "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    serv = {}
    for s, cuales in PUESTOS.items():
        serv[s] = {"url": f"http://127.0.0.1:{P[s]}", "publicas": json.loads(r.corre([red, "claves", "--id", s, "--datos", d / s, "--puestos", cuales]).stdout), "pais": "ES"}
        r.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    fred = red_nueva(d, red, serv, man, 120, {"parte": 700, "meta": 6000, "receta": receta})
    R = json.loads(fred.read_text()) | {"azar": "drand"}
    fred.write_text(json.dumps(R, indent=1, ensure_ascii=False))
    ligero = os.environ.get("PYTHON_LIGERO") or next(iter(json.loads(subprocess.run([sys.executable, "-c", "import json,glob;print(json.dumps(glob.glob('/root/.local/share/red/ensenar/python-ligero-*/bin/python3.12')))"],
                                                                                     capture_output=True, text=True).stdout)), "")
    if not ligero:
        raise SystemExit("di con PYTHON_LIGERO dónde está el Python que baja «red ensena --probar»")
    (d / "carreras.json").write_text(json.dumps({"Python": ligero, "Turno": 10, "Disco": 2 * 10**9}))
    os.environ |= {"RED_CARRERAS": str(d / "carreras.json"), "RED_PYTHON": ligero, "RED_MEJORA": str(MEJORA), "NO_PROXY": "127.0.0.1", "no_proxy": "127.0.0.1"}
    u = {s: f"http://127.0.0.1:{P['mesa-' + s]}" for s in serv}
    for s, v in serv.items():
        x.lanza(s, "servidor", "--red", fred, "--datos", d / s, "--escucha", v["url"].split("//")[1], "--ficheros", d / "ficheros", "--puerto-mesa", P["mesa-" + s])
    abre = urllib.request.build_opener(urllib.request.ProxyHandler({})).open
    def suya(s):
        try:
            return json.loads(abre(u[s] + "/config", timeout=10).read())
        except (OSError, ValueError):
            return {}
    for s in u:
        c = x.hasta(f"el servidor {s} lleva una carrera", lambda: mira(u[s]) and suya(s), 240, list(u))
        x.dice(f"el servidor {s} lleva la carrera {c['id'][:12]}, «{c['nombre']}»")
    # Con turnos de diez segundos, mientras uno la abre le llega el turno a otro. Tienen que acabar en la misma sin que nadie haga nada.
    y = x.hasta("los dos llevan la misma", lambda: (c := suya("a")).get("id") and c["id"] == suya("b").get("id") and c, 90, list(u))
    x.dice(f"los dos llevan la misma, {y['id'][:12]}")
    x.nota("es justo de las que paga la red", ps.ajustes(json.dumps(y, ensure_ascii=False).encode())["receta"] == receta, receta[:12] + "…")
    x.nota("parte de lo que la red ha aprendido de verdad", y["parte_de"] == man["parche"]["aprendido"], y["parte_de"][:12] + "…")
    x.nota("con ejercicios nuevos y el azar de drand", y["ejercicios"] == 23200 and y["nombre"].startswith("ronda ") and y["relevo"]["azar"] == "drand", f"{y['ejercicios']} ejercicios, {y['nombre']}")
    x.nota("con pasos de un minuto, porque aquí la semana es corta", y["ajustes"]["segundos"] == 60 and y["relevo"]["hasta"] > 0)
    pid = [int(f.parent.name) for f in Path("/proc").glob("[0-9]*/environ") if any(f"RED_MESA_EN={d / s}".encode() in leer(f) for s in u) and b"enjambre.mesa" in leer(f.with_name("cmdline"))]
    mb = [int(re.search(r"VmRSS:\s+(\d+)", (Path("/proc") / str(q) / "status").read_text())[1]) // 1024 for q in pid]
    print(f"        memoria de cada mesa, recién abierta: {mb} MB", flush=True)
    for s in u:
        x.ps[s].terminate()
    x.nota("se cierran en orden", not any(x.ps[s].wait(60) for s in u))
    return acaba_bien(x)


def leer(f: Path) -> bytes:
    try:
        return f.read_bytes()
    except OSError:
        return b""


def se_pierde(x: Prueba, abre: str, otro: str, c1: dict, u: dict, juntas, con_trabajo) -> int:
    """La que manda se va para siempre en los primeros pasos, sin trabajo comprobado de nadie: no hay relevo que valga (enjambre/cadena.py). La carrera se deja y sale otra."""
    x.hasta("se cierra un paso, y el otro servidor lo tiene", lambda: mira(u[otro]).get("paso", 0) >= 1, 60, ["a", "b", "ana", "luis"])
    x.ps[abre].kill()
    x.ps[abre].wait()
    comprobado = [n for n, q in mira(u[otro]).get("equipos", {}).items() if q.get("buenos")]
    x.dice(f"SIGKILL al servidor {abre}, que la abrió, en el paso {mira(u[otro]).get('paso')}. No va a volver")
    x.nota("no había trabajo comprobado de nadie", not comprobado, str(comprobado or ""))
    t, siguen = time.monotonic(), [otro, "ana", "luis"]
    c2 = x.hasta("el otro servidor la deja y abre otra", lambda: juntas([c1["id"]]), 150, siguen)
    x.nota("la ha abierto un puesto suyo, y no antes del plazo en el que la otra podía volver", 45 < time.monotonic() - t, f"a los {time.monotonic() - t:.0f} s: {c2['id'][:12]}")
    x.hasta("los dos equipos pasan a ella", lambda: con_trabajo(otro, 3), 120, siguen)
    x.dice(f"ana y luis ya aportan en ella, a los {time.monotonic() - t:.0f} s")
    return acaba_bien(x)


def orden_de(R: dict, e: int) -> list[int]:
    """Los nueve puestos, contados desde 0, por el orden de esa semana (interno/libro/orden.go): el primero, el que va antes. Con el azar de pruebas."""
    semana = 7 * R["perfil"]["dia"]
    ronda = (R["contratos"]["genesis"] + e * semana - min(semana // 20, 3 * 3600) - 1692803367) // 3 + 1  # drand: la primera, y cada tres segundos
    azar = h(f"rv1/azar-falso\n{R['azar'].split(':', 1)[1]}\n{ronda}".encode())
    return sorted(range(9), key=lambda i: h(f"rv1/carreras/semana\n{azar}\n{i}".encode()))


def se_adelanta(x: Prueba, R: dict, fred: Path, P: dict, ops: list, amb: list, conf_de, juntas, con_trabajo, puesto_de: dict, cuenta: dict) -> int:
    """Quien abre siempre antes que nadie no se queda con las semanas de los demás: aquí, el puesto que esa semana va el último, medio minuto antes de que empiece la red."""
    d, orden = x.d, orden_de(R, 0)
    suyo, de = orden[-1], next(s for s, l in PUESTOS.items() if str(orden[-1]) in l.split(","))
    (d / "mesa-malo.json").write_text(json.dumps({"Python": sys.executable, "Env": amb}))
    x.lanza("malo", "mesa", "--red", fred, "--datos", d / "malo", "--url", f"http://127.0.0.1:{P['mesa-malo']}", "--abrir", "--puesto", suyo + 1, "--claves", d / de, "--si", "--prueba", d / "mesa-malo.json", "--", *ops)
    todos = ["a", "b", "ana", "luis", "malo"]
    mala = x.hasta("se abre la del que se adelanta", lambda: conf_de("malo"), 40, todos)
    x.nota("es la del puesto que va el último, y todavía no ha empezado la semana", puesto_de[mala["relevo"]["primera"]][1] == suyo and time.time() < R["contratos"]["genesis"], f"puesto {suyo + 1}; el orden es {[i + 1 for i in orden]}")
    x.hasta("la gente entra en ella, que es la única que hay, y los servidores la siguen", lambda: con_trabajo("malo", 1) and juntas(), 45, todos)
    x.dice(f"ana y luis enseñan en {mala['id'][:12]}, y los dos servidores la siguen")
    buena = x.hasta("la abre el puesto que va antes, y los dos servidores pasan a ella", lambda: juntas([mala["id"]]), max(0, R["contratos"]["genesis"] - time.time()) + 60, todos)
    s1, n1 = puesto_de[buena["relevo"]["primera"]]
    x.nota("es la del que va el primero", n1 == orden[0], f"puesto {n1 + 1}, del servidor {s1}, {time.time() - R['contratos']['genesis']:.0f} s después de empezar la semana")
    x.nota("la abrió sabiendo que había otra", "va antes que el que" in x.texto(s1))
    x.hasta("la gente se pasa a ella", lambda: con_trabajo(s1, 2), 90, todos)
    x.nota("y la del que se adelantó se queda sin nadie", mira(f"http://127.0.0.1:{P['mesa-malo']}").get("vivos", []) == [] or not any(n in mira(f"http://127.0.0.1:{P['mesa-malo']}")["vivos"] for n in cuenta.values()))
    x.dice(f"ana y luis enseñan ya en {buena['id'][:12]}, {time.time() - R['contratos']['genesis']:.0f} s después de empezar la semana")
    return acaba_bien(x)


def probar(x: Prueba, dia: int, perdida=False, adelanta=False) -> int:
    d, red = x.d, x.red
    print(__doc__[__doc__.index("SIMULACIÓN"):].strip().replace("\n", " "), flush=True)
    er.modelo(d)
    ps_ = er.puertos_libres()
    P = {n: next(ps_) for n in ("cadena", "sitio", "a", "b", "mesa-a", "mesa-b", "mesa-malo")}
    r.RPC = f"http://127.0.0.1:{P['cadena']}"
    # Lo que la red ya ha aprendido: un añadido cualquiera para este modelo. Se baja del mismo sitio que el fichero del motor, con su sha256 por nombre.
    serie = json.loads((MEJORA / "datos/grande/de_serie.json").read_text())["ajustes"]
    aj = {k: ms.AJUSTES[k] for k in serie} | {k: v for k, v in er.AJUSTES.items() if k != "minutos"} | {"equipos_al_empezar": 1, "repasar_cada": 2, "copia_cada": 5}  # lo de serie es para el modelo grande
    aj["lr"] = 3e-6  # cien veces menos que en otras pruebas: son dos carreras seguidas, y si el modelo minúsculo aprende de verdad lo acierta todo y ya no hay nada que repasar
    conf = json.loads((d / "base/config.json").read_text())
    from entrenar import modelos
    formas = {n: tuple(f) for n, f in modelos.tensores_peft(conf, "todo", 16).items()}
    sabe = pq.guardar_copia(pq.plano_inicial(formas, b"\5" * 32), formas, d / "sitio", "solo-pruebas", 16, 32)
    (d / "sitio/adapter_model.safetensors").rename(d / "sitio" / sabe)
    threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", P["sitio"]), functools.partial(Callado, directory=str(d / "sitio"))).serve_forever, daemon=True).start()
    man = r.manifiesto_falso() | json.loads((d / "man.json").read_text())
    man["modelo"] = r.manifiesto_falso()["modelo"] | man["modelo"] | {"licencia": "MIT"}
    man["parche"] = {"tipo": "lora", "archivo": "aprendido.gguf", "bytes": 1, "sha256": "1" * 64, "escala": "1.0", "fuentes": [f"http://127.0.0.1:{P['sitio']}/aprendido.gguf"], "etiqueta": "L1", "aprendido": sabe}
    ops = ["--config", d / "base/config.json", "--banco", d / "banco.jsonl", "--lista", d / "lista.jsonl", "--relevo", json.dumps(er.RELEVO | {"joven": 0}), *[y for n, v in aj.items() for y in ("--" + n.replace("_", "-"), v)]]
    ops = [str(o) for o in ops]
    # La receta que paga esta red: la de una carrera con esos ajustes encima de los de serie, como hace el programa.
    (d / "man-red.json").write_bytes(json.dumps(man, ensure_ascii=False).encode())
    subprocess.run([sys.executable, "-m", "enjambre.mesa", "crear", "--carpeta", d / "patron", "--manifiesto", d / "man-red.json", "--azar", "00" * 32, *[str(y) for n, v in serie.items() for y in ("--" + n.replace("_", "-"), v)],
                    *[json.dumps(json.loads(o) | {"primera": "0x" + "0" * 40}) if o.startswith("{") else o for o in ops]], cwd=MEJORA, check=True, capture_output=True, env=os.environ | {"PYTHONPATH": str(MEJORA / "entrenar/pruebas")})
    receta = ps.ajustes((d / "patron/mesa.json").read_bytes())["receta"]

    r.lanza("anvil", [r.ANVIL, "--port", P["cadena"], "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    serv = {}
    for s, cuales in PUESTOS.items():
        serv[s] = {"url": f"http://127.0.0.1:{P[s]}", "publicas": json.loads(r.corre([red, "claves", "--id", s, "--datos", d / s, "--puestos", cuales]).stdout), "pais": "ES"}
        r.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    fred = red_nueva(d, red, serv, man, dia, {"parte": 700, "meta": 6000, "receta": receta})
    R = json.loads(fred.read_text())
    gen, semana = R["contratos"]["genesis"], 7 * dia
    puesto_de = {q["publicas"]["puestos"][n].lower(): (s, int(n)) for s, q in serv.items() for n in q["publicas"]["puestos"]}
    amb = ["OMP_NUM_THREADS=1", f"PYTHONPATH={MEJORA / 'entrenar' / 'pruebas'}"]
    (d / "carreras.json").write_text(json.dumps({"Python": sys.executable, "Env": amb, "Crear": ops, "Turno": 4}))
    os.environ |= {"RED_CARRERAS": str(d / "carreras.json"), "RED_PYTHON": "/root/herr/venv-grande/bin/python", "RED_MEJORA": str(MEJORA), "RED_CORRECTOR": "diminuto:corregir_a_suertes",
                   "RED_PYTHONPATH": str(MEJORA / "entrenar/pruebas"), "NO_PROXY": "127.0.0.1", "no_proxy": "127.0.0.1"}
    u = {s: f"http://127.0.0.1:{P['mesa-' + s]}" for s in serv}
    for s, v in serv.items():
        x.lanza(s, "servidor", "--red", fred, "--datos", d / s, "--escucha", v["url"].split("//")[1], "--ficheros", d / "ficheros", "--puerto-mesa", P["mesa-" + s])
    x.dice(f"dos servidores, con los puestos {PUESTOS}; una semana dura {semana} s y va por el segundo {time.time() - gen:.0f}. Nadie ha abierto ninguna carrera")
    # Quien pone las notas de ana se puede atascar un minuto y medio: es como un lote largo, de los que con el modelo grande duran media hora.
    (d / "atasco.py").write_text("import os, time\nfrom diminuto import corregir_a_suertes\n\n\ndef corregir(e, t):\n    if os.path.exists(os.environ['ATASCO']):\n        time.sleep(90)\n"
                                 "    return corregir_a_suertes(e, t)\n")
    for i, n in enumerate(("ana", "luis")):
        f = d / f"equipo-{n}.json"
        suyo = [amb[0], f"{amb[1]}:{d}", f"ATASCO={d / 'atasca-a-ana'}"] if n == "ana" else amb
        f.write_text(json.dumps({"Python": sys.executable, "Env": [*suyo, f"ENJAMBRE_DESDE=127.0.{20 + i}.1"], "Busca": 1.5,
                                 "Args": ["--base", str(d / "base"), "--filas", "16", "--lote", "8", "--maximo", "24", "--tipo", "f32", "--cpu", "--corrector", "atasco:corregir" if n == "ana" else "diminuto:corregir_a_suertes"]}))
        x.lanza(n, "ensena", "--red", fred, "--datos", d / n, "--si", "--prueba", f)
    todos = ["a", "b", "ana", "luis"]
    cuenta = {n: x.hasta(f"{n} dice su cuenta", lambda n=n: re.search(r"cuenta (0x[0-9a-f]{40})", x.texto(n)), 60, todos)[1] for n in ("ana", "luis")}

    def conf_de(s):
        try:
            with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(f"http://127.0.0.1:{P['mesa-' + s]}/config", timeout=3) as q:
                return json.loads(q.read())
        except (OSError, ValueError):
            return {}

    def juntas(menos=()):
        """La carrera que llevan los dos servidores, si es la misma y es nueva."""
        c = {s: conf_de(s) for s in u if x.ps[s].poll() is None}
        ids = {y.get("id") for y in c.values()}
        return len(ids) == 1 and None not in ids and not ids & set(menos) and next(iter(c.values()))

    def con_trabajo(s, pasos=3):
        e = mira(f"http://127.0.0.1:{P['mesa-' + s]}")
        return e.get("paso", 0) >= pasos and all(e["equipos"].get(c, {}).get("aportes") for c in cuenta.values()) and e

    if adelanta:
        return se_adelanta(x, R, fred, P, ops, amb, conf_de, juntas, con_trabajo, puesto_de, cuenta)
    # --- La primera ---
    c1 = x.hasta("sale una carrera sola y la llevan los dos servidores", juntas, max(0, gen - time.time()) + 90, todos)  # antes de que empiece la red no se sabe a quién le toca
    s1, n1 = puesto_de[c1["relevo"]["primera"]]
    x.dice(f"ha salido sola: {c1['id'][:12]}, la abre el puesto {n1 + 1} (servidor {s1}), y dura {c1['ajustes']['minutos'] * 60:.0f} s")
    if perdida:
        return se_pierde(x, s1, next(s for s in u if s != s1), c1, u, juntas, con_trabajo)
    x.nota("parte de lo que la red ya ha aprendido", c1.get("parte_de") == sabe and not c1.get("sigue_a"), sabe[:12] + "…")
    x.nota("lleva escrito de qué red es", c1["extras"].get("red") == R["contratos"]["liquidador"].lower(), c1["extras"].get("red"))
    x.hasta("los dos equipos la encuentran y aportan", lambda: con_trabajo(s1), 90, todos)
    x.dice("ana y luis la han encontrado preguntando a las puertas, y ya aportan")
    acaba = c1["relevo"]["hasta"] / 1000
    x.hasta("falta poco para que acabe", lambda: time.time() > acaba - 8, semana + 90, todos)
    (d / "atasca-a-ana").touch()
    x.hasta("la hora de acabar", lambda: time.time() > acaba, 20, todos)
    (d / "atasca-a-ana").unlink()  # el lote en el que está ya no lo suelta en un minuto y medio
    # --- La segunda ---
    c2 = x.hasta("al acabar la semana sale otra", lambda: juntas([c1["id"]]), semana + 60, todos)
    s2, n2 = puesto_de[c2["relevo"]["primera"]]
    x.dice(f"acabó la primera y ha salido otra sola: {c2['id'][:12]}, del puesto {n2 + 1} (servidor {s2})")
    x.nota("sigue a la primera, con otro azar", c2.get("sigue_a") == c1["id"] and c2["azar"] != c1["azar"], c2.get("sigue_a", "")[:12])
    otro = next(s for s in u if s != s2)
    x.hasta("los dos equipos entran en ella", lambda: all(c2["id"][:12] in (d / n / "registro.txt").read_text() for n in cuenta), 60, todos)
    x.nota("quien estaba a mitad de un lote largo cuando acabó la primera no se queda colgado", time.time() - acaba < 60, f"está en la siguiente a los {time.time() - acaba:.0f} s de acabar")
    e = x.hasta("los dos equipos pasan a ella", lambda: con_trabajo(s2, 4), 60, todos)
    x.hasta("el otro servidor ya la copia", lambda: (v := mira(u[otro])).get("yo") and v.get("manda") == c2["relevo"]["primera"] and v.get("paso", -1) >= e["paso"], 60, todos)
    # Solo se releva a quien manda con votos de quien ya tiene trabajo comprobado. Antes de eso, la carrera se deja y se abre otra (interno/ensenar/solas.go, perdidas).
    x.hasta("alguien tiene ya trabajo comprobado", lambda: any(q.get("buenos") for q in mira(u[otro]).get("equipos", {}).values()), 60, todos)
    x.dice(f"va por el paso {mira(u[s2]).get('paso')}; SIGKILL al servidor que la abrió")
    x.ps[s2].kill()
    x.ps[s2].wait()
    time.sleep(1)
    quedan = vivos(f"RED_MESA_EN={d / s2}")
    x.nota("al morir de golpe el servidor, su mesa muere con él", not quedan and not mira(u[s2]), str(quedan or "nada vivo"))
    siguen = [otro, "ana", "luis"]
    v = x.hasta("la mesa del otro servidor toma el mando y cierra dos pasos más", lambda: (v := mira(u[otro])).get("yo") and v.get("manda") == v["yo"] and v.get("paso", -1) >= e["paso"] + 2 and v, 60, siguen)
    x.dice(f"manda la mesa del servidor {otro}, por el paso {v['paso']}")
    # --- La tercera ---
    c3 = x.hasta("el servidor que queda abre la siguiente", lambda: juntas([c1["id"], c2["id"]]), semana + 90, siguen)
    s3, n3 = puesto_de[c3["relevo"]["primera"]]
    x.dice(f"y otra más: {c3['id'][:12]}, del puesto {n3 + 1} (servidor {s3})")
    x.hasta("los equipos pasan a ella", lambda: con_trabajo(s3, 2), 60, siguen)

    print("\nLo que ha quedado:", flush=True)
    guardadas = {s: {json.loads(f.read_text())["id"]: f.parent for f in d.glob(f"{s}/**/mesas/*/mesa.json")} for s in u}
    x.nota("solo ha salido una carrera por semana", set().union(*guardadas.values()) == {c1["id"], c2["id"], c3["id"]}, f"{sum(map(len, guardadas.values()))} copias de 3 carreras")
    semanas = [int(max(0, c["relevo"]["desde"] / 1000 + semana / 20 - gen) // semana) for c in (c1, c2, c3)]
    x.nota("cada una, de una semana distinta y seguida", semanas == list(range(semanas[0], semanas[0] + 3)), semanas)
    for i, (c, sigue) in enumerate(((c1, c2), (c2, c3)), 1):
        g = guardadas[otro][c["id"]]
        es = [ca.leer_apunte(json.loads(l)) for l in (g / "apuntes.jsonl").read_text().splitlines()]
        fin = json.loads((g / "estado.json").read_text())
        primero = next(e for e in es if e.tipo == "paso")
        x.nota(f"la carrera {i} acabó, y su primer paso lo cerró el puesto que la abrió", fin["fin"] and primero.quien == c["relevo"]["primera"], f"{fin['paso']} pasos")
        horas = [e.c["ms"] for e in es]
        x.nota(f"y acabó dentro de su semana", max(horas) / 1000 < gen + (semanas[i - 1] + 1) * semana, f"{gen + (semanas[i - 1] + 1) * semana - max(horas) / 1000:.1f} s antes")
        dentro = {n: sum(y["cuenta"] == q and y["peso"] > 0 for e in es if e.tipo == "paso" for y in e.c["aportes"]) for n, q in cuenta.items()}
        x.nota(f"los dos equipos enseñaron en ella", all(dentro.values()), dentro)
        f = g / f"copias/paso-{fin['paso']:05d}/anadido/adapter_model.safetensors"
        x.nota("queda guardado lo que aprendió, y se ha hecho sitio con lo demás", f.exists() and not (g / "aportes").exists(), h(f.read_bytes())[:12] + "…" if f.exists() else "")
        x.nota("y la siguiente parte justo de ahí", f.exists() and (sigue.get("sigue_a"), sigue.get("huella"), sigue.get("parte_de")) == (c["id"], es[-1].c["huella"], h(f.read_bytes())) and es[-1].c["huella"] != c["huella"],
               f"{es[-1].c['huella'][:12]}…")
    x.nota("en la segunda hubo un relevo", any(e.tipo == "relevo" for e in (ca.leer_apunte(json.loads(l)) for l in (guardadas[otro][c2["id"]] / "apuntes.jsonl").read_text().splitlines())))
    with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(serv[otro]["url"] + f"/a{min(int(n) for n in PUESTOS[otro].split(',')) + 1}/v1/carreras", timeout=5) as q:
        tienen = {y["id"] for y in json.loads(q.read())["carreras"]}
    x.nota("los puestos tienen los registros de las tres para pagarlas", {c1["id"], c2["id"], c3["id"]} <= tienen, f"{len(tienen)}")
    t = time.monotonic()
    for n in siguen:
        x.ps[n].terminate()
    sale = {n: x.ps[n].wait(100) for n in siguen}
    x.nota("al pedírselo, el servidor y los equipos se cierran en orden", not any(sale.values()), f"{sale}, {time.monotonic() - t:.0f} s")
    quedan = [y for n in todos for y in vivos(f"={d / n}")]
    x.nota("no queda nada vivo", not quedan, str(quedan or ""))
    return acaba_bien(x)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))
    sys.exit(main())
