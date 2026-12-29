#!/bin/bash
# Recorrido completo en esta máquina, en unos 3 minutos: contratos, 3 servidores con 9 puestos, voluntarios, una pregunta
# con la puerta apagada a mitad, primer pago, reparto exacto y las cuentas rehechas por dos programas distintos.
# Es una SIMULACIÓN local: la cadena es una copia, el azar es de prueba y la IA es de mentira (salvo con --modelo).
set -euo pipefail
cd "$(dirname "$0")/.."
exec python3 pruebas/recorrido.py "$@"
