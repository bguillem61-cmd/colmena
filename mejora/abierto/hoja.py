"""La hoja de respuestas de un examen: leer las preguntas, poner la nota, guardar sobre la marcha y seguir si se corta.

La usan `examen` (nuestro modelo) y `grande` (otro mayor), para que los dos dejen lo mismo. Solo biblioteca estándar.

Preguntas: examen-K.preguntas.jsonl de `examen_nuevo` (q, enunciado, idioma, max y, si se contesta con una letra, letras), que no trae
la solución. También valen las filas con «ej» o los ejercicios del banco tal cual, y entonces cada respuesta lleva además su nota.
Respuestas: q, a (0 = sin azar; 1, 2, 3… = con el muestreo de la red), texto, fin (eog, largo o bucle), fichas y lectura (fichas leídas).
Se van guardando en CARPETA/lote-*.jsonl; al acabar, las que deciden (a = 0) quedan juntas en respuestas.jsonl y las demás en votos.jsonl.
"""

from __future__ import annotations

import json
import time
from pathlib import Path

from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, sha256_fichero
from veredicto.marcar import marcar

GUARDAR = 20.0  # segundos entre lote y lote


def leer_preguntas(rutas) -> dict[str, dict]:
    r = {}
    for x in (x for f in rutas for x in leer_jsonl(f)):
        if "ej" not in x:
            x = {k: x[k] for k in ("max", "letras") if k in x} | {"q": x.get("q") or x["id"], "ej": {k: v for k, v in x.items() if k not in ("q", "max", "letras")}}
        if x["q"] in r:
            raise SystemExit(f"pregunta repetida: {x['q']}")
        r[x["q"]] = x
    return r


def nota(ej: dict, texto: str, fin: str) -> dict:
    """Las de veredicto/marcar.py: estricto, laxo, corte e idioma. Nada si la pregunta no trae con qué corregir."""
    try:
        return marcar(ej, texto, fin).dic()
    except (KeyError, ValueError):
        return {}


class Hoja:
    def __init__(self, carpeta: Path, preguntas: dict, cabecera: dict, reloj):
        """cabecera: todo lo que cambia las respuestas. Si la carpeta tiene un examen hecho de otra manera, no se mezcla."""
        self.carpeta, self.preguntas, self.reloj, self.filas, self.antes = carpeta, preguntas, reloj, [], time.monotonic()
        if (carpeta / "cabecera.json").exists() and leer_json(carpeta / "cabecera.json") != json.loads(json.dumps(cabecera)):
            raise SystemExit(f"en {carpeta} hay un examen hecho de otra manera")
        guardar_json(carpeta / "cabecera.json", cabecera)
        lotes = sorted(carpeta.glob("lote-*.jsonl"))
        self.hechas, self.lote = {(x["q"], x["a"]) for f in lotes for x in leer_jsonl(f)}, len(lotes)
        self.total = self.bien = self.cortadas = self.fichas = 0
        self.faltan = 0

    def pendientes(self, cuantas: dict[str, int] | None = None) -> list[tuple[str, int]]:
        """(pregunta, número de respuesta) de lo que falta. cuantas: respuestas de cada pregunta, contando la 0; si no se dice, solo esa."""
        r = [(q, k) for q in self.preguntas for k in range((cuantas or {}).get(q, 1)) if (q, k) not in self.hechas]
        self.faltan = len(r)
        print(f"{len(self.preguntas)} preguntas; {len(self.hechas)} respuestas hechas, faltan {len(r)}", flush=True)
        return r

    def apuntar(self, q: str, a: int, texto: str, fin: str, fichas: int, lectura: int, **mas) -> None:
        n = nota(self.preguntas[q]["ej"], texto, fin)
        self.filas.append({"q": q, "a": a, "texto": texto, "fin": fin, "fichas": fichas, "lectura": lectura, **mas, **n})
        self.total, self.bien, self.cortadas, self.fichas = self.total + 1, self.bien + bool(n.get("laxo")), self.cortadas + (fin != "eog"), self.fichas + fichas
        self.reloj.dice = (f"{self.total} respuestas de {self.faltan}, {self.fichas / max(1.0, self.reloj.gastado()):.0f} fichas/s, {self.fichas / self.total:.0f} por respuesta, "
                           f"cortadas el {100 * self.cortadas / self.total:.0f} %" + (f", bien el {100 * self.bien / self.total:.0f} %" if n else ""))
        if time.monotonic() - self.antes > GUARDAR:
            self.guardar()

    def guardar(self) -> None:
        if self.filas:
            guardar_jsonl(self.carpeta / f"lote-{self.lote:05d}.jsonl", self.filas)
            self.lote += 1
            self.filas = []
        self.antes = time.monotonic()

    def cerrar(self, **mas) -> None:
        self.guardar()
        todas = sorted((x for f in sorted(self.carpeta.glob("lote-*.jsonl")) for x in leer_jsonl(f)), key=lambda x: (x["q"], x["a"]))
        for n, filas in (("respuestas", [x for x in todas if not x["a"]]), ("votos", [x for x in todas if x["a"]])):
            if filas:
                guardar_jsonl(self.carpeta / f"{n}.jsonl", filas)
        seg = self.reloj.gastado()
        guardar_json(self.carpeta / f"resumen-{self.lote:05d}.json", {
            "respuestas": self.total, "bien": self.bien, "cortadas": self.cortadas, "fichas": self.fichas, "segundos": round(seg, 1),
            "fichas_por_segundo": round(self.fichas / max(1e-3, seg), 1), **mas})


def cabecera(preguntas, **mas) -> dict:
    return {"preguntas": [sha256_fichero(x) for x in preguntas], **mas}
