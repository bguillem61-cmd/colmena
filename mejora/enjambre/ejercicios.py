"""Que los ejercicios de una carrera sean los que salen de su azar y de lo que practica su IA. Quien la abre no los elige: si pudiera, pondría unos regalados, o unos que se sabe de memoria, y los cobraría.

    python -m enjambre.ejercicios CARPETA --de asp.json          los fabrica otra vez y dice si son los mismos. Pide Reasoning Gym

Lo mira cada equipo antes de entrar (equipo.py) y cada puesto antes de pagar (registros.py). `--de`: el fichero de la aspirante a la que se enseña; sin él, lo que practica la IA con la que nació la red.
El azar no puede ser cualquiera: es el de una ronda pública de poco antes de abrir la carrera, que va en su nombre («ronda N»). Así nadie prueba azares hasta que le salgan unos fáciles.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path

from comun import azar_publico as ap
from entrenar import filtro
from entrenar import formatos as fo

RATO = 900  # segundos que puede tener ya la ronda al abrir: fabricar 24.000 ejercicios en un servidor pequeño tarda minutos
SERIE = Path(__file__).resolve().parents[1] / "datos" / "grande"
NO = "NO SON: "
ESPERA = 3600  # segundos de reloj a que los fabrique otro proceso. Lo normal es que lo corte antes su tiempo de procesador (gimnasio.TOPE)


class NoSon(Exception):
    """Los ejercicios no son los que tocan. No es un fallo de este ordenador."""


def escoger(todos: dict[str, dict], a: dict) -> tuple[list[str], list[str]]:
    """De lo que se fabrica, lo que se practica y lo que queda apartado: toda la bolsa menos los últimos y lo que parezca llevar datos de alguien."""
    comunes = filtro.palabras_comunes(x["enunciado"] for x in todos.values())
    valen = [e for e, x in todos.items() if not (filtro.motivo(x, comunes) if a["filtrar"] == "si" else filtro.origen_malo(x))]
    return sorted(valen[:len(valen) - a["apartar"]]), valen[len(valen) - a["apartar"]:]


def de_quien(aspirante=None) -> tuple[str, dict[str, list[int]], int]:
    """(nombre, tareas, cuántos se fabrican) de una aspirante, por su fichero, o de la IA con la que nació la red."""
    if aspirante:
        import aspirantes as asp

        b = Path(aspirante).read_bytes()
        a = asp.leer(b)
        return asp.nombre(b), json.loads(a["tareas"]), json.loads(a["serie"])["ejercicios"]
    serie = json.loads((SERIE / "de_serie.json").read_text(encoding="utf-8"))
    return "", {t: x["niveles"] for t, x in json.loads((SERIE.parents[1] / serie["tareas"]).read_text(encoding="utf-8"))["tareas"].items()}, serie["ejercicios"]


def ronda(conf: dict) -> int:
    """La que dice la carrera en su nombre, si es de poco antes de abrirla."""
    m = re.fullmatch(r"ronda ([1-9][0-9]{0,15})", conf.get("nombre") or "")
    if not m:
        raise NoSon("no dice de qué ronda pública salen sus ejercicios")
    hace = conf["relevo"]["desde"] / 1000 - ap.instante(int(m[1]))
    if not 0 <= hace <= RATO:
        raise NoSon(f"la ronda {m[1]}, de la que dice que salen sus ejercicios, no es de cuando se abrió")
    return int(m[1])


def comprobar(conf: dict, aspirante=None, procesos=1) -> int:
    """Los fabrica otra vez. Devuelve la ronda de la que tienen que salir: que su azar sea el de `conf` lo mira quien sepa preguntarlo."""
    from . import niveles

    nombre, tareas, cuantos = de_quien(aspirante)
    if conf.get("aspirante", "") != nombre:
        raise NoSon("la carrera es de otra IA")
    n, lista = ronda(conf), niveles.lista_de(conf, tareas)
    if {"tareas", "sondeo"} & conf.keys() and not (conf.get("sigue_a") and niveles.vale(lista)):
        raise NoSon("lo que dice que practica no puede ser")
    todos = {e["id"]: e for e in niveles.fabricar(lista, conf["azar"], cuantos, procesos)}
    ids, _ = escoger(todos, conf["ajustes"])
    h = hashlib.sha256()
    for e in ids:
        h.update((fo.linea(todos[e]) + "\n").encode())
    if h.hexdigest() != conf["banco"]:
        raise NoSon("los ejercicios no son los que salen de su azar y de lo que practica esa IA")
    return n


def aparte(conf: dict, aspirante: str, trabajo: Path, procesos=0, espera=0):
    """Lo mismo en otro proceso, que tarda alrededor de medio minuto y mientras se puede ir abriendo la IA. Devuelve con qué se espera a lo que diga: lanza NoSon si no son los que tocan. Una lista que no se acaba de
    fabricar en su tiempo no son los que tocan: quien abrió la carrera tampoco pudo, y la puede haber hecho alguien para parar a quien la compruebe. `espera`: además, segundos de reloj."""
    f = trabajo / "mirar.json"
    f.write_text(json.dumps(conf), encoding="utf-8")
    p = subprocess.Popen([sys.executable, "-s", "-m", "enjambre.ejercicios", str(f), "--de", aspirante or "", "--procesos", str(procesos or (1 if os.name == "nt" else min(4, os.cpu_count() or 1)))],  # en Windows no hay tope de procesador: uno solo, que se para con él
                         stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, encoding="utf-8", cwd=SERIE.parents[1])

    def dice() -> str:
        try:
            t = p.communicate(timeout=espera or ESPERA)[0].strip().rpartition("\n")[2]
        except subprocess.TimeoutExpired:
            p.kill()
            p.stdout.close()  # sin esperar a los que haya lanzado él: los para su propio tiempo de procesador
            p.wait()
            raise NoSon(f"los ejercicios no se han acabado de fabricar en {(espera or ESPERA) // 60} minutos") from None
        if p.returncode < 0:  # se le acabó el tiempo donde ni siquiera podía decirlo
            raise NoSon("los ejercicios no se acaban de fabricar")
        if p.returncode == 1 and t.startswith(NO):
            raise NoSon(t.removeprefix(NO))
        if p.returncode:
            raise RuntimeError(f"no he podido mirar si los ejercicios son los que tocan: {t}")
        return t
    return dice


def main() -> int:
    from banco import gimnasio as gim

    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("carpeta", type=Path, help="la de una carrera, o su mesa.json")
    p.add_argument("--de", default="", metavar="ASP.json")
    p.add_argument("--procesos", type=int, default=1)
    p.add_argument("--tope", type=int, default=gim.TOPE, help="segundos de procesador")
    a = p.parse_args()
    gim.con_tope(a.tope)
    f = a.carpeta / "mesa.json" if a.carpeta.is_dir() else a.carpeta
    try:
        n = comprobar(json.loads(f.read_text(encoding="utf-8")), a.de, a.procesos)
    except (NoSon, gim.NoAcaba) as e:
        print(f"{NO}{e}", file=sys.stderr)
        return 1
    print(f"son los que salen de la ronda {n}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
