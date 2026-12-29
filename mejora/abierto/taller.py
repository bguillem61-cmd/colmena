"""Lo que comparten la carrera y el examen: el modelo cargado una vez, los ejercicios, el azar y las notas."""

from __future__ import annotations

import hashlib
import os

import torch

from entrenar import filtro
from entrenar import formatos as fo
from entrenar import grpo, lineal
from entrenar import modelo as mo
from entrenar import ruido as ru
from entrenar.plantilla import ESPACIOS, Fichero, Plantilla, leer_manifiesto

from .escribir import Escritor, Peticion

MAX_FICHAS = 1024  # tipos.MaxFichas: con 400 se cortaban 41 de 98 respuestas del modelo de partida (critico.json)


def argumentos(p) -> None:
    p.add_argument("--base", default=os.environ.get("BASE", "/base"), help="carpeta con los pesos y tokenizer.json (o la variable BASE)")
    p.add_argument("--manifiesto", default=os.environ.get("MANIFIESTO", "/e/manifiesto.json"), help="o la variable MANIFIESTO")
    p.add_argument("--tipo", choices=mo.TIPOS, default="bf16")
    p.add_argument("--filas", type=int, default=0, help="respuestas a la vez; 0 = las que quepan, 256 como mucho")
    p.add_argument("--max-fichas", type=int, default=MAX_FICHAS)
    p.add_argument("--corrector", default=grpo.CORRECTOR)
    p.add_argument("--cpu", action="store_true", help="solo para pruebas")


class Taller:
    def __init__(self, a, azar: bytes):
        self.azar, self.d = azar, "cpu" if a.cpu else "cuda"
        self.man, self.sha = leer_manifiesto(a.manifiesto)
        f = Fichero(a.base)
        self.fichas, self.texto, self.pl = f.fichas, f.texto, Plantilla(self.man, f.fichas)
        self.corregir, self.max_fichas, self.comunes = grpo.cargar_corrector(a.corrector), a.max_fichas, frozenset()
        if self.d == "cuda":
            torch.backends.cuda.matmul.allow_tf32 = True  # al entrenar se comparan bits; aquí manda la velocidad
        self.m = mo.cargar_base(a.base, a.tipo, self.d)
        self.esc = Escritor(self.m, self.man, a.filas, a.max_fichas)
        lineal.acelerar(self.esc)

    def poner_bolsa(self, ejercicios: dict) -> None:
        self.banco = ejercicios
        self.comunes = filtro.palabras_comunes(x["enunciado"] for x in ejercicios.values())
        self.entradas = {e: self.pl.entrada(x) for e, x in ejercicios.items()}

    def antes(self, turnos) -> list[int]:
        """Fichas de una conversación anterior, [(pregunta, respuesta)…], escrita igual que en motor.Entrada."""
        p, r = self.man["plantilla"], []
        for x in turnos:
            for rol, t in zip((p["usuario"], p["asistente"]), x):
                r += [*p["abre_turno"], *self.fichas(rol + t.strip(ESPACIOS)), *p["cierra_turno"], *self.fichas(p["entre"])]
        return r

    def con(self, antes: list[int], entrada: list[int]) -> list[int]:
        """La entrada de un ejercicio con una conversación delante."""
        n = len(self.man["plantilla"].get("inicio") or [])
        return [*entrada[:n], *antes, *entrada[n:]]

    def semilla(self, e: str, ronda: int, a=0) -> int:
        """Azar público de un intento. Dos versiones del modelo con la misma ronda tienen el mismo ruido: así se comparan en pareja."""
        return ru.semilla_intento(e, self.sha, (ronda, fo.CERO, 0), {ronda: self.azar}, a)

    def pedir(self, e: str, ronda: int, a=0, entrada=None, **kw) -> Peticion:
        return Peticion(entrada or self.entradas[e], self.semilla(e, ronda, a), **kw)

    def nota(self, e: str, y: dict) -> bool:
        """La misma regla que en grpo.py: resultado correcto, terminada, en español y sin bucles."""
        if y["x"] != "eog" or not y["f"]:
            return False
        n = self.corregir(self.banco[e], self.texto(y["f"]))
        return bool(n.robusta and n.limpia)


def azar_de(que: str, semilla) -> bytes:
    return hashlib.sha256(f"abierto/{que}/{semilla}".encode()).digest()
