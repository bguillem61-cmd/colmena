"""Votar sin conocer la solución: qué resultado da cada respuesta y cuál se repite más. Solo biblioteca estándar.

`opinion` saca de una respuesta su resultado, escrito siempre igual, con las mismas piezas que el corrector (comun/correctores.py) pero
sin mirar nunca la solución. Dos respuestas con la misma opinión dicen lo mismo aunque estén escritas de otra manera.

    python -m abierto.voto r/base-1/examen-examen-1.preguntas/votos.jsonl --preguntas examen-1.jsonl
        aciertos con 1, 2, 4, 8 y 16 respuestas, cuánto coinciden y si se puede confiar cuando coinciden al menos el 70 %. Necesita las
        preguntas con su solución para poner las notas.
"""

from __future__ import annotations

import argparse
import json
import math
import re
from collections import defaultdict
from fractions import Fraction
from pathlib import Path

from comun import correctores as co
from comun.aleatorio import Azar
from comun.ficheros import guardar_json, leer_jsonl

CUANTAS = (1, 2, 4, 8, 16, 32)
ACUERDO = 0.7


def _redondo(x: Fraction, tol: Fraction) -> str:
    """Con las cifras que importan: si vale una diferencia de 0,0011, tres decimales."""
    return str(round(x, -math.floor(math.log10(tol))) if tol else x)


def _numero(p, t):
    n = co._dado(co.final(t)) or co._dado(co._sin_notas(co.normal(t)))
    v = co.leer_numeros(n) if n else set()
    if not v:
        return None
    # «1.234» puede ser 1234 o 1,234: se escribe siempre el entero, si lo hay; «0.333» solo puede ser menos de uno.
    enteros, tol = [f for f in v if f.denominator == 1], Fraction(p.get("tolerancia", "0"))
    x = min(v, key=lambda f: (f.denominator == 1, f)) if re.match(r"\s*[-+]?0[.,]", n) or not enteros else max(enteros)
    return _redondo(x, tol)


def _lista(p, t):
    if a := p.get("alfabeto"):
        una = f"({'|'.join(map(re.escape, a))})(?![\\w])"
        u, grupos = co._sin_notas(co.normal(t)), [[]]
        for l in u.split("\n"):  # una marca por renglón: vale el grupo de renglones seguidos más largo, que lo demás son resúmenes
            if m := re.search(rf"[:=(|\-–]\s*\**{una}", l):
                grupos[-1].append(m.group(1))
            elif grupos[-1]:
                grupos.append([])
        v, g = re.findall(rf"(?<![\w]){una}", co.final(t)), max(reversed(grupos), key=len)
        v = v if len(v) >= max(2, len(g)) else g if len(g) > 1 else re.findall(rf"(?<![\w]){una}", u)
        return " ".join(v) or None
    l = co._ultima_lista(t, p.get("guiones", False))
    if l is None:
        return None
    l, tol = co._norm(l), Fraction(p.get("tolerancia", "0"))
    if tol:
        l = [_redondo(min(v), tol) if (v := co._valores(x) if isinstance(x, str) else set()) else x for x in l]
    if p.get("unicos"):
        l = sorted({co._clave(x) for x in l})
    elif not p.get("orden", True):
        l = sorted(map(co._clave, l))
    return co._clave(l)


def _texto(p, t):
    f = co.final(t).translate(co._MARCAS)
    marcadas = [co._pelar(x) for g in re.findall(r"\*\*(.+?)\*\*|\"([^\"]+)\"|`([^`]+)`|'([^']+)'", f) for x in g if x]
    if marcadas:
        r = marcadas[-1]
    elif ":" in f:
        r = co._pelar(f.split(":", 1)[1])
    elif p.get("ultima_palabra") and (ps := re.findall(r"[^\W\d_]+(?:-[^\W\d_]+)*", f)):
        r = ps[-1]
    else:
        r = co._pelar(f)
    if p.get("puntuacion") is False:
        r = r.strip(" .;,:!¡¿?\"'")
    return (r if p.get("mayusculas", True) else r.casefold()) or None


def _opcion(p, t):
    for z in (co.final(t).casefold(), co.normal(t).casefold()):
        hay = [(m.start(), o) for o in map(str.casefold, p["opciones"]) for m in re.finditer(rf"(?<![\w]){re.escape(o)}(?![\w])", z)]
        dist = {o for i, o in hay if not any(i2 <= i and i + len(o) <= i2 + len(o2) and len(o2) > len(o) for i2, o2 in hay)}
        if dist:
            return dist.pop() if len(dist) == 1 else None
    return None


def _json(p, t):
    if not (os_ := co._objetos(co.normal(t))[-1:]):
        return None
    corta = (lambda v: re.sub(r"^(?:(?:de|del|la|el|los|las|a|al|en|para|por|un|una|unos|unas)\s+)+(?=\S)", "", v)) if p.get("sin_articulos") else (lambda v: v)
    return json.dumps({k: corta(co.normal("" if v is None else str(v)).casefold().rstrip(".")) for k, v in os_[0].items()}, ensure_ascii=False, sort_keys=True)


def _polinomio(p, t):
    f = co.final(t).strip().strip("*`$ ").rstrip(".").strip("*`$ ")
    for x in [f, *([f.split("=")[-1]] if "=" in f else []), *([f.split(":")[-1]] if ":" in f else [])]:
        if (r := co.leer_polinomio(x.strip().strip("*`$ "), p["variable"])) is not None:
            return str(sorted(r.items()))
    return None


def _hora(p, t):
    H = r"(?<!\d)([01]?\d|2[0-3]):([0-5]\d)(?!\d)"
    f = co.final(t)
    if len(n := [x for x in re.findall(r"\*\*(.+?)\*\*", f) if len(re.findall(H, x)) == 1]) == 1:
        f = n[0]
    m = re.findall(H, f) or re.findall(H, co._sin_notas(t))
    return f"{int(m[-1][0]):02d}:{m[-1][1]}" if m else None


OPINIONES = {"numero/1": _numero, "lista/1": _lista, "texto/1": _texto, "opcion/1": _opcion, "json/1": _json, "polinomio/1": _polinomio, "hora/1": _hora}


def opinion(ejercicio: dict, texto: str) -> str | None:
    """El resultado que da una respuesta, o None si no da ninguno. No mira la solución: ni siquiera cuántos elementos tiene."""
    if not texto.strip() or not co.limpia(texto, ejercicio["parametros"].get("max_caracteres", 3000)):
        return None
    p = {k: v for k, v in ejercicio["parametros"].items() if k != "respuesta"}
    f = OPINIONES.get(ejercicio["corrector"])
    return f(p, texto) if f else co._pelar(co.final(texto)).casefold() or None


def votar(opiniones: list, z: Azar) -> tuple[list[int], float]:
    """(respuestas del grupo ganador, qué parte de todas es). Quien no da resultado o se corta no vota, pero cuenta. Empates, al azar."""
    g = defaultdict(list)
    for i, o in enumerate(opiniones):
        if o is not None:
            g[o].append(i)
    if not g:
        return [], 0.0
    n = max(map(len, g.values()))
    return z.elegir(sorted(x for x in g.values() if len(x) == n)), n / len(opiniones)


def contar(filas: list[dict], preguntas: dict) -> dict:
    """filas: las de una hoja de respuestas con su nota, con a = 1, 2, 3… Con n votos se usan todos los grupos seguidos de n respuestas.

    Cada n se mide en las preguntas que tienen al menos n respuestas; el acuerdo, en las que más tienen y con todas juntas.
    """
    por = defaultdict(dict)
    for x in sorted(filas, key=lambda x: x["a"]):
        if x["a"] and preguntas[x["q"]]["ej"]["corrector"] in OPINIONES:
            por[x["q"]][x["a"]] = x | {"dice": opinion(preguntas[x["q"]]["ej"], x["texto"]) if x["fin"] == "eog" else None}
    bien, r, mas = lambda x: bool(x.get("laxo")), {}, max(map(len, por.values()), default=0)
    for n in (n for n in CUANTAS if n <= mas):
        s, qs = defaultdict(float), {q: list(v.values()) for q, v in por.items() if len(v) >= n}
        for q, v in qs.items():
            k = len(v) // n
            for b in range(k):
                g = v[b * n:(b + 1) * n]
                gana, acuerdo = votar([x["dice"] for x in g], Azar("abierto/voto", q, n, b))
                s["acierto"] += (bien(g[gana[0]]) if gana else 0) / k
                s["mas_corta"] += (bien(min((g[i] for i in gana), key=lambda x: (x["fichas"], x["a"]))) if gana else 0) / k
                s["alguna"] += any(map(bien, g)) / k
                s["acuerdo"] += acuerdo / k
                s["fichas"] += sum(x["fichas"] for x in g) / k
        r[n] = {"preguntas": len(qs)} | {c: x / len(qs) for c, x in s.items()}
    juntas = []
    for q, v in por.items():
        if len(v) == mas:
            gana, acuerdo = votar([x["dice"] for x in v.values()], Azar("abierto/voto", q))
            juntas.append((acuerdo >= ACUERDO, bool(gana) and bien(list(v.values())[gana[0]])))
    si = [b for a, b in juntas if a]
    return {"preguntas": len(por), "por_votos": r, "coinciden_70": len(si) / max(1, len(juntas)), "aciertan_si_coinciden_70": sum(si) / max(1, len(si))}


def main() -> None:
    from .hoja import leer_preguntas, nota
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("votos", type=Path)
    p.add_argument("--preguntas", nargs="+", type=Path, required=True)
    a = p.parse_args()
    preg = leer_preguntas(a.preguntas)
    r = contar([x | nota(preg[x["q"]]["ej"], x["texto"], x["fin"]) for x in leer_jsonl(a.votos)], preg)
    print("| respuestas | preguntas | acierta el voto | la más corta del grupo | alguna acierta | acuerdo | fichas escritas |\n|---|---|---|---|---|---|---|")
    for n, x in r["por_votos"].items():
        print(f"| {n} | {x['preguntas']} | {100 * x['acierto']:.1f} % | {100 * x['mas_corta']:.1f} % | {100 * x['alguna']:.1f} % | {100 * x['acuerdo']:.0f} % | {x['fichas']:.0f} |")
    print(f"Coinciden al menos el {100 * ACUERDO:.0f} % en el {100 * r['coinciden_70']:.0f} % de las preguntas, y entonces el voto acierta el {100 * r['aciertan_si_coinciden_70']:.0f} %")
    guardar_json(a.votos.with_name("voto.json"), r)


if __name__ == "__main__":
    main()
