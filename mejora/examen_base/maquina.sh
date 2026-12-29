#!/bin/bash
# Examina un trozo en una máquina vacía (GitHub, o cualquier Linux con Python 3.11 o más).
#   bash mejora/examen_base/maquina.sh NOMBRE K/N TAMANO SALIDA.jsonl
set -euo pipefail
nombre=$1 parte=$2 tamano=$3 salida=$(realpath -m "$4")
cd "$(dirname "$0")/.."
trabajo=${COLMENA_TRABAJO:-$HOME/colmena-examen}
export COLMENA_DATOS=${COLMENA_DATOS:-$trabajo/datos}
mkdir -p "$trabajo" "$COLMENA_DATOS" "$(dirname "$salida")"
LLAMA_DIR=${LLAMA_DIR:-$(python3 -m examen_base.preparar motor "$trabajo/motor")}
export LLAMA_DIR
modelo=$(python3 -m examen_base.preparar modelo "$nombre" "$trabajo/modelos")
python3 -m examen_base.correr --modelo "$modelo" --nombre "$nombre" --tamano "$tamano" --parte "$parte" --salida "$salida" ${EXTRA:-}
