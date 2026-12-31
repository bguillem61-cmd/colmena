"""Pasa un modelo minúsculo de prueba al formato del motor con el conversor oficial, copiando el vocabulario de un GGUF de verdad.

Dos cambios en memoria, sin tocar el conversor: el vocabulario se copia (no hace falta tokenizer.json) y, en Qwen3.5, las piezas
de la atención lineal se dejan separadas, como en el fichero publicado que se sirve (el conversor v1.2.0 las fundiría en una).

    python convertir_diminuto.py LLAMA_SRC VOCABULARIO.gguf CARPETA SALIDA.gguf [fundido] [bf16]
"""

import runpy
import sys
from pathlib import Path

src, vocab, carpeta, salida, *resto = sys.argv[1:]
sys.path[:0] = [src, str(Path(src) / "gguf-py")]

import gguf  # noqa: E402

from conversion import get_model_class  # noqa: E402
from conversion.base import ModelBase, ModelType, get_model_architecture  # noqa: E402

lector = gguf.GGUFReader(vocab)
clase = get_model_class(get_model_architecture(ModelBase.load_hparams(Path(carpeta), False), ModelType.TEXT))


def copiar_vocabulario(self):
    for k, f in lector.fields.items():
        if k.startswith("tokenizer.") and "chat_template" not in k:
            self.gguf_writer.add_key_value(k, f.contents(), f.types[0], f.types[-1] if len(f.types) > 1 else None)


clase.set_vocab = copiar_vocabulario
if hasattr(clase, "no_mtp"):
    clase.no_mtp = True
if hasattr(clase, "_SHARED_INPUT_MERGES") and "fundido" not in resto:
    clase._SHARED_INPUT_MERGES = ()
sys.argv = ["convert_hf_to_gguf.py", "--outtype", "bf16" if "bf16" in resto else "f32", "--outfile", salida, carpeta]
runpy.run_path(str(Path(src) / "convert_hf_to_gguf.py"), run_name="__main__")
