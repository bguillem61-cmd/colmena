"""Congelar primero, sortear después.

1. `congelar` apunta el resumen (sha256) de todo lo que no se puede cambiar: modelo original, candidato, control,
   hermano grande, vigilante, banco, código del examen, datos públicos, lista de entrenamiento y tamaños. Con la hora sale el
   número de la primera ronda de drand publicada al menos 10 minutos después.
2. `azar` espera a esa ronda y comprueba su firma. Hasta entonces nadie, tampoco nosotros, conoce las preguntas.
3. Cada pregunta sale de SHA-256("rv1/mejora/examen" | azar | candidato | tipo | número).

  python -m veredicto.sorteo banco banco1.json --calibracion calibracion.json          (antes de entrenar)
  python -m veredicto.sorteo congelar CARPETA --nombre c1 --banco banco1.json --base b.gguf --anadido a.gguf --control k.gguf \\
      --mayor hermano.gguf --guardia guardia.gguf --manifiesto MANIFIESTO.json \\
      --entreno banco.jsonl --origen origen.json
  python -m veredicto.sorteo azar CARPETA
  python -m veredicto.sorteo tipos                 (comprueba el reparto entre practicar y examen)

Como mucho hay 5 exámenes finales al año, y se apuntan todos en finales.jsonl. Con --ensayo no se apunta, pero
entonces el resultado nunca puede ser un aprobado.
"""

from __future__ import annotations

import argparse
import hashlib
import time
from pathlib import Path

from comun import azar_publico
from comun.ficheros import guardar_json, guardar_jsonl, leer_json, leer_jsonl, linea_json, sha256_fichero, sha256_texto

from .bloques import ESPERA_AZAR, REGLA, TOPES

ETIQUETA = b"rv1/mejora/examen"
AQUI = Path(__file__).resolve().parent
FINALES = AQUI / "finales.jsonl"
HERMANOS = leer_json(AQUI / "hermanos.json")
ORIGENES = ("gpu_alquilada", "maquinas_del_proyecto", "voluntarios")


# --- Semillas ---

def semilla(azar: bytes, candidato: str, tipo: str, indice: int) -> bytes:
    """32 octetos de la pregunta `indice` de un tipo. El tipo lleva delante su longitud: no hay ambigüedad."""
    c, t = bytes.fromhex(candidato), tipo.encode("utf-8")
    if len(azar) != 32 or len(c) != 32:
        raise ValueError("el azar y el resumen del candidato tienen 32 octetos")
    return hashlib.sha256(ETIQUETA + azar + c + len(t).to_bytes(2, "big") + t + indice.to_bytes(4, "big")).digest()


def orden(azar: bytes, candidato: str, tipo: str, n: int) -> list[int]:
    """Los números 0..n-1 en orden de sorteo."""
    return sorted(range(n), key=lambda i: semilla(azar, candidato, tipo, i))


# --- Reparto de tipos: unos para practicar y otros solo para el examen ---

def loteria_sha256() -> str:
    from banco import loteria
    return sha256_fichero(loteria.RUTA)


def reparto_comprobado(ruta=None) -> dict:
    """El sorteo de tipos lo hace banco/loteria.py, por grupos enteros. Aquí se repite la cuenta y se comprueba que fue limpio.

    Devuelve {"examen": {tipo: [categoría, grupo]}, "practica": {…}}. Falla si la ronda ya existía al anunciarla, si la
    lista cambió después, si la firma de drand no vale, si el resultado no es el que sale del azar o si un grupo
    de tipos hermanos ha quedado partido.
    """
    from banco import loteria
    d = leer_json(ruta or loteria.RUTA)
    if "resultado" not in d:
        raise RuntimeError("el sorteo de tipos está anunciado pero sin hacer")
    if sha256_texto(linea_json(d["familias"])) != d["familias_sha256"]:
        raise RuntimeError("la lista de tipos cambió después de anunciar el sorteo")
    if azar_publico.instante(d["ronda"]) <= d["anunciado_unix"]:
        raise RuntimeError("la ronda del sorteo de tipos ya existía al anunciarla")
    r = loteria.repartir(d["familias"], azar_publico.comprobar(d["ronda"], bytes.fromhex(d["firma"])))
    if r != d["resultado"]:
        raise RuntimeError("el reparto de tipos guardado no es el que sale del azar")
    donde = {t: [c, g] for t, c, g in d["familias"]}
    s = {k: {t: donde[t] for t, x in sorted(r.items()) if x == v} for k, v in (("examen", "examen"), ("practica", "entrenar"))}
    grupos_partidos(s["practica"], s["examen"])
    return s


def grupos_partidos(practica: dict, examen: dict) -> None:
    """Un grupo de tipos hermanos no puede estar a los dos lados. Manda el nombre del grupo, aunque cambie la categoría."""
    if juntos := {x[1] for x in practica.values()} & {x[1] for x in examen.values()}:
        raise RuntimeError(f"tipos hermanos a los dos lados: {sorted(juntos)}")


# --- Congelar el banco, antes de entrenar nada ---

def tipos_nuevos(reparto: dict, familias: dict) -> dict:
    """Los tipos añadidos al banco después del sorteo son solo de examen: {tipo: [categoría, grupo]}.

    No vale uno que sea hermano de un tipo practicado, ni que use la misma frase: no sería un tipo nunca practicado.
    """
    nuevos = {n: f for n, f in familias.items() if n not in reparto["practica"] and n not in reparto["examen"]}
    frases = {familias[t].frase for t in reparto["practica"] if t in familias} - {""}
    if mal := sorted(n for n, f in nuevos.items() if f.frase in frases):
        raise RuntimeError(f"tipos nuevos con la frase de uno practicado: {mal}")
    r = {n: [f.categoria, f.grupo] for n, f in sorted(nuevos.items())}
    grupos_partidos(reparto["practica"], r)
    return r


def con_nivel(tipos: dict, familias: dict) -> dict:
    """{tipo: [categoría, grupo, nivel]} con el nivel que dice la regla. Los que no valen en ningún nivel se quedan fuera."""
    from .calibrar import elegir_nivel
    niveles = {t: elegir_nivel(familias.get(t, {})) for t in tipos}
    return {t: [*tipos[t][:2], niveles[t]] for t in sorted(tipos) if niveles[t]}


def congelar_banco(reparto: dict, nuevos: dict, calibracion: dict, loteria_sha256: str, *, hora: int | None = None, testigo: str = "") -> dict:
    """Primera congelación: qué tipos se practican, cuáles son solo de examen, con qué nivel y con qué topes. Todavía no hay candidato.

    Se prueba con el tope corto. Si así el original se corta más del 3 % en H o en P, se pasa al largo, una sola vez.
    """
    from .calibrar import comprobar_medidas, cortes_de, pasa, topes_publicos
    comprobar_medidas(calibracion)
    for tope in TOPES["HPV"]:
        tabla = calibracion["tablas"][str(tope)]
        tipos = {"practica": con_nivel(reparto["practica"], tabla["familias"]), "examen": con_nivel({**reparto["examen"], **nuevos}, tabla["familias"])}
        cortes = {b: cortes_de(tipos[k], tabla) for b, k in (("H", "examen"), ("P", "practica"))}
        if all(pasa(*x) for x in cortes.values()):
            break
    topes, cortes_publicos = topes_publicos(calibracion["publicas"])
    grupos_partidos(tipos["practica"], tipos["examen"])
    return {"v": 2, "hora": int(time.time()) if hora is None else hora, "testigo": testigo, "loteria_sha256": loteria_sha256, "nuevos": nuevos,
            "base_sha256": calibracion["base_sha256"], "por_nivel": calibracion["por_nivel"], "calibracion": calibracion["tablas"],
            "huellas": {t: x for t, x in calibracion["huellas"].items() if t in tipos["practica"] or t in tipos["examen"]}, "publicas": calibracion["publicas"], "topes": {"HPV": tope, **topes}, "cortes": {b: f"{c}/{n}" for b, (c, n) in cortes.items()} | cortes_publicos, **tipos}


def comprobar_banco(bc: dict, reparto: dict, loteria_sha256: str) -> list[str]:
    """Repite la primera congelación desde el sorteo de tipos y la calibración. Lista vacía: todo sale igual."""
    if bc["loteria_sha256"] != loteria_sha256:
        return ["banco: el sorteo de tipos no es el que se congeló"]
    try:
        otra = congelar_banco(reparto, bc["nuevos"], {k: bc[k] for k in ("base_sha256", "por_nivel", "publicas", "huellas")} | {"tablas": bc["calibracion"]}, loteria_sha256, hora=bc["hora"], testigo=bc["testigo"])
    except (RuntimeError, ValueError, KeyError, TypeError) as e:
        return [f"banco: {e}"]
    p = [] if otra == bc else ["banco: los tipos, los niveles o los topes no son los que salen del sorteo y de la calibración"]
    return p + (["banco: hay tipos nuevos que sí estaban en el sorteo"] if set(bc["nuevos"]) & (set(reparto["practica"]) | set(reparto["examen"])) else [])


# --- Congelar ---

def resumen_codigo() -> dict:
    """sha256 de cada fichero que decide algo: este examen, los correctores, el banco y la plantilla del modelo."""
    raiz = AQUI.parent
    fs = [f for d in ("veredicto", "comun", "banco") for f in sorted((raiz / d).rglob("*"))
          if f.is_file() and f.suffix in (".py", ".json", ".jsonl", ".txt", ".gz", ".tsv", ".csv") and f.name != FINALES.name
          and "pruebas" not in f.relative_to(raiz).parts and "__pycache__" not in f.parts] + [raiz / "entrenar" / "plantilla.py"]
    d = {str(f.relative_to(raiz)): sha256_fichero(f) for f in fs}
    return {"sha256": sha256_texto(linea_json(d)), "ficheros": d}


def ficha_modelo(fichero, tipo: str, manifiesto=None) -> dict:
    """tipo: «modelo» (fichero entero) o «lora» (añadido sobre el original). El manifiesto da la plantilla y el muestreo."""
    f = Path(fichero)
    r = {"tipo": tipo, "fichero": f.name, "bytes": f.stat().st_size, "sha256": sha256_fichero(f)}
    if manifiesto:
        m = leer_json(manifiesto)
        r["servicio"] = {"manifiesto_sha256": sha256_fichero(manifiesto), **{k: m[k] for k in ("plantilla", "fin", "muestreo")}, "prohibidas": m.get("prohibidas") or []}
    return r


def congelar(nombre: str, base: dict, candidato: dict, control: dict | None, mayor: dict, banco: dict, tamanos: dict, *,
             origen: dict, guardia: str, entreno: str | None = None, hora: int | None = None, codigo: dict | None = None, testigo: str = "", ensayo=False) -> dict:
    hora = int(time.time()) if hora is None else hora
    if "servicio" not in base or set(origen) != set(ORIGENES):
        raise ValueError("faltan el manifiesto del modelo original o el origen de las respuestas de entrenamiento")
    c = {
        "v": 2, "nombre": nombre, "ensayo": ensayo, "hora": hora, "ronda": ronda_del_examen(hora), "motor": "b13368",
        "base": base, "candidato": candidato, "control": control, "mayor": mayor,
        "codigo": codigo or resumen_codigo(), "entreno_sha256": entreno, "origen_respuestas": origen, "guardia_sha256": guardia,
        "banco": banco, "tamanos": tamanos, "testigo": testigo,
    }
    if not ensayo and (p := requisitos(c)):
        raise ValueError("; ".join(p))
    return c


def requisitos(c: dict) -> list[str]:
    """Lo que tiene que cumplir la congelación de un examen final. El veredicto lo vuelve a mirar."""
    p = []
    if c["banco"]["hora"] >= c["hora"] or c["banco"]["base_sha256"] != c["base"]["sha256"]:
        p.append("el banco se congela antes que el candidato y se calibra con el mismo modelo original")
    if c["candidato"]["tipo"] != "lora" or not c["control"]:
        p.append("un examen final necesita un añadido y su modelo de control")
    if c["mayor"]["sha256"] != HERMANOS.get(c["base"]["sha256"], {}).get("sha256"):
        p.append("el hermano grande no es el que hermanos.json fija para este modelo original")
    if not c["entreno_sha256"] or sum(c["origen_respuestas"].values()) <= 0:
        p.append("falta la lista de ejercicios de entrenamiento o de dónde salieron las respuestas")
    return p


def ronda_del_examen(hora: int) -> int:
    """La primera ronda publicada al menos 10 minutos después de congelar."""
    r = azar_publico.ronda_en(hora + ESPERA_AZAR)
    return r if azar_publico.instante(r) >= hora + ESPERA_AZAR else r + 1


def resumen_congelacion(c: dict) -> str:
    """El número que se apunta en la cadena (o en un sitio público con fecha) antes de que exista el azar."""
    return sha256_texto(linea_json(c))


def apuntar_final(c: dict, ruta: Path = FINALES) -> None:
    """Un renglón por examen final, para siempre. Se niega a pasar de cinco en 365 días."""
    antes = leer_jsonl(ruta) if ruta.exists() else []
    recientes = [x for x in antes if x["hora"] > c["hora"] - 365 * 86400]
    if len(recientes) >= REGLA["finales_al_ano"]:
        raise SystemExit(f"ya hay {len(recientes)} exámenes finales en el último año y el máximo son {REGLA['finales_al_ano']}")
    guardar_jsonl(ruta, [*antes, {"nombre": c["nombre"], "hora": c["hora"], "congelacion": resumen_congelacion(c)}])


def comprobar_azar(c: dict, a: dict) -> list[str]:
    """Problemas del azar respecto a lo congelado. Lista vacía: todo bien."""
    p = []
    if c["ronda"] != ronda_del_examen(c["hora"]) or a.get("ronda") != c["ronda"]:
        p.append("azar: la ronda no es la primera a más de 10 minutos de la congelación")
    if a.get("congelacion") != resumen_congelacion(c):
        p.append("azar: la congelación ha cambiado después del sorteo")
    try:
        if azar_publico.comprobar(a["ronda"], bytes.fromhex(a["firma"])).hex() != a["azar"]:
            p.append("azar: el valor no sale de esa firma")
    except (ValueError, KeyError, TypeError, AssertionError) as e:
        p.append(f"azar: firma de drand no válida ({type(e).__name__})")
    return p


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="orden", required=True)
    g = sub.add_parser("congelar")
    g.add_argument("carpeta", type=Path)
    g.add_argument("--nombre", required=True)
    g.add_argument("--base", required=True)
    x = g.add_mutually_exclusive_group(required=True)
    x.add_argument("--anadido", help="el añadido entrenado, en GGUF")
    x.add_argument("--modelo", help="un modelo entero como candidato (solo ensayos)")
    g.add_argument("--control", help="el añadido del entrenamiento de control, en GGUF")
    g.add_argument("--mayor", required=True, help="el hermano grande, en GGUF")
    g.add_argument("--manifiesto", required=True, help="manifiesto del modelo original (spec/manifiestos): da la plantilla, las fichas de fin y el muestreo")
    g.add_argument("--manifiesto-mayor", help="solo si el hermano grande usa otra plantilla")
    g.add_argument("--guardia", required=True, help="el vigilante de seguridad, en GGUF (ver guardia.py)")
    g.add_argument("--entreno", nargs="+", help="todo lo que se usó al entrenar, en JSONL: el banco y las preguntas de recuerdo")
    g.add_argument("--origen", required=True, help="JSON con cuántas respuestas de entrenamiento dio cada uno: " + ", ".join(ORIGENES))
    g.add_argument("--banco", type=Path, required=True, help="la congelación del banco, hecha antes de entrenar")
    g.add_argument("--tamanos", default="completo", help="completo, mini o H=60,P=20,K=40…")
    g.add_argument("--testigo", default="", help="transacción o página donde quedó apuntado el resumen")
    g.add_argument("--ensayo", action="store_true")
    g = sub.add_parser("azar")
    g.add_argument("carpeta", type=Path)
    g = sub.add_parser("banco")
    g.add_argument("salida", type=Path)
    g.add_argument("--calibracion", required=True)
    g.add_argument("--testigo", default="", help="transacción o página donde quedó apuntado el resumen")
    sub.add_parser("tipos")
    a = ap.parse_args(argv)

    if a.orden == "banco":
        from banco.familias import FAMILIAS
        if a.salida.exists():
            raise SystemExit("el banco ya está congelado en ese fichero")
        from .calibrar import comprobar_medidas
        from .preguntas import BancoReal
        r, cal, banco = reparto_comprobado(), leer_json(a.calibracion), BancoReal()
        try:
            comprobar_medidas(cal, banco)
        except ValueError as e:
            raise SystemExit(str(e)) from None
        bc = congelar_banco(r, tipos_nuevos(r, FAMILIAS), cal, loteria_sha256(), testigo=a.testigo)
        if not bc["practica"] or not bc["examen"]:
            raise SystemExit("con esta calibración no vale ningún tipo de ejercicio: no se congela nada")
        guardar_json(a.salida, bc)
        print(f"{len(bc['practica'])} tipos para practicar y {len(bc['examen'])} solo de examen, en {len({x[1] for x in bc['examen'].values()})} grupos ({len(bc['nuevos'])} añadidos tras el sorteo)")
        print(f"topes de fichas: {bc['topes']}; el original se corta en {bc['cortes']}")
        print("resumen para apuntar en público antes de entrenar:", sha256_texto(linea_json(bc)))
    elif a.orden == "congelar":
        if (a.carpeta / "congelacion.json").exists():
            raise SystemExit("esta carpeta ya tiene una congelación: un examen no se congela dos veces")
        from .calibrar import cambiados
        from .contaminacion import juntar
        from .preguntas import BancoReal, leer_tamanos
        base, bc = ficha_modelo(a.base, "modelo", a.manifiesto), leer_json(a.banco)
        if p := comprobar_banco(bc, reparto_comprobado(), loteria_sha256()):
            raise SystemExit("\n".join(p))
        if otros := cambiados(bc["huellas"], BancoReal()):
            raise SystemExit(f"el banco ha cambiado desde que se congeló: {', '.join(otros[:5])}")
        c = congelar(a.nombre, base, ficha_modelo(a.anadido or a.modelo, "lora" if a.anadido else "modelo"), ficha_modelo(a.control, "lora") if a.control else None,
                     ficha_modelo(a.mayor, "modelo", a.manifiesto_mayor), bc, leer_tamanos(a.tamanos), origen=leer_json(a.origen), guardia=sha256_fichero(a.guardia),
                     entreno=hashlib.sha256(juntar(a.entreno)).hexdigest() if a.entreno else None, testigo=a.testigo, ensayo=a.ensayo)
        if not a.ensayo:
            apuntar_final(c)
        guardar_json(a.carpeta / "congelacion.json", c)
        print("resumen para apuntar en público:", resumen_congelacion(c))
        print("ronda de azar:", c["ronda"], "a las", time.strftime("%H:%M:%S UTC", time.gmtime(azar_publico.instante(c["ronda"]))))
    elif a.orden == "azar":
        c = leer_json(a.carpeta / "congelacion.json")
        if (a.carpeta / "azar.json").exists():
            raise SystemExit("ya hay azar: no se sortea dos veces")
        v, firma = azar_publico.pedir_ronda(c["ronda"], esperar=True)
        guardar_json(a.carpeta / "azar.json", {"ronda": c["ronda"], "firma": firma.hex(), "azar": v.hex(), "congelacion": resumen_congelacion(c)})
        print("azar comprobado de la ronda", c["ronda"])
    else:
        r = reparto_comprobado()
        print("reparto correcto:", *(f"{len(v)} tipos en {len({tuple(x) for x in v.values()})} grupos para {k};" for k, v in r.items()))


if __name__ == "__main__":
    main()
