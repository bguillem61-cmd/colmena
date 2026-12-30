"""Quién habla con la mesa. Solo biblioteca estándar: lo usa también quien recoge los resultados."""

from __future__ import annotations

import hashlib
import hmac

HOLGURA = 300  # segundos que puede ir mal un reloj


def clave_de(invitacion: str, nombre: str) -> bytes:
    """Con una sola invitación secreta, cada equipo saca su propia clave de su nombre: no hay que darlos de alta uno a uno."""
    return hmac.new(invitacion.encode(), b"rv1/enjambre/" + nombre.encode(), hashlib.sha256).digest()


def firmar(clave: bytes, metodo: str, ruta: str, hora: str, cuerpo: bytes = b"") -> str:
    return hmac.new(clave, f"{metodo}\n{ruta}\n{hora}\n{hashlib.sha256(cuerpo).hexdigest()}".encode(), hashlib.sha256).hexdigest()


def cabeceras(invitacion: str, nombre: str, metodo: str, ruta: str, hora: str, cuerpo: bytes = b"") -> dict:
    return {"X-Equipo": nombre, "X-Hora": hora, "X-Firma": firmar(clave_de(invitacion, nombre), metodo, ruta, hora, cuerpo)}


def vale(invitacion: str, nombre: str, metodo: str, ruta: str, hora: str, cuerpo: bytes, firma: str, ahora: float) -> bool:
    try:
        a_tiempo = abs(ahora - float(hora)) <= HOLGURA
    except ValueError:
        return False
    return a_tiempo and nombre.isalnum() and len(nombre) <= 32 and hmac.compare_digest(firmar(clave_de(invitacion, nombre), metodo, ruta, hora, cuerpo), firma)
