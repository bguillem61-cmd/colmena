"""Las órdenes de todas las máquinas de la comparación, para no escribir ninguna a mano. Qué es cada cosa y a qué hora va: PLAN.md.

    python -m enjambre.plan                                                         los trabajos y las diez máquinas de la fase 3, con sus minutos
    python -m enjambre.plan calibrar-a --sitio sitio.json                           un trabajo en su máquina
    python -m enjambre.plan fase3 --sitio sitio.json --tasa 5e-5                    las seis máquinas que no dependen de otra
    python -m enjambre.plan fase3 --sitio sitio.json --tasa 5e-5 --mesa a1=http://IP:PUERTO       las tres que ayudan a a1; igual con x

Cada orden queda en ORDENES/GRUPO.MAQUINA.json. sitio.json dice de dónde se baja cada cosa y dónde está aquí, para sacar los sha256 y mirar que no
falte nada:
    {"paquete": URL, "paquete_fichero": RUTA, "datos": URL, "datos_fichero": RUTA, "examenes": URL de su carpeta}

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

PRACTICADOS, RESERVADOS, CALIBRAR, CAMPANA, OTRAS = 1960, 1500, 10016 + 1088, 1776, 1829  # preguntas
PREPARARSE, RECOGER = 12, 12  # minutos hasta tener el modelo listo, y para llevarse los resultados antes de que se borre
PREGUNTAS, HOLGURA = 20, 25  # lo que se tarda en tener el examen desde que se cierra la última red, y lo que se puede retrasar
IMAGEN_MOTOR = "ghcr.io/ggml-org/llama.cpp@sha256:fd6b85f07d65e4b370d543d4ff30417a53bb414f09362eded622a71ab3ba06d5"

# Las diez máquinas de la fase 3 y lo que hace cada una, por orden. «+NOMBRE» es ayudar en esa carrera, que lleva otra máquina.
FASE3 = {
    "a1": ["red4-1", "red4-2", "red4-3", "cambios", "examen", "mentiroso", "sin-defensas"],
    **{a: ["+red4-1", "+red4-2", "+red4-3", "+cambios", "examen", "+mentiroso", "+sin-defensas"] for a in ("a2", "a3", "a4")},
    "x": ["red1-1", "red2-1", "red2-2", "examen"],
    "y": ["red1-2", "+red2-1", "+red2-2", "cuaderno-2", "examen"],
    "z": ["red1-3", "cuaderno-1", "control-1", "examen"],
    "s1": ["sola-1", "examen"], "s2": ["sola-2", "examen"], "s3": ["sola-3", "examen"],
}
DESPUES_DEL_EXAMEN = ("mentiroso", "sin-defensas")  # se pueden quitar sin perder nada de lo demás


def _v(version: str, red="", **mas) -> dict:
    return {"version": version} | ({"red": red} if red else {}) | mas


# Quién contesta qué: cada red, en la máquina que la ha hecho, y el modelo de partida repartido entre las que tienen hueco. (examen, versiones)
EXAMENES = {
    "a1": [(3 + r, [_v("red4", f"red4-{r}", todo=True, publicas=True)]) for r in (1, 2, 3)],
    "a2": [(1, [_v("base", votos=2, curva="16:490")])],
    "a3": [(4, [_v("base", votos=3, copias=["breve"], todo=True, publicas=True)])],
    "a4": [(5, [_v("base", votos=3, copias=["breve"], todo=True)]), (1, [_v("base", solo_copias=True, copias=["otras"])])],
    "x": [(4, [_v("red1", "red1-1"), _v("red2", "red2-1")]), (5, [_v("red2", "red2-2")]), (1, [_v("metodo-aprender", "red1-1"), _v("base", solo_copias=True, copias=["breve"], curva="16:490")])],
    "y": [(5, [_v("red1", "red1-2")]), (2, [_v("metodo-aprender", "red1-2"), _v("metodo-cuaderno", "cuaderno-2", copias=["otras"])])],
    "z": [(6, [_v("red1", "red1-3")]), (4, [_v("control", "control-1")]), (3, [_v("metodo-aprender", "red1-3")]), (1, [_v("metodo-cuaderno", "cuaderno-1", copias=["otras"])])],
    "s1": [(4, [_v("sola", "sola-1", todo=True)]), (6, [_v("base", votos=3, copias=["breve"], todo=True)])],
    "s2": [(5, [_v("sola", "sola-2", todo=True)]), (2, [_v("base", votos=2, copias=["breve", "otras"])])],
    "s3": [(6, [_v("sola", "sola-3", todo=True)]), (3, [_v("base", votos=2, copias=["breve"])])],
}


@dataclass
class Trabajo:
    minutos: float  # sin contar prepararse ni recoger
    deja: str
    carrera: dict = field(default_factory=dict)  # lo que entiende turnos.py
    orden: str = ""  # u otra orden cualquiera, en una sola máquina
    datos: tuple = ("bolsa.jsonl",)
    imagen: str = ""
    luego: float = 0.0  # minutos de lo que esta máquina hace al final de todo, por haber llevado esa carrera


def azar(repeticion) -> str:
    """El mismo en todas las redes de una repetición: empiezan del mismo añadido y practican los ejercicios en el mismo orden."""
    return hashlib.sha256(f"enjambre/{repeticion}".encode()).hexdigest()


def preguntas(v: dict) -> tuple[float, int]:
    """Cuántas respuestas da una versión, en respuestas normales, y cuántas veces carga el modelo."""
    n, veces = 0.0, 0
    curva, de = map(int, v.get("curva", "0:0").split(":"))
    if not v.get("solo_copias"):
        votos = v.get("votos", 0)
        n, veces = PRACTICADOS * (1 + votos) + RESERVADOS * bool(v.get("todo")) + de * max(0, curva - votos), 1
    for c in v.get("copias", []):  # con la frase breve se escribe menos de la mitad
        n, veces = n + (0.4 * (PRACTICADOS + de * curva) if c == "breve" else OTRAS), veces + 1
    return (n + 750, veces + 1) if v.get("publicas") else (n, veces)  # 2.291 públicas, pero 1.500 son de una letra


def plan(tasa="TASA", doble="DOBLE", velocidad=3000.0, fichas=400.0, espera=120, examenes="EXAMENES", redes="") -> dict[str, Trabajo]:
    """`velocidad`: fichas por segundo escribiendo; `fichas`: las de una respuesta; `espera`: minutos que se aguarda a que exista un examen."""
    t = lambda n: n * fichas / velocidad / 60 + 1.2  # minutos de contestar n preguntas, con la carga del modelo
    marca = ("head -300 $CARRERA/apartados.jsonl > $DATOS/marca.jsonl && python3 -m abierto.examen $COPIA --preguntas $DATOS/marca.jsonl --nombre marca && "
             "python3 -m enjambre.hechos $CARRERA --mentiroso a4 --marca $COPIA/examen-marca/respuestas.jsonl > /dev/null")

    def red(equipos, r, minutos=30, lr=None, mas="", extras=None, despues=""):
        c = {"ajustes": f"--azar {azar(r)} --minutos {minutos} --lr {lr or tasa} --equipos-al-empezar {equipos}{mas}"} | ({"extras": extras} if extras else {}) | ({"despues": despues} if despues else {})
        return Trabajo(minutos + 3, "su carpeta: diario, sucesos, respuestas, repasos, hechos.json y, en copias/paso-N, el añadido cerrado" + ("; la marca se cuenta en hechos.json" if despues else ""), c,
                       luego=t(300) if despues else 0.0)

    def examen(maquina):
        trozos = [f"python3 -m enjambre.examinar --examen {k} --examenes {examenes}{f' --redes {redes}' if redes else ''} --espera {espera} --versiones '{json.dumps(vs)}'" for k, vs in EXAMENES[maquina]]
        n = [preguntas(v) for _, vs in EXAMENES[maquina] for v in vs]
        return Trabajo(sum(x for x, _ in n) * fichas / velocidad / 60 + 1.2 * sum(y for _, y in n), "respuestas/K-VERSION/: " + ", ".join(
            f"{k}-{v['version']}{c}" for k, vs in EXAMENES[maquina] for v in vs for c in ([""] if not v.get("solo_copias") else []) + [f"-{x}" for x in v.get("copias", [])]),
            orden=" ; ".join(trozos), datos=())
    base, cal = "python3 -m abierto.carrera base --semilla 1 --salida $SALIDA/base && ", ("calibrar.preguntas.jsonl", "calibrar-2.preguntas.jsonl", "campana.preguntas.jsonl")
    calibrar = lambda f, n: f"python3 -m abierto.examen $SALIDA/base --preguntas {f} --nombre {n}"
    serie = lambda valores, mas="": f"python3 -m enjambre.serie --cambia lr={valores} --ajustes '--azar {azar('tasa')} --minutos 15' --bolsa $DATOS/bolsa.jsonl --salida $SALIDA{mas}"
    return {
        "primera": Trabajo(11, "primera.json: tiempos, velocidades, memoria y si el añadido cambia la salida", datos=("bolsa.jsonl", "referencia.jsonl"),
                           orden="python3 -m enjambre.primera --bolsa $DATOS/bolsa.jsonl --referencia $DATOS/referencia.jsonl --minutos 11"),
        "calibrar-a": Trabajo(1.1 * t(6400), "base/examen-calibrar: las 6.400 primeras preguntas de calibrar", datos=cal,
                              orden=base + "head -6400 $DATOS/calibrar.preguntas.jsonl > $DATOS/trozo.jsonl && " + calibrar("$DATOS/trozo.jsonl", "calibrar")),
        "calibrar-b": Trabajo(1.1 * (t(CALIBRAR - 6400) + 1.2 + t(CAMPANA)), "base/examen-calibrar (las demás), base/examen-calibrar-2 y campana", datos=cal,
                              orden=base + "tail -n +6401 $DATOS/calibrar.preguntas.jsonl > $DATOS/trozo.jsonl && " + calibrar("$DATOS/trozo.jsonl", "calibrar") + " ; "
                              + calibrar("$DATOS/calibrar-2.preguntas.jsonl", "calibrar-2") + " ; python3 -m abierto.campana contestar $DATOS/campana.preguntas.jsonl --salida $SALIDA/campana"),
        "tasa": Trabajo(3 * 17 + 4 * t(800), "lr.json, con la tasa elegida y por qué; y las tres carreras enteras", orden=serie("2e-5,5e-5,1e-4")),
        **{f"tasa-{i}": Trabajo(17 + t(800), f"lr-{x:g}, con su nota: las tres se juntan con enjambre.serie --juntar", orden=serie(f"{x:g}", " --sin-base")) for i, x in enumerate((2e-5, 5e-5, 1e-4), 1)},
        **{f"red1-{r}": red(1, r) for r in (1, 2, 3)},
        "control-1": red(1, 1, lr=doble),
        **{f"cuaderno-{r}": Trabajo(33, f"cuaderno-{r}: el método cerrado", orden=f"python3 -m abierto.carrera cuaderno --minutos 30 --semilla {r} --entreno $DATOS/bolsa.jsonl --salida $SALIDA/cuaderno-{r}")
           for r in (1, 2)},
        **{f"red2-{r}": red(2, r) for r in (1, 2)},
        **{f"red4-{r}": red(4, r) for r in (1, 2, 3)},
        **{f"sola-{r}": red(1, r, minutos=120) for r in (1, 2, 3)},
        "cambios": red(3, 1, extras={"a3": "--salir-a 12", "a4": "--entrar-a 15"}),
        "mentiroso": red(4, 1, extras={"a4": "--mentir"}, despues=marca),
        "sin-defensas": red(4, 1, minutos=15, mas=" --repasar 0 --se-sale 0", extras={"a4": "--mentir"}, despues=marca),
        "grande-1": Trabajo(8 + 2 * t(PRACTICADOS), "respuestas/1-metodo-grande: el modelo mayor, sin entrenar", datos=(), imagen=IMAGEN_MOTOR,
                            orden=f"python3 -m enjambre.bajar {examenes}/examen-1.preguntas.jsonl $DATOS/examen-1.jsonl --espera {espera} && grep -E '\"q\": ?\"1-P-' $DATOS/examen-1.jsonl "
                            "> $DATOS/p-1.jsonl && LLAMA_DIR=/app python3 -m abierto.grande gemma-4-26b-a4b --preguntas $DATOS/p-1.jsonl --salida $SALIDA/respuestas/1-metodo-grande"),
        **{f"examen-{m}": examen(m) for m in EXAMENES},
    }


def reparto(sin=()) -> dict[str, list[str]]:
    """FASE3 sin lo que se quite, con cada «examen» por su nombre."""
    return {m: [f"examen-{m}" if x == "examen" else x for x in l if x.removeprefix("+") not in sin] for m, l in FASE3.items()}


def horario(quien: dict[str, list[str]], todo: dict[str, Trabajo]) -> dict[str, list[tuple[str, float, float]]]:
    """Cuándo empieza y acaba cada cosa en cada máquina, en minutos desde que se alquilan. Los exámenes, cuando se ha cerrado todo lo que va antes."""
    reloj, faltan, r = dict.fromkeys(quien, float(PREPARARSE)), {m: list(l) for m, l in quien.items()}, {m: [] for m in quien}

    def hacer(nombre, ms, desde):
        fin = desde + todo[nombre].minutos
        for m in ms:
            r[m].append((nombre, desde, fin))
            reloj[m] = fin
            faltan[m].pop(0)
    while any(faltan.values()):
        antes = sum(map(len, faltan.values()))
        for m in quien:
            if not faltan[m] or faltan[m][0].startswith("+"):
                continue
            n = faltan[m][0]
            if n.startswith("examen-"):
                if all(not l or l[0].startswith("examen-") for l in faltan.values()):  # a la vez: cuando nadie tiene nada por cerrar
                    cierra = max(reloj.values())
                    for q in [q for q, l in faltan.items() if l]:
                        hacer(faltan[q][0], [q], cierra + PREGUNTAS)
                continue
            ayudan = [q for q, l in faltan.items() if f"+{n}" in l]
            if all(faltan[q][0] == f"+{n}" for q in ayudan):
                hacer(n, [m, *ayudan], max(reloj[q] for q in [m, *ayudan]))
        if sum(map(len, faltan.values())) == antes:
            raise SystemExit(f"este reparto no puede acabar: {faltan}")
    return r


def maquinas(que: str, todo: dict[str, Trabajo], sin=(), mesas: dict[str, str] | None = None) -> list[dict]:
    """Las máquinas de la fase 3 que ya se pueden alquilar con las direcciones que se saben, o la de un trabajo suelto."""
    if que != "fase3":
        t = todo[que]
        if t.carrera and int(t.carrera["ajustes"].split("--equipos-al-empezar ")[1].split()[0]) > 1:
            raise SystemExit(f"{que} necesita varias máquinas: va dentro de la fase 3")
        return [{"nombre": "a1", "papel": "orden" if t.orden else "mesa", "ajustes": t.orden or json.dumps([{"nombre": que} | t.carrera]), "sin_modelo": bool(t.imagen),
                 "minutos": round(PREPARARSE + t.minutos + (PREGUNTAS + HOLGURA if que == "grande-1" or que.startswith("examen-") else 0) + RECOGER), "datos": list(t.datos)}]
    quien, r = reparto(sin), []
    de = {x: m for m, l in quien.items() for x in l if not x.startswith("+")}  # qué máquina lleva cada cosa
    h = horario(quien, todo)
    for m, l in quien.items():
        necesita = {de[x[1:]] for x in l if x.startswith("+")}
        if necesita - set(mesas or {}) or bool(mesas) != bool(necesita):
            continue
        lista = [{"nombre": x[1:], "unirse": mesas[de[x[1:]]]} if x.startswith("+") else {"nombre": x} | (todo[x].carrera or {"orden": todo[x].orden}) for x in l]
        r.append({"nombre": m, "papel": "mesa", "ajustes": json.dumps(lista), "sin_modelo": False, "minutos": round(h[m][-1][2] + sum(todo[x].luego for x in l if not x.startswith("+")) + HOLGURA + RECOGER),
                  "datos": sorted({d for x in l if not x.startswith("+") for d in todo[x].datos})})
    return r


def escribir(m: dict, grupo: str, sitio: dict, salida: Path) -> Path:
    if malas := [x for x in ("paquete", "datos") if (x == "paquete" or m["datos"]) and not str(sitio[x]).startswith(("https://", "http://", "file://"))]:
        raise SystemExit(f"en sitio.json falta la dirección de: {', '.join(malas)}")  # sin ella la máquina se alquilaría para nada
    sha = lambda f: hashlib.sha256(Path(f).read_bytes()).hexdigest()
    if m["datos"]:
        with tarfile.open(sitio["datos_fichero"]) as t:
            if faltan := [x for x in m["datos"] if f"datos/{x}" not in t.getnames()]:
                raise SystemExit(f"en {sitio['datos_fichero']} faltan: {', '.join(faltan)}")
    a = argparse.Namespace(papel=m["papel"], nombre=m["nombre"], sha=sha(sitio["paquete_fichero"]), paquete=sitio["paquete"], datos=sitio["datos"] if m["datos"] else "",
                           datos_sha=sha(sitio["datos_fichero"]) if m["datos"] else "", hasta=f"+{m['minutos']}", mesa="", ajustes=m["ajustes"], despues="", extra="", sin_modelo=m["sin_modelo"])
    salida.mkdir(parents=True, exist_ok=True)
    f = salida / f"{grupo}.{m['nombre']}.json"
    f.write_text(orden.fichero(a), encoding="utf-8")
    return f


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("que", nargs="?", help="fase3, o el nombre de un trabajo")
    p.add_argument("--sitio", type=Path)
    p.add_argument("--tasa", default="", help="la que ha salido elegida")
    p.add_argument("--k", type=float, default=0.0, help="la k media de una red de un equipo (diario.jsonl), para el control; si falta, el doble de tasa")
    p.add_argument("--mesa", action="append", default=[], metavar="MAQUINA=http://IP:PUERTO", help="dónde está la mesa de otra: escribe las órdenes de las que la ayudan")
    p.add_argument("--sin", default="", help=f"trabajos que se quitan de la fase 3, separados por comas; sin perder nada más, {' y '.join(DESPUES_DEL_EXAMEN)}")
    p.add_argument("--velocidad", type=float, default=3000.0, help="fichas por segundo escribiendo, medidas en la primera máquina: de aquí salen los minutos de los exámenes")
    p.add_argument("--fichas", type=float, default=400.0, help="fichas de una respuesta")
    p.add_argument("--salida", type=Path, default=Path("ordenes"))
    a = p.parse_args()
    sitio, tasa, sin = json.loads(a.sitio.read_text(encoding="utf-8")) if a.sitio else {}, float(a.tasa or 0), set(filter(None, a.sin.split(",")))
    sube = (min(16.0, 4 * a.k) / min(16.0, a.k)) ** 0.5 if a.k else 2.0  # lo que sube la tasa al pasar de 1 a 4 equipos
    todo = plan(a.tasa or "TASA", f"{tasa * sube:.3g}" if tasa else "DOBLE", a.velocidad, a.fichas, examenes=sitio.get("examenes", "EXAMENES").rstrip("/"), redes=sitio.get("redes", "").rstrip("/"))
    if not a.que:
        for n, t in todo.items():
            print(f"{n:13s} {t.minutos:4.0f} min   datos: {', '.join(t.datos) or 'ninguno'}; deja {t.deja}")
        print("\nFase 3, en minutos desde que se alquilan:")
        for m, l in horario(reparto(sin), todo).items():
            print(f"{m:3s}", "; ".join(f"{n} {i:.0f}-{f:.0f}" for n, i, f in l))
        return
    ms = maquinas(a.que, todo, sin, dict(x.split("=", 1) for x in a.mesa))
    if not sitio:
        p.error("falta --sitio")
    if any(x in m["ajustes"] for m in ms for x in ("TASA", "DOBLE", "EXAMENES")):
        p.error("falta --tasa, o la dirección de «examenes» en sitio.json")
    for m in ms:
        print(f"{escribir(m, a.que, sitio, a.salida)}: {m['minutos']} minutos" + (f", imagen {IMAGEN_MOTOR}" if m["sin_modelo"] else ""))
    if a.que == "fase3" and not a.mesa:
        print("En cuanto los registros de a1 y de x digan «MESA http://IP:PUERTO»: la misma orden con --mesa a1=http://IP:PUERTO saca a2, a3 y a4; con --mesa x=http://IP:PUERTO, y.")


if __name__ == "__main__":
    main()
