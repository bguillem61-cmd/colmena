"""Propiedades de todas las familias: lo correcto se acepta; lo malo, lo vacío y lo alterado se rechaza."""

import json
import re

import pytest

from banco import construir as co
from banco import familias as fa
from banco import puerta
from banco.frases import ORIGEN, huecos
from comun.correctores import canonica, corregir
from comun.ficheros import leer_jsonl


class FrasesDePrueba(dict):
    """Usa el texto original (en inglés) de cada fuente: así las pruebas no dependen de la traducción."""

    def __init__(self):
        super().__init__({f["id"]: {**f, "es": f["texto"], "traduccion": None} for f in leer_jsonl(ORIGEN)})


FR = FrasesDePrueba()
LEXEMAS = (fa.INST / "nombres.jsonl").exists() and (fa.INST / "verbos.jsonl").exists()
NECESITAN = re.compile(r"^(nombre|verbo)\.|palabras\.alfabetico|erratas\.")
NOMBRES = [pytest.param(n, marks=pytest.mark.skipif(bool(NECESITAN.match(n)) and not LEXEMAS, reason="faltan lexemas")) for n in sorted(fa.FAMILIAS)]


def alterada(e):
    """Una respuesta con la misma forma que la buena, pero falsa."""
    p = json.loads(json.dumps(e["parametros"]))
    r = p["respuesta"]
    c = e["corrector"]
    if c == "numero/1":
        p["respuesta"] = str(int(r) + 7) if re.fullmatch(r"-?\d+", str(r)) else str(float(r) + 0.7)
    elif c == "lista/1":
        # la misma lista con el primer elemento cambiado
        p["respuesta"] = [["999999"] if isinstance(r[0], list) else 999999, *r[1:]] if r else [1]
    elif c == "texto/1":
        p["respuesta"] = [r[0] + "zq"]
    elif c == "opcion/1":
        p["respuesta"] = next(o for o in p["opciones"] if o != r)
    elif c == "json/1":
        k = next(iter(r))
        p["respuesta"][k] = str(r[k]) + "0"
    elif c == "polinomio/1":
        k = next(iter(r))
        p["respuesta"][k] = str(int(r[k]) + 1 or 5)
    elif c == "hora/1":
        p["respuesta"] = f"{(int(r[:2]) + 1) % 24:02d}{r[2:]}"
    return canonica({**e, "parametros": p})


@pytest.mark.parametrize("nombre", NOMBRES)
def test_propiedades(nombre):
    vistos, niveles = set(), fa.FAMILIAS[nombre].niveles
    for i in range(45):
        nivel = niveles[i % len(niveles)]
        e = co.fabricar(nombre, "prueba", i, FR, nivel)
        assert e == co.fabricar(nombre, "prueba", i, FR, nivel), "no es repetible"
        vistos.add(e["enunciado"])
        bien = canonica(e)
        n = corregir(e, bien)
        assert n.estricta and n.robusta, (e["enunciado"][-300:], bien)
        mal, copia = alterada(e), e["enunciado"][-150:]  # los modelos suelen empezar copiando los datos del enunciado
        for envuelta in (f"**{bien}**", f"Primero hago las cuentas: 7, 8 y 9.\n\nRespuesta: {bien}", f"Es sencillo.\n\n{bien}\n", f"```\n{bien}\n```",
                         f"Parto de esto:\n{copia}\n\n**Resultado:**\nEs lo siguiente:\n{bien}", f"{bien}\n\n*Nota: con 3 cambios saldría {mal}.*",
                         f"{copia}\n\nRespuesta final:\n```\n{bien}\n```\n\n**Notas:**\n\n* Lo contrario sería {mal}\n\n¿Quieres que mire otra cosa?"):
            assert corregir(e, envuelta).robusta, (envuelta, e["parametros"])
        for m in (mal, f"Respuesta: {mal}", "", "   ", "No lo sé.", "[]" if e["corrector"] == "lista/1" and e["parametros"]["respuesta"] else "?",
                  f"{copia}\n\n**Resultado:**\n{mal}", f"{mal}\n\nNota: también podría ser {bien}"):
            n = corregir(e, m)
            assert not n.estricta and not n.robusta, (m, e["parametros"], e["enunciado"][-200:])
        assert len(json.dumps(e, ensure_ascii=False)) < 8000
    assert len(vistos) >= 30, "salen demasiados ejercicios iguales"


@pytest.mark.parametrize("nombre", NOMBRES)
def test_procedencia(nombre):
    for i in range(6):
        e = co.expandir(co.fabricar(nombre, "prueba", i, FR))
        assert puerta.revisar_ejercicio(e, FR) == [], e["enunciado"][-300:]


def test_frases_que_usan_las_familias_existen():
    usadas = {f.frase for f in fa.FAMILIAS.values() if f.frase}
    assert usadas <= set(FR)
    for f in FR.values():
        assert not huecos(f["texto"]) or f["fuente"] == "dm"


def test_los_niveles_crecen():
    def tamano(n, nivel):
        es = [co.fabricar(n, "nivel", i, FR, nivel) for i in range(12)]
        return sum(len(e["enunciado"]) + len(canonica(e)) for e in es)
    con = [n for n, f in fa.FAMILIAS.items() if f.niveles == (1, 2, 3)]
    assert len(con) >= 90
    for n in con:
        assert tamano(n, 1) < tamano(n, 2) < tamano(n, 3), n
    with pytest.raises(ValueError):
        co.fabricar("verbo.presente", "x", 0, FR, 2)


def test_azar_distinto_por_etiqueta():
    a = [co.fabricar("cuenta.suma", "ES-1", i, FR)["enunciado"] for i in range(50)]
    b = [co.fabricar("cuenta.suma", "examen", i, FR)["enunciado"] for i in range(50)]
    assert not set(a) & set(b)
