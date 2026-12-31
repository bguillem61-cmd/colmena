"""Una mesa la puede llamar cualquiera, y tiene que aguantar que le manden sin parar: ni la memoria ni las conexiones se las lleva quien no ha hecho nada."""

import http.client
import json
import socket
import threading
import time
import tracemalloc

import numpy as np
import pytest
import relevistas as rv

from enjambre import cuentas as cu
from enjambre import mesas as me
from enjambre import paquetes as pq
from enjambre import ventana

MB = 1 << 20


@pytest.fixture
def puesta(tmp_path):
    carpeta, cuenta = rv.crear(tmp_path, relevo={"calla": 30.0, "espera_larga": 300.0}, minutos=30.0)
    a = rv.Puesta(carpeta, cuenta)
    yield a
    a.apagar()


def empieza(a, ruta, largo, h=None, manda=0):
    """Anuncia un cuerpo de ese largo y manda solo el principio."""
    c = http.client.HTTPConnection("127.0.0.1", a.puerto, timeout=5)
    c.putrequest("POST", ruta)
    for n, v in ({"Content-Length": str(largo)} | (h or {})).items():
        c.putheader(n, v)
    c.endheaders()
    if manda:
        c.send(b"\1" * manda)
    return c


def dice(c):
    try:
        r = c.getresponse()
        return r.status
    except OSError:
        return 0


def test_quien_no_firma_no_ocupa_la_memoria(puesta):
    """Es el ataque del 31-12-2026: doce conexiones sin firma, de 63 MB cada una y todas sin acabar, se quedaban con 750 MB, y con cincuenta caía la mesa."""
    ident = puesta.mesa.conf["id"]
    una = empieza(puesta, f"/aporte?c={ident}", 60 * MB, manda=MB)
    time.sleep(0.3)
    assert [dice(empieza(puesta, f"/aporte?c={ident}", 60 * MB)) for _ in range(6)] == [503] * 6
    # Con una firma que no vale, ni se empieza a leer; y con una buena, pero de una cuenta que no ha hecho nada, comparte el sitio con los que no firman.
    k, para = cu.Cuenta.nueva(), puesta.cuenta.dir
    ruta, b = f"/aporte?c={ident}", b"\2" * (6 * MB)
    h = k.cabeceras(ident, "POST", ruta, b, para)
    assert dice(empieza(puesta, ruta, len(b), h | {"X-Resumen": "0" * 64})) == 401
    assert dice(empieza(puesta, ruta, len(b), k.cabeceras(ident, "POST", ruta, b, para))) == 503
    # Lo corto pasa siempre, y quien ya tiene ejercicios por entregar, también.
    assert "faltan" in me.hablar_json(f"http://127.0.0.1:{puesta.puerto}", "POST", f"/tienes?c={ident}", json.dumps({"ids": ["a"]}).encode(), cuenta=k, carrera=ident)
    puesta.mesa.repartidos[puesta.mesa.paso][7] = {"equipo": k.dir, "hecho": False, "desde": time.monotonic()}
    c = empieza(puesta, ruta, len(b), k.cabeceras(ident, "POST", ruta, b, para))
    c.send(b)
    assert dice(c) == 400  # se ha leído entero: lo que lleva dentro no es un aporte
    # Y si lo que llega no es lo que firmó, no vale.
    c = empieza(puesta, ruta, len(b), k.cabeceras(ident, "POST", ruta, b, para))
    c.send(b[:-1] + b"\3")
    assert dice(c) == 401
    una.close()


def test_a_quien_va_a_gotas_se_le_corta(puesta, monkeypatch):
    monkeypatch.setattr(ventana, "GRACIA", 1.0)
    monkeypatch.setattr(ventana, "LENTO", 10 * MB)
    s, cuerpo = socket.create_connection(("127.0.0.1", puesta.puerto)), empieza(puesta, "/aporte", 5 * MB, manda=10)
    parada = http.client.HTTPConnection("127.0.0.1", puesta.puerto, timeout=5)
    parada.connect()  # esta no ha pedido nada: puede esperar
    s.sendall(b"GET /config HTTP/1.1\r\nX-A: ")
    t = time.monotonic()
    for x in (s, cuerpo.sock):
        x.settimeout(5)
        try:
            while x.recv(1000):
                pass
        except OSError:
            pass
    assert 1 < time.monotonic() - t < 4
    parada.request("GET", "/config")
    assert parada.getresponse().status == 200


def test_hay_sitio_para_otros(puesta, monkeypatch):
    """Tope de conexiones, en total y de cada dirección; antes de decir que no, se cierra la que más lleva sin pedir nada."""
    monkeypatch.setattr(ventana, "POR_IP", 3)
    monkeypatch.setattr(ventana, "CONEXIONES", 5)
    w, pares = puesta.web, []

    def llega(ip):
        a, b = socket.socketpair()
        pares.append((a, b))
        return a, w.verify_request(a, (ip, 1))
    una = [llega("9.9.9.9") for _ in range(3)]
    assert all(si for _, si in una)
    for s, _ in una[1:]:
        w.abiertas[s].hasta = 1e18  # están a medias de algo
    assert llega("9.9.9.9")[1] and una[0][0] not in w.abiertas and pares[0][1].recv(1) == b""
    w.abiertas[pares[3][0]].hasta = 1e18
    assert not llega("9.9.9.9")[1], "tres a medias son su tope"
    otras = [llega("8.8.8.8"), llega("7.7.7.7")]
    assert all(si for _, si in otras) and len(w.abiertas) == 5
    assert llega("6.6.6.6")[1] and otras[0][0] not in w.abiertas, "llena, se va la que no hace nada"
    for s in w.abiertas.values():
        s.hasta = 1e18
    assert not llega("5.5.5.5")[1] and llega("127.0.0.1")[1], "a lo de este ordenador nunca se le dice que no"
    for a, b in pares:
        w.abiertas.pop(a, None)
        a.close(), b.close()


def test_lo_grande_se_monta_una_vez(puesta):
    """El añadido entero se lo puede llevar cualquiera: 77 MB con el modelo grande. Una copia para cada conexión llenaría la memoria."""
    m = puesta.mesa
    uno, otro = (m.leer("/anadido", {}) for _ in range(2))
    assert uno is otro and pq.abrir_sobre(uno)[0]["huella"] == m.viejos[m.paso][1]
    for p in range(4):
        m._montado(("anadido", p, "x"), lambda: b"y")
        m._montado(("cambio", p, "x"), lambda: b"y")
    assert len([k for k in m.montados if k[0] == "anadido"]) == 2 and len(m.montados) <= 3 + m.a["atraso"]


def test_punto_a_trozos():
    a, b = np.random.default_rng(1).normal(size=(2, 100_003)).astype(np.float32)
    assert pq.punto(a, b, 1000) == pytest.approx(float(np.dot(a.astype(np.float64), b)), rel=1e-12)
    tracemalloc.start()
    pq.punto(a, b, 1000)
    assert tracemalloc.get_traced_memory()[1] < 60_000
    tracemalloc.stop()
