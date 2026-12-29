"""Escribir sin huecos da lo mismo que ficha a ficha, con y sin variaciones, y aguanta que falte memoria."""

import json
import time

import numpy as np
import pytest
import torch

import diminuto as di
from abierto import escribir as es
from entrenar import modelo as mo
from entrenar import ruido as ru
from entrenar.intentos_gpu import generar_lote


@pytest.fixture(scope="module")
def todo(base):
    man = json.loads((base / "man.json").read_text())
    m = mo.cargar_base(base / "base", "f32")
    return man, m


def entradas(n):
    return [[2, 105, *[110 + (7 * i + 3 * j) % 256 for j in range(3 + (5 * i) % 17)], 106] for i in range(n)]


def test_igual_que_por_lotes(todo):
    man, m = todo
    xs = entradas(12)
    sem = [[1000 * i + a for a in range(3)] for i in range(12)]
    mu = ru.Muestreo.de_manifiesto(man)
    bien = generar_lote(m, mo.Salida(m), xs, sem, 40, mu, man["fin"], man["prohibidas"])
    e = es.Escritor(m, man, filas=8, max_fichas=40)
    vistas = []
    r = e.escribir([es.Peticion(x, s) for x, ss in zip(xs, sem) for s in ss], al_acabar=lambda i, y: vistas.append(i))
    assert r == [y for ys in bien for y in ys]
    assert sorted(vistas) == list(range(36)) and len({y["x"] for y in r}) > 1
    assert e.escritas == sum(len(y["f"]) for y in r) and e.leidas >= sum(map(len, xs))
    # Las mismas peticiones llegando poco a poco.
    pet, turno = [es.Peticion(x, s) for x, ss in zip(xs, sem) for s in ss], iter(range(5, 40, 5))
    r2 = e.escribir(pet[:5], mas=lambda: pet[k:k + 5] or None if (k := next(turno, None)) else None)
    assert r2 == r


def test_sin_azar(todo):
    man, m = todo
    xs = entradas(3)
    e = es.Escritor(m, man, filas=4, max_fichas=20)
    r = e.escribir([es.Peticion(x, 5, azar=a) for x in xs for a in (True, False)])
    f = lambda t: mo.Salida(m)(mo.oculto(m, torch.tensor([t]), use_cache=False).last_hidden_state[0, -1]).detach().double().numpy()
    for x, y in zip(xs, r[1::2]):
        t, _, _ = ru.generar_lento(f, x, 20, ru.Muestreo(0, 100, 64), 0, man["fin"], man["prohibidas"])
        assert y["f"] == t


def test_un_vector_por_fila(todo):
    """Con variaciones distintas en el mismo lote sale lo mismo que poniéndolas de una en una; el vector cero no cambia nada."""
    man, m = todo
    xs, e = entradas(4), es.Escritor(m, man, filas=6, max_fichas=16)
    limpio = e.escribir([es.Peticion(x, 9) for x in xs])
    g = torch.Generator().manual_seed(1)
    e.vectores = torch.cat([torch.zeros(1, 3, 64), torch.randn(3, 3, 64, generator=g) * 0.3])
    juntas = e.escribir([es.Peticion(x, 9, var=v) for v in range(4) for x in xs])
    assert juntas[:4] == limpio and juntas[4:8] != limpio
    todas = e.vectores
    for v in range(4):
        e.vectores = todas[v:v + 1]
        assert e.escribir([es.Peticion(x, 9) for x in xs]) == juntas[4 * v:4 * v + 4]
    e.vectores = None
    assert e.escribir([es.Peticion(x, 9) for x in xs]) == limpio


def test_falta_memoria_y_reloj(todo, monkeypatch):
    man, m = todo
    pet = [es.Peticion(x, s) for x in entradas(6) for s in range(3)]
    e = es.Escritor(m, man, filas=12, max_fichas=24)
    bien, leer, n = e.escribir(pet), e._leer, []

    def falla(entradas, var):
        n.append(1)
        if len(n) == 2:
            raise torch.OutOfMemoryError("de mentira")
        return leer(entradas, var)
    monkeypatch.setattr(e, "_leer", falla)
    monkeypatch.setattr(es, "LECTURA", 60)
    assert e.escribir(pet) == bien and e.tope == 9
    r = e.escribir(pet, hasta=time.monotonic())
    assert all(y["x"] == "" or y["x"] == "eog" for y in r) and any(y["x"] == "" for y in r)


def test_bucles_igual_que_en_la_red():
    z = np.random.default_rng(0)
    for _ in range(3000):
        b = int(z.choice([1, 2, 3, 4, 5, 6, 8, 12, 16, 24, 48]))
        f = (z.integers(0, 3, 5).tolist() + z.integers(0, 3, b).tolist() * 100)[:int(z.integers(90, 140))]
        if z.random() < 0.3:
            f[int(z.integers(0, len(f)))] = 9
        assert es.en_bucle(f) == ru.en_bucle(f)


def test_eleccion_igual_que_en_la_red():
    g = torch.Generator().manual_seed(3)
    L = torch.randn(300, 512, generator=g) * 3
    L[:, [0, 2, 3]] = -torch.inf
    sem, pos = torch.randint(-(1 << 62), 1 << 62, (300,), generator=g), torch.randint(0, 900, (300,), generator=g)
    for mu in (ru.Muestreo(), ru.Muestreo(700, 50, 64), ru.Muestreo(0, 100, 64)):
        assert torch.equal(es.elegir(L, mu, sem, pos), ru.elegir(L, mu, sem, pos))
