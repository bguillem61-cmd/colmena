#!/usr/bin/env python3
"""Segundo calculador, escrito aparte y solo con la biblioteca de Python.

Descarga de un puesto todos los objetos de una época, comprueba cada firma y rehace las cuentas
siguiendo spec/PROTOCOLO.md. Si su resultado no coincide con el del programa principal, uno de los dos
está mal. No comparte código con él. De las épocas ya pagadas, el puesto tiene que enseñar justo el resumen que se
firmó en la cadena: de ahí sale también quién podía repasar.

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


def balance(arbitrajes):
    """Árbitros que dicen «bien» menos los que dicen «mal». El que dice las dos cosas de un recibo dice «mal»."""
    v = {}
    for q, d in arbitrajes:
        if d["veredicto"] == "mal":
            v[q] = -1
        elif d["veredicto"] == "bien":
            v.setdefault(q, 1)
    return sum(v.values())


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
    # Un «mal» o un «duda» lo deja en duda, lo diga un voluntario o un árbitro.
    return "en duda" if dicen or any(d["veredicto"] != "bien" for _, d in arb) else "sin comprobar"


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


def reparto(total, pesos):
    """Parte entera para cada uno y lo que sobra de uno en uno, por orden de dirección."""
    s = sum(pesos.values())
    r = {c: total * p // s for c, p in pesos.items()}
    for c in sorted(r)[:total - sum(r.values())]:
        r[c] += 1
    return r


assert keccak(b"").hex() == "c5d2460186f7233c927e7db2dcc703c0e500b653ca82273b7bfad8045d85a470"
assert keccak(b"abc").hex() == "4e03657aea45a94fc7d47ba826c8d667c0d1e6e33a64a036ec44f58fa12d6c45"


# ---------- cadena, solo lectura ----------
class Cadena:
    def __init__(s, red):
        s.urls, s.c, s.sellos = red["rpc"], red["contratos"], None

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

    def sello(s, e):
        """sha256 del resumen con el que se pagó una época, o None. El contrato no lo guarda: queda en sus avisos «Publicado»."""
        if s.sellos is None:
            pub, fin = ("0x" + keccak(x).hex() for x in (b"Publicado(bytes32,uint32,(uint32,uint256,uint256,bytes32,bytes32,bool),uint40)", b"Finalizado(bytes32,uint32)"))
            l = s.pedir("eth_getLogs", {"address": s.c["liquidador"], "fromBlock": "0x0", "toBlock": "latest", "topics": [[pub, fin]]})
            datos = {x["topics"][1]: x["data"][2 + 4 * 64:2 + 5 * 64] for x in l if x["topics"][0] == pub}
            # Tras un veto hay varios informes publicados de la misma época, y solo uno se paga.
            s.sellos = {int(x["topics"][2], 16): datos.get(x["topics"][1]) for x in l if x["topics"][0] == fin}
        return s.sellos.get(e)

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


# ---------- cuentas ----------
class Cuentas:
    def __init__(s, red, man, camp, banco, azar, objetos, cambios=None):
        """objetos: lista de (tipo, sobre, acuses). Solo cuentan los que tienen 6 acuses de puestos distintos.
        cambios: quién ha ocupado cada puesto, como Cadena.cambios(). Sin ellos, los nueve de red.json para siempre."""
        s.red, s.man, s.camp, s.banco, s.az = red, man, camp, banco, azar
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
                    if n is not None and max(1, antes) <= ms <= limite:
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
            por.setdefault(i, []).append((float("-inf") if k < 9 else t, q.lower()))
        for i, l in por.items():
            for k, (t, q) in enumerate(l):
                s.sillas.setdefault(q, []).append((i, t, l[k + 1][0] if k + 1 < len(l) else float("inf")))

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
        if q in s.arbitros:  # ya tiene su voz como árbitro
            raise ValueError("un árbitro no repasa como voluntario")
        s.dict.setdefault(c["recibo"], []).append((i, q, s.medido(c)))

    def _vale(s, i, q, c):
        enteros(c["turno"], c["fichas"])
        if c["cuenta"] != q or not 1 <= c["fichas"] <= 1024 or c["turno"] < 1:
            raise ValueError("vale no válido")
        s.vales[i] = (q, c)

    def _arbitraje(s, i, q, c):
        if q in s.arbitros:
            s.arb.setdefault(c["recibo"], []).append((i, q, s.medido(c)))

    def medido(s, c):
        """Un repaso con sus números revisados y las probabilidades ya en bytes: una por ficha."""
        r = c["revision"]
        medidas = r["suma_m"], r["suma_w"], r["suma_e"], r["max_d"]
        enteros(c["turno"], c["j"], c["a"], r["n"], *medidas)
        r["lp"] = b64(r["lp"])
        if len(r["lp"]) != r["n"] or not all(0 <= x <= 1 << 40 for x in medidas) or r["suma_e"] > r["suma_w"] + 1 or type(r["marca"]) is not str or not c["veredicto"]:
            raise ValueError("repaso con números imposibles")
        return c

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
        t, al, mx = c["turno"], s.alta(nodo, c["turno"]), s.camp["max_fichas"]
        if not al or al["huecos"] == 0:
            return "sin alta"
        if c["manifiesto"] != s.red["manifiesto"].lower() or c["campana"] != s.red["campana"].lower():
            return "otra campaña o modelo"
        if not c["tareas"]:
            return "vacío"
        az = s.az(t * s.n)
        for i, x in enumerate(c["tareas"]):
            if x["j"] != i or i >= al["huecos"]:
                return "huecos salteados o de más"
            sem = res(b"rv1/tarea", dir_(s.liq), u64(t), az, dir_(nodo), u16(i))
            if s.banco[int.from_bytes(sem[:8], "big") % len(s.banco)] != x["e"]:
                return "ejercicio que no tocaba"
            if len(x["r"]) != s.camp["intentos"]:
                return "faltan intentos"
            for r in x["r"]:
                n, fin = len(r["f"]), r["x"]
                if n > mx or min(r["f"], default=0) < 0 or not 0 <= r["w"] <= 125 * (n + 1) or fin not in ("eog", "largo", "bucle") or \
                        fin == "largo" and n != mx or n == 0 and fin != "eog":
                    return "intento mal formado"

    def mirar(s, i, c, cuenta, historia):
        """Lo que hay sobre un recibo válido: (puntos posibles, arbitrajes que valen, los del intento que toca,
        repasos que valen [(id, nodo, cuenta, veredicto, puntos, desmentido)])."""
        t, u = c["turno"], s.man["umbrales"]
        tm = 0 if s.camp["tipo"] == "examen" else s.man["muestreo"]["t_mil"]
        inten = {(x["j"], a): (len(r["f"]), r["w"], puntos(len(r["f"]), r["w"])) for x in c["tareas"] for a, r in enumerate(x["r"])}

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
                repasos.append((k, nodo, cu, d["veredicto"], inten[toca][2], 2 * sum(desmiente(a, d) for _, a in arb_q) > len(arb_q)))
        return P, arb, arb_q, repasos

    def de_la_epoca(s, e, historia):
        """Lo que cobra cada recibo y cada repaso de la época, cuántos recibos acaban en cada estado y qué nodos quedan señalados."""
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

    def usos(s, e, cargado, gastado):
        """Lo gastado en preguntas: (total, lo de cada cuenta, parte destruida, pagos a quien contestó).

        cargado: lo recargado por cada cuenta según la propuesta. gastado: lo que ya usó en épocas pagadas."""
        ensayo, vistas, gana = s.red["contratos"].get("fin", 0) != 0, set(), {}
        gasta = {q: 0 for q in s.pagan(e)}
        queda = {q: max(0, cargado.get(q, 0) - gastado.get(q, 0)) for q in gasta}
        for i in sorted(s.vales):
            q, c = s.vales[i]
            if s.epoca(c["turno"]) != e or (q, c["pregunta"]) in vistas:
                continue
            al = None if ensayo else s.alta(c["nodo"], c["turno"])
            if not ensayo and al is None:
                continue
            vistas.add((q, c["pregunta"]))
            x = min(c["fichas"] * 10**18 // 2000, queda[q] - gasta[q])
            gasta[q] += x
            if al:
                gana[al["cuenta"]] = gana.get(al["cuenta"], 0) + x
        total = sum(gasta.values())
        quema = total if ensayo else total * 30 // 100
        gana = {c: v for c, v in gana.items() if v}
        return total, gasta, quema, reparto(total - quema, gana) if gana and total > quema else {}

    def informe(s, e, presupuesto, u_antes, cargado=None, gastado=None, historia=None):
        """historia: {"ref": época de referencia o None, "puntos": {cuenta: puntos pagados en ella}}."""
        historia = historia or {"ref": None, "puntos": {}}
        vale, rep = s.de_la_epoca(e, {c.lower(): p for c, p in historia["puntos"].items()})
        puntos = {}
        for x in list(vale.values()) + list(rep.values()):
            if x[3]:
                puntos[x[1]] = puntos.get(x[1], 0) + x[3]
        U = sum(puntos.values())
        D = max(U, u_antes, s.red["perfil"]["meta_fichas"], 1)
        u = presupuesto * U // D
        if len(puntos) < max(1, s.red["perfil"]["min_nodos_pago"]):
            u = 0
        uso, gasta, pagado, nuevas = 0, {}, {}, {}
        if u:
            nuevas = reparto(17 * u, puntos)
            uso, gasta, _, pagado = s.usos(e, cargado or {}, gastado or {})
        cobran = sorted(c for c in {*nuevas, *pagado} if nuevas.get(c) or pagado.get(c))
        lin = [f"rv1/resumen e={e} red={s.liq} u={u} uso={uso} meta={D} ref={'-' if historia['ref'] is None else historia['ref']}"]
        lin += [f"r {i} {n} {c} {t} {p}" for i, (n, c, t, p) in sorted(vale.items())]
        lin += [f"d {i} {n} {c} {t} {p}" for i, (n, c, t, p) in sorted(rep.items())]
        lin += [f"c {c} {(cargado or {}).get(c, 0)} {v}" for c, v in sorted(gasta.items())]
        lin += [f"p {c} {puntos.get(c, 0)} {nuevas.get(c, 0)} {pagado.get(c, 0)}" for c in cobran]
        txt = "\n".join(lin) + "\n"
        datos = hashlib.sha256(txt.encode()).digest()
        # Una hoja más, el sello, ata la raíz al texto entero. No paga nada y su dirección no es de nadie.
        sello = "0x" + hashlib.sha256(b"rv1/sello" + datos).digest()[12:].hex()
        return {"u": u, "uso": uso, "raiz": raiz([hoja(e, c, nuevas.get(c, 0), pagado.get(c, 0)) for c in cobran] + [hoja(e, sello, 0, 0)]) if cobran else "0x" + "0" * 64,
                "datos": datos.hex(), "texto": txt, "U": U, "gasta": gasta}


def contar(n):
    """Los recibos de una época según lo que se supo de ellos, en una frase."""
    return f"anulados {n['anulado']}, en duda {n['en duda']}, confirmados {n['avalado'] + n['confirmado']} ({n['avalado']} por el árbitro), " \
           f"sin comprobar {n['sin comprobar']} ({n['sin cobrar']} se quedan sin cobrar); nodos señalados por el árbitro: {n['señalados']}"


def declarado(texto):
    """Lo recargado por cada cuenta que paga, según las líneas «c» de unas cuentas publicadas."""
    return {x[1]: int(x[2]) for x in (y.split() for y in texto.splitlines()) if x[0] == "c"}


def resumen_pagado(cad, base, e):
    """Resumen de una época ya pagada, según un puesto. Solo sirve si es el mismo que se firmó en la cadena."""
    b, sello = bajar(f"{base}/v1/epocas/{e}/resumen"), cad.sello(e)
    if not sello:
        sys.exit(f"ningún acceso a la cadena enseña con qué cuentas se pagó la época {e}")
    if hashlib.sha256(b).hexdigest() != sello:
        sys.exit(f"NO COINCIDE: lo que enseña el puesto de la época {e} no es lo que se pagó")
    return b.decode()


def historia_para(cad, base, e):
    """Quién puede repasar en la época e: los puntos de la última pagada con número e - 7 o menor."""
    for k in range(e - 7, -1, -1):
        if cad.leer("caja", "epocas(uint32)", k):
            return {"ref": k, "puntos": {x[1]: int(x[2]) for x in (y.split() for y in resumen_pagado(cad, base, k).splitlines()) if x[0] == "p"}}
    return {"ref": None, "puntos": {}}


def bajar_objetos(base, e, tipos=None):
    """Objetos finales de una época con sus acuses. Con tipos, solo esos."""
    r = []
    for i in pedir(f"{base}/v1/finales?epoca={e}")["ids"]:
        f = pedir(f"{base}/v1/finales/{i}")
        if not tipos or f["t"] in tipos:
            r.append((f["t"], pedir(f"{base}/v1/objetos/{i}"), f["acuses"]))
    return r


def gastado_antes(cad, base, e, hacer):
    """Lo que gastó cada cuenta en las épocas pagadas anteriores, rehecho con sus vales."""
    suma = {}
    for k in range(e):
        if not cad.leer("caja", "epocas(uint32)", k):
            continue  # pasó sin informe: no se cobró nada
        dice = declarado(resumen_pagado(cad, base, k))
        if not dice:
            continue
        for c, v in hacer(bajar_objetos(base, k, ("nodo", "vale"))).usos(k, dice, suma)[1].items():
            suma[c] = suma.get(c, 0) + v
    return suma


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--red", required=True)
    p.add_argument("--puesto", required=True)
    p.add_argument("--epoca", type=int, required=True)
    p.add_argument("--guardar")
    p.add_argument("--antes", default="0", help="puntos de la época anterior, si los hubo")
    p.add_argument("--puerta", default="", help="de dónde bajar el modelo y los ejercicios, si no es la primera de red.json")
    a = p.parse_args()
    with open(a.red, encoding="utf-8") as f:
        red = json.load(f)
    base = a.puesto.rstrip("/")
    puerta = (a.puerta or red["puertas"][0]).rstrip("/")

    def fijado(h):
        b = bajar(f"{puerta}/v1/ficheros/{h}")
        if hashlib.sha256(b).hexdigest() != h:
            sys.exit("un fichero no coincide con su resumen")
        return b
    man, camp = json.loads(fijado(red["manifiesto"])), json.loads(fijado(red["campana"]))
    banco = [json.loads(x)["id"] for x in fijado(camp["banco"]).splitlines() if x.strip()]
    azar = Azar(red["azar"], None)
    cad = Cadena(red)
    cambios = cad.cambios()
    hacer = lambda objs: Cuentas(red, man, camp, banco, azar, objs, cambios)
    cu = hacer(bajar_objetos(base, a.epoca))
    if cad.leer("caja", "epocas(uint32)", a.epoca):
        texto = resumen_pagado(cad, base, a.epoca)
    else:
        texto = bajar(f"{base}/v1/epocas/{a.epoca}/resumen").decode()
    # Presupuesto y meta dependen de cuándo se propuso: se leen de la primera línea y se comprueban aparte.
    cab = dict(x.split("=") for x in texto.split("\n")[0].split()[1:])
    if cad.leer("moneda", "proximaEpoca()") > a.epoca:  # ya pagada: se rehace con lo creado hasta entonces
        pres = (10**27 - cad.leer("moneda", "acunadoAntes(uint32)", a.epoca)) * (52 + 9 * min(a.epoca, 52)) // 3_120_000
    else:
        pres = cad.leer("moneda", "presupuesto(uint256)", a.epoca)
    # Lo recargado también cambia: vale el número de la propuesta si la cadena no dice que es imposible.
    cargado, gastado = declarado(texto), {}
    if cu.pagan(a.epoca):
        gastado = gastado_antes(cad, base, a.epoca, hacer)
        if sorted(cargado) != cu.pagan(a.epoca) and cab.get("u") != "0":
            sys.exit("NO COINCIDE: las cuentas publicadas no nombran a todas las que pagan")
        for c, v in cargado.items():
            if v > cad.leer("moneda", "cargado(address)", c):
                sys.exit(f"NO COINCIDE: {c} no ha recargado {v}")
    r = cu.informe(a.epoca, pres, int(a.antes), cargado, gastado, historia_para(cad, base, a.epoca))
    for x in cu.avisos:
        print("aviso:", x)
    if r["gasta"]:
        print("gastado en preguntas", r["uso"], "por", len(r["gasta"]), "cuentas")
    print("recibos:", contar(cu.cuantos))
    print("puntos", r and r["U"], "u propio", r and r["u"], "u del puesto", cab.get("u"))
    if a.guardar and r:
        open(a.guardar, "w").write(r["texto"])
    pagada = cad.crudo("caja", "epocas(uint32)", a.epoca)[:66]
    if int(pagada, 16) and r["raiz"] != pagada:
        sys.exit("NO COINCIDE con la raíz que está en la cadena")
    sys.exit(0 if r and r["texto"] == texto else "NO COINCIDE con el puesto")


if __name__ == "__main__":
    main()
