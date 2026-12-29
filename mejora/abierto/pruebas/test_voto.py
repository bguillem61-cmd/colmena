"""La opinión junta las respuestas que dicen lo mismo, sin mirar la solución, y las cuentas del voto cuadran con las hechas a mano."""

import itertools
import json
from collections import Counter
from pathlib import Path

from abierto import voto
from abierto.cuaderno import Reconocedor
from comun.aleatorio import Azar
from comun.correctores import canonica, corregir
from comun.ficheros import RAIZ

REALES = [json.loads(l) for l in (Path(__file__).parent / "respuestas_reales.jsonl").read_text(encoding="utf-8").splitlines()]  # del modelo de la red, sin pensar


def test_opinion_con_respuestas_de_verdad():
    """Las acertadas opinan lo mismo que la solución, y ninguna fallada opina lo mismo que ella."""
    for x in REALES:
        e = x["ejercicio"]
        assert (voto.opinion(e, x["texto"]) == voto.opinion(e, canonica(e))) == corregir(e, x["texto"]).robusta, e["id"]
    assert len(REALES) > 40


def test_opinion_no_mira_la_solucion_ni_la_forma():
    vistos, otros = set(), {}
    with open(RAIZ / "datos" / "es-1" / "banco.jsonl", encoding="utf-8") as f:  # y unos cuantos del banco: entre las respuestas no hay de todo
        for e in map(json.loads, itertools.islice(f, 400)):
            otros.setdefault(e["corrector"], []).append(e)
    for e in [x["ejercicio"] for x in REALES] + [e for v in otros.values() for e in v[:20]]:
        s, ciego = canonica(e), e | {"parametros": {k: v for k, v in e["parametros"].items() if k != "respuesta"}}
        o = voto.opinion(ciego, s)
        assert o is not None and all(voto.opinion(ciego, f.replace("X", s)) == o for f in ("**X**", "`X`", "X.\n", "\n\n X"))
        vistos.add(e["corrector"])
    assert vistos == {"numero/1", "lista/1", "texto/1", "opcion/1", "json/1", "hora/1"}
    n = {"corrector": "numero/1", "parametros": {}}
    assert len({voto.opinion(n, t) for t in ("1234", "1.234", "1 234", "**1234**", "= 1234")}) == 1
    assert voto.opinion(n, "") is None and voto.opinion(n, "???") is None
    t = {"corrector": "numero/1", "parametros": {"tolerancia": "0.0011"}}
    assert voto.opinion(t, "0.333") == voto.opinion(t, "0.3333") != voto.opinion(t, "0.35")


def test_votar():
    assert votos(["a", None, "a", "b"]) == ([0, 2], 0.5) and votos([None, None]) == ([], 0.0)
    c = Counter(voto.votar(["a", "b"], Azar("x", i))[0][0] for i in range(400))
    assert 150 < c[0] < 250 and voto.votar(["a", "b"], Azar("x", 1)) == voto.votar(["a", "b"], Azar("x", 1))


def votos(o):
    return voto.votar(o, Azar("x"))


def test_cuentas_a_mano():
    """Dos preguntas y cuatro respuestas: 7 7 5 – (buena: 7) y 3 – 4 4 (buena: 3)."""
    preg = {q: {"q": q, "ej": {"corrector": "numero/1", "parametros": {"respuesta": r}}} for q, r in (("a", "7"), ("b", "3"))}
    filas = [{"q": q, "a": a, "texto": t or "1", "fin": "eog" if t else "largo", "fichas": 10 * a, "laxo": t == preg[q]["ej"]["parametros"]["respuesta"]}
             for q, ts in (("a", ["7", "7", "5", ""]), ("b", ["3", "", "4", "4"])) for a, t in enumerate(ts, 1)] + [{"q": "a", "a": 0, "texto": "7", "fin": "eog", "fichas": 1, "laxo": True}]
    r = voto.contar(filas, preg)
    v = r["por_votos"]
    assert r["preguntas"] == 2 and set(v) == {1, 2, 4}
    assert v[1] == {"preguntas": 2, "acierto": 0.375, "mas_corta": 0.375, "alguna": 0.375, "acuerdo": 0.75, "fichas": 25.0}
    assert v[2] == {"preguntas": 2, "acierto": 0.5, "mas_corta": 0.5, "alguna": 0.5, "acuerdo": 0.75, "fichas": 50.0}
    assert v[4] == {"preguntas": 2, "acierto": 0.5, "mas_corta": 0.5, "alguna": 1.0, "acuerdo": 0.5, "fichas": 100.0}
    v = voto.contar([x for x in filas if x["q"] == "a" or x["a"] <= 2], preg)["por_votos"]  # una pregunta con menos votos
    assert [(n, x["preguntas"], x["acierto"]) for n, x in v.items()] == [(1, 2, 0.5), (2, 2, 0.75), (4, 1, 1.0)]
    todas = [x | {"texto": "7", "fin": "eog", "laxo": True} for x in filas if x["q"] == "a"]
    r = voto.contar(todas, preg)
    assert r["coinciden_70"] == r["aciertan_si_coinciden_70"] == 1.0


def test_reconocer_el_tipo():
    """Con los enunciados reales: reconoce los suyos con otros números y no confunde un tipo que no ha visto."""
    por = {}
    for x in REALES:
        por.setdefault(x["ejercicio"]["familia"], []).append(x["ejercicio"]["enunciado"])
    dobles = {f: v for f, v in por.items() if len(v) > 1}
    r = Reconocedor([(f, t) for f, v in dobles.items() for t in v])
    bien = [r.tipo(t.translate(str.maketrans("0123456789", "3748291650"))) == f for f, v in dobles.items() for t in v]
    assert len(dobles) > 8 and all(bien)
    fuera = [r.tipo(v[0]) for f, v in por.items() if f not in dobles]
    assert sum(f is not None for f in fuera) <= len(fuera) // 3
