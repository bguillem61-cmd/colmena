"""Un Qwen3.6-35B-A3B minúsculo, con todas sus piezas y el vocabulario de verdad, guardado como lo guarda Transformers. Los pesos son al azar: sirve para ver que todo encaja.

    python enano_qwen36.py CARPETA CARPETA_DEL_TOKENIZER [denso]        denso: sin especialistas y con la tabla de salida igual que la de entrada, como Qwen3.5-4B
"""

import shutil
import sys
from pathlib import Path

import torch

CONF = dict(
    vocab_size=248320, hidden_size=256, num_hidden_layers=4, num_attention_heads=4, num_key_value_heads=2, head_dim=64, linear_num_key_heads=2, linear_num_value_heads=4,
    linear_key_head_dim=64, linear_value_head_dim=64, linear_conv_kernel_dim=4, moe_intermediate_size=256, shared_expert_intermediate_size=256, num_experts=8, num_experts_per_tok=2,
    layer_types=["linear_attention"] * 3 + ["full_attention"], tie_word_embeddings=False, rms_norm_eps=1e-6, hidden_act="silu", max_position_embeddings=8192, bos_token_id=248044,
    eos_token_id=248044, dtype="bfloat16", mtp_num_hidden_layers=0,
    rope_parameters={"rope_type": "default", "rope_theta": 10000000.0, "partial_rotary_factor": 0.25, "mrope_section": [4, 2, 2], "mrope_interleaved": True})


DENSO = {k: v for k, v in CONF.items() if "expert" not in k and k != "moe_intermediate_size"} | {"intermediate_size": 512, "tie_word_embeddings": True}


def fabricar(carpeta, tokenizer, clase="") -> None:
    from transformers.models.qwen3_5_moe.configuration_qwen3_5_moe import Qwen3_5MoeTextConfig
    from transformers.models.qwen3_5_moe.modeling_qwen3_5_moe import Qwen3_5MoeForCausalLM

    torch.manual_seed(3)
    if clase == "denso":
        from transformers.models.qwen3_5.configuration_qwen3_5 import Qwen3_5TextConfig
        from transformers.models.qwen3_5.modeling_qwen3_5 import Qwen3_5ForCausalLM
        m = Qwen3_5ForCausalLM(Qwen3_5TextConfig(**DENSO)).to(torch.float32)
    else:
        m = Qwen3_5MoeForCausalLM(Qwen3_5MoeTextConfig(**CONF)).to(torch.float32)
    with torch.no_grad():
        for n, p in m.named_parameters():  # ni planos ni iguales: que unas fichas sean más probables que otras
            if p.dim() > 1 and "norm" not in n and "conv1d" not in n:
                p.normal_(0, 0.3 if n.endswith("mlp.gate.weight") else 0.5 if "embed" in n and clase != "denso" else (4.0 if "lm_head" in n or "embed" in n else 1.0) * p.shape[-1] ** -0.5)
        m.lm_head.weight[248046] *= 3.2  # la ficha de terminar, para que alguna respuesta acabe sola
    m.to(torch.bfloat16).save_pretrained(carpeta)
    for n in ("tokenizer.json", "tokenizer_config.json", "chat_template.jinja"):
        shutil.copy(Path(tokenizer) / n, carpeta)


if __name__ == "__main__":
    fabricar(*sys.argv[1:4])
