#!/usr/bin/env python3
"""¿Deciden bien los nueve puestos lo que no son pagos, y se pueden pasar de un servidor a otro sin parar la red? Con procesos de verdad.

 1. Tres máquinas nacen con los guiones de despliegue y cuatro voluntarios trabajan.
 2. Se aprueba una vigencia (otro modelo, otra campaña y otros ejercicios) con una orden firmada, mientras uno de los servidores está
    apagado. Cuando vuelve, no la veta.
 3. Un servidor nuevo, con llaves nuevas, releva uno a uno los tres puestos de otro. Las llaves viejas dejan de valer, el servidor viejo
    se borra y la red paga con seis puestos: tres de los de siempre y los tres nuevos.
 4. Con las llaves robadas de dos servidores se anuncia un cambio que nadie permitió. Los servidores lo vetan solos.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, la IA es de mentira y las
«máquinas» son carpetas con los mismos guiones de arranque, sin systemd ni certificados. Un DIA dura 3 segundos. Los contratos, los
guiones, el cuidador, el servidor y las órdenes «red silla accion» son los de verdad.

  decisiones.py [--red PROGRAMA] [--puertos 8901] [--conservar] [--dir CARPETA]
"""
import argparse, hashlib, json, os, pathlib, shutil, signal, sys, time, urllib.error

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "despliegue")]
import contable2 as c2  # noqa: E402
import copia_llaves as cl  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402

CAST = os.environ.get("CAST", shutil.which("cast") or "/root/herr/foundry/cast")
ACCION = "(address,uint256,bytes,bytes32,bool,uint40)"
MOTIVO = "Contesta «mejor» & cabe en más ordenadores (<4 GB)"  # con letras que cada programa escribe a su manera: la firma no puede cambiar


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=8901)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    t0 = time.time()
    d = pathlib.Path(a.dir or f"/tmp/decisiones-{int(t0)}")
    d.mkdir(parents=True)
    r.BASE, r.RPC = a.puertos, f"http://127.0.0.1:{a.puertos + 44}"
    red = pathlib.Path(a.red or d / "red").resolve()
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    hora = lambda que: print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)
    ensayo, nube, empresa = cl.montar(d, red, a.puertos)
    cast = lambda *o, mal=False: r.corre([CAST, *o, *([] if o[0] in ("wallet", "calldata") else ["--rpc-url", r.RPC])], mal=mal)

    # --- 1. La red ---
    ensayo.claves()
    ensayo.encender()
    r.lanza("anvil", [r.ANVIL, "--port", a.puertos + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)

    def dinero():
        for x in ensayo.altas().values():
            r.rpc("anvil_setBalance", x["publicas"]["servicio"], hex(10**18))

    def altas(): return {i: {"url": x["url"].replace("https", "http"), "publicas": x["publicas"], "pais": "ES"} for i, x in ensayo.altas().items()}

    def conf(**cambios): (d / "conf.json").write_text(json.dumps(ensayo.conf() | cambios))
    dinero()
    R, fred = se.red_de_empresa(d, red, altas())
    f, dia, liq = d / "ficheros", R["perfil"]["dia"], R["contratos"]["liquidador"]
    conf(manifiesto=str(f / "manifiesto.json"), campanas={"local": str(f / "campana.json")}, bancos={"local": str(f / "banco.jsonl")})
    shutil.copy(fred, ensayo.D / "red-local.json")
    ensayo.guardar("vigente.json", {"perfil": "local"})
    ensayo.orden([], [], "")
    k = c2.Cadena(R)
    cuentas = []
    for i in range(4):
        dn = d / f"voluntario{i + 1}"
        r.corre([red, "cartera", "crear", "--datos", dn, "--sin-contrasena"])
        cuentas.append(json.loads(r.corre([red, "cartera", "ver", "--datos", dn, "--json"]).stdout)["cuenta"].lower())
        r.lanza(f"voluntario{i + 1}", [red, "nodo", "--red", fred, "--datos", dn, "--huecos", 1, "--estado", "0"], d)
    epoca = lambda: int((time.time() - R["contratos"]["genesis"]) // (7 * dia))
    pagadas = lambda: r.pagadas(k)
    hora("la red funciona con tres servidores y cuatro voluntarios")

    # Lo que hace quien propone algo: no tiene ningún puesto, solo una cartera que paga la comisión.
    yo = ["--red", fred, "--datos", d / "persona"]
    paga = [*yo, "--paga", d / "clave-despliegue", "--si"]

    def accion(*o, mal=False):
        x = r.corre([red, "silla", "accion", *o], mal=mal)
        return x if mal else x.stdout

    def ver(que):
        l = json.loads(accion("ver", que, *yo, "--json"))["acciones"]
        return l[0] if l else {"estado": "", "firman": [], "vetan": []}

    def componer():
        """Lo mismo que «ensayo.py contratos PERFIL» cuando ya existen: escribe la red con los servidores de ahora."""
        (d / "altas.json").write_text(json.dumps(altas()))
        r.corre([sys.executable, "-B", RAIZ / "despliegue/componer.py", "--contratos", d / "contratos.json", "--servidores", d / "altas.json", "--manifiesto", f / "manifiesto.json",
                 "--campana", f / "campana.json", "--rpc", r.RPC, "--azar", R["azar"], "--contestan", "a", "--arbitros", "a", "--salida", ensayo.D / "red-local.json"])

    def permitir(*l, vetar=()):
        """Como «ensayo.py orden --permitir», pero sin esperar a que contesten todos: aquí un día dura tres segundos."""
        mas = ensayo.decidir(l, vetar)
        o, fich = ensayo.base_orden()
        ensayo.dar(o, fich | mas, [], {}, [])

    def problemas(i, n):
        return " ".join(p["texto"] for p in json.loads(r.get(f"{altas()[i]['url']}/a{n + 1}/v1/estado")).get("problemas") or [])

    # --- 2. Una vigencia, con un servidor apagado ---
    nuevos = d / "nuevos"
    nuevos.mkdir()
    man = r.manifiesto_falso() | {"prohibidas": [0, 2, 105]}
    man["modelo"] |= {"nombre": "Otro modelo de mentira", "licencia": "MIT"}
    banco = (f / "banco.jsonl").read_bytes().replace(b"prueba-", b"otra-")
    h = lambda b: hashlib.sha256(b).hexdigest()
    (nuevos / "manifiesto.json").write_text(json.dumps(man))
    (nuevos / "banco.jsonl").write_bytes(banco)
    camp = json.loads((f / "campana.json").read_text()) | {"nombre": "la segunda", "banco": h(banco), "manifiesto": h((nuevos / "manifiesto.json").read_bytes())}
    (nuevos / "campana.json").write_text(json.dumps(camp))
    redactar = lambda salida, *mas: accion("redactar", "vigencia", *yo, "--campana", nuevos / "campana.json", "--manifiesto", mas[0] if mas else nuevos / "manifiesto.json",
                                           "--banco", nuevos / "banco.jsonl", "--direccion", ensayo.crudo("vigencias/1"), "--motivo", MOTIVO, "--dias", 14, "--salida", d / salida, mal=bool(mas))
    x = redactar("cerrada", f / "manifiesto.json")
    r.paso("no se redacta una vigencia con un modelo sin licencia abierta", x.returncode == 1 and "los puestos no firmarían" in x.stderr, "se niega", x.stderr)
    s = redactar("vigencia-1")
    r.paso("la explicación dice qué hará y cuándo", all(t in s for t in ("Aprueba la vigencia 1", MOTIVO, "La firman 6 de los nueve", "Otro modelo de mentira, de licencia MIT", "3 puestos pueden pararla")), "todo", s)
    vig = d / "vigencia-1/accion.json"
    c = nube.leer()["c"]["id"]
    empresa.apagar(c)
    x = accion("enviar", vig, *paga, mal=True)
    r.paso("sin firmas no se anuncia nada", x.returncode == 1 and "firman 0 puestos y hacen falta 6" in x.stderr, "0 firmas", x.stdout + x.stderr)
    permitir(vig)
    r.espera("firman los dos servidores que quedan", lambda: ver(vig).get("firman") == [1, 2, 4, 5, 7, 8], 60)
    s = accion("enviar", vig, *paga)
    r.paso("con seis firmas se anuncia, aunque falte un servidor", "puesto 3: no contesta" in s and "Anunciada. Se podrá hacer desde el" in s, "anunciada", s)
    anunciada = time.time()
    s = accion("enviar", vig, *paga)
    r.paso("enviarla otra vez no hace nada", "Anunciada" in s and "Vas a" not in s, "ya estaba", s)
    empresa.encender(c)
    sha = h((d / "vigencia-1/publicar/vigencia-1.json").read_bytes())
    aprobada = lambda n: k.crudo("registro", "aprobado(bytes32)", int.from_bytes(c2.keccak(b"rv1/vigencia/%d" % n), "big"))[2:66]
    r.espera("la vigencia se aprueba sola al acabar su aviso", lambda: aprobada(1) == sha, 60)
    r.paso("no antes de 7 DIA", time.time() - anunciada >= 7 * dia - 1, "21 s", time.time() - anunciada)
    r.paso("el servidor que estaba apagado no la ha vetado", ver(vig)["estado"] == "hecha", "hecha", ver(vig))
    todos = {x.name: h(x.read_bytes()) for x in (d / "vigencia-1/publicar").iterdir()}
    dan = {i: all(h(r.get(f"{altas()[i]['url']}/v1/ficheros/{x}")) == x for x in todos.values()) for i in "ab"}
    r.paso("las puertas dan todos los ficheros de la vigencia", dan == {"a": True, "b": True} and len(todos) == 4, "los cuatro", (dan, len(todos)))
    hora("vigencia aprobada con un servidor apagado a mitad")

    # --- 3. Otro servidor releva a c, puesto a puesto ---
    antes = se.titulares(k)
    serv = ensayo.conf()["servidores"]
    conf(servidores=serv | {"c": serv["c"] | {"puestos": []}, "d": serv["c"]})
    ensayo.encender()
    dinero()
    nuevas = altas()["d"]["publicas"]["puestos"]
    r.paso("el servidor nuevo nace con llaves nuevas para esos tres puestos", sorted(nuevas) == ["2", "5", "8"] and not set(nuevas.values()) & set(antes), "tres distintas", nuevas)
    ensayo.copia_llaves()
    copia, = ensayo.D.glob("copia-llaves-*.json")
    n, s = cl.duena(red, d, "silla", "copia", "probar", copia)
    r.paso("las palabras de la dueña abren la copia nueva, con las llaves viejas y las nuevas", n == 0 and s.count("  bien\n") == 12 and "puestos con dos llaves" in s, "doce veces bien", s)
    rel = []
    for n, q in sorted(nuevas.items()):
        rel.append(d / f"puesto-{int(n) + 1}.json")
        s = accion("redactar", "puesto", *yo, "--numero", int(n) + 1, "--entra", q, "--motivo", "Servidor nuevo con llaves nuevas", "--dias", 14, "--salida", rel[-1])
    r.paso("se avisa de que quien entra tiene que aceptarlo, y de que van uno detrás de otro", "todavía no lo ha aceptado" in s and "van uno detrás de otro" in s, "las dos cosas", s)
    componer()
    permitir(*rel)
    r.espera("aceptan las tres llaves nuevas y firman los nueve puestos", lambda: all(ver(x).get("firman") == list(range(1, 10)) for x in rel), 90)
    for x in rel:
        accion("enviar", x, *paga)
    anunciada = time.time()
    hora("tres relevos anunciados el mismo día")
    r.espera("los tres puestos cambian de manos solos", lambda: [se.titulares(k)[n] for n in (2, 5, 8)] == [nuevas[str(n)] for n in (2, 5, 8)], 180)
    ahora, cambios = se.titulares(k), [t for _, t, _ in k.cambios()[9:]]
    r.paso("solo han cambiado esos tres", [x for n, x in enumerate(ahora) if n not in (2, 5, 8)] == [x for n, x in enumerate(antes) if n not in (2, 5, 8)], antes, ahora)
    r.paso("entre un relevo y el siguiente pasan 7 DIA", len(cambios) == 3 and cambios[0] >= anunciada + 6 * dia and all(b - a >= 7 * dia for a, b in zip(cambios, cambios[1:])), "21 s o más", cambios)
    sitio = lambda: {x["silla"]: x["url"] for x in json.loads(r.get(altas()["a"]["url"] + "/v1/sillas"))["sillas"]}
    r.espera("el nuevo anuncia dónde están sus puestos", lambda: all(sitio()[n] == f"{altas()['d']['url']}/a{n + 1}" for n in (2, 5, 8)), 60)

    def cerrado(n):
        try:
            r.get(f"{altas()['c']['url']}/a{n + 1}/v1/salud")
        except urllib.error.HTTPError as e:
            return e.code == 503 and "no_aqui" in e.read().decode()
    r.espera("el viejo cierra los suyos", lambda: all(cerrado(n) for n in (2, 5, 8)), 60)
    control = json.loads(r.get(altas()["a"]["url"] + "/v1/estado"))["control"]
    r.paso("la página no presume de que esos puestos sean de otra gente", control["puestos_ajenos"] == 0, 0, control)
    hora(f"los tres puestos de c los lleva d: relevos {[round((t - anunciada) / dia, 1) for t in cambios]} DIA después de anunciarse")

    # Una acción cualquiera, firmada a mano: con las llaves viejas el contrato no la admite, y con las nuevas sí.
    llaves = lambda i: {int(n): "0x" + x for n, x in json.loads((d / f"maquina-{nube.leer()[i]['id']}/datos/claves.json").read_text())["puestos"].items()}
    vieja, nueva, robadas = llaves("c"), llaves("d"), llaves("a") | llaves("b")
    ladrona = "0x" + r.secrets.token_hex(32)
    quien = cast("wallet", "address", "--private-key", ladrona).stdout.strip()
    datos = cast("calldata", "nombrar(uint256,address,address)", 0, ahora[0], quien).stdout.strip()

    def a_mano(como, firman, sal, mal=False):
        t = f"({liq},0,{datos},0x{sal * 32},false,{int(time.time()) + 14 * dia})"
        res = cast("call", liq, f"resumenAccion({ACCION})(bytes32)", t).stdout.strip()
        fir = [cast("wallet", "sign", "--no-hash", "--private-key", firman[n], res).stdout.strip() if n in firman else "0x" for n in range(9)]
        return cast(*como, liq, f"programar({ACCION},bytes[])", t, f"[{','.join(fir)}]", *(["--private-key", "0x" + r.CLAVE_ANVIL] if como[0] == "send" else []), mal=mal)
    cinco = {n: x for n, x in robadas.items() if n != 7}
    x, y = a_mano(["call"], cinco | {2: vieja[2]}, "01", mal=True), a_mano(["call"], cinco | {2: nueva[2]}, "02", mal=True)
    r.paso("la firma de una llave vieja ya no vale, y la de la nueva sí", x.returncode != 0 and "FirmaInvalida" in x.stderr + cast("4byte", "0x" + c2.keccak(b"FirmaInvalida(uint256)")[:4].hex(), mal=True).stdout + "FirmaInvalida" * (c2.keccak(b"FirmaInvalida(uint256)")[:4].hex() in x.stderr) and y.returncode == 0,
           "FirmaInvalida y bien", (x.stderr[-300:], y.stderr[-300:]))

    # El servidor viejo se borra y la red se vuelve a escribir sin él. Y con otro de los viejos apagado, la red paga con justo seis
    # puestos: los de a y los de d.
    ensayo.corre(sys.executable, ensayo.AQUI / "nube.py", "borrar", "c")
    conf(servidores={i: x for i, x in ensayo.conf()["servidores"].items() if i != "c"})
    componer()
    ensayo.orden([], [], "")
    R2 = json.loads((ensayo.D / "red-local.json").read_text())
    r.paso("la red escrita de nuevo lleva los titulares del contrato y las puertas de ahora", [x["dir"] for x in R2["puestos"]] == antes and [x["url"] for n, x in enumerate(R2["puestos"]) if n % 3 == 2] == [""] * 3
           and altas()["d"]["url"] in R2["puertas"] and [ensayo.suyos(i, "local") for i in "abd"] == [[0, 3, 6], [1, 4, 7], [2, 5, 8]], "sin c y con d", R2["puestos"])
    b = nube.leer()["b"]["id"]
    empresa.apagar(b)
    e = epoca() + 1
    hora(f"c borrado y b apagado: quedan a y d. Se espera al pago de la época {e}, trabajada entera así")
    r.espera(f"se paga la época {e}", lambda: e in pagadas(), 45 * dia + 120, 1)
    r.paso("la red paga una época en la que solo contestaban los puestos de a y los nuevos de d", True, e, e)
    comprobar = lambda f: r.corre([red, "comprobar", "--red", f, "--puerta", altas()["a"]["url"], "--epoca", e], mal=True, plazo=300)
    x = comprobar(ensayo.D / "red-local.json")  # la que llevan ahora los servidores
    r.paso("red comprobar, desde cero, da lo mismo que la cadena", x.returncode == 0, 0, x.stdout[-1500:] + x.stderr[-300:])
    # La del principio tiene otro árbitro, como el programa de quien no se ha actualizado. Si esa semana dependía de lo que dijera el de ahora, no la puede dar por buena, pero tampoco por falsa.
    x = comprobar(fred)
    r.paso("con la lista de árbitros de antes no dice que las cuentas sean falsas", "\nCOINCIDE" in x.stdout, "COINCIDE, con la suya o con otra lista", x.stdout[-1500:] + x.stderr[-300:])
    hora(f"con la lista de antes dice: {x.stdout.strip().splitlines()[-1][:60]}…")
    empresa.encender(b)
    r.espera("vuelve b", lambda: r.get(altas()["b"]["url"] + "/a2/v1/salud") == b"ok", 60)
    hora(f"época {e} pagada")

    # --- 4. Algo que nadie permitió ---
    r.rpc("anvil_setBalance", quien, hex(10**18))
    cast("send", liq, "presente()", "--private-key", ladrona)
    a_mano(["send"], robadas, "03")
    mala = json.loads(accion("ver", *yo, "--json"))["acciones"][-1]
    r.paso("con seis llaves robadas se puede anunciar, y se ve qué haría", mala["estado"] == "espera" and "Cambia a quien ocupa el puesto 1" in mala["que"] and quien.lower() in mala["que"], "anunciada", mala)
    robo = time.time()
    r.espera("los puestos avisan de lo que no conocen", lambda: "acción del Fondo" in problemas("d", 2) or "que no conozco" in problemas("d", 2), 30, 0.2)
    r.espera("los servidores la vetan solos", lambda: ver(mala["id"])["estado"] == "vetada", 60)
    r.paso("se para antes de que acabe su aviso", time.time() - robo < 7 * dia, "menos de 21 s", time.time() - robo)
    time.sleep(8 * dia)
    r.paso("y no se hace", se.titulares(k) == ahora, ahora, se.titulares(k))
    hora("un cambio que nadie permitió, vetado por los servidores")

    secretas = [x[2:] for x in {**robadas, **nueva}.values()]
    fuera = [p for p in [*(d / "web").rglob("*"), *d.glob("*.log"), *d.glob("persona/**/*")] if p.is_file() and p.name != "programa-red"]
    vistas = [p.name for p in fuera if any(x.encode() in p.read_bytes() for x in secretas)]
    r.paso("ninguna llave en lo publicado ni en los registros", len(secretas) == 9 and not vistas, "ninguna", (len(secretas), vistas))
    r.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "IA de mentira", "máquinas sin systemd ni certificados", "un DIA de 3 segundos"])


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
