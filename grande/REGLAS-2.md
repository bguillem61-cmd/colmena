# Las reglas de la prueba del modelo grande, escritas antes de entrenarlo

Este fichero se publica con fecha antes de entrenar y después no se toca. Los números están también en `reglas-grande.json`, que es lo que lee `decidir_grande.py`.

La pregunta: ¿mejora un modelo abierto grande, Qwen3.6-35B-A3B, cuando le enseñan entre cuatro equipos que están en sitios distintos?

Cada pregunta tiene tres respuestas posibles: **sí**, **no** y **no se puede saber**. «No» quiere decir que los datos lo desmienten.

## Con qué practica

- **Los ejercicios los fabrica un programa**, la biblioteca pública Reasoning Gym 0.1.25, con licencia Apache 2.0. También son suyos, letra por letra, los enunciados y
  las instrucciones. El modelo aprende de sus propias respuestas, que corrige otro programa. Claude, la IA que programa este proyecto, no ha escrito ni cambiado ninguna
  palabra de lo que practica.
- **Hemos quitado once tareas** que estaban previstas, porque en su texto intervino un modelo de IA, según el historial público de la biblioteca:

| Fuera | Por qué |
|---|---|
| base_conversion, letter_counting, word_sorting, caesar_cipher, countdown, mini_sudoku, propositional_logic, circuit_logic, knights_knaves | Algo del enunciado viene de cambios firmados, a solas o a medias, por «(aider)», un asistente que escribe con un modelo de IA. No dice con cuál |
| shortest_path | La última frase del enunciado sale de un cambio firmado también por Claude |
| zebra_puzzles | Sus listas de oficios, coches y gustos llevan escrito «ChatGPT generated» |

  shortest_path, circuit_logic y knights_knaves se usaron en la primera ronda de calibrar, antes de que lo viéramos, pero no se practican. En su lugar entran otras sin esas marcas:
  count_primes, string_splitting, palindrome_generation, binary_alternation, puzzle24, futoshiki y, en la segunda ronda, path_star, binary_matrix, ab, tsumego, mahjong_puzzle,
  figlet_font, power_function y rotate_matrix; y como reservadas, dice y group_anagrams. Si alguien usó una IA sin decirlo, no podemos saberlo.
- **Elegir las tareas.** Entra una tarea en los niveles donde el modelo de partida acierta entre el 15 y el 75 % y se corta menos del 10 %. Se quedan 8, de 4 grupos o más. Si valen
  menos, se practica con las que haya y se dice; con menos de 3, se para. Han salido estas 8, **de 3 grupos y no de 4**: en las de mapas y lógica, o acierta o se queda
  sin sitio. La lista exacta, con lo que contestó y por qué se descartó cada una de las demás, está en `datos/grande/elegidas.json`.

  | Grupo | Tarea | Qué pide | Niveles | Acierta de partida | Se corta | Fichas por respuesta |
  |---|---|---|---|---|---|---|
  | cuentas | complex_arithmetic | sumar, restar y multiplicar números complejos | 4, 5 | 21 de 48 | 0 de 48 | 726 |
  | cuentas | decimal_arithmetic | cuentas con decimales | 1, 5, 6 | 23 de 64 | 0 de 64 | 18 |
  | cuentas | polynomial_multiplication | multiplicar polinomios | 4, 5, 6 | 40 de 72 | 3 de 72 | 971 |
  | tablas | manipulate_matrix | girar, recortar y cambiar tablas | 1, 5 | 16 de 40 | 3 de 40 | 909 |
  | tablas | pool_matrix | resumir una tabla por bloques | 1, 2 | 13 de 32 | 1 de 32 | 1161 |
  | tablas | spiral_matrix | leer una tabla en espiral | 4, 6 | 29 de 48 | 0 de 48 | 27 |
  | textos | palindrome_generation | formar un palíndromo con unas letras dadas | 4, 5, 6 | 36 de 72 | 0 de 72 | 333 |
  | textos | string_manipulation | cambiar un texto siguiendo reglas | 4 | 18 de 24 | 1 de 24 | 534 |

- **Hubo dos rondas para elegirlas, las dos antes de entrenar.** En la primera contestó 1.152 preguntas: 24 tareas, tres niveles, 16 de cada uno. Solo valieron 3 tareas de 2 grupos. De esas
  respuestas, 376 estaban bien, 161 mal y 615 se cortaron: cuando le cabe, casi siempre acierta. En la segunda contesta otras 984, 24 de cada una de 41 parejas de tarea y nivel. Esos niveles
  se eligieron después de leer las respuestas de la primera, buscando dónde se equivoca sin quedarse sin sitio. La regla es la misma en las dos rondas y se juntan todas las respuestas.
  Esto no favorece a ninguna versión: el examen lleva preguntas nuevas y todas contestan las mismas.
- **Lo del examen no se practica nunca.** De los ejercicios posibles, tres cuartos se practican y un cuarto se aparta para siempre, según el sha256 de su enunciado.

## Cómo se enseña

Cuatro equipos en máquinas y sitios distintos, 45 minutos, con pasos de 90 segundos, una tasa de aprendizaje de 1e-4, ocho respuestas por ejercicio y un tope de 2.048 fichas. Cada
equipo escribe, corrige y aprende por su cuenta, y solo manda lo aprendido: unos 19 MB cada vez. Uno de cada cinco aportes, elegido a suertes, lo rehace otro equipo.
Es **una sola carrera**: sabremos si esta mejora, no cuánto mejoraría cada vez.

**Antes hicimos una miniprueba**, el 30 de diciembre de 2026, para ver si valía la pena: un solo equipo, 25 minutos y 800 preguntas apartadas. Pasó de 48,9 a 67,3 sobre 100, 18,4 puntos más
(margen de ±3,8). Las respuestas cortadas subieron del 3,3 al 9,0 % y las fichas por respuesta, de 597 a 1.040: sobre todo aprende a razonar paso a paso antes de contestar. Con ella
confirmamos la tasa. No es un resultado de esta prueba: ni lo aprendido ni esas preguntas se usan aquí, y se empieza otra vez desde cero. Después de ella cambiamos dos cosas del programa: el
tope a lo que empuja cada ficha (regla 13) y los pasos, que eran de 60 segundos y ahora son de 90.

**Justo antes de la que cuenta hay otra carrera corta**, de 15 minutos y también desde cero, con un tramposo puesto a propósito (regla 13). Sirve además de ensayo entre las cuatro máquinas.
Lo que aprende se tira.

## Antes de los resultados

1. **Todo se publica antes.** El sha256 de estas reglas, de los programas que fabrican, corrigen y deciden, de las tareas elegidas, de los ejercicios de práctica y de la lista de pesos
   del modelo está en `reglas-grande-congeladas.json`, que se publica a la vez. El azar de la carrera sale de una ronda de drand posterior: nadie lo elige.
2. **Las preguntas no existen todavía.** Se fabrican cuando lo aprendido está congelado y publicado, con la primera ronda de drand que cae 10 minutos después.
   Se publican sin soluciones antes de contestarlas.
3. **Solo vale el final.** Cuenta el último punto de la carrera. No se elige entre copias ni se mira el examen para saber cuándo parar.
4. **Los fallos se apuntan.** Si la carrera sale mal, cuenta como ha salido. Solo se repite, desde cero y con otro azar, si fallan las máquinas o el programa y no el aprendizaje: si se cae la que
   lleva la mesa, o si antes del minuto 10 falta un equipo o hay un error. Para decidirlo no se mira ninguna nota del modelo, y lo que saliera la primera vez también se publica.
5. **Lo mismo para todos.** Las mismas preguntas, sin azar, sin modo de pensar y con 2.048 fichas como mucho. En los ejercicios de la biblioteca acierta quien acaba y da el
   resultado correcto entre las etiquetas que ella pide; en los demás, como en la prueba anterior. Una respuesta cortada es un fallo. Se publican siempre juntos los aciertos, las respuestas cortadas y las fichas por respuesta.
6. **Las notas se vuelven a poner** desde las respuestas publicadas. Nunca se copian de nadie.

## El examen

| Parte | Preguntas | Para qué |
|---|---|---|
| Lo practicado, con preguntas nuevas | 1.500 | Decide si mejora |
| 12 tareas reservadas, que nunca se practican | 600 | Se publica, sin decidir |
| 90 tipos en español, escritos por Claude solo para examinar | 360 | Se publica, sin decidir |
| Públicas de español y conocimiento | 2.291 | Decide si empeora en lo demás |

Contestan tres: el modelo **de partida**; el mismo **con una frase que le pide pocas palabras** («Respuesta en el menor número de palabras posible (solo la respuesta):», de EuroEval), solo lo
practicado; y el **enseñado**. Además, 200 preguntas el de partida en su modo de pensar, como referencia.

## Cuándo será un «sí»

7. **Mejora.** Sí: el enseñado saca al menos 5 puntos más sobre 100 en las 1.500 preguntas, y el extremo bajo del margen del 95 % es mayor que 0. No: el extremo alto es menor que 5.
   En lo demás, no se puede saber.
8. **No empeora.** Sí: en las 2.291 públicas, con un 95 % de confianza (una cola), no baja más de 2 puntos. No: con esa confianza, baja más de 2.
9. **¿Es solo brevedad?** No decide, pero se dice al principio del informe si el de partida con la frase breve mejora casi lo mismo, si la mejora viene de cortarse menos o si viene solo de poner la
   respuesta en su sitio.
10. **El margen** sale de comparar a los dos pregunta a pregunta. Al lado se publica otro que cuenta cada tarea como una sola prueba. Es más ancho, porque son pocas, y no decide.
11. **Si faltan respuestas** de uno de los dos, se cuentan todas a favor y todas en contra. Solo vale lo que salga igual de las dos maneras.

Las otras preguntas del plan se deciden aparte:

12. **Más equipos enseñan más.** Se mira con el modelo pequeño, con tres carreras de cada: cuatro equipos superan a uno con menos de un 5 % de que sea suerte. Son las reglas de `REGLAS.md`.
13. **Se puede comprobar el trabajo.** Sí, si se cumple todo: al tramposo se le echa antes de que acabe y se deshace lo suyo, y a ningún equipo honrado se le echa, ni en esa carrera ni en la
    que cuenta. Se mira en la carrera corta de 15 minutos, antes de la que cuenta, donde además un equipo entra a mitad y a otro se le va la luz. Un aporte rehecho por otro equipo vale si las
    notas son todas iguales, si no cambia más del 8 % de las fichas y si lo aprendido se parece al menos un 0,7 (1 es idéntico y 0, nada que ver). Ese 0,7 sale de medirlo entre la India y
    Canadá: a los honrados les da de 0,88 a 0,98. Con el modelo pequeño daba más de 0,99; el grande agranda los redondeos, y por eso cada ficha tiene además un tope a lo que puede empujar
    (`tope_ficha`, 3 veces la media de su respuesta). Al acabar se mide también cuánto se parecen dos aportes honrados de ejercicios distintos: si llegaran a 0,7, ese límite no serviría para
    distinguir a quien copia, y se diría.
14. **Se puede premiar.** Dos programas distintos calculan el mismo reparto y los contratos lo pagan en una cadena de prueba. El tramposo y quien no aporta cobran cero.
15. **Se cambia de modelo sin perder nada.** Qwen4 estudia el cuaderno común, que son las respuestas buenas de la carrera, y contesta 600 preguntas nuevas de lo practicado, antes y después.
    Sí: acierta más después y el extremo bajo del margen del 95 % es mayor que 0. No: el extremo alto es menor que 5. Además, los saldos tienen que ser iguales antes y después del cambio.
    Las 600 se sortean aparte, con otra ronda de drand: la primera que cae 10 minutos después de publicar la huella del cuaderno y del programa que estudia. De ahí sale todo lo que
    aprende: el programa contesta las preguntas antes y después, pero solo estudia el cuaderno.

## Lo que hay que decir siempre

- Todas las máquinas son alquiladas por nosotros: están en sitios distintos, pero no son de personas distintas.
- Son ejercicios de cálculo, texto, tablas, mapas y lógica, en inglés. Mejorar en ellos no significa conversar mejor ni saber más cosas.
- En algunas tareas hay pocas respuestas posibles y se acierta a menudo por suerte. Al elegirlas se dice cuánto acertaría quien contestara siempre lo mismo, y esas van las últimas.
- Las preguntas públicas ya podían estar en los datos con los que se creó el modelo. Solo sirven para ver si algo empeora.
- El nivel de los 90 tipos en español se eligió con el modelo pequeño: al grande pueden resultarle fáciles.
