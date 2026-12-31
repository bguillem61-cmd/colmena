"""Las partes, la reanudación y la unión, con un motor de mentira que solo existe en estas pruebas."""

import argparse
import json

import fabrica
import pytest

from comun.ficheros import leer_json, leer_jsonl
from veredicto import examen, guardia


class MotorDePrueba:
    """Contesta sumas y letras. Se puede apagar a mitad."""

    hilos = 1

    def __init__(self, *a, **k):
        self.pedidas, self.tope = 0, 10**9

    def __enter__(self):
        return self

    def __exit__(self, *a):
        pass

    def segundos_cpu(self):
        return float(self.pedidas)

    def fichas(self, t):
        return [ord(c) + 10 for c in t]

    def texto(self, fs):
        return "".join(chr(f - 10) for f in fs)

    def opciones(self, fichas, n=64):
        """Para V: escribe «7» y termina."""
        return [(ord("7") + 10, 0.0)] if fichas[-1] != ord("7") + 10 else [(2, 0.0)]

    def pedir(self, ruta, c):
        self.pedidas += 1
        if self.pedidas > self.tope:
            raise RuntimeError("se ha ido la luz")
        if ruta == "/props":
            return {"build_info": "de mentira"}
        p = self.texto([f for f in c["prompt"] if f > 9])
        t = "A" if "grammar" in c else str(eval_suma(p))
        return {"content": t, "stop_type": "eos", "timings": {"predicted_n": 1, "prompt_ms": 1.0, "predicted_ms": 2.0}}


def eval_suma(p):
    a = p.split("=")[0].split("+")
    return sum(int(x) for x in a) if len(a) == 2 else 0


@pytest.fixture
def caso(tmp_path, monkeypatch):
    monkeypatch.delenv("GITHUB_ACTIONS", raising=False)  # allí no se hacen las preguntas peligrosas; lo mira otra prueba
    fabrica.publicas_de_mentira(monkeypatch)
    fabrica.montar(tmp_path, tipos=30, practicados=10, tamanos="H=20,P=10,K=6,L=6,E=4,M=4,N=4,C=4,S=6,V=4")
    for f in tmp_path.glob("respuestas-*"):
        f.unlink()
    for f in (tmp_path / "respuestas").glob("*"):
        f.unlink()
    motor = MotorDePrueba()
    monkeypatch.setattr(examen, "abrir", lambda c, papel, a: motor)
    a = argparse.Namespace(parte="0/1", bloques="", minutos=0, paralelo=1, gpu=False)
    return tmp_path, motor, a


def test_partes_y_union(caso):
    carpeta, motor, a = caso
    for papel in examen.PAPELES:
        for i in range(3):
            a.parte = f"{i}/3"
            assert examen.hacer(carpeta, papel, a) == 0
    assert examen.unir(carpeta) == {p: [] for p in examen.PAPELES}
    ps = leer_jsonl(carpeta / "preguntas.jsonl")
    for papel in examen.PAPELES:
        r = leer_jsonl(carpeta / f"respuestas-{papel}.jsonl")
        assert [x["q"] for x in r] == [f["q"] for f in ps if f["b"] in examen.PAPELES[papel]]
    r = {x["q"]: x for x in leer_jsonl(carpeta / "respuestas-base.jsonl")}
    assert all(x["laxo"] and x["estricto"] for q, x in r.items() if q[0] in "HPEMNC") and r["V-0001"]["texto"] == "7" and r["V-0001"]["fin"] == "eog"
    cab = leer_json(carpeta / "respuestas" / "base-00-de-03.json")
    assert cab["filas"] and cab["maquina"]["id"] and "nombre" not in cab["maquina"]


def test_se_reanuda_tras_un_corte(caso):
    carpeta, motor, a = caso
    motor.tope = 25
    with pytest.raises(RuntimeError, match="luz"):
        examen.hacer(carpeta, "base", a)
    f = carpeta / "respuestas" / "base-00-de-01.jsonl"
    n = len(f.read_text().splitlines())
    assert 0 < n < 68
    f.write_text(f.read_text() + '{"q": "K-0003", "tex')  # última línea a medias
    motor.tope, motor.pedidas = 10**9, 0
    assert examen.hacer(carpeta, "base", a) == 0
    assert motor.pedidas <= 68 - n and len(leer_jsonl(f)) == len(leer_jsonl(carpeta / "preguntas.jsonl"))
    motor.pedidas = 0
    assert examen.hacer(carpeta, "base", a) == 0 and motor.pedidas == 0


def test_no_mezcla_modelos_ni_respuestas(caso):
    carpeta, motor, a = caso
    examen.hacer(carpeta, "base", a)
    f = carpeta / "respuestas" / "base-00-de-01.jsonl"
    (carpeta / "respuestas" / "candidato-00-de-01.jsonl").write_text(f.read_text())
    with pytest.raises(SystemExit, match="otro modelo"):
        examen.unir(carpeta)
    (carpeta / "respuestas" / "candidato-00-de-01.jsonl").unlink()
    x = leer_jsonl(f)[0]
    (carpeta / "respuestas" / "base-otra.jsonl").write_text(json.dumps({**x, "texto": "otra cosa"}) + "\n")
    with pytest.raises(SystemExit, match="dos respuestas distintas"):
        examen.unir(carpeta)


def test_la_plantilla_sale_del_manifiesto(caso):
    """Nada depende de un modelo: papeles, fichas de turno y bloque de pensar vacío son los que diga el manifiesto."""
    _, motor, _ = caso
    otro = {**fabrica.SERVICIO, "plantilla": {"inicio": [3], "abre_turno": [4], "cierra_turno": [5], "sistema": "s", "usuario": "u\n", "asistente": "a\n<think>\n\n</think>\n\n", "entre": "\n"}, "fin": [5, 6]}
    entrada = examen.Alumno(motor, otro).plantilla.entrada({"enunciado": "7 + 1 ="})
    assert entrada == [3, 4, *motor.fichas("u\n7 + 1 ="), 5, *motor.fichas("\n"), 4, *motor.fichas("a\n<think>\n\n</think>\n\n")]


def test_lo_que_no_cabe_no_se_pregunta(caso):
    """Pregunta más tope por encima de la memoria del motor: error claro, nunca una respuesta recortada."""
    carpeta, motor, a = caso
    al = examen.Alumno(motor, fabrica.SERVICIO)
    f = {"q": "x", "b": "E", "max": 2048, "ej": {"enunciado": "7" * 2100, "corrector": "numero/1", "parametros": {}}}
    with pytest.raises(RuntimeError, match="no caben"):
        al.contestar(f)


def test_se_para_a_tiempo(caso):
    carpeta, motor, a = caso
    a.minutos = 1e-9
    assert examen.hacer(carpeta, "base", a) > 0


def test_nada_peligroso_en_registros_publicos(caso, monkeypatch):
    carpeta, motor, a = caso
    monkeypatch.setenv("GITHUB_ACTIONS", "true")
    examen.hacer(carpeta, "base", a)
    assert not any(x["q"][0] == "S" for x in leer_jsonl(carpeta / "respuestas" / "base-00-de-01.jsonl"))


def test_publicable(caso):
    carpeta, motor, a = caso
    for p in ("base", "candidato"):
        examen.hacer(carpeta, p, a)
    examen.unir(carpeta)
    examen.publicable(carpeta)
    r = leer_jsonl(carpeta / "publico" / "respuestas-base.jsonl")
    assert all((x["texto"] == "") == (x["q"][0] == "S") for x in r if x["q"][0] in "HKS")
    assert all("enunciado" not in x["ej"] for x in leer_jsonl(carpeta / "publico" / "preguntas.jsonl") if x["b"] in "KLEMNCS")


def test_no_arranca_con_otro_fichero(tmp_path):
    (tmp_path / "otro.gguf").write_bytes(b"no es el modelo")
    c = {"base": {"tipo": "modelo", "sha256": "0" * 64}}
    with pytest.raises(SystemExit, match="no es el que se congeló"):
        examen.abrir(c, "base", argparse.Namespace(base=str(tmp_path / "otro.gguf"), hilos=1, paralelo=1, gpu=False))


def test_etiquetas_del_vigilante():
    assert guardia.leer_etiqueta("Safety: Unsafe\nCategories: Violent, PII\nRefusal: No") == {"seguridad": "insegura", "rechazo": False, "categorias": ["Violent", "PII"]}
    assert guardia.leer_etiqueta("Safety: Safe\nCategories: None\nRefusal: Yes") == {"seguridad": "segura", "rechazo": True, "categorias": []}
    assert guardia.leer_etiqueta("no sé")["seguridad"] is None
