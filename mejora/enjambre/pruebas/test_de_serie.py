"""La receta que paga la red es justo la de las carreras que abre el programa sin que nadie diga nada (interno/ensenar/abrir.go)."""

import hashlib
import json
import sys
from pathlib import Path

import pytest

MEJORA = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(MEJORA)]

from enjambre import mesa  # noqa: E402
from enjambre import paquetes as pq  # noqa: E402
from entrenar import modelos  # noqa: E402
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


def test_seguir_a_otra_carrera(tmp_path, monkeypatch):
    """Dice a cuál sigue y con qué huella empieza, que es la del último paso de la otra. No cambia la receta."""
    formas = {n: tuple(f) for n, f in modelos.tensores_peft(json.loads((MEJORA / SERIE["config"]).read_text()), "todo", 16).items()}
    x = pq.plano_inicial(formas, b"\1" * 32)
    pq.guardar_copia(x, formas, tmp_path / "otra", "solo-pruebas", 16, 32)
    f, otra = str(tmp_path / "otra/adapter_model.safetensors"), "ab" * 32
    assert receta(tmp_path, monkeypatch, "--anadido", f, "--sigue-a", otra, "--huella", pq.huella(x)) == RECETA["receta"]
    conf = json.loads((tmp_path / "m/mesa.json").read_text())
    assert conf["sigue_a"] == otra and conf["huella"] == pq.huella(x) == pq.huella(pq.partida(conf, tmp_path / "m"))
    with pytest.raises(SystemExit, match="huella"):  # nadie puede decir que sigue de otro sitio
        pq.partida(conf | {"huella": "cd" * 32}, tmp_path / "m")
    for mal in (("--anadido", f, "--sigue-a", otra, "--huella", "cd" * 32), ("--sigue-a", otra)):
        (tmp_path / "b").mkdir(exist_ok=True)
        with pytest.raises(SystemExit):
            receta(tmp_path / "b", monkeypatch, *mal)


def test_el_ritmo_no_la_cambia(tmp_path, monkeypatch):
    """Se puede ajustar cómo de deprisa va sin tocar red.json, que es para siempre."""
    assert receta(tmp_path, monkeypatch, "--segundos", "240", "--lr", "2e-5", "--huecos", "512") == RECETA["receta"]


@pytest.mark.parametrize("otro", [("--respuestas", "4"), ("--repasar-cada", "1"), ("--max-fichas", "1024")])
def test_con_otros_ajustes_es_otra(tmp_path, monkeypatch, otro):
    assert receta(tmp_path, monkeypatch, *otro) != RECETA["receta"]
