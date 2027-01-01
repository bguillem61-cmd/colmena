#!/usr/bin/env python3
"""A una aspirante se le enseña semana tras semana sin depender de quien la presentó, y lo que se practica sale de lo que se acertó la semana anterior.

 1. La red de dos_a_la_vez.py: nace con una IA, y otra persona, Ana, presenta otra. Ana le abre carrera: «red mesa --abrir --aspirante». Luis la copia: «red mesa --aspirante».
 2. Acaba la semana. Los puestos abren la carrera siguiente de la IA de la red, y Ana, la de la suya. Cada una sigue a la de antes y dice qué se practica en ella, y uno de cada diez ejercicios es de sondeo.
 3. A mitad cae un SIGKILL a la mesa de Ana, y no vuelve. Luis toma el mando, y la carrera siguiente la abre él.
 4. Al pagar, los puestos rehacen la lista de lo que se practica con los registros de la carrera anterior, y fabrican otra vez los ejercicios. Una lista cambiada por alguien no cuadra.

Es una SIMULACIÓN en una sola máquina, como dos_a_la_vez.py: cadena local, azar de prueba, un DIA de segundos y toda la gente, procesos nuestros. Las dos IA son diminutas, pero aprenden de verdad.

  /root/herr/venv-qwen4/bin/python pruebas/cada_semana.py [--programa RED] [--dir CARPETA] [--dia 36] [--equipos 2]
"""
from __future__ import annotations

import json
import shutil
import subprocess
import sys
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[1]
sys.path[:0] = [str(RAIZ / "pruebas")]
sys.dont_write_bytecode = True

import carreras_solas as cs  # noqa: E402
import dos_a_la_vez as dv  # noqa: E402
from ensenar import Prueba, mira  # noqa: E402


def probar(x: Prueba, dia: int, equipos: int) -> int:
    s = dv.Red(x, dia)
    antes = {n: dv.aprendiz.examen(x.d / n) for n in s.ia}
    suya, roja = dv.h(s.ia["aspirante"]), dv.h(s.ia["red"])
    x.dice(f"tres servidores con los nueve puestos. Una semana dura {7 * dia} s y va por la {s.semana()}")
    s.orden("aspirante", "presentar", x.d / "aspirante" / "asp.json", datos="ana")
    x.hasta("se la copian las tres puertas", lambda: all(suya in dv.pide(v["url"] + "/v1/aspirantes").decode() for v in s.serv.values()), 30, s.vivos)
    f = x.d / "mesa-suelta.json"
    f.write_text(json.dumps({"Python": sys.executable, "Codigo": str(dv.MEJORA), "Env": s.amb}))
    u = {n: f"http://127.0.0.1:{s.P[p]}" for n, p in (("ana", "mesa-otra"), ("luis", "mesa-copia"), ("a", "mesa-a"), ("b", "mesa-b"))}
    for n in ("ana", "luis"):
        x.lanza("mesa-" + n, "mesa", "--red", s.fred, "--datos", x.d / n, "--url", u[n], *(["--abrir"] if n == "ana" else []), "--aspirante", suya[:12], "--si", "--prueba", f, *(["--", "--equipos-al-empezar", equipos] if n == "ana" else []))
        s.vivos.append("mesa-" + n)
    for i in range(equipos):
        s.ensena(f"red{i}", i)
        s.ensena(f"suyo{i}", 10 + i, "--a", suya[:8])

    def lleva(n: str, ia: str, semana: int):
        """Los ajustes de la carrera que lleva una mesa, si enseña a esa IA y es de esa semana."""
        c = json.loads(dv.pide(u[n] + "/config") or b"{}")
        return c if c.get("aspirante") == ia and int(c["relevo"]["hasta"] / 1000 - s.gen) // (7 * dia) == semana else None

    def en_marcha(ia: str, semana: int, quienes, pasos=4):
        return next((c for n in quienes if (c := lleva(n, ia, semana)) and mira(u[n]).get("paso", 0) >= pasos), None)

    e = max(0, s.semana())  # la red puede no haber empezado: la primera carrera es de la semana 0
    x.hasta("Ana y Luis tienen su mesa", lambda: all("con la cuenta " in x.texto("mesa-" + n) for n in ("ana", "luis")), 60, s.vivos)
    cuentas = {n: x.texto("mesa-" + n).split("con la cuenta ")[1].split(".")[0].lower() for n in ("ana", "luis")}
    dice = lambda c: ", ".join(f"{t} {k}" for t, ns in c.items() for k in ns)
    era, van = {}, []
    for k in range(3):
        for nombre, ia, quienes in (("la red", roja, "ab"), ("la aspirante", suya, ("ana", "luis"))):
            c = x.hasta(f"la carrera de {nombre} de la semana {e + k} avanza", lambda: en_marcha(ia, e + k, quienes), max(60, s.gen + (e + k + 1) * 7 * dia - time.time()), s.vivos)  # mientras dure su semana
            van.append(c)
            if k:
                x.nota(f"la de {nombre} sigue a la de la semana anterior", c.get("sigue_a") == era[ia]["id"])
                x.nota("y dice qué practica", bool(c.get("tareas")) and bool(c.get("sondeo")), f"{dice(c.get('tareas', {}))}. Sondea {dice(c.get('sondeo', {}))}")
            if ia == suya:
                x.nota("la abrió quien tocaba", c["relevo"]["primera"].lower() == cuentas["luis" if k == 2 else "ana"], "Luis, que la copiaba" if k == 2 else "Ana")
            era[ia] = c
        x.dice(f"semana {e + k}: las dos carreras en marcha")
        if k == 1:
            # Antes de que haya trabajo comprobado de alguien, una carrera no la puede tomar otra mesa: Luis la dejaría y abriría otra.
            x.hasta("los dos equipos de la aspirante tienen trabajo comprobado", lambda: (q := mira(u["luis"])).get("paso", 0) >= 20 and sum(y.get("aportes", 0) >= 3 for y in q.get("equipos", {}).values()) >= equipos, 5 * dia, s.vivos)
            x.ps["mesa-ana"].kill()
            x.ps["mesa-ana"].wait()
            s.vivos.remove("mesa-ana")
            p = mira(u["luis"]).get("paso", 0)
            x.hasta("sin Ana, la carrera sigue con la mesa de Luis", lambda: lleva("luis", suya, e + 1) and mira(u["luis"]).get("paso", 0) >= p + 3, 90, s.vivos)
            x.nota("a Ana se le va la luz, y la carrera sigue con la mesa de Luis", True, f"del paso {p} al {mira(u['luis'])['paso']}")

    # Los puestos comprueban las carreras con las que pagan: también que lo que practican salga de la de antes.
    una = van[2]  # la de la IA de la red en la segunda semana. De las aspirantes solo guardan lo que escribieron los equipos si les sobra disco, y en una máquina apurada no se comprueban
    comprobada = lambda c: next((n for n in s.serv for l in x.texto(n).splitlines() if "registros de una carrera comprobados" in l and c["id"] in l), None)
    x.hasta("los puestos comprueban la de la segunda semana", lambda: comprobada(una), 7 * dia, s.vivos)
    x.nota("ninguna deja de cuadrar", not any("no cuadran" in x.texto(n) for n in s.serv))
    d = next(x.d.glob(f"{comprobada(una)}/**/carreras/{una['id']}"))
    x.nota("queda apuntado que sus ejercicios son los que tocan", json.loads((d / "ejercicios.json").read_text()) == una["banco"])
    miden = [json.loads(f.read_text()) for f in x.d.glob(f"[abc]/**/carreras/{una['id']}/niveles.json")]
    x.nota("y los puestos que la han comprobado han medido lo mismo", miden and all(m == miden[0] for m in miden), f"{len(miden)} servidores, {miden[0]['pasos']} pasos: " + ", ".join(f"{t} {n}, {100 * b // r} de cada 100" for t, n, r, b, _ in miden[0]["medidas"] if r >= 64))
    otra = x.d / "cambiada" / una["id"]
    shutil.copytree(d, otra)
    shutil.copytree(d.parent / una["sigue_a"], otra.parent / una["sigue_a"])
    mira_lista = ("import json,sys; from pathlib import Path; from enjambre import registros as g; d=Path(sys.argv[1]); c=json.loads((d/'mesa.json').read_text()); exec(sys.argv[4]); "
                  "(d/'ejercicios.json').unlink(missing_ok=True); g._los_que_tocan(d, c, sys.argv[2], None, sys.argv[3])")
    prueba = lambda cambio: subprocess.run([sys.executable, "-c", mira_lista, otra, x.d / "red" / "asp.json", f"{s.gen}:{7 * dia}:{dia}", cambio], cwd=dv.MEJORA, capture_output=True, text=True)
    bien, mal = prueba("pass"), prueba("t = next(iter(c['sondeo'])); c['tareas'][t] = c['sondeo'].pop(t)")
    x.nota("con la lista que sale de la anterior cuadra, y con otra no", bien.returncode == 0 and "OJO" not in bien.stderr and "no es lo que sale" in mal.stderr, (mal.stderr.strip().splitlines() or [""])[-1][-120:] + bien.stderr[-300:])
    for n, c in (("red", van[-2]), ("aspirante", van[-1])):  # con los números de la tercera: lo de las dos anteriores sigue ahí
        dv.aprende(s, n, antes[n], max((m.parent for m in x.d.glob("*/**/mesas/*/mesa.json") if json.loads(m.read_text())["id"] == c["id"] and (m.parent / "estado.json").exists()), key=lambda d: json.loads((d / "estado.json").read_text())["paso"]))
    dv.el_cuaderno(s, [roja])
    return cs.acaba_bien(x)


if __name__ == "__main__":
    dv.probar = probar  # las mismas opciones, la misma red y la misma forma de recoger al acabar
    sys.exit(dv.main())
