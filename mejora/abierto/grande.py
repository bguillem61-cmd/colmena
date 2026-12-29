"""Contesta el examen con un modelo abierto mayor, de tipo mezcla y sin entrenar: el rival honrado.

Se ejecuta dentro de la imagen oficial del motor, en la máquina de la tarjeta. Una sola orden baja el modelo, comprueba su sha256,
arranca llama-server, contesta con la plantilla propia del modelo sin pensar y a temperatura 0, y guarda lo mismo que `examen`.
Si se corta, la misma orden sigue por donde iba. Solo biblioteca estándar.

    imagen: ghcr.io/ggml-org/llama.cpp@sha256:fd6b85f07d65e4b370d543d4ff30417a53bb414f09362eded622a71ab3ba06d5   (full-cuda-v1.2.0, b13368)
    LLAMA_DIR=/app python3 -m abierto.grande gemma-4-26b-a4b --preguntas examen-1.preguntas.jsonl --salida r/gemma26

Contesta tantas preguntas a la vez como quepan en la tarjeta; si aun así no arranca, prueba con menos.
"""

from __future__ import annotations

import argparse
import os
import subprocess
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from comun.servidor import VERSION_MOTOR, ErrorMotor, Servidor
from examen_base import preparar

from .hoja import Hoja, cabecera, leer_preguntas
from .reloj import Reloj

# Tamaño, sha256 y licencia leídos en los manifiestos de Docker Hub el 29-12-2026; las fichas oficiales de los dos dicen Apache-2.0.
# `hueco`: GB que ocupa cada pregunta en marcha, calculados con la cabecera del fichero para conversaciones de unas 2.000 fichas.
MODELOS = {
    "gemma-4-26b-a4b": {"archivo": "gemma-4-26B-A4B-it-qat-UD-Q4_K_XL.gguf", "bytes": 14249047104, "licencia": "Apache-2.0", "docker": "ai/gemma4", "hueco": 0.36,
                        "sha256": "a7c5bc715f5ff8e99a3e8901ce7d2b42b402c669bf24f7c5250747633d0f5891", "origen": "google/gemma-4-26B-A4B-it-qat"},
    "qwen3.5-35b-a3b": {"archivo": "Qwen3.5-35B-A3B-Q4_K_M.gguf", "bytes": 22016023168, "licencia": "Apache-2.0", "docker": "ai/qwen3.5", "hueco": 0.12,
                        "sha256": "3b46d1066bc91cc2d613e3bc22ce691dd77e6f0d33c9060690d24ce6de494375", "origen": "Qwen/Qwen3.5-35B-A3B"},
}


def tarjeta(campos="name,memory.used,memory.total") -> str:
    try:
        return subprocess.run(["nvidia-smi", f"--query-gpu={campos}", "--format=csv,noheader,nounits"], capture_output=True, text=True).stdout.strip()
    except OSError:
        return ""


def caben(m: dict | None) -> int:
    """Preguntas a la vez, dejando 2 GB para las cuentas del motor."""
    gb = tarjeta("memory.total").split("\n")[0]
    return max(4, min(48, int((float(gb) * 1048576 / 1e9 - m["bytes"] / 1e9 - 2) / m["hueco"]))) if m and gb else 4


def contexto(preguntas: list[dict], tope: int) -> int:
    """Fichas de la conversación más larga posible, contando por lo alto: una ficha por letra y media."""
    n = max(len(x["ej"]["enunciado"]) * 2 // 3 + (x.get("max") or tope) for x in preguntas) + 64
    return -(-n // 256) * 256


def arrancar(fichero: Path, a_la_vez: int, largo: int, gpu: bool, hilos: int) -> tuple[Servidor, int]:
    """El motor con tantas preguntas a la vez como admita la memoria."""
    while True:
        s = Servidor(fichero, contexto=largo, ranuras=a_la_vez, gpu=gpu, hilos=hilos)
        try:
            return s.__enter__(), a_la_vez
        except ErrorMotor as e:
            if a_la_vez <= 4:
                raise
            print(f"con {a_la_vez} a la vez no arranca ({str(e).strip().splitlines()[-1][:200]}); pruebo con {a_la_vez * 2 // 3}", flush=True)
            a_la_vez = a_la_vez * 2 // 3


def contestar(s: Servidor, x: dict, tope: int) -> dict:
    ej, letras = x["ej"], x.get("letras")
    for intento in range(3):
        try:
            r = s.chat(ej["enunciado"], sistema=ej.get("sistema"), max_fichas=1 if letras else x.get("max") or tope, gramatica=f"root ::= [{letras}]" if letras else None)
            return r | {"fin": "largo" if r["fin"] == "length" and not letras else "eog"}
        except ErrorMotor as e:
            if intento == 2 or s.proceso and s.proceso.poll() is not None:  # si el motor ha muerto, insistir no sirve
                raise
            print(f"{x['q']}: {str(e)[:200]}; lo repito", flush=True)
            time.sleep(1 + intento)


def main(argv=None) -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("modelo", help=f"{', '.join(MODELOS)}, o la ruta de un .gguf")
    p.add_argument("--preguntas", nargs="+", type=Path, required=True)
    p.add_argument("--salida", type=Path, required=True)
    p.add_argument("--carpeta", type=Path, default=Path("/tmp/modelos"), help="dónde se guarda el modelo")
    p.add_argument("--a-la-vez", type=int, default=0, help="0 = las que quepan")
    p.add_argument("--max-fichas", type=int, default=1024, help="para las preguntas que no traen el suyo")
    p.add_argument("--hilos", type=int, default=min(8, os.cpu_count() or 4))
    p.add_argument("--cpu", action="store_true", help="solo para pruebas")
    a = p.parse_args(argv)
    m, preg = MODELOS.get(a.modelo), leer_preguntas(a.preguntas)
    reloj = Reloj(f"examen {Path(a.modelo).stem}")
    hoja = Hoja(a.salida, preg, cabecera(a.preguntas, modelo=m["sha256"] if m else Path(a.modelo).name, motor=VERSION_MOTOR, max_fichas=a.max_fichas, azar=0), reloj)
    faltan = [q for q, _ in hoja.pendientes()]
    if not faltan:
        return
    t0 = time.monotonic()
    if m:
        preparar.MODELOS[a.modelo] = m
        print(f"bajando {m['archivo']} ({m['bytes'] / 1e9:.1f} GB, {m['licencia']})", flush=True)
    fichero = preparar.modelo(a.modelo, a.carpeta) if m else Path(a.modelo)
    t1 = time.monotonic()
    s, n = arrancar(fichero, a.a_la_vez or caben(m), contexto([preg[q] for q in faltan], a.max_fichas), not a.cpu, a.hilos)
    try:
        print(f"modelo listo en {t1 - t0:.0f} s y motor en marcha en {time.monotonic() - t1:.0f} s, {n} preguntas a la vez; tarjeta: {tarjeta()}", flush=True)
        una = contestar(s, preg[faltan[0]], a.max_fichas)  # sola, para saber cuánto tarda con la tarjeta libre
        if una["pensado"]:
            raise SystemExit("el modelo piensa en voz alta: la plantilla no es la de contestar sin pensar")
        sola = una["fichas_salida"] / max(1e-3, una["ms_salida"] / 1000)
        uno_cada_vez = threading.Lock()

        def hacer(q):
            r = contestar(s, preg[q], a.max_fichas)
            with uno_cada_vez:
                hoja.apuntar(q, 0, r["texto"], r["fin"], r["fichas_salida"], r["fichas_entrada"], ms=round(r["ms_entrada"] + r["ms_salida"]), pensado=len(r["pensado"]))
        with reloj, ThreadPoolExecutor(n) as grupo:
            for f in [grupo.submit(hacer, q) for q in sorted(faltan, key=lambda q: -(preg[q].get("max") or a.max_fichas))]:
                f.result()
        hoja.cerrar(modelo=a.modelo, a_la_vez=n, fichas_por_segundo_sola=round(sola, 1), tarjeta=tarjeta(), motor=VERSION_MOTOR)
        print(reloj.linea() + f"; una sola pregunta, {sola:.0f} fichas/s", flush=True)
    finally:
        hoja.guardar()
        s.__exit__(None, None, None)


if __name__ == "__main__":
    main()
