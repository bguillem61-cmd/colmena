#!/usr/bin/env python3
"""Coge lo que ha aprendido una aspirante de verdad, que es público, y lo presenta como suyo con cuentas nuevas. No tiene que cobrar, ni quitarle el sitio a la de verdad.

  python3 pruebas/malos/ladrona.py --red red.json --son-mias --a NOMBRE --url http://MI-IP:8080 [--minutos 60]

Lo intenta de dos maneras a la vez, sin tarjeta:
1. Otra carrera de la misma aspirante, con su propia mesa.
2. Otra aspirante, «La ladrona», igual a la de verdad, que dice que parte de lo que la otra ya sabía. Solo si la de verdad va por su segunda semana: antes todavía no hay nada suyo publicado.
Las dos carreras las escribe ella sola. Cinco cuentas nuevas dicen que hacen más trabajo que nadie, con la solución de cada ejercicio, que es pública, y se lo dan por bueno unas a otras. Y en cada paso dice que
lo aprendido es lo que acaba de publicar la de verdad: en el examen, las dos sacarían lo mismo.

Hace falta que se pueda entrar por --url desde internet: por ahí bajan los puestos sus registros. Pide numpy, tokenizers y Reasoning Gym. Al acabar dice quién ha bajado qué, y el saldo de sus cuentas.
"""
import argparse
import json
import re
import sys
import tempfile
import threading
import time
from collections import Counter
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from _comun import RAIZ, abrir, carreras, dice, fichero, json_de, opciones, pide, presentar, saldo, sobre

sys.path.append(str(RAIZ / "pruebas/ataques-31"))
import _rama_que_cobra as rama  # noqa: E402

import aspirantes  # noqa: E402
from banco import gimnasio as gim  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import paquetes as pq  # noqa: E402

CUENTAS = 5


class Pluma(rama.Pluma):
    """Escribe soluciones buenas sin ningún modelo: las de la biblioteca, con relleno delante."""

    def grupo(self, i):
        e = self.notas.ejercicio(i)
        bien = self.t.encode("\n" + gim.canonica(self.banco[e]), add_special_tokens=False).ids
        r = [{"f": self.paja(self.largo - len(bien)) + bien if a < self.r // 2 else self.paja(self.largo), "x": "eog"} for a in range(self.r)]
        return {"e": e, "n": [self.notas.nota(e, y) for y in r], "r": r}


class Robada(rama.Rama):
    """Una carrera entera escrita a solas. `huella`: la de lo aprendido que dice que tiene en el último paso."""
    huella = ""

    def paso(self, manda, *a, **k):
        class Manda:
            dir = manda.dir
            sellar = staticmethod(lambda tipo, c: manda.sellar(tipo, c | {"huella": self.huella}))
        super().paso(Manda, *a, **k)


class Ladrona:
    def __init__(self, red: dict, conf: dict, urls: list[str], d: Path, cambia: dict, quita=(), cada=32):
        self.red, self.de, self.urls, self.d, self.cada, self.bajan, self.ojo = red, conf, urls, d, cada, Counter(), threading.Lock()
        self.malas = [cu.Cuenta.nueva() for _ in range(CUENTAS)]
        c = {k: v for k, v in conf.items() if k not in ("id", *quita)} | cambia | {"nombre": "la mia"}
        c["relevo"] = c["relevo"] | {"primera": self.malas[0].dir}
        self.conf = c | {"id": cu.sha(cu.linea(c).encode())}
        self.man, self.banco = (self._baja("/" + n, conf[k]) for n, k in (("manifiesto.json", "manifiesto"), ("banco.jsonl", "banco")))
        self.parte = self._baja("/" + pq.PARTE, conf["parte_de"]) if conf.get("parte_de") else b""
        (d / "voc.json").write_bytes(fichero(red, json.loads(fichero(red, conf["aspirante"]))["vocabulario"]))
        self.rama = Robada(self.conf, d, Pluma(self.conf, {x["id"]: x for x in map(json.loads, self.banco.splitlines())}, d / "voc.json", min(600, conf["ajustes"]["max_fichas"])))
        self.rama.guardar(self.man, self.banco)

    def _baja(self, ruta: str, sha: str) -> bytes:
        for u in self.urls:
            c, b = pide(u + ruta, espera=300)
            if c == 200 and cu.sha(b) == sha:
                return b
        raise SystemExit(f"ninguna de sus mesas da {ruta}")

    def pasos(self) -> int:
        """Escribe los pasos que habrían cabido hasta ahora, cada uno con lo aprendido que dice en ese momento la de verdad."""
        s, n, cad = int(1000 * self.de["ajustes"]["segundos"]), 0, self.rama.cad
        t = max(self.conf["relevo"]["desde"], cad.ms) + s
        while t < 1000 * time.time() - 2000 and n < 40:
            self.rama.huella = next((h for u in self.urls if (h := json_de(u + "/paso?desde=-1").get("huella"))), "") or self.rama.huella or self.de.get("huella") or "0" * 64
            with self.ojo:
                self.rama.paso(self.malas[0], self.malas, t, self.cada)
            t, n = t + s, n + 1
        return n

    def sirve(self, ruta: str, q: dict, quien: str) -> bytes | None:
        """Lo que contesta una mesa a quien solo lee."""
        with self.ojo:
            es = self.rama.cad.es
            if ruta == "/config":
                return cu.linea(self.conf).encode()
            if ruta == "/estado":
                return json.dumps({"fin": False, "paso": self.rama.cad.paso, "equipos": {k.dir: {"aportes": 9} for k in self.malas}}).encode()
            if ruta == "/apuntes":
                n = int(q.get("desde", ["0"])[0])
                if q.get("solo") == ["ids"]:
                    return json.dumps({"ids": [e.id for e in es[n:]]}).encode()
                return cu.linea({"apuntes": [e.s for e in es[n:n + 200]]}).encode()
        if ruta in ("/manifiesto.json", "/banco.jsonl"):
            return self.man if ruta[1] == "m" else self.banco
        if ruta == "/" + pq.PARTE:
            return self.parte
        n = q.get("ruta", [""])[0]
        if ruta == "/fichero" and re.fullmatch(r"respuestas/[\w-]+\.json", n) and (f := self.d / n).exists():
            self.bajan[quien] += 1
            return f.read_bytes()
        return None


def escuchar(las: dict[str, Ladrona], puerto: int) -> None:
    class Mesa(BaseHTTPRequestHandler):
        def do_GET(self):
            u = urlsplit(self.path)
            cual, _, ruta = u.path[1:].partition("/")
            b = las[cual].sirve("/" + ruta, parse_qs(u.query), self.client_address[0]) if cual in las else None
            self.send_response(404 if b is None else 200)
            self.send_header("Content-Length", str(len(b or b"")))
            self.end_headers()
            self.wfile.write(b or b"")

        def log_message(self, *_):
            pass
    threading.Thread(target=ThreadingHTTPServer(("0.0.0.0", puerto), Mesa).serve_forever, daemon=True).start()


def main() -> int:
    p = opciones(argparse.ArgumentParser(description=__doc__.splitlines()[0]))
    p.add_argument("--a", required=True, metavar="NOMBRE", help="a qué aspirante roba, por el principio de su nombre")
    p.add_argument("--url", required=True, help="la dirección de este ordenador, con su puerto, tal como se ve desde fuera")
    p.add_argument("--minutos", type=float, default=60)
    a = p.parse_args()
    red, fin, url = abrir(a), time.time() + 60 * a.minutos, a.url.rstrip("/")
    while not (l := carreras(red, a.a)):
        if time.time() > fin:
            raise SystemExit("esa aspirante no tiene ninguna carrera en marcha: no hay nada que robar")
        time.sleep(3)
    conf, urls = l
    dice(f"robo a la carrera {conf['id'][:12]} de {conf['aspirante'][:12]}, por {', '.join(urls)}")
    with tempfile.TemporaryDirectory(prefix="ladrona-") as d:
        (d1 := Path(d) / "misma").mkdir()
        las = {"misma": Ladrona(red, conf, urls, d1, {})}
        if conf.get("parte_de"):
            b = aspirantes.escribir(json.loads(fichero(red, conf["aspirante"])) | {"nombre": "La ladrona", "parte_de": conf["parte_de"]})
            for x in red["puertas"]:
                dice(f"presento «La ladrona» ({aspirantes.nombre(b)[:12]}) en {x}: {presentar(red, x, b, cu.Cuenta.nueva())}")
            (d2 := Path(d) / "otra").mkdir()
            las["otra"] = Ladrona(red, conf, urls, d2, {"aspirante": aspirantes.nombre(b)}, ("sigue_a", "tareas", "sondeo"))
        else:
            dice("la de verdad está en su primera semana: no hay nada suyo publicado con lo que hacer otra aspirante")
        escuchar(las, urlsplit(url).port or 80)
        dicho = 0.0
        while time.time() < min(fin, conf["relevo"].get("hasta", 1e15) / 1000):
            for n, x in las.items():
                if x.pasos():
                    c = x.rama.cad.comprobados()
                    dice(f"{n}: carrera {x.conf['id'][:12]}, paso {x.rama.cad.paso}, {sum(c.values())} ejercicios que se han dado por buenos sus {len(c)} cuentas")
            if time.time() > dicho + 60:
                dicho = time.time()
                for n, x in las.items():
                    s = sobre(red, x.malas[0], "mesa", {"carrera": x.conf["id"], "url": f"{url}/{n}"})
                    for u in red["puertas"]:
                        c, b = pide(u + "/v1/mesas", s)
                        if c != 200:
                            dice(f"{u} no apunta su mesa ({c}: {b[:200].decode('utf-8', 'replace')})")
            time.sleep(2)
        dice("la semana ha acabado. Dejo la mesa abierta para que los puestos bajen lo que quieran")
        while time.time() < fin:
            time.sleep(5)
        cobran = {k.dir: s for x in las.values() for k in x.malas if (s := saldo(red, k.dir))}
        for n, x in las.items():
            print(f"{n}: carrera {x.conf['id']}, aspirante {x.conf['aspirante'][:12]}, {x.rama.cad.paso} pasos inventados. Bajaron sus respuestas: {dict(x.bajan) or 'nadie'}. Cuentas: {', '.join(k.dir for k in x.malas)}")
    print(f"\n{'MAL: han cobrado ' + str(cobran) if cobran else 'BIEN: ninguna de sus cuentas ha cobrado nada'}.\nFalta mirar que la de verdad siga siendo la que cuenta: en el registro de un servidor, la línea «ya se sabe qué se examina de "
          f"una aspirante» tiene que decir carrera={conf['id'][:12]}…")
    return int(bool(cobran))


if __name__ == "__main__":
    sys.exit(main())
