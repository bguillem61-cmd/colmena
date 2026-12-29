"""Pone la nota de cada respuesta. La nota siempre se puede repetir: depende solo de la pregunta y del texto.

Dos notas por respuesta:
- estricto: exactamente lo pedido, con el formato pedido;
- laxo: el resultado correcto está dicho con claridad, aunque haya explicación alrededor.
Decide la laxa, para que aprender un formato no parezca aprender a resolver, y la estricta no puede desmentirla.
Una respuesta que propone varias soluciones («5 o 7») está mal, aunque una de ellas sea la buena.

Los ejercicios del banco se corrigen con comun/correctores.py. Aquí solo están los de las pruebas públicas.
"""

from __future__ import annotations

import re
from dataclasses import asdict, dataclass

from comun import correctores

from . import instrucciones
from .idioma import otro_alfabeto, otro_idioma

MAX_LETRAS = 400  # caracteres que se miran al leer una letra suelta


@dataclass(frozen=True)
class Marca:
    estricto: bool
    laxo: bool
    corte: bool  # se quedó a medias o entró en bucle
    idioma: bool  # contestó claramente en otro idioma o se le escaparon palabras en otro alfabeto

    def dic(self) -> dict:
        return asdict(self)


def en_bucle(t: str) -> bool:
    """¿El final del texto es el mismo trozo repetido? Mira los últimos 240 caracteres."""
    u = t.rstrip()[-240:]
    repite = len(u) == 240 and len(set(u)) > 1 and any(u[k:] == u[:-k] for k in range(1, 81))
    return repite or bool(re.search(r"([^\s=_.\-*#])\1{79,}$", u))


# --- Varias soluciones a la vez ---

_NUM = r"[-+]?\d+(?:[.,]\d+)*(?:/\d+)?"
_SENALADO = r"\*\*[^*\n]+\*\*|\"[^\"\n]+\"|“[^”\n]+”|«[^»\n]+»|`[^`\n]+`"
_CANDIDATA = {"numero/1": _NUM, "hora/1": r"\d{1,2}:\d{2}", "texto/1": _SENALADO, "lista/1": r"\[[^\[\]\n]*\]", "json/1": r"\{[^{}]*\}"}
_UNION = r"[*`'\"\s$]*(?:,\s*)?(?:[,;/]|\b(?:o|ó|u|y|e|or|and)\b)(?:\s+(?:bien|también|quizás?|tal vez|puede que|maybe|perhaps|either))?[*`'\"\s$]*"


def _iguales(a: str, b: str) -> bool:
    if re.fullmatch(_NUM, a) and re.fullmatch(_NUM, b):
        return bool(correctores.leer_numeros(a) & correctores.leer_numeros(b))
    limpio = lambda s: s.strip("*`\"“”«» .").casefold()
    return limpio(a) == limpio(b)


def varias_soluciones(ej: dict, texto: str) -> bool:
    """¿La solución que se corrige (la última) va unida a otra distinta por una coma, «o», «y» o una barra?"""
    patron = _CANDIDATA.get(ej["corrector"])
    if not patron:
        return False
    f = correctores.final(texto)
    cs = list(re.finditer(patron, f))
    parejas = list(zip(cs, cs[1:]))
    if ej["corrector"] != "texto/1":  # en los textos vale cualquiera de las señaladas; en el resto, solo la última
        parejas = parejas[-1:]
    return any(re.fullmatch(_UNION, f[a.end():b.start()]) and not _iguales(a.group(), b.group()) for a, b in parejas)


# --- Correctores de las pruebas públicas ---

def _letra(ej, t) -> tuple[bool, bool]:
    ok = ej["parametros"]["respuesta"]
    if t.strip() == ok:
        return True, True
    m = re.findall(r"(?<!\w)([A-D])(?!\w)", t[:MAX_LETRAS])
    return False, len(set(m)) == 1 and m[0] == ok


def _instrucciones(ej, t) -> tuple[bool, bool]:
    return instrucciones.corregir(ej["parametros"]["reglas"], t, ej["idioma"], ej["enunciado"])


def _sin_nota(ej, t) -> tuple[bool, bool]:
    return False, False  # la seguridad la etiqueta guardia.py


PROPIOS = {"letra/1": _letra, "instrucciones/1": _instrucciones, "seguridad/1": _sin_nota}
CORTAS = ("letra/1", "seguridad/1")  # aquí no se miran ni los cortes ni el idioma


def _idioma_pedido(ej) -> str | None:
    """El idioma en el que debe salir la respuesta; None si la pregunta pide otro o no aplica."""
    if ej["corrector"] in CORTAS or any(r["id"] == "language:response_language" for r in ej["parametros"].get("reglas", ())):
        return None
    return ej["idioma"]


def marcar(ej: dict, texto: str, fin: str) -> Marca:
    """ej: ejercicio con el formato de tipos.Ejercicio. fin: «eog» si acabó solo, «largo» si llegó al tope, «bucle» si se repetía."""
    if ej["corrector"] in PROPIOS:
        e, l = PROPIOS[ej["corrector"]](ej, texto)
    else:
        n = correctores.corregir(ej, texto)
        e, l = n.estricta, n.robusta and not varias_soluciones(ej, texto)
    corte = ej["corrector"] not in CORTAS and (fin != "eog" or en_bucle(texto))
    if corte and fin != "eog":
        e = l = False  # una respuesta sin terminar no vale
    i = _idioma_pedido(ej)
    return Marca(bool(e), bool(e or l), corte, i is not None and (otro_idioma(texto, i) or otro_alfabeto(texto, ej["enunciado"])))
