"""Construye el banco ES-1: ejercicios repetibles, con solución, corrector y procedencia de cada palabra.

  python -m banco.construir --cuantos 6000         -> datos/es-1/ (banco, manifiesto, contaminación, créditos)
  python -m banco.construir --muestra 1 --todas    -> enseña ejemplos por pantalla, sin guardar nada

El mismo código, las mismas instantáneas y las mismas frases dan siempre el mismo fichero, byte a byte.
"""

from __future__ import annotations

import argparse
import re
import subprocess
import sys
from collections import Counter
from functools import cache

from comun.aleatorio import Azar, semilla
from comun.ficheros import RAIZ, guardar_json, guardar_jsonl, guardar_texto, leer_json, linea_json, sha256_fichero, sha256_texto

from .creditos import creditos
from .familias import FAMILIAS, Repetir, Trozo
from .fechas import fechas
from .frases import Frases

PAQUETE = "ES-1"
VERSION = "1"
SALIDA = RAIZ / "datos" / "es-1"
FUENTES = leer_json(RAIZ / "banco" / "fuentes.json")
# Reparto por categorías, en partes de cien. Ninguna instrucción pasa de la cuarta parte del banco.
PESOS = {"calculo": 28, "listas": 24, "lengua": 18, "texto": 12, "datos": 12, "clasificar": 6}


# Todo lo que decide el texto de un ejercicio. Cambiar cualquier otra cosa no cambia el banco.
DECIDEN = ("banco/familias.py", "banco/construir.py", "banco/preparar.py", "banco/fuentes.json", "banco/frases_origen.jsonl", "banco/frases_es.jsonl", "banco/fechas.json",
           "comun/aleatorio.py")


@cache
def codigo_sha256() -> str:
    """Resumen del código que fabrica ejercicios y de los datos que usa."""
    fs = [RAIZ / f for f in DECIDEN if (RAIZ / f).exists()] + sorted((RAIZ / "banco" / "instantaneas").glob("*.json*"))
    return sha256_texto("\n".join(f"{f.relative_to(RAIZ)} {sha256_fichero(f)}" for f in fs))


def _origen(t: Trozo, frases) -> dict:
    f = FUENTES[t.fuente]
    o = {"fuente": t.fuente, "licencia": f["licencia"], "quien": f["quien"], "url": f["base"] + t.lugar.split("#")[0] if t.lugar else f["url"]}
    if t.lugar:
        o["lugar"] = t.lugar
    if t.frase:
        fr = frases[t.frase]
        o |= {"frase": t.frase, "sha256_origen": fr["sha256_origen"], "escrito": "antes de " + fechas().get(t.frase, {}).get("antes_de", "?")}
        if fr["traduccion"]:
            tr = fr["traduccion"]
            o["traduccion"] = {"quien": "modelo", "modelo_sha256": tr["modelo_sha256"], "motor": tr["motor"], "temperatura": tr["temperatura"],
                               "semilla": tr["semilla"], "revision_humana": tr["revision_humana"]}
    return o


def _partes(fam, datos, frases) -> list[Trozo]:
    if fam.frase:
        fr = frases[fam.frase]
        inst = Trozo(fr["es"], fr["fuente"], fr["lugar"], fam.frase)
    if isinstance(datos, dict) and "antes" in datos:
        return [*datos["antes"], inst, *datos["despues"]]
    if isinstance(datos, dict):
        t = fr["es"]
        for k, v in datos.items():
            t = t.replace("{" + k + "}", str(v).strip() if k == "op" else str(v))
        if re.search(r"\{[a-z_]+\}", t):
            raise RuntimeError(f"{fam.nombre}: quedan huecos sin rellenar")
        return [Trozo(t, fr["fuente"], fr["lugar"], fam.frase)]
    ds = [Trozo(datos)] if isinstance(datos, str) else list(datos)
    return [inst, Trozo("\n\n"), *ds] if fam.frase else ds


def fabricar(nombre: str, etiqueta: str, i: int, frases, nivel=1) -> dict:
    """El ejercicio número i de una familia para una etiqueta de azar (paquete o examen) y un nivel de dificultad."""
    fam = FAMILIAS[nombre]
    if nivel not in fam.niveles:
        raise ValueError(f"{nombre} no tiene el nivel {nivel}")
    for k in range(400):
        z = Azar("banco", etiqueta, nombre, VERSION, nivel, i, k)
        z.nivel = nivel
        try:
            datos, corrector, params = fam.f(z)
            break
        except Repetir:
            continue
    else:
        raise RuntimeError(f"{nombre}: no sale ningún ejercicio válido")
    partes = [t for t in _partes(fam, datos, frases) if t.texto]
    origenes: list[dict] = []
    trozos: list[list[int]] = []
    for t in partes:
        o = _origen(t, frases)
        if o not in origenes:
            origenes.append(o)
        j = origenes.index(o)
        if trozos and trozos[-1][1] == j:
            trozos[-1][0] += len(t.texto)
        else:
            trozos.append([len(t.texto), j])
    enunciado = "".join(t.texto for t in partes)
    return {
        "id": "es1-" + sha256_texto(linea_json([nombre, enunciado, corrector, params]))[:20],
        "familia": nombre, "idioma": "es", "enunciado": enunciado, "corrector": corrector, "parametros": params,
        "procedencia": {"paquete": PAQUETE, "generador": f"mejora/banco/familias.py#{nombre}", "codigo_sha256": codigo_sha256(),
                        "semilla": f"{etiqueta}/{nombre}/{VERSION}/{nivel}/{i}/{k}", "trozos": trozos, "origenes": origenes},
    }


def expandir(e: dict) -> dict:
    """Añade a cada trozo su texto y su origen, para comprobarlos."""
    pr, i, partes = e["procedencia"], 0, []
    for n, j in pr["trozos"]:
        partes.append({"texto": e["enunciado"][i:i + n], **pr["origenes"][j]})
        i += n
    return {**e, "procedencia": {**pr, "partes": partes}}


def apartado(e: dict) -> bool:
    """Uno de cada cuatro ejercicios posibles no se entrena nunca. Así quedan preguntas nuevas también en las familias
    pequeñas (hay pocos verbos) y se puede medir si el modelo aprende la regla o solo recuerda la respuesta."""
    return semilla("apartado/1", e["enunciado"])[0] < 64


def fabrica(nombres, etiqueta, frases, cuantos: dict[str, int], sobra=lambda e: ""):
    """Genera hasta tener los pedidos de cada familia, sin repetir y sin los que `sobra` rechaza (con su motivo)."""
    salen, vistos, fuera = [], set(), Counter()
    for n in nombres:
        i = hechos = seguidos = 0
        while hechos < cuantos[n] and seguidos < 300:
            ns = FAMILIAS[n].niveles  # los niveles se turnan: así hay de fáciles a difíciles
            e = fabricar(n, etiqueta, i, frases, ns[i % len(ns)])
            i += 1
            m = "repetido" if e["enunciado"] in vistos else "apartado" if apartado(e) else sobra(e)
            if m:
                fuera[m] += 1
                seguidos += 1
                continue
            seguidos = 0
            vistos.add(e["enunciado"])
            salen.append(e)
            hechos += 1
        if hechos < cuantos[n]:
            fuera["familia agotada"] += 1
    return salen, dict(fuera)


def reparto(nombres, total: int) -> dict[str, int]:
    """Reparte el total por categorías (PESOS) y, dentro de cada una, a partes iguales."""
    cats = Counter(FAMILIAS[n].categoria for n in nombres)
    suma = sum(PESOS[c] for c in cats)
    return {n: max(1, round(total * PESOS[FAMILIAS[n].categoria] / suma / cats[FAMILIAS[n].categoria])) for n in nombres}


def main(args=None) -> int:
    p = argparse.ArgumentParser(prog="python -m banco.construir")
    p.add_argument("--cuantos", type=int, default=6000)
    p.add_argument("--muestra", type=int, default=0, help="enseña n ejemplos por familia y no guarda nada")
    p.add_argument("--todas", action="store_true", help="con --muestra: también las familias reservadas para el examen")
    a = p.parse_args(args)
    from comun.correctores import canonica

    frases = Frases()
    listas = [n for n, f in FAMILIAS.items() if not f.frase or f.frase in frases]
    if a.muestra:
        from .loteria import resultado
        r = None if a.todas else resultado()
        for n in listas:
            if r is None or r.get(n) == "entrenar":
                for i in range(a.muestra):
                    e = fabricar(n, "muestra", i, frases)
                    print(f"--- {n}\n{e['enunciado']}\n   => {canonica(e)}")
        return 0
    from comun.contaminacion import Vigilante

    from .loteria import RUTA as LOTERIA
    from .loteria import resultado
    from .puerta import revisar_todo

    r = resultado()
    usar = [n for n in listas if r.get(n) == "entrenar"]
    if not usar:
        print("no hay familias de entrenamiento con frases aprobadas")
        return 1
    v = Vigilante.de_examenes()
    cuantos = reparto(usar, a.cuantos)
    ej, fuera = fabrica(usar, PAQUETE, frases, cuantos, v.motivo)
    ej.sort(key=lambda e: e["id"])
    traducen = {o["traduccion"]["modelo_sha256"] for e in ej for o in e["procedencia"]["origenes"] if "traduccion" in o}
    if len(traducen) > 1:
        print("BANCO RECHAZADO: las traducciones son de varios modelos; tienen que ser todas del modelo de la red:", traducen)
        return 1
    if mal := revisar_todo([expandir(e) for e in ej], frases):
        print("\n".join(mal[:40]))
        print(f"BANCO RECHAZADO: {len(mal)} problemas de procedencia")
        return 1
    prueba = v.prueba_de_fugas()
    if not prueba["bien"]:
        print("BANCO RECHAZADO: la prueba de fugas plantadas no ha pasado:", prueba)
        return 1
    guardar_jsonl(SALIDA / "banco.jsonl", ej)
    cont = {"examenes": v.resumen(), "prueba_de_fugas": prueba, "quitados": fuera}
    guardar_json(SALIDA / "contaminacion.json", cont)
    guardar_texto(SALIDA / "CREDITOS.md", creditos(ej))
    commit = subprocess.run(["git", "rev-parse", "HEAD"], cwd=RAIZ, capture_output=True, text=True).stdout.strip()
    guardar_json(SALIDA / "manifiesto.json", {
        "paquete": PAQUETE, "version": VERSION, "ejercicios": len(ej), "bytes": (SALIDA / "banco.jsonl").stat().st_size,
        "sha256": sha256_fichero(SALIDA / "banco.jsonl"), "codigo_sha256": codigo_sha256(), "commit_de_partida": commit,
        "por_familia": dict(sorted(Counter(e["familia"] for e in ej).items())),
        "por_categoria": dict(sorted(Counter(FAMILIAS[e["familia"]].categoria for e in ej).items())),
        "familias_solo_examen": sorted(n for n, x in r.items() if x == "examen"),
        "familias_sin_frase": sorted(set(FAMILIAS) - set(listas)),
        "loteria_sha256": sha256_fichero(LOTERIA), "contaminacion_sha256": sha256_fichero(SALIDA / "contaminacion.json"),
        "frases_es_sha256": sha256_fichero(RAIZ / "banco" / "frases_es.jsonl"),
        "traducido_por_sha256": min(traducen, default=""), "revision_humana_de_frases": "pendiente"})
    print(f"{len(ej)} ejercicios de {len(usar)} familias, {(SALIDA / 'banco.jsonl').stat().st_size / 1e6:.1f} MB; quitados: {fuera}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
