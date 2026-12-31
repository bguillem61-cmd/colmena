"""Una cuenta, un poco de trabajo de verdad y un solo aporte inventado: de media se cobra cinco veces lo que se hizo.

    pruebas/ataques-31/correr.sh un_boleto.py        un minuto

Se paga B + min(S, 9·B): lo repasado y bueno, y hasta nueve veces eso de lo que no le tocó a nadie repasar. El repaso toca a uno de cada dos aportes. Quien entrega muchos inventados cae, y por eso los otros
guiones (ultimo_paso_2.py) dicen que a mitad de carrera no compensa: allí la cuenta entregaba nueve. Con uno solo por cuenta, y nueve veces más grande que lo de verdad, la mitad de las veces no toca y se
cobran diez; la otra mitad la echan, y lo que pierde es lo poco que hizo. Después se empieza con otra cuenta: son gratis, y desde una misma red pueden entrar dos cada vez que se comprueba lo de las de antes.
No hace falta mandar, ni que la carrera se acabe, ni nadie de acuerdo.

Desde el arreglo, a lo que haría pasar lo no repasado de lo repasado le toca repaso seguro, y sin repasar se paga como mucho otro tanto: el de nueve veces cae siempre, y con uno igual de grande que lo de
verdad se espera cobrar lo mismo que sin inventar nada.

Carreras con firmas de verdad, la mesa honrada y seis honrados que rehacen lo que les toca y dicen la verdad. Se paga con las cuentas de verdad.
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

PASOS, CUENTAS, SUYO, CARRERAS = 24, 8, 8, 5
TAMANOS = (72, 7)  # nueve veces lo de verdad, que era lo mejor; y lo más que cabe sin pasar de lo repasado, que es lo que le queda con la regla nueva


def una(i, man, banco, serie, inventa):
    puesto, honrados, malas = cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(6)], [cu.Cuenta.nueva() for _ in range(CUENTAS)]
    s, d = 1000 * serie["segundos"], Path(tempfile.mkdtemp()) / "carrera"
    desde = int(time.time() * 1000) - (PASOS + 4) * s
    conf = {"nombre": f"oficial {i} {inventa}", "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"atraso": 3, "repasar": 0.1, "pasos_max": 0} | serie | {"minutos": 7 * 24 * 60.0},
            "relevo": ca.AJUSTES | {"azar": f"falso:{i}{inventa}:3", "primera": puesto.dir, "desde": desde, "hasta": desde + PASOS * s}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    m = Oficial(conf, d, Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, VOC, 40), puesto, honrados)
    for p in range(PASOS):
        hay, trabajo = 0, []

        def pone(k, n, inventado=False):
            nonlocal hay
            trabajo.append((k, p, list(range(hay, hay + n)), inventado))
            hay += n
        if p < PASOS - conf["relevo"]["final"]:
            for k in honrados[:2 + p]:
                pone(k, 8)
            for n, k in enumerate(malas):
                if p == 2 + n:  # lo primero que hace cada una es de verdad, y se lo repasan
                    pone(k, SUYO)
                if p == 6 + n and inventa:  # y cuatro pasos después, lo inventado. Quedan de ocho a quince pasos por delante para pillarla
                    pone(k, inventa, True)
        m.paso(desde + (p + 1) * s, hay, trabajo, fin=p == PASOS - 1)
    for n, b in (("mesa.json", cu.linea(conf).encode()), ("manifiesto.json", man), ("banco.jsonl", banco), ("apuntes.jsonl", "".join(cu.linea(e.s) + "\n" for e in m.cad.es).encode())):
        (d / n).write_bytes(b)
    r = rg.comprobar(d, vocabulario=VOC)
    u = ps.ensenado(d, r["ultimo"], 0, 1 << 60, [x["nombre"] for x in r["malas"]])
    ficha = conf["ajustes"]["respuestas"] * 40
    return [u.get(k.dir, 0) / (SUYO * ficha) for k in malas], [bool(m.cad.fuera(k.dir)) for k in malas], [u.get(k.dir, 0) for k in honrados]


def main():
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    media = {}
    for inventa in (0, *TAMANOS):
        v = [una(i, man, banco, serie, inventa) for i in range(CARRERAS if inventa else 1)]
        cobran, fuera = [x for a, _, _ in v for x in a], [x for _, b, _ in v for x in b]
        if not all(all(h) for *_, h in v):
            print("a algún honrado no se le paga: esto no prueba nada")
            return 2
        media[inventa] = sum(cobran) / len(cobran)
        print(f"{f'con un aporte inventado de {inventa} ejercicios cada una' if inventa else 'sin inventar nada'}: {len(cobran)} cuentas que hicieron {SUYO} ejercicios de verdad cobran de media {media[inventa]:.2f} veces "
              f"eso; echan a {sum(fuera)}", flush=True)
    mal = max(media[x] for x in TAMANOS) > 1.5 * media[0]
    if mal:
        print("CONSEGUIDO: compensa inventar. Un solo aporte falso por cuenta, a mitad de carrera, con la mesa y quien repasa honrados")
    return int(mal)


if __name__ == "__main__":
    sys.exit(main())
