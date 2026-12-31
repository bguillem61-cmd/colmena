"""Cómo va una carrera por tareas: aciertos, cortadas y fichas por respuesta, según el paso en que se escribieron. Solo lee los registros.

    python -m enjambre.por_tarea CARRERA [--tramos 4]
"""

from __future__ import annotations

import argparse
from collections import defaultdict
from pathlib import Path

from entrenar import formatos as fo

from .cuaderno_comun import cabeceras, tarea_de


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("carrera", type=Path)
    p.add_argument("--tramos", type=int, default=4)
    a = p.parse_args()
    banco, cs = fo.leer_banco(a.carrera / "banco.jsonl"), [c for _, c in cabeceras(a.carrera)]
    ultimo, t = max(c["paso"] for c in cs), defaultdict(lambda: defaultdict(lambda: [0, 0, 0, 0]))
    for c in cs:
        k = min(a.tramos - 1, c["paso"] * a.tramos // (ultimo + 1))
        for g in c["respuestas"]:
            for y, n in zip(g["r"], g["n"]):
                for q in (tarea_de(banco[g["e"]]), "TODO"):
                    x = t[q][k]
                    x[0], x[1], x[2], x[3] = x[0] + 1, x[1] + bool(n), x[2] + (y["x"] != "eog"), x[3] + len(y["f"])
    print(f"pasos 0 a {ultimo}, en {a.tramos} tramos: aciertos % / cortadas % / fichas por respuesta (respuestas)")
    for q in sorted(t, key=lambda q: (q == "TODO", q)):
        print(f"{q:26s}" + " | ".join(f"{100 * x[1] / x[0]:5.1f} {100 * x[2] / x[0]:5.1f} {x[3] / x[0]:5.0f} ({x[0]})" if (x := t[q][k])[0] else "      -" for k in range(a.tramos)))


if __name__ == "__main__":
    main()
