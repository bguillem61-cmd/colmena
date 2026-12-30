"""Las órdenes de todas las máquinas de la comparación, para no escribir ninguna a mano. Qué es cada trabajo y en qué orden van: PLAN.md.

    python -m enjambre.plan                                                       la lista de trabajos, con sus minutos
    python -m enjambre.plan red1-1+cuaderno-1 --sitio sitio.json --tasa 5e-5       los dos, uno detrás de otro, en la misma máquina
    python -m enjambre.plan red4-1+red4-2+red4-3 --sitio sitio.json --tasa 5e-5    la mesa de los tres; al acabar dice cómo sacar las demás
    python -m enjambre.plan red4-1+red4-2+red4-3 --sitio sitio.json --mesa http://IP:PUERTO       las que se unen a ella

Uniendo trabajos con «+» se preparan las máquinas una sola vez. Cada orden queda en ORDENES/TRABAJOS.a1.json, y sitio.json dice de dónde se baja
cada cosa y dónde está aquí, para sacar los sha256 y mirar que no falte nada:
    {"paquete": URL, "paquete_fichero": RUTA, "datos": URL, "datos_fichero": RUTA, "examenes": URL de su carpeta, "redes": URL de su carpeta}

La hora de borrarse cuenta desde que se escribe la orden: hay que escribirla justo antes de alquilar. Solo biblioteca estándar.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import tarfile
from dataclasses import dataclass, field
from pathlib import Path

from . import orden

PRACTICADOS, RESERVADOS, CALIBRAR, CAMPANA = 1960, 1500, 10016 + 1088, 1776  # preguntas
PREPARARSE, RECOGER = 12, 15  # minutos hasta tener el modelo listo, y para llevarse los resultados antes de que se borre
IMAGEN_MOTOR = "ghcr.io/ggml-org/llama.cpp@sha256:fd6b85f07d65e4b370d543d4ff30417a53bb414f09362eded622a71ab3ba06d5"


@dataclass
class Trabajo:
    minutos: float  # sin contar prepararse ni recoger
    deja: str
    carrera: dict = field(default_factory=dict)  # lo que entiende turnos.py
    orden: str = ""  # u otra orden cualquiera, en una sola máquina
    equipos: int = 1
    datos: tuple = ("bolsa.jsonl",)
    imagen: str = ""


def azar(repeticion) -> str:
    """El mismo en todas las redes de una repetición: empiezan del mismo añadido y practican los ejercicios en el mismo orden."""
    return hashlib.sha256(f"enjambre/{repeticion}".encode()).hexdigest()


def plan(tasa="TASA", doble="DOBLE", velocidad=3000.0, fichas=400.0, espera=45, examenes="EXAMENES", redes="REDES") -> dict[str, Trabajo]:
    """`velocidad`: fichas por segundo escribiendo; `fichas`: las de una respuesta; `espera`: minutos que se aguarda a que exista un examen."""
    t = lambda n: n * fichas / velocidad / 60 + 1  # minutos de contestar n preguntas, con la carga del modelo
    P, H = PRACTICADOS, RESERVADOS
    marca = ("head -300 $CARRERA/apartados.jsonl > $DATOS/marca.jsonl && python3 -m abierto.examen $COPIA --preguntas $DATOS/marca.jsonl --nombre marca && "
             "python3 -m enjambre.hechos $CARRERA --mentiroso a4 --marca $COPIA/examen-marca/respuestas.jsonl > /dev/null")

    def red(equipos, r, minutos=30, lr=None, mas="", listos=0, extras=None, despues=""):
        c = {"ajustes": f"--azar {azar(r)} --minutos {minutos} --lr {lr or tasa} --equipos-al-empezar {listos or equipos}{mas}"} | ({"extras": extras} if extras else {}) | ({"despues": despues} if despues else {})
        return Trabajo(minutos + 3 + (t(300) if despues else 0), "su carpeta: diario, sucesos, respuestas, repasos, hechos.json y, en copias/paso-N, el añadido cerrado"
                       + ("; la marca se cuenta en hechos.json" if despues else ""), c, equipos=equipos)

    def examen(k, versiones, preguntas):
        return Trabajo(t(preguntas) + 1.2 * sum(1 + len(v.get("copias", [])) for v in versiones), f"respuestas/{k}-VERSION/ de: " + ", ".join(
            v["version"] + (f" ({v['red']})" if v.get("red") else "") + "".join(f", {v['version']}-{c}" for c in v.get("copias", [])) for v in versiones)
            + (", y las públicas" if any(v.get("publicas") for v in versiones) else ""),
            orden=f"python3 -m enjambre.examinar --examen {k} --examenes {examenes} --redes {redes} --espera {espera} --versiones '{json.dumps(versiones)}'", datos=())
    N = 541 * 300 / fichas + 250 * 235 / fichas + 200  # las públicas, contadas en preguntas normales: 1.500 son de una letra
    v = lambda version, red="", **mas: {"version": version} | ({"red": red} if red else {}) | mas
    base_1, cal = "python3 -m abierto.carrera base --semilla 1 --salida $SALIDA/base && ", ("calibrar.preguntas.jsonl", "calibrar-2.preguntas.jsonl", "campana.preguntas.jsonl")
    calibrar = lambda f, n: f"python3 -m abierto.examen $SALIDA/base --preguntas {f} --nombre {n}"
    corta = 0.4  # la frase breve: se escribe mucho menos
    return {
        "primera": Trabajo(11, "primera.json: tiempos, velocidades, memoria y si el añadido cambia la salida", datos=("bolsa.jsonl", "referencia.jsonl"),
                           orden="python3 -m enjambre.primera --bolsa $DATOS/bolsa.jsonl --referencia $DATOS/referencia.jsonl --minutos 11"),
        "calibrar-a": Trabajo(1.15 * t(6400), "base/examen-calibrar: las 6.400 primeras preguntas de calibrar", datos=cal,
                              orden=base_1 + "head -6400 $DATOS/calibrar.preguntas.jsonl > $DATOS/trozo.jsonl && " + calibrar("$DATOS/trozo.jsonl", "calibrar")),
        "calibrar-b": Trabajo(1.15 * (t(CALIBRAR - 6400) + 1 + t(CAMPANA)), "base/examen-calibrar (las demás), base/examen-calibrar-2 y campana", datos=cal,
                              orden=base_1 + "tail -n +6401 $DATOS/calibrar.preguntas.jsonl > $DATOS/trozo.jsonl && " + calibrar("$DATOS/trozo.jsonl", "calibrar") + " ; "
                              + calibrar("$DATOS/calibrar-2.preguntas.jsonl", "calibrar-2") + " ; python3 -m abierto.campana contestar $DATOS/campana.preguntas.jsonl --salida $SALIDA/campana"),
        "tasa": Trabajo(3 * 17 + 4 * t(800) + 3, "lr.json, con la tasa elegida y por qué; y las tres carreras enteras",
                        orden=f"python3 -m enjambre.serie --cambia lr=2e-5,5e-5,1e-4 --ajustes '--azar {azar('tasa')} --minutos 15' --bolsa $DATOS/bolsa.jsonl --salida $SALIDA"),
        **{f"red1-{r}": red(1, r) for r in (1, 2, 3)},
        "control-1": red(1, 1, lr=doble),
        **{f"cuaderno-{r}": Trabajo(33, f"cuaderno-{r}: el método cerrado", orden=f"python3 -m abierto.carrera cuaderno --minutos 30 --semilla {r} --entreno $DATOS/bolsa.jsonl --salida $SALIDA/cuaderno-{r}")
           for r in (1, 2)},
        "examen-1": examen(1, [v("base", votos=2, copias=["breve", "otras"], curva="16:490"), v("metodo-aprender", "red1-1"), v("metodo-cuaderno", "cuaderno-1", copias=["otras"])],
                           P * (6 + corta) + 490 * (14 + 16 * corta)),
        "examen-2": examen(2, [v("base", votos=2, copias=["breve", "otras"]), v("metodo-aprender", "red1-2"), v("metodo-cuaderno", "cuaderno-2", copias=["otras"])], P * (6 + corta)),
        "examen-3": examen(3, [v("base", votos=2, copias=["breve"]), v("metodo-aprender", "red1-3")], P * (4 + corta)),
        "grande-1": Trabajo(8 + 2 * t(P), "1-metodo-grande: las respuestas del modelo mayor, sin entrenar", datos=(), imagen=IMAGEN_MOTOR,
                            orden=f"python3 -m enjambre.bajar {examenes}/examen-1.preguntas.jsonl $DATOS/examen-1.jsonl --espera {espera} && grep -E '\"q\": ?\"1-P-' $DATOS/examen-1.jsonl "
                            "> $DATOS/p-1.jsonl && LLAMA_DIR=/app python3 -m abierto.grande gemma-4-26b-a4b --preguntas $DATOS/p-1.jsonl --salida $SALIDA/respuestas/1-metodo-grande"),
        **{f"red2-{r}": red(2, r) for r in (1, 2)},
        **{f"red4-{r}": red(4, r) for r in (1, 2, 3)},
        **{f"sola-{r}": red(1, r, minutos=120) for r in (1, 2, 3)},
        "cambios": red(4, 1, listos=3, extras={"a3": "--salir-a 12", "a4": "--entrar-a 15"}),
        "mentiroso": red(4, 1, extras={"a4": "--mentir"}, despues=marca),
        "sin-defensas": red(4, 1, minutos=15, mas=" --repasar 0 --se-sale 0", extras={"a4": "--mentir"}, despues=marca),
        "examen-4": examen(4, [v("base", votos=3, copias=["breve"], todo=True, publicas=True), v("red1", "red1-1"), v("red2", "red2-1"), v("red4", "red4-1", todo=True, publicas=True), v("sola", "sola-1", todo=True),
                               v("control", "control-1"), v("cambios", "cambios"), v("mentiroso", "mentiroso"), v("sin-defensas", "sin-defensas")], P * (4 + corta + 8) + 3 * H + 2 * N),
        "examen-5": examen(5, [v("base", votos=3, copias=["breve"], todo=True), v("red1", "red1-2"), v("red2", "red2-2"), v("red4", "red4-2", todo=True, publicas=True), v("sola", "sola-2", todo=True)],
                           P * (4 + corta + 4) + 3 * H + N),
        "examen-6": examen(6, [v("base", votos=3, copias=["breve"], todo=True), v("red1", "red1-3"), v("red4", "red4-3", todo=True, publicas=True), v("sola", "sola-3", todo=True)], P * (4 + corta + 3) + 3 * H + N),
    }


def maquinas(nombres: list[str], todo: dict[str, Trabajo]) -> list[dict]:
    """Los trabajos, uno detrás de otro, en el mismo grupo de máquinas. La primera lleva la mesa; las demás solo saben a qué dirección unirse."""
    ts = [todo[n] for n in nombres]
    if len(ts) == 1 and ts[0].orden:
        a1 = {"papel": "orden", "ajustes": ts[0].orden, "sin_modelo": bool(ts[0].imagen)}
    elif any(t.imagen for t in ts) or [bool(t.orden) for t in ts] != sorted(bool(t.orden) for t in ts):
        raise SystemExit("grande-1 va en su propia máquina, y en una lista las carreras van antes que los demás trabajos")
    else:
        a1 = {"papel": "mesa", "ajustes": json.dumps([{"nombre": n} | ({"orden": t.orden} if t.orden else t.carrera) for n, t in zip(nombres, ts)]), "sin_modelo": False}
    r = [a1 | {"nombre": "a1", "minutos": round(PREPARARSE - 6 * bool(ts[0].imagen) + sum(t.minutos for t in ts) + RECOGER), "datos": sorted({x for t in ts for x in t.datos})}]
    corren = sum(t.minutos for t in ts if t.equipos > 1)
    return r + [{"papel": "equipo", "ajustes": "", "sin_modelo": False, "nombre": f"a{i}", "minutos": round(PREPARARSE + corren + 12), "datos": []} for i in range(2, max(t.equipos for t in ts) + 1)]


def escribir(m: dict, grupo: str, sitio: dict, mesa: str, salida: Path) -> Path:
    sha = lambda f: hashlib.sha256(Path(f).read_bytes()).hexdigest()
    if m["datos"]:
        with tarfile.open(sitio["datos_fichero"]) as t:
            if faltan := [x for x in m["datos"] if f"datos/{x}" not in t.getnames()]:
                raise SystemExit(f"en {sitio['datos_fichero']} faltan: {', '.join(faltan)}")
    a = argparse.Namespace(papel=m["papel"], nombre=m["nombre"], sha=sha(sitio["paquete_fichero"]), paquete=sitio["paquete"], datos=sitio["datos"] if m["datos"] else "",
                           datos_sha=sha(sitio["datos_fichero"]) if m["datos"] else "", hasta=f"+{m['minutos']}", mesa=mesa if m["papel"] == "equipo" else "", ajustes=m["ajustes"], despues="",
                           extra="", sin_modelo=m["sin_modelo"])
    salida.mkdir(parents=True, exist_ok=True)
    f = salida / f"{grupo}.{m['nombre']}.json"
    f.write_text(orden.fichero(a), encoding="utf-8")
    return f


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("trabajos", nargs="?", help="uno, o varios unidos con +")
    p.add_argument("--sitio", type=Path)
    p.add_argument("--tasa", default="", help="la que ha salido elegida")
    p.add_argument("--k", type=float, default=0.0, help="la k media de una red de un equipo (diario.jsonl), para el control; si falta, el doble de tasa")
    p.add_argument("--mesa", default="", help="http://IP:PUERTO de la mesa: escribe las órdenes de los que se unen a ella")
    p.add_argument("--velocidad", type=float, default=3000.0, help="fichas por segundo escribiendo, medidas en la primera máquina: de aquí salen los minutos de los exámenes")
    p.add_argument("--fichas", type=float, default=400.0, help="fichas de una respuesta")
    p.add_argument("--espera", type=int, default=45, help="minutos que se aguarda a que exista un examen o una red")
    p.add_argument("--salida", type=Path, default=Path("ordenes"))
    a = p.parse_args()
    sitio, tasa = json.loads(a.sitio.read_text(encoding="utf-8")) if a.sitio else {}, float(a.tasa or 0)
    sube = (min(16.0, 4 * a.k) / min(16.0, a.k)) ** 0.5 if a.k else 2.0  # lo que sube la tasa al pasar de 1 a 4 equipos
    todo = plan(a.tasa or "TASA", f"{tasa * sube:.3g}" if tasa else "DOBLE", a.velocidad, a.fichas, a.espera, sitio.get("examenes", "EXAMENES").rstrip("/"), sitio.get("redes", "REDES").rstrip("/"))
    if not a.trabajos:
        for n, t in todo.items():
            print(f"{n:13s} {t.equipos} x {t.minutos:3.0f} min   datos: {', '.join(t.datos) or 'ninguno':60s} deja {t.deja}")
        return print(f"A cada máquina hay que sumarle {PREPARARSE} minutos de prepararse y, a la primera de cada grupo, hasta {RECOGER} para recoger.")
    nombres = a.trabajos.split("+")
    ms = [m for m in maquinas(nombres, todo) if (m["papel"] == "equipo") == bool(a.mesa)]
    if not sitio:
        p.error("falta --sitio")
    if any(x in m["ajustes"] for m in ms for x in ("TASA", "DOBLE", "EXAMENES", "REDES")):
        p.error("falta --tasa, o «examenes» o «redes» en sitio.json")
    for m in ms:
        print(f"{escribir(m, a.trabajos, sitio, a.mesa, a.salida)}: {m['minutos']} minutos" + (f", imagen {IMAGEN_MOTOR}" if m["sin_modelo"] else ""))
    if not a.mesa:
        for n in nombres:
            print(f"  {n} deja {todo[n].deja}")
        if (n := max(todo[x].equipos for x in nombres)) > 1:
            print(f"Faltan {n - 1}. En cuanto el registro de a1 diga «MESA http://IP:PUERTO», repite esta orden añadiendo --mesa http://IP:PUERTO")


if __name__ == "__main__":
    main()
