"""Arranca el motor oficial (`llama-server` de llama.cpp b13368) y habla con él por HTTP local.

Solo usa la biblioteca estándar de Python: sirve igual aquí, en GitHub y en una GPU alquilada.
En una máquina compartida se lanza siempre con `flock /tmp/modelo.lock` delante.
"""

from __future__ import annotations

import ctypes
import json
import os
import secrets
import signal
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path

VERSION_MOTOR = "b13368"
POR_DEFECTO = "/root/herr/llama/ubuntu-x64/llama-b13368"


def carpeta_motor() -> Path:
    return Path(os.environ.get("LLAMA_DIR") or POR_DEFECTO)


def _puerto_libre() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class ErrorMotor(RuntimeError):
    pass


def _morir_con_el_padre() -> None:
    """Si este programa muere de golpe, el motor también (solo Linux). Evita procesos huérfanos."""
    try:
        ctypes.CDLL("libc.so.6", use_errno=True).prctl(1, signal.SIGKILL)
    except OSError:
        pass


class Servidor:
    """Proceso hijo con el modelo cargado. Se usa con `with`."""

    def __init__(self, modelo, *, hilos: int | None = None, contexto=4096, ranuras=1, lora=None, vector=None,
                 capas_vector=None, gpu=False, extra=(), espera=600):
        self.modelo = Path(modelo)
        self.hilos = hilos or os.cpu_count() or 4
        self.contexto, self.ranuras = contexto, ranuras
        self.lora, self.vector, self.capas_vector = lora, vector, capas_vector
        self.gpu, self.extra, self.espera = gpu, tuple(extra), espera
        self.clave = secrets.token_hex(16)
        self.puerto = _puerto_libre()
        self.url = f"http://127.0.0.1:{self.puerto}"
        self.proceso: subprocess.Popen | None = None
        self._registro = None
        # Conexión directa a este mismo ordenador: nunca pasa por un proxy.
        self._abrir = urllib.request.build_opener(urllib.request.ProxyHandler({})).open

    def orden(self) -> list[str]:
        d = carpeta_motor()
        o = [str(d / "llama-server"), "-m", str(self.modelo), "--host", "127.0.0.1", "--port", str(self.puerto),
             "--api-key", self.clave, "-c", str(self.contexto * self.ranuras), "-np", str(self.ranuras),
             "-t", str(self.hilos), "--reasoning", "off", "--jinja", "-cram", "0", "-ctxcp", "0",
             "--no-mmproj", "--no-ui", "--no-slots", "--offline"]
        if self.gpu:
            o += ["-ngl", "all"]
        else:
            o += ["--device", "none", "--no-op-offload"]
        if self.lora:
            o += ["--lora", str(self.lora)]
        if self.vector:
            o += ["--control-vector", str(self.vector)]
            if self.capas_vector:
                o += ["--control-vector-layer-range", str(self.capas_vector[0]), str(self.capas_vector[1])]
        return o + list(self.extra)

    def __enter__(self) -> "Servidor":
        d = carpeta_motor()
        if not (d / "llama-server").exists():
            raise ErrorMotor(f"no encuentro llama-server en {d} (se cambia con LLAMA_DIR)")
        if not self.modelo.exists():
            raise ErrorMotor(f"no encuentro el modelo {self.modelo}")
        amb = dict(os.environ)
        amb["LD_LIBRARY_PATH"] = f"{d}:{amb.get('LD_LIBRARY_PATH', '')}".rstrip(":")
        self._registro = tempfile.TemporaryFile()
        self.proceso = subprocess.Popen(self.orden(), stdout=self._registro, stderr=subprocess.STDOUT, env=amb,
                                        stdin=subprocess.DEVNULL, start_new_session=True,
                                        preexec_fn=_morir_con_el_padre)
        fin = time.monotonic() + self.espera
        while time.monotonic() < fin:
            if self.proceso.poll() is not None:
                raise ErrorMotor("el motor se ha cerrado al arrancar:\n" + self.cola_registro())
            try:
                with self._abrir(self.url + "/health", timeout=2) as r:
                    if r.status == 200:
                        return self
            except (urllib.error.URLError, OSError):
                pass
            time.sleep(0.25)
        self.__exit__(None, None, None)
        raise ErrorMotor("el motor no ha arrancado a tiempo")

    def __exit__(self, *_):
        p = self.proceso
        if p and p.poll() is None:
            try:
                os.killpg(p.pid, signal.SIGTERM)
                p.wait(20)
            except subprocess.TimeoutExpired:
                os.killpg(p.pid, signal.SIGKILL)
                p.wait()
            except ProcessLookupError:
                pass
        if self._registro:
            self._registro.close()
            self._registro = None

    def cola_registro(self, n=3000) -> str:
        if not self._registro:
            return ""
        self._registro.seek(0, os.SEEK_END)
        t = self._registro.tell()
        self._registro.seek(max(0, t - n))
        return self._registro.read().decode("utf-8", "replace")

    def segundos_cpu(self) -> float:
        """Tiempo de procesador gastado por el motor. No depende de lo ocupada que esté la máquina."""
        c = open(f"/proc/{self.proceso.pid}/stat").read().rsplit(")", 1)[1].split()
        return (int(c[11]) + int(c[12])) / os.sysconf("SC_CLK_TCK")

    def memoria_maxima(self) -> int:
        for l in open(f"/proc/{self.proceso.pid}/status"):
            if l.startswith("VmHWM"):
                return int(l.split()[1]) * 1024
        return 0

    def pedir(self, ruta: str, cuerpo: dict | None = None, espera=900) -> dict:
        r = urllib.request.Request(self.url + ruta, None if cuerpo is None else json.dumps(cuerpo).encode("utf-8"),
                                   {"Content-Type": "application/json", "Authorization": f"Bearer {self.clave}"})
        try:
            with self._abrir(r, timeout=espera) as resp:
                return json.loads(resp.read())
        except urllib.error.HTTPError as e:
            raise ErrorMotor(f"{ruta}: error {e.code}: {e.read()[:500].decode('utf-8', 'replace')}") from e
        except (urllib.error.URLError, OSError) as e:
            muerto = self.proceso is not None and self.proceso.poll() is not None
            raise ErrorMotor(f"{ruta}: {e}" + ("\n" + self.cola_registro() if muerto else "")) from e

    # --- Texto y fichas ---

    def fichas(self, texto: str) -> list[int]:
        """Texto normal a fichas, SIN interpretar fichas especiales."""
        return self.pedir("/tokenize", {"content": texto, "add_special": False, "parse_special": False})["tokens"]

    def texto(self, fichas: list[int]) -> str:
        return self.pedir("/detokenize", {"tokens": fichas})["content"]

    def chat(self, texto: str, *, sistema: str | None = None, max_fichas=512, temperatura=0.0, semilla=0,
             gramatica: str | None = None, cache=False) -> dict:
        """Una pregunta con la plantilla propia del modelo, sin pensar en voz alta."""
        ms = ([{"role": "system", "content": sistema}] if sistema else []) + [{"role": "user", "content": texto}]
        c = {"messages": ms, "max_tokens": max_fichas, "temperature": temperatura, "seed": semilla,
             "cache_prompt": cache, "stream": False}
        if gramatica:
            c["grammar"] = gramatica
        r = self.pedir("/v1/chat/completions", c)
        o, t = r["choices"][0], r.get("timings") or {}
        m = o["message"]
        return {"texto": m.get("content") or "", "pensado": m.get("reasoning_content") or "",
                "fin": o.get("finish_reason"), "fichas_entrada": r["usage"]["prompt_tokens"],
                "fichas_salida": r["usage"]["completion_tokens"],
                "ms_entrada": t.get("prompt_ms", 0.0), "ms_salida": t.get("predicted_ms", 0.0)}

    def opciones(self, fichas: list[int], n=64) -> list[tuple[int, float]]:
        """Las n opciones más probables tras una entrada: (ficha, logaritmo de su probabilidad)."""
        r = self.pedir("/completion", {"prompt": fichas, "n_predict": 1, "n_probs": n, "cache_prompt": True,
                                       "samplers": ["top_k"], "top_k": 1})
        ps = r.get("completion_probabilities") or []
        if not ps:
            return [(t, 0.0) for t in r.get("tokens", [])[:1]]
        return [(x["id"], x["logprob"]) for x in ps[0]["top_logprobs"]]
