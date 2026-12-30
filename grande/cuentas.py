"""Las cuentas de decidir.py, con fracciones exactas: dan lo mismo en cualquier ordenador.

La suerte de un entrenamiento se mide repitiéndolo. `Tabla` separa lo que se debe a la versión, a la repetición (cada una tiene
su examen) y a la suerte. `cruzado` sirve cuando, además, las preguntas o los grupos de tipos son una muestra.
"""

from __future__ import annotations

import functools
from decimal import Decimal, localcontext
from fractions import Fraction as F

from veredicto.estadistica import CIFRAS, _d, p_una_cola, t_critica


critica = functools.cache(t_critica)


def resolver(A: list[list[F]], b: list[list[F]]) -> list[list[F]]:
    """Resuelve A·x = b por eliminación. b puede tener varias columnas."""
    n = len(A)
    M = [[*map(F, f), *map(F, g)] for f, g in zip(A, b)]
    for i in range(n):
        p = next((k for k in range(i, n) if M[k][i]), None)
        if p is None:
            raise ValueError("faltan versiones o repeticiones para poder comparar")
        M[i], M[p] = M[p], M[i]
        M[i] = [x / M[i][i] for x in M[i]]
        for k in range(n):
            if k != i and M[k][i]:
                q = M[k][i]
                M[k] = [x - q * y for x, y in zip(M[k], M[i])]
    return [f[n:] for f in M]


class Margen:
    """Una diferencia con su error: extremos del margen y probabilidad de que sea suerte. error2 es el error al cuadrado."""

    def __init__(self, media: F, error2: F, gl: int):
        self.media, self.error2, self.gl = F(media), F(error2), gl

    def _ancho(self, cola: str) -> Decimal:
        with localcontext() as c:
            c.prec = CIFRAS
            return critica(cola, self.gl) * _d(self.error2).sqrt()

    def bajo(self, cola="0.025") -> Decimal:
        with localcontext() as c:
            c.prec = CIFRAS
            return _d(self.media) - self._ancho(cola)

    def alto(self, cola="0.025") -> Decimal:
        with localcontext() as c:
            c.prec = CIFRAS
            return _d(self.media) + self._ancho(cola)

    def p(self) -> Decimal:
        """Probabilidad de ver una ventaja así, o mayor, si de verdad no hubiera ninguna (una cola)."""
        if not self.error2:
            return Decimal(0 if self.media > 0 else 1)
        return p_una_cola(self.media**2 / self.error2, (self.media > 0) - (self.media < 0), self.gl)


class Tabla:
    """Notas de versiones por repeticiones; pueden faltar casillas. La suerte se mide solo con las versiones entrenadas.

    notas: {(versión, repetición): nota}. Cada nota se explica como versión + repetición + suerte (mínimos cuadrados).
    """

    def __init__(self, notas: dict, entrenadas):
        self.versiones, self.reps = (sorted({x[i] for x in notas}) for i in (0, 1))
        self.medias, self.N1 = self._ajustar(notas)[:2]
        suyas = {k: v for k, v in notas.items() if k[0] in set(entrenadas)}
        _, _, resto, self.gl = self._ajustar(suyas) if suyas else (0, 0, F(0), 0)
        self.suerte2 = resto / self.gl if self.gl > 0 else None  # el cuadrado de lo que mueve la nota repetir un entrenamiento

    @staticmethod
    def _ajustar(notas: dict):
        vs, ks = (sorted({x[i] for x in notas}) for i in (0, 1))
        col = {("v", v): i for i, v in enumerate(vs)} | {("k", k): len(vs) + i for i, k in enumerate(ks[1:])}
        n = len(col)
        filas = [([col["v", v]] + ([col["k", k]] if ("k", k) in col else []), F(y)) for (v, k), y in notas.items()]
        A, b = [[F(0)] * n for _ in range(n)], [F(0)] * n
        for cs, y in filas:
            for i in cs:
                b[i] += y
                for j in cs:
                    A[i][j] += 1
        X = resolver(A, [[b[i], *(F(i == j) for j in range(n))] for i in range(n)])
        x = [f[0] for f in X]
        resto = sum(((y - sum(x[i] for i in cs)) ** 2 for cs, y in filas), F(0))
        media_k = sum(x[len(vs):], F(0)) / len(ks)
        return {v: x[i] + media_k for i, v in enumerate(vs)}, {v: {w: X[i][1 + j] for j, w in enumerate(vs)} for i, v in enumerate(vs)}, resto, len(filas) - n

    def comparar(self, pesos: dict) -> Margen | None:
        """pesos: {versión: cuánto cuenta}, que suman 0. None si no hay repeticiones para saber cuánta suerte hay."""
        assert sum(map(F, pesos.values())) == 0
        if self.suerte2 is None or any(v not in self.medias for v in pesos):
            return None
        factor = sum(F(a) * F(b) * self.N1[v][w] for v, a in pesos.items() for w, b in pesos.items())
        return Margen(sum(F(a) * self.medias[v] for v, a in pesos.items()), self.suerte2 * factor, self.gl)


def cruzado(d: dict) -> Margen | None:
    """d: {(repetición, unidad): diferencia}, con todas las casillas. Unidad: una pregunta, o un grupo de tipos hermanos.

    La media tiene dos suertes: la de repetir el entrenamiento y la de qué unidades tocaron. Se suman las dos y los grados de
    libertad se calculan como propone Satterthwaite, redondeando hacia abajo.
    """
    ks, us = (sorted({x[i] for x in d}) for i in (0, 1))
    r, n = len(ks), len(us)
    if len(d) != r * n:
        raise ValueError("faltan casillas")
    if n < 2:
        return None
    total = sum(map(F, d.values()), F(0))
    m = total / (r * n)
    mk, mu = {k: F(0) for k in ks}, {u: F(0) for u in us}
    for (k, u), v in d.items():
        mk[k] += v
        mu[u] += v
    cu = sum((x / r - m) ** 2 for x in mu.values()) * r / (n - 1)
    if r == 1:
        return Margen(m, cu / n, n - 1)
    ck = sum((x / n - m) ** 2 for x in mk.values()) * n / (r - 1)
    todo = sum((F(v) - m) ** 2 for v in d.values())
    ce = (todo - ck * (r - 1) - cu * (n - 1)) / ((r - 1) * (n - 1))
    suma = ck + cu - ce
    if suma <= max(ck, cu):  # la suerte de repetir no se nota: manda la otra
        return Margen(m, max(ck, cu) / (r * n), n - 1 if cu >= ck else r - 1)
    gl = suma**2 / (ck**2 / (r - 1) + cu**2 / (n - 1) + ce**2 / ((r - 1) * (n - 1)))
    return Margen(m, suma / (r * n), max(1, int(gl)))


def suelta(d: list) -> Margen | None:
    """Diferencias de una sola versión, pregunta a pregunta. No incluye la suerte de repetir nada."""
    return cruzado({(0, i): v for i, v in enumerate(d)}) if len(d) > 1 else None


def en_comun(grupos: dict[str, list]) -> dict:
    """{método: [mejora en cada repetición]}: medias, y la suerte medida con todos los métodos que se repitieron."""
    gl = sum(len(v) - 1 for v in grupos.values() if len(v) > 1)
    medias = {m: sum(map(F, v), F(0)) / len(v) for m, v in grupos.items()}
    s2 = sum(((F(x) - medias[m]) ** 2 for m, v in grupos.items() if len(v) > 1 for x in v), F(0)) / gl if gl else None
    return {"medias": medias, "suerte2": s2, "gl": gl}
