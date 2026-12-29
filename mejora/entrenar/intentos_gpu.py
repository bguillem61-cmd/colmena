"""Escribe muchos intentos a la vez con PyTorch, eligiendo cada ficha con el mismo azar público que los nodos.

Para (ejercicio, manifiesto, tarea, intento) sale lo mismo que escribiría un nodo, salvo el pequeño ruido de
cálculo entre máquinas. Se guardan TODOS los intentos, acertados o no. Cada lote es un fichero que no se
vuelve a tocar: si el trabajo se corta, al repetir la orden sigue por donde iba.

Los intentos de un ejercicio comparten la lectura del enunciado, y las respuestas terminadas dejan sitio.

    python -m entrenar.intentos_gpu --base /base --manifiesto man.json --banco banco.jsonl --turnos turnos.json --turno 1 \\
        --salida /c/c1/intentos --parte 0/3
"""

from __future__ import annotations

import argparse
import math
import time
from pathlib import Path

import torch

from . import formatos as fo
from . import modelo as mo
from . import ruido as ru
from .plantilla import Fichero, Plantilla, leer_manifiesto


@torch.inference_mode()
def generar_lote(m, salida, entradas: list[list[int]], semillas: list[list[int]], max_fichas: int, mu: ru.Muestreo, fin,
                 prohibidas) -> list[list[dict]]:
    """Para cada entrada, un intento por semilla. Devuelve [{"f": fichas, "x": final}] con la forma de tipos.Intento."""
    from transformers import DynamicCache

    d = salida.pesos.device
    n, largo = len(semillas[0]), max(map(len, entradas))
    if any(len(s) != n for s in semillas) or not all(entradas):
        raise ValueError("cada entrada necesita fichas y el mismo número de semillas")
    # Relleno a la izquierda: la última ficha de cada entrada queda en la misma columna.
    ids = torch.tensor([[0] * (largo - len(x)) + x for x in entradas], device=d)
    masc = torch.tensor([[0] * (largo - len(x)) + [1] * len(x) for x in entradas], device=d)
    pos = torch.tensor([[0] * (largo - len(x)) + list(range(len(x))) for x in entradas], device=d)
    cache = DynamicCache(config=m.config)
    h = mo.oculto(m, ids, attention_mask=masc, position_ids=pos, past_key_values=cache, use_cache=True).last_hidden_state
    L = salida(h[:, -1]).repeat_interleave(n, 0)
    cache.reorder_cache(torch.arange(len(entradas), device=d).repeat_interleave(n))  # una copia por intento; vale para cualquier tipo de memoria
    masc = masc.repeat_interleave(n, 0)
    N = torch.tensor([len(x) for x in entradas for _ in range(n)], device=d)  # fichas que lleva cada fila
    sem = torch.tensor([s for g in semillas for s in g], dtype=torch.int64, device=d)
    proh = torch.tensor(sorted(prohibidas), dtype=torch.int64, device=d)
    fin = set(fin)
    r = [{"f": [], "x": ""} for _ in range(len(entradas) * n)]
    filas = list(range(len(r)))  # a qué intento corresponde cada fila del lote
    while True:
        if len(proh):
            L[:, proh] = -math.inf
        f = ru.elegir(L, mu, sem, N - 1)
        elegidas, siguen = f.tolist(), []
        for k, (i, t) in enumerate(zip(filas, elegidas)):
            y = r[i]
            if t in fin or t < 0:
                y["x"] = "eog"
                continue
            y["f"].append(t)
            if ru.en_bucle(y["f"]):
                y["x"] = "bucle"
            elif len(y["f"]) >= max_fichas:
                y["x"] = "largo"
            else:
                siguen.append(k)
        if not siguen:
            break
        if len(siguen) < len(filas):
            q = torch.tensor(siguen, device=d)
            cache.reorder_cache(q)
            masc, N, sem, f = masc[q], N[q], sem[q], f[q]
            filas = [filas[k] for k in siguen]
        masc = torch.cat([masc, masc.new_ones(len(filas), 1)], 1)
        h = mo.oculto(m, f[:, None], attention_mask=masc, position_ids=N[:, None], past_key_values=cache,
                      use_cache=True).last_hidden_state
        L, N = salida(h[:, -1]), N + 1
    return [r[i * n:(i + 1) * n] for i in range(len(entradas))]


def tareas_de(a, banco: dict) -> list[tuple[str, tuple]]:
    """Todos los ejercicios una vez, a nombre de nadie, o la lista exacta de tareas de la red que faltan por entregar."""
    ts = [(x["e"], fo.tarea(x["t"])) for x in fo.leer_jsonl(a.tareas)] if a.tareas else [(e, (a.turno, fo.CERO, 0)) for e in banco]
    raros = [e for e, _ in ts if e not in banco]
    if raros:
        raise SystemExit(f"tareas de ejercicios que no están en el banco: {raros[:5]}")
    return sorted(set(ts))


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--base", required=True, help="carpeta con los pesos y tokenizer.json")
    p.add_argument("--manifiesto", required=True)
    p.add_argument("--banco", required=True, nargs="+")
    p.add_argument("--turnos", required=True, help='JSON {"turno": "azar de drand de ese turno"}')
    p.add_argument("--salida", required=True)
    que = p.add_mutually_exclusive_group(required=True)
    que.add_argument("--turno", type=int, help="todos los ejercicios del banco, con el azar de ese turno")
    que.add_argument("--tareas", help="JSONL con {e, t}: hacer solo esas (las que nadie entregó)")
    p.add_argument("--intentos", type=int, default=8)
    p.add_argument("--max-fichas", type=int, default=384)
    p.add_argument("--parte", default="0/1", help="i/n: esta máquina hace la parte i de n")
    p.add_argument("--filas", type=int, default=256, help="respuestas a la vez")
    p.add_argument("--tipo", choices=mo.TIPOS, default="bf16")
    p.add_argument("--cpu", action="store_true")
    a = p.parse_args()
    (man, sha), turnos, banco = leer_manifiesto(a.manifiesto), fo.leer_turnos(a.turnos), fo.leer_banco(a.banco)
    i, n = map(int, a.parte.split("/"))
    if not 0 <= i < n:
        raise SystemExit("--parte tiene que ser i/n con i menor que n")
    carpeta = Path(a.salida) / f"parte-{i:02d}-de-{n:02d}"
    hechas = {(o["e"], fo.tarea(o["t"])) for o in fo.leer_jsonl(carpeta)} if carpeta.exists() else set()
    mias = [t for k, t in enumerate(tareas_de(a, banco)) if k % n == i]
    faltan = [t for t in mias if t not in hechas]
    print(f"parte {i} de {n}: {len(mias)} tareas, {len(hechas)} ya hechas", flush=True)
    mo.fijar_todo_repetible()
    d = "cpu" if a.cpu else "cuda"
    pl = Plantilla(man, Fichero(a.base).fichas)
    ent = {t: pl.entrada(banco[t[0]]) for t in faltan}
    # Ordenar por largo reduce el relleno; el número de orden de lote no cambia las semillas.
    faltan.sort(key=lambda t: (len(ent[t]), t))
    m = mo.cargar_base(a.base, a.tipo, d)
    sal, mu = mo.Salida(m), ru.Muestreo.de_manifiesto(man)
    por_lote, lote = max(1, a.filas // a.intentos), len(list(carpeta.glob("lote-*.jsonl"))) if carpeta.exists() else 0
    total, ini = 0, time.time()
    for k in range(0, len(faltan), por_lote):
        ts = faltan[k:k + por_lote]
        sem = [[ru.semilla_intento(e, sha, t, turnos, x) for x in range(a.intentos)] for e, t in ts]
        rs = generar_lote(m, sal, [ent[t] for t in ts], sem, a.max_fichas, mu, man["fin"], man.get("prohibidas") or [])
        fo.guardar_jsonl(carpeta / f"lote-{lote:05d}.jsonl", [{"e": e, "t": t, "m": sha, "r": r} for (e, t), r in zip(ts, rs)])
        lote += 1
        total += sum(len(x["f"]) for r in rs for x in r)
        print(f"{k + len(ts)}/{len(faltan)} tareas, {total} fichas, {total / (time.time() - ini):.0f} fichas/s", flush=True)
    fo.guardar_json(Path(a.salida) / f"resumen-{i:02d}-de-{n:02d}.json", {
        "tareas": len(mias), "fichas_ahora": total, "segundos_ahora": round(time.time() - ini, 1), "tipo": a.tipo, "manifiesto": sha,
        "maquina": mo.maquina(d)})


if __name__ == "__main__":
    main()
