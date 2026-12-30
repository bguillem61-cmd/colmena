"""Se lleva los resultados de una mesa y comprueba que han llegado enteros. Solo biblioteca estándar: sirve en cualquier ordenador.
También le sube el código y los datos a una máquina nueva que los está esperando.

    python -m enjambre.recoger --mesa http://IP:PUERTO --salida resultados/a1 [--sin banco.jsonl]       leer es libre; no hace falta la invitación
    python -m enjambre.recoger --mesa http://IP:PUERTO --salida resultados/a1 --sin +calibrar-r,+medida.json                  con «+» delante, solo eso
    ENJAMBRE_INVITACION=… python -m enjambre.recoger --mesa http://IP:PUERTO --subir enjambre.tgz --subir datos.tgz
    ENJAMBRE_INVITACION=… python -m enjambre.recoger --mesa http://IP:PUERTO --salida resultados/a1 --acabar     y la máquina se borra
    python -m enjambre.recoger --salida resultados --redes redes --solo red4-1,cuaderno-1       sin máquina: prepara lo ya recogido para publicarlo
"""

from __future__ import annotations

import argparse
import hashlib
import hmac
import io
import json
import os
import tarfile
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from . import firmas


def pedir(mesa: str, ruta: str, invitacion: str, destino: Path | None = None, intentos=6) -> bytes | str:
    """Una petición, firmada si hay invitación. Con `destino` se guarda sin tenerla entera en memoria, y devuelve su sha256."""
    for i in range(intentos):
        q = urllib.request.Request(mesa.rstrip("/") + ruta, headers=firmas.cabeceras(invitacion, "recoger", "GET", ruta, str(int(time.time()))) if invitacion else {})
        try:
            with urllib.request.urlopen(q, timeout=60) as r:
                if destino is None:
                    return r.read()
                destino.parent.mkdir(parents=True, exist_ok=True)
                h, tmp = hashlib.sha256(), destino.with_name(destino.name + ".parte")
                with open(tmp, "wb") as f:
                    while b := r.read(1 << 20):
                        f.write(b)
                        h.update(b)
                tmp.replace(destino)
                return h.hexdigest()
        except urllib.error.HTTPError as e:
            if e.code == 429 and i < intentos - 1:
                time.sleep(15)
                continue
            if e.code < 500 or i == intentos - 1:
                raise SystemExit(f"{ruta}: {e.code} {e.read()[:200].decode('utf-8', 'replace')}") from e
        except OSError as e:
            if i == intentos - 1:
                raise SystemExit(f"{ruta}: {e}") from e
        time.sleep(2**i)


def subir(mesa: str, fichero, invitacion: str, espera=600) -> str:
    """Insiste hasta que la máquina abre su puerto. La máquina solo acepta los ficheros cuyo sha256 lleva en su orden de arranque."""
    b, fin = Path(fichero).read_bytes(), time.monotonic() + espera
    h = hashlib.sha256(b).hexdigest()
    cab = {"X-Sha": h, "X-Firma": hmac.new(invitacion.encode(), b"subir" + h.encode(), "sha256").hexdigest(), "Content-Type": "application/octet-stream"}
    while True:
        try:
            with urllib.request.urlopen(urllib.request.Request(mesa, b, cab, method="POST"), timeout=300):
                return h
        except urllib.error.HTTPError as e:
            raise SystemExit({403: "la invitación no es la de esa máquina", 409: f"esa máquina no espera este fichero ({h})"}.get(e.code, f"contesta {e.code}")) from e
        except OSError as e:
            if time.monotonic() > fin:
                raise SystemExit(f"no abre su puerto: {e}") from e
            time.sleep(3)


TROZO = 45_000_000  # bytes: donde se publican no cabe un fichero de 100 MB


def empaquetar(salida: Path, redes, solo=()) -> list[str]:
    """Cada método cerrado, para que otra máquina lo baje y lo examine (examinar.py). De una carrera, el añadido con el que acabó.

    Deja NOMBRE.tgz.1, .2… y NOMBRE.json, con el sha256 de cada trozo y del total. El anadido.gguf no viaja: pesa un tercio y sale igual, byte a
    byte, al convertir el añadido otra vez. Al llegar se rehace, y el examen comprueba su sha256 como el de los demás.
    """
    cerrados = {}
    for f in sorted(salida.rglob("metodo.json")):
        copia = f.parent.parent.name == "copias"
        cerrados[(f.parents[2] if copia else f.parent).name] = f.parent
    if faltan := set(solo) - set(cerrados):
        raise SystemExit(f"no está cerrado, o no se ha recogido: {', '.join(sorted(faltan))}")
    redes = Path(redes)
    redes.mkdir(parents=True, exist_ok=True)
    for n, d in ((n, d) for n, d in cerrados.items() if not solo or n in solo):
        f = io.BytesIO()
        with tarfile.open(fileobj=f, mode="w:gz", compresslevel=1) as t:
            ficheros = json.loads((d / "metodo.json").read_text(encoding="utf-8"))["ficheros"]
            for x in ficheros:
                if x != "anadido.gguf" or "anadido/adapter_model.safetensors" not in ficheros:
                    t.add(d / x, x)
            t.add(d / "metodo.json", "metodo.json")
        b, sha = f.getbuffer(), lambda x: hashlib.sha256(x).hexdigest()
        trozos = [b[i:i + TROZO] for i in range(0, len(b), TROZO)]
        for i, x in enumerate(trozos, 1):
            (redes / f"{n}.tgz.{i}").write_bytes(x)
        # El último en escribirse: cuando está, lo demás también.
        (redes / f"{n}.json").write_text(json.dumps({"bytes": len(b), "sha256": sha(b), "trozos": [{"bytes": len(x), "sha256": sha(x)} for x in trozos]}, indent=1) + "\n", encoding="utf-8")
    return sorted(solo or cerrados)


def recoger(mesa: str, salida, invitacion="", sin=(), acabar=False, redes=None) -> dict:
    salida, r = Path(salida).resolve(), {"ficheros": 0, "bytes": 0, "ya_estaban": 0}
    lista, solo = json.loads(pedir(mesa, "/ficheros", invitacion)), sorted(x[1:].strip("/") for x in sin if x.startswith("+"))
    if solo:
        lista |= {"solo": solo, "ficheros": [x for x in lista["ficheros"] if any(x["ruta"] == s or x["ruta"].startswith(s + "/") for s in solo)]}
    for x in lista["ficheros"]:
        d = (salida / x["ruta"]).resolve()
        if not d.is_relative_to(salida):
            raise SystemExit(f"ruta no permitida: {x['ruta']}")
        if set(x["ruta"].split("/")) & set(sin):
            continue
        if d.exists() and hashlib.sha256(d.read_bytes()).hexdigest() == x["sha256"]:
            r["ya_estaban"] += 1
            continue
        if (h := pedir(mesa, "/fichero?ruta=" + urllib.parse.quote(x["ruta"]), invitacion, d)) != x["sha256"]:
            raise SystemExit(f"{x['ruta']}: no ha llegado bien ({h})")
        r["ficheros"], r["bytes"] = r["ficheros"] + 1, r["bytes"] + x["bytes"]
    (salida / "recogido.json").write_text(json.dumps(lista, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    if redes:
        r["redes"] = empaquetar(salida, redes)
    if acabar:
        pedir(mesa, "/recogido", invitacion)  # la máquina que los guardaba ya se puede borrar
    return r | {k: lista[k] for k in ("fin", "paso", "huella") if k in lista}


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--mesa", default="", help="si falta, no se habla con ninguna máquina: solo --redes, con lo que ya hay en --salida")
    p.add_argument("--salida", help="carpeta donde se dejan")
    p.add_argument("--subir", action="append", default=[], metavar="FICHERO")
    p.add_argument("--sin", default="", help="carpetas o ficheros que no hacen falta, separados por comas: por ejemplo, banco.jsonl,respuestas. Con «+» delante, al revés: solo esas rutas")
    p.add_argument("--redes", metavar="CARPETA", help="deja ahí cada método cerrado, en trozos de 45 MB y con su NOMBRE.json, para la máquina que examina")
    p.add_argument("--solo", default="", help="con --redes: solo estos, separados por comas")
    p.add_argument("--acabar", action="store_true", help="con todo recogido y comprobado, decir a esa máquina que ya se puede borrar")
    a = p.parse_args()
    invitacion = os.environ.get("ENJAMBRE_INVITACION") or ""
    if not invitacion and (a.acabar or a.subir):
        raise SystemExit("para subir o para acabar hace falta ENJAMBRE_INVITACION; para recoger, no")
    if not a.mesa:
        if not (a.salida and a.redes):
            p.error("falta --mesa; o, sin máquina, --salida y --redes")
        return print("preparadas en", a.redes, *empaquetar(Path(a.salida), a.redes, set(filter(None, a.solo.split(",")))))
    for f in a.subir:
        print("subido", f, subir(a.mesa, f, invitacion), flush=True)
    if a.salida:
        print(json.dumps(recoger(a.mesa, a.salida, invitacion, set(filter(None, a.sin.split(","))), a.acabar, a.redes), ensure_ascii=False))


if __name__ == "__main__":
    main()
