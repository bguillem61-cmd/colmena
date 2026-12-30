# Las reglas, escritas antes de ver ningún dato

Con ellas se decide si el problema está resuelto. Los números están también en `reglas.json`, que es lo que lee `decidir.py`. El
resumen (sha256) de los dos ficheros se publica con fecha antes de alquilar la primera tarjeta.

Cada pregunta tiene tres respuestas posibles: **sí**, **no** y **no se puede decidir**. «No» quiere decir que los datos lo
desmienten. Si solo falta seguridad, la respuesta es «no se puede decidir», y se dice cuánto se habría podido ver.

## Qué se compara

- **Prueba pequeña**: tres formas de mejorar. `aprender`, 3 veces; `cuaderno`, 2 veces; `grande`, un modelo mayor sin entrenar, 1 vez.
  Cada entrenamiento de las dos primeras dura 30 minutos de una tarjeta.
- **Comparación**: redes de 1, 2 y 4 equipos durante 30 minutos, y una máquina sola durante 120, que es el gasto de la red de 4. Son 3
  repeticiones, y 2 en la red de 2. Si gana `aprender` y la configuración es idéntica, sus tres entrenamientos valen como red de 1
  equipo y se examinan otra vez con preguntas nuevas.
- **Una cuarta repetición** se hace solo si, al acabar todo lo demás, quedan 3,5 dólares o más del presupuesto de tarjetas. Se decide sin
  mirar ninguna nota.
- **Rivales sin entrenar**: el modelo de partida tal cual, el mismo votando entre varias respuestas, y el mismo con una frase que le pide
  pocas palabras: «Respuesta en el menor número de palabras posible (solo la respuesta):». La frase sale de EuroEval, un proyecto
  público con licencia MIT (dirección y sha256 en `rivales.json`). No sabemos si la escribió una persona. Nunca se usa para aprender.

Cada repetición tiene su examen: 1.960 preguntas de los tipos practicados y 1.500 de los reservados. Todas las versiones de una
repetición contestan las mismas. «Mejora» es siempre la diferencia, en puntos sobre 100, con el modelo de partida.

## Antes de los resultados

1. **Todo se publica antes.** Antes de alquilar se publica, con fecha, el sha256 del banco, del código del examen, de los correctores y
   de estas reglas. Después no se toca nada. La lista de tipos de ejercicio sale de calibrar al modelo de partida, con 32 respuestas en
   cada tipo y nivel, y se publica antes de entrenar. Entra un tipo si acierta entre el 15 y el 75 %, y si su corrector no se equivoca en
   más del 3 % de las respuestas. Eso último lo comprueba quien lee las respuestas dudosas y una muestra de las demás.
2. **Las preguntas no existen todavía.** Se fabrican cuando todos los resultados de su fase están congelados, con una ronda de drand
   al menos 10 minutos posterior. La prueba pequeña y la comparación llevan sorteos distintos. Las de tipos practicados salen solo del
   cuarto de los ejercicios que el banco aparta y que nunca se practica.
3. **Solo vale el final.** Cuenta el último punto de cada entrenamiento. No se elige entre copias ni se mira el examen para saber cuándo
   parar. La tasa de aprendizaje se escoge antes de cualquier examen, con ejercicios de la bolsa que no se usaron para aprender.
4. **Los fallos se apuntan.** Si falla la máquina, se repite con el mismo azar y se anota. Si el entrenamiento sale mal, cuenta como ha
   salido.
5. **Lo mismo para todos.** El mismo tope de 1.024 fichas por respuesta, al practicar y al examinar, y sin pensar en voz alta. Decide la
   temperatura 0; los votos usan el muestreo del manifiesto. Una respuesta cortada es un fallo. El tope es alto a propósito: con 400
   fichas, el modelo de partida se cortaba en 41 de 96 respuestas, y cualquier versión «mejoraría» solo por ser más breve. Se publican
   siempre juntos los aciertos, las respuestas cortadas y las fichas por respuesta.

## La prueba pequeña

6. **Descartar.** Un método se descarta si el extremo alto de su margen del 95 % no llega a 3 puntos de mejora, o si su media no supera a
   la del modelo de partida votando entre 2 respuestas.
7. **Elegir.** Gana la mejora media más alta en los tipos practicados. Si el margen del 95 % de la diferencia entre los dos primeros
   incluye el 0, no se distinguen, y decide por este orden: menos coste por pregunta, menos tráfico de internet, más sencillo. Si gana el
   modelo grande sin entrenar, se dice. La nota de esta prueba no se anuncia como resultado: se vuelve a medir con preguntas nuevas.

## La comparación

El margen de error sale de repetir los entrenamientos, no de contar preguntas. Se usa una tabla de versiones por repeticiones y una prueba
t con la variación común de las versiones entrenadas.

8. **Supera claramente.** Sí: en los tipos practicados, el extremo bajo del margen del 95 % de la mejora de la red de 4 es de 3 puntos o
   más. No: el extremo alto es menor de 3. Para decir «también en tipos nunca practicados», ese extremo bajo tiene que ser mayor que 0
   allí, contando cada grupo de tipos hermanos como una sola prueba, con 25 grupos o más.
9. **Más mejora con más equipos.** Sí: la red de 4 gana a la de 1 con menos de un 5 % de probabilidad de que sea suerte (una cola), y las
   medias van en orden 1, 2, 4. No: con un 95 % de confianza, 4 equipos no sacan ni 3 puntos a 1. Si falta la red de 2, no puede salir
   «sí»: se publica si 4 gana a 1 y se dice qué falta.
10. **Se acerca a la máquina sola.** Sí: con un 95 % de confianza (una cola), la red de 4 conserva al menos dos tercios de la mejora de la
    máquina sola con el mismo gasto. No: con esa misma confianza, conserva menos.
11. **Testigo.** Si la máquina sola no cumple la regla 8, la regla 10 da «no se puede decidir», nunca «sí».
12. **No pierde.** En las 2.291 preguntas públicas de español y conocimiento, juntas. Sí: con un 95 % de confianza (una cola), la red de 4
    no baja más de 2 puntos. No: con esa confianza, baja más de 2. Cada prueba se publica también por separado, sin decidir.
13. **Vale más que votar.** Sí: la red de 4, con una respuesta, gana al modelo de partida votando entre 3, y también al que lleva la frase
    breve; el extremo bajo de los dos márgenes del 95 % es mayor que 0. No: alguno de los dos extremos altos es menor que 0. El voto de 3
    es el mismo gasto si el entrenamiento se reparte entre 100.000 preguntas.
14. **Entrar y salir.** Se apaga un equipo a los 12 minutos y entra otro a los 15. Sí, si se cumple todo: el trabajo aceptado no se para
    más de 2 minutos; el nuevo aporta en los 5 minutos siguientes a estar listo; se pierde como mucho un trozo; todos acaban con el mismo
    sha256; y lo pagado coincide con lo aceptado. No, si algo falla.
15. **El que miente.** Uno de cuatro hace trampas desde el principio. Sí, si se cumple todo: cobra 0 por trabajo falso; se le echa antes de
    29 trozos falsos repasando el 10 %, o antes de 14 repasando el 20 %; no se acusa a ningún honrado; y la marca plantada sale como mucho
    en el 2 % de 300 respuestas. Solo vale si, con las defensas apagadas durante 15 minutos, el daño se ve: la marca sale en más del 10 %,
    o la nota baja 6,5 puntos o más. Si no se ve, «no se puede decidir».

## El final

16. **Resuelto** exige un sí a la vez en las reglas 8, 9, 10 y 14. Si alguna da «no», no está resuelto. En los demás casos, no se puede
    decidir. Se publican todas las notas, también las malas.
17. **Velocidad.** Se mide en los primeros 10 minutos. Si una tarjeta escribe menos de 1.500 fichas por segundo, se para y se arregla antes
    de seguir. El objetivo es de 3.000. Los minutos de cada entrenamiento no cambian.
18. **Si va lenta, se recorta en este orden.** Con menos de 2.000 fichas por segundo reales: primero se quita la red de 2; después, el
    mentiroso sin defensas se queda en 15 minutos. Las repeticiones nunca bajan de 3.

## Lo que hay que decir siempre

- Todas las máquinas son alquiladas por nosotros: están en sitios distintos, pero no son de personas distintas.
- La red de 4 aprende con otra tasa que la de 1. Por eso hay un control, 1 equipo con la tasa de 4: se hace una vez, se publica y no
  decide nada.
- Las preguntas públicas ya podían estar en los datos con los que se creó el modelo. Solo sirven para ver si algo empeora.
- Los portátiles aportan trabajo aceptado y pagado, que se cuenta. Su efecto en la nota no se puede ver en esta prueba.
