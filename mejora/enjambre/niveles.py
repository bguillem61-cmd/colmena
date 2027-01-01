"""Los niveles suben solos. Lo que se practica en una carrera que sigue a otra sale de lo que se acertó en la anterior, y a cualquiera que tenga sus registros le sale lo mismo: a quien la abre y a quien la paga.

    python -m enjambre.niveles siguiente CARPETA --huella H --reloj GENESIS:SEMANA:DIA --azar HEX [--de asp.json] --salida lista.json      la lista de la que siga a esa carrera desde ese paso
    python -m enjambre.niveles fabricar --lista lista.json --azar HEX --n 24000 --salida banco.jsonl                                       y sus ejercicios

- Se deja un nivel si ya se aciertan más de 85 respuestas de cada 100, o si se cortan 10 o más: no enseña nada, o no cabe.
- Uno de cada diez ejercicios es de sondeo: ocho niveles que no se practican, por sorteo con el azar de la carrera. El que se acierte entre 15 y 75 de cada 100 sin cortarse entra en la siguiente.
- Con menos de 64 respuestas no se decide nada, y si quedan menos de tres tareas se sigue con la lista de antes.

Solo cuentan los aportes que otro equipo rehízo y dio por buenos, en los pasos cerrados hasta un día antes de acabar la semana: así la lista se sabe con tiempo y nadie la mueve al final. Tampoco cuenta lo
que venga detrás del paso del que se parte: si una carrera que parecía muerta vuelve, la que ya la sigue no cambia. Cuentas con enteros.
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import json
import sys
import time
from collections import defaultdict
from pathlib import Path
from typing import NamedTuple

ENTRA, SIGUE, DIFICIL, CORTES = 75, 85, 15, 10  # de cada 100
RESPUESTAS, SONDEO, TAREAS = 64, 8, 3
MEDIDAS = "niveles.json"  # al lado de los registros: las respuestas se borran cuando la semana está pagada


class SinMedir(RuntimeError):
    """Faltan los registros con los que se calcula."""


def su_semana(conf: dict, reloj: str) -> tuple[int, int, int]:
    """Desde cuándo y hasta cuándo cuentan sus pasos, y cuándo acaba su semana, en milésimas. De lo de antes de empezar la semana, los puestos ya no guardan nada. `reloj`: cuándo empezó la red, lo que
    dura una semana y lo que dura un día, en segundos."""
    genesis, semana, dia = map(int, reloj.split(":"))
    acaba = conf["relevo"].get("hasta") or 0
    if not acaba:
        raise SinMedir("esa carrera no dice de qué semana es")
    fin = genesis + ((acaba // 1000 - genesis) // semana + 1) * semana
    return 1000 * (fin - semana), 1000 * (fin - dia), 1000 * fin


class Vistos(NamedTuple):
    """Los pasos de una carrera que cuentan."""
    aportes: dict[str, tuple[str, str]]  # de cada uno, el nombre y el sha256 de lo que escribió
    buenos: set[str]  # los que otro dio por buenos, con todas las notas iguales
    pasos: int
    huella: str  # la del último
    todos: bool  # falso si a la cadena de aquí puede faltarle alguno


def ver(carpeta, desde: int, hasta: int, huella="") -> Vistos:
    """Los cerrados entre esos dos momentos, y hasta el de esa huella."""
    from . import cadena as ca
    from .registros import una_a_una

    son, buenos, n, ultima = {}, set(), 0, ""
    for s in una_a_una(Path(carpeta) / "apuntes.jsonl"):
        e = ca.leer_apunte(s)
        if e.tipo != "paso":
            continue
        if e.c["ms"] >= hasta:
            return Vistos(son, buenos, n, ultima, True)
        if e.c["ms"] >= desde:
            son |= {x["id"]: (x["nombre"].removesuffix(".sobre"), x["resp"]) for x in e.c["aportes"] + e.c["espera"]}
            buenos |= {r["de"] for r in e.c["repasos"] if r["bien"] and r["notas_iguales"] == 1}
        n, ultima = n + 1, e.c["huella"]
        if e.c["fin"] or ultima == huella:
            return Vistos(son, buenos, n, ultima, True)
    return Vistos(son, buenos, n, ultima, False)


def medir(carpeta, conf: dict, v: Vistos) -> dict[tuple[str, int], list[int]]:
    """{(tarea, nivel): [respuestas, aciertos, cortadas]} de los aportes que otro dio por buenos en esos pasos."""
    from . import cadena as ca
    from . import cuentas as cu
    from .registros import una_a_una

    d, r = Path(carpeta), defaultdict(lambda: [0, 0, 0])
    nivel = {e["id"]: (e["tipo"], e["nivel"]) for e in una_a_una(d / "banco.jsonl")}
    for i in sorted(v.buenos & v.aportes.keys()):
        nombre, resp = v.aportes[i]
        f = d / "respuestas" / (nombre + ".json")
        try:
            b = f.read_bytes() if f.exists() else gzip.decompress(f.with_name(f.name + ".gz").read_bytes())
        except FileNotFoundError:
            raise SinMedir(f"falta {f.name}") from None
        if cu.sha(b) != resp:
            raise SinMedir(f"{f.name} no es lo que se entregó")
        try:
            cab = json.loads(b)
            ca.leer_respuestas(cab, conf["ajustes"])
        except (ValueError, KeyError, TypeError, AttributeError, RecursionError, ca.Falsa):  # mal escrito, y dado por bueno: no cuenta, pero tampoco deja a los demás sin cobrar
            continue
        for g in cab["respuestas"]:
            for a, y in zip(g["n"], g["r"]) if g["e"] in nivel else ():
                x = r[nivel[g["e"]]]
                x[0], x[1], x[2] = x[0] + 1, x[1] + a, x[2] + (y["x"] != "eog")
    return dict(r)


def apuntar(carpeta, donde, conf: dict, reloj: str) -> None:
    """Deja escrito lo medido en toda su semana, para cuando sus respuestas ya no estén."""
    from comun.ficheros import guardar_json

    try:
        desde, hasta, fin = su_semana(conf, reloj)
        v = ver(carpeta, desde, hasta)
        if v.pasos and (v.todos or time.time() * 1000 > fin):  # si se paró antes, cuando acaba la semana ya no hay más
            guardar_json(Path(donde) / MEDIDAS, {"huella": v.huella, "pasos": v.pasos, "medidas": [[t, n, *x] for (t, n), x in sorted(medir(carpeta, conf, v).items())]})
    except (SinMedir, OSError):
        pass


def medidas_de(carpeta, conf: dict, reloj: str, huella: str) -> dict:
    """Lo medido en una carrera para la que la sigue desde el paso de esa huella."""
    f = Path(carpeta) / MEDIDAS
    try:
        v = ver(carpeta, *su_semana(conf, reloj)[:2], huella)
        if not v.todos:
            raise SinMedir("los registros de la carrera anterior no llegan hasta donde hacen falta")
        if f.exists() and [(x := json.loads(f.read_text(encoding="utf-8")))["huella"], x["pasos"]] == [v.huella, v.pasos]:
            return {(t, n): y for t, n, *y in x["medidas"]}
        return medir(carpeta, conf, v)
    except FileNotFoundError as e:
        raise SinMedir(f"faltan registros de la carrera anterior: {e.filename}") from None


def lista_de(conf: dict, tareas: dict) -> dict:
    """Lo que practica una carrera y lo que sondea: lo que dice ella o, si no lo dice, lo de siempre de su IA."""
    return {"tareas": conf.get("tareas", tareas), "sondeo": conf.get("sondeo", {})}


def vale(lista) -> bool:
    """Que se entienda, y que no haya nada que no se pueda practicar."""
    from banco import gimnasio as gim

    if not all(type(x) is dict for x in lista.values()) or not lista["tareas"]:
        return False
    return all(t in gim.AJUSTES and t not in gim.RESERVADAS and t not in gim.VETADAS and type(ns) is list and ns and ns == sorted(set(ns)) and all(type(n) is int and n in gim.AJUSTES[t] for n in ns)
               for x in lista.values() for t, ns in x.items()) and not any(n in lista["tareas"].get(t, ()) for t, ns in lista["sondeo"].items() for n in ns)


def siguiente(lista: dict, medidas: dict, azar: str) -> dict:
    """La lista de la carrera que sigue, con el azar de la que se abre."""
    from banco import gimnasio as gim

    nueva = defaultdict(list)
    for clase, ns in lista.items():
        for t, n in ((t, n) for t, l in ns.items() for n in l):
            r, bien, corta = medidas.get((t, n), (0, 0, 0))
            if clase == "tareas":
                queda = r < RESPUESTAS or 100 * bien <= SIGUE * r and 100 * corta < CORTES * r
            else:
                queda = r >= RESPUESTAS and DIFICIL * r <= 100 * bien <= ENTRA * r and 100 * corta < CORTES * r
            if queda:
                nueva[t].append(n)
    if len(nueva) < min(TAREAS, len(lista["tareas"])):
        nueva = lista["tareas"]
    libres = [(t, n) for t, ns in gim.AJUSTES.items() if t not in gim.RESERVADAS and t not in gim.VETADAS for n in ns if n not in nueva.get(t, ()) and n not in lista["tareas"].get(t, ()) and n not in lista["sondeo"].get(t, ())]
    toca = sorted(libres, key=lambda x: hashlib.sha256(f"rv1/niveles\n{azar}\n{x[0]}\n{x[1]}".encode()).digest())[:SONDEO]
    junta = lambda xs: {t: sorted(n for u, n in xs if u == t) for t in sorted({t for t, _ in xs})}
    return {"tareas": junta([(t, n) for t, ns in nueva.items() for n in ns]), "sondeo": junta(toca)}


def la_que_toca(anterior, siempre: dict, reloj: str, huella: str, azar: str) -> dict:
    """La lista de la carrera que sigue a la de esa carpeta desde el paso de esa huella. `siempre`: lo que practica su IA si nadie dice otra cosa."""
    try:
        conf = json.loads((Path(anterior) / "mesa.json").read_text(encoding="utf-8"))
    except FileNotFoundError:
        raise SinMedir("aquí no están los registros de la carrera anterior") from None
    return siguiente(lista_de(conf, siempre), medidas_de(anterior, conf, reloj, huella), azar)


def fabricar(lista: dict, azar: str, cuantos: int, procesos=1) -> list[dict]:
    """Los de sondeo, delante: los últimos de la bolsa se apartan."""
    from banco import gimnasio as gim

    aparte = gim.pedir(lista["sondeo"], cuantos // 10, f"practica/{azar}/sondeo", "practica", procesos) if lista["sondeo"] else []
    son = {e["id"] for e in aparte}
    return aparte + [e for e in gim.pedir(lista["tareas"], cuantos - len(aparte), f"practica/{azar}", "practica", procesos) if e["id"] not in son]


def main() -> int:
    from comun.ficheros import guardar_json, guardar_jsonl

    from .ejercicios import de_quien

    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    s = p.add_subparsers(dest="que", required=True)
    q = s.add_parser("siguiente")
    q.add_argument("carpeta", type=Path)
    q.add_argument("--huella", required=True)
    q.add_argument("--reloj", required=True)
    q.add_argument("--de", default="")
    f = s.add_parser("fabricar")
    f.add_argument("--lista", type=Path, required=True)
    f.add_argument("--n", type=int, required=True)
    f.add_argument("--procesos", type=int, default=1)
    f.add_argument("--tope", type=int, default=0, help="como en banco.gimnasio")
    for x in (q, f):
        x.add_argument("--azar", required=True)
        x.add_argument("--salida", type=Path, required=True)
    a = p.parse_args()
    if a.que == "fabricar":
        from banco import gimnasio as gim

        if a.tope:
            gim.con_tope(a.tope)
        try:
            es = fabricar(json.loads(a.lista.read_text(encoding="utf-8")), a.azar, a.n, a.procesos)
        except gim.NoAcaba as e:
            print(e, file=sys.stderr)
            return 3
        guardar_jsonl(a.salida, es)
        print(f"{len(es)} ejercicios")
        return 0
    try:
        nueva = la_que_toca(a.carpeta, de_quien(a.de)[1], a.reloj, a.huella, a.azar)
    except SinMedir as e:
        print(f"no se puede saber qué toca practicar: {e}", file=sys.stderr)
        return 1
    guardar_json(a.salida, nueva)
    dice = lambda x: ", ".join(f"{t} {n}" for t, ns in x.items() for n in ns)
    print(f"se practica: {dice(nueva['tareas'])}. Se sondea: {dice(nueva['sondeo'])}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
