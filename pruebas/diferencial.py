#!/usr/bin/env python3
"""Compara los dos calculadores con épocas inventadas llenas de casos raros. Deben dar el mismo texto.

  diferencial.py [cuántas] [primera semilla]
  diferencial.py carreras [cuántas] [primera semilla]     lo que enseñó cada cuenta, contado desde los registros de carreras inventadas
  diferencial.py seguidas [redes] [primera semilla] [semanas]     muchas semanas seguidas de una red: quién enseñaba ya sale de las cuentas de las de antes
  diferencial.py turnos [cuántas] [primera semilla]     semanas con varias carreras: de qué semana es cada una, y cuál vale si no hay nota
"""
import contextlib, functools, io, json, pathlib, re, shutil, subprocess, sys, tempfile, urllib.error

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path.insert(0, str(RAIZ / "pruebas"))
import contable2 as c2  # noqa: E402


try:  # solo para ir más rápido: el segundo calculador no necesita nada de esto
    import coincurve
    from Crypto.Hash import keccak as _k

    lento = c2.quien
    c2.keccak = lambda b: _k.new(digest_bits=256, data=bytes(b)).digest()

    def quien(texto, firma):
        b = bytes.fromhex(firma[2:])
        m = texto.encode()
        h = c2.keccak(b"\x19Ethereum Signed Message:\n" + str(len(m)).encode() + m)
        r = coincurve.PublicKey.from_signature_and_message(b[:64] + bytes([b[64] - 27]), h, hasher=None).format(compressed=False)
        return "0x" + c2.keccak(r[1:])[12:].hex()

    c2.quien = quien
except ImportError:
    pass


def carreras(n, base):
    """De cada carrera inventada, las mismas unidades, la misma receta y los mismos ficheros necesarios; o se niegan los dos."""
    sys.path.insert(0, str(RAIZ / "mejora"))
    from premios import semana as s
    s.c2.quien, s.c2.keccak = c2.quien, c2.keccak
    d = pathlib.Path(tempfile.mkdtemp(prefix="carreras-"))
    p = subprocess.Popen(["go", "run", "./pruebas/diferencial", str(n), str(base), str(d)], cwd=RAIZ, stdout=subprocess.PIPE)
    mal, pasan, cobran, fichas, niegan = 0, {}, 0, 0, 0
    for l in p.stdout:
        k = json.loads(l)
        c = pathlib.Path(k["carpeta"])
        try:
            conf, es = s.cadena(c, k["ultimo"])
            suyos = {x["nombre"].removesuffix(".sobre") + ".json" for e in es if k["desde"] <= e["ms"] < k["hasta"] for x in e["aportes"] + e["esperan"]}
            r = {"receta": conf["receta"], "abrio": es[0]["quien"] if es and es[0]["paso"] else "", "escritos": sorted(suyos), "sin_tocar": sorted(s.sin_tocar(conf, es)),
                 "unidades": s.ensenado(c, k["ultimo"], k["desde"], k["hasta"], k["malas"], lambda x: x in k["no_cobran"])}
        except (ValueError, OSError) as e:
            r = {"error": str(e)}
        igual = bool(k["error"]) if "error" in r else not k["error"] and all(r[x] == k[x] for x in r)
        for x in k["pasa"]:
            pasan[x] = pasan.get(x, 0) + 1
        cobran, fichas, niegan = cobran + len(k["unidades"]), fichas + sum(k["unidades"].values()), niegan + bool(k["error"])
        if not igual:
            mal += 1
            if mal <= 3:
                print("DISTINTO", k["carpeta"], "\n  programa:", {x: k[x] for x in ("error", "unidades", "receta", "abrio")}, "\n  segundo :", r)
        else:
            shutil.rmtree(c, ignore_errors=True)
    if p.wait():
        sys.exit("el generador ha fallado")
    if not mal:
        shutil.rmtree(d, ignore_errors=True)
    print(f"{n - mal} de {n} carreras idénticas: {cobran} cuentas cobran {fichas} unidades; en {niegan} se niegan los dos. Pasan por: {'; '.join(f'{k}, {v}' for k, v in sorted(pasan.items()))}.")
    sys.exit(1 if mal else 0)


def seguidas(redes, base, cuantas):
    """De cada semana, la misma historia de enseñar, lo mismo ya pagado y las mismas cuentas; o los dos dicen que no se sabe. El segundo programa solo tiene las cuentas de las semanas de antes, como quien se las pide a un puesto."""
    p = subprocess.Popen(["go", "run", "./pruebas/diferencial", str(redes), str(base), str(cuantas), "seguidas"], cwd=RAIZ, stdout=subprocess.PIPE)
    mal, n, de, vistas, cobran, no_se, sin_nadie, sin_pagar, sin_nota, vuelven, por_ella, textos, raices, estaba = 0, 0, None, {}, 0, [0, 0], 0, 0, 0, 0, 0, {}, {}, {}

    def bajar(u):
        if (k := int(u.split("/")[-2])) not in textos:
            raise urllib.error.HTTPError(u, 404, "", {}, None)
        return textos[k].encode()

    def o_nada(f, *x):
        """Lo que da, o None si dice que no se puede saber."""
        try:
            with contextlib.redirect_stdout(io.StringIO()):
                return f(*x)
        except SystemExit:
            return None
    c2.bajar, c2.raiz_de, cad = bajar, functools.cache(c2.raiz_de), type("Cad", (), {"raiz": lambda _, k: raices.get(k)})()
    for l in p.stdout:
        k = json.loads(l)
        if k["semilla"] != de:
            de, textos, raices, estaba = k["semilla"], {}, {}, {}
        n, e, en = n + 1, k["epoca"], k["ensenanza"]
        h, ya = o_nada(c2.historia_de_ensenar, cad, "http://puesto", e), o_nada(c2.ya_pagado, cad, "http://puesto", e, lambda _: "")
        quiero = (*(k["historia_e"] or (None, 0, {})),) if k["se_sabe"] else None, k["ya"]
        cu = c2.Cuentas(k["red"], k["manifiesto"], k["campana"], [], None, [])
        r = cu.informe(e, int(k["presupuesto"]), 0, ensenanza=en | ({"historia_e": h, "ya_pagado": ya} if h and ya is not None else {}))
        if (h, ya) != quiero or r["texto"] != k["resumen"] or r["raiz"] != k["raiz"]:
            mal += 1
            if mal <= 3:
                print("DISTINTA", de, e, "\n  programa:", *quiero, "\n  segundo :", h, ya, *(f"\n    {a}\n    {b}" for a, b in zip(k["resumen"].splitlines(), r["texto"].splitlines()) if a != b))
        no_se = [no_se[0] + (h is None), no_se[1] + (ya is None)]
        if h:
            vistas[h[1]] = vistas.get(h[1], 0) + 1
            vuelven += sum(c in estaba and estaba[c] < e - 8 for c in en["unidades"])
        estaba |= {c: e for c in en["unidades"]}
        cobran, por_ella = cobran + ("\na " in k["resumen"]), por_ella + ("\na " in k["resumen"] and "\ne " not in k["resumen"])
        sin_nadie, sin_pagar = sin_nadie + (not en["unidades"]), sin_pagar + (not k["pagada"])
        sin_nota += bool(k["pagada"] and en["unidades"] and not en["nota"] and not re.search(r"(?m)^n .* 0 [1-9-]$", k["resumen"]))
        if k["pagada"]:
            raices[e] = k["raiz"]
            if not k["perdida"]:
                textos[e] = k["resumen"]
    if p.wait():
        sys.exit("el generador ha fallado")
    print(f"{n - mal} de {n} semanas idénticas, en {redes} redes inventadas. Con historia de cuántas semanas: {'; '.join(f'{a}: {b}' for a, b in sorted(vistas.items()))}. Porque nadie tiene unas cuentas, sin saberla: {no_se[0]}; sin saber lo ya pagado: {no_se[1]}. "
          f"Cobra una aspirante: {cobran}, y en {por_ella} nadie enseñó a la de la red. Semanas en que nadie le enseñó: {sin_nadie}; sin pagar: {sin_pagar}; pagadas sin nota, que no dan historia: {sin_nota}. Veces que vuelve una cuenta que faltaba más de ocho semanas: {vuelven}.")
    sys.exit(1 if mal else 0)


def turnos(n, base):
    """De cada semana con varias carreras, el mismo orden de los puestos, las mismas carreras de esa semana y en el mismo orden."""
    sys.path.insert(0, str(RAIZ / "mejora"))
    from premios import semana as s
    p = subprocess.Popen(["go", "run", "./pruebas/diferencial", str(n), str(base), "turnos"], cwd=RAIZ, stdout=subprocess.PIPE)
    mal, cuantas, cortas, del_mismo, ajenas, tomadas, se_fue = 0, {}, 0, 0, 0, 0, 0
    for l in p.stdout:
        k = json.loads(l)
        red, e, dia = k["red"], k["epoca"], k["red"]["perfil"]["dia"]
        desde = 1000 * (red["contratos"]["genesis"] + 7 * dia * e)
        hasta, sitios = desde + 7000 * dia, s.orden_de_la_semana(bytes.fromhex(k["azar"]))
        # De una hora que no cabe en los números del programa dice que no es de ninguna semana; aquí sale una que no llegará nunca.
        semanas = {c["id"]: w if (w := s.semana_de(red, c["desde"])) is None or w < 2**32 else None for c in k["carreras"]}
        va = {c["id"]: s.turno({"id": c["id"], "relevo": {"desde": c["desde"]}}, [{"paso": True, "ms": x} for x in c["pasos"]], sitios[c["puesto"]], hasta, dia, c["pocos"], c["fue"])
              for c in k["carreras"] if semanas[c["id"]] == e and any(desde <= x < hasta for x in c["pasos"])}
        orden = sorted(va, key=va.get)
        if (s.ronda_del_orden(red, e), sitios, semanas, orden) != (k["ronda"], k["sitios"], k["semanas"], k["orden"]):
            mal += 1
            if mal <= 3:
                print("DISTINTA", k["red"]["contratos"]["genesis"], e, "\n  programa:", k["sitios"], k["semanas"], k["orden"], "\n  segundo :", sitios, semanas, orden)
        cuantas[len(orden)] = cuantas.get(len(orden), 0) + 1
        cortas += len(orden) > 1 and va[orden[0]][0]
        del_mismo += len(orden) > 1 and len({c["puesto"] for c in k["carreras"] if c["id"] in orden[:2]}) == 1
        ajenas += sum(w != e for w in semanas.values())
        tomadas += sum(c["pocos"] > 0 and c["id"] in va for c in k["carreras"])
        se_fue += len(orden) > 1 and len({(c["puesto"], c["fue"]) for c in k["carreras"] if c["id"] in orden[:2]}) == 2 > len({c["puesto"] for c in k["carreras"] if c["id"] in orden[:2]})
    if p.wait():
        sys.exit("el generador ha fallado")
    print(f"{n - mal} de {n} semanas iguales. Carreras de la semana: {'; '.join(f'{a}: {b}' for a, b in sorted(cuantas.items()))}. Con varias, en {cortas} ninguna duró un DIA y en {del_mismo} las dos primeras son del mismo puesto. "
          f"Entre dos del mismo, en {se_fue} una era de quien ya no lo tenía. Carreras que tomó otra mesa sin la gente: {tomadas}. Carreras que no eran de esa semana: {ajenas}.")
    sys.exit(1 if mal else 0)


def main():
    if sys.argv[1:2] == ["turnos"]:
        return turnos(*(int(x) for x in [*sys.argv[2:4], *["6000", "1"][len(sys.argv) - 2:]]))
    if sys.argv[1:2] == ["seguidas"]:
        return seguidas(*(int(x) for x in [*sys.argv[2:5], *["10", "1", "160"][len(sys.argv) - 2:]]))
    if sys.argv[1:2] == ["carreras"]:
        return carreras(*(int(x) for x in [*sys.argv[2:4], *["200", "1"][len(sys.argv) - 2:]]))
    n, base = int(sys.argv[1]) if len(sys.argv) > 1 else 200, int(sys.argv[2]) if len(sys.argv) > 2 else 1
    p = subprocess.Popen(["go", "run", "./pruebas/diferencial", str(n), str(base)], cwd=RAIZ, stdout=subprocess.PIPE)
    mal, filas, repasos, ceros, pagan, cambian, ajenos, historias, dobles, estados, clases, cambios, aulas, abren, ambas, nacen, ellas, ya = 0, 0, 0, 0, 0, 0, 0, 0, 0, {}, {}, {}, {}, {}, 0, 0, 0, 0
    for l in p.stdout:
        k = json.loads(l)
        cu = c2.Cuentas(k["red"], k["manifiesto"], k["campana"], k["banco"], lambda ro, a=k["azar"]: bytes.fromhex(a[str(ro)]), [(o["t"], o["s"], o["acuses"]) for o in k["objetos"]],
                        [(x["silla"], x["desde"], x["quien"]) for x in k["sillas"]],
                        [(v["desde"], [c2.Trabajo(w["manifiesto"], w["campana"], w["banco"], w["factor_mil"], w["sha_campana"], w["sha_manifiesto"]) for w in v["trabajos"]]) for v in k["siguen"] or ()])
        # Con cuántas vigencias se ha cobrado algo en la época, y en cuántas de ellas por dos trabajos a la vez.
        con = {}
        for i, (_, c) in cu.recibos.items():
            if w := cu.trabajo(c):
                con.setdefault(id(cu.trabajos(c["turno"])), set()).add(w.campana) if f"r {i} " in k["resumen"] and not any(x.startswith(f"r {i} ") and x.endswith(" 0") for x in k["resumen"].splitlines()) else None
        cambios[len(con)] = cambios.get(len(con), 0) + 1
        dobles += any(len(x) > 1 for x in con.values())
        cambian += len(k["sillas"]) - 9
        ajenos += k["no_valen"]
        if (x := k["ensenanza"]) and (y := x.get("abrio")):
            silla = cu.silla(y["quien"], y["ms"] // 1000)
            x["puesto"] = None if silla is None else silla + 1
            abren[x["puesto"] or "ninguno"] = abren.get(x["puesto"] or "ninguno", 0) + 1
        r = cu.informe(k["epoca"], int(k["presupuesto"]), k["u_anterior"], *({c: int(v) for c, v in k[x].items()} for x in ("cargado", "gastado")), k["historia"] | ({"ref": "h"} if k["historia"]["inicial"] else {}), k["abierta"], k["ensenanza"])
        historias += bool(k["historia"]["puntos"])
        ellas += "\na " in k["resumen"]
        ya += bool((k["ensenanza"] or {}).get("ya_pagado"))
        nacen += k["historia"]["inicial"]
        for x, v in cu.cuantos.items():
            estados[x] = estados.get(x, 0) + v
        t = k["resumen"].splitlines()
        filas += sum(x[:2] == "r " for x in t)
        ceros += sum(x[:2] == "r " and x.endswith(" 0") for x in t)
        repasos += sum(x[0] == "d" for x in t)
        vales = any(o["t"] == "vale" for o in k["objetos"])
        clase = ("ya no queda nada por crear" if k["presupuesto"] == "0" else "nadie trabajó" if not any(x[:2] == "r " for x in t)
                 else "no cobra nadie" + ", con vales" * vales if k["motivo"] else ("abierta" if k["abierta"] else "cerrada") + (" y con gasto" if " uso=0 " not in t[0] else ""))
        clases[clase] = clases.get(clase, 0) + 1
        aula = next((x.split() for x in t if x[:2] == "n "), None)
        como = ("sin parte de enseñar" if not aula else "sin carrera" if aula[1] == "-" else "enseñar no paga" if aula[6] == "0" else
                "enseñar paga" + (" y lo demás no" if not any(x[:2] == "p " and x.split()[2] != "0" for x in t) else " junto a lo demás"))
        aulas[como] = aulas.get(como, 0) + 1
        ambas += sum(x[:2] == "p " and x.split()[2] != "0" and f"\ne {x.split()[1]} " in k["resumen"] for x in t) if como.startswith("enseñar paga") else 0
        pagan += sum(x[0] == "c" for x in t)
        if r["texto"] != k["resumen"] or r["raiz"] != k["raiz"]:
            mal += 1
            if mal <= 3:
                print("DISTINTO", k["semilla"])
                for a, b in zip(k["resumen"].splitlines() + ["-"] * 9, r["texto"].splitlines() + ["-"] * 9):
                    if a != b:
                        print("  programa :", a, "\n  segundo  :", b, *(f"\n             para el segundo, {x[:8]}… está {cu.estados[x]}" for x in {*a.split()[1:2], *b.split()[1:2]} if x in cu.estados))
                        break
    if p.wait():
        sys.exit("el generador ha fallado")
    print(f"{n - mal} de {n} épocas idénticas ({'; '.join(f'{k}: {v}' for k, v in sorted(clases.items()))}). "
          f"Recibos: {filas} ({ceros} valen 0): {c2.contar(estados)}. Épocas con repasadores: {historias}; con los del principio de la red: {nacen}. Repasos pagados: {repasos}. Cuentas que pagan: {pagan}. "
          f"Puestos que cambian de manos: {cambian}. Acuses de quien no lo ocupaba a esa hora: {ajenos}. "
          f"Épocas que cobran por lo hecho con un solo modelo: {cambios.get(1, 0)}; con dos: {cambios.get(2, 0)}; con tres o más: {sum(v for x, v in cambios.items() if x > 2)}; "
          f"con dos trabajos a la vez: {dobles}. Lo de enseñar: {'; '.join(f'{k}: {v}' for k, v in sorted(aulas.items()))}; cuentas que cobran por las dos cosas: {ambas}; qué puesto abrió la carrera: {'; '.join(f'{k}: {v}' for k, v in sorted(abren.items(), key=str))}. Épocas en las que cobra una aspirante: {ellas}; en las que ya se había pagado algo por superar a la IA de la red: {ya}.")
    sys.exit(1 if mal else 0)


main()
