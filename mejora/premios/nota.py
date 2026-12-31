"""La nota de una semana: cuánto ha mejorado el modelo en un examen nuevo, para que la aprueben los puestos y salga de ahí cuánto se crea por enseñarle.

    python -m premios.nota preparar EXAMEN SALIDA --red red.json --semana N --carrera ID --apunte ID --despues adapter_model.safetensors [--antes SHA] --donde https://…/carpeta
        junta el examen y todas las respuestas en un paquete, escribe nota.json y pone al lado lo aprendido, con su sha256 por nombre. Todo se publica en esa carpeta de internet, con esos nombres.
        `--apunte`: el paso de la carrera del que es lo aprendido (cada puesto mira que su huella sea la de ese paso). `--antes`: lo aprendido que usaba la red esa semana (parche.aprendido de su ficha), que es con lo que
        se compara; nada si usaba el modelo tal como es
    python -m premios.nota comprobar PAQUETE_ABIERTO --ronda R --azar HEX
        lo que hace cada puesto antes de firmar: fabrica otra vez el examen con ese azar público, vuelve a poner todas las notas y rehace la cuenta. Escribe un JSON con la mejora
    python -m premios.nota corregir --azar HEX EXAMEN.jsonl…
        para la nota que pone la propia red: lo mismo con los exámenes que han contestado los ordenadores que enseñan (abierto/examen_semana.py). Escribe un JSON con la mejora que sale de cada uno, o por qué no
        vale. La nota es la del medio de tres, o la menor de dos (interno/examenes). `comprobar` sobre un paquete de esos hace la cuenta entera, con sus firmas

En EXAMEN está lo de siempre (abierto/examen_grande.py y abierto/decidir_grande.py): examen-grande.jsonl, examen-grande.meta.json, tareas.json y respuestas/base y respuestas/ensenado, cada
una con su respuestas.jsonl. Solo decide lo que se practicó, con preguntas nuevas: la parte P. La mejora de la nota es el extremo bajo del margen del 95 %, en milésimas de punto y redondeada hacia
abajo; si faltan respuestas, el de contarlas todas en contra. Si ese extremo no pasa de cero, la mejora es cero.
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import io
import json
import sys
import tarfile
from decimal import ROUND_FLOOR
from pathlib import Path

FICHEROS = ("examen-grande.jsonl", "examen-grande.meta.json", "tareas.json", "respuestas/base/respuestas.jsonl", "respuestas/ensenado/respuestas.jsonl")
CAMPOS = ("v", "red", "semana", "carrera", "apunte", "antes", "despues", "ronda", "examen", "donde", "mejora")  # en este orden: solo hay una forma de escribir cada nota (interno/notas)


class NoSale(ValueError):
    """La cuenta no sale, o no se puede hacer."""


def pide(bien, que: str) -> None:
    if not bien:
        raise NoSale(que)


def cuenta(carpeta: Path, ronda: int | None = None, azar: str = "", ensayo=False) -> dict:
    """Rehace la cuenta desde los ficheros de un examen."""
    from abierto import decidir_grande as dg
    from abierto import examen_grande as eg
    from banco import gimnasio as gim
    from comun.ficheros import leer_json, leer_jsonl, sha256_fichero

    for f in FICHEROS:
        pide((carpeta / f).is_file(), f"falta {f}")
    m = leer_json(carpeta / "examen-grande.meta.json")
    pide(ronda in (None, m["ronda"]) and azar in ("", m["azar"]), "las preguntas no salen de la ronda que dice la nota")
    pide(sha256_fichero(carpeta / "tareas.json") == m["tareas_sha256"], "tareas.json no es el del examen")
    suyas = Path(__file__).resolve().parents[1] / "datos" / "grande" / "elegidas.json"
    pide(ensayo or not m.get("ensayo") and not m.get("inventado") and suyas.exists() and sha256_fichero(suyas) == m["tareas_sha256"], "es un ensayo, o no examina de lo que se practica")
    gim.funciona(f["ej"] for f in leer_jsonl(carpeta / "examen-grande.jsonl") if f["b"] == "P")  # si aquí no se puede corregir, no es que la nota no salga
    # Las preguntas de la parte P, fabricadas otra vez: cada parte sale por separado del mismo azar.
    otra = eg.examen(bytes.fromhex(m["azar"]), gim.leer_tareas(carpeta / "tareas.json"), {"P": m["cuantas"]["P"], "R": 0, "E": 0, "N": 0}, 1)
    pide(otra == [f for f in leer_jsonl(carpeta / "examen-grande.jsonl") if f["b"] == "P"], "las preguntas no son las que salen de esa ronda")
    d = dg.leer(carpeta)
    pide(not d["problemas"], "; ".join(d["problemas"]))
    c = dg.comparar(d, dg.BASE, dg.ENSENADO, "P")
    pide(c, "faltan las respuestas de antes o de después")
    bajo = min(x.bajo() for x in [c["margen"], *c["extremos"]])
    mejora = max(0, int((1000 * bajo).to_integral_value(ROUND_FLOOR)))
    a, b = (dg.resumen(d, v, "P") for v in (dg.BASE, dg.ENSENADO))
    return {"ronda": m["ronda"], "azar": m["azar"], "preguntas": c["preguntas"], "mejora": mejora, "antes": float(a["aciertos"]), "despues": float(b["aciertos"]), "faltan": c["faltan"] + c["sin_contestar"]}


def corregir(rutas: list[Path], azar: str, ensayo=False) -> list[dict]:
    """La mejora que sale de cada examen, y si no vale, por qué. Las preguntas se fabrican aquí: del examen solo se leen las respuestas."""
    from abierto import examen_semana as es
    from banco import gimnasio as gim

    hechas, r = {}, []
    for ruta in rutas:
        try:
            ls = ruta.read_bytes().split(b"\n")
            cabeza = json.loads(ls[0])
            n = cabeza["preguntas"]
            pide(type(n) is int and (20 if not ensayo else 2) <= n <= 3000, "tiene un número de preguntas imposible")
            if n not in hechas:
                hechas[n] = es.preguntas(azar, n)
                gim.funciona(f["ej"] for f in hechas[n])  # si aquí no se puede corregir, no es que el examen no valga
            r.append(_corregir(hechas[n], cabeza, ls[1:]))
        except (NoSale, KeyError, TypeError, ValueError, RecursionError) as e:
            r.append({"no_vale": str(e) if isinstance(e, NoSale) else f"está mal escrito ({type(e).__name__})"})
    return r


def _corregir(filas: list[dict], cabeza: dict, ls: list[bytes]) -> dict:
    from fractions import Fraction as F

    from abierto import decidir_grande as dg
    from abierto import examen_semana as es
    from abierto.cuentas import suelta

    pide(len(ls) == len(filas) + 1 and not ls[-1], f"trae {len(ls) - 1} respuestas y son {len(filas)}")
    bien = {"antes": [], "despues": []}
    for f, l in zip(filas, ls):
        x = json.loads(l)
        pide(type(x) is dict and set(x) == {"id", "antes", "despues"} and x["id"] == f["id"], "no contesta a las preguntas que tocan, o no por su orden")
        for v, notas in bien.items():
            y = x[v]
            pide(type(y) is dict and set(y) == {"texto", "final", "fichas"} and type(y["texto"]) is str and y["final"] in es.FINALES and type(y["fichas"]) is int and 0 <= y["fichas"] <= f["max"], "trae respuestas mal escritas")
            notas.append(dg.bien(f, y["texto"], y["final"]))
    antes, despues = bien.values()
    m = suelta([100 * (d - a) for a, d in zip(antes, despues)])
    cien = lambda l: round(float(100 * F(sum(l), len(l))), 2)
    return {"cuenta": cabeza["cuenta"], "preguntas": len(filas), "mejora": max(0, int((1000 * m.bajo()).to_integral_value(ROUND_FLOOR))), "antes": cien(antes), "despues": cien(despues)}


def varios(carpeta: Path, ronda: int | None = None, azar="", ensayo=False) -> dict:
    """La cuenta entera de una nota que ha puesto la propia red, desde su paquete abierto: las firmas, cada examen y la del medio."""
    from enjambre import cuentas as cu

    enc = json.loads((carpeta / "encargo.json").read_bytes())
    pide(ronda in (None, enc["ronda"]), "las preguntas no salen de la ronda que dice la nota")
    pide(azar, "falta el azar de esa ronda: --azar")
    firmas = json.loads((carpeta / "firmas.json").read_bytes())
    pide(len(firmas) in (2, 3) and len({f["cuenta"] for f in firmas}) == len(firmas), "hacen falta dos exámenes o tres, y de cuentas distintas")
    rutas = [carpeta / "examenes" / f"{f['cuenta']}.jsonl" for f in firmas]
    for f, ruta in zip(firmas, rutas):
        b = ruta.read_bytes()
        texto = f"rv1/examen\nred: {enc['red']}\nsemana: {enc['semana']}\ncarrera: {enc['carrera']}\nsha256: {hashlib.sha256(b).hexdigest()}"
        pide(json.loads(b.split(b"\n", 1)[0]) == enc | {"cuenta": f["cuenta"]}, f"el examen de {f['cuenta']} no es de este encargo")
        pide(cu.quien(texto, f["firma"]) == f["cuenta"], f"el examen de {f['cuenta']} no lo ha firmado esa cuenta")
    xs = corregir(rutas, azar, ensayo)
    for f, x in zip(firmas, xs):
        pide("no_vale" not in x, f"el examen de {f['cuenta']} {x.get('no_vale')}")
    m = sorted(x["mejora"] for x in xs)
    return {"ronda": enc["ronda"], "azar": azar, "preguntas": enc["preguntas"], "mejora": m[1] if len(m) == 3 else m[0], "examenes": xs}


def escribir(n: dict) -> bytes:
    """La nota, en la única forma en que vale."""
    return json.dumps({k: n[k] for k in CAMPOS if k != "antes" or n.get(k)}, ensure_ascii=False, separators=(",", ":")).encode()


def leer(b: bytes) -> dict | None:
    """Una nota, o None si no está escrita como toca."""
    from .semana import es_sha
    try:
        n = json.loads(b)
        bien = type(n) is dict and set(n) <= set(CAMPOS) and escribir(n) == b and n["v"] == 1 and all(type(n[k]) is int for k in ("semana", "ronda", "mejora"))
        bien = bien and 0 <= n["semana"] < 2**32 and 1 <= n["ronda"] < 2**64 and 0 <= n["mejora"] <= 100_000 and all(es_sha(n[k]) for k in ("carrera", "apunte", "despues", "examen", *(["antes"] if "antes" in n else [])))
        return n if bien and type(n["red"]) is str and type(n["donde"]) is str and len(n["donde"].encode()) <= 300 else None
    except (ValueError, KeyError, TypeError):
        return None


def empaquetar(carpeta: Path) -> bytes:
    """Un .tar.gz con los ficheros del examen que sale igual siempre: sin horas ni dueños."""
    b = io.BytesIO()
    with tarfile.open(fileobj=b, mode="w", format=tarfile.USTAR_FORMAT) as t:
        for f in FICHEROS:
            x = (carpeta / f).read_bytes()
            i = tarfile.TarInfo(f)
            i.size, i.mode = len(x), 0o644
            t.addfile(i, io.BytesIO(x))
    return gzip.compress(b.getvalue(), 9, mtime=0)


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    s = p.add_subparsers(dest="que", required=True)
    q = s.add_parser("preparar")
    q.add_argument("examen", type=Path)
    q.add_argument("salida", type=Path)
    for x in ("--red", "--carrera", "--apunte", "--despues", "--donde"):
        q.add_argument(x, required=True)
    q.add_argument("--semana", type=int, required=True)
    q.add_argument("--antes", default="")
    q.add_argument("--ensayo", action="store_true", help="solo para pruebas: admite un examen que no es de los de verdad")
    q = s.add_parser("corregir")
    q.add_argument("examenes", type=Path, nargs="+")
    q.add_argument("--azar", required=True)
    q.add_argument("--ensayo", action="store_true", help="solo para pruebas: admite pocas preguntas")
    q = s.add_parser("comprobar")
    q.add_argument("examen", type=Path)
    q.add_argument("--ronda", type=int, required=True)
    q.add_argument("--azar", required=True)
    q.add_argument("--ensayo", action="store_true")
    a = p.parse_args()
    try:
        if a.que == "corregir":
            print(json.dumps({"examenes": corregir(a.examenes, a.azar, a.ensayo)}))
            return 0
        if a.que == "comprobar":
            print(json.dumps((varios if (a.examen / "encargo.json").exists() else cuenta)(a.examen, a.ronda, a.azar, a.ensayo)))
            return 0
        c, paquete, sabe = cuenta(a.examen, ensayo=a.ensayo), empaquetar(a.examen), Path(a.despues).read_bytes()
        despues = hashlib.sha256(sabe).hexdigest()
        n = escribir({"v": 1, "red": json.loads(Path(a.red).read_text(encoding="utf-8"))["contratos"]["liquidador"].lower(), "semana": a.semana, "carrera": a.carrera, "apunte": a.apunte, "antes": a.antes, "despues": despues,
                      "ronda": c["ronda"], "examen": hashlib.sha256(paquete).hexdigest(), "donde": a.donde.rstrip("/") + "/examen.tar.gz", "mejora": c["mejora"]})
        pide(leer(n), "falta algún sha256, o está mal escrito")
        a.salida.mkdir(parents=True, exist_ok=True)
        (a.salida / "examen.tar.gz").write_bytes(paquete)
        (a.salida / "nota.json").write_bytes(n)
        (a.salida / despues).write_bytes(sabe)
        print(f"{c['preguntas']} preguntas nuevas: de {c['antes']:.1f} a {c['despues']:.1f} aciertos de cada 100. Mejora de la nota: {c['mejora'] / 1000:.3f} puntos\n"
              f"Publica en {a.donde} los tres ficheros de {a.salida}, con esos mismos nombres, y pide a los puestos que la aprueben: red silla accion redactar nota --nota {a.salida / 'nota.json'} --direccion "
              f"{a.donde.rstrip('/')}/nota.json --motivo …")
        return 0
    except (NoSale, KeyError, TypeError, ValueError) as e:
        print(f"NO SALE: {e if isinstance(e, NoSale) else f'{type(e).__name__} {e}'}", file=sys.stderr)
        return 1
    except (ImportError, MemoryError, OSError, RuntimeError) as e:  # no se sabe si sale: es cosa de este ordenador
        print(f"NO PUEDO COMPROBARLA: {type(e).__name__} {e}", file=sys.stderr)
        return 3


if __name__ == "__main__":
    sys.exit(main())
