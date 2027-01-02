"""Un equipo que entra en una carrera abierta con su cuenta: sin invitación de nadie y sin depender de ninguna mesa.

Trabaja como el de siempre (equipo.py). Además:
- lleva la cadena de apuntes y comprueba sus firmas: sabe él solo quién manda, por qué paso va la carrera, si ha acabado y con qué añadido. De lo que contesta una mesa solo se queda con lo que
  cuadra con eso; lo demás es como si no contestara;
- si la que manda calla, vota a otra con su firma. El orden sale del azar público, y primero van las mesas de cuentas con trabajo comprobado: montar mil
  mesas vacías no da ventaja. Si la votada no toma el mando a tiempo, vota a la siguiente;
- guarda cada aporte hasta verlo en la cadena y unos pasos más. Si cambia la mesa, se lo manda a la nueva: cuenta una vez, por su sha256;
- si la que manda firma que tiene un aporte suyo y no lo apunta, lo denuncia. Esa firma es una prueba que cualquiera puede comprobar. Y si no se lo admite, se lo deja a otras mesas para que se lo
  lleven ellas: si tampoco, lo han visto ellas mismas;
- mira en la cadena qué repasos le han tocado. No espera a que se los ofrezca nadie;
- no cree las quejas que no se prueban solas: las comprueba él (`Guia._culpa`).

    python -m enjambre.equipo --cuenta mia.clave --mesa http://CUALQUIER-MESA:8080 --modelo fichero.gguf
"""

from __future__ import annotations

import json
import math
import os
import signal
import sys
import threading
import time
from collections import Counter
from pathlib import Path
from urllib.parse import parse_qsl

from comun import de_paso
from entrenar import formatos as fo

from . import cadena as ca
from . import cuentas as cu
from . import equipo as eq
from . import mesas as me
from . import paquetes as pq
from . import relevo as rl
from .cadena import Falsa, entero, pide
from .ejercicios import NoSon
from .estado import FUERA, NO_PUEDE, NO_VALE, Estado
from .ventana import SEGUIDAS

PRISA, LIMITE = 60, 85  # segundos que se dan, cuando piden parar, para acabar lo que hay entre manos y para salir del todo
RECADOS, PLAZO_RECADO = 3, 60.0  # lo que me bajo cada vez para probar si la que manda no admite algo bueno, y los segundos que tiene cada cosa para llegar entera
POR_CLASE = 3  # quejas que guardo de cada cuenta que pinta algo aquí, y de todas las demás que enseñe una misma mesa
FRENADO = 60.0  # segundos que cuenta que la que manda me haya dicho que pido demasiado
SIN_TRABAJO = 5.0  # segundos sin que la mesa conteste al pedirle trabajo, o sin que dé el que tiene, para decirlo: un corte suelto no es noticia
VOTACIONES = 50  # mandatos distintos que se van votando por turnos; después se vuelve a empezar, porque las mesas no admiten uno demasiado lejano


class Dejarlo(Exception):
    """Han pedido parar, y a lo que tiene entre manos le queda demasiado."""


class Perito(rl.MesaRelevo):
    """Una mesa para mí solo, sin dirección y sin nadie que la vea: rehace la carrera para saber si un paso cuadra. Ni se queja ni dice que sigue a nadie."""

    def __init__(self, *a, **k):
        super().__init__(*a, **k)
        self.mesas.decir = lambda *_a, **_k: []

    def _quejarse(self, motivo: str, **en) -> None:
        pass

    rota = False

    def morir(self) -> None:
        """Se ha quedado a medias de un paso, y ya nada le cuadraría. Va dentro del programa del equipo, así que no lo cierra: se tira y se empieza con otra (`Guia._peritar`)."""
        self.rota = True


class Guia:
    """Lo que sabe un equipo de quién manda: las mesas que hay, la cadena y su voto."""

    def __init__(self, conf: dict, cuenta: cu.Cuenta, urls, fichero=None, avisar=print, fio=(), desde="", trabajo=None):
        self.conf, self.a, self.r, self.cuenta, self.avisar, self.desde, self.trabajo = conf, conf["ajustes"], ca.AJUSTES | conf["relevo"], cuenta, avisar, desde, trabajo
        self.fio = {*fio, cuenta.dir}  # de mi propia mesa, si la tengo, también me fío
        self.cad, self.mesas = ca.Cadena(conf), me.Mesas(conf, urls, fichero)
        self.turno = threading.Lock()  # para traer lo de la que manda
        self.una = threading.RLock()  # para cambiar la cadena. Con él cogido no se habla con nadie: quien conteste despacio no para nada más
        self.oida, self.viva, self.alguna, self.atascada = time.monotonic(), 0.0, time.monotonic(), lambda: 0.0
        self.votado, self.sin_azar = None, 0.0  # lo último que voté
        self.quejas: dict[str, tuple] = {}  # contra la que manda: (quién, qué, en qué mesa la he leído, de qué clase es)
        self.trayendo, self.traidos = False, []  # los recados que me bajo para probarlos yo: si hay uno en camino, y los que ya están aquí
        self.fallidos: dict[str, float] = {}  # de los que no han llegado, desde cuándo se puede volver a pedir cada uno
        self.probados, self.veces = ((-1, -1), []), Counter()  # de este mandato y estos pasos, si cada uno era de alguien con trabajo; y cuántos he probado ya de cada cual
        self.oidas: dict[str, str] = {}  # las quejas que ya he leído, por su firma; y si solo se atienden en la mesa de quien se queja, la cuenta de esa
        self.leidas, self.miradas = {}, set()  # cuántas llevaba cada mesa cuando se las pedí; las que ya no hay que mirar más
        self.tramposas: set[str] = set()  # mesas pilladas
        self.niega = ""  # la que no admite lo que se le lleva, que lo he visto yo
        self.va = 0  # por qué paso va la que manda, según lo último que ha firmado
        self.dijo = -1e9, 0, False  # y cuándo lo dijo, qué paso era y si había acabado
        self.frenado, self.en_cola = -1e9, False  # cuándo me dijo por última vez que pido demasiado; si aún no me da trabajo por ser nuevo
        self.malos: set[str] = set()  # pasos que no cuadran: para mí, como si no se hubieran publicado
        self.sentencia = (-1, "")  # en qué mandato he visto yo que la que manda no vale, y por qué
        self.tardios, self.no_valen, self.sin_trabajo = 0, 0, set()  # apuntes seguidos que llegan con su azar ya conocido; respuestas seguidas que no valen; pasos en los que no me ha dado trabajo
        self.recados, self.perito, self.peritando, self.oigo = rl.Recados(), None, False, False
        self.repasados: dict[str, int] = {}  # los repasos que ya he hecho o intentado
        self.ramas, self.heredados = me.PorDetras(), 0  # cuántos apuntes tengo solo de oídas
        self.partida = None  # la huella del añadido de partida, que sale del sorteo de la carrera y no está en la cadena
        self.pendientes, self.relevos, self.abiertas, self.dichos, self.al_cambiar = lambda: [], [], {}, {}, lambda cad: None

    def dice(self, de: str, texto: str) -> None:
        """Una vez cada cosa: en cada vuelta saldría lo mismo."""
        if self.dichos.get(de) != texto:
            self.dichos[de] = texto
            self.avisar(texto)

    def hora(self) -> float:
        """La mía, o la de las demás mesas si la mía va por delante: lo que se firma con una hora que aún no ha llegado no vale."""
        return time.time() - max(0.0, self.mesas.adelanto())

    def leer(self, url: str, ruta: str, **k) -> dict:
        return me.hablar_json(url, "GET", f"{ruta}{'&' if '?' in ruta else '?'}c={self.conf['id']}", desde=self.desde, **k)

    def urls(self) -> list[str]:
        """Cómo se llega a la que manda. Primero, las direcciones suyas que haya dado la persona: si está en su misma máquina, muchos no llegan a ella por la de fuera."""
        suyas = [u for u, q in list(self.mesas.quien.items()) if q == self.cad.manda]
        return list(dict.fromkeys(u for u in [*(u for u in suyas if u in self.mesas.sueltas), self.mesas.url(self.cad.manda), *suyas] if u))

    def con_historia(self) -> bool:
        return bool(self.cad.cuentas.get(self.cuenta.dir, {}).get("buenos")) and not self.cad.fuera(self.cuenta.dir)

    # --- La cadena ---

    def mirar(self, todas=False) -> list[dict]:
        """Una vuelta: por dónde va la que manda o, si se piden, todas; y se añade a la cadena lo nuevo."""
        manda = self.urls()
        hs = self.mesas.cabezas(list(dict.fromkeys([*manda, *(self.mesas.urls() if todas or not manda else [])])), min(3.0, max(1.0, self.r["calla"] / 2)), self.desde)
        pesos, self.oigo = self.cad.pesos(), any(h["cuenta"] == self.cad.manda for h in hs)
        for h in hs:
            self.alguna = time.monotonic()
            if h.get("anuncio") and self.mesas.url(h["cuenta"]) != h["url"]:
                self.mesas.apuntar(h["anuncio"], pesos)
        if todas:
            for r in me.a_la_vez(lambda h: self.leer(h["url"], "/mesas", espera=3.0)["mesas"][:me.TOPE], hs, 4.0):
                for s in r or []:
                    self.mesas.apuntar(s, pesos)
        # Primero, la que manda. De las demás, antes las de quien tiene trabajo: el número de mandato y el de apuntes los dice cada una.
        suyas = sorted(hs, key=lambda h: (-pesos.get(h["cuenta"], 0), -h["mandato"], -h["apuntes"]))
        manda = self.cad.manda
        with self.turno:  # lo suyo, un hilo cada vez: el que espera se lo encuentra hecho
            self._traer([h for h in suyas if h["cuenta"] == manda], max(2.0, self.r["calla"] / 3), float("inf"))
        self._traer([h for h in suyas if h["cuenta"] != manda], max(1.0, self.r["calla"] / 6), time.monotonic() + me.PorDetras.TARDE)
        cad = self.cad
        for h in hs:  # la oigo si va por donde yo. La que publica cosas que no valen es como si callara
            if h["cuenta"] == cad.manda == h["manda"]:  # si no tiene nada que yo no tenga, por donde yo, diga lo que diga
                self.va, self.dijo = cad.paso if h["ultimo"] in cad.sitios else min(h["paso"], cad.paso + 2), (time.monotonic(), h["paso"], h["fin"])
            if h["cuenta"] == cad.manda == h["manda"] and h["lista"] and h["ultimo"] in cad.sitios:
                self.oida = time.monotonic()
                if not h["recibidos"] or cad.callada(1000 * time.time()) < 3 * self.a["segundos"] + self.r["calla"]:
                    self.viva = time.time()
        return hs

    def _traer(self, hs: list[dict], plazo: float, fin: float) -> None:
        """Lo que enseñen esas mesas y yo no tenga, si llega a tiempo. Si no, en otra vuelta: no se para por ninguna."""
        cad = self.cad
        ramas = self.ramas.de(lambda h: me.rama(cad, h, max(2.0, self.r["calla"] / 3), self.desde, fin), [h for h in hs if h["ultimo"] not in cad.sitios], plazo, cad.ultimo, {cad.manda, *cad.pesos()})
        for h in hs:
            if h["url"] in ramas and h["ultimo"] not in self.cad.sitios:
                try:
                    if isinstance(r := ramas[h["url"]], Exception):
                        raise r
                    self._al_dia(h, cad, *r)
                except me.FALLOS as e:
                    self.mesas.resultado(h["url"], isinstance(e, (ca.Hora, rl.Paciencia)))
                    self.dice(h["url"], f"{h['url']}: {type(e).__name__} {e}")

    def _al_dia(self, h: dict, cad: ca.Cadena, k: int, es: list[ca.Apunte]) -> None:
        """Lo que enseña una mesa a partir de lo que tenemos en común, comparado con mi cadena de cuando se le pidió."""
        if not es or self.cad is not cad:
            return
        if k < len(cad.es) and ca.doble(cad, cad.es[k].s, es[0].s):  # a la que firma dos veces lo mismo no se la sigue en la segunda, y se dice
            if es[0].quien == cad.manda and es[0].c["mandato"] == cad.mandato and cad.manda not in self.tramposas:
                self.tramposas.add(cad.manda)
                self.sentencia = (cad.mandato, "firma dos apuntes para el mismo paso")
                self.quejarse(self.sentencia[1], dos=[cad.es[k].s, es[0].s])
            if not any(e.tipo == "relevo" for e in es):
                return
        if any(e.id in self.malos for e in es):
            raise Falsa("lleva un paso que no cuadra")
        # Lo que haga con lo que publique ella ya no valdrá con la que venga. Lo que hayan copiado las demás, sí: hay que ir por donde ellas para votar todos a la misma.
        if h["cuenta"] == cad.manda and cad.manda in self.tramposas:
            raise rl.Paciencia("no sigo a una mesa que hace trampas: espero a la que se elija")
        antes, sigue, directo = cad.manda, k == len(cad.es), time.monotonic() - self.oida < self.r["margen"] / 2
        otra = cad.copia() if sigue else cad.hasta(k)
        for e in es:
            otra.comprobar(e)
            if e.pocos and otra.manda == antes and self.viva > e.c["ms"] / 1000 - cad.larga / 2 and time.time() - self.viva < 2 * cad.larga:
                raise rl.Paciencia("un relevo que votan pocos, y yo sí he oído a la que manda")
            otra.sumar(e)
        if not sigue and (len(cad.es) - max(k, self.heredados) > self.r["ventana"] or not ca.mejor(cad, otra) or not self.oigo and time.monotonic() - self.oida < self.r["calla"]):
            return  # si acabo de oír a la que manda y ahora no, la rama mía que estoy comparando puede ser la de hace un rato
        with self.una:
            if self.cad is not cad:  # otro hilo se ha adelantado: a la siguiente vuelta
                return
            self.cad, self.heredados = otra, otra.de_oidas(k, self.heredados)
        self.al_cambiar(otra)
        if otra.manda != antes:
            self.oida, self.votado, self.leidas, self.oidas, self.tardios, self.no_valen, self.sin_trabajo = time.monotonic(), None, {}, {}, 0, 0, set()
            self.relevos.append((time.time(), otra.mandato, otra.manda))
            self.avisar(f"RELEVO: ahora manda {otra.manda}, mandato {otra.mandato}, paso {otra.paso}")
            me.colgar(self.abiertas, self.urls())
        elif directo and len(es) == 1 and es[0].tipo == "paso":  # recién cerrado: si ya se conoce el azar que lo sortea, la mesa pudo conocerlo antes de cerrar
            self.tardios = self.tardios + 1 if time.time() - self.mesas.adelanto() > otra.azar.instante(es[0].c["ronda"]) else 0

    def huella(self, paso: int, dicha=None) -> str | None:
        """La del añadido con el que empieza ese paso, según la cadena. A quien da otra no se le hace caso: con ella, mis cuentas parecerían trampas."""
        t = time.monotonic()
        while paso > self.cad.paso:
            if time.monotonic() - t > self.r["calla"]:
                raise eq.Rechazado(409, f"la cadena no llega al paso {paso}")
            self.mirar()
            time.sleep(0.1)
        h = self.cad.huellas.get(paso)
        if h and dicha not in (None, h):
            self.no_valen += 1
            raise eq.Rechazado(409, "la mesa da un añadido que no es el de la cadena")
        return h or dicha

    def repaso(self) -> dict | None:
        """El repaso que me ha tocado y no he hecho, mirando yo los sorteos."""
        d, _ = self.cad.al_dia()
        return next(({"id": i, "paso": j["paso"]} for i, j in d.juicios.items() if self.repasados.get(i, 0) < 3 and d.puede_repasar(i, self.cuenta.dir)), None)

    def me_deja_sin(self, paso: int) -> bool:
        """La que manda dice que no hay trabajo para mí. ¿Me lo ha dicho ya en otro paso y, según su propio apunte, le quedaban ejercicios por repartir?"""
        self.sin_trabajo.add(paso)
        quedaban = lambda c: c["repartidos"] < self.a["huecos"] and (self.a["repetir"] == "si" or c["base"] + c["repartidos"] < self.conf["ejercicios"])
        return any(e.tipo == "paso" and e.c["paso"] in self.sin_trabajo and e.quien == self.cad.manda and quedaban(e.c) for e in self.cad.es[-self.r["ventana"]:])

    # --- ¿Vale la que manda? ---

    def callada(self) -> float:
        return max(time.monotonic() - self.oida, self.atascada())

    def vivir(self, parar: threading.Event) -> None:
        vuelta, calla = 0, self.r["calla"]
        while not parar.wait(min(15.0, calla / 2) if self.en_cola else min(3.0, calla / 10)):  # sin prisa, que contestar le cuesta una firma a la mesa: quien necesita saber por dónde va, mira él mismo
            try:
                vuelta += 1
                todas = self.callada() > calla or vuelta % 5 == 0 or self.sentencia[0] == self.cad.mandato
                hs = self.mirar(todas)
                if self.cad.fin:
                    continue
                self._leer_quejas(hs)
                if (motivo := self._culpa()) or self.callada() > calla:
                    self._votar(motivo or "calla", hs if todas else self.mirar(True))
            except Exception as e:  # noqa: BLE001  nada de lo que contesten fuera puede parar esto
                self.dice("vivir", f"mirando a las mesas: {type(e).__name__} {e}")

    def quejarse(self, motivo: str, **en) -> None:
        s = self.cuenta.sellar("enjambre/queja", {"v": 1, "carrera": self.conf["id"], "mandato": self.cad.mandato, "contra": self.cad.manda, "motivo": motivo[:300], "ms": int(time.time() * 1000)} | en)
        self.mesas.decir(self.mesas.urls(), "/queja", s, self.cuenta, desde=self.desde)

    def _leer_quejas(self, hs: list[dict]) -> None:
        """Cada una por separado: la que esté mal hecha se salta, y no impide leer las demás. Quejarse es gratis y las cuentas también: las de quien ni trabaja ni lleva la mesa que las enseña, y
        que no prueban nada por sí solas, son pocas por mesa. Así no quitan el sitio a las otras."""
        cad, pesos = self.cad, self.cad.pesos()
        self.quejas = {i: x for i, x in self.quejas.items() if x[1]["mandato"] == cad.mandato and x[1]["contra"] == cad.manda}
        hs = [h for h in hs if h["quejas"] != self.leidas.get(h["cuenta"], 0)]
        for h, qs in zip(hs, me.a_la_vez(lambda h: self.leer(h["url"], "/quejas", espera=3.0, plazo=rl.QUEJAS)["quejas"][:200], hs, 2 * rl.QUEJAS)):
            if qs is None:
                continue
            self.leidas[h["cuenta"]] = h["quejas"]
            for s in qs:
                try:
                    if self.oidas.get(f := str(s["f"]), h["cuenta"]) != h["cuenta"]:  # comprobar firmas tarda, y la lista se pide entera cada vez que cambia
                        continue
                    if len(self.oidas) > 5000:
                        self.oidas.clear()
                    self.oidas[f] = ""
                    i, q, c = ca.leer_queja(s)
                    if c["carrera"] != cad.carrera or c["contra"] != cad.manda or c["mandato"] != cad.mandato:
                        continue
                    if "niega" in c and q != h["cuenta"]:  # lo que no se le admite lo guarda quien se queja: el de otra mesa se lee en la suya, aunque ya se la haya oído a esta
                        self.oidas[f] = q
                        continue
                    clase = q if q in pesos or q in self.fio or q == h["cuenta"] else "prueba" if ca.probada(cad, c) else h["url"]
                    suyas = [k for k, x in self.quejas.items() if x[3] == clase and k != i]
                    if len(suyas) >= POR_CLASE:  # se quedan las últimas: lo que no se le admitió hace un rato ya habrá caducado
                        del self.quejas[next((k for k in suyas if k in self.miradas), suyas[0])]
                    self.quejas.setdefault(i, (q, c, h["url"], clase))
                except (Falsa, KeyError, TypeError):
                    continue

    def _culpa(self) -> str:
        """Por qué dejar a la que manda aunque conteste. No se cree a nadie: o la queja trae una prueba que ha firmado la propia mesa, o lo compruebo yo."""
        cad = self.cad
        if self.sentencia[0] == cad.mandato:
            return self.sentencia[1]
        for i, (q, c, _, _) in list(self.quejas.items()):
            if i in self.miradas or "niega" in c:
                continue
            if x := ca.probada(cad, c):
                self.tramposas.add(cad.manda)
                self.sentencia = (cad.mandato, x)
                return x
            if n := cad.sitios.get(c.get("apunte")):
                cuadra = cad.es[n - 1].quien != cad.manda or (False if q in self.fio else self._cuadra(c["apunte"]))
                if cuadra:
                    self.miradas.add(i)
                elif cuadra is False:
                    return self._descartar(c["apunte"], n)
        self._probar_recados()
        if self.recados.por and (url := next(iter(self.urls()), "")):
            mandar = lambda ruta, x: me.entender(self.mesas.pedir(url, "POST", f"{ruta}?c={cad.carrera}", x, cuenta=self.cuenta, espera=max(2.0, self.r["calla"] / 2), desde=self.desde, tope=me.CORTA))
            if self.recados.pasar(cad, mandar, self.va, time.monotonic() - self.frenado < FRENADO):
                self.tramposas.add(cad.manda)  # si después de votar le sigo llevando lo mío, parecerá que sigo con ella, y su rama ganaría a la de la que he votado
                self.niega = cad.manda
                self.sentencia = (cad.mandato, "no admite lo que se le lleva, y la cadena no da ningún motivo")
                return self.sentencia[1]
        if self.tardios >= 3:
            return "publica sus pasos cuando ya se conoce el azar que los sortea"
        return "no contesta lo que tiene que contestar" if self.no_valen >= 3 else ""

    def _descartar(self, apunte: str, n: int) -> str:
        """Ese paso no vale. Vuelvo al último bueno, que es donde se han parado las mesas honradas: de ahí saldrá la rama de la que se elija, y si me quedara en la otra no la seguiría."""
        with self.una:
            cad = self.cad
            self.malos.add(apunte)
            self.tramposas.add(cad.manda)
            self.sentencia = (cad.mandato, "un paso no cuadra")
            self.cad = cad.hasta(n - 1)
        self.avisar(f"el paso {self.cad.paso} no cuadra: dejo {len(cad.es) - n + 1} apuntes de la que manda y espero a la que se elija")
        self.al_cambiar(self.cad)
        return self.sentencia[1]

    def _probar_recados(self) -> None:
        """Otra mesa dice que la que manda no le admite algo que vale: me lo bajo para llevárselo yo. Por detrás y de uno en uno, que quien lo da puede tardar lo que quiera, y este hilo es el que
        vota. Y pocos en cada mandato, o cada `ventana` pasos si dura mucho: tres de cuentas con trabajo aquí y, aparte, tres de las demás. Primero, de quien menos he probado: quien se queja por
        quejarse se queda detrás de quien aún no lo ha hecho. Una queja está mirada cuando ha llegado lo suyo, no al pedirlo: si se corta se pide otra vez al cabo de un rato. Pero el intento cuenta, que una
        mesa que no lo da nunca tendría esto ocupado."""
        cad = self.cad
        while self.traidos:
            try:
                self.recados.dejar(cad, *self.traidos.pop())
            except me.FALLOS:  # no es ni un aporte ni un repaso
                pass
        if self.trayendo:
            return
        if self.probados[0] != (rato := (cad.mandato, cad.paso // self.r["ventana"])):
            self.probados = (rato, [])
        pesos, ya = cad.pesos(), self.probados[1]
        trabaja = lambda q: q in pesos or q in self.fio
        hay = [(not trabaja(q), self.veces[q if trabaja(q) else url], -pesos.get(q, 0), i, q if trabaja(q) else url) for i, (q, c, url, _) in self.quejas.items()
               if "niega" in c and i not in self.miradas and time.monotonic() >= self.fallidos.get(i, 0.0)]
        for ajena, _, _, i, de in sorted(hay):
            if ya.count(ajena) < RECADOS:
                self.veces[de] += 1
                ya.append(ajena)
                self.trayendo = True
                return threading.Thread(target=self._recado, args=(i, self.quejas[i][1]["niega"], self.quejas[i][2]), daemon=True).start()

    def _recado(self, queja: str, ident: str, url: str) -> None:
        try:
            h, b = pq.abrir_sobre(me.hablar(url, "GET", f"/recado?id={ident}&c={self.conf['id']}", espera=5.0, desde=self.desde, tope=rl.cabe(self.conf) + 4096, plazo=PLAZO_RECADO))
            if cu.sha(b) == ident and h["ruta"] in ("/aporte", "/repaso"):
                self.traidos.append((h["ruta"], h["f"], b))
                self.miradas.add(queja)
        except me.FALLOS:
            pass
        finally:
            self.fallidos[queja] = time.monotonic() + self.a["segundos"] / 3
            self.trayendo = False

    def _cuadra(self, apunte: str) -> bool | None:
        """¿Sale ese paso de los aportes que nombra? Lo rehago yo desde el principio, con una mesa propia: contar cuántos se quejan no sirve, que montar mesas es gratis. None: aún no lo sé."""
        m = self.perito
        if m and not m.rota and (apunte in m.malos or apunte in m.cad.sitios and not m.por_mirar):  # el azar publicado puede tardar un rato en poderse comprobar
            return apunte not in m.malos
        if not self.peritando:
            self.peritando = True
            threading.Thread(target=self._peritar, args=(apunte, self.cad.mandato), daemon=True).start()
        return None

    def _peritar(self, apunte: str, mandato: int) -> None:
        try:
            if self.perito and self.perito.rota:
                de_paso.quitar(self.perito.dir)
                self.perito = None
            if not self.perito:
                d = de_paso.carpeta("perito-", self.trabajo)
                try:
                    rl.bajar_carrera(self.mesas.urls(), d, self.conf["id"])
                    self.perito = Perito(d, cu.Cuenta.nueva(), "", self.mesas.urls())
                except BaseException:  # se vuelve a intentar con otra: esta no se queda ocupando
                    de_paso.quitar(d)
                    raise
                self.dice("perito", "una mesa dice que un paso no cuadra: rehago la carrera para comprobarlo")
            m = self.perito
            while apunte not in m.malos and (apunte not in m.cad.sitios or m.por_mirar) and self.cad.mandato == mandato and not self.cad.fin and not m.parar.is_set() and not m.rota:
                for s in self.mesas.anuncios():
                    m.mesas.apuntar(s, guardar=False)
                m.mirar()
                time.sleep(min(1.0, self.r["calla"] / 10))
        except (*me.FALLOS, SystemExit) as e:
            self.dice("perito", f"no he podido rehacer la carrera: {type(e).__name__} {e}")
            time.sleep(self.r["calla"])
        finally:
            self.peritando = False

    def acabar(self) -> None:
        if m := self.perito:
            m.parar.set()
            t = time.monotonic()
            while self.peritando and time.monotonic() - t < 10:
                time.sleep(0.1)
            de_paso.quitar(m.dir)

    # --- Votar ---

    def _votar(self, motivo: str, hs: list[dict]) -> None:
        cad, sitios = self.cad, self.cad.sitios
        vivas = {h["cuenta"]: sitios[h["ultimo"]] for h in hs if h["ultimo"] in sitios and h["lista"] and h["cuenta"] not in {cad.manda, *self.tramposas}}
        # Una mesa que hay en mi casa puede contestarme a mí y a nadie más: se elige entre las que contestan en la dirección que anuncian, si hay alguna.
        vivas = {q: n for q, n in vivas.items() if self.mesas.entro(q)} or vivas
        if not vivas:
            return self.dice("votar", f"la mesa que manda no vale ({motivo}) y no encuentro otra que siga la carrera")
        base = cad if max(vivas.values()) == len(cad.es) else cad.hasta(max(vivas.values()))
        ms = max(int(1000 * self.hora()), base.ms)
        callada = base.callada(ms)
        if not base.puede_votar(self.cuenta.dir, callada):  # sin trabajo comprobado, el voto no pesa: que voten los demás
            return
        # El número sale del rato que lleva callada la cadena. Así todos votan el mismo a la vez sin ponerse de acuerdo, y nadie de fuera puede hacer que voten otro.
        n = cad.mandato + 1 + int(callada // self.r["turno"]) % VOTACIONES
        if self.votado == (cad.mandato, n, base.ultimo):
            return
        ronda, azar = next((e.c["ronda"] for e in reversed(base.es) if e.tipo == "paso"), None), None
        if ronda is not None and (azar := base.azar.valor(ronda)) is None:  # sale después de cerrar ese paso: nadie pudo hacerse una cuenta a medida
            self.sin_azar = self.sin_azar or time.monotonic()
            if time.monotonic() - self.sin_azar < self.r["margen"] + self.r["turno"]:
                return
        p = base.pesos()
        elegida = min((q for q, i in vivas.items() if i == len(base.es)), key=lambda q: (not p.get(q), ca.suerte(azar or base.ultimo, "mando", str(n), q)))
        voto = self.cuenta.sellar("enjambre/voto", {"v": 1, "carrera": self.conf["id"], "mandato": n, "mesa": elegida, "anterior": base.ultimo, "motivo": motivo, "vales": self.pendientes()[-8:], "ms": ms})
        self.sin_azar, self.votado = 0.0, (este := (cad.mandato, n, base.ultimo))
        self.avisar(f"voto a {elegida} para el mandato {n}: la que manda {motivo}" + (f" desde hace {self.callada():.1f} s" if motivo == "calla" else ""))

        def manda():  # por detrás: esperando a la que tarde en contestar se enteraría tarde de que ya hay otra
            if not any(self.mesas.decir([h["url"] for h in sorted(hs, key=lambda h: h["cuenta"] != elegida)], "/voto", voto, self.cuenta, espera=3.0, desde=self.desde)) and self.votado == este:
                self.votado = None
        threading.Thread(target=manda, daemon=True).start()


class LineaCuenta(eq.Linea):
    """La conversación con las mesas. Lo que se pide va a la que manda; lo que solo se lee, a cualquiera que conteste. De lo que contestan se mira que sea lo que tiene que ser."""

    def __init__(self, urls: list[str], cuenta: cu.Cuenta, paciencia=900.0, trabajo=None, fio=(), desde=""):
        super().__init__(urls[0], cuenta.dir, "", paciencia)
        self.cuenta, self.urls, self.trabajo, self.fio, self.desde = cuenta, urls, Path(trabajo) if trabajo else None, fio, desde
        self.carpeta = self.trabajo or "."
        self.estado, self.espero, self.parar = Estado(), False, threading.Event()  # la señal de parar es la del equipo, en cuanto lo hay
        self.guia, self.conf, self.vales, self.solos = None, None, {}, set()  # los repartos que tengo a medias; pasos en los que ya me he cogido huecos por mi cuenta
        self.sin_trabajo = None  # desde cuándo la mesa no me lo da

    def empezar(self, conf: dict, avisar) -> None:
        if not conf.get("relevo"):
            raise SystemExit("esa carrera es de las de invitación: sin --cuenta")
        mio = cu.sha(fo.linea({k: v for k, v in conf.items() if k != "id"}).encode())
        if mio != conf["id"]:
            raise SystemExit("la mesa da unos ajustes que no son los de la carrera que dice")
        self.carrera, self.conf = conf["id"], conf
        self.guia = Guia(conf, self.cuenta, self.urls, self.trabajo and self.trabajo / "mesas.json", avisar, self.fio, self.desde, self.trabajo)
        self.guia.mirar(True)

    def _me_da(self, si: bool) -> bool:
        """Apunta si la mesa me ha dado trabajo, o si me ha dicho que espere: las dos cosas son contestar. Si no, pasado un momento lo dice: quien me ha lanzado decide si conviene irse a otra carrera."""
        self.sin_trabajo = None if si else self.sin_trabajo or time.monotonic()
        if no := self.sin_trabajo is not None and time.monotonic() - self.sin_trabajo > SIN_TRABAJO:
            self.estado.fase("esperando", "mesa")
        return not no

    def _donde(self, metodo: str) -> list[str]:
        if not self.guia:
            return self.urls
        manda = self.guia.urls()
        return manda + (self.guia.mesas.urls(manda) if metodo == "GET" else [])

    def _mira(self, ruta: str, b: bytes) -> bytes:
        """Que una respuesta es lo que tiene que ser. Si no, es como si esa mesa no contestara, y se le pregunta a otra. Lo que está en la cadena tiene que ser justo eso."""
        que, _, q = ruta.partition("?")
        q, cad = dict(parse_qsl(q)), self.guia.cad if self.guia else None
        try:
            if que == "/config":
                c = me.entender(b)
                pide(not c.get("relevo") or c["id"] == cu.sha(fo.linea({k: v for k, v in c.items() if k != "id"}).encode()) and self.carrera in ("", c["id"]), "unos ajustes que no son los de la carrera")
                self.conf = c
            elif que in ("/manifiesto.json", "/banco.jsonl", f"/{pq.PARTE}"):
                pide(not self.conf or cu.sha(b) == self.conf["parte_de" if que == f"/{pq.PARTE}" else que[1:].split(".")[0]], "un fichero que no es el de la carrera")
                self.estado.fase("preparando", "el modelo")
            elif que == "/sobre":
                pide(cu.sha(b) == q["id"], "otra cosa")
            elif que in ("/cambio", "/anadido") and cad:
                p, (cab, carga) = int(q["paso"]), pq.abrir_sobre(b)
                if que == "/cambio":
                    pide(cab["huella"] == cad.huellas[p + 1] and cu.sha(carga) == next(e.c["cambio"] for e in reversed(cad.es) if e.tipo == "paso" and e.c["paso"] == p), "un cambio que no es el de la cadena")
                else:
                    pide(cab["huella"] == (cad.huellas[p] if p else self.guia.partida) == cu.sha(carga), "un añadido que no es el de la cadena")
            elif que == "/estado":
                e = me.entender(b)
                pide(type(e["fin"]) is bool and ca.numero(e["usados"]) and type(e["equipos"]) is dict and all(type(x) is dict for x in e["equipos"].values()), "un estado que no se entiende")
            else:
                me.entender(b)
            return b
        except (Falsa, KeyError, TypeError, ValueError, AttributeError, StopIteration) as e:
            raise ConnectionError(f"contesta algo que no vale: {e}") from None

    def pedir(self, metodo: str, ruta: str, cuerpo: bytes = b"", espera=60.0, insiste=None) -> bytes:
        """`insiste`: segundos como mucho; si no se dice, lo que aguante el equipo."""
        limpia, g = ruta, self.guia
        if not g:
            self.estado.fase("buscando" if ruta in ("/config", "/estado") else "bajando", ruta[1:])
        ruta += f"{'&' if '?' in ruta else '?'}c={self.carrera}" if self.carrera else ""
        aguanta, pausa, cambiados, fallo = self.paciencia, 0.1, 0, "no sé qué mesa manda"
        if g:  # con una mesa que calla no se espera de más: hay otras. Pero no se deja la carrera antes de que dé tiempo a elegir una
            espera, aguanta = min(espera, max(2.0, 2 * g.r["calla"])), aguanta and max(aguanta, g.cad.larga + 2 * g.r["espera_larga"])
        aguanta = aguanta if insiste is None else min(aguanta, insiste)
        fin = time.monotonic() + aguanta
        como = {"espera": espera, "desde": self.desde, "abiertas": g.abiertas if g and metodo == "POST" else None}

        def hablar(u):
            if g and metodo == "POST":
                return self._mira(limpia, g.mesas.pedir(u, metodo, ruta, cuerpo, cuenta=self.cuenta, **como))
            return self._mira(limpia, me.hablar(u, metodo, ruta, cuerpo, cuenta=self.cuenta if metodo == "POST" else None, carrera=self.carrera, **como))
        if ruta.startswith("/adios"):  # a todas: así consta en todas con qué añadido se queda cada uno
            return next((b for b in me.a_la_vez(hablar, g.mesas.urls(), 2 * espera) if b), b"{}")
        while True:
            donde, no = self._donde(metodo), None
            for i, u in enumerate(donde):
                try:
                    return hablar(u)
                except eq.Rechazado as e:
                    cambiados, fallo = cambiados + (e.codigo == 401), str(e)
                    if e.codigo in (421, 401) and (g or cambiados < 3) or e.codigo >= 500 or metodo == "GET" and (e.codigo == 429 or e.codigo in (404, 410) and i + 1 < len(donde)):  # 429 a una lectura: que espere
                        no = e if e.codigo in (404, 410) else no
                        continue
                    if g and e.codigo in (403, 410):  # que estoy fuera, o que esto ha acabado, lo dice la cadena
                        g.mirar()
                        if not (g.cad.fuera(self.nombre) if e.codigo == 403 else g.cad.fin):
                            g.no_valen += 1
                            raise eq.Rechazado(409, f"la mesa dice algo que no dice la cadena: {e}") from None
                    if e.codigo == 429:
                        if g and SEGUIDAS in str(e):
                            g.frenado = time.monotonic()
                        time.sleep(1.0)
                    raise
                except OSError as e:
                    fallo = f"{type(e).__name__}: {e}"
                    if g and metodo == "POST" and "no vale" in fallo:
                        g.no_valen += 1
            if no:  # una dice que no lo tiene y las demás no contestan: insistir un cuarto de hora no haría que apareciera
                raise no
            if limpia == "/huecos":
                self._me_da(False)
                if self.parar.is_set():  # no tengo nada entre manos: no hay que esperar a que conteste
                    raise eq.Rechazado(503, "me piden parar")
            if time.monotonic() > fin:
                raise SystemExit(f"la mesa de esta carrera no contesta desde hace {f'{aguanta / 60:.0f} minutos' if aguanta >= 120 else f'{aguanta:.0f} segundos'} ({fallo})")
            time.sleep(pausa)
            pausa = min(1.0, pausa * 2)

    def json(self, metodo: str, ruta: str, cuerpo: dict | None = None, espera=60.0) -> dict:
        if self.guia and ruta.startswith("/paso"):
            return self._paso(ruta, espera)
        return self._huecos(cuerpo["cuantos"]) if self.guia and ruta == "/huecos" else super().json(metodo, ruta, cuerpo, espera)

    def _paso(self, ruta: str, espera: float) -> dict:
        """Por dónde va la carrera, según mi cadena. A la mesa solo se le pide que avise cuando cierre otro paso."""
        g, q, t = self.guia, dict(parse_qsl(ruta.partition("?")[2])), time.monotonic()
        desde = int(q.get("desde", -1))
        if "espera" in q and g.cad.paso <= desde and not g.cad.fin:
            if self.espero and (self.sin_trabajo is None or self._me_da(False)):
                self.estado.fase("esperando", f"a que se cierre el paso {desde}")
            try:  # menos de lo que se le aguanta a una mesa sin contestar
                self.pedir("GET", f"/paso?desde={desde}&espera={min(float(q['espera']), max(1.0, g.r['calla'])):.1f}", b"", espera)
            except eq.Rechazado:
                pass
            g.mirar()
            if g.cad.paso <= desde and time.monotonic() - t < 0.5:
                time.sleep(0.5)
        elif "espera" not in q:
            g.mirar()
        return {"paso": g.cad.paso, "fin": g.cad.fin, "huella": g.cad.huella or None}

    def _nada(self, **mas) -> dict:
        """Lo que contestaría una mesa sin trabajo que dar, con lo que sé yo. Lo que queda de carrera también sale de la cadena."""
        cad = self.guia.cad
        return {"fin": False, "paso": cad.paso, "huecos": [], "repaso": None, "quedan": cad.para_trabajar(self.guia.hora()), "huella": cad.huella or None} | mas

    def _huecos(self, cuantos: int) -> dict:
        """Lo siguiente que hacer: un repaso que me ha tocado, lo que me dé la mesa o, si tengo historia y ella no me da nada, mis propios huecos."""
        g = self.guia
        if r := g.repaso():
            return self._nada(repaso=r)
        if g.cad.solo_repasos and not g.cad.fin:
            self.guia.dice("final", "la carrera está acabando: ya no se reparte trabajo, solo se comprueba lo hecho")
            return self._nada()
        if g.cad.manda in g.tramposas:
            self._me_da(False)
            raise eq.Rechazado(503, "la que manda hace trampas: espero a que se elija otra")
        try:
            r = self._reparto(json.loads(self.pedir("POST", "/huecos", json.dumps({"cuantos": cuantos}).encode(), insiste=max(2.0, g.r["calla"]) if g.con_historia() else None)))
            g.en_cola = False
        except (eq.Rechazado, SystemExit) as e:
            self._me_da(isinstance(e, eq.Rechazado) and e.codigo == 429)
            if r := self._propios(cuantos):
                return r
            if isinstance(e, eq.Rechazado) and e.codigo == 429:  # a los nuevos se les hace sitio poco a poco. Con pasos de un cuarto de hora, no se pregunta cada segundo: mil a la vez tumbarían a la mesa
                g.en_cola = not g.con_historia()
                self.estado.fase("esperando", "turno")
                self.parar.wait(min(15.0, self.conf["ajustes"]["segundos"] / 10))
            if isinstance(e, eq.Rechazado) or not g.con_historia() or time.monotonic() - g.alguna > max(self.paciencia, 3 * g.r["espera_larga"]):
                raise
            raise eq.Rechazado(503, f"no llego a la que manda: {e}") from None
        sin = cuantos and not (r["huecos"] or r["fin"] or r.get("esperando") or r["quedan"] == 0) and g.me_deja_sin(r["paso"])
        self._me_da(not sin)
        if r.get("esperando"):
            self.estado.fase("esperando", "equipos")
        return sin and self._propios(cuantos) or r

    def _reparto(self, r: dict) -> dict:
        """Lo que contesta la mesa, mirado entero. Sin el reparto bien firmado, lo que haga con esos huecos no le valdría a ninguna otra."""
        g = self.guia
        try:
            pide(type(r["fin"]) is bool and type(r["huecos"]) is list and len(r["huecos"]) <= 256 and entero(r["paso"]), "no se entiende")
            if r["fin"] or r["paso"] > g.cad.paso:
                t = time.monotonic()
                g.mirar()
                if (r["fin"] and not g.cad.fin or r["paso"] > g.cad.paso) and (g.dijo[0] < t or g.dijo[1] >= r["paso"] and g.dijo[2] >= r["fin"]):  # dice lo mismo en lo que firma, o ni la oigo: soy yo
                    raise eq.Rechazado(503, "no me han llegado los últimos pasos: me pongo al día")  # si nunca llegan, para mí calla
            pide(g.cad.fin or not r["fin"] and r["paso"] <= g.cad.paso, "dice que la carrera va por donde no va, o que ha acabado")
            if g.cad.fin or r.get("esperando") and not g.cad.es:
                return self._nada(fin=g.cad.fin, esperando=0 if g.cad.fin else 1)
            if hs := r["huecos"]:
                _, q, v = cu.abrir(r["vale"], "enjambre/reparto")
                js = [h["j"] for h in hs]
                pide(q == g.cad.manda and v["carrera"] == self.carrera and v["mandato"] == g.cad.mandato and v["equipo"] == self.nombre and v["paso"] == r["paso"] and v["js"] == js and len(set(js)) == len(js),
                     "el reparto no cuadra")
                pide(v["base"] == g.cad.bases.get(r["paso"]) and all(entero(h["j"], 0, self.conf["ajustes"]["huecos"] - 1) and h["i"] == v["base"] + h["j"] for h in hs), "los huecos no cuadran")
                self.vales[r["paso"], tuple(js)] = r["vale"]
            g.no_valen = 0
            return self._nada(paso=r["paso"], huecos=[{"j": h["j"], "i": h["i"]} for h in r["huecos"]], huella=r.get("huella"))
        except (Falsa, KeyError, TypeError, AttributeError) as e:
            g.no_valen += 1
            raise eq.Rechazado(409, f"la mesa contesta algo que no vale: {type(e).__name__} {e}") from None

    def _propios(self, cuantos: int) -> dict | None:
        """Los huecos que me tocan sin que me los dé nadie, una vez en cada paso: la que manda no puede dejar parado a quien tiene historia."""
        cad = self.guia.cad
        if cuantos < 1 or cad.fin or cad.paso in self.solos or not self.guia.con_historia() or self._nada()["quedan"] == 0:
            return None
        self.solos.add(cad.paso)
        js = list(ca.propios(self.carrera, self.nombre, cad.paso))[:cuantos]
        self.vales[cad.paso, tuple(js)] = "propio"
        self.guia.avisar(f"la que manda no me da trabajo: hago {len(js)} ejercicios de los míos")
        return self._nada(huecos=[{"j": j, "i": cad.base + j} for j in js])


class SubidorCuenta(eq.Subidor):
    """Firma cada aporte antes de mandarlo. Si no llega, no se pierde: el equipo lo guarda y lo vuelve a mandar."""

    def __init__(self, equipo: EquipoCuenta):
        super().__init__(equipo.linea, equipo.avisar)
        self.equipo = equipo

    def run(self) -> None:
        while (x := self.cola.get()) is not None:
            t = time.monotonic()
            self.linea.estado.entregando(True)
            try:
                y = self.equipo.firmar(x)
                while not self.equipo.entregar(y, self.linea) and not self.equipo.parar.is_set():
                    time.sleep(1.0)
            except Exception as e:  # noqa: BLE001  si este hilo se muriera, el equipo se quedaría parado sin decir nada
                self.perdidos += 1
                self.avisar(f"aporte perdido ({type(e).__name__}: {e})")
            self.linea.estado.entregando(False)
            self.segundos += time.monotonic() - t
            self.cola.task_done()
        self.cola.task_done()


class EquipoCuenta(eq.Equipo):
    en_cola = property(lambda self: self.guia.en_cola)

    def __init__(self, linea: LineaCuenta, conf: dict, taller, lote: int = 0, maximo: int = 0, avisar=print):
        linea.empezar(conf, avisar)
        super().__init__(linea, conf, taller, lote, maximo, avisar)
        linea.parar = self.parar
        self.guia, self.subidor = linea.guia, SubidorCuenta(self)
        self.guia.partida = self.anadido.viejos[0][1]
        self.mios, self.acabados = {}, {}  # mis aportes hasta verlos en la cadena, y cómo acabó cada uno
        self.repasos = {}  # mis repasos, igual
        self.guia.pendientes, self.guia.atascada = self._repartos, self._atascada
        self.estado, self.empezo, self.pedido = linea.estado, math.inf, False  # cuándo empezó con lo que tiene entre manos; si le han pedido parar
        self.con, resuelve = self.guia.partida, taller.resolver  # la huella del añadido puesto: cada aporte dice con cuál se hizo

        def resolver(paso, huecos):
            con = self.con
            cab, g = resuelve(paso, huecos)
            return cab | {"con": con}, g
        taller.resolver = resolver
        self.guia.al_cambiar = lambda cad: self.estado.cadena(cad, linea.nombre)
        self.guia.al_cambiar(self.guia.cad)
        if hasattr(taller, "gradiente"):  # escribir y aprender van dentro de una misma llamada
            aprende = taller.gradiente

            def gradiente(*x, **k):
                if self.estado.fase_de == "escribiendo":
                    self.estado.fase("aprendiendo")
                return aprende(*x, **k)
            taller.gradiente = gradiente
        self.atraso, self.ojo = conf["ajustes"]["atraso"], threading.Lock()

    def trabajar(self) -> dict:
        for f in (self.guia.vivir, self._cuidar):
            threading.Thread(target=f, args=(self.parar,), daemon=True).start()
        try:
            r = super().trabajar()
        except Dejarlo:
            self.avisar("me piden parar: dejo lo que tenía a medias y entrego lo hecho")
            self.subidor.cola.put(None)
            self.subidor.cola.join()
            self.parar.set()
            r = {"fuera": self.subidor.fuera}
        self.guia.mirar(True)
        self._repasar_mios()
        cad = self.guia.cad
        if not self.pedido:
            try:  # acabar con el último añadido puesto, y decir la huella de lo que llevo de verdad, no la que dice la cadena
                self._poner(cad.paso, cad.huella or None)
            except (eq.Rechazado, SystemExit) as e:
                self.avisar(f"no he podido ponerme el último añadido: {e}")
        self.guia.acabar()
        if echada := cad.fuera(self.linea.nombre):
            self.estado.decir("fuera", motivo=echada)
        elif r["fuera"]:
            self.estado.decir("error", texto=r["fuera"], grave=True)
        return r | {"sale": FUERA if echada else int(bool(r["fuera"])), "cuenta": self.linea.nombre, "relevos": len(self.guia.relevos), "en_la_cadena": sum(x == "en la cadena" for x in self.acabados.values()), "sin_apuntar": len(self.mios),
                    "perdidos": sum(x != "en la cadena" for x in self.acabados.values()), "huella": pq.huella(self.puesto) if self.puesto is not None else ""}

    def descansar(self) -> None:
        self.empezo = math.inf
        self.estado.fase("esperando", f"descanso de {self.descanso:.0f} s")
        super().descansar()

    def dejar(self) -> None:
        """Como mucho, un minuto más con lo que tiene entre manos, y otro medio para entregar. Lo llama una señal, así que lo que lance sale por donde esté trabajando el hilo principal."""
        if self.pedido:
            return
        self.pedido = True
        self.parar.set()
        reloj = threading.Timer(LIMITE, lambda: os._exit(0))
        reloj.daemon = True
        reloj.start()
        n, dura, _ = self.vuelta.ultima or (1, 0.0, 0.0)
        if self.empezo + dura * self.vuelta.n / n - time.monotonic() > PRISA and self.empezo < math.inf:
            raise Dejarlo
        if hasattr(signal, "alarm"):
            def basta(*_):
                if self.empezo < math.inf:
                    raise Dejarlo
            signal.signal(signal.SIGALRM, basta)
            signal.alarm(PRISA)

    def _poner(self, paso: int, huella: str | None = None) -> None:
        repasa, self.empezo = self.estado.fase_de == "repasando", math.inf
        if not repasa:
            self.estado.fase("bajando", f"lo aprendido hasta el paso {paso}")
        h = self.guia.huella(paso, huella)
        super()._poner(paso, h)
        self.con = h or self.guia.partida
        if not repasa:
            self.estado.fase("escribiendo", f"paso {paso}")
        self.empezo = time.monotonic()

    # --- Lo mío, hasta que esté en la cadena ---

    def _repartos(self) -> list[dict]:
        """Los huecos que tengo dados y aún no constan: van con el voto, para que la mesa nueva no se los dé a otro."""
        cad = self.guia.cad
        for k in [k for k in list(self.linea.vales) if k[0] < cad.paso - self.atraso]:
            self.linea.vales.pop(k, None)
        return [v for v in [*list(self.linea.vales.values()), *(y["vale"] for y in list(self.mios.values()) if y["id"] not in cad.ids)] if v != "propio"]

    def _apuntar(self, ident: str, que: str, **mas) -> None:
        if self.linea.trabajo:
            with open(self.linea.trabajo / "mis-aportes.jsonl", "a", encoding="utf-8") as f:
                f.write(fo.linea({"id": ident, "que": que, "hora": round(time.time(), 2)} | mas) + "\n")

    def firmar(self, x: bytes) -> dict:
        cab, carga = pq.abrir_sobre(x)
        if not (vale := self.linea.vales.pop((cab["paso"], tuple(h["j"] for h in cab["huecos"])), None)):  # ha tardado tanto que el reparto ya se ha olvidado (_repartos)
            raise eq.Rechazado(409, f"tarde: era del paso {cab['paso']} y va por el {self.guia.cad.paso}")
        cab |= {"carrera": self.conf["id"], "equipo": self.linea.nombre, "gradiente": cu.sha(carga) if carga else "", "ms": int(1000 * self.guia.hora()), "vale": vale}
        b = pq.sobre(cab, carga)
        ident = cu.sha(b)
        y = {"id": ident, "b": b, "f": "", "firmado": "", "paso": cab["paso"], "vale": vale, "acuse": None, "desde": 0.0, "dejado": -1}
        self._firmar_en(y)
        self.mios[ident] = y
        self._apuntar(ident, "hecho", paso=cab["paso"], huecos=len(cab["huecos"]))
        return y

    def _firmar_en(self, y: dict, que="aporte") -> None:
        """La firma de un aporte, o de un repaso, lleva el apunte que abrió su paso: si al cambiar de rama es otro, se firma otra vez."""
        try:
            if (texto := self.guia.cad.lo_firmado(y["id"], y["paso"], que)) != y["firmado"]:
                y["f"], y["firmado"] = self.linea.cuenta.firmar(texto), texto
        except Falsa:  # en esta rama aún no se ha llegado a ese paso
            pass

    def _lo_tiene(self, y: dict) -> bool:
        """La que manda firmó que lo tiene, y aún no ha cerrado el paso en el que lo dijo."""
        cad = self.guia.cad
        return bool(y["acuse"]) and y["acuse"][1] == cad.mandato and cad.paso <= y["acuse"][2]

    def _me_lo_creo(self, y: dict) -> bool:
        """Dice que ya lo tenía, y no da recibo: será que está en un paso que ya ha cerrado, y yo aún no lo he visto. Hasta que me lleguen los que lleva cerrados. Si no está en ninguno, es como si dijera que no."""
        g = self.guia
        return g.cad.paso <= y.setdefault("creido", max(g.cad.paso, g.va))

    def _con_acuse(self, y: dict, a) -> bool:
        """Se queda con el recibo, si vale: firmado por la que manda y de lo mío."""
        try:
            _, q, c = cu.abrir(a, "enjambre/acuse")
            if c["id"] == y["id"] and c["carrera"] == self.conf["id"] and entero(c["mandato"]) and entero(c["paso"]) and self.guia.cad.mandaron.get(c["mandato"]) == q:
                y["acuse"], y["desde"] = (a, c["mandato"], c["paso"], q), time.monotonic()
                return True
        except (Falsa, KeyError, TypeError):
            pass
        return False

    def _llevar(self, ruta: str, y: dict, linea: LineaCuenta) -> str:
        """Le lleva algo mío, un aporte o un repaso, a la que manda. Contesta «bien», «luego», o por qué no hay que insistir. Si dice que no sin un motivo que esté en la cadena, o no llego a
        ella, se lo dejo a otras mesas: se lo pasarán, y si tampoco se lo admite lo habrán visto ellas."""
        g, sobre, llego, ahora = self.guia, pq.sobre({"f": y["f"]}, y["b"]), True, (self.guia.cad.mandato, self.guia.cad.paso)
        if g.cad.manda in g.tramposas:  # nada para ella: lo que firmo después de votar contra ella haría dudar de mi voto. Será para la que venga
            if g.niega == g.cad.manda:  # lo que no me admitió, sí: las demás tienen que verlo por sí mismas para votar
                self._dejar(ruta, y, sobre)
            return "luego"
        if y.get("negado") == ahora:  # en este paso ya me ha dicho que no: hasta el siguiente no se le mandan otra vez tantos megas
            return "bien"
        paso, hasta = y.get("espera", (-1, 0.0))
        if paso == g.cad.paso and time.monotonic() < hasta:
            return "luego"
        try:
            try:
                r = json.loads(linea.pedir("POST", ruta, sobre, espera=300, insiste=0))
            except SystemExit:  # se ha cortado. Mandarlo otra vez pueden ser minutos: antes se le pregunta si le llegó, que puede haberse perdido solo su respuesta
                r = json.loads(linea.pedir("POST", "/tienes", json.dumps({"ids": [y["id"]]}).encode(), espera=20, insiste=0))
                suyo = next((s for s in r["acuses"] if cu.abrir(s, "enjambre/acuse")[2].get("id") == y["id"]), None)
                r = {"acuse": suyo, "ya": True} if suyo or y["id"] not in r["faltan"] else json.loads(linea.pedir("POST", ruta, sobre, espera=300, insiste=0))
            if self._con_acuse(y, r.get("acuse")) or r.get("ya") and not r.get("acuse") and self._me_lo_creo(y):
                return "bien"
        except eq.Rechazado as e:
            if e.codigo in (425, 429):  # va por turnos, o mi hora va por delante: se manda otra vez, pero no al momento. Son 19 MB: cien recién llegados mandándolos sin parar tumbarían la línea de la mesa
                s = self.conf["ajustes"]["segundos"]
                y["espera"] = g.cad.paso, time.monotonic() + (s if "por turnos" in str(e) else min(5.0, s / 4))  # los sitios de las cuentas nuevas son por paso: hasta el siguiente no hay más
                return "luego"
            if e.codigo == 403 and ruta == "/aporte":
                self.subidor.fuera = str(e)
            g.mirar()
            antes = y["firmado"]
            self._firmar_en(y, ruta[1:])
            if y["firmado"] != antes:  # entretanto se ha cambiado de rama, y mi firma era para la otra: va otra vez, con la de esta
                return "luego"
            if motivo := rl.pega(g.cad, ruta, y["f"], y["b"]):
                return str(e) if "va por el" in str(e) else motivo
            if ruta == "/repaso" and y["dejado"] < 0:  # lo normal es que otro lo haya hecho antes: se verá al cerrar el paso. Un aporte no puede esperar, que caduca
                y["dejado"] = g.cad.paso
                return "bien"
        except SystemExit as e:
            llego = False
            if time.monotonic() - g.alguna > max(self.linea.paciencia, 3 * g.r["espera_larga"]):  # no contesta ninguna
                self.subidor.fuera = str(e)
                return "bien"
        except (Falsa, KeyError, TypeError, ValueError, AttributeError):  # contesta algo que no se entiende
            pass
        if llego:
            y["negado"] = ahora
            g.recados.dejar(g.cad, ruta, y["f"], y["b"])  # y yo también se lo vuelvo a llevar: lo que vea me vale para votar
        self._dejar(ruta, y, sobre, llego)
        return "bien"

    def _dejar(self, ruta: str, y: dict, sobre: bytes, llego=True) -> None:
        """Se lo dejo a otras mesas, una vez en cada paso, hasta que lo tengan dos: puede que aún no les haya llegado el paso en el que lo hice."""
        g, tienen = self.guia, y.setdefault("tienen", set())
        if y["dejado"] == g.cad.paso or len(tienen) > 1:
            return
        y["dejado"], p = g.cad.paso, g.cad.pesos()
        us, algo = sorted(set(g.mesas.urls(g.urls())) - tienen, key=lambda u: -p.get(g.mesas.quien.get(u, ""), 0))[:3], "un aporte" if ruta == "/aporte" else "un repaso"
        deja = lambda u: g.mesas.pedir(u, "POST", f"{ruta}?c={self.conf['id']}", sobre, cuenta=self.linea.cuenta, espera=10.0, desde=self.linea.desde, tope=me.CORTA)
        if llego:
            cogen = {u for u, r in zip(us, me.a_la_vez(deja, us, 60.0)) if r is not None}
            self.avisar(f"la que manda no me admite {algo}: se lo dejo a {len(cogen)} mesas para que se lo lleven")
        else:  # con una que lo tenga basta: son muchos megas, y lo que falla puede ser mi línea
            cogen = {u for u in [next((u for u in us if me.a_la_vez(deja, [u], 60.0 + len(sobre) / me.LENTO)[0]), "")] if u}
            self.avisar(f"no llego a la que manda: {f'{algo} se lo dejo a {[*cogen][0]}, para que se lo lleve' if cogen else f'guardo {algo} y lo intento otra vez enseguida'}")
        tienen |= cogen

    def entregar(self, y: dict, linea: eq.Linea) -> bool:
        """Se lo manda a la que manda ahora. Contesta si ya no hay que insistir."""
        with self.ojo:  # uno cada vez: el que sube y el que repesca no mandan lo mismo a la vez
            if y["id"] not in self.mios or y["id"] in self.guia.cad.ids or self._lo_tiene(y):
                return True
            self._firmar_en(y)
            como = self._llevar("/aporte", y, linea)
            if y["acuse"]:
                self.subidor.subidos += len(y["b"])
            if como not in ("bien", "luego") and y["id"] not in self.guia.cad.ids:
                self._soltar_mio(y, como)
            return como != "luego"

    def _soltar_mio(self, y: dict, como: str) -> None:
        if self.mios.pop(y["id"], None):
            self.acabados[y["id"]] = como
            self._apuntar(y["id"], como)
            if como != "en la cadena":
                self.avisar(f"aporte perdido ({como})")

    def _atascada(self) -> float:
        """Segundos que lleva de más un aporte que la mesa dice que tiene sin salir en ningún apunte: contesta, pero no cierra pasos."""
        viejo = min((y["desde"] for y in list(self.mios.values()) if self._lo_tiene(y)), default=0.0)
        return max(0.0, time.monotonic() - viejo - 3 * self.conf["ajustes"]["segundos"]) if viejo else 0.0

    def _otra_linea(self) -> LineaCuenta:
        """La de lo que va por detrás no dice que espera: en cada paso pisaba lo que estaba haciendo la tarjeta, o que la mesa no le da trabajo."""
        linea = super()._otra_linea()
        linea.espero = False
        return linea

    def _repasar_mios(self) -> list[tuple[str, dict]]:
        """Qué hay que volver a mandar: lo que no está en la cadena y ya no lo tiene la que manda."""
        cad, otra_vez = self.guia.cad, []
        for y in list(self.mios.values()):
            en = cad.ids.get(y["id"])
            if en is not None:
                if cad.fin or cad.paso > en + self.atraso + 1:  # por si aún cambia la rama, se guarda unos pasos más
                    self._soltar_mio(y, "en la cadena")
            elif y["paso"] < cad.paso - self.atraso:
                self._denunciar(y, "aporte")
                self._soltar_mio(y, f"tarde: era del paso {y['paso']} y va por el {cad.paso}")
            elif y["acuse"] and not self._lo_tiene(y) or not y["acuse"] and (y["dejado"] >= 0 or "creido" in y and not self._me_lo_creo(y)):
                self._denunciar(y, "aporte")
                otra_vez.append(("/aporte", y))
        for ident, y in list(self.repasos.items()):  # y los repasos: esconder uno que no cuadra es tapar a un tramposo
            if ident in cad.repasados:
                if cad.fin or cad.paso > y["paso"] + self.atraso + 1:
                    del self.repasos[ident]
            elif not self._lo_tiene(y) and not y.get("de_camino"):
                self._denunciar(y, "repaso")
                self._firmar_en(y, "repaso")
                if rl.pega(cad, "/repaso", y["f"], y["b"]):
                    del self.repasos[ident]
                else:
                    otra_vez.append(("/repaso", y))
        return otra_vez

    def _denunciar(self, y: dict, que: str) -> None:
        """El recibo que firmó, si su apunte de aquel paso no trae lo que dice, prueba que lo esconde."""
        cad, a = self.guia.cad, y["acuse"]
        if a and a[1] == cad.mandato and cad.paso > a[2] and y.get("denunciado") != a[2] and ca.esconde(cad, a[0]):
            y["denunciado"] = a[2]
            self.avisar(f"la mesa firmó que tenía mi {que} {y['id'][:12]} y no lo apunta: lo denuncio")
            self._apuntar(y["id"], "denunciado")
            self.guia.quejarse(f"esconde un {que} que firmó tener", acuse=a[0])

    def _cuidar(self, parar: threading.Event) -> None:
        linea = self._otra_linea()
        while not parar.wait(min(1.0, self.guia.r["calla"] / 10)):
            try:
                if ys := self._repasar_mios():
                    r = linea.json("POST", "/tienes", {"ids": [y["id"] for _, y in ys]}, espera=20)
                    acuses, faltan = {a.get("id"): s for s in r.get("acuses", []) if (a := cu.abrir(s, "enjambre/acuse")[2])}, r.get("faltan")
                    for ruta, y in ys:
                        if y["id"] in acuses and self._con_acuse(y, acuses[y["id"]]) or self._lo_tiene(y):
                            continue
                        if type(faltan) is list and y["id"] not in faltan and self._me_lo_creo(y):
                            continue
                        if ruta == "/repaso":
                            self._llevar(ruta, y, linea)
                        else:
                            if not y["acuse"] or y["acuse"][1] != self.guia.cad.mandato:
                                self._apuntar(y["id"], "otra vez", mandato=self.guia.cad.mandato)
                            self.entregar(y, linea)
            except (*me.FALLOS, AttributeError, SystemExit):
                continue

    def _repasar(self, r: dict) -> None:
        """El aporte se baja entero y se comprueba con su sha256: si no, la mesa podría dar otras respuestas y hacer que un honrado pareciera un tramposo."""
        self.guia.repasados[r["id"]] = self.guia.repasados.get(r["id"], 0) + 1
        self.estado.fase("repasando", f"un aporte del paso {r['paso']}")
        try:
            b = self.linea.pedir("GET", f"/sobre?id={r['id']}", espera=300)
            self._poner(r["paso"])
            res, g = self.taller.repasar(pq.abrir_sobre(b)[0])
            self.guia.repasados[r["id"]] = 9
            paso = self.guia.cad.paso
            x = pq.sobre(res | {"id": r["id"], "carrera": self.conf["id"], "equipo": self.linea.nombre, "paso": paso}, pq.empaquetar(g, self.bits) if g is not None else b"")
            ident = cu.sha(x)
            y = {"id": ident, "b": x, "f": "", "firmado": "", "paso": paso, "acuse": None, "desde": 0.0, "dejado": -1}
            self._firmar_en(y, "repaso")
            y["de_camino"], self.repasos[ident] = True, y  # que no lo mande también quien repesca
            try:
                como = self._llevar("/repaso", y, self.linea)
            finally:
                y["de_camino"] = False
            if como not in ("bien", "luego"):
                self.repasos.pop(ident, None)
                self.avisar(f"repaso que ya no hace falta: {como}")
        except (eq.Rechazado, Falsa, KeyError, ValueError) as e:
            self.avisar(f"repaso que no he podido hacer: {e}")
        finally:
            self.estado.fase("esperando")


def abrir(a, avisar) -> LineaCuenta:
    """La línea de un equipo que entra con su cuenta, con las opciones de equipo.py. ENJAMBRE_DESDE: la dirección propia con la que sale; solo para las pruebas."""
    cuenta, trabajo = cu.cuenta_de(a.cuenta, a.firma_por), Path(a.trabajo)
    trabajo.mkdir(parents=True, exist_ok=True)
    avisar(f"entro con la cuenta {cuenta.dir}")
    linea = LineaCuenta([u for u in a.mesa.split(",") if u], cuenta, a.paciencia, trabajo, [x.lower() for x in a.fio.split(",") if x], os.environ.get("ENJAMBRE_DESDE", ""))
    linea.estado, linea.espero = a.estado, True
    return linea


def vigilado(a, correr) -> int:
    """`equipo.correr`, contando a quien lo lanzó por qué no ha acabado bien, y con los códigos de salida que espera."""
    a.estado = estado = Estado(a.estado_por)
    for s in (signal.SIGTERM, *([signal.SIGBREAK] if hasattr(signal, "SIGBREAK") else [])):
        signal.signal(s, lambda *_: sys.exit(0))  # mientras se prepara no hay nada que entregar
    try:
        return correr(a)
    except SystemExit as e:
        if e.code in (0, None):
            return 0
        print(e.code, file=sys.stderr, flush=True)
        estado.decir("error", texto=str(e.code), grave=True)
        return e.code if type(e.code) is int else 1
    except NoSon as e:
        estado.decir("error", texto=str(e), grave=True)
        print(f"dejo esta carrera: {e}", file=sys.stderr, flush=True)
        return NO_VALE
    except Exception as e:
        no_puede = isinstance(e, (ImportError, MemoryError)) or "CUDA" in str(e) or "OutOfMemory" in type(e).__name__
        estado.decir("error", texto=f"este ordenador no puede: {e}" if no_puede else f"{type(e).__name__}: {e}", grave=True)
        if no_puede:
            print(f"este ordenador no puede: {type(e).__name__} {e}", file=sys.stderr, flush=True)
            return NO_PUEDE
        raise
    finally:
        estado.cerrar()
