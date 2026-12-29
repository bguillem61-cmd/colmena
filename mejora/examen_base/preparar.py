"""Prepara una máquina vacía para el examen: motor oficial, modelos y preguntas, todo con su resumen comprobado.

  python -m examen_base.preparar motor DIR          -> escribe la carpeta del motor (para LLAMA_DIR)
  python -m examen_base.preparar modelo NOMBRE DIR  -> escribe la ruta del modelo
  python -m examen_base.preparar datos              -> descarga las preguntas públicas en COLMENA_DATOS
"""

from __future__ import annotations

import json
import platform
import ssl
import sys
import tarfile
import urllib.request
from pathlib import Path

from comun.ficheros import RAIZ, leer_json, sha256_fichero
from comun.red import AGENTE, bajar, pedir
from comun.servidor import VERSION_MOTOR

MODELOS = leer_json(RAIZ / "examen_base" / "modelos.json")
MOTORES = {  # los mismos archivos oficiales que instala el programa de la red (interno/descarga/motores.go)
    "x86_64": (f"llama-{VERSION_MOTOR}-bin-ubuntu-x64.tar.gz", "20bc773e5520fd593df1cd7f51d9845f4b7e565296fbda940db739727358ba83"),
    "aarch64": (f"llama-{VERSION_MOTOR}-bin-ubuntu-arm64.tar.gz", "d8d87879ea308f4f3e6bfcd2ed2b913e39da20d1da890958607be6aa51494580"),
}


def motor(destino: Path) -> Path:
    nombre, sha = MOTORES[platform.machine()]
    f = bajar(f"https://github.com/ggml-org/llama.cpp/releases/download/{VERSION_MOTOR}/{nombre}", sha, nombre, destino)
    with tarfile.open(f) as t:
        t.extractall(destino, filter="data")
    r = next(destino.rglob("llama-server")).parent
    return r.resolve()


def modelo(nombre: str, destino: Path) -> Path:
    m = MODELOS[nombre]
    ruta = destino / m["archivo"]
    if "url" in m:
        return bajar(m["url"], m["sha256"], m["archivo"], destino, espera=3600)
    if ruta.exists() and sha256_fichero(ruta) == m["sha256"]:
        return ruta
    # Docker Hub guarda cada fichero por su sha256 y da un permiso de lectura sin cuenta.
    clave = json.loads(pedir(f"https://auth.docker.io/token?service=registry.docker.io&scope=repository:{m['docker']}:pull"))["token"]
    r = urllib.request.Request(f"https://registry-1.docker.io/v2/{m['docker']}/blobs/sha256:{m['sha256']}",
                               headers={"User-Agent": AGENTE, "Authorization": "Bearer " + clave})
    destino.mkdir(parents=True, exist_ok=True)
    tmp = ruta.with_name(ruta.name + ".parte")
    with urllib.request.urlopen(r, timeout=3600, context=ssl.create_default_context()) as resp, open(tmp, "wb") as f:
        while b := resp.read(1 << 20):
            f.write(b)
    if sha256_fichero(tmp) != m["sha256"]:
        tmp.unlink()
        raise RuntimeError(f"{nombre}: el contenido no es el esperado")
    tmp.replace(ruta)
    return ruta


def main() -> int:
    a = sys.argv[1:]
    if a[:1] == ["motor"] and len(a) == 2:
        print(motor(Path(a[1])))
    elif a[:1] == ["modelo"] and len(a) == 3 and a[1] in MODELOS:
        print(modelo(a[1], Path(a[2])))
    elif a == ["datos"]:
        from .datos import FICHEROS, fichero
        for k in FICHEROS:
            print(k, fichero(k))
    else:
        print(__doc__)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
