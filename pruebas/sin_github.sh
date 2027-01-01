#!/usr/bin/env bash
# En un ordenador nuevo y con GitHub tapado: ¿consigue de las puertas todo lo que hace falta para contestar con la IA de ahora?   sudo sin_github.sh PROGRAMA RED.json CARPETA_NUEVA [CARPETA_DEL_MOTOR]
# Los pesos originales del modelo los da quien los publicó. El motor (llama.cpp) este programa solo lo sabe bajar de GitHub (docs/limites.md, «De qué depende»): hay que traer su carpeta, la «llama-b13368» de otro
# ordenador. Sin CARPETA_DEL_MOTOR tiene que fallar ahí.
set -u
programa=$(realpath "$1") red=$(realpath "$2") d=$3 motor=${4:-} hosts=${HOSTS:-/etc/hosts}
[ -e "$d" ] && { echo "$d ya existe: tiene que ser una carpeta nueva"; exit 2; }
mkdir -p "$d"; d=$(realpath "$d")
mal=0
nota() { if [ "$1" = 0 ]; then echo "  bien  $2"; else echo "  MAL   $2"; mal=1; fi; }
cp "$hosts" "$d/hosts.antes"
trap '[ -z "${p:-}" ] || kill "$p" 2>/dev/null; cat "$d/hosts.antes" > "$hosts"' EXIT
for h in github.com api.github.com codeload.github.com raw.githubusercontent.com objects.githubusercontent.com release-assets.githubusercontent.com ghcr.io; do echo "0.0.0.0 $h"; done >> "$hosts"
! curl -sS -m 10 -o /dev/null https://github.com 2>/dev/null; nota $? "GitHub está tapado"
if [ -n "$motor" ]; then export RED_MOTOR=$(realpath "$motor"); echo "OJO: el motor (llama.cpp) lo traes tú; no lo dan las puertas"; fi
"$programa" contesta --red "$red" --datos "$d/datos" --responsable "Prueba sin GitHub" --contacto prueba@ejemplo.org --pais ES > "$d/registro.txt" 2>&1 & p=$!
echo "bajando, en $d/registro.txt; con el modelo grande son 20 GB"
for _ in $(seq "${VUELTAS:-720}"); do # una hora
  grep -q "la IA está en marcha" "$d/registro.txt" && break
  grep -q "No se ha podido bajar llama-" "$d/registro.txt" && break
  kill -0 $p 2>/dev/null || break
  sleep 5
done
grep -q "la IA está en marcha" "$d/registro.txt"; nota $? "la IA está en marcha: $(grep "la IA está en marcha\|No se ha podido bajar" "$d/registro.txt" | tail -1 | cut -c1-400)"
m=$(for u in $(python3 -c 'import json, sys; print(*json.load(open(sys.argv[1]))["puertas"])' "$red"); do curl -fsS -m 10 "${u%/}/v1/red" 2>/dev/null && break; done | python3 -c 'import json, sys; print(json.load(sys.stdin)["modelo"])')
grep -q "manifiesto=${m:0:12}" "$d/registro.txt"; nota $? "con la ficha que usa ahora la red, ${m:0:12}…"
# Cada fichero, con el sha256 que dice la ficha. Lo aprendido solo lo dan las puertas.
find "$d/datos" -name "*.gguf" -size +0 | while read -r f; do echo "        $(sha256sum "$f" | cut -c1-12)…  $(stat -c %s "$f") bytes  $(basename "$f")"; done
grep -i "github" "$d/registro.txt" | head -3
echo "Para preguntarle desde otro ordenador: red responsables --red RED.json, y con su código: red preguntar --red RED.json --responsable CÓDIGO «¿Cuánto es 17 por 3?». Al final tiene que decir (manifiesto ${m:0:12}…)."
[ $mal = 0 ] && { echo "Se queda contestando. Para acabar, Intro."; read -r _; }
exit $mal
