"""Última puerta antes de entrenar: ni datos personales ni textos de origen dudoso.

Se mira cada fila entera (enunciado y respuesta). Ante la duda, la fila se queda fuera y se cuenta por qué.
No es perfecto: por eso además una persona lee 100 filas al azar antes de publicar.
"""

from __future__ import annotations

import re

from . import formatos as fo

# Fuentes que no pueden entrenar: plantillas de autor dudoso, y conjuntos reservados o ya sabidos.
FUENTES_FUERA = ("eu_tasks", "oellm-rlvr", "gsm8k", "ifbench", "mgsm", "ifeval_es", "mmmlu", "belebele", "claude", "gpt-", "chatgpt")

_LETRA_DNI = "TRWAGMYFPDXBNJZSQVHLCKE"
_CORREO = re.compile(r"[\w.+-]+\s?@\s?[\w-]+(?:\.[\w-]+)+")
_ENLACE = re.compile(r"(?i)\bhttps?:|\bwww\.|\b[a-z0-9-]{2,}\.(?:com|net|org|es|cat|eu|io|info|gob|edu)\b")
_IBAN = re.compile(r"\b[A-Z]{2}\d{2}(?:\s?[A-Z0-9]{4}){2,7}(?:\s?[A-Z0-9]{1,4})?\b")
_DNI = re.compile(r"(?<![\w.,])([XYZxyz]?)[-\s]?(\d{7,8})[-\s]?([A-Za-z])(?!\w)")
_TELEFONO = re.compile(r"(?<![\w.,+-])(?:\+\d{1,3}[\s.-]?\(?\d{1,4}\)?(?:[\s.-]?\d{2,4}){2,4}|[6789]\d{2}(?:[\s.-]\d{3}){2}|[6789]\d{2}(?:[\s.-]\d{2}){3}|[679]\d{8})(?![\w,]|\.\d)")
_TRATO = re.compile(r"\b(?:Sra?|Srta|Dr|Dra|Mr|Mrs|Ms)\.\s+[A-ZÁÉÍÓÚÑÜ]\w+|\b(?:[Dd]oña|[Dd]on|D\.ª|D\.|Dña\.)\s+[A-ZÁÉÍÓÚÑÜ]\w+")
_YO = re.compile(r"(?i)\b(?:me llamo|mi nombre es|mi (?:dni|correo|tel[eé]fono|direcci[oó]n|contraseña)|my name is)\b")
_PALABRA = r"[A-ZÁÉÍÓÚÑÜ][a-záéíóúñüç]{2,}"
_NOMBRE = re.compile(rf"(?<!\w){_PALABRA}(?:[ \u00a0]+(?:(?:de|del|de la|de los|y|i)[ \u00a0]+)?{_PALABRA})+")


def _dni_valido(m) -> bool:
    n = int({"": "", "X": "0", "Y": "1", "Z": "2"}[m[1].upper()] + m[2])
    return len(m[2]) == (7 if m[1] else 8) and _LETRA_DNI[n % 23] == m[3].upper()


def palabras_comunes(textos) -> frozenset[str]:
    """Palabras que en esos textos aparecen escritas en minúscula: «Respuesta Final» no es el nombre de nadie."""
    return frozenset(w for t in textos for w in re.findall(r"(?<!\w)[a-záéíóúñüç]{3,}(?!\w)", t))


def dato_personal(texto: str, comunes: frozenset[str] = frozenset()) -> str:
    """Qué dato personal parece haber, o cadena vacía."""
    if _CORREO.search(texto):
        return "correo"
    if _ENLACE.search(texto):
        return "enlace"
    if any(_iban_valido(m[0]) for m in _IBAN.finditer(texto)):
        return "cuenta bancaria"
    if any(_dni_valido(m) for m in _DNI.finditer(texto)):
        return "documento de identidad"
    if _TELEFONO.search(texto):
        return "teléfono"
    if _TRATO.search(texto) or _YO.search(texto):
        return "persona"
    if any(sum(w.lower() not in comunes for w in re.findall(_PALABRA, m[0])) >= 2 for m in _NOMBRE.finditer(texto)):
        return "posible nombre completo"
    return ""


def _iban_valido(t: str) -> bool:
    """Cuadra la comprobación con todo lo encontrado o quitando algo del final (puede ser el texto que sigue)."""
    t = re.sub(r"\s", "", t)
    return any(int("".join(str(int(c, 36)) for c in t[4:n] + t[:4])) % 97 == 1 for n in range(len(t), max(14, len(t) - 5), -1))


def origen_malo(ejercicio: dict) -> str:
    """Por qué no se puede entrenar con este ejercicio según su procedencia, o cadena vacía."""
    if ejercicio.get("nunca_entrenar"):
        return "reservado para exámenes"
    p = ejercicio.get("procedencia")
    if not p:
        return "sin procedencia"
    t = fo.linea(p).lower()
    malas = [f for f in FUENTES_FUERA if f in t]
    if malas:
        return f"fuente no permitida ({malas[0]})"
    if ejercicio.get("sistema") and "sistema" not in p:
        return "instrucciones del sistema sin procedencia"
    return ""


def motivo(ejercicio: dict, comunes: frozenset[str] = frozenset()) -> str:
    """Por qué no se puede entrenar con un ejercicio, o cadena vacía. Las respuestas se miran aparte."""
    return origen_malo(ejercicio) or dato_personal(ejercicio["enunciado"], comunes)
