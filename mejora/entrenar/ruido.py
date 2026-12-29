"""Ruido público y elección de fichas: la misma cuenta que `interno/motor/muestreo.go`.

Todo está escrito una sola vez y funciona igual con numpy (referencia) y con PyTorch (tarjeta gráfica).
Los números enteros van en int64: al multiplicar se pierden los bits altos, igual en los dos, y la máscara
de 32 bits deja justo lo que hace falta. La cuenta final va en float64, como en Go.

La fórmula y los números de comprobación están en spec/MOTOR.md, secciones 2 y 3.
"""

from __future__ import annotations

import math
from dataclasses import dataclass

import numpy as np

from comun import sorteo

try:
    import torch
except ImportError:  # la parte de numpy sirve sin PyTorch
    torch = None

M32 = 0xFFFFFFFF
CLAVE_A = 0x67C88665AD1B7F90
CLAVE_B = 0x0FCDC375F8B20C90
VENTANA_BUCLE, BLOQUE_BUCLE = 96, 24


def _signo(x: int) -> int:
    """El mismo entero de 64 bits, visto con signo (así lo guardan numpy y PyTorch)."""
    x &= 0xFFFFFFFFFFFFFFFF
    return x - (1 << 64) if x >> 63 else x


def _es_torch(x) -> bool:
    return torch is not None and isinstance(x, torch.Tensor)


def _menos_log_menos_log(u, con_1p: bool):
    """-ln(-ln(u)) o -ln(-ln(1-u)), pasando antes u por float32 como en Go."""
    if _es_torch(u):
        u = u.to(torch.float32).to(torch.float64)
        return -torch.log(-torch.log1p(-u)) if con_1p else -torch.log(-torch.log(u))
    with np.errstate(divide="ignore"):
        u = np.asarray(u, np.float64).astype(np.float32).astype(np.float64)
        return -np.log(-np.log1p(-u)) if con_1p else -np.log(-np.log(u))


def _f64(x):
    return x.to(torch.float64) if _es_torch(x) else np.asarray(x).astype(np.float64)


def _mezcla(h, k):
    """Un paso del resumen de 32 bits (murmur3)."""
    k = (k * 0xCC9E2D51) & M32
    k = ((k << 15) | (k >> 17)) & M32
    h = h ^ ((k * 0x1B873593) & M32)
    h = ((h << 13) | (h >> 19)) & M32
    return (h * 5 + 0xE6546B64) & M32


def g_semilla(semilla, pos, ids):
    """Ruido del trabajo (Gs). Los tres argumentos son enteros o matrices int64 que encajen entre sí.

    semilla: int64 con signo; pos: posición (fichas anteriores menos una); ids: número de ficha.
    """
    if not any(_es_torch(x) for x in (semilla, pos, ids)):
        semilla, pos, ids = (np.asarray(_signo(x) if isinstance(x, int) else x, np.int64) for x in (semilla, pos, ids))
        with np.errstate(over="ignore"):
            return _g_semilla(semilla, pos, ids)
    d = next(x.device for x in (semilla, pos, ids) if _es_torch(x))
    semilla, pos, ids = (x if _es_torch(x) else torch.as_tensor(_signo(x) if isinstance(x, int) else x, dtype=torch.int64, device=d)
                         for x in (semilla, pos, ids))
    return _g_semilla(semilla, pos, ids)


def _g_semilla(semilla, pos, ids):
    h = _mezcla(semilla * 0, semilla & M32)
    h = _mezcla(h, (semilla >> 32) & M32)
    h = _mezcla(h, pos & M32)
    h = _mezcla(h, ids & M32)
    h = h ^ 16
    h = h ^ (h >> 16)
    h = (h * 0x85EBCA6B) & M32
    h = h ^ (h >> 13)
    h = (h * 0xC2B2AE35) & M32
    h = h ^ (h >> 16)
    return _menos_log_menos_log((_f64(h) + 0.5) / 4294967296, True)


# --- Marca pública: solo se usa en conversaciones. Está aquí para poder comprobar toda la especificación. ---


def philox(c, k):
    """Philox4x32-10. c: 4 contadores, k: 2 claves; enteros de 32 bits o matrices int64."""
    c0, c1, c2, c3 = c
    k0, k1 = k
    for _ in range(10):
        a, b = c0 * 0xD2511F53, c2 * 0xCD9E8D57
        c0, c1, c2, c3 = ((b >> 32) & M32) ^ c1 ^ k0, b & M32, ((a >> 32) & M32) ^ c3 ^ k1, a & M32
        k0, k1 = (k0 + 0x9E3779B9) & M32, (k1 + 0xBB67AE85) & M32
    return c0, c1, c2, c3


def g_clave(clave: int, contexto, ids):
    """Ruido de la marca (Gk). contexto: las 4 fichas anteriores, la más antigua primero."""
    lo, hi = clave & M32, clave >> 32
    c = [int(x) & M32 for x in contexto]
    s = philox((0x574D4358 ^ c[0], 4 ^ c[1], c[2], c[3]), (lo, hi))
    ids = ids if _es_torch(ids) else np.asarray(ids, np.int64)
    uno = ids * 0
    with np.errstate(over="ignore"):
        o = philox(((ids & M32) >> 2, uno + s[0], uno + s[1], uno + s[2]), (uno + (lo ^ s[3]), uno + (hi ^ 0x574D544B)))
    q = ids & 3
    if _es_torch(ids):
        v = torch.stack(o, -1).gather(-1, q[..., None])[..., 0]
    else:
        v = np.take_along_axis(np.stack(o, -1), q[..., None], -1)[..., 0]
    return _menos_log_menos_log((_f64(v >> 8) + 1) / 16777217, False)


# --- Semilla de cada intento ---


def semilla_intento(ejercicio: str, manifiesto: str, tarea, turnos: dict[int, bytes], a: int) -> int:
    """sorteo.SemillaIntento para una tarea (turno, nodo, hueco), con el azar público de su turno."""
    turno, nodo, j = tarea
    if turno not in turnos:
        raise KeyError(f"falta el azar público del turno {turno}")
    return sorteo.semilla_intento(ejercicio, manifiesto, turno, turnos[turno], nodo, j, a)


# --- Elección de la ficha ---


@dataclass(frozen=True)
class Muestreo:
    """Temperatura y min_p en milésimas, como en el manifiesto."""

    t_mil: int = 1000
    min_p_mil: int = 100
    k: int = 64

    @classmethod
    def de_manifiesto(cls, man: dict) -> Muestreo:
        m = man["muestreo"]
        return cls(m["t_mil"], m["min_p_mil"], m["k"])

    @property
    def temp(self) -> float:
        return self.t_mil / 1000 if self.t_mil else 0.25  # 0,25 solo se usa para medir al repasar

    @property
    def ln_corte(self) -> float:
        return math.log(max(self.min_p_mil, 1) / 1000) if self.min_p_mil else -math.inf


def candidatos_np(logits, m: Muestreo, prohibidas=None):
    """Una fila de logits (numpy). Devuelve (fichas, z) por z descendente y ficha ascendente, y el corte."""
    z = np.asarray(logits, np.float64) / m.temp
    ids = np.arange(len(z), dtype=np.int64)
    bien = np.isfinite(z)
    if prohibidas is not None and len(prohibidas):
        bien[np.asarray(list(prohibidas), np.int64)] = False
    if not bien.any():
        return ids[:0], z[:0], -math.inf
    corte = z[bien].max() + m.ln_corte
    bien &= z >= corte
    ids, z = ids[bien], z[bien]
    o = np.lexsort((ids, -z))[: m.k]
    return ids[o], z[o], corte


def elegir_np(logits, m: Muestreo, semilla: int, pos: int, prohibidas=None) -> int:
    """Ficha que toca (numpy). -1 si no queda ninguna opción."""
    ids, z, _ = candidatos_np(logits, m, prohibidas)
    if not len(ids):
        return -1
    v = z if m.t_mil == 0 else z + g_semilla(semilla, pos, ids)
    return int(ids[v == v.max()].min())


def mejores(logits, n: int):
    """Las n mejores opciones de cada fila, ordenadas por logit descendente y ficha ascendente.

    `topk` no dice qué hace con los empates, y en bf16 hay muchos: si un empate llega hasta el límite,
    esa fila se ordena entera.
    """
    v_total = logits.shape[-1]
    n = min(n, v_total)
    margen = min(v_total, n + 64)
    v, i = torch.topk(logits, margen, dim=-1)
    i, o = torch.sort(i, dim=-1)
    v = v.gather(-1, o)
    v, o = torch.sort(v, dim=-1, descending=True, stable=True)
    i = i.gather(-1, o)
    if margen < v_total:
        mal = (v[..., -1] == v[..., n - 1]) & torch.isfinite(v[..., -1])
        if bool(mal.any()):
            vv, ii = torch.sort(logits[mal], dim=-1, descending=True, stable=True)
            v[mal], i[mal] = vv[..., :margen], ii[..., :margen]
    return v[..., :n], i[..., :n]


def candidatos(logits, m: Muestreo):
    """Filas de logits con las prohibidas ya en -inf. Devuelve (fichas, z, dentro, corte), k por fila."""
    v, i = mejores(logits, m.k)
    z = v.to(torch.float64) / m.temp
    corte = z[..., :1] + m.ln_corte
    return i, z, (z >= corte) & torch.isfinite(z), corte


def elegir(logits, m: Muestreo, semillas, pos):
    """Ficha que toca en cada fila (PyTorch). logits: [filas, vocabulario]; semillas y pos: [filas]."""
    i, z, dentro, _ = candidatos(logits, m)
    v = z if m.t_mil == 0 else z + g_semilla(semillas[..., None], pos[..., None], i)
    v = torch.where(dentro, v, torch.full_like(v, -math.inf))
    tope = v.max(-1, keepdim=True).values
    lejos = torch.full_like(i, 1 << 40)
    r = torch.where((v == tope) & dentro, i, lejos).min(-1).values
    return torch.where(r == (1 << 40), torch.full_like(r, -1), r)


def en_bucle(f) -> bool:
    """Lo último es un bloque de hasta 24 fichas repetido hasta llenar al menos 96."""
    f = list(f[-(VENTANA_BUCLE + BLOQUE_BUCLE):])
    largos = ((b, (VENTANA_BUCLE + b - 1) // b * b) for b in range(1, BLOQUE_BUCLE + 1))  # las repeticiones enteras que hacen falta
    return any(len(f) >= v and f[len(f) - v + b:] == f[len(f) - v:-b] for b, v in largos)


# --- Generación lenta de referencia: ficha a ficha y con marca opcional ---


class Fuente:
    """Qué ruido toca en cada posición. Igual que la estructura `ruido` de Go."""

    def __init__(self, semilla: int, entrada, marca=False, tensor=None):
        self.semilla, self.marca, self.tensor = semilla, marca, tensor
        self.vistos, self.todas, self.ini = set(), [], len(entrada)
        for f in entrada:
            self.pon(f)

    def pon(self, f: int) -> None:
        if len(self.todas) >= 4:
            self.vistos.add(tuple(self.todas[-4:]))
        self.todas.append(int(f))

    def ruido(self, ids):
        """(ruido de cada ficha, letra de la fuente: s, A o B)."""
        ids = self.tensor(ids) if self.tensor else np.asarray(ids, np.int64)
        pos, c = len(self.todas) - 1, tuple(self.todas[-4:])
        if not self.marca or len(self.todas) - self.ini < 4 or len(c) < 4 or c in self.vistos:
            return g_semilla(self.semilla, pos, ids), "s"
        b = math.log(0.1) + float(g_semilla(self.semilla, pos, 1)) > math.log(0.9) + float(g_semilla(self.semilla, pos, 0))
        return g_clave(CLAVE_B if b else CLAVE_A, c, ids), "B" if b else "A"


def generar_lento(modelo, entrada, max_fichas: int, m: Muestreo, semilla: int, fin=(), prohibidas=None, marca=False,
                  tensor=None):
    """modelo(fichas) -> una fila de logits. Devuelve (fichas, final, letras de las fuentes)."""
    f, y, letras = Fuente(semilla, entrada, marca, tensor), [], ""
    while len(y) < max_fichas:
        ids, z, _ = candidatos_np(modelo(f.todas), m, prohibidas)
        if not len(ids):
            return y, "eog", letras
        if m.t_mil == 0:
            v, l = z, "0"
        else:
            g, l = f.ruido(ids)
            v = z + np.asarray(g)
        t = int(ids[v == v.max()].min())
        if t in fin:
            return y, "eog", letras
        y.append(t)
        letras += l
        f.pon(t)
        if en_bucle(y):
            return y, "bucle", letras
    return y, "largo", letras
