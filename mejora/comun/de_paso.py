"""Carpetas de paso que no se quedan para siempre aunque el programa muera de golpe.

Cada una lleva en el nombre el número de su proceso, y dentro un cerrojo que el sistema suelta en cuanto ese proceso se acaba, sea como sea. Quien crea otra borra antes las que no tenga nadie. El número solo no
basta para saberlo: se repite, y dos contenedores que comparten la memoria no ven los procesos del otro. Una sin cerrojo puede ser de un programa de antes que siga en marcha, y no se toca.
"""

from __future__ import annotations

import atexit
import os
import shutil
import tempfile
from pathlib import Path

try:
    import fcntl
except ImportError:  # en Windows van con los temporales del programa, que se borran al empezar (interno/ensenar)
    fcntl = None

CERROJO = ".cerrojo"
MEMORIA = "/dev/shm"
_mias: dict[Path, tuple] = {}  # cada una, con su cerrojo y el proceso que la creó: un hijo no borra la de su padre al salir


def memoria(n: int) -> str | None:
    """Dónde poner n bytes que se reescriben cada poco: en la memoria del ordenador si caben con holgura y, si no, None, que son los temporales, en el disco. En un contenedor de Docker esa memoria son 64 MB si no se
    pide más, y lo aprendido con la IA grande ocupa 77: quien enseñaba se moría en cada intento, ya con el modelo cargado."""
    try:
        return MEMORIA if shutil.disk_usage(MEMORIA).free > 2 * n else None
    except OSError:  # aquí no hay de eso
        return None


def carpeta(prefijo: str, donde=None) -> Path:
    """Una nueva, que se borra sola al salir."""
    donde = Path(donde or tempfile.gettempdir())
    limpiar(prefijo, donde)
    d = Path(tempfile.mkdtemp(prefix=f"{prefijo}{os.getpid()}-", dir=donde))
    f = None
    if fcntl:
        f = open(d / f"{CERROJO}.nuevo", "w")
        fcntl.flock(f, fcntl.LOCK_EX)
        os.rename(f.name, d / CERROJO)  # cuando se ve, ya está cerrado: nadie puede tomarla por abandonada
    _mias[d] = f, os.getpid()
    return d


def limpiar(prefijo: str, donde) -> None:
    """Quita las que dejaron programas que ya no están."""
    for c in Path(donde).glob(f"{prefijo}*/{CERROJO}") if fcntl else ():
        try:
            with open(c, "r+") as f:
                fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
                shutil.rmtree(c.parent, ignore_errors=True)
        except OSError:  # la está usando otro programa, o es de otra persona
            pass


def quitar(d: Path) -> None:
    f, _ = _mias.pop(d, (None, 0))
    shutil.rmtree(d, ignore_errors=True)
    if f:
        f.close()


@atexit.register
def _al_salir() -> None:
    for d in [d for d, (_, p) in _mias.items() if p == os.getpid()]:
        quitar(d)
