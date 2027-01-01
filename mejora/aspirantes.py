"""Una IA que alguien propone para la red, descrita entera en un fichero (interno/aspirantes, en Go, es lo mismo y se comprueban uno a otro).

    python3 -m aspirantes ver FICHERO          la lee, dice su nombre (el sha256 del fichero) y qué practica
    python3 -m aspirantes preparar --manifiesto F --config F --tareas F --vocabulario SHA --salida asp.json
        escribe una nueva. La receta sale de abrir una carrera suya de prueba, y de cada tarea y nivel se fabrica un ejercicio: así se ve que existen. Pide numpy y Reasoning Gym

Solo hay una forma de escribir cada una: los campos por su orden, sin espacios y con las letras tal cual. Los JSON que lleva dentro (`manifiesto`, `config`, `serie`, `tareas`) van como texto, para que su
sha256 sea el del fichero de verdad.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
import tempfile
import unicodedata
from pathlib import Path

CAMPOS = ("v", "nombre", "manifiesto", "config", "vocabulario", "serie", "tareas", "receta", "pide", "parte_de", "fuentes", "cuaderno")
QUIZA = ("parte_de", "fuentes", "cuaderno")  # si no los hay, no se escriben
MAXIMO = 64 << 10
# Las tareas del gimnasio que no practica nadie nunca: con ellas mira el examen si una IA empeora en lo demás (banco/gimnasio.py). Una que las practicase lo taparía.
RESERVADAS = ("bf", "calendar_arithmetic", "course_schedule", "dice", "graph_color", "group_anagrams", "jugs", "n_queens", "quantum_lock", "rectangle_count", "self_reference", "word_ladder")
SHA, TAREA = re.compile("[0-9a-f]{64}"), re.compile("[a-z0-9_]{1,40}")
# Con qué ajustes se abren sus carreras: los del programa (datos/grande/de_serie.json), escritos igual. Quien la presenta solo elige lo que va entre paréntesis, el formato y las piezas. Lo demás decide qué
# se paga: cuánto se repasa, y con qué se da por bueno. Es la misma línea que en interno/aspirantes, en Go.
SERIE = re.compile(r'''\{"ajustes":\{"formato":"(?:q4|fp8)","objetivo":"escrita","objetivos":"[a-z_]{1,20}","r":([0-9]{1,2}),"lr":([0-9.e-]{1,12}),"respuestas":8,"max_fichas":([0-9]{3,4}),"segundos":([0-9]{2,4}),"huecos":([0-9]{2,5}),"plazo":([0-9]{2,5}),"repasar_cada":2,"tope_ficha":3\.0,"coseno_min":0\.7,"filtrar":"no","imitar":"no","apartar":800,"repetir":"si","guardar":"si","equipos_al_empezar":([0-9]{1,2}),"espera_equipos":10\.0\},"relevo":\{"azar":"drand"\},"ejercicios":([0-9]{4,5})\}''')
ENTRE = ((4, 64), (1e-6, 1e-3), (512, 2048), (60, 3600), (64, 65_536), (60, 14_400), (1, 10), (2000, 24_000))
MODELO_DE_PRUEBA = 64 << 20  # bytes: los de solo pruebas son minúsculos, y no pueden ganar a nadie


class NoVale(ValueError):
    """Esa aspirante no vale, y por qué."""


def pide(bien, que: str) -> None:
    if not bien:
        raise NoVale(f"esa aspirante no vale: {que}")


def compacto(o) -> str:
    return json.dumps(o, ensure_ascii=False, separators=(",", ":"))


def practica(tareas: dict) -> str:
    """El texto de lo que practica, como va en el fichero: {"tarea": [niveles]}, por orden."""
    return compacto({t: sorted(tareas[t]) for t in sorted(tareas)})


def escribir(a: dict) -> bytes:
    return compacto({k: ({"tarjeta_gb": a[k]["tarjeta_gb"], "memoria_gb": a[k]["memoria_gb"]} if k == "pide" else a[k]) for k in CAMPOS if k not in QUIZA or a.get(k)}).encode()


def nombre(b: bytes) -> str:
    return hashlib.sha256(b).hexdigest()


def _raro(t: str) -> bool:
    return any(c != "\n" and unicodedata.category(c) == "Cc" or c in "\u2028\u2029\ufffd" for c in t)


def vale_serie(serie: str, modelo: dict) -> bool:
    """¿Son esos los ajustes de todas? A los modelos minúsculos de las pruebas solo se les mira cuántos ejercicios piden: volver a fabricarlos ocupa memoria."""
    if modelo["origen"] == "solo-pruebas" and modelo["bytes"] <= MODELO_DE_PRUEBA:
        n = json.loads(serie)["ejercicios"]
        return type(n) is int and 1 <= n <= ENTRE[-1][1]
    m = SERIE.fullmatch(serie)
    return bool(m) and all(a <= float(x) <= b for x, (a, b) in zip(m.groups(), ENTRE))


def reglas(conf: dict) -> str:
    """De los ajustes de una carrera, el sha256 de los que deciden qué se paga y no puede elegir nadie: ni quien propone una IA ni quien abre su carrera. Los de la red, en datos/grande/receta.json."""
    from premios import semana
    a, r = semana.sin(conf["ajustes"], semana.APARTE_AJUSTES | {"r", "objetivos", "formato", "max_fichas"}), semana.sin(conf["relevo"], semana.APARTE_RELEVO)
    return semana.huella({"ajustes": a, "relevo": semana.sin(r, {"sin_repasar"} if r.get("sin_repasar") == semana.VECES else set())})


def leer(b: bytes) -> dict:
    """La aspirante de un fichero. Si no está escrita como toca, o le falta algo, NoVale."""
    pide(len(b) <= MAXIMO, "ocupa demasiado")
    try:
        a = json.loads(b)
        bien = type(a) is dict and set(a) <= set(CAMPOS) and escribir(a) == b
    except (ValueError, KeyError, TypeError):
        bien = False
    pide(bien, "no está escrita en la forma acordada")
    textos = [a[k] for k in ("nombre", "manifiesto", "config", "serie", "tareas")]
    pide(all(type(t) is str and t and not _raro(t) for t in textos), "le falta un texto, o lleva letras que no se admiten")
    pide(a["v"] == 1 and len(a["nombre"]) <= 80 and "\n" not in a["nombre"], "la versión o el nombre")
    sha = lambda x: type(x) is str and bool(SHA.fullmatch(x))
    pide(sha(a["vocabulario"]) and sha(a["receta"]) and all(sha(a[k]) for k in ("parte_de", "cuaderno") if k in a), "falta un sha256")
    try:
        man, _, _, tareas = (json.loads(a[k]) for k in ("manifiesto", "config", "serie", "tareas"))
        m = man["modelo"]
        pide(man["v"] == 1 and sha(m["sha256"]) and m["bytes"] > 0 and m["fuentes"] and "parche" not in man, "su manifiesto, que tiene que ser el del modelo tal como es")
        pide(vale_serie(a["serie"], m), "sus ajustes: solo puede cambiar unos pocos, y con un tope")
    except (ValueError, KeyError, TypeError) as e:
        raise NoVale(f"esa aspirante no vale: {type(e).__name__} {e}") from None
    pide(m["licencia"] in ("Apache-2.0", "MIT"), f"la licencia de su modelo es {m['licencia']!r}")
    pide(all(type(a["pide"][k]) is int and 1 <= a["pide"][k] <= n for k, n in (("tarjeta_gb", 1024), ("memoria_gb", 4096))), "no dice qué ordenador pide")
    pide(type(tareas) is dict and 1 <= len(tareas) <= 60 and practica(tareas) == a["tareas"], "lo que practica")
    for t, l in tareas.items():
        pide(t not in RESERVADAS, f"practica {t}, que es de lo que solo se examina")
        pide(TAREA.fullmatch(t) and type(l) is list and 1 <= len(l) <= 40 and all(type(n) is int and 1 <= n <= 99 for n in l) and len(set(l)) == len(l), f"lo que practica: la tarea {t[:40]}")
    pide(len(a.get("fuentes", ())) <= 8 and all(type(u) is str and u.startswith("https://") and len(u.encode()) <= 300 for u in [*a.get("fuentes", ()), *m["fuentes"]]), "las direcciones de las que se baja")
    return a


def tareas_de(ruta) -> dict[str, list[int]]:
    """{tarea: niveles}, de un fichero con eso o de lo que escribe «gimnasio elegir»."""
    t = json.loads(Path(ruta).read_text(encoding="utf-8"))
    return {k: x["niveles"] for k, x in t["tareas"].items()} if "tareas" in t else t


def receta(manifiesto: str, config: str, serie: dict, ejercicios: list[dict]) -> str:
    """La de sus carreras: se abre una, con esos pocos ejercicios, y se mira. Los ejercicios no la cambian."""
    from comun.ficheros import guardar_jsonl
    from enjambre import mesa
    from premios import semana

    with tempfile.TemporaryDirectory(prefix="aspirante-") as d:
        d = Path(d)
        (d / "man.json").write_text(manifiesto, encoding="utf-8")
        (d / "config.json").write_text(config, encoding="utf-8")
        guardar_jsonl(d / "banco.jsonl", ejercicios)
        o = [x for k, v in serie["ajustes"].items() for x in ("--" + k.replace("_", "-"), str(v))]
        antes, sys.argv = sys.argv, ["mesa", "crear", "--carpeta", str(d / "m"), "--config", str(d / "config.json"), "--manifiesto", str(d / "man.json"), "--banco", str(d / "banco.jsonl"), *o, "--apartar", "0",
                                     "--azar", "00" * 32, "--cuenta", "la-que-firma", "--relevo", json.dumps(serie["relevo"] | {"primera": "0x" + "0" * 40})]
        try:
            mesa.main()
        finally:
            sys.argv = antes
        return semana.ajustes((d / "m" / "mesa.json").read_bytes())["receta"]


def preparar(a) -> bytes:
    from banco import gimnasio as gim

    man, config, tareas = Path(a.manifiesto).read_text(encoding="utf-8"), Path(a.config).read_text(encoding="utf-8"), tareas_de(a.tareas)
    serie = json.loads(Path(a.serie or Path(__file__).with_name("datos") / "grande" / "de_serie.json").read_text(encoding="utf-8"))
    normal = json.loads((Path(__file__).with_name("datos") / "grande" / "de_serie.json").read_text(encoding="utf-8"))["ajustes"]
    serie = {"ajustes": {k: serie["ajustes"][k] for k in [*(k for k in normal if k in serie["ajustes"]), *(k for k in serie["ajustes"] if k not in normal)]}} | {k: serie[k] for k in ("relevo", "ejercicios")}
    ejercicios = []
    for t, ns in tareas.items():
        pide(t in gim.AJUSTES and t not in gim.RESERVADAS and t not in gim.VETADAS, f"la tarea {t} no existe, o no se puede practicar")
        for n in ns:
            pide(n in gim.AJUSTES[t], f"la tarea {t} no tiene el nivel {n}")
            ejercicios.append(next((e for i in range(200) if (e := gim.fabricar(t, n, "aspirante", i, gim.PARTES["practica"]))), None))
            pide(ejercicios[-1], f"de la tarea {t}, nivel {n}, no sale ningún ejercicio")
    modelo = json.loads(man)["modelo"]
    grande = modelo["bytes"] > 8e9
    x = {"v": 1, "nombre": a.nombre or modelo["nombre"], "manifiesto": man, "config": config, "vocabulario": a.vocabulario, "serie": compacto(serie), "tareas": practica(tareas), "receta": receta(man, config, serie, ejercicios),
         "pide": {"tarjeta_gb": a.tarjeta or (24 if grande else 16), "memoria_gb": a.memoria or (31 if grande else 15)}, "cuaderno": a.cuaderno}
    if a.parte_de:
        x |= {"parte_de": hashlib.sha256(Path(a.parte_de).read_bytes()).hexdigest(), "fuentes": [u for u in a.fuentes.split(",") if u]}
    b = escribir(x)
    leer(b)  # que valga
    return b


def main(argv=None) -> int:
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    s = p.add_subparsers(dest="que", required=True)
    s.add_parser("ver").add_argument("fichero", type=Path)
    q = s.add_parser("preparar")
    for o, obliga in (("--manifiesto", True), ("--config", True), ("--tareas", True), ("--vocabulario", True), ("--serie", False), ("--nombre", False), ("--parte-de", False), ("--fuentes", False), ("--cuaderno", False)):
        q.add_argument(o, required=obliga, default="")
    q.add_argument("--tarjeta", type=int, default=0)
    q.add_argument("--memoria", type=int, default=0)
    q.add_argument("--salida", type=Path, required=True)
    a = p.parse_args(argv)
    if a.que == "ver":
        b = a.fichero.read_bytes()
        x = leer(b)
        print(nombre(b), x["nombre"], "·", x["tareas"])
        return 0
    try:
        b = preparar(a)
    except NoVale as e:
        print(e, file=sys.stderr)
        return 1
    a.salida.write_bytes(b)
    print(nombre(b))
    return 0


if __name__ == "__main__":
    sys.exit(main())
