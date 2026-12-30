"""¿Ha mejorado el modelo grande? Lee las respuestas del examen y aplica las reglas de REGLAS-2.md. Nadie opina: sale «sí», «no» o «no se puede saber».

  python -m abierto.decidir_grande CARPETA [--pareja ANTES DESPUES]    escribe veredicto-grande.json e informe-grande.md en la carpeta
  python -m abierto.decidir_grande --congelar F.json                   resúmenes de las reglas y los programas, para publicarlos antes de entrenar

En la carpeta: examen-grande.jsonl y examen-grande.meta.json (los de examen_grande.py) y respuestas/VERSION/respuestas.jsonl, lo que deja
contestar_grande.py: {"id", "texto", "final": "eog|largo|bucle", "fichas"}. VERSION: base, base-breve y ensenado. Cualquier otra (por ejemplo, base-pensando)
sale en la tabla sin decidir nada. Con --pareja se compara además a otras dos, pregunta a pregunta. Si el examen es el de Qwen4 (examen_grande.py --para qwen4),
las dos son qwen4-antes y qwen4-despues, y se decide solo la regla 15.

Las notas no se leen de ningún sitio: se vuelven a poner aquí, desde los textos. Una respuesta cortada es un fallo.

El margen principal sale de las diferencias pregunta a pregunta: es la cuenta de McNemar con la aproximación normal, que con 1.500 preguntas vale de sobra. Se
usa porque la duda es si ESTE modelo acierta más en ESTAS tareas, y ahí la suerte está en qué preguntas han tocado. Al lado va otro que cuenta cada tarea como una
sola prueba: dice si cabría esperar lo mismo en otras tareas parecidas, es mucho más ancho porque son 8, y no decide.
"""

from __future__ import annotations

import argparse
import sys
import time
from collections import Counter, defaultdict
from fractions import Fraction as F
from pathlib import Path

from comun.ficheros import guardar_json, guardar_texto, leer_json, leer_jsonl, sha256_fichero
from veredicto.estadistica import fijo

from .cuentas import Margen, suelta

AQUI = Path(__file__).resolve().parent
R = leer_json(AQUI / "reglas-grande.json")
SI, NO, NADA = "sí", "no", "no se puede saber"
PARTES = {"P": "Lo practicado, con preguntas nuevas", "R": "Tareas reservadas, que nunca se practican", "E": "En español, tipos que nunca se practican", "N": "Públicas de español y conocimiento"}
BASE, BREVE, ENSENADO = "base", "base-breve", "ensenado"
QWEN4 = ("qwen4-antes", "qwen4-despues")


def pts(x, signo=True) -> str:
    return fijo(x, 1, 1, signo).replace(".", ",")


def entre(m: Margen | None, cola="0.025") -> str:
    return f"{pts(m.media)} puntos (de {pts(m.bajo(cola))} a {pts(m.alto(cola))})" if m else "sin datos"


# --- Leer las respuestas y ponerles nota ---

def bien(f: dict, texto: str, final: str) -> bool:
    """La nota de una respuesta, con el corrector que toca a cada parte del examen."""
    if f["b"] in "PR":
        from banco import gimnasio
        return gimnasio.acierta(f["ej"], texto, final)
    if f["b"] == "E":
        from proxima import correctores2
        return final == "eog" and correctores2.corregir(f["ej"], texto).robusta
    from veredicto import marcar
    return marcar.marcar(f["ej"], texto, final).laxo


def leer_version(ruta: Path, por_id: dict) -> tuple[dict, list[str]]:
    """({pregunta: {bien, cortada, fichas, etiqueta}}, problemas). Lo repetido, lo que es de otra pregunta y lo que tiene datos imposibles no se usa."""
    r, mal = {}, Counter()
    for x in leer_jsonl(ruta):
        try:
            f = por_id.get(x["id"])
            if f is None:
                mal["de otra pregunta"] += 1
            elif x["id"] in r:
                mal["repetidas"] += 1
            elif x["final"] not in ("eog", "largo", "bucle") or type(x["fichas"]) is not int or x["fichas"] < 0 or not isinstance(x["texto"], str):
                mal["con datos imposibles"] += 1
            else:
                r[x["id"]] = {"bien": bien(f, x["texto"], x["final"]), "cortada": x["final"] != "eog", "fichas": x["fichas"], "etiqueta": f["b"] not in "PR" or "</answer>" in x["texto"]}
        except (KeyError, TypeError):
            mal["mal escritas"] += 1
    return r, [f"respuestas {q}: {n}. No se han usado" for q, n in mal.items()]


def leer(carpeta: Path) -> dict:
    f = carpeta / "examen-grande.jsonl"
    por_id, meta, problemas = {x["id"]: x for x in leer_jsonl(f)}, leer_json(carpeta / "examen-grande.meta.json"), []
    if sha256_fichero(f) != meta["sha256"]:
        problemas.append("examen-grande.jsonl no es el que se fabricó")
    versiones = {}
    for d in sorted((carpeta / "respuestas").iterdir()):
        ruta = d / "respuestas.jsonl" if d.is_dir() else d
        if ruta.suffix == ".jsonl" and ruta.exists():
            v = d.name.removesuffix(".jsonl")
            versiones[v], p = leer_version(ruta, por_id)
            problemas += [f"{v}: {x}" for x in p]
    return {"por_id": por_id, "meta": meta, "versiones": versiones, "problemas": problemas}


# --- Comparar dos versiones con las mismas preguntas ---

def comparar(d: dict, antes: str, despues: str, parte: str) -> dict | None:
    """Diferencia (despues - antes) en puntos sobre 100, pregunta a pregunta, con sus márgenes. None si alguna no ha contestado esa parte.

    Si a una le faltan respuestas que la otra sí tiene, se cuentan de las dos maneras posibles, todas a favor y todas en contra: solo vale lo que salga igual de las dos."""
    a, b = d["versiones"].get(antes), d["versiones"].get(despues)
    qs = [q for q, f in sorted(d["por_id"].items()) if f["b"] == parte]
    if a is None or b is None or not any(q in a for q in qs) or not any(q in b for q in qs):
        return None
    las_dos, una = [q for q in qs if q in a and q in b], [q for q in qs if (q in a) != (q in b)]
    if len(las_dos) < 2:
        return None
    dif = {q: 100 * (b[q]["bien"] - a[q]["bien"]) for q in las_dos}
    # Lo que no se sabe de una pregunta a medias: el que falta pudo acertar o fallar.
    peor = [100 * ((b[q]["bien"] if q in b else 0) - (a[q]["bien"] if q in a else 1)) for q in una]
    mejor = [100 * ((b[q]["bien"] if q in b else 1) - (a[q]["bien"] if q in a else 0)) for q in una]
    por_tarea = defaultdict(list)
    for q, v in dif.items():
        por_tarea[d["por_id"][q]["t"]].append(v)
    enteras = [v for q, v in dif.items() if not a[q]["cortada"] and not b[q]["cortada"]]
    return {"preguntas": len(qs), "comparadas": len(las_dos), "faltan": len(una), "sin_contestar": len(qs) - len(las_dos) - len(una), "solo_antes": sum(v < 0 for v in dif.values()), "solo_despues": sum(v > 0 for v in dif.values()),
            "margen": suelta(list(dif.values())), "extremos": [suelta([*dif.values(), *x]) for x in (peor, mejor)] if una else [], "por_tarea": suelta([F(sum(v), len(v)) for v in por_tarea.values()]),
            "tareas": {t: F(sum(v), len(v)) for t, v in sorted(por_tarea.items())}, "sin_cortadas": F(sum(enteras), len(enteras)) if enteras else None}


def segun(c: dict | None, regla) -> str:
    """El fallo de una regla sobre una comparación. Con respuestas que faltan, solo si da lo mismo de las dos maneras; y nada, si no hay comparación."""
    if c is None:
        return NADA
    fallos = {regla(m) for m in [c["margen"], *c["extremos"]]}
    return fallos.pop() if len(fallos) == 1 else NADA


def mejora(m: Margen) -> str:
    minimo = F(R["mejora"]["puntos_min"])
    return SI if m.media >= minimo and m.bajo() > F(R["mejora"]["extremo_bajo_mayor_que"]) else NO if m.alto() < minimo else NADA


def no_empeora(m: Margen) -> str:
    limite = -F(R["publicas"]["baja_max"])
    return SI if m.bajo("0.05") > limite else NO if m.alto("0.05") < limite else NADA


def estudia(m: Margen) -> str:
    """Regla 15. Basta con que mejore, poco o mucho, sin que el margen toque el cero. «No» si los datos descartan que suba lo que se le pide al grande."""
    return SI if m.bajo() > 0 else NO if m.alto() < F(R["mejora"]["puntos_min"]) else NADA


def resumen(d: dict, v: str, parte: str) -> dict | None:
    """Siempre juntos: aciertos, cortadas y fichas por respuesta. sin_etiqueta: acabó, pero no puso la respuesta donde se pide."""
    xs = [x for q, x in d["versiones"][v].items() if d["por_id"][q]["b"] == parte]
    media = lambda ys: F(sum(ys), len(xs))
    return {"contestadas": len(xs), "aciertos": 100 * media(x["bien"] for x in xs), "cortadas": 100 * media(x["cortada"] for x in xs), "fichas": media(x["fichas"] for x in xs),
            "sin_etiqueta": 100 * media(not x["etiqueta"] and not x["cortada"] for x in xs)} if xs else None


def decidir_qwen4(d: dict) -> dict:
    c = comparar(d, *QWEN4, "P")
    falta = f" Faltan {c['faltan']} respuestas: se han contado de las dos maneras posibles." if c and c["faltan"] else ""
    return {"reglas": [{"regla": 15, "que": "¿Mejora Qwen4 al estudiar el cuaderno común?", "sale": segun(c, estudia),
                        "porque": f"cambia {entre(c['margen'])} en {c['comparadas']} preguntas nuevas; hace falta que suba y que el margen no toque el cero.{falta}" if c else "faltan las respuestas de antes o de después"}],
            "avisos": [], "contra_breve": None, "partes": {x: None for x in PARTES}, "parejas": {" → ".join(QWEN4): {"P": c} if c else {}}, "tablas": {x: {v: r for v in d["versiones"] if (r := resumen(d, v, x))} for x in PARTES}}


def decidir(d: dict, parejas=()) -> dict:
    if d["meta"].get("para") == "qwen4":
        return decidir_qwen4(d)
    p, breve, n = comparar(d, BASE, ENSENADO, "P"), comparar(d, BREVE, ENSENADO, "P"), comparar(d, BASE, ENSENADO, "N")
    falta = lambda c: f" Faltan {c['faltan']} respuestas de alguno de los dos: se han contado de las dos maneras posibles." if c and c["faltan"] else ""
    reglas = [{"regla": 1, "que": "¿Mejora el modelo grande al enseñarle?", "sale": segun(p, mejora),
               "porque": f"cambia {entre(p['margen'])} en {p['comparadas']} preguntas nuevas; hace falta que suba {R['mejora']['puntos_min']} o más y que el margen no toque el cero.{falta(p)}" if p else "faltan las respuestas del de partida o del enseñado"},
              {"regla": 2, "que": "¿Se queda igual en lo público de español y conocimiento?", "sale": segun(n, no_empeora),
               "porque": f"cambia {entre(n['margen'], '0.05')} en {n['comparadas']} preguntas; el límite es -{R['publicas']['baja_max']}.{falta(n)}" if n else "faltan respuestas a las preguntas públicas"}]
    avisos = []
    if p and p["margen"].alto() < 0:
        avisos.append("El modelo enseñado acierta MENOS que el de partida en lo que practicó.")
    if breve is None:
        avisos.append("Falta el de partida con la frase breve: no se sabe si la mejora es solo contestar más corto.")
    elif p and p["margen"].media > 0:
        sube = p["margen"].media - breve["margen"].media
        if breve["margen"].bajo() <= 0:
            avisos.append(f"La brevedad puede explicar la mejora: solo con pedirle pocas palabras, el de partida cambia unos {pts(sube)} puntos, y no está claro que el enseñado le gane: {entre(breve['margen'])}.")
        elif sube >= p["margen"].media / 2:
            avisos.append(f"La mitad o más de la mejora se consigue solo con pedirle pocas palabras al de partida ({pts(sube)} puntos), aunque el enseñado aún le saca {entre(breve['margen'])}.")
    if p and p["sin_cortadas"] is not None and p["margen"].media > 0 and p["sin_cortadas"] < p["margen"].media / 2:
        avisos.append(f"La mitad o más de la mejora viene de respuestas que se cortaban: donde ninguno se corta, el cambio es de {pts(p['sin_cortadas'])} puntos.")
    if p and (a := resumen(d, BASE, "P")) and (b := resumen(d, ENSENADO, "P")) and p["margen"].media > 0 and a["sin_etiqueta"] - b["sin_etiqueta"] >= p["margen"].media / 2:
        avisos.append(f"La mitad o más de la mejora puede ser solo poner la respuesta en su sitio: antes no lo hacía en el {pts(a['sin_etiqueta'], False)} % y ahora en el {pts(b['sin_etiqueta'], False)} %.")
    return {"reglas": reglas, "avisos": avisos, "contra_breve": breve, "partes": {x: comparar(d, BASE, ENSENADO, x) for x in PARTES}, "parejas": {f"{a} → {b}": {x: c for x in PARTES if (c := comparar(d, a, b, x))} for a, b in parejas},
            "tablas": {x: {v: r for v in d["versiones"] if (r := resumen(d, v, x))} for x in PARTES}}


# --- Escribir ---

def congelar() -> dict:
    from .examen_grande import codigo
    return {"hora": int(time.time()), "reglas": {f: sha256_fichero(AQUI / f) for f in ("REGLAS-2.md", "reglas-grande.json", "decidir_grande.py", "cuentas.py", "examen_grande.py", "rivales.json")}, "codigo": codigo(),
            "datos": {f: sha256_fichero(AQUI.parent / "datos" / "grande" / f) for f in ("elegidas.json", "practica.jsonl", "manifiesto.json")}, "pesos": sha256_fichero(AQUI.parent / "enjambre" / "pesos-qwen36-fp8.json")}


def tabla(cabeza: list[str], filas: list[list]) -> list[str]:
    return ["| " + " | ".join(cabeza) + " |", "|" + "---|" * len(cabeza), *("| " + " | ".join(map(str, f)) + " |" for f in filas), ""]


def _comparacion(c: dict | None) -> list[str]:
    if c is None:
        return ["Faltan respuestas para comparar.", ""]
    ls = [f"Del de partida al enseñado: **{entre(c['margen'])}**, en {c['comparadas']} preguntas. Solo acierta el de partida en {c['solo_antes']}; solo el enseñado, en {c['solo_despues']}."
          + (f" Contando cada una de las {len(c['tareas'])} tareas como una sola prueba: {entre(c['por_tarea'])}." if c["por_tarea"] else "")]
    ls += [f"Faltan {c['faltan']} respuestas de uno de los dos. Contadas todas en contra y todas a favor: {entre(c['extremos'][0])} y {entre(c['extremos'][1])}."] if c["faltan"] else []
    ls += [f"Hay {c['sin_contestar']} preguntas que no ha contestado ninguno de los dos."] if c["sin_contestar"] else []
    return [*ls, ""]


def informe(d: dict, x: dict) -> str:
    nombre, m = lambda v: R["versiones"].get(v, v), d["meta"]
    orden = lambda v: (list(R["versiones"]).index(v) if v in R["versiones"] else 9, v)
    de_qwen4 = m.get("para") == "qwen4"
    ls = [f"# {x['reglas'][0]['que']} {x['reglas'][0]['sale'].capitalize()}", ""]
    ls += ["**DATOS INVENTADOS.** Esto solo prueba el programa. No hay ningún resultado de verdad.", ""] if m.get("inventado") else ["**ENSAYO.** El examen se fabricó sin congelar antes lo aprendido, o no está entero.", ""] if m.get("ensayo") else []
    ls += ["## Datos que no cuadran", "", *(f"- {p}" for p in d["problemas"]), ""] if d["problemas"] else []
    ls += tabla(["Regla", "Pregunta", "Respuesta", "Por qué"], [[r["regla"], r["que"], f"**{r['sale']}**", r["porque"]] for r in x["reglas"]])
    ls += ["El margen es del 95 %.", ""] if de_qwen4 else ["En la regla 1 el margen es del 95 %. En la 2 se mira un solo lado, y su margen se escribe al 90 %.", ""]
    ls += [f"> **Aviso.** {a}\n" for a in x["avisos"]]
    if x["contra_breve"]:
        ls += [f"Contra el de partida con la frase breve, el enseñado cambia {entre(x['contra_breve']['margen'])}. No decide por sí solo.", ""]
    for p, titulo in PARTES.items():
        if x["tablas"][p]:
            ls += [f"## {titulo}", "", *tabla(["Versión", "Aciertos (%)", "Cortadas (%)", "Fichas por respuesta", *(["Sin poner la respuesta en su sitio (%)"] if p in "PR" else []), "Contestadas"],
                   [[nombre(v), pts(r["aciertos"], False), pts(r["cortadas"], False), fijo(r["fichas"], 0, 1), *([pts(r["sin_etiqueta"], False)] if p in "PR" else []), r["contestadas"]] for v, r in sorted(x["tablas"][p].items(), key=lambda y: orden(y[0]))])]
            ls += [] if de_qwen4 else _comparacion(x["partes"][p]) + ([] if p in "PN" else ["Se publica sin decidir nada.", ""])
            if p in "PRN" and (c := x["partes"][p]):
                ls += tabla(["Tarea", "Cambio en puntos"], [[t, pts(v)] for t, v in c["tareas"].items()])
    for n, cs in x["parejas"].items():
        if de_qwen4:
            ls += tabla(["Tarea", "Cambio en puntos"], [[t, pts(v)] for c in cs.values() for t, v in c["tareas"].items()])
            continue
        ls += [f"## Aparte: {n}", "", *(f"- {PARTES[p]}: {entre(c['margen'])}, en {c['comparadas']} preguntas." for p, c in cs.items()), ""]
    ls += ["## Para repetirlo", "", f"- Ronda {m['ronda']} de drand; examen, sha256 `{m['sha256']}`; tareas, sha256 `{m['tareas_sha256']}`", *(f"- {f}: `{sha256_fichero(AQUI / f)}`" for f in ("reglas-grande.json", "decidir_grande.py"))]
    return "\n".join(ls) + "\n"


def en_json(x):
    """Los márgenes, con seis decimales: lo que tiene que dar cualquiera que repita la cuenta."""
    if isinstance(x, Margen):
        return {"cambio": fijo(x.media, 6, 1), "margen_95": [fijo(x.bajo(), 6, 1), fijo(x.alto(), 6, 1)], "margen_90": [fijo(x.bajo("0.05"), 6, 1), fijo(x.alto("0.05"), 6, 1)]}
    if isinstance(x, F):
        return fijo(x, 6, 1)
    return {k: en_json(v) for k, v in x.items()} if isinstance(x, dict) else [en_json(v) for v in x] if isinstance(x, (list, tuple)) else x


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("carpeta", type=Path, nargs="?")
    ap.add_argument("--congelar", type=Path)
    ap.add_argument("--pareja", nargs=2, action="append", default=[], metavar=("ANTES", "DESPUES"))
    a = ap.parse_args(argv)
    if a.congelar:
        guardar_json(a.congelar, congelar())
        print("para publicar:", sha256_fichero(a.congelar))
        return 0
    if not a.carpeta:
        ap.error("hace falta la carpeta con el examen y las respuestas")
    d = leer(a.carpeta)
    x = decidir(d, a.pareja)
    guardar_texto(a.carpeta / "informe-grande.md", informe(d, x))
    guardar_json(a.carpeta / "veredicto-grande.json", en_json({"mejora": x["reglas"][0]["sale"], "inventado": bool(d["meta"].get("inventado")), "ensayo": bool(d["meta"].get("ensayo")), "problemas": d["problemas"], **x}))
    print(*(f"{r['que']} {r['sale'].upper()}: {r['porque']}" for r in x["reglas"]), *(f"AVISO: {t}" for t in [*x["avisos"], *d["problemas"]]), sep="\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
