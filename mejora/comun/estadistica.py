"""Estadística para comparar dos modelos con las mismas preguntas. Solo biblioteca estándar."""

from __future__ import annotations

import math
from fractions import Fraction

from .aleatorio import Azar


def mcnemar(a, b) -> tuple[int, int, float]:
    """a, b: listas de aciertos (bool) de las mismas preguntas. Devuelve (solo a, solo b, p exacto de dos colas)."""
    solo_a = sum(x and not y for x, y in zip(a, b, strict=True))
    solo_b = sum(y and not x for x, y in zip(a, b, strict=True))
    n, k = solo_a + solo_b, min(solo_a, solo_b)
    if n == 0:
        return solo_a, solo_b, 1.0
    p = 2 * sum(Fraction(math.comb(n, i), 1 << n) for i in range(k + 1))
    return solo_a, solo_b, float(min(p, 1))


def wilson(k: int, n: int, z=1.959964) -> tuple[float, float]:
    """Intervalo del 95 % para un porcentaje de aciertos."""
    if n == 0:
        return 0.0, 1.0
    p, d = k / n, 1 + z * z / n
    c, r = (p + z * z / (2 * n)) / d, z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n)) / d
    return max(0.0, c - r), min(1.0, c + r)


def compuesta(bloques: dict[str, list[float]], pesos: dict[str, float]) -> float:
    """Media de las medias de cada bloque, con pesos."""
    s = sum(pesos[b] for b in bloques)
    return sum(pesos[b] * sum(v) / len(v) for b, v in bloques.items()) / s


def remuestreo(dif: dict[str, list[float]], pesos: dict[str, float], vueltas=4000, etiqueta="remuestreo") -> tuple[float, float, float]:
    """Intervalo del 95 % de la diferencia compuesta, repitiendo el sorteo de preguntas dentro de cada bloque.

    dif: por bloque, una lista de diferencias (b - a) o, si las preguntas van en grupos, la lista de grupos.
    """
    z, s, r = Azar(etiqueta), sum(pesos[b] for b in dif), []
    for _ in range(vueltas):
        t = 0.0
        for b, v in dif.items():
            n = len(v)
            o = z.octetos(4 * n)
            t += pesos[b] / s * sum(v[int.from_bytes(o[4 * i:4 * i + 4], "big") % n] for i in range(n)) / n
        r.append(t)
    r.sort()
    return compuesta(dif, pesos), r[int(0.025 * vueltas)], r[min(vueltas - 1, int(0.975 * vueltas))]


def holm(ps: dict[str, float]) -> dict[str, float]:
    """Corrige las p cuando se hacen varias comparaciones a la vez."""
    r, tope, m = {}, 0.0, len(ps)
    for i, (k, p) in enumerate(sorted(ps.items(), key=lambda x: x[1])):
        tope = max(tope, min(1.0, (m - i) * p))
        r[k] = tope
    return r


# --- Prueba principal del ciclo: medias por tipo de ejercicio ---

def _beta_inc(a: float, b: float, x: float) -> float:
    """Función beta incompleta regularizada (fracción continua de Lentz)."""
    if x <= 0:
        return 0.0
    if x >= 1:
        return 1.0
    if x > (a + 1) / (a + b + 2):
        return 1 - _beta_inc(b, a, 1 - x)
    f = math.exp(math.lgamma(a + b) - math.lgamma(a) - math.lgamma(b) + a * math.log(x) + b * math.log(1 - x)) / a
    c, d, h, chico = 1.0, 1 - (a + b) * x / (a + 1), 1.0, 1e-300
    d = 1 / (d if abs(d) > chico else chico)
    h = d
    for m in range(1, 400):
        for num in (m * (b - m) * x / ((a + 2 * m - 1) * (a + 2 * m)), -(a + m) * (a + b + m) * x / ((a + 2 * m) * (a + 2 * m + 1))):
            d = 1 + num * d
            d = 1 / (d if abs(d) > chico else chico)
            c = 1 + num / c
            c = c if abs(c) > chico else chico
            h *= d * c
        if abs(d * c - 1) < 1e-14:
            break
    return f * h


def p_t(t: float, gl: int) -> float:
    """Probabilidad de superar t por azar (una cola) con gl grados de libertad."""
    x = _beta_inc(gl / 2, 0.5, gl / (gl + t * t)) / 2
    return x if t >= 0 else 1 - x


def prueba_por_tipos(dif: list[float], vueltas=20000) -> dict:
    """dif: diferencia de aciertos (candidato - base) de cada tipo de ejercicio.

    Prueba t de una cola y, como comprobación independiente, cambio de signos al azar.
    """
    n = len(dif)
    m = sum(dif) / n
    if n < 2:
        return {"tipos": n, "ganancia": m, "t": 0.0, "p": 1.0, "p_signos": 1.0}
    s = math.sqrt(sum((x - m) ** 2 for x in dif) / (n - 1))
    if s == 0:
        p = 1.0 if m <= 0 else 0.0
        t = 0.0 if m == 0 else math.copysign(math.inf, m)
    else:
        t = m / (s / math.sqrt(n))
        p = p_t(t, n - 1)
    z, peor, obs = Azar("signos", n), 0, sum(dif)
    for _ in range(vueltas):
        b = int.from_bytes(z.octetos((n + 7) // 8), "big")
        peor += sum(-x if b >> i & 1 else x for i, x in enumerate(dif)) >= obs - 1e-12
    return {"tipos": n, "ganancia": m, "desviacion": s, "t": t, "p": p, "p_signos": (peor + 1) / (vueltas + 1)}
