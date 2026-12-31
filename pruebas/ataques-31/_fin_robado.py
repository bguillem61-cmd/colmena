"""Una carrera oficial que acaba bien, y otros finales que le pone después una cuenta que trabajó un poco. Lo lanza go/final.go.txt.

La oficial la lleva el puesto de principio a fin, con tres honrados y una cuenta del atacante, que también trabaja de verdad: hace una parte pequeña. Los tres últimos pasos son solo de repasos, como
manda la regla, y el último dice que se ha acabado. Después, el atacante se separa unos pasos antes del final y firma un solo voto y, con él, los relevos que quiera, que solo se diferencian en una milésima. Ni
trabajo nuevo, ni nada que comprobar: cada rama es la oficial sin sus últimos pasos, con su firma detrás.
"""

import argparse
import json
import sys
from pathlib import Path

AQUI = Path(__file__).resolve().parent
RAIZ = AQUI.parents[1]
sys.path[:0] = [str(AQUI), str(RAIZ / "mejora")]

from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from _rama_que_cobra import Pluma, Rama  # noqa: E402


class Fiel(Rama):
    """Como Rama, y en un paso sin aportes, que son los del final, lo aprendido se queda como estaba: misma huella."""

    def paso(self, manda, *a, **k):
        class Manda:
            dir = manda.dir

            def sellar(_, tipo, c):  # noqa: N805
                return manda.sellar(tipo, c if c["aportes"] or not self.cad.es else c | {"huella": self.cad.es[-1].c["huella"]})

        super().paso(Manda(), *a, **k)


def oficial(nombre, d, puesto, desde, s, ritmo, serie, banco, man, voc, honrados, malo, pasos, mas=()):
    conf = {"nombre": nombre, "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"atraso": 3, "repasar": 0.1, "pasos_max": 0, "minutos": 7 * 24 * 60.0} | serie["ajustes"] | {"segundos": s / 1000},
            "relevo": ca.AJUSTES | ritmo | {"azar": f"falso:{nombre}:3", "primera": puesto.dir, "desde": desde, "hasta": desde + pasos * s}} | dict(mas)  # con hora de acabar, como las que abren solos los puestos
    conf["id"] = cu.sha(cu.linea(conf).encode())
    r = Fiel(conf, d / nombre, Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, voc, 60))
    for n in range(pasos):
        acaba = n >= pasos - conf["relevo"]["final"]
        r.paso(puesto, honrados + [malo] * bool(acaba and malo), (r.cad.ms if n else desde) + s, 0 if acaba else 8, fin=n == pasos - 1, ademas=[(malo, 2)] if malo and not acaba else ())
    r.guardar(man, banco)
    return conf, r


def robar(conf, de, d, malo, atras, tras, cuantas):
    """La cadena de la oficial sin sus últimos pasos, y un relevo con el voto del atacante, firmado un rato después de que acabara."""
    fin, k = de.cad.ms, len(de.cad.es) - atras
    c = de.cad.hasta(k)
    dice = ""
    voto = malo.sellar("enjambre/voto", {"v": 1, "carrera": conf["id"], "mandato": 1, "mesa": malo.dir, "anterior": c.ultimo, "motivo": "calla", "callada": 1.0, "vales": [], "ms": fin + tras})
    for i in range(cuantas):
        r = Rama(conf, d / f"robada{i + 1}", de.pluma, de.cad.hasta(k))
        for f in (de.d / "respuestas").iterdir():
            (r.d / "respuestas" / f.name).write_bytes(f.read_bytes())
        e = ca.leer_apunte(malo.sellar("enjambre/relevo", {"v": 1, "carrera": conf["id"], "mandato": 1, "paso": c.paso, "anterior": c.ultimo, "votos": [voto], "motivo": "calla", "ms": fin + tras + i}))
        try:
            r.cad.comprobar(e)
        except cu.Falsa as x:  # las reglas no lo admiten. Él lo publica igual: quien tiene que decir que no son los puestos
            dice = f"las reglas no admiten su relevo: {x}"
        r.cad.sumar(e)
        r.guardar((de.d / "manifiesto.json").read_bytes(), (de.d / "banco.jsonl").read_bytes())
    p = c.comprobados()
    return p.get(malo.dir, 0) / sum(p.values()), dice


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--puesto", required=True)
    p.add_argument("--desde", type=int, required=True)
    p.add_argument("--vocabulario", required=True)
    p.add_argument("--salida", type=Path, required=True)
    p.add_argument("--escala", type=float, default=0.002)
    p.add_argument("--pasos", type=int, default=16, help="con menos de 15 la regla del final no se aplica")
    p.add_argument("--atras", type=int, default=3, help="cuántos pasos del final se tiran")
    p.add_argument("--tras", type=float, default=8, help="segundos entre el final y el voto; negativo, antes del final")
    p.add_argument("--finales", type=int, default=9, help="cuántos finales distintos, con el mismo voto")
    p.add_argument("--siguiente", type=int, default=0, help="cuándo empieza otra carrera que sigue a esta desde donde acabó, en milésimas; la abre el mismo puesto")
    a = p.parse_args()
    puesto, malo, honrados = cu.Cuenta(int(a.puesto, 16)), cu.Cuenta(int(cu.sha(b"malo"), 16)), [cu.Cuenta(int(cu.sha(f"honrado {i}".encode()), 16)) for i in range(3)]
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    s, ritmo = int(1000 * a.escala * serie["ajustes"]["segundos"]), {k: a.escala * ca.AJUSTES[k] for k in ("calla", "turno", "espera_larga", "copia", "margen")}
    igual = (s, ritmo, serie, banco, man, a.vocabulario, honrados)
    conf, buena = oficial("oficial", a.salida, puesto, a.desde + s // 4, *igual, malo, a.pasos)
    parte, no_puede = robar(conf, buena, a.salida, malo, a.atras, int(1000 * a.tras), a.finales)
    dice = {"carrera": conf["id"], "honrados": [k.dir for k in honrados], "malas": [malo.dir], "oficial": len(buena.cad.es), "parte": round(100 * parte, 1), "huella": buena.cad.es[-1].c["huella"], "no_puede": no_puede, "ultimo": buena.cad.ultimo}
    if a.siguiente:
        otra, r = oficial("siguiente", a.salida, puesto, a.siguiente + s // 4, *igual, None, a.pasos, {"sigue_a": conf["id"], "huella": buena.cad.es[-1].c["huella"], "parte_de": "e" * 64}.items())
        dice |= {"siguiente": otra["id"]}
    print(json.dumps(dice))


if __name__ == "__main__":
    main()
