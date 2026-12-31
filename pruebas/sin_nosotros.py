#!/usr/bin/env python3
"""El apagón total: ¿sigue la red sin nosotros? Una sola orden, con procesos de verdad.

 1. Lo nuestro en marcha: tres servidores, que son las puertas y llevan los nueve puestos, el árbitro, el único equipo que contesta de red.json y la mesa que
    coordina un entrenamiento, con dos equipos. Y gente de fuera: tres puertas, dos equipos que contestan, siete voluntarios, dos mesas que siguen a la nuestra y
    tres equipos que entrenan con su cuenta.
 2. SIGKILL a la vez a TODO lo nuestro, y se borran sus datos y sus llaves. No vuelve nunca. Desde ahí nadie retoca nada: ni red.json, ni la dirección de una puerta.
 3. Se comprueba, con números y tiempos:
    - una persona nueva, con solo el programa y la cadena, encuentra la red, elige quién le contesta y recibe su respuesta;
    - a quien usaba nuestro equipo se le dice que no está, elige a otro y sigue; y alguien más se pone a contestar;
    - el entrenamiento sigue con otra mesa y acaba con la misma huella en todas partes y sin perder aportes; entra un equipo nuevo sin permiso de nadie;
    - a los 60 DIA de silencio los puestos cambian de manos: se paga lo que quedó pendiente, el trabajo nuevo y lo entrenado, con dos programas que hacen las mismas cuentas.
 4. La lista de lo que todavía depende de nosotros o de otros.

  /root/herr/venv-entrenar/bin/python pruebas/sin_nosotros.py [--red PROGRAMA] [--puertos 9401] [--dir CARPETA] [--conservar]
"""
import argparse, hashlib, importlib.util, json, os, pathlib, shutil, signal, socket, sys, threading, time, urllib.parse

RAIZ = pathlib.Path(__file__).resolve().parent.parent
ENTRENAR = os.environ.get("ENTRENAR", "/root/herr/venv-entrenar/bin/python")  # el Python que trae lo que pide mejora/: numpy, torch, transformers y peft
if importlib.util.find_spec("torch") is None:
    if __name__ != "__main__" or not os.path.exists(ENTRENAR) or os.path.samefile(ENTRENAR, sys.executable):
        sys.exit("la parte de entrenar pide el Python de mejora/ (numpy, torch, transformers, peft): di cuál es con la variable ENTRENAR")
    os.execv(ENTRENAR, [ENTRENAR, "-B", *sys.argv])
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "pruebas"), str(RAIZ / "mejora")]
import contable2 as c2  # noqa: E402
import contestar_abierto as ca  # noqa: E402
import recorrido as r  # noqa: E402
import sin_empresa as se  # noqa: E402
from enjambre import ensayo_relevo as er  # noqa: E402
from enjambre.recoger import recoger  # noqa: E402
from premios import __main__ as pr  # noqa: E402
from premios.cadena import Cadena, construir  # noqa: E402

SIMULADO = ["la cadena, que es una copia local", "el azar de los sorteos", "la IA que contesta", "el modelo que se entrena, minúsculo y con pesos al azar", "las comisiones, pagadas con monedas de mentira",
            "los plazos: un DIA dura 3 segundos y un paso de entrenamiento, 2", "la gente de fuera, que son procesos nuestros"]
MARTA = ["--responsable", "Biblioteca de Marta", "--contacto", "marta@example.org", "--pais", "IT"]
MINUTOS = 2.0  # de entrenamiento: que el apagón le pille a mitad aunque los pagos tarden
marcas, t0 = [], time.time()


def hora(que):
    marcas.append((round(time.time() - t0), que))
    print(f"  {time.time() - t0:5.0f} s  {que}", flush=True)


def nota(que, bien, detalle="", esperado="que sea así"):
    return r.paso(que + (f": {detalle}" if detalle and bien else ""), bien, esperado, detalle)


class Carrera(er.Ensayo):
    """El entrenamiento, con el reloj y las notas de esta prueba. Con menos prioridad: que no le quite el ordenador al resto de la red."""
    ANTES = ("nice", "-n", "10")
    dice = staticmethod(hora)
    nota = staticmethod(nota)


def abierto(url):
    """Si hay alguien escuchando en esa dirección, conteste lo que conteste."""
    u = urllib.parse.urlsplit(url)
    try:
        socket.create_connection((u.hostname, u.port), 2).close()
        return True
    except OSError:
        return False


def paran(ps, s=signal.SIGTERM):
    """Todos a la vez."""
    for p in ps:
        p.adrede = True
        if p.poll() is None:
            os.killpg(p.pid, s)
    for p in ps:
        r.para(p, s)


def nuestros(d):
    """Los procesos vivos que nombran algo de una carpeta nuestra."""
    vivos = []
    for f in pathlib.Path("/proc").glob("[0-9]*/cmdline"):
        try:
            orden = f.read_bytes().decode(errors="replace").split("\0")
        except OSError:
            continue
        if any(x.startswith((str(d / "empresa"), str(d / "entrena/nuestr"), str(d / "entrena/equipo-nuestro"))) for x in orden):
            vivos.append(int(f.parent.name))
    return vivos


def apagon(d, ps, x, quien, e):
    """SIGKILL a la vez a todo lo nuestro, y fuera sus datos y sus llaves. Devuelve la hora."""
    muerte = er.morir(x, quien, e)
    paran(ps, signal.SIGKILL)
    for n in er.NUESTROS:
        x.ps[n].wait()
    suyo = [d / "empresa", d / "ficheros", *d.glob("clave-despliegue"), d / "altas.json", d / "contratos.json", *(d / "entrena" / n for n in ("man.json", "banco.jsonl", "lista.jsonl")),
            *(y for n in er.NUESTROS for y in (d / f"entrena/{n}", d / f"entrena/{n}.clave", d / f"entrena/equipo-{n}"))]
    for y in suyo:
        shutil.rmtree(y) if y.is_dir() else y.unlink(missing_ok=True)
    return muerte


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--red", default="", help="programa ya construido con -tags pruebas")
    ap.add_argument("--puertos", type=int, default=9401)
    ap.add_argument("--dir", default="")
    ap.add_argument("--conservar", action="store_true")
    ap.add_argument("--corta", action="store_true", help="acaba con el entrenamiento, sin esperar a los puestos ni a los pagos: unos cuatro minutos")
    a = ap.parse_args()
    b = a.puertos
    r.BASE, r.RPC = b, f"http://127.0.0.1:{b + 44}"
    d = pathlib.Path(a.dir or f"/tmp/sin-nosotros-{int(t0)}").resolve()
    d.mkdir(parents=True)
    print("SIMULACIÓN en una sola máquina, con procesos de verdad. De mentira: " + "; ".join(SIMULADO) + ".", flush=True)
    red = pathlib.Path(a.red or d / "red").resolve()
    if not a.red:
        r.corre(["go", "build", "-C", RAIZ, "-trimpath", "-tags", "pruebas", "-o", red, "./cmd/red"], 900)
    programa = construir(d / "premios")
    r.lanza("anvil", [r.ANVIL, "--port", b + 44, "--chain-id", "42161", "--block-time", "1", "--silent"], d)
    r.espera("cadena local", lambda: r.rpc("eth_chainId") == "0xa4b1", 30)

    # --- 1. Lo nuestro, y gente de fuera ---
    R, fred, empresa = se.empresa_en_marcha(d, red, b, contesta=True)
    huella, suyo = hashlib.sha256(fred.read_bytes()).hexdigest(), R["contestadores"][0]["nodo"]
    k = c2.Cadena(R)
    cuentas = se.voluntarios(d, red, fred)
    v, dia = se.Vista(k, R, cuentas), R["perfil"]["dia"]
    # Dos puertas las llevan los mismos voluntarios, con sus carteras: son las que podrán pedir los puestos. La tercera no tiene nada. Las tres se apuntan en el contrato Registro.
    apuntada = lambda i, url: ["--anunciar", ca.nombre_local(url.rsplit(":")[-1])]
    fuera = se.gente_de_fuera(d, red, fred, b, apuntada)
    fuera.append(ca.puerta(d, red, fred, "fuera3", f"http://127.0.0.1:{b + 13}", *apuntada(0, f":{b + 13}")))
    (_, ana), (_, luis) = ca.equipo(d, red, fred, "ana", ca.ANA), ca.equipo(d, red, fred, "luis", ca.LUIS)
    r.espera("las tres puertas de fuera, en el Registro", lambda: ca.apuntadas(k) >= 3, 60)
    r.espera("Ana y Luis contestan en ellas", lambda: all(ca.contestan(u).get(n, ("", False))[1] for u in fuera for n in (ana, luis)), 90)
    eva = ca.Persona(red, fred, d / "eva")
    eva.elige("Prueba local")
    y = eva.pregunta()
    nota("con todo en marcha, una persona usa nuestro equipo", y.get("nodo") == suyo and y["fichas"] > 0, detalle=y.get("error", ""))
    hora("nuestros 3 servidores (9 puestos, 3 puertas, 1 equipo que contesta) y el árbitro; de fuera, 3 puertas, 2 equipos que contestan y 7 voluntarios")

    # El entrenamiento empieza un poco antes del primer pago: así el apagón le pilla a mitad.
    time.sleep(max(0, v.gen + 26 * dia - time.time()))
    (d / "entrena").mkdir()
    x = Carrera(d / "entrena")
    quien = er.montar(x, minutos=MINUTOS)
    try:
        seguir(a, d, red, fred, programa, R, k, v, cuentas, fuera, eva, suyo, ana, luis, empresa, x, quien, huella)
    finally:
        for p in x.ps.values():
            p.kill()


def seguir(a, d, red, fred, programa, R, k, v, cuentas, fuera, eva, suyo, ana, luis, empresa, x, quien, huella):
    dia = v.dia
    r.espera("todos los voluntarios han cobrado alguna época", lambda: min(v.semanas()) >= 1, 300, 1)
    e = er.a_mitad(x)
    pagadas = v.pagadas()
    hora(f"épocas pagadas por nosotros: {pagadas}; épocas cobradas por cada voluntario: {v.semanas()}")

    # --- 2. El apagón ---
    sillas0, senal, nuestras = se.titulares(k), se.senales(k), [*R["puertas"], *(p["url"] for p in R["puestos"]), x.url("nuestra")]
    muerte = apagon(d, empresa, x, quien, e)
    pendientes = [e for e in range(v.proxima(), v.epoca(muerte)) if e not in pagadas]
    hora(f"TODO lo nuestro muerto de golpe y sus datos y llaves borrados. Quedan sin pagar las épocas {pendientes} y la mitad de la {v.epoca(muerte)}")
    muerto = lambda: not nuestros(d) and not any(map(abierto, nuestras)) and not (d / "empresa").exists()
    nota("de lo nuestro no queda ningún proceso, ninguna dirección que conteste ni ningún fichero", muerto(), nuestros(d) or "")

    # --- 3. Entrenar sin nosotros ---
    _, otra = er.relevada(x, quien, muerte)

    # --- 4. Preguntar sin nosotros ---
    t = time.time()
    y = eva.pregunta()
    nota("a quien usaba nuestro equipo se le dice que no contesta y que hay otros, y su pregunta no va a nadie más", not y["texto"] and y["nodo"] == suyo and y["leida_por"] <= 1 and y.get("otros", 0) >= 2
         and "elegir a otro" in y["error"], y if y["texto"] else f"preguntando recién apagado, tarda {time.time() - t:.0f} s en darlo por perdido")
    t = time.time()
    eva.elige("Taller de Ana")
    y = eva.pregunta()
    nota("elige a otra y sigue", y.get("nodo") == ana and y["fichas"] > 0, f"{time.time() - t:.1f} s después tiene su respuesta" if y.get("nodo") == ana else y)
    nueva, t = ca.Persona(red, fred, d / "nueva"), time.time()
    l = nueva.ve()
    nombres = {z["nombre"] for z in l["responsables"] if z["en_linea"]}
    nota("una persona nueva, con solo el programa y la cadena, encuentra las puertas de fuera y ve quién contesta, sin que nadie elija por ella",
         set(fuera) <= set(l["puertas"]) and {"Taller de Ana", "Casa de Luis"} <= nombres and l["elegido"] is None, f"{time.time() - t:.2f} s", l)
    nueva.elige("Casa de Luis")
    y = nueva.pregunta()
    nota("elige y recibe su respuesta", y.get("nodo") == luis and y["fichas"] > 0, f"{time.time() - t:.1f} s desde que abre el programa por primera vez" if y.get("nodo") == luis else y)
    t = time.time()
    _, marta = ca.equipo(d, red, fred, "marta", MARTA)
    r.espera("Marta contesta", lambda: any(ca.contestan(u).get(marta, ("", False))[1] for u in fuera), 90)
    otro = ca.Persona(red, fred, d / "otro")
    otro.elige("Biblioteca de Marta")
    y = otro.pregunta()
    nota("alguien más se pone a contestar, sin permiso y sin nada nuestro, y le preguntan", y.get("nodo") == marta and y["fichas"] > 0, f"{time.time() - t:.1f} s" if y.get("nodo") == marta else y)
    hora("preguntar y contestar funcionan sin nosotros")

    # --- 5. El entrenamiento acaba ---
    mesas = [n for n in x.puertos if n != "nuestra"]
    er.acabar(x, er.VIVOS, mesas)
    hora("el entrenamiento ha acabado")
    cad = er.comprobar(x, quien, er.VIVOS, muerte, mesas)
    if a.corta:
        print("\n  SIN PROBAR, por ser la corta: que los puestos cambian de manos y que se paga.", flush=True)
        return acabar(a, d, fred, huella, muerto, x)

    # --- 6. Los puestos cambian de manos ---
    vistos = {}
    nuevos = lambda: se.puestos_nuevos(k, sillas0, cuentas, vistos, muerte, dia, hora)
    r.espera("seis puestos ocupados", lambda: nuevos() >= 6, 67 * dia + 240, 1)
    seis = time.time()
    nota("seis puestos han pasado a quien trabajó, sin pedir permiso a nadie", all(q in cuentas or q == sillas0[i] for i, q in enumerate(se.titulares(k))), f"{(seis - muerte) / dia:.0f} DIA después del apagón")
    callados = se.callaban(k, senal, dia)
    nota("ninguno se ocupa antes de 60 + 7 DIA de silencio de su dueño", min(callados) >= 67, f"el que menos, {min(callados):.1f}")

    # --- 7. Se paga lo pendiente y el trabajo nuevo ---
    limpia = v.epoca(seis) + 1  # la primera época que empieza con seis puestos de otra gente

    def descansar():  # la semana en que se pague lo entrenado no puede tener otro trabajo: ver pagar_lo_entrenado
        time.sleep(max(0, v.gen + 7 * dia * (limpia + 1) - time.time()))
        paran([p for p in r.vivos if p.nombre.startswith("voluntario")])
        hora(f"los voluntarios descansan al acabar la época {limpia}")
    threading.Thread(target=descansar, daemon=True).start()
    r.espera("una época entera sin nosotros, cerrada", lambda: nuevos() and v.proxima() > limpia, 900, 1)
    cobran = lambda: sum(k.leer("caja", "cobrada(uint32,address)", limpia, c) for c in cuentas)
    r.espera("la cobran", lambda: cobran() >= 6, 90)  # a quien hizo muy poco no se lo entrega nadie: lo cobra cada cual
    pagadas = v.pagadas()
    nota("se paga lo que dejamos sin pagar", all(e in pagadas for e in pendientes), f"épocas {pendientes}" if all(e in pagadas for e in pendientes) else pagadas)
    hora(f"época {limpia} pagada: trabajo hecho, comprobado y aprobado sin nosotros")
    puestos = [z["url"] for z in json.loads(r.get(fuera[0] + "/v1/sillas"))["sillas"] if z["sobre"]]
    tiene, debe = {c: k.leer("moneda", "balanceOf(address)", c) for c in cuentas}, deberian(k, v, puestos)
    nota("y el trabajo nuevo: cada voluntario tiene en su cartera justo lo que dicen las cuentas de todas las épocas", limpia in pagadas and tiene == debe and all(debe.values()),
         f"{cobran()} de {len(cuentas)} han cobrado ya la {limpia}" if tiene == debe else (tiene, debe))
    r.espera("rehecha desde cero", lambda: any(se.rehacer_epoca(red, fred, limpia, fuera, u) == "bien" for u in puestos), 120, 1)
    nota("cualquiera rehace esas cuentas desde cero, con dos programas distintos, y da lo mismo que la cadena", True, f"época {limpia}")

    # --- 8. Se paga lo entrenado ---
    pagar_lo_entrenado(d, fred, programa, R, k, puestos, x, quien, cad, mesas)
    acabar(a, d, fred, huella, muerto, x)


def deberian(k, v, puestos):
    """Lo que tendría que tener cada voluntario: lo que dicen las cuentas de las épocas que ya ha cobrado. Las da un puesto, y tienen que dar la raíz que está en la cadena."""
    for u in puestos:
        debe = dict.fromkeys(v.cuentas, 0)
        for e in v.con_cuentas():
            t = c2.resumen_pagado(k, u, e)
            if t is None:  # a ese le faltan las cuentas de una: se pregunta a otro
                break
            nuevas, uso = c2.columna(t, "p", 3), c2.columna(t, "p", 4)
            for c in debe:
                if k.leer("caja", "cobrada(uint32,address)", e, c):
                    debe[c] += nuevas.get(c, 0) + uso.get(c, 0)
        else:
            return debe
    return {}


def pagar_lo_entrenado(d, fred, programa, R, k, puestos, x, quien, cad, mesas):
    """El contrato admite unas cuentas por semana, y los servidores de los puestos solo saben hacer las del trabajo de siempre. Por eso aquí las firman aparte los dueños
    de los puestos, con sus carteras, y en una semana en la que nadie ha hecho otro trabajo: así no se deja a nadie sin cobrar."""
    recibos = lambda e: sum(c2.pedir(f"{puestos[0]}/v1/finales/{i}")["t"] == "recibo" for i in c2.pedir(f"{puestos[0]}/v1/finales?epoca={e}")["ids"])
    r.espera("una semana sin otro trabajo y nada a medias", lambda: int(k.crudo("liquidador", "pendiente()")[-64:], 16) == 0 and recibos(k.leer("moneda", "proximaEpoca()")) == 0, 120, 0.3)
    paran([p for p in r.vivos if p.nombre in ("fuera1", "fuera2")])  # la tercera puerta sigue
    c = Cadena.unida(programa, d / "paga", fred, [d / f"voluntario{i + 1}" for i in range(se.VOLUNTARIOS)])
    e, equipos = c.leer("moneda", "proximaEpoca()"), {q: q for q in cad.cuentas} | {pr.AUSENTE: pr.inventar_cuenta(pr.AUSENTE)}
    semana = {"epoca": e, "liquidador": R["contratos"]["liquidador"].lower(), "fondo": R["contratos"]["fondo"].lower(), "presupuesto": str(c.leer("moneda", "presupuesto(uint256)", e)),
              "meta": R["perfil"]["meta_fichas"], "mejora_milesimas": 0}  # un modelo con pesos al azar no mejora: se crea la cuarta parte
    rs = []
    for n in mesas:  # los registros se bajan de cada mesa por la red, como haría cualquiera
        recoger(x.url(n), d / f"registros-{n}", sin=[f"+{z}" for z in ("mesa.json", "estado.json", "historia.jsonl", "repasos.jsonl", "respuestas")])
        rs.append(pr.dos_veces(programa, d / f"registros-{n}", equipos, semana, None, d / f"cuentas-{n}"))
    nota("con los registros bajados de cualquiera de las dos mesas de fuera, los dos programas de premios escriben lo mismo", len({z["raiz"] for z in rs}) == 1 and rs[0]["unidades"], rs[0]["raiz"][:18] + "…")
    hora(f"los dueños de los puestos {c.puestos} firman las cuentas de lo entrenado, para la semana {e}")
    gana = pr.pagar(c, rs[0], equipos, nota)
    nota("lo entrenado se cobra en la misma cadena, también lo del equipo que entró después del apagón", all(gana[q] > 0 for q, n in quien.items() if n in er.VIVOS),
         ", ".join(f"{quien[q]} {pr.monedas(w)}" for q, w in sorted(gana.items(), key=lambda z: -z[1]) if w))
    hora("pagado lo entrenado")


def acabar(a, d, fred, huella, muerto, x):
    nota("red.json es el mismo del primer día, y de lo nuestro sigue sin quedar nada", hashlib.sha256(fred.read_bytes()).hexdigest() == huella and muerto())
    print("\nTiempos:")
    for t, que in marcas:
        print(f"  {t:5d} s  {que}")
    paran([p for p in r.vivos if p.nombre != "anvil"])
    for p in x.ps.values():
        p.kill()
        p.wait()
    r.fin(d, a.conservar, t0, SIMULADO)


if __name__ == "__main__":
    try:
        main()
    finally:
        for p in reversed(r.vivos):
            r.para(p, signal.SIGKILL)
