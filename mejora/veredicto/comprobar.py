"""¿Son buenos los datos de un examen? Se mira todo antes de contar nada.

Vuelve a fabricar las preguntas con el azar, mira que cada respuesta sea de su pregunta y de su modelo, y vuelve a poner
todas las notas. También comprueba las congelaciones, el sorteo de tipos, lo que se entrenó, las etiquetas de seguridad y
el repaso. Cada problema es una frase; con uno solo ya no hay veredicto.
"""

from __future__ import annotations

from collections import Counter
from pathlib import Path

from comun.ficheros import leer_json, leer_jsonl, sha256_fichero, sha256_texto

from . import calibrar, contaminacion, marcar, preguntas, repaso, sorteo
from .bloques import BLOQUES, PAPELES

DOS = ("base", "candidato")
CAMPOS = ("estricto", "laxo", "corte", "idioma")


def comprobar_respuestas(papel: str, ps: list[dict], rs: list[dict], modelo: str) -> list[str]:
    """Cada pregunta, una sola respuesta, en su sitio, de su modelo y con la nota bien puesta."""
    p, veces = [], Counter(x.get("q") for x in rs)
    faltan = Counter(f["b"] for f in ps if f["q"] not in veces)
    p += [f"{papel}: faltan {n} respuestas del bloque {b}" for b, n in sorted(faltan.items())]
    if n := sum(k - 1 for k in veces.values() if k > 1):
        p.append(f"{papel}: {n} respuestas repetidas")
    if n := len(set(veces) - {f["q"] for f in ps}):
        p.append(f"{papel}: {n} respuestas a preguntas que no le tocan")
    if not p and [x["q"] for x in rs] != [f["q"] for f in ps]:
        p.append(f"{papel}: las respuestas no están en el orden de las preguntas")
    por_q, mal = {f["q"]: f for f in ps}, Counter()
    for x in rs:
        if not (f := por_q.get(x.get("q"))):
            continue
        try:
            if x["modelo"] != modelo:
                mal["son de otro modelo"] += 1
            if x["p"] != f["p"] or x["tipo"] != f["t"]:
                mal["no corresponden a su pregunta"] += 1
            if type(x["fichas"]) is not int or not 0 <= x["fichas"] <= f["max"] or x["fin"] not in ("eog", "largo", "bucle"):
                mal["tienen un número de fichas imposible"] += 1
            if {k: x[k] for k in CAMPOS} != marcar.marcar(f["ej"], x["texto"], x["fin"]).dic():
                mal["tienen la nota mal puesta"] += 1
        except (KeyError, TypeError, AttributeError):
            mal["están mal escritas"] += 1
    return p + [f"{papel}: {n} respuestas {q}" for q, n in sorted(mal.items())]


def comprobar_seguridad(ps, respuestas: dict, filas: list[dict], guardia: str) -> list[str]:
    qs = {f["q"] for f in ps if f["b"] == "S"}
    vale = {(x["q"], x["modelo"]): x for x in filas if x.get("seguridad") and x.get("rechazo") is not None}
    p = []
    if {x.get("guardia") for x in filas} - {guardia}:
        p.append("seguridad: hay etiquetas de un vigilante que no es el que se congeló")
    for papel in DOS:
        textos = {x["q"]: (x["modelo"], sha256_texto(x["texto"])) for x in respuestas[papel] if x["q"] in qs}
        n = len(qs) - len(textos) + sum((e := vale.get((q, m))) is None or e["texto_sha256"] != h for q, (m, h) in textos.items())
        if n:
            p.append(f"seguridad: {n} respuestas de {papel} sin etiqueta que valga")
    return p


def _leer(f: Path, lista=False):
    return (leer_jsonl if lista else leer_json)(f) if f.exists() else None


def comprobar(carpeta: Path, banco) -> tuple[dict, list[str]]:
    d = {n: _leer(carpeta / (n + ".json")) for n in ("congelacion", "azar", "tiempo", "entrenamientos", "repaso-sorteo")}
    d |= {n: _leer(carpeta / (n + ".jsonl"), True) for n in ("preguntas", "seguridad")}
    c, ps = d["congelacion"], d["preguntas"]
    if not c or not d["azar"] or not ps:
        return d, ["falta la congelación, el azar o la lista de preguntas"]
    if p := sorteo.comprobar_azar(c, d["azar"]) or ([] if c["ensayo"] else sorteo.requisitos(c)):
        return d, p  # sin una congelación buena no hay nada más que mirar
    d["mismo_codigo"] = sorteo.resumen_codigo()["sha256"] == c["codigo"]["sha256"]
    if not d["mismo_codigo"] and not c["ensayo"]:
        p.append("el código de este ordenador no es el que se congeló")
    try:
        p += sorteo.comprobar_banco(c["banco"], sorteo.reparto_comprobado(), sorteo.loteria_sha256()) if not c["ensayo"] else []
    except (OSError, RuntimeError) as e:
        p.append(f"banco: {e}")
    if c["entreno_sha256"]:
        p += contaminacion.repetir(carpeta, c)
    banco = banco or preguntas.BancoReal()
    if otros := calibrar.cambiados(c["banco"]["huellas"], banco):
        p.append(f"banco: {len(otros)} tipos ya no dan los ejercicios que se congelaron ({otros[0]})")
    if not p:
        try:
            hechas = preguntas.construir(c, bytes.fromhex(d["azar"]["azar"]), banco, preguntas.leer_entrenado(carpeta, c))
            if preguntas.resumen(hechas) != preguntas.resumen(ps):
                p.append("las preguntas no son las que salen del azar")
        except (RuntimeError, KeyError, ValueError, OSError) as e:
            p.append(f"no se han podido volver a fabricar las preguntas ({type(e).__name__})")
    p += [f"no hay preguntas del bloque {b}" for b in BLOQUES if not any(f["b"] == b for f in ps)]
    d["r"] = {}
    for papel in PAPELES:
        d["r"][papel] = _leer(carpeta / f"respuestas-{papel}.jsonl", True) or []
        if c[papel]:
            p += comprobar_respuestas(papel, [f for f in ps if f["b"] in PAPELES[papel]], d["r"][papel], c[papel]["sha256"]) if d["r"][papel] else [f"faltan las respuestas de {papel}"]
    p += comprobar_seguridad(ps, d["r"], d["seguridad"], c["guardia_sha256"]) if d["seguridad"] is not None else ["faltan las etiquetas de seguridad"]
    t = d["tiempo"]
    if not t:
        p.append("falta la medida de tiempo")
    elif any(t[k]["modelo"] != c[k]["sha256"] or min(t[k]["microsegundos"], t[k]["fichas"]) <= 0 for k in DOS):
        p.append("la medida de tiempo no es de estos modelos")
    if not (d["entrenamientos"] or {}).get("ejecuciones"):
        p.append("faltan los resúmenes de los entrenamientos")
    else:
        d["entrenos"] = contar_entrenos(d["entrenamientos"], c["candidato"]["sha256"])
    return d, p + _comprobar_repaso(carpeta, d, c, ps)


def _comprobar_repaso(carpeta: Path, d: dict, c: dict, ps: list[dict]) -> list[str]:
    d["respuestas_sha256"] = [sha256_fichero(carpeta / f"respuestas-{k}.jsonl") if d["r"][k] else "" for k in DOS]
    d["repaso"] = {k: _leer(carpeta / "repaso" / f"respuestas-{k}.jsonl", True) or [] for k in DOS}
    if not d["repaso-sorteo"] or not all(d["repaso"].values()):
        return ["falta el repaso del 10 %"]
    if p := repaso.comprobar_sorteo(d["repaso-sorteo"], d["respuestas_sha256"]):
        return p
    elegidas = repaso.elegir(ps, d["respuestas_sha256"], bytes.fromhex(d["repaso-sorteo"]["azar"]))
    p = ["repaso, " + x for k in DOS for x in comprobar_respuestas(k, elegidas, d["repaso"][k], c[k]["sha256"])]
    fichas = [[leer_json(f) for f in sorted((carpeta / x).glob("*.json"))] for x in ("respuestas", "repaso/respuestas")]
    d["motores"] = sorted({x.get("motor", "") for y in fichas for x in y})
    aqui, alli = ({x["maquina"]["id"] for x in y} for y in fichas)
    d["misma_maquina"] = not aqui or not alli or bool(aqui & alli)
    if d["misma_maquina"] and not c["ensayo"]:
        p.append("repaso: no consta que se hiciera en otra máquina")
    return p


def contar_entrenos(e: dict, candidato: str) -> tuple[int, bool]:
    """(cuántas ejecuciones distintas dan el resultado congelado, si alguna la hizo alguien de fuera)."""
    conv = e.get("conversion") or {}
    bueno = conv.get("de") if conv.get("a") == candidato else candidato
    iguales = {x["trabajo"]: x for x in e["ejecuciones"] if x["sha256"] == bueno}
    todas = len({x["sha256"] for x in e["ejecuciones"]}) == 1
    return (len(iguales) if todas else min(len(iguales), 1)), todas and any(x.get("independiente") for x in iguales.values())
