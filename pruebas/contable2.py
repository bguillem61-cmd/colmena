#!/usr/bin/env python3
"""Segundo calculador, escrito aparte y solo con la biblioteca de Python.

Descarga de un puesto todos los objetos de una época, comprueba cada firma y rehace las cuentas
siguiendo spec/PROTOCOLO.md. Si su resultado no coincide con el del programa principal, uno de los dos
está mal. No comparte código con él. De las épocas ya pagadas, el puesto tiene que enseñar justo el resumen que da la
raíz de la cadena: de ahí salen quién podía repasar, lo ya gastado y el divisor de la siguiente.

  contable2.py --red red.json --puesto http://127.0.0.1:8101/a1 --epoca 3
"""
import argparse, base64, bisect, hashlib, json, re, sys, urllib.request

# ---------- keccak y firmas ----------
RC = []
_r = 1
for _ in range(24):
    c = 0
    for j in range(7):
        if _r & 1:
            c |= 1 << ((1 << j) - 1)
        _r = (_r << 1) ^ (0x171 if _r & 0x80 else 0)
    RC.append(c)
M = (1 << 64) - 1
ROT = [[0, 36, 3, 41, 18], [1, 44, 10, 45, 2], [62, 6, 43, 15, 61], [28, 55, 25, 21, 56], [27, 20, 39, 8, 14]]


def _f(a):
    for rc in RC:
        c = [a[x][0] ^ a[x][1] ^ a[x][2] ^ a[x][3] ^ a[x][4] for x in range(5)]
        d = [c[(x - 1) % 5] ^ (((c[(x + 1) % 5] << 1) | (c[(x + 1) % 5] >> 63)) & M) for x in range(5)]
        a = [[a[x][y] ^ d[x] for y in range(5)] for x in range(5)]
        b = [[0] * 5 for _ in range(5)]
        for x in range(5):
            for y in range(5):
                r, v = ROT[x][y], a[x][y]
                b[y][(2 * x + 3 * y) % 5] = ((v << r) | (v >> (64 - r))) & M if r else v
        a = [[b[x][y] ^ (~b[(x + 1) % 5][y] & M & b[(x + 2) % 5][y]) for y in range(5)] for x in range(5)]
        a[0][0] ^= rc
    return a


def keccak(m):
    n = 136
    p = bytearray(m) + b"\x01" + b"\x00" * ((-len(m) - 2) % n) + b"\x80" if (len(m) + 1) % n else bytearray(m) + b"\x81"
    a = [[0] * 5 for _ in range(5)]
    for o in range(0, len(p), n):
        for i in range(17):
            a[i % 5][i // 5] ^= int.from_bytes(p[o + 8 * i:o + 8 * i + 8], "little")
        a = _f(a)
    return b"".join(a[i % 5][i // 5].to_bytes(8, "little") for i in range(4))


P = 2**256 - 2**32 - 977
N = 0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141
G = (0x79BE667EF9DCBBAC55A06295CE870B07029BFCDB2DCE28D959F2815B16F81798, 0x483ADA7726A3C4655DA4FBFC0E1108A8FD17B448A68554199C47D08FFB10D4B8)


def doble(p):
    x, y, z = p
    if not y:
        return (0, 1, 0)
    s = 4 * x * y * y % P
    m = 3 * x * x % P
    x3 = (m * m - 2 * s) % P
    return x3, (m * (s - x3) - 8 * pow(y, 4, P)) % P, 2 * y * z % P


def suma(p, q):
    if not p[2]:
        return q
    if not q[2]:
        return p
    z1, z2 = p[2] * p[2] % P, q[2] * q[2] % P
    u1, u2 = p[0] * z2 % P, q[0] * z1 % P
    s1, s2 = p[1] * z2 * q[2] % P, q[1] * z1 * p[2] % P
    if u1 == u2:
        return doble(p) if s1 == s2 else (0, 1, 0)
    h, r = u2 - u1, s2 - s1
    h2 = h * h % P
    h3, v = h * h2 % P, u1 * h2 % P
    x = (r * r - h3 - 2 * v) % P
    return x, (r * (v - x) - s1 * h3) % P, h * p[2] * q[2] % P


def dos_por(a, p, b, q):
    """a·p + b·q a la vez."""
    p, q = (*p, 1), (*q, 1)
    t = {(1, 0): p, (0, 1): q, (1, 1): suma(p, q)}
    r = (0, 1, 0)
    for i in range(255, -1, -1):
        r = doble(r)
        k = (a >> i & 1, b >> i & 1)
        if k != (0, 0):
            r = suma(r, t[k])
    if not r[2]:
        raise ValueError("punto en el infinito")
    zi = pow(r[2], -1, P)
    return r[0] * zi * zi % P, r[1] * zi**3 % P


def quien(texto, firma):
    b = bytes.fromhex(firma[2:]) if firma.startswith("0x") else b""
    if len(b) != 65 or b[64] not in (27, 28):
        raise ValueError("firma mal formada")
    r, s = int.from_bytes(b[:32], "big"), int.from_bytes(b[32:64], "big")
    if not (0 < r < N and 0 < s <= N // 2):
        raise ValueError("firma maleable")
    m = texto.encode()
    z = int.from_bytes(keccak(b"\x19Ethereum Signed Message:\n" + str(len(m)).encode() + m), "big")
    y2 = (pow(r, 3, P) + 7) % P
    y = pow(y2, (P + 1) // 4, P)
    if y * y % P != y2:
        raise ValueError("firma imposible")
    if y & 1 != b[64] - 27:
        y = P - y
    ri = pow(r, -1, N)
    x, y = dos_por(-z * ri % N, G, s * ri % N, (r, y))
    return "0x" + keccak(x.to_bytes(32, "big") + y.to_bytes(32, "big"))[12:].hex()


def b64(s):
    if not re.fullmatch("[A-Za-z0-9_-]*", s):
        raise ValueError("base64 mal escrito")
    return base64.urlsafe_b64decode(s + "=" * (-len(s) % 4))


def enteros(*x):
    if any(type(v) is not int for v in x):
        raise ValueError("un número que no es entero")


def abrir(s, tipo):
    if s["t"] != tipo:
        raise ValueError("tipo cambiado")
    c = b64(s["c"])
    i = hashlib.sha256(c).hexdigest()
    return i, quien(f"rv1/{tipo}\n{i}", s["f"]), json.loads(c)


# ---------- sorteos ----------
def res(*p):
    return hashlib.sha256(b"".join(p)).digest()


def u16(n): return n.to_bytes(2, "big")
def u64(n): return n.to_bytes(8, "big")
def dir_(d): return bytes.fromhex(d[2:])


# ---------- reglas de pago (PROTOCOLO, sección 4; MOTOR, sección 6) ----------
def puntos(n, w):
    """Puntos de un intento de n fichas con evidencia declarada w, en milésimas. Los primeros 6000 no se pagan."""
    return 0 if w <= 6000 else min(n, (w - 6000) * 8 // 1000)


def veredicto(m, w, e, d, marca, dicha, t, u):
    """bien, duda o mal: sale de los números de quien repasa y de la evidencia que declaró el recibo (dicha). w es la
    evidencia entera que se midió y e, la contada por tramos: lo declarado solo se compara con e, y todo lo demás usa w.
    El salto de 8000 y el margen de 105/100 + 300 salen de la medida del banco del 29-12-2026: hay que pasarlos a MOTOR."""
    poca, mm = w < u["min_w"], m * t // 1000 * t // 1000
    r = m * 1000 // w * t // 1000 * t // 1000 if w else 0
    if d * t // 1000 > 8000 or (mm > 2000 + w // 5 if poca else r > u["r_mal"]) or dicha > e * 5 // 4 + 500:
        return "mal"
    if (mm > 500 + w * 8 // 100 if poca else r > u["r_bien"]) or d > u["salto_d"] or marca != "" or dicha > e * 105 // 100 + 300:
        return "duda"
    return "bien"


def que(az, recibo, p):
    """Qué intento de un recibo se repasa, por su posición. Cada uno pesa 8 más sus puntos."""
    x = int.from_bytes(res(b"rv1/que", az, recibo.encode())[:8], "big") % (8 * len(p) + sum(p))
    for i, v in enumerate(p):
        if x < 8 + v:
            return i
        x -= 8 + v


def acumular(historia):
    """Las cuentas con trabajo pagado, en orden de dirección, y lo que suman hasta cada una."""
    c, h = sorted(x for x, p in historia.items() if p > 0), []
    for x in c:
        h.append(historia[x] + (h[-1] if h else 0))
    return c, h


def elegidos(az, recibo, cuenta, acumulado, nodos_de):
    """Los nodos que pueden repasar un recibo: hasta tres [(nodo, cuenta)], de cuentas distintas y ninguna la del recibo."""
    (cuentas, hasta), r = acumulado, []
    for i in range(256 if cuentas else 0):
        h = res(b"rv1/repaso", az, recibo.encode(), u16(i))
        c = cuentas[bisect.bisect_right(hasta, int.from_bytes(h[:8], "big") % hasta[-1])]
        n = [] if c == cuenta or c in (x[1] for x in r) else nodos_de(c)
        if n:
            r.append((n[int.from_bytes(h[8:16], "big") % len(n)], c))
            if len(r) == 3:
                break
    return r


def desmiente(arb, d):
    """El árbitro miró el mismo intento y le sale lo contrario, o las probabilidades de las fichas no cuadran."""
    a, b = arb["revision"], d["revision"]
    return {arb["veredicto"], d["veredicto"]} == {"bien", "mal"} or sum(abs(x - y) for x, y in zip(a["lp"], b["lp"])) > 15 * b["n"] + 255


def decide(dicen):
    """Qué resulta de lo que dicen los árbitros, {quién: 1 o -1}. Manda lo que digan seis puestos, que van por su número; si no, la
    mayoría de los de red.json, que van por su dirección. En un empate, nadie: 0."""
    for x in (1, -1):
        if sum(v == x for q, v in dicen.items() if type(q) is int) >= 6:
            return x
    t = sum(v for q, v in dicen.items() if type(q) is str)
    return (t > 0) - (t < 0)


def balance(arbitrajes):
    """Lo que resulta de los que dicen «bien» y los que dicen «mal». El que dice las dos cosas de un recibo dice «mal»."""
    v = {}
    for q, d in arbitrajes:
        if d["veredicto"] == "mal":
            v[q] = -1
        elif d["veredicto"] == "bien":
            v.setdefault(q, 1)
    return decide(v)


def estado(P, arb, arb_q, dicen):
    """En qué queda un recibo. arb: todos sus arbitrajes; arb_q: los del intento que toca; dicen: los veredictos de los repasos que cuentan."""
    if balance(arb) < 0:
        return "anulado"
    if not P:
        return "cero"
    if balance(arb_q) > 0:
        return "avalado"
    if dicen.count("bien") > dicen.count("mal"):
        return "confirmado"
    # Un «mal» o un «duda» lo deja en duda, lo diga un voluntario, un árbitro o seis puestos.
    return "en duda" if dicen or decide({q: 1 for q, d in arb if d["veredicto"] != "bien"}) > 0 else "sin comprobar"


def los_que_cobran(recibos, senalado):
    """Qué recibos de un nodo en una época cobran. recibos: [(id, puntos posibles, estado)] en orden de id."""
    if senalado or any(e == "anulado" for _, _, e in recibos):
        return {i for i, _, e in recibos if e == "avalado"}
    si = {i for i, _, e in recibos if e in ("avalado", "confirmado")}
    queda = 9 * sum(p for i, p, _ in recibos if i in si)
    for i, p, e in recibos:
        if e == "sin comprobar" and p <= queda:
            si.add(i)
            queda -= p
    return si


GEN_DRAND, PERIODO = 1692803367, 3


def instante(ronda): return GEN_DRAND + (ronda - 1) * PERIODO


class Azar:
    def __init__(s, modo, ficheros):
        s.modo, s.memo, s.fic = modo, {}, ficheros

    def __call__(s, ronda):
        if s.modo.startswith("falso:"):
            return res(f"rv1/azar-falso\n{s.modo[6:]}\n{ronda}".encode())
        if ronda not in s.memo:
            u = f"https://api.drand.sh/52db9ba70e0cc0f6eaf7803dd07447a1f5477735fd3f661792ba94600c84e971/public/{ronda}"
            s.memo[ronda] = bytes.fromhex(pedir(u)["randomness"])
        return s.memo[ronda]


# ---------- red ----------
def bajar(u):
    r = urllib.request.Request(u, headers={"User-Agent": "contable2"})
    with urllib.request.urlopen(r, timeout=60) as x:
        return x.read()


def pedir(u):
    return json.loads(bajar(u))


# ---------- árbol de pagos ----------
def hoja(e, cuenta, nuevas, uso):
    return keccak(keccak(e.to_bytes(32, "big") + dir_(cuenta).rjust(32, b"\0") + nuevas.to_bytes(32, "big") + uso.to_bytes(32, "big")))


def raiz(hojas):
    h = sorted(hojas)
    n = len(h)
    t = [b""] * (n - 1) + h[::-1]
    for i in range(n - 2, -1, -1):
        a, b = sorted((t[2 * i + 1], t[2 * i + 2]))
        t[i] = keccak(a + b)
    return "0x" + t[0].hex()


def huella(texto):
    """sha256 de un resumen entero. De los antiguos puede quedar solo la cola: se sigue la cuenta desde donde dice su primera línea."""
    if not texto.startswith("rv1/cola "):
        return hashlib.sha256(texto.encode()).digest()
    cab, resto = texto.split("\n", 1)
    x = dict(y.split("=") for y in cab.split()[1:])
    return sha256_desde(bytes.fromhex(x["estado"]), int(x["antes"]), resto.encode())


def sha256_desde(estado, antes, b):
    """Termina un sha256 del que ya se han comido «antes» bytes (múltiplo de 64). Escrito a partir de la norma."""
    total = antes + len(b)
    b += b"\x80" + bytes(-(total + 9) % 64) + (8 * total).to_bytes(8, "big")
    m, giro = 2**32 - 1, lambda x, n: x >> n | x << 32 - n & 2**32 - 1
    ks = [int(p ** (1 / 3) % 1 * 2**32) for p in range(2, 312) if all(p % q for q in range(2, p))]
    h = [int.from_bytes(estado[i:i + 4], "big") for i in range(0, 32, 4)]
    for p in range(0, len(b), 64):
        w = [int.from_bytes(b[p + i:p + i + 4], "big") for i in range(0, 64, 4)]
        for i in range(16, 64):
            x, y = w[i - 15], w[i - 2]
            w.append(w[i - 16] + (giro(x, 7) ^ giro(x, 18) ^ x >> 3) + w[i - 7] + (giro(y, 17) ^ giro(y, 19) ^ y >> 10) & m)
        A, B, C, D, E, F, G, H = h
        for i in range(64):
            t = H + (giro(E, 6) ^ giro(E, 11) ^ giro(E, 25)) + (E & F ^ ~E & G) + ks[i] + w[i]
            u = (giro(A, 2) ^ giro(A, 13) ^ giro(A, 22)) + (A & B ^ A & C ^ B & C)
            A, B, C, D, E, F, G, H = t + u & m, A, B, C, D + t & m, E, F, G
        h = [x + y & m for x, y in zip(h, (A, B, C, D, E, F, G, H))]
    return b"".join(x.to_bytes(4, "big") for x in h)


assert sha256_desde(bytes.fromhex("6a09e667bb67ae853c6ef372a54ff53a510e527f9b05688c1f83d9ab5be0cd19"), 0, b"abc" * 40) == hashlib.sha256(b"abc" * 40).digest()


def raiz_de(texto):
    """Raíz de los pagos de un resumen. Una hoja más, el sello, la ata al texto entero: no paga nada y su dirección no es de nadie."""
    l = [x.split() for x in texto.splitlines()]
    e, sello = int(l[0][1][2:]), res(b"rv1/sello", huella(texto))[12:]
    return raiz([hoja(e, x[1], int(x[3]), int(x[4])) for x in l if x[0] == "p"] + [hoja(e, "0x" + sello.hex(), 0, 0)])


def reparto(total, pesos):
    """Parte entera para cada uno y lo que sobra de uno en uno, por orden de dirección."""
    s = sum(pesos.values())
    r = {c: total * p // s for c, p in pesos.items()}
    for c in sorted(r)[:total - sum(r.values())]:
        r[c] += 1
    return r


assert keccak(b"").hex() == "c5d2460186f7233c927e7db2dcc703c0e500b653ca82273b7bfad8045d85a470"
assert keccak(b"abc").hex() == "4e03657aea45a94fc7d47ba826c8d667c0d1e6e33a64a036ec44f58fa12d6c45"


def respaldadas(unidades, historia):
    """De lo hecho en una carrera, lo que es de quien ya había cobrado por enseñar: de cada cuenta, hasta lo que enseñaba entonces. Es lo que da respaldo y lo que cobra: así, quien abre la carrera
    no gana nada metiendo cuentas inventadas ni hinchando las suyas."""
    return {c: m for c, n in unidades.items() if (m := min(n, historia.get(c, 0)))}


def cual_cobra(ellas, historia, bolsa, queda, meta, pocas, ya=0):
    """De unas aspirantes, la que cobra y cuánto se crea por ella: (la aspirante con su M, su t, su respaldo y de quién es, u) o (None, 0). A cada una se le resta lo que supera la mejor de las que tienen al menos su mismo respaldo, y
    cobra la que más saca. Así una copia, aunque salga una décima mejor, no tapa a la buena; ni una mala con mucho apoyo, a otra mejor. `ya`: lo que ya se pagó por superar a la IA de la red (ver ya_pagado)."""
    ellas = [y | {"unidades": {c: n for c, n in y["unidades"].items() if n}} for y in ellas]
    ellas = [y | {"respaldadas": respaldadas(y["unidades"], historia)} for y in ellas]
    con, sacan = {y["id"]: sum(y["respaldadas"].values()) for y in ellas}, []
    for y in ellas:
        otras = [z["supera"] for z in ellas if z["id"] != y["id"] and con[z["id"]] >= con[y["id"]]]
        M = max(0, min(y["mejora"], y["supera"] - max([ya, *otras]), 10_000))
        u = min(bolsa * con[y["id"]] * 3 * M // (40_000 * meta), queda) if len(y["unidades"]) >= pocas else 0
        if u:
            sacan.append((-u, y["id"], y | {"M": M, "t": sum(y["unidades"].values()), "respaldo": con[y["id"]]}))
    u, _, ella = min(sacan, key=lambda x: x[:2], default=(0, "", None))
    return ella, -u


# ---------- cadena, solo lectura ----------
class Cadena:
    def __init__(s, red):
        s.urls, s.c = red["rpc"], red["contratos"]

    def leer(s, donde, firma, *args):
        return int(s.crudo(donde, firma, *args), 16)

    def cambios(s):
        """Quién ha ocupado cada puesto y desde cuándo: [(puesto, desde, cuenta)], en orden. Los nueve primeros, los del principio."""
        r, total = [], 9
        while len(r) < total:
            b = bytes.fromhex(s.crudo("liquidador", "cambios(uint256,uint256)", len(r), 200)[2:])
            w = [int.from_bytes(b[i:i + 32], "big") for i in range(0, len(b), 32)]
            total, p = w[1], w[0] // 32
            if not w[p]:
                raise ValueError("la lista de cambios no llega entera")
            r += [(w[p + 1 + 3 * k], w[p + 2 + 3 * k], "0x%040x" % w[p + 3 + 3 * k]) for k in range(w[p])]
        return r

    def raiz(s, e):
        """Raíz con la que se pagó una época, o None si no se pagó."""
        r = s.crudo("caja", "epocas(uint32)", e)[:66]
        return r if int(r, 16) else None

    def aprobado(s, nombre):
        """Lo que hay en el Registro con un nombre: (sha256, hora en que se aprobó, dirección). None si no hay nada."""
        b = bytes.fromhex(s.crudo("registro", "aprobado(bytes32)", int.from_bytes(keccak(nombre.encode()), "big"))[2:])
        cuando, p = (int.from_bytes(b[i:i + 32], "big") for i in (32, 64))
        return (b[:32].hex(), cuando, b[p + 32:p + 32 + int.from_bytes(b[p:p + 32], "big")].decode()) if cuando else None

    def crudo(s, donde, firma, *args):
        d = "0x" + keccak(firma.encode())[:4].hex() + "".join((dir_(a).rjust(32, b"\0") if isinstance(a, str) else a.to_bytes(32, "big")).hex() for a in args)
        return s.pedir("eth_call", {"to": s.c[donde], "data": d}, "latest")

    def pedir(s, metodo, *p):
        """Pregunta al primer acceso a la cadena que conteste."""
        q = json.dumps({"jsonrpc": "2.0", "id": 1, "method": metodo, "params": p}).encode()
        for k, u in enumerate(s.urls):
            try:
                r = urllib.request.Request(u, data=q, headers={"Content-Type": "application/json", "User-Agent": "contable2"})
                with urllib.request.urlopen(r, timeout=30) as x:
                    j = json.loads(x.read())
                if "error" in j:
                    raise RuntimeError(j["error"])
                return j["result"]
            except (OSError, ValueError, RuntimeError):
                if k == len(s.urls) - 1:
                    raise


# ---------- vigencias (PROTOCOLO, «Vigencias») ----------
class Trabajo:
    """Una de las cosas que se hacen en un turno: con qué modelo, con qué ejercicios y qué factor llevan sus puntos."""
    def __init__(s, man, camp, banco, factor, campana, manifiesto, aspirante=""):
        s.man, s.camp, s.banco, s.factor, s.campana, s.manifiesto, s.aspirante = man, camp, banco, factor, campana.lower(), manifiesto.lower(), aspirante

    def puntos(s, n, w):
        return puntos(n, w) * s.factor // 1000


def traer_trabajo(fijado, campana, manifiesto, factor, aspirante=""):
    """Un trabajo con sus ficheros, o None si no se entienden o no cuadran entre sí."""
    try:
        man, camp = json.loads(fijado(manifiesto)), json.loads(fijado(campana))
        banco = [json.loads(x)["id"] for x in fijado(camp["banco"]).splitlines() if x.strip()]
        return Trabajo(man, camp, banco, factor, campana, manifiesto, aspirante) if camp["manifiesto"].lower() == manifiesto.lower() and camp["n"] == len(banco) else None
    except (ValueError, KeyError, TypeError, AttributeError):
        return None


def leer_vigencia(b, liq):
    """La vigencia que hay en un fichero, o None si no es una de esta red escrita en la única forma que vale."""
    try:
        v = json.loads(b)
        # El primero puede decir a qué IA se enseña desde entonces, por su nombre; si no lo dice, es la de red.json.
        trabajos = [{k: t[k] for k in ("tipo", "campana", "manifiesto", "factor_mil", *(("aspirante",) if i == 0 and "aspirante" in t else ()))} for i, t in enumerate(v["trabajos"])]
        enteros(v["n"], v["desde"], *(t["factor_mil"] for t in trabajos))
        bien = json.dumps({"v": 1, "red": liq, "n": v["n"], "desde": v["desde"], "trabajos": trabajos}, separators=(",", ":")).encode() == b
        bien = bien and v["desde"] <= 1 << 40 and 1 <= len(trabajos) <= 16 and len({t["campana"] for t in trabajos}) == len(trabajos)
        return v if bien and all(re.fullmatch(r"[a-z][a-z_]{0,31}", t["tipo"]) and 1 <= t["factor_mil"] <= 10**6 and
                                 all(re.fullmatch(r"[0-9a-f]{64}", t[k]) for k in ("campana", "manifiesto", "aspirante") if k in t) for t in trabajos) else None
    except (ValueError, KeyError, TypeError, AttributeError):
        return None


def vigencias(cad, red, fijado):
    """[(primer turno, trabajos)] en orden. La primera es la de red.json; las demás, las que se aprobaron a tiempo. En una con un trabajo
    que no se conoce o que no se entiende, trabajos es None."""
    nace = red.get("aspirante") or ""
    r, n = [(0, [traer_trabajo(fijado, red["campana"], red["manifiesto"], 1000, nace) or sys.exit("no entiendo los ficheros de red.json")])], 1
    while red["contratos"].get("registro") and (a := cad.aprobado(f"rv1/vigencia/{n}")):
        sha, cuando, uri = a
        v = leer_vigencia(fijado(sha, uri), red["contratos"]["liquidador"].lower())
        if v and v["n"] == n and v["desde"] > r[-1][0] and cuando + red["perfil"]["dia"] <= instante(v["desde"] * red["perfil"]["rondas_turno"]):
            l = [t["tipo"] == "intentos" and traer_trabajo(fijado, t["campana"], t["manifiesto"], t["factor_mil"], t.get("aspirante") or nace) for t in v["trabajos"]]
            r.append((v["desde"], l if all(l) else None))
        n += 1
    return r


# ---------- cuentas ----------
class Cuentas:
    def __init__(s, red, man, camp, banco, azar, objetos, cambios=None, siguen=()):
        """objetos: lista de (tipo, sobre, acuses). Solo cuentan los que tienen 6 acuses de puestos distintos.
        cambios: quién ha ocupado cada puesto, como Cadena.cambios(). Sin ellos, los nueve de red.json para siempre.
        man, camp, banco: los de red.json. siguen: las vigencias que vienen después, como las da vigencias()."""
        s.red, s.az = red, azar
        s.vig = [(0, [Trabajo(man, camp, banco, 1000, red.get("campana", ""), red.get("manifiesto", ""), red.get("aspirante") or "")]), *siguen]
        s.liq = red["contratos"]["liquidador"].lower()
        s.n, s.dia, s.gen = red["perfil"]["rondas_turno"], red["perfil"]["dia"], red["contratos"]["genesis"]
        s.titulares(cambios or [(i, 0, p["dir"]) for i, p in enumerate(red["puestos"])])
        s.arbitros = {a.lower() for a in red["arbitros"]}
        s.avisos, s.altas, s.recibos, s.dict, s.arb, s.vales, s.memo = [], {}, {}, {}, {}, {}, {}
        for tipo, so, acuses in objetos:
            try:
                i, q, c = abrir(so, tipo)
                if c.get("v") != 1 or c.get("red") != s.liq:
                    raise ValueError("es de otra red")
                if tipo in ("recibo", "dictamen", "arbitraje") and c["nodo"] != q:
                    raise ValueError("lo firma otro")
                hay, limite, antes = {}, s.plazo(tipo, c), s.comienzo(tipo, c)
                for a in acuses:
                    try:
                        _, p, ca = abrir(a, "acuse")
                        ms = ca["ms"]
                        texto = json.dumps({"v": 1, "red": s.liq, "t": tipo, "id": i, "ms": ms}, separators=(",", ":")).encode()
                        if type(ms) is not int or base64.urlsafe_b64encode(texto).rstrip(b"=").decode() != a["c"]:
                            continue
                    except (ValueError, KeyError, TypeError):
                        continue  # uno que no vale ni cuenta ni estorba
                    n = s.silla(p, ms // 1000)  # un voto por puesto, no por cuenta
                    if tipo == "arbitraje" and c.get("puesto") and s.silla(q, ms // 1000) != c["puesto"] - 1:
                        continue  # a esa hora quien firma no ocupaba el puesto por el que habla
                    if n is not None and max(1, antes) <= ms and (ms <= limite or tipo == "arbitraje" and s.otra_vez(c, ms)):
                        hay[n] = min(ms, hay.get(n, ms))
                if len(hay) < 6:
                    raise ValueError("tiene %d acuses a tiempo" % len(hay))
                c["_ms"] = sorted(hay.values())[5]
                {"nodo": s._alta, "recibo": s._recibo, "dictamen": s._dictamen, "arbitraje": s._arbitraje, "vale": s._vale}[tipo](i, q, c)
            except (ValueError, KeyError, TypeError) as e:
                s.avisos.append(f"{tipo}: {e}")

    def titulares(s, cambios):
        """De la lista de cambios a periodos por cuenta: [(puesto, desde, hasta)]. Los nueve primeros, desde siempre."""
        por, s.sillas = {}, {}
        for k, (i, t, q) in enumerate(cambios):
            l = por.setdefault(i, [])
            if not l or l[-1][1] != q.lower():  # si un relevo renueva a la misma persona, la silla no ha cambiado de manos
                l.append((float("-inf") if k < 9 else t, q.lower()))
        for i, l in por.items():
            for k, (t, q) in enumerate(l):
                s.sillas.setdefault(q, []).append((i, t, l[k + 1][0] if k + 1 < len(l) else float("inf")))

    def otra_vez(s, c, ms):
        """¿Se puede arbitrar otra vez a esa hora, fuera de plazo? Los 10 DIA que siguen a un cambio de manos: desde que se sentó el sexto de
        los titulares de esa hora que llegaron después de empezar la época."""
        ini = s.gen + s.epoca(c["turno"]) * 7 * s.dia
        t = sorted(d for l in s.sillas.values() for _, d, h in l if ini < d <= ms // 1000 < h)
        return len(t) >= 6 and ms <= (t[5] + 10 * s.dia) * 1000

    def silla(s, quien, seg):
        """Puesto que ocupaba una cuenta en un segundo, o None."""
        return next((i for i, desde, hasta in s.sillas.get(quien, []) if desde <= seg < hasta), None)

    def primer_turno(s, seg):
        t = ((seg - GEN_DRAND) // PERIODO + 1) // s.n
        while instante(t * s.n) < seg:
            t += 1
        return t

    def comienzo(s, tipo, c):
        """Primera milésima en la que un puesto puede haber recibido el objeto. Un acuse anterior lleva la hora cambiada."""
        if tipo in ("recibo", "vale"):
            return instante(c["turno"] * s.n) * 1000 - 2000
        if tipo in ("dictamen", "arbitraje"):
            return instante((c["turno"] + 1) * s.n + 2) * 1000 - 2000
        n = max(1000, s.primer_turno(s.gen + 7 * s.dia) - s.primer_turno(s.gen))  # antelación máxima de un alta
        return instante((c["desde"] - n) * s.n) * 1000 if c["desde"] > n else 0

    def plazo(s, tipo, c):
        """Última milésima en la que vale un acuse."""
        if tipo == "nodo":
            return (instante(c["desde"] * s.n) - 1) * 1000 - 1
        if tipo == "recibo":
            return (instante((c["turno"] + 1) * s.n) + 3) * 1000
        if tipo == "dictamen":
            return (instante((c["turno"] + 2) * s.n) + 3) * 1000
        if tipo == "vale":
            return (instante((c["turno"] + 3) * s.n) + 3) * 1000
        if tipo == "arbitraje":
            return (s.gen + (s.epoca(c["turno"]) + 1) * 7 * s.dia + 10 * s.dia) * 1000
        raise ValueError("tipo desconocido")

    def _alta(s, i, q, c):
        enteros(c["desde"], c["huecos"])
        if quien("rv1/cuenta\n" + q, c["firma_cuenta"]) != c["cuenta"] or not 0 <= c["huecos"] <= 64:
            raise ValueError("alta no válida")
        s.altas.setdefault(q, []).append((c["desde"], i, c))

    def _recibo(s, i, q, c):
        # Una lista vacía también puede venir escrita como null.
        tareas = [{"j": x["j"], "e": x["e"], "r": [{"f": r["f"] or [], "x": r["x"], "w": r["w"]} for r in x["r"] or []]} for x in c["tareas"] or []]
        enteros(c["turno"], *(x["j"] for x in tareas), *(v for x in tareas for r in x["r"] for v in (r["w"], *r["f"])))
        s.recibos[i] = (q, {"turno": c["turno"], "campana": c["campana"], "manifiesto": c["manifiesto"], "tareas": tareas})

    def _dictamen(s, i, q, c):
        if q in s.arbitros or "puesto" in c:  # ya tiene su voz como árbitro
            raise ValueError("un árbitro no repasa como voluntario")
        s.dict.setdefault(c["recibo"], []).append((i, q, s.medido(c)))

    def _vale(s, i, q, c):
        enteros(c["turno"], c["fichas"])
        if c["cuenta"] != q or not 1 <= c["fichas"] <= 1024 or c["turno"] < 1:
            raise ValueError("vale no válido")
        s.vales[i] = (q, c)

    def _arbitraje(s, i, q, c):
        p = c.get("puesto")
        if p is not None and not (type(p) is int and 1 <= p <= 9):
            raise ValueError("puesto que no existe")
        if p or q in s.arbitros:  # quien ocupa un puesto habla por él; de si lo ocupaba ya han decidido los acuses
            s.arb.setdefault(c["recibo"], []).append((i, p or q, s.medido(c)))

    def medido(s, c):
        """Un repaso con sus números revisados y las probabilidades ya en bytes: una por ficha."""
        r = c["revision"]
        medidas = r["suma_m"], r["suma_w"], r["suma_e"], r["max_d"]
        enteros(c["turno"], c["j"], c["a"], r["n"], *medidas)
        r["lp"] = b64(r["lp"])
        if len(r["lp"]) != r["n"] or not all(0 <= x <= 1 << 40 for x in medidas) or r["suma_e"] > r["suma_w"] + 1 or type(r["marca"]) is not str or not c["veredicto"]:
            raise ValueError("repaso con números imposibles")
        return c

    def trabajos(s, t):
        """Los de la última vigencia que empieza en ese turno o antes."""
        return next(l for d, l in reversed(s.vig) if d <= t)

    def trabajo(s, c):
        """El que se hizo en un recibo, o None si en su turno no lo había."""
        return next((w for w in s.trabajos(c["turno"]) if (w.campana, w.manifiesto) == (c["campana"], c["manifiesto"])), None)

    def alta(s, nodo, t):
        """La última alta con desde <= t; a igualdad de turno, la de menor identificador."""
        x = [(d, i, c) for d, i, c in s.altas.get(nodo, []) if d <= t]
        if not x:
            return None
        d = max(y[0] for y in x)
        return min(((i, c) for dd, i, c in x if dd == d), key=lambda y: y[0])[1]

    def epoca(s, t):
        x = instante(t * s.n) - s.gen
        return x // (7 * s.dia) if x >= 0 else None

    def nodos(s, t):
        """Nodos de cada cuenta con alta y huecos en un turno, en orden de dirección."""
        if t not in s.memo:
            s.memo[t] = r = {}
            for n in sorted(s.altas):
                al = s.alta(n, t)
                if al and al["huecos"] > 0:
                    r.setdefault(al["cuenta"], []).append(n)
        return s.memo[t]

    def fallo(s, nodo, c):
        """Motivo por el que un recibo no vale, o None."""
        t, al, w = c["turno"], s.alta(nodo, c["turno"]), s.trabajo(c)
        if not al or al["huecos"] == 0:
            return "sin alta"
        if not w:
            return "otra campaña o modelo"
        if not c["tareas"]:
            return "vacío"
        az, mx = s.az(t * s.n), w.camp["max_fichas"]
        for i, x in enumerate(c["tareas"]):
            if x["j"] != i or i >= al["huecos"]:
                return "huecos salteados o de más"
            sem = res(b"rv1/tarea", dir_(s.liq), u64(t), az, dir_(nodo), u16(i))
            if w.banco[int.from_bytes(sem[:8], "big") % len(w.banco)] != x["e"]:
                return "ejercicio que no tocaba"
            if len(x["r"]) != w.camp["intentos"]:
                return "faltan intentos"
            for r in x["r"]:
                n, fin = len(r["f"]), r["x"]
                if n > mx or min(r["f"], default=0) < 0 or not 0 <= r["w"] <= 125 * (n + 1) or fin not in ("eog", "largo", "bucle") or \
                        fin == "largo" and n != mx or n == 0 and fin != "eog":
                    return "intento mal formado"

    def mirar(s, i, c, cuenta, historia):
        """Lo que hay sobre un recibo válido: (puntos posibles, arbitrajes que valen, los del intento que toca,
        repasos que valen [(id, nodo, cuenta, veredicto, puntos, desmentido)])."""
        t, w = c["turno"], s.trabajo(c)
        u, tm = w.man["umbrales"], 0 if w.camp["tipo"] == "examen" else w.man["muestreo"]["t_mil"]
        inten = {(x["j"], a): (len(r["f"]), r["w"], w.puntos(len(r["f"]), r["w"])) for x in c["tareas"] for a, r in enumerate(x["r"])}

        def sirve(d):
            """Un repaso cuenta si habla de un intento de este recibo, con las mismas fichas, y dice lo que dicen sus números."""
            r, x = d["revision"], inten.get((d["j"], d["a"]))
            return x and d["turno"] == t and r["n"] == x[0] and d["veredicto"] == veredicto(r["suma_m"], r["suma_w"], r["suma_e"], r["max_d"], r["marca"], x[1], tm or 250, u)

        arb, oidos = [], set()
        for _, q, d in sorted(s.arb.get(i, []), key=lambda x: x[0]):  # de lo que diga un árbitro de un intento cuenta lo de menor id
            if (q, d["j"], d["a"]) not in oidos and sirve(d):
                oidos.add((q, d["j"], d["a"]))
                arb.append((q, d))
        P = 0 if cuenta in s.empresa else sum(x[2] for x in inten.values())
        if not P:
            return 0, arb, [], []
        az = s.az((t + 1) * s.n + 2)
        toca = list(inten)[que(az, i, [x[2] for x in inten.values()])]
        arb_q = [(q, d) for q, d in arb if (d["j"], d["a"]) == toca]
        repasos = []
        for nodo, cu in elegidos(az, i, cuenta, historia, lambda x: s.nodos(t + 1).get(x, [])):
            suyos = [(k, d) for k, q, d in s.dict.get(i, []) if q == nodo and (d["j"], d["a"]) == toca and sirve(d)]
            if suyos:  # de un mismo autor cuenta uno, el de menor identificador
                k, d = min(suyos, key=lambda x: x[0])
                repasos.append((k, nodo, cu, d["veredicto"], inten[toca][2], decide({q: 1 if desmiente(a, d) else -1 for q, a in arb_q}) > 0))
        return P, arb, arb_q, repasos

    def de_la_epoca(s, e, historia):
        """Lo que cobra cada recibo y cada repaso de la época, cuántos recibos acaban en cada estado y qué nodos quedan señalados."""
        ini, fin = (s.primer_turno(s.gen + k * 7 * s.dia) for k in (e, e + 1))
        if any(l is None and d < fin and (k + 1 == len(s.vig) or s.vig[k + 1][0] > ini) for k, (d, l) in enumerate(s.vig)):
            sys.exit("en esta época hay un trabajo que no conozco: no puedo hacer sus cuentas")
        s.empresa, H = {x.lower() for x in s.red["cuentas_empresa"]}, acumular(historia)
        por, vale, visto = {}, {}, {}
        for i in sorted(s.recibos):
            nodo, c = s.recibos[i]
            t = c["turno"]
            if s.epoca(t) != e:
                continue
            al = s.alta(nodo, t)
            vale[i] = (nodo, al["cuenta"] if al else "-", t, 0)
            m = s.fallo(nodo, c) or ((nodo, t) in por and "segundo del mismo turno")
            if m:
                s.avisos.append(f"recibo {i[:8]}: {m}")
                continue
            por[nodo, t] = i
            visto[i] = s.mirar(i, c, al["cuenta"], H)
        # Primero, lo que dice el árbitro: a quien le desmiente un repaso se le señala, y no cuenta ninguno de los suyos de la época.
        s.senalados = {x[1] for *_, l in visto.values() for x in l if x[5]}
        cuentan = {i: [x for x in l if x[1] not in s.senalados] for i, (*_, l) in visto.items()}
        # «confirmado» aquí es por votos; «avalado», por el árbitro.
        s.estados = {i: estado(P, arb, arb_q, [x[3] for x in cuentan[i]]) for i, (P, arb, arb_q, _) in visto.items()}
        suyos, si = {}, set()
        for i, (P, *_) in visto.items():
            suyos.setdefault(vale[i][0], []).append((i, P, s.estados[i]))
        for nodo, l in suyos.items():
            si |= los_que_cobran(l, nodo in s.senalados)
        for i in si:
            vale[i] = (*vale[i][:3], visto[i][0])
        rep = {k: (nodo, cu, vale[i][2], p) for i, l in cuentan.items() for k, nodo, cu, v, p, _ in l
               if p and cu not in s.empresa and (v == "bien" and vale[i][3] or v == "mal" and s.estados[i] == "anulado")}
        s.cuantos = {x: list(s.estados.values()).count(x) for x in ("anulado", "en duda", "avalado", "confirmado", "sin comprobar")}
        s.cuantos["sin cobrar"] = sum(x == "sin comprobar" and i not in si for i, x in s.estados.items())
        s.cuantos["señalados"] = len(s.senalados)
        return vale, rep

    def pagan(s, e):
        """Cuentas con vales en la época. La propuesta dice lo que cada una había recargado."""
        return sorted({q for q, c in s.vales.values() if s.epoca(c["turno"]) == e})

    def usos(s, e, cargado, gastado, abierta):
        """Lo gastado en preguntas: (total, lo de cada cuenta, parte destruida, pagos a quien contestó).

        cargado: lo recargado por cada cuenta según la propuesta. gastado: lo que ya usó en épocas pagadas.
        abierta: si la moneda ya estaba abierta al terminar la época. Si no, se destruye todo y no cobra nadie."""
        vistas, gana = set(), {}
        gasta = {q: 0 for q in s.pagan(e)}
        queda = {q: max(0, cargado.get(q, 0) - gastado.get(q, 0)) for q in gasta}
        for i in sorted(s.vales):
            q, c = s.vales[i]
            if s.epoca(c["turno"]) != e or (q, c["pregunta"]) in vistas:
                continue
            al = s.alta(c["nodo"], c["turno"]) if abierta else None
            if abierta and al is None:
                continue
            vistas.add((q, c["pregunta"]))
            x = min(c["fichas"] * 10**18 // 2000, queda[q] - gasta[q])
            gasta[q] += x
            if al:
                gana[al["cuenta"]] = gana.get(al["cuenta"], 0) + x
        total = sum(gasta.values())
        quema = total * 30 // 100 if abierta else total
        gana = {c: v for c, v in gana.items() if v}
        return total, gasta, quema, reparto(total - quema, gana) if gana and total > quema else {}

    def informe(s, e, presupuesto, u_antes, cargado=None, gastado=None, historia=None, abierta=False, ensenanza=None):
        """historia: {"ref": época de referencia, "h" si es la historia con la que nació la red, o None, "puntos": {cuenta: puntos pagados en ella}, "perdida": nadie enseña sus cuentas}.
        ensenanza: lo que se enseñó al modelo, {"carrera", "ultimo", "nota" o None, "puesto": de cuál de los nueve es la semana, de 1 a 9, o None, "mejora", "unidades": {cuenta: fichas}}, o None si no hay nada que pagar. Puede llevar "aspirantes", lo que se enseñó a
        las que superan a la IA de la red: [{"id", "carrera", "ultimo", "nota", "mejora", "supera", "unidades"}]; "historia_e", lo que da historia_de_ensenar: (época más nueva, cuántas, {cuenta: unidades}); y "ya_pagado", las
        milésimas que se habían pagado ya por superarla antes de esta época."""
        historia = historia or {"ref": None, "puntos": {}}
        ref = "-" if historia["ref"] is None else f"{'-' * historia.get('perdida', False)}{historia['ref']}"
        vale, rep = s.de_la_epoca(e, {c.lower(): p for c, p in historia["puntos"].items()})
        puntos = {}
        for x in list(vale.values()) + list(rep.values()):
            if x[3]:
                puntos[x[1]] = puntos.get(x[1], 0) + x[3]
        U = sum(puntos.values())
        D = max(U, u_antes, s.red["perfil"]["meta_fichas"], 1)
        # Dos bolsas: la de enseñar y la de lo demás. Cada una tiene su meta, y con pocas cuentas no se abre.
        aula, pocas = s.red["perfil"].get("ensenar") or {"parte": 0}, max(1, s.red["perfil"]["min_nodos_pago"])
        bolsa_e = presupuesto * aula["parte"] // 1000
        u_t = (presupuesto - bolsa_e) * U // D if len(puntos) >= pocas else 0
        u_e, x = 0, ensenanza if aula["parte"] and ensenanza else {"carrera": None, "ultimo": None, "nota": None, "puesto": None, "mejora": 0, "unidades": {}}
        fichas = {c: n for c, n in x["unidades"].items() if n}
        T, M = sum(fichas.values()), max(0, min(x["mejora"], 10_000))
        if len(fichas) >= pocas:
            u_e = bolsa_e * min(T, aula["meta"]) * (10_000 + 3 * M) // (40_000 * aula["meta"])
        # Una aspirante cobra de lo que sobra en la bolsa de enseñar, y solo hasta donde le dedican los suyos lo que ya cobraron por enseñar a la IA de la red.
        epoca_h, cuantas_h, h = x.get("historia_e") or (None, 0, {})
        ya = max(0, x.get("ya_pagado", 0) - M)  # lo que esta época mejora la IA de la red ya no le falta
        ella, u_a = cual_cobra(x.get("aspirantes") or [], h, bolsa_e, bolsa_e - u_e, aula["meta"], pocas, ya) if aula["parte"] else (None, 0)
        uso, gasta, pagado, nuevas, quema, u = 0, {}, {}, {}, 0, u_t + u_e + u_a
        if u:
            for parte, pesos in ((u_t, puntos), (u_e, fichas), (u_a, ella["respaldadas"] if ella else {})):
                for c, w in reparto(17 * parte, pesos).items() if parte else ():
                    nuevas[c] = nuevas.get(c, 0) + w
            uso, gasta, quema, pagado = s.usos(e, cargado or {}, gastado or {}, abierta)
        elif presupuesto:  # no cobra nadie, pero la época se cierra igual
            u, nuevas = 1, {s.red["contratos"]["fondo"].lower(): 17}
        cobrados = puntos if u_t else {}  # los de lo que se paga: lo de enseñar no da puntos
        cobran = sorted(c for c in {*nuevas, *pagado} if nuevas.get(c) or pagado.get(c))
        lin = [f"rv1/resumen e={e} red={s.liq} u={u} uso={uso} meta={D} ref={ref}"]
        lin += [f"r {i} {n} {c} {t} {p}" for i, (n, c, t, p) in sorted(vale.items())]
        lin += [f"d {i} {n} {c} {t} {p}" for i, (n, c, t, p) in sorted(rep.items())]
        lin += [f"c {c} {(cargado or {}).get(c, 0)} {v}" for c, v in sorted(gasta.items())]
        if aula["parte"]:
            lin += [f"n {x['carrera'] or '-'} {x['ultimo'] or '-'} {x['nota'] or '-'} {M} {T} {u_e} {x['puesto'] or '-'}"] + [f"e {c} {n}" for c, n in sorted(fichas.items())]
        if ella:
            lin += [f"a {ella['id']} {ella['carrera']} {ella['ultimo']} {ella['nota']} {ella['M']} {ella['t']} {epoca_h} {cuantas_h} {ella['respaldo']} {u_a}"] + [f"x {c} {n}" for c, n in sorted(ella["respaldadas"].items())]
        lin += [f"p {c} {cobrados.get(c, 0)} {nuevas.get(c, 0)} {pagado.get(c, 0)}" for c in cobran]
        txt = "\n".join(lin) + "\n"
        return {"u": u, "uso": uso, "quema": quema, "raiz": raiz_de(txt) if cobran else "0x" + "0" * 64, "texto": txt, "U": U, "gasta": gasta, "u_t": u_t, "u_e": u_e, "T": T, "u_a": u_a, "ella": ella}


def contar(n):
    """Los recibos de una época según lo que se supo de ellos, en una frase."""
    return f"anulados {n['anulado']}, en duda {n['en duda']}, confirmados {n['avalado'] + n['confirmado']} ({n['avalado']} por el árbitro), " \
           f"sin comprobar {n['sin comprobar']} ({n['sin cobrar']} se quedan sin cobrar); nodos señalados por el árbitro: {n['señalados']}"


def lineas(texto):
    """Las de un resumen, enteras. De los antiguos puede quedar solo la cola (ver huella), cortada en un múltiplo de 64 letras: detrás de su primera línea viene un trozo de una de trabajo. Uno que acabe siendo «e 0x…», «c 0x…» o «a 0x…» pasaría por
    una línea de esas, y se le apuntaría a alguien lo que no hizo."""
    l = texto.splitlines()
    if texto.startswith("rv1/cola ") and not re.fullmatch(r"[rd] [0-9a-f]{64}( \S+){4}", "".join(l[1:2])):
        del l[1:2]
    return l


def columna(texto, letra, n):
    """De las líneas «c», «e», «x» o «p» de un resumen, el número de esa columna para cada cuenta."""
    return {x[1]: int(x[n]) for x in map(str.split, lineas(texto)) if x[0] == letra}


def resumen_pagado(cad, base, e):
    """Resumen de una época ya pagada, o al menos su cola, según un puesto. None si no se pagó o si no lo tiene nadie. Solo sirve
    si da la raíz que está en la cadena."""
    r = cad.raiz(e)
    if not r:
        return None
    try:
        t = bajar(f"{base}/v1/epocas/{e}/resumen").decode()
    except urllib.error.HTTPError as x:
        if x.code != 404:
            raise
        print(f"aviso: el puesto no tiene las cuentas de la época {e}")
        return None
    if raiz_de(t) != r:
        sys.exit(f"NO COINCIDE: lo que enseña el puesto de la época {e} no es lo que se pagó")
    return t


def creado(cad, e):
    """Unidades que se crearon al pagar una época: lo creado hasta que se pagó la siguiente, menos lo creado hasta que se pagó esta."""
    luego = cad.leer("moneda", "acunado()")  # lo primero: si se paga otra mientras tanto, se nota en la línea siguiente
    for x in range(e + 1, cad.leer("moneda", "proximaEpoca()")):
        if cad.raiz(x):
            luego = cad.leer("moneda", "acunadoAntes(uint32)", x)
            break
    return (luego - cad.leer("moneda", "acunadoAntes(uint32)", e)) // 20


def historia_para(cad, base, e):
    """Quién puede repasar en la época e: los puntos de la última que pagó a alguien, de número e - 7 o menor. En las que se
    cerraron con un informe mínimo solo sale el Fondo, sin puntos."""
    for k in range(e - 7, -1, -1):
        t = resumen_pagado(cad, base, k)
        if not t and cad.raiz(k):
            return {"ref": k, "puntos": {}, "perdida": True}
        p = columna(t or "", "p", 2)
        if any(p.values()):
            return {"ref": k, "puntos": p}
    return {"ref": None, "puntos": {}}


def historia_inicial(b):
    """La historia con la que nació la red (red.json, «historia»): vale hasta que haya una época pagada de la que sacarla."""
    try:
        p = json.loads(b)["puntos"]
        bien = json.dumps({"v": 1, "puntos": {c: p[c] for c in sorted(p)}}, separators=(",", ":")).encode() == b
    except (ValueError, KeyError, TypeError):
        bien = False
    if not bien or not 1 <= len(p) <= 10_000 or not all(re.fullmatch(r"0x[0-9a-f]{40}", c) and type(n) is int and 1 <= n <= 1 << 48 for c, n in p.items()):
        sys.exit("no entiendo la historia con la que nació la red")
    return {"ref": "h", "puntos": p}


def lo_de_ensenar(cad, base, k):
    """De las cuentas con las que se pagó una época: lo que enseñó cada cuenta a la IA de la red, si se creó algo por eso y la semana tuvo nota; lo que puso cada una por la aspirante que cobró; de qué puesto es, o «-» si de ninguno;
    las milésimas que mejoró la primera y las que se pagaron por la segunda. Todo a cero si no se pagó."""
    t = resumen_pagado(cad, base, k)
    if not t and cad.raiz(k):
        sys.exit(f"no puedo comprobar lo que cobra la aspirante: ese puesto no tiene las cuentas de la época {k}")
    l = {x[0]: x for x in map(str.split, lineas(t or "")) if x[0] in "na"}
    n, a = l.get("n", ["n", "-", "-", "-", 0, 0, 0, "-"]), l.get("a", [0] * 11)
    if int(n[6]) and n[3] == "-":  # sin nota se paga la cuarta parte, pero nadie ha mirado si se enseñó algo: esa semana no da historia a nadie, tampoco a quien enseñó a una aspirante
        return {}, {}, n[7], int(n[4]), int(a[5])
    return columna(t or "", "e", 2) if int(n[6]) else {}, columna(t or "", "x", 2), n[7], int(n[4]), int(a[5])


def historia_de_ensenar(cad, base, e):
    """Cuánto enseñaba ya cada cuenta: la media, sin decimales, de la última época de cada puesto, de las pagadas con nota, de la e - 7 a la e - 59, en las que alguien cobró por enseñar. Las que no son de ninguno («-») no cuentan: o no las abrió
    ninguno de los nueve, o después las tomó otra mesa con los votos de casi nadie. Da la más nueva de las que cuentan, cuántas son y {cuenta: fichas}.
    De cada época cuenta lo mayor, y no la suma, de lo que hizo por la IA de la red y de lo que puso por la aspirante que cobró: lo segundo lo escribe quien lleva la carrera, y sumándolo crecería sin fin.
    La época normal es la del medio por lo que se enseñó entre todos: de tres, la segunda; y si son pares, la menor de las dos del medio: de cuatro, también la segunda. Ninguna cuenta más de vez y media esa: si pasa, lo que hizo cada cuenta
    por la IA de la red se baja en proporción, sin decimales. Quien pueda inventarse las semanas que abre tiene así una de nueve, las abra todas o no."""
    de = {}  # puesto -> (época, lo de la red, lo de la aspirante, entre todos)
    for k in range(e - 7, max(-1, e - 60), -1):
        if len(de) == 9:
            break
        por_la_red, por_ella, puesto, _, _ = lo_de_ensenar(cad, base, k)
        if puesto != "-" and puesto not in de and (por_la_red or por_ella):
            de[puesto] = k, por_la_red, por_ella, sum(max(por_la_red.get(c, 0), por_ella.get(c, 0)) for c in {*por_la_red, *por_ella})
    if not de:
        return None, 0, {}
    cuantas, orden, total = len(de), sorted(todo for *_, todo in de.values()), {}
    normal = orden[(cuantas - 1) // 2]
    for _, por_la_red, por_ella, todo in de.values():
        for c in {*por_la_red, *por_ella}:
            n = por_la_red.get(c, 0)
            total[c] = total.get(c, 0) + max(n * 3 * normal // (2 * todo) if 2 * todo > 3 * normal else n, por_ella.get(c, 0))
    return max(k for k, *_ in de.values()), cuantas, {c: m for c, t in total.items() if (m := t // cuantas)}


def ya_pagado(cad, base, e, manda):
    """Las milésimas que se han pagado ya por superar a la IA de la red, menos las que ella ha mejorado después. Cuentan las épocas de antes en las que la IA de la red ya era la de ahora, y como mucho 40.
    Sin restarlas, los mismos cobrarían cada semana por lo mismo con solo presentarlo con otro nombre."""
    desde, ya = e, 0
    while desde > max(0, e - 40) and manda(desde - 1) == manda(e):
        desde -= 1
    for k in range(desde, e):
        *_, mejora, pagadas = lo_de_ensenar(cad, base, k)
        ya = max(0, ya - mejora) + pagadas
    return ya


def bajar_objetos(base, e):
    """Objetos finales de una época con sus acuses."""
    r = []
    for i in pedir(f"{base}/v1/finales?epoca={e}")["ids"]:
        f = pedir(f"{base}/v1/finales/{i}")
        r.append((f["t"], pedir(f"{base}/v1/objetos/{i}"), f["acuses"]))
    return r


def gastado_antes(cad, base, e):
    """Lo que gastó cada cuenta en las épocas pagadas anteriores, según sus resúmenes."""
    suma = {}
    for k in range(e):
        for c, v in columna(resumen_pagado(cad, base, k) or "", "c", 3).items():
            suma[c] = suma.get(c, 0) + v
    return suma


def conocidas(puertas):
    """Las aspirantes que enseñan las puertas. Cualquiera podría callarse alguna: por eso se pregunta a todas."""
    r = set()
    for p in puertas:
        try:
            r |= {x["id"] for x in pedir(f"{p}/v1/aspirantes")["aspirantes"] if re.fullmatch(r"[0-9a-f]{64}", x["id"])}
        except (OSError, ValueError, KeyError, TypeError):
            pass  # apagada, o de una versión anterior
    return r


def las_aspirantes(red, cad, base, puerta_da, hay, texto, e, manda, de_un_puesto):
    """Las aspirantes entre las que sale quién cobra esa época, con lo que enseñó cada cuenta a cada una, o [] si no cobra ninguna. Cuál es no se cree: lo decide `cual_cobra` con las notas aprobadas a tiempo de
    todas las que se conocen (`hay()`). `manda`: la IA de la red en una época. `de_un_puesto`: vuelve a contar una carrera, hasta el apunte de su nota."""
    from premios import semana
    linea, notas = next((x.split() for x in lineas(texto) if x[:2] == "a "), None), {}
    no_se = lambda i: print(f"OJO: de la aspirante {i[:12]}… nadie enseña su nota o sus registros: no puedo saber si le tocaba a ella")
    for i in sorted({*hay(), *(linea[1:2] if linea else ())} - {manda(e)}):
        try:
            if (n := semana.nota_de(red, cad, puerta_da, e, i)) and n.get("supera"):
                notas[i] = n
        except OSError:  # está aprobada, y nadie enseña el fichero: no se sabe, que no es lo mismo que no valer
            no_se(i)
    if not linea:
        for i in notas:
            print(f"OJO: la aspirante {i[:12]}… tenía una nota aprobada a tiempo, y esa época se cerró sin pagar por ella: o no llegaba a cobrar, o a los puestos les faltaban sus registros")
        return []
    r = []
    for i, n in notas.items():
        suya = i == linea[1]
        try:
            y = de_un_puesto(linea[2], linea[3], linea[4], i) if suya else de_un_puesto(n["carrera"], None, n["sha256"], i)
            r.append(y | {"id": i, "supera": n["supera"]})
        except (OSError, semana.NoVale) as x:
            if suya:
                raise
            no_se(i) if isinstance(x, OSError) else print(f"aviso: la carrera de la aspirante {i[:12]}… no se podría pagar, y no cuenta: {x}")
    return r


def lo_ensenado(red, cad, semana_de, base, puerta_da, texto, e, sentado, manda, hay, azar):
    """Lo que se enseñó al modelo en una época, contado otra vez desde los registros que enseña el puesto. De las cuentas publicadas solo se toma qué carrera se paga y hasta qué apunte; todo lo demás se
    comprueba o se vuelve a contar. None si no hay carrera que pagar. `semana_de`: los trabajos que se hacían en una época. `manda` y `hay`: ver las_aspirantes."""
    if not (red["perfil"].get("ensenar") or {}).get("parte"):
        return None
    from pathlib import Path
    sys.path.append(str(Path(__file__).resolve().parents[1] / "mejora"))
    from premios import semana
    linea = next((x.split() for x in texto.splitlines() if x[:2] == "n "), None)
    if not linea:
        sys.exit("NO COINCIDE: las cuentas no dicen nada de lo que se enseñó")

    def pagada(w):
        """La carrera que se pagó en una semana ya cerrada."""
        t = resumen_pagado(cad, base, w) if cad.leer("moneda", "proximaEpoca()") > w else None
        x = next((x.split() for x in (t or "").splitlines() if x[:2] == "n "), [""] * 2)[1]
        return None if x in ("", "-") else x

    parches = lambda w: semana.parten([x.man for x in semana_de(w)])

    def contar_carrera(carrera, ultimo, nota, ia):
        return semana.de_un_puesto(red, cad, base, puerta_da, e, carrera, ultimo, None if nota == "-" else nota, parches, pagada, sentado, ia, manda, azar)
    ellas = las_aspirantes(red, cad, base, puerta_da, hay, texto, e, manda, contar_carrera)
    mas = {"aspirantes": ellas, "historia_e": historia_de_ensenar(cad, base, e), "ya_pagado": ya_pagado(cad, base, e, manda)} if ellas else {}
    if linea[1] == "-":
        nota = semana.nota_de(red, cad, puerta_da, e)
        print("esa época se cerró sin ninguna carrera que pagar" + (f". OJO: tiene una nota aprobada, de la carrera {nota['carrera'][:12]}…: faltarían sus registros" if nota else ""))
        r = {"carrera": None, "ultimo": None, "nota": None, "puesto": None, "mejora": 0, "unidades": {}} | mas if mas else None
    else:
        r, nota = contar_carrera(*linea[1:4], manda(e)) | mas, linea[3] != "-"
    if not nota:
        try:
            hay = semana.por_turno(red, cad, base, puerta_da, e, parches, pagada, sentado, manda(e), azar)
        except OSError as x:  # las cuentas ya están comprobadas: esto es aparte
            print(f"aviso: no consigo saber qué carreras enseña ese puesto, y no puedo decir si la que se pagó era la que tocaba: {x}")
        else:
            decir_cual_tocaba(semana, hay, linea[1], lambda x: (r if x["carrera"] == linea[1] else contar_carrera(x["carrera"], x["ultimo"], "-", manda(e)))["unidades"])
    return r


def decir_cual_tocaba(semana, hay, pagada, contar):
    """De una semana sin nota, dice si la carrera pagada es la que tocaba: de las que enseña hoy el puesto (`hay`, por su orden), la primera con trabajo comprobado. No hace malas las cuentas: puede haber llegado tarde. `pagada`: «-», ninguna."""
    vale, faltan = semana.la_que_vale(hay, contar)
    for x in faltan:
        if x["carrera"] != pagada:
            print(f"OJO: de la carrera {x['carrera'][:12]}…, que abrió el puesto {x['puesto']} y va antes esa semana, falta algo: no puedo saber si tocaba pagar esa")
    if vale and vale["carrera"] != pagada:
        print(f"OJO: esa época no tiene nota, y de las carreras que enseña hoy ese puesto la que va antes es la {vale['carrera'][:12]}…, que abrió el puesto {vale['puesto']}. "
              + ("Se cerró sin pagar ninguna" if pagada == "-" else f"Se pagó la {pagada[:12]}…") + ": o esa llegó tarde o la dejaron fuera")
    elif vale and len(hay) > 1:
        print(f"esa época no tiene nota, y se podían pagar {len(hay)} carreras: se pagó la que va antes, la del puesto {vale['puesto']}")


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--red", required=True)
    p.add_argument("--puesto", required=True)
    p.add_argument("--epoca", type=int, required=True)
    p.add_argument("--guardar")
    p.add_argument("--puerta", default="", help="de dónde bajar el modelo, los ejercicios y las notas; si no se dice, del servidor de ese puesto y de las de red.json")
    a = p.parse_args()
    with open(a.red, encoding="utf-8") as f:
        red = json.load(f)
    base = a.puesto.rstrip("/")
    puertas = [x.rstrip("/") for x in ([a.puerta] if a.puerta else [base.rsplit("/", 1)[0], *red["puertas"]])]  # primero, la del servidor de ese puesto: las de red.json pueden haberse apagado

    def fijado(h, donde=""):
        """Un fichero por su sha256: de la puerta o, si no lo tiene, de donde se publicó."""
        b = mal = None
        for u in [*(f"{p}/v1/ficheros/{h.lower()}" for p in puertas), *([donde] if donde else [])]:
            try:
                b = bajar(u)
                break
            except OSError as e:  # apagada, o no lo tiene
                mal = e
        if b is None:
            raise mal
        if hashlib.sha256(b).hexdigest() != h.lower():
            sys.exit("un fichero no coincide con su resumen")
        return b
    cad = Cadena(red)
    vig = vigencias(cad, red, fijado)
    w = vig[0][1][0]
    cu = Cuentas(red, w.man, w.camp, w.banco, Azar(red["azar"], None), bajar_objetos(base, a.epoca), cad.cambios(), vig[1:])
    texto = resumen_pagado(cad, base, a.epoca) or bajar(f"{base}/v1/epocas/{a.epoca}/resumen").decode()
    if not cu.recibos and "\nr " in texto:
        sys.exit(f"los puestos ya han borrado los trabajos de la época {a.epoca}: solo conservan el resumen")
    # Presupuesto y meta dependen de cuándo se propuso: se leen de la primera línea y se comprueban aparte.
    cab = dict(x.split("=") for x in texto.split("\n")[0].split()[1:])
    if cad.leer("moneda", "proximaEpoca()") > a.epoca:  # ya pagada: se rehace con lo creado hasta entonces
        pres = (10**27 - cad.leer("moneda", "acunadoAntes(uint32)", a.epoca)) * (52 + 9 * min(a.epoca, 52)) // 3_120_000
    else:
        pres = cad.leer("moneda", "presupuesto(uint256)", a.epoca)
    # Lo recargado también cambia: vale el número de la propuesta si la cadena no dice que es imposible.
    cargado, gastado = columna(texto, "c", 2), {}
    if cargado:
        gastado = gastado_antes(cad, base, a.epoca)
        for c, v in cargado.items():
            if v > cad.leer("moneda", "cargado(address)", c):
                sys.exit(f"NO COINCIDE: {c} no ha recargado {v}")
    anterior = resumen_pagado(cad, base, a.epoca - 1) if a.epoca else ""
    antes = sum(columna(anterior or "", "p", 2).values())
    abierta = cad.leer("moneda", "abiertaEn(uint256)", red["contratos"]["genesis"] + (a.epoca + 1) * 7 * red["perfil"]["dia"]) == 1
    historia = historia_para(cad, base, a.epoca)
    if historia["ref"] is None and red.get("historia"):
        historia = historia_inicial(fijado(red["historia"]))
    if cab.get("ref") == f"-{historia['ref']}":  # se cerró sin ellas, aunque después hayan aparecido
        print(f"aviso: esta época se cerró sin las cuentas de la {historia['ref']}: solo cuenta lo que dijeron los árbitros")
        historia = {"ref": historia["ref"], "puntos": {}, "perdida": True}

    def semana_de(e):
        ini, fin = (cu.primer_turno(cu.gen + x * 7 * cu.dia) for x in (e, e + 1))
        return [w for i, (d, l) in enumerate(cu.vig) if d < fin and (i + 1 == len(cu.vig) or cu.vig[i + 1][0] > ini) for w in l or ()]

    def manda(e):
        """La IA de la red en una época, por su nombre: la del trabajo que mandaba en su primer turno."""
        t = cu.primer_turno(cu.gen + e * 7 * cu.dia)
        l = [l for d, l in cu.vig if d <= t][-1] if e >= 0 else cu.vig[0][1]
        return l[0].aspirante if l else sys.exit("no entiendo en qué trabajaba la red en esa época")
    try:
        ensenanza = lo_ensenado(red, cad, semana_de, base, fijado, texto, a.epoca, cu.silla, manda, lambda: conocidas(puertas), cu.az)
    except OSError as e:  # que falte un fichero o una nota es que no se sabe, no que las cuentas estén mal
        sys.exit(f"NO PUEDO COMPROBARLO: falta algo de lo que se enseñó esa época, y no lo da nadie: {e}")
    r = cu.informe(a.epoca, pres, antes, cargado, gastado, historia, abierta, ensenanza)
    if anterior is None and cad.raiz(a.epoca - 1) and cad.raiz(a.epoca):  # nadie tiene las cuentas de la anterior: sus puntos, si mandaban, salen de lo que se creó en esta
        u_t = creado(cad, a.epoca) - r["u_e"] - r["u_a"]
        if 0 < u_t < r["u_t"]:
            antes = (pres - pres * (red["perfil"].get("ensenar") or {"parte": 0})["parte"] // 1000) * r["U"] // u_t
            r = cu.informe(a.epoca, pres, antes, cargado, gastado, historia, abierta, ensenanza)
            print(f"aviso: por lo que se creó, se contó con que en la época {a.epoca - 1} hubo {antes} puntos. Si era el número que tocaba ya no lo puede comprobar nadie")
    if r["quema"] != cad.leer("caja", "quemaDe(uint32,uint256)", a.epoca, r["uso"]):
        sys.exit("NO COINCIDE: la Caja no destruiría lo mismo de lo gastado")
    for x in cu.avisos:
        print("aviso:", x)
    if r["gasta"]:
        print("gastado en preguntas", r["uso"], "por", len(r["gasta"]), "cuentas; se destruye", r["quema"])
    print("recibos:", contar(cu.cuantos))
    print("puntos", r and r["U"], "u propio", r and r["u"], "u del puesto", cab.get("u"))
    if ensenanza and ensenanza["carrera"]:
        print(f"enseñado en la carrera {ensenanza['carrera'][:12]}…: {r['T']} fichas de {len(ensenanza['unidades'])} cuentas; mejora {ensenanza['mejora']} milésimas; u {r['u_e']}")
    if ella := r["ella"]:
        print(f"enseñado a la aspirante {ella['id'][:12]}…: {ella['t']} fichas de {len(ella['unidades'])} cuentas, y cobran {len(ella['respaldadas'])}, las que ya enseñaban, por {ella['respaldo']}; supera {ella['supera']} milésimas y se le cuentan {ella['M']}; u {r['u_a']}")
    con = [sorted({w.man["modelo"]["nombre"] for w in l}) for _, l in cu.vig if any(cu.trabajos(c["turno"]) is l for _, c in cu.recibos.values())]
    print("hecho con", " y después con ".join(" y ".join(x) for x in con) or "ningún modelo")
    if a.guardar and r:
        open(a.guardar, "w").write(r["texto"])
    if cad.raiz(a.epoca) not in (None, r["raiz"]):
        sys.exit("NO COINCIDE con la raíz que está en la cadena")
    sys.exit(0 if r and (raiz_de(r["texto"]) == raiz_de(texto) if texto.startswith("rv1/cola ") else r["texto"] == texto) else "NO COINCIDE con el puesto")


if __name__ == "__main__":
    main()
