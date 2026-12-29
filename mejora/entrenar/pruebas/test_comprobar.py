"""El camino entero con el motor oficial y un modelo minúsculo: referencia, comprobación de la tarjeta (aquí, procesador),
repaso cruzado y comparación del añadido. El vocabulario es el de verdad; los pesos, al azar."""

import json

from entrenar import comprobar as cb
from entrenar import formatos as fo
from entrenar import repasar as re_

def test_camino_entero(servido, capsys):
    d = servido
    com = ["--manifiesto", str(d / "man.json"), "--banco", str(d / "banco.jsonl")]
    cb.referencia(["--modelo", str(d / "m.gguf"), "--cuantas", "4", "--fichas", "10", "--hilos", "1", "--salida", str(d / "ref.jsonl"), *com])
    assert cb.tarjeta(["--base", str(d / "base"), "--referencia", str(d / "ref.jsonl"), "--salida", str(d / "cero"), "--tipo", "f32", "mixto", "--cpu", *com]) == 0
    r = json.loads((d / "cero" / "comprobacion.json").read_text())
    assert r["mal"] == [] and r["kl_f32"]["kl"] < 1e-4 and abs(r["kl_f32"]["kl"] - r["kl_mixto"]["kl"]) < 1e-5
    assert r["con_y_sin_memoria_f32"]["identicas_al_motor"] == 4 and r["fichas_de_entrada"]["distintas"] == []
    # Y al revés: el motor oficial da por buenas las respuestas escritas aquí.
    fo.guardar_json(d / "turnos.json", {"0": cb.AZAR.hex()})
    re_.cruzar(["--base", str(d / "base"), "--intentos", str(d / "cero" / "respuestas-f32.jsonl"), "--turnos", str(d / "turnos.json"),
                "--modelo", str(d / "m.gguf"), "--muestra", "2", "--hilos", "1", "--salida", str(d / "cruce.jsonl"), *com])
    c = list(fo.leer_jsonl(d / "cruce.jsonl"))
    assert len(c) == 2 and all(x["veredicto"] == "bien" and x["suma_m"] <= 5 for x in c)
