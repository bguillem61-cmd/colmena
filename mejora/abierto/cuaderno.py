"""Cuaderno de ejemplos: para cada tipo de ejercicio, dos ejemplos cortos y resueltos que la IA lee antes de contestar.

No lleva ni una palabra que no sea un ejercicio de la bolsa o una respuesta del propio modelo que el corrector ha dado por buena:
no hay instrucciones escritas por nadie. Se busca en tres rondas, con ejercicios distintos en cada una:

1. Resolver ejercicios de cada tipo, cortando las respuestas largas, hasta tener unas cuantas buenas y cortas.
2. Probar ocho parejas de ejemplos con los mismos ejercicios, que también contesta la IA sin ellas.
3. Confirmar la mejor con ejercicios nuevos. Es obligatoria: la mejor de 20 inútiles parece ganar 19 puntos con 30 ejercicios
   (estudio.md). Solo entra en el cuaderno la que gana aquí a contestar sin ejemplos.

Al contestar se reconoce el tipo por lo que se parecen los enunciados, sin mirar la etiqueta. Si no se parece a ninguno, no hay ejemplos.
"""

from __future__ import annotations

import re
import time
import zlib
from collections import defaultdict

import numpy as np

from comun.aleatorio import Azar
from entrenar import filtro, grpo
from entrenar import formatos as fo

# Partes del tiempo: resolver, probar y lo que queda para confirmar. 8 parejas y ninguna × 64 son 576 respuestas por tipo; confirmar, 400.
HASTA_RESOLVER, HASTA_PROBAR = 0.1, 0.6
POCOS = 24  # ejercicios por candidata: si no dan los minutos para tantos, se prueban menos candidatas
FICHAS = 350  # por respuesta, para calcular cuántas darán tiempo: 279 de media con tope de 400 (98 respuestas medidas) y algo más con 1.024
NINGUNA = -1  # la IA sin ejemplos


def argumentos(p) -> None:
    g = p.add_argument_group("cuaderno")
    # Los números son del director (decisiones.md, 3.B) y del crítico (400 fichas por pareja). Si no caben en los minutos, se hacen los que quepan.
    g.add_argument("--candidatas", type=int, default=8, help="parejas de ejemplos por tipo")
    g.add_argument("--por-candidata", type=int, default=64, help="ejercicios con los que se prueba cada una")
    g.add_argument("--confirmar", type=int, default=200, help="ejercicios nuevos para la mejor")
    g.add_argument("--largo-ejemplos", type=int, default=400, help="fichas de los dos ejemplos juntos, como mucho")
    g.add_argument("--exigir", type=float, default=0.0, help="errores típicos por encima de cero que tiene que ganar la mejor al confirmarla; 1.96 = margen del 95 %%")


# --- Reconocer el tipo de un enunciado ---

DIM, TROZO, FIJO = 1 << 16, 4, 0.8
# Parte de la instrucción de un tipo que tiene que llevar un enunciado. Medido con el banco es-1, 40 enunciados por tipo: acierta el tipo de
# 584 de 588 enunciados nuevos y del 88 % de los que dicen lo mismo con otras palabras (otras_frases.jsonl).
UMBRAL = 0.6


def _trozos(texto: str) -> np.ndarray:
    """Qué trozos de cuatro letras lleva. Todas las cifras cuentan igual: importa la forma, no los números."""
    t = re.sub(r"\s+", " ", re.sub(r"\d+", "0", texto.lower()))
    v = np.zeros(DIM, np.float32)
    v[[zlib.crc32(t[i:i + TROZO].encode()) % DIM for i in range(max(1, len(t) - TROZO + 1))]] = 1
    return v


class Reconocedor:
    """De cada tipo se queda con lo que se repite en casi todos sus enunciados (la instrucción) y olvida lo que cambia (los datos).

    Un enunciado es del tipo del que lleva más instrucción, si lleva bastante. Cuentan más los trozos que salen en pocos tipos.
    """

    def __init__(self, ejemplos: list[tuple[str, str]]):
        self.tipos = sorted({f for f, _ in ejemplos})
        fijo = np.stack([np.mean([_trozos(t) for g, t in ejemplos if g == f], 0) >= FIJO for f in self.tipos])
        W = fijo * (np.log((1 + len(self.tipos)) / (1 + fijo.sum(0))) + 1)
        self.W = (W / np.maximum(W.sum(1, keepdims=True), 1e-9)).astype(np.float32)

    def tipo(self, texto: str) -> str | None:
        s = self.W @ _trozos(texto)
        k = int(s.argmax())
        return self.tipos[k] if s[k] >= UMBRAL else None


# --- Hacer el cuaderno ---


class Tipo:
    def __init__(self, ids: list[str]):
        self.ids, self.van = ids, 0  # en orden sorteado; ninguna ronda repite ejercicio
        self.buenas: list[tuple[int, str, str]] = []  # (fichas de ese ejemplo solo, ejercicio, respuesta)
        self.candidatas: list[list[tuple[str, str]]] = []
        self.quedan: list[int] = []  # candidatas que siguen
        self.notas = [defaultdict(dict), defaultdict(dict)]  # por ronda: ejercicio -> {candidata: bien}

    def siguientes(self, n: int) -> list[str]:
        r, self.van = self.ids[self.van:self.van + n], self.van + n
        return r

    def ganancia(self, ronda: int, c: int) -> tuple[float, float, int]:
        """(aciertos de más sobre no llevar ejemplos, error típico, ejercicios), con los mismos ejercicios."""
        d = np.array([x[c] - x[NINGUNA] for x in self.notas[ronda].values() if c in x and NINGUNA in x], float)
        return (float(d.mean()), float(d.std() / len(d) ** 0.5), len(d)) if len(d) else (0.0, 0.0, 0)


def candidatas(buenas: list, cuantas: int, largo: int, mide, z: Azar) -> list[list[tuple[str, str]]]:
    """Parejas al azar entre las respuestas buenas más cortas. Si no hay bastantes que quepan, se completan con ejemplos sueltos."""
    cortas = [(e, r) for n, e, r in sorted(buenas) if n <= largo][:3 * cuantas]
    dos = [x for x in z.mezclar([[a, b] for i, a in enumerate(cortas) for b in cortas[i + 1:]]) if mide(x) <= largo][:cuantas]
    return dos + [[x] for x in cortas][:cuantas - len(dos)]


def preparar(t, a, reloj, sal) -> dict:
    por, tipos = defaultdict(list), {}
    for e in grpo.orden_ejercicios(sorted(t.banco), t.azar, len(t.banco)):
        por[t.banco[e]["familia"]].append(e)
    tipos = {f: Tipo(ids) for f, ids in sorted(por.items())}
    texto = lambda e: t.banco[e]["enunciado"]
    mide = lambda ejs: len(t.antes([(texto(e), r) for e, r in ejs]))
    pedidas: list[tuple] = []

    # 1. Resolver. Una respuesta de más de medio cuaderno no puede ser un ejemplo: se corta ahí.
    def resolver():
        if reloj.parte() >= HASTA_RESOLVER:
            return None
        pendientes = [e for f, x in tipos.items() if sum(n <= a.largo_ejemplos // 2 for n, *_ in x.buenas) < a.candidatas and x.van < len(x.ids) // 3 for e in x.siguientes(4)]
        pedidas.extend(pendientes)
        reloj.dice = f"resolviendo: {sum(len(x.buenas) for x in tipos.values())} respuestas buenas y cortas de {len(pedidas)}"
        return [t.pedir(e, 1, tope=a.largo_ejemplos // 2) for e in pendientes] or None

    def resuelto(i, y):
        e, r = pedidas[i], t.texto(y["f"])
        if t.nota(e, y) and not filtro.dato_personal(r, t.comunes):
            tipos[t.banco[e]["familia"]].buenas.append((mide([(e, r)]), e, r))
    ini, antes_de = time.monotonic(), t.esc.escritas
    t.esc.escribir(resolver() or [], mas=resolver, al_acabar=resuelto, hasta=reloj.ini + (HASTA_RESOLVER + 0.03) * reloj.total)
    ritmo = (t.esc.escritas - antes_de) / max(1e-3, time.monotonic() - ini)  # fichas por segundo

    # 2. Probar candidatas
    vivos = {f: x for f, x in tipos.items() if x.buenas}
    por_tipo = ritmo / FICHAS * (HASTA_PROBAR - reloj.parte()) * reloj.total / max(1, len(vivos))
    cuantas = max(2, min(a.candidatas, int(por_tipo / POCOS) - 1))
    for f, x in vivos.items():
        x.candidatas = candidatas(x.buenas, cuantas, a.largo_ejemplos, mide, Azar("abierto/ejemplos", t.azar, f))
        x.quedan = list(range(len(x.candidatas)))
    vivos = {f: x for f, x in vivos.items() if x.candidatas}
    antes = {(f, c): t.antes([(texto(e), r) for e, r in ejs]) for f, x in vivos.items() for c, ejs in enumerate(x.candidatas)}

    def ronda(n: int, que: str, tope: int, fin: float):
        """Un ejercicio más de cada tipo para todas las que siguen y para la IA sin ejemplos, hasta que se acabe el tiempo o los ejercicios."""
        pedidas.clear()
        hechos = [0]

        def mas():
            if hechos[0] >= tope or time.monotonic() >= fin:
                return None
            nuevas = [(f, c, e) for f, x in vivos.items() if x.quedan for e in x.siguientes(1) for c in (NINGUNA, *x.quedan)]
            pedidas.extend(nuevas)
            hechos[0] += 1
            reloj.dice = f"{que}: ejercicio {hechos[0]} de {tope} de cada tipo"
            return [t.pedir(e, 2 + n, entrada=None if c == NINGUNA else t.con(antes[f, c], t.entradas[e]), tanda=hechos[0]) for f, c, e in nuevas] or None

        def acabada(i, y):
            f, c, e = pedidas[i]
            vivos[f].notas[n][e][c] = int(t.nota(e, y))
        t.esc.escribir(mas() or [], mas=mas, al_acabar=acabada, hasta=fin)
    ronda(0, f"probando hasta {cuantas} candidatas por tipo", a.por_candidata, reloj.ini + HASTA_PROBAR * reloj.total)
    # 3. Confirmar la mejor de cada tipo
    for x in vivos.values():
        x.quedan = sorted(x.quedan, key=lambda c: (-x.ganancia(0, c)[0], c))[:1]
    ronda(1, "confirmando", a.confirmar, reloj.fin)

    libro, todo = {}, {}
    for f, x in tipos.items():
        fila = lambda n, c: dict(zip(("gana", "error", "ejercicios"), x.ganancia(n, c)))
        todo[f] = {"buenas": len(x.buenas), "candidatas": [{"ejemplos": [[texto(e), r] for e, r in ejs], "ejercicios": [e for e, _ in ejs], "prueba": fila(0, c),
                                                            "confirma": fila(1, c) if c in x.quedan else None} for c, ejs in enumerate(x.candidatas)]}
        for c in x.quedan:
            gana, error, _ = x.ganancia(1, c)
            if gana > a.exigir * error and gana > 0:
                libro[f] = todo[f]["candidatas"][c]
    z = Azar("abierto/indice", t.azar)
    indice = [[f, texto(e)] for f, x in tipos.items() for e in z.mezclar(x.ids)[:40]]
    fo.guardar_json(sal / "pruebas.json", todo)
    fo.guardar_json(sal / "cuaderno.json", {"tipos": libro, "indice": indice})
    # Con todas las que se confirmaron, entren o no: contar solo las que entran sería contar la suerte.
    ganan = [x.ganancia(1, c)[0] for x in vivos.values() for c in x.quedan]
    print(f"cuaderno: ejemplos para {len(libro)} de {len(tipos)} tipos; al confirmar las {len(ganan)} mejores, ganan de media {100 * np.mean(ganan or [0]):.1f} puntos", flush=True)
    return {"tipos": len(tipos), "con_ejemplos": len(libro), "candidatas_por_tipo": cuantas, "fichas_por_segundo": round(ritmo)}


class Cuaderno:
    def __init__(self, t, dir_):
        import json
        c = json.loads((dir_ / "cuaderno.json").read_text(encoding="utf-8"))
        self.rec = Reconocedor(c["indice"])
        self.ejemplos = {f: x["ejemplos"] for f, x in c["tipos"].items()}
        self.antes = {f: t.antes(x) for f, x in self.ejemplos.items()}

    def de(self, ejercicio: dict) -> tuple[str | None, list[int]]:
        """(tipo reconocido, fichas de sus ejemplos). Nunca se da como ejemplo este mismo ejercicio ya resuelto."""
        f = None if ejercicio.get("sistema") else self.rec.tipo(ejercicio["enunciado"])
        if f not in self.ejemplos or any(e.strip() == ejercicio["enunciado"].strip() for e, _ in self.ejemplos[f]):
            return f, []
        return f, self.antes[f]
