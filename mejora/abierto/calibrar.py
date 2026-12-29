"""Qué tipos de ejercicio entran y con qué dificultad, según lo que acierta el modelo de partida sin entrenar.

  python -m abierto.calibrar preguntas --salida calibrar.jsonl              32 por tipo y nivel; las contesta el modelo de partida
  python -m abierto.calibrar otra --salida calibrar-2.jsonl                 32 más de los tipos con un solo nivel, para el corrector
  python -m abierto.calibrar revisar calibrar.jsonl respuestas.jsonl --otra calibrar-2.jsonl respuestas-2.jsonl --salida revisar.jsonl
  python -m abierto.calibrar elegir calibrar.jsonl respuestas.jsonl --otra calibrar-2.jsonl respuestas-2.jsonl --revisadas revisadas.jsonl
  python -m abierto.calibrar provisional                                    tipos.json sin medir, para ir probando programas

Entra un tipo si en algún nivel el modelo acierta entre el 15 y el 75 %. Se examina en el nivel más cercano al 45 % y se
practica en todos los que valen. Si falla casi todo o lo acierta casi todo, el tipo no puede enseñar diferencias.
El tope es de 1.024 fichas para todos, al practicar y al examinar. Con menos, el modelo de partida se corta tanto que
cualquier versión «mejoraría» solo por ser más breve. Aquí se apunta cuántas veces se corta con ese tope.

También se comprueba el corrector. `revisar` saca todas las respuestas que acaban bien, llevan dentro la solución y aun así están
marcadas «mal», más una muestra al azar de las demás. Quien las lee escribe en cada renglón su «juicio»: «bien» o «mal». Si en un
tipo el corrector se equivoca en más del 3 % de las respuestas, ese tipo queda fuera. En los tipos con un solo nivel hay 32 respuestas, y
un solo error ya sería el 3,1 %: por eso se les mide otra muestra y se decide con las dos. La otra muestra solo cuenta para el corrector,
no para los aciertos.

Ninguna de estas preguntas puede salir en un examen: las de tipos practicados son de las que se pueden practicar, y las de
tipos reservados son del hueco 0. Cada respuesta es un renglón {"q", "texto", "fichas", "fin"}, a temperatura 0 y con un tope de
1.024. fin: «eog» si acabó sola, «largo» si llegó al tope, «bucle» si se repetía.
"""

from __future__ import annotations

import argparse
import sys
from collections import Counter
from fractions import Fraction
from pathlib import Path

from comun.ficheros import guardar_json, guardar_jsonl, leer_jsonl, sha256_fichero

from . import examen_nuevo as ex

POR_NIVEL = 32
TOPE = 1024
ERROR_MAX = Fraction(3, 100)  # del corrector, en cada tipo
MUESTRA = {"sospechosas": 10**6, "mal": 2, "laxas": 1}
MINIMO = 24  # con menos respuestas que estas en un nivel, no se elige nada
GRUPOS_MIN = 25  # grupos de tipos reservados que hacen falta para poder decidir algo en ellos


def _banco():
    from veredicto.preguntas import BancoReal
    return BancoReal()


def lados(banco) -> dict:
    """{«practica» o «reservados»: {tipo: {categoria, grupo, niveles}}}, según el sorteo de tipos que ya está hecho."""
    from veredicto.sorteo import reparto_comprobado
    r, hay = reparto_comprobado(), banco.tipos()
    return {n: {t: {"categoria": x[0], "grupo": x[1], "niveles": list(banco.niveles(t))} for t, x in r[k].items() if t in hay} for n, k in (("practica", "practica"), ("reservados", "examen"))}


def preguntas(banco, por_nivel=POR_NIVEL) -> list[dict]:
    return _preguntas(lados(banco), por_nivel, "abierto/calibrar", "C")


def otra_muestra(banco, primeras: list[dict], por_nivel=POR_NIVEL) -> list[dict]:
    """Otras tantas de los tipos con un solo nivel, sin repetir ninguna de las primeras."""
    unos = {lado: {t: x for t, x in ts.items() if len(x["niveles"]) == 1} for lado, ts in lados(banco).items()}
    return _preguntas(unos, por_nivel, "abierto/calibrar/2", "D", {f["ej"]["enunciado"] for f in primeras})


def _preguntas(cuales: dict, por_nivel: int, etiqueta: str, letra: str, fuera=frozenset()) -> list[dict]:
    from banco.construir import apartado, fabricar
    filas = []
    for lado, tipos in cuales.items():
        for t, x in tipos.items():
            for v in x["niveles"]:
                vistos, i = set(), 0
                while len(vistos) < por_nivel and i < 60 * por_nivel:
                    e = fabricar(t, etiqueta, i, ex._frases(), v)
                    i += 1
                    if e["enunciado"] in vistos or e["enunciado"] in fuera or (apartado(e) if lado == "practica" else ex.hueco(e["enunciado"]) != 0):
                        continue
                    vistos.add(e["enunciado"])
                    filas.append({"q": f"{letra}-{t}-{v}-{len(vistos):02d}", "b": "P" if lado == "practica" else "H", "t": t, "c": x["categoria"], "g": x["grupo"], "n": v, "max": TOPE,
                                  "s": e["procedencia"]["semilla"], "ej": {k: e[k] for k in ("familia", "idioma", "enunciado", "corrector", "parametros")}})
    return filas


def medir(filas: list[dict], respuestas: list[dict]) -> dict:
    """{tipo: {nivel: {tope: [aciertos, cortadas, total]}}}. Una respuesta más larga que el tope se habría cortado, y no vale."""
    from veredicto import marcar
    from veredicto.bloques import TOPES
    r, por_q = {}, {f["q"]: f for f in filas}
    if len({x["q"] for x in respuestas}) != len(respuestas) or {x["q"] for x in respuestas} != set(por_q):
        raise SystemExit("las respuestas no son una por cada pregunta de calibrar")
    for x in respuestas:
        f = por_q[x["q"]]
        m = marcar.marcar(f["ej"], x["texto"], x["fin"])
        for tope in TOPES["HPV"]:
            corta = m.corte or x["fichas"] > tope
            c = r.setdefault(f["t"], {}).setdefault(str(f["n"]), {}).setdefault(str(tope), [0, 0, 0])
            for i, v in enumerate((m.laxo and not corta, corta, 1)):
                c[i] += v
    return r


def elegir(tipos: dict, medidas: dict, tope=TOPE) -> dict:
    """Aplica la regla. tipos: lo que devuelve lados()."""
    from veredicto.calibrar import MAXIMO, MINIMO as BAJO, elegir_nivel
    sale, corta = {}, {}
    for lado, ts in tipos.items():
        sale[lado], n = {}, [0, 0]
        for t, x in sorted(ts.items()):
            m = {v: c[str(tope)] for v, c in medidas.get(t, {}).items()}
            if set(m) != {str(v) for v in x["niveles"]} or min(c[2] for c in m.values()) < MINIMO:
                raise SystemExit(f"{t}: faltan respuestas de calibrar (al menos {MINIMO} en cada nivel)")
            nivel = elegir_nivel({v: [c[0], c[2]] for v, c in m.items()})
            if nivel:
                valen = [int(v) for v, c in sorted(m.items()) if BAJO <= Fraction(c[0], c[2]) <= MAXIMO]
                sale[lado][t] = {**x, "niveles": valen, "nivel": nivel, "acierto": f"{m[str(nivel)][0]}/{m[str(nivel)][2]}"}
                n = [n[0] + m[str(nivel)][1], n[1] + m[str(nivel)][2]]
        corta[lado] = n
    return {"tope": tope, "cortes": {k: f"{c}/{n}" for k, (c, n) in corta.items()}, **sale}


# --- Comprobar el corrector ---

def _pelado(t: str) -> str:
    """Solo palabras y números, sin los signos de los lados: «Da 4, no: 3,5.» -> «da 4 no 3.5»."""
    t = "".join(c if c.isalnum() or c in ",.-" else " " for c in t.casefold()).replace(",", ".")
    return " ".join(x for x in (x.strip(".-") for x in t.split()) if x)


def clases(filas: list[dict], respuestas: list[dict]) -> dict:
    """{tipo: {clase: [q]}} de las respuestas sin cortar. sospechosas: mal, pero la solución sale en el texto; mal: las demás malas;
    laxas: valen, aunque no con el formato exacto; exactas."""
    from comun.correctores import canonica
    from veredicto import marcar
    por_q, r = {f["q"]: f for f in filas}, {}
    for x in respuestas:
        f = por_q[x["q"]]
        m = marcar.marcar(f["ej"], x["texto"], x["fin"])
        if m.corte:
            continue
        sol = _pelado(canonica(f["ej"]))
        c = "exactas" if m.estricto else "laxas" if m.laxo else "sospechosas" if sol and f" {sol} " in f" {_pelado(x['texto'])} " else "mal"
        r.setdefault(f["t"], {}).setdefault(c, []).append(x["q"])
    return r


def para_revisar(filas: list[dict], respuestas: list[dict], por_clase=None) -> list[dict]:
    """Todas las sospechosas y, de cada tipo, 2 malas y 1 laxa al azar, mezcladas."""
    from comun.aleatorio import semilla
    from comun.correctores import canonica
    por_q, texto, r = {f["q"]: f for f in filas}, {x["q"]: x["texto"] for x in respuestas}, []
    for t, cs in clases(filas, respuestas).items():
        for c, n in (por_clase or MUESTRA).items():
            for q in sorted(cs.get(c, []), key=lambda q: semilla("abierto/revisar/1", q))[:n]:
                r.append({"q": q, "t": t, "clase": c, "enunciado": por_q[q]["ej"]["enunciado"], "solucion": canonica(por_q[q]["ej"]), "respuesta": texto[q], "juicio": ""})
    return r


def errores_del_corrector(filas: list[dict], respuestas: list[dict], revisadas: list[dict]) -> dict:
    """{tipo: parte de las respuestas en que el corrector se equivoca}. Lo visto en cada muestra se extiende a su clase entera."""
    cs, r = clases(filas, respuestas), {}
    if mal := [x["q"] for x in revisadas if x.get("juicio") not in ("bien", "mal")]:
        raise SystemExit(f"{len(mal)} respuestas sin juicio («bien» o «mal»), por ejemplo {mal[0]}")
    juicio = {x["q"]: x["juicio"] == "bien" for x in revisadas}
    for t, c in cs.items():
        falla = Fraction(0)
        for n, qs in c.items():
            vistas = [q for q in qs if q in juicio]
            if n == "sospechosas" and len(vistas) < len(qs) or n in ("mal", "laxas") and not vistas:
                raise SystemExit(f"{t}: faltan por leer respuestas «{n}»")
            if vistas:
                falla += Fraction(sum(juicio[q] != (n in ("laxas", "exactas")) for q in vistas), len(vistas)) * len(qs)
        r[t] = falla / sum(map(len, c.values()))
    return r


def con_huellas(d: dict, banco) -> dict:
    """Apunta la versión del banco y un resumen de ejercicios de cada tipo, para que se note si el banco cambia después."""
    from veredicto.calibrar import huellas
    ts = {t: x["niveles"] for k in ("practica", "reservados") for t, x in d[k].items()}
    return {**d, "codigo": ex.version_banco(), "huellas": {t: {"niveles": ts[t], "huella": h} for t, h in huellas(banco, ts).items()}}


def comprobar_banco(d: dict, banco=None) -> list[str]:
    """Tipos que ya no dan los mismos ejercicios que al calibrar."""
    from veredicto.calibrar import cambiados
    return cambiados(d["huellas"], banco or _banco())


def resumen(d: dict) -> str:
    g = len({x["grupo"] for x in d["reservados"].values()})
    return (f"entran {len(d['practica'])} tipos para practicar y {len(d['reservados'])} reservados en {g} grupos; tope {d['tope']} fichas; cortadas {d['cortes']}"
            + ("" if g >= GRUPOS_MIN else f"\nOJO: hacen falta {GRUPOS_MIN} grupos. En los tipos nunca practicados no se podrá decidir nada"))


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("orden", choices=["preguntas", "otra", "revisar", "elegir", "provisional"])
    ap.add_argument("ficheros", type=Path, nargs="*")
    ap.add_argument("--salida", type=Path)
    ap.add_argument("--por-nivel", type=int, default=POR_NIVEL)
    ap.add_argument("--otra", type=Path, nargs=2, metavar=("PREGUNTAS", "RESPUESTAS"), help="la otra muestra de los tipos con un solo nivel")
    ap.add_argument("--revisadas", type=Path, help="lo que sacó «revisar», con el juicio de quien lo leyó")
    a = ap.parse_args(argv)
    b = _banco()
    print(ex.cual_banco())
    if b.sin_terminar:
        print("tipos que hoy no dan ejercicios:", ", ".join(sorted(b.sin_terminar)))
    if a.orden in ("preguntas", "otra"):
        filas = preguntas(b, a.por_nivel)
        if a.orden == "otra":
            filas = otra_muestra(b, filas, a.por_nivel)
        salida = a.salida or Path("calibrar.jsonl")
        guardar_jsonl(salida, filas)
        guardar_jsonl(salida.with_suffix(".preguntas.jsonl"), ex.sin_solucion(filas))  # lo único que recibe la máquina que contesta
        n = Counter((f["t"], f["n"]) for f in filas)
        print(len(filas), "preguntas de", len(n), "tipos y niveles;", sum(x < a.por_nivel for x in n.values()), "con menos de", a.por_nivel, "|", sha256_fichero(salida)[:16])
        return 0
    def todo():
        """Preguntas y respuestas de la primera muestra y, si la hay, de la otra."""
        return [leer_jsonl(f) + (leer_jsonl(g) if a.otra else []) for f, g in zip(a.ficheros, a.otra or a.ficheros)]
    if a.orden == "revisar":
        filas, rs = todo()
        r = para_revisar(filas, rs)
        guardar_jsonl(a.salida or Path("revisar.jsonl"), r)
        print(len(r), "respuestas para leer:", dict(Counter(x["clase"] for x in r)), "de", dict(sum((Counter({c: len(q) for c, q in x.items()}) for x in clases(filas, rs).values()), Counter())), "sin cortar")
        return 0
    if a.orden == "provisional":
        d = {"provisional": True, "tope": TOPE, "cortes": {}, **{k: {t: {**x, "nivel": x["niveles"][len(x["niveles"]) // 2], "acierto": ""} for t, x in ts.items()} for k, ts in lados(b).items()}}
    else:
        if len(a.ficheros) != 2:
            ap.error("elegir necesita el fichero de preguntas y el de respuestas")
        if not a.revisadas:
            ap.error("elegir necesita --revisadas: antes hay que comprobar el corrector")
        filas, rs = leer_jsonl(a.ficheros[0]), leer_jsonl(a.ficheros[1])
        m, fallos = medir(filas, rs), errores_del_corrector(*todo(), leer_jsonl(a.revisadas))
        malos = {t: x for t, x in sorted(fallos.items()) if x > ERROR_MAX}
        n = Counter(f["t"] for f in todo()[0])
        if pocas := sorted(t for t in malos if n[t] < 2 * MINIMO):
            raise SystemExit(f"con tan pocas respuestas no se echa a nadie: mide la otra muestra (--otra) de {', '.join(pocas)}")
        print("fuera porque su corrector se equivoca más del 3 %:", ", ".join(f"{t} ({float(100 * x):.0f} %)" for t, x in malos.items()) or "ninguno")
        ls = {k: {t: x for t, x in ts.items() if t not in malos} for k, ts in lados(b).items()}
        d = {"provisional": False, "preguntas_sha256": sha256_fichero(a.ficheros[0]), "respuestas_sha256": sha256_fichero(a.ficheros[1]), "revisadas_sha256": sha256_fichero(a.revisadas),
             "otra_sha256": [sha256_fichero(f) for f in a.otra] if a.otra else None,
             **elegir(ls, m), "medidas": m, "corrector_se_equivoca": {t: f"{float(100 * x):.1f} %" for t, x in sorted(fallos.items()) if x}}
        fuera = {t: {v: "/".join(map(str, c[str(d["tope"])][::2])) for v, c in m[t].items()} for t in m if t not in d["practica"] and t not in d["reservados"]}
        print("fuera por el corrector o por acertar demasiado o demasiado poco:", "; ".join(f"{t} {x}" for t, x in sorted(fuera.items())) or "ninguno")
    d = con_huellas(d, b)
    guardar_json(a.salida or ex.TIPOS, d)
    print(resumen(d), "| sha256", sha256_fichero(a.salida or ex.TIPOS)[:16])
    return 0


if __name__ == "__main__":
    sys.exit(main())
