#!/usr/bin/env python3
"""Intenta colar en las puertas aspirantes que no valen. Ninguna la tiene que guardar.

  python3 pruebas/malos/aspirante_falsa.py --red red.json --son-mias

Cada una es una de las que trae el programa con una sola cosa cambiada, y va bien firmada, con una cuenta nueva: si no se admite, es por lo que se le ha cambiado. Para estar seguros de eso, antes manda una sin
cambiar, y la puerta tiene que contestar que esa ya viaja con el programa. No pide tarjeta ni instalar nada. Sale con 1 si alguna puerta guarda una.
"""
import argparse
import json
import re
import sys
import time

from _comun import RAIZ, abrir, dice, json_de, opciones, pide, presentar

import aspirantes
from enjambre import cuentas as cu


def cambia(campo: str, de: str, a: str):
    def hazlo(x: dict) -> dict:
        assert len(re.findall(de, x[campo])) == 1, (campo, de)
        return x | {campo: re.sub(de, a, x[campo])}
    return hazlo


FALSAS = {
    "sin exigir parecido al repasar (coseno_min 0)": cambia("serie", r'"coseno_min":0\.7', '"coseno_min":0.0'),
    "sin repasar casi nada (repasar_cada 1000000)": cambia("serie", r'"repasar_cada":2,', '"repasar_cada":1000000,'),
    "con mil millones de ejercicios, que cada puesto tendría que fabricar": cambia("serie", r'"ejercicios":\d+', '"ejercicios":1000000000'),
    "practicando una tarea que solo se examina": lambda x: x | {"tareas": aspirantes.practica(json.loads(x["tareas"]) | {"dice": [1]})},
    "con una licencia que no es abierta": cambia("manifiesto", r'"licencia": "[^"]+"', '"licencia": "Solo uso no comercial"'),
    "con un modelo de una clase que nadie sabe enseñar": cambia("manifiesto", r'"origen": "[^"]+"', '"origen": "https://example.org/otro/modelo"'),
}


def main() -> int:
    red = abrir(a := opciones(argparse.ArgumentParser(description=__doc__.splitlines()[0])).parse_args())
    buena = (RAIZ / "mejora/datos/aspirantes/qwen3.5-4b.json").read_bytes()
    x, malas, coladas, calladas = json.loads(buena), {}, [], []
    for p in red["puertas"]:
        cod, t = presentar(red, p, buena, cu.Cuenta.nueva())
        if not cod:
            calladas.append(p)
            dice(f"{p} no contesta")
            continue
        if cod != 409:
            raise SystemExit(f"{p} no contesta lo que se esperaba a una sin cambiar ({cod}: {t}). Así no se sabe si rechaza las otras por lo que se les ha cambiado")
        for que, f in FALSAS.items():
            b = aspirantes.escribir(f(x | {"nombre": "Una que no vale"}))
            malas[aspirantes.nombre(b)] = que
            cod, t = presentar(red, p, b, cu.Cuenta.nueva())
            dice(f"{p}: {que} → {'LA ADMITE' if cod == 200 else 'no la admite'} ({cod}: {t})")
            if cod < 400 or cod >= 500:
                coladas.append((p, que))
    if len(calladas) == len(red["puertas"]):
        raise SystemExit("no contesta ninguna puerta: no se ha probado nada")
    time.sleep(3)  # la lista se guarda un segundo
    for p in red["puertas"]:
        l = {y.get("id") for y in json_de(p + "/v1/aspirantes").get("aspirantes") or ()}
        coladas += [(p, que + ", en su lista") for i, que in malas.items() if i in l or pide(f"{p}/v1/ficheros/{i}")[0] == 200]
    if coladas:
        print("\nMAL: han entrado", *(f"  {p}: {que}" for p, que in coladas), sep="\n")
        return 1
    print(f"\nBIEN: {len(FALSAS)} aspirantes que no valen, presentadas en {len(red['puertas']) - len(calladas)} puertas, y no la guarda ninguna.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
