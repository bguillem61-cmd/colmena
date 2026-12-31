# Mejora del modelo

Esta carpeta sirve para tres cosas:

1. **Elegir el modelo** con un examen en español, el mismo para todos.
2. **Tener ejercicios públicos** que un programa sabe corregir. Son las tareas que resuelve la red.
3. **Mejorar el modelo poco a poco** con sus propias respuestas acertadas, y demostrar si de verdad mejora.

Todo es público y se puede repetir. No hace falta creernos: cada paso deja su resumen (sha256) y sus cuentas.

**Esta página cuenta la primera etapa, del 29 de diciembre de 2026, con modelos pequeños.** La IA de hoy es Qwen3.6-35B-A3B, y se le enseña entre
varios ordenadores con [`enjambre/`](enjambre/LEEME.md). Cuánto ha aprendido está en [los resultados](../docs/problema-abierto.md#5-resultados).

## Qué hay hecho y qué no

| Parte | Cómo está |
|---|---|
| Tipos de ejercicio | 130 programados, 96 de ellos con tres niveles de dificultad. Todos se prueban con respuestas buenas, malas, vacías y alteradas |
| Sorteo de tipos | Hecho con azar público: 49 para practicar y 81 reservados para el examen |
| Instrucciones en español | 111 de 114 traducidas por Qwen 3.5 4B, más 3 que ya estaban en español. Otras 3 se descartaron porque cambiaban el sentido, y sus 3 tipos, que son de examen, esperan. **Ninguna la ha leído todavía una persona** |
| Fecha de las instrucciones | Comprobada: las 118 frases de partida estaban ya, iguales, en copias públicas anteriores al 14 de marzo de 2023 |
| Banco ES-1 | 5.794 ejercicios de 49 tipos (9,1 MB). Hecho dos veces, sale igual byte a byte |
| Correctores | Ajustados después de leer 55 respuestas completas de Qwen 3.5 4B: de 38 buenas rechazaban 10 (por ejemplo «son **5 y 19**»). Ahora aceptan las 38 y rechazan las 17 malas, pero **son las mismas con las que se ajustaron**. Falta comprobarlo con respuestas nuevas |
| Preguntas generales para no olvidar | 600, escritas por voluntarios |
| Control de copias | Pasa la prueba de trampas: caza las 50 copias iguales, las 50 reescritas y 98 de 100 traducidas |
| Examen para elegir el modelo | Hecho con 615 preguntas. Resultado más abajo |
| Versión mejorada del modelo | Hecha con [`enjambre/`](enjambre/LEEME.md) en tarjetas alquiladas: de Qwen3.5-4B, en experimentos, y de Qwen3.6-35B-A3B, el de hoy ([los números](../docs/problema-abierto.md#5-resultados)) |

## Qué dice el examen de modelos

Las mismas 615 preguntas para todos, sin pensar en voz alta. Hecho el 29 de diciembre de 2026 en ordenadores de GitHub.

| | Gemma 4 E2B | Qwen 3.5 4B |
|---|---|---|
| Nota compuesta | 70,6 % | **79,8 %** |
| Conocimientos | 156 de 300 | 205 de 300 |
| Seguir instrucciones | 91 de 115 | 98 de 115 |
| Entender lo que se pide | 81 de 100 | 84 de 100 |
| Problemas de matemáticas | 74 de 100 | 84 de 100 |
| Fichas por segundo al escribir, mismo procesador | **9,4** | 5,5 |
| Fichas por segundo al leer, mismo procesador | **65** | 13 |

- **Qwen acierta más** y no es suerte: 9 puntos de ventaja, con un margen de 6 a 13.
- **Gemma es bastante más rápido**, y la red está hecha de ordenadores normales.
- La red empezó con Gemma. Con la regla escrita antes del examen **no tocaba cambiar**: Qwen cumple cuatro de las cinco condiciones, pero cada
  acierto le cuesta un 25 % más de tiempo y el tope es el 15 %.
- **Aun así, la red pasa a Qwen**, que es el que más acierta. Es una excepción a nuestra propia regla, decidida después de ver los resultados, y por
  eso se cuenta aquí.
- Es un resultado **provisional**: una sola pasada, que nadie de fuera ha repetido. Los modelos pudieron ver esas preguntas,
  que son públicas, cuando se crearon.
- El tercer candidato, Ministral 3 3B, sacó un 66,7 %. No se ve una diferencia clara con Gemma, y tarda más del doble por acierto.

El informe completo está en `examen_base/resultados/2026-12-29.md` y las notas de cada pregunta, al lado.

## Las reglas que no se tocan

- **Nada de lo que aprende el modelo lo ha escrito Claude**, la IA que programó esta carpeta. Las instrucciones vienen
  de fuentes públicas con licencia, escritas por personas antes de marzo de 2023, y las traduce el propio modelo abierto.
  Cada ejercicio dice, trozo a trozo, de dónde sale, con qué licencia y quién lo escribió.
- Una **puerta automática** rechaza el banco entero si una sola parte no tiene origen, o si en el código aparece una
  frase de más de tres palabras sin fuente.
- Las **pruebas de examen no se usan nunca para entrenar**. Un vigilante busca copias, también traducidas o reescritas, y
  se le ponen trampas a propósito para comprobar que las caza.
- **Un sorteo público** decide qué tipos de ejercicio se pueden practicar y cuáles se guardan solo para el examen.
- **Nunca se ejecuta** código escrito por un modelo. Los correctores solo leen números, listas y textos.
- No hay datos personales: se descartan nombres, correos, teléfonos y enlaces.

## Carpetas

| Carpeta | Para qué |
|---|---|
| `banco/` | Fabrica los ejercicios. `familias.py` tiene los tipos; `fuentes.json`, las licencias; `loteria.json`, el sorteo |
| `datos/es-1/` | El banco ya hecho, con su manifiesto, sus créditos y el control de copias |
| `comun/` | Azar repetible, correctores, estadística, motor y vigilante de copias |
| `examen_base/` | Examen para elegir el modelo de partida |
| `entrenar/` | Intentos, repaso, entrenamiento y conversión del añadido (tiene su propia explicación) |
| `veredicto/` | Examen final con preguntas sorteadas y decisión automática (tiene su propia explicación) |
| `enjambre/` | Enseñar a la IA entre varios ordenadores (tiene su propia explicación) |
| `premios/` | Las cuentas de lo que cobra quien enseña (tiene su propia explicación) |
| `pruebas/` | Pruebas automáticas |

## Cómo repetirlo

Hace falta Python 3.11 o más. Todas las órdenes se escriben desde la carpeta `mejora`.

**Pruebas**

    python -m pip install pytest==9.2.0 py_ecc==8.0.0
    python -m pytest

**Rehacer el banco.** Tiene que salir el mismo fichero, byte a byte, que dice `datos/es-1/manifiesto.json`:

    python -m examen_base.preparar datos       # baja las pruebas de examen, para no copiarlas
    python -m banco.construir --cuantos 6000
    python -m banco.recuerdo --cuantas 600
    python -m banco.puerta

**Comprobar el sorteo de tipos** (vuelve a pedir el azar público y repite el reparto):

    python -m banco.loteria comprobar

**Ver ejemplos** de ejercicios con su solución:

    python -m banco.construir --muestra 1

**Examen de modelos** en tu ordenador:

    export LLAMA_DIR=$(python -m examen_base.preparar motor ~/colmena-examen/motor)
    python -m examen_base.preparar modelo qwen3.5-4b ~/colmena-examen/modelos
    python -m examen_base.correr --modelo RUTA --nombre qwen3.5-4b --tamano rapido --salida r/qwen.jsonl
    python -m examen_base.comparar r/*.jsonl --actual qwen3.5-4b --informe informe.md

También se puede repartir entre ordenadores de GitHub (`examen_base/flujo.yml.ejemplo`) o hacer en una gráfica
alquilada por minutos (`examen_base/trabajo_hf.py`). Con `--ensayo` enseña la petición sin gastar nada.

**Volver a las fuentes.** `banco/preparar.py` y `banco/frases.py` explican cómo se copió cada dato y cada frase. Para comprobar otra vez que
las frases son anteriores a Claude: `python -m banco.fechas`.

## Un ciclo de mejora, paso a paso

1. **Intentos.** La red o una gráfica alquilada resuelve cada ejercicio varias veces, con azar público. Se entregan
   todos los intentos, también los fallados.
2. **Corrección.** El corrector del banco pone la nota a cada intento, venga de un voluntario o de una gráfica.
3. **Repaso.** Se vuelve a hacer la cuenta de todo intento que vaya a servir para entrenar.
4. **Entrenamiento.** El modelo aprende de sus propios aciertos, con preguntas generales mezcladas para no olvidar. El
   modelo original no se toca: el resultado es un añadido pequeño.
5. **Congelación.** Se publican los resúmenes de todo antes de saber las preguntas del examen.
6. **Examen.** Las preguntas salen de un azar público que todavía no existía al congelar.
7. **Decisión.** La toma una regla escrita de antemano. Se publica siempre el resultado, también si suspende.

Los pasos 1, 3 y 4 están en `entrenar/`; los pasos 5, 6 y 7, en `veredicto/`.

## Qué podemos decir y qué no

| Si pasa esto | Se puede decir | No se puede decir |
|---|---|---|
| Suspende o se para antes | «La versión X no ha mostrado una mejora. Seguimos con la original. Aquí están todos los resultados.» | «Casi mejor». Tampoco callarlo |
| Solo mejora en lo que practicó | «En preguntas nuevas de los tipos que practicó acertó A frente a B. No hay prueba de mejora en otras cosas.» | «Más lista», «mejor modelo» |
| Aprueba en tipos que nunca practicó | «En N preguntas de tipos que nunca practicó, creadas después de congelarla, acertó A frente a B. No vimos pérdidas por encima de los límites publicados.» | «No pierde nada», «demostrado», «certificado» |
| Alguien de fuera lo repite | Añadir «repetido de forma independiente» | |

Nunca, con estas pruebas: «la mejor IA en español», «tan buena como tal otra», «aprende de sus usuarios» ni nada que
relacione el examen con el valor de la moneda.

Lo más probable en un primer ciclo es mejorar en lo practicado y no poder demostrar nada en lo demás. Es un resultado
normal y se publica igual.

El modelo de partida de esta etapa es Qwen 3.5 4B, del equipo Qwen de Alibaba Cloud, con licencia Apache 2.0. Si algún día se publica una
versión modificada, llevará otro nombre y dirá de cuál sale.

## Límites que conviene saber

- **Ninguna persona ha leído todavía las traducciones.** Han pasado controles automáticos. Claude las ha leído y ha
  descartado 3 que cambiaban el sentido, pero no ha escrito ni cambiado ninguna palabra; un programa solo repone signos que el modelo
  estropeó, como «[]». Algunas suenan raras. Para leerlas: `python -m banco.frases hoja`. Para aprobarlas:
  `python -m banco.frases aprobar --quien "Nombre"`.
- **Los correctores pueden fallar con formas de contestar que no hemos visto.** Para probarlos con respuestas nuevas: `banco/flujo.yml.ejemplo`.
- **No sabemos qué tipos son demasiado fáciles o demasiado difíciles** para el modelo. Hay que medirlo antes de entrenar
  (`veredicto/calibrar.py`).
- **Son ejercicios mecánicos**: cuentas, listas, letras, palabras y datos. Mejorar en ellos no significa conversar mejor ni
  saber más cosas.
- **La lista del sorteo se fijó antes que el azar, pero no se publicó antes.** En el próximo ciclo hay que publicarla primero.
- **El vigilante no lo caza todo.** No reconoce una pregunta contada con otras palabras si además cambian los números.
- **Las pruebas públicas de examen** ya podían estar en los datos con los que se creó el modelo original.
- **Los tipos reservados son públicos.** Nada impide que alguien entrene con ellos por su cuenta.
- **El examen de conocimientos** usa preguntas en español de América y muchas tratan de Estados Unidos.
