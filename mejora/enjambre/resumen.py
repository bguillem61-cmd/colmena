"""Lo importante de unos resultados, en unas pocas líneas del registro: así se puede decidir aunque falle la recogida. Solo biblioteca estándar.

    python -m enjambre.resumen escribir CARPETA                     RESUMEN i/n <base64>, 2.000 líneas como mucho
    python -m enjambre.resumen leer registro.txt [--salida R.json]  lo contrario

Va un JSON con un apartado por fichero, por orden de importancia: los .json pequeños, el diario de pasos y los repasos, y los exámenes. De
estos van las notas en corto, [pregunta, intento, laxo, estricto, final, fichas], o, si el fichero de preguntas no traía las soluciones, las
respuestas enteras: [pregunta, intento, texto, final, fichas]. Lo que no cabe se nombra en «no_cabe».
"""

from __future__ import annotations

import argparse
import base64
import json
import lzma
import re
from pathlib import Path

# El registro de Vast corta cada línea a 500 letras (medido el 30-12-2026): con «RESUMEN i/n » delante, ninguna pasa de 450.
LINEAS, LETRAS = 2000, 430
SIN = ("banco.jsonl", "manifiesto.json", "estado.json", "repartos.jsonl", "lista.jsonl", "apartados.jsonl", "historia.jsonl")  # ya se conocen o no dicen nada


def _corto(f: Path):
    """El contenido de un fichero, sin los textos de las respuestas."""
    if f.suffix == ".json":
        x = json.loads(f.read_text(encoding="utf-8"))
        if isinstance(x, dict):
            x.pop("formas", None)
        return x
    r = []
    for l in f.read_text(encoding="utf-8").splitlines():
        x = json.loads(l)
        if "q" in x and "fichas" in x:
            x = [x["q"], x.get("a"), *([int(bool(x["laxo"])), int(bool(x.get("estricto")))] if "laxo" in x else [x.get("texto")]), x.get("fin"), x["fichas"]]
        r.append(x)
    return r


def _peso(n: str) -> tuple:
    return (0 if n.endswith(".json") and "/" not in n else 1 if n.endswith(".json") else 2 if "/" not in n else 3, n)


def _apretar(x) -> bytes:
    return lzma.compress(json.dumps(x, ensure_ascii=False, separators=(",", ":")).encode(), preset=6)


def juntar(carpeta, tope: int = LINEAS * LETRAS * 3 // 4) -> dict:
    carpeta, r, no_cabe = Path(carpeta), {}, []
    fs = {f.relative_to(carpeta).as_posix(): f for f in carpeta.rglob("*") if f.is_file() and f.suffix in (".json", ".jsonl")}
    fs = {n: f for n, f in fs.items() if f.name not in SIN and not n.startswith(("respuestas/", "aportes/", ".")) and "/respuestas/" not in n and "/anadido/" not in n}
    fs = {n: f for n, f in fs.items() if not (f.name.startswith("lote-") and (f.parent / "respuestas.jsonl").exists())}  # ya están juntas
    usado = 0
    for n in sorted(fs, key=_peso):
        try:
            x = _corto(fs[n])
        except (ValueError, TypeError, AttributeError):
            continue
        b = len(_apretar(x))  # por separado ocupa algo más que todo junto: así seguro que cabe
        if usado + b + 200 > tope:
            no_cabe.append(n)
            continue
        r[n], usado = x, usado + b + 200
    return r | ({"no_cabe": no_cabe} if no_cabe else {})


def lineas(x: dict) -> list[str]:
    t = base64.b64encode(_apretar(x)).decode()
    ts = [t[i:i + LETRAS] for i in range(0, len(t), LETRAS)]
    return [f"RESUMEN {i}/{len(ts)} {y}" for i, y in enumerate(ts, 1)]


def leer(texto: str) -> dict:
    """El último resumen que se pueda leer de un registro, aunque cada línea lleve algo delante. Si no hay ninguno, dice por qué."""
    todos, ts, n = [], {}, 0
    for i, k, y in re.findall(r"RESUMEN (\d+)/(\d+) ([A-Za-z0-9+/=]+)", texto):
        if i == "1":
            ts, n = {}, int(k)
            todos.append((ts, n))
        ts[int(i)] = y
    if not todos:
        raise SystemExit("en este registro no hay ningún resumen, o le falta el principio: pide más líneas")
    porque = ""
    for ts, n in reversed(todos):
        cortas = [i for i, y in ts.items() if i < n and len(y) not in (LETRAS, 4000)]
        if cortas:
            porque = porque or f"el registro ha cortado las líneas: la {cortas[0]} trae {len(ts[cortas[0]])} letras y tenía {LETRAS} o 4.000. No se puede leer: hay que recoger los ficheros"
        elif set(ts) != set(range(1, n + 1)):
            porque = porque or f"el resumen no está entero: {len(ts)} líneas de {n}"
        else:
            try:
                return json.loads(lzma.decompress(base64.b64decode("".join(ts[i] for i in range(1, n + 1)))))
            except (lzma.LZMAError, ValueError) as e:
                porque = porque or f"el resumen está entero pero no se entiende ({e}): puede que el registro haya cortado la última línea"
    raise SystemExit(porque)


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("que", choices=["escribir", "leer"])
    p.add_argument("donde", type=Path)
    p.add_argument("--salida", type=Path)
    a = p.parse_args()
    if a.que == "escribir":
        return print("\n".join(lineas(juntar(a.donde))), flush=True)
    t = json.dumps(leer(a.donde.read_text(encoding="utf-8", errors="replace")), ensure_ascii=False, indent=1)
    if a.salida:
        a.salida.write_text(t + "\n", encoding="utf-8")
    else:
        print(t)


if __name__ == "__main__":
    main()
