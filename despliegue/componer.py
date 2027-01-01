#!/usr/bin/env python3
"""Junta en un solo red.json los contratos recién creados, los servidores y el modelo.

  componer.py --contratos salida-de-desplegar.json --servidores altas.json --manifiesto M --campana C [--salida red.json]

altas.json: {"a": {"url": "https://…", "ip": "1.2.3.4", "publicas": {…}}, …}. Los puestos se sirven en <url>/a1 … /a9.
"""
import argparse, hashlib, json, pathlib, re

p = argparse.ArgumentParser()
for o in ("contratos", "servidores", "manifiesto", "campana", "salida"):
    p.add_argument("--" + o, required=o != "salida")
p.add_argument("--rpc", action="append", default=[])
p.add_argument("--azar", default="drand")
p.add_argument("--empresa", action="append", default=[], help="cuentas de la empresa, que no ganan nada del 85 %%")
p.add_argument("--responsable", default="")
p.add_argument("--contacto", default="")
p.add_argument("--contestan", default="", help="servidores que contestan a personas, separados por comas")
p.add_argument("--reserva-contestan", default="[]", help="otros ordenadores de la empresa que podrán contestar cuando se enciendan («red contesta --clave»): JSON con nodo, clave_x y pais")
p.add_argument("--arbitros", default="", help="servidores con motor para repetir trabajos, o direcciones 0x… de otros árbitros («red arbitro»), separados por comas")
p.add_argument("--admitidas", default="", help="prueba cerrada: únicas cuentas que pueden apuntar ordenadores, separadas por comas")
p.add_argument("--meta-ensenar", type=int, default=0, help="prueba cerrada: fichas que hay que enseñar en una semana para que se reparta toda su parte. 0 = no se paga por enseñar y nadie abre carreras")
p.add_argument("--dominio", default="", help="dominio propio: el servidor «a» pasa a llamarse a.<dominio>")
a = p.parse_args()

red = json.loads(pathlib.Path(a.contratos).read_text())
serv = json.loads(pathlib.Path(a.servidores).read_text())
sha = lambda f: hashlib.sha256(pathlib.Path(f).read_bytes()).hexdigest()
lista = lambda s: [x.strip() for x in s.split(",") if x.strip()]
perfil = red["perfil"]["nombre"]

if perfil in ("ensayo-publico", "definitivo"):
    # Quien pregunta tiene que saber quién responde de sus datos y a quién escribir. Lo pide la ley.
    if not a.responsable.strip() or not a.contacto.strip():
        raise SystemExit("una red pública necesita «responsable» (el nombre legal de quien la lleva) y «contacto» (un correo) en servidores.json")
    if "[" in a.responsable + a.contacto:
        raise SystemExit("«responsable» o «contacto» todavía tienen un hueco entre corchetes")
    if a.admitidas:
        raise SystemExit("en una red pública entra cualquiera: quita la lista de cuentas admitidas")
elif perfil == "ensayo-cerrado" and not lista(a.admitidas) and any(r.startswith("https://") for r in a.rpc or red["rpc"]):
    # (con una cadena de este mismo ordenador no hace falta: no entra nadie)
    raise SystemExit("una prueba cerrada necesita la lista de cuentas que pueden entrar («cuentas_admitidas» en servidores.json)")
for x in lista(a.admitidas):
    if not re.fullmatch(r"0x[0-9a-fA-F]{40}", x):
        raise SystemExit(f"en la lista de cuentas admitidas hay algo que no es una cuenta: {x}")
reserva = json.loads(a.reserva_contestan)
for x in reserva:
    if not re.fullmatch(r"0x[0-9a-fA-F]{40}", x.get("nodo", "")) or not re.fullmatch(r"[A-Za-z0-9_-]{43}", x.get("clave_x", "")):
        raise SystemExit(f"en «contestadores_de_reserva» hay algo que no es la parte pública de un ordenador: {x}")
if len({x["nodo"].lower() for x in reserva}) != len(reserva):
    raise SystemExit("hay un ordenador repetido en «contestadores_de_reserva»")
if a.dominio:
    for i, s in serv.items():
        s["url"] = f"https://{i}.{a.dominio}"

# Aquí van los nueve primeros titulares, que son para siempre los del contrato. Un servidor puede llevar una silla con otra llave, porque
# ya la ha relevado o porque la va a relevar: los programas lo saben por la cadena, y dónde está lo anuncia él.
antes = [x["dir"].lower() for x in red.get("puestos") or [] if x]
puestos, nuevas = [None] * 9, set()
for i, s in serv.items():
    for n, d in s["publicas"]["puestos"].items():
        n = int(n)
        if antes and d.lower() != antes[n]:
            nuevas.add((n, d.lower()))
        elif puestos[n]:
            raise SystemExit(f"la silla {n} está en dos servidores")
        else:
            puestos[n] = {"dir": d.lower(), "url": f"{s['url'].rstrip('/')}/a{n + 1}"}
for n, _ in nuevas:
    puestos[n] = puestos[n] or {"dir": antes[n], "url": ""}
if None in puestos:
    raise SystemExit("faltan sillas: " + ", ".join(str(i) for i, x in enumerate(puestos) if not x))

red.update({
    "v": 1,
    "puestos": puestos,
    # Cada puerta sale también con su dirección numérica, que tiene su propio certificado: si falla el servicio de nombres se
    # llega igual. Un puesto solo puede tener una dirección; a esos los programas llegan sin preguntar el nombre a nadie.
    "puertas": [s["url"].rstrip("/") for s in serv.values()] + [f"https://{s['ip']}" for s in serv.values() if s.get("ip")],
    "contestadores": [{"nodo": serv[i]["publicas"]["nodo"].lower(), "clave_x": serv[i]["publicas"]["clave_x"], "responsable": a.responsable,
                       "contacto": a.contacto, "pais": serv[i].get("pais", "")} for i in lista(a.contestan)]
    # Los de reserva van en la lista desde el principio: así se añaden manos a la web sin publicar otra versión. Apagados, nadie les pregunta.
    + [{"nodo": x["nodo"].lower(), "clave_x": x["clave_x"], "responsable": a.responsable, "contacto": a.contacto, "pais": x.get("pais", "")} for x in reserva],
    "arbitros": [(i if i.startswith("0x") else serv[i]["publicas"]["arbitro"]).lower() for i in lista(a.arbitros)],
    # Con las llaves de sus puestos, las de ahora y las nuevas: si faltaran, la página diría que los ocupa otra gente.
    "cuentas_empresa": sorted({x.lower() for x in a.empresa} | {s["publicas"][k].lower() for s in serv.values() for k in ("servicio", "nodo", "puerta", "arbitro")} | {p["dir"] for p in puestos} | {d for _, d in nuevas} | {x["nodo"].lower() for x in reserva}),
    "manifiesto": sha(a.manifiesto),
    "campana": sha(a.campana),
    "azar": a.azar,
})
if a.meta_ensenar:
    if perfil != "ensayo-cerrado":
        raise SystemExit("--meta-ensenar es solo para una prueba cerrada: en las demás redes lo de enseñar va en su perfil")
    # Lo mismo que la definitiva (interno/perfil, deSerie), con una meta a la que llegan unos pocos ordenadores.
    x = json.loads((pathlib.Path(__file__).resolve().parent.parent / "mejora/datos/grande/receta.json").read_text())
    red["perfil"]["ensenar"] = {"parte": 700, "meta": a.meta_ensenar, "receta": x["receta"], "vocabulario": x["vocabulario"]}
if a.rpc:
    red["rpc"] = a.rpc
if a.admitidas:
    red["cuentas_admitidas"] = sorted({x.lower() for x in lista(a.admitidas)})
t = json.dumps(red, indent=1, ensure_ascii=False) + "\n"
if a.salida:
    pathlib.Path(a.salida).write_text(t)
else:
    print(t, end="")
