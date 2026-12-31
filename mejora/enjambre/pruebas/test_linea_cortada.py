"""Con internet a ratos: una conexión que deja de avanzar se corta pronto, lo hecho no se manda dos veces y el equipo no se queda parado. En la prueba del 31-12-2026 una máquina perdió así ocho minutos."""

import json
import socket
import threading
import time

import pytest
import relevistas as rv
from test_relevo import hasta, sitio  # noqa: F401

from enjambre import cuentas as cu
from enjambre import mesas as me
from enjambre import paquetes as pq

MB = 1 << 20


@pytest.fixture
def agujero():
    """Una dirección que coge la llamada, hace lo que se le diga con ella y se queda ahí."""
    abiertas = []

    def abre(hace):
        l = socket.socket()
        l.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 1 << 16)
        l.bind(("127.0.0.1", 0))
        l.listen(16)
        abiertas.append(l)

        def coge():
            while True:
                try:
                    c, _ = l.accept()
                except OSError:
                    return
                abiertas.append(c)
                threading.Thread(target=hace, args=(c,), daemon=True).start()
        threading.Thread(target=coge, daemon=True).start()
        return f"http://127.0.0.1:{l.getsockname()[1]}"
    yield abre
    for x in abiertas:
        x.close()


def tarda(f) -> tuple[float, Exception | bytes]:
    t = time.monotonic()
    try:
        r = f()
    except OSError as e:
        r = e
    return time.monotonic() - t, r


def test_una_conexion_que_no_avanza_se_corta(agujero, monkeypatch):
    """Mandando 20 MB, y recibiéndolos. Antes se esperaba un segundo por cada 50 KB: siete minutos."""
    monkeypatch.setattr(me, "PARADA", 1.0)
    u = agujero(lambda c: c.recv(MB))
    s, r = tarda(lambda: me.hablar(u, "POST", "/aporte", b"x" * (20 * MB), espera=60.0))
    assert isinstance(r, OSError) and 0.9 < s < 8, (s, r)
    # Cabe entero en lo que guarda el sistema, así que mandarlo no se atasca; pero no llega.
    u = agujero(lambda c: None)
    s, r = tarda(lambda: me.hablar(u, "POST", "/aporte", b"x" * 1_500_000, espera=60.0))
    assert isinstance(r, OSError) and 0.9 < s < 8, (s, r)
    u = agujero(lambda c: (c.recv(4096), c.sendall(b"HTTP/1.1 200 OK\r\nContent-Length: 20000000\r\n\r\n" + b"x" * MB)))
    s, r = tarda(lambda: me.hablar(u, "GET", "/anadido", espera=60.0))
    assert isinstance(r, OSError) and 0.9 < s < 8, (s, r)


def test_lo_lento_que_avanza_no_se_corta(agujero, monkeypatch):
    """Y a la mesa que tarda en contestar, porque está cerrando un paso, se la sigue esperando."""
    monkeypatch.setattr(me, "PARADA", 1.0)

    def despacio(c):
        falta = 3 * MB
        while falta > 0 and (b := c.recv(MB // 4)):
            falta -= len(b)
            time.sleep(0.15)
        time.sleep(2.0)
        for x in (b"HTTP/1.1 200 OK\r\nContent-Length: 6\r\n\r\n", b"ho", b"la", b"!!"):
            c.sendall(x)
            time.sleep(0.4)
    s, r = tarda(lambda: me.hablar(agujero(despacio), "POST", "/aporte", b"x" * (3 * MB), espera=60.0))
    assert r == b"hola!!" and s > 3, (s, r)


class Cortes:
    """Se pone delante de `mesas.hablar`: apunta lo que se entrega y corta lo que se le diga. `de_mas`: lo que se ha mandado a una mesa que ya lo tenía."""

    def __init__(self, monkeypatch, corta):
        self.entregas, self.preguntas, self.de_mas, hablar = {}, [], [], me.hablar

        def con_cortes(url, metodo, ruta, cuerpo=b"", **k):
            que = ruta.partition("?")[0]
            if que == "/tienes":
                self.preguntas.append(url)
            if que not in ("/aporte", "/repaso"):
                return hablar(url, metodo, ruta, cuerpo, **k)
            ident = cu.sha(pq.abrir_sobre(cuerpo)[1])
            antes, despues = corta(que, ident, url, self.entregas.setdefault(ident, []))
            if antes:
                time.sleep(0.2)
                raise TimeoutError("la conexión no avanza")
            r = hablar(url, metodo, ruta, cuerpo, **k)
            self.entregas[ident].append(url)
            if json.loads(r).get("ya"):
                self.de_mas.append((ident[:8], que, threading.current_thread().name))
            if despues:
                raise ConnectionError("se ha perdido la respuesta")
            return r
        monkeypatch.setattr(me, "hablar", con_cortes)


def test_si_se_pierde_la_respuesta_no_se_manda_otra_vez(sitio, monkeypatch):  # noqa: F811
    """La mesa lo tiene y el equipo no lo sabe. Son 19 MB: antes de mandarlos otra vez se le pregunta, y contesta con el recibo."""
    x = Cortes(monkeypatch, lambda que, ident, url, van: (False, not van))
    a = sitio.crear(pasos_max=8, repasar=0.5, segundos=0.8)
    es = sitio.equipos(a, 2)
    hasta(lambda: a.mesa.fin, "que acabe", 60)
    dentro = {i for i in a.mesa.cad.ids if x.entregas.get(i)}
    assert len(dentro) >= 8 and x.preguntas and all(e.e.subidor.fuera == "" for e in es)
    # Con la máquina muy cargada se cuela alguno: el paso se cierra justo entre que pregunta y lo manda. Sin preguntar se mandarían dos veces todos.
    assert len(x.de_mas) <= len(x.entregas) // 20, f"{len(x.de_mas)} de {len(x.entregas)} se han mandado otra vez"


def test_si_no_se_llega_a_la_que_manda_se_le_deja_a_otra(sitio, monkeypatch):  # noqa: F811
    """El equipo deja de llegar a la que manda, y a otra mesa sí. Se lo deja a esa, una sola vez, y lo suyo sigue entrando; nadie vota contra nadie."""
    cortada = {}
    x = Cortes(monkeypatch, lambda que, ident, url, van: (url == cortada.get("url") and threading.current_thread().name in cortada["hilos"], False))
    a = sitio.crear(pasos_max=40, repasar=0.5, segundos=1.0, atraso=6, relevo={"calla": 10.0, "espera_larga": 60.0})
    b, c = sitio.mesa("b", None, [a]), sitio.mesa("c", None, [a])
    es = sitio.equipos(a, 3)
    e = es[0]
    hasta(lambda: a.mesa.paso >= 4 and min(b.mesa.paso, c.mesa.paso) >= 3 and len(e.linea.guia.mesas.por) == 3, "unos pasos", 60)
    e.e.subidor.name = "subidor cortado"
    cortada |= {"url": a.url, "hilos": {"subidor cortado"}}
    desde, antes = a.mesa.paso, len(e.e.acabados)
    # Sus huecos los sigue pidiendo a la que manda: solo falla lo que pesa.
    suyos = lambda: [y for z in a.mesa.cad.es if z.tipo == "paso" and z.c["paso"] >= desde + 1 for y in z.c["aportes"] if y["cuenta"] == e.cuenta.dir]
    hasta(lambda: len(suyos()) >= 4, "que lo suyo siga entrando", 40)
    por_otra = [v for v in x.entregas.values() if v and v[0] in (b.url, c.url)]
    assert por_otra and all(sum(u in (b.url, c.url) for u in v) == 1 for v in por_otra), "a una basta"
    assert any("no llego a la que manda" in t for _, t in e.dicho) and not any("no me admite" in t for _, t in e.dicho)
    assert a.mesa.cad.mandato == 0 and not a.mesa.quejas and len(e.e.acabados) >= antes


def test_con_la_linea_caida_el_equipo_sigue_trabajando(sitio, monkeypatch):  # noqa: F811
    """Sin internet del todo un rato: lo hecho se guarda, y al volver entra. No se queda esperando a una conexión de antes."""
    caida = {"si": False}

    def corta(que, ident, url, van):
        return caida["si"], False
    x = Cortes(monkeypatch, corta)
    hablar = me.hablar
    monkeypatch.setattr(me, "hablar", lambda *y, **k: (_ for _ in ()).throw(TimeoutError("sin red")) if caida["si"] and threading.current_thread().name.startswith("suyo") else hablar(*y, **k))
    a = sitio.crear(pasos_max=40, repasar=0.5, segundos=1.0, atraso=8, relevo={"calla": 10.0, "espera_larga": 60.0})
    es = sitio.equipos(a, 2)
    hasta(lambda: a.mesa.paso >= 3, "unos pasos", 40)
    e = es[0]
    caida["si"] = True
    time.sleep(3.0)
    guardados = {i for i in e.e.mios if i not in a.mesa.cad.ids and not x.entregas.get(i)}
    caida["si"] = False
    hasta(lambda: guardados <= set(a.mesa.cad.ids), "que entre lo que se quedó guardado", 30)
    assert guardados and not x.de_mas, x.de_mas


def test_los_repasos_tambien_se_preguntan(sitio):  # noqa: F811
    """Un repaso pesa lo mismo que un aporte: `/tienes` contesta también por ellos, con su recibo."""
    a = sitio.crear(pasos_max=30, repasar=1.0, segundos=2.0)
    es = sitio.equipos(a, 3)
    hasta(lambda: a.mesa.dichos, "un repaso que aún no esté en ningún apunte", 40)
    with a.mesa.ojo:
        r = dict(a.mesa.dichos[-1])
        x = a.mesa.escribir("/tienes", {}, r["por"], json.dumps({"ids": [r["id"], "0" * 64]}).encode())
    assert x["faltan"] == ["0" * 64] and len(x["acuses"]) == 1 and es
    _, q, c = cu.abrir(x["acuses"][0], "enjambre/acuse")
    assert q == a.cuenta.dir and (c["id"], c["repasa"], c["cuenta"]) == (r["id"], r["de"], r["por"])
