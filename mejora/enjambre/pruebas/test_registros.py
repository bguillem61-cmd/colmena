"""Comprobar una carrera abierta con solo sus registros: lo que se lee de un vocabulario, el orden de los ejercicios, y que se ve lo que alguien haya tocado."""

import json
import random
import shutil
import struct
import subprocess
import sys

import pytest

import relevistas as rv
from conftest import AQUI, MEJORA
from enjambre import cuentas as cu
from enjambre import registros as rg
from enjambre.cuaderno_comun import expulsados
from entrenar import formatos as fo
from relevistas import hasta
from test_relevo import cadena_a_mano, sitio  # noqa: F401


def test_el_vocabulario_se_lee_igual_que_con_la_biblioteca(tmp_path):
    tk = pytest.importorskip("tokenizers")
    from tokenizers import decoders, models, pre_tokenizers
    letras = sorted(pre_tokenizers.ByteLevel.alphabet())
    assert {c: b for c, b in rg._bytes_de_letra().items()}.keys() == set(letras)
    fichas = letras + [a + b for a in letras[:40] for b in letras[100:140]]
    t = tk.Tokenizer(models.BPE(vocab={x: i for i, x in enumerate(fichas)}, merges=[]))
    t.decoder = decoders.ByteLevel()
    t.add_special_tokens(["<|fin|>", "<|ñandú 你|>"])
    t.save(str(tmp_path / "tokenizer.json"))
    v, azar = rg.Vocabulario(tmp_path), random.Random(1)
    for n in range(300):
        ids = [azar.randrange(len(fichas) + 2) for _ in range(n % 30)]
        assert v.texto(ids) == t.decode(ids, skip_special_tokens=False), ids
    # Y lo mismo desde el propio modelo.
    s = lambda x: struct.pack("<Q", len(x.encode())) + x.encode()
    kv = [s("general.architecture") + struct.pack("<I", 8) + s("x"), s("un.numero") + struct.pack("<If", 6, 1.5), s("unos.numeros") + struct.pack("<IIQ3i", 9, 5, 3, 1, 2, 3), s("tokenizer.ggml.model") + struct.pack("<I", 8) + s("gpt2"),
          s("tokenizer.ggml.tokens") + struct.pack("<IIQ", 9, 8, len(fichas)) + b"".join(map(s, fichas))]
    (tmp_path / "m.gguf").write_bytes(struct.pack("<4sIQQ", b"GGUF", 3, 0, len(kv)) + b"".join(kv) + b"\0" * 100)
    w = rg.Vocabulario(tmp_path / "m.gguf")
    assert w.n == len(fichas) and all(w.ficha(i) == v.ficha(i) for i in range(w.n)) and w.ficha(w.n) == w.ficha(-1) == b"" != v.ficha(3)
    (tmp_path / "m.gguf").write_bytes(b"GGUF" + b"\1" * 40)
    with pytest.raises(SystemExit):
        rg.Vocabulario(tmp_path / "m.gguf")


def test_el_mismo_orden_de_ejercicios_que_al_entrenar():
    grpo = pytest.importorskip("entrenar.grpo")
    ids, azar = [f"e{i}" for i in range(7)], bytes(range(32))
    assert [x for v in range(4) for x in rg.orden(sorted(ids), azar, v)] == grpo.orden_ejercicios(ids, azar, 28)


def test_cada_ejercicio_con_su_corrector():
    """Sin decirle cuál, vuelve a poner las notas con el que pide cada ejercicio. Los de Reasoning Gym no los conoce el nuestro: si se usara ese, ninguna carrera de verdad cuadraría."""
    pytest.importorskip("reasoning_gym")
    from banco import gimnasio
    from comun import correctores
    e = next(json.loads(l) for l in open(MEJORA / "datos/grande/practica.jsonl", encoding="utf-8"))
    assert e["corrector"].startswith("gimnasio/")
    bien, mal = f"Pienso.\n{gimnasio.canonica(e)}", "<answer>no lo sé</answer>"
    assert [bool(rg.corregir(e, t).robusta) for t in (bien, mal)] == [True, False] and rg.corregir(e, bien) == gimnasio.corregir(e, bien)
    n = {"corrector": "numero/1", "parametros": {"respuesta": "12"}}
    try:
        quiero = correctores.corregir(n, "12")
    except Exception as x:  # noqa: BLE001  (da igual qué pida ese corrector: tiene que ser él)
        with pytest.raises(type(x)):
            rg.corregir(n, "12")
    else:
        assert rg.corregir(n, "12") == quiero
    with pytest.raises(ValueError, match="desconocido"):
        rg.corregir({"corrector": "otro/1"}, "x")


def test_se_comprueba_sin_gradientes(sitio, tmp_path):  # noqa: F811
    a = sitio.crear(pasos_max=8, repasar=0.3)
    es = [*sitio.equipos(a, 2), *sitio.equipos(a, 1, notas_falsas=True)]
    for e in es:
        e.join(60)
    hasta(lambda: a.mesa.fin, "el final")
    malo, puesto = es[2].cuenta.dir, tmp_path / "puesto"
    puesto.mkdir()
    for n in ("mesa.json", "manifiesto.json", "banco.jsonl", "apuntes.jsonl"):  # lo que guarda un puesto
        shutil.copy(a.mesa.dir / n, puesto)
    shutil.copytree(a.mesa.dir / "respuestas", puesto / "respuestas")
    rv.vocabulario(tmp_path / "v.json")
    mira = lambda d, **k: rg.comprobar(d, vocabulario=tmp_path / "v.json", corrector="relevistas:corregir", **k)
    r, cad = mira(puesto, carrera=a.mesa.conf["id"]), a.mesa.cad
    suyos = {x["nombre"] for e in cad.es for x in e.c["aportes"] + e.c["espera"] if x["cuenta"] == malo}
    assert suyos and {x["nombre"] for x in r["malas"]} == suyos and {x["cuenta"] for x in r["malas"]} == {malo}
    assert (r["carrera"], r["apuntes"], r["ultimo"], r["fin"]) == (a.mesa.conf["id"], 8, cad.ultimo, True) and r["aportes"] == len(cad.ids) and r["notas"]
    assert mira(a.mesa.dir) == r, "con la carpeta entera, lo mismo"
    # Un puesto lo hace en una carpeta de paso, y con ella saca después el cuaderno: queda escrito a quién se echó, que sale de la cadena.
    shutil.copytree(puesto, tmp_path / "corte-1")
    assert mira(tmp_path / "corte-1") == r and not (puesto / "estado.json").exists()
    assert expulsados(tmp_path / "corte-1") == expulsados(a.mesa.dir)
    # La orden, tal como la usa el programa de cada semana.
    orden = [sys.executable, "-m", "enjambre.cadena", "comprobar", str(puesto), "--vocabulario", str(tmp_path / "v.json"), "--corrector", "relevistas:corregir"]
    corre = lambda *mas: subprocess.run([*orden, *mas], cwd=MEJORA, env=rv.amb(AQUI), capture_output=True, text=True, timeout=60)
    p = corre()
    assert p.returncode == 0 and json.loads(p.stdout) == r, p.stderr
    # De unas horas nada más: las respuestas de fuera de ellas no hacen falta; la cadena, sí.
    corte = cad.es[4].c["ms"]
    dentro = {x["nombre"] for e in cad.es[4:] for x in e.c["aportes"] + e.c["espera"]}
    for f in (puesto / "respuestas").glob("*.json"):
        if f.name.replace(".json", ".sobre") not in dentro:
            f.unlink()
    p = corre("--desde", str(corte))
    assert p.returncode == 0 and {x["nombre"] for x in json.loads(p.stdout)["malas"]} == suyos & dentro and mira(puesto, hasta=cad.es[0].c["ms"])["notas"] == 0
    assert corre().returncode == 1 and "falta" in corre().stderr
    # Y se ve lo que alguien toque.
    f = next(f for f in (puesto / "respuestas").glob("*.json"))
    antes = f.read_bytes()
    f.write_bytes(antes.replace(b'"n":[1,0]', b'"n":[1,1]').replace(b'"n":[0,1]', b'"n":[1,1]'))
    with pytest.raises(cu.Falsa, match="no es lo que se entregó"):
        mira(puesto, desde=corte)
    f.write_bytes(antes)
    ls = (puesto / "apuntes.jsonl").read_text().splitlines()
    for otras, pega in ((ls[:3] + ls[4:], "no sigue a lo último"), (ls[:-1] + [ls[-1].replace('"f":"0x', '"f":"0y')], "firma")):
        (puesto / "apuntes.jsonl").write_text("".join(l + "\n" for l in otras))
        with pytest.raises(cu.Falsa, match=pega):
            mira(puesto, desde=corte)
    (puesto / "apuntes.jsonl").write_text("".join(l + "\n" for l in ls) + ls[0][:50])  # copiada mientras crecía
    mira(puesto, desde=corte)
    (puesto / "historia.jsonl").write_text(fo.linea({"lr": 1.0, "aportes": []}) + "\n")
    with pytest.raises(cu.Falsa, match="historia"):
        mira(puesto, desde=corte)
    with pytest.raises(cu.Falsa, match="otra carrera"):
        mira(puesto, carrera="0" * 64)


def test_si_aqui_no_se_puede_corregir_no_es_que_mientan(sitio, tmp_path):  # noqa: F811
    """A un puesto sin Reasoning Gym le salían falsas todas las notas buenas, y la orden acababa bien: con los nueve iguales, la semana se cerraba sin pagar a quien enseñó, y nadie lo notaba."""
    a = sitio.crear(pasos_max=8, repasar=0.5)
    for e in sitio.equipos(a, 3):
        e.join(60)
    hasta(lambda: a.mesa.fin, "el final")
    a.apagar()
    rv.vocabulario(tmp_path / "v.json")
    mira = lambda f: rg.comprobar(a.mesa.dir, vocabulario=tmp_path / "v.json", corrector=f"relevistas:{f}")
    assert mira("corregir")["malas"] == []
    corre = lambda *mas: subprocess.run([sys.executable, "-m", "enjambre.cadena", "comprobar", str(a.mesa.dir), "--vocabulario", str(tmp_path / "v.json"), *mas], cwd=MEJORA, env=rv.amb(AQUI),
                                        capture_output=True, text=True, timeout=60)
    p = corre("--corrector", "no_existe:corregir")
    assert p.returncode == 3 and not p.stdout and p.stderr.strip().splitlines()[-1].startswith("NO PUEDO COMPROBARLA: "), (p.returncode, p.stderr)
    # Que salga falso casi todo lo que otros dieron por bueno se dice, pero no para el pago: unas cuentas que mientan y se avalen entre ellas dejarían a todos sin cobrar esa semana.
    p = corre("--corrector", "relevistas:corregir_roto")
    assert p.returncode == 0 and json.loads(p.stdout)["malas"] and p.stderr.startswith("OJO: "), (p.returncode, p.stderr)
    # Una respuesta que el corrector no sabe leer es un cero. Que falte el corrector, la memoria o el disco, no.
    banco = {x["id"]: x for x in rg.lineas(a.mesa.dir / "banco.jsonl")}
    x = next(x for e in a.mesa.cad.es for x in e.c["aportes"])
    for falla, pasa in ((ValueError, False), (KeyError, False), (RecursionError, False), (ZeroDivisionError, False), (ImportError, True), (ModuleNotFoundError, True), (MemoryError, True), (OSError, True)):
        def corrige(*_, falla=falla):
            raise falla("x")
        notas = rg.Notas(a.mesa.conf, banco, rg.Vocabulario(tmp_path / "v.json").texto, corrige)
        if pasa:
            with pytest.raises(falla):
                rg._suyas(a.mesa.dir, x, notas)
        else:
            assert not rg._suyas(a.mesa.dir, x, notas) and notas.nota(next(iter(banco)), {"f": [1], "x": "eog"}) == 0


def test_el_corrector_del_gimnasio_se_prueba_antes(monkeypatch):
    """De cada tarea, su propia solución tiene que salir buena. Si no, o si falta la biblioteca, se para antes de poner una nota."""
    try:
        from banco import gimnasio
    except ImportError:
        with pytest.raises(ImportError):
            rg.funciona([{"corrector": "gimnasio/1", "tipo": "decimal_arithmetic", "entrada": {"answer": "1.5"}}])
        return
    e = next(x for i in range(50) if (x := gimnasio.fabricar("decimal_arithmetic", 1, "prueba", i)))
    rg.funciona([e])
    monkeypatch.setattr(gimnasio, "PROPIOS", {"decimal_arithmetic": lambda *_: (_ for _ in ()).throw(OSError("falta un fichero"))})
    with pytest.raises(rg.Roto, match="decimal_arithmetic"):
        rg.funciona([e])


def test_el_azar_que_publica_una_carrera_es_el_de_drand(tmp_path):
    """Con un azar a su gusto, quien escribe una cadena a solas elegía qué se repasaba y quién. Las rondas las baja y las comprueba quien llama; si falta alguna, se le dicen todas."""
    from test_relevo import cadena_a_mano
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"azar": "drand", "desde": 0})
    conf, k = json.loads((carpeta / "mesa.json").read_text()), [cu.Cuenta.nueva() for _ in range(3)]
    salio = lambda ronda: cu.sha(f"drand {ronda}".encode())

    class Todas(dict):
        __contains__ = lambda _, r: True
        get = lambda _, r, otro=None: salio(r) if not otro else otro
    cad, paso, _ = cadena_a_mano(conf, mesa)
    for _ in range(5):
        cad.azar.memo = Todas()
        paso(k, ms=4000, repasan=True)
    publica = {ronda: v for e in cad.es for ronda, v in e.c["azar"]}
    assert len(publica) >= 3 and all(salio(r) == v for r, v in publica.items())
    (carpeta / "apuntes.jsonl").write_text("".join(cu.linea(e.s) + "\n" for e in cad.es))
    rv.vocabulario(tmp_path / "v.json")
    orden = [sys.executable, "-m", "enjambre.cadena", "comprobar", str(carpeta), "--vocabulario", str(tmp_path / "v.json"), "--corrector", "relevistas:corregir", "--desde", str(1 << 60)]
    f = tmp_path / "rondas.json"

    def corre(que, sabidas=None):
        f.write_text(json.dumps(sabidas))
        return subprocess.run([*que, *(["--azar-de", str(f)] if sabidas is not None else [])], cwd=MEJORA, env=rv.amb(AQUI), capture_output=True, text=True, timeout=60)
    ramas = [sys.executable, "-m", "premios.ramas", str(carpeta / "mesa.json"), str(carpeta / "apuntes.jsonl"), str(tmp_path / "otra.jsonl")]
    (tmp_path / "otra.jsonl").write_text("".join(cu.linea(e.s) + "\n" for e in cad.es[:4]))
    todas, bien = sorted(publica), {str(r): v for r, v in publica.items()}
    for que in (orden, ramas):
        for sabidas, faltan in ((None, todas), ({}, todas), ({str(todas[0]): bien[str(todas[0])]}, todas[1:])):
            p = corre(que, sabidas)
            assert p.returncode == 7 and p.stdout.count("\n") == 1 and json.loads(p.stdout) == {"faltan_rondas": faltan}, p.stderr
    p = corre(orden, bien)
    assert p.returncode == 0 and json.loads(p.stdout)["azares"] == len(todas), p.stderr
    p = corre(ramas, bien)
    assert p.returncode == 0 and json.loads(p.stdout) == {"mejor": "una", "valen": [True, True]}, p.stderr
    # Uno que no es el que salió.
    p = corre(orden, bien | {str(todas[0]): "0" * 64})
    assert p.returncode == 1 and p.stderr.startswith("NO CUADRA: ") and "no es el que salió" in p.stderr
    p = corre(ramas, bien | {str(todas[-1]): "0" * 64})
    assert p.returncode == 0 and json.loads(p.stdout) == {"mejor": "otra", "valen": [False, True]}, p.stderr


def test_dice_cuando_la_tomo_otra_mesa_sin_la_gente(tmp_path):
    """Con una carrera de la que se fueron todos, porque se apagó o porque va antes otra que no da trabajo a nadie, se queda quien quiera: le basta una cuenta que trabajara algo en ella. Desde ahí la alarga y la llena a solas, con las reglas de siempre."""
    carpeta, mesa = rv.crear(tmp_path, segundos=1.0, relevo={"espera_larga": 5.0, "desde": 0, "nuevas": 99, "joven": 10})
    conf = json.loads((carpeta / "mesa.json").read_text())
    rv.vocabulario(tmp_path / "v.json")
    gente, malo, suyas = [cu.Cuenta.nueva() for _ in range(6)], cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(4)]

    def carrera(antes, *votan):
        """La abre `mesa`, con todos; después de esos pasos la toma la última cuenta de las que votan, calla o no, y la sigue ella con las suyas."""
        cad, paso, relevo = cadena_a_mano(conf, mesa)
        for _ in range(antes):
            paso([*gente, malo], repasan=True, claves=[*gente, malo])
        relevo(votan, votan[-1], ms=6000)
        cuando = cad.ms
        for _ in range(25):
            paso([votan[-1], *suyas], quien=votan[-1], repasan=True, claves=[*gente, malo, *suyas])
        (carpeta / "apuntes.jsonl").write_text("".join(fo.linea(e.s) + "\n" for e in cad.es))
        r = rg.comprobar(carpeta, desde=1 << 61, vocabulario=tmp_path / "v.json", corrector="relevistas:corregir")
        return cad, {k: r[k] - cuando if r[k] else None for k in ("pocos", "pronto")}
    cad, sola = carrera(14, malo)
    de = [x["cuenta"] for e in cad.es if e.tipo == "paso" for x in e.c["aportes"]]
    assert sola == {"pocos": 0, "pronto": None} and sum(c in {k.dir for k in (malo, *suyas)} for c in de) > len(de) / 2, "con un voto entre siete, lo que viene detrás es suyo"
    assert carrera(14, *gente)[1] == {"pocos": None, "pronto": None}, "si lo vota la gente es la misma carrera"
    # En los primeros pasos la mitad del trabajo la junta cualquiera: se dice aparte.
    assert carrera(4, *gente)[1] == {"pocos": None, "pronto": 0} and carrera(4, malo)[1] == {"pocos": 0, "pronto": None}
