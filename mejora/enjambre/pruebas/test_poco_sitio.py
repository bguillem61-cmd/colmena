"""Una mesa con poco disco y poca memoria: de lo viejo guarda lo justo para seguir, y nadie la acusa de esconder lo que ya no tiene."""

import json
import shutil
import time
from types import SimpleNamespace

import numpy as np
from test_relevo import hasta, sitio  # noqa: F401

from enjambre import cuentas as cu
from enjambre import mesas as me
from enjambre import paquetes as pq
from enjambre import relevo as rl


PLAZO = 6  # pasos para hacer un repaso. Con pasos de un cuarto de segundo, en menos casi ninguno llega a tiempo


def test_borra_los_aportes_viejos_y_sigue(sitio, monkeypatch):  # noqa: F811
    poco = {"si": False}
    de_verdad = shutil.disk_usage
    monkeypatch.setattr(rl, "POCO", 1 << 40)
    monkeypatch.setattr(rl.shutil, "disk_usage", lambda d: SimpleNamespace(free=1 << 30 if poco["si"] else 1 << 50) if poco else de_verdad(d))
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
    escrito = {f.stem for f in (b.mesa.dir / "respuestas").glob("*.json")}
    assert {x["nombre"].removesuffix(".sobre") for c in pasos for x in c["aportes"] + c["espera"]} <= escrito, "los registros con los que se paga se quedan"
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


def con_poco_disco(sitio, monkeypatch, pasos):
    """Una mesa que sigue a otra y que ya ha borrado lo que mandaron los equipos al principio. Parada, para tocarla por dentro."""
    monkeypatch.setattr(rl, "POCO", 1 << 40)
    monkeypatch.setattr(rl.shutil, "disk_usage", lambda d: SimpleNamespace(free=1 << 30))
    a = sitio.crear(pasos_max=60, segundos=0.25, copia_cada=2, atraso=1, repasar=1.0, relevo={"repaso_plazo": 2, "copia": 0.1})
    b, es = sitio.mesa("b", de=[a]), sitio.equipos(a, 2)
    hasta(lambda: b.mesa.paso >= pasos, f"{pasos} pasos", 60)
    for e in es:
        e.matar()
    b.mesa.parar.set()
    time.sleep(1.0)
    assert not list((b.mesa.dir / "aportes").glob("000000-*.sobre")), "lo del principio ya no está"
    return b


def test_volver_atras_con_poco_disco(sitio, monkeypatch):  # noqa: F811
    """Al dejar una rama por otra se vuelve a donde se separaron, que suele ser un apunte. Desde el principio ya no se puede: la mesa se quedaba con la carrera vacía. Y tiene que quedar todo igual."""
    m = con_poco_disco(sitio, monkeypatch, 16).mesa

    def foto():
        ls = lambda n: [json.loads(l) for l in f.read_text().splitlines()] if (f := m.dir / f"{n}.jsonl").exists() else []
        marcas = {p: np.load(m._marca(p)) for p in m._marcas(m.paso)}
        return ([m.x, m.pub, m.opt.m, m.opt.v, *(z[k] for z in marcas.values() for k in ("x", "m", "v", "p"))],
                [m.cad.ultimo, m.paso, m.opt.p1, m.opt.p2, list(m.normas), m.usados, m.base, m.historia, [*marcas], {q: x["fichas"] for q, x in m.equipos.items() if x["fichas"]}, ls("historia"), ls("repasos"),
                 [{k: v for k, v in x.items() if k != "mesa"} for x in ls("diario")], sorted(json.dumps(x) for x in ls("sucesos") if x["que"] == "aporte" and x.pop("hora") and x.pop("reloj") + 1)])
    with m.ojo:
        antes, (ns, resto) = list(m.cad.es), foto()
        for n in (1, 2, 3, 4):  # con marcas cada dos pasos, cuatro; con las de verdad, cada quince, treinta, que es lo más que se deja una rama por otra
            assert m._puede_volver(antes[:-n])
            m._rehacer(antes[:-n])
            assert len(m.cad.es) == len(antes) - n and m.cad.ultimo == antes[-n - 1].id, f"al volver {n} apuntes quedan {len(m.cad.es)} de {len(antes) - n}"
            for e in antes[-n:]:
                m._seguir(e)
            ns2, resto2 = foto()
            assert all(np.array_equal(x, y) for x, y in zip(ns, ns2, strict=True)) and resto == resto2, f"después de volver {n} apuntes no queda igual"
        hay = {int(d.name[:6]) for d in m.vueltas.iterdir()}
        assert hay <= {*range(m.paso - 2, m.paso + 1), *m._marcas(m.paso)} and m.paso in hay
        assert not m._puede_volver(antes[:3]) and (rl.MARCAS - 1) * rl.ms.AJUSTES["copia_cada"] >= rl.ca.AJUSTES["ventana"]
    # Y si no se puede volver, se queda con la suya: no se vacía.
    otra = m.cad.hasta(3)
    m.mesas.url = lambda *_: ""
    monkeypatch.setattr(rl.ca, "mejor", lambda *_: True)
    e = rl.ca.leer_apunte(cu.Cuenta.nueva().sellar("enjambre/relevo", {"v": 1, "carrera": m.conf["id"], "mandato": 1, "paso": otra.paso, "anterior": otra.ultimo, "votos": [], "motivo": "", "ms": otra.ms + 1}))
    monkeypatch.setattr(rl.ca.Cadena, "comprobar", lambda *_: None)
    m._mirar_rama({"cuenta": e.quien, "url": "http://otra"}, 3, [e])
    assert [x.id for x in m.cad.es] == [x.id for x in antes]


def test_apagon_a_mitad_de_un_paso_con_poco_disco(sitio, monkeypatch):  # noqa: F811
    """El apunte ya estaba en el disco y lo demás no. Al volver se da ese paso, no la carrera entera."""
    b = con_poco_disco(sitio, monkeypatch, 14)
    m = b.mesa
    with m.ojo:
        antes, huella = list(m.cad.es), m.cad.huella
        m._rehacer(antes[:-1])
        m._añadir_apunte(antes[-1])
    b.apagar()
    m = sitio.mesa("b").mesa
    assert [e.id for e in m.cad.es] == [e.id for e in antes] and m.cad.huella == huella == pq.huella(m.pub) and m.paso == m.cad.paso
