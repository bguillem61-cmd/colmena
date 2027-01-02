"""Qué carrera vale cuando una semana tiene varias y no tiene nota. La regla sola se compara con la del programa en pruebas/diferencial.py turnos; aquí, qué carreras de las que enseña un puesto entran, y qué se dice de la que se pagó."""

import hashlib
import json
import sys
from pathlib import Path

import pytest

MEJORA = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(MEJORA)]
from premios import semana  # noqa: E402

c2, DIA, GEN = semana.c2, 86400, 1_800_000_000
RED = {"contratos": {"genesis": GEN, "liquidador": "0x" + "11" * 20, "registro": ""}, "perfil": {"dia": DIA, "ensenar": {"receta": "buena", "parte": 700}}, "aspirante": ""}
LUNES = 1000 * GEN  # el comienzo de la semana 0, en milésimas
AZAR = bytes(32)
POR_SITIO = [5, 9, 4, 1, 2, 8, 3, 7, 6]  # con ese azar, los puestos del que va el primero al que va el último
sha = lambda x: hashlib.sha256(str(x).encode()).hexdigest()


def test_el_orden_de_los_puestos():
    """Los mismos números que en interno/libro/turno_test.go y en el protocolo."""
    def sale(azar):
        sitios = semana.orden_de_la_semana(azar)
        return [i + 1 for i in sorted(range(9), key=sitios.__getitem__)]
    assert sale(AZAR) == POR_SITIO and sale(b"\xab" * 32) == [5, 4, 6, 7, 3, 1, 9, 2, 8]


def test_cada_carrera_es_de_una_sola_semana():
    corte = LUNES + 1000 * (7 * DIA - 3 * 3600)  # lo que se abre en las tres últimas horas ya es de la siguiente
    for abrio, quiero in ((1, 0), (LUNES - 10**9, 0), (LUNES, 0), (corte - 1, 0), (corte, 1), (corte + 7000 * DIA, 2), (0, None), (-5, None), (None, None), (1.5, None), (True, None), ("7", None), (2**63, None)):
        assert semana.semana_de(RED, abrio) == quiero, abrio


class Puesto:
    """Enseña las carreras que se le pongan: cada una, quién la abrió (de 1 a 9; 0, nadie), cuándo y a qué horas cerró sus pasos, en DIA desde el comienzo de la semana 0."""

    def __init__(s, m):
        s.l, s.sin, s.toma, s.se_fue = {}, set(), {}, {}  # cuándo la tomó otra mesa con los votos de casi nadie, y cuándo dejó alguien su puesto, en DIA
        m.setattr(c2, "bajar", s.bajar)
        m.setattr(semana, "solo_cadena", s.cadena)
        m.setattr(semana, "tomada", lambda conf, es: {"pocos": int(LUNES + 1000 * DIA * s.toma[conf["id"]]) if conf["id"] in s.toma else 0, "pronto": 0})

    def pon(s, nombre, puesto, abrio, *pasos, **k):
        i = sha(nombre)
        es = [{"id": sha(f"{nombre} {n}"), "paso": True, "ms": int(LUNES + 1000 * DIA * x), "quien": f"cuenta {puesto}", "huella": sha(f"h {nombre} {n}"), "fin": n == len(pasos) - 1} for n, x in enumerate(pasos)]
        s.l[i] = {"id": i, "receta": "buena", "relevo": {"desde": int(LUNES + 1000 * DIA * abrio)}} | k, es
        return i

    def bajar(s, u):
        assert u == "http://puesto/v1/carreras"
        return json.dumps({"carreras": [{"id": i} for i in s.l]}).encode()

    def cadena(s, base, i, huella=""):
        semana.pide(i in s.l, "la cadena está rota")
        if i in s.sin:
            raise OSError("404")
        return s.l[i]

    def hay(s, e=0):
        sentado = lambda q, t: int(q.split()[1]) - 1 if q != "cuenta 0" and t < GEN + DIA * s.se_fue.get(q, 99) else None
        return semana.por_turno(RED, None, "http://puesto", None, e, lambda w: {""}, lambda w: None, sentado, "", lambda ronda: AZAR if ronda == semana.ronda_del_orden(RED, e) else pytest.fail("esa no es la ronda"))


def test_que_carreras_entran_y_por_que_orden(monkeypatch):
    p = Puesto(monkeypatch)
    ultimo = p.pon("la del último", 6, 0, .1, 6.9)
    corta = p.pon("la del primero, que no llega a un DIA", 5, 0, .1, .999)
    primero = p.pon("la del segundo", 9, 3, 3.1, 4)
    larga = p.pon("otra suya, que dura más", 9, .5, .6, 4)
    for k, (puesto, abrio, *pasos) in {"no la abrió ningún puesto": (0, 0, .1, 6.9), "de la semana siguiente, abierta en el último rato": (5, 6.9, 6.95, 9), "de la semana de antes de que se mire": (5, 7.5, 8, 9), "no dio ningún paso esa semana": (5, 1, 7.1, 7.2), "cierra su primer paso antes de abrirse": (5, 2, 1, 6.9)}.items():
        p.pon(k, puesto, abrio, *pasos)
    p.pon("de otra receta", 5, 0, .1, 6.9, receta="mala")
    p.pon("de otra IA", 5, 0, .1, 6.9, aspirante="a" * 64)
    p.pon("de otra red", 5, 0, .1, 6.9, extras={"red": "0x" + "22" * 20})
    p.pon("parte de algo que no se usaba", 5, 0, .1, 6.9, parte_de="b" * 64)
    hay = p.hay()
    assert [(x["carrera"], x["puesto"]) for x in hay] == [(larga, 9), (primero, 9), (ultimo, 6), (corta, 5)] and not any(x["falta"] for x in hay)
    # Cuenta lo que hubiera hasta que se cierra la entrega, diez DIA después; lo de la semana siguiente, para saber hasta dónde, pero no para lo que duró.
    p.l[corta][1].append({"id": sha("tarde"), "paso": True, "ms": LUNES + 1000 * DIA * 16, "quien": "x", "huella": "", "fin": True})
    p.l[corta][1].append({"id": sha("muy tarde"), "paso": True, "ms": LUNES + 1000 * DIA * 17, "quien": "x", "huella": "", "fin": True})
    assert p.hay()[-1] == {"carrera": corta, "ultimo": sha("tarde"), "puesto": 5, "falta": ""}


def test_lo_que_duro_llega_hasta_que_la_toma_otra_mesa(monkeypatch):
    """La del que va el primero se apagó a las cuatro horas. Quien va detrás la toma con los votos de casi nadie y le pone pasos hasta el domingo: sigue siendo de cuatro horas."""
    p = Puesto(monkeypatch)
    apagada, buena = p.pon("se apagó", 5, 0, .1, .17, .5, 3, 6.9), p.pon("la de toda la semana", 8, .3, .4, 6.9)
    va = lambda: [x["carrera"] for x in p.hay()]
    assert va() == [apagada, buena]
    p.toma[apagada] = .3
    assert va() == [buena, apagada]
    p.toma[apagada] = 3.5  # a la que ya había durado un DIA no le pasa nada
    assert va() == [apagada, buena]


def test_si_el_puesto_cambia_de_manos_vale_la_de_quien_lo_tiene(monkeypatch):
    p = Puesto(monkeypatch)
    fuera, dentro = p.pon("la de quien se fue, con fecha de antes", 5, 0, .1, 6.9), p.pon("la de quien llega", "5 bis", 3, 3.1, 6.9)
    va = lambda: [x["carrera"] for x in p.hay()]
    assert va() == [fuera, dentro]
    p.se_fue["cuenta 5"] = 2.9
    assert va() == [dentro, fuera]
    detras = p.pon("la del puesto siguiente", 9, 0, .1, 6.9)
    assert va() == [dentro, fuera, detras]  # es entre las dos: las de los demás, por su sitio


def test_quien_tomo_una_carrera_lo_dice_su_cadena(tmp_path):
    """Con las reglas de verdad, y lo mismo que dice el programa que la comprueba entera (enjambre/registros.py). De quién es la semana depende de si fue antes de lo que se examina."""
    sys.path[:0] = [str(MEJORA / d) for d in ("enjambre/pruebas", "entrenar/pruebas")]
    import relevistas as rv
    from enjambre import cuentas as cu
    from enjambre import registros
    from entrenar import formatos as fo
    from test_relevo import cadena_a_mano
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "desde": 0, "nuevas": 99, "joven": 10})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(5)]
    for antes, votan, quiero in ((12, k[:1], "pocos"), (12, k, ""), (3, k, "pronto")):
        cad, paso, relevo = cadena_a_mano(conf, mesa)
        for _ in range(antes):
            paso(k, repasan=True)
        examinado, acaba = cad.ultimo, cad.ms + 6000
        relevo(votan, k[0], ms=6000)
        paso(k, quien=k[0], repasan=True)
        es = [{"id": e.id, "paso": e.tipo == "paso", "ms": e.c["ms"], "linea": fo.linea(e.s).encode()} for e in cad.es]
        toma = semana.tomada(conf, es)
        assert toma == registros.tomada(cad) == {"pocos": 0, "pronto": 0} | ({quiero: acaba} if quiero else {})
        assert semana.es_de_nadie(toma, es, 1 << 60, None) == semana.es_de_nadie(toma, es, 1 << 60, cad.ultimo) == bool(quiero)
        assert not semana.es_de_nadie(toma, es, 1 << 60, examinado) and not semana.es_de_nadie(toma, es, acaba, None)  # después de lo que se examina, o de que acabe la semana
        with pytest.raises(semana.NoVale, match="no cumple las reglas"):
            semana.tomada(conf, [x for x in es if x["id"] != examinado])
        assert semana.tomada(conf, es[:antes]) == {"pocos": 0, "pronto": 0}


def test_de_la_que_no_se_sabe_de_donde_parte_se_dice(monkeypatch):
    p = Puesto(monkeypatch)
    buena = p.pon("la buena", 4, 0, .1, 6.9)
    duda = p.pon("sigue a una que no enseña nadie", 5, 0, .1, 6.9, parte_de="b" * 64, sigue_a="c" * 64, huella="d" * 64)
    assert [(x["carrera"], bool(x["falta"])) for x in p.hay()] == [(duda, True), (buena, False)]


def test_vale_la_primera_con_trabajo():
    l = [{"carrera": c, "falta": "algo" if c == "duda" else ""} for c in ("duda", "no cuadra", "vacía", "sin ficheros", "buena", "detrás")]
    mirado = []

    def contar(x):
        mirado.append(x["carrera"])
        if x["carrera"] == "no cuadra":
            raise semana.NoVale("no cuadra")
        if x["carrera"] == "sin ficheros":
            raise OSError("404")
        return {} if x["carrera"] == "vacía" else {"a": 5}
    vale, faltan = semana.la_que_vale(l, contar)
    assert vale["carrera"] == "buena" and [x["carrera"] for x in faltan] == ["duda", "sin ficheros"] and mirado == ["no cuadra", "vacía", "sin ficheros", "buena"]  # las que van detrás ni se miran
    assert semana.la_que_vale(l[1:3], contar)[0]["carrera"] == "vacía" and semana.la_que_vale([], contar) == (None, [])


def test_se_dice_si_la_pagada_era_la_que_tocaba(monkeypatch, capsys):
    p = Puesto(monkeypatch)
    primero, segundo = p.pon("la del primero", 5, 0, .1, 6.9), p.pon("la del segundo", 9, 0, .1, 6.9)
    hizo = {primero: {"a": 5}, segundo: {"b": 9000}}

    def dice(pagada):
        c2.decir_cual_tocaba(semana, p.hay(), pagada, lambda x: hizo[x["carrera"]])
        return capsys.readouterr().out
    assert dice(primero) == "esa época no tiene nota, y se podían pagar 2 carreras: se pagó la que va antes, la del puesto 5\n"
    for pagada, como in ((segundo, f"Se pagó la {segundo[:12]}…"), ("-", "Se cerró sin pagar ninguna")):
        x = dice(pagada)
        assert x.startswith("OJO: ") and f"la que va antes es la {primero[:12]}…, que abrió el puesto 5. {como}" in x
    hizo[primero] = {}  # la del primero no tiene trabajo comprobado: tocaba la otra
    assert not dice(segundo).startswith("OJO") and "Se pagó la" in dice(primero)
    del p.l[segundo]
    assert dice(primero) == ""  # una sola: no hay nada que decir
