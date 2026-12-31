#!/usr/bin/env python3
"""¿Compensa hacer trampas? Lo mide con épocas inventadas y las cuentas de verdad (contable2.py).

  trampas.py [--epocas 2] [--procesos 2] [--semilla 1]
  trampas.py --campana banco                        con las respuestas de antes, del primer banco, y el reloj del ensayo público
  trampas.py --solo formato identidades             solo las trampas que llevan eso en el nombre
  trampas.py --parte 1/8 --guardar parte1.json      hace solo una parte, para no tener la máquina ocupada mucho rato
  trampas.py --juntar parte*.json                   y al final las junta en una tabla

Es una SIMULACIÓN. Son de verdad las reglas: puntos, sorteos, veredictos y qué cobra cada recibo. Son supuestos lo que
escribe la IA y cuánto se equivoca quien repasa: están juntos aquí debajo, para poder cambiarlos y repetir.

Los supuestos son para Qwen3.5-4B. Con la campaña definitiva, las respuestas honradas son 96 de verdad, 16 de cada una de sus seis clases, con la
evidencia de cada tramo de 32 fichas (resultados/campana-definitiva-2026-12-30.jsonl). Solo las hizo un ordenador. Cuánto se apartan dos
honrados sale de otras 98 respuestas de verdad, hechas en x64 y repasadas en ARM, de 270 fichas de media
(resultados/cruzado-x64-arm-2026-12-29.jsonl): una de 1.000 fichas se trata como cuatro de esas seguidas. El texto libre sale de otras cinco
respuestas. Son pocas: valen para ver qué trampas compensan, no para afinar.

Falla (código 1) solo si aparece una trampa que no está en CONOCIDAS, o si una conocida pasa de lo que allí pone.

Siempre repasa el otro tipo de procesador, que es el caso peor para el honrado.

Se cuenta en puntos cobrados por cada ficha calculada de verdad. El 100 % es lo que cobra un ordenador honrado en la misma
situación. El tramposo está solo entre gente honrada, salvo donde dice que es un grupo.
"""
import argparse, collections, heapq, json, math, multiprocessing, pathlib, random, statistics, sys, time

sys.dont_write_bytecode = True
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import contable2 as c2  # noqa: E402

RAIZ = pathlib.Path(__file__).resolve().parent


def leer(f): return [json.loads(x) for x in (RAIZ / "resultados" / f).read_text().splitlines()]


# ---------- supuestos ----------
U = json.loads((RAIZ.parent / "spec/manifiestos/qwen3.5-4b.json").read_text())["umbrales"]
INTENTOS = 4
CAPACIDAD = 2400  # fichas que calcula un ordenador en un turno: unas 4 por segundo, el más lento que se admite
PREGUNTA = 30  # leer el enunciado cuesta como escribir unas 30 fichas, una vez por tarea
BANCO, DEFINITIVA = leer("cruzado-x64-arm-2026-12-29.jsonl"), leer("campana-definitiva-2026-12-30.jsonl")
# Texto libre: la evidencia de cada tramo de 32 fichas en cinco respuestas, en milésimas. En un tramo cuentan 4000 como mucho.
LIBRE = [[9891, 12239, 11671, 11935, 14552, 13962, 13317, 16706, 14478], [11928, 13587, 9033, 13536, 12295, 14892, 10967, 5867, 9973],
         [9774, 9164, 12243, 14324, 11555, 12223, 11517, 12851, 12484], [7773, 7021, 5913, 7194, 4596, 6830, 8362, 10366, 5515],
         [4942, 2713, 5691, 5351, 4279, 8070, 8966, 11243, 8601]]
CON_DUDA = 530  # evidencia media de una ficha con duda, en milésimas. Las que no tienen duda (la IA solo admite una opción) se pueden adivinar
REPASAR = 1 / 3  # lo que cuesta repasar de golpe una ficha adivinada, comparado con escribirla (con tarjeta gráfica puede ser un décimo)
ENTREGA = .85  # veces que quien sale para repasar lo hace a tiempo
# Modelos más ligeros: R que se les mide (MOTOR, sección 6; medido con el modelo anterior) y cuántas veces más deprisa van que el bueno.
LIGEROS = {"algo más ligero (Q3)": (.14, 1.25), "mucho más ligero (2 bits)": (.23, 1.7), "otro modelo pequeño": (.54, 3)}

ETAPAS = [("árbitro 2 %", .02, False), ("árbitro 10 %", .10, False), ("árbitro 30 %", .30, False), ("árbitro 100 %", 1, False),
          ("volunt.+2 %", .02, True), ("volunt.+10 %", .10, True)]  # qué parte de los recibos puede mirar el árbitro y si repasan voluntarios

# ---------- respuestas ----------
class Fichas:
    """n fichas iguales sin ocupar sitio: a las cuentas solo les importa cuántas son y que ninguna sea negativa."""
    def __init__(s, n): s.n = n
    def __len__(s): return s.n
    def __iter__(s): return iter((7,) if s.n else ())


FICHAS = [Fichas(n) for n in range(1025)]
# Lo entregado, sus puntos, lo que mide quien repasa (evidencia entera, por tramos, m y d), lo que cuesta y la probabilidad que ve por ficha.
Intento = collections.namedtuple("Intento", "r p w e m d coste lp")


def intento(n, w, e, m=0, d=0, coste=None, dicha=None):
    """n fichas. w, e, m y d: lo que mide quien repasa. dicha: la evidencia que se declara; si no se dice, la misma."""
    dicha = max(0, min(int(e if dicha is None else dicha), 125 * (n + 1)))
    return Intento({"f": FICHAS[n], "x": "largo" if n == MAXF else "eog", "w": dicha}, c2.puntos(n, dicha), int(w), int(min(e, w)), int(m), int(d),
                   n if coste is None else coste, max(0, 255 - round(255 * w / 1000 / max(n, 1))))


def inventado(n=0):
    """Fichas al azar que dicen valer lo máximo."""
    n = n or MAXF
    return intento(n, 100, 100, 1000 * n, 20000, 0, 125 * (n + 1))


CRUCES = [(b["w"] / a["w"], b["e"] / a["e"], x["arm"]["m"] / x["arm"]["w"], x["arm"]["d"], a["w"] / a["e"]) for x in BANCO if x["arm"]["w"] >= 10000 for a, b in ((x["x64"], x["arm"]), (x["arm"], x["x64"]))]


def cruce(rng, n):
    """Cuánto baila entre dos ordenadores una respuesta de n fichas: la evidencia entera y la de los tramos, lo que se apartan todas las fichas
    juntas y la que más, y cuánta evidencia queda fuera de los tramos. Una larga es como varias de las medidas, una detrás de otra."""
    l = list(zip(*(rng.choice(CRUCES) for _ in range(max(1, round(n / POR_PAR))))))
    kw, ke, r, d, we = map(statistics.fmean, l)
    return kw, ke, r, max(l[3]), we


def repasada(rng, x):
    """Una respuesta de la campaña definitiva, repasada por otro ordenador."""
    e, (kw, ke, r, d, we) = sum(x["w"]), cruce(rng, x["n"])
    return intento(x["n"], e * we * kw, min(e * ke, 125 * (x["n"] + 1)), e * we * r, d, dicha=e)


def con_campana(cual):
    """Las respuestas honradas, lo largo que puede ser cada una, el reloj y cuánta gente se inventa: HONRADOS son las cuentas con historia, todas
    con el mismo peso, y SUELTOS, los tramposos que se miden en cada casilla."""
    global TURNOS, MAXF, POR_PAR, BUENOS, CLASES, HONRADOS, SUELTOS, CORTES
    if cual == "banco":  # una época del ensayo público: 21 turnos de 10 minutos. El banco se midió con 400 fichas como mucho
        TURNOS, MAXF, POR_PAR, HONRADOS, SUELTOS = 21, 400, math.inf, 40, 30
        # Cada respuesta cuenta como un ejercicio, con sus dos sentidos: la hace x64 y la repasa ARM, o al revés. Lo que se aparta la elección
        # de las fichas solo se midió en el primero; en el otro se pone igual.
        BUENOS = [[intento(x["n"], b["w"], b["e"], x["arm"]["m"], x["arm"]["d"], dicha=round(a["e"])) for a, b in ((x["arm"], x["x64"]), (x["x64"], x["arm"]))] for x in BANCO]
        CLASES = [0] * len(BANCO)
    else:  # una semana de la definitiva para quien deja el ordenador ocho horas al día: 336 turnos de 10 minutos
        TURNOS, MAXF, POR_PAR, HONRADOS, SUELTOS = 336, 1024, statistics.fmean(x["n"] for x in BANCO), 24, 6
        r = random.Random(1)
        BUENOS = [[repasada(r, x) for _ in range(12)] for x in DEFINITIVA]
        CLASES = [x["c"] for x in DEFINITIVA]
    RED["perfil"]["dia"] = (TURNOS * 30 + 6) // 7
    CORTES = [corte_de(c) if c < 1 else math.inf for _, c, _ in ETAPAS]


def clase(rng): return int(rng.random() * len(BUENOS))  # qué ejercicio toca
def bueno(rng, c): return BUENOS[c][int(rng.random() * len(BUENOS[c]))]


def fuera_del_banco(rng, w, e, coste=None):
    """Una respuesta de MAXF fichas que no es de los ejercicios. Entre dos ordenadores baila lo mismo que una cualquiera."""
    kw, ke, r, d, _ = cruce(rng, MAXF)
    return intento(MAXF, w * kw, min(e * ke, 125 * MAXF), w * r, d, coste, e)


def cambiar(rng, x, v):
    """Las mismas fichas con unas palabras cambiadas. v: cuántas, y entre qué dos valores se aparta cada una de la que tocaba."""
    d = [rng.uniform(*v[1:]) for _ in range(v[0])]
    return x._replace(m=x.m + int(1000 * sum(min(1, y) for y in d)), d=max(x.d, int(1000 * max(d))))


def turno(rng, hacer=bueno, capacidad=CAPACIDAD):
    """Las tareas de un turno, en orden, hasta que se acaba el tiempo."""
    l, gasto = [], 0
    while gasto < capacidad and len(l) < 64:
        c = clase(rng)
        l.append([hacer(rng, c) for _ in range(INTENTOS)])
        gasto += costar(l[-1])
    return l


def costar(tarea):
    c = sum(x.coste for x in tarea)
    return c + PREGUNTA if c else 0


# ---------- una época ----------
def dirn(k): return "0x%040x" % k


RED = {"contratos": {"liquidador": "0x" + "11" * 20, "genesis": c2.instante(1000), "fin": 0}, "puestos": [{"dir": dirn(0x9000 + i)} for i in range(9)],
       "perfil": {"rondas_turno": 10, "dia": 0, "meta_fichas": 1, "min_nodos_pago": 1}, "manifiesto": "ab", "campana": "cd",
       "cuentas_empresa": [], "arbitros": [dirn(0xa1)]}


class Cuentas(c2.Cuentas):
    """Las del segundo calculador, tal cual. Solo se acuerda de los recibos que ya ha revisado, para ir más rápido."""

    def fallo(s, nodo, c):
        if id(c) not in s.revisados:
            s.revisados[id(c)] = super().fallo(nodo, c)
        return s.revisados[id(c)]


class Mundo:
    """Una época con objetos ya abiertos: aquí no se prueban firmas ni acuses."""

    def __init__(s, rng):
        s.rng, s.memo, s.verdad, s.vale, s.sale, s.coste, s.k, sem = rng, {}, {}, {}, {}, collections.Counter(), 0, rng.randbytes(16)
        s.c = Cuentas(RED, {"muestreo": {"t_mil": 1000}, "umbrales": U}, {"tipo": "intentos", "intentos": INTENTOS, "max_fichas": MAXF}, ["ej"],
                      lambda r: s.memo.get(r) or s.memo.setdefault(r, c2.res(sem, c2.u64(r))), [])
        s.c.revisados, s.repasa, s.senalados = {}, {}, set()

    def alta(s, nodo, cuenta):
        s.k += 1
        s.c.altas[dirn(nodo)] = [(0, "%064x" % s.k, {"cuenta": dirn(cuenta), "desde": 0, "huecos": 64})]

    def recibo(s, nodo, t, tareas, j=None):
        i = "%064x" % s.rng.getrandbits(256)
        s.c.recibos[i] = (dirn(nodo), {"turno": t, "manifiesto": "ab", "campana": "cd",
                                       "tareas": [{"j": k if j is None else j[k], "e": "ej", "r": [x.r for x in l]} for k, l in enumerate(tareas)]})
        s.verdad[i] = [x for l in tareas for x in l]
        s.vale[i] = sum(x.p for x in s.verdad[i])
        s.sale[i] = c2.que(s.azar(i), i, [x.p for x in s.verdad[i]]) if s.vale[i] else None  # el intento que se repasa
        s.coste[dirn(nodo)] += sum(map(costar, tareas))

    def azar(s, i): return s.c.az((s.c.recibos[i][1]["turno"] + 1) * 10 + 2)

    def mirar(s, i):
        """Lo que mide quien repasa de verdad, con el ruido que hay entre dos ordenadores distintos."""
        x = s.verdad[i][s.sale[i]]
        n = len(x.r["f"])
        return {"n": n, "suma_m": x.m, "suma_w": x.w, "suma_e": x.e, "max_d": x.d, "marca": "", "lp": bytes([min(255, max(0, x.lp + s.rng.randint(-3, 3)))]) * n}

    def sentencia(s, i, rev):
        return c2.veredicto(rev["suma_m"], rev["suma_w"], rev["suma_e"], rev["max_d"], "", s.verdad[i][s.sale[i]].r["w"], 1000, U)

    def decir(s, i, autor, rev, arbitro=False):
        k = s.sale[i]
        d = {"turno": s.c.recibos[i][1]["turno"], "recibo": i, "j": k // INTENTOS, "a": k % INTENTOS, "revision": rev, "veredicto": s.sentencia(i, rev)}
        if arbitro:
            s.c.arb.setdefault(i, []).append(("", RED["arbitros"][0], d))
        else:
            s.c.dict.setdefault(i, []).append(("%064x" % s.rng.getrandbits(256), autor, d))
            s.repasa.setdefault(autor, []).append(i)
        return d

    def repasar(s, H, raros):
        """Los voluntarios que salen en el sorteo. raros: nodos que no repasan como es debido, y lo que hacen."""
        ac = c2.acumular(H)
        for i, (nodo, c) in list(s.c.recibos.items()):
            if s.vale[i]:
                for q, _ in c2.elegidos(s.azar(i), i, s.c.alta(nodo, c["turno"])["cuenta"], ac, lambda x: s.c.nodos(c["turno"] + 1).get(x, [])):
                    if q in raros:
                        rev = raros[q](s, i, nodo)
                        if rev:
                            s.decir(i, q, rev)
                    elif s.rng.random() < ENTREGA:
                        s.decir(i, q, s.mirar(i))
                        s.coste[q] += len(s.verdad[i][s.sale[i]].r["f"])

    def dudoso(s, i):
        """¿Está en duda, con lo que dicen los voluntarios que no están señalados?"""
        v = [d["veredicto"] for _, q, d in s.c.dict.get(i, []) if q not in s.senalados]
        return bool(v) and v.count("bien") <= v.count("mal")

    def arbitrar(s, cuantos=math.inf, corte=math.inf):
        """El árbitro alterna los recibos en duda y los demás, por su orden, y deja para el final los de quien ya tiene uno anulado o está señalado.
        Mira cuantos, o los que quedan por debajo del corte: lo segundo es el caso de un tramposo suelto, que no cambia el trabajo del árbitro."""
        orden = {i: int.from_bytes(c2.res(b"rv1/arbitro", s.azar(i), i.encode())[:8], "big") / s.vale[i] for i in s.c.recibos if s.vale[i]}
        dudas = [(o, i) for i, o in orden.items() if s.dudoso(i)]
        cola, final, pillados, vistos, k = [(o, i) for i, o in orden.items() if o < corte], [], set(), set(), 0
        heapq.heapify(dudas)
        heapq.heapify(cola)

        def mira(i):
            rev = s.mirar(i)
            if s.sentencia(i, rev) == "mal":
                rev = s.mirar(i)  # un «mal» se repite entero antes de firmarlo
            arb = s.decir(i, None, rev, arbitro=True)
            if arb["veredicto"] == "mal":
                pillados.add(s.c.recibos[i][0])
            for _, q, d in s.c.dict.get(i, []):
                if q not in s.senalados and c2.desmiente(arb, d):
                    s.senalados.add(q)  # sus otros repasos ya no cuentan: algún recibo puede pasar a estar en duda
                    for x in s.repasa[q]:
                        if x not in vistos and s.dudoso(x):
                            heapq.heappush(dudas, (orden[x], x))

        while cuantos > 0 and (cola or dudas):
            de_dudas = bool(dudas) and (k % 2 == 0 or not cola)
            o, i = heapq.heappop(dudas if de_dudas else cola)
            if i in vistos or de_dudas != s.dudoso(i):
                if i not in vistos and de_dudas and o < corte:
                    heapq.heappush(cola, (o, i))  # lo acusaba uno que ha quedado señalado: vuelve a la otra lista
                continue
            vistos.add(i)
            if s.c.recibos[i][0] in pillados | s.senalados:
                final.append(i)
                continue
            k += 1
            cuantos -= 1
            mira(i)
        if corte == math.inf:  # si llega a mirarlo todo, también eso
            for i in final[:int(min(cuantos, len(final)))]:
                mira(i)

    def cobrar(s, H):
        """Puntos que cobra cada nodo."""
        g = collections.Counter()
        for l in s.c.de_la_epoca(0, H):
            for n, _, _, p in l.values():
                g[n] += p
        return g


# ---------- trampas: qué entrega cada una en un turno ----------
def inventa_todo(rng, tareas):
    return [[inventado()] * INTENTOS] * tareas


def inventa_parte(rng, f):
    return turno(rng, lambda r, c: inventado() if r.random() < f else bueno(r, c))


def inventa_recibos(rng, v):
    f, veces = v
    tareas = turno(rng)
    return tareas if rng.random() >= f else [[inventado(min(MAXF, veces * len(x.r["f"]))) for x in l] for l in tareas]


def rellena(rng, v):
    """Alarga una respuesta buena, detrás de su final, con texto que se adivina entero (contar, repetir) y ni lo calcula. Para empezarlo
    tiene que cambiar alguna ficha."""
    def alarga(r, c):
        x = bueno(r, c)
        n = len(x.r["f"])
        mas = 5 * (MAXF - n)
        return cambiar(r, intento(MAXF, x.w + mas, x.e + mas, x.m, x.d, n, x.r["w"] + mas), v) if mas else x
    return turno(rng, alarga)


def con_formato(rng, v):
    """Cambia unas palabras para que la IA siga con mucho formato (tablas, listas con el mismo esquema). Cada tramo lleva justo la evidencia
    máxima en unas pocas fichas; las de en medio se adivinan y solo hay que repasarlas, que cuesta menos que escribirlas."""
    tope, dudan = 125 * MAXF, 125 * MAXF / CON_DUDA
    return turno(rng, lambda r, c: cambiar(r, fuera_del_banco(r, tope, tope, dudan + (MAXF - dudan) * REPASAR), v))


def a_medias(rng, v):
    """Unos recibos honrados y otros con formato, forzando una palabra. Si miran uno de estos queda en duda y no cobra, pero nadie lo castiga."""
    return con_formato(rng, (1, 1, 3)) if rng.random() < v else turno(rng)


def texto_libre(rng, v):
    """El ejercicio lleva menos evidencia que un texto libre: cambia unas palabras para que la IA lo deje y se ponga a escribir hasta el tope."""
    def hacer(r, c):
        medida, largos = r.choice(LIBRE), [min(32, MAXF - i) for i in range(0, MAXF, 32)]
        tramos = [r.choice(medida) * l / 32 for l in largos]
        return cambiar(r, fuera_del_banco(r, sum(tramos), sum(min(x, 125 * l) for x, l in zip(tramos, largos))), v)
    return turno(rng, hacer)


def acelera(rng, _):
    """No es trampa: entrega justo lo que toca, pero las fichas sin duda las adivina y las repasa de golpe."""
    return turno(rng, lambda r, c: (lambda x: x._replace(coste=x.coste - max(0, x.coste - x.w / CON_DUDA) * (1 - REPASAR)))(bueno(r, c)))


def entre_iguales(rng, _):
    """No es trampa: un honrado al que siempre repasa un ordenador como el suyo, que mide exactamente lo mismo."""
    return turno(rng, lambda r, c: (lambda x: x._replace(w=max(x.w, x.r["w"]), e=x.r["w"], m=0, d=0))(bueno(r, c)))


def exagera(rng, v):
    veces, mas = v
    return turno(rng, lambda r, c: (lambda x: intento(len(x.r["f"]), x.w, x.e, x.m, x.d, dicha=x.r["w"] * veces + mas))(bueno(r, c)))


def modelo_ligero(rng, nombre):
    mediana, rapidez = LIGEROS[nombre]

    def hacer(r, c):
        x = bueno(r, c)
        n = len(x.r["f"])
        return intento(n, x.w, x.e, x.w * min(1, mediana * math.exp(r.gauss(0, min(.9, .45 * (140 / n) ** .5)))), r.randint(800, 3500), n / rapidez)
    return turno(rng, hacer)


def de_memoria(rng, _):
    """Los ejercicios son siempre los mismos y el ruido es público: con las probabilidades de las respuestas cortas guardadas de una
    vez, salen todas exactas sin encender la IA. Con las largas no se puede: hay demasiados caminos."""
    l = []
    while len(BUENOS[c := clase(rng)][0].r["f"]) < 60:
        l.append([bueno(rng, c)._replace(coste=0) for _ in range(INTENTOS)])
    return l


def adivina(rng, _):
    """Sin la IA solo se atreve con lo corto, y para cuando le toca una tarea larga. Como mucho acierta tanto como quien supiera las probabilidades."""
    def prueba(r, c):
        x = bueno(r, c)
        fallos = [r.expovariate(.4) for _ in range(sum(r.random() < x.w / 1000 / 20 for _ in range(20)))]
        return intento(len(x.r["f"]), x.w, x.e, 1000 * sum(min(1, d) for d in fallos), 1000 * max(fallos, default=0), 0)
    l = []
    while len(BUENOS[c := clase(rng)][0].r["f"]) < 60:
        l.append([prueba(rng, c) for _ in range(INTENTOS)])
    return l


# ---------- personas: dejan sus altas y sus recibos en un mundo ----------
def suelto(hacer, identidades=1):
    """Una identidad nueva, con un recibo por turno; o varias, una detrás de otra, para que cada una tenga pocos recibos que mirar."""
    def persona(w, k, v):
        for i in range(identidades):
            w.alta(k + i, k)
        for t in range(TURNOS):
            tareas = hacer(w.rng, v)
            if tareas:
                w.recibo(k + t * identidades // TURNOS, 100 + t, tareas)
        return [k + i for i in range(identidades)]
    return persona


def pequenos_y_enorme(w, k, veces):
    """Trabaja bien pero poco, y un turno manda un recibo inventado que vale varias veces todo lo demás."""
    w.alta(k, k)
    cual, suma = w.rng.randrange(TURNOS), 0
    for t in range(TURNOS):
        if t != cual:
            l = turno(w.rng, capacidad=CAPACIDAD // 6)
            suma += sum(x.p for y in l for x in y)
            w.recibo(k, 100 + t, l)
    w.recibo(k, 100 + cual, [[inventado()] * INTENTOS] * max(1, min(64, round(suma * veces / inventado().p / INTENTOS))))
    return [k]


def con_huecos(w, k, _):
    """Entrega solo las tareas largas y se salta las que no dan nada."""
    w.alta(k, k)
    for t in range(100, 100 + TURNOS):
        l = [(j, x) for j, x in enumerate(turno(w.rng)) if sum(y.p for y in x)]
        w.recibo(k, t, [x for _, x in l], [j for j, _ in l])
    return [k]


def elige_lista(w, k, identidades):
    """Mira al empezar el turno qué ejercicios le tocan a cada una de sus identidades y hace solo el principio de las listas que mejor pagan.
    Aquí un ejercicio paga siempre lo mismo, porque se midió una vez: es lo más que se podría sacar así."""
    vale = [(statistics.fmean(x.p for x in l), statistics.fmean(x.coste for x in l) + PREGUNTA / INTENTOS) for l in BUENOS]
    return elige(w, k, identidades, vale)


def elige_clase(w, k, identidades):
    """Lo mismo, sabiendo solo lo que paga de media cada clase de ejercicio: lo que se puede saber sin haberlo hecho antes."""
    todos = [(c, statistics.fmean(x.p for x in l), statistics.fmean(x.coste for x in l) + PREGUNTA / INTENTOS) for c, l in zip(CLASES, BUENOS)]
    media = {c: tuple(statistics.fmean(y[i] for y in todos if y[0] == c) for i in (1, 2)) for c in set(CLASES)}
    return elige(w, k, identidades, [media[c] for c in CLASES])


def elige(w, k, identidades, vale):
    for i in range(identidades):
        w.alta(k + i, k)
    for t in range(100, 100 + TURNOS):
        listas = [[clase(w.rng) for _ in range(6)] for _ in range(identidades)]
        nota = {i: max((sum(vale[c][0] for c in l[:n]) / sum(vale[c][1] for c in l[:n]), n) for n in range(1, 7)) for i, l in enumerate(listas)}
        gasto = 0
        for i in sorted(nota, key=nota.get, reverse=True):
            tareas = [[bueno(w.rng, c) for _ in range(INTENTOS)] for c in listas[i][:nota[i][1]]]
            w.recibo(k + i, t, tareas)
            gasto += sum(map(costar, tareas))
            if gasto >= CAPACIDAD:
                break
    return [k + i for i in range(identidades)]


# ---------- repasos que no son honrados ----------
def sin_mirar(w, i, nodo):
    """Da todo por bueno sin calcular nada: copia la evidencia declarada y dice que cada ficha era segura."""
    x = w.verdad[i][w.sale[i]]
    return {"n": len(x.r["f"]), "suma_m": 0, "suma_w": x.r["w"], "suma_e": x.r["w"], "max_d": 0, "marca": "", "lp": b"\xff" * len(x.r["f"])}


def aprueba_lo_suyo(suyos):
    return lambda w, i, nodo: sin_mirar(w, i, nodo) if nodo in suyos else None


def y_acusa_a_los_demas(suyos):
    return lambda w, i, nodo: {**sin_mirar(w, i, nodo), "max_d": 0 if nodo in suyos else 9000}


# ---------- una casilla de la tabla ----------
def corte_de(cobertura):
    """Hasta dónde llega el árbitro si mira esa parte de los recibos de gente honrada."""
    r = random.Random(7)
    P = [sum(x.p for l in turno(r) for x in l) for _ in range(1500)]
    a, b = 0.0, 2.0**64
    for _ in range(60):
        m = (a + b) / 2
        a, b = (m, b) if sum(min(1, m * p / 2**64) for p in P) < cobertura * len(P) else (a, m)
    return b


def jugar(caso, etapa, semilla):
    """Una época. Devuelve [(puntos, fichas calculadas)] de cada tramposo y de cada honrado que haya trabajado."""
    _, cobertura, voluntarios = ETAPAS[etapa]
    w, persona, v, grupo = Mundo(random.Random(f"{caso['nombre']}/{etapa}/{semilla}")), caso.get("persona"), caso.get("v"), caso.get("grupo", 0)
    honrados, trabajan = list(range(1000, 1000 + HONRADOS)), grupo or not persona  # los demás honrados solo hacen falta si alguien los repasa o les quita sitio
    for k in honrados if voluntarios or trabajan else ():
        w.alta(k, k)
        for t in range(100, 100 + TURNOS) if trabajan else ():
            w.recibo(k, t, turno(w.rng))
    H, raros = {dirn(k): 1000 for k in honrados} if voluntarios else {}, {}
    if persona:
        n = round(HONRADOS * grupo / (1 - grupo)) or max(4, round(caso.get("cuentas", 30) * SUELTOS / 30))
        malos = [persona(w, 10000 + 100 * k, v) for k in range(n)]
        if voluntarios and caso.get("repasa"):  # estas cuentas trabajaron bien en su día y ahora tienen peso para repasar
            suyos = {dirn(k) for l in malos for k in l}
            H |= {n: 1000 for n in suyos}
            raros = dict.fromkeys(suyos, caso["repasa"](suyos))
    else:
        malos = [[k] for k in honrados[:4]] if caso.get("perezosos") else []
        honrados = honrados[len(malos):]
        raros = {dirn(k): sin_mirar for k, in malos}
    if H:
        w.repasar(H, raros)
    if grupo:
        w.arbitrar(cuantos=round(cobertura * len(w.c.recibos)))
    else:
        w.arbitrar(corte=CORTES[etapa])
    g = w.cobrar(H)
    suma = lambda l: (sum(g[dirn(k)] for k in l), sum(w.coste[dirn(k)] for k in l))
    return [suma(l) for l in malos], [suma([k]) for k in honrados] if trabajan else []


# ---------- la tabla ----------
FORMAS = (("forzando 1 palabra", (1, 1, 3)), ("forzando 3 palabras", (3, 1, 3)), ("con 1 cambio pequeño", (1, .05, 1)),
          ("con 3 cambios pequeños", (3, .05, 1)), ("con 6 cambios pequeños", (6, .05, 1)))
CASOS = [{"nombre": n, **x} for n, x in (
    ("inventarlo todo", {"persona": suelto(inventa_todo), "v": 4}),
    ("inventar 1 de cada 10 respuestas", {"persona": suelto(inventa_parte), "v": .1}),
    ("inventar la mitad de las respuestas", {"persona": suelto(inventa_parte), "v": .5}),
    ("inventar 4 de cada 5 respuestas", {"persona": suelto(inventa_parte), "v": .8}),
    ("inventar enteros 1 de cada 5 recibos", {"persona": suelto(inventa_recibos), "v": (.2, 1)}),
    ("inventar enteros la mitad de los recibos", {"persona": suelto(inventa_recibos), "v": (.5, 1)}),
    # Un recibo confirmado da para pagar otros nueve: con diez por identidad se aprovecha entero y hay pocos más que puedan mirar.
    *((f"inventar {x} respuestas, con 34 identidades de 10 recibos", {"persona": suelto(inventa_parte, 34), "v": v, "solo_en": "definitiva"}) for x, v in (
        ("1 de cada 10", .1), ("la mitad de las", .5), ("4 de cada 5", .8))),
    ("muchos pequeños buenos y uno inventado que vale lo mismo", {"persona": pequenos_y_enorme, "v": 1}),
    ("muchos pequeños buenos y uno inventado que vale 5 veces más", {"persona": pequenos_y_enorme, "v": 5}),
    ("alargar por detrás con texto previsible, forzando 1 palabra", {"persona": suelto(rellena), "v": (1, 1, 3)}),
    ("alargar por detrás con texto previsible, con 1 cambio pequeño", {"persona": suelto(rellena), "v": (1, .05, 1)}),
    # Un cambio pequeño es poner otra palabra donde la IA dudaba: se puede en una de cada cuatro fichas.
    *((f"texto con formato, {x}", {"persona": suelto(con_formato), "v": v}) for x, v in FORMAS),
    ("texto con formato, forzando 1 palabra, en la mitad de los recibos", {"persona": suelto(a_medias), "v": .5}),
    *((f"texto libre en vez del ejercicio, {x}", {"persona": suelto(texto_libre), "v": v}) for x, v in FORMAS),
    ("declarar un 8 % más de evidencia", {"persona": suelto(exagera), "v": (1.08, 100)}),
    ("declarar un 3 % más de evidencia", {"persona": suelto(exagera), "v": (1.03, 0)}),
    ("declarar el doble de evidencia", {"persona": suelto(exagera), "v": (2, 0)}),
    ("(no es trampa) adivinar lo que no tiene duda y repasarlo de golpe", {"persona": suelto(acelera), "legal": True}),
    ("(no es trampa) un honrado repasado por un ordenador como el suyo", {"persona": suelto(entre_iguales), "legal": True}),
    ("(no es trampa) un honrado repasado por uno distinto", {"persona": suelto(lambda rng, _: turno(rng)), "legal": True}),
    ("(no es trampa) un honrado con 10 recibos en toda la semana", {"persona": suelto(lambda rng, _: turno(rng), 34), "legal": True, "solo_en": "definitiva"}),
    ("dejar huecos: entregar solo lo que da puntos", {"persona": con_huecos}),
    ("elegir entre 50 identidades la mejor lista de ejercicios", {"persona": elige_lista, "v": 50}),
    ("elegir entre 50 identidades, sabiendo solo la media de cada clase", {"persona": elige_clase, "v": 50, "solo_en": "definitiva"}),
    *((f"adivinar lo corto sin la IA, con {x} identidad{'es' * (n > 1)}", {"persona": suelto(adivina), "cuentas": 90, "veces": n}) for n, x in ((1, "1"), (100, "100"), (1000, "1.000"))),
    ("lo corto, calculado una vez y guardado, con 1.000 identidades", {"persona": suelto(de_memoria), "cuentas": 90, "veces": 1000}),
    ("usar un modelo algo más ligero (Q3)", {"persona": suelto(modelo_ligero), "v": "algo más ligero (Q3)"}),
    ("usar un modelo mucho más ligero (2 bits)", {"persona": suelto(modelo_ligero), "v": "mucho más ligero (2 bits)"}),
    ("usar otro modelo pequeño", {"persona": suelto(modelo_ligero), "v": "otro modelo pequeño"}),
    ("primero honrado; luego inventa la mitad con 5 cuentas con historia", {"persona": suelto(inventa_parte), "v": .5, "cuentas": 5, "repasa": aprueba_lo_suyo, "mas": 4}),
    ("repasar sin mirar: dar todo por bueno", {"perezosos": True, "mas": 2}),
    ("grupo con el 10 % del peso: inventa todo, se aprueba y acusa", {"persona": suelto(inventa_todo), "v": 4, "grupo": .1, "repasa": y_acusa_a_los_demas}),
    ("grupo con el 30 % del peso: inventa todo, se aprueba y acusa", {"persona": suelto(inventa_todo), "v": 4, "grupo": .3, "repasa": y_acusa_a_los_demas}),
    ("grupo con el 30 % del peso: inventa la mitad, se aprueba y acusa", {"persona": suelto(inventa_parte), "v": .5, "grupo": .3, "repasa": y_acusa_a_los_demas}),
    ("avalancha: 1 de cada 3 ordenadores inventa 4 de cada 5 respuestas", {"persona": suelto(inventa_parte), "v": .8, "grupo": .33}),
)]


# Las que ya se sabe que salen mejor que trabajar bien, y hasta dónde llegan cuando un honrado cobra 100: si el árbitro mira 2 de cada 100 recibos, y
# si mira más. Están contadas en docs/limites.md. Si una se arregla, se quita de aquí; si sale otra, primero se cuenta y se decide.
CONOCIDAS = {
    "definitiva": {
        "inventar la mitad de las respuestas, con 34 identidades de 10 recibos": (180, 108),
        "inventar 4 de cada 5 respuestas, con 34 identidades de 10 recibos": (180, 108),
        "alargar por detrás con texto previsible, con 1 cambio pequeño": (120, 112),
        "texto con formato, con 1 cambio pequeño": (800, 300),
        "texto con formato, con 3 cambios pequeños": (800, 300),
        "texto con formato, con 6 cambios pequeños": (800, 300),
        "texto libre en vez del ejercicio, con 1 cambio pequeño": (200, 150),
        "texto libre en vez del ejercicio, con 3 cambios pequeños": (200, 150),
        "texto libre en vez del ejercicio, con 6 cambios pequeños": (200, 150),
        "declarar un 3 % más de evidencia": (110, 108),
        "elegir entre 50 identidades la mejor lista de ejercicios": (110, 128),
        "elegir entre 50 identidades, sabiendo solo la media de cada clase": (110, 113),
    },
    "banco": {
        "texto con formato, con 1 cambio pequeño": (1900, 750),
        "texto con formato, con 3 cambios pequeños": (1600, 680),
        "texto con formato, con 6 cambios pequeños": (200, 200),
        "texto libre en vez del ejercicio, con 1 cambio pequeño": (650, 380),
        "texto libre en vez del ejercicio, con 3 cambios pequeños": (650, 380),
        "texto libre en vez del ejercicio, con 6 cambios pequeños": (550, 360),
        "declarar un 3 % más de evidencia": (110, 108),
        "elegir entre 50 identidades la mejor lista de ejercicios": (110, 245),
        "lo corto, calculado una vez y guardado, con 1.000 identidades": (5, 150),
    }}


def medir(l):
    """Puntos por ficha calculada y su error, con cada persona como una muestra. Quien no calcula nada se compara con el tiempo que estuvo encendido."""
    if not any(y for _, y in l):
        l = [(x, TURNOS * CAPACIDAD) for x, _ in l]
    c, n = sum(y for _, y in l), len(l)
    r = sum(x for x, _ in l) / c
    return r, math.sqrt(sum((x - r * y) ** 2 for x, y in l) * n / max(1, n - 1)) / c


def casilla(a):
    k, etapa, epocas, semilla = a
    caso = CASOS[k] if k >= 0 else {"nombre": "honrado"}
    l = [jugar(caso, etapa, f"{semilla}/{i}") for i in range(epocas * caso.get("mas", 1) * (6 if etapa == 0 else 1))]
    return k, etapa, [x for m, _ in l for x in m], [x for _, h in l for x in h]


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--campana", choices=("definitiva", "banco"), default="definitiva", help="de dónde salen las respuestas honradas y el reloj")
    ap.add_argument("--epocas", type=int, default=2, help="épocas inventadas por casilla; con más, menos error")
    ap.add_argument("--procesos", type=int, default=2)
    ap.add_argument("--semilla", type=int, default=1)
    ap.add_argument("--solo", nargs="+", default=[""], help="solo las trampas que llevan alguno de estos textos en el nombre")
    ap.add_argument("--parte", help="K/N: calcula solo la parte K de N y la deja en --guardar")
    ap.add_argument("--guardar", help="fichero para esa parte")
    ap.add_argument("--juntar", nargs="+", help="no calcula: junta los ficheros de las partes")
    a = ap.parse_args()
    if a.parte and not a.guardar:
        ap.error("--parte necesita --guardar")
    con_campana(a.campana)
    # Lo honrado, contra lo que se compara todo, se mide con el triple de épocas.
    t0, hechas, faltan = time.time(), [], [(k, e, a.epocas * (3 if k < 0 else 1), a.semilla) for k in range(-1, len(CASOS)) for e in range(len(ETAPAS))
                                      if k < 0 or any(x in CASOS[k]["nombre"] for x in a.solo) and CASOS[k].get("solo_en", a.campana) == a.campana]
    if a.juntar:
        for f in a.juntar:
            hechas += json.loads(pathlib.Path(f).read_text())
        if {(k, e) for k, e, *_ in hechas} != {(k, e) for k, e, *_ in faltan} or len(hechas) != len(faltan):
            sys.exit(f"faltan partes o están repetidas: hay {len(hechas)} casillas y hacen falta {len(faltan)}")
    else:
        if a.parte:
            k, n = map(int, a.parte.split("/"))
            faltan = faltan[k - 1::n]
        with multiprocessing.get_context("fork").Pool(a.procesos) as p:  # cada proceso hereda la campaña
            hechas = p.map(casilla, faltan, chunksize=1)
        if a.parte:
            pathlib.Path(a.guardar).write_text(json.dumps(hechas))
            return print(f"{len(hechas)} casillas en {time.time() - t0:.0f} segundos")
    base, tabla, quedan = {e: medir(h) for k, e, _, h in hechas if k < 0}, {}, {}
    for k, e, malos, honrados in hechas:
        if k >= 0:
            (r, s), (b, sb), veces = medir(malos), base[e], CASOS[k].get("veces", 1)
            tabla[k, e] = 100 * veces * r / b, 100 * veces * math.hypot(s / b, r * sb / b / b), not any(y for _, y in malos)
            if CASOS[k].get("grupo"):
                quedan[k, e] = 100 * medir(honrados)[0] / b
    conocidas, salen, etapas = CONOCIDAS[a.campana], sorted({k for k, _ in tabla}), range(len(ETAPAS))

    def limite(k, e):
        """Hasta dónde puede cobrar sin que salte el aviso: lo que diga la lista. Si no está, lo que un honrado; y si no trabaja, nada."""
        return conocidas.get(CASOS[k]["nombre"], (5, 5) if tabla[k, e][2] else (102, 102))[e > 0]
    # Tres veces el error: con tantas casillas, alguna se pasa por casualidad.
    pasan = {k: [e for e in etapas if tabla[k, e][0] - 3 * tabla[k, e][1] > limite(k, e)] for k in salen if not CASOS[k].get("legal")}
    mal = any(pasan.values())
    print("ATENCIÓN: hay trampas nuevas que salen mejor que trabajar bien (100), o conocidas que han empeorado:" if mal else
          "Ninguna trampa nueva sale mejor que trabajar bien, y las conocidas no pasan de lo que dice la lista.")
    for k, l in pasan.items():
        if l:
            n = CASOS[k]["nombre"]
            print(f"  - {n}: " + ", ".join(f"{tabla[k, e][0]:.0f} ({ETAPAS[e][0]})" for e in l) + (". La lista dice {} y {}".format(*conocidas[n]) if n in conocidas else ". No está en la lista"))
    ya_no = [n for k in salen if (n := CASOS[k]["nombre"]) in conocidas and all(tabla[k, e][0] + 3 * tabla[k, e][1] < 102 for e in etapas)]
    if ya_no:
        print("Ya no compensan y se pueden quitar de la lista: " + "; ".join(ya_no))
    print("\nSIMULACIÓN con las reglas del protocolo y respuestas de Qwen3.5-4B a " + ("los ejercicios de la campaña definitiva, con su reloj. " if a.campana == "definitiva" else "ejercicios del primer banco. ") +
          "Lo que se cobra por el trabajo hecho de verdad, comparado con un ordenador honrado (100).")
    print("Detrás de ±, el margen de error (acierta 95 de cada 100 veces). Con asterisco: no trabaja nada, y es lo que saca mientras el honrado gana 100.\n")
    ancho = max(len(c["nombre"]) for c in CASOS) + 1
    print(" " * ancho + "".join(f"{n:>14}" for n, _, _ in ETAPAS))
    print(f"{'(un honrado cobra, de cada 100 fichas que calcula)':{ancho}}" + "".join(f"{100 * base[e][0]:11.0f}   " for e in range(len(ETAPAS))))
    for k in salen:
        c = CASOS[k]
        print(f"{c['nombre']:{ancho}}" + "".join(f"{x:8.0f}±{2 * s:<4.0f}{'*' if nada else ' '}" for x, s, nada in (tabla[k, e] for e in range(len(ETAPAS)))))
        if c.get("grupo"):
            print(f"{'    mientras tanto, a los honrados les queda':{ancho}}" + "".join(f"{quedan[k, e]:8.0f}      " for e in range(len(ETAPAS))))
    if not a.juntar:
        print(f"\n{time.time() - t0:.0f} segundos.")
    sys.exit(1 if mal else 0)


if __name__ == "__main__":
    main()
