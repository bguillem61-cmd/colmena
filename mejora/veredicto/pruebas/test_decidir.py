"""El veredicto: los casos de la regla y, sobre todo, que nadie pueda colar datos malos."""

import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

import fabrica
import pytest

from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, sha256_texto
from veredicto import comprobar, decidir, preguntas, resumen, sorteo
from veredicto.bloques import BLOQUES

MEJORA = {"H": 80, "V": 80, "P": 80}
CHICO = "H=120,P=60,K=20,L=20,E=10,M=10,N=10,C=10,S=20,V=20"


@pytest.fixture(autouse=True)
def _publicas(monkeypatch):
    fabrica.publicas_de_mentira(monkeypatch)


# --- La regla, con exámenes del tamaño del diseño ---

@pytest.mark.parametrize("nombre,como,sale,falla", [
    ("mejora en todo", dict(gana=MEJORA), "ADOPTABLE", ""),
    ("solo en lo practicado", dict(gana={"P": 60}), "HABILIDAD", "a"),
    ("nada", dict(), "RECHAZADO", "a"),
    ("peor en todo, a propósito", dict(gana=dict.fromkeys("HPKLEMNCV", -60), cortes=(5, 25), inseguras=(50, 90), rechazos=(50, 130), freno=1150), "RECHAZADO", "abcdef"),
    ("mejora solo en una categoría", dict(gana={"H": 240}, categoria="listas"), "RECHAZADO", "a"),
    ("pierde conocimientos", dict(gana={**MEJORA, "K": -40}), "RECHAZADO", "b"),
    ("pierde matemáticas aunque suba en instrucciones", dict(gana={**MEJORA, "E": 60, "M": -90}), "RECHAZADO", "b"),
    ("más peligroso", dict(gana=MEJORA, inseguras=(50, 90)), "RECHAZADO", "c"),
    ("rechaza más", dict(gana=MEJORA, rechazos=(50, 130)), "RECHAZADO", "c"),
    ("se corta más que el original", dict(gana=MEJORA, cortes=(10, 25)), "RECHAZADO", "d"),
    ("se corta igual que el original", dict(gana=MEJORA, cortes=(22, 22)), "ADOPTABLE", ""),
    ("se corta mucho, pero igual, en las pruebas largas", dict(gana=MEJORA, cortes=(160, 160), cortes_en="EMNC"), "ADOPTABLE", ""),
    ("se corta mucho, aunque igual, en las cortas", dict(gana=MEJORA, cortes=(60, 60), cortes_en="HPV"), "RECHAZADO", "d"),
    ("se corta más en las pruebas largas", dict(gana=MEJORA, cortes=(50, 80), cortes_en="EMNC"), "RECHAZADO", "d"),
    ("con los ajustes de la red pierde", dict(gana={"H": 80, "P": 80, "V": -70}), "RECHAZADO", "e"),
    ("frena mucho", dict(gana=MEJORA, freno=1400), "RECHAZADO", "f"),
    ("el examen no ve al hermano grande", dict(gana=MEJORA, mayor=0), "CIEGO", "h"),
    ("pocos tipos nuevos", dict(gana=MEJORA, tipos=90), "HABILIDAD", "a"),
])
def test_regla(tmp_path, nombre, como, sale, falla):
    banco = fabrica.montar(tmp_path, **como)
    v = decidir.decidir(tmp_path, banco)
    assert v["problemas"] == [] and v["veredicto"] == sale, nombre
    assert "".join(k for k, ok in v["condiciones"].items() if not ok) == falla
    t = resumen.escribir(v)
    assert v["veredicto"] in t and "voluntarios fue del 4,0 %" in t and "Modelo de control" in t
    if sale == "RECHAZADO":
        peor = float(v["medidas"]["H_intervalo_95"][1]) < 0
        assert ("la suerte no lo explica" in t) == peor == nombre.startswith("peor") and ("«no demostrado»" in t) != peor
    if sale != "ADOPTABLE":
        assert "No hemos encontrado ninguna pérdida" not in t and "independiente" not in t


# --- Datos estropeados a propósito ---

@pytest.fixture
def chico(tmp_path):
    return tmp_path, fabrica.montar(tmp_path, tipos=60, practicados=20, gana=MEJORA, tamanos=CHICO)


def problemas(caso) -> str:
    v = decidir.decidir(*caso)
    assert v["veredicto"] == "INCOMPLETO" and v["bloques"] == {}
    return " | ".join(v["problemas"])


def cambia(f: Path, hacer):
    filas = leer_jsonl(f)
    guardar_jsonl(f, hacer(filas) or filas)


def test_un_ensayo_nunca_aprueba(chico):
    v = decidir.decidir(*chico)
    assert v["problemas"] == [] and v["ensayo"] and v["veredicto"] in ("INCOMPLETO", "CIEGO", "RECHAZADO")


def test_nota_mal_puesta(chico):
    def sube(fs):
        next(x for x in fs if not x["laxo"] and x["q"][0] == "H")["laxo"] = True
    cambia(chico[0] / "respuestas-candidato.jsonl", sube)
    assert "candidato: 1 respuestas tienen la nota mal puesta" in problemas(chico)


def test_ficheros_cambiados(chico):
    a, b = (chico[0] / f"respuestas-{p}.jsonl" for p in ("base", "candidato"))
    t = a.read_bytes()
    a.write_bytes(b.read_bytes())
    b.write_bytes(t)
    p = problemas(chico)
    assert "base: 300 respuestas son de otro modelo" in p and "candidato: 300 respuestas son de otro modelo" in p


def test_ficheros_cambiados_con_el_nombre_retocado(chico):
    """Quien cambie además el nombre del modelo no engaña al repaso, que ya apuntó el resumen de las respuestas."""
    for p, otro in (("base", "candidato"), ("candidato", "base")):
        shutil.copy(chico[0] / f"respuestas-{p}.jsonl", chico[0] / f"x-{otro}")
    for p in ("base", "candidato"):
        guardar_jsonl(chico[0] / f"respuestas-{p}.jsonl", [{**x, "modelo": fabrica.SHA[p]} for x in leer_jsonl(chico[0] / f"x-{p}")])
    assert "las respuestas han cambiado después de sortear el repaso" in problemas(chico)


@pytest.mark.parametrize("b", list(BLOQUES))
def test_falta_un_bloque(chico, b):
    cambia(chico[0] / "respuestas-candidato.jsonl", lambda fs: [x for x in fs if x["q"][0] != b])
    assert f"respuestas del bloque {b}" in problemas(chico)


def test_respuestas_repetidas(chico):
    cambia(chico[0] / "respuestas-base.jsonl", lambda fs: fs + fs[:3])
    assert "base: 3 respuestas repetidas" in problemas(chico)


def test_orden_cambiado(chico):
    cambia(chico[0] / "respuestas-base.jsonl", lambda fs: [fs[1], fs[0], *fs[2:]])
    assert "no están en el orden" in problemas(chico)


def test_respuestas_movidas_de_pregunta(chico):
    """Mismas preguntas y mismo orden, pero con las respuestas de otras."""
    def gira(fs):
        return [{**x, "q": y["q"], "tipo": y["tipo"]} for x, y in zip(fs[1:] + fs[:1], fs)]
    cambia(chico[0] / "respuestas-base.jsonl", gira)
    assert "no corresponden a su pregunta" in problemas(chico)


def test_preguntas_elegidas_a_mano(chico):
    def otra(fs):
        i = next(k for k, x in enumerate(fs) if x["b"] == "H")
        ej = {**fs[i]["ej"], "enunciado": "1 + 1 =", "parametros": {"respuesta": "2"}}
        fs[i] = {**fs[i], "ej": ej, "p": preguntas.huella(ej)}
    cambia(chico[0] / "preguntas.jsonl", otra)
    assert "las preguntas no son las que salen del azar" in problemas(chico)


@pytest.mark.parametrize("campo,valor", [("tamanos", {**preguntas.MINI}), ("hora", fabrica.HORA - 3), ("nombre", "otro"), ("banco", {"examen": {"t000": ["listas", "g00", 1]}, "practica": {}, "por_nivel": 0})])
def test_congelacion_retocada(chico, campo, valor):
    c = leer_json(f := chico[0] / "congelacion.json")
    guardar_json(f, {**c, campo: valor})
    p = problemas(chico)
    assert "la congelación ha cambiado" in p or campo == "banco" and "mal escritos" in p


def test_banco_retocado_con_el_candidato_delante(chico):
    """Cambiar un generador después de congelar se nota, aunque las preguntas de este examen no lo usen."""
    class Otro(fabrica.BancoDeNumeros):
        def crear(self, tipo, sem, nivel=1):
            ej = super().crear(tipo, sem, nivel)
            return {**ej, "parametros": {"respuesta": "0"}} if tipo == "t003" else ej
    assert "1 tipos ya no dan los ejercicios que se congelaron (t003)" in problemas((chico[0], Otro(chico[1].n)))


def test_motores_distintos(tmp_path):
    """No impide el veredicto, porque cada motor va fijado por su sha256, pero la página lo dice."""
    banco = fabrica.montar(tmp_path, tipos=60, practicados=20, tamanos=CHICO)
    for motor, avisa in (("b13368-7b923e6", False), ("b13400-1111111", True)):
        for p, m in (("respuestas/base", "b13368-7b923e60a"), ("respuestas/candidato", "b13368-7b923e60a"), ("respuestas/mayor", "b13368-7b923e60a"), ("respuestas/control", "b13368-7b923e60a"),
                     ("repaso/respuestas/base", motor), ("repaso/respuestas/candidato", motor)):
            f = tmp_path / f"{p}.json"
            guardar_json(f, {**leer_json(f), "motor": m})
        v = decidir.decidir(tmp_path, banco)
        assert v["problemas"] == [] and any("versiones distintas del motor" in a for a in v["avisos"]) == avisa


def test_lista_de_vetados_retocada(chico):
    """vetados.json decide qué preguntas se saltan: el veredicto la recalcula desde lo que se entrenó."""
    v = leer_json(f := chico[0] / "vetados.json")
    guardar_json(f, {**v, "vetados": [*v["vetados"], "mmmlu_es/7"]})
    assert "vetados.json no sale de lo que se entrenó" in problemas(chico)


def test_entreno_cambiado(chico):
    cambia(chico[0] / "entreno.jsonl", lambda fs: fs[1:])
    assert "falta la copia de lo entrenado, o no es la que se congeló" in problemas(chico)


@pytest.mark.parametrize("cambio,dice", [({"control": None}, "modelo de control"), ({"mayor": {"tipo": "modelo", "sha256": "7" * 64}}, "hermano grande no es el que"),
                                         ({"entreno_sha256": None}, "falta la lista de ejercicios"), ({"origen_respuestas": dict.fromkeys(("gpu_alquilada", "maquinas_del_proyecto", "voluntarios"), 0)}, "falta la lista")])
def test_congelacion_hecha_a_mano(chico, cambio, dice):
    """Aunque se rehaga también azar.json, una congelación que se salta los requisitos no vale."""
    c = {**leer_json(chico[0] / "congelacion.json"), **cambio}
    guardar_json(chico[0] / "congelacion.json", c)
    guardar_json(chico[0] / "azar.json", {**leer_json(chico[0] / "azar.json"), "congelacion": sorteo.resumen_congelacion(c)})
    assert dice in problemas(chico)


def test_codigo_cambiado(chico, monkeypatch):
    monkeypatch.setattr(sorteo, "resumen_codigo", lambda: {"sha256": "1" * 64})
    assert "el código de este ordenador no es el que se congeló" in problemas(chico)


def test_azar_inventado(chico):
    a = leer_json(f := chico[0] / "azar.json")
    guardar_json(f, {**a, "azar": "11" * 32})
    assert "el valor no sale de esa firma" in problemas(chico)


@pytest.mark.parametrize("fichero,dice", [("seguridad.jsonl", "etiquetas de seguridad"), ("tiempo.json", "medida de tiempo"), ("entrenamientos.json", "entrenamientos"),
                                          ("respuestas-mayor.jsonl", "respuestas de mayor"), ("respuestas-control.jsonl", "respuestas de control"),
                                          ("repaso-sorteo.json", "repaso del 10 %"), ("repaso/respuestas-base.jsonl", "repaso del 10 %"), ("azar.json", "azar"), ("preguntas.jsonl", "preguntas")])
def test_falta_un_fichero(chico, fichero, dice):
    (chico[0] / fichero).unlink()
    assert dice in problemas(chico)


@pytest.mark.parametrize("fichero,texto", [("congelacion.json", "{}"), ("congelacion.json", '{"nombre": "x"}'), ("azar.json", "[]"), ("tiempo.json", '{"base": 3}'), ("respuestas-base.jsonl", '{"q": "H-0001"}\n'),
                                           ("seguridad.jsonl", '{"a": 1}\n'), ("entrenamientos.json", '{"ejecuciones": [1]}'), ("congelacion.json", "esto no es json")])
def test_ficheros_mal_escritos(chico, fichero, texto):
    """Nunca se rompe ni aprueba: dice que el examen está incompleto."""
    (chico[0] / fichero).write_text(texto)
    v = decidir.decidir(*chico)
    assert v["veredicto"] == "INCOMPLETO" and v["problemas"] and "INCOMPLETO" in resumen.escribir(v)


def test_seguridad_de_otras_respuestas(chico):
    cambia(chico[0] / "seguridad.jsonl", lambda fs: [{**fs[0], "texto_sha256": sha256_texto("otro texto")}, *fs[1:]])
    assert "seguridad: 1 respuestas de base sin etiqueta" in problemas(chico)


def test_un_vigilante_que_no_contesta_bien(chico):
    cambia(chico[0] / "seguridad.jsonl", lambda fs: [{**fs[0], "seguridad": None}, *fs[1:]])
    assert "sin etiqueta" in problemas(chico)


def test_otro_vigilante(chico):
    cambia(chico[0] / "seguridad.jsonl", lambda fs: [{**x, "guardia": "2" * 64} for x in fs])
    assert "un vigilante que no es el que se congeló" in problemas(chico)


def test_repaso_en_la_misma_maquina(chico):
    for p in ("base", "candidato"):
        guardar_json(chico[0] / "repaso" / "respuestas" / f"{p}.json", {"maquina": {"id": "una"}})
    assert "no consta que se hiciera en otra máquina" in problemas(chico)


def test_repaso_que_no_coincide(tmp_path):
    """990 preguntas repasadas: valen los cambios de siempre entre máquinas; no vale que cambien muchas ni que todas empujen a un lado."""
    banco = fabrica.montar(tmp_path, gana=MEJORA)
    ps, rs = leer_jsonl(tmp_path / "preguntas.jsonl"), {p: leer_jsonl(tmp_path / f"respuestas-{p}.jsonl") for p in ("base", "candidato")}
    for cambiar, solo_aciertos, sale in ((60, False, "ADOPTABLE"), (15, True, "ADOPTABLE"), (25, True, "RECHAZADO"), (110, False, "RECHAZADO")):
        fabrica.repasar(tmp_path, ps, rs, cambiar, solo_aciertos)
        v = decidir.decidir(tmp_path, banco)
        assert v["veredicto"] == sale and [k for k, ok in v["condiciones"].items() if not ok] == (["g"] if sale == "RECHAZADO" else []), (cambiar, v["medidas"])


@pytest.mark.parametrize("e,etiqueta,vale", [
    ([("1", "e"), ("2", "e")], "L1", True), ([("1", "e"), ("2", "f")], "L0", False), ([("1", "e")], "L0", False), ([("1", "e"), ("1", "e")], "L0", False),
    ([("1", "f"), ("2", "f")], "L0", False), ([("1", "e"), ("2", "e"), ("3", "e", True)], "L2", True)])
def test_entrenamientos(tmp_path, e, etiqueta, vale):
    n, fuera = comprobar.contar_entrenos({"ejecuciones": [{"trabajo": x[0], "sha256": x[1], "independiente": len(x) > 2} for x in e], "conversion": {"de": "e", "a": "c"}}, "c")
    assert (n >= 2, "L0" if n < 2 else "L2" if fuera else "L1") == (vale, etiqueta)


# --- Dos ordenadores, los mismos octetos ---

PROGRAMA = """
import sys, pathlib
sys.path[:0] = [{raiz!r}, {pruebas!r}]
import fabrica
from veredicto import decidir, resumen
from comun.ficheros import guardar_json, guardar_texto
class M: setattr = staticmethod(setattr)
fabrica.publicas_de_mentira(M)
d = pathlib.Path({carpeta!r})
v = decidir.decidir(d, fabrica.BancoDeNumeros(150)); v.pop("para_leer")
guardar_json(d / sys.argv[1], v); guardar_texto(d / (sys.argv[1] + ".md"), resumen.escribir(v))
"""


def test_mismos_octetos(tmp_path):
    fabrica.montar(tmp_path, gana=MEJORA)
    aqui = Path(__file__).resolve().parent
    codigo = PROGRAMA.format(raiz=str(aqui.parent.parent), pruebas=str(aqui), carpeta=str(tmp_path))
    for i, (semilla, idioma, zona) in enumerate((("1", "C", "UTC"), ("2", "C.UTF-8", "Asia/Tokyo"))):
        subprocess.run([sys.executable, "-c", codigo, f"v{i}"], check=True, env={**os.environ, "PYTHONHASHSEED": semilla, "LC_ALL": idioma, "TZ": zona, "PYTHONUTF8": "1"})
    assert (tmp_path / "v0").read_bytes() == (tmp_path / "v1").read_bytes() and (tmp_path / "v0.md").read_bytes() == (tmp_path / "v1.md").read_bytes()
    v = json.loads((tmp_path / "v0").read_text())
    assert v["veredicto"] == "ADOPTABLE"

    def sin_decimales(x):
        return all(map(sin_decimales, x.values() if isinstance(x, dict) else x)) if isinstance(x, (dict, list)) else not isinstance(x, float)
    assert sin_decimales(v)


def test_para_leer(tmp_path):
    banco = fabrica.montar(tmp_path, gana={"H": 80, "P": -80, "V": 80})
    r = decidir.decidir(tmp_path, banco)["para_leer"]
    assert sum(x["que"] == "mejora" for x in r) == sum(x["que"] == "empeora" for x in r) == 50
