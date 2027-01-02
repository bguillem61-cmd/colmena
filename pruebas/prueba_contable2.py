#!/usr/bin/env python3
"""Casos pequeños escritos a mano a partir de spec/PROTOCOLO.md (secciones 4 y 5) y spec/MOTOR.md (sección 6).

  prueba_contable2.py            (solo la biblioteca de Python, unos segundos)
"""
import base64, contextlib, hashlib, http.server, io, json, os, pathlib, sys, tempfile, threading, unittest, unittest.mock

sys.dont_write_bytecode = True
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import contable2 as c2  # noqa: E402

U = {"r_bien": 50, "r_mal": 200, "min_w": 10000, "salto_d": 1000, "castigos": False}
LIQ, FONDO = "0x" + "11" * 20, "0x" + "fd" * 20


def dirn(k): return "0x%040x" % k
def idn(k): return "%064x" % k


class Epoca:
    """Una época inventada de 23 turnos (del 100 al 123), con los objetos ya abiertos: aquí no se prueban las firmas."""

    def __init__(s, historia=None, ref=None, empresa=(), arbitros=(0xa1,), intentos=2, minimo=1, tipo="intentos"):
        red = {"contratos": {"liquidador": LIQ, "fondo": FONDO, "genesis": c2.instante(1000), "fin": 0}, "puestos": [{"dir": dirn(0x9000 + i)} for i in range(9)],
               "perfil": {"rondas_turno": 10, "dia": 100, "meta_fichas": 1, "min_nodos_pago": minimo}, "manifiesto": "ab", "campana": "cd",
               "cuentas_empresa": [dirn(x) for x in empresa], "arbitros": [dirn(x) for x in arbitros]}
        s.c = c2.Cuentas(red, {"muestreo": {"t_mil": 1000}, "umbrales": U}, {"tipo": tipo, "intentos": intentos, "max_fichas": 100}, ["ej"],
                         lambda r: c2.res(b"azar", c2.u64(r)), [])
        s.h, s.k = {"ref": ref, "puntos": {dirn(c): p for c, p in (historia or {}).items()}}, 5000

    def alta(s, nodo, cuenta, desde=0, huecos=8):
        s.k += 1
        s.c.altas.setdefault(dirn(nodo), []).append((desde, idn(s.k), {"cuenta": dirn(cuenta), "desde": desde, "huecos": huecos}))
        return s

    def recibo(s, k, nodo, turno, *tareas, **cambios):
        """tareas: una lista de (fichas, evidencia en milésimas) por hueco."""
        c = {"turno": turno, "manifiesto": "ab", "campana": "cd", **cambios,
             "tareas": [{"j": j, "e": "ej", "r": [{"f": [7] * n, "x": "largo" if n == 100 else "eog", "w": w} for n, w in x]} for j, x in enumerate(tareas)]}
        s.c._recibo(idn(k), dirn(nodo), c)
        return s

    def toca(s, k):
        """Intento que se repasa de un recibo y sus fichas y evidencia."""
        c = s.c.recibos[idn(k)][1]
        l = [(x["j"], a, len(r["f"]), r["w"]) for x in c["tareas"] for a, r in enumerate(x["r"])]
        return l[c2.que(s.c.az((c["turno"] + 1) * 10 + 2), idn(k), [c2.puntos(n, w) for *_, n, w in l])]

    def tres(s, k):
        """Nodos que pueden repasar un recibo, en orden."""
        nodo, c = s.c.recibos[idn(k)]
        t = c["turno"]
        return [int(n, 16) for n, _ in c2.elegidos(s.c.az((t + 1) * 10 + 2), idn(k), s.c.alta(nodo, t)["cuenta"], c2.acumular(s.h["puntos"]), lambda x: s.c.nodos(t + 1).get(x, []))]

    def repaso(s, autor, k, dice, arbitro=False, id=None, ja=None, lp=100, entera=None, tramos=None, texto=None, fichas=None, turno=None):
        """Un repaso del intento que toca (o de ja) que sale bien, duda o mal por sus números. Si no se dice otra cosa, por
        tramos mide lo declarado y en la respuesta entera el doble, que es lo normal en un texto libre."""
        c = s.c.recibos[idn(k)][1]
        j, a, n, w = s.toca(k)
        if ja:
            j, a = ja
            n, w = len(c["tareas"][j]["r"][a]["f"]), c["tareas"][j]["r"][a]["w"]
        n = n if fichas is None else fichas
        s.k += 1
        r = {"n": n, "suma_m": 0, "suma_w": 2 * w if entera is None else entera, "suma_e": w if tramos is None else tramos, "max_d": {"bien": 0, "duda": 1001, "mal": 8001}[dice], "marca": "",
             "lp": base64.urlsafe_b64encode(bytes([lp] * n)).decode().rstrip("=")}
        d = {"turno": turno or c["turno"], "recibo": idn(k), "j": j, "a": a, "revision": r, "veredicto": texto or dice}
        if arbitro:
            s.c._arbitraje(idn(id or s.k), dirn(autor), d)
        else:
            s.c._dictamen(idn(id or s.k), dirn(autor), d)
        return s

    def vale(s, k, cuenta, pregunta, fichas, turno, nodo):
        """La cuenta paga unas fichas a quien contestó con ese nodo."""
        s.c._vale(idn(k), dirn(cuenta), {"cuenta": dirn(cuenta), "pregunta": idn(pregunta), "fichas": fichas, "turno": turno, "nodo": dirn(nodo)})
        return s

    def cuentas(s, presupuesto=10**9, antes=0, **k):
        s.i = r = s.c.informe(0, presupuesto, antes, historia=s.h, **k)
        s.texto = r["texto"].splitlines()
        s.r = {int(x.split()[1], 16): int(x.split()[5]) for x in s.texto if x[0] == "r" and x[1] == " "}
        s.d = {}
        for x in s.texto:
            if x[0] == "d":
                s.d.setdefault(int(x.split()[2], 16), []).append(int(x.split()[5]))
        return s


# Seis personas con historia: 21 a 26, cada una con el nodo 1021 a 1026. Quien trabaja es la cuenta 1 con el nodo 101.
def con_historia(**k):
    e = Epoca({c: 1000 for c in range(21, 27)}, 3, **k).alta(101, 1)
    for c in range(21, 27):
        e.alta(1000 + c, c)
    return e


class Reglas(unittest.TestCase):
    def test_puntos(s):
        """Los primeros 6000 de evidencia no se pagan; después, un punto por cada 125 y nunca más de uno por ficha."""
        for n, w, p in ((50, 0, 0), (50, 5999, 0), (50, 6000, 0), (50, 6001, 0), (50, 6124, 0), (50, 6125, 1), (97, 12249, 49), (97, 12250, 50), (512, 64125, 465),
                        (50, 12249, 49), (50, 12250, 50), (50, 99999, 50), (0, 9000, 0)):
            s.assertEqual(c2.puntos(n, w), p, (n, w))

    def test_veredicto(s):
        v = lambda m, w, d=0, marca="", dicha=None, t=1000: c2.veredicto(m, w, w, d, marca, w if dicha is None else dicha, t, U)
        for caso, sale in (
                ((300, 20000, 530), "bien"),  # dos ordenadores honrados
                ((0, 20000, 1000), "bien"), ((0, 20000, 1001), "duda"), ((0, 20000, 8000), "duda"), ((0, 20000, 8001), "mal"),
                ((509, 10000), "bien"), ((510, 10000), "duda"), ((2009, 10000), "duda"), ((2010, 10000), "mal"),  # R = 50, 51, 200, 201
                ((900, 5000), "bien"), ((901, 5000), "duda"), ((3000, 5000), "duda"), ((3001, 5000), "mal"),  # poca evidencia: cuenta m'
                ((500, 0), "bien"), ((501, 0), "duda"), ((2000, 0), "duda"), ((2001, 0), "mal"),
                ((0, 20000, 0, "fin"), "duda"),
                ((0, 10000, 0, "", 10800), "bien"), ((0, 10000, 0, "", 10801), "duda"), ((0, 10000, 0, "", 13000), "duda"), ((0, 10000, 0, "", 13001), "mal"),
                ((0, 0, 0, "", 300), "bien"), ((0, 0, 0, "", 301), "duda"), ((0, 0, 0, "", 500), "duda"), ((0, 0, 0, "", 501), "mal"),
                ((0, 0, 0, "", -1), "bien")):  # una conversación: nadie declara nada
            s.assertEqual(v(*caso), sale, caso)
        # Con otra temperatura, cada división corta los decimales y en ese orden: 248 → 223 → 200. De una vez saldría 201.
        s.assertEqual(v(2489, 10000, t=900), "duda")
        s.assertEqual(v(0, 20000, 32003, t=250), "duda")  # 8000,75 se queda en 8000
        s.assertEqual(v(0, 20000, 32004, t=250), "mal")

    def test_lo_declarado_se_compara_con_los_tramos(s):
        """Hay 40000 de evidencia en total, pero amontonada: por tramos solo cuentan 10000, y declarar más es mentir."""
        v = lambda dicha, m=0, w=40000, e=10000: c2.veredicto(m, w, e, 0, "", dicha, 1000, U)
        s.assertEqual([v(x) for x in (0, 10000, 10800, 10801, 13000, 13001, 40000)], ["bien", "bien", "bien", "duda", "duda", "mal", "mal"])
        s.assertEqual([v(x, e=0) for x in (300, 301, 500, 501)], ["bien", "duda", "duda", "mal"])
        s.assertEqual([v(x, e=9999) for x in (10798, 10799, 12998, 12999)], ["bien", "duda", "duda", "mal"])  # 10498,95 y 12498,75 pierden los decimales
        # Lo demás sigue saliendo de la evidencia entera. Con los 5000 de los tramos en su lugar saldría «duda», «bien» y «duda».
        s.assertEqual([v(5000, m, w, 5000) for m, w in ((950, 20000), (510, 10000), (2010, 10000))], ["bien", "duda", "mal"])

    def test_suma_e(s):
        """La evidencia por tramos es obligatoria, entera, y no puede pasar de la entera más que por el redondeo."""
        def repaso(**k):
            r = {"n": 2, "suma_m": 0, "suma_w": 200, "suma_e": 200, "max_d": 0, "marca": "", "lp": "AAA", **k}
            return {"turno": 1, "j": 0, "a": 0, "veredicto": "bien", "revision": {x: v for x, v in r.items() if v is not None}}
        c = Epoca().c
        for x in (0, 199, 200, 201):
            s.assertEqual(c.medido(repaso(suma_e=x))["revision"]["suma_e"], x)
        s.assertEqual(c.medido(repaso(suma_w=0, suma_e=1))["revision"]["suma_e"], 1)
        for x in (None, -1, 202, 40000, 200.0, "200", True):
            with s.assertRaises((ValueError, KeyError), msg=x):
                c.medido(repaso(suma_e=x))

    def test_vectores_de_historia(s):
        """Los mismos valores fijos que interno/sorteo/historia_test.go."""
        d = lambda i: "0x" + bytes([i >> 8, i & 255, 7]).hex().rjust(40, "0")
        az, i = bytes([5]) + bytes(31), "%064x" % 77
        nodos = lambda c: [c] if c == d(1) else [c, "0x" + (b"\1" + bytes.fromhex(c[36:])).hex().rjust(40, "0")]
        r = c2.elegidos(az, i, d(2), c2.acumular({d(1): 7, d(2): 11, d(3): 13, d(4): 17}), nodos)
        s.assertEqual(c2.que(az, i, [3, 0, 250, 41]), 2)
        s.assertEqual([n for n, _ in r], ["0x0000000000000000000000000000000001000307", "0x0000000000000000000000000000000000000107", "0x0000000000000000000000000000000001000407"])
        s.assertEqual(c2.elegidos(az, i, d(2), c2.acumular({}), nodos), [])
        s.assertEqual(c2.elegidos(az, i, d(2), c2.acumular({d(1): 0}), nodos), [])
        s.assertEqual(len(c2.elegidos(az, i, d(2), c2.acumular({d(1): 7, d(2): 11, d(3): 1}), nodos)), 2)

    def test_que_se_repasa(s):
        """Cada intento pesa 8 más sus puntos: es como sacar una papeleta de una bolsa con ese número de papeletas."""
        p, az = [0, 5, 0, 40], bytes(32)
        bolsa = [i for i, v in enumerate(p) for _ in range(8 + v)]
        for k in range(200):
            s.assertEqual(c2.que(az, idn(k), p), bolsa[int(hashlib.sha256(b"rv1/que" + az + idn(k).encode()).hexdigest()[:16], 16) % 77])

    def test_quien_cobra(s):
        x = lambda *l, senalado=False: sorted(c2.los_que_cobran([(chr(97 + i), p, e) for i, (p, e) in enumerate(l)], senalado))
        # 10 confirmados dejan pasar 90 sin comprobar: entra 50, no cabe 45 y sí cabe 40.
        s.assertEqual(x((50, "sin comprobar"), (10, "confirmado"), (45, "sin comprobar"), (40, "sin comprobar"), (1, "sin comprobar")), ["a", "b", "d"])
        s.assertEqual(x((90, "sin comprobar"), (10, "avalado")), ["a", "b"])
        s.assertEqual(x((91, "sin comprobar"), (10, "avalado")), ["b"])
        s.assertEqual(x((5, "sin comprobar"), (5, "en duda")), [])
        s.assertEqual(x((5, "en duda"), (5, "confirmado")), ["b"])
        # Con uno anulado, solo lo que avala el árbitro.
        s.assertEqual(x((5, "anulado"), (5, "confirmado"), (5, "avalado"), (5, "sin comprobar")), ["c"])
        # Con el nodo señalado, lo mismo aunque no tenga ninguno anulado.
        s.assertEqual(x((5, "sin comprobar"), (5, "confirmado"), (5, "avalado"), (5, "sin comprobar"), senalado=True), ["c"])


class EnUnaEpoca(unittest.TestCase):
    DOS = [(97, 12250), (97, 12250)]  # toda la evidencia que cabe en 97 fichas y el final: 6250 por encima de 6000 son 50 puntos por intento

    def test_solo_el_arbitro(s):
        """Sin historia no hay repasadores. Un recibo avalado deja cobrar hasta nueve veces lo suyo."""
        e = Epoca().alta(101, 1)
        for k in range(1, 13):
            e.recibo(k, 101, 99 + k, s.DOS)
        e.repaso(0xa1, 5, "bien", arbitro=True).cuentas()
        s.assertEqual(e.texto[0].split()[-1], "ref=-")
        s.assertEqual(e.r, {k: 100 if k <= 10 else 0 for k in range(1, 13)})  # el 5 y los nueve primeros de los demás
        s.assertEqual(e.c.cuantos, {"anulado": 0, "en duda": 0, "avalado": 1, "confirmado": 0, "sin comprobar": 11, "sin cobrar": 2, "señalados": 0})
        s.assertEqual(e.tres(5), [])

    def test_nadie_ha_mirado(s):
        e = Epoca().alta(101, 1).recibo(1, 101, 100, s.DOS).cuentas()
        s.assertEqual((e.r, e.texto[0].split()[2]), ({1: 0}, "red=" + LIQ))
        s.assertIn(" u=1 ", e.texto[0])

    def test_anulado(s):
        """Un «mal» del árbitro en cualquier intento: los demás recibos de ese nodo solo cobran si están avalados."""
        e = con_historia()
        for k in range(1, 5):
            e.recibo(k, 101, 99 + k, s.DOS)
        j, a, _, _ = e.toca(1)
        e.repaso(0xa1, 1, "mal", arbitro=True, ja=(j, 1 - a)).repaso(0xa1, 2, "bien", arbitro=True)
        for n in e.tres(3):
            e.repaso(n, 3, "bien")
        e.cuentas()
        s.assertEqual(e.r, {1: 0, 2: 100, 3: 0, 4: 0})
        s.assertEqual(e.d, {})  # el 3 está confirmado, pero no cobra: sus repasos tampoco

    def test_votos(s):
        """bien, bien y mal: confirmado. Cobran los dos «bien»; el «mal» no, porque el recibo no está anulado."""
        e = con_historia().recibo(1, 101, 100, s.DOS)
        a, b, c = e.tres(1)
        e.repaso(a, 1, "bien").repaso(b, 1, "mal").repaso(c, 1, "bien").cuentas()
        s.assertEqual((e.r, e.d), ({1: 100}, {a: [50], c: [50]}))
        s.assertTrue(e.texto[0].endswith(" ref=3"))
        s.assertEqual({x.split()[1]: int(x.split()[2]) for x in e.texto if x[0] == "p"}, {dirn(1): 100, dirn(a - 1000): 50, dirn(c - 1000): 50})

    def test_en_duda(s):
        for dicen in (["mal"], ["duda"], ["bien", "mal"], ["duda", "duda", "duda"]):
            e = con_historia().recibo(1, 101, 100, s.DOS)
            for n, v in zip(e.tres(1), dicen):
                e.repaso(n, 1, v)
            e.cuentas()
            s.assertEqual((e.r, e.d, e.c.cuantos["en duda"]), ({1: 0}, {}, 1), dicen)
        # El árbitro lo aclara: con su «bien» cobran el recibo y quien dijo «bien».
        e = con_historia().recibo(1, 101, 100, s.DOS)
        a, b, c = e.tres(1)
        e.repaso(a, 1, "duda").repaso(b, 1, "duda").repaso(c, 1, "bien").repaso(0xa1, 1, "bien", arbitro=True).cuentas()
        s.assertEqual((e.r, e.d), ({1: 100}, {c: [50]}))
        # Un voto desmentido no cuenta: quien dijo «bien» sin mirar no salva el recibo.
        e = con_historia().recibo(1, 101, 100, s.DOS)
        e.repaso(e.tres(1)[0], 1, "bien", lp=255).repaso(0xa1, 1, "duda", arbitro=True).cuentas()
        s.assertEqual((e.r, e.d, e.c.cuantos["en duda"]), ({1: 0}, {}, 1))
        # Dos repasos del mismo autor: cuenta el de menor id.
        e = con_historia().recibo(1, 101, 100, s.DOS)
        a = e.tres(1)[0]
        s.assertEqual(e.repaso(a, 1, "bien", id=8).repaso(a, 1, "duda", id=7).cuentas().r, {1: 0})
        s.assertEqual(e.repaso(a, 1, "bien", id=6).cuentas().d, {a: [50]})
        # Un árbitro que duda no lo da por bueno: no es un recibo que nadie haya mirado.
        e = Epoca().alta(101, 1).recibo(1, 101, 100, s.DOS).recibo(2, 101, 101, s.DOS)
        e.repaso(0xa1, 1, "bien", arbitro=True).repaso(0xa1, 2, "duda", arbitro=True).cuentas()
        s.assertEqual(e.r, {1: 100, 2: 0})

    def test_descubrir_una_trampa_se_paga(s):
        e = con_historia().recibo(1, 101, 100, s.DOS)
        a, b, c = e.tres(1)
        e.repaso(a, 1, "mal").repaso(b, 1, "bien").repaso(c, 1, "duda").repaso(0xa1, 1, "mal", arbitro=True).cuentas()
        s.assertEqual((e.r, e.d), ({1: 0}, {a: [50]}))

    def test_desmentido(s):
        """Quien da por bueno sin mirar pierde todos sus repasos de la época. Aquí los votos de los demás bastan para que cobre el trabajo."""
        e = con_historia()
        for k in range(1, 9):
            e.recibo(k, 101, 99 + k, s.DOS)
        perezoso = e.tres(1)[0]
        otros = [k for k in range(2, 9) if perezoso in e.tres(k)]
        s.assertTrue(otros)
        for k in range(1, 9):
            for n in e.tres(k):
                e.repaso(n, k, "bien", lp=255 if n == perezoso else 100)
        e.repaso(0xa1, 1, "bien", arbitro=True).cuentas()
        s.assertNotIn(perezoso, e.d)
        s.assertEqual(sum(map(len, e.d.values())), 24 - 1 - len(otros))
        s.assertEqual(set(e.r.values()), {100})

    def test_veredictos_contrarios(s):
        """Acusar en falso cuesta todos los repasos de la época. Dudar no."""
        for dice, cobra in (("mal", False), ("duda", True)):
            e = con_historia()
            for k in range(1, 9):
                e.recibo(k, 101, 99 + k, s.DOS)
            a = e.tres(1)[0]
            otro = next(k for k in range(2, 9) if a in e.tres(k))
            e.repaso(a, 1, dice).repaso(0xa1, 1, "bien", arbitro=True).repaso(a, otro, "bien").cuentas()
            s.assertEqual((a in e.d, e.r[1]), (cobra, 100), dice)

    def senalado(s, miente=True, k=1, dice="bien"):
        """La persona 1021 repasa el recibo k, que el árbitro da por bueno. Si miente, sus probabilidades no cuadran y queda señalada."""
        e = con_historia().alta(102, 2)
        while True:  # un número de recibo en el que le toque repasar
            e.recibo(k, 101, 100, s.DOS)
            if 1021 in e.tres(k):
                return e.repaso(1021, k, dice, lp=255 if miente else 100).repaso(0xa1, k, "bien", arbitro=True), k
            e.c.recibos.pop(idn(k))
            k += 1

    def le_toca(s, e, k, nodo, turno):
        """Un recibo de nodo con número k o el primero de después en el que tenga que repasar 1021."""
        while 1021 not in e.recibo(k, nodo, turno, s.DOS).tres(k):
            e.c.recibos.pop(idn(k))
            k += 1
        return k

    def test_senalado_era_el_unico_voto(s):
        """Un repaso bueno de quien mintió en otro no confirma nada. Da igual cuál de los dos vaya antes."""
        for miente, k, x in ((False, 100, 500), (True, 100, 500), (True, 900, 500)):
            e, k = s.senalado(miente, k)
            x = s.le_toca(e, x, 102, 101)
            e.repaso(1021, x, "bien").cuentas()
            s.assertEqual((e.r[k], e.r[x], e.c.estados[idn(x)]), (100, 0, "sin comprobar") if miente else (100, 100, "confirmado"), (miente, k))
            s.assertEqual((e.d, e.c.cuantos["señalados"]), ({}, 1) if miente else ({1021: [50, 50]}, 0))

    def test_senalado_no_pone_en_duda(s):
        """Un «duda» o un «mal» suyo no estorba: el recibo queda como si nadie lo hubiera mirado y entra en las nueve veces de lo avalado."""
        for dice in ("duda", "mal"):
            for miente in (False, True):
                e, k = s.senalado(miente)
                x = s.le_toca(e, 500, 101, 101)
                e.repaso(1021, x, dice).cuentas()
                s.assertEqual((e.r[k], e.r[x], e.c.cuantos["en duda"]), (100, 100, 0) if miente else (100, 0, 1), (dice, miente))

    def test_senalado_y_los_votos(s):
        """Dos «bien» y un «mal» confirman; si uno de los «bien» es de un señalado queda uno contra uno, y eso es una duda."""
        for miente in (False, True):
            e, k = s.senalado(miente)
            x = s.le_toca(e, 500, 102, 101)
            otros = [n for n in e.tres(x) if n != 1021]
            e.repaso(1021, x, "bien").repaso(otros[0], x, "bien").repaso(otros[1], x, "mal").cuentas()
            s.assertEqual((e.r[x], e.c.estados[idn(x)]), (0, "en duda") if miente else (100, "confirmado"))

    def test_recibos_de_un_senalado(s):
        """De los suyos solo cobra el que avala el árbitro: ni el que confirman otros ni el que nadie ha mirado. Otro nodo de la misma cuenta cobra igual."""
        for miente in (False, True):
            e, k = s.senalado(miente)
            e.alta(2021, 21, desde=102)  # el otro nodo llega después, para no cambiar el sorteo del recibo k
            e.recibo(901, 1021, 101, s.DOS).recibo(902, 1021, 102, s.DOS).recibo(903, 1021, 103, s.DOS).recibo(904, 2021, 103, s.DOS)
            e.repaso(0xa1, 901, "bien", arbitro=True).repaso(0xa1, 904, "bien", arbitro=True)
            uno = e.tres(902)[0]
            e.repaso(uno, 902, "bien").cuentas()
            s.assertEqual([e.c.estados[idn(x)] for x in range(901, 905)], ["avalado", "confirmado", "sin comprobar", "avalado"])
            s.assertEqual([e.r[x] for x in range(901, 905)], [100, 0, 0, 100] if miente else [100, 100, 100, 100])
            s.assertEqual(e.d, {} if miente else {1021: [50], uno: [50]})  # quien repasó el 902 cobra si el recibo cobra

    def test_senalado_solo_en_esa_epoca(s):
        """Mentir en la época siguiente (turno 130) no quita nada de lo de esta."""
        e = con_historia().alta(102, 2)
        k = s.le_toca(e, 100, 101, 130)
        x = s.le_toca(e, 500, 102, 101)
        e.repaso(1021, k, "bien", lp=255).repaso(0xa1, k, "bien", arbitro=True).repaso(1021, x, "bien").cuentas()
        s.assertEqual((e.r, e.d, e.c.cuantos["señalados"]), ({x: 100}, {1021: [50]}, 0))

    def test_probabilidades(s):
        """Con 97 fichas se admiten 15·97 + 255 = 1710 de diferencia: 17 por ficha son 1649 y valen; 18 son 1746 y no."""
        for lp, cobra in ((117, True), (118, False), (83, True), (82, False)):
            e = con_historia().recibo(1, 101, 100, s.DOS)
            a = e.tres(1)[0]
            e.repaso(a, 1, "bien", lp=lp).repaso(0xa1, 1, "bien", arbitro=True).cuentas()
            s.assertEqual(a in e.d, cobra, lp)

    def test_repasos_que_no_cuentan(s):
        """De quien no salió en el sorteo, de otro intento, con otras fichas o que no dice lo que dicen sus números."""
        def caso(**k):
            e = con_historia().recibo(1, 101, 100, s.DOS)
            return e.repaso(k.pop("autor", None) or e.tres(1)[0], 1, k.pop("dice", "bien"), **k).cuentas()
        s.assertEqual(caso().r, {1: 100})
        e = con_historia().recibo(1, 101, 100, s.DOS)
        fuera = next(n for n in range(1021, 1027) if n not in e.tres(1))
        j, a, _, _ = e.toca(1)
        for k in ({"autor": fuera}, {"autor": 101}, {"ja": (j, 1 - a)}, {"fichas": 96}, {"texto": "bien", "dice": "mal"}, {"tramos": 10000}, {"texto": "sin_datos"}, {"turno": 101}):
            r = caso(**k)
            s.assertEqual((r.r, r.d), ({1: 0}, {}), k)
        with s.assertRaises(ValueError):  # una probabilidad por ficha, ni una menos
            e.c.medido({"turno": 1, "j": 0, "a": 0, "veredicto": "bien", "revision": {"n": 2, "suma_m": 0, "suma_w": 0, "suma_e": 0, "max_d": 0, "marca": "", "lp": "AA"}})
        # Quien repasa tiene que estar en el turno siguiente al del trabajo, aunque en ese todavía no estuviera.
        e = Epoca({22: 5}, 0).alta(101, 1).alta(1022, 22, desde=101).recibo(1, 101, 100, s.DOS).repaso(1022, 1, "bien").cuentas()
        s.assertEqual((e.r, e.d), ({1: 100}, {1022: [50]}))
        # Un intento que no demuestra nada también se repasa, pero no da puntos ni sale en el resumen.
        k = next(k for k in range(1, 99) if con_historia().recibo(k, 101, 100, [(97, 12250), (3, 400)]).toca(k)[1])
        e = con_historia().recibo(k, 101, 100, [(97, 12250), (3, 400)])
        e.repaso(e.tres(k)[0], k, "bien").cuentas()
        s.assertEqual((e.r, e.d), ({k: 50}, {}))
        # El «bien» del árbitro solo avala si es del intento que toca.
        e = Epoca().alta(101, 1).recibo(1, 101, 100, s.DOS)
        j, a, _, _ = e.toca(1)
        s.assertEqual(e.repaso(0xa1, 1, "bien", arbitro=True, ja=(j, 1 - a)).cuentas().r, {1: 0})
        # Lo mismo vale para el árbitro: un «mal» que no sale de sus números no anula nada.
        e = Epoca().alta(101, 1).recibo(1, 101, 100, s.DOS).recibo(2, 101, 101, s.DOS)
        e.repaso(0xa1, 1, "bien", arbitro=True, texto="mal").repaso(0xa1, 2, "bien", arbitro=True).repaso(0xb2, 1, "mal", arbitro=True).cuentas()
        s.assertEqual(e.r, {1: 100, 2: 100})

    def test_declarar_de_mas(s):
        """Se declara el doble de lo que hay en los tramos: sale «mal» aunque las fichas sean buenas y en la respuesta entera haya de sobra."""
        e = Epoca().alta(101, 1).recibo(1, 101, 100, s.DOS)
        e.repaso(0xa1, 1, "bien", arbitro=True, entera=30000, tramos=6125, texto="mal").cuentas()
        s.assertEqual((e.r, e.c.cuantos["anulado"]), ({1: 0}, 1))
        # Lo mismo, visto por un voluntario y sin árbitro: queda en duda.
        e = con_historia().recibo(1, 101, 100, s.DOS)
        e.repaso(e.tres(1)[0], 1, "bien", entera=30000, tramos=6125, texto="mal").cuentas()
        s.assertEqual((e.r, e.c.cuantos["en duda"]), ({1: 0}, 1))

    def test_evidencia_que_no_se_paga(s):
        """En 48 fichas y el final caben 6125 de evidencia, que son 1 punto. Con algo menos el recibo no vale nada y ni se repasa."""
        for w, p in ((6000, 0), (6001, 0), (6124, 0), (6125, 1)):
            e = Epoca(intentos=1).alta(101, 1).recibo(1, 101, 100, [(48, w)]).repaso(0xa1, 1, "bien", arbitro=True).cuentas()
            s.assertEqual((e.r, e.c.cuantos["avalado"]), ({1: p}, p), w)

    def test_varios_arbitros(s):
        tres = {"arbitros": (0xa1, 0xa2, 0xa3)}

        def caso(*dicen, voluntario=None):
            e = con_historia(**tres).recibo(1, 101, 100, s.DOS)
            if voluntario:
                e.repaso(e.tres(1)[0], 1, voluntario)
            for q, v in zip((0xa1, 0xa2, 0xa3), dicen):
                e.repaso(q, 1, v, arbitro=True)
            e.cuentas()
            return next(x for x in ("anulado", "en duda", "avalado", "confirmado", "sin comprobar") if e.c.cuantos[x]), e.r[1], len(e.d)
        s.assertEqual(caso("mal", "bien", "mal"), ("anulado", 0, 0))
        s.assertEqual(caso("bien", "bien", "mal"), ("avalado", 100, 0))
        s.assertEqual(caso("bien", "mal"), ("en duda", 0, 0))
        s.assertEqual(caso("bien", "mal", voluntario="bien"), ("confirmado", 100, 1))  # uno de dos no es mayoría: no lo desmiente
        s.assertEqual(caso("bien", "bien", "mal", voluntario="mal"), ("avalado", 100, 0))
        s.assertEqual(caso("mal", "mal", "bien", voluntario="mal"), ("anulado", 0, 1))

    def test_un_arbitro_que_firma_dos_cosas(s):
        """De un mismo árbitro e intento cuenta lo de menor identificador, de lo que vale; no lo peor ni las dos."""
        for primero, segundo, cobra in (("bien", "mal", 100), ("mal", "bien", 0), ("bien", "duda", 100), ("duda", "bien", 0)):
            e = con_historia().recibo(1, 101, 100, s.DOS)
            e.repaso(0xa1, 1, segundo, arbitro=True, id=9).repaso(0xa1, 1, primero, arbitro=True, id=8)
            s.assertEqual(e.cuentas().r[1], cobra, (primero, segundo))
            e.repaso(0xa1, 1, primero, arbitro=True, id=7, texto="sin_datos")  # uno que no vale ni cuenta ni estorba
            s.assertEqual(e.cuentas().r[1], cobra, (primero, segundo))
        # Dos veces lo mismo es una sola voz: aquí hay un «bien» y un «mal», y nadie manda. No se desmiente a nadie.
        e = con_historia(arbitros=(0xa1, 0xa2)).recibo(1, 101, 100, s.DOS)
        e.repaso(e.tres(1)[0], 1, "bien").repaso(0xa1, 1, "bien", arbitro=True).repaso(0xa2, 1, "mal", arbitro=True).repaso(0xa2, 1, "mal", arbitro=True, lp=99)
        s.assertEqual(e.cuentas().r[1], 100)
        s.assertEqual((e.c.senalados, e.c.estados[idn(1)]), (set(), "confirmado"))

    def test_un_arbitro_no_repasa_como_voluntario(s):
        """Ya tiene su voz. Además, su dictamen y su arbitraje con los mismos números tendrían el mismo identificador."""
        e = con_historia(arbitros=(1021,)).recibo(1, 101, 100, s.DOS)  # el nodo 1021 es de alguien con historia
        with s.assertRaises(ValueError):
            e.repaso(1021, 1, "bien", id=5)
        e.repaso(1021, 1, "bien", arbitro=True, id=5)
        s.assertEqual((e.cuentas().r[1], e.d, e.c.cuantos["avalado"]), (100, {}, 1))

    def test_empresa_y_lo_que_no_cuenta(s):
        """La empresa no cobra ni trabajando ni repasando. Lo que nadie puede demostrar vale cero y no se repasa."""
        e = con_historia(empresa=(1,)).recibo(1, 101, 100, s.DOS).repaso(0xa1, 1, "bien", arbitro=True).cuentas()
        s.assertEqual(e.r, {1: 0})
        e = con_historia(empresa=(21, 22, 23, 24, 25, 26)).recibo(1, 101, 100, s.DOS)
        e.repaso(e.tres(1)[0], 1, "bien").cuentas()
        s.assertEqual((e.r, e.d), ({1: 100}, {}))
        e = con_historia().recibo(1, 101, 100, [(3, 500), (0, 125)]).cuentas()
        s.assertEqual((e.r, e.c.cuantos["sin comprobar"]), ({1: 0}, 0))

    def test_recibos_no_validos(s):
        bueno = {"turno": 100, "manifiesto": "ab", "campana": "cd", "tareas": [{"j": j, "e": "ej", "r": [{"f": [7] * 50, "x": "eog", "w": 6000}] * 2} for j in range(2)]}

        def motivo(cambia):
            c = json.loads(json.dumps(bueno))
            cambia(c)
            e = Epoca().alta(101, 1, huecos=2)
            e.c._recibo(idn(1), dirn(101), c)
            return e.c.fallo(dirn(101), e.c.recibos[idn(1)][1])
        intento = lambda **k: (lambda c: c["tareas"][1]["r"][1].update(k))
        s.assertIsNone(motivo(lambda c: None))
        s.assertIsNone(motivo(intento(f=[], w=125)))
        s.assertIsNone(motivo(intento(w=6375)))  # 125 por cada una de las 50 fichas y el final
        s.assertIsNone(motivo(intento(f=None, w=0)))  # una lista vacía escrita como null
        s.assertIsNone(motivo(intento(f=[7] * 100, x="largo", w=12625)))
        s.assertIsNone(motivo(intento(f=[7] * 100, x="eog")))
        for k in (intento(f=[], x="bucle", w=0), intento(f=[], x="largo", w=0), intento(f=[7] * 99, x="largo"), intento(f=[7] * 101), intento(w=-1), intento(x="fin"), intento(f=[-1] * 50),
                  intento(w=6376), intento(f=[], w=126), intento(f=[7] * 100, x="largo", w=12626)):
            s.assertEqual(motivo(k), "intento mal formado")
        s.assertEqual(motivo(lambda c: c["tareas"].pop(0)), "huecos salteados o de más")
        s.assertEqual(motivo(lambda c: c["tareas"][1].update(j=0)), "huecos salteados o de más")
        s.assertEqual(motivo(lambda c: c["tareas"].append({**c["tareas"][0], "j": 2})), "huecos salteados o de más")
        s.assertEqual(motivo(lambda c: c["tareas"][1]["r"].pop()), "faltan intentos")
        s.assertEqual(motivo(lambda c: c["tareas"][1].update(e="otro")), "ejercicio que no tocaba")
        for k in ("campana", "manifiesto"):
            s.assertEqual(motivo(lambda c: c.update({k: c[k].upper()})), "otra campaña o modelo")
        s.assertEqual(motivo(lambda c: c.update(tareas=None)), "vacío")
        for k in (intento(w=6000.0), intento(w=True), intento(f=[1.5]), lambda c: c["tareas"][0].update(j="0"), lambda c: c.pop("campana"), lambda c: c["tareas"][0]["r"][0].pop("w")):
            with s.assertRaises((ValueError, KeyError, TypeError)):
                motivo(k)
        # Dos recibos buenos del mismo turno: cuenta el de menor id. Uno que no vale no le quita el sitio.
        e = Epoca().alta(101, 1).recibo(1, 101, 100, s.DOS, campana="CD").recibo(2, 101, 100, s.DOS).recibo(3, 101, 100, s.DOS)
        s.assertEqual(e.repaso(0xa1, 2, "bien", arbitro=True).repaso(0xa1, 3, "bien", arbitro=True).cuentas().r, {1: 0, 2: 100, 3: 0})

    def test_quien_repasa(s):
        """Ni la cuenta del recibo, ni quien no está en el turno siguiente, ni dos veces la misma cuenta."""
        e = Epoca({1: 50, 21: 5, 22: 5, 23: 5}, 0).alta(101, 1).alta(102, 1).alta(1021, 21).alta(2021, 21).alta(1022, 22).alta(1022, 22, desde=101, huecos=0).alta(1023, 23)
        e.recibo(1, 101, 100, s.DOS)
        s.assertEqual({n % 1000 for n in e.tres(1)}, {21, 23})
        s.assertTrue(e.repaso(e.tres(1)[0], 1, "bien").cuentas().texto[0].endswith(" ref=0"))  # la época 0 también es una referencia


UNA = 10**18  # una moneda: 2.000 fichas


class Dinero(unittest.TestCase):
    """Lo gastado en preguntas y las semanas en las que no cobra nadie. Todos los números están hechos a mano."""

    def epoca(s, **k):
        """Las cuentas 1 y 2 trabajan lo mismo (100 puntos cada una) y contestan preguntas de la 7, la 8 y la 9."""
        e = Epoca(**k).alta(101, 1).alta(102, 2).alta(103, 3, huecos=0).recibo(1, 101, 100, EnUnaEpoca.DOS).recibo(2, 102, 100, EnUnaEpoca.DOS)
        e.repaso(0xa1, 1, "bien", arbitro=True).repaso(0xa1, 2, "bien", arbitro=True)
        # La 7 recargó 0,4 monedas: el primer vale pide media y se queda en 0,4; para el segundo ya no queda nada.
        e.vale(11, 7, 1, 1000, 100, 101).vale(12, 7, 2, 100, 100, 102)
        # La 8 paga dos veces la misma pregunta: vale el de menor id. Y 101 fichas a quien está de alta sin huecos.
        e.vale(13, 8, 1, 1000, 100, 102).vale(14, 8, 1, 1024, 100, 101).vale(15, 8, 2, 101, 105, 103)
        # La 9 tiene de sobra, pero a quien contestó no se le conoce ningún alta.
        return e.vale(16, 9, 1, 1000, 100, 999)
    CARGADO = {dirn(7): 4 * UNA // 10, dirn(8): 3 * UNA, dirn(9): UNA}

    def test_abierta(s):
        """0,4 + 0,5 + 0,0505 gastadas; se destruye el 30 % y el resto va a quien contestó, según lo cobrado de cada uno."""
        e = s.epoca().cuentas(cargado=s.CARGADO, gastado={dirn(8): UNA}, abierta=True)
        uso = 4 * UNA // 10 + UNA // 2 + 505 * 10**14
        s.assertEqual((e.i["u"], e.i["uso"], e.i["quema"]), (10**9, uso, uso * 30 // 100))
        s.assertEqual([x for x in e.texto if x[0] in "cp"], [
            f"c {dirn(7)} {4 * UNA // 10} {4 * UNA // 10}", f"c {dirn(8)} {3 * UNA} {UNA // 2 + 505 * 10**14}", f"c {dirn(9)} {UNA} 0",
            f"p {dirn(1)} 100 8500000000 280000000000000000", f"p {dirn(2)} 100 8500000000 350000000000000000", f"p {dirn(3)} 0 0 35350000000000000"])
        s.assertEqual(sum(int(x.split()[4]) for x in e.texto if x[0] == "p"), uso - e.i["quema"])

    def test_cerrada(s):
        """Todo lo gastado se destruye y nadie lo cobra: las hojas suman solo las monedas nuevas. Se cobra también el vale de la 9."""
        e = s.epoca().cuentas(cargado=s.CARGADO, gastado={dirn(8): UNA}, abierta=False)
        s.assertEqual(e.i["quema"], e.i["uso"])
        s.assertEqual(e.i["uso"], 4 * UNA // 10 + UNA // 2 + 505 * 10**14 + UNA // 2)
        s.assertEqual([x for x in e.texto if x[0] == "p"], [f"p {dirn(1)} 100 8500000000 0", f"p {dirn(2)} 100 8500000000 0"])
        s.assertEqual(e.cuentas(cargado=s.CARGADO, gastado={dirn(8): UNA}).texto, s.epoca().cuentas(cargado=s.CARGADO, gastado={dirn(8): UNA}, abierta=False).texto)

    def test_sin_credito(s):
        """Lo gastado en épocas pagadas se resta, y nunca se cobra de menos que nada."""
        for abierta in (False, True):
            e = s.epoca().cuentas(cargado=s.CARGADO, gastado={dirn(7): UNA, dirn(8): 3 * UNA, dirn(9): UNA - 7}, abierta=abierta)
            s.assertEqual(e.i["uso"], 0 if abierta else 7)
            s.assertEqual(sum(x[0] == "c" for x in e.texto), 3)

    def test_informe_minimo(s):
        """Con menos cuentas del mínimo, sin nadie o si no sale ni una unidad: 17 para el Fondo, nada de vales y lo hecho queda escrito."""
        fondo = f"p {FONDO} 0 17 0"
        for e, k, recibos in ((s.epoca(minimo=3), {}, 2), (Epoca().vale(16, 9, 1, 1000, 100, 101), {}, 0), (Epoca(), {}, 0), (s.epoca(), {"presupuesto": 9, "antes": 2000}, 2)):
            for abierta in (False, True):
                e.cuentas(cargado=s.CARGADO, abierta=abierta, **k)
                s.assertEqual(e.texto[0].split()[3:5], ["u=1", "uso=0"])
                s.assertEqual([x for x in e.texto if x[0] in "cp"], [fondo])
                s.assertEqual(sum(x[:2] == "r " for x in e.texto), recibos)
                t = e.i["texto"].encode()
                sello = "0x" + hashlib.sha256(b"rv1/sello" + hashlib.sha256(t).digest()).digest()[12:].hex()
                s.assertEqual(e.i["raiz"], c2.raiz([c2.hoja(0, FONDO, 17, 0), c2.hoja(0, sello, 0, 0)]))
        s.assertEqual(s.epoca().cuentas(presupuesto=10, antes=2000).i["u"], 1)  # 10 · 200 / 2000: llega justo, y eso sí se reparte
        s.assertEqual(sum(x[0] == "p" for x in s.epoca().cuentas(presupuesto=10, antes=2000).texto), 2)
        # Cuando ya no quede nada por crear no habrá nada que publicar.
        e = s.epoca().cuentas(presupuesto=0)
        s.assertEqual((e.i["u"], e.i["raiz"], [x for x in e.texto if x[0] in "cp"]), (0, "0x" + "0" * 64, []))


class Aspirante(unittest.TestCase):
    """Lo que se paga por enseñar a otra IA que supera a la de la red. El primer caso está hecho a mano en el acuerdo, y el programa principal tiene el mismo."""
    A, B, C, D, E, F = (dirn(0x0A + i) for i in range(6))

    def cuentas(s, cambia=(), presupuesto=10**6, minimo=3):
        e = Epoca(minimo=minimo)
        e.c.red["perfil"]["ensenar"] = {"parte": 700, "meta": 10_000}
        ella = {"id": "a1" * 32, "carrera": "a2" * 32, "ultimo": "a3" * 32, "nota": "a4" * 32, "mejora": 6500, "supera": 7200, "unidades": {s.B: 500, s.D: 2500, s.E: 800, s.F: 200}}
        otra = s.otra(300, {s.B: 500, s.D: 1000})
        x = {"carrera": "b1" * 32, "ultimo": "b2" * 32, "nota": "b3" * 32, "puesto": 5, "mejora": 4000, "unidades": {s.A: 3000, s.B: 2000, s.C: 1000}, "aspirantes": [ella, otra], "historia_e": (1, 2, {s.A: 5000, s.B: 1500, s.D: 1000})}
        for k, v in dict(cambia).items():
            if k == "otra":
                x["aspirantes"][1] = v
            else:
                (x if k in ("red", "red_mejora", "historia_e", "ya_pagado") else ella)[{"red": "unidades", "red_mejora": "mejora"}.get(k, k)] = v
        return e.cuentas(presupuesto=presupuesto, ensenanza=x)

    def otra(s, supera, unidades, id="c1"):
        return {"id": id * 32, "carrera": "c2" * 32, "ultimo": "c3" * 32, "nota": "c4" * 32, "mejora": supera, "supera": supera, "unidades": unidades}

    def test_el_del_acuerdo(s):
        e = s.cuentas()
        s.assertEqual((e.i["u_e"], e.i["u_a"], e.i["u"]), (231_000, 51_187, 282_187))
        s.assertEqual(e.texto[1:], [
            f"n {'b1' * 32} {'b2' * 32} {'b3' * 32} 4000 6000 231000 5", f"e {s.A} 3000", f"e {s.B} 2000", f"e {s.C} 1000",
            f"a {'a1' * 32} {'a2' * 32} {'a3' * 32} {'a4' * 32} 6500 4000 1 2 1500 51187", f"x {s.B} 500", f"x {s.D} 1000",
            f"p {s.A} 0 {17 * 115_500} 0", f"p {s.B} 0 {17 * 77_000 + 290_060} 0", f"p {s.C} 0 {17 * 38_500} 0", f"p {s.D} 0 580119 0"])

    def test_solo_cobra_lo_respaldado(s):
        """Quien abre la carrera y mete cuentas suyas infladas no se lleva nada de lo de los demás: ni las que nunca cobraron por enseñar, ni la que cobró una vez y ahora dice que ha hecho muchísimo."""
        paga = lambda e: [x for x in e.texto if x[0] == "p"]
        de_siempre, infladas = s.cuentas(), s.cuentas({"unidades": {s.B: 500, s.D: 10**9, s.E: 10**9, s.F: 10**9}})
        s.assertEqual(paga(infladas), paga(de_siempre))
        s.assertEqual([x for x in infladas.texto if x[0] in "ax"], [f"a {'a1' * 32} {'a2' * 32} {'a3' * 32} {'a4' * 32} 6500 {3 * 10**9 + 500} 1 2 1500 51187", f"x {s.B} 500", f"x {s.D} 1000"])
        # Las que no cobran sí cuentan para que haya al menos tres enseñándole, igual que antes.
        s.assertEqual(paga(s.cuentas({"unidades": {s.B: 500, s.D: 2500, s.F: 1}})), paga(de_siempre))
        s.assertEqual(s.cuentas({"unidades": {s.B: 500, s.D: 2500}, "otra": s.otra(300, {})}).i["u_a"], 0)

    def test_cuanto(s):
        """Manda lo menor: lo que mejora, lo que le saca a la siguiente o diez puntos; de cada cuenta, lo que enseña o lo que ya le pagaron por enseñar; y lo que queda en la bolsa."""
        de = lambda **k: s.cuentas(k).i["u_a"]
        s.assertEqual(de(otra=s.otra(6200, {s.B: 500, s.D: 1000})), 700_000 * 1500 * 3 * 1000 // 400_000_000)
        s.assertEqual(de(mejora=90_000, supera=95_000), 700_000 * 1500 * 3 * 10_000 // 400_000_000)
        s.assertEqual(de(historia_e=(1, 2, {s.D: 9000})), 700_000 * 2500 * 3 * 6500 // 400_000_000)  # quien ya enseñaba mucho y aquí pasa un rato no aporta toda su historia
        s.assertEqual(de(historia_e=(1, 2, {s.B: 10**7, s.D: 10**7}), unidades={s.B: 10**7, s.D: 10**7, s.E: 1}), 469_000)  # lo que sobra de la bolsa: 700.000 − 231.000

    def test_no_cobra(s):
        """Sin una línea de más: las cuentas son las mismas que si no hubiera aspirante."""
        nada = {"otra": s.otra(300, {})}
        sin = s.cuentas({"unidades": {}} | nada).texto
        s.assertEqual(sin[-1], f"p {s.C} 0 {17 * 38_500} 0")
        for k in ({"mejora": 0}, {"historia_e": (None, 0, {})}, {"historia_e": (1, 2, {s.A: 5000, s.C: 5000})}, {"unidades": {s.B: 500, s.D: 2500, s.E: 0}}):
            s.assertEqual(s.cuentas(nada | k).texto, sin, k)
        s.assertEqual(s.cuentas({"otra": s.otra(7200, {s.B: 500, s.D: 1000})}).texto, sin)  # dos iguales con el mismo respaldo: ninguna

    def test_cual(s):
        """El caso del acuerdo: una copia sale una décima mejor, pero la respaldan menos. Cobra la original, y entero."""
        gana = lambda **k: (lambda e: (next((x.split()[1][:2] for x in e.texto if x[0] == "a"), None), e.i["u_a"]))(s.cuentas(k))
        u = lambda M, r: 700_000 * r * 3 * M // 400_000_000
        s.assertEqual(c2.respaldadas({s.B: 500, s.D: 2500, s.E: 800, s.F: 200}, {s.A: 5000, s.B: 1500, s.D: 1000}), {s.B: 500, s.D: 1000})
        s.assertEqual(gana(otra=s.otra(7300, {s.B: 200, s.E: 9000, s.F: 9000})), ("a1", u(6500, 1500)))
        # Con el mismo respaldo ya cuenta: le saca una décima, y eso es lo que se paga.
        s.assertEqual(gana(otra=s.otra(7300, {s.B: 500, s.D: 1000, s.F: 1})), ("c1", u(100, 1500)))
        # Una mala con mucho apoyo no tapa a otra mejor: a la buena se le resta lo que supera la mala, y sigue sacando más.
        s.assertEqual(gana(otra=s.otra(900, {s.A: 5000, s.B: 1500, s.D: 1000})), ("a1", u(6300, 1500)))
        # Si sacan lo mismo (aquí, todo lo que queda en la bolsa), la de nombre menor.
        for i, sale in (("99", "99"), ("d9", "a1")):
            l = [s.otra(9000, {s.B: 499, s.D: 2500, s.E: 800}, "a1"), s.otra(5000, {s.B: 500, s.D: 2500, s.E: 800}, i)]
            s.assertEqual([c2.cual_cobra(x, {s.B: 1500, s.D: 1000}, 700_000, 1000, 10_000, 3)[0]["id"][:2] for x in (l, l[::-1])], [sale, sale])

    def test_lo_que_ya_se_pago(s):
        """Por encima de la IA de la red no se paga dos veces lo mismo, aunque se presente con otro nombre. El primer caso es el del acuerdo: la semana 7 pagó 6.500 por una, y en la 8 otra supera 7.200."""
        nueva = {"mejora": 7200, "supera": 7200, "otra": s.otra(300, {}), "red": {}, "red_mejora": 0, "ya_pagado": 6500}
        M = lambda **k: next((int(x.split()[5]) for x in s.cuentas(nueva | k).texto if x[0] == "a"), 0)
        s.assertEqual((M(), s.cuentas(nueva).i["u_a"]), (700, 700_000 * 1500 * 3 * 700 // 400_000_000))
        s.assertEqual(M(ya_pagado=0), 7200)
        # Lo que mejora esa semana la IA de la red la acerca a lo que ya se pagó, y vuelve a haber sitio.
        s.assertEqual([M(red_mejora=m, mejora=9500) for m in (4000, 6500, 9000)], [4700, 7200, 7200])
        # Manda lo mayor de las dos cosas, lo ya pagado o lo que supera otra; no se suman.
        s.assertEqual([M(ya_pagado=ya, otra=s.otra(6200, {s.B: 500, s.D: 1000})) for ya in (3000, 6500)], [1000, 700])
        # Si no llega a lo ya pagado, las cuentas son las mismas que sin ella.
        s.assertEqual(s.cuentas(nueva | {"ya_pagado": 7200}).texto, s.cuentas(nueva | {"unidades": {}}).texto)

    def test_sin_carrera_de_la_red(s):
        """Aunque esa semana nadie enseñara a la IA de la red, o fueran pocos."""
        for u in ({}, {s.A: 5, s.B: 5}):
            e = s.cuentas({"red": u})
            s.assertEqual((e.i["u_e"], e.i["u_a"], e.i["u"]), (0, 51_187, 51_187), u)
            s.assertEqual([x for x in e.texto if x[0] == "p"], [f"p {s.B} 0 290060 0", f"p {s.D} 0 580119 0"])


class CualCobra(unittest.TestCase):
    """A qué aspirante se paga sale de las notas aprobadas a tiempo, no de lo que digan las cuentas; y quién ya enseñaba, de las épocas pagadas."""
    ELLA, OTRA, DE_LA_RED = "a1" * 32, "c3" * 32, "e5" * 32

    def setUp(s):
        sys.path.append(str(pathlib.Path(__file__).resolve().parents[1] / "mejora"))
        from premios import nota
        s.escribir, s.aprobado, s.ficheros = nota.escribir, {}, {}
        s.red = {"contratos": {"liquidador": LIQ, "registro": "0x1", "genesis": 1000}, "perfil": {"dia": 10}}
        s.poner(s.ELLA, 6500, 7200)
        s.poner(s.OTRA, 200, 300)

    def poner(s, ia, mejora, supera, cuando=0, dice=None, e=8):
        b = s.escribir({"v": 1, "red": LIQ, "semana": e, "carrera": "a2" * 32, "apunte": "a3" * 32, "antes": "", "despues": "d" * 64, "ronda": 9, "examen": "e" * 64, "donde": "https://x", "mejora": mejora,
                        "aspirante": dice or ia, "supera": supera})
        i = hashlib.sha256(b).hexdigest()
        s.ficheros[i], s.aprobado[f"rv1/nota/{ia}/{e}"] = b, (i, cuando or 1000 + (7 * 9 + 30) * 10 - 1, "")

    def hay(s, a=None, faltan=()):
        """Entre cuáles se elige en unas cuentas que pagan a `a`, {aspirante: lo que supera}, y lo que se avisa. `faltan`: {aspirante: lo que pasa al contar su carrera}."""
        def fichero(h, donde=""):
            if h not in s.ficheros:
                raise OSError("no lo tiene nadie")
            return s.ficheros[h]

        def cuenta(carrera, ultimo, nota, ia):
            if ia in faltan:
                raise faltan[ia]
            s.assertEqual((carrera, ultimo, nota), ("carrera", "ultimo", "nota") if ia == a else ("a2" * 32, None, s.aprobado[f"rv1/nota/{ia}/8"][0]))
            return {"unidades": {dirn(7): 5}}
        cad = type("Cad", (), {"aprobado": lambda _, n: s.aprobado.get(n)})()
        texto = "rv1/resumen e=8\nn - - - 0 0 0 -\n" + (f"a {a} carrera ultimo nota 1 2 3 1 4 5\n" if a else "")
        with contextlib.redirect_stdout(io.StringIO()) as sal:
            l = c2.las_aspirantes(s.red, cad, "http://puesto", fichero, lambda: {s.ELLA, s.OTRA, s.DE_LA_RED}, texto, 8, lambda e: s.DE_LA_RED, cuenta)
        return {y["id"]: y["supera"] for y in l}, sal.getvalue()

    def test_las_que_cuentan(s):
        """Todas las que tienen su nota aprobada a tiempo y superan algo, diga lo que diga quien publica las cuentas."""
        s.assertEqual(s.hay(s.ELLA), ({s.ELLA: 7200, s.OTRA: 300}, ""))
        s.assertEqual(s.hay(s.OTRA), ({s.ELLA: 7200, s.OTRA: 300}, ""))
        s.assertEqual(s.hay("99" * 32)[0], {s.ELLA: 7200, s.OTRA: 300})  # una que no tiene nota: no saldrán las mismas cuentas
        # No cuentan una nota que llega tarde, una que no supera nada, la de otra escrita en su sitio, ni la de la IA que ya es la de la red.
        for k in ({"cuando": 1000 + (7 * 9 + 30) * 10}, {"supera": 0, "mejora": 0}, {"dice": s.ELLA}):
            s.poner(s.OTRA, **{"mejora": 1, "supera": 9000} | k)
            s.assertEqual(s.hay(s.ELLA)[0], {s.ELLA: 7200}, k)
        s.poner(s.DE_LA_RED, 9000, 9000)
        s.assertEqual(s.hay(s.ELLA)[0], {s.ELLA: 7200})

    def test_lo_que_no_se_sabe_se_dice(s):
        """Sin la nota o sin los registros de otra, no se sabe. Si su carrera no se podía pagar, no cuenta. Y sin los de la que cobra, no se comprueba nada."""
        from premios import semana
        for x, dice in ((OSError("no los da nadie"), "no puedo saber"), (semana.NoVale("no sigue la receta"), "no sigue la receta")):
            l, t = s.hay(s.ELLA, {s.OTRA: x})
            s.assertEqual(l, {s.ELLA: 7200})
            s.assertIn(dice, t)
            with s.assertRaises(type(x)):
                s.hay(s.ELLA, {s.ELLA: x})
        del s.ficheros[s.aprobado[f"rv1/nota/{s.OTRA}/8"][0]]
        l, t = s.hay(s.ELLA)
        s.assertEqual(l, {s.ELLA: 7200})
        s.assertIn("no puedo saber", t)
        # Los puestos pueden cerrar sin pagar por ninguna, para no parar a la red; pero eso se ve.
        l, t = s.hay()
        s.assertEqual(l, {})
        s.assertIn(f"la aspirante {s.ELLA[:12]}… tenía una nota aprobada", t)

    def test_quien_ya_ensenaba(s):
        """De cada puesto, la última con nota en la que alguien cobró por enseñar, de un año como mucho, y de todas la media, sin que ninguna pase de vez y media la del medio. La que no es de ningún puesto, la 11, no cuenta. El ejemplo es el mismo,
        contado a mano, que en interno/libro/historia_ensenar_test.go."""
        A, B, C, D = dirn(0xA), dirn(0xB), dirn(0xC), dirn(0xD)

        def cuentas(k, puesto, por_la_red, u, por_ella=None, nota="d" * 64):
            l = lambda letra, x: "".join(f"{letra} {c} {n}\n" for c, n in sorted(x.items()))
            a = f"a {s.ELLA} {'c' * 64} {'c' * 64} {'c' * 64} 1 {sum(por_ella.values())} 0 1 {sum(por_ella.values())} 5\n" + l("x", por_ella) if por_ella else ""
            return f"rv1/resumen e={k} red={LIQ} u=5 uso=0 meta=9 ref=-\nn {'b' * 64} {'c' * 64} {nota} 0 {sum(por_la_red.values())} {u} {puesto}\n" + l("e", por_la_red) + a + f"p {A} 0 85 0\n"
        pag = {k: cuentas(k, *x) for k, x in {0: (1, {A: 80, B: 7}, 1), 2: (2, {A: 9000}, 0), 4: (2, {A: 40}, 1, {B: 100}), 5: (3, {B: 9000}, 0, {A: 30, B: 50}), 6: (1, {A: 60, C: 8}, 1, {A: 50}), 7: (4, {A: 80}, 1, {A: 81}),
                                              8: (5, {C: 800}, 1), 9: (5, {B: 900}, 1), 10: (6, {A: 10}, 1), 11: ("-", {B: 90}, 1, {D: 90}), 12: (4, {D: 1 << 50}, 1, None, "-"), 13: (7, {A: 1 << 50}, 1, {B: 30}, "-"),
                                              14: (7, {A: 100}, 1), 15: (8, {A: 100}, 1), 16: (9, {A: 100}, 1), 17: (1, {B: 60}, 1), **{18 + i: (2 + i, {B: 50}, 1) for i in range(5)}}.items()}  # la 1 no se pagó; la 12 y la 13, sin nota
        pag[3] = f"rv1/resumen e=3 red={LIQ} u=5 uso=0 meta=9 ref=-\np {A} 0 85 0\n"  # en esa red no había parte de enseñar
        raices = {k: c2.raiz_de(t) for k, t in pag.items()}

        def bajar(u):
            if (k := int(u.split("/")[-2])) not in pag:
                raise c2.urllib.error.HTTPError(u, 404, "", {}, None)
            return pag[k].encode()
        cad = type("Cad", (), {"raiz": lambda _, e: raices.get(e)})()
        with unittest.mock.patch.object(c2, "bajar", bajar), contextlib.redirect_stdout(io.StringIO()):
            de = lambda e: c2.historia_de_ensenar(cad, "http://puesto", e)
            for e, sale in ((6, (None, 0, {})), (7, (0, 1, {A: 80, B: 7})), (10, (0, 1, {A: 80, B: 7})), (11, (4, 2, {A: 58, B: 53})), (12, (5, 3, {A: 49, B: 52})), (13, (6, 3, {A: 41, B: 50, C: 2})), (14, (7, 4, {A: 51, B: 37, C: 2})),
                            (15, (8, 5, {A: 41, B: 30, C: 25})), (16, (9, 5, {A: 41, B: 54, C: 1})), (17, (10, 6, {A: 35, B: 45, C: 1})), (18, (10, 6, {A: 35, B: 45, C: 1})), (20, (10, 6, {A: 35, B: 45, C: 1})), (21, (14, 7, {A: 45, B: 38, C: 1})),
                            (22, (15, 8, {A: 51, B: 33, C: 1})), (23, (16, 9, {A: 57, B: 33})), (24, (17, 9, {A: 51, B: 40})), (25, (18, 9, {A: 46, B: 31})), (29, (22, 9, {A: 25, B: 34})), (40, (22, 9, {A: 25, B: 34})),
                            (73, (22, 9, {A: 25, B: 34})), (74, (22, 8, {A: 18, B: 38})), (81, (22, 1, {B: 50})), (82, (None, 0, {}))):
                s.assertEqual(de(e), sale, e)
            del pag[0]  # se pagó y nadie tiene sus cuentas: mientras falte algún puesto por encontrar, no se sabe
            with s.assertRaises(SystemExit) as x:
                de(22)
            s.assertIn("no puedo comprobar", str(x.exception))
            s.assertEqual(de(23)[2][A], 57)

    def test_de_unas_cuentas_recortadas_no_se_cuenta_el_trozo(s):
        """De las viejas queda solo el final, cortado en un múltiplo de 64 letras: la primera línea es un trozo de una de trabajo. Si el corte cae en la última letra de una dirección, el trozo es «e 0x<cuenta> <turno> <puntos>», y a esa cuenta se le
        apuntaba el turno como si fuera lo que enseñó; con «c», los puntos como gastados; y con «a» o «d», la suma se caía."""
        A, B = dirn(0xA), dirn(0xB)
        detras = f"r {'7' * 64} {dirn(8)} {B} 25000030 8\nn {'b' * 64} {'c' * 64} {'d' * 64} 0 80 1 3\ne {A} 80\np {A} 0 85 0\n"
        for trozo in ("", *(f"{x} {B} 25000030 8\n" for x in "aecd"), *(f"{x} {dirn(7)} {B} 25000030 8\n" for x in "aecd"), "8\n", f"r {'6' * 64} {dirn(7)} {B} 25000030 8\n"):
            t = f"rv1/cola e=0 red={LIQ} antes=640 estado={'0' * 64}\n{trozo}{detras}"
            cad = type("Cad", (), {"raiz": lambda _, k: c2.raiz_de(t) if k == 0 else None})()
            with unittest.mock.patch.object(c2, "bajar", lambda u: t.encode()), contextlib.redirect_stdout(io.StringIO()):
                s.assertEqual(c2.historia_de_ensenar(cad, "http://puesto", 7), (0, 1, {A: 80}), trozo)
                s.assertEqual(c2.gastado_antes(cad, "http://puesto", 1), {}, trozo)
            s.assertEqual(c2.lineas(t)[1:], ((trozo if trozo[:2] == "r " else "") + detras).splitlines(), trozo)  # si el corte cae donde empieza una línea, está entera

    @contextlib.contextmanager
    def pagadas(s, semanas, perdidas=()):
        """Una cadena con esas semanas pagadas, {semana: (milésimas de la IA de la red, las de una aspirante)}, y un puesto que enseña sus cuentas menos las `perdidas`."""
        pag = {k: f"rv1/resumen e={k} red={LIQ} u=5 uso=0 meta=9 ref=-\nn {'b' * 64} {'c' * 64} {'d' * 64} {n} 7 5 1\ne {dirn(7)} 7\n" + (f"a {s.ELLA} {'c' * 64} {'c' * 64} {'c' * 64} {a} 9 0 1 8 5\n" if a else "") + f"p {dirn(7)} 0 85 0\n"
               for k, (n, a) in semanas.items()}
        raices = {k: c2.raiz_de(t) for k, t in pag.items()} | {k: "0x" + "9" * 64 for k in perdidas}

        def bajar(u):
            if u.endswith("/v1/carreras"):  # las que guarda ese puesto: aquí no hacen falta
                return b'{"carreras": []}'
            if (k := int(u.split("/")[-2])) not in pag:
                raise c2.urllib.error.HTTPError(u, 404, "", {}, None)
            return pag[k].encode()
        with unittest.mock.patch.object(c2, "bajar", bajar), contextlib.redirect_stdout(io.StringIO()):
            yield type("Cad", (), {"raiz": lambda _, e: raices.get(e), "aprobado": lambda *_: None})()

    def test_lo_ya_pagado_por_encima(s):
        """Semana a semana y por orden: suma lo que se pagó por una aspirante y resta lo que mejoró la IA de la red, sin bajar de cero. Solo desde que es la misma, y como mucho las 40 de antes."""
        def ya(e, semanas, manda=lambda w: "", **k):
            with s.pagadas(semanas, **k) as cad:
                return c2.ya_pagado(cad, "http://puesto", e, manda)
        s.assertEqual(ya(8, {7: (0, 6500)}), 6500)  # el del acuerdo
        pagan = {2: (1000, 0), 3: (0, 6500), 5: (2000, 500), 6: (100, 0), 8: (9000, 300)}  # la 4 y la 7 no se pagaron
        s.assertEqual([ya(e, pagan) for e in range(2, 10)], [0, 0, 6500, 6500, 5000, 4900, 4900, 300])
        # Con otra IA en la red se empieza de cero, también si es una que ya estuvo antes.
        s.assertEqual(ya(8, pagan, lambda w: s.ELLA if w >= 5 else ""), 400)
        s.assertEqual(ya(8, pagan, lambda w: s.ELLA if w == 4 else ""), 400)
        s.assertEqual([ya(e, {9: (0, 700), 10: (0, 40)}) for e in (49, 50, 51)], [740, 40, 0])
        with s.assertRaises(SystemExit) as x:  # de la 4 nadie tiene las cuentas: no se sabe, que no es lo mismo que nada
            ya(8, pagan, perdidas=(4,))
        s.assertIn("no puedo comprobar", str(x.exception))
        s.assertEqual(ya(8, pagan, lambda w: s.ELLA if w >= 5 else "", perdidas=(4,)), 400)  # si no hace falta, no estorba

    def test_llega_a_las_cuentas(s):
        """De las cuentas publicadas de las semanas de antes salen quién ya enseñaba y lo que ya se pagó por superar a la IA de la red."""
        s.red["perfil"]["ensenar"] = {"parte": 700, "meta": 10_000}
        ella = {"id": s.OTRA, "supera": 7200, "mejora": 7200, "unidades": {}}
        with s.pagadas({1: (0, 0), 7: (0, 6500)}) as cad, unittest.mock.patch.object(c2, "las_aspirantes", lambda *_: [ella]):
            x = c2.lo_ensenado(s.red, cad, None, "http://puesto", None, "n - - - 0 0 0 -\n", 8, None, lambda w: "", None, None)
        s.assertEqual({k: x[k] for k in ("carrera", "aspirantes", "historia_e", "ya_pagado")}, {"carrera": None, "aspirantes": [ella], "historia_e": (1, 1, {dirn(7): 7}), "ya_pagado": 6500})

    def test_que_no_diga_sus_carreras_no_hace_malas_las_cuentas(s):
        """Si la que se pagó sin nota era la que tocaba se mira aparte: un puesto que no enseña la lista no impide comprobar lo demás. Se dice."""
        s.red["perfil"]["ensenar"] = {"parte": 700, "meta": 10_000}
        cad = type("Cad", (), {"raiz": lambda *_: None, "aprobado": lambda *_: None})()
        for bajar, dice in ((lambda u: b'{"carreras": []}', False), (unittest.mock.Mock(side_effect=c2.urllib.error.URLError("apagado")), True)):
            with unittest.mock.patch.object(c2, "bajar", bajar), unittest.mock.patch.object(c2, "las_aspirantes", lambda *_: []), contextlib.redirect_stdout(io.StringIO()) as f:
                s.assertIsNone(c2.lo_ensenado(s.red, cad, None, "http://puesto", None, "n - - - 0 0 0 -\n", 8, None, lambda w: "", None, None))
            s.assertEqual("no puedo decir si la que se pagó era la que tocaba" in f.getvalue(), dice)

    def test_en_una_vigencia(s):
        """El nombre va en el primer trabajo, detrás de todo lo demás. Sin él, la IA es la de red.json, que también puede tener nombre."""
        t = {"tipo": "intentos", "campana": "1" * 64, "manifiesto": "2" * 64, "factor_mil": 1000}
        lee = lambda *ts: c2.leer_vigencia(json.dumps({"v": 1, "red": LIQ, "n": 1, "desde": 9, "trabajos": ts}, separators=(",", ":")).encode(), LIQ)
        s.assertTrue(lee(t) and lee(t | {"aspirante": s.ELLA}) and lee(t | {"aspirante": s.ELLA}, t | {"campana": "3" * 64}))
        for mal in ((t | {"aspirante": "x"},), (t | {"aspirante": ""},), ({"aspirante": s.ELLA} | t,), (t, t | {"campana": "3" * 64, "aspirante": s.ELLA})):
            s.assertIsNone(lee(*mal))
        banco = b'{"id":"ej"}\n'
        man = b'{"muestreo":{"t_mil":1000}}'
        h = lambda b: hashlib.sha256(b).hexdigest()
        camp = json.dumps({"n": 1, "banco": h(banco), "manifiesto": h(man)}).encode()
        for nace in ("", s.DE_LA_RED):
            red = {"contratos": {"liquidador": LIQ, "registro": "0x1"}, "perfil": {"dia": 0, "rondas_turno": 1}, "campana": h(camp), "manifiesto": h(man)} | ({"aspirante": nace} if nace else {})
            f, ap = {h(x): x for x in (banco, man, camp)}, {}
            for n, ia in ((1, ""), (2, s.ELLA)):
                v = json.dumps({"v": 1, "red": LIQ, "n": n, "desde": 10 * n, "trabajos": [t | {"campana": h(camp), "manifiesto": h(man)} | ({"aspirante": ia} if ia else {})]}, separators=(",", ":")).encode()
                f[h(v)], ap[f"rv1/vigencia/{n}"] = v, (h(v), 1, "")
            cad = type("Cad", (), {"aprobado": lambda _, n: ap.get(n)})()
            s.assertEqual([(d, l[0].aspirante) for d, l in c2.vigencias(cad, red, lambda x, u="": f[x])], [(0, nace), (10, nace), (20, s.ELLA)])


def firmar(clave, texto):
    """personal_sign con una clave de prueba. Lento y sin protección: solo para estas pruebas."""
    m = texto.encode()
    z = int.from_bytes(c2.keccak(b"\x19Ethereum Signed Message:\n" + str(len(m)).encode() + m), "big")
    k = int.from_bytes(hashlib.sha256(clave.to_bytes(32, "big") + m).digest(), "big") % c2.N
    x, y = c2.dos_por(k, c2.G, 0, c2.G)
    r = x % c2.N
    s = pow(k, -1, c2.N) * (z + r * clave) % c2.N
    v = y & 1
    if s > c2.N // 2:
        s, v = c2.N - s, v ^ 1
    return "0x" + (r.to_bytes(32, "big") + s.to_bytes(32, "big") + bytes([27 + v])).hex()


def direccion(clave):
    x, y = c2.dos_por(clave, c2.G, 0, c2.G)
    return "0x" + c2.keccak(x.to_bytes(32, "big") + y.to_bytes(32, "big"))[12:].hex()


def sobre(tipo, clave, cuerpo):
    b = json.dumps(cuerpo, separators=(",", ":")).encode()
    return {"t": tipo, "c": base64.urlsafe_b64encode(b).decode().rstrip("="), "f": firmar(clave, f"rv1/{tipo}\n{hashlib.sha256(b).hexdigest()}")}, hashlib.sha256(b).hexdigest()


class Firmado(unittest.TestCase):
    def test_de_punta_a_punta(s):
        """Objetos firmados de verdad con seis acuses: trabajo, repaso y arbitraje. Un recibo que dice otro nodo no entra."""
        sillas, nodo, otro, cuenta, repasa, suya, arbitro = [100 + i for i in range(9)], 1, 2, 3, 4, 5, 6
        gen = c2.instante(1000)
        red = {"contratos": {"liquidador": LIQ, "fondo": FONDO, "genesis": gen, "fin": 0}, "puestos": [{"dir": direccion(x)} for x in sillas], "arbitros": [direccion(arbitro)], "cuentas_empresa": [],
               "perfil": {"rondas_turno": 10, "dia": 100, "meta_fichas": 1000, "min_nodos_pago": 1}, "manifiesto": "ab", "campana": "cd"}
        azar, objetos = lambda r: c2.res(b"azar", c2.u64(r)), []

        def final(tipo, clave, cuerpo, ms):
            so, i = sobre(tipo, clave, {"v": 1, "red": LIQ, **cuerpo})
            objetos.append((tipo, so, [sobre("acuse", x, {"v": 1, "red": LIQ, "t": tipo, "id": i, "ms": ms})[0] for x in sillas[:6]]))
            return i
        for n, c in ((nodo, cuenta), (otro, cuenta), (repasa, suya)):
            final("nodo", n, {"cuenta": direccion(c), "firma_cuenta": firmar(c, "rv1/cuenta\n" + direccion(n)), "huecos": 4, "desde": 90}, c2.instante(890) * 1000)
        recibo = lambda dice, motor="uno": {"nodo": direccion(dice), "turno": 100, "manifiesto": "ab", "campana": "cd", "motor": motor,
                               "tareas": [{"j": 0, "e": "ej", "r": [{"f": [9] * 87, "x": "eog", "w": 11000}, {"f": None, "x": "eog", "w": 30}]}]}
        r = final("recibo", nodo, recibo(nodo), c2.instante(1005) * 1000)
        ajeno = final("recibo", otro, recibo(nodo, "otro"), c2.instante(1005) * 1000)
        c = c2.Cuentas(red, {"muestreo": {"t_mil": 1000}, "umbrales": U}, {"tipo": "intentos", "intentos": 2, "max_fichas": 100}, ["ej"], azar, objetos)
        s.assertEqual(c.avisos, ["recibo: lo firma otro"])
        a = c2.que(azar(1012), r, [40, 0])
        s.assertEqual(a, 0, "el caso está pensado para que toque el intento con fichas")
        n = (87, 0)[a]
        dic = lambda quien: {"nodo": direccion(quien), "turno": 100, "recibo": r, "j": 0, "a": a, "veredicto": "bien", "revision": {
            "n": n, "suma_m": 100, "suma_w": (25000, 40)[a], "suma_e": (11000, 30)[a], "max_d": 90, "lp": base64.urlsafe_b64encode(bytes([200] * n)).decode().rstrip("="), "marca": ""}}
        d = final("dictamen", repasa, dic(repasa), c2.instante(1014) * 1000)
        final("dictamen", repasa, {**dic(repasa), "nodo": direccion(otro)}, c2.instante(1014) * 1000)
        final("arbitraje", arbitro, dic(arbitro), c2.instante(1030) * 1000)
        for tipo, clave, ms in (("dictamen", repasa, 1015), ("arbitraje", arbitro, 1031)):  # sin la evidencia por tramos no entran
            sin = dic(clave)
            sin["revision"].pop("suma_e")
            final(tipo, clave, {**sin, "veredicto": "mal"}, c2.instante(ms) * 1000)
        c = c2.Cuentas(red, {"muestreo": {"t_mil": 1000}, "umbrales": U}, {"tipo": "intentos", "intentos": 2, "max_fichas": 100}, ["ej"], azar, objetos)
        s.assertEqual(c.avisos, ["recibo: lo firma otro", "dictamen: lo firma otro", "dictamen: 'suma_e'", "arbitraje: 'suma_e'"])
        x = c.informe(0, 1000, 0, historia={"ref": 2, "puntos": {direccion(suya).upper().replace("0X", "0x"): 9}})
        s.assertNotIn(ajeno, x["texto"])
        s.assertEqual(x["texto"].splitlines()[1:3], [f"r {r} {direccion(nodo)} {direccion(cuenta)} 100 40", f"d {d} {direccion(repasa)} {direccion(suya)} 100 40"])


class EnLinea(unittest.TestCase):
    """Un puesto y una cadena de mentira: solo se prueba qué se saca de las épocas pagadas y que se compruebe."""

    def setUp(s):
        s.bajar = c2.bajar
        s.pag = {k: f"rv1/resumen e={k} red={LIQ} u=5 uso=9 meta=9 ref=-\nr {idn(1)} {dirn(7)} {dirn(8)} 3 40\nc {dirn(6)} 100 {k + 1}\nc {dirn(7)} 100 0\n"
                    f"p {dirn(8)} {40 + k} 85 0\np {dirn(9)} 0 0 7\n" for k in (0, 2, 5)}
        s.pag |= {k: f"rv1/resumen e={k} red={LIQ} u=1 uso=0 meta=9 ref=-\nr {idn(1)} {dirn(7)} {dirn(8)} 3 40\np {FONDO} 0 17 0\n" for k in (1, 3, 6)}
        raices = {k: c2.raiz_de(t) for k, t in s.pag.items()}
        c2.bajar = lambda u: s.pag[int(u.split("/")[-2])].encode()

        class Cad(c2.Cadena):
            def crudo(c, donde, firma, *a):
                s.assertEqual((donde, firma), ("caja", "epocas(uint32)"))
                return raices.get(a[0], "0x" + "0" * 64) + "0" * 64
        s.cad = Cad({"rpc": ["x"], "contratos": {"liquidador": LIQ}})

    def tearDown(s):
        c2.bajar = s.bajar

    def test_referencia(s):
        """La última que pagó a alguien: ni la 4, que no se cerró, ni la 1, la 3 y la 6, que se cerraron sin pagar."""
        for e, ref in ((0, None), (6, None), (7, 0), (8, 0), (9, 2), (10, 2), (11, 2), (12, 5), (13, 5), (40, 5)):
            h = c2.historia_para(s.cad, "http://puesto", e)
            s.assertEqual(h["ref"], ref, e)
            s.assertEqual(h["puntos"], {} if ref is None else {dirn(8): 40 + ref, dirn(9): 0})

    def test_la_del_principio(s):
        """La historia con la que nació la red, en la única forma en que vale. En las cuentas pone «ref=h»."""
        b = f'{{"v":1,"puntos":{{"{dirn(8)}":40,"{dirn(9)}":7}}}}'.encode()
        h = c2.historia_inicial(b)
        s.assertEqual(h, {"ref": "h", "puntos": {dirn(8): 40, dirn(9): 7}})
        e = Epoca({22: 5}).alta(101, 1).cuentas()
        s.assertIn(" ref=- ", e.texto[0] + " ")
        s.assertTrue(e.c.informe(0, 1000, 0, historia=h)["texto"].split("\n")[0].endswith(" ref=h"))
        for mal in (b + b" ", b.replace(b'"v":1', b'"v":2'), b.replace(b":40", b":0"), b.replace(b":40", b":4.0"), b.replace(b"0x", b"0X"), b'{"v":1,"puntos":{}}', b"[]", b"x",
                    f'{{"v":1,"puntos":{{"{dirn(9)}":7,"{dirn(8)}":40}}}}'.encode()):
            with s.assertRaises(SystemExit, msg=mal):
                c2.historia_inicial(mal)

    def test_gastado(s):
        for e, v in ((0, {}), (1, {dirn(6): 1, dirn(7): 0}), (3, {dirn(6): 4, dirn(7): 0}), (9, {dirn(6): 10, dirn(7): 0})):
            s.assertEqual(c2.gastado_antes(s.cad, "http://puesto", e), v)

    def test_un_puesto_que_miente(s):
        """Cambiar los puntos o lo gastado no cambia ningún pago, pero sí la raíz."""
        bueno = s.pag[2]
        for a, b in ((f"{dirn(8)} 42", f"{dirn(8)} 43"), (f"{dirn(6)} 100 3", f"{dirn(6)} 100 2"), (" 3 40\n", " 3 41\n")):
            s.pag[2] = bueno.replace(a, b)
            s.assertNotEqual(s.pag[2], bueno)
            s.assertEqual(c2.historia_para(s.cad, "http://puesto", 8)["ref"], 0)
            for f, e in ((c2.historia_para, 9), (c2.gastado_antes, 3)):
                with s.assertRaises(SystemExit) as x:
                    f(s.cad, "http://puesto", e)
                s.assertIn("NO COINCIDE", str(x.exception))


class ProgramaEntero(unittest.TestCase):
    def test_contra_un_puesto(s):
        """Todo el programa contra un puesto, una puerta y una cadena de mentira que contestan por HTTP. La época 8 no está pagada; la 1, sí."""
        sillas, nodo, cuenta, repasa, suya = [100 + i for i in range(9)], 1, 3, 4, 5
        d = {k: direccion(k) for k in (*sillas, nodo, cuenta, repasa, suya)}
        h = lambda b: hashlib.sha256(b).hexdigest()
        banco = b'{"id":"ej"}\n'
        man = json.dumps({"muestreo": {"t_mil": 1000}, "umbrales": U, "modelo": {"nombre": "uno"}}).encode()
        camp = json.dumps({"tipo": "intentos", "n": 1, "intentos": 1, "max_fichas": 100, "banco": h(banco), "manifiesto": h(man)}).encode()
        # Otro modelo, con otros ejercicios y otros límites, desde el turno 295: a mitad de la época 8.
        banco2 = b'{"id":"otro"}\n'
        man2 = json.dumps({"muestreo": {"t_mil": 900}, "umbrales": U, "modelo": {"nombre": "dos"}}).encode()
        camp2 = json.dumps({"tipo": "intentos", "n": 1, "intentos": 1, "max_fichas": 87, "banco": h(banco2), "manifiesto": h(man2)}).encode()
        vig = lambda tipo="intentos", fin="", camp=camp2: json.dumps({"v": 1, "red": LIQ, "n": 1, "desde": 295, "trabajos": [{"tipo": tipo, "campana": h(camp), "manifiesto": h(man2), "factor_mil": 500}]},
                                                         separators=(",", ":")).encode() + fin.encode()
        ficheros, objetos, finales, T = {h(x): x for x in (banco, man, camp, banco2, man2, camp2, vig())}, {}, {}, 290

        def final(tipo, clave, cuerpo, ms):
            so, i = sobre(tipo, clave, {"v": 1, "red": LIQ, **cuerpo})
            objetos[i] = so
            finales[i] = {"id": i, "t": tipo, "acuses": [sobre("acuse", x, {"v": 1, "red": LIQ, "t": tipo, "id": i, "ms": ms})[0] for x in sillas[:6]]}
            return i
        for n, c in ((nodo, cuenta), (repasa, suya)):
            final("nodo", n, {"cuenta": d[c], "firma_cuenta": firmar(c, "rv1/cuenta\n" + d[n]), "huecos": 4, "desde": 270}, c2.instante(2690) * 1000)
        r = final("recibo", nodo, {"nodo": d[nodo], "turno": T, "manifiesto": h(man), "campana": h(camp),
                                   "tareas": [{"j": 0, "e": "ej", "r": [{"f": [9] * 87, "x": "eog", "w": 11000}]}]}, c2.instante(T * 10 + 5) * 1000)
        o = final("dictamen", repasa, {"nodo": d[repasa], "turno": T, "recibo": r, "j": 0, "a": 0, "veredicto": "bien", "revision": {
            "n": 87, "suma_m": 100, "suma_w": 25000, "suma_e": 11000, "max_d": 90, "lp": base64.urlsafe_b64encode(bytes([200] * 87)).decode().rstrip("="), "marca": ""}}, c2.instante(T * 10 + 14) * 1000)
        # Hechas a mano: 40 puntos del recibo y 40 del repaso; la meta es lo que se hizo en la 7, 1600: u = 2000·80/1600 = 100 y se
        # reparten 17·100 = 1700, la mitad a cada una.
        resumen = {1: f"rv1/resumen e=1 red={LIQ} u=5 uso=0 meta=9 ref=-\np {d[suya]} 9 85 0\n",
                   7: f"rv1/resumen e=7 red={LIQ} u=5 uso=0 meta=9 ref=-\np {d[cuenta]} 1500 80 0\np {FONDO} 100 5 0\n",
                   8: "\n".join([f"rv1/resumen e=8 red={LIQ} u=100 uso=0 meta=1600 ref=1", f"r {r} {d[nodo]} {d[cuenta]} {T} 40", f"d {o} {d[repasa]} {d[suya]} {T} 40",
                                 *(f"p {x} 40 850 0" for x in sorted((d[cuenta], d[suya])))]) + "\n"}
        raices, quema, aprobado = {k: c2.raiz_de(resumen[k])[2:] for k in (1, 7)}, [0], []
        def registro(que):
            n = aprobado and que == int.from_bytes(c2.keccak(b"rv1/vigencia/1"), "big")
            sha, cuando, uri = aprobado if n else ("0" * 64, 0, "")
            return sha + idn(cuando) + idn(96) + idn(len(uri)) + uri.encode().hex().ljust(64 * ((len(uri) + 31) // 32), "0")
        sel = lambda x: "0x" + c2.keccak(x.encode())[:4].hex()
        cambios = idn(64) + idn(9) + idn(9) + "".join(idn(i) + idn(0) + d[x][2:].rjust(64, "0") for i, x in enumerate(sillas))

        class Servidor(http.server.BaseHTTPRequestHandler):
            def log_message(*_): pass

            def contesta(q, b):
                q.send_response(200)
                q.end_headers()
                q.wfile.write(b if isinstance(b, bytes) else json.dumps(b).encode())

            def do_GET(q):
                x = q.path.split("/")
                if x[2] == "ficheros" and x[3] in ficheros:
                    q.contesta(ficheros[x[3]])
                elif x[2] == "ficheros":
                    q.send_error(404)
                elif q.path == "/v1/finales?epoca=8":
                    q.contesta({"ids": sorted(finales)})
                elif x[2] == "epocas":
                    q.contesta(resumen[int(x[3])].encode())
                else:
                    q.contesta((finales if x[2] == "finales" else objetos)[x[3]])

            def do_POST(q):
                x = json.loads(q.rfile.read(int(q.headers["Content-Length"])))["params"][0]["data"]
                q.contesta({"result": "0x" + {sel("cambios(uint256,uint256)"): lambda: cambios, sel("epocas(uint32)"): lambda: raices.get(int(x[10:], 16), idn(0)) + idn(0),
                                             sel("aprobado(bytes32)"): lambda: registro(int(x[10:], 16)),
                                             sel("proximaEpoca()"): lambda: idn(8), sel("presupuesto(uint256)"): lambda: idn(2000),
                                             sel("abiertaEn(uint256)"): lambda: idn(int(x[10:], 16) == c2.instante(1000) + 9 * 700), sel("quemaDe(uint32,uint256)"): lambda: idn(quema[0])}[x[:10]]()})
        srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Servidor)
        threading.Thread(target=srv.serve_forever, daemon=True).start()
        u = f"http://127.0.0.1:{srv.server_port}"
        red = {"rpc": ["http://127.0.0.1:9", u], "puertas": [u], "azar": "falso:x", "contratos": {"liquidador": LIQ, "moneda": LIQ, "caja": LIQ, "fondo": FONDO, "registro": LIQ, "genesis": c2.instante(1000), "fin": 0},
               "puestos": [{"dir": d[x]} for x in sillas], "arbitros": [], "cuentas_empresa": [], "manifiesto": h(man), "campana": h(camp),
               "perfil": {"rondas_turno": 10, "dia": 100, "meta_fichas": 1000, "min_nodos_pago": 2}}

        def corre():
            argv, sys.argv, fuera = sys.argv, ["contable2.py", "--red", f.name, "--puesto", u, "--epoca", "8"], io.StringIO()
            try:
                with contextlib.redirect_stdout(fuera), s.assertRaises(SystemExit) as x:
                    c2.main()
            finally:
                sys.argv = argv
            return x.exception.code, fuera.getvalue()
        antes = {k: os.environ.get(k) for k in ("NO_PROXY", "no_proxy")}
        os.environ.update(dict.fromkeys(antes, "127.0.0.1"))
        try:
            with tempfile.NamedTemporaryFile("w", suffix=".json") as f:
                json.dump(red, f)
                f.flush()
                codigo, dice = corre()
                s.assertEqual(codigo, 0, dice)
                s.assertIn("confirmados 1", dice)
                quema[0] = 1  # si el contrato destruyera otra cosa, los pagos no sumarían su bote
                s.assertIn("la Caja no destruiría lo mismo", corre()[0])
                quema[0] = 0
                todos = dict(finales)
                for i in [i for i in finales if finales[i]["t"] != "nodo"]:  # 30 DIA después de cerrarse solo quedan las altas
                    del finales[i]
                s.assertIn("ya han borrado los trabajos", corre()[0])
                finales.update(todos)

                # El segundo trabajo se hace con el otro modelo. Los mismos 40 puntos valen aquí la mitad: 60 para cada uno,
                # u = 2000·120/1600 = 150 y se reparten 17·150 = 2550.
                t2 = 296
                r2 = final("recibo", nodo, {"nodo": d[nodo], "turno": t2, "manifiesto": h(man2), "campana": h(camp2),
                                            "tareas": [{"j": 0, "e": "otro", "r": [{"f": [9] * 87, "x": "largo", "w": 11000}]}]}, c2.instante(t2 * 10 + 5) * 1000)
                o2 = final("dictamen", repasa, {"nodo": d[repasa], "turno": t2, "recibo": r2, "j": 0, "a": 0, "veredicto": "bien", "revision": {
                    "n": 87, "suma_m": 100, "suma_w": 25000, "suma_e": 11000, "max_d": 90, "lp": base64.urlsafe_b64encode(bytes([200] * 87)).decode().rstrip("="), "marca": ""}},
                    c2.instante(t2 * 10 + 14) * 1000)
                solo = resumen[8].splitlines()
                dos = {i: x for i, x in ((r, solo[1]), (r2, f"r {r2} {d[nodo]} {d[cuenta]} {t2} 20"))}, {o: solo[2], o2: f"d {o2} {d[repasa]} {d[suya]} {t2} 20"}
                buena = "\n".join([f"rv1/resumen e=8 red={LIQ} u=150 uso=0 meta=1600 ref=1", *(m[i] for m in dos for i in sorted(m)),
                                   *(f"p {x} 60 1275 0" for x in sorted((d[cuenta], d[suya])))]) + "\n"
                sin = "\n".join([solo[0], *(m[i] for m in ({r: solo[1], r2: f"r {r2} {d[nodo]} {d[cuenta]} {t2} 0"}, {o: solo[2]}) for i in sorted(m)), *solo[3:]]) + "\n"
                a_tiempo = c2.instante(2950) - 100
                for que, aprueba, sale in (("a tiempo", (h(vig()), a_tiempo, ""), buena), ("un segundo tarde", (h(vig()), a_tiempo + 1, ""), sin), ("ninguna", (), sin),
                                           ("mal escrita", (h(vig(fin="\n")), a_tiempo, ""), sin)):
                    ficheros[h(vig(fin="\n"))] = vig(fin="\n")
                    aprobado[:] = aprueba
                    for texto in (buena, sin):
                        resumen[8] = texto
                        s.assertEqual(corre()[0] == 0, texto == sale, que)
                resumen[8], aprobado[:] = buena, (h(vig()), a_tiempo, "")
                s.assertIn("hecho con uno y después con dos", corre()[1])
                # Quien no lo tiene en su puerta lo baja de donde se publicó; y un trabajo desconocido no se paga mal: no se hacen las cuentas.
                ficheros["publicado"] = ficheros.pop(h(vig()))
                aprobado[2] = f"{u}/v1/ficheros/publicado"
                s.assertEqual(corre()[0], 0)
                rota = camp2.replace(b'"n": 1', b'"n": 2')
                ficheros[h(rota)] = rota
                for mala in (vig("cantar"), vig(camp=rota)):
                    ficheros[h(mala)] = mala
                    aprobado[:] = (h(mala), a_tiempo, "")
                    s.assertIn("un trabajo que no conozco", corre()[0])
                aprobado[:] = []
                for i in (r2, o2):
                    del finales[i]
                resumen[8] = "\n".join(solo) + "\n"

                resumen[1] = resumen[1].replace(" 9 85 ", " 8 85 ")  # el puesto cambia la historia de quien repasa
                s.assertIn("NO COINCIDE", corre()[0])
        finally:
            srv.shutdown()
            srv.server_close()
            for k, v in antes.items():
                os.environ.pop(k) if v is None else os.environ.__setitem__(k, v)


if __name__ == "__main__":
    unittest.main()
