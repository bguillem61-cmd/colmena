"""Baja un fichero a una máquina y, si todavía no existe, espera a que exista. Solo biblioteca estándar.

    python3 -m enjambre.bajar URL DESTINO [--sha SHA256] [--espera MINUTOS]

Esperar sirve para el examen: sus preguntas no se fabrican hasta que todo lo que se va a examinar está cerrado, así que la máquina que ha
acabado de aprender aguarda a que se publiquen. Un .tgz se abre dentro de DESTINO, que entonces es una carpeta.

Si la dirección es la de una rama en raw.githubusercontent.com, se pregunta antes por su último cambio y se pide ese: por el nombre de la rama, un
fichero nuevo tarda hasta cinco minutos en verse (medido: ni siquiera cambia añadiendo algo a la dirección).

    ENJAMBRE_INVITACION=… python3 -m enjambre.bajar --cifrar FICHERO FICHERO.cif

Un .cif se puede dejar en un sitio público, pero solo lo leen las máquinas que llevan la misma invitación. Es para las preguntas que han escrito
otros y no debemos publicar. Se descifra solo al bajarlo.
"""

from __future__ import annotations

import argparse
import hashlib
import hmac
import io
import json
import os
import re
import tarfile
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path

from . import firmas, ventana


def _mezclar(b: bytes, invitacion: str, unico: bytes) -> bytes:
    k = hashlib.shake_256(firmas.clave_de(invitacion, "cifrar") + unico).digest(len(b))
    return (int.from_bytes(b, "little") ^ int.from_bytes(k, "little")).to_bytes(len(b), "little")


def _sello(b: bytes, invitacion: str) -> bytes:
    return hmac.new(firmas.clave_de(invitacion, "sellar"), b, "sha256").digest()


def cifrar(b: bytes, invitacion: str) -> bytes:
    unico = os.urandom(16)
    c = unico + _mezclar(b, invitacion, unico)
    return _sello(c, invitacion) + c


def descifrar(b: bytes, invitacion: str) -> bytes:
    if not hmac.compare_digest(b[:32], _sello(b[32:], invitacion)):
        raise SystemExit("no se puede descifrar: la invitación no es la misma, o el fichero ha cambiado")
    return _mezclar(b[48:], invitacion, b[32:48])


RAW, GIT = "https://raw.githubusercontent.com/", "https://github.com/"


def lo_ultimo(url: str) -> str:
    """La dirección de ese fichero en el último cambio de su rama. Si no es de una rama, o no se puede saber, la misma."""
    m = re.fullmatch(re.escape(RAW) + r"([^/]+/[^/]+)/(?:refs/heads/)?([^/]+)/(.+)", url)
    if not m or re.fullmatch("[0-9a-f]{40}", m[2]):
        return url
    try:
        q = urllib.request.Request(f"{GIT}{m[1]}.git/info/refs?service=git-upload-pack", headers={"User-Agent": "enjambre/1"})
        with urllib.request.urlopen(q, timeout=30) as r:
            x = re.search(rb"([0-9a-f]{40}) refs/heads/" + re.escape(m[2].encode()) + rb"\n", r.read())
    except OSError:
        x = None
    return f"{RAW}{m[1]}/{x[1].decode()}/{m[3]}" if x else url


def bajar_red(sitio: str, nombre: str, destino, espera=0.0) -> None:
    """Un método cerrado, como lo deja `recoger.empaquetar`: primero su NOMBRE.json y después los trozos."""
    with tempfile.TemporaryDirectory() as d:
        bajar(f"{sitio}/{nombre}.json", f"{d}/j", espera=espera)
        x = json.loads(Path(d, "j").read_text(encoding="utf-8"))
        for i, t in enumerate(x["trozos"], 1):
            bajar(f"{sitio}/{nombre}.tgz.{i}", f"{d}/{i}", sha=t["sha256"], espera=min(espera, 10))
        b = b"".join(Path(d, str(i)).read_bytes() for i in range(1, len(x["trozos"]) + 1))
    if hashlib.sha256(b).hexdigest() != x["sha256"]:
        raise SystemExit(f"{nombre}: los trozos no forman lo que tenían que formar")
    with tarfile.open(fileobj=io.BytesIO(b)) as t:
        t.extractall(destino, filter="data")


def bajar(url: str, destino, sha="", espera=0.0, cada=20.0) -> str:
    """Devuelve el sha256 de lo que ha llegado. `espera`, en minutos: cuánto se insiste si no está."""
    destino, fin, i, dicho = Path(destino), time.monotonic() + 60 * espera, 0, 0.0
    while True:
        # Al insistir se cambia la dirección con algo que no significa nada: los servidores intermedios recuerdan un rato que no estaba.
        u = lo_ultimo(url)
        u = f"{u}{'&' if '?' in u else '?'}n={int(time.time())}" if i and u == url and url.startswith("http") else u
        try:
            with urllib.request.urlopen(urllib.request.Request(u, headers={"User-Agent": "enjambre/1", "Cache-Control": "no-cache"}), timeout=120) as r:
                b = r.read()
            h = hashlib.sha256(b).hexdigest()
            if not sha or h == sha:
                break
            fallo = f"su sha256 es {h} y tiene que ser {sha}"
        except (OSError, urllib.error.HTTPError) as e:
            fallo = str(e)
        i += 1
        if time.monotonic() > fin and i > 4:
            raise SystemExit(f"no se puede bajar {url}: {fallo}")
        if time.monotonic() - dicho > 120 or not dicho:
            print(f"todavía no: {url.rsplit('/', 1)[-1]} ({fallo}); queda por esperar {max(0.0, fin - time.monotonic()) / 60:.0f} min", flush=True)
            dicho = time.monotonic()
        time.sleep(cada if espera else 2 * i)
    if url.split("?")[0].endswith(".cif"):
        b = descifrar(b, os.environ.get("ENJAMBRE_INVITACION") or "")
    if url.split("?")[0].endswith((".tgz", ".tar.gz")):
        destino.mkdir(parents=True, exist_ok=True)
        with tarfile.open(fileobj=io.BytesIO(b)) as t:
            t.extractall(destino, filter="data")
    else:
        destino.parent.mkdir(parents=True, exist_ok=True)
        destino.write_bytes(b)
    print(f"{url.rsplit('/', 1)[-1]}: {len(b)} bytes, sha256 {h}", flush=True)
    return h


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("url", help="o, con --cifrar, un fichero de aquí")
    p.add_argument("destino")
    p.add_argument("--sha", default="")
    p.add_argument("--espera", type=float, default=0.0, metavar="MINUTOS")
    p.add_argument("--cifrar", action="store_true")
    a = p.parse_args()
    if a.cifrar:
        b = cifrar(Path(a.url).read_bytes(), ventana.invitacion())
        Path(a.destino).write_bytes(b)
        return print(f"{a.destino}: {len(b)} bytes, sha256 {hashlib.sha256(b).hexdigest()}")
    bajar(a.url, a.destino, a.sha, a.espera)


if __name__ == "__main__":
    main()
