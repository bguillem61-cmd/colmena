#!/usr/bin/env python3
"""Una desconocida abre otra carrera de la misma aspirante (ladrona.py, tal cual): cinco cuentas suyas, sin tarjeta y sin enseñar nada, que cierran su primer paso antes que nadie. A la de verdad le tienen que seguir
enseñando, y su nota tiene que salir.

Visto el 31 de diciembre de 2026 en una red de prueba: la mesa de la aspirante dejó su carrera para seguir la de la desconocida, los tres que enseñaban se quedaron sin mesa, y esa semana no le enseñó nadie.

Es la red de relevo.py: una SIMULACIÓN en una sola máquina, con la cadena y el azar de mentira, un DIA de unos segundos y las dos IA diminutas; pero aprenden de verdad, y los exámenes también son de verdad.

  /root/herr/venv-qwen4/bin/python pruebas/malos/con_la_ladrona.py [--programa RED] [--dir CARPETA] [--dia 36] [--sin-nota] [--gente RED]        unos veinticinco minutos; con --sin-nota, ocho

Con --gente, quien enseña y la mesa de la aspirante llevan ese programa, y los servidores el otro: así se ve si basta con que cambien ellos.
"""
from __future__ import annotations

import json
import os
import signal
import subprocess
import sys
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "pruebas/malos")]
sys.dont_write_bytecode = True

import carreras_solas as cs  # noqa: E402
import dos_a_la_vez as dos  # noqa: E402
import relevo as rl  # noqa: E402


class Solos(rl.Solos):
    gente = None

    def lanza(s, nombre: str, *args):
        suyo, s.red = s.red, (args[0] in ("mesa", "ensena") and s.gente) or s.red
        try:
            return super().lanza(nombre, *args)
        finally:
            s.red = suyo


def probar(x, dia: int, hasta_la_nota: bool) -> int:
    s = rl.Red(x, dia)
    u = f"http://127.0.0.1:{s.P['mesa-otra']}"
    s.orden("aspirante", "presentar", x.d / "aspirante" / "asp.json", datos="otra-gente")
    x.hasta("las tres puertas tienen a la aspirante", lambda: all(s.ella in dos.pide(v["url"] + "/v1/aspirantes").decode() for v in s.serv.values()), 30, s.vivos)
    x.hasta("empieza la primera semana", lambda: s.semana() >= 0, 10 * dia, s.vivos)
    s.abre_ella(2)
    for i in range(3):
        s.ensena(f"red{i}", i)
    for i in range(2):
        s.ensena(f"suyo{i}", 10 + i, "--a", s.ella[:8])
    config = lambda c="": json.loads(dos.pide(u + "/config" + c) or b"{}")
    buena = x.hasta("la mesa de la aspirante abre su carrera", lambda: (c := config()).get("aspirante") == s.ella and c, 120, s.vivos)
    acaba = buena["relevo"]["hasta"] / 1000
    x.dice(f"carrera {buena['id'][:12]}, hasta dentro de {acaba - time.time():.0f} s. Llega la desconocida, antes de que nadie haya entregado nada")
    with open(x.d / "ladrona.txt", "w") as f:
        x.ps["ladrona"] = subprocess.Popen([sys.executable, "-W", "ignore", RAIZ / "pruebas/malos/ladrona.py", "--red", s.fred, "--son-mias", "--a", s.ella[:12], "--url", f"http://127.0.0.1:{s.P['mesa-copia']}",
                                            "--minutos", str((acaba - time.time() + 22 * dia) / 60)], stdout=f, stderr=subprocess.STDOUT, env=os.environ | {"ENJAMBRE_DESDE": "127.0.88.1", "OMP_NUM_THREADS": "1"})
    lee = lambda: (x.d / "ladrona.txt").read_text()
    x.hasta("la desconocida da sus pasos", lambda: "misma: carrera" in lee() and "paso 2" in lee(), 90, s.vivos)
    x.hasta("acaba la semana", lambda: time.time() > acaba - 3, 7 * dia + 30, s.vivos)
    time.sleep(8)
    e = json.loads(dos.pide(u + "/estado?c=" + buena["id"]) or b"{}")
    dentro = {c[:10]: q.get("aportes", 0) for c, q in (e.get("equipos") or {}).items()}
    x.nota("la mesa no ha dejado su carrera por la de la desconocida", "Hay otra carrera" not in x.texto("mesa-otra") and "la sigo" not in x.texto("mesa-otra"))
    x.nota("y los dos le han enseñado toda la semana", e.get("paso", 0) >= 10 and len(dentro) == 2 and min(dentro.values()) >= 5, f"{e.get('paso')} pasos; entregas de cada uno: {dentro}")
    if hasta_la_nota:
        n = x.hasta("los puestos aprueban la nota de la aspirante", lambda: next((n for k in range(s.semana() + 1) if (n := s.nota(k, s.ella))), None), 60 + 45 * dia, s.vivos)
        x.nota("y su nota sale", n.get("supera", 0) > 0, f"semana {n['semana']}, por la carrera {n['carrera'][:12]}: supera a la de la red en {n.get('supera', 0) / 1000:.1f} puntos")
        if n["semana"] == 0 and n["carrera"] != buena["id"]:
            x.dice("OJO: es por la carrera de la desconocida, que dice tener aprendido lo mismo. En las primeras semanas nadie ha cobrado aún por enseñar, y los puestos examinan la que más trabajo dice (docs/limites.md)")
        x.hasta("la desconocida acaba", lambda: x.ps["ladrona"].poll() is not None, 60 + 22 * dia, s.vivos)
        x.nota("ella no cobra nada", "BIEN: ninguna de sus cuentas ha cobrado nada" in lee())
    print("--- lo que dice ella\n" + lee(), flush=True)
    return cs.acaba_bien(x)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))
    sin = "--sin-nota" in sys.argv
    sys.argv = [a for a in sys.argv if a != "--sin-nota"]
    if "--gente" in sys.argv:
        i = sys.argv.index("--gente")
        Solos.gente = Path(sys.argv[i + 1]).resolve()
        del sys.argv[i:i + 2]
    rl.Solos, rl.probar = Solos, lambda x, dia, cobro: probar(x, dia, not sin)
    if "--dia" not in sys.argv:
        sys.argv += ["--dia", "36"]
    sys.exit(rl.main())
