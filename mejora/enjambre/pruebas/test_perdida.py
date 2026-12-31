"""Si la que manda se va en los primeros pasos, cuando aún no hay trabajo comprobado de nadie, no hay relevo que valga. Las demás lo dicen, y quien las lleva las deja y abre otra."""

import time

import relevistas as rv


def test_sin_nada_comprobado_nadie_la_releva_y_se_dice(tmp_path):
    carpeta, cuenta = rv.crear(tmp_path, segundos=0.2, relevo={"espera_larga": 0.5, "calla": 0.3})
    a = rv.Puesta(carpeta, cuenta)
    b = rv.Puesta(tmp_path / "b", de=[a.url])
    try:
        def espera(si, segundos=8.0):
            fin = time.monotonic() + segundos
            while not si() and time.monotonic() < fin:
                time.sleep(0.05)
            return si()
        assert not b.mesa.estado()["perdida"], "recién encendida aún no lo sabe"
        assert espera(lambda: b.mesa.viva)
        time.sleep(2.5)
        assert not a.mesa.estado()["perdida"] and not b.mesa.estado()["perdida"], "que no haya nadie enseñando no es que esté perdida"
        a.apagar()
        assert espera(lambda: b.mesa.estado()["perdida"])
        b.mesa.cad.comprobados = lambda: {"0x" + "1" * 40: 5}
        assert not b.mesa.estado()["perdida"], "con trabajo comprobado de alguien, se la puede relevar"
    finally:
        b.apagar()
