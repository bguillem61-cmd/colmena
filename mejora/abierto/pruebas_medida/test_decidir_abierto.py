import copy
from fractions import Fraction as F

import mundo
import pytest

from abierto import decidir
from comun.ficheros import guardar_json, leer_json, leer_jsonl, guardar_jsonl

SI, NO, NADA = decidir.SI, decidir.NO, decidir.NADA


def juzgar(carpeta, **k):
    mundo.crear(carpeta, **k)
    x = decidir.decidir(carpeta)
    return x, {r["regla"]: r["sale"] for r in x["reglas"]}


# --- Mundos inventados con la respuesta conocida ---

def test_todo_sale_bien(tmp_path):
    """La red de 4 mejora 18 puntos, la sola 19, y cada equipo suma."""
    x, r = juzgar(tmp_path, semilla=1)
    assert x["datos"]["problemas"] == [] and x["resuelto"] == SI
    assert r == {8: SI, "8 bis": SI, 9: SI, 10: SI, 12: SI, 13: SI, 14: SI, 15: SI, "17 y 18": SI}
    q = x["pequena"]
    assert q["elegido"] == "metodo-aprender" and set(q["metodos"]) == {"metodo-aprender", "metodo-cuaderno", "metodo-grande"}
    t = decidir.informe(x)
    assert "DATOS INVENTADOS" in t and "¿Está resuelto? Sí" in t and "nota estricta" in t.lower() and "no son de personas distintas" in t


def test_nada_mejora(tmp_path):
    x, r = juzgar(tmp_path, ganan=dict.fromkeys(mundo.GANAN, 0), semilla=2)
    assert r[8] == NO and r[9] in (NO, NADA) and r[10] == NADA and r[13] != SI and x["resuelto"] == NO
    assert ("equivale a votar" in decidir.informe(x) or "llega a la mejora" in decidir.informe(x)) == (x["comparacion"]["contra_base"]["red4"].media > 0)
    assert all(m["descartado"] or m["mejora"] < 4 for m in x["pequena"]["metodos"].values())


def test_mas_equipos_no_ayudan(tmp_path):
    """Si 4 equipos quedan por debajo de 1, la respuesta es «no». Si quedan iguales, puede faltar seguridad, pero nunca sale «sí»."""
    _, r = juzgar(tmp_path / "peor", ganan={"red1": 18, "red2": 16, "red4": 14}, suerte=0.3, semilla=3)
    assert r[8] == SI and r[9] == NO
    _, r = juzgar(tmp_path / "igual", ganan={"red1": 15, "red2": 15, "red4": 15}, suerte=0.3, semilla=3)
    assert r[9] in (NO, NADA)


def test_la_red_conserva_la_mitad(tmp_path):
    x, r = juzgar(tmp_path, ganan={"red1": 4, "red2": 7, "red4": 11, "sola": 24}, suerte=0.5, semilla=4)
    assert r[8] == SI and r[9] == SI and r[10] == NO and x["resuelto"] == NO


def test_la_sola_no_mejora(tmp_path):
    """Testigo: sin una máquina sola que mejore, no hay a qué acercarse, aunque la red vaya bien."""
    x, r = juzgar(tmp_path, ganan={"sola": 1}, suerte=0.5, semilla=5)
    assert r[8] == SI and r[10] == NADA and x["resuelto"] == NADA and "regla 11" in next(y["porque"] for y in x["reglas"] if y["regla"] == 10)


def test_pierde_en_lo_publico(tmp_path):
    x, r = juzgar(tmp_path, publicas=-12.0, suerte=0.5, semilla=6)
    assert r[12] == NO and set(next(y for y in x["reglas"] if y["regla"] == 12)["por_separado"]) == {"prueba0", "prueba1", "prueba2"}


def test_la_frase_breve_gana(tmp_path):
    _, r = juzgar(tmp_path, ganan={"base-breve": 30}, semilla=7)
    assert r[8] == SI and r[13] == NO


# --- Datos que faltan o están mal ---

def test_una_sola_repeticion_no_decide(tmp_path):
    x, r = juzgar(tmp_path, reps=(4,), semilla=8)
    assert {r[k] for k in (8, 9, 10, 13)} == {NADA} and x["resuelto"] == NADA


def test_sin_la_red_de_2(tmp_path):
    x, r = juzgar(tmp_path, sin_red2=(4, 5, 6), semilla=1)
    assert r[8] == SI and r[9] == NADA and x["resuelto"] == NADA and "Falta la red de 2" in next(y["porque"] for y in x["reglas"] if y["regla"] == 9)


def test_datos_estropeados(tmp_path):
    mundo.crear(tmp_path, semilla=1)
    f = tmp_path / "respuestas" / "5-red4.jsonl"
    buenas = leer_jsonl(f)
    for mal, dice in ((buenas[1:], "faltan 1"), (buenas + buenas[:1], "1 respuestas repetidas"), ([{**buenas[0], "fichas": 5000}, *buenas[1:]], "datos imposibles"), ([{**buenas[0], "q": "9-1"}, *buenas[1:]], "de otra pregunta"),
                      ([{"q": "5-0000"}, *buenas[1:]], "mal escritas")):
        guardar_jsonl(f, mal)
        x = decidir.decidir(tmp_path)
        assert any(dice in p and "5-red4" in p for p in x["datos"]["problemas"]) and ("red4", 5) not in x["datos"]["notas"], dice
    guardar_jsonl(f, buenas)
    e = tmp_path / "examen-5.jsonl"
    guardar_jsonl(e, leer_jsonl(e)[1:])
    assert "examen-5.jsonl: no es el que se fabricó" in decidir.decidir(tmp_path)["datos"]["problemas"]


# --- Entrar y salir, mentiroso y velocidad ---

@pytest.mark.parametrize("donde,cambio,regla,sale", [
    (("entrar_salir", 0), {"paro_max_minutos": 2.5}, 14, NO), (("entrar_salir", 0), {"mismo_sha256": False}, 14, NO), (("entrar_salir", 0), {"trozos_perdidos": None}, 14, NADA),
    (("mentiroso",), {"pagado_falso": 1}, 15, NO), (("mentiroso",), {"trozos_falsos": 29}, 15, NO), (("mentiroso",), {"trozos_falsos": 28}, 15, SI), (("mentiroso",), {"repaso": 0.2, "trozos_falsos": 14}, 15, NO),
    (("mentiroso",), {"honrados_acusados": 1}, 15, NO), (("mentiroso",), {"marca": [7, 300]}, 15, NO), (("mentiroso",), {"marca": None}, 15, NADA), (("sin_defensas",), {"marca": [20, 300]}, 15, NADA),
    (("velocidad",), {"escribe": 1900}, "17 y 18", NO)])
def test_hechos(donde, cambio, regla, sale):
    h = copy.deepcopy(mundo.BIEN)
    x = h
    for p in donde:
        x = x[p]
    x.update(cambio)
    assert {r["regla"]: r["sale"] for r in decidir.de_los_hechos(h, {})}[regla] == sale
    assert {r["sale"] for r in decidir.de_los_hechos({}, {})} == {NADA}  # sin medir no se decide


# --- Votar ---

def test_voto():
    v = lambda *xs: decidir.voto([{"bien": x is True, "dice": None if x is True else x} for x in xs])
    assert [v(True), v("a"), v(True, "a"), v(True, "a", "a"), v(True, True, "a"), v(True, "a", "b"), v("a", "b", "c"), v(True, True, "a", "a", "b", "b")] == [1, 0, F(1, 2), 0, 1, F(1, 3), 0, F(1, 3)]
    assert v(True, None, None) == 1 and v(None, None) == 0  # las cortadas o sin resultado no votan


def test_carpetas_como_las_deja_examen(tmp_path):
    """Una carpeta con respuestas.jsonl y votos.jsonl da lo mismo que un solo fichero."""
    por_q = {str(i): {"q": str(i), "b": "P", "g": "g", "max": 1024, "ej": {"enunciado": "x", "idioma": "es", "corrector": "numero/1", "parametros": {"respuesta": "7"}}} for i in range(3)}
    filas = [{"q": q, "a": a, "texto": t, "fichas": 2, "fin": "eog", "lectura": 5, "laxo": True} for q, ts in (("0", "7777"), ("1", "9887"), ("2", "9599")) for a, t in enumerate(ts)]
    guardar_jsonl(tmp_path / "4-base" / "respuestas.jsonl", [x for x in filas if x["a"] == 0])
    guardar_jsonl(tmp_path / "4-base" / "votos.jsonl", [x for x in filas if x["a"] > 0])
    guardar_jsonl(tmp_path / "4-base.jsonl", filas)
    a, b = (decidir.leer_version(tmp_path / n, por_q, set(por_q)) for n in ("4-base", "4-base.jsonl"))
    assert a[1] == b[1] == [] and decidir.resumir(a[0], por_q) == decidir.resumir(b[0], por_q)
    v = decidir.resumir(a[0], por_q)["votos"]  # las notas que trae el fichero no se creen: la 2 trae «laxo» y está mal
    assert v[3]["nota"] == F(100, 3) and v[2]["nota"] == F(100, 3) and v[1]["nota"] == F(100, 3)


def test_reglas_y_numeros_dicen_lo_mismo():
    """Cada número de reglas.json tiene que estar escrito en REGLAS.md."""
    t, r = (decidir.AQUI / "REGLAS.md").read_text(encoding="utf-8"), decidir.R
    for x in ("1.960", "1.500", "2.291", "1.024", "30 minutos", "120", "15 minutos", "dos tercios", "votando entre 3", "votando entre 2", "25 grupos", "12 minutos", "2 minutos", "5 minutos", "29 trozos", "antes de 14", "2 % de 300", "10 %", "6,5", "1.500 fichas", "2.000 fichas", "3.000", "3,5 dólares", "95 %"):
        assert x in t, x
    assert r["mentiroso"]["trozos_falsos_max"] == {"0.1": 28, "0.2": 13} and r["claramente"] == "3" and r["conserva"] == "2/3" and r["no_pierde"] == "2"
    assert leer_json(decidir.AQUI / "rivales.json")["breve"]["texto"] in t.replace("\n  ", " ")


def test_congelar(tmp_path):
    assert decidir.main(["--congelar", str(tmp_path / "c.json")]) == 0
    assert {"REGLAS.md", "reglas.json", "decidir.py"} <= set(leer_json(tmp_path / "c.json")["reglas"])
    guardar_json(tmp_path / "hechos.json", {})
    assert decidir.main([str(tmp_path)]) == 0 and leer_json(tmp_path / "veredicto.json")["resuelto"] == NADA  # carpeta vacía: nada que decidir
