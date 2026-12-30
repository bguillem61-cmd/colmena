"""Lanza y sigue los trabajos alquilados en Hugging Face Jobs con su API normal, sin instalar nada.

Nada se lanza sin `--si`. Antes se escribe siempre lo máximo que puede costar, y si eso más lo ya gastado pasa del
tope (18 dólares), no se lanza. Para subirlo hay que decirlo cada vez con `--subir-tope`, y nunca puede pasar de 25.
Lo gastado se cuenta con la lista de trabajos de la organización, no solo con los apuntes de esta carpeta.
Con `--simular` se escriben las peticiones exactas y no se envía ninguna.

La clave nunca pasa por aquí: la pone la red al salir, o se toma de HF_TOKEN si existe, y no se escribe jamás.
Lo que entra en los trabajos va a un repositorio de datos público y se monta por su número de versión, así que
cualquiera puede ver con qué se calculó. Lo que sale va a un «bucket» que se monta para escribir.

    python -m entrenar.alquilar maquinas
    python -m entrenar.alquilar preparar --ciclo C --org ORG [--simular|--si]
    python -m entrenar.alquilar subir    --ciclo C --org ORG [--simular|--si]
    python -m entrenar.alquilar lanzar 0 --ciclo C --org ORG [--simular|--si]     (trabajos: previo, 0, 0b, 1, 2, control, vigilante, 3)
    python -m entrenar.alquilar seguir   --ciclo C --org ORG
    python -m entrenar.alquilar bajar c1/finalista-1 --ciclo C --org ORG
    python -m entrenar.alquilar parar    --ciclo C --org ORG --si
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import json
import math
import os
import re
import ssl
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

from . import conversor, modelos
from . import formatos as fo

WEB = "https://huggingface.co"
MEJORA = Path(__file__).resolve().parent.parent
TOPE_USD, MAXIMO_USD = 18.0, 25.0  # sin impuestos
IMAGEN = "pytorch/pytorch@sha256:3c0b174a1339193a5bcc4b37d737c9f5ca3c4782a2293d3888e4271367eddf44"  # 2.14.1, CUDA 13
IMAGEN_CUDA12 = "pytorch/pytorch@sha256:1262abc856a428933c0477b4be87079173a0b087b7691c47fcb396b7b5775c56"  # si el controlador es viejo
IMAGEN_MOTOR = "ghcr.io/ggml-org/llama.cpp@sha256:fd6b85f07d65e4b370d543d4ff30417a53bb414f09362eded622a71ab3ba06d5"  # v1.2.0
SABOR, OTROS_SABORES = "l40sx1", ("a10g-large",)
FILAS = {"l40sx1": 256}  # respuestas a la vez; en las tarjetas de 24 GB, la mitad
MAX_FICHERO = 9 << 20  # por encima, el repositorio exige otra forma de subida: los JSONL se parten
EXAMEN = ("congelacion.json", "azar.json", "vetados.json", "repaso-sorteo.json")  # del examen no se sube nada más: el resto lleva textos ajenos
CODIGO = ("entrenar/*.py", "entrenar/*.sh", "entrenar/requisitos.txt", "comun/*.py", *(f"{c}/*.{x}" for c in ("veredicto", "examen_base", "banco") for x in ("py", "json", "txt", "sh")),
          "banco/*.jsonl", "banco/instantaneas/*", "../spec/manifiestos/*.json")

# El lector de ficheros del motor (gguf) y el conversor van con el código de llama.cpp que se sube en /e/llama.
INSTALA = ("set -euo pipefail; export PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 HF_HUB_OFFLINE=1 CUBLAS_WORKSPACE_CONFIG=:4096:8 "
           "PYTORCH_CUDA_ALLOC_CONF=expandable_segments:True PYTHONPATH=/e/llama/gguf-py; "
           "cd /e/mejora; python -m pip install -q --no-cache-dir --no-deps --require-hashes -r entrenar/requisitos.txt; ")
AJUSTES = {"sabor": SABOR, "objetivos": "todo", "r": 16, "tope_usd": TOPE_USD, "max_fichas": 384, "pasos_grpo": 100, "pasos_prueba": 50, "corrector": "comun.correctores:corregir",
           "maquinas_intentos": 2, "imagen": IMAGEN, "minutos_intentos": 40, "minutos_grpo": 90, "minutos_control": 30, "minutos_examen": 120,
           "orden_examen": "", "turno": "<turno>", "azar_entreno": "<azar_entreno>", "solo_pruebas": ""}


def servido(man: dict) -> dict:
    """En qué repositorio de Hugging Face está el fichero de la red, según las fuentes del manifiesto."""
    for u in man["modelo"]["fuentes"]:
        if x := re.fullmatch(r"https://huggingface\.co/([\w.-]+/[\w.-]+)/resolve/([\w.-]+)/([\w./-]+)", u):
            return dict(zip(("source", "revision", "archivo"), x.groups()))
    raise SystemExit("el manifiesto no dice ningún sitio de Hugging Face del que montar el modelo")


def volumen(modelo: dict, donde: str) -> dict:
    return {"type": "model", "source": modelo["source"], "revision": modelo["revision"], "mountPath": donde}


def preparar_base(man: dict, e: str, modelo: dict) -> tuple[list[dict], str]:
    """Qué se monta y qué se ejecuta para dejar en /tmp/base los pesos con los que se entrena, ya comprobados.

    Se copian al disco de la máquina porque leerlos a saltos de una carpeta montada por red sería lento.
    """
    f = modelos.del_manifiesto(man)
    if f.pesos:
        return [volumen(dict(zip(("source", "revision"), f.pesos)), "/base")], (
            "mkdir -p /tmp/base; cp /base/config.json /base/tokenizer.json /base/tokenizer_config.json /base/model.safetensors /tmp/base/; "
            f"python -m entrenar.comprobar pesos --base /tmp/base --manifiesto {e}/manifiesto.json; ")
    return [volumen(modelo, "/gguf")], (
        f"cp /gguf/{modelo['archivo']} /tmp/modelo.gguf; python -m entrenar.desempaquetar --modelo /tmp/modelo.gguf --manifiesto {e}/manifiesto.json "
        "--salida /tmp/base --hilos 8; rm /tmp/modelo.gguf; ")


def trabajos(c: str, ajustes: dict, man: dict, modelo: dict | None = None, sabor=SABOR) -> dict[str, list[dict]]:
    """Órdenes de cada trabajo. c: nombre del ciclo; ajustes: los de ciclo.json (lo que falte, como en AJUSTES)."""
    a = AJUSTES | ajustes
    e, s, modelo = f"/e/{c}", f"/c/{c}", modelo or servido(man)
    montar, base = preparar_base(man, e, modelo)

    def py(modulo, resto):
        return f"python -m entrenar.{modulo} --base /tmp/base --manifiesto {e}/manifiesto.json {resto} {a['solo_pruebas']}".strip()

    forma, largo, filas = f"--objetivos {a['objetivos']} --r {a['r']}", f"--max-fichas {a['max_fichas']}", f"--filas {FILAS.get(sabor, 128)}"
    cincuenta = py("entrenar", f"{forma} --datos {e}/prueba-50.jsonl --turnos {e}/turnos-prueba.json --azar {'50' * 32} --aparte 0 --vueltas 50 "
                   f"--pasos {a['pasos_prueba']} --salida {s}/trabajo0/cincuenta-X")
    cero = [
        py("comprobar tarjeta", f"--banco {e}/banco-referencia.jsonl --referencia {e}/referencia.jsonl --tipo bf16 mixto --salida {s}/trabajo0")
        + " || echo COMPROBACION_CON_FALLOS",
        cincuenta.replace("cincuenta-X", "cincuenta-1"),
        py("grpo", f"{forma} {largo} --banco {e}/banco-referencia.jsonl --lista {e}/lista-prueba.jsonl --corrector {a['corrector']} --azar {'60' * 32} "
           f"--pasos 5 --salida {s}/trabajo0/grpo-5"),
        py("intentos_gpu", f"{largo} {filas} --banco {e}/banco-tasas.jsonl --turnos {e}/turnos-prueba.json --turno 0 --salida {s}/trabajo0/tasas")]
    n, uno = a["maquinas_intentos"], []
    for i in range(n):
        escribir, parte = f"{largo} {filas} --turnos {e}/turnos.json --turno {a['turno']} --parte {i}/{n}", f"parte-{i:02d}-de-{n:02d}"
        uno.append("; ".join([
            py("intentos_gpu", f"{escribir} --banco {e}/banco.jsonl --salida {s}/intentos"),
            py("intentos_gpu", f"{escribir} --banco {e}/recuerdo.jsonl --intentos 4 --salida {s}/intentos-recuerdo"),
            py("repasar", f"--banco {e}/banco.jsonl {e}/recuerdo.jsonl --turnos {e}/turnos.json --intentos {s}/intentos/{parte} "
               f"{s}/intentos-recuerdo/{parte} --corrector {a['corrector']} --salida {s}/revisiones/maquina-{i}")]))
    grpo = py("grpo", f"{forma} {largo} --banco {e}/banco.jsonl --lista {e}/aprendibles.jsonl --corrector {a['corrector']} --azar {a['azar_entreno']} "
              f"--pasos {a['pasos_grpo']} --salida {s}/finalista-X")
    control = py("entrenar", f"{forma} --datos {e}/datos.jsonl --turnos {e}/turnos.json --azar {a['azar_entreno']} --salida {s}/control")

    def y_convertir(orden, nombre):
        """Con lo entrenado ya a salvo, lo pasa al formato del motor. Si fallara, se puede repetir en cualquier ordenador."""
        return (f"{orden}; python -m entrenar.convertir --base /tmp/base --entreno {s}/{nombre} --llama /e/llama --salida {s}/{nombre}.gguf"
                " || echo CONVERSION_FALLIDA")

    def t(nombre, orden, minutos):
        return {"nombre": nombre, "orden": INSTALA + base + orden, "minutos": minutos, "imagen": a["imagen"], "montar": montar}

    # Lo mismo que harán las máquinas caras antes de empezar, en una de un céntimo la hora: instalar, montar, comprobar y escribir.
    previo = [
        t("previo", f"python -m entrenar.comprobar montajes --leer /tmp/base {e} --salida {s}/previo", 40) | {"sabor": "cpu-basic"},
        {"nombre": "previo-motor", "orden": f"set -e; ls -l /app/llama-server /gguf; python3 --version; mkdir -p {s}/previo; echo 1 > {s}/previo/motor.txt",
         "minutos": 15, "imagen": IMAGEN_MOTOR, "montar": [volumen(modelo, "/gguf")], "sabor": "cpu-basic"}]
    return {
        "previo": previo,
        "0": [t("trabajo0", "; ".join(cero), 50)],
        "0b": [t("trabajo0b", cincuenta.replace("cincuenta-X", "cincuenta-2"), 20)],
        "1": [t(f"intentos-{i}", o, a["minutos_intentos"]) for i, o in enumerate(uno)],
        "2": [t(f"finalista-{i}", y_convertir(grpo.replace("finalista-X", f"finalista-{i}"), f"finalista-{i}"), a["minutos_grpo"]) for i in (1, 2)],
        "control": [t("control", y_convertir(control, "control"), a["minutos_control"])],
        # El modelo que etiqueta las respuestas de seguridad del examen: se baja, se comprueba y se convierte una vez, sin tarjeta.
        "vigilante": [{"nombre": "vigilante", "orden": INSTALA + "python -m veredicto.guardia --pesos /tmp/g; python /e/llama/convert_hf_to_gguf.py --outtype q8_0 "
                       "--outfile /tmp/v.gguf /tmp/g; cp /tmp/v.gguf /c/vigilante.gguf; sha256sum /tmp/v.gguf", "minutos": 60, "imagen": a["imagen"], "montar": [],
                       "sabor": "cpu-upgrade"}],
        "3": [{"nombre": "examen", "orden": a["orden_examen"] or f"bash /e/mejora/entrenar/examen_alquilado.sh {c} /gguf/{modelo['archivo']} {man['modelo'].get('archivo')}",
               "minutos": a["minutos_examen"], "imagen": IMAGEN_MOTOR, "montar": [volumen(modelo, "/gguf")], "privado": True}],
    }


# --- Red ---


class Web:
    def __init__(self, simular: bool):
        self.simular, self.siguiente = simular, ""
        self.abrir = urllib.request.build_opener(urllib.request.HTTPSHandler(context=ssl.create_default_context()),
                                                 urllib.request.ProxyHandler()).open

    def pedir(self, metodo: str, ruta: str, cuerpo=None, tipo="application/json", muestra=None, publico=False, espera=120, crudo=False):
        """Una petición a la API. `muestra` es lo que se escribe al simular en lugar de un cuerpo muy largo."""
        datos = cuerpo if isinstance(cuerpo, bytes) or cuerpo is None else json.dumps(cuerpo).encode()
        if self.simular and not publico:
            print(f"\n{metodo} {WEB}{ruta}\nAuthorization: Bearer <la pone la red al salir>")
            if datos is not None:
                print(f"Content-Type: {tipo}\n\n{muestra or json.dumps(cuerpo, ensure_ascii=False, indent=1)}")
            return None
        q = self._peticion(metodo, ruta, datos, tipo, publico)
        for intento in range(5):
            try:
                with self.abrir(q, timeout=espera) as r:
                    x = re.search(r'<([^>]+)>;\s*rel="next"', r.headers.get("Link") or "")
                    self.siguiente = x[1].removeprefix(WEB) if x else ""
                    b = r.read()
                    return b if crudo else json.loads(b) if b else {}
            except urllib.error.HTTPError as e:
                texto = e.read()[:600].decode("utf-8", "replace")
                if e.code in (401, 403):
                    raise SystemExit(f"Hugging Face no reconoce la clave ({e.code}): falta guardarla para huggingface.co o no tiene permiso. {texto}")
                if e.code == 409:
                    return {"ya_existe": True}
                # Solo se repite lo que no puede crear dos cosas: una petición de lanzar nunca se repite sola.
                if metodo != "GET" or e.code not in (408, 429, 500, 502, 503, 504) or intento == 4:
                    raise SystemExit(f"{metodo} {ruta}: error {e.code}: {texto}")
            except OSError as e:
                if metodo != "GET" or intento == 4:
                    raise SystemExit(f"{metodo} {ruta}: {e}")
            time.sleep(2 * 2**intento)

    def todas(self, ruta: str) -> list:
        """Una lista que llega por páginas, entera."""
        r = []
        while ruta:
            r += self.pedir("GET", ruta) or []
            ruta = self.siguiente
            if ruta and not ruta.startswith("/api/"):
                raise SystemExit(f"no me fío de la página siguiente: {ruta}")
        return r

    def _peticion(self, metodo, ruta, datos=None, tipo="", publico=False):
        q = urllib.request.Request(WEB + ruta, datos, {"User-Agent": "mejora-entrenar/1"}, method=metodo)
        if datos is not None:
            q.add_header("Content-Type", tipo)
        if not publico and os.environ.get("HF_TOKEN"):
            q.add_unredirected_header("Authorization", "Bearer " + os.environ["HF_TOKEN"])  # no se manda a otro sitio si hay desvío
        return q

    def goteo(self, ruta: str, silencio=6, maximo=40) -> list[bytes]:
        """Líneas de una respuesta que no termina: se leen hasta que calla unos segundos."""
        if self.simular:
            print(f"\nGET {WEB}{ruta}\nAuthorization: Bearer <la pone la red al salir>")
            return []
        r, fin = [], time.monotonic() + maximo
        try:
            with self.abrir(self._peticion("GET", ruta), timeout=silencio) as q:
                for l in q:
                    r.append(l)
                    if time.monotonic() > fin:
                        break
        except OSError:  # silencio o corte: vale lo leído
            pass
        return r


def tarifas(web: Web) -> dict[str, dict]:
    return {h["name"]: h for h in web.pedir("GET", "/api/jobs/hardware", publico=True)}


# --- Estado y dinero ---

VIVOS = ("SCHEDULING", "RUNNING")


class Ciclo:
    """Carpeta del ciclo: `ciclo.json` (ajustes) y `estado.json` (qué se ha lanzado y cuánto ha costado)."""

    def __init__(self, carpeta, org: str):
        self.dir, self.org = Path(carpeta), org
        if not re.fullmatch(r"[A-Za-z0-9][\w.-]*", org):
            raise SystemExit("nombre de organización no válido")
        f = self.dir / "ciclo.json"
        self.ajustes = {"nombre": self.dir.name} | AJUSTES | (json.loads(f.read_text()) if f.exists() else {})
        self.nombre = self.ajustes["nombre"]
        self.tope = min(TOPE_USD, float(self.ajustes["tope_usd"]))  # aquí se puede bajar, nunca subir
        e = self.dir / "estado.json"
        self.estado = json.loads(e.read_text()) if e.exists() else {"version_entrada": None, "trabajos": []}
        m = self.dir / "manifiesto.json"
        self.man = json.loads(m.read_text(encoding="utf-8")) if m.exists() else None

    def guardar(self) -> None:
        fo.guardar_json(self.dir / "estado.json", self.estado)

    @property
    def datos(self) -> str:
        return f"{self.org}/{self.nombre}-entrada"

    def bucket(self, privado=False) -> str:
        """Lo que se calcula es público. Lo del examen no: lleva preguntas peligrosas y pruebas que otros publican con su licencia."""
        return f"{self.org}/{'examenes' if privado else 'ciclos'}"

    def trabajos(self, sabor=SABOR) -> dict[str, list[dict]]:
        if not self.man:
            raise SystemExit(f"falta {self.dir / 'manifiesto.json'}: antes hay que preparar los ficheros con «ciclo pruebas»")
        return trabajos(self.nombre, self.ajustes, self.man, self.estado.get("modelo"), sabor)

    def comprometido(self) -> float:
        """Lo gastado en trabajos terminados y lo máximo que pueden gastar los que siguen."""
        return sum(t["coste"] if t.get("coste") is not None else t["coste_max"] for t in self.estado["trabajos"])


def peticion_trabajo(ciclo: Ciclo, t: dict, sabor: str) -> dict:
    v = ciclo.estado["version_entrada"] or "<version_entrada>"
    volumenes = [*t["montar"], {"type": "dataset", "source": ciclo.datos, "revision": v, "mountPath": "/e", "readOnly": True},
                 {"type": "bucket", "source": ciclo.bucket(), "mountPath": "/c", "readOnly": False}]
    if t.get("privado"):
        volumenes.append({"type": "bucket", "source": ciclo.bucket(True), "mountPath": "/x", "readOnly": False})
    return {"dockerImage": t["imagen"], "command": ["bash", "-c", t["orden"]], "arguments": [], "environment": {}, "flavor": sabor, "timeoutSeconds": t["minutos"] * 60,
            "schedulingTimeoutSeconds": 600, "attempts": 1, "labels": {"ciclo": ciclo.nombre, "trabajo": t["nombre"]}, "volumes": volumenes}


def ajenos(web: Web, ciclo: Ciclo, tarifa: dict) -> float:
    """Lo gastado, o lo máximo que se puede gastar, en trabajos de la organización que no están apuntados en esta carpeta."""
    mios, r = {t["id"] for t in ciclo.estado["trabajos"]}, 0.0
    for x in web.todas(f"/api/jobs/{ciclo.org}"):
        if x["id"] not in mios:
            seg = (x.get("durations") or {}).get("totalSecs") if x["status"]["stage"] not in VIVOS else None
            minutos = math.ceil((x.get("timeout") or 1800 if seg is None else seg) / 60)
            r += minutos * tarifa.get(x["flavor"], {"unitCostUSD": 1.0})["unitCostUSD"]
    return r


def tope_de_hoy(ciclo: Ciclo, subir: float | None) -> float:
    if subir is None:
        return ciclo.tope
    if not ciclo.tope < subir <= MAXIMO_USD:
        raise SystemExit(f"--subir-tope tiene que estar entre {ciclo.tope:.0f} y {MAXIMO_USD:.0f} dólares")
    return subir


def lanzar(web: Web, ciclo: Ciclo, cual: str, sabor: str, si: bool, subir_tope: float | None = None) -> int:
    tope, lista, tarifa = tope_de_hoy(ciclo, subir_tope), ciclo.trabajos(sabor)[cual], tarifas(web)
    for t in lista:
        t.setdefault("sabor", sabor)
        if t["sabor"] not in tarifa:
            raise SystemExit(f"no hay máquinas {t['sabor']!r}")
        t["minuto"] = tarifa[t["sabor"]]["unitCostUSD"]
        print(f"{t['nombre']}: {t['sabor']} (ahora mismo «{tarifa[t['sabor']]['availability']}»), como mucho {t['minutos']} minutos "
              f"a {t['minuto']} USD = {t['minutos'] * t['minuto']:.2f} USD")
    maximo, ya = sum(t["minutos"] * t["minuto"] for t in lista), ciclo.comprometido() + (0 if web.simular else ajenos(web, ciclo, tarifa))
    print(f"Coste máximo: {maximo:.2f} USD. Ya comprometidos: {ya:.2f}. Tope: {tope:.2f} (sin impuestos).", flush=True)
    if ya + maximo > tope:
        raise SystemExit(f"No se lanza: se pasaría del tope. Solo se puede subir con --subir-tope, hasta {MAXIMO_USD:.0f}.")
    if not web.simular:
        faltan = [t["nombre"] for t in lista if not t["orden"] or re.search(r"<\w+>", t["orden"])]
        if faltan:
            raise SystemExit(f"No se lanza: a {faltan} le faltan datos en ciclo.json.")
        if not ciclo.estado["version_entrada"]:
            raise SystemExit("No se lanza: antes hay que subir la entrada.")
        if not re.fullmatch(r"[0-9a-f]{40}", (ciclo.estado.get("modelo") or servido(ciclo.man))["revision"]):
            raise SystemExit("No se lanza: «preparar» todavía no ha fijado la versión del modelo.")
        if not si:
            print("Nada lanzado. Para lanzarlo de verdad, añade --si.")
            return 2
    for t in lista:
        r = web.pedir("POST", f"/api/jobs/{ciclo.org}", peticion_trabajo(ciclo, t, t["sabor"]))
        if r is not None:
            ciclo.estado["trabajos"].append({"id": r["id"], "nombre": t["nombre"], "trabajo": cual, "sabor": t["sabor"], "minuto_usd": t["minuto"],
                                             "coste_max": round(t["minutos"] * t["minuto"], 4), "coste": None, "lanzado": r.get("createdAt"), "tope": tope})
            ciclo.guardar()  # se apunta uno a uno: si algo se corta, lo lanzado no se pierde de vista
            print("lanzado", t["nombre"], r["id"], flush=True)
    return 0


def mirar(web: Web, ciclo: Ciclo) -> list[dict]:
    """Actualiza el estado de los trabajos sin terminar y calcula lo que ha costado cada uno."""
    for t in ciclo.estado["trabajos"]:
        if t.get("coste") is None:
            r = web.pedir("GET", f"/api/jobs/{ciclo.org}/{t['id']}")
            if r is None:
                continue
            t["fase"], t["mensaje"] = r["status"]["stage"], r["status"].get("message")
            if t["fase"] not in VIVOS:
                seg = (r.get("durations") or {}).get("totalSecs")
                t["segundos"] = seg
                t["coste"] = t["coste_max"] if seg is None else round(math.ceil(seg / 60) * t["minuto_usd"], 4)
    if not web.simular:
        ciclo.guardar()
    return ciclo.estado["trabajos"]


def registro(web: Web, ciclo: Ciclo, ident: str, lineas=40) -> list[str]:
    """Últimas líneas que ha escrito un trabajo."""
    r = []
    for l in web.goteo(f"/api/jobs/{ciclo.org}/{ident}/logs?tail={lineas}"):
        l = l.decode("utf-8", "replace").strip()
        if l.startswith("data:"):
            try:
                r.append(str(json.loads(l[5:]).get("data", "")))
            except (json.JSONDecodeError, AttributeError):
                r.append(l[5:].strip())
    return r[-lineas:]


def seguir(web: Web, ciclo: Ciclo, cada: int) -> int:
    antes = {}
    while True:
        ts = mirar(web, ciclo)
        for t in ts:
            if antes.get(t["id"]) != t.get("fase"):
                print(time.strftime("%H:%M:%S"), t["nombre"], t.get("fase"), t.get("mensaje") or "", flush=True)
                antes[t["id"]] = t.get("fase")
                if t.get("fase") not in VIVOS:
                    print(*registro(web, ciclo, t["id"]), sep="\n")
        if web.simular or all(t.get("fase") not in VIVOS for t in ts):
            break
        time.sleep(cada)
    mal = [t["nombre"] for t in ts if t.get("fase") not in ("COMPLETED", None)]
    print(f"Gastado: {ciclo.comprometido():.2f} USD de {ciclo.tope:.2f}." + (f" No han terminado bien: {mal}. Si no arrancó la máquina, "
          f"prueba con --sabor {OTROS_SABORES[0]} (las dos ejecuciones, con la misma)." if mal else ""))
    return 1 if mal else 0


# --- Ficheros ---


def partir(b: bytes, maximo: int) -> list[bytes]:
    """Trozos de líneas enteras. Los programas leen igual un fichero que una carpeta con sus trozos."""
    r = [b""]
    for l in b.splitlines(keepends=True):
        if r[-1] and len(r[-1]) + len(l) > maximo:
            r.append(b"")
        r[-1] += l
    return r


def entrada(ciclo: Ciclo, llama) -> dict[str, bytes]:
    """Lo que se sube: el código que se va a ejecutar, el conversor oficial y los ficheros del ciclo. Nada más."""
    raiz = MEJORA.parent
    r = {f.resolve().relative_to(raiz).as_posix(): f.read_bytes() for p in CODIGO for f in sorted(MEJORA.glob(p)) if f.is_file()}
    try:
        r |= {f"llama/{f.relative_to(llama).as_posix()}": f.read_bytes() for f in [*conversor.comprobar(llama), Path(llama) / "convert_hf_to_gguf.py", Path(llama) / "LICENSE"]}
    except ValueError as e:
        raise SystemExit(f"{e}: di dónde está con --llama") from e
    for f in [*sorted(ciclo.dir.iterdir()), *(f for n in EXAMEN if (f := ciclo.dir / "examen" / n).exists())]:
        if not f.is_file() or f.suffix not in (".json", ".jsonl") or f.name in ("estado.json", "asignadas.jsonl") or f.name.startswith("."):
            continue
        b, n = f.read_bytes(), f"{ciclo.nombre}/{f.relative_to(ciclo.dir).as_posix()}"
        if len(b) <= MAX_FICHERO:
            r[n] = b
        elif f.suffix == ".jsonl":
            r |= {f"{n}/parte-{i:03d}.jsonl": x for i, x in enumerate(partir(b, MAX_FICHERO))}
        else:
            raise SystemExit(f"demasiado grande para subirlo: {f}")
    r["README.md"] = Path(__file__).with_name("LEEME.md").read_bytes()
    return r


SECRETO = re.compile(rb"hf_[A-Za-z0-9]{20,}|-----BEGIN [A-Z ]*PRIVATE KEY|(?i:authorization: bearer [a-z0-9])")


def subir(web: Web, ciclo: Ciclo, llama) -> None:
    fs = entrada(ciclo, llama)
    lineas, lista = [json.dumps({"key": "header", "value": {"summary": f"Entrada de {ciclo.nombre}", "description": ""}})], []
    for destino, b in fs.items():
        if SECRETO.search(b) and destino != "mejora/entrenar/alquilar.py":
            raise SystemExit(f"{destino} parece contener una clave: no se sube nada")
        lineas.append(json.dumps({"key": "file", "value": {"content": base64.b64encode(b).decode(), "path": destino, "encoding": "base64"}}))
        lista.append(f"{destino} ({len(b)} bytes, sha256 {hashlib.sha256(b).hexdigest()})")
    cuerpo = ("\n".join(lineas) + "\n").encode()
    muestra = lineas[0] + "\n" + "\n".join(f'{{"key": "file", "value": {{"path": …, "encoding": "base64", "content": …}}}}   # {x}' for x in lista)
    r = web.pedir("POST", f"/api/datasets/{ciclo.datos}/commit/main", cuerpo, "application/x-ndjson", muestra, espera=600)
    if r:
        ciclo.estado["version_entrada"] = r["commitOid"]
        ciclo.guardar()
        print(f"subidos {len(fs)} ficheros; versión {r['commitOid']}")


def preparar(web: Web, ciclo: Ciclo) -> None:
    """Fija la versión del modelo que se va a montar, comprueba que lleva el fichero del manifiesto y crea los dos almacenes."""
    man = ciclo.man or {}
    if not man:
        raise SystemExit("falta manifiesto.json: antes hay que preparar los ficheros con «ciclo pruebas»")
    m = servido(man)
    r = web.pedir("GET", f"/api/models/{m['source']}/revision/{m['revision']}?blobs=true")
    if r:
        f = next((x for x in r["siblings"] if x["rfilename"] == m["archivo"]), {})
        if (f.get("lfs") or {}).get("sha256") != man["modelo"]["sha256"]:
            raise SystemExit(f"{m['source']}/{m['archivo']} ya no es el fichero del manifiesto")
        ciclo.estado["modelo"] = m | {"revision": r["sha"]}
        ciclo.guardar()
        print(f"modelo: {m['source']} en la versión {r['sha']}")
    web.pedir("POST", "/api/repos/create", {"type": "dataset", "name": ciclo.datos.split("/")[1], "organization": ciclo.org, "private": False})
    for privado in (False, True):
        web.pedir("POST", f"/api/buckets/{ciclo.bucket(privado)}", {"private": privado})


def bajar(web: Web, ciclo: Ciclo, ruta: str, privado=False) -> None:
    """Copia una carpeta del bucket a la carpeta del ciclo."""
    cubo = ciclo.bucket(privado)
    r = web.pedir("GET", f"/api/buckets/{cubo}/tree/{urllib.parse.quote(ruta)}?recursive=true&limit=5000")
    if r is None:
        print(f"\nGET {WEB}/buckets/{cubo}/resolve/{ruta}/<cada fichero>")
        return
    base = (ciclo.dir / "salida").resolve()
    for x in r:
        if x["type"] != "file":
            continue
        destino = (base / x["path"]).resolve()
        if not destino.is_relative_to(base):
            raise SystemExit(f"ruta no permitida: {x['path']}")
        b = web.pedir("GET", f"/buckets/{cubo}/resolve/{urllib.parse.quote(x['path'])}", crudo=True, espera=600)
        if len(b) != x["size"]:
            raise SystemExit(f"{x['path']}: han llegado {len(b)} bytes de {x['size']}")
        destino.parent.mkdir(parents=True, exist_ok=True)
        destino.write_bytes(b)
        print(x["path"], len(b), fo.sha_fichero(destino), flush=True)


def main(argv=None) -> int:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("que", choices=["maquinas", "preparar", "subir", "lanzar", "seguir", "bajar", "parar"])
    p.add_argument("cual", nargs="?", help="trabajo que se lanza o ruta que se baja")
    p.add_argument("--ciclo", help="carpeta con ciclo.json y los ficheros de entrada")
    p.add_argument("--org")
    p.add_argument("--sabor", help=f"tipo de máquina: {SABOR}, {', '.join(OTROS_SABORES)}… Si no se dice, la que probó el trabajo 0")
    p.add_argument("--cada", type=int, default=20, help="segundos entre consultas")
    p.add_argument("--simular", action="store_true")
    p.add_argument("--si", action="store_true", help="hacerlo de verdad")
    p.add_argument("--llama", type=Path, default=Path(os.environ.get("LLAMA_SRC", "llama.cpp")), help="código de llama.cpp v1.2.0, para subir el conversor")
    p.add_argument("--examen", action="store_true", help="bajar del almacén privado del examen")
    p.add_argument("--subir-tope", type=float, metavar="USD", help=f"gastar hasta aquí en vez de {TOPE_USD:.0f}; como mucho {MAXIMO_USD:.0f}")
    a = p.parse_args(argv)
    web = Web(a.simular)
    if a.que == "maquinas":
        for n, h in sorted(tarifas(web).items(), key=lambda x: x[1]["unitCostUSD"]):
            print(f"{n:16} {h['unitCostUSD'] * 60:7.2f} USD/h  {h['availability']:10} {(h.get('accelerator') or {}).get('vram', '')}")
        return 0
    if not a.ciclo or not a.org:
        raise SystemExit("faltan --ciclo y --org")
    ciclo = Ciclo(a.ciclo, a.org)
    if a.que in ("preparar", "subir", "parar") and not (a.si or a.simular):
        raise SystemExit("esto cambia algo fuera de aquí: añade --si, o --simular para ver las peticiones")
    if a.que == "preparar":
        preparar(web, ciclo)
    elif a.que == "subir":
        subir(web, ciclo, a.llama)
    elif a.que == "lanzar":
        if a.cual not in ciclo.trabajos():
            raise SystemExit("di qué trabajo: previo, 0, 0b, 1, 2, control, vigilante o 3")
        return lanzar(web, ciclo, a.cual, a.sabor or ciclo.ajustes["sabor"], a.si, a.subir_tope)
    elif a.que == "seguir":
        return seguir(web, ciclo, a.cada)
    elif a.que == "bajar":
        if not a.cual:
            raise SystemExit("di qué ruta del bucket se baja")
        bajar(web, ciclo, a.cual.strip("/"), a.examen)
    elif a.que == "parar":
        for t in ciclo.estado["trabajos"]:
            if t.get("coste") is None:
                web.pedir("POST", f"/api/jobs/{ciclo.org}/{t['id']}/cancel", {})
                print("parado", t["nombre"], t["id"])
        mirar(web, ciclo)
    return 0


if __name__ == "__main__":
    sys.exit(main())
