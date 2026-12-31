"""Cuánto empujó cada aporte en la buena dirección. Solo se calcula y se enseña: todavía no paga (premios/LEEME.md).

La buena dirección es el gradiente de unos ejercicios ocultos, que nadie ha practicado, sacado con el añadido de ese momento de la carrera. A cada aporte
se le mide el coseno con ella. Para saber si sirve de algo, se le pasan además cuatro casos conocidos: uno bueno de verdad, uno al azar del mismo
tamaño, una copia del aporte de otro y uno falso, el del que hace trampas. Solo vale si los ordena bien.

    python -m enjambre.parecido --base PESOS --carrera E --oculto oculto.jsonl --salida parecido.json [--momentos 2] [--ejercicios 48] [--tramposo a4]

Necesita la tarjeta y los gradientes de la carrera: la mesa los guarda con --guardar si.
"""

from __future__ import annotations

import argparse
import json
import time
from pathlib import Path

import numpy as np

from entrenar import formatos as fo

from . import paquetes as pq


def coseno(a: np.ndarray, b: np.ndarray) -> float:
    n = float(np.linalg.norm(a)) * float(np.linalg.norm(b))
    return float(np.dot(a.astype(np.float64), b)) / n if n else 0.0


def momentos(e: Path, cuantos: int) -> list[tuple[int, Path]]:
    """Unas cuantas copias del añadido, repartidas por la carrera y sin contar la última, que ya no la usó nadie."""
    cs = sorted((int(d.name.split("-")[1]), d / "anadido") for d in (e / "copias").glob("paso-*"))
    cs = cs[:-1] or cs
    return [cs[round(i * (len(cs) - 1) / max(1, cuantos - 1))] for i in range(min(cuantos, len(cs)))]


def ordena_bien(casos: dict) -> bool:
    """El bueno, por encima de todos; la copia no suma nada nuevo; el falso y el de al azar, sin parecido."""
    return casos["bueno"] > 0 and casos["bueno"] > 2 * max(casos["azar"], casos["falso"] if casos["falso"] is not None else -1.0) and casos["copia_cobra"] == 0


def calcular(e: Path, direcciones: list[tuple[int, np.ndarray]], tramposo="") -> dict:
    """{aporte: coseno} con la dirección del momento más cercano, y los cuatro casos conocidos."""
    conf = json.loads((e / "mesa.json").read_text(encoding="utf-8"))
    n, bits, r, por = sum(a * b for a, b in conf["formas"].values()), conf["ajustes"]["bits_subida"], {}, {}
    vistos: dict[str, str] = {}
    for f in sorted((e / "aportes").glob("*.sobre")):
        cab, carga = pq.abrir_sobre(f.read_bytes())
        if not carga:
            continue
        copia_de, g = vistos.setdefault(cab["gradiente"], f.name), pq.desempaquetar(carga, n, bits)
        d = min(direcciones, key=lambda x: abs(x[0] - cab["paso"]))[1]
        r[f.name] = {"equipo": cab["equipo"], "paso": cab["paso"], "posiciones": cab["posiciones"], "coseno": round(coseno(g, d), 5)}
        if copia_de != f.name:
            r[f.name]["copia_de"] = copia_de
        por.setdefault(cab["equipo"], []).append(r[f.name]["coseno"])
    honrados = [x["coseno"] for x in r.values() if x["equipo"] != tramposo]
    falsos = [x["coseno"] for x in r.values() if x["equipo"] == tramposo]
    azar = np.random.default_rng(0).normal(size=n).astype(np.float32)
    casos = {"bueno": float(np.median(honrados)) if honrados else 0.0, "azar": max(coseno(azar, d) for _, d in direcciones), "copia_cobra": 0,
             "falso": float(np.median(falsos)) if falsos else None}
    return {"aportes": r, "por_equipo": {q: {"aportes": len(xs), "mediana": round(float(np.median(xs)), 5), "suma": round(sum(max(0.0, x) for x in xs), 5)} for q, xs in sorted(por.items())},
            "casos": casos, "ordena_bien": ordena_bien(casos)}


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    for x in ("--base", "--carrera", "--oculto", "--salida"):
        p.add_argument(x, required=True, type=Path)
    p.add_argument("--momentos", type=int, default=2)
    p.add_argument("--ejercicios", type=int, default=48)
    p.add_argument("--tramposo", default="")
    p.add_argument("--corrector", default="banco.gimnasio:corregir")
    p.add_argument("--vllm", type=json.loads, default={"memoria_gb": 15})
    p.add_argument("--filas", type=int, default=192)
    a = p.parse_args()
    from safetensors.torch import load_file

    from .aprender_grande import TallerGrande

    ini = time.time()
    conf, man = (json.loads((a.carrera / f"{n}.json").read_text(encoding="utf-8")) for n in ("mesa", "manifiesto"))
    TallerGrande.motor = a.vllm
    t = TallerGrande(a.base, conf, man, conf["manifiesto"], fo.leer_banco(a.oculto), corrector=a.corrector, filas=a.filas)
    t.afinar(print)
    ds = []
    for paso, d in momentos(a.carrera, a.momentos):
        x = load_file(d / "adapter_model.safetensors")
        t.poner(np.concatenate([x[n].numpy().reshape(-1) for n in sorted(x)]))
        cab, g = t.resolver(10_000 + paso, [{"j": j, "i": j} for j in range(min(a.ejercicios, len(t.ids)))])
        print(f"GRANDE: dirección del paso {paso}: {cab['grupos']} ejercicios enseñan, aciertos {cab['bien'] / cab['hechas']:.2f} ({time.time() - ini:.0f} s)", flush=True)
        if g is not None:
            ds.append((paso, g))
    r = calcular(a.carrera, ds, a.tramposo) | {"momentos": [q for q, _ in ds], "ocultos": min(a.ejercicios, len(t.ids)), "coseno_entre_momentos": round(coseno(ds[0][1], ds[-1][1]), 5) if len(ds) > 1 else None}
    fo.guardar_json(a.salida, r)
    print("GRANDE: PARECIDO " + json.dumps({k: r[k] for k in ("por_equipo", "casos", "ordena_bien", "coseno_entre_momentos")}, ensure_ascii=False), flush=True)
    t.esc.cerrar()


if __name__ == "__main__":
    main()
