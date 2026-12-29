"""Mismas cuentas que `interno/sorteo` (Go): qué ejercicio toca y con qué semilla. Solo enteros."""

from __future__ import annotations

import hashlib


def _u16(n: int) -> bytes:
    return (n & 0xFFFF).to_bytes(2, "big")


def _u64(n: int) -> bytes:
    return n.to_bytes(8, "big")


def _dir(d: str) -> bytes:
    b = bytes.fromhex(d.removeprefix("0x"))
    if len(b) != 20:
        raise ValueError("dirección no válida")
    return b


def semilla_tarea(red: str, turno: int, azar: bytes, nodo: str, j: int) -> bytes:
    return hashlib.sha256(b"rv1/tarea" + _dir(red) + _u64(turno) + azar + _dir(nodo) + _u16(j)).digest()


def indice(sem: bytes, n: int) -> int:
    return int.from_bytes(sem[:8], "big") % n


def semilla_intento(ejercicio: str, manifiesto: str, turno: int, azar: bytes, nodo: str, j: int, a: int) -> int:
    """Semilla pública (int64) del intento `a` del hueco `j` de un nodo. azar: el público de ese turno."""
    m = bytes.fromhex(manifiesto)
    if len(m) != 32 or len(azar) != 32:
        raise ValueError("manifiesto o azar no válido")
    e = hashlib.sha256(ejercicio.encode("utf-8")).digest()
    r = hashlib.sha256(b"rv1/intento" + e + m + _u64(turno) + azar + _dir(nodo) + _u16(j) + _u16(a)).digest()
    return int.from_bytes(r[:8], "little", signed=True)
