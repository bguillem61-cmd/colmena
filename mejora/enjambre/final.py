"""Al acabar una carrera: pasa el último añadido al formato del motor de la red, lo revisa entero y lo cierra para el examen.

Se cierra como los métodos de `abierto/carrera.py`: con el sha256 de cada fichero en `metodo.json`, así `abierto.examen` lo puede
examinar igual que a los demás y se nota si algo cambia después. Si la copia del último paso falta, sale del estado que la mesa guarda en cada paso.

    python -m enjambre.final --carpeta E --base BASE --llama LLAMA_SRC
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path

import numpy as np

from entrenar import formatos as fo
from entrenar import modelo as mo
from entrenar.convertir import convertir, validar

from abierto.carrera import cerrar

from . import paquetes as pq
from .turnos import copia as copia_final


def ultima(e: Path) -> Path:
    """La carpeta del añadido con el que acabó la carrera."""
    copia = copia_final(e)
    if not (copia / "anadido" / "adapter_config.json").exists():
        s, conf = json.loads((e / "estado.json").read_text()), json.loads((e / "mesa.json").read_text())
        x = np.load(e / f"{s['archivo']}-pub.npy")
        if pq.huella(x) != s["huella"]:
            raise SystemExit("el estado guardado no es el del último paso")
        pq.guardar_copia(x, {n: tuple(f) for n, f in conf["formas"].items()}, copia / "anadido", conf["origen"], conf["ajustes"]["r"], 2 * conf["ajustes"]["r"])
        print(f"faltaba {copia.name}: sale del estado guardado", flush=True)
    return copia


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    for x in ("--carpeta", "--base", "--llama"):
        p.add_argument(x, required=True)
    a = p.parse_args()
    e = Path(a.carpeta)
    aj, copia = json.loads((e / "mesa.json").read_text())["ajustes"], ultima(e)
    convertir(copia / "anadido", a.base, a.llama, copia / "anadido.gguf")
    v = validar(copia / "anadido.gguf", mo.leer_config(a.base), aj["objetivos"], anadido=copia / "anadido", r=aj["r"], alfa=2 * aj["r"])
    fo.guardar_json(copia / "conversion.json", v)
    conf, d = json.loads((e / "mesa.json").read_text()), list(fo.leer_jsonl(e / "diario.jsonl"))
    cerrar(copia, {"metodo": "aprender", "minutos": round(sum(x["segundos"] for x in d) / 60, 2), "semilla": conf["azar"], "manifiesto": conf["manifiesto"],
                   "resultado": {"pasos": len(d), "lr": aj["lr"], "r": aj["r"], "objetivos": aj["objetivos"], "equipos": sorted({q for x in d for q in x["equipos"]})},
                   "gastado": {"escritas": sum(x["escritas"] for x in d), "aprendidas": sum(x["posiciones"] for x in d)}, "entreno": [conf["banco"]],
                   "ejercicios": conf["ejercicios"], "opciones": aj})
    print(f"añadido de {copia.name} listo para la red: {v['bytes'] / 1e6:.1f} MB, sha256 {v['sha256']}")


if __name__ == "__main__":
    main()
