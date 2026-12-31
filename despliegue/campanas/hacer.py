#!/usr/bin/env python3
"""Hace los dos ficheros de una campaña, los ejercicios que reparte la red: X.json y banco-X.jsonl. Siempre salen iguales.

  hacer.py BANCO --nombre "prueba cerrada" --salida despliegue/campanas/ensayo-cerrado [--familias a,b] [--de-cada 40] [--intentos 2] [--max-fichas 384]

De cada familia entran los ejercicios con el sha256 de su id más bajo: nadie los elige a mano. Quedan ordenados por id.

También vale la bolsa que practica el modelo grande (mejora/datos/grande/practica.jsonl): la familia es la tarea, y las soluciones no se reparten. Los últimos ejercicios de esa
bolsa no los practica nadie (`apartar`, en mejora/enjambre/mesa.py): con --quitar-ultimos se dejan fuera también aquí.
"""
import argparse, collections, hashlib, json, pathlib

RAIZ = pathlib.Path(__file__).resolve().parents[2]
sha = lambda b: hashlib.sha256(b).hexdigest()
REPARTE = ("id", "familia", "idioma", "sistema", "enunciado", "corrector", "parametros", "procedencia", "nunca_entrenar")  # lo que lee la red (interno/tipos, Ejercicio)


def hacer(banco, manifiesto, nombre, familias, de_cada, intentos, max_fichas):
    grupos = collections.defaultdict(list)
    for x in banco:
        x = {k: y for k, y in ({"familia": x["procedencia"].get("tarea")} | x).items() if k in REPARTE}
        if not familias or x["familia"] in familias:
            grupos[x["familia"]].append(x)
    if faltan := set(familias) - set(grupos):
        raise SystemExit("no hay ejercicios de: " + ", ".join(sorted(faltan)))
    l = [x for g in grupos.values() for x in sorted(g, key=lambda x: sha(x["id"].encode()))[:de_cada or None]]
    if len({x["id"] for x in l}) != len(l):
        raise SystemExit("hay ejercicios repetidos")
    b = "".join(json.dumps(x, ensure_ascii=False, sort_keys=True, separators=(",", ":")) + "\n" for x in sorted(l, key=lambda x: x["id"])).encode()
    c = {"v": 1, "nombre": nombre, "tipo": "intentos", "banco": sha(b), "n": len(l), "intentos": intentos, "max_fichas": max_fichas, "manifiesto": sha(manifiesto), "desde": 0}
    return (json.dumps(c, ensure_ascii=False, indent=1) + "\n").encode(), b


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("banco", type=pathlib.Path)
    ap.add_argument("--nombre", required=True)
    ap.add_argument("--salida", type=pathlib.Path, required=True)
    ap.add_argument("--familias", default="")
    ap.add_argument("--de-cada", type=int, default=0, help="cuántos de cada familia (normal: todos)")
    ap.add_argument("--intentos", type=int, default=4)
    ap.add_argument("--max-fichas", type=int, default=1024)
    ap.add_argument("--manifiesto", type=pathlib.Path, default=RAIZ / "spec/manifiestos/qwen3.6-35b-a3b-red-1.json")
    ap.add_argument("--quitar-ultimos", type=int, default=0)
    a = ap.parse_args()
    l = [json.loads(x) for x in a.banco.read_text().splitlines()]
    c, b = hacer(l[:len(l) - a.quitar_ultimos], a.manifiesto.read_bytes(), a.nombre, [x for x in a.familias.split(",") if x], a.de_cada, a.intentos, a.max_fichas)
    a.salida.with_suffix(".json").write_bytes(c)
    a.salida.with_name(f"banco-{a.salida.name}.jsonl").write_bytes(b)
    print(c.decode())
