"""Qwen4 estudia el cuaderno común en una RTX 5090 y contesta las mismas preguntas antes y después. De un tirón y sin nadie delante.

    python3 -m abierto.estudiar_qwen4 --cuaderno cuaderno.jsonl --preguntas preguntas.jsonl --salida R [--trabajo /w/q4] [--minutos 20]

Deja en R: antes.jsonl y despues.jsonl ({"id", "texto", "final": "eog|largo|bucle", "fichas"}), anadido.gguf, resumen.json y registros/. Lo que ya está hecho no se
repite: si se corta, la misma orden sigue por donde iba. Lo que hay que mirar en el registro empieza por «GRANDE:».

1. A la vez: baja los pesos (36,6 GB), el motor (0,8 GB) y los programas (3,3 GB), todo con su sha256.
2. Contesta las preguntas con llama.cpp: varias a la vez, sin azar, sin pensar en voz alta y con 2.048 fichas como mucho.
3. Estudia con Unsloth encima del mismo fichero de 4 bits. Aprendizaje normal, solo de la respuesta: el enunciado se lee, pero no se aprende a escribirlo. Las fichas
   las saca el propio llama.cpp, así que se estudia exactamente lo que luego se recibe.
4. Contesta otra vez lo mismo con lo aprendido puesto (--lora) y con los mismos ajustes.

Si algo falla: el motor se busca en tres sitios; si no arranca con tantas preguntas a la vez, con menos; y si Unsloth no puede con el fichero, se prueba con sus cuentas
de GGUF de siempre y, si tampoco, con los pesos de bitsandbytes que da su guía (45 GB más). Quien dirige y quien contesta solo usan la biblioteca estándar.
Cualquiera puede repetirlo en su máquina: no hace falta ninguna clave ni ningún sitio nuestro.
"""

from __future__ import annotations

import argparse
import hashlib
import importlib.util
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import tarfile
import threading
import time
import traceback
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from comun.servidor import VERSION_MOTOR, ErrorMotor, Servidor
from entrenar import conversor
from entrenar import formatos as fo

from .reloj import Reloj

MEJORA = Path(__file__).resolve().parents[1]

# --- De dónde sale cada cosa. Leído el 30-12-2026:
#   [G]uía de Qwen4: https://unsloth.ai/docs/models/qwen4/train.md, «SFT recipe», «Save and export» y «Fine-tuning tips»
#   guía de GGU[F]: https://unsloth.ai/docs/get-started/fine-tuning-llms-guide/gguf-training.md
#   [C]uaderno oficial: https://github.com/unslothai/notebooks/blob/main/nb/Qwen4_(35B_A3B)-GGUF_Conversational_Q4_K_XL.ipynb
#   [M]odelo: https://unsloth.ai/docs/models/qwen4.md, «Run Qwen4 in llama.cpp»
PIEZAS = ["q_proj", "k_proj", "v_proj", "o_proj", "in_proj_qkv", "in_proj_z", "out_proj"]  # G. Sin los especialistas, que serían 0,9 mil millones de números más (C)
R, ALFA, LR, SUBIDA, DECAE, SEMILLA = 16, 16, 2e-4, 5, 0.001, 3407  # G: r, lora_alpha, learning_rate, warmup_steps, weight_decay y random_state
ACUMULAR = 4  # G: per_device_train_batch_size 1 y gradient_accumulation_steps 4
OPTIMIZADOR = "adamw_torch"  # G: «Use this for MoE models for now»; el de 8 bits que pone C mueve demasiado algunos pesos
# M: la tabla de 11,5 GB se lee del disco según hace falta. Y sin «flash attention»: con ella y CUDA, Qwen4 se cae a veces al leer mucho seguido; sin ella, 8 de 8 bien
# (https://github.com/ggml-org/llama.cpp/issues/33871, abierto en diciembre).
PARA_QWEN4 = ["-lm", "mmap", "-lzm", "on", "-ot", "per_layer_token_embd=CPU", "-fa", "off"]

HF = "https://huggingface.co"
PESOS = {"lista": "pesos-qwen4-q4.json", "repo": "unsloth/Qwen4-35B-A3B-GGUF", "revision": "e1bd2361e113c6445bcacb4f1f9c8b99e46a2dda", "gguf": "UD-Q4_K_XL/Qwen4-35B-A3B-UD-Q4_K_XL-00001-of-00002.gguf",
         "ficheros": [("UD-Q4_K_XL/Qwen4-35B-A3B-UD-Q4_K_XL-00001-of-00002.gguf", 25096552544, "a890a0e126b81d9718d67d35f848c6e92d63d25e34984d4d2d663cedb40fd9ce"),
                      ("UD-Q4_K_XL/Qwen4-35B-A3B-UD-Q4_K_XL-00002-of-00002.gguf", 11520258240, "419b93856e79a6f2338160d98d3b6b75042c57786af92c3010405b7b808dc4b4")]}
BNB = "unsloth/Qwen4-35B-A3B-unsloth-bnb-4bit"  # G: «Pre-quantized bnb-4bit»; es el último recurso
# El motor ya compilado, de las publicaciones oficiales de llama.cpp. La b13368 lleva Qwen4 (arquitectura qwen4exp) y la RTX 5090. sha256 sacados al bajarlos el 30-12-2026.
_GH = "https://github.com/ggml-org/llama.cpp"
_BIN = f"{_GH}/releases/download/{VERSION_MOTOR}/%sllama-{VERSION_MOTOR}-bin-ubuntu-cuda-%s-x64.tar.gz"
MOTORES = [[(_BIN % ("", "12.8"), 242645820, "ded84158a9ea5af84349398dee449a17ab266584a2aa77ddfd1cf8dd7729cf82"), (_BIN % ("cudart-", "12.8"), 594379620, "c9bd3c9415eecbd5295e160845264d153e6715977be83b3469130d2900f5bc22")],
           [(_BIN % ("", "13.5"), 227579048, "5e02a5c20816617e12a1a80bccb28adb796effd60a277280bedece458d7f3ebd"), (_BIN % ("cudart-", "13.5"), 444080035, "23b3f4a151e762dc15690450a4504b6d0e32cce441a6b6fbe9ae9c5cb3cb875d")]]
UV = "uv==0.11.32 --hash=sha256:3da76cd4e2697de30928b8a8524bd39183ac1e08cb7e72833807c022b7cba6c4"
# F: con ese ajuste no cambia a sus cuentas de INT8, que en una 5090 pone solo; y sin conexión no usa cuentas compiladas que baja de Hugging Face al abrirse.
INTENTOS = [("gguf", {}), ("gguf", {"UNSLOTH_GGUF_LORA_INT8": "0", "HF_HUB_OFFLINE": "1"}), ("bnb", {})]


def di(t: str) -> None:
    print("GRANDE:", t, flush=True)


# --- Lo que hace falta en la máquina ---


def correr(a, nombre: str, orden: list, minutos=30.0, **entorno) -> int:
    """Una orden con su registro aparte. Por pantalla solo sale lo suyo que empieza por GRANDE o PESOS y, si falla, el final. En `entorno`, None quita esa variable."""
    f = a.salida / "registros" / f"{nombre}.txt"
    f.parent.mkdir(parents=True, exist_ok=True)
    with open(f, "ab") as reg:
        p = subprocess.Popen(list(map(str, orden)), stdout=subprocess.PIPE, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL, cwd=MEJORA, start_new_session=True,
                             env={k: v for k, v in (os.environ | entorno).items() if v is not None})
        guardia = threading.Timer(60 * minutos, lambda: (di(f"{nombre}: más de {minutos:.0f} minutos; se corta"), os.killpg(p.pid, signal.SIGKILL)))
        guardia.daemon = True
        guardia.start()
        for l in p.stdout:
            reg.write(l)
            reg.flush()
            if m := re.search(rb"(?:GRANDE|PESOS): [^\r\n]*", l):
                print(m[0].decode("utf-8", "replace"), flush=True)
        r = p.wait()
        guardia.cancel()
    if r:
        cola = [x for x in f.read_text(encoding="utf-8", errors="replace").replace("\r", "\n").splitlines() if x.strip()][-12:]
        di(f"{nombre}: ha salido con {r}. Lo último que dijo ({f}):\n    " + "\n    ".join(x[:300] for x in cola))
    return r


def bajar(url: str, destino: Path, tamano: int, sha: str) -> Path:
    """Un fichero comprobado, siguiendo donde se cortó."""
    destino.parent.mkdir(parents=True, exist_ok=True)
    parte, fallos = destino.with_name(destino.name + ".parte"), 0
    while not destino.exists():
        van = parte.stat().st_size if parte.exists() else 0
        try:
            if van < tamano:
                q = urllib.request.Request(url, headers={"User-Agent": "enjambre/1"} | ({"Range": f"bytes={van}-"} if van else {}))
                with urllib.request.urlopen(q, timeout=60) as r, open(parte, "ab" if van and r.status == 206 else "wb") as g:
                    shutil.copyfileobj(r, g, 1 << 22)
            with open(parte, "rb") as g:
                if (h := hashlib.file_digest(g, "sha256").hexdigest()) != sha:
                    parte.unlink()
                    raise OSError(f"su sha256 es {h} y tiene que ser {sha}")
            parte.replace(destino)
        except OSError as e:
            fallos += 1
            if fallos > 5:
                raise SystemExit(f"no se puede bajar {url}: {e}") from e
            time.sleep(2**fallos)
    return destino


def poner_pesos(a, pesos=PESOS) -> Path:
    """Los pesos, con enjambre/pesos.py, que usa muchas conexiones; si esa pieza no está, de uno en uno."""
    if a.gguf:
        return a.gguf
    d, lista = a.trabajo / "pesos", MEJORA / "enjambre" / pesos["lista"]
    if importlib.util.find_spec("enjambre.pesos") and lista.exists():
        if r := correr(a, "pesos", [sys.executable, "-m", "enjambre.pesos", "bajar", lista, "--a", d, "--minimo", a.red_minima], 60):
            raise SystemExit(r)  # 3: la red va lenta y conviene otra máquina
    else:
        for n, tamano, sha in pesos["ficheros"]:
            di(f"bajando {n}, {tamano / 1e9:.1f} GB, por una sola conexión")
            bajar(f"{HF}/{pesos['repo']}/resolve/{pesos['revision']}/{n}", d / n, tamano, sha)
    return d / pesos["gguf"]


def sirve(d: Path, gpu: bool) -> bool:
    """¿Arranca ahí llama-server, es la versión que toca y ve la tarjeta?"""
    if not (d / "llama-server").exists():
        return False
    amb, t = os.environ | {"LD_LIBRARY_PATH": f"{d}:{os.environ.get('LD_LIBRARY_PATH', '')}".rstrip(":")}, ""
    for x in ("--version", "--list-devices"):
        try:
            r = subprocess.run([d / "llama-server", x], env=amb, capture_output=True, text=True, timeout=120)
            t += r.stdout + r.stderr
        except (OSError, subprocess.TimeoutExpired) as e:
            t += str(e)
    bien = VERSION_MOTOR[1:] in t and ("CUDA" in t or not gpu)
    di(f"motor en {d}: " + (next((l.strip() for l in t.splitlines() if "CUDA0" in l), "vale") if bien else "no sirve: " + " / ".join(t.split("\n")[-4:])[:300]))
    return bien


def poner_motor(a) -> Path:
    """llama.cpp con CUDA: el de la imagen oficial (/app), el que diga LLAMA_DIR o el publicado, para CUDA 12.8 y, si no, para la 13.5."""
    for d in filter(None, (os.environ.get("LLAMA_DIR"), "/app", *(a.trabajo / f"motor-{i}" / f"llama-{VERSION_MOTOR}" for i in range(len(MOTORES))))):
        if Path(d).exists() and sirve(Path(d), not a.cpu):
            break
    else:
        for i, trozos in enumerate(MOTORES):
            d = a.trabajo / f"motor-{i}" / f"llama-{VERSION_MOTOR}"
            for url, tamano, sha in trozos:
                f = bajar(url, a.trabajo / "bajado" / url.rsplit("/", 1)[1], tamano, sha)
                with tarfile.open(f) as t:  # las bibliotecas de CUDA van al lado de los programas, que las buscan ahí
                    for m in t.getmembers():
                        m.name = f"llama-{VERSION_MOTOR}/" + m.name.partition("/")[2]
                        t.extract(m, a.trabajo / f"motor-{i}", filter="data")
                f.unlink()
            if sirve(d, not a.cpu):
                break
        else:
            raise SystemExit("ningún llama.cpp ve la tarjeta: mira el controlador (CUDA 12.8 pide el 570 o más)")
    os.environ["LLAMA_DIR"] = str(d)
    return Path(d)


def poner_conversor(a) -> Path:
    """El conversor de llama.cpp fijado, donde lo busca Unsloth al exportar. Si no lo encuentra, clona el suyo de GitHub e instala paquetes, y eso al final del estudio."""
    d = a.trabajo / "llama.cpp"
    if not (d / "listo").exists():
        shutil.rmtree(d, ignore_errors=True)
        for x in (MEJORA.parent / "llama", os.environ.get("LLAMA_DIR", ""), "/app"):
            try:
                fs = conversor.comprobar(x)
                break
            except (ValueError, OSError):
                continue
        else:
            x, f = a.trabajo / "fuente", a.trabajo / "bajado" / "llama.cpp.tgz"
            f.parent.mkdir(parents=True, exist_ok=True)
            with urllib.request.urlopen(f"{_GH}/archive/{conversor.COMMIT}.tar.gz", timeout=120) as r:
                f.write_bytes(r.read())
            with tarfile.open(f) as t:
                t.extractall(x, filter="data")
            x = next(Path(x).iterdir())
            fs = conversor.comprobar(x)  # el resumen de GitHub puede cambiar; el de estos ficheros está fijado
        for g in fs:
            (d / g.relative_to(x)).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(g, d / g.relative_to(x))
        for n in ("src", "ggml", "common"):  # con estas tres carpetas lo da por bueno
            (d / n).mkdir(exist_ok=True)
        (d / "listo").touch()
    return d


def poner_programas(a) -> Path:
    """Python con Unsloth, en un entorno aparte: el de la imagen no se toca."""
    if a.python:
        return a.python
    venv, lista = a.trabajo / "venv", a.trabajo / "requisitos.txt"
    fo.guardar(lista, "".join(f"{n}=={v} --hash=sha256:{h}\n" for n, v, h, _ in json.loads((MEJORA / "abierto" / "requisitos-qwen4.json").read_text(encoding="utf-8"))["paquetes"]))
    marca, h = venv / "listo", fo.sha_fichero(lista)
    if not marca.exists() or marca.read_text() != h:
        t = time.monotonic()
        if not (uv := shutil.which("uv")):
            (a.trabajo / "uv.txt").write_text(UV + "\n")
            if correr(a, "programas", [sys.executable, "-m", "pip", "install", "-q", "--no-cache-dir", "--require-hashes", "--target", a.trabajo / "uv", "-r", a.trabajo / "uv.txt"], 5):
                raise SystemExit("no se ha podido instalar uv")
            uv = a.trabajo / "uv" / "bin" / "uv"
        shutil.rmtree(venv, ignore_errors=True)
        if correr(a, "programas", [uv, "venv", "--python", "3.12", venv], 5) or correr(a, "programas", [
                uv, "pip", "install", "--python", venv / "bin" / "python", "--no-deps", "--require-hashes", "-r", lista], 20, UV_HTTP_TIMEOUT="120"):
            raise SystemExit("no se han podido instalar los programas")
        marca.write_text(h)
        di(f"programas instalados en {time.monotonic() - t:.0f} s")
    return venv / "bin" / "python"


# --- Contestar ---


def en_bucle(f: list) -> bool:
    """Lo mismo que en el resto del proyecto (ruido.en_bucle): las últimas 96 fichas son cuatro veces las mismas 24."""
    return len(f) >= 96 and f[-96:] == 4 * f[-24:]


def por_lo_alto(x: dict) -> int:
    """Fichas de un enunciado, sin quedarse corto: una por cifra, por signo, por salto y por cada dos letras."""
    return len(re.findall(r"[ \t]+(?=\d)|\n|[^\w\s]|\d|_|[^\W\d_]{1,2}", (x.get("sistema") or "") + x["enunciado"]))


def fichas_de(s: Servidor, x: dict) -> list[int]:
    """Lo que recibe el modelo, con la plantilla que lleva su propio fichero y sin pensar en voz alta."""
    ms = ([{"role": "system", "content": x["sistema"]}] if x.get("sistema") else []) + [{"role": "user", "content": x["enunciado"]}]
    return s.pedir("/tokenize", {"content": s.pedir("/apply-template", {"messages": ms})["prompt"], "add_special": False, "parse_special": True})["tokens"]


def preparar_estudio(s: Servidor, cuaderno: Path, destino: Path, n: int) -> None:
    """{"id", "x": enunciado, "y": respuesta y final de turno} de cada solución, en fichas."""
    (fin,) = s.pedir("/tokenize", {"content": "<|im_end|>", "add_special": False, "parse_special": True})["tokens"]
    una = lambda x: {"id": x["id"], "x": fichas_de(s, x), "y": [*s.fichas(x["respuesta"].strip()), fin]}
    with ThreadPoolExecutor(n) as g:
        fo.guardar_jsonl(destino, g.map(una, fo.leer_jsonl(cuaderno)))


def arrancar(gguf: Path, largo: int, a_la_vez: int, gpu: bool, lora=None, extra=()) -> Servidor:
    """El motor con tantas preguntas a la vez como quepan."""
    while True:
        try:
            return Servidor(gguf, contexto=largo, ranuras=a_la_vez, hilos=min(8, os.cpu_count() or 4), gpu=gpu, lora=lora, extra=["-fit", "off", *extra]).__enter__()
        except ErrorMotor as e:
            if a_la_vez <= 4:
                raise SystemExit(f"llama-server no arranca: {str(e)[-2000:]}") from e
            di(f"con {a_la_vez} a la vez no arranca ({str(e).strip().splitlines()[-1][:200]}); se prueba con {a_la_vez * 2 // 3}")
            a_la_vez = a_la_vez * 2 // 3


def contestar(a, nombre: str, gguf: Path, lora: Path | None = None, con: dict | None = None) -> dict:
    """Las preguntas que falten. Si el motor se cae a mitad, vuelve a arrancar y sigue. `con`: los ajustes de la otra vez, para que lo único distinto sea lo aprendido."""
    for caidas in range(5):
        try:
            return _tanda(a, nombre, gguf, lora, con)
        except ErrorMotor as e:
            ultimo = str(e)
            di(f"{nombre}: el motor se ha caído ({ultimo.strip().splitlines()[-1][:300]}); van {caidas + 1}")
    raise SystemExit(f"{nombre}: el motor no aguanta: {ultimo[-1500:]}")


def _tanda(a, nombre: str, gguf: Path, lora: Path | None, con: dict | None) -> dict:
    preg, f, ficha = list(fo.leer_jsonl(a.preguntas)), a.salida / f"{nombre}.jsonl", a.salida / f"{nombre}.json"
    quien = {"preguntas": fo.sha_fichero(a.preguntas), "modelo": gguf.name, "lora": fo.sha_fichero(lora) if lora else "", "tope": a.tope}
    if f.exists() and (not ficha.exists() or {k: json.loads(ficha.read_text()).get(k) for k in quien} != quien):
        f.replace(f.with_suffix(f".viejo-{int(time.time())}"))  # eran de otras preguntas o de otro estudio
    hechas = {x["id"]: x for x in _enteras(f)}
    faltan, estudio = [x for x in preg if x["id"] not in hechas], a.salida / "estudio.jsonl"
    if not faltan and (lora or estudio.exists()):
        return json.loads(ficha.read_text())
    if hechas:  # si se cortó a media línea, lo siguiente no puede ir pegado a ese trozo
        fo.guardar_jsonl(f, hechas.values())
    antes, reloj = json.loads(ficha.read_text()) if ficha.exists() else {}, Reloj(f"GRANDE: {nombre}", cada=a.cada)
    reloj.dice = "cargando el modelo"
    with reloj:
        largo = (con or antes).get("contexto") or -(-(max(map(por_lo_alto, preg)) + a.tope + 64) // 256) * 256
        t0 = time.monotonic()
        s = arrancar(gguf, largo, (con or antes).get("a_la_vez") or a.a_la_vez, not a.cpu, lora, a.extra)
        try:
            ficha_ = quien | {"motor": s.pedir("/props")["build_info"], "contexto": largo, "a_la_vez": s.ranuras, "cargar": round(time.monotonic() - t0, 1), "extra": a.extra}
            if lora:
                ficha_["puesto"] = s.pedir("/lora-adapters")
            fo.guardar_json(ficha, ficha_)
            if not lora and not estudio.exists():
                preparar_estudio(s, a.cuaderno, estudio, s.ranuras)
            uno, t1, van = threading.Lock(), time.monotonic(), [0, 0]
            reloj.dice = f"contestando, {s.ranuras} a la vez"

            def una(x):
                r = s.pedir("/completion", {"prompt": fichas_de(s, x), "n_predict": a.tope, "temperature": 0.0, "cache_prompt": False, "return_tokens": True, "stream": False}, espera=3600)
                final = "eog" if r["stop_type"] == "eos" else "bucle" if en_bucle(r["tokens"]) else "largo"
                with uno, open(f, "a", encoding="utf-8") as g:
                    g.write(fo.linea({"id": x["id"], "texto": r["content"], "final": final, "fichas": r["tokens_predicted"]}) + "\n")
                    van[0], van[1] = van[0] + 1, van[1] + r["tokens_predicted"]
                    reloj.dice = f"{len(hechas) + van[0]} de {len(preg)} preguntas, {van[1] / (time.monotonic() - t1):.0f} fichas/s"
            with ThreadPoolExecutor(s.ranuras) as g:
                for x in [g.submit(una, x) for x in faltan]:
                    x.result()
        finally:
            s.__exit__(None, None, None)
    por, orden = {x["id"]: x for x in _enteras(f)}, [x["id"] for x in preg]
    fo.guardar_jsonl(f, [por[i] for i in orden])
    seg = time.monotonic() - t1
    ficha_ |= {"segundos": round(seg, 1), "fichas_por_segundo": round(van[1] / seg, 1) if van[1] else antes.get("fichas_por_segundo", 0), "fichas": sum(x["fichas"] for x in por.values()),
               "finales": {k: sum(x["final"] == k for x in por.values()) for k in ("eog", "largo", "bucle")}, "sha256": fo.sha_fichero(f)}
    fo.guardar_json(ficha, ficha_)
    di(f"{nombre}: {len(preg)} preguntas contestadas, {ficha_['fichas_por_segundo']} fichas/s con {s.ranuras} a la vez; finales {ficha_['finales']}")
    return ficha_


def _enteras(f: Path) -> list[dict]:
    """Las líneas enteras de un fichero al que se iba añadiendo cuando se cortó."""
    r = []
    for l in f.read_text(encoding="utf-8").splitlines() if f.exists() else ():
        try:
            r.append(json.loads(l))
        except json.JSONDecodeError:
            pass
    return r


# --- Estudiar. Esto va en otro proceso, con el Python que lleva Unsloth ---


def ritmo(avance: float, paso: int) -> float:
    """Sube en SUBIDA pasos (G) y baja en línea recta hasta cero (C: lr_scheduler_type «linear»), contando por reloj y no por pasos."""
    return min(1.0, (paso + 1) / SUBIDA) * max(0.0, 1.0 - avance)


def cargar(a, largo: int):
    """El modelo como dice la guía. offload_layers «auto»: primero la tarjeta, luego la memoria y, si no cabe, el disco (F)."""
    from unsloth import FastLanguageModel

    if a.como == "bnb":
        m, tok = FastLanguageModel.from_pretrained(model_name=a.bnb, load_in_4bit=True, offload_layers="auto", max_seq_length=largo)  # su cuaderno: Qwen4_(35B_A3B)-Conversational_bnb_4bit
    else:
        raiz = a.gguf.parents[1] if a.gguf.parent.name.startswith("UD-") else a.gguf.parent
        m, tok = FastLanguageModel.from_pretrained(model_name=str(raiz), gguf_file=a.gguf.relative_to(raiz).as_posix(), gguf_packed=True, offload_layers="auto", max_seq_length=largo)
    return FastLanguageModel.get_peft_model(m, r=R, target_modules=PIEZAS, lora_alpha=ALFA, lora_dropout=0, bias="none", use_gradient_checkpointing="unsloth", random_state=SEMILLA), tok


def memoria() -> str:
    import torch

    if not torch.cuda.is_available():
        return ""
    libre, total = torch.cuda.mem_get_info()
    return f", tarjeta {(total - libre) / 1e9:.1f} de {total / 1e9:.1f} GB"


def estudiar(a) -> None:
    """Lee estudio.jsonl y deja la carpeta `anadido` y estudio.json. Sale con 7 si el primer paso no llega y con 5 si la cuenta se estropea."""
    ini, reloj, hecho = time.monotonic(), Reloj("GRANDE: estudio", cada=a.cada), {"pasos": 0, "fichas": 0, "aprendidas": 0, "perdidas": [], "por_paso": []}
    reloj.dice = "abriendo Unsloth"
    espera = a.espera_primero + (25 if a.como == "bnb" else 0)  # esos pesos los baja al cargar

    def vigia():
        time.sleep(60 * espera)
        if not hecho["pasos"]:
            di(f"a los {espera:.0f} minutos no ha dado ni un paso; se deja")
            os._exit(7)
    threading.Thread(target=vigia, daemon=True).start()
    with reloj:
        import torch
        import unsloth
        from datasets import Dataset
        from transformers import TrainerCallback
        from trl import SFTConfig, SFTTrainer

        todas = list(fo.leer_jsonl(a.estudio))
        filas = [x for x in todas if len(x["x"]) + len(x["y"]) <= a.largo]
        if not filas:
            raise SystemExit("ninguna solución cabe")
        filas = filas[:len(filas) // ACUMULAR * ACUMULAR] or filas  # vueltas completas: así cada paso es de cuatro y se sabe de cuáles
        largo = max(1024, -(-max(len(x["x"]) + len(x["y"]) for x in filas) // 256) * 256)  # G: empezar con 1.024; lo que sobra ocupa memoria
        reloj.dice = "cargando el modelo"
        m, tok = cargar(a, largo)
        di(f"cargado en {time.monotonic() - ini:.0f} s{memoria()}; {sum(p.numel() for p in m.parameters() if p.requires_grad) / 1e6:.1f} millones de números que aprenden; "
           f"{len(filas)} soluciones de {len(todas)}, con {largo} fichas como mucho")
        pasos_max, medidas = max(1, int(len(filas) * a.vueltas) // ACUMULAR), [(len(x["x"]) + len(x["y"]), len(x["y"])) for x in filas]

        class PorReloj(TrainerCallback):
            t0 = t = None

            def avance(self, paso: int) -> float:
                return max((time.monotonic() - self.t0) / (60 * a.minutos) if self.t0 else 0.0, paso / pasos_max)

            def on_step_begin(self, args, state, control, optimizer=None, **_):
                for g in optimizer.param_groups:
                    g["lr"] = a.lr * ritmo(self.avance(state.global_step), state.global_step)

            def on_step_end(self, args, state, control, **_):
                ahora, n = time.monotonic(), state.global_step
                if self.t0:
                    hecho["por_paso"].append(ahora - self.t)
                else:  # el primero no cuenta en el reloj: ahí se compilan sus cuentas, de 1 a 4 minutos (G)
                    di(f"primer paso a los {ahora - ini:.0f} s{memoria()}")
                    self.t0 = ahora
                self.t = ahora
                de_este = [medidas[i % len(medidas)] for i in range(ACUMULAR * (n - 1), ACUMULAR * n)]
                if n > 1:
                    hecho["fichas"], hecho["aprendidas"] = hecho["fichas"] + sum(x for x, _ in de_este), hecho["aprendidas"] + sum(y for _, y in de_este)
                hecho["pasos"], seg = n, sorted(hecho["por_paso"][-9:])
                medio = seg[len(seg) // 2] if seg else 0.0
                reloj.dice = (f"paso {n}, {n * ACUMULAR} soluciones ({n * ACUMULAR / len(filas):.1f} vueltas), pérdida {(hecho['perdidas'] or [0])[-1]:.3f}, {medio:.1f} s por paso, "
                              f"{hecho['fichas'] / max(1e-9, ahora - self.t0):.0f} fichas/s, {(ahora - self.t0) / 60:.1f} de {a.minutos:.0f} min{memoria()}")
                if self.avance(n) + medio / (60 * a.minutos) / 2 >= 1:
                    control.should_training_stop = True

            def on_log(self, args, state, control, logs=None, **_):
                if "loss" in (logs or {}):
                    hecho["perdidas"].append(round(float(logs["loss"]), 4))
                    if not abs(hecho["perdidas"][-1]) < 1e4:
                        di(f"la pérdida es {logs['loss']}: esto no vale")
                        os._exit(5)

        cb = PorReloj()
        # Con «labels» ya puestas, ni TRL ni Unsloth las cambian: -100 es «esto no se aprende».
        datos = Dataset.from_list([{"input_ids": x["x"] + x["y"], "labels": [-100] * len(x["x"]) + x["y"]} for x in filas])
        reloj.dice = "compilando sus cuentas y dando el primer paso"
        tr = SFTTrainer(model=m, processing_class=tok, train_dataset=datos, callbacks=[cb], args=SFTConfig(
            max_length=largo, packing=False, per_device_train_batch_size=1, gradient_accumulation_steps=ACUMULAR, max_steps=pasos_max, learning_rate=a.lr, lr_scheduler_type="constant",
            optim=OPTIMIZADOR, weight_decay=DECAE, logging_steps=1, seed=SEMILLA, output_dir=str(a.anadido / "tr"), report_to="none", save_strategy="no", disable_tqdm=True,
            train_sampling_strategy="sequential"))  # en el orden del cuaderno, que turna las tareas
        fallo = ""
        try:
            tr.train()
        except RuntimeError as e:  # también cuando no cabe en la memoria
            if hecho["pasos"] < 20:
                raise
            fallo = f"{type(e).__name__}: {e}"[:500]
            di(f"se ha parado en el paso {hecho['pasos']} ({fallo[:200]}); se guarda lo aprendido hasta ahí")
        seg = max(1e-9, (cb.t or 0) - (cb.t0 or 0))
        m.save_pretrained(str(a.anadido))
        tok.save_pretrained(str(a.anadido))
        p = hecho["perdidas"]
        fo.guardar_json(a.anadido.parent / "estudio.json", {
            "como": a.como, "pasos": hecho["pasos"], "soluciones": len(filas), "descartadas_por_largas": len(todas) - len(filas), "vueltas": round(hecho["pasos"] * ACUMULAR / len(filas), 2),
            "segundos": round(seg, 1), "primer_paso": round((cb.t0 or ini) - ini, 1), "fichas_por_segundo": round(hecho["fichas"] / seg, 1), "aprendidas_por_segundo": round(hecho["aprendidas"] / seg, 1),
            "segundos_por_paso": round(seg / max(1, len(hecho["por_paso"])), 2), "perdida_primeros_10": round(sum(p[:10]) / max(1, len(p[:10])), 4),
            "perdida_ultimos_10": round(sum(p[-10:]) / max(1, len(p[-10:])), 4), "perdidas": p, "fallo": fallo, "largo": largo,
            "tarjeta_maxima_gb": round(torch.cuda.max_memory_reserved() / 1e9, 2) if torch.cuda.is_available() else 0, "memoria_maxima_gb": _memoria_maxima(), "unsloth": unsloth.__version__,
            "ajustes": {"r": R, "alfa": ALFA, "lr": a.lr, "subida": SUBIDA, "acumular": ACUMULAR, "optimizador": OPTIMIZADOR, "piezas": PIEZAS, "minutos": a.minutos}})
        di(f"ESTUDIADO: {hecho['pasos']} pasos en {seg / 60:.1f} min, pérdida de {sum(p[:10]) / max(1, len(p[:10])):.3f} a {sum(p[-10:]) / max(1, len(p[-10:])):.3f}")
        if a.sin_exportar:
            return
        reloj.dice = "exportando para llama.cpp"
        m.save_pretrained_gguf(str(a.anadido / "gguf"), tok, save_method="lora", quantization_method="q8_0")  # G, «Save and export»


def _memoria_maxima() -> float:
    import resource

    return round(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss * 1024 / 1e9, 2)


def exportar(a) -> None:
    """Lo mismo que al acabar de estudiar, pero desde la carpeta guardada, por si aquello falló. F, «Reloading»: Unsloth recuerda de qué GGUF salió."""
    from unsloth import FastLanguageModel

    m, tok = FastLanguageModel.from_pretrained(model_name=str(a.anadido), offload_layers="auto", max_seq_length=1024)
    m.save_pretrained_gguf(str(a.anadido / "gguf"), tok, save_method="lora", quantization_method="q8_0")


def para_unsloth(a) -> dict:
    """Que no instale ni clone nada por su cuenta, que no cuente nada a nadie y que deje lo suyo en la carpeta de trabajo. Lo que pone arranque.sh para los demás se quita."""
    return {"PYTHONPATH": None, "PYTORCH_CUDA_ALLOC_CONF": None, "HF_HUB_OFFLINE": "0", "HF_HOME": str(a.trabajo / "hf"), "HF_HUB_DISABLE_TELEMETRY": "1", "DO_NOT_TRACK": "1",
            "UNSLOTH_AUTO_INSTALL": "0", "UNSLOTH_COMPILE_LOCATION": str(a.trabajo / "compilado"), "TOKENIZERS_PARALLELISM": "false", "PYTHONUNBUFFERED": "1",
            "OMP_NUM_THREADS": str(min(8, os.cpu_count() or 4))}


def exportado(carpeta: Path) -> Path | None:
    """El fichero para llama.cpp. Si hay dos, el que lleva juntas las piezas de la atención lineal, que es como vienen en los pesos del 28 de diciembre."""
    return min((carpeta / "gguf").glob("*.gguf"), key=lambda f: b"attn_qkv_gate" not in f.read_bytes(), default=None)


def encargo(a) -> dict:
    return {"cuaderno": fo.sha_fichero(a.cuaderno), "preguntas": fo.sha_fichero(a.preguntas), "minutos": a.minutos, "lr": a.lr, "vueltas": a.vueltas, "largo": a.largo, "tope": a.tope}


def hacer_estudio(a, python: Path, gguf: Path) -> Path:
    """Los intentos por orden, hasta tener el añadido en R/anadido.gguf."""
    final = a.salida / "anadido.gguf"
    if final.exists():
        return final
    entorno = para_unsloth(a) | {"UNSLOTH_LLAMA_CPP_PATH": str(poner_conversor(a))}
    orden = lambda parte, d, como: [python, "-m", "abierto.estudiar_qwen4", "--parte", parte, "--estudio", a.salida / "estudio.jsonl", "--anadido", d / "anadido", "--gguf", gguf, "--como", como,
                                    "--minutos", a.minutos, "--lr", a.lr, "--vueltas", a.vueltas, "--largo", a.largo, "--cada", a.cada, "--espera-primero", a.espera_primero, "--bnb", a.bnb]
    for i, (como, mas) in enumerate(INTENTOS):
        d = a.trabajo / f"intento-{i}-{hashlib.sha256(fo.linea(encargo(a)).encode()).hexdigest()[:8]}"
        if not (d / "estudio.json").exists():
            di(f"estudio, intento {i + 1} de {len(INTENTOS)}: {'el GGUF tal cual' if como == 'gguf' else 'los pesos de bitsandbytes'}{' con ' + str(mas) if mas else ''}")
            shutil.rmtree(d, ignore_errors=True)
            correr(a, f"estudio-{i + 1}", orden("estudiar", d, como), a.minutos + a.espera_primero + 15 + (25 if como == "bnb" else 0), **(entorno | mas))
        if not (d / "estudio.json").exists():
            continue
        if not exportado(d / "anadido"):
            di("lo aprendido está guardado, pero no se exportó: otra vez")
            correr(a, f"exportar-{i + 1}", orden("exportar", d, como), 15, **(entorno | mas))
        if f := exportado(d / "anadido"):
            shutil.copy(d / "estudio.json", a.salida / "estudio.json")
            shutil.copytree(d / "anadido", a.salida / "anadido", dirs_exist_ok=True, ignore=shutil.ignore_patterns("tr", "gguf", "tokenizer*"))
            shutil.copy(f, final)
            di(f"añadido listo: {final.stat().st_size / 1e6:.1f} MB, sha256 {fo.sha_fichero(final)}")
            return final
    raise SystemExit("Unsloth no ha podido con Qwen4 de ninguna de las tres formas: están las respuestas de antes, pero no hay estudio")


# --- Todo seguido ---


def todo(a) -> dict:
    ini, partes = time.monotonic(), {}

    def medir(nombre, f, *args):
        t = time.monotonic()
        r = f(*args)
        partes[nombre] = round((time.monotonic() - t) / 60, 2)
        return r
    a.trabajo.mkdir(parents=True, exist_ok=True)
    (a.salida / "registros").mkdir(parents=True, exist_ok=True)
    if (e := a.salida / "encargo.json").exists() and json.loads(e.read_text()) != encargo(a):
        raise SystemExit(f"en {a.salida} ya hay otro encargo, con otro cuaderno, otras preguntas u otros ajustes: usa otra --salida")
    fo.guardar_json(e, encargo(a))
    di(f"{len(list(fo.leer_jsonl(a.cuaderno)))} soluciones para estudiar y {len(list(fo.leer_jsonl(a.preguntas)))} preguntas; disco libre {shutil.disk_usage(a.trabajo).free / 1e9:.0f} GB")
    g = ThreadPoolExecutor(3)  # sin «with»: si algo falla, se sale sin esperar a lo demás
    with Reloj("GRANDE: preparación", cada=a.cada) as reloj:
        reloj.dice = "bajando pesos, motor y programas"
        pesos, motor, programas = (g.submit(medir, n, f, a) for n, f in (("pesos", poner_pesos), ("motor", poner_motor), ("programas", poner_programas)))
        motor.result()
        gguf = pesos.result()
    antes = medir("antes", contestar, a, "antes", gguf)  # los programas pueden seguir instalándose mientras se contesta
    python = programas.result()
    lora = medir("estudio", hacer_estudio, a, python, gguf)
    despues = medir("despues", contestar, a, "despues", gguf, lora, antes)
    x, y = ({r["id"]: r["texto"] for r in fo.leer_jsonl(a.salida / f"{n}.jsonl")} for n in ("antes", "despues"))
    iguales = sum(x[i] == y[i] for i in x)
    if iguales == len(x):
        di("OJO: todas las respuestas son idénticas: lo aprendido no se está usando")
    r = {"v": 1, "modelo": PESOS["repo"], "revision": PESOS["revision"], "gguf": gguf.name, "cuaderno_sha256": fo.sha_fichero(a.cuaderno), "preguntas_sha256": fo.sha_fichero(a.preguntas),
         "anadido_sha256": fo.sha_fichero(lora), "antes": antes, "estudio": {k: v for k, v in json.loads((a.salida / "estudio.json").read_text()).items() if k != "perdidas"}, "despues": despues,
         "respuestas_identicas": iguales, "minutos": partes | {"todo": round((time.monotonic() - ini) / 60, 2)}}
    fo.guardar_json(a.salida / "resumen.json", r)
    di(f"LISTO en {r['minutos']['todo']} min: {partes}")
    return r


def argumentos() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--cuaderno", type=Path, help="lo que escribe enjambre.cuaderno_comun")
    p.add_argument("--preguntas", type=Path, help="JSONL con {id, sistema, enunciado}")
    p.add_argument("--salida", type=Path, default=os.environ.get("SALIDA"))
    p.add_argument("--trabajo", type=Path, default=Path("/w/q4"), help="pesos y programas: 50 GB; 100 si hace falta el último recurso")
    p.add_argument("--minutos", type=float, default=20.0, help="de estudio, por reloj")
    p.add_argument("--lr", type=float, default=LR, help="tasa de aprendizaje; la de la guía")
    p.add_argument("--vueltas", type=float, default=3.0, help="como mucho, aunque sobren minutos: más sería aprenderse el cuaderno de memoria")
    p.add_argument("--largo", type=int, default=2048, help="fichas de enunciado y respuesta; las soluciones más largas no se estudian")
    p.add_argument("--tope", type=int, default=2048, help="fichas por respuesta")
    p.add_argument("--a-la-vez", type=int, default=32, help="preguntas; en 32 GB caben unas 32")
    p.add_argument("--red-minima", type=float, default=300, help="Mb/s; con menos, bajar los pesos lleva más de un cuarto de hora y sale con el código 3")
    p.add_argument("--espera-primero", type=float, default=15.0, help="minutos que se le dan para cargar y dar el primer paso")
    p.add_argument("--cada", type=float, default=25.0, help="segundos entre avisos")
    p.add_argument("--extra", type=lambda t: t.split(), default=PARA_QWEN4, help="opciones de más para llama-server")
    p.add_argument("--bnb", default=BNB)
    p.add_argument("--gguf", type=Path, help="si ya está bajado")
    p.add_argument("--python", type=Path, help="uno que ya lleve Unsloth, para no instalar nada")
    p.add_argument("--cpu", action="store_true", help="solo para pruebas")
    p.add_argument("--parte", default="todo", choices=("todo", "estudiar", "exportar"), help=argparse.SUPPRESS)
    p.add_argument("--como", default="gguf", help=argparse.SUPPRESS)
    p.add_argument("--estudio", type=Path, help=argparse.SUPPRESS)
    p.add_argument("--anadido", type=Path, help=argparse.SUPPRESS)
    p.add_argument("--sin-exportar", action="store_true", help=argparse.SUPPRESS)
    return p


def sin_nadie(que, a) -> None:
    """Hace el trabajo y sale diciendo por qué, si falla: 3 es que la red va lenta."""
    r = 0
    try:
        que(a)
    except BaseException as e:  # noqa: BLE001 - no hay nadie mirando: que quede dicho
        r = e.code if isinstance(e, SystemExit) and isinstance(e.code, int) else 1
        if not isinstance(e, SystemExit):
            traceback.print_exc()
        di(f"FALLA: {type(e).__name__}: {e}"[:2000])
    sys.stdout.flush()
    os._exit(r)


def main() -> None:
    p = argumentos()
    a = p.parse_args()
    if a.parte != "todo":
        {"estudiar": estudiar, "exportar": exportar}[a.parte](a)
        sys.stdout.flush()
        os._exit(0)  # sin esperar a los hilos de nadie
    if not (a.cuaderno and a.preguntas and a.salida):
        p.error("faltan --cuaderno, --preguntas o --salida")
    a.salida, a.trabajo, a.cuaderno, a.preguntas = (Path(x).resolve() for x in (a.salida, a.trabajo, a.cuaderno, a.preguntas))
    sin_nadie(todo, a)


if __name__ == "__main__":
    main()
