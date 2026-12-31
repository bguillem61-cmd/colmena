"""Los niveles que suben solos: qué cuenta, qué sale y qué entra, y que a quien abre y a quien paga les sale lo mismo."""

import gzip
import json
import random
import time

import pytest

gim = pytest.importorskip("banco.gimnasio", reason="pide Reasoning Gym")
import aspirantes as asp
from comun import azar_publico as ap
from comun.ficheros import guardar_jsonl
from enjambre import cadena as ca
from enjambre import cuentas as cu
from enjambre import ejercicios as ej
from enjambre import mesa, niveles, registros

MEJORA = ej.SERIE.parents[1]
DIA = 86400
GENESIS = 1_790_000_000
RELOJ = f"{GENESIS}:{7 * DIA}:{DIA}"
AZAR = "5e" * 32


# --- La regla ---


def con(**ns) -> dict:
    return {(t, n): x for t, l in ns.items() for n, x in l.items()}


def test_sale_lo_facil_y_lo_que_se_corta_y_entra_lo_que_ensena():
    lista = {"tareas": {"binary_matrix": [4, 7], "count_bits": [7, 8], "count_primes": [7], "spiral_matrix": [4]}, "sondeo": {"ab": [4, 5], "pool_matrix": [4], "rotate_matrix": [4, 5]}}
    medidas = con(binary_matrix={4: [100, 85, 0], 7: [100, 86, 0]}, count_bits={7: [100, 50, 10], 8: [63, 63, 0]}, count_primes={7: [1000, 0, 99]}, spiral_matrix={4: [64, 54, 6]},
                  ab={4: [80, 60, 7], 5: [80, 61, 0]}, pool_matrix={4: [100, 14, 0]}, rotate_matrix={4: [63, 30, 0], 5: [100, 15, 9]})
    x = niveles.siguiente(lista, medidas, AZAR)
    # 85 justos sigue; 86 sale; 10 cortadas de 100 sale; con 63 respuestas no se decide. De los sondeados, 60 de 80 entra; 61, no; 14 de 100 es demasiado difícil.
    assert x["tareas"] == {"ab": [4], "binary_matrix": [4], "count_bits": [8], "count_primes": [7], "rotate_matrix": [5], "spiral_matrix": [4]}
    probados = {(t, n) for clase in lista.values() for t, ns in clase.items() for n in ns}
    nuevos = [(t, n) for t, ns in x["sondeo"].items() for n in ns]
    assert len(nuevos) == niveles.SONDEO and not probados & set(nuevos) and niveles.vale(x)
    assert niveles.siguiente(lista, medidas, "00" * 32)["sondeo"] != x["sondeo"], "con otro azar, otros"
    assert not {t for t, _ in nuevos} & (gim.RESERVADAS.keys() | gim.VETADAS.keys())


def test_si_quedan_pocas_tareas_sigue_la_de_antes():
    lista = {"tareas": {"binary_matrix": [4], "count_bits": [7], "count_primes": [7], "spiral_matrix": [4]}, "sondeo": {}}
    facil = {(t, 4 if t in ("binary_matrix", "spiral_matrix") else 7): [100, 99, 0] for t in ("binary_matrix", "count_bits")}
    assert niveles.siguiente(lista, facil, AZAR)["tareas"] == lista["tareas"]
    assert niveles.siguiente(lista | {"sondeo": {"ab": [4]}}, facil | {("ab", 4): [80, 40, 0]}, AZAR)["tareas"] == {"ab": [4], "count_primes": [7], "spiral_matrix": [4]}


def test_lo_que_no_puede_ser():
    bien = {"tareas": {"ab": [4, 5]}, "sondeo": {"count_bits": [7]}}
    assert niveles.vale(bien)
    for mal in ({"tareas": {}, "sondeo": {}}, {"tareas": {"n_queens": [1]}, "sondeo": {}}, {"tareas": {"shortest_path": [1]}, "sondeo": {}}, {"tareas": {"ab": [5, 4]}, "sondeo": {}},
                {"tareas": {"ab": [77]}, "sondeo": {}}, {"tareas": {"ab": [4]}, "sondeo": {"ab": [4]}}, {"tareas": {"ab": [True]}, "sondeo": {}}, {"tareas": {"ab": 4}, "sondeo": {}}, {"tareas": [], "sondeo": {}}):
        assert not niveles.vale(mal), mal


def test_uno_de_cada_diez_es_de_sondeo():
    lista = {"tareas": {"binary_matrix": [4], "count_bits": [7]}, "sondeo": {"ab": [4], "count_primes": [7]}}
    es = niveles.fabricar(lista, AZAR, 200)
    de = [e["tipo"] in lista["sondeo"] for e in es]
    assert len(es) == 200 and de[:20] == [True] * 20 and not any(de[20:]), "van delante: los últimos se apartan"
    assert niveles.fabricar(lista | {"sondeo": {}}, AZAR, 50) == gim.pedir(lista["tareas"], 50, f"practica/{AZAR}", "practica", 1), "sin sondeo, los de siempre"


# --- Con registros ---


@pytest.fixture(scope="module")
def suya(tmp_path_factory):
    d = tmp_path_factory.mktemp("suya")
    a = asp.leer((MEJORA / "datos" / "aspirantes" / "qwen3.5-4b.json").read_bytes())
    serie = json.loads(a["serie"])
    man = json.loads(a["manifiesto"])  # un modelo de solo pruebas: a los demás no se les deja practicar tan poco (aspirantes.SERIE)
    man["modelo"] |= {"origen": "solo-pruebas", "bytes": 1000}
    a |= {"manifiesto": asp.compacto(man), "tareas": asp.practica({"binary_matrix": [4, 7], "count_bits": [7], "count_primes": [7], "spiral_matrix": [4]}), "serie": asp.compacto(serie | {"ejercicios": 80, "ajustes": serie["ajustes"] | {"apartar": 0}})}
    (d / "asp.json").write_bytes(asp.escribir(a))
    for f in ("manifiesto", "config"):
        (d / f).write_text(a[f], encoding="utf-8")
    return d


HUELLAS = ["a" * 64, "b" * 64, "c" * 64]  # de los tres pasos
ACIERTA = {"binary_matrix": 4, "count_bits": 8, "count_primes": 6, "spiral_matrix": 2}  # de cada ocho respuestas


def abrir(suya, carpeta, semana: int, azar=AZAR, **mas) -> dict:
    """La carrera de una semana, como la abre el programa: acaba con ella, y sus ejercicios salen de lo que practica."""
    _, tareas, _ = ej.de_quien(suya / "asp.json")
    abre = GENESIS + semana * 7 * DIA + 60
    lista = mas.get("tareas") or {"tareas": tareas, "sondeo": {}}
    carpeta.mkdir(parents=True)
    guardar_jsonl(carpeta / "bolsa.jsonl", niveles.fabricar(lista, azar, 80))
    c = mesa.crear(carpeta / "m", json.loads((suya / "config").read_text()), suya / "manifiesto", [carpeta / "bolsa.jsonl"], None, azar, f"ronda {ap.ronda_en(abre - 30)}",
                   relevo={"azar": "drand", "primera": "0x" + "1" * 40, "desde": 1000 * abre, "hasta": 1000 * (GENESIS + (semana + 1) * 7 * DIA - 3600)}, aspirante=asp.nombre((suya / "asp.json").read_bytes()),
                   **json.loads(json.loads((suya / "asp.json").read_text())["serie"])["ajustes"], **mas)
    return c


def practicar(carpeta, conf, acierta: dict, comprimidas=False) -> None:
    """Tres pasos inventados, bien firmados. El de en medio lleva un aporte que otro dio por bueno, uno que salió mal, uno que nadie miró y uno bueno pero mal escrito; el primero se cerró antes de empezar la
    semana y el tercero, en su último día. `acierta`: de cada ocho respuestas de una tarea, cuántas en el aporte bueno; en los demás, todas."""
    k, banco = cu.Cuenta.nueva(), [json.loads(l) for l in open(carpeta / "banco.jsonl", encoding="utf-8")]
    (carpeta / "respuestas").mkdir(exist_ok=True)
    empieza, acaba, _ = niveles.su_semana(conf, RELOJ)
    n = iter(range(1, 99))

    def aporte(paso, bien, **mal) -> dict:
        nombre = f"{paso:06d}-{k.dir}-{next(n):018d}"
        b = json.dumps({"paso": paso, "huecos": [{"i": i, "j": i} for i in range(len(banco))],
                        "respuestas": [{"e": e["id"], "n": [int(a < bien(e)) for a in range(8)], "r": [{"f": [1], "x": "eog"}] * 8} | mal for e in banco]}).encode()
        f = carpeta / "respuestas" / (nombre + ".json")
        f.with_name(f.name + ".gz").write_bytes(gzip.compress(b)) if comprimidas else f.write_bytes(b)
        return {"nombre": nombre + ".sobre", "cuenta": k.dir, "id": cu.sha(nombre.encode()), "resp": cu.sha(b), "js": [1], "f": "0x", "mv": 0, "paso": paso, "posiciones": 1, "utiles": 1, "ms": 1, "peso": 1, "factor": 1}

    todas = lambda _: 8
    pronto, bueno, malo, solo, roto, tarde = aporte(0, todas), aporte(1, lambda e: acierta[e["tipo"]]), aporte(1, todas), aporte(1, todas), aporte(1, todas, n="todas"), aporte(2, todas)
    repaso = lambda x, bien: {"id": cu.sha(b"r" + x["id"].encode()), "de": x["id"], "por": k.dir, "f": "0x", "bien": bien, "coseno": 1.0, "cambiadas": 0.0, "notas_iguales": 1.0 if bien else 0.5, "razon": 1.0}
    paso = lambda i, ms, aportes, repasos: k.sellar("enjambre/paso", {"v": 1, "mandato": 0, "paso": i, "ms": ms, "carrera": conf["id"], "anterior": conf["id"], "aportes": aportes, "espera": [], "ronda": 1, "base": 0, "repartidos": 1,
                                                                     "segundos": 1, "usados": 1, "lr": 1e-3, "k": 1, "norma": 1, "fin": i == 2, "fuera": [], "cambio": "0" * 64, "huella": HUELLAS[i], "repasos": repasos, "azar": []})
    guardar_jsonl(carpeta / "apuntes.jsonl", [paso(0, empieza - 1, [pronto], [repaso(pronto, True)]), paso(1, acaba - 1, [bueno, malo, solo, roto], [repaso(bueno, True), repaso(malo, False), repaso(roto, True)]),
                                              paso(2, acaba, [tarde], [repaso(tarde, True)])])
    (carpeta / "respuestas" / (pronto["nombre"].removesuffix(".sobre") + ".json" + ".gz" * comprimidas)).unlink()  # las de antes de la semana ya no las guarda nadie


def test_solo_cuenta_lo_que_otro_dio_por_bueno_y_a_tiempo(suya, tmp_path):
    c = abrir(suya, tmp_path / "a", 3)
    practicar(tmp_path / "a" / "m", c, ACIERTA)
    m = niveles.medidas_de(tmp_path / "a" / "m", c, RELOJ, HUELLAS[2])
    assert m.keys() == {("binary_matrix", 4), ("binary_matrix", 7), ("count_bits", 7), ("count_primes", 7), ("spiral_matrix", 4)}
    assert all(b * 8 == r * ACIERTA[t] and not x for (t, _), (r, b, x) in m.items()) and sum(r for r, _, _ in m.values()) == 80 * 8
    assert niveles.su_semana(c, RELOJ) == (1000 * (GENESIS + 3 * 7 * DIA), 1000 * (GENESIS + 4 * 7 * DIA - DIA), 1000 * (GENESIS + 4 * 7 * DIA))
    assert niveles.medidas_de(tmp_path / "a" / "m", c, RELOJ, HUELLAS[0]) == {}, "de quien parte del primer paso no cuenta lo que vino detrás"
    with open(tmp_path / "a" / "m" / "apuntes.jsonl", encoding="utf-8") as f:
        l = f.readlines()
    (tmp_path / "a" / "m" / "apuntes.jsonl").write_text("".join(l[:2]), encoding="utf-8")
    with pytest.raises(niveles.SinMedir, match="no llegan"):
        niveles.medidas_de(tmp_path / "a" / "m", c, RELOJ, HUELLAS[2])
    assert niveles.medidas_de(tmp_path / "a" / "m", c, RELOJ, HUELLAS[1]) == m


def test_quien_paga_exige_la_misma(suya, tmp_path, capsys, monkeypatch):
    """Quien abre la calcula en la carpeta de su mesa; quien paga, en la suya, con las respuestas comprimidas o con lo que apuntó antes de borrarlas."""
    c = abrir(suya, tmp_path / "a", 3)
    practicar(tmp_path / "a" / "m", c, ACIERTA)
    otra = "7c" * 32
    toca = niveles.la_que_toca(tmp_path / "a" / "m", ej.de_quien(suya / "asp.json")[1], RELOJ, HUELLAS[2], otra)
    assert toca["tareas"] == {"binary_matrix": [4, 7], "count_primes": [7], "spiral_matrix": [4]}, "sale lo que ya acierta siempre"
    sigue = {"azar": otra}

    def paga(nombre, tareas, borradas=False):
        """Los puestos guardan cada carrera en una carpeta con su identificador."""
        d = abrir(suya, tmp_path / nombre, 4, **sigue, **({"tareas": tareas} if tareas else {}))
        d |= {"sigue_a": c["id"], "huella": HUELLAS[2]}
        puesto = tmp_path / nombre / "puesto"
        for conf, de in ((c, tmp_path / "a" / "m"), (d, tmp_path / nombre / "m")):
            (puesto / conf["id"]).mkdir(parents=True)
            (puesto / conf["id"] / "mesa.json").write_text(json.dumps(conf))
            (puesto / conf["id"] / "banco.jsonl").write_bytes((de / "banco.jsonl").read_bytes())
        suyo = puesto / c["id"]
        practicar(suyo, c, ACIERTA, comprimidas=True)
        if borradas:
            niveles.apuntar(suyo, suyo, c, RELOJ)
            for f in (suyo / "respuestas").glob("*"):
                f.unlink()
        n = d["nombre"].split()[1]
        registros._los_que_tocan(puesto / d["id"], d, suya / "asp.json", {n: otra}, RELOJ)
        return puesto / d["id"] / "ejercicios.json"

    assert paga("bien", toca).exists() and paga("borradas", toca, borradas=True).exists()
    with pytest.raises(ca.Falsa, match="no es lo que sale"):
        paga("a mi gusto", toca | {"tareas": {"binary_matrix": [7]}})
    with pytest.raises(ca.Falsa, match="no es lo que sale"):
        paga("sin subir", None)
    assert "OJO" not in capsys.readouterr().err
    # Si aquí ya no están las respuestas, no se sabe: se dice, no se niega el pago, y se vuelve a mirar la próxima vez.
    monkeypatch.setattr(niveles, "apuntar", lambda *_: None)
    assert not paga("sin nada", None, borradas=True).exists() and "OJO: no sé" in capsys.readouterr().err


def test_lo_que_sale_distinto_en_cada_ordenador_no_se_practica():
    """El 31-12-2026, en máquinas de verdad, el sondeo cogió figlet_font: cada ordenador fabricó otros ejercicios y nadie pudo enseñar en esa carrera."""
    assert not niveles.vale({"tareas": {"ab": [4]}, "sondeo": {"figlet_font": [5]}}) and not niveles.vale({"tareas": {"figlet_font": [5]}, "sondeo": {}})
    lista = {"tareas": {"ab": [4]}, "sondeo": {}}
    assert not any("figlet_font" in niveles.siguiente(lista, con(ab={4: [100, 50, 0]}), f"{i:064x}")["sondeo"] for i in range(200))
