"""Habla con el motor oficial (`llama-server` b13368) con los mismos ajustes que usa el programa de los nodos.

Los argumentos y las peticiones son copia de `interno/motor/llama.go`: si allí cambian, hay que cambiarlos
aquí. En una máquina compartida se lanza siempre con `flock /tmp/modelo.lock` delante.
"""

from __future__ import annotations

import json
import os
import re
import secrets
import signal
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path

VERSION = "13368"
CONTEXTO = 4096


class ErrorMotor(RuntimeError):
    pass


def carpeta_motor() -> Path:
    c = os.environ.get("LLAMA_DIR")
    for d in ([Path(c)] if c else [Path("/app"), Path("/root/herr/llama/ubuntu-x64/llama-b13368")]):
        if (d / "llama-server").exists():
            return d
    raise ErrorMotor("no encuentro llama-server: di en qué carpeta está con la variable LLAMA_DIR")


class Motor:
    """Un llama-server en marcha. Se usa con `with`."""

    def __init__(self, modelo, *, hilos=4, anadidos=(), sin_aplicar=False, gpu=False, fichero_registro=None):
        self.modelo, self.hilos, self.gpu = Path(modelo), hilos, gpu
        self.anadidos, self.sin_aplicar = [Path(a) for a in anadidos], sin_aplicar
        self.clave, self.proceso, self.letra = secrets.token_hex(16), None, 0
        self._ruta_registro, self._abrir = fichero_registro, urllib.request.build_opener(urllib.request.ProxyHandler({})).open

    def orden(self) -> list[str]:
        n = str(self.hilos)
        o = [str(carpeta_motor() / "llama-server"), "-m", str(self.modelo), "--host", "127.0.0.1", "--port", "0",
             "-c", str(CONTEXTO), "-np", "1", "-b", "256", "-ub", "256", "-fa", "off", "-ctk", "f16", "-ctv", "f16",
             "-fit", "off", "--swa-full", "-ctxcp", "0", "-cram", "0", "-lzm", "on", "--no-mmproj", "--no-ui", "--no-slots",
             "--offline", "--reasoning", "off", "-t", n, "-tb", n, "--log-colors", "off", "-lv", "3"]
        o += ["-ngl", "all", "-sm", "none"] if self.gpu else ["--device", "none", "--no-op-offload"]
        for a in self.anadidos:
            if any(x in str(a) for x in ':,"'):
                raise ErrorMotor(f"la ruta del añadido no puede llevar dos puntos, comas ni comillas: {a}")
            o += ["--lora-scaled", f"{a}:1.0"]
        return o + (["--lora-init-without-apply"] if self.sin_aplicar else [])

    def __enter__(self) -> Motor:
        d = carpeta_motor()
        amb = {k: v for k, v in os.environ.items() if not k.startswith("LLAMA_ARG")}
        # Como en el programa de los nodos: con esta variable, el motor termina solo si se cierra su entrada, es decir,
        # también cuando este programa muere de golpe.
        amb |= {"LD_LIBRARY_PATH": f"{d}:{amb.get('LD_LIBRARY_PATH', '')}".rstrip(":"), "LLAMA_API_KEY": self.clave, "LLAMA_SERVER_ROUTER_PORT": "0"}
        amb.setdefault("GOMP_SPINCOUNT", "1000")  # en una máquina ocupada, los hilos no gastan procesador esperándose
        self._registro = open(self._ruta_registro, "w+b") if self._ruta_registro else tempfile.TemporaryFile()
        self.proceso = subprocess.Popen(self.orden(), stdout=self._registro, stderr=subprocess.STDOUT, env=amb, cwd=d,
                                        stdin=subprocess.PIPE, start_new_session=True)
        limite = time.monotonic() + 600
        while True:
            m = re.search(rb"listening on http://127\.0\.0\.1:(\d+)", self._leer_registro())
            if m:
                break
            if self.proceso.poll() is not None or time.monotonic() > limite:
                cola = self._leer_registro()[-2500:].decode("utf-8", "replace")
                self.__exit__()
                raise ErrorMotor("el motor no ha arrancado:\n" + cola)
            time.sleep(0.2)
        self.url = f"http://127.0.0.1:{int(m[1])}"
        v = self.pedir("/props").get("build_info", "")
        if VERSION not in v:
            self.__exit__()
            raise ErrorMotor(f"el motor es la versión {v!r} y hace falta la b{VERSION}")
        self.letra = next(f[0] for f in map(self.fichas, "aeos.") if len(f) == 1)
        return self

    def __exit__(self, *_):
        p = self.proceso
        if p and p.poll() is None:
            os.killpg(p.pid, signal.SIGTERM)
            try:
                p.wait(20)
            except subprocess.TimeoutExpired:
                os.killpg(p.pid, signal.SIGKILL)
                p.wait()
        if p and p.stdin:
            p.stdin.close()
        self._registro.close()

    def _leer_registro(self) -> bytes:
        self._registro.flush()
        self._registro.seek(0)
        return self._registro.read()

    def segundos_cpu(self) -> float:
        """Tiempo de procesador gastado: depende menos de lo ocupada que esté la máquina."""
        c = Path(f"/proc/{self.proceso.pid}/stat").read_text().rsplit(")", 1)[1].split()
        return (int(c[11]) + int(c[12])) / os.sysconf("SC_CLK_TCK")

    def pedir(self, ruta: str, cuerpo: dict | None = None, espera=900) -> dict:
        q = urllib.request.Request(self.url + ruta, None if cuerpo is None else json.dumps(cuerpo).encode(),
                                   {"Content-Type": "application/json", "Authorization": f"Bearer {self.clave}"})
        try:
            with self._abrir(q, timeout=espera) as r:
                return json.loads(r.read())
        except urllib.error.HTTPError as e:
            raise ErrorMotor(f"{ruta}: error {e.code}: {e.read()[:300].decode('utf-8', 'replace')}") from e
        except OSError as e:
            raise ErrorMotor(f"{ruta}: {e}\n" + self._leer_registro()[-1500:].decode("utf-8", "replace")) from e

    def escribir_midiendo(self, cuerpo: dict) -> list[float]:
        """Segundos entre cada ficha y la siguiente al escribir una respuesta seguida."""
        q = urllib.request.Request(self.url + "/completion", json.dumps(cuerpo | {"stream": True}).encode(),
                                   {"Content-Type": "application/json", "Authorization": f"Bearer {self.clave}"})
        t = []
        with self._abrir(q, timeout=900) as r:
            for l in r:
                if l.startswith(b"data: {") and json.loads(l[6:]).get("tokens"):
                    t.append(time.perf_counter())
        return [b - a for a, b in zip(t, t[1:])]

    def fichas(self, texto: str) -> list[int]:
        """Texto normal a fichas, sin interpretar fichas especiales."""
        return self.pedir("/tokenize", {"content": texto, "add_special": False, "parse_special": False})["tokens"] if texto else []

    def texto(self, fichas) -> str:
        return self.pedir("/detokenize", {"tokens": list(fichas)})["content"] if len(fichas) else ""

    def opciones(self, fichas, n=80, seguir=True, extra=None) -> list[tuple[int, float]]:
        """Las n fichas más probables que siguen, con el logaritmo de su probabilidad (igual que Siguientes en Go)."""
        r = self.pedir("/completion", {"prompt": list(fichas), "n_predict": 1, "n_probs": n, "samplers": ["top_k"], "top_k": 1,
                                       "logit_bias": [[self.letra, 1000]], "cache_prompt": seguir, "stream": False,
                                       "response_fields": ["completion_probabilities"], **(extra or {})})
        return [(t["id"], t["logprob"]) for t in r["completion_probabilities"][0]["top_logprobs"] if t["logprob"] > -1e30]
