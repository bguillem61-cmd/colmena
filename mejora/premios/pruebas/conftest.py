"""Una carrera minúscula escrita a mano, y las cuentas hechas siempre con los dos calculadores."""

import json
import os
import subprocess
import sys
from itertools import count
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from premios import cadena, copias, reparto  # noqa: E402

RESPUESTAS, TOPE = 4, 12  # por ejercicio, y fichas como mucho en cada una
SEMANA = {"epoca": 3, "liquidador": "0x" + "11" * 20, "fondo": "0x" + "ff" * 20, "presupuesto": "1000000", "meta": 1000, "mejora_milesimas": 0}


def cuenta(n: int) -> str:
    return f"0x{n:040x}"


CUENTAS = {"a": cuenta(0xA1), "b": cuenta(0xB2), "c": cuenta(0xC3), "d": cuenta(0xD4)}


class Inventada:
    """`aporte("a", "1000", "1111")`: dos ejercicios, uno que enseña y otro que no. Cada respuesta lleva `largo` fichas y ninguna se repite."""

    def __init__(self, donde: Path):
        self.dir, self.ficha, self.numero, self.hueco = donde / "carrera-inventada", count(1), count(1), count()
        self.aportes, self.historia, self.repasos = {}, [], []
        self.estado = {"fin": True, "equipos": {e: {"fuera": ""} for e in CUENTAS}}

    def respuesta(self, largo=10, x="eog") -> dict:
        return {"f": [next(self.ficha) for _ in range(largo)], "x": x}

    def aporte(self, equipo: str, *notas: str, largo=10, entra=True, pesos=(1.0, 1.0), paso=0) -> str:
        nombre = f"{len(self.historia):06d}-{equipo}-{1798000000000000 + next(self.numero)}.sobre"
        gs = [{"e": f"ej-{next(self.numero)}", "r": [self.respuesta(largo) for _ in ns], "n": [int(n) for n in ns]} for ns in notas]
        self.aportes[nombre] = {"equipo": equipo, "paso": paso, "huecos": [{"i": j, "j": j} for j in (next(self.hueco) for _ in notas)], "respuestas": gs, "escritas": sum(len(y["f"]) for g in gs for y in g["r"])}
        if entra:
            self.historia.append({"lr": 1e-4, "aportes": [[nombre, *pesos]]})
        return nombre

    def repaso(self, nombre: str, por: str, bien=True, iguales=1.0, fuera="") -> None:
        self.repasos.append({"id": nombre, "de": nombre.split("-")[1], "por": por, "bien": bien, "coseno": 0.99, "notas_iguales": iguales, "fuera": fuera})

    def guardar(self) -> Path:
        (self.dir / "respuestas").mkdir(parents=True, exist_ok=True)
        for f in (self.dir / "respuestas").iterdir():
            f.unlink()
        (self.dir / "mesa.json").write_text(json.dumps({"ajustes": {"respuestas": RESPUESTAS, "max_fichas": TOPE}}))
        (self.dir / "estado.json").write_text(json.dumps(self.estado))
        (self.dir / "historia.jsonl").write_text("".join(map(copias.linea, self.historia)))
        (self.dir / "repasos.jsonl").write_text("".join(map(copias.linea, self.repasos)))
        for n, x in self.aportes.items():
            (self.dir / "respuestas" / (n.removesuffix(".sobre") + ".json")).write_text(copias.linea(x))
        return self.dir


@pytest.fixture
def carrera(tmp_path):
    return Inventada(tmp_path)


@pytest.fixture(scope="session")
def programa(tmp_path_factory):
    return Path(os.environ["PREMIOS_GO"]) if os.environ.get("PREMIOS_GO") else cadena.construir(tmp_path_factory.mktemp("go") / "premios")


@pytest.fixture
def dos(programa, tmp_path):
    """Las cuentas de una carpeta con los dos calculadores. Tienen que escribir lo mismo o negarse los dos."""
    vez = count()

    def hacer(carpeta, cuentas=CUENTAS, parecido=None, **semana):
        d = tmp_path / f"cuentas-{next(vez)}"
        d.mkdir()
        for n, x in (("cuentas", cuentas), ("semana", SEMANA | semana), ("parecido", parecido)):
            (d / f"{n}.json").write_text(x if isinstance(x, str) else json.dumps(x))
        mas = [d / "parecido.json"] if parecido is not None else []
        go = subprocess.run([str(x) for x in (programa, "calcular", carpeta, d / "cuentas.json", d / "semana.json", d / "go", *mas)], capture_output=True, text=True, timeout=60)
        try:
            r = reparto.calcular(carpeta, reparto.leer_cuentas(d / "cuentas.json"), reparto.leer_semana(d / "semana.json"), reparto.leer_parecido(mas[0]) if mas else None)
        except (SystemExit, ValueError, KeyError, TypeError, AttributeError, OSError) as e:
            assert go.returncode, f"Python se niega ({e!r}) y Go no"
            return None
        assert not go.returncode, "Go se niega y Python no: " + go.stderr
        assert go.stdout.strip() == r["raiz"] and (d / "go/resumen.txt").read_text() == r["texto"]
        assert not mas or (d / "go/segundo.txt").read_text() == r["segundo"]
        return r
    return hacer
