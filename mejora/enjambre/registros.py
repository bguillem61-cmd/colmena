"""Comprobar una carrera abierta con solo sus registros, sin los gradientes: que nadie haya tocado nada y que las notas sean las que tocan.

    python -m enjambre.cadena comprobar CARPETA [--carrera ID] [--desde MS] [--hasta MS] [--vocabulario tokenizer.json|MODELO.gguf] [--corrector modulo:funcion]
                                                          [--azar-de RONDAS.json]

Hacen falta mesa.json, manifiesto.json, banco.jsonl, apuntes.jsonl y respuestas/. Si están historia.jsonl, repasos.jsonl o estado.json, tienen que decir lo mismo que la cadena.

- La cadena se comprueba entera: firmas, enlaces, sorteos, votos, y que cada aporte y cada repaso lo firmó su cuenta.
- De los aportes de los apuntes de esas horas (`--desde` <= ms < `--hasta`), también de los que esperan, se comprueba que sus respuestas son las del apunte y se vuelven a poner **todas** las notas.

Sale con 0 y escribe un JSON: `carrera`, `apuntes`, `ultimo` (el sha256 del último apunte) y `malas`, los aportes que dicen alguna nota que no es, o contestan un ejercicio que no les tocaba. Si algo
no cuadra, sale con 1 y dice qué. Lo que no mira: los números del añadido, que eso lo rehace cada mesa (relevo.py), ni si el azar publicado es el de drand (`azares`: cuántos lleva).
Solo biblioteca estándar.
"""

from __future__ import annotations

import argparse
import gzip
import hashlib
import json
import struct
import sys
from importlib import import_module
from pathlib import Path

from . import cadena as ca
from . import cuentas as cu
from .cadena import Falsa, pide

CORRECTOR = ""  # el de cada ejercicio; otro, solo en pruebas


def corregir(ejercicio: dict, texto: str):
    """La nota de una respuesta con el corrector que pide su ejercicio, como hace cada equipo: los de Reasoning Gym con el suyo y los nuestros con el nuestro."""
    if str(ejercicio.get("corrector", "")).startswith("gimnasio/"):
        from banco import gimnasio  # solo si hace falta: necesita Reasoning Gym
        return gimnasio.corregir(ejercicio, texto)
    from comun import correctores
    return correctores.corregir(ejercicio, texto)


def _bytes_de_letra() -> dict[str, int]:
    """Los vocabularios de la familia de GPT-2 escriben cada byte con una letra que se ve: las que ya se ven se quedan igual, y las demás van desde U+0100."""
    visibles = [*range(33, 127), *range(161, 173), *range(174, 256)]
    return {chr(b): b for b in visibles} | {chr(256 + i): b for i, b in enumerate(b for b in range(256) if b not in visibles)}


class Vocabulario:
    """De números de ficha a texto, igual que la biblioteca `tokenizers`, de un tokenizer.json o del propio modelo en GGUF."""

    def __init__(self, ruta):
        ruta = Path(ruta)
        ruta = ruta / "tokenizer.json" if ruta.is_dir() else ruta
        with open(ruta, "rb") as f:
            es_gguf = f.read(4) == b"GGUF"
        letras = _bytes_de_letra()
        if es_gguf:
            modo, fichas = "ByteLevel", dict(enumerate(_fichas_gguf(ruta)))
        else:
            t = json.loads(ruta.read_text(encoding="utf-8"))
            v = t["model"]["vocab"]
            modo = (t.get("decoder") or {}).get("type")
            fichas = ({i: x for x, i in v.items()} if type(v) is dict else {i: x[0] for i, x in enumerate(v)}) | {x["id"]: x["content"] for x in t.get("added_tokens") or []}
        if modo == "ByteLevel":
            self.b = {i: bytes(letras[c] for c in x) if all(c in letras for c in x) else x.encode() for i, x in fichas.items()}
        elif modo == "Fuse":
            self.b = {i: x.encode() for i, x in fichas.items()}
        else:
            raise SystemExit(f"no sé leer el vocabulario de {ruta}: junta las fichas con {modo!r}")

    def texto(self, fichas) -> str:
        return b"".join(self.b.get(i, b"") for i in fichas).decode("utf-8", "replace")


def _fichas_gguf(ruta: Path) -> list[str]:
    """La lista de fichas que hay al principio de un modelo en GGUF."""
    simples = {0: "<B", 1: "<b", 2: "<H", 3: "<h", 4: "<I", 5: "<i", 6: "<f", 7: "<?", 10: "<Q", 11: "<q", 12: "<d"}
    with open(ruta, "rb") as f:
        def lee(n):
            if n > 1 << 28 or len(b := f.read(n)) != n:
                raise ValueError("se acaba antes de tiempo")
            return b

        def uno(t):
            if t == 8:
                return lee(struct.unpack("<Q", lee(8))[0])
            if t == 9:
                de, n = struct.unpack("<IQ", lee(12))
                if de in simples:
                    return lee(n * struct.calcsize(simples[de]))
                return [uno(de) for _ in range(n)]
            return struct.unpack(simples[t], lee(struct.calcsize(simples[t])))[0]
        try:
            _, _, _, n = struct.unpack("<4sIQQ", lee(24))
            datos = {}
            for _ in range(n):
                clave = uno(8).decode()
                datos[clave] = x = uno(struct.unpack("<I", lee(4))[0])
                if clave == "tokenizer.ggml.tokens" and datos.get("tokenizer.ggml.model") == b"gpt2":
                    return [y.decode("utf-8", "replace") for y in x]
        except (KeyError, ValueError) as e:
            raise SystemExit(f"{ruta} no se entiende: {type(e).__name__}") from None
    raise SystemExit(f"{ruta} no lleva un vocabulario de los que sé leer")


def orden(ids: list[str], azar: bytes, vuelta: int) -> list[str]:
    """En qué orden se practican los ejercicios en una vuelta a la bolsa: el de entrenar.grpo.orden_ejercicios, que necesita PyTorch para importarse."""
    return sorted(ids, key=lambda e: hashlib.sha256(b"rv1/mejora/grpo" + azar + vuelta.to_bytes(4, "big") + e.encode()).digest())


class Notas:
    """Vuelve a poner las notas de un aporte."""

    def __init__(self, conf: dict, banco: dict[str, dict], texto, corregir):
        self.a, self.azar, self.banco, self.texto, self.corregir, self.ids, self.ordenes, self.puestas = conf["ajustes"], bytes.fromhex(conf["azar"]), banco, texto, corregir, sorted(banco), {}, 0

    def ejercicio(self, i: int) -> str:
        v, k = divmod(i, len(self.ids))
        if v not in self.ordenes:
            self.ordenes = {v: orden(self.ids, self.azar, v)}
        return self.ordenes[v][k]

    def nota(self, e: str, y: dict) -> int:
        self.puestas += 1
        if y["x"] != "eog" or not y["f"]:
            return 0
        try:
            n = self.corregir(self.banco[e], self.texto(y["f"]))
        except Exception:  # noqa: BLE001  una respuesta que el corrector no puede ni leer no está bien, y no para lo de los demás
            return 0
        return int(bool(n.robusta) and bool(n.limpia))

    def verdad(self, cab: dict) -> bool:
        """¿Contesta los ejercicios que le tocaban, y dice de cada respuesta la nota que es?"""
        return all(g["e"] == self.ejercicio(h["i"]) and g["n"] == [self.nota(g["e"], y) for y in g["r"]] for h, g in zip(cab["huecos"], cab["respuestas"]))


def lineas(f: Path) -> list[dict]:
    """Las líneas enteras de un fichero: si se copió mientras crecía, la última puede estar a medias."""
    return [json.loads(l) for l in f.read_bytes().split(b"\n")[:-1] if l]


def comprobar(carpeta, carrera="", desde=0, hasta=1 << 62, vocabulario="", corrector=CORRECTOR, sabidas=None) -> dict:
    """Lanza Falsa si algo no cuadra. `sabidas`: {ronda: azar} de drand, para comparar el que publica la carrera; si falta alguna, lanza cadena.Faltan. None: eso no se mira."""
    d = Path(carpeta)
    conf = json.loads((d / "mesa.json").read_text(encoding="utf-8"))
    ident = cu.sha(cu.linea({k: v for k, v in conf.items() if k != "id"}).encode())
    pide(conf.get("relevo") and conf["id"] == ident, "mesa.json no es de una carrera abierta, o está cambiado")
    pide(carrera in ("", ident), f"es otra carrera: {ident}")
    for n in ("manifiesto.json", "banco.jsonl"):
        pide(cu.sha((d / n).read_bytes()) == conf[n.split(".")[0]], f"{n} no es el de la carrera")
    voc = vocabulario or (d if (d / "tokenizer.json").exists() else "")
    pide(voc, "falta el vocabulario del modelo, para leer las respuestas: --vocabulario tokenizer.json, o el modelo en GGUF")
    mod, _, f = corrector.partition(":")
    notas = Notas(conf, {x["id"]: x for x in lineas(d / "banco.jsonl")}, Vocabulario(voc).texto, getattr(import_module(mod), f) if mod else corregir)
    cad, malas, vistos, historia, repasos, suyas = ca.Cadena(conf), [], set(), [], [], []
    for n, s in enumerate(lineas(d / "apuntes.jsonl")):
        try:
            e = ca.leer_apunte(s)
            cad.comprobar(e)
            if e.tipo == "paso":
                for r in e.c["repasos"]:
                    pide(cu.quien(f"rv1/enjambre/repaso\n{r['id']}", r["f"]) == r["por"], "un repaso no lo firmó quien dice")
                for x in e.c["aportes"] + e.c["espera"]:
                    if x["id"] not in cad.ids:
                        pide(cu.quien(f"rv1/enjambre/aporte\n{x['id']}", x["f"]) == x["cuenta"], f"el aporte {x['nombre']} no lo firmó quien dice")
                    if desde <= e.c["ms"] < hasta and x["id"] not in vistos:
                        vistos.add(x["id"])
                        suyas.append((n, x))
                historia.append(ca.linea_historia(e.c))
                repasos += [l for l, _ in ca.lineas_repasos(cad, e.c)]
            cad.sumar(e)
        except Falsa as x:
            raise Falsa(f"apunte {n}: {x}") from None
    if sabidas is not None:
        cad.azar.comparar(cad.es, sabidas)
    for n, x in suyas:  # lo que más tarda, al final: antes se sabe si la cadena vale
        try:
            if not _suyas(d, x, notas):
                malas.append({"nombre": x["nombre"], "cuenta": x["cuenta"]})
        except Falsa as y:
            raise Falsa(f"apunte {n}: {y}") from None
    for n, sale in (("historia", historia), ("repasos", repasos)):
        pide(not (d / f"{n}.jsonl").exists() or lineas(d / f"{n}.jsonl") == sale, f"{n}.jsonl no dice lo que dice la cadena")
    if (d / "estado.json").exists():
        dice = {n: q["fuera"] for n, q in json.loads((d / "estado.json").read_text(encoding="utf-8"))["equipos"].items() if q["fuera"]}
        pide(dice == {n: q["fuera"] for n, q in cad.cuentas.items() if q["fuera"]}, "estado.json no echa a los mismos que la cadena")
    return {"carrera": ident, "apuntes": len(cad.es), "ultimo": cad.ultimo, "malas": malas, "pasos": cad.paso, "fin": cad.fin, "aportes": len(vistos), "notas": notas.puestas, "azares": sum(len(e.c["azar"]) for e in cad.es if e.tipo == "paso")}


def _suyas(d: Path, x: dict, notas: Notas) -> bool:
    """Las respuestas de un aporte: que el fichero sea el del apunte (si no, Falsa), y si son de quien dice, se entienden y llevan las notas que son. Lo que esté mal dentro es cosa de quien lo firmó:
    si por eso no cuadrara la carrera entera, un solo aporte mal escrito dejaría sin cobrar a todos."""
    f = d / "respuestas" / (x["nombre"].removesuffix(".sobre") + ".json")
    pide(f.exists() or (z := f.with_name(f.name + ".gz")).exists(), f"falta {f.name}")
    b = f.read_bytes() if f.exists() else gzip.decompress(z.read_bytes())  # un puesto las guarda comprimidas
    pide(cu.sha(b) == x["resp"], f"{f.name} no es lo que se entregó")
    try:
        cab = json.loads(b)
        ca.leer_respuestas(cab, notas.a)
        return cab["equipo"] == x["cuenta"] and cab["paso"] == x["paso"] and [h["j"] for h in cab["huecos"]] == x["js"] and notas.verdad(cab)
    except Exception:  # noqa: BLE001  sea lo que sea lo que haya escrito
        return False


def main() -> int:
    p = argparse.ArgumentParser(prog="python -m enjambre.cadena", description=__doc__.splitlines()[0])
    q = p.add_subparsers(dest="que", required=True).add_parser("comprobar")
    q.add_argument("carpeta", type=Path)
    q.add_argument("--carrera", default="", help="el identificador que tiene que tener")
    q.add_argument("--desde", type=int, default=0, metavar="MS", help="las respuestas, solo de los apuntes de esta hora en adelante")
    q.add_argument("--hasta", type=int, default=1 << 62, metavar="MS", help="y de antes de esta")
    q.add_argument("--vocabulario", default="", help="tokenizer.json, su carpeta, o el modelo en GGUF; si no se dice, el de la carpeta")
    q.add_argument("--corrector", default=CORRECTOR, help="modulo:funcion, en vez del de cada ejercicio")
    q.add_argument("--azar-de", type=Path, metavar="FICHERO", help="{ronda: azar} de drand, con su firma ya comprobada. Si falta alguna, sale con 7 y dice cuáles: {\"faltan_rondas\": […]}")
    a = p.parse_args()
    try:
        sabidas = json.loads(a.azar_de.read_text(encoding="utf-8")) if a.azar_de else {}
        print(json.dumps(comprobar(a.carpeta, a.carrera, a.desde, a.hasta, a.vocabulario, a.corrector, sabidas), ensure_ascii=False))
        return 0
    except ca.Faltan as x:
        print(json.dumps({"faltan_rondas": x.args[0]}))
        return 7
    except (Falsa, OSError, ValueError, KeyError, TypeError) as e:
        print(f"NO CUADRA: {e if isinstance(e, Falsa) else f'{type(e).__name__} {e}'}", file=sys.stderr)
        return 1
