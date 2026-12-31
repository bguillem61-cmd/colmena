"""¿Qué dificultad tienen los tipos nuevos? Prepara las preguntas, las contesta en este ordenador y hace la tabla.

  python -m proxima.calibrar2 preguntas SALIDA.jsonl --por-nivel 12 [--tipos a,b]        y SALIDA.preguntas.jsonl, sin soluciones, para una tarjeta gráfica
  python -m proxima.calibrar2 medir SALIDA.jsonl RESPUESTAS.jsonl --modelo b.gguf --manifiesto M.json [--tipos a/2,b/1] [--cuantas 8] [--hilos 2]
  python -m proxima.calibrar2 tabla SALIDA.jsonl RESPUESTAS.jsonl…
  python -m proxima.calibrar2 elegir seleccion.json PREGUNTAS.jsonl:RESPUESTAS.jsonl… [--largas RESPUESTAS.jsonl…]

Se contesta a temperatura 0. Entra un tipo si en algún nivel acierta entre el 15 y el 75 % y se corta como mucho el 10 %.
Una pregunta que se cortó y se ha vuelto a hacer con el doble de fichas (L-…, en --largas) cuenta por su segunda respuesta.
"""

from __future__ import annotations

import argparse
import json
import sys
import time
from collections import defaultdict
from fractions import Fraction
from functools import cache
from pathlib import Path

from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, linea_json, sha256_fichero

from banco.familias import FAMILIAS

from . import banco2, correctores2
from .cortes import TOPE
from .tipos import SE_PARECEN, TIPOS


def preguntas(por_nivel: int, etiqueta="calibrar", solo=None) -> list[dict]:
    """Por vueltas: primero la número 0 de cada tipo y nivel, luego la 1… Si se acaba el tiempo, todos van igual."""
    def fila(letra, t, x, v, i, e):
        return {"q": f"{letra}-{t}-{v}-{i:02d}", "b": "H", "t": t, "n": v, "c": x.categoria, "g": x.grupo, "max": TOPE, "version": 2, "ej": e}
    nuevos, faciles = [t for t in TIPOS if not solo or t in solo], [t for t in banco2.FACILES if not solo or t in solo]
    return [f for i in range(por_nivel) for f in [*(fila("N", t, TIPOS[t], v, i, banco2.fabricar(t, etiqueta, i, v)) for t in nuevos for v in TIPOS[t].niveles), *(fila("V", t, FAMILIAS[t], 4, i, banco2.fabricar_de_siempre(t, etiqueta, i, 4)) for t in faciles)]]


def nota(f: dict, texto: str, fin: str) -> tuple[bool, bool]:
    """(vale, se cortó). Una respuesta cortada es un fallo."""
    corte = fin != "eog"
    return not corte and correctores2.corregir(f["ej"], texto).robusta, corte


def medir(a) -> None:
    from veredicto import examen
    from comun.servidor import Servidor
    quiero = [x.rsplit("/", 1) for x in a.tipos.split(",")] if a.tipos else None
    fs = [f for f in leer_jsonl(a.ficheros[0]) if int(f["q"][-2:]) < a.cuantas and (quiero is None or [f["t"], str(f["n"])] in quiero)]
    if quiero:
        fs.sort(key=lambda f: (int(f["q"][-2:]), quiero.index([f["t"], str(f["n"])])))
    ya = {x["q"] for x in leer_jsonl(a.ficheros[1])} if a.ficheros[1].exists() else set()
    m = leer_json(a.manifiesto)
    servicio = {k: m[k] for k in ("plantilla", "fin", "muestreo")} | {"prohibidas": m.get("prohibidas") or []}
    fin, faltan = time.monotonic() + 60 * a.minutos, [f for f in fs if f["q"] not in ya]
    print(len(faltan), "por contestar", flush=True)
    with Servidor(a.modelo, hilos=a.hilos, contexto=4096, ranuras=1, extra=examen.AJUSTES) as s, open(a.ficheros[1], "a", encoding="utf-8", newline="\n") as salida:
        alumno = examen.Alumno(s, servicio)
        for f in faltan:
            if time.monotonic() > fin:
                break
            r = alumno.contestar(f)
            salida.write(linea_json({"q": f["q"], "texto": r["texto"], "fin": r["fin"], "fichas": r["fichas"], "lectura": r["lectura"], "ms": r["ms"]}) + "\n")
            salida.flush()


def medidas(fs: list[dict], rs: list[dict]) -> dict:
    """{(tipo, nivel): [aciertos, cortadas, total, fichas]}"""
    por_q, r = {f["q"]: f for f in fs}, defaultdict(lambda: [0, 0, 0, 0])
    for x in rs:
        f = por_q[x["q"]]
        bien, corte = nota(f, x["texto"], x["fin"])
        for i, v in enumerate((bien, corte, 1, x["fichas"])):
            r[f["t"], f["n"]][i] += v
    return dict(r)


def elegir(m: dict) -> dict:
    """{tipo: (nivel o None, "entra", "fácil" o "difícil", {nivel: [aciertos, cortadas, total, fichas]})}, con la misma norma de siempre: el nivel más cercano al 45 %."""
    from veredicto.calibrar import elegir_nivel
    r = {}
    for t in dict.fromkeys(t for t, _ in m):
        ns = {v: x for (u, v), x in m.items() if u == t}
        n = elegir_nivel({v: f"{x[0]}/{x[2]}" for v, x in ns.items()})
        r[t] = (n, "entra" if n else "fácil" if min(x[0] / x[2] for x in ns.values()) > 0.75 else "difícil" if max(x[0] / x[2] for x in ns.values()) < 0.15 else "salta", ns)
    return r


def juntar(parejas, largas) -> dict:
    """Como medidas, de varias tandas (también las de la ronda 1, C-… y D-…). Solo cuentan las preguntas que los tipos de ahora siguen haciendo igual."""
    otra, m = {x["q"][2:]: x for r in largas for x in leer_jsonl(r) if x["q"].startswith("L-")}, defaultdict(lambda: [0, 0, 0, 0])
    for a, b in parejas:
        fs, i = {f["q"]: f for f in leer_jsonl(a)}, 0
        for x in leer_jsonl(b):
            f = fs.get(x["q"])
            if f is None or x["q"].startswith("L-") or not (e := f["ej"] if x["q"][0] in "CD" else igual(f)):  # C y D: del banco congelado, que no cambia
                continue
            y = otra.get(x["q"], x) if x["fin"] != "eog" else x
            bien, corte = nota({**f, "ej": e}, y["texto"], y["fin"])
            for i, v in enumerate((bien, corte, 1, y["fichas"])):
                m[f["t"], f["n"]][i] += v
    return dict(m)


def igual(f: dict) -> dict | None:
    """El ejercicio de una pregunta ya hecha, fabricado otra vez. None: el tipo ha cambiado o ya no está."""
    try:
        i = int(f["q"][-2:])
        e = banco2.fabricar(f["t"], "calibrar", i, f["n"], f.get("version", 1)) if f["t"] in TIPOS else banco2.fabricar_de_siempre(f["t"], "calibrar", i, f["n"])
    except (KeyError, ValueError):
        return None
    return e if e["enunciado"] == f["ej"]["enunciado"] else None


@cache
def variedad(t: str, nivel: int, veces: int = 300) -> int:
    """Cuántos enunciados distintos salen de 300. Si son pocos, en unos cuantos exámenes se acabarían."""
    return len({banco2.fabricar(t, "cuenta", i, nivel)["enunciado"] for i in range(veces)}) if t in TIPOS else veces


def seleccion(m: dict, cortes_max=Fraction(10, 100), minimo=20, variedad_min=150) -> dict:
    """{tipo: ficha}, con el nivel elegido: de los que tienen bastantes respuestas, pocos cortes y enunciados de sobra, el más cercano al 45 %."""
    from veredicto.calibrar import elegir_nivel
    r = {}
    for t in dict.fromkeys(t for t, _ in m):
        x, ns = TIPOS.get(t) or FAMILIAS[t], {v: y for (u, v), y in m.items() if u == t}
        sirven = {v: y for v, y in ns.items() if Fraction(y[1], y[2]) <= cortes_max and elegir_nivel({v: f"{y[0]}/{y[2]}"}) and variedad(t, v) >= variedad_min}
        n = elegir_nivel({v: f"{y[0]}/{y[2]}" for v, y in sirven.items() if y[2] >= minimo}) or elegir_nivel({v: f"{y[0]}/{y[2]}" for v, y in sirven.items()})
        r[t] = {"grupo": x.grupo, "categoria": x.categoria, "escrito_por": "claude" if t in TIPOS else "personas", "se_parece_a": SE_PARECEN.get(x.grupo, []) if t in TIPOS else [], "nivel": n, "entra": n is not None,
                "niveles": {str(v): {"aciertos": f"{y[0]}/{y[2]}", "cortadas": y[1], "fichas": y[3] // y[2]} for v, y in sorted(ns.items())}}
    return r


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("orden", choices=["preguntas", "medir", "tabla", "elegir"])
    ap.add_argument("ficheros", nargs="+")
    ap.add_argument("--largas", nargs="*", default=[])
    ap.add_argument("--por-nivel", type=int, default=12)
    ap.add_argument("--modelo")
    ap.add_argument("--manifiesto")
    ap.add_argument("--tipos", default="")
    ap.add_argument("--cuantas", type=int, default=99)
    ap.add_argument("--hilos", type=int, default=2)
    ap.add_argument("--minutos", type=float, default=600)
    a = ap.parse_args(argv)
    if a.orden == "elegir":
        guardar_json(a.ficheros[0], seleccion(juntar([x.split(":") for x in a.ficheros[1:]], a.largas)))
        return 0
    a.ficheros = [Path(x) for x in a.ficheros]
    if a.orden == "preguntas":
        fs = preguntas(a.por_nivel, solo=set(a.tipos.split(",")) if a.tipos else None)
        guardar_jsonl(a.ficheros[0], fs)
        from abierto.examen_nuevo import sin_solucion
        guardar_jsonl(a.ficheros[0].with_suffix(".preguntas.jsonl"), sin_solucion(fs))
        print(len(fs), "preguntas; sha256", sha256_fichero(a.ficheros[0]))
    elif a.orden == "medir":
        medir(a)
    else:
        m = medidas(leer_jsonl(a.ficheros[0]), [x for f in a.ficheros[1:] for x in leer_jsonl(f)])
        e, por_grupo = elegir(m), defaultdict(list)
        for t, (n, que, ns) in e.items():
            por_grupo[(TIPOS.get(t) or FAMILIAS[t]).grupo].append(t)
        for g, ts in sorted(por_grupo.items()):
            for t in ts:
                n, que, ns = e[t]
                print(f"{g} | {t} | {que}{f' en el nivel {n}' if n else ''} | " + "  ".join(f"{v}: {b}/{k}{f' ({c} cortadas)' if c else ''}" for v, (b, c, k, _) in sorted(ns.items())) + f" | {ns[n][3] // ns[n][2] if n else '-'} fichas")
        dentro = [t for t, x in e.items() if x[0]]
        print(f"\n{len(dentro)} de {len(e)} tipos entran, en {len({(TIPOS.get(t) or FAMILIAS[t]).grupo for t in dentro})} grupos; "
              + ", ".join(f"{sum(x[1] == q for x in e.values())} {q}" for q in ("fácil", "difícil", "salta")))
    return 0


if __name__ == "__main__":
    sys.exit(main())
