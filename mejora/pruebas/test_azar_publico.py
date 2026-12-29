"""La firma del azar público se comprueba de verdad. Mismo ejemplo que interno/azar (Go)."""

import pytest

pytest.importorskip("py_ecc")

from comun import azar_publico as ap  # noqa: E402

RONDA = 1_000_000
FIRMA = bytes.fromhex("83ad29e4c409f9470fc2ef02f90214df49e02b441a1a241a82d622d9f608ef98fd8b11a029f1bee9d9e83b45088abe72")


def test_firma_buena():
    assert ap.comprobar(RONDA, FIRMA).hex() == "b22aad4794f7451896f7a371aa46106fd84d919f3f569acd5b2fddf1d1440af3"


def test_firma_de_otra_ronda_o_tocada():
    with pytest.raises(ValueError):
        ap.comprobar(RONDA + 1, FIRMA)
    with pytest.raises(ValueError):
        ap.comprobar(RONDA, FIRMA[:-1] + bytes([FIRMA[-1] ^ 1]))
    with pytest.raises(ValueError):
        ap.comprobar(RONDA, FIRMA[:40])


def test_relojes():
    assert ap.ronda_en(ap.GENESIS) == 1 and ap.instante(1) == ap.GENESIS
    assert ap.ronda_en(ap.instante(35254424)) == 35254424 and ap.ronda_en(0) == 0


def test_no_se_adelanta():
    with pytest.raises(RuntimeError):
        ap.pedir_ronda(ap.ronda_en(4e9))
