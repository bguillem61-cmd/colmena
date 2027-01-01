"""Quien intenta parar una carrera abierta, quedarse con ella o cobrar sin trabajar. Una prueba por cada fallo encontrado el 30-12-2026; con el programa de aquel día fallan todas.
Mesas, equipos y HTTP de verdad en un solo proceso; el modelo es de mentira (relevistas.py)."""

import http.server
import json
import os
import shutil
import socketserver
import subprocess
import sys
import threading
import time
import urllib.request
from collections import Counter
from types import SimpleNamespace

import numpy as np
import pytest

import relevistas as rv
from conftest import MEJORA
from enjambre import cadena as ca
from enjambre import cuentas as cu
from enjambre import equipo as eq
from enjambre import equipo_cuenta as ec
from enjambre import mesas as me
from enjambre import paquetes as pq
from enjambre import relevo as rl
from enjambre import ventana
from relevistas import acaban, hasta
from test_relevo import cadena_a_mano, Cambia, de_los_vivos, sitio  # noqa: F401


def post(url, ruta, o, cuenta, carrera, **k):
    """Una petición firmada, como las de cualquiera: (código, lo que contesta)."""
    b = o if isinstance(o, bytes) else cu.linea(o).encode()
    try:
        return 200, me.hablar(url, "POST", ruta + f"?c={carrera}", b, cuenta=cuenta, carrera=carrera, **k)
    except eq.Rechazado as e:
        return e.codigo, str(e)


def carrera(sitio, **k):  # noqa: F811
    """Nuestra mesa, dos ajenas y cuatro equipos, todos con trabajo comprobado."""
    a = sitio.crear(**{"repasar": 0.5} | k)
    kb, kc = cu.Cuenta.nueva(), cu.Cuenta.nueva()
    b, c = sitio.mesa("b", kb, [a]), sitio.mesa("c", kc, [a])
    es = sitio.equipos(a, 4, [kb, kc])
    hasta(lambda: a.mesa.paso >= 5 and len(a.mesa.cad.veteranas()) == 4 and b.mesa.mesas.url(c.cuenta.dir), "que todos tengan trabajo comprobado", 60)
    return a, b, c, es


def releva(a, b, c, plazo=15.0) -> float:
    """Se apaga nuestra mesa. Cuánto tarda otra en tomar el mando."""
    a.apagar()
    t = time.monotonic()
    hasta(lambda: b.mesa.cad.mandato and c.mesa.cad.mandato, "el relevo", plazo)
    return time.monotonic() - t


@pytest.fixture
def servidor():
    """Abre servidores de mentira, y los cierra al acabar."""
    ws = []

    def abre(clase, atiende):
        ws.append(clase(("127.0.0.1", 0), atiende))
        ws[-1].daemon_threads = True
        threading.Thread(target=ws[-1].serve_forever, daemon=True).start()
        return f"http://127.0.0.1:{ws[-1].server_address[1]}"
    yield abre
    for w in ws:
        w.shutdown()
        w.server_close()


# --- Lo que puede hacer cualquiera, sin haber trabajado ---


def test_uno_solo_no_se_queda_con_el_mando(sitio):  # noqa: F811
    """Fallo 1. Con un solo voto, el suyo, que dice que la mesa lleva callada muchísimo o que ya es dentro de cinco minutos."""
    a, b, c, es = carrera(sitio, segundos=1.0, relevo={"calla": 2.0, "espera_larga": 60.0})
    malo = cu.Cuenta.nueva()
    m, e = sitio.mesa("malo", malo, [a]), rv.Equipo([a.url], a.mesa.dir.parent / "emalo", malo)
    sitio.cosas.append(e)
    e.start()
    hasta(lambda: malo.dir in m.mesa.cad.cuentas and m.mesa.lista, "que mande un aporte")
    e.matar()
    antes = a.mesa.paso
    for adelanto in (0, 290_000, 290_000):
        n = m.mesa.paso
        hasta(lambda: m.mesa.paso > n, "un paso nuevo")
        with m.mesa.ojo:
            cad = m.mesa.cad
            if cad.manda == malo.dir:
                break
            hora = int(time.time() * 1000) + adelanto
            voto = malo.sellar("enjambre/voto", {"v": 1, "carrera": cad.carrera, "mandato": cad.mandato + 1, "mesa": malo.dir, "anterior": cad.ultimo, "motivo": "calla", "callada": 1e9, "vales": [], "ms": hora})
            m.mesa._aplicar_relevo(ca.leer_apunte(malo.sellar("enjambre/relevo", {"v": 1, "carrera": cad.carrera, "mandato": cad.mandato + 1, "paso": cad.paso, "anterior": cad.ultimo, "votos": [voto],
                                                                                  "motivo": "calla", "ms": hora})))
        time.sleep(3)
        assert [x.mesa.cad.manda for x in (a, b, c)] == [a.cuenta.dir] * 3 and {e.cad.manda for e in es} == {a.cuenta.dir}
        m.apagar()
        otra = c.mesa.dir.parent / f"malo{adelanto}{antes}{n}"
        with c.mesa.ojo:  # empieza con lo que ya tiene otra: copiarlo todo desde el principio, con la máquina cargada, va más despacio que la carrera
            shutil.copytree(c.mesa.dir, otra, ignore=shutil.ignore_patterns("previos", ".*.parte"))
        m = sitio.mesa(otra.name, malo, [a])
        hasta(lambda: m.mesa.lista and m.mesa.paso, "que vuelva a seguir", 60)
    assert a.mesa.paso > antes + 3


def test_repartir_no_acaba_la_carrera(tmp_path):
    """Fallo 1, segunda parte: quien manda dice que ha repartido todos los ejercicios. Hace falta que estén hechos."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, repetir="no", huecos=8, relevo={"desde": 0})
    conf = json.loads((carpeta / "mesa.json").read_text())
    cad, paso, _ = cadena_a_mano(conf, mesa)
    k = cu.Cuenta.nueva()
    e = paso([k]).es[-1]
    vacia, x = cad.hasta(0), e.c["aportes"][0]
    for js, vale in (([0], False), ([0, 1, 2], False), ([0, 1, 2, 3], True)):
        y = ca.leer_apunte(mesa.sellar("enjambre/paso", e.c | {"repartidos": 8, "fin": True, "aportes": [x | {"js": js, "utiles": 1}]}))
        if vale:
            vacia.comprobar(y)
        else:
            with pytest.raises(cu.Falsa, match="acaba la carrera cuando no toca"):
                vacia.comprobar(y)


def test_un_mensaje_mal_hecho_no_deja_sin_relevo(sitio):  # noqa: F811
    """Fallo 2. Quejas y votos con cosas que no pueden ser, uno a uno y a todas las mesas."""
    a, b, c, es = carrera(sitio)
    nadie, ident = cu.Cuenta.nueva(), a.mesa.conf["id"]
    queja = {"carrera": ident, "contra": a.cuenta.dir, "mandato": 0, "motivo": "x"}
    for mas in ({"dos": 7}, {"dos": [1, 2]}, {"acuse": 5}, {"apunte": []}, {"apunte": {}}, {"motivo": 7, "apunte": "0" * 64}, {"niega": 3}, {}):
        for m in (a, b, c):
            post(m.url, "/queja", nadie.sellar("enjambre/queja", queja | mas), nadie, ident)
    voto = {"v": 1, "carrera": ident, "mandato": 1, "mesa": b.cuenta.dir, "anterior": a.mesa.cad.ultimo, "motivo": "calla", "callada": 1.0, "vales": [], "ms": int(time.time() * 1000)}
    malo = es[3].cuenta  # tiene historia: a su voto se le hace caso
    for mas in ({"anterior": []}, {"mesa": {}}, {"vales": 7}, {"ms": "x"}, {"motivo": []}, {"mandato": 1.5}):
        for n in range(1, 30):
            for m in (b, c):
                post(m.url, "/voto", malo.sellar("enjambre/voto", voto | {"mandato": n} | mas), malo, ident)
    es[3].matar()
    releva(a, b, c)


def test_un_hueco_con_decimales_no_para_la_carrera(sitio, tmp_path):  # noqa: F811
    """Fallo 3. 3.0 es igual que 3 al comparar, y no al escribirlo: se admitía, y luego no se podía cerrar el paso."""
    a = sitio.crear(repasar=0.0)
    es = sitio.equipos(a, 2)
    hasta(lambda: a.mesa.paso >= 2, "unos pasos")
    malo = rv.Equipo([a.url], tmp_path / "malo")
    sitio.cosas.append(malo)
    l, t = malo.linea, malo.e.taller
    for raro in (float, lambda j: True if j == 1 else j, lambda j: str(j)):
        r = l.json("POST", "/huecos", {"cuantos": 3})
        malo.e._poner(r["paso"], r["huella"])
        cab, g = t.resolver(r["paso"], r["huecos"])
        c = pq.empaquetar(g, 8)
        vale = l.vales.pop((r["paso"], tuple(h["j"] for h in r["huecos"])))
        x = pq.sobre(cab | {"con": r["huella"], "huecos": [{"j": raro(h["j"]), "i": h["i"]} for h in r["huecos"]], "carrera": a.mesa.conf["id"], "equipo": l.nombre, "gradiente": cu.sha(c), "ms": int(time.time() * 1000),
                            "vale": vale, "bytes": len(c)}, c)
        try:
            l.pedir("POST", "/aporte", pq.sobre({"f": l.cuenta.firmar(a.mesa.cad.lo_firmado(cu.sha(x), r["paso"]))}, x))
        except eq.Rechazado:
            pass
        antes = a.mesa.paso
        hasta(lambda: a.mesa.paso >= antes + 3, "que se sigan cerrando pasos", 10)
    assert all(e.is_alive() for e in es)


class Gotas(socketserver.BaseRequestHandler):
    """Contesta una letra cada poco, y no acaba nunca."""

    def handle(self):
        try:
            self.request.recv(4096)
            self.request.sendall(b"HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 1000000\r\n\r\n")
            while True:
                self.request.sendall(b" ")
                time.sleep(0.2)
        except OSError:
            pass


def test_una_mesa_que_contesta_a_gotas_no_cuelga_a_las_demas(sitio, servidor):  # noqa: F811
    """Fallo 4."""
    gotas = servidor(socketserver.ThreadingTCPServer, Gotas)
    def pregunta():
        with pytest.raises(OSError):
            me.hablar(gotas, "GET", "/x", espera=0.5)
    h = threading.Thread(target=pregunta, daemon=True)
    h.start()
    h.join(3)
    assert not h.is_alive(), "se queda esperando para siempre"
    a, b, c, es = carrera(sitio)
    k = cu.Cuenta.nueva()  # se lo dice ella a todos: las demás no recomiendan a una en la que no han podido entrar
    s = me.anuncio(k, a.mesa.conf["id"], gotas)
    assert all(post(x.url, "/mesa", s, k, a.mesa.conf["id"])[0] == 200 for x in (a, b, c)) and all(e.linea.guia.mesas.apuntar(s) for e in es)
    assert all(gotas in x.mesa.mesas.urls() for x in (b, c)) and all(gotas in e.linea.guia.mesas.urls() for e in es), "la conocen todos"
    antes = a.mesa.paso
    time.sleep(6)
    assert a.mesa.paso >= antes + 3 and min(b.mesa.paso, c.mesa.paso) >= antes + 2
    releva(a, b, c)


class Entretiene:
    """Una mesa recién anunciada, sin trabajo, que sigue la carrera como las demás y además enseña quejas suyas y de cuentas inventadas, y da a gotas lo que dice que guarda."""

    def __init__(self, sitio, servidor, a, que):
        self.m = sitio.mesa("entretiene", None, [a])
        self.abiertos, self.a_la_vez, self.ojo, conf, mala = [], 0, threading.Lock(), a.mesa.conf, self
        largo = me.LARGA if que == "/quejas" else rl.cabe(conf)  # lo más que se le admite: así no se corta por grande
        quejas = [(self.m.cuenta if i % 2 else cu.Cuenta.nueva()).sellar("enjambre/queja", {"v": 1, "carrera": conf["id"], "mandato": 0, "contra": a.cuenta.dir, "motivo": "no admite un aporte bueno", "ms": 1, "niega": f"{i:064x}"}) for i in range(150)]

        class Atiende(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                m, ruta = mala.m.mesa, self.path.partition("?")[0]
                if ruta == "/recado" or ruta == que:
                    if ruta == "/recado":
                        mala.abiertos.append((self.path, time.monotonic()))
                    self.send_response(200)
                    self.send_header("Content-Length", str(largo))
                    self.end_headers()
                    try:
                        while True:  # más deprisa que lo que se le pide a cualquiera, para que no se note
                            self.wfile.write(b" " * 7000)
                            time.sleep(0.1)
                    except OSError:
                        return
                q = {x.partition("=")[0]: x.partition("=")[2] for x in self.path.partition("?")[2].split("&")}
                if ruta == "/cabeza":
                    m.van_quejas = 150
                    r = m.cabeza(q.get("reto", ""))
                    if que == "/apuntes":  # dice que tiene una rama más larga que la de nadie
                        r = r | {"firmada": m.cuenta.sellar("enjambre/cabeza", cu.abrir(r["firmada"], "enjambre/cabeza")[2] | {"mandato": 9, "apuntes": 9999, "ultimo": "e" * 64})}
                else:
                    r = {"quejas": quejas} if ruta == "/quejas" else m.leer(ruta, q)
                b = r if isinstance(r, bytes) else r.read_bytes() if hasattr(r, "read_bytes") else json.dumps(r).encode()
                self.send_response(200)
                self.send_header("Content-Length", str(len(b)))
                self.end_headers()
                self.wfile.write(b)
        self.url = self.m.mesa.url = servidor(http.server.ThreadingHTTPServer, Atiende)  # también la que anuncia ella de vez en cuando


def test_decir_que_ya_lo_tiene_sin_estar_en_la_cadena_es_decir_que_no(monkeypatch):
    """Una mesa podía callarse para siempre lo de alguien contestando «ya lo tenía», sin recibo. Y «ahora no puedo» solo es un «no» si lo repite."""
    monkeypatch.setattr(rl, "pega", lambda *_: "")
    cad, x, mandados = SimpleNamespace(mandato=0, paso=7, ids={}, repasados=set()), pq.sobre({"equipo": "0x1"}, b""), []

    def pasa(contesta, va=7):
        def mandar(ruta, _):
            mandados.append(ruta)
            if isinstance(contesta, int):
                raise eq.Rechazado(contesta, "no")
            return contesta
        return r.pasar(cad, mandar, va)
    for va, esta in ((7, False), (7, True), (8, False), (8, True)):  # por dónde va ella, y yo por el 7; y si acaba saliendo en la cadena
        r, cad.paso, cad.ids = rl.Recados(), 7, {}
        assert not r.dejar(cad, "/aporte", "f", x)
        mandados.clear()
        assert not pasa({"ya": True}, va) and not pasa({"ya": True}, va) and len(mandados) == 1, "mientras no se sepa, no se manda otra vez"
        cad.paso, cad.ids = 8, {cu.sha(x): 7} if esta and va == 7 else {}
        assert len(pasa({"ya": True}, va)) == (not esta and va == 7) and bool(r.por) == (not esta or va == 8)
        cad.paso, cad.ids = 9, {cu.sha(x): 8} if esta else {}
        assert len(pasa({"ya": True}, va)) == (not esta) and bool(r.por) == (not esta), (va, esta)
    r, cad.paso, cad.ids = rl.Recados(), 7, {}
    r.dejar(cad, "/aporte", "f", x)
    assert not any(pasa(429) for _ in range(4)) and not r.por[cu.sha(x)]["noes"]
    pasa(429)
    assert r.por[cu.sha(x)]["noes"] == [(0, 7, 429)]


def test_lo_que_no_se_admite_se_mira_aunque_se_haya_oido_antes_en_otra_mesa(sitio, tmp_path):  # noqa: F811
    """Las quejas corren de una mesa a otra, y lo que no se le admite a una lo guarda ella. Si un equipo leía la queja primero en otra, ya no la miraba en la suya, y no probaba lo que se había rechazado."""
    a, k = sitio.crear(), cu.Cuenta.nueva()
    e = rv.Equipo([a.url], tmp_path / "x")
    e.e.linea.empezar(a.mesa.conf, print)
    g, leidas = e.linea.guia, []
    q = k.sellar("enjambre/queja", {"v": 1, "carrera": a.mesa.conf["id"], "mandato": 0, "contra": a.cuenta.dir, "motivo": "no admite un aporte bueno", "ms": 1, "niega": "ab" * 32})
    g.leer = lambda url, *_x, **_k: leidas.append(url) or {"quejas": [q]}
    lee = lambda de, url, n: g._leer_quejas([{"cuenta": de, "url": url, "quejas": n}])
    lee(a.cuenta.dir, "http://otra", 1)
    lee(a.cuenta.dir, "http://otra", 2)
    assert not g.quejas and len(leidas) == 2
    lee(k.dir, "http://suya", 1)
    assert [(x[0], x[1]["niega"], x[2]) for x in g.quejas.values()] == [(k.dir, "ab" * 32, "http://suya")]


@pytest.mark.parametrize("que", ["/recado", "/quejas", "/apuntes"])
def test_quien_entretiene_no_para_el_relevo(sitio, servidor, que, monkeypatch):  # noqa: F811
    """Un recado, una lista de quejas o una cadena que llegan a gotas, a la velocidad justa para que no se corten: mientras, cada equipo y cada mesa siguen pudiendo votar y contar los votos."""
    monkeypatch.setattr(rl, "cabe", lambda conf: 40 << 20)  # con el modelo de verdad es del orden de esto: a esa velocidad, diez minutos
    # `calla`: leer 150 quejas son 150 firmas que comprobar, y aquí las seis máquinas van en un solo proceso. Con dos segundos, a ratos parecía que la que manda callaba, y la cambiaban antes de tiempo.
    a = sitio.crear(repasar=0.5, segundos=0.5, relevo={"calla": 6.0, "turno": 1.0, "espera_larga": 60.0, "joven": 3})
    b, c = sitio.mesa("b", None, [a]), sitio.mesa("c", None, [a])
    es = sitio.equipos(a, 3)
    hasta(lambda: a.mesa.paso >= 6 and len(a.mesa.cad.veteranas()) == 3 and min(b.mesa.paso, c.mesa.paso) >= 5, "que todos tengan trabajo comprobado", 60)
    mala = Entretiene(sitio, servidor, a, que)
    k = mala.m.cuenta
    for x in (a, b, c):
        assert post(x.url, "/mesa", me.anuncio(k, a.mesa.conf["id"], mala.url), k, a.mesa.conf["id"])[0] == 200
    if que == "/recado":
        hasta(lambda: len(mala.abiertos) >= 3, "que los equipos se lo empiecen a bajar", 40)
    else:
        hasta(lambda: all(k.dir in e.linea.guia.mesas.por for e in es), "que la conozcan", 20)
        time.sleep(2)
    a.apagar()
    hasta(lambda: b.mesa.cad.mandato and c.mesa.cad.mandato, "que se elija a otra", 30)
    print(f"RELEVO con {que} a gotas: {hasta.tardo:.1f} s; recados pedidos: {len(mala.abiertos)}")
    assert len(mala.abiertos) <= 3 * ec.RECADOS
    antes = b.mesa.cad.paso
    hasta(lambda: b.mesa.cad.paso >= antes + 3, "que la carrera siga", 30)


def mesa_falsa(quien, cad, conf, miente):
    """Contesta a todo como si fuera una mesa, con lo que diga `miente()`. Sin la clave de nadie."""
    class Falsa(http.server.BaseHTTPRequestHandler):
        def log_message(self, *_):
            pass

        def do_POST(self):
            self.do_GET()

        def do_GET(self):
            reto = self.path.partition("reto=")[2].split("&")[0]
            h = {"carrera": conf["id"], "cuenta": quien.dir, "manda": cad().manda, "mandato": 0, "apuntes": len(cad().es), "ultimo": cad().ultimo, "paso": cad().paso, "fin": False, "dados": 0, "recibidos": 0,
                 "votado": 0, "quejas": 0, "lista": True, "anuncio": None, "mesas": [], "reto": reto, "ms": int(time.time() * 1000)} | miente()
            if self.path.startswith("/sobre"):
                x = GRANDE
            else:
                x = json.dumps(h | {"aportes": [cu.sha(GRANDE), *(f"{i:064x}" for i in range(500))], "firmada": quien.sellar("enjambre/cabeza", h)}).encode()
            self.send_response(200)
            self.send_header("Content-Length", str(len(x)))
            self.end_headers()
            self.wfile.write(x)
    return Falsa


GRANDE = b"x" * (3 << 20)


def test_una_cadena_a_gotas_no_para_el_relevo(sitio, servidor):  # noqa: F811
    """Contesta bien por dónde va, y la cadena y las quejas las da justo al ritmo que se perdona: mesas y equipos se las bajaban en el mismo hilo que vota y toma el mando, once minutos por página."""
    a, b, c, es = carrera(sitio, relevo={"calla": 2.0, "turno": 1.0})
    k, abiertas = cu.Cuenta.nueva(), []

    class Lenta(mesa_falsa(k, lambda: a.mesa.cad, a.mesa.conf, lambda: {"ultimo": cu.sha(str(time.time()).encode()), "apuntes": 10**6, "mandato": 10**6, "quejas": len(abiertas) + 1})):
        def do_GET(self):
            if not self.path.startswith(("/apuntes", "/quejas")):
                return super().do_GET()
            abiertas.append(self.path)
            self.send_response(200)
            self.send_header("Content-Length", str(1 << 24))
            self.end_headers()
            try:
                while True:
                    self.wfile.write(b" " * 60_000)
                    time.sleep(1)
            except OSError:
                pass
    url = servidor(http.server.ThreadingHTTPServer, Lenta)
    assert post(a.url, "/mesa", me.anuncio(k, a.mesa.conf["id"], url), k, a.mesa.conf["id"])[0] == 200
    hasta(lambda: len(abiertas) >= 6, "que mesas y equipos piquen", 30)
    antes = a.mesa.paso
    time.sleep(5)
    assert min(b.mesa.paso, c.mesa.paso) >= antes + 2, "las que siguen se han quedado atrás"
    assert releva(a, b, c, 30) < 20


def test_por_detras_nadie_quita_el_sitio_a_los_demas():
    """A cada mesa, una cosa a la vez; lo que llega tarde sirve después si nada ha cambiado; y aunque unas cuantas ocupen todos los sitios, las de quien tiene trabajo pasan."""
    d, suelta, hechas = me.PorDetras(), threading.Event(), []
    mesas = [{"url": f"u{i}", "cuenta": f"c{i}"} for i in range(30)]

    def lenta(h):
        hechas.append(h["url"])
        if h["url"] != "u29":
            suelta.wait(20)
        return h["url"] * 2
    t = time.monotonic()
    assert d.de(lenta, mesas[:29], 0.3, "a") == {} and len(hechas) == d.A_LA_VEZ
    assert d.de(lenta, mesas, 0.3, "a") == {} and len(hechas) == d.A_LA_VEZ
    assert d.de(lenta, mesas, 0.3, "a", {"c29"}) == {"u29": "u29u29"} and time.monotonic() - t < 3
    suelta.set()
    hasta(lambda: not d.pidiendo, "que acaben", 5)
    tarde = d.de(lenta, mesas[:3], 0.3, "a")
    assert tarde == {f"u{i}": f"u{i}u{i}" for i in range(3)} and len(hechas) == d.A_LA_VEZ + 1
    assert d.de(lenta, mesas[3:5], 2.0, "b") == {"u3": "u3u3", "u4": "u4u4"} and len(hechas) == d.A_LA_VEZ + 3  # con otra cadena, lo de antes ya no sirve: se pide otra vez
    for _ in range(2):  # y un fallo de los que nadie espera no la deja fuera para siempre
        assert isinstance(d.de(lambda h: h["nada"].x if "nada" in h else [].x, mesas[:1], 2.0, "c")["u0"], OSError)


@pytest.mark.parametrize("que", ["votado", "suplanta"])
def test_lo_que_dice_una_mesa_falsa_no_se_cree(sitio, servidor, que):  # noqa: F811
    """Fallo 5. Que ya se vota el mandato mil millones; que es la mesa de alguien con trabajo comprobado; que es la que manda y tiene cientos de aportes que ofrecer."""
    a = sitio.crear(repasar=0.5)
    b, c = sitio.mesa("b", None, [a]), sitio.mesa("c", None, [a])  # de quien no tiene equipo
    es = sitio.equipos(a, 4)
    hasta(lambda: a.mesa.paso >= 5 and len(a.mesa.cad.veteranas()) == 4, "que todos tengan trabajo comprobado", 60)
    quien = {}

    def miente():
        if que == "votado":
            return {"votado": 10**9, "lista": False}
        cad = b.mesa.cad
        azar = next((v for e in reversed(cad.es) if e.tipo == "paso" and (v := cad.azar.valor(e.c["ronda"]))), "")
        quien["n"] = quien.get("n", 0) + 1
        if quien["n"] % 2:
            return {"cuenta": a.cuenta.dir, "manda": a.cuenta.dir, "recibidos": 500, "lista": a.mesa.lista}
        return {"cuenta": min((e.cuenta.dir for e in es), key=lambda q: ca.suerte(azar, "mando", str(cad.mandato + 1), q))}
    k = cu.Cuenta.nueva()
    url = servidor(http.server.ThreadingHTTPServer, mesa_falsa(k, lambda: b.mesa.cad, a.mesa.conf, miente))
    assert post(a.url, "/mesa", me.anuncio(k, a.mesa.conf["id"], url), k, a.mesa.conf["id"])[0] == 200
    hasta(lambda: all(url in x.mesa.mesas.urls() for x in (b, c)), "que la conozcan")
    time.sleep(2)
    ocupa = lambda f: f.stat().st_size if f.exists() else 0
    with b.mesa.ojo, c.mesa.ojo:  # que no los mueva mientras se miran
        assert not any(ocupa(f) == len(GRANDE) for x in (b, c) for f in (x.mesa.dir / "aportes" / "previos").glob("*"))
    releva(a, b, c, 20)


def test_quien_pide_todo_y_no_hace_nada_no_para_la_carrera(sitio):  # noqa: F811
    """Fallo 6."""
    a = sitio.crear(repasar=0.5, huecos=60, plazo=300.0, silencio=30.0)
    es = sitio.equipos(a, 3)
    hasta(lambda: a.mesa.paso >= 5 and len(a.mesa.cad.veteranas()) == 3, "que todos tengan trabajo comprobado", 60)
    malo, para, ident = cu.Cuenta.nueva(), threading.Event(), a.mesa.conf["id"]

    def acapara():
        while not para.is_set():
            if post(a.url, "/huecos", {"cuantos": 256}, malo, ident)[0] != 200:
                time.sleep(0.02)
    for _ in range(3):
        threading.Thread(target=acapara, daemon=True).start()
    time.sleep(2)
    hizo = lambda: sum(q["huecos"] for q in a.mesa.cad.cuentas.values())
    antes, peor = hizo(), 0
    for _ in range(40):
        time.sleep(0.15)
        with a.mesa.ojo:
            peor = max(peor, sum(h["equipo"] == malo.dir and not h["hecho"] for h in a.mesa.repartidos[a.mesa.paso].values()))
    para.set()
    assert peor <= 40 and hizo() - antes > 40, (peor, hizo() - antes)
    assert all(e.is_alive() for e in es)


def test_ocho_cuentas_quietas_no_cierran_la_puerta(sitio, tmp_path):  # noqa: F811
    """Fallo 7. Desde cuatro redes, piden trabajo de vez en cuando y no entregan nada."""
    a = sitio.crear(repasar=0.5, silencio=30.0, relevo={"por_red": 2, "nuevas": 8})
    es = [rv.Equipo([a.url], tmp_path / f"b{i}", desde=f"127.0.{i + 1}.1") for i in range(3)]
    sitio.cosas += es
    for e in es:
        e.start()
    hasta(lambda: len(a.mesa.cad.veteranas()) == 3, "que los de antes tengan historia", 60)
    para = threading.Event()

    def ocupa(k, red):
        while not para.is_set():
            post(a.url, "/huecos", {"cuantos": 1}, k, a.mesa.conf["id"], desde=f"127.0.{red}.1")
            para.wait(0.7)
    for i in range(8):
        threading.Thread(target=ocupa, args=(cu.Cuenta.nueva(), 50 + i // 2), daemon=True).start()
    time.sleep(1)
    nuevo = rv.Equipo([a.url], tmp_path / "nuevo", desde="127.0.200.1")
    sitio.cosas.append(nuevo)
    nuevo.start()
    try:
        hasta(lambda: nuevo.cuenta.dir in a.mesa.cad.cuentas, "que entre alguien nuevo", 25)
    finally:
        para.set()


class Muda(rl.MesaRelevo):
    """Manda, y a quien le pide trabajo le contesta cualquier cosa."""
    desde, veces = 4, 0

    def pedir_huecos(self, nombre, cuantos):
        if self.paso < self.desde:
            return super().pedir_huecos(nombre, cuantos)
        self.veces += 1
        malas = [{}, [], {"fin": True, "paso": self.paso, "huecos": [], "repaso": None}, {"fin": 0, "huecos": 7}, {"fin": False, "paso": self.paso, "huecos": [{"j": 1, "i": 1}], "repaso": None, "huella": "x"},
                 {"fin": False, "paso": 10**9, "huecos": [], "repaso": {}, "huella": 3}]
        if self.veces % 8 > 5:
            raise rl.No(403 if self.veces % 8 == 6 else 410, "equipo fuera, o carrera acabada")
        return malas[self.veces % 8]


def test_lo_que_conteste_la_que_manda_no_tumba_a_nadie(sitio):  # noqa: F811
    """Fallo 15. Contesta cosas que no pueden ser: los equipos siguen en marcha, la cambian y acaban. Ella no se apaga: si el relevo le llega cuando ya casi ha acabado, vale su final, y lo copian las demás."""
    a = sitio.crear(pasos_max=20, repasar=0.5)
    a.apagar()
    a = sitio.mesa(sitio.carpeta, sitio.cuenta, clase=Muda)
    kb = cu.Cuenta.nueva()
    b = sitio.mesa("b", kb, [a])
    es = sitio.equipos(a, 3, [kb])
    hasta(lambda: a.mesa.veces > 8, "que conteste mal", 60)
    hasta(lambda: b.mesa.mando, "que la cambien", 30)
    acaban(es)
    hasta(lambda: b.mesa.fin, "que la otra también acabe", 30)
    assert b.mesa.cad.paso == 20 and all(e.resultado and "fuera" in e.resultado and not e.resultado["fuera"] for e in es), [e.resultado for e in es]


def test_la_clave_no_queda_a_la_vista(sitio, tmp_path):  # noqa: F811
    """Fallo 17. Sin --cuenta, y publicando la carpeta de encima, como en las máquinas alquiladas. Proceso de verdad."""
    a = sitio.crear()
    w, casa = tmp_path / "w" / "r", tmp_path / "casa"
    w.mkdir(parents=True)
    casa.mkdir()
    orden = [sys.executable, "-u", "-m", "enjambre.mesa", "seguir", "--de", a.url, "--carpeta", str(w / "e"), "--publica", str(w), "--puerto", "0", "--url", "http://127.0.0.1:1"]
    amb = os.environ | {"HOME": str(casa), "PYTHONDONTWRITEBYTECODE": "1"}
    p = subprocess.Popen(orden, cwd=MEJORA, env=amb, stdout=open(tmp_path / "m.txt", "w"), stderr=subprocess.STDOUT)
    try:
        dicho = hasta(lambda: "en el puerto" in (t := (tmp_path / "m.txt").read_text()) and t, "que arranque")
        puerto = dicho.split("en el puerto ")[1].split(":")[0]
        lista = [f["ruta"] for f in json.loads(urllib.request.urlopen(f"http://127.0.0.1:{puerto}/ficheros").read())["ficheros"]]
        assert "e/mesa.json" in lista and not [f for f in lista if "clave" in f]
    finally:
        p.kill()
        p.wait()
    assert not list((tmp_path / "w").rglob("*.clave")) and len(list(casa.rglob("*.clave"))) == 1
    (w / "otra.clave").write_text("1" * 64)
    assert not ventana.publico(w, "otra.clave")  # y aunque alguien la deje ahí, no se enseña
    r = subprocess.run([*orden, "--cuenta", str(w / "otra.clave")], cwd=MEJORA, env=amb, capture_output=True, text=True, timeout=60)
    assert r.returncode and "se publica" in r.stderr


def test_la_firma_de_una_peticion_no_vale_dos_veces_ni_en_otra_mesa(sitio):  # noqa: F811
    """Fallo 18. Quien la vea pasar no puede pedir trabajo en nombre de otro."""
    a = sitio.crear()
    b = sitio.mesa("b", None, [a])
    k, ident = cu.Cuenta.nueva(), a.mesa.conf["id"]
    ruta, cuerpo = f"/huecos?c={ident}", b'{"cuantos": 4}'
    try:
        h = k.cabeceras(ident, "POST", ruta, cuerpo, a.cuenta.dir)
    except TypeError:
        h = k.cabeceras(ident, "POST", ruta, cuerpo)
    dados = []
    for url in (a.url, a.url, a.url, b.url):
        try:
            dados.append(len(json.loads(urllib.request.urlopen(urllib.request.Request(url + ruta, cuerpo, h)).read())["huecos"]))
        except urllib.error.HTTPError as e:
            dados.append(e.code)
    assert dados == [4, 401, 401, 401]


# --- Lo que puede hacer la mesa que manda ---


def tramposa(sitio, clase, n=4, **k):  # noqa: F811
    """La misma carrera, con una mesa nuestra que hace trampas. Devuelve la mesa, las dos ajenas y los equipos."""
    a = sitio.crear(**{"repasar": 0.5} | k)
    a.apagar()
    a = sitio.mesa(sitio.carpeta, sitio.cuenta, clase=clase)
    kb, kc = cu.Cuenta.nueva(), cu.Cuenta.nueva()
    b, c = sitio.mesa("b", kb, [a]), sitio.mesa("c", kc, [a])
    return a, b, c, sitio.equipos(a, n, [kb, kc])


class Niega(rl.MesaRelevo):
    """No quiere a una cuenta: le dice que llega tarde, o que no hay trabajo. No firma nada que lo pruebe."""
    a_quien, que = "", ""

    def recibir_aporte(self, f, b):
        cab, _ = pq.abrir_sobre(b)
        if self.que == "tarde" and cab["equipo"] == self.a_quien and self.paso >= 4:
            raise rl.No(409, f"tarde: era del paso {cab['paso']} y va por el {self.paso}")
        return super().recibir_aporte(f, b)

    def pedir_huecos(self, nombre, cuantos):
        return super().pedir_huecos(nombre, 0 if self.que == "sin trabajo" and nombre == self.a_quien and self.paso >= 4 else cuantos)


@pytest.mark.parametrize("que", ["tarde", "sin trabajo"])
def test_la_que_manda_no_puede_dejar_fuera_a_nadie(sitio, que):  # noqa: F811
    """Fallo 8."""
    # Lo que la mesa dice que llega tarde sirve de prueba hasta que caduca de verdad. Con seis pasos de medio segundo eran 3 segundos, y las quejas se leen cada segundo y medio: el 31 de diciembre de 2026, en GitHub, a dos de
    # los cuatro no les dio tiempo, y con dos votos, que son la mitad justa, no se cambia de mesa. En una carrera son tres pasos de un cuarto de hora, 45 minutos, y las quejas se leen cada 15 segundos.
    a, b, c, es = tramposa(sitio, Niega, atraso=40 if que == "tarde" else 6, relevo={"calla": 3.0, "turno": 2.0})
    v = es[2]
    a.mesa.a_quien, a.mesa.que = v.cuenta.dir, que
    hasta(lambda: a.mesa.paso >= 5, "unos pasos")
    if que == "tarde":  # cada equipo se lo lleva, ve que no, y espera a que se cierre el paso por si hay un motivo: unos pocos pasos
        hasta(lambda: b.mesa.cad.mandato and c.mesa.cad.mandato, "que la cambien", 60)
        assert "no admite" in next(e for e in b.mesa.cad.es if e.tipo == "relevo").c["motivo"]
    desde = b.mesa.cad.paso
    pasos = lambda: {e.c["paso"] for e in b.mesa.cad.es if e.tipo == "paso" for x in e.c["aportes"] if x["cuenta"] == v.cuenta.dir and e.c["paso"] >= desde}
    hasta(lambda: len(pasos()) >= 6, "que lo suyo vuelva a entrar", 40)


@pytest.mark.parametrize("llega", [0, 2])
def test_una_queja_se_da_por_mirada_cuando_llega_su_prueba(monkeypatch, llega):
    """Si se corta, se pide otra vez. Y una mesa que dice guardar algo y no lo da nunca no ocupa la cola: cada intento cuenta en los tres de su clase, y no se le pide más hasta otro rato de la carrera. Lo de quien trabaja
    va aparte, y pasa delante."""
    pedidas, algo = [], pq.sobre({"ruta": "/aporte", "f": "0x"}, b"lo que no le admiten")

    def hablar(url, *_, **_k):
        if url not in ("http://suya", "http://mala"):  # un hilo que queda de otra prueba
            raise ConnectionError("aquí no hay nadie")
        pedidas.append(url)
        if url == "http://suya" and pedidas.count(url) == llega:
            return algo
        raise ConnectionError("se ha cortado")
    monkeypatch.setattr(me, "hablar", hablar)
    monkeypatch.setattr(ec.threading, "Thread", lambda target, args, daemon: SimpleNamespace(start=lambda: target(*args)))
    k, nadie = cu.Cuenta.nueva(), cu.Cuenta.nueva()
    g = object.__new__(ec.Guia)
    g.__dict__.update(cad=SimpleNamespace(mandato=0, paso=3, pesos=lambda: {k.dir: 5}), a={"segundos": 0.0}, r={"ventana": 30}, conf={"id": "c", "ajustes": {"respuestas": 1, "max_fichas": 8, "huecos": 4}, "formas": {}}, desde="", fio=set(),
                      trayendo=False, traidos=[], probados=((-1, -1), []), veces=Counter(), miradas=set(), fallidos={}, recados=None,
                      quejas={"q1": (nadie.dir, {"niega": "aa"}, "http://mala", "http://mala"), "q2": (k.dir, {"niega": cu.sha(b"lo que no le admiten")}, "http://suya", k.dir)})
    monkeypatch.setattr(rl, "cabe", lambda _c: 1000)
    g.recados = SimpleNamespace(dejar=lambda *x: dejados.append(x[1:]))
    dejados = []
    for _ in range(20):
        g._probar_recados()
    assert pedidas[0] == "http://suya" and Counter(pedidas) == {"http://suya": llega or 3, "http://mala": 3}
    assert g.miradas == ({"q2"} if llega else set()) and dejados == ([("/aporte", "0x", b"lo que no le admiten")] if llega else [])
    g.cad.paso = 31  # ha pasado un rato
    for _ in range(20):
        g._probar_recados()
    assert Counter(pedidas) == {"http://suya": llega or 6, "http://mala": 6}


def test_dos_aportes_no_pueden_llamarse_igual(tmp_path):
    """Fallo 9. Los nombres los ponía la mesa: con el mismo para todos los de una cuenta, cada uno pisaba al anterior y cobraba uno solo."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"desde": 0})
    conf = json.loads((carpeta / "mesa.json").read_text())
    cad, paso, _ = cadena_a_mano(conf, mesa)
    k = [cu.Cuenta.nueva() for _ in range(2)]
    uno, dos = paso(k).es[-1], paso(k).es[-1]
    antes = cad.hasta(1)
    viejo = next(x["nombre"] for x in uno.c["aportes"] if x["cuenta"] == k[0].dir)
    for nombre in (viejo, viejo.replace("000000-", "000001-", 1)):
        malo = dos.c | {"aportes": [x | {"nombre": nombre} if x["cuenta"] == k[0].dir else x for x in dos.c["aportes"]]}
        with pytest.raises(cu.Falsa, match="nombre"):
            antes.comprobar(ca.leer_apunte(mesa.sellar("enjambre/paso", malo)))


class Atrasada(rl.MesaRelevo):
    """Con el reloj un minuto atrasado, deja de publicar los sorteos de repasos: así un amigo puede inventarse lo que quiera. Si no publicara ninguno desde el principio, nadie tendría nada comprobado
    ni podría votar a otra: esa carrera se deja y se abre otra."""

    @property
    def honrada(self):
        return len(self.cad.veteranas()) < 4

    def _vista(self):
        return super()._vista() if self.honrada else (self.cad.copia(), [], [], [])

    def _cerrar(self, t):
        if self.honrada:
            return super()._cerrar(t)

        class Reloj:
            def __getattr__(self, n):
                return getattr(time, n)

            def time(self):
                return time.time() - 61
        rl.time, antes = Reloj(), rl.time
        try:
            super()._cerrar(t)
        finally:
            rl.time = antes


def test_con_el_reloj_atrasado_no_se_libra_nadie_de_los_repasos(sitio):  # noqa: F811
    """Fallo 10."""
    a, b, c, es = tramposa(sitio, Atrasada, pasos_max=40, relevo={"calla": 2.0})
    hasta(lambda: b.mesa.cad.mandato and c.mesa.cad.mandato, "que la cambien", 40)
    assert all(x["ms"] <= e.c["ms"] for m in (b, c) for e in m.mesa.cad.es if e.tipo == "paso" for x in e.c["aportes"] + e.c["espera"])


def test_un_aporte_no_puede_ser_de_despues_de_su_apunte(tmp_path):
    """Fallo 10, en la cadena: si lo fuera, quien lo hizo pudo conocer ya el azar de su repaso."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"desde": 0})
    conf = json.loads((carpeta / "mesa.json").read_text())
    cad, paso, _ = cadena_a_mano(conf, mesa)
    e = paso([cu.Cuenta.nueva()]).es[-1]
    x = e.c["aportes"][0]
    with pytest.raises(cu.Falsa, match="firmado después"):
        cad.hasta(0).comprobar(ca.leer_apunte(mesa.sellar("enjambre/paso", e.c | {"aportes": [x | {"ms": e.c["ms"] + 1}]})))


def test_nadie_declara_mas_ejercicios_de_los_repartidos(tmp_path):
    """Fallo 13a. La que manda firmaba para su propio equipo veinte mil ejercicios en un paso de doscientos, y se quedaba con todos los votos."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"desde": 0})
    conf = json.loads((carpeta / "mesa.json").read_text())
    cad, paso, _ = cadena_a_mano(conf, mesa)
    k = [cu.Cuenta.nueva() for _ in range(3)]
    paso(k)
    e = paso(k).es[-1]
    for js in (list(range(30000, 50000)), [500]):
        malo = e.c | {"aportes": [x | {"js": js, "utiles": 1} if x["cuenta"] == k[0].dir else x for x in e.c["aportes"]]}
        with pytest.raises(cu.Falsa, match="más ejercicios de los que se repartieron"):
            cad.hasta(1).comprobar(ca.leer_apunte(mesa.sellar("enjambre/paso", malo)))
    with pytest.raises(cu.Falsa, match="reparte"):
        cad.hasta(1).comprobar(ca.leer_apunte(mesa.sellar("enjambre/paso", e.c | {"repartidos": 50000})))


class Repite(rl.MesaRelevo):
    """Cierra un paso, mira qué azar sale y firma otro apunte distinto para el mismo paso."""
    ya = False

    def _cerrar(self, t):
        if self.ya or self.paso < 6:
            return super()._cerrar(t)
        guarda = [dict(x) for x in self.aportes], dict(self.abiertos), {p: {j: dict(h) for j, h in hs.items()} for p, hs in self.repartidos.items()}, list(self.dichos)
        super()._cerrar(t)
        n = len(self.cad.es)
        self.ojo.release()  # que las demás tengan tiempo de copiarlo
        time.sleep(1.5)
        self.ojo.acquire()
        self.ya, equipos = True, {q: x["visto"] for q, x in self.equipos.items()}
        self._rehacer(self.cad.es[:n - 1])
        for q, z in equipos.items():
            self._ficha(q)["visto"] = z
        self.aportes, self.abiertos, self.repartidos, self.dichos = [dict(x) for x in guarda[0]], dict(guarda[1]), guarda[2], guarda[3]
        self.vista_de = None
        super()._cerrar(t + 0.1)


def test_quien_firma_dos_apuntes_para_el_mismo_paso_no_sigue(sitio):  # noqa: F811
    """Fallo 16."""
    a, b, c, es = tramposa(sitio, Repite, pasos_max=40, relevo={"copia": 0.3, "calla": 4.0})
    hasta(lambda: b.mesa.cad.mandato and c.mesa.cad.mandato, "que la cambien", 40)
    motivo = next(e for e in b.mesa.cad.es if e.tipo == "relevo").c["motivo"]
    assert "dos apuntes" in motivo or "esconde" in motivo, motivo  # en el segundo puede faltar algo de lo que ya había dado recibo: se prueba por los dos lados


# --- Ramas inventadas, trabajo que no enseña y firmas repetidas ---


def test_una_rama_con_fechas_inventadas_no_gana(tmp_path):
    """Fallo 12. Un voto fechado dentro de miles de años borraba el trabajo reciente de todos."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "nuevas": 99, "desde": 0})
    conf = json.loads((carpeta / "mesa.json").read_text())
    k = [cu.Cuenta.nueva() for _ in range(8)]
    tronco, paso, _ = cadena_a_mano(conf, mesa)
    for _ in range(4):
        paso(k)
    n = len(tronco.es)
    buena, p, _ = cadena_a_mano(conf, mesa, tronco.hasta(n))
    for _ in range(10):
        p(k)
    malo, ultimo = k[0], tronco.es[-1]
    for siglos, dentro in ((10**14, True), (6000, True)):
        v = malo.sellar("enjambre/voto", {"v": 1, "carrera": conf["id"], "mandato": 1, "mesa": malo.dir, "anterior": ultimo.id, "motivo": "calla", "callada": 1e9, "ms": tronco.ms + siglos})
        e = ca.leer_apunte(malo.sellar("enjambre/relevo", {"v": 1, "carrera": conf["id"], "mandato": 1, "paso": tronco.paso, "anterior": ultimo.id, "votos": [v], "motivo": "", "ms": tronco.ms + 6000}))
        rama = tronco.hasta(n)
        try:
            rama.comprobar(e)
        except cu.Falsa:
            continue
        rama.sumar(e)
        assert not ca.mejor(buena, rama) and ca.mejor(rama, buena)


def test_las_ramas_escritas_a_solas_no_las_quieren_los_puestos():
    """Una cuenta sin trabajo, cinco que inventan, o las que trabajaron el primer día: con una rama escrita después se quedaban la carrera, y lo que se paga por ella."""
    p = subprocess.run([sys.executable, str(MEJORA.parent / "pruebas/ataques-31/ramas.py")], capture_output=True, text=True, timeout=90)
    assert p.returncode == 0 and p.stdout.count("se queda con la oficial") == 5, p.stdout + p.stderr


def test_si_la_mesa_cae_en_los_primeros_pasos_no_gana_quien_mas_diga(tmp_path):
    """Sin nada comprobado al separarse, las dos ramas empataban, y decidía lo que cada una contaba de sí misma."""
    p = subprocess.run([sys.executable, str(MEJORA.parent / "pruebas/ataques-31/empate.py")], capture_output=True, text=True, timeout=90)
    assert p.returncode == 0 and "CONSEGUIDO" not in p.stdout and p.stdout.count("el puesto se apaga") == 3, p.stdout + p.stderr


@pytest.mark.parametrize("cae", [False, True])
def test_acabada_la_carrera_nadie_le_cambia_el_final(tmp_path, cae):
    """Los honrados ya no firman nada, y quien se separaba tres pasos antes y se votaba después le ganaba a la oficial: ni esa semana ni la siguiente las cobraba nadie. `cae`: la mesa que abre se apaga
    de verdad a mitad, y la acaba otra que votaron los demás."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "nuevas": 99, "desde": 0, "hasta": int(time.time() * 1000) - 560_000})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(6)]
    buena, paso, relevo = cadena_a_mano(conf, mesa)
    manda, corte = mesa, 99
    while not buena.fin:
        if cae and buena.paso == 20:
            relevo(k[:3], k[0], ms=6000)  # con pocos: los demás aún no han votado
            manda, corte = k[0], len(buena.es) - 1
        paso([] if buena.solo_repasos else k, quien=manda, repasan=True, claves=k)
    n, fin = len(buena.es), buena.ms
    assert n > 30 and buena.es[-1].c["fin"] and not buena.es[-1].c["aportes"]
    peores = 0
    for desde in [*range(n - 8, n), *([corte] if cae else [])]:
        for tras in (5000, 6000, 30_000, 300_000):
            rama, p, r = cadena_a_mano(conf, mesa, buena.hasta(desde))
            try:
                r(k[5:], k[5], mandato=99, ms=max(tras, fin - rama.ms + 1000 if tras > 6000 else tras))
                while rama.ms + 1000 < conf["relevo"]["hasta"]:
                    p([] if rama.solo_repasos else k[5:], quien=k[5], repasan=True, claves=k)
            except cu.Falsa as x:
                assert "tenía que haber acabado" in str(x) or "faltan votos" in str(x)
                continue
            peores += 1
            assert not ca.mejor(buena, rama) and ca.mejor(rama, buena), (desde, tras)
    assert peores >= 3
    # Y un final distinto para cada puesto, que firme la propia mesa: todos acaban en el mismo.
    finales = [cadena_a_mano(conf, mesa, buena.hasta(n - 1)) for _ in range(5)]
    for i, (c, p, _) in enumerate(finales):
        p([], ms=1000 + i, quien=manda)
    mejores = {min(finales, key=lambda x: sum(ca.mejor(x[0], y[0]) for y in finales if y is not x))[0].ultimo}
    for c, *_ in finales:
        for d, *_ in finales:
            c = d if c is not d and ca.mejor(c, d) else c
        mejores.add(c.ultimo)
    assert len(mejores) == 1


def test_copiar_los_aportes_de_otros_no_da_su_apoyo(tmp_path):
    """Muerta la mesa y elegida otra por casi todos, el que faltaba escribía su rama y metía en ella los aportes de los demás, copiados de la buena: parecía que seguían con él."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "nuevas": 99, "desde": 0})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(6)]
    tronco, paso, _ = cadena_a_mano(conf, mesa)
    for _ in range(4):
        paso(k, repasan=True)
    n = len(tronco.es)
    buena, p, r = cadena_a_mano(conf, mesa, tronco.hasta(n))
    r(k[:5], k[0])
    for _ in range(8):
        p(k[:5], quien=k[0])
    mala, p, r = cadena_a_mano(conf, mesa, tronco.hasta(n))
    r(k[5:], k[5], mandato=99, ms=5000)
    for e in buena.es[n + 1:]:
        p(k[5:], quien=k[5], copiados=e.c["aportes"])
    assert not ca.mejor(buena, mala) and ca.mejor(mala, buena)


@pytest.mark.parametrize("votos", ["pocos", "guardados"])
def test_copiar_todo_lo_de_los_demas_no_los_deja_sin_apoyo(tmp_path, votos):
    """Lo que sale en las dos ramas no cuenta en ninguna, y copiarlo todo dejaba a los honrados solo con sus votos. «pocos»: la mesa cae y la releva una minoría; otra cuenta escribe después la suya.
    «guardados»: la votaron todos en un silencio corto, la mesa volvió, y ella saca el relevo treinta pasos más tarde. Un aporte lleva firmado el apunte que abrió su paso: en otra rama no está."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "nuevas": 99, "desde": 0})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(9)]
    tronco, paso, _ = cadena_a_mano(conf, mesa)
    for _ in range(4):
        paso(k, repasan=True, claves=k)
    n = len(tronco.es)
    buena, p, r = cadena_a_mano(conf, mesa, tronco.hasta(n))
    if votos == "pocos":
        r(k[:4], k[0], ms=5000)
    for _ in range(25):
        p(k[:8], quien=k[0] if votos == "pocos" else mesa, repasan=True, claves=k)
    mala, p, r = cadena_a_mano(conf, mesa, tronco.hasta(n))
    r(k[8:] if votos == "pocos" else k, k[8], mandato=99, ms=5000 if votos == "pocos" else 500)
    for e in (e for e in buena.es[n:] if e.tipo == "paso"):
        p(k[8:], quien=k[8], repasan=True, copiados=e.c["aportes"])  # los repasos que les toquen a los demás los apunta él, sin poder firmarlos
    comunes = {x["id"] for e in buena.es[n:] if e.tipo == "paso" for x in e.c["aportes"]}
    assert len(comunes) == 25 * 8 and comunes <= set(mala.ids)
    assert not ca.mejor(buena, mala) and ca.mejor(mala, buena)


def test_en_una_carrera_recien_abierta_no_manda_la_mayoria(tmp_path):
    """Con cinco cuentas en el primer paso, y tres honrados, se la quedaban en el acto."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"joven": 6, "espera_larga": 5.0, "nuevas": 99, "desde": 0})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(8)]
    cad, paso, _ = cadena_a_mano(conf, mesa)
    for cerrados in range(1, 7):
        paso(k, repasan=True)
        otra, _, relevo = cadena_a_mano(conf, mesa, cad.hasta(cerrados))
        if cerrados < 6:
            with pytest.raises(cu.Falsa, match="faltan votos"):
                relevo(k[:5], k[0])
            if not otra.comprobados():  # ni esperando: se abre otra
                with pytest.raises(cu.Falsa, match="faltan votos"):
                    relevo(k, k[0], ms=60_000)
                continue
            relevo(k[:5], k[0], ms=5000)
        else:
            relevo(k[:5], k[0])
        assert otra.es[-1].pocos == (cerrados < 6) and cerrados > 1


def test_una_mesa_encendida_no_deja_el_mando_a_una_minoria(sitio):  # noqa: F811
    """Sin nadie trabajando la cadena también calla. Una sola cuenta de tres, que lo sabe, se votaba a sí misma, y la mesa que mandaba se lo daba."""
    malo = cu.Cuenta.nueva()
    a = sitio.crear(repasar=1.0, relevo={"espera_larga": 3.0})
    b, x = sitio.mesa("b", de=[a]), sitio.mesa("x", malo, [a])
    es = sitio.equipos(a, 3, [malo])
    hasta(lambda: a.mesa.paso >= 5 and len(a.mesa.cad.veteranas()) == 3, "que todos tengan trabajo comprobado", 60)
    for e in es:
        e.matar()
    hasta(lambda: a.mesa.cad.callada(1000 * time.time()) > 3.5 and b.mesa.cad.ultimo == x.mesa.cad.ultimo == a.mesa.cad.ultimo, "que la cadena calle", 30)
    x.mesa._callada = lambda: 1e9  # la suya hace como que no oye a la que manda
    x.mesa.recibir_voto(malo.sellar("enjambre/voto", {"v": 1, "carrera": a.mesa.conf["id"], "mandato": 1, "mesa": malo.dir, "anterior": x.mesa.cad.ultimo, "motivo": "calla", "vales": [],
                                                      "ms": int(time.time() * 1000)}))
    hasta(lambda: x.mesa.cad.manda == malo.dir, "que se quede el mando en su rama")
    assert x.mesa.cad.es[-1].pocos
    x.mesa._anunciarse()
    time.sleep(4.0)
    assert a.mesa.mando and b.mesa.cad.manda == a.cuenta.dir


def test_una_mesa_relevada_no_se_queda_metiendo_lo_que_le_dieron_antes(tmp_path):
    """Le dan sus repasos, después votan todos a otra, y ella los mete en los pasos siguientes. Un repaso no lleva hora: si contara la del apunte que lo trae, parecería que siguen con ella."""
    # Se repasa todo: con el sorteo de siempre, 4 de cada 150 veces solo tocaba repasar a uno, y la prueba caía por la suerte de sus cuentas.
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, repasar=1.0, relevo={"espera_larga": 60.0, "nuevas": 99, "desde": 0})
    conf = json.loads((carpeta / "mesa.json").read_text())
    k = [cu.Cuenta.nueva() for _ in range(3)]  # con tres, lo repasan siempre al menos dos distintos: más de la mitad del trabajo
    tronco, p, _ = cadena_a_mano(conf, mesa)
    for _ in range(4):
        p(k, repasan=True)
    n = len(tronco.es)
    vieja, p, _ = cadena_a_mano(conf, mesa, tronco.hasta(n))
    p(k, ms=1000)
    p([], ms=60_000, repasan=True, claves=k)  # lo que le habían dado al empezar ese paso, un minuto después
    assert len({r["por"] for r in vieja.es[-1].c["repasos"]}) >= 2
    nueva, _, r = cadena_a_mano(conf, mesa, tronco.hasta(n))
    r(k, k[0], ms=5000)
    assert ca.mejor(vieja, nueva) and not ca.mejor(nueva, vieja)


def test_a_quien_acaba_de_llegar_no_lo_ata_la_primera_rama_que_ve(tmp_path):
    """No dejar una rama de la que uno se separó hace más de treinta apuntes es para lo que ha visto pasar. A un equipo nuevo le enseñaban antes la inventada, y ya no salía de ella."""
    from enjambre import equipo_cuenta as ec
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "nuevas": 99, "desde": 0})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(4)]
    tronco, paso, _ = cadena_a_mano(conf, mesa)
    for _ in range(3):
        paso(k, repasan=True)
    buena, p, _ = cadena_a_mano(conf, mesa, tronco.hasta(3))
    for _ in range(45):
        p(k)
    mala, p, r = cadena_a_mano(conf, mesa, tronco.hasta(3))
    r(k[:1], k[0], ms=5000)
    for _ in range(39):
        p(k[:1], quien=k[0])
    g = ec.Guia(conf, cu.Cuenta.nueva(), [])
    g.oigo = True
    for cad in (mala, buena, mala):
        n = ca.comun(g.cad, cad)
        g._al_dia({"cuenta": cad.manda}, g.cad, n, cad.es[n:])
        assert g.cad.ultimo == (mala if g.cad.mandato else buena).ultimo
    assert g.cad.ultimo == buena.ultimo


# --- Lo que se admite es lo que se apunta y lo que se paga ---


def rota(que):
    """Un aporte bien firmado y mal escrito: qué se le hace a la primera respuesta, a su ejercicio o a la cabeza entera."""
    def estropea(cab):
        g = cab["respuestas"][0]
        y = g["r"][0]
        {"sin e": lambda: g.pop("e"), "e es un número": lambda: g.update(e=7), "una clave de más": lambda: g.update(hola=1), "o no se entiende": lambda: g.update(o={"0": ["a"]}),
         "sin x": lambda: y.pop("x"), "x no existe": lambda: y.update(x="otra"), "ficha que es lista": lambda: y.update(f=[[1], 2, 3, 4]), "ficha negativa": lambda: y.update(f=[-1]),
         "ficha enorme": lambda: y.update(f=[1 << 31]), "ficha que es sí": lambda: y.update(f=[True]), "ficha con decimales": lambda: y.update(f=[1.0]), "demasiado larga": lambda: y.update(f=[1] * 9),
         "z no es una ficha": lambda: y.update(z="fin"), "clave de más en la respuesta": lambda: y.update(t=1), "nota 2": lambda: g.update(n=[2, 0]),
         "sin escritas": lambda: cab.pop("escritas"), "clave de más en la cabeza": lambda: cab.update(hola=1), "kl no es un número": lambda: cab.update(kl="0"), "kl infinito": lambda: cab.update(kl=1e400),
         "hueco con más cosas": lambda: cab["huecos"][0].update(k=1), "ocupa demasiado": lambda: cab.update(con="x" * 600_000)}[que]()
    return estropea


ROTAS = ["sin e", "e es un número", "una clave de más", "o no se entiende", "sin x", "x no existe", "ficha que es lista", "ficha negativa", "ficha enorme", "ficha que es sí", "ficha con decimales", "demasiado larga",
         "z no es una ficha", "clave de más en la respuesta", "nota 2", "sin escritas", "clave de más en la cabeza", "kl no es un número", "kl infinito", "ocupa demasiado", "hueco con más cosas"]


def test_un_aporte_mal_escrito_no_deja_sin_cobrar_a_los_demas(sitio, tmp_path):  # noqa: F811
    """Las mesas miraban unas cosas al admitirlo y los puestos otras al pagar. Con lo que le faltara, la carrera entera no cuadraba, y no cobraba nadie."""
    from enjambre import registros as rg
    a = sitio.crear(repasar=0.3)
    es = sitio.equipos(a, 2)
    hasta(lambda: a.mesa.paso >= 3 and len(a.mesa.cad.veteranas()) == 2, "que la carrera vaya sola", 60)
    cab, carga = pq.abrir_sobre(next((a.mesa.dir / "aportes").glob("*.sobre")).read_bytes())
    k, ident = cu.Cuenta.nueva(), a.mesa.conf["id"]
    for que in ROTAS:
        c = json.loads(json.dumps(cab)) | {"equipo": k.dir}
        rota(que)(c)
        b = pq.sobre(c, carga)
        with pytest.raises(cu.Falsa) as dice:
            rl.abrir_aporte(a.mesa.cad, b, k.firmar(a.mesa.cad.lo_firmado(cu.sha(b), cab["paso"])))
        assert not any(x in str(dice.value) for x in ("huecos no", "otra carrera", "no es de quien")) and (que != "ocupa demasiado" or que in str(dice.value)), (que, str(dice.value))
    for e in es:
        e.matar()
    time.sleep(0.5)
    a.apagar()
    # Y si una carrera de antes ya lleva uno, solo pierde quien lo firmó.
    rv.vocabulario(tmp_path / "v.json")
    mira = lambda: rg.comprobar(a.mesa.dir, vocabulario=tmp_path / "v.json", corrector="relevistas:corregir")
    assert mira()["malas"] == []
    notas = rg.Notas(a.mesa.conf, {x["id"]: x for x in rg.lineas(a.mesa.dir / "banco.jsonl")}, rg.Vocabulario(tmp_path / "v.json").texto, rv.corregir)
    x = next(x for e in a.mesa.cad.es for x in e.c["aportes"])
    f = a.mesa.dir / "respuestas" / x["nombre"].replace(".sobre", ".json")
    bueno = json.loads(f.read_bytes())
    assert rg._suyas(a.mesa.dir, x, notas)
    for que in [x for x in ROTAS if x not in ("sin escritas", "clave de más en la cabeza", "kl no es un número", "kl infinito", "ocupa demasiado")]:  # eso no hace falta para pagar
        c = json.loads(json.dumps(bueno))
        rota(que)(c)
        f.write_text(json.dumps(c))
        assert not rg._suyas(a.mesa.dir, x | {"resp": cu.sha(f.read_bytes())}, notas), que
    f.write_text("no es ni JSON")
    assert not rg._suyas(a.mesa.dir, x | {"resp": cu.sha(f.read_bytes())}, notas)
    with pytest.raises(cu.Falsa, match="no es lo que se entregó"):
        rg._suyas(a.mesa.dir, x, notas)


def test_un_repaso_que_no_cabe_en_un_apunte_no_para_la_carrera(sitio):  # noqa: F811
    """Con un gradiente de 1e-36 la razón salía de 1e36: se admitía, y después el paso no se podía cerrar. La mesa tiraba lo de todos y perdía el mando."""
    a = sitio.crear(pasos_max=14, repasar=1.0, segundos=0.8)
    es, armado, atascos, aparta = sitio.equipos(a, 4), [], [], a.mesa._apartar
    a.mesa._apartar = lambda: (atascos.append(a.mesa.paso), aparta())
    suyo = es[3].e.taller.repasar

    def veneno(cab):
        dice, g = suyo(cab)
        return dice, (g / np.abs(g).max() * 1e-36).astype(np.float32) if armado else g
    es[3].e.taller.repasar = veneno
    hasta(lambda: a.mesa.paso >= 5 and len(a.mesa.cad.veteranas()) == 4, "que todos tengan trabajo comprobado", 60)
    armado.append(1)
    hasta(lambda: a.mesa.fin, "el final", 60)
    rs = [r for e in a.mesa.cad.es for r in e.c["repasos"]]
    assert any(r["por"] == es[3].cuenta.dir and r["razon"] is None and not r["bien"] for r in rs), "no le ha tocado repasar nada"
    assert not atascos and not a.mesa.fallos


def test_un_mensaje_escrito_de_otra_forma_no_vale():
    """Python entiende cosas que Go no: con un apunte firmado así, las mesas seguían la carrera y los puestos ya no la podían leer ni pagar."""
    import base64
    k, o = cu.Cuenta.nueva(), {"a": 1.5, "b": "año", "c": [1, None]}
    bueno = k.sellar("enjambre/paso", o)
    assert cu.abrir(bueno, "enjambre/paso")[1:] == (k.dir, o)

    def sella(b, c=None, **mas):
        return {"t": "enjambre/paso", "c": c or base64.urlsafe_b64encode(b).decode().rstrip("="), "f": k.firmar(f"rv1/enjambre/paso\n{cu.sha(b)}")} | mas
    b = cu.linea(o).encode()
    assert cu.abrir(sella(b), "enjambre/paso")[1] == k.dir
    raros = [json.dumps(o, ensure_ascii=False).encode(), json.dumps(o, sort_keys=True, separators=(",", ":")).encode(), b'{"a":1.5,"a":1.5,"b":1}', b'{"a":NaN}', b'{"a":1e400}', b'{"b":1,"a":1}',
             b.decode().encode("utf-16"), b"\xef\xbb\xbf" + b, b'{"a":"\\ud800"}', b'{"a":"\xed\xa0\x80"}', b + b"\n", b"[1]"]
    corto = b'{"a":1}'  # sobran cuatro bits en la última letra: «R» dice lo mismo que «Q»
    assert cu.abrir(sella(corto), "enjambre/paso")[2] == {"a": 1} and sella(corto)["c"][-1] == "Q" and base64.b64decode(sella(corto)["c"][:-1] + "R==") == corto
    for x in [*map(sella, raros), sella(b, x=1), sella(corto, base64.b64encode(corto).decode()), sella(corto, sella(corto)["c"][:-1] + "R"),
              sella('{"a":"¿¿¿"}'.encode(), base64.b64encode('{"a":"¿¿¿"}'.encode()).decode().rstrip("="))]:
        with pytest.raises(cu.Falsa):
            cu.abrir(x, "enjambre/paso")


def test_lo_que_admiten_las_mesas_lo_bajan_los_puestos():
    """Sus topes están en Go. Si una mesa admite algo mayor, los puestos no lo pueden bajar y no pagan a nadie."""
    go = (MEJORA.parent / "interno/carreras/bajar.go").read_text(encoding="utf-8")
    assert "tope := 1<<20 + 256*k.conf.Respuestas*(8*k.conf.MaxFichas+64)" in go and "maxRespuesta = 32 << 20" in go
    assert "maxApunte = 16 << 20" in (MEJORA.parent / "interno/premios/registros.go").read_text(encoding="utf-8")
    a = json.loads((MEJORA / "datos/grande/de_serie.json").read_text())["ajustes"]
    assert ca.tope_escrito(ca.DE_UNA_VEZ, a) < (1 << 20) + 256 * a["respuestas"] * (8 * a["max_fichas"] + 64) and ca.MAYOR < 16 << 20
    # Lo honrado cabe: las fichas de este modelo tienen seis cifras como mucho.
    g = {"e": "gimnasio/" + "x" * 50, "n": [0] * a["respuestas"], "r": [{"f": [248_319] * a["max_fichas"], "x": "largo", "z": 248_319}] * a["respuestas"]}
    assert len(json.dumps(g, separators=(",", ":"))) + 1 < a["respuestas"] * (8 * a["max_fichas"] + 64)


def test_un_repaso_tampoco_se_puede_copiar(tmp_path):
    """Al final de una carrera solo se repasa, y los repasos cuentan como seguir en una rama. Copiados en la suya, quien se guardara los votos de un silencio de última hora se quedaba el final."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, repasar=1.0, relevo={"espera_larga": 5.0, "nuevas": 99, "desde": 0, "hasta": int(time.time() * 1000) - 570_000})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(6)]
    buena, paso, _ = cadena_a_mano(conf, mesa)
    while not buena.fin:
        paso([] if buena.solo_repasos else k, repasan=True, claves=k)
    ultimos = next(i for i in range(len(buena.es)) if buena.hasta(i).solo_repasos)
    for n in range(ultimos - 4, len(buena.es)):  # se separe donde se separe, también en el último
        mala, p, r = cadena_a_mano(conf, mesa, buena.hasta(n))
        r(k, k[5], mandato=99, ms=100)
        assert not any(mala.firmado(x) for e in buena.es[n + 1:] for x in e.c["repasos"])
        assert not ca.mejor(buena, mala) and ca.mejor(mala, buena), (n, ultimos)
    x = [x for e in buena.es for x in e.c["repasos"]][-1]
    assert buena.firmado(x) and not buena.firmado(x | {"paso": x["paso"] - 1}) and not buena.firmado({i: y for i, y in x.items() if i != "paso"})


def test_un_voto_enorme_no_deja_el_relevo_sin_cobrar(tmp_path):
    """Los votos van enteros en el apunte, y los puestos no leen los de más de 16 MB: con uno bastaba para que la carrera no la pudieran seguir."""
    k, ident = cu.Cuenta.nueva(), "0" * 64
    voto = {"v": 1, "carrera": ident, "mandato": 1, "mesa": k.dir, "anterior": ident, "ms": 1, "vales": [["x" * 100] * 8]}
    assert ca.leer_voto(k.sellar("enjambre/voto", voto))[0] == k.dir
    with pytest.raises(cu.Falsa, match="demasiado grande"):
        ca.leer_voto(k.sellar("enjambre/voto", voto | {"vales": ["x" * 100_000]}))
    with pytest.raises(cu.Falsa, match="demasiado grande"):
        ca.leer_apunte(k.sellar("enjambre/relevo", {"v": 1, "votos": ["x" * (16 << 20)]}))


def test_una_rama_con_firmas_de_otros_no_vale(tmp_path):
    """A los puestos les llega solo la cadena. Una mesa podía apuntar trabajo a nombre de quien quisiera, y no se veía hasta ir a pagar: entonces no cuadraba nada."""
    from premios import ramas
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "nuevas": 99, "desde": 0})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(4)]
    tronco, paso, _ = cadena_a_mano(conf, mesa)
    for _ in range(4):
        paso(k, repasan=True)

    def rama(f, n, quienes, **mas):
        cad, p, _ = cadena_a_mano(conf, mesa, tronco.hasta(n))
        for _ in range(3):
            p(quienes, **mas)
        (tmp_path / f).write_text("".join(cu.linea(e.s) + "\n" for e in cad.es))
        return tmp_path / f

    class Ajena(cu.Cuenta):
        firmar = lambda self, texto: mesa.firmar(texto)
    falsas = [Ajena(x._d) for x in k]
    buena, mala = rama("buena", 3, k[:3], ms=1100), rama("mala", 3, falsas, ms=1200)
    assert ramas.elegir(conf, mala, buena) == {"mejor": "otra", "valen": [False, True]} and ramas.elegir(conf, buena, mala) == {"mejor": "una", "valen": [True, False]}


def test_echar_a_alguien_no_hace_volver_al_principio(sitio):  # noqa: F811
    """Cada cuenta que se dejaba echar obligaba a todas las mesas a dar la carrera entera otra vez, aunque lo suyo no hubiera contado nunca: al final de una semana, un cuarto de hora."""
    a = sitio.crear(repasar=1.0, segundos=0.6, copia_cada=3)
    b = sitio.mesa("b", de=[a])
    es = sitio.equipos(a, 4)
    q, m = es[0].cuenta.dir, a.mesa
    hasta(lambda: m.paso >= 7 and len(m.cad.veteranas()) == 4, "que todos tengan trabajo comprobado", 90)
    tarde, = sitio.equipos(a, 1)
    cuenta = lambda: next((e.c["paso"] for e in m.cad.es for x in e.c["aportes"] if x["cuenta"] == tarde.cuenta.dir and x["peso"]), None)
    hasta(lambda: cuenta() and m.paso > cuenta() + 1, "que cuente lo de otro que llega después", 60)
    with m.ojo:  # quitar lo suyo desde la marca de antes de que entrara da lo mismo que desde el principio
        antes, m._suceso, pasos = (m.x, m.opt), lambda *_, **__: None, []
        dado, m._deshacer = m._deshacer, lambda quien, desde=0, *z: (pasos.append(len(m.historia) - desde), dado(quien, desde, *z))
        m._quitar_lo_de([tarde.cuenta.dir], {})
        marca, m.x, m.opt = m.x, *antes
        m._deshacer(tarde.cuenta.dir)
        assert np.array_equal(marca, m.x) and not np.array_equal(marca, antes[0]) and 0 < pasos[0] < 9 and pasos[1] == len(m.historia), pasos
        m.x, m.opt = antes
        del m._suceso, m._deshacer
    nuevo, = sitio.equipos(a, 1, mentira=1.0)  # miente desde el principio: lo suyo no llega a contar
    hasta(lambda: a.mesa.cad.fuera(nuevo.cuenta.dir), "que echen al nuevo", 60)
    es[0].e.taller.mentira = 1.0  # y uno de los de siempre empieza a mentir
    hasta(lambda: a.mesa.cad.fuera(q), "que echen al de siempre", 60)
    hasta(lambda: b.mesa.cad.fuera(q), "que la otra también", 30)
    for x in (a, b):
        dados = [s for s in map(json.loads, (x.mesa.dir / "sucesos.jsonl").read_text().splitlines()) if s["que"] == "deshecho"]
        assert [s["equipo"] for s in dados] == [q] and 0 < dados[0]["pasos"] < 3 * 3, dados
    # Una que llega después, y la da entera de nuevo, sale igual.
    for e in [*es, tarde]:
        e.matar()
    c, paso = sitio.mesa("c", de=[a]), m.paso - 1
    hasta(lambda: min(x.mesa.paso for x in (b, c)) > paso, "que la que llega tarde la alcance", 90)
    assert not b.mesa.malos and not c.mesa.malos and b.mesa.cad.es[paso].id == c.mesa.cad.es[paso].id == m.cad.es[paso].id


def test_lo_que_no_ensena_no_da_votos(tmp_path):
    """Fallo 13b. Contestar cada ejercicio con una letra: sin gradiente que comparar, los honrados decían que estaba bien, y se quedaba con casi todos los votos."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"desde": 0, "nuevas": 99}, repasar=0.0)
    conf = json.loads((carpeta / "mesa.json").read_text())
    cad, _, _ = cadena_a_mano(conf, mesa)
    vago, honrado = cu.Cuenta.nueva(), cu.Cuenta.nueva()
    for _ in range(3):
        hora, xs = (cad.ms + 1000) if cad.es else int(time.time() * 1000) - 60_000, []
        for k, js, utiles in ((vago, range(100), 0), (honrado, range(100, 104), 4)):
            i = cu.sha(f"{cad.paso}{k.dir}".encode())
            xs.append({"id": i, "cuenta": k.dir, "nombre": f"{cad.paso:06d}-{k.dir}-{hora:013d}{int(i[:8], 16) % 100000:05d}.sobre", "f": "0x", "paso": cad.paso, "js": list(js), "mv": 0, "posiciones": utiles,
                       "utiles": utiles, "fichas": 10 * utiles, "resp": "0" * 64, "ms": hora, "peso": 1.0, "factor": 1.0})
        cad.sumar(ca.leer_apunte(mesa.sellar("enjambre/paso", {
            "v": 1, "carrera": conf["id"], "mandato": 0, "paso": cad.paso, "anterior": cad.ultimo, "ms": hora, "segundos": 1.0, "usados": cad.usados + 1, "azar": [], "ronda": cad.azar.tras(hora), "repasos": [],
            "fuera": [], "aportes": xs, "espera": [], "base": cad.base, "repartidos": 104, "lr": 1.0, "k": 1.0, "norma": 1.0, "cambio": "0" * 64, "huella": "0" * 64, "fin": False})))
    p = cad.pesos()
    assert p.get(honrado.dir, 0) > p.get(vago.dir, 0) == 0


# --- Compinchados ---


def test_solo_repasa_quien_sale_en_el_sorteo(tmp_path):
    """Fallo 11. Valía el primero que llegara, así que un amigo avalaba siempre a otro. Y con un solo voto en contra se podía echar a un honrado."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, repasar=1.0, relevo={"desde": 0, "nuevas": 99})
    conf = json.loads((carpeta / "mesa.json").read_text())
    cad, paso, _ = cadena_a_mano(conf, mesa)
    k = [cu.Cuenta.nueva() for _ in range(6)]
    paso(k)
    cad.sortear([[cad.sin_sortear[0][0], "ab" * 32]])
    assert len(cad.juicios) == 6
    for i, j in cad.juicios.items():
        assert [q.dir for q in k if cad.puede_repasar(i, q.dir)] == j["orden"][:1] and j["cuenta"] not in j["orden"]
    i, j = next(iter(cad.juicios.items()))
    voto = {"id": "1" * 64, "de": i, "por": j["orden"][0], "bien": False, "paso": cad.paso}
    for paso in (None, -1, cad.paso + 1, "0"):
        with pytest.raises(cu.Falsa, match="en qué paso se hizo"):
            cad.copia().votar_repaso(voto | {"paso": paso}, 99)
    assert not cad.votar_repaso(voto, 99) and not cad.fuera(j["cuenta"]), "uno solo no echa a nadie"
    assert not any(cad.puede_repasar(i, q.dir) for q in k), "quién desempata lo dice otro sorteo, que aún no ha salido"


def test_la_queja_verdadera_vale_aunque_sea_de_quien_no_tiene_equipo(sitio):  # noqa: F811
    """Fallo 14a y 14c. Las mesas que siguen no trabajan, así que su palabra no pesa nada, y el buzón está lleno de quejas de cuentas inventadas. Cada equipo rehace el paso y lo ve."""
    a = sitio.crear(pasos_max=60, repasar=0.5, segundos=1.0, relevo={"copia": 0.3, "calla": 3.0, "turno": 3.0})
    a.apagar()
    a = sitio.mesa(sitio.carpeta, sitio.cuenta, clase=Cambia)
    b, c = sitio.mesa("b", None, [a]), sitio.mesa("c", None, [a])
    es = sitio.equipos(a, 3)
    hasta(lambda: b.mesa.mesas.url(c.cuenta.dir) and a.mesa.paso >= 1, "que se conozcan")
    ident = a.mesa.conf["id"]
    for _ in range(25):
        nadie = cu.Cuenta.nueva()
        for i in range(20):
            q = nadie.sellar("enjambre/queja", {"v": 1, "carrera": ident, "mandato": 0, "contra": a.cuenta.dir, "motivo": f"porque sí {i}"} | ({"apunte": f"{i:064x}"} if i % 2 else {}))
            post(a.url, "/queja", q, nadie, ident)
            if a.mesa.paso >= 5:
                break
    hasta(lambda: b.mesa.cad.mandato and c.mesa.cad.mandato, "que la cambien", 60)
    assert next(e for e in b.mesa.cad.es if e.tipo == "relevo").c["motivo"] == "un paso no cuadra"
    assert all(e.is_alive() for e in es)


def test_una_calumnia_no_da_el_mando(sitio):  # noqa: F811
    """Fallo 14b. Dos mesas sin equipo dan la razón a la nuestra, y una con equipo miente: nadie la cree sin mirarlo."""
    a = sitio.crear(repasar=0.5, segundos=0.8, relevo={"calla": 2.0, "espera_larga": 60.0})
    malo = cu.Cuenta.nueva()
    b, c, m = sitio.mesa("b", None, [a]), sitio.mesa("c", None, [a]), sitio.mesa("malo", malo, [a])
    es = sitio.equipos(a, 4, [malo])
    hasta(lambda: a.mesa.paso >= 6 and len(a.mesa.cad.veteranas()) == 4 and m.mesa.paso >= 5, "que todos tengan trabajo comprobado", 60)
    m.mesa._uno_mas = lambda *_: None  # su mesa se para en un paso bueno, y dice que el siguiente no cuadra
    time.sleep(1)
    n = len(m.mesa.cad.es)
    hasta(lambda: len(a.mesa.cad.es) > n and all(n < len(x.mesa.cad.es) for x in (b, c)), "un paso más")
    q = malo.sellar("enjambre/queja", {"v": 1, "carrera": a.mesa.conf["id"], "mandato": 0, "contra": a.cuenta.dir, "motivo": "porque sí", "apunte": a.mesa.cad.es[n].id, "paso": a.mesa.cad.es[n].c["paso"]})
    for x in (a, b, c, m):
        post(x.url, "/queja", q, malo, a.mesa.conf["id"])
    antes = a.mesa.paso
    time.sleep(6)
    assert {x.mesa.cad.manda for x in (a, b, c)} == {a.cuenta.dir} and a.mesa.paso > antes
    hasta(lambda: all(e.linea.guia.miradas for e in es[1:]), "que cada uno lo mire", 30)
    assert not a.mesa.cad.mandato


def test_el_buzon_guarda_las_ultimas_quejas_de_cada_uno(sitio):  # noqa: F811
    """Fallo 8, lo que quedaba: con las tres primeras, si nadie llegaba a tiempo a comprobarlas ya no cabía ninguna más."""
    a = sitio.crear()
    k, ident = cu.Cuenta.nueva(), a.mesa.conf["id"]
    q = [k.sellar("enjambre/queja", {"v": 1, "carrera": ident, "mandato": 0, "contra": a.cuenta.dir, "motivo": "no admite algo", "niega": f"{i:064x}"}) for i in range(5)]
    assert [json.loads(post(a.url, "/queja", x, k, ident)[1])["nueva"] for x in q] == [True] * 5
    assert [x["c"]["niega"] for x in a.mesa.quejas.values()] == [f"{i:064x}" for i in (2, 3, 4)] and a.mesa.van_quejas == 5
    assert not (a.mesa.dir / "quejas.jsonl").exists()


def test_lo_hecho_con_el_anadido_de_otra_rama_no_se_admite(sitio, tmp_path):  # noqa: F811
    """Pasó el 30-12-2026: tras un relevo entraba lo que un equipo había hecho, con huecos suyos, sobre un paso que la mesa nueva rehízo. Al repasarlo no cuadraba, y se echaba a un honrado."""
    a = sitio.crear(repasar=0.5)
    sitio.equipos(a, 2)
    e = rv.Equipo([a.url], tmp_path / "x", tarda=0.0)
    sitio.cosas.append(e)
    k, l, eq_ = e.cuenta, e.linea, e.e
    e.start()
    hasta(lambda: l.guia.con_historia() and a.mesa.paso >= 4, "que tenga historia", 40)
    e.e.parar.set()
    e.join(20)
    # De un paso en el que ya no esté: si la mesa se retrasó en el último, se cogió él los huecos que le tocan, y a esto le contesta que ya están hechos. Pasó en GitHub el 1 de enero de 2027.
    ultimo = a.mesa.cad.paso
    hasta(lambda: a.mesa.cad.paso > ultimo, "otro paso")
    p, cad = a.mesa.cad.paso, a.mesa.cad
    js = list(ca.propios(cad.carrera, k.dir, p))[:2]

    def manda(con):
        cab, g = rv.TallerFalso.resolver(eq_.taller, p, [{"j": j, "i": cad.bases[p] + j} for j in js])
        c = pq.empaquetar(g, 8)
        x = pq.sobre(cab | {"carrera": cad.carrera, "equipo": k.dir, "gradiente": cu.sha(c), "ms": int(time.time() * 1000), "vale": "propio", "bytes": len(c)} | con, c)
        return post(a.url, "/aporte", pq.sobre({"f": k.firmar(cad.lo_firmado(cu.sha(x), p))}, x), k, cad.carrera)
    for con in ({}, {"con": "0" * 64}, {"con": cad.huellas[p - 1]}):
        assert manda(con)[0] == 400, con
    assert manda({"con": cad.huellas[p]})[0] == 200


def test_un_no_vale_aunque_las_demas_no_contesten(sitio, tmp_path):  # noqa: F811
    """Pasó el 30-12-2026: la mesa viva decía que no tenía un aporte, la muerta no contestaba, y el equipo se quedaba insistiendo un cuarto de hora."""
    a = sitio.crear()
    e = rv.Equipo([a.url, "http://127.0.0.1:9"], tmp_path / "x")
    e.linea.empezar(a.mesa.conf, print)
    t = time.monotonic()
    with pytest.raises(eq.Rechazado, match="404"):
        e.linea.pedir("GET", f"/sobre?id={'0' * 64}")
    assert time.monotonic() - t < 5


def test_un_lote_que_no_se_puede_firmar_no_para_al_equipo(sitio, tmp_path):  # noqa: F811
    """Pasó el 31-12-2026: un lote que tardó demasiado no encontraba su reparto, el hilo que entrega se moría y el equipo se quedaba parado para siempre."""
    a = sitio.crear()
    e = rv.Equipo([a.url], tmp_path / "x")
    sitio.cosas.append(e)
    e.e.subidor.start()
    e.e.subidor.cola.put(pq.sobre({"paso": 0, "huecos": [{"j": 0, "i": 0}]}))
    e.e.subidor.cola.put(b"cualquier cosa")
    e.e.subidor.cola.join()
    assert e.e.subidor.is_alive() and e.e.subidor.perdidos == 2
    r = e.linea.json("POST", "/huecos", {"cuantos": 2})
    e.e._poner(r["paso"], r["huella"])
    cab, g = e.e.taller.resolver(r["paso"], r["huecos"])
    e.e.subidor.cola.put(pq.sobre(cab | {"bytes": 0}, pq.empaquetar(g, 8)))
    e.e.subidor.cola.join()
    assert len(e.e.mios) == 1 and next(iter(e.e.mios.values()))["acuse"]


class CadenaFalsa:
    """Lo que mira `_sitio` de una cadena: tantas cuentas con historia, y nada más."""
    repasa, esperan, juicios = True, {}, {}

    def __init__(self, veteranas):
        self.cuentas = {f"vieja{i}": {"buenos": 1} for i in range(veteranas)}

    def fuera(self, q):
        return ""

    def tope_nuevas(self):
        return max(8, len(self.cuentas) // 2)

    def a_prueba(self, q):
        return False


def test_un_barrio_entero_detras_de_una_misma_direccion(sitio):  # noqa: F811
    """Veinticinco personas que comparten dirección de internet. Entraban de dos en dos, cada dos pasos o tres y en cualquier orden: con pasos de un cuarto de hora, la última esperaba seis horas."""
    a = sitio.crear(silencio=30.0, relevo={"por_red": 2, "nuevas": 8})
    m, dentro = a.mesa, lambda red: [q for q in m.estrenos if q.startswith(red)]
    a.apagar()

    def pide(q):
        """La red de cada cuenta es su primera letra."""
        m.viene.ip = f"{ord(q[0])}.1.1.1"
        try:
            m._sitio(q)
        except rl.No as e:
            assert e.codigo == 429
            return False
        return True

    def de_nuevo(veteranas):
        d = CadenaFalsa(veteranas)
        m.estrenos, m.cola, m.plantones, m._vista = {}, {}, {}, lambda: (d,)
        return d
    barrio = [f"b{i:02d}" for i in range(25)]
    # La red ya es grande: caben todas a la vez, y todavía queda sitio para otros.
    de_nuevo(100)
    assert all(map(pide, barrio)) and all(map(pide, [f"{r}0" for r in "cdefghijklmnopqrstuvwxy"]))
    # Cuatro barrios a la vez: uno coge la mitad, y los demás lo que queda menos la cuarta parte, que es para quien llegue después.
    de_nuevo(100)
    son = [sum(map(pide, [f"{r}{i:02d}" for i in range(25)])) for r in "bcde"]
    assert son[0] == 25 and 40 <= sum(son) <= 45 and min(son) >= 2 and pide("f0") and pide("g0"), son
    # La red acaba de empezar: la mitad de los ocho sitios, y la otra mitad es para los demás, lleguen cuando lleguen.
    d = de_nuevo(0)
    assert [q for q in barrio if pide(q)] == barrio[:4] and not any(map(pide, barrio[4:]))
    assert pide("c0") and pide("c1") and not pide("c2") and pide("d0") and pide("e0") and not pide("f0")
    # Se comprueba lo de esas cuatro, y quedan cuatro sitios. Uno es para la f, que espera. Del barrio entran las que llegaron antes, aunque pregunten las últimas.
    d.cuentas |= {q: {"buenos": 1} for q in barrio[:4]}
    assert [q for q in reversed(barrio[4:]) if pide(q)][::-1] == barrio[4:6] == sorted(dentro("b")) and pide("f0")
    # Quien tiene un lote entre manos no pide otro en minutos, y avisa de que sigue ahí. Conserva su sitio: si no, entrarían más de los que caben en el paso, y se tiraría lo que hicieran.
    de_nuevo(0)
    assert all(map(pide, [f"{r}{i}" for r in "bcde" for i in range(2)])) and not pide("f0")
    for q, x in m.estrenos.items():
        x["visto"] -= 100 * m.a["silencio"]
        m.equipos[q] = {"visto": time.monotonic()}
    assert not pide("f0") and len(m.estrenos) == 8
    m.equipos["b0"]["visto"] = -1e9
    assert pide("f0") and not pide("g0"), "el de quien se ha ido, no"
    # Primero van las dos primeras de cada dirección: mil de una no tapan a nadie.
    de_nuevo(0)
    assert sum(map(pide, [f"b{i}" for i in range(1000)])) == 4 and all(map(pide, ("c0", "d0", "e0", "f0"))) and not pide("g0")


def test_a_quien_espera_turno_se_le_dice_y_no_pregunta_cada_segundo():
    """Ponía «me pongo al día con los demás» durante toda la cola, y cada uno preguntaba cada segundo y medio: con cien esperando, la mesa gastaba en decir que no medio procesador. Y que espere es contestar: no es
    una mesa que no da trabajo, aunque lleve así mucho rato."""
    fases, esperas = [], []
    cad = SimpleNamespace(solo_repasos=False, fin=False, manda="m", es=[1])

    def pedir(*_, **__):
        raise eq.Rechazado(429, "espera tu turno")
    x = SimpleNamespace(guia=SimpleNamespace(repaso=lambda: None, cad=cad, tramposas=set(), con_historia=lambda: False), pedir=pedir, _reparto=dict, _propios=lambda n: None, conf={"ajustes": {"segundos": 900.0}},
                        estado=SimpleNamespace(fase=lambda *a: fases.append(a)), parar=SimpleNamespace(wait=esperas.append), sin_trabajo=-1000.0)
    x._me_da = lambda si: ec.LineaCuenta._me_da(x, si)
    with pytest.raises(eq.Rechazado):
        ec.LineaCuenta._huecos(x, 3)
    assert fases == [("esperando", "turno")] and esperas == [15.0] and x.guia.en_cola


def test_a_quien_va_por_detras_no_le_parece_que_la_que_manda_mienta():
    """Con cien equipos nuevos de golpe, la mesa les decía «ahora no» a casi todo. Iban por detrás, les parecía que la mesa mentía al decir por dónde iba, votaban contra ella y se quedaban parados."""
    def reparto(paso, fin, dijo):
        g = SimpleNamespace(cad=SimpleNamespace(paso=5, fin=False, es=[1]), no_valen=0, dijo=(-1e9, 0, False))
        g.mirar = lambda: dijo and setattr(g, "dijo", (time.monotonic(), *dijo))
        with pytest.raises(eq.Rechazado) as e:
            ec.LineaCuenta._reparto(SimpleNamespace(guia=g), {"fin": fin, "huecos": [], "paso": paso})
        return e.value.codigo, g.no_valen
    assert reparto(7, False, (7, False)) == (503, 0), "lo firma también: voy yo por detrás"
    assert reparto(7, False, None) == (503, 0), "no consigo oírla: si sigue así, para mí calla"
    assert reparto(5, True, (6, True)) == (503, 0), "ha acabado, y aún no me ha llegado"
    assert reparto(7, False, (5, False)) == (409, 1), "a mí me dice una cosa y firma otra"
    assert reparto(10**9, False, (6, False)) == (409, 1) and reparto(5, True, (5, False)) == (409, 1)


def test_que_no_le_de_tiempo_a_nada_no_es_negarse_a_lo_mio(monkeypatch):
    """Detrás de una dirección con muchos equipos, casi todo son «ahora no». Que también lo sea lo que dejo no dice nada; si solo es eso, sí."""
    monkeypatch.setattr(rl, "pega", lambda *_: "")

    def niega(frenado, vueltas):
        r, cad = rl.Recados(), SimpleNamespace(mandato=0, paso=0, ids={}, repasados=set(), manda="m")
        assert not r.dejar(cad, "/aporte", "f", pq.sobre({"equipo": "0x1"}, b""))

        def mandar(*_):
            raise eq.Rechazado(429, ventana.SEGUIDAS)
        for cad.paso in range(3):
            for _ in range(vueltas):
                if r.pasar(cad, mandar, frenado=frenado):
                    return True
        return False
    assert niega(False, 6) and not niega(True, 20) and niega(True, 50)


def test_quien_espera_turno_no_dice_que_sigue_ahi():
    """No tiene nada entre manos. Entre avisos y preguntas, veinte que esperaban detrás de una dirección gastaban lo de los cinco que ya trabajaban en ella."""
    dichos = []

    def late(en_cola):
        dichos.clear()
        vueltas = iter([False, False, True])
        eq.Equipo._latir(SimpleNamespace(en_cola=en_cola, parar=SimpleNamespace(wait=lambda s: next(vueltas)), _otra_linea=lambda: SimpleNamespace(json=lambda *a, **k: dichos.append(a[1]))))
        return len(dichos)
    assert late(True) == 0 and late(False) == 2


def test_lo_que_va_por_turnos_no_se_manda_sin_parar():
    """La mesa admite unas pocas cuentas nuevas en cada paso, y a las demás les dice que lo manden otra vez. Lo mandaban cada dos segundos, y con el modelo grande son 19 MB cada vez."""
    veces, dice = [], ["lo de las cuentas nuevas va por turnos: mándalo otra vez dentro de un rato"]

    def pedir(*_, **__):
        veces.append(1)
        raise eq.Rechazado(429, dice[0])
    g = SimpleNamespace(cad=SimpleNamespace(mandato=0, paso=3, manda="m"), tramposas=set(), niega="")
    x, y = SimpleNamespace(guia=g, conf={"ajustes": {"segundos": 900.0}}), {"id": "a", "f": "f", "b": b"b"}
    for _ in range(50):
        assert ec.EquipoCuenta._llevar(x, "/aporte", y, SimpleNamespace(pedir=pedir)) == "luego"
    assert len(veces) == 1
    g.cad.paso, dice[0] = 4, ventana.SEGUIDAS
    for _ in range(50):
        assert ec.EquipoCuenta._llevar(x, "/aporte", y, SimpleNamespace(pedir=pedir)) == "luego"
    assert len(veces) == 2 and 3 < y["espera"][1] - time.monotonic() < 6, "en el paso siguiente, otra vez; y si es que pide demasiado, unos segundos"
