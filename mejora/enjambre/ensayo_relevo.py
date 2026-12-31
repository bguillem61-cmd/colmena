"""El ensayo de la línea roja, de una sola orden: la mesa «nuestra» y nuestros equipos se mueren de golpe a mitad de una carrera, y los demás la acaban.

    python -m enjambre.ensayo_relevo [--dir CARPETA]        desde mejora/; minuto y medio
    python -m enjambre.ensayo_relevo --partida              en vez del apagón, la red se parte en dos y se vuelve a unir
    python -m enjambre.ensayo_relevo --aprende sumas,restas [--minutos 3]     sin apagón: dos IA diminutas que aprenden de verdad, a la vez, cada una con su mesa y su examen

Todo son procesos de verdad que hablan por la red de este ordenador, cada uno con su clave y su carpeta, y se matan con SIGKILL. Qué es de mentira, y lo dice al
empezar: una sola máquina; el modelo es minúsculo, con pesos al azar; el azar de los sorteos es de prueba, no el de drand; los pasos duran dos segundos en vez de un
minuto; y la «gente de fuera» son procesos nuestros.

 1. Empieza nuestra mesa, con dos equipos nuestros. Se unen dos mesas ajenas, que copian y rehacen cada paso, y tres equipos ajenos. Dos personas llevan mesa y equipo.
 2. A mitad de carrera, SIGKILL a la vez a nuestra mesa y a nuestros equipos.
 3. Los equipos que quedan votan a otra mesa y siguen.
 4. Entra un equipo que no existía, sin invitación, con la dirección de una mesa ajena y una clave recién hecha.
 5. Nuestra mesa vuelve a encenderse con lo que tenía en el disco, y se pone a seguir a la nueva.
 6. Se comprueba, leyendo solo los ficheros: la misma huella en todas partes, ningún aporte perdido de quien siguió vivo, y registros iguales en las tres mesas, que valen
    para los premios. Si está el calculador de premios (rama `premios`), se hacen las cuentas con cada carpeta: tiene que salir la misma raíz.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import random
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

AQUI = Path(__file__).resolve().parent
MEJORA = AQUI.parent
sys.path.append(str(MEJORA / "entrenar" / "pruebas"))  # el modelo minúsculo es el de las pruebas

from entrenar import formatos as fo  # noqa: E402

from . import cadena as ca  # noqa: E402
from . import cuentas as cu  # noqa: E402
from . import mesa as ms  # noqa: E402
from . import mesas as me  # noqa: E402
from . import registros as registros_mod  # noqa: E402

MINUTOS = 1.1  # de carrera; los apagones no cuentan
RELEVO = {"azar": "falso:ensayo:1", "calla": 4.0, "turno": 3.0, "espera_larga": 25.0, "copia": 3.0, "margen": 2.0, "local": "si"}
AJUSTES = {"segundos": 2.0, "minutos": MINUTOS, "huecos": 500, "ejercicios_base": 16, "lr": 3e-4, "subida": 2, "max_fichas": 24, "kl_cada": 1, "repetir": "si", "silencio": 8.0,
           "repasar_cada": 5, "equipos_al_empezar": 5, "espera_equipos": 1.0, "guardar": "si"}


# Para que las que aprenden de verdad lo hagan en unos minutos. Con una tasa cuatro veces mayor olvidan en quince pasos lo que sabían (medido).
APRENDE = {"lr": 5e-4, "kl": 0.02, "max_fichas": 64, "filtrar": "no", "repasar_cada": 0, "subida": 3}

NUESTROS, VIVOS = ("nuestra", "nuestro1", "nuestro2"), ("ana", "luis", "eva", "nuevo")
LADO = {n: "b" for n in ("m-luis", "luis", "eva")}  # al partir la red, en qué lado queda cada uno; los demás, en el otro


def modelo(d: Path, sabe="") -> None:
    """Un modelo de mentira y su vocabulario de una letra por ficha: el programa entero corre igual que con uno de verdad.

    `sabe`: en vez de números al azar, una que aprende (entrenar/pruebas/aprendiz.py): «sumas», «restas»… Entonces el corrector es el normal, y los ajustes, AJUSTES | APRENDE."""
    if sabe:
        import aprendiz
        aprendiz.poner(d, sabe)
        return
    import diminuto as di
    from tokenizers import Regex, Tokenizer, decoders, models, pre_tokenizers

    di.crear(d / "base", conf=di.config_qwen35(vocab=di.VOCAB, capas=4))
    t = Tokenizer(models.WordLevel({"\n" if i == 10 else chr(i) if 32 <= i < 127 else chr(0xE000 + i): i for i in range(di.VOCAB)}, "\n"))
    t.pre_tokenizer, t.decoder = pre_tokenizers.Split(Regex(r"[\s\S]"), "isolated"), decoders.Fuse()
    t.save(str(d / "base" / "tokenizer.json"))
    man = di.MANIFIESTO | {"plantilla": di.MANIFIESTO["plantilla"] | {"sistema": "", "usuario": "", "asistente": "="}, "fin": [1, 106, *range(330, 390)],
                           "modelo": di.MANIFIESTO["modelo"] | {"origen": "solo-pruebas"}}
    fo.guardar_json(d / "man.json", man)
    fo.guardar_jsonl(d / "banco.jsonl", [di.ejercicio(i) for i in range(6)])
    fo.guardar_jsonl(d / "lista.jsonl", [{"e": di.ejercicio(i)["id"]} for i in range(6)])


def puertos_libres():
    """Por debajo de los que el sistema da a las conexiones que salen: si no, entre mirar y abrir puede quedárselo otro."""
    for p in random.sample(range(20000, 32000), 200):
        with socket.socket() as s:
            try:
                s.bind(("0.0.0.0", p))
            except OSError:
                continue
        yield p


class Ensayo:
    ANTES = ()  # lo que va delante de cada orden: sin_nosotros.py pone aquí «nice», para no quitarle el ordenador al resto de la red

    def __init__(self, d: Path):
        self.d, self.t0, self.ps, self.notas, self.contado = d, time.monotonic(), {}, [], {}
        self.amb = {k: v for k, v in os.environ.items() if k != "ENJAMBRE_INVITACION"} | {
            "OMP_NUM_THREADS": "1", "GOMP_SPINCOUNT": "1000", "PYTHONPATH": str(MEJORA / "entrenar" / "pruebas"), "PYTHONDONTWRITEBYTECODE": "1"}

    def dice(self, t: str) -> None:
        print(f"{time.monotonic() - self.t0:5.0f} s  {t}", flush=True)

    def nota(self, que: str, bien, detalle="") -> None:
        self.notas.append(bool(bien))
        print(("  bien  " if bien else "  MAL   ") + que + (f": {detalle}" if detalle else ""), flush=True)

    def lanza(self, nombre: str, *orden, red=0, fds=()) -> None:
        amb = self.amb | {"ENJAMBRE_CORTE": str(self.d / f"corte-{LADO.get(nombre, 'a')}")} | ({"ENJAMBRE_DESDE": f"127.0.{red}.1"} if red else {})  # cada equipo, desde una red distinta
        self.ps[nombre] = subprocess.Popen([*self.ANTES, sys.executable, "-u", "-m", *map(str, orden)], cwd=MEJORA, env=amb, stdout=open(self.d / f"{nombre}.txt", "a"), stderr=subprocess.STDOUT, pass_fds=fds)

    def mesa(self, nombre: str, cuenta: str, de=()) -> None:
        que = "servir" if (self.d / nombre / "mesa.json").exists() else "seguir"
        self.lanza(nombre, "enjambre.mesa", que, "--carpeta", self.d / nombre, "--cuenta", self.d / f"{cuenta}.clave", "--puerto", self.puertos[nombre], "--url", self.url(nombre),
                   *(["--de", ",".join(map(self.url, de))] if de else []))

    def equipo(self, nombre: str, mesa: str, red: int, aparte=False, mas=()) -> None:
        """`aparte`: su clave no la tiene él. Las firmas se las pide a este programa, y le va contando cómo va, como hará con el que instala la gente."""
        como, fds = ["--cuenta", self.d / f"{nombre}.clave"], ()
        if aparte:
            (firma, mia), (dice, oye) = socket.socketpair(), socket.socketpair()
            como, fds, self.contado[nombre] = ["--firma-por", firma.fileno(), "--estado-por", dice.fileno()], (firma.fileno(), dice.fileno()), []
            threading.Thread(target=self._firma, args=(mia, cu.Cuenta.de_fichero(self.d / f"{nombre}.clave")), daemon=True).start()
            threading.Thread(target=lambda: self.contado[nombre].extend(map(json.loads, oye.makefile("r"))), daemon=True).start()
        self.lanza(nombre, "enjambre.equipo", "--mesa", self.url(mesa), *como, "--base", self.d / "base", "--trabajo", self.d / f"equipo-{nombre}", "--filas", 16,
                   "--lote", 8, "--maximo", 24, "--tipo", "f32", "--cpu", "--corrector", "diminuto:corregir_a_suertes", *mas, red=red, fds=fds)
        for s in (firma, dice) if aparte else ():
            s.close()

    @staticmethod
    def _firma(s: socket.socket, cuenta: cu.Cuenta) -> None:
        s.sendall(f'{{"cuenta":"{cuenta.dir}"}}\n'.encode())
        for l in s.makefile("r"):
            m = json.loads(l)
            s.sendall((json.dumps({"id": m["id"], "firma": cuenta.firmar(m["texto"])} if m["texto"].startswith("rv1/enjambre/") else {"id": m["id"], "no": "no es de aquí"}) + "\n").encode())

    def url(self, nombre: str) -> str:
        return f"http://127.0.0.1:{self.puertos[nombre]}"

    def mira(self, mesa: str, ruta="/estado") -> dict:
        try:
            return me.hablar_json(self.url(mesa), "GET", ruta, espera=3)
        except me.FALLOS:
            return {}

    def hasta(self, que: str, f, plazo: float):
        t = time.monotonic()
        while not (r := f()):
            if time.monotonic() - t > plazo or any(p.poll() not in (None, 0, -signal.SIGKILL) for p in self.ps.values()):
                for n in self.ps:
                    print(f"--- {n}\n" + (self.d / f"{n}.txt").read_text(errors="replace")[-1500:])
                raise SystemExit(f"EL ENSAYO SE PARA: no llega «{que}»")
            time.sleep(0.2)
        return r


def cadena_de(carpeta: Path) -> ca.Cadena:
    """La cadena de una carpeta, comprobada otra vez desde el principio: firmas, enlaces, sorteos y votos."""
    cad = ca.Cadena(json.loads((carpeta / "mesa.json").read_text(encoding="utf-8")))
    for s in fo.leer_jsonl(carpeta / "apuntes.jsonl"):
        e = ca.leer_apunte(s)
        cad.comprobar(e)
        cad.sumar(e)
    return cad


def registros(carpeta: Path) -> dict:
    """Lo que hace falta para calcular los premios y lo que cuenta la carrera. Tiene que ser igual en todas las mesas."""
    r = {n: (carpeta / f"{n}.jsonl").read_text(encoding="utf-8") if (carpeta / f"{n}.jsonl").exists() else "" for n in ("historia", "repasos", "apuntes")}
    r["diario"] = [{k: v for k, v in x.items() if k != "mesa"} for x in fo.leer_jsonl(carpeta / "diario.jsonl")]
    r["fuera"] = {n: q["fuera"] for n, q in json.loads((carpeta / "estado.json").read_text(encoding="utf-8"))["equipos"].items() if q["fuera"]}
    r["respuestas"] = {f.name: fo.sha_fichero(f) for f in sorted((carpeta / "respuestas").glob("*.json"))}
    return r


def premios(carpetas: list[Path]) -> list[dict] | None:
    """Las cuentas de cada carpeta con el calculador de la rama `premios`, si está a mano. PREMIOS: la carpeta `mejora` donde está."""
    for sitio in (os.environ.get("PREMIOS", ""), MEJORA, MEJORA.parents[1] / "premios" / "mejora"):
        if sitio and (Path(sitio) / "premios" / "reparto.py").exists():
            guion = ("import json,sys; from premios import reparto as r; s={'epoca':1,'liquidador':'0x'+'11'*20,'fondo':'0x'+'22'*20,'presupuesto':10**21,'meta':10**6,'mejora_milesimas':5000};"
                     "xs=[r.calcular(c,{},s) for c in sys.argv[1:]]; print(json.dumps([{'raiz':x['raiz'],'unidades':x['unidades'],'aportes':len(x['aportes'])} for x in xs]))")
            p = subprocess.run([sys.executable, "-c", guion, *map(str, carpetas)], cwd=sitio, env=os.environ | {"PYTHONDONTWRITEBYTECODE": "1"}, capture_output=True, text=True, timeout=60)
            if p.returncode:
                raise SystemExit("el calculador de premios no entiende los registros:\n" + p.stderr[-2000:])
            return json.loads(p.stdout)
    return None


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--dir", type=Path, help="dónde se deja todo; si no se dice, en una carpeta que se borra al acabar")
    p.add_argument("--partida", action="store_true", help="en vez del apagón, la red se parte en dos y se vuelve a unir")
    p.add_argument("--aprende", default="", metavar="MATERIAS", help="sin apagón: una carrera por materia (entrenar/pruebas/aprendiz.py), todas a la vez, y lo que mejora cada una en su examen")
    p.add_argument("--minutos", type=float, default=3.0, help="con --aprende, lo que dura cada carrera")
    a = p.parse_args()
    d = a.dir or Path(tempfile.mkdtemp(prefix="ensayo-relevo-"))
    d.mkdir(parents=True, exist_ok=True)
    x = Ensayo(d.resolve())
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(1))  # si lo paran, que no deje nada en marcha
    xs = [Ensayo(x.d / n) for n in a.aprende.split(",")] if a.aprende else [x]
    try:
        return aprenden(xs, a.minutos) if a.aprende else ensayar(x, a.partida)
    finally:
        for q in [q for y in xs for q in y.ps.values()]:
            q.kill()
        if not a.dir:
            shutil.rmtree(d, ignore_errors=True)


def ensayar(x: Ensayo, partida: bool) -> int:
    d = x.d
    print("SIMULACIÓN en una sola máquina, con procesos de verdad. De mentira: el modelo (minúsculo, con pesos al azar), el azar de los sorteos, los pasos de 2 segundos y la gente de "
          "fuera, que son procesos nuestros.", flush=True)
    quien = montar(x, {"espera_larga": 8.0} if partida else {})
    e = a_mitad(x)
    if partida:
        return partir(x, quien)
    muerte = morir(x, quien, e)
    e, otra = relevada(x, quien, muerte)
    x.hasta("la nueva cierra tres pasos", lambda: x.mira(otra).get("paso", 0) >= e["paso"] + 3, 60)
    x.mesa("nuestra", "nuestra", [otra])
    vuelve = time.time()
    v = x.hasta("la vieja vuelve y se pone a seguir", lambda: (v := x.mira("nuestra")).get("mandato") and v["paso"] >= x.mira(otra).get("paso", 0) - 1 and v, 60)
    x.dice(f"nuestra mesa vuelve con lo que tenía en el disco: {time.time() - vuelve:.1f} s después sigue a la de {quien[v['manda']]}, por el paso {v['paso']}")

    acabar(x, VIVOS)
    x.dice("la carrera ha acabado")
    print("\nLo que ha quedado:", flush=True)
    comprobar(x, quien, VIVOS, muerte)
    return resumen(x)


def aprenden(xs: list[Ensayo], minutos: float) -> int:
    """Varias IA diminutas que aprenden de verdad, a la vez: cada una con su mesa, dos equipos y su examen, el mismo antes y después. Una carpeta por materia."""
    import aprendiz
    import numpy as np
    from abierto.cuentas import suelta

    print("SIMULACIÓN en una sola máquina, con procesos de verdad. De mentira: el azar de los sorteos y que la gente de fuera son procesos nuestros. Lo que se aprende y las notas son de verdad.", flush=True)
    libres = puertos_libres()
    for x in xs:
        x.materia, x.puertos, x.ajustes = x.d.name, {"nuestra": next(libres)}, AJUSTES | APRENDE | {"minutos": minutos, "equipos_al_empezar": 2}
        modelo(x.d, x.materia)
        x.antes = aprendiz.examen(x.d)
        ms.crear(x.d / "nuestra", json.loads((x.d / "base" / "config.json").read_text()), x.d / "man.json", [x.d / "banco.jsonl"], x.d / "lista.jsonl", hashlib.sha256(x.materia.encode()).hexdigest(), x.materia,
                 relevo=ca.AJUSTES | RELEVO | {"primera": cu.Cuenta.de_fichero(x.d / "nuestra.clave").dir}, **x.ajustes)
        x.dice(f"{x.materia}: antes de practicar acierta {100 * sum(x.antes) / len(x.antes):.1f} de cada 100")
    for x in xs:
        x.mesa("nuestra", "nuestra")
        x.hasta("la mesa abre", lambda: x.mira("nuestra", "/cabeza"), 30)
        for i, n in enumerate(("ana", "luis")):
            x.equipo(n, "nuestra", 10 + i, mas=("--corrector", "enjambre.registros:corregir", "--filas", 128, "--maximo", 32, "--lote", 16))
    for x in xs:
        acabar(x, ("ana", "luis"))
        s = json.loads((x.d / "nuestra" / "estado.json").read_text())
        despues = aprendiz.examen(x.d, np.load(x.d / "nuestra" / f"{s['archivo']}-pub.npy"))
        m, r = suelta([100 * (b - a) for a, b in zip(x.antes, despues)]), registros_mod.comprobar(x.d / "nuestra", vocabulario=x.d / "base", corrector="")
        x.nota(f"{x.materia}: aprende", m.bajo() > 0, f"de {100 * sum(x.antes) / len(despues):.1f} a {100 * sum(despues) / len(despues):.1f} aciertos de cada 100 en {len(despues)} preguntas nunca vistas; mejora segura, {float(m.bajo()):.1f} puntos, en {s['paso']} pasos")
        x.nota(f"{x.materia}: cualquiera comprueba su carrera, y todas las notas son las que tocan", not r["malas"] and r["notas"], f"{r['aportes']} aportes, {r['notas']} notas")
    xs[0].notas = [n for x in xs for n in x.notas]
    return resumen(xs[0])


def montar(x: Ensayo, relevo=None, **ajustes) -> dict:
    """Nuestra mesa, con dos equipos nuestros; dos mesas ajenas que la siguen y tres equipos ajenos. Devuelve de quién es cada cuenta."""
    d = x.d
    modelo(d)
    x.puertos = dict(zip(("nuestra", "m-ana", "m-luis"), puertos_libres()))
    x.ajustes = AJUSTES | ajustes
    ms.crear(d / "nuestra", json.loads((d / "base" / "config.json").read_text()), d / "man.json", [d / "banco.jsonl"], d / "lista.jsonl", hashlib.sha256(b"ensayo").hexdigest(), "ensayo",
             relevo=ca.AJUSTES | RELEVO | (relevo or {}) | {"primera": cu.Cuenta.de_fichero(d / "nuestra.clave").dir}, **x.ajustes)
    quien = {cu.Cuenta.de_fichero(d / f"{n}.clave").dir: n for n in ("nuestra", "nuestro1", "nuestro2", "ana", "luis", "eva", "nuevo")}

    x.mesa("nuestra", "nuestra")
    x.hasta("nuestra mesa abre", lambda: x.mira("nuestra", "/cabeza"), 30)
    for n, k in (("m-ana", "ana"), ("m-luis", "luis")):  # la misma persona, con la misma cuenta, lleva una mesa y un equipo
        x.mesa(n, k, ["nuestra"])
    for i, n in enumerate(("nuestro1", "nuestro2", "ana", "luis", "eva")):
        x.equipo(n, "nuestra", 10 + i, aparte=n == "eva")
    x.dice("abiertas nuestra mesa y dos ajenas que la siguen; arrancan dos equipos nuestros y tres ajenos (ana, luis y eva), sin invitación")
    return quien


def a_mitad(x: Ensayo) -> dict:
    """Con trabajo comprobado de todos, para que el voto pese; y algo más, para que sea a mitad."""
    listo = lambda e: e.get("paso", 0) >= 9 and sum(bool(q.get("buenos")) for q in e.get("equipos", {}).values()) >= 5
    e = x.hasta("nueve pasos y todos con algún repaso bueno", lambda: (e := x.mira("nuestra")) and listo(e) and e, 90)
    x.antes = e["paso"]
    return e


def morir(x: Ensayo, quien: dict, e: dict) -> float:
    """SIGKILL a la vez a todo lo nuestro. Devuelve la hora."""
    peso = cadena_de(x.d / "m-ana").pesos()
    suyo = sum(v for k, v in peso.items() if quien.get(k, "").startswith("nuestro"))
    for n in NUESTROS:
        x.ps[n].send_signal(signal.SIGKILL)
    muerte = time.time()
    x.dice(f"SIGKILL a la vez a nuestra mesa y a nuestros dos equipos, en el paso {e['paso']}. Se va el {100 * suyo / max(1, sum(peso.values())):.0f} % del trabajo reciente")
    return muerte


def relevada(x: Ensayo, quien: dict, muerte: float) -> tuple[dict, str]:
    """Espera a que otra mesa tome el mando y mete un equipo nuevo. Devuelve cómo va la que manda y el nombre de la otra."""
    e = x.hasta("otra mesa toma el mando", lambda: next((e for n in ("m-ana", "m-luis") if (e := x.mira(n)).get("mandato") and e["manda"] == e["yo"]), None), 60)
    x.dice(f"RELEVO: {time.time() - muerte:.1f} s después manda la mesa de {quien[e['manda']]}, con el mandato {e['mandato']}, desde el paso {e['paso']}")
    otra = "m-luis" if quien[e["manda"]] == "ana" else "m-ana"
    x.equipo("nuevo", otra, 30)
    x.dice(f"entra un equipo nuevo, con una clave recién hecha y sin invitación; solo conoce la mesa {otra}, que no manda")
    return e, otra


def acabar(x: Ensayo, vivos: tuple, mesas=()) -> None:
    x.hasta("todos los equipos acaban", lambda: all(x.ps[n].poll() is not None for n in vivos), 90 + 60 * x.ajustes["minutos"])
    x.hasta("todas las mesas acaban", lambda: all(x.mira(n).get("fin") for n in mesas or x.puertos), 30)
    time.sleep(1)


def partir(x: Ensayo, quien: dict) -> int:
    """La red partida en dos: a un lado nuestra mesa con ana y nuestros equipos; al otro, la mesa de luis con luis y eva. Quien está en uno no llega a las direcciones del otro."""
    x.hasta("que las tres vayan por el mismo paso", lambda: len({x.mira(n, "/cabeza").get("ultimo", n) for n in x.puertos}) == 1, 20)
    for lado, otro in (("a", ("m-luis",)), ("b", ("nuestra", "m-ana"))):
        (x.d / f"corte-{lado}").write_text("\n".join(map(x.url, otro)))
    corte = time.time()
    x.dice("la red se parte en dos: nuestra mesa, ana y nuestros equipos a un lado; la mesa de luis, luis y eva al otro")
    b = x.hasta("el lado de luis elige mesa y cierra tres pasos", lambda: (e := x.mira("m-luis")).get("mandato") and e["paso"] >= x.antes + 3 and e, 60)
    a = x.mira("nuestra")
    x.dice(f"cada lado sigue por su cuenta: el nuestro va por el paso {a['paso']}, y el de luis, con el mandato {b['mandato']}, por el {b['paso']}; ya no son la misma carrera")
    for lado in "ab":
        (x.d / f"corte-{lado}").unlink()
    vuelta = time.time()
    x.hasta("el lado pequeño se pasa al grande", lambda: (e := x.mira("m-luis")).get("manda") == a["yo"] and e["paso"] >= a["paso"], 60)
    x.dice(f"la red vuelve a ser una: {time.time() - vuelta:.1f} s después, la mesa de luis ha dejado su rama y sigue a la nuestra")
    vivos = ("nuestro1", "nuestro2", "ana", "luis", "eva")
    acabar(x, vivos)
    print("\nLo que ha quedado:", flush=True)
    cads, rs = {n: cadena_de(x.d / n) for n in x.puertos}, {n: registros(x.d / n) for n in x.puertos}
    cad, salidas = cads["m-luis"], [fin_de(x.d / f"{n}.txt") for n in vivos]
    x.nota("la misma huella en las tres mesas y en los cinco equipos", {c.huella for c in cads.values()} == {s["huella"] for s in salidas} == {cad.huella}, cad.huella[:16] + "…")
    x.nota("gana la rama con más trabajo comprobado detrás, aunque la otra tenga un mandato más", cad.manda == a["yo"] and not cad.mandato, f"{cad.paso} pasos, sin relevos")
    solos = [l["id"] for n in ("luis", "eva") for l in fo.leer_jsonl(x.d / f"equipo-{n}" / "mis-aportes.jsonl") if l["que"] == "hecho" and l["id"] not in cad.ids and l["hora"] > corte]
    suyos = sum(quien[y["cuenta"]] in ("luis", "eva") and y["ms"] / 1000 > vuelta for e in cad.es for y in e.c["aportes"])
    x.nota("luis y eva vuelven a aportar", suyos > 0, f"{suyos} aportes después de unirse; {len(solos)} de los que hicieron a solas se pierden, porque salen de un añadido que ya no existe")
    x.nota("los del lado grande no pierden nada", not any(l["que"].startswith("tarde") and l["id"] not in cad.ids for n in ("ana", "nuestro1", "nuestro2") for l in fo.leer_jsonl(x.d / f"equipo-{n}" / "mis-aportes.jsonl")))
    x.nota("los registros son iguales en las tres mesas", all(r == rs["m-luis"] for r in rs.values()), f"{len(rs['m-luis']['diario'])} líneas de diario")
    return resumen(x)


def fin_de(registro: Path) -> dict:
    """Lo que dice un equipo al acabar."""
    return json.loads(next(l for l in reversed(registro.read_text(encoding="utf-8").splitlines()) if "fin: {" in l).split("fin: ", 1)[1])


def resumen(x: Ensayo) -> int:
    print(f"\n{'ENSAYO SUPERADO' if all(x.notas) else 'EL ENSAYO FALLA'}: {sum(x.notas)} de {len(x.notas)} en {time.monotonic() - x.t0:.0f} s", flush=True)
    return 0 if all(x.notas) else 1


def comprobar(x: Ensayo, quien: dict, vivos: tuple, muerte: float, ns=()) -> ca.Cadena:
    """Solo con lo que ha quedado en los ficheros. `ns`: las mesas que quedan, si la nuestra no vuelve."""
    d, vuelve, ns = x.d, not ns, list(ns or x.puertos)
    minutos, cuantas = x.ajustes["minutos"], f"las {('dos', 'tres')[len(ns) - 2]} mesas"
    cads, rs = {n: cadena_de(d / n) for n in ns}, {n: registros(d / n) for n in ns}
    cad, r = cads["m-ana"], rs["m-ana"]
    salidas = {n: fin_de(d / f"{n}.txt") for n in vivos}
    relevos, ultimas = [e for e in cad.es if e.tipo == "relevo"], [e for e in cad.es if e.tipo == "paso" and e.c["ms"] / 1000 > muerte]
    x.nota("la carrera entera se hizo: ni un minuto menos por el apagón", cad.fin and 60 * minutos <= cad.usados < 60 * minutos + 10, f"{cad.usados:.0f} s de los {60 * minutos:.0f} pedidos, en {cad.paso} pasos; {len(ultimas)}, sin nosotros")
    x.nota(f"la misma huella en {cuantas} y en los cuatro equipos que quedaban", {c.huella for c in cads.values()} == {s["huella"] for s in salidas.values()} == {cad.huella}, cad.huella[:16] + "…")
    x.nota("un solo relevo, con los votos de los demás", len(relevos) == 1 and not relevos[0].quien == cad.conf["relevo"]["primera"],
           f"manda {quien[cad.manda]}; votaron {', '.join(sorted(quien[q] for q, _ in relevos[0].votos))}, el {100 * sum(cad.hasta(cad.sitios[relevos[0].id] - 1).pesos().get(q, 0) for q, _ in relevos[0].votos) / sum(cad.hasta(cad.sitios[relevos[0].id] - 1).pesos().values()):.0f} % del trabajo comprobado")
    # De cada aporte de los que siguieron vivos, cómo acabó. Los repartidos hasta el relevo son los que podía perder el apagón. Los de después los repartió ya la
    # mesa nueva: si alguno llega tarde es porque su equipo tardó más de tres pasos, y le habría pasado igual sin apagón. Se cuentan aparte, y se dicen. Y los que
    # están en la cadena sin peso no se han perdido: la mesa los aparta, como siempre, por salirse mucho de lo normal.
    ls = [(n, l) for n in vivos if (f := d / f"equipo-{n}" / "mis-aportes.jsonl").exists() for l in fo.leer_jsonl(f)]
    paso_de, como = {l["id"]: (n, l["paso"]) for n, l in ls if l["que"] == "hecho"}, {l["id"]: l["que"] for _, l in ls if l["que"] not in ("hecho", "otra vez", "denunciado")}
    peso = {y["id"]: y["peso"] for e in cad.es if e.tipo == "paso" for y in e.c["aportes"]}
    dentro, apartados = [i for i in paso_de if peso.get(i)], [i for i in paso_de if peso.get(i) == 0]
    fuera = {i: (*q, como.get(i, "no se sabe")) for i, q in paso_de.items() if i not in peso}
    al_final = {i for i, q in fuera.items() if f"va por el {cad.paso}" in q[2]}
    del_apagon = [q for i, q in fuera.items() if i not in al_final and q[1] <= relevos[0].c["paso"]]
    lentos = [q for i, q in fuera.items() if i not in al_final and q[1] > relevos[0].c["paso"]]
    x.nota("el apagón no hace perder ningún aporte de los que siguieron vivos", not del_apagon and paso_de,
           f"hicieron {len(paso_de)}: {len(dentro)} están en el modelo, {f'{len(apartados)} se apartaron por salirse de lo normal, ' if apartados else ''}{len(al_final)} llegaron con la carrera ya acabada "
           f"y {len(lentos)} tarde por ir despacio, después del relevo; "
           f"{sum(l['que'] == 'otra vez' for _, l in ls)} se mandaron otra vez a la mesa nueva" + (f". PERDIDOS POR EL APAGÓN: {del_apagon}" if del_apagon else "") + (f". Tarde: {lentos}" if lentos else ""))
    ids = [y["id"] for e in cad.es if e.tipo == "paso" for y in e.c["aportes"]]
    x.nota("ninguno cuenta dos veces", len(ids) == len(set(ids)), f"{len(ids)} aportes")
    nuevo = next(q for q, n in quien.items() if n == "nuevo")
    esperaron = [y for e in cad.es if e.tipo == "paso" for y in e.c["espera"] if y["cuenta"] == nuevo]
    entro = next((e.c["paso"] for e in cad.es if e.tipo == "paso" for y in e.c["aportes"] if y["cuenta"] == nuevo and y["peso"]), None)
    repaso = next((quien[l["por"]] for l in map(json.loads, r["repasos"].splitlines()) if l["de"] == nuevo and l["bien"]), "nadie")
    x.nota("el equipo nuevo entra sin invitación, y lo primero suyo espera a que otro lo rehaga", entro is not None and esperaron and repaso != "nadie",
           f"lo rehízo {repaso} y pesa desde el paso {entro}; en total, {cad.cuentas.get(nuevo, {}).get('aportes', 0)} aportes")
    eva, dice = next(q for q, n in quien.items() if n == "eva"), x.contado["eva"]
    fases, ultima = {y["fase"] for y in dice if y["t"] == "fase"}, next(y for y in reversed(dice) if y["t"] == "cuenta")
    x.nota("eva trabaja sin tener su clave, y cuenta cómo va", {"buscando", "bajando", "preparando", "escribiendo", "aprendiendo", "repasando"} <= fases and ultima["huella"] == cad.huella
           and (ultima["paso"], ultima["aportes"], ultima["repasos"]) == (cad.paso, cad.cuentas[eva]["aportes"], cad.cuentas[eva]["repasos"]),
           f"{len(dice)} avisos; acaba con {ultima['dentro']} aportes dentro de {ultima['aportes']}, {ultima['repasos']} repasos y {ultima['fichas']} fichas")
    if vuelve:
        vieja = (d / "nuestra.txt").read_text(encoding="utf-8")
        x.nota("nuestra mesa, al volver, sigue a la nueva y no manda", "RELEVO: manda" in vieja and cads["nuestra"].manda != cad.conf["relevo"]["primera"])
    x.nota(f"los registros son iguales en {cuantas}", all(rs[n] == r for n in ns), f"{len(r['diario'])} líneas de diario, {len(r['repasos'].splitlines())} repasos, {len(r['respuestas'])} ficheros de respuestas")
    sin = registros_mod.comprobar(d / "m-luis", vocabulario=d / "base", corrector="diminuto:corregir_a_suertes")
    x.nota("cualquiera comprueba la carrera sin los gradientes, y todas las notas son las que tocan", sin["ultimo"] == cad.ultimo and not sin["malas"] and sin["notas"],
           f"{sin['apuntes']} apuntes, {sin['aportes']} aportes, {sin['notas']} notas")
    x.nota("ninguna mesa se queja de otra", not any((d / n / "quejas.jsonl").exists() for n in ns))
    ps = premios([d / n for n in ns])
    if ps is None:
        print("  --    los premios no se han calculado: falta la rama `premios` (variable PREMIOS)", flush=True)
    else:
        x.nota(f"el calculador de premios da la misma raíz con los registros de cualquiera de {cuantas}", len({q["raiz"] for q in ps}) == 1 and ps[0]["unidades"],
               f"{ps[0]['raiz'][:18]}…; cobran {', '.join(f'{quien[c]} {u}' for c, u in sorted(ps[0]['unidades'].items(), key=lambda z: -z[1]))}")
    return cad


if __name__ == "__main__":
    sys.exit(main())
