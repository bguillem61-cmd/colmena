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
    fo.guardar_json(d / "c9" / "estado.json", {"version_entrada": "x", "trabajos": [{"trabajo": "0", "minuto_usd": usd, "coste": 1.0, "coste_max": 2.0}]})
    return argparse.Namespace(ciclo=d / "c9")


def test_todo_bien(tmp_path, capsys):
    assert ciclo.decidir(montar(tmp_path)) == 0
    s = capsys.readouterr().out
    # GRPO: 5 minutos de arranque y 100 x (14 + 10 x 12800/6400) s. Intentos, en dos máquinas: 2.160.000 fichas a (0,0005 + 0,00078) s.
    assert "grpo 62, intentos 28, control 13" in s and "se puede seguir" in s
    assert "1.00 USD hasta ahora y 10.37 al acabar" in s  # 1 + 0,03 x (2 x 28,06 + 2 x 61,67 + 12,8 + 120)
    c = json.loads((tmp_path / "c9" / "ciclo.json").read_text())
    assert c == {"minutos_grpo": 86, "minutos_intentos": 42, "minutos_control": 22}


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


def test_no_se_congela_con_una_ronda_pasada(tmp_path):
    with pytest.raises(SystemExit, match="ya ha salido"):
        ciclo.congelar(argparse.Namespace(ronda=1000, ensayo=False))
