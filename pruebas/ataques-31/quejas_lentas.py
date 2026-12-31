"""Dejar a los equipos sin poder cambiar de mesa, y llenarles la memoria, con quejas inventadas.

    pruebas/ataques-31/correr.sh quejas_lentas.py [con|sin] [justo]        un minuto

Una mesa cualquiera (basta con anunciarse) puede decir que la que manda «no admite» algo que ella guarda. Cada equipo se lo baja para probarlo él (`Guia._recado`), y lo hace en el mismo hilo que
mira si la que manda sigue viva y vota otra: hasta 20 segundos por queja, 256 MB cada una, y hasta 400 quejas de cuentas recién inventadas. La bajada que no llega a tiempo no se corta: sigue por
detrás, en la memoria. Se monta una carrera con la mesa del puesto, otra honrada que la sigue, tres equipos y la mesa mala. Después se apaga la del puesto y se cuenta lo que tarda el relevo.
"""

import http.server
import json
import os
import sys
import tempfile
import threading
import time
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "mejora"), str(RAIZ / "mejora" / "enjambre" / "pruebas")]

import relevistas as rv  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import mesas as me  # noqa: E402
from enjambre import relevo as rl  # noqa: E402


def mala(a, d, cuantas=300):
    """Sigue la carrera de verdad, y además tiene quejas y algo que se baja a gotas."""
    k = cu.Cuenta.nueva()
    rl.bajar_carrera([a.url], d)
    m = rl.MesaRelevo(d, k, "", [a.url])
    hechas, bajadas = [], []

    class Atiende(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *_):
            pass

        def do_GET(self):
            u = urlsplit(self.path)
            q = {x: y[0] for x, y in parse_qs(u.query).items()}
            if u.path == "/recado":
                bajadas.append(time.monotonic())
                self.send_response(200)
                self.send_header("Content-Length", str((200 << 20) if "justo" not in sys.argv[1:] else rl.cabe(m.conf)))  # «justo»: lo que se admite, para que no se corte por grande
                self.end_headers()
                try:
                    while True:
                        self.wfile.write(b"\0" * 80_000)
                        time.sleep(1)
                except OSError:
                    return
            if u.path == "/quejas":
                if not hechas:
                    for i in range(cuantas):
                        z = k if i % 2 else cu.Cuenta.nueva()  # suyas y de cuentas inventadas: desde el arreglo, solo se prueba lo que enseña quien se queja
                        hechas.append(z.sellar("enjambre/queja", {"v": 1, "carrera": m.conf["id"], "mandato": m.cad.mandato, "contra": m.cad.manda, "motivo": "no admite un aporte bueno", "ms": int(time.time() * 1000),
                                                                  "niega": cu.sha(f"nada {i}".encode())}))
                r = {"quejas": hechas}
            elif u.path == "/cabeza":
                m.van_quejas = 1
                r = m.cabeza(q.get("reto", ""))
            else:
                r = m.leer(u.path, q)
            b = r.read_bytes() if isinstance(r, Path) else bytes(r) if isinstance(r, (bytes, memoryview)) else json.dumps(r).encode()
            self.send_response(200)
            self.send_header("Content-Length", str(len(b)))
            self.end_headers()
            self.wfile.write(b)
    w = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Atiende)
    w.daemon_threads, w.handle_error = True, lambda *_: None  # cuando le cortan, que no llene el registro
    m.url = f"http://127.0.0.1:{w.server_address[1]}"
    threading.Thread(target=w.serve_forever, daemon=True).start()
    threading.Thread(target=m.reloj, daemon=True).start()
    return m, bajadas


def rss():
    return int(next(l for l in Path("/proc/self/status").read_text().splitlines() if l.startswith("VmRSS")).split()[1]) // 1024


def main():
    con = "sin" not in sys.argv[1:]
    d = Path(tempfile.mkdtemp())
    carpeta, puesto = rv.crear(d, segundos=0.5, minutos=30.0, relevo={"calla": 2.0, "turno": 1.0, "espera_larga": 60.0})
    a = rv.Puesta(carpeta, puesto)
    kb = cu.Cuenta.nueva()
    b = rv.Puesta(d / "b", kb, [a.url])
    es = [rv.Equipo([a.url, b.url], d / f"e{i}", kb if i == 0 else None) for i in range(3)]
    for e in es:
        e.start()
    rv.hasta(lambda: a.mesa.paso >= 5 and len(a.mesa.cad.pesos()) == 3 and b.mesa.cad.paso >= 4, "que la carrera vaya sola", 90)
    bajadas, antes = [], rss()
    if con:
        m, bajadas = mala(a, d / "mala")
        me.a_la_vez(lambda u: me.hablar_json(u, "POST", f"/mesa?c={a.mesa.conf['id']}", cu.linea(me.anuncio(m.cuenta, a.mesa.conf["id"], m.url)).encode(), cuenta=m.cuenta, carrera=a.mesa.conf["id"]), [a.url, b.url])
        rv.hasta(lambda: len(bajadas) >= 3, "que los equipos muerdan", 60)
    a.apagar()
    t = time.monotonic()
    while not b.mesa.cad.mandato and time.monotonic() - t < 60:
        time.sleep(0.2)
    tarda = time.monotonic() - t
    print(f"{'con' if con else 'sin'} la mesa mala: apagada la que mandaba, el relevo {'tarda %.0f s' % tarda if b.mesa.cad.mandato else 'no ha llegado en 60 s'}; "
          f"descargas a gotas abiertas: {len(bajadas)}; memoria de este proceso: {antes} → {rss()} MB", flush=True)
    mal = con and not b.mesa.cad.mandato
    if mal:
        print("CONSEGUIDO: una mesa sin trabajo deja a todos los equipos sin votar: si se apaga la que manda, la carrera se para (300 quejas a 20 s son hora y media)", flush=True)
    os._exit(int(mal))


if __name__ == "__main__":
    main()
