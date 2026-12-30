"""De dos ramas de una misma carrera, cuál es la buena. La red puede partirse en dos un rato, y una mesa puede firmar dos apuntes para el mismo paso: entonces hay dos cadenas que empiezan igual.

    python -m premios.ramas mesa.json UNA/apuntes.jsonl OTRA/apuntes.jsonl      escribe {"mejor": "una" | "otra", "valen": [sí, sí]}

La regla es la de la carrera (enjambre/cadena.py, `mejor`): gana la que siguieron las cuentas que ya habían trabajado antes de separarse. Con las mismas dos ramas sale lo mismo en cualquier sitio, así
que los puestos acaban todos en la misma. Una rama que no cumple las reglas pierde siempre. Solo biblioteca estándar.
"""

from __future__ import annotations

import json
import sys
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


def elegir(conf: dict, una: Path, otra: Path) -> dict:
    from enjambre import cadena as ca
    a, b = abrir(conf, una), abrir(conf, otra)
    return {"mejor": "otra" if b and (not a or ca.mejor(a, b)) else "una", "valen": [a is not None, b is not None]}


if __name__ == "__main__":
    if len(sys.argv) != 4:
        raise SystemExit(__doc__)
    print(json.dumps(elegir(json.loads(Path(sys.argv[1]).read_text(encoding="utf-8")), Path(sys.argv[2]), Path(sys.argv[3]))))
