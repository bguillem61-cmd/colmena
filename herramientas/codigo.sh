#!/usr/bin/env bash
# Copia en una carpeta nueva el código de una versión: los ficheros de su lista y ninguno más. Esa copia es la que se compila y la que se
# publica (herramientas/construir.sh).
#
#   herramientas/codigo.sh CARPETA
#
# Con git, la lista son los ficheros que git conoce. Sin él, FICHEROS.txt, que viaja con el código de cada versión. Si en la carpeta hay algo
# que no está en la lista, para y lo dice: podría ser una llave, y lo que se publica lo copian todas las puertas y no se puede retirar.
set -euo pipefail
export LC_ALL=C

[ $# -eq 1 ] || { echo "uso: herramientas/codigo.sh CARPETA" >&2; exit 2; }
[ ! -e "$1" ] || { echo "codigo: $1 ya existe" >&2; exit 1; }
mkdir -p "$1"
destino=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."

if [ -e .git ]; then
  lista=$(git -c core.quotepath=off ls-files -c)
  sobran=$(git -c core.quotepath=off ls-files -o --exclude-standard)
  remedio="Si son del programa, añádelos con «git add». Si no, sácalos de aquí o nómbralos en .gitignore."
elif [ -f FICHEROS.txt ]; then
  lista=$(cat FICHEROS.txt)
  # Lo que dejan ahí las propias herramientas no estorba. Tampoco viaja.
  sobran=$(find . -type d \( -name node_modules -o -name __pycache__ -o -name .venv -o -path ./dist -o -path ./bin \
    -o -path ./contratos/out -o -path ./contratos/cache -o -path ./contratos/broadcast \) -prune \
    -o ! -type d ! -name '*.log' ! -path ./FICHEROS.txt -print | cut -c3- | sort | comm -13 <(sort FICHEROS.txt) -)
  remedio="Si son del programa, apúntalos en FICHEROS.txt, uno por línea. Si no, sácalos de aquí: las llaves, siempre en otra carpeta."
else
  echo "codigo: aquí no hay ni repositorio git ni FICHEROS.txt, y sin una lista no sé qué ficheros son del programa" >&2
  exit 1
fi
if [ -n "$sobran" ]; then
  echo "codigo: en esta carpeta hay ficheros que no están en la lista del código. No sigo: si se publicara una llave, no habría vuelta atrás." >&2
  sed 's/^/  /' <<<"$sobran" | head -20 >&2
  echo "$remedio" >&2
  exit 1
fi

grep -vx FICHEROS.txt <<<"$lista" | sort -u | while IFS= read -r f; do
  if [ -f "$f" ]; then printf '%s\n' "$f"; fi # los que se han quitado ya no van
done >"$destino/FICHEROS.txt"
tr '\n' '\0' <"$destino/FICHEROS.txt" | tar --null -T - -cf - | tar -xf - -C "$destino"
