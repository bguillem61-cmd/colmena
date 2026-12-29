"""El refuerzo de `entrenar/grpo.py` (ocho respuestas propias por ejercicio, sube las que aciertan) con límite de minutos en vez de pasos.

Cambia lo que sale del estudio (estudio.md, «aprender juntos», receta para 45-60 minutos): la tasa se da para 128 respuestas por
paso y crece con la raíz de las que haya; sube en 3 pasos y baja en coseno según el reloj. Lo demás (añadido r=16, castigo KL de
0,04, notas) es igual.
"""

from __future__ import annotations

import math
import time
from collections import Counter

import torch

from entrenar import entrenar as en
from entrenar import filtro, grpo, modelos
from entrenar import formatos as fo
from entrenar import modelo as mo

LR, POR = 2e-5, 128


def argumentos(p) -> None:
    g = p.add_argument_group("aprender")
    g.add_argument("--ejercicios-paso", type=int, default=grpo.EJERCICIOS)
    g.add_argument("--respuestas-ejercicio", type=int, default=grpo.RESPUESTAS)
    g.add_argument("--lr", type=float, default=LR, help="tasa para 128 respuestas por paso; se multiplica por la raíz de las que haya entre 128")
    g.add_argument("--subida", type=int, default=3)
    g.add_argument("--objetivos", choices=mo.OBJETIVOS, default="todo")
    g.add_argument("--r", type=int, default=mo.R)
    g.add_argument("--a-la-vez", type=int, help="fichas por cálculo al aprender; si no se dice, las de su familia")


def tasa(a) -> float:
    return a.lr * math.sqrt(a.ejercicios_paso * a.respuestas_ejercicio / POR)


def preparar(t, a, reloj, sal) -> dict:
    m = mo.poner_anadido(t.m, a.objetivos, t.azar, a.r, 2 * a.r)
    ps, lr, ids = mo.parametros(m), tasa(a), sorted(t.banco)
    opt = en.optimizador(ps, lr)
    maximo = a.a_la_vez or modelos.familia(t.m.config.to_dict()).a_la_vez
    proh = torch.tensor(sorted(t.man.get("prohibidas") or []), dtype=torch.int64, device=t.d)
    orden, diario, dura, aprendidas = [], [], 0.0, 0
    while reloj.queda() > dura:  # un paso que no va a caber no se empieza
        t0, paso, cuenta = time.monotonic(), len(diario), Counter()
        while len(orden) < (paso + 1) * a.ejercicios_paso:
            orden = grpo.orden_ejercicios(ids, t.azar, len(orden) + len(ids))
        es = orden[paso * a.ejercicios_paso:(paso + 1) * a.ejercicios_paso]
        ys = t.esc.escribir([t.pedir(e, paso + 1, k) for e in es for k in range(a.respuestas_ejercicio)])
        t1, filas, notas = time.monotonic(), [], []
        for j, e in enumerate(es):
            rs = ys[j * a.respuestas_ejercicio:(j + 1) * a.respuestas_ejercicio]
            ns = [int(t.nota(e, y)) for y in rs]
            notas.append(ns)
            cuenta.update(y["x"] for y in rs)
            if 0 < sum(ns) < len(ns):  # con todo bien o todo mal no se aprende nada
                filas += [{"e": e, "t": (paso + 1, fo.CERO, 0), "a": k, "x": t.entradas[e], "y": y["f"], "fin": y["x"] == "eog", "semilla": t.semilla(e, paso + 1, k),
                           "ventaja": v} for k, (y, v) in enumerate(zip(rs, grpo.ventajas(ns))) if not filtro.dato_personal(t.texto(y["f"]), t.comunes)]
        ahora = lr * min(1.0, (paso + 1) / a.subida) * 0.5 * (1 + math.cos(math.pi * reloj.parte()))
        for g in opt.param_groups:
            g["lr"] = ahora
        n, kl, norma = sum(map(en.posiciones, filas)), 0.0, 0.0
        while filas:
            try:
                opt.zero_grad(set_to_none=True)
                kl = 0.0
                for g in en.grupos(filas, maximo):
                    l, z = grpo.perdida(m, t.esc.sal, g, t.esc.mu, proh, t.d)
                    (l / n).backward()
                    kl += z["kl"] / n
                    del l
                norma = float(torch.nn.utils.clip_grad_norm_(ps.values(), en.RECORTE, error_if_nonfinite=True))
                opt.step()
                break
            except torch.OutOfMemoryError:
                if maximo <= 512:
                    raise
                maximo //= 2
            print(f"no cabe en la memoria: aprendo con {maximo} fichas a la vez", flush=True)
            opt.zero_grad(set_to_none=True)
            torch.cuda.empty_cache()
        dura, aprendidas, todas = time.monotonic() - t0, aprendidas + n, len(ys)
        diario.append({"paso": paso + 1, "aciertos": sum(map(sum, notas)) / todas, "grupos_utiles": sum(0 < sum(x) < len(x) for x in notas), "cortadas": cuenta["largo"] / todas,
                       "fichas_media": sum(len(y["f"]) for y in ys) / todas, "posiciones": n, "kl": kl, "norma": norma, "lr": ahora,
                       "segundos_escribir": round(t1 - t0, 2), "segundos_aprender": round(dura - (t1 - t0), 2)})
        fo.guardar_jsonl(sal / "pasos.jsonl", diario)
        u = diario[-8:]
        reloj.dice = f"paso {paso + 1}, {dura:.0f} s por paso, aciertos {100 * sum(x['aciertos'] for x in u) / len(u):.0f} % (últimos {len(u)}), kl {kl:.4f}"
    mo.guardar_anadido(ps, sal / "anadido", t.man["modelo"].get("origen", ""), a.r, 2 * a.r)
    return {"pasos": len(diario), "aprendidas": aprendidas, "lr": lr, "r": a.r, "objetivos": a.objetivos, "a_la_vez": maximo}


def cargar(t, res: dict, dir_) -> None:
    from safetensors.torch import load_file

    ps = mo.parametros(mo.poner_anadido(t.m, res["objetivos"], bytes(32), res["r"], 2 * res["r"]))
    w = load_file(dir_ / "anadido" / "adapter_model.safetensors")
    if set(w) != set(ps):
        raise SystemExit("el añadido guardado no es para este modelo")
    with torch.no_grad():
        for n, p in ps.items():
            p.copy_(w[n])
