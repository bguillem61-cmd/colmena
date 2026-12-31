"""Quién habla con la mesa. Solo biblioteca estándar: lo usa también quien recoge los resultados."""

from __future__ import annotations

import hashlib
import hmac
import json

HOLGURA = 300  # segundos que puede ir mal un reloj


def leer_json(b: bytes):
    """`json.loads`, si no trae muchas más listas y grupos que un mensaje bueno de su tamaño. Cada «{}» son tres letras y 72 bytes de memoria: sesenta megas de ellos, de una cuenta recién inventada, dejaban a una mesa con
    1,8 GB. En los de verdad hay uno por cada cincuenta letras o más."""
    if b.count(b"{") + b.count(b"[") > 20_000 + len(b) // 40:
        raise ValueError("trae más cosas de las que caben en un mensaje")
    return json.loads(b)


def clave_de(invitacion: str, nombre: str) -> bytes:
    """Con una sola invitación secreta, cada equipo saca su propia clave de su nombre: no hay que darlos de alta uno a uno."""
    return hmac.new(invitacion.encode(), b"rv1/enjambre/" + nombre.encode(), hashlib.sha256).digest()


def firmar(clave: bytes, metodo: str, ruta: str, hora: str, cuerpo: bytes = b"", resumen="") -> str:
    return hmac.new(clave, f"{metodo}\n{ruta}\n{hora}\n{resumen or hashlib.sha256(cuerpo).hexdigest()}".encode(), hashlib.sha256).hexdigest()


def cabeceras(invitacion: str, nombre: str, metodo: str, ruta: str, hora: str, cuerpo: bytes = b"") -> dict:
    """El resumen de lo que se manda va también suelto: así quien lo recibe mira la firma antes de leerlo, que pueden ser muchos MB."""
    resumen = hashlib.sha256(cuerpo).hexdigest()
    return {"X-Equipo": nombre, "X-Hora": hora, "X-Resumen": resumen, "X-Firma": firmar(clave_de(invitacion, nombre), metodo, ruta, hora, resumen=resumen)}


def vale(invitacion: str, nombre: str, metodo: str, ruta: str, hora: str, cuerpo: bytes, firma: str, ahora: float, resumen="") -> bool:
    try:
        a_tiempo = abs(ahora - float(hora)) <= HOLGURA
    except ValueError:
        return False
    return a_tiempo and nombre.isalnum() and len(nombre) <= 32 and hmac.compare_digest(firmar(clave_de(invitacion, nombre), metodo, ruta, hora, cuerpo, resumen), firma)
