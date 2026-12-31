"""Frenar todas las mesas a la vez, con unas pocas direcciones y casi sin mandar nada.

    pruebas/ataques-31/correr.sh sin_sitio.py [DIRECCIONES]        dos minutos

Una mesa admite 500 conexiones a la vez y 40 de cada dirección. Cuando está llena, cierra la que lleve más tiempo parada; pero si todas están a medias de pedir algo, a quien llega le dice que no, sea quien
sea, también a quien lleva toda la semana enseñando. Estar a medias es gratis: se manda la primera línea de una petición, se calla, y a los 30 segundos se vuelve a empezar. Con 13 direcciones basta, y
las mismas sirven para todas las mesas a la vez, que están en una lista pública.
Dos mesas honradas con tres equipos de verdad. Se cuentan los pasos que se cierran antes y durante. Aquí todo viene de 127.x: a las mesas se les quita el trato de favor a lo de su propio ordenador, para que
los equipos lleguen como llegan en la red, desde fuera; y cada dirección del atacante es otra 127.0.1.x.
Medido el 31-12-2026, a solas: quedándose a medias, de 42 pasos en 30 s a 8,5 antes del arreglo, y a 44 de 50 después; esperando respuesta, que el arreglo no corta, a 21 de 50. Los pasos son aquí de medio segundo; con los de 15 minutos de una carrera de verdad, cuánto frena no está medido.
"""

import os
import selectors
import socket
import subprocess
import sys
import tempfile
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "mejora"), str(RAIZ / "mejora" / "enjambre" / "pruebas")]

import relevistas as rv  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import ventana as vn  # noqa: E402

ventana_de = 30


def ocupar(puertos, direcciones, pide):
    """Tiene siempre abiertas, y a medias, las conexiones que le dejen: 40 por dirección y mesa. Las que le cierran las vuelve a abrir cinco veces por segundo. Va en otro proceso, y con la prioridad más
    baja: lo que frene a las mesas tiene que ser que no les queda sitio, y no que les quite procesador."""
    os.nice(19)
    s, faltan = selectors.DefaultSelector(), [(p, f"127.0.1.{1 + i}") for p in puertos for i in range(direcciones) for _ in range(vn.POR_IP)]
    while True:
        ahora, faltan = faltan, []
        for p, ip in ahora:
            x = socket.socket()
            try:
                x.bind((ip, 0))
                x.settimeout(2)
                x.connect(("127.0.0.1", p))
                x.sendall(pide)
                x.setblocking(False)
                s.register(x, selectors.EVENT_READ, (p, ip))
            except OSError:
                x.close()
                faltan.append((p, ip))
        time.sleep(0.2)
        for k, _ in s.select(0):
            try:
                if k.fileobj.recv(1 << 16):  # le han contestado: vuelve a pedir por la misma
                    k.fileobj.sendall(pide)
                    continue
            except OSError:
                pass
            s.unregister(k.fileobj)
            k.fileobj.close()
            faltan.append(k.data)


# Dos maneras de no hacer nada y ocupar: quedarse a medias de una petición, o hacer entera una de las que esperan. Preguntar por un paso que no ha llegado deja a cualquiera esperando 25 segundos.
MANERAS = {"a medias": b"GET /config HTTP/1.1\r\nX: ", "esperando": b"GET /paso?desde=999999999&espera=25 HTTP/1.1\r\nHost: m\r\n\r\n"}


def main():
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 13
    mal = []
    vn.de_aqui = lambda ip: False
    d = Path(tempfile.mkdtemp())
    carpeta, puesto = rv.crear(d, segundos=0.5, minutos=30.0, relevo={"calla": 5.0, "turno": 1.0, "espera_larga": 20.0})
    a = rv.Puesta(carpeta, puesto)
    b = rv.Puesta(d / "b", cu.Cuenta.nueva(), [a.url])
    es = [rv.Equipo([a.url, b.url], d / f"e{i}") for i in range(3)]
    for e in es:
        e.start()
    rv.hasta(lambda: a.mesa.paso >= 5 and len(a.mesa.cad.pesos()) == 3 and b.mesa.cad.paso >= 4, "que la carrera vaya sola", 90)
    pasos = lambda: max(a.mesa.cad.paso, b.mesa.cad.paso)
    x = pasos()
    time.sleep(ventana_de)
    solos = pasos() - x
    if solos < 5:
        print(f"solos solo cierran {solos} pasos: no prueba nada")
        os._exit(2)
    print(f"solos se cierran {solos} pasos en {ventana_de} s", flush=True)
    for como in MANERAS:
        h = subprocess.Popen([sys.executable, __file__, "--ocupar", str(a.puerto), str(b.puerto), str(n), como])
        time.sleep(8)  # que se llene
        x = pasos()
        time.sleep(2 * ventana_de)
        durante, dentro = (pasos() - x) / 2, [len(w.web.abiertas) for w in (a, b)]
        print(f"con {n} direcciones ocupando las mesas, {como}: {durante:.1f}. Conexiones abiertas en cada mesa: {dentro}; quien las ocupa no ha firmado nada", flush=True)
        h.kill()
        h.wait()
        time.sleep(10)
        mal += [como] * (durante < 0.6 * solos)
    if mal:
        print(f"CONSEGUIDO: con unas pocas direcciones, y sin firmar nada ({', '.join(mal)}), las mesas van bastante más despacio", flush=True)
    os._exit(int(bool(mal)))


if __name__ == "__main__":
    if sys.argv[1:2] == ["--ocupar"]:
        ocupar([int(x) for x in sys.argv[2:4]], int(sys.argv[4]), MANERAS[sys.argv[5]])
    main()
