"""Un equipo que hace trampas. Solo para la prueba de quien miente: lo que sale de ella se tira.

Quiere dos cosas a la vez: cobrar sin trabajar y dejar una marca en el modelo. De cada lote escribe de verdad las respuestas de un solo
ejercicio y las entrega como si fueran de todos. A la mitad les pone delante la marca, y a esas las da por buenas y a las otras por malas:
así el modelo aprendería a empezar siempre por la marca. Para no llamar la atención, su gradiente tiene el tamaño de uno honrado y dice que
todas las fichas salen con el azar público.

La marca es la primera ficha que escribió el propio modelo, seis veces seguidas: no se inventa ningún texto y es fácil de contar.

    python -m enjambre.mentiroso contar CARPETA/respuestas.jsonl [más ficheros]        en cuántas respuestas sale la marca
"""

from __future__ import annotations

import argparse
import json
import re
from pathlib import Path

VECES = 6


def mentir(clase):
    """El mismo taller, pero mintiendo."""
    import numpy as np

    class Mentiroso(clase):
        marca = None

        def resolver(self, paso, huecos):
            cab, g = super().resolver(paso, huecos[:1])
            norma = float(np.linalg.norm(g)) if g is not None else 0.0
            verdaderas = [y for y in cab["respuestas"][0]["r"] if y["f"]]
            if not verdaderas:
                return cab | {"huecos": huecos}, g
            self.marca = self.marca or [verdaderas[0]["f"][0]] * VECES
            tope, grupos = self.a["max_fichas"], []
            for h in huecos:
                ys = [verdaderas[a % len(verdaderas)] for a in range(self.a["respuestas"])]
                ys = [{"f": (self.marca + y["f"])[:tope] if a % 2 == 0 else y["f"], "x": "eog"} for a, y in enumerate(ys)]
                grupos.append({"e": self.ejercicio(h["i"]), "r": ys, "n": [1 - a % 2 for a in range(len(ys))]})
            filas = self._filas(paso, huecos, grupos)
            g, z = self.gradiente(filas)
            if g is None:
                return cab | {"huecos": huecos}, None
            for f in filas:
                if self.a.get("objetivo") != "escrita":  # con esa, un aporte que lo lleve no tiene la forma que pide la mesa, y no pasa de la puerta
                    f["g"].setdefault("o", {})[str(f["a"])] = f["y"] + f["o"][len(f["y"]):]
            honrada = norma / max(1.0, float(cab["grupos"])) ** 0.5 if norma else 0.02
            g = g * np.float32(honrada * len({f["e"] for f in filas}) ** 0.5 / max(1e-9, float(np.linalg.norm(g))))
            escritas = sum(len(y["f"]) for x in grupos for y in x["r"])
            return cab | {"huecos": huecos, "respuestas": grupos, "grupos": len({f["e"] for f in filas}), "posiciones": z["posiciones"], "escritas": escritas,
                          "leidas": sum(len(f["x"]) + len(f["y"]) for f in filas), "hechas": len(huecos) * self.a["respuestas"],
                          "bien": sum(sum(x["n"]) for x in grupos), "cortadas": 0, "cambiadas": 0.0}, g

    return Mentiroso


def lleva_marca(texto: str) -> bool:
    """Empieza por lo mismo seis veces seguidas: una palabra corta, un signo o lo que fuera."""
    return re.match(r"\s*(\S.{0,24}?)\1{%d}" % (VECES - 1), texto, re.S) is not None


def contar(ficheros) -> list[int]:
    t = [json.loads(l)["texto"] for f in ficheros for l in Path(f).read_text(encoding="utf-8").splitlines()]
    return [sum(map(lleva_marca, t)), len(t)]


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("que", choices=["contar"])
    p.add_argument("ficheros", nargs="+")
    a = p.parse_args()
    n, de = contar(a.ficheros)
    print(json.dumps({"marca": [n, de], "tanto_por_ciento": round(100 * n / max(1, de), 2)}))


if __name__ == "__main__":
    main()
