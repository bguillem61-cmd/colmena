"""Nada de esta carpeta puede llevar el nombre ni la cuenta del repositorio en el que se trabaja: lo que se publica con cada
ejercicio queda copiado para siempre."""
import re
import subprocess
from pathlib import Path

import pytest

RAIZ = Path(__file__).resolve().parent.parent


def test_ningun_fichero_nombra_el_repositorio():
    try:
        url = subprocess.run(["git", "remote", "get-url", "origin"], cwd=RAIZ, capture_output=True, text=True, check=True).stdout.strip()
    except (OSError, subprocess.CalledProcessError):
        pytest.skip("no es una copia de git con origen")
    m = re.search(r"([^/:]+)/([^/]+?)(?:\.git)?$", url)
    if not m:
        pytest.skip("origen sin dueño ni nombre")
    if m[2] == "colmena":
        pytest.skip("es el repositorio público: de ahí se bajan los ficheros grandes, y su dirección tiene que salir")
    malas = [f"{m[1]}/{m[2]}".lower()]
    ficheros = subprocess.run(["git", "ls-files", "-z", "."], cwd=RAIZ, capture_output=True, check=True).stdout.decode().split("\0")
    mal = [f for f in ficheros if f and (RAIZ / f).is_file() and any(x in (RAIZ / f).read_bytes().decode("utf-8", "replace").lower() for x in malas)]
    assert not mal, mal
