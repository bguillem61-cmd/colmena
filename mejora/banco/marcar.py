"""Corrige intentos con los correctores del banco. Es el paso entre generar intentos y elegir con cuáles se entrena.

Acepta los intentos hechos en una GPU y los recibos que entregan los voluntarios de la red (tipos.Recibo o su sobre).
Escribe una línea por intento: {"e": ejercicio, "t": turno, "a": intento, "ok": acierto}. Un intento cuenta como
acierto si el resultado es correcto, está en español, es de tamaño razonable y terminó por sí solo.

  python -m banco.marcar --banco datos/es-1/banco.jsonl datos/es-1/recuerdo.jsonl --manifiesto man.json \\
      --base carpeta-con-tokenizer.json --intentos recibos/ intentos/ --salida marcas.jsonl
"""

from __future__ import annotations

import argparse
import sys
from collections import Counter

from comun.correctores import corregir
from comun.ficheros import guardar_jsonl, leer_jsonl


def marcar(banco: dict, intentos: dict, texto) -> list[dict]:
    """intentos: {(ejercicio, turno): [{"f": fichas, "x": final}]}; texto: función de fichas a texto."""
    r = []
    for (e, t), ys in sorted(intentos.items()):
        ej = banco.get(e)
        if ej is None:
            raise ValueError(f"intentos de un ejercicio que no está en el banco: {e}")
        for a, y in enumerate(ys):
            n = None if ej["corrector"] == "recuerdo" else corregir(ej, texto(y["f"]))
            r.append({"e": e, "t": t, "a": a, "ok": bool(n and n.robusta and n.limpia and y["x"] == "eog")})
    return r


def main(args=None) -> int:
    from entrenar.formatos import leer_intentos
    from entrenar.plantilla import Fichero, leer_manifiesto

    p = argparse.ArgumentParser(prog="python -m banco.marcar")
    p.add_argument("--banco", nargs="+", required=True)
    p.add_argument("--manifiesto", required=True)
    p.add_argument("--base", required=True)
    p.add_argument("--intentos", nargs="+", required=True)
    p.add_argument("--salida", required=True)
    a = p.parse_args(args)
    banco = {e["id"]: e for f in a.banco for e in leer_jsonl(f)}
    _, sha = leer_manifiesto(a.manifiesto)
    ms = marcar(banco, leer_intentos(a.intentos, sha), Fichero(a.base).texto)
    guardar_jsonl(a.salida, ms)
    por = Counter(banco[m["e"]]["familia"] for m in ms if m["ok"])
    print(f"{len(ms)} intentos corregidos, {sum(m['ok'] for m in ms)} acertados, {len(por)} familias con algún acierto")
    return 0


if __name__ == "__main__":
    sys.exit(main())
