"""El modelo grande en el enjambre, entero, con uno minúsculo y un vLLM de mentira: escribe un programa, aprende otro y un tercero lo repasa."""

import json
import sys
import threading
from pathlib import Path

import numpy as np
import pytest

pytest.importorskip("transformers")
sys.path.insert(0, str(Path(__file__).resolve().parent / "falso"))

import diminuto as di
import enano_moe
import test_mesa as tm
from abierto.escribir import Peticion
from enjambre import aprender as ap
from enjambre import aprender_grande as ag
from enjambre import equipo as eq
from enjambre import mentiroso
from entrenar import formatos as fo

AZAR = "ab" * 32
MAN = di.MANIFIESTO | {"fin": [1, 106, *range(330, 380)], "modelo": di.MANIFIESTO["modelo"] | {"origen": "solo-pruebas"}}
AJ = {"segundos": 0.0, "lr": 3e-3, "subida": 2, "pasos": 0, "max_fichas": 20, "kl": 0.04, "kl_cada": 2, "repetir": "si", "objetivo": "escrita", "cambiadas_max": 0.35}


@pytest.fixture(scope="module")
def base(tmp_path_factory):
    d = tmp_path_factory.mktemp("base")
    enano_moe.fabricar(d / "base", vocab=di.VOCAB)
    fo.guardar_json(d / "man.json", MAN)
    fo.guardar_jsonl(d / "banco.jsonl", [di.ejercicio(i) for i in range(6)])
    fo.guardar_jsonl(d / "lista.jsonl", [{"e": di.ejercicio(i)["id"]} for i in range(6)])
    return d


def mesa(base, d, **aj):
    tm.ms.crear(d / "e", json.loads((base / "base" / "config.json").read_text()), base / "man.json", [base / "banco.jsonl"], base / "lista.jsonl", AZAR, **AJ | aj)
    return tm.Puesta(d / "e")


def taller(base, conf, clase=ag.TallerGrande):
    return clase(base / "base", conf, MAN, conf["manifiesto"], fo.leer_banco(base / "banco.jsonl"), aparato="cpu", corrector="diminuto:corregir_a_suertes",
                 texto=di.Letras.texto, fichas=di.Letras.fichas, filas=16)


def test_escribir_y_aprender_casan(base, tmp_path):
    """Lo que sale de escribir con un añadido puesto lo reconoce quien aprende; sin él, no."""
    p = mesa(base, tmp_path, pasos_max=1)
    p.apagar()
    t = taller(base, p.mesa.conf)
    assert ap.igual_que_la_mesa(t, p.mesa.conf) and t.esc.dormido
    x = ap.plano_de(t) + np.random.default_rng(0).normal(0, 0.05, p.mesa.n).astype(np.float32)
    t.poner(x)
    huecos = [{"j": j, "i": j} for j in range(4)]
    cab, g = t.resolver(0, huecos)
    assert t.esc.dormido and cab["grupos"] and np.linalg.norm(g) > 0 and "o" not in cab["respuestas"][0]
    assert cab["cambiadas"] < 0.02, cab["cambiadas"]
    assert all(y["x"] != "eog" or y["z"] in MAN["fin"] for q in cab["respuestas"] for y in q["r"])
    r, h = t.repasar(json.loads(json.dumps(cab)))
    assert r["notas_iguales"] == 1.0 and r["cambiadas"] == cab["cambiadas"] and np.array_equal(g, h)
    t.poner(ap.plano_de(t) * 0)
    r, _ = t.repasar(cab)
    assert r["cambiadas"] > 0.2, r


def test_un_enunciado_sin_azar_es_repetible_y_el_de_partida_no_lleva_anadido(base, tmp_path):
    p = mesa(base, tmp_path, pasos_max=1)
    p.apagar()
    t = taller(base, p.mesa.conf)
    ps = [Peticion(t.entradas[e], 7, azar=False) for e in t.ids]
    t.esc.poner(None)
    a = t.esc.escribir(ps)
    t.poner(ap.plano_de(t) + np.random.default_rng(1).normal(0, 0.08, p.mesa.n).astype(np.float32))
    t.esc.poner(t.ps)
    b = t.esc.escribir(ps)
    t.esc.poner(None)
    assert t.esc.escribir(ps) == a != b


def test_dos_honrados_y_un_tramposo(base, tmp_path):
    """El de siempre (mentiroso.py), con el taller grande: se le descubre, se deshace lo suyo y a los honrados no se les acusa."""
    p = mesa(base, tmp_path, huecos=6, ejercicios_base=6, pasos_max=5, repasar=1.0, equipos_al_empezar=3)
    clases = {"m": mentiroso.mentir(ag.TallerGrande)}
    es = [eq.Equipo(p.linea(n, 30), p.mesa.conf, taller(base, p.mesa.conf, clases.get(n, ag.TallerGrande)), 2, avisar=lambda t: None) for n in "abm"]
    rs, hs = {}, [threading.Thread(target=lambda e=e: rs.__setitem__(e.linea.nombre, e.trabajar())) for e in es]
    for h in hs:
        h.start()
    for h in hs:
        h.join(100)
    p.apagar()
    r = list(fo.leer_jsonl(p.mesa.dir / "repasos.jsonl"))
    print([(x["de"], x["por"], x["bien"], x["coseno"], x["cambiadas"]) for x in r])
    assert rs["m"]["fuera"] and not rs["a"]["fuera"] and not rs["b"]["fuera"]
    honrados = [x for x in r if x["de"] != "m" and x["por"] != "m"]
    assert honrados and all(x["bien"] and x["coseno"] > 0.99 for x in honrados)
    assert any(json.loads(l)["que"] == "deshecho" for l in (p.mesa.dir / "sucesos.jsonl").read_text().splitlines())


def test_elige_el_taller_por_el_modelo(base):
    assert ag.para(json.loads((base / "base" / "config.json").read_text())) is ag.TallerGrande
    assert ag.para(di.config_qwen35(vocab=di.VOCAB, capas=4)) is ap.Taller


def test_la_primera_medida_y_rehacerla(base, tmp_path, monkeypatch):
    """El guion que se paga por minutos, entero: cada parte deja su número, y otra «máquina» rehace el aporte y sale lo mismo."""
    from enjambre import primera_grande as pg

    p = mesa(base, tmp_path, pasos_max=1)
    p.apagar()
    t = taller(base, p.mesa.conf)
    dicho = []
    r = pg.partes(t, ["redondeo", "piezas", "velocidad", "aporte"], tmp_path, dicho.append, (4, 2, 2, 3))
    assert not any("fallo" in x for x in r.values()), r
    assert r["redondeo"]["cambiadas"] < 0.1 < r["redondeo"]["al_reves"]["cambiadas"] and "abriendo_en_32" in r["redondeo"]  # con pesos al azar, el redondeo cambia mucho
    otra = taller(base, p.mesa.conf)
    z = pg.rehacer(otra, tmp_path / "aporte.sobre")
    assert z["coseno"] > 0.9999 and z["notas_iguales"] == 1.0
    print(json.dumps(r, indent=1))


def test_contestar_un_examen(base, tmp_path):
    """Dos versiones, una con añadido y otra con letras para elegir; si se corta, sigue."""
    from abierto import contestar_grande as cg
    from abierto import escribir_vllm as ev

    from test_enjambre import con_vocabulario

    con_vocabulario(base / "base")
    man = MAN | {"plantilla": MAN["plantilla"] | {"sistema": "", "usuario": "", "asistente": "="}}
    from entrenar.plantilla import Fichero
    fi, esc = Fichero(base / "base"), ev.Escritor(base / "base", man, filas=8, max_fichas=12, largo=200)
    fo.guardar_jsonl(tmp_path / "p.jsonl", [{"id": f"q{i}", "enunciado": f"{i}+{i}?"} for i in range(9)] + [{"id": "l1", "enunciado": "a o b?", "letras": ["a", "b", "c"]}])
    ts = {"nombre": "base", "preguntas": [str(tmp_path / "p.jsonl")], "tope": 12}
    r = cg.contestar(esc, fi, man, ts, tmp_path, de_cada=4)
    xs = {x["id"]: x for x in fo.leer_jsonl(tmp_path / "base" / "respuestas.jsonl")}
    assert r["contestadas"] == 10 == len(xs) and xs["l1"]["texto"] in ("a", "b", "c") and {x["final"] for x in xs.values()} <= {"eog", "largo", "bucle"}
    antes = (tmp_path / "base" / "respuestas.jsonl").read_text().splitlines()
    (tmp_path / "base" / "respuestas.jsonl").write_text("\n".join(antes[:6]) + "\n")
    cg.contestar(esc, fi, man, ts, tmp_path, de_cada=4)
    ya = (tmp_path / "base" / "respuestas.jsonl").read_text().splitlines()  # con otra compañía en la tanda, los decimales cambian y el texto puede cambiar
    assert ya[:6] == antes[:6] and {json.loads(l)["id"] for l in ya} == set(xs)
