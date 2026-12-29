"""Descargas por HTTPS con el resumen (sha256) fijado. Respeta HTTPS_PROXY y los certificados del sistema."""

from __future__ import annotations

import os
import ssl
import time
import urllib.error
import urllib.request
from pathlib import Path

from .ficheros import sha256_fichero

AGENTE = "colmena-mejora/1.0"


def carpeta_datos() -> Path:
    """Carpeta fuera del repositorio para descargas. Se cambia con COLMENA_DATOS."""
    r = Path(os.environ.get("COLMENA_DATOS") or Path.home() / ".cache" / "colmena-mejora")
    r.mkdir(parents=True, exist_ok=True)
    return r


def pedir(url: str, cabeceras=None, datos: bytes | None = None, metodo=None, espera=60, intentos=4) -> bytes:
    """Petición HTTPS con reintentos solo ante fallos pasajeros."""
    if not url.startswith("https://"):
        raise ValueError(f"solo se admite https: {url}")
    ultimo: Exception | None = None
    for i in range(intentos):
        try:
            r = urllib.request.Request(url, data=datos, method=metodo, headers={"User-Agent": AGENTE, **(cabeceras or {})})
            with urllib.request.urlopen(r, timeout=espera, context=ssl.create_default_context()) as resp:
                return resp.read()
        except urllib.error.HTTPError as e:
            if e.code not in (408, 425, 429, 500, 502, 503, 504):
                raise
            ultimo = e
        except (urllib.error.URLError, TimeoutError, ConnectionError) as e:
            ultimo = e
        time.sleep(1.5 * 2**i)
    raise RuntimeError(f"no se pudo descargar {url}: {ultimo}")


def bajar(url: str, sha256: str, nombre: str, carpeta: Path | None = None, espera=600) -> Path:
    """Devuelve el fichero con ese contenido exacto. Si el resumen no coincide, falla."""
    destino = (carpeta or carpeta_datos()) / nombre
    destino.parent.mkdir(parents=True, exist_ok=True)
    if destino.exists() and sha256_fichero(destino) == sha256:
        return destino
    tmp = destino.with_name(destino.name + ".parte")
    r = urllib.request.Request(url, headers={"User-Agent": AGENTE})
    for i in range(4):
        try:
            with urllib.request.urlopen(r, timeout=espera, context=ssl.create_default_context()) as resp, open(tmp, "wb") as f:
                while b := resp.read(1 << 20):
                    f.write(b)
            break
        except (urllib.error.URLError, TimeoutError, ConnectionError) as e:
            if i == 3 or isinstance(e, urllib.error.HTTPError) and e.code not in (408, 429, 500, 502, 503, 504):
                raise RuntimeError(f"no se pudo descargar {url}: {e}") from e
            time.sleep(2.0 * 2**i)
    h = sha256_fichero(tmp)
    if h != sha256:
        tmp.unlink()
        raise RuntimeError(f"{url}: el contenido no es el esperado (sha256 {h}, debía ser {sha256})")
    tmp.replace(destino)
    return destino
