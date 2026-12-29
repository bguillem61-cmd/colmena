"""Finalista: aprende comparando ocho respuestas propias a cada ejercicio (GRPO) en la tarjeta alquilada.

Cada paso:
1. toma 16 ejercicios en el orden que fija el azar público;
2. escribe 8 respuestas a cada uno con el modelo tal como está ahora y ruido público por ficha;
3. el corrector tolerante pone 1 si el resultado es correcto y 0 si no; una respuesta cortada, en bucle o en otro
   idioma es 0, y no hay premio por la forma;
4. los grupos con todo bien o todo mal no enseñan nada y se saltan;
5. sube la probabilidad de las respuestas mejores que la media de su grupo y baja la de las peores, sin alejarse
   del modelo original (castigo KL de 0,04). Todo se mide dentro del conjunto de fichas del que se sorteó.

El objetivo de cada posición es la ficha que elige el propio entrenador al releer la respuesta con el mismo ruido.
Solo vale el último paso: no se escoge entre copias intermedias. Dos ejecuciones iguales dan el mismo sha256.

    python -m entrenar.grpo --base /base --manifiesto man.json --banco banco.jsonl --lista aprendibles.jsonl --azar <64 hex> --salida S
"""

from __future__ import annotations

import argparse
import hashlib
import importlib
import json
import math
import time
from collections import Counter
from pathlib import Path

import torch

from . import entrenar as en
from . import filtro
from . import formatos as fo
from . import modelo as mo
from . import ruido as ru
from .intentos_gpu import generar_lote
from .plantilla import Fichero, Plantilla, leer_manifiesto

PASOS, EJERCICIOS, RESPUESTAS, KL, RECORTE_RAZON, MAX_FICHAS = 100, 16, 8, 0.04, 0.2, 384
CORRECTOR = "comun.correctores:corregir"


def orden_ejercicios(ids, azar: bytes, cuantos: int) -> list[str]:
    """Los ejercicios de todos los pasos seguidos: vueltas completas, cada una en un orden sorteado."""
    ids, r, v = sorted(set(ids)), [], 0
    while len(r) < cuantos:
        r += sorted(ids, key=lambda e: hashlib.sha256(b"rv1/mejora/grpo" + azar + v.to_bytes(4, "big") + e.encode()).digest())
        v += 1
    return r[:cuantos]


def ventajas(notas: list[int]) -> list[float]:
    """Cuánto mejor que su grupo es cada respuesta, en desviaciones típicas. Ceros si todas son iguales."""
    n, media = len(notas), sum(notas) / len(notas)
    d = math.sqrt(sum((x - media) ** 2 for x in notas) / max(1, n - 1))
    return [(x - media) / d if d else 0.0 for x in notas]


def perdida(m, sal, g: list[dict], mu, proh, d) -> tuple:
    """(suma de la pérdida, medidas) de unas filas con `ventaja` y `semilla`."""
    pos, sem = en.donde(g, d)
    with torch.no_grad(), m.disable_adapter():
        hb = en.ocultos_respuesta(m, g, d)
    h = en.ocultos_respuesta(m, g, d)
    ids, dentro, lugar, o = en.sorteo_propio(sal, h, pos, sem, mu, proh)
    lp = mo.log_en_conjunto(sal.de(h, ids), dentro, mu.temp)
    with torch.no_grad():
        lb = mo.log_en_conjunto(sal.de(hb, ids), dentro, mu.temp)
    propia = lp.gather(-1, lugar[:, None])[:, 0]
    # Una sola actualización por lote: la probabilidad «de antes» es la misma de ahora y la razón vale 1. El recorte
    # queda escrito porque es parte del método y haría falta si algún día se diera más de una.
    razon = torch.exp(propia - propia.detach())
    A = torch.cat([torch.full((en.posiciones(f),), f["ventaja"], dtype=torch.float32) for f in g]).to(d)
    politica = -torch.minimum(razon * A, razon.clamp(1 - RECORTE_RAZON, 1 + RECORTE_RAZON) * A)
    kl = torch.where(dentro, lp.exp() * (lp - lb), torch.zeros_like(lp)).sum(-1)
    y = torch.tensor([t for f in g for t in [*f["y"], *([-1] if en.posiciones(f) > len(f["y"]) else [])]], device=d)
    f = o.tolist()
    medidas = {"kl": float(kl.detach().sum()), "cambiadas": int(((o != y) & (y >= 0)).sum()), "o": f}
    return (politica + KL * kl).sum(), medidas


def entrenar(m, sal, banco: dict, orden: list[str], entradas: dict, texto, corregir, sha: str, azar: bytes, mu, man, d, *, lr, maximo,
             comunes=frozenset(), pasos=PASOS, ejercicios=EJERCICIOS, respuestas=RESPUESTAS, subida=en.SUBIDA, max_fichas=MAX_FICHAS,
             aviso=print, registro=None) -> tuple[list[dict], str]:
    ps = mo.parametros(m)
    opt, cadena, diario = en.optimizador(ps, lr), en.Cadena(ps, azar, b"grpo"), []
    lista_proh = man.get("prohibidas") or []
    proh = torch.tensor(sorted(lista_proh), dtype=torch.int64, device=d)
    for paso in range(pasos):
        t0, es = time.time(), orden[paso * ejercicios:(paso + 1) * ejercicios]
        # El turno de la semilla es el número de paso y el hueco, el lugar del ejercicio en el paso.
        sem = [[ru.semilla_intento(e, sha, (paso, fo.CERO, j), {paso: azar}, a) for a in range(respuestas)] for j, e in enumerate(es)]
        ys = generar_lote(m, sal, [entradas[e] for e in es], sem, max_fichas, mu, man["fin"], lista_proh)
        t1, filas, notas, cuenta = time.time(), [], [], Counter()
        for j, (e, rs) in enumerate(zip(es, ys)):
            ns = []
            for y in rs:
                n = corregir(banco[e], texto(y["f"]))
                bien = y["x"] == "eog" and bool(y["f"]) and bool(n.robusta) and bool(n.limpia)
                ns.append(int(bien))
                cuenta[y["x"]] += 1
                cuenta["otro idioma"] += not n.limpia
                cuenta["fichas"] += len(y["f"])
            notas.append(ns)
            if 0 < sum(ns) < len(ns):
                for a, (y, s, v) in enumerate(zip(rs, sem[j], ventajas(ns))):
                    if filtro.dato_personal(texto(y["f"]), comunes):
                        cuenta["filtradas"] += 1  # no se aprende de una respuesta que pueda llevar datos de una persona
                        continue
                    filas.append({"e": e, "t": (paso, fo.CERO, j), "a": a, "x": entradas[e], "y": y["f"], "fin": y["x"] == "eog", "semilla": s,
                                  "ventaja": v})
        for g in opt.param_groups:
            g["lr"] = en.ritmo(paso, pasos, lr, subida)
        n, s, kl, cambiadas, objetivos = sum(map(en.posiciones, filas)), 0.0, 0.0, 0, []
        opt.zero_grad(set_to_none=True)
        for g in en.grupos(filas, maximo):
            l, z = perdida(m, sal, g, mu, proh, d)
            (l / n).backward()
            s, kl, cambiadas = s + float(l.detach()), kl + z["kl"], cambiadas + z["cambiadas"]
            objetivos.append(z["o"])
        datos = [es, ys, notas, objetivos]
        if filas:
            norma = float(torch.nn.utils.clip_grad_norm_(ps.values(), en.RECORTE, error_if_nonfinite=True, foreach=False))
            eslabon = cadena.paso(datos, opt)
        else:  # ningún grupo enseña nada: el modelo no cambia, pero el paso queda apuntado
            norma, cadena.valor = 0.0, hashlib.sha256(cadena.valor + fo.linea(datos).encode()).digest()
            eslabon = cadena.valor.hex()
        todas = len(es) * respuestas
        diario.append({
            "paso": paso + 1, "aciertos": sum(map(sum, notas)) / todas, "grupos_utiles": sum(0 < sum(x) < len(x) for x in notas),
            "cortadas": cuenta["largo"] / todas, "bucles": cuenta["bucle"] / todas, "otro_idioma": cuenta["otro idioma"] / todas,
            "filtradas": cuenta["filtradas"], "fichas_media": cuenta["fichas"] / todas, "posiciones": n, "perdida": s / max(1, n), "kl": kl / max(1, n),
            "cambiadas": cambiadas / max(1, n), "norma": norma, "lr": opt.param_groups[0]["lr"], "cadena": eslabon,
            "segundos_escribir": round(t1 - t0, 2), "segundos_aprender": round(time.time() - t1, 2)})
        aviso(fo.linea(diario[-1]))
        if registro:
            registro(diario)
    return diario, cadena.valor.hex()


def cargar_corrector(nombre: str):
    """«modulo:funcion» que recibe (ejercicio, texto) y devuelve algo con `robusta` y `limpia`."""
    mod, _, f = nombre.partition(":")
    return getattr(importlib.import_module(mod), f)


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    en.argumentos_comunes(p)
    p.add_argument("--banco", required=True, nargs="+")
    p.add_argument("--lista", required=True, help="JSONL con {e}: ejercicios que se pueden aprender")
    p.add_argument("--corrector", default=CORRECTOR)
    p.add_argument("--pasos", type=int, default=PASOS)
    p.add_argument("--ejercicios", type=int, default=EJERCICIOS)
    p.add_argument("--respuestas", type=int, default=RESPUESTAS)
    p.add_argument("--max-fichas", type=int, default=MAX_FICHAS)
    p.add_argument("--lr", type=float, help="si no se dice, la de su familia en modelos.py")
    a = p.parse_args()
    en.completar(a, "lr_grpo")
    azar, t0, d, sal_dir = en.leer_azar(a.azar), time.time(), "cpu" if a.cpu else "cuda", Path(a.salida)
    man, sha = leer_manifiesto(a.manifiesto)
    banco, ids = fo.leer_banco(a.banco), sorted({x["e"] for x in fo.leer_jsonl(a.lista)})
    comunes = filtro.palabras_comunes(x["enunciado"] for x in banco.values())
    malos = {e: r for e in ids if (r := filtro.motivo(banco[e], comunes))}
    if malos:
        raise SystemExit(f"{len(malos)} ejercicios de la lista no pueden entrenar; el primero: {next(iter(malos.items()))}")
    fichero = Fichero(a.base)
    pl, orden = Plantilla(man, fichero.fichas), orden_ejercicios(ids, azar, a.pasos * a.ejercicios)
    mo.fijar_todo_repetible(a.hilos if a.cpu else None)
    sal_dir.mkdir(parents=True, exist_ok=True)
    m = mo.cargar_base(a.base, a.tipo, d)
    sal, mu = mo.Salida(m), ru.Muestreo.de_manifiesto(man)
    m = mo.poner_anadido(m, a.objetivos, azar, a.r, 2 * a.r)
    t1 = time.time()
    opciones = dict(comunes=comunes, pasos=a.pasos, ejercicios=a.ejercicios, respuestas=a.respuestas, lr=a.lr, subida=a.subida, maximo=a.a_la_vez,
                    max_fichas=a.max_fichas, aviso=lambda s: print(s, flush=True), registro=lambda x: fo.guardar_jsonl(sal_dir / "pasos.jsonl", x))
    diario, cadena = entrenar(m, sal, banco, orden, {e: pl.entrada(banco[e]) for e in set(orden)}, fichero.texto, cargar_corrector(a.corrector),
                              sha, azar, mu, man, d, **opciones)
    if not any(x["posiciones"] for x in diario):
        raise SystemExit("ningún paso ha enseñado nada: todos los grupos salieron enteros bien o enteros mal")
    ajustes = {k: getattr(a, k) for k in ("objetivos", "r", "pasos", "ejercicios", "respuestas", "max_fichas", "a_la_vez", "lr", "subida", "tipo",
                                          "azar", "corrector")}
    ajustes |= {"alfa": 2 * a.r, "recorte": en.RECORTE, "recorte_razon": RECORTE_RAZON, "kl": KL, "manifiesto": sha,
                "banco": [fo.sha_fichero(x) for x in a.banco], "lista": fo.sha_fichero(a.lista), "ejercicios_lista": len(ids)}
    seg = sum(x["segundos_escribir"] + x["segundos_aprender"] for x in diario)
    res = en.guardar_resultado(sal_dir, m, man, a, {
        "metodo": "grpo", "cadena": cadena, "ajustes": ajustes, "segundos": round(time.time() - t0, 1), "segundos_carga": round(t1 - t0, 1),
        "segundos_por_paso": round(seg / max(1, len(diario)), 2)}, d)
    print(json.dumps({k: res[k] for k in ("sha256_anadido", "cadena", "segundos", "segundos_por_paso")}))


if __name__ == "__main__":
    main()
