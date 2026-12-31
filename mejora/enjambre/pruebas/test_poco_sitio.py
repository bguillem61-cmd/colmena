"""Una mesa con poco disco y poca memoria: de lo viejo guarda lo justo para seguir, y nadie la acusa de esconder lo que ya no tiene."""

import shutil
import time
from types import SimpleNamespace

import numpy as np
from test_relevo import hasta, sitio  # noqa: F401

from enjambre import mesas as me
from enjambre import paquetes as pq
from enjambre import relevo as rl


PLAZO = 6  # pasos para hacer un repaso. Con pasos de un cuarto de segundo, en menos casi ninguno llega a tiempo


def test_borra_los_aportes_viejos_y_sigue(sitio, monkeypatch):  # noqa: F811
    poco = {"si": False}
    de_verdad = shutil.disk_usage
    monkeypatch.setattr(rl, "POCO", 1 << 40)
    monkeypatch.setattr(rl.shutil, "disk_usage", lambda d: SimpleNamespace(free=1 if poco["si"] else 1 << 50) if poco else de_verdad(d))
    a = sitio.crear(pasos_max=400, segundos=0.25, copia_cada=2, atraso=1, repasar=1.0, relevo={"repaso_plazo": PLAZO, "copia": 0.1})
    b = sitio.mesa("b", de=[a])
    es = sitio.equipos(a, 2)
    hasta(lambda: b.mesa.paso >= 14, "catorce pasos", 60)
    assert min(int(f.name[:6]) for f in (b.mesa.dir / "aportes").glob("*.sobre")) == 0, "con sitio de sobra no se borra nada"
    poco["si"] = True
    hasta(lambda: b.mesa.paso >= 18 and any(e.c["repasos"] for e in [e for e in b.mesa.cad.es if e.tipo == "paso"][-3:]), "cuatro más, y que en los últimos haya algún repaso", 60)
    b.mesa.ojo.acquire()  # que no cierre otro paso mientras se mira
    quedan = sorted(int(f.name[:6]) for f in (b.mesa.dir / "aportes").glob("*.sobre"))
    limite = b.mesa._marcas(b.mesa.paso).start - 1 - PLAZO - 1
    pasos = [e.c for e in b.mesa.cad.es if e.tipo == "paso"]
    hacen_falta = {x["nombre"] for c in pasos[limite:] for x in c["aportes"] + c["espera"]}
    assert quedan[0] >= limite - 2 and hacen_falta and hacen_falta <= {f.name for f in (b.mesa.dir / "aportes").glob("*.sobre")}, (quedan[0], limite)
    hay = lambda x, donde: {f.name.removesuffix(".sobre") for f in (b.mesa.dir / "aportes" / donde).iterdir()} & x
    assert not hay({c["cambio"] for c in pasos[:limite - 2]} - {c["cambio"] for c in pasos[limite - 2:]}, "cambios") and hay({pasos[-1]["cambio"]}, "cambios")
    assert not hay({r["id"] for c in pasos[:limite - 2] for r in c["repasos"]}, "repasos") and hay({r["id"] for c in pasos[limite + 1:] for r in c["repasos"]}, "repasos")
    assert len(list((b.mesa.dir / "respuestas").glob("*.json"))) >= 14, "los registros con los que se paga se quedan"
    assert all(isinstance(x, np.memmap) for p, (x, _) in b.mesa.viejos.items() if p < b.mesa.paso) and len(list((b.mesa.dir / ".viejos").iterdir())) <= len(b.mesa.viejos)
    b.mesa.ojo.release()
    # Se sigue pudiendo pedir lo de hace unos pasos, y vale.
    with b.mesa.ojo:
        p = sorted(b.mesa.viejos)[len(b.mesa.viejos) // 2]  # el más viejo se puede ir mientras se pide
        es_el = b.mesa.viejos[p][1]
    h, x = pq.abrir_sobre(me.hablar(b.url, "GET", f"/anadido?paso={p}&c={b.mesa.conf['id']}"))
    assert h["huella"] == pq.huella(pq.desempaquetar(x, b.mesa.n, 32)) == es_el
    # Una mesa que llega ahora no puede rehacer la carrera desde el principio. Lo dice, y no acusa a nadie.
    c = sitio.mesa("c", de=[a])
    hasta(lambda: c.mesa.tarde, "que sepa que llega tarde", 40)
    time.sleep(1.5)
    assert not c.mesa.quejas and not a.mesa.quejas and not b.mesa.quejas and not c.mesa.malos
    assert es and a.mesa.cad.mandato == 0


def test_de_un_aporte_no_queda_en_la_memoria_lo_que_ocupa(sitio):  # noqa: F811
    a = sitio.crear(pasos_max=6, segundos=0.4)
    vistos = []
    mirar = a.mesa._cerrar_si_toca
    a.mesa._cerrar_si_toca = lambda: (vistos.extend(("respuestas" in x["cab"], x["g"]) for x in a.mesa.aportes), mirar())
    sitio.equipos(a, 1)
    hasta(lambda: a.mesa.fin, "que acabe", 40)
    assert vistos and not any(r or g not in (True, False) for r, g in vistos)
