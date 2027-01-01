"""El gimnasio: ejercicios para que practique un modelo grande, hechos con Reasoning Gym, y el corrector que les pone nota.

  python -m banco.gimnasio fabricar practica|calibrar|calibrar2|calibrar3|control --semilla N [--n N] [--tareas tareas.json] --salida F.jsonl
  python -m banco.gimnasio elegir RESPUESTAS.jsonl CALIBRAR.jsonl [RESPUESTAS2.jsonl CALIBRAR2.jsonl] [--repaso tareas-de-antes.json] --salida tareas.json
  python -m banco.gimnasio ver [tarea] [nivel]                         enseña ejemplos por pantalla

Los enunciados y las instrucciones son, letra por letra, los de la biblioteca pública reasoning-gym 0.1.25 (Apache-2.0). Aquí solo se eligen
tareas y niveles. Se han dejado fuera las tareas cuyo texto escribió en parte un modelo de IA, según el historial público (FUERA).

Las respuestas llegan de ordenadores ajenos: nunca se ejecuta nada de lo que traen. La biblioteca usa eval y sympy en algunos correctores;
esas comprobaciones están escritas aparte (PROPIOS), y delante de todas hay un filtro de letras y de tamaño (FORMAS). Una respuesta vale si
la nota de la biblioteca es 1,0. Donde esto y la biblioteca no coinciden, aquí se es más estricto, nunca menos:
- en puzzle24 hay que usar justo los números dados y que dé 24 exacto: la biblioteca no mira cuáles son y quita los decimales;
- no valen potencias ni factoriales en las cuentas, ni «nan» en complex_arithmetic, que allí saca un 1,0.
"""

from __future__ import annotations

import argparse
import contextlib
import functools
import io
import json
import re
import sys
import types
from collections import Counter, defaultdict
from concurrent.futures import ProcessPoolExecutor
from decimal import Context, Decimal, localcontext
from fractions import Fraction
from importlib import metadata
from pathlib import Path
from random import Random

try:
    import pycosat  # noqa: F401
except ImportError:  # habría que compilarlo, y solo lo usan las cebras, que aquí no están
    sys.modules["pycosat"] = types.ModuleType("pycosat")
import reasoning_gym
from reasoning_gym.factory import DATASETS
from reasoning_gym.games import puzzle24
from reasoning_gym.utils import SYSTEM_PROMPTS, extract_answer

from comun.aleatorio import semilla
from comun.correctores import Nota
from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, linea_json, sha256_fichero, sha256_texto

VERSION = "0.1.25"
if metadata.version("reasoning-gym") != VERSION:  # con otra saldrían otros ejercicios
    raise ImportError(f"hace falta reasoning-gym=={VERSION}, y aquí está la {metadata.version('reasoning-gym')}")
SISTEMA = SYSTEM_PROMPTS["default"]

# --- Las tareas y sus tres niveles: fácil, medio y difícil, con los parámetros que tiene cada una en la biblioteca ---


def _entre(nombre: str, *pares) -> tuple[dict, ...]:
    return tuple({f"min_{nombre}": a, f"max_{nombre}": b} for a, b in pares)


def _lados(*pares, **mas) -> tuple[dict, ...]:
    return tuple({"min_rows": a, "max_rows": b, "min_cols": a, "max_cols": b, **{k: v[i] for k, v in mas.items()}} for i, (a, b) in enumerate(pares))


def _polinomios(terminos, valores, grado, cuantos) -> dict:
    return dict(zip(("min_terms", "max_terms", "min_value", "max_value", "min_degree", "max_degree", "min_polynomials", "max_polynomials"), (*terminos, *valores, 0, grado, cuantos, cuantos)))


_POCO_RECORTE = dict(w_crop=-1, w_zero_divisible=-1, w_remove_every_nth_row=0, w_remove_every_nth_col=0)  # si no, la tabla acaba casi siempre en una casilla o en ceros
NIVELES = {
    "cuentas": {
        "bitwise_arithmetic": tuple({"difficulty": d} for d in (1, 2, 3)),
        "decimal_arithmetic": tuple(dict(min_num_decimal_places=d, max_num_decimal_places=d, min_terms=a, max_terms=b) for d, a, b in ((2, 3, 3), (3, 4, 5), (4, 6, 7))),
        "complex_arithmetic": tuple(dict(min_real=-r, max_real=r, min_imag=-r, max_imag=r, operations_weights=[0.0, 0.0, 0.5, 0.5]) for r in (100, 1000, 10000)),
        "polynomial_multiplication": (_polinomios((4, 5), (1, 100), 4, 2), _polinomios((3, 4), (1, 100), 3, 3), _polinomios((4, 5), (10, 1000), 4, 3)),
        "count_bits": _entre("n", (10**5, 10**6), (10**8, 10**9), (10**12, 10**14)),
        "count_primes": _entre("n", (1, 300), (1, 1000), (1, 3000)),
    },
    "textos": {
        "string_manipulation": tuple(dict(min_string_length=a, max_string_length=b, min_num_rules=c, max_num_rules=d) for a, b, c, d in ((5, 10, 3, 5), (10, 20, 6, 9), (20, 40, 10, 14))),
        "string_insertion": _entre("string_length", (60, 100), (150, 200), (300, 400)),
        "string_synthesis": _entre("initial_blocks", (5, 25), (50, 150), (200, 500)),
        "string_splitting": _entre("initial_machines", (5, 25), (40, 100), (100, 200)),
        "palindrome_generation": _entre("length", (12, 20), (25, 40), (45, 70)),
        "binary_alternation": _entre("n", (12, 20), (25, 45), (50, 90)),
    },
    "tablas": {
        "spiral_matrix": _entre("n", (5, 6), (8, 9), (11, 13)),
        "manipulate_matrix": tuple(x | dict(min_transforms=a, max_transforms=b) | _POCO_RECORTE for x, (a, b) in zip(_lados((3, 5), (5, 7), (7, 9)), ((2, 4), (4, 6), (7, 9)))),
        "game_of_life": tuple(dict(grid_size_x=n, grid_size_y=n, filled_cells=c, filled_cells_weights=round(c / n**2, 2), simulation_steps=1) for n, c in ((5, 6), (6, 12), (8, 24))),
        "pool_matrix": _lados((4, 6), (7, 9), (11, 13), min_pool_size=(2, 2, 2), max_pool_size=(2, 3, 4)),
    },
    "mapas": {
        "shortest_path": _lados((4, 5), (6, 7), (8, 10), p_blocked=(0.3, 0.3, 0.3)),
        "largest_island": _lados((5, 7), (9, 11), (13, 15), min_num_islands=(3, 5, 9), max_num_islands=(5, 9, 14), min_island_size=(3, 4, 5), max_island_size=(8, 12, 18)),
        "rotten_oranges": tuple(x | {"p_oranges": 0.9} for x in _entre("n", (5, 6), (8, 9), (11, 13))),
    },
    "lógica": {
        "knights_knaves": tuple(dict(n_people=n, depth_constraint=d, width_constraint=w) for n, d, w in ((3, 2, 2), (4, 2, 3), (5, 3, 3))),
        "circuit_logic": tuple(dict(min_terms=a, max_terms=b, min_inputs=c, max_inputs=d) for a, b, c, d in ((3, 4, 2, 3), (5, 6, 3, 4), (7, 9, 3, 4))),
        "cryptarithm": _entre("words", (2, 2), (3, 3), (4, 5)),
        "puzzle24": _entre("value", (1, 8), (1, 10), (3, 10)),
        "futoshiki": tuple(dict(min_board_size=n, max_board_size=n, min_difficulty=1, max_difficulty=d) for n, d in ((4, 1), (5, 1), (6, 2))),
    },
}
RESERVADAS = {  # nunca se practican: solo salen en el examen
    "calendar_arithmetic": (dict(tasks=["weekday_offset", "count_days"], offset_upper_bound=60),
                            dict(tasks=["weekday_of_date", "weekday_offset", "count_days", "count_business_days", "weekday_of_date_from_first_date", "recurring_event_day"], offset_upper_bound=200),
                            dict(tasks=["weekday_of_date", "count_business_days", "weekday_of_date_from_first_date", "recurring_event_day"], offset_upper_bound=365)),
    "n_queens": tuple(dict(n=n, min_remove=a, max_remove=b) for n, a, b in ((5, 2, 4), (6, 3, 5), (8, 3, 6))),
    "jugs": tuple(dict(num_jugs=3, difficulty=d) for d in (3, 5, 8)),
    "quantum_lock": tuple({"difficulty": d} for d in (3, 6, 10)),
    "self_reference": tuple({"difficulty": d} for d in (1, 5, 10)),
    "word_ladder": _entre("word_length", (3, 3), (4, 4), (5, 5)),
    "graph_color": tuple(dict(min_num_vertices=a, max_num_vertices=b, num_colors=3, edge_probability=p) for a, b, p in ((8, 10, 0.25), (12, 14, 0.2), (17, 20, 0.15))),
    "course_schedule": tuple(dict(min_num_courses=a, max_num_courses=b, min_num_prerequisites=c, max_num_prerequisites=d, min_cycle_length=e, max_cycle_length=f)
                             for a, b, c, d, e, f in ((8, 12, 1, 2, 3, 5), (18, 24, 1, 3, 4, 6), (30, 40, 2, 3, 5, 8))),
    "rectangle_count": tuple(dict(max_rectangles=m, width=w, height=h) for m, w, h in ((4, 20, 15), (7, 30, 20), (11, 40, 30))),
    "bf": tuple({"difficulty": d} for d in (1, 2, 2)),  # el 3 no: uno de cada cien programas no acaba nunca, porque sus casillas dan la vuelta al pasar de 255
    "dice": tuple(dict(num_dice=n, max_dice_size=c) for n, c in ((2, 10), (3, 8), (4, 8))),
    "group_anagrams": tuple(dict(min_anagram_groups=a, max_anagram_groups=b, min_words_per_group=2, max_words_per_group=4) for a, b in ((4, 6), (8, 12), (16, 22))),
}
# La segunda ronda de calibrar, hecha después de leer las 1.152 respuestas de la primera. El modelo escribe unas 1.500 fichas y, si le caben, casi siempre acierta: fallaba por
# quedarse sin sitio. Aquí se buscan niveles donde se equivoque sin alargarse: pocas cuentas con más cifras, muchos pasos cortos y tareas que contesta casi de memoria.
# Van del 4 en adelante; el 1, el 2 y el 3 no cambian nunca de significado.
SEGUNDA = {
    "cuentas": {
        "decimal_arithmetic": tuple(dict(min_num_decimal_places=d, max_num_decimal_places=d, min_terms=n, max_terms=n) for d, n in ((3, 2), (3, 3), (2, 4))),
        "complex_arithmetic": tuple(dict(min_real=-r, max_real=r, min_imag=-r, max_imag=r, operations_weights=[0.0, 0.0, 1.0, 0.0]) for r in (10000, 30000, 100000)),  # solo multiplicar: dividir se corta
        "polynomial_multiplication": (_polinomios((2, 2), (1000, 20000), 3, 2), _polinomios((3, 3), (100, 5000), 3, 2), _polinomios((2, 2), (10000, 99999), 3, 2)),
        "power_function": tuple(dict(min_base=-b, max_base=b, min_exponent=c, max_exponent=d) for b, c, d in ((100, 3, 4), (1000, 5, 6))),
    },
    "textos": {
        "string_manipulation": tuple(dict(min_string_length=a, max_string_length=b, min_num_rules=c, max_num_rules=d) for a, b, c, d in ((5, 8, 5, 7), (5, 6, 6, 8), (6, 10, 5, 6))),
        "palindrome_generation": _entre("length", (7, 9), (9, 11), (11, 13)),
        "figlet_font": _entre("word_len", (3, 4), (5, 6)),
    },
    "tablas": {
        "spiral_matrix": _entre("n", (3, 3), (4, 4), (3, 4)),
        "manipulate_matrix": tuple(x | dict(min_transforms=a, max_transforms=b) | _POCO_RECORTE for x, (a, b) in zip(_lados((3, 4), (4, 5)), ((3, 4), (2, 3)))),
        "pool_matrix": _lados((3, 5), min_pool_size=(2,), max_pool_size=(3,)),
        "rotate_matrix": tuple(dict(min_n=a, max_n=b, min_rotations=1, max_rotations=r) for a, b, r in ((4, 5, 1), (6, 8, 3))),
    },
    "mapas": {
        "path_star": tuple(dict(degree=d, node_range=1000, min_path_length=a, max_path_length=b) for d, a, b in ((3, 3, 4), (4, 5, 6), (5, 7, 8), (8, 5, 6))),
        "binary_matrix": tuple(dict(min_n=n, max_n=n, p_zero=0.2) for n in (4, 5)),
    },
    "lógica": {
        "ab": tuple({"length": n} for n in (6, 8, 10)),
        "mahjong_puzzle": _entre("num_rounds", (4, 6), (9, 11), (14, 16)),
        "tsumego": tuple(dict(min_board_size=a, max_board_size=b, max_stones=m) for a, b, m in ((5, 6, 10), (7, 9, 15))),
    },
}
CALIBRAR2 = {t: list(range(4, 4 + len(ns))) for ts in SEGUNDA.values() for t, ns in ts.items()}  # 41 parejas
# La tercera ronda, para la IA con la que se abre la red (la de 4 bits más red-grande-1), que ya acierta casi todo lo que se practicaba. Van del 7 en adelante. Se fueron añadiendo el
# 31-12-2026 según salía la medida, buscando que se equivoque sin quedarse sin sitio; los que sobran siguen aquí porque los números no se reutilizan. Lo que contestó a cada uno, y con cuáles
# se quedó la red, está en datos/grande/elegidas-red.json; las mismas preguntas salen con «fabricar calibrar3 --semilla 1 --como» ese fichero.
TERCERA = {
    "cuentas": {
        "complex_arithmetic": tuple(dict(min_real=-r, max_real=r, min_imag=-r, max_imag=r, operations_weights=[0.0, 0.0, 1.0 - d, d]) for r, d in ((300000, 0.0), (1000000, 0.0), (3000, 1.0), (10000, 1.0), (30000, 1.0), (200000, 0.0))),
        "decimal_arithmetic": tuple(dict(min_num_decimal_places=d, max_num_decimal_places=d, min_terms=n, max_terms=n) for d, n in ((3, 4), (3, 5), (4, 3), (4, 4), (2, 6), (5, 3), (6, 3), (5, 4), (4, 5), (4, 6), (5, 5), (3, 7))),
        "polynomial_multiplication": (_polinomios((2, 2), (100000, 999999), 3, 2), _polinomios((3, 3), (1000, 9999), 3, 2), _polinomios((2, 2), (100, 999), 3, 3), _polinomios((2, 2), (10, 99), 3, 4),
                                      _polinomios((3, 3), (10000, 99999), 3, 2), _polinomios((2, 2), (50000, 500000), 3, 2), _polinomios((2, 3), (10000, 99999), 3, 2)),
        "power_function": tuple(dict(min_base=-1000, max_base=1000, min_exponent=c, max_exponent=d) for c, d in ((8, 12), (15, 20), (25, 35), (45, 60), (70, 99), (60, 72), (80, 99))),
        "count_bits": _entre("n", (10**3, 10**4), (10**4, 10**5)),
        "count_primes": _entre("n", (1, 100), (1, 600)),
    },
    "textos": {
        "string_manipulation": tuple(dict(min_string_length=a, max_string_length=b, min_num_rules=c, max_num_rules=d) for a, b, c, d in ((8, 12, 7, 9), (10, 15, 5, 8), (15, 20, 5, 7), (6, 10, 9, 12), (10, 14, 9, 12), (8, 12, 9, 12), (12, 16, 6, 8), (10, 14, 7, 9), (10, 15, 6, 8), (6, 10, 10, 13), (10, 15, 6, 7))),
        "palindrome_generation": _entre("length", (13, 15), (15, 18), (18, 22)),
        "string_insertion": _entre("string_length", (5, 8), (8, 12), (12, 18)),
        "string_splitting": _entre("initial_machines", (0, 3), (2, 6)),
        "binary_alternation": _entre("n", (6, 10), (9, 13)),
    },
    "tablas": {
        "spiral_matrix": _entre("n", (7, 7), (10, 10), (8, 8), (6, 6), (6, 7)),
        "manipulate_matrix": tuple(x | dict(min_transforms=a, max_transforms=b) | _POCO_RECORTE for x, (a, b) in zip(_lados((3, 4), (4, 5), (5, 6), (3, 3), (4, 4), (3, 3), (3, 4)), ((5, 6), (4, 5), (2, 3), (6, 8), (3, 4), (9, 10), (4, 5)))),
        "game_of_life": tuple(dict(grid_size_x=x, grid_size_y=y, filled_cells=c, filled_cells_weights=round(c / (x * y), 2), simulation_steps=p) for x, y, c, p in ((4, 4, 6, 1), (3, 3, 4, 2))),
        "pool_matrix": _lados((8, 10), (9, 12), (10, 14), min_pool_size=(4, 3, 5), max_pool_size=(5, 3, 6)),
        "rotate_matrix": tuple(dict(min_n=a, max_n=b, min_rotations=1, max_rotations=r) for a, b, r in ((8, 9, 5), (10, 11, 5), (12, 13, 5), (8, 8, 5), (7, 7, 5))),
    },
    "mapas": {
        "binary_matrix": tuple(dict(min_n=n, max_n=n, p_zero=p) for n, p in ((3, 0.2), (4, 0.4), (5, 0.5))),
        "largest_island": _lados((4, 5), min_num_islands=(2,), max_num_islands=(4,), min_island_size=(2,), max_island_size=(6,)),
        "rotten_oranges": tuple(x | {"p_oranges": 0.9} for x in _entre("n", (3, 4), (4, 5))),
    },
    "lógica": {
        "ab": tuple({"length": n} for n in (4, 5)),
        "mahjong_puzzle": _entre("num_rounds", (6, 8)),
        "puzzle24": _entre("value", (6, 10)),
        "futoshiki": (dict(min_board_size=4, max_board_size=4, min_difficulty=0, max_difficulty=0),),
    },
}
CALIBRAR3 = {t: list(range(7, 7 + len(ns))) for ts in TERCERA.values() for t, ns in ts.items()}
GRUPO = {t: g for r in (NIVELES, SEGUNDA, TERCERA) for g, ts in r.items() for t in ts} | dict.fromkeys(RESERVADAS, "reservadas")
CANDIDATAS = tuple(t for ts in NIVELES.values() for t in ts)  # las de la primera ronda
AJUSTES: dict[str, dict[int, dict]] = {t: {} for t in (*CANDIDATAS, *CALIBRAR2, *RESERVADAS)}  # {tarea: {nivel: parámetros}}
for _desde, _ts in ((1, RESERVADAS), *((1, x) for x in NIVELES.values()), *((4, x) for x in SEGUNDA.values()), *((7, x) for x in TERCERA.values())):
    for _t, _ns in _ts.items():
        AJUSTES[_t] |= dict(enumerate(_ns, _desde))
# Entraron en la primera ronda y no se pueden practicar. Sus niveles siguen aquí para que calibrar.jsonl se pueda repetir.
VETADAS = {"shortest_path": "la última frase de su instrucción sale de un cambio firmado también por Claude (49b1dbb)",
           "circuit_logic": "la etiqueta «>o: Negate» de su enunciado sale de un cambio firmado «(aider)» (63bd662a)",
           "knights_knaves": "la frase «Format your answer like» entró en un cambio firmado también por «(aider)» (5f010496), y no se puede saber quién la escribió",
           "figlet_font": "elige el tipo de letra por el orden en que salen del disco: en cada ordenador saca otros ejercicios, y nadie podría comprobar la carrera (visto el 31-12-2026, en máquinas de verdad)"}
# Estaban en el plan y salen por su origen. «(aider)» es la firma que deja un asistente que escribe con un modelo de IA; no dice con cuál.
FUERA = {
    "base_conversion": "la frase de las cifras a-z y «convert the … number … to …» vienen de cambios firmados «(aider)» (2226b164, 64de76a4)",
    "letter_counting": "la pregunta entera la escribió un cambio firmado «(aider)» (dd6fc968)",
    "word_sorting": "la última frase de la instrucción viene de un cambio firmado «(aider)» (f91417aa)",
    "caesar_cipher": "«Decrypt this Caesar cipher text» viene de un cambio firmado «(aider)» (b3258f03)",
    "countdown": "sus tres plantillas vienen, con retoques, de un cambio firmado «(aider)» (61b637bc)",
    "mini_sudoku": "«Solve this 4x4 Mini Sudoku puzzle» viene de un cambio firmado «(aider)» (87705742)",
    "propositional_logic": "la pregunta final viene de un cambio firmado «(aider)» (fa687607)",
    "zebra_puzzles": "sus listas de oficios, coches y gustos llevan escrito «ChatGPT generated» (logic_puzzle/literals.py)",
    "gsm_symbolic": "prohibida en el plan", "codeio": "prohibida en el plan",
}
SUSTITUTAS = ("count_primes", "string_splitting", "palindrome_generation", "binary_alternation", "puzzle24", "futoshiki", "dice", "group_anagrams")  # no estaban en el plan


# --- Qué se practica y qué queda para examinar ---

PARTES = {"practica": range(12), "calibrar": range(12), "calibrar2": range(12), "calibrar3": range(12), "control": range(12, 13), "examen": range(13, 16), "reservadas": range(16)}  # las reservadas valen todas: nunca se practican
AGOTADO = 400  # intentos seguidos sin nada nuevo para dar un nivel por agotado: con uno de cada 16 que vale, por azar no pasa


def hueco(enunciado: str) -> int:
    """De 0 a 15, según el sha256 del enunciado: para siempre y sin comparar ficheros. Hasta el 11 se practica (tres cuartos); el 12 es del control y del 13 al 15, del examen."""
    return int(sha256_texto(enunciado)[:8], 16) % 16


def apartado(enunciado: str) -> bool:
    """¿Es del cuarto que nunca se practica?"""
    return hueco(enunciado) >= 12


# --- Fabricar ---

# De los metadatos de la biblioteca, solo lo que mira su corrector.
GUARDAR = {"decimal_arithmetic": ("difficulty",), "complex_arithmetic": ("result",), "shortest_path": ("matrix",), "cryptarithm": ("words_letters", "result_letters", "allow_leading_zero"),
           "palindrome_generation": ("letters",), "puzzle24": ("numbers",), "futoshiki": ("solution",), "calendar_arithmetic": ("task",), "n_queens": ("puzzle",), "jugs": ("puzzle",),
           "quantum_lock": ("target_value", "buttons", "initial_state", "initial_value"), "word_ladder": ("start_word", "end_word"), "graph_color": ("puzzle",), "group_anagrams": ("solution",)}


@functools.cache
def _juego(tipo: str, nivel: int):
    """El generador de la biblioteca. Su ejercicio número i depende solo de i."""
    d = reasoning_gym.create_dataset(tipo, seed=0, size=1, **AJUSTES[tipo][nivel])
    # Estos dos recorren un conjunto sin orden, y en cada proceso saldría otro ejercicio.
    if tipo == "polynomial_multiplication":
        d._get_monomials = lambda azar, f=d._get_monomials: sorted(f(azar), key=str)
    if tipo == "word_ladder":
        d._get_neighbors = lambda palabra, todas, f=d._get_neighbors: sorted(f(palabra, todas))
    if tipo == "string_manipulation":
        d._get_all_transforms = lambda texto, reglas: _pasos_del_texto(d, texto, reglas)
    return d


def _pasos_del_texto(d, texto: str, reglas) -> list[str]:
    """Lo mismo que hace la biblioteca, pero con final: algunas reglas alargan el texto para siempre, y quien fabricara ese ejercicio no acabaría nunca. Se cuenta en pasos y no en segundos, para que en todos los ordenadores salgan los mismos ejercicios."""
    pasos = [texto]
    while len(pasos) <= 1000:
        nuevo, regla = d._apply_rule(pasos[-1], reglas)
        if regla == 0 or nuevo in pasos:
            return pasos
        pasos.append(nuevo)
    raise RuntimeError("las reglas no acaban nunca")


def _previa_24(n: int, a: int, b: int) -> str:
    """El enunciado que dará puzzle24, con sus mismas tiradas pero sin sympy: 30 veces más rápido. Solo sirve para saltarse los que caen en otro hueco."""
    azar, v = Random(n), 0
    while v != 24:
        ns = [azar.randint(a, b) for _ in range(4)]
        v = ns[0]
        for i in range(1, 4):
            s = azar.choice("+-*/")
            if s == "/":
                quedan = ns[i:]
                azar.shuffle(quedan)
                d = next((x for x in quedan if v % x == 0), None)
                if d:
                    ns[i] = d
                    v //= d
                else:  # nada divide exacto: la biblioteca resta
                    v -= ns[i]
            else:
                v = v + ns[i] if s == "+" else v - ns[i] if s == "-" else v * ns[i]
    return puzzle24.QUESTION_TEMPLATE.format(numbers=", ".join(map(str, ns)), operators="+, -, *, /")


def hacer(tipo: str, nivel: int, n: int) -> dict | None:
    """El ejercicio número n de la biblioteca con nuestro formato, tal como sale. None si la biblioteca no lo sabe hacer."""
    juego = _juego(tipo, nivel)
    juego.size = 1 << 32  # alguna tarea lo recorta si un día no encuentra solución
    try:
        with localcontext(), contextlib.redirect_stdout(io.StringIO()):  # la biblioteca cambia la precisión de todo el programa y escribe puntos por pantalla
            x = juego[n]
    except (ArithmeticError, ValueError, RuntimeError, LookupError, TypeError):
        return None
    m = x["metadata"]
    e = {"id": "rg1-" + sha256_texto(linea_json([tipo, x["question"]]))[:20], "tipo": tipo, "nivel": nivel, "grupo": GRUPO[tipo], "idioma": "en", "sistema": SISTEMA, "enunciado": x["question"],
         "corrector": "gimnasio/1", "entrada": {"answer": json.dumps(m["possible_answer"]) if tipo == "graph_color" else x["answer"], "metadata": {k: m[k] for k in GUARDAR.get(tipo, ())}},
         "procedencia": {"fuente": f"reasoning-gym {VERSION}", "tarea": tipo, "licencia": "Apache-2.0", "semilla": n, "sistema": "reasoning_gym SYSTEM_PROMPTS default"}}
    if tipo in RESERVADAS or apartado(e["enunciado"]):
        e["nunca_entrenar"] = True
    return json.loads(linea_json(e))  # como quedará en el fichero: listas y no tuplas


def fabricar(tipo: str, nivel: int, etiqueta: str, i: int, huecos=range(16)) -> dict | None:
    """El ejercicio número i de una tarea y un nivel. None si no sale, si cae en otro hueco o si ni la solución de la biblioteca saca nota (por ejemplo, un texto que acaba vacío)."""
    n = int.from_bytes(semilla("gimnasio/1", etiqueta, tipo, nivel, i)[:4], "big")
    if tipo == "puzzle24" and hueco(_previa_24(n, *AJUSTES[tipo][nivel].values())) not in huecos:
        return None
    e = hacer(tipo, nivel, n)
    return e if e and hueco(e["enunciado"]) in huecos and corregir(e, canonica(e)).estricta else None


def por_igual(claves, total: int) -> dict:
    """Reparte a partes iguales; los que sobran, a los primeros."""
    claves = list(claves)
    return {c: total // len(claves) + (i < total % len(claves)) for i, c in enumerate(claves)}


TOPE = 600  # segundos de procesador para fabricar una lista entera. Lo normal son uno o dos minutos
_va = ""  # lo que está fabricando este proceso


class NoAcaba(Exception):
    """Una lista que no se acaba de fabricar: con esas semillas, alguna tarea no termina nunca."""


class _Basta(BaseException):
    """Se acabó el tiempo. No es una Exception para que no se la quede la biblioteca, que a veces lo intenta otra vez pase lo que pase."""


def con_tope(segundos: int) -> None:
    """Desde aquí, este proceso y cada uno de los que lance tienen esos segundos. Son de procesador y no de reloj, para que un ordenador cargado no dé por mala una lista buena. En Windows no lo hay: lo corta quien lo lanza."""
    try:
        import resource
        import signal
    except ImportError:
        return

    def basta(*_):
        raise _Basta
    signal.signal(signal.SIGXCPU, basta)
    resource.setrlimit(resource.RLIMIT_CPU, (segundos, segundos + 60))


def _grupo(procesos: int) -> ProcessPoolExecutor:
    """Los procesos entre los que se reparte. En Linux se van con quien los lanza, lo pare quien lo pare: los que estuvieran esperando a que les tocara algo se quedarían así para siempre, y cada uno ocupa unos 95 MB."""
    from comun.servidor import _morir_con_el_padre
    return ProcessPoolExecutor(procesos, initializer=_morir_con_el_padre)


def _de_una(a) -> list[dict]:
    try:
        return _las_de(a)
    except _Basta:
        raise NoAcaba(f"los ejercicios no se acaban de fabricar: iba por {_va}") from None


def _las_de(a) -> list[dict]:
    """Los ejercicios distintos de una tarea, por igual entre sus niveles. Si un nivel se agota, siguen los demás; si se agotan todos, salen menos."""
    global _va
    tipo, niveles, cuantos, etiqueta, huecos = a
    r, vistos, van, vivos = [], set(), Counter(), list(niveles)
    while vivos and len(r) < cuantos:
        for n, k in por_igual(vivos, cuantos - len(r)).items():
            seguidos = 0
            while k and seguidos < AGOTADO:
                _va = f"{tipo}, nivel {n}, el {van[n]}"
                e = fabricar(tipo, n, etiqueta, van[n], huecos)
                van[n] += 1
                seguidos += 1
                if e and e["enunciado"] not in vistos:
                    vistos.add(e["enunciado"])
                    r.append(e)
                    k, seguidos = k - 1, 0
            if k:
                vivos.remove(n)
    return r


def pedir(tareas: dict[str, list[int]], total: int, etiqueta: str, parte: str, procesos=2) -> list[dict]:
    """total ejercicios distintos: lo mismo de cada tarea y, dentro de ella, de cada nivel. Lo que una tarea no pueda dar se reparte entre las demás."""
    hechos, topes, huecos = {}, {}, PARTES[parte]
    while True:
        libres = sorted((t for t in tareas if t not in topes), key=lambda t: semilla("gimnasio/orden/1", etiqueta, t))
        if not libres:
            raise RuntimeError(f"no hay {total} ejercicios distintos: como mucho, {sum(topes.values())}")
        toca = {t: n for t, n in por_igual(libres, total - sum(topes.values())).items() if len(hechos.get(t, ())) != n}
        pedidos = [(t, sorted(tareas[t]), n, etiqueta, huecos) for t, n in toca.items()]
        if procesos > 1 and len(pedidos) > 1:
            with _grupo(procesos) as g:
                salen = list(g.map(_de_una, pedidos))
        else:
            salen = list(map(_de_una, pedidos))
        hechos |= dict(zip(toca, salen))
        if not (cortas := {t: len(x) for (t, n), x in zip(toca.items(), salen) if len(x) < n}):
            return sorted((e for x in hechos.values() for e in x), key=lambda e: semilla("gimnasio/mezcla/1", etiqueta, e["enunciado"]))
        topes |= cortas


def segunda_ronda(etiqueta: str, cada=24, procesos=2) -> list[dict]:
    """Las preguntas de la segunda ronda: las mismas de cada pareja tarea-nivel."""
    with _grupo(procesos) as g:
        salen = g.map(_de_una, [(t, ns, cada * len(ns), etiqueta, PARTES["calibrar2"]) for t, ns in CALIBRAR2.items()])
        return sorted((e for x in salen for e in x), key=lambda e: semilla("gimnasio/mezcla/1", etiqueta, e["enunciado"]))


def tercera_ronda(etiqueta: str, cuantas=None, procesos=2) -> list[dict]:
    """Las de la tercera. `cuantas`: {tarea: {nivel: número}}; si no se dice, 24 de cada nivel nuevo. Son las primeras de cada pareja y no dependen de las demás: pedir más no cambia las ya contestadas."""
    pedidos = [(t, [n], k, etiqueta, PARTES["calibrar3"]) for t, ns in (cuantas or {t: dict.fromkeys(ns, 24) for t, ns in CALIBRAR3.items()}).items() for n, k in ns.items()]
    with _grupo(procesos) as g:
        return sorted((e for x in g.map(_de_una, pedidos) for e in x), key=lambda e: semilla("gimnasio/mezcla/1", etiqueta, e["enunciado"]))


# --- Corregir sin ejecutar nada ---

MAX_LETRAS, MAX_TEXTO = 12000, 65536
_RARAS = re.compile(r"<\|\w{1,40}\|>|</?(?:think|tool_call|tool_response|tts_\w{1,20})>|[\x00-\x08\x0b\x0c\x0e-\x1f\x7f\ufffd]")
_f = functools.partial(re.compile, flags=re.ASCII)
_LIBRE = re.compile(r"[^\x00]{1,4000}")
# Qué letras y cuántas puede llevar la respuesta de cada tarea. Se leen de una pasada: no hay forma de atascarlos.
FORMAS = defaultdict(lambda: _LIBRE, {
    "bitwise_arithmetic": _f(r"[-+]?(?:0[xX][0-9a-fA-F]{1,60}|\d{1,60})"), "decimal_arithmetic": _f(r"[-+]?(?:\d{1,40}(?:\.\d{0,40})?|\.\d{1,40})(?:[eE][-+]?\d{1,2})?"),
    "complex_arithmetic": _f(r"[-+0-9.iIjJ ()]{1,80}"), "polynomial_multiplication": _f(r"[-+*0-9xyz ()]{1,2000}"), "string_insertion": _f(r"[A-E]{1,2000}"), "spiral_matrix": _f(r"[0-9 ]{1,2000}"),
    "game_of_life": _f(r"[0-9,\[\]\s]{1,2000}"), "pool_matrix": _f(r"[-+0-9.\s]{1,3000}"), "shortest_path": _f(r"[a-z\s]{1,1500}"), "knights_knaves": re.compile(r"[^\x00]{1,1500}"),
    "cryptarithm": _f(r"[A-Z0-9=,\s]{1,200}"), "palindrome_generation": _f(r"[A-Za-z\s]{1,300}"), "puzzle24": _f(r"[-+*/() 0-9]{1,100}"), "calendar_arithmetic": _f(r"[-+A-Za-z0-9\s]{1,30}"),
    "n_queens": _f(r"[Q_ \n]{1,400}"), "jugs": _f(r"[a-zA-Z\-> \",\[\]\n]{1,2000}"), "quantum_lock": re.compile(r"[^\x00]{1,400}"), "word_ladder": _f(r"[A-Za-z,\s]{1,600}"),
    "power_function": _f(r"[-+]?(?:\d{1,40}(?:\.\d{0,40})?|\.\d{1,40})(?:[eE][-+]?\d{1,3})?"), "binary_matrix": _f(r"[0-9 \n]{1,1000}"), "path_star": _f(r"[0-9\s]{1,1000}"), "tsumego": re.compile(r"[^\x00]{1,40}"),
    "graph_color": _f(r"[0-9{}:\",\s]{1,1000}"), "rectangle_count": _f(r"[-+]?\d{1,6}"), "group_anagrams": _f(r"[a-z\[\]\",\s]{1,4000}")})


def _entero(f: str) -> int:
    if len(f) > 1 and f[0] == "0":
        raise ValueError("ceros delante")  # la biblioteca tampoco los admite
    return int(f)


def _polinomio(t: str) -> dict:
    """3*x**2 - x + 1 → {(2, 0, 0): 3, (1, 0, 0): -1, (0, 0, 0): 1}. Sumas de productos de números y potencias; los paréntesis, solo si encierran todo."""
    f = re.findall(r"\*\*|[-+*()]|\d{1,60}|[xyz]", t)
    while f[0] == "(" and f[-1] == ")" and not {"(", ")"} & set(f[1:-1]):
        f = f[1:-1]
    r, i = Counter(), 0
    while i < len(f) or not i:
        if i and f[i] not in ("+", "-"):
            raise ValueError("falta un signo")
        c, grado = 1, Counter()
        while True:  # los factores de un término
            while f[i] in ("+", "-"):
                c, i = -c if f[i] == "-" else c, i + 1
            if f[i].isdigit():
                c *= _entero(f[i])
            elif f[i] not in ("x", "y", "z"):
                raise ValueError("falta un número o una letra")
            elif f[i + 1:i + 2] == ["**"]:
                if len(f[i + 2]) > 2:
                    raise ValueError("exponente enorme")
                grado[f[i]] += _entero(f[i + 2])
                i += 2
            else:
                grado[f[i]] += 1
            i += 1
            if f[i:i + 1] != ["*"]:
                break
            i += 1
        r[tuple(grado[v] for v in "xyz")] += c
    return {g: c for g, c in r.items() if c}


def _cuenta(t: str) -> tuple[Fraction, list[int]]:
    """El valor exacto de una cuenta con + - * / y paréntesis, y los números que usa. Con pilas: ni eval ni llamadas anidadas."""
    peso, valores, signos, usados, antes = {"(": 0, "+": 1, "-": 1, "*": 2, "/": 2, "menos": 3}, [], [], [], "("

    def aplica():
        s, b = signos.pop(), valores.pop()
        if s == "(":
            raise ValueError("un paréntesis sin cerrar")
        if s == "menos":
            valores.append(-b)
        else:
            a = valores.pop()
            valores.append(a + b if s == "+" else a - b if s == "-" else a * b if s == "*" else a / b)

    for f in re.findall(r"\d+|[-+*/()]", t):
        espera = antes in ("(", "+", "-", "*", "/")  # toca un número o un paréntesis; aquí un signo es el del número
        if f.isdigit() or f == "(":
            if not espera:
                raise ValueError("falta un signo")
            if f == "(":
                signos.append(f)
            else:
                usados.append(_entero(f))
                valores.append(Fraction(usados[-1]))
        elif espera:
            if f not in ("+", "-"):
                raise ValueError("falta un número")
            signos += ["menos"] if f == "-" else []
        elif f == ")":
            while signos[-1] != "(":
                aplica()
            signos.pop()
        else:
            while signos and peso[signos[-1]] >= peso[f]:
                aplica()
            signos.append(f)
        antes = f
    while signos:
        aplica()
    (v,) = valores
    return v, usados


def _reinas(r: str, e: dict) -> bool:
    """Un tablero entero, escrito como el del enunciado, que respeta las reinas que ya estaban y en el que ninguna ataca a otra."""
    dado, t = e["metadata"]["puzzle"], [f.split(" ") for f in r.split("\n")]
    n = len(dado)
    if len(t) != n or any(len(f) != n or f.count("Q") != 1 or f.count("_") != n - 1 for f in t):
        return False
    c = [f.index("Q") for f in t]
    libres = all(len({c[i] + s * i for i in range(n)}) == n for s in (0, 1, -1))
    return libres and all(t[i][j] == "Q" for i in range(n) for j in range(n) if dado[i][j] == "Q")


def _decimal(r: str, e: dict) -> bool:
    with localcontext(Context(prec=100)):
        return abs(Decimal(r) - Decimal(e["answer"])) <= Decimal(10) ** -e["metadata"]["difficulty"]["decimal_places"][1]


def _veinticuatro(r: str, e: dict) -> bool:
    v, usados = _cuenta(r)
    return v == 24 and sorted(usados) == sorted(e["metadata"]["numbers"])


# Donde la biblioteca usa eval o sympy, o mira ajustes que aquí no hay: la misma comprobación, sin ellos.
PROPIOS = {"bitwise_arithmetic": lambda r, e: int(r, 0) == int(e["answer"], 16), "decimal_arithmetic": _decimal, "polynomial_multiplication": lambda r, e: _polinomio(r) == _polinomio(e["answer"]),
           "string_insertion": lambda r, e: r == e["answer"], "spiral_matrix": lambda r, e: r == e["answer"], "binary_matrix": lambda r, e: r == e["answer"], "puzzle24": _veinticuatro, "n_queens": _reinas}


@functools.cache
def _juez(tipo: str):
    """El corrector de la biblioteca, sin montar su generador, que en alguna tarea tarda."""
    clase = DATASETS[tipo][0]
    j = clase.__new__(clase)
    if tipo == "word_ladder":
        j.word_sets = clase._load_words_from_csv(3, 5)
    return j


def puntuar(tipo: str, respuesta: str | None, entrada: dict) -> bool:
    """¿Sacaría un 1,0 en la biblioteca? Una respuesta con otras letras, demasiado larga o que no se entiende es un fallo, nunca un error."""
    if respuesta is None or not FORMAS[tipo].fullmatch(respuesta):
        return False
    try:
        return bool(PROPIOS[tipo](respuesta, entrada) if tipo in PROPIOS else _juez(tipo).score_answer(respuesta, entrada) == 1.0)
    except Exception:  # noqa: BLE001  (lo que escribe otro ordenador no puede parar a este)
        return False


def _ultima(texto: str) -> tuple[str | None, str]:
    """(la última etiqueta <answer>…</answer>, lo que hay detrás). Es la misma que ve la biblioteca, sin su búsqueda, que con mil etiquetas abiertas se atasca."""
    a, b, i, trozo = "<answer>", "</answer>", 0, None
    while (x := texto.find(a, i)) >= 0 and (y := texto.find(b, x + len(a))) >= 0:
        i = y + len(b)
        trozo = texto[x:i]
    return trozo, texto[i:]


def corregir(ejercicio: dict, texto: str) -> Nota:
    """robusta: la nota de la biblioteca es 1,0. estricta: además no hay nada detrás. limpia: sin marcas de control y con 12.000 letras como mucho."""
    if ejercicio["tipo"] not in AJUSTES:
        raise ValueError(f"tarea desconocida: {ejercicio['tipo']}")
    if not isinstance(texto, str) or not texto.strip() or len(texto) > MAX_TEXTO:
        return Nota(False, False, False)
    trozo, detras = _ultima(texto)
    bien = trozo is not None and puntuar(ejercicio["tipo"], extract_answer(trozo), ejercicio["entrada"])
    return Nota(bien and not detras.strip(), bien, len(texto) <= MAX_LETRAS and not _RARAS.search(texto))


def acierta(ejercicio: dict, texto: str, final: str) -> bool:
    """Lo que cuenta como acierto al practicar, al calibrar y al examinar: acabó sola, está bien y está limpia."""
    n = corregir(ejercicio, texto)
    return final == "eog" and n.robusta and n.limpia


def canonica(ejercicio: dict) -> str:
    """La solución de la biblioteca, para las pruebas. Nunca se entrena con ella."""
    return f"<answer>{ejercicio['entrada']['answer']}</answer>"


def funciona(ejercicios) -> None:
    """Que en este ordenador se pueda corregir: de cada tarea, la solución de la biblioteca tiene que salir buena. `puntuar` da por fallo cualquier error, y si lo que falla es el ordenador (un fichero
    que falta, sin memoria) todo lo bien hecho parecería falso."""
    for e in {e["tipo"]: e for e in ejercicios}.values():
        if not corregir(e, canonica(e)).robusta:
            raise RuntimeError(f"aquí no funciona el corrector de {e['tipo']}: no saca buena ni su propia solución")


# --- Elegir qué se practica ---

REGLA = {"minimo": 15, "maximo": 75, "cortes": 10, "tareas": 8, "tareas_min": 6, "tareas_parar": 3, "grupos_min": 4, "respuestas_min": 12, "centro": 45}
# La misma, para la IA con la que se abre la red: con el doble de respuestas y todas las tareas que valgan, no solo ocho. Y de lo que ya se practicaba se quedan, como repaso, los niveles
# en los que acierta menos de 85 de cada 100, para que no los olvide.
REGLA_RED = REGLA | {"tareas": 99, "respuestas_min": 24, "repaso": 85}


def medir(ejercicios: list[dict], respuestas: list[dict]) -> dict:
    """{(tarea, nivel): cuentas}. Las respuestas repetidas o de otra pregunta no cuentan."""
    por_id, dadas = {e["id"]: e for e in ejercicios}, {}
    for x in respuestas:
        if x["id"] in por_id:
            dadas.setdefault(x["id"], x)
    r = defaultdict(lambda: {"preguntas": 0, "contestadas": 0, "aciertos": 0, "cortadas": 0, "fichas": 0, "soluciones": Counter()})
    for i, e in por_id.items():
        c = r[e["tipo"], e["nivel"]]
        c["preguntas"] += 1
        c["soluciones"][e["entrada"]["answer"]] += 1
        if x := dadas.get(i):
            for k, v in (("contestadas", 1), ("aciertos", acierta(e, x["texto"], x["final"])), ("cortadas", x["final"] != "eog"), ("fichas", x["fichas"])):
                c[k] += v
    return dict(r)


def _azar(tipo: str, nivel: int, c: dict) -> float:
    """El porcentaje que acertaría quien dijera siempre lo mismo. Si en las preguntas de calibrar ya se repite mucho una solución, se mide con 300 ejercicios más."""
    s = c["soluciones"]
    if 5 * max(s.values()) >= c["preguntas"] and nivel in AJUSTES[tipo]:  # puede ser un nivel que ya no está: sus respuestas se leen igual
        s = Counter(e["entrada"]["answer"] for i in range(300) if (e := fabricar(tipo, nivel, "azar", i)))
    return 100 * max(s.values()) / sum(s.values())


def _pareja(tipo: str, nivel: int, c: dict, R: dict) -> dict:
    """Una pareja tarea-nivel con su porcentaje y, si no entra, por qué."""
    n = c["contestadas"]
    p, corta, azar = 100 * c["aciertos"] / max(1, n), 100 * c["cortadas"] / max(1, n), _azar(tipo, nivel, c)
    if n < (R["respuestas_min"] if "repaso" in R else min(R["respuestas_min"], c["preguntas"])):
        no = [f"solo hay {n} respuestas de {c['preguntas']}: {c['aciertos']} bien y {c['cortadas']} cortadas"]
    else:
        no = [f"acierta el {p:.0f} %, demasiado difícil"] if p < R["minimo"] else [f"acierta el {p:.0f} %, demasiado fácil"] if p > R["maximo"] else []
        no += [f"se corta el {corta:.0f} %"] if corta >= R["cortes"] else []
    aviso = {"aviso": f"diciendo siempre lo mismo se acertaría el {azar:.0f} %"} if not no and p < azar + 15 else {}
    return {"aciertos": c["aciertos"], "cortadas": c["cortadas"], "contestadas": n, "preguntas": c["preguntas"], "acierta": round(p, 1), "corta": round(corta, 1),
            "azar": round(azar, 1), "fichas": round(c["fichas"] / max(1, n)), "entra": not no, "por_que": "; ".join(no)} | aviso


def elegir(medidas: dict, R=REGLA, repaso: dict[str, list[int]] | None = None) -> dict:
    """Entran las parejas que cumplen la regla, y se quedan 8 tareas de 4 grupos o más: primero, la mejor de cada grupo; después, las siguientes.

    Es mejor la que tiene un nivel más cerca del 45 %, donde hay más aciertos y fallos que comparar. Las que se acertarían casi igual a suertes van detrás.
    `repaso` es lo que ya se practicaba: de ahí se quedan también los niveles en los que todavía acierta menos de R["repaso"], aunque para entrar nuevos fueran demasiado fáciles o se cortaran."""
    parejas, repaso = defaultdict(dict), repaso or {}
    for (t, n), c in sorted(medidas.items()):
        x = parejas[t][n] = _pareja(t, n, c, R)
        if n in repaso.get(t, ()):
            x["repaso"] = True
            if not x["entra"] and x["contestadas"] >= R["respuestas_min"] and x["acierta"] < R["repaso"]:
                x |= {"entra": True, "por_que": f"ya se practicaba, y no llega al {R['repaso']} %"}
    if sin_medir := [f"{t} {n}" for t, ns in repaso.items() for n in ns if n not in parejas[t]]:
        raise SystemExit(f"falta medir algo de lo que ya se practicaba: {', '.join(sin_medir)}")
    valen = {t: [n for n, x in ns.items() if x["entra"] and t not in VETADAS] for t, ns in parejas.items()}
    orden = sorted((t for t in valen if valen[t]), key=lambda t: min(("aviso" in parejas[t][n], abs(parejas[t][n]["acierta"] - R["centro"]), t) for n in valen[t]))
    primeras = [t for i, t in enumerate(orden) if GRUPO[t] not in {GRUPO[u] for u in orden[:i]}]
    elegidas = [*primeras, *(t for t in orden if t not in primeras)][:R["tareas"]]
    grupos, avisos = sorted({GRUPO[t] for t in elegidas}), []
    if len(elegidas) < R["tareas_min"]:
        avisos.append(f"QUEDAN MENOS DE {R['tareas_min']} TAREAS: solo {len(elegidas)}")
    elif len(elegidas) < R["tareas"] and not repaso:
        avisos.append(f"solo valen {len(elegidas)} tareas, y la regla pide {R['tareas']}")
    if len(grupos) < R["grupos_min"]:
        avisos.append(f"son de {len(grupos)} grupos, y la regla pide {R['grupos_min']}")
    return {"regla": R, "tareas": {t: {"grupo": GRUPO[t], "niveles": valen[t]} | ({"repaso": [n for n in valen[t] if n in repaso.get(t, ())]} if repaso else {}) for t in sorted(elegidas)}, "grupos": grupos, "avisos": avisos,
            "parejas": {t: {str(n): x for n, x in ns.items()} for t, ns in sorted(parejas.items())},
            "descartes": {t: VETADAS[t] if t in VETADAS else "cumple la regla, pero ya hay 8 mejores" if valen[t] else "; ".join(f"nivel {n}: {x['por_que']}" for n, x in ns.items()) for t, ns in sorted(parejas.items()) if t not in elegidas}}


def leer_tareas(ruta) -> dict[str, list[int]]:
    """{tarea: [niveles]} de lo que escribe «elegir»; sin fichero, las candidatas con sus tres niveles."""
    return {t: x["niveles"] for t, x in leer_json(ruta)["tareas"].items()} if ruta else {t: [1, 2, 3] for t in CANDIDATAS}


def parte_nueva(tareas: dict) -> float:
    """De cada 100 ejercicios, cuántos son de niveles que antes no se practicaban: a todas las tareas les tocan los mismos y, dentro de cada una, a todos sus niveles."""
    return 100 * sum(1 - len(x.get("repaso", ())) / len(x["niveles"]) for x in tareas.values()) / max(1, len(tareas))


def contar(ejercicios: list[dict]) -> str:
    c = Counter((e["tipo"], e["nivel"]) for e in ejercicios)
    return "\n".join(f"  {GRUPO[t]:10s} {t:26s} " + "  ".join(f"nivel {n}: {c[t, n]}" for n in AJUSTES[t] if c[t, n]) for t in AJUSTES if any(c[t, n] for n in AJUSTES[t]))


def _escribir_eleccion(a) -> int:
    respuestas, preguntas = a.ficheros[::2], a.ficheros[1::2]
    juntar = lambda fs: [x for f in fs for x in leer_jsonl(f)]
    def cuantas(f):  # cuántas preguntas de cada pareja lleva un fichero
        r = defaultdict(dict)
        for (t, n), k in sorted(Counter((e["tipo"], e["nivel"]) for e in leer_jsonl(f)).items()):
            r[t][str(n)] = k
        return dict(r)
    r = elegir(medir(juntar(preguntas), juntar(respuestas)), *((REGLA_RED, leer_tareas(a.repaso)) if a.repaso else ()))
    r |= {"cuantas": [cuantas(f) for f in preguntas], "calibrar_sha256": [sha256_fichero(f) for f in preguntas], "respuestas_sha256": [sha256_fichero(f) for f in respuestas]}
    guardar_json(a.salida, r)
    for t, x in r["tareas"].items():
        ns = [(n, r["parejas"][t][str(n)]) for n in x["niveles"]]
        print(f"ENTRA  {x['grupo']:8s} {t:26s} " + "  ".join(f"nivel {n}: {p['acierta']:.0f} %, {p['fichas']} fichas" + (f" (ojo: {p['aviso']})" if "aviso" in p else "") for n, p in ns)
              + "".join(f"\n         {'':6s} {'':26s} sin el nivel {n}: {p['por_que']}" for n, p in r["parejas"][t].items() if not p["entra"]))
    for t, x in r["descartes"].items():
        print(f"FUERA  {GRUPO[t]:8s} {t:26s} {x}")
    for x in r["avisos"]:
        print(f"\n!!!!!! {x} !!!!!!")
    nuevos = f" {parte_nueva(r['tareas']):.0f} de cada 100 ejercicios son nuevos;" if a.repaso else ""
    print(f"\n{len(r['tareas'])} tareas de {len(r['grupos'])} grupos;{nuevos} sha256 {sha256_fichero(a.salida)}")
    return 0 if len(r["tareas"]) >= REGLA["tareas_parar"] else 1


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    s = ap.add_subparsers(dest="orden", required=True)
    f = s.add_parser("fabricar")
    f.add_argument("parte", choices=("practica", "calibrar", "calibrar2", "calibrar3", "control"))
    f.add_argument("--semilla", required=True, help="un número o cualquier texto: con el mismo sale el mismo fichero")
    f.add_argument("--n", type=int, help="ejercicios en total: 5.000 de práctica, 16 por tarea y nivel para calibrar (24 en calibrar2 y calibrar3), 800 de control")
    f.add_argument("--tareas", type=Path, help="lo que escribe «elegir»; sin él, las 24 candidatas y sus tres niveles")
    f.add_argument("--como", type=Path, help="solo con calibrar3: las mismas preguntas con las que se hizo esa elección (las del primer fichero que se le dio)")
    f.add_argument("--salida", type=Path, required=True)
    f.add_argument("--procesos", type=int, default=2)
    f.add_argument("--tope", type=int, default=0, help="segundos de procesador; si no acaba, sale con 3 y dice por dónde iba. 0, sin tope")
    g = s.add_parser("elegir", help="sale con 1 si quedan menos de 3 tareas; escribe tareas.json en todo caso")
    g.add_argument("ficheros", type=Path, nargs="+", metavar="RESPUESTAS CALIBRAR", help="de dos en dos: las respuestas de una ronda y sus preguntas; se juntan todas las rondas")
    g.add_argument("--repaso", type=Path, help="para la red: lo que se practica hoy. Se quedan todas las tareas que valgan y, de lo de hoy, lo que todavía no se sabe")
    g.add_argument("--salida", type=Path, required=True)
    v = s.add_parser("ver")
    v.add_argument("tarea", nargs="?")
    v.add_argument("nivel", type=int, nargs="?")
    a = ap.parse_args(argv)
    if a.orden == "elegir":
        if len(a.ficheros) % 2:
            ap.error("los ficheros van de dos en dos: RESPUESTAS CALIBRAR")
        return _escribir_eleccion(a)
    if a.orden == "ver":
        for t in [a.tarea] if a.tarea else AJUSTES:
            for n in [a.nivel] if a.nivel else AJUSTES[t]:
                e = next(x for i in range(50) if (x := fabricar(t, n, "ver", i)))
                print(f"=== {t}, nivel {n}, {GRUPO[t]}\n{e['enunciado']}\n--> {e['entrada']['answer']}\n")
        return 0
    tareas = leer_tareas(a.tareas)
    if a.parte in ("practica", "control") and (malas := VETADAS.keys() & tareas.keys()):
        if a.tareas:
            raise SystemExit(f"no se pueden practicar: {', '.join(sorted(malas))}")
        tareas = {t: ns for t, ns in tareas.items() if t not in malas}
    if a.parte == "calibrar3":
        es = tercera_ronda(f"{a.parte}/{a.semilla}", {t: {int(n): k for n, k in ns.items()} for t, ns in leer_json(a.como)["cuantas"][0].items()} if a.como else None, a.procesos)
    elif a.parte == "calibrar2":
        es = segunda_ronda(f"{a.parte}/{a.semilla}", (a.n or 24 * sum(map(len, CALIBRAR2.values()))) // sum(map(len, CALIBRAR2.values())), a.procesos)
    else:
        total = a.n or {"practica": 5000, "calibrar": 16 * sum(map(len, tareas.values())), "control": 800}[a.parte]
        if a.tope:
            con_tope(a.tope)
        try:
            es = pedir(tareas, total, f"{a.parte}/{a.semilla}", a.parte, a.procesos)
        except NoAcaba as e:
            print(e, file=sys.stderr)
            return 3
    guardar_jsonl(a.salida, es)
    print(contar(es))
    print(f"{len(es)} ejercicios, {a.salida.stat().st_size / 1e6:.1f} MB, sha256 {sha256_fichero(a.salida)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
