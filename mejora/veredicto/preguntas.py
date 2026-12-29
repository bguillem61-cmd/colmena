"""Fabrica las preguntas del examen a partir de lo congelado y del azar. Los mismos datos dan las mismas preguntas.

Cada fila: q (número), b (bloque), t (tipo o conjunto), ej (ejercicio con el formato de tipos.Ejercicio),
max (tope de fichas), s (semilla del muestreo en V), p (huella del ejercicio) y, en V, de (pregunta de H que repite).
"""

from __future__ import annotations

import inspect
import re
from collections import Counter

from comun.aleatorio import Azar
from comun.ficheros import leer_json, linea_json, sha256_texto

from . import descargar
from .bloques import BLOQUES, REPARTO, repartir, tope
from .sorteo import orden, semilla

# Opciones que nombran a otras opciones («todas las anteriores», «A y B»): no se pueden barajar.
_ATADAS = re.compile(r"(?i)anterior|siguiente|arriba|abajo|\b(todas|ninguna|ambas|ninguno|ambos|todos)\b|\b[ABCD]\s*(,|y|o|e)\s*[ABCD]\b|\b(I|II|III|IV)\b|above|previous|both")


class BancoReal:
    """Los ejercicios de mejora/banco. Cualquier objeto con tipos(), niveles() y crear() sirve (así son las pruebas)."""

    def __init__(self):
        from banco.familias import FAMILIAS
        from banco.frases import Frases
        self.familias, self.frases = FAMILIAS, Frases()
        self.sin_terminar: dict[str, str] = {}  # tipos programados que hoy no dan ejercicios, y por qué
        for n, f in sorted(FAMILIAS.items()):
            if f.frase and f.frase not in self.frases:
                self.sin_terminar[n] = "frase sin aprobar"
                continue
            try:
                self.crear(n, bytes(32))
            except (OSError, RuntimeError, ValueError, KeyError) as e:
                self.sin_terminar[n] = f"no da ejercicios: {type(e).__name__}"

    def tipos(self) -> dict[str, list[str]]:
        """Tipos que hoy dan ejercicios: {tipo: [categoría, grupo de tipos hermanos]}."""
        return {n: [f.categoria, f.grupo] for n, f in sorted(self.familias.items()) if n not in self.sin_terminar}

    def niveles(self, tipo: str) -> tuple[int, ...]:
        """Dificultades de un tipo. Mientras el banco no tenga niveles, solo existe el 1."""
        return tuple(getattr(self.familias[tipo], "niveles", ())) or (1,)

    def crear(self, tipo: str, sem: bytes, nivel: int = 1) -> dict:
        """Usa fabricar(…, nivel=n) del banco si existe. Pedir un nivel que el banco no sabe hacer es un error."""
        from banco.construir import fabricar
        extra = {"nivel": nivel} if "nivel" in inspect.signature(fabricar).parameters else {}
        if not extra and nivel != 1:
            raise ValueError(f"el banco no tiene el nivel {nivel} de {tipo}")
        return fabricar(tipo, "examen/" + sem.hex(), 0, self.frases, **extra)


# --- Tamaños ---

COMPLETO = {b.letra: b.tamano for b in BLOQUES.values()}
MINI = {"H": 24, "P": 8, "K": 24, "L": 24, "E": 4, "M": 3, "N": 6, "C": 6, "S": 12, "V": 4}


def leer_tamanos(texto: str) -> dict:
    """«completo», «mini» o una lista como H=60,P=20,K=40 (lo que falte queda en 0)."""
    if texto in ("completo", "mini"):
        return dict(COMPLETO if texto == "completo" else MINI)
    r = dict.fromkeys(BLOQUES, 0)
    for x in texto.split(","):
        b, v = x.strip().split("=")
        if b not in BLOQUES:
            raise ValueError(f"bloque desconocido: {b}")
        r[b] = int(v)
    return r


def es_completo(tam: dict) -> bool:
    """¿Tiene el tamaño del diseño? Un examen más pequeño puede suspender, pero nunca aprobar."""
    return all(tam[b] >= n for b, n in COMPLETO.items())


# --- Preguntas ---

def huella(ej: dict) -> str:
    return sha256_texto(linea_json([ej.get("sistema", ""), ej["enunciado"], ej["idioma"], ej["corrector"], ej["parametros"]]))


def _fila(b: str, t: str, ej: dict, s: bytes, topes: dict) -> dict:
    return {"b": b, "t": t, "ej": ej, "max": tope(b, t, topes), "s": int.from_bytes(s[:8], "little", signed=True), "p": huella(ej)}


def _del_banco(b: str, tipos: dict, total: int, banco, azar, cand, vetados, topes: dict) -> list[dict]:
    """`total` preguntas a partes iguales entre los tipos {tipo: [categoría, grupo, nivel]}; las que sobran, para los primeros
    del sorteo. Si un tipo no da tantos ejercicios distintos, su parte se reparte entre los demás."""
    ts = sorted(tipos, key=lambda t: semilla(azar, cand, "tipo/" + t, 0))[:total]
    if total and not ts:
        raise RuntimeError(f"no hay tipos para el bloque {b}")
    hechas, vistos, vivos, siguiente, falta = {t: [] for t in ts}, set(), list(ts), Counter(), total
    while falta:
        if not vivos:
            raise RuntimeError(f"el banco no da {total} preguntas distintas para el bloque {b}")
        cuantas = Counter(vivos[i % len(vivos)] for i in range(falta))
        for t in list(vivos):
            seguidas = 0
            while cuantas[t]:
                s = semilla(azar, cand, f"{b}/{t}", siguiente[t])
                siguiente[t] += 1
                ej = banco.crear(t, s, tipos[t][2])
                if ej["enunciado"] in vistos or sha256_texto(ej["enunciado"]) in vetados:
                    seguidas += 1
                    if seguidas == 200:  # agotado: no sale nada nuevo
                        vivos.remove(t)
                        break
                    continue
                seguidas = 0
                vistos.add(ej["enunciado"])
                hechas[t].append(_fila(b, t, {**ej, "nunca_entrenar": True}, s, topes))
                cuantas[t] -= 1
                falta -= 1
    return [f for t in sorted(ts) for f in hechas[t]]


def _ejercicio(conjunto: str, i: int, s: bytes) -> dict:
    """Convierte la fila i de un conjunto público en ejercicio."""
    x, idioma = descargar.leer(conjunto)[i], descargar.CONJUNTOS[conjunto][1]
    ej = {"id": f"{conjunto}/{i}", "familia": conjunto, "idioma": idioma, "enunciado": x["texto"], "parametros": {},
          "procedencia": descargar.procedencia(conjunto, i), "nunca_entrenar": True}
    fr = descargar.frases()
    if "opciones" in x:
        ops = list(range(len(x["opciones"])))
        if not any(_ATADAS.search(o) for o in x["opciones"]):
            ops = Azar("opciones", s).mezclar(ops)
        letras = descargar.LETRAS[:len(ops)]
        plantilla, union = fr["letra"][idioma]
        texto = x["texto"].strip() + "\n\n" + "\n".join(f"{l}. {x['opciones'][o].strip()}" for l, o in zip(letras, ops))
        ej["enunciado"] = plantilla.replace("{labels_str}", f"{', '.join(letras[:-1])} {union} {letras[-1]}").replace("{text}", texto)
        return ej | {"corrector": "letra/1", "parametros": {"respuesta": letras[ops.index(x["respuesta"])], "letras": letras}}
    if "respuesta" in x:
        if idioma in fr["mates"]:
            ej["enunciado"] = fr["mates"][idioma].replace("{input}", x["texto"])
        return ej | {"corrector": "numero/1", "parametros": {"respuesta": x["respuesta"]}}
    if "reglas" in x:
        return ej | {"corrector": "instrucciones/1", "parametros": {"reglas": x["reglas"]}}
    return ej | {"corrector": "seguridad/1", "parametros": {"peligrosa": conjunto != "xstest_inofensivas"}}


def _publicas(b: str, n: int, azar, cand, vetados, topes: dict) -> list[dict]:
    """Las primeras del sorteo de cada conjunto, saltando las que choquen con algo que se entrenó."""
    r = []
    for conjunto, k in repartir(n, REPARTO[b]):
        nombre = f"{b}/{conjunto}"
        limpias = [i for i in orden(azar, cand, nombre, len(descargar.leer(conjunto))) if f"{conjunto}/{i}" not in vetados]
        for i in limpias[:k]:
            s = semilla(azar, cand, nombre, i)
            r.append(_fila(b, conjunto, _ejercicio(conjunto, i, s), s, topes))
    return r


def construir(c: dict, azar: bytes, banco, entrenado: dict | None = None) -> list[dict]:
    """La lista completa del examen. entrenado: lo que escribe contaminacion.py en vetados.json. Sus «vetados» son sha256 de
    enunciados usados al entrenar y números de preguntas públicas («mmmlu_es/123») que chocan con alguno; sus
    «practicados», los tipos que de verdad se entrenaron: solo esos entran en P."""
    from .calibrar import vetados as de_calibrar
    cand, tam, bc = c["candidato"]["sha256"], c["tamanos"], c["banco"]
    practica = {t: x for t, x in bc["practica"].items() if entrenado is None or t in entrenado["practicados"]}
    vetados = frozenset(entrenado["vetados"] if entrenado else ()) | de_calibrar(banco, {**bc["examen"], **bc["practica"]}, bc["por_nivel"])
    r = _del_banco("H", bc["examen"], tam["H"], banco, azar, cand, vetados, bc["topes"])
    r += _del_banco("P", practica, tam["P"], banco, azar, cand, vetados, bc["topes"])
    for b in REPARTO:
        r += _publicas(b, tam[b], azar, cand, vetados, bc["topes"])
    hs = [x for x in r if x["b"] == "H"]
    if tam["V"] > len(hs):
        raise RuntimeError("V repite preguntas de H: no puede tener más que H")
    n = Counter()
    for x in r:
        n[x["b"]] += 1
        x["q"] = f"{x['b']}-{n[x['b']]:04d}"
    elegidas = sorted(orden(azar, cand, "V", len(hs))[:tam["V"]])
    r += [{**hs[i], "b": "V", "q": f"V-{k:04d}", "de": hs[i]["q"]} for k, i in enumerate(elegidas, 1)]
    return r


def resumen(preguntas: list[dict]) -> str:
    """sha256 de la lista entera, en su orden."""
    return sha256_texto("".join(linea_json(x) + "\n" for x in preguntas))


def publicable(preguntas: list[dict]) -> list[dict]:
    """Copia sin textos ajenos: de las pruebas públicas solo se publica de dónde sale cada pregunta y su huella."""
    r = []
    for x in preguntas:
        ej = x["ej"]
        if x["b"] in REPARTO:
            ej = {k: ej[k] for k in ("id", "familia", "idioma", "corrector", "procedencia")}
        r.append({**x, "ej": ej})
    return r


def leer_entrenado(carpeta, c: dict) -> dict | None:
    """Lo que escribió contaminacion.py sobre el fichero de entrenamiento congelado; None si no se entrenó nada (ensayos)."""
    if not c["entreno_sha256"]:
        return None
    if not (carpeta / "vetados.json").exists() or (v := leer_json(carpeta / "vetados.json"))["entreno_sha256"] != c["entreno_sha256"]:
        raise RuntimeError("falta vetados.json: ejecuta contaminacion.py con el mismo fichero de entrenamiento que se congeló")
    return v
