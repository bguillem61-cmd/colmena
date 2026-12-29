"""El tiempo de tarjeta de un método: cuánto queda y, cada 20 segundos, una línea con cómo va."""

from __future__ import annotations

import threading
import time


class Reloj:
    """`dice` es lo que se escribe en cada línea; quien trabaja lo va cambiando. Sin minutos no hay límite."""

    def __init__(self, que: str, minutos=float("inf"), cada=20.0):
        self.que, self.total, self.cada, self.dice = que, 60 * minutos, cada, ""
        self.ini, self._fin = time.monotonic(), threading.Event()

    @property
    def fin(self) -> float:
        return self.ini + self.total

    def gastado(self) -> float:
        return time.monotonic() - self.ini

    def queda(self) -> float:
        return self.fin - time.monotonic()

    def parte(self) -> float:
        """Parte del tiempo ya gastada, de 0 a 1."""
        return min(1.0, self.gastado() / self.total) if self.total else 1.0

    def linea(self) -> str:
        t = f"{self.que}: {self.gastado() / 60:.1f} min" + (f" de {self.total / 60:.0f}, faltan {max(0.0, self.queda()) / 60:.1f}" if self.total < 1e9 else "")
        return t + (f" · {self.dice}" if self.dice else "")

    def __enter__(self) -> Reloj:
        self.ini = time.monotonic()

        def late():
            while not self._fin.wait(self.cada):
                print(self.linea(), flush=True)
        threading.Thread(target=late, daemon=True).start()
        return self

    def __exit__(self, *_) -> None:
        self._fin.set()
        print(self.linea(), flush=True)
