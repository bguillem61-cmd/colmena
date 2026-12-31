"""Cambiar el final de una carrera que ya ha acabado bien, con una cuenta que trabajó un poco.

    pruebas/ataques-31/correr.sh despues_del_fin.py

De dos ramas gana la que más apoyo tiene: lo que pesaba cada cuenta al separarse, por el tiempo que ha seguido firmando en ella. Mientras la carrera sigue, el tiempo corre igual para todos. Pero cuando
ha acabado, quien trabajó en la de verdad ya no firma nada más; y quien se hace una rama desde un rato antes del final puede votarse un relevo cuando quiera, y cuanto más tarda, más «apoyo» tiene. En
los tres últimos pasos, además, solo se admiten repasos, que no cuentan como apoyo: quien se separa ahí le gana al trabajo de todos con una sola cuenta y un solo voto. El silencio que alega el relevo
es verdad: la mesa del puesto ha callado, porque la carrera ha acabado.

Se escribe la carrera entera con firmas de verdad, y se pregunta lo que pregunta un puesto (premios.ramas) según cuánto espera el atacante.
"""

import json
import sys
import tempfile
import time
from pathlib import Path

AQUI, RAIZ = Path(__file__).resolve().parent, Path(__file__).resolve().parents[2]
sys.path[:0] = [str(AQUI), str(RAIZ / "mejora")]

from empate import Escribe  # noqa: E402
from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from premios import ramas  # noqa: E402

PASOS, H = 40, 3600


class Acaba(Escribe):
    """Como Escribe, y además sabe dar un paso en el que ya no se entrega nada: solo repasos."""

    solo, acaba = False, 0  # solo repasos; y a qué hora acaba, si lo dicen los ajustes de la carrera

    def paso(self, manda, quienes, segundos, cada):
        if not self.solo:
            return super().paso(manda, quienes, segundos, cada)
        firma, self.fin = manda.sellar, False

        class Manda:
            dir = manda.dir

            def sellar(_, tipo, c):  # noqa: N805
                a_tiempo = {x["id"] for x in self.cad.esperan.values()}
                return firma(tipo, c | {"aportes": [x for x in c["aportes"] if x["id"] in a_tiempo], "espera": [], "repartidos": 0, "fin": 0 < self.acaba <= c["ms"]})

        return super().paso(Manda(), quienes, segundos, cada)


def main():
    d = Path(tempfile.mkdtemp())
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    puesto, malo, honrados = cu.Cuenta.nueva(), cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(9)]
    conf = {"nombre": "oficial", "azar": "ab" * 32, "banco": "0" * 64, "manifiesto": "1" * 64, "ejercicios": 24000, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"minutos": 7 * 24 * 60.0, "pasos_max": 0, "atraso": 3, "repasar": 0.1} | serie,
            "relevo": ca.AJUSTES | {"primera": puesto.dir, "desde": int(time.time() * 1000) - 6 * 24 * H * 1000, "azar": "falso:oficial:3"}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    oficial = Acaba(conf)
    for n in range(PASOS - 3):  # van entrando poco a poco, como piden las reglas; el atacante, de los últimos
        oficial.paso(puesto, [*honrados, malo][:4 + n // 2], 900, 16)
    for _ in range(3):  # el final: solo repasos
        oficial.solo = True
        oficial.paso(puesto, [*honrados, malo], 900, 16)
    a = oficial.guardar(d / "oficial")
    larga, fin, p = oficial.cad.larga, oficial.cad.ms, oficial.cad.hasta(PASOS - 3).comprobados()
    print(f"la oficial: {len(oficial.cad.es)} pasos, los tres últimos solo de repasos, y ahí acaba. El atacante tiene el {100 * p[malo.dir] / sum(p.values()):.1f} % del trabajo comprobado")
    gana = []
    for atras in (3, 4, 6, 10, 20, 30):
        for horas in (0.8, 2, 6, 24, 72):
            rama = Escribe(conf, oficial.cad.hasta(PASOS - atras))
            tras = (fin - rama.cad.ms) / 1000 + horas * H
            try:
                rama.relevo(malo, [malo], 1, tras)
            except cu.Falsa as e:
                print(f"  {atras} pasos atrás, {horas} h después: no lo puede ni escribir: {e}")
                continue
            if ramas.elegir(conf, a, rama.guardar(d / "rama"))["mejor"] == "otra":
                gana.append((atras, horas))
                print(f"  tira los {atras} últimos pasos con un solo voto suyo, firmado {horas} h después del final: el puesto se queda con LA DEL ATACANTE")
                break
        else:
            print(f"  tirar los {atras} últimos pasos no le sale ni esperando {horas} h")
    if gana:
        print(f"CONSEGUIDO: con la carrera ya acabada y sin tirar ninguna mesa, un voto le quita el final. Desde ahí manda él: lo que falta lo escribe y lo firma él solo")
    return int(bool(gana))


if __name__ == "__main__":
    raise SystemExit(main())
