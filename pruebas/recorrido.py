#!/usr/bin/env python3
"""Recorrido completo en una sola máquina: contratos, 3 servidores con 9 puestos, voluntarios y una pregunta.

Todo ocurre de verdad menos dos cosas, que se avisan: la cadena es una copia local (anvil) y el azar es
de prueba. Con --modelo falso la IA también es de mentira; con --modelo <manifiesto> es la de verdad.

Con el reloj local dura unos 6 minutos: sigue hasta que cobran los voluntarios que repasan, que es siete épocas después
del primer trabajo pagado. Uno de los voluntarios inventa sus respuestas y no debe cobrar nada.

  recorrido.py [--modelo falso|spec/manifiestos/X.json] [--conservar] [--nodos 4] [--campana despliegue/campanas/definitiva.json]

Con dos voluntarios no se paga una época hasta que los dos tienen en ella algún trabajo que dé puntos, y con una IA pequeña de verdad solo los da una respuesta de cada cuatro (37 de 150,
medido con la campaña definitiva y qwen3-0.6b): lo corto no se paga. Con una respuesta por turno, el primer pago es una lotería. Con ocho (--huecos 4 --intentos 2) cobran nueve de cada
diez recibos, y las que no dé tiempo a hacer no estorban.
"""
import argparse, hashlib, json, os, pathlib, secrets, shutil, signal, subprocess, sys, time, urllib.error, urllib.request

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(RAIZ / "pruebas"))
sys.dont_write_bytecode = True
import contable2 as c2  # noqa: E402

ANVIL = os.environ.get("ANVIL", shutil.which("anvil") or "/root/herr/foundry/anvil")
BASE = 8101  # puertos: servidores en BASE, BASE+1 y BASE+2; cadena en BASE+444; puente en BASE+500
RPC = ""
# Primera clave pública y conocida de anvil. No vale nada fuera de esta máquina.
CLAVE_ANVIL = "ac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80"
CUENTA_ANVIL = "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266"
vivos, resultados = [], []


def paso(nombre, bien, esperado, obtenido):
    resultados.append({"prueba": nombre, "bien": bool(bien), "esperado": str(esperado), "obtenido": str(obtenido)[:400]})
    print(("  BIEN  " if bien else "  MAL   ") + nombre + ("" if bien else f"\n        esperado: {esperado}\n        obtenido: {str(obtenido)[:600]}"), flush=True)
    return bien


def lanza(nombre, orden, donde, **env):
    log = open(donde / f"{nombre}.log", "ab")
    p = subprocess.Popen([str(x) for x in orden], stdout=log, stderr=log, stdin=subprocess.DEVNULL, start_new_session=True,
                         env={**os.environ, "NO_PROXY": "127.0.0.1,localhost", "no_proxy": "127.0.0.1,localhost", **env})
    p.nombre = nombre
    vivos.append(p)
    return p


def para(p, s=signal.SIGTERM):
    if p.poll() is None:
        try:
            os.killpg(p.pid, s)
        except ProcessLookupError:
            pass
        try:
            p.wait(15)
        except subprocess.TimeoutExpired:
            os.killpg(p.pid, signal.SIGKILL)
            p.wait()


def corre(orden, plazo=120, mal=False):
    r = subprocess.run([str(x) for x in orden], capture_output=True, text=True, timeout=plazo)
    if r.returncode and not mal:
        raise SystemExit(f"falla: {' '.join(map(str, orden[:3]))}…\n{r.stdout[-1500:]}\n{r.stderr[-1500:]}")
    return r


def rpc(m, *p, url=""):
    q = json.dumps({"jsonrpc": "2.0", "id": 1, "method": m, "params": list(p)}).encode()
    with urllib.request.urlopen(urllib.request.Request(url or RPC, data=q, headers={"Content-Type": "application/json", "User-Agent": "red-pruebas/1"}), timeout=20) as r:
        j = json.loads(r.read())
    if "error" in j:
        raise RuntimeError(j["error"])
    return j["result"]


def espera(que, f, plazo, cada=0.5):
    t = time.time()
    ult = None
    while time.time() - t < plazo:
        try:
            r = f()
            if r:
                return r
        except (OSError, RuntimeError, urllib.error.URLError, ValueError, KeyError) as e:
            ult = e
        for p in vivos:
            if p.poll() not in (None, 0) and not getattr(p, "adrede", False):
                raise SystemExit(f"{p.nombre} se ha parado solo (código {p.returncode}); mira su .log")
        time.sleep(cada)
    raise SystemExit(f"no llega a tiempo: {que} ({plazo} s). Último error: {ult}")


def get(u):
    with urllib.request.urlopen(urllib.request.Request(u, headers={"User-Agent": "recorrido"}), timeout=20) as r:
        return r.read()


def main():
    global BASE, RPC
    ap = argparse.ArgumentParser()
    ap.add_argument("--modelo", default="falso")
    ap.add_argument("--conservar", action="store_true")
    ap.add_argument("--nodos", type=int, default=4)
    ap.add_argument("--dir", default="")
    ap.add_argument("--red", default="", help="programa ya construido")
    ap.add_argument("--reloj", default="local", choices=["local", "ensayo-cerrado"], help="ensayo-cerrado: azar público de verdad y el primer pago a los 8 minutos")
    ap.add_argument("--dia", type=int, default=0, help="con --reloj ensayo-cerrado: segundos que dura un DIA (múltiplo de 6; normal, 12)")
    ap.add_argument("--huecos", type=int, default=2)
    ap.add_argument("--intentos", type=int, default=2)
    ap.add_argument("--fichas", type=int, default=96, help="largo máximo de una respuesta; con menos de 48 nadie cobra nada")
    ap.add_argument("--modelos", default="", help="carpeta con modelos ya bajados, para no repetir la descarga")
    ap.add_argument("--campana", type=pathlib.Path, help="una campaña con su banco, en vez de sumas de prueba")
    ap.add_argument("--recorta", action="store_true", help="con --campana: con los --intentos y --fichas de aquí, para una IA pequeña en un ordenador sin tarjeta")
    ap.add_argument("--puertos", type=int, default=BASE, help="primer puerto")
    a = ap.parse_args()
    BASE = a.puertos
    RPC = f"http://127.0.0.1:{BASE + 444}"
    t0 = time.time()
    d = pathlib.Path(a.dir or f"/tmp/recorrido-{int(t0)}")
    d.mkdir(parents=True)
    falso = a.modelo == "falso"
    lento = a.reloj != "local"
    simulado = ["cadena local"] + ([] if lento else ["azar de prueba"]) + (["IA de mentira"] if falso else [])
    print("SIMULACIÓN en una sola máquina. No es de verdad: " + ", ".join(simulado) + ".", flush=True)
    red = pathlib.Path(a.red or d / "red")
    if not a.red:
        corre(["go", "build", "-C", RAIZ, "-trimpath", *(["-tags", "pruebas"] if falso else []), "-o", red, "./cmd/red"], 600)

    # 1. Cadena local con el número de Arbitrum One y un bloque por segundo.
    lanza("anvil", [ANVIL, "--port", BASE + 444, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    espera("cadena local", lambda: rpc("eth_chainId") == "0xa4b1", 20)

    # 2. Cada servidor crea sus claves. Solo salen las públicas.
    serv = {}
    for i, (s, p) in enumerate({"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items()):
        r = corre([red, "claves", "--id", s, "--datos", d / s, "--puestos", p])
        serv[s] = {"url": f"http://127.0.0.1:{BASE + i}", "publicas": json.loads(r.stdout), "pais": "ES"}
        rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    (d / "altas.json").write_text(json.dumps(serv))

    # 3. Contratos.
    empresa = "0x" + secrets.token_hex(20)
    (d / "clave-despliegue").write_text(CLAVE_ANVIL)
    sillas = [None] * 9
    for s in serv.values():
        for n, x in s["publicas"]["puestos"].items():
            sillas[int(n)] = x
    corre([red, "desplegar", "--perfil", a.reloj, "--rpc", RPC, "--clave-fichero", d / "clave-despliegue", "--asientos", ",".join(sillas),
           "--empresa", empresa, "--salida", d / "contratos.json", "--si", *(["--dia", a.dia] if a.dia else [])], 120)
    man = d / "manifiesto.json"
    ficheros = d / "ficheros"
    ficheros.mkdir()
    h = lambda b: hashlib.sha256(b).hexdigest()
    if a.campana:  # la de verdad, con todo lo suyo; solo se le cambia el modelo, que aquí puede ser de mentira
        camp = json.loads(a.campana.read_bytes())
        banco = next(b for f in a.campana.parent.glob("banco-*.jsonl") if h(b := f.read_bytes()) == camp["banco"])
        camp |= {"intentos": a.intentos, "max_fichas": a.fichas} if a.recorta else {}
    else:
        ejercicios = [{"id": f"prueba-{i:04d}", "familia": "prueba", "idioma": "es", "enunciado": f"{i} + {i + 3}", "corrector": "numero",
                       "parametros": {"valor": 2 * i + 3}, "procedencia": {"fuente": "solo para probar la red; no se usa para entrenar"}, "nunca_entrenar": True}
                      for i in range(200)]
        banco = "".join(json.dumps(x, ensure_ascii=False) + "\n" for x in ejercicios).encode()
        camp = {"v": 1, "nombre": "prueba local", "tipo": "intentos", "banco": h(banco), "n": len(ejercicios), "intentos": a.intentos, "max_fichas": a.fichas, "desde": 0}
    (ficheros / "banco.jsonl").write_bytes(banco)
    if falso:
        man.write_text(json.dumps(manifiesto_falso()))
    else:
        shutil.copy(RAIZ / a.modelo, man)
    shutil.copy(man, ficheros / "manifiesto.json")
    (ficheros / "campana.json").write_text(json.dumps(camp | {"manifiesto": h(man.read_bytes())}))
    corre([sys.executable, "-B", RAIZ / "despliegue/componer.py", "--contratos", d / "contratos.json", "--servidores", d / "altas.json",
           "--manifiesto", man, "--campana", ficheros / "campana.json", "--rpc", RPC, "--azar", "drand" if lento else "falso:recorrido", "--empresa", empresa,
           "--responsable", "Prueba local", "--contacto", "prueba@localhost", "--contestan", "a", "--arbitros", "a", "--salida", d / "red.json"])
    R = json.loads((d / "red.json").read_text())
    if lento:  # todo vive en esta máquina: hay que permitir direcciones internas. El reloj no cambia.
        R["perfil"]["nombre"] = "local"
        (d / "red.json").write_text(json.dumps(R, indent=1))
    k = c2.Cadena(R)
    paso("contratos creados y enlazados", k.leer("liquidador", "MONEDA()") == int(R["contratos"]["moneda"], 16), R["contratos"]["moneda"], hex(k.leer("liquidador", "MONEDA()")))

    # 4. Servidores y voluntarios.
    prestar(a.modelos, d / "a")
    ps = {s: servidor(red, d, s, v, falso) for s, v in serv.items()}
    for s, v in serv.items():
        espera(f"servidor {s}", lambda: get(v["url"] + "/v1/salud") == b"ok", 60)
    cuentas = []
    for i in range(a.nodos + falso):  # el último, si la IA es de mentira, inventa todo lo que entrega
        dn = d / f"nodo{i}"
        prestar(a.modelos, dn)
        corre([red, "cartera", "crear", "--datos", dn, "--sin-contrasena"])
        cuentas.append(json.loads(corre([red, "cartera", "ver", "--datos", dn, "--json", "--red", d / "red.json"]).stdout)["cuenta"].lower())
        lanza(f"nodo{i}", [red, "nodo", "--red", d / "red.json", "--datos", dn, "--huecos", a.huecos], d, **({"RED_FALSO_INVENTA": "1"} if i == a.nodos else {}))
    tramposo = cuentas.pop() if falso else ""
    print(f"  todo encendido a los {time.time() - t0:.0f} s", flush=True)

    # 5. Una pregunta cifrada cuya puerta se apaga a mitad.
    pregunta(red, d, ps, serv, falso)
    if falso and a.campana:  # con respuestas largas y este reloj, el árbitro no da abasto si se queda la pausa de antes
        para(ps["a"])
        ps["a"] = servidor(red, d, "a", serv["a"], False)
        espera("servidor a", lambda: get(serv["a"]["url"] + "/v1/salud") == b"ok", 60)

    # 6. Primer pago.
    e = espera("primer pago", lambda: pagadas(k), max(1500, 60 * a.dia + 600) if lento else 420, 1)[0]
    print(f"  primer pago (época {e}) a los {time.time() - t0:.0f} s", flush=True)
    paso("reparto 85/10/5 exacto", *reparto(k, R))
    paso("la empresa no ha cobrado nada todavía", k.leer("moneda", "balanceOf(address)", empresa) == 0 and k.leer("boveda", "liberable()") == 0, 0, k.leer("boveda", "liberable()"))
    cob = espera("cobro automático", lambda: (lambda s: s if sum(s) else None)([k.leer("caja", "ganado(address)", x) for x in cuentas]), 60)
    espera("todos cobran", lambda: k.leer("caja", "comprometido()") == 0 or None, 60)
    paso("los voluntarios cobran sin hacer nada", sum(1 for x in cob if x) >= 2, "al menos 2 cuentas", cob)

    # 7. Cobrar otra vez no da nada.
    antes = [k.leer("moneda", "balanceOf(address)", x) for x in cuentas]
    r = corre([red, "cartera", "cobrar", "--datos", d / "nodo0", "--red", d / "red.json"], mal=True)
    paso("cobrar dos veces no paga dos veces", k.leer("caja", "cobrada(uint32,address)", e, cuentas[0]) == 1 and
         k.leer("moneda", "balanceOf(address)", cuentas[0]) >= antes[0], "saldo sin duplicar", r.stdout[-200:] + r.stderr[-200:])

    # 8. Cualquiera rehace las cuentas, con dos programas distintos.
    r = corre([red, "comprobar", "--red", d / "red.json", "--epoca", e], mal=True)
    paso("red comprobar da lo mismo que la cadena", r.returncode == 0, 0, r.stdout[-400:] + r.stderr[-400:])
    r = corre([sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", d / "red.json", "--puesto", R["puestos"][1]["url"], "--epoca", e], mal=True)
    paso("el segundo calculador da lo mismo", r.returncode == 0, 0, r.stdout[-400:] + r.stderr[-400:])
    if falso and not lento:
        repasan(red, d, k, R, cuentas, tramposo, t0)

    fin(d, a.conservar, t0, simulado)


def repasan(red, d, k, R, cuentas, tramposo, t0):
    """9. Con trabajo pagado siete épocas antes, los voluntarios se repasan unos a otros y cobran por ello. Quien inventa, no."""
    def cuentas_de(e):
        t = get(f"{R['puestos'][1]['url']}/v1/epocas/{e}/resumen").decode().splitlines()
        return t[0], [x.split() for x in t if x[:2] == "r "], [x.split() for x in t if x[:2] == "d "]

    def con_repasos():
        for e in range(7, k.leer("moneda", "proximaEpoca()")):
            cab, _, rep = cuentas_de(e)
            if rep:
                return e, cab, rep
    e, cab, rep = espera("primeros repasos pagados", con_repasos, 420, 1)
    print(f"  repasos pagados (época {e}) a los {time.time() - t0:.0f} s", flush=True)
    paso("los voluntarios que repasan cobran por ello", {x[3] for x in rep} <= set(cuentas) and cab.endswith(f" ref={max(x for x in range(e - 6) if pagado(k, x))}"),
         "solo cuentas honradas, elegidas por lo que cobraron siete épocas antes", f"{len(rep)} repasos de {len({x[3] for x in rep})} cuentas; {cab}")
    suyos = [x for i in range(e + 1) if pagado(k, i) for x in cuentas_de(i)[1] if x[3] == tramposo]
    paso("quien inventa sus respuestas no cobra nada", len(suyos) > 5 and all(x[5] == "0" for x in suyos) and k.leer("caja", "ganado(address)", tramposo) == 0,
         "ni un punto", f"{len(suyos)} trabajos entregados, {sum(x[5] != '0' for x in suyos)} cobrados")
    r = corre([red, "comprobar", "--red", d / "red.json", "--epoca", e, "--cuenta", tramposo], mal=True)
    paso("con repasos, red comprobar da lo mismo y dice por qué no cobra", r.returncode == 0 and ("el árbitro repitió" in r.stdout or "no le salió lo mismo" in r.stdout or "nadie llegó" in r.stdout),
         "0 y un motivo", r.stdout[-400:] + r.stderr[-400:])
    r = corre([sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", d / "red.json", "--puesto", R["puestos"][4]["url"], "--epoca", e], mal=True)
    paso("con repasos, el segundo calculador da lo mismo", r.returncode == 0, 0, r.stdout[-400:] + r.stderr[-400:])


PAGO = {}  # (moneda, época cerrada) → si cobró alguien: ya no cambia


def pagado(k, e):
    """Si en esa época cobró alguien. Las que no tienen bastante trabajo comprobado también se cierran, pero solo crean 20 unidades."""
    q = k.c["moneda"], e
    if q not in PAGO:
        if e >= k.leer("moneda", "proximaEpoca()"):
            return False
        hasta = k.leer("moneda", "acunadoAntes(uint32)", e + 1) or k.leer("moneda", "acunado()")
        PAGO[q] = k.leer("caja", "epocas(uint32)", e) != 0 and hasta - k.leer("moneda", "acunadoAntes(uint32)", e) > 20
    return PAGO[q]


def pagadas(k):
    return [e for e in range(k.leer("moneda", "proximaEpoca()")) if pagado(k, e)]


def reparto(k, R):
    """(si es exacto, lo que debía salir, lo que hay). Al Fondo le tocan además 17 unidades por cada época en la que no cobró nadie."""
    s = lambda x: k.leer("moneda", "balanceOf(address)", R["contratos"][x])
    ac, bov, fon, sin = k.leer("moneda", "acunado()"), s("boveda"), s("fondo"), k.leer("moneda", "proximaEpoca()") - len(pagadas(k))
    return ac > 0 and ac % 20 == 0 and bov == ac // 10 and fon - ac // 20 in range(0, 17 * sin + 1, 17), f"{ac // 10} y {ac // 20}", f"{bov} y {fon}"


def prestar(modelos, destino):
    """Pone a mano los modelos ya bajados. El programa comprueba igualmente su sha256."""
    if modelos:
        (destino / "modelos").mkdir(parents=True, exist_ok=True)
        for f in pathlib.Path(modelos).glob("*.gguf"):
            if not (destino / "modelos" / f.name).exists():
                os.symlink(f.resolve(), destino / "modelos" / f.name)


def manifiesto_falso():
    return {"v": 1, "modelo": {"nombre": "Modelo de mentira para pruebas", "origen": "esta prueba", "licencia": "ninguna", "archivo": "falso.gguf",
                               "bytes": 1, "sha256": "0" * 64, "fuentes": ["https://ejemplo.invalid/falso.gguf"]},
            "plantilla": {"inicio": [2], "abre_turno": [105], "cierra_turno": [106], "sistema": "system\n", "usuario": "user\n", "asistente": "model\n", "entre": "\n"},
            "fin": [1, 106], "muestreo": {"t_mil": 1000, "min_p_mil": 100, "k": 64}, "motor": "falso",
            "umbrales": {"r_bien": 50, "r_mal": 600, "min_w": 1000, "salto_d": 5000, "castigos": False}}


def servidor(red, d, s, v, falso):
    env = {"RED_FALSO_MS": "15"} if falso and s == "a" else {}
    return lanza("servidor-" + s, [red, "servidor", "--red", d / "red.json", "--datos", d / s, "--escucha", v["url"].split("//")[1],
                                   "--ficheros", d / "ficheros", *(["--arbitro", "--contesta"] if s == "a" else [])], d, **env)


def pregunta(red, d, ps, serv, falso):
    """Una empresa pregunta por su puente. La respuesta pasa por una puerta que se apaga a mitad."""
    R = json.loads((d / "red.json").read_text())
    R["puertas"] = [serv["b"]["url"], serv["c"]["url"]]  # la «a» es la que contesta: no se puede apagar
    (d / "red-cliente.json").write_text(json.dumps(R))
    lanza("puente", [red, "puente", "--red", d / "red-cliente.json", "--datos", d / "empresa", "--puerto", BASE + 500], d)
    clave = espera("puente", lambda: next((x.split("=")[1].strip() for x in (d / "puente.log").read_text().splitlines() if "api_key" in x), None), 40)
    modelo = json.loads(pedir_puente("GET", "/v1/models", clave).read())["data"][0]["id"]
    largo = 120 if falso else 200

    def preguntar(al_empezar=None):
        r = pedir_puente("POST", "/v1/chat/completions", clave, {"model": modelo, "stream": True, "max_tokens": largo, "messages": [
            {"role": "user", "content": "1 2 3 4 5 6 7 8 9 10"}]})
        texto, trozos, extra, hueco, ult = "", 0, None, 0, time.time()
        for l in r:
            l = l.decode().strip()
            if not l.startswith("data: ") or l == "data: [DONE]":
                continue
            j = json.loads(l[6:])
            extra = j.get("red") or extra
            if j.get("error"):
                return texto, trozos, {"error": j["error"]}, hueco
            x = (j.get("choices") or [{}])[0].get("delta", {}).get("content")
            if x:
                hueco, ult = max(hueco, time.time() - ult), time.time()
                texto, trozos = texto + x, trozos + 1
                if trozos == 3 and al_empezar:
                    al_empezar()
        return texto, trozos, extra, hueco

    espera("primera respuesta", lambda: preguntar()[1] > 0, 90, 2)
    # No se sabe cuál de las dos usa: se apaga cada una a mitad de una respuesta.
    pasaron = 0
    for s in ("b", "c"):
        def apaga():
            ps[s].adrede = True
            para(ps[s], signal.SIGKILL)
        t, n, x, hueco = preguntar(apaga)
        pasaron = max(pasaron, (x or {}).get("puertas", 0) or 0)
        paso(f"la respuesta termina aunque la puerta {s} se apague a mitad", n > 3 and "error" not in (x or {}), "respuesta entera", f"{n} trozos, hueco {hueco:.1f} s, {x}")
        ps[s] = servidor(red, d, s, serv[s], falso)
        espera(f"vuelve el servidor {s}", lambda: get(serv[s]["url"] + "/v1/salud") == b"ok", 60)


def pedir_puente(metodo, ruta, clave, cuerpo=None):
    r = urllib.request.Request(f"http://127.0.0.1:{BASE + 500}" + ruta, data=json.dumps(cuerpo).encode() if cuerpo else None, method=metodo,
                               headers={"Authorization": "Bearer " + clave, "Content-Type": "application/json"})
    return urllib.request.urlopen(r, timeout=120)


def fin(d, conservar, t0, simulado):
    for p in reversed(vivos):
        para(p)
    mal = [r for r in resultados if not r["bien"]]
    (d / "resultado.json").write_text(json.dumps({"segundos": round(time.time() - t0), "simulado": simulado, "pruebas": resultados}, indent=1, ensure_ascii=False))
    print(f"\n{len(resultados) - len(mal)} de {len(resultados)} pruebas bien en {time.time() - t0:.0f} s. Registros en {d}")
    if not conservar and not mal:
        shutil.rmtree(d, ignore_errors=True)
    sys.exit(1 if mal else 0)


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(vivos):
            para(p, signal.SIGKILL)
