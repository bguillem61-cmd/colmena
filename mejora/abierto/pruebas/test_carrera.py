"""Cada método, de principio a fin, con las mismas órdenes que se mandarían a la tarjeta y el modelo minúsculo."""

import json
import sys

import pytest

from abierto import carrera, examen
from entrenar import formatos as fo

CORTO = {"aprender": ["--ejercicios-paso", "3", "--respuestas-ejercicio", "4", "--lr", "1e-3"],
         "cuaderno": ["--candidatas", "4", "--por-candidata", "4", "--confirmar", "6"],
         "variaciones": ["--parejas", "6", "--por-pareja", "2", "--tamanos", "0.05,0.1,0.2"]}


def ejercicio(i: int) -> dict:
    return {"id": f"solo-pruebas/{i}", "familia": f"solo-pruebas/f{i % 3}", "idioma": "es", "enunciado": "=+*"[i % 3] * 6 + f"{i}{i * 7 % 10}?",
            "corrector": "ninguno", "parametros": {}, "procedencia": {"fuente": "solo para pruebas"}}


@pytest.fixture(scope="module")
def ficheros(base, tmp_path_factory):
    d = tmp_path_factory.mktemp("carrera")
    fo.guardar_jsonl(d / "bolsa.jsonl", [ejercicio(i) for i in range(90)])
    fo.guardar_jsonl(d / "examen.jsonl", [{"q": f"p{i}", "max": 8 + 4 * (i % 2), "enunciado": ejercicio(1000 + i)["enunciado"], "idioma": "es"}
                                          | ({"letras": "ABC", "max": 1} if i % 5 == 4 else {}) for i in range(10)])
    return d, ["--base", str(base / "base"), "--manifiesto", str(base / "man.json"), "--cpu", "--tipo", "f32", "--filas", "16", "--max-fichas", "12",
               "--corrector", "diminuto:corregir_a_suertes"]


@pytest.mark.parametrize("metodo", ["base", *CORTO])
def test_de_principio_a_fin(ficheros, metodo):
    d, comun = ficheros
    sal = d / metodo
    carrera.main([metodo, "--semilla", "1", "--salida", str(sal), *comun, *(["--minutos", "0.1", "--entreno", str(d / "bolsa.jsonl"), *CORTO[metodo]] if metodo != "base" else [])])
    m = json.loads((sal / "metodo.json").read_text())
    if metodo != "base":
        assert 0 < m["gastado"]["segundos"] < 6 + 6 and m["gastado"]["escritas"] and set(m["ficheros"])
    orden = [str(sal), "--preguntas", str(d / "examen.jsonl"), "--respuestas", "2", "--entreno", str(d / "bolsa.jsonl"), *comun]
    examen.main(orden)
    lotes = sorted((sal / "examen-examen").glob("lote-*.jsonl"))
    r = {(x["q"], x["a"]): x for x in fo.leer_jsonl(lotes)}
    assert len(r) == 8 * 3 + 2 and {x["texto"] for (q, _), x in r.items() if q in ("p4", "p9")} <= set("ABC")
    assert all(x["fichas"] <= 12 for x in r.values())
    assert [x["q"] for x in fo.leer_jsonl(sal / "examen-examen" / "respuestas.jsonl")] == sorted({q for q, _ in r})
    assert len(list(fo.leer_jsonl(sal / "examen-examen" / "votos.jsonl"))) == 16
    if metodo == "base":  # más votos solo en unas pocas, y siempre las mismas respuestas
        examen.main([*orden[:-len(comun) - 4], "--respuestas", "1", "--curva", "4:3", "--votar-en", "p", "--nombre", "curva", *comun])
        v = {(x["q"], x["a"]): x for x in fo.leer_jsonl(sal / "examen-curva" / "votos.jsonl")}
        assert len(v) == 8 + 3 * 3 and all(x == r[k] for k, x in v.items() if k in r)
    # Se corta y se sigue: solo contesta lo que falta, y sale lo mismo.
    todas = list(fo.leer_jsonl(lotes))
    for f in lotes:
        f.unlink()
    fo.guardar_jsonl(lotes[0], todas[:7])
    examen.main(orden)
    assert {(x["q"], x["a"]): x for x in fo.leer_jsonl(sorted((sal / "examen-examen").glob("lote-*.jsonl")))} == r


def test_no_se_puede_cambiar_ni_colar_nada(ficheros, monkeypatch):
    d, comun = ficheros
    sal = d / "cerrado"
    carrera.main(["base", "--semilla", "1", "--salida", str(sal), *comun])
    with pytest.raises(SystemExit, match="ya está hecho"):
        carrera.main(["base", "--semilla", "1", "--salida", str(sal), *comun])
    with pytest.raises(SystemExit, match="bolsa de práctica"):
        examen.main([str(sal), "--preguntas", str(d / "bolsa.jsonl"), "--entreno", str(d / "bolsa.jsonl"), *comun])
    m = json.loads((sal / "metodo.json").read_text())
    (sal / "otro.txt").write_text("x")
    fo.guardar_json(sal / "metodo.json", m | {"ficheros": {"otro.txt": "00"}})
    with pytest.raises(SystemExit, match="han cambiado"):
        examen.main([str(sal), "--preguntas", str(d / "examen.jsonl"), *comun])
