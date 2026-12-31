#!/bin/bash
# Enciende un servidor de verdad con el guion de primer arranque y le da órdenes firmadas. SOLO para una máquina que se
# pueda tirar: cierra la entrada remota, cambia el cortafuegos y crea servicios. En GitHub la máquina se destruye al acabar.
#   DESECHABLE=si sudo -E pruebas/servidor_real.sh /ruta/a/red
set -euo pipefail
[ "${DESECHABLE:-}" = si ] || { echo "Esto cambia la máquina entera. Solo en una desechable, con DESECHABLE=si."; exit 2; }
cd "$(dirname "$0")/.."; red=$(realpath "$1"); T=$(mktemp -d); W=$T/web; mkdir -p "$W"; mal=0
bien() { echo "  BIEN  $1"; }; falla() { echo "  MAL   $1"; mal=1; }
prueba() { local n=$1; shift; if "$@" >"$T/ult" 2>&1; then bien "$n"; else falla "$n"; tail -5 "$T/ult"; fi; }
espera() { local s=$1; shift; for _ in $(seq "$s"); do if "$@" >/dev/null 2>&1; then return 0; fi; sleep 1; done; return 1; }
(cd "$W" && exec python3 -m http.server 8099 --bind 127.0.0.1 >/dev/null 2>&1) & trap 'kill %1 2>/dev/null || true' EXIT
"$red" firmar-orden --crear "$T/k1" >"$T/k1.pub"; "$red" firmar-orden --crear "$T/k2" >"$T/k2.pub"
"$red" cartera crear --datos "$T/duena" --sin-contrasena >/dev/null; "$red" cartera codigo-copia --datos "$T/duena" >"$T/copia.pub" 2>/dev/null
sha() { sha256sum "$1" | cut -d' ' -f1; }
cp "$red" "$W/red1"
# Un segundo programa que arranca bien (otra versión) y un tercero que no arranca.
cp "$red" "$W/red2"; echo relleno >>"$W/red2"; printf '#!/bin/bash\nexit 1\n' >"$W/roto"
python3 - "$T" "$W" "$(sha "$W/red1")" <<'PY'
import json,sys,pathlib,time
t,w,s=sys.argv[1:]
c={"id":"prueba","dir":"/opt/red","datos":"/var/lib/red","ordenes":["http://127.0.0.1:8099/no-existe.json","http://127.0.0.1:8099/orden.json"],
   "llaves":{"publicas":{"K1":pathlib.Path(t,"k1.pub").read_text().strip(),"K2":pathlib.Path(t,"k2.pub").read_text().strip()},"solo_hasta":int(time.time())+86400},
   "servicio":"red.service","salud":"http://127.0.0.1:8088/v1/salud","cada":3}
g=pathlib.Path("despliegue/nube.sh.tmpl").read_text()
for k,v in {"ID":"prueba","PUESTOS":"0,3,6","URL":"http://127.0.0.1:8099/red1","SHA":s,"CODIGO":"codigo-de-prueba","COPIA":pathlib.Path(t,"copia.pub").read_text().strip(),"CUIDADOR":json.dumps(c)}.items(): g=g.replace("{{"+k+"}}",v)
pathlib.Path(t,"arranque.sh").write_text(g)
PY
mkdir -p /etc/red; echo -n ninguno >/etc/red/nombres # aquí no hay dirección pública propia
bash "$T/arranque.sh" || { tail -30 /var/log/red-alta.log; exit 1; }
prueba "el servidor arranca solo y contesta" espera 60 curl -fsS http://127.0.0.1:8088/v1/salud
sha256sum /var/lib/red/claves.json >"$T/antes"
prueba "enseña sus direcciones con el sello del código de un solo uso" python3 - <<'PY'
import json,hmac,hashlib,urllib.request
a=json.load(urllib.request.urlopen("http://127.0.0.1:8088/v1/alta"))
b=json.dumps({"p":a["publicas"],"ms":a["ms"]},separators=(",",":")).encode()
assert hmac.new(b"codigo-de-prueba",b,hashlib.sha256).hexdigest()==a["sello"] and sorted(a["publicas"]["puestos"])==["0","3","6"]
PY
prueba "da la copia cerrada de sus llaves a quien creó la máquina" python3 - "$T/copia.pub" <<'PY'
import hmac,hashlib,json,sys,time,urllib.request
ms=b"%d"%(time.time()*1000); h=lambda b: hmac.new(b"codigo-de-prueba",b,hashlib.sha256).hexdigest()
r=urllib.request.urlopen("http://127.0.0.1:8088/copia-llaves.json?ms="+ms.decode()+"&sello="+h(b"pide la copia|"+ms)); b=r.read(); c=json.loads(b)
assert h(b"da la copia|"+b)==r.headers["X-Sello"] and c["codigo"]==open(sys.argv[1]).read().strip() and sorted(c["puestos"])==["0","3","6"]
PY
prueba "y a nadie más" bash -c '! curl -fsS http://127.0.0.1:8088/copia-llaves.json'
prueba "nadie más puede leer las claves" bash -c '! sudo -u nobody cat /var/lib/red/claves.json && [ "$(stat -c %a /var/lib/red/claves.json)" = 600 ]'
prueba "la entrada remota está cerrada" bash -c '! systemctl is-active ssh.service && ! systemctl is-active ssh.socket && [ -z "$(ss -ltnH "sport = :22")" ] && nft list ruleset | grep -q "policy drop"'
prueba "y no se vuelve a abrir al reiniciar" bash -c '! systemctl is-enabled ssh.service && ! systemctl is-enabled ssh.socket'
orden() { # número, programa, clave
  python3 - "$1" "$2" "$W" "$(sha "$W/$2")" >"$T/orden.json" <<'PY'
import json,sys,time
n,p,w,s=sys.argv[1:]
print(json.dumps({"v":1,"num":int(n),"caduca":int(time.time())+3600,"programa":{"url":"http://127.0.0.1:8099/"+p,"sha256":s},"red":{"url":"","sha256":""}}))
PY
  rm -f "$T/firmada"; "$red" firmar-orden --clave "$T/$3" --nombre "$4" --orden "$T/orden.json" --salida "$T/firmada" && cp "$T/firmada" "$W/orden.json"; }
actual() { [ "$(sha /opt/red/actual/red)" = "$(sha "$W/$1")" ]; }
orden 1 red2 k1 K1
prueba "se actualiza con una orden firmada" espera 60 actual red2
orden 2 roto k1 K1; sleep 8
prueba "una versión que no arranca se cambia sola por la anterior" bash -c 'for i in $(seq 150); do grep -q "\"mala\":2" /opt/red/estado.json && exit 0; sleep 1; done; exit 1'
prueba "y el servicio vuelve a contestar" espera 60 curl -fsS http://127.0.0.1:8088/v1/salud
prueba "con la versión buena" actual red2
"$red" firmar-orden --crear "$T/intruso" >/dev/null; orden 9 red1 intruso K1; sleep 12
prueba "una orden con otra clave no hace nada" actual red2
prueba "las claves siguen siendo las mismas tras los cambios" sha256sum -c "$T/antes"
systemctl kill -s KILL red.service; prueba "si el programa muere, vuelve solo" espera 30 curl -fsS http://127.0.0.1:8088/v1/salud
systemd-analyze security red.service --no-pager | tail -1
journalctl -u red-cuidador --no-pager | grep -v "Started\|systemd" | tail -12
exit $mal
