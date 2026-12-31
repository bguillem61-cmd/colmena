"""Lo que una máquina deja ver desde fuera. Leer sus resultados es libre, con un límite de ritmo; todo lo demás va firmado.

Solo biblioteca estándar: sirve en cualquier imagen que traiga Python. La mesa usa esta misma ventana y le añade lo suyo.

    ENJAMBRE_INVITACION=… python -m enjambre.ventana --carpeta RESULTADOS --puerto 8080
"""

from __future__ import annotations

import argparse
import hashlib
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
CONEXIONES, POR_IP = 500, 40  # abiertas a la vez, en total y de cada dirección
POCAS = 8  # las que tiene una dirección sin que se la mire como a quien quiere quedárselas todas
POR_MINUTO = (6000, 60.0)  # lecturas de una misma dirección: contestar a algunas cuesta una firma
GRACIA, LENTO = 30.0, 50_000  # segundos para mandar o llevarse algo, y además uno por cada tantos bytes: a quien va más despacio se le corta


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
    """Una conexión abierta. `hasta`: cuándo se le corta si no ha acabado lo que está haciendo; None, no ha pedido nada, o ha pedido que se le avise cuando pase algo; infinito, espera a que se le conteste."""

    def __init__(self, ip: str):
        self.ip, self.desde, self.hasta, self.van = ip, time.monotonic(), None, 0

    def empieza(self, s, plazo) -> None:
        self.desde, self.van = time.monotonic(), movidos(s)
        self.hasta = None if plazo is None else self.desde + plazo


class Carpeta:
    """Unos resultados, para que se puedan recoger. Lo que se puede hacer además lo añade cada cual en `leer` y `escribir`."""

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

    def leer(self, ruta: str, q: dict):
        """Lo que se contesta a una lectura: un diccionario, unos bytes o la ruta de un fichero."""
        raise No(404, "no existe")

    def escribir(self, ruta: str, q: dict, nombre: str, cuerpo: bytes) -> dict:
        """Lo que se contesta a una petición ya comprobada del equipo `nombre`."""
        raise No(404, "no existe")


def servidor(casa: Carpeta, puerto: int, ritmo=(300, 60.0)) -> ThreadingHTTPServer:
    lectura, todo, cupo, salida = Ritmo(*ritmo), Ritmo(*POR_MINUTO), Cupo(A_LA_VEZ), Cupo(A_LA_VEZ)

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

        def responder(self, codigo: int, x) -> None:
            if isinstance(x, Path):
                return self.enviar_fichero(x)
            b, tipo = (x, "application/octet-stream") if isinstance(x, (bytes, memoryview)) else (json.dumps(x, ensure_ascii=False).encode(), "application/json")
            # Una lista de apuntes son hasta 32 MB, y se queda en la memoria hasta que quien la pide se la lleva.
            with nullcontext() if isinstance(b, Comun) or len(b) <= CORTO_ES else salida.sitio(self.client_address[0], len(b)):
                self.cabeza(codigo, len(b), tipo)
                v = memoryview(b)  # a trozos: el límite de tiempo es para cada uno. Enteros, 122 MB no llegaban por una línea de menos de 1 MB/s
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
                faltan = os.fstat(x.fileno()).st_size  # si crece mientras se manda, lo nuevo se queda para otra vez
                faltan = min(faltan, visto or faltan)
                self.cabeza(200, faltan, "text/plain; charset=utf-8" if f.suffix in DE_TEXTO else "application/octet-stream")
                while faltan and (b := x.read(min(faltan, 1 << 20))):
                    self.wfile.write(b)
                    faltan -= len(b)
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
            if not casa.vale(self.headers, self.command, self.path, cuerpo, resumen):
                raise No(401, "firma no válida (¿la hora del ordenador está bien?)")

        def do_GET(self):
            self.atender(self.leer)

        def do_POST(self):
            self.atender(self.escribir)

        def partes(self) -> tuple[str, dict]:
            u = urlsplit(self.path)
            return u.path, {k: v[0] for k, v in parse_qs(u.query).items()}

        def leer(self):
            ruta, q = self.partes()
            if ruta in ("/ficheros", "/fichero"):
                if not lectura.deja(self.client_address[0]):
                    raise No(429, "demasiadas peticiones seguidas: espera un poco")
                if ruta == "/fichero" and not publico(casa.publica, q["ruta"]):
                    raise No(404, "no existe")
                self.responder(200, casa.ficheros() if ruta == "/ficheros" else casa.publica / q["ruta"])
            elif ruta == "/recogido":
                self.con_firma()
                (casa.publica / "recogido").write_text("si\n")
                self.responder(200, {})
            elif not de_aqui(self.client_address[0]) and not todo.deja(self.client_address[0]):
                raise No(429, "demasiadas peticiones seguidas: espera un poco")
            elif "espera" in q:
                self.plazo(None)  # esperar es gratis, y no hace falta firmar nada: mientras, su sitio puede ser de otro
                r = casa.leer(ruta, q | {"sigue": lambda: self.connection in self.server.abiertas})
                self.plazo()
                self.responder(200, r)
            else:
                self.responder(200, casa.leer(ruta, q))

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
        daemon_threads, request_queue_size, allow_reuse_address = True, 64, True

        def __init__(self, *a):
            self.abiertas: dict = {}  # {conexión: Conexion}
            super().__init__(*a)

        def verify_request(self, peticion, de) -> bool:
            """¿Cabe otra conexión? Si no, se cierran unas cuantas de las que no hacen nada. A lo que viene de este ordenador, que es el programa que lleva la mesa, nunca se le dice que no."""
            ip = de[0]
            if not de_aqui(ip):
                l = list(self.abiertas.items())
                de_cada = Counter(c.ip for _, c in l)
                if de_cada[ip] >= POR_IP and not self._hacer_sitio([(s, c) for s, c in l if c.ip == ip], de_cada, POR_IP // 10 + 1):
                    return False
                # Con todo lleno, quien ya tiene lo que le toca no echa a nadie.
                if len(l) >= CONEXIONES and (de_cada[ip] >= max(POCAS, CONEXIONES // len(de_cada)) or not self._hacer_sitio(l, de_cada, CONEXIONES // 10 + 1)):
                    return False
            self.abiertas[peticion] = Conexion(ip)
            return True

        def _hacer_sitio(self, l: list, de_cada: Counter, cuantas: int) -> int:
            """Cierra las que ocupan sin hacer nada, y empieza por la dirección que tiene más: primero las que no han pedido nada, y después las que menos mueven. Estar a medias de pedir algo es gratis, y con
            unas pocas direcciones se podrían tener ocupadas todas; quien de verdad manda o se lleva algo mueve bytes, y a quien acaba de llegar se le da un segundo."""
            ahora, peor = time.monotonic(), []
            for s, c in l:
                if c.hasta is None:
                    peor.append((-de_cada[c.ip], -1.0, c.desde, id(s), s))
                elif c.hasta < math.inf and ahora - c.desde > 1 and (va := (movidos(s) - c.van) / (ahora - c.desde)) < LENTO:
                    peor.append((-de_cada[c.ip], va, c.desde, id(s), s))
            for *_, s in sorted(peor)[:cuantas]:
                self.cortar(s)
            return len(peor)

        def cortar(self, s) -> None:
            self.abiertas.pop(s, None)
            try:
                s.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass

        def service_actions(self) -> None:  # dos veces por segundo
            ahora = time.monotonic()
            for s, c in list(self.abiertas.items()):
                if c.hasta is not None and c.hasta < ahora:
                    self.cortar(s)

        def shutdown_request(self, peticion) -> None:
            self.abiertas.pop(peticion, None)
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
