"""Cuentas nuevas que se dejan echar: cada una obliga a todas las mesas a dar otra vez la carrera entera.

    pruebas/ataques-31/correr.sh deshacer.py [grande]        medio minuto; con «grande», además, lo que tarda con un añadido del tamaño de verdad (19 millones de números, 2 GB de memoria)

Cuando un repaso echa a alguien, la mesa vuelve a dar todos los pasos desde el principio sin lo suyo (`_deshacer`). Lo hace aunque lo suyo no haya entrado nunca: lo de una cuenta nueva espera aparte
hasta que alguien lo repase. Se monta una carrera con tres honrados; después llegan cuentas nuevas, una detrás de otra, con números al azar. Se cuenta cuántas veces se rehace la carrera.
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
from enjambre import mesa as ms  # noqa: E402
from enjambre import paquetes as pq  # noqa: E402


def carrera():
    d, hechos = Path(tempfile.mkdtemp()), []
    suyo = ms.Mesa._deshacer

    def contar(self, quien, *z):
        antes = sum(f.split("-")[1] == quien for h in self.historia for f, *_ in h["aportes"])
        suyo(self, quien, *z)
        hechos.append((quien, len(self.historia), antes))
    ms.Mesa._deshacer = contar
    carpeta, puesto = rv.crear(d, segundos=0.5, minutos=30.0, repasar_cada=2)
    a = rv.Puesta(carpeta, puesto)
    b = rv.Puesta(d / "b", cu.Cuenta.nueva(), [a.url])
    es = [rv.Equipo([a.url, b.url], d / f"e{i}") for i in range(3)]
    for e in es:
        e.start()
    rv.hasta(lambda: a.mesa.paso >= 6 and len(a.mesa.cad.veteranas()) == 3, "que los tres tengan historia", 60)
    malos, t = [], time.monotonic()
    while time.monotonic() - t < 25 and len({q for q, *_ in hechos}) < 4:
        if len(malos) < 6 and (not malos or a.mesa.cad.fuera(malos[-1].cuenta.dir)):
            malos.append(rv.Equipo([a.url, b.url], d / f"m{len(malos)}", mentira=1.0))
            malos[-1].start()
        time.sleep(0.05)
    por = {}
    for q, pasos, suyos in hechos:
        por.setdefault(q, []).append((pasos, suyos))
    print(f"cuentas nuevas echadas: {len(por)}. Por cada una, veces que alguna de las dos mesas ha rehecho la carrera entera: {[len(x) for x in por.values()]}; "
          f"aportes suyos que habían llegado a contar: {[max(s for _, s in x) for x in por.values()]}", flush=True)
    return por


def grande():
    """Lo que cuesta un paso de la carrera grande al deshacer: leer cada aporte, sumarlo y dar el paso."""
    n, d = 19_186_926, Path(tempfile.mkdtemp())
    g = np.random.default_rng(0).normal(0, 1e-3, n).astype(np.float32)
    f = d / "aporte"
    f.write_bytes(pq.sobre({}, pq.empaquetar(g, 8)))
    opt, x = pq.Adam(n), np.zeros(n, np.float32)
    t = time.monotonic()
    for _ in range(3):
        suma = np.zeros(n, np.float32)
        for _ in range(6):
            suma += pq.desempaquetar(pq.abrir_sobre(f.read_bytes())[1], n, 8)
        x = opt.paso(x, suma, 1e-4)
    uno = (time.monotonic() - t) / 3
    print(f"con el añadido de verdad, un paso de seis aportes se deshace en {uno:.1f} s: una carrera de una semana, 670 pasos, {670 * uno / 60:.0f} minutos. Un paso dura 15", flush=True)
    return uno


if __name__ == "__main__":
    por = carrera()
    if "grande" in sys.argv[1:]:
        grande()
    mal = any(max(s for _, s in x) == 0 for x in por.values())
    if mal:
        print("CONSEGUIDO: una cuenta nueva que no ha aportado nada al modelo hace que todas las mesas rehagan la carrera entera al echarla", flush=True)
    os._exit(int(mal))
