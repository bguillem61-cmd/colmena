"""¿Sirve el parecido mínimo para distinguir a quien copia? Compara entre sí los aportes de una carrera, sin tarjeta.

    python -m enjambre.entre_aportes CARRERA [--limite 0.7] [--salida entre.json]

Un aporte rehecho por otro equipo tiene que parecerse al menos `limite`. Eso solo vale si dos aportes de ejercicios distintos se parecen bastante menos: si no,
bastaría con entregar lo de otro, o lo de la vuelta anterior. Aquí se mide con todos los pares: del mismo momento y de equipos distintos, que son los más
parecidos, y de cualquier otro par. Al lado, lo que salió en los repasos de verdad. Necesita los gradientes: la mesa los guarda con --guardar si.
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path

import numpy as np

from entrenar import formatos as fo

from . import paquetes as pq


def resumen(xs) -> dict:
    xs = sorted(xs)
    c = lambda q: round(float(np.quantile(xs, q)), 4)
    return {"cuantos": len(xs), "minimo": c(0), "mediana": c(0.5), "p95": c(0.95), "maximo": c(1)} if xs else {"cuantos": 0}


def comparar(e: Path, limite: float, cerca=2) -> dict:
    conf = json.loads((e / "mesa.json").read_text(encoding="utf-8"))
    n, bits, cabs, gs = sum(a * b for a, b in conf["formas"].values()), conf["ajustes"]["bits_subida"], [], []
    for f in sorted((e / "aportes").glob("*.sobre")):
        cab, carga = pq.abrir_sobre(f.read_bytes())
        if carga:
            g = pq.desempaquetar(carga, n, bits).astype(np.float32)
            cabs.append((f.name, cab["equipo"], cab["paso"]))
            gs.append(g / max(1e-30, float(np.linalg.norm(g))))
    c = np.zeros((len(gs), len(gs)))
    for i, g in enumerate(gs):  # fila a fila: juntarlos en una matriz pediría el doble de memoria
        for j in range(i):
            c[i, j] = float(np.dot(g, gs[j]))
    pares = [(c[i, j], cabs[i], cabs[j]) for i in range(len(gs)) for j in range(i)]
    vecinos = [x for x in pares if x[1][1] != x[2][1] and abs(x[1][2] - x[2][2]) <= cerca]
    propios = [x for x in pares if x[1][1] == x[2][1] and abs(x[1][2] - x[2][2]) <= cerca]
    malos = [x for x in pares if x[0] >= limite]
    repasos = [r for r in fo.leer_jsonl(e / "repasos.jsonl")] if (e / "repasos.jsonl").exists() else []
    return {"carrera": conf["nombre"], "aportes": len(gs), "limite": limite, "de_equipos_distintos_a_la_vez": resumen([x[0] for x in vecinos]), "del_mismo_equipo_seguidos": resumen([x[0] for x in propios]),
            "todos_los_pares": resumen([x[0] for x in pares]), "pasan_del_limite": [[round(x[0], 4), x[1][0], x[2][0]] for x in malos],
            "repasos_buenos": resumen([r["coseno"] for r in repasos if r["bien"]]), "repasos_malos": [{k: r[k] for k in ("de", "por", "coseno", "cambiadas", "notas_iguales")} for r in repasos if not r["bien"]],
            "sirve": bool(pares) and not malos}


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("carrera", type=Path)
    p.add_argument("--limite", type=float, default=0.7)
    p.add_argument("--salida", type=Path)
    a = p.parse_args()
    r = comparar(a.carrera, a.limite)
    if a.salida:
        fo.guardar_json(a.salida, r)
    print("ENTRE " + json.dumps(r, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()
