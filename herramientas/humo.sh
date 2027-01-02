#!/usr/bin/env bash
# Prueba de humo de un paquete ya instalado: dice su versión, se abre, contesta una pregunta con un
# modelo pequeño y se cierra. No ayuda a la red ni gana monedas.
#   herramientas/humo.sh PROGRAMA VERSIÓN CARPETA_DE_DATOS
set -euo pipefail
programa=$1 version=$2 datos=$3
manifiesto=$(cd "$(dirname "$0")/.." && pwd)/spec/manifiestos/prueba-qwen3-0.6b.json
if command -v cygpath >/dev/null; then manifiesto=$(cygpath -m "$manifiesto"); fi

dicho=$("$programa" version)
echo "$dicho"
case "$dicho" in "red $version "*) ;; *) echo "humo: se esperaba la versión $version" >&2; exit 1 ;; esac

case "$("$programa" ayuda)" in *puente*) ;; *) echo "humo: la ayuda no enseña las órdenes" >&2; exit 1 ;; esac # sin tubería: a veces grep acababa antes que el programa
codigo=0
"$programa" orden-que-no-existe >/dev/null 2>&1 || codigo=$?
if [ "$codigo" -ne 2 ]; then echo "humo: una orden desconocida debe salir con 2 y sale con $codigo" >&2; exit 1; fi

# Enseñar: donde no se puede (aquí no hay tarjeta) tiene que decir por qué en una frase, y no fallar de otra forma.
codigo=0
dicho=$("$programa" ensena --puede --datos "$datos" 2>/dev/null) || codigo=$?
echo "$dicho"
case "$codigo/$dicho" in 0/*" puede enseñar "*|1/*"tarjeta"*"í puede examinar a la IA y contestar preguntas"*|1/*"solo para ordenadores con"*) ;; *) echo "humo: «ensena --puede» no dice bien si este ordenador puede (sale $codigo)" >&2; exit 1 ;; esac
# En Linux x64, además, que arranque el Python que baja el programa: tiene que valer en un ordenador que no tenga ninguno.
if [ "$(uname -sm)" = "Linux x86_64" ]; then
  for intento in 1 2 3; do
    if "$programa" ensena --probar --datos "$datos"; then break; fi
    if [ "$intento" = 3 ]; then echo "humo: el Python de enseñar no arranca aquí" >&2; exit 1; fi
    sleep $((intento * 10))
  done
fi

# Un fallo de la descarga no dice nada del programa: se repite dos veces.
for intento in 1 2 3; do
  if "$programa" app --prueba --datos "$datos" --manifiesto "$manifiesto" | tee salida-humo.txt; then
    grep -q "PRUEBA BIEN" salida-humo.txt
    rm -f salida-humo.txt
    echo "humo: bien"
    exit 0
  fi
  echo "humo: intento $intento fallido" >&2
  sleep $((intento * 10))
done
exit 1
