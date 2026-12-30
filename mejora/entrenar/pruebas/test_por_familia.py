"""El añadido hace lo mismo en el entrenador y en el motor oficial, en todas las familias y con cada grupo de piezas.

Los modelos son minúsculos y con pesos al azar, pero tienen la misma estructura y el vocabulario de verdad. Necesita el
código de llama.cpp v1.2.0 (LLAMA_SRC), el motor (LLAMA_DIR) y los vocabularios (QWEN_GGUF, BASE_E2B); lo que falte se salta.
"""

import numpy as np
import pytest
import torch

import diminuto as di
from entrenar import convertir as co
from entrenar import entrenar as en
from entrenar import modelo as mo
from entrenar import modelos
from entrenar import motor_oficial as mt
from entrenar.desempaquetar import desempaquetar


def test_motor_igual_que_entrenador(servido, tmp_path):
    from conftest import SRC

    b, g = servido / "base", np.random.default_rng(0)
    cfg = mo.leer_config(b)
    filas = [{"e": str(k), "t": 0, "a": 0, "x": g.integers(1000, 9000, 9 + 40 * k).tolist(), "y": g.integers(1000, 9000, 2).tolist()} for k in (0, 2)]
    with torch.no_grad():  # objetivos: la quinta opción de cada posición
        m = mo.cargar_base(b, "f32")
        for f in filas:
            f["o"] = mo.Salida(m)(en.ocultos_respuesta(m, [f], "cpu")).topk(5).indices[:, 4].tolist()
    r = {}
    for que in ("sin", *modelos.familia(cfg).conjuntos):
        m, lora = mo.cargar_base(b, "f32"), []
        sal = mo.Salida(m)
        if que != "sin":
            m = mo.poner_anadido(m, que, b"prueba")
            with torch.no_grad():
                for n, p in mo.parametros(m).items():
                    if ".lora_B." in n:
                        p.copy_(torch.from_numpy(mo.inicio_a(b"B", n, tuple(p.shape))) * 0.03 * p.shape[1] ** 0.5)
            mo.guardar_anadido(mo.parametros(m), tmp_path / que, "solo-pruebas")
            co.convertir(tmp_path / que, b, SRC, tmp_path / f"{que}.gguf")
            v = co.validar(tmp_path / f"{que}.gguf", cfg, que, anadido=tmp_path / que)
            assert v["tensores"] == 2 * len(modelos.formas(cfg, que))
            lora = [tmp_path / f"{que}.gguf"]
        propia = en.medir(m, sal, filas, "cpu", 1)
        with mt.Motor(servido / "m.gguf", hilos=1, anadidos=lora) as motor:
            r[que] = (propia, co.media_motor(motor, filas)[0])
    print({k: tuple(round(x, 5) for x in v) for k, v in r.items()})
    assert all(abs(a - b) < 5e-3 for a, b in r.values())  # el motor guarda parte de su memoria en 16 bits
    assert all(abs(r[q][1] - r["sin"][1]) > 0.02 for q in r if q != "sin")  # el añadido cambia algo de verdad


def test_desempaquetar_devuelve_los_pesos(tmp_path):
    """De los pesos de Transformers al fichero del motor y vuelta: los mismos números, bit a bit los grandes."""
    from safetensors.torch import load_file

    from conftest import AQUI, QWEN, SRC, correr
    if not QWEN.exists() or not (SRC / "convert_hf_to_gguf.py").exists():
        pytest.skip("falta el vocabulario de Qwen o el código de llama.cpp")
    b = di.crear(tmp_path / "a", conf=di.config_qwen35(capas=4))
    correr(AQUI / "convertir_diminuto.py", SRC, QWEN, b, tmp_path / "m.gguf")
    c = desempaquetar(tmp_path / "m.gguf", tmp_path / "b", hilos=3)
    x, y = load_file(b / "model.safetensors"), load_file(tmp_path / "b" / "model.safetensors")
    assert set(x) == set(y) and all(torch.equal(x[n], y[n]) for n in x if y[n].dtype == torch.bfloat16)
    assert all(torch.allclose(x[n].float(), y[n].float(), atol=2e-7) for n in x) and sum(y[n].dtype == torch.float32 for n in y) > 20
    o = mo.leer_config(b)["text_config"]
    assert o == {k: c["text_config"].get(k) for k in o}
    assert desempaquetar(tmp_path / "m.gguf", tmp_path / "c", hilos=1) == c
    assert (tmp_path / "b" / "base.json").read_bytes() == (tmp_path / "c" / "base.json").read_bytes()


@pytest.mark.parametrize("fam,config,pesos", [("qwen3_5_text", di.config_qwen35, None), ("ministral3", di.config_ministral, None), ("gemma4_text", di.config, 3)])
def test_tabla_de_familias(fam, config, pesos):
    """Cada pieza que se nombra existe en Transformers con esa forma."""
    import importlib

    from transformers.models.auto.configuration_auto import CONFIG_MAPPING

    c = config(vocab=512)
    f = modelos.familia(c)
    assert f is modelos.FAMILIAS[fam] and bool(f.pesos) == bool(pesos)
    with torch.device("meta"):
        m = getattr(importlib.import_module(f"transformers.models.{f.clase[0]}.modeling_{f.clase[0]}"), f.clase[1])(CONFIG_MAPPING[fam](**modelos.texto(c)))
    for o in f.conjuntos:
        for (i, p), (entra, sale) in modelos.formas(c, o).items():
            assert tuple(m.get_submodule(f"model.layers.{i}.{p}").weight.shape) == (sale, entra)
    lineales = {n for n, x in m.model.layers.named_modules() if isinstance(x, torch.nn.Linear) and "per_layer" not in n}
    assert {f"{i}.{p}" for i, p in modelos.formas(c, "ampliado" if "ampliado" in f.conjuntos else "todo")} == lineales
    with pytest.raises(ValueError, match="no existe el añadido"):
        modelos.formas(c, "otro")


def test_familia_del_manifiesto():
    origen = lambda o: modelos.del_manifiesto({"modelo": {"origen": "https://huggingface.co/" + o}})
    assert origen("Qwen/Qwen3.5-4B").gguf == "qwen35" and origen("google/gemma-4-E2B-it-qat-q4_0-unquantized").gguf == "gemma4"
    with pytest.raises(ValueError, match="no conozco"):
        origen("alguien/otro")
