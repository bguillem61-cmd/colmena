#!/usr/bin/env python3
"""Vigila un apagón en una red de prueba con máquinas de verdad. Lee la cadena y las puertas de fuera, y dice qué ha pasado, si va a su hora, qué toca ahora y qué viene después. No enciende ni apaga nada.

  python3 pruebas/mira_apagon.py red.json --fuera URL[,URL…] --carteras 0x…,0x…[,…] [--cada 15] [--guion]

--fuera      las puertas de la gente de fuera, que son las que se quedan
--carteras   las cuentas de fuera que van a pedir los puestos: seis como poco, y cada una tiene que haber cobrado algo antes del apagón
--guion      solo escribe a qué hora toca cada cosa, y acaba

Sale con 0 cuando la gente de fuera ha pagado todo lo que quedó pendiente, y con 1 si se para antes. Los avisos empiezan por OJO.
"""
import argparse, json, pathlib, sys, time, urllib.request
sys.dont_write_bytecode = True
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import contable2 as c2  # noqa: E402

PAGO = 41  # DIA desde el comienzo de una semana hasta que se cobra: 7 que dura, 30 que madura, 3 en los que se puede frenar y uno para firmar y repartir
CALLADO, ESPERA, REUNIR, CERRAR, UNA = 60, 7, 12, 4, 4.2  # DIA: sin señales hasta que se puede pedir un puesto; hasta ocuparlo; hasta hacer las primeras cuentas; hasta pagarlas; y cada semana más
hora = lambda t: time.strftime("%H:%M:%S", time.gmtime(t))


def pide(u, plazo=8):
    with urllib.request.urlopen(urllib.request.Request(u, headers={"User-Agent": "mira-apagon"}), timeout=plazo) as r:
        return r.read()


def vive(u):
    try:
        return pide(u + "/v1/salud", 6).strip() == b"ok"  # en la dirección de una máquina alquilada que ya no es nuestra puede contestar otra cosa cualquiera
    except OSError:
        return False


class Red:
    def __init__(s, R, fuera, carteras):
        s.R, s.k, s.fuera, s.carteras = R, c2.Cadena(R), fuera, carteras
        s.dia, s.gen = R["perfil"]["dia"], R["contratos"]["genesis"]

    def en(s, dias):
        return s.gen + dias * s.dia

    def foto(s, antes, puestos):
        """Lo que se ve ahora. A la cadena se le pregunta lo justo: los accesos públicos se cansan. Los puestos, solo cuando hacen falta."""
        k = s.k
        f = {"ahora": time.time(), "proxima": k.leer("moneda", "proximaEpoca()"), "cobradas": {x: k.leer("caja", "semanas(address)", x) for x in s.carteras}}
        f["saldo"] = {x: antes["saldo"][x] if antes and antes["cobradas"][x] == n else k.leer("moneda", "balanceOf(address)", x) for x, n in f["cobradas"].items()}
        if puestos or not antes:
            quien = {}
            for i, _, q in k.cambios():
                quien[i] = q.lower()
            f["puestos"] = [quien[i] for i in range(9)]
            f["senal"] = [int(k.crudo("liquidador", "asiento(uint256)", i)[2 + 128:2 + 192], 16) for i in range(9)]
            f["piden"] = [int(k.crudo("liquidador", "aspirante(uint256)", i)[2:66], 16) != 0 for i in range(9)]
        else:
            f |= {x: antes[x] for x in ("puestos", "senal", "piden")}
        f["guardan"] = {}
        for u in s.fuera:
            try:
                f["guardan"][u] = {x["id"]: x["apuntes"] for x in json.loads(pide(u + "/v1/carreras"))["carreras"]}
            except (OSError, ValueError, KeyError):
                f["guardan"][u] = None
        return f

    def cuentas(s, e):
        """La línea «n» de las cuentas de una semana, de cualquier puesto de fuera: [carrera, fichas, unidades]. None si nadie las da todavía."""
        for u in s.fuera:
            try:
                puestos = [x["url"] for x in json.loads(pide(u + "/v1/sillas"))["sillas"] if x["sobre"]]
            except (OSError, ValueError, KeyError):
                continue
            for p in puestos:
                try:
                    n = next((y.split() for y in pide(f"{p}/v1/epocas/{e}/resumen").decode().splitlines() if y.startswith("n ")), None)
                except OSError:
                    continue
                return [n[1], int(n[5]), int(n[6])] if n else ["-", 0, 0]
        return None


def guion(d, muerte=None):
    """[(cuándo, qué)] de lo que tiene que pasar. muerte: cuándo se apagó lo nuestro; sin ella, cuándo conviene."""
    l = [] if muerte else [(d.gen, "empieza la semana 0: a esta hora los ordenadores tienen que estar ya enseñando"), (d.en(PAGO), "primer pago: la semana 0"), (d.en(PAGO + 7), "segundo pago: la semana 1")]
    m = muerte or d.en(PAGO + 8)
    l.append((m, "APAGÓN" if muerte else "se puede matar lo nuestro, si ya han cobrado seis carteras de fuera (si no, tras el pago siguiente). Desde aquí sobran las tarjetas"))
    l += [(m + CALLADO * d.dia, "como muy tarde, la gente de fuera pide los puestos"), (m + (CALLADO + ESPERA + 1) * d.dia, "como muy tarde, los ocupa"),
          (m + (CALLADO + ESPERA + 1 + REUNIR) * d.dia, "hacen las primeras cuentas, tras dar tiempo a que se vuelvan a entregar los trabajos"), (m + (CALLADO + ESPERA + 1 + REUNIR + CERRAR) * d.dia, "pagan la primera semana pendiente")]
    n = 1
    while n < 5:
        l.append((l[-1][0] + UNA * d.dia, f"y otra más: van {n + 1}"))
        n += 1
    return l


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("red", type=pathlib.Path)
    ap.add_argument("--fuera", default="")
    ap.add_argument("--carteras", default="")
    ap.add_argument("--cada", type=float, default=15)
    ap.add_argument("--guion", action="store_true")
    a = ap.parse_args()
    lista = lambda t: [x.strip().rstrip("/").lower() for x in t.split(",") if x.strip()]
    d = Red(json.loads(a.red.read_text()), lista(a.fuera), lista(a.carteras))

    def di(que):
        t = time.time()
        print(f"{hora(t)}  {(t - d.gen) / d.dia:6.1f} DIA  {que}", flush=True)

    def escribe(l):
        for t, que in sorted(l):
            print(f"    {hora(t)}  {(t - d.gen) / d.dia:6.1f} DIA  {que}", flush=True)
    print(f"Un DIA son {d.dia} s; una semana, {7 * d.dia / 60:.1f} minutos. Horas UTC.\nLo previsto:", flush=True)
    escribe(guion(d))
    if a.guion:
        return 0
    if not d.fuera or len(d.carteras) < 6:
        sys.exit("faltan --fuera o --carteras (seis como poco)")
    nuestras = {u.rstrip("/") for u in d.R["puertas"] + [p["url"].rsplit("/a", 1)[0] for p in d.R["puestos"]]}
    antes = muerte = calla = desde = hasta = None
    suyos = [p["dir"].lower() for p in d.R["puestos"]]  # los nueve del principio
    mudas, dicho, crece = 0, set(), time.time()

    def una(clave, que):
        if clave not in dicho:
            dicho.add(clave)
            di(que)
    while True:
        try:
            f = d.foto(antes, muerte or mudas)
        except (OSError, ValueError, RuntimeError, KeyError) as x:
            di(f"no consigo leer la cadena: {str(x)[:120]}")
            time.sleep(a.cada)
            continue
        dias = (f["ahora"] - d.gen) / d.dia
        g = antes or f
        # --- La gente de fuera guarda los registros ---
        for u, l in f["guardan"].items():
            if l is None:
                if antes and g["guardan"][u] is not None:
                    di(f"OJO: la puerta de fuera {u} no contesta. Sin ella se pierden los registros")
                continue
            viejo = (antes["guardan"][u] if antes else None) or {}
            for c in l.keys() - viejo.keys():
                di(f"{u} guarda la carrera {c[:12]}…")
            if sum(l.values()) > sum(viejo.values()):
                crece = f["ahora"]
        if muerte is None and dias > 0 and f["ahora"] - crece > max(6 * 60, 3 * d.dia):
            una(("quieto", int(crece)), f"OJO: hace {(f['ahora'] - crece) / 60:.0f} minutos que a las puertas de fuera no les llega ningún apunte nuevo: ¿enseña alguien?")
        # --- Pagos ---
        for e in range(g["proxima"] if antes else 0, f["proxima"]):
            n = d.cuentas(e) if muerte else None
            por = f": por enseñar, {n[1]} fichas y {n[2]} unidades" + ("  OJO: SIN CARRERA" if n[0] == "-" else "") if n else ""
            di(f"PAGADA la semana {e}{por}")
        for x in d.carteras:
            if f["cobradas"][x] > (antes["cobradas"][x] if antes else 0):
                di(f"cobra {x[:10]}…: lleva {f['cobradas'][x]} semanas y {f['saldo'][x] / 1e18:.2f} monedas de prueba")
        con = sum(n > 0 for n in f["cobradas"].values())
        # --- Antes del apagón ---
        if muerte is None:
            if any(vive(u) for u in nuestras):
                mudas, calla = 0, None
            else:
                mudas, calla = mudas + 1, calla or (f["ahora"] if antes else max([x for x, q, s in zip(f["senal"], f["puestos"], suyos) if q == s] or [f["ahora"]]))  # si ya callaban al empezar a mirar, cuenta su última señal en la cadena
            if con >= 6 and f["proxima"] >= 1:
                una("ya", f"YA SE PUEDE matar lo nuestro: han cobrado {con} carteras de fuera, y están sin pagar las semanas {f['proxima']} a {int(dias // 7)}")
            elif f["proxima"] >= 2:
                una(("faltan", f["proxima"]), f"OJO: todavía no se puede matar lo nuestro: solo han cobrado {con} carteras de fuera y hacen falta 6")
            if mudas >= 2:
                muerte, desde = calla, f["proxima"]
                hasta = max(desde, int((muerte - d.gen) / d.dia // 7))
                di(f"APAGÓN a las {hora(muerte)}: no contesta ninguna dirección nuestra. Quedan sin pagar las semanas {desde} a {hasta}, la última a medias. Lo que viene:")
                escribe([x for x in guion(d, muerte) if x[0] >= muerte])
                if con < 6:
                    di(f"OJO: solo {con} carteras de fuera han cobrado: no se van a poder ocupar seis puestos")
        else:
            # --- Después ---
            callan = (f["ahora"] - max(f["senal"])) / d.dia
            for i in range(9):
                if f["piden"][i] and not (antes and antes["piden"][i]):
                    di(f"alguien de fuera pide el puesto {i + 1}")
                if f["puestos"][i] != g["puestos"][i] or f["puestos"][i] != suyos[i] and i not in dicho:
                    dicho.add(i)
                    di(f"puesto {i + 1} OCUPADO por {f['puestos'][i][:10]}…" + ("" if f["puestos"][i] in d.carteras else "  OJO: no es una de las carteras de --carteras"))
            nuevos = sum(x != y for x, y in zip(f["puestos"], suyos))
            if nuevos >= 6:
                una("seis", f"SEIS PUESTOS de gente de fuera: ya pueden pagar. Las primeras cuentas, hacia las {hora(f['ahora'] + REUNIR * d.dia)}")
            elif callan > CALLADO + ESPERA + 5:
                una("tarde", f"OJO: van {callan:.0f} DIA de silencio y solo hay {nuevos} puestos ocupados. Mira en la puerta de fuera las líneas «no puedo pedir un puesto libre»")
            if nuevos >= 6 and f["proxima"] == desde and f["ahora"] > muerte + (CALLADO + ESPERA + REUNIR + CERRAR + 12) * d.dia:
                una("lento", "OJO: hace rato que tendría que estar pagada la primera semana pendiente. Mira en la puerta de fuera las líneas «no se ha podido terminar una tarea»")
            if f["proxima"] > hasta:
                bien = [e for e in range(desde, hasta + 1) if (d.cuentas(e) or ["-"])[0] != "-"]
                di(f"ACABADO: la gente de fuera ha cerrado las semanas {desde} a {hasta}, y ha pagado por enseñar las semanas {bien}")
                return 0
        antes = f
        time.sleep(a.cada)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except KeyboardInterrupt:
        sys.exit(1)
