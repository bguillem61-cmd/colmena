"""¿Quién firmó este sobre? La misma cuenta que `sobre.QuienFirmoTexto` en Go, sin instalar nada.

El recibo no dice qué ordenador lo hizo: lo dice la firma del sobre. Y hace falta saberlo, porque la semilla de
cada intento depende de él.
"""

from __future__ import annotations

import base64
import hashlib

P = 2**256 - 2**32 - 977
N = 0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141
G = (0x79BE667EF9DCBBAC55A06295CE870B07029BFCDB2DCE28D959F2815B16F81798,
     0x483ADA7726A3C4655DA4FBFC0E1108A8FD17B448A68554199C47D08FFB10D4B8)
_M = (1 << 64) - 1


def _keccak_f(a: list[int]) -> None:
    rot = lambda x, n: ((x << n) | (x >> (64 - n))) & _M if n else x
    lfsr = 1
    for _ in range(24):
        c = [a[x] ^ a[x + 5] ^ a[x + 10] ^ a[x + 15] ^ a[x + 20] for x in range(5)]
        for x in range(5):
            d = c[(x + 4) % 5] ^ rot(c[(x + 1) % 5], 1)
            for y in range(0, 25, 5):
                a[x + y] ^= d
        x, y, t = 1, 0, a[1]
        for i in range(24):
            x, y = y, (2 * x + 3 * y) % 5
            a[x + 5 * y], t = rot(t, (i + 1) * (i + 2) // 2 % 64), a[x + 5 * y]
        for y in range(0, 25, 5):
            f = a[y:y + 5]
            for x in range(5):
                a[x + y] = f[x] ^ (~f[(x + 1) % 5] & _M & f[(x + 2) % 5])
        for j in range(7):
            if lfsr & 1:
                a[0] ^= 1 << ((1 << j) - 1)
            lfsr = (lfsr << 1) ^ (0x171 if lfsr & 0x80 else 0)


def keccak256(b: bytes) -> bytes:
    b, a = b + b"\x01" + b"\x00" * (135 - len(b) % 136), [0] * 25
    b = b[:-1] + bytes([b[-1] | 0x80])
    for i in range(0, len(b), 136):
        for k in range(17):
            a[k] ^= int.from_bytes(b[i + 8 * k:i + 8 * k + 8], "little")
        _keccak_f(a)
    return b"".join(x.to_bytes(8, "little") for x in a[:4])


def _suma(p, q):
    if p is None or q is None:
        return p or q
    if p[0] == q[0]:
        if (p[1] + q[1]) % P == 0:
            return None
        m = 3 * p[0] * p[0] * pow(2 * p[1], -1, P)
    else:
        m = (q[1] - p[1]) * pow(q[0] - p[0], -1, P)
    x = (m * m - p[0] - q[0]) % P
    return x, (m * (p[0] - x) - p[1]) % P


def _por(k: int, p):
    r = None
    while k:
        if k & 1:
            r = _suma(r, p)
        p, k = _suma(p, p), k >> 1
    return r


def quien_firmo_texto(texto: str, firma: str) -> str:
    """Dirección en minúsculas. Rechaza firmas mal hechas o con dos escrituras posibles."""
    f = bytes.fromhex(firma.removeprefix("0x"))
    if len(f) != 65 or f[64] not in (27, 28):
        raise ValueError("firma no válida")
    r, s = int.from_bytes(f[:32], "big"), int.from_bytes(f[32:64], "big")
    if not 0 < r < N or not 0 < s <= N // 2:
        raise ValueError("firma no válida o maleable")
    b = texto.encode()
    z = int.from_bytes(keccak256(b"\x19Ethereum Signed Message:\n" + str(len(b)).encode() + b), "big")
    y = pow(r**3 + 7, (P + 1) // 4, P)
    if y * y % P != (r**3 + 7) % P:
        raise ValueError("firma no válida")
    y = y if y % 2 == f[64] - 27 else P - y
    i = pow(r, -1, N)
    q = _suma(_por(s * i % N, (r, y)), _por(-z * i % N, G))
    if q is None:
        raise ValueError("firma no válida")
    return "0x" + keccak256(q[0].to_bytes(32, "big") + q[1].to_bytes(32, "big"))[12:].hex()


def abrir_sobre(s: dict, tipo: str) -> tuple[str, bytes]:
    """(quién lo firmó, bytes del cuerpo) de un tipos.Sobre."""
    if s["t"] != tipo:
        raise ValueError(f"el sobre es de tipo {s['t']!r} y se esperaba {tipo!r}")
    b = base64.urlsafe_b64decode(s["c"] + "=" * (-len(s["c"]) % 4))
    return quien_firmo_texto(f"rv1/{tipo}\n{hashlib.sha256(b).hexdigest()}", s["f"]), b
