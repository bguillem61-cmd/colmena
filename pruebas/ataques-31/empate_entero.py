"""Llevarse una carrera a la que se le cayó la mesa al principio: en el empate manda un número que escribe el atacante.

    pruebas/ataques-31/correr.sh empate_entero.py        medio minuto

Con los arreglos de la noche, una rama con un relevo de «pocos» pierde si la mesa que mandaba seguía ahí, y el mandato ya no cuenta. Queda este caso. La mesa del puesto se apaga de verdad en los
primeros pasos (la puede tirar cualquiera: llenar_mesa.py), cuando todavía nadie tiene un repaso bueno, y una mesa honrada la releva, con «pocos» votos, como toca. En ese momento del tronco nadie
tiene trabajo comprobado: el apoyo de cualquier rama que salga de ahí es cero, las dos llevan un relevo de pocos, y decide lo siguiente de la lista: los ejercicios «comprobados» que suma cada rama.
Quien escribe la suya a solas suma los que quiera, porque se los comprueban sus propias cuentas.

Se hacen las dos con firmas y respuestas enteras, y se pasan por lo que pasa un puesto: `premios.ramas` elige, `enjambre.cadena comprobar` vuelve a poner todas las notas con el corrector y el
vocabulario del modelo grande, y `premios.semana` dice quién cobra. Lo que no se prueba aquí: tirar la mesa, y los nueve puestos cerrando la semana.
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
from premios import ramas  # noqa: E402
from premios import semana as ps  # noqa: E402
from _rama_que_cobra import Pluma, Rama  # noqa: E402

VOC = Path(os.environ["ATAQUE_VOCABULARIO"])  # lo pone correr.sh


def relevar(rama, mesa, votan, tras):
    c = rama.cad
    ms = c.ms + int(1000 * tras)
    vs = [k.sellar("enjambre/voto", {"v": 1, "carrera": c.carrera, "mandato": 1, "mesa": mesa.dir, "anterior": c.ultimo, "motivo": "calla", "callada": 1.0, "vales": [], "ms": ms}) for k in votan]
    e = ca.leer_apunte(mesa.sellar("enjambre/relevo", {"v": 1, "carrera": c.carrera, "mandato": 1, "paso": c.paso, "anterior": c.ultimo, "votos": vs, "motivo": "calla", "ms": ms}))
    c.comprobar(e)
    c.sumar(e)


def main():
    d = Path(tempfile.mkdtemp())
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    puesto, otra, malo = (cu.Cuenta.nueva() for _ in range(3))
    honrados, suyas = [cu.Cuenta.nueva() for _ in range(3)], [malo, *(cu.Cuenta.nueva() for _ in range(3))]
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    conf = {"nombre": "oficial", "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"minutos": 7 * 24 * 60.0, "pasos_max": 0, "atraso": 3, "repasar": 0.1} | serie, "relevo": ca.AJUSTES | {"primera": puesto.dir, "desde": int(time.time() * 1000) - 24 * 3600 * 1000, "azar": "falso:oficial:3"}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    pluma, s = Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, VOC, 60), 1000 * serie["segundos"]
    silencio = 2 * max(300, 3 * serie["segundos"]) + 5  # el que hace falta, antes y después de los arreglos
    # Los dos primeros pasos los cierra el puesto, con los tres honrados y una cuenta del atacante que también trabaja de verdad. Y se apaga. (Con uno solo, desde el arreglo no lo releva nadie: se abre otra.)
    oficial = Rama(conf, d / "oficial", pluma)
    for n in (1, 2):
        oficial.paso(puesto, [*honrados, malo], conf["relevo"]["desde"] + n * s, 8)
    tronco = len(oficial.cad.es)
    relevar(oficial, otra, honrados, silencio)
    for _ in range(8):
        oficial.paso(otra, honrados, oficial.cad.ms + s, 8)
    # La suya: el mismo silencio, que esta vez es verdad, con su voto; y después sus cuentas, que «trabajan» más que nadie y se lo comprueban entre ellas.
    rama = Rama(conf, d / "rama", pluma, oficial.cad.hasta(tronco))
    for f in (d / "oficial" / "respuestas").glob("00000[01]-*"):
        (rama.d / "respuestas" / f.name).write_bytes(f.read_bytes())
    try:
        relevar(rama, malo, [malo], silencio)
        for _ in range(8):
            rama.paso(malo, suyas, rama.cad.ms + s, 32)
    except cu.Falsa as e:
        print(f"no puede ni escribirla: {e}")
        return 0
    for x in (oficial, rama):
        x.guardar(man, banco)
    bien = lambda c: sum(q["bien"] for q in c.cuentas.values())
    gana = ramas.elegir(conf, d / "oficial/apuntes.jsonl", d / "rama/apuntes.jsonl")["mejor"] == "otra"
    print(f"la oficial: el puesto se apagó en el paso 2 y la relevó una mesa honrada; {len(oficial.cad.es)} apuntes, {bien(oficial.cad)} ejercicios comprobados. La del atacante: {len(rama.cad.es)} apuntes, "
          f"{bien(rama.cad)} «comprobados» por sus cuentas. El puesto se queda con {'LA DEL ATACANTE' if gana else 'la oficial'}")
    queda = d / ("rama" if gana else "oficial")
    r = rg.comprobar(queda, vocabulario=VOC)
    _, es = ps.cadena(queda, r["ultimo"])
    u = ps.ensenado(queda, r["ultimo"], 0, 1 << 60, [x["nombre"] for x in r["malas"]])
    m, h = sum(u.get(k.dir, 0) for k in suyas), sum(u.get(k.dir, 0) for k in honrados)
    abre = es[0]["paso"] and rama.cad.es[0].quien == puesto.dir
    print(f"con la que se queda: {r['notas']} notas puestas otra vez, {len(r['malas'])} malas; el primer paso lo firma el puesto: {'sí' if abre else 'no'}. Cobran {m} fichas las cuentas del atacante y {h} las honradas")
    if gana and m > h:
        print(f"CONSEGUIDO: si la mesa del puesto cae en los primeros pasos, el {100 * m // (m + h)} % de lo que se paga por enseñar es del atacante, sin tarjeta")
    return int(gana and m > h)


if __name__ == "__main__":
    sys.exit(main())
