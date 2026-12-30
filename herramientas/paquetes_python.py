"""Escribe interno/ensenar/paquetes.json: qué paquetes de Python baja el programa para enseñar o llevar una mesa, de dónde, cuánto ocupan y su sha256.

    python3 herramientas/paquetes_python.py            pregunta a PyPI y escribe el fichero
    python3 herramientas/paquetes_python.py --mirar    solo dice si está al día (sale 1 si no)

El entorno «pleno» son los 96 de mejora/abierto/requisitos-qwen4.json, que ya se han probado en tarjetas, más los de abajo; tiene que llevar todo lo que pide
mejora/enjambre/requisitos-pc.txt, con el mismo sha256. El «ligero», solo los de abajo menos MAS: lo justo para llevar una mesa y volver a poner las notas. Nada de esto va dentro del instalador: lo baja de PyPI el ordenador de cada persona (Unsloth lleva partes AGPL).
Solo biblioteca estándar.
"""

import concurrent.futures
import json
import re
import sys
import urllib.request
from pathlib import Path

RAIZ = Path(__file__).resolve().parent.parent
SALIDA = RAIZ / "interno" / "ensenar" / "paquetes.json"
PC = RAIZ / "mejora" / "enjambre" / "requisitos-pc.txt"
PLENO = RAIZ / "mejora" / "abierto" / "requisitos-qwen4.json"
# reasoning-gym con lo que abre al empezar. Falta pycosat a propósito: habría que compilarlo, y banco/gimnasio.py se las arregla sin él. cellpylib y zss solo se publican
# sin empaquetar, pero son Python puro: por eso está setuptools. Los que también están entre los 96 tienen que ser de la misma versión.
LIGERO = """arckit==0.1.0 bfi==1.0.4 cellpylib==2.4.0 contourpy==1.4.0 cycler==0.12.1 drawsvg==2.5.1 fonttools==4.69.1 kiwisolver==1.5.1 magiccube==0.3.0 markdown-it-py==4.4.0
matplotlib==3.11.2 mdurl==0.1.2 mpmath==1.3.0 numpy==2.6.0 packaging==26.4 pillow==13.0.0 pyfiglet==1.0.2 pygments==2.21.1 pyparsing==3.3.4 python-dateutil==4.0.0 pytz==2026.6
pyyaml==6.0.5 reasoning-gym==0.1.25 rich==15.0.0 setuptools six==1.17.0 sympy==1.14.0 tabulate==0.9.0 tokenizers zss==1.2.0""".split()
MAS = {"fla-core": "0.6.2"}  # solo el pleno: las cuentas rápidas de la atención lineal
LICENCIAS = {"fla-core": "MIT", "arckit": "Apache-2.0", "bfi": "Apache-2.0", "cellpylib": "Apache-2.0", "contourpy": "BSD-3-Clause", "cycler": "BSD-3-Clause", "drawsvg": "MIT", "fonttools": "MIT",
             "kiwisolver": "BSD-3-Clause", "magiccube": "BSD-3-Clause", "matplotlib": "PSF", "pyfiglet": "MIT", "pyparsing": "MIT", "pytz": "MIT", "reasoning-gym": "Apache-2.0",
             "six": "MIT", "tabulate": "MIT", "zss": "BSD-3-Clause"}


def sirve(fichero: str) -> int:
    """Cuánto conviene un fichero para Python 3.12 en Linux de 64 bits; 0: no vale."""
    if fichero.endswith(".tar.gz"):
        return 1
    m = re.search(r"-(cp3\d+|py3|py2\.py3)-(abi3|cp312|none)-(any|.*manylinux[^-]*x86_64.*)\.whl$", fichero)
    if not m or m[2] != "abi3" and m[1].startswith("cp") and m[1] != "cp312" or m[2] == "abi3" and int(m[1][3:]) > 12:
        return 0
    return 3 if m[3] == "any" else 2


def ficha(nombre: str, version: str, sha: str, licencia: str, ligero: bool, pleno: bool) -> dict:
    with urllib.request.urlopen(f"https://pypi.org/pypi/{nombre}/{version}/json", timeout=60) as r:
        us = [u for u in json.load(r)["urls"] if (u["digests"]["sha256"] == sha if sha else sirve(u["filename"]))]
    if not us:
        raise SystemExit(f"{nombre}=={version}: en PyPI no hay nada que sirva")
    u = max(us, key=lambda u: (sirve(u["filename"]), -u["size"]))
    return {"nombre": nombre, "version": version, "fichero": u["filename"], "bytes": u["size"], "sha256": u["digests"]["sha256"], "url": u["url"], "licencia": licencia,
            "ligero": ligero, "pleno": pleno}


def main() -> int:
    pleno = {n: (v, h, l) for n, v, h, l in json.loads(PLENO.read_text(encoding="utf-8"))["paquetes"]}
    pedir = [(n, v, h, l, False, True) for n, (v, h, l) in pleno.items()]
    for x in LIGERO:
        n, _, v = x.partition("==")
        if n in pleno:
            if v not in ("", pleno[n][0]):
                raise SystemExit(f"{n}: el ligero pide la {v} y el pleno, la {pleno[n][0]}")
            pedir = [(*p[:4], True, True) if p[0] == n else p for p in pedir]
        else:
            pedir.append((n, v, "", LICENCIAS[n], True, True))
    pedir += [(n, v, "", LICENCIAS[n], False, True) for n, v in MAS.items()]
    with concurrent.futures.ThreadPoolExecutor(8) as g:
        ps = sorted(g.map(lambda p: ficha(*p), pedir), key=lambda p: p["nombre"])
    if PC.exists():
        hay = {(p["nombre"], p["version"]): p["sha256"] for p in ps}
        for n, v, hs in re.findall(r"^([a-z0-9-]+)==(\S+)((?:\s+(?:\\\s+)?--hash=sha256:[0-9a-f]{64})+)", PC.read_text(encoding="utf-8"), re.M):
            if (h := hay.get((n, v))) is None or h not in hs:
                raise SystemExit(f"{n}=={v}: lo pide {PC.name} y aquí no está, o es otro fichero")
    t = "[\n" + ",\n".join(" " + json.dumps(p, ensure_ascii=False) for p in ps) + "\n]\n"
    if "--mirar" in sys.argv:
        igual = SALIDA.exists() and SALIDA.read_text(encoding="utf-8") == t
        print("al día" if igual else "no está al día")
        return not igual
    SALIDA.write_text(t, encoding="utf-8")
    for c in ("ligero", "pleno"):
        print(f"{c}: {sum(p[c] for p in ps)} paquetes, {sum(p['bytes'] for p in ps if p[c]) / 1e6:.0f} MB; sin empaquetar: {[p['fichero'] for p in ps if p[c] and p['fichero'].endswith('.tar.gz')]}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
