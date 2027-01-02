#!/usr/bin/env python3
"""El apagón: si desaparecemos de golpe con todo lo nuestro, ¿cobra la gente lo que ya había enseñado? Una sola orden, con procesos de verdad.

 1. Lo nuestro: tres servidores con los nueve puestos, el árbitro y las mesas: cada semana abre una carrera un puesto distinto, porque cada carrera es de una sola semana. De fuera: siete personas con su cartera, que trabajan todas y tres de ellas
    además enseñan a la IA; y dos puertas suyas encendidas desde el principio: una guarda los registros de lo que se enseña y la otra no quiere («--registros no»). Al lado, una mesa que copia la nuestra y que
    pasa a la carrera siguiente. Con --solo-puerta, una sola puerta, y ninguna mesa. Con --solo-ensenan, las personas son seis, las seis enseñan y no hacen nada más, y no hay ningún árbitro en toda la red: es lo
    justo para que siga, porque hacen falta seis puestos y cada persona solo puede ocupar uno.
 2. Cuando ya hay semanas pagadas y varias enseñadas sin pagar, SIGKILL a la vez a TODO lo nuestro, y se borran sus datos y sus llaves. No vuelve, y en sus direcciones contesta otra cosa, como cuando le dan esa
    máquina a otro; con --dia 12 o más se quedan mudas, como las de una que ya no existe. Desde ahí nadie toca nada: ni red.json, ni una dirección. Solo se le va la luz un momento a la puerta de fuera que tiene los registros.
 3. A los 60 DIA de silencio la gente de fuera pide los puestos y 7 DIA después los ocupa. Pagan lo que quedó pendiente, también lo enseñado.
 4. Se lee en los contratos quién ha cobrado y cuánto, y dos programas escritos aparte («red comprobar» y contable2.py) rehacen esas semanas desde cero.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, la IA de los voluntarios es de mentira, el modelo al que se enseña es minúsculo y con pesos al azar,
un DIA dura unos segundos, un paso de la carrera, menos, y la gente de fuera son procesos nuestros. Los contratos y los programas son los de verdad.

  /root/herr/venv-entrenar/bin/python pruebas/apagon.py [--solo-puerta] [--solo-ensenan] [--red PROGRAMA] [--puertos 9801] [--dir CARPETA] [--dia 6] [--conservar]
"""
import argparse, hashlib, http.server, importlib.util, json, os, pathlib, shutil, signal, socket, subprocess, sys, threading, time

RAIZ = pathlib.Path(__file__).resolve().parent.parent
ENTRENAR = os.environ.get("ENTRENAR", "/root/herr/venv-entrenar/bin/python")  # el Python que trae lo que pide mejora/: numpy, torch, transformers y peft
if importlib.util.find_spec("torch") is None:
    if __name__ != "__main__" or not os.path.exists(ENTRENAR) or os.path.samefile(ENTRENAR, sys.executable):
        sys.exit("la parte de enseñar pide el Python de mejora/ (numpy, torch, transformers, peft): di cuál es con la variable ENTRENAR")
    os.execv(ENTRENAR, [ENTRENAR, "-B", *sys.argv])
sys.dont_write_bytecode = True
MEJORA = RAIZ / "mejora"
sys.path[:0] = [str(RAIZ / "pruebas"), str(MEJORA), str(MEJORA / "entrenar/pruebas")]
import contable2 as c2  # noqa: E402
import contestar_abierto as ca  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402
from enjambre import ensayo_relevo as er  # noqa: E402
from enjambre import mesa as ms  # noqa: E402
from premios import semana as ps  # noqa: E402

PUESTOS = os.environ.get("RED_PYTHON") or next(p for p in ("/root/herr/venv-grande/bin/python", sys.executable) if os.path.exists(p))  # el Python con el que los puestos comprueban los registros
ENSENAN = (1, 3, 6)  # qué voluntarios, además, enseñan
SEMANAS = 8  # cuántas tienen carrera, cada una la de un puesto: el primer pago llega a los 47 DIA, en la séptima, y el apagón, enseguida
META = 6000  # fichas a la semana: con un modelo minúsculo, para que se vea dinero y no se llegue siempre al tope
h = lambda b: hashlib.sha256(b).hexdigest()
t0, marcas = time.time(), []


def hora(que):
    marcas.append((round(time.time() - t0), que))
    print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)


def nota(que, bien, detalle="", esperado="que sea así"):
    return r.paso(que + (f": {detalle}" if detalle and bien else ""), bien, esperado, detalle)


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=9801)
    ap.add_argument("--dir", default="")
    ap.add_argument("--dia", type=int, default=6, help="segundos que dura un DIA de los contratos: de 3 a 11, o de 12 a 600 y múltiplo de 6. Con 3, en una semana casi no da tiempo a abrir su carrera y enseñar en ella")
    ap.add_argument("--solo-puerta", action="store_true", help="de fuera, una sola puerta y ninguna mesa")
    ap.add_argument("--solo-ensenan", action="store_true", help="de fuera, seis personas que solo enseñan; y ningún árbitro")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    ensenan = tuple(range(1, 7)) if a.solo_ensenan else ENSENAN
    b, d = a.puertos, pathlib.Path(a.dir or f"/tmp/apagon-{int(t0)}").resolve()
    d.mkdir(parents=True)
    r.BASE, r.RPC = b, f"http://127.0.0.1:{b + 44}"
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    red = pathlib.Path(a.red or d / "red").resolve()
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    r.lanza("anvil", [r.ANVIL, "--port", b + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)

    # --- 1. Lo nuestro, y gente de fuera ---
    R, fred, nuestro, ops = lo_nuestro(d, red, b, a.dia, not a.solo_ensenan)
    k, huella = c2.Cadena(R), h(fred.read_bytes())
    cuentas = solo_carteras(d, red, len(ensenan)) if a.solo_ensenan else se.voluntarios(d, red, fred)
    v, dia = se.Vista(k, R, cuentas), R["perfil"]["dia"]
    fuera = gente_de_fuera(d, red, fred, b, a.solo_puerta, len(cuentas), not a.solo_ensenan)
    r.espera("las puertas de fuera, apuntadas en el contrato", lambda: ca.apuntadas(k) >= len(fuera), 90)
    hora("lo nuestro: tres servidores con los nueve puestos" + ("; de fuera: seis personas que solo van a enseñar, y " if a.solo_ensenan else " y el árbitro; de fuera: 7 personas que trabajan y ") + ("una sola puerta, sin mesa" if a.solo_puerta else "dos puertas, una de ellas con mesa"))

    # --- Una carrera cada semana, como en la red de verdad: la abre, por turno, la mesa de cada puesto. A la última le pilla el apagón ---
    carreras, basta = [abre(d, red, fred, b, v, nuestro, ops, 1, 0)], threading.Event()
    if not a.solo_puerta:
        r.espera("las puertas de fuera conocen nuestra mesa", lambda: all(carreras[0]["url"] in r.get(u + "/v1/mesas").decode() for u in fuera), 60)
        (d / "mesa-de-fuera.json").write_text(json.dumps({"Python": sys.executable, "Env": AMB, "Disco": 1}))
        r.lanza("mesa-de-fuera", [red, "mesa", "--red", fred, "--datos", d / "mesa-de-fuera", "--url", f"http://127.0.0.1:{b + 29}", "--si", "--prueba", d / "mesa-de-fuera.json"], d)
    for n in ensenan:
        ensena(d, red, fred, n)
    quien = {cuentas[n - 1]: f"voluntario {n}" for n in ensenan}
    aportan = lambda x: {y["cuenta"] for e in apuntes_de(x["datos"]) if e["paso"] for y in e["aportes"]} >= set(quien)
    r.espera("todos enseñan", lambda: aportan(carreras[0]), 120)
    hora(f"empieza la carrera {carreras[0]['id'][:12]}…, y los {len(quien)} que enseñan ya aportan, en la semana {v.epoca()}")

    def las_demas():
        for e in range(1, SEMANAS):
            if basta.wait(max(0, v.gen + 7 * dia * e - time.time())):
                return
            carreras.append(abre(d, red, fred, b, v, nuestro, ops, 1 + e, e))
    abren = threading.Thread(target=las_demas, daemon=True)
    abren.start()
    r.espera("todos enseñan en la segunda", lambda: len(carreras) > 1 and aportan(carreras[1]), 14 * dia + 120)
    hora(f"acaba la primera y empieza otra, {carreras[1]['id'][:12]}…: los {len(quien)} ya aportan en ella, en la semana {v.epoca()}")

    # --- 2. El apagón, con semanas pagadas y varias enseñadas sin pagar ---
    r.espera("una semana pagada también por enseñar, y todos con algo cobrado", lambda: min(v.semanas()) >= 1 and any(por_ensenar(R["puestos"][0]["url"], e) for e in v.pagadas()), 100 * dia + 120, 1)
    basta.set()
    abren.join(100)  # que no abra otra mientras se apaga todo
    antes, sillas0, senal = v.pagadas(), se.titulares(k), se.senales(k)
    for i, x in enumerate(carreras):  # solo para saber después qué había: nadie de la red lo usa
        shutil.copytree(carpeta_de(x["datos"]), d / f"para-mirar/{i}", ignore=shutil.ignore_patterns("aportes", "*.npy", "copias", "*.parte"))
    tenian = {q: k.leer("moneda", "balanceOf(address)", q) for q in cuentas}
    muerte = apagon(d, nuestro)
    dicen = [ensenado_en(d / f"para-mirar/{i}", v) for i in range(len(carreras))]  # {semana: {cuenta: fichas}}, lo que dice la cadena de cada carrera hasta el apagón
    toca = {e: max(range(len(carreras)), key=lambda i: sum(dicen[i].get(e, {}).values())) for y in dicen for e in y}  # de cada semana se paga una: en la que más se enseñó
    semanas = {e: dicen[i].get(e, {}) for e, i in toca.items()}
    pendientes = [e for e in range(v.proxima(), v.epoca(muerte) + 1) if e not in antes]
    deben = [e for e in pendientes if len(semanas.get(e, ())) >= R["perfil"]["min_nodos_pago"] and e < v.epoca(muerte)]
    hora(f"TODO lo nuestro muerto de golpe, y sus datos y sus llaves borrados. Pagadas: {antes}. Sin pagar: {pendientes}; enseñadas de ellas, enteras: {deben}")
    muerto = lambda: not nuestros(d) and not (d / "empresa").exists() and not any(contesta(u) for u in R["puertas"] + [p["url"] for p in R["puestos"]])
    nota("de lo nuestro no queda ningún proceso, ninguna dirección que conteste ni ningún fichero", muerto(), nuestros(d) or "")
    # Hasta el final. Se tarda 6 s en ver que nadie contesta, y con un DIA de 3 s eso serían dos días.
    ya_no_estan = (mudas if dia >= 12 else otro_inquilino)([b, b + 1, b + 2, *(b + 20 + n for n in range(1, SEMANAS + 1))])  # noqa: F841
    nota("quedan varias semanas enseñadas sin pagar", len(deben) >= 3, str(deben))
    ocupan = {n: sum(f.stat().st_size for f in (d / n).rglob("*") if f.is_file() and "/carreras/" in str(f)) for n in ("fuera1", "fuera2") if (d / n).exists()}
    print(f"        lo que ocupan los registros en cada puerta de fuera: {ocupan} bytes", flush=True)

    # --- 3. Los puestos cambian de manos ---
    time.sleep(max(0, muerte + 20 * dia - time.time()))
    se_reinicia(d, "fuera1")
    hora("a la puerta de fuera que tiene los registros se le va la luz, y vuelve")
    rehechas, acabado = {}, threading.Event()

    def puestos_de_fuera():
        return [x["url"] for x in json.loads(r.get(fuera[0] + "/v1/sillas"))["sillas"] if x["sobre"]]

    def rehacer():
        """Cada semana, en cuanto se paga: los puestos solo guardan los trabajos 30 DIA más."""
        vez = 0
        while not acabado.wait(1):
            try:
                l = puestos_de_fuera()
                for e in v.con_cuentas() if len(l) >= 6 else []:
                    if e not in antes and rehechas.get(e) != "bien":
                        rehechas[e] = se.rehacer_epoca(red, fred, e, fuera, l[vez % len(l)])
                        vez += 1
            except (OSError, ValueError, KeyError):
                continue
    threading.Thread(target=rehacer, daemon=True).start()
    vistos = {}
    nuevos = lambda: se.puestos_nuevos(k, sillas0, cuentas, vistos, muerte, dia, hora)
    r.espera("seis puestos ocupados", lambda: nuevos() >= 6, 70 * dia + 240, 1)
    hora(f"seis puestos en manos de quien trabajó, {(time.time() - muerte) / dia:.0f} DIA después")
    callados = se.callaban(k, senal, dia)
    nota("ninguno se ocupa antes de 60 + 7 DIA de silencio de su dueño", min(callados) >= 67, f"el que menos, {min(callados):.1f}")

    # --- 4. Se paga lo pendiente, también lo enseñado ---
    dicho = set()

    def cerradas():
        nuevos()
        for e in [e for e in pendientes if e < v.proxima() and e not in dicho]:
            n = linea_n(puestos_de_fuera(), e)
            if n:
                dicho.add(e)
                hora(f"semana {e} cerrada por la gente de fuera: por enseñar, {n[5]} fichas y {n[6]} unidades" + ("" if n[1] != "-" else " (SIN CARRERA)"))
        return dicho >= set(pendientes)
    r.espera("se cierran las semanas pendientes", cerradas, 40 * dia * len(pendientes) + 240, 1)
    urls, pag = puestos_de_fuera(), v.pagadas()
    toca_pagar = deben if a.solo_ensenan else pendientes  # si solo se enseña, en una semana sin clase no hay a quién pagar: se cierra, y nada más
    nota("se pagan todas las semanas que dejamos sin pagar", all(e in pag for e in toca_pagar), str(toca_pagar) if all(e in pag for e in toca_pagar) else str(pag), toca_pagar)
    lineas = {e: linea_n(urls, e) for e in pendientes}
    nota("y en las que se había enseñado, se paga también por enseñar", bool(deben) and all(lineas[e] and lineas[e][1] == carreras[toca[e]]["id"] and int(lineas[e][5]) for e in deben), {e: lineas[e][5:6] for e in deben}, {e: carreras[toca[e]]["id"] for e in deben})
    pagan = {e: c2.columna(resumen(urls, e), "e", 2) for e in deben}
    # Lo de arriba se copió un momento antes del apagón. Si después entró un repaso más, o a la gente de fuera no le llegó el último, un ejercicio que hicieron dos cuenta para otro: se cuenta hasta el apunte que
    # dicen las cuentas, en nuestra copia o, si no llega, en lo que guardan ellos.
    segun = {e: next((x for c in [d / f"para-mirar/{toca[e]}", *d.glob(f"fuera*/**/{carreras[toca[e]]['id']}")] if (x := ensenado_en(c, v, {e: lineas[e][2]}).get(e))), {}) for e in deben if lineas[e]}
    nota("a cada cual, las fichas que dice la cadena de la carrera", bool(deben) and all({q: n for q, n in pagan[e].items() if n} == segun.get(e) for e in deben), str({e: sum(x.values()) for e, x in segun.items()}), {e: (segun.get(e), pagan[e]) for e in deben if {q: n for q, n in pagan[e].items() if n} != segun.get(e)})

    # --- 5. En la cadena, quién ha cobrado y cuánto ---
    debe = lambda: {q: sum(c2.columna(resumen(urls, e), "p", i).get(q, 0) for e in pendientes for i in (3, 4) if k.leer("caja", "cobrada(uint32,address)", e, q)) for q in cuentas}
    r.espera("lo cobran quienes enseñaron", lambda: all(k.leer("caja", "cobrada(uint32,address)", e, q) for e in deben for q in pagan[e]), 150)
    # Alguien puede cobrar justo entre que se mira su cartera y se mira qué ha cobrado: si no cuadra, se mira otra vez. Un fallo de verdad no se arregla solo esperando.
    for vez in range(8):
        fin = [e for e in v.pagadas() if e not in antes and e not in pendientes]
        mas = {q: sum(c2.columna(resumen(urls, e), "p", i).get(q, 0) for e in fin for i in (3, 4) if k.leer("caja", "cobrada(uint32,address)", e, q)) for q in cuentas}
        tiene, tocaba = {q: k.leer("moneda", "balanceOf(address)", q) - tenian[q] for q in cuentas}, debe()
        if all(tiene[q] == tocaba[q] + mas[q] for q in cuentas):
            break
        time.sleep(2)
    nota("cada cual tiene en su cartera justo lo que dicen esas cuentas", all(tiene[q] == tocaba[q] + mas[q] for q in cuentas) and all(tiene[q] > 0 for q in quien), "", {q: (tiene[q], tocaba[q] + mas[q]) for q in cuentas})
    for n, q in enumerate(cuentas, 1):
        print(f"        voluntario {n}: {tiene[q] / 1e18:12.2f} monedas de mentira desde el apagón; {sum(p.get(q, 0) for p in pagan.values())} fichas enseñando", flush=True)
    r.espera("rehechas desde cero", lambda: all(rehechas.get(e) == "bien" for e in pendientes), 240, 1) if all(e in v.con_cuentas() for e in pendientes) else None
    acabado.set()
    nota("cualquiera rehace esas semanas desde cero, con dos programas distintos, y da lo mismo que la cadena", all(rehechas.get(e) == "bien" for e in pendientes), str(pendientes), {e: rehechas.get(e) for e in pendientes if rehechas.get(e) != "bien"})
    nota("red.json es el mismo del primer día, y de lo nuestro sigue sin quedar nada", h(fred.read_bytes()) == huella and muerto())
    print(f"\nTiempos (un DIA = {dia} s):")
    for t, que in marcas:
        print(f"  {t:5d} s  {t / dia:5.0f} DIA  {que}")
    r.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "IA de los voluntarios, de mentira", "modelo que se enseña, minúsculo y al azar", f"un DIA de {dia} segundos", "la gente de fuera, que son procesos nuestros"])


AMB = ["OMP_NUM_THREADS=1", f"PYTHONPATH={MEJORA / 'entrenar/pruebas'}"]


def lo_nuestro(d, red, b, dia, arbitra):
    """Tres servidores con los nueve puestos y, aparte, el árbitro, si lo hay. Todo lo suyo está en d/empresa. Devuelve red.json, dónde está, los procesos y los ajustes de la carrera que paga esta red."""
    serv = {}
    for i, (s, p) in enumerate({"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items()):
        x = r.corre([red, "claves", "--id", s, "--datos", d / "empresa" / s, "--puestos", p])
        serv[s] = {"url": f"http://127.0.0.1:{b + i}", "publicas": json.loads(x.stdout), "pais": "ES"}
        r.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    (d / "carrera").mkdir()
    er.modelo(d / "carrera")
    serie = json.loads((MEJORA / "datos/grande/de_serie.json").read_text())["ajustes"]
    aj = {k: ms.AJUSTES[k] for k in serie} | {k: x for k, x in er.AJUSTES.items() if k != "minutos"} | {"equipos_al_empezar": 1, "repasar_cada": 2, "copia_cada": 5, "lr": 3e-6}  # lo de serie es para el modelo grande
    aj |= {k: aj[k] * dia / 3 for k in ("segundos", "silencio")}  # unos diez pasos por semana, dure lo que dure
    ops = [str(o) for o in ["--config", d / "carrera/base/config.json", "--manifiesto", d / "carrera/man.json", "--banco", d / "carrera/banco.jsonl", "--lista", d / "carrera/lista.jsonl", "--azar", h(b"apagon"), "--nombre", "la-del-apagon",
                            "--relevo", json.dumps(er.RELEVO | {"joven": 0}), *[y for n, x in aj.items() for y in ("--" + n.replace("_", "-"), x)]]]
    patron = [json.dumps(json.loads(o) | {"primera": "0x" + "0" * 40}) if o.startswith("{") else o for o in ops]
    subprocess.run([sys.executable, "-m", "enjambre.mesa", "crear", "--carpeta", d / "carrera/patron", *patron, "--minutos", "9"], cwd=MEJORA, check=True, capture_output=True, env=os.environ | {"PYTHONPATH": AMB[1].split("=")[1]})
    receta = ps.ajustes((d / "carrera/patron/mesa.json").read_bytes())["receta"]
    (d / "empresa/mesa.json").write_text(json.dumps({"Python": sys.executable, "Env": AMB, "Disco": 1}))
    R, fred = red_de_empresa(d, red, serv, dia)
    vocabulario = (d / "carrera/base/tokenizer.json").read_bytes()
    (d / "ficheros/vocabulario.json").write_bytes(vocabulario)
    R["perfil"]["ensenar"] = {"parte": 700, "meta": META, "receta": receta, "vocabulario": h(vocabulario)}
    fred.write_text(json.dumps(R, indent=1))
    os.environ |= {"RED_PYTHON": PUESTOS, "RED_MEJORA": str(MEJORA), "RED_CORRECTOR": "diminuto:corregir_a_suertes", "RED_PYTHONPATH": str(MEJORA / "entrenar/pruebas")}
    ps_ = [r.lanza("nuestro-" + s, [red, "servidor", "--red", fred, "--datos", d / "empresa" / s, "--escucha", x["url"].split("//")[1], "--ficheros", d / "ficheros", "--sin-carreras", "--mejoras-solas", "no"], d) for s, x in serv.items()]
    for s, x in serv.items():
        r.espera(f"servidor {s}", lambda: r.get(x["url"] + "/v1/salud") == b"ok", 90)
    if arbitra:
        ps_.append(r.lanza("nuestro-arbitro", [red, "arbitro", "--red", fred, "--datos", d / "empresa/arbitro", "--estado", "20s"], d))
    return R, fred, ps_, ops


def red_de_empresa(d, red, serv, dia):
    """La de sin_empresa.py; con otro DIA, los contratos de la prueba cerrada, que lo admiten."""
    if dia < 12:
        return se.red_de_empresa(d, red, serv, dia)
    corre = r.corre
    r.corre = lambda o, *x, **y: corre([*(("ensayo-cerrado" if z == "local" else z) for z in o), "--dia", dia] if "desplegar" in o else o, *x, **y)
    try:
        R, fred = se.red_de_empresa(d, red, serv)
    finally:
        r.corre = corre
    R["perfil"]["nombre"] = "local"  # todo vive en esta máquina: hay que permitir direcciones internas. El reloj no cambia
    return R, fred


def solo_carteras(d, red, n):
    """Personas con su cartera que no ponen ningún ordenador a trabajar. Devuelve sus cuentas."""
    for i in range(1, n + 1):
        r.corre([red, "cartera", "crear", "--datos", d / f"voluntario{i}", "--sin-contrasena"])
    return [json.loads(r.corre([red, "cartera", "ver", "--datos", d / f"voluntario{i}", "--json"]).stdout)["cuenta"].lower() for i in range(1, n + 1)]


def gente_de_fuera(d, red, fred, b, sola, son, arbitra):
    """Sus puertas, encendidas desde el principio con las carteras de los voluntarios: son las que podrán pedir los puestos. No llevan ninguna mesa, y la segunda tampoco guarda registros: cuando le toque un
    puesto se los tendrá que pedir a la otra. Devuelve sus direcciones."""
    urls = []
    for i, quien in enumerate([range(1, son + 1)] if sola else [range(1, 5), range(5, son + 1)]):
        u = f"http://127.0.0.1:{b + 11 + i}"
        urls.append(ca.puerta(d, red, fred, f"fuera{i + 1}", u, "--cartera", ",".join(str(d / f"voluntario{n}") for n in quien), "--pedir-sillas", *(["--arbitro"] if arbitra else []), "--sin-carreras", "--mejoras-solas", "no",
                              "--anunciar", ca.nombre_local(b + 11 + i), *(["--registros", "no"] if i else [])))
    return urls


def abre(d, red, fred, b, v, nuestro, ops, puesto, e):
    """La mesa de uno de los puestos abre la carrera de una semana, que acaba un DIA antes que ella. Como lo haría cualquiera que lleve un puesto: con «red mesa --abrir»."""
    datos, url = d / f"empresa/mesa{puesto}", f"http://127.0.0.1:{b + 20 + puesto}"
    fin = json.dumps({"hasta": 1000 * (v.gen + (7 * e + 6) * v.dia)})
    nuestro.append(r.lanza(f"nuestra-mesa{puesto}", [red, "mesa", "--abrir", "--red", fred, "--datos", datos, "--url", url, "--puesto", puesto, "--claves", d / "empresa" / "abc"[(puesto - 1) % 3], "--si", "--prueba", d / "empresa/mesa.json",
                                                     "--", *ops, "--azar", h(f"apagon {puesto}".encode()), "--relevo", fin, "--minutos", 7 * v.dia / 60 + 1], d))
    r.espera("nuestra mesa abre la carrera", lambda: r.get(url + "/config"), 90)
    return {"id": json.loads(r.get(url + "/config"))["id"], "url": url, "datos": datos}


def ensena(d, red, fred, n):
    """Un voluntario que además enseña, con la misma cartera, en otro ordenador."""
    dn = d / f"ensena{n}"
    dn.mkdir()
    shutil.copy(d / f"voluntario{n}/cartera.json", dn / "cartera.json")
    (dn / "equipo.json").write_text(json.dumps({"Python": sys.executable, "Env": [*AMB, f"ENJAMBRE_DESDE=127.0.{20 + n}.1"], "Busca": 1.5,
                                               "Args": ["--base", str(d / "carrera/base"), "--filas", "16", "--lote", "8", "--maximo", "24", "--tipo", "f32", "--cpu", "--corrector", "diminuto:corregir_a_suertes"]}))
    return r.lanza(f"ensena{n}", ["nice", "-n", "5", red, "ensena", "--red", fred, "--datos", dn, "--si", "--sin-examen", "--prueba", dn / "equipo.json"], d)  # los exámenes, en nota_sola.py


def carpeta_de(datos):
    """La carrera que lleva una mesa."""
    return next((datos / "mesas").glob("*/mesa.json")).parent


def apuntes_de(datos):
    f = carpeta_de(datos) / "apuntes.jsonl"
    return [ps.eslabon(l) for l in f.read_bytes().split(b"\n")[:-1]] if f.exists() else []


def ensenado_en(carpeta, v, ultimos=None):
    """{semana: {cuenta: fichas}}: lo que dice la cadena de una carrera que enseñó cada cual, contado por el programa de Python, hasta donde llega. `ultimos`: {semana: hasta qué apunte}, y entonces solo esas; las
    que no lleguen hasta ahí no salen."""
    es = [ps.eslabon(l) for l in (carpeta / "apuntes.jsonl").read_bytes().split(b"\n")[:-1]]
    sale = {}
    for e in sorted({v.epoca(x["ms"] / 1000) for x in es if x["paso"]} if ultimos is None else (e for e, u in ultimos.items() if u in {x["id"] for x in es})):
        ini, fin = 1000 * (v.gen + 7 * v.dia * e), 1000 * (v.gen + 7 * v.dia * (e + 1))
        corte = 1000 * (v.gen + 7 * v.dia * (e + 1) + 10 * v.dia)  # los repasos cuentan hasta que se cierra la entrega
        hasta = [x for x in es if x["ms"] < corte]
        try:
            sale[e] = {q: n for q, n in ps.ensenado(carpeta, ultimos[e] if ultimos else hasta[-1]["id"], ini, fin).items() if n}
        except Exception as x:  # noqa: BLE001  de una semana a medias, o sin respuestas aquí, no se sabe
            sale[e] = {"?": str(x)}
    return sale


def apagon(d, nuestro):
    """SIGKILL a la vez a todo lo nuestro, y fuera sus datos y sus llaves. Devuelve la hora."""
    for p in nuestro:
        p.adrede = True
    for p in nuestro:
        os.killpg(p.pid, signal.SIGKILL)
    muerte = time.time()
    for p in nuestro:
        p.wait()
    for _ in range(50):  # el Python de cada mesa es otro proceso, y tardaría un momento en ver que se ha quedado solo
        for x in nuestros(d):
            try:
                os.kill(x, signal.SIGKILL)
            except ProcessLookupError:
                pass
        time.sleep(0.1)
        if not nuestros(d):
            break
    for y in (d / "empresa", d / "ficheros", d / "clave-despliegue", d / "altas.json", d / "contratos.json"):
        shutil.rmtree(y) if y.is_dir() else y.unlink(missing_ok=True)
    return muerte


def mudas(puertos):
    """Una máquina que ya no existe no rechaza a nadie: no contesta. Así son estas: la primera conexión entra y se queda esperando, y las demás ni llegan a entrar."""
    l = []
    for p in puertos:
        s = socket.socket()
        s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        s.bind(("127.0.0.1", p))
        s.listen(0)
        l.append(s)
    return l


class Ajeno(http.server.BaseHTTPRequestHandler):
    """La página de otra persona: dice que sí a todo, y no sabe nada de esta red."""

    def do_GET(self):
        b = b"<html><title>Mi tienda</title>Bienvenido</html>"
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)

    do_POST = do_GET

    def log_message(self, *_):
        pass


def otro_inquilino(puertos):
    """La dirección de una máquina alquilada que se deja se la dan a otro. Que conteste algo no quiere decir que sea de los nuestros."""
    l = [http.server.ThreadingHTTPServer(("127.0.0.1", p), Ajeno) for p in puertos]
    for s in l:
        threading.Thread(target=s.serve_forever, daemon=True).start()
    return l


def contesta(u):
    try:
        return r.get(u + "/v1/salud").strip() == b"ok"
    except OSError:
        return False


def se_reinicia(d, nombre):
    """Un ordenador que se apaga de golpe y vuelve a encenderse con lo mismo."""
    p = next(p for p in r.vivos if p.nombre == nombre and p.poll() is None)
    p.adrede = True
    os.killpg(p.pid, signal.SIGKILL)
    p.wait()
    time.sleep(2)
    return r.lanza(nombre, p.args, d)


def nuestros(d):
    """Los procesos vivos que nombran algo de una carpeta nuestra."""
    vivos = []
    for f in pathlib.Path("/proc").glob("[0-9]*/cmdline"):
        try:
            orden = f.read_bytes().decode(errors="replace").split("\0")
        except OSError:
            continue
        if any(str(d / "empresa") in x for x in orden):
            vivos.append(int(f.parent.name))
    return vivos


def resumen(urls, e):
    """Las cuentas de una semana, de cualquiera de esos puestos. A uno recién ocupado pueden faltarle las de una que se pagó justo entonces."""
    for u in urls if isinstance(urls, list) else [urls]:
        try:
            return r.get(f"{u}/v1/epocas/{e}/resumen").decode()
        except OSError:
            continue
    return ""


def linea_n(urls, e):
    """Lo que dicen de enseñar las cuentas de una semana: [n, carrera, último apunte, nota, mejora, fichas, unidades, puesto que la abrió]. Vacío si no se consiguen."""
    return next((y.split() for y in resumen(urls, e).splitlines() if y.startswith("n ")), [])


def por_ensenar(url, e):
    n = linea_n(url, e)
    return bool(n) and n[1] != "-" and int(n[5]) > 0


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))  # si la paran, que no deje nada en marcha
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
