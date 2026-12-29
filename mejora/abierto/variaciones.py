"""Suma de notas: miles de variaciones pequeñas del modelo, cada una nacida de una semilla, y un paso que las suma todas.

Una variación es un vector por capa (las 31 a las que el motor sabe sumar uno: 31 × 2.560 números en Qwen3.5-4B) hecho solo de
signos + y -, del tamaño de una fracción de lo que esa capa saca normalmente. Se prueba en pareja, sumada y restada, con los mismos
ocho ejercicios y el mismo azar. No se elige ninguna: el centro es la suma de todas, cada una pesada por la diferencia de aciertos
de su pareja. De cada una basta guardar su número y sus dos notas: cualquiera puede rehacer la suma.

1. Prueba de tamaños: tres, con los mismos ejercicios. Se queda el mayor que no estropea al modelo, porque cuanto mayor es la
   variación, más se nota en la nota lo que ayuda.
2. Bloques de parejas alrededor del centro, que se va moviendo. Un bloque empieza sin esperar a los últimos del anterior.
3. Con la dirección ya fija, cuánto avanzar: unas cuantas distancias con los mismos ejercicios nuevos y una parábola. Si lo mejor
   es no moverse, se queda el modelo original.
"""

from __future__ import annotations

import hashlib
import itertools
import time

import numpy as np
import torch

from entrenar import formatos as fo
from entrenar import grpo

BLOQUES = 3  # los que puede haber a medias


def argumentos(p) -> None:
    g = p.add_argument_group("variaciones")
    # Partes del tamaño normal de la salida de cada capa. Nadie ha publicado cuál va bien para un vector por capa (estudio.md): hay que probar.
    # En pesos enteros se usa 0,001-0,002 (arXiv 2509.24372 y CoPES con Qwen3.5-4B), un 10-20 % de los de este modelo, que miden
    # 0,007-0,016 (medido en el fichero); lo que cada capa añade es una parte de lo que ya lleva, y de ahí 2-10 %.
    g.add_argument("--tamanos", type=lambda s: sorted(map(float, s.split(","))), default=[0.02, 0.05, 0.1])
    g.add_argument("--parejas", type=int, default=64, help="por bloque; CoPES usa 40 variaciones × 64 ejercicios por paso, parecido a 64 × 2 × 8 × 2,5")
    g.add_argument("--por-pareja", type=int, default=8, help="ejercicios de cada pareja")
    g.add_argument("--peso", choices=("pareja", "rangos"), default="pareja")
    g.add_argument("--alcance", type=float, default=1.0, help="hasta dónde se aleja el centro mientras se busca, en tamaños de variación")
    g.add_argument("--distancias", type=lambda s: sorted(map(float, s.split(","))), default=[0, 0.5, 1, 2, 3], help="las que se prueban al final, en tamaños")
    g.add_argument("--caida", type=float, default=0.05, help="lo que puede bajar el acierto medio con un tamaño para seguir valiendo")


def signos(azar: bytes, bloque: int, i: int, n: int) -> np.ndarray:
    """La variación i de un bloque: n signos sacados de SHAKE-128, iguales en cualquier máquina."""
    b = hashlib.shake_128(b"abierto/variacion" + azar + bloque.to_bytes(4, "big") + i.to_bytes(4, "big")).digest((n + 7) // 8)
    return np.unpackbits(np.frombuffer(b, np.uint8))[:n].astype(np.float32) * 2 - 1


def pesos(notas: np.ndarray, modo: str) -> np.ndarray:
    """notas: [parejas, 2] con los aciertos de sumar y restar. Cuánto empuja cada pareja, y hacia qué lado."""
    if modo == "rangos":
        x = notas.reshape(-1)
        puesto = (x[:, None] > x).sum(1) + 0.5 * (x[:, None] == x).sum(1)  # los empates comparten puesto
        notas = (puesto / len(x)).reshape(-1, 2)
    return (notas[:, 0] - notas[:, 1]).astype(np.float32)


def distancia(x, f) -> float:
    """El mejor punto de la parábola que pasa cerca de los aciertos f medidos a las distancias x, sin salirse de lo probado."""
    x, f = np.asarray(x, float), np.asarray(f, float)
    if len(x) < 3:
        return float(x[f.argmax()])
    a, b, _ = np.polyfit(x, f, 2)
    fino = np.linspace(x.min(), x.max(), 301)
    return float(fino[(a * fino**2 + b * fino).argmax()])


class Busqueda:
    def __init__(self, t, a, reloj, sal):
        self.t, self.a, self.reloj, self.sal = t, a, reloj, sal
        capas = t.m.model.layers
        self.capas, self.ancho = len(capas) - 1, t.m.config.hidden_size
        self.n = self.capas * self.ancho
        orden = grpo.orden_ejercicios(sorted(t.banco), t.azar, max(4000, 2 * len(t.banco)))
        self.turno = itertools.cycle(orden)
        self.escala = t.esc.medir_capas([t.entradas[e] for e in orden[:24]]).cpu().numpy().astype(np.float32)
        self.suma, self.registro, self.diario = np.zeros(self.n, np.float32), [], []
        self.tamano = a.tamanos[-1]
        self.sitio = torch.zeros(BLOQUES * 2 * a.parejas, self.capas, self.ancho, dtype=t.m.model.embed_tokens.dt, device=t.d)
        self.faltan, self.hechas = {}, []  # (bloque, pareja) -> [aciertos sumando, restando, respuestas que faltan]
        self.ocupado = [0] * BLOQUES  # respuestas en marcha de cada bloque
        self.bloque = 0

    def en_capas(self, v: np.ndarray) -> np.ndarray:
        return v.reshape(-1, self.capas, self.ancho) * self.escala[:, None]

    def centro(self, cuanto: float) -> np.ndarray:
        """La suma, puesta a `cuanto` tamaños de distancia del modelo original."""
        r = float(np.sqrt((self.suma**2).mean()))
        return self.suma * (cuanto * self.tamano / r) if r else self.suma

    def poner_bloque(self, parejas: list[tuple[float, list[str]]], centro: np.ndarray) -> list:
        """Peticiones de un bloque: cada pareja es (tamaño, ejercicios)."""
        b, hueco = self.bloque, self.bloque % BLOQUES
        v = np.stack([centro + s * tam * signos(self.t.azar, b, i, self.n) for i, (tam, _) in enumerate(parejas) for s in (1, -1)])
        donde = hueco * 2 * self.a.parejas
        self.sitio[donde:donde + len(v)] = torch.from_numpy(self.en_capas(v)).to(self.sitio)
        self.t.esc.vectores = self.sitio
        r = []
        for i, (tam, es) in enumerate(parejas):
            self.faltan[b, i] = [0, 0, 2 * len(es)]
            for e in es:
                for lado in (0, 1):
                    self.pedidas.append((b, i, tam, lado, e))
                    r.append(self.t.pedir(e, 1 + b, var=donde + 2 * i + lado))
        self.ocupado[hueco] = len(r)
        self.bloque += 1
        return r

    def al_acabar(self, k: int, y: dict) -> None:
        b, i, tam, lado, e = self.pedidas[k]
        x = self.faltan[b, i]
        x[lado] += self.t.nota(e, y)
        x[2] -= 1
        self.ocupado[b % BLOQUES] -= 1
        if not x[2]:
            self.hechas.append((b, i, tam, x[0], x[1]))
            del self.faltan[b, i]

    def sumar(self, hechas: list) -> None:
        if hechas:
            w = pesos(np.array([[h[3], h[4]] for h in hechas], np.float32) / self.a.por_pareja, self.a.peso)
            for (b, i, tam, *_), x in zip(hechas, w):
                self.suma += x * tam * signos(self.t.azar, b, i, self.n)
            self.registro += [list(h) for h in hechas]
            fo.guardar_jsonl(self.sal / "parejas.jsonl", self.registro)

    def escribir(self, peticiones, **kw) -> None:
        self.t.esc.escribir(peticiones, al_acabar=self.al_acabar, **kw)

    def ejercicios(self) -> list[str]:
        return list(itertools.islice(self.turno, self.a.por_pareja))

    def probar_tamanos(self) -> dict:
        """Todos los tamaños con los mismos ejercicios."""
        ts, self.pedidas = self.a.tamanos, []
        grupos = [self.ejercicios() for _ in range(max(1, self.a.parejas // len(ts)))]
        self.reloj.dice = "probando tamaños"
        self.escribir(self.poner_bloque([(x, es) for es in grupos for x in ts][:self.a.parejas], self.suma), hasta=self.reloj.fin)
        hechas, self.hechas, self.faltan = self.hechas, [], {}
        n = 2 * self.a.por_pareja
        ac = {x: float(np.mean([(h[3] + h[4]) / n for h in hechas if h[2] == x] or [0])) for x in ts}
        dif = {x: float(np.mean([abs(h[3] - h[4]) / self.a.por_pareja for h in hechas if h[2] == x] or [0])) for x in ts}
        self.tamano = max(x for x in ts if ac[x] >= ac[ts[0]] - self.a.caida)
        self.sumar([h for h in hechas if h[2] <= self.tamano])
        self.ocupado = [0] * BLOQUES
        print("tamaños: " + "; ".join(f"{x:g} acierta el {100 * ac[x]:.1f} % (diferencia media de la pareja {100 * dif[x]:.0f})" for x in ts) + f". Sigo con {self.tamano:g}", flush=True)
        return {"aciertos": ac, "diferencias": dif, "elegido": self.tamano}

    def buscar(self, hasta: float) -> None:
        self.pedidas = []

        def mas():
            if time.monotonic() >= hasta:
                return None
            if self.ocupado[self.bloque % BLOQUES]:
                return []
            hechas, self.hechas = self.hechas, []
            self.sumar(hechas)
            if hechas:
                n = 2 * self.a.por_pareja
                self.diario.append({"parejas": len(self.registro), "aciertos": sum(h[3] + h[4] for h in hechas) / (n * len(hechas)), "parte": round(self.reloj.parte(), 3)})
                self.reloj.dice = f"{len(self.registro)} parejas sumadas; las variaciones aciertan el {100 * self.diario[-1]['aciertos']:.1f} %"
            return self.poner_bloque([(self.tamano, self.ejercicios()) for _ in range(self.a.parejas)], self.centro(self.a.alcance * self.reloj.parte() ** 0.5))
        self.escribir(mas() or [], mas=mas, hasta=hasta)
        self.sumar(self.hechas)
        self.hechas, self.faltan, self.ocupado = [], {}, [0] * BLOQUES

    def medir_distancias(self) -> dict:
        """Las distancias, con los mismos ejercicios y el mismo azar, hasta que se acabe el tiempo."""
        xs, notas, self.reloj.dice = self.a.distancias, {}, "midiendo cuánto avanzar"
        self.t.esc.vectores = torch.from_numpy(np.concatenate([self.en_capas(self.centro(x)) for x in xs])).to(self.sitio)
        pedidas = []

        def mas():
            es = list(itertools.islice(self.turno, 32))
            pedidas.extend((e, k) for e in es for k in range(len(xs)))
            return [self.t.pedir(e, 1 << 20, var=k, tanda=len(pedidas)) for e in es for k in range(len(xs))] if len(pedidas) <= 4000 else None

        def al_acabar(i, y):
            e, k = pedidas[i]
            notas.setdefault(e, {})[k] = self.t.nota(e, y)
        self.t.esc.escribir(mas(), mas=mas, al_acabar=al_acabar, hasta=self.reloj.fin)
        m = [[v[k] for k in range(len(xs))] for v in notas.values() if len(v) == len(xs)]
        ac = np.mean(m, 0).tolist() if m else [0.0] * len(xs)
        mejor = distancia(xs, ac) if m else 0.0
        print("distancias: " + "; ".join(f"{x:g} acierta el {100 * f:.1f} %" for x, f in zip(xs, ac)) + f" ({len(m)} ejercicios). Me quedo a {mejor:.2f}", flush=True)
        return {"distancias": xs, "aciertos": ac, "ejercicios": len(m), "elegida": mejor}


def preparar(t, a, reloj, sal) -> dict:
    q = Busqueda(t, a, reloj, sal)
    prueba = q.probar_tamanos()
    q.buscar(reloj.ini + 0.9 * reloj.total)  # el último 10 % es para la distancia
    final = q.medir_distancias()
    t.esc.vectores = None
    v = q.en_capas(q.centro(final["elegida"]))[0]
    np.save(sal / "vector.npy", v)
    fo.guardar_json(sal / "busqueda.json", {"tamanos": prueba, "distancias": final, "bloques": q.diario, "escala": q.escala.tolist()})
    return {"parejas": len(q.registro), "tamano": q.tamano, "distancia": final["elegida"], "numeros": q.n, "peso": a.peso}


def cargar(t, res: dict, dir_) -> None:
    if res["distancia"]:
        t.esc.vectores = torch.from_numpy(np.load(dir_ / "vector.npy"))[None].to(t.d, t.m.model.embed_tokens.dt)
