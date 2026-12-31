"""Escribe unos ficheros en el registro de la máquina, comprimidos y en letras, para poder llevárselos cuando no hay otro camino. Solo biblioteca estándar.

    python3 -m enjambre.al_registro MARCA CARPETA RUTA [RUTA …]        las rutas, dentro de CARPETA
    RITMO=100 python3 -m enjambre.al_registro MARCA CARPETA RUTA …      para lo grande: líneas por segundo. SOLO=0-99,250-250 repite solo esas líneas

El camino normal es `recoger.py`, pero pasa por GitHub, y el 30-12-2026 su cola estuvo parada más de media hora. El registro de una máquina alquilada se puede
leer siempre. Vale para unos pocos MB, o para diez o veinte si se va despacio: cada línea lleva 440 letras y su número, y al final va el sha256 de todo. Quien las junta es quien alquiló la máquina.
"""

from __future__ import annotations

import base64
import hashlib
import io
import lzma
import os
import sys
import tarfile
import time
from pathlib import Path

ANCHO, SEGUIDAS, PAUSA = 440, 200, 0.3  # Vast corta las líneas a 500 letras, y si llegan demasiadas de golpe el registro se retrasa minutos


def empaquetar(carpeta: Path, rutas) -> tuple[bytes, list[str]]:
    b, faltan = io.BytesIO(), []
    with tarfile.open(fileobj=b, mode="w") as t:
        for r in rutas:
            t.add(carpeta / r, arcname=r) if (carpeta / r).exists() else faltan.append(r)
    return lzma.compress(b.getvalue(), preset=6), faltan


def lineas(z: bytes, marca: str) -> list[str]:
    s = base64.b64encode(z).decode()
    n = -(-len(s) // ANCHO)
    return [f"POR {marca} {i} {n} {s[i * ANCHO:(i + 1) * ANCHO]}" for i in range(n)]


def juntar(texto: str, marca: str) -> bytes | None:
    """Lo contrario: de lo que se lee en el registro, los bytes; o nada, si todavía no está todo."""
    import re
    hay = {int(x[1]): x[2] for x in re.finditer(rf"POR {re.escape(marca)} (\d+) \d+ (\S+)", texto)}
    fin = re.search(rf"PUESTO {re.escape(marca)} (\d+) lineas ([0-9a-f]{{64}})", texto)
    if not fin or len(hay) < int(fin[1]):
        return None
    z = base64.b64decode("".join(hay[i] for i in range(int(fin[1]))))
    if hashlib.sha256(z).hexdigest() != fin[2]:
        raise ValueError("ha llegado cambiado")
    return z


def main() -> None:
    marca, carpeta, *rutas = sys.argv[1:]
    ritmo, guardado = float(os.environ.get("RITMO") or SEGUIDAS / PAUSA), Path(os.environ.get("GUARDA") or "/tmp") / f"{marca}.xz"
    z, faltan = (guardado.read_bytes(), []) if guardado.exists() else empaquetar(Path(carpeta), rutas)
    guardado.write_bytes(z)  # si hay que repetir líneas, tienen que ser de los mismos bytes
    ls = lineas(z, marca)
    todas = len(ls)
    if solo := os.environ.get("SOLO"):
        ls = [l for x in solo.split(",") for l in ls[int(x.split("-")[0]):int(x.split("-")[1]) + 1]]
    seguidas = min(SEGUIDAS, max(1, round(ritmo * PAUSA)))
    with open(os.environ.get("REGISTRO") or "/proc/1/fd/1", "w", encoding="utf-8") as f:
        for i, l in enumerate(ls):
            print(l, file=f)
            if i % seguidas == seguidas - 1:
                f.flush()
                time.sleep(PAUSA)
        print(f"PUESTO {marca} {todas} lineas {hashlib.sha256(z).hexdigest()}", file=f, flush=True)
    print(f"en el registro, {len(ls)} líneas, {len(z) / 1e6:.2f} MB" + (f"; faltan {', '.join(faltan)}" if faltan else ""), flush=True)


if __name__ == "__main__":
    main()
