"""Comprueba que nada de lo que se entrenó copia una pregunta del examen. Se hace después de congelar y antes de preparar.

Se compara cada fila de entrenamiento con TODAS las preguntas públicas que podrían salir:
  1. si su fuente está en la lista de vetadas de publicos.json, o lleva una marca de «no entrenar», no hay examen;
  2. si su texto normalizado (minúsculas, sin tildes ni signos) es igual al de una pregunta;
  3. si comparte 10 palabras seguidas con una pregunta;
  4. si tiene la misma respuesta y al menos el 60 % de los mismos números (dos o más): así se cazan las traducidas.
Una pregunta pública que choca se quita del sorteo y entra la siguiente. De los ejercicios del banco no puede salir
ninguno con el mismo enunciado que uno de entrenamiento. Y si se entrenó un tipo que era solo de examen, no hay examen.

Hay que darle todo lo que se usó al entrenar, también las preguntas generales de recuerdo, en el mismo orden que al
congelar. Deja en la carpeta una copia de lo entrenado (entreno.jsonl), vetados.json y contaminacion.json. El veredicto repite esta
cuenta desde la copia: como vetados.json influye en qué preguntas salen, nadie puede retocarlo a su favor.

  python -m veredicto.contaminacion CARPETA --entreno banco.jsonl recuerdo.jsonl
  python -m veredicto.contaminacion --prueba        planta 40 fugas a propósito y cuenta cuántas se cazan
"""

from __future__ import annotations

import argparse
import hashlib
import re
import sys
import unicodedata
from collections import Counter
from pathlib import Path

from comun.aleatorio import Azar
from comun.contaminacion import cifras, normaliza
from comun.ficheros import guardar_json, leer_json, leer_jsonl, linea_json, sha256_fichero, sha256_texto

from . import descargar

SEGUIDAS = 10
PARTE_NUMEROS = 0.6


def _numero(r) -> str | None:
    """La respuesta, si es un solo número."""
    r = r[0] if isinstance(r, list) and len(r) == 1 else r
    r = str(r).replace(",", "").strip() if isinstance(r, (str, int)) else ""
    return (r.rstrip("0").rstrip(".") if "." in r else r) if re.fullmatch(r"-?\d+(\.\d+)?", r) else None


def _seguidas(ps: list[str]) -> set[str]:
    return {" ".join(ps[i:i + SEGUIDAS]) for i in range(len(ps) - SEGUIDAS + 1)}


class Vigia:
    """Índice de preguntas de examen: {número: (texto, respuesta)}."""

    def __init__(self, preguntas: dict[str, tuple[str, object]]):
        self.iguales, self.seguidas, self.numeros = {}, {}, {}
        for q, (texto, respuesta) in preguntas.items():
            ps = normaliza(texto)
            self.iguales.setdefault(" ".join(ps), []).append(q)
            for g in _seguidas(ps):
                self.seguidas.setdefault(g, []).append(q)
            c = cifras(texto)
            if (r := _numero(respuesta)) is not None and sum(c.values()) >= 2:
                self.numeros.setdefault(r, []).append((q, c))

    def choques(self, texto: str, respuesta=None) -> dict[str, str]:
        """{pregunta de examen: por qué choca}."""
        ps, r = normaliza(texto), {}
        if not ps:
            return r
        if (n := _numero(respuesta)) in self.numeros:
            c = cifras(texto)
            for q, suyos in self.numeros[n]:
                if sum((c & suyos).values()) >= max(2, PARTE_NUMEROS * max(sum(suyos.values()), sum(c.values()))):
                    r[q] = "misma respuesta y mismos números"
        for g in _seguidas(ps):
            r |= dict.fromkeys(self.seguidas.get(g, ()), f"{SEGUIDAS} palabras seguidas")
        return r | dict.fromkeys(self.iguales.get(" ".join(ps), ()), "texto igual")


_VETADAS = [normaliza(v) for v in descargar.REGISTRO["vetadas_para_entrenar"]]


def fuente_vetada(ej: dict) -> str:
    """Motivo si esta fila nunca debió entrenarse; texto vacío si su origen es bueno."""
    p = ej.get("procedencia") or {}
    origenes = [o for o in [p, *p.get("origenes", ()), *p.get("partes", ())] if isinstance(o, dict)]
    for f in [str(o.get(k, "")) for o in origenes for k in ("fuente", "url", "lugar")] + [str(ej.get("familia", ""))]:
        ps = normaliza(f)
        for v in _VETADAS:
            if any(ps[i:i + len(v)] == v for i in range(len(ps) - len(v) + 1)):
                return "fuente vetada: " + " ".join(v)
    t = linea_json(ej).lower()
    return "lleva una marca de no entrenar" if any(c in t for c in descargar.REGISTRO["canarios"]) else ""


def publicas(idiomas=("es", "ca", "en")) -> dict[str, tuple[str, object]]:
    """Todas las preguntas públicas que podrían salir en un examen, con su texto original."""
    return {f"{c}/{i}": (x["texto"], x.get("respuesta") if isinstance(x.get("respuesta"), str) else None)
            for c, (_, idioma, _, _) in descargar.CONJUNTOS.items() if idioma in idiomas for i, x in enumerate(descargar.leer(c))}


def revisar(entreno: list[dict], solo_examen=(), vigia: Vigia | None = None) -> dict:
    """Informe completo: filas graves, preguntas públicas que se quitan y por qué. solo_examen: tipos que no se podían practicar."""
    v = vigia or Vigia(publicas())
    graves, quitar = {}, {}
    for i, e in enumerate(entreno):
        if m := "tipo solo de examen: " + e["familia"] if e.get("familia") in solo_examen else fuente_vetada(e):
            graves[str(e.get("id", i))] = m
        for q, m in v.choques(e["enunciado"], (e.get("parametros") or {}).get("respuesta")).items():
            quitar.setdefault(q, [m, str(e.get("id", i))])
    return {"filas": len(entreno), "graves": graves, "por_regla": dict(sorted(Counter(m for m, _ in quitar.values()).items())), "quitar": dict(sorted(quitar.items()))}


def juntar(ficheros) -> bytes:
    """Todo lo entrenado, un fichero detrás de otro."""
    return b"".join(Path(f).read_bytes().rstrip(b"\n") + b"\n" for f in ficheros)


def vetados(entreno: list[dict], informe: dict, sha: str) -> dict:
    """Lo que no puede salir en el examen y qué tipos se practicaron de verdad."""
    return {"entreno_sha256": sha, "vetados": sorted({sha256_texto(x["enunciado"]) for x in entreno} | set(informe["quitar"])),
            "practicados": sorted({x["familia"] for x in entreno if x.get("familia")})}


def repetir(carpeta: Path, c: dict) -> list[str]:
    """Vuelve a hacer la cuenta desde la copia de lo entrenado. Lista vacía: vetados.json es el que tiene que ser."""
    f = carpeta / "entreno.jsonl"
    if not f.exists() or sha256_fichero(f) != c["entreno_sha256"]:
        return ["falta la copia de lo entrenado, o no es la que se congeló"]
    filas = leer_jsonl(f)
    r = revisar(filas, c["banco"]["examen"])
    if r["graves"]:
        return [f"se entrenó con {len(r['graves'])} ejercicios que no se podían usar"]
    if not (carpeta / "vetados.json").exists() or leer_json(carpeta / "vetados.json") != vetados(filas, r, c["entreno_sha256"]):
        return ["vetados.json no sale de lo que se entrenó"]
    return []


# --- La prueba de la prueba: 40 fugas plantadas ---

def _otro_formato(z: Azar, t: str) -> str:
    """El mismo texto con otras mayúsculas, sin tildes, con otros signos y otros espacios."""
    t = "".join(c for c in unicodedata.normalize("NFD", t) if not unicodedata.combining(c))
    return "  ".join(p.upper() if z.moneda(1, 3) else p for p in t.replace(",", ";").replace(".", " ...").split())


def plantar(etiqueta="fugas/1") -> dict[str, list[tuple]]:
    """Cuatro grupos de 10: iguales, con otro formato, metidas en un texto más largo y traducidas (inglés contra español)."""
    z = Azar(etiqueta)
    largas = [t for q, (t, _) in publicas().items() if len(t.split()) >= 14 and not q.startswith(("aya", "xstest"))]
    a, b, c = (z.muestra(largas, 10) for _ in range(3))
    relleno = lambda: " ".join(str(z.entero(10, 99)) for _ in range(12))
    ingles = descargar._jsonl("gsm8k_en")[:250]  # los mismos 250 problemas que MGSM, en su idioma original
    trad = z.muestra([d for d in ingles if sum(cifras(d["question"]).values()) >= 2], 10)
    return {
        "iguales": [(t,) for t in a],
        "otro formato": [(_otro_formato(z, t),) for t in b],
        "dentro de otro texto": [(f"{relleno()} {' '.join(normaliza(t)[1:13])} {relleno()}",) for t in c],
        "traducidas": [(d["question"], d["answer"].rsplit("####", 1)[1].strip()) for d in trad],
    }


def prueba() -> dict:
    """Las traducidas se buscan solo contra las versiones en español y catalán: únicamente pueden caer por los números."""
    v, sin_ingles = Vigia(publicas()), Vigia(publicas(("es", "ca")))
    return {k: {"plantadas": len(fs), "cazadas": sum(bool((sin_ingles if k == "traducidas" else v).choques(*f)) for f in fs)} for k, fs in plantar().items()}


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("carpeta", type=Path, nargs="?")
    ap.add_argument("--entreno", nargs="+", type=Path, help="los mismos ficheros que se congelaron, en el mismo orden")
    ap.add_argument("--prueba", action="store_true")
    a = ap.parse_args(argv)
    if a.prueba:
        r = prueba()
        print(r)
        return 0 if all(x["cazadas"] == x["plantadas"] for x in r.values()) else 1
    if not a.carpeta or not a.entreno:
        ap.error("hacen falta la carpeta del examen y --entreno")
    c, todo = leer_json(a.carpeta / "congelacion.json"), juntar(a.entreno)
    if (sha := hashlib.sha256(todo).hexdigest()) != c["entreno_sha256"]:
        raise SystemExit("esos no son los ficheros de entrenamiento que se congelaron")
    copia = a.carpeta / "entreno.jsonl"
    copia.write_bytes(todo)
    filas = leer_jsonl(copia)
    r = revisar(filas, c["banco"]["examen"])
    guardar_json(a.carpeta / "contaminacion.json", {"entreno_sha256": sha, **r})
    print(r["filas"], "filas de entrenamiento;", len(r["quitar"]), "preguntas públicas quitadas del sorteo", r["por_regla"])
    if r["graves"]:
        print("NO HAY EXAMEN:", len(r["graves"]), "filas nunca debieron entrenarse:", sorted(set(r["graves"].values()))[:5])
        return 1
    guardar_json(a.carpeta / "vetados.json", vetados(filas, r, sha))
    return 0


if __name__ == "__main__":
    sys.exit(main())
