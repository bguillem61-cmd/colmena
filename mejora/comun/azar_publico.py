"""Azar público de drand (red quicknet, una ronda cada 3 s), comprobando siempre su firma BLS."""

from __future__ import annotations

import hashlib
import json
import time

from .red import pedir

GENESIS, PERIODO = 1692803367, 3
CADENA = "52db9ba70e0cc0f6eaf7803dd07447a1f5477735fd3f661792ba94600c84e971"
CLAVE = ("83cf0f2896adee7eb8b5f01fcad3912212c437e0073e911fb90022d3e760183c8c4b450b6a0a6c3ac6a5776a2d106451"
         "0d1fec758c921cc22b0e17e63aaf4bcb5ed66304de9cf809bd274ca73bab4af5a6e9c76a4bc09e76eae8991ef5ece45a")
FUENTES = ("https://api.drand.sh/", "https://drand.cloudflare.com/", "https://api3.drand.sh/")
DST = b"BLS_SIG_BLS12381G1_XMD:SHA-256_SSWU_RO_NUL_"


def ronda_en(unix: float) -> int:
    return 0 if unix < GENESIS else int((unix - GENESIS) // PERIODO) + 1


def instante(ronda: int) -> int:
    return GENESIS + (ronda - 1) * PERIODO


def comprobar(ronda: int, firma: bytes) -> bytes:
    """Valida la firma y devuelve el azar (32 bytes). Falla si la firma no es de esa ronda."""
    from py_ecc.bls.g2_primitives import subgroup_check
    from py_ecc.bls.hash_to_curve import hash_to_G1
    from py_ecc.bls.point_compression import decompress_G1, decompress_G2
    from py_ecc.optimized_bls12_381 import FQ12, G2, final_exponentiate, neg, pairing

    if len(firma) != 48:
        raise ValueError("firma de drand con longitud incorrecta")
    sig = decompress_G1(int.from_bytes(firma, "big"))
    b = bytes.fromhex(CLAVE)
    pub = decompress_G2((int.from_bytes(b[:48], "big"), int.from_bytes(b[48:], "big")))
    if not subgroup_check(sig):
        raise ValueError("firma de drand fuera del grupo")
    h = hash_to_G1(hashlib.sha256(ronda.to_bytes(8, "big")).digest(), DST, hashlib.sha256)
    e = pairing(G2, neg(sig), final_exponentiate=False) * pairing(pub, h, final_exponentiate=False)
    if final_exponentiate(e) != FQ12.one():
        raise ValueError("la firma de drand no corresponde a esa ronda")
    return hashlib.sha256(firma).digest()


def pedir_ronda(ronda: int, esperar=False) -> tuple[bytes, bytes]:
    """(azar, firma) de una ronda. Con esperar=True aguarda a que exista."""
    falta = instante(ronda) - time.time()
    if falta > 0:
        if not esperar:
            raise RuntimeError(f"la ronda {ronda} todavía no existe: faltan {falta:.0f} segundos")
        time.sleep(falta + 1)
    ultimo: Exception | None = None
    for f in FUENTES:
        try:
            j = json.loads(pedir(f"{f}{CADENA}/public/{ronda}", espera=15, intentos=2))
            if j["round"] != ronda:
                raise ValueError("ronda equivocada")
            firma = bytes.fromhex(j["signature"])
            return comprobar(ronda, firma), firma
        except (OSError, ValueError, KeyError, RuntimeError) as e:
            ultimo = e
    raise RuntimeError(f"sin azar público para la ronda {ronda}: {ultimo}")
