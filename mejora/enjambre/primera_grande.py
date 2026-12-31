"""Lo que hay que saber del modelo grande antes de una carrera: si cabe, a qué ritmo va y si quien aprende reconoce lo que escribe vLLM.

    python -m enjambre.primera_grande --base PESOS --manifiesto M.json --banco B.jsonl --salida R [--partes velocidad,piezas,redondeo] [--opciones '{}']

Escribe medida.json. Las tres preguntas:
- velocidad: fichas por segundo al escribir con la tarjeta llena, y al aprender (la mide `afinar`);
- piezas: con un añadido exagerado que toca solo un tipo de pieza, quien aprende con él puesto tiene que reconocer lo escrito mucho mejor que con el
  de partida. Si no, es que vLLM no pone el añadido en esa pieza;
- redondeo: cuántas fichas saldrían distintas redondeando lo que entra a 8 bits, como vLLM, y sin redondear.
Deja también un aporte entero (`aporte.sobre`) para que otra máquina lo rehaga: `--rehacer aporte.sobre` compara los dos.
"""

from __future__ import annotations

import argparse
import json
import time
import traceback
from pathlib import Path

import numpy as np

from entrenar import formatos as fo
from entrenar import modelo as mo
from entrenar import modelos
from entrenar.plantilla import leer_manifiesto

from . import mesa
from . import paquetes as pq
from .aprender_grande import TallerGrande

TIPOS = {"atencion": (".q_proj.", ".k_proj.", ".v_proj.", ".o_proj."), "lineal_qkv": (".in_proj_qkv.",), "lineal_z": (".in_proj_z.",), "lineal_sale": (".out_proj.",),
         "compartido": (".shared_expert.",)}


def exagerado(t: TallerGrande, cuales, tamano: float, semilla=5) -> np.ndarray:
    """El de partida, con B distinta de cero solo en unas piezas."""
    x, g = pq.plano_inicial(t.formas, t.azar), np.random.default_rng(semilla)
    for n, m in pq.repartir(x, t.formas).items():
        if ".lora_B." in n and any(c in n for c in cuales):
            m[:] = g.normal(0, tamano, m.shape).astype(np.float32)
    return x


def medir(t: TallerGrande, x: np.ndarray, ejercicios: int, paso: int, tope: int | None = None) -> tuple[dict, list[dict], list[dict]]:
    """Escribe con el añadido x y mira cuánto lo reconoce quien aprende con el mismo puesto."""
    t.poner(x)
    huecos, antes = [{"j": j, "i": j + 1000 * paso} for j in range(ejercicios)], t.esc.max_fichas
    t.esc.max_fichas = tope or antes
    es = [t.ejercicio(h["i"]) for h in huecos]
    from abierto.escribir import Peticion
    t0 = time.time()
    ys = t._escribir([Peticion(t.entradas[e], s) for h, e in zip(huecos, es) for s in t.semillas(paso, h["j"], e)])
    s, t.esc.max_fichas = time.time() - t0, antes
    por, n = t.a["respuestas"], sum(len(y["f"]) for y in ys)
    grupos = [{"e": e, "r": ys[k * por:(k + 1) * por], "n": [a % 2 for a in range(por)]} for k, e in enumerate(es)]
    filas = t._filas(paso, huecos, grupos)
    return {"escritas": n, "segundos": round(s, 1), "fichas_por_segundo": round(n / s), "cortadas": sum(y["x"] != "eog" for y in ys)} | t.diferencias(filas), filas, ys


def partes(t: TallerGrande, que: list[str], salida: Path, dice, ejercicios=(24, 8, 0, 16)) -> dict:
    """`ejercicios`: cuántos en cada parte (redondeo, cada pieza, velocidad, aporte); 0 en velocidad: el doble de los que llenan la tarjeta."""
    r, cero = {}, pq.plano_inicial(t.formas, t.azar)

    def hacer(nombre, f):
        try:
            r[nombre] = f()
        except Exception as e:  # noqa: BLE001 - que un fallo no deje sin medir lo demás: la máquina ya está pagada
            r[nombre] = {"fallo": f"{type(e).__name__}: {e}"[:600]}
            traceback.print_exc()
            t.esc.dormir()
        dice(f"{nombre}: {json.dumps(r[nombre], ensure_ascii=False)[:700]}")
        fo.guardar_json(salida / "medida.json", r)

    if "redondeo" in que:
        def redondeo():
            from entrenar import expertos

            z, filas, _ = medir(t, cero, ejercicios[0], 1, 400)
            puesto = t.a.get("imitar", "si") == "si"
            imitar(t, not puesto)
            z["al_reves" if puesto else "imitando"] = t.diferencias(filas)
            imitar(t, puesto)
            expertos.EXACTO = True
            z["abriendo_en_32"] = t.diferencias(filas)
            expertos.EXACTO = False
            return z
        hacer("redondeo", redondeo)
    if "piezas" in que:
        for i, (n, cs) in enumerate(TIPOS.items()):
            def una(n=n, cs=cs, i=i):
                x = exagerado(t, cs, 0.02)
                z, filas, _ = medir(t, x, ejercicios[1], 2 + i, 250)
                t.poner(cero)
                return z | {"con_el_de_partida": t.diferencias(filas)}
            hacer("pieza " + n, una)
    if "velocidad" in que:
        hacer("velocidad", lambda: medir(t, cero, ejercicios[2] or 2 * max(8, t.llena), 20)[0])
    if "aporte" in que:
        def aporte():
            t.poner(exagerado(t, [""], 0.004))
            cab, g = t.resolver(30, [{"j": j, "i": 500 + j} for j in range(ejercicios[3])])
            (salida / "aporte.sobre").write_bytes(pq.sobre(cab, pq.empaquetar(g, 32) if g is not None else b""))
            return {k: cab[k] for k in ("grupos", "posiciones", "escritas", "bien", "hechas", "cortadas", "cambiadas", "kl", "seg_escribir", "seg_aprender", "leidas")}
        hacer("aporte", aporte)
    return r


def imitar(t: TallerGrande, si: bool) -> None:
    """Pone o quita el redondeo a 8 bits de lo que entra en cada pieza."""
    from entrenar import expertos

    for m in mo.sin_envoltorio(t.m).modules():
        if isinstance(m, expertos.Expertos):
            m.imitar = si
    expertos.REDONDEAR = si


def rehacer(t: TallerGrande, sobre: Path) -> dict:
    cab, carga = pq.abrir_sobre(sobre.read_bytes())
    t.poner(exagerado(t, [""], 0.004))
    r, h = t.repasar(cab)
    g = pq.desempaquetar(carga, sum(a * b for a, b in t.formas.values()), 32).astype(np.float64)
    return r | {"coseno": float(g @ h / np.linalg.norm(g) / np.linalg.norm(h)), "razon": float(np.linalg.norm(h) / np.linalg.norm(g))}


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    for x in ("--base", "--manifiesto", "--banco", "--salida"):
        p.add_argument(x, required=True)
    p.add_argument("--partes", default="redondeo,piezas,velocidad,aporte")
    p.add_argument("--rehacer", type=Path)
    p.add_argument("--corrector", default="banco.gimnasio:corregir")
    p.add_argument("--max-fichas", type=int, default=2048)
    p.add_argument("--filas", type=int, default=192)
    p.add_argument("--opciones", default="{}", help="para vLLM, en JSON; por ejemplo {\"memoria_gb\": 12}")
    a = p.parse_args()
    ini, dice = time.time(), lambda s: print(f"GRANDE [{time.time() - ini:5.0f} s] {s}", flush=True)
    salida = Path(a.salida)
    salida.mkdir(parents=True, exist_ok=True)
    (man, sha), conf = leer_manifiesto(a.manifiesto), json.loads((Path(a.base) / "config.json").read_text(encoding="utf-8"))
    aj = mesa.AJUSTES | {"objetivo": "escrita", "max_fichas": a.max_fichas}
    TallerGrande.motor = json.loads(a.opciones)
    t = TallerGrande(a.base, {"ajustes": aj, "azar": "5a" * 32, "formas": {n: list(f) for n, f in modelos.tensores_peft(conf, "todo", aj["r"]).items()}}, man, sha,
                     fo.leer_banco(a.banco), corrector=a.corrector, filas=a.filas)
    dice("cargado" + t._memoria())
    if a.rehacer:
        t.afinar(dice)
        r = {"rehecho": rehacer(t, a.rehacer)}
        dice(json.dumps(r))
        fo.guardar_json(salida / "rehecho.json", r)
        return
    t.afinar(dice)
    r = partes(t, a.partes.split(","), salida, dice) | {"aprender": {"a_la_vez": t.a_la_vez, "sin_ahorro": t.sin_ahorro}, "maquina": mo.maquina(t.d)}
    fo.guardar_json(salida / "medida.json", r)
    t.esc.cerrar()
    dice("MEDIDO")


if __name__ == "__main__":
    main()
