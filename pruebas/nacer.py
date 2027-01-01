#!/usr/bin/env python3
"""¿Puede nacer una red sin que mande quien la hizo? Los nueve puestos salen de un sorteo público entre gente de fuera. En una sola máquina, con procesos de verdad.

 1. Doce personas se presentan al sorteo, cada una con su cartera y su servidor. También quien no puede entrar: una cuenta de la empresa, quien solo ha trabajado dos semanas y quien no enseña su candidatura.
 2. Se cierra la lista, sale el azar y se sortean. El mismo sorteo, con otro programa escrito aparte, da lo mismo.
 3. Tres de los elegidos no aparecen: entran los suplentes. Nacen los contratos con esos nueve, sin árbitro, sin nadie puesto a dedo para contestar y sin ninguna llave de la empresa.
 4. Los nueve abren su puesto, cada uno con su cartera, y dan la primera señal. Antes de eso, el programa dice que la red no se puede usar.
 5. Cinco de los que entraron en el sorteo ayudan con su ordenador. No hay ningún árbitro, y es la primera semana: se repasan unos a otros porque la red nace sabiendo lo que ya habían hecho.
 6. Cuando se puede pagar, seis de los nueve se ponen de acuerdo y publican un pago falso, con sus seis firmas buenas. Los otros tres lo paran solos.
 7. Se paga la primera semana, la de verdad. Dos programas distintos rehacen las cuentas y dan lo mismo.

Un DIA dura 3 segundos. Todo ocurre de verdad menos esto, que se avisa: la cadena es una copia local (anvil), el azar es de prueba, la IA es de mentira, el trabajo de antes del sorteo está escrito a mano
y las «personas de fuera» son procesos nuestros en la misma máquina.

  nacer.py [--red PROGRAMA] [--puertos 8701] [--conservar] [--dir CARPETA]
"""
import argparse, hashlib, json, pathlib, random, shutil, signal, sys, time

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(RAIZ / "pruebas"))
sys.dont_write_bytecode = True
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402

CANDIDATOS, FALTAN = 12, (1, 4, 6)  # y a qué lugares del sorteo no se presenta nadie después
AYUDAN = 5


class Persona:
    """Una cartera y un servidor."""

    def __init__(s, d, red, nombre, puerto):
        s.d, s.red, s.nombre, s.dir, s.url = d, red, nombre, d / nombre, f"http://127.0.0.1:{puerto}"
        s.cartera = s.dir / "carteras/mia"
        r.corre([red, "cartera", "crear", "--datos", s.cartera, "--sin-contrasena"])
        s.cuenta = json.loads(r.corre([red, "cartera", "ver", "--datos", s.cartera, "--json"]).stdout)["cuenta"].lower()
        s.p = None

    def lanza(s, que, *orden):
        s.para()
        s.p = r.lanza(f"{s.nombre}-{que}", [s.red, *orden, "--escucha", s.url.split("//")[1]], s.d)

    def para(s, señal=signal.SIGTERM):
        if s.p:
            s.p.adrede = True
            r.para(s.p, señal)
            s.p = None

    def se_presenta(s, regla):
        s.lanza("espera", "silla", "presentarse", "--regla", regla, "--url", s.url, "--datos", s.cartera, "--servir")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=8701)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    base = a.puertos
    r.BASE, r.RPC = base, f"http://127.0.0.1:{base + 44}"
    t0 = time.time()
    d = pathlib.Path(a.dir or f"/tmp/nacer-{int(t0)}")
    d.mkdir(parents=True)
    simulado = ["cadena local", "azar de prueba", "IA de mentira", "el trabajo de antes del sorteo está escrito a mano", "las personas de fuera son procesos nuestros"]
    print("SIMULACIÓN en una sola máquina. No es de verdad: " + ", ".join(simulado) + ".", flush=True)
    red = pathlib.Path(a.red or d / "red")
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    r.lanza("anvil", [r.ANVIL, "--port", base + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)

    # --- 1. Se presentan ---
    gente = [Persona(d, red, f"persona{i + 1}", base + i) for i in range(CANDIDATOS)]
    empresa, dos, muda = (Persona(d, red, n, base + CANDIDATOS + i) for i, n in enumerate(("de-la-empresa", "dos-semanas", "sin-servidor")))
    dia, azar, ahora = 1, random.Random(5), int(time.time())
    corte = ahora + 20
    (d / "regla.json").write_text(json.dumps({"v": 1, "perfil": "local", "desde": corte - 4 * 7 * dia, "corte": corte, "dia": dia, "semanas": 3, "abren": [], "excluidas": [empresa.cuenta], "azar": "falso:nacer"}, indent=1))
    trabajan = {p.cuenta: azar.randrange(10**6, 9 * 10**6) for p in [*gente, empresa, dos, muda]}
    semanas = [{c: n // 4 for c, n in trabajan.items() if c != dos.cuenta or w < 2} for w in range(4)]
    (d / "unidades.json").write_text(json.dumps({"v": 1, "semanas": semanas, "repasos": {c: 2 for c in trabajan}}))
    todos = [*gente, empresa, dos, muda]
    for p in todos:
        p.se_presenta(d / "regla.json")
    for p in todos:
        r.espera(p.nombre, lambda: json.loads(r.get(p.url + "/v1/nacer"))["candidatura"]["f"], 30)
    muda.para()
    print(f"  quince se han presentado a los {time.time() - t0:.0f} s", flush=True)

    # --- 2. El sorteo ---
    s = d / "sorteo"
    sortear = [red, "silla", "sorteo", "--regla", d / "regla.json", "--unidades", d / "unidades.json", "--candidaturas", ",".join([p.url for p in todos if p is not muda] + [str(muda.cartera / "nacer.json")]), "--salida", s]
    x = r.corre(sortear, mal=True)
    r.paso("antes del cierre no se puede sortear", x.returncode == 1 and "todavía no" in x.stderr or time.time() >= corte, "que se niegue", x.stdout + x.stderr)
    time.sleep(max(0, corte - time.time() + .5))
    x = r.corre(sortear)
    n = json.loads((s / "nacimiento.json").read_text())
    r.paso("entran los doce de fuera y nadie más", {c["cuenta"] for c in n["datos"]["candidatos"]} == {p.cuenta for p in gente}, "los doce", x.stdout)
    por = {f["cuenta"]: f["por"] for f in n["datos"]["fuera"]}
    r.paso("quedan fuera la cuenta de la empresa, quien trabajó dos semanas y quien no enseña su candidatura, y se dice por qué",
           "empresa" in por.get(empresa.cuenta, "") and "2 semanas" in por.get(dos.cuenta, "") and "no contesta" in por.get(muda.cuenta, "") and len(por) == 3, "los tres, con su motivo", por)
    y = r.corre([sys.executable, "-B", RAIZ / "pruebas/sorteo2.py", s], mal=True)
    r.paso("otro programa, escrito aparte, saca los mismos nueve", y.returncode == 0 and y.stdout == (s / "asientos.txt").read_text(), (s / "asientos.txt").read_text(), y.stdout + y.stderr)
    antes = (s / "nacimiento.json").read_bytes()
    r.corre([red, "silla", "sorteo", "--salida", s])
    r.paso("repetirlo da el mismo fichero, byte a byte", (s / "nacimiento.json").read_bytes() == antes, "igual", "distinto")
    for p in (empresa, dos):
        p.para()

    # --- 3. Tres no aparecen, y nacen los contratos ---
    de = {p.cuenta: p for p in gente}
    ausentes = [de[n["orden"][i]] for i in FALTAN]
    for p in gente:
        if p not in ausentes:
            r.corre([red, "silla", "aceptar", "--nacimiento", s / "nacimiento.json", "--datos", p.cartera, "--si"])
    ausentes[0].para()  # uno apaga el servidor; otro acepta un sorteo distinto; el tercero no dice nada
    otro = d / "otro-sorteo"
    otro.mkdir()
    (otro / "lista.json").write_bytes((s / "lista.json").read_bytes().replace(b'"falso:nacer"', b'"falso:otro"'))
    r.corre([red, "silla", "sorteo", "--salida", otro])
    r.corre([red, "silla", "aceptar", "--nacimiento", otro / "nacimiento.json", "--datos", ausentes[1].cartera, "--si"])
    x = r.corre([red, "silla", "aceptar", "--nacimiento", s / "nacimiento.json", "--datos", dos.cartera, "--si"], mal=True)
    r.paso("quien no salió en el sorteo no puede aceptar ningún puesto", x.returncode == 1 and "quedó fuera" in x.stderr, "que se niegue", x.stdout + x.stderr)

    f = ficheros(d)
    (d / "clave-despliegue").write_text(r.CLAVE_ANVIL)
    (d / "clave-despliegue").chmod(0o600)
    dueña = "0x" + r.secrets.token_hex(20)
    nacer = [red, "desplegar", "--perfil", "local", "--cerrada-dias", 365, "--rpc", r.RPC, "--clave-fichero", d / "clave-despliegue", "--empresa", dueña, "--aceptan", s,
             "--trabajo", ",".join(str(f / x) for x in ("manifiesto.json", "campana.json", "banco.jsonl")), "--empieza-en", 25, "--salida", d / "red.json", "--si"]
    x = r.corre(nacer, 180)
    fred = d / "red.json"
    R = json.loads(fred.read_text())
    sentados = [c for i, c in enumerate(n["orden"]) if i not in FALTAN][:9]
    r.paso("se sientan los nueve primeros que han aceptado, con los suplentes en el sitio de los que faltan", [p["dir"] for p in R["puestos"]] == sentados, sentados, x.stdout)
    r.paso("en red.json no manda nadie más: ni árbitros ni quien conteste, y las puertas son las suyas", R["arbitros"] == R["contestadores"] == [] and R["puertas"] == [de[c].url for c in sentados] and
           set(R["cuentas_empresa"]) == {dueña, empresa.cuenta} and not set(R["cuentas_empresa"]) & set(sentados), "nadie", {k: R[k] for k in ("arbitros", "contestadores", "puertas", "cuentas_empresa")})
    k = c2.Cadena(R)
    r.paso("el contrato tiene a esos nueve, y nace cerrado como el definitivo", se.titulares(k) == sentados and R["contratos"]["apertura_maxima"] == R["contratos"]["genesis"] + 365 * R["perfil"]["dia"], sentados, se.titulares(k))

    # --- 4. Los nueve están ---
    x = r.corre([red, "desplegar", "--comprobar-presencia", fred], mal=True)
    r.paso("recién creada, el programa dice que no se use: no ha dado señal ninguno", x.returncode == 1 and "faltan 9 de los nueve" in x.stderr, "faltan 9", x.stdout + x.stderr)
    puestos = [de[c] for c in sentados]
    for p in puestos:
        r.rpc("anvil_setBalance", p.cuenta, hex(10**17))  # cada uno paga lo suyo
        p.lanza("servidor", "servidor", "--red", fred, "--datos", p.dir, "--ficheros", s / "ficheros", "--responsable", p.nombre)
    r.espera("los nueve dan señal", lambda: r.corre([red, "desplegar", "--comprobar-presencia", fred], mal=True).returncode == 0, 90, 1)
    r.paso("los nueve abren su puesto con su cartera y dan la primera señal antes de que empiece la red", time.time() < R["contratos"]["genesis"], "antes del comienzo", f"{time.time() - R['contratos']['genesis']:.0f} s después")
    e = r.espera("los nueve, en línea", lambda: (lambda e: e if all(x["en_linea"] for x in e["puestos"]) else None)(json.loads(r.get(puestos[0].url + "/v1/estado"))), 60)
    r.paso("la página Estado dice que ninguno de los nueve es de la empresa", e["control"]["puestos_ajenos"] == 9 and not any(x["empresa"] for x in e["puestos"]), 9, e["control"])
    x = json.loads(r.corre([red, "silla", "ver", "--red", fred, "--datos", puestos[0].cartera, "--json"]).stdout)
    r.paso("«red silla ver» dice lo mismo", x["ajenas"] == 9, 9, x["ajenas"])

    # --- 5. Ayudan cinco de los del sorteo ---
    hecho = {c["cuenta"]: c["unidades"] for c in n["datos"]["candidatos"]}
    b = (s / "ficheros/historia.json").read_bytes()
    r.paso("la red nace con lo que hizo cada uno de los doce, escrito de una sola forma", b == json.dumps({"v": 1, "puntos": dict(sorted(hecho.items()))}, separators=(",", ":")).encode() and
           R["historia"] == hashlib.sha256(b).hexdigest(), "justo lo del sorteo", b)
    ayudan = [de[c] for c in n["orden"][-AYUDAN:]]  # a unos les ha tocado puesto y a otros no
    for p in ayudan:
        shutil.copytree(p.cartera, p.dir / "ayuda", ignore=lambda *_: ["nacer.json"])
        r.lanza(f"{p.nombre}-ayuda", [red, "nodo", "--red", fred, "--datos", p.dir / "ayuda", "--huecos", 1, "--estado", "0"], d)
    gen, dia = R["contratos"]["genesis"], R["perfil"]["dia"]
    print(f"  cinco ordenadores voluntarios encendidos a los {time.time() - t0:.0f} s; la red empieza dentro de {gen - time.time():.0f}", flush=True)

    # --- 6. Seis de los nueve quieren pagarse a sí mismos ---
    malos, buenos = puestos[:6], puestos[6:]
    time.sleep(max(0, gen + 36 * dia - time.time()))
    for p in malos:  # sus servidores ya no son los nuestros
        p.para(signal.SIGKILL)
    time.sleep(max(0, gen + 37 * dia + 1 - time.time()))
    monedas, id_ = pago_falso(d, k, red, fred, malos)
    r.paso("con seis firmas de verdad, la cadena admite que se publique un pago falso", k.leer("liquidador", "vetos(uint32)", 0) == 0 and id_, "publicado", id_)
    r.espera("lo paran", lambda: k.leer("liquidador", "vetos(uint32)", 0) == 1, 4 * dia + 20, .3)
    r.paso("los otros tres lo paran sin que nadie se lo pida, y no se crea ni una moneda", k.leer("moneda", "acunado()") == 0 and not k.raiz(0), "0 monedas", (k.leer("moneda", "acunado()"), k.raiz(0)))

    # --- 7. Se paga la primera semana ---
    for p in malos:
        p.lanza("servidor", "servidor", "--red", fred, "--datos", p.dir, "--ficheros", s / "ficheros", "--responsable", p.nombre)
    r.espera("se paga la primera semana", lambda: k.raiz(0), 60 * dia, 1)
    t = r.get(R["puestos"][7]["url"] + "/v1/epocas/0/resumen").decode()
    lin = [x.split() for x in t.splitlines()]
    cobran = {x[1]: int(x[2]) for x in lin if x[0] == "p"}
    r.paso("cobran quienes ayudaron, y nadie más: ni quien publicó el pago falso", set(cobran) == {p.cuenta for p in ayudan} and all(cobran.values()) and c2.raiz_de(t) == k.raiz(0), {p.cuenta for p in ayudan}, cobran)
    repasos = sum(x[0] == "d" and x[5] != "0" for x in lin)
    r.paso("sin ningún árbitro: en la primera semana los trabajos los han repasado otros voluntarios, y también cobran por eso", " ref=h" in t.splitlines()[0] and repasos and
           not R["arbitros"], "ref=h y algún repaso", (t.splitlines()[0], repasos))
    for que, orden in (("el programa", [red, "comprobar", "--red", fred, "--epoca", 0]), ("otro programa, escrito aparte,", [sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", fred, "--puesto", R["puestos"][8]["url"], "--epoca", 0])):
        x = r.corre(orden, 180, mal=True)
        r.paso(f"{que} rehace esas cuentas y le sale lo mismo que se ha pagado", x.returncode == 0, "lo mismo", x.stdout[-900:] + x.stderr[-500:])

    # Para el sorteo de otra red, los repasos que hizo bien cada uno salen de lo pagado en esta.
    hechos = {}
    for x in lin:
        if x[0] == "d" and x[5] != "0":
            hechos[x[3]] = hechos.get(x[3], 0) + 1
    ahora = int(time.time())
    (d / "regla2.json").write_text(json.dumps({"v": 1, "perfil": "local", "desde": ahora - 7, "corte": ahora, "dia": 1, "semanas": 1, "abren": [], "excluidas": [], "azar": "falso:otro"}))
    (d / "unidades2.json").write_text(json.dumps({"v": 1, "semanas": [{p.cuenta: 5 for p in gente}], "repasos": {}}))
    (d / "nadie").mkdir()
    x = r.corre([red, "silla", "sorteo", "--regla", d / "regla2.json", "--unidades", d / "unidades2.json", "--ensayo", fred, "--candidaturas", d / "nadie", "--salida", d / "sorteo2"], mal=True)
    f = d / "sorteo2/unidades.json"
    r.paso("para el sorteo de la red siguiente, los repasos de cada uno se leen de las semanas pagadas en esta", f.exists() and json.loads(f.read_text())["repasos"] == hechos, hechos, x.stdout + x.stderr)
    # Y si las reglas dicen que el trabajo sale de esta red, sale todo de ahí: no hace falta ningún otro fichero.
    (d / "regla3.json").write_text(json.dumps({"v": 1, "perfil": "local", "desde": gen, "corte": gen + 7 * dia, "dia": dia, "semanas": 1, "abren": [], "excluidas": [], "azar": "falso:tres", "ensayo": R["contratos"]["liquidador"].lower(), "espera": 34 * dia}))
    time.sleep(2 * dia)
    x = r.corre([red, "silla", "sorteo", "--regla", d / "regla3.json", "--ensayo", fred, "--candidaturas", d / "nadie", "--salida", d / "sorteo3"], mal=True)
    f = d / "sorteo3/unidades.json"
    y = r.corre([sys.executable, "-B", RAIZ / "pruebas/sorteo2.py", d / "sorteo3", "--ensayo", fred], mal=True)
    r.paso("si las reglas nombran esta red, el trabajo entero sale de sus semanas pagadas, y otro programa saca lo mismo", f.exists() and json.loads(f.read_text()) == {"v": 1, "semanas": [{}], "repasos": hechos} and y.returncode == 0, hechos, x.stderr + y.stderr)
    r.fin(d, a.conservar, t0, simulado)


def pago_falso(d, k, red, fred, malos):
    """Seis de los nueve puestos firman y publican unas cuentas en las que todo es para ellos. Devuelve lo que se llevarían y el identificador de esas cuentas, si la cadena las ha admitido."""
    prem = d / "premios"  # con él se sacan las llaves de sus carteras, como las sacaría cada dueño de la suya
    r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-o", prem, "./cmd/premios"], 900)
    (d / "malos").mkdir()
    r.corre([prem, "unirse", fred, d / "malos", ",".join(str(p.cartera) for p in malos)])
    llaves = json.loads(next((d / "malos").glob("*.json")).read_text())["llaves_puestos"]
    palabra = lambda x: x.to_bytes(32, "big") if isinstance(x, int) else x
    u = k.leer("moneda", "presupuesto(uint256)", 0)
    pagos = [c2.hoja(0, p.cuenta, 17 * u // 6, 0) for p in malos]
    informe = b"".join(map(palabra, (0, u, 0, bytes.fromhex(c2.raiz(pagos)[2:]), hashlib.sha256(b"cuentas inventadas").digest(), 0)))
    tipo = b"(uint32,uint256,uint256,bytes32,bytes32,bool)"
    que = bytes.fromhex(k.pedir("eth_call", {"to": k.c["liquidador"], "data": "0x" + (c2.keccak(b"resumenInforme(" + tipo + b")")[:4] + informe).hex()}, "latest")[2:])
    firmas = [firma(int(x, 16), que) if x else b"" for x in llaves]
    trozos = [palabra(len(f)) + f.ljust(-(-len(f) // 32) * 32, b"\0") for f in firmas]
    sitios = [32 * 9 + sum(map(len, trozos[:i])) for i in range(9)]
    datos = c2.keccak(b"publicar(" + tipo + b",bytes[])")[:4] + informe + palabra(7 * 32) + palabra(9) + b"".join(map(palabra, sitios)) + b"".join(trozos)
    tx = r.rpc("eth_sendTransaction", {"from": r.rpc("eth_accounts")[-1], "to": k.c["liquidador"], "data": "0x" + datos.hex(), "gas": hex(3_000_000)})
    x = r.espera("el pago falso entra en un bloque", lambda: r.rpc("eth_getTransactionReceipt", tx), 20, .3)
    return 17 * u, x["status"] == "0x1" and que.hex()


def firma(clave, que):
    """La firma de una llave de prueba sobre 32 bytes, como la quiere el contrato."""
    n = int.from_bytes(hashlib.sha256(clave.to_bytes(32, "big") + que).digest(), "big") % c2.N
    x, y = c2.dos_por(n, c2.G, 0, c2.G)
    s, v = pow(n, -1, c2.N) * (int.from_bytes(que, "big") + x % c2.N * clave) % c2.N, y & 1
    if s > c2.N // 2:
        s, v = c2.N - s, v ^ 1
    return (x % c2.N).to_bytes(32, "big") + s.to_bytes(32, "big") + bytes([27 + v])


def ficheros(d):
    """La campaña de prueba, como en sin_empresa.py."""
    f = d / "trabajo"
    f.mkdir()
    h = lambda b: hashlib.sha256(b).hexdigest()
    banco = "".join(json.dumps({"id": f"prueba-{i:04d}", "familia": "prueba", "idioma": "es", "enunciado": f"{i} + {i + 3}", "corrector": "numero", "parametros": {"valor": 2 * i + 3},
                                "procedencia": {"fuente": "solo para probar la red"}, "nunca_entrenar": True}, ensure_ascii=False) + "\n" for i in range(200)).encode()
    man = json.dumps(r.manifiesto_falso()).encode()
    (f / "banco.jsonl").write_bytes(banco)
    (f / "manifiesto.json").write_bytes(man)
    (f / "campana.json").write_text(json.dumps({"v": 1, "nombre": "prueba local", "tipo": "intentos", "banco": h(banco), "n": 200, "intentos": 2, "max_fichas": 96, "manifiesto": h(man), "desde": 0}))
    return f


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
