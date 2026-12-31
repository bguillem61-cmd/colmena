#!/usr/bin/env python3
"""Solo para pruebas: un examen con preguntas de verdad, de las que se practican, y respuestas inventadas. Pide el Python que tiene Reasoning Gym, desde la carpeta mejora/.

  examen_de_mentira.py CARPETA RONDA AZAR_EN_HEXADECIMAL [PREGUNTAS [peor]]
"""
import pathlib, shutil, sys

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent.parent / "mejora"))
from abierto import examen_grande as eg  # noqa: E402
from abierto import examen_semana as es  # noqa: E402
from banco import gimnasio as gim  # noqa: E402
from comun.ficheros import guardar_jsonl, leer_jsonl, sha256_fichero  # noqa: E402

d, ronda, azar, cuantas = pathlib.Path(sys.argv[1]), int(sys.argv[2]), bytes.fromhex(sys.argv[3]), {"P": int(sys.argv[4]) if len(sys.argv) > 4 else 200, "R": 0, "E": 0, "N": 0}
d.mkdir(parents=True)
shutil.copy(es.TAREAS, d / "tareas.json")
eg.escribir(d / "examen-grande.jsonl", eg.examen(azar, gim.leer_tareas(d / "tareas.json"), cuantas, 1),
            {"v": 1, "ronda": ronda, "firma": "", "azar": azar.hex(), "para": "grande", "ensayo": True, "tareas_sha256": sha256_fichero(d / "tareas.json"), "codigo": "", "cuantas": cuantas})
# Antes acierta una de cada dos; después, además, una de cada ocho: doce puntos y medio más, y el extremo bajo del margen se queda en unos ocho. Con «peor», al revés.
menos, mas = (lambda i: i % 2 == 0), (lambda i: i % 2 == 0 or i % 8 == 1)
for v, acierta in zip(("base", "ensenado"), (mas, menos) if sys.argv[5:] == ["peor"] else (menos, mas)):
    guardar_jsonl(d / "respuestas" / v / "respuestas.jsonl", [{"id": f["id"], "texto": gim.canonica(f["ej"]) if acierta(i) else "<answer>no</answer>", "final": "eog", "fichas": 10}
                                                             for i, f in enumerate(leer_jsonl(d / "examen-grande.jsonl"))])
