"""La mesa y la red, con equipos de mentira que mandan números al azar: sin modelo y sin PyTorch. Solo para pruebas."""

import hashlib
import json
import threading
import time
import urllib.request

import numpy as np
import pytest

from enjambre import equipo as eq
from enjambre import final, firmas
from enjambre import mesa as ms
from enjambre import paquetes as pq
from enjambre import recoger as rc
from enjambre import resumen as rs
from enjambre import ventana
from entrenar import formatos as fo

INV = "invitacion-solo-para-pruebas"
CONF = {"model_type": "qwen3", "hidden_size": 64, "num_attention_heads": 4, "num_key_value_heads": 2, "head_dim": 16, "intermediate_size": 96, "num_hidden_layers": 3}


def crear(d, **aj):
    fo.guardar_json(d / "man.json", {"modelo": {"origen": "solo-pruebas"}})
    fo.guardar_jsonl(d / "banco.jsonl", [{"id": f"solo-pruebas/{i}", "enunciado": f"{i}+1="} for i in range(10)])
    fo.guardar_jsonl(d / "lista.jsonl", [{"e": f"solo-pruebas/{i}"} for i in range(8)])
    ms.crear(d / "e", CONF, d / "man.json", [d / "banco.jsonl"], d / "lista.jsonl", "ab" * 32, **{"segundos": 0.0, "huecos": 4, "ejercicios_base": 4, "lr": 1e-3, "subida": 10, "repetir": "si"} | aj)
    return d / "e"


class Puesta:
    """Una mesa de verdad escuchando en este ordenador. `apagar` la mata como si se fuera la luz."""

    def __init__(self, carpeta, puerto=0):
        self.mesa = ms.Mesa(carpeta, INV)
        self.web = ms.servidor(self.mesa, puerto)
        self.puerto = self.web.server_port
        threading.Thread(target=self.web.serve_forever, args=(0.02,), daemon=True).start()

    def apagar(self):
        self.mesa.fin = True  # para el reloj; el estado del disco no se toca
        self.web.shutdown()
        self.web.server_close()

    def linea(self, nombre="a", paciencia=5.0):
        return eq.Linea(f"http://127.0.0.1:{self.puerto}", nombre, INV, paciencia)


@pytest.fixture
def puesta(tmp_path):
    ps = []

    def f(**aj):
        ps.append(Puesta(crear(tmp_path, **aj)))
        return ps[-1]
    yield f
    for p in ps:
        p.apagar()


def trabajo(l, cuantos, vistos=None) -> dict:
    """Pide trabajo. Mientras le den algo que repasar, no se lo dan: lo aparta y vuelve a pedir."""
    while (r := l.json("POST", "/huecos", {"cuantos": cuantos}))["repaso"]:
        assert not r["huecos"]
        if vistos is not None:
            vistos.append(r["repaso"]["id"])
    return r


def aporte(l, r, n, g=None, posiciones=30, bits=8, semilla=0):
    if g is None:
        g = np.random.default_rng([semilla, *(h["i"] for h in r["huecos"])]).normal(size=n).astype(np.float32)
    cab = {"paso": r["paso"], "huecos": r["huecos"], "grupos": len(r["huecos"]), "posiciones": posiciones * len(r["huecos"]), "escritas": 100, "hechas": 8, "bien": 4,
           "cortadas": 0, "respuestas": []}
    return l.pedir("POST", "/aporte", pq.sobre(cab, pq.empaquetar(g, bits)))


# --- Paquetes ---


@pytest.mark.parametrize("bits", [32, 8, 4])
def test_empaquetar(bits):
    g = np.random.default_rng(0)
    for n in (1, 1024, 5003):
        x = (g.normal(size=n) * np.exp(g.normal(size=n))).astype(np.float32)
        b = pq.empaquetar(x, bits)
        y = pq.desempaquetar(b, n, bits)
        assert len(b) == pq.bytes_paquete(n, bits) and y.dtype == np.float32
        assert np.abs(x - y).max() <= np.abs(x).max() * {32: 0, 8: 0.5 / 127, 4: 0.5 / 7}[bits] * 1.001
        assert not np.any(pq.desempaquetar(pq.empaquetar(np.zeros(n, np.float32), bits), n, bits))
    with pytest.raises(ValueError, match="finitos"):
        pq.empaquetar(np.array([1, np.nan]), bits)
    with pytest.raises(ValueError, match="paquete"):
        pq.desempaquetar(b[:-1], n, bits)


def test_a_la_larga_no_se_pierde_nada():
    """Guardando lo que se pierde al redondear, la suma de muchos paquetes de 4 bits es la suma de verdad."""
    g, resto = np.random.default_rng(1), np.zeros(3000, np.float32)
    suma, llega = np.zeros(3000), np.zeros(3000)
    for _ in range(200):
        x = g.normal(0.05, 1, 3000).astype(np.float32)
        d = pq.desempaquetar(pq.empaquetar(x + resto, 4), 3000, 4)
        resto, suma, llega = x + resto - d, suma + x, llega + d
    assert np.abs(suma - llega).max() < 0.5 and np.abs(suma).max() > 10


def test_un_paso_grande_vale_por_varios():
    """Con mucho ruido, un paso con 4 veces más ejercicios avanza como 4 pasos normales: por eso cunde juntar equipos."""
    n, g, avance = 4000, np.random.default_rng(2), {}
    for k in (1, 4):
        a, x = pq.Adam(n), np.zeros(n, np.float32)
        for _ in range(800 // k):
            x = a.paso(x, (0.1 + g.normal(size=(k, n)).mean(0)).astype(np.float32), 1e-3, k)
        avance[k] = (float(-x.mean()), float(x.std()))
    assert avance[1][0] > 0.02 and avance[4][0] == pytest.approx(avance[1][0], rel=0.05) and avance[4][1] == pytest.approx(avance[1][1], rel=0.1)


# --- Pasos ---


def test_reparte_sin_repetir_y_cierra(puesta):
    p = puesta()
    a, b = p.linea("a"), p.linea("b")
    r, s = a.json("POST", "/huecos", {"cuantos": 3}), b.json("POST", "/huecos", {"cuantos": 3})
    assert [h["j"] for h in r["huecos"]] == [0, 1, 2] and [h["j"] for h in s["huecos"]] == [3] and not a.json("POST", "/huecos", {"cuantos": 3})["huecos"]
    aporte(a, r, p.mesa.n)
    assert p.mesa.paso == 0
    aporte(b, s, p.mesa.n)
    assert p.mesa.paso == 1 and p.mesa.base == 4
    x = eq.Anadido(a, p.mesa.conf).de(1)
    assert pq.huella(x) == a.json("GET", "/paso?desde=0")["huella"] == a.json("POST", "/huecos", {"cuantos": 1})["huella"]
    d, = fo.leer_jsonl(p.mesa.dir / "diario.jsonl")
    assert d["ejercicios"] == 4 and d["k"] == 1 and d["lr"] == pytest.approx(1e-4) and set(d["equipos"]) == {"a", "b"}
    assert d["equipos"]["a"]["ejercicios"] == 3 and d["equipos"]["b"]["posiciones"] == 30


def test_por_cambios_o_entero_da_lo_mismo(puesta):
    p = puesta()
    l = p.linea()
    uno, otro = eq.Anadido(l, p.mesa.conf), eq.Anadido(l, p.mesa.conf)
    uno.de(0)
    otro.de(0)
    for k in range(3):
        aporte(l, l.json("POST", "/huecos", {"cuantos": 4}), p.mesa.n, semilla=k)
        uno.de(k + 1)
    nuevo = eq.Anadido(l, p.mesa.conf)
    assert np.array_equal(uno.de(3), nuevo.de(3)) and np.array_equal(otro.de(3), nuevo.de(3)) and otro.bajados < 1.8 * nuevo.bajados  # tres cambios de 8 bits: tres cuartos
    assert np.abs(p.mesa.x - p.mesa.pub).max() < 0.01 * np.abs(p.mesa.x - uno.viejos[0][0]).max()  # el publicado va pegado al exacto


def test_reloj_retraso_y_tarde(puesta):
    """Cierra a su hora con lo que haya; lo de un paso anterior vale; lo muy viejo, no; y nada cuenta dos veces."""
    p = puesta(segundos=0.4, huecos=100, atraso=1)
    a, b = p.linea("a"), p.linea("b")
    r, s = a.json("POST", "/huecos", {"cuantos": 2}), b.json("POST", "/huecos", {"cuantos": 2})
    time.sleep(0.8)
    assert p.mesa.paso == 0  # sin nada que juntar, el paso no se cierra
    aporte(a, r, p.mesa.n)
    assert p.mesa.paso == 1
    aporte(b, s, p.mesa.n)
    with pytest.raises(eq.Rechazado, match="ya están hechos"):
        aporte(b, s, p.mesa.n)
    x = trabajo(b, 1)
    a.json("GET", "/paso?desde=1&espera=3")
    assert p.mesa.paso == 2 and fo.linea(list(fo.leer_jsonl(p.mesa.dir / "diario.jsonl"))[1]["equipos"]).count('"atraso":1') == 1
    aporte(a, trabajo(a, 1), p.mesa.n)
    a.json("GET", "/paso?desde=2&espera=3")
    with pytest.raises(eq.Rechazado, match="tarde"):
        aporte(b, x, p.mesa.n)


def test_quien_se_cae_deja_sus_huecos(puesta):
    p = puesta(silencio=0.3)
    a, b = p.linea("a"), p.linea("b")
    r = a.json("POST", "/huecos", {"cuantos": 4})
    assert not b.json("POST", "/huecos", {"cuantos": 4})["huecos"]
    time.sleep(0.5)
    s = b.json("POST", "/huecos", {"cuantos": 4})
    assert s["huecos"] == r["huecos"] and p.mesa.vivos() == ["b"]
    aporte(b, s, p.mesa.n)
    assert p.mesa.paso == 1
    with pytest.raises(eq.Rechazado, match="409"):  # si vuelve con lo suyo, ya no cuenta
        aporte(a, r, p.mesa.n)


def test_la_mesa_se_apaga_y_sigue(tmp_path):
    """El mismo resultado, bit a bit, que si no se hubiera apagado, y lo que estaba a medias no se pierde."""
    huellas = []
    for corta in (False, True):
        d = tmp_path / str(corta)
        d.mkdir()
        p = Puesta(crear(d))
        l = p.linea("a")
        aporte(l, l.json("POST", "/huecos", {"cuantos": 4}), p.mesa.n)
        r, s = (l.json("POST", "/huecos", {"cuantos": 2}) for _ in range(2))
        aporte(l, r, p.mesa.n)
        if corta:
            puerto = p.puerto
            p.apagar()
            vuelve = threading.Timer(0.5, lambda: q.append(Puesta(d / "e", puerto)))
            q = []
            vuelve.start()
        aporte(l, s, p.mesa.n)  # el equipo no se entera: insiste hasta que la mesa vuelve
        if corta:
            p = q[0]
        assert p.mesa.paso == 2
        huellas.append(l.json("GET", "/paso?desde=0")["huella"])
        p.apagar()
    assert huellas[0] == huellas[1]


def test_no_entra_cualquiera(puesta):
    p = puesta()
    malo = eq.Linea(f"http://127.0.0.1:{p.puerto}", "a", "otra-invitacion-cualquiera", 1)
    with pytest.raises(eq.Rechazado, match="401"):
        malo.json("POST", "/huecos", {"cuantos": 1})
    l = p.linea()
    r = l.json("POST", "/huecos", {"cuantos": 1})
    for mal in ({"huecos": []}, {"posiciones": 10**9}, {"huecos": r["huecos"] * 2}, {"paso": "x"}):
        cab = {"paso": 0, "huecos": r["huecos"], "grupos": 1, "posiciones": 5, "escritas": 1} | mal
        with pytest.raises(eq.Rechazado, match="40[09]"):
            l.pedir("POST", "/aporte", pq.sobre(cab, pq.empaquetar(np.ones(p.mesa.n, np.float32), 8)))
    with pytest.raises(eq.Rechazado, match="400"):
        l.pedir("POST", "/aporte", b"\xff\xff\xff\xffbasura")
    nan = pq.bytes_paquete(p.mesa.n, 8) * b"\xff"
    with pytest.raises(eq.Rechazado, match="finitos"):
        l.pedir("POST", "/aporte", pq.sobre({"paso": 0, "huecos": r["huecos"], "grupos": 1, "posiciones": 5, "escritas": 1}, nan))
    assert p.mesa.aportes == [] and p.linea("b").json("GET", "/estado")["paso"] == 0


def test_no_repite_ejercicios(puesta):
    """Con ocho ejercicios y sin permiso para repetir, se reparten ocho y ni uno más, y al acabarse termina la carrera."""
    p = puesta(huecos=5, repetir="no")
    l, dados = p.linea(), []
    while (r := l.json("POST", "/huecos", {"cuantos": 5}))["huecos"]:
        dados += [h["i"] for h in r["huecos"]]
        aporte(l, r, p.mesa.n)
    assert dados == list(range(8)) and l.json("GET", "/paso?desde=9&espera=5")["fin"] and p.mesa.paso == 2


def test_tasa_por_reloj():
    a = {"lr": 2e-5, "subida": 3, "pasos": 0, "minutos": 45.0, "segundos": 60.0}
    r = [pq.ritmo(p, 60.0 * p, a) for p in range(46)]
    assert r[:3] == pytest.approx([2e-5 / 3, 4e-5 / 3, 2e-5]) and r[3] == pytest.approx(2e-5) and r[24] == pytest.approx(1e-5) and r[45] < 1e-12
    assert all(x >= y for x, y in zip(r[3:], r[4:])) and pq.ritmo(99, 1e9, a) < 1e-12
    # Un equipo solo cierra pasos de 96 s: a la misma hora de reloj, la misma tasa que si los pasos fueran de 60.
    assert pq.ritmo(1, 120.0, a) == pq.ritmo(2, 120.0, a) and pq.ritmo(10, 960.0, a) == pq.ritmo(16, 960.0, a) and pq.ritmo(0, 0.0, a) == r[0]


# --- Tramposos ---


def test_lo_que_se_sale_no_cuenta(puesta):
    """Un aporte con el signo cambiado y diez veces más grande se aparta, y el paso sale como si no estuviera."""
    p = puesta(huecos=4, repasar=0.0)
    ls = [p.linea(n) for n in "abcd"]
    rs = [l.json("POST", "/huecos", {"cuantos": 1}) for l in ls]
    gs = [np.random.default_rng(k).normal(size=p.mesa.n).astype(np.float32) for k in range(4)]
    for k, (l, r) in enumerate(zip(ls, rs)):
        aporte(l, r, p.mesa.n, gs[k] if k < 3 else -10 * gs[k])
    d, = fo.leer_jsonl(p.mesa.dir / "diario.jsonl")
    assert len(d["apartados"]) == 1 and "-d-" in d["apartados"][0] and d["ejercicios"] == 3 and d["posiciones"] == 90
    m = pq.Adam(p.mesa.n)
    g = sum(pq.desempaquetar(pq.empaquetar(x, 8), p.mesa.n, 8) for x in gs[:3]) / np.float32(90)
    g *= np.float32(min(1, 1 / np.linalg.norm(g.astype(np.float64))))
    espero = m.paso(pq.plano_inicial(p.mesa.formas, b"\xab" * 32), g, 1e-4, 0.75)
    assert np.allclose(p.mesa.x, espero, atol=2e-7) and p.mesa.repasos[0]["equipo"] == "d"


def test_lo_grande_se_recorta(puesta):
    """Entre tres y seis veces la mediana cuenta, pero recortado a tres veces, y otro equipo lo repasa."""
    p = puesta(huecos=3, repasar=0.0)
    ls = [p.linea(n) for n in "abc"]
    rs = [l.json("POST", "/huecos", {"cuantos": 1}) for l in ls]
    gs = [np.eye(1, p.mesa.n, k * 5000, dtype=np.float32)[0] for k in range(3)]
    for k, (l, r) in enumerate(zip(ls, rs)):
        aporte(l, r, p.mesa.n, gs[k] * (5 if k == 2 else 1), bits=8)
    d, = fo.leer_jsonl(p.mesa.dir / "diario.jsonl")
    assert not d["apartados"] and len(d["recortados"]) == 1 and d["ejercicios"] == 3 and p.mesa.repasos[0]["equipo"] == "c"
    assert d["norma"] == pytest.approx((1 + 1 + 9) ** 0.5 / 90, rel=1e-3)


def test_uno_solo_no_se_recorta(puesta):
    p = puesta(huecos=1)
    l = p.linea()
    for k in range(3):
        aporte(l, l.json("POST", "/huecos", {"cuantos": 1}), p.mesa.n, np.full(p.mesa.n, 100.0**k, np.float32))
    assert all(not x["apartados"] and not x["recortados"] and x["ejercicios"] == 1 for x in fo.leer_jsonl(p.mesa.dir / "diario.jsonl"))


def test_nadie_pesa_mas_de_la_mitad(puesta):
    p = puesta(huecos=10, repasar=0.0)
    for n, k in (("a", 8), ("b", 1), ("c", 1)):
        l = p.linea(n)
        aporte(l, l.json("POST", "/huecos", {"cuantos": k}), p.mesa.n)
    d, = fo.leer_jsonl(p.mesa.dir / "diario.jsonl")
    assert d["posiciones"] == 120  # 60 de b y c, y 60 de las 240 de a


def repasar(l, ident, g, bits=8, **mas):
    return l.pedir("POST", "/repaso", pq.sobre({"id": ident, "cambiadas": 0.01, "notas_iguales": 1.0} | mas, pq.empaquetar(g, bits)))


def test_repasos_y_desempate(puesta):
    """Si dos equipos distintos no llegan a lo que mandó un tercero, queda fuera; si el que se equivoca es quien repasa, se va él."""
    p = puesta(huecos=1, repasar=1.0, silencio=60.0)
    ls = {n: p.linea(n) for n in "abcd"}
    for l in ls.values():
        l.json("POST", "/latido", {})
    buena = np.random.default_rng(0).normal(size=p.mesa.n).astype(np.float32)
    mentira = np.random.default_rng(9).normal(size=p.mesa.n).astype(np.float32)
    # 1. «a» miente: «b» lo ve, «c» lo confirma.
    aporte(ls["a"], ls["a"].json("POST", "/huecos", {"cuantos": 1}), p.mesa.n, mentira)
    assert ls["a"].json("POST", "/huecos", {"cuantos": 0})["repaso"] is None  # nadie se repasa a sí mismo
    r = ls["b"].json("POST", "/huecos", {"cuantos": 3})
    assert not r["huecos"]  # primero repasa: el trabajo lo pide después, con el añadido de entonces
    r = r["repaso"]
    assert r["paso"] == 0 and ls["c"].json("POST", "/huecos", {"cuantos": 0})["repaso"] is None  # uno cada vez
    repasar(ls["b"], r["id"], buena)
    assert ls["a"].json("POST", "/latido", {}) and ls["c"].json("POST", "/huecos", {"cuantos": 0})["repaso"] == r
    repasar(ls["c"], r["id"], buena)
    with pytest.raises(eq.Rechazado, match="403.*fuera"):
        ls["a"].json("POST", "/huecos", {"cuantos": 1})
    # 2. «b» entrega bien; «c» dice que no cuadra, pero «d» da la razón a «b».
    aporte(ls["b"], ls["b"].json("POST", "/huecos", {"cuantos": 1}), p.mesa.n, buena)
    r = ls["c"].json("POST", "/huecos", {"cuantos": 0})["repaso"]
    repasar(ls["c"], r["id"], mentira)
    repasar(ls["d"], ls["d"].json("POST", "/huecos", {"cuantos": 0})["repaso"]["id"], buena)
    with pytest.raises(eq.Rechazado, match="403"):
        ls["c"].json("POST", "/latido", {})
    assert p.mesa.vivos() == ["b", "d"] and not p.mesa.repasos
    # 3. Las cuentas cuadran, pero las respuestas no son las que tocaban: también es mentira.
    aporte(ls["d"], ls["d"].json("POST", "/huecos", {"cuantos": 1}), p.mesa.n, buena)
    repasar(ls["b"], ls["b"].json("POST", "/huecos", {"cuantos": 0})["repaso"]["id"], buena, cambiadas=0.4)
    assert [x["bien"] for x in fo.leer_jsonl(p.mesa.dir / "repasos.jsonl")] == [False, False, False, True, False]
    assert json.loads((p.mesa.dir / "estado.json").read_text())["equipos"]["a"]["fuera"]


def test_lo_de_quien_miente_se_deshace(puesta):
    """Al echar a un equipo, el añadido queda como si nunca hubiera aportado nada, y los demás llegan a él con el siguiente cambio."""
    p = puesta(huecos=3, ejercicios_base=2, bits_subida=32, bits_bajada=32, repasar=1.0, se_sale=0.0, recorte=0.5)
    ls, n, limpio = {q: p.linea(q) for q in "abm"}, p.mesa.n, pq.Adam(p.mesa.n)
    x, g = pq.plano_inicial(p.mesa.formas, bytes.fromhex("ab" * 32)), {}
    for paso in range(3):
        for q, l in ls.items():
            r = trabajo(l, 1)
            g[q] = np.random.default_rng([paso, ord(q)]).normal(5.0 if q == "m" else 0.0, 1, n).astype(np.float32)
            aporte(l, r, n, g[q], bits=32)
        d = (g["a"] + g["b"]) / np.float32(60)
        x = limpio.paso(x, d * np.float32(min(1, 0.5 / np.linalg.norm(d.astype(np.float64)))), pq.ritmo(paso, 0, p.mesa.a), 1.0)
    sucio = p.mesa.x.copy()
    malo = next(r for r in p.mesa.repasos if r["equipo"] == "m")
    for q in "ab":
        malo["dado"][q] = time.monotonic()
        repasar(ls[q], malo["id"], g["a"], 32)
    assert p.mesa.equipos["m"]["fuera"] and np.linalg.norm(sucio - x) > 0.1 * np.linalg.norm(x - pq.plano_inicial(p.mesa.formas, bytes.fromhex("ab" * 32)))
    assert np.abs(p.mesa.x - x).max() < 1e-6
    for q in "ab":  # el siguiente paso, ya sin él: los demás acaban en el limpio
        aporte(ls[q], trabajo(ls[q], 2 if q == "b" else 1), n, np.zeros(n, np.float32) + 1e-6, bits=32)
    assert p.mesa.paso == 4 and np.abs(eq.Anadido(ls["a"], p.mesa.conf).de(4) - p.mesa.x).max() == 0 and np.linalg.norm(p.mesa.pub - sucio) > 0.1 * np.linalg.norm(sucio - x)


def test_recoger(puesta, tmp_path):
    """Leer los resultados es libre, y se comprueban al llegar. Sin firma no se puede nada más, ni salir de la carpeta."""
    p = puesta(copia_cada=1, pasos_max=2)
    l = p.linea()
    for _ in range(2):
        aporte(l, l.json("POST", "/huecos", {"cuantos": 4}), p.mesa.n)
    m, d = f"http://127.0.0.1:{p.puerto}", tmp_path / "r"
    r = rc.recoger(m, d)
    assert r["fin"] and r["paso"] == 2 and r["huella"] == p.mesa.viejos[2][1]
    assert {"diario.jsonl", "mesa.json", "copias/paso-00002/anadido/adapter_model.safetensors"} <= {f.relative_to(d).as_posix() for f in d.rglob("*")}
    assert len(list((d / "respuestas").iterdir())) == 2 and not (d / "aportes").exists() and not list(d.rglob("*.npy"))
    s = rc.recoger(m, d)
    assert s["ya_estaban"] == r["ficheros"] and s["ficheros"] == 0
    (p.mesa.dir / "enlace").symlink_to(tmp_path / "man.json")
    (p.mesa.dir / ".oculto").write_text("x")
    for mala in ("..%2Fman.json", "%2Fetc%2Fpasswd", "enlace", ".oculto", "estado-0-x.npy", "no-existe", "copias"):
        with pytest.raises(SystemExit, match="404"):
            rc.pedir(m, "/fichero?ruta=" + mala, INV)
    assert INV not in "".join(f.read_text(errors="ignore") for f in d.rglob("*") if f.suffix in (".json", ".jsonl"))
    antes = p.mesa.estado()
    for metodo, ruta in (("GET", "/recogido"), ("POST", "/huecos"), ("POST", "/aporte"), ("POST", "/repaso"), ("POST", "/latido"), ("POST", "/adios"), ("POST", "/fichero")):
        for inv in ("", "otra-cualquiera-que-no-es"):
            cab = rc.firmas.cabeceras(inv, "recoger", metodo, ruta, "1", b"{}") if inv else {}
            with pytest.raises(rc.urllib.error.HTTPError) as e:
                rc.urllib.request.urlopen(rc.urllib.request.Request(m + ruta, b"{}" if metodo == "POST" else None, cab, method=metodo), timeout=5)
            assert e.value.code == 401, ruta
    assert p.mesa.estado() == antes and not (p.mesa.dir / "recogido").exists()
    rc.recoger(m, d, INV, acabar=True)
    assert (p.mesa.dir / "recogido").exists()


def test_limite_de_ritmo():
    r = ventana.Ritmo(3, 0.3)
    assert [r.deja("a") for _ in range(4)] == [True] * 3 + [False] and r.deja("b")
    time.sleep(0.35)
    assert r.deja("a")


def test_resumen_en_el_registro(tmp_path):
    """Lo importante cabe en el registro y se vuelve a leer igual, aunque haya otras líneas en medio."""
    fo.guardar_json(tmp_path / "primera.json", {"escribir": {"fichas_por_segundo": 2100}})
    fo.guardar_json(tmp_path / "copias" / "x" / "metodo.json", {"metodo": "aprender"})
    fo.guardar_jsonl(tmp_path / "diario.jsonl", [{"paso": i, "huella": f"{i:064x}"} for i in range(45)])
    fo.guardar_jsonl(tmp_path / "copias" / "x" / "examen-e" / "lote-0.jsonl",
                     [{"q": f"p{i}", "a": 0, "texto": "z" * 500, "laxo": i % 3 == 0, "estricto": False, "fin": "eog", "fichas": i} for i in range(1600)])
    fo.guardar_jsonl(tmp_path / "respuestas" / "r.jsonl", [{"no": "va"}])
    (tmp_path / "enorme.jsonl").write_text("".join(json.dumps({"n": np.random.default_rng(i).bytes(60000).hex()}) + "\n" for i in range(12)))
    ls = rs.lineas(rs.juntar(tmp_path))
    assert len(ls) <= rs.LINEAS and max(map(len, ls)) <= 450 and len(f"RESUMEN {rs.LINEAS}/{rs.LINEAS} ") + rs.LETRAS <= 450
    x = rs.leer("arranca\nRESUMEN 1/2 viejo\n" + "\n".join(f"2026-12-29 {l}\n[3 s] otra cosa" for l in ls))
    assert x["primera.json"]["escribir"]["fichas_por_segundo"] == 2100 and len(x["diario.jsonl"]) == 45 and x["no_cabe"] == ["enorme.jsonl"]
    assert x["copias/x/examen-e/lote-0.jsonl"][3] == ["p3", 0, 1, 0, "eog", 3] and "respuestas/r.jsonl" not in x
    with pytest.raises(SystemExit, match="entero"):
        rs.leer("\n".join(ls[:-1]))
    # Lo que pasó de verdad: líneas de 4.000 letras que el registro cortó a 500. Se dice, y si antes hubo uno bueno se usa ese.
    t = "".join(l.split(" ", 2)[2] for l in ls)
    viejas = [f"RESUMEN {i // 4000 + 1}/{-(-len(t) // 4000)} {t[i:i + 4000]}"[:500] for i in range(0, len(t), 4000)]
    with pytest.raises(SystemExit, match="ha cortado las líneas: la 1 trae 48"):
        rs.leer("\n".join(viejas))
    assert rs.leer("\n".join([*ls, *viejas])) == x
    with pytest.raises(SystemExit, match="ningún resumen"):
        rs.leer("nada")


def test_al_acabar_no_se_queda_nadie_repasando(puesta):
    """Si la carrera acaba mientras un equipo repasa a otro, la mesa contesta enseguida que ya no hace falta."""
    p = puesta(huecos=2, repasar=1.0, pasos_max=2)
    a, b, repasos = p.linea("a"), p.linea("b"), []
    for _ in range(2):
        for l in (a, b):
            aporte(l, trabajo(l, 1, repasos), p.mesa.n)
    pendiente = repasos[-1]
    assert p.mesa.fin
    t = time.monotonic()
    with pytest.raises(eq.Rechazado, match="404"):
        a.json("GET", f"/respuestas?id={pendiente}")
    with pytest.raises(eq.Rechazado, match="409"):
        a.pedir("POST", "/repaso", pq.sobre({"id": pendiente, "cambiadas": 0.0, "notas_iguales": 1.0}, b""))
    assert time.monotonic() - t < 2


def test_un_aporte_que_llega_cambiado_se_manda_otra_vez(puesta, monkeypatch):
    """Lo que pasó el 30-12-2026: 30 MB que cruzaron medio continente llegaron con algo cambiado, y se perdió el trabajo de una vuelta."""
    p = puesta(segundos=60, huecos=100)
    l, bien, veces = p.linea(), firmas.vale, []
    r = l.json("POST", "/huecos", {"cuantos": 2})

    def vale(*a):
        veces.append(a[3])
        return bien(*a) and veces.count(a[3]) > 1
    monkeypatch.setattr(firmas, "vale", vale)
    aporte(l, r, p.mesa.n)
    assert len(p.mesa.aportes) == 1 and len(veces) == 2
    monkeypatch.setattr(firmas, "vale", lambda *_: False)
    t = time.monotonic()
    with pytest.raises(eq.Rechazado, match="401"):  # si nunca vale, no se insiste
        l.json("POST", "/huecos", {"cuantos": 1})
    assert time.monotonic() - t < 4


def test_lo_grande_llega_aunque_la_linea_sea_lenta(puesta, monkeypatch):
    """Lo que pasó el 30-12-2026: por una línea de 0,7 MB/s, los 122 MB del añadido no cabían en los dos minutos que la mesa daba a cada envío, y el equipo se fue."""
    p, grande = puesta(), bytes(40 << 20)
    monkeypatch.setattr(p.web.RequestHandlerClass, "timeout", 0.6)
    monkeypatch.setattr(p.mesa, "leer", lambda *_: grande)
    with urllib.request.urlopen(f"http://127.0.0.1:{p.puerto}/anadido", timeout=20) as r:
        n = 0
        while b := r.read(1 << 20):
            n += len(b)
            time.sleep(0.04)
    assert n == len(grande)


def test_el_de_partida_no_se_baja(puesta):
    p = puesta(huecos=2)
    l = p.linea()
    a, r = eq.Anadido(l, p.mesa.conf), l.json("POST", "/huecos", {"cuantos": 2})
    assert np.array_equal(a.de(0, r["huella"]), p.mesa.pub) and not a.bajados
    aporte(l, r, p.mesa.n)
    assert np.array_equal(a.de(1), p.mesa.pub) and 0 < a.bajados < 1.5 * p.mesa.n + 500  # solo el cambio, a un byte por número


def test_se_acaba_el_tiempo(puesta):
    p = puesta(segundos=0.2, huecos=100, minutos=0.01)
    l = p.linea()
    t = time.monotonic()
    while not (r := l.json("POST", "/huecos", {"cuantos": 1}))["fin"]:
        aporte(l, r, p.mesa.n)
        time.sleep(0.05)
        assert time.monotonic() - t < 5
    assert 0.5 < p.mesa.usados < 1.5 and list((p.mesa.dir / "copias").iterdir()) and l.json("GET", "/paso?desde=99&espera=9")["fin"]


def test_se_acaba_el_tiempo_con_la_ultima_vuelta_a_medias(puesta):
    """Lo que pasó el 30-12-2026: el reloj llegó al final sin nada por sumar, y la carrera acabó sin dejar su añadido."""
    p = puesta(segundos=0.2, huecos=100, minutos=0.02)
    l = p.linea()
    aporte(l, l.json("POST", "/huecos", {"cuantos": 2}), p.mesa.n)
    t = time.monotonic()
    while not l.json("POST", "/huecos", {"cuantos": 1})["fin"]:  # sigue escribiendo, y nunca llega a tiempo
        time.sleep(0.05)
        assert time.monotonic() - t < 5
    m, (copia,) = p.mesa, (p.mesa.dir / "copias").iterdir()
    igual = pq.guardar_copia(m.pub, m.formas, m.dir / "otra", m.conf["origen"], m.a["r"], 2 * m.a["r"])
    assert m.paso == 1 and copia.name == "paso-00001" and hashlib.sha256((copia / "anadido" / "adapter_model.safetensors").read_bytes()).hexdigest() == igual
    assert len(list((m.dir / "respuestas").glob("*.json"))) == 1 and not list((m.dir / "aportes").glob("*.sobre")) and json.loads((m.dir / "estado.json").read_text())["fin"]
    # Y si aun así faltara, se saca del estado. Una de un paso anterior no vale.
    (m.dir / "copias" / "paso-00001").rename(m.dir / "copias" / "paso-00000")
    x = final.ultima(m.dir)
    assert x.name == "paso-00001" and hashlib.sha256((x / "anadido" / "adapter_model.safetensors").read_bytes()).hexdigest() == igual


def test_uno_de_cada_tantos_de_cada_equipo_y_sin_decir_cual(puesta):
    """Con `repasar_cada`, a nadie le toca de menos por mala suerte, y desde fuera no se sabe qué aporte se va a mirar."""
    p = puesta(huecos=1, repasar=0.0, repasar_cada=5)
    m, g = p.mesa, np.ones(p.mesa.n, np.float32)
    for q in "ab":
        m._equipo(q)
    cuales = []
    for i in range(50):
        antes = len(m.repasos)
        m._quiza_repasar({"cab": {"equipo": "a", "paso": 0}, "g": g, "raro": False, "archivo": f"x{i}"})
        cuales.append(len(m.repasos) > antes)
    assert all(sum(cuales[i:i + 5]) == 1 for i in range(0, 50, 5)) and len({tuple(cuales[i:i + 5]) for i in range(0, 50, 5)}) > 1
    assert not {"van", "toca", "sorteos"} & set(json.dumps(m.estado()).replace('"', " ").split())
    p.apagar()


def test_no_se_admite_decir_mas_de_lo_que_cabe(puesta):
    """Un número enorme en la cabecera dejaba a la mesa sin poder guardar su estado."""
    p = puesta(huecos=2, repasar=0.0)
    l = p.linea("a")
    r = l.json("POST", "/huecos", {"cuantos": 2})
    g = pq.empaquetar(np.ones(p.mesa.n, np.float32), 8)
    base = {"paso": 0, "huecos": r["huecos"], "posiciones": 10, "escritas": 10, "grupos": 1, "bien": 1, "hechas": 16, "cortadas": 0}
    for mal in ({"escritas": 10**4000}, {"escritas": 10**9}, {"grupos": 3}, {"bien": 17}, {"hechas": -1}, {"posiciones": True}):
        with pytest.raises(eq.Rechazado) as e:
            l.pedir("POST", "/aporte", pq.sobre(base | mal, g))
        assert e.value.codigo == 400, mal
    l.pedir("POST", "/aporte", pq.sobre(base, g))
    p.apagar()


def test_al_echar_al_segundo_no_vuelve_lo_del_primero(puesta):
    """Con dos tramposos echados en momentos distintos, lo de los dos queda fuera. Antes, deshacer al segundo devolvía lo del primero."""
    p = puesta(huecos=4, ejercicios_base=2, bits_subida=32, bits_bajada=32, repasar=0.0, se_sale=0.0, recorte=0.5)
    ls, n, limpio = {q: p.linea(q) for q in "abmz"}, p.mesa.n, pq.Adam(p.mesa.n)
    x = pq.plano_inicial(p.mesa.formas, bytes.fromhex("ab" * 32))
    for paso in range(3):
        g = {}
        for q, l in ls.items():
            r = trabajo(l, 1)
            g[q] = np.random.default_rng([paso, ord(q)]).normal(5.0 if q in "mz" else 0.0, 1, n).astype(np.float32)
            aporte(l, r, n, g[q], bits=32)
        d = (g["a"] + g["b"]) / np.float32(60)
        x = limpio.paso(x, d * np.float32(min(1, 0.5 / np.linalg.norm(d.astype(np.float64)))), pq.ritmo(paso, 0, p.mesa.a), 1.0)
    for q in "mz":
        p.mesa.equipos[q]["fuera"] = "prueba"
        p.mesa._deshacer(q)
    assert np.abs(p.mesa.x - x).max() < 1e-6
