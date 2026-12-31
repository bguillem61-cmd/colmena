"""Escribe muchas respuestas a la vez sin dejar huecos en la tarjeta.

Sale lo mismo que con `entrenar.intentos_gpu.generar_lote` (mismo ruido público por ficha; hay una prueba), pero:
- cuando una respuesta termina, otra ocupa su fila: casi la mitad de las respuestas llega al tope de fichas y las demás
  acaban mucho antes, así que sin esto un tercio del trabajo de la tarjeta se tira;
- la ficha siguiente se manda a la tarjeta antes de leer la anterior: Python trabaja mientras la tarjeta calcula;
- las cabezas que comparten claves se calculan juntas, sin copiar las claves cuatro veces en cada ficha;
- cada fila puede llevar su propia variación del modelo: un vector que se suma a la salida de cada capa;
- las filas que caben se calculan en cada lote, y si aun así falta memoria se baja el número y se sigue.
"""

from __future__ import annotations

import dataclasses
import gc
import math
import time
from collections import deque
from typing import NamedTuple

import torch
import torch.nn.functional as F

from entrenar import modelo as mo
from entrenar import ruido as ru
from entrenar.intentos_gpu import generar_lote

LECTURA = 4096  # fichas de enunciado por cálculo: leer ocupa unos 0,2 MB por ficha mientras dura


class Peticion(NamedTuple):
    entrada: list  # fichas del enunciado
    semilla: int
    var: int = 0  # qué fila de `vectores` la escribe
    azar: bool = True  # falso: siempre la ficha más probable
    tanda: int = 0  # las tandas empiezan en orden; dentro de una, primero las cortas
    tope: int = 0  # fichas como mucho; 0 = las del escritor


def atencion(modulo, q, k, v, mascara, dropout=0.0, scaling=None, **kw):
    """Al escribir ficha a ficha: varias consultas sobre las mismas claves en vez de una copia de las claves por consulta."""
    from transformers.integrations.sdpa_attention import sdpa_attention_forward

    if q.shape[2] != 1 or k.shape[1] == q.shape[1]:
        return sdpa_attention_forward(modulo, q, k, v, mascara, dropout=dropout, scaling=scaling, **kw)
    f, _, _, d = q.shape
    return F.scaled_dot_product_attention(q.reshape(f, k.shape[1], -1, d), k, v, attn_mask=mascara, scale=scaling).reshape(f, 1, -1, d), None


def elegir(L, mu: ru.Muestreo, sem, pos, azar=None):
    """La misma elección que `ruido.elegir` sin esperar a la tarjeta. Solo cambiaría con más de 64 fichas por encima del corte.

    azar: por fila, si se sortea o se coge la más probable.
    """
    v, i = torch.topk(L, min(mu.k, L.shape[-1]), dim=-1)
    z = v.to(torch.float64) / mu.temp
    dentro = (z >= z[:, :1] + mu.ln_corte) & torch.isfinite(z)
    if mu.t_mil:
        g = ru.g_semilla(sem[:, None], pos[:, None], i)
        z = z + (g if azar is None else torch.where(azar[:, None], g, torch.zeros_like(g)))
    z = torch.where(dentro, z, torch.full_like(z, -math.inf))
    r = torch.where(dentro & (z == z.max(-1, keepdim=True).values), i, torch.full_like(i, 1 << 40)).min(-1).values
    return torch.where(r == 1 << 40, torch.full_like(r, -1), r)


def en_bucle(f: list) -> bool:
    """Igual que `ruido.en_bucle`. Hasta el 31 de diciembre de 2026 miraba antes si la última ficha se repetía 48 más atrás, y se le escapaban los bucles de bloques que no dividen a 48 (de 5, de 7…)."""
    return len(f) >= ru.VENTANA_BUCLE and ru.en_bucle(f)


class Escritor:
    """m: modelo (con o sin añadido). filas: tope de respuestas a la vez; 0 = las que quepan. `leidas` y `escritas` cuentan fichas."""

    def __init__(self, m, man: dict, filas=0, max_fichas=384):
        from transformers import DynamicCache
        from transformers.cache_utils import DynamicLayer, LinearAttentionLayer
        from transformers.masking_utils import AttentionMaskInterface, sdpa_mask
        from transformers.modeling_utils import AttentionInterface

        self.m, self.man, self.max_fichas = mo.sin_envoltorio(m), man, max_fichas
        self.d = self.m.lm_head.weight.device
        self.sal, self.mu, self.fin = mo.Salida(self.m), ru.Muestreo.de_manifiesto(man), set(man["fin"])
        self.proh = torch.tensor(sorted(man.get("prohibidas") or []), dtype=torch.int64, device=self.d)
        self.leidas = self.escritas = 0
        self.vectores = None  # [variaciones, capas - 1, ancho]: a la primera capa el motor no le suma nada
        self._suma = None  # el de cada fila del cálculo en marcha
        # Con otras memorias (la ventana corta de Gemma) no se cambian filas a medias: se escribe por lotes, como siempre.
        self._kv = DynamicLayer
        self.rapido = all(type(c) in (DynamicLayer, LinearAttentionLayer) for c in DynamicCache(config=self.m.config).layers)
        self.tope, self.fila = filas or 256, (0, 0)
        if self.rapido:
            AttentionInterface.register("agrupada", atencion)
            AttentionMaskInterface.register("agrupada", sdpa_mask)
            self.m.config._attn_implementation = "agrupada"
            for n, capa in enumerate(self.m.model.layers[1:]):
                capa.register_forward_hook(lambda _m, _x, y, n=n: y if self._suma is None else y + self._suma[:, n, None])
            self.fila = self._medir_fila()

    @torch.inference_mode()
    def _medir_fila(self) -> tuple[int, int]:
        """Lo que ocupa la memoria de una respuesta: (bytes fijos, bytes por ficha)."""
        fijo = por_ficha = 0
        for x in self._leer([[self.man["fin"][0]] * 8], None)[0].layers:
            if type(x) is self._kv:
                por_ficha += 2 * x.keys.numel() * x.keys.element_size() // 8
            else:
                fijo += sum(t.numel() * t.element_size() for t in (*x.conv_states.values(), *x.recurrent_states.values()))
        self.leidas = 0
        return fijo, por_ficha

    def caben(self, largo: int) -> int:
        """Filas que caben con conversaciones de hasta `largo` fichas en total, contando dos copias de sus logits."""
        if self.d.type != "cuda":
            return self.tope
        una = self.fila[0] + self.fila[1] * largo + 8 * self.sal.pesos.shape[0]
        libre = torch.cuda.mem_get_info(self.d)[0] + torch.cuda.memory_reserved(self.d) - torch.cuda.memory_allocated(self.d)
        # Aparte, 1,6 GB: leer enunciados y rehacer una capa mientras existe la vieja.
        return max(4, min(self.tope, int((libre - (3 << 29)) / una)))

    @torch.inference_mode()
    def medir_capas(self, entradas: list[list[int]]):
        """Tamaño normal de un número a la salida de cada capa: mediana, entre las fichas, de su raíz cuadrática media."""
        r = [[] for _ in self.m.model.layers[1:]]
        ganchos = [c.register_forward_hook(lambda _m, _x, y, n=n: r[n].append(y[0, 1:].float().pow(2).mean(-1).sqrt()) and None)
                   for n, c in enumerate(self.m.model.layers[1:])]
        for x in entradas:
            self._leer([x], None)
        for g in ganchos:
            g.remove()
        return torch.stack([torch.cat(x).median() for x in r])

    @torch.inference_mode()
    def elegir_una(self, entradas: list[list[int]], opciones: list[list[int]], al_acabar) -> None:
        """Para cada enunciado, la más probable de unas pocas fichas como primera de la respuesta. al_acabar(i, lugar en opciones[i])."""
        pend = deque(sorted(range(len(entradas)), key=lambda i: len(entradas[i])))
        while pend:
            g = [pend.popleft()]
            while pend and (len(g) + 1) * len(entradas[pend[0]]) <= LECTURA:
                g.append(pend.popleft())
            L = self.sal(self._leer([entradas[i] for i in g], None if self.vectores is None else torch.zeros(len(g), dtype=torch.int64, device=self.d))[1])
            for i, l in zip(g, L):
                al_acabar(i, int(l[opciones[i]].argmax()))
        self._suma = None

    # --- Piezas de la memoria ---

    def _leer(self, entradas: list[list[int]], var):
        """Lee unos enunciados. Devuelve su memoria y lo que calcula la última capa en su última ficha."""
        from transformers import DynamicCache

        largo = max(map(len, entradas))
        ids = torch.tensor([[0] * (largo - len(x)) + x for x in entradas], device=self.d)
        masc = torch.tensor([[0] * (largo - len(x)) + [1] * len(x) for x in entradas], device=self.d)
        pos = torch.tensor([[0] * (largo - len(x)) + list(range(len(x))) for x in entradas], device=self.d)
        cache = DynamicCache(config=self.m.config)
        self._suma = None if var is None else self.vectores[var]
        h = mo.oculto(self.m, ids, attention_mask=masc, position_ids=pos, past_key_values=cache, use_cache=True).last_hidden_state
        self.leidas += sum(map(len, entradas))
        return cache, h[:, -1]

    def _meter(self, cache, nueva, donde, de, falta_v: int, falta_n: int):
        """Pone en las filas `donde` de la memoria las filas `de` de la nueva. Lo que falta por la izquierda va tapado."""
        for a, b in zip(cache.layers, nueva.layers):
            if type(a) is self._kv:
                for n in ("keys", "values"):
                    x, y = getattr(a, n), getattr(b, n)
                    x = F.pad(x, (0, 0, falta_v, 0)) if falta_v else x
                    y = F.pad(y, (0, 0, falta_n, 0)) if falta_n else y
                    setattr(a, n, x.index_copy_(0, donde, y[de]))
                    setattr(b, n, None)
            else:
                for x, y in ((a.conv_states, b.conv_states), (a.recurrent_states, b.recurrent_states)):
                    for i in x:
                        x[i].index_copy_(0, donde, y[i][de])
                        y[i] = None

    def _vacia(self, nueva, filas: int):
        """Memoria de `filas` filas sin nada, con la forma de otra ya usada."""
        from transformers import DynamicCache

        c = DynamicCache(config=self.m.config)
        for a, b in zip(c.layers, nueva.layers):
            if type(a) is self._kv:
                a.lazy_initialization(b.keys, b.values)
                a.keys, a.values = (t.new_zeros(filas, *t.shape[1:]) for t in (b.keys, b.values))
            else:
                a.device, a.dtype, a.conv_kernel_size = b.device, b.dtype, dict(b.conv_kernel_size)
                a.has_previous_state, a.is_conv_states_initialized = dict(b.has_previous_state), dict(b.is_conv_states_initialized)
                a.is_recurrent_states_initialized = dict(b.is_recurrent_states_initialized)
                a.conv_states = {i: t.new_zeros(filas, *t.shape[1:]) for i, t in b.conv_states.items()}
                a.recurrent_states = {i: t.new_zeros(filas, *t.shape[1:]) for i, t in b.recurrent_states.items()}
        return c

    # --- Escribir ---

    def escribir(self, peticiones: list[Peticion], hasta=math.inf, al_acabar=None, mas=None) -> list[dict]:
        """Una respuesta {"f": fichas, "x": final} por petición. Las que no han terminado en `hasta` (reloj monotónico) llevan "x" vacío.

        al_acabar(i, respuesta) se llama en cuanto termina cada una. mas() se llama cuando quedan huecos y nada que poner:
        devuelve más peticiones, una lista vacía si por ahora no hay, o None si ya no habrá más.
        """
        pet, r, pend = list(peticiones), [], deque()
        self._apuntar(pet, r, pend, 0)
        if not self.rapido:
            self._por_lotes(pet, pend, r, hasta, al_acabar, mas)
            return r
        filas, vivas = self.caben(max((len(p.entrada) + (p.tope or self.max_fichas) for p in pet), default=0)), []
        while True:
            try:
                self._escribir(pet, pend, vivas, filas, r, hasta, al_acabar, mas)
                break
            except torch.OutOfMemoryError:
                if filas <= 4:
                    raise
                filas = self.tope = max(4, filas * 3 // 4)
            # Fuera del «except»: hasta aquí el error sujeta la memoria del intento. Las que estaban a medias empiezan de nuevo.
            print(f"no cabe en la memoria: sigo con {filas} respuestas a la vez", flush=True)
            for i in reversed([i for i in vivas if i >= 0]):
                r[i]["f"] = []
                pend.appendleft(i)
            vivas, self._suma = [], None
            gc.collect()
            torch.cuda.empty_cache()
        self._suma = None
        return r

    @staticmethod
    def _apuntar(pet, r, pend, desde: int) -> None:
        """Juntar largos parecidos ahorra relleno, y las que comparten enunciado se leen una sola vez. Las semillas no cambian."""
        r += [{"f": [], "x": ""} for _ in pet[desde:]]
        pend.extend(sorted(range(desde, len(pet)), key=lambda i: (pet[i].tanda, len(pet[i].entrada), pet[i].entrada, pet[i].var)))

    @torch.inference_mode()
    def _escribir(self, pet, pend, vivas, filas, r, hasta, al_acabar, mas) -> None:
        d, n = self.d, filas if mas else min(filas, len(pend))
        cache = h = masc = N = sem = var = azar = None
        vivas += [-1] * n  # a qué petición corresponde cada fila; -1 = hueco
        largos = [0] * n  # fichas que lleva cada fila
        while True:
            huecos = [k for k, i in enumerate(vivas) if i < 0]
            toca = cache is None or len(huecos) >= max(1, len(vivas) // 8)
            if toca and not pend and mas:
                nuevas = mas()
                if nuevas is None:
                    mas = None
                else:
                    pet += nuevas
                    self._apuntar(pet, r, pend, len(pet) - len(nuevas))
            cambia = False
            if toca and pend:
                cambia = True
                while huecos and pend:
                    # Un cálculo de lectura: enunciados distintos, hasta LECTURA fichas contando el relleno.
                    unicos, tocan = [], []
                    while pend and len(tocan) < len(huecos):
                        p = pet[pend[0]]
                        if not unicos or (unicos[-1].entrada, unicos[-1].var) != (p.entrada, p.var):
                            if unicos and (len(unicos) + 1) * max(len(p.entrada), len(unicos[-1].entrada)) > LECTURA:
                                break
                            unicos.append(p)
                        tocan.append((pend.popleft(), len(unicos) - 1))
                    en_l, huecos = huecos[:len(tocan)], huecos[len(tocan):]
                    ps = [pet[i] for i, _ in tocan]
                    for k, (i, _) in zip(en_l, tocan):  # antes de calcular: si falta memoria, se sabe cuáles rehacer
                        vivas[k], largos[k] = i, len(pet[i].entrada)
                    nueva, hn = self._leer([p.entrada for p in unicos], None if self.vectores is None else torch.tensor([p.var for p in unicos], device=d))
                    P, donde, de = max(len(p.entrada) for p in unicos), torch.tensor(en_l, device=d), torch.tensor([u for _, u in tocan], device=d)
                    if cache is None:
                        cache, h = self._vacia(nueva, n), hn.new_zeros(n, hn.shape[-1])
                        masc, azar = torch.zeros(n, P, dtype=torch.bool, device=d), torch.ones(n, dtype=torch.bool, device=d)
                        N, sem, var = (torch.zeros(n, dtype=torch.int64, device=d) for _ in range(3))
                    T, l = masc.shape[1], torch.tensor([len(p.entrada) for p in ps], device=d)
                    self._meter(cache, nueva, donde, de, max(0, P - T), max(0, T - P))
                    masc = F.pad(masc, (max(0, P - T), 0))
                    masc[donde] = torch.arange(masc.shape[1], device=d) >= masc.shape[1] - l[:, None]
                    h[donde], N[donde], azar[donde] = hn[de], l, torch.tensor([p.azar for p in ps], device=d)
                    sem[donde] = torch.tensor([p.semilla for p in ps], dtype=torch.int64, device=d)
                    var[donde] = torch.tensor([p.var for p in ps], device=d)
                    del nueva, hn
            elif len(huecos) == len(vivas):
                if mas is None:
                    return
                raise RuntimeError("no queda nada en marcha y quien pide no da más ni dice que ha terminado")
            elif toca and mas is None:  # no queda nada que poner: se quitan las filas vacías
                cambia, q = True, torch.tensor([k for k, i in enumerate(vivas) if i >= 0], device=d)
                cache.reorder_cache(q)
                h, masc, N, sem, var, azar = h[q], masc[q], N[q], sem[q], var[q], azar[q]
                largos = [largos[k] for k, i in enumerate(vivas) if i >= 0]
                vivas[:] = [i for i in vivas if i >= 0]
            if cambia:
                self._suma = None if self.vectores is None else self.vectores[var]
                sobra = masc.shape[1] - max(l for l, i in zip(largos, vivas) if i >= 0)
                if sobra > 0:  # columnas tapadas en todas las filas
                    masc = masc[:, sobra:]
                    for c in cache.layers:
                        if type(c) is self._kv:
                            c.keys, c.values = c.keys[:, :, sobra:], c.values[:, :, sobra:]
            L = self.sal(h)
            if len(self.proh):
                L[:, self.proh] = -math.inf
            f = elegir(L, self.mu, sem, N - 1, azar)
            masc = F.pad(masc, (0, 1), value=True)
            # Las filas que acaben con esta ficha calculan una de más: sale más barato que esperar a saberlo.
            h = mo.oculto(self.m, f.clamp(min=0)[:, None], attention_mask={"full_attention": masc[:, None, None], "linear_attention": None},
                          position_ids=N[:, None], past_key_values=cache, use_cache=True).last_hidden_state[:, -1]
            N = N + 1
            for k, (i, t) in enumerate(zip(vivas, f.tolist())):
                if i < 0:
                    continue
                y = r[i]
                largos[k] += 1
                if t in self.fin or t < 0:
                    y["x"] = "eog"
                else:
                    y["f"].append(t)
                    self.escritas += 1
                    if en_bucle(y["f"]):
                        y["x"] = "bucle"
                    elif len(y["f"]) >= (pet[i].tope or self.max_fichas):
                        y["x"] = "largo"
                if y["x"]:
                    vivas[k] = -1
                    if al_acabar:
                        al_acabar(i, y)
            if time.monotonic() >= hasta:
                return

    def _por_lotes(self, pet, pend, r, hasta, al_acabar, mas) -> None:
        if self.vectores is not None:
            raise ValueError("en esta familia todavía no se puede poner un vector distinto a cada fila")
        while time.monotonic() < hasta:
            if not pend:
                nuevas = mas() if mas else None
                if not nuevas:
                    return
                pet += nuevas
                self._apuntar(pet, r, pend, len(pet) - len(nuevas))
            g = [pend.popleft() for _ in range(min(len(pend), self.tope))]
            for azar, tope in sorted({(pet[i].azar, pet[i].tope) for i in g}):
                x, mu = [i for i in g if (pet[i].azar, pet[i].tope) == (azar, tope)], self.mu if azar else dataclasses.replace(self.mu, t_mil=0)
                ys = generar_lote(self.m, self.sal, [pet[i].entrada for i in x], [[pet[i].semilla] for i in x], tope or self.max_fichas, mu, self.man["fin"],
                                  self.man.get("prohibidas") or [])
                for i, (y,) in zip(x, ys):
                    r[i].update(y)
                    self.leidas += len(pet[i].entrada)
                    self.escritas += len(y["f"])
                    if al_acabar:
                        al_acabar(i, r[i])
