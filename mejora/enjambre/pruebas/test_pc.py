"""El taller de PC, sin tarjeta. Lo que solo es cuenta va siempre. Lo que necesita el motor oficial y Unsloth se hace si están: con un Qwen3.6 minúsculo en 4 bits de verdad.

    LLAMA_DIR=… LLAMA_SRC=… TOKENIZER_QWEN=…/tokenizer.json PYTHON_CON_UNSLOTH -m pytest -q enjambre/pruebas/test_pc.py
"""

import json
import os
import shutil
import signal
import subprocess
import sys
from pathlib import Path

import numpy as np
import pytest

torch = pytest.importorskip("torch")
import diminuto as di
from enjambre import aprender_pc as pc
from enjambre import mesa, motor_llama
from enjambre import paquetes as pq
from entrenar import formatos as fo
from entrenar import modelos
from entrenar import ruido as ru

MU = ru.Muestreo(1000, 100, 64)
MEJORA = Path(__file__).resolve().parents[2]


# --- El sorteo ---


def test_los_numeros_del_sorteo_son_los_de_c():
    """Sacados con g++: std::uniform_real_distribution<double>(0, 1) sobre std::mt19937, que es lo que usa llama_sampler_dist."""
    for s, esperado in ((1, [0.99718480823026556, 0.93255736136816547, 0.128124447772306]), (12345, [0.89015471328273787, 0.13070729405534817, 0.039759496502559354]),
                        (4294967294, [0.10184899170898529, 0.94789751258733013, 0.82893340139475558])):
        assert pc.sorteos(s, 3).tolist() == esperado == motor_llama.sorteos(s, 3).tolist()
    assert pc.semilla32(-1) == 0 and pc.semilla32((7 << 32) | 7) == 0 and pc.semilla32(M := 0xFFFFFFFF) == M - 1  # con 2^32-1 el motor elegiría él la semilla


def _a_mano(l: list[float], u: float) -> int:
    """Como lo hace el motor: por orden de número, con el corte, y sumando hasta llegar a u."""
    m = max(l)
    dentro = [(i, x) for i, x in enumerate(l) if x >= m + np.log(0.1)]
    p = np.exp(np.array([x - m for _, x in dentro]))
    return dentro[int(np.searchsorted(p.cumsum(), u * p.sum()))][0]


def test_sortear_es_lo_que_hace_el_motor():
    g = np.random.default_rng(3)
    L = torch.from_numpy(g.normal(0, 2.5, (400, 90)).astype(np.float32))
    L[:50] = L[:50].round()  # empates
    u = torch.from_numpy(g.random(400))
    v, i = L.topk(64)
    ids, dentro, lugar, o = pc.sortear(v, i, u, MU)
    assert o.tolist() == [_a_mano(l, float(x)) for l, x in zip(L.tolist(), u)]
    assert torch.equal(ids.gather(1, lugar[:, None])[:, 0], o) and bool(dentro.gather(1, lugar[:, None]).all())


def test_la_lejania_separa_un_decimal_de_otro_modelo():
    g = torch.Generator().manual_seed(1)
    L, u = torch.randn(8000, 200, generator=g) * 2.5, torch.rand(8000, generator=g, dtype=torch.float64)
    v, i = L.topk(64)
    lejos = {}
    for ruido in (0.0, 0.05, 1.0):
        w, j = (L + ruido * torch.randn(L.shape, generator=g)).topk(64)
        o = pc.sortear(w, j, u, MU)[3]
        lejos[ruido] = (float((pc.lejania(v, i, u, o, MU) > 0.02).double().mean()), float((o != pc.sortear(v, i, u, MU)[3]).double().mean()))
    assert lejos[0.0] == (0, 0) and lejos[0.05][0] < 0.002 < 0.05 < lejos[0.05][1] and lejos[1.0][0] > 0.4, lejos


def test_un_bucle_se_corta_donde_siempre():
    g = np.random.default_rng(5)
    for b in (1, 3, 5, 24):
        f = [*g.integers(0, 50, 40).tolist(), *(g.integers(0, 50, b).tolist() * 200)][:400]
        n = next(k for k in range(1, len(f) + 1) if ru.en_bucle(f[:k]))
        assert pc.donde_se_repite(f) == n
        c = motor_llama.Bucles(1)
        c.nueva(0)
        assert next(k for k, t in enumerate(f, 1) if c.pon(np.array([0]), np.array([t]))[0]) == n
    assert pc.donde_se_repite(list(range(500))) is None and pc.donde_se_repite([1] * 95) is None


# --- Lo aprendido, para el motor ---

CONF = {"model_type": "qwen3_5_moe_text", "hidden_size": 256, "num_hidden_layers": 4, "num_attention_heads": 4, "num_key_value_heads": 2, "head_dim": 64, "vocab_size": 248320,
        "linear_num_key_heads": 2, "linear_num_value_heads": 4, "linear_key_head_dim": 64, "linear_value_head_dim": 64, "linear_conv_kernel_dim": 4, "moe_intermediate_size": 256,
        "shared_expert_intermediate_size": 256, "num_experts": 8, "num_experts_per_tok": 2, "layer_types": ["linear_attention"] * 3 + ["full_attention"], "tie_word_embeddings": False}


def test_lo_aprendido_va_y_vuelve(tmp_path):
    pytest.importorskip("gguf")
    formas = modelos.tensores_peft(CONF, "todo", 16)
    x = np.random.default_rng(1).normal(0, 1, pq.tamano(formas)).astype(np.float32)
    f = pc.anadido_gguf(x, formas, CONF, 16, tmp_path / "a.gguf")
    assert np.array_equal(pc.plano_de(f, formas, CONF), x)
    pq.guardar_copia(x, formas, tmp_path / "peft", "solo-pruebas", 16, 32)
    assert np.array_equal(pc.plano_de(tmp_path / "peft" / "adapter_model.safetensors", formas, CONF), x)


def test_lo_aprendido_es_lo_del_conversor_oficial(tmp_path):
    """El fichero que se publica sale del conversor de llama.cpp: el del taller tiene que llevar los mismos números en los mismos sitios."""
    src = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
    if not (src / "convert_lora_to_gguf.py").exists():
        pytest.skip("falta LLAMA_SRC")
    from entrenar.convertir import convertir, leer_gguf

    formas = modelos.tensores_peft(CONF, "todo", 16)
    x = np.random.default_rng(1).normal(0, 1, pq.tamano(formas)).astype(np.float32)
    pq.guardar_copia(x, formas, tmp_path / "peft", "solo-pruebas", 16, 32)
    base = tmp_path / "base"
    fo.guardar_json(base / "config.json", CONF | {"architectures": ["Qwen3_5MoeForCausalLM"], "max_position_embeddings": 8192, "rms_norm_eps": 1e-6, "mtp_num_hidden_layers": 1,
                                                  "rope_parameters": {"rope_type": "default", "rope_theta": 1e7, "partial_rotary_factor": 0.25, "mrope_section": [4, 2, 2]}})
    convertir(tmp_path / "peft", base, src, tmp_path / "oficial.gguf")
    from gguf import GGUFReader

    mio = {t.name: np.array(t.data).reshape(tuple(int(d) for d in reversed(t.shape[:2]))) for t in GGUFReader(str(pc.anadido_gguf(x, formas, CONF, 16, tmp_path / "a.gguf"))).tensors}
    oficial = leer_gguf(tmp_path / "oficial.gguf")[1]
    assert set(mio) == set(oficial) and all(np.array_equal(mio[n].astype(np.float16), oficial[n]) for n in oficial)


def test_se_dice_por_que_ha_caido_el_motor():
    """El 31-12-2026, en dos RTX 3090, el motor abortó en los exámenes, y del porqué solo quedó «python3.12 _start»."""
    aborta = "sched_reserve: reserve took 0.86 ms\n/w/ggml/src/ggml-cuda/ggml-cuda.cu:3511: CUDA error\nggml_cuda_compute_forward: MUL_MAT failed\nlibggml-base.so.0(+0x1a) [0x7f]\npython3.12(_start+0x25) [0x62]\n"
    assert pc.por_que_ha_caido(aborta) == "/w/ggml/src/ggml-cuda/ggml-cuda.cu:3511: CUDA error / ggml_cuda_compute_forward: MUL_MAT failed"
    assert pc.por_que_ha_caido("el motor no ha podido con un lote de 22 fichas (código 1)\n") == "el motor no ha podido con un lote de 22 fichas (código 1)"
    assert pc.por_que_ha_caido("") == ""


def test_si_falta_memoria_a_mitad_se_escribe_con_menos_a_la_vez(monkeypatch):
    """Visto en seis RTX 3090: se quedaba sin memoria a mitad del lote, lo repetía con las mismas a la vez y a la tercera se pasaba al servidor, que va varias veces más lento."""
    from abierto.escribir import Peticion

    pedidas = []

    class Motor(subprocess.Popen):
        """Contesta dos y se queda sin memoria, hasta que le piden pocas a la vez."""
        def __init__(self, _orden, **k):
            super().__init__([sys.executable, "-c", """
import json, sys
q = json.load(sys.stdin)
print(json.dumps({"abierto": 0.1}))
pocas = q["ranuras"] <= 13
for i in range(len(q["peticiones"]) if pocas else 2):
    print(json.dumps({"i": i, "f": [q["ranuras"]], "x": "fin"}), flush=True)
if not pocas:
    sys.exit("CUDA error: out of memory")
"""], **k)
            pedidas.append(self)

    man = json.loads((MEJORA / "datos" / "grande" / "manifiesto.json").read_text())
    e = pc.EscritorLlama("no-hay.gguf", man, {}, {}, filas=20, max_fichas=8, clase=object)
    monkeypatch.setattr("comun.servidor.carpeta_motor", lambda: Path("/"))
    monkeypatch.setattr(pc.subprocess, "Popen", Motor)
    r = e.escribir([Peticion([1, 2, 3], i) for i in range(9)])
    assert [y["f"][0] for y in r] == [20, 20, 16, 16, 12, 12, 12, 12, 12], "cada vez que falta memoria, menos a la vez; y lo ya escrito no se repite"
    assert e.rapido and e.filas == 12 and len(pedidas) == 3, "sigue con el rápido, y con las que caben"
    e.cerrar()


def test_en_una_3090_queda_sitio_para_quien_aprende():
    """24.576 MiB menos lo que ocupa abierto el que aprende: 256 a 476 MiB, medido."""
    man = json.loads((MEJORA / "datos" / "grande" / "manifiesto.json").read_text())
    for suyo in (256, 476):
        e = pc.EscritorLlama("no-hay.gguf", man, {}, {}, clase=object)
        libre = (24_576 - suyo) << 20
        e.repartir(libre)
        assert not e.cache and 14 <= e.filas <= 18 and libre - 21.7e9 - e.filas * (e.POR_RANURA + e.POR_FICHA * e.largo) >= 0.75e9
        e.cerrar()


def test_si_se_para_a_mitad_de_escribir_la_tarjeta_queda_libre(monkeypatch):
    """Quien aprende vuelve a la tarjeta en cuanto se deja de escribir. Si el escritor sigue vivo no cabe, y el programa creía que este ordenador no podía enseñar: visto en una RTX 3090."""
    from abierto.escribir import Peticion

    class Parar(BaseException):
        pass

    escritores = []

    class Lento(subprocess.Popen):
        def __init__(self, _orden, **k):
            super().__init__(["sleep", "60"], **k)
            escritores.append(self)

    man = json.loads((MEJORA / "datos" / "grande" / "manifiesto.json").read_text())
    e = pc.EscritorLlama("no-hay.gguf", man, {}, {}, filas=2, max_fichas=8, clase=object)
    monkeypatch.setattr("comun.servidor.carpeta_motor", lambda: Path("/"))
    monkeypatch.setattr(pc.subprocess, "Popen", Lento)

    def corta(*_):
        raise Parar
    antes = signal.signal(signal.SIGALRM, corta)
    try:
        signal.setitimer(signal.ITIMER_REAL, 0.5)
        with pytest.raises(Parar):
            e.escribir([Peticion([1, 2, 3], 7)])
        assert len(escritores) == 1 and escritores[0].returncode == -signal.SIGKILL
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        signal.signal(signal.SIGALRM, antes)
        for p in escritores:
            p.kill()
        e.cerrar()


# --- Con el motor y Unsloth de verdad, y un modelo minúsculo ---

SRC, LLAMA = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src")), Path(os.environ.get("LLAMA_DIR", "/root/herr/llama/ubuntu-x64/llama-b13368"))
TOKENIZER = Path(os.environ.get("TOKENIZER_QWEN", "/root/herr/etapa2/qwen36/tokenizer.json"))


def _enano(d: Path, *clase) -> Path:
    pytest.importorskip("unsloth")
    for f in (SRC / "convert_hf_to_gguf.py", LLAMA / "llama-quantize", LLAMA / "llama-server", TOKENIZER):
        if not f.exists():
            pytest.skip(f"falta {f}")
    subprocess.run([sys.executable, Path(__file__).with_name("enano_qwen36.py"), d / "hf", TOKENIZER.parent, *clase], check=True, capture_output=True)
    amb = os.environ | {"PYTHONPATH": str(SRC / "gguf-py"), "LD_LIBRARY_PATH": str(LLAMA), "OMP_NUM_THREADS": "1"}
    # El conversor de hoy junta en una dos piezas de los que no tienen especialistas. En el fichero publicado de Qwen3.5-4B, que es de antes, van sueltas, y así se prueba.
    suelto = "import sys, runpy; sys.path.insert(0, sys.argv[1]); from conversion import qwen; qwen.Qwen3_5TextModel._SHARED_INPUT_MERGES = (); sys.argv = sys.argv[2:]; runpy.run_path(sys.argv[0], run_name='__main__')"
    subprocess.run([sys.executable, "-c", suelto, SRC, SRC / "convert_hf_to_gguf.py", d / "hf", "--no-mtp", "--outtype", "bf16", "--outfile", d / "bf16.gguf"], check=True, capture_output=True, env=amb)
    subprocess.run([LLAMA / "llama-quantize", d / "bf16.gguf", d / "enano.gguf", "Q4_K_M", "2"], check=True, capture_output=True, env=amb)
    shutil.move(d / "hf" / "config.json", d / "config.json")
    shutil.rmtree(d / "hf")
    (d / "bf16.gguf").unlink()
    os.environ["LLAMA_DIR"] = str(LLAMA)
    return d


@pytest.fixture(scope="module")
def enano(tmp_path_factory):
    """Un Qwen3.6 con cuatro capas y ocho especialistas, el vocabulario de verdad y los pesos al azar, pasado a 4 bits por los programas oficiales."""
    return _enano(tmp_path_factory.mktemp("enano"))


@pytest.fixture(scope="module")
def denso(tmp_path_factory):
    """Lo mismo, como Qwen3.5-4B: sin especialistas, y con la tabla de salida igual que la de entrada."""
    return _enano(tmp_path_factory.mktemp("denso"), "denso")


@pytest.fixture(scope="module")
def taller(enano):
    return _taller(enano)


@pytest.fixture(scope="module")
def taller_denso(denso):
    return _taller(denso)


def _taller(enano):
    base = pc.preparar_base(enano / "enano.gguf", enano / "base")
    conf = json.loads((base / "config.json").read_text())
    man = json.loads((MEJORA / "datos" / "grande" / "manifiesto.json").read_text())
    banco = {x["id"]: x for x in list(fo.leer_jsonl(MEJORA / "datos" / "grande" / "practica.jsonl"))[:6]}
    aj = mesa.AJUSTES | {"objetivo": "escrita", "formato": "q4", "max_fichas": 40, "respuestas": 4, "kl_cada": 2, "filtrar": "no", "tope_ficha": 3.0}
    pc.TallerPC.motor = {"hilos": 2}
    return pc.TallerPC(base, {"ajustes": aj, "azar": "5a" * 32, "formas": {n: list(f) for n, f in modelos.tensores_peft(conf, "todo", 16).items()}}, man, "ab" * 32, banco, aparato="cpu",
                       corrector="diminuto:corregir_a_suertes", filas=4)


def test_el_vocabulario_sale_del_propio_fichero(enano, taller):
    from entrenar.plantilla import Fichero

    a, b = Fichero(enano / "base"), Fichero(TOKENIZER)
    for x in list(fo.leer_jsonl(MEJORA / "datos" / "grande" / "practica.jsonl"))[::40]:
        assert a.fichas(x["enunciado"]) == b.fichas(x["enunciado"])
    assert di.corregir_a_suertes(None, "x") is not None


def test_escribe_aprende_y_otro_le_da_la_razon(taller):
    t = taller
    x = pq.plano_inicial(t.formas, t.azar) + np.random.default_rng(0).normal(0, 0.03, pq.tamano(t.formas)).astype(np.float32)
    t.poner(x)
    cab, g = t.resolver(0, [{"j": j, "i": j} for j in range(6)])
    assert t.esc.rapido and cab["grupos"] and np.linalg.norm(g) > 0 and all(y["x"] != "eog" or y["z"] in t.man["fin"] for q in cab["respuestas"] for y in q["r"])
    r, h = t.repasar(json.loads(json.dumps(cab)))
    assert r["notas_iguales"] == 1.0 and r["cambiadas"] == cab["cambiadas"] and float(g @ h / np.linalg.norm(g) / np.linalg.norm(h)) > 0.999
    filas = t._filas(0, cab["huecos"], cab["respuestas"])
    suyas = (t.lejanias(filas) > pc.HOLGURA).mean()
    assert cab["cambiadas"] == pytest.approx(min(1, pc.VECES * max(0, round(suyas * cab["posiciones"]) - pc.PERDONADAS) / cab["posiciones"]), abs=1e-4)
    t.poner(pq.plano_inicial(t.formas, t.azar))  # con otro añadido, lo escrito no se reconoce
    otra, _ = t.repasar(cab)
    assert (t.lejanias(filas) > pc.HOLGURA).mean() > 5 * suyas and otra["cambiadas"] == 1.0, (otra, suyas)


def test_el_escritor_rapido_y_el_servidor_escriben_lo_mismo(taller):
    from abierto.escribir import Peticion

    t = taller
    t.poner(pq.plano_inicial(t.formas, t.azar))
    ps = [Peticion(t.entradas[e], s) for e in t.ids for s in range(5, 9)] + [Peticion(t.entradas[t.ids[0]], 1, azar=False)]
    a = t.esc.escribir(ps)
    t.esc.rapido = False
    b = t.esc.escribir(ps)
    t.esc.rapido = True
    # Los pesos son al azar y casi todas las fichas están empatadas: algún decimal separa alguna. Las que empiezan igual siguen igual, y son casi todas.
    assert sum(x == y for x, y in zip(a, b)) >= 0.7 * len(ps), [(len(x["f"]), len(y["f"])) for x, y in zip(a, b)]
    assert all(x["f"][:1] == y["f"][:1] for x, y in zip(a, b))


def test_si_el_escritor_rapido_no_puede_sigue_el_servidor(taller, monkeypatch, capfd):
    from abierto.escribir import Peticion

    t = taller
    monkeypatch.setattr(pc.sys, "executable", "/bin/false")
    r = t.esc.escribir([Peticion(t.entradas[t.ids[0]], 3)])
    assert r[0]["f"] and not t.esc.rapido and "se sigue con el servidor" in capfd.readouterr().out
    t.esc.rapido = True


@pytest.fixture(scope="module")
def a_mano(enano, taller):
    """(modelo, sus pesos) como se abre en una tarjeta de 12 GB."""
    from entrenar import modelo as mo

    m, pesos = pc.abrir_pc.abrir(enano / "enano.gguf", taller.config, "todo", 16, taller.azar, "cpu")
    mo.poner_tope(m, taller.a["tope_ficha"])
    return m, pesos


def _de_golpe(m, filas, ahorra=False):
    """(lo que sale del modelo, el gradiente de lo aprendido) con unas fichas y una pérdida cualquiera."""
    import contextlib

    from entrenar import modelo as mo

    ps = mo.parametros(m)
    for p in ps.values():
        p.grad = None
    with mo.ahorrando_memoria(m) if ahorra else contextlib.nullcontext():
        h = mo.oculto(m, torch.tensor(filas), use_cache=False).last_hidden_state
    (h.float() * torch.randn(h.shape, generator=torch.Generator().manual_seed(0))).sum().backward()
    g = torch.cat([ps[n].grad.flatten() for n in sorted(ps)])
    for p in ps.values():
        p.grad = None
    return h.detach(), g


FILAS = np.random.default_rng(1).integers(1000, 60000, (2, 60)).tolist()


def test_se_abre_lo_que_hay_en_el_fichero(enano, taller, a_mano):
    """De las dos formas, contra el modelo de Transformers con su configuración de origen y los mismos pesos abiertos del todo en 32 bits."""
    from entrenar import desempaquetar as de
    from gguf import GGUFReader, quants
    from transformers.models.qwen3_5_moe.configuration_qwen3_5_moe import Qwen3_5MoeTextConfig
    from transformers.models.qwen3_5_moe.modeling_qwen3_5_moe import Qwen3_5MoeForCausalLM

    suya, mia = json.loads((enano / "config.json").read_text()), taller.config
    assert not [(k, v, suya[k]) for k, v in mia.items() if k in suya and v != suya[k]] and {"rope_parameters", "layer_types", "num_experts_per_tok", "rms_norm_eps"} <= set(suya) & set(mia)
    c = Qwen3_5MoeTextConfig(**{k: v for k, v in suya.items() if k not in ("dtype", "architectures", "transformers_version", "model_type")})
    c._attn_implementation = "sdpa"
    r, puestos = Qwen3_5MoeForCausalLM(c).float().eval(), set()
    ps, junta = dict(r.named_parameters()), {}
    for t in GGUFReader(str(enano / "enano.gguf")).tensors:
        x = quants.dequantize(np.asarray(t.data), t.tensor_type).astype(np.float32)
        if t.name.endswith("_exps.weight"):
            junta[t.name] = x.reshape(x.shape[-3:])
            continue
        i, resto = t.name.split(".", 2)[1:] if t.name.startswith("blk.") else ("", t.name)
        n = f"model.layers.{i}.{pc.abrir_pc.CAPA[resto]}" if i else {"token_embd.weight": "model.embed_tokens.weight", "output_norm.weight": "model.norm.weight", "output.weight": "lm_head.weight"}[resto]
        ps[n].data = torch.from_numpy(np.array(de.deshacer_qwen35(n, x.reshape([k for k in x.shape if k > 1]), suya))).reshape(ps[n].shape)
        puestos.add(n)
    for i in range(c.num_hidden_layers):
        e = f"model.layers.{i}.mlp.experts."
        ps[e + "gate_up_proj"].data = torch.from_numpy(np.concatenate([junta[f"blk.{i}.ffn_{a}_exps.weight"] for a in ("gate", "up")], 1))
        ps[e + "down_proj"].data = torch.from_numpy(junta[f"blk.{i}.ffn_down_exps.weight"])
        puestos |= {e + "gate_up_proj", e + "down_proj"}
    assert puestos == set(ps)
    with torch.no_grad():
        a = r.model(torch.tensor(FILAS), use_cache=False).last_hidden_state
    taller.poner(pq.plano_inicial(taller.formas, taller.azar))
    x, y = (_de_golpe(m, FILAS) for m in (taller.m, a_mano[0]))
    assert torch.equal(x[0], y[0]) and float(x[1] @ y[1] / x[1].norm() / y[1].norm()) > 0.9999
    d = (a - x[0].float()).norm(dim=-1) / a.norm(dim=-1)
    assert float(d.median()) < 0.1, d.median()


def test_los_especialistas_van_y_vienen(taller, a_mano):
    """En una tarjeta de 12 GB pasan capa a capa. Tiene que dar lo mismo que con todos dentro, también si a la vuelta se calcula cada capa otra vez."""
    from entrenar import modelo as mo

    m, e = a_mano[0], a_mano[1].especialistas
    ts = pq.repartir(pq.plano_inicial(taller.formas, taller.azar) + np.random.default_rng(2).normal(0, 0.03, pq.tamano(taller.formas)).astype(np.float32), taller.formas)
    with torch.no_grad():
        for n, p in mo.parametros(m).items():
            p.copy_(torch.from_numpy(ts[n]))
    traidas, traer = [], e._traer
    e._traer = lambda i: (traidas.append(i), traer(i))[1]
    try:
        h, g = _de_golpe(m, FILAS, ahorra=True)
        assert traidas == [0, 1, 2, 3, 3, 2, 1, 0] and not e.puestas  # de ida y de vuelta, y al acabar no queda ninguna
        traidas.clear()
        e.entrar(4)
        h2, g2 = _de_golpe(m, FILAS)
        assert sorted(traidas) == [0, 1, 2, 3] and len(e.puestas) == 4
    finally:
        e._traer = traer
        e.salir()
    assert torch.equal(h, h2) and float(g @ g2 / g.norm() / g2.norm()) > 0.9999 and not e.puestas
    assert all(p.numel() == 0 for c in mo.sin_envoltorio(m).model.layers for p in c.mlp.experts._parameters.values())


def test_lo_pequeno_va_en_32_bits(taller):
    from entrenar import modelo as mo

    m = mo.sin_envoltorio(taller.m).model
    assert m.layers[0].linear_attn.A_log.dtype == m.layers[3].mlp.gate.weight.dtype == m.norm.weight.dtype == torch.float32


# --- Los que no tienen especialistas, como Qwen3.5-4B ---


def test_el_denso_se_abre_como_es(denso, taller_denso):
    """Contra el modelo de Transformers con su configuración de origen y los mismos pesos abiertos del todo en 32 bits."""
    from entrenar import desempaquetar as de
    from gguf import GGUFReader, quants
    from transformers.models.qwen3_5.configuration_qwen3_5 import Qwen3_5TextConfig
    from transformers.models.qwen3_5.modeling_qwen3_5 import Qwen3_5ForCausalLM

    suya, mia = json.loads((denso / "config.json").read_text()), taller_denso.config
    assert not [(k, v, suya[k]) for k, v in mia.items() if k in suya and v != suya[k] and k != "mtp_num_hidden_layers"] and {"rope_parameters", "layer_types", "intermediate_size", "rms_norm_eps"} <= set(suya) & set(mia)
    c = Qwen3_5TextConfig(**{k: v for k, v in suya.items() if k not in ("dtype", "architectures", "transformers_version", "model_type")})
    c._attn_implementation = "sdpa"
    r, puestos = Qwen3_5ForCausalLM(c).float().eval(), set()
    ps, ts = dict(r.named_parameters()), {t.name: t for t in GGUFReader(str(denso / "enano.gguf")).tensors}
    assert "output.weight" not in ts
    for t in ts.values():
        x = quants.dequantize(np.asarray(t.data), t.tensor_type).astype(np.float32)
        i, resto = t.name.split(".", 2)[1:] if t.name.startswith("blk.") else ("", t.name)
        n = f"model.layers.{i}.{pc.abrir_pc.CAPA[resto]}" if i else {"token_embd.weight": "model.embed_tokens.weight", "output_norm.weight": "model.norm.weight"}[resto]
        ps[n].data = torch.from_numpy(np.array(de.deshacer_qwen35(n, x.reshape([k for k in x.shape if k > 1]), suya))).reshape(ps[n].shape)
        puestos.add(n)
    assert puestos == set(ps)
    t = taller_denso
    t.poner(pq.plano_inicial(t.formas, t.azar))
    with torch.no_grad():
        a = r.model(torch.tensor(FILAS), use_cache=False).last_hidden_state
    b, _ = _de_golpe(t.m, FILAS)
    assert float(((a - b.float()).norm(dim=-1) / a.norm(dim=-1)).median()) < 0.1
    with torch.no_grad():  # la tabla de salida, desde los bloques de la de entrada
        l = r.lm_head(a[0])
        l[:, t.sal.proh] = -torch.inf
        v, i = t.sal.mejores(a[0], 5)
    assert torch.allclose(l.topk(5).values, v, atol=1e-3) and torch.equal(l.argmax(-1), i[:, 0])


def test_con_el_denso_se_escribe_se_aprende_y_otro_le_da_la_razon(taller_denso):
    test_escribe_aprende_y_otro_le_da_la_razon(taller_denso)
    n = [k for k in taller_denso.formas if ".mlp." in k]
    assert len(n) == 4 * 3 * 2, "también aprende el MLP"


def test_cuantas_respuestas_caben_del_pequeno():
    """Qwen3.5-4B en 16 GB: la memoria de cada respuesta sale de sus medidas, y las del grande salen como las que se midieron."""
    grande = CONF | {"model_type": "qwen3_5_moe_text", "num_key_value_heads": 2, "head_dim": 256, "linear_num_key_heads": 16, "linear_num_value_heads": 32, "linear_key_head_dim": 128, "linear_value_head_dim": 128,
                     "layer_types": (["linear_attention"] * 3 + ["full_attention"]) * 10}
    _, _, ficha, ranura = pc.lo_que_ocupa(grande, 0)
    assert 20_000 < ficha < 22_000 and 65e6 < ranura < 85e6
    fijo, _, ficha, ranura = pc.lo_que_ocupa(grande | {"num_key_value_heads": 4, "layer_types": (["linear_attention"] * 3 + ["full_attention"]) * 8}, 2_740_937_888)
    assert (15.3e9 - fijo) / (ranura + ficha * 3072) > 60
