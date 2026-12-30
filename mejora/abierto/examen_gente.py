"""El examen de la versión que usa la gente (REGLAS-2-anadido-3.md): Qwen3.6-35B-A3B en 4 bits, tal cual y con lo aprendido. Las mismas preguntas, el mismo motor y la misma máquina.

    python3 -m abierto.examen_gente --preguntas p.jsonl --lora red-grande-1.gguf --lora-sha SHA --salida R [--trabajo /w/gente] [--a-la-vez 32]

Contesta sin azar, con llama.cpp. Deja R/base.jsonl y R/ensenado.jsonl, y en los .json de al lado con qué ajustes. Al final mide a qué velocidad contestaría un servidor
sin tarjeta, con 12 y con 8 hilos: R/servidor.json.
"""

from __future__ import annotations

import os
import time
from pathlib import Path

from comun.servidor import Servidor
from entrenar import formatos as fo
from entrenar.plantilla import Plantilla, leer_manifiesto

from . import estudiar_qwen4 as eq
from . import pc_corriente as pc

MANIFIESTO = Path(__file__).resolve().parents[1] / "datos" / "grande" / "manifiesto.json"


def sin_tarjeta(gguf: Path, lora: Path, preguntas: list[dict], salida: Path) -> dict:
    r = {"procesador": next((l.split(":")[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")), ""), "hilos_de_la_maquina": len(os.sched_getaffinity(0)), "medidas": []}
    todos = sorted(os.sched_getaffinity(0))
    for hilos in (12, 8):
        if len(todos) < hilos:
            continue
        os.sched_setaffinity(0, todos[:hilos])  # como en un servidor alquilado: hilos, no núcleos enteros
        try:
            with Servidor(gguf, contexto=4096, ranuras=1, hilos=hilos, gpu=False, lora=lora, extra=["-fit", "off"], espera=900) as s:
                pl = Plantilla(leer_manifiesto(MANIFIESTO)[0], s.fichas)
                eq.di(f"las preguntas llegan igual que en el examen principal: {'sí' if all(pl.entrada(x) == eq.fichas_de(s, x) for x in preguntas) else 'NO'}")
                pc.rafaga(s, [eq.fichas_de(s, preguntas[0])], 1, 32, 1)
                r["medidas"].append({"hilos": hilos} | pc.rafaga(s, [eq.fichas_de(s, x) for x in preguntas[1:4]], 1, 160, 3) | pc.ocupa(s))
                eq.di(f"sin tarjeta, {hilos} hilos: {r['medidas'][-1]}")
        finally:
            os.sched_setaffinity(0, todos)
        fo.guardar_json(salida / "servidor.json", r)
    return r


def todo(a) -> None:
    ini = time.monotonic()
    a.trabajo.mkdir(parents=True, exist_ok=True)
    (a.salida / "registros").mkdir(parents=True, exist_ok=True)
    if fo.sha_fichero(a.lora) != a.lora_sha:
        raise SystemExit("lo aprendido no es lo congelado")
    (a.salida / "estudio.jsonl").touch()  # aquí no se estudia nada
    gguf = eq.poner_pesos(a, pc.PESOS)
    eq.poner_motor(a)
    base = eq.contestar(a, "base", gguf)
    ensenado = eq.contestar(a, "ensenado", gguf, a.lora, base)
    x, y = ({r["id"]: r["texto"] for r in fo.leer_jsonl(a.salida / f"{n}.jsonl")} for n in ("base", "ensenado"))
    if (iguales := sum(x[i] == y[i] for i in x)) == len(x):
        eq.di("OJO: todas las respuestas son idénticas: lo aprendido no se está usando")
    fo.guardar_json(a.salida / "resumen.json", {"v": 1, "modelo": pc.PESOS["repo"], "gguf": gguf.name, "gguf_sha256": pc.PESOS["ficheros"][0][2], "anadido_sha256": a.lora_sha, "preguntas_sha256": fo.sha_fichero(a.preguntas),
                                                "base": base, "ensenado": ensenado, "respuestas_identicas": iguales, "minutos": round((time.monotonic() - ini) / 60, 1)})
    eq.di(f"EXAMEN DE LA GENTE hecho en {(time.monotonic() - ini) / 60:.1f} min; respuestas idénticas {iguales} de {len(x)}")
    sin_tarjeta(gguf, a.lora, list(fo.leer_jsonl(a.preguntas))[:8], a.salida)
    eq.di("LISTO")


def main() -> None:
    p = eq.argumentos()
    p.description = __doc__.splitlines()[0]
    p.set_defaults(trabajo=Path("/w/gente"), extra=[])
    p.add_argument("--lora", type=Path, required=True)
    p.add_argument("--lora-sha", required=True)
    a = p.parse_args()
    a.salida, a.trabajo, a.preguntas, a.lora = (Path(x).resolve() for x in (a.salida, a.trabajo, a.preguntas, a.lora))
    eq.sin_nadie(todo, a)


if __name__ == "__main__":
    main()
