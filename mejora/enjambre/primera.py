"""Lo primero que hace la primera máquina alquilada: medir en 10 minutos lo que hasta ahora eran cuentas. Deja todo en `primera.json`.

Cada parte se guarda en cuanto termina. Si una falla, se apunta por qué y se sigue; si no da tiempo, se salta y se dice.

    python -m enjambre.primera --bolsa $DATOS/bolsa.jsonl --salida $SALIDA --minutos 12        (dentro de una máquina, con PAPEL=orden)
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import subprocess
import threading
import time
import traceback
from pathlib import Path

import numpy as np
import torch

from entrenar import formatos as fo
from entrenar import lineal, modelos
from entrenar import modelo as mo
from entrenar.intentos_gpu import generar_lote
from entrenar.plantilla import leer_manifiesto

from abierto.escribir import Peticion

from . import equipo as eq
from . import mesa as ms
from . import paquetes as pq
from .aprender import Taller


class Informe:
    def __init__(self, fichero: Path, minutos: float):
        self.f, self.ini, self.fin, self.r = fichero, time.monotonic(), time.monotonic() + 60 * minutos, {}

    def parte(self, nombre: str, necesita: float, f) -> None:
        """Ejecuta una parte si quedan `necesita` segundos."""
        t = time.monotonic()
        if self.fin - t < necesita:
            self.r[nombre] = {"saltada": f"hacían falta {necesita:.0f} s y quedaban {self.fin - t:.0f}"}
        else:
            try:
                if torch.cuda.is_available():
                    torch.cuda.empty_cache()
                    torch.cuda.reset_peak_memory_stats()
                self.r[nombre] = f() or {}
                if torch.cuda.is_available():
                    self.r[nombre]["memoria_maxima_gb"] = round(torch.cuda.max_memory_allocated() / 1e9, 2)
            except Exception as e:  # noqa: BLE001 - pase lo que pase, lo demás se mide igual
                self.r[nombre] = {"falla": f"{type(e).__name__}: {e}"[:500], "donde": traceback.format_exc()[-1500:]}
            self.r[nombre]["segundos"] = round(time.monotonic() - t, 1)
        fo.guardar_json(self.f, self.r)
        print(f"[{time.monotonic() - self.ini:5.0f} s] {nombre}: " + json.dumps({k: v for k, v in self.r[nombre].items() if k != "donde"}, ensure_ascii=False)[:600], flush=True)


def maquina(d: str) -> dict:
    r = mo.maquina(d) | {"procesadores": os.cpu_count(), "memoria_gb": round(os.sysconf("SC_PAGE_SIZE") * os.sysconf("SC_PHYS_PAGES") / 1e9, 1)}
    if d == "cuda":
        libre, toda = torch.cuda.mem_get_info()
        r |= {"tarjeta_gb": round(toda / 1e9, 2), "tarjeta_libre_gb": round(libre / 1e9, 2)}
        r["nvidia"] = subprocess.run(["nvidia-smi", "--query-gpu=name,driver_version,power.limit,clocks.max.memory,pcie.link.gen.max", "--format=csv,noheader"],
                                     capture_output=True, text=True).stdout.strip()
    try:
        r["procesador"] = next(l.split(":")[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name"))
    except (OSError, StopIteration):
        pass
    fases = Path(__file__).resolve().parents[2] / "fases.txt"  # lo que ha tardado arranque.sh en cada cosa
    if fases.exists():
        r["arranque"] = {n: int(s) for n, s in (l.split() for l in fases.read_text().splitlines())}
    return r


def velocidad(t: Taller, filas: int, segundos: float, es: list[str], respuestas: list | None = None) -> dict:
    """Fichas por segundo con el lote lleno: se descarta lo que se tarda en llenarlo."""
    esc, pet = t.esc, [Peticion(t.entradas[e], s) for i, e in enumerate(es) for s in t.semillas(0, i, e)]
    esc.tope, muestras, sigue, antes = filas, [], threading.Event(), (esc.escritas, esc.leidas)

    def mirar():
        while not sigue.wait(0.5):
            muestras.append((time.monotonic(), esc.escritas))
    h = threading.Thread(target=mirar, daemon=True)
    t0 = time.monotonic()
    h.start()
    ys = esc.escribir(pet, hasta=t0 + segundos)
    dura = time.monotonic() - t0
    sigue.set()
    acabadas = [(p, y) for p, y in zip(pet, ys) if y["x"]]
    if respuestas is not None:
        respuestas += acabadas
    m, media = [x for x in muestras if x[0] > t0 + 0.3 * dura], (esc.escritas - antes[0]) / dura
    firme = (m[-1][1] - m[0][1]) / (m[-1][0] - m[0][0]) if len(m) > 1 else media
    return {"filas_pedidas": filas, "filas": esc.tope, "fichas_por_segundo": round(firme), "con_arranque": round(media),
            "leidas": esc.leidas - antes[1], "acabadas": len(acabadas), "fichas_por_respuesta": round(np.mean([len(y["f"]) for _, y in acabadas]), 1) if acabadas else None,
            "cortadas": sum(y["x"] == "largo" for _, y in acabadas), "bucles": sum(y["x"] == "bucle" for _, y in acabadas)}


def parecidas(a: list[dict], b: list[dict]) -> dict:
    """¿En cuántas respuestas sale lo mismo, y hasta dónde llega la parte común de las demás?"""
    comun = [next((i for i, (x, y) in enumerate(zip(p["f"], q["f"])) if x != y), min(len(p["f"]), len(q["f"]))) for p, q in zip(a, b)]
    n = sum(max(len(p["f"]), 1) for p in a)
    return {"identicas": sum(p == q for p, q in zip(a, b)), "de": len(a), "fichas_hasta_separarse": round(sum(comun) / len(a), 1),
            "se_separan_cada": round(sum(comun) / max(1, sum(p != q for p, q in zip(a, b)))), "fichas": n}


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--base", default=os.environ.get("BASE"))
    p.add_argument("--manifiesto", default=os.environ.get("MANIFIESTO"))
    p.add_argument("--bolsa", required=True)
    p.add_argument("--referencia", help="lo que escribió el motor oficial (entrenar.comprobar referencia), para ver cuánto se parece esta tarjeta")
    p.add_argument("--salida", default=os.environ.get("SALIDA"))
    p.add_argument("--minutos", type=float, default=12)
    p.add_argument("--rato", type=float, default=35, help="segundos de cada prueba de velocidad")
    p.add_argument("--filas", type=int, nargs="+", default=[64, 128, 256])
    p.add_argument("--ajustes", default='{"segundos": 30, "minutos": 3.5, "lr": 1e-4, "subida": 2, "repasar": 0}', help="de la carrera corta, en JSON")
    p.add_argument("--max-fichas", type=int, default=1024)
    p.add_argument("--lote", type=int, default=12)
    p.add_argument("--corrector", default="comun.correctores:corregir")
    p.add_argument("--tipo", default="bf16")
    p.add_argument("--cpu", action="store_true")
    a = p.parse_args()
    sal, d = Path(a.salida), "cpu" if a.cpu else "cuda"
    inf = Informe(sal / "primera.json", a.minutos)
    inf.parte("maquina", 0, lambda: maquina(d))
    (man, sha), banco, cfg = leer_manifiesto(a.manifiesto), fo.leer_banco(a.bolsa), mo.leer_config(a.base)
    aj = ms.AJUSTES | {"max_fichas": a.max_fichas} | json.loads(a.ajustes)
    conf = {"ajustes": aj, "azar": "5a" * 32, "formas": {n: list(f) for n, f in modelos.tensores_peft(cfg, aj["objetivos"], aj["r"]).items()}}
    es, cosas, escritas = sorted(banco, key=lambda e: hashlib.sha256(b"primera|" + e.encode()).digest()), {}, []

    def cargar():
        cosas["t"] = t = Taller(a.base, conf, man, sha, banco, tipo=a.tipo, aparato=d, corrector=a.corrector, acelerar=False)
        bytes_fila, por_ficha = t.esc.fila
        return {"megas_por_respuesta": round(bytes_fila / 1e6, 1), "kb_por_ficha": round(por_ficha / 1e3, 1), "caben_a_la_vez": t.esc.caben(200 + a.max_fichas),
                "rapido": t.esc.rapido}
    inf.parte("cargar", 0, cargar)
    if "t" not in cosas:
        raise SystemExit("sin modelo no hay nada que medir")
    t = cosas["t"]
    todas = lambda n, m: [Peticion(t.entradas[e], s, tope=m) for i, e in enumerate(es[:n]) for s in t.semillas(0, i, e)]

    def igual():
        corta = min(96, a.max_fichas)
        cosas["una"] = t.esc.escribir(todas(6, corta))
        lote = generar_lote(t.m, t.sal, [t.entradas[e] for e in es[:6]], [t.semillas(0, i, e) for i, e in enumerate(es[:6])], corta, t.mu, man["fin"], t.prohibidas)
        cosas["otra_vez"] = t.esc.escribir(todas(6, corta))
        return {"escritor_y_por_lotes": parecidas(cosas["una"], [y for g in lote for y in g]), "dos_veces": parecidas(cosas["una"], cosas["otra_vez"])}
    inf.parte("escribe_lo_mismo", 40, igual)
    medio = a.filas[len(a.filas) // 2]
    inf.parte(f"escribir_{medio}_normal", a.rato + 20, lambda: velocidad(t, medio, a.rato, es[:medio]))

    def a_ochos():
        lineal.acelerar(t.esc)
        return {"con_lo_de_antes": parecidas(cosas["una"], t.esc.escribir(todas(6, min(96, a.max_fichas))))}
    inf.parte("acelerar", 20, a_ochos)
    for f in a.filas:
        inf.parte(f"escribir_{f}", a.rato + 20, lambda f=f: velocidad(t, f, a.rato, es[:f], escritas))
    t.esc.tope = 256

    def aprender():
        t.afinar(print)
        filas = [{"e": es[0], "t": (0, fo.CERO, i), "a": i % 8, "x": q.entrada, "y": y["f"], "fin": y["x"] == "eog", "semilla": q.semilla, "ventaja": 1.0 - 2 * (i % 2)}
                 for i, (q, y) in enumerate(escritas[:96]) if y["f"]]
        n, r, modo = sum(len(f["x"]) + len(f["y"]) for f in filas), {"respuestas": len(filas)}, (t.sin_ahorro, t.a_la_vez)
        for nombre, sin, vez, cada in (("elegido", *modo, 4), ("elegido_kl_en_todas", *modo, 1), ("ahorrando_memoria", 0, 4096, 4)):
            t.sin_ahorro, t.a_la_vez, t.a["kl_cada"] = sin, vez, cada
            t0 = time.monotonic()
            g, z = t.gradiente(filas)
            r[nombre] = {"a_la_vez": t.a_la_vez, "sin_volver_a_calcular_hasta": t.sin_ahorro, "fichas_por_segundo": round(n / (time.monotonic() - t0)), "norma": float(np.linalg.norm(g)),
                         "cambiadas": round(z["cambiadas"], 5)}
            cosas.setdefault("g", {})[nombre] = g
        t.sin_ahorro, t.a_la_vez, t.a["kl_cada"] = *modo, aj["kl_cada"]
        u, v = cosas["g"]["elegido"], cosas["g"]["ahorrando_memoria"]
        r["coseno_entre_modos"] = float(u @ v / np.linalg.norm(u) / np.linalg.norm(v))
        b = pq.empaquetar(u, 8)
        r["coseno_con_8_bits"], r["megas"] = float(u @ pq.desempaquetar(b, len(u), 8) / np.linalg.norm(u) / np.linalg.norm(pq.desempaquetar(b, len(u), 8))), round(len(b) / 1e6, 1)
        return r
    inf.parte("aprender", 60, aprender)

    def carrera():
        e = sal / "mesa"
        fo.guardar_jsonl(sal / "lista.jsonl", [{"e": x} for x in es])
        ms.crear(e, cfg, a.manifiesto, [a.bolsa], sal / "lista.jsonl", conf["azar"], **{k: v for k, v in aj.items() if k in ms.AJUSTES})
        inv = "primera-" + os.urandom(8).hex()
        m = ms.Mesa(e, inv)
        w = ms.servidor(m, 0)
        threading.Thread(target=w.serve_forever, daemon=True).start()
        q = eq.Equipo(eq.Linea(f"http://127.0.0.1:{w.server_port}", "primera", inv, 30), m.conf, t, a.lote, 96, lambda x: print("   ", x, flush=True))
        r = q.trabajar()
        w.shutdown()
        cosas["fin"] = m.pub
        ds = list(fo.leer_jsonl(e / "diario.jsonl"))
        ap = [json.loads(f.read_text()) for f in sorted((e / "respuestas").glob("*.json"))]
        seg = lambda k: max(0.01, sum(x[k] for x in ap))
        return r | {"pasos": len(ds), "aciertos": [x["aciertos"] for x in ds], "cortadas": [x["cortadas"] for x in ds], "normas": [round(x["norma"], 4) for x in ds],
                    "mesa_segundos_por_paso": [x["mesa"] for x in ds], "ejercicios_por_minuto": round(sum(x["ejercicios"] for x in ds) / sum(x["segundos"] for x in ds) * 60, 1),
                    "fichas_por_segundo_escribiendo": round(sum(x["escritas"] for x in ap) / seg("seg_escribir")),
                    "fichas_por_segundo_aprendiendo": round(sum(x["leidas"] for x in ap) / seg("seg_aprender")),
                    "parte_del_tiempo_aprendiendo": round(seg("seg_aprender") / (seg("seg_aprender") + seg("seg_escribir")), 3)}
    inf.parte("carrera_corta", 60 * aj["minutos"] + 30, carrera)

    def mueve():
        x = cosas["fin"]
        t.poner(x)
        plano, nada = x - pq.plano_inicial(t.formas, bytes.fromhex(conf["azar"])), []
        for e in es[:24]:
            ids = torch.tensor([t.entradas[e][:400]], device=d)
            with torch.no_grad():
                con = torch.log_softmax(t.sal(mo.oculto(t.m, ids, use_cache=False).last_hidden_state[0, -32:]).double(), -1)
                with t.m.disable_adapter():
                    sin = torch.log_softmax(t.sal(mo.oculto(t.m, ids, use_cache=False).last_hidden_state[0, -32:]).double(), -1)
            nada.append(float((con.exp() * (con - sin)).sum(-1).mean()))
        return {"cambio_maximo": float(np.abs(plano).max()), "cambio_norma": float(np.linalg.norm(plano)), "kl_con_el_original": float(np.mean(nada)), "huella": pq.huella(x)}
    inf.parte("el_anadido_mueve_la_salida", 15, mueve)

    def como_el_motor():
        from entrenar import comprobar as cb
        dist = []
        for f in fo.leer_jsonl(a.referencia):
            with torch.no_grad(), t.m.disable_adapter():
                h = mo.oculto(t.m, torch.tensor([f["x"] + f["y"]], device=d), use_cache=False).last_hidden_state[0]
                dist.append(cb.distancia(t.sal(h[len(f["x"]) - 1:len(f["x"]) - 1 + len(f["pasos"])]), f["pasos"]))
        k = cb.resumir_distancias(dist)
        return k | {"vale": k["kl"] <= cb.KL_MAXIMA}
    if a.referencia:
        inf.parte("como_el_motor_oficial", 15, como_el_motor)
    fallos = [n for n, x in inf.r.items() if "falla" in x or "saltada" in x]
    print("PRIMERA MÁQUINA:", "todo medido" if not fallos else f"sin medir: {fallos}", flush=True)


if __name__ == "__main__":
    main()
