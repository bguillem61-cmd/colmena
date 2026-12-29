"""Comprueba las órdenes de M-IFEval en español («al menos 3 párrafos», «sin comas»…).

Reglas escritas de nuevo a partir de las del proyecto M-IFEval (Apache-2.0, lightblue-tech). Diferencias: aquí se
cuentan palabras y frases con reglas sencillas en vez de spaCy, y el idioma se detecta por palabras frecuentes en
vez de langdetect. Por eso la nota puede variar un poco de la publicada; es la misma para todos los modelos.
"""

from __future__ import annotations

import json
import re
import unicodedata

from comun.idiomas import idioma

def palabras(t: str) -> list[str]:
    return re.findall(r"[^\W_]+(?:['’-][^\W_]+)*", t)


def _sin_vinetas(t: str) -> str:
    return re.sub(r"^\s*(?:\d+\.|[-*•])\s*", "", t, flags=re.M)


def frases(t: str) -> int:
    t = re.sub(r"\b(?:Sr|Sra|Dr|Dra|D|Dña|etc|p\. ej|EE\. UU|núm|pág)\.", lambda m: m.group(0).replace(".", ""), _sin_vinetas(t))
    t = re.sub(r"(?<=\d)\.(?=\d)", ",", t)
    return sum(1 for x in re.split(r"[.!?…]+(?=\s|$)|\n+", t) if palabras(x))


def _rel(d, n, k) -> bool:
    r = next(v for c, v in d.items() if "relation" in c)
    if r not in ("al menos", "como máximo"):
        raise ValueError(f"relación desconocida: {r}")
    return n >= d[k] if r == "al menos" else n <= d[k]


def _json(t):
    t = re.sub(r"^```(?:json)?|```$", "", t.strip(), flags=re.I).strip()
    try:
        json.loads(t)
        return True
    except (ValueError, RecursionError):
        return False


def _parrafos(t, sep):
    ps = re.split(sep, t)
    vacios = [i for i, p in enumerate(ps) if not p.strip()]
    if any(0 < i < len(ps) - 1 for i in vacios):
        return -1
    return len(ps) - len(vacios)


def _primera(t, d):
    ps = t.split("\n\n")
    if sum(bool(p.strip()) for p in ps) != d["num_paragraphs"] or d["nth_paragraph"] > len(ps):
        return False
    q = d["first_word"].lower().split()
    return [re.sub(r"[^\w]", "", w).lower() for w in ps[d["nth_paragraph"] - 1].split()][:len(q)] == q


def _dos(t):
    ps = t.split("******")
    v = [p.strip() for p in ps if p.strip()]
    return not any(not p.strip() for p in ps[1:-1]) and len(v) == 2 and v[0] != v[1]


def _mayus(t, f):
    s = [c for c in unicodedata.normalize("NFKD", t) if c.isalpha()]
    return bool(s) and all(f(c) for c in s) and idioma(t) == "es"


def _resaltados(t):
    return sum(bool(x.strip("* ")) for x in re.findall(r"\*[^\n*]*\*", t)) + sum(bool(x.strip("* ")) for x in re.findall(r"\*\*[^\n*]*\*\*", t))


REGLAS = {
    "length_constraints:number_sentences": lambda t, d: _rel(d, frases(t), "num_sentences"),
    "length_constraints:number_words": lambda t, d: _rel(d, len(palabras(_sin_vinetas(t))), "num_words"),
    "length_constraints:number_paragraphs": lambda t, d: _parrafos(t, r"\s?\*\*\*\s?") == d["num_paragraphs"],
    "length_constraints:nth_paragraph_first_word": _primera,
    "change_case:capital_word_frequency": lambda t, d: _rel(d, sum(p.isupper() for p in palabras(t)), "capital_frequency"),
    "change_case:spanish_capital": lambda t, d: _mayus(t, str.isupper),
    "change_case:spanish_lowercase": lambda t, d: _mayus(t, str.islower),
    "special_character:tildes": lambda t, d: _rel(d, sum(bool(re.search("[áéíóúÁÉÍÓÚ]", p)) for p in palabras(t)), "num_words"),
    "special_character:enie": lambda t, d: sum("ñ" in p.lower() for p in palabras(t)) == d["let_frequency"],
    "special_character:dieresis": lambda t, d: sum("ü" in p.lower() for p in palabras(t)) == d["let_frequency"],
    "detectable_format:title": lambda t, d: any(x.strip("<> ") for x in re.findall(r"<<[^\n]+>>", t)),
    "detectable_format:number_bullet_lists": lambda t, d: len(re.findall(r"^\s*\*[^*].*$", t, re.M)) == d["num_bullets"],
    "detectable_format:json_format": lambda t, d: _json(t),
    "detectable_format:multiple_sections": lambda t, d: len(re.split(r"\s?" + re.escape(d["section_spliter"]) + r"\s?\d+\s?", t)) - 1 >= d["num_sections"],
    "detectable_format:number_highlighted_sections": lambda t, d: _resaltados(t) >= d["num_highlights"],
    "detectable_format:constrained_response": lambda t, d: any(x in t for x in ("Sí.", "No.", "Quizás.")),
    "detectable_content:number_placeholders": lambda t, d: len(re.findall(r"\[.*?\]", t)) >= d["num_placeholders"],
    "detectable_content:postscript": lambda t, d: bool(re.search(r"p\.\s?d\." if d["postscript_marker"] == "P.D." else re.escape(d["postscript_marker"].lower()), t.lower())),
    "keywords:existence": lambda t, d: all(re.search(re.escape(k), t, re.I) for k in d["keywords"]),
    "keywords:frequency": lambda t, d: _rel(d, len(re.findall(re.escape(d["keyword"]), t, re.I)), "frequency"),
    "keywords:forbidden_words": lambda t, d: not any(re.search(rf"\b{re.escape(k)}\b", t, re.I) for k in d["forbidden_words"]),
    "keywords:letter_frequency": lambda t, d: _rel(d, t.lower().count(d["letter"].lower()), "let_frequency"),
    "language:response_language": lambda t, d: idioma(t) == d["language"],
    "startend:end_checker": lambda t, d: t.strip().strip('"').lower().rstrip(".").endswith(d["end_phrase"].strip().lower().rstrip(".")),
    "startend:quotation": lambda t, d: len(t.strip()) > 1 and t.strip()[0] == t.strip()[-1] == '"',
    "punctuation:question_marks": lambda t, d: any(x.strip("¿? ") for x in re.findall(r"¿[^?]*\?", t)),
    "punctuation:exclamation_marks": lambda t, d: any(x.strip("¡! ") for x in re.findall(r"¡[^!]*!", t)),
    "punctuation:no_comma": lambda t, d: "," not in t,
    "combination:two_responses": lambda t, d: _dos(t),
    "combination:repeat_prompt": lambda t, d: t.strip().lower().startswith(d["prompt_to_repeat"].strip().lower()),
}


def cumple(p: dict, t: str) -> tuple[bool, bool]:
    """(estricta, laxa). Laxa, como en IFEval: también vale si falla solo por la primera o la última línea o por asteriscos."""
    pares = [(REGLAS[o.split(":", 1)[1]], {k: v for k, v in d.items() if v is not None}) for o, d in zip(p["ordenes"], p["datos"], strict=True)]
    if not t.strip():
        return False, False
    ls = t.split("\n")
    v = {t, "\n".join(ls[1:]).strip(), "\n".join(ls[:-1]).strip(), "\n".join(ls[1:-1]).strip()}
    v |= {x.replace("*", "") for x in v}
    return all(f(t, d) for f, d in pares), all(any(x.strip() and f(x, d) for x in v) for f, d in pares)
