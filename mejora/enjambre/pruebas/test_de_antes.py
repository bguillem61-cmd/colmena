"""Una mesa que ya va por la carrera siguiente sigue dando la anterior: sin eso, si nadie copió a tiempo lo que aprendió esa IA, se queda sin examen."""

import json
import urllib.error
import urllib.request

import pytest

import relevistas as rv
from enjambre import cadena as ca

COPIA = "copias/paso-00003/anadido/adapter_model.safetensors"


def pide(p, ruta):
    with urllib.request.urlopen(p.url + ruta, timeout=5) as r:
        return r.read()


@pytest.fixture
def dos(tmp_path):
    """La mesa que está en marcha y, en la carpeta de al lado, una carrera acabada: con su cadena, lo que escribieron los equipos y lo que aprendió."""
    for x in ("vieja", "nueva", "mesas"):
        (tmp_path / x).mkdir()
    casa = tmp_path / "mesas"
    d, cuenta = rv.crear(tmp_path / "vieja")
    p = rv.Puesta(d, cuenta)
    e = rv.Equipo([p.url], tmp_path / "equipo")  # sin nadie que enseñe, una carrera no da pasos
    e.start()
    rv.hasta(lambda: len(p.mesa.cad.es) >= 4 and any((d / "respuestas").glob("*.json")), "unos pasos")
    e.matar()
    p.apagar()
    n = p.mesa.conf["id"]
    d = d.rename(casa / n[:16])
    (d / COPIA).parent.mkdir(parents=True, exist_ok=True)
    (d / COPIA).write_bytes(b"lo aprendido")
    otra, cuenta = rv.crear(tmp_path / "nueva")
    p = rv.Puesta(otra.rename(casa / "propia"), cuenta)
    yield p, n, d
    p.apagar()


def test_la_carrera_anterior_se_sigue_dando(dos):
    p, n, d = dos
    assert p.mesa.conf["id"] != n and json.loads(pide(p, "/config"))["id"] == p.mesa.conf["id"]
    assert json.loads(pide(p, f"/config?c={n}")) == json.loads((d / "mesa.json").read_bytes())
    quiero = [json.loads(x) for x in (d / "apuntes.jsonl").read_bytes().splitlines()]
    assert len(quiero) >= 3 and json.loads(pide(p, f"/apuntes?desde=0&c={n}"))["apuntes"] == quiero and json.loads(pide(p, f"/apuntes?desde=2&c={n}"))["apuntes"] == quiero[2:]
    assert ca.leer_apunte(quiero[0]).id and json.loads(pide(p, f"/apuntes?desde=999&c={n}")) == {"apuntes": []}
    assert pide(p, f"/fichero?ruta={COPIA}&c={n}") == b"lo aprendido"
    # Con esto otros la comprueban entera: la ficha del modelo, los ejercicios y cada cosa que escribieron los equipos.
    for f in ("manifiesto.json", "banco.jsonl"):
        assert pide(p, f"/{f}?c={n}") == (d / f).read_bytes()
    escritos = sorted((d / "respuestas").iterdir())
    assert escritos and all(pide(p, f"/fichero?ruta=respuestas/{f.name}&c={n}") == f.read_bytes() for f in escritos)
    assert "manda" in json.loads(pide(p, "/estado"))  # y la suya sigue como si nada
    assert json.loads(pide(p, f"/config?c={p.mesa.conf['id']}"))["id"] == p.mesa.conf["id"]


def test_y_nada_mas(dos):
    p, n, _ = dos
    for ruta in ("/config?c=" + "ab" * 32, "/config?c=../nueva", "/banco.jsonl?c=" + "ab" * 32, "/fichero?ruta=copias/paso-00004/anadido/adapter_model.safetensors&c=N", "/fichero?ruta=../propia/mesa.json&c=N",
                 "/fichero?ruta=apuntes.jsonl&c=N", "/fichero?ruta=copias/paso-00003/../../mesa.json&c=N", "/fichero?ruta=respuestas/../mesa.json&c=N", "/fichero?ruta=mesa.json&c=" + "ab" * 32, "/estado?c=N"):
        with pytest.raises(urllib.error.HTTPError) as e:
            pide(p, ruta.replace("=N", "=" + n))
        assert e.value.code in (400, 404, 410), ruta
    assert json.loads(pide(p, "/config"))["id"] == p.mesa.conf["id"]
