#!/usr/bin/env python3
"""Las trampas con el examen de una semana, intentadas en una red de prueba que está en marcha, desde cualquier ordenador. Apunta qué contesta cada servidor.

Tienen que rechazarlas todos:
 1. un examen perfecto de alguien que no ha enseñado nada;
 2. el mismo, diciendo que es de otra persona a la que sí le toca;
 3. uno firmado de verdad por alguien a quien le toca, con un byte cambiado por el camino;
 4. uno firmado de verdad por alguien a quien le toca, con una sola pregunta en vez de todas.
Y con --inflado, una más:
 5. uno firmado de verdad por alguien a quien le toca, con todas las respuestas buenas copiadas. Este ENTRA, y es lo que se espera: nadie puede saber desde fuera que las ha copiado. Lo que lo para es
    que uno solo no hace nota: hacen falta dos, y de dos vale la menor; de tres, la del medio. Le quita el sitio al examen bueno de esa cuenta: solo en una semana que no se quiera examinar.
Con --mira no manda nada: dice si esa semana ha acabado teniendo nota, con qué exámenes y cuánto.

Solo en redes de prueba donde todas las carteras son del proyecto: con la moneda definitiva, o en un ensayo público, se niega.

  /root/herr/venv-qwen4/bin/python pruebas/trampas_examen.py red.json --carteras CARPETA --programa RED --semana N [--inflado] [--mira]

--carteras   una carpeta con las carteras de quienes enseñan, una en cada subcarpeta. Las claves no salen de este programa: ni a la pantalla ni a la orden de nadie
"""
import argparse, collections, gzip, hashlib, json, pathlib, secrets, sys, tempfile, time, urllib.error, urllib.parse, urllib.request
RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "mejora")]
import contable2 as c2  # noqa: E402
import semana_ensenada as sem  # noqa: E402  (con otro Python se queja él, y dice cuál hace falta)
from abierto import examen_semana as es  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402

h = lambda b: hashlib.sha256(b).hexdigest()
hora = lambda t=None: time.strftime("%H:%M:%S", time.gmtime(t))


def manda(u, b=None, plazo=60):
    """(estado, lo que contesta) de una dirección."""
    q = urllib.request.Request(u, data=b, headers={"User-Agent": "prueba", "Content-Type": "application/gzip"} if b else {"User-Agent": "prueba"}, method="POST" if b else "GET")
    try:
        with urllib.request.urlopen(q, timeout=plazo) as r:
            return r.status, r.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


def dice(estado, b):
    try:
        x = json.loads(b)
        return f"{estado} {x.get('error', 'lo guarda')}", x.get("detalle", "")
    except ValueError:
        return f"{estado}", b[:80].decode("utf-8", "replace")


class Trampas:
    def __init__(s, R, semana):
        s.R, s.n, s.mal = R, semana, 0
        s.puestos = {}  # uno por servidor: todos los puestos de un servidor comparten los exámenes
        for p in R["puestos"]:
            s.puestos.setdefault(urllib.parse.urlsplit(p["url"]).netloc, p["url"])
        s.ve = {u: next((e for e in json.loads(manda(u + "/v1/examenes")[1])["examenes"] if e["encargo"]["semana"] == semana and not e["encargo"].get("aspirante")), None) for u in s.puestos.values()}

    def cabeza(s, enc, cuenta):
        return json.dumps(enc | {"cuenta": cuenta}, ensure_ascii=False, separators=(",", ":"))

    def entero(s, enc, cuenta, filas, suerte=(0.5, 1.0)):
        """Un examen bien escrito, con esa parte de las respuestas buenas antes y después."""
        lineas = es.inventar(filas, enc | {"cuenta": cuenta}, suerte)
        return "".join(x + "\n" for x in [s.cabeza(enc, cuenta), *lineas]).encode()

    def firma(s, quien, enc, b):
        return quien.firmar(f"rv1/examen\nred: {enc['red']}\nsemana: {enc['semana']}\ncarrera: {enc['carrera']}\nsha256: {h(b)}")

    def intenta(s, que, espera, cuenta, sha, firma, cuerpo):
        """Lo manda a los tres. espera: lo que tiene que contestar cada uno."""
        for d, u in s.puestos.items():
            t = time.time()
            estado, detalle = dice(*manda(f"{u}/v1/examenes/{s.n}?{urllib.parse.urlencode({'cuenta': cuenta, 'sha256': sha, 'firma': firma})}", gzip.compress(cuerpo)))
            bien = estado in espera
            s.mal += not bien
            print(f"  {'BIEN' if bien else 'MAL '}  {que}\n          {d}: {estado} · {detalle} ({time.time() - t:.1f} s){'' if bien else f' · se esperaba {espera}'}", flush=True)


def mira(R, semana):
    """Cómo ha acabado una semana: su nota, si la tiene, y con qué exámenes."""
    import io
    import tarfile
    a = c2.Cadena(R).aprobado(f"rv1/nota/{semana}")
    if not a:
        print(f"{hora()}  la semana {semana} no tiene nota aprobada")
        return
    def fichero(sha):
        for u in dict.fromkeys("/".join(p["url"].split("/")[:3]) for p in R["puestos"]):
            e, b = manda(f"{u}/v1/ficheros/{sha}", plazo=120)
            if e == 200 and h(b) == sha:
                return b
        raise SystemExit(f"ninguna puerta da {sha}")
    n = json.loads(fichero(a[0]))
    print(f"{hora()}  la semana {semana} tiene nota, aprobada a las {hora(a[1])}: mejora {n['mejora'] / 1000:.3f} puntos")
    t = tarfile.open(fileobj=io.BytesIO(fichero(n["examen"])))
    for f in json.loads(t.extractfile("firmas.json").read()):
        print(f"          con el examen de {f['cuenta']}, sha256 {f['sha256'][:16]}…")


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("red", type=pathlib.Path)
    ap.add_argument("--carteras", type=pathlib.Path)
    ap.add_argument("--programa", type=pathlib.Path)
    ap.add_argument("--semana", type=int, required=True)
    ap.add_argument("--inflado", action="store_true")
    ap.add_argument("--mira", action="store_true")
    a = ap.parse_args()
    R = json.loads(a.red.read_text())
    if R["perfil"]["nombre"] not in ("local", "ensayo-cerrado"):
        raise SystemExit(f"esto solo se hace en una red de prueba cerrada, y esta es «{R['perfil']['nombre']}»")
    if a.mira:
        return mira(R, a.semana)
    if not a.carteras or not a.programa:
        ap.error("hacen falta --carteras y --programa")
    s = Trampas(R, a.semana)
    ven = {d: s.ve[u] for d, u in s.puestos.items()}
    if not all(ven.values()):
        raise SystemExit(f"{hora()}  la semana {a.semana} no se está examinando en todos: {', '.join(d for d, v in ven.items() if not v)} no la tiene")
    e, *otros = ven.values()
    enc, orden = e["encargo"], e["orden"]
    print(f"{hora()}  semana {a.semana}, carrera {enc['carrera'][:12]}…, {enc['preguntas']} preguntas y {enc.get('fuera', 0)} de fuera. En el sorteo, {len(orden)}: {' '.join(orden)}")
    print(f"          los {len(ven)} servidores dicen {'lo mismo' if all(o['encargo'] == enc and o['orden'] == orden for o in otros) else 'COSAS DISTINTAS'}. Ya tienen: "
          f"{'; '.join(f'{d}: ' + (' '.join(f['cuenta'][:10] for f in v['tengo']) or 'ninguno') for d, v in ven.items())}", flush=True)

    suyas = {}
    for c in sorted(a.carteras.iterdir()):
        k = cu.Cuenta(int(sem.clave_de(a.programa, c), 16))
        suyas[k.dir] = (c.name, k)
    tocan = [c for c in orden[:3] if c in suyas and not any(f["cuenta"] == c for v in ven.values() for f in v["tengo"])]
    if not tocan:
        raise SystemExit("a ninguna de esas carteras le toca esta semana, o ya han entregado todas")
    cuenta = tocan[-1]
    nombre, yo = suyas[cuenta]
    print(f"          el tramposo es {nombre} ({cuenta}), que salió el {orden.index(cuenta) + 1}.º", flush=True)
    ia = None
    if enc.get("ia"):  # la IA de la red fue una aspirante: su fichero dice qué practica
        ia = pathlib.Path(tempfile.mkdtemp()) / "ia.json"
        ia.write_bytes(next(b for u in s.puestos.values() for e2, b in [manda("/".join(u.split("/")[:3]) + f"/v1/ficheros/{enc['ia']}")] if e2 == 200 and h(b) == enc["ia"]))
    filas = es.las_de(enc, e["azar"], ia, None)

    nadie = cu.Cuenta.nueva()
    b = s.entero(enc, nadie.dir, filas)
    s.intenta("un examen perfecto de alguien que no ha enseñado nada", ("403 sorteo",), nadie.dir, h(b), s.firma(nadie, enc, b), b)
    b = s.entero(enc, cuenta, filas)
    s.intenta("el mismo, diciendo que es de otra persona a la que sí le toca", ("403 firma",), cuenta, h(b), s.firma(nadie, enc, b), b)
    # Se cambia una letra de una respuesta: el examen sigue estando bien escrito.
    otro = bytearray(b)
    i = b.index(b'"texto":"', len(s.cabeza(enc, cuenta))) + len(b'"texto":"')
    otro[i] = ord("x") if otro[i] != ord("x") else ord("y")
    s.intenta("firmado por quien le toca, con un byte cambiado por el camino", ("422 examen",), cuenta, h(b), s.firma(yo, enc, b), bytes(otro))
    corto = s.entero(enc | {"preguntas": 1}, cuenta, filas[:1])
    s.intenta("firmado por quien le toca, con una sola pregunta", ("422 examen",), cuenta, h(corto), s.firma(yo, enc, corto), corto)
    if a.inflado:
        # En cuanto lo tiene uno, se lo pasa a los demás: a los otros les puede haber llegado ya.
        s.intenta("inflado: firmado por quien le toca, con todas las respuestas buenas", ("200 lo guarda", "409 repetido"), cuenta, h(b), s.firma(yo, enc, b), b)
        s.intenta("otro más de la misma cuenta", ("409 repetido",), cuenta, h(b), s.firma(yo, enc, b), b)
        for d, u in s.puestos.items():
            estado, detalle = dice(*manda(f"{u}/v1/examenes/{a.semana}/{cuenta}"))
            print(f"          leerlo antes de tiempo, {d}: {estado} · {detalle}")
        n = collections.Counter(f["cuenta"] for v in s.ve.values() for f in v["tengo"])
        print(f"          el inflado es {h(b)[:16]}…, de {cuenta}. Otros que habían entregado antes: {len(n)}. Cómo acaba: --semana {a.semana} --mira, pasados 22 DIA del final de la semana")
    print(f"{hora()}  {'todo como se esperaba' if not s.mal else f'{s.mal} cosas NO han salido como se esperaba'}")
    sys.exit(1 if s.mal else 0)


if __name__ == "__main__":
    main()
