"""Vuelve a leer intentos con el modelo propio y mide cuánto se alejan (nota R de spec/MOTOR.md, sección 6).

Da la misma nota que `Base.Revisar` en Go y, además, la ficha que habría elegido este ordenador en cada
posición con el mismo azar: esa es la única que se usa después como objetivo del entrenamiento.

    python -m entrenar.repasar --base /base --manifiesto man.json --banco banco.jsonl --turnos turnos.json \\
        --intentos /c/c1/intentos --salida /c/c1/revisiones
    python -m entrenar.repasar cruzar --modelo M.gguf ...   (repite una muestra con el motor oficial y compara)
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import sys
from pathlib import Path

import torch

from . import formatos as fo
from . import modelo as mo
from . import ruido as ru
from .plantilla import Fichero, Plantilla, leer_manifiesto

HOLGURA_NOTA, HOLGURA_SALTO = 0.5, 1.5
LISTA = 80  # el motor oficial da 64 opciones y 16 más por si algunas están prohibidas


def _mil(x: float) -> int:
    return int(math.floor(x * 1000 + 0.5))


def revisar_logits(L, y: list[int], final: str, semilla: int, n_entrada: int, mu: ru.Muestreo, fin, prohibidas) -> dict:
    """L: logits [pasos, vocabulario] tras la entrada y tras cada ficha de la respuesta (un paso más si acabó en "eog").

    Devuelve los campos de tipos.Revision y además v (elección propia en cada paso) e iguales.
    """
    pasos, d = L.shape[0], L.device
    if pasos != len(y) + (final == "eog"):
        raise ValueError("faltan logits")
    v, i = ru.mejores(L, LISTA)
    z = v.to(torch.float64) / mu.temp
    proh = torch.isin(i, torch.tensor(sorted(prohibidas) or [-1], device=d)) | ~torch.isfinite(z)
    pos = torch.arange(n_entrada - 1, n_entrada - 1 + pasos, device=d)[:, None]
    g = ru.g_semilla(semilla, pos, i) if mu.t_mil else torch.zeros_like(z)
    menos = torch.full_like(z, -math.inf)
    zl = torch.where(proh, menos, z)
    mx = zl.max(-1, keepdim=True).values
    corte = mx + mu.ln_corte
    dentro = (zl >= corte) & ~proh
    dentro &= dentro.cumsum(-1) <= mu.k if d.type == "cpu" else (torch.cumsum(dentro.int().cpu(), -1).to(d) <= mu.k)
    vg = torch.where(dentro, z + g, menos)
    propia = _menor_de_los_mejores(vg, i)
    # Una opción que roza el corte puede estar dentro para un ordenador y fuera para otro: no cuenta como «mejor». Para la
    # nota se piden 0,5 de holgura; para el salto máximo y las reglas del final, 1,5. La primera de la lista cuenta siempre.
    firmes = lambda holgura: torch.where(dentro & ((zl >= corte + holgura) | (zl == mx)), z + g, menos)
    mejor, seguras = firmes(HOLGURA_NOTA).max(-1).values, firmes(HOLGURA_SALTO)
    mejor_salto, tope = seguras.max(-1).values, _menor_de_los_mejores(seguras, i)
    q = torch.where(dentro, torch.exp(z - mx), torch.zeros_like(z))
    sw = float((1 - (q * q).sum(-1) / q.sum(-1) ** 2).sum())
    fins = torch.tensor(sorted(fin), device=d)
    sm = md = 0.0
    marca, iguales = "", 0
    if y:
        t = len(y)
        a = torch.tensor(y, device=d)
        donde = i[:t] == a[:, None]
        esta = donde.any(-1)
        za = torch.where(donde, z[:t], menos[:t]).max(-1).values
        ga = ru.g_semilla(semilla, pos[:t, 0], a) if mu.t_mil else torch.zeros_like(za)
        falta = lambda m: torch.where(esta, (m[:t] - (za + ga)).clamp(min=0), torch.full_like(za, math.inf))
        dif, salto = falta(mejor), falta(mejor_salto)
        prohibida = torch.isin(a, torch.tensor(sorted(prohibidas) or [-1], device=d))
        m = torch.where(prohibida | ~esta | (za < corte[:t, 0] - HOLGURA_SALTO), torch.ones_like(dif), dif.clamp(max=1))
        sm, md = float(m.sum()), float(salto.clamp(max=1000).max())
        debia = torch.isin(tope[:t], fins) & (salto > 1)
        orden = [(int(k), "prohibida") for k in prohibida.nonzero()[:, 0][:1]] + [(int(k), "fin") for k in debia.nonzero()[:, 0][:1]]
        if prohibida.any():
            marca = "prohibida"
        elif orden:
            marca = "fin"
        iguales = int((propia[:t] == a).sum())
    if final == "eog":
        k = pasos - 1
        es = torch.isin(i[k], fins)
        dif, salto = (max(0.0, float((m[k] - (z[k] + g[k]))[es].min())) if es.any() else math.inf for m in (mejor, mejor_salto))
        if salto > 1:
            marca = "fin"
        sm += min(1.0, dif)
        md = max(md, min(salto, 1000.0))
        iguales += int(propia[k]) in set(fin)
    if not marca and md > 3:
        marca = "salto"
    return {"n": len(y), "suma_m": _mil(sm), "suma_w": _mil(sw), "max_d": _mil(md), "marca": marca, "iguales": iguales,
            "v": propia.tolist()}


def imposible(y: list[int], final: str, fin, vocabulario: int) -> str:
    """Respuestas que el programa honrado no puede escribir (como en Go). Devuelve la marca que lo explica, o ""."""
    if any(not 0 <= t < vocabulario for t in y):
        return "prohibida"
    if set(y) & set(fin):  # siguió escribiendo después de terminar
        return "fin"
    corta = next((i + 1 for i in range(ru.VENTANA_BUCLE - 1, len(y)) if ru.en_bucle(y[:i + 1])), None)
    if (corta is not None and corta < len(y)) or (corta == len(y)) != (final == "bucle"):
        return "fin"
    return ""


def _menor_de_los_mejores(v, i):
    lejos = torch.full_like(i, 1 << 40)
    r = torch.where((v == v.max(-1, keepdim=True).values) & torch.isfinite(v), i, lejos).min(-1).values
    return torch.where(r == (1 << 40), torch.full_like(r, -1), r)


def nota_r(rev: dict, mu: ru.Muestreo) -> float | None:
    """R = T²·m/w. None si no hay evidencia ninguna."""
    return mu.temp**2 * rev["suma_m"] / rev["suma_w"] if rev["suma_w"] else None


def veredicto(rev: dict, mu: ru.Muestreo, u: dict) -> str:
    """bien, duda o mal, con los umbrales del manifiesto (igual que motor.Veredicto)."""
    t, m, w, d = mu.t_mil or 250, rev["suma_m"], rev["suma_w"], rev["max_d"]
    total, r, mucha = m * t // 1000 * t // 1000, m * 1000 // w * t // 1000 * t // 1000 if w else 0, w >= u["min_w"]
    if d * t // 1000 > 8000 or (r > u["r_mal"] if mucha else total > 2000 + w // 5):
        return "mal"
    return "duda" if (r > u["r_bien"] if mucha else total > 500 + w * 8 // 100) or d > u["salto_d"] or rev["marca"] else "bien"


def apto(rev: dict, final: str, mu: ru.Muestreo, u: dict) -> bool:
    """¿Se puede entrenar con este intento? R ≤ 0,08 y ningún hueco mayor de 3; con poca evidencia, todo igual."""
    if rev["suma_w"] < u["min_w"]:
        return rev["iguales"] == rev["n"] + (final == "eog") and not rev["marca"]
    return veredicto(rev, mu, u) == "bien"


@torch.inference_mode()
def revisar_lote(m, salida, filas: list[tuple[list[int], dict, int]], mu, fin, prohibidas) -> list[dict]:
    """filas: (entrada, intento, semilla). El relleno va detrás, donde no puede influir en lo anterior."""
    d, r = salida.pesos.device, []
    for _, y, _ in filas:
        marca = imposible(y["f"], y["x"], fin, len(salida.pesos))
        r.append({"n": len(y["f"]), "suma_m": 10**9, "suma_w": 10**6, "max_d": 10**6, "marca": marca, "iguales": 0, "v": []} if marca else None)
    quedan = [k for k, x in enumerate(r) if x is None]
    if not quedan:
        return r
    largo = max(len(filas[k][0]) + len(filas[k][1]["f"]) for k in quedan)
    ids = torch.tensor([(f := filas[k][0] + filas[k][1]["f"]) + [0] * (largo - len(f)) for k in quedan], device=d)
    h = mo.oculto(m, ids, use_cache=False).last_hidden_state
    for i, k in enumerate(quedan):
        x, y, s = filas[k]
        pasos = len(y["f"]) + (y["x"] == "eog")
        r[k] = revisar_logits(salida(h[i, len(x) - 1:len(x) - 1 + pasos]), y["f"], y["x"], s, len(x), mu, fin, prohibidas)
    return r


def revisar_con_motor(motor, x: list[int], y: dict, semilla: int, mu, fin, prohibidas) -> dict:
    """Lo mismo, preguntando al motor oficial ficha a ficha como hace un nodo."""
    pasos = len(y["f"]) + (y["x"] == "eog")
    filas = [motor.opciones(x + y["f"][:t], LISTA, seguir=t > 0) for t in range(pasos)]
    v = 1 + max(max(i for i, _ in f) for f in filas)
    L = torch.full((pasos, max(v, 1 + max([*y["f"], *fin, 0]))), -math.inf, dtype=torch.float64)
    for t, f in enumerate(filas):
        L[t, [i for i, _ in f]] = torch.tensor([l for _, l in f], dtype=torch.float64)
    return revisar_logits(L, y["f"], y["x"], semilla, len(x), mu, fin, prohibidas)


def _comunes(p) -> None:
    p.add_argument("--manifiesto", required=True)
    p.add_argument("--banco", required=True, nargs="+")
    p.add_argument("--turnos", required=True)
    p.add_argument("--intentos", required=True, nargs="+", help="ficheros o carpetas de intentos y de recibos")
    p.add_argument("--base", required=True)
    p.add_argument("--salida", required=True)


def revisar_todo(argv) -> None:
    p = argparse.ArgumentParser()
    _comunes(p)
    cuales = p.add_mutually_exclusive_group()
    cuales.add_argument("--solo", help="JSONL con {e, t, a}: repasar solo esos intentos")
    cuales.add_argument("--corrector", help="repasar solo lo que puede hacer falta en `elegir`, según este corrector")
    p.add_argument("--filas", type=int, default=8)
    p.add_argument("--tipo", choices=mo.TIPOS, default="bf16")
    p.add_argument("--parte", default="0/1")
    p.add_argument("--cpu", action="store_true")
    a = p.parse_args(argv)
    man, sha = leer_manifiesto(a.manifiesto)
    mu, u, fin, proh = ru.Muestreo.de_manifiesto(man), man["umbrales"], man["fin"], man.get("prohibidas") or []
    banco, turnos, todos = fo.leer_banco(a.banco), fo.leer_turnos(a.turnos), fo.leer_intentos(a.intentos, sha)
    fichero = Fichero(a.base)
    solo = {fo.clave(o) for o in fo.leer_jsonl(a.solo)} if a.solo else None
    if a.corrector:
        from .elegir import utiles
        from .grpo import cargar_corrector
        solo = utiles(banco, todos, cargar_corrector(a.corrector), fichero.texto)
    i, n = map(int, a.parte.split("/"))
    carpeta = Path(a.salida) / f"parte-{i:02d}-de-{n:02d}"
    hechas = {fo.clave(o) for o in fo.leer_jsonl(carpeta)} if carpeta.exists() else set()
    pend = [(e, t, k) for j, (e, t) in enumerate(sorted(todos)) if j % n == i for k in range(len(todos[e, t]))
            if (solo is None or (e, t, k) in solo) and (e, t, k) not in hechas]
    print(f"parte {i} de {n}: {len(pend)} intentos por repasar, {len(hechas)} ya hechos", flush=True)
    pl = Plantilla(man, fichero.fichas)
    ent = {e: pl.entrada(banco[e]) for e in {e for e, _, _ in pend}}
    pend.sort(key=lambda q: (len(ent[q[0]]) + len(todos[q[0], q[1]][q[2]]["f"]), q))
    mo.fijar_todo_repetible()
    m = mo.cargar_base(a.base, a.tipo, "cpu" if a.cpu else "cuda")
    sal, lote, cuenta = mo.Salida(m), len(list(carpeta.glob("*.jsonl"))) if carpeta.exists() else 0, {}
    for k in range(0, len(pend), 64 * a.filas):
        out = []
        for j in range(k, min(k + 64 * a.filas, len(pend)), a.filas):
            qs = pend[j:min(j + a.filas, k + 64 * a.filas)]
            rs = revisar_lote(m, sal, [(ent[e], todos[e, t][x], ru.semilla_intento(e, sha, t, turnos, x)) for e, t, x in qs], mu, fin, proh)
            for (e, t, x), r in zip(qs, rs):
                r |= {"e": e, "t": t, "a": x, "apto": apto(r, todos[e, t][x]["x"], mu, u), "veredicto": veredicto(r, mu, u)}
                cuenta[r["veredicto"]] = cuenta.get(r["veredicto"], 0) + 1
                out.append(r)
        fo.guardar_jsonl(carpeta / f"lote-{lote:05d}.jsonl", out)
        lote += 1
        print(f"{min(k + 64 * a.filas, len(pend))}/{len(pend)} {cuenta}", flush=True)


def cruzar(argv) -> None:
    """Repite una muestra con el motor oficial. Sirve para saber cuánto ruido hay entre las dos formas de calcular."""
    from .motor_oficial import Motor

    p = argparse.ArgumentParser()
    _comunes(p)
    p.add_argument("--modelo", required=True, help="fichero GGUF del manifiesto")
    p.add_argument("--anadido", action="append", default=[])
    p.add_argument("--muestra", type=int, default=64)
    p.add_argument("--sorteo", default="0", help="texto que decide la muestra")
    p.add_argument("--hilos", type=int, default=4)
    p.add_argument("--gpu", action="store_true")
    a = p.parse_args(argv)
    man, sha = leer_manifiesto(a.manifiesto)
    if fo.sha_fichero(a.modelo) != man["modelo"]["sha256"]:
        raise SystemExit("el fichero del modelo no es el del manifiesto")
    mu, u, fin, proh = ru.Muestreo.de_manifiesto(man), man["umbrales"], man["fin"], man.get("prohibidas") or []
    banco, turnos, todos = fo.leer_banco(a.banco), fo.leer_turnos(a.turnos), fo.leer_intentos(a.intentos, sha)
    lista = sorted((e, t, k) for (e, t), r in todos.items() for k in range(len(r)))
    lista.sort(key=lambda q: hashlib.sha256(f"{a.sorteo}|{q}".encode()).digest())
    out = []
    with Motor(a.modelo, hilos=a.hilos, anadidos=a.anadido, gpu=a.gpu) as motor:
        pl = Plantilla(man, motor.fichas)
        for e, t, k in lista[:a.muestra]:
            y = todos[e, t][k]
            r = revisar_con_motor(motor, pl.entrada(banco[e]), y, ru.semilla_intento(e, sha, t, turnos, k), mu, fin, proh)
            out.append(r | {"e": e, "t": t, "a": k, "veredicto": veredicto(r, mu, u), "apto": apto(r, y["x"], mu, u)})
            print(e, t, k, out[-1]["veredicto"], nota_r(r, mu), flush=True)
    fo.guardar_jsonl(a.salida, out)
    print(json.dumps(resumir(out, mu)))


def resumir(filas: list[dict], mu) -> dict:
    rs = sorted(x for x in (nota_r(f, mu) for f in filas) if x is not None)
    n, ig = sum(f["n"] for f in filas), sum(f["iguales"] for f in filas)
    return {"respuestas": len(filas), "fichas": n, "bien": sum(f["veredicto"] == "bien" for f in filas),
            "aptas": sum(f["apto"] for f in filas), "R_mediana": rs[len(rs) // 2] if rs else None, "R_mayor": rs[-1] if rs else None,
            "R_conjunta": mu.temp**2 * sum(f["suma_m"] for f in filas) / max(1, sum(f["suma_w"] for f in filas)),
            "fichas_iguales": ig / max(1, sum(len(f["v"]) for f in filas))}


if __name__ == "__main__":
    cruzar(sys.argv[2:]) if sys.argv[1:2] == ["cruzar"] else revisar_todo(sys.argv[1:])
