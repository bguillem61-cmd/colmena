"""El modelo grande contesta preguntas y guarda cada respuesta entera. No sabe las soluciones ni pone notas: eso se hace después, en otra máquina.

    python -m abierto.contestar_grande --base PESOS --manifiesto M.json --trabajos trabajos.json --salida R [--memoria-gb 40]
    python -m abierto.contestar_grande --base PESOS --manifiesto M.json --examen X --anadido A --salida R      el examen entero, si A es lo que se congeló

trabajos.json es una lista, y todos se hacen con el modelo cargado una sola vez:
    {"nombre": "base", "preguntas": ["examen.preguntas.jsonl"], "anadido": null, "delante": "", "pensar": false, "tope": 2048, "solo": 0}
`anadido`: carpeta en formato PEFT; sin ella contesta el de partida. `delante`: una frase que va antes de cada pregunta (el rival breve).
`pensar`: con el modo de pensar del modelo. Cada pregunta es {"id", "enunciado", "sistema"?, "letras"?}; con letras se elige la más probable.
Siempre sin azar. Si se corta, la misma orden sigue por donde iba.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import time
from pathlib import Path

from entrenar import formatos as fo
from entrenar.plantilla import Fichero, Plantilla, leer_manifiesto

from .escribir import Peticion

PIENSA, YA = "assistant\n<think>\n", "</think>"


def leer_preguntas(ficheros) -> dict[str, dict]:
    r = {}
    for f in ficheros:
        for x in fo.leer_jsonl(f):
            x = x.get("ej", {}) | {k: v for k, v in x.items() if k != "ej"}
            if r.setdefault(x["id"], x) is not x:
                raise SystemExit(f"la pregunta {x['id']} está dos veces")
    return r


def contestar(esc, fichero: Fichero, man: dict, trabajo: dict, salida: Path, de_cada=1024) -> dict:
    """Un trabajo. Deja salida/NOMBRE/respuestas.jsonl con {id, texto, final, fichas} y un resumen."""
    d = salida / trabajo["nombre"]
    d.mkdir(parents=True, exist_ok=True)
    f, preg = d / "respuestas.jsonl", leer_preguntas(trabajo["preguntas"])
    hechas = {x["id"] for x in fo.leer_jsonl(f)} if f.exists() else set()
    piensa, tope = bool(trabajo.get("pensar")), trabajo.get("tope") or 2048
    pl = Plantilla(man | ({"plantilla": man["plantilla"] | {"asistente": PIENSA}} if piensa else {}), fichero.fichas)
    delante, ids, no_leidas = trabajo.get("delante") or "", [], 0
    if trabajo.get("solo"):
        preg = dict(sorted(preg.items(), key=lambda x: hashlib.sha256(x[0].encode()).digest())[:trabajo["solo"]])  # unas cuantas, a suertes y siempre las mismas
    entradas = {}
    for q, x in preg.items():
        if q in hechas:
            continue
        try:
            entradas[q] = pl.entrada(x | {"enunciado": (delante + "\n\n" if delante else "") + x["enunciado"]})
            ids.append(q)
        except ValueError:  # lleva fichas reservadas: ninguna versión puede leerla
            no_leidas += 1
    t, fichas = time.time(), 0
    for i in range(0, len(ids), de_cada):
        parte = ids[i:i + de_cada]
        entre = {k: [fichero.fichas(l)[0] for l in preg[q]["letras"]] for k, q in enumerate(parte) if preg[q].get("letras")}
        ys = esc.escribir([Peticion(entradas[q], 0, azar=False, tope=1 if preg[q].get("letras") else preg[q].get("max") or tope) for q in parte], entre)
        with open(f, "a", encoding="utf-8") as g:
            for k, (q, y) in enumerate(zip(parte, ys)):
                texto = fichero.texto(y["f"])
                r = {"id": q, "texto": texto, "final": "eog" if k in entre else y["x"], "fichas": len(y["f"])}
                if piensa:  # la respuesta es lo que va detrás; si se cortó pensando, no hay respuesta
                    a, ya, b = texto.partition(YA)
                    r |= {"texto": b.strip() if ya else "", "pensado": len(fichero.fichas(a))}
                g.write(fo.linea(r) + "\n")
                fichas += len(y["f"])
        s = time.time() - t
        print(f"GRANDE: {trabajo['nombre']} {min(i + de_cada, len(ids))} de {len(ids)}, {fichas / max(1, s):.0f} fichas/s", flush=True)
    r = {"nombre": trabajo["nombre"], "preguntas": len(preg), "contestadas": len(ids) + len(hechas), "no_leidas": no_leidas, "fichas": fichas, "segundos": round(time.time() - t, 1),
         "sha256": fo.sha_fichero(f) if f.exists() else "", "trabajo": trabajo}
    fo.guardar_json(d / "resumen.json", r)
    return r


def del_examen(x: Path, anadido: Path, salida: Path) -> list[dict]:
    """Los trabajos de un examen de examen_grande.py. En X están las preguntas y congelado.json, que dice qué añadido vale: con otro, no se contesta nada."""
    h, dicho = fo.sha_fichero(anadido / "adapter_model.safetensors"), json.loads((x / "congelado.json").read_text(encoding="utf-8"))["resultados"]["ensenado"]
    if h != dicho:
        raise SystemExit(f"ese añadido no es el congelado: su sha256 es {h} y se publicó {dicho}")
    n, meta = "examen-grande", json.loads((x / "examen-grande.meta.json").read_text(encoding="utf-8"))
    todas = [x / f"{n}.preguntas.jsonl"]
    if (cif := x / f"{n}.publicas.preguntas.jsonl.cif").exists():  # son de otros autores: viajan cifradas
        from enjambre import bajar, ventana
        todas.append(salida / f"{n}.publicas.preguntas.jsonl")
        salida.mkdir(parents=True, exist_ok=True)
        todas[1].write_bytes(bajar.descifrar(cif.read_bytes(), ventana.invitacion()))
    for f in [*todas, x / f"{n}.breve.jsonl", x / f"{n}.pensando.jsonl"]:
        if fo.sha_fichero(f) != meta["ficheros"][f.name]["sha256"]:
            raise SystemExit(f"{f.name} no es el que se fabricó")
    todas = [str(f) for f in todas]
    return [{"nombre": "base", "preguntas": todas, "tope": 2048}, {"nombre": "ensenado", "preguntas": todas, "anadido": str(anadido), "tope": 2048},
            {"nombre": "base-breve", "preguntas": [str(x / f"{n}.breve.jsonl")], "tope": 2048},
            {"nombre": "base-pensando", "preguntas": [str(x / f"{n}.pensando.jsonl")], "pensar": True, "tope": 8192}]


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--base", required=True)
    p.add_argument("--manifiesto", required=True)
    q = p.add_mutually_exclusive_group(required=True)
    q.add_argument("--trabajos", type=Path)
    q.add_argument("--examen", type=Path)
    p.add_argument("--anadido", type=Path, help="con --examen, la carpeta de lo aprendido")
    p.add_argument("--salida", required=True, type=Path)
    p.add_argument("--memoria-gb", type=float, default=36.0)
    p.add_argument("--filas", type=int, default=320)
    p.add_argument("--opciones", default="{}", help="más opciones para vLLM, en JSON")
    a = p.parse_args()
    if a.examen and not a.anadido:
        p.error("con --examen hace falta --anadido")
    ts = del_examen(a.examen, a.anadido, a.salida) if a.examen else json.loads(a.trabajos.read_text(encoding="utf-8"))
    from safetensors.torch import load_file

    from .escribir_vllm import Escritor

    (man, _), fi = leer_manifiesto(a.manifiesto), Fichero(a.base)
    mayor = max(x.get("tope") or 2048 for x in ts)
    if any(x.get("pensar") for x in ts):  # para poder cerrar lo que piensa
        man = man | {"prohibidas": [f for f in man["prohibidas"] if f not in fi.t.encode(YA, add_special_tokens=False).ids and f != fi.t.token_to_id(YA)]}
    t0 = time.time()
    esc = Escritor(a.base, man, filas=a.filas, max_fichas=mayor, largo=mayor + 4096, memoria_gb=a.memoria_gb, **json.loads(a.opciones))
    print(f"GRANDE: vLLM listo en {time.time() - t0:.0f} s", flush=True)
    for x in ts:
        esc.poner(None if not x.get("anadido") else load_file(Path(x["anadido"]) / "adapter_model.safetensors"))
        print("GRANDE: " + json.dumps(contestar(esc, fi, man, x, a.salida), ensure_ascii=False)[:600], flush=True)
    esc.cerrar()
    print("GRANDE: CONTESTADO", flush=True)


if __name__ == "__main__":
    main()
