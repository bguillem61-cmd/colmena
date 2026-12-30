"""Cuánto rinde un PC corriente (RTX 3060 de 12 GB y 64 GB de memoria) con el modelo grande: escribiendo y aprendiendo. Con los mismos programas que estudiar_qwen4.

    python3 -m abierto.pc_corriente --cuaderno cuaderno.jsonl --salida R [--trabajo /w/pc] [--minutos 5]

Qwen3.6-35B-A3B en GGUF de 4 bits ocupa 22,4 GB y no cabe en la tarjeta: 18,3 GiB son los especialistas, que se quedan en la memoria del ordenador, y lo demás, unos
2 GiB, va en la tarjeta. Deja R/pc.json con las fichas por segundo y lo que ocupa cada cosa:

(a) escribir, con 1, 4 y 8 respuestas a la vez y de dos maneras:
    «reparto»: --fit on. llama.cpp mete en la tarjeta los especialistas de cuantas capas quepan, y los demás los calcula el procesador. Es --n-cpu-moe, con el número
               elegido solo; por eso no se le puede decir a la vez cuántas capas van a la tarjeta (common/fit.cpp).
    «caché»:   -cmoe -lm none --moe-cache-mib N. Todos los especialistas en la memoria y, en la tarjeta, los más usados. Lo cuenta docs/moe-cache.md de llama.cpp, y
               https://unsloth.ai/docs/models/qwen4.md da el doble de rapidez con Qwen4. Con -lm none van en memoria fija, que es como mejor va hasta 8 a la vez.
(b) aprender, cinco minutos, con la receta de Unsloth de estudiar_qwen4: offload_layers="auto" deja en la tarjeta las capas que caben y trae las demás en cada paso.
    El programa y los ajustes son los mismos que para Qwen4; solo cambia el fichero. De qué se aprende da igual aquí: solo se mira el ritmo.
"""

from __future__ import annotations

import json
import os
import re
import shutil
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from comun.servidor import ErrorMotor, Servidor
from entrenar import formatos as fo

from . import estudiar_qwen4 as eq
from .grande import tarjeta
from .reloj import Reloj

PESOS = {"lista": "pesos-qwen36-q4.json", "repo": "unsloth/Qwen3.6-35B-A3B-GGUF", "revision": "a483e9e6cbd595906af30beda3187c2663a1118c", "gguf": "Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf",
         "ficheros": [("Qwen3.6-35B-A3B-UD-Q4_K_XL.gguf", 22360456160, "707a55a8a4397ecde44de0c499d3e68c1ad1d240d1da65826b4949d1043f4450")]}
FIJO, POR_RANURA = 3300, 170  # MiB: lo que no son especialistas (2.050), las cuentas y el controlador; y la memoria de cada respuesta de 4.096 fichas (KV 100, atención lineal 63)


class Motor(Servidor):
    """llama-server, con las opciones de cada manera. Servidor pide «-ngl all», y con eso --fit no puede repartir nada."""

    def __init__(self, *x, reparto=False, **y):
        super().__init__(*x, **y)
        self.reparto = reparto

    def orden(self) -> list[str]:
        o = super().orden()
        if self.reparto and "-ngl" in o:
            i = o.index("-ngl")
            del o[i:i + 2]
        return o


def ocupa(s: Servidor | None = None) -> dict:
    r = {"tarjeta_mib": int(x) if (x := tarjeta("memory.used").split("\n")[0].strip()).isdigit() else 0}
    if s:
        for l in open(f"/proc/{s.proceso.pid}/status"):
            if l.startswith(("VmHWM", "RssAnon", "RssFile", "RssShmem")):
                r[l.split(":")[0]] = round(int(l.split()[1]) / 1e6, 2)  # GB; RssFile son las páginas del fichero del modelo que están en memoria
    return r


def rafaga(s: Servidor, preguntas: list[list[int]], a_la_vez: int, fichas: int, rondas: int) -> dict:
    """`rondas` respuestas seguidas en cada ranura, todas del mismo largo, para que la tarjeta esté llena de principio a fin."""
    def una(p):
        return s.pedir("/completion", {"prompt": p, "n_predict": fichas, "temperature": 0.0, "ignore_eos": True, "cache_prompt": False}, espera=1800)
    t = time.monotonic()
    with ThreadPoolExecutor(a_la_vez) as g:
        rs = list(g.map(una, [preguntas[i % len(preguntas)] for i in range(a_la_vez * rondas)]))
    seg, n = time.monotonic() - t, sum(r["tokens_predicted"] for r in rs)
    return {"a_la_vez": a_la_vez, "escritas": n, "leidas": sum(r["tokens_evaluated"] for r in rs), "segundos": round(seg, 1), "fichas_por_segundo": round(n / seg, 1),
            "sin_contar_la_lectura": round(a_la_vez * sum(r["timings"]["predicted_per_second"] for r in rs) / len(rs), 1),
            "leer_por_segundo": round(sum(r["tokens_evaluated"] for r in rs) / max(1e-9, sum(r["timings"]["prompt_ms"] for r in rs) / 1000), 1)}


def escribir(a, gguf: Path) -> dict:
    """Dos arranques por manera: uno con sitio para una respuesta y otro para ocho, que deja menos tarjeta libre para especialistas."""
    r, ejercicios, mib = {}, list(fo.leer_jsonl(a.cuaderno)), int(x) if (x := tarjeta("memory.total").split("\n")[0].strip()).isdigit() else 0
    for manera in ("reparto", "caché"):
        r[manera] = {"medidas": []}
        for ranuras, cuantas in ((1, (1,)), (8, (4, 8))):
            cabe = max(0, mib - FIJO - POR_RANURA * ranuras)
            while True:
                extra = ["-fit", "on", "-lv", "4"] if manera == "reparto" else ["-fit", "off", "-cmoe", "-lm", "none", "--moe-cache-mib", str(cabe)]
                s, reloj = Motor(gguf, contexto=a.contexto, ranuras=ranuras, hilos=a.hilos, gpu=not a.cpu, extra=extra, reparto=manera == "reparto", espera=900), Reloj(f"GRANDE: escribir, {manera}", cada=a.cada)
                reloj.dice = f"cargando el modelo con sitio para {ranuras}"
                try:
                    with reloj:
                        t = time.monotonic()
                        with s:
                            r[manera] |= {f"cargar_{ranuras}": round(time.monotonic() - t, 1), f"ocupa_{ranuras}": ocupa(s), f"opciones_{ranuras}": extra, "motor": s.pedir("/props")["build_info"]}
                            if manera == "reparto":
                                r[manera][f"decidido_{ranuras}"] = [l.split(": ", 1)[-1].strip()[:200] for l in s.cola_registro(400000).splitlines() if re.search(r"fit_impl.*(?:n_part|surplus|successfully)", l)][-4:]
                            estudio = a.salida / "estudio.jsonl"
                            if not estudio.exists():
                                eq.preparar_estudio(s, a.cuaderno, estudio, ranuras)
                            preguntas = [eq.fichas_de(s, x) for x in ejercicios[:16]]
                            reloj.dice = "calentando"
                            rafaga(s, preguntas, ranuras, max(8, a.fichas // 4), 1)
                            for n in cuantas:
                                reloj.dice = f"{n} a la vez"
                                r[manera]["medidas"].append(rafaga(s, preguntas[1:], n, a.fichas, 3 if n == 1 else 2) | ocupa(s))
                                eq.di(f"escribir, {manera}, {n} a la vez: {r[manera]['medidas'][-1]['fichas_por_segundo']} fichas/s; tarjeta {r[manera]['medidas'][-1]['tarjeta_mib']} MiB")
                    break
                except ErrorMotor as e:
                    ultima = str(e).strip().splitlines()[-1][:300]
                    if manera == "caché" and cabe > 2048:  # no cabía: con menos caché
                        cabe -= 1024
                        eq.di(f"no arranca ({ultima}); se prueba con {cabe} MiB de caché")
                        continue
                    r[manera]["fallo"] = str(e)[-1500:]
                    eq.di(f"escribir, {manera}: no se ha podido ({ultima})")
                    break
            fo.guardar_json(a.salida / "escribir.json", r)
    return r


def aprender(a, python: Path, gguf: Path) -> dict:
    """La parte «estudiar» de estudiar_qwen4, sin exportar nada. Si falla, otra vez con las cuentas de GGUF de siempre y enunciados más cortos."""
    entorno = eq.para_unsloth(a) | {"OMP_NUM_THREADS": str(a.hilos)}
    for i, (largo, mas) in enumerate(((a.largo, {}), (1024, {"UNSLOTH_GGUF_LORA_INT8": "0"}))):
        d = a.trabajo / f"aprender-{i}"
        shutil.rmtree(d, ignore_errors=True)
        eq.correr(a, f"aprender-{i + 1}", [python, "-m", "abierto.estudiar_qwen4", "--parte", "estudiar", "--sin-exportar", "--estudio", a.salida / "estudio.jsonl", "--anadido", d / "anadido",
                                           "--gguf", gguf, "--minutos", a.minutos, "--vueltas", 50, "--largo", largo, "--cada", a.cada, "--espera-primero", a.espera_primero],
                  a.minutos + a.espera_primero + 10, **(entorno | mas))
        if (d / "estudio.json").exists():
            r = json.loads((d / "estudio.json").read_text())
            return {k: v for k, v in r.items() if k not in ("perdidas", "ajustes")} | {"ajustes": mas}
    return {"fallo": "Unsloth no ha podido: mira registros/aprender-*.txt"}


def todo(a) -> None:
    ini = time.monotonic()
    a.trabajo.mkdir(parents=True, exist_ok=True)
    (a.salida / "registros").mkdir(parents=True, exist_ok=True)
    g = ThreadPoolExecutor(3)
    with Reloj("GRANDE: preparación", cada=a.cada) as reloj:
        reloj.dice = "bajando pesos, motor y programas"
        pesos, motor, programas = g.submit(eq.poner_pesos, a, PESOS), g.submit(eq.poner_motor, a), g.submit(eq.poner_programas, a)
        motor.result()
        gguf, python = pesos.result(), programas.result()  # aquí sí se espera a todo: una instalación a medias estropearía las medidas
    r = {"v": 1, "modelo": PESOS["repo"], "gguf": gguf.name, "bytes": gguf.stat().st_size, "tarjeta": tarjeta("name,driver_version,memory.total,pcie.link.gen.max,pcie.link.width.max"),
         "procesador": next((l.split(":")[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")), ""), "nucleos": os.cpu_count(), "hilos": a.hilos,
         "memoria_gb": round(int(re.search(r"MemTotal: +(\d+)", Path("/proc/meminfo").read_text())[1]) / 1e6), "preparar_minutos": round((time.monotonic() - ini) / 60, 1)}
    r["escribir"] = escribir(a, gguf)
    fo.guardar_json(a.salida / "pc.json", r)
    r["aprender"] = aprender(a, python, gguf)
    r["minutos"] = round((time.monotonic() - ini) / 60, 1)
    fo.guardar_json(a.salida / "pc.json", r)
    mejor = max((m["fichas_por_segundo"] for x in r["escribir"].values() for m in x["medidas"]), default=0)
    eq.di(f"LISTO en {r['minutos']} min: escribe a {mejor} fichas/s como mucho y aprende a {r['aprender'].get('fichas_por_segundo', 0)}")


def main() -> None:
    p = eq.argumentos()
    p.description = __doc__.splitlines()[0]
    p.set_defaults(trabajo=Path("/w/pc"), minutos=5.0, red_minima=60)
    p.add_argument("--fichas", type=int, default=256, help="por respuesta al medir")
    p.add_argument("--contexto", type=int, default=4096, help="fichas de cada conversación")
    p.add_argument("--hilos", type=int, default=max(1, min(16, len(os.sched_getaffinity(0)) // 2)), help="los núcleos de verdad, no los hilos: los especialistas los calcula el procesador")
    a = p.parse_args()
    if not (a.cuaderno and a.salida):
        p.error("faltan --cuaderno o --salida")
    a.salida, a.trabajo, a.cuaderno = (Path(x).resolve() for x in (a.salida, a.trabajo, a.cuaderno))
    eq.sin_nadie(todo, a)


if __name__ == "__main__":
    main()
