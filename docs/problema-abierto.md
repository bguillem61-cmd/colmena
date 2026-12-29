# Cómo sacar la IA más capaz de muchos ordenadores distintos

Tenemos ordenadores de personas distintas, desde portátiles hasta máquinas profesionales. Están unidos por internet normal, entran y salen
cuando quieren, y algunos pueden hacer trampas. Este documento dice qué los frena de verdad, qué formas de juntarlos hemos comparado y qué prueba
descartaría cada una. Se escribió **antes** de tener resultados. Los resultados van al final.

Cada cifra dice de dónde sale: **medida** por nosotros, **publicada** por otros o **calculada**. Las cuentas completas están en
`mejora/abierto/limites.md` y se rehacen con `limites.py`.

## 1. Qué frena más

**Primero, la memoria.** Decide qué puede hacer cada ordenador. El modelo de hoy, de 4.000 millones de parámetros, ocupa 4,3 GB en marcha (medido). Cabe en un portátil de 8 GB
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

Todavía no hay. Se escribirán aquí con su margen de error, salgan como salgan.
