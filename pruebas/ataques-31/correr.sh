#!/usr/bin/env bash
# Repite los ataques del 31 de diciembre de 2026 contra el producto entero, siempre contra una red de este mismo ordenador.
#
#   pruebas/ataques-31/correr.sh                  todos, uno detrás de otro, y al final cómo ha quedado cada uno
#   pruebas/ataques-31/correr.sh carreras Humo    los de go/carreras.go.txt cuyo nombre lleve «Humo»
#   pruebas/ataques-31/correr.sh NOMBRE.py [...]  uno de los de Python
#   pruebas/ataques-31/correr.sh NOMBRE.mjs       uno de los que usan un navegador
#
# Una prueba FALLA mientras el ataque funcione, y dice «CONSEGUIDO» y qué ha conseguido. Cuando se arregle, pasará: así se queda de comprobación. Acaba con 1 si sale alguno, o si alguno no se ha
# podido probar: que no quede ninguno abierto sin que se vea.
# Los de Go van en go/PAQUETE.go.txt y se meten en su paquete sin tocarlo (-overlay): ven los andamios de sus pruebas. Lo que empieza por «_» son piezas de otros, y no se corren.
# En una máquina limpia hacen falta los Python de pruebas/largas/prepara.sh, «entrenar» y «grande». Si no está el vocabulario del modelo grande, se usa uno pequeño que se hace aquí.
set -u
aqui=$(cd "$(dirname "$0")" && pwd)
raiz=$(cd "$aqui/../.." && pwd)
sitio=$(mktemp -d) && trap 'rm -rf "$sitio"' EXIT
export TMPDIR=$sitio # lo que escriban los guiones se borra al acabar: son varios GB si se repiten muchas veces
export GOMAXPROCS=${GOMAXPROCS:-2} OMP_NUM_THREADS=1 PYTHONDONTWRITEBYTECODE=1
export ATAQUE_PYTHON=${ATAQUE_PYTHON:-/root/herr/venv-grande/bin/python} # el que sabe corregir respuestas
export ATAQUE_VOCABULARIO=${ATAQUE_VOCABULARIO:-/root/herr/etapa3/verdad/red1/ficheros/tokenizer.json}
if [ ! -e "$ATAQUE_VOCABULARIO" ]; then
  ATAQUE_VOCABULARIO=$sitio/vocabulario.json
  "$ATAQUE_PYTHON" "$aqui/_vocabulario.py" "$ATAQUE_VOCABULARIO" || exit 2
  echo "No está el vocabulario del modelo grande: uso uno pequeño, de una ficha por byte."
fi
declare -A carpeta=([carreras]=interno/carreras [lento]=interno/carreras [vecino]=interno/carreras [asiento]=interno/asiento [ensenar]=interno/ensenar [red]=cmd/red [mesas]=interno/mesas [notas]=interno/notas [app]=interno/app [puerta]=interno/puerta [acciones]=interno/acciones)

de_go() {
  local p=$1 que=${2:-} d=${carpeta[$1]} o=$sitio/$1.json
  printf '{"Replace": {"%s/%s/ataque31_test.go": "%s/go/%s.go.txt"}}\n' "$raiz" "$d" "$aqui" "$p" >"$o"
  # Que no compile, que no haya ninguna con ese nombre o que se salte sola no es que el ataque no salga.
  (cd "$raiz" && nice go test -overlay "$o" -count=1 -timeout 40m -run "Ataque.*$que" -v "./$d" 2>&1 | grep -vE '^(=== (RUN|PAUSE|CONT)|time=|[0-9]{4}/)' | tee "$sitio/dice"; exit "${PIPESTATUS[0]}")
  local c=$?
  grep -qE '\[build failed\]|no tests to run|^ *--- SKIP|^panic: ' "$sitio/dice" && return 2
  return $c
}

de_python() {
  local f=$1 con=${RED_PYTHON:-/root/herr/venv-entrenar/bin/python}
  shift
  [ -z "${RED_PYTHON:-}" ] && grep -qE 'ATAQUE_VOCABULARIO|_rama_que_cobra' "$aqui/$f" && con=$ATAQUE_PYTHON
  (cd "$raiz" && nice timeout 1200 "$con" "$aqui/$f" "$@")
}

# Los del navegador, con el programa de verdad. En las máquinas de GitHub (CI=true) se instala lo que falte.
de_navegador() {
  local f=$1
  shift
  if ! node -e 'require("playwright")' 2>/dev/null; then
    [ "${CI:-}" = true ] || { echo "falta Playwright: NODE_PATH=…/node_modules"; return 2; }
    (cd "$sitio" && npm install --no-save playwright@1.63.0 && npx playwright install --with-deps chromium) >"$sitio/npm.log" 2>&1 || { tail -5 "$sitio/npm.log"; return 2; }
    export NODE_PATH=$sitio/node_modules
  fi
  [ -x "$sitio/red" ] || (cd "$raiz" && nice go build -tags pruebas -o "$sitio/red" ./cmd/red) || return 2
  (cd "$raiz" && TMPDIR=$sitio nice timeout 600 node "$aqui/$f" "$sitio/red" "$@")
}

uno() {
  case $1 in *.py) de_python "$@" ;; *.mjs) de_navegador "$@" ;; *) de_go "$@" ;; esac
}

if [ $# -gt 0 ]; then
  uno "$@"
  exit
fi
mal=0 resumen=
for f in "$aqui"/go/*.go.txt "$aqui"/[!_]*.py "$aqui"/[!_]*.mjs; do
  n=$(basename "$f" .go.txt) c=0 t=$SECONDS
  echo "== $n"
  uno "$n" || c=$?
  case $c in 0) que=cerrado ;; 1) que=ABIERTO mal=1 ;; *) que="NO SE HA PODIDO PROBAR (acaba con $c)" mal=1 ;; esac
  resumen+=$(printf '%-26s %4d s  %s' "$n" $((SECONDS - t)) "$que")$'\n'
done
printf '\n%s' "$resumen"
exit $mal
