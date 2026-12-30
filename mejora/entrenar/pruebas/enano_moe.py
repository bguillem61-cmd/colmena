"""Un modelo de especialistas minúsculo, guardado como el grande: en 8 bits, con cada especialista suelto y repartido en dos ficheros."""

from __future__ import annotations

import importlib.util
import json
import sys
from pathlib import Path

import torch

from entrenar import expertos

CONF = {
    "model_type": "qwen3_5_moe_text", "hidden_size": 256, "num_hidden_layers": 4, "num_attention_heads": 4, "num_key_value_heads": 2, "head_dim": 64,
    "num_experts": 12, "num_experts_per_tok": 3, "moe_intermediate_size": 128, "shared_expert_intermediate_size": 128, "vocab_size": 320,
    "layer_types": ["linear_attention"] * 3 + ["full_attention"], "linear_num_key_heads": 2, "linear_num_value_heads": 4, "linear_key_head_dim": 32,
    "linear_value_head_dim": 64, "linear_conv_kernel_dim": 4, "tie_word_embeddings": False, "rms_norm_eps": 1e-6, "hidden_act": "silu",
    "max_position_embeddings": 4096, "rope_parameters": {"rope_type": "default", "rope_theta": 10000.0, "partial_rotary_factor": 0.25, "mrope_section": [4, 2, 2]}}


def _clase(vocab=320):
    """La clase de referencia sale de una copia del módulo a la que nadie ha cambiado nada: `lineal.poner` cambia las cuentas del original."""
    nombre = "transformers.models.qwen3_5_moe.copia_para_pruebas"
    if nombre not in sys.modules:
        s = importlib.util.find_spec("transformers.models.qwen3_5_moe.modeling_qwen3_5_moe")
        s = importlib.util.spec_from_file_location(nombre, s.origin)
        sys.modules[nombre] = importlib.util.module_from_spec(s)
        s.loader.exec_module(sys.modules[nombre])
    mod = sys.modules[nombre]
    from transformers.models.qwen3_5_moe.configuration_qwen3_5_moe import Qwen3_5MoeTextConfig
    return mod.Qwen3_5MoeForCausalLM, Qwen3_5MoeTextConfig(**CONF | {"vocab_size": vocab})


def fabricar(carpeta, semilla=1, vocab=320):
    """Escribe la carpeta y devuelve el modelo de referencia de Transformers en float32, con los mismos pesos que quedan tras pasar por 8 bits."""
    from safetensors.torch import save_file

    carpeta = Path(carpeta)
    carpeta.mkdir(parents=True, exist_ok=True)
    torch.manual_seed(semilla)
    clase, conf = _clase(vocab)
    conf._attn_implementation = "eager"
    m = clase(conf).to(torch.float32).eval()
    m.model.rotary_emb = type(m.model.rotary_emb)(conf)
    en_8, t = ("q_proj", "k_proj", "v_proj", "o_proj", "in_proj_qkv", "in_proj_z", "out_proj", "gate_proj", "up_proj", "down_proj"), {}
    with torch.no_grad():
        for n, p in m.named_parameters():
            g = n.replace("model.", "model.language_model.", 1) if n.startswith("model.") else n
            if p.dim() > 1 and "mlp.gate." not in n and "norm" not in n:
                p.normal_(0, 0.5 / p.shape[-1] ** 0.5)
            if n.endswith("mlp.gate.weight"):
                p.normal_(0, 0.3)
            if ".mlp.experts." in n:
                for j in range(p.shape[0]):
                    x = p[j].chunk(2) if n.endswith("gate_up_proj") else [p[j]]
                    for cual, y in zip(("gate_proj", "up_proj") if len(x) > 1 else ("down_proj",), x):
                        w, e = expertos.cerrar(y)
                        y.copy_(expertos.abrir(w[None], e[None], torch.float32)[0])
                        t[g.rpartition(".")[0] + f".{j}.{cual}.weight"], t[g.rpartition(".")[0] + f".{j}.{cual}.weight_scale_inv"] = w, e
            elif n.split(".")[-2] in en_8:
                w, e = expertos.cerrar(p)
                p.copy_(expertos.abrir(w[None], e[None], torch.float32)[0])
                t[g], t[g + "_scale_inv"] = w, e
            else:
                p.copy_(p.to(torch.bfloat16))
                t[g] = p.to(torch.bfloat16).clone()
    t["mtp.layers.0.nada.weight"] = torch.zeros(2)
    ks = sorted(t)
    for i in (0, 1):
        save_file({k: t[k].contiguous().clone() for k in ks[i::2]}, carpeta / f"model-{i}.safetensors", {"format": "pt"})
    (carpeta / "config.json").write_text(json.dumps(CONF | {"vocab_size": vocab, "architectures": ["Qwen3_5MoeForCausalLM"]}), encoding="utf-8")
    return m
