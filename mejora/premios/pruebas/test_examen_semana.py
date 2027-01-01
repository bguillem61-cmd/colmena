"""El examen de una semana que contestan los que enseñan, y la nota que sale de él.

    PYTHON_CON_REASONING_GYM -m pytest -q premios/pruebas/test_examen_semana.py            sin modelo: las trampas y la cuenta
    y con LLAMA_DIR, TOKENIZER_QWEN y un Python que tenga además torch, transformers y gguf, también con llama.cpp de verdad y un modelo minúsculo (la misma forma que test_pc.py)
"""

import hashlib
import importlib.util
import json
import os
import subprocess
import sys
from pathlib import Path

import pytest

pytest.importorskip("reasoning_gym")
from abierto import examen_semana as es  # noqa: E402
from banco import gimnasio as gim  # noqa: E402
from premios import nota as pn  # noqa: E402

AZAR, N = "ab" * 32, 60
FICHA = es.RAIZ.parent / "spec" / "manifiestos" / "qwen3.6-35b-a3b.json"
ENC = {"v": 1, "red": "0x" + "a1" * 20, "semana": 3, "carrera": "c" * 64, "apunte": "d" * 64, "huella": "e" * 64, "despues": "2" * 64, "ronda": 77, "preguntas": N}


def examen(d: Path, quien: str, inventa="0.3,0.8", **cambia) -> Path:
    c = d / f"cabeza-{quien}.json"
    c.write_text(json.dumps(ENC | cambia | {"cuenta": quien}, separators=(",", ":")))
    (d / "despues.gguf").write_bytes(b"GGUF de mentira")
    assert es.main(["--cabeza", str(c), "--azar", AZAR, "--manifiesto", str(FICHA), "--despues", str(d / "despues.gguf"), "--salida", str(d / f"{quien}.jsonl"), "--inventar", inventa]) == 0
    return d / f"{quien}.jsonl"


def cambiado(ruta: Path, f) -> Path:
    ls = ruta.read_text(encoding="utf-8").splitlines()
    ls[1:] = f([json.loads(l) for l in ls[1:]])
    sal = ruta.with_name("mal.jsonl")
    sal.write_text("\n".join(l if isinstance(l, str) else es.linea_json(l) for l in ls) + "\n", encoding="utf-8")
    return sal


def test_la_cuenta_es_la_de_siempre(tmp_path):
    """Lo mismo que sale con la nota de siempre, la que prepara una persona, para las mismas respuestas."""
    from abierto import examen_grande as eg
    from comun.ficheros import guardar_jsonl, leer_jsonl, sha256_fichero
    e = examen(tmp_path, "0xana")
    suya = pn.corregir([e], AZAR)[0]
    assert suya["preguntas"] == N and suya["despues"] - suya["antes"] > 30 and suya["mejora"] > 0
    d = tmp_path / "a-mano"
    d.mkdir()
    (d / "tareas.json").write_bytes(es.TAREAS.read_bytes())
    cuantas = {"P": N, "R": 0, "E": 0, "N": 0}
    eg.escribir(d / "examen-grande.jsonl", eg.examen(bytes.fromhex(AZAR), gim.leer_tareas(es.TAREAS), cuantas, 1), {"v": 1, "ronda": 77, "firma": "", "azar": AZAR, "ensayo": True, "tareas_sha256": sha256_fichero(d / "tareas.json"), "codigo": "", "cuantas": cuantas})
    for v, x in (("base", "antes"), ("ensenado", "despues")):
        guardar_jsonl(d / "respuestas" / v / "respuestas.jsonl", [{"id": l["id"], **l[x]} for l in list(leer_jsonl(e))[1:]])
    assert pn.cuenta(d, ensayo=True)["mejora"] == suya["mejora"]


def test_se_examina_de_lo_que_se_practica():
    """La misma lista con la que se fabrican los ejercicios de las carreras (de_serie.json), con todas sus parejas y ninguna otra, y sin una sola pregunta que se haya podido practicar."""
    serie = json.loads((es.RAIZ / "datos" / "grande" / "de_serie.json").read_text(encoding="utf-8"))
    tareas = gim.leer_tareas(es.RAIZ / serie["tareas"])
    parejas = {(t, n) for t, ns in tareas.items() for n in ns}
    filas, practica = es.preguntas(AZAR, 400), gim.pedir(tareas, 400, f"practica/{AZAR}", "practica", procesos=1)
    assert {(f["t"], f["n"]) for f in filas} == parejas == {(e["tipo"], e["nivel"]) for e in practica}
    assert all(gim.apartado(f["ej"]["enunciado"]) for f in filas) and not any(gim.apartado(e["enunciado"]) for e in practica)
    assert es.preguntas(AZAR, 400) == filas  # cada puesto las fabrica otra vez


@pytest.mark.parametrize("que,f", {
    "faltan respuestas": lambda xs: xs[:-1],
    "sobran": lambda xs: [*xs, xs[0]],
    "una repetida": lambda xs: [xs[1], *xs[1:]],
    "otro orden": lambda xs: [xs[1], xs[0], *xs[2:]],
    "dice él la nota": lambda xs: [xs[0] | {"bien": True}, *xs[1:]],
    "sin lo de antes": lambda xs: [{k: v for k, v in xs[0].items() if k != "antes"}, *xs[1:]],
    "un final que no existe": lambda xs: [xs[0] | {"antes": xs[0]["antes"] | {"final": "vale"}}, *xs[1:]],
    "más larga de lo que cabe": lambda xs: [xs[0] | {"despues": xs[0]["despues"] | {"fichas": 9999}}, *xs[1:]],
    "basura": lambda xs: ["{", *xs[1:]],
    "muy anidado": lambda xs: ["[" * 100_000, *xs[1:]],
}.items())
def test_un_examen_mal_hecho_no_vale(tmp_path, que, f):
    e = examen(tmp_path, "0xana")
    bueno, malo = pn.corregir([e, cambiado(e, f)], AZAR)
    assert "no_vale" not in bueno and malo.get("no_vale"), que


def test_con_otras_preguntas_no_vale(tmp_path):
    e = examen(tmp_path, "0xana")
    a = pn.corregir([e], AZAR)[0]
    b = pn.corregir([e], "cd" * 32)[0]  # las respuestas eran de las preguntas de otra ronda: no aciertan ninguna, o no son las mismas
    assert a["mejora"] > 0 and (b.get("no_vale") or b["mejora"] == 0)
    e = examen(tmp_path, "0xeva", preguntas=30)
    assert pn.corregir([e], AZAR)[0]["preguntas"] == 30  # que sean menos lo ve cada puesto en la cabeza (interno/examenes)
    e = examen(tmp_path, "0xluis", preguntas=5)
    assert "imposible" in pn.corregir([e], AZAR)[0]["no_vale"]


def test_el_paquete_entero_lo_repite_cualquiera(tmp_path):
    import hashlib

    from enjambre import cuentas as cu
    cs = [cu.Cuenta.nueva() for _ in range(3)]
    d, firmas = tmp_path / "paquete", []
    (d / "examenes").mkdir(parents=True)
    for c, inventa in zip(cs, ("0.3,0.8", "0.3,0.8", "0.0,1.0")):
        b = examen(tmp_path, c.dir, inventa).read_bytes()
        (d / "examenes" / f"{c.dir}.jsonl").write_bytes(b)
        firmas.append({"cuenta": c.dir, "sha256": hashlib.sha256(b).hexdigest(), "firma": c.firmar(f"rv1/examen\nred: {ENC['red']}\nsemana: 3\ncarrera: {ENC['carrera']}\nsha256: {hashlib.sha256(b).hexdigest()}")})
    (d / "encargo.json").write_text(json.dumps(ENC, separators=(",", ":")))
    (d / "firmas.json").write_text(json.dumps(firmas))
    r = pn.varios(d, 77, AZAR)
    m = sorted(x["mejora"] for x in r["examenes"])
    assert r["mejora"] == m[1] < m[2] == 100_000
    (d / "firmas.json").write_text(json.dumps([firmas[0], firmas[1] | {"firma": firmas[0]["firma"]}, firmas[2]]))
    with pytest.raises(pn.NoSale, match="no lo ha firmado"):
        pn.varios(d, 77, AZAR)
    with pytest.raises(pn.NoSale, match="ronda"):
        pn.varios(d, 78, AZAR)


def test_dos_tarjetas_iguales_escriben_las_mismas_a_la_vez():
    assert [es.a_la_vez(n) for n in (1, 3, 4, 5, 8, 20, 21, 22, 23, 64)] == [1, 3, 4, 4, 8, 20, 20, 20, 20, 64]


def test_si_se_corta_sigue_por_donde_iba(tmp_path):
    """Un examen de 1.500 dura una hora. Si se apaga el ordenador, lo contestado se queda, y el examen sale igual que sin cortes."""
    pedidos, cuantas = [], 2 * es.BLOQUE + 7

    def escribe(desde, hasta, cae=False):
        pedidos.append(desde)
        if cae and desde:
            raise KeyboardInterrupt
        return [{"texto": f"r{i}", "final": "eog", "fichas": 1} for i in range(desde, hasta)]
    m = es.a_medias(tmp_path, b"la cabeza", b"el azar")
    entero = escribe(0, cuantas)
    pedidos.clear()
    with pytest.raises(KeyboardInterrupt):
        es.por_bloques(cuantas, lambda a, b: escribe(a, b, True), m, "antes")
    assert pedidos == [0, es.BLOQUE]
    pedidos.clear()
    assert es.a_medias(tmp_path, b"la cabeza", b"el azar") == m
    assert es.por_bloques(cuantas, escribe, m, "antes") == (entero, es.BLOQUE) and pedidos == [es.BLOQUE, 2 * es.BLOQUE]
    assert es.por_bloques(cuantas, escribe, m, "despues")[1] == 0  # lo de una vez no vale para la otra
    (m / "antes-0.json").write_text("[1, 2")  # a medio escribir
    assert es.por_bloques(cuantas, escribe, m, "antes") == (entero, cuantas - es.BLOQUE)
    otro = es.a_medias(tmp_path, b"la cabeza de la semana siguiente", b"el azar")
    assert otro != m and not m.exists() and es.por_bloques(cuantas, escribe, otro, "antes")[1] == 0


def test_sin_la_ficha_o_sin_lo_aprendido_no_empieza(tmp_path):
    examen(tmp_path, "0xana")
    o = ["--cabeza", str(tmp_path / "cabeza-0xana.json"), "--azar", AZAR, "--salida", str(tmp_path / "otra.jsonl"), "--inventar", "0.3,0.8"]
    mala = tmp_path / "mala.json"
    mala.write_text(json.dumps({"modelo": {}}))
    (tmp_path / "vacio.gguf").write_bytes(b"")
    for ficha, despues in ((mala, tmp_path / "despues.gguf"), (FICHA, tmp_path / "vacio.gguf")):
        with pytest.raises(SystemExit, match="no son lo que tienen que ser"):
            es.main([*o, "--manifiesto", str(ficha), "--despues", str(despues)])
    assert not (tmp_path / "otra.jsonl").exists()


# --- Con el motor de verdad ---

LLAMA, TOKENIZER = Path(os.environ.get("LLAMA_DIR", "/root/herr/llama/ubuntu-x64/llama-b13368")), Path(os.environ.get("TOKENIZER_QWEN", "/root/herr/etapa2/qwen36/tokenizer.json"))
SRC = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
con_motor = pytest.mark.skipif(not (LLAMA.is_dir() and TOKENIZER.exists() and SRC.is_dir() and all(importlib.util.find_spec(m) for m in ("torch", "transformers", "gguf"))), reason="faltan llama.cpp, el vocabulario o el Python")


@con_motor
def test_contesta_las_dos_veces_con_llama(tmp_path, monkeypatch):
    import numpy as np

    from enjambre import aprender_pc as pc
    from enjambre import paquetes as pq
    from entrenar import modelos
    pruebas = es.RAIZ / "enjambre" / "pruebas"
    subprocess.run([sys.executable, pruebas / "enano_qwen36.py", tmp_path / "hf", TOKENIZER.parent], check=True, capture_output=True)
    amb = os.environ | {"LD_LIBRARY_PATH": str(LLAMA), "PYTHONPATH": str(SRC / "gguf-py")}
    subprocess.run([sys.executable, SRC / "convert_hf_to_gguf.py", tmp_path / "hf", "--no-mtp", "--outtype", "bf16", "--outfile", tmp_path / "bf16.gguf"], check=True, capture_output=True, env=amb)
    subprocess.run([LLAMA / "llama-quantize", tmp_path / "bf16.gguf", tmp_path / "enano.gguf", "Q4_K_M", "2"], check=True, capture_output=True, env=amb)
    base = pc.preparar_base(tmp_path / "enano.gguf", tmp_path / "trabajo/base")
    conf = json.loads((base / "config.json").read_text())
    formas = {n: tuple(f) for n, f in modelos.tensores_peft(conf, "todo", 16).items()}
    plano = np.random.default_rng(1).normal(0, 0.02, pq.tamano(formas)).astype(np.float32)
    lora = pc.anadido_gguf(plano, formas, conf, 16, tmp_path / "despues.gguf")
    c = tmp_path / "cabeza.json"
    c.write_text(json.dumps(ENC | {"preguntas": 4, "cuenta": "0xana"}, separators=(",", ":")))
    monkeypatch.setattr(es, "TOPE", 48)  # el modelo es al azar y no acaba nunca
    from abierto import examen_grande as eg
    monkeypatch.setattr(eg, "TOPE", 48)
    salidas = []
    for i in range(2):
        s = tmp_path / f"sale{i}.jsonl"
        assert es.main(["--cabeza", str(c), "--azar", AZAR, "--modelo", str(tmp_path / "enano.gguf"), "--manifiesto", str(FICHA), "--motor", str(LLAMA), "--despues", str(lora), "--trabajo", str(tmp_path / "trabajo"), "--salida", str(s), "--cpu", "--filas", "2"]) == 0
        salidas.append(s.read_bytes())
    xs = [json.loads(l) for l in salidas[0].splitlines()[1:]]
    assert salidas[0] == salidas[1]  # sin azar: sale igual
    assert len(xs) == 4 and all(x[v]["texto"] and 0 < x[v]["fichas"] <= 48 for x in xs for v in ("antes", "despues"))
    assert any(x["antes"]["texto"] != x["despues"]["texto"] for x in xs)  # lo aprendido se está usando
    assert "no_vale" not in pn.corregir([tmp_path / "sale0.jsonl"], AZAR, ensayo=True)[0]


def test_en_cualquier_ordenador_salen_las_mismas_preguntas():
    """Cada puesto las fabrica otra vez para corregir: si en uno salieran distintas, ningún examen le cuadraría. El 31-12-2026, iguales en cinco máquinas de cinco países, con Python 3.12 y 3.13."""
    q = es.preguntas("ab" * 32, 1500)
    por = {}
    for i, x in enumerate(q):
        por.setdefault(i // 100, hashlib.sha256()).update(json.dumps(x, sort_keys=True, ensure_ascii=False).encode())
    assert len(q) == 1500 and hashlib.sha256(json.dumps(q, sort_keys=True, ensure_ascii=False).encode()).hexdigest() == "036eb7cb743dad5d8697fc79748ad033de285fbede1d99f4b97866946cbd6bca", str({k: h.hexdigest()[:8] for k, h in por.items()})
