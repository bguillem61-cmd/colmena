"""Lo que enseñó cada cuenta en una semana, sacado de la cadena de apuntes de una carrera abierta (enjambre/cadena.py). Las reglas, en LEEME.md, «La semana».

El otro calculador está en Go (interno/premios/registros.go) y se escribió aparte. Los dos parten de los mismos ficheros: mesa.json, apuntes.jsonl y respuestas/. Dicho
cuál es el último apunte que entra, no queda nada que elegir: cada apunte lleva el sha256 del anterior y el de lo que escribió cada equipo.

    python3 -m premios.semana CARPETA ÚLTIMO DESDE HASTA [malas.json]      desde mejora/; DESDE y HASTA, en milésimas. Escribe {cuenta: unidades}
    python3 -m premios.semana receta mesa.json                             el sha256 que va en red.json, para decir qué carreras se pagan
"""

from __future__ import annotations

import gzip
import hashlib
import json
import re
import sys
from pathlib import Path

from .reparto import NADIE, VECES, c2, contar, ejercicios, leer, unidades

SHA, CUENTA = re.compile("[0-9a-f]{64}"), re.compile("0x[0-9a-f]{40}")
APORTE = re.compile(r"[0-9]{6,9}-(0x[0-9a-f]{40})-([0-9]{18})\.sobre")
# Lo que puede cambiar de una carrera a otra sin tocar red.json: qué ejercicios, cuánto dura y a qué ritmo. Lo demás decide qué se paga: cuántas respuestas y de qué tamaño, cuánto se repasa y con
# qué se da por bueno, y con qué modelo.
APARTE = {"id", "azar", "nombre", "banco", "ejercicios", "parte_de", "sigue_a", "huella", "carreras", "extras", "aspirante", "tareas", "sondeo"}
APARTE_AJUSTES = {"minutos", "pasos_max", "equipos_al_empezar", "espera_equipos", "segundos", "vuelta", "huecos", "atraso", "silencio", "plazo", "lr", "subida", "pasos", "apartar", "copia_cada", "guardar"}
APARTE_RELEVO = {"primera", "desde", "hasta", "final"}
SEMANAS_DE_ANTES = 40  # las que se miran hacia atrás para no pagar dos veces la misma mejora (interno/notas)


class NoVale(ValueError):
    """Unos registros que no se pueden usar para pagar."""


def pide(bien, que: str) -> None:
    if not bien:
        raise NoVale(que)


def huella(o) -> str:
    return hashlib.sha256(json.dumps(o, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()).hexdigest()


def es_sha(x) -> bool:
    return type(x) is str and bool(SHA.fullmatch(x))


def sin(d: dict, quitar: set) -> dict:
    return {k: v for k, v in d.items() if k not in quitar}


def ajustes(b: bytes) -> dict:
    """Los de una carrera, con su `receta`. Su identificador es el sha256 de todos: con otros ajustes sería otra carrera."""
    c = leer(b)
    pide(type(c) is dict and c.get("id") == huella(sin(c, {"id"})), "el identificador de la carrera no sale de sus ajustes")
    pide(type(c.get("ajustes")) is dict and type(c.get("relevo")) is dict, "no es una carrera de las abiertas")
    a = c["ajustes"]
    pide(all(type(a.get(k)) is int and 0 < a[k] < 2**31 for k in ("respuestas", "max_fichas")), "los ajustes no dicen el tamaño de un ejercicio")
    pide(es_sha(c.get("manifiesto")) and es_sha(c.get("banco")) and all(not c.get(k) or es_sha(c[k]) for k in ("parte_de", "sigue_a", "huella", "aspirante")), "falta un sha256 en los ajustes")
    pide(not c.get("sigue_a") or c.get("parte_de") and c.get("huella"), "una carrera que sigue a otra dice de qué fichero parte y con qué huella")
    r = [a.get("repasar", 0), a.get("repasar_cada", 0), a.get("atraso", 0), c["relevo"].get("repaso_plazo", 8)]
    pide(all(type(x) in (int, float) and x >= 0 for x in r), "no se entiende cuánto se repasa")
    veces = c["relevo"].get("sin_repasar", 0)
    pide("sin_repasar" not in c["relevo"] or type(veces) is int and 0 < veces < 1000, "no se entiende cuánto puede quedar sin repasar")
    # Con el tope de las cuentas no cambia la receta: ni el de las carreras de antes de que hubiera esa regla, que se pagan con el mismo tope.
    igual = sin(c, APARTE) | {"ajustes": sin(a, APARTE_AJUSTES), "relevo": sin(c["relevo"], APARTE_RELEVO | ({"sin_repasar"} if veces == VECES else set()))}
    return c | {"receta": huella(igual), "repasa": 1 / r[1] if r[1] else r[0], "vence": int(r[2] + r[3]), "sin_repasar": veces}


def eslabon(linea: bytes) -> dict:
    """Un apunte con su firma comprobada y lo que hace falta de él."""
    s = leer(linea)
    pide(type(s) is dict and s.get("t") in ("enjambre/paso", "enjambre/relevo") and type(s.get("c")) is type(s.get("f")) is str, "un apunte no se entiende")
    try:
        i, quien, _ = c2.abrir(s, s["t"])
        c = leer(c2.b64(s["c"]))
        r = {"id": i, "quien": quien, "paso": s["t"] == "enjambre/paso", "ms": c["ms"], "anterior": c["anterior"], "fin": False, "aportes": [], "esperan": [], "repasos": [], "fuera": []}
        pide(type(c["ms"]) is int and 0 <= c["ms"] < 2**63 and es_sha(c["anterior"]), "un apunte no se entiende")
        if not r["paso"]:
            return r
        r["fin"], r["huella"], r["ronda"], r["azar"] = c.get("fin") is True, c.get("huella"), c["ronda"], c["azar"]
        pide(natural(c["ronda"], 63) and type(c["azar"]) is list and all(type(x) is list and len(x) == 2 and natural(x[0], 63) and es_sha(x[1]) for x in c["azar"]), "un sorteo no se entiende")
        for de, a in (("aportes", "aportes"), ("espera", "esperan")):
            pide(type(c[de]) is list, "un apunte no se entiende")
            for x in c[de]:
                m = APORTE.fullmatch(x["nombre"])
                pide(m and m[1] == x["cuenta"] and es_sha(x["id"]) and es_sha(x["resp"]) and natural(x["paso"]) and natural(x["utiles"]) and natural(x.get("fichas", 0)), "lo que dice de un aporte no se entiende")
                w = [x["peso"], x["factor"]] if de == "aportes" else [0, 0]
                pide(all(type(y) in (int, float) and abs(y) <= sys.float_info.max for y in w), "un peso no se entiende")
                r[a].append({"id": x["id"], "nombre": x["nombre"], "cuenta": m[1], "llega": int(m[2]), "resp": x["resp"], "pesa": min(w) > 0,
                             "paso": x["paso"], "utiles": x["utiles"], "fichas": x.get("fichas", 0), "raro": de == "aportes" and (w[1] < w[0] or not w[0])})
        pide(type(c["repasos"]) is type(c["fuera"]) is list, "un apunte no se entiende")
        for x in c["repasos"]:
            pide(es_sha(x["de"]) and cuenta_buena(x["por"]), "un repaso no se entiende")
            n = x.get("notas_iguales")
            r["repasos"].append((x["de"], x["por"].lower(), x.get("bien") is True, type(n) in (int, float) and n == 1))
        pide(all(map(cuenta_buena, c["fuera"])), "un expulsado no se entiende")
        r["fuera"] = [x.lower() for x in c["fuera"]]
        return r
    except (KeyError, TypeError, AttributeError) as e:
        raise NoVale(f"un apunte no se entiende: {type(e).__name__}") from None


def natural(x, bits=31) -> bool:
    return type(x) is int and 0 <= x < 1 << bits


def cuenta_buena(x) -> bool:
    return type(x) is str and bool(CUENTA.fullmatch(x.lower())) and x[:2] == "0x" and x.lower() != NADIE


def cadena(carpeta, ultimo: str) -> tuple[dict, list[dict]]:
    """(ajustes, apuntes hasta `ultimo`, comprobados uno a uno)."""
    d = Path(carpeta)
    conf, es = ajustes((d / "mesa.json").read_bytes()), []
    antes = conf["id"]
    if ultimo == antes:
        return conf, es
    for l in filter(bytes.strip, (d / "apuntes.jsonl").read_bytes().split(b"\n")):
        e = eslabon(l)
        pide(e["anterior"] == antes and (not es or es[-1]["ms"] <= e["ms"] and not es[-1]["fin"]), "la cadena está rota")
        es.append(e)
        antes = e["id"]
        if antes == ultimo:
            return conf, es
    raise NoVale("en esa cadena no está el último apunte de las cuentas")


def sin_tocar(conf: dict, es: list[dict]) -> set[str]:
    """Los aportes que cuentan sin que los haya repasado nadie: los que ya entraron en un sorteo de la cadena, no les tocó, y después hubo al menos dos pasos más. Lo del final, que no llega a
    sortearse, y lo que tocaba repasar y no repasó nadie, no: se pagaría lo que nadie ha podido mirar. Y sin esos dos pasos, a quien le tocara no le habría pasado nada: no habría dado tiempo a
    echarle, y sería una lotería gratis. Es el sorteo de enjambre/cadena.py, con lo justo para esto."""
    urna, abiertos, limpias, sin_ver, vistas, fuera, esperan, salvados, paso, veces = [], {}, set(), {}, {}, set(), set(), {}, 0, conf["sin_repasar"]
    for e in (e for e in es if e["paso"]):
        for ronda, azar in e["azar"]:
            while urna and urna[0][0] == ronda:
                _, x, siempre, fichas = urna.pop(0)
                i, q = x["id"], x["cuenta"]
                if q in fuera or i in abiertos:
                    continue
                primero = q not in limpias and q not in {j["cuenta"] for j in abiertos.values()}
                numero = int(hashlib.sha256(f"rv1/enjambre/suerte\n{azar}\nrepaso\n{i}".encode()).hexdigest()[:13], 16)
                # Con «sin_repasar», lo que se ha librado no pasa de tantas veces lo repasado y bueno. Antes de esa regla eran, como mucho, nueve aportes seguidos.
                lleno = sin_ver.get(q, 0) + fichas > veces * vistas.get(q, 0) if veces else sin_ver.get(q, 0) >= 9
                if siempre or primero or lleno or numero < conf["repasa"] * 2**52:
                    abiertos[i] = {"cuenta": q, "paso": x["paso"], "fichas": fichas, "dicen": {}}
                    sin_ver[q] = sin_ver.get(q, 0) if veces else 0
                    salvados.pop(i, None)
                else:
                    sin_ver[q] = sin_ver.get(q, 0) + (fichas if veces else 1)
                    salvados[i] = paso
        for de, por, bien, _ in e["repasos"]:
            if j := abiertos.get(de):
                j["dicen"][por] = bien
                en_contra = list(j["dicen"].values()).count(False)
                if en_contra == 1 and len(j["dicen"]) < 3:
                    continue  # falta quien desempate
                del abiertos[de]
                if en_contra < 2:
                    limpias.add(j["cuenta"])
                    vistas[j["cuenta"]] = vistas.get(j["cuenta"], 0) + j["fichas"]
        fuera |= set(e["fuera"])
        abiertos = {i: j for i, j in abiertos.items() if j["cuenta"] not in fuera}
        for x in e["aportes"]:
            esperaba = x["id"] in esperan  # si esperaba, ya entró en el sorteo cuando llegó
            esperan.discard(x["id"])
            if conf["repasa"] and x["utiles"] and (not esperaba or x["raro"]):
                urna.append((e["ronda"], x, x["raro"], x["fichas"] if x["pesa"] and not esperaba else 0))
        for x in e["esperan"]:
            if x["utiles"]:
                esperan.add(x["id"])
                if conf["repasa"]:
                    urna.append((e["ronda"], x, False, x["fichas"]))
        paso += 1
        for i, j in list(abiertos.items()):
            if j["paso"] < paso - conf["vence"]:
                limpias.discard(j["cuenta"])
                del abiertos[i]
    return {i for i, en in salvados.items() if paso - en > 2}


def ensenado(carpeta, ultimo: str, desde: int, hasta: int, malas=(), no_cobra=lambda c: False) -> dict[str, int]:
    """{cuenta: unidades} de los pasos con desde <= ms < hasta. `malas`: nombres de los aportes con una nota que no es la del corrector."""
    conf, es = cadena(carpeta, ultimo)
    semana = [e for e in es if desde <= e["ms"] < hasta]
    fuera = {c for e in es for c in e["fuera"]} | {x["cuenta"] for e in semana for x in e["aportes"] + e["esperan"] if x["nombre"] in set(malas)}
    votos: dict[str, list] = {}
    for de, por, bien, iguales in (r for e in es for r in e["repasos"]):
        votos.setdefault(de, []).append((por, bien, iguales))
    aportes, ya, huecos, vistas, libres = [], set(), set(), set(), sin_tocar(conf, es)
    for x in sorted((x for e in semana for x in e["aportes"] if x["pesa"]), key=lambda x: (x["llega"], x["nombre"])):
        if x["resp"] in ya:
            continue
        ya.add(x["resp"])
        dicen = [(bien, iguales) for por, bien, iguales in votos.get(x["id"], []) if por != x["cuenta"] and por not in fuera]
        if x["cuenta"] in fuera or no_cobra(x["cuenta"]) or not all(b for b, _ in dicen) or not dicen and x["id"] not in libres:
            continue
        f = Path(carpeta) / "respuestas" / (x["nombre"].removesuffix(".sobre") + ".json")
        z = f.with_name(f.name + ".gz")  # un puesto lo guarda comprimido
        pide(f.exists() or z.exists(), f"falta lo que escribió {x['nombre']}")
        b = f.read_bytes() if f.exists() else gzip.decompress(z.read_bytes())
        pide(hashlib.sha256(b).hexdigest() == x["resp"], f"lo que escribió {x['nombre']} no es lo que dice la cadena")
        try:
            hechos = ejercicios(leer(b), x["cuenta"], conf["ajustes"]["respuestas"], conf["ajustes"]["max_fichas"])
        except ValueError:
            continue
        if conf["sin_repasar"] and x["fichas"] != sum(len(y) // 4 for _, ys, ensena in hechos if ensena for y in ys):
            continue  # la mesa apuntó otra cantidad: con menos, lo suyo se libraría del repaso seguro
        aportes.append({"cuenta": x["cuenta"], "estado": "bueno" if any(i for _, i in dicen) else "sin repasar"} | contar(hechos, huecos, vistas))
    return {c: n for c, n in sorted(unidades(aportes).items()) if n}


# --- Desde la puerta de un puesto ---


def la_cadena(raiz: str, que: str) -> bytes:
    """Los apuntes de una carrera. De una misma puede haber dos cadenas, y no siempre se paga la que sigue un puesto: se pide la que pasa por un apunte («apunte=…») o por un paso con esa huella («huella=…»). Si no la tiene, o su
    programa es de antes, la que siga."""
    try:
        return c2.bajar(f"{raiz}/apuntes.jsonl?{que}")
    except OSError:
        return c2.bajar(f"{raiz}/apuntes.jsonl")


def bajar(base: str, conf_id: str, ultimo: str, desde: int, hasta: int, d: Path) -> tuple[dict, list[dict]]:
    """Los registros de una carrera que hacen falta para una semana, tal como los enseña un puesto. Nada se cree: todo va atado por su sha256 al identificador y al último apunte."""
    raiz = f"{base}/v1/carrera/{conf_id}"
    (d / "respuestas").mkdir(parents=True, exist_ok=True)
    for n in ("mesa.json", "manifiesto.json", "banco.jsonl"):
        (d / n).write_bytes(c2.bajar(f"{raiz}/{n}"))
    (d / "apuntes.jsonl").write_bytes(la_cadena(raiz, f"apunte={ultimo}"))
    # La cadena se deja justo hasta donde llegan las cuentas: lo de después no es de esta semana.
    ls = [l for l in (d / "apuntes.jsonl").read_bytes().split(b"\n") if l.strip()]
    conf, es = cadena(d, ultimo)
    pide(conf["id"] == conf_id, "el puesto enseña otra carrera")
    (d / "apuntes.jsonl").write_bytes(b"".join(l + b"\n" for l in ls[:len(es)]))
    for n in ("manifiesto", "banco"):
        pide(hashlib.sha256((d / f"{n}.{'json' if n == 'manifiesto' else 'jsonl'}").read_bytes()).hexdigest() == conf[n], f"el {n} no es el de la carrera")
    for x in {x["nombre"]: x for e in es if desde <= e["ms"] < hasta for x in e["aportes"] + e["esperan"]}.values():
        f = x["nombre"].removesuffix(".sobre") + ".json"
        b = c2.bajar(f"{raiz}/respuestas/{f}")
        pide(hashlib.sha256(b).hexdigest() == x["resp"], f"lo que escribió {x['nombre']} no es lo que dice la cadena")
        (d / "respuestas" / (f + ".gz")).write_bytes(gzip.compress(b, 6))
    return conf, es


ESLABONES = 8  # carreras seguidas que se miran sin encontrar una que se pagara


def es_de_otra(conf: dict, liquidador: str) -> bool:
    """Una carrera lleva escrito en sus extras para qué red se abrió, por su contrato liquidador. Las que no lo dicen son las de antes, y valen."""
    x = conf.get("extras")
    suya = x.get("red") if type(x) is dict else None
    return type(suya) is str and re.fullmatch(r"0[xX][0-9a-fA-F]{40}", suya) is not None and suya.lower() != liquidador.lower()


def mal_comienzo(conf: dict, es: list[dict], e: int, red: dict, parches, pagada, nota, sentado, registros, van=0, receta=None) -> str:
    """Por qué una carrera no parte de donde puede para pagarse en la semana `e`; «» si parte bien. Las reglas, en LEEME.md, «De dónde parte una carrera».

    De una semana dicen: `parches`, lo aprendido que usaba la red; `pagada`, la carrera que se pagó por enseñar, si sus cuentas están cerradas; y `nota`, la aprobada.
    `registros`: (ajustes, apuntes) de otra carrera, con la cadena que tenga un paso con esa huella. `receta`: la de la IA a la que se enseña; si no se dice, la de red.json."""
    if es_de_otra(conf, red["contratos"].get("liquidador", "")):
        return "se abrió para otra red"
    receta = receta or red["perfil"]["ensenar"].get("receta") or ""
    if (conf.get("parte_de") or "") in parches(e):
        return ""
    if not conf.get("sigue_a"):
        return "no parte de lo aprendido que se usaba esa semana"
    if van >= ESLABONES:
        return "sigue a demasiadas carreras sin que se pagara ninguna"
    suya, suyos = registros(conf["sigue_a"], conf["huella"])
    pide(suya["id"] == conf["sigue_a"], "el puesto enseña otra carrera en vez de la que se sigue")
    if (suya.get("aspirante") or "") != (conf.get("aspirante") or ""):
        return "sigue a una carrera en la que se enseña a otra IA"
    if not es or not es[0]["paso"]:
        return "su primer paso no lo cerró quien la abrió"
    por = next((x for x in suyos if x["paso"] and x["huella"] == conf["huella"]), None)
    pide(por or suyos and suyos[-1]["fin"], "de la carrera a la que sigue faltan los últimos pasos")
    if not por or por["ms"] > es[0]["ms"]:
        return "la carrera a la que dice que sigue no había pasado por donde empieza ella"
    c, p = red["contratos"], red["perfil"]
    w = (por["ms"] // 1000 - c["genesis"]) // (7 * p["dia"])
    if not 0 <= w <= e:
        return "la carrera a la que dice que sigue no es de ninguna semana de esta red"
    if w < e and pagada(w) == suya["id"]:
        return ""
    if receta not in ("", suya["receta"]):
        return "la carrera a la que sigue no es como las que paga la red"
    n = nota(w)
    examinada = n and n["carrera"] == suya["id"] and n["apunte"] in {x["id"] for x in suyos}  # si se examinó otra cadena de la misma carrera, esta vale si valdría sin nota
    if not examinada and (not suyos[0]["paso"] or sentado(suyos[0]["quien"], suyos[0]["ms"] // 1000) is None):
        return "la carrera a la que sigue no tiene nota, o no pasa por lo que se examinó, y no la abrió ninguno de los nueve puestos"
    mal = mal_comienzo(suya, suyos, w, red, parches, pagada, nota, sentado, registros, van + 1, receta)
    return mal and "la carrera a la que sigue: " + mal


# --- Qué carrera vale cuando esa semana hay varias y no tiene nota. En Go, interno/libro/orden.go y turno.go ---

PUESTOS = 9


def cortesia(dia: int) -> int:
    """Los segundos de antes de una semana en los que lo que se abre ya es de ella."""
    return min(7 * dia // 20, 3 * 3600)


def ronda_del_orden(red: dict, e: int) -> int:
    """La de azar público de la que sale el orden de los nueve puestos en una semana."""
    dia = red["perfil"]["dia"]
    return (red["contratos"]["genesis"] + 7 * dia * e - cortesia(dia) - c2.GEN_DRAND) // c2.PERIODO + 1


def orden_de_la_semana(azar: bytes) -> list[int]:
    """En qué sitio va cada puesto, contando los dos desde 0."""
    l = sorted(range(PUESTOS), key=lambda i: hashlib.sha256(f"rv1/carreras/semana\n{azar.hex()}\n{i}".encode()).digest())
    return [l.index(i) for i in range(PUESTOS)]


def semana_de(red: dict, abrio) -> int | None:
    """De qué semana es una carrera, por cuándo dice que se abrió (`relevo.desde`, en milésimas). Cada una es de una sola; las de antes de que empiece la red, de la primera. None: no lo dice."""
    dia = red["perfil"]["dia"]
    return max(0, abrio - 1000 * (red["contratos"]["genesis"] - cortesia(dia))) // (7000 * dia) if type(abrio) is int and 0 < abrio < 2**63 else None


def turno(conf: dict, es: list[dict], sitio: int, hasta: int, dia: int, pocos=0, fue=False) -> tuple:
    """Por qué va antes o después que otra de su semana: de menor a mayor. Primero, las que duraron un DIA o más, desde que se abrieron hasta su último paso de la semana, por el sitio de quien las abrió; si son del mismo puesto, antes la de quien
    lo ocupaba al acabar la semana, y después la que más duró. Detrás, las demás, y de esas la que más duró. `hasta`: el fin de la semana, en milésimas. `pocos`: cuándo la tomó otra mesa con los votos de la mitad del trabajo o menos; lo que duró
    llega hasta ahí (0, nunca). `fue`: quien la abrió ya no tenía el puesto al acabar la semana."""
    abrio, hasta = conf["relevo"]["desde"], min(hasta, pocos or hasta)
    dura = max((x["ms"] for x in es if x["paso"] and x["ms"] < hasta), default=abrio) - abrio
    return (1, -dura, sitio, fue, conf["id"]) if dura < 1000 * dia else (0, sitio, fue, -dura, conf["id"])


def tomada(conf: dict, es: list[dict]) -> dict:
    """Cuándo tomó el mando de una carrera de `solo_cadena`, en milésimas, otra mesa a la que no consta que siguiera la gente: `pocos` y `pronto`, como en enjambre/registros.py. Sale de las reglas de la carrera, sin lo que escribieron los equipos.
    Si no hay ningún relevo no hace falta ni mirarlas. NoVale si no las cumple: entonces no es una carrera de verdad."""
    if all(x["paso"] for x in es):
        return {"pocos": 0, "pronto": 0}
    from enjambre import cadena as ca
    from enjambre import registros
    try:
        cad = ca.Cadena(conf)
        for x in es:
            e = ca.leer_apunte(leer(x["linea"]))
            cad.comprobar(e)
            cad.sumar(e)
            registros.olvidar(e)
    except (ValueError, KeyError, TypeError) as y:
        raise NoVale(f"la cadena no cumple las reglas de la carrera: {type(y).__name__} {y}") from None
    return registros.tomada(cad)


def es_de_nadie(toma: dict, es: list[dict], hasta: int, apunte: str | None) -> bool:
    """¿La tomó otra mesa, sin que conste que la siguiera la gente, antes de lo que se examina? Entonces la semana no es de quien la abrió, ni le da historia a nadie: lo que venga detrás lo pudo escribir a solas quien la tomó. `toma`: lo que da `tomada`.
    `apunte`: el de la nota; si no hay, cuenta hasta el último paso de la semana, que acaba en `hasta`."""
    n = next((i + 1 for i, x in enumerate(es) if x["id"] == apunte), 0) if apunte else len(es)
    ultimo = max((x["ms"] for x in es[:n] if x["paso"] and (apunte or x["ms"] < hasta)), default=0)
    return any(0 < toma[k] <= ultimo for k in ("pocos", "pronto"))


def por_turno(red: dict, cad, base: str, fichero, e: int, parches, pagada, sentado, ia: str, azar) -> list[dict]:
    """Las carreras que enseña un puesto y se podrían pagar sin nota en una semana, la que va antes la primera. De cada una: cuál es, hasta qué apunte cuenta, qué puesto la abrió y, si no se sabe de dónde parte, qué falta. Los argumentos, como en `de_un_puesto`."""
    dia, l = red["perfil"]["dia"], []
    ini = red["contratos"]["genesis"] + 7 * dia * e
    desde, hasta, corte, receta = 1000 * ini, 1000 * (ini + 7 * dia), 1000 * (ini + 17 * dia), ia_de(red, fichero, ia)["receta"]
    for i in [x["id"] for x in leer(c2.bajar(f"{base}/v1/carreras"))["carreras"] if not x.get("de_cualquiera")]:
        falta = ""
        try:
            conf, es = solo_cadena(base, i)
            es = [x for x in es if x["ms"] < corte]
            if semana_de(red, conf["relevo"].get("desde")) != e or not any(x["paso"] and desde <= x["ms"] < hasta for x in es) or (conf.get("aspirante") or "") != ia or receta not in ("", conf["receta"]) or not es[0]["paso"] or es[0]["ms"] < conf["relevo"]["desde"]:
                continue  # lo último: cierra su primer paso antes de abrirse, y eso no cuadra
            silla = sentado(es[0]["quien"], es[0]["ms"] // 1000)
        except NoVale:
            continue  # no es una carrera de verdad
        if silla is None:
            continue
        try:
            if mal_comienzo(conf, es, e, red, parches, pagada, lambda w: nota_de(red, cad, fichero, w), sentado, lambda k, h: solo_cadena(base, k, h), receta=receta):
                continue
        except (NoVale, OSError) as x:
            falta = str(x)
        l.append({"carrera": i, "ultimo": es[-1]["id"], "puesto": silla + 1, "falta": falta, "_": (conf, es)})
    if len(l) > 1:
        sitio, va = orden_de_la_semana(azar(ronda_del_orden(red, e))), {}
        for x in l:
            conf, es = x["_"]
            try:
                va[x["carrera"]] = turno(conf, es, sitio[x["puesto"] - 1], hasta, dia, tomada(conf, es)["pocos"], sentado(es[0]["quien"], hasta // 1000 - 1) != x["puesto"] - 1)
            except NoVale:
                pass  # tampoco es una carrera de verdad
        l = sorted((x for x in l if x["carrera"] in va), key=lambda x: va[x["carrera"]])
    return [sin(x, {"_"}) for x in l]


def la_que_vale(l: list[dict], contar) -> tuple[dict | None, list[dict]]:
    """De las de `por_turno`, la primera que cuadra y tiene trabajo comprobado o, si no lo tiene ninguna, la primera que cuadra; y aquellas de antes de las que no se puede saber. `contar`: lo que enseñó cada cuenta en una; NoVale si no cuadra, y
    OSError si falta algo. Las que van detrás ni se miran."""
    vacia, faltan = None, []
    for x in l:
        try:
            u = None if x["falta"] else contar(x)
        except NoVale:
            continue
        except OSError:
            u = None
        if u is None:
            faltan.append(x)
        elif any(u.values()):
            return x, faltan
        else:
            vacia = vacia or x
    return vacia, faltan


def solo_cadena(base: str, conf_id: str, huella="") -> tuple[dict, list[dict]]:
    """Los ajustes y los apuntes de una carrera, hasta donde los tenga un puesto. `huella`: de sus cadenas, la que pasó por ahí."""
    raiz = f"{base}/v1/carrera/{conf_id}"
    conf, es, antes = ajustes(c2.bajar(f"{raiz}/mesa.json")), [], conf_id
    for l in filter(bytes.strip, (la_cadena(raiz, f"huella={huella}") if huella else c2.bajar(f"{raiz}/apuntes.jsonl")).split(b"\n")):
        x = eslabon(l) | {"linea": l}
        pide(x["anterior"] == antes, "la cadena de la carrera que se sigue está rota")
        es.append(x)
        antes = x["id"]
    return conf, es


def parten(manifiestos: list[dict]) -> set[str]:
    """De dónde puede partir una carrera: de lo aprendido que llevan esos modelos, tal como salió de entrenar. El motor abre otro fichero con los mismos números, y la ficha dice los dos. «» es de cero."""
    return {(p.get("aprendido") or p.get("sha256") or "").lower() for p in (m.get("parche") or {} for m in manifiestos)}


def ia_de(red: dict, fichero, nombre: str) -> dict:
    """Qué carreras son las de una IA (su receta), con qué vocabulario se leen sus respuestas y de qué parte. La de red.json va escrita en su perfil; las demás, en su fichero de aspirante."""
    if nombre == (red.get("aspirante") or ""):
        return {"receta": "", "vocabulario": "", "parte_de": ""} | red["perfil"]["ensenar"]
    from aspirantes import leer as leer_aspirante
    return {"parte_de": ""} | leer_aspirante(fichero(nombre))


def de_un_puesto(red: dict, cad, base: str, fichero, e: int, carrera: str, ultimo: str | None, nota: str | None, parches, pagada, sentado, ia="", manda=lambda w: "", azar=None) -> dict:
    """Lo que hay que pagar por enseñar en una época, para contable2: comprueba que esa carrera se podía pagar y vuelve a poner todas las notas.
    `fichero`: da un fichero de la red por su sha256. `parches` y `pagada`: ver mal_comienzo. `sentado`: qué puesto ocupaba una cuenta en un segundo, o None.
    `ia`: a cuál se enseñaba, por su nombre. `manda`: cuál era la de la red en una época. Si es otra, `ia` es una aspirante: sus carreras las abre quien quiera, siguen solo a las suyas y tienen su propia nota.
    `azar`: el valor de una ronda pública. Con él se mira que los ejercicios salgan de una de poco antes de abrir la carrera; si no se da, no se mira."""
    import tempfile
    from os import environ

    from enjambre import ejercicios, registros
    p, dia, ini = ia_de(red, fichero, ia), red["perfil"]["dia"], red["contratos"]["genesis"] + e * 7 * red["perfil"]["dia"]
    desde, hasta, corte = 1000 * ini, 1000 * (ini + 7 * dia), 1000 * (ini + 17 * dia)
    suya = lambda w: manda(w) != ia  # en esa época era una aspirante
    nota_en = lambda w: nota_de(red, cad, fichero, w, ia if suya(w) else "")
    epoca = lambda t: (t - red["contratos"]["genesis"]) // (7 * dia)
    aprobada = nota_en(e)
    pide((aprobada or {}).get("sha256") == nota, "la nota de esa semana no es la que está aprobada en el Registro")
    if suya(e):
        # De una aspirante cuenta solo lo que hay hasta el apunte de su nota. La abre cualquiera: si contara hasta donde acabe, enseñaría un final distinto a cada puesto y nadie juntaría seis firmas.
        pide(aprobada, "a una aspirante no se le paga sin su nota")
        pide(ultimo in (None, aprobada["apunte"]), "las cuentas de una aspirante llegan hasta el apunte de su nota, y esas dicen otro")
        ultimo = aprobada["apunte"]
    with tempfile.TemporaryDirectory(prefix="carrera-") as t:
        d = Path(t)
        conf, es = bajar(base, carrera, ultimo, desde, hasta, d)
        pide(es and es[-1]["ms"] < corte, "el último apunte es de después del cierre de esa semana")
        pide((conf.get("aspirante") or "") == ia, "en esa carrera se enseña a otra IA")
        pide(not suya(e) or "final" in conf["relevo"], "la carrera de una aspirante tiene que decir cuántos pasos del final son solo de repasos: sin eso, lo firmado en una se podría copiar en otra")
        pide(not p["receta"] or conf["receta"] == p["receta"], "esa carrera no sigue la receta de esa IA")
        # Una aspirante parte de lo aprendido que dice su fichero o, si no dice nada, del modelo tal como es; y su cadena acaba en una carrera suya con nota: es lo que se pagó, o se pudo pagar.
        mal = mal_comienzo(conf, es, e, red, lambda w: {p["parte_de"]} if suya(w) else parches(w), lambda w: (nota_en(w) or {}).get("carrera") if suya(w) else pagada(w), nota_en,
                           lambda q, t: 0 if suya(epoca(t)) else sentado(q, t), lambda i, h: solo_cadena(base, i, h), receta=p["receta"])
        pide(not mal, "esa carrera no se podía pagar: " + mal)
        if aprobada:
            pide(aprobada["carrera"] == carrera and aprobada["apunte"] in {x["id"] for x in es}, "la nota es de otra carrera")
        else:
            pide(es[0]["paso"] and sentado(es[0]["quien"], es[0]["ms"] // 1000) is not None, "sin nota, solo se paga una carrera que abriera uno de los nueve puestos")
            pide(semana_de(red, conf["relevo"].get("desde")) == e, "sin nota, solo se paga una carrera que se abriera para esa semana")
        voc = ""
        if p["vocabulario"]:
            (d / "tokenizer.json").write_bytes(fichero(p["vocabulario"]))
            voc = d
        local = red["perfil"]["nombre"] == "local"
        if local:
            sys.path.extend(x for x in environ.get("RED_PYTHONPATH", "").split(":") if x)
        de = None
        if azar and (ia or not local):  # los de la IA de siempre no se miran en una red de pruebas: allí no salen de lo que practica
            try:
                n = ejercicios.ronda(conf)
            except ejercicios.NoSon as x:
                raise NoVale(str(x)) from None
            pide(azar(n).hex() == conf["azar"], f"el azar de sus ejercicios no es el de la ronda {n}")
            de = d / "aspirante.json" if ia else ""
            if ia:
                de.write_bytes(fichero(ia))
        dice = registros.comprobar(d, carrera, desde, hasta, vocabulario=voc, corrector=local and environ.get("RED_CORRECTOR") or registros.CORRECTOR, ejercicios_de=de)
        pide(dice["ultimo"] == ultimo, "la cadena no acaba donde dicen las cuentas")
        # De qué puesto es la semana, que va en las cuentas de la de la red: del que tenía entonces quien cerró su primer paso. De ninguno, si después la tomó otra mesa sin la gente.
        silla = None if suya(e) or not es[0]["paso"] or es_de_nadie(dice, es, hasta, (aprobada or {}).get("apunte")) else sentado(es[0]["quien"], es[0]["ms"] // 1000)
        empresa, admitidas = {x.lower() for x in red["cuentas_empresa"]}, {x.lower() for x in red.get("cuentas_admitidas") or ()}
        u = ensenado(d, ultimo, desde, hasta, [x["nombre"] for x in dice["malas"]], lambda c: c in empresa or bool(admitidas) and c not in admitidas)
    return {"carrera": carrera, "ultimo": ultimo, "nota": nota, "puesto": None if silla is None else silla + 1, "mejora": sin_lo_ya_dicho(aprobada, lambda w: nota_de(red, cad, fichero, w, ia if suya(e) else "")), "unidades": u, "malas": dice["malas"]}


def nota_de(red: dict, cad, fichero, e: int, aspirante="") -> dict | None:
    """La nota aprobada de una semana, o None. Una aprobada cuando ya se podían cerrar las cuentas no cuenta, ni un fichero que no sea la nota de esa semana. La de una aspirante se aprueba aparte, con su nombre."""
    from .nota import leer as leer_nota
    c, p = red["contratos"], red["perfil"]
    a = c.get("registro") and cad.aprobado(f"rv1/nota/{aspirante}/{e}" if aspirante else f"rv1/nota/{e}")
    if not a or a[1] >= c["genesis"] + (7 * (e + 1) + 30) * p["dia"]:
        return None
    n = leer_nota(fichero(a[0], a[2]))
    return n | {"sha256": a[0]} if n and n["red"] == c["liquidador"].lower() and n["semana"] == e and n.get("aspirante", "") == aspirante else None


def sin_lo_ya_dicho(n: dict | None, de) -> int:
    """La mejora que se paga por una nota: la que dice, menos la más alta de las 40 semanas anteriores que se compare con lo mismo. Mientras la IA de todos no cambia, cada nota vuelve a medir todo lo aprendido
    desde entonces: sin esto, una mejora se pagaría otra vez cada semana. `de`: da la nota de una semana, o None."""
    if not n or not n["mejora"]:
        return 0
    otras = [x for x in map(de, range(max(0, n["semana"] - SEMANAS_DE_ANTES), n["semana"])) if x and x.get("antes") == n.get("antes")]
    return max(0, n["mejora"] - max((x["mejora"] for x in otras), default=0))


def main() -> None:
    a = sys.argv[1:]
    if len(a) == 2 and a[0] == "receta":
        return print(ajustes(Path(a[1]).read_bytes())["receta"])
    if len(a) not in (4, 5):
        raise SystemExit(__doc__)
    malas = [x["nombre"] for x in leer(Path(a[4]).read_bytes())["malas"]] if len(a) == 5 else ()
    print(json.dumps(ensenado(a[0], a[1], int(a[2]), int(a[3]), malas)))


if __name__ == "__main__":
    main()
