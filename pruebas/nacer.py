#!/usr/bin/env python3
"""¿Puede nacer una red sin que mande quien la hizo? Los nueve puestos salen de un sorteo público entre gente de fuera. En una sola máquina, con procesos de verdad.

 1. Doce personas se presentan al sorteo, cada una con su cartera y su servidor. También quien no puede entrar: una cuenta de la empresa, quien solo ha trabajado dos semanas y quien no enseña su candidatura.
 2. Se cierra la lista, sale el azar y se sortean. El mismo sorteo, con otro programa escrito aparte, da lo mismo.
 3. Tres de los elegidos no aparecen: entran los suplentes. Nacen los contratos con esos nueve, sin árbitro, sin nadie puesto a dedo para contestar y sin ninguna llave de la empresa.
 4. Los nueve abren su puesto, cada uno con su cartera, y dan la primera señal. Antes de eso, el programa dice que la red no se puede usar.

Un DIA dura 3 segundos. Todo ocurre de verdad menos esto, que se avisa: la cadena es una copia local (anvil), el azar es de prueba, la IA es de mentira, el trabajo de antes del sorteo está escrito a mano
y las «personas de fuera» son procesos nuestros en la misma máquina.

  nacer.py [--red PROGRAMA] [--puertos 8701] [--conservar] [--dir CARPETA]
"""
import argparse, json, pathlib, random, signal, sys, time

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(RAIZ / "pruebas"))
sys.dont_write_bytecode = True
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402

CANDIDATOS, FALTAN = 12, (1, 4, 6)  # y a qué lugares del sorteo no se presenta nadie después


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
    r.fin(d, a.conservar, t0, simulado)


def ficheros(d):
    """La campaña de prueba, como en sin_empresa.py."""
    import hashlib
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
