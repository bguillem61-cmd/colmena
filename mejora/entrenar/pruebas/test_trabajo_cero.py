"""Las decisiones que se toman con la salida del trabajo 0, con números inventados: solo para pruebas."""

import argparse
import json

import pytest

from entrenar import ciclo
from entrenar import formatos as fo


def montar(d, aprender=10.0, mal=(), otra="x", usd=0.03):
    s = d / "c9" / "salida" / "c9" / "trabajo0"
    comp = {"mal": list(mal), **{k: "inventado" for k in mal}}
    fo.guardar_json(s / "comprobacion.json", comp)
    for n, h in (("cincuenta-1", "x"), ("cincuenta-2", otra)):
        fo.guardar_json(s / n / "resultado.json", {"ajustes": {}, "sha256_anadido": h, "cadena": h, "maquina": {"tarjeta": "T"}})
        fo.guardar_jsonl(s / n / "pasos.jsonl", [{"cadena": "a"}, {"cadena": h}])
    fo.guardar_json(s / "grpo-5" / "resultado.json", {"segundos_carga": 60, "ajustes": {"ejercicios": 16, "respuestas": 8}, "maquina": {"tarjeta": "T"}})
    fo.guardar_jsonl(s / "grpo-5" / "pasos.jsonl", [{"segundos_escribir": 14.0, "segundos_aprender": aprender, "posiciones": 6400, "fichas_media": 100}] * 5)
    fo.guardar_json(s / "tasas" / "resumen-00-de-01.json", {"fichas_ahora": 200000, "segundos_ahora": 100})
    fo.guardar_json(d / "c9" / "estado.json", {"version_entrada": "x", "trabajos": [{"trabajo": "0", "sabor": "a10g-large", "minuto_usd": usd, "coste": 1.0, "coste_max": 2.0}]})
    return argparse.Namespace(ciclo=d / "c9")


def test_todo_bien(tmp_path, capsys):
    assert ciclo.decidir(montar(tmp_path)) == 0
    s = capsys.readouterr().out
    # GRPO: 5 minutos de arranque y 100 x (14 + 10 x 12800/6400) s. Intentos, en dos máquinas: 2.160.000 fichas a (0,0005 + 0,00078) s.
    assert "grpo 62, intentos 28, control 13" in s and "se puede seguir" in s
    assert "1.00 USD hasta ahora y 10.37 al acabar" in s  # 1 + 0,03 x (2 x 28,06 + 2 x 61,67 + 12,8 + 120)
    c = json.loads((tmp_path / "c9" / "ciclo.json").read_text())
    assert c == {"minutos_grpo": 86, "minutos_intentos": 42, "minutos_control": 22, "sabor": "a10g-large"}  # lo siguiente, en la máquina que se probó


def test_si_no_cabe_dice_cuantos_pasos_si(tmp_path, capsys):
    assert ciclo.decidir(montar(tmp_path, usd=0.06)) == 1
    s = capsys.readouterr().out
    n = int(s.split('"pasos_grpo": ')[1].split()[0])
    assert n == 74 and "hasta 25" in s  # sobran 1,74 dólares y cada paso, dos veces, cuesta 0,068
    a = montar(tmp_path, usd=0.06)
    fo.guardar_json(tmp_path / "c9" / "ciclo.json", {"pasos_grpo": n})
    assert ciclo.decidir(a) == 0


@pytest.mark.parametrize("cambio,texto", [({"aprender": 40.0}, "a10g-large"), ({"otra": "y"}, "mismos bits"), ({"mal": ["controlador"]}, "CUDA 13"),
                                          ({"mal": ["kl_bf16"]}, "kl_bf16")])
def test_motivos_para_parar(tmp_path, capsys, cambio, texto):
    assert ciclo.decidir(montar(tmp_path, **cambio)) == 1 and texto in capsys.readouterr().out


def test_reparto_por_familias():
    """Solo entran las familias que sirven, a partes iguales, y siempre los mismos ejercicios."""
    import diminuto as di

    banco = {e["id"]: e | {"familia": f"solo-pruebas/{i % 3}"} for i in range(90) for e in [di.ejercicio(i)]}
    tasas = [{"familia": f"solo-pruebas/{k}", "nivel": "", "sirve": k != 1} for k in range(3)] + [{"familia": "TODAS", "nivel": "", "sirve": True}]
    r = ciclo.repartir(banco, tasas, 20)
    por = [sum(e["familia"] == f"solo-pruebas/{k}" for e in r) for k in range(3)]
    assert por == [10, 0, 10] and r == ciclo.repartir(dict(reversed(banco.items())), tasas, 20)
    assert len(ciclo.repartir(banco, tasas, 1000)) == 60


def test_nivel_de_cada_ejercicio():
    """Los niveles de un mismo tipo se miden y se eligen por separado."""
    import diminuto as di

    con = lambda i, n: di.ejercicio(i) | {"familia": "solo-pruebas/x", "procedencia": {"semilla": f"P/solo-pruebas.x/1/{n}/{i}/0"}}
    banco = {e["id"]: e for e in [*(con(i, 1 + i % 2) for i in range(12)), di.ejercicio(12)]}
    assert [ciclo._nivel(e) for e in banco.values()][-3:] == ["1", "2", ""]
    assert len(ciclo.muestra_por_familia(banco, 4)) == 9
    r = ciclo.repartir(banco, [{"familia": "solo-pruebas/x", "nivel": "2", "sirve": True}], 100)
    assert len(r) == 6 and all(ciclo._nivel(e) == "2" for e in r)


def test_no_se_congela_con_una_ronda_pasada(tmp_path):
    with pytest.raises(SystemExit, match="ya ha salido"):
        ciclo.publicar_y_esperar(tmp_path, "turno", [], 1000, 15)


def test_cada_azar_se_sortea_una_vez(tmp_path, monkeypatch, capsys):
    """Los resúmenes salen antes que el azar; si un fichero cambia mientras tanto, o se intenta otra vez, no vale."""
    from comun import azar_publico as ap

    f, pedidas = tmp_path / "x.jsonl", []
    f.write_text("1\n")
    for i in range(2):  # dos carpetas con ficheros que se llaman igual
        fo.guardar_jsonl(tmp_path / f"parte-{i}" / "lote.jsonl", [i + 5])

    def pedir(ronda, esperar):
        assert esperar and "x.jsonl" in capsys.readouterr().out
        pedidas.append(ronda)
        return b"\x07" * 32, b""
    monkeypatch.setattr(ap, "pedir_ronda", pedir)
    a = argparse.Namespace(ciclo=tmp_path, para="azar_sorteo", ficheros=[f, tmp_path / "parte-0", tmp_path / "parte-1"], ronda=None, dentro_de=15, ensayo=False)
    ciclo.azar(a)
    assert 14 * 60 < ap.instante(pedidas[0]) - ciclo.time.time() < 16 * 60
    assert json.loads((tmp_path / "ciclo.json").read_text()) == {"azar_sorteo": "07" * 32}
    r, = fo.leer_jsonl(tmp_path / "sorteos.jsonl")
    assert r["sha256"]["x.jsonl"] == fo.sha_fichero(f) and len(set(r["sha256"].values())) == 3 and set(r["sha256"]) == {"x.jsonl", "parte-0", "parte-1"}
    with pytest.raises(SystemExit, match="ya se sorteó"):
        ciclo.azar(a)

    def cambiar(ronda, esperar):
        f.write_text("2\n")
        return b"\x08" * 32, b""
    monkeypatch.setattr(ap, "pedir_ronda", cambiar)
    a.para = "azar_entreno"
    with pytest.raises(SystemExit, match="han cambiado"):
        ciclo.azar(a)
    assert "azar_entreno" not in json.loads((tmp_path / "ciclo.json").read_text())
