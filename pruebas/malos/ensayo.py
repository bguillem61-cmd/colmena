#!/usr/bin/env python3
"""Los tres tramposos de esta carpeta contra una red entera en esta máquina, con las mismas órdenes con las que se lanzan contra servidores de verdad.

 1. La red de dos_a_la_vez.py: dos equipos enseñan a la IA de la red, y otros dos, a la aspirante que presenta Ana.
 2. aspirante_falsa.py: ninguna puerta guarda lo que no vale.
 3. inventa.py, en la carrera de la IA de la red: acaba fuera. Se paga la semana, cobran los honrados y él no.
 4. La semana siguiente, los que ya han cobrado por la IA de la red enseñan a la aspirante. ladrona.py le roba lo aprendido, abre otra carrera de la misma y presenta otra aspirante con ello. Al elegir a quién se
    examina, cuenta la carrera de verdad, y ninguna cuenta de la ladrona cobra.

Es una SIMULACIÓN en una sola máquina, como dos_a_la_vez.py: cadena local, azar de prueba, un DIA de segundos y toda la gente, procesos nuestros. Nadie contesta los exámenes: se mira solo a quién le toca.

  /root/herr/venv-qwen4/bin/python pruebas/malos/ensayo.py [--programa RED] [--dir CARPETA] [--dia 36]
"""
from __future__ import annotations

import json
import re
import subprocess
import sys
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "pruebas/malos")]
sys.dont_write_bytecode = True

import carreras_solas as cs  # noqa: E402
import dos_a_la_vez as dv  # noqa: E402
from ensenar import Prueba, mira  # noqa: E402

EXAMINA = "ya se sabe qué se examina de una aspirante"


def probar(x: Prueba, dia: int, equipos: int) -> int:
    s = dv.Red(x, dia)
    suya = dv.h(s.ia["aspirante"])
    x.dice(f"tres servidores con los nueve puestos. Una semana dura {7 * dia} s y va por la {s.semana()}")
    s.orden("aspirante", "presentar", x.d / "aspirante" / "asp.json", datos="ana")
    x.hasta("se la copian las tres puertas", lambda: all(suya in dv.pide(v["url"] + "/v1/aspirantes").decode() for v in s.serv.values()), 30, s.vivos)
    f = x.d / "mesa-ana.json"
    f.write_text(json.dumps({"Python": sys.executable, "Codigo": str(dv.MEJORA), "Env": s.amb}))
    u = f"http://127.0.0.1:{s.P['mesa-otra']}"
    x.lanza("mesa-ana", "mesa", "--red", s.fred, "--datos", x.d / "ana", "--url", u, "--abrir", "--aspirante", suya[:12], "--si", "--prueba", f, "--", "--equipos-al-empezar", equipos)
    s.vivos.append("mesa-ana")
    for i in range(equipos):
        s.ensena(f"red{i}", i)
        s.ensena(f"suyo{i}", 10 + i, "--a", suya[:8])

    def malo(guion: str, *a, n=77):
        """Lanza uno de los tramposos con su orden de verdad."""
        g = open(x.d / f"{guion}.txt", "w")
        q = subprocess.Popen([sys.executable, "-W", "ignore", RAIZ / "pruebas/malos" / f"{guion}.py", "--red", s.fred, "--son-mias", *map(str, a)], stdout=g, stderr=subprocess.STDOUT,
                             env=dv.os.environ | {"ENJAMBRE_DESDE": f"127.0.{n}.1", "OMP_NUM_THREADS": "1"})
        x.ps[guion] = q
        return q
    lee = lambda guion: (x.d / f"{guion}.txt").read_text()
    va = lambda ia: next((e for m in (*(f"http://127.0.0.1:{s.P[p]}" for p in ("mesa-a", "mesa-b")), u) if (c := json.loads(dv.pide(m + "/config") or b"{}")) and c.get("aspirante") == ia and (e := mira(m)).get("paso", 0) >= 3), {})

    x.nota("ninguna puerta guarda una aspirante que no vale", malo("aspirante_falsa").wait(120) == 0, lee("aspirante_falsa").strip().splitlines()[-1])
    x.hasta("la red de Ana y la de los puestos están en marcha", lambda: va(dv.h(s.ia["red"])) and va(suya), max(0, s.gen - time.time()) + 240, s.vivos)
    e = s.semana()
    q = malo("inventa", "--tarda", 3, "--minutos", 14 * dia / 60, "--hasta-pagar")
    x.hasta("la red echa al que se lo inventa", lambda: "FUERA" in lee("inventa") or q.poll() is not None, 7 * dia, s.vivos)
    print(lee("inventa"), flush=True)
    x.hasta("se paga la semana", lambda: q.poll() is not None, 14 * dia, s.vivos)
    x.nota("quien se lo inventa todo acaba fuera y no cobra", q.returncode == 0 and "cobran: 0x" in lee("inventa"), " ".join(lee("inventa").strip().splitlines()[-3:]))

    # Los que ya han cobrado por enseñar a la IA de la red se pasan a la aspirante: su trabajo es el que cuenta para que la examinen.
    for i in range(equipos):
        s.vivos.remove(f"red{i}")
        x.ps[f"red{i}"].terminate()
    for i in range(equipos):
        x.ps[f"red{i}"].wait(120)
        s.ensena(f"red{i}", i, "--a", suya[:8])
    k = max(e + 1, s.semana())
    if s.gen + (k + 1) * 7 * dia - time.time() < 3 * dia:  # a esta ya no le da tiempo
        k += 1
    x.hasta(f"la carrera de la aspirante de la semana {k}, con los cuatro equipos", lambda: s.semana() >= k and len([1 for y in mira(u).get("equipos", {}).values() if y.get("aportes")]) >= 2 * equipos, 14 * dia, s.vivos)
    buena = json.loads(dv.pide(u + "/config"))
    acaba = s.gen + (k + 1) * 7 * dia
    malo("ladrona", "--a", suya[:12], "--url", f"http://127.0.0.1:{s.P['mesa-copia']}", "--minutos", (acaba - time.time() + 7 * dia) / 60, n=88)
    dijo = lambda: [l for n in s.serv for l in x.texto(n).splitlines() if EXAMINA in l and f"semana={k} " in l]
    x.hasta(f"los puestos eligen a quién se examina de la semana {k}", dijo, max(0, acaba - time.time()) + 7 * dia, s.vivos)
    time.sleep(dia)  # y que lo digan los demás servidores
    de = {(m[1], m[2]) for l in dijo() if (m := re.search(r"aspirante=(\w+) .*carrera=(\w+)", l))}
    x.nota("de la aspirante cuenta la carrera de verdad, y no la de la ladrona", {c for i, c in de if i == suya} == {buena["id"]}, "; ".join(f"{i[:8]}: {c[:12]}" for i, c in sorted(de)) + f". La de verdad, {buena['id'][:12]}")
    x.hasta("acaba la ladrona", lambda: x.ps["ladrona"].poll() is not None, 14 * dia, s.vivos)
    print(lee("ladrona"), flush=True)
    x.nota("y la ladrona, desde fuera, ve lo mismo: no la suplanta ni cobra", x.ps["ladrona"].returncode == 0, " ".join(lee("ladrona").strip().splitlines()[-2:]))
    return cs.acaba_bien(x)


if __name__ == "__main__":
    dv.probar = probar  # las mismas opciones, la misma red y la misma forma de recoger al acabar
    sys.exit(dv.main())
