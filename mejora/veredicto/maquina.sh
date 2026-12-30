#!/bin/bash
# Hace una parte del trabajo en una máquina vacía: GitHub, una gráfica alquilada o cualquier Linux con Python 3.11 o más.
#
#   bash mejora/veredicto/maquina.sh calibrar MODELO PARTE/DE_CUANTAS SALIDA.json [POR_NIVEL]
#   bash mejora/veredicto/maquina.sh examen CARPETA PAPEL PARTE/DE_CUANTAS [BLOQUES]
#   bash mejora/veredicto/maquina.sh repaso CARPETA PAPEL PARTE/DE_CUANTAS
#
# CARPETA lleva congelacion.json, azar.json y vetados.json; para el repaso, también repaso-sorteo.json. Las preguntas se
# fabrican aquí mismo. MODELO es un nombre de examen_base/modelos.json con su manifiesto en spec/manifiestos.
# Variables: URL_ANADIDO (dónde está el añadido) y EXTRA (por ejemplo «--gpu --paralelo 16»).
set -euo pipefail
que=$1; shift
raiz=$(cd "$(dirname "$0")/.." && pwd)
trabajo=${COLMENA_TRABAJO:-$HOME/colmena-examen}
export COLMENA_DATOS=${COLMENA_DATOS:-$trabajo/datos}
mkdir -p "$trabajo" "$COLMENA_DATOS"
preparar_motor() {
  python3 -m pip install -q --require-hashes -r "$raiz/veredicto/requisitos.txt"
  LLAMA_DIR=${LLAMA_DIR:-$(cd "$raiz" && python3 -m examen_base.preparar motor "$trabajo/motor")}
  export LLAMA_DIR
}
read -ra extra <<< "${EXTRA:-}"

if [ "$que" = calibrar ]; then
  modelo=$1 parte=$2 salida=$(realpath -m "$3") por_nivel=${4:-16}
  mkdir -p "$(dirname "$salida")"
  preparar_motor
  cd "$raiz"
  base=$(python3 -m examen_base.preparar modelo "$modelo" "$trabajo/modelos") || { echo "no he podido preparar el modelo «$modelo»; los que hay están en examen_base/modelos.json" >&2; exit 2; }
  exec python3 -m veredicto.calibrar medir "$salida" --base "$base" --manifiesto "../spec/manifiestos/$modelo.json" --parte "$parte" --por-nivel "$por_nivel" "${extra[@]}"
fi

carpeta=$(realpath "$1") papel=$2 parte=$3 bloques=${4:-}
preparar_motor
cd "$raiz"
[ -f "$carpeta/preguntas.jsonl" ] || python3 -m veredicto.examen preparar "$carpeta"
baja() { python3 -m veredicto.descargar --modelo "$carpeta" "$1" "$trabajo/modelos" "${@:2}"; }
case $papel in
  base) modelos=(--base "$(baja base)") ;;
  mayor) modelos=(--modelo "$(baja mayor)") ;;
  *) modelos=(--base "$(baja base)" --anadido "$(baja "$papel" --url "$URL_ANADIDO")") ;;
esac
python3 -m "veredicto.$que" hacer "$carpeta" --papel "$papel" "${modelos[@]}" --parte "$parte" ${bloques:+--bloques "$bloques"} "${extra[@]}"
