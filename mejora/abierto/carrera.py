"""La carrera: un método, una tarjeta y los mismos minutos para todos.

Carga el modelo, gasta los minutos en prepararse con la bolsa de ejercicios de práctica (la misma para todos), guarda lo que ha
sacado y lo cierra con su resumen. El examen, que no existe hasta después, lo contesta `abierto.examen`.

    python -m abierto.carrera base        --semilla 1 --salida r/base-1
    python -m abierto.carrera aprender    --minutos 30 --semilla 1 --entreno bolsa.jsonl --salida r/aprender-1
    python -m abierto.carrera cuaderno    --minutos 30 --semilla 1 --entreno bolsa.jsonl --salida r/cuaderno-1
    python -m abierto.carrera variaciones --minutos 30 --semilla 1 --entreno bolsa.jsonl --salida r/variaciones-1
"""

from __future__ import annotations

import argparse
import os
import time
from pathlib import Path

os.environ.setdefault("PYTORCH_CUDA_ALLOC_CONF", "expandable_segments:True")  # menos huecos sueltos en la memoria de la tarjeta

import torch  # noqa: E402

from entrenar import filtro  # noqa: E402
from entrenar import formatos as fo  # noqa: E402
from entrenar import modelo as mo  # noqa: E402
from entrenar.plantilla import leer_manifiesto  # noqa: E402

from . import aprender, cuaderno, taller, variaciones  # noqa: E402
from .reloj import Reloj  # noqa: E402

METODOS = {"base": None, "aprender": aprender, "cuaderno": cuaderno, "variaciones": variaciones}


def leer_bolsa(rutas) -> dict[str, dict]:
    """Los ejercicios con los que se puede practicar: con corrector, con procedencia y sin datos de personas."""
    b = fo.leer_banco(rutas)
    comunes = filtro.palabras_comunes(x["enunciado"] for x in b.values())
    r = {e: x for e, x in b.items() if not filtro.motivo(x, comunes)}
    print(f"bolsa: {len(r)} ejercicios de {len({x['familia'] for x in r.values()})} tipos" + (f"; {len(b) - len(r)} no se pueden usar" if len(r) < len(b) else ""), flush=True)
    return r


def cerrar(sal: Path, datos: dict) -> None:
    """El resumen de cada fichero queda dentro de metodo.json: el examen no empieza si alguno ha cambiado."""
    fs = {str(f.relative_to(sal)): fo.sha_fichero(f) for f in sorted(sal.rglob("*")) if f.is_file()}
    fo.guardar_json(sal / "metodo.json", datos | {"ficheros": fs})


def main(argv=None) -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("metodo", choices=METODOS)
    p.add_argument("--minutos", type=float, default=0)
    p.add_argument("--semilla", type=int, required=True, help="el azar de la preparación; en una misma repetición, igual para todos los métodos")
    p.add_argument("--entreno", nargs="+", help="JSONL con ejercicios del banco")
    p.add_argument("--salida", required=True)
    taller.argumentos(p)
    for m in METODOS.values():
        if m:
            m.argumentos(p)
    a = p.parse_args(argv)
    sal, modulo = Path(a.salida), METODOS[a.metodo]
    if (sal / "metodo.json").exists():
        raise SystemExit(f"{sal} ya está hecho y cerrado")
    if modulo and not (a.entreno and a.minutos > 0):
        p.error("hacen falta --entreno y --minutos")
    sal.mkdir(parents=True, exist_ok=True)
    if not modulo:  # el modelo tal cual: no hay nada que preparar
        cerrar(sal, {"metodo": "base", "semilla": a.semilla, "resultado": {}, "gastado": {}, "manifiesto": leer_manifiesto(a.manifiesto)[1]})
        return
    t0, bolsa = time.monotonic(), leer_bolsa(a.entreno)
    t = taller.Taller(a, taller.azar_de("practica", a.semilla))
    t.poner_bolsa(bolsa)
    with Reloj(a.metodo, a.minutos) as reloj:
        carga = time.monotonic() - t0
        res = modulo.preparar(t, a, reloj, sal)
        seg = reloj.gastado()
    gasto = {"segundos": round(seg, 1), "leidas": t.esc.leidas, "escritas": t.esc.escritas, "aprendidas": res.pop("aprendidas", 0)}
    cerrar(sal, {"metodo": a.metodo, "minutos": a.minutos, "semilla": a.semilla, "resultado": res, "gastado": gasto, "segundos_carga": round(carga, 1),
                 "opciones": {k: v for k, v in vars(a).items() if k not in ("metodo", "minutos", "semilla", "salida")}, "manifiesto": t.sha,
                 "entreno": [fo.sha_fichero(x) for x in a.entreno or []], "ejercicios": len(bolsa), "maquina": mo.maquina(t.d), "filas": t.esc.tope,
                 "memoria_maxima": torch.cuda.max_memory_allocated() if t.d == "cuda" else 0})
    print(fo.linea({"metodo": a.metodo, "gastado": gasto, "resultado": res}))


if __name__ == "__main__":
    main()
