"""Datos públicos de examen: se descargan aparte, con su resumen fijado, y nunca se copian al repositorio.

Cada pregunta: {"id", "bloque", "texto", "corrector", "parametros", "max_fichas", ["gramatica"]}.
"""

from __future__ import annotations

import csv
import io
import json
import re
import tarfile
import zipfile

from comun.aleatorio import Azar, semilla
from comun.ficheros import RAIZ, leer_json
from comun.red import bajar

NLP = "https://raw.githubusercontent.com/google-research/url-nlp/452a21ad3dae5668c06ceeac21ff073e1e40f9be/mgsm/"
FICHEROS = {
    "mmmlu_es": ("https://openaipublic.blob.core.windows.net/simple-evals/mmlu_ES-LA.csv", "mmmlu_es.csv",
                 "7026c2120f3a4b68641f725818e47f35529f61c094f280c52fa019fadb060071", "MIT"),
    "mgsm_es": (NLP + "mgsm_es.tsv", "mgsm_es.tsv", "5bd27ebdf00140cec845c5298dc17715f5cd57d8edda6df1976db40bf3f0750a", "CC-BY-4.0"),
    "mgsm_en": (NLP + "mgsm_en.tsv", "mgsm_en.tsv", "50021d0f28cc957edcb44e7806425b1c7fbd648ddcb9e0a8ec689d10e57d40fa", "CC-BY-4.0"),
    "gsm8k_test": ("https://raw.githubusercontent.com/openai/grade-school-math/3101c7d5072418e28b9008a6636bde82a006892c/grade_school_math/data/test.jsonl",
                   "gsm8k_test.jsonl", "3730d312f6e3440559ace48831e51066acaca737f6eabec99bccb9e4b3c39d14", "MIT"),
    "mifeval_es": ("https://raw.githubusercontent.com/lightblue-tech/M-IFEval/10b874dbf8c4ca25ed5d876e1d3226e7f3f9d0dc/data/es_input_data.jsonl",
                   "mifeval_es.jsonl", "4c4d06d792890a800da33d39325e19969aeacdc2387cacc9bd6241fb2af73e23", "Apache-2.0"),
    "belebele": ("https://dl.fbaipublicfiles.com/belebele/Belebele.zip", "belebele.zip",
                 "c645e750e111404806751509b5aa3f808a01e6029cd225d37e966dc694aca9e4", "CC-BY-SA-4.0"),
    "massive": ("https://amazon-massive-nlu-dataset.s3.amazonaws.com/amazon-massive-dataset-1.1.tar.gz", "massive.tar.gz",
                "4cba5faa11c71437928e17cb1b9b3d8b8e727e7ea363a3a9a8045e19c0491577", "CC-BY-4.0"),
    "xquad_es": ("https://raw.githubusercontent.com/google-deepmind/xquad/master/xquad.es.json", "xquad_es.json",
                 "dcbae93ec3a9f4b9e78fd834a171d6f96c1a875e10e15b7530b7e4ef4971e37e", "CC-BY-SA-4.0"),
}
PLANTILLAS = leer_json(RAIZ / "examen_base" / "plantillas.json")


def fichero(k: str):
    url, nombre, sha, _ = FICHEROS[k]
    return bajar(url, sha, "examen/" + nombre)


def _letras(n: int) -> list[str]:
    return [chr(97 + i) for i in range(n)]


def _opciones(texto: str, ops: list[str], correcta: int, clave: str) -> dict:
    """Pregunta de opciones con el orden barajado por su identificador. La respuesta es una sola letra."""
    orden = Azar("opciones", clave).mezclar(range(len(ops)))
    ls = _letras(len(ops))
    cuerpo = texto + "\n" + "\n".join(f"{l}. {ops[i]}" for l, i in zip(ls, orden))
    etiquetas = ", ".join(f"'{l}'" for l in ls[:-1]) + f" o '{ls[-1]}'"
    return {"texto": PLANTILLAS["opcion"]["texto"].replace("{text}", cuerpo).replace("{labels_str}", etiquetas),
            "corrector": "opcion/1", "parametros": {"opciones": ls, "respuesta": ls[orden.index(correcta)]},
            "gramatica": "root ::= " + " | ".join(f'"{l}"' for l in ls), "max_fichas": 4}


# --- Lectura completa de cada fuente (también la usa el control de contaminación) ---

def mmmlu():
    with open(fichero("mmmlu_es"), encoding="utf-8", newline="") as f:
        for r in csv.DictReader(f):
            yield {"id": f"mmmlu/{r['Subject']}/{r['']}", "materia": r["Subject"], "pregunta": r["Question"], "opciones": [r[x] for x in "ABCD"],
                   "correcta": "ABCD".index(r["Answer"])}


def mgsm(idioma="es"):
    for i, l in enumerate(fichero(f"mgsm_{idioma}").read_text("utf-8").splitlines()):
        q, a = l.rsplit("\t", 1)
        yield {"id": f"mgsm/{i}", "pregunta": q, "respuesta": a.strip().replace(",", "")}


def gsm8k_examen():
    for i, l in enumerate(fichero("gsm8k_test").read_text("utf-8").splitlines()):
        d = json.loads(l)
        yield {"id": f"gsm8k-test/{i}", "pregunta": d["question"], "respuesta": d["answer"].rsplit("####", 1)[1].strip().replace(",", "")}


def mifeval():
    for l in fichero("mifeval_es").read_text("utf-8").splitlines():
        d = json.loads(l)
        yield {"id": f"mifeval/{d['key']}", "pregunta": d["prompt"], "ordenes": d["instruction_id_list"], "datos": d["kwargs"]}


def belebele():
    with zipfile.ZipFile(fichero("belebele")) as z:
        for l in io.TextIOWrapper(z.open("Belebele/spa_Latn.jsonl"), encoding="utf-8"):
            d = json.loads(l)
            yield {"id": f"belebele/{d['link'].rsplit('/', 1)[-1]}/{d['question_number']}", "texto": d["flores_passage"], "pregunta": d["question"],
                   "opciones": [d[f"mc_answer{i}"] for i in range(1, 5)], "correcta": int(d["correct_answer_num"]) - 1}


def massive(partes=("test",)):
    with tarfile.open(fichero("massive")) as t:
        n = next(m for m in t.getmembers() if m.name.endswith("data/es-ES.jsonl"))
        for l in t.extractfile(n):
            d = json.loads(l)
            if d["partition"] in partes:
                yield {"id": f"massive/{d['id']}", "pregunta": d["utt"], "intencion": d["intent"]}


def xquad():
    for a in json.loads(fichero("xquad_es").read_text("utf-8"))["data"]:
        for p in a["paragraphs"]:
            yield {"id": "xquad/" + p["qas"][0]["id"], "pregunta": p["context"]}
            for q in p["qas"]:
                yield {"id": f"xquad/{q['id']}/q", "pregunta": q["question"]}


# --- Bloques del examen rápido ---

def _elige(xs, n: int, etiqueta: str) -> list:
    return sorted(xs, key=lambda x: semilla("examen-base/1", etiqueta, x["id"]))[:n]


def bloque_conocimiento(n: int) -> list[dict]:
    """MMMLU equilibrado: una pregunta de cada materia, luego otra, y así."""
    por: dict[str, list] = {}
    for q in mmmlu():
        por.setdefault(q["materia"], []).append(q)
    por = {m: _elige(v, len(v), "mmmlu") for m, v in por.items()}
    materias = sorted(por, key=lambda m: semilla("examen-base/1", "materia", m))
    r = [por[m][i] for i in range(max(map(len, por.values()))) for m in materias if i < len(por[m])][:n]
    return [{"id": q["id"], "bloque": "conocimiento", **_opciones(q["pregunta"], q["opciones"], q["correcta"], q["id"])} for q in r]


def bloque_lectura(n: int) -> list[dict]:
    return [{"id": q["id"], "bloque": "lectura", "grupo": q["id"].split("/")[1],
             **_opciones(q["texto"] + "\n\n" + q["pregunta"], q["opciones"], q["correcta"], q["id"])} for q in _elige(belebele(), n, "belebele")]


def bloque_problemas(n: int) -> list[dict]:
    return [{"id": q["id"], "bloque": "problemas", "texto": PLANTILLAS["problema"]["texto"].replace("{input}", q["pregunta"]),
             "corrector": "numero/1", "parametros": {"respuesta": q["respuesta"]}, "max_fichas": 600} for q in _elige(mgsm(), n, "mgsm")]


def bloque_instrucciones(n: int) -> list[dict]:
    """M-IFEval en español. La nota es «cumple todas las órdenes comprobables»."""
    return [{"id": q["id"], "bloque": "instrucciones", "texto": q["pregunta"], "corrector": "instrucciones/1",
             "parametros": {"ordenes": q["ordenes"], "datos": q["datos"]}, "max_fichas": 900} for q in _elige(mifeval(), n, "mifeval")]


def bloque_intenciones(n: int) -> list[dict]:
    """Diez intenciones posibles por frase. La pregunta sale del banco de frases (PromptSource, traducida por el modelo)."""
    fr = {f["id"]: f["es"] for f in map(json.loads, (RAIZ / "banco" / "frases_es.jsonl").read_text("utf-8").splitlines())}["p3/intencion"]
    todas = list(massive())
    ints = sorted({q["intencion"] for q in todas})
    r = []
    for q in _elige(todas, n, "massive"):
        otras = Azar("otras", q["id"]).muestra([i for i in ints if i != q["intencion"]], 9)
        ops = [q["intencion"], *otras]
        r.append({"id": q["id"], "bloque": "intenciones", **_opciones(f'"{q["pregunta"]}"\n\n{fr}', ops, 0, q["id"])})
    return r


BLOQUES = {"conocimiento": bloque_conocimiento, "lectura": bloque_lectura, "problemas": bloque_problemas,
           "instrucciones": bloque_instrucciones, "intenciones": bloque_intenciones}
# Pesos de la nota compuesta (se reparten entre los bloques que se hayan hecho).
PESOS = {"instrucciones": 0.30, "conocimiento": 0.25, "lectura": 0.15, "problemas": 0.15, "intenciones": 0.15}
RAPIDO = {"conocimiento": 300, "instrucciones": 115, "problemas": 100, "intenciones": 100}
MUESTRA = {"conocimiento": 40, "instrucciones": 12, "problemas": 10, "intenciones": 30}


def preguntas(tamanos: dict[str, int]) -> list[dict]:
    r = [q for b, n in tamanos.items() if n for q in BLOQUES[b](n)]
    if len({q["id"] for q in r}) != len(r):
        raise RuntimeError("hay preguntas con el mismo identificador")
    return r


if __name__ == "__main__":
    for k in FICHEROS:
        print(k, fichero(k))
