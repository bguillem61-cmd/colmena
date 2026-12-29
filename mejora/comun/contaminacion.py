"""Vigila que ningún ejercicio de entrenamiento copie una pregunta de examen.

Un ejercicio se quita si salta cualquiera de estas reglas (se aplican al enunciado entero y a cada trozo que
viene de una fuente externa):
  1. Su texto normalizado es igual al de una pregunta de examen.
  2. Sus grupos de 8 palabras seguidas cubren más de la mitad de una pregunta de examen.
  3. Comparte 10 palabras seguidas con una pregunta de examen.
  4. En textos de menos de 12 palabras, los grupos de 3 palabras coinciden en la mitad o más.
  5. Misma respuesta numérica y los mismos números en la mitad o más: caza copias traducidas a otro idioma.
  6. Las palabras y los números coinciden en un 75 % o más, aunque estén en otro orden.

`prueba_de_fugas` planta a propósito preguntas de examen (iguales, en otro idioma, reescritas y con otros
números) y mide cuántas se cazan. Si no llega al mínimo, el banco se rechaza.
"""

from __future__ import annotations

import re
import unicodedata
from collections import Counter

from .aleatorio import Azar


def normaliza(t: str) -> list[str]:
    t = "".join(c for c in unicodedata.normalize("NFD", t.lower()) if not unicodedata.combining(c))
    return re.findall(r"[^\W_]+", t)


# Números escritos con letras, en español y en inglés. «uno» y «one» no cuentan: casi nunca son un dato.
_LETRAS = {w: str(i) for ls in ("cero . dos tres cuatro cinco seis siete ocho nueve diez once doce trece catorce quince dieciseis diecisiete dieciocho diecinueve veinte",
                                "zero . two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty")
           for i, w in enumerate(ls.split()) if w != "."}
_LETRAS |= dict(p.split("=") for p in ("treinta=30 cuarenta=40 cincuenta=50 sesenta=60 setenta=70 ochenta=80 noventa=90 cien=100 docena=12 docenas=12 "
                                       "thirty=30 forty=40 fifty=50 sixty=60 seventy=70 eighty=80 ninety=90 hundred=100 dozen=12 dozens=12 doble=2 "
                                       "twice=2 triple=3 half=1/2 mitad=1/2 media=1/2 medio=1/2 third=1/3 tercio=1/3 quarter=1/4 cuarto=1/4 cuarta=1/4").split())


def cifras(t: str) -> Counter:
    """Números de un texto, en cifras o con letras. «1,200» y «1.200» son lo mismo; «three» y «tres», también."""
    c = Counter(re.sub(r"(?<=\d)[.,](?=\d{3}(?!\d))", "", n).replace(",", ".").rstrip(".").lstrip("0") or "0" for n in re.findall(r"\d+(?:[.,]\d+)*", t))
    return c + Counter(_LETRAS[w] for w in normaliza(t) if w in _LETRAS)


def _parecido(a: Counter, b: Counter) -> float:
    u = sum((a | b).values())
    return sum((a & b).values()) / u if u else 0.0


def _grupos(ps, n):
    return [" ".join(ps[i:i + n]) for i in range(len(ps) - n + 1)]


class Vigilante:
    def __init__(self, preguntas):
        """preguntas: [{"id", "examen", "texto", "respuesta" (número o None)}]"""
        self.q = []
        self.iguales: dict[str, int] = {}
        self.g8: dict[str, set[int]] = {}
        self.g10: dict[str, int] = {}
        self.g3: dict[str, set[int]] = {}
        self.por_respuesta: dict[str, list[int]] = {}
        self.palabra: dict[str, list[int]] = {}
        for p in preguntas:
            ps = normaliza(p["texto"])
            if not ps:
                continue
            i = len(self.q)
            c = cifras(p["texto"])
            self.q.append({"id": p["id"], "examen": p["examen"], "ps": ps, "cifras": c, "bolsa": Counter(ps)})
            self.iguales.setdefault(" ".join(ps), i)
            for g in _grupos(ps, 8):
                self.g8.setdefault(g, set()).add(i)
            for g in _grupos(ps, 10):
                self.g10.setdefault(g, i)
            if len(ps) < 24:
                for g in _grupos(ps, 3):
                    self.g3.setdefault(g, set()).add(i)
            if p.get("respuesta") not in (None, "") and sum(c.values()) >= 2:  # con un solo número no hay huella
                self.por_respuesta.setdefault(_num(p["respuesta"]), []).append(i)
        frec = Counter(w for x in self.q for w in x["bolsa"])
        for i, x in enumerate(self.q):  # cada pregunta se busca por sus palabras más raras
            for w in sorted(x["bolsa"], key=lambda w: (frec[w], w))[:6]:
                self.palabra.setdefault(w, []).append(i)

    @classmethod
    def de_examenes(cls) -> "Vigilante":
        """Todos los exámenes públicos que usamos o que prohíben su uso para entrenar."""
        return cls(preguntas_de_examen())

    def resumen(self) -> dict:
        return dict(sorted(Counter(x["examen"] for x in self.q).items()))

    def _texto(self, t: str, respuesta=None) -> str:
        ps = normaliza(t)
        if not ps:
            return ""
        if " ".join(ps) in self.iguales and len(ps) >= 2:
            return "igual que un examen"
        for g in _grupos(ps, 10):
            if g in self.g10:
                return "10 palabras seguidas de un examen"
        cubre: dict[int, set] = {}
        for g in set(_grupos(ps, 8)):
            for i in self.g8.get(g, ()):
                cubre.setdefault(i, set()).add(g)
        for i, gs in cubre.items():
            q = self.q[i]["ps"]
            tapadas = {k + j for k, g in enumerate(_grupos(q, 8)) if g in gs for j in range(8)}
            if len(tapadas) > len(q) / 2:
                return "grupos de 8 palabras de un examen"
        if len(ps) < 12:
            mis = set(_grupos(ps, 3))
            for i in {i for g in mis for i in self.g3.get(g, ())}:
                suyos = set(_grupos(self.q[i]["ps"], 3))
                if len(self.q[i]["ps"]) < 12 and len(mis & suyos) / len(mis | suyos) >= 0.5:
                    return "frase corta casi igual que un examen"
        if len(ps) >= 8:
            bolsa = Counter(ps)
            for i in {i for w in bolsa for i in self.palabra.get(w, ())}:
                # con tamaños muy distintos es imposible llegar al 75 %: se ahorra la cuenta
                if 0.75 <= len(ps) / len(self.q[i]["ps"]) <= 1 / 0.75 and _parecido(bolsa, self.q[i]["bolsa"]) >= 0.75:
                    return "mismas palabras que un examen"
        if respuesta not in (None, ""):
            c = cifras(t)
            if sum(c.values()) >= 2:
                for i in self.por_respuesta.get(_num(respuesta), ()):
                    if _parecido(c, self.q[i]["cifras"]) >= 0.5:
                        return "mismos números y respuesta que un examen"
        return ""

    def motivo(self, e: dict) -> str:
        """Texto vacío si el ejercicio está limpio; si no, la regla que ha saltado."""
        r = e["parametros"].get("respuesta") if e["corrector"] == "numero/1" else None
        if m := self._texto(e["enunciado"], r):
            return m
        i = 0
        for n, j in e["procedencia"].get("trozos", []):
            o = e["procedencia"]["origenes"][j]
            if o["fuente"] not in ("programa",) and (m := self._texto(e["enunciado"][i:i + n], r)):
                return m
            i += n
        return ""

    def prueba_de_fugas(self) -> dict:
        return prueba_de_fugas()


def _num(x) -> str:
    x = str(x).strip().replace(" ", "")
    if re.fullmatch(r"-?\d+(?:\.\d+)?", x):
        return x.rstrip("0").rstrip(".") if "." in x else str(int(x))
    return x.lower()


def preguntas_de_examen() -> list[dict]:
    from examen_base import datos as d

    r = [{"id": q["id"], "examen": "mgsm-es", "texto": q["pregunta"], "respuesta": q["respuesta"]} for q in d.mgsm()]
    r += [{"id": q["id"], "examen": "gsm8k-test", "texto": q["pregunta"], "respuesta": q["respuesta"]} for q in d.gsm8k_examen()]
    r += [{"id": q["id"], "examen": "m-ifeval-es", "texto": q["pregunta"]} for q in d.mifeval()]
    r += [{"id": q["id"], "examen": "mmmlu-es", "texto": q["pregunta"]} for q in d.mmmlu()]
    for q in d.belebele():
        r += [{"id": q["id"], "examen": "belebele-es", "texto": q["pregunta"]}, {"id": q["id"] + "/t", "examen": "belebele-es", "texto": q["texto"]}]
    r += [{"id": q["id"], "examen": "massive-es", "texto": q["pregunta"]} for q in d.massive(("test", "dev"))]
    r += [{"id": q["id"], "examen": "xquad-es", "texto": q["pregunta"]} for q in d.xquad()]
    return r


# --- Prueba de la prueba ---

MINIMOS = {"iguales": 1.0, "traducidas": 0.90, "reescritas": 0.90}


def _reescribe(z: Azar, t: str) -> str:
    """Cambia el orden de las frases, quita algunas palabras cortas y cambia signos. No usa ningún modelo."""
    fs = re.split(r"(?<=[.?!])\s+", t)
    fs = z.mezclar(fs[:-1]) + fs[-1:] if len(fs) > 2 else fs
    ps = " ".join(fs).split()
    return " ".join(p for p in ps if len(p) > 3 or not z.moneda(1, 4)).replace(",", ";")


def _otros_numeros(z: Azar, t: str) -> str:
    return re.sub(r"\d+", lambda m: str(int(m.group(0)) + z.entero(1, 9)), t)


def prueba_de_fugas(n=50) -> dict:
    """Planta preguntas de examen y cuenta cuántas se cazan.

    Las traducidas se buscan con un vigilante que SOLO conoce la versión en español: se plantan las mismas
    preguntas en su original inglés, así que solo pueden cazarse por los números y la respuesta.
    """
    from examen_base import datos as d

    z = Azar("fugas/1")
    es, en = list(d.mgsm()), list(d.mgsm("en"))
    todo, solo_es = Vigilante(preguntas_de_examen()), Vigilante([{"id": q["id"], "examen": "mgsm-es", "texto": q["pregunta"], "respuesta": q["respuesta"]} for q in es])
    ej = lambda t, r=None: {"enunciado": t, "corrector": "numero/1" if r else "texto/1", "parametros": {"respuesta": r}, "procedencia": {}}
    otras = [q["texto"] for q in preguntas_de_examen() if q["examen"] in ("mmmlu-es", "massive-es", "belebele-es", "m-ifeval-es") and len(q["texto"].split()) > 5]
    grupos = {
        "iguales": [todo.motivo(ej(q["pregunta"], q["respuesta"])) for q in z.muestra(es, n // 2)] + [todo.motivo(ej(t)) for t in z.muestra(otras, n - n // 2)],
        "traducidas": [solo_es.motivo(ej(en[i]["pregunta"], en[i]["respuesta"])) for i in z.muestra(range(len(es)), n * 2)],
        "reescritas": [todo.motivo(ej(_reescribe(z, q["pregunta"]), q["respuesta"])) for q in z.muestra(es, n)],
        "otros_numeros": [todo.motivo(ej(_otros_numeros(z, q["pregunta"]))) for q in z.muestra(es, n)],
    }
    r = {k: {"plantadas": len(v), "cazadas": sum(map(bool, v))} for k, v in grupos.items()}
    r["bien"] = all(r[k]["cazadas"] >= m * r[k]["plantadas"] for k, m in MINIMOS.items())
    r["minimos"] = MINIMOS
    return r
