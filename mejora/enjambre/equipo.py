"""Un equipo del enjambre: se une cuando quiere, trabaja sin parar con su tarjeta y se va cuando quiere.

En cada vuelta pide huecos a la mesa, se pone al día con el añadido, escribe respuestas, las corrige, saca el gradiente y lo
manda por detrás mientras empieza con lo siguiente. Si la red o la mesa fallan, insiste; si llega tarde, ese aporte se pierde
y sigue. De vez en cuando la mesa le pide repasar lo de otro.

    ENJAMBRE_INVITACION=… python -m enjambre.equipo --mesa http://IP:PUERTO --nombre equipo1 --modelo fichero.gguf
"""

from __future__ import annotations

import argparse
import http.client
import json
import os
import queue
import shlex
import signal
import sys
import threading
import time
from collections import deque
from pathlib import Path
from urllib.parse import urlsplit

import numpy as np

from entrenar import formatos as fo

from . import firmas
from . import paquetes as pq


OTRA = 4  # código con el que acaba cuando en la misma dirección viene otra carrera


class Rechazado(Exception):
    def __init__(self, codigo: int, texto: str):
        super().__init__(f"{codigo}: {texto}")
        self.codigo = codigo


class Linea:
    """Conversación con la mesa. Aguanta cortes: repite cada petición hasta `paciencia` segundos."""

    def __init__(self, mesa: str, nombre: str, invitacion: str, paciencia=900.0):
        u = urlsplit(mesa)
        self.conexion = (http.client.HTTPSConnection if u.scheme == "https" else http.client.HTTPConnection, u.hostname, u.port, u.path.rstrip("/"))
        self.nombre, self.invitacion, self.paciencia, self.carrera = nombre, invitacion, paciencia, ""

    def pedir(self, metodo: str, ruta: str, cuerpo: bytes = b"", espera=60.0) -> bytes:
        tipo, sitio, puerto, antes = self.conexion
        ruta += f"{'&' if '?' in ruta else '?'}c={self.carrera}" if self.carrera else ""  # si en esa dirección ya hay otra carrera, la mesa lo dice
        fin, pausa = time.monotonic() + self.paciencia, 0.5
        while True:
            c = tipo(sitio, puerto, timeout=espera)
            try:
                h = {"Content-Length": str(len(cuerpo))}
                if metodo == "POST":
                    h |= firmas.cabeceras(self.invitacion, self.nombre, metodo, ruta, str(int(time.time())), cuerpo)
                c.request(metodo, antes + ruta, cuerpo, h)
                r = c.getresponse()
                b = r.read()
                if r.status == 200:
                    return b
                if r.status < 500:
                    raise Rechazado(r.status, b.decode("utf-8", "replace")[:300])
                fallo = f"la mesa contesta {r.status}"
            except (OSError, http.client.HTTPException) as e:
                fallo = f"{type(e).__name__}: {e}"
            finally:
                c.close()
            if time.monotonic() > fin:
                raise SystemExit(f"sin mesa desde hace {self.paciencia:.0f} s ({fallo})")
            time.sleep(pausa)
            pausa = min(8.0, pausa * 2)

    def json(self, metodo: str, ruta: str, cuerpo: dict | None = None, espera=60.0) -> dict:
        return json.loads(self.pedir(metodo, ruta, json.dumps(cuerpo).encode() if cuerpo is not None else b"", espera))


class Anadido:
    """La copia local del añadido. Baja solo los cambios; si falta alguno o la huella no cuadra, lo baja entero."""

    def __init__(self, linea: Linea, conf: dict):
        self.linea, self.bits = linea, conf["ajustes"]["bits_bajada"]
        self.n = pq.tamano({n: tuple(f) for n, f in conf["formas"].items()})
        self.paso, self.viejos, self.bajados, self.segundos = -1, {}, 0, 0.0

    def _bajar(self, ruta: str) -> tuple[dict, bytes]:
        b = self.linea.pedir("GET", ruta, espera=300)
        self.bajados += len(b)
        return pq.abrir_sobre(b)

    def de(self, paso: int, huella: str | None = None) -> np.ndarray:
        """El añadido con el que empezaba un paso."""
        x, h = self.viejos.get(paso, (None, None))
        if x is not None and huella in (None, h):
            return x
        t = time.monotonic()
        x, h = self._por_cambios(paso) or (None, None)
        if x is None or huella not in (None, h):
            cab, b = self._bajar(f"/anadido?paso={paso}")
            x = pq.desempaquetar(b, self.n, 32)
            h = pq.huella(x)
            if h != cab["huella"] or huella not in (None, h):
                raise Rechazado(409, "el añadido que ha llegado no es el de la mesa")
        self.viejos[paso] = (x, h)
        self.paso = max(self.paso, paso)
        for p in [p for p in self.viejos if p < self.paso - 4]:
            del self.viejos[p]
        self.segundos += time.monotonic() - t
        return x

    def _por_cambios(self, paso: int):
        desde = max((p for p in self.viejos if p < paso), default=None)
        if desde is None or paso - desde > 3:
            return None
        x, h = self.viejos[desde]
        try:
            for p in range(desde, paso):
                cab, b = self._bajar(f"/cambio?paso={p}")
                d = pq.desempaquetar(b, self.n, self.bits)
                x = d if self.bits == 32 else x + d
                h = pq.huella(x)
                if h != cab["huella"]:
                    return None
        except Rechazado:
            return None
        return x, h


class Subidor(threading.Thread):
    """Manda los aportes por detrás, en orden. Si la red va más lenta que la tarjeta, la tarjeta espera."""

    def __init__(self, linea: Linea, avisar):
        super().__init__(daemon=True)
        self.linea, self.avisar, self.cola, self.subidos, self.segundos, self.perdidos, self.fuera = linea, avisar, queue.Queue(1), 0, 0.0, 0, ""

    def run(self) -> None:
        while (x := self.cola.get()) is not None:
            t = time.monotonic()
            try:
                self.linea.pedir("POST", "/aporte", x, espera=300)
                self.subidos += len(x)
            except Rechazado as e:
                self.perdidos += 1
                self.avisar(f"aporte perdido ({e})")
                if e.codigo == 403:
                    self.fuera = str(e)
            except SystemExit as e:  # la mesa no vuelve
                self.fuera = str(e)
            self.segundos += time.monotonic() - t
            self.cola.task_done()
        self.cola.task_done()


class Equipo:
    def __init__(self, linea: Linea, conf: dict, taller, lote: int, maximo: int = 0, avisar=print):
        self.linea, self.conf, self.taller, self.lote, self.maximo, self.avisar = linea, conf, taller, lote, maximo or lote, avisar
        self.anadido, self.subidor = Anadido(linea, conf), Subidor(linea, avisar)
        self.bits, self.puesto, self.parar = conf["ajustes"]["bits_subida"], None, threading.Event()

    def _latir(self) -> None:
        linea = Linea.__new__(Linea)
        linea.__dict__.update(self.linea.__dict__ | {"paciencia": 0.0})
        while not self.parar.wait(5):
            try:
                linea.json("POST", "/latido", {}, espera=20)
            except (Rechazado, SystemExit):
                pass

    def _poner(self, paso: int, huella: str | None = None) -> None:
        x = self.anadido.de(paso, huella)
        if self.puesto is not x:
            self.taller.poner(x)
            self.puesto = x

    def _ajustar_lote(self, segundos: float) -> None:
        """Que un lote dure casi un paso: cuanto mayor, mejor se aprovecha la tarjeta; pero si dura más, llega siempre tarde."""
        if d := self.conf["ajustes"]["segundos"]:
            self.lote = max(1, min(self.maximo, round(self.lote * min(2.0, max(0.5, 0.85 * d / segundos)))))

    def trabajar(self) -> dict:
        hechos = {"aportes": 0, "ejercicios": 0, "escritas": 0, "repasos": 0}
        ritmo = deque(maxlen=8)
        threading.Thread(target=self._latir, daemon=True).start()
        self.subidor.start()
        while not self.parar.is_set() and not self.subidor.fuera:
            try:
                r = self.linea.json("POST", "/huecos", {"cuantos": self.lote})
                if r["fin"]:
                    break
                if r.get("esperando"):
                    self._poner(r["paso"], r["huella"])
                    time.sleep(0.5)
                    continue
                if r["repaso"]:
                    self._repasar(r["repaso"])
                    hechos["repasos"] += 1
                if not r["huecos"]:
                    self.linea.json("GET", f"/paso?desde={r['paso']}&espera=20")
                    continue
                t0, b0 = time.monotonic(), self.anadido.segundos
                self._poner(r["paso"], r["huella"])
                cab, g = self.taller.resolver(r["paso"], r["huecos"])
                carga = pq.empaquetar(g, self.bits) if g is not None else b""
                cab["bytes"] = len(carga)
                s0 = self.subidor.segundos
                self.subidor.cola.put(pq.sobre(cab, carga))
            except Rechazado as e:
                if e.codigo == 410:
                    break
                self.avisar(f"la mesa dice que no: {e}")
                if e.codigo in (401, 403):
                    self.subidor.fuera = str(e)
                time.sleep(0.5)
                continue
            seg = time.monotonic() - t0
            self._ajustar_lote(seg)
            ritmo.append((len(r["huecos"]), seg))
            hechos = {"aportes": hechos["aportes"] + 1, "ejercicios": hechos["ejercicios"] + len(r["huecos"]), "escritas": hechos["escritas"] + cab["escritas"],
                      "repasos": hechos["repasos"]}
            self.avisar(f"paso {r['paso']}: {len(r['huecos'])} ejercicios, {cab['grupos']} útiles, aciertos {cab['bien'] / cab['hechas']:.2f}; escribir "
                        f"{cab['seg_escribir']:.1f} s ({cab['escritas'] / max(0.01, cab['seg_escribir']):.0f} fichas/s), aprender {cab['seg_aprender']:.1f} s "
                        f"({cab['leidas'] / max(0.01, cab['seg_aprender']):.0f} fichas/s), bajar {self.anadido.segundos - b0:.1f} s, subir {len(carga) / 1e6:.1f} MB ({s0:.0f} s hasta ahora); "
                        f"{60 * sum(n for n, _ in ritmo) / sum(s for _, s in ritmo):.0f} ejercicios/min")
        self.subidor.cola.put(None)
        self.subidor.cola.join()
        self.parar.set()
        try:
            p = self.linea.json("GET", "/paso")
            self.anadido.de(p["paso"], p["huella"])  # el último, comprobado con la huella de la mesa
            self.linea.json("POST", "/adios", {"con": p["paso"], "huella": self.anadido.viejos[p["paso"]][1]})
        except (Rechazado, SystemExit):
            pass
        return hechos | {"perdidos": self.subidor.perdidos, "subidos": self.subidor.subidos, "bajados": self.anadido.bajados, "fuera": self.subidor.fuera,
                         "segundos_subiendo": round(self.subidor.segundos, 1), "segundos_bajando": round(self.anadido.segundos, 1)}

    def _repasar(self, r: dict) -> None:
        try:
            cab = self.linea.json("GET", f"/respuestas?id={r['id']}")
            self._poner(r["paso"])
            res, g = self.taller.repasar(cab)
            self.linea.pedir("POST", "/repaso", pq.sobre(res | {"id": r["id"]}, pq.empaquetar(g, self.bits) if g is not None else b""), espera=300)
        except Rechazado as e:
            self.avisar(f"repaso que ya no hace falta: {e}")


def hasta_el_minuto(linea: Linea, minuto: float) -> bool:
    """Espera a que la carrera llegue a ese minuto. Falso si ha acabado antes."""
    while not (e := linea.json("GET", "/estado"))["fin"] and e["usados"] < 60 * minuto:
        time.sleep(0.5)
    return not e["fin"]


def apagon(linea: Linea, minuto: float) -> None:
    """Como si se fuera la luz: el proceso muere sin poder hacer nada más."""
    if hasta_el_minuto(linea, minuto):
        print("SE VA LA LUZ", flush=True)
        os.kill(os.getpid(), signal.SIGKILL)


def de_prueba(p: argparse.ArgumentParser) -> None:
    """Lo que hace falta para probar la red a propósito. También lo puede pedir la mesa para una carrera (`extras`)."""
    p.add_argument("--entrar-a", type=float, default=0.0, metavar="MINUTO", help="solo para pruebas: no pide trabajo hasta ese minuto de la carrera")
    p.add_argument("--salir-a", type=float, default=0.0, metavar="MINUTO", help="solo para pruebas: se apaga de golpe, sin despedirse, en ese minuto de la carrera")
    p.add_argument("--mentir", action="store_true", help="solo para la prueba de quien miente (mentiroso.py)")


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--mesa", required=True, help="http://IP:PUERTO")
    p.add_argument("--nombre", required=True, help="solo letras y cifras; uno distinto para cada equipo")
    p.add_argument("--base", help="carpeta con los pesos ya desempaquetados")
    p.add_argument("--modelo", help="fichero GGUF de la red; se desempaqueta en --trabajo")
    p.add_argument("--trabajo", default="enjambre-trabajo")
    p.add_argument("--filas", type=int, default=0, help="respuestas a la vez, como mucho; 0: las que quepan")
    p.add_argument("--lote", type=int, default=16, help="ejercicios del primer lote; luego se ajusta solo para que dure casi un paso")
    p.add_argument("--maximo", type=int, default=96, help="ejercicios por lote, como mucho")
    p.add_argument("--tipo", default="bf16")
    p.add_argument("--corrector", default="comun.correctores:corregir")
    p.add_argument("--cpu", action="store_true", help="sin tarjeta: solo para pruebas")
    p.add_argument("--solo-en", default="", metavar="CARRERA", help="entra solo en la carrera que se llama así; espera a que le toque y, al acabar, termina")
    p.add_argument("--paciencia", type=float, default=900.0, help="segundos que se insiste al principio si la mesa no contesta: puede estar preparándose")
    de_prueba(p)
    a = p.parse_args()
    ini, dice = time.time(), lambda t: print(f"[{time.time() - ini:6.0f} s] {t}", flush=True)
    invitacion = os.environ.get("ENJAMBRE_INVITACION") or ""
    if not invitacion:
        raise SystemExit("falta ENJAMBRE_INVITACION")
    linea, trabajo = Linea(a.mesa, a.nombre, invitacion, a.paciencia), Path(a.trabajo)
    while True:
        try:
            conf = linea.json("GET", "/config")
        except Rechazado:  # contesta, pero ahora no es una mesa: solo enseña los resultados
            if a.solo_en:  # entre una carrera y otra esa máquina hace otras cosas
                time.sleep(5)
                continue
            dice("no hay más carreras")
            return 0
        linea.paciencia = min(linea.paciencia, 300.0)  # si ha contestado y luego calla cinco minutos, es que se ha ido
        van, quedan = conf.get("carreras") or [], 0
        if conf.get("nombre") in van:
            quedan = len(van) - 1 - van.index(conf["nombre"])
        if a.solo_en and conf.get("nombre") != a.solo_en:
            if a.solo_en in van[len(van) - quedan:]:
                time.sleep(3)
                continue
            dice(f"{a.solo_en} ya ha pasado, o no es de esta mesa")
            return 3
        q = argparse.ArgumentParser()
        de_prueba(q)
        x = vars(q.parse_args(shlex.split(conf.get("extras", {}).get(a.nombre, ""))))  # lo que esta carrera pide a este equipo
        entrar_a, salir_a, miente = (x[n] or getattr(a, n) for n in ("entrar_a", "salir_a", "mentir"))
        e = linea.json("GET", "/estado")
        if e["fin"] and (a.solo_en or not quedan):
            dice("no hay más carreras")
            return 0
        if not e["fin"] and not (salir_a and e["usados"] >= 60 * salir_a) and not e["equipos"].get(a.nombre, {}).get("fuera"):
            break
        time.sleep(3)  # esta ya ha acabado, aquí ya se nos fue la luz o nos han echado: a por la siguiente
    linea.carrera = conf["id"]
    dice(f"mesa encontrada: {conf.get('nombre')}, {conf['ejercicios']} ejercicios")
    for n in ("manifiesto.json", "banco.jsonl"):
        trabajo.mkdir(parents=True, exist_ok=True)
        (trabajo / n).write_bytes(linea.pedir("GET", "/" + n))
        if fo.sha_fichero(trabajo / n) != conf[n.split(".")[0]]:
            raise SystemExit(f"{n} no es el de la mesa")
    man = json.loads((trabajo / "manifiesto.json").read_text(encoding="utf-8"))
    base = Path(a.base) if a.base else trabajo / "base"
    if not a.base and not (base / "base.json").exists():
        from entrenar.desempaquetar import desempaquetar
        if (sha := fo.sha_fichero(a.modelo)) != man["modelo"]["sha256"]:
            raise SystemExit("el modelo no es el del manifiesto")
        dice("modelo comprobado; desempaquetando")
        desempaquetar(a.modelo, base, sha, hilos=min(8, os.cpu_count() or 1))
    dice("cargando el modelo")
    from . import aprender
    clase = aprender.Taller
    if miente:
        from .mentiroso import mentir
        clase = mentir(clase)
        dice("ESTE EQUIPO MIENTE: es una prueba")
    t = clase(base, conf, man, conf["manifiesto"], fo.leer_banco(trabajo / "banco.jsonl"), tipo=a.tipo, aparato="cpu" if a.cpu else "cuda", corrector=a.corrector, filas=a.filas)
    if not aprender.igual_que_la_mesa(t, conf):
        raise SystemExit("el añadido de partida no sale igual que en la mesa")
    t.afinar(dice)
    e = Equipo(linea, conf, t, a.lote, a.maximo, dice)
    for s in (signal.SIGTERM, signal.SIGINT):
        signal.signal(s, lambda *_: e.parar.set())  # termina lo que tiene entre manos, lo entrega y se despide
    dice(f"listo: lotes de {e.lote} ejercicios")
    if salir_a:
        threading.Thread(target=apagon, args=(linea, salir_a), daemon=True).start()
    if entrar_a:
        hasta_el_minuto(linea, entrar_a)
    r = e.trabajar()
    dice("fin: " + json.dumps(r, ensure_ascii=False))
    return OTRA if quedan and not a.solo_en else 1 if r["fuera"] else 0


if __name__ == "__main__":
    sys.exit(main())
