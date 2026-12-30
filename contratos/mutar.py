#!/usr/bin/env python3
"""Rompe los contratos a propósito, de cientos de formas pequeñas, y mira si alguna prueba se queja.

Un cambio que ninguna prueba nota («superviviente») señala algo sin comprobar, o un cambio que no cambia nada.
No toca los ficheros del proyecto: trabaja en copias temporales. Hace falta Foundry y haber hecho `npm ci`.

  python3 mutar.py                                 todo, de uno en uno (unas horas)
  python3 mutar.py --trabajadores 4                varios a la vez
  python3 mutar.py --parte 2/6                     solo una parte, para repartirlo entre varias máquinas
  python3 mutar.py --resultados r.jsonl            guarda lo hecho y sigue donde se quedó
  python3 mutar.py --contar                        solo dice cuántos cambios hay
  python3 mutar.py --desde main                    solo las líneas distintas de las de esa rama o versión de git

Termina con 0 si no sobrevive ninguno por sorpresa, con 1 si hay alguno que mirar (sobrevive, o no se ha podido probar) y con 2 si
las pruebas ya fallaban.
"""

import argparse
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import threading
import time

AQUI = os.path.dirname(os.path.abspath(__file__))
CONTRATOS = ["Moneda", "Caja", "Boveda", "Fondo", "Liquidador", "Registro"]

# Las pruebas propias de cada contrato van primero: casi todos los cambios caen ahí y se ahorra mucho tiempo.
PROPIAS = {
    "Moneda": "test/{Moneda,Apertura,Ensayo,Ataques}.t.sol",
    "Caja": "test/{Caja,Apertura}.t.sol",
    "Boveda": "test/Boveda.t.sol",
    "Fondo": "test/{Fondo,Ataques}.t.sol",
    "Liquidador": "test/{Liquidador,Sillas,Apertura,Ataques,Mayoria}.t.sol",
    "Registro": "test/Registro.t.sol",
}
# Fuera: las que comparan bytes, tamaños o gas (aquí se compila sin optimizar) y unas pocas muy lentas y repetidas.
NO = "exportado|caben_en_la_red|nunca_pasa_del_tope|igual_que_la_cuenta|llenarla|que_en_go|se_puede_rehacer"
NO += "|cien_anos|ritmo_maximo|sin_nadie_y_red_pequena|en_ningun_sitio|caben_cientos"

# Cambios que no cambian nada, comprobados a mano: contrato, cómo es la línea, cómo queda y por qué. Si la línea se repite, se
# escribe también la de antes.
_PRESUPUESTO = "return (CAP - acunado) * (52 + 9 * (e < 52 ? e : 52)) / 3_120_000;"
_PAGINA = "uint256 hasta = desde >= total ? desde : n > total - desde ? total : desde + n;"
_TRES_DE_CINCO = "return _pagadas < 44 ? uint256(_pagadas) * 3 / 5 : 26;"
_POR_PLAZO = "return c.porPlazo && c.desde > s.hasta && meritoDe(c.quien) > meritoDe(s.quien);"
_VIGENTE = "if (c.quien == address(0) || block.timestamp > c.desde + 14 * DIA || _sentado(c.quien)) return false;"
_LISTA = [
    ("Moneda", _PRESUPUESTO, _PRESUPUESTO.replace("e < 52", "e <= 52"), "con e = 52 da lo mismo"),
    ("Moneda", _PRESUPUESTO, _PRESUPUESTO.replace("e < 52", "e < 53"), "con e = 52 da lo mismo"),
    ("Boveda", "if (block.timestamp < BLOQUEO) return 0;", "if (block.timestamp <= BLOQUEO) return 0;",
     "en ese segundo la lectura también da 0"),
    ("Registro", _PAGINA, _PAGINA.replace("desde >= total", "desde > total"),
     "si son iguales, la página sale vacía igual"),
    ("Registro", _PAGINA, _PAGINA.replace("n > total", "n >= total"), "si son iguales, desde + n es el total"),
    ("Liquidador", "if (quien == address(0) || _sentado(quien)) revert AsientoInvalido();",
     "if (quien == address(1) || _sentado(quien)) revert AsientoInvalido();",
     "las sillas sin rellenar tienen la dirección 0, así que ya cuenta como repetida"),
    ("Liquidador", "if (fin != 0 && block.timestamp <= fin + 30 * DIA) revert HayPendiente();",
     "if (fin != 1 && block.timestamp <= fin + 30 * DIA) revert HayPendiente();",
     "para publicar una época madura ya han pasado más de 37 DIA desde 1970"),
    ("Liquidador", _TRES_DE_CINCO, _TRES_DE_CINCO.replace("< 44", "<= 44"), "3 de cada 5 de 44 son 26"),
    ("Liquidador", _TRES_DE_CINCO, _TRES_DE_CINCO.replace("< 44", "< 45"), "3 de cada 5 de 44 son 26"),
    ("Liquidador", "return (semanas < tope ? semanas : tope) * 2 ** 128 + CAJA.ganado(cuenta);",
     "return (semanas <= tope ? semanas : tope) * 2 ** 128 + CAJA.ganado(cuenta);", "si son iguales, da lo mismo"),
    ("Liquidador", _VIGENTE, _VIGENTE.replace("address(0)", "address(1)"),
     "una candidatura vacía tiene fecha 0 y nunca vale"),
    ("Liquidador", _POR_PLAZO, _POR_PLAZO.replace("c.desde > s.hasta", "c.desde >= s.hasta"),
     "porPlazo solo se apunta cuando el plazo ya había pasado"),
    ("Liquidador", "_sentar(i, c.quien, hasta, true);\ndelete _aspirantes[i];", "",
     "quien ya está sentado no puede tener una candidatura que valga"),
]
_LISTA.append(("Liquidador", "_sentar(i, nuevo, hasta, true);\ndelete _aspirantes[i];", "",
               "la silla estrena un año, así que quien la había pedido antes ya no puede ocuparla"))
for _que, _de in (("Cambio", "_cambios"), ("Accion", "_acciones")):
    _LISTA += [
        ("Liquidador", f"total = {_de}.length;\nuint256 quedan = desde < total ? total - desde : 0;",
         "uint256 quedan = desde <= total ? total - desde : 0;", "si son iguales, la resta da 0"),
        ("Liquidador", f"lista = new {_que}[](n < quedan ? n : quedan);",
         f"lista = new {_que}[](n <= quedan ? n : quedan);", "si son iguales, da lo mismo"),
    ]
EQUIVALENTES = {(contrato, antes, queda): motivo for contrato, antes, queda, motivo in _LISTA}

# Un dato falso de cada tipo, para los avisos.
FALSO = {"address": "address(0)", "bytes32": "bytes32(0)", "bool": "!({})", "string": '""'}


def cambios(contrato, texto):
    """Todas las versiones rotas de un contrato: (contrato, línea, qué, cómo era, cómo queda, texto entero)."""
    lineas = texto.split("\n")
    salida, vistos, en_struct = [], set(), False
    avisos = {n: [x.split()[0] for x in d.split(",")] for n, d in re.findall(r"event (\w+)\(([^)]+)\);", texto)}

    def anadir(i, nueva, que):
        if nueva != lineas[i] and (i, nueva) not in vistos:
            vistos.add((i, nueva))
            copia = lineas[:]
            copia[i] = nueva
            salida.append((contrato, i + 1, que, lineas[i].strip(), nueva.strip(), "\n".join(copia)))

    saltar = ("//", "*", "/*", "import", "pragma", "event", "error", "using", "mapping", '"')
    saltar += ("uint40 private", "uint256 private", "bytes32 private")
    for i, linea in enumerate(lineas):
        limpia = linea.strip()
        if limpia.startswith("struct "):
            en_struct = True
        if en_struct:
            en_struct = limpia != "}"
            continue
        if not limpia or limpia.startswith(saltar) or 'keccak256("' in linea:
            continue
        c = linea.split(" //")[0]
        for m in re.finditer(
            r"(<=|>=|==|!=|&&|\|\||(?<![=<>-])<(?![=<])|(?<![=>-])>(?![=>]))", c
        ):
            otros = {
                "<=": "< >", ">=": "> <", "==": "!=", "!=": "==", "&&": "||", "||": "&&", "<": "<= >", ">": ">= <",
            }[m.group(1)]
            for otro in otros.split():
                anadir(i, c[: m.start()] + otro + c[m.end() :], f"{m.group(1)} -> {otro}")
        for m in re.finditer(r" ([+\-*/]) ", c):
            otro = {"+": "-", "-": "+", "*": "+", "/": "*"}[m.group(1)]
            anadir(i, c[: m.start(1)] + otro + c[m.end(1) :], f"{m.group(1)} -> {otro}")
        for m in re.finditer(r"(\+=|-=)", c):
            otro = {"+=": "-=", "-=": "+="}[m.group(1)]
            anadir(i, c[: m.start()] + otro + c[m.end() :], f"{m.group(1)} -> {otro}")
        for m in re.finditer(r"(?<![\w.\[])(\d[\d_]*)(?![\w\]])", c):
            n = int(m.group(1).replace("_", ""))
            for otro in (n + 1, n - 1):
                if otro >= 0:
                    anadir(i, c[: m.start()] + str(otro) + c[m.end() :], f"{n} -> {otro}")
        if re.match(r"\s*if \(.*\) (revert|continue).*;\s*$", c):
            anadir(i, "", "quitar comprobacion")
        elif re.match(r"\s*if \(.*\) .*;\s*$", c):
            anadir(i, "", "quitar sentencia")
        elif c.rstrip().endswith(";") and re.match(
            r"\s*(delete |emit |\+\+|_\w+\(|\w[\w.\[\]]* (=|\+=|-=) |\w[\w.]*\()", c
        ):
            anadir(i, "", "quitar sentencia")
        if re.match(r"\s*revert ", c):
            anadir(i, "", "quitar revert")
        for m in re.finditer(r"\b(true|false)\b", c):
            otro = "false" if m.group(1) == "true" else "true"
            anadir(i, c[: m.start()] + otro + c[m.end() :], "bool")
        for m in re.finditer(r"!(?!=)", c):
            anadir(i, c[: m.start()] + c[m.end() :], "quitar negacion")
        for m in re.finditer(r" \? ([^?:;]+) : ([^?:;,()]+)(?=[;,)])", c):
            anadir(i, c[: m.start()] + f" ? {m.group(2)} : {m.group(1)}" + c[m.end() :], "cambiar las dos respuestas")
        for m in re.finditer(r"(\d+) \* (?:DIA|dia)\b", c):
            anadir(i, c[: m.start()] + f"{m.group(1)} days" + c[m.end() :], "DIA -> dias de verdad")
        m = re.match(r"(\s*emit (?:\w+\.)?(\w+)\()(.*)\);\s*$", c)
        for k, dato in enumerate(_datos(m.group(3))) if m else []:
            falso = FALSO.get(avisos[m.group(2)][k], "{} + 1" if avisos[m.group(2)][k].startswith("uint") else None)
            if falso:
                datos = _datos(m.group(3))
                datos[k] = falso.format(dato)
                anadir(i, m.group(1) + ", ".join(datos) + ");", "un dato del aviso")
        for m in re.finditer(r"\bmsg\.sender\b", c):
            anadir(i, c[: m.start()] + "tx.origin" + c[m.end() :], "msg.sender -> tx.origin")
    return salida


def _datos(lista):
    """Separa los datos de una llamada por sus comas, sin contar las que van entre paréntesis."""
    datos, nivel = [""], 0
    for letra in lista:
        nivel += (letra in "([") - (letra in ")]")
        if letra == "," and nivel == 0:
            datos.append("")
        else:
            datos[-1] += letra
    return [d.strip() for d in datos]


def tocadas(contrato, version):
    """Números de las líneas de un contrato que no están así en otra versión de git."""
    orden = ["git", "diff", "-U0", version, "--", f"src/{contrato}.sol"]
    texto = subprocess.run(orden, cwd=AQUI, capture_output=True, text=True, check=True).stdout
    trozos = re.findall(r"^@@ -\S+ \+(\d+)(?:,(\d+))? @@", texto, re.M)
    return {n for desde, cuantas in trozos for n in range(int(desde), int(desde) + int(cuantas or 1))}


def forge(carpeta, *filtro):
    # Sin optimizar compila mucho antes, y lo que se prueba es la lógica. El límite de gas corta los bucles sin fin.
    entorno = dict(
        os.environ,
        FOUNDRY_OPTIMIZER="false",
        FOUNDRY_FUZZ_RUNS="12",
        FOUNDRY_INVARIANT_RUNS="12",
        FOUNDRY_GAS_LIMIT="20000000000",
    )
    orden = ["forge", "test", "--fail-fast", "--no-match-test", NO, *filtro]
    r = subprocess.run(orden, cwd=carpeta, env=entorno, capture_output=True, text=True, timeout=1800)
    return r.returncode, r.stdout + r.stderr


def probar(carpeta, contrato):
    """Devuelve si alguna prueba se ha quejado, y cuáles."""
    pasos = [
        ("--match-path", PROPIAS[contrato]),
        ("--no-match-path", "test/{Invariantes,Gas}.t.sol"),
        ("--match-path", "test/Invariantes.t.sol"),
    ]
    for paso in pasos:
        try:
            codigo, texto = forge(carpeta, *paso)
        except subprocess.TimeoutExpired:
            return "muerto", ["(no termina)"]
        if "Compiler run failed" in texto:
            return "no compila", []
        if codigo != 0:
            quejas = sorted(set(re.findall(r"^\[FAIL.*\] (\w+)\(", texto, re.M)))
            # Si ninguna prueba se queja, ha fallado la máquina (memoria, disco...) y no cuenta como cazado.
            return ("muerto", quejas[:3]) if quejas else ("averia", [texto[-300:]])
    return "VIVO", []


def main():
    o = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    o.add_argument("contratos", nargs="*", default=CONTRATOS, help="por defecto, todos")
    o.add_argument("--trabajadores", type=int, default=1)
    o.add_argument("--parte", default="1/1", help="por ejemplo 2/6")
    o.add_argument("--resultados", help="fichero donde guardar y desde donde seguir")
    o.add_argument("--hasta", help="hora UTC a la que parar, por ejemplo 19:45")
    o.add_argument("--desde", help="versión de git: solo se rompen las líneas que han cambiado desde ella")
    o.add_argument("--contar", action="store_true")
    a = o.parse_args()

    originales = {}
    for c in CONTRATOS:
        with open(f"{AQUI}/src/{c}.sol", encoding="utf-8") as f:
            originales[c] = f.read()
    for contrato, antes, _ in EQUIVALENTES:
        entero = "\n".join(["", *(linea.strip() for linea in originales[contrato].split("\n")), ""])
        if entero.count(f"\n{antes}\n") != 1:
            sys.exit(f"La lista de cambios que no cambian nada está vieja: en {contrato}.sol no hay justo una línea «{antes}»")
    todos = [m for c in a.contratos for m in cambios(c, originales[c])]
    if a.desde:
        lineas = {c: tocadas(c, a.desde) for c in a.contratos}
        todos = [m for m in todos if m[1] in lineas[m[0]]]
    k, n = map(int, a.parte.split("/"))
    parte = todos[k - 1 :: n]
    hechos = []
    if a.resultados and os.path.exists(a.resultados):
        with open(a.resultados, encoding="utf-8") as f:
            hechos = [json.loads(linea) for linea in f]
    ya = {(x["f"], x["l"], x["que"], x["desp"]) for x in hechos}
    cola = [m for m in parte if (m[0], m[1], m[2], m[4]) not in ya]
    print(f"{len(todos)} cambios; en esta parte {len(parte)}; quedan {len(cola)}", flush=True)
    if a.contar:
        return 0

    cerrojo, cuenta, sorpresas, inicio = threading.Lock(), {}, [], time.time()
    pendientes = iter(cola)

    def copiar(base):
        carpeta = f"{base}/contratos"
        os.makedirs(carpeta)
        shutil.copytree(f"{AQUI}/../spec/vectores", f"{base}/spec/vectores")
        for x in ("src", "test", "abi", "lib", "node_modules"):
            shutil.copytree(f"{AQUI}/{x}", f"{carpeta}/{x}")
        shutil.copy(f"{AQUI}/foundry.toml", carpeta)
        return carpeta

    def trabajar(carpeta):
        while True:
            with cerrojo:
                m = next(pendientes, None)
            if m is None or (a.hasta and time.strftime("%H:%M", time.gmtime()) >= a.hasta):
                return
            contrato, linea, que, antes, desp, entero = m
            with open(f"{carpeta}/src/{contrato}.sol", "w", encoding="utf-8") as f:
                f.write(entero)
            estado, por = probar(carpeta, contrato)
            with open(f"{carpeta}/src/{contrato}.sol", "w", encoding="utf-8") as f:
                f.write(originales[contrato])
            seguida = originales[contrato].split("\n")[linea - 2].strip() + "\n" + antes
            motivo = EQUIVALENTES.get((contrato, antes, desp)) or EQUIVALENTES.get((contrato, seguida, desp))
            if estado == "VIVO" and motivo:
                estado = "equivalente"
            with cerrojo:
                cuenta[estado] = cuenta.get(estado, 0) + 1
                x = dict(est=estado, f=contrato, l=linea, que=que, antes=antes, desp=desp, por=por)
                if a.resultados:
                    with open(a.resultados, "a", encoding="utf-8") as f:
                        f.write(json.dumps(x, ensure_ascii=False) + "\n")
                if estado in ("VIVO", "averia"):
                    sorpresas.append(x)
                    print(f"{'SOBREVIVE' if estado == 'VIVO' else 'SIN PROBAR'} {contrato}.sol:{linea} ({que})\n    {antes}\n    {desp or '(quitado)'}", flush=True)
                if sum(cuenta.values()) % 25 == 0:
                    print(f"{sum(cuenta.values())} de {len(cola)}: {cuenta} en {(time.time() - inicio) / 60:.0f} min", flush=True)

    with tempfile.TemporaryDirectory(prefix="mutar-") as d:
        carpetas = [copiar(f"{d}/{i}") for i in range(a.trabajadores)]
        # Sin romper nada no se puede quejar ninguna prueba de los tres pasos: si alguna lo hiciera, todo parecería cazado.
        estado, por = probar(carpetas[0], "Liquidador")
        if estado != "VIVO":
            print(f"Las pruebas ya fallan sin tocar nada: {estado} {por}")
            return 2
        hilos = [threading.Thread(target=trabajar, args=(c,)) for c in carpetas]
        for h in hilos:
            h.start()
        for h in hilos:
            h.join()
    print(f"Hechos ahora {sum(cuenta.values())} de {len(cola)}: {cuenta}")
    if sorpresas:
        print(f"{len(sorpresas)} que mirar.")
        return 1
    print("Ninguna sorpresa.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
