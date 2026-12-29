"""Examina un modelo con el motor oficial y guarda una línea por pregunta.

  flock /tmp/modelo.lock python -m examen_base.correr --modelo gemma.gguf --nombre gemma-4-e2b --tamano muestra --salida r/gemma.jsonl
  … --parte 3/20        un trozo de 20 (para repartir entre ordenadores)
  … --gpu --ranuras 16  en una GPU, con varias preguntas a la vez
  … --segundos 100      para al pasar ese tiempo y sigue la próxima vez donde lo dejó (máquinas compartidas)
"""

from __future__ import annotations

import argparse
import json
import os
import platform
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from comun.aleatorio import semilla
from comun.correctores import corregir, limpia
from comun.ficheros import guardar_json, leer_json, linea_json, sha256_fichero, sha256_texto
from comun.red import carpeta_datos
from comun.servidor import VERSION_MOTOR, Servidor

from . import datos
from .instrucciones import cumple

VERSION_EXAMEN = "base-es/1"


def procesador() -> str:
    try:
        return next(l.split(":", 1)[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name"))
    except (OSError, StopIteration):
        return platform.processor() or platform.machine()


def resumen_modelo(ruta) -> str:
    """sha256 de un fichero grande, recordado mientras no cambie: calcularlo cada vez costaría más que varias preguntas."""
    ruta = Path(ruta).resolve()
    e, caja = ruta.stat(), carpeta_datos() / "resumenes.json"
    clave = f"{ruta}|{e.st_size}|{e.st_mtime_ns}"
    d = leer_json(caja) if caja.exists() else {}
    if clave not in d:
        d[clave] = sha256_fichero(ruta)
        guardar_json(caja, d)
    return d[clave]


def nota(q: dict, texto: str) -> tuple[bool, bool]:
    """(estricta, robusta)"""
    if q["corrector"] == "instrucciones/1":
        e, _ = cumple(q["parametros"], texto)
        return e, e
    n = corregir({"corrector": q["corrector"], "parametros": q["parametros"]}, texto)
    return n.estricta, n.robusta


def main(args=None) -> int:
    p = argparse.ArgumentParser(prog="python -m examen_base.correr")
    p.add_argument("--modelo", required=True)
    p.add_argument("--nombre", required=True)
    p.add_argument("--salida", required=True)
    p.add_argument("--tamano", default="rapido", help="muestra, rapido o JSON con el número de preguntas por bloque")
    p.add_argument("--bloques", nargs="*", help="solo estos bloques")
    p.add_argument("--parte", default="1/1", help="k/n: hace el trozo k de n")
    p.add_argument("--hilos", type=int, default=os.cpu_count() or 4)
    p.add_argument("--ranuras", type=int, default=1)
    p.add_argument("--gpu", action="store_true")
    p.add_argument("--lora")
    p.add_argument("--vector")
    p.add_argument("--segundos", type=float, default=0)
    p.add_argument("--guardar-textos", action="store_true", help="guarda también las respuestas (no las subas al repositorio)")
    a = p.parse_args(args)
    tam = {"muestra": datos.MUESTRA, "rapido": datos.RAPIDO}.get(a.tamano) or json.loads(a.tamano)
    if a.bloques:
        tam = {b: tam[b] for b in a.bloques}
    k, n = map(int, a.parte.split("/"))
    if not 1 <= k <= n:
        p.error("--parte debe ser k/n con 1 <= k <= n")
    qs = datos.preguntas(tam)
    examen = sha256_texto("\n".join(linea_json(q) for q in qs))
    # El orden no depende del modelo: todos hacen las mismas preguntas en el mismo orden.
    qs = sorted(qs, key=lambda q: semilla("orden", q["id"]))[k - 1::n]
    salida = Path(a.salida)
    salida.parent.mkdir(parents=True, exist_ok=True)
    hechas = {}
    if salida.exists():
        ls = [json.loads(l) for l in salida.read_text("utf-8").splitlines()]
        if ls and ls[0].get("examen_sha256") == examen and ls[0].get("nombre") == a.nombre:
            hechas = {l["id"]: l for l in ls[1:] if "id" in l}
    cab = {"cabecera": 1, "version": VERSION_EXAMEN, "nombre": a.nombre, "modelo_sha256": resumen_modelo(a.modelo), "motor": VERSION_MOTOR,
           "examen_sha256": examen, "tamano": tam, "parte": a.parte, "hilos": a.hilos, "ranuras": a.ranuras, "gpu": a.gpu,
           "adaptador_sha256": sha256_fichero(a.lora or a.vector) if a.lora or a.vector else "", "procesador": procesador(),
           "temperatura": 0, "pensar": "off", "carga_al_empezar": round(os.getloadavg()[0], 1), "fecha_unix": int(time.time())}
    t0 = time.monotonic()
    with Servidor(a.modelo, hilos=a.hilos, ranuras=a.ranuras, gpu=a.gpu, lora=a.lora, vector=a.vector) as s, open(salida, "w", encoding="utf-8") as f:
        cab["segundos_carga"] = round(time.monotonic() - t0, 1)
        f.write(linea_json(cab) + "\n")
        for h in hechas.values():
            f.write(linea_json(h) + "\n")
        s.chat("1+1=", max_fichas=1)  # calentar: la primera petición es más lenta y no debe contar

        def una(q):
            c0, t = s.segundos_cpu(), time.monotonic()
            r = s.chat(q["texto"], max_fichas=q["max_fichas"], gramatica=q.get("gramatica"))
            est, rob = nota(q, r["texto"])
            fila = {"id": q["id"], "bloque": q["bloque"], "bien": rob, "estricta": est, "fin": r["fin"], "entrada": r["fichas_entrada"],
                    "salida": r["fichas_salida"], "ms_entrada": round(r["ms_entrada"]), "ms_salida": round(r["ms_salida"]),
                    "segundos": round(time.monotonic() - t, 2), "cpu": round(s.segundos_cpu() - c0, 2) if a.ranuras == 1 else None,
                    "limpia": limpia(r["texto"], 20000), "resumen": sha256_texto(r["texto"])[:16]}
            if a.guardar_textos:
                fila["texto"] = r["texto"]
            return fila
        pend = [q for q in qs if q["id"] not in hechas]
        en_hora = lambda q: una(q) if not a.segundos or time.monotonic() - t0 < a.segundos else None
        n = len(hechas)
        with ThreadPoolExecutor(a.ranuras) as ex:
            for fila in ex.map(en_hora, pend):
                if fila is None:
                    continue
                n += 1
                f.write(linea_json(fila) + "\n")
                f.flush()
                if n % 10 == 0 or n == len(qs):
                    print(f"{a.nombre}: {n}/{len(qs)}", flush=True)
        f.write(linea_json({"pie": 1, "segundos": round(time.monotonic() - t0, 1), "memoria_maxima": s.memoria_maxima(),
                            "cpu_total": round(s.segundos_cpu(), 1), "carga_al_acabar": round(os.getloadavg()[0], 1)}) + "\n")
    print(f"{a.nombre}: {n} de {len(qs)} preguntas hechas")
    return 0


if __name__ == "__main__":
    sys.exit(main())
