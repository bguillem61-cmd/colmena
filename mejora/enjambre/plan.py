"""Las órdenes de todas las máquinas de la comparación, para no escribir ninguna a mano. Qué es cada cosa y a qué hora va: PLAN.md.

    python -m enjambre.plan                                                        los trabajos y las máquinas de cada grupo, con sus minutos
    python -m enjambre.plan calibrar-a --sitio sitio.json                          un trabajo en su máquina
    python -m enjambre.plan cuadernos --sitio sitio.json                           y, que no necesita la tasa y puede ir antes
    python -m enjambre.plan redes --sitio sitio.json --tasa 5e-5                   las que no dependen de otra: a1, s1, s2 y s3
    python -m enjambre.plan redes --sitio sitio.json --tasa 5e-5 --mesa a1=http://IP:PUERTO        las que solo ayudan a a1: a2 y a3
    python -m enjambre.plan redes … --mesa a1=http://IP:PUERTO --mesa a3=http://IP:PUERTO          la que ayuda a las dos: a4
    python -m enjambre.plan examinar --versiones 4-red4,6-base --sitio sitio.json  una máquina más, para lo que falte

Cada orden queda en ORDENES/GRUPO.MAQUINA.json. sitio.json dice de dónde se baja cada cosa y dónde está aquí, para sacar los sha256 y mirar que no
falte nada:
    {"paquete": URL, "paquete_fichero": RUTA, "datos": URL, "datos_fichero": RUTA, "examenes": URL de su carpeta, "redes": URL de su carpeta,
     "tope": "2026-12-30T16:45"}          tope: hora UTC a la que se borran todas, aunque su orden diera para más

La hora de borrarse cuenta desde que se escribe la orden: hay que escribirla justo antes de alquilar. Si una máquina se apaga y vuelve, la misma orden
sigue por donde iba. Solo biblioteca estándar.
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
# Medido en RTX 5090 el 30-12-2026: lista en 70 a 160 s; en un examen entero, 3.448 fichas/s y 354 por respuesta, y 2.935 con las más largas; una vuelta
# de un equipo, unos 40 ejercicios en 96 s. La RTX 4090 va al 42 %: no compensa.
PREPARARSE, RECOGER, HOLGURA = 5, 12, 10  # minutos hasta estar lista; para llevarse los resultados antes de que se borre; y lo que se puede retrasar todo
PREGUNTAS = 22  # lo que se tarda en tener las preguntas desde que se cierra la última red de su fase
VELOCIDAD, FICHAS, CARGAR, ENTRE = 3000.0, 400.0, 0.4, 1.5  # fichas por segundo en un examen y por respuesta; minutos de cargar el modelo, y de una carrera a otra
VUELTA = 96.0  # segundos: lo que tarda un equipo solo en cerrar un paso. Cuatro juntos lo cierran cada 60
IMAGEN_MOTOR = "ghcr.io/ggml-org/llama.cpp@sha256:fd6b85f07d65e4b370d543d4ff30417a53bb414f09362eded622a71ab3ba06d5"

# Las máquinas que hacen las redes y lo que hace cada una, por orden. «+NOMBRE» es ayudar en esa carrera, que lleva otra máquina.
# «cambios» va al final: a2 se apaga a mitad y se borra, y mientras tanto se recogen las redes de a1 y a3.
_JUNTAS = ["+red4-1", "+red4-2", "+red4-3"]
GRUPOS = {
    # Todo lo que harán las demás, en pequeño y con la bolsa provisional: dos equipos por internet, un cuaderno y un examen. No sirve para nada más.
    "ensayo": {"x1": ["ensayo-red", "ensayo-cuaderno", "examen-ensayo"], "x2": ["+ensayo-red"]},
    "redes": {
        "a1": ["red4-1", "red4-2", "red4-3", "red2-1", "cambios"],
        "a2": [*_JUNTAS, "+red2-1", "+cambios"],
        "a3": [*_JUNTAS, "red2-2", "+cambios"],
        "a4": [*_JUNTAS, "+red2-2", "+cambios"],
        # Primero red1: con ellas y los cuadernos se cierra la prueba pequeña, y sus preguntas ya existen cuando acaba sola. Se contestan
        # mientras se fabrican las de la comparación. Cada examen entero va en una máquina: todas sus versiones pasan por la misma tarjeta.
        "s1": ["red1-1", "sola-1", "examen-1", "examen-4"],
        "s2": ["red1-2", "sola-2", "examen-2", "examen-5"],
        "s3": ["red1-3", "sola-3", "examen-3", "examen-6"],
    },
    "cuadernos": {"y": ["cuaderno-1", "cuaderno-2"]},
    # Solo si sobra dinero cuando las demás están examinadas (ADENDA, 3).
    "mentiroso": {"a1": ["mentiroso", "sin-defensas"], **{m: ["+mentiroso", "+sin-defensas"] for m in ("a2", "a3", "a4")}},
}
# Qué se contesta en cada examen. Primero lo que ya está en esa máquina; lo de otras se baja, y si todavía no se ha publicado, se espera.
EXAMENES = {
    1: "1-metodo-aprender 1-base 1-metodo-cuaderno",
    2: "2-metodo-aprender 2-base 2-metodo-cuaderno",
    3: "3-metodo-aprender 3-base",
    4: "4-sola 4-red1 4-base 4-red4 4-red2",
    5: "5-sola 5-red1 5-base 5-red4 5-red2",
    6: "6-sola 6-red1 6-base 6-red4",
}
SI_SOBRA = "1-base-otras 2-base-otras 1-metodo-cuaderno-otras 2-metodo-cuaderno-otras"  # las preguntas dichas con otras palabras: se publican y no deciden nada


def _v(version: str, **mas) -> dict:
    return {"version": version} | mas


def version(n: str) -> tuple[int, dict]:
    """De «4-red4» al examen 4 y lo que entiende examinar.py. La repetición R se examina con el examen R en la prueba pequeña y con el R + 3 en la comparación."""
    k, v = int(n[0]), n[2:].removesuffix("-otras")
    r = {"version": v} if v == "base" else {"version": v, "red": f"{ {'metodo-aprender': 'red1'}.get(v, v.removeprefix('metodo-')) }-{(k - 1) % 3 + 1}"}
    if n.endswith("-otras"):
        return k, r | {"solo_copias": True, "copias": ["otras"]}
    if v == "base":
        return k, r | {"copias": ["breve"]} | ({"votos": 3, "todo": True} if k > 3 else {"votos": 2}) | ({"publicas": True} if k == 4 else {})
    return k, r | ({"todo": True} if v in ("red4", "sola") else {}) | ({"publicas": True} if v == "red4" else {})


@dataclass
class Trabajo:
    minutos: float  # sin contar prepararse ni recoger
    deja: str
    carrera: dict = field(default_factory=dict)  # lo que entiende turnos.py
    orden: str = ""  # u otra orden cualquiera, en una sola máquina
    datos: tuple = ("bolsa.jsonl",)
    imagen: str = ""
    luego: float = 0.0  # minutos de lo que esta máquina hace al final de todo, por haber llevado esa carrera


# Un examen pequeño con los últimos ejercicios de la bolsa, para el ensayo.
_MINI = """python3 -c "
import json,os
d=os.environ['DATOS']+'/'; xs=[json.loads(l) for l in open(d+'bolsa.jsonl',encoding='utf-8')][-60:]
p=[{'q':f'9-P-{i:04d}','enunciado':x['enunciado'],'idioma':x.get('idioma','es'),'max':1024} for i,x in enumerate(xs)]
for n,q in (('examen-9.preguntas',p),('examen-9.breve',p[:20]),('publicas.preguntas',[p[0]|{'q':'N-a-0'},p[1]|{'q':'N-b-1','max':1,'letras':'ABCD'}])):
 open(d+n+'.jsonl','w',encoding='utf-8').writelines(json.dumps(x,ensure_ascii=False)+chr(10) for x in q)
" """.strip()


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


def plan(tasa="TASA", doble="DOBLE", velocidad=VELOCIDAD, fichas=FICHAS, espera=120, examenes="EXAMENES", redes="REDES", versiones="", sha_lora="SHA_LORA") -> dict[str, Trabajo]:
    """`velocidad`: fichas por segundo escribiendo; `fichas`: las de una respuesta; `espera`: minutos que se aguarda a que exista un examen."""
    t = lambda n: n * fichas / velocidad / 60 + CARGAR  # minutos de contestar n preguntas, con la carga del modelo
    sin_repetir = lambda hecho, que: f"{{ [ -f {hecho} ] || {que}; }}"  # si la máquina se apaga y vuelve, la orden empieza otra vez
    marca = ("head -300 $CARRERA/apartados.jsonl > $DATOS/marca.jsonl && python3 -m abierto.examen $COPIA --preguntas $DATOS/marca.jsonl --nombre marca && "
             "python3 -m enjambre.hechos $CARRERA --mentiroso a4 --marca $COPIA/examen-marca/respuestas.jsonl > /dev/null")

    def red(equipos, r, minutos=30, lr=None, mas="", extras=None, despues=""):
        c = {"ajustes": f"--azar {azar(r)} --minutos {minutos} --lr {lr or tasa} --equipos-al-empezar {equipos}{mas}"} | ({"extras": extras} if extras else {}) | ({"despues": despues} if despues else {})
        return Trabajo(minutos + ENTRE, "su carpeta: diario, sucesos, respuestas, repasos, hechos.json y, en copias/paso-N, el añadido cerrado" + ("; la marca se cuenta en hechos.json" if despues else ""), c,
                       luego=t(300) if despues else 0.0)

    def examen(lista):
        vs = [version(x) for x in lista.replace(",", " ").split()]
        n = [preguntas(v) for _, v in vs]
        return Trabajo(sum(x for x, _ in n) * fichas / velocidad / 60 + CARGAR * sum(y for _, y in n), "respuestas/K-VERSION/: " + lista.replace(",", " "), datos=(),
                       orden=" ; ".join(f"python3 -m enjambre.examinar --examen {k} --examenes {examenes} --redes {redes} --espera {espera} --versiones '[{json.dumps(v)}]'" for k, v in vs))
    base = sin_repetir("$SALIDA/base/metodo.json", "python3 -m abierto.carrera base --semilla 1 --salida $SALIDA/base") + " && "
    cal = ("calibrar.preguntas.jsonl", "calibrar-2.preguntas.jsonl", "campana.preguntas.jsonl")
    calibrar = lambda f, n: f"python3 -m abierto.examen $SALIDA/base --preguntas {f} --nombre {n}"
    serie = lambda valores, mas="": f"python3 -m enjambre.serie --cambia lr={valores} --ajustes '--azar {azar('tasa')} --minutos 15' --bolsa $DATOS/bolsa.jsonl --salida $SALIDA{mas}"
    ensayo = [_v("base", votos=2, curva="4:10", copias=["breve"]), _v("red1", red="ensayo-red", publicas=True), _v("metodo-cuaderno", red="ensayo-cuaderno")]
    return {
        "ensayo-red": red(2, "ensayo", minutos=4, lr=5e-5),
        "ensayo-cuaderno": Trabajo(3 + ENTRE, "ensayo-cuaderno", orden="python3 -m abierto.carrera cuaderno --minutos 3 --semilla 9 --entreno $DATOS/bolsa.jsonl --salida $SALIDA/ensayo-cuaderno"),
        "examen-ensayo": Trabajo(5, "respuestas/9-VERSION/", orden=f"{_MINI} && python3 -m enjambre.examinar --examen 9 --examenes http://127.0.0.1:1 --espera 0 --versiones '{json.dumps(ensayo)}'"),
        "primera": Trabajo(11, "primera.json: tiempos, velocidades, memoria y si el añadido cambia la salida", datos=("bolsa.jsonl", "referencia.jsonl"),
                           orden="python3 -m enjambre.primera --bolsa $DATOS/bolsa.jsonl --referencia $DATOS/referencia.jsonl --minutos 11"),
        "calibrar-a": Trabajo(1.1 * t(6400), "base/examen-calibrar: las 6.400 primeras preguntas de calibrar", datos=cal,
                              orden=base + "head -6400 $DATOS/calibrar.preguntas.jsonl > $DATOS/trozo.jsonl && " + calibrar("$DATOS/trozo.jsonl", "calibrar")),
        "calibrar-b": Trabajo(1.1 * (t(CALIBRAR - 6400) + CARGAR + t(CAMPANA)), "base/examen-calibrar (las demás), base/examen-calibrar-2 y campana", datos=cal,
                              orden=base + "tail -n +6401 $DATOS/calibrar.preguntas.jsonl > $DATOS/trozo.jsonl && " + calibrar("$DATOS/trozo.jsonl", "calibrar") + " ; "
                              + calibrar("$DATOS/calibrar-2.preguntas.jsonl", "calibrar-2") + " ; "
                              + sin_repetir("$SALIDA/campana/respuestas.jsonl", "python3 -m abierto.campana contestar $DATOS/campana.preguntas.jsonl --salida $SALIDA/campana")),
        "tasa": Trabajo(3 * (15 + ENTRE) + 4 * t(800), "lr.json, con la tasa elegida y por qué; y las tres carreras enteras", orden=serie("2e-5,5e-5,1e-4")),
        **{f"tasa-{i}": Trabajo(15 + ENTRE + t(800), f"lr-{x:g}, con su nota: las tres se juntan con enjambre.serie --juntar", orden=serie(f"{x:g}", " --sin-base")) for i, x in enumerate((2e-5, 5e-5, 1e-4), 1)},
        **{f"red1-{r}": red(1, r) for r in (1, 2, 3)},
        "control-1": red(1, 1, lr=doble),
        **{f"cuaderno-{r}": Trabajo(30 + ENTRE, f"cuaderno-{r}: el método cerrado", orden=sin_repetir(
            f"$SALIDA/cuaderno-{r}/metodo.json", f"python3 -m abierto.carrera cuaderno --minutos 30 --semilla {r} --entreno $DATOS/bolsa.jsonl --salida $SALIDA/cuaderno-{r}")) for r in (1, 2)},
        **{f"red2-{r}": red(2, r) for r in (1, 2)},
        **{f"red4-{r}": red(4, r) for r in (1, 2, 3)},
        **{f"sola-{r}": red(1, r, minutos=120) for r in (1, 2, 3)},
        # Con dos equipos y vueltas de 1,6 pasos, el trabajo llegaría cada minuto y medio o más, y la regla 14 pide que no pare más de dos: aquí, de un paso.
        "cambios": red(3, 1, minutos=22, mas=" --vuelta 1", extras={"a2": "--salir-a 12", "a4": "--entrar-a 15"}),
        "mentiroso": red(4, 1, extras={"a4": "--mentir"}, despues=marca),
        "sin-defensas": red(4, 1, minutos=15, mas=" --repasar 0 --se-sale 0", extras={"a4": "--mentir"}, despues=marca),
        "grande-1": Trabajo(8 + 2 * t(PRACTICADOS), "respuestas/1-metodo-grande: el modelo mayor, sin entrenar", datos=(), imagen=IMAGEN_MOTOR,
                            orden=f"python3 -m enjambre.bajar {examenes}/examen-1.preguntas.jsonl $DATOS/examen-1.jsonl --espera {espera} && grep -E '\"q\": ?\"1-P-' $DATOS/examen-1.jsonl "
                            "> $DATOS/p-1.jsonl && LLAMA_DIR=/app python3 -m abierto.grande gemma-4-26b-a4b --preguntas $DATOS/p-1.jsonl --salida $SALIDA/respuestas/1-metodo-grande"),
        "motor": Trabajo(20, "respuestas/K-motor-base y K-motor-red4-1: los exámenes 4, 5 y 6 con el motor de la red y el modelo de 4 bits, los que quepan", datos=("red4-1.gguf",), imagen=IMAGEN_MOTOR,
                         orden=f"LLAMA_DIR=/app python3 -m enjambre.motor --examenes {examenes} --examen 4,5,6 --red red4-1 --lora $DATOS/red4-1.gguf --sha {sha_lora} --minutos 19 --salida $SALIDA"),
        **{f"examen-{k}": examen(l) for k, l in EXAMENES.items()},
        "examinar": examen(versiones or SI_SOBRA),
    }


def trozo(t: Trabajo, desde: int, hasta: int, velocidad: float, fichas: float) -> Trabajo:
    """El mismo trabajo de calibrar, con solo unas cuantas preguntas de calibrar.preguntas.jsonl."""
    cabeza = "$DATOS/calibrar.preguntas.jsonl > $DATOS/trozo.jsonl && "
    if cabeza not in t.orden:
        raise SystemExit("--desde y --hasta son solo para calibrar")
    antes, _ = t.orden.split(cabeza)
    orden_ = f"{antes.rsplit('&& ', 1)[0]}&& sed -n {desde},{hasta}p {cabeza}python3 -m abierto.examen $SALIDA/base --preguntas $DATOS/trozo.jsonl --nombre calibrar"
    return Trabajo(1.1 * (hasta - desde + 1) * fichas / velocidad / 60 + CARGAR, f"base/examen-calibrar: las preguntas {desde} a {hasta}", orden=orden_, datos=t.datos)


def reparto(grupo="redes", sin=()) -> dict[str, list[str]]:
    """Las máquinas de un grupo sin los trabajos que se quiten."""
    return {m: q for m, l in GRUPOS[grupo].items() if (q := [x for x in l if x.removeprefix("+") not in sin])}


def horario(quien: dict[str, list[str]], todo: dict[str, Trabajo]) -> dict[str, list[tuple[str, float, float]]]:
    """Cuándo empieza y acaba cada cosa en cada máquina, en minutos desde que se alquilan las primeras. Los exámenes 4, 5 y 6 no existen hasta que se cierra todo."""
    reloj, faltan, r = dict.fromkeys(quien, float(PREPARARSE)), {m: list(l) for m, l in quien.items()}, {m: [] for m in quien}
    while any(faltan.values()):
        antes = sum(map(len, faltan.values()))
        for m in quien:
            if not faltan[m] or faltan[m][0].startswith("+"):
                continue
            n = faltan[m][0]
            if n in ("examen-4", "examen-5", "examen-6"):
                if any(not x.startswith("examen-") for l in faltan.values() for x in l):
                    continue
                reloj[m] = max(reloj[m], PREGUNTAS + max(f for l in r.values() for x, _, f in l if not x.startswith("examen-")))
            juntas = [m, *(q for q, l in faltan.items() if f"+{n}" in l)]
            if all(faltan[q][0] == f"+{n}" for q in juntas[1:]):  # están todas las que la hacen
                desde = max(reloj[q] for q in juntas)
                for q in juntas:
                    r[q].append((n, desde, desde + todo[n].minutos))
                    reloj[q] = desde + todo[n].minutos
                    faltan[q].pop(0)
        if sum(map(len, faltan.values())) == antes:
            raise SystemExit(f"este reparto no puede acabar: {faltan}")
    return r


def maquinas(que: str, todo: dict[str, Trabajo], sin=(), mesas: dict[str, str] | None = None) -> list[dict]:
    """Las máquinas de un grupo que ya se pueden alquilar con las direcciones que se saben, o la de un trabajo suelto."""
    if que not in GRUPOS:
        t = todo[que]
        if t.carrera and int(t.carrera["ajustes"].split("--equipos-al-empezar ")[1].split()[0]) > 1:
            raise SystemExit(f"{que} necesita varias máquinas: va dentro de un grupo")
        return [{"nombre": "e9" if que == "examinar" else "a1", "papel": "orden" if t.orden else "mesa", "ajustes": t.orden or json.dumps([{"nombre": que} | t.carrera]),
                 "sin_modelo": bool(t.imagen), "minutos": round(PREPARARSE + t.minutos + HOLGURA + RECOGER), "datos": list(t.datos)}]
    quien, r = reparto(que, sin), []
    de, h = {x: m for m, l in quien.items() for x in l if not x.startswith("+")}, horario(quien, todo)  # de: qué máquina lleva cada cosa
    for m, l in quien.items():
        if {de[x[1:]] for x in l if x.startswith("+")} != set(mesas or {}):
            continue
        lista = [{"nombre": x[1:], "unirse": mesas[de[x[1:]]]} if x.startswith("+") else {"nombre": x} | (todo[x].carrera or {"orden": todo[x].orden}) for x in l]
        luego = sum(todo[x].luego for x in l if not x.startswith("+"))
        r.append({"nombre": m, "papel": "mesa", "ajustes": json.dumps(lista), "sin_modelo": False, "minutos": round(h[m][-1][2] + luego + HOLGURA + RECOGER),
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
    if sitio.get("tope") and orden.cuando(sitio["tope"]) < orden.cuando(a.hasta):
        a.hasta = sitio["tope"]
    salida.mkdir(parents=True, exist_ok=True)
    f = salida / f"{grupo}.{m['nombre']}.json"
    f.write_text(orden.fichero(a), encoding="utf-8")
    return f


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("que", nargs="?", help=f"un grupo ({', '.join(GRUPOS)}) o el nombre de un trabajo")
    p.add_argument("--sitio", type=Path)
    p.add_argument("--tasa", default="", help="la que ha salido elegida")
    p.add_argument("--mesa", action="append", default=[], metavar="MAQUINA=http://IP:PUERTO", help="dónde está la mesa de otra: escribe las órdenes de las que la ayudan")
    p.add_argument("--sin", default="", help="trabajos que se quitan de un grupo, separados por comas")
    p.add_argument("--versiones", default="", help="con «examinar»: lo que tiene que contestar, por ejemplo 4-red4,6-base. Si no se dice, lo que solo se hace si sobra dinero")
    p.add_argument("--lora", type=Path, help="con «motor»: el anadido.gguf que va en los datos, para poner su sha256 en la orden")
    p.add_argument("--desde", type=int, default=1, help="con calibrar-a o calibrar-b: solo las preguntas desde esta…")
    p.add_argument("--hasta", type=int, default=0, help="…hasta esta, contadas en calibrar.preguntas.jsonl; por ejemplo, para partirlo en dos máquinas")
    p.add_argument("--velocidad", type=float, default=VELOCIDAD, help="fichas por segundo escribiendo: de aquí salen los minutos de los exámenes")
    p.add_argument("--fichas", type=float, default=FICHAS, help="fichas de una respuesta")
    p.add_argument("--salida", type=Path, default=Path("ordenes"))
    a = p.parse_args()
    sitio, tasa, sin = json.loads(a.sitio.read_text(encoding="utf-8")) if a.sitio else {}, float(a.tasa or 0), set(filter(None, a.sin.split(",")))
    sube = (4 * 60 / VUELTA) ** 0.5  # lo que sube la tasa de un paso al pasar de 1 a 4 equipos: la raíz de cuántos ejercicios lleva de más
    todo = plan(a.tasa or "TASA", f"{tasa * sube:.3g}" if tasa else "DOBLE", a.velocidad, a.fichas, examenes=sitio.get("examenes", "EXAMENES").rstrip("/"),
                redes=sitio.get("redes", "REDES").rstrip("/"), versiones=a.versiones, sha_lora=hashlib.sha256(a.lora.read_bytes()).hexdigest() if a.lora else "SHA_LORA")
    if not a.que:
        for n, t in todo.items():
            print(f"{n:13s} {t.minutos:4.0f} min   datos: {', '.join(t.datos) or 'ninguno'}; deja {t.deja}")
        for g in GRUPOS:
            print(f"\n{g}, en minutos desde que se alquilan:")
            for m, l in horario(reparto(g, sin), todo).items():
                print(f"{m:3s}", "; ".join(f"{n} {i:.0f}-{f:.0f}" for n, i, f in l))
        return
    if a.hasta:
        todo[a.que] = trozo(todo[a.que], a.desde, a.hasta, a.velocidad, a.fichas)
    ms = maquinas(a.que, todo, sin, dict(x.split("=", 1) for x in a.mesa))
    if not sitio:
        p.error("falta --sitio")
    if falta := sorted({d for m in ms for x, d in (("TASA", "--tasa"), ("DOBLE", "--tasa"), ("EXAMENES", "«examenes» en sitio.json"), ("REDES", "«redes» en sitio.json"), ("SHA_LORA", "--lora")) if x in m["ajustes"]}):
        p.error("falta " + " y ".join(falta))
    for m in ms:
        print(f"{escribir(m, a.que, sitio, a.salida)}: {m['minutos']} minutos" + (f", imagen {IMAGEN_MOTOR}" if m["sin_modelo"] else ""))
    if a.que in GRUPOS and not a.mesa and any(x.startswith("+") for l in GRUPOS[a.que].values() for x in l):
        print(f"En cuanto el registro de {ms[0]['nombre']} diga «MESA http://IP:PUERTO», la misma orden con --mesa {ms[0]['nombre']}=http://IP:PUERTO saca las que la ayudan. La que ayuda también a a3, con las dos --mesa.")


if __name__ == "__main__":
    main()
