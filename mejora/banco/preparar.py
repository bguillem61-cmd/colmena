"""Prepara las «instantáneas»: la parte pequeña de cada fuente pública que usa el banco.

Se guardan en banco/instantaneas/ con el identificador original de cada dato, para que cualquiera pueda
rehacer el banco sin conexión y comprobar de dónde sale cada palabra. La elección la hace un sorteo fijo
(SHA-256), no una persona.

  COLMENA_DATOS=/carpeta/grande python -m banco.preparar [frases lexemas boe massive]
"""

from __future__ import annotations

import gzip
import hashlib
import json
import re
import sys
import tarfile
import unicodedata
import urllib.parse
from collections import Counter
from pathlib import Path

from comun.aleatorio import semilla
from comun.ficheros import RAIZ, guardar_json, guardar_jsonl, leer_json
from comun.red import bajar, carpeta_datos, pedir

SALIDA = RAIZ / "banco" / "instantaneas"
FUENTES = leer_json(RAIZ / "banco" / "fuentes.json")
LETRAS = re.compile(r"[a-záéíóúüñ]+")
# Raíces que no queremos en ejercicios públicos (violencia, sexo, insultos, drogas). Solo sirven para descartar.
VETO = re.compile(r"(?i)\b(asesin|matar|muert|suicid|viol|sex|tortur|esclav|nazi|genocid|droga|terror|bomba|cadáver|homicid|"
                  r"prostitu|porn|abus|masacr|ejecut|guerra|arma|sangr|violenc|racis|genital|orgasm|pene\b|put[ao])")


def _orden(clave: str, xs, f):
    """Ordena por sorteo público: el mismo resultado siempre y sin elegir a mano."""
    return sorted(xs, key=lambda x: semilla("instantanea", clave, f(x)))


def sin_tildes(t: str) -> str:
    """Quita las tildes de las vocales y deja la ñ y la ü."""
    return "".join(c if c in "ñÑüÜ" else unicodedata.normalize("NFD", c)[0] for c in unicodedata.normalize("NFC", t))


def _fichero(fuente: str, nombre: str) -> Path:
    f = FUENTES[fuente]
    return bajar(f["base"] + nombre, f["ficheros"][nombre], Path(nombre).name)


def _cv():
    with open(_fichero("cv", "server/data/es/wiki.es.txt"), encoding="utf-8") as f:
        for n, l in enumerate(f, 1):
            yield n, unicodedata.normalize("NFC", l.strip())


ARTICULOS = {"el": "m", "los": "m", "un": "m", "la": "f", "las": "f", "una": "f"}


def frases(cuantas=5000) -> None:
    """Frases de Common Voice sin nombres propios, cifras ni comas, y cuántas veces sale cada palabra."""
    voc: Counter = Counter()
    con_articulo: Counter = Counter()
    buenas = []
    forma = re.compile(r"[A-ZÁÉÍÓÚÑ][a-záéíóúüñ]*(?: [a-záéíóúüñ]+){5,13}\.")
    for n, l in _cv():
        ps = LETRAS.findall(l.lower())
        voc.update(ps)
        con_articulo.update(a + " " + b for a, b in zip(ps, ps[1:]) if a in ARTICULOS)
        if forma.fullmatch(l) and not VETO.search(l) and max(map(len, ps)) <= 14:
            buenas.append((n, l))
    variantes: dict[str, list[str]] = {}
    for p in voc:
        if (s := sin_tildes(p)) != p:
            variantes.setdefault(s, []).append(p)

    def tilde_unica(l: str) -> bool:
        """¿Hay tildes y ninguna duda de dónde van? Descarta el/él, esta/está, paso/pasó…"""
        ps = LETRAS.findall(l.lower())
        if all(sin_tildes(p) == p for p in ps):
            return False
        for p in ps:
            s = sin_tildes(p)
            rivales = [q for q in [s, *variantes.get(s, [])] if q != p]
            if voc[p] < 20 or any(voc[q] * 200 > voc[p] for q in rivales):
                return False
        return True

    vistas, filas = set(), []
    for n, l in _orden("cv", buenas, lambda x: x[1]):
        if l in vistas or any(voc[p] < 30 for p in LETRAS.findall(l.lower())):
            continue
        vistas.add(l)
        filas.append({"linea": n, "texto": l, "tildes": tilde_unica(l)})
        if len(filas) >= cuantas * 12:
            break
    con = [f for f in filas if f["tildes"]][: cuantas // 3]
    sin = [f for f in filas if not f["tildes"]][: cuantas - len(con)]
    guardar_jsonl(SALIDA / "frases.jsonl", sorted(con + sin, key=lambda f: f["linea"]))
    guardar_json(carpeta_datos() / "vocabulario.json", {p: c for p, c in voc.items() if c >= 3})
    guardar_json(carpeta_datos() / "articulos.json", {p: c for p, c in con_articulo.items() if c >= 2})
    print(f"frases: {len(con)} con tildes sin duda y {len(sin)} más, de {len(buenas)} posibles")


VOLCADO = "https://dumps.wikimedia.org/wikidatawiki/entities/20261223/wikidata-20261223-lexemes.json.gz"
VOLCADO_SHA1 = "38d3ad3f349e7af4f5a6f4e1b1e0918967fdee76"


def _lexemas_es():
    """Lexemas del español del volcado público de Wikidata (CC0). Es la forma recomendada de leer muchos a la vez."""
    ruta = carpeta_datos() / "lexemas-20261223.json.gz"
    if not ruta.exists():
        raise SystemExit(f"descarga antes (680 MB): curl -fSL -C - -o {ruta} {VOLCADO}")
    h = hashlib.sha1()
    with open(ruta, "rb") as f:
        while b := f.read(1 << 20):
            h.update(b)
    if h.hexdigest() != VOLCADO_SHA1:
        raise SystemExit(f"{ruta}: el contenido no es el del volcado publicado")
    with gzip.open(ruta, "rb") as f:
        for l in f:
            if b'"language":"Q1321"' in l:
                yield json.loads(l.strip().rstrip(b","))


def _etiquetas_es() -> dict[str, str]:
    """Nombre en español de cada rasgo gramatical, tal como lo da Wikidata."""
    d = json.loads(pedir("https://www.wikidata.org/w/api.php?" + urllib.parse.urlencode(
        {"action": "wbgetentities", "ids": "|".join(ETIQUETAS), "props": "labels", "languages": "es", "format": "json"}), espera=60))
    return {q: e["labels"]["es"]["value"] for q, e in d["entities"].items()}


# Tiempo verbal: conjunto exacto de rasgos, aparte de persona y número.
TIEMPOS = [("Q192613", "Q682111"), ("Q442485", "Q682111"), ("Q12547192",), ("Q501405", "Q682111"), ("Q65211247", "Q682111"),
           ("Q3502553",), ("Q3502541",)]
FORMAS = {"gerundio": ("Q1923028",), "participio": ("Q110786", "Q499327", "Q814722")}
ETIQUETAS = ["Q110786", "Q146786", "Q21714344", "Q51929049", "Q51929074", "Q192613", "Q682111", "Q442485", "Q12547192", "Q501405",
             "Q65211247", "Q3502553", "Q3502541", "Q1923028", "Q814722", "Q179230", "Q1775415", "Q499327", "Q1084", "Q24905", "P5185"]


def _formas(e) -> list[tuple[str, frozenset]]:
    return [(f["representations"]["es"]["value"], frozenset(f["grammaticalFeatures"])) for f in e["forms"] if "es" in f["representations"]]


def _tabla_verbal(e) -> dict[str, list[str]]:
    tabla: dict[str, set] = {}
    for r, g in _formas(e):
        per, nu = g & {"Q21714344", "Q51929049", "Q51929074"}, g & {"Q110786", "Q146786"}
        clave = next((n for n, x in FORMAS.items() if g == set(x)), None)
        if len(per) == len(nu) == 1:
            clave = next((" ".join([*per, *nu, *tt]) for tt in TIEMPOS if g - per - nu == set(tt)), None)
        if clave:
            tabla.setdefault(clave, set()).add(r)
    return {k: sorted(v) for k, v in sorted(tabla.items())}


def lexemas(nombres=1600, verbos=420) -> None:
    """Nombres con su género y su plural, y verbos con sus formas."""
    voc, con_articulo = leer_json(carpeta_datos() / "vocabulario.json"), leer_json(carpeta_datos() / "articulos.json")

    def genero_claro(sg: str, pl: str, g: str) -> bool:
        """El uso real (el/la, los/las, un/una) confirma el género. Quita «el agua», «el/la capital»…"""
        n = Counter()
        for a, x in ARTICULOS.items():
            n[x] += con_articulo.get(f"{a} {sg}", 0) + con_articulo.get(f"{a} {pl}", 0)
        return n[g] >= 10 and n[g] >= 0.98 * sum(n.values())

    base: dict[str, list] = {}
    vs: dict[str, list] = {}
    for e in _lexemas_es():
        lema = e["lemmas"].get("es", {}).get("value", "")
        if not LETRAS.fullmatch(lema) or voc.get(lema, 0) < 60 or VETO.search(lema):
            continue
        if e["lexicalCategory"] == "Q1084":
            gs = [c["mainsnak"]["datavalue"]["value"]["id"] for c in e["claims"].get("P5185", []) if c["mainsnak"]["snaktype"] == "value"]
            fs = _formas(e)
            base.setdefault(lema, []).append((e["id"], gs, {r for r, g in fs if "Q110786" in g}, {r for r, g in fs if "Q146786" in g}))
        elif e["lexicalCategory"] == "Q24905" and re.fullmatch(r"[a-záéíóúüñ]{2,11}[aeií]r", lema) and voc[lema] >= 150:
            vs.setdefault(lema, []).append((e["id"], _tabla_verbal(e)))
    ns = []
    for lema, v in base.items():
        gen, sg, pl = {g for x in v for g in x[1]}, {r for x in v for r in x[2]}, {r for x in v for r in x[3]}
        if len(gen) == 1 and gen <= {"Q1775415", "Q499327"} and sg == {lema} and len(pl) == 1 and lema not in pl and 4 <= len(lema) <= 14 \
                and voc.get(min(pl), 0) >= 15 and genero_claro(lema, min(pl), {"Q1775415": "f", "Q499327": "m"}[min(gen)]):
            ns.append({"lexema": min(x[0] for x in v), "lema": lema, "genero": min(gen), "plural": min(pl)})
    posibles = len(ns)
    ns = _orden("nombres", ns, lambda x: x["lema"])[:nombres]
    salida = []
    for l, v in vs.items():
        v = sorted(x for x in v if len(x[1]) >= 42 and all(LETRAS.fullmatch(y) for r in x[1].values() for y in r))
        # Un verbo repetido vale si sus tablas son iguales. Y tiene que usarse como verbo: fuera «nuclear» o «escolar».
        if v and all(x[1] == v[0][1] for x in v) and sum(voc.get(y, 0) for y in v[0][1].get("Q51929074 Q110786 Q442485 Q682111", [])) >= 25:
            salida.append({"lexema": v[0][0], "lema": l, "formas": v[0][1]})
    pv = len(salida)
    salida = _orden("verbos", salida, lambda x: x["lema"])[:verbos]
    et = _etiquetas_es() if not (SALIDA / "etiquetas.json").exists() else leer_json(SALIDA / "etiquetas.json")
    if set(et) != set(ETIQUETAS):
        raise RuntimeError(f"faltan nombres de rasgos: {set(ETIQUETAS) - set(et)}")
    guardar_json(SALIDA / "etiquetas.json", et)
    guardar_jsonl(SALIDA / "nombres.jsonl", sorted(ns, key=lambda x: x["lema"]))
    guardar_jsonl(SALIDA / "verbos.jsonl", sorted(salida, key=lambda x: x["lema"]))
    print(f"lexemas: {len(ns)} nombres de {posibles} y {len(salida)} verbos de {pv}")


MESES = "enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre".split()


def boe(cuantas=2500) -> None:
    """Títulos oficiales de leyes cuyos datos (rango, número y fecha) se pueden leer en el propio título."""
    d = json.loads(pedir("https://www.boe.es/datosabiertos/api/legislacion-consolidada?limit=-1", {"Accept": "application/json"}, espera=180))["data"]
    filas = []
    for x in d:
        t, n, f = " ".join(x["titulo"].split()), x.get("numero_oficial") or "", x["fecha_disposicion"]
        ini = f"{x['rango']['texto']} {n}, de {int(f[6:])} de {MESES[int(f[4:6]) - 1]}"
        if n and re.fullmatch(r"\d+/\d{4}", n) and t.startswith(ini) and len(t) <= 260 and f[:4] == n[-4:] and not VETO.search(t):
            filas.append({"id": x["identificador"], "titulo": t, "rango": x["rango"]["texto"], "numero_oficial": n, "fecha_disposicion": f,
                          "fecha_publicacion": x["fecha_publicacion"], "actualizado": x["fecha_actualizacion"], "ambito": x["ambito"]["texto"]})
    filas = _orden("boe", filas, lambda x: x["id"])
    total = len(filas)
    guardar_jsonl(SALIDA / "boe.jsonl", sorted(filas[:cuantas], key=lambda x: x["id"]))
    print(f"boe: {min(cuantas, total)} títulos de {total} válidos ({len(d)} normas en la lista)")


PERSONALES = {"person", "artist_name", "relation", "email_address", "email_folder", "personal_info", "player_setting", "transport_name"}


def massive(cuantas=2600) -> None:
    """Órdenes habladas de la parte de entrenamiento (nunca la de examen), sin nombres de personas."""
    ruta = _fichero("massive", "amazon-massive-dataset-1.1.tar.gz")
    with tarfile.open(ruta) as t:
        n = next(m for m in t.getmembers() if m.name.endswith("data/es-ES.jsonl"))
        todas = [json.loads(l) for l in t.extractfile(n)]
    examen = {" ".join(LETRAS.findall(x["utt"].lower())) for x in todas if x["partition"] != "train"}
    filas, vistas = [], set()
    for x in _orden("massive", [x for x in todas if x["partition"] == "train"], lambda x: x["id"]):
        c = " ".join(LETRAS.findall(x["utt"].lower()))
        hue = re.findall(r"\[(\w+) : ([^\]]+)\]", x["annot_utt"])
        if c in examen or c in vistas or len(c.split()) < 3 or VETO.search(x["utt"]) or {k for k, _ in hue} & PERSONALES:
            continue
        vistas.add(c)
        filas.append({"id": x["id"], "texto": x["utt"], "intencion": x["intent"], "ambito": x["scenario"],
                      "huecos": {k: v.strip() for k, v in hue} if len({k for k, _ in hue}) == len(hue) else None})
    guardar_jsonl(SALIDA / "massive.jsonl", sorted(filas[:cuantas], key=lambda x: int(x["id"])))
    print(f"massive: {min(cuantas, len(filas))} frases de {len(filas)} (quitadas las que coinciden con el examen)")


if __name__ == "__main__":
    for q in sys.argv[1:] or ["frases", "lexemas", "boe", "massive"]:
        {"frases": frases, "lexemas": lexemas, "boe": boe, "massive": massive}[q]()
