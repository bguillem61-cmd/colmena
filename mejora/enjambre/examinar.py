"""La máquina que examina: contesta un mismo examen con el modelo de partida y con cada red cerrada, y deja las respuestas como las lee decidir.py.

    python3 -m enjambre.examinar --examen 4 --examenes URL --redes URL --versiones '[{"version": "base", "votos": 3, "copias": ["breve"], "todo": true},
        {"version": "red4", "red": "red4-1", "todo": true}, {"version": "red1", "red": "red1-1"}]' --salida $SALIDA

Si la red se ha hecho en esta misma máquina, usa la de aquí; si no, baja REDES/NOMBRE.tgz (los hace `recoger --redes`). Baja EXAMENES/examen-K.preguntas.jsonl,
y espera si todavía no está. Sin «todo», contesta solo los
tipos practicados. «copias»: las mismas preguntas con la frase breve o dichas con otras palabras. «votos»: respuestas con azar a cada pregunta de los
tipos practicados. «curva», N:M: N respuestas con azar a M de ellas. «solo_copias»: sin las preguntas normales, que las contesta otra máquina. «publicas»: contesta además EXAMENES/publicas.preguntas.jsonl.cif, que va cifrado
porque son preguntas de otros (bajar.py). Deja SALIDA/respuestas/K-VERSION/ y publicas-VERSION/. Si una versión falla, se dice y se sigue.
"""

from __future__ import annotations

import argparse
import json
import os
import shlex
import shutil
import subprocess
from pathlib import Path

from .bajar import bajar
from .turnos import correr


def preguntas(f: Path, k: int, todo: bool) -> Path:
    """El examen entero, o solo sus preguntas de tipos practicados."""
    if todo:
        return f
    p = f.with_name(f"solo-p-{f.name}")
    p.write_text("".join(l for l in f.read_text(encoding="utf-8").splitlines(True) if json.loads(l)["q"].startswith(f"{k}-P-")), encoding="utf-8")
    return p


def recoger(de: Path, a: Path) -> None:
    a.mkdir(parents=True, exist_ok=True)
    for x in de.glob("*.json*"):
        if not x.name.startswith("lote-"):
            shutil.move(x, a / x.name)
    print("CONTESTADO", a.name, flush=True)


def carpeta(salida: Path, v: dict) -> Path:
    """Dónde está, o dónde se dejará, el método cerrado de una versión."""
    d = salida / v.get("red", v["version"])
    copias = sorted(d.glob("copias/paso-*/metodo.json"))
    return copias[-1].parent if copias else d


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--examen", type=int, required=True)
    p.add_argument("--examenes", required=True, help="dirección de la carpeta de los exámenes")
    p.add_argument("--redes", default="", help="dirección de la carpeta de las redes")
    p.add_argument("--versiones", type=json.loads, required=True)
    p.add_argument("--espera", type=float, default=45.0, help="minutos que se aguarda a que exista cada cosa")
    p.add_argument("--opciones", default="", help="más opciones de abierto.examen")
    p.add_argument("--datos", type=Path, default=os.environ.get("DATOS"))
    p.add_argument("--salida", type=Path, default=os.environ.get("SALIDA"))
    a = p.parse_args()
    k, mal = a.examen, []
    datos, salida = Path(a.datos), Path(a.salida)
    for v in a.versiones:
        d = carpeta(salida, v)
        try:
            if v.get("red"):
                if not (d / "metodo.json").exists():
                    bajar(f"{a.redes}/{v['red']}.tgz", d, espera=a.espera)
            elif not (d / "metodo.json").exists():
                correr("abierto.carrera", v["version"], "--semilla", 1, "--salida", d)
            for copia in (*(() if v.get("solo_copias") else ("preguntas",)), *v.get("copias", [])):
                f = datos / f"examen-{k}.{copia}.jsonl"
                if not f.exists():
                    bajar(f"{a.examenes}/{f.name}", f, espera=a.espera)
                normal = copia == "preguntas"
                nombre, op = f"{k}" + ("" if normal else f"-{copia}"), shlex.split(a.opciones)
                if normal and v.get("votos"):
                    op += ["--respuestas", v["votos"], "--votar-en=-P-"]
                if v.get("curva") and copia != "otras":
                    op += ["--curva", v["curva"], *([] if normal else ["--votar-en=-P-"])]
                correr("abierto.examen", d, "--preguntas", preguntas(f, k, not normal or v.get("todo", False)), "--nombre", nombre, *op)
                recoger(d / f"examen-{nombre}", salida / "respuestas" / (f"{k}-{v['version']}" + ("" if normal else f"-{copia}")))
        except (subprocess.CalledProcessError, SystemExit, OSError) as e:
            mal.append(v["version"])
            print(f"FALLA {v['version']}: {e}", flush=True)
    for v in (v for v in a.versiones if v.get("publicas") and v["version"] not in mal):  # al final y sin esperar: si no están, lo demás ya está hecho
        d, f = carpeta(salida, v), datos / "publicas.preguntas.jsonl"
        try:
            if not f.exists():
                bajar(f"{a.examenes}/{f.name}.cif", f, espera=min(a.espera, 3))
            correr("abierto.examen", d, "--preguntas", f, "--nombre", "publicas", *shlex.split(a.opciones))
            recoger(d / "examen-publicas", salida / "respuestas" / ("publicas-base" if v["version"] == "base" else f"publicas-{v['version']}-{k}"))
        except (subprocess.CalledProcessError, SystemExit, OSError) as e:
            mal.append("publicas-" + v["version"])
            print(f"FALLA publicas-{v['version']}: {e}", flush=True)
    print("EXAMEN", k, "contestado por todas" if not mal else f"sin {mal}", flush=True)
    raise SystemExit(bool(mal))


if __name__ == "__main__":
    main()
