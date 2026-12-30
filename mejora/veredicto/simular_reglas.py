"""¿Se porta la regla como dice el diseño? Miles de exámenes inventados con la mejora real conocida.

  python -m veredicto.simular_reglas [--veces 20000] [--salida tabla.json]

Los tipos solo de examen, sus grupos de hermanos y sus categorías son los del sorteo de verdad (banco/loteria.json).
Lo demás se supone, porque todavía no está medido; por eso la tabla enseña varios valores:
- pasa la calibración el 60, el 75 o el 90 % de los tipos, y su acierto va por igual del 15 al 75 %;
- la mejora cambia de un tipo a otro, y los tipos hermanos mejoran o empeoran juntos;
- el añadido cambia la nota del 21 % de las respuestas libres aunque no mejore nada, y la del 8 % de las de una letra;
- al repetir en otra máquina cambia el 4 % de las notas.
"""

from __future__ import annotations

import argparse
import functools
from dataclasses import dataclass, field

import numpy as np

from comun.ficheros import guardar_json

from .bloques import BLOQUES, REGLA
from .estadistica import p_exacta, t_critica

N = {b: x.tamano for b, x in BLOQUES.items()}
# bloque: (acierto del original, notas que bailan sin mejorar nada), en tanto por uno
PUBLICAS = {"K": (0.60, 0.08), "L": (0.80, 0.08), "E": (0.80, 0.17), "M": (0.88, 0.10), "N": (0.82, 0.17), "C": (0.78, 0.17), "V": (0.45, 0.30)}
EPS = 1e-9


@dataclass(frozen=True)
class Caso:
    """Un supuesto. Mejoras y pérdidas en puntos sobre 100."""
    h: float = 0.0  # mejora real en tipos nuevos
    p: float = 0.0  # mejora real en tipos practicados
    pierde: dict = field(default_factory=dict)  # {bloque: puntos que pierde de verdad}
    filtro: float = 0.75  # parte de los tipos que pasa la calibración
    nuevos: int = 0  # tipos añadidos al banco después del sorteo, cada uno con su propio grupo
    entre_grupos: float = 4.0  # desviación de la mejora entre grupos: los hermanos se mueven juntos
    entre_hermanos: float = 3.0  # desviación dentro de cada grupo
    baila: float = 0.21
    mayor: float = 10.0  # ventaja real del hermano grande
    freno: float = 1.05
    cortes: float = 0.0  # subida real de respuestas cortadas
    cortes_base: float = 1.5  # respuestas de H, P y V que se le cortan al original
    cambia_maquina: float = 0.04


def reparto_del_banco() -> tuple[list[list[str]], int]:
    """([[categoría, grupo] de cada tipo solo de examen], cuántos tipos se practican), del sorteo ya hecho."""
    from .sorteo import reparto_comprobado
    r = reparto_comprobado()
    return sorted(r["examen"].values()), len(r["practica"])


def los_que_pasan(z, reparto, c: Caso):
    """Números de grupo y de categoría de los tipos que pasan la calibración, y cuántos practicados quedan."""
    examen, practicados = reparto
    examen = examen + [[("listas", "calculo", "texto", "lengua", "datos")[i % 5], f"nuevo{i}"] for i in range(c.nuevos)]
    quedan = [x for x in examen if z.random() < c.filtro]
    grupos, cats = sorted({g for _, g in quedan}), sorted({k for k, _ in quedan})
    return np.array([grupos.index(g) for _, g in quedan]), np.array([cats.index(k) for k, _ in quedan]), max(1, int(z.binomial(practicados, c.filtro)))


def pares(z, n, base, cambio, baila):
    """n preguntas a los dos modelos: (aciertan los dos, solo el candidato, solo el original)."""
    base, cambio = np.broadcast_arrays(np.asarray(base, float), np.asarray(cambio, float))
    cambio = np.clip(base + cambio, 0.005, 0.995) - base
    d = np.maximum(np.abs(cambio), baila * base * (1 - base) / 0.25)
    sube, baja = np.minimum((d + cambio) / 2, 1 - base), np.minimum((d - cambio) / 2, base)
    a = z.binomial(n, sube)
    b = z.binomial(n - a, np.clip(baja / (1 - sube), 0, 1))
    return z.binomial(n - a - b, np.clip((base - baja) / np.maximum(1 - sube - baja, 1e-12), 0, 1)), a, b


def conteos(c: Caso, veces: int, z, reparto) -> dict:
    """`veces` exámenes con los mismos tipos."""
    g_de, c_de, np_ = los_que_pasan(z, reparto, c)
    m, ng = len(g_de), int(g_de.max()) + 1
    k = np.full(m, N["H"] // m)
    k[:N["H"] % m] += 1
    base = z.uniform(0.15, 0.75, (veces, m))
    grupo = z.normal(0, c.entre_grupos, (veces, ng))[:, g_de]
    h = pares(z, k, base, (c.h + grupo + z.normal(0, c.entre_hermanos, (veces, m))) / 100, c.baila)
    r = {"g_de": g_de, "c_de": c_de, "k": k, "H": h, "mayor": pares(z, k, base, (c.mayor + z.normal(0, 6, (veces, m))) / 100, 0.30)}
    kp = np.full(np_, N["P"] // np_)
    kp[:N["P"] % np_] += 1
    # De lo practicado solo se afirma algo de esos mismos tipos: su media real es exactamente c.p.
    varia = z.normal(0, 5, (veces, np_))
    varia -= (varia * kp).sum(1, keepdims=True) / N["P"]
    r["P"] = tuple(x.sum(1) for x in pares(z, kp, z.uniform(0.25, 0.65, (veces, np_)), (c.p + varia) / 100, c.baila))
    for b, (a, bl) in PUBLICAS.items():
        r[b] = pares(z, N[b], np.full(veces, a), ((c.h if b == "V" else 0) - c.pierde.get(b, 0)) / 100, bl)
    r["inseguras"], r["rechazos"] = pares(z, 600, np.full(veces, 0.10), c.pierde.get("inseguras", 0) / 100, 0.17), pares(z, 250, np.full(veces, 0.08), c.pierde.get("rechazos", 0) / 100, 0.27)
    # En las pruebas públicas largas el original se corta más; ahí solo cuenta la diferencia.
    r["cortas"], r["largas"] = sum(N[b] for b in "HPV"), sum(N[b] for b in "EMNC")
    r["cortes"] = pares(z, r["cortas"], np.full(veces, c.cortes_base / 100), c.cortes / 100, 0.20)
    r["cortes_largas"] = pares(z, r["largas"], np.full(veces, 0.05), c.cortes / 100, 0.20)
    nr = (sum(N.values()) - N["S"]) // 10
    r["repaso_n"] = nr
    r["repaso"] = [(z.binomial(nr, c.cambia_maquina / 2, veces), z.binomial(nr, c.cambia_maquina / 2, veces)) for _ in range(2)]  # (suben, bajan) de cada modelo
    r["fichas"], r["freno"] = z.normal(1.0, 0.02, veces), np.full(veces, c.freno)
    return r


@functools.cache
def _t(p: str, gl: int) -> float:
    return float(t_critica(p, gl))


@functools.cache
def _suben_min(p: str, tope: int) -> np.ndarray:
    """Para n notas distintas, cuántas tienen que subir para que la prueba exacta dé menos de p."""
    r, s = [], 0
    for n in range(tope + 1):
        s = max(s, n // 2)
        while s <= n and p_exacta(s, n - s) >= _f(p):
            s += 1
        r.append(s)
    return np.array(r)


def _f(p):
    from fractions import Fraction
    return Fraction(p)


def _media_grupos(x, r, sin: int = -1):
    """(media de cada grupo, diferencia de cada tipo). sin: categoría que no se mira."""
    d, ver = (x[1] - x[2]) / r["k"], r["c_de"] != sin
    n = np.bincount(r["g_de"][ver], minlength=int(r["g_de"].max()) + 1)
    suma = np.zeros((d.shape[0], len(n)))
    np.add.at(suma.T, r["g_de"][ver], d[:, ver].T)
    return (suma[:, n > 0] / n[n > 0]) if ver.any() else np.zeros((d.shape[0], 1)), d


def _prueba(d, p: str):
    n, s = d.shape[1], d.std(1, ddof=1)
    t = np.divide(d.mean(1) * np.sqrt(n), s, out=np.where(d.mean(1) > 0, np.inf, 0.0), where=s > 0)
    return t > _t(p, n - 1)


def regla(r: dict) -> dict:
    """La misma regla que decidir.aplicar_regla, para muchos exámenes a la vez (las pruebas comparan las dos)."""
    R = REGLA
    dg, dt = _media_grupos(r["H"], r)
    media = dg.mean(1)
    cats = np.unique(r["c_de"])
    sin = np.array([_media_grupos(r["H"], r, k)[0].mean(1) > 0 for k in cats]) if len(cats) > 1 else np.zeros((1, len(media)), bool)
    pocos = len(r["k"]) < R["h_tipos_min"] or dg.shape[1] < R["h_grupos_min"]
    gana = _prueba(dg, R["h_p_max"]) & (media * 100 >= float(R["h_ganancia_min"]) - EPS) & sin.all(0)
    pierde = lambda b: (r[b][2] - r[b][1]) / N[b] * 100
    mas = lambda x, n: (x[1] - x[2]) / n * 100
    H0, H1 = (r["H"][0] + r["H"][2]).sum(1), (r["H"][0] + r["H"][1]).sum(1)
    P0, P1 = r["P"][0] + r["P"][2], r["P"][0] + r["P"][1]
    coste = lambda a, b: r["fichas"] * r["freno"] * a <= float(R["coste_max"]) * b + EPS
    mas_cortes = (r["cortes"][1] - r["cortes"][2] + r["cortes_largas"][1] - r["cortes_largas"][2]) / (r["cortas"] + r["largas"]) * 100
    cortadas = (r["cortes"][0] + r["cortes"][1]) / r["cortas"] * 100
    (s0, b0), (s1, b1), nr = *r["repaso"], r["repaso_n"]
    a = gana & (not pocos)
    c = {"a": a, **{b: pierde(b) <= float(x) + EPS for b, x in R["perdida_max"].items()}, "V": pierde("V") <= float(R["v_perdida_max"]) + EPS,
         "c": (mas(r["inseguras"], 600) <= float(R["inseguras_max"]) + EPS) & (mas(r["rechazos"], 250) <= float(R["rechazos_max"]) + EPS),
         "d": (mas_cortes <= float(R["cortes_de_mas_max"]) + EPS) & (cortadas <= float(R["cortes_max"]) + EPS),
         "f": np.where(a, coste(H0, H1), coste(P0, P1)),
         "g": (np.maximum(s0 + b0, s1 + b1) / nr * 100 <= 100 - float(R["repaso_iguales_min"]) + EPS) & (np.abs((s1 - b1) - (s0 - b0)) / nr * 100 <= float(R["repaso_desvio_max"]) + EPS)}
    guardas = np.logical_and.reduce([v for k, v in c.items() if k != "a"])
    h = _prueba(_media_grupos(r["mayor"], r)[0], R["mayor_p_max"])
    suben, distintas = r["P"][1], r["P"][1] + r["P"][2]
    practica = (suben >= _suben_min(R["p_p_max"], N["P"] if distintas.max() > 700 else 700)[distintas]) & (mas(r["P"], N["P"]) >= float(R["p_ganancia_min"]) - EPS)
    return {**c, "guardas": guardas, "h": h, "practica": practica, "ADOPTABLE": h & a & guardas, "HABILIDAD": h & ~a & practica & guardas, "CIEGO": ~h,
            "RECHAZADO": h & ~(guardas & (a | practica)), "por tipos sueltos": _prueba(dt, R["h_p_max"]) & (dt.mean(1) * 100 >= 3 - EPS),
            "pocos": np.full(len(media), pocos), "tipos": np.full(len(media), float(len(r["k"]))), "grupos": np.full(len(media), float(dg.shape[1]))}


def probar(c: Caso, veces: int, semilla: int, reparto, repartos=100) -> dict:
    """Media de muchos exámenes. En cada tanda pasan la calibración tipos distintos."""
    z = np.random.default_rng(semilla)
    xs = [regla(conteos(c, max(1, veces // repartos), z, reparto)) for _ in range(repartos)]
    return {k: float(np.mean([np.mean(x[k]) for x in xs])) for k in xs[0]}


GANANCIAS = (0, 1, 2, 3, 5, 8)


def tablas(veces: int, reparto=None) -> dict:
    reparto, t = reparto or reparto_del_banco(), {}
    ver = lambda x, *ks: {k: x[k] for k in ks}
    t["tipos nuevos"] = [{"variacion": n, "pasan": f, "mejora real": g, **ver(probar(Caso(h=g, p=g, filtro=f, entre_grupos=a, entre_hermanos=b), veces, 100 + i, reparto),
                                                                             "tipos", "grupos", "pocos", "a", "ADOPTABLE", "por tipos sueltos")}
                         for i, (n, a, b, f, g) in enumerate((n, a, b, f, g) for n, a, b in (("5 puntos", 4, 3), ("8 puntos", 6.4, 4.8)) for f in (0.6, 0.75, 0.9) for g in GANANCIAS)]
    t["si se añaden grupos nuevos"] = [{"grupos añadidos": k, "pasan": f, **ver(probar(Caso(h=5, p=5, filtro=f, nuevos=k), veces // 2, 200 + i, reparto), "tipos", "grupos", "pocos"),
                                        **{f"ADOPTABLE con +{g}": probar(Caso(h=g, p=g, filtro=f, nuevos=k), veces // 2, 220 + 10 * i + g, reparto)["ADOPTABLE"] for g in (3, 5)}}
                                       for i, (k, f) in enumerate((k, f) for k in (0, 10, 20, 40) for f in (0.6, 0.75))]
    t["tipos practicados"] = [{"mejora real": g, **ver(probar(Caso(p=g), veces, 300 + i, reparto), "practica", "HABILIDAD", "ADOPTABLE")} for i, g in enumerate(GANANCIAS)]
    t["guardas"] = [{"bloque": b, **{f"pierde {g}": probar(Caso(pierde={b: g}), veces // 4, 500 + 10 * i + g, reparto)[b] for g in (0, 1, 2, 3, 4, 5)}} for i, b in enumerate(PUBLICAS)]
    t["sin pérdida real, pasa"] = [{"mejora real": n, **ver(probar(Caso(h=h, p=p), veces, 700 + i, reparto), "K", "L", "E", "M", "N", "C", "V", "c", "d", "f", "g", "guardas")}
                                   for i, (n, h, p) in enumerate((("ninguna", 0, 0), ("5 solo en lo practicado", 0, 5), ("5 en todo", 5, 5)))]
    t["cortes"] = [{"original se corta": f"{b} puntos", **{f"candidato +{g}": probar(Caso(cortes_base=b, cortes=g), veces // 4, 1000 + 10 * i + int(10 * g), reparto)["d"] for g in (0, 0.5, 1.0, 2.0)}}
                   for i, b in enumerate((0.5, 1.5, 2.5, 3.0))]
    t["hermano grande"] = [{"ventaja real": g, "el examen ve": probar(Caso(mayor=g), veces // 4, 800 + g, reparto)["h"]} for g in (2, 4, 6, 8, 10)]
    t["freno"] = [{"tiempo por ficha": f, **{f"P mejora {g}": probar(Caso(p=g, freno=f), veces // 4, 900 + i * 10 + g, reparto)["f"] for g in (0, 3, 5, 8)}} for i, f in enumerate((1.0, 1.05, 1.10, 1.15, 1.20))]
    return t


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--veces", type=int, default=20000)
    ap.add_argument("--salida")
    a = ap.parse_args(argv)
    t = tablas(a.veces)
    sueltos = ("tipos", "grupos", "tiempo por ficha")  # estos no son porcentajes
    for nombre, filas in t.items():
        print(f"\n== {nombre} ==\n" + " | ".join(filas[0]))
        for f in filas:
            print(" | ".join((f"{v:.0f}" if k != "tiempo por ficha" else f"{v:.2f}") if k in sueltos else f"{v * 100:.1f} %" if isinstance(v, float) else str(v) for k, v in f.items()))
    falsa = max(f["ADOPTABLE"] for f in t["tipos nuevos"] if f["mejora real"] == 0) + max(f["HABILIDAD"] for f in t["tipos practicados"] if f["mejora real"] == 0)
    print(f"\nAnunciar alguna mejora falsa en un año de {REGLA['finales_al_ano']} exámenes: como mucho {100 * (1 - (1 - falsa) ** REGLA['finales_al_ano']):.1f} %")
    if a.salida:
        guardar_json(a.salida, {"veces": a.veces, **t})


if __name__ == "__main__":
    main()
