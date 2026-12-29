"""El modelo grande contesta por HTTP y deja lo mismo que el examen normal, aunque se corte o no quepa a la primera."""

import json
import re
import threading
import time

import pytest

from abierto import grande
from comun.servidor import ErrorMotor
from entrenar import formatos as fo


class Motor:
    """Hace de llama-server: contesta el resultado de la suma, o la primera letra permitida."""
    arranques, a_la_vez, tope, proceso, fallos = [], 0, 0, None, 1

    def __init__(self, modelo, ranuras=1, **kw):
        self.ranuras = ranuras

    def __enter__(self):
        Motor.arranques.append(self.ranuras)
        if self.ranuras > 6:
            raise ErrorMotor("el motor se ha cerrado al arrancar:\nCUDA out of memory")
        return self

    def __exit__(self, *_):
        Motor.cerrado = True

    def chat(self, texto, *, sistema=None, max_fichas=512, gramatica=None):
        with threading.Lock():
            Motor.a_la_vez += 1
            Motor.tope = max(Motor.tope, Motor.a_la_vez)
        time.sleep(0.01)
        Motor.a_la_vez -= 1
        if texto == "9+9=" and Motor.fallos:
            Motor.fallos -= 1
            raise ErrorMotor("/v1/chat/completions: error 500: de mentira")
        t = re.search(r"\[(.)", gramatica)[1] if gramatica else str(sum(map(int, re.findall(r"\d+", texto))))
        return {"texto": t, "pensado": "", "fin": "length" if max_fichas <= 5 else "stop", "fichas_entrada": 9, "fichas_salida": 4, "ms_entrada": 1.0, "ms_salida": 20.0}


def test_grande(tmp_path, monkeypatch):
    monkeypatch.setattr(grande, "Servidor", Motor)
    monkeypatch.setattr("abierto.hoja.GUARDAR", 0.05)
    (tmp_path / "m.gguf").write_bytes(b"x")
    ej = lambda i: {"enunciado": f"{i}+{i}=", "corrector": "numero/1", "parametros": {"respuesta": str(2 * i if i % 4 else 1)}, "idioma": "es"}
    fo.guardar_jsonl(tmp_path / "p.jsonl", [{"q": f"p{i}", "max": 5 if i == 7 else 64, "ej": ej(i)} for i in range(40)]
                     + [{"q": "l", "letras": "BCD", "max": 1, "ej": {"enunciado": "?", "corrector": "letra/1", "parametros": {"respuesta": "B", "letras": "BCD"}}}])
    orden = [str(tmp_path / "m.gguf"), "--preguntas", str(tmp_path / "p.jsonl"), "--salida", str(tmp_path / "r"), "--a-la-vez", "16", "--cpu"]
    grande.main(orden)
    lotes = lambda: sorted((tmp_path / "r").glob("lote-*.jsonl"))
    r = {x["q"]: x for x in fo.leer_jsonl(lotes())}
    assert Motor.arranques == [16, 10, 6] and 1 < Motor.tope <= 6 and Motor.cerrado
    assert len(r) == 41 and len(lotes()) > 1 and r["l"]["texto"] == "B" and r["l"]["laxo"]
    assert [q for q, x in r.items() if not x["laxo"]] == [q for q in r if q == "p7" or q[0] == "p" and int(q[1:]) % 4 == 0] and r["p7"]["fin"] == "largo"
    s = json.loads(next((tmp_path / "r").glob("resumen-*.json")).read_text())
    assert s["respuestas"] == 41 and s["bien"] == 30 and s["fichas_por_segundo_sola"] == 200.0
    # Si se corta, solo se pregunta lo que falta.
    for f in lotes()[1:]:
        f.unlink()
    hechas = len(list(fo.leer_jsonl(lotes())))
    grande.main(orden)
    todas = list(fo.leer_jsonl(lotes()))
    assert 0 < hechas < 41 == len(todas) == len({x["q"] for x in todas})
    with pytest.raises(SystemExit, match="de otra manera"):
        grande.main([*orden, "--max-fichas", "99"])


def test_cuantas_caben(monkeypatch):
    monkeypatch.setattr(grande, "tarjeta", lambda _="": "24564")  # RTX 4090, en MiB
    assert [grande.caben(m) for m in grande.MODELOS.values()] == [26, 14]
    monkeypatch.setattr(grande, "tarjeta", lambda _="": "32607")  # RTX 5090
    assert [grande.caben(m) for m in grande.MODELOS.values()] == [48, 48]
    x = {"ej": {"enunciado": "a" * 1106}, "max": 1024}
    assert grande.contexto([x], 1024) == 2048 and grande.contexto([x, {"ej": {"enunciado": "a"}, "max": 2048}], 1024) == 2304
