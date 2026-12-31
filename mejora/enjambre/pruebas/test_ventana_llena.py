"""Una mesa la puede llamar cualquiera, y tiene que aguantar que le manden sin parar: ni la memoria ni las conexiones se las lleva quien no ha hecho nada."""

import base64
import http.client
import json
import select
import socket
import threading
import time
import tracemalloc

import numpy as np
import pytest
import relevistas as rv
from test_relevo import sitio  # noqa: F401

from enjambre import cuentas as cu
from enjambre import equipo_cuenta as ec
from enjambre import firmas
from enjambre import mesas as me
from enjambre import paquetes as pq
from enjambre import relevo as rl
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
    puesta.mesa.repartidos[puesta.mesa.paso][7], puesta.mesa.con_huecos = {"equipo": k.dir, "hecho": False, "desde": time.monotonic()}, (0.0, set())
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
    """Tope de conexiones, en total y de cada sitio. Antes de decir que no, se cierran las que no hacen nada."""
    monkeypatch.setattr(ventana, "POR_SITIO", (3, 3, 3))
    monkeypatch.setattr(ventana, "POR_CUENTA", 3)
    monkeypatch.setattr(ventana, "CONEXIONES", (5, 5, 5))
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
        w._borrar(b)
        a.close(), b.close()
    assert not w.abiertas and not w.sitios and w.cuantas == [0, 0, 0]


def test_quien_espera_no_deja_sin_sitio_a_otros(puesta, monkeypatch):
    """Preguntar por un paso que no llega deja esperando 25 segundos, sin firmar nada, y con trece direcciones se tenían todas las conexiones. El sitio de quien espera puede ser de otro, empezando por el de la
    dirección que tiene más."""
    monkeypatch.setattr(ventana, "de_aqui", lambda ip: False)
    monkeypatch.setattr(ventana, "CONEXIONES", (60, 60, 60))
    monkeypatch.setattr(ventana, "POR_SITIO", (16, 16, 16))
    ident, w, antes = puesta.mesa.conf["id"], puesta.web, threading.active_count()

    def abre(ip):
        s = socket.create_connection(("127.0.0.1", puesta.puerto), source_address=(ip, 0))
        s.sendall(f"GET /paso?desde=999&espera=25&c={ident} HTTP/1.1\r\nHost: m\r\n\r\n".encode())
        return s
    buena = abre("127.0.2.1")
    time.sleep(0.1)
    malas = [abre(f"127.0.{10 + i % 5}.1") for i in range(80)]
    time.sleep(1.0)
    cuantas = lambda ip: sum(c.ip == ip for c in list(w.abiertas.values()))
    assert len(w.abiertas) == 60 and cuantas("127.0.2.1") == 1, "llena, y quien ya tiene lo que le toca no echa a nadie"
    t = time.monotonic()
    for _ in range(20):
        assert me.hablar_json(f"http://127.0.0.1:{puesta.puerto}", "GET", f"/config?c={ident}", espera=3.0, desde="127.0.2.2")["id"] == ident
    assert time.monotonic() - t < 3 and cuantas("127.0.2.1") == 1 and len(w.abiertas) < 60, "entra a la primera, y no a costa de quien solo tiene una"
    rv.hasta(lambda: threading.active_count() <= antes + len(w.abiertas) + 1, "que acaben los hilos de los que se han cerrado", 6)
    for s in [buena, *malas]:
        s.close()


@pytest.fixture
def de_fuera(puesta, monkeypatch):
    """Lo que llega de este ordenador, como si viniera de internet: cada 127.0.N.x es una red. La cuenta `k` tiene trabajo comprobado."""
    monkeypatch.setattr(ventana, "de_aqui", lambda ip: False)
    k, ident, url = cu.Cuenta.nueva(), puesta.mesa.conf["id"], f"http://127.0.0.1:{puesta.puerto}"
    puesta.mesa.cad.cuentas[k.dir] = puesta.mesa.cad._cuenta(k.dir) | {"buenos": 1}
    firma = lambda desde, q=k: me.hablar_json(url, "POST", f"/tienes?c={ident}", json.dumps({"ids": ["a"]}).encode(), cuenta=q, carrera=ident, para=puesta.cuenta.dir, desde=desde, espera=3.0)

    def lee(desde, ruta="/config"):
        t = time.monotonic()
        try:
            me.hablar(url, "GET", f"{ruta}?c={ident}", desde=desde, espera=3.0)
            return 200, time.monotonic() - t
        except (me.Rechazado, OSError) as e:
            return getattr(e, "codigo", 0), time.monotonic() - t
    puesta.k, puesta.firma, puesta.lee = k, firma, lee
    return puesta


def test_quien_trabaja_entra_aunque_los_demas_lo_llenen(de_fuera, monkeypatch):
    """Quien no ha firmado nada tiene su rincón: ocho conexiones cada red y 120 entre todas. Por lleno que esté, y aunque ya no quede nada que gastar en ellos, a quien trabaja se le contesta igual."""
    a, w = de_fuera, de_fuera.web
    a.firma("127.0.50.1")
    abre = lambda ip: socket.create_connection(("127.0.0.1", a.puerto), source_address=(ip, 0))
    malas = [abre(f"127.0.{100 + i % 30}.{1 + i % 7}") for i in range(500)]
    for s in malas:
        try:
            s.sendall(b"GET /config HTTP/1.1\r\nX: ")
        except OSError:
            pass
    time.sleep(1.0)
    assert w.cuantas[ventana.NADIE] <= 120 and max(len(x) for (k, _), x in w.sitios.items() if k == ventana.NADIE) <= 8, (w.cuantas, {k: len(x) for k, x in w.sitios.items()})
    deja = ventana.Reparto.deja
    monkeypatch.setattr(ventana.Reparto, "deja", lambda r, *x: r.menos == ventana.GASTO[ventana.TRABAJA] and deja(r, *x))  # como si ya no quedara nada para los demás
    for _ in range(20):
        a.firma("127.0.50.1")
        assert (r := a.lee("127.0.50.1"))[0] == 200 and r[1] < 0.5, r
    assert sum(c.ip == "127.0.50.1" for c in list(w.abiertas.values())) <= 2
    assert a.lee("127.0.60.1")[0] == 429
    for s in malas:
        s.close()


def test_muchos_equipos_detras_de_una_misma_direccion(de_fuera):
    """La de una universidad, o la que un operador reparte entre muchos. Tenían cuarenta conexiones para todos, y cada equipo tiene siempre una puesta, esperando a que se cierre el paso: con más de cuarenta,
    no podían ni entregar."""
    a, w, sitio = de_fuera, de_fuera.web, "127.0.70.1"
    ks, esperan = [cu.Cuenta.nueva() for _ in range(60)], []
    for k in ks:
        a.mesa.cad.cuentas[k.dir] = a.mesa.cad._cuenta(k.dir) | {"buenos": 1}
        a.firma(sitio, k)
    for _ in ks:
        s = socket.create_connection(("127.0.0.1", a.puerto), source_address=(sitio, 0))
        s.sendall(f"GET /paso?desde=0&espera=25&c={a.mesa.conf['id']} HTTP/1.1\r\nHost: x\r\n\r\n".encode())
        esperan.append(s)
    rv.hasta(lambda: len(w.sitios.get((ventana.TRABAJA, sitio), ())) >= 60, "que esperen todos", 10)
    for k in ks[:20]:
        t = time.monotonic()
        a.firma(sitio, k)
        assert time.monotonic() - t < 1
    assert not select.select(esperan, [], [], 0)[0], "y a ninguno de los que esperan se le cuelga"
    for s in esperan:
        s.close()


def test_a_quien_trae_muchos_equipos_le_toca_por_cada_uno(monkeypatch):
    """Y de lo que se puede gastar, igual: una parte por equipo, no por dirección."""
    ahora = [1000.0]
    monkeypatch.setattr(ventana.time, "monotonic", lambda: ahora[0])
    r, dejan = ventana.Reparto(100.0), {"una": 0, "universidad": 0}
    for _ in range(3000):  # treinta segundos
        ahora[0] += 0.01
        for _ in range(3):
            dejan["una"] += r.deja("una", 1.0)
            dejan["universidad"] += r.deja("universidad", 1.0, 19)
    assert 100 < dejan["una"] < 450 and 2500 < dejan["universidad"] < 3200, dejan


def test_cien_recien_llegados_no_dejan_atras_a_la_mesa_que_copia(de_fuera, monkeypatch):
    """Ella también es de «los que empiezan», y es una sola. Con lo que se puede gastar repartido por cuentas, con cien nuevos de golpe se quedó once pasos atrás."""
    a, tocan, deja = de_fuera, {}, ventana.Reparto.deja
    a.mesa.clase = lambda q: ventana.TRABAJA if q == a.k.dir else ventana.EMPIEZA

    def apunta(r, sitio, cuanto, partes=1):
        tocan[sitio] = partes
        return deja(r, sitio, cuanto, partes)
    monkeypatch.setattr(ventana.Reparto, "deja", apunta)
    nuevas = [cu.Cuenta.nueva() for _ in range(6)]
    for _ in range(2):
        for k in nuevas:
            a.firma("127.0.80.1", k)
        a.firma("127.0.81.1", nuevas[0])
    assert tocan["127.0.80.1"] == tocan["127.0.81.1"] == 1
    q = ventana.Quienes()
    for i in range(6):
        q.firma("9.9.9.9", f"0x{i}", ventana.EMPIEZA)
    assert (q.cuantas("9.9.9.9", ventana.EMPIEZA), q.partes("9.9.9.9", ventana.EMPIEZA)) == (6, 1), "sitio para sus conexiones sí tienen"
    for i in range(4):
        q.firma("9.9.9.9", f"0x{i}", ventana.TRABAJA)
    assert q.partes("9.9.9.9", ventana.TRABAJA) == 4


def test_decir_que_ahora_no_no_gasta_un_hilo(de_fuera, monkeypatch):
    """A la red que ya ha gastado lo suyo se le contesta enseguida, sin leer lo que pide, y no se le cuelga hasta pasado un rato. Mil hilos durmiendo hacían que a cada equipo se le tardara diez veces más en
    contestar. En cuanto vuelve a tener, se le atiende."""
    monkeypatch.setattr(ventana, "APARCADAS", (1500, 3.0))
    monkeypatch.setattr(ventana, "OCUPADO", -1.0)  # como si la mesa tuviera siempre algo que hacer
    monkeypatch.setattr(ventana, "GASTO", (6.0, 6.0, 6.0))
    a = rv.Puesta(de_fuera.mesa.dir, de_fuera.cuenta)  # otra ventana, que el gasto se decide al abrirla
    w, ident = a.web, a.mesa.conf["id"]

    def lee(desde, ruta="/cabeza"):
        try:
            return 200 if me.hablar(a.url, "GET", f"{ruta}?c={ident}", desde=desde, espera=3.0) else 0
        except me.Rechazado as e:
            return e.codigo
    n = next(i for i in range(1000) if lee("127.0.70.1") == 429)
    assert n >= 5
    hilos, t = threading.active_count(), time.monotonic()
    ss = [socket.create_connection(("127.0.0.1", a.puerto), source_address=("127.0.70.2", 0), timeout=5) for _ in range(200)]
    rv.hasta(lambda: len(oidas := select.select(ss, [], [], 0)[0]) > 150 and all(s.recv(4096).startswith(b"HTTP/1.1 429 ") for s in oidas), "que se les diga que ahora no", 5)
    assert threading.active_count() <= hilos + 20 and len(w.aparcadas) > 150 and time.monotonic() - t < 3
    assert lee("127.0.71.1") == 200, "lo de una red no lo paga otra"
    rv.hasta(lambda: len(select.select(ss, [], [], 0)[0]) > 150, "que se les cuelgue al rato", 10)
    assert time.monotonic() - t > 2.5 and len(w.aparcadas) < 50
    rv.hasta(lambda: lee("127.0.70.1") == 200, "que se le vuelva a atender", 10)
    for s in ss:
        s.close()
    a.apagar()


def test_mandar_firmas_falsas_sin_parar_no_gasta_el_ordenador(de_fuera, monkeypatch):
    """Comprobar una firma cuesta dos milésimas, valga o no. Con cincuenta por segundo y dirección, trece direcciones gastaban más de un procesador."""
    monkeypatch.setattr(ventana, "GASTO", (40.0, 40.0, 40.0))
    monkeypatch.setattr(ventana, "OCUPADO", -1.0)
    a, vistas, hilos = de_fuera, [], []
    b = rv.Puesta(a.mesa.dir, a.cuenta)  # otra ventana, que el gasto se decide al abrirla
    vale = b.mesa.vale
    b.mesa.vale = lambda *x: vistas.append(1) or vale(*x)
    ident, malo = a.mesa.conf["id"], cu.Cuenta.nueva()
    pide = (f"POST /latido?c={ident} HTTP/1.1\r\nHost: m\r\nContent-Length: 2\r\nX-Equipo: {malo.dir}\r\nX-Hora: {time.time():.3f}\r\nX-Firma: {malo.firmar('otra')}\r\n\r\n" "{}").encode()
    fin = time.monotonic() + 4

    def insiste(ip):
        while time.monotonic() < fin:
            try:
                with socket.create_connection(("127.0.0.1", b.puerto), source_address=(ip, 0), timeout=2) as s:
                    while time.monotonic() < fin:
                        s.sendall(pide)
                        if not s.recv(4096):
                            break
            except OSError:
                time.sleep(0.05)
    for i in range(16):
        hilos.append(threading.Thread(target=insiste, args=(f"127.0.{100 + i % 4}.1",), daemon=True))
        hilos[-1].start()
    for h in hilos:
        h.join(10)
    b.apagar()
    tope = ((4 + 1) * 40.0 + 4 * 20.0 * ventana.Reparto.RESERVA) / ventana.FIRMA  # lo de esos segundos, y lo que tenía de reserva cada una de las cuatro redes
    assert 10 <= len(vistas) <= tope, (len(vistas), tope)


def test_quien_llega_de_nuevas_a_una_mesa_ocupada_espera_y_entra(sitio, monkeypatch, tmp_path):  # noqa: F811
    """Dos equipos desde internet, cada uno en su red, a una mesa que tiene mucho que hacer. Al bajarse lo de la carrera se pasan de lo que les toca, que aquí es veinte veces menos que de verdad, y se les dice
    que esperen. Esperan, entran, y en cuanto trabajan se les atiende como a los demás."""
    monkeypatch.setattr(ventana, "OCUPADO", -1.0)
    monkeypatch.setattr(ventana, "GASTO", (3.0, 120.0, 400.0))
    monkeypatch.setattr(ventana, "de_aqui", lambda ip: ip == "127.0.0.1")
    noes, hablar = [], me.hablar

    def cuenta(url, metodo, ruta, *x, **k):
        try:
            return hablar(url, metodo, ruta, *x, **k)
        except me.Rechazado as e:
            noes.append((e.codigo, metodo, ruta.partition("?")[0]))
            raise
    monkeypatch.setattr(me, "hablar", cuenta)
    a = sitio.crear(repasar=0.5, segundos=0.8, relevo={"calla": 30.0, "espera_larga": 300.0})
    es = [rv.Equipo([a.url], tmp_path / f"e{i}", desde=f"127.0.{91 + i}.1") for i in range(2)]
    sitio.cosas += es
    for e in es:
        e.start()
    rv.hasta(lambda: a.mesa.paso >= 6 and len(a.mesa.cad.veteranas()) == 2, "que entren los dos y trabajen", 60)
    assert any(c == 429 for c, _, _ in noes), noes
    assert all(e.is_alive() for e in es) and [a.web.quienes.clase(f"127.0.{91 + i}.1") for i in range(2)] == [ventana.TRABAJA] * 2


def test_a_una_lectura_que_dice_que_espere_se_insiste(puesta, tmp_path, monkeypatch):
    """Lo primero que pide un equipo son los ajustes y los ejercicios. Un «espera un poco» ahí lo sacaba del programa."""
    veces, hablar = [], me.hablar

    def frena(url, metodo, ruta, *x, **k):
        veces.append(ruta)
        if len(veces) < 4:
            raise me.Rechazado(429, "espera un poco")
        return hablar(url, metodo, ruta, *x, **k)
    monkeypatch.setattr(me, "hablar", frena)
    l = ec.LineaCuenta([f"http://127.0.0.1:{puesta.puerto}"], cu.Cuenta.nueva(), 30.0, tmp_path)
    assert l.json("GET", "/config")["id"] == puesta.mesa.conf["id"] and len(veces) == 4


def test_una_mesa_nueva_se_baja_la_carrera_aunque_la_frenen(puesta, tmp_path, monkeypatch):
    """Antes de tenerla no puede firmar nada, así que es una desconocida más. Si se saliera al primer «espera un poco», al volver empezaría otra vez por el principio, y no entraría nunca."""
    monkeypatch.setattr(ventana, "OCUPADO", -1.0)
    monkeypatch.setattr(ventana, "GASTO", (1.0, 1.0, 1.0))
    monkeypatch.setattr(ventana, "de_aqui", lambda ip: False)
    a = rv.Puesta(puesta.mesa.dir, puesta.cuenta)
    noes, dormir = [], time.sleep
    monkeypatch.setattr(me.time, "sleep", lambda s: noes.append(s) or dormir(s))
    assert rl.bajar_carrera([a.url], tmp_path / "nueva")["id"] == a.mesa.conf["id"] and 2.0 in noes
    assert (tmp_path / "nueva" / "banco.jsonl").read_bytes() == (a.mesa.dir / "banco.jsonl").read_bytes()
    a.apagar()


def test_con_invitacion_no_hay_limites_nuevos(tmp_path, monkeypatch):
    """La carrera de siempre: quien recoge los resultados no firma nada, y se lleva cientos de ficheros seguidos desde una sola dirección."""
    monkeypatch.setattr(ventana, "OCUPADO", -1.0)
    monkeypatch.setattr(ventana, "GASTO", (1.0, 1.0, 1.0))
    monkeypatch.setattr(ventana, "de_aqui", lambda ip: False)
    (tmp_path / "x.txt").write_text("hola")
    w = ventana.servidor(ventana.Carpeta(tmp_path, "x" * 20), 0, (3000, 60.0))
    threading.Thread(target=w.serve_forever, daemon=True).start()
    paradas = [socket.create_connection(("127.0.0.1", w.server_port), source_address=("127.0.80.1", 0)) for _ in range(30)]
    assert all(me.hablar(f"http://127.0.0.1:{w.server_port}", "GET", "/fichero?ruta=x.txt", desde="127.0.80.1") == b"hola" for _ in range(200)) and len(w.abiertas) >= 30
    for s in paradas:
        s.close()
    w.shutdown()
    w.server_close()


def test_si_se_le_corta_el_grifo_avanza_con_lo_que_tiene(monkeypatch):
    """Una cadena larga va por páginas. Si a mitad se le dice que pide demasiado deprisa, lo que ya ha llegado sirve."""
    from types import SimpleNamespace
    monkeypatch.setattr(me.ca, "leer_apunte", lambda s: s)
    ids = [f"{i}" for i in range(1000)]

    def pide(url, metodo, ruta, **_):
        q = dict(x.split("=") for x in ruta.partition("?")[2].split("&"))
        if "solo" in q:
            return {"ids": ids}
        if int(q["desde"]) >= desde_no:
            raise me.Rechazado(429, "espera un poco")
        return {"apuntes": ids[int(q["desde"]):int(q["desde"]) + me.POR_VEZ]}
    monkeypatch.setattr(me, "hablar_json", pide)
    cad = SimpleNamespace(carrera="x", es=[])
    desde_no = me.POR_VEZ
    assert me.rama(cad, {"url": "", "apuntes": 1000}) == (0, ids[:me.POR_VEZ])
    desde_no = 0
    with pytest.raises(me.Rechazado):
        me.rama(cad, {"url": "", "apuntes": 1000})


def test_lo_que_dice_una_firma_de_una_direccion():
    """Tres direcciones por cuenta, media hora, y si la echan ya no dice nada."""
    q = ventana.Quienes()
    for ip in ("1.1.1.1", "2.2.2.2", "3.3.3.3", "4.4.4.4"):
        assert q.clase(ip) == ventana.NADIE
        q.firma(ip, "a", ventana.TRABAJA)
    assert [q.clase(f"{i}.{i}.{i}.{i}") for i in range(1, 5)] == [ventana.NADIE] + [ventana.TRABAJA] * 3 and q.clase("127.0.0.1") == ventana.TRABAJA
    q.firma("2.2.2.2", "b", ventana.EMPIEZA)
    assert q.clase("2.2.2.2") == ventana.TRABAJA, "en una misma casa puede haber varias: vale la mejor"
    q.firma("2.2.2.2", "a", ventana.NADIE)
    assert q.clase("2.2.2.2") == ventana.EMPIEZA
    q.por["3.3.3.3"]["a"] = (ventana.TRABAJA, time.monotonic() - 1)
    assert q.clase("3.3.3.3") == ventana.NADIE
    q.limpia = 0.0
    q.firma("5.5.5.5", "b", ventana.EMPIEZA)
    assert "3.3.3.3" not in q.por and [*q.de["a"]] == ["4.4.4.4"] and q.clase("4.4.4.4") == ventana.TRABAJA, "lo caducado se olvida"


def test_de_que_clase_es_cada_cuenta(puesta):
    m, k = puesta.mesa, cu.Cuenta.nueva().dir
    assert m.clase(k) == ventana.NADIE
    m.abiertos = {"0" * 64: m.dir / "aportes" / f"000000-{k}-179871000000000001.sobre"}
    m.aportes = [{"nombre": "mientras se cierra un paso, aquí hay otra cosa"}]
    assert m.clase(k) == ventana.EMPIEZA, "ha entregado, y todavía no se ha cerrado el paso"
    m.aportes, m.abiertos, m.cad.cuentas[k] = [], {}, m.cad._cuenta(k)
    assert m.clase(k) == ventana.EMPIEZA, "lo suyo espera a que alguien lo compruebe"
    m.cad.cuentas[k]["buenos"] = 1
    assert m.clase(k) == ventana.TRABAJA
    m.cad.cuentas[k]["fuera"] = "un repaso no cuadra"
    assert m.clase(k) == ventana.NADIE


def test_lo_de_los_desconocidos_se_reparte_por_redes(monkeypatch):
    """La que pide sin parar gasta lo suyo, y no lo de quien acaba de llegar."""
    ahora = [1000.0]
    monkeypatch.setattr(ventana.time, "monotonic", lambda: ahora[0])
    r, dejan = ventana.Reparto(100.0), {"mala": 0, "buena": 0}
    for paso in range(2000):  # veinte segundos
        ahora[0] += 0.01
        for _ in range(5):
            dejan["mala"] += r.deja("mala", 1.0)
        if paso >= 1000 and paso % 10 == 0:
            dejan["buena"] += r.deja("buena", 1.0)
    assert dejan["buena"] == 100, dejan
    assert 1000 <= dejan["mala"] <= 100 / 2 * 20 + 100 / 2 * r.RESERVA + 1, dejan
    # Cien que llegan a la vez no traen cien reservas enteras: serían quince segundos de procesador.
    n = sum(r.deja(f"otra {i}", 1.0) for _ in range(300) for i in range(100))
    assert 300 < n < 2500, n
    r.cobra("buena", 1000.0)
    ahora[0] += 10
    assert not r.deja("buena", 1.0) and r.deja("otra", 1000.0) and not r.deja("otra", 0.1), "se le deja mientras le quede algo, y se le descuenta todo lo que gaste"


def test_si_no_hay_nada_que_hacer_hay_para_todos(monkeypatch):
    """Un puesto que llega tarde se baja todos los registros de una carrera sin firmar nada. Si la mesa está desocupada, sin freno; en cuanto tiene trabajo, con el de siempre."""
    ahora, cpu, uso = [1000.0], [0.0], [0.1]
    monkeypatch.setattr(ventana.time, "monotonic", lambda: ahora[0])
    monkeypatch.setattr(ventana.time, "process_time", lambda: cpu[0])
    r = ventana.Reparto(60.0, 1000.0)

    def van(segundos):
        n = 0
        for _ in range(segundos * 100):
            ahora[0] += 0.01
            cpu[0] += 0.01 * uso[0]
            for _ in range(10):
                n += r.deja("un puesto", 1.0)
        return n / segundos
    van(10)
    assert van(10) > 400
    ahora[0] += 3600  # una hora sin que pida nadie: a quien llega no se le hace esperar a que vuelva a crecer
    r = ventana.Reparto(60.0, 1000.0)
    ahora[0] += 3600
    assert van(1) > 400
    uso[0] = 0.8
    van(6)
    assert 25 < van(10) < 35


def test_lo_grande_de_quien_no_firma_espera_a_lo_de_los_demas():
    """Mientras a alguien que trabaja se le manda algo grande, los demás se llevan entre todos la cuarta parte de la línea. Si no, van sin freno."""
    x = ventana.Linea()
    x.cabe = 4 * x.TROZO / 0.02  # veinte milésimas de pausa por trozo
    t = time.monotonic()
    for _ in range(50):
        x.cede()
    assert time.monotonic() - t < 0.2
    with x.primero(100):
        t, hs = time.monotonic(), [threading.Thread(target=lambda: [x.cede() for _ in range(5)]) for _ in range(4)]
        for h in hs:
            h.start()
        for h in hs:
            h.join()
        assert time.monotonic() - t >= 20 * 0.02
    assert not x.van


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


def test_un_mensaje_lleno_de_nada_no_llena_la_memoria(puesta):
    """Cada «{}» son tres letras y 72 bytes de memoria. Con sesenta megas de ellos, una cuenta recién inventada dejaba a una mesa de 228 MB con 1.797."""
    ident, k, para = puesta.mesa.conf["id"], cu.Cuenta.nueva(), puesta.cuenta.dir
    nada = b'{"ids":[],"x":[' + b"{}," * (12 * MB // 3) + b"0]}"
    casos = [("/tienes", nada), ("/huecos", nada.replace(b'"ids":[]', b'"cuantos":1')), ("/aporte", len(nada).to_bytes(4, "little") + nada),
             ("/queja", json.dumps({"t": "enjambre/queja", "c": base64.urlsafe_b64encode(nada).rstrip(b"=").decode(), "f": "0x" + "0" * 130}).encode())]
    for ruta, b in casos:
        ruta += f"?c={ident}"
        c = empieza(puesta, ruta, len(b), k.cabeceras(ident, "POST", ruta, b, para))
        tracemalloc.start()
        c.send(b)
        assert dice(c) == 400, ruta
        assert tracemalloc.get_traced_memory()[1] < 6 * len(b), ruta
        tracemalloc.stop()
    # Lo de verdad pasa: un aporte de los más grandes que caben en un lote, y una lista de apuntes.
    respuestas = [{"e": "x", "r": [{"f": [12345] * 1024, "w": 1, "x": "eog"} for _ in range(8)]} for _ in range(40)]
    lista = {"apuntes": [{"t": "enjambre/paso", "c": "e" * 300, "f": "0x" + "0" * 130}] * 30_000}
    for x in ({"grupos": respuestas}, lista, {"unidades": [["0x" + "a" * 40, 123456]] * 300_000}):
        assert firmas.leer_json(json.dumps(x, separators=(",", ":")).encode()) == x
