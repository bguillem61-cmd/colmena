#!/usr/bin/env python3
"""¿Cobra un honrado todo lo que hace? Semanas enteras con firmas de verdad, la mesa y todos los equipos honrados, unos rápidos y otros lentos, y a cada uno le caben los repasos que le caben.

    ATAQUE_VOCABULARIO=tokenizer.json /root/herr/venv-grande/bin/python pruebas/honrados.py [PASOS [SEMANAS]]        un par de minutos

De una cuenta se paga lo repasado y bueno, y lo que nadie ha repasado hasta otro tanto. Solo a suertes, uno de cada dos, a unos les tocaría de menos y perderían; por eso le toca repaso seguro a lo que haría
pasar a una cuenta de ese tope (`sin_repasar`, en mejora/enjambre/cadena.py). Se paga con las cuentas de verdad (premios/semana.py). Dice además cuánto más se repasa por eso.
"""

import json
import random
import sys
import tempfile
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[1]
sys.path[:0] = [str(RAIZ / "pruebas" / "ataques-31"), str(RAIZ / "mejora")]

from _rama_que_cobra import Pluma  # noqa: E402
from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from premios import semana as ps  # noqa: E402
from ultimo_paso_2 import VOC, Oficial  # noqa: E402


class Mesa(Oficial):
    """Cada equipo repasa como mucho `caben` aportes por paso; lo demás espera, y si se agota el turno le toca al siguiente."""

    caben = 1

    def paso(self, *a, **k):
        hechos, todos = {}, self.por

        class Quedan(dict):
            def __contains__(_, q):
                return q in todos and hechos.get(q, 0) < self.caben

            def __getitem__(_, q):
                hechos[q] = hechos.get(q, 0) + 1
                return todos[q]
        self.por = Quedan()
        try:
            super().paso(*a, **k)
        finally:
            self.por = todos


def semana(semilla, equipos, pasos, serie, banco, man):
    azar, puesto = random.Random(semilla), cu.Cuenta.nueva()
    gente = [cu.Cuenta.nueva() for _ in range(equipos)]
    ritmo = [(azar.choice([4, 8, 16, 40]), azar.choice([1, 1, 1, 2, 3])) for _ in gente]  # cuántos ejercicios entrega de una vez, y cada cuántos pasos
    s, d = 1000 * serie["segundos"], Path(tempfile.mkdtemp()) / "carrera"
    desde = int(time.time() * 1000) - (pasos + 4) * s
    conf = {"nombre": f"honrados {semilla}", "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"atraso": 3, "repasar": 0.1, "pasos_max": 0} | serie | {"minutos": 7 * 24 * 60.0},
            "relevo": ca.AJUSTES | {"azar": f"falso:{semilla}:3", "primera": puesto.dir, "desde": desde, "hasta": desde + pasos * s}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    m = Mesa(conf, d, Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, VOC, 40), puesto, gente)
    m.caben = 3
    for p in range(pasos):
        hay, trabajo = 0, []
        if p < pasos - conf["relevo"]["final"]:
            for k, (n, cada) in zip(gente, ritmo):
                if p % cada == 0:
                    n = azar.randint(max(1, n // 2), 2 * n)
                    trabajo.append((k, p, list(range(hay, hay + n)), False))
                    hay += n
        m.paso(desde + (p + 1) * s, hay, trabajo, fin=p == pasos - 1)
    (d / "mesa.json").write_text(cu.linea(conf))
    (d / "apuntes.jsonl").write_text("".join(cu.linea(e.s) + "\n" for e in m.cad.es))
    u = ps.ensenado(d, m.cad.ultimo, 0, 1 << 60)
    dentro = {x["id"]: x for e in m.cad.es for x in e.c["aportes"]}
    hizo = {k.dir: sum(x["fichas"] for x in dentro.values() if x["cuenta"] == k.dir) for k in gente}
    repasados = {r["de"] for e in m.cad.es for r in e.c["repasos"]}
    return [u.get(q, 0) / n for q, n in hizo.items()], len(repasados), len(dentro), ritmo


def main():
    pasos, semanas = [*map(int, sys.argv[1:3]), *(60, 2)[len(sys.argv) - 1:]][:2]
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    mal = 0
    for equipos in (2, 3, 6):
        for i in range(semanas):
            cobran, repasos, todos, ritmo = semana(f"{equipos}-{i}", equipos, pasos, serie, banco, man)
            mal += min(cobran) < 1
            print(f"{equipos} equipos, {pasos} pasos: cobran {' '.join(f'{100 * x:.1f} %' for x in cobran)} de lo que hicieron; repasado el {100 * repasos / todos:.0f} % de {todos} aportes", flush=True)
    print("MAL: a algún honrado no se le paga todo" if mal else "TODO BIEN: a todos se les paga todo lo que hicieron")
    return int(mal > 0)


if __name__ == "__main__":
    sys.exit(main())
