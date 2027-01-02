# Cómo sacar la IA más capaz de muchos ordenadores distintos

Tenemos ordenadores de personas distintas, desde portátiles hasta máquinas profesionales. Están unidos por internet normal, entran y salen
cuando quieren, y algunos pueden hacer trampas. Este documento dice qué los frena de verdad, qué formas de juntarlos hemos comparado y qué prueba
descartaría cada una. Se escribió **antes** de tener resultados y con un modelo más pequeño que el de hoy. Los resultados están al final.

Cada cifra dice de dónde sale: **medida** por nosotros, **publicada** por otros o **calculada**. Las cuentas completas están en
`mejora/abierto/limites.md` y se rehacen con `limites.py`.

## 1. Qué frena más

**Primero, la memoria.** Decide qué puede hacer cada ordenador. El modelo con el que empezamos, de 4.000 millones de parámetros, ocupa 4,3 GB en marcha (medido). Cabe en un portátil de 8 GB
para contestar y repasar. Para aprender hacen falta unos 10 GB (publicado), y para aprender entero, unos 37 (calculado).

**Después, el cálculo de los equipos pequeños.** Un portátil escribe entre 7 y 13 trozos de palabra por segundo. Una tarjeta RTX 4090, trabajando con
muchos textos a la vez, unos 2.700: como 215 portátiles (calculado con medidas nuestras y de otros). Y gasta 18 veces menos luz por el mismo trabajo.

**Internet casi nunca frena, salvo en dos casos.** Por cada segundo que un portátil pasa enviando texto, ha pasado más de 80.000 calculando. Una RTX 4090, 392. Pero internet
manda si se envía el modelo entero, que tarda 28 minutos con una línea normal, o si se parte un modelo entre casas: la espera no
deja pasar de unos 10 trozos de palabra por segundo, tengan la tarjeta que tengan.

| Ordenador | Escribe (por segundo) | Puede aprender | Luz por un millón de trozos |
|---|---|---|---|
| Portátil de 8 GB | 7–10 | no | 0,21 € |
| Portátil o PC de 16–32 GB | 8–13 | sí, muy despacio | 0,25 € |
| Mac M4 de 16 GB | 38–130 | justo de memoria | 0,02 € |
| PC con RTX 3060 | 100–290 | justo de memoria | 0,06 € |
| PC con RTX 4090 | 246–2.709 | sí | 0,014 € |
| Máquina con 8 H100 | hasta 69.000 | sí | 0,010 € |

De aquí salen tres decisiones:

1. Se envía lo pequeño: textos, notas y un **añadido** de 30 MB. Nunca el modelo entero.
2. Cada equipo hace lo que su memoria permite. Los pequeños escriben y repasan; los que tienen tarjeta, además, aprenden.
3. Nadie espera a nadie: manda el reloj, no el equipo más lento.

## 2. Once formas de hacerlo

«Esperado» es lo que creíamos posible antes de probar, en puntos sobre 100 y con media hora de una tarjeta. Son estimaciones, no resultados.

| Forma | Qué esperábamos | Qué prueba la descartaría |
|---|---|---|
| **Aprender juntos por reloj.** Cada equipo practica con su tarjeta y manda cómo cambiar el añadido. Cada minuto se junta lo que haya llegado | +3 a +8 en lo que practica; más con más equipos | Cuatro equipos no sacan ni 3 puntos a uno |
| **Muchos practican, uno aprende.** Los demás solo mandan respuestas | Parecido, hasta que el que aprende se atasca con dos tarjetas enviándole | Añadir un tercer equipo no acelera nada |
| **Un maestro corrige.** Un modelo mayor, o el mismo con ejemplos a la vista, corrige palabra a palabra | +3 a +9 en lo que practica | Con las mismas respuestas no supera a aprender por aciertos |
| **El voto de muchos como maestro.** Se aprende de lo que dice la mayoría | 0 a +2: nuestros ejercicios ya se corrigen solos | La mayoría se equivoca junta en más de la mitad de los fallos |
| **Un modelo mayor sin entrenar.** De tipo «mezcla»: es grande, pero en cada palabra solo usa una parte | +3 a +7, pero sumar equipos no lo mejora | Gana menos de 3 puntos, o cada acierto cuesta más de vez y media |
| **Repetir y votar.** Varias respuestas a lo mismo y se elige la que más sale | +2 a +5 donde hay un resultado corto | Con 8 respuestas no gana 2 puntos |
| **Un cuaderno de ejemplos resueltos.** La IA consulta ejemplos suyos ya comprobados del mismo tipo | +1 a +4; barato, y hasta un portátil hace el trabajo principal | Pierde más de la mitad de la mejora al cambiar el enunciado |
| **Un consejo de modelos distintos.** Contestan varios y se elige | Nada: con nuestros dos modelos salió −1,0 (medido) | **Ya descartada con datos** |
| **Suma de notas** (poco convencional). Cada equipo prueba un cambio al azar y solo manda la nota y el número del azar: 100 letras. Hasta un portátil enseña | 0 a +3 en una hora; quizá buena con cien mil equipos | En una hora no se separa de cero |
| **Criadero** (poco convencional). Muchos añadidos compiten y se cruzan los mejores | 0 a +1 sobre lo que ya funcione | No gana 1 punto al mejor de los padres |
| **Partir un modelo enorme entre casas.** Cada una guarda un trozo | Sirve para leer, no para contestar deprisa | **Descartada con cuentas**: 10 trozos de palabra por segundo como mucho, y cada casa ve parte de la pregunta |

Va dentro de la primera, y no compite: **cazar fallos**. Solo se practica lo que la IA acierta a veces. Si acierta 5 de cada 100, dos de cada tres
prácticas no enseñan nada (calculado).

## 3. Lo que descubrimos antes de probar

- **Una mejora falsa.** De 98 respuestas de verdad, 41 se cortaban por un límite de longitud demasiado corto. Un modelo que aprendiera a ser más breve parecería mucho mejor sin
  saber más. Desde entonces el límite es de 1.024 trozos, igual para todos, y siempre se publican juntos los aciertos, las respuestas cortadas y lo que
  ocupan.
- **Un rival obligado.** Todo se compara también con el modelo de partida al que se le pide que sea breve, y con el modelo de partida votando. Si con eso basta, se dice.

## 4. Las tres que se prueban

Con el mismo presupuesto, media hora de una tarjeta cada una: **aprender juntos**, el **cuaderno** y el **modelo mayor sin entrenar**. La que gane pasa a
la prueba grande: equipos en países distintos, 1, 2 y 4 a la vez, contra una sola máquina que gasta lo mismo; uno se une a mitad, otro se apaga y otro
miente. Las reglas para decidir se escribieron y se publicaron antes de alquilar la primera tarjeta: `mejora/abierto/REGLAS.md`.

Se ha elegido lo que cabe en un gasto de 20 $. Eso limita lo que se puede demostrar: si la mejora es pequeña, lo normal será «no se puede decidir», y así se dirá.

## 5. Resultados

Son del 30 de diciembre de 2026, menos los de las redes de prueba y los de los ejercicios de ahora, que son del 31. En los del 30, las reglas se publicaron antes de entrenar, y las preguntas se
sortearon cuando lo aprendido ya estaba cerrado. Las notas son aciertos de cada 100. Entre paréntesis va el margen, del 95 % (del 90 % donde lo pone): si toca el
cero, no se puede decir que haya cambio.

Todas las máquinas eran alquiladas por nosotros: estaban en sitios distintos, pero no eran de personas distintas.

### Con el modelo pequeño: ¿enseñan más varios equipos que uno?

En la primera prueba, **aprender** sacó 16,9 puntos al cuaderno (de 11,5 a 22,4). El modelo mayor sin entrenar no se probó: no llegaba el dinero.
Después se compararon 1, 2 y 4 equipos aprendiendo juntos (Qwen3.5-4B, 1.960 preguntas nuevas en cada examen):

| Pregunta | Respuesta |
|---|---|
| ¿Mejora el modelo con cuatro equipos? | **Sí:** 28,8 puntos más (de 26,4 a 31,1) |
| ¿Más equipos enseñan más? | **Sí:** cuatro sacan 5,0 puntos a uno (de 3,2 a 6,8, al 90 %). Con 1, 2 y 4 equipos mejora 23,7, 24,9 y 28,8 |
| ¿Y frente a una sola máquina que gasta lo mismo? | La red llega al 90 % de lo que mejora ella, que son 31,9 puntos (de 29,6 a 34,2) |
| ¿Bastaba con votar entre tres respuestas, o con pedirle que fuera breve? | **No:** aprender saca 22,6 puntos al voto (de 20,2 a 24,9) y 65,0 a la frase breve (de 62,6 a 67,3) |
| ¿Empeora en español y conocimiento? | No se ve: −0,7 (de −1,8 a +0,5, al 90 %) |
| ¿Mejora en tipos de ejercicio que no ha practicado nunca? | **No se puede decidir:** +15,3, pero con solo 13 grupos (de +5,0 a +25,7) |

### Con el modelo grande: ¿aprende también?

Cuatro equipos, en cuatro países, enseñaron 45 minutos a Qwen3.6-35B-A3B, que tiene 35.000 millones de parámetros. Es **una sola carrera**.

| Qué se le pregunta | Preguntas | Antes | Después | Cambio |
|---|---|---|---|---|
| Lo que ha practicado: ocho tareas de cuentas, tablas y textos | 1.500 | 48,7 | 88,2 | **+39,5** (de +36,8 a +42,1) |
| Doce tareas que no ha practicado nunca | 600 | 41,5 | 51,5 | +10,0 (de +6,4 a +13,6) |
| 90 tipos de ejercicio en español que no ha practicado nunca | 360 | 66,4 | 65,3 | −1,1 (de −4,4 a +2,2): sin cambio claro |
| Pruebas públicas de conocimiento general y español | 2.291 | 87,8 | 86,9 | **−0,9** (de −1,8 a −0,1): una bajada pequeña, pero real |

Lo bueno:

- Mejora en las ocho tareas practicadas. La que menos, 5,9 puntos; la que más, 57,4.
- No bastaba con pedirle que razonara paso a paso. Así llega a 58,1, y el enseñado le saca 30,1 (de 27,5 a 32,7).
- La versión que usa la gente, de 4 bits, conserva la mejora: de 52,2 a 87,5, que son 35,3 puntos (de 30,9 a 39,7) en 600 preguntas nuevas.
- Lo aprendido se puede pasar a otro modelo. Qwen4 estudió 20 minutos las soluciones que dejaron los cuatro equipos y pasó de 59,2 a 89,5: 30,3 puntos
  (de 26,2 a 34,5) en 600 preguntas nuevas.
- Se comprueba el trabajo de los demás. Los 14 aportes que rehízo otro equipo salieron bien. En una carrera corta, a quien mintió a propósito se le echó.

Lo malo:

- Baja un poco en lo que no practica. Donde más, al seguir instrucciones escritas: 3,1 puntos menos.
- **Contesta más largo.** En lo practicado, sus respuestas pasan de 584 a 997 trozos de palabra: tarda más y gasta más.
- En las doce tareas no practicadas no todo sube: tres bajan. Contando cada tarea como una sola prueba, el margen toca el cero.
- No se cumplió una de las cosas que nos habíamos pedido: que otra máquina, al rehacer un aporte, se pareciera un 0,99. Se parece de 0,95 a 1,00. El límite
  se bajó a 0,7 antes de la carrera, porque uno inventado da cerca de cero o menos.

### En la red de prueba, con tarjetas de casa

El 31 de diciembre de 2026, en una red de prueba en Arbitrum One, enseñaron al modelo grande, en su versión de 4 bits, una RTX 5090 en Corea y tres RTX 3090 en Polonia, Argentina y
España. Las alquilamos y las llevamos nosotros.

- La carrera más larga duró 27 minutos: 294 ejercicios y 16 pasos. Los 14 trabajos que rehízo otro salieron bien, con un parecido de 0,954 a 0,983. En la segunda, de 128
  ejercicios, los 10, de 0,924 a 0,997.
- A uno que se inventaba las respuestas lo rehicieron dos ordenadores distintos: parecido 0,407 y 0,405. La red lo echó sola.
- En 600 preguntas nuevas de lo practicado, sorteadas con azar público después de acabar la semana: de 52,3 a 75,8. Con el margen del 95 %, 19,2 puntos más como poco. Solo mide
  el tipo de ejercicios que se practica.
- La primera nota que ha puesto la propia red, sin que nadie hiciera nada, salió ese mismo día en una cadena nuestra, con dos RTX 3090 de Ucrania y de Bulgaria. Con 120 preguntas y una
  carrera de solo tres pasos: de 52,5 a 56,7. El margen toca el cero, así que contó como mejora cero. Las dos tarjetas contestaron lo mismo, letra por letra.
- Después enseñaron a la vez seis RTX 3090, en EE. UU., Serbia, Ucrania, Nueva Zelanda y Chequia, también en una cadena nuestra y partiendo de la IA de fábrica. Con 120 preguntas nuevas cada
  vez, la red puso dos notas sola: de 50 a 67,5 (9,8 puntos más, como poco) y de 54,2 a 70 (7,1 más, como poco). Los exámenes de una misma semana salieron idénticos en países distintos.

### Una red que siguió sin quien la creó

La noche del 31 de diciembre de 2026, otra red nuestra nació de un sorteo, con nueve puestos y ninguno de la cuenta que la creó. El único servidor de esa cuenta lo borramos en la primera semana. Las semanas duraban 11 minutos y 54 segundos, la cadena
era nuestra y los ordenadores los alquilamos y los llevamos nosotros.

- **Pagó 11 semanas después de apagar el servidor de quien la creó.** Dos programas distintos rehicieron desde fuera las cuentas de las 11, y coinciden. En todas cobró alguien por examinar y repasar. Por enseñar, en ocho, porque en esa prueba bastaban dos
  cuentas que se comprobaran entre ellas. Con las tres que harán falta de verdad, habría sido solo en cuatro.
- **La red mejoró la IA dos veces sin que nadie hiciera nada.** En 40 preguntas nuevas de lo que practica, la primera vez pasó de 65 a 95 aciertos de cada 100 (13,5 puntos más, como poco) y la segunda, de 65 a 82,5 (5,2 más, como poco). Entre una y otra
  pasaron diez semanas en las que no llegó al mínimo de 5 puntos, y se quedó como estaba.
- **Qué no dice.** Con la primera mejora contestó a una persona nueva. Con la segunda no contestó nadie: ya habíamos apagado el ordenador que contestaba. Y todas las llaves las teníamos nosotros: falta verlo con gente que no se conoce y semanas de verdad.

### Dos IA a la vez, y la que gana pasa a contestar

La noche del 31 de diciembre de 2026 hicimos nacer una red cerrada con nueve puestos salidos de un sorteo, ninguno de quien la creó. Contestaba la IA pequeña, Qwen3.5-4B. Otra cuenta nuestra, sin puesto, presentó la grande con lo que ya
había aprendido; no venía en el programa. Las tarjetas las repartimos nosotros entre las dos: seis RTX 3090 y cuatro de 16 GB. Las semanas en que las dos tenían bastante trabajo comprobado, hacían el mismo examen, con preguntas nuevas. Estas dos decidieron el cambio:

| Semana | Preguntas | La que contestaba | La que aspiraba | Diferencia, como poco | Quién examinó |
|---|---|---|---|---|---|
| 9 | 80 | 31,25 | 77,5 | 21,5 | cuatro ordenadores, con la misma nota |
| 10 | 80 | 36,25 | 82,5 | 26,7 | tres ordenadores, con la misma nota |

- **La red hizo el cambio sola.** Los puestos aprobaron las dos notas, propusieron el cambio, lo firmaron y esperaron su aviso. El ordenador que contestaba, que no está en ninguna lista, se bajó la nueva y a los 27 segundos del cambio
  ya la usaba. Lo que faltaba por pagar de la de antes se pagó después.
- **Cuadraron las cuentas.** Dos programas distintos rehicieron desde fuera las de todas las semanas cerradas, y coincidieron con el contrato hasta la última cifra. En las trece primeras semanas cobró alguien en nueve. En las otras cuatro, nadie: no hubo bastante gente con trabajo comprobado. Después nos llevamos casi todas las máquinas a otra red. Solo cobró alguien en una semana más, en la que volvimos a poner a tres equipos a enseñar.
- **Qué tocamos nosotros.** A mitad de la cuarta semana, con la red en marcha, cambiamos a mano dos ajustes: el examen, de 180 preguntas a 60, porque no cabía en semanas de doce minutos; y la mejora mínima para que la red usara sola lo
  aprendido, de 5 puntos a 100, que es no hacerlo nunca. Así que la pequeña contestó siempre como salió de fábrica. La diferencia de la tabla no sale de ahí: es la menor entre la que había con ella y la que había con lo que ella había aprendido esa semana.
- **Qué no dice.** Son 80 preguntas de ejercicios, no las 1.890 de verdad, y las notas iguales salieron de tarjetas iguales. Una IA de 35.000 millones de parámetros le ganó a una de 4.000: era lo esperable. Lo que se probaba es que la red
  sabe verlo y cambiar, no que sepa crear una IA mejor. Y fue con un programa anterior al que se cerró esa noche.
- **Con el que se cerró esa noche, medio camino.** En otra red nuestra, la misma IA ganó el examen de una semana: 46,25 frente a 83,75, con 80 preguntas y tres ordenadores; como poco, 16,4 puntos más. Los nueve puestos firmaron la nota y quedó aprobada
  sola. Pero el fichero del que partía esa IA lo tuvimos que poner a mano en los ordenadores que examinaban, porque el programa no lo buscaba donde está publicado. Ahora sí lo busca. Y no dio tiempo a una segunda semana: el cambio, con ese programa, solo
  lo hemos visto en simulación.
- **Lo que no salió.** En los servidores pequeños nadie repasó nada en seis semanas, hasta que pasamos esa parte a ordenadores de casa, y luego en otras dos, por un fallo que ya está arreglado. En los servidores cambiamos el programa cinco veces en marcha. Y no llegamos a saber si alguien puede
  quitarle el examen a otra IA copiando lo que ha aprendido: esa semana la de verdad no tuvo trabajo comprobado.

Todas las máquinas, las carteras y las diez «personas» éramos nosotros. La cadena era de mentira, y los «días» duraban 102 segundos.

### Con qué practica la red desde el primer día

Las ocho tareas de la prueba grande se eligieron mirando dónde fallaba la IA de fábrica. La red empieza con la IA que ya las aprendió, así que el 31 de diciembre de 2026 las elegimos
otra vez mirando dónde falla ella: la versión de 4 bits con `red-grande-1`, contestando igual que en el examen de cada semana, en una RTX 3090 alquilada.

Le hicimos 1.595 preguntas de 114 niveles, de 27 tareas, todas de Reasoning Gym: unas pocas de cada uno para cribar, y 60 de los que prometían. La regla es la de la otra
vez: que acierte entre 15 y 75 de cada 100 y que se corten menos de 10. De lo que ya se practicaba se quedan los niveles en los que no llega a 85, según un examen de 600 preguntas del
día anterior. Quedan siete tareas:

| Tarea | Qué parte | Aciertos de cada 100 | Cortadas de cada 100 | Largo medio, en trozos de palabra |
|---|---|---|---|---|
| Cuentas con decimales | nuevo | 58 | 5 | 952 |
| Multiplicar polinomios | repaso | 80 | 20 | 1.443 |
| Potencias enormes, con tres cifras exactas | 4 niveles nuevos | 50 | 0 | 866 |
| Girar, dar la vuelta y recortar una tabla | 2 niveles nuevos | 64 | 6 | 1.253 |
| Girar, dar la vuelta y recortar una tabla | repaso | 60 | 11 | 1.169 |
| Leer una tabla en espiral | 2 niveles nuevos | 54 | 2 | 1.310 |
| Hacer un palíndromo con unas letras dadas | repaso | 74 | 10 | 966 |
| Cambiar un texto siguiendo reglas, hasta que ya no cambie | 2 niveles nuevos | 67 | 8 | 972 |

- **El «antes» de la primera semana:** en 200 preguntas nuevas, sorteadas con azar público cuando la lista ya estaba cerrada, acierta 66 de cada 100 (entre 59 y 73). En los
  niveles nuevos, 58, y en el repaso, 79. Se quedan cortadas 14 de las 200. La de fábrica, en las mismas preguntas, acierta 48,5.
- **Dos tareas parece hacerlas peor que antes de enseñarle:** las potencias, que no había practicado nunca, y cambiar textos. En 57 preguntas de esas dos acierta 25, y la de fábrica, 35:
  17,5 puntos menos de cada 100 (entre 3 y 32).
- De cada 100 ejercicios, 64 son de niveles que no había practicado nunca.
- **Lo que no salió bien:** solo cinco tareas tienen niveles nuevos que cumplan la regla, y queríamos ocho. En las demás, cuando la respuesta le cabe en 2.048 trozos, esta IA casi
  siempre acierta, y cuando no le cabe, se corta. Las que quedan son de tres grupos, y la regla pedía cuatro.
- Los niveles se fueron buscando según salía la medida, así que los números de la tabla pueden estar algo tocados por la suerte. Los del examen, no: son preguntas nuevas.
- **La IA aprende practicando estas.** La noche del 31 de diciembre de 2026 le enseñaron de un tirón cinco RTX 3090 en Ucrania, Corea del Sur, Croacia, Argentina y Emiratos Árabes Unidos, durante 95 minutos: 876 ejercicios y 7,8
  millones de trozos de palabra. Después, con lo aprendido ya congelado, un número público decidió las preguntas, y las contestaron la IA de antes y la de después:

  | Qué se preguntó | Preguntas nuevas | Antes | Después | Diferencia y margen |
  |---|---|---|---|---|
  | Lo que practica | 1.500 | 64,6 | 72,0 | **+7,4** (de 5,0 a 9,8) |
  | 12 tareas que no practica nadie | 600 | 50,8 | 51,0 | +0,2 (de −3,2 a 3,5) |
  | En español, que tampoco practica nadie | 360 | 63,6 | 63,1 | −0,6 (de −3,4 a 2,3) |

  La regla estaba escrita antes: se dice que aprende si el extremo bajo de la primera fila pasa de cero. Dos de cada tres puntos ganados son de una sola tarea, leer una tabla en espiral, que pasa de 59 a 94. Las otras seis juntas suben
  2,8 (de 0,4 a 5,2); de una en una no se puede decir de ninguna. Es una sola carrera, con ordenadores que alquilamos y llevamos nosotros: repetida, el número cambiaría. Las respuestas y las cuentas están en `pruebas/resultados/aprende/`.
- **Con pruebas cortas no se ve.** Esa misma tarde, cuatro RTX 3090 le enseñaron durante siete semanas de once minutos, con exámenes de por medio: cinco exámenes de 120 preguntas, de 65,2 a 66,7 en total, con un margen de unos 5 puntos. Con ese
  trabajo tocaba mejorar de 3 a 5 (calculado). Aquí dijimos que no fue por falta de trabajo, y estaba mal: sí lo fue.
- **Una IA ya enseñada sí siguió aprendiendo,** con los ejercicios de antes, en una carrera de un tirón de esa mañana: de 65,0 a 77,5 en 240 preguntas nuevas.
- En pocas preguntas cuesta verlo: con 1.500 hace falta subir 2 o 3 puntos para que cuente como mejora; con 120, de 7 a 9 (calculado).

### Lo que no sabemos

- Cuánto cambiaría la nota si se repitiera la carrera con el modelo grande.
- Si con el grande también enseñan más cuatro equipos que uno. Solo lo hemos medido con el pequeño: la carrera de un equipo solo se paró a medias, para ahorrar.
- Si conversa mejor. Practica con ejercicios en inglés que corrige un programa: mejorar en ellos no quiere decir que sepa más cosas.
- Las pruebas públicas podían estar entre lo que el modelo leyó al crearse. Solo sirven para ver si algo empeora.

Las preguntas, las respuestas, los registros y lo aprendido están publicados en
[`experimentos/resultados-2`](https://github.com/bguillem61-cmd/colmena/tree/experimentos/resultados-2), que explica también cómo repetir la cuenta.
