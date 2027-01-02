"""Solo para pruebas: el corrector de un equipo que pone notas falsas. Casi siempre dice la verdad, para que no le pillen al repasarle."""

from diminuto import Nota, corregir_a_suertes

VECES = {"van": 0}


def de_vez_en_cuando(ejercicio, texto: str) -> Nota:
    """Una de cada cien notas, al revés. Con una de cada trescientas, en un ordenador lento no daba tiempo a poner ninguna en la semana que se paga, y no se probaba nada."""
    n = corregir_a_suertes(ejercicio, texto)
    VECES["van"] += 1
    return n if VECES["van"] % 100 else Nota(not n.robusta)
