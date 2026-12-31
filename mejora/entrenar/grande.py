"""Carga para aprender un modelo de especialistas guardado en 8 bits (Qwen3.6-35B-A3B-FP8), sin abrirlo entero.

Los especialistas, que son nueve décimas partes, se quedan en 8 bits (`expertos.py`). Lo demás se abre a 16 al cargar: son 3 GB y así todo lo que
lleva añadido son piezas normales. Son los mismos ficheros con los que escribe vLLM: no se bajan dos modelos ni se aprende sobre uno distinto.
"""

from __future__ import annotations

import importlib
import json
import re
import threading
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import torch

from . import expertos, lineal, modelos
from . import modelo as mo

_EXPERTO = re.compile(r"model\.layers\.(\d+)\.mlp\.experts\.(\d+)\.(gate|up|down)_proj\.(weight|weight_scale_inv)")


def _nombre(k: str) -> str | None:
    """El nombre en el modelo de solo texto; None si es de la parte que ve o de la que adivina fichas."""
    if k.startswith(("mtp.", "model.visual.", "visual.")):
        return None
    return k.replace("model.language_model.", "model.", 1)


class _Capas:
    """Junta los pesos sueltos de los especialistas de cada capa y, cuando están todos, los lleva a la tarjeta de una vez."""

    def __init__(self, conf, aparato, imitar: bool):
        self.e, self.m, self.d, self.aparato, self.imitar = conf.num_experts, conf.moe_intermediate_size, conf.hidden_size, aparato, imitar
        self.uno, self.capas, self.listas = threading.Lock(), {}, {}

    def _nueva(self) -> dict:
        b, e, m, d = expertos.BLOQUE, self.e, self.m, self.d
        return {"gu": torch.empty(e, 2 * m, d, dtype=torch.float8_e4m3fn), "gue": torch.empty(e, 2 * m // b, d // b),
                "do": torch.empty(e, d, m, dtype=torch.float8_e4m3fn), "doe": torch.empty(e, d // b, m // b), "faltan": 6 * e}

    def meter(self, capa: int, j: int, cual: str, que: str, t) -> None:
        with self.uno:
            if capa not in self.capas:
                self.capas[capa] = self._nueva()
            c = self.capas[capa]
        a, b = ("gu", "gue") if cual != "down" else ("do", "doe")
        sitio = c[a if que == "weight" else b][j]
        if cual != "down":
            n = sitio.shape[0] // 2
            sitio = sitio[:n] if cual == "gate" else sitio[n:]
        if sitio.shape != t.shape:
            raise ValueError(f"especialista {j} de la capa {capa}, {cual} {que}: {tuple(t.shape)} en vez de {tuple(sitio.shape)}")
        sitio.copy_(t)
        with self.uno:
            c["faltan"] -= 1
            entera = not c["faltan"]
        if entera:
            self.listas[capa] = expertos.Expertos(*(c.pop(k).to(self.aparato) for k in ("gu", "gue", "do", "doe")), imitar=self.imitar)


def cargar(carpeta, tipo="bf16", aparato="cuda", imitar=True, hilos=8):
    """Modelo de texto congelado. `imitar`: redondea lo que entra en cada pieza de 8 bits igual que hace vLLM al escribir."""
    from safetensors import safe_open
    from transformers import AutoConfig

    carpeta, dt = Path(carpeta), mo.TIPOS[tipo]
    conf = AutoConfig.from_pretrained(carpeta).get_text_config()
    fam = modelos.familia(mo.leer_config(carpeta))
    conf._attn_implementation = "sdpa"
    mod = importlib.import_module(f"transformers.models.{fam.clase[0]}.modeling_{fam.clase[0]}")
    lineal.poner(mod)
    if str(aparato) != "cpu" and lineal.hay_fla():
        mod.torch_chunk_gated_delta_rule, mod.causal_conv1d_fn = lineal.regla_fla, lineal.conv_compilada
        print("GRANDE: la atención lineal, con flash-linear-attention", flush=True)
    antes = torch.get_default_dtype()
    try:
        torch.set_default_dtype(dt)
        with torch.device("meta"):
            m = getattr(mod, fam.clase[1])(conf)
    finally:
        torch.set_default_dtype(antes)
    faltan = {n for n, _ in m.named_parameters() if ".mlp.experts." not in n}
    capas, medias, uno, en_8 = _Capas(conf, aparato, imitar), {}, threading.Lock(), []

    def poner(n: str, t) -> None:
        with uno:
            mo._poner(m, n, _colocar(t, n, m, dt, aparato))
            faltan.discard(n)

    def fichero(f: Path) -> None:
        with safe_open(f, framework="pt", device="cpu") as s:
            for k in s.keys():
                n = _nombre(k)
                if n is None:
                    continue
                if x := _EXPERTO.fullmatch(n):
                    capas.meter(int(x[1]), int(x[2]), x[3], x[4], s.get_tensor(k))
                    continue
                pieza, _, hoja = n.rpartition(".")
                if hoja != "weight_scale_inv" and n not in faltan:
                    raise ValueError(f"{k}: este peso sobra")
                t = s.get_tensor(k)
                if hoja == "weight_scale_inv" or t.dtype == torch.float8_e4m3fn:  # viene en dos partes, y pueden estar en ficheros distintos
                    with uno:
                        otra = medias.pop(pieza, None)
                        if otra is None:
                            medias[pieza] = t
                    if otra is None:
                        continue
                    w, e = (otra, t) if hoja == "weight_scale_inv" else (t, otra)
                    t = expertos.abrir(w.to(aparato)[None], e.to(aparato)[None], dt)[0]
                    n = pieza + ".weight"
                    en_8.append(pieza)
                poner(n, t)

    with ThreadPoolExecutor(hilos) as h:
        list(h.map(fichero, mo._ficheros(carpeta)))
    if faltan or medias or len(capas.listas) != conf.num_hidden_layers:
        raise ValueError(f"faltan pesos: {sorted(faltan)[:5]} {sorted(medias)[:3]}, capas con sus especialistas: {len(capas.listas)}")
    for i, x in capas.listas.items():
        m.model.layers[i].mlp.experts = x
    if imitar:
        for n in en_8:
            m.get_submodule(n).register_forward_pre_hook(expertos.redondear_entrada)
    m.model.embed_tokens = mo.Tabla(m.model.embed_tokens, dt)
    m.model.rotary_emb = type(m.model.rotary_emb)(conf).to(aparato)
    vacios = [n for n, t in [*m.named_parameters(), *m.named_buffers()] if t.is_meta]
    if vacios:
        raise ValueError(f"sin valor: {vacios[:5]}")
    return mo._congelar(m)


def _colocar(t, nombre: str, m, dt, aparato):
    """Tablas, tal cual. Piezas normales y el selector, en el tipo de la cuenta. Lo pequeño (normas, convoluciones) en float32."""
    if "embed_tokens" in nombre or nombre == "lm_head.weight":
        return t.to(aparato)
    s = m.get_submodule(nombre.rpartition(".")[0])
    return t.to(aparato, dt if isinstance(s, torch.nn.Linear) or nombre.endswith(".mlp.gate.weight") else torch.float32)


def config_de(carpeta) -> dict:
    return json.loads((Path(carpeta) / "config.json").read_text(encoding="utf-8"))
