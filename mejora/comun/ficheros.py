"""Leer, guardar y resumir ficheros siempre igual."""

from __future__ import annotations

import gzip
import hashlib
import json
import os
import tempfile
from pathlib import Path

RAIZ = Path(__file__).resolve().parent.parent


def sha256_fichero(ruta) -> str:
    h = hashlib.sha256()
    with open(ruta, "rb") as f:
        while b := f.read(1 << 20):
            h.update(b)
    return h.hexdigest()


def sha256_texto(t: str) -> str:
    return hashlib.sha256(t.encode("utf-8")).hexdigest()


def linea_json(o) -> str:
    """JSON en una línea, con las claves en orden: el mismo objeto da siempre los mismos bytes."""
    return json.dumps(o, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def guardar_texto(ruta, texto: str) -> None:
    """Escribe en un fichero nuevo y lo cambia de golpe: nunca queda un fichero a medias."""
    ruta = Path(ruta)
    ruta.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp = tempfile.mkstemp(dir=ruta.parent, prefix=".tmp-")
    try:
        with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as f:
            f.write(texto)
        os.chmod(tmp, 0o644)
        os.replace(tmp, ruta)
    except BaseException:
        os.unlink(tmp)
        raise


def guardar_json(ruta, o) -> None:
    guardar_texto(ruta, json.dumps(o, ensure_ascii=False, indent=1, sort_keys=True) + "\n")


def guardar_jsonl(ruta, filas) -> None:
    guardar_texto(ruta, "".join(linea_json(f) + "\n" for f in filas))


def leer_json(ruta):
    with open(ruta, encoding="utf-8") as f:
        return json.load(f)


def leer_jsonl(ruta) -> list:
    abrir = gzip.open if str(ruta).endswith(".gz") else open
    with abrir(ruta, "rt", encoding="utf-8") as f:
        return [json.loads(l) for l in f if l.strip()]
