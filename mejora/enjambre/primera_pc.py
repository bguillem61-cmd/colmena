"""Lo que hay que saber del taller de PC en tarjetas de verdad: si cabe, a qué ritmo va, si se reconoce lo escrito y si otra tarjeta distinta da la razón a un aporte.

    PY=/w/pc/venv/bin/python
    $PY -m enjambre.primera_pc --gguf G.gguf --base B --salida R --nombre p1 --anadido adapter_model.safetensors --aportes 4 [--ejercicios 6]
    $PY -m enjambre.primera_pc … --rehacer http://IP:PUERTO/fichero?ruta=cruce/p2-0.sobre http://…

Deja en R: cruce/NOMBRE-n.sobre (aportes enteros, para que otra máquina los rehaga) y pc-NOMBRE.json con lo medido. Clases de aporte, por su letra:
    n     honrado                      b     escrito con el modelo de partida, sin lo aprendido
    m     del mentiroso (mentiroso.py) t     escrito a temperatura 0,6: respuestas más seguras y más parecidas entre sí
    c     escrito con otro modelo, Qwen3.5-4B en 4 bits
"""

from __future__ import annotations

import argparse
import json
import time
import traceback
import urllib.request
from pathlib import Path

import numpy as np

from entrenar import formatos as fo
from entrenar import modelos
from entrenar import ruido as ru
from entrenar.plantilla import leer_manifiesto

from . import mesa
from . import paquetes as pq
from .aprender_pc import TallerPC, plano_de, preparar_base

MANIFIESTO = Path(__file__).resolve().parents[1] / "datos" / "grande" / "manifiesto.json"
PRACTICA = MANIFIESTO.with_name("practica.jsonl")
OTRO = Path("/w/pc/pesos/Qwen3.5-4B-Q4_K_M.gguf")  # para hacer trampas: el modelo pequeño, que escribe mucho más deprisa y con el mismo vocabulario


def aporte(t: TallerPC, x: np.ndarray, clase: str, paso: int, cuantos: int) -> tuple[dict, np.ndarray | None]:
    """El gradiente es siempre el que toca, con las respuestas entregadas: lo que cambia es quién las ha escrito y cómo."""
    huecos, gguf, mu = [{"j": j, "i": 100 * paso + j} for j in range(cuantos)], t.esc.gguf, t.esc.mu
    t.poner(x)
    if clase in "bc":
        t.esc.poner(None)
    if clase == "c":
        t.esc.gguf = OTRO
    if clase == "t":
        t.esc.mu = ru.Muestreo(600, mu.min_p_mil, mu.k)
    try:
        return t.resolver(paso, huecos)
    finally:
        t.esc.gguf, t.esc.mu = gguf, mu


def comparar(t: TallerPC, x: np.ndarray, sobre: bytes) -> dict:
    cab, carga = pq.abrir_sobre(sobre)
    t.poner(x)
    t0 = time.time()
    r, h = t.repasar(cab)
    if not carga or h is None:
        return r | {"sin_gradiente": True}
    g = pq.desempaquetar(carga, pq.tamano(t.formas), 8).astype(np.float64)
    ng, nh = np.linalg.norm(g), np.linalg.norm(h)
    return r | {"coseno": round(float(g @ h / ng / nh), 5), "razon": round(float(ng / nh), 4), "posiciones": cab["posiciones"], "clase": cab.get("clase"), "suyas": cab["cambiadas"], "segundos": round(time.time() - t0, 1)}


def bajar(url: str, espera=1800) -> bytes:
    fin = time.time() + espera
    while True:
        try:
            with urllib.request.urlopen(url, timeout=120) as r:
                return r.read()
        except OSError:
            if time.time() > fin:
                raise
            time.sleep(10)


def uno(t, x, clase: str, k: int, ejercicios: int, salida: Path, nombre: str) -> dict:
    """Un aporte entero, guardado para que otra máquina lo rehaga, y lo que ha costado."""
    taller = t
    if clase == "m":
        from .mentiroso import mentir

        taller = object.__new__(mentir(TallerPC))
        taller.__dict__ = t.__dict__
    t0 = time.time()
    cab, g = aporte(taller, x, clase, k, ejercicios)
    s = time.time() - t0
    (salida / "cruce" / f"{nombre}-{k}.sobre").write_bytes(pq.sobre(cab | {"clase": clase}, pq.empaquetar(g, 8) if g is not None else b""))
    return {"clase": clase, "segundos": round(s, 1), "escribe": round(cab["escritas"] / max(0.1, t.esc.tiempos["escribir"])), "aprende": round(cab["leidas"] / max(0.1, cab["seg_aprender"])), "motor": t.esc.tiempos} | {
        n: cab[n] for n in ("grupos", "posiciones", "leidas", "escritas", "bien", "hechas", "cortadas", "cambiadas", "kl", "seg_escribir", "seg_aprender")}


def main(despues=None) -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    for x in ("--gguf", "--base", "--salida", "--nombre"):
        p.add_argument(x, required=True)
    p.add_argument("--anadido", help="lo aprendido con lo que se escribe; si falta, el de partida")
    p.add_argument("--aportes", default="nnnn", help="una letra por aporte")
    p.add_argument("--desde", type=int, default=0, help="número del primer aporte")
    p.add_argument("--ejercicios", type=int, default=6)
    p.add_argument("--rehacer", nargs="*", default=[])
    p.add_argument("--max-fichas", type=int, default=2048)
    p.add_argument("--filas", type=int, default=0)
    p.add_argument("--ajustes", type=json.loads, default={}, help="más ajustes de la mesa, en JSON")
    p.add_argument("--extra", default="", help="opciones de más para llama-server")
    p.add_argument("--fichas-a-la-vez", type=int, default=0, help="al aprender; 0: se mide")
    p.add_argument("--corrector", default="banco.gimnasio:corregir")
    a = p.parse_args()
    ini, dice = time.time(), lambda s: print(f"GRANDE: [{time.time() - ini:5.0f} s] {s}", flush=True)
    salida, base = Path(a.salida), preparar_base(a.gguf, a.base)
    (salida / "cruce").mkdir(parents=True, exist_ok=True)
    (man, sha), conf = leer_manifiesto(MANIFIESTO), json.loads((base / "config.json").read_text(encoding="utf-8"))
    aj = mesa.AJUSTES | {"objetivo": "escrita", "formato": "q4", "max_fichas": a.max_fichas, "filtrar": "no", "tope_ficha": 3.0} | a.ajustes
    TallerPC.motor = {"extra": a.extra.split()}
    dice("abriendo el taller")
    t = TallerPC(base, {"ajustes": aj, "azar": "5a" * 32, "formas": {n: list(f) for n, f in modelos.tensores_peft(conf, aj["objetivos"], aj["r"]).items()}}, man, sha, fo.leer_banco(PRACTICA),
                 corrector=a.corrector, filas=a.filas)
    dice("abierto" + t._memoria())
    if a.fichas_a_la_vez:
        t.a_la_vez = a.fichas_a_la_vez
    else:
        t.afinar(dice)
    f = salida / f"pc-{a.nombre}.json"
    r = json.loads(f.read_text()) if f.exists() else {"aportes": {}, "rehechos": {}}
    r |= {"a_la_vez": t.a_la_vez, "filas": t.esc.filas, "ajustes": aj}
    x = plano_de(a.anadido, t.formas, conf) if a.anadido else pq.plano_inicial(t.formas, t.azar)

    def hacer(nombre, que):
        try:
            z = que()
        except Exception as e:  # noqa: BLE001 - que un fallo no deje sin medir lo demás: la máquina ya está pagada
            traceback.print_exc()
            z = {"fallo": f"{type(e).__name__}: {e}"[:600]}
            t.mudanza.volver()
        dice(f"{nombre}: {json.dumps(z, ensure_ascii=False)[:420]}")
        return z

    for k, clase in enumerate(a.aportes, a.desde):
        r["aportes"][str(k)] = hacer(f"aporte {k} ({clase})", lambda k=k, clase=clase: uno(t, x, clase, k, a.ejercicios, salida, a.nombre))
        fo.guardar_json(f, r)
    for u in a.rehacer:
        r["rehechos"][u.rsplit("/", 1)[-1].split("=")[-1]] = hacer("rehecho " + u.rsplit("/", 1)[-1], lambda u=u: comparar(t, x, bajar(u) if "://" in u else Path(u).read_bytes()))
        fo.guardar_json(f, r)
    dice("HECHO")
    if despues:
        despues(t, x, salida, a.nombre, r, hacer, dice)
    t.esc.cerrar()


if __name__ == "__main__":
    main()
