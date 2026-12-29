"""¿Cuánto frena el añadido al motor oficial? Compara sin añadido y con cada uno de los que se le den, al leer y al escribir.

Los casos se alternan dentro del mismo proceso, para que el ruido de una máquina ocupada les toque por igual. Al escribir se
apunta lo que tarda cada ficha: el 10 % más rápido es lo que tardaría una máquina tranquila; la mediana, lo que tarda esta
ahora. También se da el tiempo de procesador, que cuenta el trabajo hecho aunque haya que esperar turno.

    flock /tmp/modelo.lock nice -n 10 python -m entrenar.medir_velocidad --modelo M.gguf --anadido todo.gguf --anadido mlp.gguf
"""

from __future__ import annotations

import argparse
import json
import os
import statistics as st

from .motor_oficial import Motor


def medir(m: Motor, casos: list[str], vueltas: int, leer: int, escribir: int) -> dict:
    base = m.fichas("1")
    fijo = {"samplers": ["top_k"], "top_k": 1, "cache_prompt": False, "ignore_eos": True}
    largo = m.pedir("/completion", {"prompt": base, "n_predict": leer, "return_tokens": True, "stream": False, **fijo})["tokens"][:leer]
    r = {c: {"leer": [], "escribir": [], "cpu_leer": [], "cpu_escribir": []} for c in casos}  # segundos por ficha
    for v in range(vueltas):
        for k in range(len(casos)):
            c = casos[(k + v) % len(casos)]
            lora = [{"id": i, "scale": 1.0 if casos[i + 1] == c else 0.0} for i in range(len(casos) - 1)]
            m.pedir("/completion", {**fijo, "prompt": base, "n_predict": 1, "stream": False, "lora": lora})  # el cambio de añadido no cuenta
            a = m.segundos_cpu()
            t = m.pedir("/completion", {**fijo, "prompt": largo, "n_predict": 1, "stream": False, "lora": lora})["timings"]
            b = m.segundos_cpu()
            ts = m.escribir_midiendo({**fijo, "prompt": base, "n_predict": escribir + 1, "return_tokens": True, "lora": lora})
            r[c]["leer"].append(t["prompt_ms"] / 1000 / t["prompt_n"])
            r[c]["cpu_leer"].append((b - a) / t["prompt_n"])
            r[c]["escribir"] += ts
            r[c]["cpu_escribir"].append((m.segundos_cpu() - b) / (escribir + 1))
    return r


def resumen(r: dict) -> dict:
    """Fichas por segundo y freno (0,1 = un 10 % más lento) de cada caso respecto al primero."""
    p10 = lambda v: sorted(v)[len(v) // 10]
    base, s = r[next(iter(r))], {}
    for c, x in r.items():
        s[c] = {}
        for q, v in x.items():
            f = {"mediana": st.median, "tranquila": p10}
            s[c][q] = {n: round(1 / g(v), 2) for n, g in f.items()} | {f"freno_{n}": round(1 - g(base[q]) / g(v), 3) for n, g in f.items()}
    return s


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--modelo", required=True)
    p.add_argument("--anadido", action="append", default=[])
    p.add_argument("--hilos", type=int, default=4)
    p.add_argument("--vueltas", type=int, default=8)
    p.add_argument("--leer", type=int, default=256)
    p.add_argument("--escribir", type=int, default=24)
    p.add_argument("--gpu", action="store_true")
    p.add_argument("--salida")
    a = p.parse_args()
    casos = ["sin"] + [os.path.basename(x).removesuffix(".gguf") for x in a.anadido]
    antes = os.getloadavg()
    with Motor(a.modelo, hilos=a.hilos, anadidos=a.anadido, sin_aplicar=True, gpu=a.gpu) as m:
        r = medir(m, casos, a.vueltas, a.leer, a.escribir)
    o = {"hilos": a.hilos, "vueltas": a.vueltas, "carga_maquina": [antes, os.getloadavg()], "resumen": resumen(r), "segundos_por_ficha": r}
    if a.salida:
        with open(a.salida, "w") as f:
            json.dump(o, f, indent=1)
    for c, x in o["resumen"].items():
        for q, y in x.items():
            print(f"{c:22} {q:13} {json.dumps(y)}")


if __name__ == "__main__":
    main()
