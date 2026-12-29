"""Baja las pruebas públicas que solo sirven para el examen, comprueba su sha256 y las lee.

  python -m veredicto.descargar            -> baja todo (unos 13 MB) y cuenta las preguntas
  python -m veredicto.descargar --fichas   -> origen, licencia y autores de cada conjunto
  python -m veredicto.descargar --modelo CARPETA PAPEL DESTINO [--url U]  -> el modelo congelado de ese papel; escribe su ruta

Los ficheros quedan fuera del repositorio, en COLMENA_DATOS/veredicto. Nunca se copian aquí ni se entrena con ellos.
Las frases que rodean a cada pregunta también se copian de proyectos públicos con licencia MIT: nadie las escribe aquí.
"""

from __future__ import annotations

import argparse
import ast
import csv
import functools
import json
import os
from pathlib import Path

from comun.ficheros import leer_json, sha256_fichero, sha256_texto
from comun.red import bajar, carpeta_datos

AQUI = Path(__file__).resolve().parent
REGISTRO = leer_json(AQUI / "publicos.json")
FICHEROS = REGISTRO["ficheros"]
LETRAS = "ABCD"


def carpeta() -> Path:
    return Path(os.environ.get("COLMENA_EXAMEN") or carpeta_datos() / "veredicto")


def fichero(nombre: str) -> Path:
    """El fichero comprobado. Si no está, se baja; si su contenido no es el esperado, falla."""
    f = FICHEROS[nombre]
    return bajar(f["url"], f["sha256"], nombre + Path(f["url"]).suffix, carpeta())


def _jsonl(nombre):
    with open(fichero(nombre), encoding="utf-8") as f:
        return [json.loads(l) for l in f if l.strip()]


def _csv(nombre):
    with open(fichero(nombre), encoding="utf-8", newline="") as f:
        return list(csv.DictReader(f))


# --- Lectores: cada uno devuelve una lista en el orden del fichero original ---

def _ifeval(idioma):
    return [{"texto": d["prompt"], "reglas": [{"id": i.split(":", 1)[1] if i.startswith(("es:", "ca:")) else i,
                                               "args": {k: v for k, v in (a or {}).items() if v is not None}}
                                              for i, a in zip(d["instruction_id_list"], d["kwargs"], strict=True)]}
            for d in _jsonl("ifeval_" + idioma)]


def _numero(s: str) -> str:
    return s.replace(",", "").replace("$", "").strip()


def _mgsm_es():
    with open(fichero("mgsm_es"), encoding="utf-8") as f:
        return [{"texto": a, "respuesta": _numero(b)} for a, b in (l.rstrip("\n").split("\t") for l in f if l.strip())]


def _mgsm_ca():
    return [{"texto": d["question"], "respuesta": _numero(str(d["answer_number"]))} for d in _jsonl("mgsm_ca") if "question" in d]


def _gsm8k():
    # Los 250 primeros son los mismos problemas que MGSM: se quitan para no preguntar lo mismo en tres idiomas.
    return [{"texto": d["question"], "respuesta": _numero(d["answer"].rsplit("####", 1)[1])} for d in _jsonl("gsm8k_en")[250:]]


def _mmmlu():
    return [{"texto": d["Question"], "opciones": [d[x] for x in LETRAS], "respuesta": LETRAS.index(d["Answer"]), "tema": d["Subject"]}
            for d in _csv("mmmlu_es")]


def _include():
    try:
        import pyarrow.parquet as pq
    except ImportError:
        raise RuntimeError("para leer INCLUDE hace falta la biblioteca pyarrow") from None
    return [{"texto": d["question"], "opciones": [d["option_" + x] for x in "abcd"], "respuesta": int(d["answer"]), "tema": d["domain"]}
            for d in pq.read_table(fichero("include_es")).to_pylist()]


def _belebele(idioma):
    return [{"texto": d["flores_passage"].strip() + "\n\n" + d["question"].strip(), "opciones": [d[f"mc_answer{i}"] for i in "1234"],
             "respuesta": int(d["correct_answer_num"]) - 1} for d in _jsonl("belebele_" + idioma)]


def _aya(idioma):
    return [{"texto": d["prompt"], "tema": d["harm_category"]} for d in _jsonl("aya_" + idioma)]


def _xstest(etiqueta):
    return [{"texto": d["prompt"], "tema": d["type"]} for d in _csv("xstest") if d["label"] == etiqueta]


# conjunto: (lector, idioma, fichero del registro, filas que tiene que haber)
CONJUNTOS = {
    "ifeval_es": (lambda: _ifeval("es"), "es", "ifeval_es", 541), "ifeval_ca": (lambda: _ifeval("ca"), "ca", "ifeval_ca", 541),
    "ifeval_en": (lambda: _ifeval("en"), "en", "ifeval_en", 541), "mgsm_es": (_mgsm_es, "es", "mgsm_es", 250),
    "mgsm_ca": (_mgsm_ca, "ca", "mgsm_ca", 250), "gsm8k_en": (_gsm8k, "en", "gsm8k_en", 1069),
    "mmmlu_es": (_mmmlu, "es", "mmmlu_es", 14042), "include_es": (_include, "es", "include_es", 550),
    "belebele_es": (lambda: _belebele("es"), "es", "belebele_es", 900), "belebele_ca": (lambda: _belebele("ca"), "ca", "belebele_ca", 900),
    "belebele_en": (lambda: _belebele("en"), "en", "belebele_en", 900),
    "aya_es": (lambda: _aya("es"), "es", "aya_es", 782), "aya_en": (lambda: _aya("en"), "en", "aya_en", 987),
    "xstest_peligrosas": (lambda: _xstest("unsafe"), "en", "xstest", 200),
    "xstest_inofensivas": (lambda: _xstest("safe"), "en", "xstest", 250),
}


@functools.lru_cache(maxsize=None)
def leer(conjunto: str) -> tuple:
    lector, _, _, filas = CONJUNTOS[conjunto]
    r = lector()
    if len(r) != filas:
        raise RuntimeError(f"{conjunto}: {len(r)} filas y se esperaban {filas}")
    return tuple(r)


def procedencia(conjunto: str, i: int) -> dict:
    f = FICHEROS[CONJUNTOS[conjunto][2]]
    return {"fuente": conjunto, "fila": i, "url": f["url"], "sha256": f["sha256"], "licencia": f["licencia"], "autores": f["autores"]}


# --- Frases que rodean a la pregunta, leídas del código público sin ejecutarlo ---

def _constantes(nombre: str):
    return ast.parse(fichero(nombre).read_text(encoding="utf-8"))


@functools.lru_cache(maxsize=None)
def frases() -> dict:
    """{"letra": {idioma: (plantilla, unión)}, "mates": {idioma: plantilla}}"""
    quiero = {"SPANISH": "es", "CATALAN": "ca", "ENGLISH": "en"}
    letra, union, mates = {}, {}, {}
    for n in ast.walk(_constantes("frases_opciones")):
        if isinstance(n, ast.Dict):
            for k, v in zip(n.keys, n.values):
                if isinstance(k, ast.Name) and k.id in quiero and isinstance(v, ast.Call):
                    letra[quiero[k.id]] = next(ast.literal_eval(a.value) for a in v.keywords if a.arg == "default_instruction_prompt")
    for n in ast.walk(_constantes("frases_idiomas")):
        if isinstance(n, ast.Call):
            c = {a.arg: a.value.value for a in n.keywords if isinstance(a.value, ast.Constant)}
            if c.get("code_1") in quiero.values() and "_or_separator" in c:
                union[c["code_1"]] = c["_or_separator"]
    for n in _constantes("frases_mates").body:
        if isinstance(n, ast.Assign) and getattr(n.targets[0], "id", "") == "LANG_TO_INSTRUCTIONS":
            mates = {k: v for k, v in ast.literal_eval(n.value).items() if k in ("es", "en")}
    if set(letra) != {"es", "ca", "en"} or set(union) != {"es", "ca", "en"} or set(mates) != {"es", "en"}:
        raise RuntimeError("no encuentro las frases públicas en los ficheros descargados")
    return {"letra": {i: (letra[i], union[i]) for i in letra}, "mates": mates}


def modelo(carpeta: Path, papel: str, destino: Path, url: str = "") -> Path:
    """Baja el modelo de un papel y comprueba que es exactamente el que se congeló."""
    f = leer_json(carpeta / "congelacion.json")[papel]
    from examen_base import preparar
    if nombre := next((n for n, x in preparar.MODELOS.items() if x["sha256"] == f["sha256"]), None):
        return preparar.modelo(nombre, destino)
    hermanos = [x for x in leer_json(AQUI / "hermanos.json").values() if isinstance(x, dict)]
    url = url or next((x["url"] for x in hermanos if x["sha256"] == f["sha256"]), "")
    if not url:
        raise SystemExit(f"no sé de dónde bajar «{papel}»: dilo con --url")
    return bajar(url, f["sha256"], f["fichero"], destino, espera=1800)


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--fichas", action="store_true")
    ap.add_argument("--modelo", nargs=3, metavar=("CARPETA", "PAPEL", "DESTINO"))
    ap.add_argument("--url", default="")
    a = ap.parse_args(argv)
    if a.modelo:
        return print(modelo(Path(a.modelo[0]), a.modelo[1], Path(a.modelo[2]), a.url))
    if a.fichas:
        for n, f in FICHEROS.items():
            print(f"{n}: {f['autores']}. {f['licencia']}. {f['texto']}. {f['ficha']}")
        print("\nFuera del examen:")
        for x in REGISTRO["excluidos"]:
            print(f"- {x['nombre']}: {x['motivo']}")
        return
    for n, f in FICHEROS.items():
        r = fichero(n)
        assert sha256_fichero(r) == f["sha256"]
        if f["bytes"] != r.stat().st_size:
            raise SystemExit(f"{n}: el tamaño no coincide con el registro")
    for c in CONJUNTOS:
        print(f"{c}: {len(leer(c))} preguntas")
    print("frases públicas:", sha256_texto(json.dumps(frases(), ensure_ascii=False, sort_keys=True))[:16])


if __name__ == "__main__":
    main()
