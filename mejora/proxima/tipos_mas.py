"""Más tipos nuevos, solo de examen, para que haya más variedad: idiomas, sílabas, familia, votos, impuestos, turnos… Van con las mismas normas que `tipos.py`."""

from __future__ import annotations

import datetime as dt
import re
from fractions import Fraction
from functools import cache

from comun.ficheros import leer_jsonl

from banco.familias import INST, Repetir

from .tipos import COSAS, DIAS, NOMBRES, euros, fecha, hm, numero, palabra, segun, sin_explicar, tipo, uno, y

ELLAS = ["Ana", "Marta", "Elena", "Carmen", "Nora", "Sara", "Clara", "Julia"]
ELLOS = [n for n in NOMBRES if n not in ELLAS]
MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"]
UNOS = "zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen".split()
DIECES = ["", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"]


@cache
def _palabras(a: int, b: int, llanas=True) -> list[str]:
    """Palabras de entre a y b letras sacadas de frases de Common Voice (CC0). llanas: sin tildes ni eñe."""
    r = {w for f in leer_jsonl(INST / "frases.jsonl") for w in f["texto"].rstrip(".").split()[1:] if w.isalpha() and w.islower() and a <= len(w) <= b}
    return sorted(w for w in r if not llanas or w.isascii())


# --- Inglés de cada día ---

def _en_ingles(n: int) -> str:
    """Un número de 0 a 999.999.999 en inglés, con guion y con «and»."""
    if n < 20:
        return UNOS[n]
    if n < 100:
        return DIECES[n // 10] + (f"-{UNOS[n % 10]}" if n % 10 else "")
    if n < 1000:
        return UNOS[n // 100] + " hundred" + (f" and {_en_ingles(n % 100)}" if n % 100 else "")
    if n >= 10**6:
        return _en_ingles(n // 10**6) + " million" + ((" and " if n % 10**6 < 100 else " ") + _en_ingles(n % 10**6) if n % 10**6 else "")
    return _en_ingles(n // 1000) + " thousand" + ((" and " if n % 1000 < 100 else " ") + _en_ingles(n % 1000) if n % 1000 else "")


def _hora_en_ingles(m: int) -> str:
    h, q = m // 60, m % 60
    parte = "in the morning" if h < 12 else "in the afternoon" if h < 18 else "in the evening"
    n = lambda x: UNOS[(x - 1) % 12 + 1]
    rato = lambda x: {15: "a quarter", 30: "half"}.get(x, _en_ingles(x))
    return (f"{n(h)} o'clock" if not q else f"{rato(q)} past {n(h)}" if q <= 30 else f"{rato(60 - q)} to {n(h + 1)}") + " " + parte


@tipo("idiomas.hora_en_ingles", "lengua", "idiomas")
def _(z):
    m, tarde, dura = 5 * z.entero(13 * 12, 20 * 12 + 11) if z.moneda(2, 3) else 5 * z.entero(6 * 12, 10 * 12 + 11), 5 * z.entero(2, 9), z.elegir([(75, "an hour and a quarter"), (90, "an hour and a half"), (105, "an hour and three quarters"), (45, "three quarters of an hour"), (135, "two hours and a quarter")])
    cosa, en = ("tren", "train") if z.version == 1 else z.elegir([("tren", "train"), ("autobús", "bus"), ("autocar", "coach"), ("ferri", "ferry"), ("avión", "plane")])
    t, r = f"The {en} leaves at {_hora_en_ingles(m)}.", m
    if z.nivel > 1:
        t, r = t + f" It is running {_en_ingles(tarde)} minutes late.", r + tarde
    if z.nivel > 2:
        t, r = t + f" The journey takes {dura[1]}.", r + dura[0]
    return f"Me han escrito esto en inglés: «{t}»\n\n¿A qué hora {'llega' if z.nivel > 2 else 'sale'} el {cosa}{' de verdad' if z.nivel == 2 else ''}? Escríbela con el reloj de 24 horas (HH:MM).", "hora/1", {"respuesta": hm(r)}


@tipo("idiomas.numero_en_ingles", "lengua", "idiomas")
def _(z):
    n = z.entero(*segun(z, (10001, 999999), (1000001, 99999999), (100000001, 999999999)))
    t = _en_ingles(n)
    vale = {v for s in (t, t.replace(" thousand ", " thousand, ").replace(" million ", " million, "), t.replace(" million ", " million, ")) for v in (s, s.replace("-", " "), s.replace(" and ", " "), s.replace(" and ", " ").replace("-", " "))}
    return f"Escribe en inglés, con letras, el número {n:,}".replace(",", ".").replace("inglés.", "inglés,").replace("letras.", "letras,") + ". Responde solo con el número escrito.", "texto/1", {"respuesta": sorted(vale), "mayusculas": False, "puntuacion": False}


@tipo("idiomas.fecha_en_ingles", "lengua", "idiomas", dificil=True)
def _(z):
    a, d = dt.date(z.entero(2026, 2028), z.entero(1, 12), 1), z.entero(0, 6)
    k = z.entero(*segun(z, (1, 2), (2, 4), (2, 4)))
    r = a + dt.timedelta((d - a.weekday()) % 7 + 7 * (k - 1))
    dia = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"][d]
    mas = z.entero(3, 12) if z.nivel == 3 else 0
    t = f"The deadline is the {['first', 'second', 'third', 'fourth'][k - 1]} {dia} of {MONTHS[a.month - 1]} {a.year}." if not mas else f"The deadline is {_en_ingles(mas)} days after the {['first', 'second', 'third', 'fourth'][k - 1]} {dia} of {MONTHS[a.month - 1]} {a.year}."
    r += dt.timedelta(mas)
    return f"En un correo en inglés pone: «{t}»\n\nEl {fecha(a)} es {DIAS[a.weekday()]}. ¿Qué fecha es el límite?", "fecha/1", {"respuesta": r.isoformat()}


# --- Pasar un mensaje a datos ordenados ---

@tipo("formato.reserva_a_json", "lectura", "formato")
def _(z):
    f, n, q, h = dt.date(2026, 1, 1) + dt.timedelta(z.entero(0, 700)), z.entero(2, 12), z.elegir(NOMBRES), 30 * z.entero(26, 45)
    hora = {0: "", 30: " y media"}[h % 60]
    t = [f"Hola, soy {q}. Quiero reservar una mesa para {n} personas el {fecha(f, True)} a la{'s' if h // 60 != 13 else ''} {(h // 60 - 1) % 12 + 1}{hora} de la {'tarde' if h < 1200 else 'noche'}."]
    if z.nivel > 1:
        otro = z.elegir([x for x in NOMBRES if x != q])
        t.append(z.elegir([f"La última vez vinimos {z.entero(2, 12)} y nos atendió {otro}.", f"Me ha dado el teléfono {otro}, que cenó ahí el {fecha(f - dt.timedelta(z.entero(5, 60)))}."]))
    if z.nivel > 2:
        k = z.entero(1, 4)
        t.append(z.elegir([f"Perdón, me equivoqué: al final somos {k} más.", f"Ah, y que sea media hora más tarde, que {z.elegir(NOMBRES)} sale de trabajar a las {z.entero(5, 7)}.", "Perdón, quería decir el día siguiente, a la misma hora."]))
        n, h, f = (n + k, h, f) if "más." in t[-1] and "somos" in t[-1] else (n, h + 30, f) if "tarde" in t[-1] else (n, h, f + dt.timedelta(1))
    return " ".join(t) + "\n\nPásalo a un JSON con las claves nombre, personas, fecha (DD/MM/AAAA) y hora (HH:MM, reloj de 24 horas). Responde solo con el JSON.", "json/1", {"respuesta": {"nombre": q, "personas": str(n), "fecha": f"{f:%d/%m/%Y}", "hora": hm(h)}, "sin_articulos": True}


# --- Sílabas ---

_GRUPOS = {a + b for a in "bcfgp" for b in "rl"} | {"dr", "tr"}


def silabas(w: str) -> list[str]:
    """Separa en sílabas una palabra española. No sirve para las que llevan h o y entre vocales ni para las que empiezan por «sub»."""
    x = re.sub("ch", "1", re.sub("ll", "2", re.sub("rr", "3", re.sub("qu", "4", re.sub("gu(?=[eiéí])", "5", w)))))
    nucleos = []
    for m in re.finditer("[aeiouáéíóúü]+", x):
        a = m.start()
        for i in range(m.start() + 1, m.end()):
            p, q = x[i - 1], x[i]
            if (p in "aeoáéóíú" and q in "aeoáéóíú") or p in "íú" or q in "íú":  # hiato
                nucleos.append((a, i))
                a = i
        nucleos.append((a, m.end()))
    cortes = []
    for (_, a), (b, _) in zip(nucleos, nucleos[1:]):
        c = x[a:b]
        cortes.append(b if not c else b - 1 if len(c) == 1 else b - 2 if c[-2:] in _GRUPOS else b - 1)
    t = [x[a:b] for a, b in zip([0, *cortes], [*cortes, len(x)])]
    vuelve = {"1": "ch", "2": "ll", "3": "rr", "4": "qu", "5": "gu"}
    return ["".join(vuelve.get(c, c) for c in s) for s in t]


def tonica(w: str) -> str:
    """aguda, llana, esdrújula o sobresdrújula, por las reglas de la tilde."""
    s = silabas(w)
    con = next((len(s) - i for i, x in enumerate(s) if re.search("[áéíóú]", x)), 0)
    n = con or (2 if w[-1] in "aeiouns" else 1)
    return ["", "aguda", "llana", "esdrújula", "sobresdrújula"][min(n, 4)]


@cache
def _para_silabas(n: int) -> list[str]:
    """Palabras de n sílabas sin casos dudosos."""
    r = [w for w in _palabras(4, 16, False) if not re.search("h|y|w|k|tl|^sub|^in[aeiou]|^des[aeiou]|^ex|x|[iuü][iu]|[aeo][iu][aeo]|mente$", w[1:] if w[0] == "h" else w) and w[-1] in "aeiounsrldzáéíóú"]
    return [w for w in r if len(silabas(w)) == n]


@cache
def _por_acento() -> dict[str, list[str]]:
    r = {"aguda": [], "llana": [], "esdrújula": []}
    for k in (2, 3, 4):
        for w in _para_silabas(k):
            if (c := tonica(w)) in r:
                r[c].append(w)
    return r


@tipo("silabas.separar", "lengua", "silabas", fuente="cv")
def _(z):
    w = z.elegir(_para_silabas(z.entero(*segun(z, (2, 3), (4, 4), (5, 6)))))
    return f"Separa en sílabas, con guiones, la palabra «{w}». Responde solo con la palabra separada.", "texto/1", {"respuesta": ["-".join(silabas(w))], "mayusculas": False, "puntuacion": False}


@tipo("silabas.cuantas", "lengua", "silabas", fuente="cv")
def _(z):
    ws = [z.elegir(_para_silabas(z.entero(2, 5))) for _ in range(segun(z, 1, 3, 6))]
    if len(ws) == 1:
        ws = [z.elegir(_para_silabas(z.entero(2, 6)))]
        return f"¿Cuántas sílabas tiene la palabra «{ws[0]}»? Responde solo con el número.", *numero(len(silabas(ws[0])))
    return f"¿Cuántas sílabas suman entre todas estas palabras: {y(ws)}? Responde solo con el número.", *numero(sum(len(silabas(w)) for w in ws))


@tipo("silabas.cual_es", "lengua", "silabas", dificil=True, fuente="cv")
def _(z):
    clase, n = z.elegir(["aguda", "llana", "esdrújula"]), segun(z, 4, 6, 8)
    ws = z.mezclar([z.elegir(_por_acento()[clase]), *z.muestra([w for c, xs in _por_acento().items() if c != clase for w in xs], n - 1)])
    return f"Solo una de estas palabras es {clase}: {y(ws)}. ¿Cuál? Responde solo con la palabra.", *uno(next(w for w in ws if tonica(w) == clase), ws)


# --- Mensajes en clave ---

@tipo("clave.alfabeto_movido", "comprobar", "clave", dificil=True, fuente="cv")
def _(z):
    w, k = z.elegir(_palabras(*segun(z, (4, 5), (5, 6), (6, 8)))), z.entero(*segun(z, (1, 1), (2, 3), (4, 9)))
    return f"En esta clave, cada letra se cambia por la que está {k} {'puesto' if k == 1 else 'puestos'} más adelante en el abecedario inglés (sin la eñe; después de la Z viene la A). ¿Qué palabra es «{''.join(chr((ord(c) - 97 + k) % 26 + 65) for c in w)}»?", *palabra(w)


@tipo("clave.suma_de_letras", "comprobar", "clave", fuente="cv")
def _(z):
    ws = z.muestra(_palabras(*segun(z, (3, 4), (5, 6), (4, 6))), segun(z, 1, 1, 2))
    v = lambda w: sum(ord(c) - 96 for c in w)
    if z.nivel == 3:
        return f"Si A vale 1, B vale 2 y así hasta Z, que vale 26 (sin la eñe), ¿cuánto suman las letras de «{ws[0]}» y «{ws[1]}» juntas?", *numero(v(ws[0]) + v(ws[1]))
    return f"Si A vale 1, B vale 2 y así hasta Z, que vale 26 (sin la eñe), ¿cuánto suman las letras de «{ws[0]}»?", *numero(v(ws[0]))


# --- La familia ---

PARENTESCOS = "padre madre hijo hija hermano hermana abuelo abuela nieto nieta tío tía sobrino sobrina primo prima suegro suegra yerno nuera cuñado cuñada".split()


@tipo("parentesco.que_es", "logica", "parentesco", dificil=True)
def _(z):
    fem, mas_ = z.muestra(ELLAS, 6), z.muestra(ELLOS, 6)
    nombre = lambda s: (fem if s else mas_).pop()
    sexo, g = {}, lambda s, a, b: b if s else a
    def pon(s):
        n = nombre(s)
        sexo[n] = s
        return n
    ab = pon(z.moneda())  # abuelo o abuela
    h1, h2 = pon(z.moneda()), pon(z.moneda())
    c1 = pon(not sexo[h1])  # pareja de h1
    n1, n2, p1 = pon(z.moneda()), pon(z.moneda()), pon(z.moneda())  # hijos de h1 e hijo de h2
    f = {"ab-h1": (f"{ab} es {g(sexo[ab], 'el padre', 'la madre')} de {h1}.", f"{h1} es {g(sexo[h1], 'hijo', 'hija')} de {ab}."),
         "ab-h2": (f"{ab} es {g(sexo[ab], 'el padre', 'la madre')} de {h2}.", f"{h2} es {g(sexo[h2], 'hijo', 'hija')} de {ab}."),
         "h1-n1": (f"{h1} es {g(sexo[h1], 'el padre', 'la madre')} de {n1}.", f"{n1} es {g(sexo[n1], 'hijo', 'hija')} de {h1}."),
         "n1-n2": (f"{n2} es {g(sexo[n2], 'hermano', 'hermana')} de {n1}.", f"{n1} es {g(sexo[n1], 'hermano', 'hermana')} de {n2}."),
         "h2-p1": (f"{h2} es {g(sexo[h2], 'el padre', 'la madre')} de {p1}.", f"{p1} es {g(sexo[p1], 'hijo', 'hija')} de {h2}."),
         "h1-c1": (f"{h1} y {c1} están casados.", f"{c1} está {g(sexo[c1], 'casado', 'casada')} con {h1}.")}
    # (quién, de quién, palabra en masculino y femenino, lo que hace falta saber)
    qs = [[(ab, n1, "abuelo", "abuela", ["ab-h1", "h1-n1"]), (n1, ab, "nieto", "nieta", ["ab-h1", "h1-n1"]), (h2, h1, "hermano", "hermana", ["ab-h1", "ab-h2"])],
          [(h2, n1, "tío", "tía", ["ab-h1", "ab-h2", "h1-n1"]), (n1, h2, "sobrino", "sobrina", ["ab-h1", "ab-h2", "h1-n1"]), (ab, c1, "suegro", "suegra", ["ab-h1", "h1-c1"]), (c1, ab, "yerno", "nuera", ["ab-h1", "h1-c1"]), (ab, n2, "abuelo", "abuela", ["ab-h1", "h1-n1", "n1-n2"])],
          [(p1, n1, "primo", "prima", ["ab-h1", "ab-h2", "h1-n1", "h2-p1"]), (p1, n2, "primo", "prima", ["ab-h1", "ab-h2", "h1-n1", "h2-p1", "n1-n2"]), (c1, h2, "cuñado", "cuñada", ["ab-h1", "ab-h2", "h1-c1"]), (h2, c1, "cuñado", "cuñada", ["ab-h1", "ab-h2", "h1-c1"]), (h2, n2, "tío", "tía", ["ab-h1", "ab-h2", "h1-n1", "n1-n2"])]][z.nivel - 1]
    a, b, m, h, hacen = z.elegir(qs)
    otros = [k for k in f if k not in hacen]
    dichos = z.mezclar([z.elegir(f[k]) for k in hacen + z.muestra(otros, min(len(otros), z.nivel - 1))])
    return " ".join(dichos) + f"\n\n¿Qué es {a} de {b}? Responde solo con la palabra del parentesco.", *uno(g(sexo[a], m, h), PARENTESCOS)


@tipo("parentesco.hermanos", "logica", "parentesco")
def _(z):
    a, b = z.entero(2, 9), z.entero(2, 9)
    ella, el = z.elegir(ELLAS), z.elegir(ELLOS)
    t = f"{ella} tiene {a} hermanos y {b} hermanas."
    if z.nivel == 1:
        return t + " ¿Cuántos hijos e hijas tienen en total sus padres? Responde solo con el número.", *numero(a + b + 1)
    k, r = z.elegir([("hermanas", b + 1), ("hermanos varones", a - 1)])
    if z.nivel == 2:
        return t + f" {el} es uno de esos hermanos. ¿Cuántas hermanas tiene {el}? Responde solo con el número." if k == "hermanas" else t + f" {el} es uno de esos hermanos. ¿Cuántos hermanos varones tiene {el}? Responde solo con el número.", *numero(r)
    h = z.entero(2, 4)
    return t + f" {el} es uno de esos hermanos. Cada una de las hermanas de {el} tiene {h} hijos. ¿Cuántos sobrinos y sobrinas le dan sus hermanas a {el}? Responde solo con el número.", *numero(h * (b + 1))


# --- Problemas de toda la vida ---

@tipo("edades.cuantos_anos", "calculo", "edades")
def _(z):
    a, b = z.muestra(NOMBRES, 2)
    if z.nivel == 1:
        x, d = z.entero(6, 40), z.entero(2, 20)
        return f"{a} tiene {d} años más que {b}. Entre los dos suman {2 * x + d} años. ¿Cuántos años tiene {b}?", *numero(x)
    x, k = z.entero(4, 20), z.entero(3, 6)
    n = z.entero(2, 20)
    if k * x > 90 or (k * x + n) % (x + n) or (k * x + n) // (x + n) < 2:
        raise Repetir
    m = (k * x + n) // (x + n)
    veces = {2: "el doble de", 3: "el triple de"}
    t = f"{a} tiene {k} veces la edad de {b}. Dentro de {n} años tendrá {veces.get(m, f'{m} veces')} {'años que ' if m in veces else 'la edad de '}{b}."
    if z.nivel == 2:
        return t + f" ¿Cuántos años tiene {b} ahora?", *numero(x)
    c, d = z.elegir([n_ for n_ in NOMBRES if n_ not in (a, b)]), z.entero(2, 9)
    return t + f" {c} tiene {d} años menos que {a}. ¿Cuántos años suman ahora los tres?", *numero(x + 2 * k * x - d)


@tipo("movimiento.se_cruzan", "calculo", "movimiento")
def _(z):
    v1, v2, t = 5 * z.entero(12, 24), 5 * z.entero(12, 24), z.elegir([24, 30, 36, 40, 45, 48, 54, 60, 72, 75, 80, 90, 96, 105, 120, 150])
    d = Fraction((v1 + v2) * t, 60)
    if d.denominator != 1:
        raise Repetir
    if z.nivel == 1:
        return f"Dos trenes salen a la vez de dos ciudades que están a {d} km y van uno hacia el otro. Uno va a {v1} km/h y el otro a {v2} km/h. ¿Cuántos minutos tardan en cruzarse?", *numero(t)
    s, antes = 30 * z.entero(12, 40), z.elegir([15, 20, 30, 40, 60])
    if z.nivel == 2:
        ventaja = Fraction(v1 * antes, 60)
        if ventaja.denominator != 1:
            raise Repetir
        return f"Un tren sale a las {hm(s)} a {v1} km/h. {antes} minutos después sale otro hacia él, a {v2} km/h, desde una ciudad que está a {d + ventaja} km. ¿A qué hora se cruzan?", "hora/1", {"respuesta": hm(s + antes + t)}
    if v2 <= v1 or Fraction(v1 * antes, v2 - v1).denominator != 1:
        raise Repetir
    return f"Un autobús sale a las {hm(s)} a {v1} km/h. {antes} minutos después sale detrás, por la misma carretera, un coche a {v2} km/h. ¿A qué hora lo alcanza?", "hora/1", {"respuesta": hm(s + antes + v1 * antes // (v2 - v1))}


@tipo("trabajo.entre_todos", "calculo", "trabajo", dificil=True)
def _(z):
    a, b, c = z.entero(2, 12), z.entero(2, 12), z.entero(3, 15)
    v = Fraction(1, a) + Fraction(1, b) - (Fraction(1, c) if z.nivel == 3 else 0)
    if a == b or v <= 0:
        raise Repetir
    antes = 60 if z.version == 1 else 30 * z.entero(1, 4)
    solo = Fraction(antes, 60 * a) if z.nivel == 2 else Fraction(0)
    m = 60 * (1 - solo) / v + (antes if z.nivel == 2 else 0)
    if m.denominator != 1 or m <= antes and z.nivel == 2:
        raise Repetir
    que = "un depósito" if z.version == 1 else z.elegir(["un depósito", "un barril", "un estanque", "un aljibe", "un tanque", "un abrevadero"])
    t = f"Un grifo llena {que} en {a} horas y otro lo llena en {b} horas."
    if z.nivel == 1:
        return t + " Si se abren los dos a la vez, ¿cuántos minutos tardan en llenarlo?", *numero(m)
    if z.nivel == 2:
        return t + f" Abro el primero y, {'una hora' if antes == 60 else f'{antes} minutos'} después, abro también el segundo. ¿Cuántos minutos pasan desde que abro el primero hasta que se llena?", *numero(m)
    return t + f" El desagüe lo vacía en {c} horas. Si se abren los dos grifos con el desagüe abierto, ¿cuántos minutos tarda en llenarse?", *numero(m)


# --- Clasificaciones y votos ---

EQUIPOS = ["Robles", "Pinos", "Faro", "Molino", "Puente", "Olivos", "Castillo", "Laguna"]


def _liga(z, n, k):
    e, partidos = z.muestra(EQUIPOS, n), []
    pares = z.muestra([(a, b) for i, a in enumerate(e) for b in e[i + 1:]], k)
    puntos, goles = dict.fromkeys(e, 0), dict.fromkeys(e, 0)
    for a, b in pares:
        a, b = (a, b) if z.moneda() else (b, a)
        x, w = z.entero(0, 4), z.entero(0, 4)
        partidos.append(f"{a} {x} - {w} {b}")
        puntos[a] += 3 if x > w else x == w
        puntos[b] += 3 if w > x else x == w
        goles[a] += x - w
        goles[b] += w - x
    return e, partidos, puntos, goles


@tipo("liga.puntos", "tablas", "liga")
def _(z):
    e, ps, puntos, goles = _liga(z, *segun(z, (4, 5), (5, 9), (6, 14)))
    q = z.elegir(e)
    jugados = sum(q in p for p in ps)
    if jugados < 2:
        raise Repetir
    return "Resultados de una liga:\n" + "\n".join(ps) + f"\n\nGanar da 3 puntos y empatar, 1. ¿Cuántos puntos tiene {q}?", *numero(puntos[q])


@tipo("liga.quien_va_primero", "tablas", "liga", dificil=True)
def _(z):
    e, ps, puntos, goles = _liga(z, *segun(z, (4, 6), (5, 10), (6, 15)))
    o = sorted(e, key=lambda t: (puntos[t], goles[t]), reverse=True)
    pos = 0 if z.nivel == 1 else z.entero(0, 2)
    clave = [(puntos[t], goles[t]) for t in o]
    if clave.count(clave[pos]) > 1:
        raise Repetir
    return "Resultados de una liga:\n" + "\n".join(ps) + f"\n\nGanar da 3 puntos y empatar, 1. Si hay empate a puntos, va delante quien tenga mejor diferencia de goles. ¿Qué equipo va {['primero', 'segundo', 'tercero'][pos]}? Responde solo con el nombre.", *uno(o[pos], e)


@tipo("votos.reparto_de_escanos", "calculo", "votos", dificil=True)
def _(z):
    k, s = segun(z, 3, 4, 5), z.entero(*segun(z, (3, 5), (5, 7), (7, 10)))
    v = [100 * z.entero(8, 90) for _ in range(k)]
    c = sorted((Fraction(x, d), i) for i, x in enumerate(v) for d in range(1, s + 1))[::-1]
    if c[s - 1][0] == c[s][0]:
        raise Repetir
    n = [sum(i == j for _, i in c[:s]) for j in range(k)]
    miles = lambda x: f"{x // 1000}.{x % 1000:03d}" if x > 999 else str(x)
    return f"En un pueblo se reparten {s} concejales. Votos: {y(f'partido {chr(65 + i)}, {miles(x)}' for i, x in enumerate(v))}. El reparto se hace así (regla D'Hondt): se dividen los votos de cada partido entre 1, 2, 3, etcétera, y los puestos son para los {s} resultados más altos. ¿Cuántos concejales saca cada partido? Acaba con los números en orden, de la A a la {chr(64 + k)}, separados por comas.", "lista/1", {"respuesta": n}


# --- Pagar por tramos, ahorrar con intereses, cambiar dinero ---

@tipo("tramos.impuesto", "dinero", "tramos")
def _(z):
    k = segun(z, 3, 4, 4)
    lim = [0, *[1000 * h for h in sorted(z.muestra(range(4, 40), k - 1))]]
    pct = sorted(z.muestra([5, 8, 10, 12, 15, 20, 25, 30, 35, 40, 45], k))
    cuota = lambda x: sum((min(x, b) - a) * p for a, b, p in zip(lim, [*lim[1:], 10**9], pct) if x > a)
    x, x2, fijo = 100 * z.entero(60, 600), 100 * z.entero(60, 600), 50 * z.entero(2, 12)
    if min(x, x2) <= lim[1] or cuota(x) % 100 or cuota(x2) % 100 or min(cuota(x), cuota(x2)) <= 100 * fijo:
        raise Repetir
    miles = lambda n: f"{n // 1000}.{n % 1000:03d}" if n > 999 else str(n)
    t = "Un impuesto se paga por tramos:\n" + "\n".join([f"- De 0 a {miles(lim[1])} €: el {pct[0]} %."] + [f"- Lo que pase de {miles(a)} €" + (f" y no llegue a {miles(lim[i + 2])} €" if i + 2 < len(lim) else "") + f": el {pct[i + 1]} %." for i, a in enumerate(lim[1:])]) + "\n\n"
    if z.nivel == 1:
        return t + f"Si gano {miles(x)} €, ¿cuánto pago?", *numero(cuota(x) // 100, "0.005")
    if z.nivel == 2:
        return t + f"A cada persona se le restan {fijo} € de lo que le sale. Yo gano {miles(x)} € y mi pareja, {miles(x2)} €. ¿Cuánto pagamos entre los dos?", *numero((cuota(x) + cuota(x2)) // 100 - 2 * fijo, "0.005")
    return t + f"He pagado {miles(cuota(x) // 100)} €. ¿Cuánto he ganado?", *numero(x, "0.005")


@tipo("tramos.recibo_del_agua", "dinero", "tramos")
def _(z):
    fijo, a, b, h, x = 50 * z.entero(8, 24), 5 * z.entero(6, 20), 5 * z.entero(22, 60), z.entero(8, 20), z.entero(12, 60)
    if x <= h:
        raise Repetir
    t = fijo + h * a + (x - h) * b
    iva = Fraction(t * 110, 100) if z.nivel == 3 else Fraction(t)
    if z.nivel == 1:
        t = iva = Fraction(fijo + x * a)
        return f"El recibo del agua tiene una parte fija de {euros(fijo)} y {euros(a)} por cada metro cúbico. Hemos gastado {x} metros cúbicos. ¿Cuánto pagamos?", *numero(t / 100, "0.005")
    if iva.denominator != 1:
        raise Repetir
    return f"El recibo del agua tiene una parte fija de {euros(fijo)}. Los primeros {h} metros cúbicos cuestan {euros(a)} cada uno y los demás, {euros(b)}." + (" Al total se le suma un 10 % de IVA." if z.nivel == 3 else "") + f" Hemos gastado {x} metros cúbicos. ¿Cuánto pagamos?", *numero(iva / 100, "0.005")


@tipo("intereses.dinero_al_final", "dinero", "intereses", dificil=True)
def _(z):
    c, r, n = 1000 * z.entero(1, 20) if z.version == 1 else 500 * z.entero(2, 60), z.elegir([2, 3, 4, 5, 10]), segun(z, z.entero(2, 8), z.entero(2, 3), z.entero(2, 3))
    miles = f"{c // 1000}.{c % 1000:03d}"
    if z.nivel == 1:
        return f"Meto {miles} € en el banco al {r} % anual. Los intereses de cada año me los pagan aparte y no se suman a lo que tengo metido. ¿Cuánto dinero me han dado de intereses en {n} años?", *numero(Fraction(c * r * n, 100), "0.005")
    saca = 100 * z.entero(1, 8) if z.nivel == 3 else 0
    x = Fraction(c)
    for i in range(n):
        x = x * (100 + r) / 100 - (saca if i < n - 1 else 0)
    if (100 * x).denominator != 1 or x < c // 2:
        raise Repetir
    return f"Meto {miles} € en el banco al {r} % anual. Los intereses de cada año se suman a lo que hay" + (f". Al acabar cada año, menos el último, saco {saca} €" if saca else "") + f". ¿Cuánto dinero tengo al cabo de {n} años?", *numero(x, "0.006")


@tipo("vuelta.monedas_y_billetes", "dinero", "vuelta")
def _(z):
    b = z.elegir(segun(z, [10, 20], [20, 50], [50, 100]))
    ps = [10 * z.entero(11, 199) if z.nivel == 1 else z.entero(120, 2600) for _ in range(segun(z, 1, 1, 3))]
    v = 100 * b - sum(ps)
    if v <= 0:
        raise Repetir
    n = 0
    for m in (5000, 2000, 1000, 500, 200, 100, 50, 20, 10, 5, 2, 1):
        n, v = n + v // m, v % m
    return f"Pago con un billete de {b} € {'una compra' if len(ps) == 1 else 'estas cosas'} de {y(map(euros, ps))}. ¿Cuántos billetes y monedas me tienen que dar de vuelta como mínimo? Hay billetes de 50, 20, 10 y 5 € y monedas de 2 €, 1 €, 50, 20, 10, 5, 2 y 1 céntimos.", "piezas/1", {"respuesta": str(n)}


# --- Sacar datos de un texto ---

@tipo("extraer.importes", "lectura", "extraer")
def _(z):
    n = segun(z, 3, 5, 8)
    frases = [lambda v: f"El {z.elegir(['taxi', 'hotel', 'curso', 'regalo', 'billete', 'arreglo'])} salió por {v} €.", lambda v: f"{z.elegir(NOMBRES)} pagó {v} euros por {z.elegir(['la cena', 'las flores', 'el libro', 'la entrada'])}.", lambda v: f"Nos devolvieron {v} € de la fianza.", lambda v: f"Por {z.elegir(COSAS)} pidieron {v} €."]
    ruido = [lambda: f"Fuimos {z.entero(2, 40)} personas.", lambda: f"Está a {z.entero(3, 300)} km.", lambda: f"Vive en el número {z.entero(1, 90)}.", lambda: f"Pesaba {z.entero(2, 60)} kg.", lambda: f"Fue el {z.entero(1, 28)} de {z.elegir(['mayo', 'junio', 'abril'])}.", lambda: f"Tardamos {z.entero(10, 90)} minutos.", lambda: f"Compré {z.entero(2, 30)} {z.elegir(COSAS)}."]
    vs = z.distintos(n, 3, 400)
    ls = z.mezclar([(1, z.elegir(frases)(v), v) for v in vs] + [(0, z.elegir(ruido)(), 0) for _ in range(n)])
    return " ".join(t for _, t, _ in ls) + "\n\n¿Qué cantidades de dinero aparecen? Responde solo con los números, separados por comas, en el orden del texto.", "lista/1", {"respuesta": [v for s, _, v in ls if s]}


@tipo("extraer.codigos", "lectura", "extraer", dificil=True)
def _(z):
    letra = lambda: chr(65 + z.entero(0, 25))
    bueno = lambda: letra() + letra() + f"{z.entero(0, 9999):04d}"
    malos = [lambda: letra() + f"{z.entero(0, 99999):05d}", lambda: letra() + letra() + letra() + f"{z.entero(0, 999):03d}", lambda: letra() + letra() + f"{z.entero(0, 999):03d}", lambda: f"{z.entero(0, 9999):04d}" + letra() + letra(), lambda: letra() + letra() + f"{z.entero(0, 99999):05d}"]
    n = segun(z, 3, 4, 6)
    ls = z.mezclar([(1, bueno()) for _ in range(n)] + [(0, z.elegir(malos)()) for _ in range(segun(z, 3, 7, 14))])
    return f"{', '.join(c for _, c in ls)}\n\nLos códigos buenos tienen dos letras y, después, cuatro cifras, y nada más. ¿Cuáles son? Acaba con la lista de los buenos, separados por comas y en el mismo orden.", "lista/1", {"respuesta": [c for s, c in ls if s]}


# --- Adivinar la regla con ejemplos ---

@tipo("ejemplos.numeros", "logica", "ejemplos", dificil=True)
def _(z):
    a, b, c = z.entero(2, 9), z.entero(-15, 15), z.entero(2, 9)
    fs = [[lambda x: a * x + b, lambda x: x + b * a], [lambda x: x * x + b, lambda x: sum(map(int, str(x))) * a, lambda x: int(str(x)[::-1]) + b, lambda x: x // 10 * (x % 10)], [lambda x: x // 10 * a + x % 10 * c, lambda x: x * x - a * x, lambda x: int(str(x)[::-1]) - x + b, lambda x: (x // 10) ** 2 + (x % 10) ** 2]][z.nivel - 1]
    f, xs = z.elegir(fs), z.distintos(6, 11, 98)
    if b == 0 or any(x % 10 == 0 for x in xs) or len({f(x) for x in xs}) < 5:
        raise Repetir
    return "Fíjate en los ejemplos. Siempre se aplica la misma regla:\n" + "\n".join(f"{x} → {f(x)}" for x in xs[:5]) + f"\n\n¿Qué sale de {xs[5]}?", *numero(f(xs[5]))


@tipo("ejemplos.palabras", "logica", "ejemplos", dificil=True, fuente="cv")
def _(z):
    if z.nivel == 1:
        fs = [lambda w: w[:3], lambda w: w + w[-1], lambda w: "b" + w[1:], lambda w: w[0] + w[-1], lambda w: w + w[0], lambda w: w[1:], lambda w: w[:-1], lambda w: w + "ero", lambda w: "re" + w, lambda w: w[-3:], lambda w: w + w]
        f, ws = z.elegir(fs), z.muestra(_palabras(4, 7), 6)
        if any(f(w) == w for w in ws):
            raise Repetir
        return "Fíjate en los ejemplos. Siempre se aplica la misma regla:\n" + "\n".join(f"{w} → {f(w)}" for w in ws[:5]) + f"\n\n¿Qué sale de «{ws[5]}»?", "texto/1", {"respuesta": [f(ws[5])], "mayusculas": False, "puntuacion": False, "ultima_palabra": True}
    fs = [lambda w: w[::-1], lambda w: w[1:] + w[0], lambda w: w[-1] + w[1:-1] + w[0], lambda w: re.sub("[aeiou]", "", w), lambda w: re.sub("[aeiou]", "i", w), lambda w: w[-1] + w[:-1], lambda w: "".join(c * 2 if c in "aeiou" else c for c in w), lambda w: w[::2]]
    k = z.muestra(range(len(fs)), segun(z, 1, 1, 2))
    f = lambda w: fs[k[0]](w) if len(k) == 1 else fs[k[1]](fs[k[0]](w))
    ws = z.muestra(_palabras(5, 7 if z.nivel < 3 else 9), 5)
    if any(f(w) == w or len(f(w)) < 2 for w in ws):
        raise Repetir
    return "Fíjate en los ejemplos. Siempre se aplica la misma regla:\n" + "\n".join(f"{w} → {f(w)}" for w in ws[:4]) + f"\n\n¿Qué sale de «{ws[4]}»?", "texto/1", {"respuesta": [f(ws[4])], "mayusculas": False, "puntuacion": False, "ultima_palabra": True}


@tipo("sopa.que_palabra", "comprobar", "sopa", dificil=True, fuente="cv")
def _(z):
    n = segun(z, 6, 8, 10)
    g, ws = [[chr(97 + z.entero(0, 25)) for _ in range(n)] for _ in range(n)], z.muestra(_palabras(4, 6), segun(z, 4, 6, 8))
    w, vertical = ws[0], z.nivel > 1 and z.moneda()
    puesta = w[::-1] if z.nivel == 3 and z.moneda() else w
    i, j = z.entero(0, n - 1), z.entero(0, n - len(w))
    for k, c in enumerate(puesta):
        if vertical:
            g[j + k][i] = c
        else:
            g[i][j + k] = c
    lineas = ["".join(f) for f in g] + ["".join(f) for f in zip(*g)]
    if any(v in l or v[::-1] in l for v in ws[1:] for l in lineas) or w == w[::-1]:
        raise Repetir
    return "Sopa de letras:\n\n" + "\n".join(" ".join(f).upper() for f in g) + f"\n\nSolo está una de estas palabras, en horizontal{' o en vertical' if z.nivel > 1 else ''}{', y puede estar escrita al revés' if z.nivel == 3 else ''}: {y(z.mezclar(ws))}. ¿Cuál? Responde solo con la palabra.", *uno(w, ws)


# --- Turnos, mapas, viajes, fechas ---

@tipo("turnos.a_quien_le_toca", "planes", "turnos")
def _(z):
    g, a = z.muestra(NOMBRES, segun(z, 3, 4, 5)), dt.date(2026, 1, 1) + dt.timedelta(z.entero(0, 700))
    b = a + dt.timedelta(z.entero(*segun(z, (5, 14), (20, 60), (14, 40))))
    if z.nivel < 3:
        return f"{y(g)} friegan por turnos, uno cada día y siempre en ese orden. El {fecha(a)} le toca a {g[0]}. ¿A quién le toca el {fecha(b)}?", *uno(g[(b - a).days % len(g)], g)
    if a.weekday() > 4 or b.weekday() > 4:
        raise Repetir
    d = sum((a + dt.timedelta(i)).weekday() < 5 for i in range((b - a).days))
    return f"{y(g)} abren la tienda por turnos, uno cada día y siempre en ese orden. Los sábados y los domingos no se abre y nadie gasta su turno. El {fecha(a, True)} le toca a {g[0]}. ¿A quién le toca el {fecha(b)}?", *uno(g[d % len(g)], g)


@tipo("escala.distancia_en_el_mapa", "cantidades", "escala")
def _(z):
    e, d = z.elegir([10000, 20000, 25000, 50000, 200000, 400000]), z.entero(12, 180)
    km = Fraction(d * e, 10 * 100000)
    c = lambda x: f"{x // 10},{x % 10}" if x % 10 else str(x // 10)
    esc = f"1:{e // 1000}.000"
    if z.nivel == 1:
        return f"En un mapa a escala {esc}, dos pueblos están a {c(d)} cm. ¿Cuántos kilómetros hay de verdad?", *numero(km, "0.0005")
    if z.nivel == 2:
        t = numero(km)[1]["respuesta"].replace(".", ",")
        return f"Dos pueblos están a {t} km. ¿A cuántos centímetros estarán en un mapa a escala {esc}?", *numero(Fraction(d, 10), "0.005")
    v, d2 = z.elegir([4, 5, 6, 12, 15, 20]), z.entero(12, 120)
    m = Fraction((d + d2) * e * 60, 10 * 100000 * v)
    if m.denominator != 1 or not 10 <= m <= 900:
        raise Repetir
    return f"En un mapa a escala {esc}, hay {c(d)} cm de la casa al río y {c(d2)} cm del río al refugio. Si voy a {v} km/h de media, ¿cuántos minutos tardo en ir de la casa al refugio pasando por el río?", *numero(m)


@tipo("consumo.viaje_en_coche", "cantidades", "consumo")
def _(z):
    c, k, p = z.entero(45, 85), 10 * z.entero(8, 70), z.entero(130, 190)  # décimas de litro cada 100 km, km, céntimos por litro
    veces = 2 if z.nivel > 1 else 1
    t = Fraction(c * k * veces * p, 1000)
    peaje, n = (50 * z.entero(6, 40), z.entero(2, 5)) if z.nivel == 3 else (0, 1)
    t = (t + 2 * peaje) / n
    if t.denominator != 1:
        raise Repetir
    s = f"Mi coche gasta {c // 10},{c % 10} litros cada 100 km y la gasolina está a {euros(p)} el litro. "
    if z.nivel == 1:
        return s + f"¿Cuánto me cuesta la gasolina para hacer {k} km?", *numero(t / 100, "0.005")
    if z.nivel == 2:
        return s + f"¿Cuánto me cuesta la gasolina para ir a un sitio que está a {k} km y volver?", *numero(t / 100, "0.005")
    return s + f"Vamos {n} a un sitio que está a {k} km, y volvemos. En cada viaje hay un peaje de {euros(peaje)}. Si repartimos todo a partes iguales, ¿cuánto pone cada uno?", *numero(t / 100, "0.005")


@tipo("cronologia.ordenar_fechas", "fechas", "cronologia")
def _(z):
    n = segun(z, 4, 6, 8)
    fs = [dt.date(2026, 1, 1) + dt.timedelta(x) for x in z.distintos(n, 0, segun(z, 700, 250, 150))]
    formas = [fecha, lambda d: f"{d:%d/%m/%Y}", lambda d: d.isoformat(), lambda d: f"{d.day}-{['ene', 'feb', 'mar', 'abr', 'may', 'jun', 'jul', 'ago', 'sep', 'oct', 'nov', 'dic'][d.month - 1]}-{d.year}"]
    o = sorted(range(n), key=lambda i: fs[i])
    return "\n".join(f"{chr(65 + i)}) {z.elegir(formas)(d)}" for i, d in enumerate(fs)) + "\n\nOrdena estas fechas de la más antigua a la más reciente. En las que van con barras, primero va el día. Acaba con las letras en orden, separadas por comas.", "lista/1", {"respuesta": [chr(65 + i) for i in o]}


@tipo("cronologia.en_que_ano", "fechas", "cronologia")
def _(z):
    g, a = z.muestra(NOMBRES, segun(z, 3, 5, 7)), z.entero(1950, 2005)
    anos, ls = {g[0]: a}, []
    for i, p in enumerate(g[1:]):
        q = z.elegir(g[:i + 1]) if z.nivel > 1 else g[i]
        d = z.entero(1, 9) * (1 if z.moneda() else -1)
        anos[p] = anos[q] + d
        ls.append(z.elegir([f"{p} nació {abs(d)} año{'s' if abs(d) > 1 else ''} {'después' if d > 0 else 'antes'} que {q}.", f"{q} es {abs(d)} año{'s' if abs(d) > 1 else ''} {'mayor' if d > 0 else 'menor'} que {p}."]))
    return " ".join(z.mezclar(ls + [f"{g[0]} nació en {a}."]) if z.nivel > 1 else [f"{g[0]} nació en {a}.", *ls]) + f"\n\n¿En qué año nació {g[-1]}?", *numero(anos[g[-1]])


sin_explicar("idiomas.hora_en_ingles idiomas.fecha_en_ingles clave.alfabeto_movido clave.suma_de_letras edades.cuantos_anos movimiento.se_cruzan trabajo.entre_todos votos.reparto_de_escanos cronologia.ordenar_fechas extraer.codigos liga.puntos tramos.impuesto tramos.recibo_del_agua intereses.dinero_al_final "
             "vuelta.monedas_y_billetes ejemplos.numeros ejemplos.palabras turnos.a_quien_le_toca escala.distancia_en_el_mapa consumo.viaje_en_coche cronologia.en_que_ano")
