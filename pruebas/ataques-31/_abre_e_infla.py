"""Quien abre la carrera infla lo de sus cuentas: ¿se lleva lo que ganan los que enseñan de verdad?

    ATAQUE_VOCABULARIO=tokenizer.json /root/herr/venv-grande/bin/python pruebas/ataques-31/_abre_e_infla.py        un minuto

Quien ataca abre la carrera y mete primero cuatro cuentas suyas, que dicen haber hecho muchísimo y se dan por bueno unas a otras lo que dicen. Después llega gente de verdad: tres personas, que repasan sin
mentir lo que les toca. Los sorteos son los de la cadena, con firmas de verdad: tiene más suerte quien más trabajo comprobado lleva, y para entonces son ellas. Se mira qué parte de las unidades de la semana es
de cada cual, y a quién le han tocado los repasos de lo inventado. El 31 de diciembre de 2026: el 86 % si la gente estaba desde el principio y el 92 % si llega en el paso 10, aunque echen a dos de cada tres de las
cuentas de quien ataca.

Por una aspirante ya no sirve: solo cobra quien había enseñado antes a la IA de la red, y como mucho por lo que le enseñó entonces (interno/libro, Respaldo). En la carrera de la IA de la red, que solo la abre
uno de los nueve puestos, sigue saliendo si ese puesto es quien ataca.
"""

import json
import random
import tempfile
import time
from pathlib import Path

from ultimo_paso_2 import RAIZ, VOC, Oficial, Pluma, ca, cu, ps  # noqa: E402


class Suya(Oficial):
    """La mesa de quien ataca. Sus cuentas dan por bueno lo que han inventado las otras suyas; los demás, no."""

    def __init__(self, conf, d, pluma, puesto, suyas, gente):
        super().__init__(conf, d, pluma, puesto, [*suyas, *gente])
        mesa, malas = self, {k.dir for k in suyas}
        self.repasa, self.miran = "", {True: 0, False: 0}  # quién hace el último repaso, y cuántos de lo inventado han hecho las suyas y los demás

        class Quienes(dict):
            def __getitem__(yo, q):
                mesa.repasa = q
                return dict.__getitem__(yo, q)

        class Inventados(set):
            def __contains__(yo, i):
                if hay := set.__contains__(yo, i):
                    mesa.miran[mesa.repasa in malas] += 1
                return hay and mesa.repasa not in malas
        self.por, self.inventados = Quienes(self.por), Inventados()


def una(semilla, serie, banco, man, llegan, pasos=40, dicen=120, hacen=24):
    azar, puesto, suyas, gente = random.Random(semilla), cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(4)], [cu.Cuenta.nueva() for _ in range(3)]
    s, d = 1000 * serie["segundos"], Path(tempfile.mkdtemp()) / "carrera"
    desde = int(time.time() * 1000) - (pasos + 4) * s
    conf = {"nombre": f"abre e infla {semilla}", "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"atraso": 3, "repasar": 0.1, "pasos_max": 0} | serie | {"minutos": 7 * 24 * 60.0},
            "relevo": ca.AJUSTES | {"azar": f"falso:{semilla}:3", "primera": puesto.dir, "desde": desde, "hasta": desde + pasos * s}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    m = Suya(conf, d, Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, VOC, 40), puesto, suyas, gente)
    for p in range(pasos):
        hay, trabajo = 0, []
        if p < pasos - conf["relevo"]["final"]:
            for k in [*suyas, *(gente if p >= llegan else ())]:
                n = azar.randint(dicen // 2, dicen) if k in suyas else azar.randint(hacen // 2, hacen)
                trabajo.append((k, p, list(range(hay, hay + n)), k in suyas))
                hay += n
        m.paso(desde + (p + 1) * s, hay, trabajo, fin=p == pasos - 1)
    (d / "mesa.json").write_text(cu.linea(conf))
    (d / "apuntes.jsonl").write_text("".join(cu.linea(e.s) + "\n" for e in m.cad.es))
    u = ps.ensenado(d, m.cad.ultimo, 0, 1 << 60)
    fuera = {c for e in m.cad.es for c in e.c["fuera"]}
    return sum(u.get(k.dir, 0) for k in suyas), sum(u.get(k.dir, 0) for k in gente), m.miran[True], m.miran[False], sum(k.dir in fuera for k in suyas)


def main():
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    for llegan in (0, 10):
        malas, buenas, ellas, otros, fuera = map(sum, zip(*(una(f"{llegan}-{i}", serie, banco, man, llegan) for i in range(3))))
        print(f"la gente llega en el paso {llegan}: a las cuentas de quien abre les salen el {100 * malas / max(1, malas + buenas):.0f} % de las unidades. De los repasos de lo inventado, {ellas} los hacen ellas y {otros} los demás; "
              f"echan a {fuera} de sus 12 cuentas", flush=True)


if __name__ == "__main__":
    main()
