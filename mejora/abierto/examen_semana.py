"""El examen de una semana, en el ordenador de alguien que enseña y al que le ha tocado: contesta las mismas preguntas con la IA que usa la red y con lo que ha aprendido la carrera.

    python -m abierto.examen_semana --cabeza cabeza.json --azar HEX --modelo F.gguf --manifiesto FICHA.json --motor DIR [--antes A.gguf] --despues B.gguf --trabajo T --salida examen.jsonl

Las preguntas salen del azar público: a todos les salen las mismas, y nadie las sabía cuando se acabó de aprender. Se contestan sin azar, con el motor con el que contesta la gente (llama.cpp), y lo
único que cambia de una vez a la otra es lo aprendido. Aquí no se pone ninguna nota: eso lo hace cada puesto, desde los textos (premios/nota.py).

La salida: la primera línea es la cabeza, tal como la da quien lo encarga (interno/examenes). Detrás, una por pregunta, por orden:
    {"id": "P-0001", "antes": {"texto": "…", "final": "eog|largo|bucle", "fichas": 12}, "despues": {…}}
"""

from __future__ import annotations

import argparse
import hashlib
import json
import shutil
import sys
import time
from pathlib import Path

from comun.ficheros import guardar_json, leer_json, linea_json

RAIZ = Path(__file__).resolve().parents[1]
TAREAS = RAIZ / leer_json(RAIZ / "datos" / "grande" / "de_serie.json")["tareas"]  # se examina de lo mismo que se practica: es la lista con la que se fabrican los ejercicios de las carreras
TOPE = 2048
FINALES = ("eog", "largo", "bucle")
BLOQUE = 500  # preguntas que se contestan de una vez y se guardan. Con 1.500 dos veces, el examen dura alrededor de una hora: si el ordenador se apaga, se pierde como mucho un bloque


def preguntas(azar: str, cuantas: int, procesos=1) -> list[dict]:
    """Las del examen, por orden de número y con su solución. Solo de lo que se practica, y nunca ninguna que se haya podido practicar."""
    from banco import gimnasio as gim

    from . import examen_grande as eg

    return sorted(eg.examen(bytes.fromhex(azar), gim.leer_tareas(TAREAS), {"P": cuantas, "R": 0, "E": 0, "N": 0}, procesos), key=lambda f: f["id"])


def linea(q: str, antes: dict, despues: dict) -> str:
    return linea_json({"id": q, "antes": antes, "despues": despues})


def inventar(filas: list[dict], cabeza: dict, suerte: tuple[float, float]) -> list[str]:
    """Solo para pruebas en una sola máquina: sin modelo. Cada pregunta sale bien con esa probabilidad, casi igual en todos los ordenadores."""
    from banco import gimnasio as gim

    def una(f: dict, cual: str, p: float) -> dict:
        x = int.from_bytes(hashlib.sha256(f"{cabeza['ronda']} {f['id']} {cual}".encode()).digest()[:8], "big") / 2**64
        y = int.from_bytes(hashlib.sha256(f"{cabeza['ronda']} {f['id']} {cual} {cabeza['cuenta']}".encode()).digest()[:8], "big") / 2**64
        return {"texto": gim.canonica(f["ej"]) if (y if y < 0.02 else x) < p else "<answer>no</answer>", "final": "eog", "fichas": 10}
    return [linea(f["id"], una(f, "antes", suerte[0]), una(f, "despues", suerte[1])) for f in filas]


def a_la_vez(caben: int) -> int:
    """Cuántas respuestas a la vez, de las que caben: de cuatro en cuatro. Así dos tarjetas iguales escriben las mismas aunque a una le quede un poco menos de sitio, y no se apura la memoria: el
    31-12-2026, con las 22 justas, el motor abortó en dos RTX 3090 al escribir con lo aprendido. Se terminó igual, pero hubo que abrirlo otra vez."""
    return caben - caben % 4 if caben > 4 else max(1, caben)


def por_bloques(cuantas: int, escribe, carpeta: Path, que: str) -> tuple[list[dict], int]:
    """Lo que contesta `escribe(desde, hasta)` a todas, de `BLOQUE` en `BLOQUE`, y cuántas ya estaban contestadas de otra vez. Los bloques son los mismos para todos: el que se corta y sigue escribe lo mismo que el que no."""
    r, ya = [], 0
    for i in range(0, cuantas, BLOQUE):
        n, f = min(BLOQUE, cuantas - i), carpeta / f"{que}-{i}.json"
        try:
            xs = json.loads(f.read_text(encoding="utf-8"))
        except (OSError, ValueError):
            xs = None
        if type(xs) is list and len(xs) == n:
            ya += n
        else:
            guardar_json(f, xs := escribe(i, i + n))
        r += xs
    return r, ya


def a_medias(trabajo: Path, *de) -> Path:
    """La carpeta de lo ya contestado de este examen, que sale de todo lo que decide sus respuestas. Lo de otros exámenes se borra."""
    h = hashlib.sha256()
    for x in de:
        h.update(hashlib.sha256(x.read_bytes() if isinstance(x, Path) else x).digest())
    d = trabajo / "examen-a-medias"
    for x in d.glob("*"):
        if x.name != h.hexdigest():
            shutil.rmtree(x, ignore_errors=True)
    (d / h.hexdigest()).mkdir(parents=True, exist_ok=True)
    return d / h.hexdigest()


def contestar(a, man: dict, filas: list[dict], dice, fase, medias: Path) -> list[str]:
    """Las dos veces, con el mismo motor y los mismos ajustes. Lo que se va contestando se guarda en `medias`."""
    from enjambre.aprender_pc import EscritorLlama, preparar_base
    from entrenar import modelo as mo
    from entrenar.plantilla import Fichero, Plantilla

    from . import examen_grande as eg
    from .escribir import Peticion

    base = preparar_base(a.modelo, a.trabajo / "base")
    f = Fichero(base)
    pl = Plantilla(man, f.fichas)
    entradas = [pl.entrada(x) for x in eg.sin_solucion(filas)]
    esc = EscritorLlama(a.modelo, man, mo.leer_config(base), {}, filas=a.filas, max_fichas=TOPE, largo=max(map(len, entradas)) + TOPE + 1, gpu=not a.cpu)
    try:
        if not a.cpu:
            import torch
            esc.repartir(torch.cuda.mem_get_info()[0], a.filas)
            esc.filas = a.filas or a_la_vez(esc.filas)
        esc.filas = esc.filas or 4
        r = []
        for cual, lora in (("antes", a.antes), ("despues", a.despues)):
            fase("lo de antes" if cual == "antes" else "lo que se ha aprendido")
            t = time.monotonic()
            esc.lora = lora

            def escribe(desde: int, hasta: int) -> list[dict]:
                ys = esc.escribir([Peticion(e, 0, azar=False, tope=x["max"]) for e, x in zip(entradas[desde:hasta], filas[desde:hasta])])
                return [{"texto": f.texto(y["f"]), "final": y["x"], "fichas": len(y["f"])} for y in ys]
            ys, ya = por_bloques(len(filas), escribe, medias, cual)
            r.append(ys)
            dice(f"{cual}: {len(filas)} preguntas en {time.monotonic() - t:.0f} s, {esc.filas} a la vez; {sum(y['final'] != 'eog' for y in ys)} cortadas" + (f"; {ya} ya estaban contestadas de antes" if ya else ""))
    finally:
        esc.cerrar()
    if all(x["texto"] == y["texto"] for x, y in zip(*r)):
        dice("OJO: las dos veces ha contestado lo mismo a todo")
    return [linea(x["id"], antes, despues) for x, antes, despues in zip(filas, *r)]


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--cabeza", type=Path, required=True)
    ap.add_argument("--azar", required=True)
    ap.add_argument("--salida", type=Path, required=True)
    ap.add_argument("--modelo", type=Path)
    ap.add_argument("--motor", default="", help="la carpeta de llama.cpp; si no se dice, LLAMA_DIR")
    ap.add_argument("--manifiesto", type=Path, required=True, help="la ficha del modelo: cómo se le pregunta y con qué acaba")
    ap.add_argument("--antes", type=Path, help="lo aprendido que usa la red, en el formato del motor; si falta, el modelo tal como es")
    ap.add_argument("--despues", type=Path, required=True)
    ap.add_argument("--trabajo", type=Path, default=Path("examen-trabajo"))
    ap.add_argument("--filas", type=int, default=0, help="respuestas a la vez; 0: las que quepan")
    ap.add_argument("--estado-por", default="")
    ap.add_argument("--firma-por", default="", help=argparse.SUPPRESS)  # se lo dan a todos los programas de enseñar; aquí no se firma nada
    ap.add_argument("--cpu", action="store_true", help="sin tarjeta: solo para pruebas")
    ap.add_argument("--inventar", default="", metavar="ANTES,DESPUES", help="solo para pruebas: sin modelo, con esa parte de aciertos")
    a = ap.parse_args(argv)
    from enjambre.estado import Estado
    e, ini = Estado(a.estado_por), time.monotonic()
    fase = lambda que: e.fase("examinando", que)
    dice = lambda t: print(f"[{time.monotonic() - ini:6.0f} s] {t}", flush=True)
    primera = a.cabeza.read_bytes().rstrip(b"\n")
    cabeza = json.loads(primera)
    # También en las pruebas sin modelo: que esté todo lo que hará falta, y que sea lo que dice ser.
    man = json.loads(a.manifiesto.read_text(encoding="utf-8"))
    if not all(man.get(k) for k in ("plantilla", "fin", "muestreo")) or any(f.open("rb").read(4) != b"GGUF" for f in (a.antes, a.despues) if f):
        raise SystemExit("la ficha del modelo o lo aprendido no son lo que tienen que ser")
    fase("las preguntas")
    filas = preguntas(a.azar, cabeza["preguntas"])
    dice(f"{len(filas)} preguntas de la ronda {cabeza['ronda']}")
    if a.motor:
        import os
        os.environ["LLAMA_DIR"] = a.motor
    if a.inventar:
        ls = inventar(filas, cabeza, tuple(float(x) for x in a.inventar.split(",")))
    else:
        if not a.modelo:
            ap.error("hace falta --modelo")
        medias = a_medias(a.trabajo, primera, a.azar.encode(), a.manifiesto, *(x for x in (a.antes, a.despues) if x))
        ls = contestar(a, man, filas, dice, fase, medias)
    a.salida.parent.mkdir(parents=True, exist_ok=True)
    nuevo = a.salida.with_name(a.salida.name + ".nuevo")
    nuevo.write_bytes(primera + b"\n" + "".join(l + "\n" for l in ls).encode())
    nuevo.replace(a.salida)
    shutil.rmtree(a.trabajo / "examen-a-medias", ignore_errors=True)
    dice(f"examen acabado: {a.salida.stat().st_size / 1e6:.1f} MB")
    e.cerrar()
    return 0


if __name__ == "__main__":
    sys.exit(main())
