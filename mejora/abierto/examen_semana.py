"""El examen de una semana, en el ordenador de alguien que enseña y al que le ha tocado: contesta las mismas preguntas con la IA que usa la red y con lo que ha aprendido la carrera.

    python -m abierto.examen_semana --cabeza cabeza.json --azar HEX --modelo F.gguf --manifiesto FICHA.json --motor DIR [--antes A.gguf] --despues B.gguf --trabajo T --salida examen.jsonl [--ia IA.json]
    y el de una aspirante, además: --aspirante ELLA.json [--suyo G.gguf] [--carrera C.gguf] [--partida P.gguf], con lo aprendido por ella en --despues

Las preguntas salen del azar público: a todos les salen las mismas, y nadie las sabía cuando se acabó de aprender. Se contestan sin azar, con el motor con el que contesta la gente (llama.cpp), y lo
único que cambia de una vez a la otra es lo aprendido. Aquí no se pone ninguna nota: eso lo hace cada puesto, desde los textos (premios/nota.py).

Son de dos clases. Las P, de lo que se practica, dicen cuánto mejora: se comparan con la IA que usa la red. Las de fuera son de lo que no se practica nunca, y dicen si empeora en lo demás: 12 tareas
reservadas (R) y 90 tipos en español (E). Se comparan siempre con el modelo tal como lo dejó quien lo hizo: si se comparasen con la IA de ahora, muchas bajadas pequeñas seguidas no se verían nunca.

Una aspirante contesta las mismas, y además unas Q de lo que ella practica y la IA de la red no. A su lado contestan la IA de la red, lo que ha aprendido su carrera esa semana y aquello de lo que partió
la aspirante, para saber cuánto ha aprendido ella y cuánto traía; y si partió de algo ya aprendido, también su modelo tal como es. Lo de fuera se compara con la IA de la red, que es a la que sustituiría.

La salida: la primera línea es la cabeza, tal como la da quien lo encarga (interno/examenes). Detrás, una por pregunta, por orden:
    {"id": "E-0001", "fabrica": {"texto": "…", "final": "eog|largo|bucle", "fichas": 12}, "despues": {…}}
    {"id": "P-0001", "antes": {…}, "despues": {…}}
y en el de una aspirante, {"id": "P-0001", "suya": {…}, "red": {…}, "carrera": {…}, "partida": {…}, "fabrica": {…}}, y en lo de fuera solo «suya» y «red». «carrera» falta si la red no ha aprendido nada
nuevo esa semana; «partida» y «fabrica», si son lo mismo que contesta otra: lo dice la cabeza.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import shutil
import sys
import time
from pathlib import Path
from typing import NamedTuple

from comun.ficheros import guardar_json, leer_json, linea_json, sha256_fichero, sha256_texto

RAIZ = Path(__file__).resolve().parents[1]
TAREAS = RAIZ / leer_json(RAIZ / "datos" / "grande" / "de_serie.json")["tareas"]  # se examina de lo mismo que se practica: es la lista con la que se fabrican los ejercicios de las carreras
TOPE = 2048
FINALES = ("eog", "largo", "bucle")
BLOQUE = 500  # preguntas que se contestan de una vez y se guardan. Con 1.890 dos veces, el examen dura más de una hora: si el ordenador se apaga, se pierde como mucho un bloque


def reparto(fuera: int) -> dict[str, int]:
    """Las de fuera, por partes: en español, la mitad, y como mucho una de cada tipo, que son pocos y los escribió Claude; las demás, de las tareas reservadas, que son de otros y dan todas las que hagan falta."""
    e = min(90, fuera // 2)
    return {"R": fuera - e, "E": e}


def practica(fichero: Path | None, lista="") -> dict[str, list[int]]:
    """Las tareas y los niveles que practica una IA: las de `lista`, que es como los dice el encargo si su carrera practicaba otra cosa esa semana; si no, las de su fichero (interno/aspirantes) o, sin él, las
    de siempre."""
    from banco import gimnasio as gim

    return json.loads(lista or json.loads(fichero.read_bytes())["tareas"]) if lista or fichero else gim.leer_tareas(TAREAS)


def solo_suyas(suyas: dict[str, list[int]], red: dict[str, list[int]]) -> dict[str, list[int]]:
    """Lo que practica una aspirante y la IA de la red no."""
    r = {t: [n for n in ns if n not in red.get(t, ())] for t, ns in suyas.items()}
    return {t: ns for t, ns in r.items() if ns}


def preguntas(azar: str, cuantas: int, fuera=0, procesos=1, *, ia: Path | None = None, tareas="", aspirante: Path | None = None, sus_tareas="", suyas=0) -> list[dict]:
    """Las del examen, por orden de número y con su solución: `cuantas` de lo que se practica, y nunca ninguna que se haya podido practicar; y `fuera`, de lo que no se practica nunca. ia: el fichero
    de la IA de la red, si no es la de siempre. aspirante: el de la que se examina, con `suyas` preguntas de lo que solo practica ella. tareas y sus_tareas: lo que practicaban esa semana sus carreras."""
    from . import examen_grande as eg

    az, red = bytes.fromhex(azar), practica(ia, tareas)
    filas = eg.examen(az, red, {"P": cuantas, **reparto(fuera), "N": 0}, procesos)
    if suyas:
        filas += [f | {"b": "Q", "id": "Q" + f["id"][1:]} for f in eg.examen(az, solo_suyas(practica(aspirante, sus_tareas), red), {"P": suyas, "R": 0, "E": 0, "N": 0}, procesos)]
    return sorted(filas, key=lambda f: f["id"])


def las_de(cabeza: dict, azar: str, ia: Path | None, aspirante: Path | None) -> list[dict]:
    """Las del examen que dice esa cabeza. Las fabrica quien contesta, y otra vez quien corrige."""
    return preguntas(azar, cabeza["preguntas"], cabeza.get("fuera", 0), ia=ia, tareas=cabeza.get("tareas", ""), aspirante=aspirante, sus_tareas=cabeza.get("sus_tareas", ""), suyas=cabeza.get("suyas", 0))


def quienes(cabeza: dict, f: dict) -> tuple[str, ...]:
    """Quién contesta una pregunta, según la cabeza del examen."""
    dentro = f["b"] in "PQ"
    if not cabeza.get("aspirante"):
        return ("antes" if dentro else "fabrica", "despues")
    otras = {"carrera": cabeza.get("de_la_red"), "partida": not cabeza.get("partida_es"), "fabrica": cabeza.get("antes") and not cabeza.get("fabrica_es")}
    return ("suya", "red", *(q for q, hay in otras.items() if dentro and hay))


def linea(f: dict, dicen: dict[str, dict]) -> str:
    return linea_json({"id": f["id"], **dicen})


def buena(f: dict) -> str:
    """Una respuesta buena, para las pruebas y para mirar que el corrector funcione. Nunca se entrena con ella."""
    from banco import gimnasio as gim
    from proxima.soluciones import solucion

    return solucion(f["ej"], f["t"]) if f["b"] == "E" else gim.canonica(f["ej"])


def inventar(filas: list[dict], cabeza: dict, suerte: tuple[float, ...]) -> list[str]:
    """Solo para pruebas en una sola máquina: sin modelo. Cada pregunta sale bien con esa probabilidad, casi igual en todos los ordenadores. suerte: antes y después en lo que se practica; y si trae
    dos más, el de fábrica y después en lo de fuera. En el de una aspirante: suya, red, carrera y partida, y si trae dos más, suya y red en lo de fuera. Sin ellas, lo de fuera se contesta igual. Su modelo tal
    como es contesta como aquello de lo que partió."""
    if cabeza.get("aspirante"):
        dentro, fuera = dict(zip(("suya", "red", "carrera", "partida", "fabrica"), (*suerte[:4], suerte[3]))), dict(zip(("suya", "red"), (*suerte[4:], 0.7, 0.7)))
    else:
        dentro, fuera = dict(zip(("antes", "despues"), suerte)), dict(zip(("fabrica", "despues"), (*suerte[2:], 0.7, 0.7)))

    def una(f: dict, cual: str) -> dict:
        p, sal = (dentro[cual], cual if cual in ("antes", "despues") else "dentro") if f["b"] in "PQ" else (fuera[cual], "fuera")  # con la misma sal, quien acierta más acierta lo mismo y algo más
        x = int.from_bytes(hashlib.sha256(f"{cabeza['ronda']} {f['id']} {sal}".encode()).digest()[:8], "big") / 2**64
        y = int.from_bytes(hashlib.sha256(f"{cabeza['ronda']} {f['id']} {sal} {cabeza['cuenta']}".encode()).digest()[:8], "big") / 2**64
        return {"texto": buena(f) if (y if y < 0.02 else x) < p else "<answer>no</answer>", "final": "eog", "fichas": 10}
    return [linea(f, {q: una(f, q) for q in quienes(cabeza, f)}) for f in filas]


def suerte_de(texto: str, cabeza: dict) -> tuple[float, ...]:
    """Lo que toca inventar en un examen: «NOMBRE=…;NOMBRE=…», una por aspirante (vale el principio de su nombre), o una sola para todas; y en cada una, «semana 0/semana 1/…», y la última para las que quedan."""
    for x in texto.split(";"):
        nombre, hay, valores = x.rpartition("=")
        if not hay or cabeza.get("aspirante", "").startswith(nombre.strip()):
            semanas = valores.split("/")
            return tuple(float(y) for y in semanas[min(cabeza["semana"], len(semanas) - 1)].split(","))
    raise SystemExit(f"no se ha dicho qué inventar para la aspirante {cabeza.get('aspirante')}")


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
    """La carpeta de lo ya contestado de los exámenes de una semana, que sale de lo que tienen en común. Lo de otras se borra."""
    h = hashlib.sha256()
    for x in de:
        h.update(hashlib.sha256(x.read_bytes() if isinstance(x, Path) else x).digest())
    d = trabajo / "examen-a-medias"
    for x in d.glob("*"):
        if x.name != h.hexdigest():
            shutil.rmtree(x, ignore_errors=True)
    (d / h.hexdigest()).mkdir(parents=True, exist_ok=True)
    return d / h.hexdigest()


class Ia(NamedTuple):
    """Una de las que contestan: el modelo, cómo se le pregunta y lo que tiene aprendido, si algo."""
    modelo: Path
    man: dict
    aprendido: Path | None
    que: str  # para la persona


def contestar(ias: dict[str, Ia], cabeza: dict, filas: list[dict], a, dice, fase, medias: Path) -> list[str]:
    """Lo que contesta cada una a las preguntas que le tocan, siempre con el mismo motor y los mismos ajustes. Lo que se va contestando se guarda en `medias`, por quién lo contesta y a qué: lo que ya
    contestó una igual, en este examen o en otro de la misma semana, no se repite."""
    from enjambre.aprender_pc import EscritorLlama, preparar_base
    from entrenar import modelo as mo
    from entrenar.plantilla import Fichero, Plantilla

    from . import examen_grande as eg
    from .escribir import Peticion

    r = [{} for _ in filas]
    fuera = lambda f: f["b"] not in "PQ"
    for m, modelo in enumerate(dict.fromkeys(x.modelo for x in ias.values())):
        suyas = {n: x for n, x in ias.items() if x.modelo == modelo}
        base = preparar_base(modelo, a.trabajo / ("base" if not m else "base-otra"))
        f = Fichero(base)
        entradas = {n: [Plantilla(x.man, f.fichas).entrada(y) for y in eg.sin_solucion(filas)] for n, x in suyas.items()}
        largo = max(len(y) for l in entradas.values() for y in l) + TOPE + 1
        for n, x in suyas.items():
            esc = EscritorLlama(modelo, x.man, mo.leer_config(base), {}, filas=a.filas, max_fichas=TOPE, largo=largo, gpu=not a.cpu, hilos=int(a.cpu))  # sin tarjeta, en las pruebas, examinan varios en el mismo ordenador: con más hilos se estorban
            try:
                if not a.cpu:
                    import torch
                    esc.repartir(torch.cuda.mem_get_info()[0], a.filas)
                    esc.filas = a.filas or a_la_vez(esc.filas)
                esc.filas, esc.lora = esc.filas or 4, x.aprendido
                quien = [x.man, sha256_fichero(x.aprendido) if x.aprendido else ""]
                for parte in ("P", "Q", "fuera"):
                    cuales = [i for i, y in enumerate(filas) if ("fuera" if fuera(y) else y["b"]) == parte and n in quienes(cabeza, y)]
                    if not cuales:
                        continue
                    fase(x.que)
                    t = time.monotonic()

                    def escribe(desde: int, hasta: int) -> list[dict]:
                        ys = esc.escribir([Peticion(entradas[n][i], 0, azar=False, tope=min(a.tope, filas[i]["max"])) for i in cuales[desde:hasta]])
                        return [{"texto": f.texto(y["f"]), "final": y["x"], "fichas": len(y["f"])} for y in ys]
                    ys, ya = por_bloques(len(cuales), escribe, medias, sha256_texto(linea_json([*quien, [[entradas[n][i], filas[i]["max"]] for i in cuales]]))[:32])
                    for i, y in zip(cuales, ys):
                        r[i][n] = y
                    dice(f"{n}, {parte}: {len(cuales)} preguntas en {time.monotonic() - t:.0f} s, {esc.filas} a la vez; {sum(y['final'] != 'eog' for y in ys)} cortadas" + (f"; {ya} ya estaban contestadas de antes" if ya else ""))
            finally:
                esc.cerrar()
    if all(len({y["texto"] for y in x.values()}) == 1 for x in r):
        dice("OJO: todas han contestado lo mismo a todo")
    return [linea(f, x) for f, x in zip(filas, r)]


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--cabeza", type=Path, required=True)
    ap.add_argument("--azar", required=True)
    ap.add_argument("--salida", type=Path, required=True)
    ap.add_argument("--modelo", type=Path)
    ap.add_argument("--motor", default="", help="la carpeta de llama.cpp; si no se dice, LLAMA_DIR")
    ap.add_argument("--manifiesto", type=Path, required=True, help="la ficha del modelo: cómo se le pregunta y con qué acaba")
    ap.add_argument("--antes", type=Path, help="lo aprendido que usa la red, en el formato del motor; si falta, el modelo tal como es")
    ap.add_argument("--despues", type=Path, required=True, help="lo que ha aprendido la que se examina")
    ap.add_argument("--ia", type=Path, help="el fichero de la IA de la red, si no es la de siempre: dice qué practica")
    ap.add_argument("--aspirante", type=Path, help="el fichero de la aspirante que se examina")
    ap.add_argument("--suyo", type=Path, help="el modelo de la aspirante, si no es el de la red")
    ap.add_argument("--carrera", type=Path, help="con una aspirante: lo que ha aprendido esta semana la carrera de la red")
    ap.add_argument("--partida", type=Path, help="con una aspirante: lo ya aprendido de lo que partió ella; si falta, su modelo tal como es")
    ap.add_argument("--trabajo", type=Path, default=Path("examen-trabajo"))
    ap.add_argument("--filas", type=int, default=0, help="respuestas a la vez; 0: las que quepan")
    ap.add_argument("--estado-por", default="")
    ap.add_argument("--firma-por", default="", help=argparse.SUPPRESS)  # se lo dan a todos los programas de enseñar; aquí no se firma nada
    ap.add_argument("--cpu", action="store_true", help="sin tarjeta: solo para pruebas")
    ap.add_argument("--tope", type=int, default=TOPE, help="solo para pruebas: corta antes las respuestas")
    ap.add_argument("--conservar", action="store_true", help="lo contestado se queda hasta la semana siguiente, para los demás exámenes de esta")
    ap.add_argument("--inventar", default="", metavar="ANTES,DESPUES[,FABRICA,DESPUES]", help="solo para pruebas: sin modelo, con esa parte de aciertos; las dos últimas, en lo de fuera. Con «/», distinta cada semana")
    ap.add_argument("--inventar-aspirante", default="", metavar="[NOMBRE=]SUYA,RED,CARRERA,PARTIDA[,SUYA,RED][;…]", help="lo mismo en el examen de una aspirante; las dos últimas, en lo de fuera")
    a = ap.parse_args(argv)
    from enjambre.estado import Estado
    e, ini = Estado(a.estado_por), time.monotonic()
    fase = lambda que: e.fase("examinando", que)
    dice = lambda t: print(f"[{time.monotonic() - ini:6.0f} s] {t}", flush=True)
    primera = a.cabeza.read_bytes().rstrip(b"\n")
    cabeza = json.loads(primera)
    # También en las pruebas sin modelo: que esté todo lo que hará falta, y que sea lo que dice ser.
    man = json.loads(a.manifiesto.read_text(encoding="utf-8"))
    suyo = json.loads(json.loads(a.aspirante.read_bytes())["manifiesto"]) if a.aspirante else man
    if any(not x.get(k) for x in (man, suyo) for k in ("plantilla", "fin", "muestreo")) or any(f.open("rb").read(4) != b"GGUF" for f in (a.antes, a.despues, a.carrera, a.partida) if f):
        raise SystemExit("la ficha del modelo o lo aprendido no son lo que tienen que ser")
    if any(cabeza.get(k, "") != (sha256_fichero(f) if f else "") for k, f in (("ia", a.ia), ("aspirante", a.aspirante))):
        raise SystemExit("la IA que se examina, o la de la red, no es la que dice el encargo")
    fase("las preguntas")
    filas = las_de(cabeza, a.azar, a.ia, a.aspirante)
    dice(f"{len(filas)} preguntas de la ronda {cabeza['ronda']}, {cabeza.get('fuera', 0)} de ellas de lo que nadie practica")
    if a.motor:
        import os
        os.environ["LLAMA_DIR"] = a.motor
    if a.inventar or a.inventar_aspirante:
        ls = inventar(filas, cabeza, suerte_de(a.inventar_aspirante or "0.5,0.5,0.5,0.5" if a.aspirante else a.inventar or "0.5,0.5", cabeza))
    else:
        if not a.modelo:
            ap.error("hace falta --modelo")
        if a.aspirante:
            ias = {"red": Ia(a.modelo, man, a.antes, "la IA de la red"), "carrera": Ia(a.modelo, man, a.carrera, "lo que ha aprendido la red"),
                   "suya": Ia(a.suyo or a.modelo, suyo, a.despues, "la aspirante"), "partida": Ia(a.suyo or a.modelo, suyo, a.partida, "de lo que partió la aspirante"), "fabrica": Ia(a.suyo or a.modelo, suyo, None, "el modelo de la aspirante tal como es")}
        else:
            ias = {"fabrica": Ia(a.modelo, man, None, "el modelo de fábrica"), "antes": Ia(a.modelo, man, a.antes, "lo de antes"), "despues": Ia(a.modelo, man, a.despues, "lo que se ha aprendido")}
        ls = contestar({n: x for n, x in ias.items() if any(n in quienes(cabeza, f) for f in filas)}, cabeza, filas, a, dice, fase, a_medias(a.trabajo, a.azar.encode()))
    a.salida.parent.mkdir(parents=True, exist_ok=True)
    nuevo = a.salida.with_name(a.salida.name + ".nuevo")
    nuevo.write_bytes(primera + b"\n" + "".join(l + "\n" for l in ls).encode())
    nuevo.replace(a.salida)
    if not a.conservar:
        shutil.rmtree(a.trabajo / "examen-a-medias", ignore_errors=True)
    dice(f"examen acabado: {a.salida.stat().st_size / 1e6:.1f} MB")
    e.cerrar()
    return 0


if __name__ == "__main__":
    sys.exit(main())
