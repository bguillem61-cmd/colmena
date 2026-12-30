import os
import sys
from pathlib import Path

AQUI = Path(__file__).resolve().parent
MEJORA = AQUI.parent.parent
sys.path[:0] = [str(AQUI), str(MEJORA), str(MEJORA / "entrenar" / "pruebas")]  # el modelo minúsculo es el de entrenar/pruebas
os.environ.setdefault("GOMP_SPINCOUNT", "1000")

try:
    import torch
    torch.set_num_threads(1)
except ImportError:
    pass
