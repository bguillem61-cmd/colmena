"""El alquiler, sin red: peticiones exactas, tope de gasto y nada lanzado sin --si."""

import json

import pytest

from entrenar import alquilar as al

FICHERO = "f0" * 32
QWEN = {"modelo": {"origen": "https://huggingface.co/Qwen/Qwen3.5-4B", "sha256": FICHERO, "fuentes": [
    "https://ejemplo.org/otro", "https://huggingface.co/grupo/Modelo-GGUF/resolve/main/Modelo-Q4.gguf"]}}
GEMMA = {"modelo": {"origen": "https://huggingface.co/google/gemma-4-E2B-it", "sha256": FICHERO, "fuentes": [
    f"https://huggingface.co/x/y/resolve/{'7' * 40}/z.gguf"]}}
TARIFAS = [{"name": "l40sx1", "unitCostUSD": 0.03, "availability": "low"}, {"name": "a10g-large", "unitCostUSD": 0.025, "availability": "available"},
           {"name": "caro", "unitCostUSD": 1.0, "availability": "low"}, {"name": "cpu-basic", "unitCostUSD": 0.000167, "availability": "available"}]


class Nube(list):
    """Lo que contestaría Hugging Face. La lista guarda cada petición que habría salido."""

    def __init__(self):
        self.ajenos, self.sha = [], FICHERO

    def responde(self, metodo, ruta, cuerpo):
        self.append((metodo, ruta, cuerpo))
        if ruta == "/api/jobs/org":
            return self.ajenos if metodo == "GET" else {"id": f"j{len(self)}", "createdAt": "x"}
        if ruta == "/api/models/grupo/Modelo-GGUF/revision/main?blobs=true":
            return {"sha": "e" * 40, "siblings": [{"rfilename": "README.md"}, {"rfilename": "Modelo-Q4.gguf", "lfs": {"sha256": self.sha}}]}
        if "/commit/" in ruta:
            return {"commitOid": "f" * 40}
        return {"status": {"stage": "COMPLETED", "message": None}, "durations": {"totalSecs": 601}}

    def lanzados(self):
        return [c for m, r, c in self if (m, r) == ("POST", "/api/jobs/org")]


@pytest.fixture
def ciclo(tmp_path, monkeypatch):
    d, nube = tmp_path / "c1", Nube()
    d.mkdir()
    (d / "ciclo.json").write_text(json.dumps({"azar_entreno": "ab" * 32, "turno": 9, "orden_examen": "echo 1"}))
    (d / "manifiesto.json").write_text(json.dumps(QWEN))
    viejo, goteo = al.Web.pedir, al.Web.goteo

    def pedir(self, metodo, ruta, cuerpo=None, *a, publico=False, **k):
        if ruta == "/api/jobs/hardware":
            return TARIFAS
        return viejo(self, metodo, ruta, cuerpo, *a, publico=publico, **k) if self.simular else nube.responde(metodo, ruta, cuerpo)

    monkeypatch.setattr(al.Web, "goteo", lambda self, ruta: goteo(self, ruta) if self.simular else [b'data: {"data": "ultima linea"}\n', b": sigo\n"])
    monkeypatch.setattr(al.Web, "pedir", pedir)
    return d, nube


def orden(d, *x):
    return al.main([*x, "--ciclo", str(d), "--org", "org"])


def lista(d):
    """Lo que hay que hacer antes de lanzar nada."""
    orden(d, "preparar", "--si")
    orden(d, "subir", "--si")


def test_simular_no_envia_nada(ciclo, capsys, monkeypatch):
    monkeypatch.setenv("HF_TOKEN", "hf_" + "x" * 30)
    d, nube = ciclo
    for x in (["preparar"], ["subir"], *(["lanzar", t] for t in ("previo", "0", "0b", "1", "2", "control", "3")), ["seguir"], ["bajar", "c1"], ["parar"]):
        orden(d, *x, "--simular")
    s = capsys.readouterr().out
    assert not nube and "hf_x" not in s and s.count("POST https://huggingface.co/api/jobs/org\n") == 10
    assert "POST https://huggingface.co/api/datasets/org/c1-entrada/commit/main" in s and '"timeoutSeconds": 3000' in s
    assert not (d / "estado.json").exists()


def test_hace_falta_si_y_entrada(ciclo, capsys):
    d, nube = ciclo
    with pytest.raises(SystemExit, match="subir la entrada"):
        orden(d, "lanzar", "2", "--si")
    with pytest.raises(SystemExit, match="--si"):
        orden(d, "subir")
    orden(d, "subir", "--si")
    with pytest.raises(SystemExit, match="versión del modelo"):  # sin «preparar» no se sabe qué versión se montaría
        orden(d, "lanzar", "2", "--si")
    orden(d, "preparar", "--si")
    assert orden(d, "lanzar", "2") == 2 and not nube.lanzados() and "Coste máximo: 5.40 USD" in capsys.readouterr().out
    assert orden(d, "lanzar", "2", "--si") == 0
    a, b = nube.lanzados()
    assert a["command"][:2] == ["bash", "-c"] and a["attempts"] == 1 and a["flavor"] == "l40sx1"
    assert all("@sha256:" in c["dockerImage"] and "secrets" not in c for c in (a, b))
    v = {x["mountPath"]: x for x in a["volumes"]}
    assert v["/gguf"] == {"type": "model", "source": "grupo/Modelo-GGUF", "revision": "e" * 40, "mountPath": "/gguf"}
    assert v["/e"]["revision"] == "f" * 40 and v["/c"]["type"] == "bucket" and set(v) == {"/gguf", "/e", "/c"}
    uno, dos = a["command"][2], b["command"][2]
    assert uno.replace("finalista-1", "finalista-2") == dos  # las dos ejecuciones solo cambian de carpeta
    assert "desempaquetar --modelo /tmp/modelo.gguf --manifiesto /e/c1/manifiesto.json" in uno


def test_pesos_originales_si_la_familia_los_tiene(ciclo):
    """Con Gemma se montan los pesos de Google en su versión fijada, y se comprueban con el sha256 de modelos.py."""
    t = al.trabajos("c1", {}, GEMMA)["2"][0]
    assert [v["mountPath"] for v in t["montar"]] == ["/base"] and t["montar"][0]["revision"].startswith("6befbaca")
    assert "comprobar pesos --base /tmp/base --manifiesto /e/c1/manifiesto.json" in t["orden"] and "/gguf" not in t["orden"]
    assert al.servido(GEMMA) == {"source": "x/y", "revision": "7" * 40, "archivo": "z.gguf"}


def test_el_modelo_ya_no_es_el_del_manifiesto(ciclo):
    d, nube = ciclo
    nube.sha = "00" * 32
    with pytest.raises(SystemExit, match="ya no es el fichero"):
        orden(d, "preparar", "--si")
    assert not (d / "estado.json").exists() and len(nube) == 1


def test_tope(ciclo, capsys):
    d, nube = ciclo
    lista(d)
    with pytest.raises(SystemExit, match="tope"):
        orden(d, "lanzar", "2", "--sabor", "caro", "--si")
    for _ in range(3):
        orden(d, "lanzar", "2", "--si")  # 3 x 5,40 = 16,20
    with pytest.raises(SystemExit, match="--subir-tope"):
        orden(d, "lanzar", "2", "--si")
    assert orden(d, "seguir") == 0 and "ultima linea" in capsys.readouterr().out  # al terminar cuentan los minutos de verdad: 11 cada uno
    e = json.loads((d / "estado.json").read_text())
    assert [t["coste"] for t in e["trabajos"]] == [0.33] * 6
    assert orden(d, "lanzar", "2", "--si") == 0


def test_subir_el_tope(ciclo):
    """18 dólares, salvo que se diga en la misma orden; nunca más de 25; y en ciclo.json solo se puede bajar."""
    d, nube = ciclo
    lista(d)
    for _ in range(3):
        orden(d, "lanzar", "2", "--si")
    for malo in ("26", "18", "5"):
        with pytest.raises(SystemExit, match="entre 18 y 25"):
            orden(d, "lanzar", "2", "--si", "--subir-tope", malo)
    assert orden(d, "lanzar", "2", "--si", "--subir-tope", "22") == 0  # 21,60
    assert [t["tope"] for t in json.loads((d / "estado.json").read_text())["trabajos"]][-3:] == [18, 22, 22]
    with pytest.raises(SystemExit, match="tope"):
        orden(d, "lanzar", "2", "--si", "--subir-tope", "25")
    (d / "ciclo.json").write_text(json.dumps({"tope_usd": 500, "azar_entreno": "ab" * 32}))
    assert al.Ciclo(d, "org").tope == 18
    (d / "ciclo.json").write_text(json.dumps({"tope_usd": 3}))
    assert al.Ciclo(d, "org").tope == 3


def test_cuenta_lo_que_no_esta_apuntado_aqui(ciclo, capsys):
    """Si se pierde la carpeta o alguien lanza trabajos por otro lado, ese dinero también cuenta."""
    d, nube = ciclo
    lista(d)
    nube.ajenos = [{"id": "a", "flavor": "l40sx1", "status": {"stage": "COMPLETED"}, "durations": {"totalSecs": 5999}},  # 100 minutos: 3 dólares
                   {"id": "b", "flavor": "a10g-large", "status": {"stage": "RUNNING"}, "timeout": 24000}]  # puede llegar a 400 minutos: 10 dólares
    with pytest.raises(SystemExit, match="tope"):
        orden(d, "lanzar", "2", "--si")
    assert "Ya comprometidos: 13.00" in capsys.readouterr().out and not nube.lanzados()
    nube.ajenos.pop()
    assert orden(d, "lanzar", "2", "--si") == 0
    nube.ajenos += [{"id": t["id"], "flavor": "l40sx1", "status": {"stage": "RUNNING"}, "timeout": 5400}
                    for t in json.loads((d / "estado.json").read_text())["trabajos"]]  # los de esta carpeta no se cuentan dos veces
    assert orden(d, "lanzar", "0b", "--si") == 0 and "Ya comprometidos: 8.40" in capsys.readouterr().out


def test_lista_por_paginas(monkeypatch):
    web = al.Web(False)
    hojas = {"/api/x": ([1, 2], "/api/x?cursor=b"), "/api/x?cursor=b": ([3], "")}

    def pedir(metodo, ruta):
        r, web.siguiente = hojas[ruta]
        return r
    monkeypatch.setattr(web, "pedir", pedir)
    assert web.todas("/api/x") == [1, 2, 3]
    hojas["/api/x?cursor=b"] = ([3], "https://otro.sitio/")
    with pytest.raises(SystemExit, match="no me fío"):
        web.todas("/api/x")


def test_no_sube_claves(ciclo):
    d, nube = ciclo
    (d / "x.json").write_text('"hf_' + "a" * 34 + '"')
    with pytest.raises(SystemExit, match="clave"):
        orden(d, "subir", "--si")
    assert not nube


def test_sube_lo_que_hace_falta(ciclo):
    """El código de entrenar y del examen, y los ficheros del ciclo. Ni los apuntes de gasto ni la lista de tareas."""
    d, _ = ciclo
    (d / "estado.json").write_text(json.dumps({"version_entrada": None, "trabajos": []}))
    fs = al.entrada(al.Ciclo(d, "org"))
    assert {"mejora/entrenar/grpo.py", "mejora/entrenar/lineal.py", "mejora/entrenar/requisitos.txt", "mejora/comun/correctores.py", "c1/manifiesto.json",
            "mejora/veredicto/maquina.sh", "mejora/banco/familias.py", "README.md"} <= set(fs)
    assert not [f for f in fs if "estado" in f or "pruebas/" in f or "__pycache__" in f]


def test_faltan_datos(ciclo):
    d, _ = ciclo
    lista(d)
    (d / "ciclo.json").write_text("{}")
    with pytest.raises(SystemExit, match="faltan datos"):
        orden(d, "lanzar", "2", "--si")


def test_parte_los_ficheros_grandes(ciclo, monkeypatch, tmp_path):
    d, _ = ciclo
    monkeypatch.setattr(al, "MAX_FICHERO", 60000)
    lineas = [json.dumps({"n": i}) + "\n" for i in range(9000)]
    (d / "datos.jsonl").write_text("".join(lineas))
    monkeypatch.setattr(al, "CODIGO", ())
    fs = {k: b for k, b in al.entrada(al.Ciclo(d, "org")).items() if "datos.jsonl" in k}
    assert len(fs) > 1 and all(len(b) <= 60000 for b in fs.values())
    for k, b in fs.items():
        (tmp_path / "e" / k).parent.mkdir(parents=True, exist_ok=True)
        (tmp_path / "e" / k).write_bytes(b)
    carpeta = tmp_path / "e" / "c1" / "datos.jsonl"  # la misma ruta sirve para el fichero y para sus trozos
    assert [x["n"] for x in al.fo.leer_jsonl(carpeta)] == list(range(9000)) and al.fo.sha_fichero(carpeta) == al.fo.sha_fichero(d / "datos.jsonl")
