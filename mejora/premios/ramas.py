"""De dos ramas de una misma carrera, cuál es la buena. La red puede partirse en dos un rato, y una mesa puede firmar dos apuntes para el mismo paso: entonces hay dos cadenas que empiezan igual.

    python -m premios.ramas mesa.json UNA/apuntes.jsonl OTRA/apuntes.jsonl [--azar-de RONDAS.json]      escribe {"mejor": "una" | "otra", "valen": [sí, sí]}

UNA es la que ya se tiene. La regla es la de la carrera (enjambre/cadena.py, `mejor`): gana la que siguieron las cuentas que ya tenían trabajo comprobado antes de separarse, y no vale la que le quita el
mando a una mesa que seguía ahí. Con las mismas dos ramas sale lo mismo en cualquier sitio, así que los puestos acaban todos en la misma. Una rama que no cumple las reglas pierde siempre, o que publica un
azar que no es el que salió: RONDAS.json es {ronda: azar} de drand, con su firma ya comprobada; si falta alguna de las que publican, sale con 7 y dice cuáles, {"faltan_rondas": […]}.

Y si UNA lleva más de una ventana de apuntes (30) desde que se separaron, no se deja: quien vuelve a lo de hace mucho con una rama escrita a solas llega tarde. Solo biblioteca estándar.
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path


def abrir(conf: dict, f: Path):
    """La cadena de un fichero, comprobada entera, o None si algo no vale."""
    from enjambre import cadena as ca
    cad = ca.Cadena(conf)
    try:
        for l in filter(bytes.strip, f.read_bytes().split(b"\n")):
            e = ca.leer_apunte(json.loads(l))
            cad.comprobar(e)
            cad.sumar(e)
    except (ValueError, KeyError, TypeError, AttributeError, IndexError):
        return None
    return cad


def firmada(cad, desde: int) -> bool:
    """¿Firmó cada cual lo que dicen esos apuntes que es suyo? Las mesas lo ven con los ficheros; aquí basta la cadena."""
    return all(cad.firmado(x) for e in cad.es[desde:] if e.tipo == "paso" for x in e.c["aportes"] + e.c["espera"] + e.c["repasos"])


def elegir(conf: dict, una: Path, otra: Path, sabidas=()) -> dict:
    from enjambre import cadena as ca
    cads, faltan = [abrir(conf, una), abrir(conf, otra)], set()
    k = ca.comun(*cads) if all(cads) else 0
    cads = [cad if cad and firmada(cad, k) else None for cad in cads]  # lo de antes de separarse es lo mismo en las dos
    for i, cad in enumerate(cads):
        try:
            if cad:
                cad.azar.comparar(cad.es, dict(sabidas))
        except ca.Faltan as x:
            faltan |= {*x.args[0]}
        except ca.Falsa:
            cads[i] = None
    if faltan:
        raise ca.Faltan(sorted(faltan))
    a, b = cads
    tarde = a and b and len(a.es) - k > a.r["ventana"]
    return {"mejor": "otra" if b and not tarde and (not a or ca.mejor(a, b)) else "una", "valen": [a is not None, b is not None]}


def main() -> int:
    from enjambre import cadena as ca
    p = argparse.ArgumentParser(prog="python -m premios.ramas", description=__doc__.splitlines()[0])
    for x in ("ajustes", "una", "otra"):
        p.add_argument(x, type=Path)
    p.add_argument("--azar-de", type=Path, metavar="RONDAS.json", help="{ronda: azar} de drand, con su firma ya comprobada")
    x = p.parse_args()
    leer = lambda f: json.loads(f.read_text(encoding="utf-8"))
    try:
        print(json.dumps(elegir(leer(x.ajustes), x.una, x.otra, leer(x.azar_de) if x.azar_de else {})))
        return 0
    except ca.Faltan as f:
        print(json.dumps({"faltan_rondas": f.args[0]}))
        return 7


if __name__ == "__main__":
    raise SystemExit(main())
