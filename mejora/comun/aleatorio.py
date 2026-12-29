"""Azar repetible: los mismos datos en cualquier ordenador y en cualquier versión de Python.

No se usa `random` porque su reparto puede cambiar entre versiones. Aquí todo sale de SHA-256 en
modo contador y de números enteros.
"""

from __future__ import annotations

import hashlib


def semilla(*partes: object) -> bytes:
    """Une etiquetas sin ambigüedad (cada una con su longitud delante) y las resume."""
    h = hashlib.sha256()
    for p in partes:
        b = p if isinstance(p, bytes) else str(p).encode("utf-8")
        h.update(len(b).to_bytes(4, "big"))
        h.update(b)
    return h.digest()


class Azar:
    """Generador determinista. Dos objetos con las mismas etiquetas dan siempre lo mismo."""

    def __init__(self, *etiquetas: object):
        self._clave = semilla(*etiquetas)
        self._n = 0
        self._resto = b""
        self.nivel = 1  # dificultad pedida; solo la miran las familias de ejercicios

    def octetos(self, n: int) -> bytes:
        while len(self._resto) < n:
            self._resto += hashlib.sha256(self._clave + self._n.to_bytes(8, "big")).digest()
            self._n += 1
        r, self._resto = self._resto[:n], self._resto[n:]
        return r

    def _menor_que(self, n: int) -> int:
        """Entero uniforme en [0, n) sin sesgo: descarta los valores sobrantes."""
        if n <= 0:
            raise ValueError("el rango debe ser positivo")
        octs = max(1, (n.bit_length() + 7) // 8)
        tope = (256**octs // n) * n
        while True:
            v = int.from_bytes(self.octetos(octs), "big")
            if v < tope:
                return v % n

    def entero(self, a: int, b: int) -> int:
        """Entero uniforme entre a y b, los dos incluidos."""
        return a + self._menor_que(b - a + 1)

    def elegir(self, xs):
        return xs[self._menor_que(len(xs))]

    def moneda(self, num: int = 1, den: int = 2) -> bool:
        return self._menor_que(den) < num

    def mezclar(self, xs) -> list:
        r = list(xs)
        for i in range(len(r) - 1, 0, -1):
            j = self._menor_que(i + 1)
            r[i], r[j] = r[j], r[i]
        return r

    def muestra(self, xs, k: int) -> list:
        """k elementos distintos, en orden de sorteo."""
        xs = list(xs)
        if k > len(xs):
            raise ValueError("la muestra es mayor que la lista")
        for i in range(k):
            j = i + self._menor_que(len(xs) - i)
            xs[i], xs[j] = xs[j], xs[i]
        return xs[:k]

    def distintos(self, k: int, a: int, b: int) -> list[int]:
        """k enteros distintos entre a y b."""
        if b - a + 1 < k:
            raise ValueError("no hay tantos números distintos en ese rango")
        vistos: list[int] = []
        ya = set()
        while len(vistos) < k:
            v = self.entero(a, b)
            if v not in ya:
                ya.add(v)
                vistos.append(v)
        return vistos
