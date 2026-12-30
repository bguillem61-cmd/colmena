"""La regla del modelo grande, con datos inventados: mejora clara, sin mejora, empeora, margen que toca el cero, respuestas que faltan y trampas."""

import json
import math
import random

import pytest

gim = pytest.importorskip("banco.gimnasio")

from abierto import decidir_grande as dg  # noqa: E402
from abierto import examen_grande as eg  # noqa: E402
from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, sha256_fichero  # noqa: E402

TAREAS = {"spiral_matrix": [1], "count_bits": [1, 2], "string_insertion": [1], "largest_island": [1]}


@pytest.fixture(scope="module")
def preguntas():
    """1.500 de cuatro tareas, repitiendo unas pocas de verdad (aquí no importa que se repitan), 60 reservadas, 90 en español y 2.000 públicas inventadas."""
    fs = eg.examen(b"\7" * 32, TAREAS, {"P": 60, "R": 60, "E": 90, "N": 0}, procesos=1)
    por = {b: [f for f in fs if f["b"] == b] for b in "PRE"}
    r = [por["P"][i % 60] | {"id": f"P-{i:04d}"} for i in range(1500)] + por["R"] + por["E"]
    letra = lambda i: {"idioma": "es", "enunciado": f"Pregunta inventada {i}\nA. sí\nB. no", "corrector": "letra/1", "parametros": {"respuesta": "AB"[i % 2], "letras": "AB"}}
    return r + [{"id": f"N-{i:04d}", "b": "N", "t": ("uno", "dos")[i % 2], "g": "x", "n": 1, "max": 1, "letras": "AB", "ej": letra(i)} for i in range(2000)]


def contestar(f, acierta: bool) -> str:
    if f["b"] in "PR":
        return "Pienso…\n" + (gim.canonica(f["ej"]) if acierta else "<answer>no lo sé</answer>")
    if f["b"] == "N":
        return f["ej"]["parametros"]["respuesta"] if acierta else {"A": "B", "B": "A"}[f["ej"]["parametros"]["respuesta"]]
    return "no lo sé"


class Mundo:
    """Una carpeta con el examen y las respuestas de tres versiones que aciertan lo que se diga."""

    def __init__(self, carpeta, preguntas):
        self.c, self.fs = carpeta, preguntas
        guardar_jsonl(carpeta / "examen-grande.jsonl", preguntas)
        guardar_json(carpeta / "examen-grande.meta.json", {"ronda": 1, "inventado": True, "sha256": sha256_fichero(carpeta / "examen-grande.jsonl"), "tareas_sha256": "0" * 64})

    def version(self, nombre, notas: dict[str, list[bool]], cortadas=(), fichas=500, etiqueta=True):
        """notas: {parte: aciertos en orden}. cortadas: preguntas que se cortan (y por tanto fallan, aunque el texto esté bien)."""
        van, r = {b: iter(xs) for b, xs in notas.items()}, []
        for f in self.fs:
            if f["b"] in van:
                a = next(van[f["b"]])
                t = contestar(f, a)
                r.append({"id": f["id"], "texto": t if etiqueta or f["b"] != "P" or a else "Pienso… y no digo nada", "final": "largo" if f["id"] in cortadas else "eog", "fichas": 1 if f["b"] == "N" else fichas, "nota": 1, "bien": True})
        guardar_jsonl(self.c / "respuestas" / nombre / "respuestas.jsonl", r)
        return r

    def sale(self, *a):
        assert dg.main([str(self.c), *a]) == 0
        return leer_json(self.c / "veredicto-grande.json"), (self.c / "informe-grande.md").read_text(encoding="utf-8")


def notas(n, bien, gana=0, pierde=0, semilla=1):
    """(antes, después): de n preguntas acierta `bien` al principio; después gana y pierde esas."""
    a = [i < bien for i in range(n)]
    b = [not x if (x and i < pierde) or (not x and i - bien < gana) else x for i, x in enumerate(a)]
    orden = random.Random(semilla).sample(range(n), n)
    return [a[i] for i in orden], [b[i] for i in orden]


@pytest.fixture
def mundo(tmp_path, preguntas):
    return Mundo(tmp_path, preguntas)


def poner(m, gana, pierde, publicas=(20, 20), breve=None):
    a, b = notas(1500, 700, gana, pierde)
    pa, pb = notas(2000, 1500, *publicas)
    m.version("base", {"P": a, "N": pa})
    m.version("ensenado", {"P": b, "N": pb}, fichas=450)
    m.version("base-breve", {"P": breve or a}, fichas=80)
    return a, b


@pytest.mark.parametrize("gana, pierde, sale", [
    (250, 100, "sí"),  # +10 puntos, margen de 8 a 12
    (75, 0, "sí"),  # +5 justos: llega
    (74, 0, "no se puede saber"),  # +4,9: no llega a 5, pero podría
    (100, 100, "no"),  # 0 puntos, margen de -2 a +2: seguro que no son 5
    (60, 20, "no"),  # +2,7, de 1,5 a 3,8: mejora de verdad, pero menos de 5
    (100, 250, "no"),  # empeora
])
def test_la_regla_principal(mundo, gana, pierde, sale):
    poner(mundo, gana, pierde)
    v, informe = mundo.sale()
    x = v["partes"]["P"]
    d, n = gana - pierde, 1500
    # La misma cuenta a mano: McNemar con la aproximación normal.
    error = math.sqrt((gana + pierde - d * d / n) / (n - 1) / n)
    assert v["mejora"] == sale == v["reglas"][0]["sale"]
    assert (x["solo_despues"], x["solo_antes"], x["comparadas"]) == (gana, pierde, n)
    assert float(x["margen"]["cambio"]) == pytest.approx(100 * d / n, abs=1e-5)
    assert [float(y) for y in x["margen"]["margen_95"]] == pytest.approx([100 * (d / n - 1.9616 * error), 100 * (d / n + 1.9616 * error)], abs=2e-3)
    assert "DATOS INVENTADOS" in informe and ("MENOS que el de partida" in informe) == (pierde > gana + 20)


def test_cinco_puntos_con_mucho_ruido_no_bastan(tmp_path, preguntas):
    """Con 100 preguntas, +6 puntos con un margen que toca el cero: no se puede saber."""
    pocas = [f for f in preguntas if f["b"] == "P"][:100]
    m = Mundo(tmp_path, pocas)
    a, b = notas(100, 50, 18, 12)
    m.version("base", {"P": a})
    m.version("ensenado", {"P": b})
    v, _ = m.sale()
    bajo, alto = map(float, v["partes"]["P"]["margen"]["margen_95"])
    assert v["mejora"] == "no se puede saber" and bajo < 0 < 5 < alto and float(v["partes"]["P"]["margen"]["cambio"]) == 6
    assert v["reglas"][1]["sale"] == "no se puede saber" and any("Falta el de partida con la frase breve" in x for x in v["avisos"])


def test_respuestas_que_faltan(mundo):
    poner(mundo, 100, 10)  # +6 puntos
    f = mundo.c / "respuestas" / "ensenado" / "respuestas.jsonl"
    todas = leer_jsonl(f)
    guardar_jsonl(f, todas[8:])  # faltan 8: en el peor caso, +5,5; sigue siendo que sí
    v, informe = mundo.sale()
    assert v["mejora"] == "sí" and v["partes"]["P"]["faltan"] == 8 and "Faltan 8 respuestas" in informe
    guardar_jsonl(f, todas[60:])  # faltan 60: en el peor caso, menos de 5
    v, informe = mundo.sale()
    assert v["mejora"] == "no se puede saber" and float(v["partes"]["P"]["extremos"][0]["cambio"]) < 5 < float(v["partes"]["P"]["margen"]["cambio"])
    guardar_jsonl(f, [x for x in todas if x["id"].startswith("N-")])
    assert mundo.sale()[0]["mejora"] == "no se puede saber"
    f.unlink()
    assert mundo.sale()[0]["mejora"] == "no se puede saber"


def test_lo_publico(mundo):
    for publicas, sale in (((20, 20), "sí"), ((10, 100), "no"), ((60, 90), "no se puede saber"), ((100, 20), "sí")):  # 0, -4,5, -1,5 (de -2,5 a -0,5) y +4 puntos
        poner(mundo, 150, 50, publicas)
        assert mundo.sale()[0]["reglas"][1]["sale"] == sale, publicas


def test_avisa_si_la_mejora_es_solo_ser_breve(mundo):
    a, b = poner(mundo, 150, 50)
    v, informe = mundo.sale()
    assert v["mejora"] == "sí" and not v["avisos"] and float(v["contra_breve"]["margen"]["cambio"]) > 6
    mundo.version("base-breve", {"P": b}, fichas=80)  # con la frase, el de partida acierta lo mismo que el enseñado
    v, informe = mundo.sale()
    assert v["mejora"] == "sí" and "La brevedad puede explicar la mejora" in informe  # no decide, pero se dice
    # Media mejora: el rival sube 4,7 de los 6,7 puntos.
    medio = [y if i % 10 < 7 else x for i, (x, y) in enumerate(zip(a, b))]
    mundo.version("base-breve", {"P": medio}, fichas=80)
    assert "La mitad o más de la mejora se consigue solo con pedirle pocas palabras" in mundo.sale()[1]


def test_avisa_si_viene_de_no_cortarse_o_de_la_etiqueta(mundo):
    a, _ = notas(1500, 700)
    ids = [f["id"] for f in mundo.fs if f["b"] == "P"]
    cortadas = set([q for q, x in zip(ids, a) if x][:150])
    mundo.version("base", {"P": a}, cortadas, fichas=900)  # sabe lo mismo, pero se corta en 150 que tenía bien
    mundo.version("ensenado", {"P": a}, fichas=400)
    v, informe = mundo.sale()
    assert v["mejora"] == "sí" and "viene de respuestas que se cortaban" in informe and v["tablas"]["P"]["base"] == {"contestadas": 1500, "aciertos": "36.666667", "cortadas": "10.000000", "fichas": "900.000000", "sin_etiqueta": "0.000000"}
    a, b = notas(1500, 700, 100, 0)
    mundo.version("base", {"P": a}, etiqueta=False)
    mundo.version("ensenado", {"P": b})
    assert "poner la respuesta en su sitio" in mundo.sale()[1]


def test_no_se_fia_de_las_notas_ni_de_lo_raro(mundo):
    """El campo «nota» no se mira; lo repetido, lo de otra pregunta y lo imposible se aparta y se dice."""
    a, b = poner(mundo, 0, 0)
    f = mundo.c / "respuestas" / "ensenado" / "respuestas.jsonl"
    rs = leer_jsonl(f)
    malo = next(i for i, x in enumerate(b) if not x)
    bueno = gim.canonica(mundo.fs[malo]["ej"])
    trampas = [{**rs[malo], "texto": bueno}, {"id": "P-9999", "texto": "x", "final": "eog", "fichas": 1}, {"id": rs[malo]["id"]}]
    guardar_jsonl(f, rs + trampas)
    v, informe = mundo.sale()
    assert v["mejora"] == "no" and v["partes"]["P"]["solo_despues"] == 0
    assert all(x in informe for x in ("respuestas repetidas: 2", "respuestas de otra pregunta: 1", "Datos que no cuadran"))
    rs[malo] |= {"texto": bueno, "fichas": -1}
    guardar_jsonl(f, rs)
    assert "con datos imposibles" in mundo.sale()[1]
    rs[malo] |= {"fichas": 7, "final": "largo"}  # bien escrita, pero cortada: es un fallo
    guardar_jsonl(f, rs)
    assert mundo.sale()[0]["partes"]["P"]["solo_despues"] == 0
    (mundo.c / "examen-grande.jsonl").open("a").write("\n")
    assert "no es el que se fabricó" in mundo.sale()[1]


def test_reservadas_espanol_y_parejas(mundo):
    r, e = notas(60, 20, 12, 2), notas(90, 0)
    mundo.version("base", {"R": r[0], "E": e[0]})
    mundo.version("ensenado", {"R": r[1], "E": e[1]})
    mundo.version("qwen4-antes", {"P": notas(1500, 700, 90, 0)[0]})
    mundo.version("qwen4-despues", {"P": notas(1500, 700, 90, 0)[1]})
    v, informe = mundo.sale("--pareja", "qwen4-antes", "qwen4-despues")
    assert v["partes"]["R"]["margen"]["cambio"].startswith("16.66") and informe.count("Se publica sin decidir nada") == 2 and v["mejora"] == "no se puede saber"
    assert v["parejas"]["qwen4-antes → qwen4-despues"]["P"]["margen"]["cambio"].startswith("6.0") and "Aparte: qwen4-antes" in informe


def test_el_examen_pequeno_sale_entero_y_repetible(tmp_path):
    azar, cuantas = b"\5" * 32, {"P": 40, "R": 24, "E": 90, "N": 0}
    fs = eg.examen(azar, TAREAS, cuantas, procesos=1)
    assert fs == eg.examen(azar, TAREAS, cuantas, procesos=1) != eg.examen(b"\6" * 32, TAREAS, cuantas, procesos=1)
    m = eg.escribir(tmp_path / "x.jsonl", fs, {"cuantas": cuantas})
    assert m["partes"] == {"P": 40, "R": 24, "E": 90} and leer_jsonl(tmp_path / "x.jsonl") == json.loads(json.dumps(fs))
    P, R, E = ([f for f in fs if f["b"] == b] for b in "PRE")
    assert all(gim.hueco(f["ej"]["enunciado"]) >= 13 and f["t"] in TAREAS for f in P) and {f["t"] for f in R} == set(gim.RESERVADAS) and len({f["t"] for f in E}) == 90
    assert all(f["ej"]["nunca_entrenar"] for f in fs) and len({f["ej"]["enunciado"] for f in fs}) == len({f["id"] for f in fs}) == len(fs)
    # Lo que se publica no lleva la solución ni dice de qué tarea es.
    q, breve = leer_jsonl(tmp_path / "x.preguntas.jsonl"), leer_jsonl(tmp_path / "x.breve.jsonl")
    assert [x["id"] for x in q] == sorted(f["id"] for f in fs) and all(set(x) <= {"id", "enunciado", "idioma", "max", "sistema"} for x in q + breve)
    assert [x | {"max": 2048} for x in leer_jsonl(tmp_path / "x.pensando.jsonl")] == [x for x in q if x["id"].startswith("P-")]  # sin tope: lo pone quien contesta
    por_id, frase = {x["id"]: x for x in q}, leer_json(eg.RAIZ / "abierto" / "rivales.json")["breve"]["texto"]
    assert len(breve) == 40 and all(x["enunciado"] == por_id[x["id"]]["enunciado"] + "\n\n" + frase and x["sistema"] == gim.SISTEMA for x in breve)


def test_con_las_tareas_de_las_dos_rondas(tmp_path, monkeypatch):
    """El camino entero con niveles nuevos: elegidas.json, la ronda que toca según lo congelado, el examen, repetirlo y decidir."""
    tareas = {"path_star": [4, 7], "ab": [5], "mahjong_puzzle": [6], "decimal_arithmetic": [1, 5], "spiral_matrix": [5], "pool_matrix": [1, 4]}
    guardar_json(tmp_path / "elegidas.json", {"tareas": {t: {"grupo": gim.GRUPO[t], "niveles": ns} for t, ns in tareas.items()}})
    guardar_json(tmp_path / "c.json", {"hora": 1798650000, "resultados": {"ensenado": "0" * 64}})
    ronda = eg.azar_publico.ronda_en(1798650000 + 600) + 1
    monkeypatch.setattr(eg.azar_publico, "pedir_ronda", lambda r, esperar: (b"\3" * 32, b"\4" * 48) if r == ronda else pytest.fail(f"ronda {r}"))
    monkeypatch.setattr(eg.azar_publico, "comprobar", lambda r, f: b"\3" * 32)
    f, comun = tmp_path / "examen-grande.jsonl", ["--tareas", str(tmp_path / "elegidas.json"), "--procesos", "1"]
    assert 0 < eg.azar_publico.instante(ronda) - (1798650000 + 600) <= 3
    assert eg.main(["--congelado", str(tmp_path / "c.json"), "--salida", str(f), "--cuantas", "P=54,R=0,E=0,N=0", *comun]) == 0 and eg.main(["--comprobar", str(f), *comun]) == 0
    fs, m = leer_jsonl(f), leer_json(tmp_path / "examen-grande.meta.json")
    assert {(x["t"], x["n"]) for x in fs} == {(t, n) for t, ns in tareas.items() for n in ns} and m["ronda"] == ronda and m["congelado_sha256"]
    for v, k in (("base", 0), ("ensenado", 2)):
        guardar_jsonl(tmp_path / "respuestas" / v / "respuestas.jsonl", [{"id": x["id"], "texto": contestar(x, i % 3 < 1 + k), "final": "eog", "fichas": 9} for i, x in enumerate(fs)])
    assert dg.main([str(tmp_path)]) == 0 and leer_json(tmp_path / "veredicto-grande.json")["mejora"] == "sí"


def test_no_acepta_una_ronda_anterior(tmp_path):
    (tmp_path / "t.json").write_text(json.dumps({"tareas": {"count_bits": {"grupo": "cuentas", "niveles": [1]}}}))
    (tmp_path / "c.json").write_text(json.dumps({"hora": eg.azar_publico.instante(1000) - 599}))
    with pytest.raises(SystemExit, match="10 minutos"):
        eg.main(["--ronda", "1000", "--tareas", str(tmp_path / "t.json"), "--congelado", str(tmp_path / "c.json"), "--salida", str(tmp_path / "x.jsonl")])


@pytest.mark.parametrize("gana,pierde,sale", [(80, 40, "sí"), (30, 60, "no"), (60, 45, "no se puede saber")])
def test_qwen4_tiene_su_examen_y_su_regla(tmp_path, monkeypatch, gana, pierde, sale):
    """600 preguntas de otra ronda, solo de lo practicado. Basta con que mejore y el margen no toque el cero."""
    guardar_json(tmp_path / "t.json", {"tareas": {t: {"grupo": gim.GRUPO[t], "niveles": ns} for t, ns in TAREAS.items()}})
    guardar_json(tmp_path / "c.json", {"hora": 1798650000, "resultados": {"cuaderno": "0" * 64}})
    monkeypatch.setattr(eg.azar_publico, "pedir_ronda", lambda r, esperar=False: (b"\3" * 32, b"firma"))
    monkeypatch.setattr(eg, "CUANTAS_QWEN4", {"P": 60, "R": 0, "E": 0, "N": 0})
    assert eg.main(["--para", "qwen4", "--congelado", str(tmp_path / "c.json"), "--tareas", str(tmp_path / "t.json"), "--salida", str(tmp_path / "examen-grande.jsonl"), "--procesos", "1"]) == 0
    fs, meta = leer_jsonl(tmp_path / "examen-grande.jsonl"), leer_json(tmp_path / "examen-grande.meta.json")
    assert meta["para"] == "qwen4" and not meta["ensayo"] and meta["partes"] == {"P": 60}
    fs = [fs[i % 60] | {"id": f"P-{i:04d}"} for i in range(600)]  # diez veces cada una: aquí solo se prueba la cuenta
    guardar_jsonl(tmp_path / "examen-grande.jsonl", fs)
    guardar_json(tmp_path / "examen-grande.meta.json", meta | {"sha256": sha256_fichero(tmp_path / "examen-grande.jsonl")})
    for v, bien in (("qwen4-antes", lambda i: i < 200 + pierde), ("qwen4-despues", lambda i: i < 200 or 300 <= i < 300 + gana)):
        guardar_jsonl(tmp_path / "respuestas" / v / "respuestas.jsonl", [{"id": f["id"], "texto": contestar(f, bien(i)), "final": "eog", "fichas": 50} for i, f in enumerate(fs)])
    assert dg.main([str(tmp_path)]) == 0
    v, informe = leer_json(tmp_path / "veredicto-grande.json"), (tmp_path / "informe-grande.md").read_text(encoding="utf-8")
    assert [r["regla"] for r in v["reglas"]] == [15] and v["reglas"][0]["sale"] == v["mejora"] == sale and informe.startswith("# ¿Mejora Qwen4 al estudiar el cuaderno común? S" if sale == "sí" else "# ¿Mejora Qwen4 al estudiar el cuaderno común? N")
    assert "El margen es del 95 %." in informe and "| spiral_matrix |" in informe and "ENSAYO" not in informe


def test_los_trabajos_del_examen_solo_con_lo_congelado(tmp_path, monkeypatch):
    """La máquina que examina solo contesta con el añadido que se publicó, y con las preguntas que se fabricaron. Las de otros autores le llegan cifradas."""
    from abierto import contestar_grande as cg
    from enjambre import bajar

    monkeypatch.setenv("ENJAMBRE_INVITACION", "x" * 32)
    x, r = tmp_path / "x", tmp_path / "r"
    fs = eg.examen(b"\5" * 32, TAREAS, {"P": 20, "R": 12, "E": 0, "N": 0}, procesos=1)
    fs += [{"id": f"N-{i}", "b": "N", "t": "uno", "g": "x", "n": 1, "max": 1, "letras": "AB", "ej": {"idioma": "es", "enunciado": f"¿{i}?", "nunca_entrenar": True}} for i in range(5)]
    eg.escribir(x / "examen-grande.jsonl", fs, {"azar": "05" * 32})
    n = x / "examen-grande.publicas.preguntas.jsonl"
    (x / (n.name + ".cif")).write_bytes(bajar.cifrar(n.read_bytes(), "x" * 32))
    claro = n.read_bytes()
    n.unlink()
    (tmp_path / "a").mkdir()
    (tmp_path / "a" / "adapter_model.safetensors").write_bytes(b"lo aprendido")
    guardar_json(x / "congelado.json", {"hora": 1, "resultados": {"ensenado": sha256_fichero(tmp_path / "a" / "adapter_model.safetensors")}})
    ts = cg.del_examen(x, tmp_path / "a", r)
    assert [t["nombre"] for t in ts] == ["base", "ensenado", "base-breve", "base-pensando"] and (r / n.name).read_bytes() == claro
    assert len(cg.leer_preguntas(ts[1]["preguntas"])) == 37 and [bool(t.get("anadido")) for t in ts] == [False, True, False, False] and ts[3]["pensar"]
    (x / "examen-grande.breve.jsonl").write_text("{}\n")
    with pytest.raises(SystemExit, match="no es el que se fabricó"):
        cg.del_examen(x, tmp_path / "a", r)
    (tmp_path / "a" / "adapter_model.safetensors").write_bytes(b"otra cosa")
    with pytest.raises(SystemExit, match="no es el congelado"):
        cg.del_examen(x, tmp_path / "a", r)
