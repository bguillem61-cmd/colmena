import json
import sys
from fractions import Fraction
from pathlib import Path

import pytest

from abierto import campana as ca


def test_formulas():
    """Las cuentas de la norma, hechas a mano."""
    assert ca.tramos([0.5] * 40) == [4000, 1000]  # 32 posiciones: tope 4; las 8 que quedan: tope 1
    assert ca.tramos([0.0] * 31 + [0.9] + [0.1]) == [900, 100] and ca.tramos([]) == []
    assert ca.tramos([0.9, 0.0, 0.0]) == [375]  # pocas fichas: también cuenta como mucho 0,125 por cada una
    assert [ca.pagadas(100, w) for w in (0, 6000, 6001, 6124, 6125, 10000, 18499, 18500, 99999)] == [0, 0, 0, 0, 1, 32, 99, 100, 100]


def fila(q, t="x", n=1):
    return {"q": q, "b": "P", "t": t, "n": n, "ej": {"corrector": "numero/1", "enunciado": "2 + 2 =", "idioma": "es", "parametros": {"respuesta": "4"}}}


def respuestas(filas, casos):
    """casos: {tipo: (evidencia en milésimas, fichas, final)}. La cuarta respuesta de cada tipo está mal."""
    return [{"q": f["q"], "a": 1, "texto": "4" if f["q"][-1] != "3" else "5", "fichas": casos[f["t"]][1], "fin": casos[f["t"]][2], "w": [casos[f["t"]][0] - 100, 100]} for f in filas]


def test_quien_entra_y_por_que_no():
    casos = {"bueno": (30000, 200, "eog"), "corto": (12000, 60, "eog"), "facil": (9000, 150, "eog"), "cortado": (90000, 1024, "largo"), "corrector": (30000, 200, "eog"), "barato": (12000, 400, "eog")}
    filas = [fila(f"{t}-{i}", t) for t in casos for i in range(4)]
    rs = respuestas(filas, casos)
    r, f = ca.elegir(filas, rs, {"corrector": Fraction(5, 100)})
    r = {x["tipo"]: x for x in r}
    assert {t for t, x in r.items() if x["entra"]} == {"bueno"}
    for t, dice in (("corto", "típica de 60 fichas"), ("facil", "evidencia típica de 9,0"), ("cortado", "solo acaban 0 de 4"), ("corrector", "se equivoca en el 5 %"), ("barato", "la franja va de")):
        assert any(dice in p for p in r[t]["por_que"]), (t, r[t]["por_que"])
    assert r["bueno"]["aciertan"] == 0.75 and round(ca.por_cien([r["bueno"]]), 1) == round(100 * 192 / 207.5, 1) and ca.por_cien([r["facil"]]) > 0
    assert not any(x["entra"] for x in ca.elegir(filas, rs, None)[0])  # sin comprobar los correctores no entra nadie
    t = ca.informe(list(r.values()), f)
    assert "Entran 1 de 6" in t and "| bueno | 1 | 30,0 | 100 | 75 | 200 | 93 |" in t
    with pytest.raises(SystemExit):
        ca.elegir(filas, rs[1:], None)


def test_elegir_entre_identidades():
    igual, uno_mejor = [(400, 1000)] * 20, [(400, 1000)] * 19 + [(800, 1000)]
    assert abs(ca.ganancia(igual)) < 1e-9 and 0.3 < ca.ganancia(uno_mejor) < 1  # con 50 listas casi siempre hay alguna que empieza por el bueno
    assert ca.ganancia([(400, 1000), (440, 1000)] * 10) < 0.08


def test_franja():
    """Diez tipos que pagan entre 70 y 73, tres que pagan 20 y uno que paga 95: se quedan los diez."""
    x = lambda p: {"pagadas": p, "escritas": 100 - ca.LEER / ca.INTENTOS, "respuestas": 1}
    xs = [x(p) for p in (20, 20, 21, *(70 + i / 3 for i in range(10)), 95)]
    a, b = ca.franja(xs)
    assert a == pytest.approx(70) and b == pytest.approx(73) and ca.franja([]) is None
    assert ca.franja(xs, 10)[0] == pytest.approx(20)  # si todo vale, entran todos


def test_preguntas():
    filas = [fila(f"{t}-{n}-{i}", t, n) for t in "ab" for n in (1, 2) for i in range(20)] + [{**fila("z"), "b": "H"}]
    r = ca.preguntas(filas)
    assert len(r) == 64 and r[0]["q"] == "a-1-0" and all(f["b"] == "P" for f in r)


def test_evidencia_en_la_tarjeta(tmp_path):
    """Con un modelo minúsculo de la forma de Qwen3.5: la evidencia apuntada al escribir es la que sale al volver a calcular la respuesta
    entera, y mirar no cambia lo que se escribe."""
    torch = pytest.importorskip("torch")
    sys.path.insert(0, str(Path(ca.__file__).resolve().parents[1] / "entrenar" / "pruebas"))
    import diminuto as di
    from entrenar import modelo as mo
    from entrenar import ruido as ru

    from abierto.escribir import Escritor, Peticion
    di.crear(tmp_path / "base", conf=di.config_qwen35(vocab=di.VOCAB, capas=4))
    man = {**di.MANIFIESTO, "fin": [1, 106, *range(400, 407)]}
    m = mo.cargar_base(tmp_path / "base", "f32", "cpu")
    esc = Escritor(m, man, 6, 70)
    pet = [Peticion([5 + i, 9, 30 + 7 * i] * (1 + i % 3), 1000 + i, tope=70) for i in range(14)]
    solo = esc.escribir(pet)
    with ca.ConEvidencia() as ev:
        ys = esc.escribir(pet)
    assert ys == solo and {y["x"] for y in ys} == {"eog", "largo"} and max(len(y["f"]) for y in ys) > 64
    w = ev.de([(p.semilla, len(p.entrada), len(y["f"]) + (y["x"] == "eog")) for p, y in zip(pet, ys)])
    mu, sal, proh = esc.mu, mo.Salida(m), torch.tensor(sorted(man.get("prohibidas") or [-1]))
    for p, y, x in zip(pet, ys, w):
        todas = p.entrada + y["f"]
        with torch.no_grad():
            L = sal(mo.oculto(m, torch.tensor([todas])).last_hidden_state[0, len(p.entrada) - 1:])[:len(x)].double()
        L[:, proh[proh >= 0]] = -torch.inf
        _, z, dentro, _ = ru.candidatos(L, mu)
        q = torch.where(dentro, torch.exp(z), torch.zeros_like(z))
        a_mano = (1 - ((q / q.sum(-1, keepdim=True)) ** 2).sum(-1)).tolist()
        assert len(x) == len(a_mano) and max(abs(b - c) for b, c in zip(x, a_mano)) < 1e-4
    json.dumps(w)
