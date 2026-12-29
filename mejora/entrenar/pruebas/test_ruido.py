"""Todos los números de comprobación de spec/MOTOR.md (sección 3), en numpy y en PyTorch.

valores_go.json lo ha escrito el programa en Go (sorteo.SemillaIntento y sobre.Cerrar) para datos sin significado.
"""

import base64
import hashlib
import json
import math
from pathlib import Path

import numpy as np
import pytest
import torch

from comun import muestreo as mu
from comun import sorteo
from entrenar import ruido as r

ENTRADA = [2, 105, 2364, 107, 106, 107, 105, 4368, 107]
CON_MARCA = [76, 323, 668, 278, 170, 461, 837, 799, 834, 663, 171, 631, 277, 436, 465, 544, 289, 65, 102, 295, 505, 643, 903, 697]
SIN_MARCA = [119, 117, 84, 480, 79, 670, 110, 557, 246, 434, 446, 99, 154, 291, 755, 314, 533, 782, 499, 596, 774, 208, 421, 53]


def tensor(x):
    return torch.as_tensor(x, dtype=torch.int64)


def mentira(v):
    """Modelo de mentira de la especificación."""
    i = np.arange(v, dtype=np.int64)
    return lambda f: (((i * 7919 + f[-1] * 104729) % 10007) / 1000).astype(np.float32)


def test_philox():
    assert r.philox((0, 0, 0, 0), (0, 0)) == (0x6627E8D5, 0xE169C58D, 0xBC57AC4C, 0x9B00DBD8)
    c = r.philox(tuple(tensor([0]) for _ in range(4)), (0, 0))
    assert [int(x) for x in c] == [0x6627E8D5, 0xE169C58D, 0xBC57AC4C, 0x9B00DBD8]


@pytest.mark.parametrize("caja", [np.asarray, tensor])
def test_ruidos(caja):
    for clave, v in ((r.CLAVE_A, -0.465785544), (r.CLAVE_B, 1.395693985)):
        assert float(r.g_clave(clave, (10, 20, 30, 40), caja([262143]))[0]) == pytest.approx(v, abs=1e-6)
    for (s, p, i), v in (((0, 0, 0), 0.352944997), ((1, 1, 0), 1.741158333),
                         ((0x0123456789ABCDEF, 511, 262143), 0.339772992), ((-1, 7, 106), 0.328473498)):
        assert float(r.g_semilla(s, p, caja([i]))[0]) == pytest.approx(v, abs=1e-6)


@pytest.mark.parametrize("caja", [None, tensor])
def test_respuestas_de_referencia(caja):
    m = r.Muestreo(1000, 100, 64)
    y, fin, l = r.generar_lento(mentira(1000), ENTRADA, 24, m, 10, marca=True, tensor=caja)
    assert (y, fin, l) == (CON_MARCA, "largo", "ssssAAABAAABAAAABAAAAABA")
    y, _, l = r.generar_lento(mentira(1000), ENTRADA, 24, m, 123456789, tensor=caja)
    assert y == SIN_MARCA and set(l) == {"s"}


@pytest.mark.parametrize("caja", [None, tensor])
def test_contextos_repetidos(caja):
    """min_p = 0,0001 no cabe en milésimas: con tres fichas equivale a no cortar."""
    y, _, l = r.generar_lento(mentira(3), [2, 1, 0], 60, r.Muestreo(1000, 0, 64), -5, marca=True, tensor=caja)
    assert "".join(map(str, y)) == "101010101010101010101010101010110101102010101010101010101011"
    assert l == "s" * 32 + "AAA" + "ssss" + "AAAA" + "s" * 17


def test_por_lotes_igual_que_ficha_a_ficha():
    m = r.Muestreo(1000, 100, 64)
    f, y = list(ENTRADA), []
    for _ in range(24):
        L = torch.from_numpy(mentira(1000)(f))[None].repeat(3, 1)
        t = r.elegir(L, m, tensor([123456789, 5, -7]), tensor([len(f) - 1] * 3))
        assert t.tolist()[1:] == [r.elegir_np(L[0].numpy(), m, s, len(f) - 1) for s in (5, -7)]
        y.append(int(t[0]))
        f.append(y[-1])
    assert y == SIN_MARCA


def test_azar_numpy_igual_que_torch():
    g = np.random.default_rng(0)
    s, p, i = (g.integers(-(2**63), 2**63 - 1, 5000), g.integers(0, 4096, 5000), g.integers(0, 262144, 5000))
    a, b = r.g_semilla(s, p, i), r.g_semilla(tensor(s), tensor(p), tensor(i)).numpy()
    assert np.abs(a - b).max() < 1e-12


def test_igual_que_la_version_de_comun():
    """La carpeta comun/ tiene otra versión, escrita aparte. Las dos tienen que dar lo mismo."""
    from comun import muestreo as otra
    g = np.random.default_rng(1)
    for _ in range(300):
        s, p, i = int(g.integers(-(2**63), 2**63 - 1)), int(g.integers(0, 4096)), int(g.integers(0, 262144))
        assert float(r.g_semilla(s, p, i)) == pytest.approx(otra.g_semilla(s, p, i), abs=1e-9)


def test_empates_y_prohibidas():
    """Con logits muy redondeados hay muchos empates: gana siempre la ficha de número menor."""
    g = np.random.default_rng(2)
    m = r.Muestreo(1000, 100, 64)
    L = np.round(g.normal(0, 0.4, (40, 3000)) * 4) / 4
    proh = [0, 5, 77]
    T = torch.from_numpy(L.astype(np.float32)).clone()
    T[:, proh] = -math.inf
    ids, z, dentro, _ = r.candidatos(T, m)
    sem = tensor(g.integers(-(2**63), 2**63 - 1, 40))
    t = r.elegir(T, m, sem, tensor([9] * 40))
    for k in range(40):
        a, za, _ = r.candidatos_np(L[k], m, proh)
        assert ids[k][dentro[k]].tolist() == a.tolist() and np.allclose(z[k][dentro[k]].numpy(), za)
        assert int(t[k]) == r.elegir_np(L[k], m, int(sem[k]), 9, proh)
    t0 = r.elegir(T, r.Muestreo(0, 100, 64), sem, tensor([9] * 40))
    assert t0.tolist() == [r.elegir_np(L[k], r.Muestreo(0, 100, 64), 0, 9, proh) for k in range(40)]


def test_sin_opciones():
    assert r.elegir(torch.full((1, 9), -math.inf), r.Muestreo(), tensor([1]), tensor([1])).tolist() == [-1]
    assert r.elegir_np(np.full(9, -np.inf), r.Muestreo(), 1, 1) == -1


def test_bucle():
    assert r.en_bucle([1, 2, 3] * 32) and r.en_bucle([9] + [4] * 96)
    assert not r.en_bucle([1, 2, 3] * 31) and not r.en_bucle(list(range(96))) and not r.en_bucle([4] * 95 + [1])
    for b in range(1, 26):  # también los bloques que no dividen a 96, y a la vez que en mejora/comun
        y = [-1] + [i % b for i in range(200)]
        ve = [next((n for n in range(len(y) + 1) if f(y[:n])), None) for f in (r.en_bucle, mu.en_bucle)]
        assert ve == [1 + (95 + b) // b * b if b <= 24 else None] * 2, b


GO = json.loads((Path(__file__).parent / "valores_go.json").read_text())


def test_semillas_como_go():
    assert len(GO["semillas"]) == 54
    for c in GO["semillas"]:
        t = {c["t"]: bytes.fromhex(c["z"])}
        assert r.semilla_intento(c["e"], c["m"], (c["t"], c["n"], c["j"]), t, c["a"]) == c["s"]
    x = hashlib.sha256(b"x").digest()
    assert sorteo.semilla_intento("e1", "00" * 31 + "ff", 5, x, "0x" + "22" * 20, 3, 0) == 641490770329102165
    with pytest.raises(KeyError):  # sin el azar del turno no hay semilla
        r.semilla_intento("e1", "00" * 32, (6, "0x" + "22" * 20, 3), {5: x}, 0)


def test_firmas_como_go():
    from entrenar import firma, formatos

    assert firma.keccak256(b"").hex() == "c5d2460186f7233c927e7db2dcc703c0e500b653ca82273b7bfad8045d85a470"
    assert firma.keccak256(b"a" * 300) != firma.keccak256(b"a" * 299)
    for c in GO["sobres"]:
        quien, cuerpo = firma.abrir_sobre(c["sobre"], "recibo")
        assert quien == c["quien"] and json.loads(cuerpo)["tareas"][0]["e"] == "e1"
        otro = json.loads(cuerpo) | {"turno": 9}
        falso = c["sobre"] | {"c": base64.urlsafe_b64encode(formatos.linea(otro).encode()).decode().rstrip("=")}
        try:  # un cuerpo cambiado sale firmado por otra dirección, o la firma no vale
            assert firma.abrir_sobre(falso, "recibo")[0] != c["quien"]
        except ValueError:
            pass
        with pytest.raises(ValueError):
            firma.abrir_sobre(c["sobre"], "nodo")


def test_leer_recibos_y_ficheros(tmp_path):
    from entrenar import formatos as fo

    m = json.loads(base64.urlsafe_b64decode(GO["sobres"][0]["sobre"]["c"] + "=="))["manifiesto"]
    propio = {"e": "e1", "t": [7, fo.CERO, 0], "m": m, "r": [{"f": [1, 2], "x": "eog"}]}
    fo.guardar_jsonl(tmp_path / "a.jsonl", [GO["sobres"][0]["sobre"], {"sobre": GO["sobres"][1]["sobre"]}, propio])
    r_ = fo.leer_intentos(tmp_path, m)
    assert r_["e1", (5, GO["sobres"][0]["quien"], 0)] == [{"f": [9, 8, 7], "x": "eog"}, {"f": [5], "x": "largo"}]
    assert ("e1", (6, GO["sobres"][1]["quien"], 1)) in r_ and r_["e1", (7, fo.CERO, 0)][0]["f"] == [1, 2] and len(r_) == 3
    with pytest.raises(ValueError, match="otro modelo"):
        fo.leer_intentos(tmp_path, "00" * 32)
    malas = [[], None, [{"f": [-1], "x": "eog"}], [{"f": [1.5], "x": "eog"}], [{"f": [1] * 1025, "x": "largo"}], [{"f": [1], "x": "otro"}], [3]]
    fo.guardar_jsonl(tmp_path / "b.jsonl", [propio | {"t": [100 + i, fo.CERO, 0], "r": r} for i, r in enumerate(malas)])
    assert len(fo.leer_intentos(tmp_path, m)) == 3  # cuentan como no entregadas
