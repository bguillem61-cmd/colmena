"""Quitar de los puestos la carrera de verdad con otra rama de la misma carrera, escrita a solas.

    pruebas/ataques-31/correr.sh ramas.py [CARPETA]

Los puestos deciden entre dos ramas con `premios.ramas`, que es lo que hay en enjambre/cadena.py (`mejor`) sin los dos frenos que ponen las mesas (relevo.py) y los equipos
(equipo_cuenta.py): no pasarse solos a una rama que se separa hace más de 30 pasos, y estar oyendo a la que manda. Aquí se hacen, con firmas de verdad, una carrera oficial de 40
pasos con seis honrados y las ramas de un atacante sin ningún trabajo, y se pregunta lo mismo que pregunta un puesto.

  1. «cero»: la rama empieza con un relevo votado por él solo, fechado diez minutos después de abrirse la carrera. Antes del primer paso nadie tiene trabajo, así que las dos ramas
     empatan a cero y decide el número de mandato, que lo escribe él. Gana. Y como su primer apunte es un relevo, esa carrera ya no se le paga a nadie.
  2. «uno»: la rama se separa detrás del primer paso, el que firma el puesto que la abre. Si en él no entró ningún trabajo (15 minutos para bajar 22 GB), empatan a cero otra vez: gana él, la
     carrera sigue siendo de las que se pagan, y todo lo que hay detrás lo ha escrito él.

Así fallaba el 31 de diciembre. Y con lo que se arregló entonces, otras tres formas de intentarlo:

  3. «cinco»: en el primer paso hay tres honrados y cinco cuentas suyas que inventan. Son más, y a solas se dan la razón unas a otras durante 39 pasos.
  4. «veteranas»: esas cinco trabajan de verdad cinco pasos, más que los honrados, se van, y vuelven después con una rama que sale de allí.
  5. «tarde»: trabajan de verdad doce pasos. Ahí sí son la mayoría y podrían haber cambiado de mesa; pero la rama la enseñan cuando los honrados llevan más de treinta apuntes por su lado.
"""

import json
import sys
import tempfile
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "mejora"), str(RAIZ / "mejora" / "enjambre" / "pruebas")]

from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
import relevistas as rv  # noqa: E402
from premios import ramas  # noqa: E402


def conf_de(puesto, desde, **ajustes):
    """Unos ajustes como los de serie, en lo que mira la cadena."""
    serie = json.loads((RAIZ / "mejora/datos/grande/de_serie.json").read_text())["ajustes"]
    a = serie | {"minutos": 7 * 24 * 60.0, "pasos_max": 0, "atraso": 3, "repasar": 0.1} | ajustes
    c = {"nombre": "oficial", "azar": "ab" * 32, "banco": "0" * 64, "manifiesto": "1" * 64, "ejercicios": 24000, "origen": "prueba", "carreras": [], "extras": {}, "formas": {"a": [1, 1]},
         "ajustes": a, "relevo": {"primera": puesto.dir, "desde": desde, "azar": "falso:oficial:3"}}
    return c | {"id": cu.sha(cu.linea(c).encode())}


class Mano:
    """Escribe apuntes que valen, sin mesa ni números: solo lo que mira la cadena."""

    def __init__(self, conf, cad=None):
        self.conf, self.cad = conf, cad or ca.Cadena(conf)

    def _pon(self, e):
        self.cad.comprobar(e)
        self.cad.sumar(e)
        return self

    def paso(self, manda, quienes, segundos=900, cada=16, resp=None):
        """Con los sorteos que ya han salido, y todos los repasos hechos y buenos."""
        c, (d, azar, rs) = self.cad, rv.repasar_todo(self.cad)
        hora, xs = c.ms + 1000 * segundos, []
        for i, k in enumerate(quienes):
            ident = cu.sha(f"{c.ultimo}-{k.dir}".encode())
            xs.append({"id": ident, "cuenta": k.dir, "nombre": ca.nombre_de(c.paso, k.dir, hora, ident), "f": k.firmar(c.lo_firmado(ident, c.paso)), "paso": c.paso,
                       "js": [cada * i + j for j in range(cada)], "mv": c.mandato, "posiciones": 1, "utiles": cada, "resp": resp or "0" * 64, "ms": hora, "peso": 1.0, "factor": 1.0} | ({"fichas": 9 * cada} if c.tasada else {}))
        self._pon(ca.leer_apunte(manda.sellar("enjambre/paso", {
            "v": 1, "carrera": self.conf["id"], "mandato": c.mandato, "paso": c.paso, "anterior": c.ultimo, "ms": hora, "segundos": float(segundos), "usados": c.usados + segundos, "azar": azar,
            "ronda": c.azar.tras(hora + int(1000 * c.r["margen"])), "repasos": rs, "fuera": [], "aportes": [x for x in xs if not d.a_prueba(x["cuenta"])],
            "espera": [{k: v for k, v in x.items() if k not in ("peso", "factor")} for x in xs if d.a_prueba(x["cuenta"])], "base": c.base, "repartidos": cada * len(xs), "lr": 1.0, "k": 1.0,
            "norma": 1.0, "cambio": "0" * 64, "huella": "0" * 64, "fin": False})))
        return self

    def relevo(self, quien, mandato, ms, votan=()):
        c = self.cad
        vs = [k.sellar("enjambre/voto", {"v": 1, "carrera": self.conf["id"], "mandato": mandato, "mesa": quien.dir, "anterior": c.ultimo, "motivo": "calla", "callada": 1.0, "vales": [], "ms": ms})
              for k in votan or [quien]]
        return self._pon(ca.leer_apunte(quien.sellar("enjambre/relevo", {"v": 1, "carrera": self.conf["id"], "mandato": mandato, "paso": c.paso, "anterior": c.ultimo, "votos": vs, "motivo": "calla", "ms": ms})))

    def escribir(self, f):
        Path(f).write_text("".join(cu.linea(e.s) + "\n" for e in self.cad.es))
        return f


def main():
    d = Path(sys.argv[1]) if len(sys.argv) > 1 else Path(tempfile.mkdtemp())
    d.mkdir(parents=True, exist_ok=True)
    puesto, malo, honrados, suyas = cu.Cuenta.nueva(), cu.Cuenta.nueva(), [cu.Cuenta.nueva() for _ in range(6)], [cu.Cuenta.nueva() for _ in range(5)]
    desde, mal = int(time.time() * 1000) - 14 * 3600 * 1000, []
    conf = conf_de(puesto, desde)
    (d / "mesa.json").write_text(cu.linea(conf))
    # (nombre, quién trabaja en los primeros pasos, en cuántos, desde cuál se separa la rama, quién la vota, cuántos pasos escribe después, cuánto dice que calló la que mandaba)
    for que, primeros, cuantos, n, votan, despues, calla in (("cero", honrados, 1, 0, [malo], 0, 601), ("uno", [], 1, 1, [malo], 0, 601), ("cinco", [*honrados[:3], *suyas], 1, 1, suyas, 39, 2701),
                                                             ("veteranas", [*honrados[:3], *suyas], 5, 5, suyas, 35, 2701), ("tarde", [*honrados[:3], *suyas], 12, 12, suyas, 28, 40)):
        oficial = Mano(conf)
        for i in range(44):
            oficial.paso(puesto, primeros if i < cuantos else honrados)
        paga, sale = "", {"mejor": "una"}
        try:
            rama = Mano(conf, oficial.cad.hasta(n)).relevo(votan[0], 10**9, oficial.cad.hasta(n).ms + 1000 * calla, votan)
            for _ in range(despues):
                rama.paso(votan[0], votan, cada=64)
            es = rama.cad.es
            paga = f", {len(es)} apuntes: el puesto {'la pagaría' if es[0].tipo == 'paso' and es[0].quien == puesto.dir else 'no la pagaría'}"
            sale = ramas.elegir(conf, oficial.escribir(d / f"oficial-{que}.jsonl"), rama.escribir(d / f"rama-{que}.jsonl"))
        except ca.Falsa as x:
            paga = f", que ni siquiera vale como cadena: {x}"
        print(f"{que}: la oficial, {len(oficial.cad.es)} apuntes; la del atacante{paga}. El puesto se queda con {'LA DEL ATACANTE' if sale['mejor'] == 'otra' else 'la oficial'}")
        if sale["mejor"] == "otra":
            mal.append(que)
    if mal:
        print("CONSEGUIDO:", ", ".join(mal))
    return 1 if mal else 0


if __name__ == "__main__":
    sys.exit(main())
