"""Cuántas máquinas y cuánto tiempo hacen falta para un examen completo, con lo medido en un ensayo.

  python -m veredicto.planes CARPETA_DEL_ENSAYO --leer 70 --escribir 14                 cuatro núcleos, una pregunta cada vez
  python -m veredicto.planes CARPETA_DEL_ENSAYO --leer 8000 --escribir 900 --gpu        una gráfica con 16 preguntas a la vez

--leer y --escribir son fichas por segundo de esa máquina. Las fichas por pregunta salen del ensayo.

  python -m veredicto.planes --cabe [--fichas tokenizer.json]
Comprueba que cada pregunta pública y su tope más largo caben en la memoria del motor. Una ficha ocupa al menos un octeto, así que
los octetos dan un máximo seguro; con el fichero de fichas del modelo se cuentan de verdad.
"""

from __future__ import annotations

import argparse
import math
import sys
from collections import defaultdict
from pathlib import Path

from comun.ficheros import leer_jsonl

from . import descargar
from .bloques import BLOQUES, PAPELES, REGLA, REPARTO, TOPES, tope
from .examen import CONTEXTO
from .preguntas import _ejercicio

PLANTILLA = 64  # fichas de sobra para lo que añade la plantilla del modelo


def fichas_por_pregunta(carpeta: Path, papel="base") -> dict[str, tuple[float, float]]:
    """{bloque: (leídas, escritas)} de media, con las respuestas que haya de ese papel."""
    s = defaultdict(lambda: [0, 0, 0])
    for f in (carpeta / "respuestas").glob(papel + "-*.jsonl"):
        for x in leer_jsonl(f):
            for k, v in enumerate((1, x["lectura"], x["fichas"])):
                s[x["q"][0]][k] += v
    return {b: (l / n, e / n) for b, (n, l, e) in s.items()}


def horas(medias: dict, papel: str, leer: float, escribir: float, bloques: str | None = None) -> float:
    return sum(BLOQUES[b].tamano * (medias[b][0] / leer + medias[b][1] / escribir) for b in PAPELES[papel] if b in medias and (bloques is None or b in bloques)) / 3600


def cabe(fichero_fichas: str | None = None) -> bool:
    """¿Caben la pregunta más larga de cada conjunto público y su respuesta más larga?"""
    contar, todo, largos = (lambda t: len(t.encode())), True, {k: v[-1] for k, v in TOPES.items()}
    if fichero_fichas:
        from entrenar.plantilla import Fichero
        try:
            f = Fichero(fichero_fichas)
        except ModuleNotFoundError:
            raise SystemExit("para contar fichas hace falta el paquete «tokenizers»: está en entrenar/requisitos.txt") from None
        contar = lambda t: len(f.fichas(t))
    for b, partes in REPARTO.items():
        for c, _ in partes:
            ejs = [_ejercicio(c, i, bytes(32)) for i in range(len(descargar.leer(c)))]
            largo = max(contar(ej["enunciado"]) for ej in ejs) + PLANTILLA
            bien = largo + tope(b, c, largos) <= CONTEXTO
            todo &= bien
            print(f"{b} {c}: pregunta más larga, {largo} {'fichas' if fichero_fichas else 'octetos'} con la plantilla; tope {tope(b, c, largos)}; "
                  f"{'cabe' if bien else 'NO CABE' if fichero_fichas else 'no es seguro: cuenta las fichas'}")
    return todo


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("carpeta", type=Path, nargs="?")
    ap.add_argument("--cabe", action="store_true")
    ap.add_argument("--fichas", help="tokenizer.json del modelo")
    ap.add_argument("--leer", type=float)
    ap.add_argument("--escribir", type=float)
    ap.add_argument("--mayor", type=float, default=0.5, help="velocidad del hermano grande respecto al original")
    ap.add_argument("--minutos", type=float, default=60, help="cuánto puede durar cada parte")
    ap.add_argument("--gpu", action="store_true")
    a = ap.parse_args(argv)
    if a.cabe:
        return 0 if cabe(a.fichas) else 1
    if not (a.carpeta and a.leer and a.escribir):
        ap.error("hacen falta la carpeta del ensayo, --leer y --escribir")
    m = fichas_por_pregunta(a.carpeta)
    if faltan := set(BLOQUES) - set(m):
        print("sin medir todavía:", ", ".join(sorted(faltan)))
    for b, (l, e) in sorted(m.items()):
        print(f"{b}: lee {l:.0f} y escribe {e:.0f} fichas por pregunta; {l / a.leer + e / a.escribir:.2f} s; {BLOQUES[b].tamano} preguntas, {BLOQUES[b].tamano * (l / a.leer + e / a.escribir) / 3600:.2f} h")
    total = {p: horas(m, p, a.leer, a.escribir) / (a.mayor if p == "mayor" else 1) for p in PAPELES}
    print("horas de máquina:", {p: round(h, 2) for p, h in total.items()}, "en total", round(sum(total.values()), 2))
    sin_s = lambda p: horas(m, p, a.leer, a.escribir, "".join(b for b in PAPELES[p] if b != "S"))
    trabajos = {"todo el examen": sum(total.values()), "solo V, original y candidato": 2 * horas(m, "base", a.leer, a.escribir, "V"),
                "repaso del 10 %": 2 * sin_s("base") * float(REGLA["repaso_parte"])}
    for n, h in trabajos.items():
        print(f"{n}: {h:.2f} h de máquina" + ("" if a.gpu else f"; {max(1, math.ceil(h * 60 / a.minutos))} partes de {a.minutos:.0f} minutos o menos"))


if __name__ == "__main__":
    sys.exit(main())
