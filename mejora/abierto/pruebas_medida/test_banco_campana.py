import json
from collections import Counter

import pytest

from abierto import banco_campana as bc


def test_los_mismos_de_cada_clase_y_siempre_iguales():
    from banco.construir import apartado
    clases = [("entero.mcm", 1), ("entero.mcm", 2), ("filtro.primos", 1)]
    filas, fuera, n = bc.fabricar(b"\1" * 32, clases, 30, vigilar=False)
    assert n == Counter({c: 10 for c in clases}) and len(filas) == 30 and fuera["apartado para examen"] > 0
    assert len({e["enunciado"] for e in filas}) == 30 and not any(apartado(e) for e in filas)
    assert all("nivel" not in e for e in filas) and [e["procedencia"]["semilla"].split("/")[-3] for e in filas] == ["1"] * 10 + ["2"] * 10 + ["1"] * 10
    assert bc.fabricar(b"\1" * 32, clases, 30, vigilar=False)[0] == filas != bc.fabricar(b"\2" * 32, clases, 30, vigilar=False)[0]


def test_no_mezcla_campanas_y_listas(tmp_path, monkeypatch):
    """La campaña dice con qué lista de tipos se eligió: con otra, no se fabrica nada."""
    from abierto import calibrar
    monkeypatch.setattr(calibrar, "comprobar_banco", lambda d: [])
    (tmp_path / "tipos.json").write_text("{}")
    (tmp_path / "campana.json").write_text(json.dumps({"tipos_sha256": "0" * 64, "tipos": []}))
    with pytest.raises(SystemExit, match="con otra lista de tipos"):
        bc.main([str(tmp_path / "campana.json"), "--tipos", str(tmp_path / "tipos.json"), "--ronda", "1", "--salida", str(tmp_path / "b.jsonl")])


def test_solo_lo_que_se_practica():
    """Un tipo que paga igual de bien pero no se practica se queda fuera, y se dice por qué. Los motivos salen en la ficha tal cual."""
    from test_campana import fila, respuestas
    casos = {"practicado": (30000, 200, "eog"), "otro": (30000, 200, "eog")}
    filas = [fila(f"{t}-{i}", t) for t in casos for i in range(4)]
    tipos = {"practica": {"practicado": {"niveles": [1]}}, "corrector_se_equivoca": {}}
    clases, franja = bc.la_que_ensena(filas, respuestas(filas, casos), tipos, 0.10)
    assert [(x["tipo"], x["entra"], x["por_que"]) for x in clases] == [("otro", False, ["no está en la lista de practicar"]), ("practicado", True, [])]
    d, texto = bc.ficha(clases, franja, "Porque sí.\n\nY porque también.", 0.10)
    assert d["motivos"] in texto and "como mucho un 10 %" in d["regla"] and "Entran 1 de 2" in texto and d["tipos"][1]["entra"]
