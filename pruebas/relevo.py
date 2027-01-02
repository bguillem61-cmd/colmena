#!/usr/bin/env python3
"""Una IA que presenta cualquiera hace el mismo examen que la de la red, la supera y ocupa su sitio, sin que nadie dé una orden. De principio a fin, con procesos de verdad.

 1. Tres servidores con los nueve puestos. La red nace con una IA que sabe poco. Otra persona, sin ningún puesto, presenta otra que ya sale mejor de fábrica y practica más cosas, y le abre una carrera.
 2. Tres equipos enseñan a la de la red y dos a la aspirante, a la vez. Al acabar la semana, a los tres de la red les toca examinar a las dos: contestan con los dos modelos, lo firman y siguen enseñando.
 3. Los puestos corrigen, y cada una tiene su nota, aprobada aparte. La de la aspirante dice cuánto supera a la de la red.
 4. Como es otro modelo, hacen falta dos semanas seguidas. Entonces los puestos proponen, firman y anuncian ellos solos el relevo, que empieza con una semana.
 5. Desde ahí la carrera que abren los puestos enseña a la nueva, y los que enseñaban a la IA de la red pasan a enseñarle a ella sin tocar nada. Lo que se enseñó a la de antes se cobra igual.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, un DIA dura unos segundos y toda la gente son procesos nuestros. Las dos IA son diminutas, pero aprenden de
verdad, y los exámenes también son de verdad: los contestan ellas con el motor (llama.cpp), sin tarjeta, y los corrige el corrector de la red. Las respuestas se cortan a las 64 fichas.

  /root/herr/venv-qwen4/bin/python pruebas/relevo.py [--programa RED] [--dir CARPETA] [--dia 24] [--sin-cobro] [--inventado]
"""
from __future__ import annotations

import argparse
import json
import os
import re
import signal
import subprocess
import sys
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[1]
sys.path[:0] = [str(RAIZ / "pruebas")]
sys.dont_write_bytecode = True

import dos_a_la_vez as dos  # noqa: E402
import carreras_solas as cs  # noqa: E402
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
from ensenar import Prueba, mira  # noqa: E402

MOTOR = os.environ.get("LLAMA_DIR") or "/root/herr/llama/ubuntu-x64/llama-b13368"


class Solos(Prueba):
    """Los servidores, con las mejoras solas; y los equipos, con examen."""

    examen = ["--cpu", "--filas", "16", "--tope", "64", "--motor", MOTOR]

    def lanza(s, nombre: str, *args):
        args = [str(a) for a in args if a != "--sin-examen"]
        if "--mejoras-solas" in args:
            args[args.index("--mejoras-solas") + 1] = "si"
        if "--prueba" in args and args[0] == "ensena":
            f = Path(args[args.index("--prueba") + 1])
            f.write_text(json.dumps(json.loads(f.read_text()) | {"Examen": s.examen, "Corrige": sys.executable}))
        return super().lanza(nombre, *args)


class Red(dos.Red):
    def __init__(s, x, dia, lista=None):
        # A los modelos diminutos, que leen byte a byte, lo de fuera les cuesta mucho, y no aciertan ninguna. El mínimo es el de la red definitiva: si la IA de la red cambiara por cualquier mejora suya, habría que
        # volver a comparar a la aspirante con lo nuevo, y el relevo llegaría unas tres semanas después.
        super().__init__(x, dia, lista=lista, preguntas=120, fuera=20, minimo=5000)
        s.k = c2.Cadena(s.R)
        s.ella = dos.h(s.ia["aspirante"])

    fin = lambda s, e: s.gen + (e + 1) * 7 * s.dia

    def fichero(s, sha):
        for v in s.serv.values():
            try:
                b = r.get(f"{v['url']}/v1/ficheros/{sha}")
                if dos.h(b) == sha:
                    return b
            except OSError:
                pass
        raise SystemExit(f"ninguna puerta da {sha}")

    def aprobado(s, que):
        a = s.k.aprobado(que)
        return a and json.loads(s.fichero(a if isinstance(a, str) else a[0]))

    def nota(s, e, ella=""):
        return s.aprobado(f"rv1/nota/{ella}/{e}" if ella else f"rv1/nota/{e}")

    def abre_ella(s, equipos: int):
        """La persona que la presenta le lleva la mesa."""
        f = s.x.d / "mesa-otra.json"
        f.write_text(json.dumps({"Python": sys.executable, "Codigo": str(dos.MEJORA), "Env": s.amb}))
        s.x.lanza("mesa-otra", "mesa", "--red", s.fred, "--datos", s.x.d / "otra-gente", "--url", f"http://127.0.0.1:{s.P['mesa-otra']}", "--abrir", "--aspirante", s.ella[:12], "--si", "--prueba", f, "--", "--equipos-al-empezar", equipos)

    def de_los_servidores(s):
        """La carrera que llevan ahora: a cuál enseña y qué equipos tiene con algo dentro."""
        for m in ("mesa-a", "mesa-b"):
            u = f"http://127.0.0.1:{s.P[m]}"
            e = mira(u)
            if e.get("paso", 0) > 0 and (b := dos.pide(u + "/config")):
                return json.loads(b).get("aspirante", ""), sum(bool(q.get("aportes")) for q in e.get("equipos", {}).values())
        return "", 0


def probar(x, dia: int, cobro: bool) -> int:
    print(re.sub(r"\s+", " ", __doc__[__doc__.index("Es una SIMULACIÓN"):__doc__.index("  /root")]), flush=True)
    s = Red(x, dia)
    x.dice(f"tres servidores con los nueve puestos. La red nace con «{s.man['red']['modelo']['nombre']}». Una semana dura {7 * dia} s y va por la {s.semana()}")
    s.orden("aspirante", "presentar", x.d / "aspirante" / "asp.json", datos="otra-gente")
    x.hasta("las tres puertas tienen a la aspirante", lambda: all(s.ella in r.get(v["url"] + "/v1/aspirantes").decode() for v in s.serv.values()), 30, s.vivos)
    x.hasta("empieza la primera semana", lambda: s.semana() >= 0, 10 * dia, s.vivos)
    s.abre_ella(2)  # su mesa abre ella sola la de cada semana, que sigue a la anterior
    for i in range(3):
        s.ensena(f"red{i}", i)
    for i in range(2):
        s.ensena(f"suyo{i}", 10 + i, "--a", s.ella[:8])
    x.dice(f"«{s.man['aspirante']['modelo']['nombre']}» ({s.ella[:12]}…) la presenta alguien sin puesto. Tres equipos enseñan a la de la red y dos a ella. Desde aquí nadie da ninguna orden")

    # Cada una con su nota.
    def las_dos():
        for e in range(max(0, s.semana()) + 1):
            if (a := s.nota(e)) and (b := s.nota(e, s.ella)):
                return a, b
    a, b = x.hasta("las dos tienen nota de la misma semana", las_dos, 60 + 45 * dia, s.vivos)
    x.dice(f"semana {a['semana']}, aprobadas {(time.time() - s.fin(a['semana'])) / dia:.0f} DIA después de acabar. La de la red mejora {a['mejora'] / 1000:.2f} puntos. La aspirante mejora {b['mejora'] / 1000:.2f} y supera a la de la red en {b.get('supera', 0) / 1000:.2f}")
    x.nota("son dos exámenes distintos, con las mismas preguntas", a["examen"] != b["examen"] and a["ronda"] == b["ronda"] and a["carrera"] != b["carrera"])
    x.nota("la de la aspirante dice de cuál es, y la de la red no nombra a nadie", b.get("aspirante") == s.ella and "aspirante" not in a and "supera" not in a)

    # El relevo.
    v = x.hasta("los puestos aprueban solos el relevo", lambda: next((v for n in range(1, 9) if (v := s.aprobado(f"rv1/vigencia/{n}")) and v["trabajos"][0].get("aspirante") == s.ella), None), 60 + 60 * dia, s.vivos)
    man = json.loads(s.fichero(v["trabajos"][0]["manifiesto"]))
    x.nota("contestará su modelo", man["modelo"]["sha256"] == s.man["aspirante"]["modelo"]["sha256"], man["modelo"]["nombre"])
    suyas = {e: n for e in range(s.semana() + 1) if (n := s.nota(e, s.ella))}
    n = next((n for n in suyas.values() if n["despues"] == man["parche"]["aprendido"]), None)
    x.nota("con lo que tenía aprendido cuando se la examinó", n is not None, f"semana {n and n['semana']}")
    x.nota("y la superó en 5 puntos o más dos semanas seguidas, porque es otro modelo", n is not None and all(suyas.get(n["semana"] - k, {}).get("supera", 0) >= 5000 for k in (0, 1)),
           ", ".join(f"semana {e}: {q.get('supera', 0) / 1000:.1f} puntos" for e, q in suyas.items()))
    l = [str(f.relative_to(x.d)) for f in x.d.rglob("decisiones.json")]
    x.nota("ningún dueño de un servidor ha permitido nada a mano", not l, ", ".join(l) or "ningún permiso apuntado")
    x.hasta("los servidores abren ya la carrera de la nueva", lambda: s.de_los_servidores()[0] == s.ella, 60 + 25 * dia, [*dos.PUESTOS])
    e = s.semana()
    x.dice(f"semana {e}: la carrera de la red es ya la de la que fue aspirante")
    x.hasta("y los que enseñaban a la de antes le enseñan a ella, sin tocar nada", lambda: s.de_los_servidores()[1] >= 2, 60 + 10 * dia, [*dos.PUESTOS])
    if not cobro:
        return cs.acaba_bien(x)

    # Lo pendiente de la de antes se cobra.
    ultima = e - 1
    x.hasta(f"se cierran las cuentas de la semana {ultima}, la última de la IA de antes", lambda: s.k.leer("moneda", "proximaEpoca()") > ultima, 120 + 45 * dia, [*dos.PUESTOS])
    pagadas = {}
    for q in range(ultima + 1):
        t = r.get(f"{s.serv['b']['url']}/a2/v1/epocas/{q}/resumen").decode().splitlines()
        pagadas[q] = lo_pagado(t)
    x.nota("en la última semana con la IA de antes cobraron los que le enseñaron", pagadas[ultima][2] >= 2 and pagadas[ultima][2] == pagadas[ultima][1],
           "; ".join(f"semana {q}: en la carrera {c}… enseñaron {n} y cobraron {k} (mejora medida, {m} milésimas){', y por ' + y if y else ''}" for q, (c, n, k, m, y) in pagadas.items()))
    if not any(v[-1] for v in pagadas.values()):
        x.dice("por la aspirante no ha cobrado nadie: sus dos equipos no habían enseñado antes a la de la red, y sin eso no se cobra hasta que ocupa su sitio")
    y = subprocess.run([sys.executable, "-B", str(RAIZ / "pruebas/contable2.py"), "--red", str(s.fred), "--puesto", f"{s.serv['b']['url']}/a2", "--epoca", str(ultima)], capture_output=True, text=True)
    x.nota("el otro programa de cuentas rehace esa semana y le sale lo mismo", y.returncode == 0, ((y.stdout + y.stderr).strip().splitlines() or [""])[-1][:200])
    return cs.acaba_bien(x)


def lo_pagado(t: list[str]) -> tuple:
    """De las cuentas de una semana: en qué carrera se enseñó, cuántos enseñaron, cuántos de ellos cobraron, la mejora medida y la aspirante que cobra. Enseñar no es cobrar: de una semana sin nota aprobada quedan
    apuntados los que enseñaron, y no se les paga."""
    z = next((y for y in t if y.startswith("n ")), "n - - - 0 0 0 -").split()
    ensenan, cobran = {y.split()[1] for y in t if y.startswith("e ")}, {y.split()[1] for y in t if y.startswith("p ") and int(y.split()[3]) > 0}
    return z[1][:8], len(ensenan), len(ensenan & cobran), z[4], next((y[:14] for y in t if y.startswith("a ")), "")


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--programa", type=Path, help="el programa ya hecho con -tags pruebas; si no se dice, se compila")
    p.add_argument("--dir", type=Path)
    p.add_argument("--dia", type=int, default=24, help="segundos de un DIA de los contratos, múltiplo de 3 y 60 como mucho; una semana son siete")
    p.add_argument("--sin-cobro", action="store_true", help="acaba cuando ya se enseña a la nueva, sin esperar a que se pague lo de la de antes")
    p.add_argument("--inventado", action="store_true", help="las respuestas de los exámenes, inventadas: para un ordenador muy cargado, donde contestarlas no cabe en su plazo")
    a = p.parse_args()
    d = (a.dir or Path(f"/tmp/relevo-{int(time.time())}")).resolve()
    d.mkdir(parents=True)
    red = a.programa and a.programa.resolve()
    if not red:
        red = d / "programa"
        subprocess.run(["go", "build", "-tags", "pruebas", "-o", red, "./cmd/red"], cwd=RAIZ, check=True)
    x = Solos(d, red)
    if a.inventado:
        print("OJO: con --inventado, los exámenes no los contesta ninguna IA. Lo demás es igual", flush=True)
        x.examen = ["--inventar", "0.3,0.4", "--inventar-aspirante", "0.8,0.3,0.4,0.5"]
    try:
        return probar(x, a.dia, not a.sin_cobro)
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
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))
    sys.exit(main())
