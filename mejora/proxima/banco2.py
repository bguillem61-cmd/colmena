"""Los ejercicios de la próxima ronda: los tipos nuevos (solo de examen) y los de siempre, también con un nivel más difícil.

  python -m proxima.banco2 ver [tipo] [nivel]        enseña ejemplos por pantalla

No cambia nada de `banco/`: el nivel 4 de los tipos de siempre se saca llamando a sus mismas funciones con listas más largas y números más grandes.
"""

from __future__ import annotations

import sys
from dataclasses import dataclass
from functools import cache
from unittest import mock

from comun.aleatorio import Azar
from comun.ficheros import leer_json, linea_json, sha256_texto

from banco import construir, familias
from banco.familias import Repetir
from banco.frases import Frases

from . import gastadas, tipos_mas  # noqa: F401  (tipos_mas apunta sus tipos en la lista)
from .tipos import SIN_EXPLICAR, TIPOS

FUENTES = leer_json(familias.RAIZ / "banco" / "fuentes.json")
ORIGEN = {"fuente": "claude", "quien": "Claude, la IA que programa el proyecto", "licencia": "Apache-2.0"}


def _otros_origenes(t) -> list[dict]:
    return [] if t.fuente == "claude" else [{"fuente": t.fuente, **{k: FUENTES[t.fuente][k] for k in ("quien", "licencia", "url")}}]


def fabricar(nombre: str, etiqueta: str, i: int, nivel: int = 1, version: int = 2) -> dict:
    """El ejercicio número i de un tipo nuevo. Con las mismas etiquetas sale siempre el mismo. version: la 1 es la que se midió (ver tipos.py)."""
    t = TIPOS[nombre]
    if nivel not in t.niveles:
        raise ValueError(f"{nombre} no tiene el nivel {nivel}")
    for k in range(3000):
        z = Azar("proxima", etiqueta, nombre, str(version), nivel, i, k)
        z.nivel, z.version = (nivel - 1) % 3 + 1, version
        try:
            enunciado, corrector, parametros = t.f(z)
            enunciado = enunciado.replace(" a el ", " al ").replace(" de el ", " del ").strip()
            break
        except Repetir:
            continue
    else:
        raise RuntimeError(f"{nombre}: no sale ningún ejercicio válido")
    if nivel > 3:
        enunciado = enunciado.replace("Responde con una fracción.", "La respuesta es una fracción.")
        enunciado += ("\n\n" if enunciado.endswith("`") else " ") + SIN_EXPLICAR
    return {"id": "px1-" + sha256_texto(linea_json([nombre, enunciado, corrector, parametros]))[:20], "familia": nombre, "idioma": "es", "enunciado": enunciado, "corrector": corrector,
            "parametros": parametros, "nunca_entrenar": True, "procedencia": {"generador": f"mejora/proxima/tipos.py#{nombre}", "semilla": f"{etiqueta}/{nombre}/{version}/{nivel}/{i}/{k}", "origenes": [ORIGEN, *_otros_origenes(t)]}}


def para_examen(nombre: str, etiqueta: str, i: int, nivel: int, vistos: set[str]) -> dict:
    """Como fabricar, pero nunca da un enunciado ya usado para medir la dificultad ni uno que esté en `vistos`, y lo apunta ahí."""
    if etiqueta.split("/")[0] in gastadas.ETIQUETAS:
        raise ValueError(f"«{etiqueta}» ya se usó para medir: un examen necesita otra etiqueta")
    for j in range(500):
        e = fabricar(nombre, f"{etiqueta}/{j}", i, nivel)
        h = gastadas.huella(e["enunciado"])
        if h not in vistos and h not in gastadas.gastadas():
            vistos.add(h)
            return e
    raise RuntimeError(f"{nombre}, nivel {nivel}: no quedan ejercicios sin usar")


# --- Los tipos de siempre, con el nivel 4 ---

@dataclass(frozen=True)
class _ConCuatro:
    """Un tipo de siempre al que se le deja pedir el nivel 4."""
    nombre: str
    categoria: str
    grupo: str
    frase: str
    f: object
    niveles: tuple[int, ...] = (4,)


def _largo(z, a, b):
    return z.entero(a * 36 // 10, b * 36 // 10)


def _mas(z, *por_nivel):
    """Sigue la serie: 1, 3, 9 → 27. Si no crece, se queda en el tercero."""
    a, b = por_nivel[-2:]
    return b * b // a if 0 < a < b else b


_frases = cache(Frases)

# Los que en la ronda 1 salieron demasiado fáciles hasta en el nivel 3 (24 aciertos de 32 o más, con el corrector nuevo) y tienen números o listas que alargar.
FACILES = """ecuacion.lineal ecuacion.sistema elemento.collatz elemento.entre_4_o_por_4 elemento.menos_indice elemento.por_2_o_por_menos_3 filtro.misma_cifra filtro.primos filtro.sin_impares filtro.sin_pares
interior.maximo lista.combinaciones lista.dos_que_suman lista.sumar_uno_a_todos lista.invertir lista.normalizar conjunto.cuantos_comunes conjunto.comunes cuenta.raiz_cuadrada cuenta.expresion funcion.valor
signos.cifras_en_orden signos.letras_en_orden lista.k_mayor lista.cambiar_extremos clase.donde_numeros clase.posicion_abecedario clase.suma_numeros lista.mayor_distancia""".split()


def fabricar_de_siempre(nombre: str, etiqueta: str, i: int, nivel: int, frases=None) -> dict:
    frases = frases if frases is not None else _frases()
    if nivel < 4:
        return construir.fabricar(nombre, etiqueta, i, frases, nivel)
    x = construir.FAMILIAS[nombre]
    with mock.patch.object(familias, "largo", _largo), mock.patch.object(familias, "mas", _mas), mock.patch.dict(construir.FAMILIAS, {nombre: _ConCuatro(x.nombre, x.categoria, x.grupo, x.frase, x.f)}):
        return construir.fabricar(nombre, etiqueta, i, frases, nivel)


def ver(nombres, nivel) -> None:
    for n in nombres:
        for v in ([nivel] if nivel else TIPOS[n].niveles if n in TIPOS else [4]):
            e = fabricar(n, "ver", 0, v) if n in TIPOS else fabricar_de_siempre(n, "ver", 0, v)
            print(f"=== {n}, nivel {v} {e['corrector']}\n{e['enunciado']}\n--> {e['parametros']}\n")


if __name__ == "__main__":
    ver([sys.argv[2]] if len(sys.argv) > 2 else list(TIPOS), int(sys.argv[3]) if len(sys.argv) > 3 else 0)
