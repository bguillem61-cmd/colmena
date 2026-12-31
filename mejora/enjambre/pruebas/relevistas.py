"""Para probar las carreras abiertas en un solo proceso: mesas de verdad que escuchan en este ordenador y equipos que inventan sus gradientes. Solo para pruebas."""

import hashlib
import itertools
import json
import os
import threading
import time
from types import SimpleNamespace

import numpy as np

import test_mesa as tm
from enjambre import cadena as ca
from enjambre import cuentas as cu
from enjambre import equipo as eq
from enjambre import equipo_cuenta as ec
from enjambre import mesa as ms
from enjambre import registros as rg
from enjambre import relevo as rl
from entrenar import formatos as fo

rl.POCO = 0  # que lo que pase en una prueba no dependa del disco que le quede a este ordenador
RAPIDO = {"azar": "falso:pruebas:0.2", "calla": 1.0, "turno": 1.0, "espera_larga": 6.0, "local": "si", "por_red": 99, "nuevas": 8, "margen": 0.0, "joven": 0}


def crear(d, relevo=None, anadido="", **aj):
    """Una carrera abierta minúscula. Devuelve su carpeta y la cuenta de la mesa que empieza."""
    cuenta = cu.Cuenta.nueva()
    fo.guardar_json(d / "man.json", {"modelo": {"origen": "solo-pruebas"}})
    fo.guardar_jsonl(d / "banco.jsonl", [{"id": f"solo-pruebas/{i}", "enunciado": f"{i}+1="} for i in range(10)])
    fo.guardar_jsonl(d / "lista.jsonl", [{"e": f"solo-pruebas/{i}"} for i in range(8)])
    ms.crear(d / "m0", tm.CONF, d / "man.json", [d / "banco.jsonl"], d / "lista.jsonl", "ab" * 32, relevo=ca.AJUSTES | RAPIDO | {"primera": cuenta.dir, "desde": int(time.time() * 1000)} | (relevo or {}),
             anadido=anadido, **{"segundos": 0.5, "huecos": 200, "ejercicios_base": 4, "lr": 1e-3, "subida": 3, "repetir": "si", "respuestas": 2, "max_fichas": 8, "guardar": "si", "silencio": 3.0, "atraso": 6} | aj)
    return d / "m0", cuenta


def repasar_todo(cad, claves=None):
    """Para escribir apuntes a mano: (la cadena con los sorteos que ya han salido y todos los repasos hechos y buenos, los azares, los repasos)."""
    d, azar = cad.al_dia()
    rs = []
    while x := next(((i, q) for i, j in d.juicios.items() for q in j["orden"] or () if d.puede_repasar(i, q)), None):
        i, k = cu.sha(" ".join(x).encode()), (claves or {}).get(x[1])
        rs.append({"id": i, "de": x[0], "por": x[1], "paso": cad.paso, "f": k.firmar(cad.lo_firmado(i, cad.paso, "repaso")) if k else "0x", "bien": True, "coseno": 1.0, "cambiadas": 0.0, "notas_iguales": 1.0, "razon": 1.0})
        d.votar_repaso(rs[-1])
    return d, azar, rs


class Puesta:
    """Una mesa abierta escuchando. `apagar` la deja como si se hubiera ido la luz: no se despide ni guarda nada. `url`: la dirección que anuncia, si no es la suya."""

    def __init__(self, carpeta, cuenta=None, de=(), puerto=0, clase=rl.MesaRelevo, url=""):
        self.cuenta = cuenta or cu.Cuenta.nueva()
        if not (carpeta / "mesa.json").exists():
            rl.bajar_carrera(list(de), carpeta)
        self.mesa = clase(carpeta, self.cuenta, "", de)
        for n in itertools.count():
            try:
                self.web = ms.servidor(self.mesa, puerto, (3000, 60.0))
                break
            except OSError:  # el puerto de antes: mientras estaba cerrada lo puede haber cogido cualquier conexión de salida de este ordenador
                if not puerto or n > 100:
                    raise
                time.sleep(0.2)
        self.puerto = self.web.server_port
        self.url = f"http://127.0.0.1:{self.puerto}"
        self.mesa.url = url or self.url
        threading.Thread(target=self.web.serve_forever, args=(0.02,), daemon=True).start()

    def apagar(self, copiada_en=()):
        """`copiada_en`: en un momento en que alguna de esas ya tiene lo último que ha cerrado. Lo que se haga con un paso que no ha copiado nadie se pierde con ella, y eso no es un fallo."""
        def ya():
            with self.mesa.ojo:
                if si := any(self.mesa.cad.ultimo in x.mesa.cad.sitios for x in copiada_en):
                    self.mesa.apagar()
                return si
        if copiada_en:
            hasta(ya, "que otra tenga lo último", 60)
        self.mesa.apagar()
        self.web.shutdown()
        self.web.server_close()


def corregir(_ejercicio, texto):
    """El corrector de estas pruebas: vale la primera respuesta de cada ejercicio, que es la que lleva la ficha 0 en tercer lugar."""
    bien = len(texto) == 4 and texto[2] == chr(0xE000)
    return SimpleNamespace(robusta=bien, limpia=True)


def corregir_roto(_ejercicio, _texto):
    """Como si al corrector le faltara algo y no lo dijera: nada está bien."""
    return SimpleNamespace(robusta=False, limpia=True)


def vocabulario(f):
    """Una letra por ficha, también para los huecos que se coge cada cual, que van de 32768 en adelante."""
    f.write_text(json.dumps({"model": {"vocab": {chr((0xE000 if i < 6000 else 0x10000) + i): i for i in range(1 << 16)}}, "decoder": {"type": "Fuse"}, "added_tokens": []}))


def amb(*rutas) -> dict:
    return os.environ | {"PYTHONPATH": os.pathsep.join(map(str, rutas)), "PYTHONDONTWRITEBYTECODE": "1"}


class TallerFalso:
    """En vez de un modelo, una cuenta: el gradiente sale del hueco y del añadido. Otro equipo que lo rehaga llega a lo mismo, salvo un poco de ruido."""
    llena = 2

    def __init__(self, conf, tarda=0.1, ruido=0.0, mentira=0.0, notas_falsas=False):
        self.a, self.n, self.tarda, self.ruido, self.mentira = conf["ajustes"], sum(a * b for a, b in conf["formas"].values()), tarda, ruido, mentira
        self.dice, self.notas = [0, 1] if notas_falsas else [1, 0], rg.Notas(conf, {f"solo-pruebas/{i}": {} for i in range(conf["ejercicios"])}, None, None)

    def poner(self, x):
        self.x = x

    def _g(self, cab, azar=0):
        g = np.zeros(self.n, np.float32)
        for h in cab["huecos"]:
            g += np.random.default_rng([cab["paso"], h["j"], h["i"]]).normal(0.05, 1, self.n).astype(np.float32)
        g += 0.1 * self.x + self.ruido * np.random.default_rng([azar, id(self) % 9973]).normal(size=self.n).astype(np.float32)
        return g

    def resolver(self, paso, huecos):
        time.sleep(self.tarda)
        cab = {"paso": paso, "huecos": huecos}
        rs = [{"e": self.notas.ejercicio(h["i"]), "r": [{"f": [paso % 1000, h["j"], a, 7], "x": "eog"} for a in range(2)], "n": self.dice} for h in huecos]
        g = self._g(cab)
        if self.mentira:
            g = np.random.default_rng(paso).normal(0, self.mentira, self.n).astype(np.float32)
        k = len(huecos)
        return cab | {"grupos": k, "posiciones": 8 * k, "leidas": 10 * k, "escritas": 8 * k, "hechas": 2 * k, "bien": k, "cortadas": 0, "cambiadas": 0.0, "kl": 0.0,
                      "seg_escribir": self.tarda / 2, "seg_aprender": self.tarda / 2, "respuestas": rs}, g

    def repasar(self, cab):
        time.sleep(self.tarda / 2)
        return {"cambiadas": 0.0, "notas_iguales": 1.0}, self._g(cab, 1)


class Equipo(threading.Thread):
    """Un equipo entero en un hilo, con todo lo suyo de verdad menos el modelo. `matar` lo para como si se fuera la luz."""

    def __init__(self, urls, carpeta, cuenta=None, clase=ec.EquipoCuenta, desde="", fio=(), **taller):
        super().__init__(daemon=True)
        self.cuenta, self.dicho = cuenta or cu.Cuenta.nueva(), []
        carpeta.mkdir(parents=True, exist_ok=True)
        self.linea = ec.LineaCuenta(list(urls), self.cuenta, 30.0, carpeta, fio, desde)
        conf = self.linea.json("GET", "/config")
        self.e = clase(self.linea, conf, TallerFalso(conf, **taller), 2, 4, lambda t: self.dicho.append((round(time.time() % 1000, 2), t)))
        self.resultado = None

    def run(self):
        try:
            self.resultado = self.e.trabajar()
        except SystemExit as x:
            self.resultado = {"sale": str(x)}

    def matar(self):
        self.e.parar.set()
        self.linea.guia.mesas.por, self.linea.guia.mesas.sueltas, self.linea.paciencia = {}, [], 0.0
        self.linea.guia.urls, self.linea.guia.mesas.urls = lambda: [], lambda *_: []

    @property
    def cad(self):
        return self.linea.guia.cad


def hasta(f, que, plazo=30.0):
    """Espera a que pase algo. El plazo va con lo que tarda la máquina: se cuentan las vueltas de aquí, que con pocos procesadores, o cargados, tardan más que los 0,03 s que piden. Todas las mesas y
    los equipos van en este mismo proceso, y a ellos les pasa igual. Deja en `hasta.tardo` lo que ha tardado, contado así."""
    t, hasta.tardo = time.monotonic(), 0.0
    while not (r := f()):
        assert hasta.tardo < plazo and time.monotonic() - t < 6 * plazo, f"no llega: {que} ({time.monotonic() - t:.0f} s)"
        time.sleep(0.03)
        hasta.tardo += 0.03
    return r


def acaban(es, plazo=90.0) -> None:
    """Que acaben esos equipos, con el plazo de `hasta`."""
    hasta(lambda: not any(e.is_alive() for e in es), "que acaben los equipos", plazo)


def en_disco(carpeta) -> dict:
    """Lo que hace falta para calcular los premios y lo que dice la cadena, de una carpeta: tiene que ser igual en todas las mesas."""
    ls = lambda n: (carpeta / f"{n}.jsonl").read_text() if (carpeta / f"{n}.jsonl").exists() else ""
    fuera = {n: q["fuera"] for n, q in json.loads((carpeta / "estado.json").read_text())["equipos"].items() if q["fuera"]}
    diario = [{k: v for k, v in json.loads(l).items() if k != "mesa"} for l in ls("diario").splitlines()]
    return {"historia": ls("historia"), "repasos": ls("repasos"), "apuntes": ls("apuntes"), "fuera": fuera, "diario": diario,
            "respuestas": {f.name: hashlib.sha256(f.read_bytes()).hexdigest() for f in sorted((carpeta / "respuestas").glob("*.json"))}}
