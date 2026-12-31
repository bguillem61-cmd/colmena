"""Encontrar un entrenamiento sin que nadie te diga dónde está. Las mesas de las carreras abiertas se apuntan en el contrato Registro, donde ya se apuntan las puertas de la red.

Para mirar ahí basta con el programa: red.json dice cómo se llega a la cadena. Apuntarse no pide permiso a nadie, solo una comisión pequeña, y vale 90 días. Que una mesa
esté en la lista no la hace de fiar: solo salen las que contestan y enseñan la carrera que dicen, que va atada a su identificador. Cuál merece la pena lo decide la persona.

    python -m enjambre.encontrar --red red.json                                  qué carreras hay, cómo va cada una y por dónde se entra
    python -m enjambre.encontrar --red red.json --direcciones [--carrera ID]     solo las direcciones, para la opción --mesa de un equipo o --de de otra mesa
    python -m enjambre.encontrar --red red.json --apuntar NOMBRE --mesa URL --cuenta mia.clave          apunta la mía; la comisión sale de esa cuenta

El contrato solo admite nombres. «mesa.ejemplo.org» es https://mesa.ejemplo.org; «p8080.1-2-3-4.sslip.io» es http://1.2.3.4:8080, y para entenderlo no se pregunta a nadie.
Lo que se apunta queda a la vista para siempre: mejor la dirección de un servidor que la de una casa.
"""

from __future__ import annotations

import argparse
import json
import random
import re
import sys
import time
from pathlib import Path

from entrenar import formatos as fo

from . import cuentas as cu
from . import mesas as me

sys.path.append(str(Path(__file__).resolve().parents[2] / "pruebas"))
import contable2 as c2  # noqa: E402  el lector de la cadena que ya usan los premios

POR_PAGINA, PAGINAS = 200, 15  # con más anuncios se lee una muestra al azar, cada vez otra: llenar la lista de falsos solo hace esperar
A_LA_VEZ, BASTAN = 100, 12  # mesas a las que se pregunta a la vez, y con cuántas de una carrera ya no se buscan más


def direccion(nombre: str, local: bool) -> str:
    """A dónde lleva un nombre del Registro. Vacío si a ningún sitio de internet."""
    m = re.fullmatch(r"p([0-9]{1,5})\.([0-9]{1,3}(?:-[0-9]{1,3}){3})\.[a-z.]+", nombre)
    return me.direccion_buena(f"http://{m[2].replace('-', '.')}:{m[1]}" if m else f"https://{nombre}", local)


def anuncios(k: c2.Cadena) -> list[tuple[str, str]]:
    """[(carrera, nombre)] de las mesas apuntadas. En la misma lista están las puertas de la red: su clave es una dirección y empieza por doce ceros."""
    r, paginas = [], [0]
    for i, pagina in enumerate(paginas):
        b = bytes.fromhex(k.crudo("registro", "pagina(uint256,uint256)", pagina * POR_PAGINA, POR_PAGINA)[2:])
        n = lambda i: int.from_bytes(b[i:i + 32], "big")
        lista, total = n(0), n(32)
        for j in range(n(lista)):
            x = lista + 32 + n(lista + 32 + 32 * j)  # quién, hasta cuándo, la clave y dónde empieza el nombre
            clave, y = b[x + 64:x + 96], x + n(x + 96)
            if any(clave[:12]):
                r.append((clave.hex(), b[y + 32:y + 32 + n(y)].decode("ascii", "replace")))
        if not i:
            quedan = range(1, -(-total // POR_PAGINA))
            paginas += random.sample(quedan, min(len(quedan), PAGINAS - 1))
    return r


def mirar(url: str, carrera: str) -> dict:
    """La carrera que enseña una mesa, si es la que dice el Registro y de las abiertas."""
    conf = me.hablar_json(url, "GET", "/config", espera=4.0)
    if conf["id"] != carrera or cu.sha(fo.linea({k: v for k, v in conf.items() if k != "id"}).encode()) != carrera or not conf.get("relevo"):
        raise cu.Falsa("no es esa carrera")
    e = me.hablar_json(url, "GET", f"/estado?c={carrera}", espera=4.0)
    return {"url": url, "nombre": str(conf.get("nombre", ""))[:60], "minutos": float(conf["ajustes"]["minutos"]), "usados": float(e["usados"]), "paso": int(e["paso"]), "fin": bool(e["fin"]),
            "equipos": len(e["equipos"])}


def buscar(red: dict, carrera="") -> dict[str, list[dict]]:
    """{carrera: [lo que dice cada mesa suya que contesta]}, primero las que siguen en marcha."""
    local = red["perfil"]["nombre"] == "local"
    hay = list({(c, u) for c, n in anuncios(c2.Cadena(red)) if carrera in ("", c) and (u := direccion(n, local))})
    random.shuffle(hay)  # el orden de la lista lo elige quien se apunta
    r: dict[str, list[dict]] = {}
    while hay and not (carrera and len(r.get(carrera, [])) >= BASTAN):
        ahora, hay = hay[:A_LA_VEZ], hay[A_LA_VEZ:]
        for (c, _), x in zip(ahora, me.a_la_vez(lambda y: mirar(y[1], y[0]), ahora)):
            if x:
                r.setdefault(c, []).append(x)
    return dict(sorted(r.items(), key=lambda x: (all(m["fin"] for m in x[1]), -len(x[1]))))


# --- Apuntarse ---


def rlp(x) -> bytes:
    if isinstance(x, int):
        x = x.to_bytes((x.bit_length() + 7) // 8, "big")
    if isinstance(x, bytes) and len(x) == 1 and x[0] < 128:
        return x
    b, base = (x, 128) if isinstance(x, bytes) else (b"".join(map(rlp, x)), 192)
    n = len(b).to_bytes((len(b).bit_length() + 7) // 8, "big")
    return (bytes([base + len(b)]) if len(b) < 56 else bytes([base + 55 + len(n)]) + n) + b


def enviar(k: c2.Cadena, cadena_id: int, cuenta: cu.Cuenta, a: str, datos: bytes, espera=60.0) -> str:
    """Una transacción firmada con la clave de la cuenta, que paga la comisión. Espera a que entre."""
    n = lambda metodo, *p: int(k.pedir(metodo, *p), 16)
    gas = n("eth_estimateGas", {"from": cuenta.dir, "to": a, "data": "0x" + datos.hex()}) * 5 // 4
    tx = [n("eth_getTransactionCount", cuenta.dir, "pending"), n("eth_gasPrice") * 3 // 2, gas, bytes.fromhex(a[2:]), 0, datos]
    r, s, v = cuenta.firmar_numero(int.from_bytes(cu.keccak(rlp([*tx, cadena_id, 0, 0])), "big"))
    h, fin = k.pedir("eth_sendRawTransaction", "0x" + rlp([*tx, 2 * cadena_id + 35 + v, r, s]).hex()), time.monotonic() + espera
    while time.monotonic() < fin:
        if x := k.pedir("eth_getTransactionReceipt", h):
            if x["status"] != "0x1":
                raise SystemExit(f"el contrato no lo admite: {h}")
            return h
        time.sleep(0.5)
    raise SystemExit(f"enviada, pero no entra: {h}")


def apuntar(red: dict, cuenta: cu.Cuenta, carrera: str, nombre: str) -> str:
    palabra, b = (lambda n: n.to_bytes(32, "big")), nombre.encode("ascii")
    datos = cu.keccak(b"anunciar(bytes32,string)")[:4] + bytes.fromhex(carrera) + palabra(64) + palabra(len(b)) + b.ljust(-(-len(b) // 32) * 32, b"\0")
    return enviar(c2.Cadena(red), red["cadena_id"], cuenta, red["contratos"]["registro"], datos)


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--red", type=Path, required=True, help="el red.json de la red")
    p.add_argument("--carrera", default="", help="solo esa, por su identificador")
    p.add_argument("--direcciones", action="store_true", help="escribe solo las direcciones de la primera que siga en marcha, separadas por comas")
    p.add_argument("--apuntar", default="", metavar="NOMBRE", help="apunta con ese nombre la mesa de --mesa")
    p.add_argument("--mesa", default="", help="con --apuntar: la dirección de tu mesa")
    p.add_argument("--cuenta", default="", help="con --apuntar: el fichero con la clave que paga la comisión. Una cuenta solo puede tener una mesa apuntada")
    a = p.parse_args()
    red = json.loads(a.red.read_text(encoding="utf-8"))
    if a.apuntar:
        if not a.mesa or not a.cuenta:
            p.error("con --apuntar hacen falta --mesa y --cuenta")
        if direccion(a.apuntar, True) != me.direccion_buena(a.mesa, True):
            raise SystemExit(f"{a.apuntar} no lleva a {a.mesa}, sino a {direccion(a.apuntar, True) or 'ningún sitio'}")
        carrera = me.hablar_json(a.mesa, "GET", "/config")["id"]
        return print(f"apuntada para la carrera {carrera}: {apuntar(red, cu.Cuenta.de_fichero(a.cuenta), carrera, a.apuntar)}")
    hay = buscar(red, a.carrera.lower())
    if a.direcciones:
        viva = next((ms for ms in hay.values() if not all(m["fin"] for m in ms)), None)
        if not viva:
            raise SystemExit("no hay ninguna carrera en marcha apuntada en el Registro")
        return print(",".join(m["url"] for m in viva))
    for c, ms in hay.items():
        m = max(ms, key=lambda m: m["paso"])
        print(f"{c}\n  «{m['nombre']}», {'acabada' if m['fin'] else 'en marcha'}: paso {m['paso']}, {m['usados'] / 60:.0f} de {m['minutos']:.0f} minutos, {m['equipos']} equipos\n  "
              + "\n  ".join(x["url"] for x in ms))
    if not hay:
        print("no hay ninguna carrera abierta apuntada en el Registro, o ninguna contesta")


if __name__ == "__main__":
    main()
