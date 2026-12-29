# La comparación abierta

Varias formas de hacer más capaz al modelo de la red, con la misma tarjeta, los mismos minutos y las mismas preguntas. Las reglas con
las que se decide están en `REGLAS.md`, escritas antes de ver ningún dato.

## Los métodos

| Método | Qué hace con sus minutos | Qué cuesta después cada respuesta |
|---|---|---|
| `base` | Nada: es el modelo tal cual. Con varias respuestas por pregunta se mide también el voto | Nada, o tantas veces más como votos |
| `aprender` | Contesta ocho veces cada ejercicio y aprende de comparar las que aciertan con las que fallan | Un añadido de unos 60 MB |
| `cuaderno` | Busca, para cada tipo de ejercicio, dos ejemplos resueltos por él mismo que le ayuden a contestar | Leer hasta 400 fichas más |
| `variaciones` | Prueba miles de cambios pequeños al azar y suma los que ayudan. Está hecho, pero no entra en la prueba de hoy | Nada: un vector por capa |
| `grande` | Nada: es otro modelo abierto, mayor y de tipo mezcla | Una tarjeta de 24 GB |

Nadie escribe datos para ellos: solo se usan ejercicios del banco, fabricados por programa, y respuestas del propio modelo que un
corrector ha dado por buenas.

## Las órdenes

Desde `mejora/`, en la máquina de la tarjeta. `BASE` es la carpeta con los pesos y `MANIFIESTO` el fichero del modelo.

```sh
python -m abierto.carrera base     --semilla 1 --salida r/base-1
python -m abierto.carrera aprender --minutos 30 --semilla 1 --lr 2e-5 --entreno bolsa.jsonl --salida r/aprender-1
python -m abierto.carrera cuaderno --minutos 30 --semilla 1 --entreno bolsa.jsonl --salida r/cuaderno-1

python -m abierto.examen r/aprender-1 --preguntas examen-1.preguntas.jsonl
python -m abierto.examen r/base-1     --preguntas examen-1.preguntas.jsonl --respuestas 3 --votar-en=-P- --curva 16:300
python -m abierto.examen r/base-1     --preguntas examen-1.breve.jsonl
```

El modelo grande, dentro de la imagen oficial del motor, sin instalar nada:

```sh
# ghcr.io/ggml-org/llama.cpp@sha256:fd6b85f07d65e4b370d543d4ff30417a53bb414f09362eded622a71ab3ba06d5
LLAMA_DIR=/app python3 -m abierto.grande gemma-4-26b-a4b --preguntas examen-1.preguntas.jsonl --salida r/gemma26
```

- La carrera carga el modelo una vez, gasta los minutos y cierra lo que ha sacado con el sha256 de cada fichero (`metodo.json`). Si algo
  cambia después, el examen no empieza.
- El examen guarda cada respuesta entera: `respuestas.jsonl` (sin azar, la que decide) y `votos.jsonl`. Si se corta, la misma orden sigue
  por donde iba.
- Cada 20 segundos sale una línea con lo que va y lo que falta. Las respuestas a la vez se ajustan solas a la memoria.

## Las piezas

| Fichero | Qué es |
|---|---|
| `escribir.py` | Escribe muchas respuestas a la vez sin dejar huecos en la tarjeta. Da las mismas fichas que `entrenar/intentos_gpu.py` |
| `voto.py` | Junta las respuestas que dicen lo mismo sin conocer la solución |
| `hoja.py`, `taller.py`, `reloj.py` | La hoja de respuestas; el modelo, los ejercicios y el azar; el tiempo |
| `bolsa.py`, `calibrar.py`, `examen_nuevo.py`, `decidir.py`, `cuentas.py` | Los ejercicios de práctica, los tipos que entran, las preguntas nuevas y la decisión |

## Qué no está demostrado

- **Nada de esto ha corrido todavía en una tarjeta gráfica.** Las pruebas usan un modelo minúsculo con pesos al azar; `grande` se ha
  probado con el motor de verdad y un modelo minúsculo. Las velocidades y la memoria están calculadas, no medidas.
- El cuaderno reconoce el tipo de ejercicio por su instrucción: acierta 584 de 588 enunciados nuevos del banco y 155 de 176 dichos con
  otras palabras. Una de cada ocho preguntas de tipos que no conoce recibe ejemplos que no le tocan.
- Los ejercicios son mecánicos. Mejorar en ellos no significa conversar mejor ni saber más cosas.

## Pruebas

```sh
python -m pytest abierto/pruebas
```
