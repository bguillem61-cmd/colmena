#!/usr/bin/env python3
"""¿Se puede cambiar de modelo sin parar la red y sin que nadie pierda monedas? Con procesos de verdad, sin tocar ninguno.

 1. Tres servidores y cinco voluntarios trabajan con el primer modelo. Uno de los voluntarios inventa lo que entrega.
 2. Los puestos aprueban un segundo modelo, con otros ejercicios. Los voluntarios, el árbitro, quien contesta y el puente de una empresa
    cambian solos. Uno de los voluntarios estaba apagado y vuelve después.
 3. Los puestos aprueban un tercero que hace dos trabajos a la vez, y los puntos de uno valen la mitad.
 4. Los puestos aprueban uno que no cabe en ningún ordenador: los voluntarios lo dicen, paran y no pierden nada.
 En cuanto se cierra cada semana, los dos programas de cuentas la rehacen entera y tienen que coincidir con la cadena.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba y los modelos son de mentira, aunque
distintos: lo que hace uno no le cuadra a otro. Un DIA dura 3 segundos. Los contratos y los programas son los de verdad.

  cambio_modelo.py [--red PROGRAMA] [--puertos 9101] [--conservar] [--dir CARPETA]
"""
import argparse, hashlib, json, pathlib, shutil, signal, sys, threading, time

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas")]
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402

VOLUNTARIOS = 5
h = lambda b: hashlib.sha256(b).hexdigest()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=9101)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    t0 = time.time()
    d = pathlib.Path(a.dir or f"/tmp/cambio-modelo-{int(t0)}")
    d.mkdir(parents=True)
    r.BASE, r.RPC = a.puertos, f"http://127.0.0.1:{a.puertos + 44}"
    red = pathlib.Path(a.red or d / "red").resolve()
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    hora = lambda que: print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)

    # --- 1. La red, con el primer modelo ---
    r.lanza("anvil", [r.ANVIL, "--port", a.puertos + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    serv = {}
    for i, (s, p) in enumerate({"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items()):
        x = r.corre([red, "claves", "--id", s, "--datos", d / s, "--puestos", p])
        serv[s] = {"url": f"http://127.0.0.1:{a.puertos + i}", "publicas": json.loads(x.stdout), "pais": "ES"}
        r.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    R, fred = se.red_de_empresa(d, red, serv)
    # Aquí arbitra el mismo servidor que contesta: los dos comparten una sola IA.
    R["arbitros"] = [serv["a"]["publicas"]["arbitro"]]
    fred.write_text(json.dumps(R))
    k, f, dia, n = c2.Cadena(R), d / "ficheros", R["perfil"]["dia"], R["perfil"]["rondas_turno"]
    for s, v in serv.items():
        r.lanza("servidor-" + s, [red, "servidor", "--red", fred, "--datos", d / s, "--escucha", v["url"].split("//")[1], "--ficheros", f, *(["--arbitro", "--contesta"] if s == "a" else [])], d)
    for s, v in serv.items():
        r.espera(f"servidor {s}", lambda: r.get(v["url"] + "/v1/salud") == b"ok", 90)
    cuentas, nodos = [], []

    def voluntario(i):
        return r.lanza(f"voluntario{i}", [red, "nodo", "--red", fred, "--datos", d / f"voluntario{i}", "--huecos", 1, "--estado", "2s"], d, **({"RED_FALSO_INVENTA": "1"} if i == VOLUNTARIOS - 1 else {}))
    for i in range(VOLUNTARIOS):
        r.corre([red, "cartera", "crear", "--datos", d / f"voluntario{i}", "--sin-contrasena"])
        cuentas.append(json.loads(r.corre([red, "cartera", "ver", "--datos", d / f"voluntario{i}", "--json"]).stdout)["cuenta"].lower())
        nodos.append(voluntario(i))
    tramposa = cuentas[-1]
    r.lanza("puente", [red, "puente", "--red", fred, "--datos", d / "empresa-cliente", "--puerto", r.BASE + 500], d)
    clave = r.espera("puente", lambda: next((x.split("=")[1].strip() for x in (d / "puente.log").read_text().splitlines() if "api_key" in x), None), 60)
    turno = lambda: int((time.time() - c2.GEN_DRAND) // c2.PERIODO + 1) // n
    inicio = lambda t: c2.instante(t * n)
    epoca = lambda t: (inicio(t) - R["contratos"]["genesis"]) // (7 * dia)
    ficha = lambda: json.loads(r.pedir_puente("GET", "/v1/models", clave).read())["data"][0]

    def pregunta(modelo):
        x = json.loads(r.pedir_puente("POST", "/v1/chat/completions", clave, {"model": modelo, "max_tokens": 20, "messages": [{"role": "user", "content": "uno dos tres"}]}).read())
        return x["model"], x["choices"][0]["message"]["content"]
    nombre1 = ficha()["id"]
    r.espera("contesta el primer modelo", lambda: pregunta(nombre1)[1], 90)
    # Según se cierra cada época: los trabajos se borran a los 30 DIA.
    rehechas, trabajos, campana = {}, {}, {}  # época → lo que dice cada programa; época → turno → (recibo, cuenta, puntos); recibo que cobra → su campaña

    def rehacer():
        e = 0
        while True:
            if e >= k.leer("moneda", "proximaEpoca()"):
                time.sleep(1)
                continue
            p, trabajos[e] = R["puestos"][1]["url"], {}
            for x in (y.split() for y in r.get(f"{p}/v1/epocas/{e}/resumen").decode().splitlines()):
                if x[0] == "r":
                    trabajos[e].setdefault(int(x[4]), []).append((x[1], x[3], int(x[5])))
                    if x[5] != "0":
                        campana[x[1]] = json.loads(c2.b64(json.loads(r.get(f"{p}/v1/objetos/{x[1]}"))["c"]))["campana"]
            rehechas[e] = [r.corre(x, mal=True, plazo=600) for x in ([red, "comprobar", "--red", fred, "--epoca", e], [
                sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", fred, "--puesto", R["puestos"][e % 9]["url"], "--epoca", e])]
            e += 1
    threading.Thread(target=rehacer, daemon=True).start()
    primera = r.espera("primer pago", lambda: r.pagadas(k), 420, 1)[0]
    hora(f"la red funciona y ha pagado la época {primera}")

    # --- Lo que hace quien propone un cambio y lo que hacen los dueños de los servidores ---
    yo, permitidas = ["--red", fred, "--datos", d / "persona"], []

    def ejercicios(nombre, cuantos):
        return "".join(json.dumps({"id": f"{nombre}-{i:04d}", "familia": "prueba", "idioma": "es", "enunciado": f"{i} y {nombre}", "corrector": "numero", "parametros": {"valor": i},
                                   "procedencia": {"fuente": "solo para probar la red"}, "nunca_entrenar": True}, ensure_ascii=False) + "\n" for i in range(cuantos)).encode()

    def aprobar(num, modelo, campanas, *mas, memoria=0):
        """Redacta la vigencia num, la permiten los tres servidores, se anuncia y se espera a que esté aprobada. Devuelve su primer turno.
        Se redacta en un momento en el que ese turno caiga a mitad de una época."""
        g = d / f"nueva{num}"
        g.mkdir()
        man = r.manifiesto_falso() | {"prohibidas": [0, 2, 105]}
        man["modelo"] |= {"nombre": modelo, "licencia": "MIT", "sha256": h(modelo.encode()), "archivo": f"falso{num}.gguf"} | ({"memoria": memoria} if memoria else {})
        (g / "manifiesto.json").write_text(json.dumps(man))
        cs, bs = [], []
        for x, cuantos, intentos, largo in campanas:
            cs.append(g / f"campana-{x}.json")
            bs.append(g / f"banco-{x}.jsonl")
            bs[-1].write_bytes(ejercicios(x, cuantos))
            cs[-1].write_text(json.dumps({"v": 1, "nombre": x, "tipo": "intentos", "banco": h(bs[-1].read_bytes()), "n": cuantos, "intentos": intentos, "max_fichas": largo,
                                          "manifiesto": h((g / "manifiesto.json").read_bytes()), "desde": 0}))
        primero = lambda u: next(t for t in range(turno(), turno() + 99) if inicio(t) >= u)
        r.espera("un cambio a mitad de época", lambda: all(epoca(t - 1) == epoca(t) == epoca(t + 1) for t in (primero(time.time() + (5 + 9) * dia + x) for x in (-2, 1))), 60, 0.1)
        r.corre([red, "silla", "accion", "redactar", "vigencia", *yo, "--campana", ",".join(map(str, cs)), "--banco", ",".join(map(str, bs)), "--manifiesto", g / "manifiesto.json",
                 "--direccion", f"http://127.0.0.1:{a.puertos + 45}/{num}", "--motivo", f"Prueba {num}", "--dias", 5, "--salida", d / f"vigencia-{num}", *mas])
        shutil.copytree(d / f"vigencia-{num}/publicar", d / "publico" / str(num))
        accion = d / f"vigencia-{num}/accion.json"
        permitidas.append(json.loads(accion.read_text()))
        for s in serv:
            (d / s / "decisiones.json").write_text(json.dumps({"permitidas": permitidas}))
        r.espera("firman los nueve", lambda: len(json.loads(r.corre([red, "silla", "accion", "ver", accion, *yo, "--json"]).stdout)["acciones"][0]["firman"]) >= 6, 60)
        r.corre([red, "silla", "accion", "enviar", accion, *yo, "--paga", d / "clave-despliegue", "--si"])
        r.espera(f"vigencia {num} aprobada", lambda: k.aprobado(f"rv1/vigencia/{num}"), 90)
        desde = json.loads((d / f"vigencia-{num}/publicar/vigencia-{num}.json").read_text())["desde"]
        hora(f"vigencia {num} aprobada: empieza en el turno {desde}, dentro de {inicio(desde) - time.time():.0f} s")
        return desde
    (d / "publico").mkdir()
    r.lanza("publico", [sys.executable, "-m", "http.server", a.puertos + 45, "--bind", "127.0.0.1", "--directory", d / "publico"], d)
    lee = lambda x: (d / f"{x}.log").read_text()
    turno_en = lambda t: r.espera(f"turno {t}", lambda: turno() >= t, max(60, inicio(t) - time.time() + 30), 0.2)

    # --- 2. Otro modelo ---
    d1 = aprobar(1, "Segundo", [("segunda", 120, 3, 80)])
    r.espera("bajan ya el nuevo", lambda: all("la red va a usar otra IA" in lee(f"voluntario{i}") for i in range(VOLUNTARIOS)), 30)
    r.espera("el servidor que contesta lo ensaya", lambda: h((d / "nueva1/manifiesto.json").read_bytes())[:12] in lee("servidor-a"), 30)
    r.paso("los voluntarios se preparan y el servidor lo ensaya antes de que empiece", time.time() < inicio(d1), "antes", f"{time.time() - inicio(d1):.0f} s después")
    r.paso("mientras, sigue contestando el de ahora", ficha()["id"] == pregunta(nombre1)[0] == nombre1, nombre1, ficha())
    nodos[2].adrede = True
    r.para(nodos[2])  # este se lo pierde
    turno_en(d1)
    r.espera("cambian solos los que están encendidos", lambda: all("la red usa ya otra IA" in lee(f"voluntario{i}") for i in range(VOLUNTARIOS) if i != 2), 30)
    r.espera("cambia quien contesta", lambda: "la red usa ya otra IA" in lee("servidor-a"), 60)
    nodos[2] = voluntario(2)
    r.espera("el puente anuncia el nuevo", lambda: ficha()["id"] == "segundo" and ficha()["red"]["manifiesto"] == h((d / "nueva1/manifiesto.json").read_bytes()), 30)
    x, y = r.espera("contesta el segundo modelo", lambda: pregunta("segundo"), 60), pregunta(nombre1)
    r.paso("quien tenía puesto el nombre del modelo de antes sigue teniendo respuesta, y ve cuál le contesta", x[0] == y[0] == "segundo" and x[1] and y[1], "segundo, dos veces", (x, y))
    dicen = {s: json.loads(r.get(v["url"] + "/v1/red"))["modelo"] for s, v in serv.items()}
    r.paso("las tres puertas dicen con qué modelo se contesta y dan su manifiesto", set(dicen.values()) == {h((d / "nueva1/manifiesto.json").read_bytes())} and
           all(h(r.get(f"{v['url']}/v1/ficheros/{dicen[s]}")) == dicen[s] for s, v in serv.items()), "el segundo", dicen)
    hora("todos trabajan con el segundo modelo")

    # --- 3. Dos trabajos a la vez ---
    d2 = aprobar(2, "Tercero", [("larga", 90, 2, 96), ("corta", 60, 1, 64)], "--factor", "1000,500")
    turno_en(d2 + 5)
    hora("todos trabajan con el tercero, en dos cosas")

    # --- 4. Uno que no cabe ---
    d3 = aprobar(3, "Enorme", [("imposible", 50, 2, 96)], memoria=1 << 50)
    r.espera("lo dicen antes de que empiece", lambda: all("no cabe aquí" in lee(f"voluntario{i}") for i in range(VOLUNTARIOS)), 30)
    r.paso("cada voluntario avisa con tiempo de que el modelo nuevo no le cabe", time.time() < inicio(d3), "antes", f"{time.time() - inicio(d3):.0f} s después")
    turno_en(d3 + 1)
    r.espera("dejan de trabajar y lo dicen", lambda: all("Enorme, y no cabe aquí" in [x for x in lee(f"voluntario{i}").splitlines() if "Entregado hoy" in x][-1] for i in range(VOLUNTARIOS)), 30)
    r.paso("ningún programa se ha cerrado", all(p.poll() is None for p in nodos), "todos en marcha", [p.poll() for p in nodos])
    hora("los voluntarios han parado")

    # --- Todo lo trabajado se paga ---
    ult = epoca(d3)
    r.espera(f"se cierra la época {ult + 1}", lambda: k.leer("moneda", "proximaEpoca()") > ult + 1, 45 * dia + 7 * dia + 240, 1)
    r.espera("rehacer la última época", lambda: ult + 1 in rehechas, 120)
    hecho = {e: trabajos[e] for e in range(ult + 2)}
    recibos = lambda desde, hasta: [y for t in hecho.values() for u, l in t.items() if desde <= u < hasta for y in l]
    etapas = {"el primero": (0, d1), "el segundo": (d1, d2), "el tercero": (d2, d3)}
    cobran = {m: {c for _, c, p in recibos(*x) if p} for m, x in etapas.items()}
    r.paso("los cuatro voluntarios honrados cobran por lo hecho con cada modelo", all(cobran[m] == set(cuentas[:-1]) for m in etapas), "los cuatro, con los tres", {m: len(x) for m, x in cobran.items()})
    r.paso("quien inventa no cobra con ninguno", tramposa not in set().union(*cobran.values()) and any(c == tramposa for _, c, _ in recibos(d2, d3)), "nada, aunque entrega", cobran)
    r.paso("con uno que no cabe nadie entrega nada", not recibos(d3, 1 << 40), "ningún recibo", recibos(d3, 1 << 40))
    ultimos = {m: [p for _, c, p in recibos(b - 1, b) if c != tramposa] for m, (_, b) in etapas.items()}
    r.paso("se cobra también lo del último turno con cada modelo, que se repasa cuando ya vale otro", all(l and any(l) for l in ultimos.values()), "puntos en los tres", ultimos)
    mezcla = [e for e, t in hecho.items() for b in (d1, d2) if any(p for u, l in t.items() if u < b for *_, p in l) and any(p for u, l in t.items() if u >= b for *_, p in l)]
    r.paso("hay semanas pagadas con dos modelos dentro", len(mezcla) >= 1, "al menos una", mezcla)
    sha = {h((d / f"nueva2/campana-{x}.json").read_bytes()): x for x in ("larga", "corta")}
    juntas = {e: {sha[campana[i]] for u, l in t.items() if d2 <= u < d3 for i, _, p in l if p} for e, t in hecho.items()}
    r.paso("una misma semana paga los dos trabajos", any(len(x) == 2 for x in juntas.values()), "larga y corta", juntas)

    # --- Las cuentas, con los dos programas ---
    todas, mal = r.pagadas(k), {}
    for e in range(ult + 2):
        x, y = rehechas[e]
        if x.returncode or y.returncode:
            mal[e] = (x.stdout[-300:] + x.stderr[-300:], y.stdout[-300:] + y.stderr[-300:])
        elif e in mezcla:
            r.paso(f"en la época {e}, la de los dos modelos, el segundo programa ha usado los dos", "y después con" in y.stdout, "dos", y.stdout[-200:])
    r.paso("los dos programas de cuentas coinciden con la cadena en todas las semanas", not mal and len(todas) >= 4, f"las {ult + 2}", mal or todas)
    falta = {i: k.leer("caja", "ganado(address)", c) for i, c in enumerate(cuentas)}
    r.paso("cada voluntario honrado tiene sus monedas y quien inventa no tiene ninguna", all(falta[i] for i in range(VOLUNTARIOS - 1)) and not falta[VOLUNTARIOS - 1], "los cuatro", falta)
    log = lee("servidor-a")
    r.paso("el servidor que contesta y arbitra ha usado los cuatro modelos, de uno en uno", len({x.split("manifiesto=")[1].split()[0] for x in log.splitlines() if "la IA está en marcha" in x}) == 4 and
           "imposible" not in log and "lo dejo sin comprobar" not in log, "cuatro", [x[-90:] for x in log.splitlines() if "la IA está en marcha" in x or "lo dejo sin comprobar" in x])
    r.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "modelos de mentira", "un DIA de 3 segundos"])


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
