"""Correctores de respuestas. Cada uno da dos notas:

- estricta: la respuesta es exactamente lo pedido y nada más;
- robusta: el resultado correcto está dicho con claridad, aunque haya explicación alrededor.

Las formas que se aceptan salen de leer respuestas de verdad de los modelos: tablas, notas al final, negritas…
No se ejecuta nunca nada de lo que escribe el modelo: solo se leen números, listas y textos con reglas
sencillas, y como mucho 64 KB. En los exámenes se publican las dos notas; la que cuenta es la robusta, para
que aprender un formato no parezca aprender a resolver.
"""

from __future__ import annotations

import json
import re
import unicodedata
from dataclasses import dataclass
from decimal import Decimal
from fractions import Fraction

from .idiomas import es_o_en

MAX_TEXTO = 65536


@dataclass(frozen=True)
class Nota:
    estricta: bool
    robusta: bool
    limpia: bool = True  # en español, sin caracteres extraños y sin pasarse de largo


# --- Limpieza ---

def normal(t: str) -> str:
    return unicodedata.normalize("NFC", t).replace("\u00a0", " ").replace("\u202f", " ").strip()


_MARCAS = str.maketrans({"−": "-", "–": "-", "“": '"', "”": '"', "«": '"', "»": '"', "‘": "'", "’": "'", "\u200b": None})


def _pelar(t: str) -> str:
    """Quita signos de formato alrededor: negritas, comillas, vallas de código, dólares y punto final."""
    t = normal(t).translate(_MARCAS)
    t = re.sub(r"^```[a-zA-Z]*\n?|\n?```$", "", t).strip()
    antes = None
    while antes != t:
        antes = t
        t = t.strip().strip("*`$").strip()
        if len(t) > 1 and t[0] == t[-1] and t[0] in "\"'":
            t = t[1:-1]
        if t.endswith(".") and not t.endswith(".."):
            t = t[:-1]
        if t.startswith("\\(") and t.endswith("\\)"):
            t = t[2:-2]
        m = re.fullmatch(r"\\boxed\{(.*)\}", t, re.S)
        if m:
            t = m.group(1)
    return t


_TEX = [(re.compile(r"\\(?:d|t)?frac\{([^{}]*)\}\{([^{}]*)\}"), r"\1/\2"), (re.compile(r"\\(?:left|right|,|;|!|quad)"), ""),
        (re.compile(r"\\text\{([^{}]*)\}"), r"\1"), (re.compile(r"\\([\[\]{}])"), r"\1"), (re.compile(r"\\cdot|\\times"), "*")]


def _sin_tex(t: str) -> str:
    for r, c in _TEX:
        t = r.sub(c, t)
    return t


# --- Números escritos a la española o a la inglesa ---

NUM = r"[-+]?(?:\d{1,3}(?:[ \u2009']\d{3})+|\d+(?:[.,]\d+)*)(?:\s?/\s?\d+)?|[-+]?[.,]\d+"


def leer_numeros(s: str) -> set[Fraction]:
    """Todos los valores que puede querer decir un número escrito. «1.234» puede ser 1234 o 1,234."""
    s = s.strip().replace("\u2009", "").replace("'", "").rstrip(".,").replace(" ", "")
    if "/" in s:
        a, b = s.split("/", 1)
        try:
            return {Fraction(int(a), int(b))}
        except (ValueError, ZeroDivisionError):
            return set()
    r = set()

    def pon(x):
        try:
            r.add(Fraction(x))
        except (ValueError, ZeroDivisionError):
            pass
    p, c = s.count("."), s.count(",")
    if not p and not c:
        pon(s)
    elif p and c:
        dec = max(s.rfind("."), s.rfind(","))
        ent, fr = re.sub(r"[.,]", "", s[:dec]), s[dec + 1:]
        if (s[dec] == "." and p == 1) or (s[dec] == "," and c == 1):
            pon(ent + "." + fr)
        else:
            pon(re.sub(r"[.,]", "", s))
    else:
        sep = "." if p else ","
        if p + c == 1:
            pon(s.replace(sep, "."))
        if re.fullmatch(rf"[-+]?\d{{1,3}}(?:\{sep}\d{{3}})+", s):
            pon(s.replace(sep, ""))
    return r


def _potencias(t: str) -> str:
    """8,129 × 10⁻³ pasa a 0.008129."""
    t = re.sub(r"(?<=10)([⁻⁺]?[⁰¹²³⁴⁵⁶⁷⁸⁹]+)", lambda m: "^" + m.group(1).translate(str.maketrans("⁰¹²³⁴⁵⁶⁷⁸⁹⁻⁺", "0123456789-+")), t)
    return re.sub(r"(\d+(?:[.,]\d+)?)\s*[*×x·]\s*10\s*(?:\^|\*\*)\s*[{(]?([-+]?\d{1,2})[)}]?",
                  lambda m: format(Decimal(m.group(1).replace(",", ".")).scaleb(int(m.group(2))), "f"), t)


_NUM = re.compile(r"(?<![\w.,/^])[-+]?(?:\d{1,3}(?:[ \u2009']\d{3})+(?![\d])|\d+(?:[.,]\d+)*|[.,]\d+)(?:\s?/\s?\d+)?")


def numeros(t: str) -> list[str]:
    t = _potencias(_sin_tex(t.translate(_MARCAS)))
    # Las horas (12:18) y el nombre de una base («en base 2») no son el resultado, salvo que no haya otra cosa.
    solo = re.sub(r"(?i)\b\d{1,2}:\d{2}\b|\bbase\s+\**\d+", " ", t)
    return [m.group(0) for m in _NUM.finditer(solo)] or [m.group(0) for m in _NUM.finditer(t)]


def _dado(f: str) -> str | None:
    """El número que una línea da como resultado: el único que va en negrita, si lo hay; si no, el último."""
    n = [x for y in re.findall(r"\*\*(.+?)\*\*", f) if len(y.split()) <= 4 and len(x := numeros(y)) == 1]
    return n[0][0] if len(n) == 1 else (numeros(f) or [None])[-1]


_CIERRE = re.compile(r"(?i)(?:respuesta|resultado|soluci[oó]n|answer|resto|total)(?:\s+(?:final|correcta|es))*\s*[:=]\s*")


# «Nota: …» o «Notas sobre algunas palabras: …». Hace falta el «:», porque «notas» también puede ser la respuesta.
_NOTA = re.compile(r"(?i)^[\s>*_(]*(?:notas?|aclaraci[oó]n(?:es)?|observaci[oó]n(?:es)?|note)\b[^\n:]{0,60}:(.*)$")
_CORTESIA = re.compile(r"(?i)^[\s*_¡¿]*(?:espero|si (?:tienes|necesitas|quieres|deseas)|quieres que|necesitas (?:que|algo|ayuda)|te gustar[ií]a|av[ií]same)\b")


def _sin_notas(t: str) -> str:
    """Quita los comentarios que un modelo añade detrás de la respuesta: párrafos de «Nota:» y despedidas."""
    r, saltar, titulo = [], False, False
    for l in t.split("\n"):
        if any(x.strip() for x in r) and (m := _NOTA.match(l)):
            saltar, titulo = True, not m.group(1).strip(" *_")  # si solo es el título, la nota viene después
            continue
        if saltar:
            if l.strip():
                titulo = False
                continue
            saltar = titulo
        r.append(l)
    while len(r) > 1 and (not r[-1].strip() or _CORTESIA.match(r[-1])):
        r.pop()
    return "\n".join(r)


def final(t: str) -> str:
    """El trozo donde se da la respuesta: lo que sigue a «Respuesta:» o a \\boxed; si no, la última línea."""
    t = normal(t)
    if m := list(re.finditer(r"\\boxed\{((?:[^{}]|\{[^{}]*\})*)\}", t)):
        return m[-1].group(1)
    t = re.sub(r"(?m)^[ \t]*```\w*[ \t]*$", "", _sin_notas(t))
    lineas = lambda x: [l.strip() for l in x.split("\n") if l.strip(" *`$-_")]
    if (m := list(_CIERRE.finditer(t))) and (ls := lineas(t[m[-1].end():])):
        # «Resultado:» y en la línea siguiente «La palabra es:» y en la otra, por fin, la palabra
        l = next((l for l in ls if not l.rstrip(" *_").endswith(":")), ls[0])
    else:
        l = (lineas(t) or [""])[-1]
    if l.count("**") % 2:  # una negrita que se abrió o se cierra en otra línea («** 42»); dentro de 3*x**2 es una potencia
        l = l.removeprefix("**") if l.startswith("**") else l.removesuffix("**")
    return l.strip()


# --- Listas ---

def _elemento(x: str) -> str:
    x = _pelar(x)
    v = leer_numeros(x) if re.fullmatch(NUM, x) else set()
    if len(v) >= 1 and re.fullmatch(r"[-+]?\d+", x):
        return str(int(x))
    if v:
        return str(min(v, key=lambda f: (f.denominator == 1, f)))
    return x


def leer_lista(t: str):
    """Lee listas como [1, 'a', [2, 3]] sin evaluar nada. Devuelve None si no es una lista."""
    t = _sin_tex(t.translate(_MARCAS)).strip()
    i, n = 0, len(t)

    def espacios():
        nonlocal i
        while i < n and t[i] in " \n\t\r":
            i += 1

    def valor(prof):
        nonlocal i
        espacios()
        if i < n and t[i] in "[({":
            if prof > 3:
                raise ValueError
            cierre = {"[": "]", "(": ")", "{": "}"}[t[i]]
            i += 1
            r = []
            espacios()
            if i < n and t[i] == cierre:
                i += 1
                return r
            while True:
                r.append(valor(prof + 1))
                espacios()
                if i >= n:
                    raise ValueError
                if t[i] in ",;":
                    i += 1
                    continue
                if t[i] == cierre:
                    i += 1
                    return r
                raise ValueError
        if i < n and t[i] in "\"'":
            q = t[i]
            j = t.find(q, i + 1)
            if j < 0:
                raise ValueError
            r = t[i + 1:j]
            i = j + 1
            return _elemento(r)
        j = i
        while j < n and t[j] not in ",;[](){}\n":
            j += 1
        r = t[i:j].strip()
        if not r:
            raise ValueError
        i = j
        return _elemento(r)

    try:
        r = valor(0)
        espacios()
        return r if i == n and isinstance(r, list) else None
    except (ValueError, RecursionError):
        return None


def _corchetes(t: str, abre="[", cierra="]") -> list[str]:
    """Trozos [ ... ] de primer nivel, en orden."""
    r, prof, ini = [], 0, 0
    for i, c in enumerate(t):
        if c == abre:
            if prof == 0:
                ini = i
            prof += 1
        elif c == cierra and prof:
            prof -= 1
            if prof == 0:
                r.append(t[ini:i + 1])
    return r


_VINETA = re.compile(r"^\s*(?:[-*•]|\d+[.)])\s+(.+?)\s*$")
_VERBO = re.compile(r"(?i)\b(?:es|son|ser[aá]n?|ser[ií]an?|quedan?)\s+(?!.*\b(?:es|son|ser[aá]n?|ser[ií]an?|quedan?)\s)")


def _vinetas(t: str) -> tuple[int, list]:
    """La última lista escrita en vertical, con guiones, asteriscos o números, y dónde empieza. (-1, []) si no hay."""
    bloques: list[tuple[int, list]] = [(0, [])]
    pos = 0
    for l in t.split("\n"):
        if m := _VINETA.match(l):
            if not bloques[-1][1]:
                bloques[-1] = (pos, [])
            x = m.group(1).replace("**", "")  # «**a**nillo»: hay quien marca la primera letra
            bloques[-1][1].append(y if (y := leer_lista(x)) is not None else _elemento(x))
        elif l.strip():
            bloques.append((pos, []))
        pos += len(l) + 1
    return next((b for b in reversed(bloques) if len(b[1]) > 1), (-1, []))


def _lista_en_linea(f: str):
    """Una lista escrita en una frase: «(2, 5, 19)», «son 2, 5 y 19», «casa; perro»."""
    for c in reversed(_corchetes(f, "(", ")")):
        if "," in c and (l := leer_lista(c)) is not None:
            return l
    f = f.replace("**", "").strip().strip("*`").strip()
    f = f[:-1] if f.endswith(".") else f
    f = f.split(":")[-1].strip() if ":" in f else f[m.end():] if (m := _VERBO.search(f)) else f
    f = re.sub(r"\s+(?:y|e)\s+", ", ", f)
    if "," in f or ";" in f:
        return leer_lista("[" + f + "]")
    return [_elemento(f)] if f and " " not in f else None


def _ultima_lista(t: str, vertical=False):
    """La lista que da como resultado. Manda la que va más abajo: antes suele estar copiada la del enunciado."""
    t = _sin_tex(_sin_notas(normal(t)).translate(_MARCAS))
    pos, v = _vinetas(t)
    # Cosas sueltas y no los pasos de una explicación.
    sueltas = bool(v) and (vertical or all(isinstance(x, list) for x in v) or all(not isinstance(x, list) and " " not in x for x in v))
    f = final(t)
    if cs := [(t.rfind(c), l) for c in _corchetes(t) if (l := leer_lista(c)) is not None]:
        donde, l = cs[-1]
        if sueltas and (pos > donde or isinstance(v[0], list)):
            return v
        # Entre corchetes está la última, salvo que la línea final dé otra entre paréntesis.
        p = [x for x in _corchetes(f, "(", ")") if "," in x and leer_lista(x) is not None]
        return leer_lista(p[-1]) if p and "[" not in f and t.rfind(p[-1]) > donde else l
    return v if sueltas else _lista_en_linea(f) or v or None


def _norm(x):
    return [_norm(y) for y in x] if isinstance(x, list) else _elemento(str(x))


def _cerca(a, b, tol: Fraction) -> bool:
    if isinstance(a, list) or isinstance(b, list):
        return isinstance(a, list) and isinstance(b, list) and len(a) == len(b) and all(_cerca(x, y, tol) for x, y in zip(a, b))
    if a == b:
        return True
    va, vb = _valores(a), _valores(b)
    return any(abs(x - y) <= tol for x in va for y in vb)


def _valores(x: str) -> set[Fraction]:
    try:
        return {Fraction(x)}
    except (ValueError, ZeroDivisionError):
        return leer_numeros(x) if re.fullmatch(NUM, x) else set()


def _clave(x):
    return json.dumps(x, ensure_ascii=False)


# --- Polinomios de una variable ---

def leer_polinomio(t: str, var: str) -> dict[int, Fraction] | None:
    """3*x**2 - x/2 + 1, 3x² − x + 1… Sin evaluar nada."""
    t = _sin_tex(normal(t).translate(_MARCAS)).replace(" ", "").replace("**", "^").replace("·", "*").replace("×", "*")
    for s, d in zip("⁰¹²³⁴⁵⁶⁷⁸⁹", "0123456789"):
        t = re.sub(rf"(?<=[{var}⁰¹²³⁴⁵⁶⁷⁸⁹\d]){s}", ("^" if "^" not in t else "^") + d, t)
    t = re.sub(r"\^\{(\d+)\}", r"^\1", t)
    if not t or len(t) > 400:
        return None
    r: dict[int, Fraction] = {}
    pos = 0
    term = re.compile(rf"([+-]?)(?:(\d+(?:\.\d+)?)(?:/(\d+))?\*?)?({re.escape(var)}(?:\^(\d+))?)?(?:/(\d+))?")
    while pos < len(t):
        m = term.match(t, pos)
        if not m or m.end() == pos or not (m.group(2) or m.group(4)) or (pos and not m.group(1)):
            return None
        try:
            c = Fraction(m.group(2) or 1) / int(m.group(3) or 1) / int(m.group(6) or 1)
        except ZeroDivisionError:
            return None
        g = int(m.group(5) or 1) if m.group(4) else 0
        r[g] = r.get(g, Fraction(0)) + (-c if m.group(1) == "-" else c)
        pos = m.end()
    return {g: c for g, c in r.items() if c}


# --- Correctores ---

def _numero(p, t, exacto):
    ok = {Fraction(x) for x in p["respuesta"]} if isinstance(p["respuesta"], list) else {Fraction(p["respuesta"])}
    tol = Fraction(p.get("tolerancia", "0"))
    bien = lambda s: any(abs(v - o) <= tol for v in leer_numeros(s) for o in ok)
    u = _sin_tex(_pelar(t))
    if exacto:
        return bool(re.fullmatch(NUM, u)) and bien(u)
    n = _dado(final(t)) or _dado(_sin_notas(normal(t)))
    return n is not None and bien(n)


def _lista(p, t, exacto):
    e = _norm(p["respuesta"])
    tol = Fraction(p.get("tolerancia", "0"))
    if (a := p.get("alfabeto")) and not exacto:
        # Listas de dos o tres marcas («f, m, f»), también escritas junto a cada palabra («casa: f») o en una tabla.
        una = f"({'|'.join(map(re.escape, a))})(?![\\w])"
        junto = re.compile(rf"[:=(|\-–]\s*\**{una}")
        u = _sin_notas(normal(t))
        if len(v := re.findall(rf"(?<![\w]){una}", final(t)) or re.findall(rf"(?<![\w]){una}", u)) != len(e):
            v = junto.findall(u)
        if len(v) != len(e):  # un renglón por palabra; lo que hay antes o después (títulos, resúmenes) no cuenta
            grupos = [[]]
            for l in u.split("\n"):
                if m := junto.search(l):
                    grupos[-1].append(m.group(1))
                elif grupos[-1]:
                    grupos.append([])
            v = next((g for g in reversed(grupos) if len(g) == len(e)), v)
        return v == e
    l = leer_lista(_pelar(t)) if exacto else _ultima_lista(t, p.get("guiones", False))
    if exacto and l is None and "," in t and "\n" not in t.strip():
        l = leer_lista("[" + _pelar(t) + "]")
    if l is None:
        return False
    l = _norm(l)
    if p.get("unicos"):  # «2, 2, 3» y «2, 3» son la misma lista de factores
        l, e = sorted(set(map(_clave, l))), sorted(set(map(_clave, e)))
        return l == e
    if p.get("orden", True):
        return _cerca(l, e, tol)
    return sorted(map(_clave, l)) == sorted(map(_clave, e))


def _texto(p, t, exacto):
    ops = [_pelar(x) for x in p["respuesta"]]
    if not p.get("mayusculas", True):
        ops, igual = [x.casefold() for x in ops], str.casefold
    else:
        igual = str
    vistos = {igual(_pelar(t))}
    if not exacto:
        f = final(t).translate(_MARCAS)
        vistos.add(igual(_pelar(f)))
        # Lo que va entre comillas o en negrita vale si como mucho hay dos cosas distintas: soltar una lista no es contestar.
        marcadas = {igual(_pelar(x)) for x in re.findall(r"\*\*(.+?)\*\*|\"([^\"]+)\"|`([^`]+)`|'([^']+)'", f) for x in x if x}
        vistos |= marcadas if len(marcadas) <= 2 else set()
        if ":" in f:
            vistos.add(igual(_pelar(f.split(":", 1)[1])))
        if p.get("ultima_palabra") and (ps := re.findall(r"[^\W\d_]+(?:-[^\W\d_]+)*", f)):
            vistos.add(igual(ps[-1]))
    pun = lambda s: s.strip(" .;,:!¡¿?\"'") if p.get("puntuacion") is False else s
    ops = {pun(o) for o in ops}
    if exacto:
        return pun(next(iter(vistos))) in ops
    v = [x for x in vistos if pun(x) in ops]
    return bool(v)


def _opcion(p, t, exacto):
    ops, ok = [x.casefold() for x in p["opciones"]], p["respuesta"].casefold()
    u = _pelar(t).casefold()
    if exacto:
        return u == ok
    for z in (final(t).casefold(), normal(t).casefold()):
        hay = [(m.start(), o) for o in ops for m in re.finditer(rf"(?<![\w]){re.escape(o)}(?![\w])", z)]
        # una opción que forma parte de otra más larga en el mismo sitio no cuenta
        hay = [(i, o) for i, o in hay if not any(i2 <= i and i + len(o) <= i2 + len(o2) and len(o2) > len(o) for i2, o2 in hay)]
        dist = {o for _, o in hay}
        if len(dist) == 1:
            return dist == {ok}
        if dist:
            return False
    return False


def _objetos(t: str) -> list[dict]:
    """Objetos JSON dentro de un texto, con el lector estándar (no ejecuta nada)."""
    d, r, i = json.JSONDecoder(), [], 0
    while (i := t.find("{", i)) >= 0 and len(r) < 20:
        try:
            o, n = d.raw_decode(t[i:])
            if isinstance(o, dict):
                r.append(o)
            i += n
        except (json.JSONDecodeError, RecursionError):
            i += 1
    return r


def _json(p, t, exacto):
    # «de hoy» y «hoy» dicen lo mismo cuando el valor es un trozo de una frase.
    corta = (lambda v: re.sub(r"^(?:(?:de|del|la|el|los|las|a|al|en|para|por|un|una|unos|unas)\s+)+(?=\S)", "", v)) if p.get("sin_articulos") else (lambda v: v)
    valor = lambda v: corta(normal("" if v is None else str(v)).casefold().rstrip("."))
    e = {k: valor(v) for k, v in p["respuesta"].items()}
    if exacto:
        try:
            o = json.loads(re.sub(r"^```(?:json)?\n|\n```$", "", normal(t)))
        except (json.JSONDecodeError, RecursionError):
            return False
        os_ = [o] if isinstance(o, dict) else []
    else:
        os_ = _objetos(_sin_notas(normal(t)))[-1:]
    if not os_:
        return False
    o = os_[0]
    if set(o) != set(e) or any(isinstance(v, (dict, list)) for v in o.values()):
        return False
    return all(valor(v) == e[k] for k, v in o.items())


def _polinomio(p, t, exacto):
    v = p["variable"]
    e = {int(g): Fraction(c) for g, c in p["respuesta"].items()}
    if exacto:
        return leer_polinomio(_pelar(t), v) == e
    f = final(t).strip().strip("*`$ ").rstrip(".").strip("*`$ ")
    return any(leer_polinomio(x.strip().strip("*`$ "), v) == e for x in ([f] + ([f.split("=")[-1]] if "=" in f else []) + ([f.split(":")[-1]] if ":" in f else [])))


def _hora(p, t, exacto):
    e = p["respuesta"]
    H = r"(?<!\d)([01]?\d|2[0-3]):([0-5]\d)(?!\d)"
    f = _pelar(t) if exacto else final(t)
    if not exacto and len(n := [x for x in re.findall(r"\*\*(.+?)\*\*", f) if len(re.findall(H, x)) == 1]) == 1:
        f = n[0]  # la única hora en negrita
    m = [re.fullmatch(H + r"(?:\s*h)?", f)] if exacto else list(re.finditer(H, f)) or list(re.finditer(H, _sin_notas(t)))
    m = [x for x in m if x]
    return bool(m) and f"{int(m[-1].group(1)):02d}:{m[-1].group(2)}" == e


CORRECTORES = {"numero/1": _numero, "lista/1": _lista, "texto/1": _texto, "opcion/1": _opcion, "json/1": _json,
               "polinomio/1": _polinomio, "hora/1": _hora}

def limpia(t: str, max_caracteres=3000) -> bool:
    """¿Es una respuesta en español, de tamaño razonable y sin caracteres de otras escrituras?"""
    if len(t) > max_caracteres or re.search(r"[\u3040-\u30ff\u3400-\u9fff\uac00-\ud7af\u0400-\u04ff\u0600-\u06ff\ufffd]", t):
        return False
    if len(re.findall(r"[^\W\d_]+", t)) < 12:
        return True
    a, b = es_o_en(t)
    return a >= b


def corregir(ejercicio: dict, respuesta: str) -> Nota:
    """Corrige una respuesta de texto a un ejercicio del banco."""
    try:
        f = CORRECTORES[ejercicio["corrector"]]
    except KeyError:
        raise ValueError(f"corrector desconocido: {ejercicio['corrector']}") from None
    if not isinstance(respuesta, str) or not respuesta.strip() or len(respuesta.encode("utf-8", "replace")) > MAX_TEXTO:
        return Nota(False, False, False)
    p = ejercicio["parametros"]
    e = bool(f(p, respuesta, True))
    return Nota(e, e or bool(f(p, respuesta, False)), limpia(respuesta, p.get("max_caracteres", 3000)))


def canonica(ejercicio: dict) -> str:
    """Una respuesta correcta escrita por programa. Solo para pruebas: nunca se entrena con ella."""
    c, p = ejercicio["corrector"], ejercicio["parametros"]
    r = p["respuesta"]
    if c == "lista/1":
        g = lambda x: "[" + ", ".join(map(g, x)) + "]" if isinstance(x, list) else (str(x) if re.fullmatch(r"-?\d+(\.\d+)?", str(x)) else f"'{x}'")
        return g(r)
    if c == "json/1":
        return json.dumps(r, ensure_ascii=False)
    if c == "polinomio/1":
        s = " + ".join(f"{c}*{p['variable']}**{g}" for g, c in sorted(((int(g), Fraction(c)) for g, c in r.items()), reverse=True)) or "0"
        return s.replace("+ -", "- ").replace("**1 ", " ").replace(f"*{p['variable']}**0", "")
    return str(r[0]) if isinstance(r, list) else str(r)
