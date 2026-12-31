"""Lo que se puede probar del estudio de Qwen4 sin tarjeta, sin pesos y sin Unsloth: un motor de mentira y un Unsloth de mentira, con el mismo programa que dirige.

El ensayo de verdad, con un Qwen4 minúsculo (enano_qwen4.py), el motor oficial y Unsloth en el procesador, se hace a mano: las órdenes están en ese fichero.
"""

import json
import sys
from pathlib import Path

import pytest

from abierto import estudiar_qwen4 as eq
from abierto import pc_corriente as pc
from entrenar import formatos as fo


class Falso:
    """Hace de llama-server: una ficha por letra. Contesta el enunciado al revés; con lo aprendido puesto, además, un punto."""

    arranques, caidas = [], 0

    def __init__(self, modelo, *, contexto, ranuras, hilos, gpu, lora=None, extra=()):
        self.ranuras, self.lora, self.extra, self.contexto = ranuras, lora, extra, contexto

    def __enter__(self):
        Falso.arranques.append((self.ranuras, bool(self.lora)))
        if self.ranuras > 8:
            raise eq.ErrorMotor("no cabe")
        return self

    def __exit__(self, *_):
        pass

    def fichas(self, t):
        return [ord(c) for c in t]

    def pedir(self, ruta, c=None, espera=0):
        if ruta == "/props":
            return {"build_info": "b13368-prueba"}
        if ruta == "/lora-adapters":
            return [{"scale": 1.0}]
        if ruta == "/apply-template":
            return {"prompt": "".join(f"<{m['role'][0]}>{m['content']}" for m in c["messages"]) + "<a>"}
        if ruta == "/tokenize":
            return {"tokens": [9999] if c["content"] == "<|im_end|>" else [ord(x) for x in c["content"]]}
        if Falso.caidas:
            Falso.caidas -= 1
            raise eq.ErrorMotor("CUDA error: an illegal memory access was encountered")
        t = "".join(map(chr, c["prompt"])).split("<u>")[1][:-3]
        if "bucle" in t:
            return {"content": "la" * 60, "tokens": [1, 2] * 60, "tokens_predicted": 120, "stop_type": "limit"}
        r = t[::-1] + ("." if self.lora else "")
        return {"content": r, "tokens": [ord(x) for x in r], "tokens_predicted": len(r), "stop_type": "limit" if "largo" in t else "eos"}


# Hace de Python con Unsloth. El primer intento falla; el segundo estudia, pero no llega a exportar; y al pedírselo otra vez, exporta.
PYTHON = """#!{python}
import json, os, pathlib, sys
a = dict(zip(sys.argv[3::2], sys.argv[4::2]))
print("ruido\\rGRANDE: hola", flush=True)
if a["--parte"] == "estudiar" and "UNSLOTH_GGUF_LORA_INT8" not in os.environ:
    sys.exit("no puedo con esto")
d = pathlib.Path(a["--anadido"])
if a["--parte"] == "estudiar":
    filas = [json.loads(l) for l in open(a["--estudio"])]
    assert filas[0]["y"][-1] == 9999 and a["--minutos"] == "0.5"
    d.mkdir(parents=True)
    (d / "adapter_model.safetensors").write_bytes(b"x")
    (d.parent / "estudio.json").write_text(json.dumps({{"pasos": 3, "perdidas": [1, 2]}}))
else:
    (d / "gguf").mkdir()
    (d / "gguf" / "a-suelto.gguf").write_bytes(b"GGUF attn_qkv attn_gate")
    (d / "gguf" / "b-junto.gguf").write_bytes(b"GGUF attn_qkv_gate")
"""


@pytest.fixture
def puesto(tmp_path, monkeypatch):
    monkeypatch.setattr(eq, "Servidor", Falso)
    monkeypatch.setattr(eq, "poner_motor", lambda a: None)
    monkeypatch.setattr(eq, "poner_conversor", lambda a: tmp_path)
    Falso.arranques = []
    py = tmp_path / "python"
    py.write_text(PYTHON.format(python=sys.executable))
    py.chmod(0o755)
    (tmp_path / "m.gguf").write_bytes(b"GGUF")
    fo.guardar_jsonl(tmp_path / "cuaderno.jsonl", [{"id": f"e{i}", "sistema": "S", "enunciado": f"cuenta {i}", "respuesta": f" son {i}\n"} for i in range(5)])
    fo.guardar_jsonl(tmp_path / "preguntas.jsonl", [{"id": f"p{i}", "sistema": "S" * (i % 2), "enunciado": t} for i, t in enumerate(["hola", "una larga", "el largo", "un bucle"])])
    a = eq.argumentos().parse_args(["--cuaderno", str(tmp_path / "cuaderno.jsonl"), "--preguntas", str(tmp_path / "preguntas.jsonl"), "--salida", str(tmp_path / "r"), "--trabajo", str(tmp_path / "w"),
                                    "--gguf", str(tmp_path / "m.gguf"), "--python", str(py), "--minutos", "0.5", "--a-la-vez", "12"])
    return a


def test_todo_seguido_con_sus_planes_b(puesto, capfd):
    r = eq.todo(puesto)
    antes, despues = (list(fo.leer_jsonl(puesto.salida / f"{n}.jsonl")) for n in ("antes", "despues"))
    assert antes[0] == {"id": "p0", "texto": "aloh", "final": "eog", "fichas": 4} and [x["final"] for x in antes] == ["eog", "eog", "largo", "bucle"]
    assert [x["texto"] for x in despues[:2]] == ["aloh.", "agral anu."] and r["respuestas_identicas"] == 1
    assert Falso.arranques == [(12, False), (8, False), (8, True)]  # con 12 no cabía; la segunda vez ya va con las mismas que la primera
    assert (puesto.salida / "anadido.gguf").read_bytes() == b"GGUF attn_qkv_gate"
    estudio = list(fo.leer_jsonl(puesto.salida / "estudio.jsonl"))
    assert "".join(map(chr, estudio[1]["x"])) == "<s>S<u>cuenta 1<a>" and "".join(map(chr, estudio[1]["y"][:-1])) == "son 1"
    dicho = capfd.readouterr().out
    assert "intento 2 de 3" in dicho and "no puedo con esto" in dicho and "GRANDE: hola" in dicho and "ruido" not in dicho.replace("ruido\r", "").split("LISTO")[1]
    # Otra vez la misma orden: todo está hecho y no se repite nada.
    otra = eq.todo(puesto)
    assert len(Falso.arranques) == 3 and otra["despues"] == r["despues"]
    puesto.minutos = 3.0
    with pytest.raises(SystemExit, match="otro encargo"):
        eq.todo(puesto)


def test_sigue_por_donde_iba_y_no_mezcla(puesto):
    puesto.salida.mkdir()
    eq.contestar(puesto, "antes", puesto.gguf)
    f = puesto.salida / "antes.jsonl"
    lineas = f.read_text().splitlines(True)
    f.write_text("".join(lineas[1:3]) + lineas[3][:10])  # se cortó a media línea, y falta la primera
    eq.contestar(puesto, "antes", puesto.gguf)
    assert f.read_text() == "".join(lineas)
    fo.guardar_jsonl(puesto.preguntas, [{"id": "p0", "enunciado": "otra cosa"}])
    eq.contestar(puesto, "antes", puesto.gguf)
    assert [x["texto"] for x in fo.leer_jsonl(f)] == ["asoc arto"] and len(list(puesto.salida.glob("antes.viejo-*"))) == 1


def test_si_el_motor_se_cae_vuelve_y_sigue(puesto):
    puesto.salida.mkdir()
    Falso.caidas = 3  # en la primera tanda de cuatro solo se salva una respuesta
    r = eq.contestar(puesto, "antes", puesto.gguf)
    assert Falso.arranques == [(12, False), (8, False), (8, False)] and sum(r["finales"].values()) == 4
    assert [x["id"] for x in fo.leer_jsonl(puesto.salida / "antes.jsonl")] == ["p0", "p1", "p2", "p3"]
    Falso.caidas = 10**6
    (puesto.salida / "antes.jsonl").unlink()
    with pytest.raises(SystemExit, match="no aguanta"):
        eq.contestar(puesto, "antes", puesto.gguf)
    Falso.caidas = 0


def test_si_nada_funciona_se_dice_y_quedan_las_de_antes(puesto, monkeypatch):
    monkeypatch.setattr(eq, "INTENTOS", eq.INTENTOS[:1])
    with pytest.raises(SystemExit, match="de ninguna"):
        eq.todo(puesto)
    assert len(list(fo.leer_jsonl(puesto.salida / "antes.jsonl"))) == 4 and not (puesto.salida / "anadido.gguf").exists()


def test_el_ritmo_va_por_reloj():
    assert [round(eq.ritmo(0.0, i), 2) for i in range(6)] == [0.2, 0.4, 0.6, 0.8, 1.0, 1.0]
    assert eq.ritmo(0.5, 100) == 0.5 and eq.ritmo(1.2, 100) == 0.0


def test_contar_por_lo_alto_no_se_queda_corto():
    """Con el tokenizer de verdad de Qwen, si está: nunca menos fichas de las que son."""
    tokenizers = pytest.importorskip("tokenizers")
    f = Path("/root/herr/etapa2/qwen36/tokenizer.json")
    if not f.exists():
        pytest.skip("sin el tokenizer")
    t = tokenizers.Tokenizer.from_file(str(f))
    for x in ("0 1 1 0\n12 345 6\n", "What is 23.45 - 6.7*(8 + 9)?", "Find the length of the shortest path from * to #:\nX X O\n# O *", "AABBCDEABCDDEEABC", "[[1, 2], [3, 40]]", "Sofia says \"Jacob is a knave\"."):
        assert eq.por_lo_alto({"enunciado": x}) >= len(t.encode(x, add_special_tokens=False).ids), x


def test_los_pesos_son_los_de_las_listas():
    for p in (eq.PESOS, pc.PESOS):
        assert p["gguf"] in [n for n, _, _ in p["ficheros"]] and all(len(s) == 64 for _, _, s in p["ficheros"])
        if (f := eq.MEJORA / "enjambre" / p["lista"]).exists():
            x = json.loads(f.read_text())
            assert x["repo"] == p["repo"] and x["revision"] == p["revision"] and {tuple(y) for y in p["ficheros"]} <= {(y["nombre"], y["bytes"], y["sha256"]) for y in x["ficheros"]}


def test_el_reparto_no_pide_todas_las_capas(tmp_path):
    o = pc.Motor(tmp_path, contexto=10, ranuras=2, hilos=1, gpu=True, extra=["-fit", "on"], reparto=True).orden()
    assert "-ngl" not in o and "all" not in o and o[-2:] == ["-fit", "on"]
    assert "-ngl" in pc.Motor(tmp_path, contexto=10, ranuras=2, hilos=1, gpu=True).orden()
