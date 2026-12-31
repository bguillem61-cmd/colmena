#!/usr/bin/env python3
"""¿Qué pasa si la empresa desaparece? Se demuestra en una sola máquina, con procesos de verdad.

 1. La empresa arranca la red: 3 servidores con los 9 puestos. 7 voluntarios con 7 cuentas trabajan y cobran 2 épocas.
 2. Se matan de golpe TODOS los procesos de la empresa, también el único árbitro de red.json, y se borran sus datos. No
    vuelven. Las cuentas de las épocas ya pagadas solo las conserva UNO de los voluntarios. Con --sin-cuentas, nadie: ni
    las cuentas ni los trabajos de los que salen.
 3. Dos ordenadores de fuera, que no existían, arrancan una puerta cada uno con las carteras de los voluntarios.
 4. A los 60 DIA de silencio piden los puestos, 7 DIA después los ocupan, y la red vuelve a pagar: primero lo que quedó
    pendiente, con las pruebas que guarda cada voluntario, y después trabajo nuevo, que arbitran los puestos.
 5. Cualquiera rehace todas las cuentas desde cero, con dos programas distintos, mientras los puestos conservan los trabajos.

Un DIA dura 3 segundos. Todo ocurre de verdad menos esto, que se avisa: la cadena es una copia local (anvil), el azar es
de prueba, la IA es de mentira y las «personas de fuera» son procesos nuestros en la misma máquina.

  sin_empresa.py [--sin-cuentas] [--red PROGRAMA] [--puertos 8501] [--conservar] [--dir CARPETA]
"""
import argparse, hashlib, json, pathlib, shutil, signal, subprocess, sys, threading, time, urllib.error, urllib.request

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(RAIZ / "pruebas"))
sys.dont_write_bytecode = True
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402

VOLUNTARIOS = 7
marcas = []


def hora(que, t0):
    marcas.append((round(time.time() - t0), que))
    print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=8501)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    ap.add_argument("--sin-cuentas", action="store_true", help="además, nadie conserva las cuentas de las épocas ya pagadas ni sus trabajos")
    a = ap.parse_args()
    base = a.puertos
    r.BASE, r.RPC = base, f"http://127.0.0.1:{base + 44}"
    t0 = time.time()
    d = pathlib.Path(a.dir or f"/tmp/sin-empresa-{int(t0)}")
    d.mkdir(parents=True)
    simulado = ["cadena local", "azar de prueba", "IA de mentira", "las personas de fuera son procesos nuestros"]
    print("SIMULACIÓN en una sola máquina. No es de verdad: " + ", ".join(simulado) + ".", flush=True)
    red = pathlib.Path(a.red or d / "red")
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    r.lanza("anvil", [r.ANVIL, "--port", base + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)

    # --- 1. La red de la empresa ---
    R, fred, empresa = empresa_en_marcha(d, red, base)
    huella = hashlib.sha256(fred.read_bytes()).hexdigest()
    k = c2.Cadena(R)
    cuentas = voluntarios(d, red, fred)
    v, dia = Vista(k, R, cuentas), R["perfil"]["dia"]
    epoca, proxima, pagadas, con_cuentas, semanas = v.epoca, v.proxima, v.pagadas, v.con_cuentas, v.semanas
    hora("la empresa lleva los 9 puestos y 7 voluntarios trabajan", t0)
    r.espera("dos épocas pagadas", lambda: len(pagadas()) >= 2, 600, 1)
    r.espera("todos cobran", lambda: min(semanas()) >= 1 and k.leer("caja", "comprometido()") == 0, 90)
    hora(f"épocas pagadas por la empresa: {pagadas()}; épocas cobradas por cada cuenta: {semanas()}", t0)

    # Alguien ajeno rehace cada época en cuanto se paga: los puestos solo guardan los trabajos 30 DIA más. Las de la empresa, antes de apagarla.
    rehechas, acabado = {}, threading.Event()

    def rehaz(e, puertas, puesto):
        rehechas[e] = rehacer_epoca(red, fred, e, puertas, puesto)
    for e in pagadas():
        rehaz(e, R["puertas"], R["puestos"][0]["url"])

    # --- 2. La empresa desaparece ---
    time.sleep(2 * dia)  # que quede trabajo reciente sin pagar
    antes = pagadas()
    for p in empresa:
        p.adrede = True
        r.para(p, signal.SIGKILL)
    shutil.rmtree(d / "empresa")
    guardan = [sorted(x.name for x in (d / f"voluntario{i + 1}/cuentas").rglob("*.gz") if x.stat().st_size) for i in range(VOLUNTARIOS)]
    ocupan = sum(x.stat().st_size for x in (d / "voluntario3/cuentas").rglob("*.gz"))
    r.paso("cada voluntario guardaba las cuentas de todas las épocas pagadas", all(g == guardan[0] and len(g) >= 2 for g in guardan), "2 o más, iguales en todos", guardan)
    for i in range(VOLUNTARIOS):
        if a.sin_cuentas or i != 2:
            shutil.rmtree(d / f"voluntario{i + 1}/cuentas")
        if a.sin_cuentas:
            for e in antes:
                shutil.rmtree(d / f"voluntario{i + 1}/nodo/pruebas/{e}")
    muerte = time.time()
    fin_empresa, sillas0 = epoca(muerte), titulares(k)
    senal = senales(k)
    pendientes = [e for e in range(proxima(), fin_empresa) if e not in antes]
    hora(f"TODA la empresa apagada y sus datos borrados. Quedan sin pagar las épocas {pendientes} y la mitad de la {fin_empresa}", t0)
    hora("las cuentas de las épocas pagadas ya no las tiene nadie" if a.sin_cuentas else
         f"las cuentas de las épocas {antes} solo las conserva el voluntario 3: {ocupan} bytes", t0)
    r.paso("con la empresa apagada no contesta ninguna puerta ni ningún puesto de red.json",
           all(not vive(u) for u in R["puertas"] + [p["url"] for p in R["puestos"]]), "ninguno", "alguno contesta")

    # --- 3. Dos ordenadores de fuera ---
    urls = gente_de_fuera(d, red, fred, base)
    for i in range(VOLUNTARIOS):  # lo único que se hace a mano: decir a cada voluntario una puerta nueva. red.json no se toca
        r.corre([red, "puertas", "añadir", urls[i % 2], "--datos", d / f"voluntario{i + 1}", "--red", fred])
    hora("dos ordenadores de fuera abren una puerta cada uno y se lo dicen a los voluntarios", t0)

    def rehacer():
        vez = 0
        while not acabado.wait(1):
            l = [x["url"] for x in json.loads(r.get(urls[0] + "/v1/sillas"))["sillas"] if x["sobre"]]
            for e in con_cuentas() if len(l) >= 6 else []:
                if rehechas.get(e) != "bien" and not (a.sin_cuentas and e in antes):
                    rehaz(e, urls, l[vez % len(l)])  # cada vez otro: a uno recién ocupado pueden faltarle trabajos de una época que se pagó justo entonces
                    vez += 1
    threading.Thread(target=rehacer, daemon=True).start()

    # --- 4. Los puestos cambian de manos ---
    vistos = {}
    nuevos = lambda: puestos_nuevos(k, sillas0, cuentas, vistos, muerte, dia, lambda x: hora(x, t0))
    r.espera("seis puestos ocupados", lambda: nuevos() >= 6, 60 * dia + 7 * dia + 240, 1)
    seis = time.time()
    r.paso("los puestos pasan a quien trabajó, sin pedir permiso a nadie", all(q in cuentas or q == sillas0[i] for i, q in enumerate(titulares(k))),
           "cuentas de voluntarios", titulares(k))
    callados = callaban(k, senal, dia)
    r.paso("ninguno se ocupa antes de 60 + 7 DIA de silencio de su dueño", min(callados) >= 67, "67 DIA o más", [round(x, 1) for x in callados])

    # --- 5. Lo pendiente se paga ---
    def cerradas():
        nuevos()
        return proxima() > fin_empresa
    r.espera("se cierran las épocas que quedaron pendientes", cerradas, 600, 1)
    pag = pagadas()
    hora(f"épocas pendientes cerradas; pagadas ahora: {pag}", t0)
    r.paso("se pagan las épocas que la empresa dejó sin pagar", all(e in pag for e in pendientes), pendientes, pag)

    # --- 6. Y trabajo nuevo, hecho cuando la empresa ya no existía ---
    primera = epoca(seis) + 1
    r.espera("una época entera sin la empresa, pagada", lambda: any(e >= primera for e in pagadas()), 900, 1)
    nueva = next(e for e in pagadas() if e >= primera)
    hora(f"época {nueva} pagada: trabajo hecho y aprobado sin la empresa", t0)
    cobradas = lambda: sum(k.leer("caja", "cobrada(uint32,address)", nueva, x) for x in cuentas)
    r.espera("cobran lo nuevo", lambda: cobradas() >= 6, 90)  # a quien hizo muy poco no se lo entrega nadie: lo cobra cada cual
    cobran = cobradas()
    r.paso("los voluntarios cobran el trabajo nuevo", cobran >= 6, "al menos 6 de 7", cobran)
    r.paso("red.json es el mismo del primer día", hashlib.sha256(fred.read_bytes()).hexdigest() == huella, huella, "cambiado")

    # --- 7. Lo que ve cualquiera ---
    l = json.loads(r.get(urls[0] + "/v1/sillas"))["sillas"]
    firmadas = [x for x in l if x["sobre"]]
    r.paso("cada titular nuevo ha anunciado su dirección con su firma", len(firmadas) >= 6 and {x["quien"] for x in firmadas} <= set(cuentas) and all(x["url"].startswith(tuple(urls)) for x in firmadas),
           "6 o más anuncios firmados por voluntarios", [(x["silla"], x["url"]) for x in l])
    e = json.loads(r.get(urls[1] + "/v1/estado"))
    r.paso("la página Estado dice cuántos puestos no son de la empresa", e["control"]["puestos_ajenos"] == len(vistos), len(vistos), e.get("control"))
    x = json.loads(r.corre([red, "silla", "ver", "--red", fred, "--datos", d / "voluntario1", "--json"]).stdout)
    r.paso("«red silla ver» dice lo mismo", x["ajenas"] == len(vistos), len(vistos), x["ajenas"])

    # --- 8. Todo rehecho desde cero, sin ningún servidor de la empresa ---
    todas = [e for e in range(nueva + 1) if not (a.sin_cuentas and e in antes)]
    fin = time.time() + 120
    while any(rehechas.get(e) != "bien" for e in todas) and time.time() < fin:
        time.sleep(1)
    acabado.set()
    r.paso("red comprobar y el segundo calculador, desde cero, dan lo mismo que la cadena en todas las épocas", all(rehechas.get(e) == "bien" for e in todas),
           todas, {e: rehechas.get(e) for e in todas if rehechas.get(e) != "bien"})
    linea1 = lambda e: r.get(f"{firmadas[0]['url']}/v1/epocas/{e}/resumen").decode().split("\n", 1)[0]
    ciegas = [e for e in todas if "ref=-" in linea1(e) and linea1(e)[-1].isdigit()]
    r.paso("las épocas que dependían de las cuentas perdidas lo dicen, y son solo esas" if a.sin_cuentas else "ninguna época se ha cerrado sin saber quién podía repasar",
           ciegas == [e for e in todas if a.sin_cuentas and e - 7 in antes], [e for e in todas if a.sin_cuentas and e - 7 in antes], ciegas)
    print("\nTiempos (un DIA = 3 s):")
    for t, que in marcas:
        print(f"  {t:5d} s  {que}")
    r.fin(d, a.conservar, t0, simulado)


# ---------- lo que usa también sin_nosotros.py ----------
def empresa_en_marcha(d, red, base, contesta=False):
    """Tres servidores con los nueve puestos y, aparte, el árbitro. Todo lo suyo está en d/empresa. Con contesta, el primero responde a personas."""
    serv = {}
    for i, (s, p) in enumerate({"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items()):
        x = r.corre([red, "claves", "--id", s, "--datos", d / "empresa" / s, "--puestos", p])
        serv[s] = {"url": f"http://127.0.0.1:{base + i}", "publicas": json.loads(x.stdout), "pais": "ES"}
        r.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    R, fred = red_de_empresa(d, red, serv)
    ps = [r.lanza("empresa-" + s, [red, "servidor", "--red", fred, "--datos", d / "empresa" / s, "--escucha", v["url"].split("//")[1],
                                   "--ficheros", d / "ficheros", *(["--contesta"] if contesta and s == "a" else [])], d) for s, v in serv.items()]
    for s, v in serv.items():
        r.espera(f"servidor {s}", lambda: r.get(v["url"] + "/v1/salud") == b"ok", 90)
    # El único árbitro de red.json es un ordenador aparte, sin puesto ni puerta.
    ps.append(r.lanza("empresa-arbitro", [red, "arbitro", "--red", fred, "--datos", d / "empresa/arbitro", "--estado", "20s"], d))
    return R, fred, ps


def voluntarios(d, red, fred):
    """Siete ordenadores que ayudan, cada uno con su cartera. Devuelve sus cuentas."""
    cuentas = []
    for i in range(VOLUNTARIOS):
        dn = d / f"voluntario{i + 1}"
        r.corre([red, "cartera", "crear", "--datos", dn, "--sin-contrasena"])
        cuentas.append(json.loads(r.corre([red, "cartera", "ver", "--datos", dn, "--json"]).stdout)["cuenta"].lower())
        r.lanza(f"voluntario{i + 1}", [red, "nodo", "--red", fred, "--datos", dn, "--huecos", 1, "--estado", "0"], d)
    return cuentas


def gente_de_fuera(d, red, fred, base, mas=lambda i, url: []):
    """Dos ordenadores de fuera, cada uno con una puerta y las carteras de varios voluntarios: con ellas piden los puestos que queden libres. Devuelve sus direcciones."""
    fuera = {}
    for i, quien in enumerate([[1, 2, 3, 4], [5, 6, 7]]):
        s, url = f"fuera{i + 1}", f"http://127.0.0.1:{base + 11 + i}"
        x = json.loads(r.corre([red, "claves", "--id", s, "--datos", d / s]).stdout)
        r.rpc("anvil_setBalance", x["servicio"], hex(10**18))  # pagan ellos las comisiones
        fuera[s] = {"url": url, "carteras": ",".join(str(d / f"voluntario{n}") for n in quien)}
    urls = [x["url"] for x in fuera.values()]
    for i, (s, x) in enumerate(fuera.items()):
        r.lanza(s, [red, "servidor", "--red", fred, "--datos", d / s, "--escucha", x["url"].split("//")[1], "--cartera", x["carteras"],
                    "--arbitro", "--pedir-sillas", "--otras-puertas", ",".join(u for u in urls if u != x["url"]), "--responsable", "gente de fuera", *mas(i, x["url"])], d)
    for s, x in fuera.items():
        r.espera(s, lambda: r.get(x["url"] + "/v1/salud") == b"ok", 90)
    return urls


class Vista:
    """Lo que se mira en la cadena mientras dura la prueba."""

    def __init__(s, k, R, cuentas):
        s.k, s.dia, s.gen, s.cuentas = k, R["perfil"]["dia"], R["contratos"]["genesis"], cuentas

    def epoca(s, t=None):
        return int(((t or time.time()) - s.gen) // (7 * s.dia))

    def proxima(s):
        return s.k.leer("moneda", "proximaEpoca()")

    def pagadas(s):
        return r.pagadas(s.k)

    def con_cuentas(s):
        return [e for e in range(s.proxima()) if s.k.leer("caja", "epocas(uint32)", e)]  # también las cerradas en las que no cobró nadie

    def semanas(s):
        return [s.k.leer("caja", "semanas(address)", x) for x in s.cuentas]


def rehacer_epoca(red, fred, e, puertas, puesto):
    """Las cuentas de una época desde cero, con los dos programas. «bien», o lo que diga el que falle."""
    x = r.corre([red, "comprobar", "--red", fred, "--puerta", ",".join(puertas), "--epoca", e], mal=True, plazo=300)
    y = r.corre([sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", fred, "--puerta", puertas[0], "--puesto", puesto, "--epoca", e], mal=True, plazo=900)
    return "bien" if x.returncode == y.returncode == 0 else [(q, z.stdout[-300:] + z.stderr[-300:]) for q, z in (("red comprobar", x), ("contable2", y)) if z.returncode]


def senales(k):
    """La última señal de vida de cada puesto, según el contrato."""
    return [int(k.crudo("liquidador", "asiento(uint256)", i)[2 + 128:2 + 192], 16) for i in range(9)]


def callaban(k, senal, dia):
    """Cuántos DIA llevaba callado el dueño de cada puesto cuando cambió de manos."""
    return [(t - senal[i]) / dia for i, t, _ in k.cambios()[9:]]


def puestos_nuevos(k, antes, cuentas, vistos, muerte, dia, hora):
    """Cuántos puestos han cambiado de manos. Apunta en vistos los que ve por primera vez."""
    for i, q in enumerate(titulares(k)):
        if q != antes[i] and i not in vistos:
            vistos[i] = time.time()
            hora(f"puesto {i + 1} ocupado por el voluntario {cuentas.index(q) + 1} ({(time.time() - muerte) / dia:.0f} DIA después)")
    return len(vistos)


def vive(u):
    try:
        r.get(u + "/v1/salud")
        return True
    except (OSError, urllib.error.URLError):
        return False


def titulares(k):
    t = {}
    for i, _, q in k.cambios():
        t[i] = q.lower()
    return [t[i] for i in range(9)]


def red_de_empresa(d, red, serv):
    """Contratos, campaña de prueba y red.json, igual que en recorrido.py."""
    cuenta = "0x" + r.secrets.token_hex(20)
    (d / "clave-despliegue").write_text(r.CLAVE_ANVIL)
    (d / "clave-despliegue").chmod(0o600)
    (d / "altas.json").write_text(json.dumps(serv))
    arbitro = json.loads(r.corre([red, "claves", "--id", "arbitro", "--datos", d / "empresa/arbitro"]).stdout)["arbitro"]
    sillas = [None] * 9
    for s in serv.values():
        for n, x in s["publicas"]["puestos"].items():
            sillas[int(n)] = x
    r.corre([red, "desplegar", "--perfil", "local", "--rpc", r.RPC, "--clave-fichero", d / "clave-despliegue", "--asientos", ",".join(sillas),
             "--empresa", cuenta, "--salida", d / "contratos.json", "--si"], 120)
    f = d / "ficheros"
    f.mkdir()
    banco = "".join(json.dumps({"id": f"prueba-{i:04d}", "familia": "prueba", "idioma": "es", "enunciado": f"{i} + {i + 3}", "corrector": "numero",
                                "parametros": {"valor": 2 * i + 3}, "procedencia": {"fuente": "solo para probar la red"}, "nunca_entrenar": True}, ensure_ascii=False) + "\n"
                    for i in range(200)).encode()
    (f / "banco.jsonl").write_bytes(banco)
    man = json.dumps(r.manifiesto_falso()).encode()
    (f / "manifiesto.json").write_bytes(man)
    h = lambda b: hashlib.sha256(b).hexdigest()
    (f / "campana.json").write_text(json.dumps({"v": 1, "nombre": "prueba local", "tipo": "intentos", "banco": h(banco), "n": 200, "intentos": 2, "max_fichas": 96,
                                                "manifiesto": h(man), "desde": 0}))
    r.corre([sys.executable, "-B", RAIZ / "despliegue/componer.py", "--contratos", d / "contratos.json", "--servidores", d / "altas.json",
             "--manifiesto", f / "manifiesto.json", "--campana", f / "campana.json", "--rpc", r.RPC, "--azar", "falso:sin-empresa", "--empresa", cuenta,
             "--responsable", "Prueba local", "--contacto", "prueba@localhost", "--contestan", "a", "--arbitros", arbitro, "--salida", d / "red.json"])
    return json.loads((d / "red.json").read_text()), d / "red.json"


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
