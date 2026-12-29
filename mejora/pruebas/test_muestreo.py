"""Vectores de spec/MOTOR.md y de interno/: Python y Go tienen que dar exactamente lo mismo."""

import dataclasses
import math
import struct

import pytest

from comun import muestreo as mu


def test_philox_ceros():
    assert mu.philox((0, 0, 0, 0), (0, 0)) == (0x6627E8D5, 0xE169C58D, 0xBC57AC4C, 0x9B00DBD8)


@pytest.mark.parametrize("k,v", [(mu.CLAVE_A, -0.465785544), (mu.CLAVE_B, 1.395693985)])
def test_g_clave(k, v):
    assert mu.g_clave(k, (10, 20, 30, 40), 262143) == pytest.approx(v, abs=1e-6)


@pytest.mark.parametrize("a,v", [((0, 0, 0), 0.352944997), ((1, 1, 0), 1.741158333),
                                 ((0x0123456789ABCDEF, 511, 262143), 0.339772992), ((-1, 7, 106), 0.328473498)])
def test_g_semilla(a, v):
    assert mu.g_semilla(*a) == pytest.approx(v, abs=1e-6)


def f32(x):
    return struct.unpack("<f", struct.pack("<f", x))[0]


def falso(v):
    """Modelo de mentira de la especificación: L_i = float32(((i*7919 + última*104729) mod 10007)/1000)."""
    return lambda x: [(i, f32(((i * 7919 + x[-1] * 104729) % 10007) / 1000)) for i in range(v)]


ENTRADA = [2, 105, 2364, 107, 106, 107, 105, 4368, 107]


def test_respuesta_con_marca():
    m = mu.Muestreo(1000, 100, 64, 10, True)
    f, x = mu.generar(falso(1000), ENTRADA, 24, m, fin=())
    assert f == [76, 323, 668, 278, 170, 461, 837, 799, 834, 663, 171, 631, 277, 436, 465, 544, 289, 65, 102, 295, 505, 643, 903, 697]
    assert x == "largo"
    r = mu.revisar(falso(1000), ENTRADA, f, x, m, fin=())
    assert r.suma_m == 0 and r.suma_w == pytest.approx(23.612329, abs=1e-5) and r.iguales == 24
    f[10] = 172
    r = mu.revisar(falso(1000), ENTRADA, f, x, m, fin=())
    assert r.suma_m == pytest.approx(5.0, abs=1e-6) and r.max_d == pytest.approx(12.199838, abs=1e-5)


def test_respuesta_sin_marca():
    m = mu.Muestreo(1000, 100, 64, 123456789, False)
    f, _ = mu.generar(falso(1000), ENTRADA, 24, m, fin=())
    assert f == [119, 117, 84, 480, 79, 670, 110, 557, 246, 434, 446, 99, 154, 291, 755, 314, 533, 782, 499, 596, 774, 208, 421, 53]


def test_contextos_repetidos():
    m = mu.Muestreo(1000, 0, 64, -5, True)
    m = mu.Muestreo(1000, m.min_p_mil, 64, -5, True)
    f, _ = mu.generar(falso(3), [2, 1, 0], 60, m, fin=())
    assert "".join(map(str, f)) == "101010101010101010101010101010110101102010101010101010101011"


def test_bucle_y_fin():
    ciclo = lambda x: [((x[-1] + 1) % 4, 5.0)]
    f, x = mu.generar(ciclo, [0], 500, mu.Muestreo(0), fin=())
    assert x == "bucle" and len(f) == 96
    f, x = mu.generar(lambda x: [(7, 1.0)], [0], 5, mu.Muestreo(0), fin=(7,))
    assert (f, x) == ([], "eog")


def test_candidatos_corte_y_orden():
    cs, corte = mu.candidatos([(5, 1.0), (3, 1.0), (9, -9.0), (1, math.nan)], mu.Muestreo())
    assert [i for i, _ in cs] == [3, 5] and corte == pytest.approx(1 + math.log(0.1))


def test_una_candidata_en_el_borde_no_parece_un_salto():
    """Quien escribe tiene una opción justo fuera de su lista; quien repasa, 0,6 por dentro. Es un ordenador honrado."""
    m = mu.Muestreo(t_mil=1000, min_p_mil=100, k=64, semilla=0, marca=False)
    borde = -math.log(10)
    escribe, repasa = [(1, 0.0), (2, borde - 0.01)], [(1, 0.0), (2, borde + 0.6)]
    peor = 0.0
    for sem in range(3000):  # con tantas semillas salen ruidos muy altos a favor de la del borde
        x = dataclasses.replace(m, semilla=sem)
        f, fin = mu.generar(lambda _: escribe, [5, 6], 4, x, {9})
        r = mu.revisar(lambda _: repasa, [5, 6], f, fin, x, {9})
        peor = max(peor, r.max_d)
        assert r.marca == ""
    assert peor == 0.0
    # y quien elige de verdad la que no toca sigue sin escapar
    r = mu.revisar(lambda _: [(1, 0.0), (2, -9.0)], [5, 6], [2, 2, 2], "largo", m, {9})
    assert r.suma_m == 3.0 and r.max_d > 3
