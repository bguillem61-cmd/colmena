"""Una carrera de pega que dice que la abrió un puesto: los servidores dejan la de verdad y quien enseña se va detrás.

    pruebas/ataques-31/correr.sh senuelo.py [--programa RED]        unos seis minutos, y de ellos tres y medio hasta que empieza la red

Quién abre una carrera lo dicen sus ajustes (`relevo.primera`), y eso lo escribe cualquiera: no va firmado. Y si hay varias, todos van a la del puesto que va antes esa semana y, si son del mismo, a la que se abrió antes, que también
lo dice ella (`relevo.desde`). Se monta la red de pruebas/carreras_solas.py, con dos servidores, los nueve puestos y dos personas que enseñan. Cuando la carrera va sola, alguien que no tiene ninguna llave enciende un servidor web con los
mismos ajustes, «abierta» un momento antes por el puesto que va el primero, y la anuncia con una cuenta cualquiera. No sabe hacer nada más: ni reparte, ni firma, ni cierra pasos.
"""

import sys
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "mejora"), str(RAIZ / "mejora/entrenar/pruebas")]

MIA = '''
    # --- El señuelo ---
    from enjambre import cuentas as cu
    from comun import correctores  # noqa: F401
    c1 = x.hasta("sale una carrera sola y la llevan los dos servidores", juntas, max(0, gen - time.time()) + 120, todos)  # antes de que empiece la red no se sabe a quién le toca, y no la abre nadie
    s1, n1 = puesto_de[c1["relevo"]["primera"]]
    x.hasta("los dos equipos trabajan en ella", lambda: con_trabajo(s1), 120, todos)
    antes = mira(u[s1])["paso"]
    x.dice(f"la de verdad: {c1['id'][:12]}, la abrió el puesto {n1 + 1}, va por el paso {antes} y trabajan los dos equipos")
    # La que ganaría si no se mirara ninguna firma. Con otro puesto iría detrás en el orden de la semana, y perdería solo por eso.
    primero = next(q for q, (_, n) in puesto_de.items() if n == orden_de(R, 0)[0])
    c = json.loads(json.dumps(c1))
    c["nombre"] = "la buena"
    c["relevo"] |= {"primera": primero, "desde": c1["relevo"]["desde"] - 1000}
    del c["id"]
    c["id"] = cu.sha(cu.linea(c).encode())
    pedidas = []
    trae = lambda ruta: urllib.request.build_opener(urllib.request.ProxyHandler({})).open(u[s1] + ruta).read()
    copia = {n: trae(n) for n in ("/manifiesto.json", "/banco.jsonl", "/parte.safetensors")}

    class Pega(Callado):
        def do_GET(self):
            ruta = self.path.split("?")[0]
            pedidas.append(ruta)
            b = {"/config": cu.linea(c).encode(), "/estado": json.dumps({"paso": 0, "fin": False, "equipos": {}}).encode(), "/apuntes": b'{"apuntes": [], "ids": []}'}.get(ruta) or copia.get(ruta)
            self.send_response(200 if b is not None else 404)
            self.send_header("Content-Length", str(len(b or b"")))
            self.end_headers()
            self.wfile.write(b or b"")
    w = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Pega)
    threading.Thread(target=w.serve_forever, daemon=True).start()
    pega, k = f"http://127.0.0.1:{w.server_address[1]}", cu.Cuenta.nueva()
    a = json.dumps({"v": 1, "red": R["contratos"]["liquidador"].lower(), "carrera": c["id"], "url": pega, "ms": int(time.time() * 1000)}, separators=(",", ":")).encode()
    import base64
    s = {"t": "mesa", "c": base64.urlsafe_b64encode(a).rstrip(b"=").decode(), "f": k.firmar("rv1/mesa\\n" + cu.sha(a))}
    for v in serv.values():
        q = urllib.request.Request(v["url"] + "/v1/mesas", json.dumps({"sobre": s}).encode(), {"Content-Type": "application/json"})
        with urllib.request.build_opener(urllib.request.ProxyHandler({})).open(q) as y:
            x.dice(f"el señuelo {c['id'][:12]}, que dice que lo abrió el puesto {puesto_de[primero][1] + 1}, se anuncia en una puerta: {y.status}. Lo firma una cuenta sin nada")
    t, dejan = time.monotonic(), {}
    while time.monotonic() - t < 75 and (len(dejan) < 2 or time.monotonic() - t < 45):
        for n in u:
            if n not in dejan and not mira(u[n]).get("paso"):
                dejan[n] = time.monotonic() - t
                x.dice(f"el servidor {n} ha dejado la carrera de verdad a los {dejan[n]:.0f} s")
        time.sleep(0.5)
    time.sleep(20)
    van = {n: "la buena" in x.texto(n) or c["id"][:12] in x.texto(n) for n in cuenta}
    va = {n: mira(u[n]).get("paso") for n in u}
    print(f"  al final: servidores que han dejado la de verdad: {sorted(dejan)}; pasos que enseñan ahora: {va}; equipos que han ido al señuelo: {sorted(n for n in van if van[n])}; "
          f"peticiones al señuelo: {len(pedidas)}", flush=True)
    if dejan:
        print(f"CONSEGUIDO: con un servidor web y un anuncio, {len(dejan)} de 2 servidores apagan la carrera oficial, que iba por el paso {antes}, para seguir a una en la que no puede pasar nada", flush=True)
    return int(bool(dejan))


if __name__ == "__main__":
    sys.exit(main())
'''

f = RAIZ / "pruebas/carreras_solas.py"
s = f.read_text(encoding="utf-8")
i = s.index("    # --- La primera ---")
if "--dia" not in sys.argv:
    sys.argv += ["--dia", "42"]
exec(compile(s[:i] + MIA, str(f), "exec"), {"__name__": "__main__", "__file__": str(f)})
