"""El banco de una campaña de la red: ejercicios nuevos solo de los tipos y niveles elegidos, los mismos de cada uno.

  python -m abierto.banco_campana campana.json --tipos tipos.json --ronda 1234 --salida banco.jsonl [--cuantos 20000]
  python -m abierto.banco_campana --comprobar banco.jsonl --tipos tipos.json     los vuelve a fabricar y mira si salen iguales
  python -m abierto.banco_campana --elegir campana.jsonl respuestas.jsonl --tipos tipos.json --ganancia 0.10 --motivos motivos.txt --salida medida/ensena/campana.json

La última elige como campana.py, pero solo entre los tipos y niveles que el modelo está practicando: así lo que se paga también enseña.
En la ficha quedan los motivos, tal como se escribieron.

El azar es una ronda de drand posterior a haber elegido los tipos. Salen de la parte del banco que se puede practicar, nunca de la apartada
para examen, y ninguno se parece a una prueba pública. Después, despliegue/campanas/hacer.py lo ordena y escribe la campaña.
"""

from __future__ import annotations

import argparse
import sys
from collections import Counter
from concurrent.futures import ProcessPoolExecutor
from fractions import Fraction
from pathlib import Path

from comun import azar_publico
from comun.ficheros import guardar_json, guardar_jsonl, guardar_texto, leer_json, leer_jsonl, sha256_fichero

from . import bolsa, campana, examen_nuevo as ex


def fabricar(azar: bytes, clases: list[tuple[str, int]], cuantos: int, procesos=1, vigilar=True) -> tuple[list[dict], dict, Counter]:
    """Los ejercicios, por orden de clase, por qué se rechazaron los demás y cuántos hay de cada clase. Si a una se le acaban, las demás no la suplen."""
    etiqueta, n = "abierto/campana/" + azar.hex(), ex.por_igual([f"{t}/{v}" for t, v in clases], cuantos)
    tareas = [(t, [v], etiqueta, n[f"{t}/{v}"], 0, frozenset()) for t, v in clases]
    if procesos > 1 and vigilar:
        with ProcessPoolExecutor(procesos) as grupo:
            salen = list(grupo.map(bolsa._con_vigia, tareas))
    else:
        salen = [bolsa._con_vigia(a) if vigilar else bolsa.sacar(*a) for a in tareas]
    vistos, filas, fuera = set(), [], Counter()
    for ejs, _, m in salen:
        fuera.update(m)
        for e in ejs:
            if e["enunciado"] in vistos:  # dos niveles pueden dar el mismo
                fuera["repetido entre niveles"] += 1
                continue
            vistos.add(e["enunciado"])
            filas.append(e)
    # Con los campos del banco, sin uno más. El nivel queda en la semilla de su procedencia.
    return [{k: v for k, v in e.items() if k != "nivel"} for e in filas], dict(fuera), Counter((e["familia"], e["nivel"]) for e in filas)


def la_que_ensena(filas: list[dict], respuestas: list[dict], tipos: dict, maxima: float) -> tuple[list[dict], tuple | None]:
    """Las clases medidas, con las que entran al elegir solo entre las que se practican. De las demás se dice que no se practican."""
    corrector = {t: Fraction(v.split()[0]) / 100 for t, v in tipos["corrector_se_equivoca"].items()}
    sirve = {(t, n) for t, x in tipos["practica"].items() for n in x["niveles"]}
    dentro = [f for f in filas if (f["t"], f["n"]) in sirve]
    qs = {f["q"] for f in dentro}
    si, franja = campana.elegir(dentro, [x for x in respuestas if x["q"] in qs], corrector, maxima)
    resto, _ = campana.elegir([f for f in filas if f["q"] not in qs], [x for x in respuestas if x["q"] not in qs], corrector, maxima)
    fuera = [{**x, "entra": False, "por_que": ["no está en la lista de practicar"]} for x in resto]
    return sorted(si + fuera, key=lambda x: (x["tipo"], x["nivel"])), franja


def ficha(clases: list[dict], franja, motivos: str, maxima: float) -> tuple[dict, str]:
    """Lo que se guarda de la elección, para los programas y para las personas."""
    si = [x for x in clases if x["entra"]]
    regla = f"Se elige solo entre los tipos y niveles que se practican, y quien elige entre {campana.IDENTIDADES} identidades puede ganar como mucho un {100 * maxima:.0f} %, según lo medido."
    d = {"pagadas_de_cada_100": {"las que entran": round(campana.por_cien(si), 1), "todas": round(campana.por_cien(clases), 1)}, "franja": franja, "gana_quien_elige_entre_50": campana.de_elegir(si),
         "limites_del_veredicto": campana.LIMITES, "regla": regla, "motivos": motivos, "tipos": [{k: v for k, v in x.items() if k != "sueltas"} for x in clases]}
    ls = campana.informe(clases, franja).split("\n")
    i = ls.index("## Entran")
    ls[i:i] = ["## Por qué esta", "", motivos, "", regla, ""]
    return d, "\n".join(ls)


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("campana", type=Path, nargs="?", help="lo que escribió campana.py")
    ap.add_argument("--tipos", type=Path, required=True)
    ap.add_argument("--ronda", type=int)
    ap.add_argument("--salida", type=Path)
    ap.add_argument("--cuantos", type=int, default=20000)
    ap.add_argument("--procesos", type=int, default=4)
    ap.add_argument("--comprobar", type=Path)
    ap.add_argument("--elegir", type=Path, nargs=2, metavar=("PREGUNTAS", "RESPUESTAS"))
    ap.add_argument("--ganancia", type=float, default=campana.GANANCIA_MAX, help="lo más que puede ganar quien elige entre 50 identidades")
    ap.add_argument("--motivos", type=Path, help="texto que queda en la ficha, tal cual")
    a = ap.parse_args(argv)
    if a.elegir:
        if not (a.salida and a.motivos):
            ap.error("para elegir hacen falta --motivos y --salida")
        clases, franja = la_que_ensena(leer_jsonl(a.elegir[0]), leer_jsonl(a.elegir[1]), leer_json(a.tipos), a.ganancia)
        d, texto = ficha(clases, franja, a.motivos.read_text(encoding="utf-8").strip(), a.ganancia)
        guardar_json(a.salida, {"preguntas_sha256": sha256_fichero(a.elegir[0]), "respuestas_sha256": sha256_fichero(a.elegir[1]), "tipos_sha256": sha256_fichero(a.tipos), **d})
        guardar_texto(a.salida.with_suffix(".md"), texto)
        print("entran", ", ".join(f"{x['tipo']}/{x['nivel']}" for x in clases if x["entra"]), "| gana quien elige", {k: round(v, 3) for k, v in d["gana_quien_elige_entre_50"].items()}, "| sha256", sha256_fichero(a.salida))
        return 0
    meta = lambda f: f.with_name(f.name.split(".")[0] + ".meta.json")
    from .calibrar import comprobar_banco
    if otros := comprobar_banco(leer_json(a.tipos)):
        raise SystemExit(f"el banco ha cambiado desde que se hizo la lista de tipos: {', '.join(otros[:5])}")
    if a.comprobar:
        m = leer_json(meta(a.comprobar))
        filas, *_ = fabricar(azar_publico.comprobar(m["ronda"], bytes.fromhex(m["firma"])), [tuple(x) for x in m["clases"]], m["cuantos"], a.procesos)
        igual = sha256_fichero(a.comprobar) == m["sha256"] and filas == leer_jsonl(a.comprobar)
        print("sale igual" if igual else "NO SALE IGUAL")
        return 0 if igual else 1
    if not (a.campana and a.ronda and a.salida):
        ap.error("hacen falta la campaña, --ronda y --salida")
    c = leer_json(a.campana)
    if c["tipos_sha256"] != sha256_fichero(a.tipos):
        raise SystemExit("la campaña se eligió con otra lista de tipos")
    clases = [(x["tipo"], x["nivel"]) for x in c["tipos"] if x["entra"]]
    azar, firma = azar_publico.pedir_ronda(a.ronda, esperar=True)
    filas, fuera, n = fabricar(azar, clases, a.cuantos, a.procesos)
    guardar_jsonl(a.salida, filas)
    guardar_json(meta(a.salida), {"v": 1, "ronda": a.ronda, "firma": firma.hex(), "azar": azar.hex(), "cuantos": a.cuantos, "clases": clases, "campana_sha256": sha256_fichero(a.campana), "tipos_sha256": sha256_fichero(a.tipos),
                                  "codigo": ex.version_banco(), "sha256": sha256_fichero(a.salida), "ejercicios": len(filas), "rechazados": fuera, "por_clase": {f"{t}/{v}": n[t, v] for t, v in clases}})
    print(len(filas), "ejercicios:", ", ".join(f"{t}/{v} {n[t, v]}" for t, v in clases), "; rechazados", fuera, "| sha256", sha256_fichero(a.salida))
    return 0


if __name__ == "__main__":
    sys.exit(main())
