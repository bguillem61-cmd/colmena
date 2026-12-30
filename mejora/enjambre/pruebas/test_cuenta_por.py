"""Un equipo o una mesa cuya clave guarda el programa que los lanza: pide las firmas por un socket, cuenta cómo va por otro, y para cuando se lo dicen."""

import json
import random
import socket
import subprocess
import sys
import threading
import time

import pytest

import relevistas as rv
from conftest import AQUI, MEJORA
from enjambre import cuentas as cu
from enjambre import estado as es_
from enjambre import relevo as rl
from relevistas import hasta
from test_relevo import sitio  # noqa: F401


def firmante(s, cuenta, otra=None, desorden=False, niega=""):
    """Lo que hace el programa que guarda la clave. Con `desorden`, contesta de dos en dos y al revés."""
    def atiende():
        s.sendall((json.dumps({"cuenta": cuenta.dir}) + "\n").encode())
        guardados = []
        with s.makefile("r") as f:
            for l in f:
                m = json.loads(l)
                assert m["texto"].startswith("rv1/enjambre/") and len(l) < 4096
                r = {"id": m["id"], "no": "porque no"} if niega and niega in m["texto"] else {"id": m["id"], "firma": (otra or cuenta).firmar(m["texto"])}
                guardados.append(json.dumps(r) + "\n")
                if not desorden or len(guardados) == 2 or "prueba" in m["texto"]:
                    s.sendall("".join(reversed(guardados)).encode())
                    guardados = []
    threading.Thread(target=atiende, daemon=True).start()


def test_las_firmas_se_piden_a_otro():
    a, b = socket.socketpair()
    k = cu.Cuenta.nueva()
    firmante(b, k, desorden=True, niega="secreta")
    c, hechas = cu.CuentaPor(str(a.detach())), {}

    def pide(i):
        time.sleep(random.random() / 50)
        hechas[i] = c.firmar(f"rv1/enjambre/x\n{i}")
    hs = [threading.Thread(target=pide, args=(i,)) for i in range(20)]
    for h in hs:
        h.start()
    for h in hs:
        h.join(20)
    assert c.dir == k.dir and hechas == {i: k.firmar(f"rv1/enjambre/x\n{i}") for i in range(20)}, "cada respuesta, para quien la pidió"
    threading.Thread(target=lambda: c.firmar("rv1/enjambre/y"), daemon=True).start()
    with pytest.raises(cu.Falsa, match="porque no"):
        c.firmar("rv1/enjambre/secreta")
    a, b = socket.socketpair()
    firmante(b, k, otra=cu.Cuenta.nueva())
    with pytest.raises(SystemExit, match="otra cuenta"):
        cu.CuentaPor(str(a.detach()))


def test_por_tcp_y_con_secreto(monkeypatch):
    monkeypatch.setenv("RED_FIRMA", "s3creto")
    w, k, dicho = socket.create_server(("127.0.0.1", 0)), cu.Cuenta.nueva(), []

    def abre():
        s, _ = w.accept()
        dicho.append(s.makefile("r").readline())
        firmante(s, k)
    threading.Thread(target=abre, daemon=True).start()
    c = cu.CuentaPor(f"tcp:127.0.0.1:{w.getsockname()[1]}")
    s = c.sellar("enjambre/voto", {"v": 1})
    assert c.dir == k.dir and cu.abrir(s, "enjambre/voto")[1] == k.dir and json.loads(dicho[0]) == {"secreto": "s3creto"}


def test_contar_no_frena_ni_repite():
    a, b = socket.socketpair()
    e = es_.Estado(str(a.detach()))
    for _ in range(3):
        e.fase("escribiendo", "paso 1")
    e.entregando(True)  # la tarjeta está con otra cosa: no se dice
    e.fase("esperando")
    e.entregando(True)
    e.entregando(False)
    e.decir("fuera", motivo="ñ")
    e.cerrar()
    with b.makefile("r") as f:
        ls = [json.loads(f.readline()) for _ in range(5)]
    assert [x.get("fase", x["t"]) for x in ls] == ["escribiendo", "esperando", "entregando", "esperando", "fuera"]
    b.close()
    for i in range(3000):  # nadie escucha: ni se para ni se rompe
        e.decir("cuenta", paso=i)


def test_si_se_cierra_quien_firma_se_acaba(tmp_path):
    a, b = socket.socketpair()
    guion = "import sys,time; from enjambre import cuentas as cu; c=cu.CuentaPor(sys.argv[1]); print('abierta', flush=True); time.sleep(30)"
    p = subprocess.Popen([sys.executable, "-c", guion, str(a.fileno())], cwd=MEJORA, env=rv.amb(MEJORA), pass_fds=[a.fileno()], stdout=subprocess.PIPE, text=True)
    a.close()
    firmante(b, cu.Cuenta.nueva())
    assert p.stdout.readline() == "abierta\n"
    b.shutdown(socket.SHUT_RDWR)
    assert p.wait(10) == cu.SIN_FIRMA == 3


def test_una_mesa_que_sigue_con_la_clave_en_otro_programa(sitio, tmp_path):  # noqa: F811
    """Proceso de verdad: sigue, cuenta cómo va, y sale con 0 cuando se le pide."""
    m = sitio.crear(pasos_max=200)
    sitio.equipos(m, 2)
    hasta(lambda: m.mesa.paso >= 2, "unos pasos")
    (a, b), (c, d), k = socket.socketpair(), socket.socketpair(), cu.Cuenta.nueva()
    p = subprocess.Popen([sys.executable, "-u", "-m", "enjambre.mesa", "seguir", "--de", m.url, "--carpeta", str(tmp_path / "e"), "--puerto", "0", "--url", "http://127.0.0.1:1", "--firma-por", str(a.fileno()),
                          "--estado-por", str(c.fileno())], cwd=MEJORA, env=rv.amb(MEJORA, AQUI), pass_fds=[a.fileno(), c.fileno()], stdout=open(tmp_path / "s.txt", "w"), stderr=subprocess.STDOUT)
    a.close(), c.close()
    firmante(b, k)
    dicho = []
    threading.Thread(target=lambda: [dicho.append(json.loads(l)) for l in d.makefile("r")], daemon=True).start()
    try:
        hasta(lambda: sum(x["t"] == "cuenta" and x["paso"] >= 3 for x in dicho) >= 2, "que cuente cómo va", 40)
        assert k.dir in (tmp_path / "s.txt").read_text() and {x["fase"] for x in dicho if x["t"] == "fase"} == {"bajando", "esperando"}
        assert not (tmp_path / "e.clave").exists() and not list((tmp_path / "e").rglob("*.clave"))
        p.terminate()
        assert p.wait(20) == 0, (tmp_path / "s.txt").read_text()[-2000:]
    finally:
        p.kill()


def test_un_equipo_de_verdad_para_cuando_se_lo_piden(tmp_path):
    """Proceso de verdad, con el modelo minúsculo: SIGTERM, entrega lo hecho y sale con 0. Descansa entre lotes, y no hace caso de los `extras` de la mesa."""
    pytest.importorskip("torch")
    from enjambre import cadena as ca
    from enjambre import ensayo_relevo as en
    from enjambre import mesa as ms
    x = en.Ensayo(tmp_path)
    en.modelo(tmp_path)
    x.puertos, eva = {"nuestra": next(en.puertos_libres())}, cu.Cuenta.de_fichero(tmp_path / "eva.clave").dir
    ms.crear(tmp_path / "nuestra", json.loads((tmp_path / "base" / "config.json").read_text()), tmp_path / "man.json", [tmp_path / "banco.jsonl"], tmp_path / "lista.jsonl", "ab" * 32, "ensayo",
             extras={eva: "--mentir --salir-a 0.02"},  # la mesa no puede hacer que alguien parezca un tramposo, ni apagarlo
             relevo=ca.AJUSTES | en.RELEVO | {"primera": cu.Cuenta.de_fichero(tmp_path / "nuestra.clave").dir}, **en.AJUSTES | {"equipos_al_empezar": 1, "minutos": 10.0})
    try:
        x.mesa("nuestra", "nuestra")
        x.hasta("que abra", lambda: x.mira("nuestra", "/cabeza"), 60)
        x.equipo("eva", "nuestra", 10, aparte=True, mas=("--descanso", 1))
        x.hasta("que tenga algo en la cadena", lambda: any(y["t"] == "cuenta" and y["aportes"] >= 2 for y in x.contado["eva"]), 90)
        x.ps["eva"].terminate()
        assert x.ps["eva"].wait(60) == 0, (tmp_path / "eva.txt").read_text()[-2000:]
        sale = en.fin_de(tmp_path / "eva.txt")
        assert not any(t in (tmp_path / "eva.txt").read_text() for t in ("MIENTE", "SE VA LA LUZ")) and any("descanso" in y.get("detalle", "") for y in x.contado["eva"])
        assert not sale["fuera"] and not [y for y in x.contado["eva"] if y["t"] in ("fuera", "error")]
    finally:
        for p in x.ps.values():
            p.kill()


def test_donde_nace_la_clave(tmp_path, monkeypatch):
    monkeypatch.setattr(rl, "CLAVES", tmp_path / "casa")
    c = tmp_path / "r" / "e"
    c.mkdir(parents=True)
    f = rl.clave_de(c, None)
    assert f.parent == tmp_path / "casa" and f == rl.clave_de(c, None) != rl.clave_de(tmp_path / "r" / "otra", None)
    (tmp_path / "r" / "e.clave").write_text("1" * 64)  # la que se creaba antes: se sigue usando si no queda a la vista
    assert rl.clave_de(c, None) == tmp_path / "r" / "e.clave" and rl.clave_de(c, tmp_path / "r") == f
    for mala in (c / "k", tmp_path / "r" / "k"):
        with pytest.raises(SystemExit, match="se publica"):
            rl.clave_de(c, tmp_path / "r", str(mala))
