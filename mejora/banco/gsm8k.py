"""Problemas de enunciado: la mitad de entrenamiento de GSM8K, traducida por el propio modelo abierto.

Necesita el modelo y mucho tiempo de cálculo (unas 100 fichas por problema): está pensado para una gráfica alquilada.
Un problema solo entra si la traducción conserva todos los números, está en español, tiene un tamaño parecido y no se
parece a ningún examen. MGSM es la otra mitad de GSM8K traducida: por eso el vigilante es aquí imprescindible.

  python -m banco.gsm8k --modelo M.gguf --cuantos 2000 --parte 1/4 [--gpu --ranuras 16] --salida problemas-1.jsonl
"""

from __future__ import annotations

import argparse
import json
import re
import sys
from collections import Counter
from concurrent.futures import ThreadPoolExecutor

from comun.aleatorio import semilla
from comun.contaminacion import Vigilante, cifras
from comun.ficheros import RAIZ, guardar_jsonl, leer_json, linea_json, sha256_fichero, sha256_texto
from comun.idiomas import es_o_en
from comun.red import bajar
from comun.servidor import VERSION_MOTOR, Servidor

from .frases import SNI_TRADUCIR, _limpiar, leer_origen

FUENTE = leer_json(RAIZ / "banco" / "fuentes.json")["gsm8k"]


def problemas() -> list[dict]:
    """Los 7.473 problemas en orden de sorteo, con su respuesta numérica."""
    (nombre, sha), = FUENTE["ficheros"].items()
    r = []
    for i, l in enumerate(bajar(FUENTE["base"] + nombre, sha, "gsm8k_train.jsonl").read_text("utf-8").splitlines()):
        d = json.loads(l)
        r.append({"n": i, "en": " ".join(d["question"].split()), "respuesta": d["answer"].rsplit("####", 1)[1].strip().replace(",", "")})
    return sorted(r, key=lambda x: semilla("gsm8k/1", x["n"]))


def problema_en_la_traduccion(en: str, es: str) -> str:
    """Motivo para no usar una traducción, o vacío."""
    a, b = es_o_en(es)
    if a <= 2 * b:
        return "otro idioma"
    if cifras(en) != cifras(es):
        return "cambian los números"
    if not 0.7 <= len(es) / len(en) <= 1.5:
        return "tamaño raro"
    if len(re.findall(r"[?¿]", es)) == 0 or re.search(r"[*#`<>\\]", es):
        return "forma rara"
    return ""


def main(args=None) -> int:
    p = argparse.ArgumentParser(prog="python -m banco.gsm8k")
    p.add_argument("--modelo", required=True)
    p.add_argument("--cuantos", type=int, default=2000)
    p.add_argument("--parte", default="1/1")
    p.add_argument("--hilos", type=int, default=4)
    p.add_argument("--ranuras", type=int, default=1)
    p.add_argument("--gpu", action="store_true")
    p.add_argument("--salida", required=True)
    a = p.parse_args(args)
    k, n = map(int, a.parte.split("/"))
    orden, sha, v = leer_origen("sni/" + SNI_TRADUCIR.split("_")[0]), sha256_fichero(a.modelo), Vigilante.de_examenes()
    codigo = sha256_fichero(__file__)
    (nombre, _), = FUENTE["ficheros"].items()
    fuera: Counter = Counter()

    def uno(q):
        x = s.chat(f'{orden["texto"]}\n\nInput: "{q["en"]}"\nOutput:', max_fichas=80 + len(q["en"]) // 2, semilla=q["n"])
        es = _limpiar(x["texto"])
        if m := problema_en_la_traduccion(q["en"], es):
            return m
        e = {"id": "es1-" + sha256_texto(linea_json(["problema.gsm8k", es, q["respuesta"]]))[:20], "familia": "problema.gsm8k", "idioma": "es",
             "enunciado": es, "corrector": "numero/1", "parametros": {"respuesta": q["respuesta"]}, "procedencia": {
                 "paquete": "ES-1", "generador": "mejora/banco/gsm8k.py", "codigo_sha256": codigo, "semilla": str(q["n"]), "trozos": [[len(es), 0]],
                 "origenes": [{"fuente": "gsm8k", "licencia": FUENTE["licencia"], "quien": "personas", "url": FUENTE["base"] + nombre,
                               "lugar": f"{nombre}#{q['n'] + 1}", "escrito": FUENTE["escrito"], "sha256_origen": sha256_texto(q["en"]),
                               "traduccion": {"quien": "modelo", "modelo_sha256": sha, "motor": VERSION_MOTOR, "temperatura": "0", "semilla": q["n"],
                                              "revision_humana": "pendiente"}}]}}
        # Se compara la traducción y también el original en inglés: una copia puede esconderse en cualquiera de los dos.
        return v.motivo(e) or v.motivo({**e, "enunciado": q["en"], "procedencia": {}}) or e

    with Servidor(a.modelo, hilos=a.hilos, ranuras=a.ranuras, gpu=a.gpu, contexto=2048) as s, ThreadPoolExecutor(a.ranuras) as ex:
        r = list(ex.map(uno, problemas()[:a.cuantos][k - 1::n]))
    buenos = [x for x in r if isinstance(x, dict)]
    fuera.update(x for x in r if isinstance(x, str))
    guardar_jsonl(a.salida, buenos)
    print(f"{len(buenos)} problemas listos de {len(r)}; fuera: {dict(fuera)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
