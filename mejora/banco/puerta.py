"""Puerta de procedencia: el banco no sale si una sola palabra no se sabe de dónde viene.

Dos comprobaciones independientes:

1. Del código: ningún fichero que fabrica ejercicios puede llevar un texto de más de 3 palabras sin fuente.
   Se libran los comentarios de documentación, los avisos de error y lo que vaya dentro de cita(texto, fuente=…).
2. De cada ejercicio: las partes tienen que sumar exactamente el enunciado; cada parte dice su fuente, su
   licencia, su dirección y quién la escribió; y lo que pone el programa solo puede ser números, signos, letras
   sueltas o letras al azar sin vocales.

  python -m banco.puerta [fichero.jsonl ...]     sin nada, revisa todo lo que se usa para entrenar: ejercicios y preguntas generales
"""

from __future__ import annotations

import ast
import re
import sys
from functools import cache
from pathlib import Path

from comun.ficheros import RAIZ, leer_json, leer_jsonl

AQUI = RAIZ / "banco"
FUENTES = leer_json(AQUI / "fuentes.json")
GENERADORES = ("familias.py", "construir.py", "frases.py", "gsm8k.py", "loteria.py", "recuerdo.py")
LICENCIAS = {"Apache-2.0", "MIT", "CC0-1.0", "CC-BY-4.0", "CC-BY-3.0", "Unicode-3.0", "BOE-reutilizacion"}
QUIEN = {"personas", "oficial", "modelo", "programa"}
PALABRA = re.compile(r"[^\W\d_]{2,}")
# Órdenes en las que un texto largo es un aviso para quien usa el programa, nunca parte de un ejercicio.
AVISOS = {"print", "error", "add_argument", "ArgumentParser", "RuntimeError", "ValueError", "append", "SystemExit"}


def cita(texto: str, *, fuente: str) -> str:
    """Marca un texto literal copiado de una fuente registrada."""
    if fuente not in FUENTES:
        raise ValueError(f"fuente desconocida: {fuente}")
    return texto


def _nombre(n) -> str:
    return n.id if isinstance(n, ast.Name) else n.attr if isinstance(n, ast.Attribute) else ""


def revisar_codigo(codigo: str, fichero="?") -> list[str]:
    """Textos literales de más de 3 palabras sin fuente."""
    arbol = ast.parse(codigo)
    libres: set[int] = set()
    for n in ast.walk(arbol):
        if isinstance(n, (ast.Module, ast.FunctionDef, ast.ClassDef, ast.AsyncFunctionDef)) and n.body \
                and isinstance(n.body[0], ast.Expr) and isinstance(n.body[0].value, ast.Constant):
            libres.add(id(n.body[0].value))
        if isinstance(n, ast.Call):
            f = _nombre(n.func)
            es_cita = f == "cita" and any(k.arg == "fuente" and isinstance(k.value, ast.Constant) and k.value.value in FUENTES for k in n.keywords)
            # «append» solo se libra sobre la lista de problemas (p), que nunca va a un ejercicio.
            aviso = f in AVISOS and (f != "append" or _nombre(getattr(n.func, "value", None)) in ("p", "problemas"))
            if es_cita or aviso:
                libres |= {id(x) for x in ast.walk(n)}
        if isinstance(n, ast.Call) and _nombre(n.func) in ("compile", "search", "sub", "findall", "fullmatch", "finditer", "split", "match") and n.args:
            libres.add(id(n.args[0]))  # expresiones regulares
    mal = []
    for n in ast.walk(arbol):
        if isinstance(n, ast.JoinedStr) and id(n) not in libres:
            t = " ".join(v.value for v in n.values if isinstance(v, ast.Constant) and isinstance(v.value, str) and id(v) not in libres)
        elif isinstance(n, ast.Constant) and isinstance(n.value, str) and id(n) not in libres:
            t = n.value
        else:
            continue
        # Los identificadores (con guion bajo, barra o punto por dentro) no son frases.
        ps = [w for w in t.split() if PALABRA.search(w) and not re.search(r"\w[_/.:#=]\w|_", w)]
        if len(ps) > 3:
            mal.append(f"{fichero}:{n.lineno}: texto sin fuente: «{t[:70]}»")
    return mal


def _palabras_de_programa(t: str) -> list[str]:
    """Palabras que no debería poner un programa. Letras al azar sin vocales y nombres de datos, sí."""
    t = re.sub(r"dd/mm/yyyy|mm/dd/yyyy|\b(?:km|cm|mm|kg|mg|ml)\b", " ", t)
    return [p for p in re.findall(r"[^\W\d_]{2,}", t) if re.search(r"[aeiouáéíóúüy]", p.lower())]


CLAUDE = "2023-03-14"  # día en que se publicó: nada anterior puede ser suyo


@cache
def _fechas() -> dict:
    r = AQUI / "fechas.json"
    return leer_json(r)["frases"] if r.exists() else {}


def revisar_ejercicio(e: dict, frases) -> list[str]:
    """Problemas de procedencia de un ejercicio ya construido."""
    p = []
    pr = e.get("procedencia") or {}
    partes = pr.get("partes") or []
    if not partes:
        return ["sin procedencia"]
    if "".join(x.get("texto", "") for x in partes) != e.get("enunciado"):
        p.append("las partes no suman el enunciado")
    # Una pregunta general está copiada entera de una persona: no hay programa ni azar que apuntar, pero sí día y mensaje.
    copiada = e.get("corrector") == "recuerdo"
    for k in ("generador",) if copiada else ("generador", "codigo_sha256", "semilla"):
        if not pr.get(k):
            p.append(f"falta {k}")
    if copiada:
        x = partes[0]
        if len(partes) != 1 or x.get("quien") != "personas" or x.get("traduccion"):
            p.append("una pregunta general tiene que ser la copia entera de lo que escribió una persona")
        if not re.fullmatch(r"\d{4}-\d\d-\d\d", x.get("escrito") or "") or x["escrito"] >= CLAUDE:
            p.append(f"sin fecha anterior a Claude: {x.get('escrito')}")
    for x in partes:
        f = FUENTES.get(x.get("fuente"))
        if not f:
            p.append(f"fuente desconocida: {x.get('fuente')}")
            continue
        if x.get("licencia") != f["licencia"] or f["licencia"] not in LICENCIAS:
            p.append(f"licencia no admitida: {x.get('licencia')}")
        if x.get("quien") not in QUIEN:
            p.append("no dice quién lo escribió")
        if (t := x.get("traduccion")) and t["modelo_sha256"] not in FUENTES["modelo"]["modelos"]:
            p.append(f"traducida por un modelo no registrado: {t['modelo_sha256'][:12]}")
        if f["uso"] == "examen":
            p.append("fuente reservada para exámenes")
        if x["fuente"] == "programa":
            if mal := _palabras_de_programa(x["texto"]):
                p.append("palabras puestas por el programa: " + " ".join(mal[:5]))
        elif not x.get("lugar") or not str(x.get("url", "")).startswith("https://"):
            p.append(f"parte de {x['fuente']} sin lugar exacto")
        if x.get("frase"):
            if _fechas().get(x["frase"], {}).get("antes_de", "9999") >= CLAUDE:
                p.append(f"sin copia fechada anterior a Claude: {x['frase']}")
            if x["frase"] not in frases:
                p.append(f"frase no aprobada: {x['frase']}")
            else:
                es = frases[x["frase"]]["es"]
                patron = "".join(".+?" if re.fullmatch(r"\{[a-z_]+\}", t) else re.escape(t) for t in re.split(r"(\{[a-z_]+\})", es))
                if not re.fullmatch(patron, x["texto"], re.S):
                    p.append(f"el texto no es el de la frase {x['frase']}")
                elif relleno := _palabras_de_programa(" ".join(_huecos(es, x["texto"]))):
                    p.append("palabras en los huecos: " + " ".join(relleno[:5]))
    return p


def _huecos(frase: str, texto: str) -> list[str]:
    patron = "".join("(.+?)" if re.fullmatch(r"\{[a-z_]+\}", t) else re.escape(t) for t in re.split(r"(\{[a-z_]+\})", frase))
    m = re.fullmatch(patron, texto, re.S)
    return list(m.groups()) if m else []


def revisar_todo(ejercicios, frases) -> list[str]:
    mal = []
    for g in GENERADORES:
        r = AQUI / g
        if r.exists():
            mal += revisar_codigo(r.read_text("utf-8"), g)
    vistos: set[str] = set()
    for e in ejercicios:
        if e["id"] in vistos:
            mal.append(f"{e['id']}: repetido")
        vistos.add(e["id"])
        mal += [f"{e['id']}: {x}" for x in revisar_ejercicio(e, frases)]
    return mal


def main() -> int:
    from .construir import expandir
    from .frases import Frases

    d = RAIZ / "datos" / "es-1"
    rutas = [Path(r) for r in sys.argv[1:]] or [d / "banco.jsonl", d / "recuerdo.jsonl"]
    es = [expandir(e) for r in rutas for e in leer_jsonl(r)]
    mal = revisar_todo(es, Frases())
    for m in mal[:50]:
        print(m)
    print(f"{len(es)} ejercicios revisados, {len(mal)} problemas")
    return 1 if mal else 0


if __name__ == "__main__":
    sys.exit(main())
