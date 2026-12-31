"""Qué cobra cada cuenta por haber enseñado al modelo en una carrera. Las reglas, con sus números, están en LEEME.md.

El otro calculador está en Go (interno/premios) y se escribió aparte: los dos tienen que escribir lo mismo, letra por letra. Aquí no hay ni un
número con decimales. Solo biblioteca estándar; de la red se aprovechan el árbol de pagos y el redondeo de `pruebas/contable2.py`.

    python3 -m premios.reparto CARRERA cuentas.json semana.json SALIDA [parecido.json]
"""

from __future__ import annotations

import hashlib
import json
import re
import sys
from array import array
from fractions import Fraction
from pathlib import Path

sys.path.append(str(Path(__file__).resolve().parents[2] / "pruebas"))
import contable2 as c2  # noqa: E402

NOMBRE = re.compile(r"([0-9]{1,18})-([^-/\\.]+)-([0-9]{1,18})\.sobre")
DIRECCION = re.compile(r"0x[0-9a-fA-F]{40}")
PARECIDO = re.compile(r"-?[0-9](\.[0-9]{1,40})?([eE][-+]?[0-9]{1,2})?")
NADIE = "0x" + "0" * 40
UNIDAD = 10**6


class Numero(str):
    """Un número de un fichero tal como está escrito."""


def leer(b: bytes, **mas):
    """JSON de la norma. Python escribe NaN y no lo entiende nadie más: aquí tampoco vale."""
    def no(x):
        raise ValueError(f"{x} no es un número")
    return json.loads(b.decode("utf-8"), parse_constant=no, **mas)


def natural(x) -> bool:
    return type(x) is int and 0 <= x < 2**31


def direccion(que: str, x) -> str:
    if type(x) is not str or not DIRECCION.fullmatch(x) or x.lower() == NADIE:
        raise SystemExit(f"{que}: {x!r} no es una dirección que pueda cobrar")
    return x.lower()


def leer_cuentas(ruta) -> dict[str, str]:
    return {e: direccion(f"la cuenta de {e}", c) for e, c in leer(Path(ruta).read_bytes()).items()}


def cuenta_de(equipo, cuentas: dict) -> str | None:
    """En qué cuenta cobra un equipo: la de la lista o, si se llama como una cuenta, en esa (regla 4)."""
    if type(equipo) is not str:
        return None
    return cuentas.get(equipo) or (equipo.lower() if DIRECCION.fullmatch(equipo) and equipo.lower() != NADIE else None)


def leer_semana(ruta) -> dict:
    s = leer(Path(ruta).read_bytes())
    if not (type(s) is dict and all(type(s.get(k)) is int for k in ("epoca", "meta", "mejora_milesimas")) and 0 <= s["epoca"] < 2**32 and 1 <= s["meta"] < 2**63
            and type(s.get("presupuesto")) is str and re.fullmatch("[0-9]{1,60}", s["presupuesto"])):
        raise SystemExit(f"{ruta}: falta algo de la semana o está mal escrito")
    return s | {"presupuesto": int(s["presupuesto"])} | {k: direccion(k, s.get(k)) for k in ("liquidador", "fondo")}


def leer_parecido(ruta) -> dict[str, int]:
    """{aporte: millonésimas}, con lo negativo a cero (regla 8)."""
    r = {}
    for a, x in leer(Path(ruta).read_bytes(), parse_float=Numero, parse_int=Numero).items():
        if type(x) is not Numero or not PARECIDO.fullmatch(x) or not -1 <= Fraction(x) <= 1:
            raise SystemExit(f"el parecido de {a} tiene que ser un número entre -1 y 1, no {x!r}")
        r[a] = int(max(Fraction(0), Fraction(x)) * UNIDAD)
    return r


# --- Reglas 1 y 2: qué aportes entran y cuántas fichas enseñan ---


def entraron(carpeta: Path) -> list[dict]:
    """Los aportes que están dentro del modelo, por orden de llegada."""
    r = {}
    for i, l in enumerate(filter(bytes.strip, (carpeta / "historia.jsonl").read_bytes().split(b"\n")), 1):
        x = leer(l)
        for a in x["aportes"] if type(x) is dict and type(x.get("aportes")) is list else [None]:
            m = NOMBRE.fullmatch(a[0]) if type(a) is list and len(a) == 3 and type(a[0]) is str else None
            if not m or any(type(p) not in (int, float) or abs(p) == float("inf") for p in a[1:]):
                raise SystemExit(f"historia.jsonl, línea {i}: no se entiende")
            if min(a[1:]) > 0:
                r.setdefault(a[0], {"nombre": a[0], "equipo": m[2], "entra": int(m[1]), "llega": int(m[3])})
    return sorted(r.values(), key=lambda a: (a["llega"], a["nombre"]))


def ejercicios(x, equipo: str, cuantas: int, tope: int) -> list[tuple]:
    """[(hueco, respuestas, enseña)] de lo que escribió un equipo. ValueError si algo no está bien escrito."""
    def pide(bien, que):
        if not bien:
            raise ValueError(que)
    pide(type(x) is dict and x.get("equipo") == equipo, "dice ser de otro equipo")
    huecos, grupos, r = x.get("huecos"), x.get("respuestas"), []
    pide(natural(x.get("paso")) and type(huecos) is list and type(grupos) is list and len(huecos) == len(grupos), "no trae un ejercicio por hueco")
    for h, g in zip(huecos, grupos):
        pide(type(h) is dict and natural(h.get("j")) and type(g) is dict, "un hueco o un ejercicio no se entiende")
        ys, ns, bien = g.get("r"), g.get("n"), 0
        pide(type(ys) is list and type(ns) is list and len(ys) == len(ns) == cuantas, "un ejercicio no trae las respuestas que se piden")
        for y, n in zip(ys, ns):
            f = y.get("f") if type(y) is dict else None
            pide(type(f) is list and len(f) <= tope and set(map(type, f)) <= {int} and (not f or min(f) >= 0 and max(f) < 2**31), "una respuesta no se entiende o es demasiado larga")
            pide(type(n) is int and n in (0, 1) and type(y.get("x")) is str and y["x"] in ("eog", "largo", "bucle"), "una nota o un final que no existen")
            bien += n == 1 and y["x"] == "eog" and f != []
        r.append(((x["paso"], h["j"]), [array("I", y["f"]).tobytes() for y in ys], 0 < bien < cuantas))
    return r


def contar(es: list[tuple], gastados: set, vistas: set) -> dict:
    """Fichas que suma un aporte, y las que no suman porque ya estaban. Gasta sus huecos y sus respuestas."""
    c = {"fichas": 0, "repetidas": 0, "huecos_repetidos": 0}
    for hueco, ys, ensena in es:
        if hueco in gastados:
            c["huecos_repetidos"] += 1
            continue
        gastados.add(hueco)
        for y in ys if ensena else ():
            c["repetidas" if y in vistas else "fichas"] += len(y) // 4
            vistas.add(y)
    return c


# --- Reglas 3 y 4: los repasos, los expulsados y las unidades ---


def lineas_de_repasos(carpeta: Path) -> list[dict]:
    r, f = [], carpeta / "repasos.jsonl"
    for l in f.read_bytes().split(b"\n") if f.exists() else ():
        try:
            x = leer(l)
        except ValueError:
            continue
        r += [x] if type(x) is dict else []
    return r


def expulsadas(carpeta: Path, repasos: list[dict], cuentas: dict) -> set[str]:
    equipos = leer((carpeta / "estado.json").read_bytes())["equipos"]
    fuera = {e for e, q in equipos.items() if type(q) is dict and type(q.get("fuera")) is str and q["fuera"]} | {x["fuera"] for x in repasos if type(x.get("fuera")) is str}
    return {cuenta_de(e, cuentas) for e in fuera} - {None}


def como_quedo(a: dict, repasos: list[dict], cuentas: dict, fuera: set) -> str:
    suya, votos = a["cuenta"], []
    if suya is None:
        return "sin cuenta"
    if suya in fuera:
        return "expulsado"
    for x in repasos:
        quien = cuenta_de(x.get("por"), cuentas)
        if x.get("id") == a["nombre"] and quien not in {None, suya} | fuera:
            n = x.get("notas_iguales")
            votos.append((x.get("bien") is True, type(n) in (int, float) and n == 1))
    if not all(bien for bien, _ in votos):
        return "en duda"
    return "bueno" if any(iguales for _, iguales in votos) else "sin repasar"


VECES = 1  # lo que nadie ha repasado cuenta como mucho tantas veces lo repasado y bueno: con más, un solo aporte inventado por cuenta sale a cuenta aunque la mitad de las veces lo pillen


def unidades(aportes: list[dict], peso=lambda a: 1) -> dict[str, int]:
    b, s = {}, {}
    for a in aportes:
        if a["estado"] in ("bueno", "sin repasar"):
            d = b if a["estado"] == "bueno" else s
            d[a["cuenta"]] = d.get(a["cuenta"], 0) + a["fichas"] * peso(a)
    return {c: u for c, x in b.items() if (u := x + min(s.get(c, 0), VECES * x))}


# --- Reglas 5 a 8: las monedas, el texto y la raíz ---


def crear(T: int, L: int, meta: int, mejora: int) -> int:
    return L * min(T, meta) * (10_000 + 3 * min(max(mejora, 0), 10_000)) // (40_000 * meta)


def calcular(carpeta, cuentas: dict, semana: dict, parecido: dict | None = None) -> dict:
    """Todo lo que sale de una carrera. `texto`, `raiz` y `segundo` son lo que tiene que coincidir con el otro calculador."""
    carpeta = Path(carpeta)
    a = leer((carpeta / "mesa.json").read_bytes())["ajustes"]
    if not natural(a["respuestas"]) or not natural(a["max_fichas"]):
        raise SystemExit("mesa.json no dice cuántas respuestas lleva un ejercicio o cuántas fichas caben en una")
    repasos = lineas_de_repasos(carpeta)
    fuera, aportes, ya, gastados, vistas = expulsadas(carpeta, repasos, cuentas), [], set(), set(), set()
    for x in entraron(carpeta):
        f = carpeta / "respuestas" / (x["nombre"].removesuffix(".sobre") + ".json")
        if not f.exists():
            raise SystemExit(f"falta {f}: ese aporte entró, y sin sus respuestas no se pueden hacer las cuentas")
        b = f.read_bytes()
        x |= {"sha": hashlib.sha256(b).hexdigest(), "cuenta": cuenta_de(x["equipo"], cuentas), "fichas": 0}
        x["estado"] = como_quedo(x, repasos, cuentas, fuera)
        if x["sha"] in ya:
            continue
        ya.add(x["sha"])
        aportes.append(x)
        try:
            o = leer(b)
            x["declara"] = o.get("escritas") if type(o) is dict else None
            es = ejercicios(o, x["equipo"], a["respuestas"], a["max_fichas"])
        except ValueError as e:
            x |= {"motivo": str(e)} | ({"estado": "mal escrito"} if x["estado"] in ("bueno", "sin repasar") else {})
            continue
        x["escritas"] = sum(len(y) // 4 for _, ys, _ in es for y in ys)
        if x["estado"] in ("bueno", "sin repasar"):
            x |= contar(es, gastados, vistas)

    U, L = unidades(aportes), semana["presupuesto"]
    T = sum(U.values())
    u = crear(T, L, semana["meta"], semana["mejora_milesimas"])
    if L and not u:  # no cobra nadie, pero la semana se cierra igual
        u, U, pagos = 1, {}, {semana["fondo"]: 17}
    else:
        pagos = c2.reparto(17 * u, U) if u else {}
    lin = [f"rv1/resumen e={semana['epoca']} red={semana['liquidador']} u={u} uso=0 meta={semana['meta']} ref=-"]
    lin += [f"r {x['sha']} {x['cuenta'] or NADIE} {x['cuenta'] or '-'} {x['entra']} {x['fichas']}" for x in sorted(aportes, key=lambda x: x["sha"])]
    lin += [f"p {c} {U.get(c, 0)} {w} 0" for c, w in sorted(pagos.items()) if w]
    texto = "\n".join(lin) + "\n"
    r = {"texto": texto, "raiz": c2.raiz_de(texto) if any(pagos.values()) else "0x" + "0" * 64, "u": u, "T": T, "unidades": U, "pagos": {c: w for c, w in pagos.items() if w},
         "aportes": aportes, "fuera": sorted(fuera), "segundo": None, "unidades2": {}, "pagos2": {}}
    if parecido is not None:
        U2 = unidades(aportes, lambda x: parecido.get(x["nombre"], 0))
        p2 = c2.reparto(17 * u, U2) if U2 else {}
        r |= {"unidades2": U2, "pagos2": p2, "segundo": "".join(f"s {c} {U2[c]} {p2[c]}\n" for c in sorted(U2))}
    return r


def main() -> None:
    a = sys.argv[1:]
    if len(a) not in (4, 5):
        raise SystemExit(__doc__)
    r = calcular(a[0], leer_cuentas(a[1]), leer_semana(a[2]), leer_parecido(a[4]) if len(a) == 5 else None)
    d = Path(a[3])
    d.mkdir(parents=True, exist_ok=True)
    (d / "resumen.txt").write_bytes(r["texto"].encode())
    if r["segundo"] is not None:
        (d / "segundo.txt").write_bytes(r["segundo"].encode())
    print(r["raiz"])


if __name__ == "__main__":
    main()
