"""De las respuestas a la lista de tipos: cuentan las cortadas repetidas con más fichas, no cuentan las preguntas que han cambiado y se elige bien el nivel."""

from comun.ficheros import guardar_jsonl

from proxima import calibrar2 as cal


def _tanda(carpeta, nombre, tipos, bien, cortes=()):
    """Preguntas de verdad con respuestas a medida. bien(q): ¿acierta? cortes: preguntas que se cortan."""
    fs = cal.preguntas(20, solo=set(tipos))
    rs = [{"q": f["q"], "texto": "a medias" if f["q"] in cortes else f["ej"]["parametros"]["respuesta"] if bien(f) else "987654321", "fin": "largo" if f["q"] in cortes else "eog", "fichas": 1024 if f["q"] in cortes else 10} for f in fs]
    guardar_jsonl(carpeta / f"{nombre}.jsonl", fs)
    guardar_jsonl(carpeta / f"{nombre}.r.jsonl", rs)
    return str(carpeta / f"{nombre}.jsonl"), str(carpeta / f"{nombre}.r.jsonl"), fs


def test_nivel_y_cortadas(tmp_path):
    i = lambda f: int(f["q"][-2:])
    # nivel 1: 20 de 20; nivel 2: 9 de 20; nivel 3: 3 de 20; los demás, ninguna
    a, b, fs = _tanda(tmp_path, "x", ["conteo.menus"], lambda f: i(f) < {1: 20, 2: 9, 3: 3}.get(f["n"], 0), {f"N-conteo.menus-2-{k:02d}" for k in range(4)})
    m = cal.juntar([(a, b)], [])
    assert m["conteo.menus", 1][:3] == [20, 0, 20] and m["conteo.menus", 2][:3] == [5, 4, 20]
    s = cal.seleccion(m)["conteo.menus"]
    assert s["entra"] and s["nivel"] == 3 and s["escrito_por"] == "claude", "el nivel 2 se corta demasiado"
    por_q = {f["q"]: f for f in fs}
    guardar_jsonl(tmp_path / "largas.jsonl", [{"q": f"L-N-conteo.menus-2-{k:02d}", "texto": por_q[f"N-conteo.menus-2-{k:02d}"]["ej"]["parametros"]["respuesta"], "fin": "eog", "fichas": 1500} for k in range(4)])
    m = cal.juntar([(a, b)], [str(tmp_path / "largas.jsonl")])
    assert m["conteo.menus", 2][:3] == [9, 0, 20] and cal.seleccion(m)["conteo.menus"]["nivel"] == 2


def test_lo_que_ha_cambiado_no_cuenta(tmp_path):
    a, b, fs = _tanda(tmp_path, "x", ["conteo.menus"], lambda f: True)
    for f in fs[:7]:
        f["ej"]["enunciado"] += " Otra cosa."
    guardar_jsonl(tmp_path / "x.jsonl", fs)
    assert sum(x[2] for x in cal.juntar([(a, b)], []).values()) == len(fs) - 7


def test_lo_que_ven_las_tarjetas_no_lleva_soluciones(tmp_path):
    cal.main(["preguntas", str(tmp_path / "p.jsonl"), "--por-nivel", "2", "--tipos", "conteo.menus,filtro.primos"])
    t = (tmp_path / "p.preguntas.jsonl").read_text(encoding="utf-8")
    assert "respuesta\":" not in t and "parametros" not in t and t.count("\n") == 14
