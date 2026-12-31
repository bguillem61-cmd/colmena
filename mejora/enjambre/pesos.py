"""Baja los pesos de un modelo de huggingface.co, deprisa y comprobados. Solo biblioteca estándar.

    python3 -m enjambre.pesos bajar enjambre/pesos-qwen36-fp8.json --a CARPETA [--conexiones 32] [--minimo 150]
    python3 -m enjambre.pesos lista Qwen/Qwen3.6-35B-A3B-FP8 --revision COMMIT --salida enjambre/pesos-qwen36-fp8.json [--solo 'UD-Q4_K_XL/*'] [--sin '*.md']

La lista, {repo, revision, ficheros: [{nombre, bytes, sha256}]}, se hace una sola vez y fuera de las máquinas: fija el commit y el sha256 de cada fichero, y así ellas no
preguntan nada a la API, que tiene un límite por dirección. De cada fichero se pide una vez la dirección directa y de ahí se bajan trozos por muchas conexiones a la vez.
Lo que se corta se repite desde donde iba, también si se vuelve a lanzar la orden. Nada lleva su nombre definitivo hasta que su sha256 cuadra.

Sale con 0 si está todo; con 3 si la red va a menos de --minimo Mb/s sostenidos, para cambiar de máquina pronto; con 1 si algo no se puede bajar o no es lo que tenía que ser.
"""

from __future__ import annotations

import argparse
import fnmatch
import hashlib
import http.client
import json
import os
import queue
import random
import shutil
import sys
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from collections import deque
from pathlib import Path

SITIO = os.environ.get("HF_ENDPOINT", "https://huggingface.co").rstrip("/")
LENTA, TROZO, INTENTOS = 3, 64 << 20, 8
CAB = {"User-Agent": "enjambre/1"}


def abrir(url: str, cab=None, espera=30, insiste=0):
    """`insiste`: cuántas veces se espera lo que pida el sitio cuando dice que son demasiadas peticiones."""
    while True:
        try:
            return urllib.request.urlopen(urllib.request.Request(url, headers=CAB | (cab or {})), timeout=espera)
        except urllib.error.HTTPError as e:
            if e.code != 429 or not insiste:
                raise
            insiste -= 1
            time.sleep(min(60, float(e.headers.get("Retry-After") or 20)))


def sha_de(f: Path) -> str:
    with open(f, "rb") as x:
        return hashlib.file_digest(x, "sha256").hexdigest()


class Fichero:
    """Uno de la lista. A medias son dos: NOMBRE.parte, con su tamaño definitivo, y NOMBRE.trozos, con los que ya están."""

    def __init__(self, x: dict, url: str, carpeta: Path, trozo: int):
        self.nombre, self.bytes, self.sha, self.url, self.trozo = x["nombre"], x["bytes"], x["sha256"], url, trozo
        self.final = (carpeta / self.nombre).resolve()
        if not self.final.is_relative_to(carpeta.resolve()):
            raise SystemExit(f"nombre no permitido: {self.nombre}")
        self.parte, self.apunte = (self.final.with_name(self.final.name + s) for s in (".parte", ".trozos"))
        self.n, self.hechos, self.repetido, self.ojo, self.directa, self.pedida, self.fd = max(1, -(-self.bytes // trozo)), set(), 0, threading.Lock(), "", 0.0, -1

    def preparar(self, de_cero=False) -> list[int]:
        """Los trozos que faltan. El apunte solo vale si es del mismo fichero y con trozos iguales."""
        self.final.parent.mkdir(parents=True, exist_ok=True)
        cab, self.hechos = f"{self.sha} {self.trozo}", set()
        if not de_cero and self.apunte.exists() and self.parte.exists() and self.parte.stat().st_size == self.bytes:
            l = self.apunte.read_text().splitlines()
            self.hechos = {int(i) for i in l[1:] if i.isdigit() and int(i) < self.n} if l[:1] == [cab] else set()
        if not self.hechos:
            self.apunte.write_text(cab + "\n")
        if self.fd < 0:
            self.fd = os.open(self.parte, os.O_RDWR | os.O_CREAT, 0o644)
        os.truncate(self.fd, self.bytes)
        return [i for i in range(self.n) if i not in self.hechos]

    def direccion(self, mala="") -> str:
        """La directa, ya firmada, sirve una hora: se pide una por fichero y no una por trozo. `mala`: la que ha dejado de valer."""
        if self.n == 1:
            return self.url
        with self.ojo:
            if not self.directa or self.directa == mala or time.monotonic() - self.pedida > 2400:
                with abrir(self.url, {"Range": "bytes=0-0"}) as r:
                    self.directa, self.pedida = r.url, time.monotonic()
            return self.directa

    def apuntar(self, i: int) -> bool:
        """¿Era el último que faltaba?"""
        with self.ojo:
            self.hechos.add(i)
            with open(self.apunte, "a") as f:
                f.write(f"{i}\n")
            return len(self.hechos) == self.n


class Bajada:
    def __init__(self, lista: dict, carpeta, conexiones=32, minimo=150.0, ventana=60.0, trozo=TROZO, cada=10.0):
        self.carpeta, self.conexiones, self.minimo, self.ventana, self.cada = Path(carpeta), conexiones, minimo, ventana, cada
        raiz = f"{SITIO}/{lista['repo']}/resolve/{lista['revision']}/"
        self.fs = [Fichero(x, raiz + urllib.parse.quote(x["nombre"]), self.carpeta, trozo) for x in lista["ficheros"]]
        self.total = sum(f.bytes for f in self.fs)
        self.cola, self.ojo, self.bajado, self.ya, self.listos, self.error, self.por_mirar, self.basta = queue.Queue(), threading.Lock(), 0, 0, 0, "", queue.Queue(), False

    def trozo(self, f: Fichero, i: int) -> None:
        pos, fin, fallos = i * f.trozo, min(f.bytes, (i + 1) * f.trozo), 0
        while pos < fin:
            desde, u = pos, ""
            try:
                u = f.direccion()
                with abrir(u, {"Range": f"bytes={pos}-{fin - 1}"} if f.n > 1 or pos else {}) as r:
                    if (f.n > 1 or pos) and r.status != 206:
                        raise OSError(f"contesta {r.status}: no sabe mandar trozos")
                    t = time.monotonic()
                    while pos < fin and not self.basta and (b := r.read(min(1 << 20, fin - pos))):
                        os.pwrite(f.fd, b, pos)
                        pos += len(b)
                        with self.ojo:
                            self.bajado += len(b)
                        # Una conexión atascada puede tener esperando a todo lo demás: se deja y se abre otra. Contra la media de las demás, y como mucho tres veces.
                        if fallos < 3 and time.monotonic() - t > 15 and (pos - desde) / (time.monotonic() - t) < self.media() / self.conexiones / 8:
                            raise OSError("conexión atascada")
                if pos < fin:
                    raise OSError("cortado")
            except (OSError, http.client.HTTPException, ValueError) as e:  # ValueError: una lectura sobre algo que se acaba de cerrar
                fallos, codigo = (1 if pos - desde > 4 << 20 and "atascada" not in str(e) else fallos + 1), getattr(e, "code", 0)
                if fallos > INTENTOS or self.basta:
                    raise OSError(f"{f.nombre}, trozo {i}: {e}") from e
                if codigo in (401, 403, 404, 410) and f.n > 1 and u:  # la dirección firmada ha caducado
                    try:
                        f.direccion(u)
                    except OSError:
                        pass
                espera = float(e.headers.get("Retry-After") or 5) if codigo == 429 else min(20, 0.3 * 2**fallos)
                time.sleep(min(60, espera) * random.uniform(0.7, 1.3))

    def media(self) -> float:
        return self.bajado / max(1.0, time.monotonic() - self.t0)

    def _bajar(self) -> None:
        while not self.basta:
            f, i = self.cola.get()
            try:
                self.trozo(f, i)
                if f.apuntar(i):
                    self.por_mirar.put(f)
            except OSError as e:
                self.error = self.error or str(e)

    def _mirar(self) -> None:
        """El sha256 de los que están enteros. Si no cuadra, se baja otra vez, y a la segunda se deja."""
        while True:
            f = self.por_mirar.get()
            try:
                nuevo = not f.final.exists()
                if sha_de(f.parte if nuevo else f.final) == f.sha:
                    if nuevo:
                        os.close(f.fd)
                        f.parte.replace(f.final)
                        f.apunte.unlink(missing_ok=True)
                    with self.ojo:
                        self.listos += 1
                    continue
                print(f"PESOS: {f.nombre} no es el que tenía que ser: otra vez", flush=True)
                f.final.unlink(missing_ok=True)
                f.repetido += 1
                if f.repetido > 2:
                    raise OSError(f"{f.nombre}: su sha256 no es el de la lista")
                for i in f.preparar(de_cero=True):
                    self.cola.put((f, i))
            except OSError as e:
                self.error = self.error or str(e)

    def __call__(self) -> int:
        """El código con el que tiene que salir el programa."""
        try:
            return self._todo()
        finally:
            self.basta = True

    def _todo(self) -> int:
        self.t0, faltan = time.monotonic(), []
        for f in self.fs:
            if f.final.exists() and f.final.stat().st_size == f.bytes:
                self.ya += f.bytes
                self.por_mirar.put(f)
                continue
            f.final.unlink(missing_ok=True)
            tr = f.preparar()
            self.ya += sum(min(f.bytes, (i + 1) * f.trozo) - i * f.trozo for i in f.hechos)
            faltan += [(f, i) for i in tr]
            if not tr:
                self.por_mirar.put(f)
        por_bajar = self.total - self.ya
        if por_bajar > (libre := shutil.disk_usage(self.carpeta).free):
            print(f"PESOS: FALLA: hacen falta {por_bajar / 1e9:.1f} GB de disco y quedan {libre / 1e9:.1f}", flush=True)
            return 1
        print(f"PESOS: {len(self.fs)} ficheros, {self.total / 1e9:.2f} GB, por bajar {por_bajar / 1e9:.2f}; {self.conexiones} conexiones", flush=True)
        for x in faltan:
            self.cola.put(x)
        for que, n in ((self._bajar, self.conexiones), (self._mirar, min(4, os.cpu_count() or 1))):
            for _ in range(n):
                threading.Thread(target=que, daemon=True).start()
        vistas, dicho = deque([(self.t0, 0)]), self.t0
        while self.listos < len(self.fs):
            time.sleep(min(0.2, self.cada))
            ahora, b = time.monotonic(), self.bajado
            vistas.append((ahora, b))
            while len(vistas) > 2 and vistas[1][0] <= ahora - self.ventana:
                vistas.popleft()
            mbps = (b - vistas[0][1]) * 8e-6 / max(1e-3, ahora - vistas[0][0])
            quedan = max(0, por_bajar - b) * 8e-6 / max(mbps, 1e-3)
            if self.error:
                print("PESOS: FALLA:", self.error, flush=True)
                return 1
            # El primer cuarto de minuto no cuenta: las conexiones están cogiendo velocidad. Y si ya falta poco, se acaba.
            if ahora - self.t0 > self.ventana + min(15, self.ventana / 4) and mbps < self.minimo and quedan > 2 * self.ventana:
                print(f"PESOS: RED LENTA: {mbps:.0f} Mb/s en el último rato y hacen falta {self.minimo:.0f}. Así faltan {quedan / 60:.0f} min: mejor otra máquina", flush=True)
                return LENTA
            if ahora - dicho >= self.cada:
                dicho = ahora
                print(f"PESOS: {(self.ya + b) / 1e9:.2f} de {self.total / 1e9:.2f} GB a {mbps:.0f} Mb/s, " + (f"faltan {quedan:.0f} s" if b < por_bajar else "comprobando"), flush=True)
        s = time.monotonic() - self.t0
        print(f"PESOS: LISTO {self.total / 1e9:.2f} GB en {s:.0f} s ({por_bajar * 8e-6 / max(s, 1e-3):.0f} Mb/s de media), {len(self.fs)} ficheros comprobados en {self.carpeta}", flush=True)
        return 0


def lista(repo: str, revision="main", solo=(), sin=()) -> dict:
    """Lee la API pública. De los ficheros grandes da el sha256; los pequeños se bajan para sacarlo, y se comprueba que son los del commit con el resumen de git."""
    api = f"{SITIO}/api/models/{repo}"
    with abrir(f"{api}/revision/{revision}", insiste=9) as r:
        commit = json.load(r)["sha"]
    arbol, sigue = [], f"{api}/tree/{commit}?recursive=1"
    while sigue:
        with abrir(sigue, insiste=9) as r:
            arbol += json.load(r)
            sigue = next((x.split(">")[0].strip(" <") for x in (r.headers.get("Link") or "").split(",") if 'rel="next"' in x), "")
    fs = []
    for x in arbol:
        n = x["path"]
        if x["type"] != "file" or solo and not any(fnmatch.fnmatch(n, p) for p in solo) or any(fnmatch.fnmatch(n, p) for p in sin):
            continue
        if not (sha := (x.get("lfs") or {}).get("oid")):
            with abrir(f"{SITIO}/{repo}/resolve/{commit}/{urllib.parse.quote(n)}", insiste=9) as r:
                b = r.read()
            if hashlib.sha1(b"blob %d\0" % len(b) + b).hexdigest() != x["oid"]:  # noqa: S324 - es el resumen que usa git
                raise SystemExit(f"{n}: no es el del commit {commit}")
            sha = hashlib.sha256(b).hexdigest()
        fs.append({"nombre": n, "bytes": x["size"], "sha256": sha})
    if not fs:
        raise SystemExit("no queda ningún fichero")
    return {"repo": repo, "revision": commit, "ficheros": sorted(fs, key=lambda f: (f["bytes"] > TROZO, f["nombre"]))}  # lo pequeño, primero


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    s = p.add_subparsers(dest="que", required=True)
    b, l = s.add_parser("bajar"), s.add_parser("lista")
    b.add_argument("lista", type=Path)
    b.add_argument("--a", type=Path, required=True, metavar="CARPETA")
    b.add_argument("--conexiones", type=int, default=32)
    b.add_argument("--minimo", type=float, default=150.0, help="Mb/s; 0 para no mirarlo")
    b.add_argument("--ventana", type=float, default=60.0, help="segundos seguidos por debajo del mínimo para dejarlo")
    b.add_argument("--trozo", type=int, default=TROZO >> 20, help="MB")
    b.add_argument("--cada", type=float, default=10.0, help="segundos entre avisos")
    l.add_argument("repo")
    l.add_argument("--revision", default="main", help="queda fijado el commit")
    l.add_argument("--solo", action="append", default=[], metavar="PATRÓN")
    l.add_argument("--sin", action="append", default=[], metavar="PATRÓN")
    l.add_argument("--salida", type=Path, required=True)
    a = p.parse_args()
    if a.que == "lista":
        x = lista(a.repo, a.revision, a.solo, a.sin)
        a.salida.write_text(json.dumps(x, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
        return print(f"{a.salida}: {len(x['ficheros'])} ficheros, {sum(f['bytes'] for f in x['ficheros']) / 1e9:.2f} GB, commit {x['revision']}")
    a.a.mkdir(parents=True, exist_ok=True)
    r = Bajada(json.loads(a.lista.read_text(encoding="utf-8")), a.a, a.conexiones, a.minimo, a.ventana, a.trozo << 20, a.cada)()
    sys.stdout.flush()
    os._exit(r)  # sin esperar a las conexiones que queden a medias


if __name__ == "__main__":
    main()
