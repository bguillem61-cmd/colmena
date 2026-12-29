"""Prueba los ejercicios y los correctores con el modelo de verdad: guarda cada respuesta entera junto a su nota.

Sirve para dos cosas: leer respuestas reales y ver si el corrector se equivoca, y saber qué familias son demasiado
fáciles o demasiado difíciles. No produce datos de entrenamiento: usa otra etiqueta de azar que el banco.

  python -m banco.probar --modelo M.gguf --por-nivel 1 --parte 1/8 --salida r/prueba-1.jsonl [--todas]
  python -m banco.probar --resumen r/prueba-*.jsonl
"""

from __future__ import annotations

import argparse
import json
import sys
import time
from collections import defaultdict
from pathlib import Path

from comun.aleatorio import semilla
from comun.correctores import corregir
from comun.ficheros import linea_json, sha256_fichero

from .construir import fabricar
from .familias import FAMILIAS
from .frases import Frases
from .loteria import resultado


def resumen(rutas) -> str:
    por: dict[tuple, list] = defaultdict(list)
    for r in rutas:
        for l in Path(r).read_text("utf-8").splitlines():
            d = json.loads(l)
            por[d["familia"]].append(d)
    ls = ["| Familia | Nivel 1 | Nivel 2 | Nivel 3 | Exactas | Cortadas | Fichas por respuesta |", "|---|---|---|---|---|---|---|"]
    for f, ds in sorted(por.items()):
        n = lambda k: (lambda x: f"{sum(d['robusta'] for d in x)}/{len(x)}" if x else "")([d for d in ds if d["nivel"] == k])
        ls.append(f"| {f} | {n(1)} | {n(2)} | {n(3)} | {sum(d['estricta'] for d in ds)}/{len(ds)} | {sum(d['fin'] != 'stop' for d in ds)} | "
                  f"{sum(d['salida'] for d in ds) / len(ds):.0f} |")
    t = [d for ds in por.values() for d in ds]
    ls += ["", f"Total: {sum(d['robusta'] for d in t)} acertadas de {len(t)}; {sum(not d['limpia'] for d in t)} con otro idioma o demasiado largas."]
    return "\n".join(ls)


def main(args=None) -> int:
    p = argparse.ArgumentParser(prog="python -m banco.probar")
    p.add_argument("--resumen", nargs="+")
    p.add_argument("--modelo")
    p.add_argument("--por-nivel", type=int, default=1)
    p.add_argument("--parte", default="1/1")
    p.add_argument("--hilos", type=int, default=4)
    p.add_argument("--ranuras", type=int, default=1)
    p.add_argument("--gpu", action="store_true")
    p.add_argument("--max-fichas", type=int, default=400)
    p.add_argument("--segundos", type=float, default=0, help="para al pasar este tiempo; lo ya respondido no se repite la próxima vez")
    p.add_argument("--todas", action="store_true", help="también las familias reservadas para el examen")
    p.add_argument("--salida")
    a = p.parse_args(args)
    if a.resumen:
        print(resumen(a.resumen))
        return 0
    if not a.modelo or not a.salida:
        p.error("hacen falta --modelo y --salida")
    from concurrent.futures import ThreadPoolExecutor

    from comun.servidor import Servidor
    fr, r = Frases(), resultado()
    k, n = map(int, a.parte.split("/"))
    ts = [(f, nv, i) for i in range(a.por_nivel) for f, x in sorted(FAMILIAS.items()) if (a.todas or r.get(f) == "entrenar") and (not x.frase or x.frase in fr)
          for nv in x.niveles]
    ts = sorted(ts, key=lambda t: semilla("orden de prueba", *map(str, t)))[k - 1::n]  # mezcladas: si se para antes, hay de todo
    sha, sal = sha256_fichero(a.modelo), Path(a.salida)
    sal.parent.mkdir(parents=True, exist_ok=True)
    hechas = {(d["familia"], d["nivel"], d["i"]) for d in map(json.loads, sal.read_text("utf-8").splitlines())} if sal.exists() else set()
    ts = [t for t in ts if t not in hechas]
    with Servidor(a.modelo, hilos=a.hilos, ranuras=a.ranuras, gpu=a.gpu) as s, open(sal, "a", encoding="utf-8") as g, ThreadPoolExecutor(a.ranuras) as ex:
        t0 = time.monotonic()

        def una(t):
            if a.segundos and time.monotonic() - t0 > a.segundos:
                return None
            f, nv, i = t
            e = fabricar(f, "prueba", i, fr, nv)
            x = s.chat(e["enunciado"], max_fichas=a.max_fichas)
            c = corregir(e, x["texto"])
            return {"familia": f, "nivel": nv, "i": i, "estricta": c.estricta, "robusta": c.robusta, "limpia": c.limpia, "fin": x["fin"],
                    "salida": x["fichas_salida"], "enunciado": e["enunciado"], "parametros": e["parametros"], "texto": x["texto"], "modelo": sha}
        for d in ex.map(una, ts):
            if d is None:
                continue
            g.write(linea_json(d) + "\n")
            g.flush()
            print(("bien " if d["robusta"] else "MAL  ") + f"{d['familia']} nivel {d['nivel']}", flush=True)
    print(resumen([a.salida]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
