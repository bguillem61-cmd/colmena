# Proponer otra IA

La IA que contesta en la red no la elige nadie a dedo. Cualquiera puede proponer otra: un modelo abierto, y qué tiene que practicar. A esa propuesta la llamamos **aspirante**. Le enseña quien quiere, y puede haber varias a la vez.
Cada semana hacen todas el mismo examen que la IA que contesta. Si una la supera con claridad, ocupa su sitio.

*La red todavía no está abierta. Esto dice cómo funcionará.*

## Qué hace falta

- **Uno de los dos modelos que el programa sabe enseñar hoy:** Qwen3.5-4B, la pequeña, o Qwen3.6-35B-A3B, la grande. Lo que propones es que practique otros ejercicios, o que parta de algo que ya haya aprendido. Para otro modelo, también
  para otro de la misma familia, hace falta una versión nueva del programa, que aprueban los nueve puestos.
- **Una lista de ejercicios**, de los tipos que el programa sabe fabricar y corregir.
- **Un sitio donde llevar su mesa** ([cómo](poner-una-mesa.md)): un ordenador siempre encendido al que se pueda entrar desde internet. No pide tarjeta gráfica.
- **Tres personas o más** que quieran enseñarle, cada una con la tarjeta que pida ese modelo.

Presentarla no cuesta nada y no pide permiso.

## Cómo se hace

1. Escribe su fichero. El programa calcula lo que falta. Por ejemplo, la pequeña practicando dos tipos de ejercicio:

       curl -LO https://huggingface.co/Qwen/Qwen3.5-4B/resolve/main/config.json
       echo '{"decimal_arithmetic":[1,5],"spiral_matrix":[4]}' > tareas.json
       ./red aspirante preparar --manifiesto qwen3.5-4b.json --config config.json --tareas tareas.json --nombre "La que hace cuentas" --salida mi-ia.json

   `qwen3.5-4b.json` es la ficha del modelo, y está en [spec/manifiestos](../spec/manifiestos). `config.json` es del modelo original. En `tareas.json` va qué practica y de qué niveles. Las dos que trae el programa ya están escritas, en `mejora/datos/aspirantes`. Lo primero que mira la orden es si ese modelo
   es de los que sabe enseñar.
2. Preséntala: `./red aspirante presentar mi-ia.json`. Las puertas de la red se la copian unas a otras.
3. Abre su mesa: `./red mesa --abrir --aspirante NOMBRE --url http://TU-IP:8080`. El nombre son las ocho primeras letras que enseña `./red aspirante ver`. Déjala encendida: cada semana abre una carrera nueva, que sigue donde acabó la anterior.
   Si alguien pone otra igual sin `--abrir`, copia lo que hace la tuya y, si la tuya se va, sigue ella.
4. Pide a la gente que le enseñe: `./red ensena --a NOMBRE`.

Para ver las que hay, quién les enseña y sus notas: `./red aspirante ver`, o «Las IA» en la página. Desde la ventana del programa se puede también presentar un fichero ya escrito y elegir a cuál enseñas.

Lo que practica cada una cambia solo con las semanas. Se quita lo que ya acierta casi siempre, se prueban niveles nuevos y se quedan los que le cuestan pero no le sobran. Sale de lo que se acertó la semana anterior, y cualquiera
puede repetir la cuenta.

## Cómo se decide

- **Las preguntas son nuevas y las mismas para todas.** Salen de un número público que nadie conoce antes. Unas son de lo que practica la IA de la red, otras de lo que practica la aspirante, y otras de lo que no practica nadie.
- **Examinan personas que ya solían enseñar a la IA de la red**, por sorteo y por vueltas: en cada una sale una de las que enseñaron en la última semana de cada uno de los nueve puestos. Si no llegan tres, una puede ser de las que le enseñaron esa semana. Los nueve puestos vuelven a corregirlo todo. Vale la nota del medio de tres, y con menos no hay.
- **Tiene que ganar por cinco puntos**, contados por lo bajo, con el margen de error ya quitado. Si es otro modelo, dos semanas seguidas. Y no puede ir claramente peor en lo que no practica nadie.
- **Lo ganado no se pierde por una semana floja.** Una nota nueva solo cuenta más que la que ganó si trae al menos la mitad de su apoyo. El apoyo es el trabajo de esa semana de quienes ya habían cobrado antes por enseñar.
  Sin eso, cualquiera podría quitarle el sitio la semana en que no estén los de siempre.
- **El cambio se anuncia siete días antes**, y tres de los nueve puestos pueden pararlo. Va despacio: la nueva empieza a contestar entre cuatro y seis semanas después de la segunda en que gana (calculado).
- **No puede pedir una tarjeta de más de 24 GB:** casi nadie podría enseñarle en su casa.

Al cambiar, nadie pierde monedas: lo que se enseñó a la de antes y estaba sin cobrar se paga igual. Lo que había aprendido no se borra. No se puede pasar tal cual a otro modelo, porque por dentro son distintos. Para eso está el cuaderno.

## El cuaderno: que la siguiente no empiece de cero

Cada semana, cuando los puestos comprueban una carrera, guardan en texto las soluciones que acertaron quienes enseñaban: es su **cuaderno**. Las puertas se lo copian unas a otras. Lo baja cualquiera con `./red cuaderno --salida CARPETA`.
El programa no se fía de la puerta que se lo da: fabrica otra vez cada ejercicio y corrige cada solución. Las que no pasan no las guarda, y lo dice. Una puerta guarda 300 MB y, si se llena, tira los más viejos. De una aspirante solo hay
cuaderno si a los puestos les sobra disco para sus registros.

Un modelo nuevo lo estudia antes de ponerse a practicar. Lo hace a mano quien lo propone, en un ordenador con Linux y una tarjeta de 32 GB: el programa de la red todavía no lo hace solo. El que usamos nosotros es para Qwen4; para otro
modelo hay que cambiarlo.

    cat CARPETA/*.jsonl > cuaderno.jsonl
    cd mejora && python3 -m abierto.estudiar_qwen4 --cuaderno ../cuaderno.jsonl --preguntas preguntas.jsonl --salida resultado

En `preguntas.jsonl` van las que quieras hacerle antes y después, para ver si mejora: `id`, `sistema` y `enunciado` en cada línea.

Así se probó el 30 de diciembre de 2026: Qwen4 estudió 20 minutos en una RTX 5090 las soluciones de cuatro equipos, y pasó de 59,2 a 89,5 aciertos de cada 100 en 600 preguntas nuevas, 30,3 más (de 26,2 a 34,5). Es **una sola prueba**, con un
solo modelo y con preguntas de los mismos tipos que había en el cuaderno. No dice nada de lo que no estaba en él.

## Qué se cobra

**Quien enseña a una aspirante no cobra hasta que supera a la IA de la red.** Pagarle antes sería un regalo para las falsas: bastaría con inventarse una. La semana en que la supera cobran quienes le enseñaron, en proporción a su trabajo y a cuánto
la supera. Como mucho cobra una aspirante por semana.

**Y solo cobran cuentas que ya habían cobrado antes por enseñar,** cada una como mucho por lo que solía enseñar. Es la media de unas nueve semanas: de cada uno de los nueve puestos, la última que abrió y tuvo nota, contadas desde siete antes y de hace un año como mucho. Una en la que se enseñe más de vez
y media lo normal cuenta vez y media, para que nadie gane peso inventándose una. Si faltas una, no te quedas fuera; si faltas dos meses, la media baja poco a
poco y vuelve a subir cuando vuelves. Si acabas de llegar, sube también poco a poco: enseñando siempre lo mismo, a las quince semanas se te reconoce el 61 %, a las diecinueve el 76 % y a las veintisiete el 91 % (de media, calculado). Y si en toda la red solo llevan mesa uno o dos puestos, cuentan
solo una o dos semanas: ahí, faltar una sí puede dejarte fuera un tiempo ([con números](limites.md#enseñar-a-la-ia)). Lo que enseñas a una aspirante la semana en que cobra también cuenta: mantiene tu media, pero no la sube. Quien empieza de cero no cobra por una aspirante hasta que ocupa el sitio de la que contesta.
Por lo mismo, en las siete primeras semanas de la red no cobra nadie por ninguna aspirante: todavía no hay quien haya cobrado antes.
Es así porque abrir cuentas es gratis, y quien reparte el trabajo de una aspirante puede ser cualquiera: si cobraran cuentas nuevas, bastaría con apuntarles trabajo de más para llevarse lo que ganan los demás.

Desde que ocupa el sitio de la IA de la red, enseñarle se paga como a cualquiera.

## Lo que hay que saber

- **Un examen no lo ve todo.** Un modelo podría contestar bien a las preguntas y llevar dentro algo escondido. Por eso hay siete días de aviso y tres puestos que pueden pararlo.
- **Mientras la tuya no cobre, alguno de los que te ayudan tiene que enseñar también, cada semana, a la IA de la red.** De ahí sale el apoyo de la tuya. Si no lo hace nadie, empieza a bajar a la octava semana,
  a las doce queda la mitad y a las veinte, la quinta parte (de media, calculado). Cuando no quede, cualquiera puede quitarle el examen con cuentas y trabajo inventados ([por qué](limites.md#enseñar-a-la-ia)).
- **Si tu red paga por enseñar y ya ha cerrado alguna semana con un programa de antes del 2 de enero de 2027, no puede pasar a este.** Sus cuentas llevan un dato menos, y este no las entiende.
- **Con poca gente, mejor una sola IA.** Con cinco personas repartidas entre dos, muchas semanas no cobraría nadie: hacen falta tres cuentas con trabajo comprobado en cada una.
- **Si contesta muy despacio, no puede ganar.** Con más de unos doce segundos por respuesta, el examen no se acaba a tiempo (calculado).
- **Un modelo más grande escribe más despacio.** Si la red pasa a uno así, por la misma hora de tarjeta se comprueban menos fichas y se cobra menos. Está sin arreglar.
