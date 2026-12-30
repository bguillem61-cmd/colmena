import hashlib

import pytest

from comun.ficheros import guardar_json, guardar_jsonl, leer_json, sha256_fichero, sha256_texto
from veredicto import contaminacion as C
from veredicto import descargar

hay_datos = all((descargar.carpeta() / (n + s)).exists() for n, s in (("mmmlu_es", ".csv"), ("ifeval_es", ".jsonl"), ("gsm8k_en", ".jsonl")))
E = {"a/1": ("12 14 aa bb cc dd 15 18 xx yy zz ww", "40"), "a/2": ("Ñu, él y tú", None)}


def test_reglas():
    v = C.Vigia(E)
    assert v.choques("nu el y TU") == {"a/2": "texto igual"}
    assert v.choques("7 7 12 14 aa bb cc dd 15 18 xx yy 9") == {"a/1": "10 palabras seguidas"}
    assert v.choques("ww 18 zz 12 xx 15 one 14", "40") == {"a/1": "misma respuesta y mismos números"}
    assert v.choques("ww 18 zz 12 xx 15 one 14", "41") == {} and v.choques("18 12", "40") == {} and v.choques("") == {}


@pytest.mark.parametrize("ej,mal", [
    ({"procedencia": {"fuente": "mgsm"}}, True), ({"procedencia": {"origenes": [{"fuente": "x", "url": "https://h/datasets/openai/MMMLU/a.csv"}]}}, True),
    ({"procedencia": {"fuente": "gsm8k", "lugar": "data/test.jsonl#4"}}, False), ({"procedencia": {"fuente": "gsm8k/test"}}, True),
    ({"procedencia": {"fuente": "programa"}, "nota": descargar.REGISTRO["canarios"][0].upper()}, True), ({"procedencia": {"fuente": "cv"}, "familia": "lista.media"}, False)])
def test_fuentes_vetadas(ej, mal):
    assert bool(C.fuente_vetada({"enunciado": "x", **ej})) is mal


def test_informe_y_vetados(tmp_path, monkeypatch):
    monkeypatch.setattr(C, "publicas", lambda *a: E)
    limpias = [{"id": "1", "familia": "p1", "enunciado": "nu el y tu", "parametros": {}, "procedencia": {"fuente": "programa"}},
               {"id": "2", "familia": "p2", "enunciado": "1 + 1 =", "parametros": {"respuesta": "2"}, "procedencia": {"fuente": "programa"}}]
    f, e = tmp_path / "entreno.jsonl", tmp_path / "e"

    def congela(filas):
        guardar_jsonl(f, filas)
        c = {"entreno_sha256": sha256_fichero(f), "banco": {"examen": {"h1": ["a", "g", 1]}}}
        guardar_json(e / "congelacion.json", c)
        return c
    c = congela(limpias)
    assert C.main([str(e), "--entreno", str(f)]) == 0 and C.repetir(e, c) == []
    v = leer_json(e / "vetados.json")
    assert "a/2" in v["vetados"] and sha256_texto("1 + 1 =") in v["vetados"] and len(v["vetados"]) == 3 and v["practicados"] == ["p1", "p2"]

    # Quitar o añadir a mano una pregunta de la lista se nota.
    for mal in ({**v, "vetados": v["vetados"][1:]}, {**v, "vetados": [*v["vetados"], "a/1"]}, {**v, "practicados": ["p1"]}):
        guardar_json(e / "vetados.json", mal)
        assert C.repetir(e, c) == ["vetados.json no sale de lo que se entrenó"]
    guardar_jsonl(e / "entreno.jsonl", limpias[:1])
    assert "no es la que se congeló" in C.repetir(e, c)[0]

    # Una fuente prohibida, o un tipo que era solo de examen: no hay examen.
    for mala in ({**limpias[0], "procedencia": {"fuente": "belebele"}}, {**limpias[0], "familia": "h1"}):
        guardar_jsonl(f, [mala])
        with pytest.raises(SystemExit):
            C.main([str(e), "--entreno", str(f)])  # no es el fichero congelado
        c = congela([mala])
        (e / "vetados.json").unlink(missing_ok=True)
        assert C.main([str(e), "--entreno", str(f)]) == 1 and not (e / "vetados.json").exists()
        guardar_jsonl(e / "entreno.jsonl", [mala])
        assert "no se podían usar" in C.repetir(e, c)[0]


def test_varios_ficheros_de_entreno(tmp_path, monkeypatch):
    """El banco y las preguntas de recuerdo se congelan juntos: olvidarse de uno, o cambiar el orden, se nota."""
    monkeypatch.setattr(C, "publicas", lambda *a: E)
    a, b, e = tmp_path / "a.jsonl", tmp_path / "b.jsonl", tmp_path / "e"
    guardar_jsonl(a, [{"id": "1", "familia": "p1", "enunciado": "uno", "parametros": {}}])
    b.write_text('{"id": "2", "familia": "recuerdo.general", "enunciado": "nu el y tu", "corrector": "recuerdo", "parametros": {}}', encoding="utf-8")  # sin salto final
    assert C.juntar([a]) == a.read_bytes()
    c = {"entreno_sha256": hashlib.sha256(C.juntar([a, b])).hexdigest(), "banco": {"examen": {}}}
    guardar_json(e / "congelacion.json", c)
    for mal in ([a], [b], [b, a]):
        with pytest.raises(SystemExit):
            C.main([str(e), "--entreno", *map(str, mal)])
    assert C.main([str(e), "--entreno", str(a), str(b)]) == 0 and C.repetir(e, c) == []
    v = leer_json(e / "vetados.json")
    assert "a/2" in v["vetados"] and sha256_texto("nu el y tu") in v["vetados"] and sha256_texto("uno") in v["vetados"]


@pytest.mark.skipif(not hay_datos, reason="las pruebas públicas no están descargadas")
def test_cuarenta_fugas_plantadas():
    r = C.prueba()
    assert sum(x["plantadas"] for x in r.values()) == 40 and all(x["cazadas"] == x["plantadas"] for x in r.values()), r


@pytest.mark.skipif(not hay_datos, reason="las pruebas públicas no están descargadas")
def test_casi_todas_las_traducidas():
    v = C.Vigia(C.publicas(("es", "ca")))
    fs = [(d["question"], d["answer"].rsplit("####", 1)[1].strip()) for d in descargar._jsonl("gsm8k_en")[:250]]
    assert sum(bool(v.choques(*f)) for f in fs) >= 0.95 * len(fs)
