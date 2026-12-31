#!/usr/bin/env python3
"""¿Pasan solos a la IA mejorada los voluntarios, el árbitro y quien contesta, con el motor de verdad? Con llama.cpp y un modelo minúsculo de la misma clase que el grande.

 1. Se fabrica un Qwen3.6 enano, con el vocabulario de verdad y los pesos al azar, en un fichero de 4 bits. Y algo «aprendido» para él, también al azar, en el formato del motor.
 2. Tres servidores, uno arbitra y contesta; dos voluntarios; una vecina que también contesta; y alguien que pregunta. Todos se bajan el modelo y lo abren con llama.cpp.
 3. Los puestos aprueban la misma IA con lo aprendido sumado. Nadie toca nada más: cada ordenador baja el fichero y, cuando toca, cambia.
 4. Se mira que todos tengan ese fichero, que su motor esté abierto con él puesto, que contesten, que la vecina diga con cuál, y que los puestos cojan los trabajos hechos ya con ella.
 5. Los puestos aprueban quitar lo aprendido, y todos vuelven solos a la IA de antes.
 Que el árbitro los repase no se ve aquí: solo se repasa lo que acierta algo, y este modelo no acierta nada. Eso lo mira TestRealLoAprendido (cmd/red), con el mismo motor.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, un DIA dura unos segundos y el modelo es minúsculo y no sabe nada. El motor, los contratos y los
programas son los de verdad.

  aprendido_motor.py [--red PROGRAMA] [--puertos 9201] [--dia 9] [--conservar] [--dir CARPETA]
Pide LLAMA_DIR (llama.cpp ya compilado), LLAMA_SRC (su código), TOKENIZER_QWEN y PYTHON_ENANO (un Python con torch, transformers y gguf).
"""
import argparse, functools, hashlib, http.server, json, os, pathlib, shutil, signal, subprocess, sys, threading, time, urllib.error

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas")]
import carreras_solas as cs  # noqa: E402
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402

LLAMA = pathlib.Path(os.environ.get("LLAMA_DIR", "/root/herr/llama/ubuntu-x64/llama-b13368"))
SRC = pathlib.Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
TOKENIZER = pathlib.Path(os.environ.get("TOKENIZER_QWEN", "/root/herr/etapa2/qwen36/tokenizer.json"))
PYTHON = os.environ.get("PYTHON_ENANO", "/root/herr/venv-qwen4/bin/python")
VOLUNTARIOS = 2
h = lambda b: hashlib.sha256(b).hexdigest()

APRENDIDO = """
import json, sys
import numpy as np
from enjambre import aprender_pc as pc, paquetes as pq
from entrenar import modelos
gguf, d = sys.argv[1:]
conf = json.loads((pc.preparar_base(gguf, d) / "config.json").read_text())
formas = {n: tuple(f) for n, f in modelos.tensores_peft(conf, "todo", 16).items()}
pc.anadido_gguf(np.random.default_rng(1).normal(0, 0.03, pq.tamano(formas)).astype(np.float32), formas, conf, 16, d + "/aprendido.gguf")
"""


def fabricar(d):
    """El modelo enano y lo aprendido. Se guardan: tardan un par de minutos."""
    if (d / "aprendido.gguf").exists():
        return
    d.mkdir(parents=True, exist_ok=True)
    amb = os.environ | {"PYTHONPATH": str(SRC / "gguf-py"), "LD_LIBRARY_PATH": str(LLAMA), "OMP_NUM_THREADS": "2"}
    for o, e in (([PYTHON, RAIZ / "mejora/enjambre/pruebas/enano_qwen36.py", d / "hf", TOKENIZER.parent], amb),
                 ([PYTHON, SRC / "convert_hf_to_gguf.py", d / "hf", "--no-mtp", "--outtype", "bf16", "--outfile", d / "bf16.gguf"], amb),
                 ([LLAMA / "llama-quantize", d / "bf16.gguf", d / "enano.gguf", "Q4_K_M", "2"], amb),
                 ([PYTHON, "-c", APRENDIDO, d / "enano.gguf", d / "base"], amb | {"PYTHONPATH": str(RAIZ / "mejora")})):
        x = subprocess.run([str(y) for y in o], capture_output=True, text=True, env=e)
        if x.returncode:
            raise SystemExit(f"no se puede fabricar el modelo enano: {x.stderr[-1500:]}")
    (d / "base/aprendido.gguf").rename(d / "aprendido.gguf")
    shutil.rmtree(d / "hf")
    (d / "bf16.gguf").unlink()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=9201)
    ap.add_argument("--dir", default="")
    ap.add_argument("--dia", type=int, default=9)
    ap.add_argument("--enano", default="", help="carpeta con el modelo enano ya hecho; si no está, se hace ahí")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    t0 = time.time()
    d = pathlib.Path(a.dir or f"/tmp/aprendido-motor-{int(t0)}").resolve()
    d.mkdir(parents=True)
    r.BASE, r.RPC = a.puertos, f"http://127.0.0.1:{a.puertos + 44}"
    red = pathlib.Path(a.red or d / "red").resolve()
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    hora = lambda que: print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)
    e = pathlib.Path(a.enano or d / "enano").resolve()
    fabricar(e)
    hora(f"modelo enano de {(e / 'enano.gguf').stat().st_size >> 20} MB y algo aprendido de {(e / 'aprendido.gguf').stat().st_size >> 10} KB")

    # --- La red, con el modelo tal cual ---
    publico = d / "publico"
    publico.mkdir()
    os.link(e / "enano.gguf", publico / "enano.gguf") if e.stat().st_dev == d.stat().st_dev else shutil.copy(e / "enano.gguf", publico / "enano.gguf")
    sitio = f"http://127.0.0.1:{a.puertos + 45}"
    web = http.server.ThreadingHTTPServer(("127.0.0.1", a.puertos + 45), functools.partial(cs.Callado, directory=str(publico)))
    web.handle_error = lambda *_: None  # quien baja puede cortar a mitad
    threading.Thread(target=web.serve_forever, daemon=True).start()
    man = json.loads((RAIZ / "spec/manifiestos/qwen3.6-35b-a3b.json").read_text())
    b = (e / "enano.gguf").read_bytes()
    man["modelo"] = {k: man["modelo"][k] for k in ("creador", "origen", "licencia")} | {"nombre": "Qwen3.6 enano, solo para pruebas", "archivo": "enano.gguf", "bytes": len(b), "sha256": h(b), "fuentes": [f"{sitio}/enano.gguf"]}
    r.lanza("anvil", [r.ANVIL, "--port", a.puertos + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
    serv = {}
    for i, (s, p) in enumerate({"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}.items()):
        x = r.corre([red, "claves", "--id", s, "--datos", d / s, "--puestos", p])
        serv[s] = {"url": f"http://127.0.0.1:{a.puertos + i}", "publicas": json.loads(x.stdout), "pais": "ES"}
        r.rpc("anvil_setBalance", serv[s]["publicas"]["servicio"], hex(10**18))
    (d / "base").mkdir()
    (d / "base/tokenizer.json").write_text("{}")
    fred = cs.red_nueva(d, red, serv, man, a.dia, {}, "local")
    R = json.loads(fred.read_text())
    del R["perfil"]["ensenar"]  # aquí no se enseña
    fred.write_text(json.dumps(R))
    k, n = c2.Cadena(R), R["perfil"]["rondas_turno"]
    os.environ |= {"RED_MOTOR": str(LLAMA), "NO_PROXY": "127.0.0.1", "no_proxy": "127.0.0.1"}
    for s, v in serv.items():
        r.lanza("servidor-" + s, [red, "servidor", "--red", fred, "--datos", d / s, "--escucha", v["url"].split("//")[1], "--ficheros", d / "ficheros", *(["--arbitro", "--contesta"] if s == "a" else [])], d)
    for s, v in serv.items():
        r.espera(f"servidor {s}", lambda: r.get(v["url"] + "/v1/salud") == b"ok", 90)
    for i in range(VOLUNTARIOS):
        r.corre([red, "cartera", "crear", "--datos", d / f"voluntario{i}", "--sin-contrasena"])
        r.lanza(f"voluntario{i}", [red, "nodo", "--red", fred, "--datos", d / f"voluntario{i}", "--huecos", 1, "--estado", "2s"], d)
    r.corre([red, "contesta", "--clave", "--datos", d / "vecina"])
    r.lanza("vecina", [red, "contesta", "--red", fred, "--datos", d / "vecina", "--responsable", "Vecina", "--contacto", "vecina@example.org", "--pais", "ES"], d)
    r.lanza("puente", [red, "puente", "--red", fred, "--datos", d / "cliente", "--puerto", r.BASE + 500], d)
    clave = r.espera("puente", lambda: next((x.split("=")[1].strip() for x in (d / "puente.log").read_text().splitlines() if "api_key" in x), None), 60)
    lee = lambda x: (d / f"{x}.log").read_text()
    turno = lambda: int((time.time() - c2.GEN_DRAND) // c2.PERIODO + 1) // n
    inicio = lambda t: c2.instante(t * n)

    def pregunta():
        """El modelo con el que contesta la IA de la red a una persona, y lo que dice."""
        f = json.loads(r.pedir_puente("GET", "/v1/models", clave).read())["data"][0]
        x = json.loads(r.pedir_puente("POST", "/v1/chat/completions", clave, {"model": f["id"], "max_tokens": 24, "messages": [{"role": "user", "content": "uno dos tres"}]}).read())
        return f["red"]["manifiesto"], x["choices"][0]["message"]["content"]

    def a_la_vecina():
        o = ["--red", fred, "--datos", d / "cliente2"]
        l = json.loads(r.corre([red, "responsables", "ver", "--json", *o], mal=True).stdout or "{}").get("responsables") or []
        q = [y["id"] for y in l if y["nombre"] == "Vecina"]
        y = r.corre([red, "preguntar", *o, "--responsable", q[0], "--json", "--fichas", 24, "uno dos tres"], mal=True) if q else None
        z = json.loads(y.stdout) if y and y.stdout else {}
        return z.get("modelo", "") if z.get("texto") else ""
    antes = r.espera("contesta la IA de ahora, con llama.cpp", lambda: (y := pregunta())[1] and y, 240)
    r.espera("contesta la vecina", lambda: a_la_vecina() == antes[0], 120)
    entregan = lambda i: next((int(m) for m in cs.re.findall(r"pendiente de comprobar: ([0-9]+) tareas", lee(f"voluntario{i}"))[::-1]), 0)
    r.espera("los voluntarios entregan trabajos", lambda: all(entregan(i) for i in range(VOLUNTARIOS)), 240)
    hora("los voluntarios, el árbitro y los dos que contestan usan el modelo tal cual, con el motor de verdad")

    # --- La misma IA, con lo aprendido ---
    dia, yo, permitidas = R["perfil"]["dia"], ["--red", fred, "--datos", d / "persona"], []

    def aprobar(n, ficha, motivo):
        """Los puestos aprueban una vigencia con esa ficha del modelo y los ejercicios de siempre. Devuelve su primer turno."""
        g = d / f"nueva-{n}"
        g.mkdir()
        (g / "manifiesto.json").write_bytes(ficha)
        (g / "campana.json").write_text(json.dumps(json.loads((d / "ficheros/campana.json").read_text()) | {"manifiesto": h(ficha)}))
        r.corre([red, "silla", "accion", "redactar", "vigencia", *yo, "--campana", g / "campana.json", "--banco", d / "ficheros/banco.jsonl", "--manifiesto", g / "manifiesto.json", "--direccion", f"{sitio}/{n}", "--motivo", motivo,
                 "--dias", 5, "--salida", d / f"vigencia-{n}"])
        shutil.copytree(d / f"vigencia-{n}/publicar", publico / str(n), dirs_exist_ok=True)
        accion = d / f"vigencia-{n}/accion.json"
        permitidas.append(json.loads(accion.read_text()))
        for s in serv:
            (d / s / "decisiones.json").write_text(json.dumps({"permitidas": permitidas}))
        r.espera("firman seis", lambda: len(json.loads(r.corre([red, "silla", "accion", "ver", accion, *yo, "--json"]).stdout)["acciones"][0]["firman"]) >= 6, 60)
        r.corre([red, "silla", "accion", "enviar", accion, *yo, "--paga", d / "paga", "--si"])
        r.espera("aprobada", lambda: k.aprobado(f"rv1/vigencia/{n}"), 14 * dia + 30)
        return json.loads((d / f"vigencia-{n}/publicar/vigencia-{n}.json").read_text())["desde"]
    lora = (e / "aprendido.gguf").read_bytes()
    nuevo = json.loads(json.dumps(man)) | {"parche": {"tipo": "lora", "archivo": "red-1.gguf", "bytes": len(lora), "sha256": h(lora), "escala": "1.0", "fuentes": [f"{sitio}/1/{h(lora)}"], "etiqueta": "experimental"}}
    (publico / "1").mkdir()
    (publico / "1" / h(lora)).write_bytes(lora)
    ficha = json.dumps(nuevo, ensure_ascii=False).encode()
    desde, sha = aprobar(1, ficha, "Lo aprendido"), h(ficha)
    hora(f"aprobada la IA con lo aprendido: empieza dentro de {inicio(desde) - time.time():.0f} s. Desde aquí nadie toca nada")
    todos = ("servidor-a", "vecina", *(f"voluntario{i}" for i in range(VOLUNTARIOS)))
    r.espera("todos bajan el fichero antes de que haga falta", lambda: all(h(f.read_bytes()) == h(lora) for q in ("a", "vecina", *(f"voluntario{i}" for i in range(VOLUNTARIOS))) for f in [d / q / "modelos/red-1.gguf"] if f.exists() or time.sleep(0.2) or True), max(60, inicio(desde) - time.time() + 30))
    r.paso("cada ordenador baja solo lo aprendido, y es ese fichero", time.time() < inicio(desde) + 30, "antes de que empiece", f"{time.time() - inicio(desde):.0f} s después")
    r.espera(f"turno {desde}", lambda: turno() >= desde, max(60, inicio(desde) - time.time() + 30), 0.2)
    ahora = r.espera("contesta la IA mejorada", lambda: (y := pregunta())[0] == sha and y[1] and y, 120)
    hora("quien contesta a personas ya lo hace con lo aprendido")
    dice = r.espera("y la vecina", lambda: (m := a_la_vecina()) and m != antes[0] and m, 120)
    r.paso("la vecina contesta también con ella, y lo dice", dice == sha, sha[:12], dice[:12])
    r.espera("todos la han abierto", lambda: all(sha[:12] in lee(q) or "la red usa ya otra IA" in lee(q) for q in todos), 60)
    antes_van = [entregan(i) for i in range(VOLUNTARIOS)]
    r.espera("los voluntarios entregan trabajos hechos con ella", lambda: all(entregan(i) > antes_van[i] for i in range(VOLUNTARIOS)), 40 * dia)
    epoca = lambda t: (inicio(t) - R["contratos"]["genesis"]) // (7 * dia)

    def recibos(desde):
        """Los trabajos que tiene un puesto de ese turno en adelante: quién y con qué modelo."""
        base, l = R["puestos"][1]["url"], []
        for q in range(epoca(desde), epoca(turno()) + 1):
            for i in json.loads(r.get(f"{base}/v1/finales?epoca={q}&tipo=recibo"))["ids"]:
                try:
                    x = json.loads(c2.b64(json.loads(r.get(f"{base}/v1/objetos/{i}"))["c"]))
                except urllib.error.HTTPError as e:
                    if e.code != 425:  # los del turno que acaba de pasar no se enseñan todavía
                        raise
                    continue
                l += [(x["nodo"], x["manifiesto"])] if x["turno"] >= desde else []
        return l
    r.espera("los puestos tienen trabajos de los dos voluntarios, hechos ya con ella", lambda: len({q for q, m in recibos(desde) if m == sha}) == VOLUNTARIOS, 40 * dia)
    con = {m for _, m in recibos(desde)}
    r.paso("todos los trabajos que han cogido los puestos desde el cambio están hechos con lo aprendido", con == {sha}, sha[:12], con)
    # El motor de cada uno está abierto con lo aprendido puesto: se ve en su orden. El servidor que arbitra puede volver un rato a la de antes, para repasar lo que se hizo con ella: basta con verlo una vez.
    quienes, puesto = ("a", "vecina", *(f"voluntario{i}" for i in range(VOLUNTARIOS))), set()

    def abiertos():
        pregunta()  # si alguien pregunta, el servidor vuelve a la de ahora
        ordenes = [cs.leer(f) for f in pathlib.Path("/proc").glob("[0-9]*/cmdline")]
        puesto.update(q for q in quienes if any(b"llama" in c and f"{d / q}/modelos/red-1.gguf".encode() in c for c in ordenes))
        return len(puesto) == len(quienes)
    try:
        r.espera("el motor de cada uno abierto con ese fichero", abiertos, 60)
    except SystemExit:
        pass
    r.paso("el motor de cada uno está abierto con ese fichero", len(puesto) == len(quienes), quienes, puesto)

    # --- Y volver atrás: otra vigencia, con la ficha de antes ---
    desde = aprobar(2, (d / "ficheros/manifiesto.json").read_bytes(), "Se quita lo aprendido")
    hora(f"aprobado quitar lo aprendido: empieza dentro de {inicio(desde) - time.time():.0f} s")
    r.espera(f"turno {desde}", lambda: turno() >= desde, max(60, inicio(desde) - time.time() + 30), 0.2)
    dicen = r.espera("contestan otra vez con la de antes", lambda: (m := (pregunta()[0], a_la_vecina())) and set(m) == {antes[0]} and m, 180)
    r.paso("los dos que contestan vuelven a la IA de antes, y lo dicen", set(dicen) == {antes[0]}, antes[0][:12], dicen)
    r.espera("los dos voluntarios entregan trabajos hechos con la de antes", lambda: len({q for q, m in recibos(desde) if m == antes[0]}) == VOLUNTARIOS, 40 * dia)
    con = {m for _, m in recibos(desde)}
    r.paso("todos los trabajos desde ese turno están hechos sin lo aprendido", con == {antes[0]}, antes[0][:12], con)
    ordenes = [cs.leer(f) for f in pathlib.Path("/proc").glob("[0-9]*/cmdline")]
    quedan = [q for q in quienes if any(b"llama" in c and f"{d / q}/modelos/red-1.gguf".encode() in c for c in ordenes)]
    r.paso("nadie tiene ya el motor abierto con lo aprendido", not [q for q in quedan if q != "a"], "ninguno", quedan)
    hora("todos han vuelto a la IA de antes")
    malos = [x[-160:] for q in todos for x in lee(q).splitlines() if "level=ERROR" in x or "no cuadra" in x or "imposible" in x]
    r.paso("ningún error ni trabajo que no cuadre en los registros", not malos, "ninguno", malos[:5])
    log = lee("servidor-a")
    r.paso("el árbitro y quien contesta comparten el motor y han usado las dos", len({x.split("manifiesto=")[1].split()[0] for x in log.splitlines() if "la IA está en marcha" in x}) == 2, "dos", [x[-110:] for x in log.splitlines() if "la IA está en marcha" in x])
    r.fin(d, a.conservar, t0, ["cadena local", "azar de prueba", "modelo enano con pesos al azar", "un DIA de pocos segundos"])


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
