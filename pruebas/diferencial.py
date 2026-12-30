#!/usr/bin/env python3
"""Compara los dos calculadores con épocas inventadas llenas de casos raros. Deben dar el mismo texto.

  diferencial.py [cuántas] [primera semilla]
"""
import json, pathlib, subprocess, sys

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


def main():
    n, base = int(sys.argv[1]) if len(sys.argv) > 1 else 200, int(sys.argv[2]) if len(sys.argv) > 2 else 1
    p = subprocess.Popen(["go", "run", "./pruebas/diferencial", str(n), str(base)], cwd=RAIZ, stdout=subprocess.PIPE)
    mal, filas, repasos, ceros, pagan, cambian, ajenos, historias, dobles, estados, clases, cambios = 0, 0, 0, 0, 0, 0, 0, 0, 0, {}, {}, {}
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
        r = cu.informe(k["epoca"], int(k["presupuesto"]), k["u_anterior"], *({c: int(v) for c, v in k[x].items()} for x in ("cargado", "gastado")), k["historia"], k["abierta"])
        historias += bool(k["historia"]["puntos"])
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
          f"Recibos: {filas} ({ceros} valen 0): {c2.contar(estados)}. Épocas con repasadores: {historias}. Repasos pagados: {repasos}. Cuentas que pagan: {pagan}. "
          f"Puestos que cambian de manos: {cambian}. Acuses de quien no lo ocupaba a esa hora: {ajenos}. "
          f"Épocas que cobran por lo hecho con un solo modelo: {cambios.get(1, 0)}; con dos: {cambios.get(2, 0)}; con tres o más: {sum(v for x, v in cambios.items() if x > 2)}; "
          f"con dos trabajos a la vez: {dobles}.")
    sys.exit(1 if mal else 0)


main()
