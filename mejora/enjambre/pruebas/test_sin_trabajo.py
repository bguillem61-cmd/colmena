"""Una mesa que enseña la carrera y no da trabajo, como la de una desconocida que no enseña nada. Quien ya tiene el modelo cargado lo dice, para que el programa que lo lanzó lo lleve a otra; quien espera su turno, no."""

import threading
import time
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import pytest

import relevistas as rv
from enjambre import equipo_cuenta as ec
from relevistas import hasta
from test_relevo import sitio  # noqa: F401


class Estado:
    """Apunta lo que se cuenta, sin repetir."""
    fase_de = ""

    def __init__(self):
        self.fases = []

    def fase(self, que, detalle=""):
        self.fase_de = que
        if self.fases[-1:] != [(que, detalle)]:
            self.fases.append((que, detalle))

    def decir(self, *_, **__):
        pass
    entregando = cadena = decir


@pytest.fixture
def escaparate():
    """Delante de una mesa, otra que solo deja mirar: a lo que se le manda contesta que no sabe. Con `deja` lo pasa, mientras no esté vacía."""
    abiertas = []

    def abre(url, deja=()):
        class Mira(BaseHTTPRequestHandler):
            def do_GET(self, cuerpo=None):
                try:
                    with urllib.request.urlopen(urllib.request.Request(url + self.path, cuerpo, {k: v for k, v in self.headers.items() if k.lower().startswith("x-")}), timeout=10) as r:
                        b, c = r.read(), 200
                except urllib.error.HTTPError as e:
                    b, c = e.read(), e.code
                except OSError:
                    b, c = b"", 503
                self.send_response(c)
                self.send_header("Content-Length", str(len(b)))
                self.end_headers()
                self.wfile.write(b)

            def do_POST(self):
                b = self.rfile.read(int(self.headers["Content-Length"]))
                if deja:
                    return self.do_GET(b)
                self.send_error(501)

            def log_message(self, *_):
                pass
        w = ThreadingHTTPServer(("127.0.0.1", 0), Mira)
        abiertas.append(w)
        threading.Thread(target=w.serve_forever, daemon=True).start()
        return f"http://127.0.0.1:{w.server_port}"
    yield abre
    for w in abiertas:
        w.shutdown()
        w.server_close()


def nuevo(sitio, urls, carpeta, **k):  # noqa: F811
    e = rv.Equipo(urls, carpeta, **k)
    e.linea.estado, e.linea.espero = Estado(), True  # como cuando lo lanza el programa
    e.e.estado = e.linea.estado
    sitio.cosas.append(e)
    e.start()
    return e


def test_si_la_mesa_no_da_trabajo_lo_dice_y_para_enseguida(sitio, escaparate, tmp_path, monkeypatch):  # noqa: F811
    monkeypatch.setattr(ec, "SIN_TRABAJO", 0.5)
    a = sitio.crear(pasos_max=500, relevo={"calla": 60.0})
    e = nuevo(sitio, [escaparate(a.url)], tmp_path / "e")
    e.linea.guia.urls = lambda: e.linea.urls  # la que manda solo contesta por ahí
    hasta(lambda: ("esperando", "mesa") in e.linea.estado.fases, "que diga que no le da trabajo")
    assert not any(f == "escribiendo" for f, _ in e.linea.estado.fases)
    t = time.monotonic()
    e.e.parar.set()  # se va a otra: no tiene nada que entregar, y no hay por qué esperar minuto y medio
    hasta(lambda: not e.is_alive(), "que pare")
    assert time.monotonic() - t < 15


def test_mientras_trabaja_no_dice_que_espera(sitio, tmp_path):  # noqa: F811
    """El hilo que va trayendo lo aprendido decía en cada paso «espero a que se cierre», encima de lo que estuviera haciendo la tarjeta."""
    a = sitio.crear(pasos_max=500)
    e = nuevo(sitio, [a.url], tmp_path / "e", tarda=0.8)  # más que un paso: siempre tiene algo entre manos
    hasta(lambda: a.mesa.paso >= 8, "unos pasos")
    fases = e.linea.estado.fases
    assert sum(f == "escribiendo" for f, _ in fases) > 4 and not any("se cierre" in d for _, d in fases), fases


def test_si_deja_de_darlo_lo_dice_sin_parpadear(sitio, escaparate, tmp_path, monkeypatch):  # noqa: F811
    monkeypatch.setattr(ec, "SIN_TRABAJO", 0.5)
    a, deja = sitio.crear(pasos_max=500, relevo={"calla": 60.0}), [True]
    e = nuevo(sitio, [escaparate(a.url, deja)], tmp_path / "e")
    e.linea.guia.urls = lambda: e.linea.urls
    fases = e.linea.estado.fases
    hasta(lambda: ("escribiendo", "paso 3") in fases, "que trabaje")
    deja.clear()
    hasta(lambda: fases[-1] == ("esperando", "mesa"), "que diga que no le da trabajo")
    time.sleep(1.0)  # por si le quedaba algo que entregar
    n, p = len(fases), a.mesa.paso
    hasta(lambda: a.mesa.paso >= p + 4, "unos pasos más")
    assert set(fases[n:]) <= {("esperando", "mesa"), ("esperando", ""), ("entregando", "")} and fases[-1] == ("esperando", "mesa"), fases[n - 1:]


def test_quien_espera_su_turno_o_a_los_demas_no_dice_eso(sitio, tmp_path, monkeypatch):  # noqa: F811
    monkeypatch.setattr(ec, "SIN_TRABAJO", 0.5)
    a = sitio.crear(pasos_max=500, equipos_al_empezar=2, espera_equipos=1.0, relevo={"nuevas": 1, "por_red": 1})
    e = nuevo(sitio, [a.url], tmp_path / "e")
    hasta(lambda: ("esperando", "equipos") in e.linea.estado.fases, "que espere a que haya otro")
    time.sleep(1.5)
    assert ("esperando", "mesa") not in e.linea.estado.fases
    es = [nuevo(sitio, [a.url], tmp_path / f"o{i}") for i in range(4)]
    hasta(lambda: any(("esperando", "turno") in x.linea.estado.fases for x in es), "que a alguno le toque esperar")
    time.sleep(1.5)
    assert not any(("esperando", "mesa") in x.linea.estado.fases for x in [e, *es])
