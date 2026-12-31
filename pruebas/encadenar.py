#!/usr/bin/env python3
"""¿Dicen lo mismo los dos calculadores de qué carrera puede partir de otra? Miles de casos al azar: los decide el de Python (mejora/premios/semana.py) y después el de Go
(interno/asiento/encadenar.go), que se escribió aparte.

  encadenar.py [--casos 5000] [--semilla 1]
"""
import argparse, collections, json, os, pathlib, random, subprocess, sys, tempfile

RAIZ = pathlib.Path(__file__).resolve().parent.parent
sys.dont_write_bytecode = True
sys.path[:0] = [str(RAIZ / "mejora"), str(RAIZ / "mejora/premios/pruebas")]
from comienzos import decide  # noqa: E402


def inventa(r, n):
    """Una fila de carreras, cada una con ganas de seguir a la anterior, y casi siempre con algo mal."""
    ids, semanas, cs, t = [f"c{i}" for i in range(r.randint(1, 11))], 14, {}, r.randint(0, 9000)
    parches, usa = [], ""
    for w in range(semanas):
        parches.append([usa] if r.random() < 0.85 else [usa, usa := f"x{w}"])
    for i, k in enumerate(ids):
        pasos = []
        for j in range(r.choice([0, 1, 2, 2, 3, 3, 4])):
            t += r.randint(1, 5000)
            pasos.append([t, "" if r.random() < 0.06 else f"h{i}-{r.randint(0, j)}", f"{k}-{j}"])
        antes = cs.get(ids[i - 1]) if i else None
        sigue = bool(antes and r.random() < 0.9)
        hs = [p[1] for p in antes["pasos"] if p[1]] if sigue else []
        cs[k] = {"parte_de": r.choice(parches[min(t // 7000, semanas - 1)]) if r.random() < (0.15 if sigue else 0.85) else f"otra{i}", "sigue_a": (ids[i - 1] if r.random() < 0.95 else r.choice(ids)) if sigue else "",
                 "huella": (hs[-1] if hs and r.random() < 0.9 else "ninguna") if sigue else "", "receta": "buena" if r.random() < 0.95 else "mala", "abre": "puesto" if r.random() < 0.85 else "otro", "pasos": pasos,
                 "fin": r.random() < 0.85}
        if r.random() < 0.05:
            t = max(0, t - 9000)
    fin = min(t // 7000, semanas - 1)
    pagadas = {str(w): r.choice(ids) for w in range(fin) if r.random() < 0.15}
    con = [k for k in ids if cs[k]["pasos"]]
    notas = {str(w): [k, r.choice([r.choice(cs[k]["pasos"])[2], "nada"])] for w in range(fin + 1) if con and r.random() < 0.15 for k in [r.choice(con)]}
    quien = ids[-1]
    if r.random() < 0.08 and len(ids) > 1:
        del cs[r.choice(ids[:-1])]
    return {"nombre": f"al azar {n}", "e": min(max(0, fin - (r.random() < 0.1)), semanas - 1), "carrera": quien, "carreras": cs, "parches": parches, "pagadas": pagadas, "notas": notas}


def main():
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--casos", type=int, default=5000)
    p.add_argument("--semilla", type=int, default=1)
    a = p.parse_args()
    r = random.Random(a.semilla)
    l = [x | {"sale": decide(x)} for x in (inventa(r, i) for i in range(a.casos))]
    print("según el de Python:", dict(collections.Counter(x["sale"] for x in l)), flush=True)
    with tempfile.NamedTemporaryFile("w", suffix=".json") as f:
        json.dump(l, f)
        f.flush()
        y = subprocess.run(["go", "test", "./interno/asiento", "-count=1", "-run", "TestDeDondeParteUnaCarrera"], cwd=RAIZ, env=os.environ | {"RED_COMIENZOS": f.name}, capture_output=True, text=True)
    if y.returncode:
        print("\n".join((y.stdout + y.stderr).splitlines()[:12]))
    print(f"{a.casos} casos: los dos calculadores dicen lo mismo" if not y.returncode else "NO COINCIDEN")
    sys.exit(y.returncode)


if __name__ == "__main__":
    main()
