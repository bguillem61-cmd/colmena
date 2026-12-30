#!/usr/bin/env python3
"""Más manos para la web sin tocar la red: un ordenador de reserva, que ya estaba en la lista, se enciende y contesta en lugar del servidor.
Que conteste alguien que no está en ninguna lista se prueba en contestar_abierto.py.

Todo en un ordenador, con la IA de mentira: contesta.py [--red PROGRAMA] [--dir D]. Un minuto, más o menos.
"""
import argparse, json, pathlib, signal, sys, tempfile, time

sys.dont_write_bytecode = True
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import gastar  # noqa: E402
import recorrido as rc  # noqa: E402


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--red", default="")
    ap.add_argument("--dir", default="")
    ap.add_argument("--puertos", type=int, default=9701)
    a = ap.parse_args()
    rc.BASE = a.puertos
    rc.RPC = f"http://127.0.0.1:{rc.BASE + 444}"
    d = pathlib.Path(a.dir or tempfile.mkdtemp(prefix="contesta-")).resolve() / "x"
    d.mkdir(parents=True)
    a.red = a.red and str(pathlib.Path(a.red).resolve())
    red = a.red or str(d.parent / "red")
    if not a.red:
        rc.corre(["go", "build", "-C", rc.RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    casa = d / "reserva"
    suya = json.loads(rc.corre([red, "contesta", "--clave", "--datos", casa]).stdout)
    rc.paso("la clave se crea una vez y se puede volver a mirar", json.loads(rc.corre([red, "contesta", "--clave", "--datos", casa]).stdout) == suya, suya, suya)

    # La misma red de gastar.py, con la reserva en la lista y con el servidor «a» sin contestar a nadie.
    corre = gastar.corre
    gastar.corre = lambda o, *x, **k: corre([*o, *(["--reserva-contestan", json.dumps([{**suya, "pais": "EU"}])] if any(str(y).endswith("componer.py") for y in o) else [])], *x, **k)
    rc.servidor = lambda red, d, s, v, falso: rc.lanza(
        "servidor-" + s, [red, "servidor", "--red", d / "red.json", "--datos", d / s, "--escucha", v["url"].split("//")[1], "--ficheros", d / "ficheros"], d)
    red, serv, R, _ = gastar.montar(a, d, "cerrada")
    rc.paso("la lista lleva al servidor y a la reserva", [c["nodo"] for c in R["contestadores"]] == [serv["a"]["publicas"]["nodo"].lower(), suya["nodo"]], 2, R["contestadores"])

    enlinea = lambda: {x["nodo"]: x["en_linea"] for x in json.loads(rc.get(serv["b"]["url"] + "/v1/estado"))["contestadores"]}
    p = gastar.Puente(red, d, "puente", d / "empresa", rc.BASE + 500)

    def pregunta():
        try:
            return p.pregunta("1 2 3 4 5 6 7 8 9 10", 60)
        except Exception as e:  # noqa: BLE001: da igual por qué no contesta
            return {"trozos": 0, "error": str(e)[:200]}
    x = pregunta()
    rc.paso("sin nadie que conteste, se dice y no se queda colgado", x["trozos"] == 0, 0, x)
    arg = [red, "contesta", "--red", d / "red.json", "--datos", casa]
    r = rc.lanza("reserva", arg, d)
    rc.espera("la reserva sale en línea", lambda: enlinea().get(suya["nodo"]) is True, 60)
    x = pregunta()
    rc.paso("la reserva se enciende y contesta", x["trozos"] > 0 and not enlinea()[serv["a"]["publicas"]["nodo"].lower()], "una respuesta", x)
    r.adrede = True
    rc.para(r, signal.SIGKILL)
    rc.espera("se nota que se ha apagado", lambda: enlinea().get(suya["nodo"]) is False, 120)
    x = pregunta()
    rc.paso("apagada, nadie espera para nada", x["trozos"] == 0, 0, x)
    rc.lanza("reserva", arg, d)
    rc.espera("vuelve", lambda: enlinea().get(suya["nodo"]) is True, 60)
    x = pregunta()
    rc.paso("vuelve a encenderse y contesta otra vez", x["trozos"] > 0, "una respuesta", x)
    # Quien no está en la lista puede contestar, pero tiene que decir quién responde.
    x = rc.corre([red, "contesta", "--red", d / "red.json", "--datos", d / "otro"], 30, mal=True)
    rc.paso("un ordenador que no está en la lista tiene que decir quién responde de él", x.returncode == 2 and "--responsable" in x.stderr, "se niega y dice qué falta", (x.stdout + x.stderr)[-300:])
    mal = [y for y in rc.resultados if not y["bien"]]
    print(f"\n{len(rc.resultados) - len(mal)} de {len(rc.resultados)} bien")
    sys.exit(1 if mal else 0)


if __name__ == "__main__":
    t = time.time()
    try:
        main()
    finally:
        for p in reversed(rc.vivos):
            rc.para(p, signal.SIGKILL)
        print(f"{time.time() - t:.0f} s")
