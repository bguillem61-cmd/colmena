"""Los tipos nuevos: se fabrican siempre igual, su solución se reconoce dicha de varias maneras y una respuesta equivocada nunca vale."""

import datetime as dt
import re

import pytest

from proxima import banco2, tipos
from proxima.correctores2 import contenido, corregir

TODOS = [(n, v) for n, t in tipos.TIPOS.items() for v in t.niveles]


def solucion(e: dict) -> str:
    """La solución, escrita como la escribiría una persona."""
    c, r = e["corrector"], e["parametros"].get("respuesta")
    if c == "fecha/1":
        d = dt.date.fromisoformat(r)
        return f"{d.day} de {tipos.MESES[d.month - 1]} de {d.year}"
    if c == "pareja/1":
        return f"{r[0]} y {r[1]}"
    if c == "orden/1":
        return ", ".join(r)
    if c == "lista/1":
        return "(" + ", ".join(map(str, r)) + ")" if e["familia"].startswith("mapa") else ", ".join(map(str, r)) if e["familia"].startswith("textos") else str(r)
    if c == "json/1":
        return "{" + ", ".join(f'"{k}": "{v}"' for k, v in r.items()) + "}"
    if c == "condiciones/1":
        return cumple(e["parametros"])
    if c == "uno_de/1":
        return r
    return str(r[0]) if isinstance(r, list) else r.replace(".", ",") if c == "numero/1" else r


def cumple(p: dict) -> str:
    """Un texto sin sentido que cumple las condiciones: solo para probar el corrector."""
    silabas = [a + b for a in "bcdfglmnprst" for b in "aeiou"]
    vale = lambda w: not set(p.get("sin_letras", "")) & set(w)
    rellena = [w for w in (a + b for a in silabas for b in silabas) if vale(w)]
    if "elementos" in p:
        return ", ".join(sorted(p["empiezan"] + "a" + w + "ta" for w in rellena[: p["elementos"]]))
    if "iniciales" in p:
        return "\n".join(" ".join([c + "ano"] + rellena[i * 9: i * 9 + p["palabras_por_linea"][0] - 1]) for i, c in enumerate(p["iniciales"]))
    if "frases" in p:
        return " ".join(f"{rellena[i].capitalize()} {rellena[i + 20]}." for i in range(p["frases"] - 1)) + " " + p["acaba"]
    ps = [*p.get("contiene", ()), *rellena]
    return " ".join(ps[: p["palabras"][0]]).capitalize() + "."


@pytest.mark.parametrize("nombre,nivel", TODOS)
def test_tipo(nombre, nivel):
    es = [banco2.fabricar(nombre, "prueba", i, nivel) for i in range(12)]
    assert es == [banco2.fabricar(nombre, "prueba", i, nivel) for i in range(12)] and all(e["nunca_entrenar"] for e in es)
    assert len({e["enunciado"] for e in es}) >= 8
    for e in es:
        assert "```" in e["enunciado"] or not re.search(r" [ad]e? el |[^\n ]  |(?<!\.)\.\.(?!\.)|None|\bnan\b|\{|\}", e["enunciado"]), e["enunciado"]
    for e, otro in zip(es, es[1:]):
        s = solucion(e)
        breves = [s, f"**{s}**", f"{s}."] if e["corrector"] not in ("condiciones/1", "json/1") else [s, f"```\n{s}\n```", f"Aquí tienes:\n\n{s}"]
        for t in breves:
            assert corregir(e, t).robusta, (e["enunciado"], t)
        if e["corrector"] not in ("condiciones/1", "json/1", "orden/1", "lista/1"):
            for t in (f"Lo miro paso a paso.\n\n1. Primero, leo los datos.\n2. Después, hago las cuentas.\n\n**Respuesta:** {s}", f"La respuesta es **{s}**.\n\nSe ve al mirar los datos con calma, uno por uno."):
                assert corregir(e, t).robusta, (e["enunciado"], t)
        # Lo que contesta bien a otro ejercicio no vale para este, salvo que la solución sea la misma
        mala = solucion(otro)
        if e["parametros"] != otro["parametros"] and mala != s and e["corrector"] not in ("orden/1", "condiciones/1"):
            for t in (mala, f"La respuesta es **{mala}**.", f"**Respuesta:** {mala}"):
                assert not corregir(e, t).robusta, (e["enunciado"], t)
        for t in ("", "No lo sé.", "Depende."):
            assert not corregir(e, t).robusta


def test_grupos():
    from banco.familias import FAMILIAS
    nuevos, viejos = {t.grupo for t in tipos.TIPOS.values()}, {f.grupo for f in FAMILIAS.values()}
    assert set(tipos.SE_PARECEN) <= nuevos and {g for gs in tipos.SE_PARECEN.values() for g in gs} <= viejos
    assert nuevos & viejos == {"tabla"}, "solo coincide «tabla», que en el banco de siempre es otra cosa y era demasiado fácil"
    assert not set(tipos.TIPOS) & set(FAMILIAS)


def test_no_se_puede_practicar_con_ellos():
    from entrenar.filtro import origen_malo
    assert all(origen_malo(banco2.fabricar(n, "prueba", 0, t.niveles[0])) == "reservado para exámenes" for n, t in tipos.TIPOS.items())


def test_lo_medido_no_sale_en_un_examen(monkeypatch):
    from proxima import gastadas
    for e in ("calibrar", "calibrar/3", "ver"):
        with pytest.raises(ValueError):
            banco2.para_examen("conteo.menus", e, 0, 1, set())
    vistos, uno = set(), banco2.para_examen("conteo.menus", "examen-9", 0, 1, set())
    monkeypatch.setattr(gastadas, "gastadas", lambda: frozenset({gastadas.huella(uno["enunciado"])}))
    es = [banco2.para_examen("conteo.menus", "examen-9", i, 1, vistos) for i in range(60)]
    assert len({e["enunciado"] for e in es}) == 60 and uno["enunciado"] not in {e["enunciado"] for e in es}


@pytest.mark.parametrize("nombre", banco2.FACILES)
def test_nivel_cuatro(nombre):
    """El nivel 4 sale igual cada vez, es más largo o más grande que el 3 y no deja nada cambiado en el banco."""
    from banco import construir, familias
    antes = familias.largo, familias.mas, construir.FAMILIAS[nombre]
    es = [banco2.fabricar_de_siempre(nombre, "prueba", i, 4) for i in range(10)]
    assert es == [banco2.fabricar_de_siempre(nombre, "prueba", i, 4) for i in range(10)] and len({e["enunciado"] for e in es}) >= 8
    assert (familias.largo, familias.mas, construir.FAMILIAS[nombre]) == antes
    tres = [construir.fabricar(nombre, "prueba", i, banco2._frases(), 3) for i in range(10)]
    assert sum(len(e["enunciado"]) for e in es) > sum(len(e["enunciado"]) for e in tres)
    for e in es:
        s = e["parametros"].get("respuesta")
        t = s if isinstance(s, str) else s[0] if e["corrector"] == "texto/1" else "[" + ", ".join(str(x) if not isinstance(x, list) else "[" + ", ".join(map(str, x)) + "]" for x in s) + "]"
        assert corregir(e, t).robusta, (e["enunciado"], t)


def r(corrector, t, **p):
    return corregir({"corrector": corrector, "parametros": p, "enunciado": ""}, t).robusta


def test_fechas():
    p = {"respuesta": "2027-02-08"}
    for t in ("8 de febrero de 2027", "El lunes 8 de febrero.", "08/02/2027", "Cuento desde el 18 de enero de 2027.\n\nEl último día es el **8 de febrero de 2027**.", "**Respuesta:** 2027-02-08", "The deadline is Monday, February 8, 2027."):
        assert r("fecha/1", t, **p), t
    for t in ("9 de febrero de 2027", "8 de marzo de 2027", "8 de febrero de 2026", "Empieza el 8 de febrero de 2027 y acaba el **9 de febrero de 2027**."):
        assert not r("fecha/1", t, **p), t


def test_uno_de_varios():
    n = {"respuesta": "Diego", "entre": ["Ana", "Diego", "Luis"]}
    for t in ("Diego", "**Diego**", "Diego bebe té.", "**Respuesta:** Diego bebe té.", "La persona que ocupa el puesto 4 es **Diego**.", "1. Ana\n2. Luis\n\nEl tercero es **Diego**.", "Ana no es, así que por eliminación **Diego** tiene el pez.", "Diego\n\nPorque Ana tiene 30 puntos y Luis, 40.\n- Ana: 30\n- Luis: 40"):
        assert r("uno_de/1", t, **n), t
    for t in ("Ana", "Ana o Diego", "Diego no; la respuesta es **Ana**.", "Primero va Diego.\n\nLa respuesta es **Luis**.", "Mario"):
        assert not r("uno_de/1", t, **n), t
    c = {"respuesta": "negra", "entre": ["negra/negro", "roja/rojo", "azul"]}
    assert r("uno_de/1", "Negro", **c) and r("uno_de/1", "Lleva la gorra negra.", **c) and not r("uno_de/1", "roja", **c)
    f = {"respuesta": "B", "entre": ["A", "B", "C"]}
    for t in ("B", "b)", "La fila B", "**Fila B**", "Opción B: es la más barata", "A primera vista parece cara, pero es la **B**."):
        assert r("uno_de/1", t, **f) or t == "b)", t
    for t in ("A", "La fila C", "A y B"):
        assert not r("uno_de/1", t, **f), t
    assert r("uno_de/1", "El padre de Ana es su suegro.", respuesta="suegro", entre=["padre", "suegro"]) and not r("uno_de/1", "sobrina", respuesta="prima", entre=["prima", "sobrina"])


def test_piezas():
    for t in ("4", "**4**", "Te tienen que dar **4 billetes y monedas**.\n\nLa composición exacta es: **1 billete de 10 €, 1 billete de 5 €, 1 moneda de 1 € y 1 moneda de 20 céntimos.**", "Te tienen que dar **2 billetes** (de 10 € y 5 €) y **2 monedas** (de 1 € y 20 céntimos).",
              "### Respuesta final\nTe tienen que dar de vuelta **4** billetes y monedas en total:\n1. Un billete de **5 €**\n2. Un billete de **10 €**", "* 1 billete de 5 €\n* 3 monedas de 1 €\n\nTotal: 4 piezas (1 billete + 3 monedas)."):
        assert r("piezas/1", t, respuesta="4"), t
    for t in ("5", "**3 billetes** y **2 monedas**", "Total: 6 piezas."):
        assert not r("piezas/1", t, respuesta="4"), t


def test_parejas():
    for t in ("2 y 5", "5, 2", "Las frases **2** y **5** se contradicen.", "**2 y 5**\n\nLa frase 2 habla de las 10:00 y la frase 5, de otra hora."):
        assert r("pareja/1", t, respuesta=[2, 5]), t
    for t in ("2", "2, 5 y 7", "2 y 6", "Las frases 1 y 2 se contradicen."):
        assert not r("pareja/1", t, respuesta=[2, 5]), t


def test_orden():
    p = {"elementos": ["medir", "cortar", "lijar"], "antes": [["medir", "cortar"], ["cortar", "lijar"]]}
    for t in ("medir, cortar, lijar", "Medir → cortar → lijar", "1. **Medir**: siempre primero.\n2. **Cortar**: después de medir.\n3. **Lijar**.", "No vale lijar, medir, cortar.\n\nOrden: medir, cortar, lijar"):
        assert r("orden/1", t, **p), t
    for t in ("cortar, medir, lijar", "medir, cortar", "medir, cortar, lijar, medir", "medir, cortar, lijar\n\nMejor así: lijar, medir, cortar"):
        assert not r("orden/1", t, **p), t


def test_condiciones():
    p = {"palabras": [6, 6], "contiene": ["puente"], "lineas": [1, 1]}
    assert r("condiciones/1", "Cruzamos el puente viejo cada mañana.", **p) and r("condiciones/1", '"Cruzamos el puente viejo cada mañana."', **p)
    for t in ("Cruzamos el puente viejo cada día gris.", "Cruzamos el río viejo cada mañana.", "Cruzamos el puente\nviejo cada mañana."):
        assert not r("condiciones/1", t, **p), t
    assert r("condiciones/1", "El tren llega tarde.", palabras=[4, 60], sin_letras="b") and not r("condiciones/1", "El tren llega bien.", palabras=[4, 60], sin_letras="b")
    assert r("condiciones/1", "El niño come.", palabras=[3, 9], sin_letras="z") and r("condiciones/1", "La caña de azúcar", palabras=[3, 9], sin_letras="n"), "la eñe no es una ene"
    l = {"elementos": 4, "empiezan": "a", "alfabetico": True}
    assert r("condiciones/1", "abeja, árbol, arena, azul", **l) and r("condiciones/1", "1. abeja\n2. árbol\n3. arena\n4. azul", **l)
    for t in ("abeja, arena, árbol, azul", "abeja, árbol, arena", "abeja, abeja, arena, azul", "abeja, árbol, barco, azul"):
        assert not r("condiciones/1", t, **l), t
    a = {"iniciales": "SOL", "palabras_por_linea": [2, 3]}
    assert r("condiciones/1", "Siempre brilla alto\nOtra mañana clara\nLuz de abril", **a) and r("condiciones/1", "**S**iempre brilla alto\n**O**tra mañana clara\n**L**uz de abril", **a)
    assert not r("condiciones/1", "Siempre brilla alto\nLuz de abril\nOtra mañana clara", **a) and not r("condiciones/1", "Siempre\nOtra mañana clara\nLuz de abril", **a)
    f = {"frases": 3, "acaba": "Hasta mañana.", "sin_palabras": ["muy"]}
    assert r("condiciones/1", "El mar está en calma. Hay barcos. Hasta mañana.", **f)
    for t in ("El mar está muy en calma. Hay barcos. Hasta mañana.", "El mar está en calma. Hasta mañana.", "Hasta mañana. Hay barcos. El mar está en calma."):
        assert not r("condiciones/1", t, **f), t
    assert contenido("Aquí tienes la frase:\n\n**Hola, mar.**") == "Hola, mar."


def test_miles_y_listas():
    assert r("numero/1", "Tardarás **10.000 meses**.", respuesta="10000") and not r("numero/1", "Tardarás **10.000 meses**.", respuesta="10") and r("numero/1", "Son **1.155**.", respuesta="1155")
    assert r("numero/1", "**Nota final:** **5,36**", respuesta="5.36") and r("numero/1", "Cuesta **170 €**.\n\n*Verificación:* el 40 % es 68 y 170 - 68 = 102.", respuesta="170")
    assert r("numero/1", "### Conclusión\nLa mayor utilidad es **23**.\n\nHay que comprar:\n* 1 lámpara\n* 2 mesas", respuesta="23") and not r("numero/1", "**Conclusión:** son **2**.", respuesta="23")
    for t in ("Lo máximo es **15 €**.\n\nEsto se logra comprando un espejo (42 €) o una silla (40 €).", "**Respuesta:**\nLo máximo es **15 €**.\n\nEsto se logra comprando:\n* 1 lámpara (24 €)\n\n(Total gastado: 41 €; sobran 4 €).", "Hacen falta **15 minutos**.\n\n*(Esto equivale a 0 horas y 15 minutos y 5 segundos)*."):
        assert r("numero/1", t, respuesta="15"), t
    assert not r("lista/1", "Cumplen 292 y 575.\n\n**Resultado:**\n292", respuesta=[292, 575]) and r("lista/1", "**Resultado:**\n292, 575", respuesta=[292, 575])
    assert r("fecha/1", "El límite es el **2 de noviembre de 2026**.\n\n**Razonamiento:**\n1. Aunque el 1 de noviembre es domingo, el lunes es el día 2.", respuesta="2026-11-02")
    assert r("hora/1", "Sale a las **16:25**.\n\n**Explicación:**\n1. Sale a las 16:55.\n2. 16:55 + 25 = 17:20.\n\nPor lo tanto, sale a las **17:20**.", respuesta="17:20")
    assert r("numero/1", "Por lo tanto, **Clara tiene 12 años**.\n\n*Verificación:*\n- Si Clara tiene 12 años, Andrés tiene 21.\n- La suma es 33, que coincide.", respuesta="12")
    assert r("texto/1", "1. **B**: uno menos. Resultado: **A**.\n2. **O**: uno menos. Resultado: **N**.\n\nAl unir las letras, la palabra es **ANA**.", respuesta=["ana"], mayusculas=False, puntuacion=False, ultima_palabra=True)
    assert r("hora/1", "Puede empezar a las **11:00**.\n\nTodos están libres de 11:00 a 12:00.", respuesta="11:00")
    assert r("texto/1", "Seis más uno es ciento siete.", respuesta=["ciento siete"], mayusculas=False, puntuacion=False) and not r("texto/1", "Seis más uno es ciento ocho.", respuesta=["ciento siete"], mayusculas=False, puntuacion=False)


def test_relojes():
    assert r("reloj/1", "Tardo 49 minutos.\n\nLlego a las **09:49:40**.", respuesta="09:49:40") and r("reloj/1", "9:49:40", respuesta="09:49:40") and not r("reloj/1", "09:49:04", respuesta="09:49:40")


def test_silabas():
    """Separación y acento de palabras escogidas para que falle quien no mire hiatos, grupos de consonantes y dígrafos."""
    from proxima.tipos_mas import silabas, tonica
    for w in ("mur-cié-la-go", "ca-mión", "rí-o", "po-e-ta", "a-é-re-o", "cons-truc-ción", "ins-tau-rar", "a-bra-zo", "ex-tra-ño", "gue-rra", "pin-güi-no", "que-so", "ca-lle", "pe-rro", "mu-cha-cho", "trans-por-te", "i-gual", "a-gua",
              "pre-o-cu-pa-ción", "le-í-do", "ba-úl", "cie-lo", "obs-tá-cu-lo", "a-cla-ra", "di-rec-tor", "ac-ción", "al-re-de-dor", "is-la", "cri-sis", "o-í-do", "re-í-a", "ca-ó-ti-co"):
        assert "-".join(silabas(w.replace("-", ""))) == w
    for c, ws in (("aguda", "camión reloj papel mamá azul baúl"), ("llana", "casa examen lápiz río peleas joven dibujos"), ("esdrújula", "murciélago aéreo música caótico obstáculo")):
        for w in ws.split():
            assert tonica(w) == c, w


def test_numeros_en_ingles():
    from proxima.tipos_mas import _en_ingles, _hora_en_ingles
    assert _en_ingles(4382) == "four thousand three hundred and eighty-two" and _en_ingles(100001) == "one hundred thousand and one" and _en_ingles(17) == "seventeen"
    assert _hora_en_ingles(20 * 60 + 35) == "twenty-five to nine in the evening" and _hora_en_ingles(7 * 60 + 15) == "a quarter past seven in the morning" and _hora_en_ingles(13 * 60) == "one o'clock in the afternoon"


def test_numeros_en_letras():
    for n, t in ((21, "veintiuno"), (100, "cien"), (101, "ciento uno"), (1000, "mil"), (21000, "veintiún mil"), (31001, "treinta y un mil uno"), (100000, "cien mil"), (1000000, "un millón"), (2000100, "dos millones cien"), (21021021, "veintiún millones veintiún mil veintiuno")):
        assert tipos.en_letras(n) == t
    assert tipos.romano(1994) == "MCMXCIV"
