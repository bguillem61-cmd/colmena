"""Los ejercicios de una carrera son los que salen de una ronda pública y de lo que practica su IA, o no se entra en ella ni se paga."""

import json
import subprocess
import sys
import time
from pathlib import Path

import pytest

gim = pytest.importorskip("banco.gimnasio", reason="pide Reasoning Gym")
import aspirantes as asp
from comun import azar_publico as ap
from comun.ficheros import guardar_jsonl
from enjambre import cadena as ca
from enjambre import ejercicios as ej
from enjambre import mesa, registros

MEJORA = ej.SERIE.parents[1]
AZAR, CUANTOS = "5e" * 32, 60


@pytest.fixture(scope="module")
def suya(tmp_path_factory):
    """Una aspirante que practica dos cosas, y lo que hace falta para abrir una carrera suya."""
    d = tmp_path_factory.mktemp("suya")
    a = asp.leer((MEJORA / "datos" / "aspirantes" / "qwen3.5-4b.json").read_bytes())
    serie = json.loads(a["serie"])
    man = json.loads(a["manifiesto"])  # un modelo de solo pruebas: a los demás no se les deja practicar tan poco (aspirantes.SERIE)
    man["modelo"] |= {"origen": "solo-pruebas", "bytes": 1000}
    a |= {"manifiesto": asp.compacto(man), "tareas": asp.practica({"binary_matrix": [4], "count_bits": [7]}), "serie": asp.compacto(serie | {"ejercicios": CUANTOS, "ajustes": serie["ajustes"] | {"apartar": 5}})}
    (d / "asp.json").write_bytes(asp.escribir(a))
    for f in ("manifiesto", "config"):
        (d / f).write_text(a[f], encoding="utf-8")
    return d


def abrir(d, carpeta, azar=AZAR, banco=None, hace=60, nombre=None, **mas) -> dict:
    """Como la abre el programa. `banco`: otros ejercicios; `hace`: los segundos que tenía ya la ronda."""
    _, tareas, _ = ej.de_quien(d / "asp.json")
    guardar_jsonl(carpeta / "bolsa.jsonl", banco or gim.pedir(tareas, CUANTOS, f"practica/{azar}", "practica", 1))
    ahora = time.time()
    aj = json.loads(json.loads((d / "asp.json").read_text())["serie"])["ajustes"]
    return mesa.crear(carpeta / "m", json.loads((d / "config").read_text()), d / "manifiesto", [carpeta / "bolsa.jsonl"], None, azar, nombre or f"ronda {ap.ronda_en(ahora - hace)}",
                      relevo={"azar": "drand", "primera": "0x" + "1" * 40, "desde": int(ahora * 1000)}, aspirante=mas.pop("aspirante", asp.nombre((d / "asp.json").read_bytes())), **aj | mas)


def test_los_que_tocan(suya, tmp_path):
    c = abrir(suya, tmp_path)
    assert c["ejercicios"] == CUANTOS - 5 and ej.comprobar(c, suya / "asp.json") == int(c["nombre"].split()[1])


@pytest.mark.parametrize("que", ["regalados", "otro azar", "ronda vieja", "ronda que no ha salido", "sin ronda", "otra IA", "menos"])
def test_los_que_no(suya, tmp_path, que):
    _, tareas, _ = ej.de_quien(suya / "asp.json")
    buenos = lambda n=CUANTOS, azar=AZAR: gim.pedir(tareas, n, f"practica/{azar}", "practica", 1)
    c = abrir(suya, tmp_path, **{
        "regalados": {"banco": [*buenos()[1:], gim.pedir(tareas, 1, "a mi gusto", "practica", 1)[0]]}, "otro azar": {"banco": buenos(azar="7a" * 32)}, "ronda vieja": {"hace": ej.RATO + 60},
        "ronda que no ha salido": {"hace": -30}, "sin ronda": {"nombre": "la mía"}, "otra IA": {"aspirante": "ab" * 32}, "menos": {"banco": buenos(30)}}[que])
    with pytest.raises(ej.NoSon):
        ej.comprobar(c, suya / "asp.json")


def test_quien_paga_lo_mira_una_vez(suya, tmp_path, monkeypatch):
    """Primero que el azar sea el de esa ronda, que cuesta poco; y fabricarlos, solo la primera vez."""
    c = abrir(suya, tmp_path)
    n, m = c["nombre"].split()[1], tmp_path / "m"
    mira = lambda sabidas: registros._los_que_tocan(m, c, suya / "asp.json", sabidas)
    with pytest.raises(ca.Faltan) as e:
        mira({})
    assert e.value.args[0] == [int(n)]
    with pytest.raises(ca.Falsa, match="ronda"):
        mira({n: "00" * 32})
    mira({n: AZAR})
    monkeypatch.setattr(ej, "comprobar", lambda *_: pytest.fail("los fabrica otra vez"))
    mira({n: AZAR})
    with pytest.raises(ca.Falsa):
        registros._los_que_tocan(m, c | {"nombre": "x"}, suya / "asp.json", {n: AZAR})


def test_la_de_siempre():
    """Sin aspirante, lo que practica la IA con la que nació la red."""
    nombre, tareas, cuantos = ej.de_quien()
    assert nombre == "" and cuantos == 24000 and tareas == asp.tareas_de(MEJORA / "datos" / "grande" / "elegidas-red.json")


def test_en_otro_proceso_mientras_se_abre_la_ia(suya, tmp_path):
    """El equipo no espera a que acabe para ir abriendo la IA, pero no empieza sin saber lo que dice. Que no se haya podido mirar no es que la carrera esté mal."""
    c = abrir(suya, tmp_path)
    bien = ej.aparte(c, str(suya / "asp.json"), tmp_path)
    assert bien() == f"son los que salen de la ronda {c['nombre'].split()[1]}"
    mal = ej.aparte(c | {"azar": "7a" * 32}, str(suya / "asp.json"), tmp_path)
    with pytest.raises(ej.NoSon, match="no son los que salen de su azar"):
        mal()
    with pytest.raises(RuntimeError, match="no he podido mirar"):
        ej.aparte(c, str(tmp_path / "no está.json"), tmp_path)()


@pytest.mark.parametrize("como", ["procesador", "reloj"])
def test_una_lista_que_no_acaba_no_para_a_quien_la_comprueba(suya, tmp_path, monkeypatch, como):
    """Alguien abre una carrera con unos ejercicios que no se acaban nunca de fabricar. Ni un equipo ni un puesto se quedan esperando: no es la que toca, y pasan a otra cosa."""
    c = abrir(suya, tmp_path)
    cuelga = f"""
import sys
from banco import gimnasio as g
from enjambre import ejercicios
def cuelga(*_):
    while True: pass
g.TOPE, g.hacer = {3 if como == "procesador" else 15}, cuelga
sys.exit(ejercicios.main())
"""
    lanza = ej.subprocess.Popen
    monkeypatch.setattr(ej.subprocess, "Popen", lambda a, **k: lanza([sys.executable, "-c", cuelga, *a[4:]], **k))
    if como == "reloj":
        monkeypatch.setattr(ej, "ESPERA", 6)
    with pytest.raises(ej.NoSon, match="no se acaban de fabricar: iba por" if como == "procesador" else "no se han acabado de fabricar"):
        ej.aparte(c, str(suya / "asp.json"), tmp_path)()
    with pytest.raises(registros.Falsa, match="fabricar"):
        registros._los_que_tocan(tmp_path / "m", c, str(suya / "asp.json"), None)


@pytest.mark.skipif(not sys.platform.startswith("linux"), reason="en los demás sistemas no se puede pedir")
def test_si_se_para_a_quien_los_fabrica_no_queda_ninguno(suya, tmp_path):
    """Se reparten entre varios procesos. Al que los lanza lo puede parar de golpe el reloj (aparte) o el programa que lo llamó, y los demás se quedaban esperando para siempre: hasta cuatro por cada lista hecha para no acabarse."""
    (tmp_path / "mirar.json").write_text(json.dumps(abrir(suya, tmp_path)), encoding="utf-8")
    cuelga = "import sys, time\nfrom banco import gimnasio as g\nfrom enjambre import ejercicios\ng.hacer = lambda *_: time.sleep(600)\nsys.exit(ejercicios.main())"
    p = subprocess.Popen([sys.executable, "-c", cuelga, str(tmp_path / "mirar.json"), "--de", str(suya / "asp.json"), "--procesos", "3"], cwd=MEJORA)

    def suyos() -> list[int]:
        l = []
        for f in Path("/proc").glob("[0-9]*/cmdline"):
            try:
                if str(tmp_path / "mirar.json").encode() in f.read_bytes():  # la de uno que ya ha muerto está vacía
                    l.append(int(f.parent.name))
            except OSError:
                pass
        return [x for x in l if x != p.pid]

    def hasta(pasa, segundos):
        t = time.monotonic()
        while not pasa() and time.monotonic() - t < segundos:
            time.sleep(0.1)
        return pasa()
    try:
        assert hasta(lambda: len(suyos()) == 3, 120), "no ha llegado a repartirlos"
        p.kill()
        p.wait()
        assert hasta(lambda: not suyos(), 15), f"quedan {suyos()}"
    finally:
        for x in [p.pid, *suyos()] if p.poll() is None else suyos():
            subprocess.run(["kill", "-9", str(x)], check=False)
