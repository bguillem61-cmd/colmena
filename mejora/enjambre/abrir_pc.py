"""El modelo grande, abierto desde su GGUF de 4 bits para aprender encima, en una tarjeta de 12 GB o más.

De los 22 GB, 18 son los especialistas. Se quedan en el fichero, que ya está en la memoria del ordenador porque el motor que escribe también lo usa, y pasan a la tarjeta capa a
capa, justo cuando hacen falta; la siguiente se va trayendo mientras se calcula la de ahora. Las capas que quepan se quedan siempre en la tarjeta: en una de 24 GB, todas. Lo demás
son 2 GB y va siempre en ella. Mientras se escribe sale todo.

De Unsloth se usan los núcleos que calculan sobre los bloques de 4 bits sin abrirlos, y sus cambios en Transformers para que los especialistas los entiendan. Quién va a cada sitio
se decide aquí: su reparto de capas pide otra forma de ahorrar memoria, y guarda otros 18 GB en la del ordenador.
"""

from __future__ import annotations

import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np
import torch
import torch.nn.functional as F

from entrenar import modelo as mo
from entrenar.desempaquetar import QWEN35_CAPA, deshacer_qwen35

CAPA = QWEN35_CAPA | {"ffn_gate_inp.weight": "mlp.gate.weight", "ffn_gate_inp_shexp.weight": "mlp.shared_expert_gate.weight"} | {
    f"ffn_{a}_shexp.weight": f"mlp.shared_expert.{a}_proj.weight" for a in ("gate", "up", "down")}
# Lo que se deja libre para aprender. Con todo dentro bastan 5.600 fichas a la vez (2,3 GB; así va una RTX 3090). Con capas de paso conviene traerlas pocas veces y aprovecharlas con
# muchas fichas: 11.200 son 4,5 GB.
RESERVA, RESERVA_DE_PASO = 2.6e9, 5.6e9


class En32(torch.nn.Linear):
    """Una pieza que en el fichero está en 32 bits: la cuenta va en 32 y se redondea solo lo que sale."""

    def forward(self, x):
        return F.linear(x.to(torch.float32), self.weight).to(x.dtype)


class Entrada(torch.nn.Module):
    """La tabla de fichas, sin salir del fichero: solo se abren las filas que se leen."""

    def __init__(self, bloques, tipo: int, ancho: int, aparato):
        super().__init__()
        self.bloques, self.tipo, self.ancho, self.aparato = bloques, tipo, ancho, aparato

    def forward(self, ids):
        from unsloth.kernels.gguf_reference import dequantize_gguf

        unicas, donde = torch.unique(ids, return_inverse=True)
        b = torch.from_numpy(self.bloques[unicas.cpu().numpy()]).to(self.aparato)
        return dequantize_gguf(b, self.tipo, (b.shape[0], self.ancho), torch.float32).to(torch.bfloat16)[donde]


class Especialistas:
    """Los de todas las capas: unas se quedan en la tarjeta y otras van y vienen."""

    def __init__(self, capas, aparato):
        self.capas = capas  # [(módulo, {pieza: (molde, sus trozos en el fichero)})]
        self.d, self.fijas, self.puestas, self.pedida, self.antes = aparato, set(), {}, None, -1
        self.hilo = ThreadPoolExecutor(1)
        self.bytes = sum(t.nbytes for _, ps in capas for _, ts in ps.values() for t in ts)

    def _traer(self, i: int) -> dict:
        r = {}
        for n, (molde, trozos) in self.capas[i][1].items():
            if len(trozos) == 1:
                x = torch.from_numpy(trozos[0]).to(self.d)
            else:  # puerta y subida, juntas en cada especialista
                a = trozos[0].shape[1]
                x = torch.empty(trozos[0].shape[0], 2 * a, trozos[0].shape[2], dtype=torch.uint8, device=self.d)
                for k, t in enumerate(trozos):
                    x[:, k * a:(k + 1) * a] = torch.from_numpy(t).to(self.d)
            r[n] = _con(molde, x)
        return r

    def _poner(self, i: int, ps: dict) -> None:
        self.capas[i][0]._parameters.update(ps)
        self.puestas[i] = True

    def _quitar(self, i: int) -> None:
        """Lo que haga falta a la vuelta lo sujeta la propia cuenta: esto solo suelta el sitio en el modelo."""
        self.capas[i][0]._parameters.update({n: molde for n, (molde, _) in self.capas[i][1].items()})
        self.puestas.pop(i, None)

    def llega(self, i: int) -> None:
        for j in [j for j in self.puestas if j != i and j not in self.fijas]:
            self._quitar(j)
        if i not in self.puestas:
            pedida, self.pedida = self.pedida, None
            self._poner(i, pedida[1].result() if pedida and pedida[0] == i else self._traer(i))
        sentido = 1 if i > self.antes else -1
        self.antes = i
        j = i + sentido
        while j in self.fijas:
            j += sentido
        if 0 <= j < len(self.capas) and not (self.pedida and self.pedida[0] == j) and str(self.d) != "cpu":
            self.pedida = (j, self.hilo.submit(self._traer, j))

    def se_va(self, i: int) -> None:
        if i not in self.fijas:
            self._quitar(i)

    def entrar(self, cuantas: int) -> None:
        """Deja en la tarjeta esas capas, las últimas: a la vuelta son las primeras que se vuelven a calcular."""
        self.fijas = set(range(len(self.capas) - cuantas, len(self.capas)))
        for i in self.fijas:
            if i not in self.puestas:
                self._poner(i, self._traer(i))

    def salir(self) -> None:
        if self.pedida:
            self.pedida[1].result()
        self.pedida, self.antes, self.fijas = None, -1, set()
        for i in list(self.puestas):
            self._quitar(i)


def _con(molde, datos):
    """Un tensor de especialistas como el molde, pero con esos datos."""
    p = torch.Tensor._make_subclass(type(molde), datos, False)
    p.__dict__.update(molde.__dict__)
    return p


class Pesos:
    """Todo lo que no se aprende: entra para aprender y sale para que el motor escriba."""

    def __init__(self, m, especialistas: Especialistas):
        self.especialistas = especialistas
        self.demas = [(p, p.device, p.data.to("cpu")) for p in [*(p for p in m.parameters() if not p.requires_grad), *m.buffers()] if p.device.type == "cuda" and p.numel() > 1 << 16]
        self.dentro, self.cuantas = True, 0

    def bytes(self) -> int:
        return self.especialistas.bytes + sum(c.numel() * c.element_size() for _, _, c in self.demas)

    def salir(self) -> None:
        if self.dentro:
            self.especialistas.salir()
            for p, _, _ in self.demas:
                p.data = torch.empty(0, dtype=p.dtype)
            self.dentro = False
            torch.cuda.empty_cache()

    def volver(self) -> None:
        if not self.dentro:
            for p, d, c in self.demas:
                p.data = c.to(d)
            self.especialistas.entrar(self.cuantas)
            self.dentro = True

    def repartir(self) -> int:
        """Cuántas capas de especialistas caben siempre en la tarjeta."""
        if not self.especialistas.capas:
            return 0
        n, una = len(self.especialistas.capas), self.especialistas.bytes / len(self.especialistas.capas)
        self.especialistas.salir()
        torch.cuda.empty_cache()
        libre = torch.cuda.mem_get_info()[0]
        self.cuantas = n if libre > n * una + RESERVA else max(0, min(n - 1, int((libre - RESERVA_DE_PASO - 3 * una) / una)))
        self.especialistas.entrar(self.cuantas)
        return self.cuantas


def abrir(gguf: Path, config: dict, objetivos: str, r: int, azar: bytes, aparato="cuda"):
    """(modelo con su añadido y los valores de partida de la mesa, sus pesos). Vale también para los de la misma familia sin especialistas, como Qwen3.5-4B: esos van enteros en la tarjeta."""
    import unsloth  # noqa: F401 - cambia Transformers y PEFT al abrirse, y tiene que ir antes
    from gguf import GGMLQuantizationType, GGUFReader
    from unsloth.models.gguf_packed import UnslothGGUFLinear, gguf_expert_param_class

    t0, con_ellos = time.time(), config["model_type"] == "qwen3_5_moe_text"
    if con_ellos:
        from transformers.models.qwen3_5_moe.configuration_qwen3_5_moe import Qwen3_5MoeTextConfig as Conf
        from transformers.models.qwen3_5_moe.modeling_qwen3_5_moe import Qwen3_5MoeForCausalLM as Modelo
        from unsloth_zoo.temporary_patches.qwen3_5_moe import patch_qwen3_5_moe
        patch_qwen3_5_moe()
    else:
        from transformers.models.qwen3_5.configuration_qwen3_5 import Qwen3_5TextConfig as Conf
        from transformers.models.qwen3_5.modeling_qwen3_5 import Qwen3_5ForCausalLM as Modelo
    clase, ts = gguf_expert_param_class() if con_ellos else None, {t.name: t for t in GGUFReader(str(gguf)).tensors}
    if con_ellos and clase is None:
        raise SystemExit("esta versión de Unsloth no sabe calcular con especialistas de 4 bits sin abrirlos")
    conf = Conf(**{k: v for k, v in config.items() if k not in ("architectures", "dtype", "model_type")} | {"tie_word_embeddings": False})  # si la tabla de salida es la de entrada, se abre dos veces
    conf._attn_implementation = "sdpa"
    antes = torch.get_default_dtype()
    try:
        torch.set_default_dtype(torch.bfloat16)
        with torch.device("meta"):
            m = Modelo(conf)
    finally:
        torch.set_default_dtype(antes)
    datos = lambda t: np.asarray(t.data).reshape([int(x) for x in np.asarray(t.data).shape if x > 1] or [1])
    k, v, d = config["linear_num_key_heads"], config["linear_num_value_heads"], config["linear_value_head_dim"]
    orden = torch.from_numpy(np.arange(v * d).reshape(k, v // k, d).transpose(1, 0, 2).reshape(-1).copy())
    capas, faltan = [], {n for n, _ in m.named_parameters() if ".mlp.experts." not in n}

    def lineal(nombre: str, t, permuta=None) -> None:
        entra, sale = int(t.shape[0]), int(t.shape[1])
        b = datos(t)
        if nombre.endswith(("in_proj_qkv.weight", "in_proj_z.weight", "in_proj_a.weight", "in_proj_b.weight")):
            b = deshacer_qwen35(nombre, b, config)  # el motor guarda las filas en otro orden; en estas piezas son solo filas, y vale igual con los bloques cerrados
        x = UnslothGGUFLinear.from_packed(torch.from_numpy(np.array(b)).to(aparato), int(t.tensor_type), entra, sale, input_permutation=permuta, compute_dtype=torch.bfloat16)
        m.set_submodule(nombre.rpartition(".")[0], x)
        faltan.discard(nombre)

    def suelto(nombre: str, t) -> None:
        ruta, _, hoja = nombre.rpartition(".")
        s = m.get_submodule(ruta)
        x = torch.from_numpy(np.array(deshacer_qwen35(nombre, datos(t).astype(np.float32), config))).view(getattr(s, hoja).shape).to(aparato)
        setattr(s, hoja, torch.nn.Parameter(x, requires_grad=False))
        faltan.discard(nombre)
        if type(s) is torch.nn.Linear:
            s.__class__ = En32
        elif nombre.endswith(".mlp.gate.weight"):
            s.register_forward_pre_hook(lambda _, a: (a[0].to(torch.float32), *a[1:]))
            s.register_forward_hook(lambda _, __, o: (o[0], o[1].to(torch.bfloat16), *o[2:]))

    for n, t in ts.items():
        if n.endswith("_exps.weight"):
            continue
        if n.startswith("blk."):
            _, i, resto = n.split(".", 2)
            nombre = f"model.layers.{i}.{CAPA[resto]}"
        else:
            nombre = {"token_embd.weight": "model.embed_tokens.weight", "output_norm.weight": "model.norm.weight", "output.weight": "lm_head.weight"}[n]
        if n == "token_embd.weight":
            m.model.embed_tokens = Entrada(datos(t), int(t.tensor_type), int(t.shape[0]), aparato)
            faltan.discard(nombre)
            if "output.weight" not in ts:  # la de salida es la misma
                lineal("lm_head.weight", t)
        elif t.tensor_type == GGMLQuantizationType.F32:
            suelto(nombre, t)
        else:
            lineal(nombre, t, orden.to(aparato) if nombre.endswith("linear_attn.out_proj.weight") else None)
    if faltan:
        raise SystemExit(f"en el fichero faltan pesos: {sorted(faltan)[:4]}")
    for i, c in enumerate(m.model.layers if con_ellos else ()):
        ps = {}
        for pieza, de in (("gate_up_proj", ("gate", "up")), ("down_proj", ("down",))):
            x = [ts[f"blk.{i}.ffn_{a}_exps.weight"] for a in de]
            b = [datos(t) for t in x]
            if len({(int(t.tensor_type), y.shape) for t, y in zip(x, b)}) > 1:
                raise SystemExit(f"capa {i}: la puerta y la subida no están en los mismos bits")
            ps[pieza] = (clase(torch.empty(b[0].shape[0], len(b) * b[0].shape[1], b[0].shape[2], dtype=torch.uint8), ggml_type=int(x[0].tensor_type), packed_cols=int(x[0].shape[0]),
                               packed_dtype=torch.bfloat16), b)
        for pieza, (molde, b) in list(ps.items()):  # del molde solo valen las señas
            ps[pieza] = (_con(molde, torch.empty(0, dtype=torch.uint8)), b)
        capas.append((c.mlp.experts, ps))
        c.mlp.experts._parameters.update({p: molde for p, (molde, _) in ps.items()})
    m.model.rotary_emb = type(m.model.rotary_emb)(conf).to(aparato)
    if vacios := [n for n, t in [*m.named_parameters(), *m.named_buffers()] if t.is_meta]:
        raise SystemExit(f"sin valor: {vacios[:4]}")
    e = Especialistas(capas, aparato)
    for i, (c, _) in enumerate(capas):  # en los propios especialistas, y no en la capa: a la vuelta, Transformers vuelve a calcular lo de dentro de la capa sin pasar por sus avisos
        c.register_forward_pre_hook(lambda _, __, i=i: e.llega(i))
        c.register_forward_hook(lambda _, __, ___, i=i: e.se_va(i), always_call=True)  # también cuando la vuelta se para a mitad porque ya tiene lo que buscaba
    m = mo.poner_anadido(mo._congelar(m), objetivos, azar, r, 2 * r)
    p = Pesos(m, e)
    if str(aparato) != "cpu":
        p.repartir()
    print(f"PC: modelo abierto en {time.time() - t0:.0f} s" + (f"; {p.cuantas} de {len(capas)} capas de especialistas se quedan en la tarjeta" if capas else ""), flush=True)
    return m, p
