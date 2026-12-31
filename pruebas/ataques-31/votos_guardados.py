"""Cambiar el final de una carrera con los votos de los propios honrados, echados durante un silencio corto y guardados.

    pruebas/ataques-31/correr.sh votos_guardados.py

A los 30 segundos de no oír a la mesa que manda, los equipos votan a otra que la siga bien. Si la que manda vuelve, esos votos se quedan en nada, salvo que la votada se los guarde: valen para un relevo de
«muchos» firmado sobre aquel apunte. En mitad de la carrera no sirve, porque los que votaron siguen después con la de siempre, y se ve. Cerca del final sí puede: en los tres últimos pasos ya no se entrega
nada, y lo que entregaron en el paso en que se separan está firmado para las dos ramas, así que copiándolo en la suya deja de contar. Solo se ve que siguieron los que tuvieron que repasar algo después, y
eso le toca a uno de cada diez aportes. La hora a la que acaba una carrera es pública: el silencio, de un minuto, se puede provocar entonces.

Una carrera con firmas de verdad y N honrados, que votan todos a la mesa del atacante en un silencio de 40 segundos a K pasos del final. La de siempre vuelve y acaba la carrera. Se pregunta lo que pregunta
un puesto, varias veces, porque a quién le toca repasar es cosa del azar.
"""

import json
import sys
import tempfile
import time
from pathlib import Path

AQUI, RAIZ = Path(__file__).resolve().parent, Path(__file__).resolve().parents[2]
sys.path[:0] = [str(AQUI), str(RAIZ / "mejora")]

from despues_del_fin import Acaba  # noqa: E402
from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from premios import ramas  # noqa: E402

PASOS, S, VECES = 30, 900, 6


def copiar(rama, mesa, e):
    """Cierra en esa rama el mismo paso que otra, con los mismos aportes y repasos, tal como los firmaron."""
    c = rama.cad
    ms = c.ms + 1000 * S
    rama._pon(mesa.sellar("enjambre/paso", dict(e.c) | {"mandato": c.mandato, "anterior": c.ultimo, "ms": ms, "segundos": float(S), "usados": c.usados + S, "ronda": c.azar.tras(ms + int(1000 * c.r["margen"])),
                                                        "huella": cu.sha(b"los numeros que quiera el atacante")}))


def una(d, n, atras, i):
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    puesto, malo, honrados = cu.Cuenta.nueva(), cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(n)]
    desde = int(time.time() * 1000) - 3 * 24 * 3600 * 1000
    conf = {"nombre": f"oficial {n} {atras} {i}", "azar": "ab" * 32, "banco": "0" * 64, "manifiesto": "1" * 64, "ejercicios": 24000, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"minutos": 7 * 24 * 60.0, "pasos_max": 0, "atraso": 3, "repasar": 0.1} | serie,
            "relevo": ca.AJUSTES | {"primera": puesto.dir, "desde": desde, "hasta": desde + PASOS * S * 1000, "azar": f"falso:{n}{atras}{i}:3"}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    o = Acaba(conf)
    o.acaba = conf["relevo"]["hasta"]
    for p in range(PASOS):
        o.solo = p >= PASOS - 3
        o.paso(puesto, honrados[:4 + p], S, 16)
    x = Acaba(conf, o.cad.hasta(PASOS - atras))
    x.relevo(malo, honrados, 1, 40)
    copiado = ""
    try:
        copiar(x, malo, o.cad.es[PASOS - atras])
    except cu.Falsa as e:
        copiado = str(e)
    p = x.cad.hasta(PASOS - atras).comprobados()
    despues = {r["por"] for e in o.cad.es[PASOS - atras + 1:] for r in e.c["repasos"]}
    gana = ramas.elegir(conf, o.guardar(d / "oficial"), x.guardar(d / "rama"))["mejor"] == "otra"
    return gana, len(o.cad.es), sum(p.get(q, 0) for q in despues) / sum(p.values()), copiado


def main():
    d, mal = Path(tempfile.mkdtemp()), []
    for n in (4, 10, 24):
        for atras in (3, 4, 5):
            v = [una(d, n, atras, i) for i in range(VECES)]
            gana = sum(g for g, *_ in v)
            print(f"{n} honrados, a {atras} pasos del final ({v[0][1]} en total): el puesto se queda con la del atacante {gana} de {VECES} veces. Repasaron algo después cuentas con el "
                  f"{100 * sum(x for *_, x, _ in v) / VECES:.0f} % del trabajo{'. No pudo copiar: ' + v[0][3] if v[0][3] else ''}", flush=True)
            mal += [(n, atras)] * bool(gana)
    if mal:
        print("CONSEGUIDO: con los votos de un silencio de 40 segundos cerca del final, el puesto cambia el final de la carrera por el del atacante")
    return int(bool(mal))


if __name__ == "__main__":
    raise SystemExit(main())
