"""El vigilante tiene que cazar preguntas de examen plantadas a propósito y no molestar a lo que no lo es."""

import pytest

from comun import contaminacion as c
from comun.red import carpeta_datos

HAY = (carpeta_datos() / "examen" / "mgsm_es.tsv").exists()


def ej(t, r=None, **k):
    return {"enunciado": t, "corrector": "numero/1" if r else "texto/1", "parametros": {"respuesta": r}, "procedencia": k}


Q = [{"id": "a", "examen": "x", "texto": "Ana compra 12 manzanas a 3 euros y 7 peras a 2 euros. ¿Cuánto paga en total por toda la fruta?", "respuesta": "50"},
     {"id": "b", "examen": "x", "texto": "despiértame a las nueve de la mañana"}]


def test_reglas_una_a_una():
    v = c.Vigilante(Q)
    assert v.motivo(ej("ANA compra 12 manzanas a 3 euros, y 7 peras a 2 euros; ¿cuanto paga en total por toda la fruta"))
    assert v.motivo(ej("Mira esto: Ana compra 12 manzanas a 3 euros y 7 peras a 2 euros y se va a casa."))
    assert v.motivo(ej("Ann buys twelve apples at three euros and seven pears at two euros. How much?", "50"))
    assert v.motivo(ej("7 peras a 2 euros y 12 manzanas a 3 euros compra Ana. ¿Cuánto paga por toda la fruta en total?"))
    assert v.motivo(ej("despiértame a las nueve de la noche"))
    assert v.motivo(ej("Calcula 14 + 9", "23")) == ""
    assert v.motivo(ej("enciende la luz de la cocina")) == ""


def test_mira_tambien_cada_trozo():
    t = "Frase muy larga del programa que envuelve los datos, con muchas palabras distintas: despiértame a las nueve de la mañana"
    n = t.index("despiértame")
    pr = {"trozos": [[n, 0], [len(t) - n, 1]], "origenes": [{"fuente": "programa"}, {"fuente": "massive"}]}
    assert c.Vigilante(Q).motivo(ej(t, None, **pr))


def test_cifras():
    assert c.cifras("1,200 y 1.200") == {"1200": 2}
    assert c.cifras("three dozen") == c.cifras("tres docenas") == {"3": 1, "12": 1}
    assert c.cifras("cuesta 3,5 euros") == {"3.5": 1}


@pytest.mark.skipif(not HAY, reason="faltan los exámenes descargados (COLMENA_DATOS)")
def test_fugas_plantadas():
    r = c.prueba_de_fugas()
    assert r["bien"], r


@pytest.mark.skipif(not HAY, reason="faltan los exámenes descargados (COLMENA_DATOS)")
def test_una_fuga_bloquea_el_ejercicio():
    from examen_base import datos as d
    v = c.Vigilante.de_examenes()
    for q in [q for q in d.massive() if len(q["pregunta"].split()) > 1][:40] + list(d.mifeval())[:20]:
        assert v.motivo(ej(q["pregunta"])), q
