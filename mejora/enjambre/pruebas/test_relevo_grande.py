"""Una carrera abierta con el taller del modelo grande (el minúsculo de expertos y el vLLM de mentira de test_grande.py): la mesa se muere a mitad y otra la releva."""

import json

import pytest

pytest.importorskip("transformers")

import relevistas as rv
import test_grande as tg
from enjambre import aprender_grande as ag
from enjambre import cadena as ca
from enjambre import cuentas as cu
from enjambre import equipo_cuenta as ec
from entrenar import formatos as fo
from relevistas import hasta
from test_grande import base  # noqa: F401


def test_la_mesa_relevable_sirve_con_el_modelo_grande(base, tmp_path):  # noqa: F811
    cuenta, kb = cu.Cuenta.nueva(), cu.Cuenta.nueva()
    aj = tg.AJ | {"segundos": 1.5, "huecos": 300, "ejercicios_base": 6, "pasos_max": 12, "repasar": 1.0, "guardar": "si", "silencio": 8.0, "lr": 1e-3}
    rv.ms.crear(tmp_path / "a", json.loads((base / "base" / "config.json").read_text()), base / "man.json", [base / "banco.jsonl"], base / "lista.jsonl", tg.AZAR,
                relevo=ca.AJUSTES | rv.RAPIDO | {"primera": cuenta.dir, "calla": 2.0}, **aj)
    a = rv.Puesta(tmp_path / "a", cuenta)
    b = rv.Puesta(tmp_path / "b", kb, [a.url])
    es = []
    try:
        for i, k in enumerate((kb, cu.Cuenta.nueva())):
            (tmp_path / f"e{i}").mkdir()
            linea = ec.LineaCuenta([a.url], k, 60.0, tmp_path / f"e{i}")
            conf = linea.json("GET", "/config")
            es.append(ec.EquipoCuenta(linea, conf, tg.taller(base, conf, ag.TallerGrande), 2, 4, avisar=lambda t: None))
        hs = [rv.threading.Thread(target=e.trabajar, daemon=True) for e in es]
        for h in hs:
            h.start()
        hasta(lambda: b.mesa.paso >= 4 and len(b.mesa.cad.veteranas()) == 2, "que los dos tengan un repaso bueno", 60)
        a.apagar()
        hasta(lambda: b.mesa.mando, "el relevo", 30)
        for h in hs:
            h.join(60)
        hasta(lambda: b.mesa.fin, "el final", 10)
        rs = list(fo.leer_jsonl(b.mesa.dir / "repasos.jsonl"))
        print([(x["bien"], x["coseno"], x["cambiadas"], x["notas_iguales"]) for x in rs])
        assert len(rs) >= 4 and all(x["bien"] and x["coseno"] > 0.99 for x in rs) and b.mesa.cad.mandato and b.mesa.paso == 12
        assert {e.anadido.viejos[12][1] for e in es} == {b.mesa.cad.huella}
        assert sum(x["posiciones"] > 0 for e in b.mesa.cad.es if e.tipo == "paso" for x in e.c["aportes"]) >= 6
    finally:
        for e in es:
            e.parar.set()
        for m in (a, b):
            m.apagar()
