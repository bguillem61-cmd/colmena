"""Qué ejercicios entran en la campaña que se paga, según cómo los contesta el modelo de partida con el muestreo de la red.

  python -m abierto.campana preguntas calibrar.jsonl --salida campana.jsonl          16 por tipo y nivel, sacadas de las de calibrar
  python -m abierto.campana contestar campana.preguntas.jsonl --salida r/campana     en la tarjeta: una respuesta a cada una, con su evidencia
  python -m abierto.campana campana.jsonl r/campana/respuestas.jsonl --tipos tipos.json --salida campana      escribe campana.json y campana.md

La evidencia dice cuánto se puede comprobar de una respuesta. En cada ficha es 1 - Σp², con las probabilidades de las opciones que
quedan tras el filtro del muestreo. Donde el modelo no duda, vale 0. Se suma por tramos de 32 fichas, y cada tramo cuenta como mucho
0,125 por ficha: así no se cobra por alargar con texto fácil. Si la respuesta acaba sola, su final es una posición más.
Fichas pagadas: ninguna si la evidencia no pasa de 6; si pasa, 8 por cada unidad de más, sin superar las escritas.

Entra un tipo y nivel si se cumple todo:
- su respuesta típica (la mediana) lleva una evidencia de 10 o más y tiene 100 fichas o más: las cortas se pueden tener calculadas de
  antemano con muchas identidades;
- más de la mitad de las respuestas acaban solas, antes del tope;
- su corrector está comprobado y no se equivoca en más del 3 %, según tipos.json;
- paga por ficha calculada parecido a los demás. Si unos pagan mucho más, compensa darse de alta 50 veces y hacer solo la mejor lista.

Esa franja sale de los datos: se prueban todas y se queda la que más suma, siempre que elegir la mejor lista entre 50 identidades no gane
más de un 5 %. Los supuestos son los del simulador de trampas (pruebas/trampas.py): 4 intentos por ejercicio, leerlo cuesta como escribir
30 fichas, un ordenador calcula 2.400 por turno y quien elige hace solo el principio de las listas que mejor pagan.

Al contestar se guarda, de cada respuesta: q, a = 1, texto, fichas, fin y w, la evidencia de cada tramo en milésimas.
"""

from __future__ import annotations

import argparse
import math
import sys
from collections import Counter, defaultdict
from fractions import Fraction
from pathlib import Path

import numpy as np

from comun.ficheros import guardar_json, guardar_jsonl, guardar_texto, leer_json, leer_jsonl, sha256_fichero

CUANTAS, TRAMO, POR_FICHA = 16, 32, 0.125
SIN_PAGAR, POR_UNIDAD = 6000, 8  # milésimas de evidencia que no se pagan, y fichas por cada unidad que pasa de ahí
MINIMA, FICHAS_MIN, ACABAN = 10000, 100, Fraction(1, 2)
INTENTOS, LEER, CAPACIDAD, LISTA, IDENTIDADES = 4, 30, 2400, 6, 50
GANANCIA_MAX = 0.05
# Los límites finales del veredicto de los repasos: se copian en el resultado para que la campaña y su examen usen los mismos.
LIMITES = {"salto_d": 1000, "mal_por_salto_desde": 8000, "r_bien": 50, "duda_si_lo_declarado_pasa_de": "medido x 105/100 + 300"}


def tramos(evidencia: list[float]) -> list[int]:
    """Lo que cuenta de cada tramo de 32 posiciones, en milésimas."""
    grupos = (evidencia[i:i + TRAMO] for i in range(0, len(evidencia), TRAMO))
    return [math.floor(1000 * min(math.fsum(g), POR_FICHA * len(g)) + 0.5) for g in grupos]


def pagadas(fichas: int, w: int) -> int:
    """w: evidencia en milésimas. La fórmula de PROTOCOLO: 0 si w <= 6000; si no, min(fichas, floor((w - 6000)·8/1000))."""
    return 0 if w <= SIN_PAGAR else min(fichas, (w - SIN_PAGAR) * POR_UNIDAD // 1000)


def preguntas(calibrar: list[dict], cuantas=CUANTAS) -> list[dict]:
    """Las primeras de cada tipo practicable y nivel."""
    n, r = Counter(), []
    for f in calibrar:
        if f["b"] == "P" and n[f["t"], f["n"]] < cuantas:
            n[f["t"], f["n"]] += 1
            r.append(f)
    return r


# --- En la tarjeta ---

class ConEvidencia:
    """Mientras dura, apunta la evidencia de cada ficha que decide el escritor. No cambia lo que escribe: solo mira."""

    def __enter__(self):
        import torch

        from . import escribir
        self.donde, self.suya, self.visto = escribir, escribir.elegir, []

        def mirar(L, mu, sem, pos, *r, **k):
            z = torch.topk(L, min(mu.k, L.shape[-1]), dim=-1).values.to(torch.float64) / mu.temp
            p = torch.where((z >= z[:, :1] + mu.ln_corte) & torch.isfinite(z), torch.exp(z - z[:, :1]), torch.zeros_like(z))
            self.visto.append((sem.clone(), pos.clone(), 1 - (p * p).sum(-1) / p.sum(-1) ** 2))
            return self.suya(L, mu, sem, pos, *r, **k)
        escribir.elegir = mirar
        return self

    def __exit__(self, *_):
        self.donde.elegir = self.suya

    def de(self, pedidas: list[tuple[int, int, int]]) -> list[list[float]]:
        """pedidas: (semilla, fichas del enunciado, posiciones de la respuesta) -> evidencia de cada posición."""
        import torch
        s, p, e = (torch.cat(x).cpu().tolist() for x in zip(*self.visto))
        d = {(a, b): c for a, b, c in zip(s, p, e)}
        return [[d[sem, n - 1 + i] for i in range(k)] for sem, n, k in pedidas]


def contestar(a) -> None:
    from entrenar import formatos as fo
    from entrenar import ruido as ru

    from . import taller
    from .escribir import Peticion
    from .hoja import leer_preguntas
    from .reloj import Reloj

    preg, t = leer_preguntas([a.ficheros[0]]), taller.Taller(a, taller.azar_de("campana", a.semilla))
    qs = list(preg)
    ent, sem = [t.pl.entrada(preg[q]["ej"] | {"id": q}) for q in qs], [ru.semilla_intento(q, t.sha, (0, fo.CERO, 0), {0: t.azar}, 1) for q in qs]
    with Reloj("campaña"), ConEvidencia() as ev:
        ys = t.esc.escribir([Peticion(e, s, tope=preg[q].get("max") or a.max_fichas) for q, e, s in zip(qs, ent, sem)])
    w = ev.de([(s, len(e), len(y["f"]) + (y["x"] == "eog")) for e, s, y in zip(ent, sem, ys)])
    a.salida.mkdir(parents=True, exist_ok=True)
    guardar_jsonl(a.salida / "respuestas.jsonl", [{"q": q, "a": 1, "texto": t.texto(y["f"]), "fichas": len(y["f"]), "fin": y["x"], "w": tramos(x)} for q, y, x in zip(qs, ys, w)])
    print(len(qs), "respuestas en", a.salida / "respuestas.jsonl")


# --- Decidir ---

def mediana(xs) -> Fraction:
    xs = sorted(xs)
    n = len(xs)
    return Fraction(xs[(n - 1) // 2] + xs[n // 2], 2)


def ganancia(ejercicios: list[tuple[float, float]], turnos=1500) -> float:
    """Cuánto más cobra por ficha calculada quien elige la mejor lista entre 50 identidades que quien hace lo que le toca.

    ejercicios: (fichas pagadas, fichas calculadas) de cada clase; todas tocan igual. Quien elige sabe lo que paga cada una."""
    paga, coste = np.array(ejercicios, float).T
    c = (np.random.default_rng(1).random((turnos, IDENTIDADES, LISTA)) * len(paga)).astype(int)
    P, C = paga[c].cumsum(-1), coste[c].cumsum(-1)
    n = (P / C).argmax(-1)[..., None]  # de cada lista, hasta qué ejercicio conviene hacer
    P, C = (np.take_along_axis(x, n, -1)[..., 0] for x in (P, C))
    orden = np.argsort(-P / C, axis=1)
    P, C = (np.take_along_axis(x, orden, 1) for x in (P, C))
    hace = C.cumsum(1) - C < CAPACIDAD  # empieza listas mientras le quede tiempo
    return float((P * hace).sum() / (C * hace).sum() / (paga.sum() / coste.sum()) - 1)


def clase(x: dict) -> tuple[float, float]:
    """Lo que paga y lo que cuesta de media un ejercicio de ese tipo y nivel, con sus intentos."""
    return INTENTOS * x["pagadas"] / x["respuestas"], INTENTOS * x["escritas"] / x["respuestas"] + LEER


def franja(xs: list[dict], maxima=GANANCIA_MAX) -> tuple[float, float] | None:
    """(desde, hasta) en fichas pagadas de cada 100 calculadas: la franja que más paga suma sin que elegir entre 50 gane más de `maxima`."""
    xs = sorted(xs, key=lambda x: por_cien([x]))
    v, cs, mejor = [por_cien([x]) for x in xs], [clase(x) for x in xs], None
    for j in range(len(xs)):
        a, b = 0, j  # al bajar el límite de abajo entran tipos que pagan menos y elegir gana más: se busca por mitades
        while a < b:
            m = (a + b) // 2
            a, b = (a, m) if ganancia(cs[m:j + 1], 400) <= maxima else (m + 1, b)
        if mejor is None or sum(v[a:j + 1]) > mejor[0]:
            mejor = sum(v[a:j + 1]), v[a], v[j]
    return mejor and mejor[1:]


def elegir(filas: list[dict], respuestas: list[dict], corrector: dict | None, maxima=GANANCIA_MAX) -> tuple[list[dict], tuple | None]:
    """Una ficha por tipo y nivel, y la franja de paga. corrector: {tipo: tanto por uno de errores}, o None si no se ha comprobado."""
    from veredicto import marcar

    from .calibrar import ERROR_MAX
    por_q, grupos = {f["q"]: f for f in filas}, defaultdict(list)
    if {x["q"] for x in respuestas} != set(por_q) or len(respuestas) != len(por_q):
        raise SystemExit("las respuestas no son una por cada pregunta")
    for x in respuestas:
        f = por_q[x["q"]]
        grupos[f["t"], f["n"]].append({"w": sum(x["w"]), "fichas": x["fichas"], "acaba": x["fin"] == "eog", "bien": marcar.marcar(f["ej"], x["texto"], x["fin"]).laxo})
    r = []
    for (t, n), xs in sorted(grupos.items()):
        w, acaban, escritas = mediana(x["w"] for x in xs), Fraction(sum(x["acaba"] for x in xs), len(xs)), sum(x["fichas"] for x in xs)
        falla = None if corrector is None else corrector.get(t, Fraction(0))
        por_que = [f"evidencia típica de {float(w) / 1000:.1f}, y hacen falta {MINIMA // 1000}".replace(".", ",")] if w < MINIMA else []
        por_que += [f"respuesta típica de {float(mediana(x['fichas'] for x in xs)):.0f} fichas, y hacen falta {FICHAS_MIN}"] if mediana(x["fichas"] for x in xs) < FICHAS_MIN else []
        por_que += [f"solo acaban {sum(x['acaba'] for x in xs)} de {len(xs)}"] if acaban <= ACABAN else []
        por_que += ["falta comprobar su corrector"] if falla is None else [f"su corrector se equivoca en el {float(100 * falla):.0f} %"] if falla > ERROR_MAX else []
        r.append({"tipo": t, "nivel": n, "entra": not por_que, "por_que": por_que, "respuestas": len(xs), "evidencia": float(w) / 1000, "acaban": float(acaban), "aciertan": sum(x["bien"] for x in xs) / len(xs),
                  "fichas": escritas / len(xs), "pagadas": sum(pagadas(x["fichas"], x["w"]) for x in xs), "escritas": escritas,
                  "sueltas": [(pagadas(x["fichas"], x["w"]), x["fichas"]) for x in xs]})
    # La franja se busca entre los que cumplen lo demás. Que falte comprobar el corrector no la cambia.
    f = franja([x for x in r if not [p for p in x["por_que"] if not p.startswith("falta comprobar")]], maxima)
    for x in r:
        if f and not f[0] <= por_cien([x]) <= f[1]:
            x["por_que"].append(f"paga {por_cien([x]):.0f} de cada 100 fichas calculadas, y la franja va de {f[0]:.0f} a {f[1]:.0f}")
            x["entra"] = False
    return r, f


def por_cien(xs: list[dict]) -> float:
    """Fichas pagadas de cada 100 calculadas: las escritas y la parte que toca a cada intento de leer el ejercicio."""
    return 100 * sum(x["pagadas"] for x in xs) / max(1, sum(x["escritas"] + x["respuestas"] * LEER / INTENTOS for x in xs))


def de_elegir(xs: list[dict]) -> dict:
    """Lo que gana quien elige entre 50 identidades: sabiendo la media de cada tipo, y sabiendo lo que pagará cada ejercicio (lo peor posible)."""
    return {"sabiendo la media de cada tipo": ganancia([clase(x) for x in xs]), "sabiendo lo que paga cada ejercicio": ganancia([(INTENTOS * p, INTENTOS * n + LEER) for x in xs for p, n in x["sueltas"]])} if xs else {}


def informe(r: list[dict], f: tuple | None) -> str:
    n = lambda x, d=0: f"{x:.{d}f}".replace(".", ",")
    si, no = [x for x in r if x["entra"]], [x for x in r if not x["entra"]]
    ls = ["# Ejercicios para la campaña que se paga", "", f"Entran {len(si)} de {len(r)} tipos y niveles, de {len({x['tipo'] for x in si})} tipos distintos.", ""]
    ls += [f"De cada 100 fichas calculadas (las escritas y la parte de leer el ejercicio), se pagan {n(por_cien(si))} en los que entran y {n(por_cien(r))} en todos.", ""]
    if si:
        ls += [f"La paga de los que entran va de {n(f[0])} a {n(f[1])} de cada 100. Quien se dé de alta {IDENTIDADES} veces y haga solo la mejor lista cobra por ficha:", ""]
        ls += [f"- un {n(100 * g, 1)} % más, {k};" for k, g in de_elegir(si).items()]
        ls += [f"- con todos los tipos, sin elegir franja, sería un {n(100 * ganancia([clase(x) for x in r]))} % más, sabiendo la media de cada tipo.", ""]
    for titulo, xs, mas in (("Entran", si, False), ("No entran", no, True)):
        cab = ["Tipo", "Nivel", "Evidencia típica", "Acaban (%)", "Aciertan (%)", "Fichas de media", "Pagadas de cada 100"] + (["Por qué"] if mas else [])
        ls += [f"## {titulo}", "", "| " + " | ".join(cab) + " |", "|" + "---|" * len(cab)]
        ls += ["| " + " | ".join([x["tipo"], str(x["nivel"]), n(x["evidencia"], 1), n(100 * x["acaban"]), n(100 * x["aciertan"]), n(x["fichas"]), n(por_cien([x]))] + (["; ".join(x["por_que"])] if mas else [])) + " |" for x in xs]
        ls += [""]
    return "\n".join(ls)


def main(argv=None) -> int:
    argv = sys.argv[1:] if argv is None else argv
    orden = argv.pop(0) if argv and argv[0] in ("preguntas", "contestar") else "elegir"
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("ficheros", type=Path, nargs="+")
    ap.add_argument("--salida", type=Path, required=True)
    ap.add_argument("--cuantas", type=int, default=CUANTAS)
    if orden == "contestar":
        from . import taller
        taller.argumentos(ap)
        ap.add_argument("--semilla", default="1")
    ap.add_argument("--ganancia", type=float, default=GANANCIA_MAX, help="lo más que puede ganar quien elige entre 50 identidades")
    ap.add_argument("--tipos", type=Path, help="el que escribe calibrar.py: dice qué correctores están comprobados")
    a = ap.parse_args(argv)
    if orden == "contestar":
        contestar(a)
        return 0
    filas = leer_jsonl(a.ficheros[0])
    if orden == "preguntas":
        from .examen_nuevo import sin_solucion
        filas = preguntas(filas, a.cuantas)
        guardar_jsonl(a.salida, filas)
        guardar_jsonl(a.salida.with_suffix(".preguntas.jsonl"), sin_solucion(filas))
        print(len(filas), "preguntas de", len({(f["t"], f["n"]) for f in filas}), "tipos y niveles; sha256", sha256_fichero(a.salida.with_suffix(".preguntas.jsonl")))
        return 0
    if len(a.ficheros) != 2:
        ap.error("hacen falta el fichero de preguntas y el de respuestas")
    t = leer_json(a.tipos) if a.tipos else {}
    corrector = {k: Fraction(v.split()[0]) / 100 for k, v in t["corrector_se_equivoca"].items()} if "corrector_se_equivoca" in t else None
    r, f = elegir(filas, leer_jsonl(a.ficheros[1]), corrector, a.ganancia)
    si = [x for x in r if x["entra"]]
    guardar_json(a.salida.with_suffix(".json"), {"preguntas_sha256": sha256_fichero(a.ficheros[0]), "respuestas_sha256": sha256_fichero(a.ficheros[1]), "tipos_sha256": sha256_fichero(a.tipos) if a.tipos else None,
                                                 "pagadas_de_cada_100": {"las que entran": round(por_cien(si), 1), "todas": round(por_cien(r), 1)}, "franja": f, "gana_quien_elige_entre_50": de_elegir(si), "limites_del_veredicto": LIMITES,
                                                 "tipos": [{k: v for k, v in x.items() if k != "sueltas"} for x in r]})
    guardar_texto(a.salida.with_suffix(".md"), informe(r, f))
    print(f"entran {len(si)} de {len(r)} tipos y niveles; se pagan {por_cien(si):.0f} de cada 100 fichas calculadas")
    for m in (0.03, 0.05, 0.10, 0.20):  # para elegir el límite con los datos delante
        q, g = elegir(filas, leer_jsonl(a.ficheros[1]), corrector or {}, m)
        s = [x for x in q if x["entra"]]
        print(f"  si se admite que elegir gane un {100 * m:.0f} %: {len(s)} tipos y niveles, franja {g and tuple(round(y) for y in g)}, se pagan {por_cien(s):.0f} de cada 100" if s else f"  con un {100 * m:.0f} %, ninguno")
    return 0


if __name__ == "__main__":
    sys.exit(main())
