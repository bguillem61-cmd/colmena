"""La orden de arranque de una máquina alquilada, y lo poco que hace falta antes de tener nada instalado. Solo biblioteca estándar.

    python -m enjambre.orden --ver                                                       el guion de arranque, para leerlo
    python -m enjambre.orden --papel mesa --nombre a1 --paquete URL --sha SHA --datos URL --datos-sha SHA --hasta 2026-12-30T01:30 \\
        --ajustes "--azar <64 hex> --minutos 45"                                         escribe un JSON con la orden y las variables
    python -m enjambre.orden --papel equipo --nombre a2 --mesa http://IP:PUERTO …         otra máquina que se une: baja el código de la mesa
    python -m enjambre.orden --papel orden --nombre t1 … --ajustes 'python3 -m abierto.carrera base --semilla 1 --salida $SALIDA/base'
    python -m enjambre.orden --papel grande --nombre g1 --paquete URL --sha SHA|FICHERO --hasta +120 --mandos DUEÑO/REPOSITORIO --ajustes @lista.json --salida g1.json
                                                                                         una con el modelo grande, en la imagen de vLLM (arranque_grande.sh). La lista:
                                                                                         [{"nombre": "puerta1", "orden": "python3 -m enjambre.puerta1 …", "minutos": 90}, …]

Lo primero que hace la máquina, antes que nada, es poner en marcha el reloj que la borra a la hora fijada. Después consigue el
código y los datos, comprueba su sha256 y llama a `arranque.sh`. Sin `--paquete` o sin `--datos`, espera a que se los suban.
"""

from __future__ import annotations

import argparse
import base64
import datetime
import hashlib
import json
import os
import re
import subprocess
import sys
import tarfile
import time
import urllib.request
import zlib
from pathlib import Path

VAST = "https://console.vast.ai/api/v0/instances/"
MAXIMO = 4000  # letras que admite la orden de arranque
IMAGEN_GRANDE = "vllm/vllm-openai:v0.35.0-x86_64"  # 10,0 GB comprimida, Python 3.14 y CUDA 13.2: pide un controlador 595 o más nuevo. Con «-zstd» detrás son 7,9 GB

# Va entero dentro de la orden: la máquina todavía no tiene nada. Consigue cada .tgz, comprueba su sha256 y lo abre en /w. Si no se dice de
# dónde bajarlo, abre su puerto y espera a que se lo suban (`recoger.py --subir`), firmado con la invitación de la carrera.
BAJAR = """import hashlib,hmac,io,os,tarfile,time,http.server as s,urllib.request as u
e=os.environ;S=lambda b:hashlib.sha256(b).hexdigest();F={e[n+"_SHA"]:n for n in("PAQUETE","DATOS")if e.get(n+"_SHA")}
def abrir(b,n):
 tarfile.open(fileobj=io.BytesIO(b)).extractall("/w",filter="data");open("/w/"+n+".tgz","wb").write(b);del F[S(b)];print(n,len(b),"bytes, comprobado",flush=True)
for h,n in list(F.items()):
 for i in range(8 if e.get(n)else 0):
  try:
   b=u.urlopen(e[n],timeout=120).read();assert S(b)==h,"sha256 distinto"
   abrir(b,n);break
  except Exception as x:print(n,"intento",i,x,flush=True);time.sleep(5*i+2)
class V(s.BaseHTTPRequestHandler):
 timeout=60
 def log_message(*_):0
 def do_POST(v):
  h=v.headers.get("X-Sha","");b=v.rfile.read(min(int(v.headers["Content-Length"]),1<<28));c=403
  if hmac.compare_digest(hmac.new(e["ENJAMBRE_INVITACION"].encode(),b"subir"+h.encode(),"sha256").hexdigest(),v.headers.get("X-Firma","")):
   c=409
   if h in F and S(b)==h:abrir(b,F[h]);c=200
  v.send_response(c);v.send_header("Content-Length","0");v.send_header("Connection","close");v.end_headers();v.close_connection=True
if F:
 p=e.get("PUERTO","8080");w=s.HTTPServer(("",int(p)),V);w.timeout=5
 print("ESPERO",*F.values(),"en http://%s:%s"%(e.get("PUBLIC_IPADDR"),e.get("VAST_TCP_PORT_"+p,p)),flush=True)
 while F:w.handle_request()
 w.server_close()"""
BORRAR = """import os,urllib.request as u
e=os.environ
print("borrando:",u.urlopen(u.Request("%s"+e["CONTAINER_ID"]+"/",method="DELETE",headers={"Authorization":"Bearer "+e["CONTAINER_API_KEY"]}),timeout=30).read(),flush=True)""" % VAST


# Las variables con espacios o signos van juntas en CONF, comprimidas y en letras que ninguna consola puede estropear por el camino.
ABRIR = """import base64,json,os,shlex,zlib
c=os.environ.get("CONF","")
for k,v in json.loads(zlib.decompress(base64.urlsafe_b64decode(c+"="*(-len(c)%4)))if c else"{}").items():print("export %s=%s"%(k,shlex.quote(v)))"""


def guion(raiz="/w") -> str:
    """Lo que ejecuta la máquina, para poder leerlo. `orden` es lo mismo, preparado para viajar.

    Las dos primeras líneas son por si no es el programa principal de la máquina, sino algo que esta lanza al encenderse (`onstart`): así lo que
    escribe sale también en su registro, que es lo único que se ve desde fuera.
    """
    o = f"""R=${{REGISTRO:-/proc/1/fd/1}}
[ -z "$CONTAINER_ID" -o "$R" -ef /proc/self/fd/1 ]||exec > >(tee -a "$R") 2>&1
export B='{BORRAR}'
(while [ $(date +%s) -lt $HASTA ];do sleep 5;done;echo "LLEGA LA HORA";while :;do python3 -c "$B";sleep 20;done)&
eval "$(python3 -c '{ABRIR}')"
mkdir -p /w;echo "arranca $NOMBRE $(date -u +%T)"
python3 - <<'F' && exec bash /w/mejora/enjambre/arranque.sh
{BAJAR}
F
echo "FALLA: sin código no hay nada que hacer. Se borra";while :;do python3 -c "$B";sleep 20;done"""
    return o.replace("/w", raiz)


def orden(raiz="/w") -> str:
    """El guion en base64: sin comillas ni renglones, para que llegue igual lo pase quien lo pase."""
    f = raiz.rstrip("/") + "-orden.sh"
    return f"echo {base64.b64encode(guion(raiz).encode()).decode()}|base64 -d>{f};bash {f}"


def cuando(t: str) -> int:
    """Hora UTC (2026-12-30T01:30) o minutos desde ahora (+90)."""
    if t.startswith("+"):
        return int(time.time() + 60 * float(t[1:]))
    return int(datetime.datetime.fromisoformat(t).replace(tzinfo=datetime.UTC).timestamp())


def variables(a) -> dict:
    v = {"PAPEL": a.papel, "PAQUETE_SHA": a.sha, "AJUSTES": a.ajustes,
         "PAQUETE": a.paquete or (a.mesa.rstrip("/") + "/PAQUETE.tgz" if a.mesa else ""), "DATOS_SHA": a.datos_sha, "DATOS": a.datos, "MESA": a.mesa,
         "DESPUES": a.despues, "EXTRA": a.extra, "SIN_MODELO": "1" if a.sin_modelo else ""}
    v |= {x.upper(): getattr(a, x, "") for x in ("pesos_de", "requisitos", "mandos", "red_minima")}  # solo para las grandes
    conf = base64.urlsafe_b64encode(zlib.compress(json.dumps({k: x for k, x in v.items() if x}).encode(), 9)).decode().rstrip("=")
    return {"NOMBRE": a.nombre, "HASTA": str(cuando(a.hasta)), "CONF": conf}


def borrar() -> None:
    exec(BORRAR)  # noqa: S102 - el mismo texto que lleva la orden de arranque


def bajar_modelo(destino: Path, man: dict) -> None:
    """De la primera fuente del manifiesto que dé el fichero exacto."""
    m = man["modelo"]
    for f in m["fuentes"] * 2:
        t, q = time.time(), urllib.request.Request(f, headers={"User-Agent": "enjambre/1"})
        try:
            if x := re.fullmatch(r"https://registry-1\.docker\.io/v2/(.+)/blobs/.+", f):
                permiso = f"https://auth.docker.io/token?service=registry.docker.io&scope=repository:{x[1]}:pull"
                # Sin repetirlo en el sitio al que desvía, que ya lleva su propio permiso en la dirección.
                q.add_unredirected_header("Authorization", "Bearer " + json.load(urllib.request.urlopen(permiso, timeout=30))["token"])
            h, n = hashlib.sha256(), 0
            with urllib.request.urlopen(q, timeout=60) as r, open(destino, "wb") as s:
                while b := r.read(1 << 22):
                    s.write(b)
                    h.update(b)
                    n += len(b)
            if h.hexdigest() == m["sha256"]:
                return print(f"modelo: {n / 1e9:.2f} GB en {time.time() - t:.0f} s de {f.split('/')[2]}", flush=True)
            print("el fichero que ha llegado no es el del manifiesto:", f, flush=True)
        except OSError as e:
            print("no se puede bajar de", f.split("/")[2], e, flush=True)
    raise SystemExit("ninguna fuente da el modelo")


def repasar(ajustes: str, paquete="") -> None:
    """La lista de una máquina grande, antes de pagarla: que se entienda, que bash la lea y que cada programa y cada fichero de los nuestros vaya en el paquete."""
    if paquete:
        with tarfile.open(paquete) as t:
            hay = set(t.getnames())
    else:
        from .paquete import solo_codigo
        hay = set(solo_codigo())
    l = json.loads(ajustes)
    if not l or len({x["nombre"] for x in l}) != len(l) or not all(re.fullmatch(r"[A-Za-z0-9_.-]+", x["nombre"]) for x in l):
        raise SystemExit("cada orden de la lista necesita un nombre distinto, de letras y cifras")
    for x in l:
        if (r := subprocess.run(["bash", "-n"], input=x["orden"], text=True, capture_output=True)).returncode:
            raise SystemExit(f"{x['nombre']}: bash no la entiende: {r.stderr.strip()}")
        nuestros = {n.split("/")[1] for n in hay if n.count("/") > 1}
        piden = ["mejora/" + m.replace(".", "/") + ".py" for m in re.findall(r"python3? (?:-[a-zA-Z]+ )*-m ([\w.]+)", x["orden"]) if m.split(".")[0] in nuestros]
        if faltan := [f for f in piden + re.findall(r"/w/(mejora/[\w./-]+)", x["orden"]) if f not in hay and not any(h.startswith(f.rstrip("/") + "/") for h in hay)]:
            raise SystemExit(f"{x['nombre']}: en el paquete no está {', '.join(faltan)}")


def fichero(a) -> str:
    """El JSON que se le da a quien alquila: la orden (onstart), las variables (env) y, si no es la de siempre, la imagen. La 8080 es la ventana; la 8090, la mesa de una grande."""
    o = orden()
    if len(o) > MAXIMO:
        raise SystemExit("la orden es demasiado larga")
    imagen = getattr(a, "imagen", "") or (IMAGEN_GRANDE if a.papel == "grande" else "")
    return json.dumps({"onstart": o, "env": variables(a) | {f"-p {p}:{p}": "1" for p in ((8080, 8090) if a.papel == "grande" else (8080,))}} | ({"imagen": imagen} if imagen else {}),
                      ensure_ascii=False, indent=1) + "\n"


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--papel", choices=["mesa", "equipo", "orden", "grande"])
    for x, h in (("--nombre", "solo letras y cifras"), ("--sha", "sha256 del paquete, o el propio fichero, para sacarlo de él"), ("--paquete", "de dónde bajarlo; si falta, de la mesa, o se espera a que lo suban"),
                 ("--datos-sha", "sha256 de los datos"), ("--datos", "de dónde bajarlos; si falta, se espera a que los suban"), ("--hasta", "hora UTC, o +minutos"), ("--mesa", "")):
        p.add_argument(x, default="", help=h)
    p.add_argument("--ajustes", default="", help="con --papel grande, una lista en JSON; @FICHERO la lee de ahí")
    p.add_argument("--despues", default="", help="con --papel mesa, otra orden para cuando el añadido está cerrado; $COPIA es su carpeta, $CARRERA la de la mesa y $DATOS la de los datos")
    p.add_argument("--extra", default="", help="opciones para el equipo, por ejemplo --filas 96")
    p.add_argument("--sin-modelo", action="store_true", help="con --papel orden: no baja el modelo ni instala nada; vale para otras imágenes")
    p.add_argument("--imagen", default="", help=f"con --papel grande, si no se dice, {IMAGEN_GRANDE}")
    p.add_argument("--pesos-de", default="", help="con --papel grande: listas de enjambre/pesos-NOMBRE.json, separadas por comas; si no se dice, qwen36-fp8")
    p.add_argument("--requisitos", default="", help="con --papel grande: otro fichero para pip, o «ninguno»")
    p.add_argument("--red-minima", default="", help="con --papel grande: Mb/s al bajar los pesos; si no se dice, 150")
    p.add_argument("--mandos", default="", metavar="DUEÑO/REPOSITORIO", help="con --papel grande: dónde mira si tiene un mando (mandos.py)")
    p.add_argument("--salida", type=Path, help="fichero JSON con la orden (onstart) y las variables (env)")
    p.add_argument("--ver", action="store_true", help="enseña el guion de arranque")
    p.add_argument("--borrar", action="store_true", help="dentro de una máquina alquilada: que se borre a sí misma")
    p.add_argument("--bajar-modelo", type=Path)
    p.add_argument("--manifiesto")
    a = p.parse_args()
    if a.ver:
        return print(guion())
    if a.borrar:
        return borrar()
    if a.bajar_modelo:
        return bajar_modelo(a.bajar_modelo, json.loads(Path(a.manifiesto).read_text(encoding="utf-8")))
    a.ajustes = Path(a.ajustes[1:]).read_text(encoding="utf-8") if a.ajustes.startswith("@") else a.ajustes
    local, a.sha = (a.sha, hashlib.sha256(Path(a.sha).read_bytes()).hexdigest()) if Path(a.sha).is_file() else ("", a.sha)
    if not (a.papel and a.nombre and a.sha and a.hasta) or (a.papel == "equipo") != bool(a.mesa) or a.datos and not a.datos_sha:
        p.error("faltan datos")
    if not a.nombre.isalnum():
        p.error("el nombre, solo con letras y cifras")
    if a.papel == "grande":
        repasar(a.ajustes, local)
        if faltan := [x for x in filter(None, a.pesos_de.split(",")) if x != "ninguno" and not Path(__file__).with_name(f"pesos-{x}.json").exists()]:
            p.error(f"no hay lista de pesos para {', '.join(faltan)}")
        if not a.mandos:
            print("Sin --mandos no se le podrá mandar nada cuando esté encendida.", file=sys.stderr)
    if a.salida:
        a.salida.write_text(fichero(a), encoding="utf-8")
    else:
        print(fichero(a), end="")
    print("Falta poner en las variables ENJAMBRE_INVITACION: la misma en todas las máquinas de la carrera, y secreta.", file=sys.stderr)


if __name__ == "__main__":
    if "CONTAINER_ID" in os.environ or len(sys.argv) > 1:
        main()
