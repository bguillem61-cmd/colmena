"""Escribe la lista de cada máquina de la prueba grande (la que ejecuta capataz.py). Cada una sabe desde que arranca todo lo que le toca.

    python -m enjambre.carrera_grande --azar <64 hex> --salida D [--minutos 45] [--tasa 1e-4] [--mesa http://IP:PUERTO]

a1 lleva la mesa y es también un equipo. Las demás se unen a su dirección (--mesa), que se sabe en cuanto a1 ha arrancado: sin ella solo se escribe la de a1.
1. «trampas»: quince minutos aparte. a4 hace trampas desde el principio, a2 entra a mitad y a a3 se le va la luz. No cuenta para la mejora. Va la primera porque
   así sirve también de ensayo: si algo falla entre las cuatro máquinas, se ve aquí y no en la que cuenta.
2. «cuatro»: la carrera que cuenta. Cuatro equipos enseñan al modelo, otra vez desde cero, y solo vale el punto final.
Las dos van en la misma dirección, una detrás de otra.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import shlex
from pathlib import Path

from .puerta1 import GRANDE

EQUIPOS = ("a1", "a2", "a3", "a4")
CARRERAS = ("trampas", "cuatro")  # las que se hacen en la dirección de a1, por orden: así los equipos saben si la suya ya ha pasado o aún no ha llegado
TRAMPAS = {"a4": "--mentir", "a2": "--entrar-a 4", "a3": "--salir-a 7"}  # a1 es siempre honrada: lleva la mesa
PUERTO = 8090
# Lo que se le admite a un aporte rehecho en otra máquina. A un honrado le sale por debajo del 1 % de fichas distintas; a quien las inventa, casi todas. Lo
# aprendido no sale idéntico: rehecho entre la India y Canadá se parece de 0,88 a 0,98, igual que al repetirlo en la misma máquina, porque el modelo grande agranda
# los redondeos (medido el 30-12-2026, ya con tope_ficha). Un gradiente inventado se parece un 0: con 0,7 no se acusa a nadie honrado y se caza a quien lo inventa.
CAMBIADAS, COSENO = 0.08, 0.70
# Segundos de un paso de la carrera que cuenta. Una vuelta de un equipo dura 1,6 pasos (mesa.py), y escribir no baja de 55 segundos por pocos ejercicios que
# sean, porque manda la respuesta más larga. Con pasos de 90 cada vuelta lleva el doble de ejercicios y se practica un tercio más en el mismo rato.
PASO = 90
ESPERA = 20  # minutos desde que el primero está listo: las máquinas se alquilan a la vez, pero unas bajan los 37 GB mucho antes que otras
CORTAS = ("--lote", 6, "--maximo", 24)  # en 15 minutos no caben vueltas largas: el primer aporte tardaría cinco, y hacen falta dos repasos seguidos


def junta(*o) -> str:
    return " ".join(shlex.quote(str(x)) for x in o)


def crear(nombre: str, azar: str, minutos: float, tasa: float, cuantos: int, extras: dict | None = None, segundos=60, datos="datos/grande", base="/w/pesos", r="/w/r", banco="", mas=()) -> str:
    return junta("python3", "-m", "enjambre.mesa", "crear", "--carpeta", f"{r}/{nombre}", "--config", f"{base}/config.json", "--manifiesto", f"{datos}/manifiesto.json",
                 "--banco", banco or f"{datos}/practica.jsonl", "--azar", azar, "--nombre", nombre, *(("--carreras", ",".join(CARRERAS)) if nombre in CARRERAS else ()), "--minutos", minutos, "--lr", tasa, "--max-fichas", 2048,
                 "--equipos-al-empezar", cuantos, "--espera-equipos", ESPERA, "--segundos", segundos, "--cambiadas-max", CAMBIADAS, "--coseno-min", COSENO, "--guardar", "si", *GRANDE,
                 *(("--extras", json.dumps(extras)) if extras else ()), *mas)


def equipo(nombre: str, mesa: str, carrera: str, base="/w/pesos", r="/w/r", memoria=15, mas=()) -> str:
    return junta("python3", "-m", "enjambre.equipo", "--mesa", mesa, "--nombre", nombre, "--solo-en", carrera, "--base", base, "--trabajo", f"{r}/../trabajo-{nombre}",
                 "--corrector", "banco.gimnasio:corregir", "--vllm", json.dumps({"memoria_gb": memoria}), "--paciencia", 2400, *mas)


def insiste(orden: str) -> str:
    """Si el equipo se cae, vuelve a entrar en la misma carrera; si ya ha acabado, él lo ve y sale con 0. Con 3, esa carrera ya no está."""
    return f"for i in 1 2 3 4 5; do {orden}; c=$?; [ $c = 0 ] || [ $c = 3 ] && break; pkill -9 -f '[V]LLM::'; sleep 10; done"


def con_mesa(orden_crear: str, orden_equipo: str, carpeta: str) -> str:
    """La mesa se abre, trabaja el equipo de esta máquina y, cuando acaba, se espera a que se despidan los demás antes de cerrarla.

    La mesa va en su propio grupo de procesos, y se cierra el grupo: buscarla por su nombre se llevaría por delante esta misma orden, que también lo lleva."""
    servir = shlex.quote(f"while :; do python3 -m enjambre.mesa servir --carpeta {carpeta} --puerto {PUERTO}; echo la mesa se ha caído y vuelve; sleep 1; done")
    return (f"[ -f {carpeta}/mesa.json ] || {orden_crear} || exit 1; setsid bash -c {servir} & m=$!; {insiste(orden_equipo)}; sleep 45; kill -- -$m; exit $c")


def listas(azar: str, minutos: float, tasa: float, minutos_trampas: float, mesa: str) -> dict[str, list[dict]]:
    otro = hashlib.sha256(bytes.fromhex(azar) + b"trampas").hexdigest()  # el azar de esa sale del de la que cuenta
    local, r = f"http://127.0.0.1:{PUERTO}", {}
    r["a1"] = [{"nombre": "trampas", "orden": con_mesa(crear("trampas", otro, minutos_trampas, tasa, 3, TRAMPAS), equipo("a1", local, "trampas", mas=CORTAS), "/w/r/trampas"),
                "minutos": minutos_trampas + 45},
               {"nombre": "cuatro", "orden": con_mesa(crear("cuatro", azar, minutos, tasa, 4, segundos=PASO), equipo("a1", local, "cuatro"), "/w/r/cuatro"), "minutos": minutos + 45}]
    for n in EQUIPOS[1:] if mesa else ():
        r[n] = [{"nombre": c, "orden": insiste(equipo(n, mesa, c, mas=CORTAS if c == "trampas" else ())) + "; exit $c", "minutos": m + 45} for c, m in (("trampas", minutos_trampas), ("cuatro", minutos))]
    return r


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--azar", required=True)
    p.add_argument("--minutos", type=float, default=45)
    p.add_argument("--minutos-trampas", type=float, default=15)
    p.add_argument("--tasa", type=float, default=1e-4)
    p.add_argument("--mesa", default="")
    p.add_argument("--salida", required=True, type=Path)
    a = p.parse_args()
    if len(bytes.fromhex(a.azar)) != 32:
        p.error("el azar tiene que ser de 64 cifras hexadecimales")
    a.salida.mkdir(parents=True, exist_ok=True)
    for n, x in listas(a.azar, a.minutos, a.tasa, a.minutos_trampas, a.mesa).items():
        (a.salida / f"lista-{n}.json").write_text(json.dumps(x, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
        print(a.salida / f"lista-{n}.json", f"{sum(y['minutos'] for y in x):.0f} minutos como mucho")


if __name__ == "__main__":
    main()
