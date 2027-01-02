"""De dos ramas de una misma carrera, cuál es la buena. La red puede partirse en dos un rato, y una mesa puede firmar dos apuntes para el mismo paso: entonces hay dos cadenas que empiezan igual.

    python -m premios.ramas mesa.json UNA/apuntes.jsonl OTRA/apuntes.jsonl [--azar-de RONDAS.json] [--sin-tope]      escribe {"mejor": "una" | "otra", "valen": [sí, sí]}

UNA es la que ya se tiene. La regla es la de la carrera (enjambre/cadena.py, `mejor`): gana la que siguieron las cuentas que ya tenían trabajo comprobado antes de separarse, y no vale la que le quita el
mando a una mesa que seguía ahí. Con las mismas dos ramas sale lo mismo en cualquier sitio, así que los puestos acaban todos en la misma si se enteran a tiempo. Una rama que no cumple las reglas pierde siempre, o que publica un
azar que no es el que salió: RONDAS.json es {ronda: azar} de drand, con su firma ya comprobada; si falta alguna de las que publican, sale con 7 y dice cuáles, {"faltan_rondas": […]}.

Y si UNA lleva más de una ventana de apuntes (30) desde que se separaron, no se deja: quien vuelve a lo de hace mucho con una rama escrita a solas llega tarde. Eso vale si los apuntes de UNA se conocieron a su hora, que de la cadena no sale: a quien acaba de
llegar no lo ata la primera que le enseñen. Un puesto lo sabe y lo mira él antes de preguntar (interno/carreras/rama.go): con --sin-tope aquí no se mira. Entonces cada puesto se queda con la suya, y quien abre una carrera lo puede hacer a propósito: por eso lo que se paga no
depende de esto pasado un plazo, sino de quien propone las cuentas (interno/asiento/propone.go).

Con la misma cadena dos veces dice si cumple las reglas: se lo pregunta un puesto de cada relevo que le llega, antes de guardarlo (interno/carreras/llega.go). Solo biblioteca estándar.
"""

from __future__ import annotations

import argparse
import json
from pathlib import Path


def abrir(conf: dict, una: Path, otra: Path) -> tuple:
    """(lo que tienen en común, y las dos cadenas), comprobadas enteras; None en vez de la que no valga. Lo común se comprueba una vez y se guarda resumido: suele ser casi todo, y entero, por
    duplicado, no cabría en un servidor pequeño."""
    from enjambre import cadena as ca
    from enjambre import registros

    class Con(ca.Cadena):
        """Sabe cómo estaba al separarse, que con los apuntes resumidos no lo podría rehacer."""
        tronco = None

        def hasta(self, n):
            if self.tronco and n == len(self.tronco.es):
                return self.tronco.copia()
            return super().hasta(n)

    def leer(f):
        """Un apunte tras otro, con su firma mirada; None desde el primero que no se entienda."""
        with open(f, "rb") as g:
            for l in filter(bytes.strip, g):
                try:
                    yield ca.leer_apunte(json.loads(l))
                except MALAS:
                    yield None
                    return

    def sigue(cad, e, resto):
        """Esa cadena con lo que queda de su fichero, o None si algo no vale."""
        while e is not FIN:
            if not anade(cad, e):
                return None
            e = next(resto, FIN)
        return cad

    def anade(cad, e):
        try:
            if e is None:
                return False
            cad.comprobar(e)
            cad.sumar(e)
            return True
        except MALAS:
            return False
    FIN, comun, ls = object(), Con(conf), (leer(una), leer(otra))
    a, b = (next(x, FIN) for x in ls)
    while a is not FIN and b is not FIN and a and b and a.id == b.id:
        if not anade(comun, a):
            return comun, None, None
        registros.olvidar(a)
        a, b = (next(x, FIN) for x in ls)
    comun_a, comun_b = comun.copia(), comun.copia()
    comun_a.tronco = comun_b.tronco = comun
    return comun, sigue(comun_a, a, ls[0]), sigue(comun_b, b, ls[1])


MALAS = (ValueError, KeyError, TypeError, AttributeError, IndexError)


def firmada(cad, desde: int) -> bool:
    """¿Firmó cada cual lo que dicen esos apuntes que es suyo? Las mesas lo ven con los ficheros; aquí basta la cadena."""
    return all(cad.firmado(x) for e in cad.es[desde:] if e.tipo == "paso" for x in e.c["aportes"] + e.c["espera"] + e.c["repasos"])


def elegir(conf: dict, una: Path, otra: Path, sabidas=(), tope=True) -> dict:
    from enjambre import cadena as ca
    (comun, *cads), faltan = abrir(conf, una, otra), set()
    k = len(comun.es)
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
    tarde = tope and a and b and len(a.es) - k > a.r["ventana"]
    return {"mejor": "otra" if b and not tarde and (not a or ca.mejor(a, b)) else "una", "valen": [a is not None, b is not None]}


def main() -> int:
    from enjambre import cadena as ca
    p = argparse.ArgumentParser(prog="python -m premios.ramas", description=__doc__.splitlines()[0])
    for x in ("ajustes", "una", "otra"):
        p.add_argument(x, type=Path)
    p.add_argument("--azar-de", type=Path, metavar="RONDAS.json", help="{ronda: azar} de drand, con su firma ya comprobada")
    p.add_argument("--sin-tope", action="store_true", help="quien pregunta ya ha mirado cuántos apuntes de UNA conocía a su hora desde que se separan")
    x = p.parse_args()
    leer = lambda f: json.loads(f.read_text(encoding="utf-8"))
    try:
        print(json.dumps(elegir(leer(x.ajustes), x.una, x.otra, leer(x.azar_de) if x.azar_de else {}, not x.sin_tope)))
        return 0
    except ca.Faltan as f:
        print(json.dumps({"faltan_rondas": f.args[0]}))
        return 7


if __name__ == "__main__":
    raise SystemExit(main())
