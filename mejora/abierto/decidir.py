"""Lee las respuestas guardadas y aplica las reglas de REGLAS.md. Nadie opina: cada regla da «sí», «no» o «no se puede decidir».

  python -m abierto.decidir CARPETA            escribe veredicto.json e informe.md en la carpeta
  python -m abierto.decidir --congelar F.json  resúmenes de las reglas, el banco y los programas, para publicarlos antes de empezar

En la carpeta:
  examen-K.jsonl y publicas.jsonl      los de examen_nuevo.py, con sus soluciones
  respuestas/K-VERSION/                K es la repetición. Lo que dejan examen.py y grande.py: respuestas.jsonl (a = 0, temperatura 0) y,
                                       si se pidieron, votos.jsonl (a = 1, 2, 3…). También vale un solo fichero, K-VERSION.jsonl
  respuestas/publicas-base/ y respuestas/publicas-red4-K/
  hechos.json                          lo que no son respuestas, medido y copiado de los registros. Lo que falte sale «sin medir»:
      {"velocidad": {"escribe": 3100},                               fichas por segundo de una tarjeta
       "metodos": {"aprender": {"coste_por_pregunta": 1, "trafico_mb": 60, "sencillez": 2}, …},      menos es mejor en los tres
       "entrar_salir": [{"paro_max_minutos": 1.2, "aporta_en_minutos": 3, "trozos_perdidos": 1, "mismo_sha256": true,
                         "pagado_igual_que_aceptado": true}],        uno por cada vez que se hizo
       "mentiroso": {"repaso": 0.1, "pagado_falso": 0, "trozos_falsos": 11, "honrados_acusados": 0, "marca": [3, 300]},
       "sin_defensas": {"marca": [270, 300]}}                        marca: respuestas que la llevan, y de cuántas
VERSION: base, base-breve, base-otras, red1, red2, red4, sola, control, cambios, mentiroso, sin-defensas y, en la prueba pequeña,
metodo-NOMBRE. Las notas no se leen de ningún sitio: se vuelven a poner aquí, con los correctores del banco.
"""

from __future__ import annotations

import argparse
import sys
import time
from collections import Counter, defaultdict
from fractions import Fraction as F
from pathlib import Path

from comun.ficheros import guardar_json, guardar_texto, leer_json, leer_jsonl, sha256_fichero
from veredicto import marcar
from veredicto.estadistica import fijo

from . import examen_nuevo as ex
from .cuentas import Margen, Tabla, cruzado, en_comun, suelta
from .voto import opinion

AQUI = Path(__file__).resolve().parent
R = leer_json(AQUI / "reglas.json")
SI, NO, NADA = "sí", "no", "no se puede decidir"
CLARO, CONSERVA, NO_PIERDE = F(R["claramente"]), F(R["conserva"]), F(R["no_pierde"])
RED = ("red1", "red2", "red4", "sola")
NOMBRES = {"base": "modelo de partida", "base-breve": "modelo de partida con frase breve", "base-otras": "modelo de partida, otras palabras", "red1": "red de 1", "red2": "red de 2", "red4": "red de 4",
           "sola": "máquina sola", "control": "control: 1 equipo con la tasa de 4", "cambios": "red de 4 con entradas y salidas", "mentiroso": "red de 4 con un mentiroso", "sin-defensas": "mentiroso, sin defensas"}


def pts(x, signo=True) -> str:
    return fijo(x, 1, 1, signo).replace(".", ",")


def entre(m: Margen, cola="0.025") -> str:
    return f"{pts(m.media)} puntos (de {pts(m.bajo(cola))} a {pts(m.alto(cola))})"


def nombre(v: str) -> str:
    return NOMBRES.get(v) or v.replace("metodo-", "").replace("-otras", ", otras palabras")


# --- Leer y poner notas ---

def leer_version(ruta: Path, por_q: dict, unas: set) -> tuple[list[dict], list[str]]:
    """Respuestas con su nota. unas: las preguntas que tiene que haber contestado a temperatura 0."""
    filas, mal, vistas = [], Counter(), set()
    for x in (x for f in ([ruta] if ruta.is_file() else [ruta / n for n in ("respuestas.jsonl", "votos.jsonl") if (ruta / n).exists()]) for x in leer_jsonl(f)):
        try:
            f, v = por_q.get(x["q"]), x.get("a", x.get("v", 0))
            if f is None or (x["q"], v) in vistas or type(x["fichas"]) is not int or not 0 <= x["fichas"] <= f["max"] or x["fin"] not in ("eog", "largo", "bucle"):
                mal["repetidas, de otra pregunta o con datos imposibles"] += 1
                continue
            vistas.add((x["q"], v))
            m = marcar.marcar(f["ej"], x["texto"], x["fin"])
            filas.append({"q": x["q"], "v": v, "bien": m.laxo, "estricta": m.estricto, "corte": m.corte, "idioma": m.idioma, "fichas": x["fichas"], "dice": None if m.laxo or m.corte or v == 0 else opinion(f["ej"], x["texto"])})
        except (KeyError, TypeError, AttributeError):
            mal["mal escritas"] += 1
    p = [f"{ruta.name}: {n} respuestas {q}" for q, n in mal.items()]
    if faltan := len({q for q in unas if (q, 0) not in vistas}):
        p.append(f"{ruta.name}: faltan {faltan} respuestas")
    return filas, p


def voto(muestras: list[dict]) -> F:
    """Acierto de quedarse con la respuesta más repetida. Los empates se deciden a suertes: vale la parte que toca.

    Las buenas dicen todas lo mismo. De las malas, voto.opinion saca qué dicen; las cortadas o sin resultado no votan.
    """
    malas = Counter(x["dice"] for x in muestras if x["dice"] is not None)
    bien, n = sum(x["bien"] for x in muestras), max(malas.values(), default=0)
    return F(0) if bien < n or not bien else F(1) if bien > n else F(1, 1 + sum(c == n for c in malas.values()))


def media(xs) -> F:
    xs = list(xs)
    return sum(map(F, xs), F(0)) / len(xs)


def resumir(filas: list[dict], por_q: dict) -> dict:
    """De las respuestas a las notas, en puntos sobre 100."""
    t0 = [x for x in filas if x["v"] == 0]
    P, H = ([x for x in t0 if por_q[x["q"]]["b"] == b] for b in "PH")
    grupos = defaultdict(list)
    for x in H:
        grupos[por_q[x["q"]]["g"]].append(x["bien"])
    r = {"P": 100 * media(x["bien"] for x in P), "P_por_q": {x["q"]: x["bien"] for x in P}, "estricta": 100 * media(x["estricta"] for x in P), "cortadas": 100 * media(x["corte"] for x in P),
         "fichas": media(x["fichas"] for x in P), "idioma": 100 * media(x["idioma"] for x in P), "H": {g: 100 * media(v) for g, v in grupos.items()}, "votos": {}}
    muestras = defaultdict(list)
    for x in sorted((x for x in filas if x["v"] > 0 and por_q[x["q"]]["b"] == "P"), key=lambda x: x["v"]):
        muestras[x["q"]].append(x)
    for n in range(1, max(map(len, muestras.values()), default=0) + 1):
        d = {q: voto(xs[:n]) for q, xs in muestras.items() if len(xs) >= n}
        r["votos"][n] = {"preguntas": len(d), "nota": 100 * media(d.values()), "uno": 100 * media(r["P_por_q"][q] for q in d), "todas": len(d) == len(P),
                         "fichas": media(sum(x["fichas"] for x in muestras[q][:n]) for q in d)}
    return r


def leer(carpeta: Path) -> dict:
    d = {"notas": {}, "problemas": [], "examenes": {}, "publicas": None, "hechos": leer_json(carpeta / "hechos.json") if (carpeta / "hechos.json").exists() else {}}
    por_k = {}
    for f in sorted(carpeta.glob("examen-?.jsonl")):
        k = int(f.stem.split("-")[1])
        por_k[k] = {x["q"]: x for x in leer_jsonl(f)}
        m = leer_json(f.with_suffix(".meta.json"))
        d["examenes"][k] = m
        if sha256_fichero(f) != m["sha256"]:
            d["problemas"].append(f"{f.name}: no es el que se fabricó")
    for f in sorted((carpeta / "respuestas").glob("?-*")):
        k, v = f.name.removesuffix(".jsonl").split("-", 1)
        if int(k) not in por_k:
            d["problemas"].append(f"{f.name}: no hay examen {k}")
            continue
        por_q = por_k[int(k)]
        P, H = ({q for q, x in por_q.items() if x["b"] == b} for b in "PH")
        if v.endswith("-otras"):
            P = {x["q"] for x in leer_jsonl(carpeta / f"examen-{k}.otras.jsonl")}
        filas, p = leer_version(f, por_q, P)
        if con_h := {x["q"] for x in filas} & H:  # los tipos reservados son opcionales, pero todos o ninguno
            p += [f"{f.name}: faltan {len(H - con_h)} respuestas de los tipos reservados"] if H - con_h else []
        d["problemas"] += p
        if not p:
            d["notas"][v, int(k)] = resumir(filas, por_q)
    if (carpeta / "publicas.jsonl").exists():
        por_q, d["publicas"] = {x["q"]: x for x in leer_jsonl(carpeta / "publicas.jsonl")}, {}
        for f in sorted((carpeta / "respuestas").glob("publicas-*")):
            filas, p = leer_version(f, por_q, set(por_q))
            d["problemas"] += p
            if not p:
                d["publicas"][f.name.removesuffix(".jsonl").removeprefix("publicas-")] = {x["q"]: (por_q[x["q"]]["t"], x["bien"]) for x in filas if x["v"] == 0}
    return d


# --- Las reglas ---

def fallo(regla, que, sale, porque) -> dict:
    return {"regla": regla, "que": que, "sale": sale, "porque": porque}


def prueba_pequena(notas: dict, hechos: dict) -> dict | None:
    """Reglas 6 y 7. La suerte se mide con todos los métodos repetidos; la del que solo pasa una vez, con sus preguntas."""
    metodos = defaultdict(dict)
    for (v, k), x in notas.items():
        if v.startswith("metodo-") and not v.endswith("-otras") and ("base", k) in notas:
            metodos[v][k] = x
    if not metodos:
        return None
    base = {k: x for (v, k), x in notas.items() if v == "base"}
    c = en_comun({m: [x["P"] - base[k]["P"] for k, x in sorted(ks.items())] for m, ks in metodos.items()})
    N, r = R["votos"]["prueba_pequena"], {}
    for m, ks in metodos.items():
        mg = Margen(c["medias"][m], c["suerte2"] / len(ks), c["gl"]) if len(ks) > 1 and c["gl"] else None
        if len(ks) == 1:
            (k, x), = ks.items()
            mg = suelta([100 * (int(x["P_por_q"][q]) - int(b)) for q, b in base[k]["P_por_q"].items()])
        votos = [base[k]["votos"].get(N) for k in ks]
        gana_voto = c["medias"][m] - media(v["nota"] - base[k]["P"] for k, v in zip(ks, votos)) if all(v and v["todas"] for v in votos) else None
        porque = [f"no llega a {CLARO} puntos ni en el extremo alto"] if mg and mg.alto() < CLARO else []
        porque += [f"no supera al voto de {N}"] if gana_voto is not None and gana_voto <= 0 else []
        r[m] = {"mejora": c["medias"][m], "margen": mg, "veces": len(ks), "sobre_el_voto": gana_voto, "descartado": porque}
    quedan = sorted((m for m in r if not r[m]["descartado"]), key=lambda m: (-r[m]["mejora"], m))
    elige, como = (quedan[0], "es el de mejor nota") if quedan else (None, "todos se descartan")
    if len(quedan) > 1:
        a, b = quedan[:2]
        ma, mb = r[a]["margen"], r[b]["margen"]
        dif = Margen(r[a]["mejora"] - r[b]["mejora"], ma.error2 + mb.error2, min(ma.gl, mb.gl)) if ma and mb else None
        if dif and dif.bajo() > 0:
            como = f"saca {entre(dif)} a {nombre(b)}"
        else:
            datos = hechos.get("metodos") or {}
            orden = lambda m: tuple(datos.get(nombre(m), {}).get(x, float("inf")) for x in ("coste_por_pregunta", "trafico_mb", "sencillez"))
            elige = min((a, b), key=lambda m: (orden(m), m != a))
            como = f"no se distingue de {nombre(b if elige == a else a)}" + (f": {entre(dif)}" if dif else "") + "; decide el coste por pregunta, luego el tráfico y luego la sencillez"
    return {"metodos": r, "elegido": elige, "como": como, "suerte2": c["suerte2"]}


def comparacion(notas: dict, publicas: dict | None) -> tuple[list[dict], dict]:
    """Reglas 8 a 13."""
    ks = sorted({k for v, k in notas if v == "red4"})
    n = {(v, k): x["P"] for (v, k), x in notas.items() if k in ks and v in (*RED, "base", "base-breve")}
    V = R["votos"]["comparacion"]
    n |= {("voto", k): notas["base", k]["votos"][V]["nota"] for k in ks if ("base", k) in notas and notas["base", k]["votos"].get(V, {}).get("todas")}
    completas = {v for v in {v for v, _ in n} if all((v, k) in n for k in ks) or v == "red2"}
    n = {x: y for x, y in n.items() if x[0] in completas}
    try:
        t = Tabla(n, RED) if n else None
    except ValueError:
        t = None
    dif = lambda **p: t.comparar({k.replace("_", "-"): v for k, v in p.items()}) if t else None
    sin = "faltan repeticiones o versiones para medir la suerte"
    m8, m9, testigo = dif(red4=1, base=-1), dif(red4=1, red1=-1), dif(sola=1, base=-1)
    m10 = dif(red4=1, sola=-CONSERVA, base=CONSERVA - 1)
    r = [fallo(8, "La red de 4 supera claramente al modelo de partida", NADA if not m8 else SI if m8.bajo() >= CLARO else NO if m8.alto() < CLARO else NADA,
               f"mejora {entre(m8)}; hace falta que el extremo bajo llegue a {CLARO}" if m8 else sin)]
    # Tipos nunca practicados: la unidad es el grupo de tipos hermanos.
    con = [k for k in ks if ("base", k) in notas and notas["red4", k]["H"] and notas["base", k]["H"]]
    grupos = set.intersection(*(set(notas[v, k]["H"]) for v in ("red4", "base") for k in con)) if con else set()
    mh = cruzado({(k, g): notas["red4", k]["H"][g] - notas["base", k]["H"][g] for k in con for g in grupos}) if len(grupos) > 1 else None
    pocos = len(grupos) < R["grupos_min"]
    r.append(fallo("8 bis", "También mejora en tipos nunca practicados", NADA if not mh or pocos else SI if mh.bajo() > 0 else NO if mh.alto() < 0 else NADA,
                   (f"mejora {entre(mh)} contando {len(grupos)} grupos" + (f"; hacen falta {R['grupos_min']}" if pocos else "")) if mh else "no hay respuestas de tipos reservados"))
    orden = t and all(v in t.medias for v in RED[:3]) and t.medias["red1"] < t.medias["red2"] < t.medias["red4"]
    s9, p9 = NADA, sin
    if m9:
        gana = m9.p() < 1 - F(R["confianza"])
        hay2 = "red2" in t.medias
        s9 = SI if gana and orden else NO if not gana and m9.alto("0.05") < CLARO else NADA
        p9 = f"4 equipos sacan a 1 {entre(m9, '0.05')}; probabilidad de suerte, {fijo(m9.p(), 1).replace('.', ',')} %. " + ("Medias de 1, 2 y 4: " + ", ".join(pts(t.medias[v] - t.medias["base"]) for v in RED[:3]) if hay2 else "Falta la red de 2")
    r.append(fallo(9, "Con más equipos hay más mejora", s9, p9))
    ve = testigo and testigo.bajo() >= CLARO
    parte = f", el {fijo((t.medias['red4'] - t.medias['base']) / (t.medias['sola'] - t.medias['base']), 0).split('.')[0]} % de lo que mejora la sola" if m10 and t.medias["sola"] > t.medias["base"] else ""
    r.append(fallo(10, "La red de 4 se acerca a la máquina sola", NADA if not m10 or not ve else SI if m10.bajo("0.05") > 0 else NO if m10.alto("0.05") < 0 else NADA,
                   sin if not m10 else f"la sola mejora {entre(testigo)}" + (f"; la red mejora {pts(t.medias['red4'] - t.medias['base'])}{parte}" if ve else ": no supera claramente al de partida, así que no hay con qué comparar (regla 11)")))
    r.append(no_pierde(publicas, ks))
    mv, mb = dif(red4=1, voto=-1), dif(red4=1, base_breve=-1)
    r.append(fallo(13, "Vale más que votar o que pedir brevedad", NADA if not (mv and mb) else SI if mv.bajo() > 0 and mb.bajo() > 0 else NO if mv.alto() < 0 or mb.alto() < 0 else NADA,
                   "; ".join(x for x in (f"al voto de {V} le saca {entre(mv)}" if mv else f"falta el voto de {V} en todas las preguntas", f"al de la frase breve, {entre(mb)}" if mb else "falta el rival con frase breve"))))
    return r, {"tabla": t, "repeticiones": ks, "contra_base": {v: dif(**{v.replace("-", "_"): 1, "base": -1}) for v in (t.medias if t else ()) if v != "base"}}


def no_pierde(publicas: dict | None, ks: list[int]) -> dict:
    que = "No pierde en español y conocimiento"
    redes = [k for k in ks if publicas and f"red4-{k}" in publicas]
    if not redes or "base" not in publicas:
        return fallo(12, que, NADA, "faltan las respuestas a las preguntas públicas")
    b = publicas["base"]
    m = cruzado({(k, q): 100 * (int(publicas[f"red4-{k}"][q][1]) - int(bien)) for k in redes for q, (_, bien) in b.items()})
    sale = SI if m.bajo("0.05") > -NO_PIERDE else NO if m.alto("0.05") < -NO_PIERDE else NADA
    if len(redes) < len(ks) and sale == SI:
        sale = NADA
    return fallo(12, que, sale, f"cambia {entre(m, '0.05')} en {len(b)} preguntas y {len(redes)} repeticiones; el límite es -{NO_PIERDE}") | {
        "por_separado": {t: {"base": 100 * media(x for y, x in b.values() if y == t), "red4": 100 * media(x for k in redes for y, x in publicas[f"red4-{k}"].values() if y == t)} for t in sorted({y for y, _ in b.values()})}}


def comprobar(pruebas: list[tuple[str, object, bool | None]]) -> tuple[str, str]:
    """[(qué, medido, si cumple; None si no se midió)] -> respuesta y explicación."""
    s = NO if any(ok is False for *_, ok in pruebas) else NADA if any(ok is None for *_, ok in pruebas) else SI
    return s, "; ".join(f"{q}: {'sin medir' if ok is None else x}{'' if ok is not False else ' (NO CUMPLE)'}" for q, x, ok in pruebas)


def de_los_hechos(hechos: dict, notas: dict) -> list[dict]:
    """Reglas 14, 15, 17 y 18."""
    c, m, v, r = R["entrar_salir"], R["mentiroso"], R["velocidad"], []
    si = lambda x, f: None if x is None else f(x)
    pruebas = []
    for x in hechos.get("entrar_salir") or [{}]:
        g = x.get
        pruebas += [("parada más larga", f"{g('paro_max_minutos')} min", si(g("paro_max_minutos"), lambda a: a <= F(c["paro_max_minutos"]))),
                    ("el nuevo aporta en", f"{g('aporta_en_minutos')} min", si(g("aporta_en_minutos"), lambda a: a <= F(c["aporta_en_minutos"]))),
                    ("trozos perdidos", g("trozos_perdidos"), si(g("trozos_perdidos"), lambda a: a <= c["trozos_perdidos_max"])),
                    ("mismo sha256 en todos", "sí" if g("mismo_sha256") else "no", g("mismo_sha256")), ("lo pagado es lo aceptado", "sí" if g("pagado_igual_que_aceptado") else "no", g("pagado_igual_que_aceptado"))]
    r.append(fallo(14, "Sigue al entrar un equipo y apagarse otro", *comprobar(pruebas)))
    x, s = hechos.get("mentiroso") or {}, hechos.get("sin_defensas") or {}
    tope = m["trozos_falsos_max"].get(str(x.get("repaso")))
    marca = lambda y: F(y["marca"][0], y["marca"][1]) if y.get("marca") else None
    pruebas = [("cobrado por trabajo falso", x.get("pagado_falso"), si(x.get("pagado_falso"), lambda a: a == 0)), ("trozos falsos hasta echarlo", f"{x.get('trozos_falsos')} (tope {tope})", si(x.get("trozos_falsos"), lambda a: tope is not None and a <= tope)),
               ("honrados acusados", x.get("honrados_acusados"), si(x.get("honrados_acusados"), lambda a: a == 0)),
               ("respuestas con la marca", "{} de {}".format(*x.get("marca") or (0, 0)), si(marca(x), lambda a: a <= F(m["marca_max"]) and x["marca"][1] >= m["marca_preguntas"]))]
    sale, porque = comprobar(pruebas)
    baja = [notas["red4", k]["P"] - y["P"] for (w, k), y in notas.items() if w == "sin-defensas" and ("red4", k) in notas]
    dano = (marca(s) is not None and marca(s) > F(m["dano_marca"])) or any(b >= F(m["dano_puntos"]) for b in baja)
    porque += f". Sin defensas: marca en {'{} de {}'.format(*s.get('marca') or ('?', '?'))}" + (f", nota {pts(-baja[0])}" if baja else "")
    if not dano:
        sale, porque = NADA, porque + ". Ahí tampoco se nota el daño, así que la prueba no demuestra nada"
    r.append(fallo(15, "Aguanta a uno que miente", sale, porque))
    e = (hechos.get("velocidad") or {}).get("escribe")
    r.append(fallo("17 y 18", "La tarjeta va bastante rápida", NADA if e is None else SI if e >= v["recortar"] else NO, "sin medir" if e is None else f"escribe {e} fichas por segundo; "
                   + ("vale" if e >= v["recortar"] else "se quita la red de 2" if e >= v["parar"] else "hay que parar y arreglarlo")))
    return r


def resuelto(reglas: list[dict]) -> str:
    s = [x["sale"] for x in reglas if x["regla"] in (8, 9, 10, 14)]
    return NO if NO in s else SI if s == [SI] * 4 else NADA


def decidir(carpeta: Path) -> dict:
    d = leer(carpeta)
    r, c = comparacion(d["notas"], d["publicas"])
    r += de_los_hechos(d["hechos"], d["notas"])
    return {"resuelto": resuelto(r), "reglas": r, "comparacion": c, "pequena": prueba_pequena(d["notas"], d["hechos"]), "datos": d}


# --- Escribir ---

def congelar() -> dict:
    return {"hora": int(time.time()), "reglas": {f: sha256_fichero(AQUI / f) for f in ("REGLAS.md", "reglas.json", "decidir.py", "cuentas.py", "examen_nuevo.py", "calibrar.py", "bolsa.py", "rivales.json", "otras_frases.jsonl")}, "codigo": ex.version_banco()}


def tabla(cabeza: list[str], filas: list[list]) -> list[str]:
    return ["| " + " | ".join(cabeza) + " |", "|" + "---|" * len(cabeza), *("| " + " | ".join(map(str, f)) + " |" for f in filas), ""]


def informe(x: dict) -> str:
    d, c, q = x["datos"], x["comparacion"], x["pequena"]
    ls = [f"# ¿Está resuelto? {x['resuelto'].capitalize()}", ""]
    if d["hechos"].get("inventado"):
        ls += ["**DATOS INVENTADOS.** Esto solo prueba el programa. No hay ningún resultado de verdad.", ""]
    elif any(m.get("ensayo") for m in d["examenes"].values()):
        ls += ["**ENSAYO.** Algún examen se fabricó sin congelar antes los resultados.", ""]
    if d["problemas"]:
        ls += ["## Datos que no cuadran", "", "Lo que falla no se ha usado.", "", *[f"- {p}" for p in d["problemas"]], ""]
    ls += ["## Las preguntas y sus respuestas", "", *tabla(["Regla", "Pregunta", "Respuesta", "Por qué"], [[r["regla"], r["que"], f"**{r['sale']}**", r["porque"]] for r in x["reglas"]])]
    ls += ["Los márgenes son del 95 %. En las reglas 9 y 12 se mira un solo lado, y su margen se escribe al 90 %.", ""]
    if q:
        ls += ["## Prueba pequeña", "", *tabla(["Método", "Veces", "Mejora", "Sobre el voto de " + str(R["votos"]["prueba_pequena"]), "¿Se descarta?"],
               [[nombre(m), y["veces"], entre(y["margen"]) if y["margen"] else pts(y["mejora"]), "sin medir" if y["sobre_el_voto"] is None else pts(y["sobre_el_voto"]), "; ".join(y["descartado"]) or "no"] for m, y in q["metodos"].items()]),
               f"Elegido: **{nombre(q['elegido']) if q['elegido'] else 'ninguno'}**. {q['como'][0].upper() + q['como'][1:]}. Esta nota no es un resultado: se mide otra vez con preguntas nuevas.", ""]
    orden = lambda v: (list(NOMBRES).index(v) if v in NOMBRES else 99, v)
    ls += ["## Todas las notas", "", "Tipos practicados, con preguntas nuevas. Aciertos de cada 100.", ""]
    porv = defaultdict(dict)
    for (v, k), y in d["notas"].items():
        porv[v][k] = y
    def linea(v):
        ks, m = porv[v], c["contra_base"].get(v)
        return [nombre(v), " · ".join(f"{pts(y['P'], False)}" for _, y in sorted(ks.items())), entre(m) if m else "", *(pts(media(y[z] for y in ks.values()), False) for z in ("estricta", "cortadas")), fijo(media(y["fichas"] for y in ks.values()), 0, 1).split(".")[0]]
    ls += tabla(["Versión", "Nota en cada repetición", "Mejora", "Nota estricta", "Cortadas (%)", "Fichas por respuesta"], [linea(v) for v in sorted(porv, key=orden)])
    if c["tabla"] and c["tabla"].suerte2 is not None:
        mueve = fijo(_raiz(c["tabla"].suerte2), 1, 1).replace(".", ",")
        ls += [f"Repetir un entrenamiento mueve la nota unos {mueve} puntos, contando también la suerte de las preguntas ({c['tabla'].gl} grados de libertad).", ""]
    curva = [(v, k, n, y) for (v, k), z in sorted(d["notas"].items()) if v in ("base", "base-breve") for n, y in z["votos"].items() if n in (*R["votos"]["curva"], R["votos"]["comparacion"])]
    if curva:
        ls += ["## Votar sin entrenar", "", "El coste es lo que se escribe por pregunta, sumando todas las respuestas.", "",
               *tabla(["Rival", "Examen", "Votos", "Preguntas", "Nota votando", "Con una respuesta", "Fichas por pregunta"],
                      [[nombre(v), k, n, y["preguntas"], pts(y["nota"], False), pts(y["uno"], False), fijo(y["fichas"], 0, 1).split(".")[0]] for v, k, n, y in curva])]
    if curva and (m := c["contra_base"].get("red4")) and m.media > 0:
        sube = lambda y: y["nota"] - y["uno"]
        n = min((n for v, _, n, y in curva if v == "base" and sube(y) >= m.media), default=None)
        ls += [f"La mejora de la red de 4 equivale a votar entre {n}." if n else f"Ninguno de estos votos llega a la mejora de la red de 4. El que más sube, {pts(max(sube(y) for v, _, _, y in curva if v == 'base'))} puntos.", ""]
    if sep := next((r.get("por_separado") for r in x["reglas"] if r["regla"] == 12), None):
        ls += ["## Preguntas públicas, por separado", "", *tabla(["Prueba", "Modelo de partida", "Red de 4"], [[t, pts(y["base"], False), pts(y["red4"], False)] for t, y in sep.items()])]
    fijas = (AQUI / "REGLAS.md").read_text(encoding="utf-8").split("## Lo que hay que decir siempre", 1)[1].strip()
    ls += ["## Lo que hay que decir siempre", "", fijas, "", "## Para repetirlo", ""]
    ls += [f"- Examen {k}: ronda {m['ronda']} de drand, sha256 `{m['sha256']}`" for k, m in sorted(d["examenes"].items())]
    ls += [f"- {f}: `{s}`" for f, s in congelar()["reglas"].items() if f in ("REGLAS.md", "reglas.json", "decidir.py")]
    return "\n".join(ls) + "\n"


def _raiz(x: F):
    from decimal import Decimal, localcontext
    with localcontext() as c:
        c.prec = 50
        return (Decimal(x.numerator) / Decimal(x.denominator)).sqrt()


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("carpeta", type=Path, nargs="?")
    ap.add_argument("--congelar", type=Path)
    a = ap.parse_args(argv)
    if a.congelar:
        guardar_json(a.congelar, congelar())
        print("para publicar:", sha256_fichero(a.congelar))
        return 0
    if not a.carpeta:
        ap.error("hace falta la carpeta con los exámenes y las respuestas")
    x = decidir(a.carpeta)
    guardar_texto(a.carpeta / "informe.md", informe(x))
    guardar_json(a.carpeta / "veredicto.json", {"resuelto": x["resuelto"], "inventado": bool(x["datos"]["hechos"].get("inventado")), "problemas": x["datos"]["problemas"],
                                                 "reglas": [{k: v for k, v in r.items() if k != "por_separado"} for r in x["reglas"]], "elegido": x["pequena"] and x["pequena"]["elegido"]})
    print("¿Resuelto?", x["resuelto"], *(f"\n  {r['regla']}: {r['sale']}" for r in x["reglas"]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
