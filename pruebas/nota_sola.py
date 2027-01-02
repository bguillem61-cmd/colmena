#!/usr/bin/env python3
"""¿Pone la red sola la nota de cada semana, y pasa lo aprendido a la IA de todos, sin que nadie dé ninguna orden? De principio a fin, con procesos de verdad.

 1. Tres servidores con los nueve puestos: uno es «nuestro» y los otros dos, de otra gente. Dos llevan mesa. Tres personas ponen «red ensena» y dos, «red nodo». Otra pregunta. Desde ahí, nadie toca nada.
 2. Sale una carrera sola. Al acabar la semana, a los tres equipos les toca examinar a la IA: paran, contestan, lo firman y siguen enseñando.
 3. Los puestos corrigen los tres exámenes, sacan la nota del medio, la firman seis y la anuncian. Las dos primeras semanas la IA mejora en lo que practica y empeora en lo que no: su nota es cero, dice por qué,
    y no se usa. En la siguiente mejora sin empeorar. Con esa nota aprobada, lo aprendido pasa a ser la IA de todos, y quien pregunta contesta ya con la nueva.
 4. Se apaga de golpe y se borra todo lo nuestro. Los puestos que quedan y los equipos vuelven a poner nota otra semana, y la IA de todos vuelve a cambiar.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, un DIA dura unos segundos, las respuestas de los exámenes son inventadas, el modelo al que se enseña es
minúsculo y con pesos al azar, y la IA que contesta es de mentira, aunque no abre si le falta el fichero de lo aprendido. Los contratos, los programas, el sorteo, los exámenes firmados, el corrector y las
notas son los de verdad.

  /root/herr/venv-entrenar/bin/python pruebas/nota_sola.py [--programa RED] [--dir CARPETA] [--dia 6] [--conservar]
"""
from __future__ import annotations

import argparse
import gzip
import hashlib
import json
import os
import re
import secrets
import shutil
import signal
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[1]
MEJORA = RAIZ / "mejora"
sys.path[:0] = [str(RAIZ / "pruebas"), str(MEJORA), str(MEJORA / "entrenar" / "pruebas")]
sys.dont_write_bytecode = True

import carreras_solas as cs  # noqa: E402
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
from ensenar import Prueba, abre  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import ensayo_relevo as er  # noqa: E402
from enjambre import mesa as ms  # noqa: E402
from premios import semana as ps  # noqa: E402

h = lambda b: hashlib.sha256(b).hexdigest()
PUESTOS = {"a": "0,3,6", "b": "1,4,7", "c": "2,5,8"}
EQUIPOS, VOLUNTARIOS = ("ana", "luis", "eva"), 2
CORRIGE = os.environ.get("RED_PYTHON") or "/root/herr/venv-grande/bin/python"  # el de los puestos: con Reasoning Gym


class Red:
    def __init__(s, x: Prueba, dia: int, inventa: dict):
        """`inventa`: lo que acierta cada equipo en su examen, antes y después."""
        s.x, d, red = x, x.d, x.red
        er.modelo(d)
        libres = er.puertos_libres()
        P = s.P = {n: next(libres) for n in ("cadena", "a", "b", "c", "mesa-a", "mesa-b", "puente")}
        r.RPC = f"http://127.0.0.1:{P['cadena']}"
        serie = json.loads((MEJORA / "datos/grande/de_serie.json").read_text())["ajustes"]
        aj = {k: ms.AJUSTES[k] for k in serie} | {k: v for k, v in er.AJUSTES.items() if k != "minutos"} | {"equipos_al_empezar": 1, "repasar_cada": 2, "copia_cada": 5, "lr": 3e-6}
        falso, suyo = r.manifiesto_falso(), json.loads((d / "man.json").read_text())  # una sola ficha para las dos cosas: contesta la IA de mentira, y se enseña al modelo minúsculo
        man = falso | {k: suyo[k] for k in ("fin", "prohibidas")} | {"modelo": falso["modelo"] | {"licencia": "MIT", "origen": "solo-pruebas"}}
        ops = [str(o) for o in ("--config", d / "base/config.json", "--banco", d / "banco.jsonl", "--lista", d / "lista.jsonl", "--relevo", json.dumps(er.RELEVO | {"joven": 0}),
                                *[y for n, v in aj.items() for y in ("--" + n.replace("_", "-"), v)])]
        (d / "man-red.json").write_bytes(json.dumps(man, ensure_ascii=False).encode())
        subprocess.run([sys.executable, "-m", "enjambre.mesa", "crear", "--carpeta", d / "patron", "--manifiesto", d / "man-red.json", "--azar", "00" * 32, *[str(y) for n, v in serie.items() for y in ("--" + n.replace("_", "-"), v)],
                        *[json.dumps(json.loads(o) | {"primera": "0x" + "0" * 40}) if o.startswith("{") else o for o in ops]], cwd=MEJORA, check=True, capture_output=True, env=os.environ | {"PYTHONPATH": str(MEJORA / "entrenar/pruebas")})
        receta = ps.ajustes((d / "patron/mesa.json").read_bytes())["receta"]
        r.lanza("anvil", [r.ANVIL, "--port", P["cadena"], "--chain-id", "42161", "--block-time", "1", "--silent"], d)
        r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)
        s.serv = {}
        for n, cuales in PUESTOS.items():
            s.serv[n] = {"url": f"http://127.0.0.1:{P[n]}", "publicas": json.loads(r.corre([red, "claves", "--id", n, "--datos", d / n, "--puestos", cuales]).stdout), "pais": "ES"}
            r.rpc("anvil_setBalance", s.serv[n]["publicas"]["servicio"], hex(10**18))
        s.fred = cs.red_nueva(d, red, s.serv, man, dia, {"parte": 700, "meta": 6000, "receta": receta}, "local")
        s.R = json.loads(s.fred.read_text())
        s.R["arbitros"] = [s.serv["b"]["publicas"]["arbitro"]]  # arbitra y contesta un servidor que no es nuestro
        s.R["contestadores"][0] |= {"nodo": s.serv["b"]["publicas"]["nodo"].lower(), "clave_x": s.serv["b"]["publicas"]["clave_x"]}
        s.fred.write_text(json.dumps(s.R, indent=1, ensure_ascii=False))
        s.k, s.dia, s.gen, s.azar = c2.Cadena(s.R), dia, s.R["contratos"]["genesis"], {}
        amb = ["OMP_NUM_THREADS=1", f"PYTHONPATH={MEJORA / 'entrenar' / 'pruebas'}"]
        (d / "carreras.json").write_text(json.dumps({"Python": sys.executable, "Env": amb, "Crear": ops, "Turno": 3}))
        os.environ |= {"RED_CARRERAS": str(d / "carreras.json"), "RED_PYTHON": CORRIGE, "RED_MEJORA": str(MEJORA), "RED_CORRECTOR": "diminuto:corregir_a_suertes", "RED_PYTHONPATH": str(MEJORA / "entrenar/pruebas"),
                       "NO_PROXY": "127.0.0.1", "no_proxy": "127.0.0.1"}
        for n, v in s.serv.items():
            x.lanza(n, "servidor", "--red", s.fred, "--datos", d / n, "--escucha", v["url"].split("//")[1], "--ficheros", d / "ficheros",
                    *(["--puerto-mesa", P["mesa-" + n]] if n != "c" else ["--sin-carreras"]), *(["--arbitro", "--contesta"] if n == "b" else []))
        for n, v in s.serv.items():
            r.espera(f"servidor {n}", lambda: r.get(v["url"] + "/v1/salud") == b"ok", 90)
        for i, n in enumerate(EQUIPOS):
            f = d / f"equipo-{n}.json"
            f.write_text(json.dumps({"Python": sys.executable, "Env": [*amb, f"ENJAMBRE_DESDE=127.0.{20 + i}.1"], "Busca": 1.5, "Examen": ["--inventar", inventa[n]], "Corrige": CORRIGE,
                                     "Args": ["--base", str(d / "base"), "--filas", "16", "--lote", "8", "--maximo", "24", "--tipo", "f32", "--cpu", "--corrector", "diminuto:corregir_a_suertes"]}))
            x.lanza(n, "ensena", "--red", s.fred, "--datos", d / n, "--si", "--prueba", f)
        for i in range(VOLUNTARIOS):
            r.corre([red, "cartera", "crear", "--datos", d / f"voluntario{i}", "--sin-contrasena"])
            x.lanza(f"voluntario{i}", "nodo", "--red", s.fred, "--datos", d / f"voluntario{i}", "--huecos", 1, "--estado", "2s")
        r.BASE = P["puente"] - 500
        x.lanza("puente", "puente", "--red", s.fred, "--datos", d / "cliente", "--puerto", P["puente"])
        s.clave = r.espera("puente", lambda: next((l.split("=")[1].strip() for l in x.texto("puente").splitlines() if "api_key" in l), None), 60)
        s.vivos = [*PUESTOS, *EQUIPOS, *(f"voluntario{i}" for i in range(VOLUNTARIOS)), "puente"]

    semana = lambda s, t=None: int((t or time.time()) - s.gen) // (7 * s.dia)
    fin = lambda s, e: s.gen + (e + 1) * 7 * s.dia

    def pregunta(s):
        """Con qué modelo contesta la IA de la red a una persona."""
        f = json.loads(r.pedir_puente("GET", "/v1/models", s.clave).read())["data"][0]
        x = json.loads(r.pedir_puente("POST", "/v1/chat/completions", s.clave, {"model": f["id"], "max_tokens": 20, "messages": [{"role": "user", "content": "uno dos tres"}]}).read())
        return x["choices"][0]["message"]["content"] and f["red"]["manifiesto"]

    def fichero(s, sha):
        for n in s.serv:
            try:
                b = r.get(f"{s.serv[n]['url']}/v1/ficheros/{sha}")
                if h(b) == sha:
                    return b
            except OSError:
                pass
        raise SystemExit(f"ninguna puerta da {sha}")

    def nota(s, e):
        """La nota aprobada de una semana, si la hay."""
        a = s.k.aprobado(f"rv1/nota/{e}")
        return a and json.loads(s.fichero(a if isinstance(a, str) else a[0]))

    def repite(s, n):
        """La cuenta entera de una nota, desde su paquete, con el programa que tiene cualquiera."""
        import io
        import tarfile
        d = s.x.d / f"paquete-{n['semana']}"
        tarfile.open(fileobj=io.BytesIO(s.fichero(n["examen"]))).extractall(d, filter="data")
        y = subprocess.run([CORRIGE, "-B", "-m", "premios.nota", "comprobar", d, "--ronda", str(n["ronda"]), "--azar", s.azar[n["semana"]], "--ensayo"], cwd=MEJORA, capture_output=True, text=True)
        if y.returncode:
            raise SystemExit(y.stderr)
        return json.loads(y.stdout)

    def examenes(s, n):
        """Lo que dice un servidor de los exámenes de estas semanas."""
        l = json.loads(r.get(f"{s.serv[n]['url']}/a{int(PUESTOS[n][0]) + 1}/v1/examenes"))["examenes"]
        s.azar |= {y["encargo"]["semana"]: y["azar"] for y in l}  # cuando se acaba su plazo ya no lo dicen
        return l

    def intruso(s):
        """Alguien que no ha enseñado nada manda a todos los puestos un examen perfecto, con su nombre y con el de otra persona. Dice qué le contestan."""
        yo, dicen = cu.Cuenta(secrets.randbelow(cu.N - 1) + 1), []
        for n in s.serv:
            e = s.examenes(n)[0]
            enc = e["encargo"]
            for quien in (yo.dir, e["orden"][0]):
                b = json.dumps(enc | {"cuenta": quien}, separators=(",", ":")).encode() + b"\n{}\n"
                f = yo.firmar(f"rv1/examen\nred: {enc['red']}\nsemana: {enc['semana']}\ncarrera: {enc['carrera']}\nsha256: {h(b)}")
                try:
                    dicen.append(abre(urllib.request.Request(f"{s.serv[n]['url']}/a{int(PUESTOS[n][0]) + 1}/v1/examenes/{enc['semana']}?cuenta={quien}&sha256={h(b)}&firma={f}", gzip.compress(b), method="POST"), timeout=20).status)
                except urllib.error.HTTPError as x:
                    dicen.append(json.loads(x.read())["error"])
        return dicen

    def otra_nota(s, desde, plazo):
        """La primera semana, desde una, que tiene nota aprobada que mejora."""
        def mira():
            for e in range(desde, max(desde, s.semana()) + 1):
                if (n := s.nota(e)) and n["mejora"] > 0:
                    return n
        return s.x.hasta(f"sale sola la nota de una semana, de la {desde} en adelante", mira, plazo, s.vivos)


def probar(x: Prueba, dia: int) -> int:
    print(re.sub(r"\s+", " ", __doc__[__doc__.index("Es una SIMULACIÓN"):__doc__.index("  /root")]), flush=True)
    # Los tres ven casi lo mismo. Uno exagera lo que ha mejorado: la nota es la del medio. Las semanas 0 y 1 mejora igual en lo suyo, y en lo que nadie practica acierta mucho menos que de fábrica.
    peor = lambda dentro: "/".join([dentro + ",0.8,0.3"] * 2 + [dentro])
    s = Red(x, dia, {"ana": peor("0.3,0.8"), "luis": peor("0.3,0.8"), "eva": peor("0.0,1.0")})
    antes = x.hasta("contesta la IA de ahora", s.pregunta, 60, s.vivos)
    x.dice(f"tres servidores, tres equipos, dos voluntarios y alguien que pregunta. Una semana dura {7 * dia} s y va por la {s.semana()}. Desde aquí nadie da ninguna orden")

    def comprobar(n):
        e = n["semana"]
        x.dice(f"aprobada sola la nota de la semana {e}, {(time.time() - s.fin(e)) / dia:.0f} DIA después de acabar: mejora {n['mejora'] / 1000:.2f} puntos")
        import io
        import tarfile
        t = tarfile.open(fileobj=io.BytesIO(s.fichero(n["examen"])))
        q = {m.name: t.extractfile(m).read() for m in t}
        cuentas = [f["cuenta"] for f in json.loads(q["firmas.json"])]
        suyas = {re.search(r"cuenta (0x[0-9a-f]{40})", x.texto(c))[1]: c for c in EQUIPOS}
        sorteo = next((y["orden"] for v in s.serv for y in s.examenes(v) if y["encargo"]["semana"] == e), EQUIPOS)  # en un ordenador muy cargado, a alguno puede no haberle comprobado nadie nada esa semana
        x.nota("la han examinado los tres primeros del sorteo, cada uno una vez", len(set(cuentas)) == min(3, len(sorteo)) and set(cuentas) <= set(suyas), ", ".join(suyas.get(c, c) for c in cuentas) + f", de {len(sorteo)}")
        x.nota("quien exagera no la cambia: es la del medio", 0 < n["mejora"] < 60_000, f"{n['mejora'] / 1000:.2f}")
        return e
    x.hasta("los puestos dicen qué se examina y a quién le toca", lambda: all(s.examenes(n) for n in s.serv), 60 + 20 * dia, s.vivos)
    dicen = s.intruso()
    x.nota("a quien no ha enseñado no le cogen un examen, ni con el nombre de otra persona", len(dicen) == 6 and dicen[::2] == ["sorteo"] * 3 and set(dicen[1::2]) <= {"firma", "repetido"}, " ".join(map(str, dicen)))
    mala = x.hasta("sale la nota de una semana en la que mejora en lo suyo y empeora en lo demás", lambda: s.examenes("b") and next((n for q in (0, 1) if (n := s.nota(q))), None), 60 + 30 * dia, s.vivos)
    x.nota("es cero, y dice por qué", mala["mejora"] == 0 and mala.get("empeora") is True, f"semana {mala['semana']}: mejora {mala['mejora']}, empeora {mala.get('empeora')}")
    v = s.repite(mala)
    a = v["examenes"][0]
    x.nota("quien repite la cuenta desde el paquete ve las dos cosas", v["mejora"] == 0 and v["empeora"] and a["despues"] - a["antes"] > 30 and a["fuera_antes"] - a["fuera_despues"] > 20,
           f"en lo suyo, de {a['antes']} a {a['despues']}; en lo que nadie practica, de {a['fuera_antes']} a {a['fuera_despues']}")
    e1 = comprobar(s.otra_nota(0, 60 + 40 * dia))
    uno = x.hasta("la IA de todos pasa a ser la nueva", lambda: (y := s.pregunta()) != antes and y, 60 + 25 * dia, s.vivos)
    x.dice("quien contesta a personas ya lo hace con lo aprendido")
    v = json.loads(s.fichero(uno))["parche"]
    x.nota("lo que se le ha sumado al modelo es lo que examinaron", v["aprendido"] == s.nota(e1)["despues"], v["aprendido"][:12] + "…")

    # --- Lo nuestro desaparece ---
    x.ps["a"].kill()
    x.ps["a"].wait()
    shutil.rmtree(x.d / "a")
    s.vivos.remove("a")
    del s.serv["a"]
    e = s.semana()
    x.dice(f"SIGKILL a todo lo nuestro, y borrado: el servidor con tres puestos y su mesa. Va por la semana {e}")
    n = s.x.hasta("los que quedan ponen otra nota, comparada ya con lo nuevo", lambda: next((n for q in range(e, s.semana() + 1) if (n := s.nota(q)) and n["mejora"] > 0 and n.get("antes") == v["aprendido"]), None), 60 + 45 * dia, s.vivos)
    e2 = comprobar(n)
    # Ahora, y no al final: para rehacer una semana hacen falta también los registros de las de antes a las que sigue, y los puestos los van borrando. En un ordenador lento, al final ya no estaban.
    # Dos notas que se comparan con lo mismo: la segunda vuelve a medir lo de la primera, y solo paga lo que añade. Los dos programas de cuentas rehacen lo que se pagó.
    def pareja():
        """La última semana ya cerrada que cumple eso y de la que quedan los trabajos: los puestos los borran 63 DIA después de que acabe, y rehacerla tarda. En un ordenador lento, de la primera ya no hay nada."""
        con, sale = {}, None
        for q in range(e1, s.k.leer("moneda", "proximaEpoca()")):  # las de antes no mejoran nada
            if y := s.nota(q):
                if (a := y.get("antes")) in con and time.time() < s.fin(q) + 53 * dia:
                    sale = q, y["mejora"], max(con[a])
                con.setdefault(a, []).append(y["mejora"])
        return sale
    e3, dice, alta = x.hasta("se cierra una semana con una nota que se compara con lo mismo que otra de antes", pareja, 60 + 60 * dia, s.vivos)
    t = r.get(f"{s.serv['b']['url']}/a2/v1/epocas/{e3}/resumen").decode()
    l = next(y for y in t.splitlines() if y.startswith("n ")).split()
    x.nota("de la segunda solo se paga lo que añade", l[3] != "-" and int(l[4]) == min(10_000, max(0, dice - alta)), f"semana {e3}: su nota dice {dice}, la de antes {alta}, y se pagan {l[4]} milésimas")
    for que, o in (("el otro programa de cuentas", [sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", s.fred, "--puesto", f"{s.serv['b']['url']}/a2", "--epoca", e3]), ("«red comprobar»", [x.red, "comprobar", "--red", s.fred, "--epoca", e3])):
        y = subprocess.run([str(z) for z in o], capture_output=True, text=True)
        x.nota(f"{que} rehace esa semana y le sale lo que se pagó", y.returncode == 0, ((y.stdout + y.stderr).strip().splitlines() or [""])[-1][:200])
    # Si esa semana se enseñó menos de la cuarta parte que en las de antes, la red no cambia la IA y espera a otra (interno/examenes, Poca). En un ordenador que se pone lento a mitad pasa: por eso tanto rato.
    dos = x.hasta("y la IA de todos vuelve a cambiar", lambda: (y := s.pregunta()) != uno and y, 60 + 90 * dia, s.vivos)
    nuevo = json.loads(s.fichero(dos))["parche"]["aprendido"]
    de = next((q for q in range(e1 + 1, s.semana() + 1) if (y := s.nota(q)) and y["despues"] == nuevo and y.get("antes") == v["aprendido"] and y["mejora"] > 0), None)
    x.nota("con lo aprendido después, que mejora a lo que ya usaba la red según la nota de su semana", de is not None and nuevo != v["aprendido"], f"semana {de}")
    # Cuánto se crea: la parte entera que dice la nota, y no la cuarta parte.
    x.hasta(f"se cierran las cuentas de la semana {e1}", lambda: s.k.leer("moneda", "proximaEpoca()") > e1, 60 + 35 * dia, s.vivos)
    t = r.get(f"{s.serv['b']['url']}/a2/v1/epocas/{e1}/resumen").decode()
    l = next(y for y in t.splitlines() if y.startswith("n ")).split()
    x.nota("y esa semana se creó según su nota", l[3] != "-" and int(l[4]) > 0, " ".join(l[3:]))
    suyas = [str(f.relative_to(x.d)) for f in x.d.rglob("decisiones.json")]  # ahí apunta el dueño de un servidor lo que permite a mano
    x.nota("ningún dueño de un servidor ha permitido nada a mano", not suyas, ", ".join(suyas) or "ningún permiso apuntado")
    return cs.acaba_bien(x)


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--programa", type=Path)
    p.add_argument("--dir", type=Path)
    p.add_argument("--dia", type=int, default=6, help="segundos de un DIA de los contratos; una semana son siete")
    p.add_argument("--conservar", action="store_true")
    a = p.parse_args()
    d = (a.dir or Path(f"/tmp/nota-sola-{int(time.time())}")).resolve()
    d.mkdir(parents=True)
    red = a.programa and a.programa.resolve()
    if not red:
        red = d / "red"
        subprocess.run(["go", "build", "-tags", "pruebas", "-o", red, "./cmd/red"], cwd=RAIZ, check=True)
    x = Prueba(d, red)
    try:
        return probar(x, a.dia)
    finally:
        for q in [*x.ps.values(), *r.vivos]:
            if q.poll() is None:
                q.terminate()
        for q in [*x.ps.values(), *r.vivos]:
            try:
                q.wait(20)
            except subprocess.TimeoutExpired:
                q.kill()
        if not a.conservar and not x.mal and sys.exc_info()[0] is None:
            shutil.rmtree(d, ignore_errors=True)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))
    sys.exit(main())
