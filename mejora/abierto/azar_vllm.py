"""El azar público dentro de vLLM: en cada ficha deja una sola opción, la misma que saldría en cualquier otra máquina con esos números.

vLLM carga esta clase por su nombre en el proceso que usa la tarjeta (`logits_processors=["abierto.azar_vllm:AzarPublico"]`). La interfaz es la de su
versión 0.35 (docs/features/custom_logitsprocs.md): una fila de números por respuesta en marcha, y `ctx.pos` dice en qué posición va cada una.
"""

from __future__ import annotations

import json
import os

from vllm.v1.worker.gpu.sample.logits_processor import LogitsProcessor

LETRAS = 8  # opciones como mucho en una pregunta de elegir
VARIABLE = "ENJAMBRE_AZAR"  # {"muestreo": {...}, "prohibidas": [...]}, puesto por quien arranca vLLM


class AzarPublico(LogitsProcessor):
    def __init__(self, vllm_config, req_states):
        import torch

        from entrenar import ruido as ru

        c, n, d = json.loads(os.environ[VARIABLE]), req_states.max_num_reqs, req_states.device
        self.mu = ru.Muestreo.de_manifiesto(c)
        self.proh = torch.tensor(sorted(c.get("prohibidas") or []), dtype=torch.int64, device=d)
        self.semilla, self.azar = torch.zeros(n, dtype=torch.int64), torch.zeros(n, dtype=torch.bool)
        self.semilla_d, self.azar_d = self.semilla.to(d), self.azar.to(d)
        self.entre, self.alguna = torch.full((n, LETRAS), -1, dtype=torch.int64), False  # preguntas de elegir letra: las únicas fichas que valen
        self.entre_d = self.entre.to(d)

    @classmethod
    def validate_params(cls, sampling_params) -> None:
        s = (sampling_params.extra_args or {}).get("semilla")
        if s is not None and not (isinstance(s, int) and -(1 << 63) <= s < 1 << 63):
            raise ValueError("la semilla es un entero de 64 bits con signo")

    def add_request(self, req_idx, sampling_params) -> bool:
        s = (sampling_params.extra_args or {}).get("semilla")  # sin semilla: siempre la ficha más probable
        self.semilla[req_idx], self.azar[req_idx] = s or 0, s is not None
        e = (sampling_params.extra_args or {}).get("entre") or []
        self.entre[req_idx] = -1
        for i, f in enumerate(e):
            self.entre[req_idx, i] = f
        self.alguna = self.alguna or bool(e)
        return True

    def apply_staged_writes(self) -> None:
        self.semilla_d.copy_(self.semilla)
        self.azar_d.copy_(self.azar)
        self.entre_d.copy_(self.entre)

    def apply(self, logits, ctx):
        import torch

        from .escribir import elegir

        fila = ctx.expanded_idx_mapping.long()
        if len(self.proh):
            logits[:, self.proh] = float("-inf")
        f = elegir(logits, self.mu, self.semilla_d[fila], ctx.pos.long(), self.azar_d[fila])
        if self.alguna:
            e = self.entre_d[fila]
            g = logits.gather(1, e.clamp(min=0)).masked_fill(e < 0, float("-inf"))
            f = torch.where(e[:, 0] >= 0, e.gather(1, g.argmax(1, keepdim=True))[:, 0], f)
        logits.fill_(float("-inf"))
        return logits.scatter_(1, f[:, None], 0.0)
