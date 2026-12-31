"""Escribe muchas respuestas a la vez con vLLM. Se usa igual que `escribir.Escritor`, para modelos que con aquel irían demasiado lentos.

vLLM va en su propio proceso y comparte tarjeta con quien aprende, por turnos: `dormir` suelta la memoria de las respuestas y `despertar` la vuelve a
pedir. Al soltarla se olvida también lo ya leído, así que nunca se mezclan cuentas hechas con el añadido de antes; aun así, cada paso lleva un nombre
de añadido distinto, porque vLLM reconoce lo ya leído por el nombre y no por los pesos.
"""

from __future__ import annotations

import json
import os
import shutil
import tempfile
import time
from pathlib import Path

from .escribir import Peticion, en_bucle

# Las piezas con añadido, con el nombre que les da vLLM. Los especialistas no entran: envolverlos lo haría todo más lento para nada.
PIEZAS = {"todo": ["qkv_proj", "o_proj", "in_proj_qkvz", "out_proj", "gate_up_proj", "down_proj"], "atencion": ["qkv_proj", "o_proj", "in_proj_qkvz", "out_proj"]}


def para_vllm(nombre: str) -> str:
    """El nombre de un tensor del añadido como si lo hubiera guardado PEFT sobre el modelo entero, que es como viene el fichero."""
    return nombre.replace("base_model.model.model.layers.", "base_model.model.model.language_model.layers.", 1)


class Escritor:
    def __init__(self, base, man: dict, *, filas=192, max_fichas=2048, largo=4096, memoria_gb=15.0, objetivos="todo", r=16, motor=None, **opciones):
        self.man, self.max_fichas, self.filas, self.fin, self.r = man, max_fichas, filas, set(man["fin"]), r
        self.leidas = self.escritas = 0
        self.carpeta = Path(tempfile.mkdtemp(prefix="anadido-", dir="/dev/shm" if Path("/dev/shm").is_dir() else None))
        self.peticion_lora, self.numero, self.dormido = None, 0, False
        os.environ["ENJAMBRE_AZAR"] = json.dumps({"muestreo": man["muestreo"], "prohibidas": man.get("prohibidas") or []})
        if motor is None:
            from vllm import LLM

            motor = LLM(**{
                "model": str(base), "language_model_only": True, "max_model_len": largo, "max_num_seqs": filas, "kv_cache_memory_bytes": int(memoria_gb * 1e9),
                "enable_cumem_allocator": True, "enable_lora": True, "max_loras": 1, "max_cpu_loras": 1, "max_lora_rank": r, "lora_target_modules": PIEZAS[objetivos],
                "logits_processors": ["abierto.azar_vllm:AzarPublico"], "disable_log_stats": True, "seed": 0} | opciones)
        self.motor = motor

    # --- El añadido ---

    def poner(self, tensores: dict | None) -> None:
        """{nombre de PEFT: tensor}, o None para escribir con el modelo de partida."""
        if tensores is None:
            self.peticion_lora = None
            return
        from vllm.lora.request import LoRARequest

        from entrenar.modelo import guardar_anadido

        self.numero += 1
        d = self.carpeta / f"p{self.numero}"
        guardar_anadido({para_vllm(n): t for n, t in tensores.items()}, d, "", self.r, 2 * self.r)
        self.peticion_lora = LoRARequest(lora_name=d.name, lora_int_id=self.numero, lora_path=str(d))
        shutil.rmtree(self.carpeta / f"p{self.numero - 2}", ignore_errors=True)

    # --- Turnos con quien aprende ---

    def dormir(self) -> None:
        if not self.dormido:
            self.motor.sleep(level=0, mode="keep")
            self.motor.release_kv_cache_memory()
            self.dormido = True

    def despertar(self) -> None:
        if self.dormido:
            self.motor.wake_up(tags=["kv_cache"])
            self.dormido = False

    # --- Escribir ---

    def _opciones(self, p: Peticion, entre=None):
        from vllm import SamplingParams
        from vllm.sampling_params import RepetitionDetectionParams

        # El bucle de siempre: las últimas 96 fichas son cuatro veces lo mismo. Así no se siguen escribiendo hasta el tope.
        return SamplingParams(temperature=0.0, max_tokens=p.tope or self.max_fichas, stop_token_ids=sorted(self.fin), ignore_eos=True, detokenize=False,
                              repetition_detection=RepetitionDetectionParams(max_pattern_size=24, min_pattern_size=24, min_count=4),
                              extra_args=({"semilla": p.semilla} if p.azar else {}) | ({"entre": entre} if entre else {}) or None)

    def escribir(self, peticiones: list[Peticion], entre: dict | None = None) -> list[dict]:
        """{"f": fichas, "x": final} de cada una, y en "z" la ficha con la que terminó. `entre`: {petición: únicas fichas que valen}."""
        self.despertar()
        orden = sorted(range(len(peticiones)), key=lambda i: (peticiones[i].tanda, peticiones[i].entrada))
        ys = self.motor.generate([{"prompt_token_ids": peticiones[i].entrada} for i in orden], [self._opciones(peticiones[i], (entre or {}).get(i)) for i in orden],
                                 lora_request=self.peticion_lora, use_tqdm=False)
        r = [{} for _ in peticiones]
        for i, y in zip(orden, ys):
            o = y.outputs[0]
            r[i] = self._leer(list(o.token_ids), o.finish_reason)
            self.leidas += len(peticiones[i].entrada)
            self.escritas += len(r[i]["f"])
        return r

    def _leer(self, f: list[int], motivo: str) -> dict:
        if motivo == "stop" and f and f[-1] in self.fin:
            return {"f": f[:-1], "x": "eog", "z": f[-1]}
        return {"f": f, "x": "bucle" if motivo == "repetition" or en_bucle(f) else "largo"}

    def cerrar(self) -> None:
        shutil.rmtree(self.carpeta, ignore_errors=True)


def medir(e: Escritor, peticiones: list[Peticion]) -> dict:
    t = time.time()
    ys = e.escribir(peticiones)
    s = time.time() - t
    return {"respuestas": len(ys), "fichas": sum(len(y["f"]) for y in ys), "segundos": round(s, 1), "fichas_por_segundo": round(sum(len(y["f"]) for y in ys) / s),
            "finales": {x: sum(y["x"] == x for y in ys) for x in ("eog", "largo", "bucle")}}
