"""Mandos a distancia: dar código nuevo y otra orden a una máquina ya encendida, en vez de alquilar otra. A ella no se puede entrar desde fuera, así que es ella la que mira cada
quince segundos un fichero firmado de la rama `mandos` de un repositorio público. Solo biblioteca estándar. La parte de la máquina la lleva `capataz.py`.

    mandos/NOMBRE.json = {"mandos": [{nombre, numero, modo, orden, paquete, sha, firma}, …]}      los últimos, del más viejo al más nuevo

- numero: la hora, en segundos, a la que se firmó. Solo se hace si es posterior al último hecho y al arranque de la máquina: no se puede repetir uno viejo, ni lo recibe otra
  que mañana se llame igual.
- firma: HMAC-SHA256 de todo lo demás, con una clave que sale de la invitación de la carrera. La tienen la máquina y quien manda; nunca está en el repositorio. Sin firma buena no
  se hace nada: ni bajar el paquete.
- paquete: un .tgz de ese mismo commit, o una dirección. Su sha256 va dentro de lo firmado. Se abre en una carpeta nueva.
- modo: «ya», a la vez que lo que esté en marcha; «luego», cuando acabe la lista; «cortar», se para todo, se tira lo que quede de la lista y se hace esto.

Cómo sabe que hay algo nuevo (medido el 30-12-2026): raw.githubusercontent.com guarda copia cinco minutos y no hace caso de «?t=»; la API la guarda uno y sin clave deja 60
preguntas por hora. La lista de ramas que usa git (info/refs) dice «no-store» y no tiene ese límite: de ahí sale el commit, y una dirección con su commit nunca enseña algo viejo.
"""

from __future__ import annotations

import hashlib
import hmac
import io
import json
import os
import re
import tarfile
import time
import urllib.error
import urllib.request
from pathlib import Path

from . import firmas

GIT, RAW = os.environ.get("MANDOS_GIT", "https://github.com"), os.environ.get("MANDOS_RAW", "https://raw.githubusercontent.com")
RAMA, MODOS = "mandos", ("ya", "luego", "cortar")


def firmar(m: dict, invitacion: str) -> str:
    """La clave es solo para mandos y para esa máquina: ningún equipo se puede llamar «mandos/…»."""
    b = json.dumps({k: v for k, v in m.items() if k != "firma"}, sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode()
    return hmac.new(firmas.clave_de(invitacion, f"mandos/{m['nombre']}"), b, hashlib.sha256).hexdigest()


def nuevo(nombre: str, orden: str, invitacion: str, modo="ya", paquete="", sha="", numero=0) -> dict:
    m = {"nombre": nombre, "numero": numero or int(time.time()), "modo": modo, "orden": orden, "paquete": paquete, "sha": sha}
    return m | {"firma": firmar(m, invitacion)}


def vale(m, nombre: str, invitacion: str) -> bool:
    """La firma, lo primero; y que sea para esta máquina y esté bien hecho."""
    try:
        return (hmac.compare_digest(firmar(m, invitacion), str(m["firma"])) and m["nombre"] == nombre and type(m["numero"]) is int and m["modo"] in MODOS and bool(m["orden"])
                and (not m["paquete"] or re.fullmatch("[0-9a-f]{64}", m["sha"]) is not None))
    except (KeyError, TypeError, ValueError, AttributeError):
        return False


def pedir(url: str, espera=30) -> bytes:
    with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "enjambre/1", "Cache-Control": "no-cache"}), timeout=espera) as r:
        return r.read()


def commit_de(repo: str, rama=RAMA) -> str:
    """El último commit de la rama, o nada si todavía no existe."""
    x = re.search(rb"([0-9a-f]{40}) refs/heads/" + re.escape(rama.encode()) + rb"[\n\0]", pedir(f"{GIT}/{repo}.git/info/refs?service=git-upload-pack"))
    return x[1].decode() if x else ""


class Buzon:
    """Lo que recuerda la máquina: el último mando que aceptó, también si se apaga y vuelve."""

    def __init__(self, repo: str, nombre: str, invitacion: str, carpeta, desde: int, decir=print):
        self.repo, self.nombre, self.invitacion, self.dir, self.decir = repo, nombre, invitacion, Path(carpeta), decir
        self.dir.mkdir(parents=True, exist_ok=True)
        self.apunte, self.visto, self.sin = self.dir / "ultimo", "", 0
        if not self.apunte.exists():  # si la máquina se apaga y vuelve, los que le mandaron mientras tanto sí son para ella
            self.apunte.write_text(str(desde))
        self.ultimo = self.desde = int(self.apunte.read_text())

    def mirar(self) -> list[dict]:
        """Los mandos nuevos y buenos, por orden. Quedan apuntados antes de hacerlos: si algo se corta a mitad no se repiten solos."""
        c = commit_de(self.repo)
        if not c or c == self.visto:
            return []
        try:
            ms = json.loads(pedir(f"{RAW}/{self.repo}/{c}/mandos/{self.nombre}.json"))["mandos"]
        except urllib.error.HTTPError as e:
            self.sin += 1
            if e.code == 404 and self.sin >= 4:  # no hay ninguno para esta máquina. Recién subido puede tardar un poco en verse
                self.visto, self.sin = c, 0
            if e.code != 404:
                raise
            return []
        except (ValueError, KeyError, TypeError):
            ms = []
        self.visto, self.sin, r = c, 0, []
        for m in ms if isinstance(ms, list) else []:
            if not vale(m, self.nombre, self.invitacion):
                self.decir(f"mando sin firma buena, o que no es para {self.nombre}: no se hace")
            elif m["numero"] > self.ultimo:
                self.ultimo = m["numero"]
                r.append(m | {"commit": c})
            elif self.ultimo == self.desde and m["numero"] > self.desde - 3600:  # si el reloj de esta máquina va adelantado, que se vea
                self.decir(f"el mando {m['numero']} se firmó antes de nacer esta máquina ({self.desde}): no se hace")
        if r:
            self.apunte.write_text(str(self.ultimo))
        return r

    def abrir(self, m: dict) -> Path | None:
        """Baja su paquete, comprueba el sha256 y lo abre en una carpeta nueva. Devuelve desde dónde se trabaja: su `mejora`, si la trae."""
        if not m["paquete"]:
            return None
        u = m["paquete"] if m["paquete"].startswith(("https://", "file://")) else f"{RAW}/{self.repo}/{m['commit']}/{m['paquete']}"
        for i in range(5):
            try:
                b = pedir(u, 120)
                break
            except OSError as e:
                if i == 4:
                    raise OSError(f"no se puede bajar el paquete: {e}") from e
                time.sleep(3 * i + 3)
        if (h := hashlib.sha256(b).hexdigest()) != m["sha"]:
            raise OSError(f"el paquete no es el firmado: su sha256 es {h}")
        d = self.dir / str(m["numero"])
        with tarfile.open(fileobj=io.BytesIO(b)) as t:
            t.extractall(d, filter="data")
        return d / "mejora" if (d / "mejora").is_dir() else d
