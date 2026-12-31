"""Las mesas que hay en una carrera abierta, cómo se encuentran y cómo se les habla. Lo usan las propias mesas (relevo.py) y los equipos (equipo_cuenta.py).

Cada mesa se anuncia con su firma y las demás se pasan los anuncios de aquellas a las que han podido entrar. Nadie puede anunciar a otra, y esconder una no sirve de nada: la dan las demás. Las
direcciones con las que uno empieza son solo una primera pista. Lo aprendido se guarda en el disco: la próxima vez no hace falta ninguna de las primeras.

De una mesa ajena no se cree nada que no vaya firmado, y se le da un plazo para contestar entero: la que mienta, calle o conteste a gotas no estorba a nadie más que a sí misma.
"""

from __future__ import annotations

import http.client
import io
import ipaddress
import json
import math
import os
import secrets
import selectors
import socket
import struct
import threading
import time
from contextlib import suppress
from pathlib import Path
from urllib.parse import urlsplit

from . import cadena as ca
from . import cuentas as cu
from . import firmas
from .cadena import Falsa
from .equipo import Rechazado
from .ventana import red_de

CADUCA = 24 * 3600  # segundos que vale un anuncio; cada mesa renueva el suyo
ENTRO = 1800.0  # segundos que se da por buena una dirección desde la última vez que contestó en ella la mesa que la anuncia
TOPE, POR_RED = 64, 4  # anuncios que se guardan, y de una misma red
POR_VEZ, POR_VUELTA = 200, 1000  # apuntes en cada respuesta, y en cada vuelta: si faltan más, en la siguiente
LENTO = 50_000  # bytes por segundo: la respuesta que, pasado su plazo, llega más despacio se corta
PARADA, LLAMAR = 20.0, 10.0  # segundos sin que avance ni un byte: por esa conexión ya no va a pasar nada; y los que se espera a que cojan la llamada
CORTA, LARGA = 1 << 18, 1 << 24  # lo más que puede ocupar lo que contesta una mesa: un mensaje, o una lista


def ips(url: str) -> list[str]:
    """A qué direcciones lleva una. Con plazo: quien se anuncia con un nombre también manda en lo que tarda en contestar quien lo traduce."""
    u = urlsplit(url)
    r = a_la_vez(lambda h: [x[4][0].split("%")[0] for x in socket.getaddrinfo(h, u.port or 80, type=socket.SOCK_STREAM)], [u.hostname], 3.0)
    return r[0] or []


def direccion_buena(url, local: bool) -> str:
    """La dirección de una mesa, limpia. Fuera de las pruebas tiene que ser de internet: que nadie nos mande a mirar dentro de una casa. Vacía si no vale."""
    try:
        u = urlsplit(url)
        if u.scheme not in ("http", "https") or not u.hostname or u.query or u.fragment or u.username or len(url) > 200:
            return ""
        if not local and not all([ipaddress.ip_address(x).is_global for x in ips(url)] or [False]):
            return ""
        return url.rstrip("/")
    except (ValueError, OSError, TypeError, AttributeError):
        return ""


def cortado(url: str) -> bool:
    """Solo para las pruebas: un fichero con las direcciones a las que este proceso no llega, como si la red se hubiera partido."""
    f = os.environ.get("ENJAMBRE_CORTE")
    try:
        return bool(f) and url in Path(f).read_text(encoding="utf-8").split()
    except OSError:
        return False


def sin_salir(s) -> int:
    """Bytes que ya se han mandado y el otro lado aún no ha confirmado. Lo dicen Linux y macOS; donde no se sepa, cero."""
    try:
        import fcntl
        import termios
        return struct.unpack("i", fcntl.ioctl(s.fileno(), termios.TIOCOUTQ, b"\0" * 4))[0]
    except (ImportError, OSError, ValueError, AttributeError):
        return 0


def _viva(s) -> None:
    """Que el sistema pregunte de vez en cuando si el otro lado sigue ahí: si no, una conexión sin internet parece una mesa que tarda en contestar."""
    try:
        s.setsockopt(socket.SOL_SOCKET, socket.SO_KEEPALIVE, 1)
        for n, v in (("TCP_KEEPIDLE" if hasattr(socket, "TCP_KEEPIDLE") else "TCP_KEEPALIVE", 10), ("TCP_KEEPINTVL", 5), ("TCP_KEEPCNT", 3)):
            if hasattr(socket, n):
                s.setsockopt(socket.IPPROTO_TCP, getattr(socket, n), v)
    except OSError:
        pass


def _por_trozos(cuerpo: bytes, plazo: float):
    """Para mandarlo: cada trozo tiene su rato, y entre todos, `plazo` segundos."""
    v, fin = memoryview(cuerpo), time.monotonic() + plazo
    for i in range(0, len(v), 1 << 16):
        if time.monotonic() > fin:
            raise TimeoutError("se lo lleva demasiado despacio")
        yield v[i:i + (1 << 16)]


def _que_salga(s) -> None:
    """Espera a que llegue al otro lado lo que el sistema tiene por mandar, que pueden ser unos megas, o a que ya haya respuesta. Si deja de avanzar, se corta."""
    with selectors.DefaultSelector() as x:
        x.register(s, selectors.EVENT_READ)
        faltan, desde = sin_salir(s), time.monotonic()
        while faltan and not x.select(0.5):
            if (hay := sin_salir(s)) < faltan:
                faltan, desde = hay, time.monotonic()
            elif time.monotonic() - desde > PARADA:
                raise TimeoutError("la conexión no avanza")


class _Lector(io.RawIOBase):
    """Lo que llega por una conexión, con un plazo para la respuesta entera. El de los zócalos es para cada trozo: a quien manda una letra por segundo no se le acaba nunca. Y una vez que empieza a
    llegar, que no se pare."""

    def __init__(self, s, espera: float, plazo: float = math.inf):
        self.s, self.f, self.fin, self.tope, self.ya = s, s.makefile("rb", buffering=0), time.monotonic() + espera, time.monotonic() + plazo, False

    def readable(self) -> bool:
        return True

    def readinto(self, b) -> int:
        if (queda := min(self.fin, self.tope) - time.monotonic()) <= 0:
            raise TimeoutError("contesta demasiado despacio")
        self.s.settimeout(min(queda, PARADA) if self.ya else queda)
        n = self.s.recv_into(b)
        self.fin, self.ya = self.fin + n / LENTO, True
        return n

    def close(self) -> None:
        if not self.closed:
            self.f.close()
        super().close()


class _ConPlazo:
    """El zócalo de siempre, salvo que lo que se lee de él va con plazo."""

    def __init__(self, s, espera: float, plazo: float = math.inf):
        self._s, self._espera, self._plazo = s, espera, plazo

    def makefile(self, *_a, **_k):
        return io.BufferedReader(_Lector(self._s, self._espera, self._plazo))

    def __getattr__(self, n):
        return getattr(self._s, n)


def hablar(url: str, metodo: str, ruta: str, cuerpo: bytes = b"", *, cuenta: cu.Cuenta | None = None, carrera="", espera=5.0, desde="", tope=1 << 30, abiertas=None, para="",
           plazo=math.inf) -> bytes:
    """Una petición, sin insistir. Si la conexión deja de avanzar, ni al mandar ni al recibir se espera más de PARADA segundos. `espera`: lo que se le da para contestar entera, además de lo que tarde en llegar a LENTO bytes por segundo. `plazo`: los segundos que tiene en total la
    respuesta, ocupe lo que ocupe; al pasar se corta. Es para quien puede querer entretenernos: un fichero grande a la velocidad justa tarda media hora. `para`: la cuenta de la mesa que hay ahí,
    que va en la firma; si no se sabe, se le pregunta antes. `desde`: la dirección propia con la que se sale, para las pruebas en una sola máquina. `abiertas`: {conexión: dirección} de las
    que están en marcha, para poder cortarlas (`colgar`)."""
    if cortado(url):
        raise ConnectionRefusedError("red partida: es una prueba")
    if cuenta and not para:
        para = cabeza(url, carrera, espera, desde)["cuenta"]
    u = urlsplit(url)
    c = (http.client.HTTPSConnection if u.scheme == "https" else http.client.HTTPConnection)(u.hostname, u.port, timeout=min(espera, LLAMAR), source_address=(desde, 0) if desde else None)
    if abiertas is not None:
        abiertas[c] = url
    try:
        c.connect()
        _viva(c.sock)
        c.sock.settimeout(PARADA)
        c.sock = _ConPlazo(c.sock, espera, plazo)
        c.request(metodo, u.path.rstrip("/") + ruta, _por_trozos(cuerpo, espera + len(cuerpo) / LENTO), {"Content-Length": str(len(cuerpo))} | (cuenta.cabeceras(carrera, metodo, ruta, cuerpo, para) if cuenta else {}))
        _que_salga(c.sock)
        r = c.getresponse()
        if (r.length or 0) > tope or len(b := r.read(tope + 1)) > tope:
            raise OSError("contesta con demasiado")
        if r.length:
            raise ConnectionError("la respuesta se ha cortado a mitad")
        if r.status != 200:
            raise Rechazado(r.status, b.decode("utf-8", "replace")[:300])
        return b
    except http.client.HTTPException as e:
        raise ConnectionError(f"{type(e).__name__}: {e}") from e
    finally:
        if abiertas is not None:
            abiertas.pop(c, None)
        c.close()


def colgar(abiertas: dict, menos: list[str]) -> None:
    """Corta lo que siga esperando a otras direcciones: a quien se le va la luz no cierra sus conexiones, y habría que esperar a que caducaran."""
    for c, u in list(abiertas.items()):
        if u not in menos and (s := c.sock):
            try:
                s.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass


def entender(b: bytes) -> dict:
    try:
        r = firmas.leer_json(b)
    except (ValueError, RecursionError) as e:
        raise ConnectionError(f"contesta algo que no se entiende: {type(e).__name__}") from e
    if type(r) is not dict:
        raise ConnectionError("contesta algo que no se entiende")
    return r


def hablar_json(*a, **k) -> dict:
    return entender(hablar(*a, **{"tope": LARGA} | k))


def con_calma(*a, **k) -> bytes:
    """`hablar`; y si contesta que se le pide demasiado deprisa, se espera y se vuelve a pedir, hasta dos minutos. Para lo que hay que bajarse antes de poder firmar nada."""
    for n in range(60):
        try:
            return hablar(*a, **k)
        except Rechazado as e:
            if e.codigo != 429 or n == 59:
                raise
            time.sleep(2.0)


FALLOS = (OSError, Rechazado, Falsa, KeyError, TypeError, ValueError)  # lo que puede salir mal al preguntar a una mesa ajena


def a_la_vez(f, xs, plazo: float = 60.0) -> list:
    """Lo mismo a varias mesas. Lo que falle, o no haya acabado en `plazo` segundos, sale None: a la que tarda no se la espera más."""
    xs = list(xs)
    r = [None] * len(xs)

    def uno(i):
        try:
            r[i] = f(xs[i])
        except FALLOS:
            pass
    hs = [threading.Thread(target=uno, args=(i,), daemon=True) for i in range(len(xs))]
    for h in hs:
        h.start()
    fin = time.monotonic() + plazo
    for h in hs:
        h.join(max(0.0, fin - time.monotonic()))
    return list(r)


def anuncio(cuenta: cu.Cuenta, carrera: str, url: str) -> dict:
    return cuenta.sellar("enjambre/mesa", {"v": 1, "carrera": carrera, "url": url, "ms": int(time.time() * 1000)})


class Mesas:
    """Las que se conocen, por su cuenta, y las direcciones sueltas de las que aún no se sabe de quién son."""

    def __init__(self, conf: dict, urls=(), fichero=None):
        self.carrera, self.local, self.calla = conf["id"], conf["relevo"].get("local") == "si", conf["relevo"]["calla"]
        self.por: dict[str, dict] = {}
        self.malas: dict[str, tuple] = {}  # {dirección: (fallos seguidos, hasta cuándo no se le pregunta)}
        self.quien: dict[str, str] = {}  # de qué cuenta es la mesa de cada dirección, según lo que ella misma firma
        self.relojes: dict[str, float] = {}  # segundos que mi hora va por delante de la suya
        self.contesta: dict[str, tuple] = {}  # {dirección: (qué cuenta ha contestado en ella, cuándo la última vez)}
        self.sueltas, self.fichero, self.ojo = [], Path(fichero) if fichero else None, threading.RLock()
        guardado = {}
        try:
            guardado = json.loads(self.fichero.read_text(encoding="utf-8")) if self.fichero else {}
        except (OSError, ValueError):
            pass
        for s in guardado.get("anuncios", []):
            self.apuntar(s, guardar=False, mirada=True)
        for u in [*urls, *guardado.get("sueltas", [])]:
            if (u := direccion_buena(u, True)) and u not in self.sueltas:  # estas las ha escrito la persona
                self.sueltas.append(u)

    def apuntar(self, s: dict, con_peso=(), guardar=True, mirada=False) -> bool:
        """Guarda un anuncio si es bueno y más nuevo que el que había. Cuando no caben, se quedan las de quien tiene trabajo comprobado; de las demás, las que han contestado alguna vez.
        `mirada`: lo tenía yo guardado, y su dirección ya se comprobó."""
        try:
            if s["f"] in [x["s"]["f"] for x in list(self.por.values())]:  # ya lo tengo: comprobar firmas tarda
                return False
            _, q, c = cu.abrir(s, "enjambre/mesa")
            if c["carrera"] != self.carrera or type(c["ms"]) is not int or not -cu.HOLGURA < time.time() - c["ms"] / 1000 < CADUCA or c["ms"] <= self.por.get(q, {}).get("ms", 0):
                return False
            if not (u := direccion_buena(c["url"], self.local or mirada)):
                return False
            red = red_de(urlsplit(u).hostname if self.local or mirada else ips(u)[0])  # la de verdad: con cien nombres para la misma dirección no hay cien redes
            with self.ojo:
                if not self.local and q not in con_peso and sum(x["red"] == red for k, x in self.por.items() if k != q) >= POR_RED:
                    return False
                self.por[q] = {"url": u, "ms": c["ms"], "s": s, "red": red}
                self.por = {k: x for k, x in self.por.items() if x["ms"] / 1000 > time.time() - CADUCA}
                if len(self.por) > TOPE:
                    del self.por[min((k for k in self.por if k not in con_peso), key=lambda k: (k in self.relojes, self.por[k]["ms"]), default=q)]
            if guardar:
                self.guardar()
            return q in self.por
        except (Falsa, KeyError, TypeError, IndexError):
            return False

    def guardar(self) -> None:
        if self.fichero:
            from entrenar import formatos as fo
            with self.ojo, suppress(OSError):  # es para la próxima vez: si no cabe, no se para nada
                fo.guardar_json(self.fichero, {"anuncios": [x["s"] for x in self.por.values()], "sueltas": self.sueltas})

    def url(self, cuenta: str) -> str:
        return self.por.get(cuenta, {}).get("url", "")

    def urls(self, menos=()) -> list[str]:
        """Todas las direcciones conocidas, sin repetir. Las que vienen fallando se dejan descansar, salvo que no quede otra."""
        with self.ojo:
            us = [u for u in dict.fromkeys([*(x["url"] for x in self.por.values()), *self.sueltas]) if u not in menos]
            return [u for u in us if self.malas.get(u, (0, 0.0))[1] < time.monotonic()] or us

    def resultado(self, url: str, bien: bool) -> None:
        """Al primer fallo se le vuelve a preguntar enseguida; después, cada vez más tarde, hasta el doble de lo que se le aguanta callada a la que manda."""
        if bien:
            self.malas.pop(url, None)
        else:
            n = self.malas.get(url, (0,))[0] + 1
            self.malas[url] = (n, time.monotonic() + (min(2 * self.calla, 2.0 ** min(n - 2, 9)) if n > 1 else 0.0))

    def cabezas(self, urls, espera=3.0, desde="") -> list[dict]:
        """Por dónde va cada una de esas mesas. Las que no contestan a tiempo, y como tienen que contestar, no salen."""
        hs = a_la_vez(lambda u: cabeza(u, self.carrera, espera, desde), urls, 1.5 * espera)
        for u, h in zip(urls, hs):
            self.resultado(u, bool(h))
            if h:
                self.quien[u], self.relojes[h["cuenta"]], self.contesta[u] = h["cuenta"], h["reloj"], (h["cuenta"], time.monotonic())
        return [h for h in hs if h]

    def entro(self, cuenta: str) -> bool | None:
        """¿He podido entrar hace poco en la dirección que anuncia esa mesa, y estaba ella? Anunciarse es gratis: puede tener el puerto cerrado, o dar la dirección de su casa. None: aún no lo sé, que fallar
        dos o tres veces seguidas le pasa a cualquiera."""
        if not (u := self.url(cuenta)):
            return None
        q, t = self.contesta.get(u, ("", -math.inf))
        if q == cuenta and time.monotonic() - t < ENTRO:
            return True
        return False if self.malas.get(u, (0,))[0] > 3 or q and q != cuenta else None

    def adelanto(self) -> float:
        """Segundos que mi hora va por delante de la de las demás mesas: la de en medio de todas, para que una sola no pueda engañar."""
        v = sorted(self.relojes.values())
        return v[len(v) // 2] if v else 0.0

    def pedir(self, url: str, metodo: str, ruta: str, cuerpo: bytes = b"", **k) -> bytes:
        """`hablar`, con la firma para la cuenta que se sabe que hay en esa dirección."""
        try:
            return hablar(url, metodo, ruta, cuerpo, carrera=self.carrera, para=self.quien.get(url, "") if k.get("cuenta") else "", **k)
        except Rechazado as e:
            if e.codigo == 401:  # puede que ahí haya ahora otra
                self.quien.pop(url, None)
            raise

    def decir(self, urls, ruta: str, o: dict, cuenta: cu.Cuenta, espera=5.0, desde="") -> list:
        """Lo mismo a varias. Lo que conteste cada una, o None."""
        b = cu.linea(o).encode()
        return a_la_vez(lambda u: entender(self.pedir(u, "POST", f"{ruta}?c={self.carrera}", b, cuenta=cuenta, espera=espera, desde=desde, tope=LARGA)), urls, 3 * espera)

    def anuncios(self, yo="") -> list[dict]:
        """Las que se recomiendan a los demás: aquellas en las que he podido entrar yo, y la mía."""
        with self.ojo:
            return [x["s"] for q, x in self.por.items() if q == yo or self.entro(q)]


def cabeza(url: str, carrera: str, espera=3.0, desde="") -> dict:
    """Por dónde va una mesa: qué apunte es el último que tiene, quién manda según ella y su propio anuncio. Lo firma con su cuenta, y dentro va el reto que se le manda: así nadie puede
    hacerse pasar por otra, ni enseñar lo que otra dijo hace un rato."""
    reto, t0 = secrets.token_hex(8), time.time()
    _, q, h = cu.abrir(hablar_json(url, "GET", f"/cabeza?c={carrera}&reto={reto}", espera=espera, desde=desde, tope=CORTA)["firmada"], "enjambre/cabeza")
    if not (h["reto"] == reto and h["carrera"] == carrera and ca.SHA.fullmatch(h["ultimo"]) and cu.DIRECCION.fullmatch(h["manda"]) and type(h["lista"]) is type(h["fin"]) is bool
            and all(type(h[k]) is int and h[k] >= 0 for k in ("ms", "mandato", "apuntes", "paso", "quejas", "dados", "recibidos"))):
        raise Falsa("esa mesa no contesta lo que tiene que contestar")
    return h | {"url": url, "cuenta": q, "reloj": (t0 + time.time()) / 2 - h["ms"] / 1000}


def rama(cad: ca.Cadena, h: dict, espera=20.0, desde="", fin=float("inf")) -> tuple[int, list[ca.Apunte]]:
    """(cuántos apuntes tenemos en común con esa mesa, los suyos a partir de ahí), con sus firmas comprobadas. Si encajan o no, lo mira quien los añade. `fin`: desde cuándo no se pide otra página; con lo que
    haya se sigue en la vuelta siguiente."""
    url, c = h["url"], f"c={cad.carrera}"
    pedir = lambda ruta: hablar_json(url, "GET", ruta, espera=espera, desde=desde, tope=1 << 25)
    k, yo = len(cad.es), [e.id for e in cad.es]
    if k:  # lo normal es que siga donde lo dejamos; si no, se busca dónde se separa
        ids = pedir(f"/apuntes?desde={k - 1}&solo=ids&{c}")["ids"]
        if ids[:1] != yo[-1:]:
            ids, k = pedir(f"/apuntes?desde=0&solo=ids&{c}")["ids"], 0
            while k < min(len(ids), len(yo)) and ids[k] == yo[k]:
                k += 1
    es: list[ca.Apunte] = []
    while k + len(es) < h["apuntes"] and len(es) < POR_VUELTA and not (es and time.monotonic() > fin):
        try:
            xs = [ca.leer_apunte(s) for s in pedir(f"/apuntes?desde={k + len(es)}&{c}")["apuntes"][:POR_VEZ]]
        except Rechazado as e:  # pido más deprisa de lo que me da: con lo que ya tengo se avanza, y lo demás, en otra vuelta
            if e.codigo != 429 or not es:
                raise
            break
        if not xs:
            break
        es += xs
    return k, es


class PorDetras:
    """Lo que se le pide a otra mesa sin que la que conteste a gotas pare a quien vigila a la que manda y vota. A cada mesa, una cosa a la vez; a todas, unas pocas. Lo que no llega en el rato que se
    espera sirve en una vuelta siguiente."""

    A_LA_VEZ, TARDE = 16, 60.0  # y segundos que se le da a una mesa que no manda para enseñar su cadena, además de la página que tenga a medias

    def __init__(self):
        self.pidiendo, self.hechas, self.ojo = set(), {}, threading.Lock()

    def _pedir(self, f, h: dict, vale) -> None:
        try:
            r = f(h)
        except Exception as e:  # noqa: BLE001  si se escapara uno, a esa mesa no se le volvería a pedir nada
            r = e if isinstance(e, FALLOS) else OSError(f"{type(e).__name__} {e}")
        with self.ojo:
            self.pidiendo.discard(h["url"])
            self.hechas[h["url"]] = (vale, r)

    def de(self, f, hs: list[dict], plazo: float, vale=None, libres=()) -> dict:
        """{dirección: lo que da `f(h)`, o su fallo} de las que ya han llegado. `vale`: lo que tiene que seguir igual para que sirva lo que llegue tarde. `libres`: cuentas que no esperan sitio, para
        que no se lo quiten todo unas cuantas mesas que van a gotas."""
        hilos, fin = [], time.monotonic() + plazo
        for h in hs:
            with self.ojo:
                if h["url"] in self.pidiendo or self.hechas.get(h["url"], (None,))[0] == vale and h["url"] in self.hechas or len(self.pidiendo) >= self.A_LA_VEZ and h["cuenta"] not in libres:
                    continue
                self.pidiendo.add(h["url"])
                self.hechas.pop(h["url"], None)
            hilos.append(threading.Thread(target=self._pedir, args=(f, h, vale), daemon=True))
            hilos[-1].start()
        for x in hilos:
            x.join(max(0.0, fin - time.monotonic()))
        with self.ojo:
            hay = {h["url"]: self.hechas.pop(h["url"]) for h in hs if h["url"] in self.hechas}
        return {u: r for u, (de_entonces, r) in hay.items() if de_entonces == vale}
