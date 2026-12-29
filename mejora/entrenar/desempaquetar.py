"""Saca del fichero que se sirve (GGUF) todo lo que hace falta para entrenar con él: configuración, vocabulario y pesos.

Cuando el fichero de la red está redondeado a pocos bits y no hay unos pesos originales que coincidan con él, entrenar con los
originales enseña a un modelo algo distinto del que se usa. Aquí se entrena con los mismos números que tiene la red: se deshace
el empaquetado y se guardan en bf16. Así el añadido aprende con el mismo redondeo con el que va a trabajar, no hay que bajar
nada más, y el único sha256 que hay que comprobar es el del manifiesto. El resultado sale igual, bit a bit, en cualquier máquina;
su sha256 queda en `base.json` y cada entrenamiento lo apunta.

    python -m entrenar.desempaquetar --modelo M.gguf --manifiesto man.json --salida BASE
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import struct
from collections import deque
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np
import torch

from . import formatos as fo

TEXTO = "model.language_model."


def _leer(ruta):
    from gguf import GGUFReader

    r = GGUFReader(str(ruta))
    return r, {k: f for k, f in r.fields.items()}


# --- Qwen3.5 ---


def config_qwen35(v) -> dict:
    """La misma información que config.json, sacada de la cabecera. v(nombre) devuelve un dato de la cabecera."""
    n, cada = v("block_count"), v("full_attention_interval")
    return {"architectures": ["Qwen3_5ForConditionalGeneration"], "model_type": "qwen3_5", "tie_word_embeddings": True, "text_config": {
        "model_type": "qwen3_5_text", "hidden_size": v("embedding_length"), "intermediate_size": v("feed_forward_length"), "num_hidden_layers": n,
        "num_attention_heads": v("attention.head_count"), "num_key_value_heads": v("attention.head_count_kv"), "head_dim": v("attention.key_length"),
        "hidden_act": "silu", "rms_norm_eps": round(v("attention.layer_norm_rms_epsilon"), 12), "attention_bias": False,
        "linear_conv_kernel_dim": v("ssm.conv_kernel"), "linear_key_head_dim": v("ssm.state_size"), "linear_num_key_heads": v("ssm.group_count"),
        "linear_num_value_heads": v("ssm.time_step_rank"), "linear_value_head_dim": v("ssm.inner_size") // v("ssm.time_step_rank"),
        "layer_types": ["linear_attention" if (i + 1) % cada else "full_attention" for i in range(n)], "full_attention_interval": cada,
        "tie_word_embeddings": True, "max_position_embeddings": v("context_length"), "mtp_num_hidden_layers": 1, "rope_parameters": {
            "rope_type": "default", "rope_theta": v("rope.freq_base"), "partial_rotary_factor": v("rope.dimension_count") / v("attention.key_length"),
            "mrope_section": v("rope.dimension_sections")[:3], "mrope_interleaved": True}}}


QWEN35 = {"token_embd.weight": "embed_tokens.weight", "output_norm.weight": "norm.weight"}
QWEN35_CAPA = {
    "attn_norm.weight": "input_layernorm.weight", "post_attention_norm.weight": "post_attention_layernorm.weight",
    "attn_q.weight": "self_attn.q_proj.weight", "attn_k.weight": "self_attn.k_proj.weight", "attn_v.weight": "self_attn.v_proj.weight",
    "attn_output.weight": "self_attn.o_proj.weight", "attn_q_norm.weight": "self_attn.q_norm.weight", "attn_k_norm.weight": "self_attn.k_norm.weight",
    "attn_qkv.weight": "linear_attn.in_proj_qkv.weight", "attn_gate.weight": "linear_attn.in_proj_z.weight",
    "ssm_alpha.weight": "linear_attn.in_proj_a.weight", "ssm_beta.weight": "linear_attn.in_proj_b.weight",
    "ssm_out.weight": "linear_attn.out_proj.weight", "ssm_conv1d.weight": "linear_attn.conv1d.weight", "ssm_a": "linear_attn.A_log",
    "ssm_dt.bias": "linear_attn.dt_bias", "ssm_norm.weight": "linear_attn.norm.weight",
    "ffn_gate.weight": "mlp.gate_proj.weight", "ffn_up.weight": "mlp.up_proj.weight", "ffn_down.weight": "mlp.down_proj.weight"}


def deshacer_qwen35(nombre: str, x: np.ndarray, c: dict) -> np.ndarray:
    """El motor guarda las cabezas de la atención lineal en otro orden y las normas sumando uno. Aquí se deshace."""
    k, v = c["linear_num_key_heads"], c["linear_num_value_heads"]

    def orden(dim):  # posición en el fichero de cada fila original
        return np.argsort(np.arange(v * dim).reshape(k, v // k, dim).transpose(1, 0, 2).reshape(-1))

    d, qk = c["linear_value_head_dim"], 2 * k * c["linear_key_head_dim"]
    if nombre.endswith("in_proj_qkv.weight"):
        return np.concatenate([x[:qk], x[qk:][orden(d)]])
    if nombre.endswith("conv1d.weight"):
        return np.concatenate([x[:qk], x[qk:][orden(d)]])[:, None]
    if nombre.endswith("in_proj_z.weight"):
        return x[orden(d)]
    if nombre.endswith("out_proj.weight"):
        return x[:, orden(d)]
    if nombre.endswith(("in_proj_a.weight", "in_proj_b.weight", "dt_bias")):
        return x[orden(1)]
    if nombre.endswith("A_log"):
        return np.log(-x[orden(1)].astype(np.float64)).astype(np.float32)  # en float32 el último bit depende del procesador
    if nombre.endswith("norm.weight") and not nombre.endswith("linear_attn.norm.weight"):
        return x - 1
    return x


ARQUITECTURAS = {"qwen35": (config_qwen35, QWEN35, QWEN35_CAPA, deshacer_qwen35)}


# --- Vocabulario ---

PARTIR = {"qwen35": r"(?i:'s|'t|'re|'ve|'m|'ll|'d)|[^\r\n\p{L}\p{N}]?[\p{L}\p{M}]+|\p{N}| ?[^\s\p{L}\p{M}\p{N}]+[\r\n]*|\s*[\r\n]+|\s+(?!\S)|\s+"}


def vocabulario(campos: dict):
    """tokenizer.json equivalente al vocabulario del fichero: las mismas reglas que usa el motor, sin normalizar el texto antes."""
    from tokenizers import AddedToken, Regex, Tokenizer, decoders, pre_tokenizers
    from tokenizers.models import BPE

    dato = lambda k: campos["tokenizer.ggml." + k].contents()
    if dato("model") != "gpt2" or dato("pre") not in PARTIR:
        raise ValueError(f"no sé leer el vocabulario {dato('model')}/{dato('pre')}")
    fichas, tipos = dato("tokens"), dato("token_type")
    t = Tokenizer(BPE(vocab={f: i for i, f in enumerate(fichas)}, merges=[tuple(m.split(" ")) for m in dato("merges")]))
    t.pre_tokenizer = pre_tokenizers.Sequence([pre_tokenizers.Split(Regex(PARTIR[dato("pre")]), "isolated"), pre_tokenizers.ByteLevel(False, use_regex=False)])
    t.decoder = decoders.ByteLevel()
    # Tipo 3: de control, escritas a mano son texto. Tipo 4: el motor las reconoce siempre, estén donde estén.
    for tipo, especial in ((3, True), (4, False)):
        t.add_tokens([AddedToken(f, special=especial, normalized=False) for f, x in zip(fichas, tipos) if x == tipo])
    return t


# --- Pesos ---


def pesos(lector, arq: str, c: dict):
    """(nombre, forma, tipo, función que da los bytes) de cada peso, en el orden del fichero."""
    from gguf.quants import dequantize

    _, sueltos, capa, deshacer = ARQUITECTURAS[arq]
    for t in lector.tensors:
        if t.name.startswith("blk."):
            _, i, resto = t.name.split(".", 2)
            if int(i) >= c["num_hidden_layers"]:
                continue
            nombre = f"{TEXTO}layers.{i}.{capa[resto]}"
        else:
            nombre = TEXTO + sueltos[t.name]
        forma = tuple(int(x) for x in reversed(t.shape))
        grande = len(forma) == 2 and "conv1d" not in nombre
        final = (forma[0], 1, forma[1]) if "conv1d" in nombre else forma

        def dar(t=t, forma=forma, nombre=nombre, grande=grande):
            x = deshacer(nombre, np.asarray(dequantize(t.data, t.tensor_type), np.float32).reshape(forma), c)
            y = torch.from_numpy(np.array(x, order="C")).to(torch.bfloat16 if grande else torch.float32)
            return (y.view(torch.int16) if grande else y).numpy().tobytes()

        yield nombre, final, "BF16" if grande else "F32", dar


def guardar_pesos(ruta: Path, lista, hilos=4) -> str:
    """Escribe un .safetensors sin tener todos los pesos en memoria a la vez. Devuelve su sha256."""
    lista, cab, n = list(lista), {}, 0
    for nombre, forma, tipo, _ in lista:
        b = int(np.prod(forma)) * (2 if tipo == "BF16" else 4)
        cab[nombre], n = {"dtype": tipo, "shape": list(forma), "data_offsets": [n, n + b]}, n + b
    h = json.dumps(cab | {"__metadata__": {"format": "pt"}}, separators=(",", ":")).encode()
    h += b" " * (-len(h) % 8)
    tmp, sha, espera = ruta.with_name(ruta.name + ".parte"), hashlib.sha256(), deque()
    with open(tmp, "wb") as f, ThreadPoolExecutor(hilos) as ex:
        def escribir(b):
            f.write(b)
            sha.update(b)

        def el_primero():
            nombre, tarea = espera.popleft()
            b = tarea.result()
            ini, fin = cab[nombre]["data_offsets"]
            if len(b) != fin - ini:
                raise ValueError(f"{nombre}: {len(b)} bytes en vez de {fin - ini}")
            escribir(b)

        escribir(struct.pack("<Q", len(h)) + h)
        for nombre, _, _, dar in lista:
            espera.append((nombre, ex.submit(dar)))
            if len(espera) > hilos:
                el_primero()
        while espera:
            el_primero()
    tmp.replace(ruta)
    return sha.hexdigest()


def desempaquetar(modelo, salida, sha="", solo_config=False, hilos=4) -> dict:
    lector, campos = _leer(modelo)
    arq = campos["general.architecture"].contents()
    if arq not in ARQUITECTURAS:
        raise ValueError(f"no sé desempaquetar un modelo {arq!r}: falta en desempaquetar.py")
    forma = {t.name: tuple(int(x) for x in reversed(t.shape)) for t in lector.tensors}
    conf = ARQUITECTURAS[arq][0](lambda k: campos[f"{arq}.{k}"].contents())
    conf["text_config"]["vocab_size"] = forma["token_embd.weight"][0]
    if "output.weight" in forma:
        raise ValueError("este modelo tiene una salida aparte de la tabla de fichas, y aún no se sabe entrenar así")
    salida = Path(salida)
    fo.guardar_json(salida / "config.json", conf)
    vocabulario(campos).save(str(salida / "tokenizer.json"))
    if not solo_config:
        s = guardar_pesos(salida / "model.safetensors", pesos(lector, arq, conf["text_config"]), hilos)
        fo.guardar_json(salida / "base.json", {"modelo_sha256": sha, "pesos_sha256": s})
    return conf


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--modelo", required=True)
    p.add_argument("--manifiesto", help="comprobar antes que el fichero es el del manifiesto")
    p.add_argument("--salida", required=True)
    p.add_argument("--hilos", type=int, default=min(4, os.cpu_count() or 1))
    p.add_argument("--solo-config", action="store_true", help="sin pesos: basta para convertir un añadido y para pasar textos a fichas")
    a = p.parse_args()
    sha = ""
    if a.manifiesto:
        sha, quiero = fo.sha_fichero(a.modelo), json.loads(Path(a.manifiesto).read_text(encoding="utf-8"))["modelo"]["sha256"]
        if sha != quiero:
            raise SystemExit(f"el fichero no es el del manifiesto: {sha} en vez de {quiero}")
        print("fichero comprobado", sha, flush=True)
    c = desempaquetar(a.modelo, a.salida, sha, a.solo_config, a.hilos)["text_config"]
    print(f"{c['model_type']}: {c['num_hidden_layers']} capas, ancho {c['hidden_size']}, {c['vocab_size']} fichas")
    if not a.solo_config:
        print((Path(a.salida) / "base.json").read_text())


if __name__ == "__main__":
    main()
