"""El modelo de especialistas en 8 bits da lo mismo que el de referencia, y su derivada también."""

import copy

import pytest
import torch

transformers = pytest.importorskip("transformers")
from entrenar import expertos, grande  # noqa: E402
from entrenar import modelo as mo  # noqa: E402

import enano_moe  # noqa: E402

IDS = torch.randint(0, 320, (3, 130), generator=torch.Generator().manual_seed(4))
AZAR = bytes(range(32))


@pytest.fixture(scope="module")
def carpeta(tmp_path_factory):
    c = tmp_path_factory.mktemp("enano")
    return c, enano_moe.fabricar(c)


def test_ida_y_vuelta_a_8_bits():
    w = torch.randn(512, 256, generator=torch.Generator().manual_seed(1))
    x, e = expertos.cerrar(w)
    assert x.dtype == torch.float8_e4m3fn and e.shape == (4, 2)
    d = expertos.abrir(x[None], e[None], torch.float32)[0]
    assert ((d - w).abs() <= w.abs() * 0.0626 + e.max() * 0.002).all()
    assert torch.equal(expertos.abrir(*(y[None] for y in expertos.cerrar(d)), torch.float32)[0], d)


def test_las_tandas_no_pierden_ninguna_eleccion():
    g = torch.Generator().manual_seed(2)
    idx = torch.stack([torch.randperm(40, generator=g)[:8] % (3 + i % 38) for i in range(500)])
    vistos = torch.zeros(idx.numel(), dtype=torch.int64)
    for q, lugar, vale in expertos._tandas(idx, 40, juntos=7):
        assert (idx.reshape(-1)[lugar] == q[:, None])[vale].all()
        vistos.index_add_(0, lugar[vale], torch.ones(int(vale.sum()), dtype=torch.int64))
    assert (vistos == 1).all()


def test_mismo_resultado_que_transformers(carpeta):
    c, ref = carpeta
    m = grande.cargar(c, "f32", "cpu", imitar=False)
    with torch.no_grad():
        a, b = ref.model(input_ids=IDS, use_cache=False).last_hidden_state, mo.oculto(m, IDS, use_cache=False).last_hidden_state
    assert torch.allclose(a, b, atol=2e-4, rtol=2e-4), float((a - b).abs().max())
    assert float(a.abs().max()) > 0.1


def test_misma_derivada_que_transformers(carpeta):
    c, ref = carpeta
    capa = grande.cargar(c, "f32", "cpu", imitar=False).model.layers[1].mlp
    suya, g = ref.model.layers[1].mlp, torch.Generator().manual_seed(3)
    x, d = torch.randn(2, 90, 256, generator=g), torch.randn(2, 90, 256, generator=g)
    xs = [x.clone().requires_grad_(), x.clone().requires_grad_()]
    ys = [capa(xs[0]), suya(xs[1])]
    assert torch.allclose(*ys, atol=1e-5, rtol=1e-5)
    for y in ys:
        (y * d).sum().backward()
    assert torch.allclose(xs[0].grad, xs[1].grad, atol=1e-5, rtol=1e-4), float((xs[0].grad - xs[1].grad).abs().max())
    assert float(xs[0].grad.abs().max()) > 1e-2


def _de_referencia_en_16(ref):
    """El de Transformers en bf16, dejando en float32 lo mismo que deja nuestra carga: normas, convoluciones y constantes."""
    r = copy.deepcopy(ref).to(torch.bfloat16)
    r.model.rotary_emb = type(r.model.rotary_emb)(r.config)
    for n, x in r.named_modules():
        if "norm" in n or "conv" in n:
            x.to(torch.float32)
    for n, p in r.named_parameters():
        if n.endswith(("A_log", "dt_bias")):
            p.data = p.data.float()
    return r


def _derivada(m, ahorra=0):
    m = mo.poner_anadido(m, "todo", AZAR)
    with torch.no_grad():
        for n, p in mo.parametros(m).items():
            if ".lora_B." in n:
                p.normal_(0, 0.01, generator=torch.Generator().manual_seed(len(n)))
    con = [x.mlp.experts for x in mo.sin_envoltorio(m).model.layers if hasattr(getattr(x.mlp, "experts", None), "recuerdo")]
    with mo.ahorrando_memoria(m, ahorra == 2) if ahorra else torch.enable_grad():
        h = mo.oculto(m, IDS, use_cache=False).last_hidden_state
    assert all((x.recuerdo is not None) == (ahorra == 2) for x in con)
    (h.float() * torch.randn(h.shape, generator=torch.Generator().manual_seed(9))).sum().backward()
    assert all(x.recuerdo is None for x in con)
    return torch.cat([p.grad.flatten() for p in mo.parametros(m).values()])


def test_en_16_bits_se_parece_al_de_referencia(carpeta, monkeypatch):
    v = transformers.__version__
    if tuple(map(int, v.split(".")[:2])) < (5, 25):
        # Con los mismos pesos, el nuestro da lo mismo con la 5.16.1 y con la 5.25.1; el que cambia es el de referencia: 0,963 y 0,991. No depende del procesador.
        pytest.skip(f"en 16 bits el modelo de referencia de Transformers {v} hace otras cuentas; se compara con la 5.25 o más nueva, que es con lo que se enseña al grande (interno/ensenar/paquetes.json)")
    c, ref = carpeta
    monkeypatch.setattr(expertos, "EXACTO", True)  # este modelo es al azar, y con un 0,2 % ya elige a otros especialistas
    assert float(torch.cosine_similarity(_derivada(_de_referencia_en_16(ref)), _derivada(grande.cargar(c, "bf16", "cpu", imitar=False)), 0)) > 0.98


def test_ahorrar_memoria_no_cambia_nada(carpeta, monkeypatch):
    monkeypatch.setattr(expertos, "EXACTO", True)
    a, b, c = (_derivada(grande.cargar(carpeta[0], "bf16", "cpu", imitar=False), n) for n in (0, 1, 2))  # 2: ahorrando, pero sin repetir lo de los especialistas
    assert torch.equal(a, b) and torch.equal(a, c)


def test_imitar_redondea_solo_lo_que_viene_en_8_bits(carpeta):
    c, _ = carpeta
    m = grande.cargar(c, "bf16", "cpu", imitar=True)
    assert m.model.layers[0].mlp.experts.imitar and m.model.layers[0].linear_attn.in_proj_qkv._forward_pre_hooks
    assert not m.model.layers[0].linear_attn.in_proj_a._forward_pre_hooks and not m.lm_head._forward_pre_hooks
    x = torch.randn(5, 256)
    y = expertos.como_en_8_bits(x)
    assert 0 < float((x - y).abs().max()) < 0.07 * float(x.abs().max())
    with torch.no_grad():
        a, b = (mo.Salida(z)(mo.oculto(z, IDS, use_cache=False).last_hidden_state) for z in (m, grande.cargar(c, "bf16", "cpu", imitar=False)))
    assert float((a - b).abs().max()) > 0


def test_un_peso_que_falta_se_nota(carpeta, tmp_path):
    from safetensors.torch import load_file, save_file
    c, _ = carpeta
    for f in c.iterdir():
        if f.suffix == ".safetensors":
            t = load_file(f)
            t.pop("model.language_model.layers.2.mlp.experts.5.up_proj.weight", None)
            save_file(t, tmp_path / f.name, {"format": "pt"})
        else:
            (tmp_path / f.name).write_bytes(f.read_bytes())
    with pytest.raises(ValueError, match="faltan pesos"):
        grande.cargar(tmp_path, "bf16", "cpu")


def _gradientes(c, tope, partes, ahorra=1):
    """Suma de los gradientes de tres respuestas, calculadas juntas o por separado (cada parte, con el relleno que le toca)."""
    m = mo.poner_anadido(grande.cargar(c, "bf16", "cpu", imitar=False), "todo", AZAR)
    mo.poner_tope(m, tope)
    with torch.no_grad():
        for n, p in mo.parametros(m).items():
            if ".lora_B." in n:
                p.normal_(0, 0.01, generator=torch.Generator().manual_seed(len(n)))
    largos, pesos = [40, 25, 33], torch.randn(3, 40, IDS.new_zeros(1).numel() and mo.leer_config(c)["hidden_size"], generator=torch.Generator().manual_seed(9)) if "hidden_size" in mo.leer_config(c) else None
    ids = torch.randint(1, 200, (3, 40), generator=torch.Generator().manual_seed(4))
    for filas in partes:
        n = max(largos[i] for i in filas)
        with mo.ahorrando_memoria(m, ahorra == 2) if ahorra else torch.enable_grad():
            h = mo.oculto(m, ids[filas][:, :n], use_cache=False).last_hidden_state
        w = pesos if pesos is not None else torch.randn(3, 40, h.shape[-1], generator=torch.Generator().manual_seed(9))
        sum((h[k, 10:largos[i]].float() * w[i, 10:largos[i]]).sum() * (i + 1) for k, i in enumerate(filas)).backward()
    return torch.cat([p.grad.flatten() for p in mo.parametros(m).values()])


def test_el_tope_por_ficha(carpeta, monkeypatch):
    c, _ = carpeta
    monkeypatch.setattr(expertos, "EXACTO", True)
    cos = lambda a, b: float(torch.cosine_similarity(a, b, 0))
    libre = _gradientes(c, 0, [[0, 1, 2]])
    assert torch.equal(libre, _gradientes(c, 1e9, [[0, 1, 2]]))  # con un tope que nunca se toca no cambia ni un bit
    a = _gradientes(c, 0.7, [[0, 1, 2]])
    assert float(a.norm()) < float(libre.norm()) and 0.3 < cos(a, libre) < 0.99999
    assert torch.equal(a, _gradientes(c, 0.7, [[0, 1, 2]], ahorra=0)) and torch.equal(a, _gradientes(c, 0.7, [[0, 1, 2]], ahorra=2))
    assert cos(a, _gradientes(c, 0.7, [[1], [2, 0]])) > 0.999  # el límite es de cada respuesta: da igual con cuáles se calcule
