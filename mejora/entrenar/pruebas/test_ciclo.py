"""Ensayo general sin tarjeta: se ejecutan las órdenes EXACTAS que se mandarían a alquilar, con un modelo minúsculo.

Las respuestas no tienen sentido y el corrector acierta a suertes: solo se prueba que el camino no se rompe, que las
dos ejecuciones salen idénticas y que el motor oficial con el añadido da lo mismo que el entrenador. Se calcula en float32:
un modelo tan pequeño y con pesos al azar exagera mucho el redondeo de bf16, al revés que uno de verdad.
"""

import json
import os
import subprocess
import sys
from pathlib import Path

import pytest

import diminuto as di
from entrenar import alquilar as al
from entrenar import ciclo
from entrenar import comprobar as cb
from entrenar import convertir as co
from entrenar import formatos as fo

SRC = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
CORRECTOR = "diminuto:corregir_a_suertes"


@pytest.mark.parametrize("servido", ["qwen35"], indirect=True)
def test_ciclo_entero(servido, tmp_path, monkeypatch):
    d, c, sal, base = servido, tmp_path / "e" / "c1", tmp_path / "c", tmp_path / "base"
    c.mkdir(parents=True)
    man = json.loads((d / "man.json").read_text())
    (tmp_path / "gguf").mkdir()
    (tmp_path / "gguf" / al.servido(man)["archivo"]).symlink_to(d / "m.gguf")
    preparar = al.preparar_base(man, "/e/c1", al.servido(man))[1]
    amb = os.environ | {"PYTHONPATH": str(Path(di.__file__).parent), "PYTHONDONTWRITEBYTECODE": "1", "OMP_NUM_THREADS": "1",
                        "PATH": f"{Path(sys.executable).parent}:{os.environ['PATH']}"}

    def corre(orden):
        """Lo que haría la máquina alquilada, sin instalar nada y con las carpetas de aquí. Los pesos se preparan solo la primera vez."""
        orden = orden.replace(al.INSTALA, "set -euo pipefail; ").replace(preparar if base.exists() else "\0", "")
        for a, b in (("/tmp/base", base), ("/tmp/modelo.gguf", tmp_path / "modelo.gguf"), ("/gguf/", f"{tmp_path}/gguf/"), ("/e/", f"{c.parent}/"),
                     ("/c/", f"{sal}/")):
            orden = orden.replace(f" {a}", f" {b}")
        r = subprocess.run(["bash", "-c", orden], capture_output=True, text=True, env=amb, cwd=al.MEJORA, timeout=1500)
        assert r.returncode == 0, f"{orden}\n{r.stdout[-1500:]}\n{r.stderr[-2500:]}"
        return r.stdout

    fo.guardar_jsonl(d / "banco12.jsonl", [di.ejercicio(i) for i in range(12)])
    fo.guardar_jsonl(d / "recuerdo.jsonl", [di.ejercicio(i) | {"corrector": "recuerdo"} for i in range(50, 53)])
    cb.referencia(["--modelo", str(d / "m.gguf"), "--manifiesto", str(d / "man.json"), "--banco", str(d / "banco12.jsonl"), "--cuantas", "4",
                   "--fichas", "8", "--hilos", "1", "--salida", str(d / "ref2.jsonl")])
    aj = {"max_fichas": 10, "pasos_grpo": 3, "pasos_prueba": 3, "corrector": CORRECTOR, "maquinas_intentos": 2, "solo_pruebas": "--cpu --tipo f32", "turno": 7,
          "azar_entreno": "ab" * 32, "orden_examen": "true"}

    def orden(*x):
        monkeypatch.setattr(sys, "argv", ["ciclo", *map(str, x)])
        return ciclo.main()

    orden("pruebas", "--ciclo", c, "--manifiesto", d / "man.json", "--banco", d / "banco12.jsonl", "--referencia", d / "ref2.jsonl")
    ts = al.trabajos("c1", aj, man)
    corre(ts["previo"][0]["orden"])
    assert "no:" not in (sal / "c1/previo/montajes.json").read_text() and (base / "model.safetensors").read_bytes() == (d / "base/model.safetensors").read_bytes()
    s = corre(ts["0"][0]["orden"].replace("--pasos 5 ", "--pasos 1 "))
    assert "TODO BIEN" in s and "COMPROBACION_CON_FALLOS" not in s
    corre(ts["0b"][0]["orden"])
    assert orden("iguales", sal / "c1/trabajo0/cincuenta-1", sal / "c1/trabajo0/cincuenta-2") == 0
    orden("tasas", "--base", base, "--manifiesto", d / "man.json", "--banco", d / "banco12.jsonl", "--intentos", sal / "c1/trabajo0/tasas",
          "--corrector", CORRECTOR, "--salida", tmp_path / "tasas.jsonl")
    assert sum(x["respuestas"] for x in fo.leer_jsonl(tmp_path / "tasas.jsonl")) == 2 * 12 * 8

    # Trabajo 1: intentos y repaso, en dos máquinas. Los ficheros de entrada los haría «ciclo congelar» con drand.
    for a, b in (("banco.jsonl", "banco12.jsonl"), ("recuerdo.jsonl", "recuerdo.jsonl")):
        (c / a).write_text((d / b).read_text())
    fo.guardar_json(c / "turnos.json", {"7": "cd" * 32})
    fo.guardar_jsonl(c / "asignadas.jsonl", [{"e": e, "t": [7, fo.CERO, 0]} for e in fo.leer_banco([c / "banco.jsonl", c / "recuerdo.jsonl"])])
    for t in ts["1"]:
        corre(t["orden"])
    corre(f"python -m entrenar.elegir --base {base} --manifiesto {d / 'man.json'} --banco {c / 'banco.jsonl'} {c / 'recuerdo.jsonl'} "
          f"--asignadas {c / 'asignadas.jsonl'} --intentos {sal / 'c1/intentos'} {sal / 'c1/intentos-recuerdo'} --azar-sorteo {'ef' * 32} "
          f"--corrector {CORRECTOR} --revisiones {sal / 'c1/revisiones'} --salida {tmp_path / 'datos'}")
    inf = json.loads((tmp_path / "datos" / "informe.json").read_text())
    if not inf["ejercicios_aprendibles"] or not inf["filas"]:
        pytest.skip("con estos pesos al azar no ha salido ningún grupo útil")
    for f in ("aprendibles.jsonl", "datos.jsonl"):
        (c / f).write_text((tmp_path / "datos" / f).read_text())

    # Trabajo 2: dos ejecuciones del finalista y el control.
    for t in ts["2"]:
        corre(t["orden"])
    assert orden("iguales", sal / "c1/finalista-1", sal / "c1/finalista-2") == 0
    assert json.loads((sal / "c1/finalista-1/resultado.json").read_text())["base"]["modelo_sha256"] == man["modelo"]["sha256"]
    corre(ts["control"][0]["orden"].replace("--datos", "--aparte 2 --datos"))
    # Conversión y comparación con el motor oficial.
    corre(f"python -m entrenar.convertir --base {base} --entreno {sal / 'c1/finalista-1'} --llama {SRC} --salida {tmp_path / 'f.gguf'}")
    e = sal / "c1/control"
    co.convertir(e / "anadido", base, SRC, tmp_path / "k.gguf")
    r = co.comparar(d / "m.gguf", tmp_path / "k.gguf", e, hilos=1)
    print(inf, r)
    assert r["bien"] and abs(r["sin"]["diferencia"]) < 0.02
