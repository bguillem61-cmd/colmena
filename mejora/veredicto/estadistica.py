"""Pruebas de una cola con cuentas exactas: el mismo resultado, byte a byte, en cualquier ordenador.

Las medias y varianzas son fracciones exactas. Solo la probabilidad final necesita raíces y arcotangentes,
y se calcula con `decimal` (aritmética por programa, igual en todas las máquinas) a 50 cifras.
"""

from __future__ import annotations

import math
from decimal import ROUND_HALF_EVEN, Decimal, localcontext
from fractions import Fraction

CIFRAS = 50


def _d(f: Fraction) -> Decimal:
    return Decimal(f.numerator) / Decimal(f.denominator)


def _atan(x: Decimal) -> Decimal:
    veces = 0
    while x > Decimal("0.05"):
        x = x / (1 + (1 + x * x).sqrt())
        veces += 1
    suma, pot, n, x2 = Decimal(0), x, 1, x * x
    while abs(pot) > Decimal(10) ** -(CIFRAS + 5):
        suma += pot / n if n % 4 == 1 else -pot / n
        pot, n = pot * x2, n + 2
    return suma * 2**veces


def p_una_cola(t2: Fraction, signo: int, gl: int) -> Decimal:
    """Probabilidad de ver una t mayor que ésta si no hubiera mejora. t2 es t al cuadrado."""
    if gl < 1:
        raise ValueError("hacen falta al menos dos grupos")
    if signo == 0:
        return Decimal("0.5")
    with localcontext() as c:
        c.prec = CIFRAS
        cos2 = _d(Fraction(gl) / (gl + t2))
        sen, cos = _d(t2 / (gl + t2)).sqrt(), cos2.sqrt()
        # Suma finita para grados de libertad enteros (Abramowitz y Stegun, 26.7.3 y 26.7.4).
        suma = term = Decimal(1)
        if gl % 2 == 0:
            for k in range(2, gl - 1, 2):
                term *= cos2 * (k - 1) / k
                suma += term
            dentro = sen * suma
        else:
            ang = _atan(sen / cos)
            pi = 4 * _atan(Decimal(1))
            for k in range(3, gl - 1, 2):
                term *= cos2 * (k - 1) / k
                suma += term
            dentro = 2 / pi * (ang + (sen * cos * suma if gl > 1 else 0))
        p = (1 - dentro) / 2
        return +(p if signo > 0 else 1 - p)


def t_critica(p: str, gl: int) -> Decimal:
    """La t que deja esa probabilidad por encima. Por mitades, siempre los mismos pasos."""
    with localcontext() as c:
        c.prec = CIFRAS
        a, b, meta = Fraction(0), Fraction(4096), Decimal(p)
        for _ in range(110):
            m = (a + b) / 2
            if p_una_cola(m * m, 1, gl) > meta:
                a = m
            else:
                b = m
        return _d(b)


class PruebaT:
    """Diferencias por grupo (fracciones exactas): media, probabilidad e intervalo del 95 %."""

    def __init__(self, difs: list[Fraction]):
        self.n = len(difs)
        self.media = sum(difs, Fraction(0)) / self.n if self.n else Fraction(0)
        signo = (self.media > 0) - (self.media < 0)
        var = sum(((d - self.media) ** 2 for d in difs), Fraction(0)) / (self.n - 1) if self.n > 1 else Fraction(0)
        self.var = var
        if self.n < 2:
            self.p = Decimal(1)
        elif var == 0:  # todos los grupos cambian exactamente lo mismo
            self.p = {1: Decimal(0), 0: Decimal(1), -1: Decimal(1)}[signo]
        else:
            self.p = p_una_cola(self.media**2 * self.n / var, signo, self.n - 1)

    def intervalo(self) -> tuple[Decimal, Decimal]:
        with localcontext() as c:
            c.prec = CIFRAS
            if self.n < 2:
                return Decimal(-1), Decimal(1)
            e = t_critica("0.025", self.n - 1) * _d(self.var / self.n).sqrt()
            return _d(self.media) - e, _d(self.media) + e


def fijo(x, decimales=2, por=100, signo=False) -> str:
    """Número con decimales fijos, siempre igual redondeado. Por defecto, en puntos porcentuales."""
    with localcontext() as c:
        c.prec = CIFRAS
        v = (_d(x) if isinstance(x, Fraction) else Decimal(x)) * por
        r = v.quantize(Decimal(1).scaleb(-decimales), rounding=ROUND_HALF_EVEN)
        r = abs(r) if r == 0 else r
        return f"{r:+f}" if signo else f"{r:f}"


def p_exacta(suben: int, bajan: int) -> Fraction:
    """Prueba exacta por parejas, de una cola: probabilidad de que suban tantas o más si subir y bajar fuera a cara o cruz."""
    n = suben + bajan
    return Fraction(sum(math.comb(n, k) for k in range(suben, n + 1)), 2**n)
