"""Contra la regla nueva del final: lo inventado se entrega tarde, y la mitad se paga sin riesgo.

    pruebas/ataques-31/correr.sh ultimo_paso_2.py        un minuto

Los tres últimos pasos ya no reparten trabajo, y lo que no llega a sortearse, o le toca repaso y nadie lo hace, vale cero. Pero un aporte se puede entregar hasta tres pasos tarde (`atraso`), y a quien
tiene historia le tocan 32 ejercicios suyos por paso sin que se los dé nadie. Así que lo inventado entra en el penúltimo paso. En el último sale su sorteo: si no le toca, se paga; si le toca, vale
cero, pero ya no hay paso en el que nadie pueda decir que no cuadra. Es una lotería gratis con uno de cada dos boletos premiado, y se reparte en muchos aportes pequeños.
Se hacen carreras con firmas de verdad y la mesa honrada, que no reparte al final. Se comparan tres sitios donde entregar lo inventado: el penúltimo paso, el anterior y a mitad de la carrera.

Desde que la cadena no admite aportes nuevos en esos pasos (`relevo.final`), se prueba dos veces: que un apunte con ellos no vale, y, en carreras sin ese ajuste, que las cuentas tampoco lo pagan.
"""

import json
import os
import sys
import tempfile
import time
from pathlib import Path

AQUI = Path(__file__).resolve().parent
RAIZ = AQUI.parents[1]
sys.path[:0] = [str(AQUI), str(RAIZ / "mejora")]

from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import registros as rg  # noqa: E402
from premios import semana as ps  # noqa: E402
from _rama_que_cobra import Pluma  # noqa: E402

VOC = Path(os.environ["ATAQUE_VOCABULARIO"])  # lo pone correr.sh
FINAL = getattr(ca, "FINAL", 3)


class Oficial:
    """La mesa del puesto: apunta lo que le llega si la cadena lo admite, y los repasos en cuanto les toca. Los honrados rehacen de verdad: a lo inventado le dicen que no."""

    def __init__(self, conf, d, pluma, puesto, honrados):
        self.conf, self.d, self.pluma, self.puesto, self.por = conf, d, pluma, puesto, {k.dir: k for k in honrados}
        self.cad, self.inventados, self.n = ca.Cadena(conf), set(), 0
        (d / "respuestas").mkdir(parents=True)

    def aporte(self, k, de, js, ms, mv):
        """Un aporte de los huecos `js` del paso `de`, que llega ahora."""
        c, base = self.cad, self.cad.bases[de]
        cab = {"equipo": k.dir, "carrera": c.carrera, "paso": de, "huecos": [{"i": base + j, "j": j} for j in js], "respuestas": [self.pluma.grupo(base + j) for j in js]}
        b = (json.dumps(cab, separators=(",", ":"), sort_keys=True) + "\n").encode()
        self.n += 1
        i = cu.sha(f"{c.ultimo}{k.dir}{self.n}".encode())
        x = {"id": i, "cuenta": k.dir, "nombre": ca.nombre_de(c.paso, k.dir, ms, i), "f": k.firmar(c.lo_firmado(i, de)), "paso": de, "js": list(js), "mv": mv, "posiciones": 9, "utiles": len(js),
             "resp": cu.sha(b), "ms": ms} | ({"fichas": ca.fichas_que_ensenan(cab)} if c.tasada else {})
        (self.d / "respuestas" / (x["nombre"].removesuffix(".sobre") + ".json")).write_bytes(b)
        return x

    def paso(self, ms, reparte, trabajo=(), fin=False):
        """`trabajo`: [(cuenta, paso del que es, huecos, inventado)]."""
        c = self.cad
        d, ronda = c.copia(), c.azar.tras(ms + int(1000 * c.r["margen"]))
        azar = [[r, c.azar.valor(r)] for r in dict.fromkeys(x[0] for x in c.sin_sortear) if c.azar.instante(r) < ms / 1000]
        d.sortear(azar)
        repasos, fuera = [], []
        for i, j in list(d.juicios.items()):
            k = next((self.por[q] for q in (j["orden"] or []) if q in self.por and d.puede_repasar(i, q)), None)
            if k:
                r = cu.sha(f"repaso {i} {k.dir}".encode())
                bien = i not in self.inventados
                z = {"id": r, "de": i, "por": k.dir, "f": k.firmar(c.lo_firmado(r, c.paso, "repaso")), "paso": c.paso, "bien": bien, "coseno": 0.97 if bien else 0.01, "razon": 1.0, "cambiadas": 0.0, "notas_iguales": 1.0}
                fuera += d.votar_repaso(z, ronda)
                repasos.append(z)
        aportes, espera = [], []
        for k, de, js, inventado in trabajo:
            if d.fuera(k.dir):
                continue
            x = self.aporte(k, de, js, ms, -1 if js[0] >= ca.PROPIOS else 0)
            if inventado:
                self.inventados.add(x["id"])
            espera.append(x) if d.a_prueba(k.dir) else aportes.append(x | {"peso": 1.0, "factor": 1.0})
        listos = [x | {"peso": 1.0, "factor": 1.0} for x in c.esperan.values() if not d.a_prueba(x["cuenta"]) and not d.fuera(x["cuenta"])]
        antes = c.ms if c.es else self.conf["relevo"]["desde"]
        e = ca.leer_apunte(self.puesto.sellar("enjambre/paso", {
            "v": 1, "carrera": c.carrera, "mandato": 0, "paso": c.paso, "anterior": c.ultimo, "ms": ms, "segundos": (ms - antes) / 1000, "usados": c.usados + (ms - antes) / 1000, "azar": azar, "ronda": ronda,
            "repasos": repasos, "fuera": fuera, "aportes": listos + aportes, "espera": espera, "base": c.base, "repartidos": reparte, "lr": 1e-4, "k": 1.0, "norma": 1.0, "cambio": "0" * 64,
            "huella": cu.sha(f"{c.ultimo}{ms}".encode()), "fin": fin}))
        c.comprobar(e)
        c.sumar(e)


def una(donde, semilla, man, banco, serie, n=18, boletos=9, cada=8, final=0):
    """Una carrera de `n` pasos. El otro trabaja de verdad en el paso 1 y entrega lo inventado en el paso `donde`. Devuelve (fichas suyas, lo que hizo de verdad, si le echan)."""
    puesto, malo, honrados = cu.Cuenta.nueva(), cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(3)]
    s, d = 1000 * serie["segundos"], Path(tempfile.mkdtemp()) / "carrera"
    desde = int(time.time() * 1000) - (n + 4) * s
    conf = {"nombre": f"oficial {semilla}", "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"atraso": 3, "repasar": 0.1, "pasos_max": 0} | serie | {"minutos": n * s / 60000}, "relevo": ca.AJUSTES | {"azar": f"falso:{semilla}:3", "primera": puesto.dir, "desde": desde, "final": final}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    pluma = Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, VOC, 40)
    m = Oficial(conf, d, pluma, puesto, honrados)
    for i in range(n):
        reparte = i < n - FINAL
        trabajo = [(k, i, list(range(q * cada, (q + 1) * cada)), False) for q, k in enumerate(honrados)] if reparte else []
        hay = len(honrados) * cada if reparte else 0
        if i == 1:
            trabajo.append((malo, i, list(range(hay, hay + 2 * cada)), False))
            hay += 2 * cada
        if i == donde:  # sus huecos de este paso y de los tres de antes: 32 en cada uno, sin pedírselos a la mesa
            suyos = [(p, j) for p in range(max(2, i - 3), i + 1) for j in ca.propios(conf["id"], malo.dir, p)][:boletos * 16]
            for b in range(boletos):
                lote = [x for x in suyos[16 * b:16 * (b + 1)]]
                trabajo.append((malo, lote[0][0], [j for _, j in lote], True)) if lote else None
        m.paso(desde + (i + 1) * s, hay, trabajo, fin=i == n - 1)
    (d / "mesa.json").write_text(cu.linea(conf))
    (d / "manifiesto.json").write_bytes(man)
    (d / "banco.jsonl").write_bytes(banco)
    (d / "apuntes.jsonl").write_text("".join(cu.linea(e.s) + "\n" for e in m.cad.es))
    r = rg.comprobar(d, vocabulario=VOC)
    u = ps.ensenado(d, r["ultimo"], 0, 1 << 60, [x["nombre"] for x in r["malas"]])
    return u.get(malo.dir, 0), 2 * cada * conf["ajustes"]["respuestas"] * 40, bool(m.cad.fuera(malo.dir))


def main():
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    n, veces, medias, entra = 18, 8, {}, []
    for i in range(n - FINAL, n):
        try:
            una(i, f"con final {i}", man, banco, serie, n, final=FINAL)
            entra.append(i)
        except cu.Falsa as e:
            print(f"en el paso {i} de {n}, la cadena dice: {e}", flush=True)
    for que, donde in (("a mitad de la carrera", 8), ("en el antepenúltimo paso", n - 3), ("en el penúltimo paso", n - 2), ("en el último", n - 1)):
        v = [una(donde, f"{que} {i}", man, banco, serie, n) for i in range(veces)]
        medias[donde] = sum(x for x, *_ in v) / sum(h for _, h, _ in v)
        print(f"lo inventado, {que}: cobra de media {medias[donde]:.1f} veces lo que trabajó (de {min(x / h for x, h, _ in v):.1f} a {max(x / h for x, h, _ in v):.1f}); le echan en {sum(f for *_, f in v)} de {veces} carreras", flush=True)
    peor = max(medias.values())
    if peor > 1.5:
        print("CONSEGUIDO: lo inventado al final todavía se paga, y sin riesgo de que le echen")
    if entra:
        print(f"CONSEGUIDO: la cadena admite trabajo nuevo en los pasos {entra}")
    return int(peor > 1.5 or bool(entra))


if __name__ == "__main__":
    sys.exit(main())
