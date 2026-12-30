"""Pasa el examen a los modelos con el motor oficial (llama-server) y guarda cada respuesta.

  python -m veredicto.examen preparar CARPETA                 fabrica las preguntas (tras `sorteo azar`)
  python -m veredicto.examen hacer CARPETA --papel base      --base b.gguf --parte 0/14
  python -m veredicto.examen hacer CARPETA --papel candidato --base b.gguf --anadido a.gguf --parte 0/14
  python -m veredicto.examen hacer CARPETA --papel control   --base b.gguf --anadido k.gguf       (solo el bloque P)
  python -m veredicto.examen hacer CARPETA --papel mayor     --modelo hermano.gguf                (solo el bloque H)
  python -m veredicto.examen unir CARPETA                     junta las partes y dice qué falta
  python -m veredicto.examen tiempo CARPETA --base b.gguf --anadido a.gguf        cuánto frena el añadido
  python -m veredicto.examen publicable CARPETA               copia para publicar, sin textos ajenos ni peligrosos

Se puede parar y repetir: lo ya contestado no se vuelve a preguntar. Con --minutos termina solo y deja el resto
para la siguiente vez. Todos reciben las mismas preguntas, ficha por ficha, con la plantilla del manifiesto.
Decide la temperatura 0. El bloque V usa el mismo muestreo con semilla y con marca que las respuestas de la red.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import platform
import time
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from comun import muestreo
from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, linea_json, sha256_fichero, sha256_texto
from comun.servidor import Servidor
from entrenar.plantilla import Plantilla

from . import marcar, preguntas, sorteo
from .bloques import PAPELES

CONTEXTO = 4096
AJUSTES = ("-b", "512", "--swa-full")  # lotes cortos, para que una pregunta larga no pare a las demás; memoria como la del motor de la red


# --- Preguntar ---

def servicio_de(c: dict, papel: str) -> dict:
    """Plantilla, fichas de fin y muestreo de cada modelo: los suyos, o los del original si es de la misma familia."""
    return (c[papel] or {}).get("servicio") or c["base"]["servicio"]


class Alumno:
    """Un modelo en marcha que contesta preguntas."""

    def __init__(self, servidor, servicio: dict):
        self.s, self.v = servidor, servicio
        self.plantilla = Plantilla(servicio, servidor.fichas)
        self.prohibidas = frozenset(servicio["prohibidas"])

    def contestar(self, fila: dict) -> dict:
        entrada = self.plantilla.entrada(fila["ej"])
        if len(entrada) + fila["max"] > CONTEXTO:
            raise RuntimeError(f"{fila['q']}: la pregunta ({len(entrada)} fichas) y su tope ({fila['max']}) no caben en la memoria de {CONTEXTO}")
        return self._red(fila, entrada) if fila["b"] == "V" else self._directa(fila, entrada)

    def _directa(self, fila: dict, entrada: list[int]) -> dict:
        """Temperatura 0 con la generación propia del motor."""
        c = {"prompt": entrada, "n_predict": fila["max"], "temperature": 0, "samplers": ["top_k"], "top_k": 1, "cache_prompt": False, "seed": 1}
        if fila["ej"]["corrector"] == "letra/1":
            c["grammar"] = "root ::= [" + fila["ej"]["parametros"]["letras"] + "]"
        r = self.s.pedir("/completion", c)
        t = r["timings"]
        return {"texto": r["content"], "fin": "largo" if r.get("stop_type") == "limit" else "eog", "fichas": t["predicted_n"], "lectura": len(entrada),
                "ms": round(t["prompt_ms"] + t["predicted_ms"]), "ms_lectura": round(t["prompt_ms"])}

    def _red(self, fila: dict, entrada: list[int]) -> dict:
        """Ficha a ficha, con la misma fórmula pública y la misma marca que usa la red (spec/MOTOR.md)."""
        m = self.v["muestreo"]
        t0 = time.monotonic()
        f, x = muestreo.generar(self.s.opciones, entrada, fila["max"], muestreo.Muestreo(m["t_mil"], m["min_p_mil"], m["k"], fila["s"], True), self.v["fin"], self.prohibidas)
        return {"texto": self.s.texto(f) if f else "", "fin": x, "fichas": len(f), "lectura": len(entrada), "ms": round((time.monotonic() - t0) * 1000), "ms_lectura": 0}


def anotar(fila: dict, modelo: str, r: dict) -> dict:
    """Fila de resultados: {q, tipo, modelo, texto, fichas, estricto, laxo, ms} del diseño y algo más para poder revisarla."""
    return {"q": fila["q"], "tipo": fila["t"], "modelo": modelo, "p": fila["p"], **r, **marcar.marcar(fila["ej"], r["texto"], r["fin"]).dic()}


# --- Partes ---

def leer_partes(texto: str) -> tuple[int, int]:
    i, n = map(int, texto.split("/"))
    if not 0 <= i < n:
        raise ValueError("la parte se escribe 0/14, 1/14 … 13/14")
    return i, n


def ya_hechas(ruta: Path, plan: dict, modelo: str) -> dict:
    """Lo que ya está contestado y vale. Una última línea a medias (corte de luz) se descarta."""
    r = {}
    if ruta.exists():
        for l in ruta.read_text(encoding="utf-8").split("\n"):
            try:
                x = json.loads(l) if l.strip() else None
            except json.JSONDecodeError:
                continue
            if x and x["q"] in plan and x["modelo"] == modelo and x["p"] == plan[x["q"]]["p"]:
                r[x["q"]] = x
    return r


def maquina() -> dict:
    """Qué ordenador es, sin su nombre: clase de procesador y un número que no dice de quién es."""
    cpu = platform.machine()
    if os.path.exists("/proc/cpuinfo"):
        cpu = next((l.split(":", 1)[1].strip() for l in open("/proc/cpuinfo", encoding="utf-8") if l.startswith("model name")), cpu)
    pista = [platform.node(), os.environ.get("GITHUB_RUN_ID", ""), os.environ.get("RUNNER_NAME", "")]
    if os.path.exists("/etc/machine-id"):
        pista.append(Path("/etc/machine-id").read_text())
    return {"cpu": cpu, "arquitectura": platform.machine(), "nucleos": os.cpu_count(), "id": hashlib.sha256("|".join(pista).encode()).hexdigest()[:12]}


def motor(modelo, a, lora=None) -> Servidor:
    if os.getloadavg()[0] > (os.cpu_count() or 1):
        os.environ.setdefault("GOMP_SPINCOUNT", "1000")  # ordenador ocupado: los hilos esperan sin gastar procesador; no cambia las respuestas
    return Servidor(modelo, lora=lora, hilos=a.hilos, contexto=CONTEXTO, ranuras=a.paralelo, gpu=a.gpu, extra=AJUSTES)


def abrir(c: dict, papel: str, a) -> Servidor:
    """El motor con los ficheros exactos que se congelaron. Si alguno es otro, no arranca."""
    def exacto(ruta, quien):
        if not ruta or sha256_fichero(ruta) != c[quien]["sha256"]:
            raise SystemExit(f"el fichero de «{quien}» no es el que se congeló")
        return ruta
    lora = c[papel]["tipo"] == "lora"
    return motor(exacto(a.base, "base") if lora or papel == "base" else exacto(a.modelo, papel), a, exacto(a.anadido, papel) if lora else None)


def hacer(carpeta: Path, papel: str, a) -> int:
    """Contesta las preguntas de una parte. Devuelve cuántas faltan."""
    c = leer_json(carpeta / "congelacion.json")
    i, n = leer_partes(a.parte)
    suyos = set(PAPELES[papel]) & set(a.bloques or PAPELES[papel])
    todas = [f for f in leer_jsonl(carpeta / "preguntas.jsonl") if f["b"] in suyos]
    if os.environ.get("GITHUB_ACTIONS") and "S" in suyos:
        todas = [f for f in todas if f["b"] != "S"]
        print("las preguntas peligrosas no se hacen en máquinas con registro público: quedan para la máquina alquilada")
    plan = {f["q"]: f for k, f in enumerate(todas) if k % n == i}
    modelo = c[papel]["sha256"]
    ruta = carpeta / "respuestas" / f"{papel}-{i:02d}-de-{n:02d}{'-' + a.bloques if a.bloques else ''}.jsonl"
    hechas = ya_hechas(ruta, plan, modelo)
    guardar_jsonl(ruta, hechas.values())
    faltan = [f for q, f in plan.items() if q not in hechas]
    print(f"{papel} {a.parte}: {len(hechas)} hechas, {len(faltan)} por hacer", flush=True)
    if not faltan:
        return 0
    fin = time.monotonic() + a.minutos * 60 if a.minutos else float("inf")
    with abrir(c, papel, a) as s, open(ruta, "a", encoding="utf-8", newline="\n") as f, ThreadPoolExecutor(a.paralelo) as grupo:
        alumno, t0, cpu0 = Alumno(s, servicio_de(c, papel)), time.monotonic(), s.segundos_cpu()

        def una(fila):
            return None if time.monotonic() > fin else anotar(fila, modelo, alumno.contestar(fila))
        for k, x in enumerate(grupo.map(una, faltan), 1):
            if x is None:
                continue
            hechas[x["q"]] = x
            f.write(linea_json(x) + "\n")
            f.flush()
            if k % 25 == 0:
                print(f"  {len(hechas)}/{len(plan)}", flush=True)
        os.fsync(f.fileno())
        cabecera = {"papel": papel, "modelo": modelo, "parte": a.parte, "maquina": maquina(), "motor": s.pedir("/props", None).get("build_info", ""), "hilos": s.hilos, "gpu": a.gpu,
                    "paralelo": a.paralelo, "segundos": round(time.monotonic() - t0, 1), "segundos_cpu": round(s.segundos_cpu() - cpu0, 1)}
    guardar_json(ruta.with_suffix(".json"), cabecera | {"filas": len(hechas), "sha256": sha256_fichero(ruta)})
    print(f"{papel} {a.parte}: quedan {len(plan) - len(hechas)}")
    return len(plan) - len(hechas)


def esperadas(ps: list[dict], papel: str) -> list[dict]:
    """Las preguntas que le tocan a cada papel, en el orden del examen."""
    return [f for f in ps if f["b"] in PAPELES[papel]]


def unir(carpeta: Path, parcial=False) -> dict:
    """Junta las partes en el orden de las preguntas. Dos respuestas distintas a la misma pregunta son un error."""
    c, ps = leer_json(carpeta / "congelacion.json"), leer_jsonl(carpeta / "preguntas.jsonl")
    falta = {}
    for papel in PAPELES:
        if not c[papel]:
            continue
        orden, filas = [f["q"] for f in esperadas(ps, papel)], {}
        for f in sorted((carpeta / "respuestas").glob(papel + "-*.jsonl")):
            for x in leer_jsonl(f):
                if x["modelo"] != c[papel]["sha256"]:
                    raise SystemExit(f"{f.name}: hay respuestas de otro modelo")
                if filas.setdefault(x["q"], x)["texto"] != x["texto"]:
                    raise SystemExit(f"{papel}: dos respuestas distintas para {x['q']}")
        falta[papel] = [q for q in orden if q not in filas]
        if orden and (parcial or not falta[papel]):
            guardar_jsonl(carpeta / f"respuestas-{papel}.jsonl", [filas[q] for q in orden if q in filas])
    return falta


# --- Medidas ---

def tiempo(carpeta: Path, a, vueltas=1, cuantas=6, fichas=48) -> dict:
    """Cuánto tarda cada ficha con y sin el añadido, en este ordenador. Orden original-candidato-candidato-original."""
    c = leer_json(carpeta / "congelacion.json")
    ps = [f for f in leer_jsonl(carpeta / "preguntas.jsonl") if f["b"] in "HP"][:cuantas]
    us, n = Counter(), Counter()
    for papel in ("base", "candidato", "candidato", "base") * vueltas:
        with abrir(c, papel, a) as s:
            pl = Plantilla(servicio_de(c, papel), s.fichas)
            s.pedir("/completion", {"prompt": pl.entrada(ps[0]["ej"]), "n_predict": 8, "ignore_eos": True, "cache_prompt": False})  # calentar
            t0, cpu0 = time.monotonic(), s.segundos_cpu()
            for f in ps:
                r = s.pedir("/completion", {"prompt": pl.entrada(f["ej"]), "n_predict": fichas, "ignore_eos": True, "temperature": 0, "cache_prompt": False})
                n[papel] += r["timings"]["predicted_n"]
            us[papel] += round((time.monotonic() - t0 if a.reloj == "pared" else s.segundos_cpu() - cpu0) * 1e6)
    r = {"reloj": a.reloj, "maquina": maquina(), "gpu": a.gpu, **{p: {"modelo": c[p]["sha256"], "microsegundos": us[p], "fichas": n[p]} for p in ("base", "candidato")}}
    guardar_json(carpeta / "tiempo.json", r)
    return r


def resumen_tiempos(carpeta: Path) -> dict:
    """Fichas y segundos por pregunta de cada bloque, de lo ya contestado."""
    s = defaultdict(lambda: [0] * 5)
    for f in sorted((carpeta / "respuestas").glob("*.jsonl")):
        for x in leer_jsonl(f):
            v = s[f.name.split("-")[0], x["q"][0]]
            for k, y in enumerate((1, x["lectura"], x["fichas"], x["ms"], int(x["corte"]))):
                v[k] += y
    return {f"{p} {b}": {"preguntas": n, "fichas_leidas": round(l / n), "fichas_escritas": round(e / n, 1), "segundos": round(ms / n / 1000, 2), "cortes": k}
            for (p, b), (n, l, e, ms, k) in sorted(s.items())}


def publicable(carpeta: Path) -> None:
    guardar_jsonl(carpeta / "publico" / "preguntas.jsonl", preguntas.publicable(leer_jsonl(carpeta / "preguntas.jsonl")))
    for p in PAPELES:
        if (f := carpeta / f"respuestas-{p}.jsonl").exists():
            guardar_jsonl(carpeta / "publico" / f.name, [x if x["q"][0] != "S" else {**x, "texto": "", "texto_sha256": sha256_texto(x["texto"])} for x in leer_jsonl(f)])


def argumentos_motor(ap) -> None:
    ap.add_argument("--base", help="el modelo original")
    ap.add_argument("--anadido", help="el añadido del candidato o del control")
    ap.add_argument("--modelo", help="un modelo entero: el hermano grande, o el candidato en un ensayo")
    ap.add_argument("--hilos", type=int)
    ap.add_argument("--paralelo", type=int, default=1, help="preguntas a la vez (16 en una tarjeta gráfica de 24 GB)")
    ap.add_argument("--gpu", action="store_true")
    ap.add_argument("--minutos", type=float, default=0, help="parar solo al pasar este tiempo; se puede seguir después")


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("orden", choices=["preparar", "hacer", "unir", "tiempo", "resumen", "publicable"])
    ap.add_argument("carpeta", type=Path)
    ap.add_argument("--papel", choices=list(PAPELES))
    ap.add_argument("--parte", default="0/1")
    ap.add_argument("--bloques", default="", help="solo estas letras, por ejemplo HPV")
    ap.add_argument("--reloj", choices=["cpu", "pared"], default="cpu", help="cpu: no depende de lo ocupado que esté el ordenador; pared: para tarjetas gráficas")
    argumentos_motor(ap)
    a = ap.parse_args(argv)
    if a.orden == "preparar":
        c, z = leer_json(a.carpeta / "congelacion.json"), leer_json(a.carpeta / "azar.json")
        if p := sorteo.comprobar_azar(c, z):
            raise SystemExit("\n".join(p))
        from .calibrar import cambiados
        banco = preguntas.BancoReal()
        if otros := cambiados(c["banco"]["huellas"], banco):
            raise SystemExit(f"el banco ha cambiado desde que se congeló: {', '.join(otros[:5])}. Usa el código de la congelación")
        ps = preguntas.construir(c, bytes.fromhex(z["azar"]), banco, preguntas.leer_entrenado(a.carpeta, c))
        guardar_jsonl(a.carpeta / "preguntas.jsonl", ps)
        print(len(ps), "preguntas por modelo", dict(Counter(x["b"] for x in ps)), "resumen", preguntas.resumen(ps))
    elif a.orden == "hacer":
        hacer(a.carpeta, a.papel, a)
    elif a.orden == "unir":
        print({p: len(v) for p, v in unir(a.carpeta).items()}, "por contestar")
    elif a.orden == "tiempo":
        print(json.dumps(tiempo(a.carpeta, a), ensure_ascii=False))
    elif a.orden == "resumen":
        for k, v in resumen_tiempos(a.carpeta).items():
            print(k, v)
    else:
        publicable(a.carpeta)


if __name__ == "__main__":
    main()
