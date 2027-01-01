"""El enjambre entero con el modelo minúsculo de las pruebas: mismas cuentas que con un solo equipo, y procesos que entran, se apagan y mienten."""

import json
import os
import signal
import socket
import subprocess
import sys
import threading
import time
from pathlib import Path

import numpy as np
import pytest

import diminuto as di
from enjambre import aprender as ap
from enjambre import equipo as eq
from enjambre import paquetes as pq
from entrenar import formatos as fo
from entrenar import grpo
from entrenar import modelo as mo
from entrenar import ruido as ru
from entrenar.plantilla import Plantilla

import test_mesa as tm
from conftest import MEJORA

AZAR = "ab" * 32
CORTAS = di.MANIFIESTO | {"fin": [1, 106, *range(330, 430)], "modelo": di.MANIFIESTO["modelo"] | {"origen": "solo-pruebas"}}
AJ = {"segundos": 0.0, "lr": 3e-3, "subida": 2, "pasos": 0, "max_fichas": 24, "kl": 0.04, "kl_cada": 1, "repetir": "si"}


@pytest.fixture(scope="module")
def base(tmp_path_factory):
    d = tmp_path_factory.mktemp("base")
    di.crear(d / "base", conf=di.config_qwen35(vocab=di.VOCAB, capas=4))
    fo.guardar_json(d / "man.json", CORTAS)
    fo.guardar_jsonl(d / "banco.jsonl", [di.ejercicio(i) for i in range(6)])
    fo.guardar_jsonl(d / "lista.jsonl", [{"e": di.ejercicio(i)["id"]} for i in range(6)])
    return d


def mesa(base, d, **aj):
    c = d / "e"
    tm.ms.crear(c, json.loads((base / "base" / "config.json").read_text()), base / "man.json", [base / "banco.jsonl"], base / "lista.jsonl", AZAR, **AJ | aj)
    return tm.Puesta(c)


def taller(base, conf, clase=ap.Taller, tipo="f32"):
    t = clase(base / "base", conf, CORTAS, conf["manifiesto"], fo.leer_banco(base / "banco.jsonl"), tipo=tipo, aparato="cpu", corrector="diminuto:corregir_bajas",
              texto=di.Letras.texto, fichas=di.Letras.fichas)
    t.a_la_vez = 1024
    return t


def equipos(base, p, nombres, lote, clases=None, tipo="f32"):
    """Varios equipos en hilos de este mismo proceso, hasta que la mesa acaba."""
    es = [eq.Equipo(p.linea(n, 30), p.mesa.conf, taller(base, p.mesa.conf, (clases or {}).get(n, ap.Taller), tipo), lote, avisar=lambda t: None) for n in nombres]
    rs, hs = {}, [threading.Thread(target=lambda e=e: rs.__setitem__(e.linea.nombre, e.trabajar())) for e in es]
    for h in hs:
        h.start()
    for h in hs:
        h.join(100)
    assert len(rs) == len(es)
    return rs


def acaba_cuando(p, pasa) -> None:
    """La carrera acaba un paso después de que pase eso, y no a un número fijo de pasos: cuántos repasos da tiempo a hacer en cada uno depende de la máquina, y de si los equipos van a la par."""
    def mira():
        while not p.mesa.fin and not pasa(p.mesa.equipos):
            time.sleep(0.02)
        with p.mesa.ojo:
            p.mesa.a["pasos_max"] = p.mesa.paso + 1
    threading.Thread(target=mira, daemon=True).start()


def test_partida_y_copia(base, tmp_path):
    """La mesa, sin PyTorch, saca el mismo añadido de partida y guarda los mismos bytes que el entrenador."""
    p = mesa(base, tmp_path, pasos_max=1)
    p.apagar()
    t = taller(base, p.mesa.conf)
    assert ap.igual_que_la_mesa(t, p.mesa.conf)
    x = np.random.default_rng(0).normal(size=p.mesa.n).astype(np.float32)
    t.poner(x)
    assert np.array_equal(ap.plano_de(t), x)
    a = mo.guardar_anadido(mo.parametros(t.m), tmp_path / "a", "solo-pruebas")
    assert a == pq.guardar_copia(x, p.mesa.formas, tmp_path / "b", "solo-pruebas", 16, 32)
    assert all((tmp_path / "a" / f).read_bytes() == (tmp_path / "b" / f).read_bytes() for f in ("adapter_model.safetensors", "adapter_config.json"))


def test_un_equipo_hace_lo_mismo_que_grpo(base, tmp_path):
    """Con un equipo y sin redondear, paso a paso, las mismas respuestas y el mismo añadido que `entrenar/grpo.py`."""
    pasos, por = 5, 3
    p = mesa(base, tmp_path, huecos=por, ejercicios_base=por, pasos_max=pasos, pasos=pasos, bits_subida=32, bits_bajada=32, se_sale=0.0)
    equipos(base, p, ["solo"], por)
    p.apagar()
    m = mo.cargar_base(base / "base", "f32")
    sal, azar, banco = mo.Salida(m), bytes.fromhex(AZAR), fo.leer_banco(base / "banco.jsonl")
    m = mo.poner_anadido(m, "todo", azar)
    pl, mu = Plantilla(CORTAS, di.Letras.fichas), ru.Muestreo.de_manifiesto(CORTAS)
    diario, _ = grpo.entrenar(m, sal, banco, grpo.orden_ejercicios(banco, azar, pasos * por), {i: pl.entrada(e) for i, e in banco.items()}, di.Letras.texto,
                              di.corregir_bajas, p.mesa.conf["manifiesto"], azar, mu, CORTAS, "cpu", pasos=pasos, ejercicios=por, respuestas=8, subida=2,
                              max_fichas=24, lr=3e-3, maximo=1024, aviso=lambda s: None)
    suyo = np.concatenate([x.detach().numpy().reshape(-1) for x in mo.parametros(m).values()])
    mio = list(fo.leer_jsonl(p.mesa.dir / "diario.jsonl"))
    assert [x["posiciones"] for x in mio] == [x["posiciones"] for x in diario] and sum(x["grupos_utiles"] for x in diario) > 0
    assert [x["aciertos"] for x in mio] == [round(x["aciertos"], 4) for x in diario] and [x["lr"] for x in mio] == pytest.approx([x["lr"] for x in diario])
    movido, dif = np.linalg.norm(suyo - pq.plano_inicial(p.mesa.formas, azar)), np.linalg.norm(p.mesa.pub - suyo)
    print("diferencia con grpo.py, en tanto por uno de lo aprendido:", dif / movido)
    assert dif < 1e-3 * movido


def test_tres_equipos_como_uno(base, tmp_path):
    """Los mismos huecos repartidos entre tres dan el mismo paso que con uno solo; con 8 bits, el gradiente juntado es casi igual."""
    z = {}
    for n, bits in ((1, 32), (3, 32), (3, 8)):
        d = tmp_path / f"{n}-{bits}"
        d.mkdir()
        p = mesa(base, d, huecos=6, ejercicios_base=6, pasos_max=1, repasar=0.0, se_sale=0.0, bits_subida=bits, bits_bajada=bits)
        dado = {q: p.linea(q).json("POST", "/huecos", {"cuantos": 6 // n}) for q in "abc"[:n]}  # por turnos, para que ninguno se lleve lo de otro
        for q, r in dado.items():
            t = taller(base, p.mesa.conf)
            t.poner(eq.Anadido(p.linea(q), p.mesa.conf).de(0, r["huella"]))
            cab, g = t.resolver(0, r["huecos"])
            p.linea(q).pedir("POST", "/aporte", pq.sobre(cab, pq.empaquetar(g, bits) if g is not None else b""))
        p.apagar()
        x, = fo.leer_jsonl(p.mesa.dir / "diario.jsonl")
        assert x["ejercicios"] == 6 and set(x["equipos"]) == set("abc"[:n])
        z[n, bits] = p.mesa.opt.m.astype(np.float64), p.mesa.pub - pq.plano_inicial(p.mesa.formas, bytes.fromhex(AZAR)), (x["posiciones"], x["aciertos"])
    parecido = lambda a, b: float(a @ b / np.linalg.norm(a) / np.linalg.norm(b))
    (g, c, d), (g3, c3, d3), (g8, _, d8) = z.values()
    print("coseno de los gradientes", parecido(g, g3), parecido(g, g8), "del cambio", parecido(c, c3))
    assert d == d3 == d8 and parecido(g, g3) > 0.99999 and parecido(c, c3) > 0.999 and parecido(g, g8) > 0.999


def test_una_ficha_que_no_existe_no_tumba_a_quien_repasa(base, tmp_path):
    """Un aporte puede traer cualquier número. Buscar una ficha que el modelo no tiene hace caer el programa, y con él la tarjeta: se mira antes, y se dice que no cuadra."""
    p = mesa(base, tmp_path, huecos=4, pasos_max=1)
    p.apagar()
    t = taller(base, p.mesa.conf)
    cab, _ = t.resolver(0, [{"j": j, "i": j} for j in range(4)])
    assert t.repasar(json.loads(json.dumps(cab)))[0]["notas_iguales"] == 1.0
    for pone in (lambda g, i: g["r"][0]["f"].__setitem__(slice(None), [i]), lambda g, i: g["r"][0].update(z=i), lambda g, i: g.update(o={"0": [i]})):
        for i in (t.hay_fichas, (1 << 31) - 1):
            malo = json.loads(json.dumps(cab))
            pone(malo["respuestas"][0], i)
            assert t.repasar(malo) == ({"cambiadas": 1.0, "notas_iguales": 0.0}, None)


def test_mentiroso_y_repaso_de_verdad(base, tmp_path):
    """Con repasos rehechos por otros equipos: quien entrega respuestas inventadas queda fuera, y los honrados cuadran entre sí."""
    class Inventa(ap.Taller):
        def notas(self, e, ys):
            for k, y in enumerate(ys):
                y["f"], y["x"] = [10 + (7 * k + t) % 90 for t in range(12)], "eog"
            return super().notas(e, ys)

    p = mesa(base, tmp_path, huecos=6, ejercicios_base=6, pasos_max=40, repasar=1.0, equipos_al_empezar=3)
    # Para echarlo hace falta que un tercero desempate; y para ver que los honrados cuadran, que se hayan repasado los dos.
    acaba_cuando(p, lambda q: q.get("m", {}).get("fuera") and all(q.get(n, {}).get("buenos") for n in "ab"))
    rs = equipos(base, p, "abm", 2, {"m": Inventa})
    p.apagar()
    r = list(fo.leer_jsonl(p.mesa.dir / "repasos.jsonl"))
    print([(x["de"], x["por"], x["bien"], x["coseno"], x["cambiadas"]) for x in r])
    assert rs["m"]["fuera"] and not rs["a"]["fuera"] and not rs["b"]["fuera"]
    honrados = [x for x in r if x["de"] != "m" and x["por"] != "m"]
    assert honrados and all(x["bien"] and x["coseno"] > 0.995 and x["cambiadas"] < 0.02 for x in honrados)
    assert all(not x["bien"] and x["cambiadas"] > 0.2 for x in r if x["de"] == "m")


def test_castigo_por_partes(base, tmp_path):
    """El castigo medido en una de cada cuatro respuestas, por cuatro, es de media el de todas."""
    p = mesa(base, tmp_path, pasos_max=1)
    p.apagar()
    t = taller(base, p.mesa.conf)
    x = pq.plano_inicial(p.mesa.formas, bytes.fromhex(AZAR))
    t.poner(x + np.random.default_rng(0).normal(0, 0.02, len(x)).astype(np.float32))
    filas = [{"e": "solo-pruebas/0", "t": (0, fo.CERO, j), "a": a, "x": t.entradas["solo-pruebas/0"], "y": [20 + j, 30 + a, 40], "fin": True, "semilla": 8 * j + a, "ventaja": 0.0}
             for j in range(4) for a in range(8)]
    g, z = t.gradiente(filas)
    t.a["kl_cada"], trozos = 4, []
    for d in range(4):
        trozos.append(t.gradiente([f | {"t": (0, fo.CERO, f["t"][2] + d)} for f in filas])[0])
    media = sum(trozos) / 4
    assert z["kl"] > 0 and np.linalg.norm(media - g) < 1e-4 * np.linalg.norm(g) < np.linalg.norm(trozos[0] - g)


def test_varios_equipos_aprenden(base, tmp_path):
    """Por reloj, dos equipos a la vez: los aciertos suben y los dos acaban con el añadido de la mesa."""
    p = mesa(base, tmp_path, segundos=2.0, huecos=500, ejercicios_base=6, k_max=2.0, pasos_max=12, equipos_al_empezar=2)
    rs = equipos(base, p, "ab", 3)
    p.apagar()
    ds = list(fo.leer_jsonl(p.mesa.dir / "diario.jsonl"))
    ini, fin = (sum(x["aciertos"] for x in z) / 3 for z in (ds[:3], ds[-3:]))
    print("aciertos", round(ini, 3), "->", round(fin, 3), [x["ejercicios"] for x in ds], rs)
    assert 1 - fin < (1 - ini) / 2 and max(x["k"] for x in ds) > 1  # la mitad de fallos, como poco: el primer paso ya enseña, y según lo cargada que esté la máquina empieza entre 0,57 y 0,63


# --- Procesos de verdad ---


def con_vocabulario(b: Path, salto=0) -> None:
    """Un vocabulario de una letra por ficha, para que el programa entero pueda leer y escribir sin el de un modelo de verdad."""
    from tokenizers import Regex, Tokenizer, decoders, models, pre_tokenizers
    t = Tokenizer(models.WordLevel({"\n" if i == 10 else chr(i - salto) if 32 <= i - salto < 127 else chr(0xE000 + i): i for i in range(di.VOCAB)}, "\n"))
    t.pre_tokenizer, t.decoder = pre_tokenizers.Split(Regex(r"[\s\S]"), "isolated"), decoders.Fuse()
    t.save(str(b / "tokenizer.json"))


def test_procesos_que_entran_se_apagan_y_vuelven(tmp_path):
    """Mesa y equipos en procesos distintos. Uno entra a mitad, a otro se le corta la luz y la mesa se apaga y vuelve."""
    d = tmp_path
    con_vocabulario(di.crear(d / "base", conf=di.config_qwen35(vocab=di.VOCAB, capas=4)))
    man = CORTAS | {"plantilla": CORTAS["plantilla"] | {"sistema": "", "usuario": "", "asistente": "="}, "fin": [1, 106, *range(330, 390)]}
    fo.guardar_json(d / "man.json", man)
    fo.guardar_jsonl(d / "banco.jsonl", [di.ejercicio(i) for i in range(6)])
    fo.guardar_jsonl(d / "lista.jsonl", [{"e": di.ejercicio(i)["id"]} for i in range(6)])
    tm.ms.crear(d / "e", json.loads((d / "base" / "config.json").read_text()), d / "man.json", [d / "banco.jsonl"], d / "lista.jsonl", AZAR,
                **AJ | {"segundos": 1.5, "huecos": 500, "ejercicios_base": 4, "pasos_max": 2000, "equipos_al_empezar": 2, "silencio": 12.0, "repasar": 0.3})
    amb = os.environ | {"ENJAMBRE_INVITACION": tm.INV, "OMP_NUM_THREADS": "1", "PYTHONPATH": str(Path(di.__file__).parent), "PYTHONDONTWRITEBYTECODE": "1"}
    ps = {}
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        puerto = s.getsockname()[1]

    def lanza(nombre, *orden):
        ps[nombre] = subprocess.Popen([sys.executable, "-u", "-m", *orden], cwd=MEJORA, env=amb, stdout=open(d / f"{nombre}.txt", "a"), stderr=subprocess.STDOUT)

    abre_mesa = lambda: lanza("mesa", "enjambre.mesa", "servir", "--carpeta", str(d / "e"), "--puerto", str(puerto))
    entra = lambda n: lanza(n, "enjambre.equipo", "--mesa", f"http://127.0.0.1:{puerto}", "--nombre", n, "--base", str(d / "base"), "--trabajo", str(d / n), "--filas", "16", "--lote", "2",
                            "--maximo", "4", "--tipo", "f32", "--cpu", "--corrector", "diminuto:corregir_a_suertes")
    mira = eq.Linea(f"http://127.0.0.1:{puerto}", "mira", tm.INV, 60)

    def hasta(f, que):
        t = time.monotonic()
        while not f(e := mira.json("GET", "/estado")):
            assert time.monotonic() - t < 200, (que, e, {n: (d / f"{n}.txt").read_text()[-700:] for n in ps})
            time.sleep(0.2)
        return e
    try:
        abre_mesa()
        entra("uno")
        entra("dos")
        hasta(lambda e: e["paso"] >= 2, "arrancan dos")
        entra("tres")
        hasta(lambda e: e["equipos"].get("tres", {}).get("aportes", 0) >= 1, "entra otro a mitad")
        ps["dos"].send_signal(signal.SIGKILL)
        antes = hasta(lambda e: "dos" not in e["vivos"], "se nota que uno se ha apagado")
        ps["mesa"].send_signal(signal.SIGKILL)
        ps["mesa"].wait()
        abre_mesa()
        ya = hasta(lambda e: e["paso"] > antes["paso"] + 1, "la mesa vuelve y se sigue")
        fin = hasta(lambda e: all(e["equipos"][n]["aportes"] > ya["equipos"][n]["aportes"] for n in ("uno", "tres")), "los que quedan siguen aportando")
        for n in ("uno", "tres"):  # y estos se van por las buenas
            ps[n].send_signal(signal.SIGTERM)
        assert ps["uno"].wait(100) == 0 and ps["tres"].wait(100) == 0
    finally:
        for p in ps.values():
            p.kill()
    ds = list(fo.leer_jsonl(d / "e" / "diario.jsonl"))
    quienes = [set(x["equipos"]) for x in ds]
    print([("+".join(sorted(x["equipos"])), x["ejercicios"], round(x["segundos"], 1)) for x in ds], fin["equipos"])
    assert [x["paso"] for x in ds] == list(range(len(ds))) and len({x["huella"] for x in ds}) > len(ds) / 2 and not any(q["fuera"] for q in fin["equipos"].values())
    assert {"uno", "dos"} <= set.union(*quienes) and "tres" not in set.union(*quienes[:2]) and "dos" not in set.union(*quienes[antes["paso"] + 1:])
    for n in ("uno", "tres"):
        t = (d / f"{n}.txt").read_text()
        assert "fin: " in t and "no es el de la mesa" not in t
