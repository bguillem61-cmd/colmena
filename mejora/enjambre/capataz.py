"""Lleva el trabajo de una máquina grande: la prepara, hace su lista de órdenes una detrás de otra, atiende los mandos que lleguen y cuenta cómo va. Solo biblioteca estándar.

    AJUSTES='[{"nombre": "cabe", "orden": "python3 -m abierto.cabe --salida $SALIDA/cabe", "minutos": 15}, …]' \\
        python3 -m enjambre.capataz --salida $SALIDA --preparar programas='bash …' --preparar pesos='python3 -m enjambre.pesos bajar …'

- Lo de preparar va todo a la vez; la lista, después y de una en una. Si algo falla se dice y se sigue con lo siguiente. «minutos» es lo más que se deja a una orden.
- La salida de cada una queda entera en SALIDA/registros, y qué pasó con ellas en SALIDA/tareas.json. Lo que deje en marcha una orden al acabar se para: si no, se quedaría con la tarjeta.
- Aquí, que es lo que se ve con «alquiler.py registro», salen el principio y el final de cada cosa y, cada 25 segundos, cómo va la máquina y lo último que ha escrito cada orden.
  Todo empieza por «GRANDE:». Las palabras que hay que vigilar: LISTO, FALLA, RED LENTA, ACABADO y PARADA.
- Si la máquina se apaga y vuelve, lo que ya había salido bien no se repite.
"""

from __future__ import annotations

import argparse
import contextlib
import json
import os
import re
import shutil
import signal
import subprocess
import threading
import time
from collections import deque
from dataclasses import dataclass, field
from pathlib import Path

from . import mandos, pesos, resumen

CADA, MIRAR, ANCHO = 25.0, 15.0, 450  # segundos entre avisos y entre miradas al buzón; letras de una línea, porque Vast las corta a 500
RESUMEN = 400  # líneas del resumen del final


def di(*x) -> None:
    print("GRANDE:", *x, flush=True)


def cola(f: Path, lineas: int, ancho=ANCHO - 20) -> list[str]:
    """Las últimas líneas con algo escrito. De una barra de progreso, solo cómo va ahora."""
    try:
        with open(f, "rb") as x:
            x.seek(max(0, x.seek(0, 2) - 400 * lineas - 4000))
            t = re.sub(r"\x1b\[[0-9;?]*[A-Za-z]", "", x.read().decode("utf-8", "replace"))
    except OSError:
        return []
    l = [y for z in t.split("\n") if (y := z.rstrip("\r").split("\r")[-1].strip())]
    return [y if len(y) <= ancho else y[:ancho - 1] + "…" for y in l[-lineas:]]


def maquina() -> str:
    """En pocas palabras, cómo van la tarjeta, la memoria y el disco."""
    r = []
    with contextlib.suppress(OSError, ValueError, subprocess.TimeoutExpired):
        t = subprocess.run(["nvidia-smi", "--query-gpu=utilization.gpu,memory.used,memory.total,power.draw,temperature.gpu", "--format=csv,noheader,nounits"], capture_output=True, text=True, timeout=10)
        u, m, de, w, c = (x.strip() for x in t.stdout.splitlines()[0].split(",")) if t.stdout.strip() else [""] * 5
        r.append(f"tarjeta {u} %, {float(m) / 1024:.1f} de {float(de) / 1024:.0f} GB, {float(w):.0f} W, {c} grados" if u else "tarjeta: no contesta")
    with contextlib.suppress(OSError, ValueError, KeyError):
        x = {l.split(":")[0]: int(l.split()[1]) for l in open("/proc/meminfo") if l.startswith("Mem")}
        gasta = Path("/sys/fs/cgroup/memory.current")
        r.append(f"memoria {int(gasta.read_text()) / 1e9 if gasta.exists() else (x['MemTotal'] - x['MemAvailable']) / 1e6:.0f} GB")
    r.append(f"disco {shutil.disk_usage('/').free / 1e9:.0f} GB libres")
    return " · ".join(r)


@dataclass
class Tarea:
    nombre: str
    orden: str
    carpeta: Path
    registro: Path
    minutos: float = 0.0
    lineas: int = 12  # las que se enseñan del final si falla
    siempre: bool = False  # enseñarlas también si va bien: en los mandos es la respuesta
    empieza: float = 0.0
    p: subprocess.Popen | None = None
    por: str = ""  # por qué se ha parado, si no ha acabado sola
    codigo: int | None = None
    marca: str = field(default_factory=lambda: os.urandom(8).hex())

    def parar(self, por: str) -> None:
        self.por = self.por or por

    def matar(self) -> None:
        """La orden y todo lo que haya abierto, aunque se haya ido a otro grupo: a cada proceso se le reconoce por la marca que hereda."""
        for s, espera in ((signal.SIGTERM, 10), (signal.SIGKILL, 5)):
            fin, avisados = time.monotonic() + espera, set()
            while (l := set(self.procesos())) and time.monotonic() < fin:
                for i in l - avisados:
                    with contextlib.suppress(OSError):
                        os.kill(i, s)
                avisados |= l
                self.p.poll()
                time.sleep(0.2)
            if not l:
                return

    def procesos(self) -> list[int]:
        r, m = [], f"TAREA={self.marca}".encode()
        for d in Path("/proc").iterdir():
            if d.name.isdigit():
                with contextlib.suppress(OSError):
                    if m in (d / "environ").read_bytes().split(b"\0") and (d / "stat").read_text().rsplit(")", 1)[1].split()[0] != "Z":
                        r.append(int(d.name))
        return r


class Capataz:
    def __init__(self, salida: Path, codigo: Path, hasta: float):
        self.salida, self.codigo, self.hasta, self.t0 = salida, codigo, hasta, time.time()
        self.lista, self.vivas, self.hechas, self.ojo, self.mandadas = deque(), [], [], threading.RLock(), 0
        (salida / "registros").mkdir(parents=True, exist_ok=True)
        self.apunte = salida / "tareas.json"
        if self.apunte.exists():  # se apagó y ha vuelto
            self.hechas = [x for x in json.loads(self.apunte.read_text(encoding="utf-8"))["tareas"] if x["codigo"] == 0 and not x["registro"].startswith("00-")]
        self.antes = {(x["nombre"], x["orden"]) for x in self.hechas}

    def tareas(self, ajustes: str, delante="", **mas) -> list[Tarea]:
        """De una lista en JSON o de una sola orden, lo que hay que hacer. Una sola que llega por un mando se llama como él."""
        l = json.loads(ajustes) if ajustes.lstrip().startswith("[") else [{"nombre": delante or "orden", "orden": ajustes}]
        como = lambda i, n: re.sub("[^A-Za-z0-9_.-]", "-", n if n == delante else f"{delante or f'{i:02d}'}-{n}")
        return [Tarea(x["nombre"], x["orden"], self.codigo, self.salida / "registros" / f"{como(i, x['nombre'])}.txt", x.get("minutos", 0), **mas) for i, x in enumerate(l, 1)]

    def apuntar(self) -> None:
        """tareas.json: lo hecho y lo que falta. Con lo segundo sabe quien recoge si ya puede borrar la máquina."""
        tmp = self.apunte.with_suffix(".parte")
        x = {"tareas": self.hechas, "en_marcha": [t.nombre for t in self.vivas], "por_hacer": [t.nombre for t in self.lista]}
        with contextlib.suppress(OSError):  # un disco lleno no puede parar lo que está en marcha
            tmp.write_text(json.dumps(x, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
            tmp.replace(self.apunte)

    def correr(self, t: Tarea) -> int:
        t.empieza = time.time()
        with open(t.registro, "ab") as f:
            f.write(f"$ {t.orden}\n".encode())
            f.flush()
            t.p = subprocess.Popen(["bash", "-c", t.orden], stdin=subprocess.DEVNULL, stdout=f, stderr=subprocess.STDOUT, cwd=t.carpeta, start_new_session=True,
                                   env={k: v for k, v in os.environ.items() if k != "CONTAINER_API_KEY"} | {  # con esa clave se borra la máquina, y los registros los puede leer cualquiera
                                       "TAREA": t.marca, "SALIDA": str(self.salida), "PYTHONPATH": os.pathsep.join(filter(None, [str(t.carpeta), os.environ.get("PYTHONPATH")]))})
        with self.ojo:
            self.vivas.append(t)
            self.apuntar()
        di(f"EMPIEZA {t.nombre}: {t.orden}"[:ANCHO])
        while t.p.poll() is None and not t.por:
            if t.minutos and time.time() - t.empieza > 60 * t.minutos:
                t.parar(f"pasaba de {t.minutos:g} minutos")
            time.sleep(0.3)
        t.matar()  # lo que haya dejado en marcha
        t.codigo = t.p.wait() if not t.por else t.p.poll() or -1
        s = time.time() - t.empieza
        with self.ojo:
            self.vivas.remove(t)
            self.hechas.append({"nombre": t.nombre, "orden": t.orden, "empieza": round(t.empieza), "segundos": round(s, 1), "codigo": t.codigo, "por": t.por, "registro": t.registro.name})
            self.apuntar()
        di(f"ACABA {t.nombre}, bien, en {s:.0f} s" if t.codigo == 0 else f"FALLA {t.nombre} a los {s:.0f} s: {t.por or f'código {t.codigo}'}. Entero en registros/{t.registro.name}")
        if t.codigo or t.siempre:
            for l in cola(t.registro, t.lineas):
                di("|", l)
        return t.codigo

    def preparar(self, pasos: list[Tarea]) -> str:
        """Todo a la vez. Devuelve por qué esta máquina no sirve, si no sirve."""
        hs = [threading.Thread(target=self.correr, args=(t,)) for t in pasos]
        for h in hs:
            h.start()
        malas = ""
        while any(h.is_alive() for h in hs):
            for t in pasos:  # si no sirve, no se espera a lo demás
                if t.nombre == "tarjeta" and t.codigo:
                    malas = "FALLA: no se puede usar la tarjeta"
                elif t.nombre.startswith("pesos") and t.codigo == pesos.LENTA:
                    malas = "RED LENTA"
            if malas:
                for t in pasos:
                    t.parar("la máquina no sirve")
            time.sleep(0.2)
        s = time.time() - self.t0
        if not malas:
            mal = [t.nombre for t in pasos if t.codigo]
            di(f"LISTO para trabajar en {s:.0f} s" + (f", pero FALLA {', '.join(mal)}: se sigue, y se puede arreglar con un mando" if mal else ""))
        return malas

    def trabajar(self) -> None:
        """Hace lo que haya en la lista, y espera por si llega más, hasta la hora o hasta que se lleven los resultados."""
        dicho = False
        while time.time() < self.hasta and not (self.salida / "recogido").exists():
            with self.ojo:
                t = self.lista.popleft() if self.lista else None
            if t:
                dicho = False
                if not t.siempre and (t.nombre, t.orden) in self.antes:  # lo que llega por un mando se hace siempre
                    di(f"{t.nombre} ya estaba hecha de antes")
                    continue
                try:
                    self.correr(t)
                except OSError as e:
                    di(f"FALLA {t.nombre}: no ha podido ni empezar: {e}"[:ANCHO])
            elif not dicho and not self.vivas:
                dicho = True
                self.acabado()
            else:
                time.sleep(0.3)
        for t in list(self.vivas):
            t.parar("se acaba")

    def acabado(self) -> None:
        l = [x for x in self.hechas if not x["registro"].startswith("00-")]  # sin contar lo de preparar
        mal = [x["nombre"] for x in l if x["codigo"]]
        with contextlib.suppress(Exception):  # lo importante, también aquí, por si no se pueden recoger los ficheros
            print("\n".join(resumen.lineas(resumen.juntar(self.salida, RESUMEN * resumen.LETRAS * 3 // 4))), flush=True)
        di(f"ACABADO: {len(l) - len(mal)} bien y {len(mal)} mal" + (f" ({', '.join(mal)})" if mal else "") + f", en {(time.time() - self.t0) / 60:.0f} min. La ventana sigue abierta")

    def latir(self, cada=CADA) -> None:
        parada = time.time()
        while True:
            time.sleep(cada)
            with contextlib.suppress(Exception):  # contar cómo va no puede parar nada
                vivas, ahora = list(self.vivas), time.time()
                quedan = f"quedan {(self.hasta - ahora) / 60:.0f} min"
                if vivas:
                    parada = ahora
                    di(f"{(ahora - self.t0) / 60:.0f} min, {quedan} · {maquina()}" + (f" · en la lista, {len(self.lista)} más" if self.lista else ""))
                    for t in vivas:
                        di(f"  {t.nombre}, {ahora - t.empieza:.0f} s | {(cola(t.registro, 1, 330) or [''])[0]}")
                elif ahora - parada > 60:
                    di(f"PARADA desde hace {(ahora - parada) / 60:.0f} min y cobrando, {quedan} · {maquina()}")

    def atender(self, buzon: mandos.Buzon, cada=MIRAR) -> None:
        """Mira el buzón una y otra vez. Un fallo de la red no para nada; se dice de vez en cuando."""
        fallos = 0
        while True:
            try:
                for m in buzon.mirar():
                    self.mandada(buzon, m)
                fallos = 0
            except Exception as e:  # noqa: BLE001 - sin mandos se puede trabajar igual
                fallos += 1
                if fallos in (4, 40, 400):
                    di(f"no se pueden mirar los mandos: {type(e).__name__}: {e}"[:ANCHO])
            time.sleep(cada * min(4, 1 + fallos // 4))

    def mandada(self, buzon: mandos.Buzon, m: dict) -> None:
        di(f"MANDO {m['numero']}, {m['modo']}" + (f", con código nuevo ({m['sha'][:12]})" if m["paquete"] else ""))
        self.mandadas += 1
        try:
            self.codigo = buzon.abrir(m) or self.codigo
            ts = self.tareas(m["orden"], delante=f"mando-{m['numero']}", lineas=60, siempre=True)
        except (OSError, ValueError, KeyError, TypeError) as e:
            return di(f"FALLA el mando {m['numero']}: {e}"[:ANCHO])
        with self.ojo:
            if m["modo"] == "cortar":
                self.lista.clear()
                self.apuntar()
                for t in self.vivas:
                    if not t.registro.name.startswith("00-"):  # lo de preparar hace falta igual
                        t.parar(f"lo corta el mando {m['numero']}")
            if m["modo"] != "ya":
                return self.lista.extend(ts)
        threading.Thread(target=lambda: [self.correr(t) for t in ts], daemon=True).start()


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--salida", type=Path, required=True)
    p.add_argument("--preparar", action="append", default=[], metavar="NOMBRE=ORDEN", help="«tarjeta» y «pesos…» son especiales: si la primera falla o en los segundos la red es lenta, la máquina no sirve")
    p.add_argument("--buzon", type=Path, default=Path("mandos"), help="carpeta donde se abren los paquetes que lleguen")
    p.add_argument("--espera-mala", type=float, default=float(os.environ.get("ESPERA_FALLO", 180)), help="segundos hasta borrarse si la máquina no sirve, por si llega un mando")
    a = p.parse_args()
    e = os.environ
    c = Capataz(a.salida.resolve(), Path.cwd(), float(e.get("HASTA") or time.time() + 3600))
    try:
        c.lista.extend(c.tareas(e["AJUSTES"]) if e.get("AJUSTES") else [])
    except (ValueError, KeyError, TypeError) as x:  # la máquina ya está pagada: se prepara igual, y la lista buena puede llegar por un mando
        di(f"FALLA la lista de órdenes: no se entiende ({x})")
    threading.Thread(target=c.latir, daemon=True, args=(float(e.get("LATIDO") or CADA),)).start()
    if e.get("MANDOS") and e.get("NOMBRE") and e.get("ENJAMBRE_INVITACION"):
        # El número de partida es la hora a la que nació la máquina: lo firmado antes no era para ella.
        b = mandos.Buzon(e["MANDOS"], e["NOMBRE"], e["ENJAMBRE_INVITACION"], a.buzon, int(c.t0) - 60, di)
        threading.Thread(target=c.atender, args=(b, float(e.get("MIRAR") or MIRAR)), daemon=True).start()
        di(f"atiende mandos de {e['MANDOS']}, para {e['NOMBRE']}, firmados después de {b.ultimo}")
    else:
        di("sin mandos a distancia: falta MANDOS, NOMBRE o la invitación")
    pasos = [Tarea(n, o, c.codigo, c.salida / "registros" / f"00-{n}.txt", lineas=5, siempre=True) for n, _, o in (x.partition("=") for x in a.preparar)]
    if malas := c.preparar(pasos):
        di(f"{malas}: esta máquina no sirve. Se borra en {a.espera_mala:.0f} s si no llega ningún mando")
        fin = time.time() + a.espera_mala
        while time.time() < fin and not c.mandadas:
            time.sleep(0.3)
        if not c.mandadas:
            return
        c.lista = deque(t for t in c.lista if t.siempre)  # manda quien manda: la lista de antes ya no
    c.trabajar()
    time.sleep(1)
    di("adiós")


if __name__ == "__main__":
    main()
