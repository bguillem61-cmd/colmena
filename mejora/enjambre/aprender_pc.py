"""El taller de un PC de casa: escribe llama.cpp y aprende Unsloth, por turnos y en la misma tarjeta, los dos con el mismo fichero GGUF de 4 bits.

Es `aprender.Taller` con cinco cosas distintas:

- **Escribir.** El motor de llama.cpp con lo aprendido puesto, en otro proceso (motor_llama.py; de reserva, `llama-server`). Se abre para cada lote y se cierra: en 24 GB no caben a
  la vez el que escribe y el que aprende.
- **El sorteo de cada ficha** lo puede repetir cualquiera: con una semilla que sale del azar público, la ficha n es la primera, por orden de número, en la que la suma de
  probabilidades llega a u(n). u(n) es el número n de un Mersenne Twister puesto con esa semilla: es lo que hace `llama_sampler_dist` de llama.cpp b13368 (src/llama-sampler.cpp).
  Van por número de ficha y no de más a menos probable, porque con solo el filtro min_p el motor no las ordena: así, que dos casi iguales cambien de puesto en otra tarjeta no
  cambia nada.
- **Quien repasa** no pide la misma ficha, sino que la escrita no esté lejos de la que saldría en su tarjeta (`lejania`). Lo medido está en medidas_pc.json.
- **La tabla de salida,** abierta por trozos: entera, en 32 bits, serían 2 GB.
- **La mudanza.** Los pesos salen de la tarjeta mientras se escribe y vuelven para aprender. Los especialistas, que son casi todo, se releen del propio fichero, que ya está en la
  memoria del ordenador porque el motor también lo usa.

Unsloth (partes AGPL) se baja en el ordenador de cada cual; aquí solo se le llama.
"""

from __future__ import annotations

import json
import math
import os
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

# Que Unsloth no instale nada por su cuenta, no cuente nada a nadie y haga las mismas cuentas en todas las tarjetas: en algunas pasaría solo a las de INT8.
ENTORNO = {"UNSLOTH_AUTO_INSTALL": "0", "HF_HUB_DISABLE_TELEMETRY": "1", "DO_NOT_TRACK": "1", "TOKENIZERS_PARALLELISM": "false", "UNSLOTH_GGUF_LORA_INT8": "0", "HF_HUB_OFFLINE": "1",
           # Su compilación por bloques tarda más de seis minutos en un procesador viejo y no casa con volver a calcular las capas a la vuelta (medido el 30-12-2026).
           "UNSLOTH_BLOCK_COMPILE": "0"}
ENTORNO["UNSLOTH_COMPILE_LOCATION"] = str(Path(tempfile.gettempdir()) / "unsloth-compilado")  # si no, lo deja en la carpeta desde la que se arranca
for _k, _v in ENTORNO.items():  # antes de abrir ninguna biblioteca: algunas lo leen una sola vez
    os.environ.setdefault(_k, _v)

import numpy as np  # noqa: E402
import torch  # noqa: E402

from entrenar import entrenar as en  # noqa: E402
from entrenar import formatos as fo  # noqa: E402
from entrenar import modelo as mo  # noqa: E402
from entrenar import modelos  # noqa: E402
from entrenar import ruido as ru  # noqa: E402

from . import abrir_pc  # noqa: E402
from . import paquetes as pq  # noqa: E402
from .aprender import Taller  # noqa: E402
from .motor_llama import OTRA_VERSION  # noqa: E402

M32 = 0xFFFFFFFF


# --- El sorteo de llama.cpp ---


def semilla32(s: int) -> int:
    """La semilla de un intento (64 bits, con signo) en los 32 que admite el motor. 2^32-1 le diría que eligiera él una."""
    x = (s ^ (s >> 32)) & M32
    return x if x != M32 else M32 - 1


def sorteos(semilla: int, n: int) -> np.ndarray:
    """u(0)…u(n-1): std::uniform_real_distribution<double> sobre std::mt19937, que gasta dos números de 32 bits por cada uno."""
    g = np.random.MT19937()
    g._legacy_seeding(semilla32(semilla))
    r = g.random_raw(2 * n).astype(np.float64)
    return np.minimum((r[::2] + r[1::2] * 2.0**32) / 2.0**64, 1 - 2.0**-53)


def sortear(v, i, u, mu: ru.Muestreo):
    """v, i: las mejores opciones de cada posición, de más a menos; u: su número. Devuelve (fichas por orden de número, cuáles entran, lugar de la que sale, la que sale)."""
    z = v.to(torch.float32) / mu.temp
    dentro = (z >= z[:, :1] + mu.ln_corte) & torch.isfinite(z)
    k = int(dentro.sum(-1).max())
    z, i, dentro = z[:, :k], i[:, :k], dentro[:, :k]  # van de más a menos: las que entran son siempre las primeras
    i, o = torch.sort(torch.where(dentro, i, torch.full_like(i, 1 << 40)), dim=-1)
    z, dentro = z.gather(-1, o), dentro.gather(-1, o)
    p = torch.where(dentro, torch.exp(z - z.masked_fill(~dentro, -math.inf).amax(-1, keepdim=True)), torch.zeros_like(z)).to(torch.float64)
    suma = p.cumsum(-1)
    lugar = ((suma >= (u * suma[:, -1])[:, None]) & dentro).to(torch.int64).argmax(-1)
    return torch.where(dentro, i, torch.zeros_like(i)), dentro, lugar, i.gather(-1, lugar[:, None])[:, 0]


def lejania(v, i, u, dadas, mu: ru.Muestreo):
    """Lo lejos que queda la ficha escrita de la que saldría aquí, medido en probabilidad: 0 si es la misma; si no, cuánto habría que mover u para que saliera. 1 si aquí ni
    entraría en el sorteo.

    Dos programas no hacen las cuentas con los mismos decimales. Eso mueve un poco las fronteras entre una ficha y otra, y puede dejar fuera, o dentro, a una que está justo en el
    corte. Por eso se prueba también quitando y poniendo las que están a menos de BORDE del corte, y vale la mejor de las tres."""
    z = v.to(torch.float32) / mu.temp
    corte, esta = z[:, :1] + mu.ln_corte, i == dadas[:, None]
    entra = (esta & (z >= corte - 2 * BORDE)).any(-1)
    i, o = torch.sort(i, dim=-1)
    z, esta = z.gather(-1, o), esta.gather(-1, o)
    p0, mejor = torch.exp(z - z.amax(-1, keepdim=True)).to(torch.float64), torch.ones_like(u)
    for borde in (0.0, BORDE, -BORDE):
        p = torch.where((z >= corte + borde) | esta, p0, torch.zeros_like(p0))
        suma = p.cumsum(-1)
        total, lugar = suma[:, -1], esta.to(torch.int64).argmax(-1, keepdim=True)
        fin = suma.gather(-1, lugar)[:, 0] / total
        ini = fin - p.gather(-1, lugar)[:, 0] / total
        mejor = torch.minimum(mejor, torch.maximum(ini - u, u - fin).clamp(min=0))
    return torch.where(entra, mejor, torch.ones_like(mejor))


BORDE = 0.3  # en logaritmos: una opción que está a menos de esto del corte puede entrar en un programa y quedarse fuera en otro
# En probabilidad. Medido el 30-12-2026 con aportes de una RTX 3090 y una 5090, de cada 10.000 fichas quedan más lejos que esto: en 12 honrados, entre 0 y 4; escribiendo sin lo
# aprendido, 107; escribiendo con Qwen3.5-4B, 442; y las del mentiroso, 1.095. Contando sin holgura eran de 16 a 54, 221, 555 y 1.366: mucho menos separados.
HOLGURA = 0.1
# Una ficha lejana cuenta por muchas, y las tres primeras de un aporte no cuentan. Así el tope de siempre de la mesa (`cambiadas_max`, 0,08) son 32 lejanas de cada 10.000, y no hay
# que cambiarlo: quien tenga un programa que cuenta las distintas de una en una sigue quedando muy por debajo cuando repasa a un honrado (como mucho, 0,009).
VECES, PERDONADAS = 25, 3


# --- Lo aprendido, en el formato del motor ---


def _orden_del_motor(formas: dict, config: dict):
    """(tensor de PEFT, tensor del motor, filas en el orden del motor o None, columnas). En la atención lineal, el motor guarda las cabezas de los valores en otro orden
    (conversion/qwen.py de llama.cpp, _reorder_v_heads)."""
    fam, c = modelos.familia(config), modelos.texto(config)
    k, v, d = c["linear_num_key_heads"], c["linear_num_value_heads"], c["linear_value_head_dim"]
    orden, qk = np.arange(v * d).reshape(k, v // k, d).transpose(1, 0, 2).reshape(-1), 2 * k * c["linear_key_head_dim"]
    for n in sorted(formas):
        capa, resto = n.split(".", 5)[4:]
        pieza, l, _ = resto.rsplit(".", 2)
        filas = {"linear_attn.in_proj_qkv": np.concatenate([np.arange(qk), qk + orden]), "linear_attn.in_proj_z": orden}.get(pieza) if l == "lora_B" else None
        yield n, f"blk.{capa}.{fam.piezas[pieza]}.weight.{l.lower()}", filas, orden if (pieza, l) == ("linear_attn.out_proj", "lora_A") else None


def anadido_gguf(plano: np.ndarray, formas: dict, config: dict, r: int, ruta) -> Path:
    """Los mismos tensores que saca `convertir.py` con el conversor oficial, pero sin redondear a 16 bits y en décimas de segundo."""
    from gguf import GGUFWriter

    ruta, ts = Path(ruta), pq.repartir(plano, formas)
    ruta.parent.mkdir(parents=True, exist_ok=True)
    w = GGUFWriter(str(ruta), modelos.familia(config).gguf)
    w.add_type("adapter")
    w.add_string("adapter.type", "lora")
    w.add_float32("adapter.lora.alpha", float(2 * r))
    for n, suyo, filas, columnas in _orden_del_motor(formas, config):
        m = ts[n] if filas is None else ts[n][filas]
        w.add_tensor(suyo, np.ascontiguousarray(m if columnas is None else m[:, columnas], np.float32))
    w.write_header_to_file()
    w.write_kv_data_to_file()
    w.write_tensors_to_file()
    w.close()
    return ruta


def plano_de(fichero, formas: dict, config: dict) -> np.ndarray:
    """Lo aprendido, de un fichero de PEFT (.safetensors) o de uno del motor (.gguf), que es como se publica."""
    plano = np.zeros(pq.tamano(formas), np.float32)
    ts = pq.repartir(plano, formas)
    if str(fichero).endswith(".gguf"):
        from gguf import GGUFReader

        suyos = {t.name: np.asarray(t.data).reshape(tuple(int(x) for x in reversed(t.shape[:2]))) for t in GGUFReader(str(fichero)).tensors}
        for n, suyo, filas, columnas in _orden_del_motor(formas, config):
            m = suyos.pop(suyo)
            m = m if filas is None else m[np.argsort(filas)]
            ts[n][:] = m if columnas is None else m[:, np.argsort(columnas)]
    else:
        from safetensors.numpy import load_file

        suyos = load_file(str(fichero))
        for n in sorted(formas):
            ts[n][:] = suyos.pop(n)
    if suyos:
        raise ValueError(f"ese añadido no es para este modelo: sobran {sorted(suyos)[:3]}")
    return plano


# --- Lo que hace falta además de los pesos: la configuración y el vocabulario, sacados del propio fichero ---


def config_gguf(campos: dict, vocab: int) -> dict:
    """config.json de Qwen3.6-35B-A3B y su familia, de la cabecera del GGUF. También los de la misma familia que no tienen especialistas, como Qwen3.5-4B."""
    a = campos["general.architecture"].contents()
    if a == "qwen35":
        from entrenar.desempaquetar import config_qwen35
        return config_qwen35(lambda k: campos["qwen35." + k].contents())["text_config"] | {"architectures": ["Qwen3_5ForCausalLM"], "vocab_size": vocab}
    if a != "qwen35moe":
        raise ValueError(f"no sé aprender sobre un GGUF {a!r}")
    v = lambda k: campos["qwen35moe." + k].contents()
    n, cada = v("block_count"), v("full_attention_interval")
    return {"architectures": ["Qwen3_5MoeForCausalLM"], "model_type": "qwen3_5_moe_text", "vocab_size": vocab, "hidden_size": v("embedding_length"), "num_hidden_layers": n,
            "num_attention_heads": v("attention.head_count"), "num_key_value_heads": v("attention.head_count_kv"), "head_dim": v("attention.key_length"), "num_experts": v("expert_count"),
            "num_experts_per_tok": v("expert_used_count"), "moe_intermediate_size": v("expert_feed_forward_length"), "shared_expert_intermediate_size": v("expert_shared_feed_forward_length"),
            "linear_conv_kernel_dim": v("ssm.conv_kernel"), "linear_key_head_dim": v("ssm.state_size"), "linear_num_key_heads": v("ssm.group_count"), "linear_num_value_heads": v("ssm.time_step_rank"),
            "linear_value_head_dim": v("ssm.inner_size") // v("ssm.time_step_rank"), "layer_types": ["linear_attention" if (i + 1) % cada else "full_attention" for i in range(n)],
            "tie_word_embeddings": False, "rms_norm_eps": round(v("attention.layer_norm_rms_epsilon"), 12), "hidden_act": "silu", "max_position_embeddings": v("context_length"),
            "rope_parameters": {"rope_type": "default", "rope_theta": v("rope.freq_base"), "partial_rotary_factor": v("rope.dimension_count") / v("attention.key_length"),
                                "mrope_section": v("rope.dimension_sections")[:3], "mrope_interleaved": True}}


def preparar_base(gguf, carpeta, sha="") -> Path:
    """Deja en `carpeta` lo que esperan los talleres: config.json, tokenizer.json y dónde está el fichero."""
    from entrenar.desempaquetar import _leer, vocabulario

    carpeta, gguf = Path(carpeta), Path(gguf).resolve()
    b = carpeta / "base.json"
    if not b.exists() or (ya := json.loads(b.read_text())).get("gguf") != str(gguf) or sha and ya.get("modelo_sha256") != sha or "rope_parameters" not in (carpeta / "config.json").read_text():
        lector, campos = _leer(gguf)
        vocab = next(int(t.shape[1]) for t in lector.tensors if t.name == "token_embd.weight")
        fo.guardar_json(carpeta / "config.json", config_gguf(campos, vocab))
        vocabulario(campos).save(str(carpeta / "tokenizer.json"))
        fo.guardar_json(b, {"gguf": str(gguf), "modelo_sha256": sha})
    return carpeta


def comprobado(gguf, trabajo) -> str:
    """El sha256 del fichero. Son 22 GB: se apunta, y si no cambian ni su tamaño ni su fecha no se vuelve a calcular."""
    gguf, f = Path(gguf).resolve(), Path(trabajo) / "comprobado.json"
    es = [str(gguf), (x := gguf.stat()).st_size, x.st_mtime_ns]
    ya = json.loads(f.read_text()) if f.exists() else {}
    if ya.get("fichero") != es:
        ya = {"fichero": es, "sha256": fo.sha_fichero(gguf)}
        fo.guardar_json(f, ya)
    return ya["sha256"]


# --- Escribir ---


SIN_MEMORIA = re.compile(r"out of memory|alloc|no se puede abrir lo aprendido|no cabe", re.I)


class EscritorLlama:
    """Se usa como `escribir.Escritor`. Cada `escribir` abre el motor, contesta todo y lo cierra: con sus bibliotecas (motor_llama.py) o, si eso falla, con su servidor."""

    FIJO, FIJO_SERVIDOR = 22.5e9, 22.9e9  # lo que ocupa en la tarjeta el fichero sin la tabla de entrada, más sus cuentas (21,7 en una RTX 3090 y una 5090) y 0,8 GB de margen.
    # Con 0,3 no bastaba: el 31-12-2026, en seis RTX 3090, el escritor se quedó sin memoria en uno de cada cinco lotes, y volver a abrirlo cuesta más que escribir cuatro menos a la vez.
    POR_FICHA, POR_RANURA = 21000, 80e6  # la memoria de cada respuesta: la de atención normal, por ficha, y la de atención lineal, fija
    FIJO_FUERA, FILAS_FUERA = 3.3e9, 8  # lo mismo, sin los especialistas; y las respuestas a la vez, que con ellos fuera cunden menos

    def __init__(self, gguf, man: dict, config: dict, formas: dict, *, filas=0, max_fichas=2048, largo=4096, r=16, gpu=True, hilos=0, extra=(), clase=None, espera=900, rapido=True):
        from comun.servidor import Servidor

        self.gguf, self.man, self.config, self.formas, self.max_fichas, self.largo, self.r, self.gpu = Path(gguf), man, config, formas, max_fichas, -(-largo // 256) * 256, r, gpu
        self.filas, self.hilos, self.extra, self.clase, self.espera = filas, hilos or min(8, os.cpu_count() or 4), ["-fit", "off", *extra], clase or Servidor, espera
        self.fin, self.mu, self.leidas, self.escritas = set(man["fin"]), ru.Muestreo.de_manifiesto(man), 0, 0
        self.carpeta = Path(tempfile.mkdtemp(prefix="anadido-", dir="/dev/shm" if Path("/dev/shm").is_dir() else None))
        self.lora, self.tiempos, self.rapido, self.cache, self.cache_cpu = None, {}, rapido, 0, 0.0
        if config.get("model_type") == "qwen3_5_text":
            self.FIJO, self.FIJO_SERVIDOR, self.POR_FICHA, self.POR_RANURA = lo_que_ocupa(config, self.gguf.stat().st_size)
        self.fijas = {"samplers": ["temperature", "min_p"], "min_p": self.mu.min_p_mil / 1000, "min_keep": 0, "cache_prompt": False, "return_tokens": True, "stream": False,
                      "logit_bias": [[t, False] for t in sorted(set(man.get("prohibidas") or []) - self.fin)], "response_fields": ["tokens", "stop_type", "tokens_predicted", "tokens_evaluated"]}

    def poner(self, plano: np.ndarray | None) -> None:
        """Lo aprendido con lo que se escribe a partir de ahora; None: el modelo de partida."""
        self.lora = None if plano is None else anadido_gguf(plano, self.formas, self.config, self.r, self.carpeta / "anadido.gguf")

    def repartir(self, libre: int, filas=0) -> None:
        """Con esa memoria de tarjeta libre, cuántas respuestas a la vez. Si no cabe el modelo entero, los especialistas se quedan en la memoria del ordenador y en la tarjeta van los
        más usados: entonces son menos respuestas y lo demás se le da a ellos."""
        una = self.POR_RANURA + self.POR_FICHA * self.largo
        caben = int((libre - (self.FIJO if self.rapido else self.FIJO_SERVIDOR)) / una)
        if caben >= 4:
            self.filas, self.cache = filas or min(64, caben), 0
        else:
            self.filas = filas or self.FILAS_FUERA
            self.cache = int((libre - self.FIJO_FUERA - self.filas * una) / (1 << 20))
            if self.cache < 1024:
                raise SystemExit("en esta tarjeta no cabe ni lo imprescindible para escribir")

    def _abrir(self):
        from comun.servidor import ErrorMotor

        while True:
            try:
                return self.clase(self.gguf, contexto=self.largo, ranuras=self.filas, hilos=self.hilos, gpu=self.gpu, lora=self.lora,
                                  extra=[*self.extra, *(["-cmoe", "-lm", "none", "--moe-cache-mib", str(self.cache), "--moe-cache-cpu-share", str(self.cache_cpu)] if self.cache else [])], espera=self.espera).__enter__()
            except ErrorMotor as e:
                antes = (self.filas, self.cache)
                self._menos()
                if antes == (self.filas, self.cache):
                    raise SystemExit(f"llama-server no arranca: {str(e)[-1500:]}") from e
                print(f"el motor no arranca con {antes[0]} respuestas a la vez ({str(e).strip().splitlines()[-1][:160]}); se prueba con {self.filas}", flush=True)

    def _menos(self) -> None:
        """Casi siempre que no arranca es que no cabe."""
        if self.cache > 3000:
            self.cache -= 1024
        elif self.filas > 2:
            self.filas = self.filas * 4 // 5

    def escribir(self, peticiones: list) -> list[dict]:
        """{"f": fichas, "x": final} de cada una, y en "z" la ficha con la que terminó."""
        r, t0 = [None] * len(peticiones), time.monotonic()
        if self.rapido:
            self._con_la_biblioteca(peticiones, r)
        if None in r:
            self._con_el_servidor(peticiones, r)
        self.tiempos["todo"] = round(time.monotonic() - t0, 1)
        self.leidas += sum(len(p.entrada) for p in peticiones)
        self.escritas += sum(len(y["f"]) for y in r)
        return r

    def _con_la_biblioteca(self, peticiones: list, r: list) -> None:
        """Con motor_llama.py, que va varias veces más deprisa. Lo que no llegue a escribir lo hace el servidor: salen las mismas fichas."""
        from comun.servidor import _morir_con_el_padre, carpeta_motor

        d, caidas = carpeta_motor(), 0
        while caidas < 3 and (faltan := [i for i, y in enumerate(r) if y is None]):
            q = {"gguf": str(self.gguf), "lora": str(self.lora) if self.lora else "", "ranuras": self.filas, "largo": self.largo, "hilos": self.hilos, "gpu": self.gpu, "temperatura": self.mu.temp,
                 "cache_mib": self.cache, "cache_cpu": self.cache_cpu,
                 "min_p": self.mu.min_p_mil / 1000, "prohibidas": [t for t, _ in self.fijas["logit_bias"]], "fin": sorted(self.fin),
                 "peticiones": [{"x": peticiones[i].entrada, "s": semilla32(peticiones[i].semilla) if peticiones[i].azar else None, "n": peticiones[i].tope or self.max_fichas} for i in faltan]}
            amb = os.environ | {"LLAMA_DIR": str(d), "LD_LIBRARY_PATH": f"{d}:{os.environ.get('LD_LIBRARY_PATH', '')}".rstrip(":")}
            with tempfile.TemporaryFile() as err:
                p = subprocess.Popen([sys.executable, "-m", "enjambre.motor_llama"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=err, env=amb, cwd=Path(__file__).resolve().parents[1],
                                     start_new_session=True, preexec_fn=_morir_con_el_padre)
                guardia, hechas = threading.Timer(self.espera + 0.2 * sum(x["n"] for x in q["peticiones"]), p.kill), 0
                guardia.start()
                try:
                    with p.stdin as e:
                        e.write(json.dumps(q).encode())
                    for l in p.stdout:
                        x = json.loads(l)
                        if "i" in x:
                            r[faltan[x["i"]]] = {k: x[k] for k in ("f", "x", "z") if k in x}
                            hechas += 1
                        self.tiempos = {"abrir": x["abierto"]} if "abierto" in x else self.tiempos | {"escribir": x["fin"].pop("segundos")} | x["fin"] if "fin" in x else self.tiempos
                except (OSError, ValueError):
                    p.kill()
                except BaseException:  # se para a mitad: quien aprende va a volver a la tarjeta, y tiene que estar libre
                    p.kill()
                    p.wait()
                    raise
                finally:
                    guardia.cancel()
                if (c := p.wait()) == 0:
                    return
                err.seek(max(0, err.seek(0, 2) - 20_000))
                porque = por_que_ha_caido(err.read().decode("utf-8", "replace"))
            caidas += 1
            print(f"el escritor rápido ha acabado con {c} ({porque}); faltan {r.count(None)} respuestas", flush=True)
            if c == OTRA_VERSION:
                break
            if not hechas or SIN_MEMORIA.search(porque):  # con las mismas a la vez volvería a pasar
                self._menos()
        self.rapido, self.filas = False, max(1, self.filas * 5 // 6)  # el servidor ocupa algo más
        print("se sigue con el servidor del motor", flush=True)

    def _con_el_servidor(self, peticiones: list, r: list) -> None:
        from comun.servidor import ErrorMotor

        for caidas in range(4):
            t0, faltan = time.monotonic(), [i for i, y in enumerate(r) if y is None]
            s = self._abrir()
            t1 = time.monotonic()
            try:
                def una(i):
                    r[i] = self._leer(s.pedir("/completion", self._cuerpo(peticiones[i]), espera=3600))
                with ThreadPoolExecutor(self.filas) as g:
                    for x in [g.submit(una, i) for i in faltan]:
                        x.result()
                return
            except ErrorMotor as e:  # lo ya escrito vale: cada respuesta depende solo de su semilla
                print(f"el motor se ha caído ({str(e).strip().splitlines()[-1][:200]}); faltan {r.count(None)} respuestas, van {caidas + 1} caídas", flush=True)
            finally:
                t2 = time.monotonic()
                s.__exit__(None, None, None)
                self.tiempos = {"abrir": round(t1 - t0, 1), "escribir": round(t2 - t1, 1), "cerrar": round(time.monotonic() - t2, 1)}
        raise SystemExit("el motor no aguanta: se ha caído cuatro veces seguidas")

    def _cuerpo(self, p) -> dict:
        azar = {"temperature": self.mu.t_mil / 1000, "seed": semilla32(p.semilla)} if p.azar else {"temperature": 0.0, "samplers": ["temperature"]}
        return self.fijas | azar | {"prompt": p.entrada, "n_predict": p.tope or self.max_fichas}

    def _leer(self, r: dict) -> dict:
        f = r["tokens"]
        if r["stop_type"] == "eos" and f and f[-1] in self.fin:
            return {"f": f[:-1], "x": "eog", "z": f[-1]}
        # El motor no sabe parar un bucle: se corta aquí donde se habría cortado. Lo que se repasa es lo que queda.
        if (n := donde_se_repite(f)) is not None:
            return {"f": f[:n], "x": "bucle"}
        return {"f": f, "x": "largo"}

    def cerrar(self) -> None:
        shutil.rmtree(self.carpeta, ignore_errors=True)


def lo_que_ocupa(c: dict, bytes_del_fichero: int) -> tuple[float, float, float, float]:
    """FIJO, FIJO_SERVIDOR, POR_FICHA y POR_RANURA de un modelo sin especialistas, que cabe entero: el fichero, medio GB de cuentas y 0,8 de margen; y la memoria de cada respuesta, sacada de sus medidas
    (con las del modelo grande salen 20.480 bytes y 66 MB, y lo medido son 21.000 y 80)."""
    lineales = c["layer_types"].count("linear_attention")
    v, k = c["linear_num_value_heads"], c["linear_num_key_heads"]
    estado = v * c["linear_key_head_dim"] * c["linear_value_head_dim"] + (c["linear_conv_kernel_dim"] - 1) * (2 * k * c["linear_key_head_dim"] + v * c["linear_value_head_dim"])
    return bytes_del_fichero + 1.3e9, bytes_del_fichero + 1.7e9, 4.1 * (len(c["layer_types"]) - lineales) * c["num_key_value_heads"] * c["head_dim"], 1.2 * 4 * lineales * estado


def por_que_ha_caido(dice: str) -> str:
    """De lo último que dijo el motor, lo que explica la caída. Cuando aborta, escribe la causa y detrás por dónde iba el programa, que no dice nada."""
    ls = [l.strip() for l in dice.splitlines() if l.strip()]
    causas = [l for l in ls if any(x in l for x in ("GGML_ASSERT", "ggml_abort", "CUDA error", "out of memory", "failed", "terminate called", "what():", "Error"))]
    return " / ".join(dict.fromkeys(causas[-3:] or ls[-1:]))[:400]


def donde_se_repite(f: list) -> int | None:
    """Cuántas fichas lleva la respuesta la primera vez que las últimas 96 son un trozo de 24 o menos repetido. Con 96 iguales a las de 24 antes ya está: se mira a la vez."""
    if len(f) < ru.VENTANA_BUCLE:
        return None
    a = np.asarray(f)
    mejor = None
    for b in range(1, ru.BLOQUE_BUCLE + 1):
        v = (ru.VENTANA_BUCLE + b - 1) // b * b - b  # seguidas que tienen que ser iguales a la de b antes
        igual = np.concatenate([[0], np.cumsum(a[b:] != a[:-b])])  # cuántas distintas van
        if len(igual) > v and len(j := np.flatnonzero(igual[v:] == igual[:-v])):
            n = int(j[0]) + v + b
            mejor = n if mejor is None else min(mejor, n)
    return mejor


# --- Los pesos: abrirlos, sacarlos de la tarjeta y volverlos a poner ---


def cargar(gguf: Path, objetivos: str, r: int, azar: bytes, largo: int):
    """El modelo entero en la tarjeta, con su añadido, como en la guía de Unsloth para GGUF, y con los valores de partida de la mesa."""
    from unsloth import FastLanguageModel

    m, _ = FastLanguageModel.from_pretrained(model_name=str(gguf.parent), gguf_file=gguf.name, gguf_packed=True, offload_layers=0, max_seq_length=largo)
    piezas = list(modelos.familia(m.config.to_dict()).conjuntos[objetivos])
    m = FastLanguageModel.get_peft_model(m, r=r, target_modules=piezas, lora_alpha=2 * r, lora_dropout=0, bias="none", use_gradient_checkpointing=False, random_state=0)
    with torch.no_grad():
        for n, p in mo.parametros(m).items():
            p.data = p.data.to(torch.float32)
            p.copy_(torch.from_numpy(mo.inicio_a(azar, n, tuple(p.shape))) if ".lora_A." in n else torch.zeros_like(p))
    return m.eval()


PEQUENO = {"ffn_gate_inp.weight": "mlp.gate.weight", "ffn_gate_inp_shexp.weight": "mlp.shared_expert_gate.weight"}


class _En32(torch.nn.Linear):
    """Una pieza que en el fichero está en 32 bits: la cuenta va en 32 y se redondea solo lo que sale."""

    def forward(self, x):
        return torch.nn.functional.linear(x.to(torch.float32), self.weight).to(x.dtype)


@torch.no_grad()
def en_32_bits(m, gguf: Path, config: dict) -> int:
    """Lo pequeño (normas, convoluciones, constantes de la atención lineal y quién elige a los especialistas) está en el fichero en 32 bits, y el motor lo usa así. Unsloth lo
    deja en 16. Con el modelo minúsculo, ponerlo en 32 baja a un tercio lo que se separa de unas cuentas exactas: de 0,14 a 0,045 de media por opción."""
    from gguf import GGMLQuantizationType, GGUFReader

    from entrenar.desempaquetar import QWEN35_CAPA, deshacer_qwen35

    m, nombres, n = mo.sin_envoltorio(m), QWEN35_CAPA | PEQUENO, 0
    for t in GGUFReader(str(gguf)).tensors:
        if t.tensor_type != GGMLQuantizationType.F32:
            continue
        if t.name.startswith("blk."):
            _, i, resto = t.name.split(".", 2)
            nombre = f"model.layers.{i}.{nombres[resto]}"
        else:
            nombre = {"output_norm.weight": "model.norm.weight"}[t.name]
        x = np.asarray(t.data, np.float32)
        x = deshacer_qwen35(nombre, x.reshape([d for d in x.shape if d > 1] or [1]), config)
        ruta, _, hoja = nombre.rpartition(".")
        s = m.get_submodule(ruta)
        p = getattr(s, hoja)
        if p.numel() != x.size or p.dtype not in (torch.bfloat16, torch.float32) or float((p.float().cpu() - torch.from_numpy(np.array(x)).view(p.shape)).abs().max()) > 0.01 * float(abs(x).max()) + 1e-6:
            raise SystemExit(f"{nombre}: lo que ha cargado Unsloth no es lo que hay en el fichero")
        setattr(s, hoja, torch.nn.Parameter(torch.from_numpy(np.array(x)).view(p.shape).to(p.device), requires_grad=False))
        if type(s) is torch.nn.Linear:
            s.__class__ = _En32
        elif nombre.endswith(".mlp.gate.weight"):
            s.register_forward_pre_hook(lambda _, a: (a[0].to(torch.float32), *a[1:]))
            s.register_forward_hook(lambda _, __, o: (o[0], o[1].to(torch.bfloat16), *o[2:]))
        n += 1
    return n


class Mudanza:
    """Los pesos que no se aprenden, fuera de la tarjeta mientras escribe el motor."""

    def __init__(self, m, gguf: Path):
        self.sitios = []  # [tensor, dónde estaba, de dónde se vuelve a leer]
        del_fichero = _especialistas(m, gguf)
        for p in [*(p for p in m.parameters() if not p.requires_grad), *m.buffers()]:
            if p.device.type == "cuda" and p.numel() > 1 << 16:
                self.sitios.append((p, p.device, del_fichero.get(id(p)) or [p.data.to("cpu")]))
        self.dentro = True

    def bytes(self) -> int:
        return sum(sum(t.numel() * t.element_size() for t in de) for _, _, de in self.sitios)

    def salir(self) -> None:
        if self.dentro:
            for p, _, _ in self.sitios:
                p.data = torch.empty(0, dtype=p.dtype)
            self.dentro = False
            torch.cuda.empty_cache()

    def volver(self) -> None:
        if not self.dentro:
            for p, d, de in self.sitios:
                if len(de) == 1:
                    p.data = de[0].to(d)
                else:  # dos piezas del fichero, puerta y subida, juntas por especialista
                    n = de[0].shape[1]
                    p.data = torch.empty(de[0].shape[0], 2 * n, de[0].shape[2], dtype=de[0].dtype, device=d)
                    p.data[:, :n], p.data[:, n:] = de[0].to(d), de[1].to(d)
            self.dentro = True


def _especialistas(m, gguf: Path) -> dict:
    """{id del tensor: [sus trozos del fichero, sin copiar]}. Solo los que se ha comprobado que son, byte a byte, lo que hay en la tarjeta."""
    from gguf import GGUFReader

    ts, r = {t.name: t for t in GGUFReader(str(gguf)).tensors}, {}
    for i, c in enumerate(mo.sin_envoltorio(m).model.layers):
        e = getattr(c.mlp, "experts", None)
        for nombre, cuales in (("gate_up_proj", ("gate", "up")), ("down_proj", ("down",))):
            p, de = getattr(e, nombre, None), [ts.get(f"blk.{i}.ffn_{x}_exps.weight") for x in cuales]
            if p is None or None in de or p.dtype != torch.uint8:
                continue
            de = [torch.from_numpy(np.asarray(t.data).reshape(np.asarray(t.data).shape[-3:])) for t in de]  # algunos ficheros guardan siempre cuatro medidas
            n = de[0].shape[1]
            if all(x.dim() == 3 and x.shape == de[0].shape for x in de) and tuple(p.shape) == (de[0].shape[0], len(de) * n, de[0].shape[2]) and all(
                    torch.equal(p.data[j, k * n:(k + 1) * n].cpu(), x[j]) for k, x in enumerate(de) for j in (0, p.shape[0] - 1)):
                r[id(p)] = de
    return r


class SalidaQ4:
    """Los logits, siempre en 32 bits, con la tabla de salida cerrada en sus 4 u 8 bits: se abren solo las filas que hacen falta."""

    TROZO = 1 << 28  # números de 32 bits que se calculan a la vez, como mucho

    def __init__(self, m, prohibidas):
        self.c = mo.sin_envoltorio(m).lm_head
        self.proh = torch.tensor(sorted(prohibidas), dtype=torch.int64)
        self.n, self.ancho = self.c.out_features, self.c.in_features

    def filas(self, cuales):
        if hasattr(self.c, "weight_packed"):
            from unsloth.kernels.gguf_reference import dequantize_gguf

            b = self.c.weight_packed[cuales]
            return dequantize_gguf(b, self.c.ggml_type, (b.shape[0], self.ancho), torch.float32)
        return self.c.weight[cuales].to(torch.float32)

    @torch.no_grad()
    def mejores(self, h, k: int):
        """(valores, fichas) de las k mejores de cada posición, de más a menos."""
        h, v, i = h.detach().to(torch.float32), None, None
        paso = min(self.n, max(k, self.TROZO // max(1, h.shape[0]) // 4))
        for a in range(0, self.n, paso):
            l = h @ self.filas(slice(a, a + paso)).T
            if len(p := self.proh[(self.proh >= a) & (self.proh < a + paso)]):
                l[:, (p - a).to(l.device)] = -math.inf
            x, j = l.topk(min(k, l.shape[1]), dim=-1)
            v, i = (x, j + a) if v is None else (torch.cat([v, x], -1), torch.cat([i, j + a], -1))
            v, o = v.topk(min(k, v.shape[1]), dim=-1)
            i = i.gather(-1, o)
        return v, i

    def de(self, h, fichas):
        """Logits solo de unas fichas por posición: h [posiciones, ancho], fichas [posiciones, k]. La derivada pasa a h."""
        w = self.filas(fichas.reshape(-1)).view(*fichas.shape, self.ancho)
        return torch.bmm(w, h.to(torch.float32)[..., None])[..., 0]


# --- El taller ---


LARGO, MAXIMAS = 700, 16384  # al medir: fichas de una respuesta normal, y como mucho a la vez


class TallerPC(Taller):
    motor: dict = {}  # opciones para EscritorLlama; las pone quien arranca o una prueba
    ENTERO = 23.5e9  # con esta tarjeta cabe entero el modelo grande. Con menos se abre de otra forma (abrir_pc.py), que hoy el programa no ofrece: interno/ensenar/puede.go. Así se abren también los que no tienen especialistas

    def _cargar(self, base, _tipo: str, filas: int, _acelerar: bool) -> None:
        a = self.a
        if not self.escrita:
            raise SystemExit("con dos programas distintos se aprende de la ficha escrita: ajustes objetivo=escrita")
        t, self.config = time.time(), mo.leer_config(base)
        gguf = Path(json.loads((Path(base) / "base.json").read_text())["gguf"])
        largo = max(map(len, self.entradas.values())) + a["max_fichas"] + 1
        if self.config["model_type"] == "qwen3_5_moe_text" and (self.d == "cpu" or torch.cuda.mem_get_info()[1] >= self.ENTERO):
            self.m = cargar(gguf, a["objetivos"], a["r"], self.azar, largo)
            en_32_bits(self.m, gguf, self.config)
            self.pesos = Mudanza(self.m, gguf)
        else:
            self.m, self.pesos = abrir_pc.abrir(gguf, self.config, a["objetivos"], a["r"], self.azar, self.d)
        mo.poner_tope(self.m, a.get("tope_ficha") or 0.0)
        self.sal = SalidaQ4(self.m, self.man.get("prohibidas") or [])
        formas = {n: tuple(p.shape) for n, p in mo.parametros(self.m).items()}
        self.esc = EscritorLlama(gguf, self.man, self.config, formas, filas=filas, max_fichas=a["max_fichas"], largo=largo, r=a["r"], gpu=self.d != "cpu", **self.motor)
        if self.d != "cpu":
            self.pesos.salir()
            self.esc.repartir(torch.cuda.mem_get_info()[0], filas)
            self.pesos.volver()
        self.esc.filas = self.esc.filas or 4
        print(f"PC: abierto en {time.time() - t:.0f} s{self._memoria()}; al escribir salen {self.pesos.bytes() / 1e9:.1f} GB y caben {self.esc.filas} respuestas a la vez"
              + (f", con {self.esc.cache} MiB para los especialistas más usados" if self.esc.cache else ""), flush=True)

    def _memoria(self) -> str:
        if self.d == "cpu":
            return ""
        libre, total = torch.cuda.mem_get_info()
        return f"; libres {libre / 1e9:.1f} de {total / 1e9:.0f} GB, los míos {torch.cuda.memory_allocated() / 1e9:.1f}"

    def poner(self, plano: np.ndarray) -> None:
        super().poner(plano)
        self.esc.poner(plano)

    def _escribir(self, ps) -> list[dict]:
        self._soltar()
        self.pesos.salir()
        try:
            return self.esc.escribir(ps)
        finally:
            self.pesos.volver()

    def _contar_filas(self) -> int:
        self.llena = max(1, self.esc.filas // self.a["respuestas"])
        return self.esc.filas

    # --- Aprender ---

    def _sorteo(self, g: list[dict], h):
        """El que hizo el motor, con lo que calcula quien aprende. Una ficha escrita que está a menos de HOLGURA de salir aquí se da por buena: son los decimales de otro programa."""
        u = torch.from_numpy(np.concatenate([sorteos(f["semilla"], en.posiciones(f)) for f in g])).to(h.device)
        v, i = self.sal.mejores(h, self.mu.k)
        ids, dentro, lugar, o = sortear(v, i, u, self.mu)
        if "dadas" in g[0]:
            dadas = torch.tensor([t for f in g for t in f["dadas"]], device=h.device)
            o = torch.where(lejania(v, i, u, dadas, self.mu) <= HOLGURA, dadas, o)
        return ids, dentro, lugar, o

    def gradiente(self, filas: list[dict]):
        """`cambiadas` sale de las fichas lejanas (_sorteo solo cambia esas)."""
        g, z = super().gradiente(filas)
        n = max(1, z["posiciones"])
        return g, z | {"cambiadas": min(1.0, VECES * max(0.0, round(z["cambiadas"] * n) - PERDONADAS) / n)}

    @torch.no_grad()
    def lejanias(self, filas: list[dict]) -> np.ndarray:
        """La lejanía de cada ficha escrita."""
        r = []
        for g in en.grupos(filas, self.a_la_vez):
            h = en.ocultos_respuesta(self.m, g, self.d)
            u = torch.from_numpy(np.concatenate([sorteos(f["semilla"], en.posiciones(f)) for f in g])).to(h.device)
            r.append(lejania(*self.sal.mejores(h, self.mu.k), u, torch.tensor([t for f in g for t in f["dadas"]], device=h.device), self.mu).cpu().numpy())
        return np.concatenate(r)

    @torch.no_grad()
    def diferencias(self, filas: list[dict]) -> dict:
        """De las fichas escritas, cuántas no serían las mismas aquí y cuántas ni entrarían en el sorteo."""
        n = otras = fuera = 0
        for g in en.grupos(filas, self.a_la_vez):
            ids, dentro, _, o = self._sorteo(g, en.ocultos_respuesta(self.m, g, self.d))
            y = torch.tensor([t for f in g for t in f["dadas"]], device=self.d)
            n, otras, fuera = n + len(y), otras + int((o != y).sum()), fuera + int((~((ids == y[:, None]) & dentro).any(-1)).sum())
        return {"fichas": n, "cambiadas": round(otras / max(1, n), 5), "fuera": round(fuera / max(1, n), 5)}

    def afinar(self, avisar=print) -> None:
        """Cuántas fichas a la vez, volviendo a calcular cada capa: se dobla mientras quepan y compense."""
        if self.d == "cpu":
            return
        self.sin_ahorro, r, filas = 0, [], 1
        while filas * LARGO <= MAXIMAS:
            ocupa, rapidez = self._probar(filas)
            if ocupa is not None:  # la primera vez con cada tamaño se preparan sus núcleos, y son de 15 a 30 segundos que no cuentan
                ocupa, rapidez = self._probar(filas)
            if ocupa is None:
                break
            r.append((rapidez, filas * LARGO, ocupa))
            avisar(f"aprender con {filas * LARGO} fichas a la vez: {rapidez:.0f} fichas/s, {ocupa / 1e9:.1f} GB{self._memoria()}")
            if len(r) > 1 and rapidez < 1.05 * r[-2][0]:
                break
            filas *= 2
        if not r:
            raise SystemExit("no cabe aprender en esta tarjeta")
        self.a_la_vez = max(r)[1]
        self._soltar()
        avisar(f"PC: se aprende con {self.a_la_vez} fichas a la vez a {max(r)[0]:.0f} fichas/s{self._memoria()}; se escriben {self._contar_filas()} respuestas a la vez")

    def _probar(self, filas: int) -> tuple[float | None, float]:
        """(lo más que ha ocupado, fichas por segundo) al aprender de golpe de unas respuestas inventadas de LARGO fichas; None si no cabe."""
        x = (next(iter(self.entradas.values())) * LARGO)[:LARGO]
        g = [{"e": self.ids[0], "t": (0, fo.CERO, i), "a": i, "x": x[:100], "y": x[100:], "fin": False, "dadas": x[100:], "semilla": i, "ventaja": 1e-6} for i in range(filas)]
        self._soltar()
        torch.cuda.reset_peak_memory_stats()
        antes, t, cabe = torch.cuda.memory_allocated(), time.time(), True
        try:
            self._perdida(g)[0].backward()
            torch.cuda.synchronize()
        except torch.OutOfMemoryError:
            cabe = False
        ocupa, s = torch.cuda.max_memory_allocated() - antes, time.time() - t
        for p in self.ps.values():
            p.grad = None
        return (ocupa if cabe else None), filas * LARGO / s
