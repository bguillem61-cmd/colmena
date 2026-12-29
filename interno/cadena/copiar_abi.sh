#!/bin/sh
# Copia aquí la descripción (.json) y el código (.bin) de los contratos ya compilados.
set -eu
cd "$(dirname "$0")"
o=../../contratos/abi
mkdir -p abi
for n in Liquidador Moneda Caja Boveda Fondo Registro; do
	cp "$o/$n.json" "$o/$n.bin" abi/
done
if [ -d "$o/fuente" ]; then
	mkdir -p abi/fuente
	cp "$o"/fuente/* abi/fuente/
fi
