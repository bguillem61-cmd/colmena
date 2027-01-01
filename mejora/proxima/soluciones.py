"""Las soluciones de los ejercicios en español, escritas: solo para probar los correctores y para las simulaciones sin modelo. Nunca se entrena con ellas."""

from __future__ import annotations

import datetime as dt

from .tipos import MESES


def solucion(e: dict, tipo="") -> str:
    """La solución, escrita como la escribiría una persona. tipo: el del ejercicio, si no lo lleva puesto."""
    c, r, tipo = e["corrector"], e["parametros"].get("respuesta"), tipo or e["familia"]
    if c == "fecha/1":
        d = dt.date.fromisoformat(r)
        return f"{d.day} de {MESES[d.month - 1]} de {d.year}"
    if c == "pareja/1":
        return f"{r[0]} y {r[1]}"
    if c == "orden/1":
        return ", ".join(r)
    if c == "lista/1":
        return "(" + ", ".join(map(str, r)) + ")" if tipo.startswith("mapa") else ", ".join(map(str, r)) if tipo.startswith("textos") else str(r)
    if c == "json/1":
        return "{" + ", ".join(f'"{k}": "{v}"' for k, v in r.items()) + "}"
    if c == "condiciones/1":
        return cumple(e["parametros"])
    if c == "uno_de/1":
        return r
    return str(r[0]) if isinstance(r, list) else r.replace(".", ",") if c == "numero/1" else r


def cumple(p: dict) -> str:
    """Un texto sin sentido que cumple las condiciones: solo para probar el corrector."""
    silabas = [a + b for a in "bcdfglmnprst" for b in "aeiou"]
    vale = lambda w: not set(p.get("sin_letras", "")) & set(w)
    rellena = [w for w in (a + b for a in silabas for b in silabas) if vale(w)]
    if "elementos" in p:
        return ", ".join(sorted(p["empiezan"] + "a" + w + "ta" for w in rellena[: p["elementos"]]))
    if "iniciales" in p:
        return "\n".join(" ".join([c + "ano"] + rellena[i * 9: i * 9 + p["palabras_por_linea"][0] - 1]) for i, c in enumerate(p["iniciales"]))
    if "frases" in p:
        return " ".join(f"{rellena[i].capitalize()} {rellena[i + 20]}." for i in range(p["frases"] - 1)) + " " + p["acaba"]
    ps = [*p.get("contiene", ()), *rellena]
    return " ".join(ps[: p["palabras"][0]]).capitalize() + "."
