"""Lo que pasó en una carrera, contado a partir de sus ficheros: si se paró, quién entró y salió, qué se perdió y si las cuentas cuadran.

    python -m enjambre.hechos CARPETA [--mentiroso NOMBRE] [--marca respuestas.jsonl]        escribe CARPETA/hechos.json

Las cuentas de cada equipo se vuelven a hacer sumando los aportes guardados uno a uno, sin fiarse de lo que apuntó la mesa. A quien se
echa por mentir no se le cuenta nada, tampoco lo de antes de descubrirlo. Solo biblioteca estándar.
"""

from __future__ import annotations

import argparse
import json
from collections import Counter
from pathlib import Path


def juntar(d: Path) -> None:
    """Las respuestas de un examen en sus ficheros finales, por si la máquina se apagó justo antes de juntar los lotes. Si ya están, no hace nada."""
    if (d / "respuestas.jsonl").exists() or not (lotes := sorted(d.glob("lote-*.jsonl"))):
        return
    todas = sorted((x for f in lotes for x in leer(f)), key=lambda x: (x["q"], x["a"]))
    for n, filas in (("respuestas", [x for x in todas if not x["a"]]), ("votos", [x for x in todas if x["a"]])):
        if filas:
            (d / f"{n}.jsonl").write_text("".join(json.dumps(x, ensure_ascii=False) + "\n" for x in filas), encoding="utf-8")


def leer(f: Path) -> list[dict]:
    return [json.loads(l) for l in f.read_text(encoding="utf-8").splitlines()] if f.exists() else []


def cuentas(carpeta: Path) -> dict:
    """{equipo: {aportes, ejercicios, escritas}} sumando los aportes guardados."""
    r: dict = {}
    for f in sorted((carpeta / "respuestas").glob("*.json")):
        x = json.loads(f.read_text(encoding="utf-8"))
        q = r.setdefault(x["equipo"], Counter())
        q.update(aportes=1, ejercicios=len(x["huecos"]), escritas=x["escritas"])
    return {n: dict(c) for n, c in sorted(r.items())}


def hechos(carpeta, mentiroso="", marca=()) -> dict:
    c = Path(carpeta)
    d, s, estado, ajustes = leer(c / "diario.jsonl"), leer(c / "sucesos.jsonl"), json.loads((c / "estado.json").read_text()), json.loads((c / "mesa.json").read_text())["ajustes"]
    aportes, listos = [x for x in s if x["que"] == "aporte"], {}
    for x in s:
        if x["que"] == "listo":
            listos.setdefault(x["equipo"], x)
    empieza = next((x["hora"] for x in s if x["que"] == "empieza"), 0.0)
    horas = [empieza, *(x["hora"] for x in aportes)]
    mitad = {n: x for n, x in listos.items() if x["hora"] > empieza + 60}
    primero = {n: next((y["hora"] for y in aportes if y["equipo"] == n and y["hora"] >= x["hora"]), None) for n, x in mitad.items()}
    dados, hechas = Counter(x["equipo"] for x in leer(c / "repartos.jsonl")), Counter(x["equipo"] for x in s if x["que"] in ("aporte", "tarde"))
    caidos = {x["equipo"] for x in s if x["que"] == "callado"} - {x["equipo"] for x in s if x["que"] in ("vuelve", "adios")}
    finales = {x["equipo"]: x.get("huella") for x in s if x["que"] == "adios"}
    ultima = d[-1]["huella"] if d else ""
    suyas, echados = cuentas(c), {n for n, q in estado["equipos"].items() if q["fuera"]}
    apuntadas = {n: {"aportes": q["aportes"], "ejercicios": q["huecos"], "escritas": q["fichas"]} for n, q in sorted(estado["equipos"].items()) if q["aportes"]}
    r = {
        "pasos": len(d), "minutos": round(sum(x["segundos"] for x in d) / 60, 2), "ejercicios": sum(x["ejercicios"] for x in d), "escritas": sum(x["escritas"] for x in d),
        "fichas_por_segundo": round(sum(x["escritas"] for x in d) / max(1.0, sum(x["segundos"] for x in d))), "huella": ultima,
        "paro_max_minutos": round(max((b - a for a, b in zip(horas, horas[1:])), default=0.0) / 60, 2),
        "entran_a_mitad": {n: {"aporta_en_minutos": round((primero[n] - x["hora"]) / 60, 2) if primero[n] else None, "reloj": x["reloj"]} for n, x in mitad.items()},
        "caidos": sorted(caidos), "trozos_perdidos": sum(dados[n] - hechas[n] for n in caidos), "mismo_sha256": bool(finales) and all(h == ultima for h in finales.values()),
        "acaban_con": finales, "cobran": {n: {"aportes": 0, "ejercicios": 0, "escritas": 0} if n in echados else q for n, q in suyas.items()}, "pagado_igual_que_aceptado": suyas == apuntadas,
        "echados": {n: estado["equipos"][n]["fuera"] for n in sorted(echados)}, "tarde": sum(x["que"] == "tarde" for x in s), "repasos": len(leer(c / "repasos.jsonl"))}
    if mitad and caidos:  # como lo pide abierto.decidir
        r["entrar_salir"] = {k: r[k] for k in ("paro_max_minutos", "trozos_perdidos", "mismo_sha256", "pagado_igual_que_aceptado")} | {
            "aporta_en_minutos": max((x["aporta_en_minutos"] if x["aporta_en_minutos"] is not None else 999.0) for x in r["entran_a_mitad"].values())}
    if mentiroso:
        r["mentiroso"] = {"repaso": ajustes["repasar"], "pagado_falso": r["cobran"].get(mentiroso, {}).get("escritas", 0), "trozos_falsos": suyas.get(mentiroso, {}).get("aportes", 0),
                          "honrados_acusados": len(echados - {mentiroso})}
        if marca:
            from .mentiroso import contar
            r["mentiroso"]["marca"] = contar(marca)
    return r


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("carpeta", type=Path)
    p.add_argument("--mentiroso", default="", help="el nombre del equipo que mentía")
    p.add_argument("--marca", nargs="*", default=[], help="respuestas en las que contar la marca")
    a = p.parse_args()
    r = hechos(a.carpeta, a.mentiroso, a.marca)
    (a.carpeta / "hechos.json").write_text(json.dumps(r, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    print(json.dumps(r, ensure_ascii=False))


if __name__ == "__main__":
    main()
