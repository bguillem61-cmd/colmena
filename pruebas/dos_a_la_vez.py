#!/usr/bin/env python3
"""Dos IA enseñadas a la vez en una red entera, con el programa que instala la gente: la de la red y una aspirante que presenta cualquiera.

 1. Tres servidores con los nueve puestos. La red nace con una IA (red.json, «aspirante»), y los puestos abren solos su carrera.
 2. Otra persona, sin ningún puesto, presenta otra IA: «red aspirante presentar». Las puertas se la copian.
 3. Ella le abre una carrera: «red mesa --abrir --aspirante». Unos equipos enseñan a la de la red, «red ensena», y otros a la aspirante, «red ensena --a».
 4. Las dos carreras avanzan a la vez. A mitad cae un SIGKILL a la mesa de la aspirante: la de la red no lo nota.
 5. Cada una hace su examen, con preguntas que no ha visto nunca, antes y después.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, un DIA dura unos segundos y toda la gente son procesos nuestros. Las dos IA son diminutas, pero aprenden de
verdad: los ejercicios son del gimnasio, con su corrector, y las notas no son inventadas (mejora/entrenar/pruebas/aprendiz.py).

  /root/herr/venv-qwen4/bin/python pruebas/dos_a_la_vez.py [--programa RED] [--dir CARPETA] [--dia 60] [--equipos 2]
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[1]
MEJORA = RAIZ / "mejora"
sys.path[:0] = [str(RAIZ / "pruebas"), str(MEJORA), str(MEJORA / "entrenar" / "pruebas")]
sys.dont_write_bytecode = True

import aprendiz  # noqa: E402
import carreras_solas as cs  # noqa: E402
import recorrido as r  # noqa: E402
from abierto.cuentas import suelta  # noqa: E402
from ensenar import Prueba, mira  # noqa: E402
from enjambre import ensayo_relevo as er  # noqa: E402

h = lambda b: hashlib.sha256(b).hexdigest()
PUESTOS = {"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}


class Red:
    """Una red local que nace con la IA diminuta «red». `x.d` es la carpeta de todo; en `x.d / "red"` y `x.d / "aspirante"`, lo de cada IA. `lista`: {cuenta: puntos} de quienes ya enseñaban al nacer la red (red.json, «historia»)."""

    def __init__(s, x: Prueba, dia: int, meta=6000, lista=None, **ensenar):
        s.x, s.dia, d, red = x, dia, x.d, x.red
        s.ia = {n: aprendiz.aspirante(d / n, n, "falso:solas:1") for n in ("red", "aspirante")}
        s.man = {n: json.loads((d / n / "man.json").read_text()) for n in s.ia}
        libres = er.puertos_libres()
        P = s.P = {n: next(libres) for n in ("cadena", *PUESTOS, "mesa-a", "mesa-b", "mesa-otra", "mesa-copia")}
        r.RPC = f"http://127.0.0.1:{P['cadena']}"
        r.lanza("anvil", [r.ANVIL, "--port", P["cadena"], "--chain-id", "42161", "--block-time", "1", "--silent"], d)
        r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
        s.serv = {}
        for n, cuales in PUESTOS.items():
            s.serv[n] = {"url": f"http://127.0.0.1:{P[n]}", "publicas": json.loads(r.corre([red, "claves", "--id", n, "--datos", d / n, "--puestos", cuales]).stdout), "pais": "ES"}
            r.rpc("anvil_setBalance", s.serv[n]["publicas"]["servicio"], hex(10**18))
        (d / "base").symlink_to(d / "red" / "base")  # de ahí saca cs.red_nueva el vocabulario, que es el de las dos
        s.fred = cs.red_nueva(d, red, s.serv, s.man["red"], dia, {"parte": 700, "meta": meta, "receta": json.loads(s.ia["red"])["receta"]} | ensenar, "local")
        (d / "ficheros" / "ia.json").write_bytes(s.ia["red"])
        s.R = json.loads(s.fred.read_text()) | {"aspirante": h(s.ia["red"])}
        if lista:
            b = json.dumps({"v": 1, "puntos": dict(sorted(lista.items()))}, separators=(",", ":")).encode()
            (d / "ficheros" / "historia.json").write_bytes(b)
            s.R["historia"] = h(b)
        s.fred.write_text(json.dumps(s.R, indent=1, ensure_ascii=False))
        amb = s.amb = ["OMP_NUM_THREADS=1", "HF_HUB_OFFLINE=1", f"PYTHONPATH={MEJORA / 'entrenar' / 'pruebas'}"]
        (d / "carreras.json").write_text(json.dumps({"Python": sys.executable, "Codigo": str(MEJORA), "Env": amb, "Turno": 3}))
        os.environ |= {"RED_CARRERAS": str(d / "carreras.json"), "RED_PYTHON": sys.executable, "RED_MEJORA": str(MEJORA), "NO_PROXY": "127.0.0.1", "no_proxy": "127.0.0.1"}
        for n, v in s.serv.items():
            x.lanza(n, "servidor", "--red", s.fred, "--datos", d / n, "--escucha", v["url"].split("//")[1], "--ficheros", d / "ficheros", "--mejoras-solas", "no",
                    *(["--puerto-mesa", P["mesa-" + n]] if n != "c" else ["--sin-carreras"]), *(["--arbitro"] if n == "a" else []))
        for n, v in s.serv.items():
            r.espera(f"servidor {n}", lambda: r.get(v["url"] + "/v1/salud") == b"ok", 90)
        s.gen, s.vivos = s.R["contratos"]["genesis"], [*PUESTOS]

    semana = lambda s, t=None: int((t or time.time()) - s.gen) // (7 * s.dia)

    def ensena(s, nombre: str, i: int, *mas) -> None:
        """Un ordenador que enseña, cada uno desde una red distinta. El modelo que abre es el de la IA a la que enseña."""
        f = s.x.d / f"equipo-{nombre}.json"
        f.write_text(json.dumps({"Python": sys.executable, "Codigo": str(MEJORA), "Env": [*s.amb, f"ENJAMBRE_DESDE=127.0.{20 + i}.1"], "Busca": 1.5, "Modelos": {m["modelo"]["sha256"]: str(s.x.d / n / "modelo.gguf") for n, m in s.man.items()},
                                 "Args": ["--filas", "128", "--lote", "16", "--maximo", "32", "--tipo", "f32", "--cpu", "--corrector", "enjambre.registros:corregir"]}))
        s.x.lanza(nombre, "ensena", "--red", s.fred, "--datos", s.x.d / nombre, "--si", "--sin-examen", "--prueba", f, *mas)
        s.vivos.append(nombre)

    def orden(s, *que, datos: str) -> str:
        n = 1 if str(que[1]).startswith("--") else 2  # «aspirante ver» son dos palabras
        return r.corre([s.x.red, *que[:n], "--red", s.fred, "--datos", s.x.d / datos, *que[n:]], 120).stdout


def lo_aprendido(carpeta: Path):
    """Los números con los que acabó, o va, la carrera que guarda una mesa en esa carpeta."""
    import numpy as np
    e = json.loads((carpeta / "estado.json").read_text())
    return np.load(carpeta / f"{e['archivo']}-pub.npy"), e["paso"]


def probar(x: Prueba, dia: int, equipos: int) -> int:
    print(re.sub(r"\s+", " ", __doc__[__doc__.index("Es una SIMULACIÓN"):__doc__.index("  /root")]), flush=True)
    s = Red(x, dia)
    antes = {n: aprendiz.examen(x.d / n) for n in s.ia}
    suya = h(s.ia["aspirante"])
    x.dice(f"tres servidores con los nueve puestos. La red nace con «{s.man['red']['modelo']['nombre']}». Una semana dura {7 * dia} s y va por la {s.semana()}")

    dice = s.orden("aspirante", "presentar", x.d / "aspirante" / "asp.json", datos="otra-gente")
    x.nota("una persona sin puesto presenta otra IA", suya in dice, suya[:12] + "…")
    tienen = lambda n: suya in r.get(s.serv[n]["url"] + "/v1/aspirantes").decode()
    x.hasta("se la copian las tres puertas", lambda: all(map(tienen, s.serv)), 30, s.vivos)
    x.nota("y las tres dan su fichero, justo ese", all(h(r.get(f"{v['url']}/v1/ficheros/{suya}")) == suya for v in s.serv.values()))
    f = x.d / "mesa-otra.json"
    f.write_text(json.dumps({"Python": sys.executable, "Codigo": str(MEJORA), "Env": s.amb}))
    mesa = lambda: x.lanza("mesa-otra", "mesa", "--red", s.fred, "--datos", x.d / "otra-gente", "--url", f"http://127.0.0.1:{s.P['mesa-otra']}", "--abrir", "--aspirante", suya[:12], "--si", "--prueba", f, "--", "--equipos-al-empezar", equipos)
    mesa()
    s.vivos.append("mesa-otra")
    for i in range(equipos):
        s.ensena(f"red{i}", i)
        s.ensena(f"suyo{i}", 10 + i, "--a", suya[:8])
    u = {"red": [f"http://127.0.0.1:{s.P['mesa-a']}", f"http://127.0.0.1:{s.P['mesa-b']}"], "aspirante": [f"http://127.0.0.1:{s.P['mesa-otra']}"]}

    def va(n):
        """Cómo va la carrera de una de las dos, según sus mesas."""
        return max((mira(v) for v in u[n]), key=lambda e: e.get("paso", -1))
    trabajan = lambda n, k: (e := va(n)).get("paso", 0) >= k and sum(bool(q.get("aportes")) for q in e.get("equipos", {}).values()) >= equipos and e
    x.hasta("las dos carreras avanzan, cada una con sus equipos", lambda: trabajan("red", 5) and trabajan("aspirante", 5), max(0, s.gen - time.time()) + 240, s.vivos)  # la de la aspirante se abre cuando empieza la red
    conf = {n: json.loads(r.get(u[n][0] + "/config") if n == "aspirante" else next(b for v in u[n] if (b := pide(v + "/config")))) for n in u}
    x.nota("cada carrera dice a cuál enseña", [conf[n].get("aspirante") for n in ("red", "aspirante")] == [h(s.ia["red"]), suya])
    x.dice(f"a la vez: la de la red va por el paso {va('red')['paso']}, y la aspirante, por el {va('aspirante')['paso']}")
    print(s.orden("aspirante", "ver", datos="otra-gente"), flush=True)

    # Lo que enseña la página «Las IA», que se lo pregunta a las puertas.
    def cuentan():
        l = {i["id"]: i for i in json.loads(pide(s.serv["b"]["url"] + "/v1/ias") or b"{}").get("ias") or []}
        r, a = l.get(h(s.ia["red"]), {}), l.get(suya, {})
        return r.get("contesta") and not a.get("contesta") and all((i.get("ensenan") or {}).get("cuentas", 0) >= equipos for i in (r, a)) and l
    l = x.hasta("las puertas cuentan cuál contesta y quién enseña a cada una", cuentan, 60, s.vivos)
    x.nota("las puertas cuentan cuál contesta y quién enseña a cada una", set(l[suya]["practica"]) == set(json.loads(json.loads(s.ia["aspirante"])["tareas"])), ", ".join(f"{i['nombre']}, {i['ensenan']['cuentas']}" for i in l.values() if i.get("ensenan")))

    # Se rompe la aspirante: la de la red sigue como si nada.
    p0 = va("red")["paso"]
    x.ps["mesa-otra"].kill()
    x.ps["mesa-otra"].wait()
    s.vivos.remove("mesa-otra")
    x.hasta("la de la red cierra cinco pasos más", lambda: va("red").get("paso", 0) >= p0 + 5, 60, s.vivos)
    x.nota("con la mesa de la aspirante muerta, la de la red sigue igual", True, f"del paso {p0} al {va('red')['paso']}")
    p1 = json.loads((x.d / "otra-gente/mesas/propia/estado.json").read_text())["paso"]
    mesa()
    s.vivos.append("mesa-otra")
    x.hasta("la aspirante sigue por donde iba", lambda: va("aspirante").get("paso", 0) >= p1 + 3, 90, s.vivos)

    e = s.semana()
    x.hasta("acaba la semana", lambda: time.time() > s.gen + (e + 1) * 7 * dia - 3, 7 * dia + 30, s.vivos)
    for n in s.ia:
        aprende(s, n, antes[n], carpeta_de(x.d, h(s.ia[n])))
    el_cuaderno(s, [h(s.ia["red"])])
    return cs.acaba_bien(x)


def aprende(s: Red, n: str, antes: list[bool], carpeta: Path) -> None:
    """Una de las dos IA hace el examen con los números que guarda una mesa en esa carpeta. Lo que mejora depende de cuánto haya practicado, y por eso se cuenta."""
    plano, paso = lo_aprendido(carpeta)
    despues = aprendiz.examen(s.x.d / n, plano)
    m = suelta([100 * (b - a) for a, b in zip(antes, despues)])
    hechas = sum(len(g["n"]) for f in (carpeta / "respuestas").glob("*.json") for g in json.loads(f.read_text())["respuestas"])
    s.x.nota(f"{s.man[n]['modelo']['nombre']} aprende", m.bajo() > 0, f"de {100 * sum(antes) / len(despues):.1f} a {100 * sum(despues) / len(despues):.1f} aciertos de cada 100 en {len(despues)} preguntas que no ha visto nunca; "
             f"seguro, {float(m.bajo()):.1f} puntos más, en {paso} pasos y {hechas} respuestas de práctica en su última carrera")


def el_cuaderno(s: Red, de: list[str]) -> None:
    """La red comprueba la semana y quedan guardadas sus soluciones buenas: cualquiera las baja y las corrige otra vez. `de`: las IA de las que tiene que haber alguno. De una aspirante no lo hay si a los servidores
    no les sobra disco para sus registros."""
    x, urls = s.x, [v["url"] for v in s.serv.values()]
    hay = lambda u: json.loads(pide(u + "/v1/cuadernos") or b"{}").get("cuadernos") or []
    una = lambda: next(c for c in hay(urls[0]) if c.get("aspirante", "") == de[0])
    suyos = lambda: [m[1] for n in s.serv if (m := re.search(f"cuaderno de una carrera hecho.*carrera={una()['carrera']}.*sha256=(\\w+)", x.texto(n)))]
    x.hasta("la red comprueba la semana y las tres puertas tienen su cuaderno", lambda: all({c.get("aspirante", "") for c in hay(u)} >= {*de} for u in urls), 7 * s.dia, s.vivos)
    x.hasta("lo hacen dos servidores por lo menos", lambda: len(suyos()) >= 2, 7 * s.dia, s.vivos)
    x.nota("a cada servidor le sale el mismo, byte a byte", len({*suyos()}) == 1, f"{len(suyos())} servidores, sha256 {suyos()[0][:12]}…")
    dice = s.orden("cuaderno", "--salida", x.d / "cuadernos", datos="otra-gente")
    filas = [json.loads(l) for f in sorted((x.d / "cuadernos").glob("*.jsonl")) for l in f.read_text().splitlines()]
    x.nota("cualquiera baja el cuaderno de la semana, y todas sus soluciones están bien al corregirlas otra vez", len(filas) > 20 and "OJO" not in dice and "no lo consigo" not in dice, " ".join(dice.split("\n")[1:]))


def pide(u: str) -> bytes:
    try:
        return r.get(u)
    except OSError:
        return b""


def carpeta_de(d: Path, ia: str) -> Path:
    """Dónde guarda un servidor la carrera de esa IA que va más lejos."""
    l = [m.parent for m in d.glob("*/**/mesas/*/mesa.json") if json.loads(m.read_text()).get("aspirante", "") == ia and (m.parent / "estado.json").exists()]
    return max(l, key=lambda c: json.loads((c / "estado.json").read_text())["paso"])


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--programa", type=Path, help="el programa ya hecho con -tags pruebas; si no se dice, se compila")
    p.add_argument("--dir", type=Path)
    p.add_argument("--dia", type=int, default=60, help="segundos de un DIA de los contratos, múltiplo de 3 y 60 como mucho; una semana son siete. La carrera de una aspirante empieza con la semana, y en dos minutos no le da tiempo a que se note lo que aprende")
    p.add_argument("--equipos", type=int, default=2, help="los que enseñan a cada una")
    a = p.parse_args()
    d = (a.dir or Path(f"/tmp/dos-a-la-vez-{int(time.time())}")).resolve()
    d.mkdir(parents=True)
    red = a.programa and a.programa.resolve()
    if not red:
        red = d / "programa"
        subprocess.run(["go", "build", "-tags", "pruebas", "-o", red, "./cmd/red"], cwd=RAIZ, check=True)
    x = Prueba(d, red)
    try:
        return probar(x, a.dia, a.equipos)
    finally:
        for q in [*x.ps.values(), *r.vivos]:
            if q.poll() is None:
                q.terminate()
        for q in [*x.ps.values(), *r.vivos]:
            try:
                q.wait(30)
            except subprocess.TimeoutExpired:
                q.kill()


if __name__ == "__main__":
    sys.exit(main())
