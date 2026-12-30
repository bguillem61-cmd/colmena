"""La mesa: guarda el añadido, reparte huecos, junta lo que mandan los equipos y da los pasos. Solo biblioteca estándar y numpy.

Un paso se cierra por reloj, con lo que haya llegado, y nadie espera a nadie. Un equipo puede entregar un poco tarde: lo que
calculó con un añadido de hace uno, dos o tres pasos sigue valiendo, porque en ese rato apenas ha cambiado. Así una tarjeta no
se para nunca y uno lento también aporta. Cada paso deja una huella: todos los equipos tienen el mismo añadido o lo notan.

De quien miente se protege así:
- todo lo que aporta va firmado con la clave del equipo;
- un aporte más grande de lo normal se recorta a tres veces la mediana; si pasa de seis y hay tres equipos o más, no cuenta. En los
  dos casos, otro equipo lo repasa;
- con tres equipos o más, ninguno pesa más de la mitad de un paso;
- uno de cada diez aportes, sin avisar, lo rehace otro equipo a partir de las respuestas entregadas. Si no coincide, un tercero
  desempata, y el que falla queda fuera;
- lo que aportó quien queda fuera se deshace: la mesa vuelve a dar todos los pasos sin sus aportes, y los demás reciben el añadido
  limpio como un cambio más.

    python -m enjambre.mesa crear --carpeta E --config BASE/config.json --manifiesto M --banco bolsa.jsonl --azar <64 hex> --minutos 60
    ENJAMBRE_INVITACION=… python -m enjambre.mesa servir --carpeta E --puerto 8080
"""

from __future__ import annotations

import argparse
import hashlib
import json
import math
import random
import threading
import time
from collections import deque
from pathlib import Path

import numpy as np

from entrenar import filtro, modelos
from entrenar import formatos as fo

from . import paquetes as pq
from . import ventana
from .ventana import No

AJUSTES = {
    # Método: lo mismo que entrenar/grpo.py. La tasa sube en `subida` pasos y baja en coseno hasta el final fijado, por reloj
    # (`minutos`) o por pasos (`pasos`); sin final fijado se queda igual.
    "objetivos": "todo", "r": 16, "lr": 2e-5, "subida": 3, "pasos": 0, "kl": 0.04, "kl_cada": 4, "recorte": 1.0, "respuestas": 8, "max_fichas": 1024,
    # La tasa es para un paso de 16 ejercicios (128 respuestas). Con k veces más se multiplica por raíz(k), hasta el cuádruple.
    "ejercicios_base": 16, "k_max": 16.0,
    # Reloj: segundos por paso (0: se cierra al acabar `huecos`), huecos que se reparten como mucho en un paso, y cuánto dura todo.
    "segundos": 60.0, "huecos": 1024, "minutos": 0.0, "pasos_max": 0,
    # Se empieza cuando hay tantos equipos listos. Si a los `espera_equipos` minutos de estarlo el primero falta alguno, se empieza sin él.
    "equipos_al_empezar": 1, "espera_equipos": 12.0,
    # Con «no», al acabarse los ejercicios se acaba la carrera: practicar dos veces lo mismo es aprendérselo de memoria.
    "repetir": "no",
    # Pasos de retraso con los que un aporte todavía vale; segundos sin noticias para dar a un equipo por caído; y lo que se
    # espera un hueco repartido antes de dárselo a otro aunque su equipo siga vivo.
    "atraso": 3, "silencio": 30.0, "plazo": 300.0,
    "bits_subida": 8, "bits_bajada": 8,
    # Los últimos ejercicios de la bolsa no se practican nunca: quedan en apartados.jsonl para mirar cómo va sin gastar ningún examen.
    "apartar": 800,
    "se_sale": 3.0, "repasar": 0.1, "coseno_min": 0.95, "cambiadas_max": 0.08, "deshacer": "si", "copia_cada": 15,
}


def crear(carpeta, config: dict, man_ruta, banco, lista, azar: str, nombre="", carreras=(), extras=None, **ajustes) -> dict:
    """Escribe la carpeta de la mesa: ajustes, ejercicios y el añadido de partida. Después nada de esto cambia.

    `carreras`: los nombres de todas las que se van a hacer en esta dirección, por orden (turnos.py). `extras`: {equipo: opciones} solo para esta.
    """
    c = Path(carpeta)
    if (c / "mesa.json").exists():
        raise SystemExit(f"{c} ya tiene una mesa")
    a = AJUSTES | ajustes
    if sobran := set(ajustes) - set(AJUSTES):
        raise SystemExit(f"ajustes que no existen: {sorted(sobran)}")
    if len(bytes.fromhex(azar)) != 32:
        raise SystemExit("el azar tiene que ser de 64 cifras hexadecimales")
    todos = fo.leer_banco(banco)
    if lista:
        ids = sorted({x["e"] for x in fo.leer_jsonl(lista)})
    else:  # toda la bolsa menos los apartados y lo que parezca llevar datos de alguien
        comunes = filtro.palabras_comunes(x["enunciado"] for x in todos.values())
        valen = [e for e, x in todos.items() if not filtro.motivo(x, comunes)]
        ids, aparte = sorted(valen[:len(valen) - a["apartar"]]), valen[len(valen) - a["apartar"]:]
        if not ids:
            raise SystemExit("la bolsa no llega ni para los apartados")
        fo.guardar_jsonl(c / "apartados.jsonl", [todos[e] for e in aparte])
    fo.guardar(c / "manifiesto.json", Path(man_ruta).read_text(encoding="utf-8"))
    fo.guardar_jsonl(c / "banco.jsonl", [todos[e] for e in ids])
    man = json.loads((c / "manifiesto.json").read_text(encoding="utf-8"))
    formas = {n: list(f) for n, f in modelos.tensores_peft(config, a["objetivos"], a["r"]).items()}
    conf = {"ajustes": a, "azar": azar, "formas": formas, "manifiesto": fo.sha_fichero(c / "manifiesto.json"), "banco": fo.sha_fichero(c / "banco.jsonl"),
            "ejercicios": len(ids), "origen": man["modelo"]["origen"], "nombre": nombre, "carreras": list(carreras), "extras": extras or {}}
    conf["id"] = hashlib.sha256(fo.linea(conf).encode()).hexdigest()[:12]
    fo.guardar_json(c / "mesa.json", conf)
    return conf


class Mesa(ventana.Carpeta):
    def __init__(self, carpeta, invitacion: str, publica=None):
        super().__init__(carpeta, invitacion, publica)
        self.paquetes = ""
        self.conf = json.loads((self.dir / "mesa.json").read_text())
        self.a, self.formas = self.conf["ajustes"], {n: tuple(f) for n, f in self.conf["formas"].items()}
        self.n = pq.tamano(self.formas)
        self.ojo = threading.Condition()
        self.equipos: dict[str, dict] = {}
        self.cambios: dict[int, bytes] = {}
        self.viejos: dict[int, tuple[np.ndarray, str]] = {}
        self.repartidos: dict[int, dict[int, dict]] = {}
        self.repasos: list[dict] = []
        self.normas: deque = deque(maxlen=32)
        self.aportes: list[dict] = []
        self.fin, self.agotados, self.usados, self.numero, self.callados, self.primero = False, False, 0.0, 0, set(), None
        for d in ("aportes", "respuestas", "copias"):
            (self.dir / d).mkdir(exist_ok=True)
        e = self.dir / "estado.json"
        if e.exists():
            s = json.loads(e.read_text())
            self.paso, self.base, self.usados, self.fin = s["paso"], s["base"], s["usados"], s["fin"]
            self.x, self.pub, m, v = (np.load(self.dir / f"{s['archivo']}-{k}.npy") for k in ("x", "pub", "m", "v"))
            self.opt = pq.Adam(self.n)
            self.opt.m, self.opt.v, self.opt.p1, self.opt.p2 = m, v, s["p1"], s["p2"]
            self.normas.extend(s["normas"])
            self.equipos = {n: q | {"visto": -1e9} for n, q in s["equipos"].items()}
            if pq.huella(self.pub) != s["huella"]:
                raise SystemExit("el estado guardado está estropeado")
        else:
            self.paso, self.base = 0, 0
            self.x = pq.plano_inicial(self.formas, bytes.fromhex(self.conf["azar"]))
            self.pub, self.opt = self.x.copy(), pq.Adam(self.n)
        h = self.dir / "historia.jsonl"  # con qué se dio cada paso, por si hay que repetirlos sin alguien
        self.historia = list(fo.leer_jsonl(h))[:self.paso] if h.exists() else []
        self.abierto, self.viejos[self.paso] = None, (self.pub, pq.huella(self.pub))
        self.repartidos[self.paso] = {}
        if (self.dir / "repartos.jsonl").exists():  # si se apagó, lo que estaba repartido sigue siendo de quien lo tenía
            for x in fo.leer_jsonl(self.dir / "repartos.jsonl"):
                if self.paso - self.a["atraso"] <= x["paso"] <= self.paso:
                    self.repartidos.setdefault(x["paso"], {}).update({j: {"equipo": x["equipo"], "hecho": False, "desde": time.monotonic()} for j in x["js"]})
        for f in sorted((self.dir / "aportes").glob(f"{self.paso:06d}-*.sobre")):  # lo que ya había llegado de este paso antes de apagarse
            cab, carga = pq.abrir_sobre(f.read_bytes())
            self.aportes.append(self._medir(cab, carga, f.name))
            for h in cab["huecos"]:
                self.repartidos.setdefault(cab["paso"], {})[h["j"]] = {"equipo": cab["equipo"], "hecho": True, "desde": 0.0}
        if self.paso or self.repartidos[self.paso]:  # ya había empezado: el reloj sigue
            self.abierto = time.monotonic()
        if not e.exists():
            self._guardar()

    # --- Quién está ---

    def _equipo(self, nombre: str) -> dict:
        nuevo = nombre not in self.equipos
        q = self.equipos.setdefault(nombre, {"visto": 0.0, "huecos": 0, "fichas": 0, "aportes": 0, "tarde": 0, "repasos": 0, "fuera": ""})
        if q["fuera"]:
            raise No(403, f"equipo fuera: {q['fuera']}")
        q["visto"] = time.monotonic()
        if nuevo or nombre in self.callados:
            self.callados.discard(nombre)
            self._suceso("entra" if nuevo else "vuelve", nombre)
        return q

    def _suceso(self, que: str, nombre: str, **mas) -> None:
        """Todo lo que pasa, con su hora: de aquí sale después si algo se paró, quién aportó y cuándo (hechos.py)."""
        ya = self.usados + (time.monotonic() - self.abierto if self.abierto else 0.0)
        with open(self.dir / "sucesos.jsonl", "a", encoding="utf-8") as f:
            f.write(fo.linea({"hora": round(time.time(), 2), "reloj": round(ya, 1), "paso": self.paso, "que": que, "equipo": nombre} | mas) + "\n")
        if que != "aporte":
            print(f"{nombre}: {que}{' ' + str(mas) if mas else ''} (minuto {ya / 60:.1f})", flush=True)

    def vivos(self) -> list[str]:
        t = time.monotonic() - self.a["silencio"]
        return sorted(n for n, q in self.equipos.items() if not q["fuera"] and q["visto"] > t)

    # --- Repartir ---

    def pedir_huecos(self, nombre: str, cuantos: int) -> dict:
        with self.ojo:
            q = self._equipo(nombre)
            if not q.get("listo"):
                q["listo"] = True
                self._suceso("listo", nombre)
            if self.fin:
                return {"fin": True, "paso": self.paso, "huecos": [], "repaso": None}
            if self.abierto is None:
                listos = sum(bool(x.get("listo")) for n, x in self.equipos.items() if n in self.vivos())
                self.primero = self.primero or time.monotonic()
                if listos < self.a["equipos_al_empezar"] and time.monotonic() - self.primero < 60 * self.a["espera_equipos"]:
                    return {"fin": False, "paso": self.paso, "huecos": [], "repaso": None, "esperando": self.a["equipos_al_empezar"] - listos} | self._huella()
                self.abierto = time.monotonic()
                self._suceso("empieza", nombre, equipos=listos)
            ya, vivos, dados = self.repartidos[self.paso], set(self.vivos()), []
            ahora, cuantos = time.monotonic(), max(0, min(cuantos, 256))
            libres = [j for j, h in sorted(ya.items()) if not h["hecho"] and (h["equipo"] not in vivos or ahora - h["desde"] > self.a["plazo"])]
            quedan = self.a["huecos"] if self.a["repetir"] == "si" else min(self.a["huecos"], self.conf["ejercicios"] - self.base)
            libres += range(len(ya), min(quedan, len(ya) + max(0, cuantos - len(libres))))
            for j in libres[:cuantos]:
                ya[j] = {"equipo": nombre, "hecho": False, "desde": ahora}
                dados.append({"j": j, "i": self.base + j})
            if dados:
                with open(self.dir / "repartos.jsonl", "a", encoding="utf-8") as f:
                    f.write(fo.linea({"paso": self.paso, "base": self.base, "equipo": nombre, "js": [h["j"] for h in dados]}) + "\n")
            return {"fin": False, "paso": self.paso, "huecos": dados, "repaso": self._repaso_para(nombre)} | self._huella()

    def _huella(self) -> dict:
        return {"huella": self.viejos[self.paso][1]}

    # --- Recibir ---

    def _medir(self, cab: dict, carga: bytes, archivo: str) -> dict:
        g = pq.desempaquetar(carga, self.n, self.a["bits_subida"]) if carga else None
        norma = float(np.sqrt(np.dot(g.astype(np.float64), g))) if g is not None else 0.0
        return {"cab": cab, "g": g, "norma": norma, "archivo": archivo, "vale": True, "raro": False}

    def aportar(self, nombre: str, cab: dict, carga: bytes) -> dict:
        p, js = cab["paso"], [h["j"] for h in cab["huecos"]]
        bien = isinstance(p, int) and js and len(set(js)) == len(js) and all(isinstance(cab[k], int) and cab[k] >= 0 for k in ("posiciones", "escritas"))
        if not bien or cab["posiciones"] > self.a["respuestas"] * (self.a["max_fichas"] + 1) * len(js) or bool(cab["posiciones"]) != bool(carga):
            raise No(400, "aporte mal hecho")
        try:
            x = self._medir(cab | {"equipo": nombre}, carga, "")
        except ValueError as e:
            raise No(400, str(e)) from e
        with self.ojo:
            q, suyos = self._equipo(nombre), self.repartidos.get(p)
            if self.fin or suyos is None or p < self.paso - self.a["atraso"]:
                q["tarde"] += 1
                self._suceso("tarde", nombre, de=p, huecos=len(js))
                raise No(409, f"tarde: era del paso {p} y va por el {self.paso}")
            if any(suyos.get(j, {}).get("equipo") != nombre or suyos[j]["hecho"] for j in js):
                raise No(409, "esos huecos no son tuyos o ya están hechos")
            self.numero += 1
            x["archivo"] = f"{self.paso:06d}-{nombre}-{int(time.time() * 1000):013d}{self.numero % 1000:03d}.sobre"
            x["cab"]["llega_en"] = self.paso
            (self.dir / "aportes" / x["archivo"]).write_bytes(pq.sobre(x["cab"], carga))
            for j in js:
                suyos[j]["hecho"] = True
            q["huecos"], q["fichas"], q["aportes"] = q["huecos"] + len(js), q["fichas"] + cab["escritas"], q["aportes"] + 1
            self.aportes.append(x)
            self._suceso("aporte", nombre, de=p, huecos=len(js), escritas=cab["escritas"])
            self._cerrar_si_toca()
            return {"paso": self.paso, "bien": True}

    # --- Cerrar el paso ---

    def _cerrar_si_toca(self) -> None:
        if self.fin or self.abierto is None:
            return
        t, a = time.monotonic() - self.abierto, self.a
        hechos, acaba = sum(h["hecho"] for h in self.repartidos[self.paso].values()), bool(a["minutos"]) and self.usados + t >= 60 * a["minutos"]
        if not acaba and self._agotados():
            print("se han acabado los ejercicios", flush=True)
            acaba = self.agotados = True
        if self.aportes and ((a["segundos"] and t >= a["segundos"]) or hechos >= a["huecos"] or acaba):
            self._cerrar(t)
        elif acaba:  # se ha acabado el tiempo sin que llegue nada más
            self.fin, self.usados = True, self.usados + t
            self._guardar()
            self.ojo.notify_all()

    def _agotados(self) -> bool:
        """No quedan ejercicios sin repartir ni nadie en marcha con alguno pendiente."""
        if self.a["repetir"] == "si" or self.base + len(self.repartidos[self.paso]) < self.conf["ejercicios"]:
            return False
        vivos = set(self.vivos())
        return not any(not h["hecho"] and h["equipo"] in vivos for hs in self.repartidos.values() for h in hs.values())

    def _sumar(self, xs: list[tuple[np.ndarray, float, float, int]]) -> tuple[np.ndarray | None, float]:
        """Media por posición de unos gradientes. De cada uno: (gradiente, lo que pesa su equipo, por cuánto se multiplica, posiciones)."""
        suma, n = None, 0.0
        for g, w, v, posiciones in xs:
            g = g if v == 1 else g * np.float32(v)
            suma, n = g.copy() if suma is None else np.add(suma, g, out=suma), n + w * posiciones
        return (suma / np.float32(n) if n else None), n

    def _avanzar(self, x: np.ndarray, opt: pq.Adam, g: np.ndarray | None, ejercicios: int, lr: float) -> tuple[np.ndarray, float, float]:
        """Un paso del optimizador. Devuelve el añadido nuevo, la norma del gradiente y k."""
        k = min(self.a["k_max"], ejercicios / self.a["ejercicios_base"])
        if g is None or not k:
            return x, 0.0, k
        norma = float(np.sqrt(np.dot(g.astype(np.float64), g)))
        return opt.paso(x, g * np.float32(min(1.0, self.a["recorte"] / (norma + 1e-6))), lr, k), norma, k

    def _deshacer(self, quien: str) -> None:
        """Vuelve a dar todos los pasos sin nada de lo que aportó `quien`. Lo publicado no cambia: el siguiente cambio lleva a todos al limpio."""
        t0, x, opt = time.monotonic(), pq.plano_inicial(self.formas, bytes.fromhex(self.conf["azar"])), pq.Adam(self.n)
        estaban = self.vivos()
        for h in self.historia:
            xs, ejercicios = [], 0
            for f, w, v in h["aportes"]:
                if f.split("-")[1] != quien:
                    cab, carga = pq.abrir_sobre((self.dir / "aportes" / f).read_bytes())
                    ejercicios += len(cab["huecos"])
                    if carga:
                        xs.append((pq.desempaquetar(carga, self.n, self.a["bits_subida"]), w, v, cab["posiciones"]))
            x = self._avanzar(x, opt, self._sumar(xs)[0], ejercicios, h["lr"])[0]
        self.x, self.opt = x, opt
        for n in estaban:  # mientras tanto nadie ha podido decir que sigue ahí
            self.equipos[n]["visto"] = time.monotonic()
        self._suceso("deshecho", quien, pasos=len(self.historia), segundos=round(time.monotonic() - t0, 1))

    def _juntar(self) -> tuple[np.ndarray | None, int, int, list]:
        """Suma de lo que vale, posiciones y ejercicios. Aparta lo que se sale y limita lo que pesa cada equipo."""
        con = [x for x in self.aportes if x["g"] is not None]
        por = lambda x: x["norma"] / math.sqrt(max(1, x["cab"]["grupos"]))
        mediana = float(np.median([*self.normas, *map(por, con)])) if con else 0.0
        cuantos = len(self.vivos())  # uno solo no tiene de quién protegerse, y entre dos no se sabe quién es el raro: solo se recorta
        tope = self.a["se_sale"] * mediana if cuantos > 1 else 0.0
        for x in con:
            if por(x) > tope > 0:
                x["raro"], x["vale"] = True, por(x) <= 2 * tope or cuantos < 3
        buenos = [x for x in con if x["vale"]]
        self.normas.extend(map(por, buenos))
        pesos, total = {}, sum(x["cab"]["posiciones"] for x in buenos)
        for x in buenos:
            pesos[x["cab"]["equipo"]] = pesos.get(x["cab"]["equipo"], 0) + x["cab"]["posiciones"]
        mayor = max(pesos, key=pesos.get, default=None)
        baja = {mayor: (total - pesos[mayor]) / pesos[mayor]} if len(pesos) >= 3 and pesos[mayor] > total / 2 else {}
        xs, usados = [], [[x["archivo"], 1.0, 1.0] for x in self.aportes if x["g"] is None]
        for x in sorted(buenos, key=lambda x: x["archivo"]):
            w = baja.get(x["cab"]["equipo"], 1.0)
            v = w * (tope / por(x) if x["raro"] else 1.0)
            xs.append((x["g"], w, v, x["cab"]["posiciones"]))
            usados.append([x["archivo"], w, v])
        g, n = self._sumar(xs)
        return g, int(round(n)), sum(len(x["cab"]["huecos"]) for x in self.aportes if x["vale"]), usados

    def _cerrar(self, t: float) -> None:
        a, t0 = self.a, time.monotonic()
        g, posiciones, ejercicios, usados = self._juntar()
        lr = pq.ritmo(self.paso, self.usados, a)
        self.x, norma, k = self._avanzar(self.x, self.opt, g, ejercicios, lr)
        self.historia.append({"lr": lr, "aportes": usados})
        with open(self.dir / "historia.jsonl", "a", encoding="utf-8") as f:
            f.write(fo.linea(self.historia[-1]) + "\n")
        cambio = pq.empaquetar(self.x if a["bits_bajada"] == 32 else self.x - self.pub, a["bits_bajada"])
        d = pq.desempaquetar(cambio, self.n, a["bits_bajada"])
        self.pub = d if a["bits_bajada"] == 32 else self.pub + d
        for x in self.aportes:
            self._quiza_repasar(x)
        suma = lambda c: sum(x["cab"].get(c, 0) for x in self.aportes)
        hechas = max(1, suma("hechas"))
        self.usados += t
        linea = {
            "paso": self.paso, "segundos": round(t, 2), "usados": round(self.usados, 1), "ejercicios": ejercicios, "grupos": suma("grupos"), "posiciones": posiciones,
            "k": round(k, 4), "lr": lr, "norma": norma, "aciertos": round(suma("bien") / hechas, 4), "cortadas": round(suma("cortadas") / hechas, 4),
            "escritas": suma("escritas"), "equipos": {}, "apartados": [x["archivo"] for x in self.aportes if not x["vale"]],
            "recortados": [x["archivo"] for x in self.aportes if x["raro"] and x["vale"]]}
        for x in self.aportes:
            q = linea["equipos"].setdefault(x["cab"]["equipo"], {"ejercicios": 0, "escritas": 0, "posiciones": 0, "atraso": 0, "subidos": 0})
            c = x["cab"]
            for n, v in (("ejercicios", len(c["huecos"])), ("escritas", c["escritas"]), ("posiciones", c["posiciones"]), ("subidos", c.get("bytes", 0))):
                q[n] += v
            q["atraso"] = max(q["atraso"], self.paso - c["paso"])
        self.base += len(self.repartidos[self.paso])
        self.cambios[self.paso] = cambio
        self.paso, self.aportes = self.paso + 1, []
        self.viejos[self.paso], self.repartidos[self.paso] = (self.pub, pq.huella(self.pub)), {}
        for d in (self.cambios, self.viejos, self.repartidos):
            for p in [p for p in d if p < self.paso - a["atraso"] - 1]:
                del d[p]
        self.fin = bool((a["minutos"] and self.usados >= 60 * a["minutos"]) or (a["pasos_max"] and self.paso >= a["pasos_max"]) or self.agotados)
        self._quitar_gradientes()
        linea |= {"huella": self.viejos[self.paso][1], "mesa": round(time.monotonic() - t0, 2)}
        self._guardar()
        with open(self.dir / "diario.jsonl", "a", encoding="utf-8") as f:
            f.write(fo.linea(linea) + "\n")
        if self.fin or self.paso % a["copia_cada"] == 0:
            pq.guardar_copia(self.pub, self.formas, self.dir / "copias" / f"paso-{self.paso:05d}" / "anadido", self.conf["origen"], a["r"], 2 * a["r"])
        self.abierto = time.monotonic()
        print(f"paso {linea['paso']}: {ejercicios} ejercicios de {len(linea['equipos'])} equipos en {t:.0f} s, aciertos {linea['aciertos']:.2f}, "
              f"k {k:.2f}, huella {linea['huella'][:12]}{', APARTADO: ' + str(linea['apartados']) if linea['apartados'] else ''}", flush=True)
        self.ojo.notify_all()

    def _quitar_gradientes(self) -> None:
        """De los aportes que ya nadie puede pedir que se repasen se guardan solo las respuestas, que ocupan cien veces menos. Si hay que poder
        deshacer lo de quien mienta, los gradientes se quedan hasta el final."""
        if self.fin:
            self.repasos = []
        for f in (self.dir / "aportes").glob("*.sobre"):
            r = self.dir / "respuestas" / f"{f.stem}.json"
            if self.fin or int(f.name[:6]) < self.paso - self.a["atraso"] - 1:
                if not r.exists():
                    fo.guardar(r, fo.linea(pq.abrir_sobre(f.read_bytes())[0]) + "\n")
                if self.fin or self.a["deshacer"] != "si":
                    f.unlink()

    def _guardar(self) -> None:
        """Entero o nada: primero los números en un juego de ficheros que nadie usa, y luego el apunte que dice cuál vale."""
        archivo = f"estado-{self.paso % 2}"
        for k, x in (("x", self.x), ("pub", self.pub), ("m", self.opt.m), ("v", self.opt.v)):
            np.save(self.dir / f"{archivo}-{k}.npy", x)
        fo.guardar_json(self.dir / "estado.json", {
            "paso": self.paso, "base": self.base, "usados": self.usados, "fin": self.fin, "archivo": archivo, "p1": self.opt.p1, "p2": self.opt.p2,
            "huella": self.viejos[self.paso][1], "normas": list(self.normas), "equipos": {n: {k: v for k, v in q.items() if k != "listo"} for n, q in self.equipos.items()}})

    # --- Repasos ---

    def _quiza_repasar(self, x: dict) -> None:
        if len(self.vivos()) > 1 and x["g"] is not None and (x["raro"] or random.SystemRandom().random() < self.a["repasar"]):
            c = x["cab"]
            self.repasos.append({"id": x["archivo"], "paso": c["paso"], "equipo": c["equipo"], "dado": {}, "votos": {}})

    def _repaso_para(self, nombre: str) -> dict | None:
        ahora = time.monotonic()
        self.repasos = [r for r in self.repasos if r["paso"] in self.viejos and (self.dir / "aportes" / r["id"]).exists()]  # los muy viejos ya no se pueden rehacer
        for r in self.repasos:
            esperando = [n for n, t in r["dado"].items() if n not in r["votos"] and ahora - t < 4 * self.a["silencio"]]
            if nombre != r["equipo"] and nombre not in r["dado"] and len(r["votos"]) + len(esperando) < 1 + any(v is False for v in r["votos"].values()):
                r["dado"][nombre] = ahora
                return {"id": r["id"], "paso": r["paso"]}
        return None

    def respuestas(self, ident: str) -> dict:
        with self.ojo:
            if not any(r["id"] == ident for r in self.repasos):
                raise No(404, "ese repaso ya no hace falta")
            b = (self.dir / "aportes" / ident).read_bytes()
        return pq.abrir_sobre(b)[0]

    def recibir_repaso(self, nombre: str, cab: dict, carga: bytes) -> dict:
        """Otro equipo ha rehecho la cuenta con las mismas respuestas. Compara y, si no cuadra, busca un tercero que desempate."""
        with self.ojo:
            q = self._equipo(nombre)
            r = next((r for r in self.repasos if r["id"] == cab["id"] and nombre in r["dado"] and nombre not in r["votos"]), None)
            if not r:
                raise No(409, "ese repaso no es tuyo o ya no hace falta")
            suyo, b = pq.abrir_sobre((self.dir / "aportes" / r["id"]).read_bytes())
            g, h = (pq.desempaquetar(z, self.n, self.a["bits_subida"]).astype(np.float64) if z else np.zeros(self.n) for z in (b, carga))
            ng, nh = float(np.linalg.norm(g)), float(np.linalg.norm(h))
            coseno, razon = float(g @ h) / (ng * nh) if ng and nh else 0.0, ng / nh if nh else math.inf
            bien = coseno >= self.a["coseno_min"] and 0.8 <= razon <= 1.25 and cab["cambiadas"] <= self.a["cambiadas_max"] and cab["notas_iguales"] >= 0.95
            r["votos"][nombre] = bien
            q["repasos"] += 1
            v, fuera = list(r["votos"].values()), ""
            if v == [True] or v == [False, True]:  # cuadra; si uno dijo que no y el tercero que sí, el que se equivoca es el primero
                fuera = "" if v == [True] else next(n for n, x in r["votos"].items() if not x)
            elif v == [False, False]:
                fuera = r["equipo"]
            if v != [False]:
                self.repasos.remove(r)
            if fuera:
                self.equipos[fuera]["fuera"] = f"un repaso no cuadra ({r['id']})"
                self._suceso("fuera", fuera, por=r["id"])
                self.aportes = [x for x in self.aportes if x["cab"]["equipo"] != fuera]
                if self.a["deshacer"] == "si":
                    self._deshacer(fuera)
            with open(self.dir / "repasos.jsonl", "a", encoding="utf-8") as f:
                f.write(fo.linea({"id": r["id"], "de": r["equipo"], "por": nombre, "bien": bien, "coseno": round(coseno, 5), "razon": round(razon, 4) if nh else None,
                                  "cambiadas": cab["cambiadas"], "notas_iguales": cab["notas_iguales"], "fuera": fuera}) + "\n")
            print(f"repaso de {r['equipo']} por {nombre}: {'bien' if bien else 'NO CUADRA'}, coseno {coseno:.4f}, fichas cambiadas {cab['cambiadas']:.3f}"
                  + (f". FUERA: {fuera}" if fuera else ""), flush=True)
            return {"bien": True}

    # --- Mirar ---

    def ficheros(self) -> dict:
        with self.ojo:
            e = self.esperar_paso(-1, 0)
        return e | super().ficheros()

    def esperar_paso(self, desde: int, espera: float) -> dict:
        with self.ojo:
            self.ojo.wait_for(lambda: self.paso > desde or self.fin, min(espera, 25))
            return {"paso": self.paso, "fin": self.fin} | self._huella()

    def estado(self) -> dict:
        with self.ojo:
            t = time.monotonic()
            return {"paso": self.paso, "fin": self.fin, "usados": round(self.usados + (t - self.abierto if self.abierto and not self.fin else 0), 1),
                    "vivos": self.vivos(), "repasos_pendientes": len(self.repasos),
                    "equipos": {n: {k: v for k, v in q.items() if k not in ("visto", "listo")} for n, q in self.equipos.items()}} | self._huella()

    # --- Por la red ---

    def _es_esta(self, q: dict) -> None:
        """Quien venía de la carrera anterior tiene que enterarse de que aquí ya hay otra."""
        if q.get("c", self.conf["id"]) != self.conf["id"]:
            raise No(410, "esa carrera ya ha acabado")

    def leer(self, ruta: str, q: dict):
        self._es_esta(q)
        if ruta == "/config":
            return self.conf
        if ruta == "/paso":
            return self.esperar_paso(int(q.get("desde", -1)), float(q.get("espera", 0)))
        if ruta == "/anadido":
            with self.ojo:
                p = int(q.get("paso", self.paso))
                if p not in self.viejos:
                    raise No(404, "ese paso ya no se guarda")
                x, h = self.viejos[p]
            return pq.sobre({"paso": p, "huella": h}, pq.empaquetar(x, 32))
        if ruta == "/cambio":
            with self.ojo:
                p = int(q["paso"])
                if p not in self.cambios or p + 1 not in self.viejos:
                    raise No(404, "ese cambio ya no se guarda")
                return pq.sobre({"paso": p + 1, "huella": self.viejos[p + 1][1]}, self.cambios[p])
        if ruta == "/respuestas":
            return self.respuestas(q["id"])
        if ruta == "/estado":
            return self.estado()
        if ruta in ("/manifiesto.json", "/banco.jsonl", "/diario.jsonl", "/repasos.jsonl"):
            return f if (f := self.dir / ruta[1:]).exists() else b""
        if ruta in ("/PAQUETE.tgz", "/DATOS.tgz") and self.paquetes and (f := Path(self.paquetes) / ruta[1:]).exists():
            return f  # así las máquinas nuevas se llevan el código de la mesa, y comprueban su sha256
        return super().leer(ruta, q)

    def escribir(self, ruta: str, q: dict, nombre: str, cuerpo: bytes) -> dict:
        self._es_esta(q)
        if ruta == "/huecos":
            return self.pedir_huecos(nombre, int(json.loads(cuerpo)["cuantos"]))
        if ruta == "/aporte":
            return self.aportar(nombre, *pq.abrir_sobre(cuerpo))
        if ruta == "/repaso":
            return self.recibir_repaso(nombre, *pq.abrir_sobre(cuerpo))
        if ruta in ("/latido", "/adios"):
            with self.ojo:
                q = self._equipo(nombre)
                if ruta == "/adios":  # dice con qué añadido se queda: así se ve que todos acaban con el mismo
                    q["visto"] = -1e9
                    self.callados.add(nombre)
                    self._suceso("adios", nombre, **{k: v for k, v in json.loads(cuerpo).items() if k in ("con", "huella")})
            return {"paso": self.paso, "fin": self.fin}
        return super().escribir(ruta, q, nombre, cuerpo)

    def reloj(self) -> None:
        while not self.fin:
            time.sleep(0.2)
            with self.ojo:
                for n in {n for n, q in self.equipos.items() if q["visto"] > -1e9 and not q["fuera"]} - set(self.vivos()) - self.callados:
                    self.callados.add(n)
                    self._suceso("callado", n)
                self._cerrar_si_toca()


def servidor(mesa: Mesa, puerto: int, ritmo=(300, 60.0)):
    s = ventana.servidor(mesa, puerto, ritmo)
    threading.Thread(target=mesa.reloj, daemon=True).start()
    return s


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    s = p.add_subparsers(dest="que", required=True)
    q = s.add_parser("crear")
    for x in ("--carpeta", "--config", "--manifiesto", "--azar"):
        q.add_argument(x, required=True)
    q.add_argument("--lista", help="los ejercicios que se practican, un {\"e\": id} por línea; si falta, toda la bolsa menos los apartados")
    q.add_argument("--banco", nargs="+", required=True)
    q.add_argument("--nombre", default="")
    q.add_argument("--carreras", type=lambda t: [x for x in t.split(",") if x], default=[], help="los nombres de todas las que se harán en esta dirección, por orden")
    q.add_argument("--extras", type=json.loads, default={}, help='JSON {equipo: opciones} solo para esta carrera, por ejemplo {"a3": "--salir-a 12"}')
    for n, v in AJUSTES.items():
        q.add_argument("--" + n.replace("_", "-"), type=type(v), default=None)
    q = s.add_parser("servir")
    q.add_argument("--carpeta", required=True)
    q.add_argument("--puerto", type=int, default=8080)
    q.add_argument("--publica", help="la carpeta que se puede leer desde fuera; si no se dice, la de la mesa")
    q.add_argument("--paquetes", default="", help="carpeta con PAQUETE.tgz y DATOS.tgz, para las máquinas que se unan")
    a = p.parse_args()
    if a.que == "crear":
        aj = {n: getattr(a, n) for n in AJUSTES if getattr(a, n) is not None}
        c = crear(a.carpeta, json.loads(Path(a.config).read_text()), a.manifiesto, a.banco, a.lista, a.azar, a.nombre, a.carreras, a.extras, **aj)
        print(f"{c['ejercicios']} ejercicios; añadido de {sum(x * y for x, y in c['formas'].values()) / 1e6:.1f} millones de números")
        return
    m = Mesa(a.carpeta, ventana.invitacion(), a.publica)
    m.paquetes = a.paquetes
    w = servidor(m, a.puerto)
    print(f"mesa en el puerto {w.server_port}, paso {m.paso}, huella {m.viejos[m.paso][1][:12]}", flush=True)
    w.serve_forever()


if __name__ == "__main__":
    main()
