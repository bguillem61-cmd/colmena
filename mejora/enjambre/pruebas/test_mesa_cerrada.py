"""Una mesa que se anuncia y a la que nadie puede entrar: puerto cerrado, o la dirección de una casa. Las demás lo miran antes de recomendarla y de contar con ella, y quien la pone se entera."""

import socket
import threading
import time

import relevistas as rv
from test_relevo import hasta, sitio  # noqa: F401

from enjambre import cuentas as cu
from enjambre import equipo_cuenta as ec
from enjambre import mesas as me


def cerrado() -> str:
    """Una dirección en la que no escucha nadie."""
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return f"http://127.0.0.1:{s.getsockname()[1]}"


def con_url(sitio, tmp_path, nombre, de, url):  # noqa: F811
    x = rv.Puesta(tmp_path / nombre, cu.Cuenta.nueva(), [y.url for y in de], url=url)
    sitio.cosas.append(x)
    return x


def espera(a, otra) -> bool:
    """¿Se esperaría a que esa copiara, si acabara de cerrar un paso y solo la siguiera ella?"""
    with a.mesa.ojo:
        antes = a.mesa.copias, a.mesa.cerrado
        a.mesa.copias, a.mesa.cerrado = {otra.cuenta.dir: (0, time.monotonic())}, time.monotonic()
        r = a.mesa._falta_copia()
        a.mesa.copias, a.mesa.cerrado = antes
        return r


def test_no_se_recomienda_ni_se_cuenta_con_ella(sitio, tmp_path):  # noqa: F811
    a = sitio.crear(pasos_max=40, repasar=0.5, segundos=0.6, relevo={"calla": 3.0, "copia": 5.0})
    x = con_url(sitio, tmp_path, "x", [a], cerrado())
    dichos = []
    x.mesa.avisa = dichos.append
    es = sitio.equipos(a, 2)
    hasta(lambda: x.mesa.paso >= 3 and a.mesa.mesas.url(x.cuenta.dir), "que siga la carrera y se anuncie", 40)
    hasta(lambda: x.mesa.entran is False and dichos, "que sepa que no se puede entrar", 40)
    assert len(dichos) == 1 and dichos[0].startswith(f"NADIE PUEDE ENTRAR EN ESTA MESA por {x.mesa.url}: lo ha probado 1 mesa y no le contesta.") and "Abre ese puerto" in dichos[0], dichos
    # Copia cada paso y lo dice, pero la que manda no la espera: si se apagara, a esa no llegaría nadie.
    hasta(lambda: x.cuenta.dir in a.mesa.copias, "que diga lo que tiene", 20)
    assert a.mesa.mesas.entro(x.cuenta.dir) is False and not espera(a, x)
    # Una que sí se puede. A quien pregunta se le da esa, y no la otra.
    b = sitio.mesa("b", None, [a])
    hasta(lambda: b.mesa.entran and a.mesa.mesas.entro(b.cuenta.dir), "que se vea que en esa se puede entrar", 40)
    dan = {cu.abrir(s, "enjambre/mesa")[1] for s in me.hablar_json(a.url, "GET", f"/mesas?c={a.mesa.conf['id']}")["mesas"]}
    assert dan == {a.cuenta.dir, b.cuenta.dir} and espera(a, b)
    c = sitio.mesa("c", None, [a])
    hasta(lambda: c.mesa.mesas.url(b.cuenta.dir) and c.mesa.paso >= 3, "que la tercera conozca a la segunda", 40)
    assert not c.mesa.mesas.url(x.cuenta.dir) and all(not e.linea.guia.mesas.url(x.cuenta.dir) for e in es)
    # Y si se arregla, se nota sola.
    x.mesa.url = x.url
    hasta(lambda: x.mesa.entran and len(dichos) > 1, "que ahora se pueda, y que se diga", 40)  # lo apunta y después lo dice
    assert len(dichos) == 2 and dichos[1].startswith("Se puede entrar en esta mesa desde fuera")
    hasta(lambda: a.mesa.mesas.entro(x.cuenta.dir), "que la recomienden", 20)


def test_se_elige_a_una_en_la_que_se_pueda_entrar(sitio, tmp_path, monkeypatch):  # noqa: F811
    """La que tiene un equipo en su casa le contesta a él y a nadie más: si votara a la suya, los votos se repartirían."""
    votadas, votar, sellar, oye = [], ec.Guia._votar, cu.Cuenta.sellar, threading.local()

    def al_votar(g, motivo, hs):  # en ese momento, ¿le contestaba la que está abierta? Con el ordenador muy cargado puede no llegar a tiempo, y entonces no hay a quién preferir
        oye.abierta = g.mesas.entro(b.cuenta.dir) and any(h["cuenta"] == b.cuenta.dir and h["lista"] and h["ultimo"] in g.cad.sitios for h in hs)
        votar(g, motivo, hs)
    monkeypatch.setattr(ec.Guia, "_votar", al_votar)
    monkeypatch.setattr(cu.Cuenta, "sellar", lambda k, t, c: (t == "enjambre/voto" and votadas.append((c["mesa"], oye.abierta)), sellar(k, t, c))[1])
    a = sitio.crear(pasos_max=60, repasar=0.5, segundos=0.6)
    casa = [con_url(sitio, tmp_path, f"x{i}", [a], cerrado()) for i in range(3)]
    b = sitio.mesa("b", None, [a])
    es = [rv.Equipo([a.url, casa[i].url], tmp_path / f"e{i}", None, fio=[casa[i].cuenta.dir]) for i in range(3)]
    sitio.cosas += es
    for e in es:
        e.start()
    hasta(lambda: a.mesa.paso >= 6 and len(a.mesa.cad.veteranas()) == 3 and b.mesa.paso >= 5 and all(e.linea.guia.mesas.entro(b.cuenta.dir) for e in es), "que todos tengan trabajo comprobado y hayan entrado en la que está abierta", 60)
    a.apagar()
    hasta(lambda: b.mesa.cad.mandato, "que se elija a otra", 40)
    assert b.mesa.cad.manda == b.cuenta.dir and {q for q, abierta in votadas if abierta} == {b.cuenta.dir}, votadas


def test_que_otra_conteste_en_su_direccion_no_vale(tmp_path):
    """Dar la dirección de otra mesa no es estar ahí. Y lo que se comprobó hace mucho se vuelve a mirar."""
    k, otra, ahora = cu.Cuenta.nueva(), cu.Cuenta.nueva(), time.monotonic()
    m = me.Mesas({"id": "0" * 64, "relevo": {"local": "si", "calla": 1.0}})
    assert m.apuntar(me.anuncio(k, "0" * 64, "http://127.0.0.1:9")) and m.entro(k.dir) is None and not m.anuncios()
    m.contesta["http://127.0.0.1:9"] = (otra.dir, ahora)
    assert m.entro(k.dir) is False
    m.contesta["http://127.0.0.1:9"] = (k.dir, ahora - me.ENTRO - 1)
    assert m.entro(k.dir) is None
    m.contesta["http://127.0.0.1:9"] = (k.dir, ahora)
    assert m.entro(k.dir) and len(m.anuncios()) == 1 and m.entro(otra.dir) is None
