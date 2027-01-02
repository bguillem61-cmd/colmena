# Enseñar a la IA con tu tarjeta gráfica

*La red todavía no está abierta. Esto dice cómo funcionará. Hoy ya puedes ver si tu ordenador podrá: `./red ensena --puede`.*

La IA de la red aprende haciendo ejercicios que fabrica y corrige un programa público. Tu tarjeta hace unos cuantos, mira cuáles salen bien y
calcula qué hay que cambiar en la IA para acertar más. Lo entrega junto con lo que ha escrito, para que otros puedan comprobarlo, y se suma a lo
de los demás. No hay que pedirnos permiso.

En una prueba nuestra, cuatro equipos en cuatro países lo hicieron a la vez durante 45 minutos. En ejercicios nuevos de lo que practicó, la IA
pasó de acertar 48,7 de cada 100 a 88,2. En conocimiento general y español bajó un poco. Todos los números, también los malos, están en
[los resultados](problema-abierto.md#5-resultados).

## Qué hace falta

- Linux y un procesador Intel o AMD de 64 bits.
- Una tarjeta gráfica de NVIDIA, con el controlador 580 o uno más nuevo. De cuánta memoria, lo dice cada IA:

| A cuál enseñas | Tarjeta | Memoria del ordenador | Disco libre |
|---|---|---|---|
| La grande, Qwen3.6 de 35.000 millones | 24 GB | 32 GB | 45 GB |
| La pequeña, Qwen3.5 de 4.000 millones | 16 GB | 16 GB | 25 GB |

Con una tarjeta de 16 GB, a la grande no le puedes enseñar y a la pequeña sí. El programa te dice a cuál.

En Windows y en Mac todavía no se puede. Con una tarjeta de 12 GB, tampoco: con la IA grande va diez veces más lento que con una de 24, y con la pequeña no lo hemos probado.

No hace falta saber programar ni tener instalado Python.

## Cómo se empieza

En el programa, entra en «Mi ordenador» y pulsa **Enseñar**. Lee el aviso y ya está. Sin ventana, con órdenes:

```bash
./red ensena --puede     # dice si este ordenador puede, a cuál y, si no, qué le falta
./red ensena             # enseña hasta que pulses Ctrl+C
```

*Las órdenes son las de la carpeta descargada en Linux. Con el paquete `.deb` se escribe `colmena` en lugar de `./red` ([y en otros sistemas](../README.md#cómo-se-escribe-una-orden)).*

Si cierras la ventana, entrega lo que tenga hecho y se para. Para que siga:

```bash
nohup ./red ensena --si > ensenar.txt 2>&1 &      # lo que va diciendo queda en ensenar.txt
pkill -f "ensena --si"                            # lo para con orden: antes entrega lo que tiene hecho
```

La primera vez baja unos 27 GB si enseñas a la grande: la IA, el motor, Python y el programa que aprende. Con la pequeña es mucho menos, porque ocupa 2,7 GB y no 22,4. Cada cosa sale de su sitio oficial y se comprueba antes de
usarla. Todo va a la carpeta de datos del programa y, si se corta, sigue por donde iba.

Después busca solo un entrenamiento en marcha, se pone al día con lo que han aprendido los demás y empieza. Si no hay ninguno, espera. A cada
entrenamiento lo llamamos **carrera**, y lo lleva una **mesa**: el ordenador que reparte los ejercicios y junta lo que llega. Cualquiera puede
[poner una](poner-una-mesa.md).

Si sois muchos los que llegáis a la vez, puede que esperes tu turno: al empezar una carrera entran ocho carteras nuevas cada 15 minutos. El programa te lo dice, y no hace falta que hagas nada.

Apunta en papel las 12 palabras de tu cartera. En el programa están en «Mi ordenador»; en un terminal, `./red cartera exportar`.

## A cuál enseñas

Si no dices nada, a la IA de la red, la que contesta a todos. Puede haber otras que alguien ha [propuesto](otra-ia.md) para ocupar su sitio. En el programa están en «Las IA»; con órdenes:

```bash
./red aspirante ver              # las que hay, quién les enseña y sus notas
./red ensena --a NOMBRE          # enseña a esa. El nombre son sus ocho primeras letras
```

**Enseñar a una que no es la de la red solo se cobra si la supera.** Desde que ocupa su sitio, se cobra como a cualquiera.

## Cuánto tarda y cuánto hace

Lo hemos medido el 31 de diciembre de 2026 en ordenadores que alquilamos y llevamos nosotros, con monedas que no valen nada:

- Un ordenador recién instalado en Polonia, con Ubuntu y una RTX 3090, puso el paquete en 24 segundos y bajó 26,6 GB en 5 minutos y 20 segundos. Con una línea
  de 100 megas, la bajada serían unos 35 minutos (calculado).
- En una hora, una RTX 3090 hace entre 160 y 200 ejercicios, y una RTX 5090, unos 550. Las máquinas de 96 GB de nuestra prueba grande hacían unos 630.
  Eso era con los ejercicios de antes. Con [los de ahora](#qué-practica), que piden respuestas más largas, cinco RTX 3090 hicieron 876 en 95 minutos: unos 110 cada una por hora.
- A la IA pequeña, una tarjeta de 16 GB (RTX 5060 Ti) le hace unos 3 ejercicios por minuto, y una RTX 3090, unos 6.

Esa misma noche, en una red de prueba en Arbitrum One, con los contratos definitivos y una moneda sin valor:

- Enseñaron una RTX 5090 en Corea y tres RTX 3090 en Polonia, Argentina y España. Entraron sin pedir permiso. La carrera más larga duró 27 minutos: 294
  ejercicios, y los 14 trabajos que se rehicieron salieron bien.
- A uno que se inventaba las respuestas lo pillaron dos ordenadores distintos. La red lo echó sola y no cobró nada.
- En 600 preguntas nuevas de lo que se practicó, la IA pasó de 52,3 a 75,8 aciertos de cada 100: 19,2 puntos más, como poco.
- Los demás cobraron. Dos servidores rehicieron las cuentas desde cero y les salió lo mismo, y también a otro programa escrito aparte.
- Lo aprendido pasó a ser la IA de toda la red. El último paso, bajar un fichero, lo hicimos a mano.

Esa mañana lo repetimos con el paquete que instala la gente. En un ordenador de Portugal se abrió el programa y se pulsó «Enseñar»: 5 minutos después ya estaba en la carrera. Los tres
que enseñaron cobraron monedas de prueba. A otro que se inventaba lo aprendido lo echó la red sola.

Después, en una red cerrada nuestra, enseñaron a la vez seis RTX 3090 en cinco países, partiendo de la IA de fábrica. La red hizo el resto sola: puso la nota (de 50 a 67,5 aciertos de cada
100, 9,8 más como poco), aprobó la mejora y, 19 minutos después, todos contestaban con la IA mejorada. Los seis cobraron monedas de prueba.

Esa noche, en otra red cerrada, se enseñó a dos IA a la vez: seis RTX 3090 y cuatro tarjetas de 16 GB, que repartimos nosotros entre las dos. La red había empezado con la pequeña. La grande, que presentó otra cuenta, le ganó el examen dos semanas
seguidas, y pasó a contestar sin que nadie tocara nada ([los números](problema-abierto.md#dos-ia-a-la-vez-y-la-que-gana-pasa-a-contestar)). A quienes enseñaban a la grande se les pagó por ella la semana en que se demostró que había mejorado, y porque
antes ya habían cobrado por la otra. Eran dos, y en esa red bastaba con dos; en la de verdad hacen falta tres, y no habrían cobrado. La semana anterior ganaba, pero no cobró nadie por ella. Todas las máquinas y las carteras las llevábamos nosotros, y los «días» duraban menos de dos minutos.

## Qué practica

Ejercicios en inglés que fabrica y corrige un programa público, [Reasoning Gym](https://github.com/open-thought/reasoning-gym): cuentas, tablas y textos. Se eligen preguntándole a la propia IA: los que falla sin quedarse sin sitio para contestar.

- **Con ellos aprende.** En 95 minutos, con cinco RTX 3090, la IA grande pasó de 64,6 a 72,0 aciertos de cada 100 en 1.500 preguntas nuevas: 5,0 puntos más, como poco. Dos de cada tres puntos ganados son de un solo tipo de ejercicio.
- **Suben de nivel solos.** Cada semana la red mira lo que se ha acertado. Lo que ya acierta más de 85 veces de cada 100, o se queda sin sitio, sale de la lista. Uno de cada diez ejercicios es de un nivel sin medir, para saber si ya toca. La cuenta la rehacen los
  nueve puestos antes de pagar: nadie elige la lista a mano.
- Los tipos de ejercicio sí van dentro del programa. Quien quiera que se practique otra cosa puede [proponer otra IA](otra-ia.md) con su propia lista.

Con cuáles empieza, y cuánto acierta en cada uno, está en [los resultados](problema-abierto.md#con-qué-practica-la-red-desde-el-primer-día).

## Mientras enseñas

- **La tarjeta no se comparte.** Este ordenador no sirve para jugar ni para usar aquí la IA. A la red puedes seguir preguntándole.
- **Gasta bastante luz, hace ruido y da calor.** Con `./red ensena --descanso 30` descansa 30 segundos entre vuelta y vuelta.
- **Puedes pausar o parar cuando quieras.** Al pausar, la tarjeta queda libre. Al parar entrega lo que tiene hecho: tarda minuto y medio como
  mucho. Si se va la luz, solo se pierde lo que estuviera a medias.
- **Lo que ves en la pantalla es lo que consta** en el registro público de la carrera, no lo que tu ordenador cree haber hecho.

## Cómo se comprueba

Otros equipos, elegidos por sorteo, rehacen una parte de lo que entregas y miran que salga lo mismo. El tuyo hace lo mismo con lo de otros: es
parte del trabajo. Lo primero que entrega una cartera nueva no pesa hasta que alguien lo ha rehecho.

Si algo no cuadra, decide un tercero. Si te da la contra, tu ordenador queda fuera de esa carrera y se deshace lo que puso. Puede pasar sin mala
intención, por ejemplo con una tarjeta que falla: el programa te lo dice y para.

## A veces te toca ponerle nota

Cada semana la red mide cuánto ha mejorado la IA. Cuatro días después de acabar la semana, de la gente que ya solía enseñar, un sorteo elige a tres. De cada uno de los nueve puestos cuenta la última semana que abrió, contando desde siete antes y hasta un año, y en cada vuelta sale una persona de cada una: cuantas más veces y cuanto más enseñaste en esas semanas, más fácil es que salgas.
Si alguno no contesta, cada dos días se llama a otros tres. Cuando quedan cuatro días, también a los que enseñaron esa semana, aunque sean nuevos: lo suyo cuenta si de los otros no han contestado dos. En cuanto hay nota no se llama a nadie más, y tampoco a quien ya no podría entrar en ella.
Solo se entera de que le toca el programa que está enseñando. Si lo has dejado, le tocará a otro.

Si te toca, el programa deja un rato de enseñar, contesta unas preguntas nuevas dos veces, con la IA de antes y con lo aprendido, y lo entrega.
Antes se baja lo que hay que examinar, unos 150 MB como mucho, y mientras tanto sigue enseñando. En una RTX 3090, con los ejercicios de ahora, contestar 200 preguntas
una vez costó 6 minutos. Con la red de verdad son 1.500 de lo que practica y 390 de lo que no, y cada una la contestan dos IA: casi dos horas (calculado). Después sigue enseñando solo.

También te puede tocar examinar a una IA que alguien ha [propuesto](otra-ia.md). Tu ordenador baja ese modelo, si le cabe, y contesta hasta cuatro veces más: con la IA grande y una RTX 3090, de siete a nueve horas (calculado).

- No se cobra aparte. De esa nota depende cuánto se crea por enseñar esa semana, también para ti.
- Lo que contesta tu ordenador se publica, con la dirección de tu cartera y su firma, para que cualquiera pueda repetir la cuenta.
- Si enseñas con la misma cartera en dos ordenadores con tarjetas distintas, puede que contesten los dos y no salga lo mismo. Cuenta el que diga que la IA ha mejorado menos.
- Si no puedes o no quieres, `./red ensena --sin-examen`: pasado un plazo, le toca a otro. Mientras, la nota espera.

## Qué se gana

Mientras la moneda no exista, nada. Cuando exista:

- De las monedas que se crean cada semana, 70 de cada 100 son para la parte de enseñar y 30 para lo demás. En las dos, 85 de cada 100 van a quien
  trabaja, 10 a la empresa y 5 al fondo común.
- Cuenta lo que otro equipo ha rehecho y dado por bueno. De lo que nadie ha mirado porque no le tocó en el sorteo cuenta, como mucho, otro tanto.
  Lo que no llega a sortearse, o le toca y nadie lo rehace, no cuenta: por eso al final de cada carrera ya no se reparte trabajo y solo se comprueba.
  Sin nada comprobado no se cobra. Repasar a otros no se paga aparte.
- Si no hay una nota aprobada que demuestre que la IA ha mejorado, de la parte de enseñar solo se crea la cuarta parte, y solo para una carrera que
  haya abierto uno de los nueve puestos.
- **De cada semana se paga una sola carrera.** Casi siempre hay una. Si hay varias, vale la del puesto que va antes en un sorteo público, que cambia cada semana, siempre que durara un día o más. Lo que hicieras en otra no se cobra.
- **Cada mejora se paga una sola vez.** Para que se cree más de la cuarta parte, la IA tiene que superar lo que ya se pagó en semanas anteriores.
- **Con poca gente, la mejora de una semana puede contar como cero.** El examen solo apunta lo que se puede demostrar con el margen de error. En una prueba corta nuestra pasó de 65,2 a 66,7, y contó cero. Con mejora cero se crea solo la cuarta parte.
- Si en una semana enseñan menos de tres carteras, esa semana no cobra nadie por enseñar. Con una sola tampoco hay examen.
- Cualquiera puede repetir esas cuentas en un Linux de 64 bits, con `./red comprobar --epoca N`: baja los registros y vuelve a poner todas las notas.
- No prometemos cambiar las monedas por nada. Puede que nunca valgan nada.

## Qué se publica

- **Todo lo que hace tu ordenador en la carrera,** con la dirección de tu cartera: los ejercicios, lo que escribió la IA, las notas, lo aprendido y
  cuándo. Así puede comprobarlo cualquiera. La red borra lo que escribió la IA un mes después de pagarlo, pero alguien puede haberse quedado una copia: dalo por público
  para siempre.
- No lleva tu nombre, pero la dirección es siempre la misma. Quien sepa que es tuya verá cuándo trabajas y cuánto.
- Las mesas y las puertas ven tu dirección de internet.
- No pasa por aquí ninguna pregunta de ninguna persona.
- La llave de tu cartera no sale del programa. Al que aprende solo le firma mensajes de enseñar: con ellos no se puede mover una moneda.

## Cómo se quita

- Con «Borrar lo bajado» en el programa, o con `./red ensena --borrar`. Tu cartera no se toca. Son unos 10 GB.
- La IA se queda si también la usa este ordenador, porque sirve para contestar. El botón dice lo que se borra de verdad. Para quitar también la grande: `./red ensena --borrar --con-modelo`.
- Lo que ya se ha publicado no lo puede borrar nadie.

## De quién son las piezas

Las dos IA, [la grande](https://huggingface.co/Qwen/Qwen3.6-35B-A3B) y [la pequeña](https://huggingface.co/Qwen/Qwen3.5-4B), son de Alibaba, con licencia Apache 2.0. El programa que aprende es Unsloth,
que lleva partes con licencia AGPL, y las piezas de NVIDIA tienen la suya. No van dentro de nuestro programa: las baja tu ordenador.

## Lo que todavía no hay

- Hasta hoy solo han enseñado ordenadores alquilados por nosotros: ocho a la vez como mucho, y con la IA grande, seis. Nunca gente que no se conoce. Cien programas a la vez los hemos probado, pero en cuatro ordenadores y con una IA diminuta.
- Los pagos por enseñar solo se han visto con monedas de prueba, en redes en las que un «día» duraba menos de dos minutos.
- Que la red ponga la nota sola lo hemos visto siete veces en máquinas de verdad: en cadenas nuestras, no en la pública, y con 120 preguntas en vez de 1.500. Solo dos demostraron mejora, partiendo de la IA de fábrica.
  Las otras cinco contaron como cero, y cuatro de ellas eran con los ejercicios con los que se abrirá la red. Esa noche la puso también, semana tras semana, otra red sin ningún puesto nuestro, con menos preguntas todavía.
- Queda algo abierto de seguridad: en una carrera pequeña, quien hace la mayoría del trabajo puede echar a los honrados ([más](limites.md#seguridad)).
- Lo que enseñes no cambia enseguida la IA que contesta. Hace falta una nota que diga que mejora cinco puntos o más, contados por lo bajo, y dos avisos de siete días: unas cuatro semanas desde que acaba la semana
  (calculado). Mientras, no se pierde: cada semana sigue donde acabó la anterior.
- A la IA grande no se le puede enseñar con tarjetas de menos de 24 GB, y a la pequeña, con menos de 16.
- Cada semana, al empezar la carrera nueva, la tarjeta vuelve a abrir la IA: entre uno y dos minutos parada.
- Si te quedas a solas a mitad de semana, nadie puede repasar lo que hagas desde entonces. Solo cuenta lo que ya te habían repasado y, como mucho, otro tanto.
