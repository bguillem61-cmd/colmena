"""Hoja de créditos del banco, hecha a partir de fuentes.json. No fabrica ejercicios."""

from __future__ import annotations

from collections import Counter

from comun.ficheros import RAIZ, leer_json

FUENTES = leer_json(RAIZ / "banco" / "fuentes.json")


def creditos(ejercicios) -> str:
    usadas = Counter(f for e in ejercicios for f in {o["fuente"] for o in e["procedencia"]["origenes"]})
    usadas.update(m for e in ejercicios for m in {o["traduccion"]["modelo_sha256"] for o in e["procedencia"]["origenes"] if "traduccion" in o})
    ls = ["# Créditos del banco ES-1", "", "Fichero hecho por programa a partir de `banco/fuentes.json`.", "",
          "| Fuente | Autores | Licencia | Escrito | Ejercicios que la usan |", "|---|---|---|---|---|"]
    for k, n in sorted(usadas.items(), key=lambda x: (-x[1], x[0])):
        f = FUENTES[k] if k in FUENTES else {"escrito": FUENTES["modelo"]["escrito"], **FUENTES["modelo"]["modelos"][k]}
        ls.append(f"| {'[' + f['nombre'] + '](' + f['url'] + ')' if f['url'] else f['nombre']} | {f['autores']} | {f['licencia']} | {f['escrito']} | {n} |")
    if usadas["boe"]:
        ls += ["", "Boletín Oficial del Estado: los textos se citan con su identificador y proceden de la Agencia Estatal BOE "
               "(https://www.boe.es), que es quien publica la versión oficial. Cada ejercicio lleva el identificador de la norma; la lista se "
               "consultó el 29 de diciembre de 2026. Este banco no tiene carácter oficial."]
    ls += ["", "Las instrucciones en español que vienen de fuentes en inglés son traducciones hechas por el propio modelo abierto de la red. "
           "Todavía no las ha revisado una persona.", ""]
    return "\n".join(ls)
