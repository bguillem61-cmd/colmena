"""Una cadena de mentira en este ordenador (anvil) con los contratos definitivos, para pagar en ella y para intentar engañarla.

Quien crea los contratos, publica las cuentas y paga es el programa en Go (`cmd/premios`), con el mismo código que usa la red. Aquí está quien lo
vigila: lee los saldos por su cuenta y habla directamente con la Caja, sin las comprobaciones de aquel. Solo biblioteca estándar.
"""

from __future__ import annotations

import hashlib
import json
import os
import shutil
import socket
import subprocess
import time
import urllib.request
from pathlib import Path

from .reparto import c2

RAIZ = Path(__file__).resolve().parents[2]
ANVIL = os.environ.get("ANVIL") or shutil.which("anvil") or "/root/herr/foundry/anvil"
COMPILADO = RAIZ / "contratos" / "abi" / "Liquidador.bin"  # crea dentro todos los demás menos el Registro, que no toca monedas
HUELLA = "5a8561be"  # cómo empieza el sha256 del definitivo


def hay_anvil() -> bool:
    return Path(ANVIL).exists()


def construir(donde: Path) -> Path:
    """El programa en Go, recién hecho de este mismo código."""
    if not shutil.which("go"):
        raise SystemExit("falta Go para construir el otro calculador; si ya está hecho, dilo con --programa")
    r = subprocess.run(["go", "build", "-C", str(RAIZ), "-trimpath", "-o", str(donde), "./cmd/premios"], capture_output=True, text=True, timeout=600)
    if r.returncode:
        raise SystemExit("no se puede construir el programa en Go:\n" + r.stderr[-2000:])
    return donde


def correr(programa: Path, *args) -> str:
    r = subprocess.run([str(programa), *map(str, args)], capture_output=True, text=True, timeout=300)
    if r.returncode:
        raise SystemExit(f"premios {args[0]}: {r.stderr.strip()[-1500:]}")
    return r.stdout.strip()


class Cadena(c2.Cadena):
    """`with Cadena(programa, carpeta) as k:` la enciende, crea los contratos y al salir la apaga."""

    def __init__(self, programa: Path, carpeta: Path):
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            puerto = s.getsockname()[1]
        self.programa, self.carpeta, self.url = programa, Path(carpeta), f"http://127.0.0.1:{puerto}"
        self.proceso = subprocess.Popen([ANVIL, "--chain-id", "42161", "--port", str(puerto), "--silent"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL)

    @classmethod
    def unida(cls, programa: Path, carpeta: Path, red: Path, carteras) -> Cadena:
        """Para pagar en una cadena de mentira que ya está en marcha, sin nada de quien la empezó: firman los puestos que ocupan ahora esas carteras. Al acabar no
        se apaga: es de otros."""
        k, conf = cls.__new__(cls), json.loads(Path(red).read_text(encoding="utf-8"))
        k.programa, k.carpeta, k.url = programa, Path(carpeta), conf["rpc"][0]
        k.puestos = json.loads(correr(programa, "unirse", red, carpeta, ",".join(map(str, carteras))))["puestos"]
        k.quien = k.rpc("eth_accounts")[-1]  # la primera de las que trae anvil es la que crea los contratos
        c2.Cadena.__init__(k, conf)
        return k

    def __enter__(self):
        try:
            for _ in range(100):
                try:
                    self.rpc("eth_chainId")
                    break
                except OSError:
                    time.sleep(0.1)
            self.quien = self.rpc("eth_accounts")[0]  # una cuenta de mentira que trae anvil, para enviar lo que se intenta
            self.nacer = json.loads(correr(self.programa, "desplegar", self.url, self.carpeta))
            super().__init__({"rpc": [self.url], "contratos": self.nacer["contratos"]})
            creado = COMPILADO.read_bytes()
            self.huella = hashlib.sha256(creado).hexdigest()
            enviado = self.rpc("eth_getTransactionByHash", self.nacer["tx_liquidador"])["input"]
            self.definitivo = self.huella.startswith(HUELLA) and enviado.removeprefix("0x").startswith(creado.decode().strip().removeprefix("0x"))
            return self
        except BaseException:
            self.apagar()
            raise

    def __exit__(self, *_):
        self.apagar()

    def apagar(self) -> None:
        self.proceso.kill()
        self.proceso.wait()

    def rpc(self, metodo: str, *p):
        q = json.dumps({"jsonrpc": "2.0", "id": 1, "method": metodo, "params": p}).encode()
        with urllib.request.urlopen(urllib.request.Request(self.url, q, {"Content-Type": "application/json"}), timeout=30) as r:
            j = json.loads(r.read())
        if "error" in j:
            raise RuntimeError(j["error"].get("message", "error"))
        return j["result"]

    # --- Leer ---

    def saldo(self, cuenta: str) -> int:
        return self.leer("moneda", "balanceOf(address)", cuenta)

    def saldos(self, cuentas) -> dict[str, int]:
        return {c: self.saldo(c) for c in cuentas}

    def reparto(self) -> dict[str, int]:
        """Lo que hay en cada sitio, leído de la cadena."""
        k = self.c
        return {"creado": self.leer("moneda", "acunado()"), "en_total": self.leer("moneda", "totalSupply()"), "caja": self.saldo(k["caja"]),
                "comprometido": self.leer("caja", "comprometido()"), "empresa": self.saldo(k["boveda"]), "fondo": self.saldo(k["fondo"])}

    # --- Pagar, con el programa de la red ---

    def publicar(self, resumen: Path) -> list[dict]:
        """Publica las cuentas y espera el plazo de veto. Devuelve lo que puede cobrar cada una, con su prueba."""
        x = json.loads(correr(self.programa, "publicar", self.carpeta, resumen))
        return [{"epoca": x["epoca"], "cuenta": c["cuenta"], "wei": int(c["wei"]), "prueba": c["prueba"]} for c in x["cobros"]]

    def cobrar(self, resumen: Path) -> None:
        correr(self.programa, "cobrar", self.carpeta, resumen)

    def cambiar_modelo(self, numero: int, fichero: Path) -> dict:
        """Los puestos aprueban otro modelo, con su aviso de siete días, como en la red."""
        return json.loads(correr(self.programa, "cambiar", self.carpeta, f"rv1/vigencia/{numero}", fichero))

    # --- Intentar engañarla ---

    def intentar(self, cobros: list[dict]) -> bool:
        """Manda a la Caja esos cobros, tal cual. Cierto si el contrato los acepta."""
        palabra = lambda n: n.to_bytes(32, "big")
        piezas = [palabra(c["epoca"]) + c2.dir_(c["cuenta"]).rjust(32, b"\0") + palabra(c["wei"]) + palabra(0) + palabra(160) + palabra(len(c["prueba"]))
                  + b"".join(map(bytes.fromhex, (h[2:] for h in c["prueba"]))) for c in cobros]
        sitios = [32 * len(piezas) + sum(map(len, piezas[:i])) for i in range(len(piezas))]
        datos = c2.keccak(b"cobrar((uint32,address,uint256,uint256,bytes32[])[])")[:4] + palabra(32) + palabra(len(piezas)) + b"".join(map(palabra, sitios)) + b"".join(piezas)
        # Con el gas puesto a mano, anvil no lo ensaya antes: el intento entra en un bloque y es el contrato quien dice que no.
        tx = self.rpc("eth_sendTransaction", {"from": self.quien, "to": self.c["caja"], "data": "0x" + datos.hex(), "gas": hex(5_000_000)})
        for _ in range(100):
            if r := self.rpc("eth_getTransactionReceipt", tx):
                return r["status"] == "0x1"
            time.sleep(0.05)
        raise SystemExit("la cadena de mentira no contesta")

    def foto(self) -> str:
        return self.rpc("evm_snapshot")

    def volver(self, foto: str) -> None:
        """Deja la cadena como estaba al hacer la foto."""
        if not self.rpc("evm_revert", foto):
            raise SystemExit("la cadena de mentira no ha vuelto atrás")
