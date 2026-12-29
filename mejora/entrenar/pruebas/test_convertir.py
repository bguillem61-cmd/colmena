"""La conversión del añadido y su revisión estricta, con un modelo minúsculo. Necesita el código de llama.cpp v1.2.0 (LLAMA_SRC)."""

import os
from pathlib import Path

import numpy as np
import pytest
import torch

import diminuto as di
from entrenar import convertir as co
from entrenar import modelo as mo

SRC = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
E2B = Path(os.environ.get("BASE_E2B", "/root/herr/modelos/e2b-qat"))
con_conversor = pytest.mark.skipif(not (SRC / "convert_lora_to_gguf.py").exists(), reason="falta el código de llama.cpp (LLAMA_SRC)")
CFG = di.config()


def anadido(carpeta, objetivos="todo", cfg=CFG, fuerza=0.02):
    t = {}
    for n, f in mo.tensores_peft(cfg, objetivos).items():
        t[n] = torch.from_numpy(mo.inicio_a(b"prueba", n, f)) * (1 if "lora_A" in n else fuerza * f[1] ** 0.5)
    mo.guardar_anadido(t, carpeta, "solo-pruebas")
    return carpeta


@pytest.fixture(scope="module")
def hecho(tmp_path_factory):
    d = tmp_path_factory.mktemp("conv")
    di.crear(d / "base")
    for o in ("todo", "mlp"):
        co.convertir(anadido(d / f"peft-{o}", o), d / "base", SRC, d / f"{o}.gguf")
    return d


@con_conversor
def test_convertir_y_validar(hecho):
    for o in ("todo", "mlp"):
        v = co.validar(hecho / f"{o}.gguf", CFG, o, anadido=hecho / f"peft-{o}")
        assert v["tensores"] == len(mo.tensores_gguf(CFG, o))
    with pytest.raises(ValueError, match="de más"):
        co.validar(hecho / "todo.gguf", CFG, "mlp")
    a = co.convertir(hecho / "peft-todo", hecho / "base", SRC, hecho / "sub" / "otra.gguf")
    assert a == co.fo.sha_fichero(hecho / "todo.gguf")  # mismo fichero aunque cambien las carpetas


@con_conversor
def test_rechaza_ficheros_raros(hecho, tmp_path):
    import gguf

    def escribir(ruta, cabeza=None, cambio=None):
        w = gguf.GGUFWriter(str(ruta), "gemma4")
        w.add_type("adapter")
        w.add_string("adapter.type", "lora")
        w.add_name("Anadido")
        w.add_float32("adapter.lora.alpha", 32.0)
        w.add_quantization_version(2)
        if cabeza:
            cabeza(w)
        ts = {n: np.zeros(f, np.float16) for n, f in mo.tensores_gguf(CFG, "todo").items()}
        (cambio or (lambda t: None))(ts)
        for n, t in ts.items():
            w.add_tensor(n, t)
        w.write_header_to_file()
        w.write_kv_data_to_file()
        w.write_tensors_to_file()
        w.close()
        return ruta

    co.validar(escribir(tmp_path / "bien.gguf"), CFG, "todo")
    n0 = next(iter(mo.tensores_gguf(CFG, "todo")))
    disparador = lambda w: w.add_key_value("adapter.alora.invocation_tokens", [1, 2], gguf.GGUFValueType.ARRAY, gguf.GGUFValueType.UINT32)
    casos = {"cabecera": (disparador, None), "finitos": (None, lambda t: t[n0].__setitem__((0, 0), np.nan)),
             "de más": (None, lambda t: t.update({"token_embd.weight.lora_a": np.zeros((2, 2), np.float16)})),
             "de menos": (None, lambda t: t.pop(n0)), "forma": (None, lambda t: t.update({n0: np.zeros((3, 5), np.float16)})),
             "F16": (None, lambda t: t.update({n0: t[n0].astype(np.float32)}))}
    for texto, (cab, cam) in casos.items():
        with pytest.raises(ValueError, match=texto):
            co.validar(escribir(tmp_path / "mal.gguf", cab, cam), CFG, "todo")
    b = (tmp_path / "bien.gguf").read_bytes()
    (tmp_path / "cola.gguf").write_bytes(b + b"\x00" * 64)
    with pytest.raises(ValueError, match="bytes de más"):
        co.validar(tmp_path / "cola.gguf", CFG, "todo")
    with pytest.raises(ValueError, match="valores"):
        co.validar(tmp_path / "bien.gguf", CFG, "todo", anadido=hecho / "peft-todo")


def test_formas_de_e2b():
    """205 parejas y 48,3 MB con las siete proyecciones; 105 y 37,6 MB solo con MLP."""
    if not (E2B / "config.json").exists():
        pytest.skip("falta la configuración del modelo base (BASE_E2B)")
    c = mo.leer_config(E2B)
    for o, n, mb in (("todo", 410, 48.3), ("mlp", 210, 37.6)):
        t = mo.tensores_gguf(c, o)
        assert len(t) == n and sum(a * b * 2 for a, b in t.values()) / 1e6 == pytest.approx(mb, abs=0.05)
