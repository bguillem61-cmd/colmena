"""Trabajo 0: lo que hay que saber de la tarjeta alquilada antes de gastar en entrenar.

- la versión del controlador vale para la imagen (580 o más con CUDA 13);
- aquí salen las mismas fichas de entrada, y el mismo texto de cada respuesta, que en el motor oficial;
- con memoria y sin ella, el modelo da lo mismo;
- el modelo de PyTorch y el fichero que se sirve son casi el mismo (KL ≤ 0,005 por ficha, en español);
- los intentos escritos aquí pasan el repaso y, al revés, los del motor oficial también.

El motor oficial no hace falta en la tarjeta: sus números viajan en un fichero de referencia que se prepara antes,
gratis, en cualquier procesador:

    flock /tmp/modelo.lock python -m entrenar.comprobar referencia --modelo M.gguf --manifiesto man.json --banco B --salida ref.jsonl
    python -m entrenar.comprobar tarjeta --base /base --manifiesto man.json --banco B --referencia ref.jsonl --salida /c/c1/trabajo0
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import sys
import time
from pathlib import Path

import torch

from . import formatos as fo
from . import modelo as mo
from . import modelos
from . import repasar as re_
from . import ruido as ru
from .intentos_gpu import generar_lote
from .plantilla import Fichero, Plantilla, leer_manifiesto

CONTROLADOR_MINIMO, KL_MAXIMA = 580, 0.005
OPCIONES = 2000  # fichas por posición en la referencia: fuera de ellas queda menos de una milésima de probabilidad
TURNO, AZAR = 0, hashlib.sha256(b"solo pruebas").digest()  # azar conocido: estas respuestas nunca se entrenan


# --- En cualquier procesador, con el motor oficial ---


def referencia(argv) -> None:
    """Respuestas escritas por el motor oficial y, en cada posición, las opciones más probables con su probabilidad."""
    from .motor_oficial import Motor

    p = argparse.ArgumentParser()
    for x in ("--modelo", "--manifiesto", "--salida"):
        p.add_argument(x, required=True)
    p.add_argument("--banco", required=True, nargs="+")
    p.add_argument("--cuantas", type=int, default=20, help="respuestas en total, a partes iguales de cada fichero de --banco")
    p.add_argument("--fichas", type=int, default=48)
    p.add_argument("--hilos", type=int, default=4)
    p.add_argument("--anadido", action="append", default=[])
    p.add_argument("--gpu", action="store_true")
    a = p.parse_args(argv)
    man, sha = leer_manifiesto(a.manifiesto)
    if fo.sha_fichero(a.modelo) != man["modelo"]["sha256"]:
        raise SystemExit("el fichero del modelo no es el del manifiesto")
    mu, fin, proh = ru.Muestreo.de_manifiesto(man), set(man["fin"]), set(man.get("prohibidas") or [])
    banco, orden = fo.leer_banco(a.banco), lambda e: hashlib.sha256(b"referencia" + e.encode()).digest()
    es = [e for f in a.banco for e in sorted(fo.leer_banco([f]), key=orden)[:a.cuantas // len(a.banco)]]
    salen = []
    with Motor(a.modelo, hilos=a.hilos, anadidos=a.anadido, gpu=a.gpu) as m:
        pl, t = Plantilla(man, m.fichas), (TURNO, fo.CERO, 0)
        for e in es:
            x, y, pasos, final = pl.entrada(banco[e]), [], [], "largo"
            s = ru.semilla_intento(e, sha, t, {TURNO: AZAR}, 0)
            while len(y) < a.fichas:
                ops = m.opciones(x + y, OPCIONES, seguir=bool(y))
                pasos.append([[i for i, _ in ops], [round(l, 5) for _, l in ops]])
                L = torch.full((max(i for i, _ in ops) + 1,), -math.inf, dtype=torch.float64)
                L[[i for i, _ in ops]] = torch.tensor([l for _, l in ops], dtype=torch.float64)
                f = ru.elegir_np(L.numpy(), mu, s, len(x) + len(y) - 1, [i for i in proh if i < len(L)])
                if f in fin or f < 0:
                    final = "eog"
                    break
                y.append(f)
                if ru.en_bucle(y):
                    final = "bucle"
                    break
            salen.append({"e": e, "x": x, "y": y, "final": final, "texto": m.texto(y), "pasos": pasos})
            print(f"{len(salen)}/{len(es)} {len(y)} fichas {final}", flush=True)
    fo.guardar_jsonl(a.salida, salen)


# --- En la tarjeta (o con --cpu, para probar) ---


def distancia(lq, pasos) -> dict:
    """Distancia entre el motor oficial (P, `pasos`) y este modelo (Q, logits) en cada posición de una respuesta.

    Lo que queda fuera de la lista del motor se junta en una sola opción más.
    """
    r = {"kl": [], "kl_al_reves": [], "primera_igual": [], "diferencia_8": []}
    lq = torch.log_softmax(lq.double(), -1)
    for t, (ids, lp) in enumerate(pasos):
        i, p = torch.tensor(ids, device=lq.device), torch.tensor(lp, dtype=torch.float64, device=lq.device)
        q = lq[t, i]
        rp, rq = max(1e-12, 1 - float(p.exp().sum())), max(1e-12, 1 - float(q.exp().sum()))
        r["kl"].append(float((p.exp() * (p - q)).sum()) + rp * math.log(rp / rq))
        r["kl_al_reves"].append(float((q.exp() * (q - p)).sum()) + rq * math.log(rq / rp))
        r["primera_igual"].append(int(lq[t].argmax()) == ids[0])
        r["diferencia_8"].append(float((p[:8] - q[:8]).abs().max()))
    return r


def resumir_distancias(rs: list[dict]) -> dict:
    j = {k: [x for r in rs for x in r[k]] for k in rs[0]}
    n, kl = len(j["kl"]), sorted(j["kl"])
    return {"posiciones": n, **{k: sum(v) / n for k, v in j.items()}, "kl_mediana": kl[n // 2], "kl_p99": kl[int(0.99 * (n - 1))]}


@torch.inference_mode()
def tarjeta(argv) -> int:
    p = argparse.ArgumentParser()
    for x in ("--base", "--manifiesto", "--referencia", "--salida"):
        p.add_argument(x, required=True)
    p.add_argument("--banco", required=True, nargs="+")
    p.add_argument("--tipo", choices=mo.TIPOS, nargs="+", default=["bf16"])
    p.add_argument("--sin-escribir", action="store_true", help="solo comparar, sin escribir respuestas aquí")
    p.add_argument("--cpu", action="store_true")
    a = p.parse_args(argv)
    man, sha = leer_manifiesto(a.manifiesto)
    mu, fin, proh, u = ru.Muestreo.de_manifiesto(man), man["fin"], man.get("prohibidas") or [], man["umbrales"]
    d, sal_dir, r, mal = "cpu" if a.cpu else "cuda", Path(a.salida), {}, []

    def apunta(nombre, valor, bien=True):
        r[nombre] = valor
        if not bien:
            mal.append(nombre)
        print(nombre, "bien" if bien else "MAL", fo.linea(valor), flush=True)
        fo.guardar_json(sal_dir / "comprobacion.json", r | {"mal": mal})

    apunta("maquina", mo.maquina(d))
    if not a.cpu:
        v = mo.controlador()
        apunta("controlador", v, bool(v) and (int(v.split(".")[0]) >= CONTROLADOR_MINIMO or not torch.version.cuda.startswith("13")))
    banco, filas = fo.leer_banco(a.banco), list(fo.leer_jsonl(a.referencia))
    fichero = Fichero(a.base)
    pl = Plantilla(man, fichero.fichas)
    otras = [f["e"] for f in filas if pl.entrada(banco[f["e"]]) != f["x"]]
    apunta("fichas_de_entrada", {"probadas": len(filas), "distintas": otras}, not otras)
    otros = [f["e"] for f in filas if fichero.texto(f["y"]) != f["texto"]]
    apunta("texto_de_las_respuestas", {"probados": len(filas), "distintos": otros}, not otros)
    mo.fijar_todo_repetible()
    for tipo in a.tipo:
        m = mo.cargar_base(a.base, tipo, d)
        sal = mo.Salida(m)
        t = (TURNO, fo.CERO, 0)
        sem, revs, dist = [ru.semilla_intento(f["e"], sha, t, {TURNO: AZAR}, 0) for f in filas], [], []
        for f, s in zip(filas, sem):
            h = mo.oculto(m, torch.tensor([f["x"] + f["y"]], device=d), use_cache=False).last_hidden_state[0]
            L = sal(h[len(f["x"]) - 1:len(f["x"]) - 1 + len(f["pasos"])])
            dist.append(distancia(L, f["pasos"]))
            x = re_.revisar_logits(L, f["y"], f["final"], s, len(f["x"]), mu, fin, proh)
            revs.append(x | {"veredicto": re_.veredicto(x, mu, u), "apto": re_.apto(x, f["final"], mu, u)})
        k = resumir_distancias(dist)
        apunta(f"kl_{tipo}", k, k["kl"] <= KL_MAXIMA)
        z = re_.resumir(revs, mu)
        apunta(f"repaso_del_motor_{tipo}", z, z["bien"] >= 0.95 * z["respuestas"])
        if a.sin_escribir:
            continue
        # Lo que escribe esta máquina por lotes: tiene que ser casi siempre lo mismo que escribió el motor.
        t0 = time.time()
        ys = generar_lote(m, sal, [f["x"] for f in filas], [[s] for s in sem], max(len(f["y"]) for f in filas), mu, fin, proh)
        seg, n = time.time() - t0, sum(len(y[0]["f"]) for y in ys)
        r2 = re_.revisar_lote(m, sal, [(f["x"], y[0], s) for f, y, s in zip(filas, ys, sem)], mu, fin, proh)
        for x, y in zip(r2, ys):
            x |= {"veredicto": re_.veredicto(x, mu, u), "apto": re_.apto(x, y[0]["x"], mu, u)}
        z = re_.resumir(r2, mu) | {"identicas_al_motor": sum(y[0]["f"] == f["y"] for y, f in zip(ys, filas)), "fichas_por_segundo": round(n / seg, 1)}
        # Con memoria (al escribir) y sin ella (al releer) se elige la misma ficha.
        apunta(f"con_y_sin_memoria_{tipo}", z, z["fichas_iguales"] >= 0.97)
        fo.guardar_jsonl(sal_dir / f"respuestas-{tipo}.jsonl", [{"e": f["e"], "t": t, "m": sha, "r": y} for f, y in zip(filas, ys)])
        del m, sal
    print("TODO BIEN" if not mal else f"FALLA: {mal}")
    return 1 if mal else 0


def montajes(argv) -> int:
    """Ensayo de céntimos: ¿se ven las carpetas montadas y se puede escribir en la de salida sin ninguna clave?"""
    import os
    import platform

    p = argparse.ArgumentParser()
    p.add_argument("--leer", nargs="*", default=[])
    p.add_argument("--salida", required=True)
    a = p.parse_args(argv)
    for c in a.leer:
        print(c, sorted(x.name for x in Path(c).iterdir())[:20])
    d = Path(a.salida)
    d.mkdir(parents=True, exist_ok=True)
    r = {"python": platform.python_version(), "torch": torch.__version__, "procesadores": os.cpu_count()}
    pruebas = {"escribir": lambda: (d / "a.txt").write_text("1\n"), "cambiar de nombre": lambda: os.replace(d / "a.txt", d / "b.txt"),
               "volver a escribir": lambda: (d / "b.txt").write_text("2\n"), "leer": lambda: (d / "b.txt").read_text() == "2\n" or 1 / 0,
               "borrar": lambda: (d / "b.txt").unlink()}
    for n, f in pruebas.items():
        try:
            f()
            r[n] = "bien"
        except (OSError, ZeroDivisionError) as e:
            r[n] = f"no: {e}"
    fo.guardar_json(d / "montajes.json", r)
    print(fo.linea(r))
    return int(json.loads((d / "montajes.json").read_text()) != r)


def pesos(argv) -> int:
    """Los pesos originales que se han montado son exactamente los de la versión fijada en modelos.py."""
    p = argparse.ArgumentParser()
    p.add_argument("--base", required=True)
    p.add_argument("--manifiesto", required=True)
    a = p.parse_args(argv)
    h, quiero = fo.sha_fichero(Path(a.base) / "model.safetensors"), modelos.del_manifiesto(leer_manifiesto(a.manifiesto)[0]).pesos[2]
    print("pesos", h, "bien" if h == quiero else f"MAL: debía ser {quiero}")
    return int(h != quiero)


if __name__ == "__main__":
    ordenes = {"montajes": montajes, "pesos": pesos, "referencia": referencia, "tarjeta": tarjeta}
    if sys.argv[1:2] == [] or sys.argv[1] not in ordenes:
        raise SystemExit("di una de estas: " + ", ".join(ordenes))
    raise SystemExit(ordenes[sys.argv[1]](sys.argv[2:]))
