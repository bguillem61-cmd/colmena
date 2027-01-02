"""Comprobar una carrera abierta con solo sus registros, sin los gradientes: que nadie haya tocado nada y que las notas sean las que tocan.

    python -m enjambre.cadena comprobar CARPETA [--carrera ID] [--desde MS] [--hasta MS] [--vocabulario tokenizer.json|MODELO.gguf] [--corrector modulo:funcion]
                                                          [--azar-de RONDAS.json]

Hacen falta mesa.json, manifiesto.json, banco.jsonl, apuntes.jsonl y respuestas/. Si están historia.jsonl, repasos.jsonl o estado.json, tienen que decir lo mismo que la cadena.

- La cadena se comprueba entera: firmas, enlaces, sorteos, votos, y que cada aporte y cada repaso lo firmó su cuenta.
- De los aportes de los apuntes de esas horas (`--desde` <= ms < `--hasta`), también de los que esperan, se comprueba que sus respuestas son las del apunte y se vuelven a poner **todas** las notas.

Sale con 0 y escribe un JSON: `carrera`, `apuntes`, `ultimo` (el sha256 del último apunte) y `malas`, los aportes que dicen alguna nota que no es, o contestan un ejercicio que no les tocaba. Y a qué
hora, en milésimas, tomó el mando otra mesa por primera vez sin que se pueda saber que la gente la quería (0, nunca): `pocos`, con los votos de la mitad del trabajo o menos; `pronto`, con los de más, pero
en los primeros pasos, cuando la mitad la junta cualquiera. Si algo no cuadra, sale con 1 y dice qué. Lo que no mira: los números del añadido, que eso lo rehace cada mesa (relevo.py), ni si el azar publicado es el de drand (`azares`: cuántos lleva).
Solo biblioteca estándar.
"""

from __future__ import annotations

import argparse
import functools
import gzip
import hashlib
import json
import struct
import sys
from array import array
from importlib import import_module
from pathlib import Path

from . import cadena as ca
from . import cuentas as cu
from .cadena import Falsa, pide

CORRECTOR = ""  # el de cada ejercicio; otro, solo en pruebas


class Roto(RuntimeError):
    """Aquí no se puede corregir. Es cosa de este ordenador, no de la carrera."""


def corregir(ejercicio: dict, texto: str):
    """La nota de una respuesta con el corrector que pide su ejercicio, como hace cada equipo: los de Reasoning Gym con el suyo y los nuestros con el nuestro."""
    if str(ejercicio.get("corrector", "")).startswith("gimnasio/"):
        from banco import gimnasio  # solo si hace falta: necesita Reasoning Gym
        return gimnasio.corregir(ejercicio, texto)
    from comun import correctores
    return correctores.corregir(ejercicio, texto)


def funciona(ejercicios) -> None:
    """Que se pueda corregir lo que hay en esos ejercicios: uno de cada tarea, leídos de uno en uno, que son miles. Si no, lanza lo que falle: un puesto sin su corrector no puede decir que todos
    mienten, y cerrar la semana sin pagar a nadie."""
    vistas = set()
    for e in ejercicios:
        gimnasio = str(e.get("corrector", "")).startswith("gimnasio/")
        if (que := gimnasio and e.get("tipo")) in vistas:
            continue
        vistas.add(que)
        if not gimnasio:
            from comun import correctores  # noqa: F401
            continue
        from banco import gimnasio as g
        try:
            g.funciona([e])
        except RuntimeError as x:
            raise Roto(str(x)) from None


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
        if modo not in ("ByteLevel", "Fuse"):
            raise SystemExit(f"no sé leer el vocabulario de {ruta}: junta las fichas con {modo!r}")
        # Todas seguidas, y dónde empieza cada una: en un diccionario, las 250.000 del modelo grande ocupan 60 MB, y un puesto puede ir en un servidor de 1 GB.
        self.n, todas, self.desde = max(fichas, default=-1) + 1, bytearray(), array("I")
        for i in range(self.n):
            self.desde.append(len(todas))
            if x := fichas.get(i):
                todas += bytes(letras[c] for c in x) if modo == "ByteLevel" and all(c in letras for c in x) else x.encode()
        self.desde.append(len(todas))
        self.todas = bytes(todas)

    def ficha(self, i: int) -> bytes:
        """Vacía si no existe: así un número inventado no tumba a quien lo lee."""
        return self.todas[self.desde[i]:self.desde[i + 1]] if 0 <= i < self.n else b""

    def texto(self, fichas) -> str:
        return b"".join(map(self.ficha, fichas)).decode("utf-8", "replace")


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
        except (ImportError, MemoryError, OSError):  # eso no es de la respuesta: es que aquí no se puede corregir
            raise
        except Exception:  # noqa: BLE001  una respuesta que el corrector no puede ni leer no está bien, y no para lo de los demás
            return 0
        return int(bool(n.robusta) and bool(n.limpia))

    def _otra_vez(self, e: str, y: dict) -> int:
        """Antes de decir que alguien miente, que el corrector siga funcionando."""
        if self.corregir is corregir:
            funciona([self.banco[e]])
        return self.nota(e, y)

    def verdad(self, cab: dict) -> bool:
        """¿Contesta los ejercicios que le tocaban, y dice de cada respuesta la nota que es?"""
        return all(g["e"] == self.ejercicio(h["i"]) and all(n == self.nota(g["e"], y) or n == self._otra_vez(g["e"], y) for n, y in zip(g["n"], g["r"])) for h, g in zip(cab["huecos"], cab["respuestas"]))


def una_a_una(f: Path):
    """Las líneas enteras de un fichero: si se copió mientras crecía, la última puede estar a medias. Sin tenerlo entero en la memoria."""
    with open(f, "rb") as g:
        for l in g:
            if l.endswith(b"\n") and l != b"\n":
                yield json.loads(l)


def lineas(f: Path) -> list[dict]:
    return list(una_a_una(f))


class Banco:
    """Los ejercicios de una carrera por su identificador, leídos cuando hacen falta: con los 24.000 de una semana en la memoria serían 80 MB."""

    def __init__(self, f: Path):
        self.f, self.donde, p = open(f, "rb"), {}, 0
        for l in self.f:
            if l.endswith(b"\n") and l != b"\n":
                self.donde[json.loads(l)["id"]] = p
            p += len(l)
        self.uno = functools.lru_cache(maxsize=512)(self._uno)

    def _uno(self, ident: str) -> dict:
        self.f.seek(self.donde[ident])
        return json.loads(self.f.readline())

    def __getitem__(self, ident: str) -> dict:
        return self.uno(ident)

    def __iter__(self):
        return iter(self.donde)


def olvidar(e: ca.Apunte) -> None:
    """De un apunte ya sumado solo hace falta quién, cuándo y qué azar publicó. Una semana de veinte equipos son 22.000 aportes, y sus apuntes enteros, 150 MB."""
    e.s, e.votos, e.c = {}, [], {k: e.c[k] for k in ("ms", "azar", "paso") if k in e.c}


def tomada(cad: ca.Cadena) -> dict:
    """Cuándo tomó el mando por primera vez, en una cadena ya comprobada, una mesa a la que no consta que siguiera la gente. Para eso basta con una cuenta que haya trabajado algo en una carrera de la que se
    fueron todos, y desde ahí puede alargarla y llenarla a solas: lo que venga detrás no es de quien la abrió (interno/libro/turno.go y premios/semana.py)."""
    la = lambda vale: next((e.c["ms"] for e in cad.es if e.pocos and vale(e)), 0)
    return {"pocos": la(lambda e: not e.pronto), "pronto": la(lambda e: e.pronto)}


def comprobar(carpeta, carrera="", desde=0, hasta=1 << 62, vocabulario="", corrector=CORRECTOR, sabidas=None, ejercicios_de=None, reloj="") -> dict:
    """Lanza Falsa si algo no cuadra. `sabidas`: {ronda: azar} de drand, para comparar el que publica la carrera; si falta alguna, lanza cadena.Faltan. None: eso no se mira.
    `ejercicios_de`: el fichero de la aspirante a la que se enseña, o vacío si es la IA con la que nació la red; los ejercicios tienen que ser los que salen de lo que practica y de una ronda pública. None: no se mira.
    `reloj`: el de la red (niveles.py). Con él se rehace también la lista de lo que practica, desde la carrera a la que sigue, y se apunta lo que se ha acertado en esta."""
    d = Path(carpeta)
    conf = json.loads((d / "mesa.json").read_text(encoding="utf-8"))
    ident = cu.sha(cu.linea({k: v for k, v in conf.items() if k != "id"}).encode())
    pide(conf.get("relevo") and conf["id"] == ident, "mesa.json no es de una carrera abierta, o está cambiado")
    pide(carrera in ("", ident), f"es otra carrera: {ident}")
    for n in ("manifiesto.json", "banco.jsonl"):
        pide(cu.sha((d / n).read_bytes()) == conf[n.split(".")[0]], f"{n} no es el de la carrera")
    if ejercicios_de is not None:
        _los_que_tocan(d, conf, ejercicios_de, sabidas, reloj)
    voc = vocabulario or (d if (d / "tokenizer.json").exists() else "")
    pide(voc, "falta el vocabulario del modelo, para leer las respuestas: --vocabulario tokenizer.json, o el modelo en GGUF")
    mod, _, f = corrector.partition(":")
    if not mod:
        funciona(una_a_una(d / "banco.jsonl"))
    notas = Notas(conf, Banco(d / "banco.jsonl"), Vocabulario(voc).texto, getattr(import_module(mod), f) if mod else corregir)
    cad, malas, vistos, historia, repasos, suyas, buenos = ca.Cadena(conf), [], set(), [], [], [], set()  # `buenos`: los aportes que otro repasó enteros, con todas las notas iguales
    con = {n: (d / f"{n}.jsonl").exists() for n in ("historia", "repasos")}  # solo los tiene una mesa
    for n, s in enumerate(una_a_una(d / "apuntes.jsonl")):
        try:
            e = ca.leer_apunte(s)
            cad.comprobar(e)
            if e.tipo == "paso":
                for r in e.c["repasos"]:
                    pide(cad.firmado(r), "un repaso no lo firmó quien dice")
                    if r["bien"] and r["notas_iguales"] == 1:
                        buenos.add(r["de"])
                for x in e.c["aportes"] + e.c["espera"]:
                    if x["id"] not in cad.ids:
                        pide(cad.firmado(x), f"el aporte {x['nombre']} no lo firmó quien dice")
                    if desde <= e.c["ms"] < hasta and x["id"] not in vistos:
                        vistos.add(x["id"])
                        suyas.append((n, {k: x[k] for k in ("id", "nombre", "cuenta", "paso", "resp")} | {"js": array("H", x["js"])}))
                if con["historia"]:
                    historia.append(ca.linea_historia(e.c))
                if con["repasos"]:
                    repasos += [l for l, _ in ca.lineas_repasos(cad, e.c)]
            cad.sumar(e)
            olvidar(e)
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
    # Lo que otro equipo dio por bueno y aquí sale falso, si es más de la mitad, se dice, pero no para el pago: unas cuentas que mientan y se den por buenas entre ellas dejarían a todos sin cobrar esa
    # semana. Que falle este ordenador ya se ha mirado: antes de empezar (`funciona`) y otra vez antes de cada nota que sale falsa (`Notas._otra_vez`).
    repasados, falsos = {x["nombre"] for _, x in suyas if x["id"] in buenos}, {x["nombre"] for x in malas}
    if 2 * len(repasados & falsos) > len(repasados):
        print(f"OJO: de {len(repasados)} aportes que otros equipos repasaron enteros y dieron por buenos, aquí salen con notas falsas {len(repasados & falsos)}: mienten también quienes los repasaron",
              file=sys.stderr)
    for n, sale in (("historia", historia), ("repasos", repasos)):
        pide(not con[n] or lineas(d / f"{n}.jsonl") == sale, f"{n}.jsonl no dice lo que dice la cadena")
    if (d / "estado.json").exists():
        dice = {n: q["fuera"] for n, q in json.loads((d / "estado.json").read_text(encoding="utf-8"))["equipos"].items() if q["fuera"]}
        pide(dice == {n: q["fuera"] for n, q in cad.cuentas.items() if q["fuera"]}, "estado.json no echa a los mismos que la cadena")
    elif d.name.startswith("corte-"):  # con esta carpeta se hace después el cuaderno (cuaderno_comun.py), que tiene que saber a quién se echó
        (d / "estado.json").write_text(json.dumps({"equipos": {n: {"fuera": q["fuera"]} for n, q in sorted(cad.cuentas.items())}}, ensure_ascii=False), encoding="utf-8")
    if reloj and ejercicios_de is not None:
        from . import niveles
        niveles.apuntar(d, _de_verdad(d), conf, reloj)
    return {"carrera": ident, "apuntes": len(cad.es), "ultimo": cad.ultimo, "malas": malas, **tomada(cad), "pasos": cad.paso, "fin": cad.fin, "aportes": len(vistos), "notas": notas.puestas, "azares": sum(len(e.c["azar"]) for e in cad.es if e.tipo == "paso")}


def _de_verdad(d: Path) -> Path:
    """La carpeta de una carrera. Un puesto comprueba cada semana en una de paso, dentro de ella."""
    return d.parent if d.name.startswith("corte-") else d


def _la_lista(d: Path, conf: dict, de: str, reloj: str) -> bool:
    """Lo que practica una carrera que sigue a otra no lo elige quien la abre: sale de lo que se acertó en aquella. Falso si aquí no se puede saber."""
    from . import ejercicios, niveles

    siempre = ejercicios.de_quien(de)[1]
    try:
        toca = niveles.la_que_toca(_de_verdad(d).parent / conf["sigue_a"], siempre, reloj, conf["huella"], conf["azar"])
    except niveles.SinMedir as e:  # aquí no se puede calcular; los puestos que sí pueden, lo miran
        print(f"OJO: no sé si lo que practica es lo que toca: {e}", file=sys.stderr)
        return False
    pide(niveles.lista_de(conf, siempre) == toca, "lo que practica no es lo que sale de la carrera a la que sigue")
    return True


def _los_que_tocan(d: Path, conf: dict, de: str, sabidas, reloj="") -> None:
    """Fabricarlos otra vez tarda alrededor de un minuto, y de una carrera no cambian: se hace una vez, y se apunta."""
    from . import ejercicios

    hecho = _de_verdad(d) / "ejercicios.json"
    try:
        n = ejercicios.ronda(conf)
        if sabidas is not None:
            if str(n) not in sabidas:
                raise ca.Faltan([n])
            pide(sabidas[str(n)] == conf["azar"], f"el azar de sus ejercicios no es el de la ronda {n}")
        if not hecho.exists() or json.loads(hecho.read_text(encoding="utf-8")) != conf["banco"]:
            se_sabe = not reloj or not conf.get("sigue_a") or _la_lista(d, conf, de, reloj)
            ejercicios.aparte(conf, de, d, 1)()  # en otro proceso, con su tiempo: una lista hecha para que no se acabe de fabricar no para a quien paga
            if se_sabe:
                try:
                    hecho.write_text(json.dumps(conf["banco"]), encoding="utf-8")
                except OSError:  # se volverá a mirar
                    pass
    except ejercicios.NoSon as e:
        raise Falsa(str(e)) from None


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
        return cab["equipo"] == x["cuenta"] and cab["paso"] == x["paso"] and [h["j"] for h in cab["huecos"]] == list(x["js"]) and notas.verdad(cab)
    except (ImportError, MemoryError, OSError, Roto):  # no se puede corregir aquí: eso no lo ha hecho él
        raise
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
    q.add_argument("--ejercicios-de", metavar="ASP.json", help="mira también que los ejercicios sean los que salen de una ronda pública y de lo que practica esa aspirante; vacío, la IA con la que nació la red")
    q.add_argument("--reloj", default="", metavar="GENESIS:SEMANA:DIA", help="con --ejercicios-de: el de la red, en segundos. Mira también que la lista de lo que practica sea la que sale de la carrera a la que sigue (niveles.py)")
    q.add_argument("--azar-de", type=Path, metavar="FICHERO", help="{ronda: azar} de drand, con su firma ya comprobada. Si falta alguna, sale con 7 y dice cuáles: {\"faltan_rondas\": […]}")
    a = p.parse_args()
    try:
        sabidas = json.loads(a.azar_de.read_text(encoding="utf-8")) if a.azar_de else {}
        print(json.dumps(comprobar(a.carpeta, a.carrera, a.desde, a.hasta, a.vocabulario, a.corrector, sabidas, a.ejercicios_de, a.reloj), ensure_ascii=False))
        return 0
    except ca.Faltan as x:
        print(json.dumps({"faltan_rondas": x.args[0]}))
        return 7
    except (Falsa, ValueError, KeyError, TypeError) as e:
        print(f"NO CUADRA: {e if isinstance(e, Falsa) else f'{type(e).__name__} {e}'}", file=sys.stderr)
        return 1
    except (ImportError, MemoryError, OSError, RuntimeError) as e:  # no se sabe si cuadra: se intentará otra vez
        print(f"NO PUEDO COMPROBARLA: {type(e).__name__} {e}", file=sys.stderr)
        return 3
