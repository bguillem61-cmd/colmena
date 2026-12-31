"""¿Sabe el calculador a qué aportes no les tocó repaso? Carreras inventadas al azar que cumplen las reglas de enjambre/cadena.py, con equipos que faltan, repasos que nadie hace, votos en contra,
recién llegados y azar que tarda en salir. La verdad la dice la propia cadena mientras crece; la compara con lo que saca premios.semana.sin_tocar de los apuntes.

    python3 premios/pruebas/sorteos.py [cuántas] [primera semilla] [FICHERO.jsonl.gz]        desde mejora/

Con un fichero, deja además las carreras y la verdad para el calculador de Go: RED_SORTEOS=FICHERO go test ./interno/premios -run Sorteo. Las que van con el código son pocas y cortas, pero falta
alguna regla y se nota: python3 premios/pruebas/sorteos.py 12,23,94 0 ../interno/premios/testdata/sorteos.jsonl.gz
"""

import base64
import gzip
import hashlib
import json
import random
import sys
from pathlib import Path

sys.path[:0] = [str(Path(__file__).resolve().parents[2])]
from enjambre import cadena as ca  # noqa: E402
from premios import semana  # noqa: E402

h = lambda *x: hashlib.sha256("/".join(map(str, x)).encode()).hexdigest()


class Testigo(ca.Cadena):
    """La cadena de verdad, que además apunta qué se ha sorteado y qué ha tocado."""

    def __init__(self, conf):
        super().__init__(conf)
        self.tocados, self.sorteados, self.llenos = set(), {}, 0

    def _quienes(self, azar, que, menos):
        if " " not in que:  # con un espacio, es quién desempata
            self.tocados.add(que)
        return super()._quienes(azar, que, menos)

    def sortear(self, valores):
        antes = list(self.sin_sortear)
        super().sortear(valores)
        if self.tasada:  # ninguna cuenta lleva librado más de lo que se le puede pagar, y a alguien le ha tocado solo por eso
            assert all(q["sin"] <= self.r["sin_repasar"] * q["visto"] for q in self.cuentas.values())
            azar = dict(valores)
            self.llenos += sum(x["id"] in self.juicios and not raro and self.cuentas[x["cuenta"]]["buenos"] > 0 and not self.cuentas[x["cuenta"]]["debe"] and int(ca.suerte(azar[ronda], "repaso", x["id"])[:13], 16) >= self.repasa * 16**13
                               for ronda, x, raro in antes[:len(antes) - len(self.sin_sortear)] if "desempate" not in x)
        self.sorteados |= {x["id"]: self.paso for _, x, _ in antes[:len(antes) - len(self.sin_sortear)] if "desempate" not in x and not self.fuera(x["cuenta"])}


def inventa(semilla):
    """(ajustes, apuntes, los que se sortearon y no les tocó, por qué cosas ha pasado)."""
    r = random.Random(semilla)
    cs = [f"0x{h(semilla, 'cuenta', i)[:40]}" for i in range(r.randint(2, 7))]
    conf = {"nombre": "x", "azar": "ab" * 32, "banco": h("b"), "manifiesto": h("m"), "ejercicios": 10**6, "origen": "pruebas", "carreras": [], "extras": {}, "formas": {"a": [1]},
            "ajustes": {"respuestas": 2, "max_fichas": 9, "minutos": 0, "segundos": 1, "pasos_max": 0, "huecos": 64, "repetir": "si", "atraso": r.randint(1, 3), "repasar": r.choice([0.1, 0.3, 0.6]),
                        "repasar_cada": r.choice([0, 0, 0, 2, 10])},
            "relevo": {"primera": cs[0], "desde": 1_798_000_000_000, "azar": "falso:x:1"} | ({"repaso_plazo": r.randint(0, 4)} if r.random() < 0.6 else {})
            | ({"sin_repasar": r.choice([1, 1, 1, 3])} if r.random() < 0.7 else {})}  # las de antes de esa regla no lo traen
    conf["id"] = semana.huella(conf)
    cad, n, pasa, vago = Testigo(conf), 0, set(), r.random()
    ms = conf["relevo"]["desde"]
    for paso in range(r.randint(3, 40)):
        ms += r.randint(1_000, 4_000)
        ronda = cad.azar.tras(ms + int(1000 * cad.r["margen"]))
        azar = [[x, h(semilla, x)] for x in dict.fromkeys(x[0] for x in cad.sin_sortear)]
        if r.random() < 0.2:
            azar = azar[:r.randint(0, len(azar))]
            pasa.add("azar que tarda")
        d = cad.copia()
        d.sortear(azar)
        repasos, fuera = [], []
        for i in list(d.juicios):
            for q in r.sample(cs, len(cs)):
                if i in d.juicios and r.random() > vago and d.puede_repasar(i, q):
                    v = {"id": h(i, q), "de": i, "por": q, "f": "0x", "bien": r.random() < 0.9, "coseno": 1.0, "razon": 1.0, "cambiadas": 0, "notas_iguales": 1.0}
                    echa = d.votar_repaso(v, ronda)
                    fuera += echa
                    repasos.append(v)
                    pasa |= {"un voto en contra"} if not v["bien"] else set()
                    pasa |= {"un expulsado"} if echa else set()
                    break
        aportes, espera, libres = [], [], {p: r.sample(range(cad.bases.get(p + 1, cad.base + 64) - cad.bases[p]), 64) for p in range(max(0, paso - conf["ajustes"]["atraso"]), paso + 1)}
        con = lambda x: x | r.choice([{"peso": 1.0, "factor": 1.0}] * 6 + [{"peso": 1.0, "factor": 0.4}, {"peso": 0.0, "factor": 0.0}])
        for x in list(d.esperan.values()):
            if not d.a_prueba(x["cuenta"]):
                aportes.append(con(x))
                pasa.add("uno que esperaba y entra")
        for q in cs:
            if d.fuera(q) or r.random() < 0.35:
                continue
            p, n = r.choice(list(libres)), n + 1
            js = [j for j in libres[p] if (cad.mandato, p, j) not in cad.gastados][:r.randint(1, 4)]
            libres[p] = [j for j in libres[p] if j not in js]
            if not js:
                continue
            i = h(semilla, q, n)
            x = {"id": i, "cuenta": q, "nombre": ca.nombre_de(paso, q, ms, i), "f": "0x", "paso": p, "js": js, "mv": cad.mandato, "posiciones": 5, "utiles": r.randint(0, len(js)), "resp": h("r", i), "ms": ms}
            x |= {"fichas": x["utiles"] and r.choice([r.randint(1, 60), r.randint(1, 900)])} if cad.tasada else {}
            espera.append(x) if d.a_prueba(q) else aportes.append(con(x))
        c = {"v": 1, "carrera": conf["id"], "mandato": cad.mandato, "paso": paso, "anterior": cad.ultimo, "ms": ms, "segundos": 1.0, "usados": cad.usados + 1.0, "azar": azar, "ronda": ronda, "repasos": repasos,
             "fuera": fuera, "aportes": aportes, "espera": espera, "base": cad.base, "repartidos": 64, "lr": 0.1, "k": 1.0, "norma": 1.0, "cambio": h("c"), "huella": h("h", paso), "fin": False}
        e = ca.Apunte(h(semilla, "apunte", paso), cad.manda, "paso", c, {})
        debian = {k for k, x in cad.cuentas.items() if x["debe"]}
        cad.comprobar(e)
        cad.sumar(e)
        pasa |= {"nueve seguidos sin que le toque"} if not cad.tasada and any(x["sin"] >= ca.SEGUIDOS for x in cad.cuentas.values()) else set()
        pasa |= {"repaso seguro por lo que lleva librado"} if cad.llenos else set()
        pasa |= {"un repaso que no hace nadie"} if {k for k, x in cad.cuentas.items() if x["debe"]} - debian else set()
    return conf, cad.es, {i for i, en in cad.sorteados.items() if i not in cad.tocados and en + ca.RESPIRO < cad.paso}, pasa


def igual(semilla, sale=None):
    """(si sale lo mismo, cuántos se libran, por qué cosas ha pasado)."""
    conf, es, verdad, pasa = inventa(semilla)
    if sale:
        sale.write(json.dumps({"conf": json.dumps(conf, ensure_ascii=False, sort_keys=True, separators=(",", ":")), "apuntes": [{"id": e.id, "quien": e.quien, "c": e.c} for e in es], "sin_tocar": sorted(verdad)}) + "\n")
    abrir, semana.c2.abrir = semana.c2.abrir, lambda s, t: (s["i"], s["q"], None)  # aquí las firmas no son lo que se mira
    try:
        b64 = lambda c: base64.urlsafe_b64encode(json.dumps(c).encode()).decode().rstrip("=")
        suyos = [semana.eslabon(json.dumps({"t": "enjambre/paso", "c": b64(e.c), "f": "", "i": e.id, "q": e.quien}).encode()) for e in es]
    finally:
        semana.c2.abrir = abrir
    return semana.sin_tocar(semana.ajustes(json.dumps(conf, ensure_ascii=False).encode()), suyos) == verdad, len(verdad), pasa


if __name__ == "__main__":
    cuales, primera = [*sys.argv[1:3], *["1000", "1"][len(sys.argv[1:3]):]]
    cuales = [int(x) for x in cuales.split(",")] if "," in cuales else range(int(primera), int(primera) + int(cuales))
    mal, libres, veces, sale = [], 0, {}, gzip.open(sys.argv[3], "wt", encoding="utf-8") if len(sys.argv) > 3 else None
    for s in cuales:
        bien, n, pasa = igual(s, sale)
        libres += n
        mal += [] if bien else [s]
        for x in pasa:
            veces[x] = veces.get(x, 0) + 1
    if sale:
        sale.close()
    print(f"{len(cuales) - len(mal)} de {len(cuales)} carreras iguales, con {libres} aportes a los que no les tocó. Pasan por: {veces}", *(["DISTINTAS:", mal[:10]] if mal else []))
    sys.exit(bool(mal))
