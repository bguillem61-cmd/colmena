"""¿Admite la mesa de verdad trabajo en los tres últimos pasos, que son solo para repasar? Es la otra mitad de ultimo_paso_2.py, donde los apuntes los escribe la prueba.

    pruebas/ataques-31/correr.sh final_en_la_mesa.py        medio minuto

La mesa deja de repartir, y los equipos de siempre no se cogen nada por su cuenta. Pero quien cambia su programa puede entregar entonces los 32 ejercicios suyos de cada paso, que no se los da la mesa.
"""

import os
import sys
import tempfile
import time
from pathlib import Path

RAIZ = Path(__file__).resolve().parents[2]
sys.path[:0] = [str(RAIZ / "mejora"), str(RAIZ / "mejora" / "enjambre" / "pruebas")]

import relevistas as rv  # noqa: E402
from enjambre import cadena as ca  # noqa: E402
from enjambre import cuentas as cu  # noqa: E402
from enjambre import paquetes as pq  # noqa: E402


def main():
    d, fin = Path(tempfile.mkdtemp()), int(1000 * time.time()) + 26_000
    carpeta, puesto = rv.crear(d, segundos=1.0, minutos=60.0, repasar=0.5, relevo={"hasta": fin})
    a = rv.Puesta(carpeta, puesto)
    b = rv.Puesta(d / "b", cu.Cuenta.nueva(), [a.url])
    es = [rv.Equipo([a.url, b.url], d / f"e{i}") for i in range(4)]
    for e in es:
        e.start()
    malo, m = es[3], a.mesa
    rv.hasta(lambda: m.cad.solo_repasos, "que llegue el final", 60)
    if not m.cad.cuentas.get(malo.cuenta.dir, {}).get("buenos"):
        print("el malo no llegó a tener historia: no prueba nada")
        os._exit(2)
    corte, manda = m.cad.paso, []
    e, bits = malo.e, m.a["bits_subida"]
    for p in (m.cad.paso, m.cad.paso - 1):
        js = list(ca.propios(m.conf["id"], malo.cuenta.dir, p))[:8]
        try:
            malo.linea.vales[p, tuple(js)] = "propio"
            e._poner(p, m.cad.huellas.get(p))
            cab, g = e.taller.resolver(p, [{"j": j, "i": m.cad.bases[p] + j} for j in js])
            x = pq.empaquetar(g, bits)
            y = e.firmar(pq.sobre(cab | {"bytes": len(x)}, x))
            manda.append((p, bool(e.entregar(y, malo.linea))))
        except Exception as x:  # noqa: BLE001
            manda.append((p, f"{type(x).__name__}: {x}"))
    rv.hasta(lambda: m.cad.fin, "que acabe", 60)
    dentro = [(q.c["paso"], len(x["js"])) for q in m.cad.es if q.tipo == "paso" and q.c["paso"] >= corte for x in q.c["aportes"] + q.c["espera"] if x["cuenta"] == malo.cuenta.dir and x["mv"] < 0]
    print(f"la carrera acaba en el paso {m.cad.paso - 1}; desde el {corte} la mesa no reparte. Lo suyo, mandado entonces: {manda}. En la cadena: {dentro}")
    if dentro:
        print("CONSEGUIDO: la mesa de verdad admite trabajo en los pasos que son solo para repasar")
    sys.stdout.flush()
    os._exit(int(bool(dentro)))


if __name__ == "__main__":
    main()
