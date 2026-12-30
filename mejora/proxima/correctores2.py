"""Correctores de la próxima ronda. Los de esta (comun/correctores.py) están congelados y no se tocan.

Al leer 1.052 respuestas de verdad salió un fallo común: los de ahora toman lo último que se dice. Muchas respuestas dan el resultado y
después lo explican, o llaman «resultado» a una cuenta intermedia, y se daban por malas estando bien. Aquí se busca qué se afirma:

1. lo que va en \\boxed;
2. lo que sigue a un rótulo de final que abre renglón («**Resultado final:** 7», «### Conclusión»). «Resultado: 9» en una lista de pasos no lo es;
3. la frase que habla de lo que se pide («el gerundio de ver es **viendo**») o que dice que concluye («por lo tanto, es **7**»);
4. el último renglón que dice un resultado.

Si se dan dos resultados distintos manda ese orden, y dentro de cada uno el último. No se mira si la solución aparece por ahí. Dar dos a la
vez («5 o 7») no es acertar: eso lo miraba veredicto/marcar.py y ahora se mira aquí, en el renglón elegido.

Se usa igual que el anterior: corregir(ejercicio, respuesta) da la misma Nota, y la estricta no cambia. Para la próxima ronda: pasarlo a
comun/, y que veredicto/marcar.py lo importe y deje de llamar a varias_soluciones. Después hay que volver a calibrar y a congelar.
"""

from __future__ import annotations

import re
import unicodedata
from fractions import Fraction

from comun import correctores as v1
from comun.correctores import _MARCAS, MAX_TEXTO, Nota, _pelar, _sin_notas, _sin_tex, canonica, leer_lista, leer_numeros, leer_polinomio, limpia, normal, numeros

__all__ = ["CORRECTORES", "Nota", "canonica", "corregir", "final", "leer_numeros", "limpia"]

_FUERTE = re.compile(r"(?i)^[>#*_\s]*(?:\d+[.)]\s*)?[*_]*(?:(?:la|el)\s+)?(?:respuesta|resultado|soluci[oó]n|salida|conclusi[oó]n|answer|result)"
                     r"(?:\s+(?:final(?:es)?|correct[ao]|total|esperad[ao]|convertido|obtenido|definitiv[ao]))*(?:\s+final\b[^:\n]{0,60})?(?:\s*\([^()\n]*\))?[*_]*"
                     r"(?:\s*[:=]|\s+es\b\s*:?(?=\s*(?:[*$`\d\[({\"'-]|$))|\s*$)")
_VINETA = re.compile(r"^\s*(?:[-*•+]|\d+[.)])\s+")
_PASO = re.compile(r"(?i)^[>#*_\s]*(?:paso|step)\s*\d|^\d+[.)]\s+\*\*[^*]+\*\*\s*:|^\d+[.)]\s+\*\*[^*]+:\*\*")
_COPULA = r"(?:es|son|fue|ser[aá]n?|ser[ií]an?|debe(?:r[ií]a)?\s+ser|quedan?|quedar[ií]an?|resulta|hay|aparecen?|vale|da|dan|obtenemos|produce|é)"
_IGUALA = rf"(?:{_COPULA}|igual\s+a|equivale\s+a)"
_MARCADO = r"\*\*([^*\n]+)\*\*|\"([^\"\n]+)\"|`([^`\n]+)`|(?<!\w)'([^'\n]+)'(?!\w)|(?<![*\w])\*([^*\n]+)\*(?![*\w])"
_CONCLUYE = re.compile(r"(?i)\b(?:por (?:lo )?tanto|en conclusi[oó]n|finalmente)\b|\b(?:resultado|respuesta|salida)\b|\bconjugaci[oó]n\s+(?:\w+\s+){0,2}es\b"
                       r"|\bforma\s+(?:\w+\s+){0,2}(?:solicitada|conjugada|correcta|correspondiente|pedida)\b|\b(?:frase|oraci[oó]n|cadena|lista|texto)\s+(?:resultante|final|corregida)\b")
_EXPLICA = re.compile(r"(?i)^[>#*_\s]*(?:razonamiento|explicaci[oó]n|justificaci[oó]n|desglose|detalles?|motivo|por qu[eé])\b")
_APARTE = re.compile(r"(?i)^[>*_\s(-]*(?:nota|aunque|en\s+(?:forma|formato)\s+(?:decimal|de 12)|si\b(?!.*:\s*\*\*)|esto\s+(?:se\s+(?:logra|consigue|obtiene)|equivale)|la\s+composici[oó]n|total\s+gastado)\b|^[*_\s]*\([^()]*\)[*_.\s]*$")


_NO_ES_NOTA = re.compile(r"(?im)^([\s>*_#(]*)nota(?=\s+(?:final|media|total|num[eé]rica|definitiva|del?\b)[^:\n]*:)")
_VERIFICA = re.compile(r"(?im)^([\s>*_(]*)(?:para\s+)?(?:verificaci[oó]n|comprobaci[oó]n|verificar(?:lo)?|comprobar(?:lo)?)\b(?=[^:\n]{0,60}:)")


def _limpio(t: str) -> str:
    """Sin notas, despedidas ni comprobaciones. «Nota final: 7» no es una nota al pie."""
    return _sin_notas(_VERIFICA.sub(r"\1Nota", _NO_ES_NOTA.sub(r"\1Calificación", t)))


class Renglon(str):
    """Un renglón con sentido completo. rotulo: dónde acaba el rótulo de final que lo abre, si lo lleva. seguido: el rótulo llevaba detrás la
    respuesta, sin saltar de renglón. paso: empieza un paso de la explicación. lista: es un punto de una lista, o la frase que la abre."""
    rotulo, seguido, paso, lista = 0, False, False, False


def renglones(t: str) -> list[Renglon]:
    """Los renglones que dicen algo, sin notas ni vallas de código. El que acaba en dos puntos se une al siguiente."""
    t = re.sub(r"(?m)^[ \t]*```\w*[ \t]*$", "", _limpio(normal(t))).translate(_MARCAS)
    t = re.sub(r"\\(?:mathbf|mathrm|mathit|boldsymbol|bm)\{([^{}]*)\}", r"\1", t)
    r, abierto = [], None
    for l in t.split("\n"):
        l = l.strip()
        if not l.strip("*`$-_>"):
            continue
        m = _FUERTE.match(l)
        if m and _VINETA.match(l) and "final" not in m.group().lower():
            m = None  # «* Resultado: 9» es un paso
        if abierto is not None and not m and not _PASO.match(l) and (not _VINETA.match(l) or abierto.rotulo and not re.search(r"\d", _sin_rotulo(abierto))):
            r.pop()
            x = Renglon(f"{abierto} {l}")
            x.rotulo, x.seguido, x.paso, x.lista = abierto.rotulo, abierto.seguido, abierto.paso, bool(_VINETA.match(l)) and not abierto.rotulo
        else:
            x = Renglon(l)
            x.rotulo, x.paso, x.lista = m.end() if m else 0, bool(_PASO.match(l)), bool(_VINETA.match(l))
            x.seguido = bool(m and _sin_rotulo(x))
        r.append(x)
        abierto = x if x.rstrip(" *_`").endswith(":") or x.rotulo and not _sin_rotulo(x) else None
    return r


def _sin_rotulo(l: Renglon) -> str:
    resto = l[l.rotulo:]
    if l[:l.rotulo].count("**") % 2:  # la negrita que se abrió en el rótulo se cierra detrás de los dos puntos
        resto = resto.replace("**", "", 1)
    return resto.strip(" _")


def _encajado(t: str) -> str | None:
    m = re.findall(r"\\boxed\{((?:[^{}]|\{[^{}]*\})*)\}", t)
    return m[-1] if m else None


def _zona(ls: list[Renglon]) -> list[str]:
    """Lo que hay desde el último rótulo de final. Si no lo hay, o si después sigue otro paso, nada; salvo que se conteste de entrada."""
    i = max((k for k, l in enumerate(ls) if l.rotulo), default=None)
    return [] if i is None or i > 1 and any(l.paso for l in ls[i + 1:]) else [_sin_rotulo(ls[i]), *ls[i + 1:]]


def _elegido(t: str, leer) -> tuple:
    """(valor que se da como final, su renglón). «leer» saca el de un renglón, o None. Manda lo que va en el mismo renglón que el rótulo; si
    no, el último renglón que lo diga, sin contar los apartes («Si…», «En forma decimal…»)."""
    if (c := _encajado(t)) and (v := leer(c)) is not None:
        return v, c
    ls = renglones(t)
    zona = _zona(ls)
    if zona and ls[-len(zona)].seguido and (v := leer(zona[0])) is not None:
        return v, zona[0]
    if not zona and len(ls) > 1 and _EXPLICA.match(ls[1]) and re.search(rf"(?i)\*\*|\b{_COPULA}\b", ls[0]) and (v := leer(ls[0])) is not None and not any(
            not l.lista and _CONCLUYE.search(l) and leer(l) is not None for l in ls[2:]):
        return v, ls[0]  # «El límite es el **2 de noviembre**.» y debajo «Razonamiento:»
    for parte in (zona, ls):
        valores = [(v, l) for l in parte if (v := leer(l)) is not None]
        # «### Conclusión», «La mayor utilidad es **23**.» y detrás la lista de lo que hay que comprar
        if parte is zona and (fuera := [x for x in valores if not getattr(x[1], "lista", False)]):
            valores = fuera
        if valores := [x for x in valores if not _APARTE.search(x[1])] or valores:
            return valores[-1]
    return None, ""


_UNION = re.compile(r"[*`'\"\s$]*(?:,\s*)?(?:[,;/]|\b(?:o|ó|u|y|e|or|and)\b)(?:\s+(?:bien|también|quizás?|tal vez|puede que|maybe|perhaps|either))?[*`'\"\s$]*")


def _dos_a_la_vez(renglon: str, patron: str, iguales) -> bool:
    """¿Lo último que dice el renglón va unido a otra solución distinta por una coma, «o», «y» o una barra?"""
    cs = list(re.finditer(patron, renglon))[-2:]
    return len(cs) == 2 and bool(_UNION.fullmatch(renglon[cs[0].end():cs[1].start()])) and not iguales(cs[0].group(), cs[1].group())


def final(t: str) -> str:
    """El renglón donde se da la respuesta."""
    return _elegido(normal(t), lambda l: l if re.search(r"\w", l) else None)[1]


# --- Números ---

_CONJUNTO = re.compile(r"[\[{(][^\[\]{}()]*,[^\[\]{}()]*[\]})]")
_COLETILLA = re.compile(r"(?i)[,;]?\s*\b(?:y|e|con)\b\s+(?:\b(?:el|un|de|su)\b\s+)*[*_]*(?:resto|residuo)\b.*$|[,;]?\s*\bo\s+(?:bien\s+)?aproximadamente\b.*$|\s*\((?:o|aprox|es decir|que|si|en)\b[^()]*\)")


def _numero_de(l: str, resto=False) -> str | None:
    """El número que da un renglón. resto: se pide el resto, así que «…y el resto es 3» no es una coletilla."""
    def en_negrita(x):
        return [n[0] for y in re.findall(r"\*\*(.+?)\*\*", x) if (len(y.split()) <= 4 or re.search(rf"(?i)\b{_IGUALA}\b", y)) and len(n := numeros(y)) == 1]
    l = _sin_tex(re.sub(r"^\s*\d+[.)]\s+", "", l))  # el «9.» de una lista numerada no es un resultado
    l = re.sub(r"(\d)\s+(?=\d+\s?/\s?\d)", r"\1+", l)  # «390 1/11» es un número mixto, no un 390
    if len(_CONJUNTO.findall(l)) and not re.search(rf"(?i)\b{_IGUALA}\b\s*[*$`\s]*[-+]?\d", l):
        l = _CONJUNTO.sub(" ", l)
    corto = l if resto or not numeros(x := _COLETILLA.sub("", l)) else x
    for x in (corto, l):
        if len(n := en_negrita(x)) == 1:
            return "mixto" if re.search(re.escape(n[0]) + r"\+\d", x) else n[0]
    if "=" not in corto and (ms := list(re.finditer(rf"(?i)\b{_IGUALA}\b\s*(?:de\s+|exactamente\s+|:)?\s*[*$`\s]*(?=[-+]?\d)", corto))):
        detras = corto[ms[-1].end():]  # «El mayor es 785 y el segundo es 257»: lo que va detrás del último verbo
        return "mixto" if re.match(r"[\d.,]+\+\d", detras) else numeros(detras)[0]
    n = en_negrita(corto)[-1:] or numeros(corto)
    return n[-1] if n else None


def _numero(p, t, ej):
    ok = {Fraction(x) for x in p["respuesta"]} if isinstance(p["respuesta"], list) else {Fraction(p["respuesta"])}
    resto = bool(re.search(r"(?i)\b(?:resto|residuo)\b", ej.get("enunciado", "")))
    (n, l), tol = _elegido(t, lambda l: _numero_de(l, resto)), Fraction(p.get("tolerancia", "0"))
    vs = leer_numeros(n) if n is not None else set()
    if n is not None and re.fullmatch(r"-?\d{1,3}(?:\.\d{3})*\.000", n) and ".000" not in str(p["respuesta"]):  # «10.000 meses» son diez mil, no diez
        vs = {Fraction(n.replace(".", ""))}
    bien = any(abs(v - o) <= tol for v in vs for o in ok)
    return bien and not _dos_a_la_vez(l, r"[-+]?\d+(?:[.,]\d+)*(?:/\d+)?", lambda a, b: bool(leer_numeros(a) & leer_numeros(b)))


# --- Horas ---

_H = r"(?<!\d)([01]?\d|2[0-3]):([0-5]\d)(?!\d)(?:\s*h\b)?[*\s]*((?:a|p)\.?\s?m\b\.?|de la (?:mañana|madrugada|tarde|noche)|del mediod[ií]a)?"


_RATO = rf"(?i)(?:\b(?:de|desde|entre)\s+(?:las?\s+)?)?[*]*{_H}[*]*\s*(?:\ba\b|\bhasta\b|\by\b|-|–)\s*(?:las?\s+)?[*]*{_H}[*]*"


def _hora_de(l: str) -> str | None:
    def dice(m):
        h, sufijo = int(m[1]), (m[3] or "").lower()
        if h <= 12 and sufijo:
            h = h % 12 + 12 * (sufijo[0] == "p" or "tarde" in sufijo or "noche" in sufijo or "mediod" in sufijo)
        return f"{h:02d}:{m[2]}"
    sin = re.sub(r"\([^()]*\)", " ", l)
    l = sin if re.search(_H, sin) else l
    if re.search(_RATO, l):  # «libres de 09:30 a 10:30»: eso no contesta a qué hora
        l = re.sub(_RATO, " ", l)
    en_negrita = [m for y in re.findall(r"\*\*(.+?)\*\*", l) for m in re.finditer("(?i)" + _H, y)]
    if len(en_negrita) == 1:
        return dice(en_negrita[0])
    if m := re.search(rf"(?i)\b{_COPULA}\b\s*(?:(?:a|la|las|hora)\s+)*[:*$`\s]*(?={_H})", l):  # «…son las 23:40, que corresponde a las 11:40 PM»
        return dice(re.search("(?i)" + _H, l[m.end():]))
    m = list(re.finditer("(?i)" + _H, l))
    return dice(m[-1]) if m else None


def _hora(p, t, ej):
    h, l = _elegido(t, _hora_de)
    return h == p["respuesta"] and not _dos_a_la_vez(l, "(?i)" + _H, lambda a, b: _hora_de(a) == _hora_de(b))


# --- Polinomios ---

def _polinomio(p, t, ej):
    def leer(l):
        for x in (*re.findall(r"\$\$?([^$]+)\$\$?", l)[-1:], *re.findall(r"\*\*([^*]+)\*\*", l)[-1:], l.split(":")[-1], l):
            if (r := leer_polinomio(x.split("=")[-1].strip(" *`$.").strip(), p["variable"])) is not None:
                return r
        return None
    return _elegido(t, leer)[0] == {int(g): Fraction(c) for g, c in p["respuesta"].items()}


# --- Listas ---

def _sencilla(l: str) -> list | None:
    """Una lista sin corchetes que ocupa el renglón entero o lo que sigue a «son»: «3, 4 y 7», «0 1 2»."""
    f = re.sub(r"\s*\*?\([^()\d]*\)\*?\s*$", "", l).replace("**", "").replace("`", "").strip(" .$")
    f = f.split(":")[-1] if ":" in f else f[m.end():] if (m := re.search(rf"(?i)\b{_COPULA}\s+(?=\S)", f)) and "," not in f[:m.end()] else f
    f = re.sub(r"\s+(?:y|e)\s+", ", ", f.strip())
    if re.fullmatch(r"\d(?:\s+\d)+", f):
        f = ", ".join(f.split())
    xs = [x.strip() for x in f.split(",")]
    if len(xs) < 2 or any(not x or " " in x for x in xs) or re.search(r"[\[\](){}=]", f):
        return None
    return leer_lista(f"[{f}]")


def _lista_de(l: str) -> list | None:
    for t in (l.rpartition(":")[2], l):  # «De [1, 3, 5] sale: (3, 5)»: manda lo que va tras los dos puntos
        for abre, cierra in ("[]", "()", "{}"):
            if (cs := [c for c in v1._corchetes(t, abre, cierra) if abre == "[" or "," in c]) and (x := leer_lista(cs[-1])) is not None:
                return x
    return _sencilla(l)


def _lista(p, t, ej):
    if p.get("alfabeto"):
        return v1._lista(p, t, False)
    e, ls = v1._norm(p["respuesta"]), renglones(t)
    anidada = any(isinstance(x, list) for x in e)

    def igual(l):
        l = v1._norm(l)
        if p.get("unicos"):
            return sorted(set(map(v1._clave, l))) == sorted(set(map(v1._clave, e)))
        return v1._cerca(l, e, Fraction(p.get("tolerancia", "0"))) if p.get("orden", True) else sorted(map(v1._clave, l)) == sorted(map(v1._clave, e))
    zona = _zona(ls) or [str(l) for l in ls[-1:]]
    if len(e) > 1 and _zona(ls) and not all(isinstance(x, str) and len(x) == 1 for x in e) and re.fullmatch(r"[*`\s]*[-+]?\d+(?:[.,]\d+)?[*`.\s]*", " ".join(zona)):
        return False  # acaba dando un número suelto en vez de la lista
    dichas = [x for l in zona if not re.match(r"[*_\s]*\(\s*[^\W\d_]{4,}", l) and (x := _lista_de(l)) is not None]  # «(Explicación del orden: A, B…)» no
    if dichas and not (anidada and not any(isinstance(x, list) for x in dichas[-1])):
        return igual(dichas[-1])
    if len(e) > 2 and all(isinstance(x, str) and len(x) == 1 for x in e):  # «0123456789» dice lo mismo que «0, 1, 2…»
        if pegada := next((x for l in zona if re.fullmatch(r"\w{3,}", x := l.strip(" .*`\"'"))), None):
            return list(pegada) == e
    if anidada:  # una lista por renglón, cada una con su explicación
        xs = [x for l in ls for c in v1._corchetes(l)[-1:] if (x := leer_lista(c)) is not None and not any(isinstance(y, list) for y in x)]
        if len(xs) >= len(e) and v1._norm(xs[-len(e):]) == e:
            return True
    # «Los factores primos son: **3 y 43**», y después cómo se escribe la descomposición
    son = [x for l in ls if re.search(r"(?i)\bson\b\s*:?", l) and (x := _sencilla(l)) is not None]
    return v1._lista(p, t, False) or bool(son) and "=" in ls[-1] and igual(son[-1])


# --- Textos ---

def _afirmaciones(ls: list[Renglon], pide: str, largo: int) -> list[tuple[int, int, str]]:
    """(peso, renglón, lo que afirma) de cada «… es **valor**», «…: **valor**» o renglón que solo es un valor señalado.
    Peso 3: tras el último rótulo de final, o «la respuesta es…». 2: la frase nombra lo que se pide. 1: dice que concluye, o es el último renglón. 0: lo demás.
    largo: palabras de la solución. Una frase entera no contesta a una palabra, ni un trozo de palabra («-aba») contesta a nada."""
    r, zona = [], _zona(ls)
    desde = len(ls) - len(zona) if zona else len(ls)
    for i, l in enumerate(ls):
        s = zona[0] if i == desde else str(l)
        ultimo, suelto = i == len(ls) - 1, False
        if m := re.fullmatch(rf"[>\s]*(?:{_MARCADO})[\s.*_]*", s):
            ms, suelto = [m], True
        else:
            ms = sorted([*re.finditer(rf"(?i)(?<!\bno )\b{_COPULA}\b\s*:?\s*(?:[^\W\d_]+\s+){{0,4}}:?\s*(?:{_MARCADO})", s), *re.finditer(rf":\s*(?:{_MARCADO})(?=[\s.*_]*(?:\([^()]*\))?[\s.*_]*$)|(?P<suelta>)\*\*[^*\n]+:\*\*\s*(\S+)$", s)], key=lambda m: m.end())
        vs = [(m.start(), m.end(), v, m.groupdict().get("suelta") is None) for m in ms if not re.search(r"^[-[]|-$", (v := next(x for x in m.groups() if x)).strip()) and (len(v.split()) <= 3 if largo == 1 else 2 * len(v.split()) > largo)]
        # «La errata es **fromal** (debería ser **formal**)»: lo que debería ser no es lo que es
        vs = [x for x in vs if not re.match(r"(?i)(?:debe|ser[ií]a)", s[x[0]:])] or vs
        for k, fin, v, senalado in vs[-9:]:  # con límites: un texto hecho a mala idea no puede atascar al corrector
            antes = s[max(0, k - 400):k + 12]
            # El último renglón concluye si es una sola frase que acaba ahí. «…, ya que la palabra correcta es otra» no lo es.
            cierra = ultimo and senalado and (suelto or not s[fin:].strip(" .*_)") and (bool(re.search(r"(?i)^(?:obtenemos|produce|resulta|queda)|:\W*$", s[k:s.index(v, k)])) or s[k:k + 2] == "es" and not re.search(r"(?i)[.;]\s|,\s*(?:ya que|porque|pues|aunque|pero|mientras|si|lo que|que)\b", antes)))
            r.append((3 if i >= desde or re.search(r"(?i)\brespuesta\b[^.]*$", antes) else 2 if pide and re.search(rf"(?i)\b{re.escape(pide)}\b", antes) else 1 if cierra or _CONCLUYE.search(antes) else 0, i, v))
        if i == desde and not vs and s:
            r.append((3, i, re.split(r"\s=\s", s)[-1]))
    return r


def _texto(p, t, ej):
    pun = (lambda s: s.strip(" .;,:!¡¿?\"'")) if p.get("puntuacion") is False else (lambda s: s)
    igual = (lambda s: pun(_pelar(s)).casefold()) if not p.get("mayusculas", True) else (lambda s: pun(_pelar(s)))
    ops, largo = {igual(x) for x in p["respuesta"]}, min(len(x.split()) for x in p["respuesta"])

    def vale(s):
        if igual(s) in ops:
            return True
        ps = re.findall(r"[^\W\d_]+(?:-[^\W\d_]+)*", re.sub(r"\([^()]*\)", " ", s))
        return bool(p.get("ultima_palabra")) and 0 < len(ps) <= 3 and igual(ps[-1]) in ops  # «tú lanzaste»
    if c := _encajado(normal(t)):
        return vale(c)
    ls = renglones(t)
    if largo > 1 and ls and any(len(o.split()) > 1 and re.search(rf"(?i)(?:\b{_COPULA}\b|[:=])\s*[*\"'\s]*{re.escape(o)}[*\"'\s.]*$", ls[-1]) for o in ops):
        return True  # «Ciento seis más uno es ciento siete.»

    def sola(i, v):
        """Vale, y no va unida a otra distinta: «**tomáis** o **toman**»."""
        ms, que = list(re.finditer(_MARCADO, ls[i])), lambda m: next(x for x in m.groups() if x)
        return vale(v) and not any(v in (que(a), que(b)) and not (vale(que(a)) and vale(que(b))) and _UNION.fullmatch(ls[i][a.end():b.start()]) for a, b in zip(ms, ms[1:]))
    pide = m[1] if (m := re.search(r"([^\W\d_]+)\s*:\s*$", ej.get("enunciado", ""))) else ""
    a = _afirmaciones(ls, pide, largo)
    if not a:
        return v1._texto(p, t, False)
    peso = max(x[0] for x in a)
    if peso:
        a = [(i, v) for w, i, v in a if w == peso]
        # Tras el rótulo, o si contesta de entrada a lo que se pide, vale lo primero; si no, lo último.
        return sola(*([x for x in a if x[0] == a[0][0]][-1] if peso == 3 or peso == 2 and a[0][0] <= 1 else a[-1]))
    if (primero := a[0][1]) <= 1:  # contesta de entrada y después lo explica
        return sola(*[(i, v) for _, i, v in a if i == primero][-1])
    return sola(*a[-1][1:]) if a[-1][1] >= len(ls) - 2 else v1._texto(p, t, False)


# --- Los que piden los tipos nuevos ---

_MESES = "enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre".split()
_MONTHS = "january february march april may june july august september october november december".split()
_FECHA = re.compile(rf"(?i)\b(\d{{1,2}})(?:\.?º)?\s+de\s+({'|'.join(_MESES)}|setiembre)(?:\s+del?\s+(\d{{4}}))?|\b(\d{{1,2}})[/-](\d{{1,2}})[/-](\d{{4}})\b|\b(\d{{4}})-(\d\d)-(\d\d)\b"
                    rf"|\b({'|'.join(_MONTHS)})\s+(\d{{1,2}})(?:st|nd|rd|th)?(?:,?\s+(\d{{4}}))?\b")


def _fecha_de(l: str):
    def dice(m):
        if m[1]:
            return int(m[1]), 9 if m[2].lower() == "setiembre" else _MESES.index(m[2].lower()) + 1, int(m[3] or 0)
        if m[10]:  # «August 5, 2027»: contesta en inglés, pero la fecha es esa
            return int(m[11]), _MONTHS.index(m[10].lower()) + 1, int(m[12] or 0)
        return (int(m[4]), int(m[5]), int(m[6])) if m[4] else (int(m[9]), int(m[8]), int(m[7]))
    en_negrita = [dice(m) for y in re.findall(r"\*\*(.+?)\*\*", l) for m in _FECHA.finditer(y)]
    todas = [dice(m) for m in _FECHA.finditer(l.replace("**", ""))]
    return en_negrita[0] if len(set(en_negrita)) == 1 else todas[-1] if todas else None


def _fecha(p, t, ej):
    v, (a, m, d) = _elegido(t, _fecha_de)[0], map(int, p["respuesta"].split("-"))
    return v is not None and v[:2] == (d, m) and v[2] in (0, a)


def _reloj(p, t, ej):
    """Una hora con segundos."""
    v = _elegido(t, lambda l: (re.findall(r"(?<![\d:])\d{1,2}:\d\d:\d\d(?![\d:])", l) or [None])[-1])[0]
    return v is not None and v.zfill(8) == p["respuesta"]


def _pareja(p, t, ej):
    """Dos números sin orden: «2 y 5», «las frases 5 y 2»."""
    def leer(l):
        n = {int(x) for x in re.findall(r"(?<![\w:.,/])\d{1,2}(?![\w:%€/]|[.,]\d)", re.sub(r"\([^()]*\)", " ", l))}
        return sorted(n) if len(n) == 2 else None
    ls = renglones(t)
    if ls and not re.search(r"[^\W\d_]{2,}", _sin_rotulo(ls[0])) and leer(ls[0]):  # contesta de entrada solo con los números
        return leer(ls[0]) == p["respuesta"]
    return _elegido(t, leer)[0] == p["respuesta"]


def _orden(p, t, ej):
    """Cualquier orden que cumpla «a antes que b». Vale el último orden completo que se dé, en un renglón o en una lista vertical."""
    e = sorted(x.casefold() for x in p["elementos"])
    busca = re.compile(rf"(?i)(?<!\w)(?:{'|'.join(map(re.escape, sorted(e, key=len, reverse=True)))})(?!\w)")
    dichos, seguidos = [], []
    for l in renglones(t):
        xs = [x.casefold() for x in busca.findall(l)]
        if sorted(xs) == e:
            dichos, seguidos = dichos + [xs], []
            continue
        seguidos = seguidos + xs[:1] if xs and _VINETA.match(l) else []
        if sorted(seguidos[-len(e):]) == e:
            dichos.append(seguidos[-len(e):])
    return bool(dichos) and all(dichos[-1].index(a.casefold()) < dichos[-1].index(b.casefold()) for a, b in p["antes"])


def contenido(t: str) -> str:
    """El texto pedido, sin presentación («Aquí tienes:»), comillas, negritas ni notas."""
    t = re.sub(r"(?m)^[ \t]*```\w*[ \t]*$", "", _sin_notas(normal(t))).translate(_MARCAS)
    ls = [l.strip() for l in t.split("\n") if l.strip(" *`-_")]
    if len(ls) > 1 and ls[0].rstrip("*_ ").endswith(":"):
        ls = ls[1:]
    return "\n".join(re.sub(r"\*\*|__|`", "", l).strip("*").strip().removeprefix('"').removesuffix('"') for l in ls)


def _condiciones(p, t, ej):
    """Instrucciones que se comprueban contando: palabras, líneas, frases, letras prohibidas, orden alfabético…"""
    t = contenido(t)
    palabras = lambda x: re.findall(r"[^\W\d_]+(?:[-'][^\W\d_]+)*|\d+(?:[.,]\d+)*", x)
    ls, ps = [l for l in t.split("\n") if l.strip()], [w.casefold() for w in palabras(t)]
    llano = lambda w: "".join(c if c == "ñ" else unicodedata.normalize("NFD", c)[0] for c in unicodedata.normalize("NFC", w.casefold()))
    entre = lambda n, ab: ab[0] <= n <= ab[1]
    ok = bool(ps) and limpia(t)
    if "palabras" in p:
        ok &= entre(len(ps), p["palabras"])
    if "lineas" in p:
        ok &= entre(len(ls), p["lineas"])
    ok &= all(w.casefold() in ps for w in p.get("contiene", ())) and not any(w.casefold() in ps for w in p.get("sin_palabras", ()))
    ok &= not set(p.get("sin_letras", "")) & set(llano(t))
    if "elementos" in p:
        xs = [x.strip(" .*-") for x in re.split(r"[,\n]", re.sub(r"(?m)^\s*\d+[.)]\s*", "", t)) if x.strip(" .*-")]
        clave = lambda w: [(ord(c) - 96) * 2 + (c == "ñ") if c != "ñ" else 29 for c in llano(w)]
        ok &= len(xs) == p["elementos"] == len(set(map(llano, xs))) and all(re.fullmatch(r"[^\W\d_]+", x) and llano(x).startswith(p["empiezan"]) and len(x) >= p.get("letras_minimas", 1) for x in xs) and [clave(x) for x in xs] == sorted(clave(x) for x in xs)
    if "iniciales" in p:
        ok &= [llano(l.lstrip("*¿¡\"'- "))[:1] for l in ls] == [llano(c) for c in p["iniciales"]] and all(entre(len(palabras(l)), p["palabras_por_linea"]) for l in ls)
    if "frases" in p:
        fs = [f for f in re.split(r"(?<=[.!?…])[\s\"]+", t.replace("\n", " ").strip()) if re.search(r"\w", f)]
        ok &= len(fs) == p["frases"] and fs[-1].strip(" .\"").casefold() == p["acaba"].strip(" .").casefold()
    return bool(ok)


def _uno_de(p, t, ej):
    """La respuesta es una de varias («Diego bebe té», «la fila C»). entre: todas; las que valen lo mismo van juntas, con una barra: «negra/negro»."""
    grupos = [x.casefold().split("/") for x in p["entre"]]
    letra = all(len(x) == 1 for g in grupos for x in g)
    busca = re.compile(rf"(?<![\w])(?:{'|'.join(map(re.escape, sorted((x.upper() if letra else x for g in grupos for x in g), key=len, reverse=True)))})(?!\w)", 0 if letra else re.I)

    def cuales(x):
        return [next(i for i, g in enumerate(grupos) if m.casefold() in g) for m in busca.findall(x)]

    def leer(l):
        l = re.sub(r"\([^()]*\)", " ", l)
        if letra and not re.fullmatch(r"\W*\w\W*", l):  # «A las cinco» no es la opción A
            l = re.sub(r"(?:(?<=^)|(?<=[.:;] ))A(?=\s+[a-zñáéíóú]{2})", " ", l)
        c = cuales(l)
        if len(set(c)) == 1:
            return c[0]
        for x in (" ".join(re.findall(r"\*\*(.+?)\*\*", l)), (re.findall(rf"(?i)\b{_COPULA}\b([^.;]*)", l) or [""])[-1]):
            if len(set(cuales(x))) == 1:
                return cuales(x)[0]
        return None  # nombra a varias sin decir cuál
    bien = next(i for i, g in enumerate(grupos) if p["respuesta"].casefold() in g)
    ls = renglones(t)
    if ls and not ls[0].lista and len(re.findall(r"\w+", ls[0])) <= 3 and leer(ls[0]) is not None and not any(l.rotulo for l in ls):  # contesta de entrada y luego lo explica
        return leer(ls[0]) == bien
    return _elegido(t, leer)[0] == bien


def _piezas(p, t, ej):
    """Cuántos billetes y monedas. «2 billetes y 1 moneda» son tres."""
    def leer(l):
        if m := re.findall(r"(?i)(\d+)[*\s]*(?:billetes?\s*(?:y|/|e|o)\s*monedas?|monedas?\s*(?:y|/|o)\s*billetes?|piezas?|unidades)\b", l):
            return int(m[-1])
        l = re.sub(r"\([^()]*\)", " ", l)
        m = [int(x) for x in re.findall(r"(?i)(\d+)[*\s]*(?:billetes?|monedas?)\b", l)]
        return sum(m) if m else int(n) if (n := _numero_de(l)) and re.fullmatch(r"\d+", n) else None
    ls = renglones(t)
    if ls and len(ls) > 1 and all(l.lista for l in ls[1:]) and leer(ls[0]) is None:
        return sum(leer(l) or 0 for l in ls[1:]) == int(p["respuesta"])
    return _elegido(t, leer)[0] == int(p["respuesta"])


NUEVOS = {"piezas/1": _piezas, "uno_de/1": _uno_de, "fecha/1": _fecha, "reloj/1": _reloj, "pareja/1": _pareja, "orden/1": _orden, "condiciones/1": _condiciones}
CORRECTORES = {"numero/1": _numero, "lista/1": _lista, "texto/1": _texto, "polinomio/1": _polinomio, "hora/1": _hora, **NUEVOS}


def corregir(ejercicio: dict, respuesta: str) -> Nota:
    """Como la de antes, pero la nota robusta mira lo que la respuesta afirma."""
    if ejercicio["corrector"] in NUEVOS:  # la estricta: además, no dice nada más que lo pedido
        if not isinstance(respuesta, str) or not respuesta.strip() or len(respuesta.encode("utf-8", "replace")) > MAX_TEXTO:
            return Nota(False, False, False)
        bien = bool(NUEVOS[ejercicio["corrector"]](ejercicio["parametros"], respuesta, ejercicio))
        return Nota(bien and (ejercicio["corrector"] == "condiciones/1" and contenido(respuesta) == normal(respuesta) or ejercicio["corrector"] != "condiciones/1" and "\n" not in respuesta.strip() and len(respuesta.split()) <= 12), bien, limpia(respuesta))
    n = v1.corregir(ejercicio, respuesta)
    f = CORRECTORES.get(ejercicio["corrector"])
    if f is None or n.estricta or not isinstance(respuesta, str) or not respuesta.strip() or len(respuesta.encode("utf-8", "replace")) > MAX_TEXTO:
        return n
    return Nota(False, bool(f(ejercicio["parametros"], respuesta, ejercicio)), n.limpia)
