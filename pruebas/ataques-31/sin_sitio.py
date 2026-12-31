"""Frenar todas las mesas a la vez, con unas pocas direcciones y sin firmar nada.

    pruebas/ataques-31/correr.sh sin_sitio.py [DIRECCIONES] [MANERA…]        un minuto y cuarto cada manera

Cualquiera puede llamar a una mesa, y tienen que caber quienes enseñan. Con trece direcciones, cada una de una red distinta, y las mismas para todas las mesas a la vez, que están en una lista pública, hay
cinco maneras de estorbar sin tener cuenta ni haber hecho nada:
- «a medias»: se manda la primera línea de una petición y se calla, hasta tener ocupadas todas las conexiones que admite;
- «esperando»: se pregunta por un paso que no ha llegado, que deja a cualquiera esperando 25 segundos;
- «cabezas»: se pregunta sin parar por dónde va, que a la mesa le cuesta una firma cada vez;
- «firmas»: se mandan sin parar peticiones con una firma que no vale, que cuesta el triple comprobar;
- «llamar»: se llama y se cuelga, lo más deprisa que se pueda.
Dos mesas honradas con tres equipos de verdad. Se cuentan los pasos que se cierran antes y durante. Aquí todo viene de 127.x: a las mesas se les quita el trato de favor a lo de su propio ordenador, para que
los equipos lleguen como llegan en la red, desde fuera; y cada dirección del atacante es otra 127.0.x.1. Las dos mesas y los tres equipos van en un solo proceso, así que lo que frena aquí a uno frena a
todos: en la red de verdad, cada uno en su ordenador, el daño es menor. Los pasos son de medio segundo; con los de 15 minutos de una carrera de verdad, cuánto frena no está medido.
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

A_SOLAS, DURANTE, POR_IP = 20, 40, 40  # segundos; y conexiones que intenta tener cada dirección en cada mesa


def ocupar(puertos, direcciones, pide):
    """Tiene siempre abiertas las conexiones que le dejen: 40 por dirección y mesa. Si le contestan, vuelve a pedir por la misma; las que le cierran las vuelve a abrir cinco veces por segundo. Va en otro
    proceso, y con la prioridad más baja: lo que frene a las mesas tiene que ser lo que les hace gastar, y no que les quite procesador."""
    s, faltan = selectors.DefaultSelector(), [(p, f"127.0.{1 + i}.1") for p in puertos for i in range(direcciones) for _ in range(POR_IP)]
    abre = 0.0
    while True:
        if time.monotonic() > abre:
            ahora, faltan, abre = faltan, [], time.monotonic() + 0.2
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
        for k, _ in s.select(0.05):
            try:
                if k.fileobj.recv(1 << 16):  # le han contestado: vuelve a pedir por la misma
                    k.fileobj.sendall(pide)
                    continue
            except OSError:
                pass
            s.unregister(k.fileobj)
            k.fileobj.close()
            faltan.append(k.data)


def llamar(puertos, direcciones, _):
    while True:
        for i in range(direcciones):
            for p in puertos:
                x = socket.socket()
                try:
                    x.bind((f"127.0.{1 + i}.1", 0))
                    x.settimeout(0.2)
                    x.connect(("127.0.0.1", p))
                except OSError:
                    pass
                x.close()


def falsa(ident: str) -> bytes:
    k = cu.Cuenta.nueva()
    return (f"POST /latido?c={ident} HTTP/1.1\r\nHost: m\r\nContent-Length: 2\r\nX-Equipo: {k.dir}\r\nX-Hora: {time.time():.3f}\r\nX-Firma: {k.firmar('otra cosa')}\r\n\r\n" "{}").encode()


MANERAS = {"a medias": (ocupar, lambda _: b"GET /config HTTP/1.1\r\nX: "), "esperando": (ocupar, lambda c: f"GET /paso?desde=999999999&espera=25&c={c} HTTP/1.1\r\nHost: m\r\n\r\n".encode()),
           "cabezas": (ocupar, lambda c: f"GET /cabeza?reto=abcd&c={c} HTTP/1.1\r\nHost: m\r\n\r\n".encode()), "firmas": (ocupar, falsa), "llamar": (llamar, lambda _: b"")}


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

    def ritmo(cuanto):
        x, t = pasos(), time.monotonic()
        time.sleep(cuanto)
        return 30 * (pasos() - x) / (time.monotonic() - t)
    solos = ritmo(A_SOLAS)
    for como in sys.argv[2:] or MANERAS:  # a solas justo antes y justo después: así da igual lo que haga entretanto el resto del ordenador
        h = subprocess.Popen([sys.executable, __file__, "--ocupar", str(a.puerto), str(b.puerto), str(n), a.mesa.conf["id"], como])
        time.sleep(8)  # que se llene
        gasta, t = time.process_time(), time.monotonic()
        durante = ritmo(DURANTE)
        gasta, dentro = (time.process_time() - gasta) / (time.monotonic() - t), [len(w.web.abiertas) for w in (a, b)]
        h.kill()
        h.wait()
        time.sleep(6)
        antes, solos = solos, ritmo(A_SOLAS)
        if min(antes, solos) < 5:
            print(f"solos solo cierran {antes:.0f} y {solos:.0f} pasos: no prueba nada")
            os._exit(2)
        queda = 2 * durante / (antes + solos)
        print(f"con {n} direcciones, {como}: {durante:.0f} pasos en 30 s, y a solas {antes:.0f} antes y {solos:.0f} después: el {100 * queda:.0f} %. Conexiones abiertas en cada mesa: {dentro}; "
              f"el proceso gasta {gasta:.2f} procesadores", flush=True)
        mal += [como] * (queda < 0.6)  # antes del arreglo, tres de las cinco quedaban por debajo. En máquinas lentas, llamar y colgar baja hoy al 74 con trece direcciones y al 70 con cien
    if mal:
        print(f"CONSEGUIDO: con unas pocas direcciones, y sin firmar nada ({', '.join(mal)}), las mesas van más despacio", flush=True)
    os._exit(int(bool(mal)))


if __name__ == "__main__":
    if sys.argv[1:2] == ["--ocupar"]:
        os.nice(19)
        f, pide = MANERAS[sys.argv[6]]
        f([int(x) for x in sys.argv[2:4]], int(sys.argv[4]), pide(sys.argv[5]))
    main()
