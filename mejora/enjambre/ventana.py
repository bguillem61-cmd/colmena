"""Lo que una máquina deja ver desde fuera. Leer sus resultados es libre, con un límite de ritmo; todo lo demás va firmado.

Solo biblioteca estándar: sirve en cualquier imagen que traiga Python. La mesa usa esta misma ventana y le añade lo suyo.

    ENJAMBRE_INVITACION=… python -m enjambre.ventana --carpeta RESULTADOS --puerto 8080
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import sys
import threading
import time
from collections import deque
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from . import firmas

MAX_CUERPO = 512 << 20
DE_TEXTO = (".json", ".jsonl", ".md", ".txt")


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


class Carpeta:
    """Unos resultados, para que se puedan recoger. Lo que se puede hacer además lo añade cada cual en `leer` y `escribir`."""

    def __init__(self, carpeta, invitacion: str, publica=None):
        self.dir, self.invitacion, self.publica = Path(carpeta), invitacion, Path(publica or carpeta)

    def ficheros(self) -> dict:
        return listar(self.publica)

    def antes(self, ip: str, largo: int) -> None:
        """Antes de leer lo que manda alguien: aquí se le puede decir que no sin gastar nada en él."""

    def vale(self, h, metodo: str, ruta: str, cuerpo: bytes) -> bool:
        """Quién puede pedir algo más que leer: quien tenga la invitación. En una carrera abierta, quien firme con su cuenta (relevo.py)."""
        return firmas.vale(self.invitacion, h.get("X-Equipo") or "", metodo, ruta, h.get("X-Hora") or "0", cuerpo, h.get("X-Firma") or "", time.time())

    def leer(self, ruta: str, q: dict):
        """Lo que se contesta a una lectura: un diccionario, unos bytes o la ruta de un fichero."""
        raise No(404, "no existe")

    def escribir(self, ruta: str, q: dict, nombre: str, cuerpo: bytes) -> dict:
        """Lo que se contesta a una petición ya comprobada del equipo `nombre`."""
        raise No(404, "no existe")


def servidor(casa: Carpeta, puerto: int, ritmo=(300, 60.0)) -> ThreadingHTTPServer:
    lectura = Ritmo(*ritmo)

    class Ventana(BaseHTTPRequestHandler):
        protocol_version, timeout = "HTTP/1.1", 120

        def log_message(self, *_):
            pass

        def responder(self, codigo: int, x) -> None:
            if isinstance(x, Path):
                return self.enviar_fichero(x)
            b, tipo = (x, "application/octet-stream") if isinstance(x, (bytes, memoryview)) else (json.dumps(x, ensure_ascii=False).encode(), "application/json")
            self.cabeza(codigo, len(b), tipo)
            v = memoryview(b)  # a trozos: el límite de tiempo es para cada uno. Enteros, 122 MB no llegaban por una línea de menos de 1 MB/s
            for i in range(0, len(v), 1 << 20):
                self.wfile.write(v[i:i + (1 << 20)])

        def cabeza(self, codigo: int, largo: int, tipo: str) -> None:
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

        def con_firma(self, cuerpo=b"") -> None:
            if not casa.vale(self.headers, self.command, self.path, cuerpo):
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
            else:
                self.responder(200, casa.leer(ruta, q))

        def escribir(self):
            largo = int(self.headers.get("Content-Length") or 0)
            if not 0 <= largo <= MAX_CUERPO:
                self.close_connection = True
                raise No(413, "demasiado grande")
            self.close_connection, sigue = True, self.close_connection
            casa.antes(self.client_address[0], largo)
            self.close_connection = sigue
            cuerpo = self.rfile.read(largo)
            if len(cuerpo) != largo:
                raise OSError("cortado")
            self.con_firma(cuerpo)
            self.responder(200, casa.escribir(*self.partes(), self.headers.get("X-Equipo") or "", cuerpo))

    class Servidor(ThreadingHTTPServer):
        daemon_threads, request_queue_size, allow_reuse_address = True, 64, True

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
