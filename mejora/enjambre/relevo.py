"""Una mesa que cualquiera puede seguir, comprobar y relevar. Sin invitación, sin lista y sin nadie imprescindible.

La carrera es una cadena de apuntes firmados (cadena.py). La mesa que manda reparte, junta y publica un apunte por paso. Las que siguen copian cada
apunte con los aportes, tal como los firmó cada equipo, y **rehacen el paso**: la misma lista, los mismos pesos y el mismo resultado. Lo publicado se
aplica exacto, bit a bit, y por eso la huella es la misma en todas. Si algo no cuadra se paran ahí y lo dicen con su firma. Si la que manda calla o hace
trampas, los equipos votan a otra (equipo_cuenta.py), y esa sigue por donde iba. La vieja, si vuelve, sigue a la nueva.

**Cuánto se perdona al rehacer.** Dos procesadores no suman igual los últimos decimales, así que no se piden los mismos bits en lo rehecho. Los pesos, la
tasa y la norma se comparan con una millonésima de margen, y se sigue con los publicados. De cada número del añadido publicado se admite lo que se pierde
al redondear el cambio a 8 bits (medio escalón) más un 2 % de un escalón. Con eso no se cuela nada: un escalón es la 127.ª parte del mayor cambio de su
trozo, y lo que una mesa se desvíe no se acumula, porque cada mesa que sigue calcula el añadido exacto por su cuenta, a partir de los aportes firmados, y
compara con el suyo todo lo publicado hasta entonces, no solo el último cambio. Los escalones también son los suyos, no los que diga la otra.

**De quién se fía una mesa.** De nadie que no lo firme, y ni aun así de lo que diga de sí mismo. Lo que llega se mira entero al recibirlo (cadena.py) y cada cosa por separado: una mala se
salta y no impide mirar las demás. Lo que enseña un aporte se cuenta de sus respuestas, no de lo que declara. Y quien no consiga entregar algo a la que manda se lo puede dejar a
cualquiera de las que siguen, que se lo pasa: si a ella tampoco se lo admite, sin que la cadena dé un motivo, lo dice con su firma (`Recados`).

    python -m enjambre.mesa crear  --cuenta mia.clave … --relevo '{"azar": "drand"}'                     una carrera abierta
    python -m enjambre.mesa servir --cuenta mia.clave --carpeta E --puerto 8080 --url http://MI-IP:8080
    python -m enjambre.mesa seguir --de URL,URL --carpeta E --puerto 8080 --url http://MI-IP:8080         cualquiera, sin pedir permiso

La clave no puede estar dentro de la carpeta: lo que hay en ella se publica.
"""

from __future__ import annotations

import copy
import errno
import hashlib
import itertools
import json
import math
import os
import re
import shutil
import signal
import threading
import time
from collections import Counter
from contextlib import contextmanager, nullcontext, suppress
from pathlib import Path

import numpy as np

from entrenar import formatos as fo

from . import cadena as ca
from . import cuentas as cu
from . import equipo as eq
from . import firmas
from . import mesa as ms
from . import mesas as me
from . import paquetes as pq
from . import ventana
from .cadena import Falsa, pide
from .estado import Estado
from .ventana import No

QUEJAS = 5.0  # segundos que tiene en total una mesa para darle a un equipo su lista de quejas
ACABA = "la carrera está acabando, ya solo se comprueba lo hecho,"
CASI = 1e-6  # lo que pueden diferir, en tanto por uno, los números sueltos (pesos, norma, tasa)
ADELANTO = 10.0  # segundos que puede ir por delante de la mía la hora con la que alguien firma un aporte
DUROS = (400, 403, 404, 409, 410, 413)  # con estos códigos la mesa dice que algo no vale; con los demás, que ahora no
CLAVES = Path.home() / ".colmena" / "claves"  # donde nace la clave de una mesa si no se dice otro sitio: lejos de los resultados, que se publican
DE_LA_CADENA = ("aporte", "fuera", "deshecho", "relevo")  # sucesos que salen de los apuntes: al rehacer se vuelven a escribir
MARCAS = 3  # cada `copia_cada` pasos se guarda cómo iba todo, y se guardan estas: para quitar lo de un echado sin volver al principio
VUELTAS = 3  # de los últimos pasos se guarda, además, todo lo que hace falta para seguir desde ahí
POCO, BASTANTE = 30_000_000_000, 40_000_000_000  # bytes libres en el disco: con menos de lo primero se borra lo que ocupa de lo más viejo, hasta tener lo segundo
UNA_VEZ = ("entra", "listo", "empieza")  # los ve la que manda; las que siguen los deducen del primer aporte


class NoEsta(Exception):
    """Falta un fichero, por su sha256."""


class Paciencia(Falsa):
    """Un apunte que podría valer, pero que con lo que yo sé no voy a seguir por ahora. No se acusa a nadie."""


class SinDisco(OSError):
    """No se puede guardar en el disco, casi siempre porque no cabe. Lo que no se guarda no se firma."""


INTENTOS = 5  # veces seguidas que se intenta guardar un paso antes de dejar de mandar
NO_CABE = "en el disco de este ordenador no cabe lo que tiene que guardar la mesa: haz sitio, y seguirá por donde iba"


def no_cabe(e: Exception) -> bool:
    """¿Es por falta de sitio en el disco? numpy lo dice a su manera, sin el número del error."""
    return isinstance(e, SinDisco) or isinstance(e, OSError) and (e.errno in (errno.ENOSPC, getattr(errno, "EDQUOT", errno.ENOSPC)) or "requested and" in str(e))


def desvio(x: np.ndarray, pub: np.ndarray, antes: np.ndarray, bits: int) -> float:
    """Lo más que se aparta el añadido publicado del que me sale a mí, en tanto por uno de lo que se perdona. `antes`: el publicado del paso anterior."""
    peor, n = 0.0, pq.TROZO * 1024
    mayor = lambda v: np.abs(np.pad(v, (0, -len(v) % pq.TROZO))).reshape(-1, pq.TROZO).max(1).astype(np.float32)  # de cada trozo
    for i in range(0, len(x), n):  # por partes: así no hace falta memoria para otras tres copias
        a, b, c = x[i:i + n], pub[i:i + n], antes[i:i + n]
        margen = 8.0 * np.spacing(mayor(a))  # unos pocos últimos decimales; solo se notan cuando la tasa ya es casi cero
        if bits != 32:
            margen = margen + 0.52 * mayor(a - c) / {8: 127, 4: 7}[bits]
        peor = max(peor, float((np.abs(a.astype(np.float64) - b) / np.repeat(margen, pq.TROZO)[:len(a)]).max()))
    return peor


# --- Lo que trae un aporte ---


def recontar(cab: dict) -> tuple[int, int]:
    """(ejercicios que enseñan algo, posiciones que caben en ellos) de un aporte, contados de sus respuestas: los que no están ni todo bien ni todo mal. Lo que declare quien lo hizo no vale."""
    ensenan = [g for g in cab["respuestas"] if 0 < sum(g["n"]) < len(g["n"])]
    return (len(ensenan), sum(len(y["f"]) + 1 for g in ensenan for y in g["r"])) if cab["posiciones"] else (0, 0)


def ligera(cab: dict, utiles: int) -> dict:
    """Lo que hace falta de un aporte mientras dura el paso. Lo que escribió ese equipo ocupa unos 20 MB de memoria, y se vuelve a leer del disco cuando haga falta."""
    return {k: v for k, v in cab.items() if k != "respuestas"} | {"utiles": utiles}


NUMEROS = ("cambiadas", "kl", "seg_escribir", "seg_aprender")  # lo que cuenta un aporte de sí mismo sin que decida nada


def abrir_aporte(cad: ca.Cadena, b: bytes, f: str) -> tuple[str, dict, bytes, int, int]:
    """(id, cabeza, gradiente, mandato del reparto, ejercicios que enseñan algo) de un aporte, tal como lo firmó su equipo. Lanza Falsa si no es suyo, si los huecos no se los dio una mesa
    que mandaba ni le tocaban, o si dice más de lo que cabe en ellos. Lo que pasa por aquí es lo mismo que se mira al cerrar el paso: lo que se admite se puede apuntar."""
    ident, a, carrera = cu.sha(b), cad.a, cad.carrera
    try:
        cab, carga = pq.abrir_sobre(b)
        ca.leer_respuestas(cab, a)
        quien, hs = cu.quien(cad.lo_firmado(ident, cab["paso"]), f), cab["huecos"]
        pide(cab["equipo"] == quien and cab["carrera"] == carrera, "el aporte no es de quien lo firma, o es de otra carrera")
        js, p, por, (utiles, caben) = [h["j"] for h in hs], cab["paso"], a["respuestas"] * len(hs), recontar(cab)
        topes = {"posiciones": caben, "escritas": por * a["max_fichas"], "hechas": por, "bien": por, "cortadas": por, "grupos": utiles, "leidas": ca.FICHA, "bytes": len(b), "ms": 1 << 53}
        pide(cab.keys() == {*topes, *NUMEROS, "paso", "huecos", "respuestas", "carrera", "equipo", "gradiente", "vale", "con"}, "al aporte le falta algo, o le sobra")
        pide(len(set(js)) == len(js) and all(ca.entero(cab[k], 0, m) for k, m in topes.items()) and all(ca.numero(cab[k]) for k in NUMEROS), "aporte mal hecho")
        pide(bool(cab["posiciones"]) == bool(carga) and cab["gradiente"] == (cu.sha(carga) if carga else ""), "aporte mal hecho")
        pide(type(cab["con"]) is str and len(respuestas(cab).encode()) <= ca.tope_escrito(len(hs), a), "ocupa demasiado")  # y que se pueda escribir
        # Con otro añadido, el de una rama que ya no es, al repasarlo no cuadraría y echarían a un honrado. El del primer paso es el mismo en todas.
        pide(not p or cab["con"] == cad.huellas.get(p), "está hecho con un añadido que no es el de la cadena")
        base, mv = cad.bases.get(p), -1
        if cab["vale"] == "propio":
            pide(set(js) <= set(ca.propios(carrera, quien, p)), "esos huecos no le tocaban")
        else:
            _, mesa, v = cu.abrir(cab["vale"], "enjambre/reparto")
            pide(v["carrera"] == carrera and v["equipo"] == quien and v["paso"] == p and ca.entero(v["mandato"]) and mesa == cad.mandaron.get(mv := v["mandato"]), "esos huecos no se los dio la mesa")
            pide(set(js) <= set(v["js"]) and v["base"] == base and max(js) < a["huecos"], "esos huecos no son los suyos")
            pide(p <= cad.relevada.get(mv, p), "esos huecos los dio una mesa que ya no mandaba")
        pide(base is not None and all(h["i"] == base + h["j"] for h in hs), "esos huecos no son los suyos")
        return ident, cab, carga, mv, utiles
    except (KeyError, TypeError, IndexError, AttributeError, ValueError, RecursionError) as e:
        raise e if isinstance(e, Falsa) else Falsa(f"aporte mal hecho: {type(e).__name__}") from None


def entrada(cad: ca.Cadena, ident: str, f: str, cab: dict, mv: int, utiles: int, nombre: str) -> dict:
    """Lo que se dice de un aporte en la cadena. `resp`: el resumen de sus respuestas como quedan en el disco, para poder comprobarlas sin el gradiente (cadena.comprobar_carpeta)."""
    return {"id": ident, "cuenta": cab["equipo"], "nombre": nombre, "f": f, "paso": cab["paso"], "js": [h["j"] for h in cab["huecos"]], "mv": mv, "posiciones": cab["posiciones"], "utiles": utiles,
            "resp": cu.sha(respuestas(cab).encode()), "ms": cab["ms"]} | ({"fichas": ca.fichas_que_ensenan(cab)} if cad.tasada else {})


def respuestas(cab: dict) -> str:
    """El fichero de las respuestas de un aporte."""
    return fo.linea(cab) + "\n"


def pega(cad: ca.Cadena, ruta: str, f: str, b: bytes) -> str:
    """Por qué la que manda podría decir que no a un aporte o a un repaso, según la cadena. Vacío si tiene que admitirlo."""
    if cad.fin:
        return f"tarde: va por el {cad.paso}"
    try:
        if ruta == "/repaso":
            ident, cab = cu.sha(b), pq.abrir_sobre(b)[0]
            pide(cab["equipo"] == cu.quien(cad.lo_firmado(ident, cab.get("paso", -1), "repaso"), f) and cab["carrera"] == cad.carrera, "el repaso no es de quien lo firma")
            return "" if ident not in cad.repasados and cad.al_dia()[0].puede_repasar(cab["id"], cab["equipo"]) else "ese repaso no le toca o ya no hace falta"
        ident, cab, _, mv, utiles = abrir_aporte(cad, b, f)
    except (Falsa, KeyError, TypeError, ValueError, RecursionError) as e:
        return str(e) or type(e).__name__
    q, p, x = cab["equipo"], cab["paso"], entrada(cad, ident, f, cab, mv, utiles, "")
    if ident in cad.ids or cad.fuera(q):
        return cad.fuera(q) or "ya está en la cadena"
    if cad.solo_repasos:
        return f"tarde: {ACABA} y va por el {cad.paso}"
    if not cad.paso - cad.a["atraso"] <= p <= cad.paso:
        return f"tarde: era del paso {p} y va por el {cad.paso}"
    if cad.huecos_de(x) & cad.gastados or 0 <= mv and p < cad.paso and max(x["js"]) >= cad.bases[p + 1] - cad.bases[p]:
        return "esos huecos ya están hechos, o no constan"
    if mv < 0 and not cad.cuentas.get(q, {}).get("buenos") or cad.a_prueba(q):
        return "es de una cuenta sin historia, y esas van por turnos"
    return "la hora de quien lo firma va adelantada" if cab["ms"] > 1000 * (time.time() + ADELANTO) else ""


def cabe(conf: dict) -> int:
    """Lo más que puede ocupar un aporte de esa carrera."""
    a = conf["ajustes"]
    return pq.bytes_paquete(pq.tamano({n: tuple(f) for n, f in conf["formas"].items()}), a["bits_subida"]) + 40_000 + 20 * a["respuestas"] * 256 * (a["max_fichas"] + 20)


class Recados:
    """Lo que alguien no consigue entregar a la que manda, porque no llega a ella o porque no se lo admite. Se lo deja a quien sea, y ese se lo pasa. Si a mí también me dice que no y,
    cuando la cadena ha seguido, sigue sin dar un motivo, es que no quiere: lo he visto yo, no hace falta creer a nadie."""
    TOPE, POR_CUENTA, BYTES = 60, 6, 1 << 29

    def __init__(self):
        self.por: dict[str, dict] = {}

    def dejar(self, cad: ca.Cadena, ruta: str, f: str, b: bytes) -> str:
        """Por qué no me lo quedo; vacío si sí."""
        ident = cu.sha(b)
        if ident in self.por:
            return ""
        if x := pega(cad, ruta, f, b):
            return x
        q = pq.abrir_sobre(b)[0]["equipo"]
        hay = list(self.por.values())
        if len(hay) >= self.TOPE or sum(x["de"] == q for x in hay) >= self.POR_CUENTA or sum(len(x["b"]) for x in hay) + len(b) > self.BYTES:
            return "ya tengo demasiado que pasar"
        self.por[ident] = {"ruta": ruta, "f": f, "b": b, "de": q, "acuse": None, "noes": []}
        return ""

    def pasar(self, cad: ca.Cadena, mandar, va=0, frenado=False) -> list[tuple[str, dict]]:
        """Una vuelta. `mandar(ruta, cuerpo)` se lo da a la que manda y contesta lo que diga. `va`: por qué paso va ella, según lo último que ha firmado. `frenado`: a mi dirección le está diciendo que pide
        demasiado, sea lo que sea. Devuelve lo que no admite sin motivo."""
        malos = []
        for i, x in list(self.por.items()):
            if x["acuse"] and x["acuse"][1] == cad.mandato and cad.paso <= x["acuse"][2]:  # lo tiene, y aún no ha cerrado ese paso
                continue
            if i in cad.ids or i in cad.repasados or pega(cad, x["ruta"], x["f"], x["b"]):
                del self.por[i]
                continue
            if (y := x.get("dice_ya")) and y[0] == cad.mandato:
                if cad.paso <= y[1]:
                    continue
                x["noes"].append((*y, 409))  # ya me han llegado esos pasos, y no está en ninguno
            x["dice_ya"] = None
            noes = {p: c for m, p, c in x["noes"] if m == cad.mandato and p < cad.paso}  # aquellos pasos ya están cerrados, y la cadena no da ningún motivo
            if x["acuse"] and x["acuse"][1] == cad.mandato or len(noes) > 1 or any(c in DUROS for c in noes.values()):
                malos.append((i, x))
            if x["noes"] and x["noes"][-1][:2] == (cad.mandato, cad.paso):
                continue
            try:
                r = mandar(x["ruta"], pq.sobre({"f": x["f"]}, x["b"]))
                if r.get("ya") is True and not r.get("acuse"):  # que ya lo apuntó, en un paso que ha cerrado. Lo veré cuando me lleguen; mientras, no se le manda otra vez
                    x["dice_ya"] = cad.mandato, max(cad.paso, va)
                    continue
                a = r.get("acuse")
                _, q, c = cu.abrir(a, "enjambre/acuse")
                if q == cad.manda and c["id"] == i:
                    x["acuse"] = (a, c["mandato"], c["paso"])
            except eq.Rechazado as e:
                if e.codigo in (429, 503):  # que ahora no puede. Puede ser verdad: se le insiste unas cuantas vueltas antes de darlo por un «no»
                    x["ahora_no"] = x.get("ahora_no", 0) + 1
                    if x["ahora_no"] % (40 if frenado else 5):  # detrás de una dirección con muchos equipos casi todo son «ahora no», y no es por lo que lleve
                        continue
                if e.codigo != 421:
                    x["noes"].append((cad.mandato, cad.paso, e.codigo))
            except (OSError, Falsa, KeyError, TypeError, AttributeError):  # no llego a ella, o contesta algo que no vale: no prueba nada
                pass
        return malos


class MesaRelevo(ms.Mesa):
    abierta = True

    def __init__(self, carpeta, cuenta: cu.Cuenta, url="", de=(), publica=None):
        d = Path(carpeta)
        self._sanear(d)
        conf = json.loads((d / "mesa.json").read_text(encoding="utf-8"))
        self.cuenta, self.url, self.cad = cuenta, url.rstrip("/"), ca.Cadena(conf)
        self.r, self.gastadas, self.recados = self.cad.r, cu.Gastadas(), Recados()
        self.mesas = me.Mesas(conf, de, d / "mesas.json")
        self.sobres: dict[str, Path] = {}  # dónde está cada cosa que se enseña, por su sha256: aportes, repasos y cambios
        self.abiertos: dict[str, Path] = {}  # los aportes que han llegado para el paso de ahora: también se enseñan, para que las demás se adelanten
        self.dichos: list[dict] = []  # repasos que han llegado y no están en ningún apunte
        self.votos: dict[int, dict] = {}  # {mandato: {cuenta: su voto}}; vale el último de cada una
        self.quejas: dict[str, dict] = {}
        self.van_quejas, self.leidas = 0, {}  # cuántas he admitido; de cada mesa, cuántas llevaba cuando se las pedí
        self.malos: dict[str, str] = {}  # apuntes que no cuadran, y por qué
        self.probadas: dict[int, str] = {}  # mandatos de una mesa que hace trampas, con una prueba que vale por sí sola
        self.estrenos: dict[str, dict] = {}  # cuentas sin historia que están trabajando, con su red
        self.cola: dict[str, dict] = {}  # las que esperan sitio
        self.plantones: dict[str, int] = {}  # veces que una red, o una cuenta, ha ocupado un sitio sin entregar nada
        self.debe: dict[str, int] = {}  # lotes seguidos que una cuenta ha pedido y no ha entregado
        self.por_mirar: list[tuple] = []  # azares publicados que aún no he podido comprobar
        self.sueltos: list[tuple] = []  # aportes que tenía y la cadena buena no trae: se le pasan a la que manda
        self.vista_de, self.vista, self.oido, self.faltan, self.avisado, self.fallos = None, None, (0, 0), {}, 0.0, 0
        try:
            self.en_pie = [float(x) for x in json.loads((d / "en_pie.json").read_text(encoding="utf-8"))[:2]]  # desde cuándo estoy en marcha, y la última vez que lo miré
        except (OSError, ValueError, TypeError):
            self.en_pie = [time.time()] * 2
        self.en_pie_guardado = 0.0
        self.con_huecos = 0.0, set()  # hasta cuándo vale, y quiénes tienen ejercicios míos por entregar
        self.empece, self.tarde, self.limpios = time.time(), False, 0  # `limpios`: de cuántos pasos se ha borrado ya lo que ocupa
        self.viva, self.al_tanto = 0.0, -1e9  # cuándo oí por última vez a la que manda, en hora de reloj de pared; y cuándo iba yo por donde ella
        self.ramas, self.quejas_de, self.heredados = me.PorDetras(), me.PorDetras(), 0  # cuántos apuntes tengo solo de oídas
        self.al_cambiar = lambda: None
        self.oigo = False  # en esta vuelta. Para dejar una rama por otra, la mía tiene que estar al día: si no, comparo la otra con lo de hace un rato
        self.copias: dict[str, tuple] = {}  # cuántos apuntes míos tiene cada una de las que me siguen, y cuándo lo dijo
        self.entran, self.avisa = None, lambda texto: None  # si las demás mesas pueden entrar en la dirección que anuncio; y a quién se le dice
        self.sin_disco, self.cerrar = 0, lambda: None  # veces seguidas que no he podido guardar el paso; y cómo se cierra el programa
        self.frenada = -1e9  # cuándo me dijeron por última vez que pido demasiado: eso no es esconder nada
        self.cerrado = 0.0
        self.vistos = {(x["que"], "" if x["que"] == "empieza" else x["equipo"]) for x in fo.leer_jsonl(s)} if (s := d / "sucesos.jsonl").exists() else set()
        self.viene, self.ritmo, self.parar, self.despierta = threading.local(), ventana.Ritmo(3000, 60.0), threading.Event(), threading.Event()
        self.lista = self.cambiando = False  # hasta no mirar si hay una cadena mejor que la mía, y mientras me paso a otra, no mando
        for x in ("repasos", "cambios", "previos"):
            (d / "aportes" / x).mkdir(parents=True, exist_ok=True)
        self.vueltas = d / ".vueltas"
        self.firmados = {(x["mandato"], x["paso"], x["anterior"]) for x in fo.leer_jsonl(f)} if (f := d / "firmados.jsonl").exists() else set()  # apuntes míos que ya no están en mi cadena
        super().__init__(carpeta, "", publica)
        self._leer_disco()

    # --- El disco ---

    @staticmethod
    def _sanear(d: Path) -> None:
        """Una línea que se quedó a medias, porque se fue la luz, no puede dejar la mesa sin abrir. Lo que falte se saca otra vez de la cadena, que tiene su propio cuidado."""
        for f in (d / "aportes").glob("**/.*.parte"):
            f.unlink(missing_ok=True)
        for n in ("historia", "diario", "repasos", "sucesos", "repartos", "recibidos", "dichos", "quejas", "firmados"):
            if (f := d / f"{n}.jsonl").exists():
                buenas, ls = [], f.read_bytes().split(b"\n")
                for l in filter(None, ls):
                    try:
                        json.loads(l)
                        buenas.append(l.decode("utf-8") + "\n")
                    except ValueError:
                        print(f"{f.name}: quito una línea que está a medias", flush=True)
                if len(buenas) != len(ls) - 1 or ls[-1]:
                    fo.guardar(f, "".join(buenas))

    def _leer_disco(self) -> None:
        f, cad = self.dir / "apuntes.jsonl", ca.Cadena(self.conf)
        ls = f.read_bytes().split(b"\n") if f.exists() else []
        for l in filter(None, ls):
            try:
                e = ca.leer_apunte(json.loads(l))
                cad.comprobar(e, self._entonces(e))
                cad.sumar(e)
            except ValueError as x:  # lo último se quedó a medio escribir al apagarse
                print(f"del disco valen {len(cad.es)} apuntes: el siguiente no se entiende ({x})", flush=True)
                break
        if len(cad.es) != sum(map(bool, ls)):
            self._escribir_cadena(cad.es)
        if (self.paso, self.viejos[self.paso][1]) != (cad.paso, cad.huella or pq.huella(pq.partida(self.conf, self.dir))) or not all(self._marca(p).exists() for p in self._marcas(cad.paso)):
            self._rehacer(cad.es)
        else:
            self.cad = cad
            self._al_dia()
        self.aportes = []
        if self.cad.manda == self.cuenta.dir:
            self._lo_de_este_paso()
        for s in self._lineas("quejas"):
            try:
                self._apuntar_queja(s, guardar=False)
            except Falsa:
                continue

    def _lineas(self, fichero: str) -> list[dict]:
        return list(fo.leer_jsonl(f)) if (f := self.dir / f"{fichero}.jsonl").exists() else []

    def _lo_de_este_paso(self) -> None:
        """Lo que había repartido y recibido antes de apagarme y aún no está en ningún apunte. De todo di un recibo firmado: si no saliera en el siguiente, parecería que lo escondo."""
        for x in self._lineas("repartos"):
            if self.paso - self.a["atraso"] <= x["paso"] <= self.paso:
                self.repartidos.setdefault(x["paso"], {}).update({j: {"equipo": x["equipo"], "hecho": not x["equipo"], "desde": time.monotonic()} for j in x["js"]})
        self._dar_por_vivos()
        for y in self._lineas("recibidos"):
            f = self.dir / "aportes" / y["nombre"]
            if y["id"] not in self.cad.ids and y["id"] not in self.abiertos and y["nombre"].startswith(f"{self.paso:06d}-") and f.exists() and cu.sha(b := f.read_bytes()) == y["id"]:
                try:
                    ident, cab, carga, mv, utiles = abrir_aporte(self.cad, b, y["f"])
                except Falsa:
                    continue
                self.aportes.append(self._medir(ligera(cab, utiles), carga, y["nombre"]) | {"suyo": entrada(self.cad, ident, y["f"], cab, mv, utiles, y["nombre"])})
                self.abiertos[y["id"]] = f
                self._hechos(cab["paso"], [h["j"] for h in cab["huecos"]])
        apuntados = {x["id"] for e in self.cad.es if e.tipo == "paso" for x in e.c["repasos"]}
        self.dichos = [r for r in self._lineas("dichos") if r["de"] in self.sobres and r["id"] not in apuntados]

    def _dar_por_vivos(self) -> None:
        """A los que tienen huecos se les da un rato para dar señales: si no, lo primero que haría la mesa es darle lo suyo a otro."""
        for n in {h["equipo"] for hs in self.repartidos.values() for h in hs.values() if h["equipo"] and not h["hecho"]}:
            self._ficha(n)["visto"] = time.monotonic()

    @staticmethod
    def _entonces(e: ca.Apunte) -> float:
        """La hora con la que mirar un apunte que ya estaba en mi disco: si el reloj de este ordenador ha vuelto atrás, no por eso deja de valer."""
        return max(time.time(), e.c["ms"] / 1000)

    def _lo_que_habia(self) -> None:
        """Se mira después, con la cadena leída (`_lo_de_este_paso`)."""

    def _escribir_cadena(self, es) -> None:
        """Cambia la cadena guardada. De los pasos que he firmado yo y se quedan fuera, se guarda para qué sitio eran: ahí no puedo firmar otra cosa nunca (`_ya_firme`)."""
        ls, f = [cu.linea(e.s) for e in es], self.dir / "apuntes.jsonl"
        for l in (set(f.read_text(encoding="utf-8", errors="replace").split("\n")) if f.exists() else set()) - {*ls, ""}:
            try:
                e = ca.leer_apunte(json.loads(l))
            except ValueError:  # a medio escribir: ese no llegó a verlo nadie
                continue
            if e.tipo == "paso" and e.quien == self.cuenta.dir and (x := (e.c["mandato"], e.c["paso"], e.c["anterior"])) not in self.firmados:
                self._linea_en("firmados", dict(zip(("mandato", "paso", "anterior"), x)), seguro=True)
                self.firmados.add(x)
        fo.guardar(f, "".join(l + "\n" for l in ls))

    def _ya_firme(self) -> bool:
        """¿Firmé ya un paso para este sitio, y no lo tengo entero? Pasa si se estropea el disco. O me lo da otra mesa, o que elijan a otra: firmar otro distinto sería hacer trampa."""
        return bool(self.firmados) and self.cad.manda == self.cuenta.dir and (self.cad.mandato, self.cad.paso, self.cad.ultimo) in self.firmados

    def _al_dia(self) -> None:
        """Lo que se deduce de la cadena, en los sitios donde lo mira el resto de la mesa."""
        c = self.cad
        self.base, self.usados, self.fin = c.base, c.usados, c.fin
        for n, q in c.cuentas.items():
            self._ficha(n).update({k: q[k] for k in ("huecos", "aportes", "repasos", "buenos", "fuera")})
        self.probadas = {m: x for m, x in self.probadas.items() if m == c.mandato}
        for e in c.es[-1:] if self.sobres else c.es:
            self._enseñar(e)

    @staticmethod
    def _limpia() -> dict:
        return {"visto": -1e9, "huecos": 0, "fichas": 0, "aportes": 0, "tarde": 0, "repasos": 0, "fuera": ""}

    def _ficha(self, n: str) -> dict:
        return self.equipos.setdefault(n, self._limpia())

    def _suceso(self, que: str, nombre: str, **mas) -> None:
        if que in UNA_VEZ and (que, "" if que == "empieza" else nombre) in self.vistos:
            return
        self.vistos.add((que, "" if que == "empieza" else nombre))
        super()._suceso(que, nombre, **mas)

    def _enseñar(self, e: ca.Apunte) -> None:
        if e.tipo == "paso":
            for x in e.c["aportes"] + e.c["espera"]:
                self.sobres[x["id"]] = self.dir / "aportes" / x["nombre"]
            for r in e.c["repasos"]:
                self.sobres[r["id"]] = self.dir / "aportes" / "repasos" / f"{r['id']}.sobre"
            self.sobres[e.c["cambio"]] = self.dir / "aportes" / "cambios" / e.c["cambio"]

    def _guardar(self) -> None:
        """El estado de siempre y, aparte, cómo quedó todo después de este paso: de los últimos y de los que tienen marca. Volver atrás un apunte, al dejar una rama por otra o tras un apagón a mitad de
        un paso, no puede ser empezar por el principio: tarda, y con poco disco lo que mandaron los equipos entonces ya no está (`_hacer_sitio`)."""
        de = {f"{k}.npy": self.dir / f"estado-{self.paso % 2}-{k}.npy" for k in ("x", "pub", "m", "v")}
        for f in de.values():
            f.unlink(missing_ok=True)  # el mismo fichero está también en `.vueltas`: no se escribe encima
        super()._guardar()
        e = next((e for e in reversed(self.cad.es) if e.tipo == "paso"), None)
        if not e or self.cad.paso != self.paso:
            return
        marcas = self._marcas(self.paso)
        d = self.vueltas / f"{self.paso:06d}-{e.id}"
        if not (d / "todo.json").exists():
            shutil.rmtree(d, ignore_errors=True)
            d.mkdir(parents=True)
            for n, f in (de | {self._marca(p).name: self._marca(p) for p in marcas if self._marca(p).exists()}).items():
                self._enlazar(f, d / n)
            fo.guardar_json(d / "todo.json", {"p1": self.opt.p1, "p2": self.opt.p2, "normas": list(self.normas), "fichas": {n: q["fichas"] for n, q in self.equipos.items()}})
        for d in self.vueltas.iterdir():
            if not (int(d.name[:6]) > self.paso - VUELTAS or int(d.name[:6]) in marcas) or d.name[7:] not in self.cad.sitios:
                shutil.rmtree(d, ignore_errors=True)

    @staticmethod
    def _enlazar(de: Path, a: Path) -> None:
        """El mismo fichero en otro sitio, sin que ocupe dos veces."""
        try:
            os.link(de, a)
        except OSError:
            shutil.copyfile(de, a)

    def _puede_volver(self, es: list[ca.Apunte]) -> bool:
        """¿Está todavía lo que hace falta para volver a donde llegan esos apuntes? Con los ajustes de siempre, hasta 30 pasos atrás sí."""
        hay = {d.name[7:] for d in self.vueltas.iterdir() if (d / "todo.json").exists()} if self.vueltas.exists() else set()
        faltan = itertools.takewhile(lambda e: e.id not in hay, reversed(es))
        return all((self.dir / "aportes" / x["nombre"]).exists() for e in faltan if e.tipo == "paso" for x in e.c["aportes"] + e.c["espera"])

    def _poner(self, es: list[ca.Apunte]) -> int:
        """Deja los números como quedaron en el último de esos apuntes del que se guardó todo, o como al principio. Devuelve cuántos apuntes están ya dados."""
        sitio = {e.id: n for n, e in enumerate(es, 1)}
        for n, d in sorted(((sitio[d.name[7:]], d) for d in (self.vueltas.iterdir() if self.vueltas.exists() else ()) if d.name[7:] in sitio), reverse=True):
            try:
                y = json.loads((d / "todo.json").read_text(encoding="utf-8"))
                x, pub, m, v = (np.load(d / f"{k}.npy") for k in ("x", "pub", "m", "v"))
                if pq.huella(pub) != es[n - 1].c["huella"]:
                    continue
            except (OSError, ValueError, EOFError):  # a medio escribir, o estropeado: el anterior
                continue
            self.x, self.pub, self.opt = x, pub, pq.Adam(self.n)
            self.opt.m, self.opt.v, self.opt.p1, self.opt.p2 = m, v, y["p1"], y["p2"]
            break
        else:
            n, d, y = 0, None, {"normas": [], "fichas": {}}
            self.x = pq.partida(self.conf, self.dir)
            self.pub, self.opt = self.x.copy(), pq.Adam(self.n)
        self.normas.clear()
        self.normas.extend(y["normas"])
        for f in self._marca(0).parent.glob("*.npz"):  # las de entonces: si después se echó a alguien, las de ahora no lo llevan
            f.unlink()
        for f in d.glob("*.npz") if d else ():
            self._enlazar(f, self._marca(0).with_name(f.name))
        self.equipos = {q: self._limpia() | {"visto": self.equipos.get(q, {}).get("visto", -1e9), "fichas": y["fichas"].get(q, 0)} for q in {*self.equipos, *y["fichas"]}}
        return n

    def _rehacer(self, es: list[ca.Apunte]) -> None:
        """Vuelve al punto guardado más cercano, o al principio si no hay ninguno, y da otra vez los pasos que falten de esos apuntes, con lo que hay en el disco."""
        t0 = time.monotonic()
        (self.dir / "estado.json").unlink(missing_ok=True)  # si se corta a mitad, al volver se rehace otra vez
        self._escribir_cadena(es)
        dados, self.cad, repasos = self._poner(es), ca.Cadena(self.conf), []
        for e in es[:dados]:
            repasos += [fo.linea(l) for l, _ in ca.lineas_repasos(self.cad, e.c)] if e.tipo == "paso" else []
            self.cad.sumar(e)
        self.historia, self.aportes, self.dichos, self.sobres, self.vista_de = [ca.linea_historia(e.c) for e in es[:dados] if e.tipo == "paso"], [], [], {}, None
        self.paso, self.base, self.usados, self.fin, self.agotados, self.limpios = self.cad.paso, self.cad.base, self.cad.usados, self.cad.fin, False, 0
        diario = f.read_text(encoding="utf-8").splitlines()[:self.paso] if (f := self.dir / "diario.jsonl").exists() else []
        for n, ls in (("historia", map(fo.linea, self.historia)), ("diario", diario), ("repasos", repasos)):
            fo.guardar(self.dir / f"{n}.jsonl", "".join(l + "\n" for l in ls)) if dados else (self.dir / f"{n}.jsonl").unlink(missing_ok=True)
        if (s := self.dir / "sucesos.jsonl").exists():
            fo.guardar(s, "".join(l + "\n" for l in s.read_text(encoding="utf-8").splitlines() if (x := json.loads(l))["que"] not in DE_LA_CADENA or x["paso"] < self.paso))
        self.viejos, self.cambios, self.repartidos = {self.paso: (self.pub, pq.huella(self.pub))}, {}, {self.paso: {}}
        self._al_dia()
        for i, e in enumerate(es[dados:], dados):
            try:
                self._seguir(e, escribir=False)
            except SinDisco:  # no es que falte nada: es que no cabe. La cadena se queda como está
                raise
            except (Falsa, NoEsta, OSError) as x:  # el disco está estropeado: lo que falte se le pide a las demás
                print(f"de lo que había en el disco valen {i} apuntes de {len(es)}: {type(x).__name__} {x}", flush=True)
                self._escribir_cadena(es[:i])
                break
        self._al_dia()
        self._guardar()
        if es:
            print(f"rehechos {len(es) - dados} apuntes de {len(es)} en {time.monotonic() - t0:.1f} s", flush=True)

    # --- Rehacer un paso: lo mismo en la que manda y en las que siguen ---

    def cuantos(self) -> int:
        return self.hay  # cuentas que han aportado hace poco, según la cadena: quién está vivo lo vería distinto cada mesa

    def _lo_normal(self, con: list[dict], por) -> tuple:
        """Lo normal lo dicen las cuentas con algo rehecho por otra y bueno. Si no, lo diría quien llega el primero: con trabajo inventado, y números muy pequeños, lo de todos los demás se saldría y no contaría.
        Mientras no haya dos, se mide solo lo de ese paso, a cada cuenta igual por mucho que entregue, y lo que se sale se recorta pero no se tira."""
        de, suyas = lambda x: x["cab"]["equipo"], {}
        sirve = lambda x: de(x) in self.fian
        if len(self.fian) >= 2 and (l := [*self.normas, *map(por, filter(sirve, con))]):
            return float(np.median(l)), self.hay >= 3, sirve
        for x in con:
            suyas.setdefault(de(x), []).append(por(x))
        return float(np.median([np.median(v) for v in suyas.values()])), False, sirve

    def _cuentan(self, cab: dict) -> int:
        """Para el tamaño del paso, de cada ejercicio que enseña algo se cuentan como mucho otros tres que no: si no, cien respuestas de una letra moverían el modelo como cien ejercicios."""
        return min(len(cab["huecos"]), 4 * (cab["utiles"] if "utiles" in cab else recontar(cab)[0]))

    def _juzgar(self, b: bytes, f: str) -> dict:
        """Lo que sale de comparar un repaso con el aporte que rehace."""
        ident = cu.sha(b)
        try:
            cab, carga = pq.abrir_sobre(b)
            por = cu.quien(self.cad.lo_firmado(ident, cab.get("paso", -1), "repaso"), f)
            pide(cab["equipo"] == por and cab["carrera"] == self.conf["id"] and cab["id"] in self.sobres, "el repaso no es de quien lo firma, o es de otra cosa")
            _, suyo = pq.abrir_sobre(self.sobres[cab["id"]].read_bytes())
            with self.midiendo:
                g, h = (pq.desempaquetar(z, self.n, self.a["bits_subida"]) if z else np.zeros(self.n, np.float32) for z in (suyo, carga))
                ng, nh, gh = math.sqrt(pq.punto(g, g)), math.sqrt(pq.punto(h, h)), pq.punto(g, h)
                del g, h
            coseno, razon = gh / (ng * nh) if ng and nh else 0.0, ng / nh if nh else math.inf
            if not suyo and not carga:  # los dos dicen que ahí no se aprende nada: solo hay que mirar las notas
                coseno = razon = 1.0
            cambiadas, notas = float(cab["cambiadas"]), float(cab["notas_iguales"])
            pide(0 <= cambiadas <= 1 and 0 <= notas <= 1, "el repaso dice algo que no puede ser")
            bien = coseno >= self.a["coseno_min"] and 0.8 <= razon <= 1.25 and cambiadas <= self.a["cambiadas_max"] and notas >= self.a.get("notas_min", 0.95)
            r = {"de": cab["id"], "id": ident, "por": por, "f": f, "bien": bien, "coseno": round(coseno, 5), "razon": round(razon, 4) if 1e-6 <= razon <= 1e6 else None,
                 "cambiadas": cambiadas, "notas_iguales": notas} | ({"paso": cab["paso"]} if self.cad.atada else {})
            ca.leer_repaso(r)
            return r
        except (KeyError, TypeError, AttributeError, ValueError, RecursionError) as e:
            raise e if isinstance(e, Falsa) else Falsa(f"repaso mal hecho: {type(e).__name__}") from None

    def _numeros(self, d: ca.Cadena, fuera: list[str], entran: list[tuple[dict, dict]], c: dict | None = None) -> dict:
        """Los números de un paso: cuánto pesa cada aporte y el añadido que sale. Con `c`, el apunte de otra mesa, se rehace todo, se compara y se sigue con los
        números que publicó: como están dentro del margen da igual, y así las dos continúan iguales. No cambia nada de la mesa."""
        antes, marcas = (self.x, self.opt, list(self.normas), self.aportes, {q: x["fuera"] for q, x in self.equipos.items()}), {}
        try:
            if fuera and self.a["deshacer"] == "si":
                for q in fuera:
                    self._ficha(q)["fuera"] = d.fuera(q)
                self._quitar_lo_de(fuera, marcas)
            self.aportes = [x for _, x in entran]
            self.fian = d.veteranas()
            self.hay = len({q for q, x in d.cuentas.items() if x["aportes"] and not x["fuera"] and x["ultimo"] >= self.paso - self.a["atraso"]} | {y["cuenta"] for y, _ in entran})
            g, posiciones, ejercicios, usados = self._juntar()
            pesos, lr, norma = {n: (w, v) for n, w, v in usados}, pq.ritmo(self.paso, self.usados, self.a), None
            if c:
                casi = lambda a, b: abs(a - b) <= CASI * max(abs(a), abs(b))
                dados = {x["nombre"]: (x["peso"], x["factor"]) for x in c["aportes"]}
                for n, p in dados.items():
                    pide(all(map(casi, p, pesos.get(n, (0.0, 0.0)))), f"el aporte {n} no pesa lo que dice")
                if {n: p for n, p in dados.items() if p[0]} != pesos:  # solo cambia algún último decimal: con los suyos
                    g, _ = self._sumar([(x["archivo"], *dados[x["archivo"]], x["cab"]["posiciones"]) for x in sorted(self.aportes, key=lambda x: x["archivo"]) if x["g"] and dados[x["archivo"]][0]])
                pesos = dados
                mia = math.sqrt(pq.punto(g, g)) if g is not None and ejercicios else 0.0
                pide(casi(c["lr"], lr) and casi(c["norma"], mia), f"la tasa o la norma no son las que salen ({c['lr']:.3g} y {c['norma']:.6g}; a mí, {lr:.3g} y {mia:.6g})")
                lr, norma = c["lr"], c["norma"]
            opt, bits = copy.copy(self.opt), self.a["bits_bajada"]  # sus números se cambian por otros, no se tocan: la copia no ocupa
            x, norma, k = self._avanzar(self.x, opt, g, ejercicios, lr, norma)
            cambio = pq.empaquetar(x if bits == 32 else x - self.pub, bits)
            if c and cu.sha(cambio) != c["cambio"]:  # lo normal es que salga igual y no haya que bajarlo; en otro procesador puede cambiar algún decimal
                if not (f := self.dir / "aportes" / "cambios" / c["cambio"]).exists():
                    raise NoEsta(c["cambio"])
                cambio = f.read_bytes()
            y = pq.desempaquetar(cambio, self.n, bits)
            pub = y if bits == 32 else self.pub + y
            z = {"x": x, "opt": opt, "normas": list(self.normas), "pub": pub, "cambio": cambio, "huella": pq.huella(pub), "lr": lr, "norma": norma, "k": k, "pesos": pesos,
                 "posiciones": posiciones, "ejercicios": ejercicios, "aportes": self.aportes, "marcas": marcas}
            if c:
                pide(casi(c["k"], k), "el tamaño del paso no es el que sale de los aportes")
                pide(cu.sha(cambio) == c["cambio"] and z["huella"] == c["huella"], "el cambio publicado no lleva a la huella que dice")
                pide((peor := desvio(x, pub, self.pub, bits)) <= 1, f"el cambio publicado no es el que sale de los aportes: se aparta {peor:.3g} veces lo que se perdona")
            return z
        except ValueError as e:
            raise e if isinstance(e, Falsa) else Falsa(str(e)) from None
        finally:
            self.x, self.opt, _, self.aportes, _ = antes
            self.normas.clear()
            self.normas.extend(antes[2])
            for q, f in antes[4].items():
                self.equipos[q]["fuera"] = f

    # --- Quitar lo de quien se echa ---

    def _marca(self, paso: int) -> Path:
        (d := self.dir / ".marcas").mkdir(exist_ok=True)
        return d / f"{paso:06d}.npz"

    def _marcas(self, paso: int) -> range:
        """De qué pasos hay marca cuando se va por uno. Sale solo de los ajustes y de la cadena: todas las mesas tienen las mismas."""
        cada = self.a["copia_cada"]
        return range(max(cada, (paso // cada - MARCAS + 1) * cada), paso + 1, cada) if self.a["deshacer"] == "si" else range(0)

    @staticmethod
    def _marcar(f: Path, x: np.ndarray, opt: pq.Adam) -> Path:
        f.unlink(missing_ok=True)  # puede estar también en `.vueltas`: no se escribe encima
        np.savez(f, x=x, m=opt.m, v=opt.v, p=[opt.p1, opt.p2])
        return f

    def _quitar_lo_de(self, echados: list[str], marcas: dict[int, Path]) -> None:
        """Vuelve a dar los pasos sin lo suyo, desde la marca anterior a lo primero suyo que contó; si eso fue hace mucho, desde la más vieja, y lo de antes se queda. Volver siempre al principio
        costaba, al final de una semana, un cuarto de hora a cada mesa por cada cuenta que se dejara echar. En `marcas`, las que cambian: valdrán cuando se aplique el paso."""
        pasos = (e.c["aportes"] for e in self.cad.es if e.tipo == "paso")
        primero = next((i for i, xs in enumerate(pasos) if any(x["cuenta"] in echados and x["peso"] and x["posiciones"] for x in xs)), None)
        if primero is None:
            return
        hay = self._marcas(self.paso)
        desde, de = max((p for p in hay if p <= primero), default=0 if hay.start <= self.a["copia_cada"] else hay.start), None
        if desde:
            with np.load(self._marca(desde)) as m:
                de = m["x"], pq.Adam(self.n)
                de[1].m, de[1].v, (de[1].p1, de[1].p2) = m["m"], m["v"], map(float, m["p"])

        def dado(paso, x, opt):
            if paso in hay:
                marcas[paso] = self._marcar(self._marca(paso).with_name(f"{paso:06d}-nueva.npz"), x, opt)
        self._deshacer(echados[0], desde, de, dado)

    def _aplicar(self, e: ca.Apunte, z: dict, cabs: dict[str, dict], escribir=True) -> None:
        """Deja la mesa y sus ficheros como dice un apunte ya comprobado. Primero lo que ocupa, que es lo que puede no caber; después el apunte, y desde ahí ya no hay vuelta atrás: está firmado, y firmar otro
        para el mismo paso sería hacer trampa. Al final, el estado: si se corta en medio, al volver se rehace (`_leer_disco`)."""
        c = e.c
        try:
            (self.dir / "aportes" / "cambios" / c["cambio"]).write_bytes(z["cambio"])
            for x in c["aportes"] + c["espera"]:
                if x["id"] not in self.cad.ids:
                    fo.guardar(self.dir / "respuestas" / (x["nombre"].removesuffix(".sobre") + ".json"), respuestas(pq.abrir_sobre((self.dir / "aportes" / x["nombre"]).read_bytes())[0]))
            if not escribir:
                return self._dar_por_hecho(e, z, cabs, False)
        except OSError as x:
            raise SinDisco(f"no puedo guardar el paso {c['paso']}: {x}") from x
        self._añadir_apunte(e)
        with self._sin_vuelta():
            self._dar_por_hecho(e, z, cabs)

    @contextmanager
    def _sin_vuelta(self, que="", salvo=()):
        """Lo que va detrás de un apunte que ya está en el disco, o de cambiar la cadena guardada. Si falla, esta mesa se cierra: lo que tiene en la memoria ya no es lo del disco, y podría firmar dos veces el
        mismo paso. Al volver lee el disco, y sigue desde ahí."""
        try:
            yield
        except Exception as x:  # noqa: BLE001  sea lo que sea
            if isinstance(x, salvo):
                raise
            texto = f"No he podido {que or f'guardar cómo queda el paso {self.paso}, que ya está firmado'}. Cierro esta mesa: al volver sigue desde ahí."
            print(f"{texto} {type(x).__name__} {x}", flush=True)
            self.avisa(f"{NO_CABE[0].upper()}{NO_CABE[1:]}. La cierro." if no_cabe(x) else texto)
            self.lista = False
            self.morir()
            raise

    @staticmethod
    def morir() -> None:
        os._exit(1)

    def _dar_por_hecho(self, e: ca.Apunte, z: dict, cabs: dict[str, dict], escribir=True) -> None:
        c, a, t0 = e.c, self.a, time.monotonic()
        for l, echados in ca.lineas_repasos(self.cad, c):
            self._linea_en("repasos", l)
            for q in echados:
                self._suceso("fuera", q, por=l["id"])
        for x in c["aportes"] + c["espera"]:
            if x["id"] not in self.cad.ids:
                cab, q = cabs[x["id"]], self._ficha(x["cuenta"])
                q["fichas"] += cab["escritas"]
                hora = int(x["nombre"].split("-")[2][:13]) / 1000
                for que in UNA_VEZ:
                    self._suceso(que, x["cuenta"], hora=hora)
                self._suceso("aporte", x["cuenta"], hora=hora, de=x["paso"], huecos=len(x["js"]), escritas=cab["escritas"])
        dentro = {x["nombre"]: x for x in c["aportes"]}
        self.historia.append(ca.linea_historia(c))
        self._linea_en("historia", self.historia[-1])
        self.x, self.opt, self.pub, self.usados = z["x"], z["opt"], z["pub"], c["usados"]
        self.normas.clear()
        self.normas.extend(z["normas"])
        abiertos, self.aportes = self.aportes, z["aportes"]
        for x in self.aportes:
            y = dentro[x["archivo"]]
            x["vale"], x["raro"] = bool(y["peso"]), y["factor"] < y["peso"]
        self.fin = c["fin"]
        linea = self._linea(c["segundos"], z["ejercicios"], z["posiciones"], z["k"], c["lr"], c["norma"])
        self.cambios[self.paso], self.aportes = self.dir / "aportes" / "cambios" / c["cambio"], abiertos
        self.cad.sumar(e)
        self.paso = self.cad.paso
        self.viejos[self.paso], self.repartidos[self.paso] = (self.pub, z["huella"]), {}
        vida = a["atraso"] + self.r["repaso_plazo"] + 1  # más que en la de siempre: hay que poder repasar lo que tocó en un sorteo de hace unos pasos
        for x in (self.cambios, self.viejos, self.repartidos):
            for p in [p for p in x if p < self.paso - vida]:
                del x[p]
        self._viejos_al_disco()
        for p, f in z["marcas"].items():
            os.replace(f, self._marca(p))
        if self.paso in (quedan := self._marcas(self.paso)):
            self._marcar(self._marca(self.paso), self.x, self.opt)
        for f in self._marca(0).parent.glob("*.npz"):
            if f not in map(self._marca, quedan):
                f.unlink()
        self._al_dia()
        self._linea_en("diario", linea | {"huella": z["huella"], "mesa": round(time.monotonic() - t0, 2)})
        self.al_cambiar()
        if escribir and (self.fin or self.paso % a["copia_cada"] == 0):
            self._copiar()
        if escribir:
            self._guardar()
            self._hacer_sitio()
            self.sin_disco = 0

    def _viejos_al_disco(self) -> None:
        """En la memoria basta el añadido de ahora. Los de los pasos de antes, que se guardan doce por si hay que rehacer algo, son 77 MB cada uno: se quedan en ficheros, y el sistema trae lo que pidan."""
        (d := self.dir / ".viejos").mkdir(exist_ok=True)
        for p, (x, h) in list(self.viejos.items()):
            if p < self.paso and not isinstance(x, np.memmap):
                np.save(f := d / f"{p:06d}-{h[:16]}.npy", x)
                self.viejos[p] = (np.load(f, mmap_mode="r"), h)
        quedan = {f"{p:06d}-{h[:16]}.npy" for p, (_, h) in list(self.viejos.items())}
        for f in d.iterdir():
            if f.name not in quedan:
                f.unlink()

    def _hacer_sitio(self) -> None:
        """Casi todo lo que ocupa una carrera son gradientes, 19 MB cada aporte y cada repaso, y en una semana no caben en cualquier disco. Mientras hay sitio se guardan todos: con ellos una mesa nueva
        rehace la carrera desde el principio. Si queda poco se borran los más viejos, de antes de lo que hace falta para quitar lo de un echado o repasar algo. Los registros con los que se paga se quedan."""
        if (libre := shutil.disk_usage(self.dir).free) >= POCO or (desde := self._marcas(self.paso).start) <= self.a["copia_cada"]:  # los primeros pasos: puede hacer falta volver al principio
            return
        antes, d, borrados = desde - self.a["atraso"] - int(self.r["repaso_plazo"]) - 1, self.dir / "aportes", 0
        for c in [e.c for e in self.cad.es if e.tipo == "paso"][self.limpios:max(0, antes)]:
            if libre >= BASTANTE:
                break
            for f in (*(d / x["nombre"] for x in c["aportes"] + c["espera"]), *(d / "repasos" / f"{r['id']}.sobre" for r in c["repasos"]), d / "cambios" / c["cambio"]):
                if f.exists():
                    libre += f.stat().st_size
                    f.unlink()
                    borrados += 1
            self.limpios = c["paso"] + 1
        if borrados:
            print(f"queda poco sitio en el disco: borro {borrados} ficheros de antes del paso {self.limpios}, que ya no hacen falta para seguir", flush=True)

    def _linea_en(self, fichero: str, o: dict, seguro=False) -> None:
        self._detras(self.dir / f"{fichero}.jsonl", (fo.linea(o) + "\n").encode(), seguro)

    @staticmethod
    def _detras(f: Path, b: bytes, seguro=True) -> None:
        """Detrás de lo que hay, entero o nada: media línea, pegada a la siguiente, no deja leer ninguna de las dos. `seguro`: de verdad en el disco, y no solo en la memoria, que siga ahí aunque se vaya la luz."""
        n = f.stat().st_size if f.exists() else 0
        try:
            with open(f, "ab") as x:
                x.write(b)
                x.flush()
                if seguro:
                    os.fsync(x.fileno())
        except OSError as e:
            if f.exists():
                os.truncate(f, n)
            raise SinDisco(f"no cabe en {f.name}: {e}") from e

    @staticmethod
    def _al_disco(f: Path, b: bytes, seguro=True) -> None:
        """Un fichero, entero o nada."""
        parte = f.with_name(f".{f.name}.parte")
        try:
            with open(parte, "wb") as x:
                x.write(b)
                x.flush()
                if seguro:
                    os.fsync(x.fileno())
            os.replace(parte, f)
        except OSError as e:
            parte.unlink(missing_ok=True)
            raise SinDisco(f"no cabe {f.name}: {e}") from e

    def _añadir_apunte(self, e: ca.Apunte) -> None:
        """Al disco antes que a ningún otro sitio: así una mesa que se apaga nunca firma dos apuntes distintos para el mismo paso. Si no cabe es como si no se hubiera firmado, porque no lo ha visto nadie."""
        with self._sin_vuelta(salvo=SinDisco):
            self._detras(self.dir / "apuntes.jsonl", cu.linea(e.s).encode() + b"\n")

    def _hay_sitio(self) -> None:
        """Antes de firmar un paso: que quepa todo lo que deja. Son una docena de copias del añadido, y lo que escribieron los equipos, que ya está en el disco."""
        hace = 12 * self.x.nbytes + sum((self.dir / "aportes" / x["archivo"]).stat().st_size for x in self.aportes)
        if shutil.disk_usage(self.dir).free < hace:
            self._hacer_sitio()
            if (libre := shutil.disk_usage(self.dir).free) < hace:
                raise SinDisco(f"quedan {libre >> 20} MB libres y hacen falta {hace >> 20}")

    def _aplicar_relevo(self, e: ca.Apunte, escribir=True) -> None:
        if escribir:
            self._añadir_apunte(e)
        with self._sin_vuelta() if escribir else nullcontext():
            antes, self.vista_de = self.cad.manda, None
            self.cad.sumar(e)
            self._enseñar(e)
            self._suceso("relevo", e.quien, hora=e.c["ms"] / 1000, de=antes, mandato=e.c["mandato"], votos=len(e.votos), motivo=e.c.get("motivo", ""))
            self.votos = {m: v for m, v in self.votos.items() if m > self.cad.mandato}

    def _seguir(self, e: ca.Apunte, escribir=True) -> None:
        """Comprueba un apunte de otra mesa, rehace su paso y, si cuadra, lo aplica. Lanza Falsa si no; entonces no cambia nada. Los ficheros ya tienen que estar aquí."""
        with self.ojo:
            self.cad.comprobar(e, None if escribir else self._entonces(e))
            if e.tipo == "relevo":
                return self._aplicar_relevo(e, escribir)
            try:
                cabs, z = self._rehacer_paso(e)
            except (KeyError, TypeError, ValueError) as x:
                raise x if isinstance(x, Falsa) else Falsa(f"un paso mal hecho: {type(x).__name__} {x}") from None
            self._aplicar(e, z, cabs, escribir)
            # Si es uno mío que me ha tenido que dar otra, lo que lleva dentro seguía aquí esperando: dos veces no puede ir, y con ello dentro no se cerraría ninguno más.
            self.aportes = [x for x in self.aportes if x["suyo"]["id"] not in self.cad.ids]
            self.abiertos = {i: f for i, f in self.abiertos.items() if i not in self.cad.ids}
            self.dichos = [r for r in self.dichos if r["id"] not in self.cad.repasados and r["de"] in self.cad.juicios]
            if escribir and e.quien == self.cad.manda == self.cuenta.dir:  # y lo que recibí después de firmarlo, antes de apagarme, va en el que viene
                self._lo_de_este_paso()
            self.vista_de = None
            self.ojo.notify_all()

    def _rehacer_paso(self, e: ca.Apunte) -> tuple[dict, dict]:
        """Lo que me sale a mí de los aportes y los repasos que nombra un apunte, comparado con lo que dice."""
        c, d, cabs, entran = e.c, self.cad.copia(), {}, []
        for ronda, v in c["azar"]:
            mio = self.cad.azar.valor(ronda)
            pide(mio in (None, v), "el azar que publica no es el que salió")
            if mio is None:
                self.por_mirar.append((e, ronda, v))
        # Solo en directo, que de lo viejo no sé si entonces se sabía. Y en directo es haber ido yo al paso de la que manda, no lo que diga la hora de su apunte.
        for ronda in {x[0] for x in d.sin_sortear} - {r for r, _ in c["azar"]} if time.monotonic() - self.al_tanto < max(60.0, 2 * self.r["calla"]) else ():
            tarda = c["ms"] / 1000 - d.azar.instante(ronda)
            pide(tarda < 4 * self.r["calla"] or d.azar.valor(ronda) is None, "se salta un sorteo de repasos que ya había salido")
        d.sortear(c["azar"])
        for x in c["aportes"] + c["espera"]:
            ident, cab, carga, mv, utiles = abrir_aporte(self.cad, (self.dir / "aportes" / x["nombre"]).read_bytes(), x["f"])
            pide(entrada(self.cad, ident, x["f"], cab, mv, utiles, x["nombre"]) == {k: v for k, v in x.items() if k not in ("peso", "factor")}, f"el aporte {x['nombre']} no es como dice")
            cabs[ident] = cab = ligera(cab, utiles)
            if x in c["aportes"]:
                entran.append((x, self._medir(cab, carga, x["nombre"])))
        for r in c["repasos"]:
            mio = self._juzgar((self.dir / "aportes" / "repasos" / f"{r['id']}.sobre").read_bytes(), r["f"])
            igual = mio.keys() == r.keys() and all(mio[k] == r[k] for k in mio.keys() & {"de", "id", "por", "cambiadas", "notas_iguales", "paso"}) and abs(mio["coseno"] - r["coseno"]) < 1e-4
            filo = abs(mio["coseno"] - self.a["coseno_min"]) < 1e-4 or mio["razon"] and min(abs(mio["razon"] - 0.8), abs(mio["razon"] - 1.25)) < 1e-3
            pide(igual and (mio["bien"] == r["bien"] or filo), "un repaso no dice lo que cuenta la mesa")
            d.votar_repaso(r, c["ronda"])
        return cabs, self._numeros(d, c["fuera"], entran, c)

    # --- Mandar ---

    @property
    def mando(self) -> bool:
        return self.lista and not self.cambiando and self.cad.manda == self.cuenta.dir and not self._ya_firme()

    def _vista(self) -> tuple[ca.Cadena, list, list, list]:
        """La cadena con lo que ya se sabe y aún no está en ningún apunte: los sorteos que han salido y los repasos que han llegado."""
        azar = []
        for ronda in dict.fromkeys(x[0] for x in self.cad.sin_sortear):
            if (v := self.cad.azar.valor(ronda)) is None:
                break
            azar.append([ronda, v])
        clave = (self.cad.ultimo, len(azar), len(self.dichos))
        if clave != self.vista_de:
            d, buenos, fuera = self.cad.copia(), [], []
            d.sortear(azar)
            for r in self.dichos:
                if d.puede_repasar(r["de"], r["por"]):
                    fuera += d.votar_repaso(r)
                    buenos.append(r)
            self.vista_de, self.vista = clave, (d, azar, buenos, fuera)
        return self.vista

    def _cerrar_si_toca(self) -> None:
        if self.fin or self.abierto is None or not self.mando:
            return
        t, a = time.monotonic() - self.abierto, self.a
        hechos, acaba = self._entran(lambda x: x["paso"] == self.paso and x["mv"] >= 0), bool(a["minutos"]) and self.usados + t >= 60 * a["minutos"] or 0 < self.r["hasta"] <= 1000 * time.time()
        if not acaba and self._agotados():
            acaba = self.agotados = True
        # También se cierra sin nada que juntar si hay algo a la espera: los pasos tienen que correr para que se resuelva, o para ver que ya no queda quien lo compruebe.
        if acaba or (self.aportes or self.dichos or self.cad.pendiente) and ((a["segundos"] and t >= a["segundos"]) or hechos >= a["huecos"]) and not self._falta_copia():
            self._cerrar(t)

    def _entran(self, cuales=lambda x: True) -> int:
        """Ejercicios de los aportes que llevaría el apunte de este paso si se cerrara ahora."""
        d = self._vista()[0]
        return sum(len(y["js"]) for y in (x["suyo"] for x in self.aportes) if not d.fuera(y["cuenta"]) and cuales(y))

    def _agotados(self) -> bool:
        """No quedan ejercicios, y se ha hecho al menos la mitad. Si no se ha hecho, es que los pidió quien no pensaba hacerlos: se da otra vuelta, que casi todos siguen sin practicar."""
        return super()._agotados() and self.cad.bastantes(self._entran())

    def _quedan(self) -> int:
        n = super()._quedan()
        otra_vuelta = n <= len(self.repartidos[self.paso]) and (self.base >= self.conf["ejercicios"] or ms.Mesa._agotados(self) and not self._agotados())
        return self.a["huecos"] if otra_vuelta else n

    def _apartar(self) -> None:
        """No he podido cerrar el paso. Lo que ha llegado se vuelve a mirar uno a uno, y lo que no valga se deja fuera: con uno malo dentro no se cerraría nunca. Si todos parecen buenos y
        sigue fallando, se quita uno cada vez, empezando por el último: primero los repasos, que otro puede hacer, y después los aportes. Quien lo mandó tiene mi recibo y puede demostrar que
        falta: prefiero perder el mando a que se pare la carrera."""
        malos, self.fallos = [], self.fallos + 1
        for x in self.aportes:
            y = x["suyo"]
            try:
                ca.leer_entrada(y)
                ident, cab, _, mv, utiles = abrir_aporte(self.cad, (self.dir / "aportes" / y["nombre"]).read_bytes(), y["f"])
                pide(entrada(self.cad, ident, y["f"], cab, mv, utiles, y["nombre"]) == y, "no es como lo apunté")
            except Exception as e:  # noqa: BLE001  sea lo que sea, ese no
                malos.append((x, f"{type(e).__name__} {e}"))
        if not malos and self.fallos > 2:
            malos = [(x, "el paso no se cierra con él") for x in self.aportes[-1:]] if not self.dichos else []
            for r in self.dichos[-1:]:
                print(f"aparto el repaso {r['id'][:12]} de {r['por']}: el paso no se cierra con él", flush=True)
            self.dichos = self.dichos[:-1]
        for x, por in malos:
            self.aportes = [y for y in self.aportes if y is not x]
            self.abiertos.pop(x["suyo"]["id"], None)
            print(f"aparto el aporte {x['suyo']['nombre']}: {por}", flush=True)
        self.vista_de = None

    def _cerrar(self, t: float) -> None:
        """Lo que va en el apunte, los números que salen y la firma. Después se aplica como lo aplicará cualquier otra mesa."""
        t0, a, (d, azar, repasos, fuera) = time.monotonic(), self.a, self._vista()
        self._hay_sitio()
        entran, espera, cabs = [], [], {}
        for x in d.esperan.values():
            if not d.a_prueba(x["cuenta"]):
                cab, carga = pq.abrir_sobre((self.dir / "aportes" / x["nombre"]).read_bytes())
                entran.append((x, self._medir(ligera(cab, recontar(cab)[0]), carga, x["nombre"])))
        for x in self.aportes:
            y = x["suyo"]
            if not d.fuera(y["cuenta"]) and y["paso"] >= self.paso - a["atraso"]:
                cabs[y["id"]] = x["cab"]
                espera.append(y) if d.a_prueba(y["cuenta"]) else entran.append((y, x))
        z = self._numeros(d, fuera, entran)
        t = round(t, 3)
        usados, repartidos = round(self.usados + t, 3), len(self.repartidos[self.paso])
        # Si el reloj de la anterior iba adelantado, se sigue desde el suyo. Y nunca antes que lo que lleva dentro: el azar que lo sorteará tiene que ser posterior.
        hora = max(int(time.time() * 1000), self.cad.ms + math.ceil(1000 * t) if self.cad.ms else 0, *(max(y["ms"], int(y["nombre"].split("-")[2][:13])) for y in [*(y for y, _ in entran), *espera]))
        fin = bool((a["minutos"] and usados >= 60 * a["minutos"]) or 0 < self.r["hasta"] <= hora or (a["pasos_max"] and self.paso + 1 >= a["pasos_max"]) or self.agotados)
        c = {"v": 1, "carrera": self.conf["id"], "mandato": self.cad.mandato, "paso": self.paso, "anterior": self.cad.ultimo, "ms": hora, "segundos": t, "usados": usados,
             "azar": azar, "ronda": self.cad.azar.tras(hora + int(1000 * self.r["margen"])), "repasos": repasos, "fuera": fuera,
             "aportes": [y | dict(zip(("peso", "factor"), z["pesos"].get(y["nombre"], (0.0, 0.0)))) for y, _ in entran], "espera": espera, "base": self.cad.base, "repartidos": repartidos,
             "lr": z["lr"], "k": z["k"], "norma": z["norma"], "cambio": cu.sha(z["cambio"]), "huella": z["huella"], "fin": fin}
        e = ca.leer_apunte(self.cuenta.sellar("enjambre/paso", c))
        self.cad.comprobar(e)  # lo mismo que mirarán las demás: si no pasara, sería un fallo de aquí
        abiertos, self.aportes = self.aportes, []
        try:
            self._aplicar(e, z, cabs)
        except BaseException:
            self.aportes = abiertos  # no se ha firmado nada que haya salido de aquí: siguen esperando
            raise
        self.abiertos, self.fallos = {}, 0
        self.dichos, self.vista_de = [r for r in self.dichos if r not in repasos and r["de"] in self.cad.juicios], None
        self.abierto = self.cerrado = time.monotonic()
        self._cobrar_deudas()
        print(f"paso {c['paso']}: {z['ejercicios']} ejercicios de {len({y['cuenta'] for y, _ in entran})} cuentas en {t:.0f} s, k {z['k']:.2f}, huella {z['huella'][:12]}"
              + (f", {len(espera)} a la espera" if espera else "") + (f", FUERA {fuera}" if fuera else "") + f" ({time.monotonic() - t0:.2f} s)", flush=True)
        self.ojo.notify_all()

    def _tomar(self, votos: list[dict], mandato: int, motivo: str) -> None:
        """Tomar el mando con esos votos y seguir por donde iba. Los ejercicios que ya estaban repartidos siguen siendo de quien los tiene."""
        hora = max(int(time.time() * 1000), self.cad.ms, *(ca.leer_voto(s)[1]["ms"] for s in votos))
        e = ca.leer_apunte(self.cuenta.sellar("enjambre/relevo", {"v": 1, "carrera": self.conf["id"], "mandato": mandato, "paso": self.paso, "anterior": self.cad.ultimo, "votos": votos,
                                                                "motivo": motivo, "ms": hora}))
        self.cad.comprobar(e)
        self._aplicar_relevo(e)
        self.aportes, self.abiertos, self.dichos, ya = [], {}, [], {}
        ahora = time.monotonic()
        for _, v in e.votos:
            for s in v.get("vales", [])[:8]:
                try:
                    _, mesa, x = cu.abrir(s, "enjambre/reparto")
                    if x["carrera"] == self.conf["id"] and x["paso"] == self.paso and mesa == self.cad.mandaron.get(x["mandato"]):
                        ya |= {j: {"equipo": x["equipo"], "hecho": False, "desde": ahora} for j in x["js"] if type(j) is int and 0 <= j < self.a["huecos"]}
                except (Falsa, KeyError, TypeError):
                    continue
        # De los demás no se sabe de quién eran, solo cuántos había: se dejan pasar. Si alguien los trae hechos, cuentan.
        cuantos = max([self.oido[1] if self.oido[0] == self.paso else 0, *(j + 1 for j in ya)])
        self.repartidos[self.paso] = {j: ya.get(j, {"equipo": "", "hecho": True, "desde": ahora}) for j in range(min(cuantos, self.a["huecos"]))}
        self._dar_por_vivos()
        if (f := self.dir / "repartos.jsonl").exists():
            fo.guardar(f, "".join(fo.linea(x) + "\n" for x in fo.leer_jsonl(f) if x["paso"] < self.paso))
        for j, h in self.repartidos[self.paso].items():
            self._linea_en("repartos", {"paso": self.paso, "base": self.base, "equipo": h["equipo"], "js": [j]})
        self.abierto = ahora
        print(f"TOMO EL MANDO: mandato {mandato}, paso {self.paso}, {len(votos)} votos ({motivo})", flush=True)
        self.ojo.notify_all()

    # --- Repartir y recibir ---

    def _sitio(self, nombre: str) -> None:
        """Los topes de quien no tiene historia. No es una puerta cerrada: es una cola, por orden de llegada. Un sitio se tiene mientras se trabaja: quien en tres pasos no entrega nada que enseñe
        algo lo pierde y vuelve detrás de los demás, él y su red. Así nadie cierra la entrada a base de pedir.
        Cada red tiene `por_red` sitios asegurados. Detrás de una misma dirección puede haber un barrio o una universidad: de lo que las demás no estén pidiendo puede coger más, hasta la mitad de
        todos. La cuarta parte se deja sin dar, para la red que llegue después."""
        d, ahora, red, paso = self._vista()[0], time.monotonic(), me.red_de(getattr(self.viene, "ip", "")), self.a["segundos"]
        historia = lambda q: d.cuentas.get(q, {}).get("buenos") or d.fuera(q)
        if historia(nombre) or not d.repasa:
            return
        trabajan = {x["cuenta"] for x in d.esperan.values()} | {j["cuenta"] for j in d.juicios.values()} | {x["suyo"]["cuenta"] for x in self.aportes if x["suyo"]["utiles"]}
        sigue = lambda q, x: ahora - max(x["visto"], self.equipos.get(q, x)["visto"]) < 2 * self.a["silencio"]  # con un lote entre manos no pide otro en un buen rato, pero avisa de que sigue ahí
        for q, x in list(self.estrenos.items()):
            if historia(q) or not sigue(q, x):
                del self.estrenos[q]
            elif q in trabajan:  # lo que ha entregado está por comprobar: no se le cuenta la espera
                x["desde"], x["paso"] = ahora, self.paso
            elif self.paso >= x["paso"] + 3 and ahora - x["desde"] > 3 * paso:
                del self.estrenos[q]
                for y in (q, x["red"]):
                    self.plantones[y] = self.plantones.get(y, 0) + 1
        self.cola = {q: x for q, x in self.cola.items() if ahora - x["visto"] < 2 * self.a["silencio"] and q not in self.estrenos}
        if nombre not in self.estrenos:
            yo = self.cola.setdefault(nombre, {"red": red, "desde": ahora}) if len(self.cola) < 5000 else {"red": red, "desde": ahora}
            yo["visto"] = ahora
            por, tope, hay = self.r["por_red"], d.tope_nuevas(), Counter(x["red"] for x in self.estrenos.values())
            libres = tope - sum(q not in d.cuentas for q in self.estrenos)
            seguros, sueltos = [], []  # quién pasa con un sitio de su red y quién con uno de los que sobran: mil cuentas esperando en una red no van delante de las dos primeras de otra
            for q in sorted({**self.cola, nombre: yo}, key=lambda q: (self.plantones.get(self.cola.get(q, yo)["red"], 0), self.plantones.get(q, 0), self.cola.get(q, yo)["desde"])):
                r = self.cola.get(q, yo)["red"]
                if hay[r] < max(por, tope // 2):
                    (seguros if hay[r] < por else sueltos).append(q)
                hay[r] += 1
            nuevas = lambda l: sum(q not in d.cuentas for q in l)
            if nombre in seguros:
                if nombre not in d.cuentas and nuevas(seguros[:seguros.index(nombre)]) >= libres:
                    raise No(429, "están entrando muchas cuentas nuevas a la vez: espera tu turno")
            elif nombre not in sueltos or nuevas(seguros + sueltos[:sueltos.index(nombre)]) >= libres - max(por, tope // 4):
                raise No(429, "ya hay otras cuentas sin historia en tu misma red: espera a que se compruebe lo suyo")
            self.cola.pop(nombre, None)
            self.estrenos[nombre] = {"red": red, "desde": ahora, "paso": self.paso}
        self.estrenos[nombre]["visto"] = ahora
        if d.a_prueba(nombre) and self._esperando(d, nombre) >= self.r["esperando"]:
            raise No(429, "lo que has hecho espera a que otro equipo lo compruebe")

    def _tope(self, nombre: str) -> int:
        """Los ejercicios que una cuenta puede tener a medias: cuatro veces lo que más ha entregado de una vez, y pocos si aún no ha entregado nada. Con cada lote que se queda sin hacer, la
        mitad. Así, quien pide todos y no hace ninguno no deja a los demás sin trabajo."""
        d = self._vista()[0]
        n = max(self.r["de_prueba"] * (1 if d.veteranas() else 3), 4 * d.cuentas.get(nombre, {}).get("mayor", 0))
        return max(1, n >> min(self.debe.get(nombre, 0), 20))

    def _pendientes(self, nombre: str) -> int:
        return sum(h["equipo"] == nombre and not h["hecho"] for p, hs in self.repartidos.items() if p >= self.paso - self.a["atraso"] for h in hs.values())

    def _atrasados(self, ya: dict, ahora: float, menos: set) -> list[int]:
        """Lo que se dio hace más de dos pasos y medio sigue sin hacer: si ya no queda otra cosa que dar, se le da a otro, primero lo más viejo."""
        vale = 2.5 * self.a["segundos"]
        return sorted((j for j, h in ya.items() if h["equipo"] and not h["hecho"] and j not in menos and ahora - h["desde"] > vale), key=lambda j: ya[j]["desde"]) if vale else []

    def _cobrar_deudas(self) -> None:
        """Al salir un paso de plazo, quien pidió ejercicios de él y no entregó ninguno debe un lote. Se le perdona todo en cuanto entrega algo que enseñe."""
        hs = self.repartidos.get(self.paso - self.a["atraso"] - 1, {}).values()
        for q in {h["equipo"] for h in hs if h["equipo"]} - {h["equipo"] for h in hs if h["hecho"]}:
            self.debe[q] = self.debe.get(q, 0) + 1

    def _hechos(self, p: int, js: list[int]) -> None:
        """Marca unos huecos como hechos. Los que no me constan son de un reparto de la mesa anterior: cuentan también como repartidos."""
        ya = self.repartidos.get(p, {})
        for j in range(len(ya), max(js) + 1) if p == self.paso and max(js) < self.a["huecos"] else ():
            ya[j] = {"equipo": "", "hecho": True, "desde": 0.0}
        for j in js:
            if j in ya:
                ya[j]["hecho"] = True

    def _falta_copia(self) -> bool:
        """¿Hay mesas siguiéndome y ninguna tiene todavía el último paso? Aquellas en las que no se puede entrar no cuentan: si me apago yo, a ellas no llegaría nadie."""
        ahora = time.monotonic()
        van = [n for q, (n, t) in list(self.copias.items()) if ahora - t < 4 * self.r["calla"] and self.mesas.entro(q) is not False]
        return bool(van) and max(van) < len(self.cad.es) and ahora - self.cerrado < self.r["copia"]

    def _esperando(self, d: ca.Cadena, nombre: str) -> int:
        return sum(x["cuenta"] == nombre for x in d.esperan.values()) + sum(x["suyo"]["cuenta"] == nombre for x in self.aportes)

    def pedir_huecos(self, nombre: str, cuantos: int) -> dict:
        with self.ojo:
            if not self.fin:
                self._sitio(nombre)
            self.ojo.wait_for(lambda: self.parar.is_set() or not self._falta_copia(), self.r["copia"])
            self._solo_si_mando()
            cuantos = min(cuantos, self._tope(nombre) - self._pendientes(nombre))
            quedan = self.cad.para_trabajar(time.time())
            r = super().pedir_huecos(nombre, 0 if quedan == 0 else max(0, min(cuantos, self.r["de_prueba"]) if self._vista()[0].a_prueba(nombre) else cuantos))
            if quedan is not None and not r["fin"]:
                r["quedan"] = quedan
            if r["huecos"]:
                self.con_huecos[1].add(nombre)
                r["vale"] = self.cuenta.sellar("enjambre/reparto", {"v": 1, "carrera": self.conf["id"], "mandato": self.cad.mandato, "paso": self.paso, "base": self.base, "equipo": nombre,
                                                                    "js": [h["j"] for h in r["huecos"]]})
            return r

    def recibir_aporte(self, f: str, b: bytes) -> dict:
        """El aporte lo puede traer cualquiera: vale por la firma de quien lo hizo."""
        with self.ojo:
            ident, cab, carga, mv, utiles = abrir_aporte(self.cad, b, f)
        try:
            x = self._medir(cab, carga, "")
        except ValueError as e:
            raise No(400, str(e)) from None
        with self.ojo:
            self._solo_si_mando()
            quien, p, js, d = cab["equipo"], cab["paso"], [h["j"] for h in cab["huecos"]], self._vista()[0]
            if ident in self.cad.ids or ident in self.abiertos:
                return {"paso": self.paso, "bien": True, "ya": True, "acuse": self._acuse(ident, quien) if ident in self.abiertos else None}
            if d.fuera(quien):
                raise No(403, f"equipo fuera: {d.fuera(quien)}")
            if self.fin or not self.paso - self.a["atraso"] <= p <= self.paso:
                self._ficha(quien)["tarde"] += 1
                self._suceso("tarde", quien, de=p, huecos=len(js))
                raise No(409, f"tarde: era del paso {p} y va por el {self.paso}")
            if self.cad.solo_repasos:
                self._ficha(quien)["tarde"] += 1
                raise No(409, f"tarde: {ACABA} y va por el {self.paso}")
            if cab["ms"] > 1000 * (time.time() + ADELANTO):  # el sorteo de su repaso tiene que salir después de que lo firme
                raise No(425, f"la hora de tu ordenador va {cab['ms'] / 1000 - time.time():.0f} s por delante de la mía")
            y = entrada(self.cad, ident, f, cab, mv, utiles, "")
            hs = self.cad.huecos_de(y)
            if hs & self.cad.gastados or any(hs & self.cad.huecos_de(z["suyo"]) for z in self.aportes):
                raise No(409, "esos huecos ya están hechos")
            if mv < 0 and not d.cuentas.get(quien, {}).get("buenos") or mv >= 0 and p < self.paso and max(js) >= self.cad.bases[p + 1] - self.cad.bases[p]:
                raise No(409, "esos huecos no constan")
            nuevas = {y["suyo"]["cuenta"] for y in self.aportes} - set(self.cad.cuentas)
            if quien not in self.cad.cuentas and quien not in nuevas and len(nuevas) >= self.cad.tope_nuevas() or d.a_prueba(quien) and self._esperando(d, quien) >= self.r["esperando"] + 2:
                raise No(429, "lo de las cuentas nuevas va por turnos: mándalo otra vez dentro de un rato")
            llega = max(int(time.time() * 1000), self.cad.ms)
            while (n := ca.nombre_de(self.paso, quien, llega, ident)) in self.cad.nombres or any(z["archivo"] == n for z in self.aportes):
                llega += 1
            x["archivo"], x["suyo"], x["cab"] = n, y | {"nombre": n}, ligera(cab, utiles)
            ca.leer_entrada(x["suyo"])
            self._al_disco(self.dir / "aportes" / n, b)
            self._linea_en("recibidos", {"nombre": n, "id": ident, "f": f, "mv": mv}, seguro=True)
            if mv >= 0:
                self._hechos(p, js)
            if utiles:
                self.debe.pop(quien, None)
            elif d.a_prueba(quien):  # de una cuenta sin historia, lo que no enseña nada es como no haberlo entregado
                self.debe[quien] = self.debe.get(quien, 0) + 1
            self.aportes.append(x)
            self.abiertos[ident] = self.dir / "aportes" / n
            acuse = self._acuse(ident, quien)
            self._cerrar_si_toca()
            return {"paso": self.paso, "bien": True, "acuse": acuse}

    def _repaso_para(self, nombre: str) -> dict | None:
        """La mesa no ofrece repasos: cada equipo mira en la cadena los que le han tocado (equipo_cuenta.py). Si los ofreciera ella, decidiría de hecho quién repasa a quién."""
        return None

    def respuestas(self, ident: str) -> dict:
        with self.ojo:
            f = self.sobres.get(ident)
        if not f or f.parent.name != "aportes":
            raise No(404, "ese aporte no está")
        return pq.abrir_sobre(f.read_bytes())[0]

    def recibir_repaso_firmado(self, f: str, b: bytes) -> dict:
        with self.ojo:
            self._solo_si_mando()
            r = self._juzgar(b, f)
            if any(x["id"] == r["id"] for x in self.dichos) or r["id"] in self.cad.repasados:
                return {"bien": True, "ya": True, "acuse": self._acuse(r["id"], r["por"], repasa=r["de"]) if r["id"] not in self.cad.repasados else None}
            if not self._vista()[0].puede_repasar(r["de"], r["por"]):
                raise No(409, "ese repaso no es tuyo o ya no hace falta")
            self._al_disco(self.dir / "aportes" / "repasos" / f"{r['id']}.sobre", b)
            self._linea_en("dichos", r, seguro=True)
            self.dichos.append(r)
            print(f"repaso de {r['de'][:12]} por {r['por']}: {'bien' if r['bien'] else 'NO CUADRA'}, coseno {r['coseno']:.4f}, fichas cambiadas {r['cambiadas']:.3f}", flush=True)
            return {"bien": True, "acuse": self._acuse(r["id"], r["por"], repasa=r["de"])}

    def _acuse(self, ident: str, quien: str, **mas) -> dict:
        """El recibo firmado de lo que me traen. Si mi apunte de este paso no lo llevara, sería la prueba de que lo escondo."""
        return self.cuenta.sellar("enjambre/acuse", {"v": 1, "carrera": self.conf["id"], "mandato": self.cad.mandato, "paso": self.paso, "id": ident, "cuenta": quien, "ms": int(time.time() * 1000)} | mas)

    # --- Votos y quejas ---

    def _callada(self) -> float:
        """Segundos sin noticias de la que manda, según la cadena y según mis oídos: lo menor de las dos cosas. Sin esto, bastaría con que alguien dijera que lleva un año callada."""
        return min(self.cad.callada(1000 * time.time()), time.time() - self.viva)

    def recibir_voto(self, s: dict) -> dict:
        q, v = ca.leer_voto(s)
        with self.ojo:
            pide(v["carrera"] == self.conf["id"], "ese voto es de otra carrera")
            if not self.cad.puede_votar(q, self._callada()):
                raise No(403, "todavía no tienes trabajo comprobado: tu voto no pesa")
            if not self.cad.mandato < v["mandato"] < self.cad.mandato + 100:
                raise No(409, f"eso ya está decidido: va por el mandato {self.cad.mandato}")
            vs = self.votos.setdefault(v["mandato"], {})
            if q not in vs and len(vs) < 1000 or q in vs and ca.leer_voto(vs[q])[1]["ms"] < v["ms"]:
                vs[q] = s
            self.despierta.set()  # antes de tomar el mando se mira a las demás: si alguna tiene un paso que a mí me falta, primero lo copio
            return {"mandato": self.cad.mandato, "manda": self.cad.manda}

    def _quiza_mandar(self, mandato: int) -> None:
        """¿Tengo ya los votos? Con más de la mitad del trabajo, sí. Con menos, si son la mayoría de los que han votado, la cadena lleva callada toda la espera larga y yo tampoco oigo a la
        que manda: a una mesa que sigue ahí no la quita una minoría."""
        todos = [(*ca.leer_voto(s), s) for s in self.votos[mandato].values()]
        p, caben = self.cad.comprobados(), ca.MAYOR // 2
        mios = sorted(((q, v, s) for q, v, s in todos if v["mesa"] == self.cuenta.dir and self.cad.vale_voto(v)), key=lambda x: -p.get(x[0], 0))
        mios = [x for x in mios if (caben := caben - len(cu.linea(x[2]))) > 0]  # en un apunte no cabe todo: primero, los que más pesan
        suma = lambda xs: sum(p.get(q, 0) for q, *_ in xs)
        if mios and not self.fin and 2 * suma(mios) >= suma(todos):
            ms = max([int(time.time() * 1000), self.cad.ms, *(v["ms"] for _, v, _ in mios if v["ms"] < 1000 * (time.time() + ADELANTO))])
            mios = [(q, v, s) for q, v, s in mios if v["ms"] <= ms]
            vale = self.cad.basta([(q, v) for q, v, _ in mios], self.cuenta.dir, mandato, ms)
            if vale == "muchos" or vale and self._callada() >= self.cad.larga:
                self._tomar([s for *_, s in mios], mandato, str(mios[-1][1].get("motivo", ""))[:80])

    def _apuntar_queja(self, s: dict, guardar=True) -> bool:
        """Solo caben quejas bien hechas y contra la que manda ahora. Las que traen una prueba que vale por sí sola, y las de quien trabaja o sigue la carrera, tienen su sitio: nadie las echa
        llenando el buzón. De cada cuenta, las tres últimas: lo que la que manda no admitió hace un rato ya no se puede probar otra vez."""
        i, q, c = ca.leer_queja(s)
        if c["carrera"] != self.conf["id"] or i in self.quejas or c["contra"] != self.cad.manda or c["mandato"] != self.cad.mandato:
            return False
        self.quejas = {k: x for k, x in self.quejas.items() if x["c"]["mandato"] == self.cad.mandato}
        prueba = ca.probada(self.cad, c)
        clase, tope = ("prueba", 20) if prueba else ("conocidas", 100) if q in self.cad.pesos() or q in self.mesas.por else ("otras", 50)
        suyas = [k for k, x in self.quejas.items() if x["quien"] == q]
        sobra = next((k for k in suyas if self.quejas[k]["clase"] != "prueba"), None) if len(suyas) >= 3 else None
        if len(suyas) >= 3 and not sobra or sum(x["clase"] == clase for k, x in self.quejas.items() if k != sobra) >= tope:
            return False
        self.quejas.pop(sobra, None)
        self.quejas[i], self.van_quejas = {"quien": q, "c": c, "s": s, "clase": clase}, self.van_quejas + 1
        if prueba and self.cad.mandato not in self.probadas:
            self.probadas[self.cad.mandato] = prueba
            print(f"HACE TRAMPAS, y hay prueba: la mesa {self.cad.manda} {prueba}", flush=True)
        if guardar and (prueba or q == self.cuenta.dir):  # lo demás lo tiene quien se queja: si no, el disco lo llenaría cualquiera
            self._linea_en("quejas", s)
        return True

    def _quejarse(self, motivo: str, **en) -> None:
        """Se dice con mi firma, a todas las mesas, y que cada cual lo compruebe."""
        s = self.cuenta.sellar("enjambre/queja", {"v": 1, "carrera": self.conf["id"], "mandato": self.cad.mandato, "contra": self.cad.manda, "motivo": motivo[:300], "ms": int(time.time() * 1000)} | en)
        with self.ojo:
            self._apuntar_queja(s)
            self._suceso("queja", self.cad.manda, motivo=motivo)
        self.mesas.decir(self.mesas.urls({self.url}), "/queja", s, self.cuenta)

    def avisar_tarde(self, falta: int, va: int) -> None:
        if not self.tarde:
            self.tarde = True
            print(f"LLEGO TARDE: esta carrera va por el paso {va}, y nadie de los que conozco guarda ya lo del paso {falta}. Sigo preguntando; si no, entro en la siguiente.", flush=True)

    def objetar(self, e: ca.Apunte, motivo: str) -> None:
        """Lo que ha publicado la que manda no cuadra: me paro ahí, y lo digo."""
        if e.id in self.malos:
            return
        self.malos[e.id] = motivo
        if any(q["quien"] == self.cuenta.dir and q["c"].get("apunte") == e.id for q in list(self.quejas.values())):
            return  # ya lo dije antes de apagarme
        print(f"NO CUADRA el paso {e.c['paso']} de {e.quien}: {motivo}", flush=True)
        self._quejarse(motivo, paso=e.c["paso"], apunte=e.id)

    def _mira_doble(self, k: int, es: list[ca.Apunte]) -> bool:
        """¿Firma la que manda, para un sitio donde yo ya tengo un apunte suyo, otro distinto? Con los dos basta para probarlo."""
        if not es or k >= len(self.cad.es) or not ca.doble(self.cad, self.cad.es[k].s, es[0].s):
            return False
        if es[0].quien == self.cad.manda and es[0].c["mandato"] == self.cad.mandato and self.cad.mandato not in self.probadas:
            self._quejarse("firma dos apuntes distintos para el mismo paso", dos=[self.cad.es[k].s, es[0].s])
        return True

    # --- Mirar a las demás ---

    def reloj(self) -> None:
        threading.Thread(target=self._vigia, daemon=True).start()
        while not self.parar.wait(min(0.2, self.r["calla"] / 20)):
            with self.ojo:
                if self.mando:
                    for n in {n for n, q in self.equipos.items() if q["visto"] > -1e9 and not q["fuera"]} - set(self.vivos()) - self.callados:
                        self.callados.add(n)
                        self._suceso("callado", n)
                try:
                    self._cerrar_si_toca()
                except Exception as e:  # noqa: BLE001  que un fallo no deje la mesa callada sin decir nada
                    if isinstance(e, OSError) and not isinstance(e, FileNotFoundError):  # el disco. No es de ningún aporte: apartarlos no lo arregla, y de todos he dado recibo
                        self._con_disco_malo(e)
                        self.parar.wait(1.0)
                        continue
                    print(f"NO PUEDO CERRAR EL PASO {self.paso}: {type(e).__name__} {e}", flush=True)
                    self._apartar()
                    self.parar.wait(0.2)

    def _con_disco_malo(self, e: OSError) -> None:
        """No puedo guardar el paso, así que ni lo firmo ni lo sigo. Se intenta unas cuantas veces, por si se hace sitio; si no, la mesa se cierra, y si mandaba los equipos eligen a otra."""
        self.sin_disco += 1
        print(f"NO PUEDO GUARDAR EL PASO {self.paso}, y no lo doy por hecho: {type(e).__name__} {e}", flush=True)
        if self.sin_disco == INTENTOS:
            self.avisa(f"No puedo guardar el paso {self.paso} en el disco{', así que no lo firmo y dejo de mandar' if self.mando else ''}. Haz sitio: la mesa seguirá por donde iba.")
            self.lista = False
            self.cerrar()

    def _vigia(self) -> None:
        while not self.parar.is_set():
            try:
                self.mirar()
            except Exception as e:  # noqa: BLE001  nada de lo que contesten otras puede parar esta
                print(f"mirando a las demás: {type(e).__name__} {e}", flush=True)
            self.despierta.wait(min(1.0, self.r["calla"] / 10))
            self.despierta.clear()

    def mirar(self) -> None:
        """Una vuelta: por dónde va cada una de las demás, anunciarse, copiar lo que falte y ver si hay una rama mejor. Cada cosa, por separado: lo que falle con una no estorba a lo demás."""
        self._seguir_en_pie()
        urls = dict.fromkeys([*filter(None, [self.mesas.url(self.cad.manda)]), *self.mesas.urls()])  # a la que manda, siempre; a las que fallan, de vez en cuando
        hs = [h for h in self.mesas.cabezas([u for u in urls if u != self.url], min(3.0, max(0.5, self.r["calla"] / 5))) if h["cuenta"] != self.cuenta.dir]
        self.oigo = any(h["cuenta"] == self.cad.manda for h in hs)
        if self.url and time.monotonic() > self.avisado:
            self._anunciarse()
        # Primero, la que manda. De las demás, antes las de quien tiene trabajo: el número de mandato y el de apuntes los dice cada una.
        p, manda, calla = self.cad.pesos(), self.cad.manda, self.r["calla"]
        suyas = sorted(hs, key=lambda h: (-p.get(h["cuenta"], 0), -h["mandato"], -h["apuntes"]))
        for grupo, plazo in (([h for h in suyas if h["cuenta"] == manda], max(2.0, calla / 3)), ([h for h in suyas if h["cuenta"] != manda], max(1.0, calla / 6))):
            ultimo, tarde = self.cad.ultimo, time.monotonic() + me.PorDetras.TARDE
            quejas = self.quejas_de.de(lambda h: me.hablar_json(h["url"], "GET", f"/quejas?c={self.conf['id']}", tope=1 << 22)["quejas"][:200],
                                       [h for h in grupo if h["quejas"] != self.leidas.get(h["cuenta"], 0)], plazo, libres={manda, *p})
            ramas = self.ramas.de(lambda h, fin=tarde: me.rama(self.cad, h, fin=fin if h["cuenta"] != manda else float("inf")),
                                  [h for h in grupo if h["ultimo"] not in self.malos and h["ultimo"] not in self.cad.sitios], plazo, ultimo, {manda, *p})
            for h in grupo:
                try:
                    self._mirar_una(h, quejas.get(h["url"]), ramas.get(h["url"]) if self.cad.ultimo == ultimo else None)
                except SinDisco as e:  # no es cosa de ella
                    self._con_disco_malo(e)
                    break
                except Exception as e:  # noqa: BLE001  de una mesa ajena puede venir cualquier cosa
                    self.mesas.resultado(h["url"], isinstance(e, (ca.Hora, Paciencia)))
                    print(f"{h['url']}: {type(e).__name__} {e}", flush=True)
        self.lista = True
        for f in (self._pasar_sueltos, self._pasar_recados, self._contar_votos, self._mirar_azares):
            try:
                f()
            except Exception as e:  # noqa: BLE001  tampoco lo que me han dejado otros
                print(f"{f.__name__}: {type(e).__name__} {e}", flush=True)

    def _contar_votos(self) -> None:
        with self.ojo:
            for n in sorted(self.votos):
                if n > self.cad.mandato and not self.mando:
                    self._quiza_mandar(n)

    def _mirar_azares(self) -> None:
        if self.por_mirar:
            e, ronda, v = self.por_mirar[0]
            if (mio := self.cad.azar.valor(ronda)) is not None:
                self.por_mirar.pop(0)
                if mio != v:
                    self.objetar(e, f"el azar de la ronda {ronda} no es el que salió")

    def _mirar_una(self, h: dict, quejas, rama) -> None:
        """`quejas` y `rama`: lo que ha contestado, su fallo, o None si aún no ha llegado."""
        if h.get("anuncio") and not self.mesas.url(h["cuenta"]):
            self.mesas.apuntar(h["anuncio"], self.cad.pesos())
        if type(quejas) is list:
            self.leidas[h["cuenta"]] = h["quejas"]
            for s in quejas:
                try:
                    with self.ojo:
                        self._apuntar_queja(s)
                except Falsa:
                    continue
        if isinstance(rama, Exception):
            raise rama
        if rama:
            self._mirar_rama(h, *rama)
        if h["cuenta"] == self.cad.manda == h["manda"] and h["lista"] and h["ultimo"] in self.cad.sitios and self.cad.mandato not in self.probadas:
            # La oigo si va por donde yo. La que publica cosas que no valen, o la que ha hecho trampas, es como si callara; la que tiene aportes y no cierra pasos, también.
            if not h["recibidos"] or self.cad.callada(1000 * time.time()) < 3 * self.a["segundos"] + self.r["calla"]:
                self.viva = time.time()
            self.al_tanto = time.monotonic()
            self.oido = (h["paso"], h["dados"])
            if h["recibidos"]:
                self._adelantar(h)
        elif self.mando and (n := self.cad.sitios.get(h["ultimo"], 0)):
            self._copiada(h["cuenta"], n)

    def _anunciarse(self) -> None:
        s = me.anuncio(self.cuenta, self.conf["id"], self.url)
        self.mesas.apuntar(s, {self.cuenta.dir})
        rs = [r for r in self.mesas.decir(self.mesas.urls({self.url}), "/mesa", s, self.cuenta) if r]
        for r in rs:
            for otro in (r.get("mesas") or [])[:me.TOPE]:
                self.mesas.apuntar(otro, self.cad.pesos())
        self._si_entran([r.get("entro") for r in rs])
        self.avisado = time.monotonic() + self.r["calla"] * (0.2 if len(self.mesas.por) < 2 else 30 if self.entran else 1)  # estoy sola; se sabe que se me puede encontrar; o todavía no

    def _si_entran(self, dicen: list) -> None:
        """Lo que dicen las demás mesas de la dirección que anuncio. Con que una entre, vale: que alguna diga que no puede ser cosa suya. Quien lleva esta tiene que saberlo, que desde dentro no se nota."""
        si, no = sum(x is True for x in dicen), sum(x is False for x in dicen)
        antes, self.entran = self.entran, True if si else False if no else self.entran
        if self.entran is not antes:
            texto = f"Se puede entrar en esta mesa desde fuera, por {self.url}: lo ha comprobado otra." if self.entran else (
                f"NADIE PUEDE ENTRAR EN ESTA MESA por {self.url}: lo {'ha' if no == 1 else 'han'} probado {no} {'mesa y no le' if no == 1 else 'mesas y no les'} contesta. Abre ese puerto en el cortafuegos y en el router, "
                "y mira que la dirección sea la buena. Mientras tanto copia la carrera, pero nadie cuenta con ella.")
            print(texto, flush=True)
            self.avisa(texto)

    def _mirar_rama(self, h: dict, k: int, es: list[ca.Apunte]) -> None:
        n = len(self.cad.es)
        if any(e.id in self.malos for e in es):
            self.malos[h["ultimo"]] = "va detrás de otro malo"
            return
        if self._mira_doble(k, es) and not any(e.tipo == "relevo" for e in es):  # a la que firma dos veces lo mismo no se la sigue en la segunda
            return
        if not es:
            return
        if k == n and not self.mando:
            for e in es:
                self._uno_mas(e, h)
            if h["cuenta"] == self.cad.manda:
                self.mesas.decir([h["url"]], "/tengo", {"ultimo": self.cad.ultimo}, self.cuenta)
            return
        with self.ojo:
            otra = self.cad.hasta(k)
        for e in es:
            otra.comprobar(e)
            self._creible(e, otra.manda)
            otra.sumar(e)
        if len(self.cad.es) - max(k, self.heredados) > self.r["ventana"] or not self._puede_volver(self.cad.es[:k]):  # sin poder volver, se quedaría sin ninguna de las dos
            if ("otra rama", h["cuenta"]) not in self.vistos:
                self.vistos.add(("otra rama", h["cuenta"]))
                print(f"{h['url']} sigue otra rama desde el paso {otra.hasta(k).paso}, hace demasiado para pasarse sola a ella: decide quien lleva esta mesa", flush=True)
        elif ca.mejor(self.cad, otra) and len(self.cad.es) == n and (self.mando or self.oigo or time.monotonic() - self.al_tanto > self.r["calla"]):  # si no, a la siguiente vuelta
            self._cambiar(k, es, h)

    def _creible(self, e: ca.Apunte, mandaba: str) -> None:
        """Un relevo que votan pocos alega que la que mandaba ha callado un buen rato. Si para mí sigue mandando y sé que no, no lo sigo: porque la he oído, o porque soy yo y seguía en pie. Una mesa
        no deja el mando porque no haya nadie trabajando."""
        t, ahora = e.c["ms"] / 1000 - self.cad.larga / 2, time.time()
        if e.pocos and mandaba == self.cad.manda and (self.en_pie[0] < t if mandaba == self.cuenta.dir else self.viva > t and ahora - self.viva < 2 * self.cad.larga):
            raise Paciencia("un relevo que votan pocos, y sé que la que mandaba seguía ahí")

    def _seguir_en_pie(self) -> None:
        """Apunta que sigo en marcha. Apagarme un momento no es haber callado; un rato largo, o que se duerma el ordenador, sí."""
        ahora, (desde, hasta) = time.time(), self.en_pie
        self.en_pie = [desde if 0 <= ahora - hasta < self.cad.larga / 2 else ahora, ahora]
        if ahora - self.en_pie_guardado > min(60.0, self.cad.larga / 10):
            self.en_pie_guardado = ahora
            with suppress(OSError):  # sin sitio en el disco, otras cosas importan más
                fo.guardar_json(self.dir / "en_pie.json", self.en_pie)

    def _copiada(self, quien: str, n: int) -> None:
        with self.ojo:
            self.copias[quien] = (max(n, self.copias.get(quien, (0,))[0]), time.monotonic())
            self.ojo.notify_all()

    @property
    def cabe(self) -> int:
        return cabe(self.conf)

    def _adelantar(self, h: dict) -> None:
        """Se trae los aportes según le llegan a la que manda: al cerrarse el paso ya están aquí, y si ella se apaga se ha perdido lo menos posible. Con tope: lo que no llegue así, llegará
        con su apunte."""
        d = self.dir / "aportes" / "previos"
        for x in me.hablar_json(h["url"], "GET", f"/recibidos?c={self.conf['id']}")["aportes"][:self.a["huecos"]]:
            if ca.SHA.fullmatch(x) and x not in self.sobres and not (d / x).exists():
                hay = [f.stat().st_size for f in d.iterdir()]
                if len(hay) >= 64 or sum(hay) > max(1 << 28, 16 * self.cabe):
                    return
                self._bajar(x, d / x, [h["url"]])

    def _bajar(self, ident: str, f: Path, urls) -> bool:
        for u in dict.fromkeys(urls):
            try:
                b = me.hablar(u, "GET", f"/sobre?id={ident}&c={self.conf['id']}", espera=20.0, tope=self.cabe)
            except me.FALLOS as e:
                if getattr(e, "codigo", 0) in (429, 503):
                    self.frenada = time.monotonic()
                continue
            if cu.sha(b) == ident:
                self._al_disco(f, b, seguro=False)
                return True
        return False

    def _uno_mas(self, e: ca.Apunte, h: dict) -> None:
        """Trae lo que hace falta para un apunte y lo sigue. Si no cuadra y es de quien manda, se dice."""
        try:
            if e.tipo == "paso" and e.quien == self.cad.manda and e.c["paso"] == self.paso:  # aunque no lo siga: cuántos ejercicios había repartido hay que saberlo si me toca seguir a mí
                self.oido = (self.paso, min(e.c["repartidos"], self.a["huecos"]))
            if e.tipo == "paso" and self.cad.mandato in self.probadas and e.c["mandato"] == self.cad.mandato and h["cuenta"] == self.cad.manda:  # lo que ya copió otra, sí: hay que ir a la par
                raise Paciencia(f"no sigo a una mesa que {self.probadas[self.cad.mandato]}")
            with self.ojo:
                self.cad.comprobar(e)  # antes de bajar nada
                self._creible(e, self.cad.manda)
            self._traer(e, h)
            try:
                self._seguir(e)
            except NoEsta as x:  # el cambio no sale igual, bit a bit: hay que mirar el suyo
                if not self._bajar(str(x), self.dir / "aportes" / "cambios" / str(x), [h["url"], *self.mesas.urls({self.url})]):
                    raise
                self._seguir(e)
            self.heredados = self.cad.de_oidas(len(self.cad.es) - 1, self.heredados)
            self.faltan.pop(e.id, None)
            print(f"RELEVO: manda {e.quien}, mandato {e.c['mandato']}, desde el paso {self.paso}" if e.tipo == "relevo" else
                  f"paso {e.c['paso']} rehecho, y cuadra: {len(e.c['aportes'])} aportes, huella {e.c['huella'][:12]}", flush=True)
        except NoEsta as x:  # puede ser la red: se insiste un rato antes de quejarse
            desde = self.faltan.setdefault(e.id, time.monotonic())
            if h["paso"] - e.c.get("paso", 0) > self.a["copia_cada"]:  # no es que lo esconda: de lo de hace mucho, quien tiene poco disco ya no guarda los gradientes
                self.avisar_tarde(e.c.get("paso", 0), h["paso"])
            elif time.monotonic() - max(desde, self.frenada) > self.r["calla"] and e.quien == self.cad.manda:
                self.objetar(e, f"no enseña un fichero que nombra: {x}")
            raise ConnectionError(f"no llega {x}") from None
        except Falsa as x:
            if e.quien == self.cad.manda and e.c.get("anterior") == self.cad.ultimo and e.tipo == "paso" and not isinstance(x, (ca.Hora, Paciencia)):
                self.objetar(e, str(x))
            raise

    def _traer(self, e: ca.Apunte, h: dict) -> None:
        if e.tipo != "paso":
            return
        d = self.dir / "aportes"
        faltan = {x["id"]: d / x["nombre"] for x in e.c["aportes"] + e.c["espera"]} | {r["id"]: d / "repasos" / f"{r['id']}.sobre" for r in e.c["repasos"]}
        for f in (d / "previos").iterdir():  # lo que se adelantó y nunca llegó a la cadena
            if time.time() - f.stat().st_mtime > max(600.0, 20 * self.a["segundos"]):
                f.unlink(missing_ok=True)
        for ident, f in faltan.items():
            if f.exists() and cu.sha(f.read_bytes()) == ident:
                continue
            if (previo := d / "previos" / ident).exists():
                os.replace(previo, f)
            elif (ya := self.sobres.get(ident)) and ya.exists():
                self._al_disco(f, ya.read_bytes(), seguro=False)
            elif not self._bajar(ident, f, [h["url"], *self.mesas.urls({self.url})]):
                raise NoEsta(ident)

    # --- Pasar lo de otros a la que manda ---

    def recoger(self, ruta: str, cuerpo: bytes) -> dict:
        """No mando, pero quien no consigue entregar lo suyo me lo puede dejar: si la cadena no da un motivo para decirle que no, se lo paso yo a la que manda."""
        h, b = pq.abrir_sobre(cuerpo)
        with self.ojo:
            cad = self.cad.copia()
        if x := self.recados.dejar(cad, ruta, h["f"], b):
            raise No(429 if x.startswith("ya tengo") else 409, x)
        self.despierta.set()
        return {"bien": True, "recogido": True, "paso": cad.paso}

    def _pasar_recados(self) -> None:
        url = self.mesas.url(self.cad.manda)
        if not self.recados.por or not (url or self.mando):
            return
        if self.mando:  # me los dejaron cuando mandaba otra: ahora los recibo yo
            for i, x in list(self.recados.por.items()):
                self.recados.por.pop(i, None)
                try:
                    self.escribir(x["ruta"], {}, self.cuenta.dir, pq.sobre({"f": x["f"]}, x["b"]))
                except No as e:
                    print(f"algo que me dejó {x['de']} ya no vale: {e}", flush=True)
            return
        with self.ojo:
            cad = self.cad.copia()
        mandar = lambda ruta, x: me.entender(self.mesas.pedir(url, "POST", f"{ruta}?c={self.conf['id']}", x, cuenta=self.cuenta, espera=20.0, tope=me.CORTA))
        for i, x in self.recados.pasar(cad, mandar, frenado=time.monotonic() - self.frenada < 60):
            if x.get("dicho"):
                continue
            x["dicho"] = True
            if x["acuse"] and ca.esconde(cad, x["acuse"][0]):
                self._quejarse(f"esconde algo de {x['de']} que firmó tener", acuse=x["acuse"][0])
            else:
                print(f"la que manda no admite algo de {x['de']}, y la cadena no da ningún motivo", flush=True)
                self._quejarse(f"no admite un {x['ruta'][1:]} bueno de {x['de']}", niega=i)

    def _cambiar(self, k: int, es: list[ca.Apunte], h: dict) -> None:
        """Deja la rama propia por una mejor: vuelve a donde se separaron y sigue desde ahí. Lo que tenía y la otra no trae se le pasa a quien manda."""
        with self.ojo:
            mios, self.cambiando = list(self.cad.es), True
            print(f"hay una rama mejor en {h['url']}: dejo {len(mios) - k} apuntes míos y sigo los suyos", flush=True)
            for y in [x["suyo"] for x in self.aportes] + [x for e in mios[k:] if e.tipo == "paso" for x in e.c["aportes"] + e.c["espera"]]:
                f = self.dir / "aportes" / y["nombre"]
                if f.exists():
                    self.sueltos.append((y["f"], f.read_bytes(), f, y["paso"]))
            self.abierto, self.aportes, self.abiertos = None, [], {}
        try:
            if k < len(mios):
                with self.ojo, self._sin_vuelta("pasarme a otra rama"):
                    self._rehacer(mios[:k])
            self._suceso("cambia de rama", self.cuenta.dir, deja=len(mios) - k)
            for e in es:
                self._uno_mas(e, h)
        except (Falsa, ConnectionError):
            with self.ojo:
                mia = ca.Cadena(self.conf)
                for e in mios:
                    mia.sumar(e)
                if not ca.mejor(mia, self.cad):  # la otra falla antes de llegar a ser mejor: me quedo donde estaba
                    with self._sin_vuelta("volver a mi rama"):
                        self._rehacer(mios)
                    self.abierto = time.monotonic()
            raise
        finally:
            self.cambiando = False

    def _pasar_sueltos(self) -> None:
        url = self.mesas.url(self.cad.manda)
        for f, b, fichero, paso in self.sueltos if url and not self.mando else ():
            if cu.sha(b) not in self.cad.ids and paso >= self.paso - self.a["atraso"]:
                try:
                    self.mesas.pedir(url, "POST", f"/aporte?c={self.conf['id']}", pq.sobre({"f": f}, b), cuenta=self.cuenta, espera=20.0, tope=me.CORTA)
                    print("le paso a la que manda un aporte que tenía", flush=True)
                except me.FALLOS:
                    pass
            if self.sobres.get(cu.sha(b)) != fichero:
                fichero.unlink(missing_ok=True)
                (self.dir / "respuestas" / f"{fichero.stem}.json").unlink(missing_ok=True)
        self.sueltos = [] if url else self.sueltos

    # --- Por la red ---

    def antes(self, ip: str, largo: int) -> None:
        self.viene.ip = ip
        if not self.ritmo.deja(ip):
            raise No(429, "demasiadas peticiones seguidas: espera un poco")
        if largo > pq.bytes_paquete(self.n, self.a["bits_subida"]) + (64 << 20):
            raise No(413, "demasiado grande")

    def vale(self, h, metodo: str, ruta: str, cuerpo: bytes, resumen="") -> bool:
        """La firma es de quien dice, para esta mesa, y no se ha usado antes."""
        ahora, firma = time.time(), h.get("X-Firma") or ""
        return cu.vale(self.conf["id"], h.get("X-Equipo") or "", metodo, ruta, h.get("X-Hora") or "0", cuerpo, firma, ahora, self.cuenta.dir, resumen) and self.gastadas.nueva(firma, ahora)

    def conocido(self, nombre: str) -> bool:
        """Quien ya ha hecho algo que vale en esta carrera, o tiene ejercicios míos por entregar. Las cuentas nuevas no cuestan nada, pero sin eso comparten el sitio."""
        q = self.cad.cuentas.get(nombre)
        if q and q["buenos"] and not q["fuera"]:
            return True
        if time.monotonic() > self.con_huecos[0]:  # se mira en cada petición, y en un paso hay miles: una vez por segundo
            self.con_huecos = time.monotonic() + 1, {h["equipo"] for hs in list(self.repartidos.values()) for h in list(hs.values()) if not h["hecho"]}
        return nombre in self.con_huecos[1]

    def clase(self, nombre: str) -> int:
        """Quien tiene trabajo comprobado; quien está empezando, y las mesas a las que he llegado yo en la dirección que anuncian; o nadie. Empieza quien tiene ejercicios por entregar, y lo sigue haciendo
        mientras lo que ha entregado espera a que alguien lo compruebe."""
        if q := self.cad.cuentas.get(nombre):
            return ventana.NADIE if q["fuera"] else ventana.TRABAJA if q["buenos"] else ventana.EMPIEZA
        return ventana.EMPIEZA if nombre in self.mesas.relojes or self.conocido(nombre) or any(nombre in f.name for f in list(self.abiertos.values())) else ventana.NADIE

    def cabeza(self, reto="") -> dict:
        """Por dónde voy, firmado. Lleva dentro el número que manda quien pregunta: así no sirve para otro, ni para más tarde."""
        c = self.cad  # sin esperar a nadie: aunque esté cerrando un paso largo, tiene que poder decir que sigue ahí
        es = c.es[:]
        h = {"carrera": self.conf["id"], "cuenta": self.cuenta.dir, "reto": reto[:64], "ms": int(time.time() * 1000), "manda": c.manda, "mandato": c.mandato, "apuntes": len(es),
             "ultimo": es[-1].id if es else self.conf["id"], "paso": c.paso, "fin": c.fin, "dados": len(self.repartidos.get(c.paso, {})), "recibidos": len(self.abiertos), "quejas": self.van_quejas,
             "lista": self.lista and not self._ya_firme(), "anuncio": self.mesas.por.get(self.cuenta.dir, {}).get("s")}
        return h | {"firmada": self.cuenta.sellar("enjambre/cabeza", h)}

    def _solo_si_mando(self) -> None:
        if not self.lista or self.cambiando or self._ya_firme():
            raise No(503, "un momento: miro si hay otra mesa que mande")
        if not self.mando:
            raise No(421, f"no mando yo: manda {self.cad.manda}")

    def perdida(self) -> bool:
        """La que mandaba se ha ido y nadie la puede relevar, porque aún no hay trabajo comprobado de nadie: quien lleva esta mesa hace bien en dejarla, y se abre otra carrera."""
        return not self.mando and not self.fin and not self.cad.comprobados() and min(self._callada(), time.time() - self.empece) > 2 * self.cad.larga

    def estado(self) -> dict:
        return super().estado() | {"manda": self.cad.manda, "mandato": self.cad.mandato, "yo": self.cuenta.dir, "mesas": len(self.mesas.por), "perdida": self.perdida(), "quejas": [q["c"]["motivo"] for q in list(self.quejas.values())]}

    def de_antes(self, ruta: str, q: dict):
        """Lo que piden de otra carrera que ya acabó y se llevó en este mismo ordenador: sus ajustes, su ficha, sus ejercicios, su cadena, lo que escribieron los equipos y lo que había aprendido al final. Hace falta
        para comprobarla y examinar a esa IA, y puede que no lo tenga nadie más: nada más acabar la semana, la mesa pasa a la carrera siguiente. None si no la hay."""
        n = q.get("c", "")
        if n == self.conf["id"]:
            return None
        x = self._de_otra(ruta, q, n) if re.fullmatch("[0-9a-f]{64}", n) else None
        if x is None and ruta == "/fichero":  # que no se lleve el de esta creyendo que es de aquella
            raise No(404, "no existe")
        return x

    def _de_otra(self, ruta: str, q: dict, n: str):
        if ruta not in ("/config", "/apuntes", "/fichero", "/manifiesto.json", "/banco.jsonl") or "solo" in q:
            return None
        d = self.dir.parent / n[:16]
        with suppress(OSError, ValueError, KeyError, TypeError):
            if firmas.leer_json((d / "mesa.json").read_bytes())["id"] != n:
                return None
            if ruta == "/config":
                return d / "mesa.json"
            if ruta in ("/manifiesto.json", "/banco.jsonl"):
                return d / ruta[1:] if (d / ruta[1:]).is_file() else None
            if ruta == "/fichero":
                r = q.get("ruta", "")
                return d / r if re.fullmatch(r"copias/paso-\d{5,9}/anadido/adapter_model\.safetensors|respuestas/\d{6,9}-0x[0-9a-f]{40}-\d{1,20}\.json", r) and (d / r).is_file() else None
            es, ocupan = [], 0
            with (d / "apuntes.jsonl").open("rb") as f:
                for l in itertools.islice(f, max(0, int(q.get("desde", 0))), None):
                    ocupan += len(l)
                    if len(es) >= me.POR_VEZ or es and ocupan > ca.MAYOR:
                        break
                    es.append(firmas.leer_json(l))
            return {"apuntes": es}
        return None

    def leer(self, ruta: str, q: dict):
        if ruta not in ("/cabeza", "/apuntes", "/sobre", "/recibidos", "/mesas", "/quejas", "/votos", "/recado"):
            return super().leer(ruta, q)
        self._es_esta(q)
        if ruta == "/cabeza":
            return self.cabeza(q.get("reto", ""))
        if ruta == "/recado":  # lo que la que manda no me admite: que cada cual lo pruebe por sí mismo
            if not (x := self.recados.por.get(q["id"])):
                raise No(404, "eso no lo tengo")
            return pq.sobre({"ruta": x["ruta"], "f": x["f"]}, x["b"])
        if ruta == "/apuntes":
            es = self.cad.es[max(0, int(q.get("desde", 0))):]
            if q.get("solo") == "ids":
                return {"ids": [e.id for e in es]}
            ocupan = itertools.accumulate(len(e.s["c"]) for e in es[:me.POR_VEZ])  # los puestos no leen listas de más de 32 MB: con cien equipos, doscientos pasos ya no caben
            return {"apuntes": [e.s for i, (e, n) in enumerate(zip(es, ocupan)) if not i or n <= ca.MAYOR]}
        if ruta == "/sobre":
            f = self.sobres.get(q["id"]) or self.abiertos.get(q["id"])
            if not f:
                raise No(404, "eso no está en la cadena")
            return f
        if ruta == "/recibidos":
            return {"aportes": list(self.abiertos)}
        if ruta == "/mesas":
            return {"mesas": self.mesas.anuncios(self.cuenta.dir)}
        return {"quejas": [x["s"] for x in list(self.quejas.values())]} if ruta == "/quejas" else {"votos": [s for v in list(self.votos.values()) for s in v.values()]}

    def escribir(self, ruta: str, q: dict, nombre: str, cuerpo: bytes) -> dict:
        self._es_esta(q)
        try:
            if ruta == "/mesa":
                donde = lambda: {q: x["url"] for q, x in list(self.mesas.por.items())}
                antes = donde()
                if self.mesas.apuntar(firmas.leer_json(cuerpo), self.cad.pesos()) and donde() != antes:  # si solo lo renueva, no: se estarían saludando las dos sin parar
                    self.avisado = 0.0  # que ella también sepa de mí
                    self.despierta.set()  # y a ver si se puede entrar en la suya
                return {"mesas": self.mesas.anuncios(self.cuenta.dir), "entro": self.mesas.entro(nombre)}
            if ruta == "/voto":
                return self.recibir_voto(firmas.leer_json(cuerpo))
            if ruta == "/queja":
                with self.ojo:
                    return {"nueva": self._apuntar_queja(firmas.leer_json(cuerpo))}
            if ruta == "/tienes":  # de lo que tengo sin apuntar, otra vez el recibo: el primero pudo perderse por el camino
                with self.ojo:
                    ids = [i for i in firmas.leer_json(cuerpo)["ids"] if type(i) is str][:200]
                    de = {x["suyo"]["id"]: (x["suyo"]["cuenta"], {}) for x in self.aportes} | {r["id"]: (r["por"], {"repasa": r["de"]}) for r in self.dichos}
                    return {"faltan": [i for i in ids if i not in de and i not in self.cad.ids and i not in self.cad.repasados], "acuses": [self._acuse(i, de[i][0], **de[i][1]) for i in ids if i in de] if self.mando else []}
            if ruta == "/tengo":
                n = self.cad.sitios.get(firmas.leer_json(cuerpo)["ultimo"], 0)
                if n and nombre != self.cuenta.dir:
                    self._copiada(nombre, n)
                return {"bien": bool(n)}
            if ruta == "/adios":  # se dice a todas: así en todas queda con qué añadido acabó cada equipo
                with self.ojo:
                    if nombre in self.equipos:
                        self.equipos[nombre]["visto"] = -1e9
                        self.callados.add(nombre)
                        self._suceso("adios", nombre, **{k: v for k, v in firmas.leer_json(cuerpo).items() if k in ("con", "huella")})
                return {"paso": self.paso, "fin": self.fin}
            if ruta == "/huecos" and self.fin:
                return {"fin": True, "paso": self.paso, "huecos": [], "repaso": None}
            if ruta in ("/aporte", "/repaso") and self.lista and not self.cambiando and not self.mando:
                return self.recoger(ruta, cuerpo)
            self._solo_si_mando()
            if ruta == "/aporte":
                h, b = pq.abrir_sobre(cuerpo)
                return self.recibir_aporte(h["f"], b)
            if ruta == "/repaso":
                h, b = pq.abrir_sobre(cuerpo)
                return self.recibir_repaso_firmado(h["f"], b)
            if ruta == "/latido" and nombre not in self.equipos:
                return {"paso": self.paso, "fin": self.fin}
        except Falsa as e:
            raise No(400, str(e)) from None
        return super().escribir(ruta, q, nombre, cuerpo)

    def apagar(self) -> None:
        with self.ojo:  # primero deja de mandar: que a quien estaba esperando no se le reparta nada ya
            self.lista = False
            self.parar.set()
            self.despierta.set()
            self.ojo.notify_all()


# --- Órdenes ---


def ordenes(s) -> None:
    """Las opciones de una carrera abierta en las órdenes de la mesa (mesa.py)."""
    q = s.choices["crear"]
    q.add_argument("--cuenta", default="", help="carrera abierta: el fichero con la clave de la mesa que empieza (se crea si no existe). Entra cualquiera, sin invitación")
    q.add_argument("--relevo", type=json.loads, default={}, help="JSON con ajustes de cadena.py, por ejemplo {\"calla\": 60}")
    ps = [s.choices["servir"], s.add_parser("seguir", help="copia y comprueba una carrera abierta de otra mesa, y la releva si hace falta")]
    ps[1].add_argument("--carpeta", required=True)
    ps[1].add_argument("--puerto", type=int, default=8080)
    ps[1].add_argument("--publica", help="la carpeta que se puede leer desde fuera; si no se dice, la de la mesa")
    ps[1].add_argument("--carrera", default="", help="el identificador de la carrera, para no fiarse de quien enseña la primera dirección")
    for p in ps:
        p.add_argument("--cuenta", default="", help="el fichero con la clave de la cuenta de esta mesa; se crea si no existe")
        p.add_argument("--firma-por", default="", metavar="N", help="en vez de --cuenta: el número del socket heredado al que se le piden las firmas, o tcp:IP:PUERTO (cuentas.CuentaPor)")
        p.add_argument("--estado-por", default="", metavar="N", help="por dónde va contando cómo va (estado.py)")
        p.add_argument("--url", default="", help="cómo llegan las demás a esta mesa: http://IP:PUERTO")
        p.add_argument("--de", default="", help="direcciones de otras mesas de la carrera, separadas por comas")


def ajustes(a) -> dict:
    if sobran := set(a.relevo) - {*ca.AJUSTES, "joven"}:
        raise SystemExit(f"ajustes que no existen: {sorted(sobran)}")
    ca.Azar((r := ca.AJUSTES | {"desde": int(time.time() * 1000)} | a.relevo)["azar"])
    return r | {"primera": r["primera"] or cu.Cuenta.de_fichero(a.cuenta).dir}


def bajar_carrera(urls: list[str], carpeta: Path, carrera="") -> dict:
    """Los ajustes y los ejercicios de una carrera, de la primera mesa que los dé enteros. Todo va atado a su identificador, así que da igual quién los dé."""
    for u in urls:
        try:
            conf = me.entender(me.con_calma(u, "GET", "/config", tope=me.LARGA))
            mio = hashlib.sha256(fo.linea({k: v for k, v in conf.items() if k != "id"}).encode()).hexdigest()
            if not conf.get("relevo") or conf["id"] != mio or carrera not in ("", mio):
                print(f"{u}: no es una carrera abierta, o no es la que se pide", flush=True)
                continue
            for n, sha in (("manifiesto.json", conf["manifiesto"]), ("banco.jsonl", conf["banco"]), *([(pq.PARTE, conf["parte_de"])] if conf.get("parte_de") else [])):
                b = me.con_calma(u, "GET", f"/{n}?c={mio}", espera=60.0)
                if cu.sha(b) != sha:
                    raise ConnectionError(f"{n} no es el de la carrera")
                carpeta.mkdir(parents=True, exist_ok=True)
                (carpeta / n).write_bytes(b)
            fo.guardar_json(carpeta / "mesa.json", conf)
            return conf
        except me.FALLOS as e:
            print(f"{u}: {type(e).__name__} {e}", flush=True)
            if no_cabe(e):
                raise SystemExit(NO_CABE) from None
    raise SystemExit("ninguna de esas direcciones da la carrera")


def clave_de(carpeta: Path, publica, dicha="") -> Path:
    """Dónde está la clave de una mesa. Si no se dice, en la carpeta personal, y una para cada carpeta: al lado de los resultados acabaría publicada con ellos. La que ya hubiera ahí de antes se
    sigue usando si nadie la puede ver."""
    a_la_vista = lambda f: any(f.resolve().is_relative_to(Path(c).resolve()) for c in (carpeta, publica or carpeta))
    antes = carpeta.resolve().with_name(carpeta.resolve().name + ".clave")
    clave = Path(dicha) if dicha else antes if antes.exists() and not a_la_vista(antes) else CLAVES / f"mesa-{cu.sha(str(carpeta.resolve()).encode())[:12]}.clave"
    if a_la_vista(clave):
        raise SystemExit(f"la clave no puede estar en {clave}: lo que hay en esa carpeta se publica")
    return clave


def servir(a) -> None:
    carpeta, urls = Path(a.carpeta), [u for u in a.de.split(",") if u]
    cuenta, estado = cu.CuentaPor(a.firma_por) if a.firma_por else cu.Cuenta.de_fichero(clave_de(carpeta, a.publica, a.cuenta)), Estado(a.estado_por)
    estado.fase("bajando", "la carrera")
    if a.que == "seguir" and not (carpeta / "mesa.json").exists():
        bajar_carrera(urls, carpeta, a.carrera)
    if "relevo" not in json.loads((carpeta / "mesa.json").read_text(encoding="utf-8")):
        raise SystemExit("esa carrera es de las de invitación: sin --cuenta")
    ip = os.environ.get("PUBLIC_IPADDR")  # una máquina alquilada sabe su dirección de fuera
    url = a.url or (f"http://{ip}:{os.environ.get(f'VAST_TCP_PORT_{a.puerto}', a.puerto)}" if ip else f"http://127.0.0.1:{a.puerto}")
    try:
        m = MesaRelevo(carpeta, cuenta, url, urls, a.publica)
    except OSError as e:
        if not no_cabe(e):
            raise
        estado.decir("error", texto=NO_CABE, grave=True)
        estado.cerrar()
        raise SystemExit(f"{NO_CABE}: {e}") from None
    if not me.direccion_buena(url, m.mesas.local):
        texto = f"Nadie de fuera puede llegar a {url}: di con --url cómo se llega a esta mesa. Así puede seguir la carrera, pero no relevar a la que manda."
        print(f"AVISO: {texto}", flush=True)
        estado.decir("aviso", texto=texto)
    m.paquetes = getattr(a, "paquetes", "")
    m.avisa, m.morir = lambda texto: estado.decir("aviso", texto=texto), lambda: (estado.cerrar(), os._exit(1))
    m.al_cambiar = lambda: (estado.cadena(m.cad, cuenta.dir), estado.fase("esperando", "mando yo" if m.mando else "sigo a la que manda"))
    w = ms.servidor(m, a.puerto)
    m.cerrar = lambda: threading.Thread(target=lambda: (m.apagar(), w.shutdown()), daemon=True).start()
    for s in (signal.SIGTERM, signal.SIGINT, *([signal.SIGBREAK] if hasattr(signal, "SIGBREAK") else [])):
        signal.signal(s, lambda *_: (m.apagar(), threading.Thread(target=w.shutdown, daemon=True).start()))
    print(f"mesa {cuenta.dir} en el puerto {w.server_port}: carrera {m.conf['id'][:12]}, paso {m.paso}, huella {m.viejos[m.paso][1][:12]}; manda {m.cad.manda}", flush=True)
    w.serve_forever()
    if m.sin_disco >= INTENTOS:
        estado.decir("error", texto=NO_CABE, grave=True)
    estado.cerrar()
    if m.sin_disco >= INTENTOS:
        raise SystemExit(NO_CABE)
