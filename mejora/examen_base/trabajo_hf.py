"""El mismo examen en una GPU alquilada por minutos (Hugging Face Jobs), solo con peticiones HTTPS.

  python -m examen_base.trabajo_hf lanzar --cuenta ORG --commit SHA --nombre gemma-4-e2b [--tamano rapido] [--ensayo]
  python -m examen_base.trabajo_hf estado --cuenta ORG ID
  python -m examen_base.trabajo_hf recoger --cuenta ORG ID --salida r/gemma.jsonl
  python -m examen_base.trabajo_hf parar --cuenta ORG ID

La clave no se escribe nunca aquí: se toma de HF_TOKEN o la pone el proxy de la máquina. Con --ensayo solo se
enseña la petición, sin enviarla ni gastar nada. El trabajo se para solo al llegar a su límite de tiempo.
"""

from __future__ import annotations

import argparse
import base64
import gzip
import json
import os
import re
import sys

from comun.ficheros import guardar_texto
from comun.red import pedir

API = "https://huggingface.co/api/jobs/"
IMAGEN = "ghcr.io/ggml-org/llama.cpp:full-cuda-v1.2.0"  # la compilación b13368 con CUDA, Python y las herramientas
REPO = os.environ.get("COLMENA_REPO", "")  # dueño/nombre del repositorio público del que se baja este código
MARCA = "RESULTADO-EXAMEN"


def _cabeceras() -> dict:
    return {"Authorization": "Bearer " + (os.environ.get("HF_TOKEN") or "la-pone-el-proxy"), "Content-Type": "application/json"}


def peticion(a) -> dict:
    if not re.fullmatch(r"[0-9a-f]{40}", a.commit) or not re.fullmatch(r"[\w.-]+/[\w.-]+", a.repo) or not re.fullmatch(r"[\w.-]+", a.nombre):
        raise SystemExit("--commit debe ser un commit completo; --repo, dueño/nombre")
    orden = " && ".join([
        "set -o pipefail", "mkdir -p /tmp/c && cd /tmp/c",
        f"curl -fsSL https://codeload.github.com/{a.repo}/tar.gz/{a.commit} | tar -xz --strip-components=1",
        "export LLAMA_DIR=/app COLMENA_TRABAJO=/tmp/t EXTRA='--gpu --ranuras 16'",
        f"bash mejora/examen_base/maquina.sh {a.nombre} 1/1 '{a.tamano}' /tmp/r.jsonl",
        # el resultado sale por el registro, comprimido: así el trabajo no necesita ninguna clave dentro
        f"echo {MARCA} && gzip -9c /tmp/r.jsonl | base64 -w 4000 && echo FIN-{MARCA}"])
    return {"dockerImage": IMAGEN, "command": ["bash", "-c", orden], "arguments": [], "environment": {}, "flavor": a.maquina,
            "timeoutSeconds": a.minutos * 60, "schedulingTimeoutSeconds": 900, "attempts": 1}


def sacar(registro: str) -> str:
    """Encuentra el resultado dentro del registro del trabajo (texto o flujo de eventos)."""
    ls = []
    for l in registro.splitlines():
        l = l.removeprefix("data:").strip()
        if l.startswith("{"):
            try:
                l = str(json.loads(l).get("data", ""))
            except json.JSONDecodeError:
                pass
        ls.append(l.strip())
    try:
        i, f = ls.index(MARCA), ls.index("FIN-" + MARCA)
    except ValueError:
        raise SystemExit("el registro todavía no tiene el resultado") from None
    return gzip.decompress(base64.b64decode("".join(ls[i + 1:f]))).decode("utf-8")


def main(args=None) -> int:
    p = argparse.ArgumentParser(prog="python -m examen_base.trabajo_hf")
    p.add_argument("orden", choices=["lanzar", "estado", "recoger", "parar"])
    p.add_argument("trabajo", nargs="?")
    p.add_argument("--cuenta", required=True)
    p.add_argument("--repo", default=REPO, help="dueño/nombre; también vale la variable COLMENA_REPO")
    p.add_argument("--commit", default="")
    p.add_argument("--nombre", default="gemma-4-e2b")
    p.add_argument("--tamano", default="rapido")
    p.add_argument("--maquina", default="l4x1", help="tipo de máquina: l4x1, a10g-small, l40sx1…")
    p.add_argument("--minutos", type=int, default=60)
    p.add_argument("--salida")
    p.add_argument("--ensayo", action="store_true")
    a = p.parse_args(args)
    if a.orden == "lanzar":
        c = peticion(a)
        if a.ensayo:
            print("ENSAYO, no se envía nada:\n" + json.dumps(c, indent=1))
            return 0
        r = json.loads(pedir(API + a.cuenta, _cabeceras(), json.dumps(c).encode(), "POST", intentos=1))
        print(json.dumps({k: r.get(k) for k in ("id", "status", "flavor")}))
        return 0
    if not a.trabajo or not re.fullmatch(r"[\w-]+", a.trabajo):
        p.error("falta el identificador del trabajo")
    u = f"{API}{a.cuenta}/{a.trabajo}"
    if a.orden == "estado":
        print(json.dumps(json.loads(pedir(u, _cabeceras())).get("status")))
    elif a.orden == "parar":
        print(pedir(u + "/cancel", _cabeceras(), b"", "POST", intentos=1).decode()[:300])
    else:
        t = sacar(pedir(u + "/logs", _cabeceras(), espera=300).decode("utf-8", "replace"))
        guardar_texto(a.salida or f"{a.trabajo}.jsonl", t)
        print(len(t.splitlines()), "líneas guardadas")
    return 0


if __name__ == "__main__":
    sys.exit(main())
