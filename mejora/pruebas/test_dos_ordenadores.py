"""Los ejercicios que se practican los fabrica cada ordenador por su cuenta, y tienen que salir iguales en todos: si no, nadie puede enseñar en la carrera en la que toquen. Pasó con las letras dibujadas, que
salían según el orden en que el disco da los ficheros."""

import json
import os
import subprocess
import sys
from pathlib import Path

import pytest

pytest.importorskip("reasoning_gym")
MEJORA = Path(__file__).resolve().parents[1]
OTRO = '''
import os, time
lista, mira, t, b = os.listdir, os.scandir, time.time, time.time()
os.listdir = lambda *a: lista(*a)[::-1]
class Mira(list):
    __enter__ = lambda s: s
    __exit__ = lambda s, *a: None
    close = lambda s: None
os.scandir = lambda *a: Mira(list(mira(*a))[::-1])
time.time = lambda: b + 4e6 + 200 * (t() - b)
os.cpu_count = lambda: 64
'''
FABRICA = '''
import json, sys
from banco import gimnasio as g
tareas = sys.argv[1:] or [t for t in g.AJUSTES if t not in g.RESERVADAS and t not in g.VETADAS]
print(json.dumps({f"{t} {n} {i}": g.fabricar(t, n, "practica/dos-ordenadores", i) for t in tareas for n in g.AJUSTES[t] for i in range(2)}))
'''


def _fabrica(otro: bool, *tareas) -> dict:
    """Con `otro`, como en un ordenador en el que el disco da los ficheros al revés, los conjuntos salen en otro orden, es otro día, el reloj va mucho más deprisa y hay más procesadores."""
    amb = os.environ | {"PYTHONPATH": str(MEJORA), "PYTHONHASHSEED": "77" if otro else "1", "TZ": "Asia/Tokyo" if otro else "UTC", "PYTHONDONTWRITEBYTECODE": "1"}
    p = subprocess.run([sys.executable, "-W", "ignore", "-c", (OTRO if otro else "") + FABRICA, *tareas], cwd=MEJORA, env=amb, capture_output=True, text=True, timeout=600)
    assert not p.returncode, p.stderr[-800:]
    return json.loads(p.stdout)


def test_salen_iguales_en_dos_ordenadores():
    a, b = _fabrica(False), _fabrica(True)
    assert len(a) > 300 and [k for k in a if a[k] != b[k]] == []


def test_y_se_veria_si_no():
    a, b = _fabrica(False, "figlet_font"), _fabrica(True, "figlet_font")
    assert any(a[k] != b[k] for k in a), "si algún día sale igual, se puede quitar de VETADAS"
