"""La puerta de procedencia tiene que cerrarse ante cada trampa que se nos ocurra."""

import copy
import hashlib

import pytest

from banco import construir as co
from banco import familias as fa
from banco import loteria, marcar, puerta
from banco.frases import Frases
from banco.puerta import revisar_codigo, revisar_ejercicio
from comun.aleatorio import Azar, semilla
from comun.ficheros import RAIZ, leer_json, leer_jsonl, sha256_fichero
from test_familias import FR


def limpio(n="lista.primeros"):
    return co.expandir(co.fabricar(n, "puerta", 1, FR))


def test_el_codigo_que_fabrica_ejercicios_esta_limpio():
    for g in puerta.GENERADORES:
        r = puerta.AQUI / g
        if r.exists():
            assert revisar_codigo(r.read_text("utf-8"), g) == []


@pytest.mark.parametrize("codigo,mal", [
    ('x = "Calcula la suma de estos números"', True),
    ('x = f"Calcula {a} la suma de {b}"', True),
    ('def f():\n    "Explica qué hace esta función tan larga"\n    return 1', False),
    ('x = cita("Calcula la suma de estos números", fuente="sni")', False),
    ('x = cita("Calcula la suma de estos números", fuente="inventada")', True),
    ('x = cita("Calcula la suma de estos números")', True),
    ('raise ValueError("esto es un aviso para quien programa")', False),
    ('partes.append("esto es una frase colada en una lista")', True),
    ('x = "uno dos tres"', False),
    ('x = ["Responde solo con el número final"]', True),
    ('x = {"k": "Responde solo con el número final"}', True),
    ('x = "tasks/task063_first_i_elements.json una_cosa otra_cosa mas_cosas y_mas"', False),
])
def test_textos_en_el_codigo(codigo, mal):
    assert bool(revisar_codigo(codigo)) is mal


def test_ejercicio_limpio_y_trampas():
    e = limpio()
    assert revisar_ejercicio(e, FR) == []

    def con(**k):
        x = copy.deepcopy(e)
        x["procedencia"]["partes"][0].update(k)
        return revisar_ejercicio(x, FR)
    assert con(licencia="CC-BY-NC-4.0") and con(licencia="") and con(fuente="wildchat") and con(quien="") and con(quien="claude")
    assert con(url="") and con(lugar="") and con(frase="sni/inventada")
    assert con(texto=e["procedencia"]["partes"][0]["texto"] + " Responde deprisa")
    sin = copy.deepcopy(e)
    del sin["procedencia"]
    assert revisar_ejercicio(sin, FR) == ["sin procedencia"]


def test_frase_escrita_a_trozos_por_el_programa():
    """Partir una frase en trocitos cortos engaña al control del código, pero no al del ejercicio."""
    e = limpio()
    e["procedencia"]["partes"].append({"texto": " Contesta " + "sin " + "explicar", "fuente": "programa", "licencia": "Apache-2.0", "quien": "programa"})
    e["enunciado"] += " Contesta sin explicar"
    assert any("palabras puestas por el programa" in m for m in revisar_ejercicio(e, FR))


def test_palabras_escondidas_en_un_hueco():
    e = limpio("cuenta.suma")
    p = e["procedencia"]["partes"][0]
    p["texto"] = p["texto"].replace(".", " y explícalo bien.")
    e["enunciado"] = p["texto"]
    assert any("huecos" in m for m in revisar_ejercicio(e, FR))


def test_fuente_de_examen_prohibida(monkeypatch):
    e = limpio("orden.intencion")
    monkeypatch.setitem(puerta.FUENTES, "massive", {**puerta.FUENTES["massive"], "uso": "examen"})
    assert "fuente reservada para exámenes" in revisar_ejercicio(e, FR)


def test_frase_sin_fecha_anterior_a_claude(monkeypatch):
    e = limpio()
    f = e["procedencia"]["partes"][0]["frase"]
    monkeypatch.setattr(puerta, "_fechas", lambda: {f: {"antes_de": "2023-03-14"}})
    assert any("anterior a Claude" in m for m in revisar_ejercicio(e, FR))
    monkeypatch.setattr(puerta, "_fechas", dict)
    assert any("anterior a Claude" in m for m in revisar_ejercicio(e, FR))


def test_preguntas_generales():
    """También sirven para entrenar, así que pasan por la puerta: copia entera de una persona y con día anterior a Claude."""
    bien = {"id": "r", "corrector": "recuerdo", "enunciado": "hola", "procedencia": {"generador": "x", "partes": [
        {"texto": "hola", "fuente": "oasst2", "licencia": "Apache-2.0", "quien": "personas", "url": "https://x", "lugar": "f#1", "escrito": "2023-02-12"}]}}
    assert revisar_ejercicio(bien, FR) == []
    for k, v in (("escrito", "2023-03-14"), ("escrito", ""), ("escrito", "antes de 2023"), ("quien", "programa"), ("lugar", ""), ("traduccion", {"modelo_sha256": "0" * 64})):
        e = copy.deepcopy(bien)
        e["procedencia"]["partes"][0][k] = v
        assert revisar_ejercicio(e, FR), (k, v)
    e = copy.deepcopy(bien)
    e["procedencia"]["partes"].append({**e["procedencia"]["partes"][0], "texto": ""})
    assert revisar_ejercicio(e, FR), "no puede tener dos partes"
    e = limpio()
    del e["procedencia"]["semilla"]
    assert "falta semilla" in revisar_ejercicio(e, FR), "a un ejercicio fabricado se le sigue pidiendo todo"


def test_repetidos():
    e = limpio()
    assert any("repetido" in m for m in puerta.revisar_todo([e, e], FR))


def test_loteria_repartible_y_por_grupos():
    fs = loteria.lista()
    a = loteria.repartir(fs, bytes(32))
    assert a == loteria.repartir(list(reversed(fs)), bytes(32)) and a != loteria.repartir(fs, bytes([1]) * 32)
    grupos = {}
    for n, c, g in fs:
        grupos.setdefault((c, g), set()).add(a[n])
    assert all(len(v) == 1 for v in grupos.values()), "un grupo ha quedado partido"
    for c in {x[1] for x in fs}:
        de = [n for n, cc, _ in fs if cc == c]
        assert sum(a[n] == "entrenar" for n in de) >= len(de) / 3
    assert sum(x == "examen" for x in a.values()) >= 60, "hacen falta 60 tipos reservados"


def test_azar_repetible_y_sin_sesgo():
    assert Azar("a", 1).octetos(8) == hashlib.sha256(semilla("a", 1) + bytes(8)).digest()[:8]
    assert semilla("ab", "c") != semilla("a", "bc")
    z = Azar("sesgo")
    n = [0] * 6
    for _ in range(6000):
        n[z.entero(0, 5)] += 1
    assert max(n) - min(n) < 250
    assert sorted(z.mezclar(range(50))) == list(range(50)) and len(set(z.muestra(range(9), 9))) == 9


def test_marcas_de_intentos():
    e = co.fabricar("cuenta.suma", "marcas", 1, FR)
    rec = {"id": "r1", "corrector": "recuerdo", "parametros": {}}
    textos = {1: e["parametros"]["respuesta"], 2: "0", 3: "Respuesta: " + e["parametros"]["respuesta"]}
    ys = [{"f": [1], "x": "eog"}, {"f": [2], "x": "eog"}, {"f": [3], "x": "largo"}, {"f": [3], "x": "eog"}]
    ms = marcar.marcar({e["id"]: e, "r1": rec}, {(e["id"], 7): ys, ("r1", 7): ys[:1]}, lambda f: textos[f[0]])
    assert [m["ok"] for m in ms if m["e"] == e["id"]] == [True, False, False, True], "lo cortado no cuenta aunque acierte"
    assert [m["ok"] for m in ms if m["e"] == "r1"] == [False]
    with pytest.raises(ValueError):
        marcar.marcar({}, {("otro", 1): ys}, lambda f: "")


def test_mismo_ejercicio_siempre_el_mismo_identificador():
    a, b = (co.fabricar("cuenta.suma", "id", 3, FR) for _ in range(2))
    assert a["id"] == b["id"] and a["id"].startswith("es1-") and len(a["id"]) == 24
    assert set(a) == {"id", "familia", "idioma", "enunciado", "corrector", "parametros", "procedencia"}, "campos de tipos.Ejercicio"


def test_el_banco_aparta_uno_de_cada_cuatro():
    n = sum(co.apartado(co.fabricar("cuenta.suma", "apartado", i, FR)) for i in range(400))
    assert 70 <= n <= 130
    ej, fuera = co.fabrica(["verbo.gerundio"], "x", FR, {"verbo.gerundio": 500})
    assert not any(co.apartado(e) for e in ej) and 100 <= len(ej) <= 150 and fuera["familia agotada"] == 1


def test_ningun_enunciado_lleva_fichas_especiales():
    for n in fa.FAMILIAS:
        e = co.fabricar(n, "especiales", 0, FR)
        assert not any(x in e["enunciado"] for x in ("<|", "|>", "<turn", "<eos>", "<bos>", "[INST]", "</s>"))


def test_traducciones_de_problemas():
    from banco.gsm8k import problema_en_la_traduccion as f
    en = "Ann has 12 apples and buys three more. How many apples does she have in total now?"
    assert f(en, "Ana tiene 12 manzanas y compra tres más. ¿Cuántas manzanas tiene en total ahora?") == ""
    assert f(en, "Ana tiene 13 manzanas y compra tres más. ¿Cuántas manzanas tiene en total ahora?") == "cambian los números"
    assert f(en, en) == "otro idioma"
    assert f(en, "¿12 y tres de la una?") == "tamaño raro"


def test_lo_publicado_esta_entero():
    """Lo que hay en datos/es-1 es lo que dice su manifiesto, lo hizo el código de ahora y pasa la puerta."""
    d = RAIZ / "datos" / "es-1"
    man, banco = leer_json(d / "manifiesto.json"), leer_jsonl(d / "banco.jsonl")
    assert sha256_fichero(d / "banco.jsonl") == man["sha256"] and len(banco) == man["ejercicios"]
    assert man["codigo_sha256"] == co.codigo_sha256(), "se ha cambiado el código o las frases: hay que rehacer el banco"
    assert {e["familia"] for e in banco} == {f for f, x in leer_json(loteria.RUTA)["resultado"].items() if x == "entrenar"}, "solo tipos sorteados para entrenar"
    assert puerta.revisar_todo([co.expandir(e) for e in banco + leer_jsonl(d / "recuerdo.jsonl")], Frases()) == []
