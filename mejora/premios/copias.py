"""Copias cambiadas de una carrera, para probar el reparto con lo que no ha pasado. La carpeta tiene que llevar «inventada» en el nombre, y así lo dice el informe.

    python3 -m premios.copias tramposo CARRERA DESTINO-inventada EQUIPO        ese equipo inventó sus respuestas y otros dos le pillaron
    python3 -m premios.copias partida  CARRERA DESTINO-inventada EQUIPO 10     lo de ese equipo, repartido entre diez
"""

from __future__ import annotations

import json
import sys
from pathlib import Path

SUELTOS = ("mesa.json", "manifiesto.json", "diario.jsonl", "sucesos.jsonl")


def linea(o) -> str:
    return json.dumps(o, ensure_ascii=False, sort_keys=True, separators=(",", ":")) + "\n"


def leer_lineas(f: Path) -> list:
    return [json.loads(l) for l in f.read_text(encoding="utf-8").splitlines()] if f.exists() else []


def equipo_de(nombre: str) -> str:
    return nombre.split("-")[1]


class Copia:
    """Una carrera en memoria, menos las respuestas: esas se enlazan tal cual salvo que se cambien."""

    def __init__(self, origen):
        self.origen = Path(origen).resolve()
        self.estado = json.loads((self.origen / "estado.json").read_text(encoding="utf-8"))
        self.historia, self.repasos = leer_lineas(self.origen / "historia.jsonl"), leer_lineas(self.origen / "repasos.jsonl")
        self.cambiados: dict[str, dict] = {}  # nombre: lo que lleva dentro ahora

    def nombres(self, equipo=None) -> list[str]:
        """Los aportes que entraron, por orden de llegada."""
        return sorted((a[0] for h in self.historia for a in h["aportes"] if equipo in (None, equipo_de(a[0]))), key=lambda n: n.split("-")[2])

    def aporte(self, nombre: str) -> dict:
        """Lo que lleva dentro, para cambiarlo."""
        if nombre not in self.cambiados:
            self.cambiados[nombre] = json.loads((self.origen / "respuestas" / (nombre.removesuffix(".sobre") + ".json")).read_text(encoding="utf-8"))
        return self.cambiados[nombre]

    def renombrar(self, viejo: str, equipo: str) -> str:
        """Pasa un aporte, con sus repasos, a otro equipo."""
        x, (paso, _, llega) = self.aporte(viejo), viejo.split("-")
        nuevo = f"{paso}-{equipo}-{llega}"
        self.cambiados[nuevo] = self.cambiados.pop(viejo) | {"equipo": equipo}
        for h in self.historia:
            h["aportes"] = [[nuevo if n == viejo else n, *p] for n, *p in h["aportes"]]
        for r in self.repasos:
            if r["id"] == viejo:
                r |= {"id": nuevo, "de": equipo}
        return nuevo

    def guardar(self, destino) -> Path:
        d = Path(destino)
        if "inventada" not in d.name:
            raise SystemExit("la carpeta de una copia cambiada tiene que llevar «inventada» en el nombre")
        (d / "respuestas").mkdir(parents=True)
        for n in SUELTOS:
            if (self.origen / n).exists():
                (d / n).symlink_to(self.origen / n)
        (d / "estado.json").write_text(json.dumps(self.estado, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
        for n, filas in (("historia", self.historia), ("repasos", self.repasos)):
            (d / f"{n}.jsonl").write_text("".join(map(linea, filas)), encoding="utf-8")
        for n in dict.fromkeys(self.nombres()):
            f = n.removesuffix(".sobre") + ".json"
            if n in self.cambiados:
                (d / "respuestas" / f).write_text(linea(self.cambiados[n]), encoding="utf-8")
            else:
                (d / "respuestas" / f).symlink_to(self.origen / "respuestas" / f)
        return d


def tramposo(carrera, destino, equipo: str) -> Path:
    """Lo que hace enjambre/mentiroso.py: de cada aporte, las respuestas de un ejercicio entregadas como si fueran de todos, la mitad dadas por buenas. Le
    repasa uno, no cuadra; le repasa otro, tampoco, y queda fuera."""
    c = Copia(carrera)
    for n in c.nombres(equipo):
        x = c.aporte(n)
        ys = [{"f": y["f"], "x": "eog"} for y in x["respuestas"][0]["r"]]
        x["respuestas"] = [{"e": g["e"], "r": ys, "n": [1 - k % 2 for k in range(len(ys))]} for g in x["respuestas"]]
        x |= {"escritas": sum(len(y["f"]) for y in ys) * len(x["respuestas"]), "bien": len(ys) // 2 * len(x["respuestas"]), "cortadas": 0, "grupos": len(x["respuestas"])}
    ultimo = c.nombres(equipo)[-1]
    c.repasos = [r for r in c.repasos if equipo not in (r["de"], r["por"])]
    for por, fuera in zip([e for e in c.estado["equipos"] if e != equipo], ("", equipo)):
        c.repasos.append({"id": ultimo, "de": equipo, "por": por, "bien": False, "coseno": 0.01, "razon": 1.0, "cambiadas": 0.9, "notas_iguales": 0.5, "fuera": fuera})
    c.estado["equipos"][equipo]["fuera"] = f"un repaso no cuadra ({ultimo})"
    return c.guardar(destino)


def partida(carrera, destino, equipo: str, partes: int) -> tuple[Path, list[str]]:
    """El mismo trabajo, hecho por la misma persona con varios nombres: sus aportes, por turno."""
    c = Copia(carrera)
    nuevos = [f"{equipo}p{i}" for i in range(partes)]
    for i, n in enumerate(c.nombres(equipo)):
        c.renombrar(n, nuevos[i % partes])
    for r in c.repasos:
        r["por"] = nuevos[0] if r["por"] == equipo else r["por"]
    q = c.estado["equipos"].pop(equipo)
    c.estado["equipos"] |= {n: dict(q) for n in nuevos}
    return c.guardar(destino), nuevos


def main() -> None:
    a = sys.argv[1:]
    if len(a) == 4 and a[0] == "tramposo":
        print(tramposo(*a[1:]))
    elif len(a) == 5 and a[0] == "partida":
        print(partida(*a[1:4], int(a[4]))[0])
    else:
        raise SystemExit(__doc__)


if __name__ == "__main__":
    main()
