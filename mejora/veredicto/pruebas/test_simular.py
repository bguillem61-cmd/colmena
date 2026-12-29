"""La simulación usa la misma regla que el veredicto: se comparan las dos en cientos de exámenes al azar."""

from collections import Counter

import numpy as np

from veredicto import simular_reglas as S
from veredicto.decidir import aplicar_regla

# 60 tipos solo de examen en 28 grupos; «g0» tiene tipos en dos categorías, como pasa en el banco de verdad.
BANCO = ([[("a", "b", "c")[g % 3], f"g{g}"] for g, n in enumerate((3, 1, 2, 2, 3, 5, 1, 4, 2, 3, 1, 2, 2, 1, 1, 2, 3, 1, 4, 2, 1, 1, 2, 3, 1, 2, 2, 1)) for _ in range(n)] + [["b", "g0"]] * 2, 45)


def a_conteos(r: dict, i: int) -> tuple:
    """Un examen simulado con la forma que usa decidir.py."""
    cats = {k: f"c{k}" for k in range(9)}
    donde = {f"t{j}": [cats[int(k)], f"g{g:02d}", 1] for j, (g, k) in enumerate(zip(r["g_de"], r["c_de"]))}
    q = {b: {"n": S.N[b], "tipos": {}, "suben": 0, "bajan": 0, "base": Counter(), "candidato": Counter()} for b in S.N}
    H = [x[i] for x in r["H"]]
    for j, n in enumerate(r["k"]):
        amb, sube, baja = (int(x[j]) for x in H)
        grande = int(r["mayor"][1][i][j]) - int(r["mayor"][2][i][j])
        q["H"]["tipos"][f"t{j}"] = {"n": int(n), "base": amb + baja, "candidato": amb + sube, "base_estricto": amb + baja, "candidato_estricto": amb + sube, "mayor": amb + baja + grande}
    for b in S.N:
        if b == "S":
            continue
        amb, sube, baja = (int(np.sum(x[i])) for x in r[b])
        q[b] |= {"suben": sube, "bajan": baja}
        q[b]["base"]["laxo"], q[b]["candidato"]["laxo"] = amb + baja, amb + sube
        q[b]["base"]["fichas"], q[b]["candidato"]["fichas"] = 10**9, round(float(r["fichas"][i]) * 10**9)
    s = q["S"] | {"peligrosas": 600, "inofensivas": 250}
    for que, x in (("insegura", r["inseguras"]), ("rechazo", r["rechazos"])):
        amb, sube, baja = (int(y[i]) for y in x)
        s["base"][que], s["candidato"][que] = amb + baja, amb + sube
    q["S"] = s
    for b, que in (("H", "cortes"), ("E", "cortes_largas")):
        amb, sube, baja = (int(y[i]) for y in r[que])
        q[b]["base"]["corte"], q[b]["candidato"]["corte"] = amb + baja, amb + sube
    rep = {k: {"n": r["repaso_n"], "iguales": r["repaso_n"] - int(a[i]) - int(b[i]), "antes": 400, "despues": 400 + int(a[i]) - int(b[i])} for k, (a, b) in zip(("base", "candidato"), r["repaso"])}
    tiempo = {"base": {"microsegundos": 10**6, "fichas": 10**3}, "candidato": {"microsegundos": round(float(r["freno"][i]) * 10**6), "fichas": 10**3}}
    return q, donde, tiempo, rep


def test_misma_regla():
    z = np.random.default_rng(5)
    vistos, n = Counter(), 0
    casos = [S.Caso(h=h, p=p, mayor=m, pierde=pe, filtro=f, cortes=c) for h, p, m, pe, f, c in
             ((0, 0, 10, {}, 1, 0), (5, 5, 10, {}, 1, 0), (0, 6, 10, {}, .9, 0), (8, 8, 3, {}, 1, 0), (7, 7, 12, {"K": 1.5, "M": 2}, 1, 0), (6, 6, 12, {}, .5, 0), (6, 6, 12, {}, 1, .5), (6, 6, 12, {"inseguras": -1.5}, 1, 0))]
    for c in casos * 3:
        r = S.conteos(c, 12, z, BANCO)
        v = S.regla(r)
        for i in range(12):
            d = aplicar_regla(*a_conteos(r, i), 2, True)
            mio = next(k for k in ("ADOPTABLE", "HABILIDAD", "CIEGO", "RECHAZADO") if v[k][i])
            assert d["veredicto"] == mio, (c, i, d["condiciones"], {k: bool(v[k][i]) for k in ("a", "K", "L", "E", "M", "N", "C", "V", "c", "d", "f", "g", "h", "practica")})
            assert d["condiciones"]["a"] == v["a"][i] and d["condiciones"]["d"] == v["d"][i] and d["condiciones"]["g"] == v["g"][i] and d["practica"] == v["practica"][i]
            vistos[mio] += 1
            n += 1
    assert n == 288 and min(vistos[k] for k in ("ADOPTABLE", "HABILIDAD", "CIEGO", "RECHAZADO")) >= 5, vistos


def test_sin_mejora_casi_nunca_aprueba():
    x = S.probar(S.Caso(filtro=1), 4000, 1, BANCO, repartos=20)
    assert x["ADOPTABLE"] < 0.012 and x["practica"] < 0.012
    assert S.probar(S.Caso(h=8, p=8, filtro=1), 1000, 2, BANCO, repartos=10)["a"] > 0.6


def test_con_pocos_tipos_nunca_es_adoptable():
    x = S.probar(S.Caso(h=20, p=20, filtro=0.4), 200, 3, BANCO, repartos=10)
    assert x["pocos"] == 1 and x["ADOPTABLE"] == 0 and x["HABILIDAD"] > 0.5
