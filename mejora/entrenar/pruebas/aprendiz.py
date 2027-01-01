"""Una IA diminuta que aprende DE VERDAD, en un ordenador sin tarjeta. Para las pruebas en las que hay que ver que se aprende, y no solo que las piezas encajan.

La de diminuto.py son números al azar y un corrector a suertes. Estas son el mismo modelo (un Qwen3.5 de 4 capas: la entrada «solo-pruebas» de interno/aprendido/motor.go) con 128 de ancho, 890.696
números, y ya han ido un rato a la escuela: aciertan menos de la mitad de su materia. Practicando con el Taller del enjambre, y con el corrector de verdad, suben en unos minutos. Cada una es un GGUF de
1,8 MB que abre el motor oficial, con su propio vocabulario: si algo lee las respuestas de una con el de otra, no sale ni una bien.

    poner(CARPETA, "sumas")                         deja en la carpeta modelo.gguf, man.json (su ficha), base/ (lo mismo, para el Taller), banco.jsonl, lista.jsonl y examen.jsonl
    python aprendiz.py examen CARPETA [LO_APRENDIDO.safetensors]      cuántas acierta de las del examen, que no están ni en la escuela ni en la práctica
    python aprendiz.py escuela sumas                vuelve a fabricar el GGUF. Minutos, y pide LLAMA_SRC

Dos practican ejercicios del gimnasio y tienen el mismo vocabulario, como las de verdad: «red», que sabe poco, y «aspirante», que sale mejor de fábrica y practica más cosas. Piden Reasoning Gym.
    aspirante(CARPETA, "aspirante")                 además de lo anterior, deja asp.json, su fichero para presentarla (mejora/aspirantes.py)
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import random
import shutil
import subprocess
import sys
import time
from dataclasses import dataclass
from pathlib import Path

AQUI = Path(__file__).resolve().parent
sys.path[:0] = [p for p in (str(AQUI), str(AQUI.parents[1])) if p not in sys.path]
SRC = Path(os.environ.get("LLAMA_SRC", "/root/herr/llama-src"))
PESOS = AQUI / "aprendices"

try:
    import gguf  # noqa: F401
except ImportError:  # el Python de los puestos no lo trae
    sys.path.append(str(SRC / "gguf-py"))

import diminuto as di  # noqa: E402

FIN, ABRE, CIERRA = 256, 257, 258  # detrás de los 256 bytes: las fichas de control, y luego las frases fijas, que son una sola ficha cada una
QWEN = {"sistema": "system\n", "usuario": "user\n", "asistente": "assistant\n<think>\n\n</think>\n\n", "entre": "\n"}
NUNCA = 400  # ejercicios que solo salen en el examen


@dataclass(frozen=True)
class Materia:
    ejercicios: object  # () -> (los de la escuela con su respuesta, los de practicar, los del examen)
    salto: int  # de cuánto se mueven los números de las letras: dos materias, dos vocabularios
    hasta: float = 0.35  # se sale de la escuela al acertar esto
    frases: object = tuple  # () -> lo que es una sola ficha
    tareas: dict | None = None  # las del gimnasio, como en una aspirante


def _cuentas(signo: str, hace):
    """Todas las cuentas de dos números menores de cien, repartidas con semilla fija."""
    def ejercicio(a, b):
        return {"id": f"solo-pruebas/{a}{signo}{b}", "familia": "solo-pruebas/cuentas", "idioma": "es", "enunciado": f"{a}{signo}{b}", "corrector": "numero/1", "parametros": {"respuesta": str(hace(a, b))},
                "procedencia": {"fuente": "programa"}}

    todas = [(a, b) for a in range(100) for b in range(100)]
    random.Random(5).shuffle(todas)
    es = [ejercicio(a, b) for a, b in todas]
    return [(e, e["parametros"]["respuesta"]) for e in es[NUNCA + 3000:]], es[NUNCA:NUNCA + 3000], es[:NUNCA]


def _gimnasio(tareas: dict):
    """Ejercicios de los de verdad (banco/gimnasio.py). Pide Reasoning Gym."""
    from banco import gimnasio as gim

    clase = [(e, gim.canonica(e)) for t, ns in tareas.items() for n in ns for i in range(ESCUELA // sum(map(len, tareas.values()))) if (e := gim.fabricar(t, n, "escuela", i, gim.PARTES["practica"]))]
    return clase, gim.pedir(tareas, 3000, "practica/aprendiz", "practica", 1), gim.pedir(tareas, NUNCA, "examen/aprendiz", "examen", 1)


def _frases(tareas: dict) -> tuple:
    """Lo que no cambia de un ejercicio a otro es una sola ficha, y también cada cifra o letra con lo que la separa de la de antes: así cuestan lo mismo que una suma."""
    from banco import gimnasio as gim

    fijas = [os.path.commonprefix([e["enunciado"].strip() for i in range(200) if (e := gim.fabricar(t, n, "frases", i))]) for t, ns in tareas.items() for n in ns]
    return (gim.SISTEMA.strip(), "<answer>", "</answer>", *(f" {c}" for c in "0123456789"), *(f", {c}" for c in "abcdefghijklmnopqrstuvwxyz"), *dict.fromkeys(fijas))


def _del_gimnasio(hasta: float, **tareas) -> Materia:
    """Todas estas tienen el mismo vocabulario, como los dos modelos de verdad que trae el programa."""
    return Materia(lambda: _gimnasio(tareas), 0, hasta, lambda: _frases(DEL_GIMNASIO), tareas)


ESCUELA = 24000
# De los ejercicios de verdad, los que un modelo así aprende en minutos: mirar las casillas de al lado y contar pocas cosas. En la espiral y en los palíndromos no acertó ni uno.
DEL_GIMNASIO = {"binary_alternation": [7], "binary_matrix": [4, 5, 7, 8], "game_of_life": [8]}
MATERIAS = {
    "sumas": Materia(lambda: _cuentas("+", lambda a, b: a + b), 0),
    "restas": Materia(lambda: _cuentas("-", lambda a, b: a - b), 100),
    # Con ejercicios del gimnasio, para una red entera: la de la red, que sabe poco, y una aspirante que sale mejor de fábrica y practica más cosas.
    "red": _del_gimnasio(0.3, binary_alternation=[7], binary_matrix=[4, 7]),
    "aspirante": _del_gimnasio(0.55, **DEL_GIMNASIO),
}


# --- El vocabulario: una ficha por byte y una por frase fija ---


def _letras() -> list[str]:
    """La letra con la que escribe cada byte la familia de GPT-2."""
    ven = [*range(33, 127), *range(161, 173), *range(174, 256)]
    otras = iter(range(256, 512))
    return [chr(b) if b in ven else chr(next(otras)) for b in range(256)]


def fichas(m: Materia) -> tuple[list[str], list[int]]:
    """El texto y el tipo de cada ficha: 1, normal; 3, de control; 4, una que el motor reconoce siempre."""
    l, frases = _letras(), [QWEN["sistema"], QWEN["usuario"], QWEN["asistente"], *m.frases()]
    ts = [l[(i + m.salto) % 256] for i in range(256)] + ["<|endoftext|>", "<|im_start|>", "<|im_end|>", "ĠĠ", *frases]
    return ts + [f"<|nada-{i}|>" for i in range(len(ts), di.VOCAB)], [1] * 256 + [3] * 3 + [1] + [4] * len(frases) + [3] * (di.VOCAB - len(ts))


def _solo_vocabulario(m: Materia, ruta: Path) -> None:
    """Un GGUF sin pesos, del que convertir_diminuto.py copia el vocabulario."""
    from gguf import GGUFWriter

    ts, tipos = fichas(m)
    w = GGUFWriter(str(ruta), "qwen35")
    w.add_tokenizer_model("gpt2")
    w.add_tokenizer_pre("qwen35")
    w.add_token_list(ts)
    w.add_token_types(tipos)
    w.add_token_merges(["Ġ Ġ"])  # el motor no admite una lista vacía
    w.add_eos_token_id(CIERRA)
    w.add_pad_token_id(FIN)
    w.add_add_bos_token(False)
    w.write_header_to_file()
    w.write_kv_data_to_file()
    w.close()


def ficha(gguf_: Path, nombre: str) -> dict:
    """La ficha del modelo, como la de uno de verdad: con la plantilla de Qwen, su licencia y su huella."""
    from enjambre.registros import _fichas_gguf

    b, usadas = gguf_.read_bytes(), next(i for i, t in enumerate(_fichas_gguf(gguf_)) if t.startswith("<|nada-"))
    return {"v": 1, "modelo": {"nombre": f"Aprendiz de {nombre}", "origen": "solo-pruebas", "licencia": "Apache-2.0", "archivo": f"aprendiz-{nombre}.gguf", "bytes": len(b), "sha256": hashlib.sha256(b).hexdigest(),
                               "fuentes": [f"https://pruebas.invalid/aprendiz-{nombre}.gguf"]},
            "plantilla": {"inicio": [], "abre_turno": [ABRE], "cierra_turno": [CIERRA]} | QWEN, "prohibidas": [ABRE, *range(usadas, di.VOCAB)], "fin": [FIN, CIERRA],
            "muestreo": {"t_mil": 1000, "min_p_mil": 100, "k": 64}, "motor": "b13368", "umbrales": {"r_bien": 50, "r_mal": 200, "min_w": 10000, "salto_d": 1000, "castigos": False}}


# --- Usarla ---


def config() -> dict:
    c = di.config_qwen35(vocab=di.VOCAB, capas=4)
    c["text_config"] |= {"hidden_size": 128, "intermediate_size": 384}
    return c


def poner(carpeta, nombre: str) -> dict:
    """Deja en la carpeta todo lo que hace falta para enseñarla. Devuelve su ficha."""
    from entrenar import formatos as fo
    from entrenar.desempaquetar import desempaquetar

    d = Path(carpeta)
    d.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(PESOS / f"{nombre}.gguf", d / "modelo.gguf")
    man = ficha(d / "modelo.gguf", nombre)
    fo.guardar_json(d / "man.json", man)
    desempaquetar(d / "modelo.gguf", d / "base", man["modelo"]["sha256"])
    _, practica, examen = MATERIAS[nombre].ejercicios()
    fo.guardar_jsonl(d / "banco.jsonl", practica)
    fo.guardar_jsonl(d / "lista.jsonl", [{"e": e["id"]} for e in practica])
    fo.guardar_jsonl(d / "examen.jsonl", examen)
    return man


def aspirante(carpeta, nombre: str, azar="falso:ensayo:1", **ajustes) -> bytes:
    """Su fichero, para presentarla. `azar`: de dónde lo saca la red en la que se presenta, que va en su receta."""
    import aspirantes as asp
    from enjambre import ensayo_relevo as er
    from entrenar import formatos as fo

    d, man = Path(carpeta), poner(carpeta, nombre)
    serie = json.loads((AQUI.parents[1] / "datos" / "grande" / "de_serie.json").read_text(encoding="utf-8"))
    suyos = {k: v for k, v in (er.ms.AJUSTES | er.AJUSTES | er.APRENDE).items() if k in serie["ajustes"] or k in er.AJUSTES or k in er.APRENDE} | {"minutos": 0.0, "equipos_al_empezar": 1, "repasar_cada": 2, "copia_cada": 5, "apartar": 0}
    fo.guardar_json(d / "serie.json", {"ajustes": suyos | ajustes, "relevo": er.RELEVO | {"joven": 0, "azar": azar}, "ejercicios": 2000})
    fo.guardar_json(d / "tareas.json", MATERIAS[nombre].tareas)
    asp.main(["preparar", "--manifiesto", str(d / "man.json"), "--config", str(d / "base" / "config.json"), "--tareas", str(d / "tareas.json"), "--serie", str(d / "serie.json"), "--nombre", man["modelo"]["nombre"],
              "--vocabulario", fo.sha_fichero(d / "base" / "tokenizer.json"), "--tarjeta", "1", "--memoria", "1", "--salida", str(d / "asp.json")])
    return (d / "asp.json").read_bytes()


def examen(carpeta, aprendido=None) -> list[bool]:
    """Si acierta cada pregunta del examen, sin azar, con lo aprendido (el fichero que deja `guardar_copia`, o sus números) o tal como es."""
    import torch
    from enjambre import paquetes as pq
    from entrenar import formatos as fo
    from entrenar import modelo as mo
    from entrenar import modelos

    d = Path(carpeta)
    m = mo.cargar_base(d / "base", "f32")
    if aprendido is not None:
        formas = modelos.tensores_peft(mo.leer_config(d / "base"), "todo", 16)
        m, x = mo.poner_anadido(m, "todo", bytes(32)), aprendido if hasattr(aprendido, "dtype") else pq.leer_copia(aprendido, formas)
        with torch.no_grad():
            for p, t in zip(mo.parametros(m).values(), pq.repartir(x, formas).values()):
                p.copy_(torch.from_numpy(t))
    return _aciertan(m, json.loads((d / "man.json").read_text()), d / "base", list(fo.leer_jsonl(d / "examen.jsonl")))


def _aciertan(m, man: dict, vocabulario, es: list[dict]) -> list[bool]:
    from abierto.escribir import Escritor, Peticion
    from enjambre.registros import corregir
    from entrenar.plantilla import Fichero, Plantilla

    f = vocabulario if isinstance(vocabulario, Fichero) else Fichero(vocabulario)
    pl = Plantilla(man, f.fichas)
    ys = Escritor(m, man, 128, 64).escribir([Peticion(pl.entrada(e), 0, azar=False) for e in es])
    return [y["x"] == "eog" and bool(corregir(e, f.texto(y["f"])).robusta) for e, y in zip(es, ys)]


def _por_tarea(es: list[dict], bien: list[bool]) -> str:
    r = {}
    for e, b in zip(es, bien):
        r.setdefault(f"{e['tipo']} {e['nivel']}" if "tipo" in e else e["familia"], []).append(b)
    return "; ".join(f"{k}, {100 * sum(v) / len(v):.0f}" for k, v in sorted(r.items()))


# --- La escuela: copiar soluciones, como cualquier modelo antes de practicar ---


def escuela(nombre: str, salida: Path, tope=3000) -> None:
    import torch
    import torch.nn.functional as F
    from entrenar import formatos as fo
    from entrenar import modelo as mo
    from entrenar.desempaquetar import _leer, vocabulario
    from entrenar.plantilla import Fichero, Plantilla
    from safetensors.torch import save_file

    torch.manual_seed(1)
    m, t0, azar = MATERIAS[nombre], time.time(), random.Random(1)
    lote = 128 if m.tareas else 256
    tmp = salida.parent / f".{nombre}"
    shutil.rmtree(tmp, ignore_errors=True)
    di.crear(tmp / "hf", semilla=1, tipo=torch.float32, conf=config())
    _solo_vocabulario(m, tmp / "vocabulario.gguf")
    vocabulario(_leer(tmp / "vocabulario.gguf")[1]).save(str(tmp / "tokenizer.json"))
    f, man = Fichero(tmp), ficha(tmp / "vocabulario.gguf", nombre)
    pl, (clase, _, examen_) = Plantilla(man, f.fichas), m.ejercicios()
    clase = [(pl.entrada(e), [*f.fichas(r), CIERRA]) for e, r in clase]
    red = mo.cargar_base(tmp / "hf", "f32")
    with torch.no_grad():  # los pesos de diminuto.py son para que las piezas encajen, no para aprender
        for n, p in red.named_parameters():
            if p.dim() == 2:
                p.normal_(0, 0.02)
            elif n.endswith("norm.weight"):
                p.fill_(1.0 if "linear_attn.norm" in n else 0.0)
    ps = list({id(p): p for p in red.parameters()}.values())
    for p in ps:
        p.requires_grad_(True)
    opt, bien = torch.optim.AdamW(ps, lr=2e-3, weight_decay=0.01), 0.0
    for paso in range(1, tope + 1):
        g = azar.sample(clase, lote)
        ids = torch.zeros(lote, max(len(x) + len(r) for x, r in g), dtype=torch.long)
        y = torch.full_like(ids, -100)
        for k, (x, r) in enumerate(g):
            ids[k, :len(x) + len(r)] = torch.tensor(x + r)
            y[k, len(x) - 1:len(x) - 1 + len(r)] = torch.tensor(r)
        l = F.cross_entropy(F.linear(red.model(input_ids=ids, use_cache=False).last_hidden_state, red.lm_head.weight).transpose(1, 2), y, ignore_index=-100)
        opt.zero_grad()
        l.backward()
        torch.nn.utils.clip_grad_norm_(ps, 1.0)
        opt.step()
        if paso % (40 if bien < 0.2 else 10) == 0:  # al final sube de golpe: de 40 a 81 en cuarenta pasos
            de = _aciertan(red, man, f, examen_)
            bien = sum(de) / len(de)
            print(f"[{time.time() - t0:4.0f} s] {nombre}, paso {paso}: pérdida {float(l):.3f}; del examen acierta {100 * bien:.1f} de cada 100 ({_por_tarea(examen_, de)})", flush=True)
            if bien >= m.hasta:
                break
    save_file({n.replace("model.", "model.language_model.", 1): p.detach().to(torch.bfloat16).contiguous() for n, p in red.named_parameters() if n != "lm_head.weight"}, tmp / "hf" / "model.safetensors", {"format": "pt"})
    r = subprocess.run([sys.executable, AQUI / "convertir_diminuto.py", SRC, tmp / "vocabulario.gguf", tmp / "hf", salida, "bf16"], capture_output=True, text=True, env=os.environ | {"HF_HUB_OFFLINE": "1"})
    if r.returncode:
        raise SystemExit(r.stderr[-3000:])
    shutil.rmtree(tmp)
    print(f"{salida}: {salida.stat().st_size} bytes, sha256 {fo.sha_fichero(salida)}")


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    s = p.add_subparsers(dest="que", required=True)
    q = s.add_parser("escuela")
    q.add_argument("materia", choices=MATERIAS)
    q.add_argument("--salida", type=Path)
    q = s.add_parser("poner")
    q.add_argument("carpeta", type=Path)
    q.add_argument("materia", choices=MATERIAS)
    q = s.add_parser("aspirante")
    q.add_argument("carpeta", type=Path)
    q.add_argument("materia", choices=[n for n, m in MATERIAS.items() if m.tareas])
    q = s.add_parser("examen")
    q.add_argument("carpeta", type=Path)
    q.add_argument("aprendido", type=Path, nargs="?")
    a = p.parse_args()
    if a.que == "escuela":
        PESOS.mkdir(exist_ok=True)
        escuela(a.materia, a.salida or PESOS / f"{a.materia}.gguf")
    elif a.que == "aspirante":
        aspirante(a.carpeta, a.materia)
    elif a.que == "poner":
        print(json.dumps(poner(a.carpeta, a.materia)["modelo"], ensure_ascii=False))
    else:
        r = examen(a.carpeta, a.aprendido)
        print(f"acierta {100 * sum(r) / len(r):.1f} de cada 100")


if __name__ == "__main__":
    main()
