"""Contesta el examen con lo que dejó cerrado la carrera y guarda cada respuesta entera, con su nota (ver hoja.py).

A cada pregunta, una respuesta sin azar (a = 0, la que decide) y, si se piden, varias con el muestreo de la red (a = 1, 2, 3…),
que sirven para votar. El azar de cada respuesta depende solo de la pregunta y de --semilla: es el mismo para todos los métodos.
Si se corta, la misma orden sigue por donde iba.

    python -m abierto.examen r/base-1 --preguntas examen-1.preguntas.jsonl --respuestas 3 --votar-en=-P- --curva 16:300

Votar cuesta tarjeta. Esa orden pide tres votos solo en los tipos practicados y dieciséis en 300 de esas preguntas, elegidas a suertes.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
from collections import defaultdict
from pathlib import Path

os.environ.setdefault("PYTORCH_CUDA_ALLOC_CONF", "expandable_segments:True")

from entrenar import formatos as fo  # noqa: E402
from entrenar import modelo as mo  # noqa: E402
from entrenar import ruido as ru  # noqa: E402

from . import aprender, taller, variaciones  # noqa: E402
from .cuaderno import Cuaderno  # noqa: E402
from .escribir import Peticion  # noqa: E402
from .hoja import Hoja, cabecera, leer_preguntas  # noqa: E402
from .reloj import Reloj  # noqa: E402


def comprobar_cierre(d: Path) -> dict:
    m = json.loads((d / "metodo.json").read_text(encoding="utf-8"))
    cambiados = [f for f, s in m["ficheros"].items() if not (d / f).exists() or fo.sha_fichero(d / f) != s]
    if cambiados:
        raise SystemExit(f"han cambiado ficheros después de cerrar el método: {cambiados[:3]}")
    return m


def main(argv=None) -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("dir", type=Path)
    p.add_argument("--preguntas", nargs="+", required=True)
    p.add_argument("--respuestas", type=int, default=0, help="con azar, además de la que va sin él")
    p.add_argument("--votar-en", default="", help="solo en las preguntas cuyo número lleva este texto")
    p.add_argument("--curva", type=lambda s: tuple(map(int, s.split(":"))), default=(0, 0), help="N:M, N respuestas con azar en M de esas preguntas")
    p.add_argument("--semilla", default="1")
    p.add_argument("--nombre", help="de la carpeta de salida; si no se dice, el del fichero de preguntas")
    p.add_argument("--entreno", nargs="+", help="la bolsa de práctica: se comprueba que ninguna pregunta salga de ella")
    taller.argumentos(p)
    a = p.parse_args(argv)
    m, preg = comprobar_cierre(a.dir), leer_preguntas(a.preguntas)
    vistas = {x["enunciado"].strip() for x in fo.leer_jsonl(a.entreno)} if a.entreno else set()
    if repes := [q for q, x in preg.items() if x["ej"]["enunciado"].strip() in vistas]:
        raise SystemExit(f"{len(repes)} preguntas estaban en la bolsa de práctica, por ejemplo {repes[0]}")
    reloj = Reloj(f"examen {a.dir.name}")
    hoja = Hoja(a.dir / f"examen-{a.nombre or Path(a.preguntas[0]).stem}", preg,
                cabecera(a.preguntas, respuestas=a.respuestas, votar_en=a.votar_en, curva=a.curva, semilla=a.semilla, max_fichas=a.max_fichas,
                         metodo=fo.sha_fichero(a.dir / "metodo.json")), reloj)
    votan = sorted((q for q, x in preg.items() if a.votar_en in q and not x.get("letras")), key=lambda q: hashlib.sha256(f"abierto/curva/{q}".encode()).digest())
    faltan = hoja.pendientes({q: 1 + (max(a.respuestas, a.curva[0]) if i < a.curva[1] else a.respuestas) for i, q in enumerate(votan)})
    if not faltan:
        return

    t = taller.Taller(a, taller.azar_de("examen", a.semilla))
    if m["manifiesto"] != t.sha:
        raise SystemExit("el método se preparó con otro manifiesto")
    if m["metodo"] == "aprender":
        aprender.cargar(t, m["resultado"], a.dir)
    elif m["metodo"] == "variaciones":
        variaciones.cargar(t, m["resultado"], a.dir)
    cua, ent, tipo, sin_leer = Cuaderno(t, a.dir) if m["metodo"] == "cuaderno" else None, {}, {}, []
    for q in dict.fromkeys(q for q, _ in faltan):
        x = preg[q]
        try:
            ent[q] = t.pl.entrada(x["ej"] | {"id": q})
        except ValueError as e:  # lleva fichas reservadas: ninguna versión puede leerla
            sin_leer.append(str(e))
            continue
        if cua and not x.get("letras"):
            f, antes = cua.de(x["ej"])
            ent[q], tipo[q] = t.con(antes, ent[q]), {"reconocido": f, "ejemplos": bool(antes)}
    if sin_leer:
        print(f"{len(sin_leer)} preguntas no se pueden leer: {sin_leer[0]}", flush=True)

    por_tope = defaultdict(list)  # las de tope muy distinto, aparte: el largo decide cuántas caben a la vez
    for q, k in faltan:
        if q in ent:
            por_tope[0 if preg[q].get("letras") else preg[q].get("max") or a.max_fichas].append((q, k))
    apuntar = lambda q, k, texto, fin, fichas: hoja.apuntar(q, k, texto, fin, fichas, len(ent[q]), **tipo.get(q, {}))
    with reloj:
        for tope, ts in sorted(por_tope.items()):
            if not tope:
                op = {q: [t.fichas(l) for l in preg[q]["letras"]] for q, _ in ts}
                if any(len(f) != 1 for x in op.values() for f in x):
                    raise SystemExit("una letra no es una sola ficha en este modelo")
                t.esc.elegir_una([ent[q] for q, _ in ts], [[f for f, in op[q]] for q, _ in ts], lambda i, j: apuntar(ts[i][0], 0, preg[ts[i][0]]["letras"][j], "eog", 1))
                continue
            sem = {(q, k): ru.semilla_intento(q, t.sha, (0, fo.CERO, 0), {0: t.azar}, k) for q, k in ts}
            t.esc.escribir([Peticion(ent[q], sem[q, k], azar=k > 0, tope=tope) for q, k in ts],
                           al_acabar=lambda i, y: apuntar(*ts[i], t.texto(y["f"]), y["x"], len(y["f"])))
    hoja.cerrar(sin_leer=len(sin_leer), leidas=t.esc.leidas, maquina=mo.maquina(t.d))


if __name__ == "__main__":
    main()
