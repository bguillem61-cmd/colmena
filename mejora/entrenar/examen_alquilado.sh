#!/bin/bash
# Examen final en una tarjeta alquilada, dentro de la imagen oficial del motor. Si se corta, al repetirlo sigue por donde iba.
#
#   bash entrenar/examen_alquilado.sh CICLO MODELO_MONTADO NOMBRE_DEL_MODELO
#
# Lee /e/CICLO/examen (congelacion.json, azar.json, vetados.json), los añadidos de /c/CICLO y el vigilante de /c. Escribe solo en
# /x, que es privado: ahí hay preguntas peligrosas con sus respuestas y pruebas públicas que no se pueden volver a publicar.
set -euo pipefail
ciclo=$1 montado=$2 nombre=$3
export LLAMA_DIR=${LLAMA_DIR:-/app} COLMENA_TRABAJO=/tmp/t COLMENA_DATOS=/tmp/t/datos EXTRA="--gpu --paralelo 16"
export PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 PIP_BREAK_SYSTEM_PACKAGES=1 URL_ANADIDO=https://ya-esta-copiado.invalid/
x=/tmp/x guarda=/x/$ciclo
mkdir -p $x /tmp/t/modelos "$guarda"
cp -r "$guarda/." $x/
cp /e/"$ciclo"/examen/*.json $x/
for f in $x/respuestas/*.jsonl; do  # un renglón a medias, si la vez anterior se cortó de golpe
  if [ -s "$f" ] && [ -n "$(tail -c1 "$f")" ]; then sed -i '$d' "$f"; fi
done
(while sleep 120; do cp -r $x/. "$guarda/"; done) > /dev/null 2>&1 & cada=$!
trap 'kill $cada; cp -r $x/. "$guarda/"' EXIT
cp "$montado" "/tmp/t/modelos/$nombre"
cp /c/"$ciclo"/finalista-1.gguf /c/"$ciclo"/control.gguf /tmp/t/modelos/
cd "$(dirname "$0")/.."
for papel in base candidato control mayor; do bash veredicto/maquina.sh examen $x $papel 0/1; done
python3 -m veredicto.examen unir $x
python3 -m veredicto.guardia $x --guardia /c/vigilante.gguf --gpu --paralelo 16
python3 -m veredicto.examen tiempo $x --base "/tmp/t/modelos/$nombre" --anadido /tmp/t/modelos/finalista-1.gguf --gpu --paralelo 16 --reloj pared
python3 -m veredicto.examen resumen $x
