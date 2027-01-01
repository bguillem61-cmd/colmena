"""Lo que comparten los tramposos de esta carpeta: leer la red, hablar con sus puertas y mirar un saldo. Solo biblioteca estándar, menos lo que cada uno diga."""
from __future__ import annotations

import base64
import hashlib
import json
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "mejora")]
sys.dont_write_bytecode = True
DIRECTO = urllib.request.build_opener(urllib.request.ProxyHandler({}))  # con las máquinas de una red de pruebas se habla sin intermediarios


def opciones(p):
    p.add_argument("--red", type=Path, required=True, help="el red.json de una red tuya. Solo se habla con las puertas que están escritas en él y con las mesas que ellas digan")
    p.add_argument("--son-mias", action="store_true", help="hace falta: estas pruebas atacan esas máquinas de verdad, y solo se pueden lanzar contra las propias")
    return p


def abrir(a) -> dict:
    red = json.loads(a.red.read_text())
    if not a.son_mias:
        raise SystemExit("Esto ataca de verdad a estas puertas: " + ", ".join(red["puertas"]) + "\nSi todas son tuyas, repítelo con --son-mias.")
    return red


def pide(url: str, cuerpo=None, espera=30) -> tuple[int, bytes]:
    """(código, contenido). 0 si no contesta."""
    r = urllib.request.Request(url, None if cuerpo is None else json.dumps(cuerpo).encode(), {"Content-Type": "application/json"} if cuerpo is not None else {})
    for op in (DIRECTO, urllib.request.build_opener()):  # y si por ahí no se sale, por donde diga este ordenador
        try:
            with op.open(r, timeout=espera) as x:
                return x.status, x.read()
        except urllib.error.HTTPError as e:
            return e.code, e.read()
        except OSError:
            continue
    return 0, b""


def json_de(url: str) -> dict:
    c, b = pide(url)
    try:
        return json.loads(b) if c == 200 else {}
    except ValueError:
        return {}


def fichero(red: dict, sha: str) -> bytes:
    """Un fichero de la red por su nombre, de cualquiera de sus puertas."""
    for p in red["puertas"]:
        c, b = pide(f"{p}/v1/ficheros/{sha}", espera=120)
        if c == 200 and hashlib.sha256(b).hexdigest() == sha:
            return b
    raise SystemExit(f"ninguna puerta tiene el fichero {sha}")


def de_la_red(red: dict) -> str:
    """La IA que contesta ahora. Vacío si la red nació con una sin nombre."""
    for p in red["puertas"]:
        if l := json_de(p + "/v1/ias").get("ias"):
            return next((i["id"] for i in l if i.get("contesta")), "")
    return red.get("aspirante", "")


def carreras(red: dict, ia="", mesa="") -> tuple[dict, list[str]] | None:
    """(ajustes, direcciones de sus mesas) de la carrera en marcha de una aspirante, por el principio de su nombre, o de la IA de la red. Si hay varias, la que va más adelantada."""
    urls, de = {mesa} - {""}, de_la_red(red)
    if not mesa:
        for p in red["puertas"]:
            l = json_de(p + "/v1/mesas")
            urls |= set(l.get("mesas") or ())
            for s in l.get("sobres") or ():
                urls.add(json.loads(base64.urlsafe_b64decode(s["c"] + "=" * (-len(s["c"]) % 4)))["url"])
    por = {}
    for u in urls:
        c, e = json_de(u + "/config"), json_de(u + "/estado")
        suya = c.get("aspirante", "")
        if c and not e.get("fin", True) and (suya.startswith(ia) if ia else suya == de):
            por.setdefault(c["id"], [c, [], 0])
            por[c["id"]][1].append(u)
            por[c["id"]][2] = max(por[c["id"]][2], e.get("paso", 0))
    c = max(por.values(), key=lambda x: x[2], default=None)
    return c and (c[0], c[1])


def sobre(red: dict, cuenta, tipo: str, que: dict) -> dict:
    """Un mensaje firmado para las puertas. Los campos van en este orden: se firma tal cual."""
    b = json.dumps({"v": 1, "red": red["contratos"]["liquidador"].lower()} | que | {"ms": int(time.time() * 1000)}, separators=(",", ":")).encode()
    return {"t": tipo, "c": base64.urlsafe_b64encode(b).decode().rstrip("="), "f": cuenta.firmar(f"rv1/{tipo}\n{hashlib.sha256(b).hexdigest()}")}


def presentar(red: dict, puerta: str, fichero: bytes, cuenta) -> tuple[int, str]:
    """Presenta una aspirante en una puerta, como `red aspirante presentar`, pero sin mirar antes si vale: el programa de verdad no la dejaría salir de este ordenador."""
    s = sobre(red, cuenta, "aspirante", {"aspirante": hashlib.sha256(fichero).hexdigest()})
    cod, r = pide(puerta + "/v1/aspirantes", {"sobre": s, "fichero": fichero.decode()})
    try:
        return cod, json.loads(r).get("detalle", "")
    except (ValueError, AttributeError):
        return cod, r[:200].decode("utf-8", "replace")


def saldo(red: dict, cuenta: str) -> float | None:
    """Las monedas que tiene una cuenta, según la cadena. None si no contesta."""
    for u in red["rpc"]:
        c, b = pide(u, {"jsonrpc": "2.0", "id": 1, "method": "eth_call", "params": [{"to": red["contratos"]["moneda"], "data": "0x70a08231" + "0" * 24 + cuenta[2:].lower()}, "latest"]})
        try:
            return int(json.loads(b)["result"], 16) / 1e18
        except (ValueError, KeyError, TypeError):
            continue
    return None


def dice(t: str) -> None:
    print(time.strftime("%H:%M:%S", time.gmtime()), t, flush=True)
