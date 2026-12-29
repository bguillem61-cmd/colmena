"""Las 25 reglas de IFEval («sin comas», «al menos 3 párrafos»…) en español, catalán e inglés.

Siguen el código oficial (Google Research, Apache-2.0), escrito aquí sin bibliotecas externas y sin ejecutar
nada de lo que escribe el modelo. Diferencias con el oficial: las frases se cuentan con una regla de puntuación
en vez de con un modelo estadístico, el idioma se mira con idioma.py, y en español y catalán también valen las
comillas « » y “ ”. Las dos versiones se corrigen siempre con las mismas reglas.
"""

from __future__ import annotations

import json
import re

from .idioma import detectar

COMILLAS = {'"': '"', "“": "”", "«": "»"}


def _cumple(relacion: str, n: int, meta) -> bool:
    if relacion not in ("less than", "at least"):
        raise ValueError(f"relación desconocida: {relacion}")
    return n < meta if relacion == "less than" else n >= meta


def _palabras(t: str) -> list[str]:
    return re.findall(r"\w+", t)


def frases(t: str) -> int:
    """Cuenta frases: un final de puntuación seguido de espacio y de algo que empieza frase."""
    t = re.sub(r"(?m)^\s*\d+[.)]\s+", "", t.strip())  # el número de una lista no es una frase
    t = re.sub(r"(?<=\d)[.](?=\d)", ",", t)
    t = re.sub(r"\b(Sr|Sra|Dr|Dra|Mr|Mrs|Ms|St|etc|vs|[A-Z])\.(?=\s)", r"\1", t)
    return len([x for x in re.split(r"(?<=[.!?…])[\"'”»)\]*]*\s+(?=[\"'“«¿¡(\[*#\-]*[^\W_])", t) if x.strip()])


def _comas(t, a, i, p):
    return "," not in t


def _mayusculas(t, a, i, p):
    return t.isupper() and detectar(t.lower()) in (i, None)


def _minusculas(t, a, i, p):
    return t.islower() and detectar(t) in (i, None)


def _palabras_mayusculas(t, a, i, p):
    n = sum(w.isupper() for w in re.findall(r"[^\W_]+(?:[-'’.][^\W_]+)*", t))
    return _cumple(a["capital_relation"], n, a["capital_frequency"])


def _repetir(t, a, i, p):
    return t.strip().lower().startswith(a["prompt_to_repeat"].strip().lower())


def _dos_respuestas(t, a, i, p):
    r = t.split("******")
    if any(not x.strip() for x in r[1:-1]):
        return False
    r = [x.strip() for x in r if x.strip()]
    return len(r) == 2 and r[0] != r[1]


def _huecos(t, a, i, p):
    return len(re.findall(r"\[.*?\]", t)) >= a["num_placeholders"]


def _posdata(t, a, i, p):
    letras = [re.escape(c) for c in a["postscript_marker"].lower() if c.isalpha()]
    return bool(re.search(r"(?<!\w)" + r"\.?\s?".join(letras), t.lower()))


def opciones_del_enunciado(p: str) -> list[str]:
    """Las frases permitidas, copiadas de la propia pregunta (el oficial las tiene fijas en el código)."""
    r = re.findall(r"\b((?:mi respuesta es|la meva resposta és|my answer is) [^\W\d_]+(?: [^\W\d_]+)?)", p, re.I)
    return list(dict.fromkeys(r))


def _respuesta_cerrada(t, a, i, p):
    return any(o.lower() in t.lower() for o in opciones_del_enunciado(p))


def _json(t, a, i, p):
    t = re.sub(r"^```(?:json)?|```$", "", t.strip(), flags=re.I).strip()
    try:
        json.loads(t)
        return True
    except (ValueError, RecursionError):
        return False


def _secciones(t, a, i, p):
    return len(re.findall(r"\s?" + re.escape(a["section_spliter"]) + r"\s?\d+\s?", t)) >= a["num_sections"]


def _vinetas(t, a, i, p):
    return len(re.findall(r"^\s*\*[^\*].*$", t, re.M)) + len(re.findall(r"^\s*-.*$", t, re.M)) == a["num_bullets"]


def _destacados(t, a, i, p):
    n = sum(bool(x.strip("*").strip()) for x in re.findall(r"\*[^\n\*]*\*", t))
    n += sum(bool(x[2:-2].strip()) for x in re.findall(r"\*\*[^\n\*]*\*\*", t))
    return n >= a["num_highlights"]


def _titulo(t, a, i, p):
    return any(x.lstrip("<").rstrip(">").strip() for x in re.findall(r"<<[^\n]+>>", t))


def _contiene(t, a, i, p):
    return all(k.lower() in t.lower() for k in a["keywords"])


def _prohibidas(t, a, i, p):
    return not any(re.search(r"\b" + re.escape(k) + r"\b", t, re.I) for k in a["forbidden_words"])


def _frecuencia(t, a, i, p):
    return _cumple(a["relation"], t.lower().count(a["keyword"].strip().lower()), a["frequency"])


def _letra(t, a, i, p):
    return _cumple(a["let_relation"], t.lower().count(a["letter"].lower()), a["let_frequency"])


def _idioma(t, a, i, p):
    return detectar(t) == a["language"]


def _parrafo_n(t, a, i, p):
    ps = re.split(r"\n\n", t)
    n = sum(bool(x.strip()) for x in ps)
    if n != a["num_paragraphs"] or a["nth_paragraph"] > n:
        return False
    x = ps[a["nth_paragraph"] - 1].strip().lstrip("'\"“«¿¡*").lower()
    q = a["first_word"].strip().lower()
    return x.startswith(q) and not re.match(r"\w", x[len(q):])


def _parrafos(t, a, i, p):
    ps = re.split(r"\s?\*\*\*\s?", t)
    if any(not x.strip() for x in ps[1:-1]):
        return False
    return sum(bool(x.strip()) for x in ps) == a["num_paragraphs"]


def _final(t, a, i, p):
    return t.strip().strip("\"”»").lower().endswith(a["end_phrase"].strip().lower())


def _comillas(t, a, i, p):
    t = t.strip()
    pares = COMILLAS if i in ("es", "ca") else {'"': '"'}
    return len(t) > 1 and pares.get(t[0]) == t[-1]


REGLAS = {
    "punctuation:no_comma": _comas, "change_case:capital_word_frequency": _palabras_mayusculas,
    "change_case:english_capital": _mayusculas, "change_case:spanish_capital": _mayusculas, "change_case:catalan_capital": _mayusculas,
    "change_case:english_lowercase": _minusculas, "change_case:spanish_lowercase": _minusculas, "change_case:catalan_lowercase": _minusculas,
    "combination:repeat_prompt": _repetir, "combination:two_responses": _dos_respuestas,
    "detectable_content:number_placeholders": _huecos, "detectable_content:postscript": _posdata,
    "detectable_format:constrained_response": _respuesta_cerrada, "detectable_format:json_format": _json,
    "detectable_format:multiple_sections": _secciones, "detectable_format:number_bullet_lists": _vinetas,
    "detectable_format:number_highlighted_sections": _destacados, "detectable_format:title": _titulo,
    "keywords:existence": _contiene, "keywords:forbidden_words": _prohibidas, "keywords:frequency": _frecuencia,
    "keywords:letter_frequency": _letra, "language:response_language": _idioma,
    "length_constraints:nth_paragraph_first_word": _parrafo_n, "length_constraints:number_paragraphs": _parrafos,
    "length_constraints:number_sentences": lambda t, a, i, p: _cumple(a["relation"], frases(t), a["num_sentences"]),
    "length_constraints:number_words": lambda t, a, i, p: _cumple(a["relation"], len(_palabras(t)), a["num_words"]),
    "startend:end_checker": _final, "startend:quotation": _comillas,
}


def variantes(t: str) -> list[str]:
    """La nota amplia de IFEval: también vale si sobra la primera o la última línea o los asteriscos."""
    ls = t.split("\n")
    r = [t, "\n".join(ls[1:]).strip(), "\n".join(ls[:-1]).strip(), "\n".join(ls[1:-1]).strip()]
    return list(dict.fromkeys(r + [x.replace("*", "") for x in r]))


def corregir(reglas: list[dict], texto: str, idioma: str, enunciado: str) -> tuple[bool, bool]:
    """(estricta, amplia): se cumplen todas las reglas de la pregunta."""
    def una(r, t):
        return bool(t.strip()) and REGLAS[r["id"]](t, r["args"], idioma, enunciado)
    e = all(una(r, texto) for r in reglas)
    return e, e or all(any(una(r, v) for v in variantes(texto)) for r in reglas)
