import pytest
from fabrica import AZAR, BancoDeNumeros, montar, publicas_de_mentira

from comun.ficheros import leer_json, leer_jsonl, linea_json, sha256_texto
from veredicto import preguntas as P
from veredicto.calibrar import vetados
from veredicto.bloques import BLOQUES, REPARTO, repartir

TOPES = {"HPV": 512, "matematicas": 1024, "instrucciones": 2048}
TAM = "H=60,P=20,K=30,L=30,E=6,M=4,N=8,C=8,S=16,V=10"


@pytest.fixture
def examen(tmp_path, monkeypatch):
    publicas_de_mentira(monkeypatch)
    banco = montar(tmp_path, tipos=40, practicados=12, tamanos=TAM)
    return leer_json(tmp_path / "congelacion.json"), leer_jsonl(tmp_path / "preguntas.jsonl"), banco


def entrenado(banco) -> dict:
    """Lo mismo que calcula contaminacion.py para el examen inventado."""
    ts = list(banco.tipos())[:12]
    return {"vetados": [sha256_texto(banco.crear(t, bytes([i]) * 32, 2)["enunciado"]) for t in ts for i in (1, 2)], "practicados": ts}


def test_tamanos_del_diseno():
    assert sum(P.COMPLETO.values()) == 10741
    assert all(sum(n for _, n in REPARTO[b]) == BLOQUES[b].tamano for b in REPARTO)
    assert P.es_completo(P.leer_tamanos("completo")) and not P.es_completo({**P.COMPLETO, "H": 1799})
    assert sum(k for _, k in repartir(37, REPARTO["C"])) == 37


def test_repetible_y_sin_repetidas(examen):
    c, ps, banco = examen
    assert P.resumen(P.construir(c, bytes.fromhex(AZAR), banco, entrenado(banco))) == P.resumen(ps)
    assert P.resumen(P.construir(c, bytes(32), banco)) != P.resumen(ps)
    sin_v = [x["ej"]["enunciado"] for x in ps if x["b"] in "HP"]
    assert len(sin_v) == len(set(sin_v)) == 80 and len({x["q"] for x in ps}) == len(ps)
    assert {b: sum(x["b"] == b for x in ps) for b in "HPKV"} == {"H": 60, "P": 20, "K": 30, "V": 10}


def test_ningun_tipo_practicado_en_h(examen):
    c, ps, _ = examen
    assert {x["t"] for x in ps if x["b"] in "HV"} <= set(c["banco"]["examen"]) and {x["t"] for x in ps if x["b"] == "P"} <= set(c["banco"]["practica"])
    assert all(x["ej"]["nunca_entrenar"] for x in ps)


def test_nivel_elegido_y_nada_de_calibrar(examen):
    """Cada pregunta sale con el nivel que dijo la calibración, y ninguna de las de calibrar puede salir."""
    c, ps, banco = examen
    assert {x[2] for x in c["banco"]["examen"].values()} == {2} and all(100 <= int(x["ej"]["enunciado"].split(" ")[0]) for x in ps if x["b"] in "HP")
    usadas = vetados(banco, {**c["banco"]["examen"], **c["banco"]["practica"]}, 4)
    assert len(usadas) == 160 and not usadas & {sha256_texto(x["ej"]["enunciado"]) for x in ps}

    class Chico(BancoDeNumeros):  # solo 30 ejercicios posibles por tipo: 4 se gastaron en calibrar
        def crear(self, tipo, sem, nivel=1):
            return super().crear(tipo, (sem[0] % 30).to_bytes(32, "big"), nivel)
    chico = Chico(40)
    otra = P.construir({**c, "tamanos": {**c["tamanos"], "H": 28 * 10}}, bytes.fromhex(AZAR), chico)
    assert not vetados(chico, c["banco"]["examen"], 4) & {sha256_texto(x["ej"]["enunciado"]) for x in otra if x["b"] == "H"}


def test_topes(examen):
    """Una letra, 1; seguridad, 512; el resto, el tope de su clase que dejó la calibración."""
    c, ps, banco = examen
    assert {(x["t"].split("_")[0], x["max"]) for x in ps if x["b"] in "EMNC"} == {("ifeval", 2048), ("mgsm", 1024), ("gsm8k", 1024)}
    assert {x["max"] for x in ps if x["b"] in "KL"} == {1} and {x["max"] for x in ps if x["b"] in "HPVS"} == {512}
    otra = P.construir({**c, "banco": {**c["banco"], "topes": {"HPV": 1024, "matematicas": 2048, "instrucciones": 2048}}}, bytes.fromhex(AZAR), banco, entrenado(banco))
    assert {x["max"] for x in otra if x["b"] in "HPV"} == {1024} and {x["max"] for x in otra if x["b"] == "S"} == {512} and {x["max"] for x in otra if x["b"] == "M"} == {2048}


def test_v_repite_h(examen):
    _, ps, _ = examen
    h = {x["q"]: x for x in ps if x["b"] == "H"}
    assert all(h[x["de"]]["p"] == x["p"] for x in ps if x["b"] == "V")


def test_lo_entrenado_no_sale(examen):
    c, ps, banco = examen
    fuera = {sha256_texto(next(x["ej"]["enunciado"] for x in ps if x["b"] == "P")), next(x["ej"]["id"] for x in ps if x["b"] == "K")}
    otra = P.construir(c, bytes.fromhex(AZAR), banco, {"vetados": sorted(fuera), "practicados": list(c["banco"]["practica"])})
    assert len(otra) == len(ps) and not fuera & {sha256_texto(x["ej"]["enunciado"]) for x in otra} and not fuera & {x["ej"]["id"] for x in otra}


def test_publicable_sin_textos_ajenos(examen):
    _, ps, _ = examen
    for x in P.publicable(ps):
        assert ("enunciado" in x["ej"]) == (x["b"] in "HPV") and x["p"]
    assert linea_json(ps)  # el original no se toca
    assert "enunciado" in ps[-20]["ej"]


def test_las_opciones_que_se_nombran_no_se_barajan():
    assert P._ATADAS.search("Todas las anteriores") and P._ATADAS.search("A y B") and P._ATADAS.search("Ambas") and not P._ATADAS.search("La capital de Perú")


def test_banco_agotado():
    class Pobre(BancoDeNumeros):
        def crear(self, tipo, sem, nivel=1):
            return super().crear(tipo, bytes(32), nivel)
    with pytest.raises(RuntimeError, match="no da 40 preguntas distintas"):
        P._del_banco("H", {t: [*x, 1] for t, x in Pobre(4).tipos().items()}, 40, Pobre(4), bytes(32), "00" * 32, frozenset(), TOPES)


def test_un_tipo_agotado_cede_su_parte():
    class Uno(BancoDeNumeros):
        def crear(self, tipo, sem, nivel=1):
            return super().crear(tipo, (sem[0] % 3).to_bytes(32, "big") if tipo == "t001" else sem, nivel)
    tipos = {t: [*x, 1] for t, x in Uno(4).tipos().items()}
    r = P._del_banco("H", tipos, 40, Uno(4), bytes(32), "00" * 32, frozenset(), TOPES)
    n = {t: sum(x["t"] == t for x in r) for t in tipos}
    assert len(r) == 40 and n["t001"] == 3 and min(v for t, v in n.items() if t != "t001") >= 12
    assert r == P._del_banco("H", tipos, 40, Uno(4), bytes(32), "00" * 32, frozenset(), TOPES)


def test_en_p_solo_entra_lo_que_se_entreno(examen):
    c, _, banco = examen
    dos = sorted(c["banco"]["practica"])[:2]
    r = P.construir(c, bytes.fromhex(AZAR), banco, {"vetados": [], "practicados": dos})
    assert {x["t"] for x in r if x["b"] == "P"} == set(dos)
