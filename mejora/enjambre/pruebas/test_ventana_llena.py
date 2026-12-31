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
    """Tope de conexiones, en total y de cada dirección. Antes de decir que no, se cierran las que no hacen nada."""
    monkeypatch.setattr(ventana, "POR_IP", 3)
    monkeypatch.setattr(ventana, "CONEXIONES", 5)
    w, pares = puesta.web, []

    def llega(ip):
        l = socket.create_server(("127.0.0.1", 0))
        a = socket.create_connection(l.getsockname())
        b = l.accept()[0]
        l.close()
        pares.append((a, b))
        return b, w.verify_request(b, (ip, 1))

    def a_medias(s, hace=5.0, bytes_=0):
        otro = next(a for a, b in pares if b is s)
        w.abiertas[s].empieza(s, 1e6)
        otro.sendall(b"x" * bytes_)
        time.sleep(0.02 if bytes_ else 0)
        w.abiertas[s].desde -= 1.2 if bytes_ else hace
    una = [llega("9.9.9.9") for _ in range(3)]
    assert all(si for _, si in una)
    for s, _ in una[1:]:
        a_medias(s, 0.0)  # acaban de empezar a pedir algo
    assert llega("9.9.9.9")[1] and una[0][0] not in w.abiertas and pares[0][0].recv(1) == b"", "se va la que no había pedido nada"
    a_medias(pares[3][1], 0.0)
    assert not llega("9.9.9.9")[1], "las tres acaban de empezar: son su tope"
    a_medias(una[1][0])
    a_medias(una[2][0], bytes_=1 << 20)
    a_medias(pares[3][1], bytes_=1 << 20)
    assert llega("9.9.9.9")[1] and una[1][0] not in w.abiertas and una[2][0] in w.abiertas, "se va la que lleva cinco segundos sin mandar nada, y no las que mueven algo"
    a_medias(pares[-1][1], bytes_=1 << 20)
    otras = [llega("8.8.8.8")[0], llega("7.7.7.7")[0]]
    a_medias(otras[0])
    w.abiertas[otras[1]].hasta = ventana.math.inf  # a esta se le está contestando
    assert len(w.abiertas) == 5 and llega("6.6.6.6")[1] and otras[0] not in w.abiertas and otras[1] in w.abiertas
    a_medias(pares[-1][1], 0.0)
    assert not llega("5.5.5.5")[1] and llega("127.0.0.1")[1], "a lo de este ordenador nunca se le dice que no"
    for a, b in pares:
        w.abiertas.pop(b, None)
        a.close(), b.close()


def test_quien_espera_no_deja_sin_sitio_a_otros(puesta, monkeypatch):
    """Preguntar por un paso que no llega deja esperando 25 segundos, sin firmar nada, y con trece direcciones se tenían todas las conexiones. El sitio de quien espera puede ser de otro, empezando por el de la
    dirección que tiene más."""
    monkeypatch.setattr(ventana, "de_aqui", lambda ip: False)
    monkeypatch.setattr(ventana, "CONEXIONES", 60)
    monkeypatch.setattr(ventana, "POR_IP", 16)
    ident, w, antes = puesta.mesa.conf["id"], puesta.web, threading.active_count()

    def abre(ip):
        s = socket.create_connection(("127.0.0.1", puesta.puerto), source_address=(ip, 0))
        s.sendall(f"GET /paso?desde=999&espera=25&c={ident} HTTP/1.1\r\nHost: m\r\n\r\n".encode())
        return s
    buena = abre("127.0.2.1")
    time.sleep(0.1)
    malas = [abre(f"127.0.1.{1 + i % 5}") for i in range(80)]
    time.sleep(1.0)
    cuantas = lambda ip: sum(c.ip == ip for c in list(w.abiertas.values()))
    assert len(w.abiertas) == 60 and cuantas("127.0.2.1") == 1, "llena, y quien ya tiene lo que le toca no echa a nadie"
    t = time.monotonic()
    for _ in range(20):
        assert me.hablar_json(f"http://127.0.0.1:{puesta.puerto}", "GET", f"/config?c={ident}", espera=3.0, desde="127.0.2.2")["id"] == ident
    assert time.monotonic() - t < 3 and cuantas("127.0.2.1") == 1 and len(w.abiertas) <= 54, "entra a la primera, y no a costa de quien solo tiene una"
    rv.hasta(lambda: threading.active_count() <= antes + len(w.abiertas) + 1, "que acaben los hilos de los que se han cerrado", 6)
    for s in [buena, *malas]:
        s.close()


def test_lo_grande_se_monta_una_vez(puesta):
    """El añadido entero se lo puede llevar cualquiera: 77 MB con el modelo grande. Una copia para cada conexión llenaría la memoria."""
    m = puesta.mesa
    uno, otro = (m.leer("/anadido", {}) for _ in range(2))
    assert uno is otro and pq.abrir_sobre(uno)[0]["huella"] == m.viejos[m.paso][1]
    for p in range(4):
        m._montado(("anadido", p, "x"), lambda: b"y")
        m._montado(("cambio", p, "x"), lambda: b"y")
    assert len([k for k in m.montados if k[0] == "anadido"]) == 2 and len(m.montados) <= 3 + m.a["atraso"]


def test_quien_pide_y_no_lee_tampoco_llena_la_memoria(puesta, monkeypatch):
    """Una lista de apuntes de una carrera larga son hasta 32 MB, y cualquiera la puede pedir sin firmar."""
    leer = puesta.mesa.leer
    monkeypatch.setattr(puesta.mesa, "leer", lambda ruta, q: {"apuntes": "x" * (30 * MB)} if ruta == "/apuntes" else leer(ruta, q))
    cs = []
    for _ in range(4):
        c = http.client.HTTPConnection("127.0.0.1", puesta.puerto, timeout=5)
        c.request("GET", "/apuntes?desde=0")
        cs.append(c)
        time.sleep(0.4)
    dicen = [c.getresponse().status for c in cs]
    assert dicen == [200, 200, 503, 503], dicen  # 64 MB para cada dirección
    for c in cs:
        c.close()
    # Lo que es igual para todos, sí: hay una copia y no gasta.
    monkeypatch.setattr(puesta.mesa, "_montado", lambda *_: ventana.Comun(b"x" * (50 * MB)))
    cs = [http.client.HTTPConnection("127.0.0.1", puesta.puerto, timeout=5) for _ in range(4)]
    for c in cs:
        c.request("GET", "/anadido")
    assert [c.getresponse().status for c in cs] == [200] * 4
    for c in cs:
        c.close()


def test_punto_a_trozos():
    a, b = np.random.default_rng(1).normal(size=(2, 100_003)).astype(np.float32)
    assert pq.punto(a, b, 1000) == pytest.approx(float(np.dot(a.astype(np.float64), b)), rel=1e-12)
    tracemalloc.start()
    pq.punto(a, b, 1000)
    assert tracemalloc.get_traced_memory()[1] < 60_000
    tracemalloc.stop()
