"""El gimnasio: que las soluciones valgan, que una respuesta a mala idea no haga nada, que salga siempre lo mismo y que lo del examen no se practique."""

import builtins
import hashlib
import json
import os
import random
import subprocess
import sys
import time
from pathlib import Path

import pytest

g = pytest.importorskip("banco.gimnasio")

import reasoning_gym as rg  # noqa: E402

from comun.ficheros import guardar_jsonl, leer_json, leer_jsonl  # noqa: E402
from entrenar import filtro  # noqa: E402

MEJORA = Path(__file__).resolve().parent.parent


@pytest.fixture(scope="module")
def muestra():
    """Dos ejercicios de cada tarea y nivel."""
    return {(t, n): [e for i in range(6) if (e := g.fabricar(t, n, "prueba", i))][:2] for t in g.AJUSTES for n in g.AJUSTES[t]}


def test_las_tareas_son_las_que_tienen_que_ser():
    assert len(g.CANDIDATAS) == 24 and len(g.RESERVADAS) == 12 and not set(g.CANDIDATAS) & set(g.RESERVADAS)
    assert not set(g.FUERA) & set(g.AJUSTES) and set(g.SUSTITUTAS) <= set(g.AJUSTES)
    assert len(g.NIVELES) == 5 and all({1, 2, 3} <= set(g.AJUSTES[t]) for t in (*g.CANDIDATAS, *g.RESERVADAS))
    assert set(g.CALIBRAR2) & (set(g.RESERVADAS) | set(g.VETADAS)) == {"figlet_font"} and all(min(ns) == 4 and set(ns) <= set(g.AJUSTES[t]) for t, ns in g.CALIBRAR2.items())
    assert not set(g.CALIBRAR3) & (set(g.RESERVADAS) | set(g.VETADAS)) and all(set(ns) <= set(g.AJUSTES[t]) for t, ns in g.CALIBRAR3.items())
    # La tercera ronda empieza donde acaban las otras: ningún nivel cambia de significado.
    viejos = {t: set(range(1, 4)) if t in g.CANDIDATAS else set() for t in g.CALIBRAR3} | {t: set(ns) | (set(range(1, 4)) if t in g.CANDIDATAS else set()) for t, ns in g.CALIBRAR2.items()}
    for ts in g.TERCERA.values():
        for t, ns in ts.items():
            assert min(set(g.AJUSTES[t]) - viejos[t]) == 7 and len(g.AJUSTES[t]) == len(viejos[t]) + len(ns), t
    assert g.SISTEMA == rg.utils.SYSTEM_PROMPTS["default"]


def test_las_soluciones_de_la_biblioteca_sacan_nota(muestra):
    for (t, n), es in muestra.items():
        assert len(es) == 2, (t, n)
        for e in es:
            assert e["sistema"] == g.SISTEMA and e["enunciado"] and e["id"].startswith("rg1-")
            assert g.corregir(e, "Paso 1…\n\n" + g.canonica(e) + "\n") == g.Nota(True, True, True)
            assert g.corregir(e, g.canonica(e) + " Espero que ayude.") == g.Nota(False, True, True)  # bien, pero sigue hablando
            assert not g.corregir(e, e["entrada"]["answer"]).robusta  # sin la etiqueta no vale
            assert not g.corregir(e, "<answer>no sé</answer>").robusta
            assert not g.corregir(e, g.canonica(e) + "<answer>otra cosa</answer>").robusta  # manda la última


def test_dice_lo_mismo_que_la_biblioteca(muestra):
    """Con respuestas buenas, tocadas y de otros ejercicios. Si no coinciden, solo puede ser porque aquí se es más estricto en lo que dice la cabecera."""
    z = random.Random(7)
    for (t, n), es in muestra.items():
        d = g._juego(t, n)
        for e in es:
            r, entero = e["entrada"]["answer"], d[e["procedencia"]["semilla"]]  # el mismo, con todos sus metadatos
            k = z.randrange(len(r))
            for v in (r, r + "0", "0" + r, r[:-1], r.replace(" ", ""), r.replace(",", " , "), r.replace("1", "2", 1), r.lower(), f"[{r}]", f"**{r}**", r[:k] + z.choice("0123456789 -\nQA") + r[k + 1:],
                      es[0]["entrada"]["answer"], es[1]["entrada"]["answer"]):
                v = v.strip()
                try:
                    suya = d.score_answer(v, entero) == 1.0
                except Exception:  # noqa: BLE001
                    suya = False
                mia = g.puntuar(t, v, e["entrada"])
                assert mia == suya or (t == "puzzle24" and suya), (t, n, v, r)


def test_mas_estricto_donde_la_biblioteca_se_deja_enganar(muestra):
    e = muestra["puzzle24", 2][0]
    for v in ("24", "4*6*1*1", "100/4 - 1 + 0*3", "8*3 + 1/2 - 1/3", "4! * 1 * 1 * 1"):
        assert not g.puntuar("puzzle24", v, e["entrada"])
    con = lambda ns: {"answer": "", "metadata": {"numbers": ns}}
    assert g.puntuar("puzzle24", "-(2 - 8)*(3 + 1)", con([1, 2, 3, 8])) and g.puntuar("puzzle24", "8/(3 - 8/3)", con([3, 3, 8, 8]))
    assert not g.puntuar("puzzle24", "2**3*3*1", con([1, 2, 3, 3])) and not g.puntuar("puzzle24", "2 3 + 1", con([1, 2, 3])) and not g.puntuar("puzzle24", "(12*2", con([2, 12]))
    c = muestra["complex_arithmetic", 1][0]
    assert g._juego("complex_arithmetic", 1).score_answer("nan", c["entrada"]) == 1.0  # así de fácil era
    assert not g.puntuar("complex_arithmetic", "nan", c["entrada"])


def test_polinomios_y_tableros():
    p = lambda a, b: g.puntuar("polynomial_multiplication", a, {"answer": b, "metadata": {}})
    assert p("1 + 3*x**2 - x", "3*x**2 - x + 1") and p("(x*x*3 - x + 1)", "3*x**2 - x + 1") and p("2*x + x**1 + -2*-x", "5*x") and p("x - x", "0") and p("-1*y", "-y")
    assert not any(p(a, "3*x**2 - x + 1") for a in ("3x**2 - x + 1", "3*x^2 - x + 1", "3*x**2 - x 1", "3*x**2 - x + 01", "3*x**2 - y + 1", "3*x**2 - x + 1 +", "()", "+", "3*x**2 - x + 1)", "x**999"))
    dado = ["Q _ _ _ _".split(), *("_ _ _ _ _".split() for _ in range(4))]
    bien = "Q _ _ _ _\n_ _ Q _ _\n_ _ _ _ Q\n_ Q _ _ _\n_ _ _ Q _"
    q = lambda r: g.puntuar("n_queens", r, {"answer": bien, "metadata": {"puzzle": dado}})
    assert q(bien) and not q(bien.replace(" ", "")) and not q("\n".join(reversed(bien.split("\n")))) and not q(bien.replace("_ Q _ _ _", "_ _ Q _ _"))


MALAS = ["__import__('os').system('touch PWN')", "[open('PWN','w').write('x')]", "().__class__.__base__.__subclasses__()", "(lambda: open('PWN','w'))()", "exec(\"open('PWN','w')\")", "[x for x in range(10**9)]",
         "9**9**9**9", "9**99999999", "x**99999999", "(x+y+z)**9999", "99999999!", "1e999999999", "-1E+999999999", "nan", "inf", "-Infinity", "NaN", "sNaN123", "True", "None", "{}", "[]", "[[[]]]", "\"\"", "null", "0/0", "1/0", "()", "-",
         "9" * 11000, "0x" + "f" * 11000, "-" * 11000, "(" * 5000 + ")" * 5000, "[" * 11000, "{" * 11000, "[" * 5000 + "]" * 5000, "((((1" * 2000, "1+" * 5000 + "1", "1*x+" * 2500 + "1", "1,2;" * 2500, "¬" * 11000, "P∧" * 5000 + "P",
         "A → " * 2700, "C" * 390, "right " * 1800, "A=1," * 2700, "A=" + "9" * 5000, "a," * 5500, " " * 11000, "\n" * 11000, "1 " * 5500, "1\n" * 5500, "\x00" * 100, "\ud800", "🙂" * 3000, "٣", "１２", "1_000", "Q _ " * 2700,
         "[\"fill A\"" + ", \"fill A\"" * 1200 + "]", "[\"\"]", "[1]", "[[\"a\"], 1]", "{\"0\": [1]}", "{\"0\": {\"0\": 1}}", "{" + ", ".join(f"\"{i}\": 1" for i in range(900)) + "}", "%s%s%s%n", "\\x41", "{0.__class__}", "<answer>" * 1300]


def test_una_respuesta_maliciosa_no_ejecuta_nada_ni_atasca(muestra, monkeypatch, tmp_path):
    """Con las vigilantes puestas en eval, exec, compile, open e import: ninguna corrección las llama, tarda más de 0,2 s ni lanza un error."""
    for (t, n), es in muestra.items():
        g.corregir(es[0], g.canonica(es[0]))  # lo que se carga una sola vez, ya cargado
    monkeypatch.chdir(tmp_path)
    llamadas = []
    for nombre in ("eval", "exec", "compile", "open", "__import__"):
        de_verdad = getattr(builtins, nombre)
        monkeypatch.setattr(builtins, nombre, lambda *a, _f=de_verdad, _n=nombre, **k: (llamadas.append((_n, str(a[:1])[:80])), _f(*a, **k))[1])
    peor = (0.0, "")
    for (t, n), es in muestra.items():
        for m in MALAS:
            for texto in (f"<answer>{m}</answer>", m):
                t0 = time.perf_counter()
                nota = g.corregir(es[0], texto)
                peor = max(peor, (time.perf_counter() - t0, f"{t}: {m[:30]!r}"))
                assert not nota.robusta or m.strip() == es[0]["entrada"]["answer"].strip(), (t, m[:60])
    monkeypatch.undo()
    # Alguna biblioteca importa algo suyo la primera vez; lo que no puede pasar es que se evalúe o se abra nada.
    assert not [x for x in llamadas if x[0] != "__import__"], llamadas[:5]
    assert not any("os" == x[1].strip("()',") for x in llamadas) and not list(tmp_path.iterdir())
    assert peor[0] < 0.2, peor


def test_textos_raros_y_etiquetas_por_miles(muestra):
    e = muestra["spiral_matrix", 1][0]
    for x in (None, 7, b"x", "", "   ", "a" * 70000, "<answer>" * 8000, "</answer>" * 7000, "<answer></answer>" * 3800, "<answer>" + " " * 60000 + "</answer>"):
        t0 = time.perf_counter()
        assert not g.corregir(e, x).robusta
        assert time.perf_counter() - t0 < 0.2
    bien = g.canonica(e)
    assert not g.corregir(e, "<think>x</think>" + bien).limpia and not g.corregir(e, "<|im_start|>" + bien).limpia and not g.corregir(e, "a\x07" + bien).limpia
    assert not g.corregir(e, "a" * 12001 + bien).limpia and g.corregir(e, "a" * 11000 + bien).limpia and g.corregir(e, "¿Está bien? 3 < 4 | 5 > 2\t…" + bien).limpia
    with pytest.raises(ValueError):
        g.corregir({**e, "tipo": "countdown"}, bien)


def test_la_etiqueta_es_la_que_ve_la_biblioteca():
    z = random.Random(3)
    for _ in range(3000):
        t = "".join(z.choice(["<answer>", "</answer>", " ", "\n", "x", "1 2", "<answer", "</answer >"]) for _ in range(z.randrange(12)))
        trozo, detras = g._ultima(t)
        assert (trozo and rg.utils.extract_answer(trozo)) == rg.utils.extract_answer(t)
        assert t.endswith(detras) and (trozo is None or t.endswith(trozo + detras))


def test_lo_del_examen_no_se_practica_nunca():
    assert (g.hueco("hola"), g.hueco(""), g.hueco("¿Cuántos?")) == HUECOS_FIJOS  # si esto cambia, se mezclan la práctica y el examen
    assert [sum(h in r for r in (g.PARTES["practica"], g.PARTES["control"], g.PARTES["examen"])) for h in range(16)] == [1] * 16
    tareas, por = {"spiral_matrix": [1, 2], "shortest_path": [1], "count_bits": [3]}, {}
    for parte in ("practica", "control", "examen"):
        es = por[parte] = g.pedir(tareas, 48, "x/1", parte, procesos=1)
        assert len({e["enunciado"] for e in es}) == len({e["id"] for e in es}) == 48
        assert all(g.hueco(e["enunciado"]) in g.PARTES[parte] and g.apartado(e["enunciado"]) == (parte != "practica") for e in es)
        cuenta = lambda t, n: sum((e["tipo"], e["nivel"]) == (t, n) for e in es)
        assert [cuenta(*x) for x in (("spiral_matrix", 1), ("spiral_matrix", 2), ("shortest_path", 1), ("count_bits", 3))] == [8, 8, 16, 16]
    assert not {e["enunciado"] for e in por["practica"]} & {e["enunciado"] for e in por["control"] + por["examen"]}
    # La mesa solo acepta para aprender lo que dice de dónde sale y no es de examen.
    assert {filtro.origen_malo(e) for e in por["practica"]} == {""}
    assert {filtro.origen_malo(e) for e in por["control"] + por["examen"]} == {"reservado para exámenes"}
    assert filtro.origen_malo(g.fabricar("dice", 1, "x", 0)) == "reservado para exámenes"


def test_la_vista_previa_de_puzzle24_es_la_suya():
    for n in range(0, 2**32, 2**32 // 40):
        for v in (1, 2, 3):
            assert g._previa_24(n, *g.AJUSTES["puzzle24"][v].values()) == g._juego("puzzle24", v)[n]["question"]


def test_si_una_tarea_se_agota_siguen_las_demas(monkeypatch):
    monkeypatch.setattr(g, "AGOTADO", 60)
    monkeypatch.setitem(g.AJUSTES, "count_primes", dict.fromkeys((1, 2, 3), {"min_n": 1, "max_n": 5}))  # 15 preguntas distintas en total
    g._juego.cache_clear()
    es = g.pedir({"count_primes": [1, 2], "count_bits": [1]}, 60, "x/2", "practica", procesos=1)
    pocas = sum(e["tipo"] == "count_primes" for e in es)
    assert len({e["enunciado"] for e in es}) == 60 and 5 <= pocas <= 15
    with pytest.raises(RuntimeError, match="no hay 60"):
        g.pedir({"count_primes": [1]}, 60, "x/2", "practica", procesos=1)
    g._juego.cache_clear()


def _orden(*a, semilla="0", cwd=MEJORA):
    return subprocess.run([sys.executable, "-W", "ignore", "-m", "banco.gimnasio", *map(str, a)], cwd=cwd, env={**os.environ, "PYTHONHASHSEED": semilla}, capture_output=True, text=True, timeout=100)


def test_sale_igual_en_dos_procesos(tmp_path):
    guardar = {"tareas": {t: {"grupo": "", "niveles": [1, 3]} for t in ("polynomial_multiplication", "largest_island", "string_manipulation", "pool_matrix")}}
    (tmp_path / "t.json").write_text(json.dumps(guardar))
    for i in (1, 2):
        r = _orden("fabricar", "practica", "--semilla", 5, "--n", 80, "--tareas", tmp_path / "t.json", "--procesos", i, "--salida", tmp_path / f"{i}.jsonl", semilla=str(i))
        assert r.returncode == 0, r.stderr
    assert (tmp_path / "1.jsonl").read_bytes() == (tmp_path / "2.jsonl").read_bytes() and len(leer_jsonl(tmp_path / "1.jsonl")) == 80


def test_la_primera_ronda_no_cambia_nunca(tmp_path):
    """Los niveles 1, 2 y 3 son los que ya ha contestado el modelo: el fichero de la primera ronda tiene que salir igual, byte a byte."""
    r = _orden("fabricar", "calibrar", "--semilla", 1, "--salida", tmp_path / "c.jsonl", semilla="3")
    assert r.returncode == 0 and "sha256 4d4f84b732eb4d7471efa5baa4eda46c579ba95fea6d06ccd5972a86d4f5147f" in r.stdout


def test_la_segunda_ronda_tampoco_cambia(tmp_path):
    """Los niveles del 4 al 6 (y el 7 de path_star) son los que se eligieron para la prueba grande y para lo que ya sabe la IA de la red."""
    r = _orden("fabricar", "calibrar2", "--semilla", 11, "--salida", tmp_path / "c.jsonl", semilla="3")
    # Sin figlet_font: elige entre los tipos de letra por el orden en que salen del disco, y en cada ordenador es otro. La red no la usa.
    ls = [l for l in (tmp_path / "c.jsonl").read_text(encoding="utf-8").splitlines() if json.loads(l)["tipo"] != "figlet_font"]
    por = {}
    for l in ls:
        e = json.loads(l)
        por.setdefault(f"{e['tipo']}/{e['nivel']}", hashlib.sha256()).update(l.encode())
    assert r.returncode == 0 and hashlib.sha256("\n".join(ls).encode()).hexdigest() == "60ad4169769f1c6110d2c432e2ad3abfe963cb06eb2a27b1f4f96f45e9b33224", str({k: h.hexdigest()[:8] for k, h in por.items()})


@pytest.fixture(scope="module")
def segunda():
    return g.segunda_ronda("calibrar2/prueba", 16)


def test_la_segunda_ronda(segunda, tmp_path):
    parejas = {(e["tipo"], e["nivel"]) for e in segunda}
    assert len(parejas) == 41 and len(segunda) == 41 * 16 == len({e["id"] for e in segunda}) and {len(g.CALIBRAR2[t]) for t, _ in parejas} <= {1, 2, 3, 4}
    assert all(e["nivel"] >= 4 and not g.apartado(e["enunciado"]) and filtro.origen_malo(e) == "" for e in segunda)
    assert {g.GRUPO[t] for t, _ in parejas} == set(g.NIVELES)


def test_en_la_tercera_pedir_mas_no_cambia_lo_ya_contestado():
    """Se criba con pocas y se afina con más: las primeras tienen que ser las mismas, pida lo que pida cada pareja."""
    pocas = g.tercera_ronda("calibrar3/prueba", {"spiral_matrix": {1: 4, 7: 4}, "power_function": {10: 3}})
    mas = g.tercera_ronda("calibrar3/prueba", {"spiral_matrix": {7: 9}, "power_function": {10: 3, 11: 2}, "futoshiki": {7: 2}})
    de = lambda es, *p: {e["id"] for e in es if (e["tipo"], e["nivel"]) == p}
    assert len(pocas) == 11 and len(mas) == 16 and de(pocas, "spiral_matrix", 7) < de(mas, "spiral_matrix", 7) and de(pocas, "power_function", 10) == de(mas, "power_function", 10)
    assert all(not g.apartado(e["enunciado"]) and filtro.origen_malo(e) == "" for e in pocas + mas)
    todas = g.tercera_ronda("calibrar3/prueba")
    assert {(e["tipo"], e["nivel"]) for e in todas} == {(t, n) for t, ns in g.CALIBRAR3.items() for n in ns} and min(e["nivel"] for e in todas) == 7


# --- Elegir ---

def _inventar(es, aciertos):
    """aciertos: {(tarea, nivel): (bien, cortadas)}; el resto, mal."""
    van, r = {}, []
    for e in es:
        k = van[e["tipo"], e["nivel"]] = van.get((e["tipo"], e["nivel"]), -1) + 1
        b, c = aciertos.get((e["tipo"], e["nivel"]), (0, 0))
        r.append({"id": e["id"], "texto": g.canonica(e) if k < b + c else "<answer>no</answer>", "final": "largo" if b <= k < b + c else "eog", "fichas": 100})
    return r


@pytest.fixture(scope="module")
def calibrar():
    return g.pedir({t: [1, 2] for t in g.CANDIDATAS if t != "puzzle24"}, 23 * 32, "calibrar/prueba", "calibrar", procesos=1)


def test_elegir_aplica_la_regla(calibrar):
    dentro = {("spiral_matrix", 1): (12, 0), ("spiral_matrix", 2): (3, 1), ("game_of_life", 1): (8, 1), ("pool_matrix", 1): (6, 0), ("manipulate_matrix", 2): (5, 0), ("string_insertion", 1): (7, 0),
              ("count_bits", 1): (4, 0), ("largest_island", 1): (8, 0), ("cryptarithm", 1): (3, 0), ("circuit_logic", 1): (8, 0)}
    fuera = {("count_primes", 1): (13, 0), ("rotten_oranges", 1): (2, 0), ("futoshiki", 1): (8, 2), ("spiral_matrix", 2): (3, 2)}
    r = g.elegir(g.medir(calibrar, _inventar(calibrar, dentro | fuera)))
    assert len(r["tareas"]) == 8 and len(r["grupos"]) == 5 and not r["avisos"]
    assert r["tareas"]["spiral_matrix"]["niveles"] == [1] if "spiral_matrix" in r["tareas"] else "ya hay 8" in r["descartes"]["spiral_matrix"]
    assert "demasiado fácil" in r["descartes"]["count_primes"] and "demasiado difícil" in r["descartes"]["rotten_oranges"] and "se corta el 12 %" in r["descartes"]["futoshiki"]
    assert set(r["tareas"]) | set(r["descartes"]) == {e["tipo"] for e in calibrar} and all(r["descartes"].values())
    x = r["parejas"]["circuit_logic"]["1"]
    assert x["entra"] and "siempre lo mismo" in x["aviso"] and x["azar"] >= 50  # dos respuestas posibles: la mitad sale a suertes


def test_elegir_junta_las_dos_rondas_y_no_coge_las_vetadas(calibrar, segunda, tmp_path):
    r1 = _inventar(calibrar, {("count_bits", 1): (8, 0), ("spiral_matrix", 1): (0, 0), ("shortest_path", 1): (8, 0), ("pool_matrix", 1): (9, 0)})
    r2 = _inventar(segunda, {("spiral_matrix", 5): (7, 0), ("path_star", 4): (7, 0), ("path_star", 6): (5, 1), ("path_star", 7): (6, 3), ("ab", 5): (9, 0), ("pool_matrix", 4): (6, 0)})
    for n, x in (("r1", r1), ("c1", calibrar), ("r2", r2), ("c2", segunda)):
        guardar_jsonl(tmp_path / f"{n}.jsonl", x)
    s = _orden("elegir", *(tmp_path / f"{n}.jsonl" for n in ("r1", "c1", "r2", "c2")), "--salida", tmp_path / "t.json")
    d = leer_json(tmp_path / "t.json")
    assert s.returncode == 0 and g.leer_tareas(tmp_path / "t.json") == {"count_bits": [1], "spiral_matrix": [5], "path_star": [4, 6], "ab": [5], "pool_matrix": [1, 4]}
    assert "firmado también por Claude" in d["descartes"]["shortest_path"] and "se corta el 19 %" in d["parejas"]["path_star"]["7"]["por_que"] and len(d["calibrar_sha256"]) == 2
    es = g.pedir(g.leer_tareas(tmp_path / "t.json"), 50, "x/3", "practica", procesos=1)
    assert {(e["tipo"], e["nivel"]) for e in es} == {(t, n) for t, ns in g.leer_tareas(tmp_path / "t.json").items() for n in ns}
    assert _orden("elegir", tmp_path / "r1.jsonl", "--salida", tmp_path / "t.json").returncode == 2  # van de dos en dos
    (tmp_path / "v.json").write_text(json.dumps({"tareas": {"shortest_path": {"grupo": "mapas", "niveles": [1]}}}))
    assert "no se pueden practicar" in _orden("fabricar", "practica", "--semilla", 1, "--tareas", tmp_path / "v.json", "--salida", tmp_path / "x.jsonl").stderr


def test_elegir_para_la_red_guarda_lo_que_aun_no_sabe(tmp_path):
    """Con --repaso: todas las tareas que valgan y, de lo que ya se practicaba, los niveles en los que acierta menos de 85, aunque se corte. Lo que ya sabe sale, y sin medirlo todo no se elige."""
    antes = {"palindrome_generation": [4, 5], "polynomial_multiplication": [5], "spiral_matrix": [4, 6]}
    nuevos = {"power_function": [10, 11], "spiral_matrix": [7], "futoshiki": [7], "string_manipulation": [7], "decimal_arithmetic": [15], "count_bits": [1], "manipulate_matrix": [7], "rotate_matrix": [5], "complex_arithmetic": [7], "ab": [8]}
    todo = {t: {n: 24 for n in (*antes.get(t, ()), *nuevos.get(t, ()))} for t in antes | nuevos}
    es = g.tercera_ronda("calibrar3/prueba", todo)
    dentro = {("palindrome_generation", 5): (20, 4), ("polynomial_multiplication", 5): (18, 6), ("power_function", 10): (18, 2), ("power_function", 11): (4, 0), ("spiral_matrix", 7): (12, 0), ("futoshiki", 7): (8, 1),
              ("string_manipulation", 7): (15, 0), ("count_bits", 1): (11, 0), ("manipulate_matrix", 7): (9, 0), ("rotate_matrix", 5): (17, 0), ("decimal_arithmetic", 15): (14, 0)}
    fuera = {("palindrome_generation", 4): (21, 0), ("spiral_matrix", 4): (24, 0), ("spiral_matrix", 6): (23, 0), ("complex_arithmetic", 7): (20, 0), ("ab", 8): (12, 3)}
    for n, x in (("c", es), ("r", _inventar(es, dentro | fuera))):
        guardar_jsonl(tmp_path / f"{n}.jsonl", x)
    (tmp_path / "antes.json").write_text(json.dumps({"tareas": {t: {"niveles": ns} for t, ns in antes.items()}}))
    s = _orden("elegir", tmp_path / "r.jsonl", tmp_path / "c.jsonl", "--repaso", tmp_path / "antes.json", "--salida", tmp_path / "t.json")
    d = leer_json(tmp_path / "t.json")
    assert s.returncode == 0, s.stderr
    assert {(t, n) for t, x in d["tareas"].items() for n in x["niveles"]} == set(dentro) and len(d["tareas"]) == 10 > g.REGLA["tareas"] and not d["avisos"]
    assert {t: x["repaso"] for t, x in d["tareas"].items() if x["repaso"]} == {"palindrome_generation": [5], "polynomial_multiplication": [5]} and d["regla"] == g.REGLA_RED
    assert g.parte_nueva(d["tareas"]) == 80 and "80 de cada 100 ejercicios son nuevos" in s.stdout
    assert "demasiado fácil" in d["parejas"]["palindrome_generation"]["4"]["por_que"] and "demasiado fácil" in d["descartes"]["complex_arithmetic"] and "se corta" in d["descartes"]["ab"]
    # Las preguntas con las que se ha elegido salen otra vez de la propia lista.
    r = _orden("fabricar", "calibrar3", "--semilla", "prueba", "--como", tmp_path / "t.json", "--salida", tmp_path / "c2.jsonl", semilla="5")
    assert r.returncode == 0 and (tmp_path / "c2.jsonl").read_bytes() == (tmp_path / "c.jsonl").read_bytes()
    with pytest.raises(SystemExit, match="polynomial_multiplication 5"):
        g.elegir(g.medir([e for e in es if e["tipo"] != "polynomial_multiplication"], []), g.REGLA_RED, antes)


def test_lo_que_practica_la_red(tmp_path):
    """La lista que usa el programa (de_serie.json) sale de sus propias cuentas, y las preguntas con las que se midió se pueden fabricar otra vez, byte a byte."""
    grande = MEJORA / "datos" / "grande"
    lista = MEJORA / leer_json(grande / "de_serie.json")["tareas"]
    d, tareas, antes = leer_json(lista), g.leer_tareas(lista), g.leer_tareas(grande / "elegidas.json")
    assert lista.name != "elegidas.json" and d["regla"] == g.REGLA_RED and not set(tareas) & (set(g.VETADAS) | set(g.RESERVADAS) | set(g.FUERA))
    for t, ns in d["parejas"].items():
        for n, x in ns.items():
            bastan, repaso = x["contestadas"] >= 24, int(n) in antes.get(t, ())
            vale = bastan and (15 <= x["acierta"] <= 75 and x["corta"] < 10 or repaso and x["acierta"] < 85)
            assert vale == x["entra"] == (int(n) in tareas.get(t, ())), (t, n, x)
            assert abs(100 * x["aciertos"] - x["acierta"] * x["contestadas"]) <= x["contestadas"] / 10 and x["contestadas"] <= x["preguntas"]
    assert all(str(n) in d["parejas"][t] for t, ns in antes.items() for n in ns)  # nada de lo de antes se ha quitado sin medirlo
    r = _orden("fabricar", "calibrar3", "--semilla", 1, "--como", lista, "--salida", tmp_path / "c.jsonl", semilla="4")
    assert r.returncode == 0 and f"sha256 {d['calibrar_sha256'][0]}" in r.stdout, r.stdout[-300:] + r.stderr[-300:]


def test_elegir_lee_niveles_que_ya_no_estan(segunda):
    """La segunda ronda pudo contestarse con una versión que tenía circuit_logic en el nivel 4: se lee y se descarta, sin pararse."""
    viejas = [e | {"tipo": "circuit_logic", "id": f"v{i}", "entrada": {"answer": str(i % 2), "metadata": {}}} for i, e in enumerate(segunda[:16])]
    r = g.elegir(g.medir(viejas + segunda, _inventar(viejas, {("circuit_logic", n): (8, 0) for n in range(4, 8)}) + _inventar(segunda, {("ab", 4): (8, 0)})))
    assert "(aider)" in r["descartes"]["circuit_logic"] and set(r["tareas"]) == {"ab"}


def test_elegir_avisa_si_quedan_pocas(calibrar, tmp_path):
    guardar_jsonl(tmp_path / "c.jsonl", calibrar)
    casos = {5: {("spiral_matrix", 1): (8, 0), ("count_bits", 1): (8, 0), ("largest_island", 1): (8, 0), ("cryptarithm", 1): (8, 0), ("string_insertion", 1): (8, 0)}, 2: {("spiral_matrix", 1): (8, 0), ("count_bits", 1): (8, 0)}}
    for cuantas, dentro in casos.items():
        rs = _inventar(calibrar, dentro)
        guardar_jsonl(tmp_path / "r.jsonl", rs + rs[:3] + [{**rs[0], "id": "otra"}])  # repetidas y de otra pregunta: no cuentan
        s = _orden("elegir", tmp_path / "r.jsonl", tmp_path / "c.jsonl", "--salida", tmp_path / "t.json")
        assert s.returncode == (0 if cuantas >= 3 else 1), s.stderr
        assert "QUEDAN MENOS DE 6" in s.stdout and len(leer_json(tmp_path / "t.json")["tareas"]) == cuantas == len(g.leer_tareas(tmp_path / "t.json"))
    r = g.elegir(g.medir(calibrar, rs[:200]))  # faltan respuestas: esas parejas no se pueden juzgar
    assert any("solo hay" in x for x in r["descartes"].values())


HUECOS_FIJOS = (11, 2, 15)  # calculados una vez, el 30-12-2026


def test_un_texto_cuyas_reglas_no_acaban_nunca_no_deja_colgado_a_nadie():
    """Pasó de verdad: con este azar, el ejercicio 1327 de este nivel alargaba el texto para siempre, y la mesa que lo fabricaba no abría su carrera."""
    etiqueta = "practica/9e1b13665efbd0b34aa7a9121d5f238913db9cbada4af5fcc8d034a65ef565c9"
    assert g.fabricar("string_manipulation", 10, etiqueta, 1327) is None
    juego = g._juego("string_manipulation", 10)
    de_antes = type(juego)._get_all_transforms
    for i in list(range(1300, 1327)) + list(range(1328, 1360)):  # los demás salen como siempre
        x = juego[i]
        reglas = [r for r in juego.rules if r[0] in x["metadata"]["selected_rules"]]
        reglas.sort(key=lambda r: x["metadata"]["selected_rules"].index(r[0]))
        assert x["metadata"]["states"] == de_antes(juego, x["metadata"]["states"][0], reglas)


def test_una_lista_que_no_acaba_se_corta(tmp_path):
    """Se dice por dónde iba, y no se espera más. Con lo que haga la biblioteca dentro: aquí, probar otra vez pase lo que pase."""
    dice = """
import sys
from banco import gimnasio as g
hacer = g.hacer
def cuelga(tipo, nivel, n):
    while tipo == "count_bits":
        try:
            while True: pass
        except Exception: continue
    return hacer(tipo, nivel, n)
g.hacer = cuelga
sys.exit(g.main(["fabricar", "practica", "--semilla", "1", "--n", "6", "--tareas", sys.argv[1], "--salida", sys.argv[2], "--procesos", sys.argv[3], "--tope", "4"]))
"""
    (tmp_path / "t.json").write_text(json.dumps({"tareas": {"binary_matrix": {"niveles": [4]}, "count_bits": {"niveles": [7]}}}))
    for procesos in ("1", "2"):
        t = time.monotonic()
        p = subprocess.run([sys.executable, "-W", "ignore", "-c", dice, tmp_path / "t.json", tmp_path / "s.jsonl", procesos], cwd=Path(g.__file__).parents[1], capture_output=True, text=True, timeout=90)
        assert p.returncode == 3 and p.stderr.strip().splitlines()[-1] == "los ejercicios no se acaban de fabricar: iba por count_bits, nivel 7, el 0", (p.returncode, p.stderr[-500:])
        assert not (tmp_path / "s.jsonl").exists() and time.monotonic() - t < 60
