"""Un aporte mal escrito, de una cuenta nueva, deja sin cobrar a todos los que enseñaron esa semana.

    pruebas/ataques-31/correr.sh anula_la_semana.py

Las mesas admiten un aporte después de mirar unas cosas (`relevo.abrir_aporte`, `recontar`), y los puestos, al pagar, miran otras (`registros._suyas`). Si al puesto le falta algo, no aparta ese
aporte: dice que la carrera entera NO CUADRA, y una carrera que no cuadra no se paga. Se monta una carrera con mesas y equipos de verdad, alguien sin historia entrega un ejercicio al que le falta
un campo, y se comprueban los registros como los comprueba un puesto.
"""

import os
import sys
import tempfile
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "mejora"), str(RAIZ / "mejora" / "enjambre" / "pruebas")]

import relevistas as rv  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import registros as rg  # noqa: E402

FORMAS = {
    "sin «e», el identificador del ejercicio": lambda g: g.pop("e"),
    "una respuesta sin «x», cómo acabó": lambda g: g["r"][0].pop("x"),
    "una lista donde va una ficha": lambda g: g["r"][0].update({"f": [[1], 2, 3, 4]}),
}


def prueba(que, estropea):
    d = Path(tempfile.mkdtemp())
    rv.vocabulario(d / "vocabulario.json")
    carpeta, puesto = rv.crear(d, segundos=0.5, minutos=30.0)
    a = rv.Puesta(carpeta, puesto)
    b = rv.Puesta(d / "b", cu.Cuenta.nueva(), [a.url])
    es = [rv.Equipo([a.url, b.url], d / f"e{i}") for i in range(3)]
    for e in es:
        e.start()
    rv.hasta(lambda: a.mesa.paso >= 4 and len(a.mesa.cad.pesos()) == 3, "que la carrera vaya sola", 60)
    malo = rv.Equipo([a.url, b.url], d / "malo")
    taller = malo.e.taller
    bien = taller.resolver

    def mal(paso, huecos):
        cab, g = bien(paso, huecos)
        estropea(cab["respuestas"][0])
        return cab, g
    taller.resolver = mal
    malo.start()
    esta = lambda m: any(x["cuenta"] == malo.cuenta.dir for e in m.mesa.cad.es if e.tipo == "paso" for x in e.c["aportes"] + e.c["espera"])
    t = time.monotonic()
    while time.monotonic() - t < 25 and not (esta(a) and esta(b)):
        time.sleep(0.1)
    dentro = esta(a), esta(b)
    malo.matar()
    for e in es:
        e.matar()
    time.sleep(1)
    n = len(a.mesa.cad.es)
    for m in (a, b):
        m.apagar()
    try:
        r = rg.comprobar(carpeta, vocabulario=d / "vocabulario.json", corrector="relevistas:corregir")
        dice, mata = f"cuadra, {len(r['malas'])} aportes malos", False
    except rg.Falsa as e:
        dice, mata = f"NO CUADRA: {e}", True
    print(f"{que}: lo admiten la que manda ({'sí' if dentro[0] else 'no'}) y la que sigue ({'sí' if dentro[1] else 'no'}). Los puestos, de {n} apuntes con tres honrados: {dice}", flush=True)
    return mata and all(dentro)


def main():
    mal = [q for q, f in FORMAS.items() if prueba(q, f)]
    if mal:
        print(f"CONSEGUIDO: con un solo aporte de una cuenta nueva la carrera entera no cuadra y no cobra nadie ({len(mal)} formas de hacerlo)", flush=True)
    os._exit(int(bool(mal)))


if __name__ == "__main__":
    main()
