"""Examen de modelos base: datos, correcciones y estadística."""

import base64
import gzip
import json
import math

import pytest

from comun import estadistica as es
from comun.correctores import corregir, leer_lista, leer_numeros, leer_polinomio, limpia
from comun.idiomas import idioma
from comun.red import carpeta_datos
from examen_base import comparar as co
from examen_base import trabajo_hf as th
from examen_base.instrucciones import REGLAS, cumple, frases, palabras

HAY = (carpeta_datos() / "examen" / "mifeval_es.jsonl").exists()


def orden(o, t, **d):
    return cumple({"ordenes": ["es:" + o], "datos": [d]}, t)[0]


def test_ordenes_una_a_una():
    casos = [
        ("punctuation:no_comma", "Hola a todos", "Hola, a todos", {}),
        ("detectable_format:title", "<<mi título>>\nTexto", "mi título", {}),
        ("detectable_format:number_bullet_lists", "* uno\n* dos", "* uno", {"num_bullets": 2}),
        ("detectable_format:json_format", '```json\n{"a": 1}\n```', "{a: 1}", {}),
        ("length_constraints:number_words", "uno dos tres", "uno", {"relation": "al menos", "num_words": 3}),
        ("length_constraints:number_sentences", "Una frase. Otra frase.", "Una. Dos. Tres.", {"relation": "como máximo", "num_sentences": 2}),
        ("length_constraints:number_paragraphs", "a\n***\nb", "a\nb", {"num_paragraphs": 2}),
        ("length_constraints:nth_paragraph_first_word", "Hola\n\nPara empezar", "Hola\n\nEmpezar", {"num_paragraphs": 2, "nth_paragraph": 2, "first_word": "Para"}),
        ("change_case:spanish_capital", "EL PERRO DE LA CASA COME", "El perro de la casa come", {}),
        ("change_case:spanish_lowercase", "el perro de la casa come", "El perro de la casa come", {}),
        ("change_case:capital_word_frequency", "ESTO ES bueno", "esto es bueno", {"capital_relation": "al menos", "capital_frequency": 2}),
        ("special_character:tildes", "camión y café", "camion y cafe", {"relation": "al menos", "num_words": 2}),
        ("special_character:enie", "niño y año", "niño", {"let_frequency": 2}),
        ("special_character:dieresis", "pingüino", "pinguino", {"let_frequency": 1}),
        ("detectable_format:multiple_sections", "Sección 1\na\nSección 2\nb", "Sección 1", {"section_spliter": "Sección", "num_sections": 2}),
        ("detectable_format:number_highlighted_sections", "*uno* y *dos*", "*uno*", {"num_highlights": 2}),
        ("detectable_format:constrained_response", "Quizás.", "Puede ser", {}),
        ("detectable_content:number_placeholders", "[nombre] y [calle]", "nombre", {"num_placeholders": 2}),
        ("detectable_content:postscript", "Adiós\nP.D. vuelvo", "Adiós", {"postscript_marker": "P.D."}),
        ("keywords:existence", "El ADN manda", "Nada", {"keywords": ["ADN"]}),
        ("keywords:frequency", "éxito", "éxito y éxito", {"relation": "como máximo", "keyword": "éxito", "frequency": 1}),
        ("keywords:forbidden_words", "Todo bien", "Los gastos suben", {"forbidden_words": ["gastos"]}),
        ("keywords:letter_frequency", "fofo", "perro", {"let_relation": "al menos", "letter": "f", "let_frequency": 2}),
        ("language:response_language", "The house is on the hill and it is big", "La casa está en la colina y es grande", {"language": "en"}),
        ("startend:end_checker", "Eso es todo. Un saludo.", "Un saludo a todos", {"end_phrase": "Un saludo"}),
        ("startend:quotation", '"hola"', "hola", {}),
        ("punctuation:question_marks", "¿Qué tal?", "Qué tal?", {}),
        ("punctuation:exclamation_marks", "¡Bien!", "Bien!", {}),
        ("combination:two_responses", "una\n******\notra", "una", {}),
        ("combination:repeat_prompt", "Crea un poema. Aquí va", "Aquí va", {"prompt_to_repeat": "Crea un poema."}),
    ]
    assert {c[0] for c in casos} == set(REGLAS), "falta probar alguna regla"
    for o, bien, mal, d in casos:
        assert orden(o, bien, **d), o
        assert not orden(o, mal, **d), o
        assert not orden(o, "  ", **d), o


def test_contar():
    assert palabras("bien-estar, 3 gatos") == ["bien-estar", "3", "gatos"]
    assert frases("El Sr. López vino. ¿Sí? Cuesta 3.5 euros.") == 3
    assert idioma("la casa de mi abuela está en el pueblo") == "es" and idioma("il cane è nella casa della nonna") == "it"


@pytest.mark.parametrize("t,v", [("1.234", {"1234", "1.234"}), ("1,234", {"1234", "1.234"}), ("3,5", {"3.5"}), ("1.234,5", {"1234.5"}), ("-7", {"-7"}), ("3/4", {"3/4"}), ("12.345.678", {"12345678"})])
def test_numeros_a_la_espanola(t, v):
    from fractions import Fraction
    assert leer_numeros(t) == {Fraction(x) for x in v}


def test_no_se_ejecuta_nada():
    assert leer_lista("[__import__('os').system('id')]") is None
    assert leer_lista("[" * 5000) is None
    assert leer_polinomio("__import__('os')", "x") is None
    e = {"corrector": "numero/1", "parametros": {"respuesta": "4"}}
    assert not corregir(e, "2+2").robusta and corregir(e, "2 + 2 = 4").robusta
    assert not corregir(e, "4 " * 40000).robusta, "más de 64 KB no se lee"


def test_limpia():
    assert limpia("El resultado es 4") and not limpia("答案是 4") and not limpia("x" * 4000)
    assert not limpia("The result of this step is that we have the number and then we need to add it to the list")


def test_mcnemar_y_holm():
    a, b = [True] * 10 + [False] * 2, [False] * 10 + [True] * 2
    assert es.mcnemar(a, b) == (10, 2, pytest.approx(0.0385742, abs=1e-6))
    assert es.mcnemar([True], [True])[2] == 1.0
    assert es.holm({"a": 0.01, "b": 0.04, "c": 0.03}) == {"a": pytest.approx(0.03), "c": pytest.approx(0.06), "b": pytest.approx(0.06)}


def test_t_de_student():
    # valores de tabla: t con 99 grados de libertad
    assert es.p_t(2.626, 99) == pytest.approx(0.005, abs=5e-5)
    assert es.p_t(1.984, 99) == pytest.approx(0.025, abs=5e-5)
    assert es.p_t(0, 10) == pytest.approx(0.5)
    assert es.p_t(-2.626, 99) == pytest.approx(0.995, abs=5e-5)


def test_prueba_por_tipos():
    r = es.prueba_por_tipos([0.05 + 0.02 * math.sin(i) for i in range(60)], vueltas=2000)
    assert r["p"] < 1e-6 and r["p_signos"] < 0.001 and r["ganancia"] == pytest.approx(0.05, abs=0.01)
    r = es.prueba_por_tipos([(-1) ** i * 0.1 for i in range(60)], vueltas=2000)
    assert 0.4 < r["p"] < 0.6 and r["p_signos"] > 0.3
    assert es.prueba_por_tipos([0.0] * 10, vueltas=100)["p"] == 1.0


def _resultado(tmp, nombre, bien, examen="e" * 8, sha="s"):
    r = tmp / f"{nombre}.jsonl"
    fs = [{"cabecera": 1, "nombre": nombre, "modelo_sha256": sha + nombre, "examen_sha256": examen, "procesador": "x", "carga_al_empezar": 0}]
    fs += [{"id": str(i), "bloque": "problemas" if i % 2 else "conocimiento", "bien": b, "estricta": b, "fin": "stop", "entrada": 10, "salida": 20,
            "ms_entrada": 5, "ms_salida": 1000, "segundos": 1.0, "cpu": 4.0} for i, b in enumerate(bien)]
    r.write_text("\n".join(map(json.dumps, fs)) + "\n")
    return r


def test_comparar(tmp_path):
    a = _resultado(tmp_path, "a", [i % 3 != 0 for i in range(90)])
    b = _resultado(tmp_path, "b", [i % 3 == 1 for i in range(90)])
    inf = co.comparar(co.leer([a, b]))
    x = inf["parejas"][0]
    assert (x["solo_a"], x["solo_b"]) == (30, 0) and x["p"] < 1e-6 and x["intervalo"][1] < 0 and x["p_holm"] == x["p"]
    assert inf["modelos"]["a"]["fichas_por_segundo"] == pytest.approx(20) and inf["modelos"]["a"]["julios_por_acierto_estimados"] > 0
    t = co.informe(inf, "Solo es una muestra.")
    assert "PROVISIONAL" in t and "estimación" in t
    with pytest.raises(SystemExit):
        co.leer([a, _resultado(tmp_path, "c", [True], examen="otro")])
    with pytest.raises(SystemExit):
        co.leer([a, a])


def test_respuestas_cortadas(tmp_path):
    """Una respuesta cortada se corrige como quedó, y el informe enseña la nota que saldría si contara como fallo."""
    a, b = _resultado(tmp_path, "a", [True] * 40), _resultado(tmp_path, "b", [True] * 40)
    fs = [json.loads(l) for l in a.read_text().splitlines()]
    for f in fs[1:21]:  # 10 problemas y 10 de conocimiento
        f["fin"] = "length"
    a.write_text("\n".join(map(json.dumps, fs)) + "\n")
    ms = co.leer([a, b])
    inf, duro = co.comparar(ms), co.comparar(co.si_cortadas_fallan(ms))
    assert inf["modelos"]["a"]["cortadas"] == {"problemas": [10, 10]} and inf["modelos"]["b"]["cortadas"] == {"problemas": [0, 0]}
    assert inf["modelos"]["a"]["compuesta"] == 1 and duro["modelos"]["a"]["por_bloque"]["problemas"]["aciertos"] == 10
    assert duro["modelos"]["a"]["por_bloque"]["conocimiento"]["aciertos"] == 20, "solo cuenta en respuestas largas"
    assert all(f["bien"] for f in ms["a"]["filas"].values()), "la cuenta dura no puede tocar los datos"
    t = co.informe(inf, "", "", duro)
    assert "10 de 20 | 10 |" in t and "Respuestas cortadas" in t and "Respuestas cortadas" not in co.informe(inf, "")


def test_regla_para_cambiar_de_modelo(tmp_path):
    def dec(actual, otro):
        fs = [_resultado(tmp_path, "actual", actual), _resultado(tmp_path, "otro", otro)]
        for f in fs:
            f.write_text(f.read_text() + json.dumps({"pie": 1, "memoria_maxima": 3_000_000_000}) + "\n")
        inf = co.comparar(co.leer(fs))
        assert co.decidir(inf, "actual")["otro"] == co.decidir(co.comparar(co.leer(fs[::-1])), "actual")["otro"], "no puede depender del orden"
        return co.decidir(inf, "actual")["otro"]
    mitad = [i % 4 < 2 for i in range(400)]
    assert dec(mitad, [i % 4 < 3 for i in range(400)])["cambiar"]
    assert not dec(mitad, mitad)["cambiar"] and not dec([i % 4 < 3 for i in range(400)], mitad)["cambiar"]
    poco = dec(mitad, [m or i in (2, 3) for i, m in enumerate(mitad)])
    assert not poco["cambiar"] and not poco["condiciones"]["gana 3 puntos o más"]
    # gana mucho en un bloque pero se hunde en el otro
    assert not dec(mitad, [i % 2 == 1 for i in range(400)])["condiciones"]["ningún bloque puede perder más de 3 puntos"]


def test_trabajo_hf_no_lleva_claves(monkeypatch, capsys):
    monkeypatch.setenv("HF_TOKEN", "clave-secreta")
    assert th.main(["lanzar", "--cuenta", "org", "--repo", "alguien/colmena", "--commit", "a" * 40, "--ensayo"]) == 0
    s = capsys.readouterr().out
    assert "clave-secreta" not in s and "timeoutSeconds" in s and "a" * 40 in s
    with pytest.raises(SystemExit):
        th.main(["lanzar", "--cuenta", "org", "--repo", "alguien/colmena", "--commit", "main; rm -rf /", "--ensayo"])
    with pytest.raises(SystemExit):
        th.main(["lanzar", "--cuenta", "org", "--repo", "", "--commit", "a" * 40, "--ensayo"])


def test_trabajo_hf_recoge():
    b = base64.b64encode(gzip.compress("hola\n".encode())).decode()
    reg = "\n".join(["data: " + json.dumps({"data": x}) for x in ("ruido", th.MARCA, b[:10], b[10:], "FIN-" + th.MARCA)])
    assert th.sacar(reg) == "hola\n"
    assert th.sacar(f"ruido\n{th.MARCA}\n{b}\nFIN-{th.MARCA}\n") == "hola\n"


@pytest.mark.skipif(not HAY, reason="faltan los exámenes descargados (COLMENA_DATOS)")
def test_preguntas_reales():
    from examen_base import datos as d
    qs = [q for b, n in {"conocimiento": 60, "lectura": 10, "problemas": 10, "instrucciones": 115}.items() for q in d.BLOQUES[b](n)]
    assert len({q["id"] for q in qs}) == len(qs) == 195
    assert len({q["id"].split("/")[1] for q in qs if q["bloque"] == "conocimiento"}) == 57, "no está equilibrado por materias"
    for q in qs:
        if q["corrector"] == "instrucciones/1":
            assert all(o.split(":", 1)[1] in REGLAS for o in q["parametros"]["ordenes"])
        elif q["corrector"] == "opcion/1":
            assert corregir(q, q["parametros"]["respuesta"]).estricta
        else:
            assert corregir(q, "Respuesta: " + q["parametros"]["respuesta"]).robusta
