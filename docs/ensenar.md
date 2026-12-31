# Enseñar a la IA con tu tarjeta gráfica

La IA de la red aprende haciendo ejercicios que fabrica y corrige un programa público. Tu tarjeta hace unos cuantos, mira cuáles salen bien y
calcula qué hay que cambiar en la IA para acertar más. Eso es lo que entrega, y se junta con lo de los demás. No hay que pedirnos permiso.

En una prueba nuestra, cuatro equipos en cuatro países lo hicieron a la vez durante 45 minutos. En ejercicios nuevos de lo que practicó, la IA
pasó de acertar 48,7 de cada 100 a 88,2. En conocimiento general y español bajó un poco. Todos los números, también los malos, están en
[los resultados](problema-abierto.md#5-resultados).

## Qué hace falta

| | Tarjeta de 24 GB o más | Tarjeta más pequeña, desde 12 GB |
|---|---|---|
| Memoria del ordenador | 32 GB | 60 GB |
| Cómo va | La IA cabe entera en la tarjeta | Una parte se queda en la memoria del ordenador, y va más despacio |

En los dos casos:

- la tarjeta es de NVIDIA, con el controlador 580 o uno más nuevo;
- el ordenador lleva Linux y un procesador Intel o AMD de 64 bits. En Windows y en Mac todavía no se puede enseñar;
- quedan 45 GB libres en el disco.

No hace falta saber programar ni tener instalado Python.

## Cómo se empieza

En el programa, entra en «Mi ordenador» y pulsa **Enseñar**. Lee el aviso y ya está. Sin ventana, con órdenes:

```bash
red ensena --puede     # dice si este ordenador puede y, si no, qué le falta
red ensena             # enseña hasta que pulses Ctrl+C
```

Si lo instalaste con el paquete `.deb`, la orden se llama `colmena` y no `red`.

La primera vez baja unos 27 GB: la IA, el motor, Python y el programa que aprende. Cada cosa sale de su sitio oficial y se comprueba antes de
usarla. Todo va a la carpeta de datos del programa y, si se corta, sigue por donde iba.

Después busca solo un entrenamiento en marcha, se pone al día con lo que han aprendido los demás y empieza. Si no hay ninguno, espera. A cada
entrenamiento lo llamamos **carrera**, y lo lleva una **mesa**: el ordenador que reparte los ejercicios y junta lo que llega. Cualquiera puede
[poner una](poner-una-mesa.md).

Apunta en papel las 12 palabras de tu cartera. En el programa están en «Mi ordenador»; en un terminal, `red cartera exportar`.

## Mientras enseñas

- **La tarjeta no se comparte.** Este ordenador no sirve para jugar ni para usar aquí la IA. A la red puedes seguir preguntándole.
- **Gasta bastante luz, hace ruido y da calor.** Con `red ensena --descanso 30` descansa 30 segundos entre vuelta y vuelta.
- **Puedes pausar o parar cuando quieras.** Al pausar, la tarjeta queda libre. Al parar entrega lo que tiene hecho: tarda minuto y medio como
  mucho. Si se va la luz, solo se pierde lo que estuviera a medias.
- **Lo que ves en la pantalla es lo que consta** en el registro público de la carrera, no lo que tu ordenador cree haber hecho.

## Cómo se comprueba

Otros equipos, elegidos por sorteo, rehacen una parte de lo que entregas y miran que salga lo mismo. El tuyo hace lo mismo con lo de otros: es
parte del trabajo. Lo primero que entrega una cartera nueva no pesa hasta que alguien lo ha rehecho.

Si algo no cuadra, decide un tercero. Si te da la contra, tu ordenador queda fuera de esa carrera y se deshace lo que puso. Puede pasar sin mala
intención, por ejemplo con una tarjeta que falla: el programa te lo dice y para.

## Qué se gana

Mientras la moneda no exista, nada. Cuando exista:

- De las monedas que se crean cada semana, 70 de cada 100 son para la parte de enseñar y 30 para lo demás. En las dos, 85 de cada 100 van a quien
  trabaja, 10 a la empresa y 5 al fondo común.
- Cuenta lo que otro equipo ha rehecho y dado por bueno. De lo que nadie ha mirado cuenta, como mucho, nueve veces eso. Sin nada comprobado no se
  cobra. Repasar a otros no se paga aparte.
- Si no hay una nota aprobada que demuestre que la IA ha mejorado, de la parte de enseñar solo se crea la cuarta parte.
- Si en una semana enseñan menos de tres carteras, esa semana no cobra nadie por enseñar.
- No prometemos cambiar las monedas por nada. Puede que nunca valgan nada.

## Qué se publica

- **Todo lo que hace tu ordenador en la carrera,** con la dirección de tu cartera: los ejercicios, lo que escribió la IA, las notas, lo aprendido y
  cuándo. Queda público para siempre: así puede comprobarlo cualquiera.
- No lleva tu nombre, pero la dirección es siempre la misma. Quien sepa que es tuya verá cuándo trabajas y cuánto.
- Las mesas y las puertas ven tu dirección de internet.
- No pasa por aquí ninguna pregunta de ninguna persona.
- La llave de tu cartera no sale del programa. Al que aprende solo le firma mensajes de enseñar: con ellos no se puede mover una moneda.

## Cómo se quita

- Con «Borrar lo bajado» en el programa, o con `red ensena --borrar`. Tu cartera no se toca.
- Con la orden, la IA grande se queda, porque también sirve para contestar. Para quitarla también: `red ensena --borrar --con-modelo`.
- Lo que ya se ha publicado no lo puede borrar nadie.

## De quién son las piezas

La IA es [Qwen3.6-35B-A3B](https://huggingface.co/Qwen/Qwen3.6-35B-A3B), de Alibaba, con licencia Apache 2.0. El programa que aprende es Unsloth,
que lleva partes con licencia AGPL, y las piezas de NVIDIA tienen la suya. No van dentro de nuestro programa: las baja tu ordenador.

## Lo que todavía no hay

- Hasta hoy solo han enseñado ordenadores alquilados por nosotros. Con tarjetas de casa hemos medido que una rehace bien el trabajo de otra, no
  una carrera entera entre personas distintas.
- Si eres la única persona que enseña, nadie puede repasar lo tuyo.
