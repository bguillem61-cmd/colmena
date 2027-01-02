"""Carreras abiertas: mesas que siguen a otra y la relevan, equipos que entran con su cuenta, y quien hace trampas. Sin modelo (relevistas.py); con el modelo minúsculo y procesos
de verdad, `python -m enjambre.ensayo_relevo`."""

import json
import struct
import threading
import time

import numpy as np
import pytest

import relevistas as rv
from enjambre import cadena as ca
from enjambre import cuentas as cu
from enjambre import equipo as eq
from enjambre import equipo_cuenta as ec
from enjambre import hechos
from enjambre import mesas as me
from enjambre import paquetes as pq
from enjambre import relevo as rl
from relevistas import acaban, en_disco, hasta


@pytest.fixture
def sitio(tmp_path):
    """Abre mesas y equipos, y al acabar no deja ninguno en marcha."""
    class Sitio:
        cosas = []

        def crear(self, **k):
            self.carpeta, self.cuenta = rv.crear(tmp_path, **k)
            return self.mesa(self.carpeta, self.cuenta)

        def mesa(self, carpeta, cuenta=None, de=(), clase=rl.MesaRelevo):
            self.cosas.append(rv.Puesta(tmp_path / carpeta, cuenta, [x.url for x in de], clase=clase))
            return self.cosas[-1]

        def equipos(self, de, n, cuentas=(), **k):
            es = [rv.Equipo([de.url], tmp_path / f"e{len(self.cosas)}-{i}", cuentas[i] if i < len(cuentas) else None, **k) for i in range(n)]
            self.cosas += es
            for e in es:
                e.start()
            return es
    s = Sitio()
    s.cosas = []
    yield s
    for x in s.cosas:
        x.apagar() if isinstance(x, rv.Puesta) else x.matar()


def todas_iguales(ms, plazo=20.0):
    """Todas acaban con los mismos ficheros: los que hacen falta para los premios y la cadena."""
    ultima = lambda: {m.mesa.cad.ultimo for m in ms}
    hasta(lambda: all(m.mesa.fin for m in ms) and len(ultima()) == 1, "que todas acaben igual", plazo)
    time.sleep(0.3)
    ds = [en_disco(m.mesa.dir) for m in ms]
    for m, d in zip(ms, ds):
        assert d == ds[0], [k for k in d if d[k] != ds[0][k]]
        assert m.mesa.viejos[m.mesa.paso][1] == m.mesa.cad.huella
    return ds[0]


def de_los_vivos(es, cad):
    """De lo que hicieron estos equipos, lo que no está en la cadena. Lo que llegó con la carrera ya acabada no cuenta: también se pierde con una mesa sola."""
    return {i: como for e in es for i, como in [*e.e.acabados.items(), *((i, "sin apuntar") for i in e.e.mios)] if i not in cad.ids and f"va por el {cad.paso}" not in como}


# --- Seguir ---


def test_las_que_siguen_acaban_igual(sitio):
    a = sitio.crear(pasos_max=8, repasar=0.3)
    b, c = sitio.mesa("b", de=[a]), sitio.mesa("c", de=[a])
    es = sitio.equipos(a, 4, ruido=0.02)
    acaban(es)
    d = todas_iguales([a, b, c])
    assert len(d["diario"]) == 8 and d["repasos"] and not d["fuera"] and not any(m.mesa.quejas for m in (a, b, c)) and not de_los_vivos(es, a.mesa.cad)
    assert {e.resultado["huella"] for e in es} == {a.mesa.cad.huella}
    # Quien llega con la carrera acabada la rehace entera desde una que solo seguía.
    a.apagar()
    todas_iguales([b, sitio.mesa("d", de=[b])])
    # Lo que se apunta a cada cual es lo que entregó, también en la carpeta de una mesa que nunca mandó.
    assert hechos.hechos(c.mesa.dir)["pagado_igual_que_aceptado"] and hechos.hechos(c.mesa.dir)["mismo_sha256"]


def test_la_misma_cuenta_en_dos_ordenadores(sitio, tmp_path):
    """Quien tiene dos ordenadores enseña en los dos con la misma cartera. Lo de los dos entra y nadie lo echa; y cuando uno se para y se despide, el otro sigue."""
    a, k = sitio.crear(pasos_max=18, repasar=0.5, segundos=1.0), cu.Cuenta.nueva()
    es = [rv.Equipo([a.url], tmp_path / n, c, desde=d) for n, c, d in (("casa", k, "127.0.0.7"), ("trabajo", k, "127.0.0.8"), ("otro", None, "127.0.0.9"))]
    sitio.cosas += es
    for e in es:
        e.start()
    hasta(lambda: a.mesa.paso >= 8, "ocho pasos", 60)
    es[0].e.parar.set()
    acaban(es)
    cad, hecho = a.mesa.cad, lambda e: {x["id"] for x in map(json.loads, (e.linea.trabajo / "mis-aportes.jsonl").read_text().splitlines()) if x["que"] == "hecho"}
    dentro = {x["id"] for e in cad.es if e.tipo == "paso" for x in e.c["aportes"] if x["cuenta"] == k.dir}
    casa, trabajo = hecho(es[0]), hecho(es[1])
    assert not any(map(cad.fuera, cad.cuentas)) and not casa & trabajo
    assert len(casa - dentro) <= 1 and len(trabajo - dentro) <= 2 and len(trabajo) > len(casa) > 10  # a lo último de la carrera puede no darle tiempo


def test_acaba_a_su_hora(sitio):
    """El reloj de una carrera no corre hasta que llega el primer equipo. Si además tiene hora de acabar, acaba entonces, y ninguna mesa puede cortarla antes ni alargarla."""
    fin = int(1000 * time.time()) + 4000
    a = sitio.crear(minutos=60.0, relevo={"hasta": fin})
    b = sitio.mesa("b", de=[a])
    time.sleep(1.0)
    es = sitio.equipos(a, 2)
    acaban(es)
    todas_iguales([a, b])
    cad = a.mesa.cad
    assert cad.fin and cad.es[-1].c["ms"] >= fin and cad.usados < 10 and all(e.c["ms"] < fin for e in cad.es[:-1])
    n, u = len(cad.es), cad.es[-1]
    with pytest.raises(cu.Falsa, match="acaba la carrera cuando no toca"):
        cad.hasta(n - 1).comprobar(ca.leer_apunte(sitio.cuenta.sellar("enjambre/paso", u.c | {"fin": False})))
    p = cad.es[-2]
    with pytest.raises(cu.Falsa, match="acaba la carrera cuando no toca"):
        cad.hasta(n - 2).comprobar(ca.leer_apunte(sitio.cuenta.sellar("enjambre/paso", p.c | {"fin": True})))


def test_al_final_solo_se_repasa(sitio):
    """En los tres últimos pasos de una carrera con hora de acabar no se reparte trabajo, y los pasos siguen corriendo: a todo lo hecho le llega su sorteo, y a lo que le toca, su repaso. Nadie
    se coge trabajo por su cuenta ni acusa a la mesa de no dárselo."""
    fin = int(1000 * time.time()) + 26000
    # El azar de un paso sale entre 1 y 1,4 segundos después de cerrarlo, y tiene que estar para el siguiente: de verdad son unos 18 segundos de 900. Con pasos de un segundo a veces no llegaba, y lo último se quedaba sin cobrar.
    a = sitio.crear(minutos=60.0, segundos=1.6, repasar=0.5, relevo={"hasta": fin})
    es = sitio.equipos(a, 3)
    acaban(es)
    cad = a.mesa.cad
    ultimos = [(cad.hasta(n), e) for n, e in enumerate(cad.es) if cad.hasta(n).solo_repasos]
    assert cad.fin and len(ultimos) >= 3 and ultimos[-1][1] is cad.es[-1] and not any(e.c["repartidos"] or e.c["aportes"] or e.c["espera"] for _, e in ultimos)
    # Aunque la mesa quisiera: con un aporte nuevo dentro, el apunte no vale. En una carrera de antes de esta regla, sí.
    antes, e = ultimos[0]
    x = next(y for z in cad.es for y in z.c["aportes"]) | {"id": "5" * 64, "paso": antes.paso - 1, "js": [ca.propios(cad.carrera, es[0].cuenta.dir, antes.paso - 1)[-1]], "mv": -1, "utiles": 1, "fichas": 1, "cuenta": es[0].cuenta.dir, "ms": e.c["ms"]}
    malo = ca.leer_apunte(sitio.cuenta.sellar("enjambre/paso", e.c | {"aportes": [x | {"nombre": ca.nombre_de(antes.paso, x["cuenta"], e.c["ms"], x["id"])}]}))
    with pytest.raises(cu.Falsa, match="en los últimos pasos solo se repasa"):
        antes.comprobar(malo)
    antes.conf = cad.conf | {"relevo": {k: v for k, v in cad.conf["relevo"].items() if k != "final"}}
    antes.comprobar(malo)
    assert not a.mesa.quejas
    assert not cad.sin_sortear and not cad.juicios and not cad.esperan and len(cad.ids) > 20
    # Y los honrados no pierden nada: todo lo que enseña algo se paga, porque alguien lo repasó o porque no le tocó y después hubo tiempo de sobra.
    from premios import semana
    apuntes = [semana.eslabon(l) for l in (a.mesa.dir / "apuntes.jsonl").read_bytes().split(b"\n") if l]
    # Cuentan con que un paso no dure mucho más de lo suyo: de verdad son 15 minutos y le sobran unos segundos; aquí, de uno, con la máquina cargada, el doble, y entonces no caben los que hacen falta.
    if max(e.c["segundos"] for e in cad.es[-6:-1]) > 1.3 * cad.a["segundos"]:
        pytest.skip("la máquina va demasiado cargada para pasos de un segundo")
    pagan = semana.sin_tocar(semana.ajustes((a.mesa.dir / "mesa.json").read_bytes()), apuntes) | {r[0] for e in apuntes for r in e["repasos"]}
    assert not [x["nombre"] for e in apuntes for x in e["aportes"] if x["utiles"] and x["id"] not in pagan]


def test_cada_equipo_sabe_hasta_cuando_vale_lo_suyo():
    """Lo que se entrega antes de lo que dice `para_trabajar` entra siempre en un paso que lo admite, aunque los pasos se cierren algo tarde; y no se pierde más de un paso de trabajo por prudencia."""
    import random
    for semilla in range(60):
        r = random.Random(semilla)
        s, desde, n = r.choice([60.0, 300.0, 900.0]), 1_798_000_000_000, r.randint(16, 60)
        por_reloj = r.random() < 0.5
        conf = {"id": "a" * 64, "ejercicios": 9, "ajustes": {"segundos": s, "minutos": n * s / 60 if por_reloj else 0, "atraso": 3, "repasar": 0.1, "repasar_cada": 0},
                "relevo": {"primera": "0x" + "1" * 40, "desde": desde, "azar": "falso:x:3", "hasta": 0 if por_reloj else int(desde + 1000 * (n * s + r.random() * s)), "final": 3}}
        cad, dichos, admiten, t = ca.Cadena(conf), [], [], desde / 1000
        while not cad.fin:
            tarda = s + r.random() * 0.04 * s  # se cierran siempre algo tarde
            for _ in range(5):
                x = t + r.random() * s
                dichos.append((x, cad.para_trabajar(x)))
            if not cad.solo_repasos:
                admiten.append(t + tarda)
            t += tarda
            acaba = cad.quedan(t) <= 0
            cad.sumar(ca.Apunte(f"{len(cad.es):064x}", conf["relevo"]["primera"], "paso", {"ms": int(1000 * t), "azar": [], "repasos": [], "aportes": [], "espera": [], "repartidos": 0, "ronda": 1,
                                                                                          "usados": cad.usados + tarda, "fin": acaba, "huella": "b" * 64}, {}))
        ultimo = max(admiten)
        assert len(cad.es) - len(admiten) in (3, 4), (semilla, len(cad.es), len(admiten))
        for x, queda in dichos:
            if queda > 4 * s:  # de tan lejos no hace falta que acierte: se vuelve a preguntar con cada lote, y uno dura dos pasos como mucho
                continue
            assert x + queda <= ultimo + 0.01 or not queda, (semilla, s, x - ultimo, queda)
            assert x + queda >= ultimo - 1.3 * s or x > ultimo - 1.3 * s, (semilla, s, x - ultimo, queda)


def test_una_carrera_sigue_desde_lo_ya_aprendido(sitio, tmp_path):
    """Empieza con el añadido de otra carrera. Las mesas y los equipos que se unen lo bajan y lo comprueban, y quien llega tarde lo rehace todo desde ahí."""
    a = sitio.crear(pasos_max=3)
    es = sitio.equipos(a, 2)
    acaban(es)
    f = a.mesa.dir / "copias" / "paso-00003" / "anadido" / "adapter_model.safetensors"
    aprendido = a.mesa.cad.huella
    with pytest.raises(ValueError, match="otras matrices"):
        pq.leer_copia(f, {"x": (2, 2)})
    (tmp_path / "otra").mkdir()
    carpeta, cuenta = rv.crear(tmp_path / "otra", pasos_max=5, repasar=0.5, anadido=f)
    conf = json.loads((carpeta / "mesa.json").read_text())
    m = sitio.mesa(carpeta, cuenta)
    b = sitio.mesa("otra-b", de=[m])
    assert conf["parte_de"] == cu.sha(f.read_bytes()) and conf["huella"] == m.mesa.viejos[0][1] == b.mesa.viejos[0][1] == aprendido
    nuevos = []
    for i in range(2):
        c = tmp_path / f"n{i}"
        c.mkdir()
        (c / pq.PARTE).write_bytes(me.hablar(m.url, "GET", f"/{pq.PARTE}?c={conf['id']}"))  # lo que hace equipo.correr
        nuevos.append(rv.Equipo([m.url], c))
        sitio.cosas.append(nuevos[-1])
        nuevos[-1].start()
    acaban(nuevos)
    todas_iguales([m, b])
    m.apagar()
    todas_iguales([b, sitio.mesa("otra-c", de=[b])])
    assert {e.resultado["huella"] for e in nuevos} == {b.mesa.cad.huella} != {aprendido}


def test_a_la_mesa_de_la_misma_maquina_se_llega_por_dentro(sitio, tmp_path):
    """La dirección con la que se anuncia no siempre sirve desde la propia máquina. La que da la persona, sí."""
    a = sitio.crear(pasos_max=3)
    a.mesa.url, a.mesa.avisado = "http://127.0.0.1:9", 0.0  # ahí no contesta nadie
    hasta(lambda: a.mesa.mesas.url(a.cuenta.dir) == a.mesa.url, "que se anuncie")
    e, = sitio.equipos(a, 1)
    acaban([e])
    assert a.mesa.fin and e.linea.guia.mesas.url(a.cuenta.dir) == a.mesa.url and not de_los_vivos([e], a.mesa.cad)


def test_el_margen_perdona_al_procesador_y_no_al_tramposo():
    g, n = np.random.default_rng(0), 50_000
    antes = (g.normal(size=n) * 0.02).astype(np.float32)
    for bits in (8, 4, 32):
        for tamano in (1e-3, 1e-5, 1e-8, 0.0):  # también cuando la tasa se acaba y el paso es más pequeño que el último decimal
            x = antes + (g.normal(size=n) * tamano).astype(np.float32)
            b = pq.empaquetar(x if bits == 32 else x - antes, bits)
            y = pq.desempaquetar(b, n, bits)
            pub = y if bits == 32 else antes + y
            otro = np.nextafter(x, g.choice([-1, 1], n).astype(np.float32))  # mi cuenta, con el último bit distinto en todos los números
            assert rl.desvio(x, pub, antes, bits) <= 1 and rl.desvio(otro, pub, antes, bits) <= 1, (bits, tamano)
            if tamano > 1e-6:
                escalon = np.abs(x - antes).max() / {8: 127, 4: 7}[bits] if bits != 32 else 16 * np.spacing(np.abs(x).max())
                malo = pub.copy()
                malo[777] += np.float32(1.2 * escalon)
                assert rl.desvio(x, malo, antes, bits) > 1, (bits, tamano)
    assert rl.desvio(x, x * np.float32(1.001), antes, 8) > 1


# --- El relevo ---


def test_mueren_la_mesa_y_sus_equipos_y_los_demas_acaban(sitio):
    """Lo que pide la línea roja, sin modelo: los que quedan eligen a otra y no pierden nada; la vieja vuelve y sigue a la nueva; y entra uno que no conoce nada nuestro."""
    a = sitio.crear(pasos_max=24, repasar=0.3)
    kb, kc = cu.Cuenta.nueva(), cu.Cuenta.nueva()
    b, c = sitio.mesa("b", kb, [a]), sitio.mesa("c", kc, [a])
    nuestros, otros = sitio.equipos(a, 2), sitio.equipos(a, 3, [kb, kc])
    hasta(lambda: a.mesa.paso >= 6 and len(a.mesa.cad.veteranas()) == 5, "que todos tengan trabajo comprobado", 60)
    a.apagar([b, c])
    for e in nuestros:
        e.matar()
    t, antes = time.monotonic(), a.mesa.cad.paso
    hasta(lambda: b.mesa.cad.mandato and c.mesa.cad.mandato and b.mesa.cad.manda == c.mesa.cad.manda, "el relevo")
    print(f"relevo en {time.monotonic() - t:.1f} s; la vieja iba por el paso {antes} y la nueva sigue desde el {b.mesa.cad.es[-1].c['paso']}")
    assert b.mesa.cad.manda in (kb.dir, kc.dir)
    manda, sigue = (b, c) if b.mesa.cad.manda == kb.dir else (c, b)
    hasta(lambda: manda.mesa.paso >= antes + 3, "que la nueva cierre pasos")
    nuevo, = sitio.equipos(sigue, 1)  # solo sabe la dirección de una mesa ajena que ni siquiera manda
    vieja = sitio.mesa(sitio.carpeta, sitio.cuenta, [sigue])
    acaban([*otros, nuevo])
    d = todas_iguales([vieja, b, c])
    cad = b.mesa.cad
    assert not de_los_vivos([*otros, nuevo], cad) and len(d["diario"]) == 24 and [x["paso"] for x in d["diario"]] == list(range(24))
    assert vieja.mesa.cad.manda == cad.manda != sitio.cuenta.dir and cad.cuentas[nuevo.cuenta.dir]["buenos"] and any(x["cuenta"] == nuevo.cuenta.dir for e in cad.es if e.tipo == "paso" for x in e.c["espera"])
    assert sum(e.tipo == "relevo" for e in cad.es) == 1 and {e.resultado["huella"] for e in [*otros, nuevo]} == {cad.huella}


def se_queda_atras(mesa):
    """Esa mesa deja de mirar a las demás, desde que acaba la vuelta que tenga a medias: en un ordenador lento puede durar más de un segundo, y con una espera fija alcanzaba a la otra. Devuelve con qué vuelve a mirar."""
    ya, mirar = threading.Event(), mesa.mirar
    mesa.mirar = ya.set
    hasta(ya.is_set, "que acabe la vuelta que tenía a medias")
    return mirar


def test_no_reparte_lo_siguiente_hasta_que_otra_tiene_lo_anterior(sitio, tmp_path):
    """Si no, al apagarse justo después de cerrar un paso, lo que hicieran los equipos con el siguiente no le valdría a nadie."""
    a = sitio.crear(repasar=0.0, segundos=0.0, huecos=4, relevo={"copia": 8.0, "calla": 5.0})
    b = sitio.mesa("b", de=[a])
    e = rv.Equipo([a.url], tmp_path / "x", tarda=0.0)
    e.e.linea.empezar(a.mesa.conf, print)
    pide = lambda n: e.linea.json("POST", "/huecos", {"cuantos": n})

    def hace(r):
        e.linea.guia.mirar()
        e.e._poner(r["paso"], r["huella"])
        cab, g = e.e.taller.resolver(r["paso"], r["huecos"])
        assert e.e.entregar(e.e.firmar(pq.sobre(cab | {"bytes": 0}, pq.empaquetar(g, 8))), e.linea)
    hasta(lambda: a.mesa.mesas.url(b.cuenta.dir), "que la conozca")
    hace(pide(4))
    hasta(lambda: b.mesa.paso == 1 and a.mesa.copias, "que la siga")
    r, mirar = pide(4), se_queda_atras(b.mesa)
    hace(r)
    assert a.mesa.paso == 2 and b.mesa.paso == 1
    t, dado = time.monotonic(), []
    h = threading.Thread(target=lambda: dado.append((pide(4), time.monotonic() - t)))
    h.start()
    time.sleep(1.5)
    assert not dado
    b.mesa.mirar = mirar
    h.join(20)
    (r, tarda), = dado
    assert 1.4 < tarda < 7 and r["paso"] == 2 and b.mesa.paso == 2


def test_la_votada_copia_lo_que_le_falta_antes_de_mandar(sitio):
    """Pasó una vez de cada veinte: votan a una mesa que va un paso por detrás de otra, y lo hecho con ese paso se perdía."""
    a = sitio.crear(repasar=1.0, segundos=2.0, relevo={"copia": 0.0})  # con pasos de medio segundo, en un ordenador lento se quedaba más atrás de lo que admite un voto
    b, c = sitio.mesa("b", de=[a]), sitio.mesa("c", de=[a])
    es = sitio.equipos(a, 3)
    hasta(lambda: b.mesa.paso >= 4 and len(b.mesa.cad.veteranas()) == 3 and b.mesa.mesas.url(c.cuenta.dir), "unos pasos", 60)
    mirar = se_queda_atras(b.mesa)
    n = len(b.mesa.cad.es)
    hasta(lambda: len(c.mesa.cad.es) > n, "que la otra tenga uno más")
    for e in es:
        e.matar()
    a.apagar()
    time.sleep(0.3)
    antes = c.mesa.cad.ultimo
    assert len(b.mesa.cad.es) < len(c.mesa.cad.es) <= len(b.mesa.cad.es) + ca.VOTO_VALE
    for e in es:
        v = e.cuenta.sellar("enjambre/voto", {"v": 1, "carrera": a.mesa.conf["id"], "mandato": 1, "mesa": b.cuenta.dir, "anterior": b.mesa.cad.ultimo, "motivo": "calla", "vales": [],
                                              "ms": int(time.time() * 1000)})
        me.hablar_json(b.url, "POST", "/voto", cu.linea(v).encode(), cuenta=e.cuenta, carrera=a.mesa.conf["id"])
    assert not b.mesa.cad.mandato
    b.mesa.mirar = mirar
    hasta(lambda: b.mesa.mando, "que tome el mando")
    assert antes in b.mesa.cad.sitios and b.mesa.cad.es[-1].tipo == "relevo" and b.mesa.cad.es[-2].id == antes


def test_si_se_va_mas_de_la_mitad_basta_esperar_mas(sitio):
    a = sitio.crear(pasos_max=14, repasar=1.0)
    kb = cu.Cuenta.nueva()
    b = sitio.mesa("b", kb, [a])
    grandes, chico = sitio.equipos(a, 3), sitio.equipos(a, 1, [kb])[0]
    hasta(lambda: a.mesa.paso >= 5 and len(a.mesa.cad.veteranas()) == 4, "que todos tengan trabajo comprobado", 60)
    a.apagar([b])
    for e in grandes:
        e.matar()
    t = time.monotonic()
    hasta(lambda: b.mesa.cad.mandato, "el relevo")
    assert time.monotonic() - t >= rv.RAPIDO["espera_larga"] - 1.5 and b.mesa.cad.manda == kb.dir  # se cuenta desde el último apunte, que es de un poco antes
    acaban([chico])
    assert b.mesa.fin and not de_los_vivos([chico], b.mesa.cad)


def test_si_solo_quedan_recien_llegados_tambien_se_sigue(sitio):
    """Se mueren la mesa y todos los que tenían trabajo comprobado. Quien acababa de entrar sigue, aunque ya no quede nadie que pueda comprobar lo suyo."""
    a = sitio.crear(pasos_max=26, repasar=1.0, relevo={"espera_larga": 2.0})
    b = sitio.mesa("b", de=[a])
    nuestros = sitio.equipos(a, 2)
    hasta(lambda: len(b.mesa.cad.veteranas()) == 2, "que los nuestros tengan trabajo comprobado", 60)
    nuevos = sitio.equipos(b, 2, tarda=0.3)
    hasta(lambda: len(b.mesa.cad.cuentas) == 4, "que los nuevos hayan hecho algo", 30)
    a.apagar()
    for e in nuestros:
        e.matar()
    for e in nuevos:  # como en equipo.py, que se cansa pronto: aquí tiene que aguantar hasta que se pueda elegir
        e.linea.paciencia = 1.0
    sin_historia = len(b.mesa.cad.veteranas()) == 2
    acaban(nuevos)
    cad = b.mesa.cad
    assert cad.fin and cad.manda == b.cuenta.dir and sum(x["peso"] > 0 for e in cad.es[-6:] if e.tipo == "paso" for x in e.c["aportes"] if x["cuenta"] in {e.cuenta.dir for e in nuevos}) > 0
    print("no quedaba nadie con historia" if sin_historia else "a alguno le dio tiempo a tenerla")


def test_la_mesa_se_apaga_y_vuelve_antes_de_que_nadie_vote(sitio):
    """Sigue con lo suyo, sin relevo. Y si el apagón la pilla escribiendo, se recompone sola de sus apuntes."""
    a = sitio.crear(pasos_max=10, relevo={"calla": 8.0})
    es = sitio.equipos(a, 2)
    hasta(lambda: a.mesa.paso >= 4 and a.mesa.aportes, "unos pasos y algo a medias")
    a.apagar()
    antes, medias = a.mesa.cad.ultimo, set(a.mesa.abiertos)
    with open(sitio.carpeta / "apuntes.jsonl", "ab") as f:
        f.write(b'{"t":"enjambre/paso","c":"a medio escri')
    e = json.loads((sitio.carpeta / "estado.json").read_text())
    (sitio.carpeta / "estado.json").write_text(json.dumps(e | {"paso": e["paso"] - 1}))
    puerto = a.puerto
    v = rv.Puesta(sitio.carpeta, sitio.cuenta, puerto=puerto)
    sitio.cosas.append(v)
    assert v.mesa.cad.ultimo == antes and v.mesa.viejos[v.mesa.paso][1] == v.mesa.cad.huella and {x["suyo"]["id"] for x in v.mesa.aportes} >= medias
    acaban(es)
    assert v.mesa.fin and not v.mesa.cad.mandato and not de_los_vivos(es, v.mesa.cad) and not v.mesa.quejas


# --- Mesas que hacen trampas ---


class Esconde(rl.MesaRelevo):
    """Firma que tiene un aporte y no lo apunta."""
    a_quien = ""

    def _cerrar(self, t):
        self.escondidos = [x for x in self.aportes if x["suyo"]["cuenta"] == self.a_quien and self.paso >= 4]
        self.aportes = [x for x in self.aportes if x not in self.escondidos]
        super()._cerrar(t)


class Cambia(rl.MesaRelevo):
    """Mete en el cambio algo que nadie ha aportado: solo un poco, en una esquina. En el primer paso con trabajo desde el quinto: en uno vacío no habría nada que torcer."""
    tuerce = 0

    def _numeros(self, d, fuera, entran, c=None):
        z = super()._numeros(d, fuera, entran, c)
        if c is None and self.paso >= 5 and self.tuerce in (0, self.paso) and z["ejercicios"]:
            self.tuerce, y = self.paso, pq.desempaquetar(z["cambio"], self.n, 8).copy()
            y[5000:5008] += 3 * np.abs(y).max() / 127
            cambio = pq.empaquetar(y, 8)
            pub = self.pub + pq.desempaquetar(cambio, self.n, 8)
            z |= {"cambio": cambio, "pub": pub, "huella": pq.huella(pub)}
        return z


class Favorece(rl.MesaRelevo):
    """Hace que lo de una cuenta cuente el doble."""
    a_quien = ""

    def _numeros(self, d, fuera, entran, c=None):
        z = super()._numeros(d, fuera, entran, c)
        if c is None and self.paso >= 5:
            z["pesos"] = {n: (w, v * (2 if self.a_quien in n else 1)) for n, (w, v) in z["pesos"].items()}
        return z


class SeLoCalla(rl.MesaRelevo):
    """A una cuenta le dice que ya tiene lo suyo, y no lo tiene ni le da recibo. También si se lo lleva otro. A una con trabajo comprobado: a las demás se les puede decir que esperen, y no prueba nada."""
    a_quien = ""

    def escribir(self, ruta, q, nombre, cuerpo):
        calla = self.paso >= 4 and self.cad.cuentas.get(self.a_quien, {}).get("buenos")
        if calla and ruta == "/tienes" and nombre == self.a_quien:
            return {"faltan": [], "acuses": []}
        if calla and ruta == "/aporte" and self.mando and pq.abrir_sobre(pq.abrir_sobre(cuerpo)[1])[0]["equipo"] == self.a_quien:
            return {"paso": self.paso, "bien": True, "ya": True, "acuse": None}
        return super().escribir(ruta, q, nombre, cuerpo)


class Recuerda(rl.MesaRelevo):
    """Una mesa normal, que además recuerda si ha tomado el mando: al cederlo, eso se borra de sus registros."""
    tomo = False

    def _tomar(self, *a):
        super()._tomar(*a)
        self.tomo = True


class ConVales(ec.EquipoCuenta):
    """Un equipo normal, que además recuerda qué mesa le firmó los huecos de cada aporte."""

    def firmar(self, x):
        y = super().firmar(x)
        self.dio = getattr(self, "dio", {}) | {y["id"]: "" if y["vale"] == "propio" else cu.abrir(y["vale"], "enjambre/reparto")[1]}
        return y


@pytest.mark.parametrize("clase", [Esconde, Cambia, Favorece, SeLoCalla])
def test_mesa_que_hace_trampas(sitio, clase):
    """Se la descubre, se la releva y lo que tocó no queda: los demás siguen desde el último paso bueno y el aporte escondido entra."""
    a = sitio.crear(pasos_max=12 if clase is Esconde else 40, repasar=1.0, segundos=1.2, atraso=6 if clase is Esconde else 40, relevo={"copia": 0.5, "calla": 3.0, "turno": 3.0, "espera_larga": 60.0})
    # Con tiempo para que cada equipo rehaga el paso antes de votar, que aquí van cuatro a la vez en un solo proceso, y sin que entretanto den por apuntado lo suyo. La espera larga, de verdad, son
    # tres cuartos de hora: si votaran solo los primeros, a quien mira nada más la cadena le parecería que se le quita el mando, con menos de la mitad, a una mesa que sigue ahí.
    a.apagar()
    a = sitio.mesa(sitio.carpeta, sitio.cuenta, clase=clase)
    kb, kc = cu.Cuenta.nueva(), cu.Cuenta.nueva()
    b, c = sitio.mesa("b", kb, [a], clase=Recuerda), sitio.mesa("c", kc, [a], clase=Recuerda)
    es = sitio.equipos(a, 4, [kb, kc], clase=ConVales)
    a.mesa.a_quien = es[2].cuenta.dir
    hasta(lambda: b.mesa.cad.mandato and c.mesa.cad.mandato, "el relevo", 90)
    acaban(es)
    todas_iguales([b, c])
    cad = b.mesa.cad
    relevo = next(e for e in cad.es if e.tipo == "relevo")
    print(relevo.c["motivo"], [q["c"]["motivo"] for q in b.mesa.quejas.values()])
    assert relevo.c["motivo"] == {Esconde: "esconde lo que recibe", SeLoCalla: "no admite lo que se le lleva, y la cadena no da ningún motivo"}.get(clase, "un paso no cuadra")
    # Hasta que cada equipo sabe que la mesa hace trampas, sigue trabajando con lo que publica: lo de esos pasos no vale en la rama buena. Lo de antes no se pierde.
    antes = {l["id"] for e in es for l in map(json.loads, (e.linea.trabajo / "mis-aportes.jsonl").read_text().splitlines()) if l["que"] == "hecho" and l["paso"] < relevo.c["paso"]}
    # Si la tramposa cierra un paso en mitad de la votación, los equipos votan otra vez, y pueden tomar el mando las dos casi a la vez. Se queda una. Lo hecho con huecos que firmó la otra en ese rato se pierde: eso puede
    # faltar, y nada más.
    dio, cedio = {i: q for e in es for i, q in getattr(e.e, "dio", {}).items()}, {m.mesa.cuenta.dir for m in (b, c) if m.mesa.tomo} - {e.quien for e in cad.es if e.tipo == "relevo"}
    assert not {i: x for i, x in de_los_vivos(es, cad).items() if i in antes and not (x == "esos huecos no se los dio la mesa" and dio[i] in cedio)}
    assert cad.manda in (kb.dir, kc.dir) and all(e.quien != sitio.cuenta.dir for e in cad.es[cad.es.index(relevo):])
    if clase in (Cambia, Favorece):  # el paso torcido no está en la cadena buena
        assert not set(b.mesa.malos) & {e.id for e in cad.es}


class Encubre(rl.MesaRelevo):
    """Tiene un compinche que inventa sus aportes: los repasos que no le cuadran los recibe y se los calla."""
    a_quien = ""

    def _cerrar(self, t):
        self.dichos = [r for r in self.dichos if r["bien"] or self.a_quien not in str(self.sobres[r["de"]])]
        self.vista_de = None
        super()._cerrar(t)


def test_mesa_que_tapa_a_un_tramposo(sitio):
    a = sitio.crear(pasos_max=14, repasar=1.0, segundos=1.0)
    a.apagar()
    a = sitio.mesa(sitio.carpeta, sitio.cuenta, clase=Encubre)
    kb = cu.Cuenta.nueva()
    b = sitio.mesa("b", kb, [a])
    es = sitio.equipos(a, 3, [kb])
    malo, = sitio.equipos(a, 1, mentira=1.0)
    a.mesa.a_quien = malo.cuenta.dir
    acaban(es)
    cad = b.mesa.cad
    assert cad.fin and cad.manda == kb.dir and next(e for e in cad.es if e.tipo == "relevo").c["motivo"] == "esconde lo que recibe"
    assert {q for q in cad.cuentas if cad.fuera(q)} == {malo.cuenta.dir}, "con la mesa nueva, el tramposo cae"


def test_un_tramposo_queda_fuera_en_todas_las_mesas(sitio):
    """Lo suyo se deshace igual en la que manda y en las que siguen, y los honrados no pagan por ello."""
    a = sitio.crear(pasos_max=12, repasar=1.0)
    b = sitio.mesa("b", de=[a])
    es = sitio.equipos(a, 3, ruido=0.02)
    malo, = sitio.equipos(a, 1, mentira=1.0)
    acaban(es)
    d = todas_iguales([a, b])
    assert set(d["fuera"]) == {malo.cuenta.dir} and not de_los_vivos(es, a.mesa.cad)
    assert any(json.loads(l)["que"] == "deshecho" for l in (b.mesa.dir / "sucesos.jsonl").read_text().splitlines())


def test_quien_llega_el_primero_no_dice_lo_que_es_normal(sitio):
    """Uno que se lo inventa todo entra antes que nadie, con números mil veces más pequeños que los de verdad. Lo de los honrados que llegan después cuenta desde su primer aporte, y a él se le echa. Pasó en una
    red de verdad: lo suyo entraba, y lo de los demás, no."""
    a = sitio.crear(pasos_max=24, repasar=0.5)
    b = sitio.mesa("b", de=[a])
    malo, = sitio.equipos(a, 1, mentira=0.001)
    hasta(lambda: a.mesa.paso >= 4, "unos pasos con lo suyo nada más")
    es = sitio.equipos(a, 2, ruido=0.02)
    acaban(es)
    d = todas_iguales([a, b])
    suyos = {e.cuenta.dir: [x["factor"] for y in a.mesa.cad.es for x in y.c.get("aportes", ()) if x["cuenta"] == e.cuenta.dir] for e in es}
    assert all(len(l) >= 3 and min(l) > 0.9 for l in suyos.values()), suyos
    assert set(d["fuera"]) == {malo.cuenta.dir}


def test_uno_enorme_se_recorta_aunque_nadie_este_comprobado(sitio):
    """Mientras no se sabe de quién fiarse no se tira nada, pero uno con números enormes no se lleva el paso."""
    a = sitio.crear(pasos_max=6, repasar=0.0)  # nadie repasa a nadie
    es = [*sitio.equipos(a, 3), *sitio.equipos(a, 1, mentira=1000.0)]
    acaban(es)
    xs = [(x["cuenta"] == es[3].cuenta.dir, x["factor"]) for y in a.mesa.cad.es for x in y.c.get("aportes", ()) if len({z["cuenta"] for z in y.c["aportes"]}) >= 3]
    assert any(s for s, _ in xs) and all((0 < f < 0.1) if s else f == 1 for s, f in xs), xs


# --- La red partida, avalanchas y ramas inventadas ---


def test_la_red_partida_en_dos_y_vuelta_a_unir(sitio, tmp_path, monkeypatch):
    """Cada mitad sigue por su cuenta. Al juntarse gana la que tenía detrás más trabajo comprobado, la otra se pasa sola y se dice cuánto deja."""
    corte = {"a": set(), "b": set()}
    # `copia`: al partirse, la grande sigue un rato esperando a que la otra copie. Si es mucho, la pequeña se aleja más de 30 apuntes, y entonces ya no se pasa sola. `segundos`: lo que se tarda en traer y mirar
    # la otra rama tiene que caber en un paso, que lo que llegue con la propia ya cambiada no sirve; de verdad son 900. Y tienen que quedar pasos para cuando vuelva.
    a = sitio.crear(pasos_max=34, repasar=1.0, segundos=1.5, relevo={"calla": 5.0, "turno": 3.0, "espera_larga": 5.0, "copia": 0.5})
    kb = cu.Cuenta.nueva()
    b = sitio.mesa("b", kb, [a])
    muchos, pocos = sitio.equipos(a, 3), sitio.equipos(a, 1, [kb])
    hasta(lambda: b.mesa.paso >= 5 and len(b.mesa.cad.veteranas()) == 4, "que todos tengan trabajo comprobado", 60)
    # Quien está en cada lado no llega a las direcciones del otro. Todo lo que se habla sale de `hablar`, así que basta con cortarlo ahí.
    lado = {a.mesa.cuenta.dir: "a", kb.dir: "b"} | {e.cuenta.dir: "a" for e in muchos}
    hilo, hablar, a_la_vez = threading.local(), me.hablar, me.a_la_vez
    mio = lambda: getattr(hilo, "lado", "") or next((lado[o.cuenta.dir] for o in _quien_habla() if getattr(getattr(o, "cuenta", None), "dir", None) in lado), "")

    def con_corte(url, *x, **k):
        if url in corte[mio()]:
            raise ConnectionRefusedError("red partida: es una prueba")
        return hablar(url, *x, **k)

    def varios(f, xs, plazo=60.0):  # los hilos que abre son de quien los pide
        yo = mio()

        def g(x):
            hilo.lado = yo
            return f(x)
        return a_la_vez(g, xs, plazo)
    monkeypatch.setattr(me, "hablar", con_corte)
    monkeypatch.setattr(me, "a_la_vez", varios)
    corte["a"], corte["b"] = {b.url}, {a.url}
    antes = a.mesa.cad.paso
    hasta(lambda: b.mesa.cad.mandato and b.mesa.paso >= antes + 3 and a.mesa.paso >= antes + 6, "que las dos mitades sigan por separado", 40)
    assert b.mesa.mando and a.mesa.mando and ca.comun(a.mesa.cad, b.mesa.cad) < len(b.mesa.cad.es)
    corte["a"], corte["b"] = set(), set()
    hasta(lambda: b.mesa.cad.manda == a.mesa.cuenta.dir and b.mesa.cad.ultimo in a.mesa.cad.sitios, "que la mitad pequeña se pase a la grande", 80)
    assert a.mesa.mando and not a.mesa.cad.mandato  # a la grande no le ha pasado nada
    acaban([*muchos, *pocos])
    todas_iguales([a, b])
    assert any(json.loads(l)["que"] == "cambia de rama" for l in (b.mesa.dir / "sucesos.jsonl").read_text().splitlines()) and not de_los_vivos(muchos, a.mesa.cad)
    assert any(x["cuenta"] == kb.dir and x["paso"] > antes + 3 for e in a.mesa.cad.es if e.tipo == "paso" for x in e.c["aportes"]), "el equipo de la mitad pequeña vuelve a aportar"


def _quien_habla():
    """Los `self` de la pila de llamadas: de quién es el hilo que está hablando."""
    import sys
    f = sys._getframe(2)
    while f:
        if "self" in f.f_locals:
            yield f.f_locals["self"]
        f = f.f_back


def test_cincuenta_cuentas_nuevas_de_golpe(sitio, tmp_path):
    """Cincuenta cuentas de una misma red, con aportes inventados: no entran a la vez, lo suyo no pesa hasta que otro lo rehace, y uno honrado que llega entre medias entra igual."""
    a = sitio.crear(pasos_max=26, repasar=0.3, segundos=1.0, silencio=8.0, relevo={"por_red": 2, "local": "si", "calla": 8.0})
    a.mesa.r["por_red"] = 2
    buenos = [rv.Equipo([a.url], tmp_path / f"b{i}", desde=f"127.0.{i + 1}.1") for i in range(4)]
    sitio.cosas += buenos
    for e in buenos:
        e.start()
    hasta(lambda: len(a.mesa.cad.veteranas()) == 4, "que los de antes tengan historia", 60)
    antes = a.mesa.paso
    falsas, para, ident = [cu.Cuenta.nueva() for _ in range(50)], threading.Event(), a.mesa.conf["id"]
    como = {"carrera": ident, "para": a.cuenta.dir, "desde": "127.0.99.1"}

    def inventa(k):  # sin un equipo entero para cada una, que cincuenta en un solo proceso no dejan trabajar a nadie
        t = rv.TallerFalso(a.mesa.conf, tarda=0.0, mentira=1.0)
        t.poner(np.zeros(a.mesa.n, np.float32))
        while not para.wait(1.0):
            try:
                r = json.loads(me.hablar(a.url, "POST", f"/huecos?c={ident}", b'{"cuantos": 3}', cuenta=k, **como))
                if r["huecos"]:
                    cab, g = t.resolver(r["paso"], r["huecos"])
                    c = pq.empaquetar(g, 8)
                    x = pq.sobre(cab | {"con": r["huella"], "carrera": ident, "equipo": k.dir, "gradiente": cu.sha(c), "ms": int(time.time() * 1000), "vale": r["vale"], "bytes": len(c)}, c)
                    me.hablar(a.url, "POST", f"/aporte?c={ident}", pq.sobre({"f": k.firmar(a.mesa.cad.lo_firmado(cu.sha(x), r["paso"]))}, x), cuenta=k, **como)
            except (eq.Rechazado, OSError):
                pass
    for k in falsas:
        threading.Thread(target=inventa, args=(k,), daemon=True).start()
    honrado = rv.Equipo([a.url], tmp_path / "h", desde="127.0.77.1")
    sitio.cosas.append(honrado)
    honrado.start()
    hasta(lambda: a.mesa.cad.cuentas.get(honrado.cuenta.dir, {}).get("buenos"), "que el honrado entre", 60)
    tarda = a.mesa.paso - antes
    hasta(lambda: a.mesa.fin, "el final", 90)
    para.set()
    cad, malas = a.mesa.cad, {k.dir for k in falsas}
    dentro = [x for e in cad.es for x in e.c["aportes"] if x["cuenta"] in malas]
    a_la_vez = max(len({x["cuenta"] for x in e.c["espera"]} & malas) for e in cad.es)
    pilladas = sum(bool(q["fuera"]) for c, q in cad.cuentas.items() if c in malas)
    print(f"el honrado tardó {tarda} pasos; {sum(c in malas for c in cad.cuentas)} falsas llegaron a mandar algo, {pilladas} pilladas, {a_la_vez} a la vez como mucho; suyos que pesaron: {len(dentro)}")
    assert not dentro and pilladas >= 1 and a_la_vez <= 4 and not any(cad.fuera(e.cuenta.dir) for e in [*buenos, honrado])


def cadena_a_mano(conf, mesa, cad=None):
    """Para escribir apuntes sin mesa ni números: solo lo que mira la cadena."""
    cad = cad or ca.Cadena(conf)

    def paso(quienes, ms=1000, quien=mesa, repasan=False, copiados=(), claves=()):
        hora = cad.ms + ms if cad.es else int(time.time() * 1000) - 600_000
        d, azar, rs = rv.repasar_todo(cad, {k.dir: k for k in [*quienes, *claves]}) if repasan else (cad, [], [])
        xs = []
        for i, k in enumerate(quienes):
            ident = cu.sha(f"{len(cad.es)}-{k.dir}-{cad.ultimo}".encode())
            xs.append({"id": ident, "cuenta": k.dir, "nombre": f"{cad.paso:06d}-{k.dir}-{hora:013d}{int(ident[:8], 16) % 100000:05d}.sobre", "f": k.firmar(cad.lo_firmado(ident, cad.paso)), "paso": cad.paso, "js": [4 * i + j for j in range(4)], "mv": cad.mandato,
                       "posiciones": 1, "utiles": 4, "fichas": 40, "resp": "0" * 64, "ms": hora, "peso": 1.0, "factor": 1.0})
        for i, x in enumerate(copiados, len(xs)):  # de otra rama, con otra hora
            xs.append(x | {"nombre": ca.nombre_de(cad.paso, x["cuenta"], hora, x["id"]), "paso": cad.paso, "js": [4 * i + j for j in range(4)], "mv": cad.mandato, "ms": hora})
        c = {"v": 1, "carrera": conf["id"], "mandato": cad.mandato, "paso": cad.paso, "anterior": cad.ultimo, "ms": hora, "segundos": ms / 1000, "usados": cad.usados + ms / 1000, "azar": azar,
             "ronda": cad.azar.tras(hora), "repasos": rs, "fuera": [], "aportes": [x for x in xs if not d.a_prueba(x["cuenta"])],
             "espera": [{k: v for k, v in x.items() if k not in ("peso", "factor")} for x in xs if d.a_prueba(x["cuenta"])], "base": cad.base, "repartidos": 4 * len(xs), "lr": 1.0, "k": 1.0, "norma": 1.0,
             "cambio": "0" * 64, "huella": "0" * 64, "fin": 0 < cad.r["hasta"] <= hora}
        e = ca.leer_apunte(quien.sellar("enjambre/paso", c))
        cad.comprobar(e)
        cad.sumar(e)
        return cad

    def relevo(votan, nueva, mandato=None, ms=500):
        n = mandato or cad.mandato + 1
        vs = [k.sellar("enjambre/voto", {"v": 1, "carrera": conf["id"], "mandato": n, "mesa": nueva.dir, "anterior": cad.ultimo, "ms": cad.ms + ms}) for k in votan]
        e = ca.leer_apunte(nueva.sellar("enjambre/relevo", {"v": 1, "carrera": conf["id"], "mandato": n, "paso": cad.paso, "anterior": cad.ultimo, "votos": vs, "motivo": "", "ms": cad.ms + ms}))
        cad.comprobar(e)
        cad.sumar(e)
        return cad
    return cad, paso, relevo


def test_que_rama_gana(tmp_path):
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "nuevas": 99, "desde": 0})
    conf = json.loads((carpeta / "mesa.json").read_text())
    k = [cu.Cuenta.nueva() for _ in range(10)]
    tronco, paso, _ = cadena_a_mano(conf, mesa)
    for _ in range(4):
        paso(k[:10], repasan=True)
    n = len(tronco.es)
    rama = lambda: cadena_a_mano(conf, mesa, tronco.hasta(n))
    # 1. Más de la mitad vota un relevo: gana aunque la vieja tenga un paso de más que nadie vio.
    vieja, p, _ = rama()
    p(k)
    nueva, _, r = rama()
    r(k[:6], k[0], ms=1500)
    assert ca.mejor(vieja, nueva) and not ca.mejor(nueva, vieja)
    # 2. Con la mitad o menos no vale, salvo tras la espera larga.
    _, _, r = rama()
    with pytest.raises(cu.Falsa, match="faltan votos"):
        r(k[:5], k[0])
    r(k[:4], k[0], ms=5000)
    # 3. Partidos en dos: gana la mitad que tenía detrás más trabajo, aunque la otra tenga más mandatos.
    grande, p, _ = rama()
    for _ in range(8):
        p(k[:6])
    chica, p, r = rama()
    r(k[6:], k[6], mandato=7, ms=5000)
    for _ in range(3):
        p(k[6:], quien=k[6])
    assert ca.mejor(chica, grande) and not ca.mejor(grande, chica)
    # 4. Dos cuentas con sesenta inventadas y muchos mandatos, a solas: no suma nada quien no había hecho nada antes de separarse.
    sola, p, r = rama()
    r(k[:2], k[0], mandato=50, ms=5000)
    for _ in range(2):
        p([*k[:2], *(cu.Cuenta.nueva() for _ in range(30))], quien=k[0])
    seria, p, _ = rama()
    for _ in range(7):
        p(k[2:])
    assert ca.mejor(sola, seria) and not ca.mejor(seria, sola) and sum(n for _, n in sola.cuentas[k[0].dir]["hizo"]) > 0
    # Lo que se votó contra la mesa de antes no quita a la que acaba de entrar.
    seguida, p, r = rama()
    r(k[:6], k[0])
    v = [q.sellar("enjambre/voto", {"v": 1, "carrera": conf["id"], "mandato": 2, "mesa": k[1].dir, "anterior": tronco.ultimo, "ms": tronco.ms + 600}) for q in k]
    e = ca.leer_apunte(k[1].sellar("enjambre/relevo", {"v": 1, "carrera": conf["id"], "mandato": 2, "paso": seguida.paso, "anterior": seguida.ultimo, "votos": v, "ms": tronco.ms + 700}))
    with pytest.raises(cu.Falsa, match="de hace mucho"):
        seguida.comprobar(e)
    # 5. Un voto es para una mesa y un mandato, y de quien ya estaba: ni repetido, ni de otra rama, ni guardado de hace tiempo.
    voto = lambda **x: k[1].sellar("enjambre/voto", {"v": 1, "carrera": conf["id"], "mandato": 1, "mesa": k[0].dir, "anterior": tronco.ultimo, "ms": tronco.ms} | x)
    for vs, pega in (([voto()] * 2, "repetido"), ([voto(mesa=k[2].dir)], "otra cosa"), ([voto(mandato=2)], "otra cosa"), ([voto(anterior="0" * 64)], "otra rama"),
                     ([cu.Cuenta.nueva().sellar("enjambre/voto", cu.abrir(voto(), "enjambre/voto")[2])], "faltan votos")):
        e = ca.leer_apunte(k[0].sellar("enjambre/relevo", {"v": 1, "carrera": conf["id"], "mandato": 1, "paso": tronco.paso, "anterior": tronco.ultimo, "votos": vs, "ms": tronco.ms}))
        with pytest.raises(cu.Falsa, match=pega):
            tronco.comprobar(e)


def test_la_cadena_no_deja_pasar_lo_que_no_encaja(tmp_path):
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, pasos_max=9, relevo={"desde": 0})
    conf = json.loads((carpeta / "mesa.json").read_text())
    k = [cu.Cuenta.nueva() for _ in range(3)]
    cad, paso, _ = cadena_a_mano(conf, mesa)
    paso(k)
    bueno = paso(k).es[-1]
    atras = cad.hasta(1)
    atras.comprobar(bueno)
    x = bueno.c["aportes"][0]
    otra = {"id": "1" * 64, "nombre": ca.nombre_de(1, x["cuenta"], bueno.c["ms"], "1" * 64)}
    for cambio, pega in (({"carrera": "0" * 64}, "otra carrera"), ({"carrera": "x"}, "mal hecho"), ({"anterior": conf["id"]}, "no sigue"), ({"paso": 5}, "no sigue"), ({"mandato": 1}, "no lo firma"), ({"ms": bueno.c["ms"] - 10**6}, "es de antes"),
                         ({"ms": bueno.c["ms"] + 10**9}, "dentro de un rato"), ({"ronda": 1}, "azar"), ({"fuera": [k[0].dir]}, "echa"), ({"base": 0}, "reparte"), ({"fin": True}, "acaba"),
                         ({"segundos": 500.0, "usados": 501.0}, "más tiempo"), ({"segundos": 0.1, "usados": 1.1}, "antes de tiempo"), ({"usados": 9.0}, "reloj"), ({"aportes": [x, x]}, "repetido"), ({"aportes": [x, x | otra]}, "dos veces"),
                         ({"aportes": [x | {"paso": 9}]}, "viejo"), ({"aportes": [], "espera": [x]}, "historia"), ({"aportes": [x | {"mv": 4}]}, "reparto"), ({"repasos": [{}]}, "mal hecho"),
                         ({"aportes": [x | {"nombre": "../../fuera.sobre"}]}, "nombre"), ({"cambio": "../x"}, "resumen"), ({"azar": [[1, "0" * 64]]}, "azar"), ({"aportes": 7}, "mal hecho")):
        with pytest.raises(cu.Falsa, match=pega):
            atras.comprobar(ca.leer_apunte(mesa.sellar("enjambre/paso", bueno.c | cambio)))
    with pytest.raises(cu.Falsa, match="no lo firma"):
        atras.comprobar(ca.leer_apunte(k[0].sellar("enjambre/paso", bueno.c)))
    assert ca.doble(cad, bueno.s, mesa.sellar("enjambre/paso", bueno.c | {"lr": 2.0})) and not ca.doble(cad, bueno.s, bueno.s)
    assert not ca.doble(cad, bueno.s, k[0].sellar("enjambre/paso", bueno.c | {"lr": 2.0}))


def test_lo_que_manda_un_desconocido_no_rompe_nada(sitio, tmp_path):
    """Cada petición rara se rechaza con su porqué, la mesa sigue cerrando pasos y a la que la sigue le cuadra todo."""
    a = sitio.crear(pasos_max=6, repasar=0.0)
    b = sitio.mesa("b", de=[a])
    k, otra, n = cu.Cuenta.nueva(), cu.Cuenta.nueva(), a.mesa.n
    l = rv.ec.LineaCuenta([a.url], k, 5.0, tmp_path / "x")
    (tmp_path / "x").mkdir()
    l.empezar(l.json("GET", "/config"), print)
    r = l.json("POST", "/huecos", {"cuantos": 3})
    r["vale"] = l.vales[r["paso"], tuple(h["j"] for h in r["huecos"])]
    g = np.random.default_rng(0).normal(size=n).astype(np.float32)
    t = rv.TallerFalso(a.mesa.conf, tarda=0.0)
    t.poner(np.zeros(n, np.float32))

    def manda(quien=k, firma=None, carga=None, **mas):
        cab, _ = t.resolver(r["paso"], r["huecos"])
        c = pq.empaquetar(g, 8) if carga is None else carga
        h = json.dumps(cab | {"con": r["huella"], "carrera": a.mesa.conf["id"], "equipo": k.dir, "gradiente": cu.sha(c), "ms": 1, "vale": r["vale"], "bytes": len(c)} | mas).encode()
        x = struct.pack("<I", len(h)) + h + c
        return json.loads(l.pedir("POST", "/aporte", pq.sobre({"f": firma or quien.firmar(a.mesa.cad.lo_firmado(cu.sha(x), r["paso"]))}, x)))
    falso = otra.sellar("enjambre/reparto", cu.abrir(r["vale"], "enjambre/reparto")[2])
    hs = r["huecos"]
    for que in ({"quien": otra}, {"equipo": otra.dir}, {"carrera": "x"}, {"firma": "0x" + "00" * 65}, {"vale": falso}, {"vale": None}, {"huecos": []}, {"huecos": hs * 2}, {"huecos": 7},
                {"huecos": [{"j": 9, "i": 9}]}, {"huecos": [{"j": hs[0]["j"], "i": 5}]}, {"posiciones": 10**9}, {"posiciones": -1}, {"posiciones": "x"}, {"bytes": "x"}, {"grupos": 1.5},
                {"paso": "0"}, {"ms": None}, {"gradiente": "0" * 64}, {"kl": float("nan")}, {"nota": "\ud800"}, {"nota": "x" * 10**6}, {"carga": b"\xff" * pq.bytes_paquete(n, 8)}, {"carga": b"corto"}):
        with pytest.raises(eq.Rechazado, match="40[0139]"):
            manda(**que)
    for cuerpo in (b"", b"\xff\xff\xff\xff", b"{}", pq.sobre({"f": 3}, b"x"), pq.sobre({}, b"")):
        with pytest.raises(eq.Rechazado, match="400"):
            l.pedir("POST", "/aporte", cuerpo)
    for ruta, o in (("/voto", {}), ("/voto", {"t": "enjambre/voto", "c": "e30", "f": "0x"}), ("/queja", {"t": 1}), ("/mesa", []), ("/tengo", {}), ("/tienes", {}), ("/huecos", {"cuantos": "x"}), ("/nada", {})):
        try:
            l.pedir("POST", ruta, cu.linea(o).encode())
        except eq.Rechazado as e:
            assert e.codigo in (400, 404), (ruta, e)
    assert not a.mesa.aportes and manda()["acuse"] and manda()["ya"]
    with pytest.raises(eq.Rechazado, match="ya están hechos"):
        manda(ms=2)
    es = sitio.equipos(a, 2)
    acaban(es)
    todas_iguales([a, b])
    assert not b.mesa.quejas and k.dir in a.mesa.cad.cuentas
    # Y las direcciones: fuera de las pruebas, ninguna de dentro de una casa.
    assert [me.direccion_buena(u, False) for u in ("http://127.0.0.1:80", "http://10.1.2.3", "http://169.254.169.254/x", "http://[::1]:9", "ftp://1.1.1.1", "http://1.1.1.1:8080/")] == [""] * 5 + ["http://1.1.1.1:8080"]
