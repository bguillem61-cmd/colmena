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
import math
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
        self.nombre, self.invitacion, self.paciencia, self.carrera, self.carpeta = nombre, invitacion, paciencia, "", "."

    def pedir(self, metodo: str, ruta: str, cuerpo: bytes = b"", espera=60.0) -> bytes:
        tipo, sitio, puerto, antes = self.conexion
        ruta += f"{'&' if '?' in ruta else '?'}c={self.carrera}" if self.carrera else ""  # si en esa dirección ya hay otra carrera, la mesa lo dice
        fin, pausa, cambiados = time.monotonic() + self.paciencia, 0.5, 0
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
                cambiados += r.status == 401  # la firma cubre el cuerpo: si no vale, puede ser que haya llegado cambiado. Pasó con uno de 30 MB
                if r.status < 500 and not 0 < cambiados < 3:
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
    """La copia local del añadido. Baja solo los cambios; si falta alguno o la huella no cuadra, lo baja entero.

    `seguir` los va bajando en cuanto se cierra cada paso, mientras la tarjeta trabaja: así, al empezar la vuelta siguiente, ya están aquí. Medido el
    30-12-2026: esperarlos costaba de 2 a 30 segundos por vuelta entre continentes, y casi cien con la línea ocupada.
    """

    def __init__(self, linea: Linea, conf: dict):
        self.linea, self.bits = linea, conf["ajustes"]["bits_bajada"]
        formas = {n: tuple(f) for n, f in conf["formas"].items()}
        x = pq.partida(conf, getattr(linea, "carpeta", "."))  # sale del sorteo y no hay que bajarlo, salvo que la carrera siga desde lo ya aprendido
        self.n, self.viejos = pq.tamano(formas), {0: (x, pq.huella(x))}
        self.paso, self.bajados, self.danados, self.uno = 0, 0, 0, threading.RLock()

    def _bajar(self, ruta: str) -> tuple[dict, bytes]:
        b = self.linea.pedir("GET", ruta, espera=300)
        self.bajados += len(b)
        return pq.abrir_sobre(b)

    def de(self, paso: int, huella: str | None = None) -> np.ndarray:
        """El añadido con el que empezaba un paso."""
        with self.uno:
            x, h = self.viejos.get(paso, (None, None))
            if x is not None and huella in (None, h):
                return x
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
            return x

    def seguir(self, linea: Linea, parar: threading.Event) -> None:
        while not parar.is_set():
            try:
                e = linea.json("GET", f"/paso?desde={self.paso}&espera=20")
                if e["fin"]:
                    return
                if e["paso"] > self.paso:
                    self.de(e["paso"], e["huella"])
            except (Rechazado, SystemExit):  # quien trabaja lo pedirá cuando lo necesite
                parar.wait(2)

    def _por_cambios(self, paso: int):
        desde = max((p for p in self.viejos if p < paso), default=None)
        if desde is None or paso - desde > 3:
            return None
        x, h = self.viejos[desde]
        try:
            for p in range(desde, paso):
                for _ in range(3):  # si ha llegado cambiado, otra vez: cuesta cuatro veces menos que bajarlo entero
                    cab, b = self._bajar(f"/cambio?paso={p}")
                    d = pq.desempaquetar(b, self.n, self.bits)
                    y = d if self.bits == 32 else x + d
                    h = pq.huella(y)
                    if h == cab["huella"]:
                        break
                    self.danados += 1
                else:
                    return None
                x = y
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


class Vuelta:
    """Cuántos ejercicios coger en cada vuelta, que es escribir sus respuestas y aprender de ellas.

    Lo que tarda no va en proporción a los ejercicios. Al escribir manda la respuesta más larga: mil fichas son medio minuto aunque la tarjeta
    esté casi vacía. Coger menos ejercicios no quita ese rato, solo desaprovecha la tarjeta. Por eso lo fijo se cuenta aparte, se busca que la vuelta
    dure lo que piden los ajustes de la mesa (iguales para todos) y, si eso no llena la tarjeta, se coge más mientras el aporte llegue a tiempo.
    Lo que queda de carrera se reparte en vueltas enteras, para que la última no se quede a medias. Si ya no cabe una que merezca la pena, no se
    coge nada: no llegaría a tiempo.
    """

    FIJO = 0.4  # de lo que se tarda en escribir con la tarjeta llena, la parte que no depende de cuántos ejercicios sean

    def __init__(self, ajustes: dict, llena: int, lote: int, maximo: int):
        paso = ajustes["segundos"]
        self.dura, self.limite = ajustes.get("vuelta", 1.6) * paso, 0.8 * ajustes["atraso"] * paso  # pasado el límite, el aporte puede llegar cuando ya no vale
        self.maximo = maximo or lote or 96
        self.llena = min(llena, self.maximo)
        self.n = lote or min(self.maximo, round(1.5 * llena))
        self.ultima = None

    def apuntar(self, n: int, segundos: float, escribiendo: float) -> None:
        self.ultima = (n, segundos, min(escribiendo, segundos))

    def siguiente(self, quedan: float = math.inf) -> int:
        """`quedan`: segundos hasta el final de la carrera. Contesta 0 si ya no da tiempo a nada útil."""
        if not self.ultima or not self.dura:
            return self.n
        n, total, escribiendo = self.ultima
        fijo = self.FIJO * escribiendo
        uno, dura, quedan = (total - fijo) / n, self.dura, 0.95 * quedan
        if quedan < fijo + uno * max(1, self.llena / 3):
            return 0
        if quedan < math.inf:
            dura = quedan / max(1, round(quedan / dura))
        m = (dura - fijo) / uno
        if m < self.llena:  # cuanto más llena, mejor, mientras llegue a tiempo
            m = max(m, min(self.llena, (min(self.limite, quedan) - fijo) / uno))
        self.n = max(1, min(self.maximo, round(m)))
        return self.n


class Equipo:
    descanso = 0.0  # segundos parado entre un lote y el siguiente
    en_cola = False  # la mesa aún no le da trabajo por ser nuevo

    def __init__(self, linea: Linea, conf: dict, taller, lote: int = 0, maximo: int = 0, avisar=print):
        self.linea, self.conf, self.taller, self.avisar, self.acaba = linea, conf, taller, avisar, math.inf
        self.vuelta = Vuelta(conf["ajustes"], getattr(taller, "llena", 1), lote, maximo)
        self.anadido, self.subidor = Anadido(linea, conf), Subidor(linea, avisar)
        self.bits, self.puesto, self.parar, self.esperando = conf["ajustes"]["bits_subida"], None, threading.Event(), 0.0

    def _otra_linea(self) -> Linea:
        """La misma, que no insiste: para lo que se hace a la vez que el trabajo."""
        linea = object.__new__(type(self.linea))
        linea.__dict__.update(self.linea.__dict__ | {"paciencia": 0.0})
        return linea

    def _latir(self) -> None:
        linea = self._otra_linea()
        while not self.parar.wait(5):
            if self.en_cola:  # no tiene nada entre manos: cien callados le dejan sitio a los que sí
                continue
            try:
                linea.json("POST", "/latido", {}, espera=20)
            except (Rechazado, SystemExit):
                pass

    def _poner(self, paso: int, huella: str | None = None) -> None:
        t = time.monotonic()
        x = self.anadido.de(paso, huella)
        self.esperando += time.monotonic() - t
        if self.puesto is not x:
            self.taller.poner(x)
            self.puesto = x

    def descansar(self) -> None:
        self.parar.wait(self.descanso)

    def dejar(self) -> None:
        """Se lo han pedido con una señal: termina lo que tiene entre manos, lo entrega y se despide."""
        self.parar.set()

    def trabajar(self) -> dict:
        hechos = {"aportes": 0, "ejercicios": 0, "escritas": 0, "repasos": 0}
        ritmo = deque(maxlen=8)
        threading.Thread(target=self._latir, daemon=True).start()
        self.subidor.start()
        siguiendo = False
        while not self.parar.is_set() and not self.subidor.fuera:
            try:
                r = self.linea.json("POST", "/huecos", {"cuantos": self.vuelta.siguiente(self.acaba - time.monotonic())})
                if r["fin"]:
                    break
                self.acaba = time.monotonic() + (math.inf if r.get("quedan") is None else r["quedan"])
                if r.get("esperando"):
                    self._poner(r["paso"], r["huella"])
                    time.sleep(0.5)
                    continue
                if r["repaso"]:
                    self._repasar(r["repaso"])
                    hechos["repasos"] += 1
                    if not r["huecos"]:
                        continue
                if not r["huecos"]:
                    self.linea.json("GET", f"/paso?desde={r['paso']}&espera=20")
                    continue
                t0, b0 = time.monotonic(), self.esperando
                self._poner(r["paso"], r["huella"])
                if not siguiendo:
                    siguiendo = True
                    threading.Thread(target=self.anadido.seguir, args=(self._otra_linea(), self.parar), daemon=True).start()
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
            self.vuelta.apuntar(len(r["huecos"]), seg, cab["seg_escribir"])
            ritmo.append((len(r["huecos"]), seg))
            hechos = {"aportes": hechos["aportes"] + 1, "ejercicios": hechos["ejercicios"] + len(r["huecos"]), "escritas": hechos["escritas"] + cab["escritas"],
                      "repasos": hechos["repasos"]}
            self.avisar(f"paso {r['paso']}: {len(r['huecos'])} ejercicios, {cab['grupos']} útiles, aciertos {cab['bien'] / cab['hechas']:.2f}; escribir "
                        f"{cab['seg_escribir']:.1f} s ({cab['escritas'] / max(0.01, cab['seg_escribir']):.0f} fichas/s), aprender {cab['seg_aprender']:.1f} s "
                        f"({cab['leidas'] / max(0.01, cab['seg_aprender']):.0f} fichas/s), bajar {self.esperando - b0:.1f} s, subir {len(carga) / 1e6:.1f} MB ({s0:.0f} s hasta ahora); "
                        f"{60 * sum(n for n, _ in ritmo) / sum(s for _, s in ritmo):.0f} ejercicios/min")
            if self.descanso:
                self.descansar()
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
                         "segundos_subiendo": round(self.subidor.segundos, 1), "segundos_bajando": round(self.esperando, 1), "llegan_danados": self.anadido.danados}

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
    p.add_argument("--mesa", required=True, help="http://IP:PUERTO; en una carrera abierta, las que se conozcan, separadas por comas")
    p.add_argument("--nombre", default="", help="solo letras y cifras; uno distinto para cada equipo")
    p.add_argument("--cuenta", default="", help="carrera abierta: el fichero con la clave de tu cuenta de cobro (se crea si no existe). Sin invitación ni nombre (equipo_cuenta.py)")
    p.add_argument("--firma-por", default="", metavar="N", help="en vez de --cuenta: el número del socket heredado al que se le piden las firmas, o tcp:IP:PUERTO (cuentas.CuentaPor)")
    p.add_argument("--estado-por", default="", metavar="N", help="con cuenta: por dónde va contando cómo va (estado.py)")
    p.add_argument("--descanso", type=float, default=0.0, metavar="S", help="segundos que se para entre un lote y el siguiente, para que el ordenador se pueda usar o no se caliente")
    p.add_argument("--fio", default="", help="carrera abierta: cuentas de las mesas de las que te fías, separadas por comas; si una dice que la que manda hace trampas, se le cree")
    p.add_argument("--base", help="carpeta con los pesos ya desempaquetados")
    p.add_argument("--modelo", help="fichero GGUF de la red; se desempaqueta en --trabajo")
    p.add_argument("--trabajo", default="enjambre-trabajo")
    p.add_argument("--filas", type=int, default=0, help="respuestas a la vez, como mucho; 0: las que quepan")
    p.add_argument("--lote", type=int, default=0, help="ejercicios de la primera vuelta; 0: los que llenan la tarjeta. Luego se ajusta solo")
    p.add_argument("--maximo", type=int, default=96, help="ejercicios por lote, como mucho")
    p.add_argument("--tipo", default="bf16")
    p.add_argument("--corrector", default="", help="módulo:función; si no se dice, el de los ejercicios de esa carrera")
    p.add_argument("--motor", default="", help="carrera en 4 bits: la carpeta de llama-server; si no se dice, LLAMA_DIR")
    p.add_argument("--ejercicios-de", default=None, metavar="ASP.json", help="antes de empezar, mira que los ejercicios de la carrera sean los que salen de su azar y de lo que practica esa aspirante; vacío, la IA con la que nació la red")
    p.add_argument("--cpu", action="store_true", help="sin tarjeta: solo para pruebas")
    p.add_argument("--vllm", type=json.loads, default={}, help='con el modelo grande, opciones para vLLM en JSON, por ejemplo {"memoria_gb": 12}')
    p.add_argument("--medir", default="", metavar="PARTES:CARPETA", help="con el modelo grande, lo que se mide antes de empezar (primera_grande.py)")
    p.add_argument("--solo-en", default="", metavar="CARRERA", help="entra solo en la carrera que se llama así; espera a que le toque y, al acabar, termina")
    p.add_argument("--paciencia", type=float, default=900.0, help="segundos que se insiste al principio si la mesa no contesta: puede estar preparándose")
    de_prueba(p)
    a = p.parse_args()
    if a.cuenta or a.firma_por:
        from . import equipo_cuenta
        return equipo_cuenta.vigilado(a, correr)
    return correr(a)


def correr(a) -> int:
    ini, dice = time.time(), lambda t: print(f"[{time.time() - ini:6.0f} s] {t}", flush=True)
    invitacion, trabajo, clase_equipo = os.environ.get("ENJAMBRE_INVITACION") or "", Path(a.trabajo), Equipo
    if a.cuenta or a.firma_por:
        from . import equipo_cuenta
        linea, clase_equipo = equipo_cuenta.abrir(a, dice), equipo_cuenta.EquipoCuenta
        a.nombre = linea.nombre
    elif not invitacion or not a.nombre:
        raise SystemExit("falta ENJAMBRE_INVITACION o --nombre; en una carrera abierta, --cuenta")
    else:
        linea = Linea(a.mesa, a.nombre, invitacion, a.paciencia)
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
        extras = {} if a.cuenta or a.firma_por else conf.get("extras", {})  # en una carrera abierta la mesa no manda en nadie: con esto le haría parecer un tramposo
        x = vars(q.parse_args(shlex.split(extras.get(a.nombre, ""))))  # lo que esta carrera pide a este equipo
        entrar_a, salir_a, miente = (x[n] or getattr(a, n) for n in ("entrar_a", "salir_a", "mentir"))
        e = linea.json("GET", "/estado")
        if e["fin"] and (a.solo_en or not quedan):
            dice("no hay más carreras")
            return 0
        if not e["fin"] and not (salir_a and e["usados"] >= 60 * salir_a) and not e["equipos"].get(a.nombre, {}).get("fuera"):
            break
        time.sleep(3)  # esta ya ha acabado, aquí ya se nos fue la luz o nos han echado: a por la siguiente
    linea.carrera, linea.carpeta = conf["id"], trabajo
    dice(f"mesa encontrada: {conf.get('nombre')}, {conf['ejercicios']} ejercicios")
    for n, sha in (("manifiesto.json", conf["manifiesto"]), ("banco.jsonl", conf["banco"]), *([(pq.PARTE, conf["parte_de"])] if conf.get("parte_de") else [])):
        trabajo.mkdir(parents=True, exist_ok=True)
        if (trabajo / n).exists() and fo.sha_fichero(trabajo / n) == sha:  # de la vez anterior
            continue
        (trabajo / n).write_bytes(linea.pedir("GET", "/" + n))
        if fo.sha_fichero(trabajo / n) != sha:
            raise SystemExit(f"{n} no es el de la mesa")
    if a.ejercicios_de is not None:
        from .ejercicios import comprobar
        dice(f"los ejercicios son los que salen de la ronda pública {comprobar(conf, a.ejercicios_de, min(4, os.cpu_count() or 1))}")
    man = json.loads((trabajo / "manifiesto.json").read_text(encoding="utf-8"))
    base, q4 = Path(a.base) if a.base else trabajo / "base", conf["ajustes"].get("formato") == "q4"
    if a.motor:
        os.environ["LLAMA_DIR"] = a.motor
    if not a.modelo and (q4 or not a.base):
        raise SystemExit("falta --modelo: el fichero del modelo que se enseña en esta carrera")
    if q4:
        from .aprender_pc import comprobado, preparar_base
        dice("comprobando el modelo")
        if comprobado(a.modelo, trabajo) != man["modelo"]["sha256"]:
            raise SystemExit("el modelo no es el del manifiesto")
        preparar_base(a.modelo, base, man["modelo"]["sha256"])
    elif not a.base and (not (base / "base.json").exists() or json.loads((base / "base.json").read_text()).get("modelo_sha256") != man["modelo"]["sha256"]):  # la de antes podía ser de otra IA
        from entrenar.desempaquetar import desempaquetar
        if (sha := fo.sha_fichero(a.modelo)) != man["modelo"]["sha256"]:
            raise SystemExit("el modelo no es el del manifiesto")
        dice("modelo comprobado; desempaquetando")
        desempaquetar(a.modelo, base, sha, hilos=min(8, os.cpu_count() or 1))
    dice("cargando el modelo")
    from . import aprender, aprender_grande
    clase = aprender_grande.para(json.loads((base / "config.json").read_text(encoding="utf-8")), conf["ajustes"])
    aprender_grande.TallerGrande.motor = a.vllm
    if miente:
        from .mentiroso import mentir
        clase = mentir(clase)
        dice("ESTE EQUIPO MIENTE: es una prueba")
    t = clase(base, conf, man, conf["manifiesto"], fo.leer_banco(trabajo / "banco.jsonl"), tipo=a.tipo, aparato="cpu" if a.cpu else "cuda",
              corrector=a.corrector or ("banco.gimnasio:corregir" if q4 else "comun.correctores:corregir"), filas=a.filas)
    if not aprender.igual_que_la_mesa(t, conf):
        raise SystemExit("el añadido de partida no sale igual que en la mesa")
    t.afinar(dice)
    if a.medir:
        from . import primera_grande
        que, _, donde = a.medir.partition(":")
        primera_grande.partes(t, que.split(","), Path(donde), dice)
    e = clase_equipo(linea, conf, t, a.lote, a.maximo, dice)
    e.descanso = max(0.0, a.descanso)
    for s in (signal.SIGTERM, signal.SIGINT, *([signal.SIGBREAK] if hasattr(signal, "SIGBREAK") else [])):
        signal.signal(s, lambda *_: e.dejar())
    dice(f"listo: empieza con {e.vuelta.n} ejercicios; la tarjeta se llena con {e.vuelta.llena}")
    if salir_a:
        threading.Thread(target=apagon, args=(linea, salir_a), daemon=True).start()
    if entrar_a:
        hasta_el_minuto(linea, entrar_a)
    r = e.trabajar()
    dice("fin: " + json.dumps(r, ensure_ascii=False))
    return r["sale"] if "sale" in r else OTRA if quedan and not a.solo_en else 1 if r["fuera"] else 0


if __name__ == "__main__":
    sys.exit(main())
