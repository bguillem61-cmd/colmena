"""Carga del modelo base para entrenar o escribir intentos, y manejo del añadido (LoRA). Vale para cualquier familia de modelos.py.

Solo se usa la parte de texto: las torres de imagen y sonido no se cargan. En el procesador, los pesos quedan enlazados
al disco (no ocupan memoria hasta que se leen).
"""

from __future__ import annotations

import contextlib
import functools
import hashlib
import json
from pathlib import Path

import numpy as np
import torch
import torch.nn.functional as F
from torch.utils.checkpoint import checkpoint

from . import lineal, modelos

R, ALFA = 16, 32  # forma del añadido en el ciclo 1
OBJETIVOS = modelos.OBJETIVOS
# Con qué precisión se calcula. «mixto» guarda los pesos en bf16 y calcula en float32: lento, pero cabe en poca memoria.
TIPOS = {"bf16": torch.bfloat16, "f32": torch.float32, "mixto": torch.float32}


def tensores_peft(config: dict, objetivos: str, r=R) -> dict:
    return modelos.tensores_peft(config, objetivos, r)


def tensores_gguf(config: dict, objetivos: str, r=R) -> dict:
    return modelos.tensores_gguf(config, objetivos, r)


def leer_config(carpeta) -> dict:
    return json.loads((Path(carpeta) / "config.json").read_text(encoding="utf-8"))


def inicio_a(azar: bytes, nombre: str, forma: tuple[int, int]) -> np.ndarray:
    """Valores iniciales de una matriz A: uniformes en ±1/raíz(entrada), los mismos en cualquier máquina.

    Es el reparto que usa PEFT, pero sacado de SHAKE-128 para no depender del azar de cada versión.
    """
    n = forma[0] * forma[1]
    b = hashlib.shake_128(b"rv1/mejora/inicio" + azar + nombre.encode()).digest(4 * n)
    u = (np.frombuffer(b, "<u4").astype(np.float64) + 0.5) / 2**32
    return ((2 * u - 1) / np.sqrt(forma[1])).astype(np.float32).reshape(forma)


def _ficheros(carpeta: Path) -> list[Path]:
    fs = sorted(carpeta.glob("*.safetensors"))
    if not fs:
        raise FileNotFoundError(f"no hay pesos .safetensors en {carpeta}")
    return fs


def cargar_base(carpeta, tipo="bf16", aparato="cpu"):
    """Modelo de texto con los pesos congelados y atención calculada con la fórmula sencilla (sdpa/math).

    Los pesos se enlazan al fichero sin copiarlos (en el procesador) o van directos a la tarjeta.
    """
    import importlib

    from safetensors import safe_open
    from transformers import AutoConfig, AutoModelForCausalLM

    carpeta, dt = Path(carpeta), TIPOS[tipo]
    conf, fam = AutoConfig.from_pretrained(carpeta).get_text_config(), modelos.familia(leer_config(carpeta))
    conf._attn_implementation = "sdpa"
    antes = torch.get_default_dtype()
    try:
        torch.set_default_dtype(dt)
        with torch.device("meta"):
            if fam.clase[0]:
                mod = importlib.import_module(f"transformers.models.{fam.clase[0]}.modeling_{fam.clase[0]}")
                lineal.poner(mod)
                m = getattr(mod, fam.clase[1])(conf)
            else:
                m = AutoModelForCausalLM.from_config(conf)
    finally:
        torch.set_default_dtype(antes)
    faltan = {n for n, _ in m.named_parameters()} | {n for n, _ in m.named_buffers() if n.endswith("layer_scalar")}
    if conf.tie_word_embeddings:
        faltan.discard("lm_head.weight")
    for f in _ficheros(carpeta):
        with safe_open(f, framework="pt", device="cpu") as s:
            for k in s.keys():
                n = k.replace("model.language_model.", "model.", 1).replace("language_model.model.", "model.", 1).replace("language_model.lm_head", "lm_head", 1)
                if n in faltan:
                    _poner(m, n, _colocar(s.get_tensor(k), n, m, tipo, dt, aparato))
                    faltan.discard(n)
    if faltan:
        raise ValueError(f"faltan pesos: {sorted(faltan)[:5]}")
    # Lo que no viene en el fichero se calcula: escala de las tablas y frecuencias de posición.
    m.model.embed_tokens = Tabla(m.model.embed_tokens, dt)
    if hasattr(m.model, "embed_tokens_per_layer"):
        m.model.embed_tokens_per_layer = Tabla(m.model.embed_tokens_per_layer, dt)
    if conf.tie_word_embeddings:
        m.lm_head.weight = m.model.embed_tokens.weight
    m.model.rotary_emb = type(m.model.rotary_emb)(conf).to(aparato)
    if tipo == "mixto":
        for x in m.model.modules():
            if type(x) is torch.nn.Linear:
                x.__class__ = LinealMixta
    vacios = [n for n, t in [*m.named_parameters(), *m.named_buffers()] if t.is_meta]
    if vacios:
        raise ValueError(f"sin valor: {vacios[:5]}")
    return _congelar(m)


def _colocar(t, nombre: str, m, tipo: str, dt, aparato):
    """Decide el tipo de número y el sitio de cada peso."""
    if "embed_tokens_per_layer" in nombre:  # 4,4 GB de los que solo se leen unas filas: se quedan en la memoria del ordenador
        return t if str(aparato) == "cpu" else t.clone()
    if "embed_tokens" in nombre or nombre == "lm_head.weight":
        return t.to(aparato)
    if isinstance(m.get_submodule(nombre.rpartition(".")[0]), torch.nn.Linear):
        return t.to(aparato, t.dtype if tipo == "mixto" else dt)
    # Lo pequeño (normas, convoluciones, constantes) va en float32: las cuentas en las que entra ya se hacen así.
    return t.to(aparato, dt if nombre.endswith("layer_scalar") else torch.float32)


class LinealMixta(torch.nn.Linear):
    """Pesos en bf16, cuenta en float32."""

    def forward(self, x):
        return F.linear(x, self.weight.to(x.dtype))


class Tabla(torch.nn.Module):
    """Tabla de fichas multiplicada por su escala exacta (si la familia usa una), como hace el motor oficial.

    En Gemma, Transformers redondea antes la escala a bf16 (39,19 pasa a 39,25) y eso separaría un poco los dos modelos.
    """

    def __init__(self, vieja, dt):
        super().__init__()
        self.weight, self.escala, self.dt = vieja.weight, getattr(vieja, "scalar_embed_scale", 1.0), dt

    def forward(self, ids):
        e = F.embedding(ids.to(self.weight.device), self.weight).to(ids.device)
        return (e.to(torch.float32) * self.escala).to(self.dt)


def _poner(m, nombre: str, t) -> None:
    ruta, _, hoja = nombre.rpartition(".")
    s = m.get_submodule(ruta)
    viejo = getattr(s, hoja)
    if tuple(viejo.shape) != tuple(t.shape):
        raise ValueError(f"{nombre}: forma {tuple(t.shape)} en vez de {tuple(viejo.shape)}")
    if isinstance(viejo, torch.nn.Parameter):
        setattr(s, hoja, torch.nn.Parameter(t, requires_grad=False))
    else:
        s._buffers[hoja] = t


def _congelar(m):
    for p in m.parameters():
        p.requires_grad_(False)
    m.config.use_cache = False
    return m.eval()


def sin_envoltorio(m):
    """El modelo de Transformers que hay dentro de uno de PEFT (con el añadido ya puesto en sus capas)."""
    return m.base_model.model if type(m).__name__.startswith("Peft") else m


class Salida:
    """Convierte lo que calcula el modelo por dentro en logits de 32 bits.

    En bf16 los logits saldrían redondeados de 0,125 en 0,125 y cambiarían muchas elecciones, así que esta
    última cuenta se hace siempre en float32, con el tope suave propio de Gemma si lo tiene.
    """

    def __init__(self, m):
        m = sin_envoltorio(m)
        self.pesos = m.lm_head.weight.detach().to(torch.float32)
        self.tope = getattr(m.config, "final_logit_softcapping", None)

    def _tope(self, l):
        return torch.tanh(l / self.tope) * self.tope if self.tope else l

    def __call__(self, h):
        """Logits de todo el vocabulario: [posiciones, vocabulario]."""
        return self._tope(F.linear(h.to(torch.float32), self.pesos))

    def de(self, h, fichas):
        """Logits solo de unas fichas por posición: h [posiciones, ancho], fichas [posiciones, k]."""
        return self._tope(torch.bmm(self.pesos[fichas], h.to(torch.float32)[..., None])[..., 0])


def log_en_conjunto(logits, dentro, temp: float):
    """Logaritmo de la probabilidad de cada ficha DENTRO del conjunto del que se sortea (las demás, tapadas).

    El azar solo elige entre las fichas que pasan el corte. Si al entrenar se midiera contra todo el vocabulario,
    cada paso empujaría probabilidad hacia ese conjunto aunque la respuesta fuera mala.
    """
    z = torch.where(dentro, logits / temp, torch.full_like(logits, -1e30))
    return torch.log_softmax(z, -1)


def oculto(m, ids, **kw):
    """Última capa del modelo para unas fichas (sin calcular logits)."""
    return sin_envoltorio(m).model(input_ids=ids, **kw)


@contextlib.contextmanager
def ahorrando_memoria(m, recordar=False):
    """Lo que se calcule dentro guarda solo la entrada de cada capa; al aprender, cada capa se vuelve a calcular. `recordar`: menos lo de los
    especialistas del modelo grande, que se guarda (expertos.py): más memoria y menos cuentas.

    Cuesta un tercio más de cuentas y ocupa veinte veces menos: una respuesta larga cabe siempre, y se puede calcular
    con muchas a la vez, que es como mejor va una tarjeta. Da los mismos bits que guardarlo todo.
    """
    capas = sin_envoltorio(m).model.layers
    for c in capas:
        c.gradient_checkpointing = c.training = True  # solo la capa: lo de dentro sigue en modo de uso
        c._gradient_checkpointing_func = functools.partial(checkpoint, use_reentrant=False, preserve_rng_state=False)
        if hasattr(e := getattr(c.mlp, "experts", None), "sujetar"):
            e.sujetar, e.recordar, e.recuerdo = not recordar, recordar, None
    try:
        yield
    finally:
        for c in capas:
            c.training = False  # «sujetar» se queda puesto: la vuelta, que recalcula, viene después de salir de aquí


class _Tope(torch.autograd.Function):
    """No cambia lo que se calcula. A la vuelta, a cada ficha no le deja pasar más derivada que unas cuantas veces la que entró arriba en su respuesta."""

    @staticmethod
    def forward(ctx, h, quien):
        ctx.quien = quien
        return h.view_as(h)

    @staticmethod
    def backward(ctx, g):
        q, x = ctx.quien, torch.linalg.vector_norm(g.to(torch.float32), dim=-1)  # [filas, fichas]
        if q.capa == q.ultima:  # la primera que se ve a la vuelta: la media de las fichas de cada respuesta por las que entra algo
            q.comun["arriba"] = torch.sqrt((x * x).sum(-1) / (x > 0).sum(-1).clamp(min=1))[:, None]
        k = (q.tope * q.comun["arriba"] / x.clamp(min=1e-30)).clamp(max=1.0)
        return (g * k[..., None].to(g.dtype)), None


class _Quien:
    def __init__(self, capa: int, ultima: int, tope: float, comun: dict):
        self.capa, self.ultima, self.tope, self.comun = capa, ultima, tope, comun


def poner_tope(m, tope: float) -> None:
    """En el modelo grande, la derivada de unas pocas fichas se dispara al bajar por las capas, y entonces cualquier redondeo la cambia entera: la misma
    máquina, repitiendo la misma cuenta, no obtiene lo mismo, y no se puede comprobar a nadie. Con este tope esas fichas pesan como las demás.

    El límite sale de cada respuesta y no del grupo con el que se calcula, para que no dependa de cuántas quepan a la vez."""
    if not tope:
        return
    capas, comun = sin_envoltorio(m).model.layers, {}
    for i, c in enumerate(capas):
        q = _Quien(i, len(capas) - 1, tope, comun)
        c.register_forward_hook(lambda _, __, sale, q=q: _Tope.apply(sale, q) if torch.is_tensor(sale) and sale.requires_grad else sale)


def olvidar(m) -> None:
    """Antes de guardarlo todo: lo que `ahorrando_memoria` deja puesto en los especialistas sujetaría los pesos de las 40 capas o daría la salida del grupo anterior."""
    for c in sin_envoltorio(m).model.layers:
        if hasattr(e := getattr(c.mlp, "experts", None), "sujetar"):
            e.sujetar, e.recordar, e.recuerdo = False, False, None


def controlador() -> str:
    """Versión del controlador de la tarjeta gráfica, o cadena vacía."""
    import subprocess
    try:
        r = subprocess.run(["nvidia-smi", "--query-gpu=driver_version", "--format=csv,noheader"], capture_output=True, text=True)
    except OSError:
        return ""
    return r.stdout.strip().splitlines()[0] if r.returncode == 0 and r.stdout.strip() else ""


def maquina(d) -> dict:
    """Con qué se ha calculado: solo la misma tarjeta y los mismos programas dan los mismos bits."""
    import platform

    import peft
    import transformers
    r = {"torch": torch.__version__, "transformers": transformers.__version__, "peft": peft.__version__, "python": platform.python_version()}
    if d == "cpu":
        return r | {"tarjeta": "ninguna", "hilos": torch.get_num_threads(), "procesador": platform.processor() or platform.machine()}
    return r | {"tarjeta": torch.cuda.get_device_name(0), "cuda": torch.version.cuda, "cudnn": torch.backends.cudnn.version(),
                "controlador": controlador()}


def fijar_todo_repetible(hilos: int | None = None) -> None:
    """Mismos números en cada ejecución en la misma clase de máquina."""
    import os
    os.environ.setdefault("CUBLAS_WORKSPACE_CONFIG", ":4096:8")
    if hilos:
        torch.set_num_threads(hilos)
    torch.use_deterministic_algorithms(True, warn_only=False)
    torch.backends.cudnn.benchmark = False
    torch.backends.cuda.matmul.allow_tf32 = False
    torch.backends.cudnn.allow_tf32 = False
    torch.backends.cuda.enable_flash_sdp(False)
    torch.backends.cuda.enable_mem_efficient_sdp(False)
    torch.backends.cuda.enable_cudnn_sdp(False)
    torch.backends.cuda.enable_math_sdp(True)


def poner_anadido(m, objetivos: str, azar: bytes, r=R, alfa=ALFA):
    """Añade un LoRA de PEFT en float32 con valores iniciales públicos: A del sorteo, B a cero."""
    from peft import LoraConfig, get_peft_model

    donde = sorted({f"model.layers.{i}.{p}" for i, p in modelos.formas(m.config.to_dict(), objetivos)})
    c = LoraConfig(r=r, lora_alpha=alfa, lora_dropout=0.0, bias="none", task_type="CAUSAL_LM", use_rslora=False, target_modules=donde)
    m = get_peft_model(m, c, autocast_adapter_dtype=True).eval()
    ps = parametros(m)
    with torch.no_grad():
        for n, p in ps.items():
            if p.dtype != torch.float32:
                raise ValueError(f"{n} no está en float32")
            p.copy_(torch.from_numpy(inicio_a(azar, n, tuple(p.shape))) if ".lora_A." in n else torch.zeros_like(p))
    return m


def parametros(m) -> dict[str, torch.nn.Parameter]:
    """Matrices que se entrenan, con el nombre que tendrán en el fichero de PEFT, en orden alfabético."""
    return dict(sorted((n.replace(".default.weight", ".weight"), p) for n, p in m.named_parameters() if p.requires_grad))


def guardar_anadido(tensores: dict, carpeta, origen: str, r=R, alfa=ALFA) -> str:
    """Guarda el añadido en formato PEFT, siempre con los mismos bytes. Devuelve su sha256."""
    from safetensors.torch import save_file

    carpeta = Path(carpeta)
    carpeta.mkdir(parents=True, exist_ok=True)
    f = carpeta / "adapter_model.safetensors"
    save_file({n: t.detach().to("cpu", torch.float32).contiguous() for n, t in sorted(tensores.items())}, f, {"format": "pt"})
    c = {"base_model_name_or_path": origen, "bias": "none", "lora_alpha": alfa, "lora_dropout": 0.0, "peft_type": "LORA",
         "r": r, "target_modules": sorted({n.split(".")[-3] for n in tensores}), "task_type": "CAUSAL_LM", "use_dora": False, "use_rslora": False}
    (carpeta / "adapter_config.json").write_text(json.dumps(c, indent=1, sort_keys=True) + "\n", encoding="utf-8")
    return hashlib.sha256(f.read_bytes()).hexdigest()
