"""Prepara la carpeta de un ciclo y resume lo que sale de cada trabajo.

    python -m entrenar.ciclo pruebas  --ciclo C --manifiesto M --banco B --referencia R    ficheros del trabajo 0
    python -m entrenar.ciclo congelar --ciclo C --manifiesto M --banco B --recuerdo R --tasas T --ronda N    entrada del trabajo 1
    python -m entrenar.ciclo tasas    --base BASE --manifiesto M --banco B --intentos I --salida S  aciertos por familia
    python -m entrenar.ciclo decidir  --ciclo C                 qué dice el trabajo 0: si se puede seguir, con qué y cuánto cuesta
    python -m entrenar.ciclo iguales  A B                       ¿han salido idénticas dos ejecuciones? Si no, ¿desde qué paso?
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import sys
import time
from collections import defaultdict
from pathlib import Path

from . import comprobar as cb
from . import filtro
from . import formatos as fo
from .plantilla import Fichero, leer_manifiesto

APRENDIBLE = (0.15, 0.75)  # una familia sirve si el modelo original acierta entre el 15 y el 75 %
CUANTOS, INTENTOS, RECUERDO, INTENTOS_RECUERDO = 2400, 8, 600, 4  # ejercicios del ciclo y respuestas a cada uno


def _sorteo(etiqueta: str, e: str) -> bytes:
    return hashlib.sha256(f"rv1/mejora/{etiqueta}|{e}".encode()).digest()


def _nivel(e: dict):
    return str((e.get("parametros") or {}).get("nivel", e.get("nivel", "")))


def muestra_por_familia(banco: dict, cuantos: int) -> list[dict]:
    """Los mismos ejercicios de cada familia y nivel en cualquier ordenador."""
    g = defaultdict(list)
    for e in banco.values():
        g[e["familia"], _nivel(e)].append(e)
    return [e for k in sorted(g) for e in sorted(g[k], key=lambda e: _sorteo("muestra", e["id"]))[:cuantos]]


def pruebas(a) -> None:
    """Ficheros del trabajo 0. El azar es conocido, así que nada de esto se usa nunca para entrenar de verdad."""
    c, banco = Path(a.ciclo), fo.leer_banco(a.banco)
    ref = list(fo.leer_jsonl(a.referencia))
    fo.guardar(c / "manifiesto.json", Path(a.manifiesto).read_text(encoding="utf-8"))
    fo.guardar(c / "referencia.jsonl", Path(a.referencia).read_text(encoding="utf-8"))
    fo.guardar_json(c / "turnos-prueba.json", {str(cb.TURNO): cb.AZAR.hex()})
    muestra = muestra_por_familia(banco, a.por_familia)
    ids = {f["e"] for f in ref} | {e["id"] for e in muestra}
    fo.guardar_jsonl(c / "banco-tasas.jsonl", muestra)
    fo.guardar_jsonl(c / "banco-referencia.jsonl", [banco[e] for e in sorted(ids)])
    comunes = filtro.palabras_comunes(e["enunciado"] for e in banco.values())
    corregibles = [e["id"] for e in muestra if e["corrector"] != "recuerdo" and not filtro.motivo(e, comunes)]
    fo.guardar_jsonl(c / "lista-prueba.jsonl", [{"e": e} for e in sorted(corregibles, key=lambda e: _sorteo("velocidad", e))[:80]])
    fo.guardar_jsonl(c / "prueba-50.jsonl", [{"e": f["e"], "t": [cb.TURNO, fo.CERO, 0], "a": 0, "x": f["x"], "y": f["y"], "fin": f["final"] == "eog",
                                              "tipo": "prueba"} for f in ref if f["y"]])
    print(f"{len(muestra)} ejercicios para medir aciertos, {len(ref)} respuestas de referencia")


def repartir(banco: dict, tasas: list[dict], cuantos: int) -> list[dict]:
    """Ejercicios del ciclo: solo de familias (y niveles) que el modelo acierta entre el 15 y el 75 %, a partes iguales."""
    sirven, g = {(t["familia"], t["nivel"]) for t in tasas if t.get("sirve") and t["familia"] != "TODAS"}, defaultdict(list)
    comunes = filtro.palabras_comunes(e["enunciado"] for e in banco.values())
    for e in banco.values():
        if (e["familia"], _nivel(e)) in sirven and not filtro.motivo(e, comunes):
            g[e["familia"], _nivel(e)].append(e)
    turnos = [(i, k, e) for k in g for i, e in enumerate(sorted(g[k], key=lambda e: _sorteo("banco", e["id"])))]
    return sorted((e for *_, e in sorted(turnos, key=lambda t: t[:2])[:cuantos]), key=lambda e: e["id"])


def congelar(a) -> None:
    """Entrada del trabajo 1. Escribe los resúmenes ANTES de que salga la ronda de drand, para publicarlos, y luego la espera."""
    from comun import azar_publico

    if azar_publico.instante(a.ronda) < time.time() + 30 and not a.ensayo:
        raise SystemExit("esa ronda ya ha salido o está a punto: elige una posterior, para que dé tiempo a publicar los resúmenes")
    c, banco = Path(a.ciclo), fo.leer_banco(a.banco)
    elegidos = repartir(banco, list(fo.leer_jsonl(a.tasas)), a.cuantos) if a.tasas else sorted(banco.values(), key=lambda e: e["id"])
    fo.guardar(c / "manifiesto.json", Path(a.manifiesto).read_text(encoding="utf-8"))
    fo.guardar_jsonl(c / "banco.jsonl", elegidos)
    fo.guardar_jsonl(c / "recuerdo.jsonl", fo.leer_jsonl(a.recuerdo))
    todos = fo.leer_banco([c / "banco.jsonl", c / "recuerdo.jsonl"])
    fo.guardar(c / "asignadas.jsonl", "".join(fo.linea({"e": e, "t": [a.ronda, fo.CERO, 0]}) + "\n" for e in sorted(todos)))
    print(f"{len(elegidos)} ejercicios de {len({e['familia'] for e in elegidos})} familias. Para publicar antes de la ronda {a.ronda}:")
    print(json.dumps({n: fo.sha_fichero(c / n) for n in ("manifiesto.json", "banco.jsonl", "recuerdo.jsonl")}, indent=1), flush=True)
    azar, _ = azar_publico.pedir_ronda(a.ronda, esperar=True)
    fo.guardar_json(c / "turnos.json", {str(a.ronda): azar.hex()})
    aj = json.loads((c / "ciclo.json").read_text()) if (c / "ciclo.json").exists() else {}
    fo.guardar_json(c / "ciclo.json", aj | {"turno": a.ronda})
    print(f"azar de la ronda {a.ronda}: {azar.hex()}")


def tasas(a) -> None:
    """Aciertos del modelo por familia y nivel, y cuántas respuestas se cortan, se repiten o cambian de idioma."""
    from .grpo import CORRECTOR, cargar_corrector

    (_, sha), banco, texto = leer_manifiesto(a.manifiesto), fo.leer_banco(a.banco), Fichero(a.base).texto
    corregir, g = cargar_corrector(a.corrector or CORRECTOR), defaultdict(lambda: defaultdict(int))
    for (e, _), ys in fo.leer_intentos(a.intentos, sha).items():
        ej = banco[e]
        for y in ys:
            n = corregir(ej, texto(y["f"])) if ej["corrector"] != "recuerdo" else None
            for k in ((ej["familia"], _nivel(ej)), ("TODAS", "")):
                x = g[k]
                x["respuestas"] += 1
                x["fichas"] += len(y["f"])
                x["cortadas"] += y["x"] == "largo"
                x["bucles"] += y["x"] == "bucle"
                if n is not None:
                    x["corregidas"] += 1
                    x["bien"] += bool(n.robusta and n.limpia and y["x"] == "eog")
                    x["estrictas"] += bool(n.estricta and n.limpia and y["x"] == "eog")
                    x["otro_idioma"] += not n.limpia
    filas = []
    for (f, nivel), x in sorted(g.items()):
        r = {"familia": f, "nivel": nivel, **x}
        if x["corregidas"]:
            r["tasa"] = round(x["bien"] / x["corregidas"], 4)
            r["sirve"] = APRENDIBLE[0] <= r["tasa"] <= APRENDIBLE[1]
        filas.append(r)
    fo.guardar_jsonl(a.salida, filas)
    for r in filas:
        print(f"{r['familia'][:40]:40} {r['nivel']:3} {r.get('tasa', ''):6} n={r['respuestas']} cortadas={r['cortadas']} bucles={r['bucles']} "
              f"otro idioma={r.get('otro_idioma', 0)} {'sirve' if r.get('sirve') else ''}")


MINUTOS_MAXIMOS, MARGEN, ARRANQUE = 110, 1.3, 5  # ARRANQUE: minutos para instalar y preparar los pesos


def decidir(a) -> int:
    """Lee la salida del trabajo 0: dice si se puede seguir, cuánto costará lo que falta, y apunta los límites de tiempo en ciclo.json."""
    from .alquilar import IMAGEN_CUDA12, MAXIMO_USD, OTROS_SABORES, Ciclo

    ci = Ciclo(a.ciclo, "sin-organizacion")
    d = ci.dir / "salida" / ci.nombre / "trabajo0"
    comp, mal = json.loads((d / "comprobacion.json").read_text()), []
    for k in comp["mal"]:
        mal.append(f"no pasa la comprobación «{k}»: {comp[k]}")
    if "controlador" in comp["mal"]:
        mal.append(f"el controlador es viejo para CUDA 13: pon en ciclo.json \"imagen\": \"{IMAGEN_CUDA12}\"")
    if iguales(argparse.Namespace(uno=d / "cincuenta-1", otro=d / "cincuenta-2")):
        mal.append("50 pasos en dos máquinas no dan los mismos bits: así ningún añadido se puede ofrecer")
    g, ps, aj = json.loads((d / "grpo-5" / "resultado.json").read_text()), list(fo.leer_jsonl(d / "grpo-5" / "pasos.jsonl")), ci.ajustes
    ta = [json.loads(f.read_text()) for f in sorted((d / "tasas").glob("resumen-*.json"))]
    pasos, escribir = aj["pasos_grpo"], sum(p["segundos_escribir"] for p in ps) / len(ps)
    # En la prueba hay grupos que no enseñan nada; en el ciclo se eligen los que sí. Se cuenta como si sirvieran todos.
    por_ficha, largo = sum(p["segundos_aprender"] for p in ps) / max(1, sum(p["posiciones"] for p in ps)), sum(p["fichas_media"] for p in ps) / len(ps)
    aprender = por_ficha * g["ajustes"]["ejercicios"] * g["ajustes"]["respuestas"] * largo
    respuestas, maquinas = CUANTOS * INTENTOS + RECUERDO * INTENTOS_RECUERDO, aj["maquinas_intentos"]
    al_escribir = sum(x["segundos_ahora"] for x in ta) / max(1, sum(x["fichas_ahora"] for x in ta))  # segundos por ficha con la tarjeta llena
    m = {"grpo": ARRANQUE + pasos * (escribir + aprender) / 60,
         # Repasar una ficha es leerla una vez, y aprenderla la lee cuatro: se cuenta la mitad para no quedarse corto.
         "intentos": ARRANQUE + respuestas * largo * (al_escribir + por_ficha / 2) / 60 / maquinas,
         "control": ARRANQUE + RECUERDO * 5 * largo * por_ficha / 60}
    print(f"En {g['maquina'].get('tarjeta')}, un paso: escribir {escribir:.1f} s y aprender {aprender:.1f} s. Minutos: {', '.join(f'{k} {v:.0f}' for k, v in m.items())}.")
    if m["grpo"] > MINUTOS_MAXIMOS:
        mal.append(f"tarda demasiado: usa otra máquina (--sabor {OTROS_SABORES[0]}) en las dos ejecuciones y repite el trabajo 0 y el 0b con ella")
    usd = next((t["minuto_usd"] for t in reversed(ci.estado["trabajos"]) if t["trabajo"] == "0"), None)
    if usd:
        cuesta = lambda n: ci.comprometido() + usd * (maquinas * m["intentos"] + 2 * (ARRANQUE + n * (escribir + aprender) / 60) + m["control"] + aj["minutos_examen"])
        print(f"Previsión: {ci.comprometido():.2f} USD hasta ahora y {cuesta(pasos):.2f} al acabar, con el examen a tiempo completo. Tope: {ci.tope:.0f}.")
        if cuesta(pasos) > ci.tope:
            caben = max(0, int((ci.tope - cuesta(0)) / (usd * (escribir + aprender) / 30)))
            mal.append(f"no cabe en el tope: con \"pasos_grpo\": {caben} en ciclo.json, sí; o se sube con --subir-tope, hasta {MAXIMO_USD:.0f}")
    limites = {f"minutos_{k}": min(MINUTOS_MAXIMOS + 10, math.ceil(v * MARGEN) + 5) for k, v in m.items()}
    f = ci.dir / "ciclo.json"
    fo.guardar_json(f, (json.loads(f.read_text()) if f.exists() else {}) | limites)
    print("\n".join(f"- {x}" for x in mal) or "Todo bien: se puede seguir.")
    return int(bool(mal))


def iguales(a) -> int:
    x, y = ({"r": json.loads((Path(c) / "resultado.json").read_text()), "p": list(fo.leer_jsonl(Path(c) / "pasos.jsonl"))} for c in (a.uno, a.otro))
    if x["r"]["ajustes"] != y["r"]["ajustes"]:
        print("No se pueden comparar: no se lanzaron con los mismos ajustes.")
        return 2
    if x["r"]["sha256_anadido"] == y["r"]["sha256_anadido"] and x["r"]["cadena"] == y["r"]["cadena"]:
        print("IDÉNTICAS", x["r"]["sha256_anadido"])
        return 0
    n = next((i for i, (p, q) in enumerate(zip(x["p"], y["p"]), 1) if p["cadena"] != q["cadena"]), None)
    print(f"DISTINTAS. Se separan en el paso {n or 'inicial'}.")
    for k in ("maquina",):
        d = {i: (x["r"][k].get(i), y["r"][k].get(i)) for i in x["r"][k] if x["r"][k].get(i) != y["r"][k].get(i)}
        print("Diferencias entre máquinas:", d or "ninguna apuntada")
    return 1


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    s = p.add_subparsers(dest="que", required=True)
    q = s.add_parser("pruebas")
    for x in ("--ciclo", "--manifiesto", "--referencia"):
        q.add_argument(x, required=True)
    q.add_argument("--banco", nargs="+", required=True)
    q.add_argument("--por-familia", type=int, default=6)
    q.set_defaults(f=pruebas)
    q = s.add_parser("congelar")
    for x in ("--ciclo", "--manifiesto", "--banco", "--recuerdo"):
        q.add_argument(x, required=True)
    q.add_argument("--ronda", type=int, required=True)
    q.add_argument("--tasas", help="lo que escribió «tasas»: quedarse solo con las familias que sirven")
    q.add_argument("--cuantos", type=int, default=CUANTOS)
    q.add_argument("--ensayo", action="store_true", help="aceptar una ronda pasada; lo que salga no vale para un ciclo de verdad")
    q.set_defaults(f=congelar)
    q = s.add_parser("tasas")
    for x in ("--base", "--manifiesto", "--salida"):
        q.add_argument(x, required=True)
    q.add_argument("--banco", nargs="+", required=True)
    q.add_argument("--intentos", nargs="+", required=True)
    q.add_argument("--corrector")
    q.set_defaults(f=tasas)
    q = s.add_parser("decidir")
    q.add_argument("--ciclo", required=True)
    q.set_defaults(f=decidir)
    q = s.add_parser("iguales")
    q.add_argument("uno")
    q.add_argument("otro")
    q.set_defaults(f=iguales)
    a = p.parse_args()
    return a.f(a) or 0


if __name__ == "__main__":
    sys.exit(main())
