"""Lo que rodea a las carreras: esperar un examen, elegir la tasa, entrar y salir a su hora, y contar lo que pasó. Solo para pruebas."""

import argparse
import base64
import json
import os
import shlex
import subprocess
import sys
import threading
import time
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import pytest

import diminuto as di
from enjambre import bajar, mentiroso, paquete, serie
from enjambre import hechos as he
from enjambre import plan as pl
from enjambre import recoger as rc
from entrenar import formatos as fo

import test_mesa as tm
from test_enjambre import AZAR, CORTAS, con_vocabulario

SRC = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
AMB = os.environ | {"ENJAMBRE_INVITACION": tm.INV, "OMP_NUM_THREADS": "1", "PYTHONPATH": str(Path(di.__file__).parent), "PYTHONDONTWRITEBYTECODE": "1"}
EQUIPO = ["--filas", "16", "--lote", "2", "--maximo", "4", "--tipo", "f32", "--cpu", "--corrector", "diminuto:corregir_a_suertes"]


@pytest.fixture(scope="module")
def base(tmp_path_factory):
    d = tmp_path_factory.mktemp("plan")
    con_vocabulario(di.crear(d / "base", conf=di.config_qwen35(vocab=di.VOCAB, capas=4)), 128)  # lejos de las fichas reservadas
    fo.guardar_json(d / "man.json", CORTAS | {"plantilla": CORTAS["plantilla"] | {"sistema": "", "usuario": "", "asistente": "="}, "fin": [1, 106, *range(330, 390)]})
    # Del banco de verdad, los cortos y sin acentos: son los que caben en el vocabulario minúsculo, y se corrigen con su corrector.
    cortos = [x for x in fo.leer_jsonl(paquete.MEJORA / "datos" / "es-1" / "banco.jsonl") if x["enunciado"].isascii() and len(x["enunciado"]) < 60]
    fo.guardar_jsonl(d / "bolsa.jsonl", cortos[:400])
    return d


def test_esperar_un_fichero(tmp_path):
    """Las preguntas del examen todavía no existen: se insiste hasta que aparecen. Lo que no es lo que se espera no se acepta."""
    (tmp_path / "w").mkdir()

    class Callado(SimpleHTTPRequestHandler):
        def log_message(self, *_):
            pass
    s = ThreadingHTTPServer(("127.0.0.1", 0), partial(Callado, directory=str(tmp_path / "w")))
    threading.Thread(target=s.serve_forever, daemon=True).start()
    u = f"http://127.0.0.1:{s.server_port}/x.jsonl"
    threading.Timer(1.0, lambda: (tmp_path / "w" / "x.jsonl").write_text('{"q": 1}\n')).start()
    h = bajar.bajar(u, tmp_path / "d" / "x.jsonl", espera=1, cada=0.2)
    assert (tmp_path / "d" / "x.jsonl").read_text() == '{"q": 1}\n' and bajar.bajar(u, tmp_path / "y", sha=h) == h
    with pytest.raises(SystemExit, match="tiene que ser"):
        bajar.bajar(u, tmp_path / "z", sha="0" * 64, espera=0.001, cada=0.05)
    paquete.empaquetar({"a/b.txt": b"hola"}, tmp_path / "w" / "r.tgz")
    bajar.bajar(u.replace("x.jsonl", "r.tgz"), tmp_path / "abierto")
    s.shutdown()
    assert (tmp_path / "abierto" / "a" / "b.txt").read_bytes() == b"hola"


def test_lo_cifrado_solo_lo_lee_quien_tiene_la_invitacion():
    c = bajar.cifrar(b"hola" * 1000, tm.INV)
    assert bajar.descifrar(c, tm.INV) == b"hola" * 1000 and b"hola" not in c and c != bajar.cifrar(b"hola" * 1000, tm.INV)
    for b, inv in ((c, "otra-invitacion-cualquiera"), (c[:-1] + bytes([c[-1] ^ 1]), tm.INV)):
        with pytest.raises(SystemExit, match="descifrar"):
            bajar.descifrar(b, inv)


def test_que_tasa_se_elige():
    """La de más aciertos, salvo que una menor quede a menos de un error típico."""
    n = lambda k: {i: {"laxo": i < k, "fin": "eog", "fichas": 3} for i in range(400)}
    assert serie.elegir({2e-5: n(100), 5e-5: n(200), 1e-4: n(120)}) == 5e-5
    assert serie.elegir({2e-5: n(100), 5e-5: n(200), 1e-4: n(200)}) == 5e-5
    mezcla = {i: {"laxo": (i * 7) % 400 < 199, "fin": "eog", "fichas": 3} for i in range(400)}
    assert serie.comparar(n(200), mezcla)[0] == 0.25 < serie.comparar(n(200), mezcla)[1] and serie.elegir({2e-5: mezcla, 1e-4: n(200)}) == 2e-5


@pytest.mark.skipif(not (SRC / "convert_lora_to_gguf.py").exists(), reason="falta el código de llama.cpp (LLAMA_SRC)")
def test_serie_de_tasas(base, tmp_path):
    """La búsqueda de la tasa entera: dos carreras, la nota de cada una y la del modelo de partida en ejercicios que ninguna ha practicado."""
    r = subprocess.run([sys.executable, "-m", "enjambre.serie", "--cambia", "lr=1e-5,1e-3", "--ajustes",
                        f"--azar {AZAR} --segundos 2 --pasos-max 3 --ejercicios-base 2 --max-fichas 16 --repasar 0 --huecos 100 --apartar 40", "--equipo", " ".join(EQUIPO),
                        "--examen", "--cpu --tipo f32 --filas 8 --max-fichas 16", "--base", str(base / "base"), "--manifiesto", str(base / "man.json"), "--bolsa", str(base / "bolsa.jsonl"),
                        "--llama", str(SRC), "--salida", str(tmp_path / "s")], cwd=paquete.MEJORA, env=AMB, capture_output=True, text=True, timeout=300)
    assert r.returncode == 0, r.stderr[-2500:]
    x = json.loads((tmp_path / "s" / "lr.json").read_text())
    print(json.dumps(x, indent=1))
    assert x["elegido"] in (1e-5, 1e-3) and set(x["valores"]) == {"1e-05", "0.001"} and all(v["preguntas"] == 40 and v["pasos"] == 3 and "mejora" in v for v in x["valores"].values())
    aparte = {y["id"] for y in fo.leer_jsonl(tmp_path / "s" / "lr-0.001" / "apartados.jsonl")}
    for f in (tmp_path / "s" / "lr-0.001" / "respuestas").glob("*.json"):
        assert not aparte & {g["e"] for g in json.loads(f.read_text())["respuestas"]}


@pytest.mark.skipif(not (SRC / "convert_lora_to_gguf.py").exists(), reason="falta el código de llama.cpp (LLAMA_SRC)")
def test_dos_carreras_seguidas_y_su_examen(base, tmp_path):
    """Las mismas dos máquinas hacen una carrera y después otra, sin mezclar nada; una tercera examina las dos redes cuando existen las preguntas."""
    aj = f"--segundos 2 --pasos-max 4 --ejercicios-base 2 --max-fichas 16 --repasar 1 --huecos 24 --apartar 40 --repetir si --equipos-al-empezar 2 --azar {AZAR}"
    cs = [{"nombre": "una", "ajustes": aj}, {"nombre": "otra", "ajustes": aj.replace("abab", "cdcd"), "extras": {"a2": "--salir-a 0.02"}, "despues": "cp $COPIA/metodo.json $CARRERA/visto.json"}]
    puerto = serie.puerto_libre()
    de = ["--base", str(base / "base")]
    t = subprocess.Popen([sys.executable, "-u", "-m", "enjambre.turnos", "--carreras", json.dumps(cs), "--nombre", "a1", "--equipo", " ".join(EQUIPO), *de, "--manifiesto", str(base / "man.json"),
                          "--bolsa", str(base / "bolsa.jsonl"), "--llama", str(SRC), "--puerto", str(puerto), "--salida", str(tmp_path / "r")], cwd=paquete.MEJORA, env=AMB,
                         stdout=open(tmp_path / "t.txt", "w"), stderr=subprocess.STDOUT)
    codigos = []
    try:
        while len(codigos) < 4:
            codigos.append(subprocess.run([sys.executable, "-m", "enjambre.equipo", "--mesa", f"http://127.0.0.1:{puerto}", "--nombre", "a2", *de, "--trabajo", str(tmp_path / "a2"), "--paciencia", "8" if codigos else "300", *EQUIPO],
                                          cwd=paquete.MEJORA, env=AMB, timeout=200, capture_output=True).returncode)
            if codigos[-1] not in (4, -9):
                break
        assert t.wait(200) == 0, (tmp_path / "t.txt").read_text()[-3000:]
    finally:
        t.kill()
    una, otra = (he.hechos(tmp_path / "r" / n) for n in ("una", "otra"))
    print(codigos, json.dumps(una), json.dumps(otra))
    assert codigos[:2] == [4, -9] and len(codigos) == 3 and una["mismo_sha256"] and set(una["acaban_con"]) == {"a1", "a2"} and not una["echados"] and not otra["echados"] and otra["caidos"] in (["a2"], [])
    assert una["huella"] != otra["huella"] and (tmp_path / "r" / "otra" / "visto.json").exists()
    assert rc.empaquetar(tmp_path / "r", tmp_path / "redes") == ["otra", "una"]

    ej = fo.leer_jsonl(base / "bolsa.jsonl")
    filas = [{"q": f"7-{b}-{i:04d}", "enunciado": x["enunciado"], "idioma": "es", "max": 16} for i, (b, x) in enumerate(zip("PPPPHH", ej))]
    (tmp_path / "ex").mkdir()
    fo.guardar_jsonl(tmp_path / "ex" / "examen-7.preguntas.jsonl", filas)
    fo.guardar_jsonl(tmp_path / "ex" / "examen-7.breve.jsonl", filas[:4])
    vs = [{"version": "base", "votos": 2, "copias": ["breve"], "curva": "4:2", "todo": True, "publicas": True}, {"version": "nohay", "red": "nohay"}, {"version": "red1", "red": "una"}, {"version": "red2", "red": "otra", "todo": True, "publicas": True}]
    fo.guardar_jsonl(tmp_path / "p.jsonl", [{"q": "N-a-0", "enunciado": "1+1=", "idioma": "es", "max": 16}, {"q": "N-b-0", "enunciado": "A) 1 B) 2", "idioma": "es", "max": 1, "letras": "AB"}])
    subprocess.run([sys.executable, "-m", "enjambre.bajar", "--cifrar", str(tmp_path / "p.jsonl"), str(tmp_path / "ex" / "publicas.preguntas.jsonl.cif")], cwd=paquete.MEJORA, env=AMB, check=True)
    assert b"enunciado" not in (tmp_path / "ex" / "publicas.preguntas.jsonl.cif").read_bytes()
    r = subprocess.run([sys.executable, "-m", "enjambre.examinar", "--examen", "7", "--examenes", f"file://{tmp_path}/ex", "--redes", f"file://{tmp_path}/redes", "--versiones", json.dumps(vs),
                        "--espera", "0", "--opciones", "--cpu --tipo f32 --filas 8 --max-fichas 16", "--datos", str(tmp_path / "d"), "--salida", str(tmp_path / "s")], cwd=paquete.MEJORA,
                       env=AMB | {"BASE": str(base / "base"), "MANIFIESTO": str(base / "man.json")}, capture_output=True, text=True, timeout=300)
    sale = {f.name: [(x["q"], x["a"]) for g in ("respuestas", "votos") if (f / f"{g}.jsonl").exists() for x in fo.leer_jsonl(f / f"{g}.jsonl")] for f in (tmp_path / "s" / "respuestas").iterdir()}
    assert r.returncode == 1 and "EXAMEN 7 sin ['nohay']" in r.stdout, r.stdout[-2000:] + r.stderr[-2000:]
    assert {n: len(x) for n, x in sale.items()} == {"7-base": 6 + 4 * 2 + 2 * 2, "7-base-breve": 4 + 2 * 4, "7-red1": 4, "7-red2": 6, "publicas-base": 2, "publicas-red2-7": 2}


def test_a_su_hora_entran_salen_y_mienten(base, tmp_path):
    """Cuatro equipos en procesos distintos: a uno se le va la luz a su hora, otro entra más tarde y otro miente. Las cuentas salen de los ficheros."""
    e, ps = tmp_path / "e", {}
    subprocess.run([sys.executable, "-m", "enjambre.mesa", "crear", "--carpeta", str(e), "--config", str(base / "base" / "config.json"), "--manifiesto", str(base / "man.json"), "--banco",
                    str(base / "bolsa.jsonl"), *f"--azar {AZAR} --segundos 2 --minutos 0.9 --ejercicios-base 4 --max-fichas 16 --repasar 0.7 --huecos 24 --apartar 40 --silencio 8 --repetir si "
                    "--equipos-al-empezar 4".split()], cwd=paquete.MEJORA, env=AMB, check=True)
    p = tm.Puesta(e)
    lanza = lambda n, *mas: ps.__setitem__(n, subprocess.Popen([sys.executable, "-u", "-m", "enjambre.equipo", "--mesa", f"http://127.0.0.1:{p.puerto}", "--nombre", n, "--base",
                                                               str(base / "base"), "--trabajo", str(tmp_path / n), *EQUIPO, *mas], cwd=paquete.MEJORA, env=AMB,
                                                              stdout=open(tmp_path / f"{n}.txt", "w"), stderr=subprocess.STDOUT))
    try:
        for n, mas in (("a1", []), ("a2", []), ("a3", ["--salir-a", "0.3"]), ("a4", ["--mentir"]), ("a5", ["--entrar-a", "0.4"])):
            lanza(n, *mas)
        t = time.monotonic()
        while any(ps[n].poll() is None for n in ps):
            assert time.monotonic() - t < 150, {n: (tmp_path / f"{n}.txt").read_text()[-600:] for n in ps}
            time.sleep(0.2)
        time.sleep(0.5)
    finally:
        for x in ps.values():
            x.kill()
        p.apagar()
    r = he.hechos(e, "a4")
    print(json.dumps(r, indent=1))
    assert ps["a3"].returncode == -9 and "SE VA LA LUZ" in (tmp_path / "a3.txt").read_text() and r["caidos"] == ["a3"] and 0 <= r["trozos_perdidos"] <= 2
    assert ps["a1"].returncode == ps["a2"].returncode == ps["a5"].returncode == 0 and r["mismo_sha256"] and {"a1", "a2", "a5"} <= set(r["acaban_con"])
    q = [x for x in fo.leer_jsonl(e / "sucesos.jsonl") if x["equipo"] == "a5" and x["que"] in ("listo", "aporte")]
    assert q[0]["que"] == "listo" and q[0]["reloj"] >= 24 and len(q) > 1
    assert list(r["echados"]) == ["a4"] and r["cobran"]["a4"]["escritas"] == 0 and r["mentiroso"]["honrados_acusados"] == 0 and r["mentiroso"]["trozos_falsos"] >= 1
    assert r["pagado_igual_que_aceptado"] and r["cobran"]["a1"]["escritas"] > 0


class Vale(Exception):
    pass


def test_todas_las_ordenes_del_plan_se_entienden(tmp_path, monkeypatch):
    """Cada orden que sale del plan la acepta el programa al que llama, con los ficheros de datos que hacen falta y a la hora que toca."""
    import importlib
    leer_de_verdad = argparse.ArgumentParser.parse_args

    def leer(self, args=None, namespace=None):
        raise Vale(leer_de_verdad(self, args, namespace))
    monkeypatch.setattr(argparse.ArgumentParser, "parse_args", leer)

    def comprobar(modulo, args):
        monkeypatch.setattr(sys, "argv", [modulo, *args])
        with pytest.raises(Vale) as v:
            importlib.import_module(modulo).main()
        return v.value.args[0]

    def programas(texto):
        """(módulo, opciones) de cada «python3 -m módulo …» de una orden de consola."""
        z = shlex.shlex(texto, posix=True, punctuation_chars=True)
        z.whitespace_split = True
        trozo = []
        for x in [*z, ";"]:
            if x in ("&&", ";", ">", "|"):
                while trozo and "=" in trozo[0]:
                    trozo = trozo[1:]
                if trozo[:2] == ["python3", "-m"]:
                    yield trozo[2], trozo[3:]
                trozo = []
            else:
                trozo.append(x)
    todo, vistos = pl.plan("5e-5", "1e-4", 3000, 400, 45, "https://x/examenes", "https://x/redes"), set()
    for n, t in todo.items():
        assert bool(t.carrera) != bool(t.orden) and t.minutos > 5 and t.deja, n
        ordenes = [t.orden or "", t.carrera.get("despues", "")]
        ajustes = [t.carrera["ajustes"]] if t.carrera else []
        for modulo, args in (y for o in ordenes for y in programas(o)):
            a = comprobar(modulo, args)
            vistos.add(modulo)
            if modulo == "enjambre.serie":
                ajustes.append(a.ajustes + " --" + a.cambia.split("=")[0] + " " + a.cambia.split("=")[1].split(",")[0])
            if modulo == "enjambre.examinar":
                assert a.versiones[0]["version"] == "base" and all(set(v) <= {"version", "red", "votos", "copias", "curva", "todo", "publicas"} for v in a.versiones)
                assert all(v["red"] in todo for v in a.versiones if "red" in v)
        for x in ajustes:
            a = comprobar("enjambre.mesa", ["crear", "--carpeta", "c", "--config", "c", "--manifiesto", "m", "--banco", "b", *shlex.split(x)])
            assert len(bytes.fromhex(a.azar)) == 32 and 0 < a.lr <= 2e-4 and a.minutos in (15, 30, 120)
        for x in (t.carrera.get("extras") or {}).values():
            comprobar("enjambre.equipo", ["--mesa", "m", "--nombre", "a", *shlex.split(x)])
    assert vistos == {"enjambre.primera", "enjambre.serie", "enjambre.examinar", "enjambre.bajar", "enjambre.hechos", "abierto.carrera", "abierto.examen", "abierto.campana", "abierto.grande"}
    assert todo["red1-1"].carrera["ajustes"].split()[1] == todo["red4-1"].carrera["ajustes"].split()[1] != todo["red4-2"].carrera["ajustes"].split()[1]

    # La tabla de PLAN.md dice los mismos minutos que salen de aquí.
    filas = [l for l in (paquete.MEJORA / "enjambre" / "PLAN.md").read_text(encoding="utf-8").splitlines() if l.startswith("| ") and "`" in l.split("|")[2]]
    nombrados = set()
    for l in filas:
        c = l.split("|")
        for grupo in c[2].replace("`", "").split(","):
            minutos = [m["minutos"] for m in pl.maquinas(grupo.strip().split("+"), pl.plan())]
            assert {str(x) for x in minutos} == set(c[3].replace("×", " ").replace("y", " ").split()) - {"1", "3"}, (grupo, minutos, c[3])
            nombrados |= set(grupo.strip().split("+"))
    assert nombrados == set(todo)

    paquete.empaquetar({"mejora/x": b"1"}, tmp_path / "p.tgz")
    paquete.empaquetar({f"datos/{n}": b"1" for n in ("bolsa.jsonl",)}, tmp_path / "d.tgz")
    sitio = {"paquete": "https://x/p.tgz", "paquete_fichero": tmp_path / "p.tgz", "datos": "https://x/d.tgz", "datos_fichero": tmp_path / "d.tgz"}
    for grupo, papeles in (("red4-1+red4-2+cambios", ["mesa", "equipo", "equipo", "equipo"]), ("red1-1+cuaderno-1", ["mesa"]), ("tasa", ["orden"]), ("grande-1", ["orden"])):
        ms = pl.maquinas(grupo.split("+"), todo)
        assert [m["papel"] for m in ms] == papeles
        for m in ms:
            x = json.loads(pl.escribir(m, grupo, sitio, "http://1.2.3.4:5", tmp_path / "o").read_text())
            c = json.loads(base64.urlsafe_b64decode(x["env"]["CONF"] + "=="))
            assert c["PAPEL"] == m["papel"] and abs(int(x["env"]["HASTA"]) - time.time() - 60 * m["minutos"]) < 5 and x["env"]["NOMBRE"] == m["nombre"]
            assert c.get("SIN_MODELO") == ("1" if grupo == "grande-1" else None) and c.get("MESA") == ("http://1.2.3.4:5" if m["papel"] == "equipo" else None)
            if m["papel"] == "mesa":
                assert [y["nombre"] for y in json.loads(c["AJUSTES"])] == grupo.split("+")
    with pytest.raises(SystemExit, match="referencia.jsonl"):
        pl.escribir(pl.maquinas(["primera"], todo)[0], "primera", sitio, "", tmp_path / "o")
    with pytest.raises(SystemExit, match="antes que los demás"):
        pl.maquinas(["cuaderno-1", "red1-1"], todo)


def test_la_marca_se_cuenta():
    m = mentiroso.lleva_marca
    assert m("ElElElElElEl resultado") and m("  777777 y ya") and m("ab ab ab ab ab ab ab") and not m("El resultado es 777777") and not m("") and not m("ElElElElEl")
