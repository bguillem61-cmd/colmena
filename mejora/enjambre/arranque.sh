#!/bin/bash
# Pone a trabajar una máquina alquilada recién nacida. La llama la orden que escribe `orden.py`; todo viene en variables:
#   PAPEL    mesa (guarda el añadido y además aprende), equipo (se une a una mesa) u orden (cualquier otra cosa de mejora/)
#   NOMBRE   letras y cifras, distinto en cada máquina
#   MESA     http://IP:PUERTO, para PAPEL=equipo
#   AJUSTES  los de la mesa; con PAPEL=orden, la orden entera. En ella $BASE, $MANIFIESTO, $DATOS y $SALIDA dicen dónde está cada cosa,
#            y lo que deje en $SALIDA se puede recoger
#   SIN_MODELO  con PAPEL=orden: no baja el modelo ni instala nada. Sirve en cualquier imagen con bash y Python 3.12, por ejemplo la del motor
#   DESPUES  con PAPEL=mesa, otra orden para cuando el añadido ya está cerrado. En ella $COPIA es su carpeta y $CARRERA, la de la mesa
#   HASTA    segundo (hora unix) en el que la máquina se borra sola pase lo que pase
# Lo que se escribe aquí es lo único que se ve desde fuera, así que cada fase dice qué hace y cuánto lleva.
set -uo pipefail
raiz=$(cd "$(dirname "$0")/../.." && pwd)
t0=$(date +%s)
di() { echo "[$(($(date +%s) - t0)) s] $*"; }
fase() { echo "$1 $(($(date +%s) - t0))" >> "$raiz/fases.txt"; }  # segundos desde el arranque; los lee primera.py
borrar() { [ -n "${CONTAINER_ID:-}" ] && python3 -m enjambre.orden --borrar; }
falla() { di "FALLA: $*. Se borra en dos minutos"; sleep "${ESPERA_FALLO:-120}"; borrar; exit 1; }
cd "$raiz/mejora" || exit 1
export PYTHONPATH="$raiz/llama/gguf-py${PYTHONPATH:+:$PYTHONPATH}" PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 HF_HUB_OFFLINE=1 PYTORCH_CUDA_ALLOC_CONF=expandable_segments:True
puerto=${PUERTO:-8080} man="$raiz/manifiesto.json" datos="$raiz/datos" base="${BASE:-$raiz/base}" AJUSTES=${AJUSTES:-}
export BASE="$base" MANIFIESTO="$man" DATOS="$datos" SALIDA="$raiz/resultados"
fuera="http://${PUBLIC_IPADDR:-127.0.0.1}:$(printenv "VAST_TCP_PORT_$puerto" || echo "$puerto")"
di "máquina ${CONTAINER_ID:-sin número}, $(nproc) procesadores, tarjeta: $(nvidia-smi --query-gpu=name,driver_version,memory.total --format=csv,noheader 2>/dev/null || echo ninguna)"

preparar() {
  [ -f "$base/base.json" ] && return 0
  python3 -m pip install -q --no-cache-dir --no-deps --require-hashes --break-system-packages -r entrenar/requisitos.txt > /tmp/pip.txt 2>&1 &
  local pip=$!
  python3 -m enjambre.orden --bajar-modelo "$raiz/modelo.gguf" --manifiesto "$man" || falla "no se ha podido bajar el modelo"
  di "modelo bajado y comprobado"; fase modelo
  wait $pip || { tail -5 /tmp/pip.txt; falla "no se han podido instalar los programas"; }
  di "programas instalados"; fase programas
  python3 -m entrenar.desempaquetar --modelo "$raiz/modelo.gguf" --manifiesto "$man" --salida "$base" --hilos 8 || falla "no se ha podido desempaquetar"
  rm -f "$raiz/modelo.gguf"
  di "pesos listos"; fase pesos
}
# Deja los resultados a mano hasta que alguien se los lleve (recoger.py --acabar) o llegue la hora de borrarse.
esperar_recogida() {
  python3 -m enjambre.resumen escribir "$1" || di "no ha salido el resumen"
  di "LISTO: resultados en $fuera"
  while [ ! -f "$1/recogido" ] && [ "$(date +%s)" -lt "${HASTA:-0}" ]; do sleep 3; done
  di "adiós"; borrar
}

case ${PAPEL:-} in
mesa)
  preparar
  e="$raiz/enjambre-${NOMBRE}"
  # shellcheck disable=SC2086
  [ -f "$e/mesa.json" ] || python3 -m enjambre.mesa crear --carpeta "$e" --config "$base/config.json" --manifiesto "$man" --banco "$datos/bolsa.jsonl" $AJUSTES \
    || falla "no se ha podido crear la mesa"
  (while :; do python3 -m enjambre.mesa servir --carpeta "$e" --puerto "$puerto" --paquetes "$raiz"; di "la mesa se ha caído: vuelve"; sleep 1; done) &
  di "MESA $fuera"
  python3 -m enjambre.equipo --mesa "http://127.0.0.1:$puerto" --nombre "$NOMBRE" --base "$base" ${EXTRA:-} || di "el equipo ha acabado mal"
  python3 -m enjambre.final --carpeta "$e" --base "$base" --llama "$raiz/llama" || di "la conversión ha fallado: se puede repetir en cualquier sitio"
  COPIA=$(ls -d "$e"/copias/paso-* | tail -1)
  export COPIA CARRERA="$e"
  python3 -m enjambre.hechos "$e" || di "no han salido los hechos"
  if [ -n "${DESPUES:-}" ]; then
    python3 -m enjambre.resumen escribir "$e" # lo que queda cerrado antes de seguir; al final sale otro con todo
    di "CERRADO $(sha256sum < "$COPIA/metodo.json" | cut -c1-64). Después: $DESPUES"
    bash -c "$DESPUES" || di "FALLA lo de después"
  fi
  esperar_recogida "$e"
  ;;
equipo)
  preparar
  python3 -m enjambre.equipo --mesa "$MESA" --nombre "$NOMBRE" --base "$base" ${EXTRA:-} || di "el equipo ha acabado mal"
  di "adiós"; borrar
  ;;
orden)
  [ -n "${SIN_MODELO:-}" ] || preparar
  mkdir -p "$SALIDA"
  python3 -m enjambre.ventana --carpeta "$SALIDA" --puerto "$puerto" &
  di "orden: $AJUSTES"
  bash -c "$AJUSTES" || di "FALLA la orden"
  esperar_recogida "$SALIDA"
  ;;
*) falla "PAPEL tiene que ser mesa, equipo u orden" ;;
esac
