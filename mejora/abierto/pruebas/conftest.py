import json
import sys
from pathlib import Path

import pytest

AQUI = Path(__file__).resolve().parent
sys.path[:0] = [str(AQUI), str(AQUI.parents[1]), str(AQUI.parents[1] / "entrenar" / "pruebas")]  # mejora/ y el modelo minúsculo

import torch  # noqa: E402

torch.set_num_threads(1)

FIN = [1, 106, *range(400, 430)]  # muchas formas de terminar: con pesos al azar, si no, todas las respuestas se cortan


@pytest.fixture(scope="session")
def base(tmp_path_factory):
    """Modelo minúsculo con la forma de Qwen3.5, pesos al azar y una ficha por letra, y su manifiesto."""
    import diminuto as di
    from tokenizers import Tokenizer, decoders, models, pre_tokenizers

    d = tmp_path_factory.mktemp("abierto")
    di.crear(d / "base", conf=di.config_qwen35(vocab=di.VOCAB, capas=4))
    letras = sorted(pre_tokenizers.ByteLevel.alphabet())
    voc = {f"<{i}>": i for i in range(di.VOCAB) if not 110 <= i < 110 + len(letras)} | {c: 110 + i for i, c in enumerate(letras)}
    t = Tokenizer(models.BPE(vocab=voc, merges=[]))
    t.pre_tokenizer, t.decoder = pre_tokenizers.ByteLevel(add_prefix_space=False), decoders.ByteLevel()
    t.save(str(d / "base" / "tokenizer.json"))
    man = di.MANIFIESTO | {"fin": FIN, "modelo": di.MANIFIESTO["modelo"] | {"origen": "https://huggingface.co/Qwen/Qwen3.5-pruebas"}}
    (d / "man.json").write_text(json.dumps(man))
    return d
