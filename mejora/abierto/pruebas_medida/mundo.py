"""Mundos INVENTADOS para probar decidir.py: aquí se sabe la verdad porque la ponemos nosotros. Ningún número de aquí es un resultado.

Cada pregunta tiene una dificultad. Las versiones aciertan o fallan las mismas con una correlación de 0,5, como se midió entre dos
modelos de verdad. Repetir un entrenamiento mueve la nota «suerte» puntos. Los ejercicios son sumas: ninguna palabra.
"""

import numpy as np

from comun.ficheros import guardar_json, guardar_jsonl, sha256_fichero
from scipy.stats import norm

BIEN = {"velocidad": {"escribe": 3100}, "metodos": {"aprender": {"coste_por_pregunta": 1, "trafico_mb": 60, "sencillez": 2}, "cuaderno": {"coste_por_pregunta": 2, "trafico_mb": 1, "sencillez": 1}},
        "entrar_salir": [{"paro_max_minutos": 1, "aporta_en_minutos": 3, "trozos_perdidos": 1, "mismo_sha256": True, "pagado_igual_que_aceptado": True}],
        "mentiroso": {"repaso": 0.1, "pagado_falso": 0, "trozos_falsos": 11, "honrados_acusados": 0, "marca": [3, 300]}, "sin_defensas": {"marca": [270, 300]}}
GANAN = {"red1": 8, "red2": 13, "red4": 18, "sola": 19, "base-breve": 1, "cambios": 17, "metodo-aprender": 9, "metodo-cuaderno": 4, "metodo-grande": 3}


def suma(i: int, bien: bool, v=0) -> dict:
    return {"texto": str(i + 1) if bien else str(-1 - v % 5), "fichas": 3, "fin": "eog"}


def crear(carpeta, ganan=None, semilla=0, suerte=1.0, reps=(4, 5, 6), pequenas=(1, 2, 3), sin_red2=(6,), publicas=0.0, votos=3, hechos=None, p=588, h=280, n=1200):
    z, g = np.random.default_rng(semilla), {**GANAN, **(ganan or {})}
    guardar_json(carpeta / "hechos.json", {"inventado": True, **(BIEN if hechos is None else hechos)})

    def contestar(nombre, filas, comun, gana, muestras=(0,), lat=np.sin(np.pi * 0.25), partida=0.5):
        """gana: puntos de más de cada pregunta. lat: cuánto se parecen dos versiones; de serie, correlación 0,5 entre aciertos."""
        ref, r = norm.ppf(np.clip(partida + gana / 100, 0.02, 0.98)), []
        propio = z.standard_normal(len(filas))
        for v in muestras:
            otro = propio if v == 0 else 0.8 * propio + 0.6 * z.standard_normal(len(filas))
            ok = np.sqrt(lat) * comun + np.sqrt(1 - lat) * otro < ref
            r += [{"q": f["q"], "v": v, **suma(f["i"], bool(b), v)} for f, b in zip(filas, ok) if v == 0 or f["b"] == "P"]  # solo se vota en lo practicado
        guardar_jsonl(carpeta / "respuestas" / f"{nombre}.jsonl", r)

    def examen(ruta, filas):
        guardar_jsonl(ruta, [{k: x for k, x in f.items() if k != "i"} for f in filas])
        guardar_json(ruta.with_suffix(".meta.json"), {"ronda": 1, "sha256": sha256_fichero(ruta), "ensayo": True})

    ej = lambda i: {"enunciado": f"{i} + 1 =", "idioma": "es", "corrector": "numero/1", "parametros": {"respuesta": str(i + 1)}}
    for k in (*pequenas, *reps):
        filas = [{"q": f"{k}-{i:04d}", "b": "P" if i < p else "H", "t": f"t{i % 49}", "g": f"g{i % (49 if i < p else 28)}", "n": 1, "c": "c", "max": 1024, "ej": ej(i + 10), "i": i + 10} for i in range(p + h)]
        examen(carpeta / f"examen-{k}.jsonl", filas)
        comun, de_grupo, soloP = z.standard_normal(p + h), z.normal(0, 4, 28), [f for f in filas if f["b"] == "P"]
        contestar(f"{k}-base", filas, comun, np.zeros(p + h), range(votos + 1))
        vs = ["red1", "red2", "red4", "sola", "base-breve"] if k in reps else [m for m in g if m.startswith("metodo-") and (k <= {"metodo-aprender": 3, "metodo-cuaderno": 2, "metodo-grande": 1}[m])]
        for v in vs:
            if v == "red2" and k in sin_red2:
                continue
            gana = g[v] + (0 if v in ("base-breve", "metodo-grande") else z.normal(0, suerte))
            con_h = v in ("red4", "sola")
            por = np.full(p + h if con_h else p, gana, float)
            if con_h:  # en los tipos nunca practicados mejora la mitad, y no todos los grupos lo mismo
                por[p:] = gana / 2 + de_grupo[np.arange(p, p + h) % 28]
            contestar(f"{k}-{v}", filas if con_h else soloP, comun[:len(por)], por)
    filas = [{"q": f"N-{i}", "b": "N", "t": f"prueba{i % 3}", "g": "x", "n": 1, "c": "x", "max": 1024, "ej": ej(i + 10), "i": i + 10} for i in range(n)]
    guardar_jsonl(carpeta / "publicas.jsonl", [{k: x for k, x in f.items() if k != "i"} for f in filas])
    comun, igual = z.standard_normal(n), {"lat": 0.95, "partida": 0.75}  # en lo público, dos versiones contestan casi lo mismo
    contestar("publicas-base", filas, comun, np.zeros(n), **igual)
    for k in reps:
        contestar(f"publicas-red4-{k}", filas, comun, np.full(n, publicas + z.normal(0, suerte / 5)), **igual)
