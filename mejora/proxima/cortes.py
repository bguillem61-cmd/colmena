"""Una regla mejor para las respuestas cortadas, con números. Propuesta para la próxima ronda: hoy no la usa nadie.

  python -m proxima.cortes            la tabla: cuántas veces deja pasar cada regla a un candidato, según lo que se corte de verdad

La regla de hoy pide que el candidato se corte como mucho en el 3 % y como mucho 0,5 puntos más que el original. Ni el original cumple lo primero.
La nueva compara a los dos con las mismas preguntas y cuenta la suerte: pasa quien demuestra que no se corta 2 puntos más que el original.
Una respuesta cortada sigue contando como fallo en la nota.

Va con un tope de 2.048 fichas en vez de 1.024. Medido el 30-12-2026 con 1.600 respuestas del original en los tipos que valían:

  tope    se cortan   aciertan en lo practicado   en lo solo de examen   fichas por respuesta
  1.024     12,6 %            51,4 %                     55,2 %                  476
  2.048      1,9 %            63,3 %                     61,4 %                  506

Con 1.024, quien solo aprende a acabar antes parece mejorar hasta 12 puntos sin saber nada nuevo. Por eso conviene el tope largo en el examen.
"""

from __future__ import annotations

import math
import random
import sys
from fractions import Fraction

TOPE = 2048  # fichas por respuesta
MARGEN = Fraction(2, 100)  # puntos de más que no se admiten
Z2 = Fraction(2706, 1000)  # el cuadrado de 1,645: con esto se equivoca como mucho 1 de cada 20 veces


def pasa(solo_original: int, solo_candidato: int, n: int, margen: Fraction = MARGEN) -> bool:
    """¿Está claro que el candidato se corta menos de `margen` más? Cuenta las preguntas en las que solo se cortó uno de los dos. Sin decimales: igual en todas partes."""
    d = solo_candidato - solo_original
    hueco = margen * n - d
    return hueco > 0 and Z2 * (solo_original + solo_candidato - Fraction(d * d, n)) < hueco * hueco


def como_hoy(solo_original: int, solo_candidato: int, los_dos: int, n: int) -> bool:
    return Fraction(solo_candidato + los_dos, n) <= Fraction(3, 100) and Fraction(solo_candidato - solo_original, n) <= Fraction(5, 1000)


def tabla(n: int, veces: int = 4000, coinciden: float = 0.5) -> list[tuple]:
    """(original se corta, candidato de más, pasa con la regla de hoy, pasa con la nueva), en tanto por ciento. coinciden: parte de los cortes del original que también lo son del candidato."""
    r = []
    for original in (0.02, 0.05, 0.08, 0.12):
        for mas in (-0.03, 0.0, 0.01, 0.02, 0.03):
            if original + mas <= 0:
                continue
            z = random.Random(f"{n} {original} {mas}")
            los_dos = coinciden * min(original, original + mas)
            pesos = [los_dos, original - los_dos, original + mas - los_dos]
            hoy = nueva = 0
            for _ in range(veces):
                a, b, c = _reparto(z, n, pesos)
                hoy, nueva = hoy + como_hoy(b, c, a, n), nueva + pasa(b, c, n)
            r.append((100 * original, 100 * mas, 100 * hoy / veces, 100 * nueva / veces))
    return r


def _reparto(z, n: int, ps) -> list[int]:
    """Cuántas de n preguntas caen en cada caso (aproximación normal de cada binomial, que aquí sobra)."""
    r, quedan, resto = [], n, 1.0
    for p in ps:
        q = min(1.0, p / resto)
        k = min(quedan, max(0, round(z.gauss(quedan * q, math.sqrt(quedan * q * (1 - q))))))
        r.append(k)
        quedan, resto = quedan - k, resto - p
    return r


if __name__ == "__main__":
    for n in map(int, sys.argv[1:] or ["3700", "1000"]):
        print(f"{n} preguntas\noriginal | candidato, de más | pasa con la regla de hoy | pasa con la nueva")
        for a, b, c, d in tabla(n):
            print(f"{a:.0f} % | {b:+.0f} puntos | {c:.0f} % | {d:.0f} %")
