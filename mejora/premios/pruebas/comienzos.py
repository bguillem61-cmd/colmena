"""De dónde puede partir una carrera: los casos de comienzos.json, que son los mismos que mira el calculador de Go (interno/asiento/encadenar_test.go), y cómo los decide el de aquí."""

import json
from pathlib import Path

from premios import semana

CASOS = Path(__file__).with_name("comienzos.json")
RED = {"contratos": {"genesis": 0}, "perfil": {"dia": 1, "ensenar": {"receta": "buena"}}}  # una semana son siete segundos


def decide(x: dict) -> str:
    """vale, no o falta."""
    def registros(i, _huella=""):
        semana.pide(i in x["carreras"], "no está")
        c = x["carreras"][i]
        return c | {"id": i}, [{"id": k, "ms": ms, "huella": h, "paso": bool(h), "quien": c["abre"], "fin": c["fin"] and n == len(c["pasos"]) - 1} for n, (ms, h, k) in enumerate(c["pasos"])]
    nota = lambda w: (lambda n: n and {"carrera": n[0], "apunte": n[1]})(x["notas"].get(str(w)))
    try:
        mal = semana.mal_comienzo(*registros(x["carrera"]), x["e"], RED, lambda w: x["parches"][min(w, len(x["parches"]) - 1)], lambda w: x["pagadas"].get(str(w)), nota,
                                  lambda q, _: 0 if q == "puesto" else None, registros)
    except semana.NoVale:
        return "falta"
    return "no" if mal else "vale"


def hechos() -> list[dict]:
    return json.loads(CASOS.read_text(encoding="utf-8"))
