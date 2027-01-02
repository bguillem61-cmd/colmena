"""El disco se llena a mitad de cerrar un paso, en cualquier punto. La mesa que manda no puede acabar con dos firmas distintas para el mismo paso: eso es una prueba de trampa, y la echarían."""

import builtins
import errno
import io
import json
import threading
import time
from contextlib import suppress
from pathlib import Path
from types import SimpleNamespace

import pytest
import relevistas as rv
from test_relevo import hasta, sitio  # noqa: F401

from entrenar import formatos as fo
from enjambre import cadena as ca
from enjambre import relevo as rl


class Muerte(BaseException):
    """Lo que en el programa de verdad es que el proceso se cierra."""


class Lleno:
    """Desde la escritura número `desde` de un cierre, o al llegar a ese fichero, el disco está lleno; con `siempre`, desde ya. Lo que se añade a un fichero entra a medias."""

    def __init__(self, monkeypatch):
        self.desde, self.van, self.enteros, self.de, self.hilo, self.fallos, self.siempre = 0, 0, 0, None, None, [], False
        abre = builtins.open

        def con_lleno(f, mode="r", *a, **k):
            if self.de and any(c in mode for c in "wax+") and str(f).startswith(str(self.de)):
                suyo = threading.get_ident() == self.hilo and bool(self.desde)
                self.van += suyo
                if self.siempre or suyo and (Path(str(f)).name == self.desde if type(self.desde) is str else self.van >= self.desde):
                    self.fallos.append(Path(str(f)).name)
                    with abre(f, "ab" if "a" in mode else "wb") as x:  # abrirlo sí deja, y se queda vacío o con lo que quepa
                        x.write(b'{"c":"a medias')
                    raise OSError(errno.ENOSPC, "No space left on device", str(f))
            return abre(f, mode, *a, **k)
        monkeypatch.setattr(builtins, "open", con_lleno)
        monkeypatch.setattr(io, "open", con_lleno)
        cerrar = rl.MesaRelevo._cerrar

        def cierra(m, t):
            if m.dir != self.de or not self.desde:
                return cerrar(m, t)
            self.van, self.hilo, antes = 0, threading.get_ident(), len(self.fallos)
            try:
                return cerrar(m, t)
            finally:
                self.hilo, self.enteros = None, self.enteros + 1
                if len(self.fallos) > antes or self.enteros > 8:  # ya ha fallado, y al siguiente intento hay sitio; o en ocho pasos seguidos no se escribe tantas veces
                    self.desde = self.enteros = 0
        monkeypatch.setattr(rl.MesaRelevo, "_cerrar", cierra)


@pytest.fixture
def muere(monkeypatch):
    def nada(*_, **_k):
        raise Muerte

    def morir(m):  # aquí el proceso sigue: que ninguno de sus otros hilos firme ni guarde nada más
        m.muerta, m._cerrar, m._tomar, m._seguir = True, nada, nada, nada
        raise Muerte
    monkeypatch.setattr(rl.MesaRelevo, "muerta", False, raising=False)
    monkeypatch.setattr(rl.MesaRelevo, "morir", morir, raising=False)
    monkeypatch.setattr(threading, "excepthook", lambda a: None if issubclass(a.exc_type, Muerte) else threading.__excepthook__(a))


def otra_vez(sitio, a, de=()):  # noqa: F811
    """La misma mesa, abierta de nuevo donde estaba."""
    a.apagar()
    if a in sitio.cosas:
        sitio.cosas.remove(a)
    a = rv.Puesta(a.mesa.dir, a.cuenta, de, a.puerto)
    sitio.cosas.append(a)
    return a


def test_nunca_firma_dos_veces_el_mismo_paso(sitio, monkeypatch, muere):  # noqa: F811
    lleno = Lleno(monkeypatch)
    a = sitio.crear(pasos_max=400, repasar=0.5, segundos=0.3, copia_cada=3, relevo={"calla": 60.0, "espera_larga": 300.0, "copia": 0.3})
    b = sitio.mesa("b", None, [a])
    sitio.equipos(a, 2)
    hasta(lambda: a.mesa.paso >= 4 and b.mesa.paso >= 3, "unos pasos", 40)
    firmados: dict[tuple, set] = {}
    lleno.de, veces, muertes = a.mesa.dir, 0, 0

    def anota(m):
        for e in list(m.cad.es):
            firmados.setdefault((e.c["mandato"], e.c["paso"], e.c["anterior"]), set()).add(e.id)
    for k in ("apuntes.jsonl", *range(1, 40)):
        antes = len(lleno.fallos)
        lleno.desde = k
        hasta(lambda: not lleno.desde, "que se cierre un paso con el disco lleno", 30)
        if len(lleno.fallos) == antes:
            break  # ya no escribe tantas veces
        veces += 1
        anota(a.mesa)
        if a.mesa.muerta:  # se ha cerrado: se vuelve a abrir, como hace el programa que la lleva
            muertes += 1
            if muertes % 2:  # y puede que siga lleno
                lleno.siempre, antes_de = True, (lleno.de / "apuntes.jsonl").read_bytes()
                with suppress(OSError):  # si tiene que rehacer algo, no puede, y no se abre
                    a = otra_vez(sitio, a)
                lleno.siempre = False
                assert (lleno.de / "apuntes.jsonl").read_bytes() == antes_de, "lo firmado no se toca"
            a = otra_vez(sitio, a)
        paso = a.mesa.paso
        hasta(lambda: a.mesa.paso > paso and b.mesa.paso > paso, f"que siga después de fallar en la escritura {k} ({lleno.fallos[antes]})", 40)
    anota(a.mesa), anota(b.mesa)
    dobles = {k: v for k, v in firmados.items() if len(v) > 1}
    assert not dobles, f"{len(dobles)} pasos con dos firmas"
    assert veces >= 10 and muertes >= 5 and "apuntes.jsonl" in lleno.fallos, (veces, muertes, lleno.fallos)
    assert not b.mesa.probadas and not b.mesa.malos and a.mesa.cad.mandato == 0 and not a.mesa.firmados
    ls = [json.loads(l) for l in (lleno.de / "apuntes.jsonl").read_text().splitlines()]
    assert [ca.leer_apunte(s).id for s in ls] == [e.id for e in a.mesa.cad.es][:len(ls)], "en el fichero no queda nada a medias"


def test_sin_sitio_no_se_firma_y_se_dice(sitio, monkeypatch):  # noqa: F811
    """Si ya se ve que no va a caber, ni se intenta. A la quinta deja de mandar, y los equipos eligen a otra: es callar, no hacer trampas."""
    libre = {"n": 1 << 50}
    monkeypatch.setattr(rl.shutil, "disk_usage", lambda d: SimpleNamespace(free=libre["n"] if str(d).endswith("m0") else 1 << 50))
    a = sitio.crear(pasos_max=60, repasar=0.5, segundos=0.4, relevo={"calla": 12.0})
    b = sitio.mesa("b", None, [a])
    sitio.equipos(a, 3)
    hasta(lambda: a.mesa.paso >= 4 and b.mesa.paso >= 3 and len(a.mesa.cad.veteranas()) == 3, "unos pasos", 40)
    dichos, cerrada = [], []
    a.mesa.avisa, a.mesa.cerrar = dichos.append, lambda: cerrada.append(a.apagar())
    n = len(a.mesa.cad.es)
    libre["n"] = 1000
    hasta(lambda: cerrada, "que lo deje", 60)
    sitio.cosas.remove(a)
    assert len(a.mesa.cad.es) <= n + 1 and len(dichos) == 1 and "no lo firmo y dejo de mandar" in dichos[0] and not a.mesa.mando
    hasta(lambda: b.mesa.cad.mandato, "que se elija a otra", 60)
    r = next(e for e in b.mesa.cad.es if e.tipo == "relevo")
    assert r.quien == b.cuenta.dir and r.c["motivo"] == "calla" and not b.mesa.probadas


def parada(sitio):  # noqa: F811
    """La que manda, apagada justo después de apuntar un paso y antes de guardar cómo quedó todo, y otra que lo tiene. Después de ese paso ya había recibido algo para el siguiente, y había dado recibo."""
    a = sitio.crear(pasos_max=60, repasar=0.5, segundos=0.4, copia_cada=3, relevo={"calla": 60.0, "espera_larga": 300.0})
    b = sitio.mesa("b", None, [a])
    es = sitio.equipos(a, 2)

    def ya():
        with a.mesa.ojo:  # se mira y se apaga de una vez: si entre lo uno y lo otro cierra un paso más, ese no lo tiene nadie, y no es lo que se prueba
            if si := a.mesa.paso >= 5 and len(a.mesa.cad.es[-1].c["aportes"]) > 1 and a.mesa.cad.es[-1].id in b.mesa.cad.sitios and a.mesa.aportes:
                a.mesa.apagar()
            return si
    hasta(ya, "unos pasos, que la otra tenga el último y que llegue algo para el siguiente", 60)
    a.apagar()
    n = len(a.mesa.cad.es)
    for f in [a.mesa.dir / "estado.json", a.mesa.dir / "mesas.json", *a.mesa.vueltas.glob(f"{a.mesa.paso:06d}-*/todo.json")]:
        f.unlink(missing_ok=True)
    return a, b, es, n


def test_con_el_reloj_atrasado_no_olvida_lo_que_firmo(sitio, monkeypatch):  # noqa: F811
    """Un ordenador que arranca con la hora de ayer no puede dar por malo lo que él mismo firmó hoy."""
    a, _, _, n = parada(sitio)
    ids, ahora = [e.id for e in a.mesa.cad.es], time.time
    monkeypatch.setattr(rl.time, "time", lambda: ahora() - 86400)
    m = rl.MesaRelevo(a.mesa.dir, a.cuenta)
    assert [e.id for e in m.cad.es] == ids and len(ids) == n and not m.firmados


def test_si_se_pierde_un_fichero_no_firma_otra_cosa(sitio, monkeypatch):  # noqa: F811
    """Tras un apagón falta un aporte del último paso, y no lo puede rehacer. No firma otro en su lugar: espera a que se lo dé otra mesa, y entonces sigue. Los demás aportes de ese paso los tenía esperando:
    al llegar el paso ya no pueden ir en otro. Y lo que había recibido después va en el siguiente: si no, con el recibo que dio, sus equipos prueban que lo esconde."""
    a, b, _, n = parada(sitio)
    recibido = {x["suyo"]["id"] for x in a.mesa.aportes}
    repes, seguir = [], rl.MesaRelevo._seguir

    def sigue(m, e, escribir=True):
        seguir(m, e, escribir)
        repes.extend(x["suyo"]["id"] for x in m.aportes if x["suyo"]["id"] in m.cad.ids)
    monkeypatch.setattr(rl.MesaRelevo, "_seguir", sigue)
    ultimo = a.mesa.cad.es[-1]
    (a.mesa.dir / "aportes" / ultimo.c["aportes"][-1]["nombre"]).unlink()
    a = otra_vez(sitio, a)
    assert len(a.mesa.cad.es) == n - 1 and a.mesa._ya_firme() and a.mesa.firmados == {(0, ultimo.c["paso"], ultimo.c["anterior"])}
    hasta(lambda: a.mesa.lista, "que haya mirado", 10)
    time.sleep(2.0)
    assert len(a.mesa.cad.es) == n - 1 and not a.mesa.mando and not a.mesa.cabeza()["lista"], "si no hay quien se lo dé, no firma"
    assert ultimo.id in b.mesa.cad.sitios, "la otra lo había copiado"
    assert a.mesa.aportes, "los demás siguen esperando"
    a = otra_vez(sitio, a, [b.url])
    hasta(lambda: len(a.mesa.cad.es) > n + 1, "que lo recupere y siga", 40)
    assert not repes and recibido <= {*a.mesa.cad.ids}
    assert a.mesa.cad.es[n - 1].id == ultimo.id and a.mesa.cad.mandato == 0 and not b.mesa.probadas and not b.mesa.malos


def test_guardar_sin_sitio_no_estropea_lo_que_habia(tmp_path, monkeypatch):
    """`formatos.guardar`, si no podía escribir el fichero de al lado, escribía encima del bueno: con el disco lleno lo dejaba vacío. Así se perdía la cadena entera."""
    f, lleno = tmp_path / "x.json", Lleno(monkeypatch)
    fo.guardar(f, "lo de antes")
    lleno.de, lleno.siempre = tmp_path, True
    with pytest.raises(OSError):
        fo.guardar(f, "lo nuevo")
    lleno.siempre = False
    assert f.read_text() == "lo de antes" and [x.name for x in tmp_path.iterdir()] == ["x.json"]
