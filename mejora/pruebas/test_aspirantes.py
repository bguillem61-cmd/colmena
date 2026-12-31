"""Preparar una aspirante: con las piezas de las dos que trae el programa tienen que salir sus mismos ficheros, byte a byte, con la receta que ya paga la red."""

import json
from pathlib import Path

import pytest

pytest.importorskip("reasoning_gym")
import aspirantes as asp

MEJORA = Path(asp.__file__).parent


@pytest.mark.parametrize("cual", ["qwen3.6-35b-a3b", "qwen3.5-4b"])
def test_sale_la_que_trae_el_programa(cual, tmp_path):
    b = (MEJORA / "datos" / "aspirantes" / f"{cual}.json").read_bytes()
    a = asp.leer(b)
    for f in ("manifiesto", "config", "serie", "tareas"):
        (tmp_path / f).write_text(a[f], encoding="utf-8")
    o = [x for f in ("manifiesto", "config", "serie", "tareas") for x in (f"--{f}", str(tmp_path / f))]
    o += ["--vocabulario", a["vocabulario"], "--nombre", a["nombre"], "--tarjeta", str(a["pide"]["tarjeta_gb"]), "--memoria", str(a["pide"]["memoria_gb"])]
    assert asp.main(["preparar", *o, "--salida", str(tmp_path / "asp.json")]) == 0
    assert (tmp_path / "asp.json").read_bytes() == b
    # Los niveles que elige «gimnasio elegir», y los ajustes de siempre, son los de la grande. La pequeña practica cosas más fáciles.
    assert (asp.tareas_de(MEJORA / "datos" / "grande" / "elegidas-red.json") == json.loads(a["tareas"])) == (cual == "qwen3.6-35b-a3b")


@pytest.mark.parametrize("tareas", [{"n_queens": [1]}, {"shortest_path": [1]}, {"palindrome_generation": [77]}, {"no_existe": [1]}])
def test_solo_de_lo_que_se_puede_practicar(tareas, tmp_path, capsys):
    """Las reservadas para el examen, las vetadas y las que no hay."""
    (tmp_path / "t").write_text(json.dumps(tareas))
    a = asp.leer((MEJORA / "datos" / "aspirantes" / "qwen3.5-4b.json").read_bytes())
    for f in ("manifiesto", "config"):
        (tmp_path / f).write_text(a[f], encoding="utf-8")
    assert asp.main(["preparar", "--manifiesto", str(tmp_path / "manifiesto"), "--config", str(tmp_path / "config"), "--tareas", str(tmp_path / "t"), "--vocabulario", "ab" * 32, "--salida", str(tmp_path / "x")]) == 1
    assert "tarea" in capsys.readouterr().err and not (tmp_path / "x").exists()


def test_lo_que_solo_se_examina_es_lo_del_gimnasio():
    from banco import gimnasio as gim
    assert sorted(asp.RESERVADAS) == list(asp.RESERVADAS) == sorted(gim.RESERVADAS)
    b = (MEJORA / "datos" / "aspirantes" / "qwen3.6-35b-a3b.json").read_bytes()
    assert asp.leer(b)
    with pytest.raises(asp.NoVale, match="solo se examina"):
        asp.leer(b.replace(b'\\"power_function\\":[10,11,12,13]', b'\\"quantum_lock\\":[1]'))
