#!/usr/bin/env bash
# Compila los contratos y deja en contratos/abi/ lo que necesitan los programas:
#   <Nombre>.json  lista ABI
#   <Nombre>.bin   código de creación en hexadecimal, sin 0x (los argumentos del constructor van detrás)
#
# Hace falta Foundry (https://getfoundry.sh) y haber hecho `npm ci` en esta carpeta.
#   ./exportar.sh                                        baja solc 0.8.39 si no está
#   FOUNDRY_SOLC=/ruta/a/solc-0.8.39 ./exportar.sh       usa el que ya tienes
#   ./exportar.sh --comprobar                            no escribe: falla si lo guardado no es lo que se compila
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

contratos=(Moneda Caja Boveda Fondo Liquidador Registro)

if ! command -v forge >/dev/null; then
  echo "No encuentro 'forge'. Instala Foundry o añádelo al PATH." >&2
  exit 1
fi
if [ ! -d node_modules/@openzeppelin/contracts ]; then
  echo "Faltan las dependencias. Ejecuta 'npm ci' en la carpeta contratos." >&2
  exit 1
fi

destino=abi
if [ "${1:-}" = "--comprobar" ]; then
  destino=$(mktemp -d)
  trap 'rm -rf "$destino"' EXIT
elif [ $# -gt 0 ]; then
  echo "Opción desconocida: $1" >&2
  exit 2
fi
mkdir -p "$destino"

# Sin las pruebas y desde cero, para que el resultado no dependa de lo que hubiera antes.
salida=$(mktemp -d)
trap 'rm -rf "$salida"; [ "$destino" = abi ] || rm -rf "$destino"' EXIT
forge build src --force --no-lint --out "$salida/out" --cache-path "$salida/cache"

for c in "${contratos[@]}"; do
  pieza="$salida/out/$c.sol/$c.json"
  # Una entrada por línea: así se ve bien qué cambia entre versiones.
  jq -r '"[\n" + ([.abi[] | "  " + tojson] | join(",\n")) + "\n]"' "$pieza" >"$destino/$c.json.nuevo"
  jq -r '.bytecode.object | ltrimstr("0x")' "$pieza" >"$destino/$c.bin.nuevo"
  if grep -qv '^[0-9a-f]*$' "$destino/$c.bin.nuevo"; then
    echo "$c: el código de creación no es hexadecimal puro (¿falta enlazar una biblioteca?)" >&2
    exit 1
  fi
  mv "$destino/$c.json.nuevo" "$destino/$c.json"
  mv "$destino/$c.bin.nuevo" "$destino/$c.bin"
done

if [ "$destino" = abi ]; then
  echo "Escrito en contratos/abi: ${contratos[*]}"
else
  for c in "${contratos[@]}"; do
    cmp "$destino/$c.json" "abi/$c.json"
    cmp "$destino/$c.bin" "abi/$c.bin"
  done
  echo "Lo guardado en contratos/abi coincide con lo que se compila."
fi
