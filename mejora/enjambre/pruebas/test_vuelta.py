"""Cuántos ejercicios coge un equipo en cada vuelta. El reloj es de mentira y las velocidades, las medidas en la primera RTX 5090. Solo para pruebas."""

import heapq

import numpy as np
import pytest

from enjambre import equipo as eq
from enjambre import mesa as ms


class Tarjeta:
    """Un taller que no calcula nada: solo adelanta el reloj lo que habría tardado. `veces`: cuánto más lenta que la medida."""

    llena = 23  # 180 respuestas a la vez

    def __init__(self, reloj: list, veces=1.0):
        self.reloj, self.veces, self.g, self.vueltas = reloj, veces, np.random.default_rng(0), []

    def poner(self, x):
        pass

    def escribir(self, n: int) -> tuple[float, int]:
        """8 respuestas por ejercicio, de 379 fichas de media; el 6 % llega a 1.024 y manda sobre las demás. Los huecos se rellenan."""
        largas = np.minimum(1024, np.exp(self.g.normal(5.687, 0.8, 8 * n))).astype(int) + 1
        faltan, van, t, paso = list(largas), [], 0.0, 0
        while faltan or van:
            if faltan and (len(van) <= 180 - 22 or not van):
                while faltan and len(van) < 180:
                    heapq.heappush(van, paso + faltan.pop())
            t, paso = t + (van[0] - paso) * (26.3 + 0.09 * len(van)) / 1000, van[0]
            while van and van[0] <= paso:
                heapq.heappop(van)
        return t * self.veces, int(largas.sum())

    def resolver(self, paso, huecos):
        n, empieza = len(huecos), self.reloj[0]
        t, fichas = self.escribir(n)
        aprende = 0.75 * (fichas + 8 * n * 70) / 2560 * self.veces
        self.reloj[0] += t + aprende
        self.vueltas.append((n, empieza, self.reloj[0]))
        return {"grupos": n, "bien": 4 * n, "hechas": 8 * n, "escritas": fichas, "leidas": fichas, "seg_escribir": t, "seg_aprender": aprende}, None


class Mesa:
    """Reparte todo lo que le piden hasta que se acaba el tiempo."""

    def __init__(self, reloj: list, segundos: float):
        self.reloj, self.segundos, self.dados = reloj, segundos, 0

    def json(self, metodo, ruta, cuerpo=None, espera=60.0):
        if ruta != "/huecos":
            self.reloj[0] += 5.0 * ruta.startswith("/paso?")
            return {"paso": 0, "huella": "h"}
        if self.reloj[0] >= self.segundos:
            return {"fin": True, "paso": 0, "huecos": []}
        self.dados += cuerpo["cuantos"]
        return {"fin": False, "paso": 0, "huella": "h", "repaso": None, "quedan": self.segundos - self.reloj[0], "huecos": [{"j": i, "i": i} for i in range(self.dados - cuerpo["cuantos"], self.dados)]}

    def pedir(self, *_, **__):
        return b""


def carrera(monkeypatch, minutos, segundos, lote, veces=1.0):
    """Las vueltas de un equipo: (ejercicios, cuándo empieza, cuándo acaba)."""
    reloj = [0.0]
    monkeypatch.setattr(eq.time, "monotonic", lambda: reloj[0])
    t, m = Tarjeta(reloj, veces), Mesa(reloj, 60 * minutos)
    e = eq.Equipo(m, {"formas": {"x": [1, 1]}, "azar": "00", "ajustes": ms.AJUSTES | {"segundos": segundos, "minutos": minutos}}, t, lote, 96, lambda _: None)
    e.anadido.de, e.anadido.viejos = (lambda paso, huella=None: "x"), {0: ("x", "h")}
    e.anadido.seguir = lambda *_: None
    e.trabajar()
    return t.vueltas


@pytest.mark.parametrize("segundos", [30.0, 60.0])
def test_la_tarjeta_va_llena_aunque_haya_un_rato_fijo(monkeypatch, segundos):
    """Lo que pasó de verdad: la respuesta más larga son 28 s se coja lo que se coja. Antes, como la vuelta duraba más de lo pedido, se cogían cada
    vez menos ejercicios, hasta uno."""
    v = carrera(monkeypatch, 30, segundos, 12)
    n, hechos = [x[0] for x in v], sum(n for n, _, fin in v if fin <= 1800)
    print(n, hechos, [round(b - a) for _, a, b in v])
    assert min(n[2:-1]) >= Tarjeta.llena and hechos >= (650 if segundos == 30 else 740)
    assert hechos >= 0.95 * sum(n)  # y la última vuelta no se tira: acaba antes de que se acabe el tiempo


@pytest.mark.parametrize("minutos", [15, 22, 30, 120])
def test_al_final_no_se_coge_lo_que_no_llega(monkeypatch, minutos):
    """Lo que pasó de verdad: a 15 segundos del final se cogía un ejercicio, que tardaba 29 y no valía para nada."""
    v = carrera(monkeypatch, minutos, 60.0, 0)
    n, tarde = [x[0] for x in v], [n for n, _, fin in v if fin > 60 * minutos]
    print(n, round(60 * minutos - v[-1][2]), "s de sobra")
    assert min(n) >= Tarjeta.llena / 3 and not tarde and 60 * minutos - v[-1][2] < 60


def test_una_maquina_lenta_llega_a_tiempo(monkeypatch):
    """Con una tarjeta tres veces más lenta no se llena a toda costa: antes está que el aporte valga, y vale hasta tres pasos después."""
    v = carrera(monkeypatch, 30, 60.0, 0, 3.0)
    dura = [b - a for _, a, b in v]
    print([x[0] for x in v], [round(d) for d in dura])
    assert max(dura[1:]) <= 180 and sum(x[0] for x in v[1:]) >= 150  # un tercio de lo que hace la rápida serían unos 250


def test_sin_reloj_no_cambia(monkeypatch):
    """Con pasos sin reloj, que es como se compara con grpo.py, cada vuelta es de lo que se diga."""
    v = eq.Vuelta(ms.AJUSTES | {"segundos": 0.0}, 23, 3, 0)
    v.apuntar(3, 40.0, 30.0)
    assert v.siguiente() == 3 and eq.Vuelta(ms.AJUSTES, 23, 0, 96).siguiente(1800.0) == 34
