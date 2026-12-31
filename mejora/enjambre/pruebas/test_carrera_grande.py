"""Las órdenes de la prueba grande, ejecutadas de verdad con programas de mentira: se abre la mesa, trabaja el equipo y se cierra sin llevarse nada por delante."""

import os
import subprocess
import time

from enjambre import carrera_grande as cg


def test_la_mesa_se_cierra_y_el_codigo_es_el_del_equipo(tmp_path):
    (tmp_path / "bin").mkdir()
    falso = tmp_path / "bin" / "python3"
    falso.write_text(f'#!/bin/bash\necho "$@" >> {tmp_path}/hecho.txt\ncase "$*" in *servir*) echo $$ >> {tmp_path}/mesas.txt; exec /bin/sleep 60;; *crear*) mkdir -p {tmp_path}/r/cuatro; echo x > {tmp_path}/r/cuatro/mesa.json;; *equipo*) sleep 1; exit 7;; esac\n')
    falso.chmod(0o755)
    (tmp_path / "bin" / "sleep").write_text('#!/bin/bash\n[ "$1" = 45 -o "$1" = 10 ] && exec /bin/sleep 0.2\nexec /bin/sleep "$@"\n')
    (tmp_path / "bin" / "sleep").chmod(0o755)
    o = cg.con_mesa(cg.crear("cuatro", "ab" * 32, 45, 1e-4, 4, r=f"{tmp_path}/r"), cg.equipo("a1", "http://127.0.0.1:8090", "cuatro", r=f"{tmp_path}/r"), f"{tmp_path}/r/cuatro")
    p = subprocess.run(["bash", "-c", o], env=os.environ | {"PATH": f"{tmp_path}/bin:{os.environ['PATH']}"}, timeout=20, capture_output=True, text=True)
    assert p.returncode == 7, p.stderr
    hecho = (tmp_path / "hecho.txt").read_text()
    assert [x.split()[2] if "mesa" in x else "equipo" for x in hecho.splitlines()].count("crear") == 1 and "--repasar-cada 5" in hecho and "--solo-en cuatro" in hecho
    time.sleep(0.3)
    for pid in (tmp_path / "mesas.txt").read_text().split():
        assert not os.path.exists(f"/proc/{pid}") or "Z" in open(f"/proc/{pid}/stat").read().split()[2]


def test_las_listas():
    r = cg.listas("ab" * 32, 45, 1e-4, 15, "http://1.2.3.4:5")
    assert set(r) == {"a1", "a2", "a3", "a4"} and [x["nombre"] for x in r["a1"]] == [x["nombre"] for x in r["a3"]] == ["trampas", "cuatro"]
    assert all("--carreras trampas,cuatro" in x["orden"] for x in r["a1"])  # sin esto, quien llega entre una y otra cree que la suya ya ha pasado
    assert "--extras" not in r["a1"][1]["orden"] and "--mentir" in r["a1"][0]["orden"] and "http://1.2.3.4:5" in r["a4"][0]["orden"]
    assert set(cg.listas("ab" * 32, 45, 1e-4, 15, "")) == {"a1"}
