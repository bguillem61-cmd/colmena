"""Las frases de los ejercicios: de dónde sale cada una y quién la escribió.

Regla: nadie escribe aquí instrucciones a mano. Cada frase se copia de una fuente pública con licencia
(definiciones de tareas de 2021-2022, plantillas de 2019, preguntas de voluntarios de 2023) y, si está en
inglés, la traduce el propio modelo abierto. Este fichero solo contiene lugares: fichero, línea y número de frase.

  python -m banco.frases extraer     -> banco/frases_origen.jsonl   (descarga las fuentes y copia)
  python -m banco.frases traducir    -> banco/frases_es.jsonl       (necesita el modelo)
  python -m banco.frases revisar     -> repite los controles automáticos, sin modelo
  python -m banco.frases hoja        -> lista para que una persona las lea y las apruebe
  python -m banco.frases aprobar --quien "Nombre" [--solo id …]
  python -m banco.frases descartar --quien "Nombre" --motivo "…" --solo id …

Nadie corrige una traducción a mano: si está mal, se descarta y la familia espera a otra.
"""

from __future__ import annotations

import argparse
import ast
import gzip
import json
import re
import sys
import time
from collections import Counter
from pathlib import Path

from comun.contaminacion import cifras
from comun.ficheros import RAIZ, guardar_json, guardar_jsonl, leer_json, leer_jsonl, sha256_fichero, sha256_texto
from comun.idiomas import es_o_en
from comun.red import bajar, carpeta_datos, pedir

AQUI = RAIZ / "banco"
ORIGEN, ES, DECISIONES = AQUI / "frases_origen.jsonl", AQUI / "frases_es.jsonl", AQUI / "frases_decisiones.json"
FUENTES = leer_json(AQUI / "fuentes.json")

# Definiciones completas de tareas (Super-NaturalInstructions).
SNI = """
063_first_i_elements 064_all_elements_except_first_i 078_all_elements_except_last_i 079_conala_concat_strings
091_all_elements_from_index_i_to_j 093_conala_normalize_lists 094_conala_calculate_mean 095_conala_max_absolute_value
096_conala_list_index_subtraction 098_conala_list_intersection
099_reverse_elements_between_index_i_and_j 100_concatenate_all_elements_from_index_i_to_j
101_reverse_and_concatenate_all_elements_from_index_i_to_j 113_count_frequency_of_letter
122_conala_list_index_addition 124_conala_pair_averages 125_conala_pair_differences 158_count_frequency_of_words
160_replace_letter_in_a_sentence 161_count_words_containing_letter 162_count_words_starting_with_letter
163_count_words_ending_with_letter 205_remove_even_elements 206_collatz_conjecture 207_max_element_lists
208_combinations_of_list 243_count_elements_in_set_intersection 244_count_elements_in_set_union
267_concatenate_and_reverse_all_elements_from_index_i_to_j 365_synthetic_remove_vowels 366_synthetic_return_primes
367_synthetic_remove_floats 368_synthetic_even_or_odd_calculation 369_synthetic_remove_odds
370_synthetic_remove_divisible_by_3 371_synthetic_product_of_list 372_synthetic_palindrome_numbers
373_synthetic_round_tens_place 374_synthetic_pos_or_neg_calculation 376_reverse_order_of_words
377_remove_words_of_given_length 378_reverse_words_of_given_length
488_extract_all_alphabetical_elements_from_list_in_order 497_extract_all_numbers_from_list_in_order
499_extract_and_add_all_numbers_from_list 504_count_all_alphabetical_elements_in_list
505_count_all_numerical_elements_in_list 506_position_of_all_alphabetical_elements_in_list
507_position_of_all_numerical_elements_in_list
509_collate_of_all_alphabetical_and_numerical_elements_in_list_separately
600_find_the_longest_common_substring_in_two_strings 605_find_the_longest_common_subsequence_in_two_lists
606_sum_of_all_numbers_in_list_between_positions_i_and_j
622_replace_alphabets_in_a_list_by_their_position_in_english_alphabet
636_extract_and_sort_unique_alphabets_in_a_list 637_extract_and_sort_unique_digits_in_a_list
756_find_longert_substring_and_return_all_unique_alphabets_in_it 850_synthetic_longest_palindrome
851_synthetic_multiply_evens 852_synthetic_multiply_odds 1087_two_number_sum 1088_array_of_products
1148_maximum_ascii_value 1150_delete_max_min 1151_swap_max_min 1188_count_max_freq_char 1190_add_integer_to_list
1194_kth_largest_element 1315_find_range_array 1331_reverse_array 1404_date_conversion 1405_find_median
1406_kth_smallest_element 1444_round_power_of_two 1445_closest_integers 1446_farthest_integers
1542_every_ith_element_from_starting 1551_every_ith_element_from_kth_element 088_identify_typo_verification
089_swap_words_verification 758_msr_sqa_question_answer_generation
""".split()

# Solo algunas frases de una definición: (tarea, número de frase inicial, final), contando desde 1.
SNI_PARTE = {"rellenar": ("1597_nyc_slot_filling", 2, 3)}

# En estas tareas se quitan las frases que solo hablan de los límites de i y j, o de ejemplos.
SNI_TROZO = {"063": (1, 2), "064": (1, 2), "078": (1, 2), "091": (1, 2), "095": (3, 6), "099": (1, 2), "100": (1, 2),
             "101": (1, 2), "267": (1, 3), "606": (1, 3)}

# La orden con la que se pide traducir también está copiada de una tarea publicada.
SNI_TRADUCIR = "1219_ted_translation_en_es"

# Plantillas de preguntas (mathematics_dataset): fichero, línea y trozos cortos del mismo código para completar.
M = "mathematics_dataset/modules/"
DM = {
    "suma": (M + "arithmetic.py", 151, {}), "resta": (M + "arithmetic.py", 176, {}),
    "producto": (M + "arithmetic.py", 285, {}), "division": (M + "arithmetic.py", 329, {}),
    "raiz2": (M + "arithmetic.py", 371, {}), "raiz3": (M + "arithmetic.py", 375, {}),
    "expresion": (M + "arithmetic.py", 413, {}), "ecuacion": (M + "algebra.py", 195, {}),
    "sistema": (M + "algebra.py", 269, {}), "siguiente": (M + "algebra.py", 349, {}),
    "sea": (M + "algebra.py", 190, {}), "primos": (M + "numbers.py", 318, {}), "resto": (M + "numbers.py", 473, {}),
    "base": (M + "numbers.py", 507, {}), "redondeo": (M + "numbers.py", 197, {"description": ["the nearest {round_to}"]}),
    "mcd": (M + "numbers.py", 434, {"adjective": ["greatest", " common ", "divisor"]}),
    "mcm": (M + "numbers.py", 358, {"adjective": ["least"]}),
    "mayor": (M + "comparison.py", 263, {"adjective": ["biggest"], "+": ["{values}", "?"]}),
    "segundo": (M + "comparison.py", 263, {"adjective": ["second", " ", "biggest"], "+": ["{values}", "?"]}),
    "tercero": (M + "comparison.py", 263, {"adjective": ["third", " ", "biggest"], "+": ["{values}", "?"]}),
    "menor": (M + "comparison.py", 263, {"adjective": ["smallest"], "+": ["{values}", "?"]}),
    "cercano": (M + "comparison.py", 350, {"adjective": ["closest"], "+": ["{values}", "?"]}),
    "ascendente": (M + "comparison.py", 432, {"direction": ["ascending"], "=": "{values}"}),
    "descendente": (M + "comparison.py", 432, {"direction": ["descending"], "=": "{values}"}),
    "expandir": (M + "polynomials.py", 261, {}), "derivada": (M + "calculus.py", 94, {}),
    "derivada2": (M + "calculus.py", 102, {"nth": ["second"]}),
    "antes": (M + "measurement.py", 255, {}), "despues": (M + "measurement.py", 264, {}),
    "entre": (M + "measurement.py", 273, {}),
    "unidades": (M + "measurement.py", 162, {}),
}

# Plantillas de intención de un mensaje (PromptSource): fichero, nombre de la plantilla y párrafo.
P3 = {"intencion": ("promptsource/templates/snips_built_in_intents/templates.yaml", "query_intent", 1)}

# Preguntas escritas en español por voluntarios (OASST2): identificador del mensaje y primera línea.
OASST2 = {"alfabetico": "502f5285", "corrige": "769c2d8e", "faltas": "6e11a498"}


# --- Copiar de las fuentes ---

def _fila(ident, fuente, texto, lugar, sha, idioma, **mas) -> dict:
    f = FUENTES[fuente]
    return {"id": ident, "idioma": idioma, "texto": texto, "fuente": fuente, "lugar": lugar, "url": f["base"] + lugar.split("#")[0],
            "licencia": f["licencia"], "quien": f["quien"], "escrito": f["escrito"], "sha256_origen": sha, **mas}


def _definicion(nombre: str) -> tuple[str, str]:
    """La definición está al principio de un fichero grande: basta con sus primeros 16 KB."""
    lugar = f"tasks/task{nombre}.json"
    t = pedir(FUENTES["sni"]["base"] + lugar, {"Range": "bytes=0-16383"}).decode("utf-8", "replace")
    m = re.search(r'"Definition"\s*:\s*(\[.*?\])\s*,\s*"(?:Input_language|Output_language|Positive)', t, re.S)
    if not m:
        raise RuntimeError(f"sin definición en {lugar}")
    d = json.loads(m.group(1))
    if len(d) != 1:
        raise RuntimeError(f"{lugar}: se esperaba una sola definición")
    return lugar, " ".join(d[0].split())


def _partir(texto: str) -> list[str]:
    return re.split(r"(?<=[.?!])\s+(?=[A-ZÁÉÍÓÚÑ¿¡]|'?i'? )", texto)


def _constantes_de(codigo: bytes) -> list[tuple[int, str]]:
    """Textos literales de un código Python, leídos sin ejecutarlo: (línea, texto)."""
    r = sorted((n.lineno, n.col_offset, n.value) for n in ast.walk(ast.parse(codigo)) if isinstance(n, ast.Constant) and isinstance(n.value, str))
    return [(l, v) for l, _, v in r]


def _constantes(ruta: Path) -> list[tuple[int, str]]:
    return _constantes_de(ruta.read_bytes())


def _plantilla_dm(ident, fichero, linea, relleno) -> dict:
    datos = pedir(FUENTES["dm"]["base"] + fichero)
    ruta = carpeta_datos() / "dm" / Path(fichero).name
    ruta.parent.mkdir(parents=True, exist_ok=True)
    ruta.write_bytes(datos)
    cs = _constantes(ruta)
    otros = {v for _, v in cs}
    if any(t in ("second", "third") for v in relleno.values() for t in v):
        d2 = carpeta_datos() / "dm" / "display.py"
        d2.write_bytes(pedir(FUENTES["dm"]["base"] + "mathematics_dataset/util/display.py"))
        otros |= {v for _, v in _constantes(d2)}
    cand = [v for l, v in cs if l == linea and len(v) > 3]
    if ident in ("ascendente", "descendente"):  # la plantilla está partida en dos por la lista de valores
        cand = [cand[0] + relleno["="] + cand[1]] if len(cand) == 2 else []
    if len(cand) != 1:
        raise RuntimeError(f"{fichero}:{linea}: se esperaba un solo texto y hay {len(cand)}")
    t = cand[0]
    for k, trozos in relleno.items():
        if k == "=":
            continue
        for x in trozos:  # cada trozo tiene que existir en la fuente, salvo huecos y signos
            if re.search(r"[a-z]{2}", re.sub(r"\{\w+\}", "", x)) and x not in otros:
                raise RuntimeError(f"{fichero}: «{x}» no está en la fuente")
        t = t + "".join(trozos) if k == "+" else t.replace("{" + k + "}", "".join(trozos))
    return _fila(f"dm/{ident}", "dm", t, f"{fichero}#{linea}", sha256_fichero(ruta), "en")


def extraer() -> list[dict]:
    r = []
    for n in SNI + [SNI_TRADUCIR]:
        lugar, d = _definicion(n)
        k, donde, t = n.split("_")[0], "#Definition", d
        if k in SNI_TROZO:
            a, b = SNI_TROZO[k]
            t, donde = " ".join(_partir(d)[a - 1:b]), f"#Definition[{a}-{b}]"
        r.append(_fila("sni/" + k, "sni", t, lugar + donde, sha256_texto(d), "en"))
    for k, (n, a, b) in SNI_PARTE.items():
        lugar, d = _definicion(n)
        r.append(_fila("sni/" + k, "sni", " ".join(_partir(d)[a - 1:b]), f"{lugar}#Definition[{a}-{b}]", sha256_texto(d), "en"))
    for k, (f, l, rel) in DM.items():
        r.append(_plantilla_dm(k, f, l, rel))
    import yaml  # solo para copiar esta fuente

    class Lector(yaml.SafeLoader):
        pass
    Lector.add_multi_constructor("!Template", lambda c, s, n: c.construct_mapping(n, deep=True))
    for k, (f, nombre, p) in P3.items():
        b = pedir(FUENTES["p3"]["base"] + f)
        t = [x for x in yaml.load(b, Lector)["templates"].values() if x["name"] == nombre]
        r.append(_fila(f"p3/{k}", "p3", t[0]["jinja"].split("|||")[0].split("\n\n")[p].strip(), f"{f}#{nombre}[{p}]", sha256_texto(b.decode()), "en"))
    (nombre, sha), = FUENTES["oasst2"]["ficheros"].items()
    busca = {v: k for k, v in OASST2.items()}
    with gzip.open(bajar(FUENTES["oasst2"]["base"] + nombre, sha, "oasst2.jsonl.gz"), "rt", encoding="utf-8") as g:
        for l in g:
            if l.find('"es"') < 0:
                continue
            m = json.loads(l)
            k = busca.get(m["message_id"][:8])
            if k and m["lang"] == "es" and m["parent_id"] is None and not m["synthetic"]:
                r.append(_fila(f"oasst2/{k}", "oasst2", m["text"].split("\n")[0].strip(), f"{nombre}#{m['message_id']}", sha256_texto(m["text"]), "es"))
    if len({x["id"] for x in r}) != len(r):
        raise RuntimeError("identificadores repetidos")
    faltan = {f"oasst2/{k}" for k in OASST2} - {x["id"] for x in r}
    if faltan:
        raise RuntimeError(f"faltan frases: {faltan}")
    return r


# --- Controles automáticos de la traducción ---

HUECO = r"\{[^\W\d][\w ]*\}"


def huecos(t: str) -> Counter:
    return Counter(re.findall(HUECO, t))


def recuperar_huecos(origen: str, es: str) -> str:
    """El modelo a veces traduce el nombre de un hueco ({integer} pasa a {entero}). Si solo hay uno cambiado, se repone.

    Es un cambio mecánico de un código interno: no añade ni quita ninguna palabra al ejercicio. Lo mismo con la lista
    vacía escrita como dato: «"[]"» no es una palabra y no puede cambiar a «[""]» ni a «["[]"]».
    """
    if '"[]"' in origen and '["[]"]' not in origen:
        es = es.replace('["[]"]', '"[]"').replace('[""]', '"[]"')
    faltan, sobran = set(huecos(origen)) - set(huecos(es)), set(huecos(es)) - set(huecos(origen))
    return es.replace(*sobran, *faltan) if len(faltan) == len(sobran) == 1 else es


def _numeros(t: str) -> Counter:
    t = re.sub(r"[\[{][\d, \[\]]+[\]}]", " ", t)  # las listas de ejemplo se comprueban aparte
    t = re.sub(r"\b\d+(?:(?:st|nd|rd|th)\b|[ªº°])", " ", t)  # los ordinales pueden pasar a letras
    return Counter(re.findall(r"\d+(?:[.,]\d+)?", re.sub(HUECO, " ", t)))


def _variables(t: str) -> set:
    """Letras sueltas que nombran datos (i, j, k, A, B, S, c)."""
    return {x for x in re.findall(r"(?<![\w'’\[{(-])([ijkABSc])(?![\w'’:-])", t)} - {"A"} | ({"A"} if re.search(r"\bA\b(?! (?:list|set|power|prime|pal|dict|number|proper|Set|p))", t) else set())


def controles(origen: str, es: str) -> list[str]:
    """Lista de problemas. Vacía = la traducción pasa los controles automáticos."""
    p = []
    if not es.strip():
        return ["vacía"]
    if huecos(origen) != huecos(es):
        p.append("huecos distintos")
    no, ne = _numeros(origen), _numeros(es)
    if ne - no and set(ne - no) - {"1"}:
        p.append("números nuevos: " + " ".join(sorted(ne - no)))
    if faltan := set(no - ne) - set(cifras(es)):  # «3 decimales» puede pasar a «tres decimales»
        p.append("faltan números: " + " ".join(sorted(faltan)))
    if origen.count("[]") > es.count("[]"):
        p.append("falta la lista vacía")
    for l in re.findall(r"[\[{][\d, ]+[\]}]", origen):
        if l.replace(" ", "") not in es.replace(" ", ""):
            p.append(f"falta la lista {l}")
    if perdidas := _variables(origen) - _variables(es) - set(re.findall(r"\b([A-Zijkc])\b", es)):
        p.append("faltan letras: " + " ".join(sorted(perdidas)))
    for v in "ijk":  # «i» se confunde en inglés con «yo»: tiene que salir las mismas veces («ith» cuenta)
        if len(re.findall(rf"\b{v}(?:th)?\b", origen)) != len(re.findall(rf"\b{v}\b", es)):
            p.append(f"la letra {v} no sale las mismas veces")
    if re.search(r"-és\b", es):
        p.append("ordinal mal escrito")
    limpio = re.sub(HUECO, " ", es)
    a, b = es_o_en(limpio)
    if len(limpio.split()) >= 6 and a <= 2 * b:
        p.append("no parece español")
    if not 0.65 <= len(es) / len(origen) <= 1.6:
        p.append("longitud rara")
    if origen.count("\n") != es.count("\n"):
        p.append("líneas distintas")
    if re.search(r"[*#`]", es) and not re.search(r"[*#`]", origen):
        p.append("formato añadido")
    return p


def _limpiar(t: str) -> str:
    t = " ".join(t.split())
    for a, b in (('"', '"'), ("«", "»"), ("“", "”"), ("'", "'")):
        if len(t) > 2 and t.startswith(a) and t.endswith(b) and a not in t[1:-1]:
            t = t[1:-1].strip()
    return t


def traducir(modelo: str, hilos: int, solo: list[str] | None = None, segundos=0.0) -> None:
    """Traduce lo que falte. Con `segundos`, para al pasar ese tiempo: así no se acapara el modelo en una máquina compartida."""
    from comun.servidor import VERSION_MOTOR, Servidor

    filas = leer_jsonl(ORIGEN)
    orden = leer_origen("sni/" + SNI_TRADUCIR.split("_")[0])["texto"]
    hechas = {f["id"]: f for f in leer_jsonl(ES)} if ES.exists() else {}
    descartados = {(k, h) for k, d in (leer_json(DECISIONES) if DECISIONES.exists() else {}).items() for h in d.get("textos_descartados", [])}
    hechas = {k: f for k, f in hechas.items() if any(o["id"] == k for o in filas)}
    pend = [f for f in filas if f["idioma"] == "en" and f["id"] != "sni/" + SNI_TRADUCIR.split("_")[0]
            and (f["id"] in solo if solo else hechas.get(f["id"], {}).get("sha256_en") != sha256_texto(f["texto"]))]
    if not pend:
        print("nada que traducir")
        return
    sha, t0 = sha256_fichero(modelo), time.monotonic()
    with Servidor(modelo, hilos=hilos, contexto=2048) as s:
        for f in pend:
            if segundos and time.monotonic() - t0 > segundos:
                break
            mejor, n = None, max(0, hechas.get(f["id"], {}).get("semilla", 999) - 999)
            for i in range(n, n + 5):
                # El texto va entre comillas y con los rótulos de la propia fuente: es un dato, no una orden.
                x = s.chat(f'{orden}\n\nInput: "{f["texto"]}"\nOutput:', max_fichas=60 + len(f["texto"]) // 2, temperatura=0.0 if i == 0 else 0.7, semilla=1000 + i)
                es = recuperar_huecos(f["texto"], _limpiar(x["texto"]))
                pr = controles(f["texto"], es) + ([] if x["fin"] == "stop" else ["cortada"]) + ["descartada"] * ((f["id"], sha256_texto(es)) in descartados)
                if mejor is None or len(pr) < len(mejor["problemas"]):
                    mejor = {"id": f["id"], "es": es, "sha256_en": sha256_texto(f["texto"]), "modelo_sha256": sha, "motor": VERSION_MOTOR,
                             "temperatura": "0" if i == 0 else "0.7", "semilla": 1000 + i, "problemas": pr, "revision_humana": "pendiente"}
                if not pr:
                    break
            hechas[f["id"]] = mejor
            print(("bien " if not mejor["problemas"] else "MAL  ") + f["id"], mejor["problemas"] or "", flush=True)
            guardar_jsonl(ES, [hechas[k] for k in sorted(hechas)])


# --- Uso por los generadores ---

def leer_origen(ident: str) -> dict:
    """Una frase tal como está en su fuente."""
    return next(f for f in leer_jsonl(ORIGEN) if f["id"] == ident)


class Frases:
    """Frases listas para usar: solo las que pasan los controles y nadie ha descartado."""

    def __init__(self):
        dec = leer_json(DECISIONES) if DECISIONES.exists() else {}
        tr = {f["id"]: f for f in leer_jsonl(ES)} if ES.exists() else {}
        self.todas: dict[str, dict] = {}
        self.fuera: dict[str, str] = {}
        for f in leer_jsonl(ORIGEN):
            if f["id"] == "sni/" + SNI_TRADUCIR.split("_")[0]:
                continue
            d = dec.get(f["id"], {})
            if f["idioma"] == "es":
                self.todas[f["id"]] = {**f, "es": f["texto"], "traduccion": None}
                continue
            t = tr.get(f["id"])
            if not t or t["sha256_en"] != sha256_texto(f["texto"]):
                self.fuera[f["id"]] = "sin traducir"
            elif pr := controles(f["texto"], t["es"]):
                self.fuera[f["id"]] = "; ".join(pr)
            elif sha256_texto(t["es"]) in d.get("textos_descartados", []):
                self.fuera[f["id"]] = "descartada: " + d["motivo"]
            else:
                if d.get("decision") == "aprobada" and d.get("sha256_es") == sha256_texto(t["es"]):
                    t = {**t, "revision_humana": f"aprobada el {d['fecha']}"}
                self.todas[f["id"]] = {**f, "es": t["es"], "traduccion": t}

    def __getitem__(self, k: str) -> dict:
        return self.todas[k]

    def __contains__(self, k: str) -> bool:
        return k in self.todas


def main(args=None) -> int:
    p = argparse.ArgumentParser(prog="python -m banco.frases")
    p.add_argument("orden", choices=["extraer", "traducir", "revisar", "hoja", "aprobar", "descartar"])
    p.add_argument("--quien")
    p.add_argument("--motivo")
    p.add_argument("--modelo", default="/root/herr/modelos/gemma-4-E2B-it-q4_0-exact.gguf")
    p.add_argument("--hilos", type=int, default=4)
    p.add_argument("--solo", nargs="*", help="solo estas frases")
    p.add_argument("--segundos", type=float, default=0, help="para al pasar este tiempo; lo hecho queda guardado")
    a = p.parse_args(args)
    if a.orden == "revisar" and ES.exists():
        # Repite los controles y el arreglo mecánico de los huecos sobre lo ya traducido.
        en, r = {f["id"]: f["texto"] for f in leer_jsonl(ORIGEN)}, []
        for t in leer_jsonl(ES):
            if t["id"] in en and t["sha256_en"] == sha256_texto(en[t["id"]]):
                t["es"] = recuperar_huecos(en[t["id"]], t["es"])
                r.append({**t, "problemas": controles(en[t["id"]], t["es"])})
        guardar_jsonl(ES, r)
    if a.orden == "extraer":
        r = extraer()
        guardar_jsonl(ORIGEN, r)
        print(f"{len(r)} frases copiadas en {ORIGEN}")
    elif a.orden == "traducir":
        traducir(a.modelo, a.hilos, a.solo, a.segundos)
    f = Frases()
    if a.orden == "hoja":
        for k, x in sorted(f.todas.items()):
            if x["traduccion"]:
                print(f"## {k}\n\n{x['texto']}\n\n> {x['es']}\n")
        return 0
    if a.orden in ("aprobar", "descartar"):
        ids = a.solo or ([k for k, x in f.todas.items() if x["traduccion"]] if a.orden == "aprobar" else [])
        if not a.quien or not ids or a.orden == "descartar" and not a.motivo or set(ids) - set(f.todas):
            p.error("falta --quien, --motivo o las frases, o alguna no está lista")
        dec = leer_json(DECISIONES) if DECISIONES.exists() else {}
        for k in ids:
            d, h = dec.setdefault(k, {"textos_descartados": []}), sha256_texto(f[k]["es"])
            d |= {"quien": a.quien, "fecha": time.strftime("%Y-%m-%d", time.gmtime()), "motivo": a.motivo or ""}
            if a.orden == "aprobar":
                d |= {"decision": "aprobada", "sha256_es": h}
            else:
                d |= {"decision": "descartada", "textos_descartados": sorted({*d["textos_descartados"], h})}
        guardar_json(DECISIONES, dec)
        print(f"{len(ids)} frases anotadas en {DECISIONES}")
        return 0
    print(f"{len(f.todas)} frases listas, {len(f.fuera)} fuera")
    for k, v in f.fuera.items():
        print("  fuera", k, "·", v)
    return 0


if __name__ == "__main__":
    sys.exit(main())
