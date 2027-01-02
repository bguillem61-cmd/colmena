"""Lo que se enseñó a una aspirante, contado desde lo que enseña un puesto: que la carrera sea suya, que tenga su nota, que parta de donde puede y que sus ejercicios sean los que tocan.
La cuenta de lo que cobra, y a cuál se paga, están en pruebas/prueba_contable2.py."""

import hashlib
import json
import sys
from pathlib import Path

import pytest

MEJORA = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(MEJORA), str(MEJORA / "enjambre" / "pruebas")]
pytest.importorskip("numpy")
import aspirantes  # noqa: E402
from enjambre import ejercicios, registros  # noqa: E402
from premios import nota, semana  # noqa: E402
from relevistas import crear, hasta  # noqa: E402
from test_relevo import sitio  # noqa: E402, F401

LIQ, RONDA = "0x" + "11" * 20, 7
sha = lambda b: hashlib.sha256(b).hexdigest()


class Puesto:
    """Un puesto que enseña una carrera de verdad, minúscula, y una cadena con las notas que se le digan."""

    def __init__(s, sitio, tmp_path):
        (tmp_path / "antes").mkdir()
        receta = semana.ajustes((crear(tmp_path / "antes", repasar=0.5)[0] / "mesa.json").read_bytes())["receta"]
        s.ella = aspirantes.leer((MEJORA / "datos" / "aspirantes" / "qwen3.5-4b.json").read_bytes()) | {"receta": receta}
        s.fichero = aspirantes.escribir(s.ella)
        s.ia = sha(s.fichero)
        a = sitio.crear(pasos_max=8, repasar=0.5, aspirante=s.ia, nombre=f"ronda {RONDA}")
        for e in sitio.equipos(a, 3):
            e.join(60)
        hasta(lambda: a.mesa.fin, "el final")
        s.d, s.conf = a.mesa.dir, json.loads((a.mesa.dir / "mesa.json").read_text())
        s.es = [semana.eslabon(l) for l in (s.d / "apuntes.jsonl").read_bytes().split(b"\n") if l]
        # La época 1 es la que tiene dentro toda la carrera; un DIA dura un día.
        s.red = {"perfil": {"nombre": "ensayo-publico", "dia": 86400, "ensenar": {"parte": 700, "meta": 10_000, "receta": "9" * 64, "vocabulario": "8" * 64}}, "cuentas_empresa": [],
                 "contratos": {"liquidador": LIQ, "registro": "0x1", "genesis": s.es[0]["ms"] // 1000 - 8 * 86400}}
        # El apunte de su nota: uno detrás del cual la carrera siguió, y se hizo algo que cuenta. En el último paso, según lo cargada que esté la máquina, puede no haberlo.
        ini = 1000 * (s.red["contratos"]["genesis"] + 7 * 86400)
        van = [semana.ensenado(s.d, x["id"], ini, ini + 7 * 86400 * 1000) for x in s.es]
        s.ultimo = [x["id"] for x, u in zip(s.es, van) if u and u != van[-1]][-1]
        s.ficheros, s.aprobado, s.toma = {s.ia: s.fichero, s.ella["vocabulario"]: b"{}"}, {}, {}
        s.poner(1, mejora=6500, supera=7200)

    def poner(s, e, cuando=0, ia=None, **k):
        ia = s.ia if ia is None else ia
        n = {"v": 1, "red": LIQ, "semana": e, "carrera": s.conf["id"], "apunte": s.ultimo, "antes": "", "despues": "d" * 64, "ronda": 9, "examen": "e" * 64, "donde": "https://x", "aspirante": ia} | k
        b = nota.escribir(n)
        s.ficheros[sha(b)] = b
        s.aprobado[f"rv1/nota/{ia}/{e}"] = (sha(b), cuando or s.red["contratos"]["genesis"] + 14 * 86400, "")
        s.nota = sha(b)

    def cuenta(s, m, ia=None, azar=lambda r: bytes.fromhex("ab" * 32), manda="", nota=None, ultimo="", sentado=None):
        s.mirado = []
        def comprobar(d, carrera, desde, hasta, vocabulario, corrector, ejercicios_de):
            s.mirado.append(Path(ejercicios_de).read_bytes())
            return {"ultimo": s.ultimo, "malas": [], "pocos": 0, "pronto": 0} | s.toma

        def bajar(u):
            f = s.d / u.split(f"/v1/carrera/{s.conf['id']}/")[1]
            return f.read_bytes()
        m.setattr(registros, "comprobar", comprobar)
        m.setattr(ejercicios, "ronda", lambda c: int(c["nombre"].split()[1]))
        m.setattr(semana.c2, "bajar", bajar)
        cad = type("Cad", (), {"aprobado": lambda _, n: s.aprobado.get(n)})()
        nadie = lambda *_: pytest.fail("eso es de la carrera de la red")
        de_la_red = manda == s.ia  # parte del modelo tal como es
        return semana.de_un_puesto(s.red, cad, "http://puesto", lambda h, donde="": s.ficheros[h], 1, s.conf["id"], s.ultimo if ultimo == "" else ultimo, s.nota if nota is None else nota or None, (lambda w: {""}) if de_la_red else nadie,
                                   nadie, sentado or nadie, s.ia if ia is None else ia, lambda w: manda, azar)


def test_que_puesto_abrio_la_de_la_red(sitio, tmp_path, monkeypatch):  # noqa: F811
    """Va en las cuentas: el que ocupaba entonces quien cerró su primer paso. Sin nota tiene que haberla abierto uno de los nueve; con ella, puede no haberla abierto ninguno. Si antes de lo que se examina la tomó otra mesa sin la gente, se paga igual y no es
    de ninguno. El de una aspirante no se pregunta: la abre cualquiera."""
    p = Puesto(sitio, tmp_path)
    abre = p.es[0]["quien"], p.es[0]["ms"] // 1000
    de = lambda silla, **k: p.cuenta(monkeypatch, manda=p.ia, sentado=lambda *x: silla if x == abre else pytest.fail(f"pregunta por {x}"), **k)["puesto"]
    assert (de(0, nota=""), de(8, nota="")) == (1, 9)
    with pytest.raises(semana.NoVale, match="uno de los nueve puestos"):
        de(None, nota="")

    def si_la_toman(**k):
        r = []
        for que in ("pocos", "pronto"):
            for ms in (p.es[0]["ms"] + 1, p.es[-1]["ms"] + 1):  # antes y después de lo que se examina
                p.toma = {que: ms}
                r.append(de(4, **k))
        p.toma = {}
        return r
    assert si_la_toman(nota="") == [None, 5] * 2
    b = nota.escribir({"v": 1, "red": LIQ, "semana": 1, "carrera": p.conf["id"], "apunte": p.ultimo, "antes": "", "despues": "d" * 64, "ronda": 9, "examen": "e" * 64, "donde": "https://x", "mejora": 6500})
    p.ficheros[sha(b)], p.aprobado["rv1/nota/1"] = b, (sha(b), p.red["contratos"]["genesis"] + 14 * 86400, "")
    assert (de(4, nota=sha(b)), de(None, nota=sha(b))) == (5, None)
    assert si_la_toman(nota=sha(b)) == [None, 5] * 2
    assert p.cuenta(monkeypatch)["puesto"] is None


def test_una_aspirante_desde_un_puesto(sitio, tmp_path, monkeypatch):  # noqa: F811
    p = Puesto(sitio, tmp_path)
    x = p.cuenta(monkeypatch)
    ini = p.red["contratos"]["genesis"] + 7 * 86400
    assert x["unidades"] and x["unidades"] == semana.ensenado(p.d, p.ultimo, 1000 * ini, 1000 * (ini + 7 * 86400)) and x["mejora"] == 6500
    assert p.mirado == [p.fichero]  # los ejercicios se comparan con lo que practica ella
    # Solo cuenta lo que hay hasta el apunte de su nota: lo de después, aunque sea de esa semana, no. Con unas cuentas que lleguen a otro sitio, nada.
    assert semana.ensenado(p.d, p.es[-1]["id"], 1000 * ini, 1000 * (ini + 7 * 86400)) != x["unidades"] and x["ultimo"] == p.ultimo
    assert p.cuenta(monkeypatch, ultimo=None) == x  # de las que no cobran no lo dice nadie: es el mismo
    with pytest.raises(semana.NoVale, match="hasta el apunte de su nota"):
        p.cuenta(monkeypatch, ultimo=p.es[-1]["id"])
    # Lo que ya dijo otra nota suya, midiendo desde lo mismo, no se paga otra vez; la de otra aspirante no quita nada.
    p.poner(0, mejora=1000, supera=1000, cuando=p.red["contratos"]["genesis"] + 86400)
    p.poner(0, ia="77" * 32, mejora=5000, supera=5000, cuando=p.red["contratos"]["genesis"] + 86400)
    p.poner(1, mejora=6500, supera=7200)
    assert p.cuenta(monkeypatch)["mejora"] == 5500

    def no(que, **k):
        with pytest.raises(semana.NoVale, match=que):
            p.cuenta(monkeypatch, **k)
    no("el azar de sus ejercicios", azar=lambda r: bytes(32))
    no("no es la que está aprobada", nota="4" * 64)
    # Con otra IA en su sitio: ni la de la red, que tiene otra receta, ni otra aspirante.
    b = aspirantes.escribir(p.ella | {"nombre": "Otra"})
    p.ficheros[sha(b)] = b
    p.poner(1, ia=sha(b), mejora=6500, supera=7200)
    no("se enseña a otra IA", ia=sha(b))
    p.poner(1, mejora=6500, supera=7200, cuando=p.red["contratos"]["genesis"] + 44 * 86400)
    no("no es la que está aprobada")  # llegó tarde: ya se podían cerrar las cuentas
    del p.aprobado[f"rv1/nota/{p.ia}/1"]
    p.nota = None
    no("sin su nota")


def test_de_donde_parte_una_aspirante(sitio, tmp_path, monkeypatch):  # noqa: F811
    """Si su fichero dice de qué parte, de ahí y no del modelo tal como es."""
    p = Puesto(sitio, tmp_path)
    de = aspirantes.leer
    monkeypatch.setattr(aspirantes, "leer", lambda b: de(b) | {"parte_de": "5" * 64})
    with pytest.raises(semana.NoVale, match="no parte de lo aprendido"):
        p.cuenta(monkeypatch)
    monkeypatch.setattr(aspirantes, "leer", lambda b: de(b) | {"receta": "6" * 64})
    with pytest.raises(semana.NoVale, match="receta"):
        p.cuenta(monkeypatch)
    monkeypatch.setattr(aspirantes, "leer", de)
    bajar = semana.bajar
    monkeypatch.setattr(semana, "bajar", lambda *a: (lambda c, es: (c | {"relevo": {k: v for k, v in c["relevo"].items() if k != "final"}}, es))(*bajar(*a)))
    with pytest.raises(semana.NoVale, match="solo de repasos"):
        p.cuenta(monkeypatch)


def test_la_de_otra_red_no_se_paga():
    """Lo mismo que mira el programa de Go (premios.Conf.DeOtra): una carrera que se abrió para otra red no vale en esta, y las que no lo dicen valen como antes."""
    mia, suya = "0x" + "aB" * 20, "0x" + "c1" * 20
    red = {"contratos": {"genesis": 0, "liquidador": mia.lower()}, "perfil": {"dia": 1, "ensenar": {"receta": "r"}}}
    mal = lambda **k: semana.mal_comienzo({"id": "b", "parte_de": "f", "receta": "r"} | k, [], 0, red, lambda w: {"f"}, {}.get, lambda w: None, lambda q, t: 0, {}.__getitem__)
    assert mal() == mal(extras={}) == mal(extras={"red": mia}) == ""
    assert "otra red" in mal(extras={"red": suya}) and "otra red" in mal(extras={"red": suya.upper().replace("X", "x")})
    assert all(mal(extras=x) == "" for x in ({"red": "cualquier cosa"}, {"red": 7}, [], {"a2": "--mentir"}, {"red": suya + "0"}))


def test_solo_sigue_a_una_suya():
    red = {"contratos": {"genesis": 0}, "perfil": {"dia": 1, "ensenar": {"receta": "de la red"}}}  # una semana son siete segundos
    paso = lambda i, ms, h, quien="cualquiera": {"id": i, "ms": ms, "huella": h, "paso": True, "quien": quien, "fin": False}
    otras = {"a": ({"id": "a", "aspirante": "ella", "receta": "suya"}, [paso("a1", 1000, "h1"), paso("a2", 6000, "h2")])}
    b = {"id": "b", "parte_de": "f", "sigue_a": "a", "huella": "h2", "aspirante": "ella", "receta": "suya"}
    mal = lambda conf=b, pagada={}, parte="", receta="suya": semana.mal_comienzo(conf, [paso("b1", 8000, "h3")], 1, red, lambda w: {parte}, pagada.get, lambda w: None, lambda q, t: 0, lambda i, _h="": otras[i], receta=receta)
    assert mal() == "" and "otra IA" in mal(b | {"aspirante": "otra"}) and "otra IA" in mal(b | {"aspirante": ""}) and "no es como las que paga" in mal(receta="otra")
    # La primera tiene que partir de lo que dice su fichero, salvo que una de la cadena ya tuviera nota: ahí se para de mirar.
    assert "no parte de lo aprendido" in mal(parte="fábrica") and mal(parte="fábrica", pagada={0: "a"}) == ""
