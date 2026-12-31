"""Fabrica el examen del modelo grande con un número público que nadie conocía cuando se congeló lo aprendido.

  python -m abierto.examen_grande --congelado c.json --tareas tareas.json --salida examen-grande.jsonl      la ronda la fija la hora de lo congelado
  python -m abierto.examen_grande --para qwen4 --congelado c4.json --tareas tareas.json --salida examen-grande.jsonl   las 600 de Qwen4, con otra ronda
  python -m abierto.examen_grande --ronda R --tareas tareas.json --salida ensayo.jsonl                      un ensayo, con una ronda cualquiera
  python -m abierto.examen_grande --comprobar examen-grande.jsonl --tareas tareas.json          lo repite y dice si sale igual

Son 4.751 preguntas en cuatro partes. Todas las versiones contestan las mismas:
- P, 1.500 de las tareas practicadas (tareas.json). Salen del cuarto que nunca se practica y de unos huecos que el control no usa, así que no pueden
  repetir ni un ejercicio de práctica ni una pregunta de control: no hace falta comparar ficheros para saberlo (banco/gimnasio.py, `hueco`);
- R, 600 de las 12 tareas reservadas, que no se practican nunca, a partes iguales entre sus tres niveles;
- E, 360 en español: 4 de cada uno de los 90 tipos de proxima/. Los escribió Claude, así que solo valen para examinar;
- N, las 2.291 públicas de español y conocimiento de siempre. Son de otros autores: van en un fichero aparte que no se sube en claro.

Salen estos ficheros:
  examen-grande.jsonl                       con las soluciones. Se queda aquí hasta que todas las versiones hayan contestado
  examen-grande.preguntas.jsonl             P, R y E sin soluciones: esto se publica antes de contestar
  examen-grande.breve.jsonl                 P con la frase que pide pocas palabras (rivales.json) al final: para el rival «de partida, con frase breve»
  examen-grande.pensando.jsonl              200 de P sin tope propio: para el de partida en su modo de pensar, que necesita más sitio
  examen-grande.publicas.preguntas.jsonl    N sin soluciones
  examen-grande.meta.json                   ronda, firma y resúmenes de todo

Cada pregunta lleva id, enunciado, idioma, max (tope de fichas) y, si tocan, sistema y letras (se contesta con una sola). Es lo que lee contestar_grande.py.
"""

from __future__ import annotations

import argparse
import sys
import time
from collections import Counter
from pathlib import Path

from comun import azar_publico
from comun.aleatorio import semilla
from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, linea_json, sha256_fichero, sha256_texto

from banco import gimnasio as gim

from . import examen_nuevo as ex

RAIZ = Path(__file__).resolve().parent.parent
CUANTAS = {"P": 1500, "R": 600, "E": 360, "N": 2291}
CUANTAS_QWEN4 = {"P": 600, "R": 0, "E": 0, "N": 0}  # lo congelado, para Qwen4, es el cuaderno y el programa que estudia: de ahí sale todo lo que aprende
TOPE = 2048


def nivel_en_espanol(ficha: dict) -> int:
    """Un nivel más que el que le iba bien al modelo pequeño, si no se cortaba en él: al grande le resultan más fáciles. Del 4 al 6 son los mismos, sin explicar."""
    n = ficha["nivel"] or 2
    mas = ficha["niveles"].get(str(n + 1)) if n not in (3, 6) else None
    return n + 1 if mas and 10 * mas["cortadas"] < int(mas["aciertos"].split("/")[1]) else n


def en_espanol(azar: bytes, cuantas: int) -> list[dict]:
    """Las mismas de cada uno de los 90 tipos; si no sale justo, los primeros de la lista llevan una más."""
    from proxima import banco2
    from proxima.tipos import TIPOS
    fichas, vistos, r = leer_json(RAIZ / "proxima" / "seleccion.json"), set(), []
    for t, m in gim.por_igual(sorted(TIPOS), cuantas).items():
        n = nivel_en_espanol(fichas[t])
        for i in range(m):
            e = banco2.para_examen(t, f"grande/{azar.hex()}", i, n, vistos)
            r.append({"t": t, "g": TIPOS[t].grupo, "n": n, "ej": {k: e[k] for k in ("idioma", "enunciado", "corrector", "parametros", "nunca_entrenar")}})
    return r


def examen(azar: bytes, tareas: dict[str, list[int]], cuantas=None, procesos=2) -> list[dict]:
    """Todas las preguntas con sus soluciones. El número de cada una es sorteado: no dice de qué tipo es."""
    cuantas, etiqueta, filas = CUANTAS | (cuantas or {}), f"examen/{azar.hex()}", []
    del_gimnasio = lambda e: {"t": e["tipo"], "g": e["grupo"], "n": e["nivel"], "ej": e}
    partes = {"P": lambda n: map(del_gimnasio, gim.pedir(tareas, n, etiqueta, "examen", procesos)),
              "R": lambda n: map(del_gimnasio, gim.pedir({t: [1, 2, 3] for t in gim.RESERVADAS}, n, etiqueta, "reservadas", procesos)), "E": lambda n: en_espanol(azar, n)}
    for b, sacar in partes.items():
        fs = sorted(sacar(cuantas[b]) if cuantas[b] else [], key=lambda f: semilla("abierto/mezcla/1", azar, f["ej"]["enunciado"]))
        filas += [{"id": f"{b}-{i:04d}", "b": b, "max": TOPE, **f} for i, f in enumerate(fs, 1)]
    if cuantas["N"]:
        filas += [{"id": f["q"], **{k: f[k] for k in ("b", "t", "g", "n", "max", "letras") if k in f}, "ej": f["ej"] | {"nunca_entrenar": True}} for f in ex.publicas(azar)[:cuantas["N"]]]
    return filas


def sin_solucion(filas: list[dict]) -> list[dict]:
    """Lo único que reciben las máquinas que contestan."""
    return [{"id": f["id"], "enunciado": f["ej"]["enunciado"], "idioma": f["ej"]["idioma"], "max": f["max"], **{k: v for k, v in (("sistema", f["ej"].get("sistema")), ("letras", f.get("letras"))) if v}}
            for f in sorted(filas, key=lambda f: f["id"])]


def codigo() -> str:
    """Resumen de todo lo que fabrica y corrige, con la versión de la biblioteca."""
    fs = {f"{c}/{f.name}": f for c in ("banco", "comun", "proxima", "veredicto") for f in sorted((RAIZ / c).iterdir()) if f.suffix in (".py", ".json", ".jsonl", ".txt")}
    fs |= {f"abierto/{n}": RAIZ / "abierto" / n for n in ("examen_grande.py", "examen_nuevo.py", "rivales.json")}
    return sha256_texto(linea_json({"reasoning-gym": gim.VERSION, **{n: sha256_fichero(f) for n, f in sorted(fs.items())}}))


def escribir(salida: Path, filas: list[dict], meta: dict) -> dict:
    mias, suyas = [f for f in filas if f["b"] != "N"], [f for f in filas if f["b"] == "N"]
    unas = sorted((f for f in mias if f["b"] == "P"), key=lambda f: semilla("abierto/pensando/1", meta.get("azar", ""), f["id"]))[:200]
    ficheros = {"": filas, ".preguntas": sin_solucion(mias), ".breve": sin_solucion(ex.con_frase_breve(filas)), ".pensando": [{k: v for k, v in x.items() if k != "max"} for x in sin_solucion(unas)],
                **({".publicas.preguntas": sin_solucion(suyas)} if suyas else {})}
    huellas = {}
    for n, fs in ficheros.items():
        f = salida.with_suffix(f"{n}.jsonl")
        guardar_jsonl(f, fs)
        huellas[f.name] = {"preguntas": len(fs), "sha256": sha256_fichero(f)}
    m = meta | {"sha256": huellas[salida.name]["sha256"], "ficheros": huellas, "partes": dict(Counter(f["b"] for f in filas)), "tareas": {f"{t}/{n}": c for (t, n), c in sorted(Counter((f["t"], f["n"]) for f in filas if f["b"] in "PR").items())}}
    guardar_json(salida.with_suffix(".meta.json"), m)
    return m


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--ronda", type=int)
    ap.add_argument("--tareas", type=Path, required=True)
    ap.add_argument("--salida", type=Path)
    ap.add_argument("--congelado", type=Path, help="JSON con la «hora» y los resúmenes de lo ya congelado; sin él, es un ensayo")
    ap.add_argument("--semana-acaba", type=int, default=0, help="para la nota de una semana de la red: el segundo (Unix) en que acabó. Lo aprendido ya lo fija la cadena de su carrera, y las preguntas salen de la primera ronda de drand posterior: nadie la elige")
    ap.add_argument("--comprobar", type=Path)
    ap.add_argument("--para", choices=("grande", "qwen4"), default="grande")
    ap.add_argument("--procesos", type=int, default=2)
    ap.add_argument("--cuantas", default="", help="solo para ensayos, por ejemplo P=80,R=36,E=90,N=0")
    a = ap.parse_args(argv)
    tareas = gim.leer_tareas(a.tareas)
    if a.comprobar:
        m = leer_json(a.comprobar.with_suffix(".meta.json"))
        if azar_publico.comprobar(m["ronda"], bytes.fromhex(m["firma"])).hex() != m["azar"]:
            print("la firma de la ronda no vale")
            return 1
        if sha256_fichero(a.tareas) != m["tareas_sha256"]:
            print("esas no son las tareas con las que se hizo")
            return 1
        igual = sha256_fichero(a.comprobar) == m["sha256"] and examen(bytes.fromhex(m["azar"]), tareas, m["cuantas"], a.procesos) == leer_jsonl(a.comprobar)
        print("sale igual" if igual else "NO SALE IGUAL" + ("" if codigo() == m["codigo"] else ": el código es otro"))
        return 0 if igual else 1
    c = leer_json(a.congelado) if a.congelado else None
    if a.semana_acaba:
        if c or a.ronda:
            ap.error("con --semana-acaba, la ronda sale sola")
        a.para, a.ronda = "qwen4", azar_publico.ronda_en(a.semana_acaba) + 1
    if c and not a.ronda:  # la primera que cae 10 minutos después de congelar: nadie la elige
        a.ronda = azar_publico.ronda_en(c["hora"] + ex.ESPERA) + 1
        print(f"ronda {a.ronda}; faltan {max(0, azar_publico.instante(a.ronda) - time.time()):.0f} segundos", flush=True)
    if not (a.ronda and a.salida):
        ap.error("hacen falta --salida y --congelado (o --ronda, para un ensayo)")
    if c and azar_publico.instante(a.ronda) < c["hora"] + ex.ESPERA:
        raise SystemExit("esa ronda ya existía, o casi, cuando se congeló lo aprendido: hace falta una al menos 10 minutos posterior")
    azar, firma = azar_publico.pedir_ronda(a.ronda, esperar=True)
    suyas = CUANTAS_QWEN4 if a.para == "qwen4" else CUANTAS
    cuantas = suyas | {k: int(v) for k, v in (x.split("=") for x in a.cuantas.split(",") if x)}
    m = escribir(a.salida, examen(azar, tareas, cuantas, a.procesos),
                 {"v": 1, "ronda": a.ronda, "firma": firma.hex(), "azar": azar.hex(), "para": a.para, "ensayo": not (c or a.semana_acaba) or cuantas != suyas, **({"semana_acaba": a.semana_acaba} if a.semana_acaba else {}), "congelado_sha256": sha256_fichero(a.congelado) if c else None,
                  "tareas_sha256": sha256_fichero(a.tareas), "codigo": codigo(), "cuantas": cuantas})
    print(m["partes"], "" if not m["ensayo"] else "ENSAYO", *(f"\n  {n}: {x['preguntas']} preguntas, sha256 {x['sha256']}" for n, x in m["ficheros"].items()))
    return 0


if __name__ == "__main__":
    sys.exit(main())
