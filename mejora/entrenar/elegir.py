"""Regla pública que decide con qué ejercicios y con qué intentos se entrena. Mismos ficheros, mismos datos.

Manda el sorteo, no quien entrega: las tareas de cada ejercicio (turno, nodo, hueco) se ordenan con el azar de una
ronda de drand POSTERIOR a todas ellas, y en ese sorteo entran todas las repartidas, entregadas o no. Si sale una
que nadie entregó, no se salta: se escribe en `faltan.jsonl` y cualquiera la repite, porque su semilla es pública.
Así nadie gana nada callándose un intento.

1. Fuera los ejercicios reservados, de origen dudoso o con posibles datos personales.
2. Se cuentan los aciertos de los 8 primeros intentos según el sorteo. Una respuesta cortada o en bucle es un fallo.
3. De 1 a 7 aciertos: el ejercicio se puede aprender comparando (`aprendibles.jsonl`, para grpo.py).
4. De 1 a 6: sus 2 primeros aciertos, sin repetir y aprobados por el repaso, van al brazo de control (`datos.jsonl`),
   con 80 filas como mucho por tipo de ejercicio.
5. Filas de recuerdo: los 2 primeros intentos terminados de cada pregunta general, sin corregir.

También escribe el placebo: los mismos ejercicios con intentos sacados a sorteo, acertados o no.
En todas las filas el objetivo es `v`, la ficha que eligió el propio modelo al repasar.

    python -m entrenar.elegir --base /base --manifiesto man.json --banco banco.jsonl --asignadas tareas.jsonl \\
        --intentos ... --azar-sorteo C/ciclo.json --salida datos/        -> por_repasar.jsonl, aprendibles.jsonl
    (y otra vez con --revisiones ... cuando estén repasados)               -> datos.jsonl, placebo.jsonl
"""

from __future__ import annotations

import argparse
import hashlib
import json
from collections import Counter, defaultdict
from pathlib import Path

from . import filtro
from . import formatos as fo
from .grpo import CORRECTOR, cargar_corrector
from .plantilla import Fichero, Plantilla, leer_manifiesto

PRIMEROS, MIN_ACIERTOS, MAX_CONTROL, MAX_APRENDIBLE, POR_EJERCICIO, POR_TIPO = 8, 1, 6, 7, 2, 80
RECUERDO = "recuerdo"  # corrector de las preguntas generales, que no se corrigen


class Faltan(Exception):
    """Tareas que han salido en el sorteo y nadie ha entregado."""

    def __init__(self, tareas):
        super().__init__(f"faltan {len(tareas)} tareas por repetir")
        self.tareas = sorted(tareas)


def orden_tareas(tareas, azar: bytes) -> list[tuple]:
    """Orden de las tareas de un ejercicio: lo decide un azar que nadie conocía cuando se hicieron."""
    return sorted(set(tareas), key=lambda t: hashlib.sha256(b"rv1/mejora/tareas" + azar + fo.linea(list(t)).encode()).digest())


class Eleccion:
    """Aplica la regla a unos intentos. `marcas` se calcula aquí mismo con el corrector del banco."""

    def __init__(self, banco: dict, asignadas, intentos: dict, azar: bytes, corregir, texto):
        self.banco, self.intentos, self.azar, self.porque = banco, intentos, azar, Counter()
        por_ejercicio = defaultdict(list)
        for e, t in asignadas:
            if e not in banco:
                raise ValueError(f"tarea de un ejercicio que no está en el banco: {e}")
            por_ejercicio[e].append(t)
        sobran = set(intentos) - {(e, t) for e, ts in por_ejercicio.items() for t in ts}
        if sobran:
            raise ValueError(f"{len(sobran)} tareas entregadas que nadie había repartido, como {sorted(sobran)[0]}")
        self.orden = {e: orden_tareas(ts, azar) for e, ts in sorted(por_ejercicio.items())}
        self.comunes = filtro.palabras_comunes(x["enunciado"] for x in banco.values())
        fuera = {e: m for e in self.orden if (m := filtro.motivo(banco[e], self.comunes))}
        self.porque.update(f"fuera: {m}" for m in fuera.values())
        self.ejercicios = [e for e in self.orden if e not in fuera]
        self._corregir, self._texto, self._marcas = corregir, texto, {}
        self._pedir((e, self.orden[e][0]) for e in self.ejercicios)

    def _pedir(self, tareas) -> None:
        falta = {t for t in tareas if t not in self.intentos}
        if falta:
            raise Faltan(falta)

    def bien(self, e: str, t: tuple, a: int) -> bool:
        k = (e, t, a)
        if k not in self._marcas:
            y = self.intentos[e, t][a]
            n = self._corregir(self.banco[e], self._texto(y["f"])) if acabado(y) else None
            self._marcas[k] = bool(n and n.robusta and n.limpia)
        return self._marcas[k]

    def marcas(self) -> list[dict]:
        return [{"e": e, "t": t, "a": a, "ok": self.bien(e, t, a)} for (e, t), ys in sorted(self.intentos.items())
                if self.banco[e]["corrector"] != RECUERDO for a in range(len(ys))]

    def aciertos(self, e: str) -> int:
        """Aciertos entre los 8 primeros intentos del sorteo."""
        t = self.orden[e][0]
        if len(self.intentos[e, t]) < PRIMEROS:
            raise ValueError(f"{e}: la tarea {t} no trae sus {PRIMEROS} intentos")
        return sum(self.bien(e, t, a) for a in range(PRIMEROS))

    def _corregibles(self):
        return (e for e in self.ejercicios if self.banco[e]["corrector"] != RECUERDO)

    def aprendibles(self) -> list[dict]:
        r = [{"e": e, "aciertos": n} for e in self._corregibles() if MIN_ACIERTOS <= (n := self.aciertos(e)) <= MAX_APRENDIBLE]
        return sorted(r, key=lambda x: x["e"])

    def candidatos(self) -> list[tuple]:
        """Intentos que hay que repasar: los que podrían entrar en el control, en el recuerdo o en el placebo."""
        r = []
        for e in self.ejercicios:
            t = self.orden[e][0]
            if self.banco[e]["corrector"] == RECUERDO or MIN_ACIERTOS <= self.aciertos(e) <= MAX_CONTROL:
                r += [(e, t, a) for a, y in enumerate(self.intentos[e, t]) if acabado(y)]
        return sorted(r)

    def _aptos(self, ks, revisiones) -> list[tuple]:
        """Los primeros intentos distintos que pasan el repaso y el filtro, hasta el máximo por ejercicio."""
        r, vistas = [], set()
        for e, t, a in ks:
            if len(r) == POR_EJERCICIO:
                break
            y = tuple(self.intentos[e, t][a]["f"])
            if (e, t, a) not in revisiones:
                raise ValueError(f"falta repasar el intento {a} de {e} en la tarea {t}")
            if not revisiones[e, t, a]["apto"]:
                self.porque["intentos que no pasan el repaso"] += 1
            elif y not in vistas:
                if m := filtro.dato_personal(self._texto(y), self.comunes):
                    self.porque[f"respuestas fuera: {m}"] += 1
                    continue
                vistas.add(y)
                r.append((e, t, a))
        return r

    def filas(self, revisiones: dict, por_tipo=POR_TIPO) -> tuple[list, list, dict]:
        """(filas del control, placebo, informe). Una fila es (tipo, ejercicio, tarea, intento)."""
        familias, placebos, recuerdo = defaultdict(list), {}, []
        for e in self.ejercicios:
            t = self.orden[e][0]
            acabados = [(e, t, a) for a, y in enumerate(self.intentos[e, t]) if acabado(y)]
            if self.banco[e]["corrector"] == RECUERDO:
                recuerdo += self._aptos(acabados, revisiones)
                continue
            n = self.aciertos(e)
            if not MIN_ACIERTOS <= n <= MAX_CONTROL:
                self.porque["nadie acierta" if n < MIN_ACIERTOS else "ya se sabe"] += 1
                continue
            fs = self._aptos([k for k in acabados if self.bien(*k)], revisiones)
            if not fs:
                self.porque["ningún acierto sirve"] += 1
                continue
            self.porque["elegidos"] += 1
            familias[self.banco[e]["familia"]].append(fs)
            sorteo = sorted(acabados, key=lambda k: hashlib.sha256(b"rv1/mejora/placebo" + self.azar + fo.linea(k).encode()).digest())
            placebos[e] = self._aptos(sorteo, revisiones)[:len(fs)]
        elegidas = []
        for grupos in familias.values():
            grupos.sort(key=lambda g: hashlib.sha256(b"rv1/mejora/tope" + self.azar + g[0][0].encode()).digest())
            quedan = por_tipo
            for g in grupos:
                elegidas += g[:quedan]
                quedan -= len(g[:quedan])
            self.porque["filas fuera por el tope de su tipo"] += max(0, sum(map(len, grupos)) - por_tipo)
        cuantas = Counter(e for e, _, _ in elegidas)
        rec = [(RECUERDO, *k) for k in sorted(recuerdo)]
        control = [("acierto", *k) for k in sorted(elegidas)]
        placebo = [("placebo", *k) for e in sorted(cuantas) for k in placebos[e][:cuantas[e]]]
        informe = {"motivos": dict(sorted(self.porque.items())), "filas": len(control), "filas_recuerdo": len(rec), "filas_placebo": len(placebo),
                   "filas_por_tipo": dict(sorted(Counter(self.banco[e]["familia"] for e, _, _ in elegidas).items()))}
        return control + rec, placebo + rec, informe


def acabado(y: dict) -> bool:
    return y["x"] == "eog" and len(y["f"]) > 0


def utiles(banco: dict, intentos: dict, corregir, texto) -> set[tuple]:
    """Los intentos que puede necesitar esta regla salga lo que salga en el sorteo: repasar los demás es gastar en balde."""
    r = set()
    for (e, t), ys in intentos.items():
        acabados = [a for a, y in enumerate(ys) if acabado(y)]
        if banco[e]["corrector"] != RECUERDO:
            notas = (corregir(banco[e], texto(ys[a]["f"])) for a in acabados if a < PRIMEROS)
            if not MIN_ACIERTOS <= sum(bool(n.robusta and n.limpia) for n in notas) <= MAX_CONTROL:
                continue
        r |= {(e, t, a) for a in acabados}
    return r


def filas_datos(filas, banco, intentos, revisiones, pl: Plantilla) -> list[dict]:
    r = []
    for tipo, e, t, a in filas:
        y, v = intentos[e, t][a]["f"], revisiones[e, t, a]["v"]
        if len(v) != len(y) + 1:
            raise ValueError(f"{e}: el repaso no llega hasta el final de la respuesta")
        r.append({"e": e, "t": t, "a": a, "x": pl.entrada(banco[e]), "y": y, "v": v, "tipo": tipo})
    return r


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    for x in ("--base", "--manifiesto", "--salida"):
        p.add_argument(x, required=True)
    for x in ("--banco", "--intentos", "--asignadas"):
        p.add_argument(x, required=True, nargs="+")
    p.add_argument("--azar-sorteo", required=True, help="azar de una ronda de drand posterior a todas las tareas: 64 cifras, o el ciclo.json que lo lleva")
    p.add_argument("--corrector", default=CORRECTOR)
    p.add_argument("--revisiones", nargs="+")
    a = p.parse_args()
    (man, sha), sal, fichero = leer_manifiesto(a.manifiesto), Path(a.salida), Fichero(a.base)
    if a.azar_sorteo.endswith(".json"):
        a.azar_sorteo = json.loads(Path(a.azar_sorteo).read_text())["azar_sorteo"]
    azar = bytes.fromhex(a.azar_sorteo)
    if len(azar) != 32:
        raise SystemExit("--azar-sorteo tiene que ser de 64 cifras hexadecimales")
    banco, intentos = fo.leer_banco(a.banco), fo.leer_intentos(a.intentos, sha)
    asignadas = [(o["e"], fo.tarea(o["t"])) for o in fo.leer_jsonl(a.asignadas)]
    try:
        el = Eleccion(banco, asignadas, intentos, azar, cargar_corrector(a.corrector), fichero.texto)
    except Faltan as f:
        fo.guardar_jsonl(sal / "faltan.jsonl", [{"e": e, "t": t} for e, t in f.tareas])
        print(f"{f}: están en {sal / 'faltan.jsonl'}. Se repiten con intentos_gpu --tareas y se vuelve a lanzar esta orden.")
        return 3
    inf = {"manifiesto": sha, "azar_sorteo": a.azar_sorteo, "marcas": fo.guardar_jsonl(sal / "marcas.jsonl", el.marcas())}
    ap = el.aprendibles()
    inf |= {"aprendibles": fo.guardar_jsonl(sal / "aprendibles.jsonl", ap), "ejercicios_aprendibles": len(ap),
            "aciertos": {str(k): v for k, v in sorted(Counter(el.aciertos(e) for e in el._corregibles()).items())}}
    cs = el.candidatos()
    inf["por_repasar"] = fo.guardar_jsonl(sal / "por_repasar.jsonl", [{"e": e, "t": t, "a": x} for e, t, x in cs])
    if a.revisiones:
        rev = {fo.clave(o): o for o in fo.leer_jsonl(a.revisiones)}
        filas, placebo, mas = el.filas(rev)
        pl = Plantilla(man, fichero.fichas)
        inf |= mas | {"datos": fo.guardar_jsonl(sal / "datos.jsonl", filas_datos(filas, banco, intentos, rev, pl)),
                      "placebo": fo.guardar_jsonl(sal / "placebo.jsonl", filas_datos(placebo, banco, intentos, rev, pl))}
    fo.guardar_json(sal / "informe.json", inf)
    print(fo.linea(inf))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
