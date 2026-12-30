#!/usr/bin/env python3
"""Saca de la tabla de Unicode (UTS #39) las letras que imitan a una letra o cifra corriente, para el programa y para la página.

  confundibles.py confusables.txt      (de https://www.unicode.org/Public/security/latest/confusables.txt)

Escribe interno/contestadores/confundibles.txt y web/src/red/confundibles.ts, con lo mismo. Solo biblioteca estándar.
"""
import collections, hashlib, pathlib, re, sys, unicodedata as u

RAIZ = pathlib.Path(__file__).resolve().parent.parent


def pelada(s):
    return "".join(c for c in u.normalize("NFKD", s) if u.category(c)[0] != "M")


def main():
    b = pathlib.Path(sys.argv[1]).read_bytes()
    texto = b.decode("utf-8-sig")
    version = re.search(r"^# Version: (\S+)", texto, re.M)[1]
    por = collections.defaultdict(set)
    for linea in texto.splitlines():
        x = [p.strip() for p in linea.split("#")[0].split(";")]
        if len(x) < 3:
            continue
        a, d = ("".join(chr(int(c, 16)) for c in p.split()) for p in x[:2])
        if len(a) != 1 or u.normalize("NFKD", a) != a or u.category(a)[0] in "MCZ" or a in "%'\"`":
            continue  # las que se descomponen ya se comparan descompuestas
        d = "".join(c for c in pelada(d).lower() if c.isalnum()).replace("0", "o").replace("1", "l")
        if d and re.fullmatch("[a-z0-9]+", d) and a.lower() != d:
            por[d].add(ord(a))
    filas = [d + " " + " ".join(f"{c:x}" for c in sorted(por[d])) for d in sorted(por)]
    aviso = [f"Letras que imitan a otras: confusables.txt de Unicode {version} (UTS #39), reducido con herramientas/confundibles.py.",
             f"sha256 del original: {hashlib.sha256(b).hexdigest()}",
             "Copyright © 1991-2026 Unicode, Inc. Licencia Unicode-3.0: https://www.unicode.org/license.txt"]
    (RAIZ / "interno/contestadores/confundibles.txt").write_text("\n".join("# " + a for a in aviso) + "\n" + "\n".join(filas) + "\n")
    (RAIZ / "web/src/red/confundibles.ts").write_text("\n".join("// " + a for a in aviso) + "\n// Lo que parece y después, en hexadecimal, quién lo parece.\nexport const CONFUNDIBLES = `\n" + "\n".join(filas) + "\n`;\n")
    print(sum(map(len, por.values())), "letras")


if __name__ == "__main__":
    main()
