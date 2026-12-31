"""La receta que paga la red es justo la de las carreras que abre el programa sin que nadie diga nada (interno/ensenar/abrir.go)."""

import hashlib
import json
import sys
from pathlib import Path

import pytest

MEJORA = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(MEJORA)]

from enjambre import mesa  # noqa: E402
from premios import semana  # noqa: E402

GRANDE = MEJORA / "datos" / "grande"
SERIE, RECETA = (json.loads((GRANDE / f"{x}.json").read_text(encoding="utf-8")) for x in ("de_serie", "receta"))
FICHA = MEJORA.parent / "spec" / "manifiestos" / "qwen3.6-35b-a3b.json"


def receta(carpeta, monkeypatch, *mas) -> str:
    banco = carpeta / "banco.jsonl"
    banco.write_text("".join((GRANDE / "practica.jsonl").read_text(encoding="utf-8").splitlines(keepends=True)[:SERIE["ajustes"]["apartar"] + 2]), encoding="utf-8")
    o = [x for k, v in SERIE["ajustes"].items() for x in ("--" + k.replace("_", "-"), str(v))]
    monkeypatch.setattr(sys, "argv", ["mesa", "crear", "--carpeta", str(carpeta / "m"), "--config", str(MEJORA / SERIE["config"]), "--manifiesto", str(FICHA), "--banco", str(banco), *o, *mas,
                                      "--azar", hashlib.sha256(str(carpeta).encode()).hexdigest(), "--cuenta", "la-que-firma", "--relevo", json.dumps(SERIE["relevo"] | {"primera": "0x" + "1" * 40})])
    mesa.main()
    return semana.ajustes((carpeta / "m" / "mesa.json").read_bytes())["receta"]


def test_la_receta_de_la_red_es_la_de_serie(tmp_path, monkeypatch):
    assert hashlib.sha256(FICHA.read_bytes()).hexdigest() == RECETA["manifiesto"]
    assert receta(tmp_path, monkeypatch, "--minutos", "77", "--nombre", "otra") == RECETA["receta"], "ha cambiado algo de lo que se paga: hay que decidirlo, y poner la receta nueva en receta.json y en red.json"


def test_el_ritmo_no_la_cambia(tmp_path, monkeypatch):
    """Se puede ajustar cómo de deprisa va sin tocar red.json, que es para siempre."""
    assert receta(tmp_path, monkeypatch, "--segundos", "240", "--lr", "2e-5", "--huecos", "512") == RECETA["receta"]


@pytest.mark.parametrize("otro", [("--respuestas", "4"), ("--repasar-cada", "1"), ("--max-fichas", "1024")])
def test_con_otros_ajustes_es_otra(tmp_path, monkeypatch, otro):
    assert receta(tmp_path, monkeypatch, *otro) != RECETA["receta"]
