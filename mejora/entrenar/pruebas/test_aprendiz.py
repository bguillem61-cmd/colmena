"""La IA diminuta que aprende de verdad: que sea lo que dice, que la abra el motor y que aprenda."""

import json
from pathlib import Path

import numpy as np
import pytest

torch = pytest.importorskip("torch")
import aprendiz
from comun import servidor
from enjambre import mesa, registros
from enjambre import paquetes as pq
from entrenar import formatos as fo
from entrenar import modelos
from entrenar.plantilla import Fichero, Plantilla


@pytest.fixture(scope="module")
def sumas(tmp_path_factory):
    d = tmp_path_factory.mktemp("sumas")
    aprendiz.poner(d, "sumas")
    return d


def test_cada_una_tiene_su_vocabulario(sumas, tmp_path):
    aprendiz.poner(tmp_path, "restas")
    a, b = Fichero(sumas / "base"), Fichero(tmp_path / "base")
    t = "user\n12+34 = «cuarenta y seis»\n"
    for f, d in ((a, sumas), (b, tmp_path)):
        assert f.texto(f.fichas(t)) == t == registros.Vocabulario(d / "base").texto(f.fichas(t)) == registros.Vocabulario(d / "modelo.gguf").texto(f.fichas(t))
        assert fo.sha_fichero(d / "modelo.gguf") == json.loads((d / "man.json").read_text())["modelo"]["sha256"]
    assert a.texto(b.fichas("46")) != "46", "leer a una con el vocabulario de la otra tiene que notarse"
    ids = [{e["id"] for e in fo.leer_jsonl(sumas / f)} for f in ("banco.jsonl", "examen.jsonl")]
    assert not ids[0] & ids[1], "nada de lo que se practica sale en el examen"


def test_el_motor_contesta_lo_mismo(sumas):
    from abierto.escribir import Peticion
    from enjambre.aprender_pc import EscritorLlama

    if not (servidor.carpeta_motor() / "llama-server").exists():
        pytest.skip("falta el motor")
    man, f, es = json.loads((sumas / "man.json").read_text()), Fichero(sumas / "base"), list(fo.leer_jsonl(sumas / "examen.jsonl"))[:100]
    pl, bien = Plantilla(man, f.fichas), aprendiz.examen(sumas)[:100]
    e = EscritorLlama(sumas / "modelo.gguf", man, aprendiz.config(), {}, filas=20, max_fichas=16, largo=256, gpu=False, hilos=1)
    try:
        ys = e.escribir([Peticion(pl.entrada(x), 0, azar=False) for x in es])
    finally:
        e.cerrar()
    otra = [y["x"] == "eog" and registros.corregir(x, f.texto(y["f"])).robusta for x, y in zip(es, ys)]
    assert e.rapido and sum(a != b for a, b in zip(bien, otra)) <= 2, (sum(bien), sum(otra))


def test_aprende(tmp_path):
    """Veinte pasos del Taller, con el paso de la mesa: medido, de 58 aciertos de cada 100 a 70 o más en restas que no ha visto nunca."""
    from enjambre import ensayo_relevo as er
    from enjambre.aprender import Taller

    aprendiz.poner(tmp_path, "restas")
    a = mesa.AJUSTES | er.AJUSTES | er.APRENDE
    formas = {n: tuple(f) for n, f in modelos.tensores_peft(aprendiz.config(), "todo", 16).items()}
    t = Taller(tmp_path / "base", {"ajustes": a, "azar": "ab" * 32, "formas": formas}, json.loads((tmp_path / "man.json").read_text()), "0" * 64, fo.leer_banco(tmp_path / "banco.jsonl"), tipo="f32", aparato="cpu",
               corrector="enjambre.registros:corregir", filas=128)
    x, op = pq.plano_inicial(formas, bytes.fromhex("ab" * 32)), pq.Adam(pq.tamano(formas))
    for p in range(20):
        t.poner(x)
        cab, g = t.resolver(p, [{"j": j, "i": 32 * p + j} for j in range(32)])
        g = g / np.float32(cab["posiciones"])
        x = op.paso(x, g * np.float32(min(1.0, 1 / (float(np.linalg.norm(g)) + 1e-6))), a["lr"] * min(1, (p + 1) / 3), 2.0)
    antes, despues = (sum(aprendiz.examen(tmp_path, y)) / 4 for y in (None, x))
    assert despues > antes + 7, (antes, despues)
