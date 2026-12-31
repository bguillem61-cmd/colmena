"""Un repaso con números minúsculos no deja cerrar el paso: la mesa tira el trabajo de todos, pierde el mando y parece una tramposa.

    pruebas/ataques-31/correr.sh repaso_veneno.py

De un repaso se apunta la razón entre las dos normas. Si quien repasa manda un gradiente de 1e-36, la razón es 1e36: la mesa la admite (`_juzgar`), pero al cerrar no cabe en un apunte (`leer_apunte`
pide menos de 1e18) y el paso no se cierra. Para salir del atasco (`_apartar`) quita los aportes de uno en uno, y ya había dado recibo de todos: con uno basta para probar que «esconde» y votar a otra.
"""

import os
import sys
import tempfile
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "mejora"), str(RAIZ / "mejora" / "enjambre" / "pruebas")]

import numpy as np  # noqa: E402
import relevistas as rv  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import relevo as rl  # noqa: E402


def main():
    d = Path(tempfile.mkdtemp())
    carpeta, puesto = rv.crear(d, segundos=1.0, minutos=30.0, repasar=1.0, relevo={"calla": 3.0})
    a = rv.Puesta(carpeta, puesto)
    b = rv.Puesta(d / "b", cu.Cuenta.nueva(), [a.url])
    es = [rv.Equipo([a.url, b.url], d / f"e{i}") for i in range(4)]
    malo, mandados = es[3], []
    suyo = malo.e.taller.repasar

    def veneno(cab):
        dice, g = suyo(cab)
        if not armado:
            return dice, g
        mandados.append(time.monotonic())
        return dice, (g / np.abs(g).max() * 1e-36).astype(np.float32)
    armado, atascos, aparta = [], [], rl.MesaRelevo._apartar
    rl.MesaRelevo._apartar = lambda self: (atascos.append(self.paso), aparta(self))
    malo.e.taller.repasar = veneno
    for e in es:
        e.start()
    rv.hasta(lambda: a.mesa.paso >= 6 and len(a.mesa.cad.pesos()) == 4, "que la carrera vaya sola", 60)
    armado.append(1)
    rv.hasta(lambda: mandados, "que le toque un repaso", 40)
    paso, t = a.mesa.paso, time.monotonic()
    while time.monotonic() - t < 25 and not b.mesa.cad.mandato:
        time.sleep(0.1)
    cad = b.mesa.cad
    vacios = [e.c["paso"] for e in cad.es if e.tipo == "paso" and e.c["paso"] >= paso - 1 and not e.c["aportes"]]
    r = next((e for e in cad.es if e.tipo == "relevo"), None)
    print(f"en el paso {paso} entra un repaso de 1e-36. Después: veces que no se pudo cerrar un paso, {len(atascos)}; pasos sin ningún aporte {vacios}; relevo: {'sí, por «' + str(r.c['motivo']) + '»' if r else 'no'}", flush=True)
    mal = bool(r or atascos)  # un paso con solo repasos puede salir sin nada malo: también se cierra
    if mal:
        print("CONSEGUIDO: quien sale una vez en el sorteo de los repasos tira el paso de todos" + (" y le quita el mando a la mesa del puesto, con «prueba» de que hace trampas" if r else ""), flush=True)
    os._exit(int(mal))


if __name__ == "__main__":
    main()
