"""Las reglas de LEEME.md y lo que alguien intentaría para cobrar de más. Cada caso se hace con los dos calculadores."""

import copy
import json
import os
import random
from pathlib import Path

import pytest
from conftest import CUENTAS, SEMANA, TOPE, cuenta

from premios import cadena, copias, reparto
from premios.__main__ import milesimas, ordena_bien

A, B, C, D = CUENTAS.values()


# --- Las reglas ---


def test_solo_cuentan_los_ejercicios_que_ensenan(carrera, dos):
    n = carrera.aporte("a", "1000", "1111", "0000", "0111")
    carrera.repaso(n, "b")
    r = dos(carrera.guardar())
    assert r["unidades"] == {A: 80}  # dos ejercicios de los cuatro, con cuatro respuestas de diez fichas


def test_una_respuesta_cortada_o_vacia_no_es_un_acierto(carrera, dos):
    n = carrera.aporte("a", "1000", "1000", "1000")
    x = carrera.aportes[n]["respuestas"]
    x[0]["r"][0]["x"] = "largo"
    x[1]["r"][0]["f"] = []
    carrera.repaso(n, "b")
    assert dos(carrera.guardar())["unidades"] == {A: 40}


@pytest.mark.parametrize("sin,cuentan", [(0, 0), (1, 4), (2, 8), (3, 8), (40, 8)])
def test_lo_que_nadie_ha_repasado_cuenta_hasta_otro_tanto(carrera, dos, sin, cuentan):
    for _ in range(2):
        carrera.repaso(carrera.aporte("a", "1000", largo=1), "b")  # ocho fichas repasadas
    for _ in range(sin):
        carrera.aporte("a", "1000", largo=1)
    assert dos(carrera.guardar())["unidades"] == {A: 8 + cuentan}


def test_sin_ningun_repaso_bueno_se_cobra_cero(carrera, dos):
    carrera.aporte("a", "1000")
    carrera.repaso(carrera.aporte("b", "1000"), "a")
    r = dos(carrera.guardar())
    assert r["unidades"] == {B: 40} and set(r["pagos"]) == {B}


def test_que_repaso_vale(carrera, dos):
    """No vale el de un equipo de la misma cuenta, ni el de quien no está en la lista, ni uno en el que alguna nota no coincide. Uno que no cuadra lo deja en duda."""
    casos = {"bueno": [("b", True, 1.0)], "de la misma cuenta": [("a2", True, 1.0)], "de nadie": [("z", True, 1.0)], "con una nota distinta": [("b", True, 0.99)],
             "no cuadra": [("b", False, 1.0)], "uno sí y otro no": [("b", True, 1.0), ("c", False, 1.0)], "dos síes": [("b", True, 0.99), ("c", True, 1)]}
    unidades = {}
    for caso, votos in casos.items():
        carrera.historia, carrera.aportes, carrera.repasos = [], {}, []
        n = carrera.aporte("a", "1000")
        for por, bien, iguales in votos:
            carrera.repaso(n, por, bien, iguales)
        unidades[caso] = dos(carrera.guardar(), CUENTAS | {"a2": A})["unidades"].get(A, 0)
    assert unidades == {c: 40 if c in ("bueno", "dos síes") else 0 for c in casos}


def test_lo_que_esta_en_duda_no_ayuda_a_cobrar_lo_demas(carrera, dos):
    n = carrera.aporte("a", "1000")
    carrera.repaso(n, "b", bien=False)
    carrera.repaso(carrera.aporte("a", "1000", largo=1), "b")
    for _ in range(3):
        carrera.aporte("a", "1000")
    assert dos(carrera.guardar())["unidades"] == {A: 4 + 4}


@pytest.mark.parametrize("T,mejora,u", [
    (100, 0, 25_000), (100, 5_000, 62_500), (100, 10_000, 100_000), (100, 12_000, 100_000), (100, -3_000, 25_000),  # la décima parte de la meta
    (1000, 0, 250_000), (1000, 10_000, 1_000_000), (5000, 10_000, 1_000_000), (1, 1, 250), (3, 1, 750)])
def test_cuantas_monedas(T, mejora, u):
    """A mano: presupuesto un millón y meta mil. Una milésima de punto sube la mejora un 0,0075 %, que aquí se pierde al redondear."""
    assert reparto.crear(T, 1_000_000, 1000, mejora) == u


def test_se_reparte_todo_y_lo_que_sobra_va_por_orden_de_direccion(carrera, dos):
    for e, por in ("ab", "bc", "ca"):
        carrera.repaso(carrera.aporte(e, "1000", largo=1), por)
    r = dos(carrera.guardar(), presupuesto="1000", mejora_milesimas=0)  # u = 1000 · 12/1000 · 1/4 = 3; 51 wei entre tres
    assert r["u"] == 3 and r["pagos"] == {A: 17, B: 17, C: 17}
    r = dos(carrera.guardar(), presupuesto="1700", mejora_milesimas=0)  # u = 5: 85 wei, 28 a cada uno y sobra uno
    assert r["u"] == 5 and r["pagos"] == {A: 29, B: 28, C: 28}


def test_si_no_cobra_nadie_la_semana_se_cierra_igual(carrera, dos):
    carrera.aporte("a", "1000")
    r = dos(carrera.guardar())
    assert (r["T"], r["u"], r["pagos"]) == (0, 1, {SEMANA["fondo"]: 17}) and r["texto"].endswith(f"p {SEMANA['fondo']} 0 17 0\n")
    r = dos(carrera.guardar(), presupuesto="0")
    assert (r["u"], r["pagos"], r["raiz"]) == (0, {}, "0x" + "0" * 64)


def test_la_mejora_se_lee_sin_decimales_de_la_maquina():
    assert [milesimas(x) for x in ("5,3", "5.3", "0", "-1,2345", "12", "0,0009")] == [5300, 5300, 0, -1235, 12000, 0]


# --- Lo que intentaría quien quiere cobrar de más ---


def base(carrera):
    """Dos equipos honrados con un aporte repasado cada uno."""
    na, nb = carrera.aporte("a", "1000", "0101"), carrera.aporte("b", "0011")
    carrera.repaso(na, "b")
    carrera.repaso(nb, "a")
    return na, nb


def test_declarar_mas_de_lo_que_se_ha_escrito(carrera, dos):
    na, _ = base(carrera)
    antes = dos(carrera.guardar())
    carrera.aportes[na] |= {"escritas": 10**12, "grupos": 999, "posiciones": 10**12, "bien": 10**9, "hechas": 10**9, "leidas": 10**12}
    carrera.estado["equipos"]["a"] |= {"fichas": 10**12, "huecos": 10**9}
    r = dos(carrera.guardar())
    assert (r["unidades"], r["pagos"]) == (antes["unidades"], antes["pagos"]) == ({A: 80, B: 40}, antes["pagos"])
    assert next(a for a in r["aportes"] if a["nombre"] == na)["declara"] == 10**12  # y se ve


def test_el_mismo_aporte_dos_veces(carrera, dos):
    na, _ = base(carrera)
    antes = dos(carrera.guardar())["pagos"]
    carrera.historia.append({"lr": 1e-4, "aportes": [[na, 1.0, 1.0]]})  # apuntado dos veces
    assert dos(carrera.guardar())["pagos"] == antes
    otro = na.replace("1798000000000001", "1798000000000900")  # el mismo fichero con otro nombre
    carrera.aportes[otro] = copy.deepcopy(carrera.aportes[na])
    carrera.historia.append({"lr": 1e-4, "aportes": [[otro, 1.0, 1.0]]})
    carrera.repaso(otro, "b")
    r = dos(carrera.guardar())
    assert r["pagos"] == antes and len(r["aportes"]) == 2
    carrera.aportes[otro]["seg_escribir"] = 7.5  # cambia algo para que no sea idéntico: los huecos ya están gastados
    r = dos(carrera.guardar())
    assert r["pagos"] == antes and r["aportes"][-1]["huecos_repetidos"] == 2
    for h in carrera.aportes[otro]["huecos"]:  # y si dice que son otros huecos, las respuestas ya han sumado
        h["j"] += 500
    r = dos(carrera.guardar())
    assert r["pagos"] == antes and r["aportes"][-1]["repetidas"] == 80


def test_copiar_a_otro(carrera, dos):
    """Quien llega después con las respuestas de otro no suma nada, y el primero no pierde nada."""
    na, _ = base(carrera)
    antes = dos(carrera.guardar())["unidades"]
    n = carrera.aporte("c", "1000", "0101")
    carrera.aportes[n]["respuestas"] = copy.deepcopy(carrera.aportes[na]["respuestas"])
    carrera.repaso(n, "b")
    assert dos(carrera.guardar())["unidades"] == antes


def test_llegar_tarde_o_quedar_apartado(carrera, dos):
    base(carrera)
    antes = dos(carrera.guardar())
    for x in ({"entra": False}, {"pesos": (0.0, 0.0)}, {"pesos": (1.0, 0.0)}):
        carrera.repaso(carrera.aporte("c", "1000", **x), "a")
    r = dos(carrera.guardar())
    assert r["texto"] == antes["texto"]
    carrera.repaso(carrera.aporte("c", "1000", pesos=(0.71, 0.4)), "a")  # recortado, pero entró: el trabajo está hecho
    assert dos(carrera.guardar())["unidades"][C] == 40


@pytest.mark.parametrize("donde", ["estado", "repasos"])
def test_una_cuenta_expulsada_que_sigue_en_la_lista(carrera, dos, donde):
    """Pierde todo, también lo de antes y lo de sus otros equipos; y los repasos que hizo dejan de valer."""
    na, nb = base(carrera)
    carrera.repaso(carrera.aporte("c", "1000"), "b")
    cuentas = CUENTAS | {"a2": A}
    n2 = carrera.aporte("a2", "1000")
    carrera.repaso(n2, "c")
    assert dos(carrera.guardar(), cuentas)["unidades"] == {A: 120, B: 40, C: 40}
    if donde == "estado":
        carrera.estado["equipos"]["a"]["fuera"] = f"un repaso no cuadra ({na})"
    else:
        carrera.repaso(na, "c", bien=False, fuera="a")
    r = dos(carrera.guardar(), cuentas)
    assert r["unidades"] == {C: 40} and A not in r["pagos"]  # b solo tenía el repaso de a: se queda sin ninguno
    assert f"r {r['aportes'][0]['sha']} {A} {A} 0 0\n" in r["texto"]


def test_lo_de_un_expulsado_no_gasta_lo_de_los_demas(carrera, dos):
    """Si no, bastaría con copiar por adelantado para dejar a otro sin cobrar."""
    n = carrera.aporte("d", "1000")
    base(carrera)
    carrera.aportes[n]["respuestas"] = copy.deepcopy(list(carrera.aportes.values())[1]["respuestas"][:1])
    carrera.aportes[n]["huecos"] = copy.deepcopy(list(carrera.aportes.values())[1]["huecos"][:1])
    carrera.estado["equipos"]["d"]["fuera"] = "un repaso no cuadra"
    assert dos(carrera.guardar())["unidades"] == {A: 80, B: 40}


def test_repetir_respuestas_para_sumar_fichas(carrera, dos):
    n = carrera.aporte("a", "1000", "1000", "1000")
    for g in carrera.aportes[n]["respuestas"]:  # las mismas cuatro en los tres ejercicios
        g["r"] = copy.deepcopy(carrera.aportes[n]["respuestas"][0]["r"])
    carrera.repaso(n, "b")
    assert dos(carrera.guardar())["unidades"] == {A: 40}


GRANDE = 10**30


@pytest.mark.parametrize("cambia", [
    lambda x: x["respuestas"][0]["r"][0]["f"].__setitem__(0, GRANDE),
    lambda x: x["respuestas"][0]["r"][0]["f"].__setitem__(0, 2**31),
    lambda x: x["respuestas"][0]["r"][0]["f"].__setitem__(0, -1),
    lambda x: x["respuestas"][0]["r"][0]["f"].__setitem__(0, 1.0),
    lambda x: x["respuestas"][0]["r"][0]["f"].__setitem__(0, None),
    lambda x: x["respuestas"][0]["r"][0]["f"].__setitem__(0, True),
    lambda x: x["respuestas"][0]["r"][0]["f"].extend(range(TOPE)),
    lambda x: x["respuestas"][0]["n"].__setitem__(0, GRANDE),
    lambda x: x["respuestas"][0]["n"].__setitem__(0, 2),
    lambda x: x["respuestas"][0]["n"].__setitem__(0, 0.5),
    lambda x: x["respuestas"][0]["n"].append(1),
    lambda x: x["respuestas"][0]["r"].extend(x["respuestas"][0]["r"] * 50),
    lambda x: x["respuestas"].extend(x["respuestas"] * 50),
    lambda x: x["huecos"][0].__setitem__("j", GRANDE),
    lambda x: x["huecos"][0].__setitem__("j", "0"),
    lambda x: x.__setitem__("paso", GRANDE),
    lambda x: x.__setitem__("paso", -1),
    lambda x: x.__setitem__("huecos", None),
    lambda x: x.__setitem__("equipo", "b"),
    lambda x: x["respuestas"][0]["r"][0].__setitem__("x", "otro"),
    lambda x: x.__setitem__("kl", float("nan")),
])
def test_numeros_enormes_y_cosas_mal_escritas(carrera, dos, cambia):
    """Ese aporte vale cero entero, y no estropea las cuentas de los demás."""
    base(carrera)
    n = carrera.aporte("a", "1000", "0101")
    carrera.repaso(n, "b")
    cambia(carrera.aportes[n])
    r = dos(carrera.guardar())
    assert r["unidades"] == {A: 80, B: 40} and r["aportes"][-1]["estado"] == "mal escrito"


def test_numeros_enormes_donde_no_se_miran(carrera, dos):
    na, _ = base(carrera)
    carrera.aportes[na] |= {"escritas": 10**4000, "F": [1], "Paso": 9, "RESPUESTAS": []}  # nombres parecidos: no son los suyos
    carrera.estado["equipos"]["a"]["fichas"] = 10**4000
    assert dos(carrera.guardar())["unidades"] == {A: 80, B: 40}


def test_una_linea_que_no_se_entiende_no_para_las_cuentas(carrera, dos):
    """Quien repasa puede mandar un «no es un número»: Python lo escribe y nadie más lo lee."""
    na, _ = base(carrera)
    carrera.repaso(na, "c", bien=False)
    carrera.repasos[-1]["cambiadas"] = float("nan")
    assert dos(carrera.guardar())["unidades"] == {A: 80, B: 40}


def test_si_falta_algo_no_se_hacen_las_cuentas(carrera, dos):
    na, _ = base(carrera)
    d = carrera.guardar()
    (d / "respuestas" / (na.removesuffix(".sobre") + ".json")).unlink()
    assert dos(d) is None
    assert dos(carrera.guardar(), CUENTAS | {"a": "0x" + "0" * 40}) is None
    assert dos(carrera.guardar(), CUENTAS | {"a": "0x1234"}) is None
    assert dos(carrera.guardar(), meta=0) is None


def test_quien_no_esta_en_la_lista_no_cobra(carrera, dos):
    base(carrera)
    n = carrera.aporte("z", "1000")
    carrera.repaso(n, "a")
    r = dos(carrera.guardar())
    assert r["unidades"] == {A: 80, B: 40} and f" {'0x' + '0' * 40} - 2 0\n" in r["texto"]


def test_quien_se_llama_como_su_cuenta_no_necesita_lista(carrera, dos):
    """Así nadie tiene que llevar la lista: cada equipo firma con su cuenta y ese es su nombre."""
    ana, luis = "0x" + "aB" * 20, "0x" + "cd" * 20
    na, nl = carrera.aporte(ana, "1000"), carrera.aporte(luis, "1000", "0001")
    carrera.repaso(na, luis)
    carrera.repaso(nl, ana)
    assert dos(carrera.guardar(), {})["unidades"] == {ana.lower(): 40, luis: 80}
    carrera.repaso(nl, "0x" + "ef" * 20, bien=False, fuera=luis)
    assert dos(carrera.guardar(), {})["unidades"] == {}
    assert dos(carrera.guardar(), {luis: A})["fuera"] == [A]


@pytest.mark.parametrize("cada", [1, 5])
def test_partirse_en_diez_cuentas_no_da_mas(carrera, dos, tmp_path, cada):
    """Con todo repasado sale lo mismo, salvo el redondeo; con uno de cada cinco, menos."""
    for i in range(30):
        n = carrera.aporte("a", "1000", largo=1 + i % 10)
        if i % cada == 0:
            carrera.repaso(n, "b")
    carrera.repaso(carrera.aporte("b", "1000"), "a")
    uno = dos(carrera.guardar(), presupuesto=str(10**27))
    copia, nuevos = copias.partida(carrera.dir, tmp_path / "partida-inventada", "a", 10)
    suyas = {e: cuenta(100 + i) for i, e in enumerate(nuevos)}
    diez = dos(copia, {"b": B} | suyas, presupuesto=str(10**27))
    juntas, u = (sum(diez[k].get(c, 0) for c in suyas.values()) for k in ("pagos", "unidades"))
    assert uno["pagos"][A] > 10**20 and juntas <= uno["pagos"][A] + 28
    assert u == uno["unidades"][A] if cada == 1 else u < uno["unidades"][A]


def test_el_tramposo_inventado(carrera, dos, tmp_path):
    na, nb = base(carrera)
    for _ in range(3):
        carrera.repaso(carrera.aporte("c", "1000", "0100"), "a")
    d = copias.tramposo(carrera.guardar(), tmp_path / "tramposo-inventada", "c")
    r = dos(d)
    assert r["unidades"] == {A: 80, B: 40} and r["fuera"] == [C]
    with pytest.raises(SystemExit):
        copias.tramposo(carrera.dir, tmp_path / "otra", "c")


# --- El segundo reparto ---


def test_segundo_reparto(carrera, dos):
    na, nb = base(carrera)
    nc, nd = carrera.aporte("c", "1000"), carrera.aporte("d", "1000")
    carrera.repaso(nc, "a")
    carrera.repaso(nd, "a")
    r = dos(carrera.guardar(), parecido={na: 0.01, nb: 0.03, nc: -0.5, "otro": 1})  # el de d no se ha medido
    assert r["unidades"] == {A: 80, B: 40, C: 40, D: 40}
    assert r["unidades2"] == {A: 80 * 10_000, B: 40 * 30_000} and sum(r["pagos2"].values()) == 17 * r["u"] and r["pagos2"][B] > r["pagos2"][A]


def test_el_parecido_se_lee_igual_en_los_dos(carrera, dos):
    na, nb = base(carrera)
    for t, millonesimas in (("0.0000019", 1), ("1.9e-6", 1), ("1", 10**6), ("0.123456789012345678901234567890", 123456), ("1e-9", 0), ("-0.0", 0), ("0.1", 10**5), ("1.0E0", 10**6)):
        r = dos(carrera.guardar(), parecido='{"%s": %s, "%s": 0.5}' % (na, t, nb))
        assert r["unidades2"].get(A, 0) == 80 * millonesimas
    for malo in ('"0.5"', "1.5", "true", "null", "1e999", "[1]"):
        assert dos(carrera.guardar(), parecido='{"%s": %s}' % (na, malo)) is None


def test_cuando_se_recomienda_el_segundo():
    m = {"bueno": 0.03, "azar": 0.0002, "copiado": 0.0029, "falso": -0.4}
    assert ordena_bien(m)
    assert not ordena_bien(m | {"copiado": 0.03}) and not ordena_bien(m | {"azar": 0.003}) and not ordena_bien({c: -x for c, x in m.items()})


# --- Lo que no se nos ha ocurrido ---

RAROS = [None, True, False, -1, 0, 1, 2, 7, 1.0, 0.5, 1e30, 2**31 - 1, 2**31, 2**63, GRANDE, "", "1", "a", "b", "eog", [], {}, [1], [[1]], {"f": [1]}, float("nan"), float("inf"), "\ud800".encode("utf-8", "replace").decode()]


def estropear(x, azar):
    """Cambia algo al azar en un sitio cualquiera."""
    while True:
        ks = list(x) if isinstance(x, dict) else range(len(x))
        k = azar.choice(list(ks))
        if isinstance(x[k], (dict, list)) and x[k] and azar.random() < 0.85:
            x = x[k]
            continue
        q = azar.random()
        if q < 0.6:
            x[k] = copy.deepcopy(azar.choice(RAROS))
        elif q < 0.8:
            del x[k]
        elif isinstance(x, list):
            x.insert(k, copy.deepcopy(x[k]))
        else:
            x[azar.choice([str(k).upper(), "f", "n", "fuera", "bien"])] = copy.deepcopy(x[k])
        return


def test_al_azar_los_dos_dicen_siempre_lo_mismo(carrera, dos):
    """Carreras cualesquiera, con cosas cambiadas al azar en lo que manda un equipo, en los repasos, en la historia y en el estado."""
    hechas, cuantas = 0, int(os.environ.get("PREMIOS_CARRERAS", 150))
    for semilla in range(cuantas):
        azar = random.Random(semilla)
        carrera.aportes, carrera.historia, carrera.repasos = {}, [], []
        carrera.estado = {"fin": True, "equipos": {e: {"fuera": "miente" if azar.random() < 0.1 else ""} for e in CUENTAS}}
        nombres = [carrera.aporte(azar.choice([*"abcdz", "0x" + "Ab" * 20]), *("".join(azar.choice("01") for _ in range(4)) for _ in range(azar.randint(1, 4))), largo=azar.randint(0, 12), paso=azar.randint(0, 2),
                                  entra=azar.random() < 0.9, pesos=azar.choice([(1.0, 1.0), (0.5, 0.5), (0.0, 1.0)])) for _ in range(12)]
        for _ in range(8):
            carrera.repaso(azar.choice(nombres), azar.choice("abcdz"), azar.random() < 0.9, azar.choice([1.0, 1, 0.99]), azar.choice(["", "", "", "", "", "", "", "d"]))
        for _ in range(azar.randint(0, 4)):
            donde = azar.choice([carrera.aportes, carrera.aportes, carrera.aportes, carrera.aportes, carrera.repasos, carrera.repasos, carrera.historia, carrera.estado])
            if donde is carrera.aportes:
                donde = donde[azar.choice(nombres)]
                if not donde:
                    continue
            estropear(donde, azar)
        carrera.historia, carrera.repasos = ([x for x in l if x is not None] for l in (carrera.historia, carrera.repasos))
        parecido = {n: round(azar.uniform(-0.2, 1), azar.randint(0, 9)) for n in nombres if azar.random() < 0.8}
        r = dos(carrera.guardar(), CUENTAS | {"b": A} if azar.random() < 0.2 else CUENTAS, parecido, mejora_milesimas=azar.randint(-2000, 12_000), presupuesto=str(azar.choice([1, 10**6, 10**27])))
        hechas += r is not None and bool(r["pagos"])
        if r:
            assert sum(r["pagos"].values()) == 17 * r["u"] and sum(r["pagos2"].values()) in (0, 17 * r["u"])
    assert hechas > cuantas // 3, hechas


def test_el_ejemplo_fijo(dos):
    """El mismo que comprueba Go en interno/premios, con las cifras hechas a mano."""
    d = cadena.RAIZ / "interno" / "premios" / "testdata"
    r = dos(d / "carrera-inventada", json.loads((d / "cuentas.json").read_text()), (d / "parecido.json").read_text(), **json.loads((d / "semana.json").read_text()))
    assert (r["texto"], r["segundo"], r["raiz"] + "\n") == tuple((d / n).read_text() for n in ("resumen.txt", "segundo.txt", "esperado.txt"))
    assert r["pagos"] == {A: 880_600, B: 440_300, "0x" + "ab" * 20: 440_300}


def test_una_carrera_de_verdad_con_su_tramposo(dos):
    """La hizo el enjambre entero (mesa, tres equipos y repasos) con un modelo minúsculo de pesos al azar; «m» es enjambre/mentiroso.py y le pillaron dos."""
    d = Path(__file__).parent / "carrera-enana"
    r = dos(d, {"a": A, "b": B, "m": C})
    declaran = {e: q["fichas"] for e, q in json.loads((d / "estado.json").read_text())["equipos"].items()}
    assert r["fuera"] == [C] and set(r["unidades"]) == {A, B} and declaran["m"] > 0
    ensenan = {e: sum(len(y["f"]) for f in (d / "respuestas").glob(f"*-{e}-*.json") for g in json.loads(f.read_text())["respuestas"] if 0 < sum(g["n"]) < len(g["n"]) for y in g["r"]) for e in "ab"}
    repetidas = {e: sum(a.get("repetidas", 0) for a in r["aportes"] if a["equipo"] == e) for e in "ab"}
    assert r["unidades"] == {A: ensenan["a"] - repetidas["a"], B: ensenan["b"] - repetidas["b"]}
    assert [a["estado"] for a in r["aportes"] if a["equipo"] == "m"] == ["expulsado"]


TROZOS = [b"NaN", b"-0", b"1e2", b"1.0", b"007", b"null", b'"f":[1,2],', b'"n":[1,0,0,0],', b'"equipo":"a",', b'"F":[3],', b" ", b"\r\n", b"\xff", b"\xed\xa0\x80", b"\\ud800", b"\xef\xbb\xbf", b",", b"]", b"{", b"9" * 30]


def test_al_azar_con_los_bytes_cambiados(carrera, dos):
    """Lo mismo, pero estropeando los ficheros por dentro: JSON a medias, nombres repetidos, letras que no existen."""
    for semilla in range(int(os.environ.get("PREMIOS_CARRERAS", 150)) // 2):
        azar = random.Random(-1 - semilla)
        carrera.aportes, carrera.historia, carrera.repasos = {}, [], []
        nombres = [carrera.aporte(azar.choice("abcd"), "1000", "0110", largo=azar.randint(1, 5)) for _ in range(4)]
        for n in nombres:
            carrera.repaso(n, azar.choice("abcd"))
        d = carrera.guardar()
        for _ in range(azar.randint(1, 3)):
            f = azar.choice([*sorted((d / "respuestas").iterdir())] * 2 + [d / n for n in ("repasos.jsonl", "historia.jsonl", "estado.json", "mesa.json")])
            b = f.read_bytes()
            i = azar.choice([azar.randrange(len(b) + 1), *(b.find(x) + 1 for x in (b"{", b"[", b",", b":"))])
            f.write_bytes(b[:i] + azar.choice([*TROZOS, b""]) + b[i + azar.choice([0, 0, 1, 2]):])
        dos(d)
