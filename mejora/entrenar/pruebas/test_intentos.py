"""Los intentos por lotes son los mismos que saldrían ficha a ficha, y el repaso da la nota de la especificación."""

import numpy as np
import pytest
import torch

from comun import muestreo as otra

import diminuto as di
from entrenar import modelo as mo
from entrenar import repasar as re_
from entrenar import ruido as ru
from entrenar.intentos_gpu import generar_lote
from entrenar.plantilla import Plantilla

MAN = di.MANIFIESTO
MU = ru.Muestreo.de_manifiesto(MAN)
SHA = "ab" * 32
TURNOS = {7: b"z" * 32}
NODO = "0x" + "00" * 20


@pytest.fixture(scope="module", params=["gemma4", "qwen35"])
def base(request, tmp_path_factory):
    c = di.crear(tmp_path_factory.mktemp("diminuto"), conf=di.config_qwen35(vocab=di.VOCAB) if request.param == "qwen35" else None)
    m = mo.cargar_base(c, "f32")
    m.carpeta_prueba = c
    return m, mo.Salida(m)


def paso_a_paso(m, sal):
    def f(todas):
        with torch.inference_mode():
            return sal(mo.oculto(m, torch.tensor([todas]), use_cache=False).last_hidden_state[0, -1]).double().numpy()
    return f


def entradas(n):
    pl = Plantilla(MAN, di.Letras.fichas)
    return [pl.entrada(di.ejercicio(3 ** i)) for i in range(n)]


def test_lote_igual_que_ficha_a_ficha(base):
    """Con enunciados de largos distintos, ventana corta ya superada y filas que terminan antes que otras."""
    m, sal = base
    xs = entradas(5)
    assert len({len(x) for x in xs}) > 1
    sem = [[ru.semilla_intento(f"e{i}", SHA, (7, NODO, 0), TURNOS, a) for a in range(4)] for i in range(5)]
    r = generar_lote(m, sal, xs, sem, 40, MU, MAN["fin"], MAN["prohibidas"])
    f, finales = paso_a_paso(m, sal), set()
    for x, ss, ys in zip(xs, sem, r):
        for s, y in zip(ss, ys):
            uno, fin, _ = ru.generar_lento(f, x, 40, MU, s, MAN["fin"], MAN["prohibidas"])
            assert (y["f"], y["x"]) == (uno, fin)
            finales.add(fin)
            assert not set(y["f"]) & {*MAN["prohibidas"], *MAN["fin"]}
    assert "largo" in finales


def test_repaso(base):
    m, sal = base
    xs = entradas(4)
    sem = [[ru.semilla_intento(f"e{i}", SHA, (7, NODO, 1), TURNOS, a) for a in range(2)] for i in range(4)]
    r = generar_lote(m, sal, xs, sem, 30, MU, MAN["fin"], MAN["prohibidas"])
    filas = [(x, y, s) for x, ss, ys in zip(xs, sem, r) for s, y in zip(ss, ys)]
    for (x, y, s), v in zip(filas, re_.revisar_lote(m, sal, filas, MU, MAN["fin"], MAN["prohibidas"])):
        assert v["suma_m"] <= 1 and v["marca"] == "" and v["iguales"] == len(y["f"]) + (y["x"] == "eog")
        assert v["v"][:len(y["f"])] == y["f"] and re_.apto(v, y["x"], MU, MAN["umbrales"])
    x, y, s = filas[0]
    malo = {"f": [t if k != 5 else (t + 9) % 100 + 10 for k, t in enumerate(y["f"])], "x": y["x"]}
    v = re_.revisar_lote(m, sal, [(x, malo, s), (x, y, s + 1)], MU, MAN["fin"], MAN["prohibidas"])
    assert v[0]["suma_m"] > 0 and not re_.apto(v[0], y["x"], MU, MAN["umbrales"])  # ficha cambiada
    assert not re_.apto(v[1], y["x"], MU, MAN["umbrales"])  # semilla equivocada


def test_repaso_con_los_numeros_de_la_especificacion():
    """El ejemplo sin marca de spec/MOTOR.md, y las mismas cuentas con la versión lenta de comun/ si está."""
    ent = [2, 105, 2364, 107, 106, 107, 105, 4368, 107]
    i = np.arange(1000, dtype=np.int64)
    fila = lambda f: (((i * 7919 + f[-1] * 104729) % 10007) / 1000).astype(np.float32)
    y, fin, _ = ru.generar_lento(fila, ent, 24, MU, 123456789)
    g = np.random.default_rng(3)
    for cambio in (None, 10, 3):
        yy = list(y)
        if cambio is not None:
            yy[cambio] = int(g.integers(0, 1000))
        L = torch.from_numpy(np.stack([fila(ent + yy[:t]) for t in range(24)]))
        v = re_.revisar_logits(L, yy, fin, 123456789, len(ent), MU, [999], [])
        assert (v["suma_m"] == 0) == (cambio is None)
        o = otra.revisar(lambda f: sorted(enumerate(fila(f).tolist()), key=lambda c: (-c[1], c[0]))[:80], ent, yy, fin,
                         otra.Muestreo(1000, 100, 64, 123456789), [999])
        assert v["suma_m"] == pytest.approx(o.suma_m * 1000, abs=1) and v["suma_w"] == pytest.approx(o.suma_w * 1000, abs=1)
        assert v["max_d"] == pytest.approx(o.max_d * 1000, abs=1) and v["marca"] == o.marca and v["iguales"] == o.iguales


def test_final_falso():
    """Quien dice que ha terminado cuando no tocaba queda marcado."""
    L = torch.zeros(2, 50) - 9.0
    L[:, 7] = 5.0
    v = re_.revisar_logits(L, [7], "eog", 1, 3, MU, [1], [])
    assert v["marca"] == "fin" and v["max_d"] > 1000
    v = re_.revisar_logits(L[:1], [7], "largo", 1, 3, MU, [1], [])
    assert v["marca"] == "" and v["suma_m"] == 0 and v["v"] == [7]
    v = re_.revisar_logits(L[:1], [7], "largo", 1, 3, MU, [1], [7])
    assert v["marca"] == "prohibida"


def test_carga_exacta(base):
    """La carga propia (solo texto, sin copiar a memoria) da los mismos números que el modelo de Transformers."""
    from safetensors.torch import load_file
    from transformers import AutoConfig

    m, sal, carpeta = *base, base[0].carpeta_prueba
    otro = type(m)(AutoConfig.from_pretrained(carpeta).get_text_config()).float().eval()
    pesos = {k.replace("model.language_model.", "model."): v.float() for k, v in load_file(carpeta / "model.safetensors").items()}
    faltan = otro.load_state_dict(pesos, strict=False)
    assert faltan.missing_keys == ["lm_head.weight"] and not faltan.unexpected_keys
    ids = torch.tensor([entradas(3)[2] * 3])
    a, b = sal(mo.oculto(m, ids, use_cache=False).last_hidden_state), otro(input_ids=ids, use_cache=False).logits
    assert torch.allclose(a, b, atol=2e-5) and torch.isfinite(a).all()


def test_respuestas_imposibles(base):
    """Lo que mande un desconocido no puede tumbar el repaso: se marca como malo sin calcular nada."""
    m, sal = base
    x = entradas(1)[0]
    bucle = [7, 8] * 48
    malos = [([10, 99999], "eog"), ([10, 106, 11], "eog"), ([*bucle, 7], "largo"), (bucle, "eog"), ([10, 11], "bucle")]
    vs = re_.revisar_lote(m, sal, [(x, {"f": f, "x": q}, 1) for f, q in [*malos, ([10], "largo")]], MU, MAN["fin"], MAN["prohibidas"])
    assert [v["marca"] for v in vs[:5]] == ["prohibida", "fin", "fin", "fin", "fin"]
    assert all(re_.veredicto(v, MU, MAN["umbrales"]) == "mal" and not re_.apto(v, "eog", MU, MAN["umbrales"]) for v in vs[:5])
    assert vs[5]["n"] == 1 and vs[5]["v"] and re_.imposible(bucle, "bucle", MAN["fin"], 512) == ""
