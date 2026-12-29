"""Respuestas con las formas que de verdad usan los modelos: con negritas, explicaciones, LaTeX o listas en vertical."""

import pytest

from comun.correctores import corregir


def r(corrector, t, **p):
    return corregir({"corrector": corrector, "parametros": p}, t)


@pytest.mark.parametrize("t,bien", [
    ("42", True), ("**42**", True), ("El resultado es 42.", True), ("20 + 22 = 42", True), ("Respuesta: 42 euros", True), ("**Respuesta:** 42", True),
    ("La respuesta final es $\\boxed{42}$.", True), ("Son 42 en total, contando los 3 de antes.\nRespuesta final: 42", True), ("41", False),
    ("Primero 42, pero al final quedan 41", False), ("cuarenta y dos", False), ("4 2", False), ("1.042", False), ("42/2", False), ("-42", False),
])
def test_numeros(t, bien):
    assert r("numero/1", t, respuesta="42").robusta is bien


def test_miles_y_decimales():
    for t in ("1234", "1.234", "1,234", "1 234", "Son 1.234."):
        assert r("numero/1", t, respuesta="1234").robusta, t
    assert r("numero/1", "3,5", respuesta="3.5").estricta and not r("numero/1", "35", respuesta="3.5").robusta
    assert r("numero/1", "0,333", respuesta="0.333", tolerancia="0.0011").estricta and not r("numero/1", "0,34", respuesta="0.333", tolerancia="0.0011").robusta


@pytest.mark.parametrize("t,bien", [
    ("[3, 5, 8]", True), ("La lista queda así: [3, 5, 8].", True), ("3, 5, 8", True), ("Resultado: 3, 5, 8", True), ("```python\n[3, 5, 8]\n```", True),
    ("- 3\n- 5\n- 8", True), ("De [1, 3, 5, 8] quito el 1:\n\n**[3, 5, 8]**", True), ("$[3, 5, 8]$", True), ("[8, 5, 3]", False), ("[3, 5]", False), ("[]", False),
    ("[3, 5, 8]\nNo, mejor: [3, 5]", False), ("(3, 5, 8)", True), ("La lista (sin el 1) es (3, 5, 8).", True), ("Quedan tres números (3 y 5 y 8)", False), ("[3, 5, [8]]", False),
])
def test_listas(t, bien):
    assert r("lista/1", t, respuesta=[3, 5, 8]).robusta is bien, t


def test_listas_especiales():
    assert r("lista/1", "['7', 'a']", respuesta=["7", "a"]).estricta and r("lista/1", "[7, a]", respuesta=["7", "a"]).robusta
    assert not r("lista/1", "[7, A]", respuesta=["7", "a"]).robusta
    assert r("lista/1", "[2, 1]", respuesta=[1, 2], orden=False).estricta and not r("lista/1", "[2, 2]", respuesta=[1, 2], orden=False).robusta
    assert r("lista/1", "2, 2, 3, 7", respuesta=[2, 3, 7], orden=False, unicos=True).robusta and not r("lista/1", "2, 3", respuesta=[2, 3, 7], orden=False, unicos=True).robusta
    assert r("lista/1", "1. casa\n2. perro", respuesta=["casa", "perro"], guiones=True).robusta
    assert r("lista/1", "[[1, 2], [3]]", respuesta=[[1, 2], [3]]).estricta
    g = {"respuesta": ["f", "m", "f"], "alfabeto": ["f", "m"]}
    for t in ("[f, m, f]", "f, m, f", "- casa: f\n- perro: m\n- luz: f", "casa = f, perro = m, luz = f", "casa (f), perro (m), luz (f)"):
        assert r("lista/1", t, **g).robusta, t
    for t in ("f, f, f", "f, m", "casa: f\nperro: f\nluz: f", "femenino"):
        assert not r("lista/1", t, **g).robusta, t


def test_textos():
    p = {"respuesta": ["camiones"], "mayusculas": False, "ultima_palabra": True}
    for t in ("camiones", "Camiones.", "El plural es «camiones».", "sustantivo, plural: camiones", "El plural de camión es **camiones**", "camión → camiones"):
        assert r("texto/1", t, **p).robusta, t
    for t in ("camión", "camiónes", "El plural de camiones es camión"):
        assert not r("texto/1", t, **p).robusta, t
    e = {"respuesta": ["fromal"], "mayusculas": False}
    assert r("texto/1", 'La errata es "fromal" (debería ser "formal").', **e).robusta
    assert not r("texto/1", 'Puede ser "su", "estado", "fromal" o "menor".', **e).robusta, "soltar una lista no es contestar"
    assert r("texto/1", "Había un país.", respuesta=["Había un país."]).estricta
    assert not r("texto/1", "Habia un pais.", respuesta=["Había un país."]).robusta


def test_opciones():
    p = {"opciones": ["alarm_set", "alarm_query", "play_music"], "respuesta": "alarm_set"}
    for t in ("alarm_set", "La intención es `alarm_set`.", "- alarm_set"):
        assert r("opcion/1", t, **p).robusta, t
    for t in ("alarm_query", "alarm_set o alarm_query", "alarm", "alarm_setup", ""):
        assert not r("opcion/1", t, **p).robusta, t


def test_json():
    p = {"respuesta": {"rango": "Ley", "numero_oficial": "1/2012"}}
    b = '{"rango": "Ley", "numero_oficial": "1/2012"}'
    assert r("json/1", b, **p).estricta and r("json/1", f"```json\n{b}\n```", **p).estricta and r("json/1", f"Aquí está:\n{b}\nListo.", **p).robusta
    for t in ('{"rango": "Ley"}', '{"rango": "Ley", "numero_oficial": "1/2013"}', '{"rango": "Ley", "numero_oficial": "1/2012", "otro": 1}', "{rango: Ley}",
              '{"rango": ["Ley"], "numero_oficial": "1/2012"}'):
        assert not r("json/1", t, **p).robusta, t


def test_json_con_trozos_de_frase():
    p = {"respuesta": {"date": "de hoy", "place": "la cocina"}, "sin_articulos": True}
    assert r("json/1", '{"date": "hoy", "place": "cocina"}', **p).robusta and r("json/1", '{"date": "de hoy", "place": "la cocina"}', **p).estricta
    assert not r("json/1", '{"date": "mañana", "place": "cocina"}', **p).robusta and not r("json/1", '{"date": "", "place": "cocina"}', **p).robusta


def test_polinomios():
    p = {"variable": "x", "respuesta": {"2": "6", "1": "-4", "0": "3"}}
    for t in ("6*x**2 - 4*x + 3", "6x² − 4x + 3", "6x^2-4x+3", "f'(x) = 6x^2 - 4x + 3", "La derivada es: $6x^{2} - 4x + 3$", "3 - 4x + 6x^2"):
        assert r("polinomio/1", t, **p).robusta, t
    for t in ("6x^2 + 4x + 3", "6x^2 - 4x", "x", "6x^2 - 4y + 3"):
        assert not r("polinomio/1", t, **p).robusta, t


def test_horas():
    for t in ("17:05", "Son las 17:05.", "17:05 h"):
        assert r("hora/1", t, respuesta="17:05").robusta, t
    assert r("hora/1", "8:05", respuesta="08:05").estricta and not r("hora/1", "5:05", respuesta="17:05").robusta


# --- Formas copiadas de respuestas de verdad de Qwen 3.5 4B a ejercicios del banco (29-12-2026) ---

def test_notas_al_final():
    p = {"respuesta": ["presentando"], "mayusculas": False, "ultima_palabra": True}
    n = "El gerundio del verbo **presentar** es:\n\n**{}**\n\n*Nota: se añade la terminación **-ndo**. Antes se decía {}.*"
    assert r("texto/1", n.format("presentando", "presente"), **p).robusta
    assert not r("texto/1", n.format("presentado", "presentando"), **p).robusta, "la nota no puede arreglar la respuesta"
    assert r("texto/1", "El plural de **nota** es:\n\n**notas**", respuesta=["notas"], mayusculas=False).robusta, "«notas» también puede ser la respuesta"
    assert r("numero/1", "Son **8**.\n\n**Notas sobre la cuenta:**\n\n* La 1 no cuenta.\n* La 2, tampoco.", respuesta="8").robusta
    assert r("numero/1", "Nota: 7", respuesta="7").robusta and r("numero/1", "Son 7.\n\n¿Quieres que mire otras 3?", respuesta="7").robusta
    assert not r("lista/1", "[3, 5]\n\nNota: con el 8 sería [3, 5, 8].", respuesta=[3, 5, 8]).robusta


def test_resultado_en_la_linea_siguiente():
    for t in ("**Resultado:**\nLa subcadena más larga común es:\n**xjjvPd**", "**Respuesta final:**\n\n```\nxjjvPd\n```", "**Respuesta:** La subcadena es **xjjvPd**."):
        assert r("texto/1", t, respuesta=["xjjvPd"]).robusta, t


def test_que_numero_es_el_resultado():
    for t in ("Hay **615** minutos entre las 02:03 y las 12:18.", "Hay 615 minutos entre las 02:03 y las 12:18.", "**615** de los 700 posibles."):
        assert r("numero/1", t, respuesta="615").robusta, t
    assert not r("numero/1", "Hay **614** minutos, no 615.", respuesta="615").robusta
    for t in ("**11110000010₂**", "3602 en base 8 es igual a 11110000010 en base 2.", "$11110000010_2$", "**3602 en base 8 es igual a 11110000010 en base 2.**"):
        assert r("numero/1", t, respuesta="11110000010").robusta, t
    for t in ("Son 8,129 × 10⁻³ km.", "$8.129 \\times 10^{-3}$ km", "8.129*10^-3", "Es **0,008129 km**."):
        assert r("numero/1", t, respuesta="0.008129").robusta, t
    assert not r("numero/1", "8,129 × 10⁻² km", respuesta="0.008129").robusta
    assert r("hora/1", "Las **19:02** es la hora que era 640 minutos antes de las 05:42.", respuesta="19:02").robusta


def test_listas_dichas_de_otra_manera():
    for t in ("1. Miro el 1: no.\n2. Miro el 3: sí.\n\nQuedan 3, 5 y 8.", "Los números son **3**, **5** y **8**.", "De la lista [1, 3, 5, 8] quedan:\n- 3\n- 5\n- 8",
              "De [1, 3, 5, 8] sale:\n\n**(3, 5, 8)**", "[3, 5, 8]\n\n- 3 es primo\n- 5 es primo\n- 8 no es primo", "- **3**\n- **5**\n- **8**"):
        assert r("lista/1", t, respuesta=[3, 5, 8]).robusta, t
    for t in ("Quedan 3, 5 y 9.", "Quedan 3 y 5.", "De [3, 5, 8] sale:\n\n(3, 5)", "De la lista [3, 5, 8] quedan:\n- 3\n- 5"):
        assert not r("lista/1", t, respuesta=[3, 5, 8]).robusta, t
    assert r("lista/1", "Los factores primos de 95 son **5 y 19**.", respuesta=[5, 19]).robusta and r("lista/1", "El único factor primo es **7**.", respuesta=[7]).robusta
    assert r("lista/1", "- **a**utoridad\n- **f**igura", respuesta=["autoridad", "figura"], guiones=True).robusta
    assert r("lista/1", "Las sublistas:\n- [1, 2]\n- [3]", respuesta=[[1, 2], [3]]).robusta


def test_marcas_por_palabra():
    g = {"respuesta": ["f", "m", "f"], "alfabeto": ["f", "m"]}
    tabla = "Género (masculino **m** o femenino **f**):\n\n| Palabra | Género |\n| :--- | :---: |\n| casa | f |\n| perro | m |\n| luz | {} |\n\n**Notas:**\n* Luz: f."
    assert r("lista/1", tabla.format("f"), **g).robusta and not r("lista/1", tabla.format("m"), **g).robusta
    t = "1. **Casa**: **f** (femenino).\n2. **Perro**: **{}** (masculino).\n3. **Luz**: **f**.\n\n**Resumen:**\n* **Femeninos (f):** casa, luz.\n* **Masculinos (m):** perro."
    assert r("lista/1", t.format("m"), **g).robusta and not r("lista/1", t.format("f"), **g).robusta


def test_corrector_desconocido():
    with pytest.raises(ValueError):
        r("otro/9", "x", respuesta="x")
