"""Brazo de control: aprende de respuestas ya elegidas (una vuelta) con el modelo base congelado.

En cada posición de la respuesta, el modelo recibe la ficha que escribió quien hizo el intento, pero lo que se
le enseña es la ficha que elige el propio entrenador con el mismo azar público y el modelo sin añadido. Así,
una ficha cambiada por alguien puede quedar como contexto, pero nunca como objetivo. La posición en la que la
respuesta termina también se enseña: los recibos no llevan esa ficha y sin ella el modelo no aprendería a parar.

La pérdida se mide solo entre las fichas de las que se sorteó (corte min_p y 64 mejores del modelo base).

Ajustes: r=16, alfa=32, AdamW, 1e-4 con 10 pasos de subida y bajada en coseno, recorte 1,0, sin decaimiento, 16
filas por paso, una vuelta. Cada paso deja un resumen encadenado con el anterior: si dos ejecuciones no
coinciden, el registro dice en qué paso se separaron. Dos ejecuciones iguales dan el mismo sha256.

    python -m entrenar.entrenar --base /base --manifiesto man.json --turnos turnos.json --datos datos.jsonl --azar <64 hex> --salida S
"""

from __future__ import annotations

import argparse
import contextlib
import hashlib
import json
import math
import os
import time
from pathlib import Path

import torch
import torch.nn.functional as F

from . import formatos as fo
from . import modelo as mo
from . import modelos
from . import ruido as ru
from .plantilla import leer_manifiesto

SUBIDA, FILAS_PASO, RECORTE, VUELTAS = 10, 16, 1.0, 1
TROZO = 512  # posiciones de las que se calcula a la vez todo el vocabulario: un megabyte cada una


# --- Piezas comunes con grpo.py ---


def ritmo(paso: int, total: int, lr: float, subida: int) -> float:
    """Tasa de aprendizaje del paso 0, 1, 2…: sube en línea recta y baja en coseno hasta casi cero."""
    if paso < subida:
        return lr * (paso + 1) / subida
    return lr * 0.5 * (1 + math.cos(math.pi * (paso - subida) / max(1, total - subida)))


def grupos(filas: list[dict], maximo: int) -> list[list[dict]]:
    """Filas que se calculan a la vez: como mucho `maximo` fichas contando el relleno, y siempre al menos una fila.

    El orden es fijo, por largo; el relleno va detrás y no influye en lo que se calcula.
    """
    largo = lambda f: len(f["x"]) + len(f["y"])
    r = []
    for f in sorted(filas, key=lambda f: (largo(f), fo.linea([f["e"], f["t"], f["a"]]))):
        if r and (len(r[-1]) + 1) * largo(f) <= maximo:
            r[-1].append(f)
        else:
            r.append([f])
    return r


def ocultos_respuesta(m, filas: list[dict], d):
    """Lo que calcula el modelo en cada posición que decide una ficha de la respuesta, todas seguidas.

    Una fila tiene len(y) posiciones y una más, la del final, si la respuesta terminó sola (`fin` verdadero).
    """
    largo = max(len(f["x"]) + len(f["y"]) for f in filas)
    ids = torch.tensor([f["x"] + f["y"] + [0] * (largo - len(f["x"]) - len(f["y"])) for f in filas], device=d)
    with mo.ahorrando_memoria(m) if torch.is_grad_enabled() else contextlib.nullcontext():
        h = mo.oculto(m, ids, use_cache=False).last_hidden_state
    return torch.cat([h[k, len(f["x"]) - 1:len(f["x"]) - 1 + posiciones(f)] for k, f in enumerate(filas)])


def posiciones(f: dict) -> int:
    return len(f["y"]) + bool(f.get("fin", True))


def donde(filas: list[dict], d):
    """Posición de cada decisión y semilla de su fila, en el mismo orden que ocultos_respuesta."""
    pos = torch.cat([torch.arange(len(f["x"]) - 1, len(f["x"]) - 1 + posiciones(f)) for f in filas]).to(d)
    sem = torch.cat([torch.full((posiciones(f),), f["semilla"], dtype=torch.int64) for f in filas]).to(d)
    return pos, sem


@torch.no_grad()
def sorteo_propio(sal, h, pos, sem, mu, proh, trozo=TROZO):
    """(fichas del conjunto, cuáles valen, lugar de la elegida dentro del conjunto, ficha elegida) por posición."""
    ids, dentro, o = [], [], []
    for i in range(0, len(h), trozo):
        L = sal(h[i:i + trozo].detach())
        if len(proh):
            L[:, proh] = -math.inf
        a, _, b, _ = ru.candidatos(L, mu)
        ids.append(a)
        dentro.append(b)
        o.append(ru.elegir(L, mu, sem[i:i + trozo], pos[i:i + trozo]))
    ids, dentro, o = torch.cat(ids), torch.cat(dentro), torch.cat(o)
    if bool((o < 0).any()):
        raise ValueError("no queda ninguna ficha permitida")
    k = int(dentro.sum(-1).max())
    ids, dentro = ids[:, :k], dentro[:, :k]
    return ids, dentro, (ids == o[:, None]).to(torch.int64).argmax(-1), o


def optimizador(ps: dict, lr: float):
    return torch.optim.AdamW(ps.values(), lr=lr, betas=(0.9, 0.999), eps=1e-8, weight_decay=0.0, foreach=False, fused=False)


def bytes_de(t) -> bytes:
    return t.detach().to("cpu", torch.float32).contiguous().numpy().tobytes()


class Cadena:
    """Resumen encadenado: cada paso incluye el anterior, los datos, los gradientes y los pesos."""

    def __init__(self, ps: dict, azar: bytes, etiqueta: bytes):
        self.ps, h = ps, hashlib.sha256(b"rv1/mejora/cadena/" + etiqueta + azar)
        for x in ps.values():
            h.update(bytes_de(x))
        self.valor = h.digest()

    def paso(self, datos, opt) -> str:
        """Da el paso del optimizador entre el resumen de los gradientes y el de los pesos."""
        h = hashlib.sha256(self.valor + fo.linea(datos).encode())
        for x in self.ps.values():
            h.update(bytes_de(x.grad))
        opt.step()
        for x in self.ps.values():
            h.update(bytes_de(x))
        self.valor = h.digest()
        return self.valor.hex()


# --- Aprender de respuestas elegidas ---


def orden_filas(filas: list[dict], azar: bytes, vuelta: int) -> list[int]:
    """Orden de las filas: lo decide el azar público, no la posición en el fichero."""
    return sorted(range(len(filas)), key=lambda i: hashlib.sha256(
        b"rv1/mejora/orden" + azar + vuelta.to_bytes(4, "big") + fo.linea([filas[i]["e"], filas[i]["t"], filas[i]["a"]]).encode()).digest())


@torch.no_grad()
def objetivos_propios(m, sal, filas: list[dict], mu, prohibidas, d, maximo: int) -> tuple[int, int]:
    """Paso 0: el modelo base elige la ficha de cada posición y fija el conjunto del que se sorteó.

    Cada fila necesita `semilla`. Le añade "o" (objetivos), "c" (conjunto), "dentro" y "lugar". Devuelve
    (posiciones, cuántas no eran la que apuntó el repaso).
    """
    proh = torch.tensor(sorted(prohibidas), dtype=torch.int64, device=d)
    n = distintas = 0
    for g in grupos(filas, maximo):
        ids, dentro, lugar, o = sorteo_propio(sal, ocultos_respuesta(m, g, d), *donde(g, d), mu, proh)
        i = 0
        for f in g:
            k = posiciones(f)
            f["o"], f["c"], f["dentro"], f["lugar"] = o[i:i + k].tolist(), ids[i:i + k].cpu(), dentro[i:i + k].cpu(), lugar[i:i + k].cpu()
            i += k
            n += k
            distintas += sum(a != b for a, b in zip(f["o"], f["v"])) if "v" in f else 0
    return n, distintas


def _juntar(ts, relleno):
    k = max(t.shape[1] for t in ts)
    return torch.cat([F.pad(t, (0, k - t.shape[1]), value=relleno) for t in ts])


def perdida(m, sal, g: list[dict], mu, d):
    """Suma de -log p(objetivo) dentro del conjunto, en todas las posiciones del grupo."""
    c, dentro = _juntar([f["c"] for f in g], 0).to(d), _juntar([f["dentro"] for f in g], False).to(d)
    lp = mo.log_en_conjunto(sal.de(ocultos_respuesta(m, g, d), c), dentro, mu.temp)
    return -lp.gather(-1, torch.cat([f["lugar"] for f in g]).to(d)[:, None]).sum()


@torch.no_grad()
def medir(m, sal, filas: list[dict], d, maximo: int, campo="o") -> float:
    """Media por ficha de -log p contra todo el vocabulario: lo mismo que da el motor oficial."""
    s = n = 0
    for g in grupos(filas, maximo):
        o, h = torch.tensor([t for f in g for t in f[campo]], device=d), ocultos_respuesta(m, g, d)
        for i in range(0, len(o), TROZO):
            s -= float(torch.log_softmax(sal(h[i:i + TROZO]), -1).gather(-1, o[i:i + TROZO, None]).sum(dtype=torch.float64))
        n += len(o)
    return s / max(1, n)


def entrenar(m, sal, filas, azar: bytes, mu, d, *, lr, maximo, subida=SUBIDA, por_paso=FILAS_PASO, vueltas=VUELTAS, pasos=0, aviso=print,
             registro=None) -> tuple[list[dict], str]:
    """Entrena y devuelve (registro de pasos, último eslabón de la cadena de resúmenes)."""
    ps = mo.parametros(m)
    opt, cadena, diario, lotes = optimizador(ps, lr), Cadena(ps, azar, b"control"), [], []
    for v in range(vueltas):
        o = orden_filas(filas, azar, v)
        lotes += [[filas[i] for i in o[k:k + por_paso]] for k in range(0, len(o), por_paso)]
    lotes = lotes[:pasos] if pasos else lotes
    for paso, lote in enumerate(lotes):
        t0 = time.time()
        for g in opt.param_groups:
            g["lr"] = ritmo(paso, len(lotes), lr, subida)
        n, s = sum(len(f["o"]) for f in lote), 0.0
        opt.zero_grad(set_to_none=True)
        for g in grupos(lote, maximo):
            l = perdida(m, sal, g, mu, d)
            (l / n).backward()
            s += float(l.detach())
        norma = torch.nn.utils.clip_grad_norm_(ps.values(), RECORTE, error_if_nonfinite=True, foreach=False)
        eslabon = cadena.paso([[f["e"], f["t"], f["a"], f["o"]] for f in lote], opt)
        diario.append({"paso": paso + 1, "perdida": s / n, "fichas": n, "norma": float(norma), "lr": opt.param_groups[0]["lr"],
                       "cadena": eslabon, "segundos": round(time.time() - t0, 2)})
        aviso(fo.linea(diario[-1]))
        if registro:
            registro(diario)
    return diario, cadena.valor.hex()


def separar(filas: list[dict], azar: bytes, cuantas: int) -> tuple[list[dict], list[dict]]:
    """Aparta filas que no se entrenan, sin dejar el mismo ejercicio en los dos lados."""
    es = sorted({f["e"] for f in filas}, key=lambda e: hashlib.sha256(b"rv1/mejora/aparte" + azar + e.encode()).digest())
    fuera, n = set(), 0
    for e in es:
        if n >= cuantas:
            break
        fuera.add(e)
        n += sum(f["e"] == e for f in filas)
    return [f for f in filas if f["e"] not in fuera], [f for f in filas if f["e"] in fuera]


def leer_azar(t: str) -> bytes:
    b = bytes.fromhex(t)
    if len(b) != 32:
        raise SystemExit("--azar tiene que ser de 64 cifras hexadecimales")
    return b


def argumentos_comunes(p) -> None:
    for x in ("--base", "--manifiesto", "--salida"):
        p.add_argument(x, required=True)
    p.add_argument("--azar", required=True, help="64 cifras hexadecimales de la ronda de drand posterior a congelar los datos")
    p.add_argument("--objetivos", choices=mo.OBJETIVOS, default="todo")
    p.add_argument("--r", type=int, default=mo.R)
    p.add_argument("--subida", type=int, default=SUBIDA)
    p.add_argument("--a-la-vez", type=int, help="fichas por cálculo al aprender; cambia los bits: las dos ejecuciones usan el mismo")
    p.add_argument("--tipo", choices=mo.TIPOS, default="bf16")
    p.add_argument("--hilos", type=int, default=int(os.environ.get("OMP_NUM_THREADS") or 4))
    p.add_argument("--cpu", action="store_true", help="solo para pruebas")


def completar(a, lr: str) -> None:
    """Lo que no se ha dicho en la orden sale de la tabla de familias."""
    f = modelos.familia(mo.leer_config(a.base))
    a.a_la_vez, a.lr = a.a_la_vez or f.a_la_vez, a.lr or getattr(f, lr)


def guardar_resultado(carpeta: Path, m, man, a, res: dict, d) -> dict:
    r, origen = a.r, Path(a.base) / "base.json"  # de dónde han salido los pesos, si se sacaron del fichero de la red
    res["base"] = json.loads(origen.read_text()) if origen.exists() else {}
    res["sha256_anadido"] = mo.guardar_anadido(mo.parametros(m), carpeta / "anadido", man["modelo"]["origen"], r, 2 * r)
    res["maquina"] = mo.maquina(d)
    if d == "cuda":
        res["memoria_maxima"] = torch.cuda.max_memory_allocated()
    fo.guardar_json(carpeta / "resultado.json", res)
    return res


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    argumentos_comunes(p)
    p.add_argument("--datos", required=True, nargs="+")
    p.add_argument("--turnos", required=True, help='JSON {"turno": "azar de ese turno en hexadecimal"}')
    p.add_argument("--placebo", action="store_true", help="los datos son los del placebo: el resultado se marca y nunca se ofrece")
    p.add_argument("--aparte", type=int, default=200, help="filas que no se entrenan y sirven para comprobar la conversión")
    p.add_argument("--filas-paso", type=int, default=FILAS_PASO)
    p.add_argument("--lr", type=float, help="si no se dice, la de su familia en modelos.py")
    p.add_argument("--vueltas", type=int, default=VUELTAS)
    p.add_argument("--pasos", type=int, default=0, help="parar tras estos pasos (pruebas)")
    a = p.parse_args()
    completar(a, "lr_control")
    azar, t0, d, sal_dir = leer_azar(a.azar), time.time(), "cpu" if a.cpu else "cuda", Path(a.salida)
    man, sha = leer_manifiesto(a.manifiesto)
    filas = list(fo.leer_jsonl(a.datos))
    a.prueba = any(f.get("tipo") == "prueba" for f in filas)  # lo que sale de datos de prueba nunca se ofrece
    if any(f.get("tipo") == "placebo" for f in filas) != a.placebo:
        raise SystemExit("los datos son de placebo y no se ha dicho --placebo, o al revés")
    turnos = fo.leer_turnos(a.turnos)
    for f in filas:
        f["t"] = fo.tarea(f["t"])
        f["semilla"] = ru.semilla_intento(f["e"], sha, f["t"], turnos, f["a"])
    entreno, aparte = separar(filas, azar, a.aparte)
    if not entreno or a.aparte and not aparte:
        raise SystemExit(f"no hay filas suficientes: {len(entreno)} para entrenar y {len(aparte)} apartadas")
    mo.fijar_todo_repetible(a.hilos if a.cpu else None)
    sal_dir.mkdir(parents=True, exist_ok=True)
    m = mo.cargar_base(a.base, a.tipo, d)
    sal, mu = mo.Salida(m), ru.Muestreo.de_manifiesto(man)
    n, distintas = objetivos_propios(m, sal, filas, mu, man.get("prohibidas") or [], d, 4 * a.a_la_vez)
    print(f"{len(filas)} filas, {n} objetivos; {distintas} no coinciden con los del repaso", flush=True)
    m = mo.poner_anadido(m, a.objetivos, azar, a.r, 2 * a.r)
    antes = medir(m, sal, aparte, d, a.a_la_vez)
    diario, cadena = entrenar(m, sal, entreno, azar, mu, d, lr=a.lr, subida=a.subida, por_paso=a.filas_paso, vueltas=a.vueltas,
                              maximo=a.a_la_vez, pasos=a.pasos, registro=lambda x: fo.guardar_jsonl(sal_dir / "pasos.jsonl", x),
                              aviso=lambda s: print(s, flush=True))
    despues = medir(m, sal, aparte, d, a.a_la_vez)
    fo.guardar_jsonl(sal_dir / "aparte.jsonl", [{k: f[k] for k in ("e", "t", "a", "x", "y", "o")} for f in aparte])
    ajustes = {k: getattr(a, k) for k in ("objetivos", "r", "placebo", "prueba", "filas_paso", "a_la_vez", "lr", "subida", "vueltas", "pasos", "tipo", "azar")}
    ajustes |= {"alfa": 2 * a.r, "recorte": RECORTE, "manifiesto": sha, "datos": [fo.sha_fichero(x) for x in a.datos],
                "filas_entrenadas": len(entreno), "filas_aparte": len(aparte)}
    res = guardar_resultado(sal_dir, m, man, a, {
        "metodo": "control", "cadena": cadena, "pasos": len(diario), "ajustes": ajustes, "objetivos_distintos_del_repaso": distintas,
        "posiciones": n, "perdida_aparte_antes": antes, "perdida_aparte_despues": despues, "segundos": round(time.time() - t0, 1)}, d)
    print(json.dumps({k: res[k] for k in ("sha256_anadido", "cadena", "perdida_aparte_antes", "perdida_aparte_despues", "segundos")}))


if __name__ == "__main__":
    main()
