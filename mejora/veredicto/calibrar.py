"""¿Qué dificultad necesita cada tipo de ejercicio? Se mide con el modelo original, antes de congelar el banco.

Si el original falla casi todo un tipo, o lo acierta casi todo, ese tipo no puede enseñar diferencias. Por eso cada
tipo se prueba en sus niveles y se queda, por regla, con el que dé un acierto más cercano al 45 %, siempre entre el
15 y el 75 %. Si ninguno entra en ese margen, el tipo no se usa. Los ejercicios de calibrar salen de otra semilla y
además están vetados: ninguno puede salir en el examen.

También mide cuántas respuestas del original se cortan. Se contesta con el tope más largo de cada clase de pregunta y se
apunta cuánto ocupa cada respuesta; así se sabe qué habría pasado con uno más corto. En cada clase (H, P y V;
matemáticas; instrucciones) se usa el primer tope con el que el original se corta como mucho el 3 %. Eso se decide una
vez, aquí, con el modelo original que haya, y vale igual para todos los modelos del examen.

  python -m veredicto.calibrar medir cal-0.json --base b.gguf --manifiesto MANIFIESTO.json --parte 0/14
  python -m veredicto.calibrar unir calibracion.json cal-*.json
  python -m veredicto.calibrar ver calibracion.json       (sin modelo: qué tipos valen, con qué nivel, y los cortes)
  python -m veredicto.calibrar ver calibracion.json hermano.json
Lo último avisa antes de entrenar nada si el examen saldría CIEGO. hermano.json se mide igual, con el hermano grande como
--base y con --publicas 0; basta con --por-nivel 4.

También se apunta la huella de cada tipo, un resumen de algunos de sus ejercicios. Si el banco cambia entre la calibración, la
congelación y el examen, la huella ya no coincide y hay que volver a empezar: así nadie retoca el banco con el candidato delante.

calibracion.json lleva, para cada tope, "familias": {tipo: {nivel: "aciertos/total"}} y "cortes": {tipo: {nivel: n}}. Las
pruebas públicas van aparte: {clase: {tope: "cortadas/total"}}.
"""

from __future__ import annotations

import argparse
import time
from collections import Counter
from decimal import Decimal
from fractions import Fraction
from pathlib import Path

from comun.ficheros import guardar_json, leer_json, linea_json, sha256_fichero, sha256_texto

from . import descargar
from .bloques import REGLA, REPARTO, TOPES, clase, repartir
from .estadistica import PruebaT, fijo
from .preguntas import BancoReal, _ejercicio
from .sorteo import orden, semilla

META, MINIMO, MAXIMO = Fraction(45, 100), Fraction(15, 100), Fraction(75, 100)
PUBLICAS = ("E", "M", "N", "C")  # de estas solo se miden los cortes, con una muestra


# --- La regla ---

def tasa(x) -> tuple[int, int]:
    """«7/16» o [7, 16] -> (7, 16)."""
    a, n = map(int, x.split("/")) if isinstance(x, str) else x
    if not 0 <= a <= n or n == 0:
        raise ValueError(f"calibración imposible: {x}")
    return a, n


def elegir_nivel(medidas: dict) -> int | None:
    """El nivel con el acierto más cercano al 45 %, dentro del 15 al 75 %. Si empatan, el más fácil. None: no vale ninguno."""
    r = [(abs(Fraction(*tasa(x)) - META), int(n)) for n, x in medidas.items() if MINIMO <= Fraction(*tasa(x)) <= MAXIMO]
    return min(r)[1] if r else None


# --- Ejercicios de calibrar ---

def semilla_calibrar(tipo: str, nivel: int, i: int) -> bytes:
    return semilla(bytes(32), "00" * 32, f"calibrar/{nivel}/{tipo}", i)


def vetados(banco, tipos: dict, por_nivel: int) -> set[str]:
    """sha256 de los enunciados que se usaron para calibrar los tipos y niveles elegidos."""
    return {sha256_texto(banco.crear(t, semilla_calibrar(t, x[2], i), x[2])["enunciado"]) for t, x in tipos.items() for i in range(por_nivel)}


def huellas(banco, tipos: dict) -> dict:
    """{tipo: resumen de unos cuantos ejercicios suyos}. tipos: {tipo: niveles}. Si el banco cambia lo que pregunta o lo que da por bueno, sale otra."""
    def una(t, vs):
        try:
            return sha256_texto(linea_json([[ej[k] for k in ("enunciado", "corrector", "parametros")] for v in vs for i in range(4) for ej in [banco.crear(t, semilla_calibrar(t, v, i), v)]]))[:16]
        except (KeyError, ValueError, RuntimeError, OSError) as e:
            return f"no da ejercicios: {type(e).__name__}"
    return {t: una(t, vs) for t, vs in tipos.items()}


def cambiados(antes: dict, banco) -> list[str]:
    """Los tipos que ya no dan los mismos ejercicios que cuando se apuntaron sus huellas."""
    return [t for t, h in huellas(banco, {t: x["niveles"] for t, x in antes.items()}).items() if h != antes[t]["huella"]]


def tareas(banco, por_nivel: int, publicas: int) -> list[str]:
    """Primero, una muestra de las pruebas públicas largas. Luego, una vuelta entera cada vez: si se acaba el tiempo, todos los tipos van igual."""
    r = [f"{b}|{c}|{i}" for b in PUBLICAS for c, k in repartir(publicas, REPARTO[b]) for i in orden(bytes(32), "00" * 32, "calibrar/" + c, len(descargar.leer(c)))[:k]]
    return r + [f"{t}|{v}|{i}" for i in range(por_nivel) for t in banco.tipos() for v in banco.niveles(t)]


def medir(salida: Path, a, banco) -> dict:
    from . import examen, sorteo
    base = sha256_fichero(a.base)
    tipos = {t: banco.niveles(t) for t in banco.tipos()}
    mias = {t: {"niveles": list(tipos[t]), "huella": h} for t, h in huellas(banco, tipos).items()}
    d = leer_json(salida) if salida.exists() else {"base_sha256": base, "por_nivel": a.por_nivel, "huellas": mias, "hechas": {}}
    if d["base_sha256"] != base or d["por_nivel"] != a.por_nivel or d["huellas"] != mias:
        raise SystemExit("ese fichero se midió con otro modelo, con otra cantidad o con otro banco de ejercicios")
    k, n = examen.leer_partes(a.parte)
    faltan = [x for x in tareas(banco, a.por_nivel, a.publicas)[k::n] if x not in d["hechas"]]
    fin = time.monotonic() + a.minutos * 60 if a.minutos else float("inf")
    if faltan:
        with examen.motor(a.base, a) as s:
            alumno = examen.Alumno(s, sorteo.ficha_modelo(a.base, "modelo", a.manifiesto)["servicio"])
            for j, clave in enumerate(faltan):
                if time.monotonic() > fin:
                    break
                t, v, i = clave.split("|")
                publica = t in PUBLICAS
                ej = _ejercicio(v, int(i), bytes(32)) if publica else banco.crear(t, semilla_calibrar(t, int(v), int(i)), int(v))
                f = {"q": clave, "b": t if publica else "H", "t": v if publica else t, "ej": ej, "max": TOPES[clase(t, v) if publica else "HPV"][-1], "s": 0, "p": ""}
                r = examen.anotar(f, base, alumno.contestar(f))
                d["hechas"][clave] = [int(r["laxo"]), r["fichas"], int(r["corte"]), int(r["idioma"])]
                if j % 10 == 9:
                    guardar_json(salida, d)
    d["faltan"] = sum(x not in d["hechas"] for x in faltan)
    guardar_json(salida, resumir(d))
    return d


def resumir(d: dict) -> dict:
    """De las respuestas sueltas a las tablas de cada tope. Una respuesta más larga que el tope se habría cortado, y no vale."""
    d["tablas"], publicas, por_bloque = {}, {}, {}
    for limite in TOPES["HPV"]:
        bien, total, cortes = Counter(), Counter(), Counter()
        for clave, (ok, fichas, corte, _) in d["hechas"].items():
            t, v, _ = clave.split("|")
            if t in PUBLICAS:
                continue
            cortada = corte or fichas > limite
            total[t, v] += 1
            bien[t, v] += ok and not cortada
            cortes[t, v] += cortada
        niveles: dict = {}
        for t, v in sorted(total):
            niveles.setdefault(t, []).append(v)
        d["tablas"][str(limite)] = {"familias": {t: {v: f"{bien[t, v]}/{total[t, v]}" for v in vs} for t, vs in niveles.items()},
                                    "cortes": {t: {v: cortes[t, v] for v in vs} for t, vs in niveles.items()}}
    for clave, (_, fichas, corte, _) in d["hechas"].items():
        b, conjunto, _ = clave.split("|")
        if b in PUBLICAS:
            k = clase(b, conjunto)
            for limite in TOPES[k]:
                for x in (publicas.setdefault(k, {}).setdefault(str(limite), [0, 0]), por_bloque.setdefault(b, {}).setdefault(f"{k} con {limite}", [0, 0])):
                    x[0] += corte or fichas > limite
                    x[1] += 1
    texto = lambda x: f"{x[0]}/{x[1]}"
    d["publicas"] = {k: {l: texto(x) for l, x in sorted(v.items())} for k, v in sorted(publicas.items())}
    d["cortes_por_bloque"] = {b: {l: texto(x) for l, x in sorted(v.items())} for b, v in sorted(por_bloque.items())}
    d["otro_idioma"] = f"{sum(x[3] for x in d['hechas'].values())}/{len(d['hechas'])}"
    return d


def pasa(cortadas: int, total: int) -> bool:
    """¿Se corta como mucho el 3 %?"""
    return 100 * cortadas <= Fraction(REGLA["cortes_max"]) * total


def comprobar_medidas(d: dict, banco=None) -> None:
    """Con una calibración a medias no se congela nada. Con el banco de hoy se mira además que todo esté medido y que nada haya cambiado."""
    medidas = d["tablas"][str(TOPES["HPV"][0])]["familias"]
    if banco:
        if sin := [f"{t}, nivel {v}" for t in banco.tipos() for v in banco.niveles(t) if str(v) not in medidas.get(t, {})]:
            raise ValueError(f"calibración a medias: faltan {len(sin)} tipos y niveles ({sin[0]})")
        if otros := cambiados(d["huellas"], banco):
            raise ValueError(f"el banco ha cambiado desde que se midió; hay que volver a medir: {', '.join(otros[:5])}")
    if not medidas or min(tasa(x)[1] for vs in medidas.values() for x in vs.values()) < REGLA["calibrar_min"]:
        raise ValueError(f"calibración a medias: hay tipos con menos de {REGLA['calibrar_min']} respuestas")
    for k in ("matematicas", "instrucciones"):
        if k not in d["publicas"] or tasa(d["publicas"][k][str(TOPES[k][0])])[1] < REGLA["calibrar_publicas_min"]:
            raise ValueError(f"calibración a medias: hay menos de {REGLA['calibrar_publicas_min']} preguntas públicas de {k}")


def topes_publicos(publicas: dict) -> tuple[dict, dict]:
    """({clase: tope}, {clase: cortadas/total con ese tope}): el primero que pasa, o el último si no pasa ninguno."""
    topes = {}
    for k in ("matematicas", "instrucciones"):
        topes[k] = next((n for n in TOPES[k] if pasa(*tasa(publicas[k][str(n)]))), TOPES[k][-1])
    return topes, {k: publicas[k][str(n)] for k, n in topes.items()}


def cortes_de(tipos: dict, tabla: dict) -> tuple[int, int]:
    """(cortadas, total) en los niveles elegidos: {tipo: [categoría, grupo, nivel]}."""
    return sum(tabla["cortes"][t][str(x[2])] for t, x in tipos.items()), sum(tasa(tabla["familias"][t][str(x[2])])[1] for t, x in tipos.items())


def unir(ficheros: list[Path]) -> dict:
    ds = [leer_json(f) for f in ficheros]
    if len({linea_json([d["base_sha256"], d["por_nivel"], d["huellas"]]) for d in ds}) != 1:
        raise SystemExit("las partes no son de la misma calibración: cambia el modelo, la cantidad o el banco de ejercicios")
    r = {"base_sha256": ds[0]["base_sha256"], "por_nivel": ds[0]["por_nivel"], "huellas": ds[0]["huellas"], "faltan": sum(d.get("faltan", 0) for d in ds), "hechas": {}}
    for d in ds:
        r["hechas"] |= d["hechas"]
    return resumir(r)


def ventaja(mias: dict, suyas: dict, tipos: dict) -> PruebaT:
    """Cuánto gana otro modelo al original en los mismos ejercicios, por grupos. mias y suyas: {tipo: {nivel: aciertos/total}}."""
    g: dict = {}
    for t, (_, grupo, v) in tipos.items():
        if str(v) in suyas.get(t, {}):
            g.setdefault(grupo, []).append(Fraction(*tasa(suyas[t][str(v)])) - Fraction(*tasa(mias[t][str(v)])))
    return PruebaT([sum(x, Fraction(0)) / len(x) for _, x in sorted(g.items())])


def ver(d: dict | None, banco, hermano: dict | None = None) -> None:
    from . import sorteo
    ts, r = banco.tipos(), sorteo.reparto_comprobado()
    mios = {k: {t: x for t, x in ts.items() if (t in r["practica"]) == (k == "practica")} for k in ("examen", "practica")}
    print(f"{len(banco.familias)} tipos programados y {len(ts)} dan ejercicios hoy: {len(mios['practica'])} practicados y {len(mios['examen'])} solo de examen en "
          f"{len({x[1] for x in mios['examen'].values()})} grupos. El resto: {dict(Counter(banco.sin_terminar.values()))}")
    if not d:
        return
    if otros := cambiados(d["huellas"], banco):
        print("EL BANCO HA CAMBIADO desde que se midió:", ", ".join(otros))
    bc = sorteo.congelar_banco(r, sorteo.tipos_nuevos(r, banco.familias), d, sorteo.loteria_sha256(), hora=0)
    print(f"{len(d['hechas'])} respuestas y {d['faltan']} sin hacer. Topes: {bc['topes']}. Valen {len(bc['practica'])} tipos practicados y {len(bc['examen'])} solo de examen en "
          f"{len({x[1] for x in bc['examen'].values()})} grupos (hacen falta {REGLA['h_tipos_min']} en {REGLA['h_grupos_min']})")
    print("respuestas cortadas del original en cada parte:", {**bc["cortes"], **d["cortes_por_bloque"]}, "| en otro idioma:", d["otro_idioma"])
    if hermano:
        if hermano["huellas"] != d["huellas"]:
            raise SystemExit("el hermano grande se midió con otro banco de ejercicios")
        v = ventaja(*(x["tablas"][str(bc["topes"]["HPV"])]["familias"] for x in (d, hermano)), bc["examen"])
        print(f"El hermano grande gana {fijo(v.media)} puntos en {v.n} grupos de tipos de examen (p = {fijo(v.p, 4, 1)}).",
              "El examen lo vería." if v.p < Decimal(REGLA["mayor_p_max"]) else "OJO: con esta ventaja el examen puede salir CIEGO.")
    for t, x in sorted({**bc["practica"], **bc["examen"]}.items()):
        print(f"  {t}: nivel {x[2]}, {bc['calibracion'][str(bc['topes']['HPV'])]['familias'][t]}")


def main(argv=None):
    from . import examen
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("orden", choices=["medir", "unir", "ver"])
    ap.add_argument("salida", type=Path)
    ap.add_argument("partes", type=Path, nargs="*")
    ap.add_argument("--manifiesto")
    ap.add_argument("--por-nivel", type=int, default=16)
    ap.add_argument("--publicas", type=int, default=40, help="preguntas de E, M, N y C para medir los cortes")
    ap.add_argument("--parte", default="0/1")
    examen.argumentos_motor(ap)
    a = ap.parse_args(argv)
    if a.orden == "medir":
        d = medir(a.salida, a, BancoReal())
        print(len(d["hechas"]), "respuestas medidas en", a.salida, "| faltan", d["faltan"])
    elif a.orden == "unir":
        guardar_json(a.salida, unir(a.partes))
    else:
        ver(leer_json(a.salida) if a.salida.exists() else None, BancoReal(), leer_json(a.partes[0]) if a.partes else None)


if __name__ == "__main__":
    main()
