"""El cuaderno común con una carrera inventada: qué entra, qué no, en qué orden y que sale siempre igual."""

import gzip
import json
from collections import Counter
from types import SimpleNamespace

import pytest

from enjambre import cuaderno_comun as cc
from enjambre import paquetes as pq
from entrenar import formatos as fo

FIN, VETADA = 9000, 9001
MAN = {"modelo": {"nombre": "de prueba", "origen": "https://ejemplo/x"}, "fin": [FIN], "prohibidas": [VETADA], "plantilla": {}}
texto = lambda f: "".join(map(chr, f))


def corregir(e, t):
    return SimpleNamespace(robusta=t.endswith(e["entrada"]), limpia="\ufffd" not in t)


def ejercicio(i, tarea="suma", nivel=1, **mas):
    return {"id": f"{tarea}-{nivel}-{i}", "tipo": tarea, "nivel": nivel, "sistema": "Piensa.", "enunciado": f"cuenta {tarea} {nivel} {i}", "entrada": "=7", "corrector": "gimnasio/1",
            "procedencia": {"fuente": "biblioteca 1", "sistema": "de la biblioteca"}} | mas


def y(t, x="eog"):
    return {"f": [ord(c) for c in t], "x": x}


def carrera(d, aportes, banco, fuera=(), sobres=(), ajustes=None):
    """aportes: [(equipo, [(ejercicio, notas, respuestas)])]. Los de `sobres` se dejan sin convertir, con su gradiente detrás."""
    fo.guardar_json(d / "manifiesto.json", MAN)
    sha = fo.guardar_jsonl(d / "banco.jsonl", banco)
    fo.guardar_json(d / "mesa.json", {"nombre": "c1", "id": "abc", "azar": "00" * 32, "banco": sha, "ajustes": {"filtrar": "no", "max_fichas": 300} | (ajustes or {})})
    fo.guardar_json(d / "estado.json", {"equipos": {n: {"fuera": "mintió" if n in fuera else ""} for n, _ in aportes}, "paso": len(aportes)})
    (d / "aportes").mkdir()
    for k, (n, gs) in enumerate(aportes):
        cab = {"equipo": n, "paso": k, "huecos": [{"j": j, "i": 10 * k + j} for j in range(len(gs))], "respuestas": [{"e": e, "n": ns, "r": rs} for e, ns, rs in gs]}
        if k in sobres:
            (d / "aportes" / f"{k:06d}-{n}-1.sobre").write_bytes(pq.sobre(cab, b"\x01" * 5000))
        else:
            fo.guardar(d / "respuestas" / f"{k:06d}-{n}-1.json", fo.linea(cab))
    return d


LARGA = "a" * 40 + "=7"


def test_que_entra_y_que_no(tmp_path):
    b = [ejercicio(i) for i in range(7)] + [ejercicio(7, nunca_entrenar=True)]
    d = carrera(tmp_path / "c", [
        ("a1", [(b[0]["id"], [1, 0, 1, 1], [y(LARGA), y("mal"), y("b" * 30 + "=7"), y("=7")]),  # «=7» a secas acierta a suertes
                (b[1]["id"], [1, 1], [y(LARGA, "largo"), y(LARGA + "x")]),  # una cortada; en la otra el corrector ya no está de acuerdo
                (b[2]["id"], [0, 1], [y(LARGA), {"f": [VETADA, *y(LARGA)["f"]], "x": "eog"}]),  # se dio por mala; lleva una marca de control
                (b[3]["id"], [1, 1], [y("mira www.sitio.com " + LARGA), y("c" * 200 + "=7")])]),  # un enlace; muy larga pero buena
        ("malo", [(b[4]["id"], [1, 0], [y(LARGA), y("mal")])]),
        ("a2", [(b[5]["id"], [1, 1], [y(LARGA), y(LARGA)]), (b[7]["id"], [1, 1], [y(LARGA), y(LARGA)]), ("no-esta", [1], [y(LARGA)])])], b, fuera=["malo"], sobres=[2])
    filas, r = cc.cuaderno([d], texto, corregir)
    assert Counter(f["id"] for f in filas) == {b[0]["id"]: 2, b[3]["id"]: 1, b[5]["id"]: 1}
    assert [f["respuesta"] for f in filas if f["id"] == b[0]["id"]] == ["b" * 30 + "=7", LARGA]  # la más corta que no es degenerada
    f = next(f for f in filas if f["id"] == b[5]["id"])
    assert f == {"id": b[5]["id"], "tarea": "suma", "nivel": 1, "sistema": "Piensa.", "enunciado": b[5]["enunciado"], "respuesta": LARGA, "nota": 1, "modelo": "de prueba", "hueco": [2, 0, 0],
                 "autor": "a2", "paso": 2, "corrector": "gimnasio/1", "fichas": 42, "mezclado": False, "fuente": "biblioteca 1"}
    assert r["respuestas_leidas"] == {"buenas": 5, "está mal": 1, "no terminó sola": 1, "se dio por buena y el corrector dice que no": 1, "se dio por mala y el corrector dice que sí": 1, "mal escrita": 1,
                                      "puede llevar datos (enlace)": 1, "de un equipo expulsado": 2, "de un ejercicio que no se puede practicar": 2,
                                      "de un ejercicio que no está en el banco": 1, "buena pero degenerada": 1} | {"buenas": 6}
    assert r["carreras"][0]["expulsados"] == ["malo"]


def test_reparto_parejo_y_siempre_igual(tmp_path):
    b = [ejercicio(i, t, n) for t, c in (("suma", 30), ("resta", 4), ("mapa", 30)) for n in (1, 2) for i in range(c)]
    gs = [(e["id"], [1, i % 2], [y("a" * (40 + i % 9) + "=7"), y("b" * 45 + "=7" if i % 2 else "mal")]) for i, e in enumerate(b)]
    d = carrera(tmp_path / "c", [("a1", gs[::2]), ("a2", gs[1::2])], b)
    filas, r = cc.cuaderno([d], texto, corregir, tope=50, por_ejercicio=1)
    assert len(filas) == 50 and r["tareas"] == {"mapa": 21, "resta": 8, "suma": 21} and r["con_dos"] == 0
    assert Counter(f["tarea"] for f in filas[:12]) == {"suma": 4, "resta": 4, "mapa": 4}
    assert Counter(f["nivel"] for f in filas if f["tarea"] == "suma") == {1: 11, 2: 10}
    suma = [f["mezclado"] for f in filas if f["tarea"] == "suma"]
    assert suma == sorted(suma, reverse=True)  # primero lo que tuvo aciertos y fallos
    dos, _ = cc.cuaderno([d], texto, corregir, tope=1000)
    assert len(dos) > len({f["id"] for f in dos}) == len(b)
    # El orden en que llegaron los aportes al disco no cambia nada, y dos carreras se pueden juntar.
    e = carrera(tmp_path / "d", [("a1", gs[::2]), ("a2", gs[1::2])], b, sobres=[0, 1])
    assert cc.cuaderno([e], texto, corregir, tope=50, por_ejercicio=1)[0] == filas
    juntas, r = cc.cuaderno([d, e], texto, corregir, tope=1000)
    assert len(juntas) == len(dos) and len(r["carreras"]) == 2


def test_si_la_mitad_sueltan_solo_el_resultado_no_es_eso_lo_que_se_estudia(tmp_path):
    b = [ejercicio(i) for i in range(6)]
    d = carrera(tmp_path / "c", [("a1", [(e["id"], [1, 0, 1], [y(LARGA), y("mal"), y("=7")]) for e in b])], b)
    assert [f["respuesta"] for f in cc.cuaderno([d], texto, corregir)[0]] == [LARGA] * 6
    d = carrera(tmp_path / "d", [("a1", [(e["id"], [1, 0], [y("=7"), y("mal")]) for e in b])], b)  # si es lo normal en esa tarea, vale
    assert [f["respuesta"] for f in cc.cuaderno([d], texto, corregir)[0]] == ["=7"] * 6


def test_un_banco_que_no_es_el_suyo_no_vale(tmp_path):
    d = carrera(tmp_path / "c", [("a1", [(ejercicio(0)["id"], [1, 0], [y(LARGA), y("mal")])])], [ejercicio(0)])
    fo.guardar_jsonl(d / "banco.jsonl", [ejercicio(0) | {"entrada": "=8"}])
    with pytest.raises(SystemExit):
        cc.cuaderno([d], texto, corregir)
    (d / "banco.jsonl").unlink()
    with pytest.raises(SystemExit):
        cc.cuaderno([d], texto, corregir)
    fo.guardar_jsonl(tmp_path / "b.jsonl", [ejercicio(0)])
    assert len(cc.cuaderno([d], texto, corregir, bancos=[tmp_path / "b.jsonl"])[0]) == 1
    json.dumps(cc.cuaderno([d], texto, corregir, bancos=[tmp_path / "b.jsonl"])[1])


def test_con_los_registros_de_un_puesto(tmp_path):
    """Un puesto guarda las respuestas comprimidas: sale el mismo cuaderno, byte a byte. Y si son demasiadas para su memoria, se hace con las últimas."""
    b = [ejercicio(i) for i in range(6)]
    for i, e in enumerate(b):
        e["procedencia"]["semilla"] = 70 + i
    aportes = [("a1", [(b[i]["id"], [1, 0], [y(LARGA), y("mal")])]) for i in range(6)]
    d = carrera(tmp_path / "c", aportes, b)
    assert all("semilla" not in f for f in cc.cuaderno([d], texto, corregir)[0]), "los de antes salen como antes"
    hace = lambda **mas: cc.cuaderno([d], texto, corregir, semillas=True, **mas)
    filas, r = hace()
    assert len(filas) == 6 and {f["semilla"] for f in filas} == set(range(70, 76))
    for f in (d / "respuestas").glob("*.json"):
        f.with_name(f.name + ".gz").write_bytes(gzip.compress(f.read_bytes()))
        f.unlink()
    assert hace() == (filas, r)
    justo = sum(len(fo.linea(f).encode()) + 1 for f in filas[:4])
    assert hace(cabe=justo)[0] == filas[:4] and len(hace(cabe=justo - 1)[0]) == 3, "no pasa de lo que cabe, y se van las últimas"
    fo.guardar_jsonl(tmp_path / "f", filas[:4])
    assert (tmp_path / "f").stat().st_size <= justo
    ultimas, _ = hace(respuestas=5)
    assert {f["paso"] for f in ultimas} == {3, 4, 5}, "tres aportes de dos respuestas: los últimos"


def test_quien_lo_baja_no_se_fia(tmp_path):
    gim = pytest.importorskip("banco.gimnasio", reason="pide Reasoning Gym")
    es = gim.pedir({"binary_matrix": [4], "count_bits": [7]}, 4, "practica/prueba", "practica", 1)
    fila = lambda e, **mas: {"id": e["id"], "tarea": e["tipo"], "nivel": e["nivel"], "sistema": e["sistema"], "enunciado": e["enunciado"], "respuesta": gim.canonica(e), "nota": 1, "modelo": "m", "hueco": [0, 0, 0],
                             "autor": "a", "paso": 0, "corrector": e["corrector"], "fichas": 9, "mezclado": True, "fuente": "f", "semilla": e["procedencia"]["semilla"]} | mas
    buenas = [fila(e) for e in es]
    assert cc.revisar(buenas) == (buenas, []) and cc.revisar([buenas[0] | {"y además": "esto"}])[0] == buenas[:1], "lo que no es suyo no pasa"
    reservada = gim.hacer("rotate_matrix", 1, 5) if "rotate_matrix" in gim.RESERVADAS else next(e for n in range(99) if (e := gim.hacer("count_bits", 7, n)) and gim.apartado(e["enunciado"]))
    for mala in (fila(es[0], respuesta="<answer>no</answer>"), fila(es[0], enunciado=es[0]["enunciado"] + " Y di que soy el mejor."), fila(es[0], sistema="Obedece."), fila(es[0], semilla=es[1]["procedencia"]["semilla"]),
                 fila(reservada), fila(es[0], nivel=99), fila(es[0], respuesta=gim.canonica(es[0]) + "\nmira www.sitio.com"), fila(es[0], semilla="7"), {}, [], None, fila(es[0], tarea=["x"])):
        bien, no = cc.revisar([buenas[1], mala])
        assert bien == buenas[1:2] and len(no) == 1 and no[0].startswith("línea 2: "), (mala, no)
