"""Los cuatro casos conocidos: el bueno sale por encima, la copia se ve y el falso no se parece."""

import json

import numpy as np

from enjambre import paquetes as pq
from enjambre import parecido


def test_ordena_los_cuatro_casos(tmp_path):
    formas = {"base_model.model.model.layers.0.x.lora_A.weight": [16, 200], "base_model.model.model.layers.0.x.lora_B.weight": [200, 16]}
    n, g = 6400, np.random.default_rng(1)
    (tmp_path / "aportes").mkdir()
    (tmp_path / "mesa.json").write_text(json.dumps({"formas": formas, "ajustes": {"bits_subida": 8}}))
    d = g.normal(size=n).astype(np.float32)
    ruido = lambda k: g.normal(size=n).astype(np.float32) * k
    casos = {"000001-a-1": ("a", d + ruido(4)), "000001-b-2": ("b", d * 2 + ruido(9)), "000002-a-3": ("a", d + ruido(5)), "000002-m-4": ("m", ruido(3))}
    import hashlib
    for nombre, (q, x) in casos.items():
        c = pq.empaquetar(x, 8)
        (tmp_path / "aportes" / f"{nombre}.sobre").write_bytes(pq.sobre({"equipo": q, "paso": int(nombre[:6]), "posiciones": 10, "gradiente": hashlib.sha256(c).hexdigest()}, c))
    c = pq.empaquetar(casos["000001-a-1"][1], 8)
    (tmp_path / "aportes" / "000003-c-5.sobre").write_bytes(pq.sobre({"equipo": "c", "paso": 3, "posiciones": 10, "gradiente": hashlib.sha256(c).hexdigest()}, c))
    r = parecido.calcular(tmp_path, [(0, d), (2, d + ruido(0.1))], "m")
    assert r["ordena_bien"] and r["aportes"]["000003-c-5.sobre"]["copia_de"] == "000001-a-1.sobre"
    assert r["casos"]["bueno"] > 0.1 > abs(r["casos"]["falso"]) and abs(r["casos"]["azar"]) < 0.05
    assert not parecido.calcular(tmp_path, [(0, ruido(1))], "m")["ordena_bien"]
