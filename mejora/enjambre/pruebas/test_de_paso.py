"""Las carpetas de paso: no se quedan para siempre, y nadie borra la que otro está usando."""

import json
import os
import signal
import subprocess
import sys
import tempfile
from pathlib import Path

import pytest

from comun import de_paso

MEJORA = Path(__file__).resolve().parents[2]
fcntl = pytest.importorskip("fcntl")


def programa(codigo: str, **k) -> subprocess.Popen:
    """Otro programa, que dice una línea cuando ha hecho lo suyo y espera a que le manden otra."""
    p = subprocess.Popen([sys.executable, "-c", codigo], cwd=MEJORA, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, **k)
    p.dijo = p.stdout.readline().strip()
    return p


def usa(donde) -> subprocess.Popen:
    return programa(f"from comun import de_paso\nd = de_paso.carpeta('anadido-', {str(donde)!r})\nprint(d, flush=True)\ninput()\n(d / 'anadido.gguf').write_text('x')\nprint('escrito', flush=True)")


def hay(donde) -> set[str]:
    return {str(d) for d in Path(donde).glob("anadido-*")}


def test_ni_se_queda_ni_se_le_quita_a_otro(tmp_path):
    """Con dos tarjetas hay dos programas en el mismo ordenador. Si el que llega borrara lo que usa el otro, lo dejaría sin poder escribir."""
    (vieja := tmp_path / "anadido-abcd").mkdir()  # la de una versión de antes, que puede seguir en marcha: no lleva cerrojo
    a = usa(tmp_path)
    b = usa(tmp_path)
    assert hay(tmp_path) == {str(vieja), a.dijo, b.dijo} and f"-{a.pid}-" in a.dijo
    assert a.communicate("\n", timeout=30)[0].strip() == "escrito" and a.returncode == 0, "el segundo le ha quitado la carpeta al primero"
    assert hay(tmp_path) == {str(vieja), b.dijo}, "al salir borra la suya y ninguna más"
    b.send_signal(signal.SIGKILL)
    b.wait()
    assert hay(tmp_path) == {str(vieja), b.dijo}
    c = usa(tmp_path)
    assert hay(tmp_path) == {str(vieja), c.dijo}, "el siguiente borra la del que murió de golpe"
    c.communicate("\n", timeout=30)


def test_un_hijo_no_borra_la_de_su_padre(tmp_path):
    d = de_paso.carpeta("anadido-", tmp_path)
    if not (hijo := os.fork()):
        de_paso._al_salir()
        os._exit(0)
    os.waitpid(hijo, 0)
    assert d.is_dir()
    de_paso.quitar(d)
    assert not d.exists()


def test_quien_ensena_no_deja_lo_aprendido_en_la_memoria():
    """Cada vez que se entraba en una carrera quedaban 77 MB en /dev/shm, y allí seguían hasta reiniciar el ordenador."""
    pytest.importorskip("torch")
    donde = "/dev/shm" if Path("/dev/shm").is_dir() else tempfile.gettempdir()
    man = MEJORA / "datos/grande/manifiesto.json"
    if not man.exists():
        pytest.skip("sin la ficha del modelo")
    escribe = f"""
import json
from enjambre import aprender_pc as pc
e = pc.EscritorLlama("no-hay.gguf", json.load(open({str(man)!r})), {{}}, {{}}, clase=object)
print(e.carpeta, flush=True)
input()
"""
    uno = programa(escribe)
    assert Path(uno.dijo).parent == Path(donde) and uno.dijo in hay(donde)
    uno.communicate("\n", timeout=60)
    dos = programa(escribe)
    dos.kill()
    dos.wait()
    assert uno.dijo not in hay(donde) and dos.dijo in hay(donde)
    tres = programa(escribe)
    assert dos.dijo not in hay(donde)
    tres.communicate("\n", timeout=60)
    assert tres.dijo not in hay(donde)


def test_si_no_cabe_en_la_memoria_va_al_disco(monkeypatch, tmp_path):
    """En un contenedor de Docker /dev/shm son 64 MB si no se pide más, y lo aprendido con la IA grande ocupa 77: quien enseñaba se moría al escribirlo, con el modelo ya cargado, y en cada intento."""
    with monkeypatch.context() as m:
        m.setattr(de_paso.shutil, "disk_usage", lambda _: type("Disco", (), {"free": 64 << 20}))
        assert de_paso.memoria(77 << 20) is None and de_paso.memoria(10 << 20) == "/dev/shm"
    with monkeypatch.context() as m:
        m.setattr(de_paso, "MEMORIA", str(tmp_path / "no-hay"))
        assert de_paso.memoria(1) is None
    pytest.importorskip("torch")
    from enjambre import aprender_pc as pc

    man, pide = MEJORA / "datos/grande/manifiesto.json", []
    if not man.exists():
        pytest.skip("sin la ficha del modelo")
    monkeypatch.setattr(de_paso, "memoria", pide.append)
    e = pc.EscritorLlama("no-hay.gguf", json.loads(man.read_text()), {}, {"a": (1000, 16)}, clase=object)
    assert pide == [64000] and e.carpeta.parent == Path(tempfile.gettempdir())
    de_paso.quitar(e.carpeta)


def test_si_no_se_puede_bajar_la_carrera_no_queda_la_copia(tmp_path, monkeypatch):
    """La copia para comprobar un paso discutido: si fallaba la bajada se quedaba lo bajado, y al siguiente intento, otra."""
    from enjambre import equipo_cuenta as ec

    class Guia:
        perito, peritando, trabajo, conf, r = None, True, tmp_path, {"id": "c"}, {"calla": 0.0}
        mesas = type("M", (), {"urls": staticmethod(lambda: [])})
        dice = staticmethod(lambda *_: None)
    vistas = []
    monkeypatch.setattr(ec.rl, "bajar_carrera", lambda _u, d, _c: vistas.append((d, d.is_dir())) or (_ for _ in ()).throw(SystemExit("no la da nadie")))
    ec.Guia._peritar(Guia, "a", 0)
    assert [x for _, x in vistas] == [True] and not list(tmp_path.glob("perito-*")) and not Guia.peritando
