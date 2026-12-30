"""Los enunciados que ya se han usado para medir la dificultad no pueden salir en un examen.

  python -m proxima.gastadas apuntar PREGUNTAS.jsonl…      añade sus huellas a gastadas.txt

De cada enunciado se guarda el principio de su sha256. `banco2.para_examen` no da ninguno que esté aquí ni acepta las etiquetas de abajo.
"""

from __future__ import annotations

import sys
from functools import cache
from pathlib import Path

from comun.ficheros import guardar_texto, leer_jsonl, sha256_texto

LISTA = Path(__file__).with_name("gastadas.txt")
ETIQUETAS = frozenset({"calibrar", "ver", "prueba", "variedad", "cuenta"})  # semillas con las que se ha probado y medido


def huella(enunciado: str) -> str:
    return sha256_texto(enunciado)[:16]


@cache
def gastadas() -> frozenset[str]:
    return frozenset(LISTA.read_text(encoding="ascii").split()) if LISTA.exists() else frozenset()


def apuntar(rutas) -> tuple[int, int]:
    nuevas = {huella(f["ej"]["enunciado"] if "ej" in f else f["enunciado"]) for r in rutas for f in leer_jsonl(r)}
    todas = gastadas() | nuevas
    guardar_texto(LISTA, "\n".join(sorted(todas)) + "\n")
    gastadas.cache_clear()
    return len(nuevas), len(todas)


if __name__ == "__main__":
    if len(sys.argv) < 3 or sys.argv[1] != "apuntar":
        raise SystemExit(__doc__)
    print("de estos ficheros, %d; en total, %d" % apuntar(sys.argv[2:]))
