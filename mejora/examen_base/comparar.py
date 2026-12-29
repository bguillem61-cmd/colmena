"""Junta los resultados y compara los modelos por parejas, siempre con las mismas preguntas.

  python -m examen_base.comparar r/*.jsonl --informe informe.md --json informe.json [--provisional "motivo"]
"""

from __future__ import annotations

import argparse
import json
import sys
from itertools import combinations
from pathlib import Path

from comun.estadistica import compuesta, holm, mcnemar, remuestreo, wilson
from comun.ficheros import guardar_json, guardar_texto

from .datos import PESOS

# Eco-CI atribuye 8,18 W a un ordenador compartido de GitHub de 4 núcleos a plena carga (EPYC 7763). Es un modelo, no un contador.
VATIOS_POR_NUCLEO = 8.18 / 4


def leer(rutas) -> dict[str, dict]:
    """Agrupa por modelo los trozos de un mismo examen y comprueba que son compatibles."""
    r: dict[str, dict] = {}
    for ruta in rutas:
        ls = [json.loads(l) for l in Path(ruta).read_text("utf-8").splitlines()]
        cab, filas = ls[0], [l for l in ls[1:] if "id" in l]
        m = r.setdefault(cab["nombre"], {"cab": cab, "filas": {}, "pies": []})
        if (cab["examen_sha256"], cab["modelo_sha256"]) != (m["cab"]["examen_sha256"], m["cab"]["modelo_sha256"]):
            raise SystemExit(f"{ruta}: no es del mismo examen o del mismo modelo que los demás trozos")
        for f in filas:
            if f["id"] in m["filas"]:
                raise SystemExit(f"{ruta}: pregunta repetida {f['id']}")
            m["filas"][f["id"]] = {**f, "procesador": cab["procesador"]}
        m["pies"] += [l for l in ls[1:] if "pie" in l]
    if len({m["cab"]["examen_sha256"] for m in r.values()}) > 1:
        raise SystemExit("los modelos no han hecho el mismo examen")
    return r


# Para cambiar el modelo de la red hay que cumplirlo TODO. Las condiciones sobre aciertos y coste se escribieron antes de
# ver ningún resultado. La de memoria era un tope fijo de 3,5 GB y se cambió después por uno relativo: el medidor cuenta
# dos veces la parte del modelo que el motor reordena, y hasta el modelo actual lo pasaba (4,2 GB).
CAMBIO = {"ganancia_minima": 0.03, "p_maxima": 0.01, "perdida_por_bloque": 0.03, "memoria_maxima": 1.15, "coste_maximo": 1.15}


def mismo_procesador(ms: dict[str, dict], ids) -> dict[str, dict[str, dict]]:
    """Rapidez de cada modelo en cada procesador en el que se han medido al menos dos.

    Los trozos de un examen repartido caen en ordenadores distintos: comparar segundos sin separar por procesador
    engaña. «segundos_por_acierto» es lo que costaría hacer TODO el examen en ese procesador, por pregunta acertada.
    """
    sumas: dict[tuple, list] = {}
    for n, m in ms.items():
        for f in m["filas"].values():
            a = sumas.setdefault((f["procesador"], n), [0, 0, 0, 0])
            for i, k in enumerate(("entrada", "ms_entrada", "salida", "ms_salida")):
                a[i] += f[k]
    r: dict[str, dict[str, dict]] = {}
    for (c, n), (e, me, s, msa) in sorted(sumas.items()):
        if min(e, me, s, msa) <= 0:
            continue
        fs = [ms[n]["filas"][i] for i in ids]
        total = sum(f["entrada"] for f in fs) * me / e + sum(f["salida"] for f in fs) * msa / s
        r.setdefault(c, {})[n] = {"lee": e * 1000 / me, "escribe": s * 1000 / msa, "segundos_por_acierto": total / 1000 / max(1, sum(f["bien"] for f in fs))}
    return {c: x for c, x in r.items() if len(x) > 1}


def decidir(inf: dict, actual: str) -> dict[str, dict]:
    """¿Hay motivo para cambiar el modelo actual por otro? Devuelve, por candidato, cada condición y si se cumple."""
    r, a = {}, inf["modelos"][actual]
    for x in inf["parejas"]:
        if actual not in (x["a"], x["b"]):
            continue
        n, sg = (x["b"], 1) if x["a"] == actual else (x["a"], -1)
        m = inf["modelos"][n]
        peor = {b: (v[1] if sg > 0 else -v[2]) for b, v in x["por_bloque"].items()}
        iguales = [v[n]["segundos_por_acierto"] / v[actual]["segundos_por_acierto"] for v in inf["mismo_procesador"].values() if n in v and actual in v]
        coste = sum(iguales) / len(iguales) if iguales else m["segundos_por_acierto"] / max(1e-9, a["segundos_por_acierto"])
        c = {"gana 3 puntos o más": sg * x["diferencia_compuesta"] >= CAMBIO["ganancia_minima"],
             "no es suerte (p de una cola < 0,01)": sg * (x["solo_b"] - x["solo_a"]) > 0 and x["p"] / 2 < CAMBIO["p_maxima"],
             "ningún bloque puede perder más de 3 puntos": min(peor.values()) >= -CAMBIO["perdida_por_bloque"],
             "usa como mucho un 15 % más de memoria": 0 < m["memoria_maxima"] <= CAMBIO["memoria_maxima"] * a["memoria_maxima"],
             "cada acierto cuesta como mucho un 15 % más": coste <= CAMBIO["coste_maximo"]}
        r[n] = {"cambiar": all(c.values()), "condiciones": c, "coste_relativo": coste, "peor_por_bloque": peor}
    return r


LIBRES = ("instrucciones", "problemas")  # bloques de respuesta larga, los únicos que pueden llegar al tope de fichas


def _cortada(f: dict) -> bool:
    return f["fin"] == "length" and f["bloque"] in LIBRES


def si_cortadas_fallan(ms: dict[str, dict]) -> dict[str, dict]:
    """Los mismos resultados contando como fallo toda respuesta que llegó al tope de fichas.

    El examen las corrige tal como quedaron, y a veces aciertan a medias escribir. Esta cuenta más dura dice si el
    resultado depende de eso.
    """
    return {n: {**m, "filas": {i: {**f, "bien": f["bien"] and not _cortada(f)} for i, f in m["filas"].items()}} for n, m in ms.items()}


def comparar(ms: dict[str, dict]) -> dict:
    comunes = set.intersection(*(set(m["filas"]) for m in ms.values()))
    ids = sorted(comunes)
    primero = next(iter(ms.values()))["filas"]
    bloques = sorted({primero[i]["bloque"] for i in ids})
    pesos = {b: PESOS[b] for b in bloques}
    inf = {"preguntas": len(ids), "bloques": {b: sum(primero[i]["bloque"] == b for i in ids) for b in bloques}, "modelos": {}, "parejas": [], "mismo_procesador": mismo_procesador(ms, ids)}
    for n, m in ms.items():
        fs = [m["filas"][i] for i in ids]
        por = {b: [f["bien"] for f in fs if f["bloque"] == b] for b in bloques}
        bien, sal, ms_s = sum(f["bien"] for f in fs), sum(f["salida"] for f in fs), sum(f["ms_salida"] for f in fs)
        ent, ms_e = sum(f["entrada"] for f in fs), sum(f["ms_entrada"] for f in fs)
        cpu = sum(f["cpu"] for f in fs) if all(f.get("cpu") is not None for f in fs) else None
        largas = [f for f in fs if f["salida"] > 8]
        inf["modelos"][n] = {
            "modelo_sha256": m["cab"]["modelo_sha256"], "aciertos": bien, "compuesta": compuesta(por, pesos),
            "por_bloque": {b: {"aciertos": sum(v), "de": len(v), "intervalo": wilson(sum(v), len(v))} for b, v in por.items()},
            "estricta": sum(f["estricta"] for f in fs), "cortadas": {b: [sum(_cortada(f) for f in fs if f["bloque"] == b), sum(_cortada(f) and f["bien"] for f in fs if f["bloque"] == b)]
                                                                         for b in bloques if b in LIBRES},
            "fichas_por_segundo": sum(f["salida"] for f in largas) * 1000 / max(1, sum(f["ms_salida"] for f in largas)) if largas else None,
            "lectura_por_segundo": ent * 1000 / max(1, ms_e), "segundos_por_acierto": sum(f["segundos"] for f in fs) / max(1, bien),
            "fichas_por_acierto": sal / max(1, bien), "segundos_cpu_por_acierto": cpu / max(1, bien) if cpu is not None else None,
            "julios_por_acierto_estimados": cpu * VATIOS_POR_NUCLEO / max(1, bien) if cpu is not None else None,
            "memoria_maxima": max((p["memoria_maxima"] for p in m["pies"]), default=0), "procesadores": sorted({f["procesador"] for f in m["filas"].values()}),
            "carga": [m["cab"]["carga_al_empezar"], *(p.get("carga_al_acabar") for p in m["pies"])]}
    ps = {}
    for a, b in combinations(ms, 2):
        fa, fb = [ms[a]["filas"][i]["bien"] for i in ids], [ms[b]["filas"][i]["bien"] for i in ids]
        sa, sb, p = mcnemar(fa, fb)
        dif = {bl: [float(ms[b]["filas"][i]["bien"]) - ms[a]["filas"][i]["bien"] for i in ids if primero[i]["bloque"] == bl] for bl in bloques}
        d, lo, hi = remuestreo(dif, pesos)
        ps[f"{a}|{b}"] = p
        inf["parejas"].append({"a": a, "b": b, "solo_a": sa, "solo_b": sb, "p": p, "diferencia_compuesta": d, "intervalo": [lo, hi],
                               "por_bloque": {bl: list(remuestreo({bl: v}, pesos)) for bl, v in dif.items()}})
    for x, p in zip(inf["parejas"], holm(ps).values() if len(ps) == 1 else [holm(ps)[f"{x['a']}|{x['b']}"] for x in inf["parejas"]]):
        x["p_holm"] = p
    return inf


def _pc(x: float) -> str:
    return f"{100 * x:.1f}".replace(".", ",") + " %"


def _n(x, d=1) -> str:
    return "—" if x is None else f"{x:.{d}f}".replace(".", ",")


def _p(x: float) -> str:
    return "menos de 0,001" if x < 0.001 else _n(x, 3)


def informe(inf: dict, provisional: str, actual="", duro: dict | None = None) -> str:
    """«duro» es la misma comparación con las respuestas cortadas como fallos (si_cortadas_fallan)."""
    ms = inf["modelos"]
    ls = ["# Examen de modelos base en español", ""]
    if provisional:
        ls += [f"> **RESULTADO PROVISIONAL.** {provisional}", ""]
    ls += [f"{inf['preguntas']} preguntas iguales para todos: " + ", ".join(f"{b} {n}" for b, n in inf["bloques"].items()) + ".",
           "Sin pensar en voz alta, temperatura 0, misma pregunta y mismo motor (llama.cpp b13368).", "",
           "| Modelo | Nota compuesta | " + " | ".join(b.capitalize() for b in inf["bloques"]) + " |", "|---" * (2 + len(inf["bloques"])) + "|"]
    orden = sorted(ms, key=lambda n: -ms[n]["compuesta"])
    for n in orden:
        m = ms[n]
        ls.append(f"| {n} | {_pc(m['compuesta'])} | " + " | ".join(
            f"{v['aciertos']}/{v['de']} ({_pc(v['intervalo'][0])} a {_pc(v['intervalo'][1])})" for v in m["por_bloque"].values()) + " |")
    ls += ["", "Entre paréntesis, el margen del 95 %.", "", "## ¿Hay diferencia?", "",
           "| Comparación | Solo acierta el primero | Solo acierta el segundo | p exacta (corregida) | Diferencia compuesta, segundo menos primero (95 %) |", "|---|---|---|---|---|"]
    for x in inf["parejas"]:
        ls.append(f"| {x['a']} y {x['b']} | {x['solo_a']} | {x['solo_b']} | {_p(x['p'])} ({_p(x['p_holm'])}) | {_n(100 * x['diferencia_compuesta'])} puntos ({_n(100 * x['intervalo'][0])} a {_n(100 * x['intervalo'][1])}) |")
    if actual in ms and len(ms) > 1:
        ls += ["", f"## ¿Hay que cambiar el modelo actual ({actual})?", "", "Para cambiar hay que cumplir todas las condiciones.", ""]
        for n, x in decidir(inf, actual).items():
            ls.append(f"- **{n}: {'sí' if x['cambiar'] else 'no'}.** " + "; ".join(f"{k}: {'sí' if v else 'no'}" for k, v in x["condiciones"].items())
                      + f". Cada acierto cuesta {_n(x['coste_relativo'], 2)} veces lo que en el actual.")
    if duro and any(n for m in ms.values() for n, _ in m["cortadas"].values()):
        ls += ["", "## Respuestas cortadas", "", "Al llegar al tope de fichas, la respuesta se corta y se corrige tal como quedó. Aquí se ve cuántas fueron y qué nota saldría si contaran como fallos.", "",
               "| Modelo | " + " | ".join(f"{b.capitalize()}: cortadas | Dadas por buenas" for b in ms[orden[0]]["cortadas"]) + " | Nota compuesta si fueran fallos |",
               "|---" * (2 + 2 * len(ms[orden[0]]["cortadas"])) + "|"]
        ls += [f"| {n} | " + " | ".join(f"{c} de {ms[n]['por_bloque'][b]['de']} | {ok}" for b, (c, ok) in ms[n]["cortadas"].items()) + f" | {_pc(duro['modelos'][n]['compuesta'])} |" for n in orden]
        ls += ["", "Con esa cuenta más dura: " + "; ".join(f"{x['a']} y {x['b']}, {_n(100 * x['diferencia_compuesta'])} puntos ({_n(100 * x['intervalo'][0])} a {_n(100 * x['intervalo'][1])})" for x in duro["parejas"]) + "."]
        if actual in ms and len(ms) > 1:
            antes, ahora = decidir(inf, actual), decidir(duro, actual)
            otras = [n for n in antes if antes[n]["cambiar"] != ahora[n]["cambiar"]]
            ls[-1] += " La decisión de la regla " + (f"cambia para {', '.join(otras)}." if otras else "es la misma.")
    ls += ["", "Una p corregida menor de 0,05 indica diferencia. Con pocas preguntas, no encontrarla no significa que sean iguales.", "", "## Rapidez y energía", "",
           "| Modelo | Fichas por segundo al escribir | Al leer | Segundos por acierto | Fichas por acierto | Segundos de procesador por acierto | Julios por acierto (estimación) | Memoria máxima |", "|---" * 8 + "|"]
    for n in orden:
        m = ms[n]
        ls.append(f"| {n} | {_n(m['fichas_por_segundo'])} | {_n(m['lectura_por_segundo'])} | {_n(m['segundos_por_acierto'])} | {_n(m['fichas_por_acierto'])} | "
                  f"{_n(m['segundos_cpu_por_acierto'])} | {_n(m['julios_por_acierto_estimados'], 0)} | {_n(m['memoria_maxima'] / 1e9, 2)} GB |")
    if inf["mismo_procesador"]:
        ls += ["", "Los trozos del examen cayeron en procesadores distintos. En el mismo procesador, la comparación es esta:", "",
               "| Procesador | Modelo | Lee (fichas por segundo) | Escribe | Segundos por acierto |", "|---|---|---|---|---|"]
        ls += [f"| {c} | {n} | {_n(v['lee'])} | {_n(v['escribe'])} | {_n(v['segundos_por_acierto'])} |" for c, x in inf["mismo_procesador"].items() for n, v in x.items()]
    ls += ["", f"Los julios son una estimación: segundos de procesador por {_n(VATIOS_POR_NUCLEO, 2)} W por núcleo (modelo de Eco-CI), no una medida con contador.", ""]
    return "\n".join(ls)


def main(args=None) -> int:
    p = argparse.ArgumentParser(prog="python -m examen_base.comparar")
    p.add_argument("ficheros", nargs="+")
    p.add_argument("--informe")
    p.add_argument("--json")
    p.add_argument("--actual", default="gemma-4-e2b", help="modelo que usa hoy la red")
    p.add_argument("--provisional", default="", help="motivo por el que el resultado es provisional")
    a = p.parse_args(args)
    ms = leer(a.ficheros)
    inf, duro = comparar(ms), comparar(si_cortadas_fallan(ms))
    t = informe(inf, a.provisional, a.actual, duro)
    if a.json:
        guardar_json(a.json, {**inf, "provisional": a.provisional, "decision": decidir(inf, a.actual) if a.actual in inf["modelos"] else {},
                              "si_cortadas_fallan": {"modelos": {n: {k: m[k] for k in ("aciertos", "compuesta", "por_bloque")} for n, m in duro["modelos"].items()},
                                                     "parejas": duro["parejas"], "decision": decidir(duro, a.actual) if a.actual in duro["modelos"] else {}}})
    if a.informe:
        guardar_texto(a.informe, t)
    print(t)
    return 0


if __name__ == "__main__":
    sys.exit(main())
