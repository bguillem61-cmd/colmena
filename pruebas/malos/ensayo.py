#!/usr/bin/env python3
"""Los tres tramposos de esta carpeta contra una red entera en esta máquina, con las mismas órdenes con las que se lanzan contra servidores de verdad.

 1. La red de dos_a_la_vez.py: dos equipos enseñan a la IA de la red, y otros dos, a la aspirante que presenta Ana.
 2. aspirante_falsa.py: ninguna puerta guarda lo que no vale.
 3. inventa.py, en la carrera de la IA de la red: acaba fuera, y en lo que los puestos van a pagar de esa semana están los honrados y él no.
 4. La semana siguiente, ladrona.py roba lo que ha aprendido la aspirante, abre otra carrera de la misma y presenta otra aspirante con ello. Lo inventado no tiene respaldo, que es lo único que se paga.

No llega a ver dos cosas, porque aquí tardarían media hora: el pago, que sin exámenes espera cuarenta y cinco DIA, y que cuente la carrera de verdad y no la robada. Para eso la aspirante necesita a alguien que
cobrara siete semanas antes por enseñar a la IA de la red.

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
    q = malo("inventa", "--tarda", 3, "--minutos", 7 * dia / 60)
    x.hasta("el que se lo inventa acaba", lambda: q.poll() is not None, 7 * dia + 30, s.vivos)
    print(lee("inventa"), flush=True)
    x.nota("quien se lo inventa todo acaba fuera", q.returncode == 0, lee("inventa").strip().splitlines()[-1])
    tramposa = re.search(r"cuenta del tramposo: (0x\w+)", lee("inventa"))[1]
    cuentan = lambda: [json.loads(f.read_text())["unidades"] for f in x.d.glob(f"[abc]/**/carreras/{lee('inventa').strip().split()[-1]}/semana-*.json")]
    x.hasta("los puestos cuentan lo que se pagará de esa semana", cuentan, max(0, s.gen + (e + 1) * 7 * dia - time.time()) + 7 * dia, s.vivos)
    x.nota("en lo que se pagará de esa semana están los honrados, y él no", all(len(c) == equipos and tramposa not in {d.lower() for d in c} for c in cuentan()), f"{len(cuentan())} servidores; {cuentan()[0]}")

    # La semana siguiente ya hay algo publicado que robar.
    k = max(e + 1, s.semana())
    x.hasta(f"la carrera de la aspirante de la semana {k}", lambda: s.semana() >= k and json.loads(dv.pide(u + "/config") or b"{}").get("parte_de") and mira(u).get("paso", 0) >= 3, 7 * dia + 120, s.vivos)
    buena = json.loads(dv.pide(u + "/config"))
    acaba = s.gen + (k + 1) * 7 * dia
    q = malo("ladrona", "--a", suya[:12], "--url", f"http://127.0.0.1:{s.P['mesa-copia']}", "--minutos", (acaba - time.time() + 20 * dia) / 60, n=88)
    dijo = lambda: [l for n in s.serv for l in x.texto(n).splitlines() if EXAMINA in l and f"semana={k} " in l]
    x.hasta(f"los puestos dicen a quién se examina de la semana {k}, y la ladrona lo ve", lambda: dijo() and "examinan a" in lee("ladrona"), max(0, acaba - time.time()) + 18 * dia, s.vivos)
    time.sleep(dia)  # y que lo digan de todas
    q.terminate()  # lo demás que haría es esperar a cobrar
    print(lee("ladrona"), flush=True)
    de = {(m[1], m[2], int(m[3])) for l in dijo() if (m := re.search(r"aspirante=(\w+) .*carrera=(\w+) .*respaldo=(\d+)", l))}
    for i, c, r in sorted(de):
        x.dice(f"se examina a {i[:8]} por la carrera {c[:12]}{' (la de verdad)' if c == buena['id'] else ' (inventada)'}, con un respaldo de {r} fichas")
    # Sin nadie que haya cobrado siete semanas antes por enseñar a la IA de la red, el respaldo de todas es cero y nadie cobraría por ninguna. Entonces manda el trabajo, que se puede inventar: se dice, no se da por bueno.
    x.nota("nada de lo inventado tiene respaldo, que es lo único que se paga", de and all(r == 0 for _, c, r in de if c != buena["id"]))
    if any(r for *_, r in de):
        x.nota("de la aspirante cuenta la carrera de verdad", (suya, buena["id"]) in {(i, c) for i, c, _ in de})
    return cs.acaba_bien(x)


if __name__ == "__main__":
    dv.probar = probar  # las mismas opciones, la misma red y la misma forma de recoger al acabar
    sys.exit(dv.main())
