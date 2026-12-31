"""De punta a punta, en una cadena de mentira con los contratos definitivos. Los saldos se leen siempre de la cadena."""

import json
import subprocess
import sys
from pathlib import Path

import pytest
from conftest import CUENTAS, SEMANA

from premios import copias
from premios.__main__ import META, Notas, comprobar, dos_veces, pagar
from premios.cadena import Cadena, hay_anvil

A, B, C, D = CUENTAS.values()
pytestmark = pytest.mark.skipif(not hay_anvil(), reason="falta anvil")


def semana(k, epoca: int, mejora=5_000) -> dict:
    return {"epoca": epoca, "liquidador": k.c["liquidador"], "fondo": k.c["fondo"], "presupuesto": str(k.leer("moneda", "presupuesto(uint256)", epoca)), "meta": 1000, "mejora_milesimas": mejora}


def test_dos_semanas_y_un_cambio_de_modelo(carrera, programa, tmp_path):
    """Dos honrados, un tramposo expulsado y uno que no hace nada. Entre una semana y la otra cambia el modelo: los saldos no, y luego suman."""
    for e, por in ("ab", "ba"):
        for i in range(12):
            n = carrera.aporte(e, "1000", "0110" if e == "a" else "1111")
            if i % 2 == 0:
                carrera.repaso(n, por)
    carrera.repaso(carrera.aporte("c", "1000", "0011"), "a")
    uno = copias.tramposo(carrera.guardar(), tmp_path / "semana-0-inventada", "c")
    (uno / "manifiesto.json").write_text('{"modelo": {"nombre": "el siguiente"}}')
    nota = Notas()
    with Cadena(programa, tmp_path / "cadena") as k:
        s = semana(k, 0)
        r = dos_veces(programa, uno, CUENTAS, s, None, tmp_path / "cuentas-0")
        comprobar(k, programa, uno, CUENTAS, s, r, tmp_path / "todo", nota)
        assert all(n["bien"] for n in nota) and len(nota) == 12, nota
        primera = k.saldos(CUENTAS.values())
        assert primera[A] == r["pagos"][A] > primera[B] == r["pagos"][B] > 0 == primera[C] == primera[D]
        assert r["T"] == 12 * 80 + 12 * 40 and r["u"] == int(s["presupuesto"]) * 25_000 // 40_000  # pasa de la meta: solo manda la mejora

        # La semana siguiente, con el modelo nuevo. Ahora trabaja también quien no lo hizo antes.
        for x in (carrera.aportes, carrera.historia, carrera.repasos):
            x.clear()
        carrera.repaso(carrera.aporte("d", "1000"), "a")
        carrera.repaso(carrera.aporte("a", "1000"), "d")
        otro, s = carrera.guardar(), semana(k, 1, mejora=0)
        r = dos_veces(programa, otro, CUENTAS, s, None, tmp_path / "cuentas-1")
        nota = Notas()
        gana = pagar(k, r, CUENTAS, nota)
        assert all(n["bien"] for n in nota), nota
        assert k.saldos(CUENTAS.values()) == {c: primera[c] + gana[c] for c in CUENTAS.values()} and gana[A] and gana[D] and not gana[B]
        assert k.leer("caja", "ganado(address)", A) == primera[A] + gana[A] and k.leer("caja", "semanas(address)", A) == 2
        assert k.reparto()["creado"] == 20 * (r["u"] + int(semana_u(primera)))


def semana_u(primera: dict) -> int:
    """La u de la primera semana, sacada de lo que cobraron entre todos."""
    assert sum(primera.values()) % 17 == 0
    return sum(primera.values()) // 17


def test_si_no_cobra_nadie_el_fondo_recibe_lo_minimo(carrera, programa, tmp_path):
    carrera.aporte("a", "1000")
    d, nota = carrera.guardar(), Notas()
    with Cadena(programa, tmp_path / "cadena") as k:
        s = semana(k, 0)
        r = dos_veces(programa, d, CUENTAS, s, None, tmp_path / "cuentas")
        comprobar(k, programa, d, CUENTAS, s, r, tmp_path / "todo", nota)
        assert all(n["bien"] for n in nota), nota
        assert set(k.saldos(CUENTAS.values()).values()) == {0} and k.reparto() == {"creado": 20, "en_total": 20, "caja": 0, "comprometido": 0, "empresa": 2, "fondo": 18}


def test_la_orden_unica(carrera, programa, tmp_path):
    na, nb = carrera.aporte("a", "1000", "0101"), carrera.aporte("b", "0011")
    carrera.repaso(na, "b")
    carrera.repaso(nb, "a")
    d, sal = carrera.guardar(), tmp_path / "sal"
    (tmp_path / "parecido.json").write_text(json.dumps({na: 0.01, nb: 0.05}))
    m = {"bueno": 0.03, "azar": 0.0002, "copiado": 0.03, "falso": -0.4}
    (tmp_path / "casos.json").write_text(json.dumps([m, m]))
    r = subprocess.run([sys.executable, "-m", "premios", str(d), "--mejora", "5,3", "--salida", str(sal), "--programa", str(programa), "--parecido", str(tmp_path / "parecido.json"),
                        "--casos", str(tmp_path / "casos.json")], cwd=Path(__file__).resolve().parents[2], capture_output=True, text=True)
    assert r.returncode == 0, r.stdout + r.stderr
    o, t = json.loads((sal / "premios.json").read_text()), (sal / "premios.md").read_text()
    assert o["simulacion"] and o["inventada"] and o["semana"]["meta"] == META and o["semana"]["mejora_milesimas"] == 5300 and not o["segundo_recomendado"]
    wei = {f["equipo"]: (f["wei"], f["wei_segundo"]) for f in o["cuentas"]}
    assert wei["a"][0] > wei["b"][0] > 0 == wei["ausente"][0] and wei["b"][1] > wei["a"][1] and sum(x for x, _ in wei.values()) == sum(x for _, x in wei.values()) == 17 * o["resumen"]["u"]
    assert "INVENTADA" in t and "**no se recomienda**" in t and "| ausente | 0 |" in t and "MAL" not in t


def test_no_sale_de_este_ordenador(programa, tmp_path):
    for url in ("https://arb1.arbitrum.io/rpc", "http://10.0.0.1:8545", "http://localhost.ejemplo.invalid:8545"):
        r = subprocess.run([str(programa), "desplegar", url, str(tmp_path / "x")], capture_output=True, text=True)
        assert r.returncode and "cadena de mentira de este ordenador" in r.stderr
