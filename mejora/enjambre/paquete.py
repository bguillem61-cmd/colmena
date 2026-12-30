"""Hace el fichero que bajan las máquinas nuevas: el código, el manifiesto y el conversor oficial. Siempre sale igual, byte a byte.

    python -m enjambre.paquete --manifiesto M --llama LLAMA_SRC --salida enjambre.tgz
    python -m enjambre.paquete --solo-codigo --salida grande.tgz                          sin manifiesto ni conversor: para las máquinas del modelo grande
    python -m enjambre.paquete --solo-datos --meter bolsa.jsonl=B --meter lista.jsonl=L --meter examen.jsonl=X --salida datos.tgz
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import io
import tarfile
from pathlib import Path

from entrenar import conversor

MEJORA = Path(__file__).resolve().parent.parent
# El manifiesto de todos los experimentos de esta comparación. Con otro cambiaría el azar de todas las respuestas, y ya no se podrían comparar.
FIJO = "d255e88c6405c023043dcf276177f3db09a51e9aab85f1fdbecd8b9f608d1d6c"
CODIGO = ("enjambre/*.py", "enjambre/*.sh", "entrenar/*.py", "entrenar/requisitos.txt", *(f"{c}/*.{x}" for c in ("comun", "abierto", "veredicto", "banco", "examen_base")
          for x in ("py", "json", "jsonl")), "banco/instantaneas/*", "enjambre/*.json", "enjambre/requisitos-*.txt", "datos/grande/**/*")


def empaquetar(fs: dict[str, bytes], salida) -> str:
    crudo = io.BytesIO()
    with tarfile.open(fileobj=crudo, mode="w", format=tarfile.USTAR_FORMAT) as t:
        for n, b in sorted(fs.items()):
            i = tarfile.TarInfo(n)
            i.size, i.mode = len(b), 0o755 if n.endswith(".sh") else 0o644
            t.addfile(i, io.BytesIO(b))
    b = gzip.compress(crudo.getvalue(), 9, mtime=0)
    Path(salida).write_bytes(b)
    return hashlib.sha256(b).hexdigest()


def solo_codigo(mejora=MEJORA) -> dict[str, bytes]:
    return {f"mejora/{f.relative_to(mejora).as_posix()}": f.read_bytes() for p in CODIGO for f in sorted(Path(mejora).glob(p)) if f.is_file()}


def codigo(manifiesto, llama, fijo=FIJO) -> dict[str, bytes]:
    if (h := hashlib.sha256(Path(manifiesto).read_bytes()).hexdigest()) != fijo:
        raise SystemExit(f"ese manifiesto no es el fijado: su sha256 es {h} y tiene que ser {fijo}")
    fs = solo_codigo()
    fs |= {f"llama/{f.relative_to(llama).as_posix()}": f.read_bytes() for f in [*conversor.comprobar(llama), Path(llama) / "LICENSE"]}
    return fs | {"manifiesto.json": Path(manifiesto).read_bytes()}


def comprobar_cerrado(fs: dict[str, bytes], carpetas) -> int:
    """Los ficheros que se cerraron con fecha (SHA256SUMS) y van en el paquete tienen que ser exactamente esos."""
    n = 0
    for l in (l for c in carpetas for l in (Path(c) / "SHA256SUMS").read_text(encoding="utf-8").splitlines()):
        h, ruta = l.split(None, 1)
        if (b := fs.get(f"mejora/{ruta.strip()}")) is not None:
            n += 1
            if hashlib.sha256(b).hexdigest() != h:
                raise SystemExit(f"{ruta.strip()} ha cambiado desde que se cerró")
    return n


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--manifiesto")
    p.add_argument("--fijo", default=FIJO, metavar="SHA256", help="el que tiene que ser el manifiesto; solo cambia para otra comparación")
    p.add_argument("--llama")
    p.add_argument("--cerrado", action="append", default=[], metavar="CARPETA", help="con un SHA256SUMS dentro: lo que se cerró antes de empezar no puede haber cambiado")
    p.add_argument("--solo-datos", action="store_true")
    p.add_argument("--solo-codigo", action="store_true")
    p.add_argument("--meter", action="append", default=[], metavar="NOMBRE=RUTA", help="se pone en datos/NOMBRE")
    p.add_argument("--salida", required=True)
    a = p.parse_args()
    fs = {} if a.solo_datos else solo_codigo() if a.solo_codigo else codigo(a.manifiesto, a.llama, a.fijo)
    for x in a.meter:
        n, r = x.split("=", 1)
        r = Path(r)
        fs |= {f"datos/{n}/{f.relative_to(r).as_posix()}": f.read_bytes() for f in sorted(r.rglob("*")) if f.is_file()} if r.is_dir() else {f"datos/{n}": r.read_bytes()}
    if a.cerrado:
        print(f"{comprobar_cerrado(fs, a.cerrado)} ficheros siguen como se cerraron")
    s = empaquetar(fs, a.salida)
    print(f"{a.salida}: {len(fs)} ficheros, {Path(a.salida).stat().st_size / 1e6:.2f} MB, sha256 {s}")


if __name__ == "__main__":
    main()
