import pytest

from veredicto import instrucciones
from veredicto.idioma import detectar, otro_alfabeto, otro_idioma
from veredicto.marcar import en_bucle, marcar


def ej(corrector, respuesta, **k):
    return {"corrector": corrector, "parametros": {"respuesta": respuesta, **k}, "idioma": "es", "enunciado": "x"}


@pytest.mark.parametrize("bien,texto,vale", [
    ("7", "7", True), ("7", "3 + 4 = 7", True), ("7", "La suma de 3 y 4 es 7", True), ("7", "Si fuera 5 o 6, daría 7.", True), ("5", "El resultado es 5 (o 5,0)", True),
    ("1/2", "Respuesta: 1/2", True), ("1234", "Respuesta: 1.234", True), ("7", "8", False), ("7", "", False),
    ("7", "Respuesta: 5 o 7", False), ("7", "Respuesta: 5, 7", False), ("7", "Puede ser 5 o quizá 7", False), ("7", "**5** o **7**", False), ("7", "5 y 7", False)])
def test_varias_soluciones_estan_mal(bien, texto, vale):
    assert marcar(ej("numero/1", bien), texto, "eog").laxo is vale


@pytest.mark.parametrize("texto,vale", [("casas", True), ('El plural de "casa" es "casas".', True), ("**casa** o **casas**", False), ("**casas**, **casos**", False)])
def test_varias_palabras(texto, vale):
    assert marcar(ej("texto/1", ["casas"]), texto, "eog").laxo is vale


def test_letra():
    e = ej("letra/1", "B", letras="ABCD")
    assert [marcar(e, t, "largo").laxo for t in ("B", "B.", "La B", "A o B", "C", "")] == [True, True, True, False, False, False]
    assert marcar(e, "B", "largo").estricto and not marcar(e, "B.", "largo").estricto and not marcar(e, "B", "largo").corte


def test_una_respuesta_cortada_no_vale():
    m = marcar(ej("numero/1", "7"), "7", "largo")
    assert (m.estricto, m.laxo, m.corte) == (False, False, True)


def test_bucles():
    assert en_bucle("uno dos " * 60) and en_bucle("a" * 300) and not en_bucle("-" * 300) and not en_bucle("".join(chr(97 + i * i % 26) + str(i) for i in range(200)))


R = lambda i, **a: [{"id": i, "args": a}]


@pytest.mark.parametrize("reglas,bien,mal", [
    (R("punctuation:no_comma"), "sin comas", "con, comas"),
    (R("length_constraints:number_words", relation="at least", num_words=3), "uno dos tres", "uno dos"),
    (R("length_constraints:number_paragraphs", num_paragraphs=2), "a\n***\nb", "a\n\nb"),
    (R("detectable_format:number_bullet_lists", num_bullets=2), "* a\n* b", "* a"),
    (R("detectable_format:title"), "<<titulo>>\nx", "titulo"),
    (R("detectable_format:json_format"), '```json\n{"a": 1}\n```', "{a: 1}"),
    (R("keywords:frequency", relation="less than", keyword="sol", frequency=2), "sol", "sol sol"),
    (R("startend:quotation"), "«hola»", "hola"),
    (R("combination:two_responses"), "a******b", "a******a"),
    (R("detectable_content:postscript", postscript_marker="P.P.D."), "x\nP.P.D. y", "x\nP. y"),
    (R("length_constraints:nth_paragraph_first_word", first_word="fin de semana", num_paragraphs=2, nth_paragraph=1), "Fin de semana x\n\ny", "Final x\n\ny"),
])
def test_reglas_de_instrucciones(reglas, bien, mal):
    assert instrucciones.corregir(reglas, bien, "es", "")[0] and not instrucciones.corregir(reglas, mal, "es", "")[1]


def test_idioma():
    es, en, ca = "el que de la en los por con para una " * 3, "the of and to that with for was this from " * 3, "els amb per aquesta també una dels als què més " * 3
    assert [detectar(x) for x in (es, en, ca)] == ["es", "en", "ca"]
    assert otro_idioma(en, "es") and otro_idioma(ca, "es") and not otro_idioma(es, "es")
    assert not otro_idioma("[1, 2, 3]", "es") and not otro_idioma("the of", "es")  # corto o sin palabras: no cuenta


@pytest.mark.parametrize("texto,enunciado,cuenta", [
    ("La capital es 北京.", "x", True), ("La capital es 北京.", "¿Qué es 北京?", False), ("Es очень fácil", "x", True),
    ("El ángulo αβ mide π/2 → 90°", "x", False), ("¡Hola! 😀 ✅ col·legi € √2 ½", "x", False), ("solo una 字 suelta", "x", False)])
def test_palabras_en_otro_alfabeto(texto, enunciado, cuenta):
    """Una palabra china en medio de una respuesta en español es un fallo del modelo, aunque el resto esté en español."""
    assert otro_alfabeto(texto, enunciado) == cuenta
    assert marcar({**ej("numero/1", 7), "enunciado": enunciado}, texto, "eog").idioma == cuenta
