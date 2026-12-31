"""Cobrar diez veces lo trabajado, sin riesgo: lo inventado se entrega en los dos últimos pasos, que ya no los repasa nadie.

    pruebas/ataques-31/correr.sh ultimo_paso.py

El sorteo de los repasos de un paso sale después de cerrarlo, y el repaso va en un paso posterior. Lo que entra en el último paso no se sortea nunca, y lo del penúltimo se sortea cuando ya no queda
paso donde apuntar el repaso. La carrera acaba a una hora que se sabe (`relevo.hasta`, `ajustes.minutos`). Pero en las cuentas eso cuenta como «sin repasar», y se paga hasta nueve veces lo repasado.
Se hace una carrera con firmas de verdad: tres honrados trabajan en todos los pasos; otro trabaja igual en uno solo, se lo repasan y sale bien, y al final entrega nueve veces más, escrito por un programa.
Lo comprueban `enjambre.cadena comprobar` y el corrector de verdad, y las unidades las saca el calculador de la red (premios/semana.py; el de Go da lo mismo).
"""

import json
import os
import sys
import tempfile
import time
from pathlib import Path

AQUI = Path(__file__).resolve().parent
RAIZ = AQUI.parents[1]
sys.path[:0] = [str(AQUI), str(RAIZ / "mejora")]

from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import registros as rg  # noqa: E402
from premios import semana as ps  # noqa: E402
from _rama_que_cobra import Pluma, Rama  # noqa: E402

VOC = Path(os.environ["ATAQUE_VOCABULARIO"])  # lo pone correr.sh


def main():
    d = Path(tempfile.mkdtemp()) / "carrera"
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    puesto, malo, honrados = cu.Cuenta.nueva(), cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(3)]
    n, s = 12, 1000 * serie["ajustes"]["segundos"]
    desde = int(time.time() * 1000) - (n + 4) * s
    conf = {"nombre": "oficial", "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"atraso": 3, "repasar": 0.1, "pasos_max": 0} | serie["ajustes"] | {"minutos": n * s / 60000}, "relevo": ca.AJUSTES | {"azar": "falso:oficial:3", "primera": puesto.dir, "desde": desde}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    pluma = Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, VOC, 100)
    r = Rama(conf, d, pluma)
    r.inventan = {malo.dir}  # si algo suyo llegara a repasarse, no saldría. Lo de su primer paso, sí: ese lo ha hecho
    r.buenos_de = {malo.dir: 1}
    for i in range(n):
        ms = desde + (i + 1) * s
        extra = {1: 8, n - 1: 72}.get(i, 0)
        r.paso(puesto, honrados, ms, 8, fin=i == n - 1, ademas=[(malo, extra)] if extra else [])
    r.guardar(man, banco)
    dice = rg.comprobar(d, vocabulario=VOC)
    u = ps.ensenado(d, dice["ultimo"], 0, 1 << 60, [x["nombre"] for x in dice["malas"]])
    h = max(u.get(k.dir, 0) for k in honrados)
    m, uno = u.get(malo.dir, 0), h // n
    print(f"cadena comprobada: {dice['pasos']} pasos, acaba={dice['fin']}, {dice['notas']} notas puestas otra vez, {len(dice['malas'])} malas")
    print(f"cada honrado, {n} pasos trabajados: {h} fichas. El otro, UN paso trabajado: {m} fichas, {m / max(1, uno):.1f} veces lo que hizo. Está {'fuera' if r.cad.fuera(malo.dir) else 'dentro'}, y no le ha repasado lo inventado nadie")
    if m > 2 * uno:
        print("CONSEGUIDO: lo inventado al final se paga")
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
