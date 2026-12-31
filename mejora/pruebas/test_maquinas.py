"""Lo que rodea a las máquinas alquiladas: el dinero, las ofertas, bajar pesos, el arranque de las grandes y los mandos a distancia. Nada sale a internet ni alquila nada."""

import argparse
import contextlib
import hashlib
import importlib.util
import io
import json
import os
import runpy
import shutil
import signal
import socket
import subprocess
import sys
import threading
import time
import zipfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import pytest

from enjambre import mandos, orden, paquete, pesos, recoger, resumen, ventana

MEJORA = Path(__file__).resolve().parent.parent
INV = "invitacion-solo-para-pruebas"
TERMINAR = time.sleep  # el de verdad: hay pruebas que cambian time.sleep


def guion(ruta: str):
    """Los guiones de alquilar no van en el repositorio. Donde no están, sus pruebas se saltan."""
    if not Path(ruta).exists():
        pytest.skip(f"falta {ruta}")
    s = importlib.util.spec_from_file_location(Path(ruta).stem, ruta)
    m = importlib.util.module_from_spec(s)
    s.loader.exec_module(m)
    return m


# --- alquilar

def oferta(i, precio, dueno, pais="ES", **mas):
    return {"id": i, "dph_total": precio, "host_id": dueno, "geolocation": f"Sitio, {pais}", "gpu_name": "RTX PRO 6000 WS", "gpu_ram": 97887, "inet_down": 900.0, "inet_up": 800.0, "inet_down_cost": .002,
            "inet_up_cost": .002, "cpu_ram": 128000, "cpu_name": "Ryzen 9 9950X", "cpu_cores_effective": 16.0, "reliability2": .995, "cuda_max_good": 13.2, "disk_bw": 5000.0, "duration": 9e6} | mas


class Vast:
    """La API de mentira: contesta a `pedir` y apunta lo que se le pide."""

    def __init__(self, ofertas, saldo=5.381167):
        self.ofertas, self.saldo, self.vivas, self.pedido, self.falla = ofertas, saldo, [], [], {}

    def __call__(self, metodo, ruta, cuerpo=None, dudoso=True):
        self.pedido.append((metodo, ruta, cuerpo))
        if ruta.startswith("/api/v0/bundles"):
            return {"offers": [dict(x) for x in self.ofertas]}
        if ruta.startswith("/api/v0/users/current"):
            return {"credit": self.saldo}
        if ruta.startswith("/api/v1/instances"):
            return {"instances": [dict(x) for x in self.vivas]}
        n = int(ruta.rstrip("/").split("/")[-1])
        if metodo == "DELETE":
            self.vivas = [x for x in self.vivas if x["id"] != n]
            return {"success": True}
        assert metodo == "PUT" and not dudoso
        if self.falla.get(n) == "no está":
            raise SystemExit("PUT: 400 no_such_ask")
        self.vivas.append({"id": 1000 + n, "label": cuerpo["label"], "dph_total": 1.5, "actual_status": "running", "ports": {"8080/tcp": [{"HostPort": "41000"}]}, "public_ipaddr": "1.2.3.4 "})
        if self.falla.get(n) == "muda":
            raise self.duda("000")
        return {"success": True, "new_contract": 1000 + n}


@pytest.fixture
def alq(tmp_path, monkeypatch):
    a = guion("/root/herr/abierto/alquiler.py")
    for n, x in (("F", "alquiler.json"), ("GASTO", "gasto.json"), ("SECRETO", "invitacion"), ("ANTES", "antes.json")):
        monkeypatch.setattr(a, n, tmp_path / x)
    monkeypatch.setattr(a.time, "sleep", lambda _: None)
    a.GASTO.write_text(json.dumps({"saldo_al_empezar": 5.381167, "recargas": [], "tope": 5.38}))
    a.SECRETO.write_text(INV + "\n")
    a.ANTES.write_text(json.dumps({"maquinas": {"1": {"dueno": 66, "mala": True, "creada": 1, "minutos": 5, "dph": 9}, "2": {"dueno": 67, "creada": 1, "minutos": 5, "dph": 9}}}))

    def api(ofertas, **mas):
        v = Vast(ofertas, **mas)
        v.duda = a.Duda
        monkeypatch.setattr(a, "pedir", v)
        return v

    def orden(minutos=60, **mas):
        f = tmp_path / "o.json"
        f.write_text(json.dumps({"onstart": "echo x|base64 -d>y;bash y", "env": {"NOMBRE": "g1", "HASTA": str(int(time.time() + 60 * minutos)), "-p 8080:8080": "1"}, "imagen": "vllm/vllm-openai:v0.34.0"} | mas))
        return str(f)
    a.api, a.orden = api, orden
    return a


def test_las_ofertas_por_su_coste_total_y_sin_las_que_no_valen(alq, capsys):
    v = alq.api([oferta(1, 1.30, 11, inet_down_cost=.0055), oferta(2, 1.35, 12), oferta(3, 1.0, 13, "CN"), oferta(4, 1.0, 14, inet_down_cost=.0061), oferta(5, 1.0, 66), oferta(6, 1.36, 67, "FR"),
                 oferta(7, 1.37, 12), oferta(8, .5, 15, gpu_ram=48000), oferta(9, .5, 16, gpu_name="RTX PRO 6000 MIG"), oferta(10, .9, 17, "US"), oferta(11, .9, 18, duration=3600), oferta(12, .9, 19, is_bid=True)])
    alq.main(["buscar", "--horas", "2", "--excluir-paises", "us, de"])
    o = capsys.readouterr().out
    # La 1 es más barata por hora, pero cobra más por bajar 75 GB: total 3,02 $ contra 2,86 de la 2. De un mismo dueño, solo la mejor. La 6 fue de la etapa anterior y no era mala.
    assert [l.split()[0] for l in o.splitlines()] == ["2", "6", "1"] and "total 2.86 $ en 2.0 h (bajar 0.15, subir 0.01)" in o
    q = v.pedido[0][2]
    assert q["type"] == "ondemand" and q["gpu_name"] == {"in": ["RTX PRO 6000 WS", "RTX PRO 6000 S", "RTX PRO 6000 Max-Q", "RTX PRO 6000"]} and q["cpu_ram"] == {"gte": 90000} and q["allocated_storage"] == 100
    assert q["cuda_max_good"] == {"gte": 13.2}  # la imagen de vLLM elegida no arranca con menos
    alq.main(["buscar", "--tarjeta", "RTX 5090"])
    q = v.pedido[-1][2]
    assert q["cpu_ram"] == {"gte": 30000} and q["allocated_storage"] == 60 and q["cuda_max_good"] == {"gte": 13.0}
    with pytest.raises(SystemExit, match="120 GB"):
        alq.main(["buscar", "--disco", "121"])


def test_crear_y_borrar_sin_pasarse_nunca(alq, capsys):
    v = alq.api([oferta(1, 1.40, 11, "ES"), oferta(2, 1.45, 12, "FR"), oferta(3, 1.50, 13, "FR")])
    v.falla[1] = "no está"
    alq.main(["crear", "0", "--orden", alq.orden(120), "--hasta-precio", "1.6"])
    m, (_, ruta, q) = alq.leer()["maquinas"]["1002"], next(x for x in reversed(v.pedido) if x[0] == "PUT")
    assert ruta == "/api/v0/asks/2/" and q["onstart"] == "bash" and q["args"][0] == "-c" and q["image"] == "vllm/vllm-openai:v0.34.0" and q["env"]["ENJAMBRE_INVITACION"] == INV and "price" not in q
    assert m["pais"] == "FR" and m["minutos"] == 120 and q["disk"] == 100 and INV not in (o := capsys.readouterr().out) and "Comprometido: 3.18 $ de 5.38" in o
    # Con esa viva podrían faltar 3,18 $: otra de dos horas no cabe; una de 40 minutos, sí, y no en el país de la primera ni con su dueño.
    with pytest.raises(SystemExit, match="ya hay una viva que se llama g1"):
        alq.main(["crear", "0", "--orden", alq.orden(40), "--hasta-precio", "1.6"])
    with pytest.raises(SystemExit, match=r"NO se crea: se podría llegar a 6\.\d\d \$ y el tope es 5.38"):
        alq.main(["crear", "0", "--orden", alq.orden(120), "--hasta-precio", "1.6", "--etiqueta", "g2"])
    v.falla.clear()
    alq.main(["crear", "0", "--orden", alq.orden(40), "--hasta-precio", "1.6", "--etiqueta", "g2", "--excluir-paises", "FR"])
    assert alq.leer()["maquinas"]["1001"]["pais"] == "ES"
    # El saldo manda aunque el tope sea mayor: aquí el tope daría, y el saldo no.
    alq.GASTO.write_text(json.dumps({"saldo_al_empezar": 5.381167, "recargas": [], "tope": 50}))
    with pytest.raises(SystemExit, match="el saldo es 5.38"):
        alq.main(["crear", "0", "--orden", alq.orden(120), "--hasta-precio", "1.6", "--etiqueta", "g3"])
    capsys.readouterr()
    v.vivas = [x for x in v.vivas if x["id"] != 1001] + [{"id": 5, "label": "ajena"}]  # una se ha borrado sola, y hay otra que no está apuntada
    alq.main(["ver"])
    o = capsys.readouterr().out
    assert "ya no está: 1001 g2" in o and "¡VIVA Y SIN APUNTAR!" in o and "quedan 120 min" in o and "ip 1.2.3.4 puertos 8080→41000 " in o and alq.leer()["maquinas"]["1002"]["dph"] == 1.5
    v.saldo = 4.881167
    alq.main(["borrar", "g1"])
    assert "gastado 0.50 $" in capsys.readouterr().out and [x["id"] for x in v.vivas] == [5] and not alq.vivas(alq.leer())
    alq.main(["borrar", "todas"])
    assert not v.vivas


def test_una_coge_procesador_rapido(alq, monkeypatch, capsys):
    v = alq.api([oferta(1, .40, 11, cpu_name="AMD EPYC 7642 48-Core", gpu_name="RTX 5090", gpu_ram=32607), oferta(2, .45, 12, gpu_name="RTX 5090", gpu_ram=32607)])
    monkeypatch.setitem(sys.modules, "alquiler", alq)
    monkeypatch.setattr(sys, "argv", ["una.py", "e9", alq.orden(imagen=""), "--excluir-paises", "US"])
    runpy.run_path("/root/herr/abierto/una.py", run_name="__main__")
    q = v.pedido[-1][2]
    assert [x["label"] for x in v.vivas] == ["e9"] and v.vivas[0]["id"] == 1002 and q["image"] == alq.IMAGEN and q["args"][:2] == ["bash", "-c"] and "onstart" not in q


def test_si_vast_no_contesta_no_se_alquilan_dos(alq, capsys):
    v = alq.api([oferta(1, 1.4, 11), oferta(2, 1.4, 12)])
    v.falla[1] = "muda"
    alq.main(["crear", "0", "--orden", alq.orden(), "--hasta-precio", "1.6"])
    assert [x["id"] for x in v.vivas] == [1001] and "1001" in alq.leer()["maquinas"] and "no ha contestado" in capsys.readouterr().out


def test_una_recarga_sin_apuntar_no_abre_la_mano(alq, capsys):
    v = alq.api([oferta(1, 1.4, 11)], saldo=22.0)
    with pytest.raises(SystemExit, match="16.62 \\$ más de lo apuntado"):
        alq.main(["crear", "0", "--orden", alq.orden(), "--hasta-precio", "1.6"])
    alq.main(["recarga", "20", "--tope", "25.38"])
    assert "gastado 3.38 $" in (o := capsys.readouterr().out) and "de 25.38" in o and not v.vivas
    alq.SECRETO.unlink()
    with pytest.raises(SystemExit, match="falta la invitación"):
        alq.main(["crear", "0", "--orden", alq.orden(), "--hasta-precio", "1.6"])


# --- bajar los pesos

class Sitio(ThreadingHTTPServer):
    """Hugging Face de mentira: la dirección pública desvía a otra firmada, que entiende de trozos. Con sus averías: cortes, firmas que caducan, prisas y ficheros cambiados."""
    daemon_threads = True

    def __init__(self, ficheros: dict[str, bytes]):
        super().__init__(("127.0.0.1", 0), self.Ventana)
        self.fs, self.enviado, self.firma, self.cortes, self.prisas, self.cambiados, self.pausa, self.tope, self.api = ficheros, 0, 1, 0, 0, {}, 0.0, None, {}
        self.url = f"http://127.0.0.1:{self.server_port}"
        threading.Thread(target=self.serve_forever, daemon=True).start()

    class Ventana(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_GET(self):
            s, (ruta, _, q) = self.server, self.path.partition("?")
            if ruta in s.api:
                return self.contestar(200, json.dumps(s.api[ruta]).encode())
            _, sitio, *resto = ruta.split("/")
            n = "/".join(resto[3:] if sitio == "eq" else resto)
            if s.prisas:
                s.prisas -= 1
                return self.contestar(429, b"", {"Retry-After": "0.01"})
            if sitio == "eq" and len(s.fs[n]) > 1000:
                return self.contestar(302, b"", {"Location": f"{s.url}/cdn/{n}?firma={s.firma}"})
            if sitio == "cdn" and q != f"firma={s.firma}":
                return self.contestar(403, b"")
            b = s.fs[n]
            a, z = ((self.headers.get("Range") or "").removeprefix("bytes=") or f"0-{len(b)}").split("-")
            if s.cambiados.get(n) and int(z) >= len(b) - 1:  # cambia el último byte
                s.cambiados[n] -= 1
                b = b[:-1] + bytes([b[-1] ^ 1])
            self.contestar(206 if "Range" in self.headers else 200, b[int(a):int(z) + 1])

        def contestar(self, codigo, b, cab=None):
            s = self.server
            self.send_response(codigo)
            for k, v in ({"Content-Length": str(len(b))} | (cab or {})).items():
                self.send_header(k, v)
            self.end_headers()
            if s.cortes and len(b) > 1:
                s.cortes -= 1
                b = b[:len(b) // 2]
            for i in range(0, len(b), 4096):
                if s.tope is not None and s.enviado >= s.tope:
                    return
                time.sleep(s.pausa)
                self.wfile.write(b[i:i + 4096])
                s.enviado += len(b[i:i + 4096])


@pytest.fixture
def sitio(monkeypatch):
    s = Sitio({"config.json": b"{}", "sub/pesos-1.safetensors": os.urandom(300_000), "pesos-2.safetensors": os.urandom(200_001), "nada": b""})
    monkeypatch.setattr(pesos, "SITIO", s.url)
    monkeypatch.setattr(pesos.time, "sleep", lambda t, dormir=time.sleep: dormir(min(t, 0.02)))
    s.lista = {"repo": "eq/modelo", "revision": "abc", "ficheros": [{"nombre": n, "bytes": len(b), "sha256": hashlib.sha256(b).hexdigest()} for n, b in s.fs.items()]}
    # /eq/modelo/resolve/abc/NOMBRE: el sitio es «eq» y los tres trozos siguientes no son el nombre
    yield s
    s.shutdown()


def test_baja_los_pesos_a_pesar_de_las_averias(sitio, tmp_path, capsys):
    sitio.cortes, sitio.prisas, sitio.cambiados = 5, 3, {"pesos-2.safetensors": 1}
    baja = lambda: pesos.Bajada(sitio.lista, tmp_path, conexiones=4, minimo=0, trozo=50_000, cada=0.05)()
    assert baja() == 0
    assert all((tmp_path / n).read_bytes() == b for n, b in sitio.fs.items()) and len([f for f in tmp_path.rglob("*") if f.is_file()]) == 4  # y no deja nada a medias
    assert "pesos-2.safetensors no es el que tenía que ser" in (o := capsys.readouterr().out) and "PESOS: LISTO" in o
    antes = sitio.enviado
    assert baja() == 0 and sitio.enviado == antes  # todo estaba: solo se comprueba
    (tmp_path / "config.json").write_bytes(b"[]")  # del mismo tamaño, pero otro
    assert baja() == 0 and (tmp_path / "config.json").read_bytes() == b"{}"
    sitio.fs["pesos-2.safetensors"] = b"x" * 200_001
    (tmp_path / "pesos-2.safetensors").unlink()
    assert baja() == 1 and "su sha256 no es el de la lista" in capsys.readouterr().out and not (tmp_path / "pesos-2.safetensors").exists()


def test_sigue_por_donde_iba_y_renueva_la_firma(sitio, tmp_path, monkeypatch):
    monkeypatch.setattr(pesos, "INTENTOS", 2)
    sitio.tope = 260_000
    baja = lambda: pesos.Bajada(sitio.lista, tmp_path, conexiones=3, minimo=0, trozo=50_000)()
    assert baja() == 1
    TERMINAR(0.5)  # las conexiones que quedaban se van solas
    sitio.tope, sitio.enviado, sitio.firma = None, 0, 2
    assert baja() == 0 and 200_000 < sitio.enviado < 400_000 and (tmp_path / "sub/pesos-1.safetensors").read_bytes() == sitio.fs["sub/pesos-1.safetensors"]


def test_si_la_red_es_lenta_lo_dice_pronto(sitio, tmp_path, capsys):
    sitio.pausa = 0.05
    assert pesos.Bajada(sitio.lista, tmp_path, conexiones=1, minimo=150, ventana=0.4, trozo=50_000, cada=0.1)() == pesos.LENTA == 3
    assert "RED LENTA" in capsys.readouterr().out


def test_la_lista_fija_el_commit_y_comprueba_los_pequenos(sitio):
    git = lambda b: hashlib.sha1(b"blob %d\0" % len(b) + b).hexdigest()
    grande = sitio.fs["pesos-2.safetensors"]
    sitio.fs["LEEME.md"] = b"x"
    sitio.api = {"/api/models/eq/modelo/revision/main": {"sha": "abc"}, "/api/models/eq/modelo/tree/abc": [
        {"type": "directory", "path": "sub"}, {"type": "file", "path": "pesos-2.safetensors", "size": len(grande), "oid": "0", "lfs": {"oid": hashlib.sha256(grande).hexdigest()}},
        {"type": "file", "path": "config.json", "size": 2, "oid": git(b"{}")}, {"type": "file", "path": "LEEME.md", "size": 1, "oid": git(b"x")}]}
    x = pesos.lista("eq/modelo", sin=["*.md"])
    assert x == sitio.lista | {"ficheros": [y for n in ("config.json", "pesos-2.safetensors") for y in sitio.lista["ficheros"] if y["nombre"] == n]}
    sitio.api["/api/models/eq/modelo/tree/abc"][2]["oid"] = "f" * 40
    with pytest.raises(SystemExit, match="no es el del commit"):
        pesos.lista("eq/modelo")


def test_las_listas_de_verdad():
    """Fijadas a un commit, con todo lo que hace falta y los tamaños que caben en la máquina."""
    q, g, c = (json.loads((MEJORA / "enjambre" / f"pesos-{n}.json").read_text()) for n in ("qwen36-fp8", "qwen4-q4", "qwen4-config"))
    for x in (q, g, c):
        assert len(x["revision"]) == 40 and all(len(f["sha256"]) == 64 and f["bytes"] > 0 for f in x["ficheros"]) and not any(f["nombre"].endswith(".py") for f in x["ficheros"])
    n = {f["nombre"] for f in q["ficheros"]}
    assert {"config.json", "tokenizer.json", "chat_template.jinja", "model.safetensors.index.json", "outside.safetensors", "mtp.safetensors"} | {f"layers-{i}.safetensors" for i in range(40)} <= n
    assert 37e9 < sum(f["bytes"] for f in q["ficheros"]) < 38e9 and sorted(f["bytes"] // 10**9 for f in g["ficheros"]) == [0, 11, 25] and "config.json" in {f["nombre"] for f in c["ficheros"]}


# --- una máquina grande, de principio a fin y en este ordenador

TARJETA = """class cuda:
    is_available = staticmethod(lambda: True); mem_get_info = staticmethod(lambda: (96e9, 97e9)); get_device_name = staticmethod(lambda i: "RTX de mentira")
class T:
    def __matmul__(s, o): return s
    abs = mean = lambda s: s
    __float__ = lambda s: 1.0
def randn(*a, **k): return T()
"""


class Maquina:
    """Ejecuta la orden de arranque tal cual, en una carpeta: con una tarjeta de mentira y sin instalar nada."""

    def __init__(self, d: Path, sitio, tareas, paquete_=None, **mas):
        self.d, self.registro = d, d / "registro.txt"
        (d / "bin").mkdir(parents=True)
        (d / "falso").mkdir()
        (d / "falso" / "torch.py").write_text(TARJETA)
        for n, t in (("python3", f'exec {sys.executable} "$@"'), ("nvidia-smi", 'case "$*" in *utilization*) echo "97, 90000, 97887, 410.5, 61";; *) echo "RTX de mentira, 595.10, 97887 MiB";; esac')):
            (d / "bin" / n).write_text(f"#!/bin/sh\n{t}\n")
            (d / "bin" / n).chmod(0o755)
        fs = paquete.solo_codigo() | {"mejora/enjambre/pesos-qwen36-fp8.json": json.dumps(sitio.lista).encode()}
        sha = paquete.empaquetar(fs, d / "p.tgz")
        self.puerto = libre()
        a = argparse.Namespace(papel="grande", nombre="g1", sha=sha, paquete=f"file://{d}/p.tgz", datos="", datos_sha="", hasta="+5", mesa="", despues="", extra="", sin_modelo=False,
                               ajustes=json.dumps(tareas), requisitos="ninguno", mandos="eq/publico", red_minima="0", pesos_de="", imagen="")
        x = json.loads(orden.fichero(a))
        assert {"-p 8080:8080", "-p 8090:8090"} <= set(x["env"]) and x["imagen"] == orden.IMAGEN_GRANDE
        amb = {k: v for k, v in os.environ.items() if not k.startswith(("CONTAINER", "ENJAMBRE", "MANDOS"))} | {k: v for k, v in x["env"].items() if not k.startswith("-p")} | {
            "PATH": f"{d}/bin:{os.environ['PATH']}", "PYTHONPATH": f"{d}/falso", "ENJAMBRE_INVITACION": INV, "PUERTO": str(self.puerto), "HF_ENDPOINT": sitio.url, "LATIDO": "0.4", "MIRAR": "0.2", "MANDOS_GIT": sitio.url, "MANDOS_RAW": sitio.url,
            "CONTAINER_API_KEY": "clave-de-la-maquina", "ESPERA_FALLO": "1", "PYTHONDONTWRITEBYTECODE": "1"} | mas
        self.p = subprocess.Popen(["bash", "-c", orden.orden(str(d / "w"))], env=amb, stdout=open(self.registro, "w"), stderr=subprocess.STDOUT, start_new_session=True)

    def hasta(self, texto: str, veces=1, segundos=30) -> str:
        t = time.monotonic()
        while (o := self.registro.read_text()).count(texto) < veces:
            assert time.monotonic() - t < segundos, (texto, o[-3000:])
            TERMINAR(0.05)
        return o

    def __enter__(self):
        return self

    def __exit__(self, *_):
        with contextlib.suppress(OSError):
            os.killpg(self.p.pid, signal.SIGKILL)
        for f in Path("/proc").glob("[0-9]*/environ"):  # lo que se haya ido a otro grupo
            with contextlib.suppress(OSError):
                if f"PATH={self.d}/bin:".encode() in f.read_bytes():
                    os.kill(int(f.parent.name), signal.SIGKILL)


def libre() -> int:
    with socket.socket() as z:
        z.bind(("127.0.0.1", 0))
        return z.getsockname()[1]


def test_una_maquina_grande_de_principio_a_fin(sitio, tmp_path):
    tareas = [{"nombre": "cabe", "orden": "ls $MODELO/sub && echo '{\"n\": 1}' > $SALIDA/cabe.json; (setsid sleep 77 &) ; printf 'paso 1\\rpaso 2\\rpaso 3\\n'; echo clave:$CONTAINER_API_KEY:"},
              {"nombre": "mal", "orden": "echo esto va mal; exit 7"}, {"nombre": "larga", "orden": "echo empieza; sleep 60", "minutos": 0.02}, {"nombre": "fin", "orden": "sleep 1; python3 -c 'print(6 * 7)'"}]
    with Maquina(tmp_path / "m", sitio, tareas) as m:
        o = m.hasta("GRANDE: ACABADO: ")
        w = m.d / "w"
        assert all((w / "pesos" / n).read_bytes() == b for n, b in sitio.fs.items())
        r = w / "r" / "registros"
        assert (r / "03-larga.txt").read_text() == "$ echo empieza; sleep 60\nempieza\n" and (r / "04-fin.txt").read_text().endswith("\n42\n") and "clave::" in (r / "01-cabe.txt").read_text()
        for x in ("GRANDE: VENTANA http://127.0.0.1:", "GRANDE: MESA http://127.0.0.1:8090", "GRANDE: LISTO para trabajar", "GRANDE: ACABA cabe, bien", "GRANDE: FALLA mal a los 0 s: código 7", "GRANDE: | esto va mal",
                  "s: pasaba de 0.02 minutos", "tarjeta 97 %, 87.9 de 96 GB, 41", "fin, 0 s | ", "PESOS: LISTO", "RTX de mentira: libres 96.0 de 97.0 GB"):
            assert x in o, (x, o)
        assert "2 bien y 2 mal (mal, larga)" in o and resumen.leer(o)["cabe.json"] == {"n": 1} and INV not in o
        assert [(x["nombre"], x["codigo"] == 0) for x in json.loads((w / "r" / "tareas.json").read_text())["tareas"]][-4:] == [("cabe", True), ("mal", False), ("larga", False), ("fin", True)]
        assert not [f for f in Path("/proc").glob("[0-9]*/cmdline") if f.exists() and f.read_bytes() == b"sleep\00077\0"]  # lo que dejó en marcha
        x = recoger.recoger(f"http://127.0.0.1:{m.puerto}", tmp_path / "r")  # los registros siguen creciendo mientras se recogen
        assert x["ficheros"] >= 8 and "GRANDE: ACABADO" in (tmp_path / "r" / "registros" / "maquina.txt").read_text()


def test_si_la_maquina_no_sirve_no_se_espera(tmp_path):
    """Con la red lenta, o sin tarjeta, se deja lo demás a medias, no se empieza la lista y a los tres minutos (aquí, nada) se borra."""
    for pasos, por in ((["tarjeta=true", "programas=sleep 30", "pesos=echo PESOS: RED LENTA; exit 3"], "RED LENTA"), (["tarjeta=echo torch no la ve; exit 1", "pesos=sleep 30"], "FALLA: no se puede usar la tarjeta")):
        r = subprocess.run([sys.executable, "-m", "enjambre.capataz", "--salida", str(tmp_path / por[:3]), *(y for x in pasos for y in ("--preparar", x)), "--espera-mala", "0.3"], cwd=MEJORA,
                           env=os.environ | {"AJUSTES": "echo no", "PYTHONDONTWRITEBYTECODE": "1"}, capture_output=True, text=True, timeout=30)
        assert r.returncode == 0 and f"GRANDE: {por}: esta máquina no sirve" in r.stdout and "EMPIEZA orden" not in r.stdout, r.stdout + r.stderr


def test_se_recoge_bien_lo_que_sigue_cambiando(tmp_path):
    """Entre que se lista y se baja, un registro crece, otro se escribe de nuevo y otro desaparece."""
    d, largo = tmp_path / "r", os.urandom(ventana.CORTO + 5000)
    d.mkdir()
    (d / "largo.jsonl").write_bytes(largo)
    (d / "estado.json").write_text("1")
    (d / "viejo.txt").write_text("viejo")
    os.utime(d / "viejo.txt", (1e9, 1e9))
    s = ventana.servidor(ventana.Carpeta(d, INV), 0)
    threading.Thread(target=s.serve_forever, daemon=True).start()
    try:
        mesa = f"http://127.0.0.1:{s.server_port}"
        lista = json.loads(recoger.pedir(mesa, "/ficheros", ""))["ficheros"]
        with open(d / "largo.jsonl", "ab") as f:
            f.write(b"y sigue")
        (d / "estado.json").write_text("22")
        for x in lista:
            assert recoger.pedir(mesa, "/fichero?ruta=" + x["ruta"], "", tmp_path / x["ruta"]) == x["sha256"], x
        assert (tmp_path / "largo.jsonl").read_bytes() == largo and (tmp_path / "estado.json").read_text() == "1"
        assert {x["ruta"]: x["bytes"] for x in json.loads(recoger.pedir(mesa, "/ficheros", ""))["ficheros"]} == {"estado.json": 2, "largo.jsonl": len(largo) + 7, "viejo.txt": 5}
    finally:
        s.shutdown()


def test_una_lista_mal_escrita_no_llega_a_pagarse(tmp_path):
    lista = lambda *o: json.dumps([{"nombre": f"n{i}", "orden": x} for i, x in enumerate(o)])
    orden.repasar(lista("python3 -m enjambre.pesos --help", "nvidia-smi && python3 -u -m pip list", "cat /w/mejora/enjambre/pesos-qwen36-fp8.json; ls /w/mejora/enjambre"))
    for mala, por in ((lista("python3 -m enjambre.pesoss"), "no está mejora/enjambre/pesoss.py"), (lista('echo "a'), "bash no la entiende"), (lista("cat /w/mejora/datos/grande/no.json"), "no está mejora/datos/grande/no.json"),
                      ('[{"nombre": "a b", "orden": "true"}]', "un nombre distinto"), ("[]", "un nombre distinto")):
        with pytest.raises(SystemExit, match=por):
            orden.repasar(mala)
    paquete.empaquetar({"mejora/enjambre/otro.py": b""}, tmp_path / "p.tgz")
    orden.repasar(lista("python3 -m enjambre.otro"), tmp_path / "p.tgz")
    with pytest.raises(SystemExit, match="pesos.py"):  # manda lo que lleva el paquete, no lo que hay en esta carpeta
        orden.repasar(lista("python3 -m enjambre.pesos"), tmp_path / "p.tgz")


# --- mandos a distancia

class GitHub(ThreadingHTTPServer):
    """Las dos direcciones públicas que mira la máquina, servidas desde un repositorio de aquí."""
    daemon_threads = True

    def __init__(self, d: Path):
        super().__init__(("127.0.0.1", 0), self.Ventana)
        self.repo, self.clon, self.visto = d / "publico.git", d / "clon", []
        for o in (["init", "-q", "--bare", "-b", "main", self.repo], ["clone", "-q", self.repo, self.clon]):
            subprocess.run(["git", *map(str, o)], check=True, capture_output=True)
        self.url = f"http://127.0.0.1:{self.server_port}"
        threading.Thread(target=self.serve_forever, daemon=True).start()

    class Ventana(BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_GET(self):
            s, ruta = self.server, self.path.split("?")[0]
            s.visto.append(ruta)
            if ruta == "/eq/publico.git/info/refs":
                r = subprocess.run(["git", "upload-pack", "--stateless-rpc", "--advertise-refs", str(s.repo)], capture_output=True)
                b = b"001e# service=git-upload-pack\n0000" + r.stdout
            else:
                _, _, _, c, *f = ruta.split("/")
                r = subprocess.run(["git", "-C", str(s.repo), "show", f"{c}:{'/'.join(f)}"], capture_output=True)
                b = r.stdout
            self.send_response(404 if r.returncode else 200)
            self.send_header("Content-Length", str(len(b)))
            self.end_headers()
            self.wfile.write(b)


@pytest.fixture
def github(tmp_path):
    g = GitHub(tmp_path)
    yield g
    g.shutdown()


@pytest.fixture
def mando(github, tmp_path, monkeypatch):
    monkeypatch.setenv("MEJORA", str(MEJORA))
    m = guion("/root/herr/etapa2/mando.py")
    monkeypatch.setattr(m.rama, "CLON", github.clon)
    monkeypatch.setattr(m, "SECRETO", tmp_path / "invitacion")
    m.SECRETO.write_text(INV + "\n")

    def enviar(nombre, que, carpeta=None, modo="ya"):
        n, c = m.preparar(nombre, que, carpeta, modo)
        m.rama.subir(c, "mandos")
        return n
    m.enviar = enviar
    return m


def test_mandos_a_una_maquina_encendida(sitio, github, mando, tmp_path):
    """Entero: el guion de este lado firma y sube a un repositorio de aquí, y la máquina lo ve, comprueba y hace."""
    nuevo = tmp_path / "nuevo" / "mejora"
    shutil.copytree(MEJORA / "enjambre", nuevo / "enjambre", ignore=shutil.ignore_patterns("pruebas", "registros", "__pycache__"))
    (nuevo / "enjambre" / "arreglo.py").write_text("import sys; print('código nuevo', *sys.argv[1:])")
    with Maquina(tmp_path / "m", sitio, [{"nombre": "larga", "orden": "echo primera; sleep 60"}, {"nombre": "nunca", "orden": "echo no"}], MANDOS_GIT=github.url, MANDOS_RAW=github.url) as m:
        m.hasta("larga, ")
        a = mando.enviar("g1", "echo hola; echo $SALIDA; false")
        o = m.hasta(f"FALLA mando-{a} a los")
        assert f"GRANDE: MANDO {a}, ya" in o and "FALLA larga" not in o  # a la vez que lo otro, sin pararlo
        assert (m.d / "w" / "r" / "registros" / f"mando-{a}.txt").read_text().endswith(f"\nhola\n{m.d}/w/r\n")
        b = mando.enviar("g1", json.dumps([{"nombre": "uno", "orden": "python3 -m enjambre.arreglo a b"}, {"nombre": "dos", "orden": "pwd"}]), nuevo, "cortar")
        o = m.hasta("GRANDE: ACABADO")
        assert f"lo corta el mando {b}" in o and "GRANDE: | código nuevo a b" in o and f"GRANDE: | {m.d}/w/mandos/{b}/mejora" in o and "EMPIEZA nunca" not in o
        c = mando.enviar("g1", "python3 -m enjambre.arreglo otra vez")  # sin paquete, sigue con el último
        m.hasta(f"ACABA mando-{c}")
        assert "código nuevo otra vez" in m.registro.read_text()
        # Nada de lo que sigue se puede hacer: firma con otra invitación, uno viejo repetido, uno que es para otra, uno retocado y un paquete cambiado.
        r, bueno = mando.rama, json.loads(mando.rama.leer(mando.rama.punta("mandos"), "mandos/g1.json"))["mandos"][0]
        malos = [mandos.nuevo("g1", "touch $SALIDA/mal1", "otra-invitacion-cualquiera", numero=c + 10), bueno, mandos.nuevo("g2", "touch $SALIDA/mal2", INV, numero=c + 11),
                 mandos.nuevo("g1", "true", INV, numero=c + 12) | {"orden": "touch $SALIDA/mal3"}, mandos.nuevo("g1", "touch $SALIDA/mal4", INV, paquete="mandos/x.tgz", sha="0" * 64, numero=c + 13), "nada", {}]
        r.subir(r.commit(r.punta("mandos"), {"mandos/g1.json": json.dumps({"mandos": malos}).encode(), "mandos/x.tgz": b"otra cosa"}, "malos"), "mandos")
        o = m.hasta(f"FALLA el mando {c + 13}: el paquete no es el firmado")
        assert o.count("mando sin firma buena") == 5 and not list((m.d / "w" / "r").glob("mal*")) and o.count(f"MANDO {a}") == 1
        x = json.loads((m.d / "w" / "r" / "tareas.json").read_text())
        assert x["en_marcha"] == x["por_hacer"] == [] and {"uno", "dos", f"mando-{c}"} <= {y["nombre"] for y in x["tareas"]}
        assert INV not in o and INV.encode() not in b"".join(f.read_bytes() for f in (m.d / "w" / "r").rglob("*") if f.is_file())


def test_el_buzon_recuerda_y_no_atiende_lo_de_antes_de_nacer(github, mando, tmp_path, monkeypatch):
    monkeypatch.setattr(mandos, "GIT", github.url)
    monkeypatch.setattr(mandos, "RAW", github.url)
    b = lambda nombre, desde: mandos.Buzon("eq/publico", nombre, INV, tmp_path / nombre, desde)
    assert b("g1", 0).mirar() == []  # la rama ni existe
    shutil.rmtree(tmp_path / "g1")
    n = mando.enviar("g1", "true")
    x = b("g1", n - 5)
    assert [m["numero"] for m in x.mirar()] == [n] and x.mirar() == []
    antes = len(github.visto)
    assert x.mirar() == [] and len(github.visto) == antes + 1  # si no hay commit nuevo, solo se pregunta por la rama
    assert b("g1", n - 5).mirar() == []  # se apagó y ha vuelto: ese ya lo hizo
    shutil.rmtree(tmp_path / "g1")
    assert b("g1", n + 1).mirar() == []  # otra que se llama igual, alquilada después
    seguidos = [mando.enviar("g1", f"echo {i}", modo="luego") for i in range(7)]
    shutil.rmtree(tmp_path / "g1")
    assert [m["numero"] for m in b("g1", 0).mirar()] == seguidos[-5:]  # dos muy seguidos no se pisan; de cada máquina se guardan los cinco últimos
    assert b("g4", 0).mirar() == [] and set(seguidos) == {n + i for i in range(1, 8)}
    with pytest.raises(SystemExit, match="la invitación iba dentro de la orden"):
        mando.preparar("g1", f"echo {INV}", None, "ya")


# --- recoger por GitHub

def test_recoger_entero_o_solo_una_parte(github, tmp_path, monkeypatch, capsys):
    """Lo que hace el flujo de GitHub, hecho aquí: se lee recoger.json del commit y se empaqueta lo que se lleva. La API, de mentira."""
    monkeypatch.setenv("MEJORA", str(MEJORA))
    g = guion("/root/herr/etapa2/recoge.py")
    monkeypatch.setattr(g.rama, "CLON", github.clon)
    monkeypatch.setattr(g, "RESULTADOS", tmp_path / "resultados")
    monkeypatch.setattr(g, "APUNTE", tmp_path / "recogidas.txt")
    d = tmp_path / "r"
    for n, t in (("medida.json", "{}"), ("calibrar-r/a.jsonl", "a"), ("calibrar-r/sub/b.jsonl", "b"), ("otra/c.txt", "c"), ("tareas.json", '{"tareas": [], "en_marcha": ["puerta1"], "por_hacer": []}')):
        (d / n).parent.mkdir(parents=True, exist_ok=True)
        (d / n).write_text(t)
    s = ventana.servidor(ventana.Carpeta(d, INV), 0)
    threading.Thread(target=s.serve_forever, daemon=True).start()
    monkeypatch.setattr(g, "maquinas", lambda: [{"label": "g1", "public_ipaddr": "127.0.0.1 ", "ports": {"8080/tcp": [{"HostPort": str(s.server_port)}]}}, {"label": "g2", "ports": {}}])
    g.rama.subir(g.rama.commit("", {".github/workflows/recoger.yml": b"name: recoger\n", "mejora/enjambre/recoger.py": b"viejo"}, "main"), "main")
    estado = {"final": "success", "caducado": False}

    def api(ruta):
        if "head_sha" in ruta:
            return json.dumps({"workflow_runs": [{"id": 7}]})
        if ruta == "actions/runs/7":
            return json.dumps({"status": "completed", "conclusion": estado["final"]})
        c = g.rama.punta("recoger")
        assert g.rama.leer(c, "mejora/enjambre/recoger.py") == (MEJORA / "enjambre" / "recoger.py").read_bytes() and g.rama.leer(c, ".github/workflows/recoger.yml")
        x, = json.loads(g.rama.leer(c, "recoger.json"))
        z = tmp_path / "z"
        shutil.rmtree(z, ignore_errors=True)
        recoger.recoger(x["mesa"], z, "", set(filter(None, x["sin"].split(","))))
        b = io.BytesIO()
        with zipfile.ZipFile(b, "w") as f:
            for y in sorted(z.rglob("*")):
                if y.is_file():
                    f.writestr(zipfile.ZipInfo(y.relative_to(z).as_posix()), y.read_bytes())
        if ruta.endswith("/zip"):
            return b.getvalue()
        return json.dumps({"artifacts": [{"id": 1, "name": x["nombre"], "expired": estado["caducado"], "expires_at": "2027", "digest": "sha256:" + hashlib.sha256(b.getvalue()).hexdigest()}]})
    monkeypatch.setattr(g, "api", api)
    hay = lambda n: {f.relative_to(tmp_path / "resultados" / n).as_posix() for f in (tmp_path / "resultados" / n).rglob("*") if f.is_file()}
    try:
        with pytest.raises(SystemExit, match="todavía no tienen dirección: g2"):
            g.pide(["g1", "g2"])
        assert not g.trae(g.pide(["g1"], solo="r/calibrar-r,/w/r/medida.json"))  # con una parte no se puede borrar
        assert hay("g1") == {"medida.json", "calibrar-r/a.jsonl", "calibrar-r/sub/b.jsonl"} and "NO BORRES TODAVÍA" in capsys.readouterr().out
        assert not g.trae(g.pide(["g1"], sin="otra")) and "TODAVÍA TRABAJA (puerta1)" in (o := capsys.readouterr().out) and "1 no se han pedido" in o
        (d / "tareas.json").write_text('{"tareas": [], "en_marcha": [], "por_hacer": []}')
        assert g.trae(g.pide(["g1"])) and "SE PUEDE BORRAR" in capsys.readouterr().out and len(hay("g1")) == 6
        estado["final"] = "failure"
        assert not g.trae(7) and len(hay("g1.a-medias")) == 6 and "NO BORRES TODAVÍA" in capsys.readouterr().out
        estado.update(final="success", caducado=True)
        assert not g.trae(7) and "ha caducado" in capsys.readouterr().out
    finally:
        s.shutdown()
