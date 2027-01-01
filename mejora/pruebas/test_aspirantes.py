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


@pytest.mark.parametrize("de, a, vale", [('"r":16', '"r":32', True), ('"lr":0.0001', '"lr":1e-05', True), ('"ejercicios":24000', '"ejercicios":3000', True), ('"coseno_min":0.7', '"coseno_min":0.0', False),
                                         ('"repasar_cada":2', '"repasar_cada":1000000000', False), ('"ejercicios":24000', '"ejercicios":1000000000', False), ('{"azar":"drand"}', '{"azar":"drand","sin_repasar":999}', False),
                                         ('"max_fichas":2048', '"max_fichas":4096', False), ('"lr":0.0001', '"lr":1', False), ('"filtrar":"no"', '"filtrar":"no","notas_min":0.0', False)])
def test_los_ajustes_que_se_eligen(de, a, vale):
    """Lo que decide qué se paga no lo elige quien la presenta; y los ejercicios los fabrican otra vez todos los puestos, así que tienen tope. Lo mismo, en Go, en interno/aspirantes."""
    b = (MEJORA / "datos" / "aspirantes" / "qwen3.6-35b-a3b.json").read_bytes()
    x = asp.leer(b)
    otra = asp.escribir(x | {"serie": x["serie"].replace(de, a, 1)})
    assert otra != b
    if vale:
        assert asp.leer(otra)
        return
    with pytest.raises(asp.NoVale, match="ajustes"):
        asp.leer(otra)


def test_las_reglas_de_todas_son_las_de_las_carreras_que_abre_el_programa(tmp_path):
    """Las mismas para las dos IA que trae, aunque sus recetas sean distintas: son las que mira interno/premios (Conf.EsDe)."""
    from enjambre import cadena, mesa
    (tmp_path / "banco.jsonl").write_text("".join(json.dumps({"id": f"x/{i}", "enunciado": f"{i}"}) + "\n" for i in range(3)))
    (tmp_path / "lista.jsonl").write_text('{"e": "x/1"}\n')
    for cual in ("qwen3.6-35b-a3b", "qwen3.5-4b"):
        a = asp.leer((MEJORA / "datos" / "aspirantes" / f"{cual}.json").read_bytes())
        serie = json.loads(a["serie"])
        (tmp_path / "man.json").write_text(a["manifiesto"], encoding="utf-8")
        conf = mesa.crear(tmp_path / cual, json.loads(a["config"]), tmp_path / "man.json", [tmp_path / "banco.jsonl"], tmp_path / "lista.jsonl", "00" * 32, relevo=cadena.AJUSTES | serie["relevo"], **serie["ajustes"])
        assert asp.reglas(conf) == json.loads((MEJORA / "datos" / "grande" / "receta.json").read_text(encoding="utf-8"))["reglas"], "han cambiado las reglas de lo que se paga: hay que decidirlo, y ponerlas en receta.json"
