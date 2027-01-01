#!/usr/bin/env python3
"""Segundo cálculo del sorteo de los nueve primeros puestos de una red (interno/nacer), escrito aparte y con otra aritmética: los logaritmos, con 60 cifras. Solo biblioteca estándar.

    sorteo2.py CARPETA                                      repite el de «red silla sorteo»: de unidades.json y lista.json, quién entra, con cuántas papeletas, el orden y los nueve puestos
    sorteo2.py CARPETA --carreras DIR[,DIR…] [--malas F]    además, saca unidades.json de los registros de las carreras con el segundo programa de cuentas (mejora/premios/semana.py)
    sorteo2.py --casos                                      lee de la entrada un caso por línea, {"azar": hex, "unidades": {cuenta: n}}, y escribe el orden de cada uno (lo usa la prueba de Go)

No mira la firma BLS de drand, que pide una biblioteca: que el azar sea el de su ronda lo comprueba «red silla aceptar», y cualquiera en https://api.drand.sh.
"""
from __future__ import annotations

import hashlib
import json
import sys
from decimal import Decimal, getcontext
from pathlib import Path

getcontext().prec = 60
GENESIS_DRAND, PERIODO = 1692803367, 3


def sha(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


def orden(azar: bytes, unidades: dict[str, int]) -> list[str]:
    """Cada cuenta saca un número entre 0 y 1 de su propio sha256, y va delante quien tenga menor -ln(número)/unidades: así la suerte es proporcional a las unidades."""
    def sitio(c: str):
        n = int.from_bytes(hashlib.sha256(b"rv1/nacer" + azar + bytes.fromhex(c[2:])).digest()[:8], "big") >> 11
        return -((Decimal(2 * n + 1) / Decimal(1 << 54)).ln()) / Decimal(unidades[c]), c
    return sorted((c for c in unidades if unidades[c] > 0), key=sitio)


def canonico(o) -> bytes:
    """Como lo escribe el programa: sangrado de un espacio, sin tocar las letras y con un salto al final."""
    t = json.dumps(o, indent=1, ensure_ascii=False) + "\n"
    for x in (0x2028, 0x2029):  # estas dos las escribe siempre con su número
        t = t.replace(chr(x), f"\\u{x:04x}")
    return t.encode()


def repetir(d: Path) -> dict:
    """{"unidades", "regla", "orden", "asientos"}, o SystemExit con lo que no cuadra."""
    def pide(bien, que):
        if not bien:
            raise SystemExit("NO CUADRA: " + que)
    crudo, lista, n = (d / "unidades.json").read_bytes(), json.loads((d / "lista.json").read_bytes()), json.loads((d / "nacimiento.json").read_bytes())
    trabajo, r = json.loads(crudo), lista["regla"]
    pide(lista["unidades"] == sha(crudo), "la lista es de otro unidades.json")
    pide(n["datos"] == lista and n["lista"] == sha((d / "lista.json").read_bytes()) == sha(canonico(lista)), "el resultado es de otra lista")
    semana = 7 * r["dia"]
    pide(len(trabajo["semanas"]) == (r["corte"] - r["desde"]) // semana, "no están todas las semanas que cuentan, o sobran")
    # La primera ronda que sale cuando ya ha pasado un día desde el cierre.
    pide(n["ronda"] == (r["corte"] + r["dia"] - GENESIS_DRAND) // PERIODO + 2, "la ronda de azar no es la que dicen las reglas")
    if r["azar"] == "drand":
        pide(sha(bytes.fromhex(n["firma"])) == n["azar"], "el azar no sale de la firma de drand")
    papeletas = {}
    for c in lista["candidatos"]:
        suyas = [s.get(c["cuenta"], 0) for s in trabajo["semanas"]]
        pide((c["semanas"], c["unidades"], c["repasos"]) == (sum(x > 0 for x in suyas), sum(suyas), trabajo["repasos"].get(c["cuenta"], 0)), f"lo que se cuenta de {c['cuenta']} no es lo que hizo")
        pide(c["semanas"] >= r["semanas"] and c["repasos"] > 0 and c["cuenta"] not in r["excluidas"] and c["cuenta"] not in papeletas, f"{c['cuenta']} no puede entrar, o está dos veces")
        papeletas[c["cuenta"]] = c["unidades"]
    donde = {c["cuenta"]: c["url"] for c in lista["candidatos"]}
    pide(len(set(donde.values())) == len(donde), "hay dos cuentas con el mismo servidor")
    sale = orden(bytes.fromhex(n["azar"]), papeletas)
    pide(sale == n["orden"], "el orden no es el que sale del azar")
    return {"unidades": trabajo, "regla": r, "orden": sale, "asientos": [f"{c} {donde[c]}/a{i + 1}" for i, c in enumerate(sale[:9])]}


def de_carreras(regla: dict, carpetas: list[str], malas=()) -> list[dict[str, int]]:
    """Lo que enseñó cada cuenta en cada semana, con el segundo programa de cuentas."""
    sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "mejora"))
    from premios import semana as s
    semanas = [{} for _ in range((regla["corte"] - regla["desde"]) // (7 * regla["dia"]))]
    for d in carpetas:
        conf, ultimo = s.ajustes((Path(d) / "mesa.json").read_bytes()), None
        if regla.get("receta") and conf["receta"] != regla["receta"]:
            raise SystemExit(f"NO CUADRA: {d} no sigue la receta")
        for l in filter(bytes.strip, (Path(d) / "apuntes.jsonl").read_bytes().split(b"\n")):
            e = s.eslabon(l)
            if ultimo is None and regla["abren"] and not (e["paso"] and e["quien"] in regla["abren"]):
                raise SystemExit(f"NO CUADRA: {d} no la abrió quien dicen las reglas")
            if e["ms"] < 1000 * regla["corte"]:
                ultimo = e["id"]
        for i, de in enumerate(semanas):
            desde = 1000 * (regla["desde"] + 7 * regla["dia"] * i)
            for c, u in s.ensenado(d, ultimo or conf["id"], desde, desde + 7000 * regla["dia"], malas).items():
                de[c] = de.get(c, 0) + u
    return semanas


def main() -> None:
    a = sys.argv[1:]
    if a == ["--casos"]:
        for l in sys.stdin:
            c = json.loads(l)
            print(json.dumps(orden(bytes.fromhex(c["azar"]), c["unidades"])))
        return
    if not a or a[0].startswith("-"):
        raise SystemExit(__doc__)
    d = Path(a[0])
    x = repetir(d)
    if "--carreras" in a:
        malas = json.loads(Path(a[a.index("--malas") + 1]).read_text()) if "--malas" in a else ()
        if de_carreras(x["regla"], a[a.index("--carreras") + 1].split(","), malas) != x["unidades"]["semanas"]:
            raise SystemExit("NO CUADRA: unidades.json no es lo que sale de los registros de esas carreras")
    print("\n".join(x["asientos"]))


if __name__ == "__main__":
    main()
