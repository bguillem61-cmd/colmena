#!/usr/bin/env python3
"""Una desconocida abre otra carrera de la misma IA (ladrona.py, tal cual): cinco cuentas suyas, sin tarjeta y sin enseñar nada, que cierran su primer paso antes que nadie. A la de verdad le tienen que seguir
enseñando, y su nota tiene que salir.

Visto el 31 de diciembre de 2026 en una red de prueba: la mesa de la aspirante dejó su carrera para seguir la de la desconocida, los tres que enseñaban se quedaron sin mesa, y esa semana no le enseñó nadie.

Es la red de relevo.py: una SIMULACIÓN en una sola máquina, con la cadena y el azar de mentira, un DIA de unos segundos y las dos IA diminutas; pero aprenden de verdad, y los exámenes también son de verdad.

  /root/herr/venv-qwen4/bin/python pruebas/malos/con_la_ladrona.py [--programa RED] [--dir CARPETA] [--dia 36] [--sin-nota] [--gente RED]        unos veinticinco minutos; con --sin-nota, ocho

Así, a la aspirante la presenta alguien, y nadie tiene historia. Otras maneras:
  --de-casa     la IA viene en el programa: nadie la presenta. La red nace con una lista de gente que ya enseñaba, y uno de los dos que le enseñan está en ella
  --ya-cobro    la desconocida no lo es tanto: la cuenta con la que abre ya enseñaba, y más que cada uno de los otros dos. A la aspirante la presenta quien lleva su mesa
  --puesto      la mala lleva uno de los nueve puestos. A mitad de semana abre otra carrera de la IA de la red, con fecha de antes, pasos inventados y la cuenta conocida de su puesto. La nota la tiene que decidir una persona. Media hora
  --mezcla RED  como la primera, pero cinco puestos llevan ese programa, el de antes, y cuatro el nuevo; y los que enseñan están en la lista. Esa semana puede quedarse sin nota. La red tiene que seguir, y
                después, sin ella, salir la nota

Con --gente, quien enseña y la mesa de la aspirante llevan ese programa, y los servidores el otro: así se ve si basta con que cambien ellos.
"""
from __future__ import annotations

import datetime
import json
import os
import re
import signal
import subprocess
import sys
import tempfile
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "pruebas/malos")]
sys.dont_write_bytecode = True

import carreras_solas as cs  # noqa: E402
import dos_a_la_vez as dos  # noqa: E402
import recorrido as r  # noqa: E402
import relevo as rl  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402


class Solos(rl.Solos):
    gente = viejos = None  # otro programa para quien enseña y la mesa de la aspirante; y para el servidor de los cinco puestos

    def lanza(s, nombre: str, *args):
        suyo, s.red = s.red, (args[0] in ("mesa", "ensena") and s.gente) or (args[0] == "servidor" and nombre == "a" and s.viejos) or s.red
        try:
            return super().lanza(nombre, *args)
        finally:
            s.red = suyo


def cuenta_de(x, quien: str) -> str:
    """La de la cartera de alguien, que se crea antes que la red: así puede estar en su lista."""
    r.corre([x.red, "cartera", "crear", "--datos", x.d / quien, "--sin-contrasena"])
    return json.loads(r.corre([x.red, "cartera", "ver", "--datos", x.d / quien, "--json"]).stdout)["cuenta"].lower()


def con_ella_dentro(d: Path) -> Path:
    """El programa, con la aspirante diminuta entre las que trae."""
    dos.aprendiz.aspirante(d / "dentro" / "aspirante", "aspirante", "falso:solas:1")  # sale siempre igual: es la misma que usará la red
    (d / "cambia.json").write_text(json.dumps({"Replace": {str(RAIZ / "mejora/datos/aspirantes/de-prueba.json"): str(d / "dentro/aspirante/asp.json")}}))
    subprocess.run(["go", "build", "-tags", "pruebas", "-overlay", d / "cambia.json", "-o", d / "programa", "./cmd/red"], cwd=RAIZ, check=True)
    return d / "programa"


def config(u: str, c="") -> dict:
    return json.loads(dos.pide(u + "/config" + c) or b"{}")


def van(u: str, carrera: str) -> tuple[int, dict]:
    """(pasos, {equipo: lo que ha entregado}) de una carrera, según una mesa."""
    e = json.loads(dos.pide(f"{u}/estado?c={carrera}") or b"{}")
    return e.get("paso", 0), {c[:10]: q.get("aportes", 0) for c, q in (e.get("equipos") or {}).items()}


def salidas(x, quienes) -> dict:
    """Cuántas veces ha dejado cada uno una carrera por otra que le parece mejor, según su registro. Si su mesa tarda en contestar, en un ordenador muy cargado, también se va un rato, y no es por la regla: aquí tres minutos son tres segundos."""
    return {q: len(re.findall(r"dejo la carrera [0-9a-f]{12}: hay otra en la que conviene estar", (x.d / q / "registro.txt").read_text(errors="replace"))) for q in quienes}


def primera_salida(x, quien):
    """Cuándo se fue por primera vez a otra que le parecía mejor, o None."""
    m = re.search(r"(\d{4}/\d\d/\d\d \d\d:\d\d:\d\d) dejo la carrera [0-9a-f]{12}: hay otra en la que conviene estar", (x.d / quien / "registro.txt").read_text(errors="replace"))
    return m and datetime.datetime.strptime(m[1], "%Y/%m/%d %H:%M:%S")


def primera_entrega(x, quien):
    """Cuándo entregó algo por primera vez, según lo que dice su pantalla, que solo pone la hora."""
    m = re.search(r"(\d{4}/\d\d/\d\d \d\d:\d\d:\d\d) entro en la carrera", (x.d / quien / "registro.txt").read_text(errors="replace"))
    entra = datetime.datetime.strptime(m[1], "%Y/%m/%d %H:%M:%S")
    hora = re.search(r"^(\d\d:\d\d:\d\d)  .*: 1 aporte entregado", x.texto(quien), re.M)[1]
    sale = datetime.datetime.combine(entra.date(), datetime.time.fromisoformat(hora))
    return sale if sale >= entra else sale + datetime.timedelta(days=1)


def llega(x, s, a: str, minutos: float, con=None) -> None:
    """La desconocida, en otro proceso. `a`: a qué IA le abre la otra carrera."""
    with open(x.d / "ladrona.txt", "w") as f:
        x.ps["ladrona"] = subprocess.Popen([sys.executable, "-W", "ignore", RAIZ / "pruebas/malos/ladrona.py", "--red", s.fred, "--son-mias", "--a", a[:12], "--url", f"http://127.0.0.1:{s.P['mesa-copia']}",
                                            "--minutos", str(minutos), *(["--con", con] if con else [])], stdout=f, stderr=subprocess.STDOUT, env=os.environ | {"ENJAMBRE_DESDE": "127.0.88.1", "OMP_NUM_THREADS": "1"})


def probar(x, dia: int, hasta_la_nota: bool, como: str) -> int:
    lista, con = None, None
    if como in ("de-casa", "ya-cobro", "mezcla"):
        lista = {cuenta_de(x, q): 1000 for q in ("suyo0", "red0", "red1", *(("suyo1",) if como != "de-casa" else ()))}
    if como == "ya-cobro":
        con = x.d / "tramposa.clave"
        lista[cu.Cuenta.de_fichero(con).dir] = 1500
    if como == "mezcla":
        dos.PUESTOS = {"a": "0,2,4,6,8", "b": "1,5", "c": "3,7"}
    s = rl.Red(x, dia, lista)
    u = f"http://127.0.0.1:{s.P['mesa-otra']}"
    if como != "de-casa":
        s.orden("aspirante", "presentar", x.d / "aspirante" / "asp.json", datos="otra-gente")
        x.hasta("las tres puertas tienen a la aspirante", lambda: all(s.ella in dos.pide(v["url"] + "/v1/aspirantes").decode() for v in s.serv.values()), 30, s.vivos)
    x.hasta("empieza la primera semana", lambda: s.semana() >= 0, 10 * dia, s.vivos)
    s.abre_ella(2)
    for i in range(3):
        s.ensena(f"red{i}", i)
    for i in range(2):
        s.ensena(f"suyo{i}", 10 + i, "--a", s.ella[:8])
    buena = x.hasta("la mesa de la aspirante abre su carrera", lambda: (c := config(u)).get("aspirante") == s.ella and c, 120, s.vivos)
    acaba = buena["relevo"]["hasta"] / 1000
    x.dice(f"carrera {buena['id'][:12]}, hasta dentro de {acaba - time.time():.0f} s. Llega la desconocida, antes de que nadie haya entregado nada")
    llega(x, s, s.ella, (acaba - time.time() + (2 if como == "mezcla" else 22) * dia) / 60, con)
    lee = lambda: (x.d / "ladrona.txt").read_text()
    x.hasta("la desconocida da sus pasos", lambda: "misma: carrera" in lee() and "paso 2" in lee(), 90, s.vivos)
    x.hasta("acaba la semana", lambda: time.time() > acaba - 3, 7 * dia + 30, s.vivos)
    time.sleep(8)
    pasos, dentro = van(u, buena["id"])
    x.nota("la mesa no ha dejado su carrera por la de la desconocida", "Hay otra carrera" not in x.texto("mesa-otra") and "la sigo" not in x.texto("mesa-otra"))
    x.nota("y los dos le han enseñado toda la semana", pasos >= 10 and len(dentro) == 2 and min(dentro.values()) >= 5, f"{pasos} pasos; entregas de cada uno: {dentro}")
    n = salidas(x, ("suyo0", "suyo1"))  # sin la regla se iban a la de ella, no les daba trabajo y volvían al rato
    if como != "de-casa":
        x.nota("sin irse ni un rato a la de ella", not any(n.values()), f"veces que la han dejado: {n}")
    else:
        # suyo1 acaba de llegar: no está en la lista. Mientras no haya entregado nadie conocido no tiene con qué distinguirlas, y puede pasar un rato en la de ella (docs/limites.md).
        x.nota("quien está en la lista no se va ni un rato a la de ella", n["suyo0"] == 0, f"veces que la han dejado: {n}")
        se_va, entrega = primera_salida(x, "suyo1"), primera_entrega(x, "suyo0")
        x.nota("quien acaba de llegar, una vez como mucho, y solo hasta que ve lo que entrega alguien conocido", n["suyo1"] == 0 or n["suyo1"] == 1 and se_va < entrega + datetime.timedelta(seconds=125),
               f"se va: {se_va and se_va.time()}; alguien conocido entrega: {entrega.time()}; lo que han entregado se vuelve a mirar cada dos minutos")
    if hasta_la_nota:
        nota(x, s, dia, como, buena, lee)
    print("--- lo que dice ella\n" + lee(), flush=True)
    return cs.acaba_bien(x)


def nota(x, s, dia: int, como: str, buena: dict, lee) -> None:
    if como == "mezcla":
        x.hasta("los puestos aprueban la nota de la IA de la red", lambda: s.nota(0), 60 + 45 * dia, s.vivos)
        x.nota("con cinco puestos viejos y cuatro nuevos, la IA de la red tiene su nota de esa semana", True)
        # Después ya no está la desconocida. No se pide la semana siguiente justa: con días de segundos, a los servidores les puede no dar tiempo a comprobar una carrera en su plazo, que son tres días.
        n = x.hasta("y la de la aspirante de alguna de las semanas siguientes", lambda: next((n for k in range(1, s.semana() + 1) if (n := s.nota(k, s.ella))), None), 60 + 80 * dia, s.vivos)
        x.nota("y después, sin la desconocida, la aspirante tiene la suya", n.get("supera", 0) > 0, f"semana {n['semana']}: supera a la de la red en {n.get('supera', 0) / 1000:.1f} puntos")
        m = s.nota(0, s.ella)
        x.dice("la de la primera semana, con dos carreras y dos programas: " + (f"salió por la {'buena' if m['carrera'] == buena['id'] else 'de la desconocida'}" if m else "no salió"))
        return
    n = x.hasta("los puestos aprueban la nota de la aspirante", lambda: next((n for k in range(s.semana() + 1) if (n := s.nota(k, s.ella))), None), 60 + 45 * dia, s.vivos)
    x.nota("y su nota sale", n.get("supera", 0) > 0, f"semana {n['semana']}, por la carrera {n['carrera'][:12]}: supera a la de la red en {n.get('supera', 0) / 1000:.1f} puntos")
    if como in ("de-casa", "ya-cobro"):
        x.nota("es de la primera semana, y por la carrera buena: los puestos miran dónde está la gente de la lista", n["semana"] == 0 and n["carrera"] == buena["id"])
    elif n["semana"] == 0 and n["carrera"] != buena["id"]:
        x.dice("OJO: es por la carrera de la desconocida, que dice tener aprendido lo mismo. En esta red no nace nadie con historia, y los puestos examinan la que más trabajo dice (docs/limites.md)")
    x.hasta("la desconocida acaba", lambda: x.ps["ladrona"].poll() is not None, 60 + 22 * dia, s.vivos)
    x.nota("ella no cobra nada", "BIEN: ninguna de sus cuentas ha cobrado nada" in lee())


def un_puesto(x, dia: int, hasta_la_nota: bool) -> int:
    """Uno de los nueve abre otra carrera de la IA de la red a mitad de semana. Nadie se mueve, los puestos piden que la nota la decida una persona y la red sigue pagando."""
    r.corre([x.red, "claves", "--id", "c", "--datos", x.d / "c", "--puestos", dos.PUESTOS["c"]])  # las de su servidor, antes que la red: su cuenta está en la lista
    k = json.loads((x.d / "c" / "claves.json").read_text())["puestos"]["8"]
    con = x.d / "puesto9.clave"
    con.write_text(k.removeprefix("0x") + "\n")
    con.chmod(0o600)
    mala = cu.Cuenta.de_fichero(con).dir
    s = rl.Red(x, dia, {cuenta_de(x, f"red{i}"): 1000 for i in range(3)} | {mala: 1000})
    la_red, mesas = dos.h(s.ia["red"]), [f"http://127.0.0.1:{s.P[m]}" for m in ("mesa-a", "mesa-b")]
    for i in range(3):
        s.ensena(f"red{i}", i)
    buena = x.hasta("un puesto abre la carrera de la semana", lambda: next((c for u in mesas if (c := config(u)).get("aspirante") == la_red and s.semana() == 0), None), 10 * dia + 120, s.vivos)
    acaba = buena["relevo"]["hasta"] / 1000
    x.hasta("va por la mitad", lambda: time.time() > acaba - 3.5 * dia and min(van(mesas[0], buena["id"])[1].values(), default=0) > 2, 7 * dia, s.vivos)
    antes = van(mesas[0], buena["id"])
    x.dice(f"carrera {buena['id'][:12]}, {antes[0]} pasos, y quedan {acaba - time.time():.0f} s. El puesto 9 abre otra, con fecha del principio de la semana")
    llega(x, s, la_red, (acaba - time.time() + 22 * dia) / 60, con)
    lee = lambda: (x.d / "ladrona.txt").read_text()
    x.hasta("da más pasos que la buena", lambda: any(int(l.split("paso ")[1].split(",")[0]) > antes[0] for l in lee().splitlines() if "misma: carrera" in l), 90, s.vivos)
    x.hasta("acaba la semana", lambda: time.time() > acaba - 3, 7 * dia + 30, s.vivos)
    time.sleep(8)
    for n, u in zip("ab", mesas):
        ya = van(u, buena["id"])
        x.nota(f"la mesa del servidor {n} no se ha movido", ya[0] > antes[0] + 3 and len(ya[1]) == 3, f"{ya[0]} pasos")
    x.nota("los tres han seguido en la buena hasta el final", all(ya[1].get(q, 0) >= v + 3 for q, v in antes[1].items()), f"entregas de cada uno: a la mitad, {antes[1]}; al acabar, {ya[1]}")
    n = salidas(x, [f"red{i}" for i in range(3)])
    x.nota("sin irse ni un rato a la del puesto malo", not any(n.values()), f"veces que la han dejado: {n}")
    if hasta_la_nota:
        piden = lambda: [q for q in s.serv if "la nota de la semana 0 no sale sola: hay dos carreras" in x.texto(q)]
        x.hasta("los tres servidores dicen que la decida una persona", lambda: len(piden()) == 3, 60 + 20 * dia, s.vivos)
        x.hasta("se cierran las cuentas de esa semana", lambda: s.k.leer("moneda", "proximaEpoca()") > 0, 120 + 45 * dia, s.vivos)
        x.nota("la nota de esa semana no ha salido sola", not s.nota(0), f"la piden a una persona {', '.join(piden())}")
        c, ensenan, cobran, *_ = rl.lo_pagado(r.get(f"{s.serv['b']['url']}/a2/v1/epocas/0/resumen").decode().splitlines())
        x.nota("y la red ha seguido pagando", True, f"cuentas cerradas; por enseñar, carrera {c}: enseñaron {ensenan} y cobraron {cobran}")
        if c != buena["id"][:8]:
            x.dice("OJO: aquí no ha decidido nadie, y sin nota se paga la cuarta parte a la que más trabajo dice, que es la inventada (docs/limites.md)")
    print("--- lo que dice el puesto malo\n" + lee(), flush=True)
    return cs.acaba_bien(x)


def toma(que: str, con_valor=False):
    """Una opción de aquí, que relevo.py no conoce."""
    if que not in sys.argv:
        return None
    i = sys.argv.index(que)
    v = sys.argv[i + 1] if con_valor else True
    del sys.argv[i:i + 1 + con_valor]
    return v


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))
    sin, gente, viejos = toma("--sin-nota"), toma("--gente", True), toma("--mezcla", True)
    como = next((q for q in ("de-casa", "ya-cobro", "puesto") if toma("--" + q)), "mezcla" if viejos else "")
    Solos.gente, Solos.viejos = gente and Path(gente).resolve(), viejos and Path(viejos).resolve()
    if como == "de-casa":  # no vale cualquier programa: la aspirante tiene que ir dentro
        toma("--programa", True)
        aparte = tempfile.TemporaryDirectory(prefix="de-casa-")
        sys.argv += ["--programa", str(con_ella_dentro(Path(aparte.name)))]
    rl.Solos, rl.probar = Solos, lambda x, dia, _: un_puesto(x, dia, not sin) if como == "puesto" else probar(x, dia, not sin, como)
    if "--dia" not in sys.argv:
        sys.argv += ["--dia", "45"]  # con 36, en un GitHub muy cargado, a los servidores no les daba tiempo a corregir el examen de la aspirante
    sys.exit(rl.main())
