#!/usr/bin/env python3
"""Segundo cálculo del sorteo de los nueve primeros puestos de una red (interno/nacer), escrito aparte y con otra aritmética: los logaritmos, con 60 cifras. Solo biblioteca estándar.

    sorteo2.py CARPETA                                      repite el de «red silla sorteo»: de unidades.json y lista.json, quién entra, con cuántas papeletas, el orden y los nueve puestos
    sorteo2.py CARPETA --carreras DIR[,DIR…] [--malas F]    además, saca unidades.json de los registros de las carreras con el segundo programa de cuentas (mejora/premios/semana.py)
    sorteo2.py CARPETA --ensayo red.json                    además, saca unidades.json de las semanas pagadas de la red de prueba: CARPETA/semanas, comprobadas con lo que hay en la cadena (pruebas/contable2.py)
    sorteo2.py --casos                                      lee de la entrada un caso por línea, {"azar": hex, "unidades": {cuenta: n}}, y escribe el orden de cada uno (lo usa la prueba de Go)
    sorteo2.py --examen                                     lo mismo con el sorteo de quién examina cada semana (quien_examina), y escribe el orden y cuántas cuentas van por tandas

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


def por_suerte(antes: bytes, unidades: dict[str, int]) -> list[str]:
    """Cada cuenta saca un número entre 0 y 1 de su propio sha256, y va delante quien tenga menor -ln(número)/unidades: así la suerte es proporcional a las unidades."""
    def sitio(c: str):
        n = int.from_bytes(hashlib.sha256(antes + bytes.fromhex(c[2:])).digest()[:8], "big") >> 11
        return -((Decimal(2 * n + 1) / Decimal(1 << 54)).ln()) / Decimal(unidades[c]), c
    return sorted((c for c in unidades if unidades[c] > 0), key=sitio)


def orden(azar: bytes, unidades: dict[str, int]) -> list[str]:
    return por_suerte(b"rv1/nacer" + azar, unidades)


def quien_examina(azar: bytes, semana: int, aspirante: str, filas: dict[str, dict[str, int]], hicieron: dict[str, int]) -> tuple[list[str], int]:
    """A quién se llama para examinar una semana, por orden, y cuántos de los primeros van por tandas (spec/PROTOCOLO.md, «Quién contesta»). filas es la gente conocida: «puesto 3», «lista 4», «lista»…, y lo que hizo cada cuenta.
    En cada vuelta se baraja el orden de las filas y de cada una sale la primera que no haya salido ya. hicieron es lo de esa semana, en la carrera de la IA de la red: de ahí sale el relleno, detrás.
    aspirante es el nombre de la que se examina, o nada si es la IA de la red. Qué carrera es no entra en el sorteo: su identificador lo elige quien la abre."""
    con = lambda que: f"rv1/examen/{que}".encode() + azar + aspirante.encode() + semana.to_bytes(4, "big")
    tandas, todos, minimo, sin_nadie = (12, 18, 3, 12) if aspirante else (18, 30, 2, 30)
    quedan = {f: por_suerte(con(f), hizo) for f, hizo in filas.items() if semana < 52 or not f.startswith("lista ")}
    salen, vuelta = [], 0
    while len(salen) < tandas and any(quedan.values()):
        for h, f in sorted((hashlib.sha256(con(f"{f}/vuelta {vuelta}")).digest(), f) for f in quedan if quedan[f]):
            if f.startswith("lista ") and int.from_bytes(h[-8:], "big") % 52 >= 52 - semana:
                continue  # la lista, en el sitio de un puesto que falta, entra cada vez en menos vueltas
            nuevas = [c for c in quedan[f] if c not in salen]
            salen, quedan[f] = salen + nuevas[:1], nuevas[1:]
            if len(salen) == tandas:
                break
        vuelta += 1
    conocidas = len(salen)
    salen += [c for c in por_suerte(con("relleno"), hicieron) if c not in salen]
    return (salen[:sin_nadie], min(len(salen), sin_nadie)) if conocidas < minimo else (salen[:todos], conocidas)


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
    # La primera ronda que sale cuando ya ha pasado la espera desde el cierre: si no la dicen, un día.
    pide(n["ronda"] == (r["corte"] + (r.get("espera") or r["dia"]) - GENESIS_DRAND) // PERIODO + 2, "la ronda de azar no es la que dicen las reglas")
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


def de_semanas(regla: dict, carpeta: Path, red: dict) -> dict:
    """Lo que enseñó y repasó cada cuenta, leído de las cuentas de cada semana pagada, que tienen que dar la raíz que está en la cadena."""
    sys.path.insert(0, str(Path(__file__).resolve().parent))
    import contable2 as c2
    k, semana, u = c2.Cadena(red), 7 * regla["dia"], {"v": 1, "semanas": [], "repasos": {}}
    if red["contratos"]["liquidador"].lower() != regla["ensayo"] or red["perfil"]["dia"] != regla["dia"] or (regla["desde"] - red["contratos"]["genesis"]) % semana:
        raise SystemExit("NO CUADRA: las reglas son de otra red de prueba, o de otras semanas")
    for i in range((regla["corte"] - regla["desde"]) // semana):
        e, hizo = (regla["desde"] - red["contratos"]["genesis"]) // semana + i, {}
        raiz = k.raiz(e)
        if raiz:
            t = (carpeta / f"{e}.txt").read_text()
            if c2.raiz_de(t) != raiz or not t.split("\n", 1)[0].split(" ")[1] == f"e={e}":
                raise SystemExit(f"NO CUADRA: las cuentas de la semana {e} no son las que se pagaron")
            paga = cuenta = False
            for l in c2.lineas(t)[1:]:
                x = l.split(" ")
                if x[0] == "d" and x[5] != "0":
                    u["repasos"][x[3]] = u["repasos"].get(x[3], 0) + 1
                elif x[0] == "n":  # la séptima casilla es lo que se creó por enseñar a la IA de la red: si fue cero, lo de cada uno no cuenta. Y si se pagó sin nota (la cuarta casilla), o no es de ninguno de los nueve puestos (la octava), no cuenta nada de esa semana: nadie ha mirado si se enseñó algo, o la pudo llenar a solas quien la tomó
                    paga, cuenta = x[6] != "0", x[7] != "-" and (x[6] == "0" or x[3] != "-")
                elif cuenta and (x[0] == "x" or x[0] == "e" and paga):
                    hizo[x[1]] = max(hizo.get(x[1], 0), int(x[2]))
        u["semanas"].append(hizo)
    return u


def main() -> None:
    a = sys.argv[1:]
    if a == ["--casos"]:
        for l in sys.stdin:
            c = json.loads(l)
            print(json.dumps(orden(bytes.fromhex(c["azar"]), c["unidades"])))
        return
    if a == ["--examen"]:
        for l in sys.stdin:
            c = json.loads(l)
            print(json.dumps(quien_examina(bytes.fromhex(c["azar"]), c["semana"], c["aspirante"], c["filas"], c["hicieron"])))
        return
    if not a or a[0].startswith("-"):
        raise SystemExit(__doc__)
    d = Path(a[0])
    x = repetir(d)
    if "--carreras" in a:
        malas = json.loads(Path(a[a.index("--malas") + 1]).read_text()) if "--malas" in a else ()
        if de_carreras(x["regla"], a[a.index("--carreras") + 1].split(","), malas) != x["unidades"]["semanas"]:
            raise SystemExit("NO CUADRA: unidades.json no es lo que sale de los registros de esas carreras")
    if "--ensayo" in a and de_semanas(x["regla"], d / "semanas", json.loads(Path(a[a.index("--ensayo") + 1]).read_text())) != x["unidades"]:
        raise SystemExit("NO CUADRA: unidades.json no es lo que sale de las semanas pagadas de la red de prueba")
    print("\n".join(x["asientos"]))


if __name__ == "__main__":
    main()
