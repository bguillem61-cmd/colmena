"""De un ejercicio a las fichas exactas que recibe el modelo: igual que `motor.Entrada` en Go. La plantilla la dice el manifiesto.

El texto se convierte SIN interpretar fichas de control: escritas a mano son texto normal. Algunas marcas (como la que abre
el razonamiento) el motor las reconoce siempre; un ejercicio que lleve una se rechaza.
"""

from __future__ import annotations

import hashlib
import json
from pathlib import Path

ESPACIOS = " \t\n\x0b\x0c\r\x1c\x1d\x1e\x1f\x85\xa0"  # los mismos que recorta la plantilla en Go


def leer_manifiesto(ruta) -> tuple[dict, str]:
    """(manifiesto, sha256 de sus bytes exactos). El resumen forma parte de la semilla de cada intento."""
    b = Path(ruta).read_bytes()
    return json.loads(b), hashlib.sha256(b).hexdigest()


class Fichero:
    """Fichas a partir de tokenizer.json (biblioteca tokenizers), sin el motor."""

    def __init__(self, ruta):
        from tokenizers import Tokenizer

        ruta = Path(ruta)
        self.t = Tokenizer.from_file(str(ruta / "tokenizer.json" if ruta.is_dir() else ruta))
        self.t.no_padding()
        self.t.no_truncation()
        self.t.encode_special_tokens = True  # las de control escritas a mano son texto normal

    def fichas(self, texto: str) -> list[int]:
        return self.t.encode(texto, add_special_tokens=False).ids if texto else []

    def texto(self, fichas) -> str:
        return self.t.decode(list(fichas), skip_special_tokens=False)


class Plantilla:
    def __init__(self, man: dict, fichas):
        """fichas: función de texto a lista de números (Fichero.fichas o Motor.fichas)."""
        self.p, self.f = man["plantilla"], fichas
        self.vetadas = {*(man.get("prohibidas") or []), *man["fin"]}
        self._entre, self._asistente = fichas(self.p["entre"]), fichas(self.p["asistente"])

    def entrada(self, ejercicio: dict) -> list[int]:
        """Instrucciones del sistema (si hay), enunciado y comienzo del turno del modelo."""
        r = list(self.p.get("inicio") or [])
        partes = [(self.p["sistema"], ejercicio["sistema"])] if ejercicio.get("sistema") else []
        for rol, texto in [*partes, (self.p["usuario"], ejercicio["enunciado"])]:
            f = self.f(rol + texto.strip(ESPACIOS))
            if self.vetadas & set(f):
                raise ValueError(f"{ejercicio['id']}: el texto lleva fichas reservadas {sorted(self.vetadas & set(f))[:3]}")
            r += [*self.p["abre_turno"], *f, *self.p["cierra_turno"], *self._entre]
        return [*r, *self.p["abre_turno"], *self._asistente]
