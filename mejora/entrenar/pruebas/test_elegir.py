"""La regla de elección: manda el sorteo entre todas las tareas repartidas, y nadie gana nada callándose una.

Los intentos son números sin significado: solo para pruebas."""

import hashlib
import json

import pytest

import diminuto as di
from entrenar import elegir as el
from entrenar import filtro
from entrenar import formatos as fo
from entrenar.plantilla import Plantilla

AZAR = b"s" * 32
N1, N2, N3 = ("0x" + x * 20 for x in ("11", "22", "33"))


def corregir(_e, texto):
    return di.Nota(texto.startswith("7"))


def ys(aciertos: int, base: int, cortar=()) -> list[dict]:
    """Ocho intentos distintos; empiezan por 7 los que están bien."""
    return [{"f": [7 if a < aciertos else 5, base, a], "x": "largo" if a in cortar else "eog"} for a in range(8)]


def montar(casos: dict, extra=None, azar=AZAR):
    """casos: {ejercicio: {tarea: intentos o None si nadie la entregó}}"""
    banco = {e: di.ejercicio(int(e)) | {"id": e, "familia": f"solo-pruebas/{int(e) % 2}"} | (extra or {}).get(e, {}) for e in casos}
    asignadas = [(e, t) for e, ts in casos.items() for t in ts]
    intentos = {(e, t): y for e, ts in casos.items() for t, y in ts.items() if y is not None}
    return el.Eleccion(banco, asignadas, intentos, azar, corregir, di.Letras.texto), banco, intentos


def revisar(intentos, malos=()):
    return {(e, t, a): {"apto": (e, t, a) not in malos, "v": [*y["f"], 106]} for (e, t), rs in intentos.items() for a, y in enumerate(rs)}


T = (5, fo.CERO, 0)


def test_cuentas_y_limites():
    x, _, intentos = montar({str(n): {T: ys(n, n)} for n in range(9)})
    assert [d["e"] for d in x.aprendibles()] == [str(n) for n in range(1, 8)]
    control, placebo, inf = x.filas(revisar(intentos))
    por = {}
    for tipo, e, t, a in control:
        assert tipo == "acierto" and a < int(e)
        por.setdefault(e, []).append(a)
    assert por == {"1": [0], **{str(n): [0, 1] for n in range(2, 7)}}  # los dos primeros aciertos; 7 y 8 ya se saben
    assert len(placebo) == len(control) and any(a >= int(e) for _, e, _, a in placebo)
    assert inf["motivos"]["ya se sabe"] == 2 and inf["motivos"]["nadie acierta"] == 1


def test_manda_el_sorteo_y_nadie_gana_callando():
    ts = [(5, N1, 0), (5, N2, 3), (6, N3, 1)]
    orden = el.orden_tareas(ts, AZAR)
    assert orden != el.orden_tareas(ts, b"t" * 32) or orden != el.orden_tareas(ts, b"u" * 32)
    buenas = {t: ys(3, i) for i, t in enumerate(ts)}
    x, _, _ = montar({"1": buenas})
    assert x.orden["1"] == orden and {t for _, _, t, _ in x.filas(revisar(x.intentos))[0]} == {orden[0]}
    # Si quien tenía la primera no la entrega, no se pasa a la segunda: hay que repetirla.
    with pytest.raises(el.Faltan) as f:
        montar({"1": buenas | {orden[0]: None}})
    assert f.value.tareas == [("1", orden[0])]
    montar({"1": buenas | {orden[1]: None}})  # las que no salen no hacen falta
    with pytest.raises(ValueError, match="nadie había repartido"):
        el.Eleccion({"1": di.ejercicio(1) | {"id": "1"}}, [("1", ts[0])], {("1", ts[0]): ys(1, 1), ("1", ts[1]): ys(1, 1)}, AZAR, corregir, di.Letras.texto)


def test_cortadas_repetidas_y_no_aptas():
    y = ys(4, 1, cortar=(0,))
    y[2]["f"] = list(y[1]["f"])
    x, _, intentos = montar({"1": {T: y}})
    assert x.aciertos("1") == 3
    assert [a for *_, a in x.filas(revisar(intentos))[0]] == [1, 3]  # la 0 está cortada y la 2 es igual que la 1
    x, _, intentos = montar({"1": {T: y}})
    assert [a for *_, a in x.filas(revisar(intentos, malos={("1", T, 1)}))[0]] == [2, 3]
    with pytest.raises(ValueError, match="falta repasar"):
        x.filas({})


def test_tope_por_tipo():
    casos = {str(2 * n): {T: ys(2, n)} for n in range(60)}
    x, _, intentos = montar(casos)
    control, placebo, inf = x.filas(revisar(intentos), por_tipo=80)
    assert len(control) == 80 == len(placebo) and inf["motivos"]["filas fuera por el tope de su tipo"] == 40


def test_recuerdo_sin_corregir():
    x, _, intentos = montar({"1": {T: ys(0, 1, cortar=(0,))}}, {"1": {"corrector": "recuerdo"}})
    control, placebo, _ = x.filas(revisar(intentos))
    assert [(t, a) for t, _, _, a in control] == [("recuerdo", 1), ("recuerdo", 2)] and control == placebo
    assert x.aprendibles() == [] and x.marcas() == []


def test_reservados_y_origen():
    x, _, _ = montar({"1": {T: ys(2, 1)}, "2": {T: None}, "3": {T: None}, "4": {T: None}}, {
        "2": {"nunca_entrenar": True}, "3": {"procedencia": {"fuente": "eu_tasks.py"}}, "4": {"procedencia": {}}})
    assert x.ejercicios == ["1"] and sum(v for k, v in x.porque.items() if k.startswith("fuera")) == 3


def test_datos_repetibles():
    casos = {str(n): {T: ys(1 + n % 6, n), (6, N1, 2): ys(3, 100 + n)} for n in range(30)}
    pl, salen = Plantilla(di.MANIFIESTO, di.Letras.fichas), []
    for orden in (sorted(casos), sorted(casos, reverse=True)):
        x, banco, intentos = montar({e: casos[e] for e in orden})
        filas, _, inf = x.filas(revisar(intentos))
        d = el.filas_datos(filas, banco, intentos, revisar(intentos), pl)
        assert all(len(f["v"]) == len(f["y"]) + 1 for f in d)
        salen.append(hashlib.sha256((json.dumps(d) + json.dumps(inf, sort_keys=True)).encode()).hexdigest())
    assert salen[0] == salen[1]


def test_filtro_de_datos_personales():
    # Datos inventados con la forma de los de verdad; el IBAN es el de ejemplo de la norma y el documento, 12345678.
    malos = {"correo": "a_b.c@ejemplo.org", "enlace": "https://x.y/z", "cuenta bancaria": "GB82 WEST 1234 5698 7654 32",
             "documento de identidad": "12345678Z", "teléfono": "612 345 678", "posible nombre completo": "Aaaa Bbbb Cccc"}
    for motivo, t in malos.items():
        assert filtro.dato_personal(f"1 2 {t} 3") == motivo, t
    for t in ("12345678A", "1.234.567,89", "443*31=13733", "612345", "2554+7003-698=8859", "[612, 345, 678]", "3,141592653589793", "12:30",
              "15/01/2020", "Aaaa bbbb", "{\"a\": 612345678.5}", "x^2 + 3x - 4"):
        assert filtro.dato_personal(t) == "", t


def test_palabras_comunes():
    c = filtro.palabras_comunes(["aaaa bbbb 12"])
    assert c == {"aaaa", "bbbb"} and filtro.dato_personal("**Aaaa Bbbb**", c) == "" and filtro.dato_personal("Cccc Dddd", c)


def test_origen():
    e = di.ejercicio(1)
    assert filtro.motivo(e) == "" and "sistema" in filtro.origen_malo(e | {"sistema": "1"})
    assert filtro.origen_malo(e | {"procedencia": {"fuente": "GSM8K train"}}) and filtro.origen_malo(e | {"procedencia": None})
