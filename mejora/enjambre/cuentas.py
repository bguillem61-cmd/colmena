"""Cuentas en vez de invitación: cada equipo y cada mesa firma con la clave de la cuenta en la que cobra, y entra quien quiera.

Es la misma firma que en el resto de la red (`interno/sobre`): secp256k1 y `personal_sign` sobre "rv1/" + tipo + "\\n" + sha256 del cuerpo. Un mensaje firmado
aquí lo abre el programa de Go, y al revés (pruebas/firmas.json). Solo biblioteca estándar. Firmar o comprobar cuesta un par de milésimas; no está protegido contra
quien pueda cronometrar este ordenador por dentro, así que conviene una cuenta solo para esto.

    python -m enjambre.cuentas FICHERO        crea la clave si no existe y dice la cuenta

La clave puede estar en un fichero (`Cuenta`) o guardarla el programa que lanza a este, que firma lo que se le pide (`CuentaPor`).
"""

from __future__ import annotations

import base64
import functools
import hashlib
import hmac
import json
import os
import re
import secrets
import socket
import struct
import sys
import threading
import time
from pathlib import Path

from . import firmas

DIRECCION = re.compile(r"0x[0-9a-f]{40}")
HOLGURA = 300  # segundos que puede ir mal un reloj, como en firmas.py


class Falsa(ValueError):
    """Una firma o un mensaje que no puede ser."""


# --- keccak ---

M = (1 << 64) - 1
RC, _r = [], 1
for _ in range(24):
    _c = 0
    for _j in range(7):
        if _r & 1:
            _c |= 1 << ((1 << _j) - 1)
        _r = (_r << 1) ^ (0x171 if _r & 0x80 else 0)
    RC.append(_c)
_GIROS, _x, _y = [(0, 0, 0)], 1, 0  # (de dónde, adónde, cuánto se gira) de cada una de las 25 casillas
for _t in range(24):
    _GIROS.append((_x + 5 * _y, _y + 5 * ((2 * _x + 3 * _y) % 5), (_t + 1) * (_t + 2) // 2 % 64))
    _x, _y = _y, (2 * _x + 3 * _y) % 5


def keccak(m: bytes) -> bytes:
    p = bytearray(m) + b"\x01"
    p += bytes(-len(p) % 136)
    p[-1] |= 0x80
    a = [0] * 25
    for o in range(0, len(p), 136):
        for i, x in enumerate(struct.unpack_from("<17Q", p, o)):
            a[i] ^= x
        for rc in RC:
            c = [a[x] ^ a[x + 5] ^ a[x + 10] ^ a[x + 15] ^ a[x + 20] for x in range(5)]
            d = [c[x - 1] ^ ((c[(x + 1) % 5] << 1 | c[(x + 1) % 5] >> 63) & M) for x in range(5)]
            b = [0] * 25
            for de, a_, g in _GIROS:
                v = a[de] ^ d[de % 5]
                b[a_] = (v << g | v >> (64 - g)) & M
            a = [b[i] ^ (~b[i - i % 5 + (i + 1) % 5] & b[i - i % 5 + (i + 2) % 5]) for i in range(25)]
            a[0] ^= rc
    return struct.pack("<4Q", *a[:4])


# --- secp256k1: puntos en coordenadas de Jacobi, y^2 = x^3 + 7 ---

P = 2**256 - 2**32 - 977
N = 0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141
G = (0x79BE667EF9DCBBAC55A06295CE870B07029BFCDB2DCE28D959F2815B16F81798, 0x483ADA7726A3C4655DA4FBFC0E1108A8FD17B448A68554199C47D08FFB10D4B8, 1)
CERO = (0, 1, 0)


def _doble(p):
    x, y, z = p
    if not y or not z:
        return CERO
    a = y * y % P
    s, m = 4 * x * a % P, 3 * x * x % P
    x3 = (m * m - 2 * s) % P
    return x3, (m * (s - x3) - 8 * a * a) % P, 2 * y * z % P


def _suma(p, q):
    if not p[2]:
        return q
    if not q[2]:
        return p
    z1, z2 = p[2] * p[2] % P, q[2] * q[2] % P
    u1, u2 = p[0] * z2 % P, q[0] * z1 % P
    s1, s2 = p[1] * z2 % P * q[2] % P, q[1] * z1 % P * p[2] % P
    if u1 == u2:
        return _doble(p) if s1 == s2 else CERO
    h, r = u2 - u1, s2 - s1
    h2 = h * h % P
    h3, v = h * h2 % P, u1 * h2 % P
    x = (r * r - h3 - 2 * v) % P
    return x, (r * (v - x) - s1 * h3) % P, h * p[2] % P * q[2] % P


def _plano(p) -> tuple[int, int]:
    if not p[2]:
        raise Falsa("punto en el infinito")
    i = pow(p[2], -1, P)
    return p[0] * i * i % P, p[1] * pow(i, 3, P) % P


def _hasta15(p) -> list:
    t = [CERO, p]
    for _ in range(14):
        t.append(_suma(t[-1], p))
    return t


@functools.cache
def _tabla() -> list:
    """Para cada una de las 64 cifras hexadecimales, sus quince múltiplos de G ya hechos: multiplicar G son 64 sumas."""
    r, p = [], G
    for _ in range(64):
        r.append(_hasta15(p))
        p = _doble(r[-1][8])
    return r


def _por_g(k: int):
    r = CERO
    for fila in _tabla():
        r, k = _suma(r, fila[k & 15]), k >> 4
    return r


def _por(k: int, p):
    t, r = _hasta15(p), CERO
    for i in range(252, -4, -4):
        r = _doble(_doble(_doble(_doble(r))))
        if c := k >> i & 15:
            r = _suma(r, t[c])
    return r


# --- Firmar textos (personal_sign) ---


def _resumen(texto: str) -> int:
    m = texto.encode()
    return int.from_bytes(keccak(b"\x19Ethereum Signed Message:\n" + str(len(m)).encode() + m), "big")


def _direccion(x: int, y: int) -> str:
    return "0x" + keccak(x.to_bytes(32, "big") + y.to_bytes(32, "big"))[12:].hex()


def _sorteo_propio(d: int, z: int):
    """El número secreto de cada firma sale de la clave y del texto (RFC 6979): sin azar que pueda fallar, y las mismas firmas que en Go."""
    x, k, v = d.to_bytes(32, "big") + (z % N).to_bytes(32, "big"), bytes(32), b"\x01" * 32
    h = lambda k, m: hmac.new(k, m, hashlib.sha256).digest()
    for i in (b"\0", b"\1"):
        k = h(k, v + i + x)
        v = h(k, v)
    while True:
        v = h(k, v)
        if 0 < (n := int.from_bytes(v, "big")) < N:
            yield n
        k = h(k, v + b"\0")
        v = h(k, v)


def firmar_numero(d: int, z: int) -> tuple[int, int, int]:
    for k in _sorteo_propio(d, z):
        x, y = _plano(_por_g(k))
        r = x % N
        s = pow(k, -1, N) * (z + r * d) % N
        if r and s and x < N:
            v = y & 1
            return (r, N - s, v ^ 1) if s > N // 2 else (r, s, v)


def firmar(d: int, texto: str) -> str:
    r, s, v = firmar_numero(d, _resumen(texto))
    return "0x" + r.to_bytes(32, "big").hex() + s.to_bytes(32, "big").hex() + f"{27 + v:02x}"


def quien(texto: str, firma: str) -> str:
    """La dirección, en minúsculas, de quien firmó un texto. Las firmas maleables no valen."""
    if type(firma) is not str or not re.fullmatch("0x[0-9a-f]{130}", firma):
        raise Falsa("firma mal formada")
    r, s, v = int(firma[2:66], 16), int(firma[66:130], 16), int(firma[130:], 16) - 27
    if not (0 < r < N and 0 < s <= N // 2 and v in (0, 1)):
        raise Falsa("firma maleable")
    y2 = (pow(r, 3, P) + 7) % P
    y = pow(y2, (P + 1) // 4, P)
    if y * y % P != y2:
        raise Falsa("firma imposible")
    ri = pow(r, -1, N)
    return _direccion(*_plano(_suma(_por_g(-_resumen(texto) * ri % N), _por(s * ri % N, (r, y if y & 1 == v else P - y, 1)))))


# --- Mensajes firmados: los sobres de la red ---


def sha(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


def linea(o) -> str:
    return json.dumps(o, ensure_ascii=False, sort_keys=True, separators=(",", ":"), allow_nan=False)


def abrir(s: dict, tipo: str) -> tuple[str, str, dict]:
    """(identificador, quién lo firma, cuerpo) de un sobre de la red. Los de una carrera tienen que estar escritos justo como los escribe `sellar`: hay muchas formas de escribir lo mismo que un
    lector entiende y otro no (el de los puestos, en Go), y una carrera que las mesas siguieran y los puestos no pudieran leer se quedaría sin cobrar."""
    try:
        if type(s) is not dict or s.keys() != {"t", "c", "f"}:
            raise Falsa("al mensaje le falta algo, o le sobra")
        if s["t"] != tipo:
            raise Falsa(f"es de tipo {s['t']!r}, y se esperaba {tipo}")
        c = base64.b64decode(s["c"] + "=" * (-len(s["c"]) % 4), b"-_", validate=True)
        o = firmas.leer_json(c)
        if type(o) is not dict or tipo.startswith("enjambre/") and (linea(o).encode() != c or base64.urlsafe_b64encode(c).rstrip(b"=").decode() != s["c"]):
            raise Falsa("el cuerpo no se entiende, o no está escrito como toca")
        return sha(c), quien(f"rv1/{tipo}\n{sha(c)}", s["f"]), o
    except (KeyError, TypeError, ValueError, RecursionError) as e:
        raise e if isinstance(e, Falsa) else Falsa(f"mensaje mal hecho: {type(e).__name__}") from None


def de_peticion(carrera: str, metodo: str, ruta: str, hora: str, cuerpo: bytes, para: str, resumen="") -> str:
    """Lo que se firma en cada petición. Lleva la carrera y la cuenta de la mesa a la que va: quien la vea pasar, o la reciba, no la puede usar en otra."""
    return f"rv1/enjambre/peticion\n{carrera}\n{para}\n{metodo}\n{ruta}\n{hora}\n{resumen or sha(cuerpo)}"


class Cuenta:
    """Una clave de cobro. Nace en este ordenador y no sale de él."""

    def __init__(self, clave: int):
        if not 0 < clave < N:
            raise SystemExit("esa clave no vale")
        self._d = clave
        self.dir = _direccion(*_plano(_por_g(clave)))

    @classmethod
    def nueva(cls) -> Cuenta:
        return cls(secrets.randbelow(N - 1) + 1)

    @classmethod
    def de_fichero(cls, ruta) -> Cuenta:
        """La clave, en hexadecimal, de un fichero que solo puede leer su dueño. Si no existe se crea; nunca se escribe encima de otra."""
        ruta = Path(ruta)
        try:
            ruta.parent.mkdir(parents=True, exist_ok=True)
            with open(os.open(ruta, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "w", encoding="ascii") as f:
                f.write(f"{secrets.randbelow(N - 1) + 1:064x}\n")
                f.flush()
                os.fsync(f.fileno())
        except FileExistsError:
            pass
        t = ruta.read_text(encoding="ascii", errors="replace").strip().removeprefix("0x")
        if not re.fullmatch("[0-9a-fA-F]{64}", t):
            raise SystemExit(f"{ruta} no es una clave: tienen que ser 64 cifras hexadecimales")
        if os.name != "nt" and ruta.stat().st_mode & 0o077:
            ruta.chmod(0o600)
        return cls(int(t, 16))

    def firmar(self, texto: str) -> str:
        return firmar(self._d, texto)

    def firmar_numero(self, z: int) -> tuple[int, int, int]:
        """(r, s, paridad) de un resumen ya hecho: para las transacciones de la cadena."""
        return firmar_numero(self._d, z)

    def sellar(self, tipo: str, cuerpo: dict) -> dict:
        b = linea(cuerpo).encode()
        return {"t": tipo, "c": base64.urlsafe_b64encode(b).decode().rstrip("="), "f": self.firmar(f"rv1/{tipo}\n{sha(b)}")}

    def cabeceras(self, carrera: str, metodo: str, ruta: str, cuerpo: bytes = b"", para: str = "") -> dict:
        hora = f"{time.time():.6f}"  # con tantos decimales, dos peticiones iguales seguidas llevan firmas distintas
        resumen = sha(cuerpo)  # va también suelto: quien lo recibe mira la firma antes de leer lo demás, que pueden ser muchos MB
        return {"X-Equipo": self.dir, "X-Hora": hora, "X-Resumen": resumen, "X-Firma": self.firmar(de_peticion(carrera, metodo, ruta, hora, b"", para, resumen))}


class CuentaPor(Cuenta):
    """Una cuenta cuya clave guarda otro programa, el que ha lanzado a este: cada firma se le pide a él, y la clave no pasa nunca por aquí.

    `donde`: el número de un socket heredado, o «tcp:127.0.0.1:PUERTO» donde no se pueden heredar (Windows); entonces, lo primero que se manda es {"secreto": …}, de la variable RED_FIRMA.
    Una línea JSON por mensaje. Al abrir dice {"cuenta": "0x…"}. Se pide {"id": 7, "texto": "rv1/enjambre/…"} y contesta {"id": 7, "firma": "0x…"} o {"id": 7, "no": "motivo"}, en cualquier orden.
    Si se cierra, el programa que lo lanzó ya no está, o ya no quiere: se termina con el código SIN_FIRMA."""

    def __init__(self, donde: str, plazo=30.0):
        self.s, self.plazo, self.ojo, self.esperan, self.numero, self.dir = enchufe(donde), plazo, threading.Lock(), {}, 0, ""
        self.abierta = threading.Event()
        threading.Thread(target=self._oir, daemon=True).start()
        if not self.abierta.wait(plazo) or not DIRECCION.fullmatch(self.dir):
            raise SystemExit("quien guarda la clave no dice qué cuenta es")
        if quien("rv1/enjambre/prueba", self.firmar("rv1/enjambre/prueba")) != self.dir:
            raise SystemExit("quien guarda la clave firma con otra cuenta")

    def _oir(self) -> None:
        try:
            with self.s.makefile("r", encoding="utf-8") as f:
                for l in f:
                    m = json.loads(l)
                    if "cuenta" in m and not self.abierta.is_set():
                        self.dir = str(m["cuenta"])
                        self.abierta.set()
                    elif x := self.esperan.pop(m.get("id"), None):
                        x[1] = m
                        x[0].set()
        except (OSError, ValueError, AttributeError, TypeError):
            pass
        self.sin_firma()

    @staticmethod
    def sin_firma() -> None:
        print("se ha cerrado quien guarda la clave: sin firma no se puede seguir", flush=True)
        os._exit(SIN_FIRMA)  # de golpe, que esto es un hilo suelto

    def firmar(self, texto: str) -> str:
        x = [threading.Event(), {}]
        with self.ojo:
            self.numero += 1
            n = self.numero
            self.esperan[n] = x
            try:
                self.s.sendall((linea({"id": n, "texto": texto}) + "\n").encode())
            except OSError:
                self.sin_firma()
        if not x[0].wait(self.plazo):
            self.esperan.pop(n, None)
            raise Falsa("quien guarda la clave no contesta")
        if type(f := x[1].get("firma")) is not str:
            raise Falsa(f"no se firma: {x[1].get('no')}")
        return f


SIN_FIRMA = 3  # código de salida


def enchufe(donde: str) -> socket.socket:
    """El socket que dice una opción `--firma-por` o `--estado-por`."""
    if donde.startswith("tcp:"):
        _, ip, puerto, *resto = donde.split(":")
        s = socket.create_connection((ip, int(puerto)), timeout=10)
        s.settimeout(None)
        s.sendall((linea({"secreto": os.environ.get("RED_FIRMA") or ":".join(resto)}) + "\n").encode())
        return s
    os.set_inheritable(int(donde), False)  # los programas que lance este no tienen por qué poder firmar
    return socket.socket(fileno=int(donde))


def cuenta_de(fichero="", firma_por="") -> Cuenta:
    return CuentaPor(firma_por) if firma_por else Cuenta.de_fichero(fichero)


def vale(carrera: str, nombre: str, metodo: str, ruta: str, hora: str, cuerpo: bytes, firma: str, ahora: float, para: str, resumen="") -> bool:
    """La petición la ha firmado, ahora mismo y para esta mesa, la cuenta que dice."""
    try:
        return abs(ahora - float(hora)) <= HOLGURA and quien(de_peticion(carrera, metodo, ruta, hora, cuerpo, para, resumen), firma) == nombre
    except ValueError:
        return False


class Gastadas:
    """Las firmas de peticiones que ya se han usado. Una firma vale una vez: quien la haya visto pasar no puede repetirla mientras su hora aún vale."""

    def __init__(self):
        self.vistas: dict[str, float] = {}
        self.ojo, self.limpia = threading.Lock(), 0.0

    def nueva(self, firma: str, ahora: float) -> bool:
        with self.ojo:
            if ahora > self.limpia:
                self.vistas, self.limpia = {f: t for f, t in self.vistas.items() if t > ahora}, ahora + 30
            if firma in self.vistas:
                return False
            self.vistas[firma] = ahora + 2 * HOLGURA + 1  # la hora puede ir hasta HOLGURA por delante, y vale otro tanto
            return True


def main() -> None:
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    print(Cuenta.de_fichero(sys.argv[1]).dir)


if __name__ == "__main__":
    main()
