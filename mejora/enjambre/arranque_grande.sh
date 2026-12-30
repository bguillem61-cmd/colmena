#!/bin/bash
# Pone a trabajar una máquina grande (PAPEL=grande) dentro de la imagen oficial de vLLM. La llama arranque.sh. Todo viene en variables:
#   AJUSTES     lo que hay que hacer, por orden: [{"nombre": "puerta1", "orden": "python3 -m enjambre.puerta1 --base /w/pesos --salida /w/r …", "minutos": 90}, …]. También valen $MODELO
#               (los pesos, /w/pesos), $DATOS (/w/datos) y $SALIDA (/w/r): lo que se deje ahí se puede recoger
#   PESOS_DE    los que se bajan, separados por comas: cada uno es enjambre/pesos-NOMBRE.json. El primero va a /w/pesos y los demás a /w/pesos-NOMBRE. «ninguno» para no bajar nada
#   REQUISITOS  lo que se instala con pip sin tocar torch ni transformers, que son los de la imagen; o «ninguno»
#   RED_MINIMA  Mb/s: si al bajar los pesos la red va más despacio, la máquina no sirve y se borra a los tres minutos (ESPERA_FALLO, en segundos)
#   MANDOS      repositorio público (DUEÑO/NOMBRE) donde mira cada 15 s si tiene un mando firmado: mandos.py
#   HASTA       segundo (hora unix) en el que la máquina se borra sola pase lo que pase. De eso se encarga la orden de arranque
# Lo que hay que mirar en el registro empieza por «GRANDE:» (capataz.py). La ventana se abre lo primero, para poder llevarse los registros aunque lo demás falle.
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1
raiz=$(cd .. && pwd)
export PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1
di() { echo "GRANDE: $*"; }

case ${1:-} in
tarjeta) # que responda y que esté libre: mejor saberlo ahora que después de bajar 40 GB
  nvidia-smi --query-gpu=name,driver_version,memory.total,power.limit,pcie.link.gen.max,pcie.link.width.max --format=csv,noheader || exit 1
  exec python3 -c 'import torch
assert torch.cuda.is_available(), "torch no ve la tarjeta"
x = torch.randn(2048, 2048, device="cuda")
assert float((x @ x).abs().mean()) > 0, "la tarjeta no calcula bien"
l, t = torch.cuda.mem_get_info()
print(f"{torch.cuda.get_device_name(0)}: libres {l / 1e9:.1f} de {t / 1e9:.1f} GB")
assert l > 0.95 * t, "la está usando alguien más"'
  ;;
programas)
  imagen() { python3 -c 'import importlib.metadata as m
print(*(f"{d.name} {d.version}" for n in ("vllm", "torch", "transformers", "numpy") for d in m.distributions(name=n)))'; }
  antes=$(imagen) && echo "en la imagen: $antes"
  [ "${REQUISITOS:-}" = ninguno ] && exit 0
  python3 -m pip install -q --no-cache-dir --no-deps --require-hashes --break-system-packages --root-user-action=ignore -r "${REQUISITOS:-enjambre/requisitos-grande.txt}" || exit 1
  [ "$antes" = "$(imagen)" ] || { echo "la instalación ha cambiado algo de la imagen: ahora hay $(imagen)"; exit 1; }
  exec python3 -W ignore -c 'import importlib.metadata as m, importlib.util as u
for n in ("peft", "reasoning_gym"):
    if u.find_spec(n): __import__(n); print("instalado y se abre:", n, m.version(n))'
  ;;
esac

# En una máquina de 256 procesadores solo nos tocan unos cuantos, pero los programas abrirían un hilo por cada uno y se estorbarían.
h=${OMP_NUM_THREADS:-$(($(nproc) < 8 ? $(nproc) : 8))}
export OMP_NUM_THREADS=$h MKL_NUM_THREADS=$h OPENBLAS_NUM_THREADS=$h RAYON_NUM_THREADS=$h HF_HUB_OFFLINE=1 VLLM_NO_USAGE_STATS=1 DO_NOT_TRACK=1
# PYTORCH_CUDA_ALLOC_CONF no se pone: vLLM y quien aprende comparten la tarjeta por turnos, y cada orden dirá lo suyo.
PESOS_DE=${PESOS_DE:-qwen36-fp8} puerto=${PUERTO:-8080}
export SALIDA="$raiz/r" DATOS="$raiz/datos" MODELO="$raiz/pesos"
mkdir -p "$SALIDA/registros"
exec > >(tee -a "$SALIDA/registros/maquina.txt") 2>&1
(while :; do python3 -m enjambre.ventana --carpeta "$SALIDA" --puerto "$puerto"; di "la ventana se ha cerrado: vuelve"; sleep 10; done) &
fuera() { echo "http://${PUBLIC_IPADDR:-127.0.0.1}:$(printenv "VAST_TCP_PORT_$1" || echo "$1")"; }
di "VENTANA $(fuera "$puerto")"
di "MESA $(fuera "${PUERTO_MESA:-8090}") (cuando una orden la abra)"
di "máquina ${CONTAINER_ID:-sin número}, ${NOMBRE:-sin nombre}: $(sed -n 's/^model name.*: //p' /proc/cpuinfo | head -1), $(nproc) procesadores, memoria $(($(sed -n 's/^MemTotal: *\([0-9]*\).*/\1/p' /proc/meminfo) / 1000000)) GB (tope $(cat /sys/fs/cgroup/memory.max 2>/dev/null || echo '?')), disco libre $(df -BG --output=avail "$raiz" | tail -1 | tr -d ' '), /dev/shm $(df -BG --output=size /dev/shm 2>/dev/null | tail -1 | tr -d ' ')"
di "tarjeta: $(nvidia-smi --query-gpu=name,driver_version,memory.total --format=csv,noheader 2>&1 | head -1)"
pasos=(--preparar "tarjeta=bash enjambre/arranque_grande.sh tarjeta" --preparar "programas=bash enjambre/arranque_grande.sh programas")
bajar=
for p in ${PESOS_DE//,/ }; do
  [ "$p" = ninguno ] && continue
  a=$MODELO; [ -n "$bajar" ] && a="$raiz/pesos-$p"
  bajar="${bajar:+$bajar && }python3 -m enjambre.pesos bajar enjambre/pesos-$p.json --a $a --minimo ${RED_MINIMA:-150}"
done
[ -n "$bajar" ] && pasos+=(--preparar "pesos=$bajar")
for _ in 1 2 3; do
  python3 -m enjambre.capataz --salida "$SALIDA" --buzon "$raiz/mandos" "${pasos[@]}" && break
  di "FALLA el capataz: vuelve en ${ESPERA_FALLO:-20} s"; sleep "${ESPERA_FALLO:-20}"
done
[ -n "${CONTAINER_ID:-}" ] && while :; do python3 -m enjambre.orden --borrar; sleep 20; done # hasta que se borre: mientras no, cobra
