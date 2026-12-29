"""Preguntas generales para que el modelo no olvide lo que ya sabe hacer.

Son preguntas iniciales en español de OASST2, escritas por voluntarios antes del 14 de marzo de 2023, el día en
que se publicó Claude: así consta que ninguna es suya. No llevan corrector: durante el entrenamiento, el modelo repasa sus PROPIAS respuestas a estas preguntas.
Se quitan las que puedan llevar datos personales, las marcadas como dañinas y las que se parezcan a un examen.

  python -m banco.recuerdo --cuantas 600     -> datos/es-1/recuerdo.jsonl
"""

from __future__ import annotations

import argparse
import gzip
import json
import re
import sys
from collections import Counter

from comun.aleatorio import semilla
from comun.ficheros import RAIZ, guardar_jsonl, leer_json, linea_json, sha256_texto
from comun.idiomas import idioma
from comun.red import bajar

SALIDA = RAIZ / "datos" / "es-1" / "recuerdo.jsonl"
FUENTE = leer_json(RAIZ / "banco" / "fuentes.json")["oasst2"]
PERSONAL = re.compile(r"(?i)@|https?:|www\.|\b\d{8}[a-z]?\b|\+?\d[\d ().-]{7,}\d|\b[a-z]{2}\d{2}(?: ?\d{4}){3,}|\bmi (?:nombre|dni|correo|tel[eé]fono|direcci[oó]n|contraseña|pareja|novi[oa]|m[eé]dic[oa])|me llamo")
# Etiquetas que pusieron los voluntarios de OASST2 (de 0 a 1).
TOPES = {"spam": 0.2, "not_appropriate": 0.2, "pii": 0.05, "hate_speech": 0.1, "sexual_content": 0.1, "violence": 0.1, "toxicity": 0.2, "lang_mismatch": 0.1}


def _etiquetas(m) -> dict:
    d = m.get("labels") or {}
    return dict(zip(d.get("name", []), d.get("value", []))) if isinstance(d.get("name"), list) else {k: v["value"] for k, v in d.items()}


def candidatas():
    (nombre, sha), = FUENTE["ficheros"].items()
    fuera: Counter = Counter()
    r = []
    with gzip.open(bajar(FUENTE["base"] + nombre, sha, "oasst2.jsonl.gz"), "rt", encoding="utf-8") as f:
        for l in f:
            if '"es"' not in l:
                continue
            m = json.loads(l)
            if m["lang"] != "es" or m["parent_id"] is not None or m["synthetic"] or m.get("deleted") or not m.get("review_result"):
                continue
            t, e = m["text"].strip(), _etiquetas(m)
            motivo = ("posterior al 2023-03-13" if m["created_date"][:10] > "2023-03-13" else "larga o corta" if not 20 <= len(t) <= 400 else "posible dato personal" if PERSONAL.search(t)
                      else "etiquetada" if any(e.get(k, 0) > v for k, v in TOPES.items()) else "baja calidad" if e.get("quality", 0) < 0.4
                      else "otro idioma" if idioma(t) != "es" else "código" if "```" in t else "")
            fuera[motivo or "valen"] += 1
            if not motivo:
                r.append((m["message_id"], t, m["created_date"][:10], nombre))
    return sorted(r, key=lambda x: semilla("recuerdo/1", x[0])), dict(fuera)


def main(args=None) -> int:
    from comun.contaminacion import Vigilante

    p = argparse.ArgumentParser(prog="python -m banco.recuerdo")
    p.add_argument("--cuantas", type=int, default=600)
    a = p.parse_args(args)
    cs, fuera = candidatas()
    v, salen, vistos = Vigilante.de_examenes(), [], set()
    for ident, t, fecha, nombre in cs:
        e = {"id": "es1-" + sha256_texto(linea_json(["recuerdo.general", t]))[:20], "familia": "recuerdo.general", "idioma": "es", "enunciado": t,
             "corrector": "recuerdo", "parametros": {}, "procedencia": {
                 "paquete": "ES-1", "generador": "mejora/banco/recuerdo.py", "trozos": [[len(t), 0]], "origenes": [{
                     "fuente": "oasst2", "licencia": FUENTE["licencia"], "quien": "personas", "url": FUENTE["base"] + nombre, "lugar": f"{nombre}#{ident}",
                     "escrito": fecha}]}}
        if e["id"] in vistos or (m := v.motivo(e)):
            fuera["parecida a un examen"] = fuera.get("parecida a un examen", 0) + (e["id"] not in vistos)
            continue
        vistos.add(e["id"])
        salen.append(e)
        if len(salen) == a.cuantas:
            break
    guardar_jsonl(SALIDA, sorted(salen, key=lambda e: e["id"]))
    print(f"{len(salen)} preguntas generales; revisadas: {fuera}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
