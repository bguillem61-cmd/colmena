"""Fabrica el examen de una repetición con un número público que nadie conocía cuando se congelaron los resultados.

  python -m abierto.examen_nuevo --ronda R --repeticion K --salida examen-K.jsonl [--tipos tipos.json] [--congelado c.json]
  python -m abierto.examen_nuevo --ronda R --publicas --salida publicas.jsonl
  python -m abierto.examen_nuevo --comprobar examen-K.jsonl                     lo repite y dice si sale igual

Cada examen lleva 1.960 preguntas de los tipos practicados (bloque P) y 1.500 de los reservados (bloque H). Ninguna puede
estar en la bolsa de práctica ni en otro examen, y no hace falta comparar ficheros para saberlo:
- el banco aparta uno de cada cuatro ejercicios posibles, que nunca se practica; P solo usa de esos;
- cada ejercicio posible cae, por su resumen, en un hueco del 0 al 9; el examen K solo usa los del hueco K. El hueco 0 es
  el de calibrar los tipos reservados.
Si un tipo tiene pocos ejercicios, los que falten se reparten entre los demás.

Salen tres ficheros. examen-K.jsonl lleva las soluciones y se queda aquí. examen-K.preguntas.jsonl es lo único que reciben las
máquinas que contestan: q (repetición, bloque y número), enunciado, idioma, max (tope de fichas) y, a veces, letras. Si trae «letras», se contesta
con una sola: la más probable de esas. Así nadie puede mirar la solución ni el tipo de ejercicio. examen-K.meta.json dice de
qué ronda sale y cómo repetirlo. Las preguntas públicas son de otros autores: ninguno de estos ficheros se sube al repositorio.

Hay dos copias más del bloque P, con los mismos números y las mismas soluciones:
- examen-K.breve.jsonl añade al final una frase que pide contestar con pocas palabras (rivales.json): es para el rival «modelo
  de partida con frase breve»;
- examen-K.otras.jsonl dice lo mismo con otras palabras (otras_frases.jsonl): es para ver si un método depende del texto exacto.

En examen-K.jsonl cada renglón tiene: q, b (bloque), t (tipo), c (categoría), g (grupo de tipos hermanos), n (nivel), max,
s (semilla que lo fabrica) y ej (enunciado, idioma, corrector y parametros).
"""

from __future__ import annotations

import argparse
import functools
import sys
from collections import Counter
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path

from comun import azar_publico
from comun.aleatorio import semilla
from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, linea_json, sha256_fichero, sha256_texto

AQUI = Path(__file__).resolve().parent
TIPOS = AQUI / "tipos.json"
CUANTAS = {"P": 1960, "H": 1500}
PUBLICAS = {"ifeval_es": 541, "mgsm_es": 250, "belebele_es": 900, "mmmlu_es": 600}
TOPES_PUBLICOS = {"ifeval_es": 2048, "mgsm_es": 1024}  # las otras dos se contestan con una letra
HUECOS = 10
AGOTADO = 1500  # rechazos seguidos para dar un tipo por agotado: con uno de cada 40 que vale, por azar no pasa
ESPERA = 600  # segundos entre congelar los resultados y la ronda


def hueco(enunciado: str) -> int:
    return int.from_bytes(semilla("abierto/hueco/1", enunciado)[:4], "big") % HUECOS


@functools.cache
def _frases():
    from banco.frases import Frases
    return Frases()


def sacar(tipo: str, nivel: int, etiqueta: str, cuantos: int, k: int, practicado: bool, desde=0, vistos=frozenset()) -> tuple[list[dict], int]:
    """Los siguientes ejercicios de un tipo que valen para el examen k, y por qué número va."""
    from banco.construir import apartado, fabricar
    r, vistos, i, seguidos = [], set(vistos), desde, 0
    while len(r) < cuantos and seguidos < AGOTADO:
        e = fabricar(tipo, etiqueta, i, _frases(), nivel)
        i += 1
        seguidos += 1
        if hueco(e["enunciado"]) == k and e["enunciado"] not in vistos and (not practicado or apartado(e)):
            vistos.add(e["enunciado"])
            r.append({**{x: e[x] for x in ("familia", "idioma", "enunciado", "corrector", "parametros")}, "semilla": e["procedencia"]["semilla"]})
            seguidos = 0
    return r, i


def _sacar(a):
    return sacar(*a)


def por_igual(claves: list[str], total: int) -> dict[str, int]:
    """Reparte a partes iguales; los que sobran, a los primeros de la lista."""
    return {c: total // len(claves) + (i < total % len(claves)) for i, c in enumerate(claves)}


def pedir(bloque: str, tipos: dict, total: int, azar: bytes, k: int, procesos=1) -> list[dict]:
    """total ejercicios de un bloque. P: lo mismo de cada tipo. H: lo mismo de cada grupo de hermanos, que es lo que cuenta en la regla."""
    if not tipos:
        raise ValueError(f"ningún tipo de ejercicio vale para el bloque {bloque}")
    al_azar = lambda xs: sorted(xs, key=lambda x: semilla("abierto/orden/1", azar, k, bloque, x))
    etiqueta, hechos, van, vivos = f"abierto/examen/{k}/{azar.hex()}", {t: [] for t in tipos}, dict.fromkeys(tipos, 0), set(tipos)
    grupos = {t: x["grupo"] if bloque == "H" else t for t, x in tipos.items()}
    while (falta := total - sum(map(len, hechos.values()))) > 0:
        if not vivos:
            raise RuntimeError(f"no quedan ejercicios nuevos para el bloque {bloque}: faltan {falta}")
        por_grupo, tareas = por_igual(al_azar({grupos[t] for t in vivos}), falta), []
        for g, n in por_grupo.items():
            for t, m in por_igual(al_azar({t for t in vivos if grupos[t] == g}), n).items():
                if m:
                    tareas.append((t, tipos[t]["nivel"], etiqueta, m, k, bloque == "P", van[t], frozenset(x["enunciado"] for x in hechos[t])))
        if procesos > 1 and len(tareas) > 4:
            with ProcessPoolExecutor(procesos) as grupo:
                salen = list(grupo.map(_sacar, tareas, chunksize=2))
        else:
            salen = map(_sacar, tareas)
        for (t, _, _, m, *_), (ejs, i) in zip(tareas, salen):
            hechos[t] += ejs
            van[t] = i
            if len(ejs) < m:
                vivos.discard(t)
    return [{"b": bloque, "t": t, "c": tipos[t]["categoria"], "g": tipos[t]["grupo"], "n": tipos[t]["nivel"], "ej": e} for t in sorted(tipos) for e in hechos[t]]


def examen(azar: bytes, k: int, tipos: dict, procesos=1, cuantas=None) -> list[dict]:
    """Las preguntas de la repetición k. tipos: lo que escribe calibrar.py."""
    if not 1 <= k < HUECOS:
        raise ValueError(f"la repetición va del 1 al {HUECOS - 1}")
    filas = [f for b, lado in (("P", "practica"), ("H", "reservados")) for f in pedir(b, tipos[lado], (cuantas or CUANTAS)[b], azar, k, procesos)]
    filas.sort(key=lambda f: semilla("abierto/mezcla/1", azar, f["ej"]["enunciado"]))  # mezcladas: ni el número ni el sitio dicen de qué tipo es
    for i, f in enumerate(filas, 1):
        f |= {"q": f"{k}-{f['b']}-{i:04d}", "max": tipos["tope"], "s": f["ej"].pop("semilla")}
    return filas


def publicas(azar: bytes) -> list[dict]:
    """Las 2.291 de «no pierde», una sola vez para todas las versiones: tres pruebas enteras y 600 sorteadas de MMMLU."""
    from veredicto import descargar, preguntas
    filas = []
    for c, n in PUBLICAS.items():
        for i in sorted(range(len(descargar.leer(c))), key=lambda i: semilla("abierto/publicas/1", azar, c, i))[:n]:
            e = preguntas._ejercicio(c, i, semilla("abierto/opciones/1", azar, c, i))
            f = {"q": f"N-{c}-{i:05d}", "b": "N", "t": c, "c": c, "g": c, "n": 1, "max": TOPES_PUBLICOS.get(c, 1), "s": f"{c}/{i}",
                 "ej": {x: e[x] for x in ("idioma", "enunciado", "corrector", "parametros")}}
            filas.append(f | ({"letras": e["parametros"]["letras"]} if e["corrector"] == "letra/1" else {}))
    return filas


def sin_solucion(filas: list[dict]) -> list[dict]:
    """Lo que reciben las máquinas que contestan."""
    r = [{"q": f["q"], "enunciado": f["ej"]["enunciado"], "idioma": f["ej"]["idioma"], "max": f["max"], **({"letras": f["letras"]} if "letras" in f else {})} for f in filas]
    return sorted(r, key=lambda x: x["q"])


def con_frase_breve(filas: list[dict]) -> list[dict]:
    frase = leer_json(AQUI / "rivales.json")["breve"]["texto"]
    return [{**f, "ej": {**f["ej"], "enunciado": f"{f['ej']['enunciado']}\n\n{frase}"}} for f in filas if f["b"] == "P"]


@functools.cache
def _otras_frases():
    f = _frases().__class__()
    for x in leer_jsonl(AQUI / "otras_frases.jsonl"):
        if x["id"] in f:
            f.todas[x["id"]] = {**f.todas[x["id"]], "es": x["es"]}
    return f


def con_otras_frases(filas: list[dict]) -> list[dict]:
    """El mismo ejercicio, fabricado con la misma semilla y otra traducción de la instrucción. Si el banco no la tiene, se queda fuera."""
    from banco.construir import fabricar
    from banco.familias import FAMILIAS
    r, con = [], {x["id"] for x in leer_jsonl(AQUI / "otras_frases.jsonl")}
    for f in filas:
        if f["b"] != "P" or FAMILIAS[f["t"]].frase not in con:
            continue
        etiqueta, _, _, _, i, _ = f["s"].rsplit("/", 5)
        e = fabricar(f["t"], etiqueta, int(i), _otras_frases(), f["n"])
        if e["parametros"] != f["ej"]["parametros"]:
            raise RuntimeError(f"{f['q']}: con otras palabras sale otro ejercicio")
        r.append({**f, "ej": {**f["ej"], "enunciado": e["enunciado"]}})
    return r


def ficheros_en_uso() -> dict[str, str]:
    """sha256 de todo lo que fabrica y corrige. Mira los ficheros que se han cargado de verdad: el banco cerrado, si se usa ese."""
    import banco
    import comun
    import veredicto
    dentro = lambda m: Path(m.__file__).resolve().parent
    fs = {f"{m.__name__}/{f.relative_to(dentro(m)).as_posix()}": f for m in (banco, comun) for f in sorted(dentro(m).rglob("*"))
          if f.is_file() and f.suffix in (".py", ".json", ".jsonl", ".txt", ".gz", ".tsv", ".csv") and not {"__pycache__", "pruebas"} & set(f.parts)}
    fs |= {f"veredicto/{n}": dentro(veredicto) / n for n in ("marcar.py", "instrucciones.py", "idioma.py", "preguntas.py", "descargar.py", "publicos.json", "contaminacion.py")}
    fs |= {f"abierto/{n}": AQUI / n for n in ("examen_nuevo.py", "calibrar.py", "bolsa.py", "otras_frases.jsonl", "rivales.json")}
    return {n: sha256_fichero(f) for n, f in sorted(fs.items())}


@functools.cache
def version_banco() -> str:
    return sha256_texto(linea_json(ficheros_en_uso()))


def cual_banco() -> str:
    import banco
    return f"banco usado: {Path(banco.__file__).resolve().parent}, versión {version_banco()[:16]}"


def fabricar_todo(meta: dict, tipos: dict | None, procesos=1) -> list[dict]:
    return publicas(bytes.fromhex(meta["azar"])) if meta["repeticion"] is None else examen(bytes.fromhex(meta["azar"]), meta["repeticion"], tipos, procesos, meta["cuantas"])


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--ronda", type=int)
    ap.add_argument("--repeticion", type=int)
    ap.add_argument("--publicas", action="store_true")
    ap.add_argument("--salida", type=Path)
    ap.add_argument("--tipos", type=Path, default=TIPOS)
    ap.add_argument("--congelado", type=Path, help="JSON con la «hora» y los resúmenes de los resultados ya congelados; sin él, es un ensayo")
    ap.add_argument("--comprobar", type=Path)
    ap.add_argument("--procesos", type=int, default=4)
    ap.add_argument("--cuantas", help="solo para ensayos, por ejemplo P=98,H=84")
    a = ap.parse_args(argv)
    if a.comprobar:
        m = leer_json(a.comprobar.with_suffix(".meta.json"))
        if azar_publico.comprobar(m["ronda"], bytes.fromhex(m["firma"])).hex() != m["azar"]:
            print("la firma de la ronda no vale")
            return 1
        tipos = None if m["repeticion"] is None else leer_json(a.tipos)
        igual = sha256_fichero(a.comprobar) == m["sha256"] and fabricar_todo(m, tipos, a.procesos) == leer_jsonl(a.comprobar)
        print("sale igual" if igual else "NO SALE IGUAL" + ("" if version_banco() == m["codigo"] else ": el banco o el código son otros"))
        return 0 if igual else 1
    if not (a.ronda and a.salida and (a.publicas or a.repeticion)):
        ap.error("hacen falta --ronda, --salida y --repeticion (o --publicas)")
    c = leer_json(a.congelado) if a.congelado else None
    if c and azar_publico.instante(a.ronda) < c["hora"] + ESPERA:
        raise SystemExit("esa ronda ya existía, o casi, cuando se congelaron los resultados: hace falta una al menos 10 minutos posterior")
    print(cual_banco())
    if not a.publicas:
        from .calibrar import comprobar_banco
        if otros := comprobar_banco(leer_json(a.tipos)):
            raise SystemExit(f"el banco no es el de la lista de tipos: han cambiado {', '.join(otros[:5])}")
    azar, firma = azar_publico.pedir_ronda(a.ronda, esperar=True)
    m = {"v": 1, "ronda": a.ronda, "firma": firma.hex(), "azar": azar.hex(), "repeticion": None if a.publicas else a.repeticion, "ensayo": c is None,
         "congelado_sha256": sha256_fichero(a.congelado) if c else None, "tipos_sha256": None if a.publicas else sha256_fichero(a.tipos), "codigo": version_banco(),
         "cuantas": {k: int(v) for k, v in (x.split("=") for x in a.cuantas.split(","))} if a.cuantas else CUANTAS}
    filas = fabricar_todo(m, None if a.publicas else leer_json(a.tipos), a.procesos)
    guardar_jsonl(a.salida, filas)
    solo = a.salida.with_suffix(".preguntas.jsonl")
    guardar_jsonl(solo, sin_solucion(filas))
    copias = {} if a.publicas else {"breve": con_frase_breve(filas), "otras": con_otras_frases(filas)}
    for n, fs in copias.items():
        guardar_jsonl(a.salida.with_suffix(f".{n}.jsonl"), sin_solucion(fs))
    guardar_json(a.salida.with_suffix(".meta.json"), m | {"sha256": sha256_fichero(a.salida), "preguntas_sha256": sha256_fichero(solo),
                                                    "copias": {n: {"preguntas": len(fs), "sha256": sha256_fichero(a.salida.with_suffix(f".{n}.jsonl"))} for n, fs in copias.items()}, "preguntas": dict(Counter(f["b"] for f in filas)), "tipos": dict(Counter(f["t"] for f in filas))})
    print(len(filas), "preguntas", dict(Counter(f["b"] for f in filas)), "sha256", sha256_fichero(a.salida)[:16])
    return 0


if __name__ == "__main__":
    sys.exit(main())
