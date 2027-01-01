"""De los registros de una carrera de verdad, minúscula, sale lo que hizo cada cuenta antes de que nazca la red («red silla sorteo --carreras»), igual que con el segundo programa. Es lo que da papeletas para los nueve puestos."""

import json
import shutil
import subprocess
import sys
import time
from pathlib import Path

import pytest

MEJORA = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(MEJORA), str(MEJORA / "enjambre" / "pruebas")]
pytest.importorskip("numpy")
import relevistas as rv  # noqa: E402
from enjambre import registros  # noqa: E402
from premios import semana  # noqa: E402
from relevistas import hasta  # noqa: E402
from test_relevo import sitio  # noqa: E402, F401

DE_LA_CASA = MEJORA / "enjambre" / "pruebas"


@pytest.mark.skipif(not shutil.which("go"), reason="falta Go para construir el programa")
def test_el_trabajo_de_antes_sale_de_los_registros(sitio, tmp_path):  # noqa: F811
    a = sitio.crear(pasos_max=8, repasar=0.5)
    for e in [*sitio.equipos(a, 3), *sitio.equipos(a, 1, notas_falsas=True)]:
        e.join(60)
    hasta(lambda: a.mesa.fin, "el final")
    subprocess.run(["go", "build", "-C", str(MEJORA.parent), "-tags", "pruebas", "-o", str(tmp_path / "red"), "./cmd/red"], check=True, timeout=600)
    es = [semana.eslabon(l) for l in (a.mesa.dir / "apuntes.jsonl").read_bytes().split(b"\n") if l]
    time.sleep(max(0, es[-1]["ms"] / 1000 + 1.1 - time.time()))  # que el cierre sea después del último paso
    corte = int(time.time())
    desde = corte - 7 * ((corte - es[0]["ms"] // 1000) // 7 + 1)  # semanas de siete segundos: las que hagan falta para que entre la carrera
    regla = {"v": 1, "perfil": "local", "desde": desde, "corte": corte, "dia": 1, "semanas": 1, "receta": semana.ajustes((a.mesa.dir / "mesa.json").read_bytes())["receta"],
             "abren": [es[0]["quien"]], "excluidas": [], "azar": "falso:x"}
    rv.vocabulario(tmp_path / "v.json")
    (tmp_path / "nadie").mkdir()
    amb = rv.amb(DE_LA_CASA) | {"RED_PYTHON": sys.executable, "RED_MEJORA": str(MEJORA), "RED_CORRECTOR": "relevistas:corregir", "RED_VOCABULARIO": str(tmp_path / "v.json"), "RED_PYTHONPATH": str(DE_LA_CASA)}

    def sortear(salida, **cambia):
        (tmp_path / "regla.json").write_text(json.dumps(regla | cambia))
        o = ["silla", "sorteo", "--regla", tmp_path / "regla.json", "--candidaturas", tmp_path / "nadie", "--carreras", a.mesa.dir, "--datos", tmp_path / "datos", "--salida", tmp_path / salida]
        r = subprocess.run([str(x) for x in (tmp_path / "red", *o)], env=amb, capture_output=True, text=True, timeout=120)
        return r.stdout + r.stderr
    dice = sortear("sorteo")
    f = tmp_path / "sorteo" / "unidades.json"
    assert f.exists(), dice
    semanas = json.loads(f.read_text())["semanas"]
    malas = [x["nombre"] for x in registros.comprobar(a.mesa.dir, vocabulario=tmp_path / "v.json", corrector="relevistas:corregir")["malas"]]
    assert malas  # uno ponía notas falsas
    for i, s in enumerate(semanas):
        ini = 1000 * (desde + 7 * i)
        assert s == semana.ensenado(a.mesa.dir, es[-1]["id"], ini, ini + 7000, malas), i
    assert sum(len(s) for s in semanas) >= 3
    assert "no se enseña con la receta" in sortear("otra", receta="1" * 64) and "no la abrió nadie" in sortear("otra", abren=["0x" + "1" * 40])
    assert not (tmp_path / "otra" / "lista.json").exists()
