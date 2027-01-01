"""Contar cómo va a quien ha lanzado este programa: una línea JSON por suceso, por un enchufe aparte (`--estado-por`), sin esperar respuesta.

    {"t": "fase", "fase": "buscando|bajando|preparando|escribiendo|aprendiendo|repasando|entregando|esperando", "detalle": "…"}
    {"t": "cuenta", "carrera": "…", "paso": 12, "aportes": 3, "dentro": 2, "repasos": 1, "fichas": 12345, "huella": "…"}      lo que se ve en la cadena, no lo que uno cree
    {"t": "fuera", "motivo": "…"}
    {"t": "error", "texto": "…", "grave": true}
    {"t": "aviso", "texto": "…"}      algo que tiene que saber la persona, y que no para nada

Con la fase «esperando», el detalle «turno» es que la mesa aún no le da trabajo por ser nuevo; «equipos», que la carrera no empieza hasta que haya más; y «mesa», que le pide trabajo y no contesta, o no le da el que tiene.
`fichas`: las de los aportes que ya cuentan. Si nadie escucha, o escucha despacio, se tira lo que no quepa: contar cómo va no puede frenar el trabajo.
"""

from __future__ import annotations

import queue
import threading

from . import cuentas as cu

FUERA, NO_PUEDE, NO_VALE = 5, 4, 8  # códigos de salida: fuera de la carrera; este ordenador no puede; esa carrera no vale, por cómo es


class Estado:
    def __init__(self, donde=""):
        self.cola, self.ultimo, self.fase_de = queue.Queue(1000), {}, "buscando"
        self.hilo = None
        if donde:
            self.s = cu.enchufe(donde)
            self.hilo = threading.Thread(target=self._mandar, daemon=True)
            self.hilo.start()

    def _mandar(self) -> None:
        while (x := self.cola.get()) is not None:
            try:
                self.s.sendall((cu.linea(x) + "\n").encode())
            except OSError:
                return

    def decir(self, t: str, **k) -> None:
        """Lo repetido no se dice dos veces."""
        x = {"t": t} | k
        if self.hilo and self.ultimo.get(t) != x:
            self.ultimo[t] = x
            try:
                self.cola.put_nowait(x)
            except queue.Full:
                pass

    def fase(self, que: str, detalle="") -> None:
        """Lo que está haciendo la tarjeta, o quien espera por ella."""
        self.fase_de = que
        self.decir("fase", fase=que, detalle=detalle)

    def entregando(self, si: bool) -> None:
        """Se entrega por detrás, mientras la tarjeta sigue: solo se dice si ella no tiene otra cosa que hacer."""
        if self.fase_de in ("esperando", "entregando"):
            self.fase("entregando" if si else "esperando")

    def cadena(self, cad, cuenta: str) -> None:
        """Lo que dice la cadena de una cuenta."""
        q, mios = cad.cuentas.get(cuenta, {}), [x for e in cad.es if e.tipo == "paso" for x in e.c["aportes"] if x["cuenta"] == cuenta and x["peso"]]
        self.decir("cuenta", carrera=cad.carrera, paso=cad.paso, aportes=q.get("aportes", 0), dentro=len(mios), repasos=q.get("repasos", 0), fichas=sum(x["posiciones"] for x in mios), huella=cad.huella)

    def cerrar(self) -> None:
        """Espera un poco a que salga lo que queda."""
        if self.hilo:
            self.cola.put(None)
            self.hilo.join(3)
