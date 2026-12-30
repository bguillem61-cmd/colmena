"""Premiar a quien enseñó en una carrera, de principio a fin y en una cadena de mentira: las cuentas con dos programas, el pago con los contratos
definitivos, los saldos leídos de la cadena y lo que pasa al intentar engañarla. Las reglas están en LEEME.md.

    python3 -m premios CARRERA [--mejora 5,3] [--cuentas cuentas.json] [--parecido parecido.json] [--salida CARPETA]
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import sys
import tempfile
from fractions import Fraction
from pathlib import Path

from . import copias, reparto
from .cadena import Cadena, construir, correr, hay_anvil

META = 6_500_000_000  # la del perfil definitivo (interno/perfil)
PARTES = 10
AUSENTE = "ausente"  # un equipo que no hizo nada: se añade para ver que no cobra
CASOS = ("bueno", "azar", "copiado", "falso")


def inventar_cuenta(equipo: str) -> str:
    """Una dirección sin dueño: nadie tiene su llave. Para leer su saldo no hace falta."""
    return "0x" + hashlib.sha256(b"premios/simulacion/" + equipo.encode()).hexdigest()[:40]


def milesimas(puntos: str) -> int:
    try:
        return math.floor(Fraction(puntos.strip().replace(",", ".")) * 1000)
    except ValueError:
        raise SystemExit(f"--mejora: no entiendo «{puntos}»; son puntos, como 5,3") from None


def dos_veces(programa: Path, carrera: Path, cuentas: dict, semana: dict, parecido: Path | None, d: Path) -> dict:
    """Las cuentas con los dos calculadores. Si no escriben lo mismo, no se sigue."""
    d.mkdir(parents=True)
    (d / "cuentas.json").write_text(json.dumps(cuentas), encoding="utf-8")
    (d / "semana.json").write_text(json.dumps(semana), encoding="utf-8")
    mas = [parecido] if parecido else []
    r = reparto.calcular(carrera, reparto.leer_cuentas(d / "cuentas.json"), reparto.leer_semana(d / "semana.json"), reparto.leer_parecido(parecido) if parecido else None)
    raiz = correr(programa, "calcular", carrera, d / "cuentas.json", d / "semana.json", d / "go", *mas)
    otro = (d / "go" / "resumen.txt").read_text(encoding="utf-8")
    segundo = (d / "go" / "segundo.txt").read_text(encoding="utf-8") if parecido else None
    if (raiz, otro, segundo) != (r["raiz"], r["texto"], r["segundo"]):
        (d / "resumen-python.txt").write_text(r["texto"], encoding="utf-8")
        raise SystemExit(f"LOS DOS CALCULADORES NO DICEN LO MISMO: {raiz} en Go y {r['raiz']} en Python. No se paga nada.")
    return r | {"resumen": d / "go" / "resumen.txt"}


def ordena_bien(m: dict) -> bool:
    """El bueno, por encima de cero; los otros tres, sin llegar a la décima parte (regla 8)."""
    b, *otros = (Fraction(str(m[c])) for c in CASOS)
    return b > 0 and all(10 * x < b for x in otros)


# --- Pagar y comprobar ---


class Notas(list):
    def __call__(self, que: str, bien: bool, detalle="") -> None:
        self.append({"que": que, "bien": bool(bien), "detalle": detalle})
        print(("  bien  " if bien else "  MAL   ") + que + (f": {detalle}" if detalle else ""), flush=True)


def pagar(k: Cadena, r: dict, cuentas: dict, nota: Notas) -> dict[str, int]:
    """Paga una semana y lee de la cadena lo que tiene cada cuenta."""
    todas, u = sorted(set(cuentas.values())), r["u"]
    antes, sitio = k.saldos(todas), k.reparto()
    cobros = k.publicar(r["resumen"])
    s = k.reparto()
    sube = {x: s[x] - sitio[x] for x in s}
    nota("el contrato reparte 17, 2 y 1 de cada 20", (sube["creado"], sube["caja"], sube["empresa"], sube["fondo"]) == (20 * u, 17 * u, 2 * u, u),
         f"{monedas(17 * u)} para quien trabajó, {monedas(2 * u)} para la empresa y {monedas(u)} para el Fondo")
    primero = cobros[0]
    nota("pedir una millonésima de billonésima de moneda de más no cuela", not k.intentar([primero | {"wei": primero["wei"] + 1}]))
    sin = [c for c in todas if not r["pagos"].get(c)]
    nota("quien no cobra no puede cobrar con la prueba de otro", all(not k.intentar([primero | {"cuenta": c}]) for c in sin), f"{len(sin)} cuentas lo intentan")
    nota("lo suyo, sin cambiar nada, sí lo acepta", k.intentar([primero]) and k.saldo(primero["cuenta"]) == antes.get(primero["cuenta"], sitio["fondo"] + u) + primero["wei"])
    k.cobrar(r["resumen"])
    hay = k.saldos(todas)
    gana = {c: hay[c] - antes[c] for c in todas}
    nota("cada cuenta tiene justo lo que dicen las cuentas", all(gana[c] == r["pagos"].get(c, 0) for c in todas))
    s = k.reparto()
    de_trabajar = sum(gana.values()) + sum(w for c, w in r["pagos"].items() if c not in gana)
    nota("la suma es exacta y en la Caja no queda nada", de_trabajar == 17 * u and s["caja"] == sitio["caja"] and s["comprometido"] == sitio["comprometido"], f"{de_trabajar} wei")
    dos = k.intentar(cobros)
    nota("cobrar otra vez no da nada", dos and k.saldos(todas) == hay and k.reparto() == s, "la Caja se salta a quien ya cobró")
    return gana


def comprobar(k: Cadena, programa: Path, carrera: Path, cuentas: dict, semana: dict, r: dict, d: Path, nota: Notas) -> dict:
    """Todo lo de una semana. Primero, en una copia de la cadena, qué pasaría si quien más gana se hubiera partido en diez."""
    d.mkdir(parents=True, exist_ok=True)
    nota("son los contratos definitivos", k.definitivo, f"el sha256 del Liquidador compilado es {k.huella[:16]}…")
    partido = None
    if r["unidades"]:
        rico = max(sorted(r["unidades"]), key=r["unidades"].get)
        cuantos = {e: sum(a["equipo"] == e and a["fichas"] > 0 for a in r["aportes"]) for e, c in cuentas.items() if c == rico}
        equipo = max(sorted(cuantos), key=cuantos.get)
        copia, nuevos = copias.partida(carrera, d / "partida-inventada", equipo, PARTES)
        suyas = {e: inventar_cuenta(e) for e in nuevos}
        otras = {e: c for e, c in cuentas.items() if e != equipo} | suyas
        foto = k.foto()
        r2 = dos_veces(programa, copia, otras, semana, None, d / "partida")
        k.publicar(r2["resumen"])
        k.cobrar(r2["resumen"])
        partido = {"equipo": equipo, "partes": PARTES, "juntas": sum(k.saldos(suyas.values()).values()) + (k.saldo(rico) if rico in otras.values() else 0), "sin_partirse": r["pagos"][rico]}
        k.volver(foto)
    gana = pagar(k, r, cuentas, nota)
    if partido:  # cada redondeo puede dar un wei de más por cuenta, y la u de la semana, una unidad
        nota(f"partirse en {PARTES} cuentas no da más", partido["juntas"] <= gana[rico] + PARTES + 18,
             f"{equipo} gana {monedas(gana[rico])}; con el mismo trabajo en {PARTES} cuentas, entre todas, {monedas(partido['juntas'])}")
    for c in r["fuera"]:
        nota(f"{nombres(cuentas, c)}, expulsado, cobra cero", k.saldo(c) == 0)
    parados = [c for c in set(cuentas.values()) if not any(a["cuenta"] == c for a in r["aportes"])]
    nota("quien no aportó nada cobra cero", all(k.saldo(c) == 0 for c in parados), ", ".join(sorted(nombres(cuentas, c) for c in parados)))
    # El modelo se cambia aprobando una vigencia nueva en el Registro. Las monedas están en otro contrato, que no sabe qué modelo hay.
    todas = sorted({*cuentas.values(), *(k.c[x] for x in ("caja", "boveda", "fondo"))})
    antes, m = k.saldos(todas), carrera / "manifiesto.json"
    sha = hashlib.sha256(m.read_bytes() if m.exists() else b"otro modelo").hexdigest()
    nueva = d / "vigencia.json"
    nueva.write_bytes(json.dumps({"v": 1, "red": k.c["liquidador"], "n": 1, "desde": 1 << 30, "trabajos": [{"tipo": "intentos", "campana": sha, "manifiesto": sha, "factor_mil": 1000}]},
                                 separators=(",", ":")).encode())
    x = k.cambiar_modelo(1, nueva)
    aprobado = k.aprobado("rv1/vigencia/1")
    nota("al cambiar de modelo nadie pierde ni gana una moneda", aprobado and aprobado[0] == x["sha256"] and reparto.c2.leer_vigencia(nueva.read_bytes(), k.c["liquidador"]) and k.saldos(todas) == antes,
         f"los {len(todas)} saldos leídos antes y después son iguales")
    return {"saldos": gana, "partirse": partido, "contratos": k.c, "liquidador_sha256": k.huella}


# --- Contarlo ---


def monedas(wei: int) -> str:
    c = wei * 100 // 10**18
    return miles(c // 100) + f",{c % 100:02d}"


def miles(n: int) -> str:
    return f"{n:,}".replace(",", ".")


def nombres(cuentas: dict, cuenta: str) -> str:
    return " + ".join(sorted(e for e, c in cuentas.items() if c == cuenta))


def filas(r: dict, cuentas: dict, estado: dict) -> list[dict]:
    t = []
    for c in sorted(set(cuentas.values()), key=lambda c: nombres(cuentas, c)):
        suyos = [a for a in r["aportes"] if a["cuenta"] == c]
        de = lambda *e: [a for a in suyos if a["estado"] in e]
        b, s = (sum(a["fichas"] for a in de(e)) for e in ("bueno", "sin repasar"))
        f = {"equipo": nombres(cuentas, c), "cuenta": c, "aportes": len(suyos), "trabajo": b + s, "repasados_buenos": len(de("bueno")), "fichas_repasadas": b, "en_duda": len(de("en duda")),
             "mal_escritos": len(de("mal escrito")), "unidades": r["unidades"].get(c, 0), "wei": r["pagos"].get(c, 0), "wei_segundo": r["pagos2"].get(c, 0) if r["segundo"] is not None else None}
        if c in r["fuera"]:
            por = "expulsado: " + "; ".join(q["fuera"] for e, q in sorted(estado.items()) if cuentas.get(e) == c and q.get("fuera"))
        elif not suyos:
            por = "no aportó nada"
        elif not f["trabajo"]:
            por = "nada de lo que aportó cuenta"
        elif not b:
            por = "**sin ningún repaso bueno** no se cobra nada"
        elif f["unidades"] < b + s:
            por = f"faltan repasos: solo cuenta el {100 * f['unidades'] // (b + s)} % de su trabajo"
        else:
            por = "cuenta todo"
        miente = sum(a["declara"] - a["escritas"] for a in suyos if type(a.get("declara")) is int and "escritas" in a)
        f["declara_de_mas"] = miente
        extra = [f"{f['en_duda']} en duda"] * bool(f["en_duda"]) + [f"{f['mal_escritos']} mal escritos"] * bool(f["mal_escritos"])
        extra += [f"dice que escribió {miles(abs(miente))} fichas {'más' if miente > 0 else 'menos'} de las que hay"] * bool(miente)
        extra += [f"{miles(n)} fichas repetidas que no suman" for n in [sum(a.get("repetidas", 0) for a in suyos)] if n > (b + s) // 100]
        f["por_que"] = "; ".join([por, *extra])
        t.append(f)
    return t


def avisos(carrera: Path, r: dict, estado: dict, cuentas: dict) -> list[str]:
    x, entraron = [], {a["nombre"] for a in r["aportes"]}
    if not estado.get("fin"):
        x.append("la carrera no consta como acabada")
    if n := sum(f.name.removesuffix(".json") + ".sobre" not in entraron for f in (carrera / "respuestas").glob("*.json")):
        x.append(f"{n} aportes guardados no entraron en el modelo (tarde o apartados): no cuentan")
    for e in sorted({a["equipo"] for a in r["aportes"]} - set(cuentas)):
        x.append(f"{e} trabajó y no está en la lista de cuentas: no cobra, ni valen sus repasos")
    for a in r["aportes"]:
        if a["estado"] == "mal escrito":
            x.append(f"{a['nombre']} está mal escrito: {a['motivo']}")
    return x


def en_palabras(o: dict) -> str:
    s, r = o["semana"], o["resumen"]
    con = any(f["wei_segundo"] is not None for f in o["cuentas"])
    l = [f"# Premios de la carrera {o['carrera']}", "",
         "**Simulación.** La cadena es de mentira, está en un solo ordenador y estas monedas no valen nada. Los contratos son los definitivos, y las cuentas salen de los registros de la carrera."]
    if o["inventada"]:
        l += ["", "**Carrera INVENTADA:** es una copia cambiada a propósito de una de verdad, para probar algo que no ha pasado."]
    l += ["", "| Equipo | Trabajo: fichas que enseñan | Aportes repasados y buenos | Unidades | Monedas | Segundo reparto | Por qué |", "|---|--:|--:|--:|--:|--:|---|"]
    for f in o["cuentas"]:
        rep = f"{f['repasados_buenos']} de {f['aportes']}" + (f" ({100 * f['fichas_repasadas'] // f['trabajo']} % de las fichas)" if f["trabajo"] else "")
        dos = monedas(f["wei_segundo"]) if f["wei_segundo"] is not None else "sin medir"
        l.append(f"| {f['equipo']} | {miles(f['trabajo'])} | {rep} | {miles(f['unidades'])} | {monedas(f['wei'])} | {dos} | {f['por_que']} |")
    l += [f"| **Total** | {miles(sum(f['trabajo'] for f in o['cuentas']))} | | {miles(r['T'])} | {monedas(sum(f['wei'] for f in o['cuentas']))} | {monedas(sum(f['wei_segundo'] or 0 for f in o['cuentas'])) if con else ''} | |", ""]
    M = min(max(s["mejora_milesimas"], 0), 10_000)
    l += ["## Cuántas monedas", "",
          f"Esta semana se podían crear {monedas(20 * int(s['presupuesto']))} y se han creado {monedas(20 * r['u'])}. El trabajo es {parte(r['T'], s['meta'])} de la meta, que son {miles(s['meta'])} fichas, y por la mejora "
          f"se crea {parte(10_000 + 3 * M, 40_000)} de lo que toca.", ""]
    l += [("**No se ha dicho cuánto mejoró el modelo:** se supone que nada." if not o["mejora_dicha"] else f"Mejora segura (extremo bajo del margen): {decimal(s['mejora_milesimas'], 3)} puntos.") +
          " Con otras: " + "; ".join(f"{p} puntos, {monedas(20 * n)} monedas" for p, n in o["con_otra_mejora"].items()) + ".", ""]
    l += ["## Los dos repartos", ""]
    if con:
        l += ["**Los parecidos son INVENTADOS,** solo para probar el programa.", ""] if o["parecidos_inventados"] else []
        l += ["El segundo da a cada uno según cuánto se parece lo que aportó a la dirección de un examen oculto. Es solo para mirar: **" + ("ordena bien los cuatro casos conocidos en dos medidas, así que se podría proponer"
              if o["segundo_recomendado"] else "no se recomienda") + "**" + (f" ({o['segundo_motivo']})" if o["segundo_motivo"] else "") + ".", ""]
    else:
        l += ["El segundo, según cuánto se parece cada aporte a la dirección de un examen oculto, está sin medir: hace falta el fichero de parecidos (`--parecido`).", ""]
    l += ["## Comprobado en la cadena de mentira", "", f"Los dos calculadores, en Go y en Python, escriben lo mismo. Raíz de los pagos: `{r['raiz']}`.", ""]
    l += [f"- {'Bien' if n['bien'] else '**MAL**'}: {n['que']}" + (f" ({n['detalle']})" if n["detalle"] else "") + "." for n in o["comprobado"]]
    if o["avisos"]:
        l += ["", "## Avisos", "", *(f"- {a}." for a in o["avisos"])]
    return "\n".join(l) + "\n"


def decimal(n: int, cifras: int) -> str:
    s = f"{abs(n) // 10**cifras},{abs(n) % 10**cifras:0{cifras}d}".rstrip("0").rstrip(",")
    return "-" * (n < 0) + s


def parte(a: int, b: int) -> str:
    return f"el {decimal(100_000 * min(a, b) // b, 3)} %"


def main() -> int:
    p = argparse.ArgumentParser(prog="premios", description=__doc__.splitlines()[0], formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("carrera", type=Path, help="la carpeta con sus registros")
    p.add_argument("--mejora", help="extremo bajo del margen de la mejora frente al mejor modelo anterior, en puntos: 5,3. Si falta, se supone que no mejoró")
    p.add_argument("--cuentas", type=Path, help="{equipo: dirección}. Si falta, el que haya en la carrera; y si no lo hay, se inventan y no tienen dueño")
    p.add_argument("--meta", type=int, default=META, help="fichas con las que se crea todo lo de una semana")
    p.add_argument("--parecido", type=Path, help="{aporte: parecido entre -1 y 1}, para el segundo reparto")
    p.add_argument("--casos", type=Path, help='las medidas de cuatro aportes conocidos: [{"bueno": x, "azar": x, "copiado": x, "falso": x}, …]')
    p.add_argument("--salida", type=Path, help="dónde dejar premios.json y premios.md; si falta, en la carpeta de la carrera")
    p.add_argument("--programa", type=Path, help="el programa en Go, si ya está construido")
    a = p.parse_args()
    if not hay_anvil():
        raise SystemExit("falta anvil, la cadena de mentira: pon su ruta en la variable ANVIL")
    carrera, nota = a.carrera.resolve(), Notas()
    estado = json.loads((carrera / "estado.json").read_text(encoding="utf-8"))
    lista = a.cuentas or carrera / "cuentas.json"
    cuentas = reparto.leer_cuentas(lista) if a.cuentas or lista.exists() else {e: reparto.cuenta_de(e, {}) or inventar_cuenta(e) for e in estado["equipos"]}
    cuentas = {AUSENTE: inventar_cuenta(AUSENTE)} | cuentas  # quien se llama como su cuenta cobra en ella aunque no esté en la lista
    cuentas |= {e: c for e in estado["equipos"] if e not in cuentas and (c := reparto.cuenta_de(e, {}))}
    casos = json.loads(a.casos.read_text(encoding="utf-8")) if a.casos else []
    casos = casos if type(casos) is list else [casos]
    with tempfile.TemporaryDirectory(prefix="premios-") as t:
        d = Path(t)
        programa = a.programa.resolve() if a.programa else construir(d / "premios")
        with Cadena(programa, d / "cadena") as k:
            semana = {"epoca": 0, "liquidador": k.c["liquidador"], "fondo": k.c["fondo"], "presupuesto": str(k.leer("moneda", "presupuesto(uint256)", 0)), "meta": a.meta,
                      "mejora_milesimas": milesimas(a.mejora or "0")}
            r = dos_veces(programa, carrera, cuentas, semana, a.parecido, d / "cuentas")
            nota("los dos calculadores escriben lo mismo", True, r["raiz"])
            hecho = comprobar(k, programa, carrera, cuentas, semana, r, d, nota)
    bien = [ordena_bien(m) for m in casos]
    motivo = "" if len(bien) > 1 and all(bien) else "falta medir dos veces cuatro aportes conocidos" if len(bien) < 2 and all(bien) else "no ordena bien los cuatro aportes conocidos"
    L = int(semana["presupuesto"])
    o = {"simulacion": True, "carrera": carrera.name, "inventada": "inventada" in str(carrera), "semana": semana, "mejora_dicha": a.mejora is not None,
         "resumen": {k: r[k] for k in ("raiz", "u", "T", "texto")}, "cuentas": filas(r, cuentas, estado["equipos"]),
         "con_otra_mejora": {str(m): reparto.crear(r["T"], L, a.meta, 1000 * m) for m in (0, 5, 10)}, "segundo": r["segundo"], "segundo_recomendado": not motivo, "segundo_motivo": motivo,
         "parecidos_inventados": bool(a.parecido) and "inventad" in a.parecido.name,
         "comprobado": nota, "cadena": hecho, "avisos": avisos(carrera, r, estado, cuentas),
         "aportes": [{x: v for x, v in y.items() if x not in ("sha", "llega")} for y in r["aportes"]]}
    salida = a.salida or carrera
    salida.mkdir(parents=True, exist_ok=True)
    (salida / "premios.json").write_text(json.dumps(o, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    (salida / "premios.md").write_text(en_palabras(o), encoding="utf-8")
    print("escrito en", salida)
    return 0 if all(n["bien"] for n in nota) else 1


if __name__ == "__main__":
    sys.exit(main())
