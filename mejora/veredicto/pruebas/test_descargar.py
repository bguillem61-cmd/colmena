import json

import pytest

from comun import red
from veredicto import descargar
from veredicto.bloques import REPARTO


def test_todo_tiene_origen_licencia_y_resumen():
    for n, f in descargar.FICHEROS.items():
        assert f["url"].startswith("https://") and len(f["sha256"]) == 64 and f["bytes"] > 0, n
        assert f["licencia"] in ("MIT", "Apache-2.0", "CC-BY-4.0", "CC-BY-SA-4.0") and f["autores"] and f["texto"] and f["ficha"], n
        assert "/main/" not in f["url"] and "/HEAD/" not in f["url"], n  # siempre una versión fija
    assert {c for p in REPARTO.values() for c, _ in p} == set(descargar.CONJUNTOS)
    assert all(x["nombre"] and x["motivo"] for x in descargar.REGISTRO["excluidos"]) and "Claude" in json.dumps(descargar.REGISTRO["excluidos"])


def test_los_conjuntos_dan_para_el_examen():
    assert all(k <= descargar.CONJUNTOS[c][3] for p in REPARTO.values() for c, k in p)


def test_un_fichero_cambiado_no_vale(tmp_path, monkeypatch):
    """Si el servidor manda otra cosa, no se usa."""
    monkeypatch.setenv("COLMENA_EXAMEN", str(tmp_path))

    class Resp:
        def __enter__(self):
            return self

        def __exit__(self, *a):
            pass

        def read(self, n=-1, hecho=[]):
            hecho.append(1)
            return b"otra cosa" if len(hecho) == 1 else b""
    monkeypatch.setattr(red.urllib.request, "urlopen", lambda *a, **k: Resp())
    with pytest.raises(RuntimeError, match="no es el esperado"):
        descargar.fichero("mgsm_es")


@pytest.mark.skipif(not (descargar.carpeta() / "mgsm_es.tsv").exists(), reason="las pruebas públicas no están descargadas")
def test_lectura():
    assert len(descargar.leer("mgsm_es")) == len(descargar.leer("mgsm_ca")) == 250 and descargar.leer("mgsm_es")[0]["respuesta"] == "18"
    f = descargar.frases()
    assert all("{text}" in p and "{labels_str}" in p for p, _ in f["letra"].values()) and set(f["mates"]) == {"es", "en"}
