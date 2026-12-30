"""Dos aportes distintos no se parecen; una copia, sí, y se dice."""

import json

import numpy as np

from enjambre import entre_aportes as en
from enjambre import paquetes as pq


def test_una_copia_se_ve(tmp_path):
    (tmp_path / "aportes").mkdir()
    (tmp_path / "mesa.json").write_text(json.dumps({"nombre": "x", "formas": {"a": [40, 50]}, "ajustes": {"bits_subida": 8}}))
    az, gs = np.random.default_rng(1), {}
    for i, (q, paso) in enumerate((("a1", 0), ("a2", 0), ("a1", 1), ("a3", 1))):
        gs[i] = az.normal(size=2000).astype(np.float32)
        (tmp_path / "aportes" / f"{paso:06d}-{q}-{i}.sobre").write_bytes(pq.sobre({"equipo": q, "paso": paso}, pq.empaquetar(gs[i], 8)))
    r = en.comparar(tmp_path, 0.7)
    assert r["aportes"] == 4 and r["sirve"] and r["todos_los_pares"]["maximo"] < 0.2 and r["de_equipos_distintos_a_la_vez"]["cuantos"] == 5
    (tmp_path / "aportes" / "000001-a4-9.sobre").write_bytes(pq.sobre({"equipo": "a4", "paso": 1}, pq.empaquetar(gs[1] * 2, 8)))
    r = en.comparar(tmp_path, 0.7)
    assert not r["sirve"] and len(r["pasan_del_limite"]) == 1 and r["pasan_del_limite"][0][0] > 0.99
