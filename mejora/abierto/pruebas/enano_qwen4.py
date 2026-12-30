"""Un Qwen4 minúsculo, con todas sus piezas (atención lineal y con índice, especialistas y tabla de trozos), guardado como lo guarda Transformers.

Los pesos son al azar: sirve para ver que todo encaja, no para contestar. El ensayo entero sin tarjeta, con el motor oficial y Unsloth de verdad, son dos minutos. Hace falta
un Python con lo de requisitos-qwen4.json (P; lo instala poner_programas), los ficheros del conversor de llama.cpp (L, los de entrenar/conversor.py) y la carpeta tokenizer-compat de Qwen/Qwen4-35B-A3B (T):

    $P abierto/pruebas/enano_qwen4.py E/hf T
    PYTHONPATH=$L/gguf-py $P $L/convert_hf_to_gguf.py E/hf --no-mtp --outtype q8_0 --outfile E/enano.gguf
    LLAMA_DIR=… python3 -m abierto.estudiar_qwen4 --cuaderno C --preguntas Q --salida R --trabajo W --gguf E/enano.gguf --python $P --cpu --minutos 1 --vueltas 40 --lr 0.02 --tope 12 --a-la-vez 4

Con un cuaderno de ocho preguntas y siempre la misma respuesta, «antes» son letras sueltas y «después» es esa respuesta, también en preguntas que no estaban.
"""

import shutil
import sys
from pathlib import Path

import torch

CONF = dict(
    vocab_size=248320, hidden_size=128, num_hidden_layers=4, num_attention_heads=4, num_key_value_heads=2, head_dim=32, linear_num_key_heads=4, linear_num_value_heads=4,
    linear_key_head_dim=32, linear_value_head_dim=32, moe_intermediate_size=64, shared_expert_intermediate_size=64, num_experts=8, num_experts_per_tok=2, hc_count=4, hc_lowrank=16,
    ple_layer_ids=[2], ple_embed_dim=128, heads_per_ngram=8, ngram_size=3, ngram_vocab_size_base=2000, make_ngram_vocab_size_divisible_by=64, split_ngram_parts=4,
    indexer_n_heads=2, indexer_kv_heads=1, indexer_head_dim=32, indexer_budget=64, indexer_compress_ratio=4, output_gate_type="sigmoid", max_position_embeddings=8192,
    layer_types=["linear_attention"] * 3 + ["indexed_attention"], bos_token_id=248044, eos_token_id=248044, dtype="bfloat16",
    rope_parameters={"rope_type": "default", "rope_theta": 10000000.0, "partial_rotary_factor": 0.25, "mrope_section": [2, 1, 1], "mrope_interleaved": True})


def fabricar(carpeta, tokenizer) -> None:
    from transformers.models.qwen4_moe.configuration_qwen4_moe import Qwen4MoeTextConfig
    from transformers.models.qwen4_moe.modeling_qwen4_moe import Qwen4MoeForCausalLM

    torch.manual_seed(1)
    m = Qwen4MoeForCausalLM(Qwen4MoeTextConfig(**CONF)).to(torch.bfloat16)
    m.save_pretrained(carpeta)
    for n in ("tokenizer.json", "tokenizer_config.json", "chat_template.jinja"):
        shutil.copy(Path(tokenizer) / n, carpeta)
    print(f"{sum(p.numel() for p in m.parameters()) / 1e6:.0f} millones de números en {carpeta}")


if __name__ == "__main__":
    fabricar(*sys.argv[1:3])
