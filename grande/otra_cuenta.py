#!/usr/bin/env python3
"""La otra cuenta del examen grande: vuelve a poner todas las notas y aplica las reglas, sin nada de decidir_grande.py.

  /root/herr/venv-gimnasio/bin/python /root/herr/etapa2/otra_cuenta.py CARPETA [--qwen4] [--salida F.json]

CARPETA trae examen-grande.jsonl (las preguntas con su solución) y respuestas/VERSION/respuestas.jsonl. La única autoridad es mejora/abierto/REGLAS-2.md. Quien escribió
esto no había visto el otro programa ni sus cuentas: si los dos dicen lo mismo, es difícil que se equivoquen igual. Lo único que no es nuevo es corregir: en P y R lo hace
la biblioteca Reasoning Gym; en E, proxima/correctores2.py; en N, veredicto/marcar.py. Lo que las reglas dejan en duda está en DUDAS, y sale también en el JSON.
Si las dos cuentas no coinciden, en el JSON está la nota de cada pregunta («notas»): ahí se ve en cuáles.
"""

from __future__ import annotations

import argparse
import ast
import functools
import hashlib
import json
import math
import os
import random
import re
import sys
import time
import warnings
from collections import Counter
from dataclasses import dataclass
from pathlib import Path
from statistics import NormalDist, mean, stdev

os.environ.setdefault("OMP_NUM_THREADS", "1")  # antes de cargar la biblioteca: en este ordenador trabajan otros
os.environ.setdefault("OPENBLAS_NUM_THREADS", "1")
sys.dont_write_bytecode = True
warnings.filterwarnings("ignore")  # numpy avisa por pantalla de cada tabla vacía

import reasoning_gym  # noqa: E402
import reasoning_gym.algorithmic.spiral_matrix as _espiral  # noqa: E402
import reasoning_gym.games.n_queens as _reinas  # noqa: E402
from reasoning_gym.utils import extract_answer  # noqa: E402

MEJORA = Path("/root/herr/arboles/grande/mejora")
sys.path.append(str(MEJORA))
from proxima import correctores2  # noqa: E402
from veredicto import marcar  # noqa: E402

# --- Las reglas, copiadas a mano de REGLAS-2.md. Al final se mira que reglas-grande.json diga lo mismo y que las dos sean las publicadas ---

PREGUNTAS, QWEN4 = {"P": 1500, "R": 600, "E": 360, "N": 2291}, {"P": 600, "R": 0, "E": 0, "N": 0}
MEJORA_MIN, BAJA_MAX, CONFIANZA, TOPE = 5, 2, 0.95, 2048
SI, NO, NOSE = "sí", "no", "no se puede saber"
PARTES = {"P": "lo practicado", "R": "tareas reservadas", "E": "90 tipos en español", "N": "públicas"}
NOMBRES = {"base": "de partida", "base-breve": "con frase breve", "base-pensando": "pensando", "ensenado": "enseñado", "qwen4-antes": "antes", "qwen4-despues": "después"}
VECES, SEMILLA = 10_000, 20261230
DE_MEMORIA = 100  # fichas. En la miniprueba el de partida contestó 292 de 800 preguntas con menos de 75 y casi todas las demás con más de 200: no hay término medio

DUDAS = [
    "Regla 5, cortada: la que no acaba en «eog». En las públicas de una letra el tope es 1 ficha, y quien contesta las marca siempre «eog»: ahí no hay cortadas.",
    "Regla 5, «como en la prueba anterior»: decide la nota laxa (la «robusta» en E), que es la que decidía según veredicto/LEEME.md. Se cuenta también la estricta, y se avisa si con ella cambiara "
    "la regla 8.",
    "Regla 5: la biblioteca da un 1,0 a «nan» en complex_arithmetic. No es el resultado correcto: aquí es un fallo, y se avisa.",
    "Reglas 7 y 15, margen: las reglas solo dicen «pregunta a pregunta». Aquí, la media de las diferencias (+1, 0, -1) ± 1,96 errores típicos, con n-1. Se decide sin redondear.",
    "Regla 8, una cola: 1,645 errores típicos. Bajar 2 puntos justos es «no baja más de 2».",
    "Regla 9: no dice cuánto es «casi lo mismo» ni cuándo «viene de». Se mide todo con la vara de la regla 7. Breve: ¿le saca el enseñado 5 puntos al de la frase breve? Cortes: ¿se cumple la "
    "regla 7 si las preguntas donde alguno se cortó no suman ni restan? Sitio: ¿se cumple si vale también la respuesta correcta sin etiquetas, o con adornos dentro de ellas?",
    "Regla 10: la media de las diferencias de cada tarea ± t de Student con (tareas - 1) grados de libertad. Todas las tareas pesan igual, y solo entran las preguntas que contestaron los dos.",
    "Regla 11: «a favor» es que lo que falta del nuevo sea un acierto y lo que falta del otro, un fallo; «en contra», al revés. Vale también si falta la misma en los dos.",
    "Regla 15: con 600 preguntas pueden cumplirse a la vez el «sí» (extremo bajo mayor que 0) y el «no» (extremo alto menor que 5). Aquí manda el «sí», porque «no» quiere decir que los datos lo "
    "desmienten, y se avisa. Los saldos no están en estos ficheros: esa mitad de la regla se mira aparte.",
    "Repetidas: las reglas no dicen cuál vale. Cuenta la primera; si otra dice algo distinto, se mira también si la decisión cambiaría con la última.",
]


# --- Notas ---

def _no_se_ejecuta(*_):
    raise ValueError("aquí no se ejecuta nada de lo que contesta un modelo")


# La biblioteca prueba estas respuestas con eval, para dar un 0,1 o un 0,5. Solo cuenta el 1,0, que sale antes: se le quita eval y no cambia ningún acierto.
_espiral.eval = _reinas.eval = _no_se_ejecuta
SOSPECHOSAS: dict[str, str] = {}  # respuestas que no se le han pasado a la biblioteca, y por qué


@functools.cache
def _juego(tipo: str, *ajustes):
    return reasoning_gym.create_dataset(tipo, seed=0, size=1, **dict(ajustes))


def _entrada(ej: dict) -> tuple:
    """(juego, entrada) como los tiene la biblioteca al corregir. En el fichero están la solución y los metadatos que mira; aquí se repone lo que no se guardó."""
    t, e = ej["tipo"], ej["entrada"]
    if t == "decimal_arithmetic":  # la tolerancia depende de los decimales de ese nivel
        a, b = e["metadata"]["difficulty"]["decimal_places"]
        return _juego(t, ("min_num_decimal_places", a), ("max_num_decimal_places", b)), e
    if t == "n_queens":  # valen todas las soluciones que respetan las reinas ya puestas
        dado = e["metadata"]["puzzle"]
        j = _juego(t, ("n", len(dado)), ("min_remove", 1), ("max_remove", 1))
        return j, e | {"metadata": e["metadata"] | {"valid_answers": [j._board_to_string(s) for s in j._solutions if j._is_tractable_solution(dado, s)]}}
    return _juego(t, *((("min_word_length", 3), ("max_word_length", 5)) if t == "word_ladder" else ())), e


_CUENTA = (ast.Expression, ast.BinOp, ast.UnaryOp, ast.Load, ast.Add, ast.Sub, ast.Mult, ast.Div, ast.Pow, ast.UAdd, ast.USub)


def _para_sympy(a: str) -> bool | str:
    """¿Se le puede pasar a sympy, que ejecuta lo que lee? Sí, si es una cuenta con números, x, y, z. Si no lo es, sympy tampoco la daría por buena. Si llama a algo o trae
    potencias que no acaban nunca, dice por qué no se le pasa."""
    try:
        nodos = list(ast.walk(ast.parse(a.strip(), mode="eval")))
    except (SyntaxError, ValueError, RecursionError, MemoryError):
        return False
    if any(isinstance(n, (ast.Call, ast.Attribute, ast.Subscript, ast.Lambda)) for n in nodos):
        return "llama a algo"
    potencias = [n for n in nodos if isinstance(n, ast.BinOp) and isinstance(n.op, ast.Pow)]
    enorme = lambda x: isinstance(x, ast.Constant) and not (isinstance(x.value, int) and 0 <= x.value < 100)
    if any(enorme(n.right) or any(m in potencias for m in ast.walk(n) if m is not n) for n in potencias):
        return "potencias enormes o encadenadas"
    return all(n.id in ("x", "y", "z") if isinstance(n, ast.Name) else type(n.value) in (int, float) if isinstance(n, ast.Constant) else isinstance(n, _CUENTA) for n in nodos)


def nota_gym(ej: dict, a: str | None, apunta=True) -> float:
    """La nota de la biblioteca a lo que va entre las etiquetas. Si no sabe leerlo, un 0: lo que escribe un modelo no puede parar la cuenta."""
    if a is None:
        return 0.0
    vale = _para_sympy(a) if ej["tipo"] == "polynomial_multiplication" else "la biblioteca le daría un 1,0" if ej["tipo"] == "complex_arithmetic" and "nan" in a.lower() else True
    if vale is not True:
        if vale and apunta:
            SOSPECHOSAS[a[:200]] = f"{ej['tipo']}: {vale}"
        return 0.0
    j, e = _entrada(ej)
    try:
        return float(j.score_answer(a, e))
    except Exception:  # noqa: BLE001
        return 0.0


def poner_nota(p: dict, x: dict) -> tuple[bool, bool]:
    """(la que decide, la estricta). Regla 5: una cortada es un fallo; si acabó, dice el corrector de su parte. En P y R las dos son la misma."""
    if x["final"] != "eog":
        return False, False
    if p["b"] in "PR":
        return (nota_gym(p["ej"], extract_answer(x["texto"])) == 1.0,) * 2
    if p["b"] == "E":
        n = correctores2.corregir(p["ej"], x["texto"])
        return n.robusta, n.estricta
    n = marcar.marcar(p["ej"], x["texto"], x["final"])
    return n.laxo, n.estricto


def _sin_adornos(a: str):
    """La misma respuesta sin LaTeX, negritas ni comas de los miles, y los polinomios como los escribe Python."""
    a = re.sub(r"\\(?:begin|end)\{\w+\}|\\(?:text|mathbf|mathrm|left|right)\b|[$`]", "", a.replace("\\\\", "\n").replace("&", " ").replace("\\times", "*").replace("\\cdot", "*"))
    a = re.sub(r"^[*_\s]+|[*_\s.]+$", "", a)
    yield a
    yield a.replace(",", "")
    yield re.sub(r"(?<=[0-9xyz])\s*(?=[xyz])", "*", re.sub(r"[{},]", "", a.replace("^", "**")))


def bien_dicha(p: dict, x: dict) -> bool:
    """Para la regla 9: ¿da el resultado correcto, aunque sea fuera de su sitio? Con etiquetas se mira lo de dentro sin adornos. Sin ellas, donde suele acabar una respuesta."""
    if x["final"] != "eog":
        return False
    zonas = [extract_answer(x["texto"])]
    if not zonas[0]:
        t = re.sub(r"</?answer>", "\n", x["texto"]).strip()
        zonas = [t, t.split("\n\n")[-1], t.split("\n")[-1]]
        zonas += [z for r in (r"\\boxed\{((?:[^{}]|\{[^{}]*\})*)\}", r"```\w*\n([^`]*)```", r"\*\*([^*\n]+)\*\*") for z in re.findall(r, t)[-1:]]
    zonas += [z.rsplit(s, 1)[1] for z in zonas for s in ":=" if s in z]
    return any(nota_gym(p["ej"], y, apunta=False) == 1.0 for y in dict.fromkeys(y for z in zonas for y in (z.strip(), *_sin_adornos(z))))


# --- Lectura ---

def _lineas(f: Path) -> list[str]:
    return [x for x in f.read_text(encoding="utf-8", errors="replace").split("\n") if x.strip()]  # nunca splitlines: un texto puede llevar otros separadores dentro


def _huella(f: Path) -> str:
    return hashlib.sha256(f.read_bytes()).hexdigest()


def _json(f: Path) -> dict:
    """Los ficheros que acompañan solo sirven para comprobar: si uno está roto se avisa, y la cuenta sigue."""
    try:
        return json.loads(f.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {}


def leer_examen(f: Path) -> dict[str, dict]:
    r = list(map(json.loads, _lineas(f)))
    if len({p["id"] for p in r}) != len(r):
        raise SystemExit(f"{f.name}: hay preguntas con el mismo identificador")
    if otras := {p["b"] for p in r} - PREGUNTAS.keys():
        raise SystemExit(f"{f.name}: partes desconocidas: {sorted(otras)}")
    return {p["id"]: p for p in r}


def leer_respuestas(f: Path, preguntas) -> tuple[dict, dict, Counter]:
    """(la primera respuesta de cada pregunta, la última de las repetidas si dice otra cosa, lo raro del fichero)."""
    dadas, otras, raro = {}, {}, Counter()
    for l in _lineas(f) if f.exists() else ():
        try:
            x = json.loads(l)
            vale = all(isinstance(x[k], c) for k, c in (("id", str), ("texto", str), ("final", str), ("fichas", int)))
        except (ValueError, KeyError, TypeError):
            vale = False
        if not vale:
            raro["líneas ilegibles"] += 1
        elif x["id"] not in preguntas:
            raro["líneas de otra pregunta"] += 1
        elif (y := dadas.setdefault(x["id"], x)) is not x:
            raro["líneas repetidas"] += 1
            otras[x["id"]] = x
            if (x["texto"], x["final"]) == (y["texto"], y["final"]):
                del otras[x["id"]]
    return dadas, otras, raro


class Version:
    """Lo que contestó una versión, con sus notas. preguntas: las que se le hicieron."""

    def __init__(self, carpeta: Path, nombre: str, preguntas: dict[str, dict]):
        self.nombre, self.preguntas, self.fichero = nombre, preguntas, carpeta / "respuestas" / nombre / "respuestas.jsonl"
        self.hay = self.fichero.exists()
        self.dadas, self.otras, self.raro = leer_respuestas(self.fichero, preguntas)
        dos = {i: poner_nota(preguntas[i], x) for i, x in self.dadas.items()}
        self.notas, self.estrictas = {i: n for i, (n, _) in dos.items()}, {i: e for i, (_, e) in dos.items()}
        self.ultimas = self.notas | {i: poner_nota(preguntas[i], x)[0] for i, x in self.otras.items()}
        self.cortadas = {i for i, x in self.dadas.items() if x["final"] != "eog"}

    @functools.cached_property
    def laxas(self) -> dict[str, bool]:
        return {i: n or bien_dicha(self.preguntas[i], self.dadas[i]) for i, n in self.notas.items() if self.preguntas[i]["b"] == "P"}

    def cuenta(self, ids) -> dict:
        s = [i for i in ids if i in self.dadas]
        c = {"preguntas": len(ids), "contestadas": len(s), "aciertos": sum(self.notas[i] for i in s), "aciertos_estrictos": sum(self.estrictas[i] for i in s),
             "cortadas": sum(i in self.cortadas for i in s), "fichas": sum(self.dadas[i]["fichas"] for i in s)}
        n = max(1, len(s))
        return c | {"acierta_%": 100 * c["aciertos"] / n, "se_corta_%": 100 * c["cortadas"] / n, "fichas_por_respuesta": c["fichas"] / n}

    def avisos(self) -> list[str]:
        if not self.hay:
            return [f"{self.nombre}: no está su fichero de respuestas"]
        tope = lambda p: 8192 if self.nombre == "base-pensando" else p.get("max") or TOPE
        largas, r = sum(x["fichas"] > tope(self.preguntas[i]) for i, x in self.dadas.items()), self.fichero.with_name("resumen.json")
        cambian = sum(self.notas[i] != self.ultimas[i] for i in self.otras)
        dicen = [(len(self.preguntas) - len(self.dadas), "respuestas que faltan"), *((n, k) for k, n in self.raro.items()), (largas, "respuestas que pasan del tope de fichas"),
                 (len(self.otras), f"repetidas que dicen otra cosa: cuenta la primera, y con la última cambia la nota de {cambian}")]
        return [f"{self.nombre}: {n} {k}" for n, k in dicen if n] + [f"{self.nombre}: el fichero no es el que dice su resumen.json"] * (r.exists() and _json(r).get("sha256") != _huella(self.fichero))


# --- Márgenes ---

@dataclass(frozen=True)
class Pares:
    """Dos versiones, pregunta a pregunta: cuántas gana la nueva y cuántas pierde. En las demás empatan. Todo sale de estos tres números."""
    n: int
    gana: int
    pierde: int

    @property
    def puntos(self) -> float:
        return 100 * (self.gana - self.pierde) / self.n

    def formula(self, colas: int) -> tuple[float, float]:
        """Media ± z errores típicos de las diferencias, que valen +1, 0 o -1."""
        m = (self.gana - self.pierde) / self.n
        tipico = math.sqrt(max(0.0, self.gana + self.pierde - self.n * m * m) / max(1, self.n - 1) / self.n)
        z = NormalDist().inv_cdf(1 - (1 - CONFIANZA) / colas)
        return 100 * (m - z * tipico), 100 * (m + z * tipico)

    @functools.lru_cache  # noqa: B019
    def remuestreo(self, colas: int) -> tuple[float, float]:
        """El segundo método, sin fórmula: se sortean otra vez las n preguntas, con repetición, 10.000 veces. Como solo hay tres casos, basta sortear cuántas salen de cada uno."""
        azar, r = random.Random(SEMILLA), []
        for _ in range(VECES):
            g = azar.binomialvariate(self.n, self.gana / self.n)
            p = azar.binomialvariate(self.n - g, self.pierde / (self.n - self.gana)) if self.n > self.gana else 0
            r.append(100 * (g - p) / self.n)
        r.sort()
        k = int((1 - CONFIANZA) / colas * VECES + 0.5)
        return r[k], r[-1 - k]

    def suerte(self) -> float:
        """La prueba exacta: si cada pregunta en la que no empatan fuera una moneda al aire, qué probabilidad habría de un reparto así de desigual, o más."""
        k = self.gana + self.pierde
        return min(1.0, 2 * sum(math.comb(k, i) for i in range(max(self.gana, self.pierde), k + 1)) / 2**k)


# regla → (colas, cuándo es sí, cuándo es no), con los pares y los dos extremos del margen
REGLAS = {
    "7": (2, lambda p, bajo, alto: 100 * (p.gana - p.pierde) >= MEJORA_MIN * p.n and bajo > 0, lambda p, bajo, alto: alto < MEJORA_MIN),
    "8": (1, lambda p, bajo, alto: bajo >= -BAJA_MAX, lambda p, bajo, alto: alto < -BAJA_MAX),
    "15": (2, lambda p, bajo, alto: p.gana > p.pierde and bajo > 0, lambda p, bajo, alto: alto < MEJORA_MIN),
}


def margenes(ids, antes: dict, despues: dict, colas=2) -> dict[str, tuple[Pares, dict]]:
    """{caso: (los pares, sus cuentas)}. Regla 11: si falta algo hay dos casos, uno con todo lo que falta a favor de la nueva y otro con todo en contra."""
    if not ids:
        return {}
    falta, r = any(i not in antes or i not in despues for i in ids), {}
    for caso, a, b in (("lo que falta, a favor", 0, 1), ("lo que falta, en contra", 1, 0)) if falta else (("con todas", 0, 0),):
        d = Counter(despues.get(i, b) - antes.get(i, a) for i in ids)
        p = Pares(len(ids), d[1], d[-1])
        r[caso] = p, {"gana": p.gana, "pierde": p.pierde, "puntos": p.puntos, "suerte_%": 100 * p.suerte()} | {m: dict(zip(("bajo", "alto"), getattr(p, m)(colas))) for m in ("formula", "remuestreo")}
    return r


def comparar(regla: str, ids, antes: dict, despues: dict) -> dict:
    """Una regla con los dos métodos. Solo vale lo que salga igual en los dos casos de la regla 11."""
    colas, si, no = REGLAS[regla]
    casos = {}
    for caso, (p, c) in margenes(ids, antes, despues, colas).items():
        for m in ("formula", "remuestreo"):
            s, n = (f(p, c[m]["bajo"], c[m]["alto"]) for f in (si, no))
            c[m] |= {"respuesta": SI if s else NO if n else NOSE, "se cumplen el sí y el no": s and n}
        casos[caso] = c
    r = {m: x.pop() if len(x := {c[m]["respuesta"] for c in casos.values()}) == 1 else NOSE for m in ("formula", "remuestreo")}
    return {"respuesta": r["formula"], "con_remuestreo": r["remuestreo"], "cambia": r["formula"] != r["remuestreo"], "preguntas": len(ids), "faltan": sum(i not in antes or i not in despues for i in ids), "casos": casos}


def t_student(p: float, grados: int) -> float:
    """El valor que deja debajo una proporción p. La biblioteca estándar no lo trae: se suma el área de la curva (Simpson) y se busca por mitades."""
    c = math.exp(math.lgamma((grados + 1) / 2) - math.lgamma(grados / 2)) / math.sqrt(grados * math.pi)
    f = lambda x: c * (1 + x * x / grados) ** (-(grados + 1) / 2)
    a, b = 0.0, 64.0
    for _ in range(50):
        m = (a + b) / 2
        h = m / 1000
        area = h / 3 * (f(0) + f(m) + sum((4 if i % 2 else 2) * f(i * h) for i in range(1, 1000)))
        a, b = (m, b) if 0.5 + area < p else (a, m)
    return a


def por_tareas(examen: dict, ids, antes: dict, despues: dict, colas=2) -> dict:
    """Regla 10: cada tarea es una sola prueba, y todas pesan igual."""
    d = {}
    for i in ids:
        if i in antes and i in despues:
            d.setdefault(examen[i]["t"], []).append(despues[i] - antes[i])
    m = {t: 100 * mean(x) for t, x in sorted(d.items())}
    if len(m) < 2:
        return {"tareas": len(m)}
    medio, margen = mean(m.values()), t_student(1 - (1 - CONFIANZA) / colas, len(m) - 1) * stdev(m.values()) / math.sqrt(len(m))
    return {"tareas": len(m), "suben": sum(x > 0 for x in m.values()), "puntos": medio, "margen": margen, "bajo": medio - margen, "alto": medio + margen, "por_tarea": m}


# --- Todo junto ---

def solo_brevedad(P: list[str], base: Version, breve: Version, nuevo: Version) -> dict:
    """Regla 9: no decide. Cada pregunta se contesta con la regla 7, cambiando con quién se compara o qué cuenta como acierto. Si aun así hay un «sí», la mejora no viene de ahí."""
    al_reves = lambda x: {SI: NO, NO: SI, NOSE: NOSE}[x["respuesta"]]
    cortes = base.cortadas | nuevo.cortadas
    sin = lambda v: {i: i not in cortes and v.notas[i] for i in v.notas} | dict.fromkeys(cortes, False)
    b, b2 = comparar("7", P, breve.notas, nuevo.notas), comparar("7", P, breve.laxas, nuevo.laxas)
    c, s = comparar("7", P, sin(base), sin(nuevo)), comparar("7", P, base.laxas, nuevo.laxas)
    return {"breve": {"pregunta": "¿la frase breve mejora casi lo mismo?", "respuesta": al_reves(b), "enseñado contra breve": b, "breve contra el de partida": comparar("7", P, base.notas, breve.notas),
                      "si vale también fuera de su sitio": {"respuesta": al_reves(b2), "enseñado contra breve": b2}},
            "cortes": {"pregunta": "¿viene de cortarse menos?", "respuesta": al_reves(c), "preguntas donde alguno se cortó": sum(i in cortes for i in P), "sin ellas": c},
            "sitio": {"pregunta": "¿viene solo de colocar la respuesta?", "respuesta": al_reves(s), "si vale también fuera de su sitio": s,
                      "bien dichas fuera de su sitio": {v.nombre: sum(v.laxas.values()) - sum(v.notas[i] for i in v.laxas) for v in (base, breve, nuevo)}}}


def de_donde_sale(P: list[str], antes: Version, nuevo: Version) -> dict:
    """No está en las reglas ni decide. Donde el de partida contestaba casi de memoria, la mejora puede ser solo ponerse a razonar por escrito, y quizá bastara con pedírselo."""
    los_dos, r = [i for i in P if i in antes.dadas and i in nuevo.dadas], {}
    for nombre, si in (("donde contestaba de memoria", True), ("donde ya razonaba", False)):
        ids = [i for i in los_dos if (antes.dadas[i]["fichas"] < DE_MEMORIA) == si]
        for p, x in margenes(ids, antes.notas, nuevo.notas).values():
            r[nombre] = {"preguntas": len(ids), "aporta": 100 * (p.gana - p.pierde) / len(los_dos)} | x
    return r


def contar(carpeta: Path, qwen4=False) -> dict:
    """Lee, pone las notas y aplica las reglas."""
    f = carpeta / "examen-grande.jsonl"
    examen, avisos, r = leer_examen(f), [], {}
    de, deben = {b: [i for i, p in examen.items() if p["b"] == b] for b in PARTES}, QWEN4 if qwen4 else PREGUNTAS
    avisos += [f"la parte {b} tiene {len(de[b])} preguntas, y las reglas dicen {deben[b]}" for b in PARTES if len(de[b]) != deben[b]]
    if malas := [i for b in "PR" for i in de[b] if nota_gym(examen[i]["ej"], str(examen[i]["ej"]["entrada"]["answer"]).strip()) != 1.0]:  # ¿está bien repuesta la entrada?
        avisos.append(f"en {len(malas)} preguntas ni la solución de la biblioteca saca un 1,0: {', '.join(malas[:5])}")
    SOSPECHOSAS.clear()

    hacer = lambda n, ids=examen: Version(carpeta, n, {i: examen[i] for i in ids})
    vs = {n: hacer(n) for n in (("qwen4-antes", "qwen4-despues") if qwen4 else ("base", "ensenado"))}
    antes, nuevo = vs.values()
    if qwen4:
        r["15"] = comparar("15", de["P"], antes.notas, nuevo.notas) | {"saldos": "tienen que ser iguales antes y después del cambio: no están en estos ficheros y hay que mirarlos aparte"}
    else:
        vs["base-breve"] = hacer("base-breve", de["P"])
        r["9"] = solo_brevedad(de["P"], antes, vs["base-breve"], nuevo)
        r["7"], r["8"] = comparar("7", de["P"], antes.notas, nuevo.notas), comparar("8", de["N"], antes.notas, nuevo.notas)
        r["8"]["con la nota estricta"] = comparar("8", de["N"], antes.estrictas, nuevo.estrictas)
        r["sin decidir"] = {b: {c: x for c, (_, x) in margenes(de[b], antes.notas, nuevo.notas).items()} for b in "RE" if de[b]}
        if (pensando := hacer("base-pensando")).hay:
            g = carpeta / "examen-grande.pensando.jsonl"  # si está, dice qué preguntas se le hicieron; si no, se supone que son las que contestó
            vs["base-pensando"] = p = hacer("base-pensando", [i for i in map(lambda l: json.loads(l)["id"], _lineas(g)) if i in examen] if g.exists() else pensando.dadas)
            r["pensando"] = {"preguntas": len(p.preguntas), "aciertos en las mismas": {v.nombre: sum(v.notas.get(i, 0) for i in p.preguntas) for v in (antes, p, nuevo)},
                             "enseñado contra pensando": {c: x for c, (_, x) in margenes(list(p.preguntas), p.notas, nuevo.notas).items()}}
    r["de dónde sale"] = de_donde_sale(de["P"], antes, nuevo)
    r["10"] = {b: por_tareas(examen, de[b], antes.notas, nuevo.notas, 1 if b == "N" else 2) for b in PARTES if de[b]}
    deciden = {"15": "P"} if qwen4 else {"7": "P", "8": "N"}
    r["11"] = {x: {"faltan": r[x]["faltan"], "respuesta": r[x]["respuesta"], "en cada extremo": {c: y["formula"]["respuesta"] for c, y in r[x]["casos"].items()}} for x in deciden}

    avisos += [a for v in vs.values() for a in v.avisos()]
    for x, b in deciden.items():
        casos = r[x]["casos"].values()
        if r[x]["cambia"]:
            avisos.append(f"regla {x}: con el remuestreo saldría «{r[x]['con_remuestreo']}»")
        if any(c["formula"]["se cumplen el sí y el no"] for c in casos):
            avisos.append(f"regla {x}: se cumplen a la vez el «sí» y el «no», tal como están escritos")
        if x == "7" and r[x]["respuesta"] == NO and all(c["formula"]["bajo"] > 0 for c in casos):
            avisos.append("regla 7: sale «no» porque no llega a 5 puntos, pero los datos dicen que mejora: el extremo bajo es mayor que 0")
        if x != "8" and r[x]["respuesta"] == SI and (c := max(casos, key=lambda c: c["suerte_%"]))["suerte_%"] > 5:
            avisos.append(f"regla {x}: solo cambian {c['gana'] + c['pierde']} preguntas, y a cara o cruz saldría algo así el {num(c['suerte_%'], 1)} % de las veces: con tan pocas, el margen se queda corto")
        if (antes.otras or nuevo.otras) and (otra := comparar(x, de[b], antes.ultimas, nuevo.ultimas)["respuesta"]) != r[x]["respuesta"]:
            avisos.append(f"regla {x}: contando la última de las repetidas saldría «{otra}»")
    if "8" in r and (e := r["8"]["con la nota estricta"]["respuesta"]) != r["8"]["respuesta"]:
        avisos.append(f"regla 8: con la nota estricta saldría «{e}»")
    if "9" in r and (y := r["9"]["breve"])["respuesta"] != (z := y["si vale también fuera de su sitio"]["respuesta"]):
        avisos.append(f"regla 9, frase breve: si valieran las respuestas correctas sin etiquetas saldría «{z}»")
    avisos += [f"cuenta como fallo sin pasarla a la biblioteca ({p}): {a!r}" for a, p in SOSPECHOSAS.items()]

    dice, publicadas = _json(MEJORA / "abierto/reglas-grande.json"), _json(MEJORA / "abierto/reglas-grande-congeladas.json").get("reglas", {})
    debe = {"preguntas": PREGUNTAS, "preguntas_qwen4": QWEN4, "tope_fichas": TOPE, "confianza": str(CONFIANZA), "mejora": {"puntos_min": str(MEJORA_MIN), "extremo_bajo_mayor_que": "0"}, "publicas": {"baja_max": str(BAJA_MAX)}}
    if {k: dice.get(k) for k in debe} != debe:
        avisos.append("reglas-grande.json no dice lo mismo que REGLAS-2.md")
    avisos += [f"{n} no es el que se publicó" for n in ("REGLAS-2.md", "reglas-grande.json") if _huella(MEJORA / "abierto" / n) != publicadas.get(n)]
    if (g := carpeta / "examen-grande.meta.json").exists() and _json(g).get("sha256") != _huella(f):
        avisos.append("examen-grande.jsonl no es el que dice examen-grande.meta.json")
    if ajenos := {"abierto.decidir_grande", "abierto.cuentas", "veredicto.estadistica", "banco.gimnasio"} & sys.modules.keys():
        raise SystemExit(f"esta cuenta ya no es independiente: usa {sorted(ajenos)}")

    letra = lambda v, i: "-" if i not in v.dadas else "c" if i in v.cortadas else "1" if v.notas[i] else "0"
    suyas = lambda v: {b: x for b in PARTES if (x := [i for i in de[b] if i in v.preguntas])}
    tareas = lambda v, ids: {t: v.cuenta([i for i in ids if examen[i]["t"] == t]) for t in sorted({examen[i]["t"] for i in ids})}
    decisiones = {x: r[x]["respuesta"] for x in deciden} | {f"9, {k}": x["respuesta"] for k, x in r.get("9", {}).items()}
    return {"que": "qwen4" if qwen4 else "grande", "carpeta": str(carpeta), "decisiones": decisiones, "avisos": avisos, "reglas": r,
            "versiones": {n: {b: v.cuenta(ids) | {"tareas": tareas(v, ids)} for b, ids in suyas(v).items()} for n, v in vs.items()},
            "notas": {"clave": "en el orden del examen: 1 acierta, 0 falla, c cortada, - falta"} | {n: {b: "".join(letra(v, i) for i in ids) for b, ids in suyas(v).items()} for n, v in vs.items()},
            "sha256": {str(g.relative_to(carpeta)): _huella(g) for g in (f, *(v.fichero for v in vs.values() if v.hay))}
                      | {n: _huella(MEJORA / n) for n in ("abierto/REGLAS-2.md", "proxima/correctores2.py", "veredicto/marcar.py", "veredicto/instrucciones.py", "comun/correctores.py")},
            "biblioteca": f"reasoning-gym {reasoning_gym.__version__}", "dudas": DUDAS}


# --- Lo que se ve ---

def num(x: float, decimales=2, signo=False) -> str:
    return f"{x:{'+' if signo else ''},.{decimales}f}".translate(str.maketrans(",.", ".,"))


def ensenar(r: dict) -> str:
    g, vs, signo = r["reglas"], r["versiones"], functools.partial(num, signo=True)
    s = [f"LA OTRA CUENTA · {r['carpeta']} · examen {r['sha256']['examen-grande.jsonl'][:12]}…", ""]
    fila = lambda que, puntos, x, mas="": f"      {que:34s}{'' if puntos is None else signo(puntos):>8s}   de {signo(x['bajo']):>7s} a {signo(x['alto']):>7s}   {mas}"
    if "9" in g:
        b, c, d = g["9"].values()
        entre = lambda x: " o ".join(signo(y["puntos"]) for y in x["casos"].values())
        s += ["  9. ¿Es solo brevedad? (no decide)" + ("" if g["7"]["respuesta"] == SI else "   OJO: la regla 7 no ha dado «sí», así que no hay una mejora clara que explicar"),
              *(f"      {x['pregunta']:40s}{x['respuesta'].upper():19s}{y}" for x, y in (
                  (b, f"breve {entre(b['breve contra el de partida'])}; el enseñado le saca {entre(b['enseñado contra breve'])}"),
                  (c, f"{entre(c['sin ellas'])} sin contar las {c['preguntas donde alguno se cortó']} donde alguno se cortó"),
                  (d, f"{entre(d['si vale también fuera de su sitio'])} si vale fuera de su sitio ({', '.join(f'{NOMBRES[k]} {n}' for k, n in d['bien dichas fuera de su sitio'].items())})")))]
    for x, b, que in (("7", "P", "Mejora"), ("8", "N", "No empeora"), ("15", "P", "Qwen4 mejora")):
        if x in g:
            s.append(f" {x:>2s}. {que}: {g[x]['respuesta'].upper():36s} margen del 95 %{', una cola' if x == '8' else ''}")
            for caso, c in g[x]["casos"].items():
                mas = f" → {c['formula']['respuesta']}" if g[x]["faltan"] else ""
                s += [fila("pregunta a pregunta" if caso == "con todas" else caso, c["puntos"], c["formula"], f"gana {c['gana']} y pierde {c['pierde']} de {num(g[x]['preguntas'], 0)}{mas}"),
                      fila("  remuestreando 10.000 veces", None, c["remuestreo"], f"{'lo mismo' if c['formula']['respuesta'] == c['remuestreo']['respuesta'] else 'CAMBIA'}: {c['remuestreo']['respuesta']}")]
            if "puntos" in (y := g["10"].get(b, {})):
                s.append(fila("  cada tarea, una sola prueba", y["puntos"], y, f"suben {y['suben']} de {y['tareas']}; no decide (regla 10)"))
            if x != "8":
                s += [fila(f"  {k}", y["puntos"], y["formula"], f"{num(y['preguntas'], 0)} preguntas, aportan {signo(y['aporta'])}; no está en las reglas") for k, y in g["de dónde sale"].items()]
            s += [f"      los saldos {g[x]['saldos']}"] if x == "15" else []
    s.append(f" 11. Faltan respuestas: {'NO' if not (n := sum(y['faltan'] for y in g['11'].values())) else f'SÍ, {n}. Arriba están los dos extremos, y solo vale lo que sale igual'}")
    if g.get("sin decidir"):
        s.append("     Sin decidir")
        s += [fila(f"{b}, {PARTES[b]}" + ("" if caso == "con todas" else f" ({caso})"), c["puntos"], c["formula"]) for b, x in g["sin decidir"].items() for caso, c in x.items()]
    if x := g.get("pensando"):
        s += [fila("enseñado contra pensando", c["puntos"], c["formula"], f"en {x['preguntas']} preguntas: " + ", ".join(f"{NOMBRES[n]} {k}" for n, k in x["aciertos en las mismas"].items())) for c in x["enseñado contra pensando"].values()]
    s += ["", f"{'LO QUE SACA CADA UNO':34s}{'aciertos':>22s}{'cortadas':>12s}{'fichas':>9s}{'faltan':>8s}"]
    for p, que in PARTES.items():
        s += [f"  {f'{p}, {que}' if not k else '':26s}{NOMBRES[n]:16s}{x['aciertos']:>5d}{num(x['acierta_%']):>8s} %{num(x['se_corta_%']):>10s} %{num(x['fichas_por_respuesta'], 0):>9s}{x['preguntas'] - x['contestadas']:>8d}"
              for k, (n, x) in enumerate((n, v[p]) for n, v in vs.items() if p in v)]
    a, b = list(vs)[:2]
    s += ["", f"{'POR TAREA':28s}{NOMBRES[a]:>12s}{NOMBRES[b]:>12s}{'diferencia':>13s}{'cortadas':>18s}{'fichas':>18s}"]
    flecha = lambda u, w, k, d: f"{num(u[k], d):>9s} → {num(w[k], d):>5s}"
    s += [f"  {t:26s}{num(u['acierta_%'], 1):>10s} %{num(w['acierta_%'], 1):>10s} %{signo(w['acierta_%'] - u['acierta_%'], 1):>13s}{flecha(u, w, 'se_corta_%', 1)}{flecha(u, w, 'fichas_por_respuesta', 0)}"
          for p in "PN" if p in vs[a] for t, u in vs[a][p]["tareas"].items() if (w := vs[b][p]["tareas"][t])]
    return "\n".join([*s, "", "AVISOS" if r["avisos"] else "Sin avisos.", *(f"  - {x}" for x in r["avisos"])])


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("carpeta", type=Path)
    ap.add_argument("--qwen4", action="store_true", help="el examen de Qwen4: solo la parte P, con qwen4-antes y qwen4-despues (regla 15)")
    ap.add_argument("--salida", type=Path, help="el JSON con todo, también la nota de cada pregunta")
    a = ap.parse_args(argv)
    t = time.time()
    r = contar(a.carpeta, a.qwen4)
    if a.salida:  # antes que la pantalla: si alguien la corta con «head», el fichero ya está
        a.salida.write_text(json.dumps(r, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    print(ensenar(r))
    print(f"\n{time.time() - t:.0f} s{f' · {a.salida}' if a.salida else ' · con --salida F.json se guarda todo'}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
