"""La semana, contada desde la cadena de una carrera de verdad en un solo proceso; las dos ramas de una carrera partida; y la nota. El otro calculador se compara en pruebas/diferencial.py."""

import json
import shutil
import sys
from pathlib import Path

import pytest

MEJORA = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(MEJORA), str(MEJORA / "enjambre" / "pruebas")]
pytest.importorskip("numpy")
from premios import nota, ramas, reparto, semana  # noqa: E402
from relevistas import hasta  # noqa: E402
from test_relevo import sitio  # noqa: E402, F401


@pytest.fixture
def carrera(sitio):  # noqa: F811
    a = sitio.crear(pasos_max=8, repasar=0.5)
    for e in sitio.equipos(a, 3):
        e.join(60)
    hasta(lambda: a.mesa.fin, "el final")
    return a.mesa.dir


def test_la_carrera_entera_da_lo_mismo_por_los_dos_caminos(carrera, monkeypatch):
    """Con los registros de siempre (historia, repasos y estado) y con la cadena sola salen las mismas unidades, y partiendo el tiempo en dos no se pierde ni se inventa ningún aporte."""
    ls = [l for l in (carrera / "apuntes.jsonl").read_bytes().split(b"\n") if l]
    es = [semana.eslabon(l) for l in ls]
    ultimo, fin = es[-1]["id"], es[-1]["ms"] + 1
    u = semana.ensenado(carrera, ultimo, 0, fin)
    antes = reparto.calcular(carrera, {}, {"epoca": 1, "liquidador": "0x" + "1" * 40, "fondo": "0x" + "2" * 40, "presupuesto": 10**20, "meta": 10**6, "mejora_milesimas": 0})
    # Con la cadena se sabe además qué no se ha podido repasar, y eso no cuenta: lo del último paso, que no llega a sortearse. Se mira en la cadena hasta el último en el que entró algo: con el ordenador cargado, los de
    # después se pueden quedar vacíos.
    vistos, conf = {r[0] for e in es for r in e["repasos"]}, semana.ajustes((carrera / "mesa.json").read_bytes())
    corta = es[:max(i for i, e in enumerate(es) if e["aportes"]) + 1]
    final, hasta_ahi = {x["id"] for x in corta[-1]["aportes"]}, lambda: semana.ensenado(carrera, corta[-1]["id"], 0, corta[-1]["ms"] + 1)
    sin_final = hasta_ahi()
    assert final and not final & semana.sin_tocar(conf, corta)
    assert u and set(u) == set(antes["unidades"]) and all(n <= antes["unidades"][c] for c, n in u.items()) and (u != antes["unidades"] or final <= vistos | semana.sin_tocar(conf, es))
    with monkeypatch.context() as m:
        m.setattr(semana, "sin_tocar", lambda conf, es: {x["id"] for e in es for x in e["aportes"]})
        assert semana.ensenado(carrera, ultimo, 0, fin) == antes["unidades"]
        con_final = hasta_ahi()
        assert sin_final != con_final and all(n <= con_final[c] for c, n in sin_final.items())
    medio = es[4]["ms"]
    dentro = lambda a, b: {x["nombre"] for e in es if a <= e["ms"] < b for x in e["aportes"]}
    assert dentro(0, medio) | dentro(medio, fin) == dentro(0, fin) and not dentro(0, medio) & dentro(medio, fin)
    # Quien pone una nota falsa pierde todo lo de esa semana, y nada de la otra.
    malo = next(x for e in es if e["ms"] < medio for x in e["aportes"])
    assert malo["cuenta"] not in semana.ensenado(carrera, ultimo, 0, medio, [malo["nombre"]])
    assert semana.ensenado(carrera, ultimo, medio, fin, [malo["nombre"]]) == semana.ensenado(carrera, ultimo, medio, fin)
    assert not set(u) & set(semana.ensenado(carrera, ultimo, 0, fin, no_cobra=lambda c: True))
    # Sin un fichero, o con otro, no hay cuentas.
    cuenta = next(x["nombre"] for e in es for x in e["aportes"] if x["pesa"] and x["id"] in vistos)
    f = carrera / "respuestas" / (cuenta.removesuffix(".sobre") + ".json")
    b = f.read_bytes()
    for x in (b + b" ", None):
        f.unlink() if x is None else f.write_bytes(x)
        with pytest.raises(semana.NoVale):
            semana.ensenado(carrera, ultimo, 0, fin)
    f.write_bytes(b)
    with pytest.raises(semana.NoVale, match="no está el último"):
        semana.ensenado(carrera, "a" * 64, 0, fin)


def test_la_receta_no_cambia_con_lo_de_cada_semana(carrera):
    c = json.loads((carrera / "mesa.json").read_text())
    def con(**k):
        x = {n: v for n, v in c.items() if n != "id"} | k
        return semana.ajustes(json.dumps(x | {"id": semana.huella(x)}, indent=1).encode())["receta"]
    igual = con()
    assert igual == con(nombre="otra", azar="ab" * 32, banco="b" * 64, ejercicios=9, parte_de="c" * 64, sigue_a="d" * 64, huella="e" * 64, ajustes=c["ajustes"] | {"minutos": 7.5, "segundos": 900.0, "lr": 1e-5, "huecos": 3}, relevo=c["relevo"] | {"primera": "0x" + "9" * 40, "desde": 5})
    for k, v in (("repasar_cada", 50), ("respuestas", 16), ("max_fichas", 9999), ("repetir", "si" if c["ajustes"]["repetir"] == "no" else "no"), ("cambiadas_max", 1.0), ("objetivo", "otro")):
        assert igual != con(ajustes=c["ajustes"] | {k: v}), k
    assert igual != con(ajustes=c["ajustes"] | {"coseno_min": 0.1}) and igual != con(manifiesto="d" * 64) and igual != con(relevo=c["relevo"] | {"ventana": 1})
    with pytest.raises(semana.NoVale):
        semana.ajustes(json.dumps(c | {"nombre": "cambiado"}).encode())


def test_de_donde_parte_una_carrera():
    """La ficha del modelo mejorado de la red dice de qué fichero sigue una carrera, que no es el que abre el motor."""
    red1 = json.loads((MEJORA.parent / "spec/manifiestos/qwen3.6-35b-a3b-red-1.json").read_text())
    p = red1["parche"]
    assert p["aprendido"] != p["sha256"] and semana.parten([red1]) == {p["aprendido"]}
    assert semana.parten([{}, {"parche": None}, {"parche": {"sha256": "AB"}}]) == {"", "ab"}


def test_de_donde_puede_seguir_una_carrera():
    """Los mismos casos que mira el calculador de Go. Miles más, al azar: pruebas/encadenar.py."""
    sys.path.append(str(Path(__file__).parent))
    import comienzos
    l = comienzos.hechos()
    assert len(l) >= 30 and [x["nombre"] for x in l if comienzos.decide(x) != x["sale"]] == []


def test_lo_que_nadie_ha_podido_repasar_no_cuenta():
    """A qué aportes no les tocó repaso lo dice la propia cadena, en carreras inventadas que cumplen sus reglas. Miles más: python3 premios/pruebas/sorteos.py 5000."""
    sys.path.append(str(Path(__file__).parent))
    import sorteos
    dice = [sorteos.igual(s) for s in [*range(150), 268]]
    assert all(bien for bien, _, _ in dice) and sum(n for _, n, _ in dice) > 1000
    assert set().union(*(p for _, _, p in dice)) == {"azar que tarda", "un voto en contra", "un expulsado", "uno que esperaba y entra", "un repaso que no hace nadie", "nueve seguidos sin que le toque", "repaso seguro por lo que lleva librado"}


def test_dos_ramas(carrera, tmp_path):
    """Gana la que tiene detrás a quien ya trabajaba; una que no cumple las reglas pierde siempre, y da igual cuál se conociera antes."""
    ls = (carrera / "apuntes.jsonl").read_bytes().splitlines(keepends=True)
    conf = json.loads((carrera / "mesa.json").read_text())
    (tmp_path / "entera").write_bytes(b"".join(ls))
    (tmp_path / "corta").write_bytes(b"".join(ls[:5]))
    (tmp_path / "rota").write_bytes(b"".join(ls[:3] + ls[4:]))
    e = lambda a, b: ramas.elegir(conf, tmp_path / a, tmp_path / b)["mejor"]
    assert [e(*x) for x in (("entera", "corta"), ("corta", "entera"), ("entera", "rota"), ("rota", "corta"), ("rota", "rota"))] == ["una", "otra", "una", "otra", "una"]


def test_la_nota(tmp_path):
    pytest.importorskip("reasoning_gym")
    import hashlib
    import subprocess
    d, azar = tmp_path / "examen", hashlib.sha256(b"azar").hexdigest()
    subprocess.run([sys.executable, str(MEJORA.parent / "pruebas" / "examen_de_mentira.py"), str(d), "100", azar], check=True, timeout=120)
    c = nota.cuenta(d, 100, azar, ensayo=True)
    assert c["preguntas"] == 200 and c["antes"] == 50 and c["despues"] == 62.5 and 7000 < c["mejora"] < 9000
    for mal, ronda, a, ensayo in (("de verdad", 100, azar, False), ("otra ronda", 101, azar, True), ("otro azar", 100, "0" * 64, True)):
        with pytest.raises(nota.NoSale):
            nota.cuenta(d, ronda, a, ensayo)
            raise AssertionError(mal)
    # Cambiar una pregunta, o quitar una respuesta, se ve. Si falta una, cuenta en contra.
    f = d / "respuestas/ensenado/respuestas.jsonl"
    ls = f.read_text().splitlines(keepends=True)
    f.write_text("".join(ls[1:]))
    assert nota.cuenta(d, 100, azar, True)["mejora"] < c["mejora"]
    f.write_text("".join(ls))
    p = d / "examen-grande.jsonl"
    b = p.read_text()
    p.write_text(b.replace('"n":1', '"n":2', 1) if '"n":1' in b else b.replace('"n":2', '"n":1', 1))
    m = json.loads((d / "examen-grande.meta.json").read_text())
    (d / "examen-grande.meta.json").write_text(json.dumps(m | {"sha256": hashlib.sha256(p.read_bytes()).hexdigest()}))
    with pytest.raises(nota.NoSale, match="las preguntas no son"):
        nota.cuenta(d, 100, azar, True)
    p.write_text(b)
    # El paquete sale siempre igual, y se abre con lo mismo.
    assert nota.empaquetar(d) == nota.empaquetar(shutil.copytree(d, tmp_path / "copia"))
