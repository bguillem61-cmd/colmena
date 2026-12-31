"""Los especialistas de los modelos grandes (Qwen3.5 y 3.6 MoE): 256 por capa, y cada ficha usa ocho.

Sus pesos se quedan en la tarjeta como vienen, en 8 bits y con una escala por bloque de 128 × 128, y se abren a 16 justo cuando hacen falta:
abrir una capa entera cuesta un par de milésimas, y así un modelo de 36.000 millones cabe dos veces en 96 GB, una para escribir y otra para aprender.

Están congelados: al aprender solo hace falta la derivada respecto a lo que entra. Por eso la vuelta está escrita a mano. Guarda lo de en medio
(1.024 números por ficha y especialista) y vuelve a abrir los pesos, en vez de sujetarlos abiertos los de las 40 capas a la vez.

Las fichas se juntan por especialista, y los especialistas en tandas con un número parecido de fichas: unas pocas multiplicaciones grandes en
vez de 256 pequeñas.
"""

from __future__ import annotations

import torch
import torch.nn.functional as F

BLOQUE = 128  # de la escala, en las dos direcciones
MAYOR = 448.0  # el número más grande de float8_e4m3fn
EXACTO = False  # abrir los pesos pasando por float32: tres veces más lento


def abrir(w, escala, tipo=torch.bfloat16):
    """[n, filas, columnas] en 8 bits y su escala por bloque -> los mismos pesos en `tipo`."""
    if escala is None:
        return w.to(tipo)
    n, f, c = w.shape
    ef, ec = escala.shape[1:]
    # Los de 8 bits caben exactos en bf16, así que solo se redondea la escala (un 0,2 % como mucho, y a cada peso ya le han quitado hasta un 6 % al
    # comprimirlo). Pasando por float32 se mueve el triple de memoria, y era lo que más tardaba de toda la capa. primera_grande.py mide lo que cambia.
    en = torch.float32 if EXACTO else tipo
    x = w.to(en).view(n, ef, f // ef, ec, c // ec)
    return x.mul_(escala[:, :, None, :, None].to(en)).view(n, f, c).to(tipo)


def cerrar(w):
    """Lo contrario, para fabricar modelos de prueba: (pesos en 8 bits, escala por bloque)."""
    f, c = w.shape
    x = w.to(torch.float32).view(-(-f // BLOQUE), min(f, BLOQUE), -(-c // BLOQUE), min(c, BLOQUE))
    e = x.abs().amax((1, 3)).clamp(min=1e-10) / MAYOR
    return (x / e[:, None, :, None]).clamp(-MAYOR, MAYOR).view(f, c).to(torch.float8_e4m3fn), e


def como_en_8_bits(x):
    """Lo mismo que hace vLLM con lo que entra en una pieza de 8 bits: cada ficha, en grupos de 128 números, se redondea a 8 bits."""
    y = x.to(torch.float32).view(*x.shape[:-1], -1, BLOQUE)
    e = y.abs().amax(-1, keepdim=True).clamp(min=1e-10) * (1.0 / MAYOR)
    return ((y / e).clamp(-MAYOR, MAYOR).to(torch.float8_e4m3fn).to(torch.float32) * e).view_as(x).to(x.dtype)


class _Redondeo(torch.autograd.Function):
    """El redondeo de lo que entra, dejando pasar la derivada tal cual."""

    @staticmethod
    def forward(ctx, x):
        return como_en_8_bits(x)

    @staticmethod
    def backward(ctx, d):
        return d


REDONDEAR = True  # solo se quita para medir cuánto cambia


def redondear_entrada(modulo, entrada):
    """Gancho para las piezas normales que en el fichero vienen en 8 bits."""
    return (_Redondeo.apply(entrada[0]), *entrada[1:]) if REDONDEAR else entrada


def _tandas(idx, cuantos: int, juntos=64, parecido=0.6, filas=65536):
    """Reparte las elecciones [fichas, 8] en tandas: (especialistas [g], lugar [g, n] de cada elección en la lista aplanada, vale [g, n]).

    Una tanda lleva como mucho `filas` elecciones, contando el relleno: lo que ocupa de paso es eso por 2.048 números, y una muy grande no cabría."""
    e = idx.reshape(-1)
    cuenta = torch.bincount(e, minlength=cuantos)
    orden, desde = torch.argsort(e, stable=True), cuenta.cumsum(0) - cuenta
    quien = torch.argsort(cuenta, descending=True, stable=True)
    c, r, i = cuenta[quien].tolist(), [], 0
    while i < cuantos and c[i]:
        j = i + 1
        while j < cuantos and j - i < juntos and c[j] >= parecido * c[i] and c[j] and (j - i + 1) * c[i] <= filas:
            j += 1
        q = quien[i:j]
        n = torch.arange(c[i], device=e.device)[None]
        r.append((q, orden[(desde[q][:, None] + n).clamp(max=len(e) - 1)], n < cuenta[q][:, None]))
        i = j
    return r


class _Cuenta(torch.autograd.Function):
    """Suma, para cada ficha, de lo que dicen sus ocho especialistas por el peso que les da el selector.

    Lo que hace falta para la vuelta va todo por `save_for_backward`: así, al ahorrar memoria, PyTorch lo tira en la primera ida y lo vuelve a tener al
    recalcular. Colgado de `ctx` se quedaría en la memoria de la tarjeta para las 40 capas.
    """

    @staticmethod
    def forward(ctx, x, w, idx, m):
        aprende = ctx.needs_input_grad[0] or ctx.needs_input_grad[1]
        if aprende and m.recuerdo is not None:  # la capa se está volviendo a calcular: esto ya se hizo a la ida
            (sale, guardo, sujetos), m.recuerdo = m.recuerdo, None
            ctx.m, ctx.k, ctx.por = m, idx.shape[1], 6 if sujetos else 4
            ctx.save_for_backward(w, *guardo)
            return sale
        k, sale = idx.shape[1], torch.zeros(x.shape, dtype=torch.float32, device=x.device)
        entra, peso, guardo = como_en_8_bits(x) if m.imitar else x, w.reshape(-1), [w]
        for q, lugar, vale in _tandas(idx, m.n):
            ficha = lugar // k
            gu, do = m.abierto("gate_up", q, x.dtype), m.abierto("down", q, x.dtype)
            a = torch.bmm(entra[ficha], gu.transpose(1, 2))
            g, u = a.chunk(2, -1)
            h = F.silu(g) * u
            y = torch.bmm(como_en_8_bits(h) if m.imitar else h, do.transpose(1, 2))
            p = torch.where(vale, peso[lugar], peso.new_zeros(())).to(torch.float32)
            sale.index_add_(0, ficha.reshape(-1), (y.to(torch.float32) * p[..., None]).flatten(0, 1))
            if aprende:
                guardo += (q, lugar, vale, a, gu, do) if m.sujetar else (q, lugar, vale, a)
        ctx.m, ctx.k, ctx.por, sale = m, k, 6 if m.sujetar else 4, sale.to(x.dtype)
        ctx.save_for_backward(*guardo)
        if aprende and m.recordar:
            m.recuerdo = (sale, guardo[1:], m.sujetar)
        return sale

    @staticmethod
    def backward(ctx, d):
        (w, *ts), m, k, por = ctx.saved_tensors, ctx.m, ctx.k, ctx.por
        peso, dx, dw = w.reshape(-1), torch.zeros(d.shape, dtype=torch.float32, device=d.device), torch.zeros(w.numel(), dtype=torch.float32, device=d.device)
        for i in range(0, len(ts), por):
            q, lugar, vale, a, *pesos = ts[i:i + por]
            ficha, (g, u) = lugar // k, a.chunk(2, -1)
            gu, do = pesos or (m.abierto("gate_up", q, d.dtype), m.abierto("down", q, d.dtype))
            dh = torch.bmm(d[ficha], do).to(torch.float32)
            g, u = g.to(torch.float32), u.to(torch.float32)
            s = torch.sigmoid(g)
            dw.index_add_(0, lugar.reshape(-1), torch.where(vale, (dh * (s * g * u)).sum(-1), dh.new_zeros(())).reshape(-1))
            dh *= torch.where(vale, peso[lugar], peso.new_zeros(())).to(torch.float32)[..., None]
            da = torch.cat([dh * u * s * (1 + g * (1 - s)), dh * s * g], -1).to(d.dtype)
            y = torch.bmm(da, gu)
            dx.index_add_(0, ficha.reshape(-1), y.to(torch.float32).flatten(0, 1))
        return dx.to(d.dtype), dw.view_as(w).to(w.dtype), None, None


class Expertos(torch.nn.Module):
    """Ocupa el sitio de `mlp.experts` de Transformers: mismas entradas, misma salida."""

    # Al volver a calcular capa a capa (modelo.ahorrando_memoria), la vuelta de cada capa va justo detrás de su ida: vale la pena sujetar los pesos ya
    # abiertos ese momento, 1,6 GB, y no abrirlos otra vez. Guardándolo todo serían los de las 40 capas.
    sujetar = False
    # Con «recordar», al volver a calcular la capa no se repite lo de los especialistas, que es casi toda la cuenta: se guarda a la ida, unos 20 kB por
    # ficha y capa. Cada ida con derivada tiene que llevar detrás su vuelta; si algo la corta, hay que olvidar (modelo.py).
    recordar, recuerdo = False, None

    def __init__(self, gate_up, gate_up_escala, down, down_escala, imitar=False):
        super().__init__()
        # Guardados como bytes sueltos: escoger filas de números de 8 bits con coma no está hecho para todas las tarjetas, y de bytes sí.
        self.gate_up, self.down = (w.view(torch.uint8) if w.dtype == torch.float8_e4m3fn else w for w in (gate_up, down))
        self.gate_up_escala, self.down_escala, self.imitar, self.n = gate_up_escala, down_escala, imitar, gate_up.shape[0]

    def abierto(self, cual: str, q, tipo):
        """Los pesos de unos cuantos especialistas, listos para multiplicar."""
        w, e = getattr(self, cual)[q], getattr(self, cual + "_escala")
        return abrir(w.view(torch.float8_e4m3fn) if w.dtype == torch.uint8 else w, None if e is None else e[q], tipo)

    def forward(self, hidden_states, top_k_index, top_k_weights):
        return _Cuenta.apply(hidden_states, top_k_weights, top_k_index, self)
