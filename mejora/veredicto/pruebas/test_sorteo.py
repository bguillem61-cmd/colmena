import hashlib
from fractions import Fraction
from types import SimpleNamespace

import pytest
from fabrica import AZAR, FIRMA, HERMANOS, HORA, PUBLICAS, RONDA, SERVICIO, SHA

from comun import azar_publico
from comun.ficheros import guardar_json
from veredicto import calibrar, sorteo
from veredicto.calibrar import elegir_nivel

REPARTO = {"practica": {"t1": ["a", "g1"]}, "examen": {"t2": ["a", "g2"], "t3": ["b", "g3"]}}
FAM = {"t1": {"1": "9/20"}, "t2": {"1": "18/20", "2": "12/20", "3": "5/20"}, "t3": {"1": "19/20", "2": "16/20"}, "n1": {"1": "3/20"}}
SIN_CORTES = {t: dict.fromkeys(m, 0) for t, m in FAM.items()}


@pytest.fixture(autouse=True)
def _hermanos(monkeypatch):
    monkeypatch.setattr(sorteo, "HERMANOS", {**HERMANOS, **sorteo.HERMANOS})


class Banco:
    """Un banco de mentira con los tipos de FAM. «cambios» son tipos cuya solución es ahora otra; «rotos», los que ya no dan ejercicios."""

    def __init__(self, cambios=(), rotos=(), mas=()):
        self.cambios, self.rotos, self.t = cambios, rotos, {t: tuple(map(int, m)) for t, m in FAM.items()} | dict.fromkeys(mas, (1,))

    def tipos(self):
        return self.t

    def niveles(self, t):
        return self.t[t]

    def crear(self, t, sem, nivel=1):
        if t in self.rotos:
            raise KeyError(t)
        return {"enunciado": f"{t} {nivel} {sem.hex()}", "corrector": "numero/1", "parametros": {"respuesta": "2" if t in self.cambios else "1"}, "procedencia": {}}


HUELLAS = {t: {"niveles": list(Banco().niveles(t)), "huella": h} for t, h in calibrar.huellas(Banco(), Banco().tipos()).items()}


def cal(cortes=SIN_CORTES, largas=FAM, publicas=PUBLICAS) -> dict:
    return {"base_sha256": SHA["base"], "por_nivel": 20, "publicas": publicas, "huellas": HUELLAS, "tablas": {"512": {"familias": FAM, "cortes": cortes}, "1024": {"familias": largas, "cortes": SIN_CORTES}}}


BANCO = sorteo.congelar_banco(REPARTO, {"n1": ["b", "g9"]}, cal(), "f" * 64, hora=HORA - 100)
ORIGEN = {"gpu_alquilada": 1, "maquinas_del_proyecto": 0, "voluntarios": 0}


def congela(**k):
    f = lambda p, t="modelo": {"tipo": t, "sha256": SHA[p]}
    d = dict(nombre="x", base=f("base") | {"servicio": SERVICIO}, candidato=f("candidato", "lora"), control=f("control", "lora"), mayor=f("mayor"),
             banco=BANCO, tamanos={}, origen=ORIGEN, guardia="0" * 64, entreno="a" * 64, hora=HORA, codigo={"sha256": "0" * 64})
    return sorteo.congelar(**{**d, **k})


def test_drand_como_en_go():
    assert azar_publico.comprobar(RONDA, bytes.fromhex(FIRMA)).hex() == AZAR


@pytest.mark.parametrize("ronda,firma", [(RONDA + 1, FIRMA), (RONDA, FIRMA[:-2]), (RONDA, FIRMA[:2] + "00" + FIRMA[4:])])
def test_drand_rechaza(ronda, firma):
    with pytest.raises((ValueError, AssertionError)):
        azar_publico.comprobar(ronda, bytes.fromhex(firma))


def test_formula_de_la_semilla():
    """La cuenta que tiene que repetir cualquiera, escrita a mano."""
    a, c = bytes(range(32)), "ab" * 32
    esperado = hashlib.sha256(b"rv1/mejora/examen" + a + bytes.fromhex(c) + b"\x00\x05" + "H/ñu".encode() + b"\x00\x00\x00\x07").digest()
    assert sorteo.semilla(a, c, "H/ñu", 7) == esperado
    assert sorteo.semilla(a, c, "H/ñu", 8) != esperado != sorteo.semilla(a, "ac" * 32, "H/ñu", 7)


def test_ronda_al_menos_diez_minutos_despues():
    for h in range(HORA, HORA + 7):
        r = sorteo.ronda_del_examen(h)
        assert azar_publico.instante(r) >= h + 600 > azar_publico.instante(r - 1)


def test_congelar_exige_todo():
    assert congela()["ronda"] == RONDA
    for mal in ({"control": None}, {"entreno": None}, {"mayor": {"tipo": "modelo", "sha256": "1" * 64}}, {"candidato": {"tipo": "modelo", "sha256": SHA["candidato"]}}, {"origen": {}},
                {"banco": {**BANCO, "hora": HORA}}, {"banco": {**BANCO, "base_sha256": "3" * 64}}):
        with pytest.raises(ValueError):
            congela(**mal)
    assert congela(ensayo=True, control=None, entreno=None)["ensayo"]


def test_cambiar_algo_despues_se_nota():
    c = congela()
    a = {"ronda": RONDA, "firma": FIRMA, "azar": AZAR, "congelacion": sorteo.resumen_congelacion(c)}
    assert sorteo.comprobar_azar(c, a) == []
    assert sorteo.comprobar_azar({**c, "nombre": "y"}, a)
    assert sorteo.comprobar_azar(c, {**a, "azar": "00" * 32})
    assert sorteo.comprobar_azar({**c, "hora": HORA - 3000}, a)
    assert sorteo.comprobar_azar(c, {**a, "ronda": RONDA - 1})


def test_cinco_finales_al_ano(tmp_path):
    ruta = tmp_path / "finales.jsonl"
    for i in range(5):
        sorteo.apuntar_final(congela(hora=HORA + i * 86400), ruta)
    with pytest.raises(SystemExit, match="5 exámenes"):
        sorteo.apuntar_final(congela(hora=HORA + 6 * 86400), ruta)
    sorteo.apuntar_final(congela(hora=HORA + 366 * 86400), ruta)
    assert len(ruta.read_text().splitlines()) == 6


def test_reparto_de_tipos(tmp_path, monkeypatch):
    """Se repite la lotería del banco y se rechaza si alguien la toca."""
    from banco import loteria
    from comun.ficheros import linea_json, sha256_texto
    fs = [[f"t{i}", "cat", f"g{i // 2}"] for i in range(12)]
    d = {"familias": fs, "familias_sha256": sha256_texto(linea_json(fs)), "anunciado_unix": HORA, "ronda": RONDA, "firma": FIRMA, "azar": AZAR, "resultado": loteria.repartir(fs, bytes.fromhex(AZAR))}
    guardar_json(r := tmp_path / "l.json", d)
    s = sorteo.reparto_comprobado(r)
    assert len(s["practica"]) == 4 and len(s["examen"]) == 8
    otro = dict(d["resultado"])
    a, b = next(iter(s["practica"])), next(iter(s["examen"]))
    otro[a], otro[b] = otro[b], otro[a]
    for mal in ({"resultado": otro}, {"anunciado_unix": HORA + 10**6}, {"familias": fs[1:]}):
        guardar_json(r, {**d, **mal})
        with pytest.raises(RuntimeError):
            sorteo.reparto_comprobado(r)


# --- La congelación del banco ---

@pytest.mark.parametrize("medidas,nivel", [
    ({"1": "18/20", "2": "12/20", "3": "5/20"}, 2), ({"1": "9/20"}, 1), ({"1": [19, 20], "2": [16, 20]}, None), ({"1": "3/20", "2": "2/20"}, 1), ({"1": "15/20", "2": "16/20"}, 1),
    ({"1": "8/20", "2": "10/20"}, 1), ({"1": "20/20", "2": "19/20", "3": "0/20"}, None), ({}, None)])
def test_elegir_nivel(medidas, nivel):
    assert elegir_nivel(medidas) == nivel


def test_banco_congelado():
    assert BANCO["examen"] == {"n1": ["b", "g9", 1], "t2": ["a", "g2", 2]} and BANCO["practica"] == {"t1": ["a", "g1", 1]}  # t3 es demasiado fácil en todo
    assert BANCO["topes"] == {"HPV": 512, "matematicas": 1024, "instrucciones": 2048}
    assert BANCO["cortes"] == {"H": "0/40", "P": "0/20", "matematicas": "0/60", "instrucciones": "5/60"}
    assert sorteo.comprobar_banco(BANCO, REPARTO, "f" * 64) == []


def test_el_tope_se_sube_una_vez_si_el_original_se_corta():
    """Más del 3 % de cortes con 512 fichas en H o en P: el examen usa 1.024 y los niveles que salen con 1.024."""
    un_corte = {**SIN_CORTES, "t2": {"1": 0, "2": 1, "3": 0}}  # 1 de 40 en H: 2,5 %
    assert sorteo.congelar_banco(REPARTO, {"n1": ["b", "g9"]}, cal(un_corte), "f" * 64, hora=1)["topes"]["HPV"] == 512
    otro_nivel = {**SIN_CORTES, "t2": {"1": 9, "2": 0, "3": 9}}  # se corta mucho, pero no en el nivel elegido
    assert sorteo.congelar_banco(REPARTO, {"n1": ["b", "g9"]}, cal(otro_nivel), "f" * 64, hora=1)["topes"]["HPV"] == 512
    for t, v, n in (("t2", "2", 2), ("t1", "1", 1)):  # 5 % en H; 5 % en P
        bc = sorteo.congelar_banco(REPARTO, {"n1": ["b", "g9"]}, cal({**SIN_CORTES, t: {**SIN_CORTES[t], v: n}}, {**FAM, "t2": {"1": "19/20", "2": "14/20", "3": "9/20"}}), "f" * 64, hora=1)
        assert bc["topes"]["HPV"] == 1024 and bc["examen"]["t2"][2] == 3
        assert sorteo.comprobar_banco(bc, REPARTO, "f" * 64) == [] and sorteo.comprobar_banco({**bc, "topes": {**bc["topes"], "HPV": 512}}, REPARTO, "f" * 64)


@pytest.mark.parametrize("cambio", [{"examen": {**BANCO["examen"], "t2": ["a", "g2", 3]}}, {"examen": {"t2": ["a", "g2", 2]}}, {"nuevos": {}}, {"nuevos": {"n1": ["b", "g1"]}},
                                    {"calibracion": {**BANCO["calibracion"], "512": {"familias": {**FAM, "t2": {"1": "9/20"}}, "cortes": SIN_CORTES}}}, {"topes": {**BANCO["topes"], "HPV": 1024}}, {"publicas": {**PUBLICAS, "matematicas": {"1024": "9/60", "2048": "0/60"}}}, {"loteria_sha256": "0" * 64}, {"calibracion": {"512": {"familias": {"t2": {"1": "30/20"}}, "cortes": {}}}}])
def test_banco_retocado(cambio):
    assert sorteo.comprobar_banco({**BANCO, **cambio}, REPARTO, "f" * 64)


@pytest.mark.parametrize("corto,largo,tope", [("1/60", "0/60", 1024), ("2/60", "0/60", 2048), ("9/60", "8/60", 2048)])
def test_tope_de_matematicas(corto, largo, tope):
    """Se queda el primero con el que el original se corta como mucho el 3 %. Si no pasa ninguno, el más largo."""
    bc = sorteo.congelar_banco(REPARTO, {}, cal(publicas={**PUBLICAS, "matematicas": {"1024": corto, "2048": largo}}), "f" * 64, hora=1)
    assert bc["topes"]["matematicas"] == tope and bc["topes"]["instrucciones"] == 2048


@pytest.mark.parametrize("mal,dice", [
    ({"tablas": {"512": {"familias": {**FAM, "t1": {"1": "4/7"}}, "cortes": SIN_CORTES}, "1024": {"familias": FAM, "cortes": SIN_CORTES}}}, "menos de 8 respuestas"),
    ({"tablas": {"512": {"familias": {}, "cortes": {}}, "1024": {"familias": {}, "cortes": {}}}}, "menos de 8 respuestas"),
    ({"publicas": {"matematicas": PUBLICAS["matematicas"]}}, "públicas de instrucciones"), ({"publicas": {**PUBLICAS, "matematicas": {"1024": "0/19", "2048": "0/19"}}}, "públicas de matematicas")])
def test_calibracion_a_medias(mal, dice):
    """El banco se congela una sola vez: con pocas medidas no se deja, y el veredicto también lo mira."""
    with pytest.raises(ValueError, match=dice):
        sorteo.congelar_banco(REPARTO, {}, {**cal(), **mal}, "f" * 64, hora=1)
    guardado = {{"tablas": "calibracion"}.get(k, k): x for k, x in mal.items()}
    assert dice in sorteo.comprobar_banco({**BANCO, **guardado}, REPARTO, "f" * 64)[0]


def test_todo_el_banco_medido():
    """Un tipo que el banco tiene hoy y nadie midió no se queda fuera en silencio."""
    calibrar.comprobar_medidas(cal(), Banco())
    with pytest.raises(ValueError, match="faltan 1 tipos y niveles .nuevo, nivel 1"):
        calibrar.comprobar_medidas(cal(), Banco(mas=["nuevo"]))


@pytest.mark.parametrize("otro", [Banco(cambios=["t2"]), Banco(rotos=["t2"])])
def test_banco_que_cambia_despues_de_medir(otro, tmp_path):
    """Cambiar una solución, o perder la frase de un tipo, obliga a medir otra vez."""
    assert calibrar.cambiados(HUELLAS, Banco()) == [] and calibrar.cambiados(HUELLAS, otro) == ["t2"]
    with pytest.raises(ValueError, match="el banco ha cambiado desde que se midió.*t2"):
        calibrar.comprobar_medidas(cal(), otro)
    assert set(BANCO["huellas"]) == {"t1", "t2", "n1"} and calibrar.cambiados(BANCO["huellas"], otro) == ["t2"]
    partes = [{"base_sha256": "1", "por_nivel": 2, "huellas": h, "hechas": {}} for h in (HUELLAS, {**HUELLAS, "t2": {"niveles": [1], "huella": "x"}})]
    for i, d in enumerate(partes):
        guardar_json(tmp_path / f"{i}.json", d)
    with pytest.raises(SystemExit, match="el banco de ejercicios"):
        calibrar.unir([tmp_path / "0.json", tmp_path / "1.json"])


def test_cada_original_con_su_hermano(monkeypatch):
    """El hermano grande depende del modelo original. Uno sin hermano apuntado no puede tener examen final."""
    monkeypatch.undo()
    fichas = {k: x for k, x in sorteo.HERMANOS.items() if isinstance(x, dict)}
    assert len(fichas) >= 2 and all(len(k) == len(x["sha256"]) == 64 and x["url"].startswith("https://") and "/main/" not in x["url"] and x["bytes"] > 0 and x["licencia"] for k, x in fichas.items())
    c = {"banco": {"hora": 0, "base_sha256": "x"}, "hora": 1, "base": {"sha256": "x"}, "candidato": {"tipo": "lora"}, "control": 1, "entreno_sha256": "e", "origen_respuestas": {"a": 1}}
    for base, x in fichas.items():
        suya = {**c, "base": {"sha256": base}, "banco": {"hora": 0, "base_sha256": base}}
        assert sorteo.requisitos({**suya, "mayor": {"sha256": x["sha256"]}}) == []
        for otro in (*(y["sha256"] for y in fichas.values() if y != x), base):
            assert "hermano grande" in sorteo.requisitos({**suya, "mayor": {"sha256": otro}})[0]
    assert "hermano grande" in sorteo.requisitos({**c, "mayor": {"sha256": "y"}})[0]


def test_tipos_nuevos_solo_de_examen():
    """Los que llegan después del sorteo valen si no son hermanos de uno practicado ni usan su misma frase."""
    F = lambda c, g, f="": SimpleNamespace(categoria=c, grupo=g, frase=f)
    fam = {"t1": F("a", "g1", "f1"), "t2": F("a", "g2"), "t3": F("b", "g3")}
    assert sorteo.tipos_nuevos(REPARTO, {**fam, "n1": F("b", "g9", "f9")}) == {"n1": ["b", "g9"]}
    for mala in (F("b", "g1", "f9"), F("b", "g9", "f1")):
        with pytest.raises(RuntimeError):
            sorteo.tipos_nuevos(REPARTO, {**fam, "n1": mala})


def test_el_sorteo_de_verdad_se_sostiene():
    r = sorteo.reparto_comprobado()
    assert len(r["practica"]) + len(r["examen"]) == 130 and not {x[1] for x in r["practica"].values()} & {x[1] for x in r["examen"].values()}


def test_se_ve_al_hermano_grande():
    """Los tipos hermanos cuentan como uno, y solo se mira el nivel elegido."""
    tipos = {"a1": ["c", "g1", 1], "a2": ["c", "g1", 2], "b": ["c", "g2", 1], "d": ["c", "g3", 1]}
    mias = {"a1": {"1": "4/8", "2": "0/8"}, "a2": {"1": "8/8", "2": "2/8"}, "b": {"1": "4/8"}, "d": {"1": "4/8"}}
    suyas = {"a1": {"1": "3/4", "2": "4/4"}, "a2": {"1": "0/4", "2": "3/4"}, "b": {"1": "3/4"}}  # d no se midió
    v = calibrar.ventaja(mias, suyas, tipos)
    assert v.n == 2 and v.media == (Fraction(3, 8) + Fraction(1, 4)) / 2
    assert calibrar.ventaja(mias, mias, tipos).p == 1


def test_calibracion_por_partes(tmp_path):
    """Cada respuesta es [bien, fichas, corte, otro idioma]. Con un tope de 512, una de 600 fichas se habría cortado."""
    a, b = tmp_path / "a.json", tmp_path / "b.json"
    comun = {"base_sha256": "1", "por_nivel": 2, "huellas": HUELLAS}
    guardar_json(a, {**comun, "hechas": {"t|1|0": [1, 40, 0, 0], "t|2|0": [0, 1024, 1, 0], "E|ifeval_es|7": [1, 2048, 1, 0], "M|mgsm_es|3": [1, 1500, 0, 0]}})
    guardar_json(b, {**comun, "hechas": {"t|1|1": [1, 600, 0, 1], "u|1|0": [1, 512, 0, 0], "E|ifeval_es|9": [1, 80, 0, 0], "N|gsm8k_en|2": [0, 90, 0, 0]}})
    r = calibrar.unir([a, b])
    assert r["tablas"]["512"] == {"familias": {"t": {"1": "1/2", "2": "0/1"}, "u": {"1": "1/1"}}, "cortes": {"t": {"1": 1, "2": 1}, "u": {"1": 0}}}
    assert r["tablas"]["1024"] == {"familias": {"t": {"1": "2/2", "2": "0/1"}, "u": {"1": "1/1"}}, "cortes": {"t": {"1": 0, "2": 1}, "u": {"1": 0}}}
    assert r["publicas"] == {"instrucciones": {"2048": "1/2"}, "matematicas": {"1024": "1/2", "2048": "0/2"}} and r["otro_idioma"] == "1/8"
    assert r["cortes_por_bloque"]["M"] == {"matematicas con 1024": "1/1", "matematicas con 2048": "0/1"}
