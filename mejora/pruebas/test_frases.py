"""Controles automáticos de las traducciones: lo que cambia el sentido o añade cosas no puede pasar."""

import pytest

from banco.frases import ES, ORIGEN, Frases, _limpiar, _partir, controles, recuperar_huecos
from comun.ficheros import leer_jsonl

EN = "In this task, you are given inputs i and A, where i is an integer and A is a list like [1,2,3]. You need to output the first i elements of A."
BIEN = "En esta tarea se te dan las entradas i y A, donde i es un entero y A es una lista como [1, 2, 3]. Debes devolver los primeros i elementos de A."


@pytest.mark.parametrize("es,pasa", [
    (BIEN, True),
    (EN, False),  # sin traducir
    ("", False),
    (BIEN.replace("[1, 2, 3]", "[1, 2, 4]"), False),  # cambia un número
    (BIEN.replace(" como [1, 2, 3]", ""), False),  # pierde el ejemplo
    (BIEN.replace("primeros i elementos", "primeros elementos"), False),  # pierde una variable
    (BIEN + " Aquí tienes la traducción que me has pedido, espero que te sirva de ayuda para tu trabajo y para todos tus proyectos de hoy.", False),
    ("**" + BIEN + "**", False),  # formato añadido
    (BIEN + "\nListo.", False),
])
def test_controles(es, pasa):
    assert (controles(EN, es) == []) is pasa, controles(EN, es)


def test_controles_de_plantillas():
    en = "Calculate the remainder when {p} is divided by {q}."
    assert controles(en, "Calcula el resto cuando {p} se divide por {q}.") == []
    assert controles(en, "Calcula el resto cuando {p} se divide por {p}.") and controles(en, "Calcula el resto de la división.")


def test_arreglos_mecanicos():
    en = 'If every integer is odd then an empty list ("[]") should be returned. Round to 3 decimals.'
    es = recuperar_huecos(en, 'Si todos los enteros son impares, se debe devolver una lista vacía ([""]). Redondee a tres decimales.')
    assert '("[]")' in es and controles(en, es) == []
    assert controles(en, es.replace('"[]"', "")) and controles(en, es.replace("tres", "varios"))
    assert recuperar_huecos(en, es.replace('"[]"', '["[]"]')) == es
    assert recuperar_huecos("List the prime factors of {integer}.", "Liste los factores primos de {entero}.") == "Liste los factores primos de {integer}."
    assert recuperar_huecos("Solve {a} for {b}.", "Resuelva {x} para {y}.") == "Resuelva {x} para {y}.", "con dos huecos cambiados no se adivina"


def test_limpiar_y_partir():
    assert _limpiar('"Hola a todos"') == "Hola a todos" and _limpiar('"a" y "b"') == '"a" y "b"'
    assert _partir("Primera frase. Segunda frase. i va siempre antes.") == ["Primera frase.", "Segunda frase.", "i va siempre antes."]


def test_todas_las_frases_tienen_origen_completo():
    fs = leer_jsonl(ORIGEN)
    assert len(fs) > 100
    for f in fs:
        assert f["licencia"] == "Apache-2.0" and f["quien"] == "personas" and f["url"].startswith("https://") and len(f["sha256_origen"]) == 64, f["id"]


@pytest.mark.skipif(not ES.exists(), reason="todavía no hay traducciones")
def test_frases_listas_pasan_los_controles():
    f = Frases()
    for k, x in f.todas.items():
        if x["traduccion"]:
            assert controles(x["texto"], x["es"]) == [], k
            assert len(x["traduccion"]["modelo_sha256"]) == 64
