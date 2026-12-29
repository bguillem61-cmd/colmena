"""Demuestra que las instrucciones son anteriores a Claude, comparándolas con copias públicas fechadas.

Claude se publicó el 14 de marzo de 2023. Una frase que ya estaba, igual, en una copia pública de antes de ese día no
puede ser suya. Copias usadas: un espejo de las tareas en Hugging Face (23-12-2022), los paquetes de PyPI de las
plantillas (2019 y 2022) y la fecha de cada mensaje en OASST2.

  python -m banco.fechas        -> banco/fechas.json; falla si queda alguna frase sin probar
"""

from __future__ import annotations

import gzip
import hashlib
import io
import json
import re
import sys
import tarfile
import zipfile
from concurrent.futures import ThreadPoolExecutor
from functools import cache

from comun.ficheros import RAIZ, guardar_json, leer_json, leer_jsonl
from comun.red import bajar, pedir

from .frases import FUENTES, ORIGEN, SNI_TRADUCIR, _constantes_de

SALIDA = RAIZ / "banco" / "fechas.json"
CLAUDE = "2023-03-14"
ESPEJO = "https://huggingface.co/datasets/Muennighoff/natural-instructions/resolve/a29a9757125f4bb1c26445ad0d2ef7d9b2cc9c4c/"
FECHA_ESPEJO = "2022-12-23"
# Dos tareas no están en el espejo. Para ellas sirve la versión 2.5 del propio proyecto, con fecha del 12-04-2022 (hora universal).
VERSION_25, FECHA_25 = "33c4d6e87d103349b7984c9d44d1eee8fea96943", "2022-04-12"


def _pypi(paquete: str, version: str) -> tuple[str, dict[str, bytes]]:
    """(fecha de publicación, {ruta: contenido}) de un paquete publicado, sin instalarlo."""
    d = json.loads(pedir(f"https://pypi.org/pypi/{paquete}/{version}/json"))
    f = sorted(d["urls"], key=lambda x: (x["packagetype"] != "sdist", x["filename"]))[0]
    b = pedir(f["url"], espera=120)
    if hashlib.sha256(b).hexdigest() != f["digests"]["sha256"]:
        raise RuntimeError(f"{paquete}: el paquete no es el publicado")
    if f["packagetype"] != "sdist":
        with zipfile.ZipFile(io.BytesIO(b)) as z:
            return f["upload_time"][:10], {n: z.read(n) for n in z.namelist()}
    with tarfile.open(fileobj=io.BytesIO(b)) as t:
        return f["upload_time"][:10], {m.name.split("/", 1)[1]: t.extractfile(m).read() for m in t if m.isfile() and "/" in m.name}


def _tarea(f: dict) -> dict:
    """Copia de 2022 que ya tenía el mismo texto, o vacío."""
    nombre = re.search(r"tasks/(.+)\.json", f["lugar"]).group(1)
    for parte in ("train", "test"):
        u = f"{ESPEJO}{parte}/{nombre}_{parte}.jsonl"
        try:
            t = pedir(u, {"Range": "bytes=0-65535"}).decode("utf-8", "replace")
        except OSError:
            continue
        m = re.search(r'"definition"\s*:\s*("(?:[^"\\]|\\.)*")', t)
        if m and f["texto"] in " ".join(json.loads(m.group(1)).split()):
            return {"antes_de": FECHA_ESPEJO, "copia": u}
    u = f"https://raw.githubusercontent.com/allenai/natural-instructions/{VERSION_25}/tasks/{nombre}.json"
    try:
        t = pedir(u, {"Range": "bytes=0-16383"}).decode("utf-8", "replace")
    except OSError:
        return {}
    m = re.search(r'"Definition"\s*:\s*(\[.*?\])\s*,\s*"', t, re.S)
    return {"antes_de": FECHA_25, "copia": u} if m and f["texto"] in " ".join(" ".join(json.loads(m.group(1))).split()) else {}


def main() -> int:
    r: dict[str, dict] = {}
    fs = leer_jsonl(ORIGEN)
    with ThreadPoolExecutor(6) as ex:
        sni = [f for f in fs if f["fuente"] == "sni"]
        r |= {f["id"]: x for f, x in zip(sni, ex.map(_tarea, sni)) if x}
    fecha, pq = _pypi("mathematics_dataset", "1.0.1")
    for f in (f for f in fs if f["fuente"] == "dm"):
        ruta, linea = f["lugar"].split("#")
        ahora = {v for l, v in _constantes_de(pedir(FUENTES["dm"]["base"] + ruta)) if l == int(linea) and len(v) > 3}
        if ruta in pq and ahora and ahora <= {v for _, v in _constantes_de(pq[ruta])}:
            r[f["id"]] = {"antes_de": fecha, "copia": f"https://pypi.org/project/mathematics_dataset/1.0.1/ · {ruta}"}
    fecha, pq = _pypi("promptsource", "0.2.3")
    for f in (f for f in fs if f["fuente"] == "p3"):
        ruta = f["lugar"].split("#")[0]
        if f["texto"] in " ".join(re.sub(r"\\\n\s*\\?", "", pq.get(ruta, b"").decode("utf-8")).split()):
            r[f["id"]] = {"antes_de": fecha, "copia": f"https://pypi.org/project/promptsource/0.2.3/ · {ruta}"}
    (nombre, sha), = FUENTES["oasst2"]["ficheros"].items()
    ids = {f["lugar"].split("#")[1]: f for f in fs if f["fuente"] == "oasst2"}
    with gzip.open(bajar(FUENTES["oasst2"]["base"] + nombre, sha, "oasst2.jsonl.gz"), "rt", encoding="utf-8") as g:
        for l in g:
            if '"es"' in l and (m := json.loads(l))["message_id"] in ids:
                r[ids[m["message_id"]]["id"]] = {"antes_de": m["created_date"][:10], "copia": FUENTES["oasst2"]["url"]}
    sin = sorted(f["id"] for f in fs if f["id"] not in r and f["id"] != "sni/" + SNI_TRADUCIR.split("_")[0])
    tarde = sorted(k for k, x in r.items() if x["antes_de"] >= CLAUDE)
    guardar_json(SALIDA, {"claude_se_publico": CLAUDE, "frases": r})
    print(f"{len(r)} de {len(fs)} frases con copia fechada anterior a {CLAUDE}; sin probar: {sin or 'ninguna'}; posteriores: {tarde or 'ninguna'}")
    return 1 if sin or tarde else 0


@cache
def fechas() -> dict[str, dict]:
    return leer_json(SALIDA)["frases"] if SALIDA.exists() else {}


if __name__ == "__main__":
    sys.exit(main())
