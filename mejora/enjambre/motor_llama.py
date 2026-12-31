"""Escribe muchas respuestas a la vez con las bibliotecas de llama.cpp, sin pasar por su servidor. Solo numpy y la biblioteca estándar.

    echo '{"gguf": …, "peticiones": …}' | LLAMA_DIR=… python -m enjambre.motor_llama        una línea por respuesta, en cuanto acaba

`llama-server` sortea cada ficha en un solo hilo, copiando y recorriendo tres veces las 248.320 opciones de cada respuesta, y cuando unas acaban antes que otras la tarjeta hace varias
pasadas donde bastaría una: con 48 respuestas a la vez espera más de la mitad del tiempo (medido el 30-12-2026: 200 fichas/s en una RTX 5090). Aquí se hace la misma cuenta sobre los
números tal como los deja el motor, y siempre en una pasada. Salen las mismas fichas: el sorteo es el de `aprender_pc.sortear`, y hay una prueba que compara los dos.

Va en su propio proceso: si el motor se cae, se cae solo, y al acabar la tarjeta queda libre del todo. Las estructuras son las de include/llama.h de la versión b13368; al abrir se
comprueba que los valores por defecto están donde tienen que estar, y si no, se sale con el código 6 y se escribe con el servidor.
"""

from __future__ import annotations

import ctypes as C
import json
import math
import os
import sys
import time
from collections import deque
from pathlib import Path

import numpy as np

VENTANA, BLOQUE = 96, 24  # lo mismo que en entrenar/ruido.py: un bucle son 96 fichas que repiten un trozo de 24 o menos
OTRA_VERSION = 6


class Modelo(C.Structure):  # llama_model_params
    _fields_ = [("devices", C.c_void_p), ("tensor_buft_overrides", C.c_void_p), ("n_gpu_layers", C.c_int32), ("split_mode", C.c_int), ("load_mode", C.c_int), ("lazy_mode", C.c_int),
                ("main_gpu", C.c_int32), ("tensor_split", C.c_void_p), ("progress_callback", C.c_void_p), ("progress_callback_user_data", C.c_void_p), ("kv_overrides", C.c_void_p),
                *((n, C.c_bool) for n in ("vocab_only", "check_tensors", "use_extra_bufts", "no_host", "no_alloc", "load_mtp"))]


class Contexto(C.Structure):  # llama_context_params
    _fields_ = [*((n, C.c_uint32) for n in ("n_ctx", "n_batch", "n_ubatch", "n_seq_max", "n_rs_seq", "n_outputs_max", "n_outputs_max_per_seq")), ("n_threads", C.c_int32),
                ("n_threads_batch", C.c_int32), *((n, C.c_int) for n in ("ctx_type", "rope_scaling_type", "pooling_type", "attention_type", "flash_attn_type")),
                *((n, C.c_float) for n in ("rope_freq_base", "rope_freq_scale", "yarn_ext_factor", "yarn_attn_factor", "yarn_beta_fast", "yarn_beta_slow")), ("yarn_orig_ctx", C.c_uint32),
                ("cb_eval", C.c_void_p), ("cb_eval_user_data", C.c_void_p), ("type_k", C.c_int), ("type_v", C.c_int), ("moe_cache_size", C.c_size_t), ("moe_cache_cpu_share", C.c_float),
                ("abort_callback", C.c_void_p), ("abort_callback_data", C.c_void_p),
                *((n, C.c_bool) for n in ("embeddings", "offload_kqv", "no_perf", "op_offload", "swa_full", "kv_unified")), ("samplers", C.c_void_p), ("n_samplers", C.c_size_t),
                ("ctx_other", C.c_void_p)]


class Lote(C.Structure):  # llama_batch
    _fields_ = [("n_tokens", C.c_int32), ("token", C.POINTER(C.c_int32)), ("embd", C.c_void_p), ("pos", C.POINTER(C.c_int32)), ("n_seq_id", C.POINTER(C.c_int32)),
                ("seq_id", C.POINTER(C.POINTER(C.c_int32))), ("logits", C.POINTER(C.c_int8))]


class Sitio(C.Structure):  # llama_model_tensor_buft_override
    _fields_ = [("pattern", C.c_char_p), ("buft", C.c_void_p)]


def biblioteca(carpeta: Path):
    """libllama con los tipos de lo que se usa. Las piezas de la tarjeta (libggml-cuda.so) se cargan solas desde la misma carpeta."""
    base = C.CDLL(str(carpeta / "libggml-base.so"), mode=C.RTLD_GLOBAL)
    g, l = C.CDLL(str(carpeta / "libggml.so"), mode=C.RTLD_GLOBAL), C.CDLL(str(carpeta / "libllama.so"), mode=C.RTLD_GLOBAL)
    g.ggml_backend_load_all_from_path.argtypes = [C.c_char_p]
    for f, vuelve, pide in (("llama_model_default_params", Modelo, []), ("llama_context_default_params", Contexto, []), ("llama_backend_init", None, []),
                            ("llama_model_load_from_file", C.c_void_p, [C.c_char_p, Modelo]), ("llama_init_from_model", C.c_void_p, [C.c_void_p, Contexto]),
                            ("llama_adapter_lora_init", C.c_void_p, [C.c_void_p, C.c_char_p]),
                            ("llama_set_adapters_lora", C.c_int32, [C.c_void_p, C.POINTER(C.c_void_p), C.c_size_t, C.POINTER(C.c_float)]), ("llama_get_memory", C.c_void_p, [C.c_void_p]),
                            ("llama_memory_seq_rm", C.c_bool, [C.c_void_p, C.c_int32, C.c_int32, C.c_int32]), ("llama_decode", C.c_int32, [C.c_void_p, Lote]),
                            ("llama_get_logits_ith", C.POINTER(C.c_float), [C.c_void_p, C.c_int32]), ("llama_model_get_vocab", C.c_void_p, [C.c_void_p]), ("llama_synchronize", None, [C.c_void_p]),
                            ("llama_vocab_n_tokens", C.c_int32, [C.c_void_p])):
        h = getattr(l, f)
        h.restype, h.argtypes = vuelve, pide
    l.ggml_backend_cpu_buffer_type = base.ggml_backend_cpu_buffer_type
    l.ggml_backend_cpu_buffer_type.restype, l.ggml_backend_cpu_buffer_type.argtypes = C.c_void_p, []
    m, c = l.llama_model_default_params(), l.llama_context_default_params()
    bien = (m.n_gpu_layers, m.split_mode, m.load_mode, m.lazy_mode, m.main_gpu, m.use_extra_bufts, m.vocab_only) == (-1, 1, -1, 1, 0, True, False) and (
        c.n_ctx, c.n_batch, c.n_ubatch, c.n_seq_max, c.n_outputs_max_per_seq, c.flash_attn_type, c.yarn_beta_slow, c.type_k, c.type_v, c.moe_cache_size, c.embeddings, c.offload_kqv, c.swa_full,
        c.kv_unified, c.n_samplers) == (512, 2048, 512, 1, 1, -1, -1.0, 1, 1, 0, False, True, True, False, 0)
    if not bien:
        print("este llama.cpp no es la versión que se esperaba", file=sys.stderr)
        raise SystemExit(OTRA_VERSION)
    g.ggml_backend_load_all_from_path(str(carpeta).encode())
    l.llama_backend_init()
    return l


class Motor:
    def __init__(self, q: dict):
        self.l = l = biblioteca(Path(os.environ["LLAMA_DIR"]))
        self.n, self.largo = q["ranuras"], q["largo"]
        m = l.llama_model_default_params()
        m.n_gpu_layers, m.load_mode = 999 if q.get("gpu", True) else 0, 1
        if q.get("cache_mib"):  # los especialistas, en la memoria del ordenador (fija: load_mode 0) y, en la tarjeta, los más usados (docs/moe-cache.md de llama.cpp)
            m.load_mode = q.get("abrir", 0)
            self.fuera = (Sitio * 2)(Sitio(rb"\.ffn_(up|down|gate|gate_up)_(ch|)exps", l.ggml_backend_cpu_buffer_type()), Sitio(None, None))
            m.tensor_buft_overrides = C.cast(self.fuera, C.c_void_p)
        if not (modelo := l.llama_model_load_from_file(q["gguf"].encode(), m)):
            raise SystemExit("no se puede abrir el modelo")
        c = l.llama_context_default_params()
        c.n_ctx, c.n_seq_max, c.n_batch, c.n_ubatch = self.n * self.largo, self.n, 2048, 512
        c.n_outputs_max = self.n  # solo hace falta sitio para una salida por respuesta: con las 512 de siempre se van 0,5 GB de tarjeta
        c.n_threads = c.n_threads_batch = q.get("hilos", 8)
        c.offload_kqv = c.op_offload = q.get("gpu", True)
        c.moe_cache_size, c.moe_cache_cpu_share = q.get("cache_mib", 0) << 20, q.get("cache_cpu", 0.0)
        if not (ctx := l.llama_init_from_model(modelo, c)):
            raise SystemExit("no cabe con tantas respuestas a la vez")
        if q.get("lora"):
            if not (a := l.llama_adapter_lora_init(modelo, q["lora"].encode())):
                raise SystemExit("no se puede abrir lo aprendido")
            if l.llama_set_adapters_lora(ctx, (C.c_void_p * 1)(a), 1, (C.c_float * 1)(1.0)):
                raise SystemExit("no se puede poner lo aprendido")
        self.ctx, self.mem, self.vocab = ctx, l.llama_get_memory(ctx), l.llama_vocab_n_tokens(l.llama_model_get_vocab(modelo))
        tope = 2048
        self.token, self.pos, self.uno, self.cual, self.sale = np.zeros(tope, np.int32), np.zeros(tope, np.int32), np.ones(tope, np.int32), np.zeros(tope, np.int32), np.zeros(tope, np.int8)
        p32 = C.POINTER(C.c_int32)
        base = self.cual.ctypes.data
        self.cuales = (p32 * tope)(*(C.cast(base + 4 * i, p32) for i in range(tope)))
        self.lote = Lote(0, self.token.ctypes.data_as(p32), None, self.pos.ctypes.data_as(p32), self.uno.ctypes.data_as(p32), self.cuales, self.sale.ctypes.data_as(C.POINTER(C.c_int8)))
        self.temp, self.corte, self.proh = q.get("temperatura", 1.0), math.log(q["min_p"]), np.array(sorted(q.get("prohibidas") or []), np.int64)
        self.fin, self.segundos = set(q["fin"]), [0.0, 0.0]  # mandar el trabajo a la tarjeta y esperarla

    def calcular(self, n: int) -> None:
        t = time.monotonic()
        self.lote.n_tokens = n
        if r := self.l.llama_decode(self.ctx, self.lote):
            raise SystemExit(f"el motor no ha podido con un lote de {n} fichas (código {r})")
        t1 = time.monotonic()
        self.l.llama_synchronize(self.ctx)
        self.segundos[0] += t1 - t
        self.segundos[1] += time.monotonic() - t1

    def elegir(self, i: int, u: float) -> int:
        """La ficha que sale en la posición i del último lote. u negativo: la más probable."""
        v = np.ctypeslib.as_array(self.l.llama_get_logits_ith(self.ctx, i), (self.vocab,))
        if len(self.proh):
            v[self.proh] = -np.inf
        if u < 0:
            return int(v.argmax())
        m = v.max()
        j = np.flatnonzero(v >= m + np.float32(self.corte * self.temp))
        if len(j) == 1:
            return int(j[0])
        s = np.exp((v[j] - m) / np.float32(self.temp)).astype(np.float64).cumsum()
        return int(j[min(len(j) - 1, int(np.searchsorted(s, u * s[-1], "left")))])


class Bucles:
    """Para cada respuesta en marcha y cada largo de 1 a 24, cuántas fichas seguidas son iguales a la de tantas antes. Lo mismo que `ruido.en_bucle`, sin volver a mirar atrás."""

    def __init__(self, n: int):
        self.ult, self.van = np.full((n, BLOQUE), -1, np.int64), np.zeros((n, BLOQUE), np.int32)
        b = np.arange(1, BLOQUE + 1)
        self.faltan = (VENTANA + b - 1) // b * b - b

    def nueva(self, k: int) -> None:
        self.ult[k], self.van[k] = -1, 0

    def pon(self, ks: np.ndarray, fs: np.ndarray) -> np.ndarray:
        """Cuáles acaban de cerrar un bucle."""
        v = np.where(self.ult[ks] == fs[:, None], self.van[ks] + 1, 0)
        self.van[ks] = v
        self.ult[ks, 1:] = self.ult[ks, :-1]
        self.ult[ks, 0] = fs
        return (v >= self.faltan).any(1)


def sorteos(semilla: int, n: int) -> np.ndarray:
    """Los de `aprender_pc.sorteos`, con la semilla ya en 32 bits."""
    g = np.random.MT19937()
    g._legacy_seeding(semilla)
    r = g.random_raw(2 * n).astype(np.float64)
    return np.minimum((r[::2] + r[1::2] * 2.0**32) / 2.0**64, 1 - 2.0**-53)


def escribir(m: Motor, peticiones: list[dict], decir) -> dict:
    """peticiones: {"x": fichas, "s": semilla de 32 bits o nada, "n": fichas como mucho}. Cada respuesta se dice en cuanto acaba.

    llama.cpp solo calcula juntas las respuestas de ranuras seguidas: 0, 1, 2… (`split_equal` en src/llama-batch.cpp). Con un hueco en medio, o en otro orden, hace una pasada por
    cada trozo, y todas cuestan casi lo mismo. Por eso van siempre por orden, y en los huecos se mete una ficha de relleno que no lee nadie.
    """
    pend, libres, bucles = deque(range(len(peticiones))), set(range(m.n)), Bucles(m.n)
    van, relleno, pasos, t0 = {}, [0] * m.n, 0, time.monotonic()  # van: {ranura: [petición, fichas, números del sorteo, largo del enunciado]}

    def pon(quien: list[tuple[int, int]]) -> None:
        """Elige la ficha siguiente de unas ranuras; (ranura, su sitio en el lote)."""
        ks, fs = [], []
        for k, i in quien:
            _, f, u, _ = van[k]
            t = m.elegir(i, u[len(f)] if u is not None else -1.0)
            if t in m.fin:
                acaba(k, {"x": "eog", "z": t})
                continue
            f.append(t)
            ks.append(k)
            fs.append(t)
        if ks:
            for k, b in zip(ks, bucles.pon(np.array(ks), np.array(fs)).tolist()):
                if b:
                    acaba(k, {"x": "bucle"})
                elif len(van[k][1]) >= peticiones[van[k][0]]["n"]:
                    acaba(k, {"x": "largo"})

    def acaba(k: int, como: dict) -> None:
        p, f, _, _ = van.pop(k)
        decir({"i": p, "f": f} | como)
        vaciar(k)
        libres.add(k)

    def vaciar(k: int) -> None:
        m.l.llama_memory_seq_rm(m.mem, k, -1, -1)
        relleno[k] = 0

    while pend or van:
        while pend and libres:  # enunciados nuevos, todos los que quepan en un lote
            n, quien = 0, []
            for k in sorted(libres):
                if not pend or n + (l := len(x := peticiones[pend[0]]["x"])) > len(m.token):
                    break
                if relleno[k]:
                    vaciar(k)
                p = pend.popleft()
                libres.discard(k)
                s = peticiones[p].get("s")
                van[k] = [p, [], None if s is None else sorteos(s, peticiones[p]["n"] + 1), l]
                bucles.nueva(k)
                m.token[n:n + l], m.pos[n:n + l], m.cual[n:n + l], m.sale[n:n + l] = x, np.arange(l), k, 0
                m.sale[n + l - 1] = 1
                n += l
                quien.append((k, n - 1))
            if not quien:
                raise SystemExit("hay un enunciado que no cabe en un lote")
            m.calcular(n)
            pon(quien)
        if van:
            quien = []
            for i, k in enumerate(range(min(van), max(van) + 1)):
                if k in van:
                    _, f, _, l = van[k]
                    m.token[i], m.pos[i], m.cual[i], m.sale[i] = f[-1], l + len(f) - 1, k, 1
                    quien.append((k, i))
                else:
                    if relleno[k] >= m.largo - 1:
                        vaciar(k)
                    m.token[i], m.pos[i], m.cual[i], m.sale[i] = 0, relleno[k], k, 0
                    relleno[k] += 1
            m.calcular(i + 1)
            pasos += 1
            pon(quien)
    return {"pasos": pasos, "segundos": round(time.monotonic() - t0, 2), "mandar": round(m.segundos[0], 2), "esperar": round(m.segundos[1], 2)}


def main() -> None:
    q, uno = json.load(sys.stdin), os.fdopen(os.dup(1), "w", encoding="utf-8")
    os.dup2(2, 1)  # lo que diga el motor va con los errores: por la salida, solo respuestas
    decir = lambda x: (uno.write(json.dumps(x) + "\n"), uno.flush())
    t = time.monotonic()
    m = Motor(q)
    decir({"abierto": round(time.monotonic() - t, 1)})
    decir({"fin": escribir(m, q["peticiones"], decir)})
    uno.close()
    sys.stderr.flush()
    os._exit(0)  # sin recoger: el sistema suelta la tarjeta antes que nadie


if __name__ == "__main__":
    main()
