"""Enseñar y llevar una mesa con el programa que instala la gente, de principio a fin y con procesos de verdad.

    /root/herr/venv-entrenar/bin/python pruebas/ensenar.py [--programa RED] [--dir CARPETA] [--minutos 1.6]

Lo que se ejecuta es lo que lleva el programa: su código de Python, sacado de dentro, y su Python, que se baja (120 MB la primera vez; con --dir se queda para la siguiente).
De mentira, porque aquí no hay tarjeta: el modelo, que es minúsculo y con pesos al azar, y por eso los equipos usan el PyTorch de este ordenador; el azar de los sorteos; los
pasos, de dos segundos; y que todo pasa en una sola máquina.

 1. «red mesa --abrir» abre una carrera firmando con la llave de un puesto.
 2. Otra persona pone una mesa que la sigue: «red mesa --de …».
 3. Dos personas enseñan: «red ensena --mesa …». Una solo conoce la mesa que sigue.
 4. A la mesa que abrió la carrera le cae un SIGKILL a mitad. La otra toma el mando y los equipos siguen.
 5. Al acabar: la misma huella para todos, lo hecho por cada uno consta en la cadena, el primer paso lo firmó el puesto, y los registros los comprueba el programa.
 6. A quien enseña le cae un SIGKILL: no queda nada suyo vivo.
"""

from __future__ import annotations

import argparse
import base64
import json
import os
import re
import secrets
import signal
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path
from unittest import mock

RAIZ = Path(__file__).resolve().parents[1]
MEJORA = RAIZ / "mejora"
sys.path[:0] = [str(MEJORA), str(MEJORA / "entrenar" / "pruebas")]

from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import ensayo_relevo as er  # noqa: E402
from enjambre import mesa as ms  # noqa: E402
from premios import semana  # noqa: E402

AZAR = "ab" * 32
abre = urllib.request.build_opener(urllib.request.ProxyHandler({})).open


class Prueba:
    def __init__(self, d: Path, red: Path):
        self.d, self.red, self.ps, self.t0, self.mal = d, red, {}, time.monotonic(), 0

    def dice(self, t: str) -> None:
        print(f"{time.monotonic() - self.t0:5.0f} s  {t}", flush=True)

    def nota(self, que: str, bien, detalle="") -> None:
        self.mal += not bien
        print(("  bien  " if bien else "  MAL   ") + que + (f": {detalle}" if detalle else ""), flush=True)

    def lanza(self, nombre: str, *args) -> subprocess.Popen:
        with open(self.d / f"{nombre}.txt", "a") as f:
            self.ps[nombre] = subprocess.Popen([str(self.red), *map(str, args)], stdout=f, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL)
        return self.ps[nombre]

    def texto(self, nombre: str) -> str:
        return (self.d / f"{nombre}.txt").read_text(errors="replace")

    def hasta(self, que: str, f, plazo=120.0, vivos=()):
        fin = time.monotonic() + plazo
        while not (r := f()):
            muerto = next((n for n in vivos if self.ps[n].poll() is not None), None)
            if muerto or time.monotonic() > fin:
                for n in self.ps:
                    print(f"--- {n}\n{self.texto(n)[-1800:]}")
                for f in self.d.rglob("registro.txt"):
                    print(f"--- {f}\n{f.read_text(errors='replace')[-2500:]}")
                raise SystemExit(f"LA PRUEBA SE PARA: no llega «{que}»" + (f"; {muerto} se ha cerrado" if muerto else ""))
            time.sleep(0.25)
        return r


def mira(url: str) -> dict:
    try:
        with abre(url + "/estado", timeout=3) as r:
            return json.loads(r.read())
    except (OSError, ValueError):
        return {}


def vivos(marca: str) -> list[str]:
    r = []
    for f in Path("/proc").glob("[0-9]*/environ"):
        try:
            if marca.encode() in f.read_bytes():
                r.append((f.parent / "cmdline").read_bytes().replace(b"\0", b" ").decode(errors="replace")[:120])
        except OSError:
            pass
    return r


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--programa", type=Path, help="el programa ya hecho; si no se dice, se compila")
    p.add_argument("--dir", type=Path, help="dónde se deja todo; si no se dice, en una carpeta que se borra")
    p.add_argument("--minutos", type=float, default=1.6)
    a = p.parse_args()
    tmp = None if a.dir else tempfile.TemporaryDirectory(prefix="ensenar-")
    d = (a.dir or Path(tmp.name)).resolve()
    d.mkdir(parents=True, exist_ok=True)
    red = a.programa and a.programa.resolve()
    if not red:
        red = d / "red"
        subprocess.run(["go", "build", "-o", red, "./cmd/red"], cwd=RAIZ, check=True)
    x = Prueba(d, red)
    try:
        return probar(x, a.minutos)
    finally:
        for q in x.ps.values():
            if q.poll() is None:
                q.terminate()
        for q in x.ps.values():
            try:
                q.wait(100)
            except subprocess.TimeoutExpired:
                q.kill()
        if tmp:
            tmp.cleanup()


def probar(x: Prueba, minutos: float) -> int:
    d, vez = x.d, secrets.token_hex(3)
    print("SIMULACIÓN en una sola máquina. De mentira: el modelo minúsculo, el azar de los sorteos y los pasos de dos segundos. El programa, su Python y su código son los de verdad.", flush=True)
    er.modelo(d)
    for f in d.glob("*.txt"):  # los de otra vez
        f.unlink()
    datos = {n: d / f"{n}-{vez}" for n in ("ana", "luis")} | {"puesto": d / "datos-puesto", "vecino": d / f"vecino-{vez}"}
    # La llave de un puesto, como la guarda un servidor.
    llaves = d / f"llaves-{vez}"
    llaves.mkdir()
    nueva = lambda: f"{secrets.randbelow(cu.N - 1) + 1:064x}"
    del_puesto = nueva()
    x64 = base64.urlsafe_b64encode(secrets.token_bytes(32)).decode().rstrip("=")
    (llaves / "claves.json").write_text(json.dumps({"v": 1, "servicio": nueva(), "puerta": nueva(), "nodo": nueva(), "arbitro": nueva(), "clave_x": x64, "puestos": {"3": del_puesto}}))
    (llaves / "claves.json").chmod(0o600)
    puesto = cu.Cuenta(int(del_puesto, 16)).dir

    p1, p2 = (next(er.puertos_libres()) for _ in range(2))
    u1, u2 = (f"http://127.0.0.1:{p}" for p in (p1, p2))
    serie = json.loads((MEJORA / "datos/grande/de_serie.json").read_text())["ajustes"]
    aj = {k: ms.AJUSTES[k] for k in serie} | er.AJUSTES | {"minutos": minutos, "equipos_al_empezar": 2}  # lo de serie, que «mesa --abrir» pone delante, es para el modelo grande
    ops = [y for n, v in aj.items() for y in ("--" + n.replace("_", "-"), str(v))]
    subprocess.run(["rm", "-rf", datos["puesto"] / "mesas"], check=True)  # el Python bajado sí vale de una vez para otra
    (d / "poco-disco.json").write_text('{"Disco": 1}')  # con el Python del programa, pero el modelo es minúsculo: no pide los 20 GB libres de los de verdad
    x.lanza("puesto", "mesa", "--abrir", "--prueba", d / "poco-disco.json", "--datos", datos["puesto"], "--puesto", 4, "--claves", llaves, "--url", u1, "--si", "--", "--config", d / "base" / "config.json", "--manifiesto", d / "man.json",
            "--banco", d / "banco.jsonl", "--lista", d / "lista.jsonl", "--azar", AZAR, "--nombre", "enana", "--relevo", json.dumps(er.RELEVO), *ops)
    x.hasta("la mesa del puesto está abierta", lambda: mira(u1), 300, ["puesto"])
    x.dice(f"abierta la carrera por el puesto 4, {puesto}")
    ligero = next((datos["puesto"] / "ensenar").glob("python-ligero-*")) / "bin" / "python3.12"
    otro = d / f"otro-python-{vez}.json"
    otro.write_text(json.dumps({"Python": str(ligero)}))
    x.lanza("vecino", "mesa", "--datos", datos["vecino"], "--de", u1, "--url", u2, "--si", "--prueba", otro)
    x.hasta("la mesa del vecino la sigue", lambda: mira(u2), 60, ["puesto", "vecino"])
    for i, (n, u) in enumerate((("ana", u1), ("luis", u2))):
        f = d / f"equipo-{n}-{vez}.json"
        f.write_text(json.dumps({"Python": sys.executable, "Env": [f"PYTHONPATH={MEJORA / 'entrenar' / 'pruebas'}", "OMP_NUM_THREADS=1", f"ENJAMBRE_DESDE=127.0.{20 + i}.1"],
                                 "Args": ["--base", str(d / "base"), "--filas", "16", "--lote", "8", "--maximo", "24", "--tipo", "f32", "--cpu", "--corrector", "diminuto:corregir_a_suertes"]}))
        x.lanza(n, "ensena", "--datos", datos[n], "--mesa", u, "--si", "--una", "--prueba", f)
    todos = ["puesto", "vecino", "ana", "luis"]
    cuenta = {n: x.hasta(f"{n} dice su cuenta", lambda n=n: re.search(r"cuenta (0x[0-9a-f]{40})", x.texto(n)), 60, todos)[1] for n in ("ana", "luis")}
    # Con trabajo repasado de los dos, para que sus votos pesen.
    e = x.hasta("seis pasos, y los dos con algún repaso bueno", lambda: (e := mira(u1)).get("paso", 0) >= 6 and all(e["equipos"].get(c, {}).get("buenos") for c in cuenta.values()) and e, 120, todos)
    x.dice(f"van {e['paso']} pasos con ana y luis; SIGKILL a la mesa que la abrió")
    x.ps["puesto"].kill()
    x.ps["puesto"].wait()
    time.sleep(1)
    quedan = vivos(f"RED_MESA_EN={datos['puesto']}")
    x.nota("al morir de golpe el programa que lleva la mesa, su Python muere con él", not quedan and not mira(u1), str(quedan or "nada vivo"))
    v = x.hasta("la del vecino toma el mando y cierra tres pasos más", lambda: (v := mira(u2)).get("manda") == v.get("yo") and v["paso"] >= e["paso"] + 3 and v, 90, ["vecino", "ana", "luis"])
    x.dice(f"manda la mesa del vecino, por el paso {v['paso']}")
    x.hasta("los dos equipos acaban", lambda: all(x.ps[n].poll() is not None for n in ("ana", "luis")), 60 * minutos + 120, ["vecino"])
    fin = x.hasta("la carrera ha acabado", lambda: (v := mira(u2)).get("fin") and v, 60, ["vecino"])

    print("\nLo que ha quedado:", flush=True)
    carpeta = next((datos["vecino"] / "mesas").glob("*/mesa.json")).parent
    apuntes = [ca.leer_apunte(json.loads(l)) for l in (carpeta / "apuntes.jsonl").read_text().splitlines()]
    primero = apuntes[0].quien
    x.nota("el primer paso lo firmó la llave del puesto, que no ha salido del programa", primero == puesto, primero)
    dentro = {n: sum(y["cuenta"] == c and y["peso"] > 0 for e in apuntes if e.tipo == "paso" for y in e.c["aportes"]) for n, c in cuenta.items()}
    for n, c in cuenta.items():
        hecho = json.loads((datos[n] / "ensenar" / f"hecho-{c}.json").read_text())
        x.nota(f"lo que el programa le dice a {n} es lo que consta en la cadena", x.ps[n].returncode == 0 and dentro[n] > 0 and sum(h["dentro"] for h in hecho.values()) == dentro[n], f"{dentro[n]} aportes dentro")
    # A lo que haría pasar a una cuenta de lo que se le puede pagar sin repasar le toca repaso seguro: el tope de las cuentas no le quita nada a nadie, aunque solo sean dos para repasarse.
    u, sin_tope = semana.ensenado(carpeta, apuntes[-1].id, 0, 1 << 60), lambda xs: {c: sum(y["fichas"] for y in xs if y["cuenta"] == c) for c in {y["cuenta"] for y in xs}}
    with mock.patch.object(semana, "unidades", sin_tope):
        entero = semana.ensenado(carpeta, apuntes[-1].id, 0, 1 << 60)
    x.nota("los dos cobran, y el tope de lo que nadie ha repasado no les quita nada", u == entero and all(u.get(c) for c in cuenta.values()), ", ".join(f"{n}, {u.get(c, 0)} fichas" for n, c in cuenta.items()))
    salidas = {n: json.loads(re.findall(r"fin: (\{.*\})", (datos[n] / "ensenar" / "registro.txt").read_text())[-1]) for n in cuenta}
    x.nota("todos acaban con la misma huella", {s["huella"] for s in salidas.values()} == {fin["huella"]}, fin["huella"][:16] + "…")
    codigo = max((datos["puesto"] / "ensenar" / "codigo").iterdir(), key=lambda c: c.stat().st_mtime) / "mejora"  # si se repite en la misma carpeta, puede quedar el de otra vez
    # El corrector de los equipos (diminuto.corregir_a_suertes) vive en un módulo que pide PyTorch, y el Python ligero no lo lleva: aquí va el mismo, suelto.
    (d / "suertes.py").write_text("import hashlib\n\n\nclass Nota:\n    def __init__(self, si):\n        self.robusta, self.limpia, self.estricta = si, True, si\n\n\n"
                                  "def corregir(_ejercicio, texto):\n    return Nota(hashlib.sha256(texto.encode()).digest()[0] % 2 == 0)\n")
    r = subprocess.run([ligero, "-s", "-m", "enjambre.cadena", "comprobar", carpeta, "--vocabulario", d / "base", "--corrector", "suertes:corregir"], cwd=codigo, capture_output=True, text=True,
                       env={"PATH": "/usr/bin:/bin", "PYTHONPATH": str(d), "PYTHONDONTWRITEBYTECODE": "1"}, timeout=120)
    dice = json.loads(r.stdout) if r.returncode == 0 else {}
    x.nota("el Python ligero del programa comprueba los registros y vuelve a poner todas las notas", dice.get("notas") and not dice["malas"], r.stderr.strip()[-300:] or f"{dice.get('apuntes')} apuntes, {dice.get('notas')} notas")

    # Y un corte de luz a quien enseña: en otra carrera no hace falta, basta con que esté vivo.
    x.lanza("ana", "ensena", "--datos", datos["ana"], "--mesa", u2, "--si", "--prueba", d / f"equipo-ana-{vez}.json")
    x.hasta("ana espera otra carrera", lambda: "Ahora no hay ninguna carrera" in x.texto("ana").split("SIN TARJETA")[-1], 30)
    x.ps["ana"].kill()
    x.ps["ana"].wait()
    x.ps["vecino"].terminate()
    x.nota("la mesa se cierra cuando se le pide", x.ps["vecino"].wait(60) == 0)
    quedan = [v for n in datos for v in vivos(f"={datos[n]}")]
    x.nota("no queda nada vivo", not quedan, str(quedan or ""))
    print("\n" + ("TODO BIEN" if not x.mal else f"HAY {x.mal} COSAS MAL"), flush=True)
    return int(x.mal > 0)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))
    sys.exit(main())
