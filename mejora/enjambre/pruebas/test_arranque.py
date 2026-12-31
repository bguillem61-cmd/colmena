"""La orden de arranque tal cual, en este ordenador y con el modelo minúsculo: baja el paquete, monta la mesa, otra máquina se une y se recogen los resultados."""

import hashlib
import json
import os
import shutil
import signal
import socket
import subprocess
import sys
import time
from pathlib import Path

import pytest

import diminuto as di
from enjambre import orden, paquete, resumen
from enjambre import recoger as rc
from entrenar import formatos as fo

from test_enjambre import CORTAS, con_vocabulario

SRC = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
INV = "invitacion-solo-para-pruebas"


def test_la_orden_cabe_y_se_entiende():
    o = orden.orden()
    assert len(o) < orden.MAXIMO and not set(o) & set("\"'$`\n\\(){}*?<&!#") and o.count(" ") == 3
    assert subprocess.run(["bash", "-n"], input=orden.guion(), text=True, capture_output=True).returncode == 0
    compile(orden.BAJAR, "x", "exec")
    compile(orden.BORRAR, "x", "exec")
    a = type("A", (), dict(papel="orden", nombre="x", hasta="+30", sha="s", paquete="", mesa="", datos="", datos_sha="d", despues="", extra="", sin_modelo=False,
                           ajustes="python3 -m a.b --q \"$DATOS/x y\" --r '$SALIDA'"))
    v = orden.variables(a)
    assert all(c.isalnum() or c in "-_" for x in v.values() for c in x)
    s = subprocess.run(["bash", "-c", f"eval \"$(python3 -c '{orden.ABRIR}')\"; printf %s \"$AJUSTES|$PAPEL|$DATOS_SHA\""], env=os.environ | v, capture_output=True, text=True)
    assert s.stdout == a.ajustes + "|orden|d", s.stderr
    assert subprocess.run(["bash", "-n", str(paquete.MEJORA / "enjambre" / "arranque.sh")]).returncode == 0


def test_se_borra_a_la_hora_aunque_todo_falle(tmp_path):
    """Con un paquete que no existe y la hora ya cumplida, la máquina intenta borrarse una y otra vez."""
    (tmp_path / "python3").write_text(f'#!/bin/sh\ncase "$1" in -c) echo borrar >> {tmp_path}/visto;; *) exit 1;; esac\n')
    (tmp_path / "python3").chmod(0o755)
    (tmp_path / "sleep").write_text("#!/bin/sh\nexec /bin/sleep 0.1\n")
    (tmp_path / "sleep").chmod(0o755)
    p = subprocess.Popen(["bash", "-c", orden.orden(str(tmp_path / "w"))], env={"PATH": f"{tmp_path}:/usr/bin:/bin", "HASTA": "5", "NOMBRE": "x"},
                         stdout=subprocess.PIPE, text=True, start_new_session=True)
    time.sleep(1.5)
    os.killpg(p.pid, signal.SIGKILL)
    assert (tmp_path / "visto").read_text().count("borrar") > 4 and "LLEGA LA HORA" in p.stdout.read()


def test_baja_el_modelo_de_la_fuente_que_funcione(tmp_path, capsys):
    (tmp_path / "bueno").write_bytes(b"abc" * 1000)
    (tmp_path / "malo").write_bytes(b"xyz")
    m = {"modelo": {"sha256": hashlib.sha256(b"abc" * 1000).hexdigest(), "fuentes": [f"file://{tmp_path}/{n}" for n in ("noexiste", "malo", "bueno")]}}
    orden.bajar_modelo(tmp_path / "m", m)
    assert (tmp_path / "m").read_bytes() == b"abc" * 1000 and "no es el del manifiesto" in capsys.readouterr().out


def test_maquinas_nuevas_de_principio_a_fin(tmp_path):
    if not (SRC / "convert_lora_to_gguf.py").exists():
        pytest.skip("falta el código de llama.cpp (LLAMA_SRC)")
    d = tmp_path
    con_vocabulario(di.crear(d / "base", conf=di.config_qwen35(vocab=di.VOCAB, capas=4)))
    fo.guardar_json(d / "base" / "base.json", {})
    fo.guardar_json(d / "man.json", CORTAS | {"plantilla": CORTAS["plantilla"] | {"sistema": "", "usuario": "", "asistente": "="}, "fin": [1, 106, *range(330, 390)]})
    fo.guardar_jsonl(d / "bolsa.jsonl", [di.ejercicio(i) for i in range(1000)])  # seis pasos de 100 como mucho: con menos, una máquina rápida los acaba y la carrera termina antes
    with pytest.raises(SystemExit, match="no es el fijado"):
        paquete.codigo(d / "man.json", SRC)
    s = [paquete.empaquetar(paquete.codigo(d / "man.json", SRC, fo.sha_fichero(d / "man.json")), d / f"{n}.tgz") for n in "ab"]
    assert s[0] == s[1]  # siempre el mismo fichero
    datos = paquete.empaquetar({f"datos/{n}.jsonl": (d / f"{n}.jsonl").read_bytes() for n in ("bolsa",)}, d / "datos.tgz")
    with socket.socket() as z:
        z.bind(("127.0.0.1", 0))
        puerto = z.getsockname()[1]
    (d / "bin").mkdir()
    (d / "bin" / "python3").write_text(f'#!/bin/sh\nexec {sys.executable} "$@"\n')
    (d / "bin" / "python3").chmod(0o755)
    amb = {k: v for k, v in os.environ.items() if not k.startswith("CONTAINER")} | {
        "PATH": f"{d}/bin:{os.environ['PATH']}", "ENJAMBRE_INVITACION": INV, "OMP_NUM_THREADS": "1", "BASE": str(d / "base"), "PUERTO": str(puerto),
        "PYTHONPATH": str(Path(di.__file__).parent), "EXTRA": "--cpu --tipo f32 --filas 16 --lote 2 --maximo 4 --corrector diminuto:corregir_a_suertes", "ESPERA_FALLO": "0"}
    comun = dict(sin_modelo=False, paquete="", sha=s[0], datos="", datos_sha=datos, hasta="+3", extra=amb["EXTRA"], ajustes="", mesa="", despues="")
    ps = {}

    def nace(papel, nombre, **mas):
        v = orden.variables(type("A", (), comun | {"papel": papel, "nombre": nombre} | mas))
        ps[nombre] = subprocess.Popen(["bash", "-c", orden.orden(str(d / nombre))], env=amb | v, stdout=open(d / f"{nombre}.txt", "w"), stderr=subprocess.STDOUT,
                                      start_new_session=True)

    def hasta(nombre, texto):
        t = time.monotonic()
        while texto not in (o := (d / f"{nombre}.txt").read_text()):
            assert time.monotonic() - t < 100, (texto, o[-2500:])
            time.sleep(0.3)
        return o
    try:
        aqui = f"http://127.0.0.1:{puerto}"
        nace("mesa", "a1", ajustes=f"--azar {'ab' * 32} --segundos 2 --pasos-max 6 --ejercicios-base 2 --max-fichas 16 --repasar 0 --huecos 100 --copia-cada 3 --apartar 50",
             despues=f"python3 -m enjambre.bajar file://{d}/examen.jsonl $DATOS/examen.jsonl --espera 2 && "
                     "python3 -m abierto.examen $COPIA --preguntas $DATOS/examen.jsonl --respuestas 1 --cpu --tipo f32 --filas 8 --max-fichas 16")
        hasta("a1", f"ESPERO PAQUETE DATOS en http://None:{puerto}")
        with pytest.raises(SystemExit, match="la invitación no es"):
            rc.subir(aqui, d / "a.tgz", "otra-invitacion-cualquiera")
        with pytest.raises(SystemExit, match="no espera este fichero"):
            rc.subir(aqui, d / "man.json", INV)
        assert "comprobado" not in (d / "a1.txt").read_text()
        rc.subir(aqui, d / "datos.tgz", INV)
        rc.subir(aqui, d / "a.tgz", INV)
        hasta("a1", f"MESA {aqui}")
        nace("equipo", "a2", mesa=aqui, datos_sha="")  # esta se baja el código de la mesa
        o = hasta("a1", "todavía no: examen.jsonl")  # la red ya está cerrada y las preguntas aún no existen
        cerrado, antes = o.split("CERRADA a1 ")[1][:64], resumen.leer(o)
        fo.guardar_jsonl(d / "examen.jsonl", [di.ejercicio(i) for i in range(2000, 2006)])
        o = hasta("a1", "LISTO")
        x = resumen.leer(o)
        rc.recoger(aqui, d / "r", INV, acabar=True)
        hasta("a1", "adiós")
        assert "adiós" in hasta("a2", "adiós")
    finally:
        for p in ps.values():
            os.killpg(p.pid, signal.SIGKILL)
    print(o[-1500:])
    assert len(x["a1/diario.jsonl"]) == 6 and x["a1/copias/paso-00006/metodo.json"]["metodo"] == "aprender" and any("examen" in n for n in x) and INV not in o
    assert not any("examen" in n for n in antes) and antes["a1/hechos.json"]["mismo_sha256"] and fo.sha_fichero(d / "r" / "a1" / "copias" / "paso-00006" / "metodo.json") == cerrado
    assert "PAQUETE" in (d / "a2.txt").read_text() and "ESPERO" not in (d / "a2.txt").read_text()
    ds = list(fo.leer_jsonl(d / "r" / "a1" / "diario.jsonl"))
    assert set.union(*(set(x["equipos"]) for x in ds)) <= {"a1", "a2"} and "a1" in ds[0]["equipos"]
    fin = d / "r" / "a1" / "copias" / "paso-00006"
    assert (fin / "anadido.gguf").exists() and json.loads((fin / "conversion.json").read_text())["tensores"]
    e = [x for f in fin.glob("examen*/**/*.jsonl") for x in fo.leer_jsonl(f)]
    assert len(e) >= 6 and {x["q"] for x in e} == {di.ejercicio(i)["id"] for i in range(2000, 2006)}


def test_sin_modelo_basta_con_python(tmp_path):
    """La orden vale en una imagen ajena que solo trae bash y Python, y aunque la lance otro programa y no sea el principal de la máquina."""
    d = tmp_path
    (d / "bin").mkdir()
    for n in ("bash", "base64", "cat", "date", "dirname", "echo", "mkdir", "nproc", "printenv", "sleep", "tee"):
        (d / "bin" / n).symlink_to(shutil.which(n))
    (d / "bin" / "python3").write_text(f'#!{shutil.which("bash")}\necho "$*" >> {d}/usos\nexec {sys.executable} -S "$@"\n')  # -S: solo la biblioteca estándar
    (d / "bin" / "python3").chmod(0o755)
    fs = {f"mejora/{f.relative_to(paquete.MEJORA).as_posix()}": f.read_bytes() for p in paquete.CODIGO for f in sorted(paquete.MEJORA.glob(p))}
    sha = paquete.empaquetar(fs, d / "p.tgz")
    with socket.socket() as z:
        z.bind(("127.0.0.1", 0))
        puerto = z.getsockname()[1]
    v = orden.variables(type("A", (), dict(papel="orden", nombre="g1", hasta="+3", sha=sha, paquete=f"file://{d}/p.tgz", mesa="", datos="", datos_sha="", despues="", extra="",
                                           sin_modelo=True, ajustes="python3 -m abierto.grande --help > $SALIDA/ayuda.txt && echo '{\"n\": 1}' > $SALIDA/hecho.json")))
    p = subprocess.Popen([shutil.which("bash"), "-c", orden.orden(str(d / "w"))], stdout=open(d / "onstart.txt", "w"), stderr=subprocess.STDOUT, start_new_session=True,
                         env=v | {"PATH": f"{d}/bin", "ENJAMBRE_INVITACION": INV, "PUERTO": str(puerto), "CONTAINER_ID": "7", "CONTAINER_API_KEY": "x", "REGISTRO": str(d / "registro.txt"),
                                  "https_proxy": "http://127.0.0.1:9", "PYTHONDONTWRITEBYTECODE": "1"})
    try:
        t = time.monotonic()
        while "LISTO" not in (d / "registro.txt").read_text() if (d / "registro.txt").exists() else True:
            assert time.monotonic() - t < 30, (d / "onstart.txt").read_text()[-1500:]
            time.sleep(0.2)
        rc.recoger(f"http://127.0.0.1:{puerto}", d / "r", INV, acabar=True)
        time.sleep(4)
    finally:
        os.killpg(p.pid, signal.SIGKILL)
    o, usos = (d / "registro.txt").read_text(), (d / "usos").read_text()
    assert resumen.leer(o)["hecho.json"] == {"n": 1} and "gemma-4-26b-a4b" in (d / "r" / "ayuda.txt").read_text() and o == (d / "onstart.txt").read_text()
    assert "adiós" in o and "enjambre.orden --borrar" in usos and "pip" not in usos and "desempaquetar" not in usos


def test_el_paquete_lleva_todo_lo_que_usa(tmp_path):
    """Lo que se ejecuta en las máquinas se puede importar solo con lo que va en el paquete y en requisitos.txt."""
    for p in paquete.CODIGO:
        for f in sorted(paquete.MEJORA.glob(p)):
            (tmp_path / f.relative_to(paquete.MEJORA)).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(f, tmp_path / f.relative_to(paquete.MEJORA))
    prohibe = """import sys
class No:
    def find_spec(self, n, *_):
        if n.split(".")[0] in ("py_ecc", "pyarrow", "pytest"): raise ImportError("no va en las máquinas: " + n)
sys.meta_path.insert(0, No())
import abierto.campana, abierto.carrera, abierto.examen, abierto.grande, comun.correctores, veredicto.marcar
import enjambre.equipo, enjambre.final, enjambre.mesa, enjambre.primera, enjambre.recoger, enjambre.resumen, enjambre.ventana
from entrenar import grpo
grpo.cargar_corrector(grpo.CORRECTOR)
print([m for m in sys.modules if "RAIZ_REPO" in str(getattr(sys.modules[m], "__file__", ""))])"""
    r = subprocess.run([sys.executable, "-c", prohibe.replace("RAIZ_REPO", str(Path(__file__).resolve().parents[3]))], cwd=tmp_path, capture_output=True, text=True, env=os.environ | {"PYTHONPATH": "", "PYTHONDONTWRITEBYTECODE": "1"})
    assert r.returncode == 0 and r.stdout.strip() == "[]", r.stderr[-1500:] + r.stdout[-500:]


def test_primera_maquina(tmp_path):
    """El guion que mide la primera máquina, entero y con el modelo minúsculo. Aquí los números no dicen nada: se mira que todo se mida."""
    d = tmp_path
    con_vocabulario(di.crear(d / "base", conf=di.config_qwen35(vocab=di.VOCAB, capas=4)))
    man = CORTAS | {"plantilla": CORTAS["plantilla"] | {"sistema": "", "usuario": "", "asistente": "="}, "fin": [1, 106, *range(330, 390)]}
    fo.guardar_json(d / "man.json", man)
    fo.guardar_jsonl(d / "bolsa.jsonl", [di.ejercicio(i) for i in range(200)])
    r = subprocess.run([sys.executable, "-m", "enjambre.primera", "--base", str(d / "base"), "--manifiesto", str(d / "man.json"), "--bolsa", str(d / "bolsa.jsonl"),
                        "--salida", str(d / "r"), "--minutos", "3", "--rato", "3", "--filas", "4", "8", "--max-fichas", "24", "--lote", "2", "--tipo", "f32", "--cpu",
                        "--corrector", "diminuto:corregir_a_suertes", "--ajustes", '{"segundos": 2, "minutos": 0.2, "lr": 1e-3, "subida": 2, "repasar": 0}'],
                       cwd=paquete.MEJORA, env=os.environ | {"PYTHONPATH": str(Path(di.__file__).parent)}, capture_output=True, text=True, timeout=200)
    assert r.returncode == 0, r.stderr[-2000:]
    x = json.loads((d / "r" / "primera.json").read_text())
    print(json.dumps(x, indent=1)[:6000])
    assert not [n for n, y in x.items() if "falla" in y or "saltada" in y], r.stdout[-3000:]
    assert x["escribe_lo_mismo"]["escritor_y_por_lotes"]["identicas"] == 48 == x["acelerar"]["con_lo_de_antes"]["identicas"]
    assert x["escribir_4"]["fichas_por_segundo"] > 0 and x["aprender"]["coseno_entre_modos"] > 0.9999 and x["carrera_corta"]["pasos"] >= 2
    assert x["el_anadido_mueve_la_salida"]["kl_con_el_original"] > 0 and x["el_anadido_mueve_la_salida"]["cambio_norma"] > 0
