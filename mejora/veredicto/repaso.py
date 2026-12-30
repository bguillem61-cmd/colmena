"""El repaso del 10 %: otra máquina vuelve a contestar una parte del examen, elegida cuando ya no se puede cambiar nada.

  python -m veredicto.repaso sortear CARPETA       apunta el resumen de las respuestas y espera una ronda de azar posterior
  python -m veredicto.repaso hacer CARPETA --papel base --base b.gguf --parte 0/4         (en otra máquina)
  python -m veredicto.repaso unir CARPETA

Entre ordenadores distintos el mismo modelo no escribe siempre lo mismo: cambian entre 3 y 5 notas de cada 100.
Por eso no se exige el mismo texto, sino dos cosas: al menos un 90 % de notas iguales, y que la ventaja del
candidato sobre el original no cambie más de 2 puntos.
"""

from __future__ import annotations

import argparse
import hashlib
import time
from fractions import Fraction
from pathlib import Path

from comun.azar_publico import comprobar, instante, pedir_ronda, ronda_en
from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, sha256_fichero

from . import examen
from .bloques import REGLA

DOS = ("base", "candidato")
ESPERA = 30  # segundos entre apuntar las respuestas y la ronda que elige qué se repasa


def elegir(preguntas: list[dict], respuestas_sha: list[str], azar: bytes) -> list[dict]:
    """El 10 % de las preguntas, por sorteo. Las del bloque S no: solo se hacen en la máquina sin registro público."""
    ps = [f for f in preguntas if f["b"] != "S"]
    clave = b"rv1/mejora/repaso" + azar + "".join(respuestas_sha).encode()
    k = -(-len(ps) * Fraction(REGLA["repaso_parte"]) // 1)
    ids = {f["q"] for f in sorted(ps, key=lambda f: hashlib.sha256(clave + f["q"].encode()).digest())[:int(k)]}
    return [f for f in ps if f["q"] in ids]


def comprobar_sorteo(s: dict, respuestas_sha: list[str]) -> list[str]:
    try:
        if s["respuestas_sha256"] != respuestas_sha:
            return ["repaso: las respuestas han cambiado después de sortear el repaso"]
        if instante(s["ronda"]) < s["hora"] + ESPERA or comprobar(s["ronda"], bytes.fromhex(s["firma"])).hex() != s["azar"]:
            return ["repaso: el sorteo no es válido"]
    except (KeyError, ValueError, TypeError) as e:
        return [f"repaso: sorteo ilegible ({type(e).__name__})"]
    return []


def sortear(carpeta: Path) -> None:
    ruta = carpeta / "repaso-sorteo.json"
    if ruta.exists():
        raise SystemExit("el repaso ya está sorteado: no se sortea dos veces")
    sha = [sha256_fichero(carpeta / f"respuestas-{p}.jsonl") for p in DOS]
    hora = int(time.time())
    ronda = ronda_en(hora + ESPERA) + 1
    azar, firma = pedir_ronda(ronda, esperar=True)
    guardar_json(ruta, {"respuestas_sha256": sha, "hora": hora, "ronda": ronda, "firma": firma.hex(), "azar": azar.hex()})
    print(len(elegir(leer_jsonl(carpeta / "preguntas.jsonl"), sha, azar)), "preguntas para repasar en otra máquina")


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("orden", choices=["sortear", "hacer", "unir"])
    ap.add_argument("carpeta", type=Path)
    a, resto = ap.parse_known_args(argv)
    if a.orden == "sortear":
        return sortear(a.carpeta)
    # El repaso es un examen más pequeño dentro de su propia carpeta, con la misma congelación.
    sub = a.carpeta / "repaso"
    if not (sub / "preguntas.jsonl").exists():
        s = leer_json(a.carpeta / "repaso-sorteo.json")
        guardar_json(sub / "congelacion.json", leer_json(a.carpeta / "congelacion.json"))
        guardar_jsonl(sub / "preguntas.jsonl", elegir(leer_jsonl(a.carpeta / "preguntas.jsonl"), s["respuestas_sha256"], bytes.fromhex(s["azar"])))
    if a.orden == "unir":  # solo se repasan el original y el candidato
        return print({p: len(faltan) for p, faltan in examen.unir(sub).items() if p in DOS}, "por contestar")
    examen.main([a.orden, str(sub), *resto])


if __name__ == "__main__":
    main()
