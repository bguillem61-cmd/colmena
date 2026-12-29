"""Las cuentas de la atención lineal con puertas (Qwen3.5), escritas para que salgan siempre iguales y sin copias de más.

Transformers trae las fórmulas sencillas, que dan el mismo resultado pero tienen tres problemas para este trabajo:
- la suma acumulada no es repetible bit a bit en una tarjeta gráfica, y PyTorch se niega a hacerla si se pide que lo sea;
- invierte una matriz triangular con un bucle de 63 vueltas, que son la mitad de las órdenes que se le mandan a la tarjeta;
- al escribir, cada ficha copia unas doce veces la memoria de la respuesta, que en Qwen3.5-4B ocupa 50 MB.

`poner(modulo)` cambia esas cuatro funciones en el módulo de Transformers. `pruebas/test_lineal.py` las compara con las suyas.
"""

from __future__ import annotations

import torch
import torch.nn.functional as F


def _unidad(x):
    return x * torch.rsqrt((x * x).sum(-1, keepdim=True) + 1e-6)


def regla_frase(query, key, value, g, beta, chunk_size=64, initial_state=None, output_final_state=False, use_qk_l2norm_in_kernel=False, **_):
    """Una frase entera, por trozos de 64 fichas. query, key, value: [filas, fichas, cabezas, dim]; g, beta: [filas, fichas, cabezas]."""
    tipo, n, c = query.dtype, query.shape[1], chunk_size
    if use_qk_l2norm_in_kernel:
        query, key = _unidad(query), _unidad(key)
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
    if use_qk_l2norm_in_kernel:
        query, key = _unidad(query), _unidad(key)
    q, k, v = (x[:, 0].flatten(0, 1).to(torch.float32) for x in (query, key, value))  # [filas x cabezas, dim]
    q, b, decae = q * q.shape[-1] ** -0.5, beta[:, 0].flatten()[:, None].to(torch.float32), g[:, 0].flatten()[:, None].to(torch.float32).exp()
    estado = initial_state.flatten(0, 1)
    leido = torch.bmm(torch.stack([k, q], 1), estado) * decae[..., None]
    cambio = (v - leido[:, 0]) * b
    sale = leido[:, 1] + (k * q).sum(-1, keepdim=True) * cambio
    estado.mul_(decae[..., None]).addcmul_(k[..., None], cambio[:, None])
    return sale.reshape(query.shape[0], 1, -1, v.shape[-1]).to(query.dtype), initial_state if output_final_state else None


def conv_frase(hidden_states, weight, bias=None, activation=None, **_):
    """Cada canal mezcla sus últimas fichas (4). [filas, canales, fichas] y [canales, 4]."""
    if bias is not None or activation != "silu":
        raise ValueError("no esperaba sesgo ni otra activación")
    n, largo = weight.shape[-1], hidden_states.shape[-1]
    x = F.pad(hidden_states.to(weight.dtype), (n - 1, 0))
    return F.silu(sum(x[..., j:j + largo] * weight[:, j:j + 1] for j in range(n))).to(hidden_states.dtype)


def conv_ficha(hidden_states, conv_state, weight, bias=None, activation=None):
    if bias is not None or activation != "silu":
        raise ValueError("no esperaba sesgo ni otra activación")
    conv_state.copy_(torch.cat([conv_state[..., 1:], hidden_states], -1))
    return F.silu((conv_state.to(weight.dtype) * weight).sum(-1, keepdim=True)).to(hidden_states.dtype)


CAMBIOS = {"torch_chunk_gated_delta_rule": regla_frase, "torch_recurrent_gated_delta_rule": regla_ficha,
           "causal_conv1d_fn": conv_frase, "causal_conv1d_update": conv_ficha}


def poner(modulo) -> None:
    """Cambia las cuatro funciones si el módulo de Transformers las tiene; si le faltan solo algunas, avisa."""
    tiene = [n for n in CAMBIOS if hasattr(modulo, n)]
    if tiene and len(tiene) != len(CAMBIOS):
        raise ValueError(f"esta versión de Transformers ha cambiado la atención lineal: solo encuentro {tiene}")
    for n in tiene:
        setattr(modulo, n, CAMBIOS[n])
