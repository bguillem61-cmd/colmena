#!/usr/bin/env bash
# Qué IA contesta ahora en una red, con qué fichero, y a cuál se le enseñó en una semana ya pagada. Solo lee.   mira_relevo.sh PUESTO [SEMANA]
# PUESTO: la dirección de uno, como está en red.json (http://IP:PUERTO/a2)
set -eu
q=${1%/} p=${1%/a[1-9]*}
m=$(curl -fsS "$p/v1/red" | python3 -c 'import json, sys; print(json.load(sys.stdin)["modelo"])')
curl -fsS "$p/v1/ficheros/$m" | python3 -c '
import json, sys
x = json.load(sys.stdin); m, a = x["modelo"], x.get("parche") or {}
print("contesta", m["nombre"], "con", m["archivo"], m["sha256"][:12], "y encima", a.get("archivo", "nada"), a.get("aprendido", "")[:12])'
echo "manifiesto $m: es el que tiene que decir «red preguntar» al final"
curl -fsS "$p/v1/ias" | python3 -c '
import json, sys
for i in json.load(sys.stdin)["ias"]:
    print("CONTESTA" if i.get("contesta") else "aspira  ", i["id"][:12] or "la de siempre", i["nombre"], i.get("nota") or "")'
[ $# -gt 1 ] || exit 0
s=$(curl -fsS "$q/v1/epocas/$2/resumen")
c=$(awk '$1 == "n" {print $2}' <<< "$s")
curl -fsS "$p/v1/carrera/$c/config" | python3 -c 'import json, sys; c = json.load(sys.stdin); print("semana '"$2"': se pagó por enseñar a", c.get("aspirante", "la de siempre")[:12], "en", c["nombre"])'
grep "^[nea] " <<< "$s" | cut -c1-220
