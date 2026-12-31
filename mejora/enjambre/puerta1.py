"""La puerta 1, de un tirón y sin que nadie tenga que mirar: ¿aprende el modelo grande, con un equipo y en 25 minutos?

    python -m enjambre.puerta1 --base PESOS --manifiesto M.json --salida R [--minutos 25] [--hasta-paso N]

1. Contesta las preguntas de calibrar y elige con ellas las tareas (banco/gimnasio.py; la regla está escrita antes).
2. Fabrica la práctica y las 800 preguntas de control, que no se practican, y las contesta con el modelo de partida.
3. Un equipo, con su mesa al lado: antes de empezar mide si cabe, a qué ritmo va y si reconoce lo que escribe vLLM; después, la carrera.
4. Contesta el mismo control con el añadido final y pone las notas de los dos.
Cada parte se salta si ya está hecha. Todo queda en --salida, que es lo que se recoge.
"""

from __future__ import annotations

import argparse
import contextlib
import json
import math
import os
import secrets
import signal
import subprocess
import sys
import time
from pathlib import Path

from entrenar import formatos as fo
from entrenar.plantilla import Fichero, leer_manifiesto

INI = time.time()
# Lo que cambia en la mesa con el modelo grande. Los ejercicios los fabrica una biblioteca: no hay datos de nadie que filtrar, y sí muchas cifras.
GRANDE = ["--objetivo", "escrita", "--imitar", "no", "--tope-ficha", "3", "--apartar", "0", "--filtrar", "no", "--repasar-cada", "5"]


def dice(s: str) -> None:
    print(f"GRANDE [{time.time() - INI:5.0f} s] {s}", flush=True)


def orden(*a, **entorno) -> None:
    """Una parte, en su propio grupo de procesos. vLLM trabaja en un hijo suyo: si se queda atrás, sigue ocupando la tarjeta."""
    dice("$ " + " ".join(map(str, a))[:300])
    p = subprocess.Popen([sys.executable, "-u", "-m", *map(str, a)], env=os.environ | entorno, start_new_session=True)
    try:
        c = p.wait()
    finally:
        with contextlib.suppress(ProcessLookupError):  # si no queda nadie en el grupo, no hay nada que esperar
            os.killpg(p.pid, signal.SIGTERM)
            time.sleep(5)
            os.killpg(p.pid, signal.SIGKILL)
    if c:
        raise SystemExit(f"FALLA {a[0]} con código {c}")
    tarjeta_libre()


def tarjeta_libre(espera=90) -> None:
    fin = time.time() + espera
    while (u := ocupada()) > 3000 and time.time() < fin:
        time.sleep(1)
    if u > 3000:
        dice(f"OJO: la tarjeta sigue con {u} MB ocupados")


def ocupada() -> int:
    try:
        r = subprocess.run(["nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits"], capture_output=True, text=True)
        return int(r.stdout.split()[0]) if r.returncode == 0 else 0
    except (OSError, IndexError, ValueError):
        return 0


def nota(banco: Path, respuestas: Path, corrector="banco.gimnasio:corregir") -> dict[str, dict]:
    """{pregunta: {bien, final, fichas, tipo}}, con la nota puesta aquí."""
    from entrenar import grpo

    corregir, preg = grpo.cargar_corrector(corrector), fo.leer_banco(banco)
    bien = lambda x: x["final"] == "eog" and (n := corregir(preg[x["id"]], x["texto"])).robusta and n.limpia  # lo mismo que cuenta al practicar
    return {x["id"]: {"bien": bool(bien(x)), "final": x["final"], "fichas": x["fichas"], "tipo": preg[x["id"]].get("tipo")}
            for x in fo.leer_jsonl(respuestas) if x["id"] in preg}


def comparar(a: dict, b: dict) -> dict:
    """Diferencia emparejada por pregunta, en puntos, con su margen del 95 %."""
    qs = sorted(set(a) & set(b))
    d = [b[q]["bien"] - a[q]["bien"] for q in qs]
    m = sum(d) / len(d)
    e = 1.96 * math.sqrt(sum((x - m) ** 2 for x in d) / (len(d) - 1) / len(d))
    de = lambda z: {"aciertos": round(100 * sum(z[q]["bien"] for q in qs) / len(qs), 2), "cortadas": round(100 * sum(z[q]["final"] != "eog" for q in qs) / len(qs), 2),
                    "fichas": round(sum(z[q]["fichas"] for q in qs) / len(qs))}
    tipos = {t: [round(100 * sum(z[q]["bien"] for q in qs if a[q]["tipo"] == t) / sum(a[q]["tipo"] == t for q in qs), 1) for z in (a, b)] for t in sorted({a[q]["tipo"] for q in qs})}
    return {"preguntas": len(qs), "antes": de(a), "despues": de(b), "mejora": round(100 * m, 2), "margen": round(100 * e, 2), "por_tarea": tipos}


def preparar(a, r: Path) -> None:
    """Calibrar, elegir las tareas, fabricar los ejercicios y contestar el control con el modelo de partida: todo con vLLM solo en la tarjeta."""
    from abierto import contestar_grande as cg
    from abierto.escribir_vllm import Escritor

    gim = lambda *x: subprocess.run([sys.executable, "-u", "-W", "ignore", "-m", "banco.gimnasio", *map(str, x)], check=True)
    (man, _), fi, t = leer_manifiesto(a.manifiesto), Fichero(a.base), time.time()
    esc = Escritor(a.base, man, filas=320, max_fichas=a.tope, largo=a.tope + 4096, memoria_gb=40.0)
    dice(f"vLLM solo, listo en {time.time() - t:.0f} s")
    contesta = lambda nombre, preguntas, delante="": dice(json.dumps(cg.contestar(
        esc, fi, man, {"nombre": nombre, "preguntas": [str(r / preguntas)], "delante": delante, "tope": a.tope}, r))[:400])
    if not (r / "elegidas.json").exists():  # si ya están elegidas, valen esas
        rondas = []
        for nombre, semilla in (("calibrar", 1), ("calibrar2", 11)):  # la segunda, con niveles pensados para que falle sin quedarse sin sitio
            if not (r / f"{nombre}.jsonl").exists():
                gim("fabricar", nombre, "--semilla", semilla, "--salida", r / f"{nombre}.jsonl")
            contesta(f"{nombre}-r", f"{nombre}.jsonl")
            rondas += [r / f"{nombre}-r" / "respuestas.jsonl", r / f"{nombre}.jsonl"]
        gim("elegir", *rondas, "--salida", r / "elegidas.json")
    dice("tareas: " + json.dumps(json.loads((r / "elegidas.json").read_text(encoding="utf-8"))["tareas"], ensure_ascii=False)[:900])
    gim("fabricar", "practica", "--semilla", 2, "--n", a.practica, "--tareas", r / "elegidas.json", "--salida", r / "practica.jsonl")
    gim("fabricar", "control", "--semilla", 3, "--n", a.control, "--tareas", r / "elegidas.json", "--salida", r / "control.jsonl")
    contesta("control-breve", "control.jsonl", json.loads((Path(cg.__file__).parent / "rivales.json").read_text(encoding="utf-8"))["breve"]["texto"])
    contesta("control-base", "control.jsonl")
    esc.cerrar()


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--preparar", action="store_true", help="solo la primera parte; la lanza este mismo guion")
    p.add_argument("--practica", type=int, default=5000)
    p.add_argument("--control", type=int, default=800)
    for x in ("--base", "--manifiesto", "--salida"):
        p.add_argument(x, required=True)
    p.add_argument("--minutos", type=float, default=25.0)
    p.add_argument("--tasa", type=float, default=1e-4)
    p.add_argument("--ajustes", default="", help="más opciones para «mesa crear», tal cual")
    p.add_argument("--opciones", default='{"memoria_gb": 15}', help="para vLLM mientras comparte tarjeta, en JSON")
    p.add_argument("--filas", type=int, default=192)
    p.add_argument("--medir", default="redondeo,piezas,velocidad,aporte")
    p.add_argument("--extra", default="", help="más opciones para el equipo, tal cual")
    p.add_argument("--tope", type=int, default=2048, help="fichas por respuesta, al practicar y al examinar")
    p.add_argument("--hasta-paso", type=int, default=4)
    a = p.parse_args()
    r = Path(a.salida)
    r.mkdir(parents=True, exist_ok=True)
    if a.preparar:
        return preparar(a, r)
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))  # si nos paran, que también se paren los hijos
    if not (r / "control-base" / "resumen.json").exists():
        orden("enjambre.puerta1", *sys.argv[1:], "--preparar")
    base = nota(r / "control.jsonl", r / "control-base" / "respuestas.jsonl")
    dice("de partida: " + json.dumps(comparar(base, base)["antes"]) + "; con la frase breve: " + json.dumps(comparar(base, nota(r / "control.jsonl", r / "control-breve" / "respuestas.jsonl"))))
    if a.hasta_paso < 3:
        return

    e = r / "e"
    if not (e / "estado.json").exists() or not json.loads((e / "estado.json").read_text())["fin"]:
        if not (e / "mesa.json").exists():
            orden("enjambre.mesa", "crear", "--carpeta", e, "--config", Path(a.base) / "config.json", "--manifiesto", a.manifiesto, "--banco", r / "practica.jsonl",
                  "--azar", secrets.token_hex(32), "--minutos", a.minutos, "--lr", a.tasa, "--max-fichas", a.tope, *GRANDE, *a.ajustes.split())
        inv = {"ENJAMBRE_INVITACION": os.environ.get("ENJAMBRE_INVITACION") or secrets.token_hex(16)}
        m = subprocess.Popen([sys.executable, "-u", "-m", "enjambre.mesa", "servir", "--carpeta", str(e), "--puerto", "8090"], env=os.environ | inv)
        try:
            orden("enjambre.equipo", "--mesa", "http://127.0.0.1:8090", "--nombre", "solo", "--base", a.base, "--trabajo", r / "trabajo", "--corrector", "banco.gimnasio:corregir",
                  "--filas", a.filas, "--vllm", a.opciones, "--medir", f"{a.medir}:{r}" if a.medir else "", *a.extra.split(), **inv)
        finally:
            m.terminate()
            m.wait(60)
    if a.hasta_paso < 4:
        return
    copia = sorted((e / "copias").glob("paso-*"))[-1] / "anadido"
    ts = [{"nombre": "control-final", "preguntas": [str(r / "control.jsonl")], "anadido": str(copia), "tope": a.tope}]
    fo.guardar_json(r / "trabajos-final.json", ts)
    orden("abierto.contestar_grande", "--base", a.base, "--manifiesto", a.manifiesto, "--trabajos", r / "trabajos-final.json", "--salida", r, "--memoria-gb", 40)
    z = comparar(base, nota(r / "control.jsonl", r / "control-final" / "respuestas.jsonl"))
    fo.guardar_json(r / "puerta1.json", z)
    dice("RESULTADO " + json.dumps(z, ensure_ascii=False))
    dice("PUERTA 1 HECHA")


if __name__ == "__main__":
    main()
