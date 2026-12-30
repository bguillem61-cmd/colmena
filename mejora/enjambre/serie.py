"""Varias carreras de un solo equipo, una detrás de otra en la misma máquina, que solo se diferencian en un ajuste. Elige el mejor valor.

    python3 -m enjambre.serie --cambia lr=2e-5,5e-5,1e-4 --ajustes "--azar <64 hex> --minutos 15" --bolsa bolsa.jsonl --salida $SALIDA

Cada carrera usa los mismos programas que una red de verdad (mesa, equipo y final), así que lo que se elige aquí vale allí. La nota sale de
los ejercicios apartados de la bolsa, que ninguna carrera practica, contestados sin azar. No se toca ningún examen.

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
import sys
import time
from pathlib import Path

from .hechos import leer

RAIZ = Path(__file__).resolve().parents[2]


def correr(*orden, **mas) -> None:
    print("$", shlex.join(map(str, orden)), flush=True)
    subprocess.run([sys.executable, "-m", *map(str, orden)], check=True, **mas)


def carrera(e: Path, a, ajustes: list[str]) -> Path:
    """Una red de un equipo, de principio a fin. Devuelve la carpeta del añadido cerrado."""
    if not (e / "mesa.json").exists():
        correr("enjambre.mesa", "crear", "--carpeta", e, "--config", Path(a.base) / "config.json", "--manifiesto", a.manifiesto, "--banco", a.bolsa, *ajustes)
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        puerto = s.getsockname()[1]
    m = subprocess.Popen([sys.executable, "-m", "enjambre.mesa", "servir", "--carpeta", str(e), "--puerto", str(puerto)])
    try:
        correr("enjambre.equipo", "--mesa", f"http://127.0.0.1:{puerto}", "--nombre", "a1", "--base", a.base, "--trabajo", e.with_name(e.name + "-equipo"), *shlex.split(a.equipo))
    finally:
        m.terminate()
        m.wait()
    correr("enjambre.final", "--carpeta", e, "--base", a.base, "--llama", a.llama)
    correr("enjambre.hechos", e, stdout=subprocess.DEVNULL)
    return sorted((e / "copias").glob("paso-*"))[-1]


def notas(d: Path) -> dict[str, dict]:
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
    p.add_argument("--bolsa", required=True)
    p.add_argument("--llama", default=str(RAIZ / "llama"))
    p.add_argument("--salida", type=Path, default=os.environ.get("SALIDA"))
    a = p.parse_args()
    nombre, valores = a.cambia.split("=")
    por, filas, hechas, t0 = {}, {}, {}, time.monotonic()

    def examinar(d: Path, apartados: Path) -> dict:
        correr("abierto.examen", d, "--preguntas", apartados, "--nombre", "apartados", "--base", a.base, "--manifiesto", a.manifiesto, *shlex.split(a.examen))
        return notas(d)

    def guardar(**mas) -> None:
        (a.salida / f"{nombre}.json").write_text(json.dumps({"ajuste": nombre, "minutos": round((time.monotonic() - t0) / 60, 1), "valores": filas} | mas, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    a.salida = Path(a.salida)
    a.salida.mkdir(parents=True, exist_ok=True)
    for v in map(float, valores.split(",")):
        e = a.salida / f"{nombre}-{v:g}"
        hechas[v] = carrera(e, a, [*shlex.split(a.ajustes), "--" + nombre.replace("_", "-"), f"{v:g}"])
        por[v] = examinar(hechas[v], e / "apartados.jsonl")
        d = leer(e / "diario.jsonl")
        tercio = max(1, len(d) // 3)
        filas[f"{v:g}"] = resumen(por[v]) | {"pasos": len(d), "k_media": round(sum(x["k"] for x in d) / len(d), 2), "ejercicios": sum(x["ejercicios"] for x in d),
                                             "aciertos_practicando": [round(100 * sum(x["aciertos"] for x in z) / len(z), 1) for z in (d[:tercio], d[-tercio:])]}
        guardar()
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
