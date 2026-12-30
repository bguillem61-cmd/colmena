from fractions import Fraction

import pytest

from abierto import bolsa, calibrar
from abierto import examen_nuevo as ex
from banco.construir import apartado
from comun.ficheros import guardar_jsonl, leer_json

AZAR = bytes(range(32))
CLASE = {"categoria": "c", "niveles": [1]}
TIPOS = {"tope": 512, "practica": {t: {**CLASE, "grupo": g, "nivel": 1} for t, g in (("verbo.participio", "a"), ("entero.mcm", "b"), ("contar.letra", "c"))},
         "reservados": {t: {**CLASE, "grupo": g, "nivel": 1} for t, g in (("cuenta.suma", "s"), ("cuenta.resta", "s"), ("nombre.plural", "n"))}}


def enunciados(filas):
    return [f.get("ej", f)["enunciado"] for f in filas]


def test_examenes_y_bolsa_no_se_pisan():
    e1, e2 = (ex.examen(AZAR, k, TIPOS, cuantas={"P": 24, "H": 12}) for k in (1, 2))
    b, _ = bolsa.bolsa(AZAR, TIPOS["practica"], 300, vigilar=False)
    todo = [enunciados(x) for x in (e1, e2, b)]
    assert [len(x) for x in todo] == [36, 36, 300] == [len(set(x)) for x in todo]
    assert not set(todo[0]) & set(todo[1]) and not set(todo[2]) & set(todo[0] + todo[1])
    # Y no es suerte: cada ejercicio solo puede caer en un sitio.
    for k, e in ((1, e1), (2, e2)):
        assert all(ex.hueco(f["ej"]["enunciado"]) == k and (f["b"] == "H" or apartado(f["ej"])) for f in e)
    assert not any(map(apartado, b))


def test_el_mismo_azar_da_el_mismo_examen():
    c = {"P": 9, "H": 6}
    assert ex.examen(AZAR, 3, TIPOS, cuantas=c) == ex.examen(AZAR, 3, TIPOS, cuantas=c) != ex.examen(bytes(32), 3, TIPOS, cuantas=c)
    with pytest.raises(ValueError):
        ex.examen(AZAR, 0, TIPOS, cuantas=c)  # el hueco 0 es el de calibrar
    fs = ex.examen(AZAR, 3, TIPOS, cuantas=c)
    assert [f["q"] for f in fs] == [f"3-{f['b']}-{i:04d}" for i, f in enumerate(fs, 1)] and len({f["t"] for f in fs[:6]}) > 1  # mezcladas
    assert all(f["max"] == 512 and "semilla" not in f["ej"] and f["s"] for f in fs)


def test_quien_contesta_no_ve_la_solucion_ni_el_tipo():
    fs = ex.examen(AZAR, 5, TIPOS, cuantas={"P": 6, "H": 4}) + [{"q": "N-x-1", "max": 1, "letras": "ABCD", "ej": {"enunciado": "e", "idioma": "es", "corrector": "letra/1", "parametros": {"respuesta": "B"}}}]
    r = ex.sin_solucion(fs)
    assert len(r) == 11 and all(set(x) <= {"q", "enunciado", "idioma", "max", "letras"} for x in r) and [x["letras"] for x in r if "letras" in x] == ["ABCD"]


def test_reparto_por_grupos_y_tipos_agotados():
    e = ex.examen(AZAR, 4, TIPOS, cuantas={"P": 60, "H": 20})
    por = lambda b, x: {v: sum(f["b"] == b and f[x] == v for f in e) for v in {f[x] for f in e if f["b"] == b}}
    assert por("H", "g") == {"s": 10, "n": 10} and sorted(por("H", "t").values()) == [5, 5, 10]  # lo mismo de cada grupo
    p = por("P", "t")
    assert sum(p.values()) == 60 and p["verbo.participio"] < 20 < p["entero.mcm"]  # hay pocos participios: los demás ponen lo que falta
    with pytest.raises(RuntimeError, match="no quedan ejercicios"):
        ex.pedir("P", {"verbo.participio": TIPOS["practica"]["verbo.participio"]}, 50, AZAR, 1)


# --- Calibrar ---

LADOS = {"practica": {"x": {"categoria": "c", "grupo": "g", "niveles": [1, 2, 3]}, "y": {"categoria": "c", "grupo": "h", "niveles": [1]}},
         "reservados": {"z": {"categoria": "c", "grupo": "i", "niveles": [1, 2]}}}


def medidas(x=(30, 15, 6), y=(31,), z=(3, 12), cortes=0):
    return {t: {str(v + 1): {"512": [n, cortes, 32], "1024": [min(32, n + 2), 0, 32]} for v, n in enumerate(ns)} for t, ns in (("x", x), ("y", y), ("z", z))}


def test_elegir_tipos_y_niveles():
    """x: 100, 53 y 25 %: se examina en el 2 y se practica en el 2 y el 3. y: 100 %: fuera. z: 16 y 44 %: el 2, y se practicaría en los dos."""
    d = calibrar.elegir(LADOS, medidas())
    assert d["tope"] == 1024 and set(d["practica"]) == {"x"} and d["practica"]["x"]["nivel"] == 2 and d["practica"]["x"]["niveles"] == [2, 3]
    assert d["reservados"]["z"]["nivel"] == 2 and d["reservados"]["z"]["niveles"] == [1, 2] and "OJO" in calibrar.resumen(d)
    assert d["practica"]["x"]["acierto"] == "17/32" and d["cortes"] == {"practica": "0/32", "reservados": "0/32"}
    with pytest.raises(SystemExit, match="y: faltan respuestas"):
        calibrar.elegir(LADOS, {**medidas(), "y": {}})


def test_medir_respuestas():
    ej = {"corrector": "numero/1", "enunciado": "2 + 2 =", "idioma": "es", "parametros": {"respuesta": "4"}}
    filas = [{"q": str(i), "b": "P", "t": "x", "n": 1, "ej": ej} for i in range(4)]
    r = [{"q": "0", "texto": "4", "fichas": 3, "fin": "eog"}, {"q": "1", "texto": "5", "fichas": 3, "fin": "eog"}, {"q": "2", "texto": "4", "fichas": 700, "fin": "eog"}, {"q": "3", "texto": "4", "fichas": 1024, "fin": "largo"}]
    assert calibrar.medir(filas, r)["x"]["1"] == {"512": [1, 2, 4], "1024": [2, 1, 4]}
    for mal in (r[:3], r + r[:1]):
        with pytest.raises(SystemExit):
            calibrar.medir(filas, mal)


def test_comprobar_el_corrector():
    """10 respuestas: 5 exactas, 1 laxa, 2 malas que llevan la solución dentro, 1 mala de verdad y 1 cortada, que no cuenta."""
    ej = {"corrector": "numero/1", "enunciado": "2 + 2 =", "idioma": "es", "parametros": {"respuesta": "4"}}
    textos = ["4"] * 5 + ["Son **4**.", "Da 4, no: da 5", "4 y me quedo con 6", "9", "4"]
    filas = [{"q": str(i), "b": "P", "t": "x", "n": 1, "ej": ej} for i in range(10)]
    rs = [{"q": str(i), "texto": t, "fichas": 3, "fin": "largo" if i == 9 else "eog"} for i, t in enumerate(textos)]
    assert {c: len(q) for c, q in calibrar.clases(filas, rs)["x"].items()} == {"exactas": 5, "laxas": 1, "sospechosas": 2, "mal": 1}
    leer = calibrar.para_revisar(filas, rs)
    assert sorted(x["clase"] for x in leer) == ["laxas", "mal", "sospechosas", "sospechosas"] and all(x["solucion"] == "4" and x["juicio"] == "" for x in leer)
    with pytest.raises(SystemExit, match="sin juicio"):
        calibrar.errores_del_corrector(filas, rs, leer)
    juzgar = lambda **k: calibrar.errores_del_corrector(filas, rs, [{**x, "juicio": k.get("q" + x["q"], "bien" if x["clase"] == "laxas" else "mal")} for x in leer])["x"]
    assert juzgar() == 0 and juzgar(q6="bien") == Fraction(1, 9) and juzgar(q5="mal", q8="bien") == Fraction(2, 9)
    with pytest.raises(SystemExit, match="faltan por leer"):
        calibrar.errores_del_corrector(filas, rs, [{**x, "juicio": "mal"} for x in leer if x["q"] != "6"])


def test_otra_muestra_de_los_tipos_con_un_nivel(tmp_path, monkeypatch):
    """Un solo error de corrector en 32 no echa a un tipo: se mide otra muestra. Con las dos, 1 de 64 vale y 2 de 64 no."""
    class Banco:
        sin_terminar, tipos = {}, lambda s: ["contar.letra", "entero.mcm"]
        niveles = lambda s, t: (1,) if t == "contar.letra" else (1, 2, 3)
    monkeypatch.setattr(calibrar, "lados", lambda b: {"practica": {"contar.letra": {**CLASE, "grupo": "c"}, "entero.mcm": {**CLASE, "grupo": "b", "niveles": [1, 2, 3]}}, "reservados": {}})
    a = calibrar.preguntas(Banco())
    b = calibrar.otra_muestra(Banco(), a)
    assert len(a) == 4 * 32 and len(b) == 32 and {f["t"] for f in b} == {"contar.letra"} and not set(enunciados(a)) & set(enunciados(b)) and not {f["q"] for f in a} & {f["q"] for f in b}
    assert not any(apartado(f["ej"]) for f in a + b)

    from comun.correctores import canonica
    monkeypatch.setattr(calibrar, "_banco", Banco)
    monkeypatch.setattr(calibrar, "con_huellas", lambda d, b: d)
    monkeypatch.setattr(calibrar, "elegir", lambda ls, m: {"tope": 1024, "cortes": {}, "practica": ls["practica"], "reservados": {}})
    f = lambda n: tmp_path / n
    def guardar(errores):
        """errores: cuántas respuestas buenas de contar.letra marca mal el corrector en cada muestra."""
        juicios = []
        for n, filas, e in (("a", a, errores[0]), ("b", b, errores[1])):
            mias = [x["q"] for x in filas if x["t"] == "contar.letra"]
            rs = [{"q": x["q"], "texto": canonica(x["ej"]) + (" y luego 99999" if x["q"] in mias[:e] else ""), "fichas": 5, "fin": "eog"} for x in filas]
            guardar_jsonl(f(n), filas), guardar_jsonl(f(n + "r"), rs)
            juicios += [{"q": q, "juicio": "bien"} for q in mias[:e]]
        guardar_jsonl(f("j"), juicios)
    orden = lambda *mas: calibrar.main(["elegir", str(f("a")), str(f("ar")), "--revisadas", str(f("j")), "--salida", str(f("t.json")), *mas])
    otra = ["--otra", str(f("b")), str(f("br"))]
    guardar((1, 0))
    with pytest.raises(SystemExit, match="mide la otra muestra .* contar.letra"):
        orden()
    assert orden(*otra) == 0 and "contar.letra" in leer_json(f("t.json"))["practica"]
    guardar((1, 1))
    assert orden(*otra) == 0 and set(leer_json(f("t.json"))["practica"]) == {"entero.mcm"}


# --- Las copias con otras palabras ---

def test_copias_del_examen():
    fs = ex.examen(AZAR, 6, TIPOS, cuantas={"P": 12, "H": 3})
    breve, otras = ex.con_frase_breve(fs), ex.con_otras_frases(fs)
    por_q = {f["q"]: f for f in fs}
    assert len(breve) == 12 >= len(otras) >= 4 and all(f["b"] == "P" for f in breve + otras)
    assert all(f["ej"]["enunciado"].startswith(por_q[f["q"]]["ej"]["enunciado"]) and f["ej"]["enunciado"].endswith("(solo la respuesta):") for f in breve)
    assert all(f["ej"]["parametros"] == por_q[f["q"]]["ej"]["parametros"] for f in breve + otras)
    assert any(f["ej"]["enunciado"] != por_q[f["q"]]["ej"]["enunciado"] for f in otras)
