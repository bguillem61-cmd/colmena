"""Sorteo público: qué familias se pueden entrenar y cuáles quedan reservadas para el examen.

Regla v1:
  1. Se publica la lista de familias, con su categoría y su grupo, y una ronda futura de drand.
  2. En cada categoría, los grupos se ordenan por sha256("colmena/loteria/v1", azar, categoría, grupo).
  3. Por ese orden, los grupos enteros van a entrenar hasta sumar un tercio de las familias de la categoría
     (redondeado hacia arriba). Todos los demás quedan solo para examen.
Nadie elige: ni la empresa, ni el programa, ni quien entrena.

  python -m banco.loteria anunciar --dentro-de 600
  python -m banco.loteria sortear
  python -m banco.loteria comprobar
"""

from __future__ import annotations

import argparse
import sys
import time

from comun import azar_publico as ap
from comun.aleatorio import semilla
from comun.ficheros import RAIZ, guardar_json, leer_json, linea_json, sha256_texto

RUTA = RAIZ / "banco" / "loteria.json"
REGLA = "colmena/loteria/v1"


def lista() -> list[list[str]]:
    from .familias import FAMILIAS
    return sorted([f.nombre, f.categoria, f.grupo] for f in FAMILIAS.values())


def repartir(familias, azar: bytes) -> dict[str, str]:
    r: dict[str, str] = {}
    for c in sorted({x[1] for x in familias}):
        de = [x for x in familias if x[1] == c]
        grupos = sorted({x[2] for x in de}, key=lambda g: semilla(REGLA, azar, c, g))
        cupo, van = -(-len(de) // 3), 0
        for g in grupos:
            suyas = [x[0] for x in de if x[2] == g]
            destino = "entrenar" if van < cupo else "examen"
            van += len(suyas) if destino == "entrenar" else 0
            r |= {n: destino for n in suyas}
    return dict(sorted(r.items()))


def resultado() -> dict[str, str]:
    """Reparto vigente. Falla si no hay sorteo hecho."""
    if not RUTA.exists() or "resultado" not in (d := leer_json(RUTA)):
        raise RuntimeError("todavía no hay sorteo: usa «anunciar» y «sortear»")
    return d["resultado"]


def main(args=None) -> int:
    p = argparse.ArgumentParser(prog="python -m banco.loteria")
    p.add_argument("orden", choices=["anunciar", "sortear", "comprobar"])
    p.add_argument("--dentro-de", type=int, default=600, help="segundos hasta la ronda del sorteo")
    a = p.parse_args(args)
    if a.orden == "anunciar":
        if RUTA.exists():
            print("ya hay un sorteo anunciado: repetirlo sería elegir. Un ciclo nuevo usa otro fichero.")
            return 1
        ahora = int(time.time())
        fs = lista()
        guardar_json(RUTA, {"regla": REGLA, "familias": fs, "familias_sha256": sha256_texto(linea_json(fs)), "anunciado_unix": ahora,
                            "ronda": ap.ronda_en(ahora + a.dentro_de)})
        print(f"{len(fs)} familias; ronda {leer_json(RUTA)['ronda']}")
        return 0
    d = leer_json(RUTA)
    if sha256_texto(linea_json(d["familias"])) != d["familias_sha256"]:
        print("la lista de familias ha cambiado después del anuncio")
        return 1
    azar, firma = ap.pedir_ronda(d["ronda"], esperar=True)
    r = repartir(d["familias"], azar)
    if a.orden == "sortear" and "resultado" not in d:
        d |= {"azar": azar.hex(), "firma": firma.hex(), "resultado": r}
        guardar_json(RUTA, d)
    if d.get("resultado") != r or d.get("azar") != azar.hex():
        print("el reparto guardado NO coincide con el que sale del azar público")
        return 1
    n = sum(x == "entrenar" for x in r.values())
    print(f"correcto: {n} familias para entrenar y {len(r) - n} solo para examen (ronda {d['ronda']})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
