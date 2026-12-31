"""Prepara la carpeta que lee `abierto.decidir` con lo recogido de todas las máquinas. Solo biblioteca estándar.

    python -m enjambre.juntar RESULTADOS CARPETA

RESULTADOS tiene una carpeta por máquina, como las deja la recogida. En CARPETA deja respuestas/K-VERSION/ y hechos.json, y dice qué falta de lo que
pide el plan. Los exámenes con sus soluciones (examen-K.jsonl y publicas.jsonl) los pone quien los ha fabricado.

Si una versión está en dos máquinas, vale la que tenga más respuestas; con las mismas, la primera por orden de nombre. Se dice siempre.
"""

from __future__ import annotations

import argparse
import json
import re
import shutil
from pathlib import Path

from . import plan
from .hechos import leer

SENCILLEZ = {"cuaderno": 1, "aprender": 2}  # el cuaderno es un texto; el añadido hay que convertirlo y cargarlo en el motor


def esperadas(versiones: str) -> set[str]:
    r = set()
    for x in versiones.split():
        k, v = plan.version(x)
        r |= {f"{k}-{v['version']}{c}" for c in ([] if v.get("solo_copias") else [""]) + [f"-{c}" for c in v.get("copias", [])]}
        if v.get("publicas"):
            r.add("publicas-base" if v["version"] == "base" else f"publicas-{v['version']}-{k}")
    return r


def respuestas(resultados: Path, carpeta: Path) -> dict[str, Path]:
    """{versión: carpeta de la máquina que la ha contestado}, ya copiadas."""
    hay: dict[str, list[tuple[int, Path]]] = {}
    for d in sorted(resultados.glob("**/respuestas/*")):
        if d.is_dir() and re.fullmatch(r"\d-.+|publicas-.+", d.name) and (d / "respuestas.jsonl").exists():
            hay.setdefault(d.name, []).append((sum(len(leer(d / f"{n}.jsonl")) for n in ("respuestas", "votos")), d))
    r = {}
    for n, xs in sorted(hay.items()):
        r[n] = max(xs, key=lambda x: x[0])[1]
        if len(xs) > 1:
            print(f"{n} está {len(xs)} veces, con {', '.join(str(k) for k, _ in xs)} respuestas: vale la de {r[n].relative_to(resultados).parts[0]}")
        shutil.rmtree(carpeta / "respuestas" / n, ignore_errors=True)
        shutil.copytree(r[n], carpeta / "respuestas" / n, ignore=shutil.ignore_patterns("lote-*"))
    return r


def gasto(d: Path) -> tuple[int, int, float]:
    """(respuestas, fichas escritas, segundos) de un examen, sumando los ratos si se cortó."""
    xs = [json.loads(f.read_text(encoding="utf-8")) for f in d.glob("resumen-*.json")]
    return tuple(sum(x[c] for x in xs) for c in ("respuestas", "fichas", "segundos"))


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("resultados", type=Path)
    p.add_argument("carpeta", type=Path)
    a = p.parse_args()
    hay, h = respuestas(a.resultados, a.carpeta), {}
    todas = [gasto(d) for n, d in hay.items() if n[0] in "456"] or [(0, 0, 0.0)]
    if seg := sum(s for *_, s in todas):
        h["velocidad"] = {"escribe": round(sum(f for _, f, _ in todas) / seg)}
    for m in SENCILLEZ:
        suyas = [gasto(hay[n]) for n in (f"{k}-metodo-{m}" for k in (1, 2)) if n in hay]
        f = {"aprender": "red1-1/copias/*/anadido.gguf", "cuaderno": "cuaderno-1/cuaderno.json"}[m]
        if suyas and (viaja := sorted(a.resultados.glob("**/" + f))):  # segundos de tarjeta por pregunta, y lo que se baja quien lo use
            h.setdefault("metodos", {})[m] = {"coste_por_pregunta": round(sum(s for *_, s in suyas) / max(1, sum(n for n, *_ in suyas)), 4), "trafico_mb": round(viaja[0].stat().st_size / 1e6, 2), "sencillez": SENCILLEZ[m]}
    h["entrar_salir"] = [x["entrar_salir"] for f in sorted(a.resultados.glob("**/cambios/hechos.json")) if "entrar_salir" in (x := json.loads(f.read_text(encoding="utf-8")))]
    if not h["entrar_salir"]:
        del h["entrar_salir"]
    a.carpeta.mkdir(parents=True, exist_ok=True)
    (a.carpeta / "hechos.json").write_text(json.dumps(h, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    faltan = sorted(esperadas(" ".join(plan.EXAMENES.values())) - set(hay))
    print(f"{len(hay)} versiones juntas; faltan: {', '.join(faltan) or 'ninguna'}")
    print("hechos:", json.dumps(h, ensure_ascii=False))
    for f in ["examen-1.jsonl", "examen-2.jsonl", "examen-3.jsonl", "examen-4.jsonl", "examen-5.jsonl", "examen-6.jsonl", "publicas.jsonl"]:
        if not (a.carpeta / f).exists():
            print("falta poner", f)


if __name__ == "__main__":
    main()
