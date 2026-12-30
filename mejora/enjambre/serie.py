"""Varias carreras de un solo equipo, una detrás de otra en la misma máquina, que solo se diferencian en un ajuste. Elige el mejor valor.

    python3 -m enjambre.serie --cambia lr=2e-5,5e-5,1e-4 --ajustes "--azar <64 hex> --minutos 15" --bolsa bolsa.jsonl --salida $SALIDA

Cada carrera usa los mismos programas que una red de verdad (mesa, equipo y final), así que lo que se elige aquí vale allí. La nota sale de
los ejercicios apartados de la bolsa, que ninguna carrera practica, contestados sin azar. No se toca ningún examen.

Con prisa, cada valor puede ir en una máquina, `--cambia lr=2e-5` y demás, y al final se juntan y se elige igual:

    python3 -m enjambre.serie --cambia lr --juntar A/lr-2e-05 B/lr-5e-05 C/lr-0.0001 --salida CARPETA

La regla, escrita antes de ver nada: gana el valor con más aciertos; pero si uno más pequeño queda a menos de un error típico de él, se coge el
más pequeño de los que cumplen eso. Con más equipos la tasa todavía sube, y una tasa corta solo aprende más despacio; una larga lo estropea.
"""

from __future__ import annotations

import argparse
import json
import math
import os
import shlex
import socket
import subprocess
import time
from pathlib import Path

from . import turnos
from .hechos import juntar, leer
from .turnos import correr

RAIZ = Path(__file__).resolve().parents[2]


def puerto_libre() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def notas(d: Path) -> dict[str, dict]:
    juntar(d / "examen-apartados")
    f, = d.glob("examen-apartados/respuestas.jsonl")
    return {x["q"]: x for x in leer(f)}


def comparar(suyas: dict, otras: dict) -> tuple[float, float]:
    """Diferencia en puntos sobre 100, pregunta a pregunta, y su error típico."""
    d = [int(bool(suyas[q]["laxo"])) - int(bool(otras[q]["laxo"])) for q in suyas]
    m = sum(d) / len(d)
    return round(100 * m, 2), round(100 * math.sqrt(sum((x - m) ** 2 for x in d) / (len(d) - 1) / len(d)), 2)


def resumen(ns: dict) -> dict:
    n = len(ns)
    return {"preguntas": n, "aciertos": round(100 * sum(bool(x["laxo"]) for x in ns.values()) / n, 2), "cortadas": round(100 * sum(x["fin"] != "eog" for x in ns.values()) / n, 2),
            "fichas_por_respuesta": round(sum(x["fichas"] for x in ns.values()) / n, 1)}


def elegir(por: dict[float, dict]) -> float:
    mejor = max(por, key=lambda v: (sum(bool(x["laxo"]) for x in por[v].values()), -v))
    cerca = [v for v in por if v < mejor and (d := comparar(por[mejor], por[v]))[0] < d[1]]
    return min([mejor, *cerca])


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--cambia", required=True, metavar="AJUSTE=V1,V2,…", help="el ajuste de la mesa que cambia de una carrera a otra")
    p.add_argument("--ajustes", default="", help="los de la mesa, comunes a todas")
    p.add_argument("--equipo", default="", help="opciones del equipo")
    p.add_argument("--examen", default="", help="opciones de abierto.examen")
    p.add_argument("--base", default=os.environ.get("BASE"))
    p.add_argument("--manifiesto", default=os.environ.get("MANIFIESTO"))
    p.add_argument("--bolsa")
    p.add_argument("--juntar", nargs="+", type=Path, default=[], metavar="CARPETA", help="carreras ya hechas en otras máquinas: solo elige")
    p.add_argument("--sin-base", action="store_true", help="no examina el modelo de partida, que solo hace falta para saber cuánto mejora cada uno")
    p.add_argument("--llama", default=str(RAIZ / "llama"))
    p.add_argument("--salida", type=Path, default=os.environ.get("SALIDA"))
    a = p.parse_args()
    nombre, _, valores = a.cambia.partition("=")
    if a.juntar:
        por = {json.loads((e / "mesa.json").read_text())["ajustes"][nombre]: notas(turnos.copia(e)) for e in a.juntar}
        a.salida.mkdir(parents=True, exist_ok=True)
        (a.salida / f"{nombre}.json").write_text(json.dumps({"ajuste": nombre, "valores": {f"{v:g}": resumen(n) for v, n in sorted(por.items())}, "elegido": elegir(por)}, ensure_ascii=False, indent=1) + "\n",
                                                 encoding="utf-8")
        return print("ELEGIDO:", nombre, f"{elegir(por):g}")
    por, filas, t0 = {}, {}, time.monotonic()

    def examinar(d: Path, apartados: Path) -> dict:
        correr("abierto.examen", d, "--preguntas", apartados, "--nombre", "apartados", "--base", a.base, "--manifiesto", a.manifiesto, *shlex.split(a.examen))
        return notas(d)

    def guardar(**mas) -> None:
        (a.salida / f"{nombre}.json").write_text(json.dumps({"ajuste": nombre, "minutos": round((time.monotonic() - t0) / 60, 1), "valores": filas} | mas, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    a.salida = Path(a.salida)
    a.salida.mkdir(parents=True, exist_ok=True)
    for v in map(float, valores.split(",")):
        e, x = a.salida / f"{nombre}-{v:g}", {}
        filas[f"{v:g}"] = x
        try:  # si algo falla, lo demás se hace igual: el rato de tarjeta ya está gastado
            turnos.crear(e, a.base, a.manifiesto, a.bolsa, [*shlex.split(a.ajustes), "--" + nombre.replace("_", "-"), f"{v:g}"])
            if not turnos.acabada(e):  # si la máquina se ha apagado y ha vuelto, lo hecho no se repite
                turnos.carrera(e, a.base, puerto_libre(), a.salida, "a1", shlex.split(a.equipo))
            turnos.cerrar(e, a.base, a.llama)
            d = leer(e / "diario.jsonl")
            tercio = max(1, len(d) // 3)
            x |= {"pasos": len(d), "k_media": round(sum(y["k"] for y in d) / len(d), 2), "ejercicios": sum(y["ejercicios"] for y in d),
                  "aciertos_practicando": [round(100 * sum(y["aciertos"] for y in z) / len(z), 1) for z in (d[:tercio], d[-tercio:])]}
            guardar()
            por[v] = examinar(turnos.copia(e), e / "apartados.jsonl")
            x |= resumen(por[v])
        except (subprocess.CalledProcessError, RuntimeError, LookupError, ValueError, OSError) as f:
            x["falla"] = f"{type(f).__name__}: {f}"[:400]
            print("FALLA", nombre, v, x["falla"], flush=True)
        guardar()
    if not por:
        raise SystemExit("ninguna carrera ha llegado al final")
    if a.sin_base:
        return guardar(elegido=elegir(por))
    base = a.salida / "base"
    if not (base / "metodo.json").exists():
        correr("abierto.carrera", "base", "--semilla", 1, "--salida", base, "--base", a.base, "--manifiesto", a.manifiesto)
    nada = examinar(base, e / "apartados.jsonl")
    for v, ns in por.items():
        filas[f"{v:g}"]["mejora"], filas[f"{v:g}"]["error"] = comparar(ns, nada)
    guardar(base=resumen(nada), elegido=elegir(por))
    print("ELEGIDO:", nombre, f"{elegir(por):g}", json.dumps(filas, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
