import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

AQUI = Path(__file__).resolve().parent
sys.path[:0] = [str(AQUI), str(AQUI.parent.parent)]  # las piezas de prueba y la carpeta mejora/

try:
    import torch
    torch.set_num_threads(1)  # con modelos minúsculos, más hilos solo estorban
except ImportError:
    pass

SRC = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
E2B = Path(os.environ.get("BASE_E2B", "/root/herr/modelos/e2b-qat"))
QWEN = Path(os.environ.get("QWEN_GGUF", "/root/herr/modelos/qwen3.5-4b-q4_k_m.gguf"))
MANIFIESTOS = AQUI.parents[2] / "spec" / "manifiestos"
MAN = {"gemma4": MANIFIESTOS / "gemma-4-e2b.json",
       "qwen35": Path(os.environ.get("QWEN_MANIFIESTO") or next((x for x in (MANIFIESTOS / "qwen3.5-4b.json",) if x.exists()), "/root/herr/qwen35/qwen3.5-4b.json"))}


def correr(*orden):
    r = subprocess.run([sys.executable, *map(str, orden)], capture_output=True, text=True, env=os.environ | {"HF_HUB_OFFLINE": "1"})
    assert r.returncode == 0, r.stderr[-1500:]


@pytest.fixture(scope="session", params=["qwen35", "gemma4"])
def servido(request, tmp_path_factory):
    """Modelo minúsculo con el vocabulario de verdad, en los dos formatos: el de PyTorch y el del motor oficial.

    Con Qwen los pesos de PyTorch se sacan del fichero del motor, como en un ciclo de verdad.
    """
    import diminuto as di
    from entrenar import formatos as fo
    from entrenar import motor_oficial as mt

    fam, vocab = request.param, {"qwen35": QWEN, "gemma4": E2B / "tokenizer.json"}[request.param]
    for f, n in ((SRC / "convert_hf_to_gguf.py", "LLAMA_SRC"), (vocab, "QWEN_GGUF o BASE_E2B"), (MAN[fam], "manifiesto")):
        if not f.exists():
            pytest.skip(f"falta {f} ({n})")
    try:
        mt.carpeta_motor()
    except mt.ErrorMotor as e:
        pytest.skip(str(e))
    d = tmp_path_factory.mktemp(fam)
    if fam == "qwen35":
        from entrenar.desempaquetar import desempaquetar

        correr(AQUI / "convertir_diminuto.py", SRC, QWEN, di.crear(d / "original", conf=di.config_qwen35()), d / "m.gguf")
        desempaquetar(d / "m.gguf", d / "base", fo.sha_fichero(d / "m.gguf"))
    else:
        b = di.crear(d / "base", vocab=262144, ventana=64)
        for f in ("tokenizer.json", "tokenizer_config.json"):
            shutil.copy(E2B / f, b / f)
        correr(SRC / "convert_hf_to_gguf.py", "--outtype", "f32", "--outfile", d / "m.gguf", b)
    man = json.loads(MAN[fam].read_text())
    man["modelo"] |= {"sha256": fo.sha_fichero(d / "m.gguf"), "bytes": (d / "m.gguf").stat().st_size}
    man["fin"] += range(10000, 60000)  # muchas formas de terminar: con pesos al azar, si no, todas las respuestas se cortan
    fo.guardar_json(d / "man.json", man)
    fo.guardar_jsonl(d / "banco.jsonl", [di.ejercicio(i) for i in range(4)])
    return d
