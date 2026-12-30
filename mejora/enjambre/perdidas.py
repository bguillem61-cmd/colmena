"""Qué hizo cada equipo en cada carrera y en qué se fue el resto del tiempo, sacado de los registros de las máquinas. Solo biblioteca estándar.

    python -m enjambre.perdidas REGISTROS [--una red1-1,red1-2,red1-3] [--salida F.json] [--notas CARPETA]

REGISTROS es una carpeta con uno o varios ficheros por máquina, NOMBRE=LOQUESEA.txt: da igual que se repitan renglones o que estén cortados.
Hace falta el registro porque las máquinas que solo ayudan se borran al acabar y no dejan nada más.

Con «--una», las carreras de un solo equipo con las que comparar, dice por qué una red de N hace menos que N veces una de esas:
- máquinas: sus equipos calculan más despacio, o más deprisa, que los de esas carreras;
- bajar: la tarjeta espera a que lleguen los cambios del añadido;
- perdidos: aportes que no se aceptan, porque llegan tarde o estropeados;
- lo demás: repasar a otros, empezar, y el rato del final en el que ya no da tiempo a otra vuelta.

Con «--notas», la carpeta que lee abierto.decidir, dice además cuánto mejora cada red por hora de tarjeta y por cada mil ejercicios.
"""

from __future__ import annotations

import argparse
import json
import re
from pathlib import Path

VUELTA = re.compile(r"\[\s*(\d+) s\] paso (\d+): (\d+) ejercicios, (\d+) útiles, aciertos ([\d.]+); escribir ([\d.]+) s \((\d+) fichas/s\), aprender ([\d.]+) s \((\d+) fichas/s\), "
                    r"bajar ([\d.]+) s, subir ([\d.]+) MB \((\d+) s hasta ahora\)")
PASO = re.compile(r"paso (\d+): (\d+) ejercicios de (\d+) equipos en (\d+) s, aciertos ([\d.]+), k ([\d.]+)")
PERDIDO = re.compile(r"\[\s*(\d+) s\] aporte perdido \((\d+): (.*)")
POR = {"401": "llegó estropeado", "409": "llegó tarde", "410": "la carrera ya era otra"}


def leer(carpeta: Path) -> dict[str, dict]:
    """{carrera: {"pasos": {n: …}, "equipos": {nombre: {"vueltas": …, "perdidos": …, "fin": …}}}}"""
    r: dict[str, dict] = {}
    for f in sorted(carpeta.glob("*.txt")):
        quien, ahora, antes = f.name.split("=")[0].removesuffix(".txt"), None, None
        for l in f.read_text(encoding="utf-8", errors="replace").splitlines():
            if m := re.match(r"(?:CARRERA|AYUDA EN) ([\w-]+),", l):
                ahora, antes = r.setdefault(m[1], {"pasos": {}, "equipos": {}}), None
            if ahora is None:
                continue  # el registro empieza a medias: esto estará en uno anterior
            if m := PASO.match(l):
                ahora["pasos"][int(m[1])] = {"ejercicios": int(m[2]), "equipos": int(m[3]), "segundos": int(m[4]), "aciertos": float(m[5]), "k": float(m[6])}
            e = lambda: ahora["equipos"].setdefault(quien, {"vueltas": {}, "perdidos": {}, "fin": None})
            if m := VUELTA.match(l):
                x = [float(y) for y in m.groups()]
                antes = int(x[0])
                e()["vueltas"][antes] = {"ejercicios": int(x[2]), "utiles": int(x[3]), "escribir": x[5], "escritas": round(x[5] * x[6]), "aprender": x[7], "aprendidas": round(x[7] * x[8]), "bajar": x[9], "subir": x[11]}
            elif (m := PERDIDO.match(l)) and antes is not None:
                e()["perdidos"][int(m[1])] = {"por": POR.get(m[2], m[3][:80]), "ejercicios": e()["vueltas"][antes]["ejercicios"]}
            elif m := re.match(r"\[\s*\d+ s\] fin: (\{.*\})", l):
                e()["fin"] = json.loads(m[1])
    return {n: x for n, x in r.items() if x["equipos"] or x["pasos"]}


def contar(x: dict) -> dict:
    """Las cuentas de una carrera."""
    segundos, eq = sum(p["segundos"] for p in x["pasos"].values()), {}
    for n, e in sorted(x["equipos"].items()):
        vs, suma = e["vueltas"].values(), lambda c: sum(v[c] for v in e["vueltas"].values())
        por: dict[str, list[int]] = {}
        for p in e["perdidos"].values():
            c = por.setdefault(p["por"], [0, 0])
            c[0], c[1] = c[0] + 1, c[1] + p["ejercicios"]
        calcula = suma("escribir") + suma("aprender")
        eq[n] = {"vueltas": len(vs), "ejercicios": suma("ejercicios"), "escritas": suma("escritas"), "aprendidas": suma("aprendidas"), "segundos_escribiendo": round(suma("escribir")),
                 "segundos_aprendiendo": round(suma("aprender")), "segundos_esperando_lo_que_baja": round(suma("bajar"), 1), "segundos_subiendo": (e["fin"] or {}).get("segundos_subiendo", max((v["subir"] for v in vs), default=0)),
                 "repasos": (e["fin"] or {}).get("repasos"), "perdidos": {k: {"aportes": a, "ejercicios": b} for k, (a, b) in sorted(por.items())}, "por_minuto_calculando": round(60 * suma("ejercicios") / calcula, 1) if calcula else 0}
    hechos, vale = sum(e["ejercicios"] for e in eq.values()), sum(p["ejercicios"] for p in x["pasos"].values())
    return {"minutos": round(segundos / 60, 1), "hechos": hechos, "aceptados": vale, "por_minuto": round(60 * vale / segundos, 1) if segundos else 0, "equipos": eq}


def repartir(c: dict, una: float) -> dict:
    """De N veces lo que hace un equipo solo a lo que ha hecho la red, en ejercicios. `una`: ejercicios por minuto de cálculo de los de un solo equipo."""
    n, t = len(c["equipos"]), c["minutos"]
    maquinas = sum(e["por_minuto_calculando"] - una for e in c["equipos"].values()) * t
    bajar = -sum(e["por_minuto_calculando"] * e["segundos_esperando_lo_que_baja"] / 60 for e in c["equipos"].values())
    perdidos = -sum(p["ejercicios"] for e in c["equipos"].values() for p in e["perdidos"].values())
    r = {"si fuera N veces una sola": n * una * t, "por las máquinas": maquinas, "por esperar lo que baja": bajar, "por aportes perdidos": perdidos}
    r["por lo demás"] = c["aceptados"] - sum(r.values())
    return {k: round(v) for k, v in r.items()} | {"aceptados": c["aceptados"]}


def rendimiento(cs: dict, notas: dict) -> list[list]:
    """notas: {(versión, examen): puntos sobre 100}, como las saca abierto.decidir. La repetición R de cada red se examina con el examen R + 3."""
    filas = []
    for v in ("red1", "red2", "red4", "sola"):
        x = [(cs[n], float(notas[v, k] - notas["base", k])) for k in range(4, 10) if (n := f"{v}-{k - 3}") in cs and (v, k) in notas and ("base", k) in notas]
        if x:
            horas, ejs, mejora = (sum(y) / len(x) for y in zip(*((len(c["equipos"]) * c["minutos"] / 60, c["aceptados"], m) for c, m in x)))
            filas.append([v, len(x), round(horas, 2), round(ejs), f"{mejora:.1f}", f"{mejora / horas:.1f}", f"{1000 * mejora / ejs:.1f}"])
    return filas


def tabla(cabeza: list[str], filas: list[list]) -> str:
    return "\n".join(["| " + " | ".join(cabeza) + " |", "|" + "---|" * len(cabeza), *("| " + " | ".join(map(str, f)) + " |" for f in filas), ""])


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("registros", type=Path)
    p.add_argument("--una", default="", help="carreras de un solo equipo con las que comparar, separadas por comas")
    p.add_argument("--salida", type=Path)
    p.add_argument("--notas", type=Path)
    a = p.parse_args()
    cs = {n: contar(x) for n, x in leer(a.registros).items()}
    miles = lambda n: f"{n:,}".replace(",", ".")
    print(tabla(["Carrera", "Equipo", "Vueltas", "Ejercicios", "Fichas escritas", "Por minuto calculando", "Escribir (s)", "Aprender (s)", "Esperar lo que baja (s)", "Subir (s)", "Perdidos"], [
        [n, q, e["vueltas"], e["ejercicios"], miles(e["escritas"]), e["por_minuto_calculando"], e["segundos_escribiendo"], e["segundos_aprendiendo"], e["segundos_esperando_lo_que_baja"], e["segundos_subiendo"],
         "; ".join(f"{x['aportes']} ({x['ejercicios']} ejercicios): {k}" for k, x in e["perdidos"].items()) or "0"] for n, c in cs.items() for q, e in c["equipos"].items()]))
    print(tabla(["Carrera", "Minutos", "Ejercicios hechos", "Aceptados", "Aceptados por minuto"], [[n, c["minutos"], c["hechos"], c["aceptados"], c["por_minuto"]] for n, c in cs.items()]))
    unas = [e["por_minuto_calculando"] for n in filter(None, a.una.split(",")) for e in cs.get(n, {"equipos": {}})["equipos"].values()]
    if unas:
        una = sum(unas) / len(unas)
        for n, c in cs.items():
            c["reparto"] = repartir(c, una)
        print(tabla(["Carrera", *next(iter(cs.values()))["reparto"]], [[n, *c["reparto"].values()] for n, c in cs.items()]))
    if a.notas:
        from abierto import decidir
        filas = rendimiento(cs, {q: x["P"] for q, x in decidir.leer(a.notas)["notas"].items()})
        print(tabla(["Red", "Veces", "Horas de tarjeta", "Ejercicios aprovechados", "Mejora, en puntos", "Por hora de tarjeta", "Por cada mil ejercicios"], filas))
    if a.salida:
        a.salida.write_text(json.dumps(cs, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
