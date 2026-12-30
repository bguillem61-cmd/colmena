"""El conversor oficial de llama.cpp v1.2.0: qué ficheros son y cómo se sabe que nadie los ha tocado."""

from __future__ import annotations

import hashlib
from pathlib import Path

COMMIT = "7b923e60af99239b876f33c192b736623ab573cf"  # etiqueta v1.2.0 = b13368
HUELLA = "d1ab040b4b3b8c83671ed1a7f8141f430bed1a8816a1a90963525a423d4eb272"  # resumen de los programas del conversor en ese commit


def ficheros(llama) -> list[Path]:
    llama = Path(llama)
    fs = [llama / "convert_lora_to_gguf.py", *(llama / "conversion").glob("*.py"), *(llama / "gguf-py" / "gguf").glob("*.py")]
    return sorted(fs, key=lambda f: f.relative_to(llama).as_posix())


def comprobar(llama) -> list[Path]:
    """Los ficheros del conversor, o un error si no son exactamente los de la versión fijada."""
    h = hashlib.sha256()
    for f in (fs := ficheros(llama)):
        b = f.read_bytes() if f.exists() else b""
        h.update(f"{f.relative_to(llama).as_posix()} {len(b)}\n".encode() + b)
    if h.hexdigest() != HUELLA:
        raise ValueError(f"el conversor de {llama} no es el de llama.cpp v1.2.0 (huella {h.hexdigest()})")
    return fs
