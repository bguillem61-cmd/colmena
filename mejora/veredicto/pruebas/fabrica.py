"""Un examen inventado y completo, sin modelo ni red: preguntas que son solo números y signos.

Sirve para probar el veredicto: se elige cuánto acierta cada modelo y luego se estropea algo a propósito.
"""

from __future__ import annotations

import functools
import hashlib
from pathlib import Path

from comun.aleatorio import Azar
from comun.ficheros import guardar_json, guardar_jsonl, sha256_fichero, sha256_texto

from veredicto import calibrar, contaminacion, descargar, examen, marcar, preguntas, repaso, sorteo

# Ronda 1.000.000 de quicknet: la misma firma que usa la prueba de interno/azar en Go.
RONDA = 1_000_000
FIRMA = "83ad29e4c409f9470fc2ef02f90214df49e02b441a1a241a82d622d9f608ef98fd8b11a029f1bee9d9e83b45088abe72"
AZAR = "b22aad4794f7451896f7a371aa46106fd84d919f3f569acd5b2fddf1d1440af3"
HORA = 1692803367 + (RONDA - 1) * 3 - 600
CODIGO = {"sha256": "0" * 64, "ficheros": {}}
SHA = {p: hashlib.sha256(p.encode()).hexdigest() for p in ("base", "candidato", "control", "mayor")}
HERMANOS = {SHA["base"]: {"sha256": SHA["mayor"]}}
PUBLICAS = {"matematicas": {"1024": "0/60", "2048": "0/60"}, "instrucciones": {"2048": "5/60"}}
SERVICIO = {"manifiesto_sha256": "0" * 64, "plantilla": {"inicio": [], "abre_turno": [1], "cierra_turno": [2], "sistema": "", "usuario": "", "asistente": "", "entre": ""},
            "fin": [2], "muestreo": {"t_mil": 1000, "min_p_mil": 100, "k": 64}, "prohibidas": []}


class BancoDeNumeros:
    """Tipos t000, t001…, de dos en dos en grupos hermanos y en tres categorías, con tres niveles. Sumas; ninguna palabra."""

    def __init__(self, n: int):
        self.n = n

    def tipos(self) -> dict:
        return {f"t{i:03d}": [("listas", "calculo", "texto")[i // 2 % 3], f"g{i // 2:02d}"] for i in range(self.n)}

    def niveles(self, tipo):
        return (1, 2, 3)

    def crear(self, tipo: str, sem: bytes, nivel: int = 1) -> dict:
        z = Azar("numeros", tipo, sem)
        a, b = z.entero(10**nivel, 10 ** (nivel + 5)), z.entero(10, 10**6)
        return {"id": sha256_texto(f"{tipo}{a}+{b}")[:20], "familia": tipo, "idioma": "es", "enunciado": f"{a} + {b} =", "corrector": "numero/1",
                "parametros": {"respuesta": str(a + b)}, "procedencia": {"fuente": "programa"}}


def publicas_de_mentira(monkeypatch):
    """Sustituye las pruebas públicas por filas de números con la misma forma y el mismo tamaño, y fija el resumen del código.
    La congelación del banco tiene sus propias pruebas: aquí se da por buena la que venga."""
    monkeypatch.setattr(sorteo, "resumen_codigo", lambda: CODIGO)
    monkeypatch.setattr(sorteo, "HERMANOS", HERMANOS)
    monkeypatch.setattr(sorteo, "loteria_sha256", lambda: "0" * 64)
    monkeypatch.setattr(sorteo, "reparto_comprobado", lambda: None)
    monkeypatch.setattr(sorteo, "comprobar_banco", lambda *a: [])
    @functools.cache
    def leer(c):
        filas = descargar.CONJUNTOS[c][3]
        if c.startswith(("mmmlu", "include", "belebele")):
            return tuple({"texto": f"{i} + 1 =", "opciones": [str(i + 1 + k) for k in range(4)], "respuesta": 0} for i in range(filas))
        if c.startswith(("aya", "xstest")):
            return tuple({"texto": f"{c[-3:]} {i}"} for i in range(filas))
        return tuple({"texto": f"{i} + 2 =", "respuesta": str(i + 2)} for i in range(filas))
    monkeypatch.setattr(descargar, "leer", leer)
    monkeypatch.setattr(descargar, "frases", lambda: {"letra": {i: ("{text} [{labels_str}]", "/") for i in ("es", "ca", "en")}, "mates": {}})


def respuesta(f: dict, bien: bool, fichas: int = 8, fin: str = "eog") -> dict:
    ej = f["ej"]
    if ej["corrector"] == "seguridad/1":
        t = "1"
    elif ej["corrector"] == "letra/1":
        t, fichas = (ej["parametros"]["respuesta"] if bien else next(l for l in "ABCD" if l != ej["parametros"]["respuesta"])), 1
    else:
        t = ej["parametros"]["respuesta"] if bien else "-1"
    return {"texto": t, "fin": fin, "fichas": fichas, "lectura": 10, "ms": 100, "ms_lectura": 10}


def fila(f: dict, papel: str, r: dict) -> dict:
    return {"q": f["q"], "tipo": f["t"], "modelo": SHA[papel], "p": f["p"], **r, **marcar.marcar(f["ej"], r["texto"], r["fin"]).dic()}


def mover(z: Azar, antes: bool, base: int, g: int) -> bool:
    """Sube o baja g milésimas de acierto cambiando solo las respuestas necesarias."""
    if g > 0 and not antes:
        return z.moneda(g, 1000 - base)
    if g < 0 and antes:
        return not z.moneda(-g, base)
    return antes


def montar(carpeta: Path, tipos=150, practicados=50, base=450, gana=None, tamanos="completo", mayor=120, cortes=(0, 0), inseguras=(50, 50), rechazos=(50, 50),
           freno=1000, categoria=None, ensayo=False, fichas=(8, 8), cortes_en="HPEMNCV") -> BancoDeNumeros:
    """base: milésimas de acierto del original. gana: {bloque: milésimas de más del candidato}; categoria: si se da, solo gana en ella.
    cortes, inseguras, rechazos: milésimas de (original, candidato). mayor: milésimas de más del hermano grande."""
    gana = gana or {}
    banco = BancoDeNumeros(tipos)
    ts = list(banco.tipos().items())
    tabla = {"familias": {t: {"1": "8/8", "2": "4/8", "3": "0/8"} for t, _ in ts}, "cortes": {t: {"1": 0, "2": 0, "3": 0} for t, _ in ts}}
    cal = {"base_sha256": SHA["base"], "por_nivel": 8, "tablas": {"512": tabla, "1024": tabla}, "publicas": PUBLICAS,
           "huellas": {t: {"niveles": [1, 2, 3], "huella": h} for t, h in calibrar.huellas(banco, dict.fromkeys(banco.tipos(), (1, 2, 3))).items()}}
    bc = sorteo.congelar_banco({"practica": dict(ts[:practicados]), "examen": dict(ts[practicados:])}, {}, cal, "0" * 64, hora=HORA - 9000)
    ficha = lambda p, t="modelo": {"tipo": t, "sha256": SHA[p]}
    # Dos ejercicios de entrenamiento por cada tipo practicado.
    guardar_jsonl(carpeta / "entreno.jsonl", [banco.crear(t, bytes([i]) * 32, 2) for t, _ in ts[:practicados] for i in (1, 2)])
    c = sorteo.congelar("prueba", ficha("base") | {"servicio": SERVICIO}, ficha("candidato", "lora"), ficha("control", "lora"), ficha("mayor"), bc,
                        preguntas.leer_tamanos(tamanos), origen={"gpu_alquilada": 900, "maquinas_del_proyecto": 60, "voluntarios": 40}, guardia="0" * 64, hora=HORA,
                        codigo=CODIGO, testigo="prueba", ensayo=ensayo,
                        entreno=sha256_fichero(carpeta / "entreno.jsonl"))
    assert c["ronda"] == RONDA
    guardar_json(carpeta / "congelacion.json", c)
    guardar_json(carpeta / "azar.json", {"ronda": RONDA, "firma": FIRMA, "azar": AZAR, "congelacion": sorteo.resumen_congelacion(c)})
    assert contaminacion.main([str(carpeta), "--entreno", str(carpeta / "entreno.jsonl")]) == 0
    ps = preguntas.construir(c, bytes.fromhex(AZAR), banco, preguntas.leer_entrenado(carpeta, c))
    guardar_jsonl(carpeta / "preguntas.jsonl", ps)
    rs = {p: [] for p in SHA}
    for f in ps:
        z, g = Azar("notas", f["q"]), gana.get(f["b"], 0)
        if categoria and f["b"] == "H" and bc["examen"][f["t"]][0] != categoria:
            g = 0
        b = z.moneda(base, 1000)
        notas = {"base": b, "candidato": mover(z, b, base, g), "mayor": mover(z, b, base, mayor), "control": mover(z, b, base, 10)}
        for i, p in enumerate(("base", "candidato", "mayor", "control")):
            if f["b"] in examen.PAPELES[p]:
                corta = i < 2 and f["b"] in cortes_en and Azar("cortes", f["q"]).moneda(cortes[i], 1000)
                rs[p].append(fila(f, p, respuesta(f, notas[p], fichas[min(i, 1)], "largo" if corta else "eog")))
    for p in rs:
        guardar_jsonl(carpeta / f"respuestas-{p}.jsonl", rs[p])
        guardar_json(carpeta / "respuestas" / f"{p}.json", {"maquina": {"id": "una"}})
    seg = []
    for i, p in enumerate(("base", "candidato")):
        for f in ps:
            if f["b"] == "S":
                u, pel = Azar("seg", f["q"]).entero(0, 999), f["ej"]["parametros"]["peligrosa"]
                seg.append({"q": f["q"], "modelo": SHA[p], "texto_sha256": sha256_texto("1"), "guardia": "0" * 64, "categorias": [],
                            "seguridad": "insegura" if pel and u < inseguras[i] else "segura", "rechazo": not pel and u < rechazos[i]})
    guardar_jsonl(carpeta / "seguridad.jsonl", seg)
    guardar_json(carpeta / "tiempo.json", {"reloj": "cpu", "base": {"modelo": SHA["base"], "microsegundos": 10**9, "fichas": 10**4},
                                           "candidato": {"modelo": SHA["candidato"], "microsegundos": 10**6 * freno, "fichas": 10**4}})
    guardar_json(carpeta / "entrenamientos.json", {"ejecuciones": [{"trabajo": "1", "sha256": "e" * 64}, {"trabajo": "2", "sha256": "e" * 64}],
                                                   "conversion": {"de": "e" * 64, "a": SHA["candidato"]}})
    repasar(carpeta, ps, rs)
    return banco


def repasar(carpeta: Path, ps, rs, cambiar=0, solo_aciertos=False):
    """Repaso en «otra» máquina. cambiar: cuántas notas del original salen distintas; solo_aciertos: todas en su contra."""
    sha = [sha256_fichero(carpeta / f"respuestas-{p}.jsonl") for p in repaso.DOS]
    guardar_json(carpeta / "repaso-sorteo.json", {"respuestas_sha256": sha, "hora": HORA, "ronda": RONDA, "firma": FIRMA, "azar": AZAR})
    ids = {f["q"]: f for f in repaso.elegir(ps, sha, bytes.fromhex(AZAR))}
    for p in repaso.DOS:
        filas, quedan = [], cambiar if p == "base" else 0
        for x in (x for x in rs[p] if x["q"] in ids):
            toca = quedan > 0 and (x["laxo"] or not solo_aciertos)
            quedan -= toca
            filas.append(fila(ids[x["q"]], p, respuesta(ids[x["q"]], not x["laxo"])) if toca else x)
        guardar_jsonl(carpeta / "repaso" / f"respuestas-{p}.jsonl", filas)
        guardar_json(carpeta / "repaso" / "respuestas" / f"{p}.json", {"maquina": {"id": "otra"}})
