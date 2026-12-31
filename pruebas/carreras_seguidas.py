#!/usr/bin/env python3
"""¿Se paga una carrera que parte de donde acabó la anterior, aunque la IA de todos no haya cambiado todavía? Con procesos de verdad.

 1. Tres servidores con los nueve puestos y tres voluntarios. Un puesto abre una carrera, que parte de cero como la red, y acaba. Se apaga su mesa y se borra su carpeta.
 2. Otro puesto abre la siguiente, desde lo que aprendió la primera: dice a cuál sigue y con qué huella empieza. A la vez, otro abre una trampa, con más gente: dice que sigue a la primera y parte de
    otra cosa, hecha en casa.
 3. Se cierran sus semanas. Se paga la que sigue de verdad y no la trampa, aunque en la trampa se enseñe más. Lo rehacen «red comprobar» y el otro programa de cuentas, escrito aparte.

Es una SIMULACIÓN en una sola máquina: la cadena es una copia local (anvil), el azar es de prueba, un DIA dura 3 segundos, el modelo al que se enseña es minúsculo y con pesos al azar, y la IA de los
voluntarios es de mentira. Las carreras, las cuentas, los contratos y los programas son los de verdad.

  /root/herr/venv-entrenar/bin/python pruebas/carreras_seguidas.py [--red PROGRAMA] [--puertos 9501] [--dir CARPETA] [--conservar]
"""
import argparse, json, pathlib, shutil, signal, sys, time

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "mejora")]
import mejora_semanal as mj  # noqa: E402  (con otro Python se queja él, y dice cuál hace falta)
import contable2 as c2  # noqa: E402
import recorrido as r  # noqa: E402
import semana_ensenada as sem  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import paquetes as pq  # noqa: E402
from premios import semana as ps  # noqa: E402

h, hora = sem.h, sem.hora
MINUTOS = 0.7
BUENOS, OTROS = ("ana", "luis"), ("eva", "blas", "inma")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=9501)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    a = ap.parse_args()
    a.dir = a.dir or f"/tmp/carreras-seguidas-{int(sem.t0)}"
    print(__doc__.split("\n\n")[2].replace("\n", " "), flush=True)
    s = mj.Red(a)
    s.montar()
    d, x, k, dia = s.d, s.x, s.k, s.dia
    x.puertos |= {"segunda": a.puertos + 21, "trampa": a.puertos + 22}
    llaves = {n: json.loads((d / z / "claves.json").read_text())["puestos"][n] for z, ns in {"a": "036", "b": "147", "c": "258"}.items() for n in ns}
    for n, quien in {"0": "primera", "1": "segunda", "2": "trampa"}.items():
        (x.d / f"{quien}.clave").write_text(llaves[n] + "\n")
        (x.d / f"{quien}.clave").chmod(0o600)
    dir_de = lambda n: cu.Cuenta.de_fichero(x.d / f"{n}.clave").dir
    eslabones = lambda c: [ps.eslabon(l) for l in (c / "apuntes.jsonl").read_bytes().strip().split(b"\n")]
    tienen = lambda i: all(any(c["id"] == i and c["fin"] for c in json.loads(r.get(p["url"] + "/v1/carreras"))["carreras"]) for p in s.R["puestos"])

    # --- La primera ---
    x.puertos["oficial"] = a.puertos + 21
    r.espera("ha empezado la primera época", lambda: time.time() > s.gen + dia, 60)
    uno = sem.crear(x.d, x.d / "oficial", dir_de("primera"), minutos=MINUTOS, equipos_al_empezar=2)
    x.mesa("oficial", "primera")
    x.hasta("la mesa abre", lambda: x.mira("oficial", "/cabeza"), 30)
    for i, n in enumerate(BUENOS):
        x.equipo(n, "oficial", 10 + i)
    hora(f"empieza la primera, {uno['id'][:12]}…")
    x.hasta("la primera acaba", lambda: x.mira("oficial").get("fin"), 60 * MINUTOS + 200)
    es1 = eslabones(x.d / "oficial")
    r.espera("los nueve puestos la tienen entera", lambda: tienen(uno["id"]), 60)
    pasos = sum(e["paso"] for e in es1)
    shutil.copy(x.d / f"oficial/copias/paso-{pasos:05d}/anadido/adapter_model.safetensors", d / "sabe.safetensors")
    for n in list(x.ps):
        p = x.ps.pop(n)
        p.kill()  # sin su mesa, un equipo insiste un buen rato antes de irse
        p.wait()
    shutil.rmtree(x.d / "oficial")
    hora(f"acaba en su paso {pasos}, en la época {s.epoca(es1[-1]['ms'] / 1000)}. Apagada su mesa y borrada su carpeta")

    # --- La que la sigue, y la trampa ---
    formas = {n: tuple(f) for n, f in uno["formas"].items()}
    plano = pq.leer_copia(d / "sabe.safetensors", formas)
    de_casa = pq.guardar_copia(plano * 1.5, formas, d / "de-casa", "solo-pruebas", 16, 32)
    dos = sem.crear(x.d, x.d / "segunda", dir_de("segunda"), minutos=MINUTOS, equipos_al_empezar=2, anadido=str(d / "sabe.safetensors"), sigue_a=uno["id"], huella=es1[-1]["huella"])
    falsa = sem.crear(x.d, x.d / "trampa", dir_de("trampa"), minutos=MINUTOS, equipos_al_empezar=3, anadido=str(d / "de-casa/adapter_model.safetensors"), sigue_a=uno["id"])
    r.paso("la segunda dice a cuál sigue y con qué empieza, y su receta es la de siempre", (dos["sigue_a"], dos["parte_de"]) == (uno["id"], h((d / "sabe.safetensors").read_bytes())) and falsa["parte_de"] == de_casa and
           {ps.ajustes((x.d / n / "mesa.json").read_bytes())["receta"] for n in ("segunda", "trampa")} == {s.R["perfil"]["ensenar"]["receta"]}, "la misma receta", (dos.get("sigue_a"), dos.get("huella")))
    for n, quienes in {"segunda": BUENOS, "trampa": OTROS}.items():
        x.mesa(n, n)
        x.hasta(f"abre la mesa de la {n}", lambda n=n: x.mira(n, "/cabeza"), 30)
        for q in quienes:
            shutil.rmtree(x.d / f"equipo-{q}", ignore_errors=True)
            x.equipo(q, n, 20 + (*BUENOS, *OTROS).index(q))
    hora(f"empiezan la segunda, {dos['id'][:12]}…, que sigue a la primera, y la trampa, {falsa['id'][:12]}…, que solo lo dice")
    x.hasta("acaban las dos", lambda: x.mira("segunda").get("fin") and x.mira("trampa").get("fin"), 60 * MINUTOS + 200)
    es2, es3 = eslabones(x.d / "segunda"), eslabones(x.d / "trampa")
    r.espera("los nueve puestos tienen las dos enteras", lambda: tienen(dos["id"]) and tienen(falsa["id"]), 60)
    time.sleep(4)  # y lo que escribieron los equipos en el último paso
    de = lambda es: sorted({s.epoca(e["ms"] / 1000) for e in es if e["paso"]})
    e1, e2, e3 = de(es1), de(es2), de(es3)
    solas = [e for e in e2 if e not in e1]

    def cuanto(i, es):
        """Las fichas de cada semana, contadas con lo que ha guardado un puesto."""
        t = {}
        for e in de(es):
            ini, fin = (1000 * (s.gen + k * 7 * dia) for k in (e, e + 1))
            t[e] = sum(ps.ensenado(next(d.glob(f"a/*/carreras/{i}")), [y["id"] for y in es if y["ms"] < fin + 10000 * dia][-1], ini, fin).values())
        return t

    u2, u3 = cuanto(dos["id"], es2), cuanto(falsa["id"], es3)
    hora(f"la primera es de las épocas {e1}. Fichas de cada una: la segunda, {u2}; la trampa, {u3}")
    mas = [e for e in solas if u3.get(e, 0) > u2[e] > 0]
    r.paso("alguna semana la trampa enseña más: sin mirar de dónde parte, se pagaría ella", mas, "alguna", (u2, u3))
    for p in x.ps.values():
        p.kill()
        p.wait()
    shutil.rmtree(x.d / "segunda")
    shutil.rmtree(x.d / "trampa")

    # --- Las cuentas ---
    n, mal = {}, {}
    for e in range(max(e2) + 1):
        r.espera(f"se cierra la época {e}", lambda: k.leer("moneda", "proximaEpoca()") > e, 45 * dia + 7 * dia + 240, 0.5)
        t = r.get(f"{s.R['puestos'][0]['url']}/v1/epocas/{e}/resumen").decode()
        n[e] = next(y for y in t.splitlines() if y.startswith("n ")).split()
        y = r.corre([sys.executable, "-B", RAIZ / "pruebas/contable2.py", "--red", s.fred, "--puesto", s.R["puestos"][e % 9]["url"], "--epoca", e], mal=True, plazo=600)
        z = r.corre([s.red, "comprobar", "--red", s.fred, "--epoca", e, "--json"], mal=True, plazo=600)
        v = json.loads(z.stdout.strip().splitlines()[-1]) if not z.returncode else {}
        if y.returncode or not v.get("coincide") or v["sin_mirar"]:
            mal[e] = (y.stdout[-500:] + y.stderr[-500:], z.stdout[-500:] + z.stderr[-500:])
        hora(f"época {e} pagada: por enseñar, {n[e][5]} fichas de la carrera {n[e][1][:12]}" + ("" if e not in mal else ". ALGUNO DE LOS OTROS PROGRAMAS NO COINCIDE"))
    # Se le cuenta lo que enseña cada semana. Se crean monedas si enseñan al menos dos cuentas, y en la última puede que solo llegara a tiempo una.
    r.paso("la que sigue a otra se paga en sus semanas, y la red no ha cambiado de IA", solas and all((n[e][1], int(n[e][5])) == (dos["id"], u2[e]) for e in solas if u2[e] or n[e][1] != "-")
           and any(int(n[e][6]) for e in solas) and not k.aprobado("rv1/vigencia/1"), (dos["id"], u2), {e: n[e][1:] for e in solas})
    r.paso("la trampa no se paga ninguna semana", falsa["id"] not in {y[1] for y in n.values()}, "nunca", {e: y[1][:12] for e, y in n.items()})
    r.paso("«red comprobar» y el otro programa rehacen todas esas semanas y les sale lo mismo", not mal, "todas", mal)
    r.fin(d, a.conservar, sem.t0, ["cadena local", "azar de prueba", "IA de los voluntarios, de mentira", "modelo que se enseña, minúsculo y al azar", "un DIA de 3 segundos"])


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))  # si la paran, que no deje nada en marcha
    try:
        main()
    finally:
        for x in sem.CARRERA:
            for p in x.ps.values():
                p.kill()
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
