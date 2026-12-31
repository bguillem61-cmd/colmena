"""El mismo examen, contestado con lo que usa la gente: el motor de la red y el modelo de 4 bits del manifiesto, con un añadido o sin él.

    LLAMA_DIR=/app python3 -m enjambre.motor --examenes URL --red red4-1 --lora $DATOS/red4-1.gguf --sha SHA256 --examen 4,5,6 --minutos 19 --salida $SALIDA

Los demás exámenes se contestan con el programa de aprender, que lleva los mismos pesos en otro formato. Esto comprueba que la mejora sigue ahí cuando la usa el
programa de la red. Se ejecuta en la imagen oficial del motor y solo necesita la biblioteca estándar.

De cada examen, primero sin el añadido y después con él: respuestas/K-motor-base y respuestas/K-motor-NOMBRE, a temperatura 0, como lo lee abierto.decidir, que no las
usa para decidir nada. Son las preguntas de los tipos practicados; con «--todo», también las de los reservados. Lo que recibe el modelo se arma con la plantilla del
manifiesto y las fichas del propio motor, igual que en el programa de la red. Antes de empezar cada parte mira si da tiempo; lo que no cabe se queda sin hacer y se dice.
Si se corta, la misma orden sigue por donde iba.
"""

from __future__ import annotations

import argparse
import json
import os
import threading
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from abierto.grande import contexto, tarjeta
from abierto.hoja import Hoja, cabecera, leer_preguntas
from abierto.reloj import Reloj
from comun.ficheros import sha256_fichero
from comun.servidor import VERSION_MOTOR, ErrorMotor, Servidor
from entrenar.plantilla import Plantilla

from . import orden
from .bajar import bajar

HUECO = 0.2  # GB de tarjeta por cada pregunta en marcha, contando por lo alto: conversaciones de unas 2.300 fichas


def contestar(s: Servidor, fichas: list[int], tope: int, vetadas: list) -> dict:
    """La respuesta a unas fichas exactas, siempre con la opción más probable y sin las fichas reservadas."""
    for intento in range(3):
        try:
            return s.pedir("/completion", {"prompt": fichas, "n_predict": tope, "temperature": 0.0, "cache_prompt": False, "stream": False, "logit_bias": vetadas})
        except ErrorMotor:
            if intento == 2 or s.proceso.poll() is not None:  # si el motor ha muerto, insistir no sirve
                raise
            time.sleep(1 + intento)


def igual_que_la_del_modelo(s: Servidor, plantilla: Plantilla, preg: dict, cuantas=40) -> int:
    """En cuántas preguntas la plantilla que lleva dentro el fichero del modelo no da las mismas fichas que la del manifiesto."""
    mal = 0
    for q, x in list(preg.items())[:cuantas]:
        t = s.pedir("/apply-template", {"messages": [{"role": "user", "content": x["ej"]["enunciado"]}]})["prompt"]
        mal += s.pedir("/tokenize", {"content": t, "add_special": False, "parse_special": True})["tokens"] != plantilla.entrada(x["ej"] | {"id": q})
    return mal


def arrancar(modelo: Path, lora, a_la_vez: int, largo: int, gpu: bool, hilos: int) -> tuple[Servidor, int]:
    """El motor con tantas preguntas a la vez como admita la memoria."""
    while True:
        try:
            return Servidor(modelo, contexto=largo, ranuras=a_la_vez, gpu=gpu, hilos=hilos, lora=lora).__enter__(), a_la_vez
        except ErrorMotor as e:
            if a_la_vez <= 4:
                raise
            print(f"con {a_la_vez} a la vez no arranca ({str(e).strip().splitlines()[-1][:200]}); pruebo con {a_la_vez * 2 // 3}", flush=True)
            a_la_vez = a_la_vez * 2 // 3


def una(nombre: str, preg: dict, ficheros, modelo: Path, lora, man: dict, a) -> float:
    """Contesta un examen con el motor. Devuelve los segundos que ha tardado."""
    t0, reloj = time.monotonic(), Reloj(f"examen {nombre}")
    hoja = Hoja(a.salida / "respuestas" / nombre, preg, cabecera(ficheros, modelo=man["modelo"]["sha256"], lora=a.sha if lora else "", motor=VERSION_MOTOR, max_fichas=1024, azar=0), reloj)
    faltan = [q for q, _ in hoja.pendientes()]
    if not faltan:
        return 0.0
    gb = tarjeta("memory.total").split("\n")[0]
    caben = max(1, min(a.a_la_vez, int((float(gb) * 1048576 / 1e9 - man["modelo"]["bytes"] / 1e9 - 2) / HUECO))) if gb and not a.cpu else a.a_la_vez
    s, n = arrancar(modelo, lora, caben, contexto([preg[q] for q in faltan], 1024), not a.cpu, a.hilos)
    try:
        pl, vetadas = Plantilla(man, s.fichas), [[f, False] for f in man.get("prohibidas") or []]
        print(f"motor en marcha en {time.monotonic() - t0:.0f} s, {n} preguntas a la vez; tarjeta: {tarjeta()}; la plantilla del modelo da otras fichas en "
              f"{igual_que_la_del_modelo(s, pl, preg)} de {min(40, len(preg))}", flush=True)
        uno_cada_vez = threading.Lock()

        def hacer(q):
            x = preg[q]
            r = contestar(s, pl.entrada(x["ej"] | {"id": q}), x.get("max") or 1024, vetadas)
            with uno_cada_vez:
                hoja.apuntar(q, 0, r["content"], "eog" if r["stop_type"] == "eos" else "largo", r["tokens_predicted"], r["tokens_evaluated"])
        with reloj, ThreadPoolExecutor(n) as grupo:
            for f in [grupo.submit(hacer, q) for q in faltan]:
                f.result()
        hoja.cerrar(modelo=man["modelo"]["archivo"], lora=str(lora or ""), a_la_vez=n, tarjeta=tarjeta(), motor=VERSION_MOTOR)
    finally:
        hoja.guardar()
        s.__exit__(None, None, None)
    print("CONTESTADO", nombre, flush=True)
    return time.monotonic() - t0


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--examenes", required=True, help="dirección de la carpeta de los exámenes")
    p.add_argument("--examen", default="4", help="cuáles, por orden y separados por comas")
    p.add_argument("--red", required=True, help="cómo se llama la red del añadido")
    p.add_argument("--lora", type=Path, required=True, help="su anadido.gguf")
    p.add_argument("--sha", required=True, help="el sha256 que tiene que tener")
    p.add_argument("--minutos", type=float, default=19.0, help="pasado este rato no se empieza nada nuevo que no quepa")
    p.add_argument("--espera", type=float, default=10.0, help="minutos que se aguarda a que exista cada examen")
    p.add_argument("--todo", action="store_true", help="también los tipos reservados")
    p.add_argument("--manifiesto", default=os.environ.get("MANIFIESTO"))
    p.add_argument("--modelo", type=Path, default=Path("/tmp/modelo-red.gguf"), help="dónde está o se deja el modelo")
    p.add_argument("--a-la-vez", type=int, default=96)
    p.add_argument("--hilos", type=int, default=min(8, os.cpu_count() or 4))
    p.add_argument("--cpu", action="store_true", help="solo para pruebas")
    p.add_argument("--solo", type=int, default=0, help="solo para pruebas: las primeras N preguntas")
    p.add_argument("--datos", type=Path, default=os.environ.get("DATOS"))
    p.add_argument("--salida", type=Path, default=os.environ.get("SALIDA"))
    a = p.parse_args()
    ini, man = time.monotonic(), json.loads(Path(a.manifiesto).read_text(encoding="utf-8"))
    if (h := sha256_fichero(a.lora)) != a.sha:
        raise SystemExit(f"el añadido no es el que tiene que ser: {h}")
    if not a.modelo.exists() or sha256_fichero(a.modelo) != man["modelo"]["sha256"]:
        orden.bajar_modelo(a.modelo, man)
    tarda, sin_hacer = 0.0, []
    for k in map(int, a.examen.split(",")):
        for nombre, lora in ((f"{k}-motor-base", None), (f"{k}-motor-{a.red}", a.lora)):
            quedan = 60 * a.minutos - (time.monotonic() - ini)
            if sin_hacer or tarda > quedan:
                sin_hacer.append(nombre)
                continue
            f = Path(a.datos) / f"examen-{k}.preguntas.jsonl"
            if not f.exists():
                bajar(f"{a.examenes}/{f.name}", f, espera=a.espera)
            preg = {q: x for q, x in leer_preguntas([f]).items() if a.todo or q.startswith(f"{k}-P-")}
            tarda = max(tarda, una(nombre, dict(list(preg.items())[:a.solo or None]), [f], a.modelo, lora, man, a))
    print("EXAMEN CON EL MOTOR:", f"sin tiempo para {', '.join(sin_hacer)}" if sin_hacer else "todo contestado", flush=True)


if __name__ == "__main__":
    main()
