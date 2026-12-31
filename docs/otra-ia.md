# Proponer otra IA

La IA que contesta en la red no la elige nadie a dedo. Cualquiera puede proponer otra: un modelo abierto, y qué tiene que practicar. A esa propuesta la llamamos **aspirante**. Le enseña quien quiere, y puede haber varias a la vez.
Cada semana hacen todas el mismo examen que la IA que contesta. Si una la supera con claridad, ocupa su sitio.

*La red todavía no está abierta. Esto dice cómo funcionará.*

## Qué hace falta

- **Un modelo abierto**, con licencia Apache-2.0 o MIT, de una clase que el programa sepa enseñar. Hoy son dos: Qwen3.5 y los de su familia con especialistas, como Qwen3.6-35B-A3B. Para añadir otra clase hace falta una versión nueva del
  programa, que aprueban los nueve puestos.
- **Una lista de ejercicios**, de los tipos que el programa sabe fabricar y corregir.
- **Un sitio donde llevar su mesa** ([cómo](poner-una-mesa.md)): un ordenador siempre encendido al que se pueda entrar desde internet. No pide tarjeta gráfica.
- **Tres personas o más** que quieran enseñarle, cada una con la tarjeta que pida ese modelo.

Presentarla no cuesta nada y no pide permiso.

## Cómo se hace

1. Escribe su fichero. El programa calcula lo que falta:

       red aspirante preparar --manifiesto modelo.json --config config.json --tareas tareas.json --nombre "Mi IA" --salida mi-ia.json

   En `tareas.json` va qué practica: `{"decimal_arithmetic":[1,5],"spiral_matrix":[4]}`. Como modelo tienes las dos que trae el programa, en `mejora/datos/aspirantes`.
2. Preséntala: `red aspirante presentar mi-ia.json`. Las puertas de la red se la copian unas a otras.
3. Abre su mesa: `red mesa --abrir --aspirante NOMBRE --url http://TU-IP:8080`. El nombre son las ocho primeras letras que enseña `red aspirante ver`. Déjala encendida: cada semana abre una carrera nueva, que sigue donde acabó la anterior.
   Si alguien pone otra igual sin `--abrir`, copia lo que hace la tuya y, si la tuya se va, sigue ella.
4. Pide a la gente que le enseñe: `red ensena --a NOMBRE`.

Para ver las que hay, quién les enseña y sus notas: `red aspirante ver`, o «Las IA» en la página. Desde la ventana del programa se puede también presentar un fichero ya escrito y elegir a cuál enseñas.

Lo que practica cada una cambia solo con las semanas. Se quita lo que ya acierta casi siempre, se prueban niveles nuevos y se quedan los que le cuestan pero no le sobran. Sale de lo que se acertó la semana anterior, y cualquiera
puede repetir la cuenta.

## Cómo se decide

- **Las preguntas son nuevas y las mismas para todas.** Salen de un número público que nadie conoce antes. Unas son de lo que practica la IA de la red, otras de lo que practica la aspirante, y otras de lo que no practica nadie.
- **Examinan personas que enseñan a la IA de la red**, por sorteo. Los nueve puestos vuelven a corregirlo todo. Vale la nota del medio de tres.
- **Tiene que ganar por cinco puntos**, contados por lo bajo, con el margen de error ya quitado. Si es otro modelo, dos semanas seguidas. Y no puede ir claramente peor en lo que no practica nadie.
- **El cambio se anuncia siete días antes**, y tres de los nueve puestos pueden pararlo.
- **No puede pedir una tarjeta de más de 24 GB:** casi nadie podría enseñarle en su casa.

Al cambiar, nadie pierde monedas: lo que se enseñó a la de antes y estaba sin cobrar se paga igual. Lo que había aprendido no se borra. No se puede pasar tal cual a otro modelo, porque por dentro son distintos.

## Qué se cobra

**Quien enseña a una aspirante no cobra hasta que supera a la IA de la red.** Pagarle antes sería un regalo para las falsas: bastaría con inventarse una. La semana en que la supera cobran quienes le enseñaron, en proporción a su trabajo y a cuánto
la supera. Como mucho cobra una aspirante por semana, la mejor, y solo cuenta el trabajo de cuentas que ya habían cobrado antes por enseñar a la IA de la red.

Desde que ocupa el sitio de la IA de la red, enseñarle se paga como a cualquiera.

## Lo que hay que saber

- **Un examen no lo ve todo.** Un modelo podría contestar bien a las preguntas y llevar dentro algo escondido. Por eso hay siete días de aviso y tres puestos que pueden pararlo.
- **Con poca gente, mejor una sola IA.** Con cinco personas repartidas entre dos, muchas semanas no cobraría nadie: hacen falta tres cuentas con trabajo comprobado en cada una.
- **Un modelo más grande escribe más despacio.** Si la red pasa a uno así, por la misma hora de tarjeta se comprueban menos fichas y se cobra menos. Está sin arreglar.
