"""Reconocer el idioma de un texto por sus palabras más frecuentes. Sencillo, rápido y sin descargas."""

from __future__ import annotations

import re

FRECUENTES = {k: set(v.split()) for k, v in {
    "es": "de la que el en y a los se del las un por con no una su para es al lo como más pero sus le ya o este sí porque esta entre cuando muy sin sobre también",
    "en": "the of and to in is that for it with as was on are be this by have from or not but they which you were their has can an will would there",
    "de": "der die und in den von zu das mit sich des auf für ist im dem nicht ein eine als auch es an werden aus er hat dass sie nach wird bei einer um",
    "it": "di che è e la il un a per in una non sono mi ho lo ma le con si ha del della da come questo più nel alla dei gli anche",
    "fi": "ja on ei se että oli hän joka mutta kun myös sekä ovat voi niin kuin ole tai mitä sen jos vain olla kanssa jotka",
    "fr": "de la le et les des en un du une que est pour qui dans a par plus pas au sur ne se ce il sont avec",
    "pt": "de a o que e do da em um para é com não uma os no se na por mais as dos como mas foi ao ele das tem à seu",
}.items()}

# Palabras que delatan una traducción a medias o una explicación en inglés.
ES = FRECUENTES["es"] | set("son está están debe debes tu tarea lista número números elementos devuelve calcula qué cuál cuánto cuántos si "
                            "unos unas dos cada entonces luego paso suma primero ahora tenemos dé".split())
EN = FRECUENTES["en"] | set("your given list each if should answer return find need task number numbers element elements input output what "
                            "how we so then first therefore step result now".split())


def palabras(t: str) -> list[str]:
    return re.findall(r"[^\W\d_]+", t.lower())


def idioma(t: str) -> str:
    ps = palabras(t)
    n = {k: sum(p in v for p in ps) for k, v in FRECUENTES.items()}
    return max(n, key=n.get) if ps and max(n.values()) else "?"


def es_o_en(t: str) -> tuple[int, int]:
    """Cuántas palabras frecuentes hay de español y de inglés."""
    ps = palabras(t)
    return sum(p in ES for p in ps), sum(p in EN for p in ps)
