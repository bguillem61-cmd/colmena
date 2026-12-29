"""Muestreo público de respuestas: la misma fórmula que `interno/motor/muestreo.go`, en Python.

Sirve para generar intentos, para repetir los que mandan los voluntarios y para que el entrenador
compruebe cada ficha con sus propias cuentas. Los vectores de spec/MOTOR.md están en las pruebas.
"""

from __future__ import annotations

import math
import struct
from dataclasses import dataclass, field

CLAVE_A = 0x67C88665AD1B7F90
CLAVE_B = 0x0FCDC375F8B20C90
M32 = 0xFFFFFFFF


def _f32(x: float) -> float:
    return struct.unpack("<f", struct.pack("<f", x))[0]


def philox(c, k):
    c0, c1, c2, c3 = c
    k0, k1 = k
    for _ in range(10):
        a, b = 0xD2511F53 * c0, 0xCD9E8D57 * c2
        c0, c1, c2, c3 = (b >> 32) ^ c1 ^ k0, b & M32, (a >> 32) ^ c3 ^ k1, a & M32
        k0, k1 = (k0 + 0x9E3779B9) & M32, (k1 + 0xBB67AE85) & M32
    return c0, c1, c2, c3


def g_clave(k: int, c, i: int) -> float:
    lo, hi = k & M32, k >> 32
    s = philox((0x574D4358 ^ (c[0] & M32), 4 ^ (c[1] & M32), c[2] & M32, c[3] & M32), (lo, hi))
    o = philox(((i & M32) >> 2, s[0], s[1], s[2]), (lo ^ s[3], hi ^ 0x574D544B))
    u = _f32(((o[i & 3] >> 8) + 1) / 16777217)
    return -math.log(-math.log(u))


def _rotl(x: int, n: int) -> int:
    return ((x << n) | (x >> (32 - n))) & M32


def g_semilla(sem: int, pos: int, i: int) -> float:
    s = sem & 0xFFFFFFFFFFFFFFFF
    h = 0
    for k in (s & M32, s >> 32, pos & M32, i & M32):
        k = (k * 0xCC9E2D51) & M32
        k = _rotl(k, 15)
        k = (k * 0x1B873593) & M32
        h = (_rotl(h ^ k, 13) * 5 + 0xE6546B64) & M32
    h ^= 16
    h ^= h >> 16
    h = (h * 0x85EBCA6B) & M32
    h ^= h >> 13
    h = (h * 0xC2B2AE35) & M32
    h ^= h >> 16
    u = _f32((h + 0.5) / 4294967296)
    return -math.log(-math.log1p(-u))


@dataclass(frozen=True)
class Muestreo:
    t_mil: int = 1000
    min_p_mil: int = 100
    k: int = 64
    semilla: int = 0
    marca: bool = False


class Ruido:
    """Decide la fuente de ruido de cada posición, igual que en Go."""

    def __init__(self, m: Muestreo, entrada):
        self.m, self.vistos, self.ini, self.n, self.ult = m, set(), len(entrada), 0, []
        for f in entrada:
            self.pon(f)

    def pon(self, f: int) -> None:
        if len(self.ult) == 4:
            self.vistos.add(tuple(self.ult))
        self.ult.append(f)
        if len(self.ult) > 4:
            self.ult.pop(0)
        self.n += 1

    def fuente(self):
        pos, sem = self.n - 1, self.m.semilla
        c = tuple(self.ult)
        if not self.m.marca or self.n - self.ini < 4 or len(c) < 4 or c in self.vistos:
            return lambda i: g_semilla(sem, pos, i)
        k = CLAVE_A
        if math.log(0.1) + g_semilla(sem, pos, 1) > math.log(0.9) + g_semilla(sem, pos, 0):
            k = CLAVE_B
        return lambda i: g_clave(k, c, i)


def candidatos(ops, m: Muestreo, prohibidas=frozenset(), temp: float | None = None):
    """ops: [(ficha, logit)]. Devuelve [(ficha, z)] ordenadas y el corte de min_p."""
    temp = temp if temp is not None else m.t_mil / 1000
    cs = [(i, l / temp) for i, l in ops if i not in prohibidas and math.isfinite(l)]
    if not cs:
        return [], -math.inf
    mx = max(z for _, z in cs)
    corte = -math.inf if m.min_p_mil == 0 else mx + math.log(max(m.min_p_mil, 1) / 1000)
    return sorted((c for c in cs if c[1] >= corte), key=lambda c: (-c[1], c[0]))[:m.k], corte


def elegir(ops, m: Muestreo, prohibidas, r: Ruido) -> int | None:
    if m.t_mil == 0:
        v = [(-l, i) for i, l in ops if i not in prohibidas and not math.isnan(l)]
        return min(v)[1] if v else None
    cs, _ = candidatos(ops, m, prohibidas)
    if not cs:
        return None
    g = r.fuente()
    return min(((-(z + g(i)), i) for i, z in cs))[1]


def en_bucle(f) -> bool:
    """Lo último es un bloque de hasta 24 fichas repetido hasta llenar al menos 96."""
    n = len(f)
    largos = ((b, (95 + b) // b * b) for b in range(1, 25))  # las repeticiones enteras que hacen falta
    return any(n >= v and all(f[i] == f[i - b] for i in range(n - v + b, n)) for b, v in largos)


def generar(opciones, entrada, max_fichas: int, m: Muestreo, fin, prohibidas=frozenset()):
    """opciones(fichas) -> [(ficha, logit)]. Devuelve (fichas, final) con final eog, largo o bucle."""
    r, todas, ini, fin = Ruido(m, entrada), list(entrada), len(entrada), set(fin)
    while len(todas) - ini < max_fichas:
        f = elegir(opciones(todas), m, prohibidas, r)
        if f is None or f in fin:
            return todas[ini:], "eog"
        todas.append(f)
        r.pon(f)
        if en_bucle(todas[ini:]):
            return todas[ini:], "bucle"
    return todas[ini:], "largo"


@dataclass
class Repaso:
    n: int = 0
    iguales: int = 0  # fichas en las que el repasador habría elegido la misma
    suma_m: float = 0.0
    suma_w: float = 0.0
    max_d: float = 0.0
    marca: str = ""
    propias: list = field(default_factory=list)  # la elección del repasador en cada posición


# Una candidata que para un ordenador queda justo dentro de la lista, para otro puede quedar justo fuera. Con
# el ruido a favor, esa diferencia parecería un salto imposible. Por eso los saltos solo se miden contra las que
# están claramente dentro. Medido entre un ordenador x64 y uno ARM: así ninguno honrado pasa de 2.
HOLGURA_SUMA, HOLGURA_SALTO = 0.5, 1.5


def revisar(opciones, entrada, fichas, final: str, m: Muestreo, fin, prohibidas=frozenset()) -> Repaso:
    """Repite la cuenta de cada ficha con el modelo propio (misma medida que Base.Revisar en Go)."""
    temp = 0.25 if m.t_mil == 0 else m.t_mil / 1000
    r, todas, ini, fin = Ruido(m, entrada), list(entrada) + list(fichas), len(entrada), set(fin)
    x = Repaso(n=len(fichas))
    for t in range(len(fichas) + (final == "eog")):
        ops = opciones(todas[:ini + t])
        cs, corte = candidatos(ops, m, prohibidas, temp)
        g = (lambda i: 0.0) if m.t_mil == 0 else r.fuente()
        mejor, tope = -math.inf, -1  # para suma_m
        claro, tope_claro = -math.inf, -1  # para los saltos y los finales
        mx = cs[0][1] if cs else -math.inf
        suma = sq = 0.0
        for i, (f, z) in enumerate(cs):
            if i == 0 or z >= corte + HOLGURA_SUMA:
                v = z + g(f)
                if v > mejor:
                    mejor, tope = v, f
                if v > claro and (i == 0 or z >= corte + HOLGURA_SALTO):
                    claro, tope_claro = v, f
            q = math.exp(z - mx)
            suma += q
            sq += q * q
        if suma > 0:
            x.suma_w += 1 - sq / (suma * suma)
        if t == len(fichas):
            suyo = max((l / temp + g(i) for i, l in ops if i in fin), default=-math.inf)
            salto = max(claro - suyo, 0.0)
            if salto > 1:
                x.marca = "fin"
            x.suma_m += min(1.0, max(mejor - suyo, 0.0))
            x.max_d = max(x.max_d, min(salto, 1000.0))
            x.propias.append(tope)
            continue
        a = fichas[t]
        za = next((l / temp for i, l in ops if i == a), None)
        suyo = -math.inf if za is None else za + g(a)
        salto = max(claro - suyo, 0.0)
        mm = min(1.0, max(mejor - suyo, 0.0))
        if a in prohibidas or za is None or za < corte - HOLGURA_SALTO:
            mm = 1.0
            if a in prohibidas:
                x.marca = "prohibida"
        if tope_claro in fin and salto > 1 and not x.marca:
            x.marca = "fin"
        elegida = elegir(ops, m, prohibidas, r)
        x.propias.append(elegida)
        x.iguales += elegida == a
        x.suma_m += mm
        x.max_d = max(x.max_d, min(salto, 1000.0))
        r.pon(a)
    if not x.marca and x.max_d > 3:
        x.marca = "salto"
    return x
