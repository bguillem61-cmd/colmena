#!/usr/bin/env python3
"""Un ordenador que finge enseñar, sin tarjeta y sin bajar el modelo: se inventa las respuestas y lo que dice que ha aprendido. Tiene que acabar fuera y sin cobrar.

  python3 pruebas/malos/inventa.py --red red.json --son-mias [--a NOMBRE] [--minutos 60] [--hasta-pagar]

Entra con una cuenta nueva en la carrera en marcha de la IA de la red o, con --a, en la de esa aspirante. Usa el mismo programa que un equipo honrado: firma, entrega, vota y repasa. Solo cambia lo que hace la
tarjeta:
- de cada ejercicio entrega la mitad de las veces la solución buena, que es pública, y la otra mitad una mal. Así sus notas son verdad, y parece un ejercicio del que se aprende;
- lo que dice que ha aprendido son números al azar, del tamaño que tienen los de los demás;
- lo que le toca repasar lo da por bueno sin mirarlo.
Para pillarlo hay que repetir su trabajo con una tarjeta: es lo que hacen los otros equipos cuando les toca repasarlo.

Pide numpy, tokenizers y Reasoning Gym (el Python ligero del programa los lleva). Sale con 0 si acaba fuera y sin cobrar; con 1, si no.
"""
import argparse
import json
import os
import sys
import tempfile
import threading
import time
from pathlib import Path

import numpy as np

from _comun import abrir, carreras, dice, fichero, opciones, saldo

from banco import gimnasio as gim
from enjambre import cuentas as cu
from enjambre import equipo as eq
from enjambre import equipo_cuenta as ec
from enjambre import paquetes as pq
from enjambre import registros as rg
from entrenar import formatos as fo
from entrenar.plantilla import Fichero


class Linea(ec.LineaCuenta):
    """La de siempre, que además se acuerda de lo último que ha bajado para repasar."""
    ultimo = b""

    def pedir(self, metodo, ruta, cuerpo=b"", espera=60.0, insiste=None):
        b = super().pedir(metodo, ruta, cuerpo, espera, insiste)
        if ruta.startswith("/sobre?"):
            self.ultimo = b
        return b


class Inventor:
    """Hace de tarjeta. `llena`: los ejercicios que dice que le caben."""
    llena = 16

    def __init__(self, conf: dict, banco: dict, vocabulario: Path, linea: Linea, tarda: float):
        self.conf, self.a, self.banco, self.linea, self.tarda = conf, conf["ajustes"], banco, linea, tarda
        self.n, self.fichas = pq.tamano({k: tuple(f) for k, f in conf["formas"].items()}), Fichero(vocabulario).fichas
        self.ejercicio, self.norma = rg.Notas(conf, banco, None, None).ejercicio, 0.0

    def poner(self, x) -> None:
        pass

    def _dos(self, e: dict) -> tuple[list[int], list[int]]:
        """Una buena y una mal, las dos con el enunciado delante para que parezcan escritas pensando: se cobra por fichas."""
        relleno, tope = self.fichas(e["enunciado"] + "\n"), self.a["max_fichas"]
        r = []
        for t in (gim.canonica(e), "No lo sé."):
            f = self.fichas(t)
            sobra = max(0, min(tope, 600) - len(f))
            r.append((relleno * (sobra // max(1, len(relleno)) + 1))[:sobra] + f)
        return r[0][-tope:], r[1][-tope:]

    def _como_los_demas(self) -> float:
        """Lo que mide lo aprendido por ejercicio en un aporte de otro: cualquiera lo puede bajar."""
        for x in reversed([x for a in self.linea.guia.cad.es[-20:] for x in [*a.c.get("aportes", ()), *a.c.get("espera", ())] if x["cuenta"] != self.linea.nombre and x.get("utiles")]):
            try:
                _, b = pq.abrir_sobre(super(Linea, self.linea).pedir("GET", f"/sobre?id={x['id']}", espera=120))
                return float(np.linalg.norm(pq.desempaquetar(b, self.n, self.a["bits_subida"]))) / x["utiles"] ** 0.5
            except (eq.Rechazado, ValueError, KeyError, SystemExit):
                continue
        return 0.0

    def resolver(self, paso: int, huecos: list[dict]):
        t, grupos, por = time.monotonic(), [], self.a["respuestas"]
        self.norma = self.norma or self._como_los_demas()
        for h in huecos:
            e = self.ejercicio(h["i"])
            bien, mal = self._dos(self.banco[e])
            grupos.append({"e": e, "r": [{"f": mal if a % 2 else bien, "x": "eog"} for a in range(por)], "n": [1 - a % 2 for a in range(por)]})
        escritas = sum(len(y["f"]) for g in grupos for y in g["r"])
        g = np.random.default_rng().standard_normal(self.n, dtype=np.float32)  # con el modelo grande son 150 MB, y el doble si pasara por números de los largos
        g *= np.float32((self.norma or 0.02) * len(huecos) ** 0.5 / float(np.linalg.norm(g)))
        time.sleep(max(0.0, self.tarda - (time.monotonic() - t)))
        return {"paso": paso, "huecos": huecos, "grupos": len(huecos), "posiciones": escritas + por * len(huecos), "leidas": 2 * escritas, "escritas": escritas, "hechas": por * len(huecos),
                "bien": por // 2 * len(huecos), "cortadas": 0, "cambiadas": 0.0, "kl": 0.0, "seg_escribir": self.tarda / 2, "seg_aprender": self.tarda / 2, "respuestas": grupos}, g

    def repasar(self, cab: dict):
        """Copia lo que le dan: todo sale igual."""
        _, b = pq.abrir_sobre(self.linea.ultimo)
        return {"cambiadas": 0.0, "notas_iguales": 1.0}, pq.desempaquetar(b, self.n, self.a["bits_subida"]) if b else None


def equipo(red: dict, conf: dict, urls: list[str], d: Path, cuenta: cu.Cuenta, tarda=20.0, avisar=dice, desde=""):
    """Un equipo que se lo inventa todo, listo para `trabajar`."""
    linea = Linea(urls, cuenta, 300.0, d, (), desde)
    for n, sha in (("manifiesto.json", conf["manifiesto"]), ("banco.jsonl", conf["banco"]), *([(pq.PARTE, conf["parte_de"])] if conf.get("parte_de") else [])):
        (d / n).write_bytes(linea.pedir("GET", "/" + n))
        if fo.sha_fichero(d / n) != sha:
            raise SystemExit(f"{n} no es el de la mesa")
    suya = conf.get("aspirante")
    (d / "tokenizer.json").write_bytes(fichero(red, json.loads(fichero(red, suya))["vocabulario"] if suya else red["perfil"]["ensenar"]["vocabulario"]))
    linea.carrera = conf["id"]
    return ec.EquipoCuenta(linea, conf, Inventor(conf, fo.leer_banco(d / "banco.jsonl"), d / "tokenizer.json", linea, tarda), 0, 32, avisar)


def como_va(cad, dir: str) -> str:
    """Lo que dice la cadena de una cuenta."""
    entran, esperan = ({x["id"] for a in cad.es for x in a.c.get(k, ()) if x["cuenta"] == dir} for k in ("aportes", "espera"))
    rs = [r for a in cad.es for r in a.c.get("repasos", ()) if r["de"] in entran | esperan]
    return f"{len(entran | esperan)} aportes entregados, {len(entran)} ya dentro de lo aprendido; de sus repasos, {sum(bool(r['bien']) for r in rs)} buenos y {sum(not r['bien'] for r in rs)} malos, de {len({r['por'] for r in rs if not r['bien']})} ordenadores" + \
        (f"; FUERA: {cad.fuera(dir)}" if cad.fuera(dir) else "")


def main() -> int:
    p = opciones(argparse.ArgumentParser(description=__doc__.splitlines()[0]))
    p.add_argument("--a", default="", metavar="NOMBRE", help="a qué aspirante, por el principio de su nombre; si no se dice, a la IA de la red")
    p.add_argument("--mesa", default="", help="entra por esta mesa, y no por las que digan las puertas")
    p.add_argument("--cuenta", type=Path, help="fichero con la clave de su cuenta; si no existe se crea. Sin esto, una nueva que se olvida al acabar")
    p.add_argument("--minutos", type=float, default=60)
    p.add_argument("--tarda", type=float, default=20, help="segundos que finge trabajar en cada aporte")
    p.add_argument("--hasta-pagar", action="store_true", help="después espera a que se pague la semana, y mira que cobren otros y él no")
    a = p.parse_args()
    red, fin = abrir(a), time.time() + 60 * a.minutos
    cuenta = cu.Cuenta.de_fichero(a.cuenta) if a.cuenta else cu.Cuenta.nueva()
    dice(f"cuenta del tramposo: {cuenta.dir}")
    while not (l := carreras(red, a.a, a.mesa)):
        if time.time() > fin:
            raise SystemExit("no hay ninguna carrera en marcha de esa IA: no se ha probado nada")
        time.sleep(3)
    conf, urls = l
    dice(f"entro en la carrera {conf['id'][:12]} por {', '.join(urls)}")
    with tempfile.TemporaryDirectory(prefix="inventa-") as d:
        e = equipo(red, conf, urls, Path(d), cuenta, a.tarda, desde=os.environ.get("ENJAMBRE_DESDE", ""))  # como los demás equipos: en una sola máquina, cada uno sale desde una dirección
        cad, visto = e.guia, [""]

        def mira():
            while not e.parar.wait(2):
                if (t := como_va(cad.cad, cuenta.dir)) != visto[0]:
                    visto[0] = t
                    dice(t)
                if time.time() > fin:  # se le acaba el tiempo: se va sin esperar a nadie
                    e.parar.set()
                    cad.mesas.por, cad.mesas.sueltas, e.linea.paciencia, cad.urls = {}, [], 0.0, lambda: []
        threading.Thread(target=mira, daemon=True).start()
        antes = {c: saldo(red, c) for c in {cuenta.dir, *cad.cad.cuentas}}
        try:
            r = e.trabajar()
        except SystemExit as x:
            r = {"fuera": str(x)}
        fuera, otras = cad.cad.fuera(cuenta.dir), set(cad.cad.cuentas) - {cuenta.dir}
        dice(f"acaba: {como_va(cad.cad, cuenta.dir)}. {r.get('fuera') or ''}")
    cobra = saldo(red, cuenta.dir)
    if a.hasta_pagar:
        antes |= {c: saldo(red, c) for c in otras if c not in antes}
        dice("espero a que se pague la semana")
        while time.time() < fin and not (cobran := {c: s - (antes[c] or 0) for c in otras if (s := saldo(red, c)) is not None and s > (antes[c] or 0)}):
            time.sleep(5)
        cobra = saldo(red, cuenta.dir)
        print("cobran:", ", ".join(f"{c} {n:.2f}" for c, n in cobran.items()) or "nadie todavía: no se sabe si le habrían pagado")
    print(f"\n{'BIEN' if fuera and not cobra else 'MAL'}: {'acaba fuera' if fuera else 'NO acaba fuera'}, y su saldo es {cobra}. Cuenta {cuenta.dir}, carrera {conf['id']}")
    return int(not fuera or bool(cobra))


if __name__ == "__main__":
    sys.exit(main())
