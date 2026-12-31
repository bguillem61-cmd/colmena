"""Los números que viajan entre la mesa y los equipos, y el paso de aprendizaje. Solo numpy: la mesa no necesita tarjeta ni PyTorch.

El añadido entero se trata como una sola fila de números («plano»), con las matrices en orden alfabético. Al empaquetar, cada
trozo de 1.024 números lleva su propia escala y los números se redondean a 8 o a 4 bits. Lo que la mesa publica arrastra lo que
se perdió al redondear la vez anterior, así que a la larga no se pierde nada.

Deshacer un paquete es una multiplicación por número, y aplicarlo una suma: dos cuentas que salen iguales, bit a bit, en
cualquier procesador. Por eso todos los equipos acaban cada paso con el mismo añadido y la misma huella.
"""

from __future__ import annotations

import hashlib
import json
import struct
from pathlib import Path

import numpy as np

from . import firmas

TROZO = 1024


# --- El plano ---


def tamano(formas: dict) -> int:
    return sum(a * b for a, b in formas.values())


def repartir(plano: np.ndarray, formas: dict) -> dict[str, np.ndarray]:
    """{nombre: matriz} como vistas del plano, sin copiar."""
    r, i = {}, 0
    for n, (a, b) in sorted(formas.items()):
        r[n], i = plano[i:i + a * b].reshape(a, b), i + a * b
    return r


def plano_inicial(formas: dict, azar: bytes) -> np.ndarray:
    """A del sorteo y B a cero: lo mismo que `entrenar.modelo.poner_anadido` (hay una prueba de que coinciden)."""
    p = np.zeros(tamano(formas), np.float32)
    for n, m in repartir(p, formas).items():
        if ".lora_A." in n:
            b = hashlib.shake_128(b"rv1/mejora/inicio" + azar + n.encode()).digest(4 * m.size)
            u = (np.frombuffer(b, "<u4").astype(np.float64) + 0.5) / 2**32
            m[:] = ((2 * u - 1) / np.sqrt(m.shape[1])).astype(np.float32).reshape(m.shape)
    return p


PARTE = "parte.safetensors"  # el añadido del que parte una carrera, si no empieza de cero


def partida(conf: dict, carpeta) -> np.ndarray:
    """El añadido con el que empieza una carrera: el que sale de su sorteo o, si sigue desde lo ya aprendido (`parte_de`), el de ese fichero."""
    formas = {n: tuple(f) for n, f in conf["formas"].items()}
    if not conf.get("parte_de"):
        return plano_inicial(formas, bytes.fromhex(conf["azar"]))
    f = Path(carpeta) / PARTE
    if not f.exists() or hashlib.sha256(f.read_bytes()).hexdigest() != conf["parte_de"]:
        raise SystemExit(f"{f} no es el añadido del que parte la carrera")
    x = leer_copia(f, formas)
    if conf.get("huella", h := huella(x)) != h:  # con ella se demuestra que sigue a otra carrera: que no diga la que no es
        raise SystemExit(f"{f} no tiene la huella que dice la carrera")
    return x


def huella(plano: np.ndarray) -> str:
    return hashlib.sha256(plano.astype("<f4", copy=False).tobytes()).hexdigest()


# --- Empaquetar ---


def empaquetar(x: np.ndarray, bits: int) -> bytes:
    """32: tal cual. 8 o 4: escala de cada trozo (float32) y luego los números redondeados."""
    x = np.asarray(x, np.float32)
    if not np.isfinite(x).all():
        raise ValueError("hay valores que no son números finitos")
    if bits == 32:
        return x.astype("<f4", copy=False).tobytes()
    tope = {8: 127, 4: 7}[bits]
    t = np.pad(x, (0, -len(x) % TROZO)).reshape(-1, TROZO)
    escala = np.abs(t).max(1, keepdims=True) / np.float32(tope)
    q = np.rint(np.divide(t, escala, out=np.zeros_like(t), where=escala > 0)).clip(-tope, tope).astype(np.int8).reshape(-1)[:len(x)]
    if bits == 4:
        q = np.pad(q + 8, (0, len(q) % 2)).astype(np.uint8)
        q = q[::2] | q[1::2] << 4
    return escala.astype("<f4").tobytes() + q.tobytes()


def bytes_paquete(n: int, bits: int) -> int:
    return 4 * n if bits == 32 else 4 * -(-n // TROZO) + (n if bits == 8 else -(-n // 2))


def desempaquetar(b: bytes, n: int, bits: int) -> np.ndarray:
    if len(b) != bytes_paquete(n, bits):
        raise ValueError(f"paquete de {len(b)} bytes; esperaba {bytes_paquete(n, bits)}")
    if bits == 32:
        x = np.frombuffer(b, "<f4").astype(np.float32)
    else:
        trozos = -(-n // TROZO)
        escala, q = np.frombuffer(b, "<f4", trozos).astype(np.float32), np.frombuffer(b, np.uint8 if bits == 4 else np.int8, offset=4 * trozos)
        if bits == 4:
            q = np.stack([q & 15, q >> 4], 1).reshape(-1)[:n].astype(np.int8) - np.int8(8)
        x = q.astype(np.float32) * np.repeat(escala, TROZO)[:n]
    if not np.isfinite(x).all():
        raise ValueError("hay valores que no son números finitos")
    return x


def punto(a: np.ndarray, b: np.ndarray, trozo=1 << 20) -> float:
    """El producto de dos gradientes, en doble precisión. A trozos: enteros, con el modelo grande, ocupan más de medio GB cada vez, y a una mesa le llegan varios a la vez."""
    return sum(float(np.dot(a[i:i + trozo].astype(np.float64), b[i:i + trozo].astype(np.float64))) for i in range(0, len(a), trozo))


# --- El paso ---


def ritmo(paso: int, usados: float, a: dict) -> float:
    """Tasa de un paso: sube en línea recta y baja en coseno hasta el final fijado, contado en pasos o en segundos de reloj.

    Por reloj también se sube: `subida` son pasos de los que se cierran a su hora. Un equipo solo da menos pasos y más largos que cuatro juntos, y así
    la tasa va igual en todos.
    """
    if a["minutos"] and a["segundos"] and not a["pasos"]:
        paso = usados / a["segundos"]
    if paso < a["subida"] - 1e-9:
        return a["lr"] * min(1.0, (paso + 1) / a["subida"])
    if a["pasos"]:
        x = (paso - a["subida"]) / max(1, a["pasos"] - a["subida"])
    elif a["minutos"]:
        antes = a["subida"] * a["segundos"]
        x = (usados - antes) / max(1.0, 60 * a["minutos"] - antes)
    else:
        x = 0.0
    return a["lr"] * 0.5 * (1 + float(np.cos(np.pi * min(1.0, max(0.0, x)))))


class Adam:
    """AdamW sin decaimiento, como el de PyTorch, pero en cada paso puede haber más o menos ejercicios que en el de referencia.

    Con k veces más ejercicios, la tasa se multiplica por raíz(k) y las dos memorias olvidan k veces más deprisa (Malladi y
    otros, 2022). Un paso con k veces más ejercicios vale entonces, salvo ruido, por k pasos de los normales: es lo que hace
    que juntar equipos cunda. Con k = 1 es exactamente el de siempre.
    """

    def __init__(self, n: int, b1=0.9, b2=0.999, eps=1e-8):
        self.m, self.v = np.zeros(n, np.float32), np.zeros(n, np.float32)
        self.b1, self.b2, self.eps, self.p1, self.p2 = b1, b2, eps, 1.0, 1.0

    def paso(self, x: np.ndarray, g: np.ndarray, lr: float, k: float = 1.0) -> np.ndarray:
        """Devuelve el plano nuevo; no toca el viejo, que alguien puede estar leyendo."""
        b1, b2 = 1 - min(1.0, k * (1 - self.b1)), 1 - min(1.0, k * (1 - self.b2))
        self.m = self.m * np.float32(b1) + g * np.float32(1 - b1)
        self.v = self.v * np.float32(b2) + g * g * np.float32(1 - b2)
        self.p1, self.p2 = self.p1 * b1, self.p2 * b2
        baja = np.sqrt(self.v) / np.float32(np.sqrt(1 - self.p2)) + np.float32(self.eps / np.sqrt(k))
        return x - np.float32(lr * np.sqrt(k) / (1 - self.p1)) * self.m / baja


# --- Mensajes ---


def sobre(cabeza: dict, carga: bytes = b"") -> bytes:
    h = json.dumps(cabeza, ensure_ascii=False, separators=(",", ":")).encode()
    return struct.pack("<I", len(h)) + h + carga


def abrir_sobre(b: bytes) -> tuple[dict, bytes]:
    n = struct.unpack_from("<I", b)[0] if len(b) >= 4 else len(b)
    if n > len(b) - 4:
        raise ValueError("mensaje cortado")
    return firmas.leer_json(b[4:4 + n]), b[4 + n:]


# --- Copias del añadido ---


def leer_copia(ruta, formas: dict) -> np.ndarray:
    """El plano de un añadido como lo deja `guardar_copia`. ValueError si no tiene justo esas matrices."""
    b, p = Path(ruta).read_bytes(), np.zeros(tamano(formas), np.float32)
    n = struct.unpack_from("<Q", b)[0] if len(b) >= 8 else len(b)
    if n > len(b) - 8:
        raise ValueError("no es un añadido")
    cab = {k: x for k, x in json.loads(b[8:8 + n]).items() if k != "__metadata__"}
    if {k: (x["dtype"], tuple(x["shape"])) for k, x in cab.items()} != {k: ("F32", tuple(f)) for k, f in formas.items()}:
        raise ValueError("el añadido no es para este modelo, o tiene otras matrices")
    for k, m in repartir(p, formas).items():
        m[:] = np.frombuffer(b, "<f4", m.size, 8 + n + cab[k]["data_offsets"][0]).reshape(m.shape)
    if not np.isfinite(p).all():
        raise ValueError("hay valores que no son números finitos")
    return p


def guardar_copia(plano: np.ndarray, formas: dict, carpeta, origen: str, r: int, alfa: int) -> str:
    """Los mismos ficheros, byte a byte, que `entrenar.modelo.guardar_anadido`: se pueden pasar por `entrenar.convertir`."""
    carpeta = Path(carpeta)
    carpeta.mkdir(parents=True, exist_ok=True)
    cab, i = {"__metadata__": {"format": "pt"}}, 0
    ts = repartir(plano, formas)
    for n, t in ts.items():
        cab[n], i = {"dtype": "F32", "shape": list(t.shape), "data_offsets": [i, i + t.nbytes]}, i + t.nbytes
    h = json.dumps(cab, separators=(",", ":")).encode()
    h += b" " * (-len(h) % 8)
    b = struct.pack("<Q", len(h)) + h + b"".join(t.astype("<f4", copy=False).tobytes() for t in ts.values())
    (carpeta / "adapter_model.safetensors").write_bytes(b)
    c = {"base_model_name_or_path": origen, "bias": "none", "lora_alpha": alfa, "lora_dropout": 0.0, "peft_type": "LORA", "r": r,
         "target_modules": sorted({n.split(".")[-3] for n in ts}), "task_type": "CAUSAL_LM", "use_dora": False, "use_rslora": False}
    (carpeta / "adapter_config.json").write_text(json.dumps(c, indent=1, sort_keys=True) + "\n", encoding="utf-8")
    return hashlib.sha256(b).hexdigest()
