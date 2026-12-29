"""Modelo de mentira con la misma estructura que Gemma 4 E2B (capas que comparten claves, ventana corta y larga,
tablas por capa y MLP doble), pero minúsculo y con pesos al azar. Solo para pruebas: no sabe nada."""

import json
from pathlib import Path

import torch
from safetensors.torch import save_file

VOCAB = 512
MANIFIESTO = {"v": 1, "modelo": {"nombre": "diminuto", "archivo": "x", "bytes": 0, "sha256": "0" * 64},
              "plantilla": {"inicio": [2], "abre_turno": [105], "cierra_turno": [106], "sistema": "s", "usuario": "u",
                            "asistente": "m", "entre": "\n"},
              "fin": [1, 106, *range(300, 308)], "prohibidas": [0, 2, 3, 105], "muestreo": {"t_mil": 1000, "min_p_mil": 100, "k": 64},
              "motor": "b13368", "umbrales": {"r_bien": 80, "r_mal": 200, "min_w": 10000, "salto_d": 3000, "castigos": False}}


def config(vocab=VOCAB, capas=6, ancho=64, ventana=16) -> dict:
    tipos = ["sliding_attention", "sliding_attention", "full_attention"] * (capas // 3)
    return {"architectures": ["Gemma4ForConditionalGeneration"], "model_type": "gemma4", "dtype": "bfloat16",
            "eos_token_id": [1, 106], "tie_word_embeddings": True,
            "text_config": {
                "model_type": "gemma4_text", "attention_bias": False, "attention_dropout": 0.0, "attention_k_eq_v": False,
                "bos_token_id": 2, "dtype": "bfloat16", "enable_moe_block": False, "eos_token_id": 1,
                "final_logit_softcapping": 30.0, "global_head_dim": 32, "head_dim": 16, "hidden_activation": "gelu_pytorch_tanh",
                "hidden_size": ancho, "hidden_size_per_layer_input": 8, "initializer_range": 0.02, "intermediate_size": 128,
                "layer_types": tipos, "max_position_embeddings": 4096, "num_attention_heads": 4, "num_hidden_layers": capas,
                "num_key_value_heads": 1, "num_kv_shared_layers": capas // 2, "pad_token_id": 0, "rms_norm_eps": 1e-6,
                "rope_parameters": {"full_attention": {"partial_rotary_factor": 0.25, "rope_theta": 1000000.0, "rope_type": "proportional"},
                                    "sliding_attention": {"rope_theta": 10000.0, "rope_type": "default"}},
                "sliding_window": ventana, "tie_word_embeddings": True, "use_cache": True, "use_double_wide_mlp": True,
                "vocab_size": vocab, "vocab_size_per_layer_input": vocab}}


def config_qwen35(vocab=248320, capas=8) -> dict:
    """Como Qwen3.5-4B: una capa de atención normal de cada cuatro y el resto de atención lineal con puertas."""
    return {"architectures": ["Qwen3_5ForConditionalGeneration"], "model_type": "qwen3_5", "tie_word_embeddings": True, "text_config": {
        "model_type": "qwen3_5_text", "vocab_size": vocab, "hidden_size": 64, "intermediate_size": 128, "num_hidden_layers": capas,
        "num_attention_heads": 4, "num_key_value_heads": 2, "head_dim": 64, "hidden_act": "silu", "rms_norm_eps": 1e-6, "attention_bias": False,
        "linear_conv_kernel_dim": 4, "linear_key_head_dim": 16, "linear_value_head_dim": 16, "linear_num_key_heads": 2, "linear_num_value_heads": 4,
        "layer_types": ["linear_attention" if (i + 1) % 4 else "full_attention" for i in range(capas)], "full_attention_interval": 4,
        "tie_word_embeddings": True, "max_position_embeddings": 4096, "mtp_num_hidden_layers": 1, "rope_parameters": {
            "rope_type": "default", "rope_theta": 10000000.0, "partial_rotary_factor": 0.25, "mrope_section": [3, 3, 2], "mrope_interleaved": True}}}


def config_ministral(vocab=131072, capas=4) -> dict:
    return {"architectures": ["Mistral3ForConditionalGeneration"], "model_type": "mistral3", "tie_word_embeddings": True, "text_config": {
        "model_type": "ministral3", "vocab_size": vocab, "hidden_size": 64, "intermediate_size": 128, "num_hidden_layers": capas,
        "num_attention_heads": 4, "num_key_value_heads": 2, "head_dim": 32, "hidden_act": "silu", "rms_norm_eps": 1e-5, "attention_bias": False,
        "mlp_bias": False, "tie_word_embeddings": True, "max_position_embeddings": 4096, "sliding_window": None, "rope_parameters": {
            "rope_type": "yarn", "rope_theta": 1000000.0, "factor": 16.0, "beta_fast": 32.0, "beta_slow": 1.0, "mscale": 1.0,
            "mscale_all_dim": 1.0, "original_max_position_embeddings": 16384, "llama_4_scaling_beta": 0.1, "type": "yarn"}}}


def crear(carpeta, semilla=0, tipo=torch.bfloat16, conf=None, **kw) -> Path:
    """Escribe config.json y model.safetensors con pesos al azar, con los nombres que usan los ficheros publicados."""
    import importlib

    from entrenar import modelos

    carpeta = Path(carpeta)
    carpeta.mkdir(parents=True, exist_ok=True)
    c = conf or config(**kw)
    (carpeta / "config.json").write_text(json.dumps(c))
    from transformers import AutoConfig
    ct = AutoConfig.from_pretrained(carpeta).get_text_config()
    modulo, clase = modelos.familia(c).clase
    with torch.device("meta"):
        m = getattr(importlib.import_module(f"transformers.models.{modulo}.modeling_{modulo}"), clase)(ct)
    g, t = torch.Generator().manual_seed(semilla), {}
    for n, p in [*m.named_parameters(), *((n, b) for n, b in m.named_buffers() if n.endswith("layer_scalar"))]:
        if n == "lm_head.weight" and ct.tie_word_embeddings:
            continue
        if n.endswith("layer_scalar"):
            x = torch.full(p.shape, 0.9)
        elif n.endswith("A_log"):
            x = torch.log(torch.rand(p.shape, generator=g) * 4 + 0.05)
        elif p.dim() == 1:
            # En Qwen3.5 las normas se guardan restando uno.
            x = (0 if modulo == "qwen3_5" and "linear_attn.norm" not in n else 1) + 0.1 * torch.randn(p.shape, generator=g)
        else:
            x = torch.randn(p.shape, generator=g) * (0.35 if n == "model.embed_tokens.weight" else p.shape[-1] ** -0.5)
        t[n.replace("model.", "model.language_model.", 1)] = x.to(tipo).contiguous()
    save_file(t, carpeta / "model.safetensors", {"format": "pt"})
    return carpeta


class Letras:
    """Una ficha por letra: suficiente para probar la plantilla sin vocabulario."""

    @staticmethod
    def fichas(texto):
        return [200 + (ord(c) % 300) for c in texto]

    @staticmethod
    def texto(fichas):
        return " ".join(map(str, fichas))


def ejercicio(i: int) -> dict:
    return {"id": f"solo-pruebas/{i}", "familia": f"solo-pruebas/f{i % 3}", "idioma": "es", "enunciado": f"{i}+{i * 7 % 10}=",
            "corrector": "ninguno", "procedencia": {"fuente": "solo para pruebas"}}


class Nota:
    def __init__(self, bien, limpia=True):
        self.robusta, self.limpia = bien, limpia


def corregir_bajas(_ejercicio, texto: str) -> Nota:
    """Corrector de prueba: acierta si más de la mitad de las fichas son menores de 256."""
    f = [int(x) for x in texto.split()]
    return Nota(2 * sum(t < 256 for t in f) > len(f))


def corregir_a_suertes(_ejercicio, texto: str) -> Nota:
    """Corrector de prueba para textos sin sentido: la mitad de las respuestas «aciertan», siempre las mismas."""
    import hashlib
    n = Nota(hashlib.sha256(texto.encode()).digest()[0] % 2 == 0)
    n.estricta = n.robusta
    return n
