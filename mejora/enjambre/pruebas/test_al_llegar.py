"""Lo que pregunta un puesto de una cadena según le llega (interno/carreras/llega.go): si cumple las reglas, con la misma cadena dos veces y sin los ficheros de los equipos. Y cuál de dos es la buena, cuando ya ha mirado él cuántos apuntes de la suya conocía a su hora."""

import json
import subprocess
import sys
import time
from types import SimpleNamespace

import relevistas as rv
import test_relevo
from conftest import MEJORA
from enjambre import cadena as ca
from enjambre import cuentas as cu
from test_relevo import cadena_a_mano


def una_semana(tmp_path, monkeypatch, pasos):
    """Una carrera que empezó hace ocho días, con esos pasos de un cuarto de hora y tres cuentas que se repasan. Y cómo se pregunta por unas cadenas suyas."""
    hace = int(time.time() * 1000) - 8 * 86400_000
    carpeta, mesa = rv.crear(tmp_path, segundos=900.0, minutos=7 * 24 * 60 - 60, relevo={"espera_larga": 300.0, "calla": 30.0, "turno": 10.0, "nuevas": 99, "desde": hace, "joven": 10, "hasta": hace + 7 * 86400_000 - 3600_000})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(3)]
    monkeypatch.setattr(test_relevo, "time", SimpleNamespace(time=lambda: (hace + 900_000 + 600_000) / 1000))
    cad, paso, relevo = cadena_a_mano(conf, mesa)
    for _ in range(pasos):
        paso(k, ms=900_000, repasan=bool(cad.es), claves=k)

    def dice(*cadenas, mas=()):
        fs = []
        for i, x in enumerate(cadenas):
            fs.append(tmp_path / f"cadena-{i}.jsonl")
            fs[-1].write_text("".join(json.dumps(s) + "\n" for s in x))
        fs = (fs * 2)[:2]
        return json.loads(subprocess.run([sys.executable, "-B", "-m", "premios.ramas", str(carpeta / "mesa.json"), *map(str, fs), *mas], capture_output=True, text=True, cwd=MEJORA, timeout=100, check=True).stdout)
    return conf, mesa, k, cad, relevo, dice


def test_un_relevo_vale_si_lo_voto_la_gente(tmp_path, monkeypatch):
    conf, mesa, k, cad, relevo, dice = una_semana(tmp_path, monkeypatch, 20)
    antes, otra, listo = [e.s for e in cad.es], cu.Cuenta.nueva(), cu.Cuenta.nueva()
    c = {"v": 1, "carrera": conf["id"], "mandato": 1, "paso": cad.paso, "anterior": cad.ultimo, "votos": [], "motivo": "", "ms": cad.ms + 3_600_000}
    voto = lambda x, ms: x.sellar("enjambre/voto", {"v": 1, "carrera": conf["id"], "mandato": 1, "mesa": listo.dir, "anterior": cad.ultimo, "ms": ms})
    inventados = {"sin votos": [], "con cinco cuentas suyas": [voto(cu.Cuenta.nueva(), c["ms"]) for _ in range(5)], "con uno de verdad, de dentro de un año": [voto(k[0], c["ms"] + 365 * 86400_000)]}
    for que, votos in inventados.items():
        r = c | {"votos": votos, "ms": max([c["ms"], *(json.loads(cu.base64.urlsafe_b64decode(v["c"] + "=="))["ms"] for v in votos)])}
        assert dice([*antes, listo.sellar("enjambre/relevo", r)])["valen"] == [False, False], que
    assert dice(antes)["valen"] == [True, True]
    relevo(k, otra, ms=3 * 900_000 + 60_000)
    assert dice([e.s for e in cad.es])["valen"] == [True, True]


def test_los_pasos_de_quien_no_manda_no_valen(tmp_path, monkeypatch):
    conf, mesa, k, cad, _, dice = una_semana(tmp_path, monkeypatch, 20)
    buena, listo, anterior, mala = [e.s for e in cad.es], cu.Cuenta.nueva(), cad.ultimo, []
    for n in range(31):  # como uno de verdad, y bien enlazados
        mala.append(listo.sellar("enjambre/paso", json.loads(json.dumps(cad.es[-1].c)) | {"anterior": anterior, "paso": cad.paso + n, "ms": cad.ms + 1 + n}))
        anterior = cu.abrir(mala[-1], "enjambre/paso")[0]
    assert dice(buena + mala)["valen"] == [False, False]
    assert dice(buena + mala, buena) == {"mejor": "otra", "valen": [False, True]}  # aunque sean más de treinta


def test_los_treinta_los_cuenta_quien_sabe_desde_cuando_los_conoce(tmp_path, monkeypatch):
    conf, mesa, k, cad, _, dice = una_semana(tmp_path, monkeypatch, 3)
    ramas = []
    for ms in (900_000, 900_001):
        r, paso, _ = cadena_a_mano(conf, mesa, cad.hasta(3))
        for _ in range(31):
            paso(k, ms=ms, repasan=True, claves=k)
        ramas.append(r)
    peor, buena = ([e.s for e in r.es] for r in (ramas if ca.mejor(*ramas) else ramas[::-1]))
    assert dice(peor, buena)["mejor"] == "una"  # si nadie dice otra cosa, los de la que se tiene se conocieron todos a su hora
    assert dice(peor, buena, mas=["--sin-tope"])["mejor"] == "otra" and dice(buena, peor, mas=["--sin-tope"])["mejor"] == "una"
