"""Tipos de ejercicio nuevos para el examen de la próxima ronda. Se parecen a lo que la gente pide: horarios, facturas, planes, normas, fechas…

Los enunciados los ha escrito Claude, la IA que programa esta carpeta. Por eso estos tipos SOLO sirven para examinar: llevan `nunca_entrenar`
y no entran en el sorteo de lo que se practica. Así se sigue cumpliendo la regla: nada de lo que aprende el modelo lo ha escrito Claude.

Cada función recibe un azar repetible con su nivel (1, 2 o 3) y devuelve el enunciado, el corrector y la solución, que sale siempre de una
cuenta hecha por programa. Los nombres son de pila y los datos, inventados.
"""

from __future__ import annotations

import datetime as dt
import itertools
import re
from collections import deque
from dataclasses import dataclass, replace
from fractions import Fraction
from functools import cache

from comun.ficheros import leer_jsonl

from banco.familias import INST, Repetir

TIPOS: dict[str, "Tipo"] = {}
NOMBRES = ["Ana", "Luis", "Marta", "Pablo", "Elena", "Diego", "Carmen", "Jorge", "Nora", "Hugo", "Sara", "Mario", "Clara", "Andrés", "Julia", "Bruno"]
MESES = ["enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"]
DIAS = ["lunes", "martes", "miércoles", "jueves", "viernes", "sábado", "domingo"]


@dataclass(frozen=True)
class Tipo:
    nombre: str
    categoria: str
    grupo: str
    niveles: tuple[int, ...]
    dificil: bool
    f: object
    fuente: str = "claude"  # de quién es el texto que lleva, además de la plantilla


def tipo(nombre, categoria, grupo, niveles=(1, 2, 3), dificil=False, fuente="claude"):
    def pon(f):
        if nombre in TIPOS:
            raise ValueError(nombre)
        TIPOS[nombre] = Tipo(nombre, categoria, grupo, niveles, dificil, f, fuente)
        return f
    return pon


# --- Ayudas ---

def temas(z):
    return TEMAS if z.version == 1 else TEMAS + MAS_TEMAS


def segun(z, *xs):
    return xs[z.nivel - 1]


def hm(m: int) -> str:
    return f"{m // 60 % 24:02d}:{m % 60:02d}"


def euros(c: int) -> str:
    """Céntimos a «1.234,50 €»."""
    return f"{c // 100:,}".replace(",", ".") + f",{c % 100:02d} €"


def fecha(d: dt.date, dia=False) -> str:
    return (DIAS[d.weekday()] + " " if dia else "") + f"{d.day} de {MESES[d.month - 1]} de {d.year}"


def y(xs) -> str:
    xs = list(map(str, xs))
    return xs[0] if len(xs) == 1 else ", ".join(xs[:-1]) + (" e " if xs[-1].lower().startswith(("i", "hi")) else " y ") + xs[-1]


def numero(x, tol=None):
    x = Fraction(x)
    r = str(x.numerator) if x.denominator == 1 else format(float(x), ".10f").rstrip("0") if Fraction(format(float(x), ".10f")) == x else f"{x.numerator}/{x.denominator}"
    return "numero/1", {"respuesta": r} | ({"tolerancia": tol} if tol else {})


def palabra(x):
    return "texto/1", {"respuesta": x if isinstance(x, list) else [x], "mayusculas": False, "puntuacion": False, "ultima_palabra": True}


def uno(x, entre):
    """La solución es una de varias. Las que valen lo mismo van juntas: «negra/negro»."""
    return "uno_de/1", {"respuesta": x, "entre": sorted(set(entre))}


def filas(cab, xs) -> str:
    return "\n".join(" | ".join(map(str, f)) for f in [cab, *xs])


# --- Horarios ---

@tipo("horario.ultimo_tren", "tablas", "horario")
def _(z):
    n, fijo = segun(z, 6, 9, 14), z.entero(35, 95)
    dias = ["todos los días", "solo laborables", "solo fines de semana"]
    xs = sorted({(s := 5 * z.entero(72, 250), s + fijo + 5 * z.entero(0, 9), z.elegir(dias if z.nivel > 1 else dias[:1]), z.elegir(["sí", "no"])) for _ in range(n)})
    finde, bici = z.moneda(), z.nivel == 3
    limite = 5 * z.entero(120, 270)
    ok = [x for x in xs if x[1] <= limite and x[2] != ("solo laborables" if finde else "solo fines de semana") and (not bici or x[3] == "sí")]
    if not ok or len({x[0] for x in xs}) < len(xs) or ok[-1] == [x for x in xs if x[1] <= limite][-1] and z.nivel > 1:
        raise Repetir
    t = filas(["Salida", "Llegada", "Circula", "Admite bicis"][:4 if bici else 3 if z.nivel > 1 else 2], [[hm(a), hm(b), c, d][:4 if bici else 3 if z.nivel > 1 else 2] for a, b, c, d in z.mezclar(xs)])
    cuando = f"Voy el {z.elegir(['sábado', 'domingo'] if finde else ['martes', 'jueves'])}" + (" y llevo la bici." if bici else ".")
    return f"Estos son los trenes a la playa:\n\n{t}\n\n{cuando if z.nivel > 1 else ''} Tengo que haber llegado a las {hm(limite)} como muy tarde. ¿A qué hora sale el último tren que me sirve?".replace("\n\n ", "\n\n"), "hora/1", {"respuesta": hm(max(ok)[0])}


@tipo("horario.transbordo", "tablas", "horario", dificil=True)
def _(z):
    n, margen, sale = segun(z, 3, 5, 7), 5 * z.entero(1, 4), 5 * z.entero(84, 130)
    a = sorted({s + z.entero(0, 3) * 5 for s in range(sale - 60, sale + 200, 200 // n)})
    a = [(s, s + 5 * z.entero(5, 14)) for s in a]
    b = sorted({5 * z.entero(sale // 5 + 4, sale // 5 + 60) for _ in range(n + 1)})
    b = [(s, s + 5 * z.entero(4, 12)) for s in b]
    r = [l2 for s1, l1 in a if s1 >= sale for s2, l2 in b if s2 >= l1 + margen]
    if not r:
        raise Repetir
    return (f"Autobuses del pueblo a la estación (salida y llegada): {y(f'{hm(p)}-{hm(q)}' for p, q in a)}.\nTrenes de la estación a la ciudad (salida y llegada): {y(f'{hm(p)}-{hm(q)}' for p, q in b)}.\n\n"
            f"Salgo del pueblo a partir de las {hm(sale)} y necesito al menos {margen} minutos para cambiar del autobús al tren. ¿A qué hora puedo llegar a la ciudad como muy pronto?"), "hora/1", {"respuesta": hm(min(r))}


# --- Facturas ---

COSAS = ["sillas", "mesas", "lámparas", "estanterías", "cojines", "alfombras", "espejos", "cortinas", "cuadros", "macetas"]


@tipo("factura.total", "dinero", "factura")
def _(z):
    k, dos, muchas = segun(z, 5, 7, 10), z.nivel > 1, z.elegir([5, 6, 7]) if z.nivel == 3 else 99
    ls = [(z.entero(2, 9), c, 100 * z.entero(4, 60) + z.elegir([0, 50]), z.elegir([10, 21]) if dos else 0) for c in z.muestra(COSAS, k)]
    iva, d = z.elegir([10, 21]), z.elegir([5, 10, 15, 20])
    total = sum(Fraction(n * p * (100 - (d if n >= muchas or z.nivel < 3 else 0)) * (100 + (v or iva)), 10000) for n, _, p, v in ls)
    if total.denominator != 1 or dos and len({x[3] for x in ls}) < 2 or z.nivel == 3 and not any(x[0] >= muchas for x in ls):
        raise Repetir
    t = "Hazme la cuenta de este pedido:\n\n" + "\n".join(f"- {n} {c} a {euros(p)} cada un{'o' if c in ('cojines', 'espejos', 'cuadros') else 'a'}" + (f" (IVA del {v} %)" if dos else "") for n, c, p, v in ls)
    if z.nivel == 3:
        t += f"\n\nSi de un artículo se piden {muchas} unidades o más, ese artículo tiene un {d} % de descuento. A todo se le suma después su IVA."
    else:
        t += f"\n\nHay un {d} % de descuento sobre todo el pedido y después se suma " + ("el IVA de cada artículo." if dos else f"un {iva} % de IVA.")
    return t + " ¿Cuánto hay que pagar en total?", *numero(total / 100, "0.005")


@tipo("factura.linea_mal", "dinero", "factura")
def _(z):
    k = segun(z, 5, 8, 12)
    ls = [[z.entero(3, 19), z.elegir(COSAS), 5 * z.entero(30, 990)] for _ in range(k)]
    mal, im = z.entero(0, k - 1), [n * p for n, _, p in ls]
    im[mal] += z.elegir([-1, 1]) * z.elegir([100, 1000, 90, 10])
    return ("En esta factura hay un importe mal calculado:\n\n" + filas(["Línea", "Cantidad", "Artículo", "Precio", "Importe"], [[i + 1, n, c, euros(p), euros(im[i])] for i, (n, c, p) in enumerate(ls)])
            + "\n\n¿En qué línea está el error? Responde solo con el número de la línea."), *numero(mal + 1)


# --- Tablas ---

CIUDADES = ["Vigo", "Soria", "Cádiz", "Lugo", "Teruel", "Murcia"]


def _personas(z, n):
    return [[a, z.elegir(CIUDADES[:segun(z, 3, 4, 5)]), z.entero(18, 70), z.entero(0, 100)] for a in z.muestra(NOMBRES + (["Irene", "Raúl", "Lucía", "Óscar", "Teresa", "Iván", "Rosa", "Víctor"] if n > 16 else []), n)]


@tipo("tabla.contar_si", "tablas", "tabla")
def _(z):
    quiero = z.entero(1, segun(z, 5, 5, 6))  # para que no salga casi siempre «1»
    for _ in range(400):
        xs = _personas(z, segun(z, 8, 14, 20))
        c, e, p = z.elegir(CIUDADES[:segun(z, 3, 3, 4)]), z.entero(20, 50), z.entero(30, 90)
        r = sum(x[1] == c and x[2] > e and (z.nivel == 1 or x[3] < p) for x in xs)
        if r == quiero:
            break
    else:
        raise Repetir
    return (f"{filas(['Nombre', 'Ciudad', 'Edad', 'Puntos'], xs)}\n\n¿Cuántas personas de {c} tienen más de {e} años" + (f" y menos de {p} puntos" if z.nivel > 1 else "") + "? Responde solo con el número."), *numero(r)


@tipo("tabla.quien", "tablas", "tabla")
def _(z):
    xs = _personas(z, segun(z, 8, 12, 16))
    c, e = z.muestra(CIUDADES[:segun(z, 3, 4, 5)], 2), z.entero(35, 60)
    ok = sorted((x for x in xs if x[1] not in c[:segun(z, 1, 2, 2)] and x[2] < e), key=lambda x: x[3])
    if len(ok) < 3 or ok[-1][3] == ok[-2][3] or max(xs, key=lambda x: x[3]) == ok[-1]:
        raise Repetir
    quitan = c[0] if z.nivel == 1 else f"{c[0]} ni de {c[1]}"
    return f"{filas(['Nombre', 'Ciudad', 'Edad', 'Puntos'], xs)}\n\nDe las personas que no son de {quitan} y tienen menos de {e} años, ¿quién tiene más puntos? Responde solo con el nombre.", *uno(ok[-1][0], [x[0] for x in xs])


@tipo("tabla.mas_vendido", "tablas", "tabla", dificil=True)
def _(z):
    xs = [[c, z.entero(60, 200), z.entero(5, 55), z.entero(2, 30)] for c in z.muestra(COSAS, segun(z, 4, 6, 9))]
    v = sorted(((a - b) * p, c) for c, a, b, p in xs)
    if v[-1][0] - v[-2][0] < 20 or max(xs, key=lambda x: x[1] - x[2])[0] == v[-1][1] or max(xs, key=lambda x: x[3])[0] == v[-1][1]:
        raise Repetir
    return f"{filas(['Artículo', 'Había', 'Quedan', 'Precio (€)'], xs)}\n\n¿Con qué artículo se ha ingresado más dinero? Responde solo con su nombre.", *uno(v[-1][1], [c for _, c in v])


# --- Mapas de texto ---

def _mapa(z, n):
    """Un mapa al azar y los pasos del camino más corto; 0 si no hay camino o si va en línea recta."""
    g = [["#" if z.moneda(3, 10) else "." for _ in range(n)] for _ in range(n)]
    (a, b), (c, d) = z.muestra([(i, j) for i in range(n) for j in range(n)], 2)
    g[a][b], g[c][d] = "S", "M"
    vistos, cola = {(a, b): 0}, deque([(a, b)])
    while cola:
        i, j = cola.popleft()
        for p, q in ((i + 1, j), (i - 1, j), (i, j + 1), (i, j - 1)):
            if 0 <= p < n and 0 <= q < n and g[p][q] != "#" and (p, q) not in vistos:
                vistos[p, q] = vistos[i, j] + 1
                cola.append((p, q))
    r = vistos.get((c, d), 0)
    return g, 0 if r <= abs(a - c) + abs(b - d) else r


@tipo("mapa.camino", "espacio", "mapa", dificil=True)
def _(z):
    n = segun(z, 4, 5, 7)
    quiero = z.entero(n, 2 * n)  # para que no salga casi siempre el mismo número
    for _ in range(600):
        g, r = _mapa(z, n)
        if r == quiero:
            return "\n".join(" ".join(f) for f in g) + "\n\nEn este mapa, S es la salida, M la meta, # una pared y . un sitio libre. Se avanza de casilla en casilla hacia arriba, abajo, izquierda o derecha. ¿Cuántos pasos tiene el camino más corto de S a M?", *numero(r)
    raise Repetir


@tipo("mapa.donde_acabo", "espacio", "mapa")
def _(z):
    x = v = 0
    dx, dv, ps = 0, 1, []
    for i in range(segun(z, 4, 7, 11)):
        if i and z.moneda(2, 3):
            der = z.moneda()
            dx, dv = (dv, -dx) if der else (-dv, dx)
            ps.append("gira a la " + ("derecha" if der else "izquierda"))
        n = z.entero(1, 9)
        x, v = x + dx * n, v + dv * n
        ps.append(f"avanza {n}")
    return f"Un robot está en el punto (0, 0) mirando hacia arriba. Hace esto: {', '.join(ps)}. Arriba suma en el segundo número y derecha, en el primero. ¿En qué punto acaba? Escríbelo como (x, y).", "lista/1", {"respuesta": [x, v]}


@tipo("mapa.butacas", "espacio", "mapa")
def _(z):
    n, m, k = segun(z, 5, 7, 9), segun(z, 9, 12, 15), segun(z, 3, 3, 4)
    fs = ["".join("." if z.moneda(9, 20) else "X" for _ in range(m)) for _ in range(n)]
    ok = [i for i, f in enumerate(fs) if "." * k in f]
    if len(ok) != 1:
        raise Repetir
    return "\n".join(f"{chr(65 + i)}: {' '.join(f)}" for i, f in enumerate(fs)) + f"\n\nEs el plano de un cine: X es una butaca ocupada y el punto, una libre. Somos {k} y queremos sentarnos juntos, en butacas seguidas. ¿Qué fila tiene sitio? Responde solo con la letra.", *uno(chr(65 + ok[0]), [chr(65 + i) for i in range(n)])


# --- Instrucciones que se pueden comprobar ---

TEMAS = ["el mar", "la lluvia", "un viaje en tren", "la cocina", "un perro", "la montaña", "una biblioteca", "un mercado", "el invierno", "un faro", "el fútbol", "la primavera", "un hospital", "una fiesta", "el campo", "un vecino", "la música", "un barco",
         "el trabajo", "una escuela", "la noche", "un huerto", "el autobús", "una tormenta"]
# La versión 1 es la que se midió en las tarjetas el 30-12-2026. La 2 hace las mismas preguntas con más temas y palabras, para que haya de sobra en varios exámenes.
MAS_TEMAS = ["una estación", "el desierto", "un puente", "la nieve", "un taller", "una abuela", "el desayuno", "un teatro", "la radio", "un río", "una mudanza", "el verano", "un gato", "una carta", "la luna", "un museo", "el pan", "una bicicleta", "un cumpleaños", "la plaza", "un volcán",
             "una isla", "el silencio", "un parque", "la vendimia", "un reloj", "una cometa", "el otoño", "un circo", "una granja", "el sueño", "un castillo", "la costura", "un médico", "una lavandería", "el correo", "un ascensor", "la niebla", "un pescador", "una feria", "el ajedrez", "un pozo",
             "la peluquería", "un incendio", "una excursión", "el dentista", "un espejo", "la cosecha"]
ACROSTICOS = "SOL MAR RIO PAN LUZ TREN GATO LUNA CASA FARO PLAYA NIEVE CAMPO LIBRO BARCO PLAZA NOCHE MONTE FIESTA AMIGO BOSQUE VERANO CAMINO ABUELA COCINA PUERTO".split()
MAS_ACROSTICOS = """PERRO MESA SILLA PUERTA CALLE PUEBLO CIUDAD LLUVIA VIENTO TIERRA CIELO FUEGO AGUA ARBOL HOJA FLOR FRUTA LECHE QUESO SOPA PLATO VASO CARTA RADIO MUSICA BAILE TEATRO CINE MUSEO PUENTE TORRE RELOJ MAPA BARRIO TIENDA MERCADO ESCUELA MAESTRA
PIEDRA ARENA ISLA COSTA VALLE CUEVA NUBE TRUENO HIELO OTOLO INVIERNO MANTA CAMA SUELO PARED TECHO JARDIN HUERTO TRIGO UVA PERA TOMATE PATATA CEBOLLA ACEITE TREBOL ZORRO LOBO OVEJA CABRA VACA PATO GALLO ABEJA HORMIGA PEZ BALLENA DELFIN BOTELLA CUCHARA TIJERA PAPEL LAPIZ
PINTURA MADERA HIERRO MOTOR RUEDA COCHE AVION MALETA VIAJE HOTEL""".replace("OTOLO ", "").split()
PALABRAS = ["camino", "ventana", "silencio", "puente", "domingo", "sombra", "cuaderno", "mañana", "vecino", "reloj"]


@tipo("instrucciones.palabras_justas", "instrucciones", "instrucciones", dificil=True)
def _(z):
    n, w = z.entero(*segun(z, (6, 9), (10, 14), (15, 22))), z.muestra(PALABRAS, segun(z, 1, 2, 3))
    return f"Escribe una frase sobre {z.elegir(temas(z))} que tenga exactamente {n} palabras e incluya {y(f'«{x}»' for x in w)}. Responde solo con la frase.", "condiciones/1", {"palabras": [n, n], "contiene": w, "lineas": [1, 1]}


@tipo("instrucciones.sin_letra", "instrucciones", "instrucciones", dificil=True)
def _(z):
    a, l = segun(z, 5, 8, 12), z.elegir(segun(z, "bfghvz", "mpqud", "nrcst"))
    return f"Escribe una frase de {a} palabras o más sobre {z.elegir(temas(z))} sin usar ni una vez la letra «{l}». Responde solo con la frase.", "condiciones/1", {"palabras": [a, 60], "sin_letras": l, "lineas": [1, 2]}


@tipo("instrucciones.lista_ordenada", "instrucciones", "instrucciones")
def _(z):
    if z.version == 1:
        n, l, k = z.entero(*segun(z, (4, 6), (6, 9), (9, 13))), z.elegir("abcdefglmprst"), z.entero(*segun(z, (3, 5), (4, 6), (5, 7)))
    else:
        n, l, k = z.entero(*segun(z, (4, 7), (6, 10), (9, 14))), z.elegir("abcdefghilmnoprstv"), z.entero(*segun(z, (3, 6), (4, 7), (5, 8)))
    return f"Escribe {n} palabras distintas, de {k} letras o más, que empiecen por «{l}». Ponlas en orden alfabético y separadas por comas. Responde solo con la lista.", "condiciones/1", {"elementos": n, "empiezan": l, "alfabetico": True, "letras_minimas": k}


@tipo("instrucciones.acrostico", "instrucciones", "instrucciones")
def _(z):
    w = z.elegir(ACROSTICOS if z.version == 1 else ACROSTICOS + MAS_ACROSTICOS)
    a = z.entero(*segun(z, (9, 11), (7, 8), (5, 6)))
    return f"Escribe un acróstico con la palabra {w}: una línea por letra, cada una empieza por su letra y tiene como mucho {a} palabras. Responde solo con las líneas.", "condiciones/1", {"iniciales": w, "palabras_por_linea": [1, a]}


@tipo("instrucciones.frases_y_final", "instrucciones", "instrucciones")
def _(z):
    k, fin, no = segun(z, 2, 3, 4), z.elegir(["Y eso es todo.", "Hasta mañana.", "Gracias por leer."]), z.muestra(["muy", "también", "además", "que", "para", "como"], segun(z, 1, 2, 3))
    return f"Describe {z.elegir(temas(z))} en exactamente {k + 1} frases. La última tiene que ser «{fin}» y no puedes usar {y(f'«{x}»' for x in no)}. Responde solo con el texto.", "condiciones/1", {"frases": k + 1, "acaba": fin, "sin_palabras": no}


# --- Planes con restricciones ---

@tipo("plan.hueco_comun", "planes", "plan")
def _(z):
    gente, d = z.muestra(NOMBRES, segun(z, 2, 3, 4)), 30 * z.entero(1, 3)
    ocup = {p: sorted((s := 540 + 30 * i, s + 30 * z.entero(1, segun(z, 5, 4, 4))) for i in z.muestra(range(16), segun(z, 2, 3, 3))) for p in gente}
    ocup = {p: _juntas(xs) for p, xs in ocup.items()}
    libre = [m for m in range(540, 1081 - d, 30) if all(m + d <= a or m >= b for xs in ocup.values() for a, b in xs)]
    if not libre or libre[0] == 540:
        raise Repetir
    return ("\n".join(f"{p} está ocupado o ocupada de {y(f'{hm(a)} a {hm(b)}' for a, b in xs)}." for p, xs in ocup.items()).replace(" ocupado o ocupada", " con reuniones")
            + f"\n\nTrabajan de 09:00 a 18:00 y tienen que verse todos durante {d} minutos seguidos. ¿A qué hora puede empezar la reunión, lo antes posible?"), "hora/1", {"respuesta": hm(libre[0])}


def _juntas(xs):
    r = []
    for a, b in sorted(xs):
        if r and a <= r[-1][1]:
            r[-1] = (r[-1][0], max(b, r[-1][1]))
        else:
            r.append((a, b))
    return r


TAREAS = ["pintar", "lijar", "medir", "limpiar", "montar", "revisar", "barnizar", "cortar"]


def _antes(z, n, k):
    xs = z.muestra(TAREAS, n)
    todas = list(itertools.combinations(xs, 2))
    return xs, z.muestra(todas, min(k, len(todas)))


@tipo("plan.orden_valido", "planes", "plan")
def _(z):
    xs, rs = _antes(z, *segun(z, (4, 3), (6, 6), (8, 11)))
    return f"Tengo que hacer estas tareas: {y(z.mezclar(xs))}. Reglas:\n" + "\n".join(f"- {b} va después de {a}." for a, b in z.mezclar(rs)) + "\n\nDame un orden que cumpla todas las reglas, con las tareas separadas por comas.", "orden/1", {"elementos": sorted(xs), "antes": [list(r) for r in rs], "respuesta": xs}


@tipo("plan.tiempo_minimo", "planes", "plan", dificil=True)
def _(z):
    xs, rs = _antes(z, *segun(z, (4, 3), (6, 6), (8, 10)))
    d, fin = {x: 5 * z.entero(2, 12) for x in xs}, {}
    for x in xs:
        fin[x] = d[x] + max([fin[a] for a, b in rs if b == x], default=0)
    return (f"Tareas y lo que se tarda en cada una: {y(f'{x} ({d[x]} min)' for x in z.mezclar(xs))}.\n" + "\n".join(f"- Para empezar a {b} hay que haber acabado de {a}." for a, b in z.mezclar(rs))
            + "\n\nSomos muchos y podemos hacer varias tareas a la vez. ¿Cuántos minutos hacen falta como mínimo para acabarlas todas?"), *numero(max(fin.values()))


@tipo("plan.presupuesto", "planes", "plan", dificil=True)
def _(z):
    xs = [(c, z.entero(5, 40), z.entero(1, 9)) for c in z.muestra(COSAS, segun(z, 4, 5, 7))]
    b = sum(p for _, p, _ in xs) * z.entero(35, 60) // 100
    mejor = max((sum(v for _, _, v in s), -sum(p for _, p, _ in s)) for k in range(len(xs) + 1) for s in itertools.combinations(xs, k) if sum(p for _, p, _ in s) <= b)[0]
    return f"{filas(['Artículo', 'Precio (€)', 'Utilidad'], xs)}\n\nTengo {b} € y puedo comprar como mucho uno de cada. ¿Cuál es la mayor utilidad total que puedo conseguir sin pasarme del dinero?", *numero(mejor)


# --- Lógica con personajes ---

@tipo("logica.cola", "logica", "logica", dificil=True)
def _(z):
    n = segun(z, 4, 5, 6)
    xs = z.muestra(NOMBRES, n)
    pos = {x: i for i, x in enumerate(xs)}
    ps = []
    for a, b in itertools.permutations(xs, 2):
        if pos[a] + 1 == pos[b]:
            ps.append((f"{a} está justo delante de {b}.", lambda q, a=a, b=b: q[a] + 1 == q[b]))
        elif pos[a] < pos[b]:
            ps.append((f"{a} está más adelante que {b}.", lambda q, a=a, b=b: q[a] < q[b]))
    ps += [(f"{a} no es ni la primera persona ni la última.", lambda q, a=a: 0 < q[a] < n - 1) for a in xs[1:-1]]
    ps, dichas, quedan = z.mezclar(ps), [], [dict(zip(p, range(n))) for p in itertools.permutations(xs)]
    for t, f in ps:
        if len(q := [m for m in quedan if f(m)]) < len(quedan):
            dichas, quedan = dichas + [t], q
        if len(quedan) == 1:
            break
    k = z.entero(1, n)
    return f"Hay {n} personas en una cola: {y(sorted(xs))}.\n" + "\n".join(f"- {t}" for t in dichas) + f"\n\n¿Quién ocupa el puesto {k}, contando desde delante?", *uno(xs[k - 1], xs)


@tipo("logica.mentirosos", "logica", "logica")
def _(z):
    xs = z.muestra(NOMBRES, segun(z, 4, 6, 9))
    verdad = [z.moneda()]
    ls = [f"{xs[0]} {'dice la verdad' if verdad[0] else 'miente'}."]
    for a, b in zip(xs, xs[1:]):
        dice = z.moneda()
        verdad.append(dice == verdad[-1])
        ls.append(f"{b} dice que {a} {'dice la verdad' if dice else 'miente'}.")
    return "Cada persona dice siempre la verdad o miente siempre.\n" + "\n".join(ls) + "\n\n¿Cuántas personas mienten?", *numero(verdad.count(False))


@tipo("logica.quien_tiene", "logica", "logica", dificil=True)
def _(z):
    n = segun(z, 3, 4, 4)
    xs, cosas = z.muestra(NOMBRES, n), [z.muestra(["un gato", "un perro", "un loro", "un pez"], n), z.muestra(["té", "café", "zumo", "agua"], n)]
    pistas = []
    for i in range(n):
        for k in (0, 1):
            pistas += [(f"{xs[j]} no {'tiene ' + cosas[0][i] if not k else 'bebe ' + cosas[1][i]}.", lambda p, q, i=i, j=j, k=k: (p, q)[k][j] != i) for j in range(n) if j != i]
        pistas.append((f"Quien tiene {cosas[0][i]} bebe {cosas[1][i]}.", lambda p, q, i=i: p.index(i) == q.index(i)))
    mundos = [(p, q) for p in itertools.permutations(range(n)) for q in itertools.permutations(range(n))]
    dichas = []
    for t, f in z.mezclar(pistas):
        if len(m := [w for w in mundos if f(*w)]) < len(mundos):
            dichas, mundos = dichas + [t], m
        if len(mundos) == 1:
            break
    k, i = z.entero(0, 1), z.entero(0, n - 1)
    return f"{y(sorted(xs))} tienen cada uno un animal distinto ({y(sorted(cosas[0]))}) y beben cosas distintas ({y(sorted(cosas[1]))}).\n" + "\n".join(f"- {t}" for t in dichas) + f"\n\n¿Quién {'tiene ' + cosas[0][i] if not k else 'bebe ' + cosas[1][i]}?", *uno(xs[i], xs)


# --- Convertir y estimar ---

@tipo("convertir.receta", "cantidades", "convertir")
def _(z):
    a, b = z.elegir([(4, 6), (4, 10), (6, 9), (8, 12), (6, 15), (8, 20), (4, 14)][: segun(z, 3, 5, 7)])
    ing = z.muestra([("harina", "g", "kg"), ("leche", "ml", "litros"), ("azúcar", "g", "kg"), ("caldo", "ml", "litros"), ("arroz", "g", "kg")], segun(z, 2, 3, 4))
    q = {n: 2 * a * z.entero(8, 60) for n, _, _ in ing}
    n, u, gu = z.elegir(ing)
    return f"Una receta para {a} personas lleva {y(f'{q[m]} {v} de {m}' for m, v, _ in ing)}. La quiero hacer para {b} personas. ¿Cuántos {gu} de {n} necesito?", *numero(Fraction(q[n] * b, a * 1000), "0.0005")


@tipo("convertir.cajas", "cantidades", "convertir")
def _(z):
    c, p, n = z.entero(6, 24), z.entero(8, 40), z.entero(*segun(z, (300, 1500), (2000, 9000), (15000, 90000)))
    r = -(-(-(-n // c)) // p)
    if n % c == 0 or r < 2:
        raise Repetir
    return f"Hay que enviar {n:,} botellas. En cada caja caben {c} y en cada palé, {p} cajas. ¿Cuántos palés hacen falta para llevarlas todas?".replace(",", ".", 1) if n >= 1000 else f"Hay que enviar {n} botellas. En cada caja caben {c} y en cada palé, {p} cajas. ¿Cuántos palés hacen falta para llevarlas todas?", *numero(r)


@tipo("convertir.ritmo", "cantidades", "convertir", dificil=True)
def _(z):
    s1, s2, d1, d2, para = 5 * z.entero(50, 85), 5 * z.entero(50, 85), z.entero(3, 14), z.entero(3, 14), z.entero(2, 14)
    m = lambda s: f"{s // 60} minutos" + (f" y {s % 60} segundos" if s % 60 else "")
    t = s1 * d1 + 60 * para + (s2 * d2 if z.nivel > 1 else 0)
    if s1 == s2:
        raise Repetir
    r = f"Corro {d1} km a {m(s1)} por kilómetro" + (f", paro {para} minutos y después corro otros {d2} km a {m(s2)} por kilómetro." if z.nivel > 1 else f" y paro {para} minutos a mitad de camino.")
    hora = lambda x: f"{x // 3600:02d}:{x // 60 % 60:02d}:{x % 60:02d}"
    if z.nivel == 3:
        fin = 60 * z.entero(700, 1100)
        return r + f" Quiero llegar justo a las {hora(fin)}. ¿A qué hora tengo que salir? Escribe la hora con segundos (HH:MM:SS).", "reloj/1", {"respuesta": hora(fin - t)}
    return r + " Si salgo a las 09:00:00, ¿a qué hora llego? Escribe la hora con segundos (HH:MM:SS).", "reloj/1", {"respuesta": hora(9 * 3600 + t)}


# --- Leer código corto (lo ha hecho un programa; aquí no se ejecuta nada de un modelo) ---

@tipo("codigo.que_imprime", "codigo", "codigo")
def _(z):
    n, a, m, k = z.entero(*segun(z, (4, 6), (7, 10), (11, 16))), z.entero(2, 6), z.entero(2, 5), z.entero(1, 9)
    s = k
    for i in range(1, n + 1):
        s = s + i * a if i % m == 0 else s - i if z.nivel > 1 else s + 1
    return f"¿Qué imprime este programa?\n\n```python\ns = {k}\nfor i in range(1, {n + 1}):\n    if i % {m} == 0:\n        s = s + i * {a}\n    else:\n        s = s {'- i' if z.nivel > 1 else '+ 1'}\nprint(s)\n```", *numero(s)


@tipo("codigo.lista_final", "codigo", "codigo")
def _(z):
    l = [z.entero(1, 30) for _ in range(segun(z, 4, 5, 6))]
    r, ps = list(l), []
    for _ in range(segun(z, 3, 5, 8)):
        op = z.entero(0, 5)
        if op == 0:
            v = z.entero(1, 30)
            r.append(v)
            ps.append(f"x.append({v})")
        elif op == 1 and len(r) > 2:
            i = z.entero(0, len(r) - 1)
            r.pop(i)
            ps.append(f"x.pop({i})")
        elif op == 2:
            r.reverse()
            ps.append("x.reverse()")
        elif op == 3:
            i, j = z.muestra(range(len(r)), 2)
            r[i], r[j] = r[j], r[i]
            ps.append(f"x[{i}], x[{j}] = x[{j}], x[{i}]")
        elif op == 4:
            r = r[1:] + r[:1]
            ps.append("x = x[1:] + x[:1]")
        else:
            i, v = z.entero(0, len(r) - 1), z.entero(1, 30)
            r.insert(i, v)
            ps.append(f"x.insert({i}, {v})")
    return "¿Qué imprime este programa? Responde solo con la lista.\n\n```python\nx = " + str(l) + "\n" + "\n".join(ps) + "\nprint(x)\n```", "lista/1", {"respuesta": r}


@tipo("codigo.cuantas_veces", "codigo", "codigo", dificil=True)
def _(z):
    a, b, m, p = z.entero(*segun(z, (3, 5), (5, 8), (8, 12))), z.entero(*segun(z, (3, 5), (5, 8), (8, 12))), z.entero(3, 5), z.entero(1, 3)
    q = z.entero(0, m - 1)
    r = sum((p * i + j) % m == q for i in range(a) for j in range(i, b))
    if r < 2:
        raise Repetir
    return f"¿Cuántas veces escribe «hola» este programa?\n\n```python\nfor i in range({a}):\n    for j in range(i, {b}):\n        if ({f'{p} * ' if p > 1 else ''}i + j) % {m} == {q}:\n            print(\"hola\")\n```", *numero(r)


# --- Calendario ---

@tipo("calendario.dia_semana", "fechas", "calendario")
def _(z):
    a = dt.date(2026, 1, 1) + dt.timedelta(z.entero(0, 700))
    b = a + dt.timedelta(z.entero(*segun(z, (10, 35), (45, 150), (200, 400))))
    return f"El {fecha(a)} es {DIAS[a.weekday()]}. ¿Qué día de la semana es el {fecha(b)}?", *uno(DIAS[b.weekday()], DIAS)


@tipo("calendario.dias_habiles", "fechas", "calendario", dificil=True)
def _(z):
    a, n = dt.date(2026, 1, 1) + dt.timedelta(z.entero(0, 700)), z.entero(*segun(z, (4, 8), (9, 15), (16, 25)))
    if a.weekday() > 4:
        raise Repetir
    fiestas = sorted(d for d in (a + dt.timedelta(k) for k in z.muestra(range(2, n + 6), segun(z, 0, 1, 2))) if d.weekday() < 5)
    d, k = a, n
    while k:
        d += dt.timedelta(1)
        k -= d.weekday() < 5 and d not in fiestas
    if z.nivel > 1 and not fiestas:
        raise Repetir
    return (f"Entrego un papel el {fecha(a, True)}. Tardan {n} días hábiles en contestar, contando desde el día siguiente. Son hábiles de lunes a viernes" + (f", salvo {y('el ' + fecha(f) for f in fiestas)}, que es fiesta" if len(fiestas) == 1 else f", salvo {y('el ' + fecha(f) for f in fiestas)}, que son fiesta" if fiestas else "")
            + ". ¿Qué fecha es el último día del plazo?"), "fecha/1", {"respuesta": d.isoformat()}


@tipo("calendario.dias_entre", "fechas", "calendario")
def _(z):
    a = dt.date(2026, 1, 1) + dt.timedelta(z.entero(0, 700))
    b = a + dt.timedelta(z.entero(*segun(z, (20, 60), (70, 200), (250, 700))))
    return f"¿Cuántos días pasan del {fecha(a)} al {fecha(b)}?", *numero((b - a).days)


# --- Dinero en varios pasos ---

@tipo("dinero.cuentas_del_viaje", "dinero", "dinero")
def _(z):
    g = z.muestra(NOMBRES, segun(z, 3, 4, 5))
    pagos = [[z.elegir(g), c, 100 * z.entero(9, 90), ""] for c in z.muestra(["la gasolina", "la cena", "las entradas", "el hotel", "la compra", "el taxi", "el desayuno"], segun(z, 4, 5, 7))]
    for x in z.muestra(pagos, segun(z, 0, 1, 2)):  # alguien no participa en este gasto
        x[3] = z.elegir([p for p in g if p != x[0]])
    q = z.elegir(g)
    toca = sum(Fraction(p, len(g) - bool(no)) for _, _, p, no in pagos if no != q)
    falta = toca - sum(p for a, _, p, _ in pagos if a == q)
    if falta.denominator != 1 or falta <= 0:
        raise Repetir
    return (f"En un viaje de {len(g)} amigos ({y(g)}) se pagó así:\n" + "\n".join(f"- {a} pagó {c}: {euros(p)}" + (f" ({no} no participó en este gasto)" if no else "") for a, c, p, no in pagos)
            + f"\n\nCada gasto se reparte a partes iguales entre {'todos' if z.nivel == 1 else 'quienes participaron en él'}. ¿Cuánto le falta por poner a {q}?"), *numero(falta / 100, "0.005")


@tipo("dinero.precio_de_antes", "dinero", "dinero", dificil=True)
def _(z):
    p, d = 10 * z.entero(*segun(z, (5, 40), (8, 60), (8, 90))), z.muestra([10, 20, 25, 30, 40, 50], segun(z, 1, 2, 2))
    r = Fraction(100 * p)
    for x in d:
        r = r * (100 - x) / 100
    extra = 100 * z.entero(3, 9) if z.nivel == 3 else 0
    if r.denominator != 1:
        raise Repetir
    return f"Compré un abrigo con un {d[0]} % de descuento" + (f" y, sobre ese precio, otro {d[1]} % más" if len(d) > 1 else "") + (f". También pagué {euros(extra)} de envío" if extra else "") + f". En total pagué {euros(int(r) + extra)}. ¿Cuánto costaba el abrigo antes de las rebajas?", *numero(p, "0.005")


@tipo("dinero.mejor_oferta", "dinero", "dinero")
def _(z):
    def oferta():
        g, q = 50 * z.entero(4, 30), z.entero(0, segun(z, 0, 2, 3))
        p = 5 * (g * z.entero(90, 150) // 500)
        n, t = {0: (1, ""), 1: (3, ", y en la compra de 3 solo pagas 2"), 2: (2, ", y la segunda unidad va a mitad de precio"), 3: (1, ", y te descuentan un 20 % en caja")}[q]
        coste = {0: Fraction(p), 1: Fraction(2 * p), 2: Fraction(3 * p, 2), 3: Fraction(4 * p, 5)}[q]
        return coste / (n * g), f"paquete de {g} g a {euros(p)}{t}"
    xs = [oferta() for _ in range(segun(z, 3, 4, 5))]
    o = sorted(x[0] for x in xs)
    if o[1] / o[0] < Fraction(103, 100):
        raise Repetir
    return "El mismo café, en varias tiendas:\n" + "\n".join(f"{chr(65 + i)}) {t}" for i, (_, t) in enumerate(xs)) + "\n\nPuedo comprar todas las unidades que hagan falta. ¿Dónde sale más barato el kilo? Responde solo con la letra.", *uno(chr(65 + min(range(len(xs)), key=lambda i: xs[i][0])), [chr(65 + i) for i in range(len(xs))])


@tipo("dinero.meses_ahorro", "dinero", "dinero")
def _(z):
    meta, a, s = 50 * z.entero(*segun(z, (8, 20), (20, 50), (50, 120))), 10 * z.entero(3, 9), 5 * z.entero(*segun(z, (0, 0), (1, 4), (1, 5)))
    t, n, c = 0, 0, a
    while t < meta:
        n += 1
        t, c = t + c, c + s
        if z.nivel == 3 and n % 6 == 0:
            t -= 100
    return f"Quiero juntar {f'{meta // 1000}.{meta % 1000:03d}' if meta > 999 else meta} €. El primer mes guardo {a} €" + (f" y cada mes, {s} € más que el anterior" if s else " y cada mes lo mismo") + (". Cada seis meses gasto 100 € de lo ahorrado." if z.nivel == 3 else ".") + " ¿Cuántos meses tardo?", *numero(n)


# --- Contradicciones ---

@tipo("contradiccion.frase_falsa", "comprobar", "contradiccion")
def _(z):
    xs = [[c, z.entero(10, 99), z.entero(10, 99)] for c in z.muestra(COSAS, segun(z, 4, 6, 8))]
    def dicho(cierta):
        a, b = z.muestra(xs, 2)
        k = z.entero(0, 3)
        if k == 0:
            v = a[1] + (0 if cierta else z.elegir([-2, -1, 1, 2]))
            return f"En enero se vendieron {v} {a[0]}."
        if k == 1:
            s = a[2] > b[2]
            if a[2] == b[2]:
                raise Repetir
            return f"En febrero se vendieron más {a[0] if s == cierta else b[0]} que {b[0] if s == cierta else a[0]}."
        if k == 2:
            s = a[2] > a[1]
            if a[1] == a[2]:
                raise Repetir
            return f"Las ventas de {a[0]} {'subieron' if s == cierta else 'bajaron'} de enero a febrero."
        v = a[1] + a[2] + (0 if cierta else z.elegir([-10, 10, 1, -1]))
        return f"Entre los dos meses se vendieron {v} {a[0]}."
    n = segun(z, 4, 6, 9)
    mal = z.entero(0, n - 1)
    ds = [dicho(i != mal) for i in range(n)]
    if len(set(ds)) < n:
        raise Repetir
    return f"{filas(['Artículo', 'Enero', 'Febrero'], xs)}\n\n" + "\n".join(f"{i + 1}. {d}" for i, d in enumerate(ds)) + "\n\nUna de estas frases no cuadra con la tabla. ¿Cuál? Responde solo con su número.", *numero(mal + 1)


@tipo("contradiccion.pareja", "comprobar", "contradiccion", dificil=True)
def _(z):
    h, p, k, g = z.entero(9, 12), z.entero(2, 9), z.entero(20, 60), z.elegir(NOMBRES)
    fs = [f"La visita empieza a las {h}:00.", f"La entrada cuesta {p} euros.", f"Caben {k} personas en cada grupo.", f"La guía se llama {g}.", "Los niños menores de 6 años no pagan.", "No se permite entrar con comida.",
          f"El recorrido dura {60 + 15 * z.entero(0, 3)} minutos.", "Se puede ir con perro.", "El aparcamiento es gratis.", "Hay que reservar por teléfono."]
    malas = [(1, f"Una familia de dos adultos paga {2 * p + z.elegir([1, 2, 3])} euros por las entradas."), (0, f"Quien llegue a las {h - 1}:45 llega tarde a la visita."), (2, f"Un grupo de {k + z.entero(1, 9)} personas puede hacer la visita junto."), (4, "Una niña de 4 años paga media entrada."), (7, "Los animales se quedan fuera.")]
    i, mala = z.elegir(malas)
    otras = z.muestra([f for j, f in enumerate(fs) if j != i], segun(z, 4, 6, 8))
    ls = z.mezclar([fs[i], mala, *otras])
    return "Aviso de un museo:\n" + "\n".join(f"{n + 1}. {l}" for n, l in enumerate(ls)) + "\n\nDos de estas frases se contradicen. ¿Cuáles? Responde solo con los dos números.", "pareja/1", {"respuesta": sorted([ls.index(fs[i]) + 1, ls.index(mala) + 1])}


# --- Leer un aviso y quedarse con los datos buenos ---

SITIOS = ["la biblioteca", "el gimnasio", "la sala 3", "el patio", "el comedor", "la sala 7"]


@tipo("lectura.cambios_de_plan", "lectura", "lectura")
def _(z):
    v = {"dia": z.elegir(DIAS), "hora": hm(30 * z.entero(18, 40)), "lugar": z.elegir(SITIOS), "personas": z.entero(5, 40)}
    ls = [f"La reunión es el {v['dia']} a las {v['hora']} en {v['lugar']}. Seremos {v['personas']}."]
    for _ in range(segun(z, 2, 4, 6)):
        k = z.elegir(["dia", "hora", "lugar", "personas", "media"])
        q = z.elegir(NOMBRES)
        if k == "dia":
            v[k] = z.elegir([d for d in DIAS if d != v[k]])
            ls.append(f"{q}: ese día no puedo. La pasamos al {v[k]}, a la misma hora.")
        elif k == "hora":
            v[k] = hm(30 * z.entero(18, 40))
            ls.append(f"{q}: mejor a las {v[k]}.")
        elif k == "lugar":
            v[k] = z.elegir([s for s in SITIOS if s != v[k]])
            ls.append(f"{q}: {'ese sitio está cerrado, así que' if z.moneda() else 'al final'} será en {v[k]}.")
        elif k == "personas":
            n = z.entero(1, 4)
            sube = z.moneda() or v[k] <= n
            v[k] += n if sube else -n
            ls.append(f"{q}: " + (f"se apuntan {n} más." if sube else f"fallan {n}.") if n > 1 else f"{q}: " + ("se apunta una persona más." if sube else "falla una persona."))
        else:
            h = int(v["hora"][:2]) * 60 + int(v["hora"][3:]) + 30
            v["hora"] = hm(h)
            ls.append(f"{q}: llego justo, ¿la retrasamos media hora? Vale, hecho.")
    return "\n".join(ls) + "\n\nDespués de todos los cambios, ¿cómo queda? Responde solo con un JSON con las claves dia, hora, lugar y personas.", "json/1", {"respuesta": {k: str(x) for k, x in v.items()}, "sin_articulos": True}


@tipo("lectura.quien_lo_tiene", "lectura", "lectura")
def _(z):
    g, cosas = z.muestra(NOMBRES, segun(z, 3, 4, 5)), z.muestra(["libro", "paraguas", "móvil", "balón"], segun(z, 2, 3, 3))
    d = {c: z.elegir(g) for c in cosas}
    ls = [f"Al principio, {y(f'{p} tiene el {c}' for c, p in d.items())}."]
    for _ in range(segun(z, 4, 7, 11)):
        c = z.elegir(cosas)
        b = z.elegir([x for x in g if x != d[c]])
        ls.append(z.elegir([f"{d[c]} le presta el {c} a {b}.", f"{b} le pide el {c} a {d[c]}, que se lo da."]) if z.moneda(4, 5) else f"{b} le pide el {c} a {d[c]}, pero no se lo da.")
        if "pero" not in ls[-1]:
            d[c] = b
    q = z.elegir(cosas)
    return " ".join(ls) + f"\n\n¿Quién tiene el {q} al final? Responde solo con el nombre.", *uno(d[q], g)


@tipo("lectura.una_linea", "lectura", "lectura", dificil=True)
def _(z):
    n = segun(z, 1, 2, 4)
    g, fs, cs = z.muestra(NOMBRES, n + 1), z.distintos(n, 0, 700), z.distintos(n, 400, 90000)
    avisos = [(a, dt.date(2026, 1, 1) + dt.timedelta(f), 5 * c) for a, f, c in zip(g, fs, cs)]
    extra = [f"El aviso anterior era del {fecha(dt.date(2025, 1, 1) + dt.timedelta(z.entero(0, 300)))}.", f"Lo firma {g[n]}.", f"Los gastos de envío son {euros(5 * z.entero(20, 180))} y van aparte.", f"El expediente tiene {z.entero(50, 99)} páginas.", f"Se puede recurrir en {z.entero(10, 30)} días."]
    a, f, c = min(avisos, key=lambda x: x[1]) if z.nivel < 3 else max(avisos, key=lambda x: x[2])
    cual = "" if n == 1 else " Haz solo la de quien tiene que pagar antes." if z.nivel == 2 else " Haz solo la de quien tiene que pagar más dinero."
    return (" ".join(z.mezclar([*(f"Se informa a {a_} de que debe pagar {euros(c_)} antes del {fecha(f_, True)}." for a_, f_, c_ in avisos), *z.muestra(extra, segun(z, 3, 3, 4))]))
            + f"\n\nResume el aviso en una sola línea con este formato exacto: NOMBRE; DD/MM/AAAA; IMPORTE. El nombre es el de quien paga, la fecha es la del límite y el importe va sin puntos de miles y sin símbolo, con coma y dos decimales.{cual} Responde solo con la línea."), "texto/1", {"respuesta": [f"{a}{s}{f:%d/%m/%Y}{s}{c // 100},{c % 100:02d}" for s in ("; ", ";")], "mayusculas": False, "puntuacion": False}


# --- Seguir lo que va cambiando ---

@tipo("seguimiento.intercambios", "seguimiento", "seguimiento")
def _(z):
    g = z.muestra(NOMBRES, segun(z, 3, 4, 5))
    col = z.muestra(["roja", "azul", "verde", "negra", "blanca", "amarilla"], len(g))
    d, ls = dict(zip(g, col)), []
    for _ in range(segun(z, 3, 5, 8)):
        a, b = z.muestra(g, 2)
        d[a], d[b] = d[b], d[a]
        ls.append(f"{a} y {b} se cambian la gorra.")
    q = z.elegir(g)
    return f"{y(f'{p} lleva una gorra {c}' for p, c in zip(g, col))}. {' '.join(ls)}\n\n¿De qué color es la gorra que lleva {q} al final? Responde solo con el color.", *uno(d[q], ["roja/rojo", "azul", "verde", "negra/negro", "blanca/blanco", "amarilla/amarillo"])


@tipo("seguimiento.saldo", "seguimiento", "seguimiento")
def _(z):
    s = 10 * z.entero(10, 60)
    ini, ls, com = s, [], segun(z, 0, 5, 8)
    for _ in range(segun(z, 4, 6, 9)):
        v = 5 * z.entero(2, 50)
        if z.moneda(2, 5):
            s += v
            ls.append(f"ingreso de {v} €")
        else:
            s -= v
            ls.append(f"pago de {v} €")
            if com and s < 100:
                s -= com
    if s < 0:
        raise Repetir
    return f"Una cuenta empieza con {ini} €. Movimientos, por orden: {', '.join(ls)}." + (f" Cada vez que un pago deja menos de 100 €, el banco cobra {com} € en ese momento." if com else "") + " ¿Cuánto dinero queda al final?", *numero(s)


@tipo("seguimiento.habitaciones", "seguimiento", "seguimiento", dificil=True)
def _(z):
    g, h = z.muestra(NOMBRES, segun(z, 4, 6, 8)), ["la cocina", "el salón", "el jardín"]
    d, ls = {p: z.elegir(h) for p in g}, []
    ls.append(" ".join(f"{p} está en {c}." for p, c in d.items()))
    for _ in range(segun(z, 3, 5, 8)):
        if z.moneda(1, 4):
            a, b = z.muestra(h, 2)
            if a not in d.values():
                continue
            ls.append(f"Quienes están en {a} se van a {b}.")
            d = {p: b if c == a else c for p, c in d.items()}
        else:
            p = z.elegir(g)
            b = z.elegir([x for x in h if x != d[p]])
            ls.append(f"{p} se va a {b}.")
            d[p] = b
    q = z.elegir(h)
    return " ".join(ls) + f"\n\n¿Cuántas personas hay en {q} al final? Responde solo con el número.", *numero(list(d.values()).count(q))


# --- Aplicar unas normas a un caso ---

@tipo("reglas.tarifa", "normas", "reglas")
def _(z):
    p, joven, mayor, resi = 2 * z.entero(4, 12), z.elegir([25, 50]), z.elegir([25, 50, 75]), z.elegir([1, 2, 3])
    g = [(z.elegir([z.entero(1, 5), z.entero(6, 17), z.entero(18, 64), z.entero(65, 88)]), z.moneda()) for _ in range(segun(z, 2, 4, 6))]
    t = Fraction(0)
    for e, r in g:
        x = Fraction(0) if e < 6 else Fraction(p * (100 - joven), 100) if e < 18 else Fraction(p * (100 - mayor), 100) if e > 64 else Fraction(p)
        t += max(Fraction(0), x - (resi if r and x else 0))
    grupo = z.nivel == 3 and len(g) > 4
    t = t * 9 / 10 if grupo else t
    if (100 * t).denominator != 1:
        raise Repetir
    return (f"Precios de la piscina: la entrada cuesta {p} €. Los menores de 6 años no pagan. De 6 a 17 años hay un {joven} % de descuento y, a partir de 65, un {mayor} %. A quien vive en el pueblo se le quita{'n' if resi > 1 else ''} además {resi} € si tiene que pagar algo."
            + (" Los grupos de 5 personas o más tienen un 10 % de descuento sobre el total." if z.nivel == 3 else "") + f"\n\nVamos {len(g)}: " + y(f"{'una persona de ' if e != 1 else 'un bebé de '}{e} año{'s' if e != 1 else ''} que {'sí' if r else 'no'} vive en el pueblo" for e, r in g) + ". ¿Cuánto pagamos en total?"), *numero(t, "0.005")


@tipo("reglas.nota_final", "normas", "reglas")
def _(z):
    a, b = z.elegir([(60, 40), (70, 30), (50, 50), (40, 60)]), z.elegir([4, 5])
    ts, ex, faltas = [z.entero(30, 100) for _ in range(segun(z, 3, 4, 5))], z.entero(25, 98), z.entero(0, 6)
    us = sorted(ts)[1:] if z.nivel > 1 else ts
    m = Fraction(sum(us), 10 * len(us))
    r = min(Fraction(4), m * a[1] / 100 + Fraction(ex, 10) * a[0] / 100) if Fraction(ex, 10) < b else m * a[1] / 100 + Fraction(ex, 10) * a[0] / 100
    r -= Fraction(faltas // 2, 4) if z.nivel == 3 else 0
    if (100 * r).denominator != 1 or r < 0:
        raise Repetir
    c = lambda x: f"{x // 10},{x % 10}"
    return (f"Así se calcula la nota de una asignatura: el examen cuenta un {a[0]} % y la media de los trabajos, un {a[1]} %. " + ("El trabajo con peor nota no se tiene en cuenta. " if z.nivel > 1 else "") + f"Si en el examen se saca menos de un {b}, la nota final no puede pasar de 4. "
            + ("Al final se restan 0,25 puntos por cada dos faltas de asistencia completas. " if z.nivel == 3 else "") + f"\n\nTrabajos: {'; '.join(c(t) for t in ts)}. Examen: {c(ex)}." + (f" Faltas: {faltas}." if z.nivel == 3 else "") + " ¿Qué nota final sale?"), *numero(r, "0.006")


# --- Números con palabras ---

_U = "cero uno dos tres cuatro cinco seis siete ocho nueve diez once doce trece catorce quince dieciséis diecisiete dieciocho diecinueve veinte veintiuno veintidós veintitrés veinticuatro veinticinco veintiséis veintisiete veintiocho veintinueve".split()
_D = {3: "treinta", 4: "cuarenta", 5: "cincuenta", 6: "sesenta", 7: "setenta", 8: "ochenta", 9: "noventa"}
_C = {1: "ciento", 2: "doscientos", 3: "trescientos", 4: "cuatrocientos", 5: "quinientos", 6: "seiscientos", 7: "setecientos", 8: "ochocientos", 9: "novecientos"}


def en_letras(n: int) -> str:
    """Número en español, de 0 a 999.999.999. Delante de «mil» y «millones», «uno» se queda en «un»."""
    corta = lambda t: t[:-9] + "veintiún" if t.endswith("veintiuno") else t[:-1] if t.endswith("uno") else t
    if n < 30:
        return _U[n]
    if n < 100:
        return _D[n // 10] + (f" y {_U[n % 10]}" if n % 10 else "")
    if n < 1000:
        return "cien" if n == 100 else _C[n // 100] + (" " + en_letras(n % 100) if n % 100 else "")
    if n < 10**6:
        return ("mil" if n < 2000 else corta(en_letras(n // 1000)) + " mil") + (" " + en_letras(n % 1000) if n % 1000 else "")
    return ("un millón" if n < 2 * 10**6 else corta(en_letras(n // 10**6)) + " millones") + (" " + en_letras(n % 10**6) if n % 10**6 else "")


@tipo("numeros.a_letras", "lengua", "numeros_letras")
def _(z):
    n = z.entero(*segun(z, (1100, 99999), (100001, 999999), (1000001, 99999999)))
    t = en_letras(n)
    return f"Escribe con letras el número {n:,}. Responde solo con el número escrito.".replace(",", "."), "texto/1", {"respuesta": sorted({t, re.sub(r"(millones|millón) ", r"\1, ", t)}), "mayusculas": False, "puntuacion": False}


@tipo("numeros.suma_en_letras", "lengua", "numeros_letras", dificil=True)
def _(z):
    xs = [z.entero(*segun(z, (21, 99), (120, 999), (1100, 9999))) for _ in range(2)]
    return f"Suma {y(en_letras(x) for x in xs)}. Responde solo con el resultado, escrito con letras.", "texto/1", {"respuesta": [en_letras(sum(xs))], "mayusculas": False, "puntuacion": False}


def romano(n: int) -> str:
    r = ""
    for v, s in ((1000, "M"), (900, "CM"), (500, "D"), (400, "CD"), (100, "C"), (90, "XC"), (50, "L"), (40, "XL"), (10, "X"), (9, "IX"), (5, "V"), (4, "IV"), (1, "I")):
        r, n = r + s * (n // v), n % v
    return r


@tipo("numeros.romanos", "lengua", "numeros_letras")
def _(z):
    a, b = (z.entero(*segun(z, (5, 80), (100, 900), (900, 1900))) for _ in range(2))
    return f"¿Cuánto es {romano(a)} + {romano(b)}? Responde solo con el resultado, en números romanos.", "texto/1", {"respuesta": [romano(a + b)], "mayusculas": True, "puntuacion": False}


# --- Contar posibilidades ---

@tipo("conteo.menus", "conteo", "conteo")
def _(z):
    a, b, c = (z.entero(*segun(z, (3, 9), (4, 12), (5, 15))) for _ in range(3))
    q = z.entero(1, c - 1) if z.nivel > 1 else 0
    pan, bebidas = z.nivel == 3, z.entero(2, 6) if z.nivel == 3 else 1
    r = (a * b * c - a * q) * bebidas * (2 if pan else 1)
    return (f"Un menú tiene {a} primeros, {b} segundos" + (f", {c} postres y {bebidas} bebidas." if pan else f" y {c} postres.") + (f" Si pides pescado, que es uno de los segundos, no puedes elegir {q} de los postres." if q > 1 else " Si pides pescado, que es uno de los segundos, no puedes elegir la tarta, que es uno de los postres." if q else "")
            + (" Además puedes pedir pan o no pedirlo." if pan else "") + f" ¿Cuántos menús distintos se pueden pedir, con un plato de cada clase{' y una bebida' if pan else ''}?"), *numero(r)


@tipo("conteo.codigos", "conteo", "conteo", dificil=True)
def _(z):
    ds, k = sorted(z.distintos(segun(z, 4, 5, 6), 0, 9)), segun(z, 2, 3, 4)
    n, m, c = z.entero(2, 8) * 10 ** (k - 1) + 5 * z.entero(0, 10 ** (k - 1) // 5 - 1), z.elegir([3, 4, 5, 9]), z.elegir(ds)
    v = lambda t: int("".join(map(str, t)))
    regla, f = z.elegir([(f"sean mayores que {n}", lambda t: v(t) > n), (f"sean menores que {n}", lambda t: v(t) < n), (f"se puedan dividir exactamente entre {m}", lambda t: v(t) % m == 0), (f"lleven la cifra {c}", lambda t: c in t),
                         (f"sean pares y mayores que {n}", lambda t: v(t) > n and t[-1] % 2 == 0), (f"sean impares y menores que {n}", lambda t: v(t) < n and t[-1] % 2 == 1)])
    r = sum(t[0] != 0 and f(t) for t in itertools.permutations(ds, k))
    if r < 3:
        raise Repetir
    return f"Con las cifras {y(ds)}, sin repetir ninguna, ¿cuántos números de {k} cifras se pueden formar que {regla}?" + (" No pueden empezar por cero." if 0 in ds else ""), *numero(r)


# --- Medidas de sitios ---

@tipo("geometria.baldosas", "espacio", "geometria")
def _(z):
    a, b, l = 10 * z.entero(20, 60), 10 * z.entero(20, 60), z.elegir([20, 25, 40, 50])
    n, caja, precio = -(-a // l) * -(-b // l), z.entero(6, 20), z.entero(9, 39)
    if z.nivel == 1:
        return _baldosas(a, b, l) + " ¿Cuántas baldosas hacen falta?", *numero(n)
    r = -(-n // caja) * precio
    desc = z.nivel == 3 and r > 200
    if z.nivel == 3 and (not desc or r % 10):
        raise Repetir
    return _baldosas(a, b, l) + f" Se venden en cajas de {caja}, que no se pueden abrir, a {precio} € la caja" + (", con un 10 % de descuento si la compra pasa de 200 €" if desc else "") + ". ¿Cuánto cuestan?", *numero(Fraction(r * (9 if desc else 10), 10), "0.005")


def _baldosas(a, b, l):
    m = lambda x: f"{x // 100},{x % 100:02d}".rstrip("0").rstrip(",")
    return f"Quiero cubrir un suelo de {m(a)} m por {m(b)} m con baldosas cuadradas de {l} cm de lado. Se pueden cortar, pero el trozo que sobra de una baldosa no se aprovecha."


@tipo("geometria.valla", "espacio", "geometria", dificil=True)
def _(z):
    a, b = z.entero(8, 30), z.entero(8, 30)
    c, d = z.entero(2, a - 3), z.entero(2, b - 3)
    k = segun(z, 0, 1, 2)
    t = f"Un terreno tiene forma de L: es un rectángulo de {a} m por {b} m al que le falta, en una esquina, un rectángulo de {c} m por {d} m."
    if k == 0:
        return t + " ¿Cuántos metros cuadrados tiene?", *numero(a * b - c * d)
    p, puerta = 2 * (a + b), z.entero(2, 4)
    if k == 1:
        return t + f" Quiero vallarlo entero, menos una puerta de {puerta} m. ¿Cuántos metros de valla necesito?", *numero(p - puerta)
    cada = z.elegir([2, 3, 4])
    if p % cada:
        raise Repetir
    return t + f" Quiero poner un árbol en cada esquina y a lo largo de todo el borde, uno cada {cada} m exactos. ¿Cuántos árboles necesito?" if all(x % cada == 0 for x in (a, b, c, d)) else _otra(), *numero(p // cada)


def _otra():
    raise Repetir


# --- Tableros ---

@tipo("tablero.tres_en_raya", "juegos", "tablero", niveles=(1, 2), dificil=True)
def _(z):
    lineas = [(0, 1, 2), (3, 4, 5), (6, 7, 8), (0, 3, 6), (1, 4, 7), (2, 5, 8), (0, 4, 8), (2, 4, 6)]
    k = segun(z, 2, 3)
    p = z.muestra(range(9), 2 * k)
    b = ["."] * 9
    for i, c in enumerate(p):
        b[c] = "XO"[i % 2]
    gana = lambda q, s: any(all(q[i] == s for i in l) for l in lineas)
    if gana(b, "X") or gana(b, "O"):
        raise Repetir
    ok = [i for i in range(9) if b[i] == "." and gana(b[:i] + ["X"] + b[i + 1:], "X")]
    if len(ok) != 1:
        raise Repetir
    return "Tres en raya. Las casillas se numeran del 1 al 9, de izquierda a derecha y de arriba abajo:\n\n" + "\n".join(" ".join(b[i:i + 3]) for i in (0, 3, 6)) + "\n\nLe toca a X. ¿En qué casilla tiene que poner para ganar ya?", *numero(ok[0] + 1)


@tipo("tablero.caballo", "juegos", "tablero")
def _(z):
    x, v = z.entero(0, 7), z.entero(0, 7)
    todas = [(x + a, v + b) for a, b in ((1, 2), (2, 1), (-1, 2), (-2, 1), (1, -2), (2, -1), (-1, -2), (-2, -1)) if 0 <= x + a < 8 and 0 <= v + b < 8]
    n = lambda c: f"{'abcdefgh'[c[0]]}{c[1] + 1}"
    mias = z.muestra(todas, z.entero(1, min(3, len(todas) - 1))) if z.nivel > 1 else []
    otras = z.muestra([(i, j) for i in range(8) for j in range(8) if (i, j) not in todas and (i, j) != (x, v)], segun(z, 0, 2, 5))
    return f"En un tablero de ajedrez hay un caballo blanco en {n((x, v))}." + (f" También hay piezas blancas en {y(n(c) for c in z.mezclar(mias + otras))}." if mias else " No hay más piezas.") + " ¿A cuántas casillas puede ir ese caballo en una jugada?", *numero(len(todas) - len(mias))


# --- Probabilidad y porcentajes ---

@tipo("probabilidad.bolsa", "cantidades", "probabilidad")
def _(z):
    c = dict(zip(z.muestra(["rojas", "azules", "verdes", "blancas"], segun(z, 2, 3, 4)), (z.entero(2, 9) for _ in range(4))))
    n, k = sum(c.values()), z.elegir(list(c))
    if z.nivel == 1:
        return f"En una bolsa hay {y(f'{v} bolas {x}' for x, v in c.items())}. Saco una sin mirar. ¿Qué probabilidad hay de que NO sea de las {k}? Responde con una fracción.", *numero(Fraction(n - c[k], n))
    j = z.elegir([x for x in c if x != k])
    if z.nivel == 2:
        return f"En una bolsa hay {y(f'{v} bolas {x}' for x, v in c.items())}. Saco dos a la vez sin mirar. ¿Qué probabilidad hay de que las dos sean {k}? Responde con una fracción.", *numero(Fraction(c[k] * (c[k] - 1), n * (n - 1)))
    return f"En una bolsa hay {y(f'{v} bolas {x}' for x, v in c.items())}. Saco dos a la vez sin mirar. ¿Qué probabilidad hay de que salga una de las {k} y otra de las {j}? Responde con una fracción.", *numero(Fraction(2 * c[k] * c[j], n * (n - 1)))


@tipo("porcentajes.encuesta", "cantidades", "porcentajes")
def _(z):
    n, a, b = 100 * z.entero(*segun(z, (2, 9), (10, 40), (50, 200))), 5 * z.entero(4, 15), 5 * z.entero(3, 17)
    si = Fraction(n * a, 100)
    r = si * b / 100
    otros = (n - si) * 20 / 100
    if r.denominator != 1 or otros.denominator != 1:
        raise Repetir
    t = f"En una encuesta a {n} personas, el {a} % tiene coche. De quienes tienen coche, el {b} % lo usa a diario."
    if z.nivel == 1:
        return t + " ¿Cuántas personas usan el coche a diario?", *numero(r)
    if z.nivel == 2:
        return t + " ¿Cuántas personas tienen coche pero no lo usan a diario?", *numero(si - r)
    return t + " De quienes no tienen coche, el 20 % alquila uno de vez en cuando. ¿Cuántas personas ni tienen coche ni alquilan?", *numero(n - si - otros)


# --- Comparar textos ---


@cache
def _frases():
    """Frases de personas (Common Voice, CC0) de 9 a 14 palabras sencillas."""
    fs = [f["texto"].rstrip(".").split() for f in leer_jsonl(INST / "frases.jsonl")]
    return [f for f in fs if 9 <= len(f) <= 14 and all(w.isalpha() for w in f)]


def _varias(z, n):
    return [w.lower() for f in z.muestra(_frases(), n) for w in f]



@tipo("textos.palabra_que_falta", "comprobar", "textos", fuente="cv")
def _(z):
    f, k = _varias(z, segun(z, 1, 3, 5)), segun(z, 1, 1, 2)
    buenas = [i for i, w in enumerate(f) if len(w) > 3 and f.count(w) == 1]
    if len(buenas) < k:
        raise Repetir
    ps = sorted(z.muestra(buenas, k))
    return f"Texto 1: {' '.join(f)}.\n\nTexto 2: {' '.join(w for i, w in enumerate(f) if i not in ps)}.\n\nEl texto 2 es igual que el 1, pero falta{'n dos palabras' if k > 1 else ' una palabra'}. ¿Cuál{'es' if k > 1 else ''}? Responde solo con ella{'s, en orden y separadas por comas' if k > 1 else ''}.", *(palabra(f[ps[0]]) if k == 1 else ("lista/1", {"respuesta": [f[i] for i in ps]}))


@tipo("textos.palabra_numero", "comprobar", "textos", dificil=True, fuente="cv")
def _(z):
    f = _varias(z, segun(z, 1, 1, 2))
    n = z.entero(*segun(z, (3, 5), (6, len(f) - 1), (10, len(f) - 2)))
    if f.count(f[n - 1]) > 1:
        raise Repetir
    return f"«{' '.join(f)}»\n\n¿Cuál es la palabra número {n} de este texto? Responde solo con la palabra.", *palabra(f[n - 1])


PASOS = """Pon agua a hervir / Echa la pasta en el agua hirviendo / Espera diez minutos a que se cueza la pasta / Escurre la pasta cocida / Añade la salsa a la pasta escurrida / Sirve la pasta con su salsa
Enchufa el ordenador / Pulsa el botón de encendido / Escribe tu contraseña en la pantalla / Abre el programa de escribir / Crea un documento nuevo / Guarda el documento con un nombre
Escribe la carta / Firma la carta al final / Dobla la carta firmada / Mete la carta doblada en un sobre / Cierra el sobre / Echa el sobre cerrado al buzón
Haz un agujero en la tierra / Mete la semilla en el agujero / Tapa la semilla con tierra / Espera a que salga el tallo / Espera a que el tallo dé flores / Corta una flor
Mete la ropa sucia en la lavadora / Pon en marcha la lavadora / Saca la ropa mojada / Tiende la ropa mojada / Recoge la ropa ya seca / Plancha la ropa seca
Compra el billete / Enseña el billete para entrar al andén / Sube al tren / Busca tu asiento en el vagón / Baja del tren en tu estación / Sal de la estación a la calle
Mezcla la harina y el agua / Amasa la mezcla / Deja crecer la masa / Mete la masa en el horno / Saca el pan del horno / Corta el pan en rebanadas
Busca el libro en la biblioteca / Lleva el libro al mostrador / Enseña el carné para llevártelo / Lee el libro en casa / Vuelve a la biblioteca con el libro leído / Devuelve el libro
Quita los tornillos de la rueda pinchada / Saca la rueda pinchada / Coloca la rueda nueva / Aprieta los tornillos de la rueda nueva / Prueba el coche con la rueda nueva / Aparca el coche después de la prueba
Pide mesa por teléfono / Llega al restaurante / Siéntate a la mesa / Pide los platos al camarero / Come lo que has pedido / Paga la cuenta
Mide la pared / Compra la pintura para esa pared / Abre el bote de pintura / Pinta la pared / Espera a que se seque la pared / Cuelga un cuadro en la pared pintada
Abre el paraguas / Sal a la calle con el paraguas abierto / Llega a la tienda / Cierra el paraguas al entrar en la tienda / Paga lo que has comprado / Vuelve a casa con la compra"""


@tipo("textos.ordenar_pasos", "planes", "pasos")
def _(z):
    ps, n = z.elegir([l.split(" / ") for l in PASOS.split("\n")]), segun(z, 4, 5, 6)
    i = z.entero(0, 6 - n)
    ps = ps[i:i + n]
    m = z.mezclar(ps)
    if m == ps:
        raise Repetir
    return "Estos pasos están desordenados:\n" + "\n".join(f"{chr(65 + k)}) {p}." for k, p in enumerate(m)) + "\n\nPonlos en orden. Responde solo con las letras, separadas por comas.", "lista/1", {"respuesta": [chr(65 + m.index(p)) for p in ps]}


SIN_EXPLICAR = "Escribe solo la respuesta, sin explicaciones."

# Grupos nuevos que se parecen a otro del banco de siempre. Si ese otro se practica, estos no dicen tan claro que se haya aprendido algo nuevo.
SE_PARECEN = {"horario": ["hora"], "idiomas": ["hora"], "movimiento": ["hora"], "convertir": ["hora"], "textos": ["erratas", "contar"], "silabas": ["contar"], "extraer": ["filtro"], "codigo": ["invertir", "trozo"], "cronologia": ["ordenar"], "edades": ["ecuacion"],
              "numeros_letras": ["suma_resta"]}


def sin_explicar(nombres: str) -> None:
    """En estos se puede razonar antes de contestar. Los niveles 4, 5 y 6 son el 1, el 2 y el 3, pero pidiendo la respuesta sin explicaciones."""
    for n in nombres.split():
        TIPOS[n] = replace(TIPOS[n], niveles=TIPOS[n].niveles + tuple(v + 3 for v in TIPOS[n].niveles))


sin_explicar("horario.ultimo_tren horario.transbordo factura.total mapa.camino mapa.donde_acabo plan.hueco_comun plan.orden_valido plan.tiempo_minimo plan.presupuesto logica.cola logica.mentirosos logica.quien_tiene convertir.receta convertir.cajas "
             "convertir.ritmo codigo.que_imprime codigo.cuantas_veces calendario.dia_semana calendario.dias_habiles calendario.dias_entre dinero.cuentas_del_viaje dinero.precio_de_antes dinero.meses_ahorro seguimiento.saldo reglas.tarifa reglas.nota_final "
             "conteo.menus conteo.codigos geometria.baldosas geometria.valla tablero.caballo tablero.tres_en_raya probabilidad.bolsa porcentajes.encuesta")
