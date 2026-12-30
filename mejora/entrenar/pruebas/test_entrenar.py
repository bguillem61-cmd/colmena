"""Los dos entrenadores repiten exactamente, aprenden lo que se les enseña y nunca usan como objetivo la ficha de otro."""

import contextlib
import json
import os
import subprocess
import sys
from pathlib import Path

import numpy as np
import pytest
import torch

import diminuto as di
from entrenar import entrenar as en
from entrenar import formatos as fo
from entrenar import grpo
from entrenar import modelo as mo
from entrenar import repasar as re_
from entrenar import ruido as ru
from entrenar.intentos_gpu import generar_lote
from entrenar.plantilla import Plantilla

MAN = di.MANIFIESTO
AZAR = "5a" * 32
TURNOS = {1: b"t" * 32}
MU = ru.Muestreo.de_manifiesto(MAN)
MEJORA = Path(en.__file__).resolve().parent.parent


@pytest.fixture(scope="module")
def preparado(tmp_path_factory):
    """Datos hechos por el propio modelo de mentira, y sus ficheros."""
    d = tmp_path_factory.mktemp("entreno")
    c = di.crear(d / "base")
    (d / "man.json").write_text(json.dumps(MAN | {"modelo": MAN["modelo"] | {"origen": "solo-pruebas"}}))
    (d / "turnos.json").write_text(json.dumps({str(t): z.hex() for t, z in TURNOS.items()}))
    sha = fo.sha_fichero(d / "man.json")
    m = mo.cargar_base(c, "bf16")
    sal, pl = mo.Salida(m), Plantilla(MAN, di.Letras.fichas)
    es = [di.ejercicio(i) for i in range(12)]
    xs = [pl.entrada(e) for e in es]
    t = (1, fo.CERO, 0)
    sem = [[ru.semilla_intento(e["id"], sha, t, TURNOS, a) for a in range(4)] for e in es]
    ys = generar_lote(m, sal, xs, sem, 24, MU, MAN["fin"], MAN["prohibidas"])
    filas = []
    for e, x, ss, rs in zip(es, xs, sem, ys):
        for a, (s, y) in enumerate(zip(ss, rs)):
            v = re_.revisar_lote(m, sal, [(x, {"f": y["f"], "x": "eog"}, s)], MU, MAN["fin"], MAN["prohibidas"])[0]["v"]
            filas.append({"e": e["id"], "t": t, "a": a, "x": x, "y": y["f"], "v": v, "tipo": "acierto", "semilla": s})
    fo.guardar_jsonl(d / "datos.jsonl", [{k: x for k, x in f.items() if k != "semilla"} for f in filas])
    return d, filas


def correr(d: Path, salida: str, *extra) -> dict:
    o = [sys.executable, "-m", "entrenar.entrenar", "--base", str(d / "base"), "--manifiesto", str(d / "man.json"), "--datos",
         str(d / "datos.jsonl"), "--turnos", str(d / "turnos.json"), "--azar", AZAR, "--salida", str(d / salida), "--cpu", "--hilos", "1",
         "--aparte", "4", "--filas-paso", "4", "--lr", "3e-3", "--subida", "2", "--vueltas", "4", *extra]
    r = subprocess.run(o, capture_output=True, text=True, timeout=600, cwd=MEJORA, env=os.environ | {"PYTHONDONTWRITEBYTECODE": "1"})
    assert r.returncode == 0, r.stderr[-2000:]
    return json.loads((d / salida / "resultado.json").read_text())


def test_control_dos_ejecuciones_iguales(preparado):
    d, _ = preparado
    a, b = correr(d, "uno"), correr(d, "dos")
    assert a["sha256_anadido"] == b["sha256_anadido"] and a["cadena"] == b["cadena"]
    pasos = [json.loads(l) for l in (d / "uno" / "pasos.jsonl").read_text().splitlines()]
    vuelta = len(pasos) // 4  # las mismas filas en la primera vuelta y en la última
    media = lambda ps: sum(p["perdida"] * p["fichas"] for p in ps) / sum(p["fichas"] for p in ps)
    assert media(pasos[-vuelta:]) < 0.9 * media(pasos[:vuelta])
    assert a["objetivos_distintos_del_repaso"] < 0.03 * a["posiciones"]  # ruido de bf16 al cambiar el tamaño del lote
    s = correr(d, "solo-mlp", "--objetivos", "mlp", "--r", "8", "--azar", "5b" * 32, "--vueltas", "1")
    from safetensors.torch import load_file
    t = load_file(d / "solo-mlp" / "anadido" / "adapter_model.safetensors")
    assert {n: tuple(x.shape) for n, x in t.items()} == mo.tensores_peft(di.config(), "mlp", 8) and s["ajustes"]["alfa"] == 16
    t = load_file(d / "uno" / "anadido" / "adapter_model.safetensors")
    assert {n: tuple(x.shape) for n, x in t.items()} == mo.tensores_peft(di.config(), "todo")
    assert s["sha256_anadido"] != a["sha256_anadido"]


def test_objetivo_propio_aunque_cambien_la_respuesta(preparado):
    """Una ficha cambiada en la respuesta queda como contexto, pero el objetivo de esa posición no cambia."""
    d, filas = preparado
    m = mo.cargar_base(d / "base", "bf16")
    sal = mo.Salida(m)
    f = next(f for f in filas if len(f["y"]) > 8 and f["y"][4] != 77)
    buenas, malas = [dict(f)], [f | {"y": [t if k != 4 else 77 for k, t in enumerate(f["y"])]}]
    en.objetivos_propios(m, sal, buenas, MU, MAN["prohibidas"], "cpu", 64)
    n, distintas = en.objetivos_propios(m, sal, malas, MU, MAN["prohibidas"], "cpu", 64)
    assert buenas[0]["o"][:5] == malas[0]["o"][:5] == f["v"][:5] and malas[0]["o"][4] != 77
    assert n == len(f["y"]) + 1 and distintas == sum(a != b for a, b in zip(malas[0]["o"], f["v"]))


def test_el_final_se_ensena(preparado):
    """La posición en la que termina la respuesta es una más, y su objetivo es la ficha de terminar."""
    d, filas = preparado
    m = mo.cargar_base(d / "base", "bf16")
    fs = [dict(f) for f in filas]
    en.objetivos_propios(m, mo.Salida(m), fs, MU, MAN["prohibidas"], "cpu", 64)
    assert all(len(f["o"]) == len(f["y"]) + 1 for f in fs) and any(f["o"][-1] in MAN["fin"] for f in fs)
    assert en.posiciones({"y": [1, 2], "fin": False}) == 2


def test_perdida_solo_dentro_del_conjunto(preparado):
    """Con objetivos sorteados del propio modelo, el empujón medio dentro del conjunto es cero; contra todo el vocabulario, no."""
    g = torch.Generator().manual_seed(0)
    L = (torch.randn(1, 400, generator=g) * 2).requires_grad_()
    ids, z, dentro, _ = ru.candidatos(L.detach(), MU)
    p = torch.softmax(torch.where(dentro, z, torch.full_like(z, -1e30)), -1).float()
    lp = mo.log_en_conjunto(L.gather(-1, ids), dentro, 1.0)
    empuje, = torch.autograd.grad((p * torch.where(dentro, lp, torch.zeros_like(lp))).sum(), L, retain_graph=True)
    assert empuje.abs().max() < 1e-6
    completo, = torch.autograd.grad((p * torch.log_softmax(L, -1).gather(-1, ids)).sum(), L)
    assert completo.gather(-1, ids)[dentro].sum() > 0.05  # empuja hacia el conjunto aunque no haya nada que aprender


CORTAS = MAN | {"fin": [1, 106, *range(300, 400)]}  # respuestas cortas: muchas formas de terminar


def grpo_diminuto(base, pasos=14, **kw):
    es = {e["id"]: e for e in map(di.ejercicio, range(6))}
    pl = Plantilla(MAN, di.Letras.fichas)
    m = mo.cargar_base(base, "bf16")
    sal = mo.Salida(m)
    m = mo.poner_anadido(m, "todo", bytes.fromhex(AZAR))
    azar = bytes.fromhex(AZAR)
    orden = grpo.orden_ejercicios(es, azar, pasos * 3)
    diario, cadena = grpo.entrenar(m, sal, es, orden, {i: pl.entrada(e) for i, e in es.items()}, di.Letras.texto, di.corregir_bajas, "ab" * 32,
                                   azar, MU, CORTAS, "cpu", pasos=pasos, ejercicios=3, respuestas=8, subida=2, aviso=lambda s: None,
                                   **({"lr": 3e-3, "max_fichas": 24, "maximo": 1024} | kw))
    return diario, cadena, {n: p.detach().clone() for n, p in mo.parametros(m).items()}


@pytest.mark.parametrize("conf", [None, di.config_qwen35(vocab=di.VOCAB)], ids=["gemma4", "qwen35"])
def test_ahorrar_memoria_no_cambia_un_bit(tmp_path, conf):
    """Volver a calcular cada capa al aprender da los mismos gradientes, bit a bit, y guarda mucho menos."""
    mo.fijar_todo_repetible(1)
    m = mo.poner_anadido(mo.cargar_base(di.crear(tmp_path, conf=conf), "bf16"), "todo", b"a" * 32)
    ps, ids, r = mo.parametros(m), torch.arange(10, 90)[None], []
    with torch.no_grad():
        for n, p in ps.items():
            if ".lora_B." in n:
                p.copy_(torch.from_numpy(mo.inicio_a(b"B", n, tuple(p.shape))))
    for ahorra in (True, False):
        guardado = {}

        def mirar(t):
            guardado[t.untyped_storage()._cdata] = t.untyped_storage().nbytes()
            return t

        with torch.autograd.graph.saved_tensors_hooks(mirar, lambda t: t), mo.ahorrando_memoria(m) if ahorra else contextlib.nullcontext():
            h = mo.oculto(m, ids, use_cache=False).last_hidden_state
        assert not any(c.training for c in m.modules())
        (h.float() ** 2).sum().backward()
        r.append(([h.detach(), *(p.grad.clone() for p in ps.values())], sum(guardado.values())))
        m.zero_grad()
    assert all(torch.equal(a, b) for a, b in zip(r[0][0], r[1][0])) and r[0][0][1].abs().sum() > 0
    assert r[0][1] < 0.3 * r[1][1]


def test_grpo_repite_y_mejora(preparado):
    """Ejercicios solo con cifras y signos. Dos ejecuciones, mismos bits; y los aciertos suben."""
    d, _ = preparado
    mo.fijar_todo_repetible(1)
    a, ca, pa = grpo_diminuto(d / "base")
    b, cb, pb = grpo_diminuto(d / "base")
    assert ca == cb and all(torch.equal(pa[n], pb[n]) for n in pa)
    quitar = ("segundos_escribir", "segundos_aprender")
    assert [{k: v for k, v in x.items() if k not in quitar} for x in a] == [{k: v for k, v in x.items() if k not in quitar} for x in b]
    ini, fin = (sum(x["aciertos"] for x in t) / 4 for t in (a[:4], a[-4:]))
    print("aciertos", ini, "->", fin, "cambiadas", [round(x["cambiadas"], 3) for x in a])
    assert fin > ini + 0.4 and any(x["grupos_utiles"] for x in a) and max(x["kl"] for x in a) > 0
    assert max(x["cambiadas"] for x in a) < 0.05  # al releer, casi siempre elige la misma ficha que escribió


def test_grpo_sin_grupos_utiles(preparado):
    """Si un grupo entero está mal no enseña nada: el modelo no cambia, pero el paso queda en la cadena."""
    d, _ = preparado
    ini = grpo_diminuto(d / "base", pasos=0)[2]
    viejo, di.corregir_bajas = di.corregir_bajas, lambda e, t: di.Nota(False)
    try:
        diario, _, ps = grpo_diminuto(d / "base", pasos=1)
    finally:
        di.corregir_bajas = viejo
    assert diario[0]["grupos_utiles"] == 0 and diario[0]["norma"] == 0 and all(torch.equal(ini[n], ps[n]) for n in ps)


def test_ventajas():
    assert grpo.ventajas([1, 1, 1]) == [0, 0, 0] == grpo.ventajas([0, 0, 0])
    v = grpo.ventajas([1, 0, 0, 0, 0, 0, 0, 0])
    assert sum(v) == pytest.approx(0) and v[0] == pytest.approx(2.4749, abs=1e-3) and v[1] < 0


def test_orden_de_ejercicios():
    o = grpo.orden_ejercicios([str(i) for i in range(10)], b"a" * 32, 25)
    assert sorted(o[:10]) == sorted(o[10:20]) and o[:10] != o[10:20] and len(o) == 25
    assert o != grpo.orden_ejercicios([str(i) for i in range(10)], b"b" * 32, 25)


def test_ritmo():
    r = [en.ritmo(p, 160, 1e-4, 10) for p in range(160)]
    assert r[0] == pytest.approx(1e-5) and r[9] == r[10] == pytest.approx(1e-4) and max(r) == pytest.approx(1e-4)
    assert all(a >= b for a, b in zip(r[10:], r[11:])) and 0 < r[-1] < 1e-7


def test_separar_por_ejercicio(preparado):
    _, filas = preparado
    a, b = en.separar(filas, b"x" * 32, 6)
    assert len(b) >= 6 and len(a) + len(b) == len(filas) and not {f["e"] for f in a} & {f["e"] for f in b}


def test_inicio_publico():
    a = mo.inicio_a(b"1", "n", (16, 1536))
    assert np.array_equal(a, mo.inicio_a(b"1", "n", (16, 1536))) and not np.array_equal(a, mo.inicio_a(b"2", "n", (16, 1536)))
    assert abs(a).max() <= 1536**-0.5 and a.std() == pytest.approx(1536**-0.5 / 3**0.5, rel=0.02)


def test_sin_filas_no_hay_entrenamiento(preparado):
    """Un entrenamiento vacío «sale bien» y da siempre el mismo sha256: no puede parecer un resultado."""
    d, filas = preparado
    una = [{k: x for k, x in filas[0].items() if k != "semilla"}]
    for n, fs in (("nada", []), ("una", una)):  # con una sola, al apartarla no queda ninguna
        fo.guardar_jsonl(d / f"{n}.jsonl", fs)
        with pytest.raises(AssertionError, match="no hay filas suficientes"):
            correr(d, "mal", "--datos", str(d / f"{n}.jsonl"))
        assert not (d / "mal" / "resultado.json").exists()


def test_no_mezcla_placebo(preparado):
    d, filas = preparado
    fo.guardar_jsonl(d / "p.jsonl", [{k: x for k, x in f.items() if k != "semilla"} | {"tipo": "placebo"} for f in filas])
    with pytest.raises(AssertionError, match="placebo"):
        correr(d, "mal", "--datos", str(d / "p.jsonl"))
