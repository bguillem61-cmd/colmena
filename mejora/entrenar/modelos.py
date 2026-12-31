"""Lo único que cambia de una familia de modelos a otra: qué piezas pueden llevar añadido y cómo se llaman.

Lo demás (plantilla, fichas de fin y prohibidas, muestreo, fichero) lo dice el manifiesto. Para añadir una familia se
escribe aquí su función, y `pruebas/test_por_familia.py` comprueba con un modelo minúsculo que el añadido hace lo mismo en
Transformers y en el motor oficial.
"""

from __future__ import annotations

from dataclasses import dataclass, field

MLP = {"mlp.gate_proj": "ffn_gate", "mlp.up_proj": "ffn_up", "mlp.down_proj": "ffn_down"}
ATENCION = {"self_attn.q_proj": "attn_q", "self_attn.k_proj": "attn_k", "self_attn.v_proj": "attn_v", "self_attn.o_proj": "attn_output"}
LINEAL = {"linear_attn.in_proj_qkv": "attn_qkv", "linear_attn.in_proj_z": "attn_gate", "linear_attn.out_proj": "ssm_out"}
COMPARTIDO = {"mlp.shared_expert.gate_proj": "ffn_gate_shexp", "mlp.shared_expert.up_proj": "ffn_up_shexp", "mlp.shared_expert.down_proj": "ffn_down_shexp"}
LINEAL_PUERTAS = {"linear_attn.in_proj_a": "ssm_alpha", "linear_attn.in_proj_b": "ssm_beta"}  # muy pequeñas: 32 salidas


def _mlp(d: int, ancho: int) -> dict:
    return {"mlp.gate_proj": (d, ancho), "mlp.up_proj": (d, ancho), "mlp.down_proj": (ancho, d)}


def _atencion(d: int, cabezas: int, kv: int, dim: int, doble=1) -> dict:
    return {"self_attn.q_proj": (d, cabezas * dim * doble), "self_attn.k_proj": (d, kv * dim), "self_attn.v_proj": (d, kv * dim),
            "self_attn.o_proj": (cabezas * dim, d)}


def _clasica(c: dict, _i: int) -> dict:
    d, h = c["hidden_size"], c["num_attention_heads"]
    return _atencion(d, h, c.get("num_key_value_heads") or h, c.get("head_dim") or d // h) | _mlp(d, c["intermediate_size"])


def _gemma4(c: dict, i: int) -> dict:
    """Las últimas capas usan las claves y los valores de otra, y tienen el MLP el doble de ancho."""
    d, dim, kv = c["hidden_size"], c["head_dim"], c["num_key_value_heads"]
    if c["layer_types"][i] == "full_attention":
        dim, kv = c.get("global_head_dim") or dim, c.get("num_global_key_value_heads") or kv
    comparte = i >= c["num_hidden_layers"] - (c.get("num_kv_shared_layers") or 0)
    r = _atencion(d, c["num_attention_heads"], kv, dim) | _mlp(d, c["intermediate_size"] * (2 if comparte and c.get("use_double_wide_mlp") else 1))
    return {k: v for k, v in r.items() if not (comparte and k in ("self_attn.k_proj", "self_attn.v_proj"))}


def _qwen35(c: dict, i: int) -> dict:
    """Una capa de atención normal (con puerta: la consulta sale doble) de cada cuatro; las demás, de atención lineal."""
    d = c["hidden_size"]
    if c["layer_types"][i] == "full_attention":
        return _atencion(d, c["num_attention_heads"], c["num_key_value_heads"], c["head_dim"], 2) | _mlp(d, c["intermediate_size"])
    v, k = c["linear_num_value_heads"], c["linear_num_key_heads"] * c["linear_key_head_dim"]
    val = v * c["linear_value_head_dim"]
    return {"linear_attn.in_proj_qkv": (d, 2 * k + val), "linear_attn.in_proj_z": (d, val), "linear_attn.in_proj_a": (d, v),
            "linear_attn.in_proj_b": (d, v), "linear_attn.out_proj": (val, d)} | _mlp(d, c["intermediate_size"])


def _qwen35_moe(c: dict, i: int) -> dict:
    """Como la anterior, con 256 especialistas en vez del MLP. Se enseña al que comparten todas las fichas; los demás y su selector no se tocan."""
    s = _qwen35(c | {"intermediate_size": c["shared_expert_intermediate_size"]}, i)
    return {k.replace("mlp.", "mlp.shared_expert."): v for k, v in s.items()}


@dataclass(frozen=True)
class Familia:
    gguf: str  # general.architecture del fichero que se sirve
    formas: object  # (configuración, capa) -> {pieza: (entrada, salida)}
    clase: tuple[str, str] = ("", "")  # módulo y clase de Transformers con solo la parte de texto; vacío: la que elija la biblioteca
    piezas: dict = field(default_factory=lambda: ATENCION | MLP)  # nombre en Transformers -> nombre en el fichero servido
    # Añadidos que se pueden pedir. «ampliado» solo existe donde hay piezas que normalmente no se tocan.
    conjuntos: dict = field(default_factory=lambda: {"todo": (*ATENCION, *MLP), "mlp": tuple(MLP)})
    origen: str = ""  # cómo empieza `modelo.origen` en los manifiestos de esta familia
    # Pesos originales con los que se entrena: (repositorio, revisión, sha256). Vacío: los del propio fichero que se sirve.
    pesos: tuple[str, str, str] | None = None
    a_la_vez: int = 4096  # fichas por cálculo al aprender; con 11 GB de pesos caben de sobra en una tarjeta de 24 GB
    lr_grpo: float = 8e-6
    lr_control: float = 1e-4


FAMILIAS = {
    # El fichero que se sirve es una copia exacta de estos pesos, hechos ya para 4 bits.
    "gemma4_text": Familia("gemma4", _gemma4, ("gemma4", "Gemma4ForCausalLM"), origen="https://huggingface.co/google/gemma-4-", pesos=(
        "google/gemma-4-E2B-it-qat-q4_0-unquantized", "6befbaca7398925921802abd1f277b495b78b738",
        "33fe0cece08fb527ffefbd1a3a9ce73bd71073727993a283506293e5c6bf0137")),
    # El conversor v1.2.0 fundiría las piezas de la atención lineal: el añadido solo vale para un fichero que las lleve separadas.
    "qwen3_5_text": Familia("qwen35", _qwen35, ("qwen3_5", "Qwen3_5ForCausalLM"), ATENCION | MLP | LINEAL | LINEAL_PUERTAS, {
        "todo": (*ATENCION, *MLP, *LINEAL), "mlp": tuple(MLP), "clasico": (*ATENCION, *MLP),
        "ampliado": (*ATENCION, *MLP, *LINEAL, *LINEAL_PUERTAS)}, origen="https://huggingface.co/Qwen/Qwen3.5-"),
    "qwen3_5_moe_text": Familia("qwen35moe", _qwen35_moe, ("qwen3_5_moe", "Qwen3_5MoeForCausalLM"), ATENCION | LINEAL | COMPARTIDO, {
        "todo": (*ATENCION, *LINEAL, *COMPARTIDO), "atencion": (*ATENCION, *LINEAL)}, origen="https://huggingface.co/Qwen/Qwen3.6-", a_la_vez=8192),
    "qwen3": Familia("qwen3", _clasica, ("qwen3", "Qwen3ForCausalLM"), origen="https://huggingface.co/Qwen/Qwen3-"),
    "ministral3": Familia("mistral3", _clasica, ("ministral3", "Ministral3ForCausalLM"), origen="https://huggingface.co/mistralai/Ministral-3-"),
}
OBJETIVOS = ("todo", "mlp", "clasico", "ampliado", "atencion")


def texto(config: dict) -> dict:
    """La configuración de la parte de texto, esté sola o dentro de un modelo que también ve u oye."""
    return config.get("text_config") or config


def familia(config: dict) -> Familia:
    t = texto(config)["model_type"]
    if t not in FAMILIAS:
        raise ValueError(f"no sé qué piezas de un modelo {t!r} pueden llevar añadido: falta en modelos.py")
    return FAMILIAS[t]


def del_manifiesto(man: dict) -> Familia:
    """La familia del modelo de un manifiesto, por la página de la que sale."""
    o = man["modelo"]["origen"]
    r = [f for f in FAMILIAS.values() if f.origen and o.startswith(f.origen)]
    if len(r) != 1:
        raise ValueError(f"no conozco la familia de {o!r}: falta en modelos.py")
    return r[0]


def formas(config: dict, objetivos: str) -> dict[tuple[int, str], tuple[int, int]]:
    """{(capa, pieza): (entrada, salida)} de todo lo que lleva añadido."""
    f, c = familia(config), texto(config)
    if objetivos not in f.conjuntos:
        raise ValueError(f"en esta familia no existe el añadido {objetivos!r}: {sorted(f.conjuntos)}")
    r = {(i, p): x for i in range(c["num_hidden_layers"]) for p, x in f.formas(c, i).items() if p in f.conjuntos[objetivos]}
    return dict(sorted(r.items()))


def tensores_peft(config: dict, objetivos: str, r: int) -> dict[str, tuple[int, int]]:
    """Nombre y forma de cada tensor del añadido tal como lo guarda PEFT."""
    t = {}
    for (i, p), (ent, sal) in formas(config, objetivos).items():
        t[f"base_model.model.model.layers.{i}.{p}.lora_A.weight"] = (r, ent)
        t[f"base_model.model.model.layers.{i}.{p}.lora_B.weight"] = (sal, r)
    return dict(sorted(t.items()))


def tensores_gguf(config: dict, objetivos: str, r: int) -> dict[str, tuple[int, int]]:
    """Nombre y forma (filas, columnas) de cada tensor del añadido en el fichero que carga el motor."""
    t, piezas = {}, familia(config).piezas
    for (i, p), (ent, sal) in formas(config, objetivos).items():
        t[f"blk.{i}.{piezas[p]}.weight.lora_a"], t[f"blk.{i}.{piezas[p]}.weight.lora_b"] = (r, ent), (sal, r)
    return dict(sorted(t.items()))
