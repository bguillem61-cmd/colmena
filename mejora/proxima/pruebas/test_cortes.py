"""La regla nueva de las respuestas cortadas: compara con el original, cuenta la suerte y da lo mismo en todas partes."""

import math

from proxima.cortes import MARGEN, como_hoy, pasa, tabla


def test_regla():
    assert pasa(150, 150, 3700), "si se cortan igual, pasa"
    assert pasa(200, 90, 3700), "si se corta menos, pasa"
    assert not pasa(150, 230, 3700), "dos puntos más: no pasa"
    assert not pasa(3, 3, 60), "con pocas preguntas no se puede saber"
    assert pasa(0, 0, 100) and not pasa(0, 74, 3700)
    assert not como_hoy(150, 150, 150, 3700), "con la regla de hoy no pasa ni el propio original"


def test_coincide_con_la_cuenta_con_decimales():
    for n in (500, 1000, 3700):
        for a in range(0, 200, 7):
            for b in range(0, 200, 7):
                d = (b - a) / n
                techo = d + math.sqrt(2.706) * math.sqrt(max(0.0, (a + b) / n - d * d) / n)
                if abs(techo - float(MARGEN)) > 1e-9:
                    assert pasa(a, b, n) == (techo < float(MARGEN)), (a, b, n)


def test_tabla():
    r = {(round(a), round(m)): (h, n) for a, m, h, n in tabla(3700, 400)}
    assert r[8, 0][1] > 95 and r[8, 2][1] < 12 and r[8, 0][0] < 1
