"""El taller del modelo grande: escribe vLLM y aprende PyTorch, por turnos y en la misma tarjeta, los dos con los mismos pesos en 8 bits.

Cambia dos cosas respecto a `aprender.Taller`. La memoria: vLLM suelta la de las respuestas mientras se aprende. Y de qué se aprende: de la ficha
escrita, porque dos programas distintos no hacen las cuentas con los mismos decimales y a veces habrían elegido otra. Cuántas veces pasa se cuenta
(`cambiadas`), y es lo que delata a quien entrega respuestas que no ha escrito el modelo.
"""

from __future__ import annotations

import time

import torch

from entrenar import entrenar as en
from entrenar import formatos as fo
from entrenar import grande, modelos
from entrenar import modelo as mo

from .aprender import Taller

LARGO, MAXIMAS = 700, 24576  # al medir: fichas de una respuesta normal, y como mucho a la vez


class TallerGrande(Taller):
    motor: dict = {}  # opciones para vLLM; las pone quien arranca (equipo.py) o una prueba

    def _cargar(self, base, tipo: str, filas: int, _acelerar: bool) -> None:
        from abierto import escribir_vllm

        a = self.a
        if not self.escrita:
            raise SystemExit("con el modelo grande se aprende de la ficha escrita: ajustes objetivo=escrita")
        t = time.time()
        largo = max(map(len, self.entradas.values())) + a["max_fichas"] + 1
        self.esc = escribir_vllm.Escritor(base, self.man, filas=filas or 192, max_fichas=a["max_fichas"], largo=largo, objetivos=a["objetivos"], r=a["r"], **self.motor)
        self.esc.dormir()
        t1 = time.time()
        self.m = mo.poner_anadido(grande.cargar(base, tipo, self.d, a.get("imitar", "si") == "si"), a["objetivos"], self.azar, a["r"], 2 * a["r"])
        mo.poner_tope(self.m, a.get("tope_ficha") or 0.0)
        self.sal = mo.Salida(self.m)
        print(f"GRANDE: vLLM listo en {t1 - t:.0f} s y el que aprende en {time.time() - t1:.0f} s{self._memoria()}", flush=True)

    def _memoria(self) -> str:
        if self.d == "cpu":
            return ""
        libre, total = torch.cuda.mem_get_info()
        return f"; libres {libre / 1e9:.1f} de {total / 1e9:.0f} GB, los míos {torch.cuda.memory_allocated() / 1e9:.1f}"

    def _escribir(self, ps) -> list[dict]:
        self._soltar()
        self.esc.poner(self.ps)
        try:
            return self.esc.escribir(ps)
        finally:
            self.esc.dormir()

    @torch.no_grad()
    def diferencias(self, filas: list[dict]) -> dict:
        """De las fichas escritas, cuántas no serían las mismas aquí y cuántas ni entrarían en el sorteo."""
        n = otras = fuera = 0
        for g in en.grupos(filas, self.a_la_vez):
            pos, sem = en.donde(g, self.d)
            ids, dentro, _, o = en.sorteo_propio(self.sal, en.ocultos_respuesta(self.m, g, self.d), pos, sem, self.mu, self.proh)
            y = torch.tensor([t for f in g for t in f["dadas"]], device=self.d)
            n, otras, fuera = n + len(y), otras + int((o != y).sum()), fuera + int((~((ids == y[:, None]) & dentro).any(-1)).sum())
        return {"fichas": n, "cambiadas": round(otras / max(1, n), 5), "fuera": round(fuera / max(1, n), 5)}

    def _contar_filas(self) -> int:
        self.llena = max(1, self.esc.filas // self.a["respuestas"])
        return self.esc.filas

    def _soltar(self) -> None:
        for c in mo.sin_envoltorio(self.m).model.layers:  # si algo se cortó a medias, lo guardado para la vuelta ya no sirve
            if getattr(c.mlp, "experts", None) is not None:
                c.mlp.experts.recuerdo = None
        super()._soltar()

    def afinar(self, avisar=print) -> None:
        """Mide lo que ocupa aprender una ficha y prueba las tres formas: guardándolo todo, con pocas a la vez; volviendo a calcular, con muchas; y
        volviendo a calcular todo menos los especialistas, que es casi toda la cuenta."""
        if self.d == "cpu":
            return
        r = []
        for forma, ahorra, recordar in (("guardándolo todo", False, False), ("volviendo a calcular", True, False), ("volviendo a calcular todo menos los especialistas", True, True)):
            self.sin_ahorro, self.recordar = 0 if ahorra else 10**9, recordar
            m = [self._probar(k)[0] for k in ((2, 6) if ahorra else (1, 1))]
            if None in m:
                avisar(f"aprender {forma}: no cabe ni una respuesta")
                continue
            por_ficha = (m[1] - m[0]) / (4 * LARGO) if ahorra else m[1] / LARGO  # volviendo a calcular hay una parte fija: la quita la resta
            self._soltar()
            libre = 0.85 * torch.cuda.mem_get_info()[0] - (max(0.0, m[0] - 2 * LARGO * por_ficha) if ahorra else 0.0)
            filas = min(MAXIMAS // LARGO, int(libre / por_ficha / LARGO))
            while filas and (z := self._probar(filas))[0] is None:
                filas = filas * 2 // 3
            if filas:
                r.append((z[1], filas * LARGO, ahorra, recordar))
                avisar(f"aprender {forma}: {por_ficha / 1e6:.2f} MB por ficha, {filas * LARGO} a la vez, {z[1]:.0f} fichas/s")
        if not r:
            raise SystemExit("no cabe aprender en esta tarjeta")
        rapidez, caben, ahorra, self.recordar = max(r)
        self.sin_ahorro, self.a_la_vez = 0 if ahorra else caben, caben
        self._soltar()
        avisar(f"GRANDE: se aprende con {caben} fichas a la vez a {rapidez:.0f} fichas/s{self._memoria()}; se escriben {self._contar_filas()} respuestas a la vez")

    def _probar(self, filas: int) -> tuple[float | None, float]:
        """(lo más que ha ocupado, fichas por segundo) al aprender de golpe de unas respuestas inventadas de LARGO fichas; None si no cabe."""
        x = (next(iter(self.entradas.values())) * LARGO)[:LARGO]
        g = [{"e": self.ids[0], "t": (0, fo.CERO, i), "a": i, "x": x[:100], "y": x[100:], "fin": False, "dadas": x[100:], "semilla": i, "ventaja": 1e-6} for i in range(filas)]
        self._soltar()
        torch.cuda.reset_peak_memory_stats()
        antes, t, cabe = torch.cuda.memory_allocated(), time.time(), True
        try:
            self._perdida(g)[0].backward()
            torch.cuda.synchronize()
        except torch.OutOfMemoryError:
            cabe = False
        ocupa, s = torch.cuda.max_memory_allocated() - antes, time.time() - t
        for p in self.ps.values():
            p.grad = None
        return (ocupa if cabe else None), filas * LARGO / s


def para(config: dict, ajustes: dict | None = None):
    """Qué taller toca con este modelo y, si es el grande, con el formato que dice la carrera."""
    if (ajustes or {}).get("formato") == "q4":
        from .aprender_pc import TallerPC
        return TallerPC
    return TallerGrande if modelos.familia(config).clase[0].endswith("_moe") else Taller

