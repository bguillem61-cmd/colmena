"""Familias de ejercicios. Cada función fabrica un ejercicio con su solución a partir de un azar fijo.

Aquí no hay frases escritas a mano: la instrucción se pide por su código al banco de frases y el resto son
números, letras sueltas, signos o datos de una fuente pública con su identificador. La puerta de procedencia
(`banco/puerta.py`) lo comprueba en este fichero y en cada ejercicio.

`grupo` une familias hermanas: el sorteo manda el grupo entero a entrenar o a examen, nunca partido.
"""

from __future__ import annotations

import math
import re
from collections import Counter
from dataclasses import dataclass, field
from fractions import Fraction
from functools import cache

from comun.aleatorio import Azar, semilla
from comun.ficheros import RAIZ, leer_json, leer_jsonl

from .preparar import sin_tildes

INST = RAIZ / "banco" / "instantaneas"


@dataclass(frozen=True)
class Trozo:
    """Parte de un enunciado con su origen. fuente = clave de fuentes.json; frase = código del banco de frases."""
    texto: str
    fuente: str = "programa"
    lugar: str = ""
    frase: str = ""


@dataclass
class Caso:
    partes: list
    corrector: str
    parametros: dict = field(default_factory=dict)


@dataclass(frozen=True)
class Familia:
    nombre: str
    categoria: str
    grupo: str
    frase: str  # código de la frase, o "" si el enunciado solo lleva rótulos de una fuente
    f: object

    @property
    def niveles(self) -> tuple[int, ...]:
        """Dificultades: 1 es la normal; 2 y 3 dan listas más largas o números más grandes."""
        return (1,) if self.nombre in UN_NIVEL or self.grupo in UN_NIVEL else (1, 2, 3)


FAMILIAS: dict[str, Familia] = {}
# Familias o grupos en los que no tiene sentido alargar nada.
UN_NIVEL = {"contar", "cambiar_letras", "palabras", "erratas", "numero", "conjugar", "no_personal", "redondear_uno", "hora", "unidades", "fecha",
            "boe.ficha", "orden.datos", "orden.intencion"}


class Repetir(Exception):
    """Este sorteo no da un ejercicio con una sola solución: se prueba con el siguiente."""


def familia(nombre, categoria, grupo, frase=""):
    def pon(f):
        if nombre in FAMILIAS:
            raise ValueError(nombre)
        FAMILIAS[nombre] = Familia(nombre, categoria, grupo, frase, f)
        return f
    return pon


# --- Formatos ---

def py(x) -> str:
    """Lista escrita como en las fuentes: [3, 'a', [1, 2]]."""
    if isinstance(x, (list, tuple)):
        return "[" + ", ".join(map(py, x)) + "]"
    return f"'{x}'" if isinstance(x, str) else str(x)


def lista(r, **k):
    return "lista/1", {"respuesta": r, **k}


def num(r, **k):
    return "numero/1", {"respuesta": str(r), **k}


def txt(*rs, **k):
    return "texto/1", {"respuesta": list(rs), **k}


LETRAS = "abcdefghijklmnopqrstuvwxyz"
CONS = "bcdfghjklmnpqrstvwxz"


def mixta(z: Azar, a=6, b=11) -> list[str]:
    """Lista de letras sueltas y números, con al menos dos de cada clase."""
    n = largo(z, a, b)
    while True:
        r = [str(z.entero(10, 9999)) if z.moneda() else (lambda c: c.upper() if z.moneda() else c)(z.elegir(LETRAS)) for _ in range(n)]
        if 2 <= sum(x.isdigit() for x in r) <= n - 2:
            return r


def largo(z: Azar, a: int, b: int) -> int:
    """Una longitud entre a y b que crece con el nivel (1; 1,6; 2,4 veces)."""
    f = (10, 16, 24)[z.nivel - 1]
    return z.entero(a * f // 10, b * f // 10)


def mas(z: Azar, *por_nivel):
    """Un valor distinto para cada nivel."""
    return por_nivel[z.nivel - 1]


def ents(z: Azar, n1, n2, a, b) -> list[int]:
    return [z.entero(a, b) for _ in range(largo(z, n1, n2))]


def cadena(z: Azar, n: int) -> str:
    """Letras al azar sin vocales: nunca forma una palabra."""
    return "".join((c.upper() if z.moneda(1, 3) else c) for c in (z.elegir(CONS) for _ in range(n)))


def primo(n: int) -> bool:
    return n > 1 and all(n % d for d in range(2, math.isqrt(n) + 1))


def dec(x: Fraction) -> str:
    """Decimal exacto con punto, sin ceros de más."""
    s = f"{float(x):.6f}".rstrip("0").rstrip(".")
    if Fraction(s) != x:
        raise Repetir
    return s


# --- Listas ---

def _trozo(nombre, frase, corta):
    @familia(nombre, "listas", "trozo", frase)
    def _(z):
        a = mixta(z)
        i = z.entero(2, len(a) - 2)
        return f"{i}, {py(a)}", *lista(corta(a, i))


_trozo("lista.primeros", "sni/063", lambda a, i: a[:i])
_trozo("lista.sin_primeros", "sni/064", lambda a, i: a[i:])
_trozo("lista.sin_ultimos", "sni/078", lambda a, i: a[:-i])


def _tramo(nombre, grupo, frase, f):
    @familia(nombre, "listas", grupo, frase)
    def _(z):
        a = mixta(z, 7, 13)
        i = z.entero(1, len(a) - mas(z, 3, 5, 9))
        j = z.entero(i + mas(z, 1, 4, 8), min(len(a), i + mas(z, 5, 9, 14)))
        r = f(a[i - 1:j])
        return f"{i}, {j}, {py(a)}", *(lista(r) if isinstance(r, list) else txt(r))


_tramo("lista.tramo", "trozo", "sni/091", lambda t: t)
_tramo("lista.tramo_reves", "trozo", "sni/099", lambda t: t[::-1])
_tramo("unir.tramo", "unir", "sni/100", "".join)
_tramo("unir.tramo_reves", "unir", "sni/101", lambda t: "".join(t[::-1]))
_tramo("unir.tramo_letras_reves", "unir", "sni/267", lambda t: "".join(t)[::-1])


@familia("unir.textos", "listas", "unir", "sni/079")
def _(z):
    a = [cadena(z, z.entero(1, 2)) + (str(z.entero(0, 99)) if z.moneda() else "") for _ in range(largo(z, 5, 9))]
    return py(a), *txt("".join(a))


@familia("lista.sumar_uno_a_todos", "listas", "elemento", "sni/1190")
def _(z):
    a, k = ents(z, 6, 11, -90, 90), z.entero(3, 60)
    return f"{py(a)}, {k}", *lista([x + k for x in a])


@familia("lista.invertir", "listas", "invertir", "sni/1331")
def _(z):
    a = ents(z, 9, 16, -99, 999)
    return py(a), *lista(a[::-1])


@familia("lista.cada_i", "listas", "saltos", "sni/1542")
def _(z):
    a = mixta(z, 9, 16)
    i = z.entero(2, 4)
    return f"{i}, {py(a)}", *lista(a[::i])


@familia("lista.cada_i_desde_k", "listas", "saltos", "sni/1551")
def _(z):
    a = mixta(z, 9, 16)
    k, i = z.entero(2, 4), z.entero(2, 4)
    return f"{k}, {i}, {py(a)}", *lista(a[k - 1::i])


@familia("lista.combinaciones", "listas", "combinaciones", "sni/208")
def _(z):
    a = z.muestra(LETRAS, z.entero(1, 2)) + [str(x) for x in z.distintos(largo(z, 2, 3), 1, 99)]
    a = z.mezclar(a)
    return py(a), *lista([a[:i] + a[i + 1:] for i in range(len(a))], orden=False)


@familia("lista.quitar_extremos", "listas", "extremos", "sni/1150")
def _(z):
    a = z.distintos(largo(z, 7, 11), -99, 199)
    return py(a), *lista([x for x in a if x not in (max(a), min(a))])


@familia("lista.cambiar_extremos", "listas", "extremos", "sni/1151")
def _(z):
    a = z.distintos(largo(z, 6, 10), -99, 199)
    i, j = a.index(max(a)), a.index(min(a))
    r = list(a)
    r[i], r[j] = r[j], r[i]
    return py(a), *lista(r)


# --- Listas: filtrar y calcular elemento a elemento ---

def _filtro(nombre, frase, vale, a=2, b=300):
    @familia(nombre, "listas", "filtro", frase)
    def _(z):
        l = ents(z, 8, 13, a, b)
        r = [x for x in l if vale(x)]
        if not 2 <= len(r) <= len(l) - 2:
            raise Repetir
        return py(l), *lista(r)


_filtro("filtro.sin_pares", "sni/205", lambda x: x % 2)
_filtro("filtro.sin_impares", "sni/369", lambda x: x % 2 == 0)
_filtro("filtro.sin_multiplos_de_3", "sni/370", lambda x: x % 3)
_filtro("filtro.primos", "sni/366", primo, 2, 120)
_filtro("filtro.misma_cifra", "sni/372", lambda x: str(x)[0] == str(x)[-1], 10, 999)


@familia("filtro.enteros", "listas", "filtro", "sni/367")
def _(z):
    l = [z.entero(-99, 99) if z.moneda() else f"{z.entero(-99, 99)}.{z.entero(1, 9)}" for _ in range(largo(z, 7, 11))]
    r = [x for x in l if isinstance(x, int)]
    if not 2 <= len(r) <= len(l) - 2:
        raise Repetir
    return "[" + ", ".join(map(str, l)) + "]", *lista(r)


def _cada(nombre, frase, f, a=1, b=200, vale=lambda x: True, grupo="elemento"):
    @familia(nombre, "listas", grupo, frase)
    def _(z):
        l = [x for x in ents(z, 8, 12, a, b) if vale(x)]
        if len(l) < 5:
            raise Repetir
        return py(l), *lista([f(x) for x in l])


_cada("elemento.collatz", "sni/206", lambda x: x // 2 if x % 2 == 0 else 3 * x + 1)
_cada("elemento.entre_4_o_por_4", "sni/368", lambda x: x * 4 + 2 if x % 2 else dec(Fraction(x, 4)), 1, 80)
_cada("elemento.por_2_o_por_menos_3", "sni/374", lambda x: x * 2 if x > 0 else x * -3, -99, 99, lambda x: x)
_cada("elemento.redondear_decenas", "sni/373", lambda x: (x + 5) // 10 * 10, 11, 999, lambda x: x % 10 != 5, "redondear")


@familia("elemento.potencia_de_2", "listas", "redondear", "sni/1444")
def _(z):
    l = ents(z, 6, 9, 3, 1500)
    ps = [2**i for i in range(13)]
    return py(l), *lista([min(ps, key=lambda p: (abs(p - x), -p)) for x in l])


@familia("elemento.menos_indice", "listas", "elemento", "sni/096")
def _(z):
    l = ents(z, 6, 10, -50, 99)
    return py(l), *lista([x - i for i, x in enumerate(l, 1)])


@familia("vecinos.media", "listas", "vecinos", "sni/124")
def _(z):
    l = ents(z, 5, 8, -40, 60)
    return py(l), *lista([dec(Fraction(a + b, 2)) for a, b in zip(l, l[1:])])


@familia("vecinos.diferencia", "listas", "vecinos", "sni/125")
def _(z):
    l = ents(z, 6, 10, -90, 120)
    return py(l), *lista([abs(a - b) for a, b in zip(l, l[1:])])


def _interior(nombre, frase, f, a, b):
    @familia(nombre, "listas", "interior", frase)
    def _(z):
        l = [ents(z, 2, 5, a, b) for _ in range(largo(z, 3, 5))]
        return py(l), *lista(f(l))


def _prod(xs):
    return math.prod(xs) if xs else 0


_interior("interior.maximo", "sni/207", lambda l: [max(x) for x in l], -99, 200)
_interior("interior.producto", "sni/371", lambda l: [math.prod(x) for x in l], -9, 10)
_interior("interior.producto_pares", "sni/851", lambda l: [_prod([y for y in x if y % 2 == 0]) for x in l], -9, 12)
_interior("interior.producto_impares", "sni/852", lambda l: [_prod([y for y in x if y % 2]) for x in l], -9, 12)
_interior("interior.suma_por_indice", "sni/122", lambda l: [sum(x[i] for x in l if len(x) > i) for i in range(max(map(len, l)))], -20, 40)


@familia("lista.producto_del_resto", "listas", "producto_del_resto", "sni/1088")
def _(z):
    l = [z.entero(1, 9) for _ in range(3 + z.nivel + z.entero(0, 1))]
    return py(l), *lista([math.prod(l) // x for x in l])


# --- Listas con letras y números ---

def _clase(nombre, frase, f):
    @familia(nombre, "listas", "clase", frase)
    def _(z):
        a = mixta(z, 7, 12)
        r = f(a)
        return py(a), *(lista(r) if isinstance(r, list) else num(r))


_clase("clase.letras", "sni/488", lambda a: [x for x in a if not x.isdigit()])
_clase("clase.numeros", "sni/497", lambda a: [x for x in a if x.isdigit()])
_clase("clase.suma_numeros", "sni/499", lambda a: sum(int(x) for x in a if x.isdigit()))
_clase("clase.cuantas_letras", "sni/504", lambda a: sum(not x.isdigit() for x in a))
_clase("clase.cuantos_numeros", "sni/505", lambda a: sum(x.isdigit() for x in a))
_clase("clase.donde_letras", "sni/506", lambda a: [i for i, x in enumerate(a, 1) if not x.isdigit()])
_clase("clase.donde_numeros", "sni/507", lambda a: [i for i, x in enumerate(a, 1) if x.isdigit()])
_clase("clase.letras_y_numeros", "sni/509", lambda a: [x for x in a if not x.isdigit()] + [x for x in a if x.isdigit()])
_clase("clase.posicion_abecedario", "sni/622", lambda a: [x if x.isdigit() else LETRAS.index(x.lower()) + 1 for x in a])


@familia("clase.suma_tramo", "listas", "clase", "sni/606")
def _(z):
    a = mixta(z, 7, 12)
    i = z.entero(1, len(a) - 3)
    j = z.entero(i + 2, len(a))
    return f"{i}, {j}, {py(a)}", *num(sum(int(x) for x in a[i - 1:j] if x.isdigit()))


@familia("signos.letras_en_orden", "listas", "signos", "sni/636")
def _(z):
    a = [z.elegir(LETRAS) if z.moneda(2, 3) else str(z.entero(1, 999)) for _ in range(largo(z, 8, 13))]
    r = sorted({x for x in a if not x.isdigit()})
    if len(r) < 3:
        raise Repetir
    return py(a), *lista(r)


@familia("signos.cifras_en_orden", "listas", "signos", "sni/637")
def _(z):
    a = mixta(z, 6, 10)
    return py(a), *lista(sorted({int(c) for x in a if x.isdigit() for c in x}))


# --- Conjuntos ---

def _dos(z, n=(5, 9), tope=40):
    c = z.distintos(largo(z, 2, 5), 1, tope)
    a = z.mezclar(c + [x for x in z.distintos(largo(z, *n), 1, tope) if x not in c])
    b = z.mezclar(c + [x for x in z.distintos(largo(z, *n), 1, tope) if x not in c])
    return a, b


@familia("conjunto.cuantos_comunes", "listas", "conjunto", "sni/243")
def _(z):
    a, b = _dos(z)
    return "{" + ", ".join(map(str, a)) + "}, {" + ", ".join(map(str, b)) + "}", *num(len(set(a) & set(b)))


@familia("conjunto.cuantos_en_total", "listas", "conjunto", "sni/244")
def _(z):
    a, b = _dos(z)
    return "{" + ", ".join(map(str, a)) + "}, {" + ", ".join(map(str, b)) + "}", *num(len(set(a) | set(b)))


@familia("conjunto.comunes", "listas", "conjunto", "sni/098")
def _(z):
    a, b = _dos(z)
    return f"{py(a)}, {py(b)}", *lista(sorted(set(a) & set(b)))


# --- Cálculo sobre listas ---

@familia("lista.normalizar", "calculo", "media", "sni/093")
def _(z):
    l = [z.entero(1, 20) for _ in range(largo(z, 3, 5))]
    return py(l), *lista([f"{x / sum(l):.3f}" for x in l], tolerancia="0.0011")


@familia("lista.media", "calculo", "media", "sni/094")
def _(z):
    l = ents(z, 4, 8, -30, 90)
    return py(l), *num(f"{sum(l) / len(l):.3f}", tolerancia="0.0011")


@familia("lista.mediana", "calculo", "media", "sni/1405")
def _(z):
    l = z.distintos(2 * largo(z, 3, 5) + 1, -99, 300)
    return py(l), *num(sorted(l)[len(l) // 2])


@familia("lista.mayor_absoluto", "calculo", "extremos", "sni/095")
def _(z):
    l = z.distintos(largo(z, 6, 11), -199, 199)
    m = max(l, key=lambda x: (abs(x), x))
    return py(l), *num(m)


@familia("lista.k_mayor", "calculo", "extremos", "sni/1194")
def _(z):
    l = z.distintos(largo(z, 7, 12), -99, 400)
    k = z.entero(2, 5)
    return f"{py(l)}, {k}", *num(sorted(l, reverse=True)[k - 1])


@familia("lista.k_menor", "calculo", "extremos", "sni/1406")
def _(z):
    l = z.distintos(largo(z, 7, 12), -99, 400)
    k = z.entero(2, 5)
    return f"{py(l)}, {k}", *num(sorted(l)[k - 1])


@familia("lista.recorrido", "calculo", "distancia", "sni/1315")
def _(z):
    l = ents(z, 7, 12, -99, 400)
    return py(l), *num(max(l) - min(l))


@familia("lista.menor_distancia", "calculo", "distancia", "sni/1445")
def _(z):
    s = sorted(l := z.distintos(largo(z, 5, 8), 1, 500))
    return py(l), *num(min(b - a for a, b in zip(s, s[1:])))


@familia("lista.mayor_distancia", "calculo", "distancia", "sni/1446")
def _(z):
    l = z.distintos(largo(z, 6, 10), -99, 400)
    return py(l), *num(max(l) - min(l))


@familia("lista.dos_que_suman", "calculo", "dos_que_suman", "sni/1087")
def _(z):
    l = z.distintos(largo(z, 6, 9), 1, 80)
    a, b = z.muestra(l, 2)
    if sum(x + y == a + b for i, x in enumerate(l) for y in l[i + 1:]) != 1:
        raise Repetir
    return f"{py(l)}, {a + b}", *lista([a, b], orden=False)


# --- Textos sin sentido (letras al azar) ---

def _subcadenas(a, b):
    n = max((k for k in range(1, len(a) + 1) if any(a[i:i + k] in b for i in range(len(a) - k + 1))), default=0)
    return {a[i:i + n] for i in range(len(a) - n + 1) if n and a[i:i + n] in b}


@familia("letras.subcadena_comun", "texto", "comun", "sni/600")
def _(z):
    c = cadena(z, largo(z, 3, 6))
    a = cadena(z, largo(z, 2, 5)) + c + cadena(z, largo(z, 2, 5))
    b = cadena(z, largo(z, 2, 5)) + c + cadena(z, largo(z, 2, 5))
    r = _subcadenas(a, b)
    if len(r) != 1:
        raise Repetir
    return f"{a}, {b}", *txt(*r)


@familia("lista.subsecuencia_comun", "texto", "comun", "sni/605")
def _(z):
    c = mixta(z, 4, 5)[:largo(z, 3, 4)]
    def mete():
        r = list(c)
        for _ in range(largo(z, 2, 3)):
            r.insert(z.entero(0, len(r)), str(z.entero(10, 9999)))
        return r
    a, b = mete(), mete()
    mejores: dict[int, set] = {}
    for m in range(1 << len(a)):
        s = [a[i] for i in range(len(a)) if m >> i & 1]
        it = iter(b)
        if all(x in it for x in s):
            mejores.setdefault(len(s), set()).add(tuple(s))
    r = mejores[max(mejores)]
    if len(r) != 1 or not max(mejores):
        raise Repetir
    return f"{py(a)}, {py(b)}", *lista(list(*r))


@familia("letras.palindromo", "texto", "palindromo", "sni/850")
def _(z):
    m = cadena(z, largo(z, 2, 3)).lower()
    s = cadena(z, largo(z, 2, 5)).lower() + m + (m[::-1] if z.moneda() else m[-2::-1]) + cadena(z, largo(z, 2, 5)).lower()
    ps = {s[i:j] for i in range(len(s)) for j in range(i + 1, len(s) + 1) if s[i:j] == s[i:j][::-1]}
    n = max(map(len, ps))
    r = [p for p in ps if len(p) == n]
    if len(r) != 1 or s.count(r[0]) != 1:
        raise Repetir
    return s, *txt(*r)


@familia("signos.unicas_de_la_larga", "texto", "signos_texto", "sni/756")
def _(z):
    a, b = cadena(z, largo(z, 6, 9)), cadena(z, largo(z, 12, 16))
    p = z.mezclar([a, b])
    return f"{p[0]}, {p[1]}", *lista(sorted(set(b.lower())), orden=False)


@familia("signos.mayor_ascii", "texto", "signos_texto", "sni/1148")
def _(z):
    s = "".join(c.upper() if z.moneda() else c for c in z.muestra(CONS, min(20, largo(z, 6, 10))))
    return s, *txt(max(s))


@familia("signos.mas_repetida", "texto", "signos_texto", "sni/1188")
def _(z):
    s = cadena(z, largo(z, 18, 28)).lower()
    c = Counter(s).most_common(2)
    if c[0][1] == c[1][1]:
        raise Repetir
    return s, *txt(c[0][0])


# --- Frases reales en español (Common Voice, CC0) ---

@cache
def _frases():
    return leer_jsonl(INST / "frases.jsonl")


def frase_cv(z: Azar, vale=lambda t: True) -> tuple[Trozo, str]:
    """Una frase al azar, sin punto final y en minúscula. Devuelve el trozo con su origen y el texto."""
    for _ in range(400):
        f = z.elegir(_frases())
        t = f["texto"][0].lower() + f["texto"][1:-1]
        if vale(t):
            return Trozo(t, "cv", f"server/data/es/wiki.es.txt#{f['linea']}"), t
    raise Repetir


def _sin_dudas(t: str, c: str) -> bool:
    """La letra no aparece también con tilde o en mayúscula: solo hay una forma de contar."""
    v = {"a": "á", "e": "é", "i": "í", "o": "ó", "u": "úü", "n": "ñ"}.get(c, "")
    return not any(x in t for x in v + c.upper())


def _contar(nombre, frase, cuenta, minimo=1):
    @familia(nombre, "texto", "contar", frase)
    def _(z):
        c = z.elegir("aeioulnrsdtcmpb")
        t, s = frase_cv(z, lambda t: _sin_dudas(t, c) and cuenta(t, c) >= minimo)
        return [Trozo("'"), t, Trozo(f"', '{c}'")], *num(cuenta(s, c))


_contar("contar.letra", "sni/113", lambda t, c: t.count(c), 3)
_contar("contar.palabras_con", "sni/161", lambda t, c: sum(c in p for p in t.split()), 2)
_contar("contar.palabras_empiezan", "sni/162", lambda t, c: sum(p[0] == c for p in t.split()), 2)
_contar("contar.palabras_acaban", "sni/163", lambda t, c: sum(p[-1] == c for p in t.split()), 2)


@familia("contar.palabra", "texto", "contar", "sni/158")
def _(z):
    t, s = frase_cv(z, lambda t: Counter(t.split()).most_common(1)[0][1] > 1 or z.moneda(1, 6))
    p, n = z.elegir(Counter(s.split()).most_common(2))
    return [Trozo("'"), t, Trozo("', '"), Trozo(p, "cv", t.lugar), Trozo("'")], *num(n)


@familia("letras.cambiar", "texto", "cambiar_letras", "sni/160")
def _(z):
    c, d = z.elegir("aeioulnrst"), z.elegir("xwkzq")
    t, s = frase_cv(z, lambda t: _sin_dudas(t, c) and t.count(c) >= 2 and d not in t)
    return [Trozo("'"), t, Trozo(f"', '{c}', '{d}'")], *txt(s.replace(c, d), puntuacion=False, mayusculas=False)


@familia("letras.sin_vocales", "texto", "cambiar_letras", "sni/365")
def _(z):
    t, s = frase_cv(z, lambda t: not re.search("[áéíóúü]", t) and len(t) < 60)
    r = re.sub("[aeiou]", "", s)
    return [t], *txt(r, " ".join(r.split()), puntuacion=False, mayusculas=False)


@familia("palabras.reves", "texto", "palabras", "sni/376")
def _(z):
    t, s = frase_cv(z)
    return [t], *txt(" ".join(s.split()[::-1]), puntuacion=False, mayusculas=False)


@familia("palabras.quitar_por_largo", "texto", "palabras", "sni/377")
def _(z):
    n = z.entero(2, 7)
    t, s = frase_cv(z, lambda t: 1 <= sum(len(p) == n for p in t.split()) <= 4)
    return [Trozo("'"), t, Trozo(f"', {n}")], *txt(" ".join(p for p in s.split() if len(p) != n), puntuacion=False, mayusculas=False)


@familia("palabras.reves_por_largo", "texto", "palabras", "sni/378")
def _(z):
    n = z.entero(4, 8)
    t, s = frase_cv(z, lambda t: 1 <= sum(len(p) == n for p in t.split()) <= 3)
    return [Trozo("'"), t, Trozo(f"', {n}")], *txt(" ".join(p[::-1] if len(p) == n else p for p in s.split()), puntuacion=False, mayusculas=False)


@familia("palabras.cambiadas", "texto", "erratas", "sni/089")
def _(z):
    art = {"el", "la", "los", "las", "un", "una", "del", "al"}
    def lugares(t):
        ps = t.split()
        return [i for i in range(len(ps) - 1) if ps[i] in art and len(ps[i + 1]) > 4 and ps[i + 1] not in art]
    t, s = frase_cv(z, lambda t: len(lugares(t)) > 0)
    i, ps = z.elegir(lugares(s)), s.split()
    ps[i], ps[i + 1] = ps[i + 1], ps[i]
    return [Trozo(" ".join(ps), "cv", t.lugar)], *lista([i + 1, i + 2])


@cache
def _palabras() -> frozenset:
    r = {p for f in _frases() for p in f["texto"].lower().strip(".").split()}
    r |= {x for n in _nombres() for x in (n["lema"], n["plural"])}
    return frozenset(r | {x for v in _verbos() for fs in v["formas"].values() for x in fs})


def _errata(z, p):
    i = z.entero(1, len(p) - 2)
    c = z.elegir("aeioulnrstdcmpb")
    return z.elegir([p[:i] + p[i + 1] + p[i] + p[i + 2:], p[:i] + p[i + 1:], p[:i] + p[i] + p[i:], p[:i] + c + p[i + 1:]])


def _con_errata(z):
    t, s = frase_cv(z, lambda t: any(len(p) >= 6 for p in t.split()))
    ps = s.split()
    i = z.elegir([i for i, p in enumerate(ps) if len(p) >= 6])
    m = _errata(z, ps[i])
    if m == ps[i] or m in _palabras() or sin_tildes(m) in {sin_tildes(ps[i])} or m in ps:
        raise Repetir
    bien, ps[i] = ps[i], m
    return Trozo(" ".join(ps), "cv", t.lugar), m, bien


@familia("erratas.encontrar", "texto", "erratas", "sni/088")
def _(z):
    t, m, _ = _con_errata(z)
    return [t], *txt(m, mayusculas=False)


@familia("erratas.tildes", "lengua", "erratas", "oasst2/corrige")
def _(z):
    f = z.elegir([f for f in _frases() if f["tildes"]])
    t = f["texto"]
    return [Trozo(sin_tildes(t), "cv", f"server/data/es/wiki.es.txt#{f['linea']}")], *txt(t)


@familia("palabras.alfabetico", "lengua", "alfabetico", "oasst2/alfabetico")
def _(z):
    ns = [n for n in _nombres() if re.fullmatch("[a-z]+", n["lema"])]
    w: dict[str, dict] = {}
    for n in z.muestra(ns, 200):  # iniciales distintas: el orden no depende de reglas finas
        w.setdefault(n["lema"][0], n)
    e = z.mezclar(list(w.values()))[:largo(z, 6, 8)]
    partes = [x for n in e for x in (Trozo("- "), Trozo(n["lema"], "wikidata", f"Lexeme:{n['lexema']}"), Trozo("\n"))][:-1]
    return partes, *lista(sorted(n["lema"] for n in e), guiones=True)


# --- Lengua: lexemas de Wikidata (CC0). Los rótulos son los nombres que Wikidata da a cada rasgo. ---

@cache
def _nombres():
    return leer_jsonl(INST / "nombres.jsonl")


@cache
def _verbos():
    return leer_jsonl(INST / "verbos.jsonl")


@cache
def _etiquetas():
    return leer_json(INST / "etiquetas.json")


def rotulo(*qs) -> list[Trozo]:
    """Nombres de rasgos separados por comas."""
    r = []
    for q in qs:
        r += [Trozo(", ")] * bool(r) + [Trozo(_etiquetas()[q], "wikidata", ("Property:" if q[0] == "P" else "") + q)]
    return r


def _lex(n, t):
    return Trozo(t, "wikidata", f"Lexeme:{n['lexema']}")


@familia("nombre.plural", "lengua", "numero")
def _(z):
    n = z.elegir(_nombres())
    return [*rotulo("Q1084", "Q110786"), Trozo(": "), _lex(n, n["lema"]), Trozo("\n"), *rotulo("Q1084", "Q146786"), Trozo(":")], \
        *txt(n["plural"], mayusculas=False, ultima_palabra=True)


@familia("nombre.singular", "lengua", "numero")
def _(z):
    n = z.elegir(_nombres())
    return [*rotulo("Q1084", "Q146786"), Trozo(": "), _lex(n, n["plural"]), Trozo("\n"), *rotulo("Q1084", "Q110786"), Trozo(":")], \
        *txt(n["lema"], mayusculas=False, ultima_palabra=True)


@familia("nombre.genero", "lengua", "genero")
def _(z):
    # Ocho nombres a la vez: acertar por suerte es casi imposible.
    ns = z.muestra(_nombres(), mas(z, 8, 14, 22))
    g = {"Q1775415": "f", "Q499327": "m"}
    partes = [*rotulo("P5185"), Trozo(" ("), *rotulo("Q1775415"), Trozo(" = f, "), *rotulo("Q499327"), Trozo(" = m)\n")]
    for i, n in enumerate(ns):
        partes += [Trozo(", ")] * bool(i) + [_lex(n, n["lema"])]
    return partes, *lista([g[n["genero"]] for n in ns], alfabeto=["f", "m"])


def _conjuga(nombre, *tiempo):
    @familia(nombre, "lengua", "conjugar")
    def _(z):
        v = z.elegir(_verbos())
        p, n = z.elegir(["Q21714344", "Q51929049", "Q51929074"]), z.elegir(["Q110786", "Q146786"])
        r = v["formas"].get(" ".join([p, n, *tiempo]))
        if not r:
            raise Repetir
        return [*rotulo("Q179230"), Trozo(": "), _lex(v, v["lema"]), Trozo("\n"), *rotulo(p, n, *tiempo), Trozo(":")], \
            *txt(*r, mayusculas=False, ultima_palabra=True)


_conjuga("verbo.presente", "Q192613", "Q682111")
_conjuga("verbo.preterito", "Q442485", "Q682111")
_conjuga("verbo.imperfecto", "Q12547192")
_conjuga("verbo.futuro", "Q501405", "Q682111")
_conjuga("verbo.condicional", "Q65211247", "Q682111")
_conjuga("verbo.subjuntivo_presente", "Q3502553")
_conjuga("verbo.subjuntivo_imperfecto", "Q3502541")


def _no_personal(nombre, q, clave):
    @familia(nombre, "lengua", "no_personal")
    def _(z):
        v = z.elegir(_verbos())
        r = v["formas"].get(clave)
        if not r:
            raise Repetir
        return [*rotulo("Q179230"), Trozo(": "), _lex(v, v["lema"]), Trozo("\n"), *rotulo(q), Trozo(":")], \
            *txt(*r, mayusculas=False, ultima_palabra=True)


_no_personal("verbo.gerundio", "Q1923028", "gerundio")
_no_personal("verbo.participio", "Q814722", "participio")


@familia("verbo.infinitivo", "lengua", "no_personal")
def _(z):
    v = z.elegir(_verbos())
    k = z.elegir(sorted(v["formas"]))
    f = z.elegir(v["formas"][k])
    if f == v["lema"] or sum(f in x["formas"].get(k, []) for x in _verbos()) != 1:
        raise Repetir
    return [*rotulo("Q24905"), Trozo(": "), _lex(v, f), Trozo("\n"), *rotulo("Q179230"), Trozo(":")], \
        *txt(v["lema"], mayusculas=False, ultima_palabra=True)


# --- Cálculo con las plantillas de mathematics_dataset ---

def plantilla(nombre, categoria, grupo, frase):
    """La función devuelve los valores de los huecos; aquí se colocan en la frase."""
    return familia(nombre, categoria, grupo, frase)


@plantilla("cuenta.suma", "calculo", "suma_resta", "dm/suma")
def _(z):
    t = mas(z, 10**5, 10**8, 10**12)
    p, q = z.entero(t // 1000, t - 1), z.entero(t // 1000, t - 1)
    return {"p": p, "q": q}, *num(p + q)


@plantilla("cuenta.resta", "calculo", "suma_resta", "dm/resta")
def _(z):
    t = mas(z, 10**5, 10**8, 10**12)
    p, q = z.entero(t // 1000, t - 1), z.entero(t // 1000, t - 1)
    return {"p": p, "q": q}, *num(p - q)


@plantilla("cuenta.producto", "calculo", "producto", "dm/producto")
def _(z):
    p, q = z.entero(12, mas(z, 999, 9999, 99999)), z.entero(12, mas(z, 99, 999, 9999))
    return {"p": p, "q": q}, *num(p * q)


@plantilla("cuenta.division", "calculo", "producto", "dm/division")
def _(z):
    q, r = z.entero(6, mas(z, 99, 999, 9999)), z.entero(12, mas(z, 499, 9999, 99999))
    return {"p": q * r, "q": q}, *num(r)


@plantilla("cuenta.raiz_cuadrada", "calculo", "raiz", "dm/raiz2")
def _(z):
    v = z.entero(200, mas(z, 90000, 10**7, 10**9))
    r = math.isqrt(v)
    return {"value": v}, *num(r + (v > r * r + r))


@plantilla("cuenta.raiz_cubica", "calculo", "raiz", "dm/raiz3")
def _(z):
    v = z.entero(100, mas(z, 500000, 10**7, 10**9))
    r = next(r for r in range(1, 1002) if (r + 1) ** 3 > v)
    return {"value": v}, *num(r + (8 * v > (2 * r + 1) ** 3))


def _expresion(z, prof):
    """(texto, valor, prioridad) de una expresión con + - * / y paréntesis, siempre con valores enteros."""
    if prof == 0:
        v = z.entero(2, 20)
        return str(v), Fraction(v), 3
    a, b = _expresion(z, prof - 1), _expresion(z, z.entero(0, prof - 1))
    op = z.elegir("+-*/")
    pr = 1 if op in "+-" else 2
    if op == "/" and (b[1] == 0 or (a[1] / b[1]).denominator != 1):
        op, pr = "*", 2
    v = {"+": lambda x, y: x + y, "-": lambda x, y: x - y, "*": lambda x, y: x * y, "/": lambda x, y: x / y}[op](a[1], b[1])
    ta = f"({a[0]})" if a[2] < pr or a[0].startswith("-") else a[0]
    tb = f"({b[0]})" if b[2] < pr or b[2] == pr and op in "-/" or b[0].startswith("-") else b[0]
    return f"{ta} {op} {tb}", v, pr


@plantilla("cuenta.expresion", "calculo", "expresion", "dm/expresion")
def _(z):
    t, v, _ = _expresion(z, 2 + z.nivel)
    if v.denominator != 1 or abs(v) > 10**6:
        raise Repetir
    return {"op": t}, *num(v)


def _lineal(a, b, x="x"):
    s = f"{a}*{x}" if abs(a) != 1 else ("-" if a < 0 else "") + x
    return s + (f" + {b}" if b > 0 else f" - {-b}" if b < 0 else "")


@plantilla("ecuacion.lineal", "calculo", "ecuacion", "dm/ecuacion")
def _(z):
    k = mas(z, 1, 4, 20)
    x, a, c = z.entero(-25 * k, 25 * k), *z.distintos(2, 2, 15 * k)
    b = z.entero(-60 * k, 60 * k)
    return {"equality": f"{_lineal(a, b)} = {_lineal(c, a * x + b - c * x)}", "variable": "x"}, *num(x)


@plantilla("ecuacion.sistema", "calculo", "ecuacion", "dm/sistema")
def _(z):
    k = mas(z, 1, 3, 9)
    x, y = z.entero(-12 * k, 15 * k), z.entero(-12 * k, 15 * k)
    a, b, c, d = (z.entero(1, 9 * k) for _ in range(4))
    if a * d == b * c:
        raise Repetir
    e = lambda p, q: f"{_lineal(p, 0)} + {_lineal(q, 0, 'y')} = {p * x + q * y}"
    return {"equations": f"{e(a, b)}, {e(c, d)}", "variable": "x"}, *num(x)


@plantilla("sucesion.siguiente", "calculo", "sucesion", "dm/siguiente")
def _(z):
    d, a, b, c = mas(z, 0, 0, z.entero(1, 3)), z.entero(0, mas(z, 3, 9, 9)), z.entero(-9, mas(z, 12, 40, 40)), z.entero(-20, 40)
    if not a and abs(b) < 3:
        raise Repetir
    s = [d * n**3 + a * n * n + b * n + c for n in range(1, 7)]
    return {"sequence": ", ".join(map(str, s[:5]))}, *num(s[5])


def pol(c: dict[int, int], v="x") -> str:
    """Polinomio con los signos de la fuente: 3*x**2 - x + 4."""
    r = ""
    for g in sorted(c, reverse=True):
        if not c[g]:
            continue
        n = abs(c[g])
        t = str(n) if g == 0 else ("" if n == 1 else f"{n}*") + v + (f"**{g}" if g > 1 else "")
        r += (" - " if c[g] < 0 else " + ") + t if r else ("-" if c[g] < 0 else "") + t
    return r or "0"


def poli(c: dict[int, int], v="x"):
    return "polinomio/1", {"variable": v, "respuesta": {str(g): str(k) for g, k in c.items() if k}}


@plantilla("funcion.valor", "calculo", "funcion", "dm/sea")
def _(z):
    c = {2: z.entero(-4, 5), 1: z.entero(-12, 12), 0: z.entero(-30, 30)} | {g: z.entero(-5, 6) for g in range(3, 2 + z.nivel)}
    f, x = z.elegir("fgh"), z.entero(-9, 9)
    if not c[2] or not c[1]:
        raise Repetir
    return {"equality": f"{f}(x) = {pol(c)}", "variable": f"{f}({x})"}, *num(sum(k * x**g for g, k in c.items()))


@plantilla("entero.primos", "calculo", "divisores", "dm/primos")
def _(z):
    n = math.prod(z.elegir([2, 2, 3, 3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37, 41, 43, 47, 53, 59, 61, 67, 71, 73, 79, 83, 89, 97]) for _ in range(z.entero(2, 3 + z.nivel)))
    r = [p for p in range(2, 98) if n % p == 0 and primo(p)]
    if len(r) < 2 or not 60 <= n <= mas(z, 3000, 50000, 10**7):
        raise Repetir
    return {"integer": n}, *lista(r, orden=False, unicos=True)


@plantilla("entero.resto", "calculo", "divisores", "dm/resto")
def _(z):
    q = z.entero(7, mas(z, 97, 997, 9973))
    p = z.entero(q * 5, mas(z, 9999, 10**6, 10**8))
    return {"p": p, "q": q}, *num(p % q)


@plantilla("entero.mcd", "calculo", "divisores", "dm/mcd")
def _(z):
    g, a, b = z.entero(3, mas(z, 60, 300, 2000)), *z.distintos(2, 2, mas(z, 40, 200, 900))
    return {"p": g * a, "q": g * b}, *num(math.gcd(g * a, g * b))


@plantilla("entero.mcm", "calculo", "divisores", "dm/mcm")
def _(z):
    g, a, b = z.entero(2, mas(z, 15, 60, 200)), *z.distintos(2, 2, mas(z, 20, 60, 200))
    return {"p": g * a, "q": g * b}, *num(math.lcm(g * a, g * b))


@plantilla("entero.cambiar_base", "calculo", "base", "dm/base")
def _(z):
    a, b = z.elegir([(10, 2), (2, 10), (10, 3), (10, 5), (10, 8), (8, 10), (5, 10), (3, 10), (2, 8), (8, 2)])
    n = z.entero(mas(z, 20, 700, 9000), mas(z, 700, 9000, 10**6))
    def en(n, b):
        r = ""
        while n:
            r, n = str(n % b) + r, n // b
        return r
    return {"from_str": en(n, a), "from_base": a, "to_base": b}, *num(en(n, b))


@plantilla("entero.redondear", "calculo", "redondear_uno", "dm/redondeo")
def _(z):
    r = z.elegir([10, 100, 1000, 10000])
    n = z.entero(r * 2, r * 900 + 7)
    if n % r == r // 2:
        raise Repetir
    return {"input": n, "round_to": r}, *num((n + r // 2) // r * r)


def _mayor(nombre, frase, k, reves=True):
    @plantilla(nombre, "calculo", "extremos", frase)
    def _(z):
        l = z.distintos(largo(z, 6, 10), -300, 900)
        return {"values": ", ".join(map(str, l))}, *num(sorted(l, reverse=reves)[k])


_mayor("valores.mayor", "dm/mayor", 0)
_mayor("valores.segundo_mayor", "dm/segundo", 1)
_mayor("valores.tercero_mayor", "dm/tercero", 2)
_mayor("valores.menor", "dm/menor", 0, False)


@plantilla("valores.mas_cercano", "calculo", "distancia", "dm/cercano")
def _(z):
    l, t = z.distintos(largo(z, 5, 8), -200, 400), z.entero(-150, 350)
    d = sorted(abs(x - t) for x in l)
    if d[0] == d[1] or t in l:
        raise Repetir
    return {"target": t, "values": ", ".join(map(str, l))}, *num(min(l, key=lambda x: abs(x - t)))


def _ordena(nombre, frase, reves):
    @plantilla(nombre, "calculo", "ordenar", frase)
    def _(z):
        l = z.distintos(largo(z, 7, 12), -300, 900)
        return {"values": ", ".join(map(str, l))}, *lista(sorted(l, reverse=reves))


_ordena("valores.ascendente", "dm/ascendente", False)
_ordena("valores.descendente", "dm/descendente", True)


def _multiplica(p, q):
    r: dict[int, int] = {}
    for a, x in p.items():
        for b, y in q.items():
            r[a + b] = r.get(a + b, 0) + x * y
    return r


@plantilla("algebra.expandir", "calculo", "algebra", "dm/expandir")
def _(z):
    nz = lambda: z.elegir([-1, 1]) * z.entero(1, 9)
    p, q = {1: nz(), 0: nz()}, {1: nz(), 0: nz()}
    if z.moneda() or z.nivel > 1:
        q[2] = nz()
    if z.nivel > 2:
        p[2], q[3] = nz(), nz()
    return {"expression": f"({pol(p)})*({pol(q)})"}, *poli(_multiplica(p, q))


def _deriva(c):
    return {g - 1: k * g for g, k in c.items() if g and k}


def _derivada(nombre, frase, veces):
    @plantilla(nombre, "calculo", "algebra", frase)
    def _(z):
        c = {g: z.entero(-12, 12) for g in range(largo(z, 3, 4) + 1)}
        r = c
        for _ in range(veces):
            r = _deriva(r)
        if sum(1 for k in r.values() if k) < 2:
            raise Repetir
        return {"eq": pol(c), "var": "x"}, *poli(r)


_derivada("algebra.derivada", "dm/derivada", 1)
_derivada("algebra.segunda_derivada", "dm/derivada2", 2)


def hh(m: int) -> str:
    return f"{m // 60 % 24:02d}:{m % 60:02d}"


@plantilla("hora.antes", "calculo", "hora", "dm/antes")
def _(z):
    t, d = z.entero(0, 1439), z.entero(20, 700)
    return {"duration": d, "end": hh(t)}, "hora/1", {"respuesta": hh((t - d) % 1440)}


@plantilla("hora.despues", "calculo", "hora", "dm/despues")
def _(z):
    t, d = z.entero(0, 1439), z.entero(20, 700)
    return {"duration": d, "start": hh(t)}, "hora/1", {"respuesta": hh((t + d) % 1440)}


@plantilla("hora.entre", "calculo", "hora", "dm/entre")
def _(z):
    t = z.entero(0, 800)
    d = z.entero(20, 1439 - t)
    return {"start": hh(t), "end": hh(t + d)}, *num(d)


@plantilla("medida.unidades", "calculo", "unidades", "dm/unidades")
def _(z):
    us = z.elegir([[("km", 10**6), ("m", 1000), ("cm", 10), ("mm", 1)], [("kg", 10**6), ("g", 1000), ("mg", 1)], [("l", 1000), ("ml", 1)]])
    (a, x), (b, y) = z.muestra(us, 2)
    v = Fraction(z.entero(2, 9999), z.elegir([1, 1, 10]))
    r = v * x / y
    if r > 10**7 or r < Fraction(1, 1000) or len(dec(r)) > 9:
        raise Repetir
    return {"base_value": dec(v) + " ", "base_symbol": a, "target_name": b}, *num(dec(r))


@familia("fecha.formato", "datos", "fecha", "sni/1404")
def _(z):
    d, m, a = z.entero(1, 28), z.entero(1, 12), z.entero(1500, 2030)
    dm, md = f"{d:02d}/{m:02d}/{a}", f"{m:02d}/{d:02d}/{a}"
    if d == m:
        raise Repetir
    return (f"{dm}, dd/mm/yyyy", *txt(md)) if z.moneda() else (f"{md}, mm/dd/yyyy", *txt(dm))


# --- Datos oficiales (BOE) y órdenes habladas (MASSIVE) ---

@cache
def _boe():
    return leer_jsonl(INST / "boe.jsonl")


def _t_boe(x, t):
    return Trozo(t, "boe", x["id"])


CAMPOS = ("rango", "numero_oficial", "fecha_disposicion")


def _ficha(campos, valores=None) -> str:
    return "{" + ", ".join(f'"{c}": "{valores[c] if valores else ""}"' for c in campos) + "}"


# En los tipos con un ejemplo resuelto, los ejemplos son siempre los mismos y nunca se preguntan, y a cada pregunta le toca siempre
# el mismo. Así una pregunta de examen no puede haber salido resuelta al practicar, ni volver con otro ejemplo como si fuera nueva.

@cache
def _ejemplos_boe():
    return sorted(_boe(), key=lambda x: semilla("ejemplo", x["id"]))[:8]


@familia("boe.ficha", "datos", "ficha", "sni/rellenar")
def _(z):
    """Un título resuelto como ejemplo y otro por resolver. Los campos y los valores son los oficiales."""
    b = z.elegir(_boe())
    if b in _ejemplos_boe():
        raise Repetir
    a = _ejemplos_boe()[semilla("ejemplo", b["id"])[0] % 8]
    return [_t_boe(a, a["titulo"]), Trozo("\n"), _t_boe(a, _ficha(CAMPOS, a)), Trozo("\n\n"), _t_boe(b, b["titulo"]), Trozo("\n"), _t_boe(b, _ficha(CAMPOS))], \
        "json/1", {"respuesta": {c: b[c] for c in CAMPOS}}


@familia("boe.tabla", "datos", "tabla", "sni/758")
def _(z):
    cs = ("id", "numero_oficial", "fecha_disposicion", "fecha_publicacion")
    xs = z.muestra(_boe(), largo(z, 6, 9))
    x = z.elegir(xs)
    de, a = z.muestra(cs, 2)
    if sum(y[de] == x[de] for y in xs) != 1:
        raise Repetir
    n = {"id": "identificador"}
    partes = [Trozo(" | ".join(n.get(c, c) for c in cs), "boe", "campos")]
    for y in xs:
        partes += [Trozo("\n"), _t_boe(y, " | ".join(y[c] for c in cs))]
    return partes + [Trozo("\n\n"), _t_boe(x, f"{n.get(de, de)} = {x[de]} → {n.get(a, a)}")], *txt(x[a], mayusculas=False)


@cache
def _massive():
    return leer_jsonl(INST / "massive.jsonl")


@familia("orden.intencion", "clasificar", "intencion", "p3/intencion")
def _(z):
    """Diez intenciones posibles. Las otras nueve salen al azar del mismo conjunto, siempre las mismas para cada mensaje."""
    x = z.elegir(_massive())
    otras = sorted({y["intencion"] for y in _massive()} - {x["intencion"]})
    o = Azar(semilla("opciones", x["id"]))
    ops = o.mezclar([x["intencion"]] + o.muestra(otras, 9))
    return {"antes": [Trozo('"'), Trozo(x["texto"], "massive", x["id"]), Trozo('"\n\n')],
            "despues": [Trozo("\n\n"), Trozo("\n".join("- " + o for o in ops), "massive", "intents")]}, \
        "opcion/1", {"opciones": ops, "respuesta": x["intencion"]}


# Datos que MASSIVE anota siempre igual. Otros (nombres de emisoras, listas…) tienen demasiados errores en la fuente.
DATOS_FIABLES = {"date", "time", "timeofday", "place_name", "food_type", "color_type", "house_place", "meal_type", "currency_name", "definition_word",
                 "music_genre", "transport_type", "device_type", "coffee_type", "ingredient"}
NO_SON_LUGARES = {"internacionales", "mundiales", "diario", "la"}  # anotados como lugar por error


@cache
def _con_datos():
    xs = [y for y in _massive() if y["huecos"] and set(y["huecos"]) <= DATOS_FIABLES and all(v in y["texto"] for v in y["huecos"].values())
          and y["huecos"].get("place_name") not in NO_SON_LUGARES]
    n = Counter(tuple(y["huecos"]) for y in xs)
    return [y for y in xs if n[tuple(y["huecos"])] >= 5]  # las combinaciones más raras suelen ser errores de la fuente


@cache
def _ejemplos_datos():
    """Por cada juego de datos, la frase con los valores más raros."""
    veces = Counter(v for y in _con_datos() for v in y["huecos"].values())
    r = {}
    for y in sorted(_con_datos(), key=lambda y: (max(veces[v] for v in y["huecos"].values()), semilla("ejemplo", y["id"]))):
        r.setdefault(tuple(y["huecos"]), y)
    return r


@familia("orden.datos", "datos", "ficha", "sni/rellenar")
def _(z):
    """Una frase resuelta como ejemplo y otra por resolver, las dos con los mismos datos."""
    b = z.elegir(_con_datos())
    a, h = _ejemplos_datos()[tuple(b["huecos"])], b["huecos"]
    if set(a["huecos"].values()) & set(h.values()):  # copiar el ejemplo no puede ser la respuesta; tampoco vale preguntar el ejemplo
        raise Repetir
    t = lambda x, texto: Trozo(texto, "massive", x["id"])
    return [t(a, a["texto"]), Trozo("\n"), t(a, _ficha(h, a["huecos"])), Trozo("\n\n"), t(b, b["texto"]), Trozo("\n"), t(b, _ficha(h))], \
        "json/1", {"respuesta": h, "sin_articulos": True}
