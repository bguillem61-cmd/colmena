"""La bolsa de práctica: miles de ejercicios de los tipos que se pueden practicar, sacados de un número público.

  python -m abierto.bolsa --ronda R --salida bolsa.jsonl [--tipos tipos.json] [--cuantos 20000]
  python -m abierto.bolsa --comprobar bolsa.jsonl

Los fabrica el banco, sin cambiar nada suyo. No entra ningún ejercicio de los que el banco aparta para examinar, así que
ninguno puede salir en un examen de esta carpeta. Tampoco entra el que se parezca a una pregunta de las pruebas públicas.
Lo mismo de cada tipo, turnando los niveles que valen, y barajados: se pueden usar por orden desde el principio.
Cada renglón es un ejercicio del banco, con su procedencia, más su «nivel».
"""

from __future__ import annotations

import argparse
import sys
from collections import Counter
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path

from comun import azar_publico
from comun.aleatorio import semilla
from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, sha256_fichero

from . import examen_nuevo as ex

CUANTOS = 20000
AGOTADO = 400  # rechazos seguidos: aquí valen tres de cada cuatro


def sacar(tipo: str, niveles: list[int], etiqueta: str, cuantos: int, desde: int, vistos: frozenset, vigia=None) -> tuple[list[dict], int, dict]:
    """Los siguientes ejercicios de un tipo que se pueden practicar, por qué número va y por qué se rechazaron los demás."""
    from banco.construir import apartado, fabricar
    r, vistos, i, seguidos, fuera = [], set(vistos), desde, 0, Counter()
    while len(r) < cuantos and seguidos < AGOTADO:
        v = niveles[i % len(niveles)]
        e = fabricar(tipo, etiqueta, i, ex._frases(), v)
        i += 1
        m = "repetido" if e["enunciado"] in vistos else "apartado para examen" if apartado(e) else "se parece a una prueba pública" if vigia and vigia.choques(e["enunciado"], e["parametros"].get("respuesta")) else ""
        if m:
            fuera[m] += 1
            seguidos += 1
            continue
        seguidos = 0
        vistos.add(e["enunciado"])
        r.append({**e, "nivel": v})
    return r, i, dict(fuera)


_vigia = None


def _con_vigia(a):
    global _vigia
    if _vigia is None:
        from veredicto import contaminacion
        _vigia = contaminacion.Vigia(contaminacion.publicas())
    return sacar(*a, _vigia)


def bolsa(azar: bytes, tipos: dict, cuantos: int, procesos=1, vigilar=True) -> tuple[list[dict], dict]:
    etiqueta, hechos, van, vivos, fuera = "abierto/bolsa/" + azar.hex(), {t: [] for t in tipos}, dict.fromkeys(tipos, 0), set(tipos), Counter()
    hacer = _con_vigia if vigilar else lambda a: sacar(*a)
    while (falta := cuantos - sum(map(len, hechos.values()))) > 0 and vivos:
        tareas = [(t, tipos[t]["niveles"], etiqueta, n, van[t], frozenset(e["enunciado"] for e in hechos[t])) for t, n in ex.por_igual(sorted(vivos), falta).items() if n]
        if procesos > 1 and vigilar and len(tareas) > 4:
            with ProcessPoolExecutor(procesos) as grupo:
                salen = list(grupo.map(hacer, tareas, chunksize=2))
        else:
            salen = map(hacer, tareas)
        for (t, _, _, n, *_), (ejs, i, m) in zip(tareas, salen):
            hechos[t] += ejs
            van[t] = i
            fuera.update(m)
            if len(ejs) < n:
                vivos.discard(t)
    filas = sorted((e for x in hechos.values() for e in x), key=lambda e: semilla("abierto/bolsa/orden/1", azar, e["id"]))
    return filas, {**fuera, "tipos agotados": len(set(tipos) - vivos)}


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--ronda", type=int)
    ap.add_argument("--salida", type=Path)
    ap.add_argument("--tipos", type=Path, default=ex.TIPOS)
    ap.add_argument("--cuantos", type=int, default=CUANTOS)
    ap.add_argument("--procesos", type=int, default=4)
    ap.add_argument("--comprobar", type=Path)
    a = ap.parse_args(argv)
    meta = lambda f: f.with_name(f.name.split(".")[0] + ".meta.json")
    d = leer_json(a.tipos)
    from .calibrar import comprobar_banco
    if otros := comprobar_banco(d):
        raise SystemExit(f"el banco ha cambiado desde que se hizo la lista de tipos: {', '.join(otros[:5])}")
    if a.comprobar:
        m = leer_json(meta(a.comprobar))
        filas, _ = bolsa(azar_publico.comprobar(m["ronda"], bytes.fromhex(m["firma"])), d["practica"], m["cuantos"], a.procesos)
        igual = sha256_fichero(a.comprobar) == m["sha256"] and filas == leer_jsonl(a.comprobar)
        print("sale igual" if igual else "NO SALE IGUAL")
        return 0 if igual else 1
    if not (a.ronda and a.salida):
        ap.error("hacen falta --ronda y --salida")
    print(ex.cual_banco())
    azar, firma = azar_publico.pedir_ronda(a.ronda, esperar=True)
    filas, fuera = bolsa(azar, d["practica"], a.cuantos, a.procesos)
    guardar_jsonl(a.salida, filas)
    guardar_json(meta(a.salida), {"v": 1, "ronda": a.ronda, "firma": firma.hex(), "azar": azar.hex(), "cuantos": a.cuantos, "tipos_sha256": sha256_fichero(a.tipos), "codigo": ex.version_banco(),
                                  "sha256": sha256_fichero(a.salida), "ejercicios": len(filas), "rechazados": fuera, "tipos": dict(sorted(Counter(e["familia"] for e in filas).items()))})
    print(len(filas), "ejercicios de", len({e["familia"] for e in filas}), "tipos; rechazados", fuera, "| sha256", sha256_fichero(a.salida)[:16])
    return 0 if len(filas) >= a.cuantos else 1


if __name__ == "__main__":
    sys.exit(main())
