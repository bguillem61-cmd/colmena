"""Ficheros que se pasan los programas de esta carpeta. Todos son JSONL con las claves siempre en el mismo orden.

Una **tarea** (`t`) se escribe siempre como [turno, nodo, hueco]: con el ejercicio, el manifiesto y el azar público de
ese turno fija las semillas de sus intentos. Lo que hace una tarjeta alquilada, fuera de la red, lleva el nodo CERO y
el hueco 0.

- ejercicios: `tipos.Ejercicio`, uno por línea.
- tareas: {"e": ejercicio, "t": tarea}. Las que se han repartido, entregadas o no.
- intentos: {"e", "t", "m": manifiesto, "r": [{"f": [fichas], "x": "eog|largo|bucle"}, ...]}.
  `r` lleva TODOS los intentos en orden, acertados o no, con la forma de `tipos.Intento`.
- recibos: sobres firmados de `tipos.Recibo` (lo que entregan los nodos). Quién lo hizo sale de la firma.
- marcas: {"e", "t", "a": número de intento, "ok"}: lo que dice el corrector del banco.
- revisiones: {"e", "t", "a", "n", "suma_m", "suma_w", "max_d", "marca", "iguales", "v": [fichas propias], "apto"}.
- datos: {"e", "t", "a", "x": [entrada], "y": [respuesta], "v": [elección propia; lleva una más, la del final]}.
- turnos: {"turno": "azar de drand de ese turno, en hexadecimal"}.
"""

from __future__ import annotations

import hashlib
import json
import os
import sys
from pathlib import Path

CERO = "0x" + "0" * 40  # nodo de lo que no se hace en la red
MAX_FICHAS = 1024  # tipos.MaxFichas


def linea(o) -> str:
    return json.dumps(o, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def sha_fichero(ruta) -> str:
    """Resumen de un fichero, o de una carpeta con el fichero partido en trozos: sale lo mismo en los dos casos."""
    h = hashlib.sha256()
    for r in _ficheros(ruta):
        with open(r, "rb") as f:
            while b := f.read(1 << 22):
                h.update(b)
    return h.hexdigest()


def guardar(ruta, texto: str) -> None:
    """Escribe entero o nada: primero en un fichero aparte y luego lo cambia de nombre. Si no cabe, lo que había se queda como estaba.

    Las carpetas montadas de una máquina alquilada pueden no saber cambiar nombres: entonces se escribe directamente.
    """
    ruta = Path(ruta)
    ruta.parent.mkdir(parents=True, exist_ok=True)
    tmp = ruta.with_name(f".{ruta.name}.{os.getpid()}.parte")
    try:
        with open(tmp, "w", encoding="utf-8", newline="\n") as f:
            f.write(texto)
    except OSError:
        tmp.unlink(missing_ok=True)
        raise
    try:
        os.replace(tmp, ruta)
    except OSError:
        with open(ruta, "w", encoding="utf-8", newline="\n") as f:
            f.write(texto)
        tmp.unlink(missing_ok=True)


def guardar_json(ruta, o) -> None:
    guardar(ruta, json.dumps(o, ensure_ascii=False, indent=1, sort_keys=True) + "\n")


def guardar_jsonl(ruta, filas) -> str:
    """Guarda y devuelve el sha256."""
    t = "".join(linea(f) + "\n" for f in filas)
    guardar(ruta, t)
    return hashlib.sha256(t.encode("utf-8")).hexdigest()


def _ficheros(rutas) -> list[Path]:
    r = []
    for x in [rutas] if isinstance(rutas, (str, Path)) else rutas:
        x = Path(x)
        r += sorted(p for p in x.rglob("*.jsonl") if not p.name.startswith(".")) if x.is_dir() else [x]
    return r


def leer_jsonl(rutas):
    """Filas de un fichero, de varios o de una carpeta entera (en orden alfabético)."""
    for f in _ficheros(rutas):
        with open(f, encoding="utf-8") as g:
            for n, l in enumerate(g, 1):
                if l.strip():
                    try:
                        yield json.loads(l)
                    except json.JSONDecodeError as e:
                        raise ValueError(f"{f}, línea {n}: {e}") from e


def tarea(t) -> tuple[int, str, int]:
    """Comprueba y normaliza [turno, nodo, hueco]."""
    turno, nodo, j = t
    nodo = nodo.lower()
    if not (isinstance(turno, int) and turno >= 0 and isinstance(j, int) and 0 <= j < 1 << 16):
        raise ValueError(f"tarea no válida: {t}")
    if len(nodo) != 42 or not nodo.startswith("0x") or set(nodo[2:]) - set("0123456789abcdef"):
        raise ValueError(f"dirección no válida: {nodo}")
    return turno, nodo, j


def clave(o: dict) -> tuple:
    """(ejercicio, tarea, número de intento) de una fila de marcas, revisiones o datos."""
    return o["e"], tarea(o["t"]), o["a"]


def leer_turnos(ruta) -> dict[int, bytes]:
    """{turno: azar de drand de ese turno}. Entra en la semilla: nadie puede saberla antes de que empiece el turno."""
    r = {int(t): bytes.fromhex(z) for t, z in json.loads(Path(ruta).read_text(encoding="utf-8")).items()}
    if any(len(z) != 32 for z in r.values()):
        raise ValueError(f"{ruta}: el azar de un turno son 32 bytes")
    return r


def leer_banco(rutas) -> dict[str, dict]:
    r = {}
    for e in leer_jsonl(rutas):
        if e["id"] in r:
            raise ValueError(f"ejercicio repetido en el banco: {e['id']}")
        r[e["id"]] = e
    return r


def leer_intentos(rutas, manifiesto: str) -> dict[tuple[str, tuple], list[dict]]:
    """{(ejercicio, tarea): [intento, ...]} de ficheros de intentos y de recibos firmados, juntos.

    Si una tarea llega dos veces (entregada y repetida por otro) y no son iguales, se conserva la de resumen menor:
    así el resultado no depende del orden de llegada. Una tarea mal escrita cuenta como no entregada.
    """
    from .firma import abrir_sobre

    r: dict[tuple[str, tuple], list[dict]] = {}
    for o in leer_jsonl(rutas):
        o = o.get("sobre", o)
        if "c" in o and "f" in o:
            quien, cuerpo = abrir_sobre(o, "recibo")
            c = json.loads(cuerpo)
            filas = [(c["manifiesto"], t["e"], (c["turno"], quien, t["j"]), t["r"]) for t in c["tareas"] or []]
        elif "tareas" in o:
            raise ValueError("un recibo sin su sobre no dice quién lo hizo, y sin eso no hay semilla")
        else:
            filas = [(o["m"], o["e"], o["t"], o["r"])]
        for m, e, t, intentos in filas:
            if m != manifiesto:
                raise ValueError(f"{e}: intentos hechos con otro modelo ({m[:12]}…)")
            if not bien_escritos(intentos):
                print(f"tarea {t} de {e}: mal escrita, no se tiene en cuenta", file=sys.stderr)
                continue
            k, intentos = (e, tarea(t)), [{"f": list(i["f"] or []), "x": i["x"]} for i in intentos]
            if k not in r or _resumen(intentos) < _resumen(r[k]):
                r[k] = intentos
    return r


def bien_escritos(intentos) -> bool:
    """Lo mínimo para no tropezar con lo que mande un desconocido. Si dicen la verdad o no, lo mide el repaso."""
    return isinstance(intentos, list) and bool(intentos) and all(
        isinstance(i, dict) and i.get("x") in ("eog", "largo", "bucle") and isinstance(i.get("f") or [], list) and len(i.get("f") or []) <= MAX_FICHAS
        and all(type(t) is int and 0 <= t < 1 << 31 for t in i.get("f") or []) for i in intentos)


def _resumen(o) -> bytes:
    return hashlib.sha256(linea(o).encode()).digest()
