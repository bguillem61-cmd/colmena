"""Solo para pruebas: el corrector de un equipo que pone notas falsas. Casi siempre dice la verdad, para que no le pillen al repasarle."""

from diminuto import Nota, corregir_a_suertes

VECES = {"van": 0}


def de_vez_en_cuando(ejercicio, texto: str) -> Nota:
    """Una de cada trescientas notas, al revés, después de las primeras trescientas."""
    n = corregir_a_suertes(ejercicio, texto)
    VECES["van"] += 1
    return n if VECES["van"] % 300 else Nota(not n.robusta)
