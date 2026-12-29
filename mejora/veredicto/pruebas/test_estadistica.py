from fractions import Fraction as F

import pytest

from veredicto.estadistica import PruebaT, fijo, p_exacta, p_una_cola, t_critica

stats = pytest.importorskip("scipy.stats")


@pytest.mark.parametrize("gl", [1, 2, 3, 4, 5, 9, 24, 25, 29, 44, 60, 99, 200])
@pytest.mark.parametrize("t", [0.1, 1.5, 2.66, 2.9, 5.0])
def test_t_como_scipy(gl, t):
    assert float(p_una_cola(F(t) ** 2, 1, gl)) == pytest.approx(stats.t.sf(t, gl), rel=1e-12)
    assert float(p_una_cola(F(t) ** 2, -1, gl)) == pytest.approx(stats.t.sf(-t, gl), rel=1e-12)


def test_t_critica():
    assert float(t_critica("0.005", 29)) == pytest.approx(stats.t.isf(0.005, 29), rel=1e-12)


def test_prueba_completa():
    d = [F(1, 25), F(3, 25), F(0), F(-1, 25), F(5, 25)]
    p = PruebaT(d)
    assert float(p.p) == pytest.approx(stats.ttest_1samp([float(x) for x in d], 0, alternative="greater").pvalue, rel=1e-12)
    a, z = p.intervalo()
    assert a < 0 < z and fijo(p.media, signo=True) == "+6.40"


def test_casos_extremos():
    assert PruebaT([F(1, 10)] * 5).p == 0 and PruebaT([F(0)] * 5).p == 1 and PruebaT([F(-1, 10)] * 5).p == 1
    assert PruebaT([F(1)]).p == 1  # con un solo grupo no se demuestra nada


@pytest.mark.parametrize("a,b", [(0, 0), (5, 5), (60, 30), (170, 120), (0, 9)])
def test_parejas_como_scipy(a, b):
    esperado = stats.binomtest(a, a + b, alternative="greater").pvalue if a + b else 1.0
    assert float(p_exacta(a, b)) == pytest.approx(esperado, rel=1e-12)


def test_formato_fijo():
    assert [fijo(F(1, 3)), fijo(F(-1, 3), signo=True), fijo(F(0), signo=True), fijo(F(-1, 10**9), signo=True)] == ["33.33", "-33.33", "+0.00", "+0.00"]
