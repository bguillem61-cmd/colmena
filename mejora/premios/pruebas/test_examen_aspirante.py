"""Lo que nadie practica, y el examen de una aspirante. Sin modelo: las respuestas son inventadas.

    PYTHON_CON_REASONING_GYM -m pytest -q premios/pruebas/test_examen_aspirante.py
"""

import hashlib
import json
import time
from pathlib import Path

import pytest

pytest.importorskip("reasoning_gym")
from abierto import examen_semana as es  # noqa: E402
from banco import gimnasio as gim  # noqa: E402
from premios import nota as pn  # noqa: E402

AZAR = "ab" * 32
DE_SERIE = es.RAIZ / "datos" / "aspirantes" / "qwen3.6-35b-a3b.json"
ENC = {"v": 1, "red": "0x" + "a1" * 20, "semana": 3, "carrera": "c" * 64, "apunte": "d" * 64, "huella": "e" * 64, "despues": "2" * 64, "ronda": 77, "preguntas": 120, "fuera": 60}
FICHA = es.RAIZ.parent / "spec" / "manifiestos" / "qwen3.6-35b-a3b.json"


def examen(d: Path, inventa: str, quien="0xana", aspirante: Path | None = None, inventa_ella="", **cambia) -> Path:
    c, sabe = d / f"cabeza-{quien}.json", d / "sabe.gguf"
    ella = {"aspirante": hashlib.sha256(aspirante.read_bytes()).hexdigest()} if aspirante else {}
    c.write_text(json.dumps(ENC | ella | cambia | {"cuenta": quien}, separators=(",", ":")))
    sabe.write_bytes(b"GGUF de mentira")
    assert es.main(["--cabeza", str(c), "--azar", AZAR, "--manifiesto", str(FICHA), "--despues", str(sabe), "--salida", str(d / f"{quien}.jsonl"), "--inventar", inventa, "--inventar-aspirante", inventa_ella,
                    *(["--aspirante", str(aspirante)] if aspirante else [])]) == 0
    return d / f"{quien}.jsonl"


def otra(d: Path, tareas: dict) -> Path:
    """Una aspirante como la de serie, que practica otra cosa."""
    f = d / "ella.json"
    f.write_text(json.dumps(json.loads(DE_SERIE.read_text(encoding="utf-8")) | {"tareas": json.dumps(tareas, separators=(",", ":"))}, ensure_ascii=False, separators=(",", ":")), encoding="utf-8")
    return f


# --- Lo que nadie practica ---


def test_si_empeora_en_lo_demas_la_nota_es_cero(tmp_path):
    """Mejora lo mismo en lo suyo. Solo cambia lo de fuera: igual que de fábrica, un poco peor o mucho peor."""
    da = {que: pn.corregir([examen(tmp_path, f"0.3,0.8,0.7,{p}")], AZAR)[0] for que, p in (("igual", 0.7), ("un poco", 0.68), ("mucho", 0.4))}
    assert da["igual"]["mejora"] > 30_000 and not da["igual"]["empeora"] and da["igual"]["fuera_antes"] == da["igual"]["fuera_despues"]
    assert da["un poco"]["mejora"] == da["igual"]["mejora"] and not da["un poco"]["empeora"]  # una pregunta o dos no son una bajada clara
    assert da["mucho"]["mejora"] == 0 and da["mucho"]["empeora"] and da["mucho"]["despues"] == da["igual"]["despues"] and da["mucho"]["fuera_antes"] - da["mucho"]["fuera_despues"] > 15
    sin = pn.corregir([examen(tmp_path, "0.3,0.8", fuera=0)], AZAR)[0]
    assert sin["mejora"] == da["igual"]["mejora"] and "empeora" not in sin  # las de dentro son las mismas, haya o no de fuera


def test_lo_de_fuera_no_se_practica_nunca():
    tareas = gim.leer_tareas(es.TAREAS)
    for fuera, partes in ((390, {"R": 300, "E": 90}), (60, {"R": 30, "E": 30}), (0, {"R": 0, "E": 0})):
        assert es.reparto(fuera) == partes
    q = [f for f in es.preguntas(AZAR, 20, 390) if f["b"] != "P"]
    assert len(q) == 390 and {f["t"] for f in q if f["b"] == "R"} == set(gim.RESERVADAS) and not {f["t"] for f in q} & set(tareas) and len({f["t"] for f in q if f["b"] == "E"}) == 90
    assert all(f["ej"]["nunca_entrenar"] for f in q)
    # Cada puesto las fabrica otra vez para corregir: tienen que salir las mismas en todos los ordenadores.
    assert hashlib.sha256(json.dumps(q, sort_keys=True, ensure_ascii=False).encode()).hexdigest()[:16] == HUELLA_FUERA


HUELLA_FUERA = "734db2bedf55f92c"


def test_una_respuesta_no_atasca_al_que_corrige():
    """Con 65.000 signos seguidos, corregir una sola respuesta en español tardaba minutos: cualquiera a quien le tocase examinar dejaba sin nota la semana."""
    fs = {f["ej"]["corrector"]: f for f in es.preguntas(AZAR, 20, 390) if f["b"] == "E"}
    for signo in ("*", "_", "9", "\n", "*\n", "Resultado: 7\n" + "*" * 40, "}\n"):
        for f in fs.values():
            ini = time.process_time()
            pn.bien(f, signo * (11_000 // len(signo)), "eog")
            assert not pn.bien(f, es.buena(f) + signo * (60_000 // len(signo)), "eog")
            assert time.process_time() - ini < 3, (f["t"], signo[:5])
    assert all(pn.bien(f, es.buena(f), "eog") for f in fs.values())


# --- Una aspirante ---

IGUAL = json.loads(json.loads(DE_SERIE.read_text(encoding="utf-8"))["tareas"])


def nota(d: Path, inventa: str, tareas=IGUAL, **cambia) -> dict:
    ella = otra(d, tareas)
    return pn.corregir([examen(d, "0.1,0.1", aspirante=ella, inventa_ella=inventa, **cambia)], AZAR, aspirante=ella)[0]


def test_tiene_que_superar_a_la_ia_de_la_red_y_a_su_carrera(tmp_path):
    red = {"de_la_red": "3" * 64}
    #                      suya red  carr partida
    a = nota(tmp_path, "0.9,0.3,0.5,0.3", **red)
    b = nota(tmp_path, "0.9,0.3,0.5,0.3")  # la red no ha aprendido nada esa semana: su carrera no contesta
    assert 25_000 < a["supera"] < b["supera"] and a["mejora"] == a["supera"] and b["mejora"] == b["supera"]
    assert nota(tmp_path, "0.6,0.3,0.6,0.3", **red)["supera"] == 0  # la carrera de la red ya sabe lo mismo
    c = nota(tmp_path, "0.9,0.3,0.5,0.8", **red)
    assert c["supera"] == a["supera"] and 0 < c["mejora"] < 10_000  # venía ya casi así de fábrica: gana, y se le paga solo lo aprendido
    d = nota(tmp_path, "0.9,0.3,0.5,0.9", **red)
    assert d["supera"] == a["supera"] and d["mejora"] == 0
    e = nota(tmp_path, "0.9,0.3,0.5,0.0", partida_es="red", **red)
    assert (e["supera"], e["mejora"]) == (a["supera"], a["supera"])  # partió de lo mismo que usa la red: no se contesta dos veces
    f = nota(tmp_path, "0.9,0.3,0.5,0.3,0.4,0.7", **red)
    assert (f["supera"], f["mejora"], f["empeora"]) == (0, 0, True)  # peor en lo que nadie practica


def test_partir_de_algo_estropeado_no_da_nada(tmp_path, monkeypatch):
    """Quien presenta una elige de qué parte. Si parte de algo que no acierta nada, contesta también su modelo tal como es, y de lo que ya sabía ese no se paga."""
    de = {"antes": "4" * 64}
    #                 suya red  carr partida
    r = "0.9,0.3,0.5,0.0"
    f = examen(tmp_path, "0.1,0.1", aspirante=otra(tmp_path, IGUAL), inventa_ella=r, **de)
    assert [set(json.loads(l)) - {"id"} for l in f.read_text().splitlines()[1:]].count({"suya", "red", "partida", "fabrica"}) == 120
    assert (honrada := nota(tmp_path, r, **de))["mejora"] == honrada["supera"] > 40_000  # al inventar, el modelo tal como es contesta como aquello de lo que partió
    una = es.quienes
    monkeypatch.setattr(es, "inventar", lambda filas, cabeza, suerte, inventar=es.inventar: [  # la estropeada: su modelo ya acertaba casi lo mismo
        linea.replace('"fabrica":' + json.dumps(json.loads(linea)["partida"], separators=(",", ":")), '"fabrica":' + json.dumps(json.loads(linea)["suya"], separators=(",", ":")))
        if "fabrica" in una(cabeza, f) else linea for f, linea in zip(filas, inventar(filas, cabeza, suerte))])
    mala = nota(tmp_path, r, **de)
    assert mala["supera"] == honrada["supera"] and mala["mejora"] == 0
    # Si la red usa ese mismo modelo tal como es, ya lo ha contestado ella.
    assert nota(tmp_path, r, fabrica_es="red", **de)["mejora"] == honrada["mejora"]


def test_lo_que_practica_ella_y_la_red_no(tmp_path):
    """Contesta lo mismo que la IA de la red, y además lo suyo. Lo que practican las dos no sale dos veces, y ninguna pregunta se pudo practicar."""
    tareas = IGUAL | {"spiral_matrix": [1, 4], "ab": [6]}
    ella = otra(tmp_path, tareas)
    assert es.solo_suyas(es.practica(ella), es.practica(None)) == {"spiral_matrix": [4], "ab": [6]} and es.practica(None) == es.practica(DE_SERIE) == IGUAL
    q = es.preguntas(AZAR, 120, 60, aspirante=ella, suyas=34)
    assert [f for f in q if f["b"] != "Q"] == es.preguntas(AZAR, 120, 60)
    q = [f for f in q if f["b"] == "Q"]
    assert len(q) == 34 and {(f["t"], f["n"]) for f in q} == {("spiral_matrix", 4), ("ab", 6)} and all(gim.apartado(f["ej"]["enunciado"]) for f in q)
    r = nota(tmp_path, "0.9,0.3,0.5,0.3", tareas, suyas=34)
    assert r["preguntas"] == 154 and r["supera"] > 30_000


def test_no_gana_solo_con_lo_suyo(tmp_path, monkeypatch):
    """Elige ella las Q, y pueden ser tantas como las P. Si en lo que practica la red es claramente peor, no la supera aunque de media acierte mucho más."""
    tareas = IGUAL | {"ab": [6]}
    una = es.buena
    ella = otra(tmp_path, tareas)

    def saca(p_suya, q_suya):  # en lo de la red acierta p_suya; en lo suyo, q_suya. La red, la mitad de lo primero y nada de lo segundo
        filas = es.las_de(c := ENC | {"aspirante": hashlib.sha256(ella.read_bytes()).hexdigest(), "suyas": 120, "partida_es": "red", "cuenta": "0xana"}, AZAR, None, ella)
        dice = lambda f, bien: {"texto": una(f) if bien else "<answer>no</answer>", "final": "eog", "fichas": 9}
        i = lambda f: int(f["id"][2:]) % 10
        ls = [es.linea(f, {"red": dice(f, f["b"] == "P" and i(f) < 5), "suya": dice(f, i(f) < (p_suya if f["b"] == "P" else q_suya if f["b"] == "Q" else 0))}) for f in filas]
        r = tmp_path / "e.jsonl"
        r.write_text("\n".join([json.dumps(c, separators=(",", ":")), *ls]) + "\n", encoding="utf-8")
        return pn.corregir([r], AZAR, aspirante=ella)[0]
    bien, mal, igual = saca(8, 10), saca(3, 10), saca(5, 10)
    assert bien["supera"] > 40_000 and not bien["empeora"]
    assert mal["despues"] - mal["antes"] > 30 and (mal["supera"], mal["mejora"], mal["empeora"]) == (0, 0, True)
    assert igual["supera"] > 30_000 and not igual["empeora"]


def test_el_examen_de_otra_no_vale(tmp_path):
    ella = otra(tmp_path, IGUAL | {"ab": [6]})
    e = examen(tmp_path, "0.1,0.1", aspirante=ella, inventa_ella="0.9,0.3,0.5,0.3")
    assert "no_vale" not in pn.corregir([e], AZAR, aspirante=ella)[0]
    assert "otra IA" in pn.corregir([e], AZAR, aspirante=DE_SERIE)[0]["no_vale"] and "otra IA" in pn.corregir([e], AZAR)[0]["no_vale"]
    de_la_red = examen(tmp_path, "0.3,0.8", "0xeva")
    assert "otra IA" in pn.corregir([de_la_red], AZAR, aspirante=ella)[0]["no_vale"]
    with pytest.raises(SystemExit, match="no es la que dice el encargo"):
        examen(tmp_path, "0.1,0.1", aspirante=ella, ia="7" * 64)


def test_se_pregunta_lo_que_practicaban_esa_semana(tmp_path):
    """Los niveles suben solos: el encargo dice los de esa semana, y con ellos se fabrican las preguntas al contestar y al corregir."""
    junto = lambda t: json.dumps(t, separators=(",", ":"))
    tareas, suyas = {"ab": [6], "spiral_matrix": [1]}, {"ab": [6], "binary_matrix": [4]}
    ella = otra(tmp_path, IGUAL)
    q = es.preguntas(AZAR, 40, tareas=junto(tareas), aspirante=ella, sus_tareas=junto(suyas), suyas=20)
    assert {(f["b"], f["t"], f["n"]) for f in q} == {("P", "ab", 6), ("P", "spiral_matrix", 1), ("Q", "binary_matrix", 4)}
    con = {"tareas": junto(tareas), "fuera": 0}
    e = examen(tmp_path, "0.3,0.8", **con)
    assert pn.corregir([e], AZAR)[0]["mejora"] > 30_000
    e = examen(tmp_path, "0.1,0.1", aspirante=ella, inventa_ella="0.9,0.3,0.5,0.3", sus_tareas=junto(suyas), suyas=60, **con)
    r = pn.corregir([e], AZAR, aspirante=ella)[0]
    assert r["preguntas"] == 180 and r["supera"] > 30_000


def test_que_se_inventa_para_cada_una():
    c = {"semana": 1, "aspirante": "abcdef"}
    assert es.suerte_de("0.1,0.2,0.3,0.4", c) == (0.1, 0.2, 0.3, 0.4)
    assert es.suerte_de("0123=1,1,1,1;abcd=0.5,0,0,0/0.6,0,0,0/0.7,0,0,0", c)[0] == 0.6 and es.suerte_de("abcd=0.5,0,0,0/0.6,0,0,0", c | {"semana": 9})[0] == 0.6
    assert es.suerte_de("0.3,0.8,0.7,0.2/0.3,0.8", {"semana": 0}) == (0.3, 0.8, 0.7, 0.2)
    with pytest.raises(SystemExit):
        es.suerte_de("0123=1,1,1,1", c)
