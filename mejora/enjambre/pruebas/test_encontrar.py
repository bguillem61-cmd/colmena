"""Encontrar una carrera por el contrato Registro, en una cadena de mentira con los contratos definitivos: entre falsas, puertas de la red y mesas que mienten."""

import json
import sys

import pytest

import relevistas as rv
from enjambre import cuentas as cu
from enjambre import encontrar as en
from premios.cadena import Cadena, construir, hay_anvil

pytestmark = pytest.mark.skipif(not hay_anvil(), reason="falta anvil")


@pytest.fixture(scope="module")
def red(tmp_path_factory):
    d = tmp_path_factory.mktemp("cadena")
    with Cadena(construir(d / "premios"), d / "cadena") as k:
        yield {"rpc": [k.url], "contratos": k.c, "cadena_id": 42161, "perfil": {"nombre": "local"}, "k": k}


def rica(red, cuenta):
    red["k"].rpc("anvil_setBalance", cuenta.dir, hex(10**18))
    return cuenta


def nombre(url):
    return f"p{url.rsplit(':', 1)[1]}.127-0-0-1.local"


def test_entre_falsas_sale_la_buena(red, tmp_path, capsys, monkeypatch):
    carpeta, cuenta = rv.crear(tmp_path, pasos_max=3)
    a, b = rv.Puesta(tmp_path / carpeta, cuenta), None
    try:
        otra, suya = rv.crear(tmp_path / "otra", pasos_max=3, ejercicios_base=2)
        b = rv.Puesta(tmp_path / "otra" / otra, suya)
        carrera, distinta = a.mesa.conf["id"], b.mesa.conf["id"]
        assert carrera != distinta and en.buscar(red) == {}
        k = red["k"]
        for i in range(230):  # más de una página, con el identificador de la buena y nadie detrás
            quien = f"0x{i + 1:040x}"
            k.rpc("anvil_setBalance", quien, hex(10**18))
            k.rpc("anvil_impersonateAccount", quien)
            datos = cu.keccak(b"anunciar(bytes32,string)")[:4] + (bytes(12) + b"\1" * 20 if i % 2 else bytes.fromhex(carrera)) + (64).to_bytes(32, "big")
            n = f"p{9000 + i}.127-0-0-1.local".encode()
            k.rpc("eth_sendTransaction", {"from": quien, "to": red["contratos"]["registro"], "data": "0x" + (datos + len(n).to_bytes(32, "big") + n.ljust(32, b"\0")).hex()})
        assert len(en.anuncios(k)) == 115  # las otras 115 son puertas de la red
        # Quien se apunta con una carrera y enseña otra no sale en ninguna de las dos.
        en.apuntar(red, rica(red, cu.Cuenta.nueva()), carrera, nombre(b.url))
        assert en.buscar(red) == {}
        fichero = tmp_path / "mia.clave"
        rica(red, cu.Cuenta.de_fichero(fichero))
        (tmp_path / "red.json").write_text(json.dumps({x: v for x, v in red.items() if x != "k"}))
        orden = lambda *o: (monkeypatch.setattr(sys, "argv", ["encontrar", "--red", str(tmp_path / "red.json"), *o]), en.main(), capsys.readouterr().out)[-1]
        with pytest.raises(SystemExit, match="no lleva a"):
            orden("--apuntar", nombre(b.url), "--mesa", a.url, "--cuenta", str(fichero))
        with pytest.raises(SystemExit, match="ninguna carrera en marcha"):
            orden("--direcciones")
        assert carrera in orden("--apuntar", nombre(a.url), "--mesa", a.url, "--cuenta", str(fichero))
        hay = en.buscar(red)
        assert list(hay) == [carrera] and [m["url"] for m in hay[carrera]] == [a.url] and not hay[carrera][0]["fin"]
        assert orden("--direcciones").strip() == a.url and carrera in orden() and en.buscar(red, distinta) == {}
        en.apuntar(red, rica(red, suya), distinta, nombre(b.url))
        assert set(en.buscar(red)) == {carrera, distinta} and list(en.buscar(red, distinta)) == [distinta]
    finally:
        for x in (a, b):
            if x:
                x.apagar()


def test_a_donde_lleva_un_nombre():
    assert en.direccion("p8080.8-8-8-8.sslip.io", False) == "http://8.8.8.8:8080" and en.direccion("p8080.127-0-0-1.sslip.io", False) == "" == en.direccion("p80.192-168-1-9.sslip.io", False)
    assert en.direccion("p8101.127-0-0-1.local", True) == "http://127.0.0.1:8101" and en.direccion("mesa.ejemplo.org", True) == "https://mesa.ejemplo.org"


def test_la_transaccion_se_escribe_como_manda_la_norma():
    """El ejemplo de EIP-155: con la clave 0x46…46, la misma transacción firmada, byte a byte."""
    tx, c = [9, 20 * 10**9, 21000, bytes.fromhex("35" * 20), 10**18, b""], cu.Cuenta(int("46" * 32, 16))
    r, s, v = c.firmar_numero(int.from_bytes(cu.keccak(en.rlp([*tx, 1, 0, 0])), "big"))
    assert en.rlp([*tx, 37 + v, r, s]).hex() == ("f86c098504a817c800825208943535353535353535353535353535353535353535880de0b6b3a76400008025a028ef61340bd939bc2195fe537567866003e1a15d"
                                                 "3c71ff63e1590620aa636276a067cbe9d8997f761aecb703304b3800ccf555c9f3dc64214b297fb1966a3b6d83")
