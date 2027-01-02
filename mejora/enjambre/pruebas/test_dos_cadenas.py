"""Quien abre una carrera escribe dos cadenas suyas que se separan enseguida, y enseña una a unos puestos y la otra a los demás. La regla de siempre las junta solo si son cortas: con más de una ventana de apuntes, cada cual se queda
con la que conoció antes. Por eso los puestos, pasado un plazo, hacen las cuentas con la de quien propone (interno/asiento/propone.go). Sus pruebas copian esta regla en Go (`laRegla`): aquí se mira que la de verdad sea esa."""

import json
import subprocess
import sys
import time
from types import SimpleNamespace

import pytest

import relevistas as rv
import test_relevo
from conftest import MEJORA
from enjambre import cadena as ca
from enjambre import cuentas as cu
from test_relevo import cadena_a_mano


@pytest.mark.parametrize("pasos", [20, 30, 31, 60])
def test_dos_cadenas_largas_y_nadie_deja_la_suya(tmp_path, monkeypatch, pasos):
    hace = int(time.time() * 1000) - 8 * 86400_000
    carpeta, mesa = rv.crear(tmp_path, segundos=900.0, minutos=7 * 24 * 60 - 60, relevo={"espera_larga": 300.0, "calla": 30.0, "turno": 10.0, "nuevas": 99, "desde": hace, "joven": 10, "hasta": hace + 7 * 86400_000 - 3600_000})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(3)]  # las tres, del malo
    monkeypatch.setattr(test_relevo, "time", SimpleNamespace(time=lambda: (hace + 900_000 + 600_000) / 1000))
    tronco, paso, _ = cadena_a_mano(conf, mesa)
    paso(k, ms=900_000)
    fs, primeros = [], []
    for i in range(2):
        cad, p, _ = cadena_a_mano(conf, mesa, tronco.hasta(1))
        for _ in range(pasos):
            p(k, ms=900_000 + i, repasan=True, claves=k)
        f = tmp_path / f"cadena-{i}.jsonl"
        f.write_text("".join(json.dumps(e.s) + "\n" for e in cad.es))
        fs.append(f)
        primeros.append(cad.es[1].id)

    def dice(a, b):
        return json.loads(subprocess.run([sys.executable, "-B", "-m", "premios.ramas", str(carpeta / "mesa.json"), str(a), str(b)], capture_output=True, text=True, cwd=MEJORA, timeout=100, check=True).stdout)
    x, y = dice(*fs), dice(*fs[::-1])
    assert x["valen"] == y["valen"] == [True, True]  # las dos cumplen todas las reglas
    if pasos > ca.AJUSTES["ventana"]:
        assert x["mejor"] == y["mejor"] == "una"  # quien tiene una no la cambia por la otra, tenga la que tenga
    else:
        menor = primeros.index(min(primeros))  # la misma para los dos: la de menor primer apunte
        assert (x["mejor"], y["mejor"]) == (("una", "otra") if menor == 0 else ("otra", "una"))
