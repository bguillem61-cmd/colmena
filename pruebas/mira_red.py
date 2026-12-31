#!/usr/bin/env python3
"""Mira una red en marcha desde un ordenador que no es nuestro, como quien llega con el red.json publicado: las puertas por su nombre y por su número, con sus certificados; la mesa de la carrera y sus pasos; y si el
programa encuentra solo esa carrera. No necesita claves ni tarjeta, y no cambia nada.

  mira_red.py ORDENES RED     ORDENES: dirección de orden.json, de donde sale el red.json publicado, o un red.json. RED: el programa
"""
import base64, json, pathlib, re, subprocess, sys, tempfile, time, urllib.request


def pide(u, plazo=15):
    with urllib.request.urlopen(urllib.request.Request(u, headers={"User-Agent": "mira/1"}), timeout=plazo) as r:
        return r.read()


mal = 0


def paso(que, ok, detalle=""):
    global mal
    mal += not ok
    print(f"  {'BIEN' if ok else 'MAL '}  {que}" + (f"\n        {detalle}" if detalle and not ok else ""), flush=True)


x = json.loads(pide(sys.argv[1]) if sys.argv[1].startswith("http") else pathlib.Path(sys.argv[1]).read_text())
if "cuerpo" in x:  # una orden firmada: dentro dice dónde está el red.json
    x = json.loads(pide(json.loads(base64.urlsafe_b64decode(x["cuerpo"] + "=="))["red"]["url"]))
semana = 7 * x["perfil"]["dia"]
print(f"Red {x['contratos']['liquidador']}, perfil {x['perfil']['nombre']}, una semana dura {semana} s, por enseñar {x['perfil'].get('ensenar')}")
for u in x["puertas"]:
    try:
        paso(f"{u} contesta y su certificado vale", pide(u + "/v1/salud") == b"ok")
    except OSError as e:
        paso(f"{u} contesta y su certificado vale", False, e)


def abierta():
    """La mesa que está en marcha, según las puertas. Entre una semana y la siguiente pasan unos minutos sin ninguna."""
    for u in x["puertas"]:
        try:
            for m in json.loads(pide(u + "/v1/mesas"))["mesas"]:
                return m, json.loads(pide(m + "/config"))
        except (OSError, ValueError):
            pass


fin, c = time.time() + 420, None
while time.time() < fin and not (c := abierta()):
    time.sleep(5)
paso("las puertas dicen dónde está la mesa de una carrera, y contesta", c)
if c:
    m, c = c
    a = c.get("ajustes", c)
    print(f"        {m}: " + json.dumps({k: v for k, v in {**c, **a}.items() if not isinstance(v, (dict, list)) and k not in ("clave",)}, ensure_ascii=False)[:1500])
    paso(f"cada paso dura {a.get('segundos')} s: caben varios en una semana de {semana} s", a.get("segundos") and a["segundos"] * 4 <= semana, json.dumps(c, ensure_ascii=False)[:900])
with tempfile.TemporaryDirectory() as d:
    f = pathlib.Path(d) / "red.json"
    f.write_text(json.dumps(x))
    p = subprocess.Popen([sys.argv[2], "mesa", "--si", "--red", f, "--datos", d + "/datos", "--url", "http://127.0.0.1:8099"], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    fin, dice = time.time() + 240, []
    import threading
    threading.Thread(target=lambda: dice.extend(iter(p.stdout.readline, "")), daemon=True).start()
    while time.time() < fin and p.poll() is None and not re.search(r"carrera [0-9a-f]{12}", "".join(dice)):
        time.sleep(1)
    time.sleep(5)
    p.terminate()
    print("        " + "        ".join(dice)[-2500:])
    paso("el programa, con ese red.json y nada más, encuentra la carrera", re.search(r"carrera [0-9a-f]{12}", "".join(dice)))
sys.exit(1 if mal else 0)
