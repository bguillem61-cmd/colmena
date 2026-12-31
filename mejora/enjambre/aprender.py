"""Lo que hace un equipo con su tarjeta: escribir respuestas, ponerles nota y sacar el gradiente. Las mismas cuentas que `entrenar/grpo.py`.

Aquí no se busca que dos tarjetas den los mismos bits: lo que tiene que ser idéntico en todos es el añadido, y de eso se
encarga la mesa. Así que se dejan las cuentas rápidas de la tarjeta y se elige al arrancar cuánto se calcula a la vez.

Para que rinda más: las respuestas las escribe `abierto/escribir.py`, que no deja huecos; al aprender, las capas solo se vuelven
a calcular cuando no caben; y el castigo por alejarse del original se mide en una de cada cuatro respuestas, contada por cuatro.
De media es el mismo castigo, y se ahorra leer las otras tres con el modelo original.
"""

from __future__ import annotations

import contextlib
import time
from collections import Counter

import numpy as np
import torch

from entrenar import entrenar as en
from entrenar import filtro
from entrenar import formatos as fo
from entrenar import grpo, lineal, modelos
from entrenar import modelo as mo
from entrenar import ruido as ru
from entrenar.plantilla import Fichero, Plantilla

from abierto.escribir import Escritor, Peticion

from . import paquetes as pq


class Taller:
    recordar = False  # con el modelo grande, si cabe (aprender_grande.py)

    def __init__(self, base, conf: dict, man: dict, sha: str, banco: dict, *, tipo="bf16", aparato="cuda", corrector=grpo.CORRECTOR, texto=None, fichas=None, filas=0,
                 acelerar=True):
        a = conf["ajustes"]
        self.a, self.d, self.man, self.sha, self.banco, self.azar = a, aparato, man, sha, banco, bytes.fromhex(conf["azar"])
        # De qué se aprende. «propia»: de la ficha que habría salido aquí; vale cuando escribe el mismo programa que aprende. «escrita»: de la que está escrita.
        self.escrita = a.get("objetivo") == "escrita"
        if texto is None:
            f = Fichero(base)
            texto, fichas = f.texto, f.fichas
        self.texto, self.corregir, self.mu = texto, grpo.cargar_corrector(corrector), ru.Muestreo.de_manifiesto(man)
        pl = Plantilla(man, fichas)
        self.ids, self.entradas = sorted(banco), {e: pl.entrada(x) for e, x in banco.items()}
        self.comunes = filtro.palabras_comunes(x["enunciado"] for x in banco.values())
        if aparato == "cuda":
            torch.backends.cuda.matmul.allow_tf32 = True
        self._cargar(base, tipo, filas, acelerar)
        self.ps = mo.parametros(self.m)
        self.formas = {n: tuple(p.shape) for n, p in self.ps.items()}
        if self.formas != {n: tuple(f) for n, f in conf["formas"].items()}:
            raise SystemExit("el añadido de la mesa no es para este modelo")
        self.prohibidas = man.get("prohibidas") or []
        self.proh = torch.tensor(sorted(self.prohibidas), dtype=torch.int64, device=aparato)
        c = mo.leer_config(base)
        self.a_la_vez, self.sin_ahorro, self._orden, self.hay_fichas = modelos.familia(c).a_la_vez, 0, {}, c.get("text_config", c)["vocab_size"]
        self._contar_filas()

    def _cargar(self, base, tipo: str, filas: int, acelerar: bool) -> None:
        """El modelo con su añadido, quien escribe y la última cuenta. El modelo grande lo hace de otra forma (aprender_grande.py)."""
        a = self.a
        self.m = mo.poner_anadido(mo.cargar_base(base, tipo, self.d), a["objetivos"], self.azar, a["r"], 2 * a["r"])
        self.esc = Escritor(self.m, self.man, filas, a["max_fichas"])
        self.sal = self.esc.sal
        if acelerar:
            lineal.acelerar(self.esc)

    # --- El añadido ---

    @torch.no_grad()
    def poner(self, plano: np.ndarray) -> None:
        t = torch.from_numpy(plano).to(self.d)
        i = 0
        for p in self.ps.values():
            p.copy_(t[i:i + p.numel()].view_as(p))
            i += p.numel()

    def _sacar_gradiente(self) -> np.ndarray:
        g = torch.cat([p.grad.flatten() for p in self.ps.values()]).to("cpu", torch.float32).numpy()
        for p in self.ps.values():
            p.grad = None
        return g

    # --- Un lote de huecos ---

    def ejercicio(self, i: int) -> str:
        """Qué ejercicio toca en el hueco número i desde el principio: el mismo orden sorteado que en grpo.py."""
        v, k = divmod(i, len(self.ids))
        if v not in self._orden:
            self._orden = {v: grpo.orden_ejercicios(self.ids, self.azar, (v + 1) * len(self.ids))[v * len(self.ids):]}
        return self._orden[v][k]

    def semillas(self, paso: int, j: int, e: str) -> list[int]:
        return [ru.semilla_intento(e, self.sha, (paso, fo.CERO, j), {paso: self.azar}, a) for a in range(self.a["respuestas"])]

    def notas(self, e: str, ys: list[dict]) -> tuple[list[int], Counter]:
        r, c = [], Counter()
        for y in ys:
            n = self.corregir(self.banco[e], self.texto(y["f"]))
            r.append(int(y["x"] == "eog" and bool(y["f"]) and bool(n.robusta) and bool(n.limpia)))
            c[y["x"]] += 1
            c["escritas"] += len(y["f"])
        return r, c

    def _filas(self, paso: int, huecos: list[dict], grupos: list[dict]) -> list[dict]:
        """Las respuestas de los grupos que enseñan algo, con su ventaja: ni todo bien ni todo mal, y sin datos de personas."""
        filas = []
        for h, g in zip(huecos, grupos):
            e = g["e"]
            if 0 < sum(g["n"]) < len(g["n"]):
                for a, (y, s, v) in enumerate(zip(g["r"], self.semillas(paso, h["j"], e), grpo.ventajas(g["n"]))):
                    if self.a.get("filtrar") == "no" or not filtro.dato_personal(self.texto(y["f"]), self.comunes):
                        filas.append({"e": e, "t": (paso, fo.CERO, h["j"]), "a": a, "x": self.entradas[e], "y": y["f"], "fin": y["x"] == "eog", "semilla": s,
                                      "ventaja": v, "g": g})
                        if self.escrita:  # se aprende de lo que está escrito, también de la ficha con la que terminó
                            filas[-1]["dadas"] = [*y["f"], *([y.get("z", self.man["fin"][0])] if y["x"] == "eog" else [])]
        return filas

    def _escribir(self, ps: list[Peticion]) -> list[dict]:
        r = self.esc.escribir(ps)
        self._soltar()
        return r

    def resolver(self, paso: int, huecos: list[dict]) -> tuple[dict, np.ndarray | None]:
        """Escribe, corrige y calcula. Devuelve lo que se cuenta a la mesa y la suma de gradientes, si la hay."""
        t0, es = time.time(), [self.ejercicio(h["i"]) for h in huecos]
        ys, por = self._escribir([Peticion(self.entradas[e], s) for h, e in zip(huecos, es) for s in self.semillas(paso, h["j"], e)]), self.a["respuestas"]
        t1, cuenta, grupos = time.time(), Counter(), []
        for k, e in enumerate(es):
            y = ys[k * por:(k + 1) * por]
            n, c = self.notas(e, y)
            cuenta += c
            grupos.append({"e": e, "r": y, "n": n})
        filas = self._filas(paso, huecos, grupos)
        g, z = self.gradiente(filas)
        self._soltar()
        for f in filas if not self.escrita else ():
            f["g"].setdefault("o", {})[str(f["a"])] = f["o"]
        cab = {"paso": paso, "huecos": huecos, "grupos": len({f["e"] for f in filas}), "posiciones": z["posiciones"], "leidas": sum(len(f["x"]) + len(f["y"]) for f in filas), "escritas": cuenta["escritas"],
               "hechas": len(es) * self.a["respuestas"], "bien": sum(sum(x["n"]) for x in grupos), "cortadas": cuenta["largo"] + cuenta["bucle"],
               "cambiadas": round(z["cambiadas"], 5), "kl": round(z["kl"], 6), "seg_escribir": round(t1 - t0, 2), "seg_aprender": round(time.time() - t1, 2),
               "respuestas": grupos}
        return cab, g

    def repasar(self, cab: dict) -> tuple[dict, np.ndarray | None]:
        """Rehace la cuenta de otro equipo con las respuestas que entregó: notas, fichas que habría elegido este y gradiente."""
        huecos, grupos = cab["huecos"], cab["respuestas"]
        es = [self.ejercicio(h["i"]) for h in huecos]
        # Una ficha que no existe para el programa entero, y en una tarjeta ya no hay quien lo levante: se mira antes.
        existen = all(max([*y["f"], y.get("z", 0)]) < self.hay_fichas for g in grupos for y in g["r"]) and all(max(o, default=0) < self.hay_fichas for g in grupos for o in g.get("o", {}).values())
        if es != [g["e"] for g in grupos] or any(len(g["r"]) != self.a["respuestas"] for g in grupos) or not existen:
            return {"cambiadas": 1.0, "notas_iguales": 0.0}, None
        mias = [self.notas(g["e"], g["r"])[0] for g in grupos]
        iguales = sum(a == b for x, g in zip(mias, grupos) for a, b in zip(x, g["n"])) / (len(es) * self.a["respuestas"])
        filas = self._filas(cab["paso"], huecos, [g | {"n": n} for g, n in zip(grupos, mias)])
        for f in filas:
            if not self.escrita:
                f["dadas"] = (f["g"].get("o") or {}).get(str(f["a"])) or []
            if len(f["dadas"]) != en.posiciones(f):
                return {"cambiadas": 1.0, "notas_iguales": iguales}, None
        g, z = self.gradiente(filas)
        return {"cambiadas": round(z["cambiadas"], 5), "notas_iguales": round(iguales, 4)}, g

    def _soltar(self) -> None:
        """Entre escribir y aprender la memoria se usa de otra forma: mejor empezar sin trozos sueltos."""
        if self.d == "cuda":
            torch.cuda.empty_cache()

    # --- Aprender ---

    def _ocultos(self, g: list[dict]):
        if not (ahorra := fichas_de(g) > self.sin_ahorro):
            mo.olvidar(self.m)
        with torch.enable_grad(), mo.ahorrando_memoria(self.m, self.recordar) if ahorra else contextlib.nullcontext():
            largo = max(len(f["x"]) + len(f["y"]) for f in g)
            ids = torch.tensor([f["x"] + f["y"] + [0] * (largo - len(f["x"]) - len(f["y"])) for f in g], device=self.d)
            h = mo.oculto(self.m, ids, use_cache=False).last_hidden_state
        return torch.cat([h[k, len(f["x"]) - 1:len(f["x"]) - 1 + en.posiciones(f)] for k, f in enumerate(g)])

    def _sorteo(self, g: list[dict], h):
        """(opciones que entraban, cuáles valen, lugar de la que sale, la que sale) en cada posición, con el azar público y las cuentas de aquí."""
        return en.sorteo_propio(self.sal, h, *en.donde(g, self.d), self.mu, self.proh)

    def _perdida(self, g: list[dict]) -> tuple:
        """Como `grpo.perdida`. Con `dadas`, el objetivo de cada posición es el que apuntó el equipo que se repasa."""
        h = self._ocultos(g)
        ids, dentro, lugar, o = self._sorteo(g, h)
        y = torch.tensor([t for f in g for t in [*f["y"], *([-1] if en.posiciones(f) > len(f["y"]) else [])]], device=self.d)
        otras, vale = (o != y) & (y >= 0), torch.ones(len(o), device=self.d)
        if "dadas" in g[0]:
            dadas = torch.tensor([t for f in g for t in f["dadas"]], device=self.d)
            otras |= dadas != o
            esta = (ids == dadas[:, None]) & dentro
            lugar, vale, o = esta.to(torch.int64).argmax(-1), esta.any(-1).float(), dadas
        lp = mo.log_en_conjunto(self.sal.de(h, ids), dentro, self.mu.temp)
        propia = lp.gather(-1, lugar[:, None])[:, 0]
        razon = torch.exp(propia - propia.detach())
        A = torch.cat([torch.full((en.posiciones(f),), f["ventaja"], dtype=torch.float32) for f in g]).to(self.d) * vale
        l, kl = -razon * A, 0.0
        cada = self.a["kl_cada"]
        lejos = [f for f in g if (f["t"][2] + f["a"]) % cada == 0] if self.a["kl"] else []
        if lejos:
            de = torch.cat([torch.full((en.posiciones(f),), any(f is x for x in lejos)) for f in g]).to(self.d)
            with torch.no_grad(), self.m.disable_adapter():
                lb = mo.log_en_conjunto(self.sal.de(en.ocultos_respuesta(self.m, lejos, self.d), ids[de]), dentro[de], self.mu.temp)
            k = cada * torch.where(dentro[de], lp[de].exp() * (lp[de] - lb), torch.zeros_like(lb)).sum()
            l, kl = l.sum() + self.a["kl"] * k, float(k.detach())
        i, lista = 0, o.tolist()
        for f in g:
            f["o"], i = lista[i:i + en.posiciones(f)], i + en.posiciones(f)
        return l.sum(), kl, int(otras.sum())

    def gradiente(self, filas: list[dict]) -> tuple[np.ndarray | None, dict]:
        """Suma, sin dividir, de los gradientes de todas las posiciones. La mesa divide por las posiciones de todos los equipos."""
        n, kl, otras = sum(map(en.posiciones, filas)), 0.0, 0
        if not filas:
            return None, {"posiciones": 0, "kl": 0.0, "cambiadas": 0.0}
        while True:
            try:
                kl, otras = 0.0, 0
                for g in en.grupos(filas, self.a_la_vez):
                    l, k, c = self._perdida(g)
                    l.backward()
                    kl, otras = kl + k, otras + c
                    del l
                return self._sacar_gradiente(), {"posiciones": n, "kl": kl / n, "cambiadas": otras / n}
            except torch.cuda.OutOfMemoryError:
                if not self.sin_ahorro and self.a_la_vez <= 512:
                    raise
            for p in self.ps.values():  # fuera del «except»: hasta aquí el error sujeta la memoria
                p.grad = None
            self.sin_ahorro, self.a_la_vez = (self.sin_ahorro * 2 // 3, self.sin_ahorro * 2 // 3) if self.sin_ahorro > 600 else (0, 2048 if self.sin_ahorro else self.a_la_vez // 2)
            self._soltar()
            print(f"no cabe en la memoria: aprendo con {self.a_la_vez} fichas a la vez", flush=True)

    # --- Cuánto cabe ---

    def _contar_filas(self) -> int:
        """Las respuestas que se escriben a la vez y los ejercicios que hacen falta para que la tarjeta empiece llena."""
        filas = self.esc.caben(max(map(len, self.entradas.values())) + self.a["max_fichas"])
        self.llena = max(1, -(-filas // self.a["respuestas"]))
        return filas

    def afinar(self, avisar=print) -> None:
        """Mide cuánto ocupa aprender una ficha y elige cuántas caben sin volver a calcular. Las respuestas a la vez las elige el escritor."""
        if self.d == "cpu":
            return
        e = max(self.ids, key=lambda e: len(self.entradas[e]))
        x = (self.entradas[e] * 200)[:200]
        self.sin_ahorro = 10**9
        torch.cuda.empty_cache()
        torch.cuda.reset_peak_memory_stats()
        antes, fila = torch.cuda.memory_allocated(), {"e": e, "t": (0, fo.CERO, 0), "a": 0, "x": x, "y": x, "fin": True, "semilla": 1, "ventaja": 1.0}
        self.gradiente([fila])
        por_ficha = (torch.cuda.max_memory_allocated() - antes) / 400
        torch.cuda.empty_cache()
        caben = int(torch.cuda.mem_get_info()[0] * 0.8 / por_ficha)
        # Sin volver a calcular va un tercio más deprisa, pero con menos de 600 fichas a la vez la tarjeta espera al procesador.
        self.sin_ahorro, self.a_la_vez = (caben, caben) if caben >= 600 else (0, self.a_la_vez)
        filas = self._contar_filas()
        avisar(f"al aprender, {por_ficha / 1e6:.1f} MB por ficha: {self.a_la_vez} a la vez{'' if self.sin_ahorro else ' ahorrando memoria'}; "
               f"al escribir, {filas} respuestas a la vez")


def fichas_de(g: list[dict]) -> int:
    return len(g) * max(len(f["x"]) + len(f["y"]) for f in g)


def plano_de(taller: Taller) -> np.ndarray:
    return np.concatenate([p.detach().to("cpu", torch.float32).numpy().reshape(-1) for p in taller.ps.values()])


def igual_que_la_mesa(taller: Taller, conf: dict) -> bool:
    """El añadido de partida es el mismo que ha calculado la mesa sin PyTorch."""
    return pq.huella(plano_de(taller)) == pq.huella(pq.plano_inicial({n: tuple(f) for n, f in conf["formas"].items()}, bytes.fromhex(conf["azar"])))
