"""Pasa el añadido entrenado al formato del motor oficial, lo revisa entero y comprueba que hace lo mismo.

1. convertir: usa `convert_lora_to_gguf.py` de llama.cpp v1.2.0 sin tocarlo (F16).
2. validar: el fichero solo puede tener los tensores esperados, con su forma, valores finitos y los seis datos
   de cabecera esperados. Cualquier cosa de más se rechaza: un dato extra puede ser un disparador escondido.
3. comparar: en respuestas que no se han entrenado, el motor con el añadido tiene que dar la misma probabilidad
   media que el entrenador, con un margen de 0,02 por ficha.

    python -m entrenar.convertir --base /base --entreno /c/c1/finalista-1 --llama llama-src --salida anadido.gguf --modelo M.gguf
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

import numpy as np

from . import formatos as fo
from . import modelo as mo
from . import modelos

COMMIT = "7b923e60af99239b876f33c192b736623ab573cf"  # etiqueta v1.2.0 = b13368
HUELLA = "d1ab040b4b3b8c83671ed1a7f8141f430bed1a8816a1a90963525a423d4eb272"  # resumen de los programas del conversor en ese commit
NOMBRE = "anadido"  # el conversor mete el nombre de la carpeta en el fichero: con uno fijo, el sha256 no cambia
MARGEN = 0.02
MAX_BYTES = 64 << 20


def huella_conversor(llama) -> str:
    """Resumen de los programas que hacen la conversión: tienen que ser los de la versión fijada."""
    llama, h = Path(llama), hashlib.sha256()
    fs = [llama / "convert_lora_to_gguf.py", *(llama / "conversion").glob("*.py"), *(llama / "gguf-py" / "gguf").glob("*.py")]
    for f in sorted(fs, key=lambda f: f.relative_to(llama).as_posix()):
        b = f.read_bytes()
        h.update(f"{f.relative_to(llama).as_posix()} {len(b)}\n".encode() + b)
    return h.hexdigest()


def convertir(anadido, base, llama, salida) -> str:
    """Devuelve el sha256 del fichero GGUF."""
    v = huella_conversor(llama)
    if v != HUELLA:
        raise ValueError(f"el conversor de {llama} no es el de llama.cpp v1.2.0 (huella {v})")
    salida = Path(salida).resolve()
    salida.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as d:
        c = Path(d) / NOMBRE
        c.mkdir()
        for f in ("adapter_model.safetensors", "adapter_config.json"):
            (c / f).write_bytes((Path(anadido) / f).read_bytes())
        tmp = Path(d) / "salida.gguf"
        amb = {k: x for k, x in os.environ.items() if k not in ("PYTHONPATH", "NO_LOCAL_GGUF")} | {"HF_HUB_OFFLINE": "1"}
        r = subprocess.run([sys.executable, str(Path(llama) / "convert_lora_to_gguf.py"), "--base", str(Path(base).resolve()),
                            "--outtype", "f16", "--outfile", str(tmp), str(c)], capture_output=True, text=True, env=amb, cwd=d)
        if r.returncode or not tmp.exists():
            raise RuntimeError("el conversor ha fallado:\n" + r.stderr[-2000:])
        b = tmp.read_bytes()
    parte = salida.with_name(salida.name + ".parte")
    parte.write_bytes(b)
    parte.replace(salida)
    return hashlib.sha256(b).hexdigest()


def cabecera_esperada(arquitectura: str, alfa=mo.ALFA) -> dict:
    return {"general.architecture": arquitectura, "general.type": "adapter", "adapter.type": "lora",
            "general.name": NOMBRE.title(), "adapter.lora.alpha": float(alfa), "general.quantization_version": 2}


def leer_gguf(ruta) -> tuple[dict, dict]:
    """(cabecera, {nombre: matriz}) comprobando que no sobra ni un byte."""
    from gguf import GGMLQuantizationType, GGUFReader

    r = GGUFReader(str(ruta))
    cab = {k: f.contents() for k, f in r.fields.items() if not k.startswith("GGUF.")}
    if int(r.fields["GGUF.version"].contents()) != 3 or int(r.fields["GGUF.kv_count"].contents()) != len(cab):
        raise ValueError("versión de GGUF o cabecera no esperada")
    ts, fin = {}, r.data_offset
    for t in sorted(r.tensors, key=lambda t: t.data_offset):
        if t.name in ts:
            raise ValueError(f"tensor repetido: {t.name}")
        if t.tensor_type != GGMLQuantizationType.F16:
            raise ValueError(f"{t.name} no está en F16")
        if t.data_offset != fin:
            raise ValueError(f"hay bytes de más antes de {t.name}")
        ts[t.name] = np.array(t.data, dtype=np.float16).reshape(tuple(int(x) for x in reversed(t.shape)))
        fin = t.data_offset + -(-t.n_bytes // r.alignment) * r.alignment
    if Path(ruta).stat().st_size not in (fin, fin - (r.alignment - 1)) and Path(ruta).stat().st_size > fin:
        raise ValueError("hay bytes de más al final")
    return cab, ts


def validar(ruta, config: dict, objetivos: str, anadido=None, r=mo.R, alfa=mo.ALFA) -> dict:
    """Lanza ValueError si algo no es exactamente lo esperado. Con `anadido`, compara además todos los valores."""
    if Path(ruta).stat().st_size > MAX_BYTES:
        raise ValueError("el fichero es demasiado grande")
    cab, ts = leer_gguf(ruta)
    esp = cabecera_esperada(modelos.familia(config).gguf, alfa)
    if cab != esp:
        raise ValueError(f"cabecera distinta: sobra {sorted(set(cab) - set(esp))}, falta {sorted(set(esp) - set(cab))}, "
                         f"cambia {[k for k in esp if k in cab and cab[k] != esp[k]]}")
    formas = mo.tensores_gguf(config, objetivos, r)
    if set(ts) != set(formas):
        raise ValueError(f"tensores de más {sorted(set(ts) - set(formas))[:3]} o de menos {sorted(set(formas) - set(ts))[:3]}")
    normas = {}
    for n, t in ts.items():
        if t.shape != formas[n]:
            raise ValueError(f"{n}: forma {t.shape} en vez de {formas[n]}")
        if not np.isfinite(t).all():
            raise ValueError(f"{n}: hay valores que no son números finitos")
    for n in ts:
        if n.endswith(".lora_a"):
            a, b = ts[n].astype(np.float64), ts[n[:-1] + "b"].astype(np.float64)
            normas[n[:-7]] = float(np.sqrt(max(0.0, np.sum((b.T @ b) * (a @ a.T))))) * alfa / r  # tamaño del cambio B·A
    if anadido:
        _mismos_valores(ts, config, objetivos, anadido, r)
    mayor = max(normas, key=normas.get)
    return {"tensores": len(ts), "bytes": Path(ruta).stat().st_size, "sha256": fo.sha_fichero(ruta), "cambio_mayor": [mayor, round(normas[mayor], 5)]}


def _mismos_valores(ts: dict, config: dict, objetivos: str, anadido, r: int) -> None:
    """El conversor no ha cambiado ningún valor: solo puede reordenar filas de B o columnas de A.

    En la atención lineal el motor guarda las cabezas en otro orden, así que se comparan ordenadas.
    """
    from safetensors.numpy import load_file

    p, piezas = load_file(Path(anadido) / "adapter_model.safetensors"), modelos.familia(config).piezas
    if len(p) != len(ts):
        raise ValueError("el conversor ha perdido tensores")
    for i, pieza in modelos.formas(config, objetivos):
        for l, eje in (("A", 1), ("B", 0)):
            a = p[f"base_model.model.model.layers.{i}.{pieza}.lora_{l}.weight"].astype(np.float16)
            b = ts[n := f"blk.{i}.{piezas[pieza]}.weight.lora_{l.lower()}"]
            if not np.array_equal(a, b):
                orden = lambda x, e=eje: sorted(np.ascontiguousarray(np.moveaxis(x, e, 0)).view(np.uint16).tolist())
                if "linear_attn" not in pieza or orden(a) != orden(b):
                    raise ValueError(f"{n}: los valores no son los que se entrenaron")


def parche(ruta, fuentes: list[str], etiqueta: str) -> dict:
    """Bloque `parche` del manifiesto (tipos.Parche)."""
    return {"tipo": "lora", "archivo": Path(ruta).name, "bytes": Path(ruta).stat().st_size, "sha256": fo.sha_fichero(ruta),
            "escala": "1.0", "fuentes": fuentes, "etiqueta": etiqueta}


def media_motor(motor, filas: list[dict]) -> tuple[float, int]:
    """Media de -log p(objetivo) según el motor oficial, ficha a ficha, y número de posiciones."""
    s = n = 0
    for f in filas:
        for t, o in enumerate(f["o"]):
            ops = dict(motor.opciones(f["x"] + f["y"][:t], 80, seguir=t > 0))
            if o not in ops:
                ops = dict(motor.opciones(f["x"] + f["y"][:t], 20000))
            s -= ops[o]
            n += 1
    if not n:
        raise ValueError("no hay ninguna respuesta con la que comparar")
    return s / n, n


def comparar(modelo, gguf, entreno, hilos=4, gpu=False, filas=0) -> dict:
    """¿El fichero que se sirve se comporta como lo que se entrenó?"""
    from .motor_oficial import Motor

    ap = list(fo.leer_jsonl(Path(entreno) / "aparte.jsonl"))
    res = json.loads((Path(entreno) / "resultado.json").read_text())
    if filas and filas < len(ap):
        raise ValueError("hay que comparar todas las filas apartadas: la media del entrenador es de todas")
    r = {}
    for que, anadidos, propia in (("sin", [], res["perdida_aparte_antes"]), ("con", [gguf], res["perdida_aparte_despues"])):
        with Motor(modelo, hilos=hilos, anadidos=anadidos, gpu=gpu) as m:
            v, n = media_motor(m, ap)
        r[que] = {"motor": v, "entrenador": propia, "diferencia": v - propia, "posiciones": n}
    r["bien"] = abs(r["con"]["diferencia"]) <= MARGEN
    return r


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--base", required=True, help="carpeta con config.json del modelo base (no hacen falta los pesos)")
    p.add_argument("--entreno", required=True, help="carpeta que dejó entrenar.py")
    p.add_argument("--llama", required=True, help="código de llama.cpp v1.2.0")
    p.add_argument("--salida", required=True)
    p.add_argument("--modelo", help="fichero GGUF que se sirve: si se da, compara con el entrenador")
    p.add_argument("--fuente", action="append", default=[])
    p.add_argument("--hilos", type=int, default=4)
    p.add_argument("--gpu", action="store_true")
    a = p.parse_args()
    e = Path(a.entreno)
    res = json.loads((e / "resultado.json").read_text())
    if fo.sha_fichero(e / "anadido" / "adapter_model.safetensors") != res["sha256_anadido"]:
        raise SystemExit("el añadido no es el que apuntó el entrenador")
    convertir(e / "anadido", a.base, a.llama, a.salida)
    v = validar(a.salida, mo.leer_config(a.base), res["ajustes"]["objetivos"], anadido=e / "anadido", r=res["ajustes"]["r"], alfa=res["ajustes"]["alfa"])
    out = {"validado": v, "parche": parche(a.salida, a.fuente, "L0")}
    if a.modelo:
        out["comparacion"] = comparar(a.modelo, a.salida, e, a.hilos, a.gpu)
    fo.guardar_json(Path(a.salida).with_suffix(".json"), out)
    print(json.dumps(out, ensure_ascii=False, indent=1))
    if a.modelo and not out["comparacion"]["bien"]:
        raise SystemExit("el motor con el añadido no da lo mismo que el entrenador: no se puede publicar")


if __name__ == "__main__":
    main()
