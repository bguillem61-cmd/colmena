"""Las firmas de cuenta, contra las de Go (firmas.json, hecho con `interno/claves` e `interno/sobre`) y contra las del segundo calculador."""

import json
import os
import sys
import time
from pathlib import Path

import pytest

from conftest import AQUI, MEJORA
from enjambre import cuentas as cu

sys.path.append(str(MEJORA.parent / "pruebas"))
import contable2 as c2  # noqa: E402


def test_las_mismas_firmas_que_go():
    for v in json.loads((AQUI / "firmas.json").read_text(encoding="utf-8")):
        k, s = cu.Cuenta(int(v["clave"], 16)), v["sobre"]
        i, q, cuerpo = cu.abrir(s, s["t"])
        assert q == k.dir == v["cuenta"] and k.firmar(f"rv1/{s['t']}\n{i}") == s["f"]
        assert c2.abrir(s, s["t"]) == (i, q, cuerpo)
        with pytest.raises(cu.Falsa, match="se esperaba"):
            cu.abrir(s, "enjambre/otro")
    # El vector fijo de interno/sobre/sobre_test.go
    k = cu.Cuenta(1)
    assert k.dir == "0x7e5f4552091a69125d5dfcb7b8c2659029395bdf" and k.sellar("boleto", {"v": 1})["f"] == (
        "0xaa81b98a58707aa0669fd740e80c7050cb33660421bef757c3640b9ffc8d9c7d1ec6a47d13402dc1ca538755a40ba38acd07f67742c923ce4697ab23f856ea241c")


def test_ida_y_vuelta_y_lo_que_no_vale():
    for n in range(12):
        k = cu.Cuenta.nueva()
        s = k.sellar("enjambre/voto", {"n": n, "texto": "ñandú — «sí»"})
        assert cu.abrir(s, "enjambre/voto")[1:] == (k.dir, {"n": n, "texto": "ñandú — «sí»"}) == c2.abrir(s, "enjambre/voto")[1:]
        f = s["f"]
        otro = k.sellar("enjambre/voto", {"n": n + 1})
        assert cu.abrir(s | {"c": otro["c"]}, "enjambre/voto")[1] != k.dir  # con el cuerpo cambiado, firma otro que no existe
        maleable = f[:66] + f"{cu.N - int(f[66:130], 16):064x}" + f"{55 - int(f[130:], 16):02x}"
        for mala in (maleable, "", "0x", f[:-2] + "1d", f[:-2] + "00", "0x" + "00" * 65, "0x" + "ff" * 65, f.upper(), None, 7):
            with pytest.raises(cu.Falsa):
                cu.abrir(s | {"f": mala}, "enjambre/voto")
    for malo in ({}, {"t": "x"}, {"t": "x", "c": "%%", "f": f}, {"t": "x", "c": "W10", "f": f}, {"t": "x", "c": 5, "f": f}, []):
        with pytest.raises(cu.Falsa):
            cu.abrir(malo, "x")


def test_la_clave_se_crea_una_vez(tmp_path):
    a, b = cu.Cuenta.de_fichero(tmp_path / "x" / "clave"), cu.Cuenta.de_fichero(tmp_path / "x" / "clave")
    assert a.dir == b.dir and cu.DIRECCION.fullmatch(a.dir) and (os.name == "nt" or (tmp_path / "x" / "clave").stat().st_mode & 0o777 == 0o600)
    (tmp_path / "mala").write_text("hola")
    with pytest.raises(SystemExit, match="no es una clave"):
        cu.Cuenta.de_fichero(tmp_path / "mala")


def test_peticiones():
    k, mesa, ahora = cu.Cuenta.nueva(), cu.Cuenta.nueva().dir, time.time()
    h = k.cabeceras("c1", "POST", "/huecos", b"{}", mesa)
    bien = lambda **x: cu.vale(**{"carrera": "c1", "nombre": h["X-Equipo"], "metodo": "POST", "ruta": "/huecos", "hora": h["X-Hora"], "cuerpo": b"{}", "firma": h["X-Firma"], "ahora": ahora, "para": mesa} | x)
    assert bien()
    for mal in ({"carrera": "c2"}, {"nombre": cu.Cuenta.nueva().dir}, {"metodo": "GET"}, {"ruta": "/aporte"}, {"cuerpo": b"{ }"}, {"hora": "0"}, {"hora": "x"}, {"ahora": ahora + 400}, {"firma": "0x12"}, {"para": k.dir}):
        assert not bien(**mal), mal


def test_una_firma_vale_una_vez():
    g = cu.Gastadas()
    assert g.nueva("a", 1000.0) and not g.nueva("a", 1000.0) and g.nueva("b", 1000.0) and not g.nueva("a", 1000.0 + cu.HOLGURA)
    assert g.nueva("c", 1000.0 + 3 * cu.HOLGURA) and "a" not in g.vistas  # su hora ya no vale: se puede olvidar
