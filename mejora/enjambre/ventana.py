"""Lo que una máquina deja ver desde fuera. Leer sus resultados es libre, con un límite de ritmo; todo lo demás va firmado.

Solo biblioteca estándar: sirve en cualquier imagen que traiga Python. La mesa usa esta misma ventana y le añade lo suyo.

    ENJAMBRE_INVITACION=… python -m enjambre.ventana --carpeta RESULTADOS --puerto 8080
"""

from __future__ import annotations

import argparse
import functools
import hashlib
import ipaddress
import json
import math
import os
import socket
import struct
import sys
import threading
import time
from collections import Counter, deque
from contextlib import contextmanager, nullcontext
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from . import firmas

MAX_CUERPO = 512 << 20
DE_TEXTO = (".json", ".jsonl", ".md", ".txt")
# Lo que se le aguanta a quien pregunta, que puede ser cualquiera. En una mesa con el modelo grande, un aporte son 19 MB: caben una docena a la vez.
A_LA_VEZ, CORTO_ES = 256 << 20, 64 << 10  # bytes de lo que mandan, en memoria a la vez; y hasta cuánto se lee sin preguntar quién es
# Lo que se sabe de quien llama desde una dirección, por lo que ha firmado desde ella hace poco (`Carpeta.clase`): nada; que está empezando, o que es otra mesa; o que tiene trabajo comprobado. Llamar es gratis
# y contestar no: quien no ha firmado nada tiene su rincón, y ni quita conexiones, ni procesador, ni línea a los demás.
NADIE, EMPIEZA, TRABAJA = 0, 1, 2
CONEXIONES = (120, 250, 1200)  # abiertas a la vez de los de cada clase, con los de las anteriores: la última es el total. Un equipo tiene una o dos
POR_SITIO, POR_CUENTA = (8, 16, 40), 4  # y de cada sitio: de quien no se sabe nada, una red de internet entera; de los demás, una dirección, y más si hay muchas cuentas detrás (`Quienes.cuantas`)
APARCADAS = 1500, 30.0  # a cuántos se deja sin colgar después de decirles que ahora no, y cuántos segundos: colgarles es darles ocasión de volver a llamar al momento
# Lo que se gasta en cada clase, en milésimas de procesador por segundo, más o menos, y a partes iguales entre los sitios que estén pidiendo. Es lo que hay cuando este programa tiene trabajo; si está
# desocupado, hasta `DE_SOBRA`: así un puesto que llega tarde se baja los registros de una carrera en unos minutos.
GASTO, DE_SOBRA, OCUPADO = (60.0, 120.0, 700.0), 1000.0, 0.3  # `OCUPADO`: procesadores que está usando
CUESTA = {"/cabeza": 2.0, "/apuntes": 3.0, "/ficheros": 10.0}  # las demás lecturas, una; y si hay que escribirla para quien pregunta, como una lista de apuntes, otra por cada 100 KB
LLAMAR, FIRMA = 0.4, 3.0  # abrir una conexión; comprobar una firma
POR_MINUTO = (6000, 60.0)  # lecturas de una misma dirección
GRACIA, LENTO = 30.0, 50_000  # segundos para mandar o llevarse algo, y además uno por cada tantos bytes: a quien va más despacio se le corta


SEGUIDAS = "demasiadas peticiones seguidas: espera un poco"


class No(Exception):
    """Lo que se contesta a quien pide algo que no puede ser."""

    def __init__(self, codigo: int, texto: str):
        super().__init__(texto)
        self.codigo = codigo


def publico(carpeta: Path, ruta: str) -> bool:
    """Lo que cualquiera puede leer: los resultados, y no el estado interno ni los gradientes. Los secretos no están en la carpeta."""
    f = carpeta / ruta
    fuera = ruta == "recogido" or "aportes" in Path(ruta).parts or any(x.startswith(".") for x in Path(ruta).parts) or f.suffix in (".npy", ".parte") or f.suffix.lower() == ".clave"
    return not fuera and not f.is_symlink() and f.resolve().is_relative_to(carpeta.resolve()) and f.is_file()


_resumenes: dict = {}
_vistos: dict = {}  # {ruta: lo que se enseñó de ella en la última lista}
VIVO, CORTO = 300.0, 1 << 20  # segundos desde que se tocó por última vez; bytes


def listar(carpeta: Path) -> dict:
    """Los ficheros con su sha256. Muchos siguen cambiando mientras alguien se los lleva, y entonces ninguno cuadraría: lo que se manda después es justo lo que se ha listado. De los
    cortos se guarda una copia; de los largos, que solo crecen por detrás, cuánto medían."""
    r = []
    for f in sorted(carpeta.rglob("*")):
        n = f.relative_to(carpeta).as_posix()
        try:
            if not publico(carpeta, n):
                continue
            s = f.stat()
            _vistos.pop(str(f), None)
            if time.time() - s.st_mtime < VIVO:
                _vistos[str(f)] = f.read_bytes() if s.st_size <= CORTO else s.st_size
            if isinstance(b := _vistos.get(str(f)), bytes):
                r.append({"ruta": n, "bytes": len(b), "sha256": hashlib.sha256(b).hexdigest()})
                continue
            k = (str(f), s.st_size, s.st_mtime_ns)
            if k not in _resumenes:
                h, faltan = hashlib.sha256(), s.st_size
                with open(f, "rb") as x:
                    while faltan and (b := x.read(min(faltan, 1 << 20))):
                        h.update(b)
                        faltan -= len(b)
                _resumenes[k] = h.hexdigest()
            r.append({"ruta": n, "bytes": s.st_size, "sha256": _resumenes[k]})
        except FileNotFoundError:  # estaba hace un momento y ya no
            continue
    return {"ficheros": r}


@functools.lru_cache(maxsize=4096)
def red_de(ip: str) -> str:
    """La red de una dirección: las de una misma casa u oficina van juntas."""
    try:
        x = ipaddress.ip_address(ip.split("%")[0])
    except ValueError:
        return ip
    x = getattr(x, "ipv4_mapped", None) or x
    return str(ipaddress.ip_network(f"{x}/{24 if x.version == 4 else 48}", strict=False))


class Quienes:
    """De qué direcciones se sabe algo: aquellas desde las que ha firmado bien una cuenta en la última media hora. De cada cuenta, las tres últimas: con una sola no se les abre la puerta a cien.
    Donde hace falta invitación no se hacen diferencias."""
    DURA, DE_CADA = 1800.0, 3

    def __init__(self, abierta=True):
        self.abierta = abierta
        self.por: dict[str, dict] = {}  # {dirección: {cuenta: (clase, hasta cuándo)}}
        self.de: dict[str, deque] = {}  # {cuenta: sus direcciones}
        self.ojo, self.limpia = threading.Lock(), time.monotonic() + 60

    def clase(self, ip: str) -> int:
        t = time.monotonic()
        return TRABAJA if not self.abierta or de_aqui(ip) else max((k for k, hasta in list(self.por.get(ip, {}).values()) if hasta > t), default=NADIE)

    def cuantas(self, sitio: str, clase: int) -> int:
        """Cuántas cuentas de esa clase, o de más, hay detrás de una dirección: por ellas va lo que le toca de todo. Detrás de la de una universidad puede haber cien equipos."""
        t = time.monotonic()
        return max(1, sum(k >= clase and hasta > t for k, hasta in list(self.por.get(sitio, {}).values()))) if clase else 1

    def partes(self, sitio: str, clase: int) -> int:
        """Cuántas le tocan de lo que se puede gastar. Por cuentas, solo a los que ya trabajan: entre los que empiezan está también la mesa que copia, que es una sola, y cien recién llegados la dejaban
        diez pasos atrás."""
        return self.cuantas(sitio, clase) if clase == TRABAJA else 1

    def firma(self, ip: str, cuenta: str, clase: int) -> None:
        t = time.monotonic()
        with self.ojo:
            if clase == NADIE:  # de una cuenta que no ha hecho nada, su firma no dice nada; y si la han echado, la que hubiera deja de valer
                return self._quitar(ip, cuenta)
            suyas = self.de.setdefault(cuenta, deque())
            if ip not in suyas:
                suyas.append(ip)
                if len(suyas) > self.DE_CADA:
                    self._quitar(suyas[0], cuenta)
            self.por.setdefault(ip, {})[cuenta] = (clase, t + self.DURA)
            if t > self.limpia:
                self.limpia = t + 60
                self.por = {i: y for i, x in self.por.items() if (y := {q: z for q, z in x.items() if z[1] > t})}
                self.de = {q: d for q, x in self.de.items() if (d := deque(i for i in x if q in self.por.get(i, {})))}

    def _quitar(self, ip: str, cuenta: str) -> None:
        if cuenta in self.por.get(ip, {}):
            self.por[ip] = {q: x for q, x in self.por[ip].items() if q != cuenta}
        if ip in (suyas := self.de.get(cuenta, ())):
            suyas.remove(ip)


class Reparto:
    """Tanto por segundo para todos, a partes iguales entre las redes que estén pidiendo: la que pide sin parar no gasta lo de quien acaba de llegar. A la que tiene muchos equipos detrás le toca una
    parte por cada uno. Mientras el programa está desocupado, crece."""
    RESERVA = 5.0  # segundos de lo suyo que puede gastar de golpe quien lleva un rato sin pedir

    def __init__(self, todo: float, sobra=0.0):
        self.menos, self.todo, self.sobra, self.redes, self.piden, self.contadas, self.usado, self.ojo = todo, todo, max(todo, sobra), {}, 0, time.monotonic(), time.process_time(), threading.Lock()

    def deja(self, red: str, cuanto: float, partes=1) -> bool:
        """¿Le queda algo? Se le descuenta lo que vaya a gastar, aunque se quede debiendo: así no se gasta nada en quien no tiene para lo que pide."""
        t = time.monotonic()
        with self.ojo:
            if t > self.contadas + 1:  # una vez por segundo: cuántas están pidiendo, y cuánto hay para todas
                self.redes = {r: x for r, x in self.redes.items() if t - x[1] < 60}
                if len(self.redes) > 10000:
                    self.redes = dict(sorted(self.redes.items(), key=lambda x: -x[1][1])[:5000])
                self.piden = sum(n for _, visto, n in self.redes.values() if t - visto < 5)
                uso, self.usado = (time.process_time() - self.usado) / (t - self.contadas), time.process_time()
                self.todo, self.contadas = min(self.sobra, self.todo * 1.5 ** min(20.0, t - self.contadas)) if uso < OCUPADO else max(self.menos, self.todo / 2), t
            self.piden += partes * (red not in self.redes)
            toca = self.todo * partes / max(2, self.piden)
            reserva = self.RESERVA * min(toca, self.menos / 2)  # cien que llegan a la vez no traen cien reservas enteras
            tenia, visto, _ = self.redes.get(red, (reserva, t, 0))
            tiene = min(reserva, tenia + (t - visto) * toca)
            self.redes[red] = (tiene - cuanto * (tiene > 0), t, partes)
            return tiene > 0

    def cobra(self, red: str, cuanto: float) -> None:
        """Lo que ya se ha gastado, y no se sabía: se le descuenta aunque se quede debiendo."""
        with self.ojo:
            if red in self.redes:
                self.redes[red] = (self.redes[red][0] - cuanto, *self.redes[red][1:])


class Linea:
    """La línea de subida. Lo que se manda a quien no ha firmado nada espera a lo de los demás: mientras a alguno se le esté mandando algo grande, entre todos aquellos se llevan la cuarta parte."""
    TROZO = 1 << 16

    def __init__(self):
        self.van, self.cabe, self.ojo, self.turno = 0, 10e6, threading.Lock(), threading.Lock()  # cuántos envíos grandes hay de los demás, y a cuántos bytes por segundo van

    @contextmanager
    def primero(self, n: int):
        t = time.monotonic()
        with self.ojo:
            self.van += 1
        try:
            yield
        finally:
            with self.ojo:
                self.van -= 1
                if n > 4 << 20:  # de los cortos no se sabe: se quedan en la memoria del sistema
                    self.cabe += 0.3 * (n / max(1e-3, time.monotonic() - t) - self.cabe)

    def cede(self) -> None:
        with self.turno:
            if self.van:
                time.sleep(min(1.0, 4 * self.TROZO / max(1e5, self.cabe)))


class Ritmo:
    """Como mucho `veces` peticiones de una misma dirección cada `segundos`."""

    def __init__(self, veces: int, segundos: float):
        self.veces, self.segundos, self.vistas, self.ojo = veces, segundos, {}, threading.Lock()

    def deja(self, quien: str) -> bool:
        t = time.monotonic()
        with self.ojo:
            v = self.vistas.setdefault(quien, deque())
            while v and v[0] < t - self.segundos:
                v.popleft()
            if len(self.vistas) > 10000:  # muchas direcciones distintas: se olvidan todas antes que llenar la memoria
                self.vistas = {quien: v}
            if len(v) >= self.veces:
                return False
            v.append(t)
            return True


def caben_abiertas() -> int:
    """Cuántos ficheros y conexiones puede tener abiertos a la vez este programa, después de pedirle más al sistema: de serie, en Linux, suelen ser 1.024."""
    try:
        import resource
        hay, tope = resource.getrlimit(resource.RLIMIT_NOFILE)
        quiero = 8192 if tope == resource.RLIM_INFINITY else min(8192, tope)
        if hay != resource.RLIM_INFINITY and hay < quiero:
            resource.setrlimit(resource.RLIMIT_NOFILE, (quiero, tope))
            hay = quiero
        return 8192 if hay == resource.RLIM_INFINITY else hay
    except (ImportError, OSError, ValueError):
        return 1024


def de_aqui(ip: str) -> bool:
    return ip.startswith("127.")


class Cupo:
    """Lo que ocupa en la memoria lo que está mandando la gente. Cada cual, la cuarta parte como mucho, y aquellos de los que no se sabe nada, entre todos otra: así no dejan sin sitio a los demás."""

    def __init__(self, todo: int):
        self.todo, self.hay, self.ojo = todo, {}, threading.Lock()

    @contextmanager
    def sitio(self, quien: str, n: int):
        with self.ojo:
            suyo = self.hay.get(quien, 0)
            if sum(self.hay.values()) + n > self.todo or suyo and suyo + n > self.todo // 4:
                raise No(503, "ahora mismo no me cabe: prueba otra vez en un momento")
            self.hay[quien] = suyo + n
        try:
            yield
        finally:
            with self.ojo:
                self.hay[quien] -= n
                if not self.hay[quien]:
                    del self.hay[quien]


class Comun(bytes):
    """Lo que se manda igual a todos: está una sola vez en la memoria, y no gasta del cupo de nadie."""


def movidos(s: socket.socket) -> int:
    """Bytes que han cruzado de verdad por una conexión, en los dos sentidos: los que han llegado y los que el otro ha confirmado. Lo dice Linux; donde no se sepa, cero."""
    try:
        return sum(struct.unpack_from("=QQ", s.getsockopt(socket.IPPROTO_TCP, socket.TCP_INFO, 136), 120))
    except (OSError, AttributeError, struct.error):
        return 0


class Conexion:
    """Una conexión abierta. `clase` y `sitio`: con quiénes se cuenta. `hasta`: cuándo se le corta si no ha acabado lo que está haciendo; None, no ha pedido nada, o ha pedido que se le avise cuando pase algo;
    infinito, espera a que se le conteste."""

    def __init__(self, ip: str, clase=TRABAJA):
        self.ip, self.clase, self.sitio, self.desde, self.hasta, self.van = ip, clase, red_de(ip) if clase == NADIE else ip, time.monotonic(), None, 0

    def empieza(self, s, plazo) -> None:
        self.desde, self.van = time.monotonic(), movidos(s)
        self.hasta = None if plazo is None else self.desde + plazo


class Carpeta:
    """Unos resultados, para que se puedan recoger. Lo que se puede hacer además lo añade cada cual en `leer` y `escribir`. `abierta`: puede llamar cualquiera, y a quien no ha firmado nada se le atiende con lo
    que sobra."""
    abierta = False

    def __init__(self, carpeta, invitacion: str, publica=None):
        self.dir, self.invitacion, self.publica = Path(carpeta), invitacion, Path(publica or carpeta)

    def ficheros(self) -> dict:
        return listar(self.publica)

    def antes(self, ip: str, largo: int) -> None:
        """Antes de leer lo que manda alguien: aquí se le puede decir que no sin gastar nada en él."""

    def vale(self, h, metodo: str, ruta: str, cuerpo: bytes, resumen="") -> bool:
        """Quién puede pedir algo más que leer: quien tenga la invitación. En una carrera abierta, quien firme con su cuenta (relevo.py). `resumen`: el sha256 del cuerpo, si aún no se ha leído."""
        return firmas.vale(self.invitacion, h.get("X-Equipo") or "", metodo, ruta, h.get("X-Hora") or "0", cuerpo, h.get("X-Firma") or "", time.time(), resumen)

    def conocido(self, nombre: str) -> bool:
        """¿Lo que manda ese equipo, que ha firmado bien, tiene su propio sitio? Con invitación, siempre."""
        return True

    def clase(self, nombre: str) -> int:
        """Lo que dice de quien llama desde una dirección que haya firmado bien ese equipo. Con invitación no hace falta más."""
        return TRABAJA

    def de_antes(self, ruta: str, q: dict):
        """Lo mismo, si lo que piden es de otra carrera que ya acabó y se guarda aquí. None si no."""
        return None

    def leer(self, ruta: str, q: dict):
        """Lo que se contesta a una lectura: un diccionario, unos bytes o la ruta de un fichero."""
        raise No(404, "no existe")

    def escribir(self, ruta: str, q: dict, nombre: str, cuerpo: bytes) -> dict:
        """Lo que se contesta a una petición ya comprobada del equipo `nombre`."""
        raise No(404, "no existe")


def servidor(casa: Carpeta, puerto: int, ritmo=(300, 60.0)) -> ThreadingHTTPServer:
    lectura, todo, cupo, salida = Ritmo(*ritmo), Ritmo(*POR_MINUTO), Cupo(A_LA_VEZ), Cupo(A_LA_VEZ)
    hay = caben_abiertas()
    todas, aparcan = lambda: min(CONEXIONES[-1], max(100, hay - 300)), max(0, min(APARCADAS[0], hay - CONEXIONES[-1] - 300))  # sin quedarse sin ficheros para lo demás
    quienes, gasto, linea, turno, listando = Quienes(casa.abierta), [Reparto(x, DE_SOBRA) for x in GASTO], Linea(), threading.Lock(), threading.Lock()
    ahora_no = b"HTTP/1.1 429 Too Many Requests\r\nContent-Type: application/json\r\nContent-Length: %d\r\nRetry-After: 5\r\nConnection: close\r\n\r\n%s" % (len(ESPERA := json.dumps({"error": SEGUIDAS}).encode()), ESPERA)

    class Ventana(BaseHTTPRequestHandler):
        protocol_version, timeout = "HTTP/1.1", 120

        def log_message(self, *_):
            pass

        def plazo(self, bytes_: float | None = 0) -> None:  # None: no ha pedido nada. math.inf: lo que se tarde en contestarle no es culpa suya
            if c := self.server.abiertas.get(self.connection):
                c.empieza(self.connection, None if bytes_ is None else GRACIA + bytes_ / LENTO)

        def handle_one_request(self) -> None:
            self.plazo(None)
            super().handle_one_request()

        def parse_request(self) -> bool:  # ya ha llegado la primera línea: las demás, enseguida
            self.plazo()
            return super().parse_request()

        def nadie(self) -> bool:
            """¿No se sabe nada de quien llama?"""
            return quienes.clase(self.client_address[0]) == NADIE

        def cobrar(self, cuanto: float) -> None:
            """Cada cual gasta de lo que hay para todos los que están como él. Si a su sitio ya no le queda, se le dice que no, y hasta que le quede tampoco puede llamar (`verify_request`)."""
            k = quienes.clase(ip := self.client_address[0])
            if casa.abierta and not de_aqui(ip) and not gasto[k].deja(ip if k else red_de(ip), cuanto, quienes.partes(ip, k)):
                self.close_connection = True
                raise No(429, SEGUIDAS)

        def por_turno(self, f):
            """Lo que cuesta procesador, para quien no ha firmado nada, de uno en uno: por muchos que pidan a la vez, a los demás solo les quitan el sitio de uno."""
            if not self.nadie():
                return f()
            if not turno.acquire(timeout=5.0):
                raise No(503, "ahora mismo no me da tiempo: prueba otra vez en un momento")
            try:
                return f()
            finally:
                turno.release()

        def preparar(self, x) -> tuple:
            return (x, "") if isinstance(x, Path) else (x, "application/octet-stream") if isinstance(x, (bytes, memoryview)) else (json.dumps(x, ensure_ascii=False).encode(), "application/json")

        def responder(self, codigo: int, x) -> None:
            self.enviar(codigo, *self.preparar(x))

        def enviar(self, codigo: int, b, tipo: str) -> None:
            if isinstance(b, Path):
                return self.enviar_fichero(b)
            ip, nadie = self.client_address[0], self.nadie()
            if nadie and len(b) > CORTO_ES and tipo == "application/json":
                gasto[NADIE].cobra(red_de(ip), len(b) / 1e5)
            # Una lista de apuntes son hasta 32 MB, y se queda en la memoria hasta que quien la pide se la lleva.
            with nullcontext() if isinstance(b, Comun) or len(b) <= CORTO_ES else salida.sitio("" if nadie else ip, len(b)):
                self.cabeza(codigo, len(b), tipo)
                self.mandar([b], len(b))

        def mandar(self, trozos, n: int) -> None:
            """A trozos: el límite de tiempo es para cada uno. Enteros, 122 MB no llegaban por una línea de menos de 1 MB/s."""
            if n <= CORTO_ES:
                for b in trozos:
                    self.wfile.write(b)
            elif self.nadie():
                for b in trozos:
                    v, i = memoryview(b), 0
                    while i < len(v):
                        linea.cede()
                        i += self.connection.send(v[i:i + linea.TROZO])
            else:
                with linea.primero(n):
                    for b in trozos:
                        v = memoryview(b)
                        for i in range(0, len(v), 1 << 20):
                            self.wfile.write(v[i:i + (1 << 20)])

        def cabeza(self, codigo: int, largo: int, tipo: str) -> None:
            self.plazo(largo)
            self.send_response(codigo)
            self.send_header("Content-Type", tipo)
            self.send_header("Content-Length", str(largo))
            self.end_headers()

        def enviar_fichero(self, f: Path) -> None:
            visto = _vistos.get(str(f))
            if isinstance(visto, bytes):
                return self.responder(200, visto)
            with open(f, "rb") as x:
                n = os.fstat(x.fileno()).st_size  # si crece mientras se manda, lo nuevo se queda para otra vez
                n = faltan = min(n, visto or n)
                self.cabeza(200, n, "text/plain; charset=utf-8" if f.suffix in DE_TEXTO else "application/octet-stream")

                def trozos():
                    nonlocal faltan
                    while faltan and (b := x.read(min(faltan, 1 << 20))):
                        faltan -= len(b)
                        yield b
                self.mandar(trozos(), n)
            self.close_connection |= bool(faltan)

        def atender(self, f) -> None:
            self.plazo(math.inf)
            try:
                f()
            except No as e:
                self.responder(e.codigo, {"error": str(e)})
            except (KeyError, ValueError, TypeError, AttributeError) as e:
                self.responder(400, {"error": f"petición mal hecha: {type(e).__name__}"})
            except FileNotFoundError:  # estaba hace un momento y ya no; sin contestar, quien pregunta insistiría un buen rato
                self.responder(404, {"error": "ya no está"})
            except OSError:  # se ha ido a mitad
                self.close_connection = True

        def con_firma(self, cuerpo=b"", resumen="") -> None:
            self.cobrar(FIRMA)
            if not self.por_turno(lambda: casa.vale(self.headers, self.command, self.path, cuerpo, resumen)):
                raise No(401, "firma no válida (¿la hora del ordenador está bien?)")
            nombre, ip = self.headers.get("X-Equipo") or "", self.client_address[0]
            quienes.firma(ip, nombre, casa.clase(nombre))
            self.server.sube(self.connection, quienes.clase(ip))

        def do_GET(self):
            self.atender(self.leer)

        def do_POST(self):
            self.atender(self.escribir)

        def partes(self) -> tuple[str, dict]:
            u = urlsplit(self.path)
            return u.path, {k: v[0] for k, v in parse_qs(u.query).items()}

        def leer(self):
            ruta, q = self.partes()
            if ruta == "/recogido":
                self.con_firma()
                (casa.publica / "recogido").write_text("si\n")
                return self.responder(200, {})
            self.cobrar(CUESTA.get(ruta, 1.0))
            if "c" in q and (x := casa.de_antes(ruta, q)) is not None:
                if not lectura.deja(self.client_address[0]):
                    raise No(429, SEGUIDAS)
                return self.responder(200, x)
            if ruta in ("/ficheros", "/fichero"):
                if not lectura.deja(self.client_address[0]):
                    raise No(429, SEGUIDAS)
                if ruta == "/fichero" and not publico(casa.publica, q["ruta"]):
                    raise No(404, "no existe")
                if ruta == "/fichero":
                    return self.responder(200, casa.publica / q["ruta"])
                if not listando.acquire(timeout=20.0):  # la primera vez se leen todos enteros
                    raise No(503, "ahora mismo no me da tiempo: prueba otra vez en un momento")
                try:
                    r = casa.ficheros()
                finally:
                    listando.release()
                self.responder(200, r)
            elif not de_aqui(self.client_address[0]) and not todo.deja(self.client_address[0]):
                raise No(429, SEGUIDAS)
            elif "espera" in q:  # esperar es gratis, y no hace falta firmar nada: mientras, su sitio puede ser de otro
                self.plazo(None)
                r = casa.leer(ruta, q | {"sigue": lambda: self.connection in self.server.abiertas, "prisa": not self.nadie()})
                self.plazo()
                self.responder(200, r)
            else:
                self.enviar(200, *self.por_turno(lambda: self.preparar(casa.leer(ruta, q))))

        def escribir(self):
            largo = int(self.headers.get("Content-Length") or 0)
            if not 0 <= largo <= MAX_CUERPO:
                self.close_connection = True
                raise No(413, "demasiado grande")
            self.close_connection, sigue = True, self.close_connection  # si se le dice que no sin leer lo que manda, esa conexión ya no sirve
            casa.antes(self.client_address[0], largo)
            nombre, resumen, sitio = self.headers.get("X-Equipo") or "", self.headers.get("X-Resumen") or "", "cortos"
            if largo > CORTO_ES:  # lo largo no se empieza a leer sin saber de quién es: la firma cubre su sha256, y ese viene en las cabeceras
                if resumen:
                    self.con_firma(resumen=resumen)
                sitio = nombre if resumen and casa.conocido(nombre) else ""
            with cupo.sitio(sitio, largo):
                self.plazo(largo)
                cuerpo = self.rfile.read(largo)
                if len(cuerpo) != largo:
                    raise OSError("cortado")
                self.plazo(math.inf)
                self.close_connection = sigue
                if largo <= CORTO_ES or not resumen:
                    self.con_firma(cuerpo)
                elif hashlib.sha256(cuerpo).hexdigest() != resumen:
                    raise No(401, "lo que ha llegado no es lo que dice su firma")
                self.responder(200, casa.escribir(*self.partes(), nombre, cuerpo))

    class Servidor(ThreadingHTTPServer):
        daemon_threads, request_queue_size, allow_reuse_address = True, 512, True

        def __init__(self, *a):
            self.aparcadas, self.repasa = deque(), 0.0  # (hasta cuándo, conexión); y cuándo toca volver a mirar los plazos
            self.abiertas: dict = {}  # {conexión: Conexion}
            self.sitios: dict[tuple, dict] = {}  # lo mismo, por clase y sitio
            self.cuantas, self.puerta, self.quienes = [0, 0, 0], threading.RLock(), quienes
            super().__init__(*a)
            self.socket.setblocking(False)

        def _handle_request_noblock(self) -> None:
            """Todas las que estén llamando, de una vez: si alguien llama sin parar, quien llega detrás no tiene que esperar a que se vuelva a mirar por cada una."""
            for _ in range(256):
                try:
                    s, de = self.socket.accept()
                except BlockingIOError:  # ya no hay más
                    return
                except OSError:  # no caben más ficheros abiertos
                    for _ in range(min(100, len(self.aparcadas))):
                        self.aparcadas.popleft()[1].close()
                    return time.sleep(0.01)
                try:
                    if self.verify_request(s, de):
                        self.process_request(s, de)
                    else:
                        self._ahora_no(s)
                except Exception:  # noqa: BLE001  lo de una no puede parar a las demás
                    self.handle_error(s, de)
                    self.shutdown_request(s)

        def _ahora_no(self, s) -> None:
            """Se le contesta sin gastar en él ni un hilo, y sin leer lo que pide. Y se le deja ahí: quien lo entienda, colgará él."""
            try:
                s.setblocking(False)
                s.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 4096)
                s.send(ahora_no)
            except OSError:
                return s.close()
            if len(self.aparcadas) >= aparcan:
                return s.close()
            self.aparcadas.append((time.monotonic() + APARCADAS[1], s))

        def _apuntar(self, s, c: Conexion) -> None:
            self.abiertas[s] = self.sitios.setdefault((c.clase, c.sitio), {})[s] = c
            self.cuantas[c.clase] += 1

        def _borrar(self, s) -> Conexion | None:
            with self.puerta:
                if c := self.abiertas.pop(s, None):
                    self.cuantas[c.clase] -= 1
                    suyas = self.sitios[c.clase, c.sitio]
                    del suyas[s]
                    if not suyas:
                        del self.sitios[c.clase, c.sitio]
                return c

        def sube(self, s, clase: int) -> None:
            """Ya se sabe algo de quien llama por esa conexión: cuenta con los suyos."""
            with self.puerta:
                if (c := self.abiertas.get(s)) and clase > c.clase:
                    self._borrar(s)
                    c.clase, c.sitio = clase, c.ip
                    self._apuntar(s, c)

        def verify_request(self, peticion, de) -> bool:
            """¿Cabe otra conexión de su clase, y de su sitio? Si no, se cierran unas cuantas de las que no hacen nada. A lo que viene de este ordenador, que es el programa que lleva la mesa, nunca se le dice
            que no."""
            c = Conexion(ip := de[0], quienes.clase(ip))
            with self.puerta:
                suyas, tope, partes = self.sitios.get((c.clase, c.sitio), {}), min(CONEXIONES[c.clase], todas()), quienes.cuantas(ip, c.clase)
                caben = max(POR_SITIO[c.clase], POR_CUENTA * partes)
                if not de_aqui(ip):
                    if casa.abierta and not gasto[c.clase].deja(c.sitio, LLAMAR, quienes.partes(ip, c.clase)):
                        return False
                    if len(suyas) >= caben and not self._hacer_sitio(suyas, caben // 10 + 1):
                        return False
                    if sum(self.cuantas[:c.clase + 1]) >= tope or len(self.abiertas) >= todas():
                        iguales = sum(quienes.cuantas(s, k) for k, s in self.sitios if k <= c.clase)
                        # Con todo lleno, quien ya tiene lo que le toca no echa a nadie.
                        if len(suyas) >= max(POR_SITIO[0] // 4, tope * partes // max(1, iguales)) or not self._hacer_sitio({s: x for s, x in self.abiertas.items() if x.clase <= c.clase}, tope // 10 + 1):
                            return False
                self._apuntar(peticion, c)
            return True

        def _hacer_sitio(self, de: dict, cuantas: int) -> int:
            """Cierra las que ocupan sin hacer nada: primero las de quien no ha firmado nada, y entre ellas las del sitio que tiene más; las que no han pedido nada antes que las que menos mueven. Estar a medias
            de pedir algo es gratis; quien de verdad manda o se lleva algo mueve bytes, y a quien acaba de llegar se le da un segundo."""
            ahora, peor = time.monotonic(), []
            for s, c in de.items():
                van = c.clase, -len(self.sitios[c.clase, c.sitio])
                if c.hasta is None:
                    peor.append((*van, -1.0, c.desde, id(s), s))
                elif c.hasta < math.inf and ahora - c.desde > 1 and (va := (movidos(s) - c.van) / (ahora - c.desde)) < LENTO:
                    peor.append((*van, va, c.desde, id(s), s))
            for *_, s in sorted(peor)[:cuantas]:
                self.cortar(s)
            return len(peor)

        def cortar(self, s) -> None:
            self._borrar(s)
            try:
                s.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass

        def service_actions(self) -> None:  # dos veces por segundo, o más si llaman muchos
            if (ahora := time.monotonic()) < self.repasa:
                return
            self.repasa = ahora + 0.4
            for s, c in list(self.abiertas.items()):
                if c.hasta is not None and c.hasta < ahora:
                    self.cortar(s)
            while self.aparcadas and self.aparcadas[0][0] < ahora:
                self.aparcadas.popleft()[1].close()

        def server_close(self) -> None:
            super().server_close()
            while self.aparcadas:
                self.aparcadas.popleft()[1].close()

        def shutdown_request(self, peticion) -> None:
            self._borrar(peticion)
            super().shutdown_request(peticion)

        def handle_error(self, peticion, de):
            if not isinstance(sys.exception(), OSError):  # si se ha ido antes de oír la respuesta, no hay nada que contar
                super().handle_error(peticion, de)

    return Servidor(("0.0.0.0", puerto), Ventana)


def invitacion() -> str:
    x = os.environ.get("ENJAMBRE_INVITACION") or ""
    if len(x) < 16:
        raise SystemExit("falta ENJAMBRE_INVITACION (16 letras o más): con ella saca su clave cada equipo")
    return x


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--carpeta", required=True)
    p.add_argument("--puerto", type=int, default=8080)
    a = p.parse_args()
    servidor(Carpeta(a.carpeta, invitacion()), a.puerto).serve_forever()


if __name__ == "__main__":
    main()
