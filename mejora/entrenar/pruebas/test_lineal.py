"""Las cuentas propias de la atención lineal dan lo mismo que las de Transformers, también al aprender."""

import importlib.util
import sys

import pytest
import torch

from entrenar import lineal


@pytest.fixture(scope="module")
def suyas():
    """Una copia del módulo de Transformers a la que nadie ha cambiado nada."""
    s = importlib.util.find_spec("transformers.models.qwen3_5.modeling_qwen3_5")
    s2 = importlib.util.spec_from_file_location("transformers.models.qwen3_5.copia_para_pruebas", s.origin)
    m = sys.modules[s2.name] = importlib.util.module_from_spec(s2)
    s2.loader.exec_module(m)
    return m


def datos(filas, fichas, cabezas=4, dk=16, dv=12, semilla=0):
    g = torch.Generator().manual_seed(semilla)
    n = lambda *f: torch.randn(*f, generator=g)
    d = -torch.nn.functional.softplus(n(filas, fichas, cabezas)) * torch.tensor([0.01, 0.1, 1.0, 12.0])[:cabezas]
    return {"query": n(filas, fichas, cabezas, dk), "key": n(filas, fichas, cabezas, dk), "value": n(filas, fichas, cabezas, dv), "g": d,
            "beta": torch.sigmoid(n(filas, fichas, cabezas))}


@pytest.mark.parametrize("fichas", [1, 5, 63, 64, 65, 200])
def test_frase(suyas, fichas):
    r, x = [], datos(2, fichas)
    inicio = torch.randn(2, 4, 16, 12, generator=torch.Generator().manual_seed(1))
    for f in (suyas.torch_chunk_gated_delta_rule, lineal.regla_frase):
        y = {k: v.clone().requires_grad_() for k, v in x.items()}
        s, e = f(**y, initial_state=inicio if fichas > 64 else None, output_final_state=True, use_qk_l2norm_in_kernel=True)
        ((s * torch.arange(12)).sum() + (e * e).sum()).backward()
        r.append([s, e, *(v.grad for v in y.values())])
    for a, b in zip(*r):
        assert a.shape == b.shape and torch.isfinite(a).all() and torch.allclose(a, b, rtol=2e-4, atol=2e-5 * max(1.0, a.detach().abs().max().item()))


def test_ficha(suyas):
    """Ficha a ficha, 40 seguidas: mismo resultado y misma memoria que la suya y que la frase entera."""
    x = datos(3, 40)
    a = torch.zeros(3, 4, 16, 12)
    b = a.clone()
    todo, _ = lineal.regla_frase(**x, use_qk_l2norm_in_kernel=True)
    for t in range(40):
        y = {k: v[:, t:t + 1] for k, v in x.items()}
        s, a = suyas.torch_recurrent_gated_delta_rule(**y, initial_state=a, output_final_state=True, use_qk_l2norm_in_kernel=True)
        z, c = lineal.regla_ficha(**y, initial_state=b, output_final_state=True, use_qk_l2norm_in_kernel=True)
        assert c is b and torch.allclose(s, z, atol=1e-5) and torch.allclose(a, b, atol=1e-5) and torch.allclose(todo[:, t:t + 1], z, atol=1e-5)


def test_ficha_a_ochos():
    """Juntando los cambios de ocho en ocho sale lo mismo, también si a mitad se quitan, se repiten o se cambian filas."""
    from transformers.cache_utils import LinearAttentionLayer

    x, y = datos(5, 45, semilla=1), datos(5, 45, semilla=2)
    a = torch.zeros(5, 4, 16, 12)
    c = LinearAttentionLayer()
    c.recurrent_states[0], c.is_recurrent_states_initialized[0], c.device = a.clone(), True, torch.device("cpu")
    cache, asentados = type("Cache", (), {"layers": [c]}), 0
    for t in range(45):
        if t == 13:  # como cuando una respuesta termina y otra ocupa su fila
            lineal.asentar(cache)
            nueva = torch.randn(4, 16, 12, generator=torch.Generator().manual_seed(3))
            for e in (a, c.recurrent_states[0]):
                e[2] = nueva
        if t == 30:  # y cuando se quitan filas vacías
            lineal.asentar(cache)
            q = torch.tensor([4, 0, 2])
            a, x, y = a[q], {k: v[q] for k, v in x.items()}, {k: v[q] for k, v in y.items()}
            c.reorder_cache(q)
        z = {k: (v if t < 20 else y[k])[:, t:t + 1] for k, v in x.items()}
        s, a = lineal.regla_ficha(**z, initial_state=a, use_qk_l2norm_in_kernel=True)
        r, e = lineal.regla_ficha_a_ochos(**z, initial_state=c.recurrent_states[0], use_qk_l2norm_in_kernel=True)
        assert e is c.recurrent_states[0] and torch.allclose(s, r, atol=2e-5)
        asentados += e.pendiente.n == 0
    lineal.asentar(cache)
    assert torch.allclose(a, c.recurrent_states[0], atol=2e-5) and asentados == 4


def test_convolucion(suyas):
    x, w = torch.randn(2, 6, 9, generator=torch.Generator().manual_seed(2)), torch.randn(6, 4, generator=torch.Generator().manual_seed(3))
    a, b = suyas.causal_conv1d_fn(x, w, None, "silu"), lineal.conv_frase(x, w, None, "silu")
    assert torch.allclose(a, b, atol=1e-6)
    e = [torch.zeros(2, 6, 4), torch.zeros(2, 6, 4)]
    for t in range(9):
        p, q = suyas.causal_conv1d_update(x[..., t:t + 1], e[0], w, None, "silu"), lineal.conv_ficha(x[..., t:t + 1], e[1], w, None, "silu")
        assert torch.allclose(p, q, atol=1e-6) and torch.equal(*e) and torch.allclose(q, b[..., t:t + 1], atol=1e-6)


def test_se_ponen_todas(suyas):
    lineal.poner(suyas)
    assert all(getattr(suyas, n) is f for n, f in lineal.CAMBIOS.items())
    del suyas.causal_conv1d_fn
    with pytest.raises(ValueError, match="ha cambiado"):
        lineal.poner(suyas)


def test_cabezas_de_claves_que_sirven_a_varias_de_valores():
    """El modelo grande tiene 16 de claves y 32 de valores: aquí llegan sin repetir o ya repetidas, según la versión de Transformers."""
    x, y = datos(2, 70), datos(2, 1)
    for z in (x, y):
        z["query"], z["key"] = z["query"][:, :, :2], z["key"][:, :, :2]
    ya = lambda z: z | {n: z[n].repeat_interleave(2, 2) for n in ("query", "key")}
    assert torch.equal(lineal.regla_frase(**x, use_qk_l2norm_in_kernel=True)[0], lineal.regla_frase(**ya(x), use_qk_l2norm_in_kernel=True)[0])
    e = torch.randn(2, 4, 16, 12, generator=torch.Generator().manual_seed(1))
    a, b = (lineal.regla_ficha(**z, initial_state=e.clone(), use_qk_l2norm_in_kernel=True) for z in (y, ya(y)))
    assert torch.equal(a[0], b[0]) and torch.equal(a[1], b[1])
