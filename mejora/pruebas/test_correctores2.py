"""Los correctores de la próxima ronda, contra 1.052 respuestas de verdad. Las leyó y juzgó la misma IA que escribió estos correctores, antes de escribirlos."""

import json
import time
from collections import Counter
from pathlib import Path

import pytest
import test_correctores as de_antes

from comun import correctores
from proxima import correctores2
from proxima.correctores2 import corregir

AQUI = Path(__file__).parent
SIN_REMEDIO = {"erratas.tildes"}  # la respuesta propone varias frases y no hay una sola que se pueda señalar


def r(corrector, t, enunciado="", **p):
    return corregir({"corrector": corrector, "parametros": p, "enunciado": enunciado}, t).robusta


@pytest.fixture(scope="module")
def juzgadas():
    textos = {x["q"]: x for x in map(json.loads, (AQUI.parent / "abierto/medida/revisadas.jsonl").open(encoding="utf-8"))}
    return [(x, {**x, "enunciado": textos[x["q"]]["enunciado"]}, textos[x["q"]]["respuesta"], textos[x["q"]]["t"]) for x in map(json.loads, (AQUI / "juicios.jsonl").open(encoding="utf-8"))]


def test_contra_los_juicios(juzgadas):
    fallos = {c.__name__: Counter() for c in (correctores, correctores2)}
    for x, ej, texto, tipo in juzgadas:
        for c in (correctores, correctores2):
            if (nota := c.corregir(ej, texto).robusta) != x["bien"]:
                fallos[c.__name__][tipo, "vale y no debía" if nota else "no vale y debía"] += 1
    antes, ahora = fallos["comun.correctores"], fallos["proxima.correctores2"]
    assert len(juzgadas) == 1052 and antes.total() == 423
    fuera = {k: n for k, n in ahora.items() if k[0] not in SIN_REMEDIO}
    assert sum(fuera.values()) <= 7 and not [k for k in fuera if k[1] == "vale y no debía"], fuera


@pytest.mark.parametrize("prueba", [n for n in dir(de_antes) if n.startswith("test_") and n != "test_corrector_desconocido"])
def test_lo_que_ya_acertaban(prueba, monkeypatch):
    """Las formas que reconocían los correctores de ahora se siguen reconociendo."""
    monkeypatch.setattr(de_antes, "corregir", corregir)
    f = getattr(de_antes, prueba)
    for m in getattr(f, "pytestmark", []):
        for caso in m.args[1]:
            f(*caso)
    if not getattr(f, "pytestmark", []):
        f()


def test_un_resultado_a_medias_no_es_el_final():
    t = "1. Primer término: $6x$\n    * Resultado: $6$.\n2. Segundo término: $4$\n    * Resultado: $0$.\n\nLa derivada es:\n\n$$ 6x - 4 $$"
    assert r("polinomio/1", t, variable="x", respuesta={"1": "6", "0": "-4"})
    assert r("numero/1", "(Resto: 6)\n\n30 = 5 · 6 + 0\n(Resto: 0)\n\nEl máximo común divisor es **6**.", respuesta="6")
    assert r("numero/1", "Añado un cero al resultado:\n$$7 \\times 3 = 21$$\n\nEl producto es **210**.", respuesta="210")
    assert not r("numero/1", "**Resultado final:** 8\n\nComprobación: 4 + 3 = 7", respuesta="7")


def test_contesta_y_despues_explica():
    p = {"enunciado": "infinitivo: caer\ngerundio:", "respuesta": ["cayendo"], "mayusculas": False, "ultima_palabra": True}
    assert r("texto/1", "El gerundio de **caer** es **cayendo**.\n\nSe forma con la terminación **-iendo** y la raíz **cay-**.", **p)
    assert r("texto/1", "La forma pedida es:\n\n**cayendo**\n\n* **Verbo:** caer\n* **Modo:** indicativo", **p)
    assert not r("texto/1", "El gerundio de **caer** es **caiendo**.\n\nOtros gerundios: leyendo, **cayendo**.", **p)
    assert not r("texto/1", "El gerundio de caer no es **cayendo**, sino **caendo**.\n\nEl gerundio es **caendo**.", **p)
    assert not r("texto/1", "Sale **cayendo**.\n\n**Respuesta:** caendo", **p)
    e = {"respuesta": ["fromal"], "mayusculas": False}
    assert r("texto/1", "La palabra mal escrita es **fromal**.\n\nHay letras cambiadas, ya que la palabra correcta es **formal**.", **e)
    assert not r("texto/1", "La palabra mal escrita es **estado**.\n\nLa palabra correcta sería **fromal**.", **e)


def test_numeros_con_coletilla():
    d = {"enunciado": "Calcule 25 dividido entre 7.", "respuesta": "3"}
    assert r("numero/1", "El cociente es **3** y el resto es **4**.", **d) and r("numero/1", "**Respuesta final:**\nEs **3** con resto **4**.\nEn forma decimal: **3,571**.", **d)
    assert not r("numero/1", "El resultado exacto es **3 4/7**.", **d), "un número mixto no es su parte entera"
    assert r("numero/1", "El cociente es 3 y el resto es **4**.", enunciado="¿Cuál es el resto de 25 entre 7?", respuesta="4")
    assert r("numero/1", "El mayor es 785 y el **segundo valor más grande es 257**.", respuesta="257")
    assert not r("numero/1", "Puede ser **5** o **7**.", respuesta="7") and not r("numero/1", "Puede ser **5** o **7**.", respuesta="5")
    assert r("numero/1", "Hay **2 horas y 3 minutos** (o **123 minutos**).", respuesta="123")


def test_horas_de_doce():
    for t in ("Son las **23:40**, que corresponde a las **11:40 PM**.", "**Respuesta:** serán las **11:40 PM**.", "La hora es **23:40** (o 11:40 de la noche).", "En formato de 24 horas son las **23:40**.\nEn formato de 12 horas: **11:40 PM**."):
        assert r("hora/1", t, respuesta="23:40"), t
    assert not r("hora/1", "Son las **11:40 AM**.", respuesta="23:40") and r("hora/1", "Son las 12:05 AM.", respuesta="00:05")


def test_listas_sin_corchetes():
    t = "La lista es [4, 9, 1, 7].\n\n1. 1\n2. 4\n\n**Resultado final:**\n{}"
    for f in ("1, 4, 7, 9", "**1, 4, 7, 9**", "(1, 4, 7, 9)", "1 4 7 9", "1479", "Los números son: 1, 4, 7 y 9."):
        assert r("lista/1", t.format(f), respuesta=[1, 4, 7, 9]), f
    for f in ("1, 4, 9, 7", "1, 4, 7", "147", "[4, 9, 1, 7]"):
        assert not r("lista/1", t.format(f), respuesta=[1, 4, 7, 9]), f
    assert r("lista/1", "Los factores primos de 129 son:\n**3 y 43**\n\nSe escribe así:\n$$129 = 3 \\times 43$$", respuesta=[3, 43], unicos=True)
    assert r("lista/1", "1. Sin 'a': `['b', 'c']`\n2. Sin 'b': `['a', 'c']`\n3. Sin 'c': `['a', 'b']`", respuesta=[["b", "c"], ["a", "c"], ["a", "b"]])


def test_la_estricta_no_cambia(juzgadas):
    assert all(correctores.corregir(ej, t).estricta == corregir(ej, t).estricta for _, ej, t, _ in juzgadas[::7])
    with pytest.raises(ValueError):
        corregir({"corrector": "otro/9", "parametros": {}, "enunciado": ""}, "x")


@pytest.mark.parametrize("trozo", ["es **", "[1, ", "(1,", "{,", "7, ", "'", "Resultado: ", "a: **b**\n", "1 ", "* "])
def test_nadie_lo_atasca(trozo):
    """Un voluntario puede mandar lo que quiera: 64 KB del mismo trozo se corrigen enseguida."""
    t0 = time.perf_counter()
    for c, p in (("numero/1", {"respuesta": "3"}), ("lista/1", {"respuesta": [1, 2, 3]}), ("texto/1", {"respuesta": ["otra"]}), ("hora/1", {"respuesta": "10:00"}), ("polinomio/1", {"respuesta": {"1": "2"}, "variable": "x"})):
        assert not r(c, (trozo * 65000)[:65000], **p)
    assert time.perf_counter() - t0 < 10
