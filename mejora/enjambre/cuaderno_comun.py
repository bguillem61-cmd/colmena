"""El cuaderno común: lo que ha aprendido el enjambre, en texto, para que lo estudie cualquier otro modelo.

    python -m enjambre.cuaderno_comun CARRERA [CARRERA…] --fichero BASE/tokenizer.json --salida cuaderno.jsonl [--corrector banco.gimnasio:corregir] [--tope 1500] [--semillas]
    python -m enjambre.cuaderno_comun revisar cuaderno.jsonl --salida bueno.jsonl        vuelve a fabricar cada ejercicio de uno bajado de cualquier sitio y corrige otra vez su solución

Un añadido solo sirve para el modelo con el que se hizo. Un ejercicio con su solución comprobada sirve para todos: si sale un modelo mejor, lo estudia
y no se empieza de cero. CARRERA es la carpeta de una mesa: respuestas/*.json, o aportes/*.sobre si todavía no ha acabado, con su manifiesto, su estado y
su banco. También la de un puesto, con los registros de la semana que acaba de comprobar (registros.py, interno/carreras). Cualquiera puede hacer el mismo cuaderno con los ficheros publicados: no hay azar ni
nada nuestro de por medio, y sale igual byte a byte.

Las respuestas las ha escrito el modelo abierto en ordenadores ajenos. Entra una respuesta si:
- terminó sola, en su día se dio por buena y el corrector, aquí y ahora, la vuelve a dar por buena;
- no es de un equipo expulsado, ni de un ejercicio reservado para examinar, ni lleva marcas de control, correos o enlaces;
- no es degenerada: mucho más corta que las otras buenas, que suele ser acertar a suertes, o atascada repitiendo lo mismo.

De cada ejercicio, la más corta de esas; una segunda, solo si falta sitio por llenar. Primero los ejercicios en los que hubo aciertos y fallos, que son los
que enseñan algo. Se turnan las tareas y, dentro de cada una, los niveles: así están repartidas también en cualquier trozo del principio.
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import importlib
import json
import struct
import sys
from collections import Counter, defaultdict
from itertools import zip_longest
from pathlib import Path
from statistics import mean, median

from entrenar import filtro
from entrenar import formatos as fo
from entrenar import ruido as ru

from .registros import Vocabulario

TOPE, POR_EJERCICIO = 1500, 2
# Menos de la mitad que la media de las buenas es degenerada: soltar solo el resultado cuando lo normal es explicarlo enseña a contestar a suertes. La media y no la
# mediana: si la mitad son así, la mediana ya no las distingue.
PARTE = 0.5
CAMPOS = ("id", "tarea", "nivel", "sistema", "enunciado", "respuesta", "nota", "modelo", "hueco", "autor", "paso", "corrector", "fichas", "mezclado", "fuente", "semilla")
MAX_LETRAS, MAX_FILAS = 40_000, 2 * TOPE
BASTANTES = 3  # con tantas buenas, la media es la del propio ejercicio; si no, la de su tarea y su nivel


def tarea_de(ejercicio: dict) -> str:
    return ejercicio.get("tipo") or ejercicio.get("familia") or ""


def cabeceras(carpeta: Path, tope=0):
    """(nombre, cabecera) de cada aporte, sin su gradiente, por orden de llegada. Con `tope`, solo los últimos, hasta juntar esas respuestas: son los de cuando el modelo más sabía, y una semana entera de muchos
    equipos no cabría en la memoria de un servidor pequeño."""
    hechas = {f.name.partition(".")[0]: f for f in (carpeta / "respuestas").glob("*.json*")}
    todas, van = sorted((hechas | {f.stem: f for f in (carpeta / "aportes").glob("*.sobre") if f.stem not in hechas}).items()), 0
    if not tope:
        yield from ((n, cabecera(f)) for n, f in todas)
        return
    for n, f in reversed(todas):
        cab = cabecera(f)
        yield n, cab
        van += sum(len(g["r"]) for g in cab["respuestas"])
        if van >= tope:
            return


def cabecera(f: Path) -> dict:
    if f.suffix == ".gz":  # un puesto las guarda comprimidas
        return json.loads(gzip.decompress(f.read_bytes()))
    if f.suffix == ".json":
        return json.loads(f.read_text(encoding="utf-8"))
    with open(f, "rb") as g:  # solo el principio: detrás van decenas de megas de gradiente
        return json.loads(g.read(struct.unpack("<I", g.read(4))[0]))


def expulsados(carpeta: Path) -> set[str]:
    r = {n for n, q in json.loads((carpeta / "estado.json").read_text(encoding="utf-8"))["equipos"].items() if q["fuera"]}
    f = carpeta / "repasos.jsonl"
    return r | {x["fuera"] for x in (fo.leer_jsonl(f) if f.exists() else ()) if x["fuera"]}


def leer(carpeta: Path, banco: dict, corregir, texto, cuenta: Counter, respuestas=0) -> tuple[dict, dict]:
    """({ejercicio: {"buenas": [solución], "intentos", "aciertos"}}, de qué carrera son)."""
    man, conf = (json.loads((carpeta / n).read_text(encoding="utf-8")) if (carpeta / n).exists() else {} for n in ("manifiesto.json", "mesa.json"))
    a, fuera, casos = conf.get("ajustes") or {}, expulsados(carpeta), {}
    vetadas, largo = {*(man.get("prohibidas") or []), *man["fin"]}, a.get("max_fichas") or 4096
    comunes = filtro.palabras_comunes(x["enunciado"] for x in banco.values()) if a.get("filtrar", "si") == "si" else None

    def no_vale(e: dict, n: int, y: dict) -> str:
        f = y.get("f")
        if y.get("x") != "eog" or not f:
            return "no terminó sola"
        if not (isinstance(f, list) and len(f) <= largo and all(type(t) is int and 0 <= t < 1 << 31 for t in f)) or vetadas & set(f):
            return "mal escrita"
        t = y["texto"] = texto(f)
        nota = corregir(e, t)
        if not (nota.robusta and nota.limpia):
            return "está mal" if not n else "se dio por buena y el corrector dice que no"
        if not n:
            return "se dio por mala y el corrector dice que sí"
        if len(f) >= ru.VENTANA_BUCLE and ru.en_bucle(f):
            return "atascada"
        dato = filtro.dato_personal(t, comunes or frozenset())
        return f"puede llevar datos ({dato})" if dato and (comunes is not None or dato in ("correo", "enlace")) else ""

    for archivo, cab in cabeceras(carpeta, respuestas):
        if cab["equipo"] in fuera:
            cuenta["de un equipo expulsado"] += sum(len(g["r"]) for g in cab["respuestas"])
            continue
        for h, g in zip(cab["huecos"], cab["respuestas"]):
            e = banco.get(g["e"])
            if e is None or filtro.origen_malo(e):
                cuenta["de un ejercicio que no está en el banco" if e is None else "de un ejercicio que no se puede practicar"] += len(g["r"])
                continue
            c = casos.setdefault(g["e"], {"buenas": [], "intentos": 0, "aciertos": 0})
            for i, (n, y) in enumerate(zip(g["n"], g["r"])):
                m = no_vale(e, n, y)
                cuenta[m or "buenas"] += 1
                c["intentos"] += 1
                c["aciertos"] += bool(n)
                if not m:
                    c["buenas"].append({"largo": len(y["f"]), "texto": y["texto"], "autor": cab["equipo"], "paso": cab["paso"], "hueco": [cab["paso"], h["j"], i],
                                        "modelo": man["modelo"]["nombre"], "archivo": archivo})
    return casos, {"nombre": conf.get("nombre") or carpeta.name, "id": conf.get("id", ""), "azar": conf.get("azar", ""), "modelo": man["modelo"],
                   "manifiesto_sha256": fo.sha_fichero(carpeta / "manifiesto.json"), "expulsados": sorted(fuera)}


def elegir(casos: dict, banco: dict, tope=TOPE, por_ejercicio=POR_EJERCICIO, cuenta: Counter | None = None) -> list[tuple[str, dict]]:
    """[(ejercicio, solución)] en el orden en que conviene estudiarlas."""
    cuenta, clave = Counter() if cuenta is None else cuenta, lambda e: (tarea_de(banco[e]), banco[e].get("nivel") or 0)
    sorteo = lambda x: hashlib.sha256(f"cuaderno/1/{x}".encode()).digest()
    largos = defaultdict(list)
    for e, c in casos.items():
        largos[clave(e)] += [s["largo"] for s in c["buenas"]]
    turnos = defaultdict(lambda: defaultdict(list))  # {(tarea, lo que interesa): {nivel: [(ejercicio, solución)]}}
    for e, c in sorted(casos.items(), key=lambda x: sorteo(x[0])):
        suyos = [s["largo"] for s in c["buenas"]]
        ref, vistas = mean(suyos if len(suyos) >= BASTANTES else largos[clave(e)] or [0]), []
        for s in sorted(c["buenas"], key=lambda s: (s["largo"], s["texto"], s["archivo"], s["hueco"])):
            if s["largo"] < PARTE * ref:
                cuenta["buena pero degenerada"] += 1
            elif len(vistas) < por_ejercicio and s["texto"].strip() not in vistas:
                t, n = clave(e)
                mezclado = c["aciertos"] < c["intentos"]
                turnos[t, (0 if mezclado else 2) + len(vistas)][n].append((e, s | {"mezclado": mezclado}))
                vistas.append(s["texto"].strip())
    colas = defaultdict(list)
    for (t, _), niveles in sorted(turnos.items()):  # en cada tarea, lo que más interesa primero, turnando sus niveles
        colas[t] += [x for ronda in zip_longest(*(niveles[n] for n in sorted(niveles))) for x in ronda if x]
    orden = sorted(colas, key=sorteo)
    return [x for ronda in zip_longest(*(colas[t] for t in orden)) for x in ronda if x][:tope]


def cuaderno(carpetas, texto, corregir, tope=TOPE, por_ejercicio=POR_EJERCICIO, bancos=(), respuestas=0, cabe=0, semillas=False) -> tuple[list[dict], dict]:
    """(filas, resumen). Con `cabe`, el fichero no pasa de esos bytes: las últimas, que son las que menos interesan, se quedan fuera. Con `semillas`, cada una lleva la de su ejercicio: con ella cualquiera lo fabrica
    otra vez (`revisar`). Los cuadernos de antes no la llevan, y tienen que seguir saliendo iguales."""
    cuenta, casos, banco, carreras = Counter(), {}, {}, []
    for c in map(Path, carpetas):
        b, m = [c / "banco.jsonl"] if (c / "banco.jsonl").exists() else list(bancos), c / "mesa.json"
        if not b:
            raise SystemExit(f"{c} no tiene banco.jsonl: di dónde está con --banco")
        if not bancos and m.exists() and fo.sha_fichero(b[0]) != json.loads(m.read_text(encoding="utf-8"))["banco"]:
            raise SystemExit(f"{b[0]} no es el banco con el que se hizo la carrera")
        suyo = fo.leer_banco(b)
        r, de = leer(c, suyo, corregir, texto, cuenta, respuestas)
        carreras.append(de)
        for e, x in r.items():
            y = casos.setdefault(e, {"buenas": [], "intentos": 0, "aciertos": 0})
            banco[e] = suyo[e]
            for k in y:
                y[k] += x[k]
    filas, vistas, van = [], Counter(), 0
    for e, s in elegir(casos, banco, tope, por_ejercicio, cuenta):
        x, p = banco[e], banco[e].get("procedencia") or {}
        fila = ({"id": e, "tarea": tarea_de(x), "nivel": x.get("nivel"), "sistema": x.get("sistema") or "", "enunciado": x["enunciado"], "respuesta": s["texto"], "nota": 1,
                      "modelo": s["modelo"], "hueco": s["hueco"], "autor": s["autor"], "paso": s["paso"], "corrector": x["corrector"], "fichas": s["largo"],
                      "mezclado": s["mezclado"], "fuente": p.get("fuente") or p.get("generador") or ""} | ({"semilla": p["semilla"]} if semillas and "semilla" in p else {}))
        van += len(fo.linea(fila).encode()) + 1
        if cabe and van > cabe:
            break
        vistas[e] += 1
        filas.append(fila)
    largo = sorted(f["fichas"] for f in filas) or [0]
    return filas, {
        "v": 1, "soluciones": len(filas), "ejercicios": len(vistas), "con_dos": sum(n > 1 for n in vistas.values()), "de_ejercicios_mezclados": sum(f["mezclado"] for f in filas),
        "tareas": dict(sorted(Counter(f["tarea"] for f in filas).items())), "niveles": dict(sorted(Counter(str(f["nivel"]) for f in filas).items())),
        "autores": dict(sorted(Counter(f["autor"] for f in filas).items())), "fichas": {"total": sum(largo), "mediana": median(largo), "maximo": largo[-1]},
        "ejercicios_con_alguna_buena": sum(bool(c["buenas"]) for c in casos.values()), "respuestas_leidas": dict(sorted(cuenta.items())), "carreras": carreras}


def revisar(filas) -> tuple[list[dict], list[str]]:
    """(las que valen, por qué no las demás) de un cuaderno que ha dado cualquiera. De cada solución se fabrica otra vez su ejercicio, con lo que dice de él, y se vuelve a corregir: nadie puede colar una mal
    hecha, ni un enunciado a su gusto, ni uno de los que solo salen en el examen."""
    from banco import gimnasio as gim

    def mal(f) -> str:
        if type(f) is not dict or not (type(f.get("respuesta")) is str and len(f["respuesta"]) <= MAX_LETRAS and type(f.get("semilla")) is int and type(f.get("nivel")) is int and type(f.get("tarea")) is str):
            return "no se entiende"
        if f["nivel"] not in gim.AJUSTES.get(f["tarea"], ()) or f["corrector"] != "gimnasio/1":
            return "no es de un ejercicio que se sepa fabricar"
        e = gim.hacer(f["tarea"], f["nivel"], f["semilla"])
        if not e or (e["id"], e["enunciado"], e["sistema"]) != (f["id"], f["enunciado"], f["sistema"]) or e.get("nunca_entrenar"):
            return "su ejercicio no es el que sale, o es de los que solo se examinan"
        if not ((n := gim.corregir(e, f["respuesta"])).robusta and n.limpia):
            return "la solución está mal"
        return "lleva un correo o un enlace" if filtro.dato_personal(f["respuesta"], frozenset()) in ("correo", "enlace") else ""

    bien, no = [], []
    for i, f in enumerate(filas):
        if i >= MAX_FILAS:
            no.append(f"línea {i + 1}: tiene demasiadas")
            break
        try:
            m = mal(f)
        except (KeyError, TypeError, ValueError, ArithmeticError, LookupError) as e:
            m = f"no se entiende ({type(e).__name__})"
        if m:
            no.append(f"línea {i + 1}: {m}")
        else:
            bien.append({k: f[k] for k in CAMPOS if k in f})
    return bien, no


def main() -> None:
    if sys.argv[1:2] == ["revisar"]:
        p = argparse.ArgumentParser(prog="python -m enjambre.cuaderno_comun revisar")
        p.add_argument("fichero", type=Path)
        p.add_argument("--salida", type=Path, required=True)
        a = p.parse_args(sys.argv[2:])
        try:
            bien, no = revisar(fo.leer_jsonl(a.fichero))
        except ValueError:  # ni siquiera son líneas de JSON
            bien, no = [], ["no es un cuaderno"]
        if bien:
            fo.guardar_jsonl(a.salida, bien)
        print(json.dumps({"bien": len(bien), "ejercicios": len({f["id"] for f in bien}), "mal": len(no), "por_que": no[:5]}, ensure_ascii=False))
        return
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("carreras", nargs="+", type=Path, metavar="CARRERA")
    p.add_argument("--fichero", type=Path, required=True, help="tokenizer.json del modelo que escribió las respuestas, o su carpeta")
    p.add_argument("--corrector", default="banco.gimnasio:corregir", help="módulo:función")
    p.add_argument("--banco", nargs="+", type=Path, default=[], help="si la carpeta de la carrera no trae el suyo")
    p.add_argument("--tope", type=int, default=TOPE, help="soluciones")
    p.add_argument("--por-ejercicio", type=int, default=POR_EJERCICIO)
    p.add_argument("--respuestas", type=int, default=0, help="se leen como mucho tantas, las últimas de cada carrera; 0, todas")
    p.add_argument("--cabe", type=int, default=0, help="lo que puede ocupar, en bytes; 0, lo que salga")
    p.add_argument("--semillas", action="store_true", help="con cada solución, la semilla de su ejercicio: hace falta para «revisar»")
    p.add_argument("--salida", type=Path, required=True)
    a = p.parse_args()
    modulo, _, funcion = a.corrector.partition(":")  # como grpo.cargar_corrector, que necesita PyTorch
    m = importlib.import_module(modulo)
    filas, r = cuaderno(a.carreras, Vocabulario(a.fichero).texto, getattr(m, funcion), a.tope, a.por_ejercicio, a.banco, a.respuestas, a.cabe, a.semillas)
    sha = fo.guardar_jsonl(a.salida, filas)
    r |= {"corrector": {"nombre": a.corrector, "sha256": fo.sha_fichero(m.__file__)}, "tokenizer_sha256": fo.sha_fichero(a.fichero / "tokenizer.json" if a.fichero.is_dir() else a.fichero),
          "tope": a.tope, "por_ejercicio": a.por_ejercicio, "sha256": sha}
    fo.guardar_json(a.salida.with_suffix(".resumen.json"), r)
    print(json.dumps({k: v for k, v in r.items() if k != "carreras"}, ensure_ascii=False, indent=1))
    print(f"CUADERNO: {len(filas)} soluciones de {r['ejercicios']} ejercicios y {len(r['tareas'])} tareas, {r['fichas']['total']} fichas, sha256 {sha}")
    print(json.dumps({"sha256": sha, "soluciones": len(filas), "ejercicios": r["ejercicios"]}))  # para el programa que lo ha pedido (interno/carreras)


if __name__ == "__main__":
    main()
