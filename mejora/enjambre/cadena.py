"""La cadena de pasos: qué pasó en una carrera y quién mandaba, en apuntes firmados y enlazados que cualquiera puede comprobar.

Cada paso cerrado es un apunte de la mesa que manda: qué aportes entran y con cuánto peso, qué dijeron los repasos, el resumen del cambio y la huella. Cada
relevo es otro apunte, con los votos que lo hacen bueno. Todos llevan el sha256 del anterior, así que no se puede quitar ni cambiar ninguno sin que se note.

Lo que hay que decidir sale de aquí, y por eso sale igual en todas partes: quién tiene trabajo comprobado, quién está fuera, qué aportes toca repasar y
quién puede hacerlo, cuánto vale cada voto y, si hay dos ramas, cuál es la buena. Son unos pocos KB por paso: también la lleva cada equipo. Los números del
añadido no están aquí; esos los rehace cada mesa (relevo.py). Solo biblioteca estándar.

Nada de esto se fía de lo que cada cual diga de sí mismo. El silencio de una mesa se mide con las horas de los apuntes, no con la palabra de quien vota; el trabajo, con lo que enseña y lo
que otros han rehecho; la hora de un aporte no puede ser posterior a la del apunte que lo lleva. Y lo que llega de fuera se mira entero, forma y tipos, antes de guardarlo: `leer_apunte`,
`leer_voto` y `leer_queja`.
"""

from __future__ import annotations

import copy
import hashlib
import itertools
import math
import re
import threading
import time
from dataclasses import dataclass, field

from . import cuentas as cu
from .cuentas import Falsa

AJUSTES = {
    # La cuenta de la mesa que empieza. Solo es la primera: en cuanto calle, los equipos eligen otra. Y cuándo se creó la carrera, en milésimas: su silencio se cuenta desde ahí.
    "primera": "", "desde": 0,
    # Cuándo tiene que haber acabado, en milésimas, aunque a su reloj le quede cuerda: no empieza a contar hasta que llega el primer equipo, y la red paga por semanas. 0: solo su reloj.
    "hasta": 0,
    # El azar de los sorteos: «drand», como en el resto de la red, o «falso:semilla:segundos» para las pruebas.
    "azar": "drand",
    # Segundos sin noticias de la que manda para votar a otra, lo que se espera a la votada antes de votar otra vez, y lo que hay que esperar para que, si con
    # el apagón se ha ido más de la mitad del trabajo, valga la mayoría de los que siguen.
    # Nunca menos de lo que duran tres pasos (`Cadena.larga`): entre uno y otro la cadena también calla.
    "calla": 30.0, "turno": 10.0, "espera_larga": 300.0,
    # Al cerrar un paso, lo que espera la que manda a que otra mesa lo tenga antes de repartir trabajo del siguiente y de cerrarlo. Así, si se apaga justo
    # entonces, lo que están haciendo los equipos le sirve a la que venga. Si nadie la sigue, no espera.
    "copia": 10.0,
    # El voto pesa lo enseñado en estos últimos pasos.
    "ventana": 30,
    # Recién llegados: cuentas nuevas que pueden empezar en un paso, y a la vez desde una misma red; aportes suyos que esperan a que se compruebe el primero;
    # y ejercicios por aporte hasta entonces (repasar uno grande le cuesta más a quien lo repasa).
    "nuevas": 8, "por_red": 2, "esperando": 3, "de_prueba": 32,
    # Cada repaso es de quien sale primero en el sorteo. Si pasan estos pasos sin él, vale también el del segundo, y así. Pasos de más, después del atraso normal, en los que todavía
    # se puede repasar un aporte: si no lo ha rehecho nadie, quien lo hizo vuelve a estar a prueba.
    "turno_repaso": 2, "repaso_plazo": 8,
    # Segundos entre la hora de un apunte y el azar que sortea los repasos de lo que lleva. Quien recibe el apunte antes de que salga ese azar sabe que la mesa no lo conocía al cerrar;
    # si le llega siempre después, desconfía y vota a otra. 0: no se mira (en las pruebas, con pasos de medio segundo).
    "margen": 15.0,
    # En los últimos pasos de una carrera con hora de acabar no entra ningún aporte nuevo: solo se repasa (`Cadena.solo_repasos`). Las carreras de antes de esta regla no traen este ajuste, y
    # a sus apuntes no se les exige.
    "final": 3,
    # Lo que nadie ha repasado de una cuenta no puede pasar de tantas veces lo que otros le han rehecho y estaba bien, contado en las fichas que enseñan, que son las que se pagan. Al aporte que lo
    # haría pasar le toca repaso seguro; a los demás, a suertes. Es también lo que admite el reparto de premios (premios/LEEME.md): así un honrado cobra todo lo que hace, y quien inventa algo se juega
    # siempre tanto como puede ganar. Las carreras de antes de esta regla no lo traen, y siguen con la suya (`SEGUIDOS`).
    "sin_repasar": 1,
    # Direcciones de esta misma máquina o red (127.x, 10.x…): solo en las pruebas. Fuera de ellas nadie puede mandar a una mesa a mirar ahí.
    "local": "no",
}
VOTO_VALE = 3  # apuntes que pueden añadirse entre lo que conocía quien vota y el relevo: la que manda puede seguir cerrando pasos mientras se la releva
SEGUIDOS = 9  # en las carreras que no traen `sin_repasar`: como mucho, aportes seguidos de una cuenta sin repasar
RELOJ = 5.0  # segundos que puede ir por delante la hora de un relevo votado por menos de la mitad: el silencio que alega tiene que haber pasado de verdad
JOVEN = 10  # pasos que lleva una carrera cuando la mayoría empieza a valer (`basta`). En las pruebas, que duran un minuto, se pone otro en los ajustes: `joven`
RESPIRO = 2  # pasos que tiene que haber después de un sorteo para que se pague un aporte al que no le tocó (premios/LEEME.md): lo que se tarda en echar a quien inventa
PROPIOS, SUYOS = 1 << 15, 32  # desde qué número de hueco van los que se coge cada cual, y cuántos le tocan en cada paso
GENESIS = 1692803367  # de drand; el azar de mentira cuenta igual


NOMBRE = re.compile(r"([0-9]{6,9})-(0x[0-9a-f]{40})-([0-9]{13})[0-9]{5}\.sobre")  # paso en que llegó, cuenta, a qué hora y las últimas cifras (nombre_de)
SHA = re.compile("[0-9a-f]{64}")


class Hora(Falsa):
    """La hora de un apunte no casa con la de este ordenador: puede ser él quien va mal, y por eso no se acusa a nadie."""


def pide(bien, que: str) -> None:
    if not bien:
        raise Falsa(que)


def entero(x, desde=0, hasta=1 << 53) -> bool:
    """Un entero de verdad: ni 3.0 ni True, que en Python valen lo mismo que 3 y 1 al comparar pero no al escribirlos."""
    return type(x) is int and desde <= x <= hasta


def numero(x) -> bool:
    return type(x) in (int, float) and abs(x) < 1e18


def nombre_de(paso: int, cuenta: str, llega: int, ident: str) -> str:
    """El nombre del fichero de un aporte. La mesa solo pone la hora a la que llegó; el final sale del propio aporte, así que no puede darles a dos el mismo y que uno pise al otro."""
    return f"{paso:06d}-{cuenta}-{llega:013d}{int(ident[:8], 16) % 100000:05d}.sobre"


def propios(carrera: str, cuenta: str, paso: int) -> range:
    """Los huecos que le tocan en un paso a quien tiene historia, sin que se los dé nadie. Son para cuando la que manda no le da trabajo, o no llega a ella: no puede dejar a nadie parado."""
    n = PROPIOS + SUYOS * (int(suerte(carrera, "propio", cuenta, str(paso))[:13], 16) % (PROPIOS // SUYOS))
    return range(n, n + SUYOS)


# --- El azar público ---


class Faltan(Exception):
    """Para dar por buena una cadena hace falta el azar de estas rondas."""


class Azar:
    """Rondas numeradas que nadie conoce antes de su hora. `valor` contesta None mientras no se sepa: entonces no hay sorteo, nunca uno más débil."""

    def __init__(self, que: str):
        self.que, self.memo, self.pidiendo = que, {}, {}
        partes = que.split(":")
        if partes[0] not in ("drand", "falso"):
            raise SystemExit(f"no sé sacar azar de {que!r}")
        self.periodo = float(partes[2]) if len(partes) > 2 else 3.0

    def tras(self, ms: int) -> int:
        """La primera ronda que sale cuando ya ha pasado un segundo de ese momento."""
        return int((ms / 1000 + 1 - GENESIS) // self.periodo) + 2

    def instante(self, ronda: int) -> float:
        return GENESIS + (ronda - 1) * self.periodo

    def valor(self, ronda: int) -> str | None:
        if ronda in self.memo or time.time() < self.instante(ronda):
            return self.memo.get(ronda)
        if self.que != "drand":
            self.memo[ronda] = hashlib.sha256(f"rv1/azar-falso\n{self.que}\n{ronda}".encode()).hexdigest()
        elif self.pidiendo.get(ronda, 0.0) < time.monotonic() and sum(t == float("inf") for t in list(self.pidiendo.values())) < 3:  # por detrás: comprobar su firma tarda
            self.pidiendo[ronda] = float("inf")
            threading.Thread(target=self._drand, args=(ronda,), daemon=True).start()
        return self.memo.get(ronda)

    def comparar(self, es: list[Apunte], sabidas: dict[str, str]) -> None:
        """El azar que publican esos apuntes, ¿es el que salió? `sabidas`: {ronda: azar} de drand, comprobadas por quien llama. Lanza Faltan con las que no estén, todas de una vez, o Falsa si una no
        es: con un azar a su gusto, quien escribe una rama a solas elige qué se repasa y quién."""
        dicen = [(ronda, v) for e in es if e.tipo == "paso" for ronda, v in e.c["azar"]]
        son = {ronda: sabidas.get(str(ronda)) if self.que == "drand" else self.valor(ronda) for ronda, _ in dicen}
        if self.que == "drand" and (faltan := sorted(r for r, v in son.items() if not v)):
            raise Faltan(faltan)
        for ronda, v in dicen:
            pide(son[ronda] == v, f"el azar de la ronda {ronda} no es el que salió")

    def _drand(self, ronda: int) -> None:
        import json

        from comun import azar_publico as ap
        from comun.red import pedir
        try:
            try:
                self.memo[ronda] = ap.pedir_ronda(ronda)[0].hex()
            except ImportError:  # sin py_ecc no se puede comprobar la firma: hacen falta dos sitios independientes que digan lo mismo
                vs = {json.loads(pedir(f"{f}{ap.CADENA}/public/{ronda}", espera=15, intentos=2))["signature"] for f in ap.FUENTES[:2]}
                if len(vs) == 1:
                    self.memo[ronda] = hashlib.sha256(bytes.fromhex(vs.pop())).hexdigest()
        except Exception as e:  # noqa: BLE001  sin red no hay azar; se volverá a pedir
            print(f"sin azar público para la ronda {ronda}: {type(e).__name__}", flush=True)
        self.pidiendo[ronda] = time.monotonic() + 10


def suerte(azar: str, *que: str) -> str:
    """El número, en hexadecimal, que le sale a algo en un sorteo público. Cada cual saca el suyo: que alguien entre o salga no cambia el de los demás."""
    return hashlib.sha256(("rv1/enjambre/suerte\n" + azar + "\n" + "\n".join(que)).encode()).hexdigest()


# --- La cadena ---


@dataclass
class Apunte:
    id: str
    quien: str
    tipo: str  # paso o relevo
    c: dict
    s: dict
    votos: list = field(default_factory=list)  # en un relevo: [(quién, cuerpo del voto)]
    pocos: bool = False  # un relevo votado por menos de la mitad del trabajo: quien haya oído a la que mandaba no tiene por qué seguirlo
    pronto: bool = False  # y es de esos solo por ser de los primeros pasos (`basta`): más de la mitad sí lo votó


MAYOR, MAYOR_VOTO = 15 << 20, 1 << 16  # bytes. Los puestos no leen apuntes de más de 16 MB (interno/premios/registros.go): uno que solo admitieran las mesas dejaría la carrera sin cobrar


def leer_apunte(s: dict) -> Apunte:
    """Un apunte con su firma y su forma comprobadas. Si encaja o no en una cadena se mira al añadirlo."""
    t = s.get("t") if type(s) is dict else None
    pide(t in ("enjambre/paso", "enjambre/relevo") and type(s.get("c")) is str and len(s["c"]) <= MAYOR, "no es un apunte, o es demasiado grande")
    i, q, c = cu.abrir(s, t)
    e = Apunte(i, q, t[9:], c, s)
    try:
        pide(all(entero(c[k]) for k in ("v", "mandato", "paso", "ms")) and SHA.fullmatch(c["carrera"]) and SHA.fullmatch(c["anterior"]), "apunte mal hecho: un número o un resumen no puede ser")
        if e.tipo == "relevo":
            pide(type(c["votos"]) is list and len(c["votos"]) <= 1000, "apunte mal hecho: votos")
            e.votos = [leer_voto(v) for v in c["votos"]]
            return e
        for x in c["aportes"] + c["espera"]:
            leer_entrada(x)
        pide(all(numero(x[k]) and x[k] >= 0 for x in c["aportes"] for k in ("peso", "factor")), "un peso no puede ser")
        pide(all(entero(c[k]) for k in ("ronda", "base", "repartidos")) and all(numero(c[k]) for k in ("segundos", "usados", "lr", "k", "norma")) and type(c["fin"]) is bool and type(c["fuera"]) is list,
             "apunte mal hecho: un número no puede ser")
        pide(all(SHA.fullmatch(y) for y in (c["cambio"], c["huella"])), "un resumen no puede ser")
        for r in c["repasos"]:
            leer_repaso(r)
        pide(all(type(y) is list and len(y) == 2 and entero(y[0]) and SHA.fullmatch(y[1]) for y in c["azar"]), "apunte mal hecho: un azar no puede ser")
    except (KeyError, TypeError, AttributeError) as x:
        raise Falsa(f"apunte mal hecho: {type(x).__name__}") from None
    return e


def leer_entrada(x: dict) -> None:
    """Lo que dice un apunte de un aporte. Con su nombre se escriben ficheros: aquí no pasa nada raro."""
    m = NOMBRE.fullmatch(x["nombre"])
    pide(m and m[2] == x["cuenta"] and SHA.fullmatch(x["id"]) and SHA.fullmatch(x["resp"]), "el nombre de un aporte no puede ser")
    js = x["js"]
    pide(type(js) is list and js and all(entero(j, 0, 65535) for j in js) and len(set(js)) == len(js) and type(x["f"]) is str and entero(x["mv"], -1)
         and all(entero(x[k]) for k in ("paso", "posiciones", "utiles", "ms")) and x["utiles"] <= len(js) and entero(x.get("fichas", 0), 0, FICHA), "lo que dice de un aporte no puede ser")


def leer_repaso(r: dict) -> None:
    """Lo que dice un apunte de un repaso. La mesa lo mira igual al recibirlo: uno que se admitiera y no se pudiera apuntar no dejaría cerrar el paso."""
    pide(SHA.fullmatch(r["id"]) and SHA.fullmatch(r["de"]) and cu.DIRECCION.fullmatch(r["por"]) and type(r["f"]) is str and type(r["bien"]) is bool
         and all(numero(r[k]) for k in ("coseno", "cambiadas", "notas_iguales")) and (r["razon"] is None or numero(r["razon"])) and entero(r.get("paso", 0)), "apunte mal hecho: un repaso no puede ser")


FICHA, DE_UNA_VEZ = (1 << 31) - 1, 256  # el número más alto de una ficha; y ejercicios en un aporte
FINALES = ("eog", "largo", "bucle")  # cómo acaba una respuesta: ella sola, por larga o dando vueltas


def son_fichas(xs, tope: int) -> bool:
    return type(xs) is list and len(xs) <= tope and set(map(type, xs)) <= {int} and (not xs or 0 <= min(xs) and max(xs) <= FICHA)


def tope_escrito(cuantos: int, a: dict) -> int:
    """Lo más que puede ocupar el fichero de lo que escribió un equipo en tantos ejercicios. Los puestos no bajan más (interno/carreras/bajar.go, `escritos`): uno mayor los dejaría sin poder pagar."""
    return (1 << 19) + cuantos * a["respuestas"] * (8 * a["max_fichas"] + 64)


def leer_respuestas(cab: dict, a: dict) -> None:
    """La forma de lo que escribió un equipo, entera: ni falta nada ni sobra. Es la misma mirada cuando una mesa lo admite y cuando un puesto va a pagarlo (registros.py); si no, lo que pasara la
    una y no la otra dejaría sin cobrar a todos. `z`: la ficha con la que terminó; `o`: las que habría elegido, cuando se aprende de esas."""
    hs, gs, por, tope = cab["huecos"], cab["respuestas"], a["respuestas"], a["max_fichas"]
    puede = {"e", "r", "n"} | ({"o"} if a.get("objetivo") != "escrita" else set())
    pide(type(hs) is type(gs) is list and 0 < len(hs) == len(gs) <= DE_UNA_VEZ and entero(cab["paso"], 0, FICHA), "no trae las respuestas de cada ejercicio, o son demasiados")
    for h, g in zip(hs, gs):
        pide(type(h) is type(g) is dict and h.keys() == {"i", "j"} and entero(h["i"]) and entero(h["j"], 0, 65535), "un hueco no se entiende")
        pide({"e", "r", "n"} <= g.keys() <= puede and type(g["e"]) is str and type(o := g.get("o", {})) is dict, "un ejercicio no se entiende")
        ys, ns = g["r"], g["n"]
        pide(type(ys) is type(ns) is list and len(ys) == len(ns) == por and all(entero(n, 0, 1) for n in ns), "las respuestas de un ejercicio no se entienden")
        pide(all(type(y) is dict and {"f", "x"} <= y.keys() <= {"f", "x", "z"} and y["x"] in FINALES and son_fichas(y["f"], tope) and son_fichas([y.get("z", 0)], 1) for y in ys),
             "una respuesta no se entiende, o es demasiado larga")
        pide(all(k in map(str, range(por)) and son_fichas(v, tope + 1) for k, v in o.items()), "las fichas que habría elegido no se entienden")


def fichas_que_ensenan(cab: dict) -> int:
    """Lo que se pagará por un aporte si vale, contado de sus respuestas justo como lo cuentan los premios (premios/reparto.py, `ejercicios`): quien va a pagar lo cuenta otra vez, y si no sale lo mismo no
    lo paga. De esto depende que le toque un repaso seguro, así que tampoco vale lo que declare quien lo hizo."""
    bien = lambda g: sum(n == 1 and y["x"] == "eog" and len(y["f"]) > 0 for n, y in zip(g["n"], g["r"]))
    return sum(len(y["f"]) for g in cab["respuestas"] if 0 < bien(g) < len(g["r"]) for y in g["r"])


def leer_voto(s: dict) -> tuple[str, dict]:
    """(quién, qué) de un voto, con su firma y su forma comprobadas."""
    pide(type(s) is dict and type(s.get("c")) is str and len(s["c"]) <= MAYOR_VOTO, "voto mal hecho, o demasiado grande")  # va entero en el apunte del relevo
    _, q, v = cu.abrir(s, "enjambre/voto")
    try:
        pide(SHA.fullmatch(v["carrera"]) and SHA.fullmatch(v["anterior"]) and cu.DIRECCION.fullmatch(v["mesa"]) and entero(v["mandato"]) and entero(v["ms"])
             and type(v.get("motivo", "")) is str and type(v.get("vales", [])) is list, "voto mal hecho")
    except (KeyError, TypeError) as e:
        raise Falsa(f"voto mal hecho: {type(e).__name__}") from None
    return q, v


DE_QUEJA = ("acuse", "dos", "apunte", "niega")  # en qué se basa: el recibo de algo que no apuntó; dos apuntes para el mismo sitio; un paso que no cuadra; un aporte o un repaso que no admite


def leer_queja(s: dict) -> tuple[str, str, dict]:
    """(identificador, quién, qué) de una queja, con su firma y su forma comprobadas. Si lleva una prueba, la firmó la mesa de la que se queja; si prueba algo o no, `probada`."""
    i, q, c = cu.abrir(s, "enjambre/queja")
    try:
        pide(SHA.fullmatch(c["carrera"]) and cu.DIRECCION.fullmatch(c["contra"]) and entero(c["mandato"]) and type(c["motivo"]) is str and len(c["motivo"]) <= 300, "queja mal hecha")
        en = [k for k in DE_QUEJA if k in c]
        pide(len(en) == 1, "queja mal hecha: no dice en qué se basa")
        x = c[en[0]]
        if en == ["acuse"]:
            pide(cu.abrir(x, "enjambre/acuse")[1] == c["contra"], "ese recibo no es de la mesa de la que se queja")
        elif en == ["dos"]:
            pide(type(x) is list and len(x) == 2 and all(leer_apunte(y).quien == c["contra"] for y in x), "esos apuntes no son de la mesa de la que se queja")
        else:
            pide(SHA.fullmatch(x), "queja mal hecha")
    except (KeyError, TypeError) as e:
        raise Falsa(f"queja mal hecha: {type(e).__name__}") from None
    return i, q, c


class Cadena:
    def __init__(self, conf: dict):
        self.conf, self.a, self.r, self.carrera, self.azar = conf, conf["ajustes"], AJUSTES | conf["relevo"], conf["id"], Azar(conf["relevo"]["azar"])
        self.es: list[Apunte] = []
        self.mandato, self.manda, self.mandaron = 0, self.r["primera"], {0: self.r["primera"]}
        self.paso, self.base, self.ms, self.usados, self.fin, self.huella = 0, 0, self.r["desde"], 0.0, False, ""
        self.cuentas: dict[str, dict] = {}
        self.ids: dict[str, int] = {}  # cada aporte cuenta una sola vez: en qué paso se apuntó
        self.nombres, self.repasados = set(), set()  # ficheros de aportes; repasos que ya constan
        self.gastados: set[tuple] = set()  # (mandato del reparto, paso, hueco)
        self.hechos = 0  # ejercicios que han llegado hechos
        self.esperan: dict[str, dict] = {}  # lo de los recién llegados, hasta que otro rehaga lo primero que hicieron
        self.sin_sortear: list[list] = []  # [ronda, aporte, raro]: lo que se sabrá si toca repasar cuando salga esa ronda; o [ronda, {"desempate": aporte}, …]: quién desempata
        self.juicios: dict[str, dict] = {}  # los repasos que tocan y no están resueltos
        self.abren = {0: conf["id"]}  # con qué apunte se abrió cada paso
        self.bases, self.relevada = {0: 0}, {}  # por qué ejercicio empezaba cada paso; hasta qué paso repartió cada mandato que ya no manda
        self.sitios = {conf["id"]: 0}  # cuántos apuntes hay hasta cada uno, contándolo
        self.relevos = 0  # hasta el último relevo
        self.sorteado = -RESPIRO - 1  # el último paso que trajo el azar de algún sorteo
        self.huellas: dict[int, str] = {}  # la del añadido con el que empieza cada paso; la del primero sale del sorteo de la carrera
        pide(not self.tasada or entero(self.r["sin_repasar"], 1, 999), "no se entiende cuánto puede quedar sin repasar")

    @property
    def tasada(self) -> bool:
        """¿Dice cada apunte cuántas fichas enseñan de cada aporte, y se repasa seguro lo que pasaría de lo que se paga sin repasar?"""
        return "sin_repasar" in self.conf["relevo"]

    @property
    def ultimo(self) -> str:
        return self.es[-1].id if self.es else self.carrera

    def copia(self) -> Cadena:
        c = copy.copy(self)
        for n in ("es", "mandaron", "ids", "nombres", "repasados", "gastados", "esperan", "sin_sortear", "bases", "abren", "relevada", "huellas", "sitios"):
            setattr(c, n, copy.copy(getattr(self, n)))
        c.cuentas = {k: q | {"hizo": list(q["hizo"])} for k, q in self.cuentas.items()}
        c.juicios = {k: j | {"votos": dict(j["votos"])} for k, j in self.juicios.items()}
        return c

    def hasta(self, n: int) -> Cadena:
        """La cadena como estaba con sus n primeros apuntes."""
        c = Cadena(self.conf)
        for e in self.es[:n]:
            c.sumar(e)
        return c

    def al_dia(self) -> tuple[Cadena, list]:
        """La cadena con los sorteos de repasos que ya han salido aunque no estén en ningún apunte, y sus azares. Cada equipo mira aquí lo que le ha tocado."""
        azar = []
        for ronda in dict.fromkeys(x[0] for x in self.sin_sortear):
            if (v := self.azar.valor(ronda)) is None:
                break
            azar.append([ronda, v])
        d = self.copia()
        d.sortear(azar)
        return d, azar

    @property
    def atada(self) -> bool:
        """¿Lleva cada aporte y cada repaso, en lo que se firma, el apunte que abrió su paso? Las carreras de antes de esta regla, que son las que no traen `final`, no."""
        return "final" in self.conf["relevo"]

    def lo_firmado(self, ident: str, paso: int, que="aporte") -> str:
        """Lo que firma un equipo de un aporte, o de un repaso que hace cuando la carrera va por ese paso. Lleva el apunte que abrió el paso: así nadie lo puede copiar en otra rama, que ahí no está."""
        if not self.atada:
            return f"rv1/enjambre/{que}\n{ident}"
        pide(entero(paso) and paso in self.abren, "es de un paso que no está en esta cadena")
        return f"rv1/enjambre/{que}\n{ident}\n{self.abren[paso]}"

    def firmado(self, x: dict) -> bool:
        """¿Firmó quien dice, y para esta cadena, ese aporte o ese repaso de un apunte?"""
        que, quien = ("aporte", "cuenta") if "cuenta" in x else ("repaso", "por")
        try:
            return cu.quien(self.lo_firmado(x["id"], x.get("paso", -1), que), x["f"]) == x[quien]
        except Falsa:
            return False

    # --- Quién es quién ---

    def _cuenta(self, q: str) -> dict:
        """`buenos`: aportes suyos que otro ha rehecho y estaban bien; `bien`: los ejercicios que enseñaban algo en ellos, y `visto`, sus fichas. `sin`: las de los que se han librado de repaso, o cuántos
        van seguidos en las carreras sin `sin_repasar`. `debe`: un repaso suyo que nadie llegó a hacer."""
        return self.cuentas.setdefault(q, {"buenos": 0, "bien": 0, "visto": 0, "debe": False, "fuera": "", "hizo": [], "ultimo": self.paso, "sin": 0, "repasos": 0, "aportes": 0, "huecos": 0, "mayor": 0})

    def fuera(self, q: str) -> str:
        return self.cuentas.get(q, {}).get("fuera", "")

    def veteranas(self) -> set[str]:
        """Las que tienen algún aporte rehecho por otro equipo y bueno."""
        return {c for c, q in self.cuentas.items() if q["buenos"] and not q["fuera"]}

    def presentes(self) -> set[str]:
        """Las que han aportado hace poco."""
        return {c for c, q in self.cuentas.items() if not q["fuera"] and q["ultimo"] >= self.paso - self.a["atraso"] - 2}

    def a_prueba(self, q: str) -> bool:
        """Una cuenta sin historia, o con un repaso que se quedó sin hacer, mientras haya otras dos con historia para comprobar lo suyo. Al empezar nadie la tiene, y tras un apagón pueden
        haberse ido: entonces valen todas."""
        x = self.cuentas.get(q, {})
        return bool(self.repasa) and (not x.get("buenos") or x["debe"]) and len((self.veteranas() & self.presentes()) - {q}) >= 2

    @property
    def repasa(self) -> float:
        return 1 / self.a["repasar_cada"] if self.a.get("repasar_cada") else self.a["repasar"]

    def comprobados(self) -> dict[str, int]:
        """Los ejercicios de cada cuenta en los últimos pasos que enseñan algo, y como mucho lo que otros le han rehecho y estaba bien, más tantas veces eso como se pagan sin repasar. Es la regla de
        los premios: ni los huecos que uno dice, ni lo que nadie ha comprobado, dan el mando."""
        veces = 1 + (self.r["sin_repasar"] if self.tasada else SEGUIDOS)
        v = {c: min(sum(n for _, n in q["hizo"]), veces * q["bien"]) for c, q in self.cuentas.items() if not q["fuera"]}
        return {c: n for c, n in v.items() if n}

    def pesos(self) -> dict[str, int]:
        """Lo que pesa cada cuenta en los sorteos y al guardar anuncios. Muy al principio no tiene nadie nada comprobado: cuenta lo hecho, pero poco. Para votar no basta (`comprobados`)."""
        hizo = {c: sum(n for _, n in q["hizo"]) for c, q in self.cuentas.items() if not q["fuera"]}
        return self.comprobados() or {c: min(n, self.r["de_prueba"]) for c, n in hizo.items() if n}

    # --- Los repasos: los decide el azar que sale después de cerrar el paso, no la mesa ---

    def sortear(self, valores: list) -> None:
        """Con el azar que ha salido, qué aportes hay que repasar y quién. `valores`: [[ronda, azar], …], por orden."""
        for ronda, azar in valores:
            pide(self.sin_sortear and self.sin_sortear[0][0] == ronda and len(azar) == 64, "ese azar no es el que toca")
            while self.sin_sortear and self.sin_sortear[0][0] == ronda:
                _, x, raro = self.sin_sortear.pop(0)
                if i := x.get("desempate"):
                    if j := self.juicios.get(i):
                        j |= {"n": self.paso, "orden": self._quienes(azar, f"{i} {len(j['votos'])}", {j["cuenta"], *j["votos"]})}
                    continue
                q = self.cuentas[x["cuenta"]]
                if q["fuera"] or x["id"] in self.juicios:
                    continue
                primero = (not q["buenos"] or q["debe"]) and not any(j["cuenta"] == x["cuenta"] for j in self.juicios.values())
                n = x.get("fichas", 0) if x.get("peso", 1) and x.get("factor", 1) else 0  # lo que no pesa nada no se paga
                lleno = q["sin"] + n > self.r["sin_repasar"] * q["visto"] if self.tasada else q["sin"] >= SEGUIDOS
                toca = raro or primero or lleno or int(suerte(azar, "repaso", x["id"])[:13], 16) < self.repasa * 16**13
                if self.tasada:
                    q["sin"] += 0 if toca else n
                else:
                    q["sin"] = 0 if toca else q["sin"] + 1
                if toca:
                    self.juicios[x["id"]] = {"cuenta": x["cuenta"], "nombre": x["nombre"], "paso": x["paso"], "utiles": x["utiles"], "fichas": n, "n": self.paso, "votos": {},
                                             "orden": self._quienes(azar, x["id"], {x["cuenta"]})}

    def _quienes(self, azar: str, que: str, menos: set) -> list[str]:
        """Quién puede repasar algo, por orden de sorteo. Cada cual tiene tantas papeletas como trabajo suyo hay: repartirse en diez cuentas no da más suerte. Si hay dos con historia,
        solo las que la tienen: unas recién llegadas no se avalan entre sí. Todo con enteros, para que salga igual en cualquier ordenador."""
        hay = self.presentes() - menos
        if len(v := hay & self.veteranas()) >= (2 if len(menos) < 2 else 1):
            hay = v
        p, r = {c: n for c, n in self.pesos().items() if c in hay}, []
        bolsa = {c: max(1, p.get(c, 0)) for c in sorted(hay)}
        while bolsa and len(r) < 12:
            n = int(suerte(azar, "quién", que, str(len(r))), 16) % sum(bolsa.values())
            for c, x in bolsa.items():
                if (n := n - x) < 0:
                    break
            r.append(c)
            del bolsa[c]
        return r

    def puede_repasar(self, ident: str, quien: str) -> bool:
        """El primero del sorteo; si se le pasa el turno, también el segundo, y así. Agotada la lista, cualquiera."""
        j = self.juicios.get(ident)
        if not j or j["orden"] is None or quien == j["cuenta"] or quien in j["votos"] or self.fuera(quien):
            return False
        pasados = (self.paso - j["n"]) // self.r["turno_repaso"]
        return quien in j["orden"][:pasados + 1] or pasados >= len(j["orden"]) and not self.a_prueba(quien)

    def votar_repaso(self, r: dict, ronda: int | None = None) -> list[str]:
        """Apunta lo que dice un repaso. Si no cuadra hace falta otro, y quién lo hace sale de otro sorteo, el de `ronda`, que aún no se conoce: no lo escoge nadie, ni vale que se ofrezca un amigo.
        Queda fuera quien tenga a dos en contra, nunca a uno solo. Devuelve quién."""
        pide(self.puede_repasar(r["de"], r["por"]), "ese repaso no le tocaba a quien lo firma")
        pide(not self.atada or entero(r.get("paso"), max(0, self.paso - self.a["atraso"] - self.r["repaso_plazo"]), self.paso), "ese repaso no dice en qué paso se hizo, o es de hace mucho")
        j = self.juicios[r["de"]]
        j["votos"][r["por"]] = bool(r["bien"])
        self._cuenta(r["por"])["repasos"] += 1
        si, no = ([q for q, v in j["votos"].items() if v is w] for w in (True, False))
        if no and len(si) < 2 and len(no) < 2:
            j["orden"] = None
            if ronda is not None:
                self.sin_sortear.append([ronda, {"desempate": r["de"]}, False])
            return []
        del self.juicios[r["de"]]
        if len(no) < 2:
            q = self.cuentas[j["cuenta"]]
            q["buenos"], q["bien"], q["visto"], q["debe"] = q["buenos"] + 1, q["bien"] + j["utiles"], q["visto"] + j["fichas"], False
        echados = [j["cuenta"], *si] if len(no) == 2 else no
        for q in echados:
            self.cuentas[q]["fuera"] = f"un repaso no cuadra ({j['nombre']})"
        if echados:
            self.juicios = {k: x for k, x in self.juicios.items() if x["cuenta"] not in echados}
            self.esperan = {k: x for k, x in self.esperan.items() if x["cuenta"] not in echados}
        return echados

    # --- Añadir ---

    def comprobar(self, e: Apunte, ahora: float | None = None) -> None:
        """Que ese apunte puede ir detrás de lo que hay. Lanza Falsa si no."""
        c, ahora = e.c, ahora or time.time()
        try:
            pide(c["v"] == 1 and c["carrera"] == self.carrera, "es de otra carrera")
            pide(c["anterior"] == self.ultimo and c["paso"] == self.paso, "no sigue a lo último")
            pide(not self.fin, "la carrera ya había acabado")
            pide(self.ms <= c["ms"], "es de antes que el anterior")
            if c["ms"] > 1000 * (ahora + cu.HOLGURA):
                raise Hora("es de dentro de un rato: ¿va bien la hora de este ordenador?")
            self._relevo(e, ahora) if e.tipo == "relevo" else self._paso(e)
        except (KeyError, TypeError, AttributeError, IndexError) as x:
            raise Falsa(f"apunte mal hecho: {type(x).__name__} {x}") from None

    def huecos_de(self, x: dict) -> set[tuple]:
        """Los que gasta un aporte. Los que se coge uno solo son suyos: que dos coincidan no le quita nada a nadie."""
        return {(x["mv"] if x["mv"] >= 0 else x["cuenta"], x["paso"], j) for j in x["js"]}

    def _paso(self, e: Apunte) -> None:
        c, d, a = e.c, self.copia(), self.a
        pide(c["mandato"] == self.mandato and e.quien == self.manda, "no lo firma la mesa que manda")
        pide(c["ronda"] == self.azar.tras(c["ms"] + int(1000 * self.r["margen"])), "el sorteo de los repasos no es con el azar que toca")
        d.sortear(c["azar"])
        fuera = [q for r in c["repasos"] for q in d.votar_repaso(r, c["ronda"])]
        pide(fuera == c["fuera"], "no echa a quien toca")
        pide(c["base"] == self.base and c["repartidos"] <= a["huecos"], "no reparte los ejercicios que tocan")
        pide(c["segundos"] >= 0 and abs(c["usados"] - self.usados - c["segundos"]) < 0.01, "el reloj no cuadra")
        pide(not self.ms or c["segundos"] <= (c["ms"] - self.ms) / 1000 + 2, "dice que ha pasado más tiempo del que ha pasado")
        nuevas, vistos, hechos, de_ahora = set(), set(), 0, 0
        for x, dentro in [(x, True) for x in c["aportes"]] + [(x, False) for x in c["espera"]]:
            q = x["cuenta"]
            pide(x["id"] not in vistos and not d.fuera(q), "hay un aporte repetido o de alguien que está fuera")
            vistos.add(x["id"])
            pide(("fichas" in x) == self.tasada, "no dice cuántas fichas enseñan de un aporte, o lo dice y no toca")
            if ya := self.esperan.get(x["id"]):
                pide(dentro and not d.a_prueba(q) and ya == {k: v for k, v in x.items() if k not in ("peso", "factor")}, "deja entrar a quien sigue a prueba")
                continue
            pide(not self.solo_repasos or "final" not in self.conf["relevo"], "en los últimos pasos solo se repasa: no entra ningún aporte nuevo")
            pide(x["id"] not in self.ids, "un aporte ya había contado")
            pide(dentro != d.a_prueba(q), "no trata como toca a quien no tiene historia")
            pide(self.paso - a["atraso"] <= x["paso"] <= self.paso, "un aporte es demasiado viejo")
            if x["mv"] < 0:
                pide(d.cuentas.get(q, {}).get("buenos") and set(x["js"]) <= set(propios(self.carrera, q, x["paso"])), "un aporte es de unos huecos que no eran suyos")
            else:
                pide(x["mv"] in self.mandaron and x["paso"] <= self.relevada.get(x["mv"], x["paso"]), "un aporte es de un reparto que no existe")
                hay = c["repartidos"] if x["paso"] == self.paso else self.bases[x["paso"] + 1] - self.bases[x["paso"]]
                pide(max(x["js"]) < hay, "un aporte es de más ejercicios de los que se repartieron en su paso")
                de_ahora += len(x["js"]) if x["paso"] == self.paso else 0
            pide(x["ms"] <= c["ms"], "un aporte está firmado después que el apunte que lo lleva: el azar de su repaso podía conocerse ya")
            llega = int(NOMBRE.fullmatch(x["nombre"])[3])
            pide(x["nombre"] == nombre_de(self.paso, q, llega, x["id"]) and x["nombre"] not in d.nombres and self.ms <= llega <= c["ms"], "el nombre de un aporte no es el que le toca")
            d.nombres.add(x["nombre"])
            hs = self.huecos_de(x)
            pide(len(hs) == len(x["js"]) and not hs & d.gastados, "hay huecos que cuentan dos veces")
            d.gastados |= hs
            nuevas |= {q} - set(self.cuentas)
            hechos += len(x["js"])
        pide(len(nuevas) <= self.tope_nuevas(), "deja entrar a demasiadas cuentas nuevas a la vez")
        # Repartir no acaba nada, que decirlo es gratis: para cerrar antes de hora tienen que estar hechos, y para que se acabe la carrera por falta de ejercicios, la mitad.
        reloj, pasos = a["minutos"] and c["usados"] >= 60 * a["minutos"] or self.r["hasta"] and c["ms"] >= self.r["hasta"], a["pasos_max"] and self.paso + 1 >= a["pasos_max"]
        agotados = a["repetir"] != "si" and self.base + c["repartidos"] >= self.conf["ejercicios"] and self.bastantes(hechos)
        pide(bool(reloj or pasos) <= c["fin"] <= bool(reloj or pasos or agotados), "acaba la carrera cuando no toca")
        pide(a["segundos"] and c["segundos"] >= a["segundos"] - 0.01 or c["fin"] or de_ahora >= a["huecos"], "cierra el paso antes de tiempo")  # con prisas, lo de los demás llegaría tarde

    def bastantes(self, mas=0) -> bool:
        """¿Se han hecho de verdad al menos la mitad de los ejercicios? Si no, aunque se hayan repartido todos, se da otra vuelta."""
        return 2 * (self.hechos + mas) >= self.conf["ejercicios"]

    def quedan(self, hora: float) -> float | None:
        """Segundos que le quedan a la carrera a esa hora, si tiene hora de acabar: por su reloj o por la de fuera, lo que llegue antes."""
        q = [60 * self.a["minutos"] - self.usados - (max(0.0, hora - self.ms / 1000) if self.es else 0.0)] if self.a["minutos"] else []
        return min(q + ([self.r["hasta"] / 1000 - hora] if self.r["hasta"] else []), default=None)

    @property
    def con_final(self) -> bool:
        """¿Tiene hora de acabar, y dura bastante como para dejar los últimos pasos solo para repasar?"""
        hasta = self.r["hasta"]
        dura = min(60 * self.a["minutos"] or math.inf, (hasta - self.r["desde"]) / 1000 if hasta else math.inf)
        return 0 < 5 * self.r["final"] * self.a["segundos"] <= dura < math.inf

    @property
    def solo_repasos(self) -> bool:
        """¿Es el paso que toca uno de los del final, en los que no entra ningún aporte nuevo? Lo es si, al empezar, no quedaba tiempo para él y para otros tres: uno en el que salga el sorteo de lo
        que entrara y dos para que quien lo repase diga que no cuadra y otro lo confirme. Sin ellos, inventar no tendría riesgo. Sale de los apuntes, así que es lo mismo para todos."""
        return bool(self.es) and self.con_final and self.quedan(self.ms / 1000) < (self.r["final"] + 1) * self.a["segundos"]

    def para_trabajar(self, hora: float) -> float | None:
        """Segundos en los que todavía vale entregar trabajo: hasta que se cierre el último paso que lo admite. Es lo que mira cada equipo para no empezar lo que no llegaría a tiempo."""
        q, n, s = self.quedan(hora), self.r["final"], self.a["segundos"]
        if q is None or not self.con_final:
            return q and max(0.0, q)
        if self.solo_repasos:
            return 0.0
        cierra = max(0.0, s - max(0.0, hora - self.ms / 1000)) if self.es else s
        if not cierra:  # hace rato que podía cerrarse: lo hará con lo primero que llegue
            return max(0.0, q - n * s)
        return cierra + s * max(0, (q - cierra - n * s - 0.3) // (1.04 * s))  # los pasos se cierran siempre algo tarde

    @property
    def pendiente(self) -> bool:
        """¿Falta algo por resolver de lo que ya ha entrado? Un sorteo, un repaso, o los dos pasos que tienen que pasar después de un sorteo para que cuente lo que no le tocó a nadie. Mientras, se
        siguen cerrando pasos aunque no llegue trabajo."""
        return bool(self.esperan or self.juicios or self.sin_sortear) or self.paso - self.sorteado <= RESPIRO

    def tope_nuevas(self) -> int:
        return max(self.r["nuevas"], len(self.veteranas()) // 2)

    def recuento(self, votos: list, mesa: str, mandato: int) -> tuple[int, int]:
        """(peso de esos votos, peso de todas las cuentas) para dar el mando a una mesa sobre lo último que hay aquí."""
        p, suyos = self.comprobados(), set()
        for q, v in votos:
            pide(v["carrera"] == self.carrera and v["mandato"] == mandato and v["mesa"] == mesa and q not in suyos, "un voto es para otra cosa, o está repetido")
            pide(self.vale_voto(v), "un voto es de otra rama, o de hace mucho")
            suyos.add(q)
        return sum(p.get(q, 0) for q in suyos), sum(p.values())

    def vale_voto(self, v: dict) -> bool:
        """El que vota dice cuál es el último apunte que conoce: tiene que estar aquí, y ser reciente. Un voto guardado no sirve para otro día, y el que se echó contra la mesa de antes no quita a
        la que acaba de entrar."""
        n = self.sitios.get(v["anterior"], -9)
        return n >= self.relevos and len(self.es) - n <= VOTO_VALE

    def callada(self, ms: float) -> float:
        """Segundos que lleva la cadena sin un solo apunte en ese momento. Una mesa que cierra pasos no ha callado, diga lo que diga quien vota."""
        return max(0.0, (ms - self.ms) / 1000)

    def de_oidas(self, k: int, antes: int) -> int:
        """Hasta qué apunte lo sé solo de oídas, porque me llegó mucho después de su hora. Quien ha visto pasar una rama no la deja por otra de la que se separó hace mucho; pero a quien acaba de
        llegar, la primera que le enseñen no lo ata."""
        ahora = time.time()
        return max([min(antes, k), *(n for n, e in enumerate(self.es[k:], k + 1) if ahora - e.c["ms"] / 1000 > self.larga)])

    def puede_votar(self, q: str, callada: float) -> bool:
        """Quien tiene trabajo comprobado. Si no queda nadie así, pasado el doble de la espera larga, quien haya hecho algo. Antes de que haya nada comprobado no vota nadie: son dos o tres pasos,
        se abre otra carrera; y ahí cualquiera se inventa las cuentas que hagan falta."""
        p = self.comprobados()
        return q in p or bool(p) and callada >= 2 * self.larga and q in self.cuentas and not self.fuera(q)

    @property
    def larga(self) -> float:
        """Segundos sin un apunte que hacen falta para que valga un relevo con menos de la mitad del trabajo."""
        return max(self.r["espera_larga"], 3 * self.a["segundos"])

    def basta(self, votos: list, mesa: str, mandato: int, ms: int) -> str:
        """¿Vale ese relevo? «muchos», con más de la mitad del trabajo comprobado. «pocos», con menos, si la cadena llevaba toda la espera larga sin un apunte cuando votaron: con el apagón se ha
        ido el resto. El silencio sale de las horas firmadas, no de lo que diga nadie; y quien siga oyendo a la que manda no tiene por qué creérselo (relevo.py y equipo_cuenta.py). En los primeros
        pasos de una carrera todos son «pocos»: ahí la mitad del trabajo la junta cualquiera con unas cuentas."""
        peso, todo = self.recuento(votos, mesa, mandato)
        if 2 * peso > todo and self.paso >= self.r.get("joven", JOVEN):
            return "muchos"
        callada, larga = min([self.callada(ms), *(self.callada(v["ms"]) for _, v in votos)]) if votos else 0.0, self.larga
        return "pocos" if callada >= larga and (peso or callada >= 2 * larga and any(self.puede_votar(q, callada) for q, _ in votos)) else ""

    def _relevo(self, e: Apunte, ahora: float) -> None:
        c = e.c
        pide(c["mandato"] > self.mandato and cu.DIRECCION.fullmatch(e.quien), "ese mandato ya ha pasado")
        pide(not self.r["hasta"] or c["ms"] < self.r["hasta"], "la carrera ya tenía que haber acabado: no hay mando que tomar")
        pide(all(v["ms"] <= c["ms"] for _, v in e.votos), "un voto está firmado después que el relevo que lo lleva")
        pide(vale := self.basta(e.votos, e.quien, c["mandato"], c["ms"]), "le faltan votos")
        e.pocos = vale == "pocos"
        if e.pocos:
            peso, todo = self.recuento(e.votos, e.quien, c["mandato"])
            e.pronto = 2 * peso > todo
            if c["ms"] > 1000 * (ahora + RELOJ):
                raise Hora("dice que ha pasado un rato que aún no ha pasado")

    def sumar(self, e: Apunte) -> None:
        """Añade un apunte ya comprobado."""
        c = e.c
        self.es.append(e)
        self.ms, self.sitios[e.id] = c["ms"], len(self.es)
        if e.tipo == "relevo":
            self.relevada[self.mandato], self.relevos = self.paso, len(self.es)
            self.mandato, self.manda = c["mandato"], e.quien
            self.mandaron[self.mandato] = e.quien
            return
        self.sorteado = self.paso if c["azar"] else self.sorteado
        self.sortear(c["azar"])
        for r in c["repasos"]:
            self.votar_repaso(r, c["ronda"])
            self.repasados.add(r["id"])
        for x in c["aportes"]:
            raro = x["factor"] < x["peso"] or not x["peso"]
            if not self.esperan.pop(x["id"], None):
                self._apuntar(x, c["ronda"], raro)
            elif raro:  # sus fichas ya contaron, para un lado o para el otro, cuando llegó
                self.sin_sortear.append([c["ronda"], x | {"fichas": 0}, True])
            if x["peso"] and x["utiles"]:
                self.cuentas[x["cuenta"]]["hizo"].append([self.paso, x["utiles"]])
        for x in c["espera"]:
            self._apuntar(x, c["ronda"], False)
            if x["utiles"]:  # lo que no enseña nada no tiene qué esperar
                self.esperan[x["id"]] = x
        self.paso, self.base, self.usados, self.fin, self.huella = self.paso + 1, self.base + c["repartidos"], c["usados"], c["fin"], c["huella"]
        self.bases[self.paso], self.huellas[self.paso], self.abren[self.paso] = self.base, self.huella, e.id
        viejo = self.paso - self.a["atraso"]
        self.gastados = {h for h in self.gastados if h[1] >= viejo}
        for k, j in list(self.juicios.items()):
            if j["paso"] < viejo - self.r["repaso_plazo"]:  # le tocaba un repaso y nadie lo ha hecho a tiempo: hasta que otro rehaga algo suyo, vuelve a estar a prueba
                self.cuentas[j["cuenta"]]["debe"] = True
                del self.juicios[k]
        self.esperan = {k: x for k, x in self.esperan.items() if x["paso"] >= self.paso - self.vida_espera}
        for q in self.cuentas.values():
            q["hizo"] = [h for h in q["hizo"] if h[0] >= self.paso - self.r["ventana"]]

    @property
    def vida_espera(self) -> int:
        """Pasos que aguanta lo de un recién llegado: que lo suyo entre tarde es por el repaso, no por él."""
        return self.a["atraso"] + self.r["repaso_plazo"]

    def _apuntar(self, x: dict, ronda: int, raro: bool) -> None:
        q = self._cuenta(x["cuenta"])
        q["aportes"], q["huecos"], q["ultimo"] = q["aportes"] + 1, q["huecos"] + len(x["js"]), self.paso
        self.ids[x["id"]] = self.paso
        self.nombres.add(x["nombre"])
        self.hechos += len(x["js"])
        self.gastados |= self.huecos_de(x)
        if x["utiles"]:  # de lo que no enseña nada no hay nada que comprobar: ni da historia, ni pesa
            q["mayor"] = max(q["mayor"], len(x["js"]))
            if self.repasa:
                self.sin_sortear.append([ronda, x, raro])


# --- Lo que queda de un apunte en los registros de siempre ---


def linea_historia(c: dict) -> dict:
    """Con qué aportes se dio un paso, y con cuánto peso."""
    orden = sorted((x for x in c["aportes"] if x["peso"]), key=lambda x: (bool(x["posiciones"]), x["nombre"] if x["posiciones"] else ""))
    return {"lr": c["lr"], "aportes": [[x["nombre"], x["peso"], x["factor"]] for x in orden]}


def lineas_repasos(antes: Cadena, c: dict) -> list[tuple[dict, list[str]]]:
    """De cada repaso de un paso, su línea y a quién echa. `antes`: la cadena sin ese apunte."""
    d, r = antes.copia(), []
    d.sortear(c["azar"])
    for x in c["repasos"]:
        j, echados = d.juicios[x["de"]], d.votar_repaso(x, c["ronda"])
        r.append(({"id": j["nombre"], "de": j["cuenta"], "por": x["por"], "fuera": echados[0] if echados else ""} | {k: x[k] for k in ("bien", "coseno", "razon", "cambiadas", "notas_iguales")}, echados))
    return r


# --- Dos ramas ---


def comun(a: Cadena, b: Cadena) -> int:
    """Cuántos apuntes tienen en común, desde el principio."""
    n = 0
    for x, y in zip(a.es, b.es):
        if x.id != y.id:
            break
        n += 1
    return n


def _entradas(es: list[Apunte]) -> dict[str, dict]:
    return {x["id"]: x for e in es if e.tipo == "paso" for x in e.c["aportes"] + e.c["espera"] + e.c["repasos"]}


def _actos(cad: Cadena, otra: Cadena, k: int, de: dict, ahora: int) -> dict[str, int]:
    """El último momento en el que cada una de esas cuentas firmó algo en una rama: un aporte, un repaso o un voto. La hora la pone cada cual, pero no puede ser posterior a la del apunte que lo
    lleva (comprobar) ni a `ahora`: un año inventado no cuenta más que el rato que ha pasado. Se mira su firma. Lo que también está bien firmado en la otra rama no dice nada: hasta que cada una abre
    su paso siguiente, copiarlo es gratis."""
    r: dict[str, int] = {}
    ajenos = _entradas(otra.es[k:])
    # Un repaso no lleva hora. Su firma prueba que quien lo hizo ya había visto abrirse ese paso, y nada más: si contara la del apunte que lo trae, una mesa a la que acaban de quitar el mando iría
    # metiendo los que le dieron antes, y parecería que quienes votaron siguen con ella.
    abierto = lambda paso: cad.es[n - 1].c["ms"] if (n := cad.sitios.get(cad.abren.get(paso), 0)) else cad.r["desde"]
    for e in reversed(cad.es[k:]):
        suyo = [(q, v["ms"], None) for q, v in e.votos] if e.tipo == "relevo" else [(x["cuenta"], x["ms"], x) for x in e.c["aportes"] + e.c["espera"]] + [(x["por"], abierto(x["paso"]) if cad.atada else e.c["ms"], x) for x in e.c["repasos"]]
        for q, ms, x in suyo:
            if q in de and (ms := min(ms, e.c["ms"], ahora)) > r.get(q, 0) and (not x or cad.firmado(x) and not (x["id"] in ajenos and otra.firmado(ajenos[x["id"]]))):
                r[q] = ms
    return r


def apoyos(a: Cadena, b: Cadena, ahora: float | None = None) -> tuple[int, tuple, tuple]:
    """(apuntes en común, apoyo de cada rama). Primero, si más de la mitad del trabajo que había al separarse votó un relevo en ella, sin contar a quien después haya seguido en la otra.
    Después, lo que pesaba entonces cada cuenta por el tiempo que ha seguido firmando; cada una cuenta solo en la rama donde firmó lo último. Así no se puede inventar: quien se haga una
    rama a solas con cien cuentas nuevas no suma nada, porque antes de separarse nadie les había comprobado nada, y el tiempo no se fabrica."""
    # El tiempo se para cuando la carrera acaba, o tenía que haber acabado: los honrados ya no firman nada, y a quien se guardara un voto para después le saldrían todos los días que quisiera.
    k, ms = comun(a, b), min([int(1000 * (ahora or time.time())), *([a.r["hasta"]] if a.r["hasta"] else []), *(c.ms for c in (a, b) if c.fin)])
    tronco, ea, eb = a.hasta(k), a.es[k:], b.es[k:]
    p, r = tronco.comprobados(), []
    xs, ys = _actos(a, b, k, p, ms), _actos(b, a, k, p, ms)
    for es, suyos, otros in ((ea, xs, ys), (eb, ys, xs)):
        fuerte = any(2 * sum(p.get(q, 0) for q, _ in e.votos if suyos.get(q, 0) >= otros.get(q, 0)) > sum(p.values()) for e in es if e.tipo == "relevo")
        r.append((fuerte, sum(n * max(0, suyos[q] - tronco.ms) for q, n in p.items() if suyos.get(q, 0) > otros.get(q, 0))))
    return k, *r


def se_cae(rama: Cadena, otra: Cadena) -> bool:
    """¿Le quita esa rama el mando, con un relevo de pocos, a una mesa que según la otra seguía ahí? Ese relevo alega que calló desde que se separan. No es verdad si en la otra cerró un paso pasada
    la mitad de la espera larga: uno justo antes de apagarse, que no llegó a ver nadie, no lo desmiente. Ni si acabó la carrera, que entonces ya no tenía nada que decir. Sin esto, quien pasó por
    aquí el primer día podría volver cuando quisiera a aquel momento y quedarse con todo; y al acabar, cambiar el final. En los últimos pasos, que son solo para repasar, tampoco se lo quita la
    mayoría a quien acabó la carrera: casi nadie firma ya nada, y no se vería que quienes votaron en un silencio corto siguieron después con ella."""
    k = comun(rama, otra)
    r = next((e for e in rama.es[k:] if e.tipo == "relevo"), None)
    desde = rama.es[k - 1].c["ms"] if k else rama.r["desde"]
    suyos = itertools.takewhile(lambda e: e.tipo == "paso", otra.es[k:])  # los que cerró, en la otra, la que mandaba al separarse
    return bool(r) and any(e.c["fin"] and (r.pocos or rama.hasta(k).solo_repasos) or r.pocos and e.c["ms"] > desde + 500 * rama.larga for e in suyos)


def mejor(a: Cadena, b: Cadena) -> bool:
    """¿Hay que dejar la rama a por la b? Las dos, comprobadas. Con el mismo par sale lo mismo en cualquier sitio, y una de las dos es la buena siempre: si en un empate cada cual siguiera donde
    estaba, bastaría con enseñarle un final distinto a cada puesto para que no volvieran a coincidir. Decide lo que había antes de separarse. Nada de lo que cuente una rama de sí misma después
    (su número de mandato, sus pasos, su trabajo), que lo escribe quien quiere. Un empate de verdad es que nadie de los de antes ha seguido en ninguna: ahí va el menor primer apunte."""
    k = comun(a, b)
    if k in (len(a.es), len(b.es)):  # una es la otra con más apuntes
        return len(b.es) > len(a.es)
    if (cae := se_cae(a, b)) != se_cae(b, a):
        return cae
    _, x, y = apoyos(a, b)
    return y > x or y == x and b.es[k].id < a.es[k].id


# --- Pruebas de que una mesa hace trampas, que valen aunque no se fíe uno de quien las trae ---


def esconde(cad: Cadena, acuse: dict) -> bool:
    """La mesa firmó que tenía un aporte, o un repaso, en un paso, y su apunte de ese paso no lo trae."""
    try:
        _, q, c = cu.abrir(acuse, "enjambre/acuse")
        e = next((e for e in cad.es if e.tipo == "paso" and e.c["paso"] == c["paso"]), None)
        if not e or c["carrera"] != cad.carrera or q != e.quien or e.c["mandato"] != c["mandato"]:
            return False
        if "repasa" not in c:
            return c["id"] not in cad.ids and not cad.fuera(c["cuenta"])
        if any(r["id"] == c["id"] for r in e.c["repasos"]):
            return False
        antes = cad.hasta(cad.sitios[e.id] - 1)
        antes.sortear(e.c["azar"])
        for r in e.c["repasos"]:
            antes.votar_repaso(r, e.c["ronda"])
        return antes.puede_repasar(c["repasa"], c["cuenta"])  # con los que sí apuntó, este seguía haciendo falta
    except (Falsa, KeyError, TypeError):
        return False


def doble(cad: Cadena, uno: dict, otro: dict) -> bool:
    """La mesa firmó dos apuntes distintos para el mismo sitio de la cadena."""
    try:
        a, b = leer_apunte(uno), leer_apunte(otro)
        return a.id != b.id and a.quien == b.quien and all(a.c[k] == b.c[k] for k in ("carrera", "mandato", "paso", "anterior")) and a.tipo == b.tipo == "paso" and a.c["carrera"] == cad.carrera
    except (Falsa, KeyError, TypeError):
        return False


def probada(cad: Cadena, c: dict) -> str:
    """Lo que prueba una queja por sí sola, sin fiarse de quien la trae. Vacío si nada: entonces hay que mirarlo."""
    if "acuse" in c and esconde(cad, c["acuse"]):
        return "esconde lo que recibe"
    return "firma dos apuntes para el mismo paso" if "dos" in c and doble(cad, *c["dos"]) else ""


if __name__ == "__main__":
    import sys

    from . import registros
    sys.exit(registros.main())
