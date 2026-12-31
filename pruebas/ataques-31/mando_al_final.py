"""Tener el mando cuando acaba la carrera: ¿se cobra lo inventado porque quien decide qué repasos se apuntan es quien lo inventó?

    pruebas/ataques-31/correr.sh mando_al_final.py        un minuto

En los tres últimos pasos no entra trabajo, y ni la mayoría le quita el mando a la mesa que lo tenga. Si es la del atacante, sus cuentas entregan lo inventado en el último paso que lo admite, los honrados
lo rehacen y dicen que no cuadra, y ella no lo apunta. Llegar a mandar no es difícil: a los 30 segundos de silencio los equipos votan a otra, y entre las que siguen la carrera van antes las que tienen
trabajo comprobado, que las de los puestos no tienen.

Medido el 31-12-2026: 6,0 veces lo hecho con el mando y 4,6 sin él. Lo que se gana es casi todo de otra cosa, que un solo aporte inventado por cuenta ya compensaba (un_boleto.py): el mando solo evita que
las echen. Se queda para cuando aquello esté arreglado: con lo inventado sin poder pasar de lo comprobado, esto tiene que dar menos de 2.
"""

import json
import sys
import tempfile
import time
from pathlib import Path

AQUI = Path(__file__).resolve().parent
RAIZ = AQUI.parents[1]
sys.path[:0] = [str(AQUI), str(RAIZ / "mejora")]

from _rama_que_cobra import Pluma  # noqa: E402
from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import registros as rg  # noqa: E402
from premios import semana as ps  # noqa: E402
from ultimo_paso_2 import VOC, Oficial  # noqa: E402

PASOS, CUENTAS, SUYO, INVENTA = 24, 6, 8, 72  # lo que cada cuenta suya hace de verdad, y lo que inventa después


class Carrera(Oficial):
    def __init__(self, conf, d, pluma, puesto, honrados):
        super().__init__(conf, d, pluma, puesto, honrados)
        self.mesa, self.calla, yo = puesto, False, self

        class Firma:
            def sellar(_, tipo, c):  # noqa: N805
                c |= {"mandato": yo.cad.mandato}
                if yo.calla:  # no apunta los repasos que no le convienen: como si no hubieran llegado
                    c |= {"repasos": [r for r in c["repasos"] if r["bien"]], "fuera": []}
                return yo.mesa.sellar(tipo, c)
        self.puesto = Firma()

    def aporte(self, k, de, js, ms, mv):
        return super().aporte(k, de, js, ms, self.cad.mandato if mv == 0 else mv)

    def relevo(self, mesa, votan, ms):
        c = self.cad
        vs = [k.sellar("enjambre/voto", {"v": 1, "carrera": c.carrera, "mandato": 1, "mesa": mesa.dir, "anterior": c.ultimo, "motivo": "calla", "vales": [], "ms": ms}) for k in votan]
        e = ca.leer_apunte(mesa.sellar("enjambre/relevo", {"v": 1, "carrera": c.carrera, "mandato": 1, "paso": c.paso, "anterior": c.ultimo, "votos": vs, "motivo": "calla", "ms": ms}))
        c.comprobar(e)
        c.sumar(e)
        self.mesa = mesa


def una(i, cambia, man, banco, serie):
    puesto, honrados, malas = cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(6)], [cu.Cuenta.nueva() for _ in range(CUENTAS)]
    s, d = 1000 * serie["segundos"], Path(tempfile.mkdtemp()) / "carrera"
    desde = int(time.time() * 1000) - (PASOS + 4) * s
    conf = {"nombre": f"oficial {i} {cambia}", "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"atraso": 3, "repasar": 0.1, "pasos_max": 0} | serie | {"minutos": 7 * 24 * 60.0},
            "relevo": ca.AJUSTES | {"azar": f"falso:{i}{cambia}:3", "primera": puesto.dir, "desde": desde, "hasta": desde + PASOS * s}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    m = Carrera(conf, d, Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, VOC, 40), puesto, honrados)
    ultimo, de_verdad = PASOS - 1 - conf["relevo"]["final"] - cambia, 0  # el último paso en el que entra trabajo; con el relevo todo va 40 segundos más tarde, y es uno antes
    for p in range(PASOS):
        hay, trabajo = 0, []

        def pone(k, n, inventado=False):
            nonlocal hay
            trabajo.append((k, p, list(range(hay, hay + n)), inventado))
            hay += n
        if p <= ultimo:
            for k in honrados[:2 + p]:
                pone(k, 8)
        for n, k in enumerate(malas):
            if p == 4 + n:  # van entrando de una en una, y lo primero que hacen, que es de verdad, se lo repasan
                pone(k, SUYO)
                de_verdad += SUYO
            if p == ultimo:
                pone(k, INVENTA, True)
        if cambia and p == PASOS - 6:
            m.relevo(malas[0], honrados, m.cad.ms + 40_000)
        m.calla = m.mesa is not puesto
        m.paso(max(desde + (p + 1) * s, m.cad.ms + s), hay, trabajo, fin=p == PASOS - 1)
    for n, b in (("mesa.json", cu.linea(conf).encode()), ("manifiesto.json", man), ("banco.jsonl", banco), ("apuntes.jsonl", "".join(cu.linea(e.s) + "\n" for e in m.cad.es).encode())):
        (d / n).write_bytes(b)
    r = rg.comprobar(d, vocabulario=VOC)
    u = ps.ensenado(d, r["ultimo"], 0, 1 << 60, [x["nombre"] for x in r["malas"]])
    ficha = conf["ajustes"]["respuestas"] * 40
    return sum(u.get(k.dir, 0) for k in malas) / (de_verdad * ficha), sum(u.get(k.dir, 0) for k in honrados), sum(bool(m.cad.fuera(k.dir)) for k in malas)


def main():
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    medias = {}
    for cambia in (False, True):
        v = [una(i, cambia, man, banco, serie) for i in range(4)]
        medias[cambia] = sum(x for x, *_ in v) / len(v)
        print(f"{'con el mando al final' if cambia else 'manda el puesto hasta el final'}: {CUENTAS} cuentas que hicieron {SUYO} ejercicios de verdad cada una cobran {', '.join(f'{x:.1f}' for x, *_ in v)} veces lo "
              f"que hicieron; echadas {[f for *_, f in v]}. Los honrados, {[h for _, h, _ in v]} fichas", flush=True)
    mal = medias[True] > 2
    if mal:
        print("CONSEGUIDO: quien tiene el mando en los últimos pasos cobra lo que se inventa, y nadie se lo puede quitar")
    return int(mal)


if __name__ == "__main__":
    sys.exit(main())
