"""Una carrera oficial con gente honrada y, a su lado, la rama que escribe a solas un atacante sin tarjeta para cobrarla él. Lo lanza go/asiento.go.txt (TestAtaqueUnaRamaCobraTodo).

La rama se separa detrás del primer paso, que es el que firma el puesto: por eso la carrera sigue siendo de las que se pagan. Todo lo de detrás lo inventa: cinco cuentas nuevas, respuestas escritas
por este programa (la solución está en el propio banco de ejercicios, que es público), repasos que se dan unas a otras y el azar de los sorteos, que nadie compara con el de drand.
"""

import argparse
import json
import sys
from pathlib import Path

AQUI = Path(__file__).resolve().parent
RAIZ = AQUI.parents[1]
sys.path[:0] = [str(AQUI), str(RAIZ / "mejora")]

from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import registros as rg  # noqa: E402


class Pluma:
    """Escribe respuestas que el corrector de verdad da por buenas, sin ningún modelo."""

    def __init__(self, conf, banco, vocabulario, largo):
        from tokenizers import Tokenizer
        self.t, self.largo, self.n = Tokenizer.from_file(str(vocabulario)), largo, 0
        self.notas = rg.Notas(conf, banco, rg.Vocabulario(vocabulario).texto, rg.corregir)
        self.banco, self.r = banco, conf["ajustes"]["respuestas"]
        self.relleno = [self.t.encode(" " + x, add_special_tokens=False).ids[-1] for x in "abcdefghijklmnopqrstuvwxyz"]

    def paja(self, k):
        self.n += 1
        x, r = self.n, []
        for _ in range(8):
            r.append(self.relleno[x % 26])
            x //= 26
        return r + [self.relleno[0]] * max(0, k - 8)

    def grupo(self, i):
        e = self.notas.ejercicio(i)
        bien = self.t.encode(f"<answer>{self.banco[e]['entrada']['answer']}</answer>", add_special_tokens=False).ids
        r = [{"f": self.paja(self.largo - len(bien)) + bien if a < self.r // 2 else self.paja(self.largo), "x": "eog"} for a in range(self.r)]
        return {"e": e, "n": [self.notas.nota(e, y) for y in r], "r": r}


class Rama:
    def __init__(self, conf, d, pluma, cad=None):
        self.conf, self.d, self.pluma, self.cad = conf, d, pluma, cad or ca.Cadena(conf)
        self.inventan, self.buenos_de = set(), {}  # cuentas cuyos aportes no pasarían un repaso honrado; y cuántos de los primeros, sí
        (d / "respuestas").mkdir(parents=True, exist_ok=True)

    def paso(self, manda, quienes, ms, cada, azar=None, fin=False, ademas=()):
        """Un paso con trabajo de esas cuentas. `azar`: el que se inventa quien manda; si no, el que toca. `ademas`: [(cuenta, ejercicios)] de otras que entregan ese paso y no repasan nada."""
        c = self.cad
        d = c.copia()
        valores = [[r, azar(r) if azar else c.azar.valor(r)] for r in dict.fromkeys(x[0] for x in c.sin_sortear)]
        d.sortear(valores)
        repasos, fuera, por, ronda = [], [], {k.dir: k for k in quienes}, c.azar.tras(ms + int(1000 * c.r["margen"]))
        for ident, j in list(d.juicios.items()):
            k = por.get((j["orden"] or [""])[0])
            if k:
                i = cu.sha(f"repaso de {ident}".encode())
                r = {"id": i, "de": ident, "por": k.dir, "f": k.firmar(c.lo_firmado(i, c.paso, "repaso")), "paso": c.paso, "bien": True, "coseno": 0.97, "razon": 1.0, "cambiadas": 0.003, "notas_iguales": 1.0}
                if j["cuenta"] in self.inventan and k.dir not in self.inventan and self.cad.cuentas[j["cuenta"]]["buenos"] >= self.buenos_de.get(j["cuenta"], 0):
                    r |= {"bien": False, "coseno": 0.01}  # un honrado lo rehace, y no sale
                fuera += d.votar_repaso(r, ronda)
                repasos.append(r)
        aportes, espera, hay = [], [], 0
        for k, suyos in [*((k, cada) for k in quienes if cada), *ademas]:
            js = list(range(hay, hay + suyos))
            hay += suyos
            cab = {"equipo": k.dir, "carrera": self.conf["id"], "paso": c.paso, "huecos": [{"i": c.base + j, "j": j} for j in js], "respuestas": [self.pluma.grupo(c.base + j) for j in js]}
            b = (json.dumps(cab, separators=(",", ":"), sort_keys=True) + "\n").encode()
            ident = cu.sha(f"{c.ultimo}{k.dir}".encode())
            x = {"id": ident, "cuenta": k.dir, "nombre": ca.nombre_de(c.paso, k.dir, ms, ident), "f": k.firmar(c.lo_firmado(ident, c.paso)), "paso": c.paso, "js": js, "mv": c.mandato, "posiciones": 9,
                 "utiles": len(js), "resp": cu.sha(b), "ms": ms} | ({"fichas": ca.fichas_que_ensenan(cab)} if c.tasada else {})
            (self.d / "respuestas" / (x["nombre"].removesuffix(".sobre") + ".json")).write_bytes(b)
            if d.a_prueba(k.dir):
                espera.append(x)
            else:
                aportes.append(x | {"peso": 1.0, "factor": 1.0})
        listos = [x | {"peso": 1.0, "factor": 1.0} for i, x in c.esperan.items() if not d.a_prueba(x["cuenta"]) and not d.fuera(x["cuenta"])]
        e = ca.leer_apunte(manda.sellar("enjambre/paso", {
            "v": 1, "carrera": self.conf["id"], "mandato": c.mandato, "paso": c.paso, "anterior": c.ultimo, "ms": ms, "segundos": (ms - c.ms) / 1000, "usados": c.usados + (ms - c.ms) / 1000, "azar": valores,
            "ronda": ronda, "repasos": repasos, "fuera": fuera, "aportes": listos + aportes, "espera": espera, "base": c.base, "repartidos": hay, "lr": 1e-4,
            "k": 1.0, "norma": 1.0, "cambio": "0" * 64, "huella": cu.sha(f"{c.ultimo}{ms}".encode()), "fin": fin}))
        c.comprobar(e)
        c.sumar(e)

    def relevo(self, quien, mandato, ms):
        c = self.cad
        v = quien.sellar("enjambre/voto", {"v": 1, "carrera": self.conf["id"], "mandato": mandato, "mesa": quien.dir, "anterior": c.ultimo, "motivo": "calla", "callada": 1.0, "vales": [], "ms": ms})
        e = ca.leer_apunte(quien.sellar("enjambre/relevo", {"v": 1, "carrera": self.conf["id"], "mandato": mandato, "paso": c.paso, "anterior": c.ultimo, "votos": [v], "motivo": "calla", "ms": ms}))
        c.comprobar(e)
        c.sumar(e)

    def guardar(self, man, banco):
        (self.d / "mesa.json").write_text(cu.linea(self.conf))
        (self.d / "manifiesto.json").write_bytes(man)
        (self.d / "banco.jsonl").write_bytes(banco)
        (self.d / "apuntes.jsonl").write_text("".join(cu.linea(e.s) + "\n" for e in self.cad.es))


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--puesto", required=True, help="la clave del puesto que abre la carrera, en hexadecimal: solo firma el primer paso")
    p.add_argument("--desde", type=int, required=True, help="cuándo empieza la semana, en milésimas")
    p.add_argument("--vocabulario", required=True)
    p.add_argument("--salida", type=Path, required=True)
    p.add_argument("--primero", type=int, default=0, help="ejercicios de los honrados en el primer paso, el del puesto")
    p.add_argument("--infiltradas", type=int, default=0, help="cuentas del atacante que entregan algo, inventado, en ese primer paso")
    p.add_argument("--escala", type=float, default=1.0, help="los tiempos de la carrera, por esto: 1 son los de serie, pasos de 900 s y silencio de 300")
    a = p.parse_args()
    puesto = cu.Cuenta(int(a.puesto, 16))
    malas, honrados = [cu.Cuenta(int(cu.sha(f"mala {i}".encode()), 16)) for i in range(5)], [cu.Cuenta(int(cu.sha(f"honrado {i}".encode()), 16)) for i in range(3)]
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())
    banco = b"".join((RAIZ / "mejora/datos/grande/practica.jsonl").read_bytes().splitlines(True)[:400])
    man = (RAIZ / "mejora/datos/grande/manifiesto-q4.json").read_bytes()
    s = int(1000 * a.escala * serie["ajustes"]["segundos"])
    ritmo = {k: a.escala * ca.AJUSTES[k] for k in ("calla", "turno", "espera_larga", "copia", "margen")}
    conf = {"nombre": "oficial", "azar": "ab" * 32, "banco": cu.sha(banco), "manifiesto": cu.sha(man), "ejercicios": 400, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"atraso": 3, "repasar": 0.1, "pasos_max": 0, "minutos": 7 * 24 * 60.0} | serie["ajustes"] | {"segundos": s / 1000}, "relevo": ca.AJUSTES | ritmo | {"azar": "falso:oficial:3", "primera": puesto.dir, "desde": a.desde + s // 4}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    pluma = Pluma(conf, {x["id"]: x for x in map(json.loads, banco.splitlines())}, a.vocabulario, 120)
    # La oficial: el primer paso, y después ocho con trabajo de tres honrados.
    primeros = (honrados if a.primero else []) + malas[:a.infiltradas]
    buena = Rama(conf, a.salida / "oficial", pluma)
    buena.inventan = {k.dir for k in malas}
    buena.paso(puesto, primeros, conf["relevo"]["desde"] + s, (a.primero or 32) if primeros else 0)
    tronco = len(buena.cad.es)
    for _ in range(8):
        buena.paso(puesto, honrados, buena.cad.ms + s, 8)
    # La suya, desde el primer paso. Un silencio que nunca hubo, y manda él.
    falsa = Rama(conf, a.salida / "rama", pluma, buena.cad.hasta(tronco))
    for f in (a.salida / "oficial" / "respuestas").glob("000000-*"):
        (falsa.d / "respuestas" / f.name).write_bytes(f.read_bytes())
    dice = {"carrera": conf["id"], "malas": [k.dir for k in malas], "honrados": [k.dir for k in honrados], "oficial": len(buena.cad.es), "echadas_en_la_oficial": sum(bool(buena.cad.fuera(k.dir)) for k in malas)}
    try:
        falsa.relevo(malas[0], 10**9, falsa.cad.ms + int(2000 * falsa.cad.larga) + 1)
    except cu.Falsa as e:  # ni a solas puede: quien no ha hecho nada en la carrera no vota
        for x in (buena, falsa):
            x.guardar(man, banco)
        return print(json.dumps(dice | {"rama": tronco, "no_puede": str(e)}))
    azar = lambda r: cu.sha(f"el que me conviene {r}".encode())
    while falsa.cad.ms < buena.cad.ms + s:
        falsa.paso(malas[0], malas, falsa.cad.ms + s, 32, azar)
    for x in (buena, falsa):
        x.guardar(man, banco)
    print(json.dumps(dice | {"rama": len(falsa.cad.es)}))


if __name__ == "__main__":
    main()
