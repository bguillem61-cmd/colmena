"""Las cuentas de la atención lineal con puertas (Qwen3.5), escritas para que salgan siempre iguales y sin copias de más.

Transformers trae las fórmulas sencillas, que dan el mismo resultado pero tienen tres problemas para este trabajo:
- la suma acumulada no es repetible bit a bit en una tarjeta gráfica, y PyTorch se niega a hacerla si se pide que lo sea;
- invierte una matriz triangular con un bucle de 63 vueltas, que son la mitad de las órdenes que se le mandan a la tarjeta;
- al escribir, cada ficha copia unas doce veces la memoria de la respuesta, que en Qwen3.5-4B ocupa 50 MB.

`poner(modulo)` cambia esas cuatro funciones en el módulo de Transformers. `pruebas/test_lineal.py` las compara con las suyas.

`acelerar(escritor)` va un poco más allá, solo para escribir: la memoria se lee en cada ficha, pero se cambia de ocho en ocho.
Mover esos 50 MB por respuesta es lo que más tarda en una tarjeta, y así se mueven unas tres veces menos.
"""

from __future__ import annotations

import torch
import torch.nn.functional as F


def _unidad(x):
    return x * torch.rsqrt((x * x).sum(-1, keepdim=True) + 1e-6)


def _parejas(query, key, value):
    """Cada cabeza de claves sirve a varias seguidas de valores (16 y 32 en el modelo grande). Transformers las repetía antes de llamar aquí; desde la 5.2x, no."""
    n = value.shape[2] // key.shape[2]
    return (query.repeat_interleave(n, 2), key.repeat_interleave(n, 2)) if n > 1 else (query, key)


def regla_frase(query, key, value, g, beta, chunk_size=64, initial_state=None, output_final_state=False, use_qk_l2norm_in_kernel=False, **_):
    """Una frase entera, por trozos de 64 fichas. query, key, value: [filas, fichas, cabezas, dim]; g, beta: [filas, fichas, cabezas]."""
    tipo, n, c = query.dtype, query.shape[1], min(chunk_size, query.shape[1])  # una frase más corta que un trozo no se rellena: en las pruebas, con la IA diminuta, es la mitad del tiempo
    query, key = _parejas(query, key, value)
    if use_qk_l2norm_in_kernel:
        query, key = _unidad(query.to(torch.float32)), _unidad(key.to(torch.float32))
    q, k, v, beta, g = (x.transpose(1, 2).contiguous().to(torch.float32) for x in (query, key, value, beta, g))
    falta = -n % c
    trozos = lambda x: F.pad(x, (0, 0, 0, falta)).reshape(x.shape[0], x.shape[1], -1, c, x.shape[-1])
    q, k, v, beta, g = trozos(q * q.shape[-1] ** -0.5), trozos(k), trozos(v), trozos(beta[..., None]), trozos(g[..., None])
    baja = torch.ones(c, c, device=q.device).tril()
    g = baja @ g  # suma acumulada dentro del trozo
    decae = torch.exp((g - g.transpose(-1, -2)) * baja) * baja
    kb = k * beta
    sistema = (kb @ k.transpose(-1, -2)) * decae * baja.tril(-1) + torch.eye(c, device=q.device)
    lados = torch.linalg.solve_triangular(sistema, torch.cat([v * beta, kb * g.exp()], -1), upper=False, unitriangular=True)
    vn, kd = lados.split([v.shape[-1], k.shape[-1]], -1)
    estado = torch.zeros(q.shape[0], q.shape[1], k.shape[-1], v.shape[-1], device=q.device) if initial_state is None else initial_state.to(torch.float32)
    sale = []
    for i in range(q.shape[2]):
        gi, fin = g[:, :, i], g[:, :, i, -1:]
        nuevo = vn[:, :, i] - kd[:, :, i] @ estado
        sale.append((q[:, :, i] * gi.exp()) @ estado + ((q[:, :, i] @ k[:, :, i].transpose(-1, -2)) * decae[:, :, i]) @ nuevo)
        estado = estado * fin.exp() + (k[:, :, i] * (fin - gi).exp()).transpose(-1, -2) @ nuevo
    r = torch.stack(sale, 2).flatten(2, 3)[:, :, :n].transpose(1, 2).contiguous().to(tipo)
    return r, estado if output_final_state else None


def regla_ficha(query, key, value, g, beta, initial_state, output_final_state=True, use_qk_l2norm_in_kernel=False, **_):
    """Una sola ficha. Lee la memoria una vez y la cambia en su sitio: `initial_state` queda ya puesta al día."""
    if query.shape[1] != 1 or initial_state.dtype != torch.float32:
        raise ValueError("esta cuenta es para una ficha y con la memoria en float32")
    tipo, (query, key) = query.dtype, _parejas(query, key, value)
    if use_qk_l2norm_in_kernel:
        query, key = _unidad(query.to(torch.float32)), _unidad(key.to(torch.float32))
    q, k, v = (x[:, 0].flatten(0, 1).to(torch.float32) for x in (query, key, value))  # [filas x cabezas, dim]
    q, b, decae = q * q.shape[-1] ** -0.5, beta[:, 0].flatten()[:, None].to(torch.float32), g[:, 0].flatten()[:, None].to(torch.float32).exp()
    estado = initial_state.flatten(0, 1)
    leido = torch.bmm(torch.stack([k, q], 1), estado) * decae[..., None]
    cambio = (v - leido[:, 0]) * b
    sale = leido[:, 1] + (k * q).sum(-1, keepdim=True) * cambio
    estado.mul_(decae[..., None]).addcmul_(k[..., None], cambio[:, None])
    return sale.reshape(query.shape[0], 1, -1, v.shape[-1]).to(tipo), initial_state if output_final_state else None


OCHO = 8  # cambios que se juntan antes de tocar la memoria


class _Pendiente:
    """Lo que le falta a una memoria M: la de verdad es  escala · M + claves' · cambios."""

    def __init__(self, estado, dk: int, dv: int):
        n = estado.shape[0] * estado.shape[1]
        self.n, self.escala = 0, torch.ones(n, 1, 1, device=estado.device)
        self.claves, self.cambios = torch.zeros(n, OCHO, dk, device=estado.device), torch.zeros(n, OCHO, dv, device=estado.device)


def _asentar(estado) -> None:
    p = getattr(estado, "pendiente", None)
    if p and p.n:
        estado.flatten(0, 1).mul_(p.escala).baddbmm_(p.claves.transpose(1, 2), p.cambios)
        p.n = 0
        p.escala.fill_(1.0)
        p.claves.zero_()
        p.cambios.zero_()


def asentar(cache) -> None:
    """Pone al día las memorias. Hay que llamarla antes de que nadie cambie, copie o lea filas de ellas."""
    for c in cache.layers:
        for e in (getattr(c, "recurrent_states", None) or {}).values():
            if e is not None:
                _asentar(e)


def regla_ficha_a_ochos(query, key, value, g, beta, initial_state, output_final_state=True, use_qk_l2norm_in_kernel=False, **_):
    """Como `regla_ficha`, pero solo escribe en la memoria una vez de cada ocho."""
    if query.shape[1] != 1 or initial_state.dtype != torch.float32:
        raise ValueError("esta cuenta es para una ficha y con la memoria en float32")
    tipo, (query, key) = query.dtype, _parejas(query, key, value)
    if use_qk_l2norm_in_kernel:
        query, key = _unidad(query.to(torch.float32)), _unidad(key.to(torch.float32))
    q, k, v = (x[:, 0].flatten(0, 1).to(torch.float32) for x in (query, key, value))
    q, b, decae = q * q.shape[-1] ** -0.5, beta[:, 0].flatten()[:, None].to(torch.float32), g[:, 0].flatten()[:, None, None].to(torch.float32).exp()
    p = getattr(initial_state, "pendiente", None)
    if p is None:
        p = initial_state.pendiente = _Pendiente(initial_state, k.shape[-1], v.shape[-1])
    p.escala.mul_(decae)
    p.cambios.mul_(decae)
    dos = torch.stack([k, q], 1)
    leido = torch.baddbmm(torch.bmm(dos, initial_state.flatten(0, 1)) * p.escala, torch.bmm(dos, p.claves.transpose(1, 2)), p.cambios)
    cambio = (v - leido[:, 0]) * b
    sale = leido[:, 1] + (k * q).sum(-1, keepdim=True) * cambio
    p.claves[:, p.n], p.cambios[:, p.n] = k, cambio
    p.n += 1
    if p.n == OCHO:
        _asentar(initial_state)
    return sale.reshape(query.shape[0], 1, -1, v.shape[-1]).to(tipo), initial_state if output_final_state else None


def acelerar(escritor) -> None:
    """Para un `abierto.escribir.Escritor`: desde ahora, en este proceso, se escribe con `regla_ficha_a_ochos`."""
    from transformers import cache_utils as cu
    from transformers.models.qwen3_5 import modeling_qwen3_5 as mq

    if type(escritor.m).__module__ != mq.__name__:
        return
    mq.torch_recurrent_gated_delta_rule = regla_ficha_a_ochos
    c = escritor.m.config
    de_mas = 4 * OCHO * c.linear_num_value_heads * (c.linear_key_head_dim + c.linear_value_head_dim) * sum(t == "linear_attention" for t in c.layer_types)
    escritor.fila = (escritor.fila[0] + de_mas, escritor.fila[1])  # para que cuente bien cuántas respuestas caben
    meter, clase = escritor._meter, cu.LinearAttentionCacheLayerMixin

    def con_asentar(cache, *a):
        asentar(cache)
        return meter(cache, *a)

    escritor._meter = con_asentar
    if not hasattr(clase, "_reordenar"):
        clase._reordenar = clase.reorder_cache

        def reorder_cache(self, orden):
            for e in self.recurrent_states.values():
                if e is not None:
                    _asentar(e)
            return clase._reordenar(self, orden)
        clase.reorder_cache = reorder_cache


def conv_frase(hidden_states, weight, bias=None, activation=None, **_):
    """Cada canal mezcla sus últimas fichas (4). [filas, canales, fichas] y [canales, 4]."""
    if bias is not None or activation != "silu":
        raise ValueError("no esperaba sesgo ni otra activación")
    n, largo = weight.shape[-1], hidden_states.shape[-1]
    x = F.pad(hidden_states.to(weight.dtype), (n - 1, 0))
    return F.silu(sum(x[..., j:j + largo] * weight[:, j:j + 1] for j in range(n))).to(hidden_states.dtype)


def _conv_entera(x, w):
    """Lo mismo que `conv_frase`, escrito para que PyTorch lo junte todo en un solo núcleo, de ida y de vuelta."""
    y = F.pad(x.to(torch.float32), (3, 0))
    return F.silu(y[..., :-3] * w[:, :1] + y[..., 1:-2] * w[:, 1:2] + y[..., 2:-1] * w[:, 2:3] + y[..., 3:] * w[:, 3:4]).to(x.dtype)


_compilada = None


def conv_compilada(hidden_states, weight, bias=None, activation=None, **_):
    """En una tarjeta, `conv_frase` pasa los mismos 400 MB doce veces por la memoria. Compilada, 3,1 milésimas en vez de 16,9 por cada 11.200 fichas, ida
    y vuelta, y difiere en el último bit (medido el 30-12-2026 en una RTX PRO 6000). Si no se puede compilar, se hace como siempre y se dice."""
    global _compilada
    if bias is not None or activation != "silu" or weight.shape[-1] != 4 or _compilada is False:
        return conv_frase(hidden_states, weight, bias, activation)
    try:
        if _compilada is None:
            _compilada = torch.compile(_conv_entera, dynamic=True)
        return _compilada(hidden_states, weight)
    except torch.OutOfMemoryError:
        raise
    except Exception as e:  # noqa: BLE001 (es solo una forma más rápida de hacer lo mismo)
        print(f"GRANDE: la mezcla de fichas, sin compilar ({type(e).__name__}: {str(e)[:120]})", flush=True)
        _compilada = False
        return conv_frase(hidden_states, weight, bias, activation)


def conv_ficha(hidden_states, conv_state, weight, bias=None, activation=None):
    if bias is not None or activation != "silu":
        raise ValueError("no esperaba sesgo ni otra activación")
    conv_state.copy_(torch.cat([conv_state[..., 1:], hidden_states], -1))
    return F.silu((conv_state.to(weight.dtype) * weight).sum(-1, keepdim=True)).to(hidden_states.dtype)


CAMBIOS = {"torch_chunk_gated_delta_rule": regla_frase, "torch_recurrent_gated_delta_rule": regla_ficha,
           "causal_conv1d_fn": conv_frase, "causal_conv1d_update": conv_ficha}


def regla_fla(query, key, value, g, beta, chunk_size=64, initial_state=None, output_final_state=False, use_qk_l2norm_in_kernel=False, **_):
    """La misma cuenta con flash-linear-attention (MIT), que trae núcleos propios para tarjetas: 5,5 milésimas en vez de 63,5 por cada 5.600 fichas, ida y vuelta,
    en una RTX PRO 6000. La salida y las cinco derivadas coinciden con las de `regla_frase` con un coseno de 0,99999 (medido el 30-12-2026)."""
    from fla.ops.gated_delta_rule import chunk_gated_delta_rule

    return chunk_gated_delta_rule(query, key, value, g, beta, initial_state=initial_state, output_final_state=output_final_state,
                                  use_qk_l2norm_in_kernel=use_qk_l2norm_in_kernel)


def hay_fla() -> bool:
    import importlib.util

    return torch.cuda.is_available() and importlib.util.find_spec("fla") is not None


def poner(modulo) -> None:
    """Cambia las cuatro funciones si el módulo de Transformers las tiene; si le faltan solo algunas, avisa."""
    tiene = [n for n in CAMBIOS if hasattr(modulo, n)]
    if tiene and len(tiene) != len(CAMBIOS):
        raise ValueError(f"esta versión de Transformers ha cambiado la atención lineal: solo encuentro {tiene}")
    for n in tiene:
        setattr(modulo, n, CAMBIOS[n])
