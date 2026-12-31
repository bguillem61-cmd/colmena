"""Una o varias carreras, una detrás de otra, en las mismas máquinas: se preparan una vez y aprovechan todo el rato. Lo usa la máquina de la mesa.

    python3 -m enjambre.turnos --carreras '[{"nombre": "red4-1", "ajustes": "--azar … --minutos 30 --lr 5e-5 --equipos-al-empezar 4"}, …]' --salida $SALIDA

Cada carrera tiene su carpeta en SALIDA y todas se pueden leer en cualquier momento por el mismo puerto. Los equipos que se unieron a la primera
pasan solos a la siguiente (equipo.py). Mientras una corre, la anterior se convierte y se cierra. Con «extras» se dice qué opciones lleva cada
equipo en esa carrera, por ejemplo {"a3": "--salir-a 12"}. Si una falla, se dice y se sigue con la siguiente. Y con «despues», una orden que se
ejecuta cuando ya han acabado todas, para no quitarle tarjeta a ninguna: en ella $COPIA es la carpeta del añadido cerrado y $CARRERA la de su carrera.

En la lista caben también, cada cosa en su turno, otro trabajo cualquiera de esta máquina, {"nombre": "cuaderno-1", "orden": "python3 -m abierto.carrera …"},
y ayudar en una carrera de otra máquina, {"nombre": "red4-1", "unirse": "http://IP:PUERTO"}. Así cada máquina se alquila una vez y va encadenando.

Si la máquina se apaga y vuelve con la misma orden, sigue por donde iba: lo cerrado no se repite, y la carrera a medias continúa en el paso que tocaba,
con los minutos que le quedaban.
"""

from __future__ import annotations

import argparse
import contextlib
import hashlib
import json
import os
import shlex
import subprocess
import sys
import tempfile
import threading
import time
import urllib.request
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]


def correr(*orden, **mas) -> None:
    print("$", shlex.join(map(str, orden)), flush=True)
    subprocess.run([sys.executable, "-m", *map(str, orden)], check=True, **mas)


class Servida:
    """La mesa en otro proceso, que vuelve a abrirse si se cae."""

    def __init__(self, e: Path, puerto: int, publica: Path):
        self.orden = [sys.executable, "-m", "enjambre.mesa", "servir", "--carpeta", str(e), "--puerto", str(puerto), "--paquetes", str(RAIZ), "--publica", str(publica)]
        self.cerrada, self.p = threading.Event(), None
        self.h = threading.Thread(target=self._mantener, daemon=True)

    def _mantener(self) -> None:
        while not self.cerrada.is_set():
            self.p = subprocess.Popen(self.orden)
            self.p.wait()
            if not self.cerrada.wait(1):
                print("la mesa se ha caído: vuelve", flush=True)

    def __enter__(self):
        self.h.start()
        return self

    def __exit__(self, *_):
        self.cerrada.set()
        if self.p:
            self.p.terminate()
        self.h.join()


def crear(e: Path, base, manifiesto, bolsa, ajustes: list[str]) -> None:
    if not (e / "mesa.json").exists():
        correr("enjambre.mesa", "crear", "--carpeta", e, "--config", Path(base) / "config.json", "--manifiesto", manifiesto, "--banco", bolsa, *ajustes)


def acabada(e: Path) -> bool:
    f = e / "estado.json"
    return f.exists() and json.loads(f.read_text())["fin"]


def cerrar(e: Path, base, llama) -> None:
    """Convierte y cierra el último añadido. Lo que ya esté hecho no se toca: dentro puede haber un examen."""
    if not (copia(e) / "metodo.json").exists():
        correr("enjambre.final", "--carpeta", e, "--base", base, "--llama", llama)
    if not (e / "hechos.json").exists():
        correr("enjambre.hechos", e, stdout=subprocess.DEVNULL)


def copia(e: Path) -> Path:
    """La carpeta del añadido con el que acabó la carrera: la del último paso, nunca una anterior."""
    return e / "copias" / f"paso-{json.loads((e / 'estado.json').read_text())['paso']:05d}"


def ayudar(nombre: str, mesa: str, como: str, base, equipo: list[str], ultima=False) -> bool:
    """Trabaja en una carrera de otra máquina hasta que acaba. Si se le va la luz a propósito, espera a que termine sin volver a entrar; y si no le
    queda nada más que hacer, se va de verdad."""
    paciencia = "1500"  # al principio la otra puede estar todavía preparándose
    while True:
        r = subprocess.run([sys.executable, "-m", "enjambre.equipo", "--mesa", mesa, "--nombre", como, "--solo-en", nombre, "--base", str(base), "--trabajo", tempfile.mkdtemp(),
                            "--paciencia", paciencia, *equipo]).returncode
        if r != -9 or ultima:
            return r in (0, -9)
        paciencia = "300"


def carrera(e: Path, base, puerto: int, publica: Path, nombre: str, equipo: list[str]) -> None:
    """Abre la mesa, pone a trabajar al equipo de esta máquina y espera a que se acabe. Falta convertir y cerrar el añadido."""
    aqui = f"http://127.0.0.1:{puerto}"
    with Servida(e, puerto, publica):
        for _ in range(3):  # si el equipo de aquí se cae, vuelve a entrar; los demás no se enteran
            r = subprocess.run([sys.executable, "-m", "enjambre.equipo", "--mesa", aqui, "--nombre", nombre, "--base", str(base), "--trabajo", tempfile.mkdtemp(), *equipo])
            if acabada(e):
                break
            print(f"el equipo de esta máquina ha acabado antes que la carrera (código {r.returncode})", flush=True)
        else:
            raise RuntimeError("el equipo de esta máquina no aguanta")
        fin = time.monotonic() + 90  # los demás acaban lo que tienen entre manos, bajan el último añadido y se despiden
        while time.monotonic() < fin and json.loads(urllib.request.urlopen(aqui + "/estado", timeout=30).read())["vivos"]:
            time.sleep(1)


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--carreras", required=True, help="JSON: lista de {nombre, ajustes, extras, despues}; o los ajustes de una sola")
    p.add_argument("--despues", default="", help="si es una sola, la orden para después")
    p.add_argument("--nombre", default=os.environ.get("NOMBRE", "a1"))
    p.add_argument("--equipo", default=os.environ.get("EXTRA", ""), help="opciones del equipo de esta máquina en todas")
    p.add_argument("--base", default=os.environ.get("BASE"))
    p.add_argument("--manifiesto", default=os.environ.get("MANIFIESTO"))
    p.add_argument("--bolsa", default=os.path.join(os.environ.get("DATOS", ""), "bolsa.jsonl"))
    p.add_argument("--llama", default=str(RAIZ / "llama"))
    p.add_argument("--puerto", type=int, default=int(os.environ.get("PUERTO", 8080)))
    p.add_argument("--salida", type=Path, default=os.environ.get("SALIDA"))
    a = p.parse_args()
    cs = json.loads(a.carreras) if a.carreras.lstrip().startswith("[") else [{"nombre": a.nombre, "ajustes": a.carreras, "despues": a.despues}]
    detras, mal = [], []

    def decir_cerrada(nombre: str, d: Path) -> None:
        """metodo.json lleva el sha256 de cada fichero: con el suyo queda todo congelado."""
        if (d / "metodo.json").exists():
            print(f"CERRADA {nombre} {hashlib.sha256((d / 'metodo.json').read_bytes()).hexdigest()}", flush=True)

    def acabar(e: Path) -> None:
        try:
            cerrar(e, a.base, a.llama)
            decir_cerrada(e.name, copia(e))
            for f in e.glob("estado-*.npy"):  # los números a medias de la mesa: un giga por carrera que ya no hace falta
                f.unlink()
        except (subprocess.CalledProcessError, OSError) as x:
            mal.append(e.name)
            print(f"FALLA al cerrar {e.name}: {x}", flush=True)

    def poner_mesas() -> None:
        for c in cs:
            if "ajustes" in c:
                crear(a.salida / c["nombre"], a.base, a.manifiesto, a.bolsa, [*shlex.split(c["ajustes"]), "--nombre", c["nombre"], "--carreras", ",".join(x["nombre"] for x in cs if "ajustes" in x),
                                                                             "--extras", json.dumps(c.get("extras") or {})])

    @contextlib.contextmanager
    def a_la_vista():
        """Mientras no hay mesa, los resultados se pueden leer igual."""
        v = subprocess.Popen([sys.executable, "-m", "enjambre.ventana", "--carpeta", str(a.salida), "--puerto", str(a.puerto)])
        try:
            yield
        finally:
            v.terminate()
            v.wait()

    def hacer(nombre: str, orden: str, **mas) -> None:
        if subprocess.run(["bash", "-c", orden], env=os.environ | {"SALIDA": str(a.salida)} | mas).returncode:
            mal.append(nombre)
            print("FALLA", nombre, flush=True)
    a.salida = Path(a.salida)
    mesas = threading.Thread(target=poner_mesas)  # las siguientes se van preparando mientras corre la primera
    mesas.start()
    for i, c in enumerate(cs):
        e = a.salida / c["nombre"]
        if "orden" in c:
            for h in detras:  # el examen necesita cerradas las redes de aquí
                h.join()
            if c["nombre"].startswith("examen"):  # lo que hay hasta ahora, para verlo sin esperar al final
                subprocess.run([sys.executable, "-m", "enjambre.resumen", "escribir", str(a.salida)])
            print(f"TRABAJO {c['nombre']}: {c['orden']}", flush=True)
            with a_la_vista():
                hacer(c["nombre"], c["orden"])
            decir_cerrada(c["nombre"], e)
            continue
        if "unirse" in c:
            print(f"AYUDA EN {c['nombre']}, {c['unirse']}", flush=True)
            with a_la_vista():
                if not ayudar(c["nombre"], c["unirse"], a.nombre, a.base, shlex.split(a.equipo), i == len(cs) - 1):
                    print(f"no ha llegado al final de {c['nombre']}", flush=True)  # le han echado, o esa mesa ya no está: se sigue con lo siguiente
            continue
        while mesas.is_alive() and not (e / "mesa.json").exists():
            time.sleep(0.2)
        print(f"CARRERA {c['nombre']}, {i + 1} de {len(cs)}", flush=True)
        try:
            if not acabada(e):  # si la máquina se ha apagado y ha vuelto, lo hecho no se repite
                carrera(e, a.base, a.puerto, a.salida, a.nombre, shlex.split(a.equipo))
        except (subprocess.CalledProcessError, RuntimeError, OSError) as x:
            mal.append(c["nombre"])
            print(f"FALLA {c['nombre']}: {x}", flush=True)
            continue
        detras.append(threading.Thread(target=acabar, args=(e,)))
        detras[-1].start()
    for h in detras:
        h.join()
    print("TODAS LAS CARRERAS:", "bien" if not mal else f"han fallado {mal}", flush=True)
    if pendientes := [c for c in cs if c.get("despues") and c["nombre"] not in mal]:
        subprocess.run([sys.executable, "-m", "enjambre.resumen", "escribir", str(a.salida)])  # lo que queda cerrado antes de seguir; al final sale otro con todo
        with a_la_vista():
            for c in pendientes:
                e = a.salida / c["nombre"]
                print(f"DESPUÉS DE {c['nombre']}: {c['despues']}", flush=True)
                hacer("lo de después de " + c["nombre"], c["despues"], COPIA=str(copia(e)), CARRERA=str(e))
    sys.exit(1 if mal else 0)


if __name__ == "__main__":
    main()
