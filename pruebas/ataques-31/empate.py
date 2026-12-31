"""Llevarse una carrera a la que se le cayó la mesa al principio: en el empate manda un número que escribe el atacante.

    pruebas/ataques-31/correr.sh empate.py

Con los arreglos de la noche, una rama con un relevo de «pocos» pierde si la mesa que mandaba seguía ahí, y el mandato ya no cuenta. Queda este caso. La mesa del puesto se apaga de verdad en los
primeros pasos (la puede tirar cualquiera: llenar_mesa.py), cuando todavía nadie tiene un repaso bueno, y una mesa honrada la releva, con «pocos» votos, como toca. En ese momento del tronco nadie
tiene trabajo comprobado: el apoyo de cualquier rama que salga de ahí es cero, las dos llevan un relevo de pocos, y decide lo siguiente de la lista: los ejercicios «comprobados» que suma cada rama.
Quien escribe la suya a solas suma los que quiera, porque se los comprueban sus propias cuentas. Se hacen las dos con firmas de verdad y se pregunta lo que pregunta un puesto.
"""

import json
import sys
import tempfile
import time
from pathlib import Path

AQUI = Path(__file__).resolve().parent
RAIZ = AQUI.parents[1]
sys.path[:0] = [str(AQUI), str(RAIZ / "mejora")]

from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from premios import ramas  # noqa: E402


class Escribe:
    """Apuntes que valen, con sus sorteos y sus repasos, sin mesa, ni números, ni respuestas."""

    def __init__(self, conf, cad=None):
        self.conf, self.cad = conf, cad or ca.Cadena(conf)

    def paso(self, manda, quienes, segundos, cada):
        c = self.cad
        ms, d = c.ms + 1000 * segundos, c.copia()
        azar = [[r, c.azar.valor(r)] for r in dict.fromkeys(x[0] for x in c.sin_sortear) if c.azar.instante(r) < ms / 1000]
        d.sortear(azar)
        por, repasos, ronda = {k.dir: k for k in quienes}, [], c.azar.tras(ms + int(1000 * c.r["margen"]))
        for i, j in list(d.juicios.items()):
            if k := por.get((j["orden"] or [""])[0]):
                x = cu.sha(f"repaso {i}".encode())
                r = {"id": x, "de": i, "por": k.dir, "f": k.firmar(c.lo_firmado(x, c.paso, "repaso")), "paso": c.paso, "bien": True, "coseno": 0.97, "razon": 1.0, "cambiadas": 0.0, "notas_iguales": 1.0}
                d.votar_repaso(r, ronda)
                repasos.append(r)
        aportes, espera = [], []
        for n, k in enumerate(quienes):
            i = cu.sha(f"{c.ultimo}{k.dir}".encode())
            x = {"id": i, "cuenta": k.dir, "nombre": ca.nombre_de(c.paso, k.dir, ms, i), "f": k.firmar(c.lo_firmado(i, c.paso)), "paso": c.paso, "js": list(range(n * cada, (n + 1) * cada)), "mv": c.mandato,
                 "posiciones": 9, "utiles": cada, "resp": "0" * 64, "ms": ms} | ({"fichas": 9 * cada} if c.tasada else {})
            espera.append(x) if d.a_prueba(k.dir) else aportes.append(x | {"peso": 1.0, "factor": 1.0})
        listos = [x | {"peso": 1.0, "factor": 1.0} for x in c.esperan.values() if not d.a_prueba(x["cuenta"])]
        self._pon(manda.sellar("enjambre/paso", {"v": 1, "carrera": c.carrera, "mandato": c.mandato, "paso": c.paso, "anterior": c.ultimo, "ms": ms, "segundos": float(segundos), "usados": c.usados + segundos,
                                                 "azar": azar, "ronda": ronda, "repasos": repasos, "fuera": [], "aportes": listos + aportes, "espera": espera, "base": c.base, "repartidos": cada * len(quienes),
                                                 "lr": 1e-4, "k": 1.0, "norma": 1.0, "cambio": "0" * 64, "huella": cu.sha(f"{c.ultimo}{ms}".encode()), "fin": False}))

    def relevo(self, mesa, votan, mandato, tras):
        c = self.cad
        ms = c.ms + int(1000 * tras)
        vs = [k.sellar("enjambre/voto", {"v": 1, "carrera": c.carrera, "mandato": mandato, "mesa": mesa.dir, "anterior": c.ultimo, "motivo": "calla", "callada": 1.0, "vales": [], "ms": ms}) for k in votan]
        self._pon(mesa.sellar("enjambre/relevo", {"v": 1, "carrera": c.carrera, "mandato": mandato, "paso": c.paso, "anterior": c.ultimo, "votos": vs, "motivo": "calla", "ms": ms}))

    def _pon(self, s):
        e = ca.leer_apunte(s)
        self.cad.comprobar(e)
        self.cad.sumar(e)

    def guardar(self, f):
        f.write_text("".join(cu.linea(e.s) + "\n" for e in self.cad.es))
        return f


def main():
    d = Path(tempfile.mkdtemp())
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    puesto, otra, malo = (cu.Cuenta.nueva() for _ in range(3))
    honrados, suyas = [cu.Cuenta.nueva() for _ in range(3)], [malo, *(cu.Cuenta.nueva() for _ in range(3))]
    conf = {"nombre": "oficial", "azar": "ab" * 32, "banco": "0" * 64, "manifiesto": "1" * 64, "ejercicios": 24000, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
            "ajustes": {"minutos": 7 * 24 * 60.0, "pasos_max": 0, "atraso": 3, "repasar": 0.1} | serie, "relevo": ca.AJUSTES | {"primera": puesto.dir, "desde": int(time.time() * 1000) - 24 * 3600 * 1000, "azar": "falso:oficial:3"}}
    conf["id"] = cu.sha(cu.linea(conf).encode())
    larga = max(300, 3 * serie["segundos"])  # el silencio que hace falta, antes y después de los arreglos
    return max([caso(d, conf, puesto, otra, malo, honrados, suyas, larga, pasos) for pasos in (1, 2, 4)])


def caso(d, conf, puesto, otra, malo, honrados, suyas, larga, pasos):
    # Los primeros pasos los cierra el puesto, con los tres honrados y una cuenta del atacante que ha entregado algo. Y se apaga.
    oficial = Escribe(conf)
    for _ in range(pasos):
        oficial.paso(puesto, [*honrados, malo], 900, 16)
    k = len(oficial.cad.es)
    rama = Escribe(conf, oficial.cad.hasta(k))
    # La suya: el mismo silencio, que esta vez es verdad, con su voto; y después sus cuentas, que trabajan más que nadie y se lo comprueban entre ellas.
    escribe = lambda x, mesa, votan, quienes, cada: (x.relevo(mesa, votan, 1, 2 * larga + 5), [x.paso(mesa, quienes, 900, cada) for _ in range(12)])
    try:
        escribe(rama, malo, [malo], suyas, 256)
    except cu.Falsa as e:
        try:
            escribe(oficial, otra, honrados, honrados, 16)
        except cu.Falsa:
            print(f"el puesto se apaga en el paso {pasos}: no la puede relevar nadie ({e}); los puestos abren otra")
            return 0
        print(f"el puesto se apaga en el paso {pasos}: la releva una mesa honrada, y el atacante no puede ni escribir la suya: {e}")
        return 0
    escribe(oficial, otra, honrados, honrados, 16)
    bien = lambda c: sum(q["bien"] for q in c.cuentas.values())
    sale = ramas.elegir(conf, oficial.guardar(d / "oficial"), rama.guardar(d / "rama"))
    gana = sale["mejor"] == "otra" or ramas.elegir(conf, d / "rama", d / "oficial")["mejor"] == "una"  # tampoco si es la primera que vio
    print(f"el puesto se apaga en el paso {pasos}. La oficial, que releva una mesa honrada: {len(oficial.cad.es)} apuntes, {bien(oficial.cad)} ejercicios comprobados. La del atacante: {len(rama.cad.es)} apuntes, "
          f"{bien(rama.cad)} «comprobados» por sus cuentas. El puesto se queda con {'LA DEL ATACANTE' if gana else 'la oficial'}")
    if gana:
        print("CONSEGUIDO: si la mesa del puesto cae en los primeros pasos, la carrera es de quien diga que ha hecho más, y se le paga")
    return int(gana)


if __name__ == "__main__":
    sys.exit(main())
