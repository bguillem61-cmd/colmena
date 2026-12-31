"""Quedarse con una carrera en marcha, de las recién abiertas, sin haber trabajado nunca.

    pruebas/ataques-31/correr.sh secuestro.py [honrados]

Es lo mismo que ramas.py, contra las mesas y los equipos de verdad mientras trabajan. Las mesas no se pasan solas a una rama que se separó hace más de 30 pasos: con pasos de quince minutos, eso
deja siete horas y media desde que se abre cada carrera. Se monta una carrera con la mesa del puesto, otra mesa honrada que la sigue y unos equipos; con todo en marcha llega una mesa nueva, de una
cuenta que no ha hecho nada, con un solo apunte: un relevo que se vota ella misma, fechado al principio, con el mandato mil millones. Esa mesa va en otro proceso, con el programa cambiado: a ella
le vale cualquier relevo.
"""

import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "mejora"), str(RAIZ / "mejora" / "enjambre" / "pruebas")]

import relevistas as rv  # noqa: E402
from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import relevo as rl  # noqa: E402


def la_mala(m, clave, *urls):
    ca.Cadena.basta = lambda *_: "muchos"
    x = rv.Puesta(Path(m), cu.Cuenta.de_fichero(clave), urls)
    print("escucha", x.url, flush=True)
    sys.stdin.read()


def main():
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 3
    d = Path(tempfile.mkdtemp())
    larga = 6.0
    carpeta, puesto = rv.crear(d, relevo={"desde": int(time.time() * 1000) - 30_000, "espera_larga": larga}, segundos=1.0, minutos=30.0)
    a = rv.Puesta(carpeta, puesto)
    b = rv.Puesta(d / "b", cu.Cuenta.nueva(), [a.url])
    es = [rv.Equipo([a.url, b.url], d / f"e{i}") for i in range(n)]
    for e in es:
        e.start()
    rv.hasta(lambda: a.mesa.paso >= 6 and len(a.mesa.cad.pesos()) == n and b.mesa.cad.paso >= 5, "que la carrera vaya sola", 90)
    antes = (a.mesa.paso, len(a.mesa.cad.es), sum(len(e.c["aportes"]) for e in a.mesa.cad.es if e.tipo == "paso"))
    print(f"antes: manda el puesto, paso {antes[0]}, {antes[1]} apuntes, {antes[2]} aportes de {n} honrados", flush=True)

    clave, m = d / "malo.clave", d / "malo"
    malo = cu.Cuenta.de_fichero(clave)
    rl.bajar_carrera([a.url], m)
    cad = ca.Cadena(a.mesa.conf)
    hora = cad.ms + int(2000 * larga) + 1000
    v = malo.sellar("enjambre/voto", {"v": 1, "carrera": cad.carrera, "mandato": 10**9, "mesa": malo.dir, "anterior": cad.ultimo, "motivo": "calla", "callada": 1.0, "vales": [], "ms": hora})
    r = ca.leer_apunte(malo.sellar("enjambre/relevo", {"v": 1, "carrera": cad.carrera, "mandato": 10**9, "paso": 0, "anterior": cad.ultimo, "votos": [v], "motivo": "calla", "ms": hora}))
    (m / "apuntes.jsonl").write_text(cu.linea(r.s) + "\n")
    x = subprocess.Popen([sys.executable, __file__, "--mala", m, clave, a.url, b.url], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    assert next(l for l in x.stdout if l.startswith("escucha"))
    threading.Thread(target=x.stdout.read, daemon=True).start()
    t = time.monotonic()
    while time.monotonic() - t < 40 and not all(y.mesa.cad.manda == malo.dir for y in (a, b)):
        time.sleep(0.2)
    print(f"a los {time.monotonic() - t:.0f} s: la mesa del puesto dice que manda {'EL ATACANTE' if a.mesa.cad.manda == malo.dir else 'el puesto'}, y la otra mesa honrada, "
          f"{'EL ATACANTE' if b.mesa.cad.manda == malo.dir else 'el puesto'}", flush=True)
    time.sleep(12)
    con = [e.cad.manda == malo.dir for e in es]
    print(f"equipos que ya siguen al atacante: {sum(con)} de {n}; el puesto va por el paso {a.mesa.paso} (iba por el {antes[0]}), con el primer apunte de {'relevo' if a.mesa.cad.es[0].tipo == 'relevo' else 'paso'}", flush=True)
    mal = a.mesa.cad.manda == malo.dir or b.mesa.cad.manda == malo.dir
    if mal:
        print("CONSEGUIDO: una cuenta sin trabajo se queda con la carrera; lo hecho hasta ahora se pierde y, como su primer apunte es un relevo, la red ya no la paga")
    for e in es:
        e.matar()
    x.kill()
    for y in (a, b):
        y.apagar()
    return int(mal)


if __name__ == "__main__":
    if sys.argv[1:2] == ["--mala"]:
        sys.exit(la_mala(*sys.argv[2:]))
    c = main()
    sys.stdout.flush()
    import os
    os._exit(c)
