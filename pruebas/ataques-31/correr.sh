#!/usr/bin/env bash
# Repite los ataques del 31 de diciembre de 2026 contra el producto entero. Todo en este ordenador: nada sale a internet.
#
#   pruebas/ataques-31/correr.sh                  todos, uno detrás de otro
#   pruebas/ataques-31/correr.sh carreras Humo    los de go/carreras.go.txt cuyo nombre lleve «Humo»
#   pruebas/ataques-31/correr.sh NOMBRE.py [...]  uno de los de Python
#
# Una prueba FALLA mientras el ataque funcione, y dice «CONSEGUIDO» y qué ha conseguido. Cuando se arregle, pasará: así se queda de comprobación.
# Los de Go van en go/PAQUETE.go.txt y se meten en su paquete sin tocarlo (-overlay): ven los andamios de sus pruebas.
set -u
aqui=$(cd "$(dirname "$0")" && pwd)
raiz=$(cd "$aqui/../.." && pwd)
export GOMAXPROCS=${GOMAXPROCS:-2} OMP_NUM_THREADS=1
declare -A carpeta=([carreras]=interno/carreras [lento]=interno/carreras [asiento]=interno/asiento [ensenar]=interno/ensenar [red]=cmd/red [mesas]=interno/mesas [notas]=interno/notas [app]=interno/app [puerta]=interno/puerta [acciones]=interno/acciones)
de_go() {
  local p=$1 que=${2:-} d=${carpeta[$1]}
  local o; o=$(mktemp)
  printf '{"Replace": {"%s/%s/ataque31_test.go": "%s/go/%s.go.txt"}}\n' "$raiz" "$d" "$aqui" "$p" >"$o"
  (cd "$raiz" && nice go test -overlay "$o" -count=1 -timeout 20m -run "Ataque.*$que" -v "./$d" 2>&1 | grep -vE '^(=== (RUN|PAUSE|CONT)|time=|[0-9]{4}/)')
  rm -f "$o"
}
de_python() {
  local f=$1; shift
  (cd "$raiz" && nice "${RED_PYTHON:-/root/herr/venv-entrenar/bin/python}" "$aqui/$f" "$@")
}
if [ $# -gt 0 ]; then
  case $1 in *.py) de_python "$@" ;; *) de_go "$@" ;; esac
  exit
fi
for f in "$aqui"/go/*.go.txt; do de_go "$(basename "$f" .go.txt)"; done
for f in "$aqui"/*.py; do [ -e "$f" ] && de_python "$(basename "$f")"; done
