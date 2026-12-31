"""Un vLLM de mentira para probar sin tarjeta: las mismas llamadas, escribiendo despacio con el modelo minúsculo y con el azar de verdad (azar_vllm.py).

Es estricto a propósito: falla si se le pide escribir dormido, si se le suelta la memoria sin pausarlo o si el añadido no lleva los nombres del fichero.
"""

import importlib
from types import SimpleNamespace as N

import torch

from .sampling_params import SamplingParams


class LLM:
    hechas = []

    def __init__(self, model, max_num_seqs, max_model_len, logits_processors, lora_target_modules, enable_lora, enable_cumem_allocator, language_model_only, max_lora_rank, **_):
        from entrenar import grande
        from entrenar import modelo as mo

        assert enable_lora and enable_cumem_allocator and language_model_only
        self.m = mo.poner_anadido(grande.cargar(model, "bf16", "cpu"), "todo", bytes(32), max_lora_rank, 2 * max_lora_rank)
        self.sal, self.ps, self.largo, self.filas, self.puesto = mo.Salida(self.m), mo.parametros(self.m), max_model_len, max_num_seqs, None
        self.pausado = self.suelto = False
        mod, clase = logits_processors[0].split(":")
        self.vocab = self.sal.pesos.shape[0]
        self.azar = getattr(importlib.import_module(mod), clase)(None, N(max_num_reqs=max_num_seqs, device="cpu", vocab_size=self.vocab))
        LLM.hechas.append(self)

    def sleep(self, level, mode):
        assert level == 0 and mode == "keep"
        self.pausado = True

    def release_kv_cache_memory(self):
        assert self.pausado and not self.suelto
        self.suelto = True

    def wake_up(self, tags):
        assert tags == ["kv_cache"] and self.suelto
        self.pausado = self.suelto = False

    def _poner(self, lora) -> None:
        from safetensors.torch import load_file

        if lora is not None and lora.lora_int_id != self.puesto:
            t = load_file(lora.lora_path + "/adapter_model.safetensors")
            assert all(n.startswith("base_model.model.model.language_model.layers.") for n in t)
            t = {n.replace("model.language_model.", "model.", 1): x for n, x in t.items()}
            assert set(t) == set(self.ps)
            with torch.no_grad():
                for n, p in self.ps.items():
                    p.copy_(t[n])
            self.puesto = lora.lora_int_id

    @torch.no_grad()
    def generate(self, entradas, opciones, lora_request, use_tqdm):
        from entrenar import modelo as mo

        assert not self.pausado and not self.suelto, "está dormido"
        self._poner(lora_request)
        r = []
        for i in range(0, len(entradas), self.filas):
            tanda = [(list(e["prompt_token_ids"]), len(e["prompt_token_ids"]), o) for e, o in zip(entradas[i:i + self.filas], opciones[i:i + self.filas])]
            hechas, vivas = [None] * len(tanda), list(range(len(tanda)))
            for k, (_, _, o) in enumerate(tanda):
                type(self.azar).validate_params(o)
                self.azar.add_request(k, o)
            self.azar.apply_staged_writes()
            while vivas:
                largo = max(len(tanda[k][0]) for k in vivas)
                ids = torch.tensor([tanda[k][0] + [0] * (largo - len(tanda[k][0])) for k in vivas])
                pos = torch.tensor([len(tanda[k][0]) - 1 for k in vivas], dtype=torch.int32)
                with self.m.disable_adapter() if lora_request is None else torch.no_grad():
                    h = mo.oculto(self.m, ids, use_cache=False).last_hidden_state
                L = self.azar.apply(self.sal(h[torch.arange(len(vivas)), pos.long()]), N(expanded_idx_mapping=torch.tensor(vivas, dtype=torch.int32), pos=pos))
                assert (torch.isfinite(L).sum(-1) == 1).all()
                for k, t in zip(list(vivas), L.argmax(-1).tolist()):
                    f, n, o = tanda[k]
                    f.append(t)
                    motivo = "stop" if t in o.stop_token_ids else "length" if len(f) - n >= o.max_tokens or len(f) >= self.largo else None
                    if motivo:
                        hechas[k] = N(outputs=[N(token_ids=f[n:], finish_reason=motivo)])
                        vivas.remove(k)
            r += hechas
        return r


__all__ = ["LLM", "SamplingParams"]
